// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/store"
)

func TestMCPSteerLinkDrafts(t *testing.T) {
	now := time.Now().UTC()
	log := &actLog{st: store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 3}}
	e := setup(t, mcpDirectOn, actorOn(log), func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Now = func() time.Time { return now }
	})

	// Legacy client (no URL elicitation) gets a room-page link with ?steer=<draft>, and nothing is written to the room.
	got := call(t, e, viaRoomctl("own"), "steer", map[string]any{"task": roomID, "text": "check the edge case"})
	if got.isError {
		t.Fatalf("unexpected tool error: %+v", got)
	}
	var sc struct {
		State string `json:"state"`
		Task  string `json:"task"`
		Draft string `json:"draft"`
		URL   string `json:"url"`
	}
	if err := json.Unmarshal(got.structured, &sc); err != nil {
		t.Fatal(err)
	}
	wantURL := publicMCP + "/r/" + roomID + "?steer=" + sc.Draft
	if sc.Task != roomID || len(sc.Draft) != 32 || sc.URL != wantURL {
		t.Fatalf("structuredContent = %+v, want url %s", sc, wantURL)
	}
	if !strings.Contains(got.text, wantURL) || !strings.Contains(got.text, "approve its push") {
		t.Fatalf("text missing url or four-eyes note:\n%s", got.text)
	}
	if len(log.drafts) != 0 {
		t.Fatalf("P18 violation: steer tool wrote %d room events", len(log.drafts))
	}

	// Owner reads the draft from the web session.
	draftPath := "/api/rooms/" + roomID + "/steer-drafts/" + sc.Draft
	code, hdr, body := getPath(t, e, draftPath, header("own"))
	if code != http.StatusOK {
		t.Fatalf("owner GET = %d %s", code, body)
	}
	if hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", hdr.Get("Cache-Control"))
	}
	var loaded struct {
		Text string `json:"text"`
		Room string `json:"room"`
	}
	if err := json.Unmarshal([]byte(body), &loaded); err != nil || loaded.Text != "check the edge case" || loaded.Room != roomID {
		t.Fatalf("loaded = %+v (err=%v)", loaded, err)
	}

	// Another principal (even a collaborator on the room) gets 404 (no existence oracle).
	if code, _, _ := getPath(t, e, draftPath, header("bob")); code != http.StatusNotFound {
		t.Fatalf("other principal GET = %d, want 404", code)
	}

	// Wrong room id gets 404.
	if code, _, _ := getPath(t, e, "/api/rooms/aaaaaaaa/steer-drafts/"+sc.Draft, header("own")); code != http.StatusNotFound {
		t.Fatalf("wrong room GET = %d, want 404", code)
	}

	// MCP client cannot mark a draft sent.
	delReq := func(h http.Header) int {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodDelete, e.ts.URL+draftPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header = h.Clone()
		r, err := e.ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		return r.StatusCode
	}
	if code := delReq(viaMCP("own")); code != http.StatusForbidden {
		t.Fatalf("MCP DELETE = %d, want 403", code)
	}

	// Web session marks the draft sent; subsequent GET returns 404.
	if code := delReq(header("own")); code != http.StatusNoContent {
		t.Fatalf("web DELETE = %d, want 204", code)
	}
	if code, _, _ := getPath(t, e, draftPath, header("own")); code != http.StatusNotFound {
		t.Fatalf("GET after sent = %d, want 404", code)
	}

	// A second draft expires after 10 minutes (steerDraftTTL).
	got2 := call(t, e, viaMCP("own"), "steer", map[string]any{"task": roomID, "text": "expiring note"})
	if got2.isError {
		t.Fatalf("second steer error: %+v", got2)
	}
	_ = json.Unmarshal(got2.structured, &sc)
	expPath := "/api/rooms/" + roomID + "/steer-drafts/" + sc.Draft
	now = now.Add(steerDraftTTL)
	// Another principal still gets 404, never 410 (no existence oracle).
	if code, _, _ := getPath(t, e, expPath, header("bob")); code != http.StatusNotFound {
		t.Fatalf("other principal expired GET = %d, want 404", code)
	}
	// Owner gets 410 Gone, and expired is counted.
	if code, _, _ := getPath(t, e, expPath, header("own")); code != http.StatusGone {
		t.Fatalf("owner expired GET = %d, want 410", code)
	}
	// Once expired and removed, a retry returns 404.
	if code, _, _ := getPath(t, e, expPath, header("own")); code != http.StatusNotFound {
		t.Fatalf("second expired GET = %d, want 404", code)
	}

	// Metrics counted every outcome.
	metricsBody := scrape(t, e)
	for _, want := range []string{
		`rooms_steer_links_total{outcome="drafted"} 2`,
		`rooms_steer_links_total{outcome="opened"} 1`,
		`rooms_steer_links_total{outcome="sent"} 1`,
		`rooms_steer_links_total{outcome="expired"} 1`,
	} {
		if !strings.Contains(metricsBody, want+"\n") {
			t.Errorf("missing metric %s", want)
		}
	}
}

func TestMCPSteerURLElicitation(t *testing.T) {
	log := &actLog{st: store.RoomState{ID: roomID, Driver: "system:factory", DriverEpoch: 3}}
	e := setup(t, mcpDirectOn, actorOn(log))
	own := viaMCP("own")
	args := map[string]any{"task": roomID, "text": "stop editing the wrong file"}

	// Modern client declaring URL-mode elicitation gets input_required with mode: url.
	_, out := rpc28(t, e, own, "tools/call", map[string]any{"name": "steer", "arguments": args}, formCaps)
	res, _, _ := result28(out)
	if res["resultType"] != "input_required" {
		t.Fatalf("resultType = %v, want input_required (%v)", res["resultType"], out)
	}
	reqs, _ := res["inputRequests"].(map[string]any)
	req, _ := reqs[formSteer].(map[string]any)
	params, _ := req["params"].(map[string]any)
	draftID, _ := res["requestState"].(string)
	wantURL := publicMCP + "/r/" + roomID + "?steer=" + draftID
	if req["method"] != "elicitation/create" || params["mode"] != "url" || params["url"] != wantURL || len(draftID) != 32 {
		t.Fatalf("elicitation request = %v, state = %q", req, draftID)
	}
	if len(log.drafts) != 0 {
		t.Fatalf("P18 violation: steer wrote %d events", len(log.drafts))
	}

	// Client replies with accept -> complete result pointing to the draft link, still writes nothing.
	_, out = rpc28(t, e, own, "tools/call", map[string]any{
		"name":           "steer",
		"arguments":      args,
		"requestState":   draftID,
		"inputResponses": map[string]any{formSteer: map[string]any{"action": "accept"}},
	}, formCaps)
	res, sc, text := result28(out)
	if res["resultType"] != "complete" || sc["action"] != "accept" || sc["url"] != wantURL || !strings.Contains(text, wantURL) {
		t.Fatalf("accept reply = %v", out)
	}
	if len(log.drafts) != 0 {
		t.Fatalf("P18 violation: steer accept wrote %d events", len(log.drafts))
	}

	// Modern client without URL elicitation (form-only) falls back to returning the link block directly.
	formOnly := map[string]any{"elicitation": map[string]any{"form": map[string]any{}}}
	_, out = rpc28(t, e, own, "tools/call", map[string]any{"name": "steer", "arguments": args}, formOnly)
	res, sc, _ = result28(out)
	if res["resultType"] != "complete" || !strings.HasPrefix(sc["url"].(string), publicMCP+"/r/"+roomID+"?steer=") {
		t.Fatalf("form-only client = %v", out)
	}
}

func TestMCPSteerValidation(t *testing.T) {
	e := setup(t, mcpDirectOn)
	own := viaMCP("own")
	for name, args := range map[string]any{
		"empty text":    map[string]any{"task": roomID, "text": "   "},
		"over 1 KiB":    map[string]any{"task": roomID, "text": strings.Repeat("x", intent.MaxSteerText+1)},
		"unknown field": map[string]any{"task": roomID, "text": "hi", "extra": true},
		"bad task id":   map[string]any{"task": "not-a-room", "text": "hi"},
	} {
		t.Run(name, func(t *testing.T) {
			got := call(t, e, own, "steer", args)
			if !got.isError || !strings.HasPrefix(got.text, "invalid_arguments") {
				t.Fatalf("got %+v, want invalid_arguments", got)
			}
		})
	}
	// Exact 1 KiB cap is accepted.
	if got := call(t, e, own, "steer", map[string]any{"task": roomID, "text": strings.Repeat("x", intent.MaxSteerText)}); got.isError {
		t.Fatalf("1 KiB text rejected: %+v", got)
	}
	// Unknown room is refused without creating a draft.
	if got := call(t, e, own, "steer", map[string]any{"task": "zzzzzzzz", "text": "hi"}); !got.isError {
		t.Fatalf("unknown room allowed: %+v", got)
	}
}
