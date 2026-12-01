// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

// The conversational loop's four routes take the one ActionRequest envelope, each on its own path,
// and read the closed code back whatever its status; an amendment also reads what became of its
// issue comment.
func TestBrokerClient_LoopRoutes(t *testing.T) {
	rs := newRouteServer(t, `{"result":"plan_approved"}`)
	b := rs.broker(t)
	ctx := context.Background()
	base := ActionRequest{Provider: "slack", Transport: TransportSocket, Room: "26zfnuxm", Workspace: "T01ABC", User: "U02DEF"}
	with := func(action, text string) ActionRequest {
		r := base
		r.Action, r.Text = action, text
		return r
	}
	for _, c := range []struct {
		name, path, answer, want string
		call                     func() (ActionResult, error)
		text                     string
	}{
		{"plan", "/api/chat/plans", `{"result":"plan_revised"}`, "plan_revised",
			func() (ActionResult, error) { return b.Plan(ctx, with(ActionPlanRevise, "keep the cache")) }, "keep the cache"},
		{"split", "/api/chat/splits", `{"result":"already_decided"}`, "already_decided",
			func() (ActionResult, error) { return b.Split(ctx, with(ActionSplitAccept, "")) }, ""},
		{"steer", "/api/chat/steers", `{"result":"queued"}`, "queued",
			func() (ActionResult, error) { return b.Steer(ctx, with(ActionConfirmSteer, "cover the CLI")) }, "cover the CLI"},
	} {
		rs.set(200, c.answer)
		res, err := c.call()
		path, body := rs.last()
		if err != nil || res.Result != c.want || res.Status != 200 || path != c.path || body["room"] != "26zfnuxm" {
			t.Fatalf("%s: %+v %v %s %v", c.name, res, err, path, body)
		}
		if got, _ := body["text"].(string); got != c.text {
			t.Fatalf("%s sent text %q", c.name, got)
		}
	}

	rs.set(200, `{"result":"amended","mirror":"pending"}`)
	res, err := b.Amend(ctx, with(ActionConfirmAmend, "also the docs"))
	if path, body := rs.last(); err != nil || res.Result != "amended" || res.Mirror != MirrorPending || res.Status != 200 ||
		path != "/api/chat/amends" || body["text"] != "also the docs" {
		t.Fatalf("amend: %+v %v %s %v", res, err, path, body)
	}
	for _, c := range []struct {
		status       int
		body, result string
	}{{409, `{"result":"task_ended"}`, "task_ended"}, {200, `{"result":"not_allowed"}`, "not_allowed"},
		{400, `{"result":"secret_detected"}`, "secret_detected"}} {
		rs.set(c.status, c.body)
		res, err := b.Amend(ctx, with(ActionConfirmAmend, "x"))
		if err != nil || res.Result != c.result || res.Status != c.status || res.Mirror != "" {
			t.Fatalf("%s: %+v %v", c.body, res, err)
		}
	}
	// An answer without a code is transport, never a result.
	for _, body := range []string{`{}`, `not json`} {
		rs.set(200, body)
		if _, err := b.Amend(ctx, with(ActionConfirmAmend, "x")); err == nil {
			t.Fatalf("%s was read as a result", body)
		}
		if _, err := b.Plan(ctx, with(ActionPlanApprove, "")); err == nil {
			t.Fatalf("%s was read as a plan result", body)
		}
	}
}

// refusingTransport fails every request: a client that cannot reach the broker.
type refusingTransport struct{}

func (refusingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("refused")
}

// AmendHC carries Amend alone (final review I1): the other calls keep HC.
func TestBrokerClient_AmendUsesItsOwnClient(t *testing.T) {
	rs := newRouteServer(t, `{"result":"amended","mirror":"posted"}`)
	b := rs.broker(t)
	b.AmendHC, b.HC = b.HC, &http.Client{Transport: refusingTransport{}}
	r := ActionRequest{Provider: "slack", Transport: TransportSocket, Room: "26zfnuxm", Action: ActionConfirmAmend, Text: "x"}
	if res, err := b.Amend(context.Background(), r); err != nil || res.Result != "amended" {
		t.Fatalf("amend through AmendHC: %+v %v", res, err)
	}
	if _, err := b.Steer(context.Background(), r); err == nil {
		t.Fatal("a steer used AmendHC")
	}
}
