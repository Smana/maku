// SPDX-License-Identifier: Apache-2.0

package runrequest

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCreateTask(t *testing.T) {
	var auth, key, path string
	var body map[string]any
	var rawBody string
	status, answer := http.StatusCreated, `{"task":"abcd2345","room":"abcd2345","issue":42,"duplicate":false,"sponsor":"smana"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, key, path = r.Header.Get("Authorization"), r.Header.Get("Idempotency-Key"), r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		rawBody = string(raw)
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL}
	req := TaskRequest{Repository: "Smana/x", Text: "t", DataClass: "public", MaxCostUSD: 2, AccessToken: "tok", IdempotencyKey: "k1"}
	res, err := f.CreateTask(t.Context(), req)
	if err != nil || res.Task != "abcd2345" || res.Room != "abcd2345" || res.Issue != 42 || res.Duplicate || res.Sponsor != "smana" ||
		auth != "Bearer tok" || key != "k1" || path != "/v1/tasks" || body["maxCostUSD"] != float64(2) || body["repository"] != "Smana/x" {
		t.Fatal(res, err, auth, key, path, body)
	}
	if strings.Contains(rawBody, "tok") || strings.Contains(rawBody, "k1") {
		t.Fatalf("the token and key are never in the body: %s", rawBody)
	}
	if _, ok := body["class"]; ok {
		t.Fatalf("an unplanned request sends no class: %s", rawBody)
	}
	planned := req
	planned.Class, planned.Suggested, planned.Profile = "docs-links", "links-solo", "links-solo"
	if _, err := f.CreateTask(t.Context(), planned); err != nil || body["class"] != "docs-links" || body["suggested"] != "links-solo" ||
		body["profile"] != "links-solo" {
		t.Fatalf("a planned request carries its class and suggestion: %v %s", err, rawBody)
	}
	status, answer = http.StatusOK, `{"task":"abcd2345","room":"abcd2345","issue":42,"duplicate":true,"sponsor":"<@U1> x"}`
	if res, err = f.CreateTask(t.Context(), req); err != nil || !res.Duplicate || res.Sponsor != "" {
		t.Fatal("a sponsor that is not a login is dropped:", res, err)
	}
	for _, c := range []struct {
		status int
		body   string
		reason string
	}{
		{403, `{"error":"not_linked"}`, "not_linked"}, {503, `{"error":"link_unverified"}`, "link_unverified"}, {409, `{"error":"idempotency_conflict"}`, "idempotency_conflict"},
		{503, `{"error":"tasks_unavailable"}`, "tasks_unavailable"}, {400, `{"error":"leak: secret"}`, "refused"},
		{401, `{"error":"unauthenticated"}`, "unauthenticated"}, {403, `{"error":"not_permitted"}`, "not_permitted"},
		{403, `{"error":"person_budget_exhausted"}`, "person_budget_exhausted"},
		{403, `{"error":"repository_permission"}`, "repository_permission"},
		{403, `{"error":"private_code_unacknowledged"}`, "private_code_unacknowledged"},
		{500, `not json`, "refused"}, {403, `{"error":"admitted"}`, "refused"},
	} {
		status, answer = c.status, c.body
		_, err := f.CreateTask(t.Context(), req)
		var refused ErrRefused
		if !errors.As(err, &refused) || refused.Status != c.status || refused.Reason != c.reason {
			t.Errorf("%d %s: %v", c.status, c.body, err)
		}
	}
	if _, err := f.CreateTask(t.Context(), TaskRequest{IdempotencyKey: "k"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no token: %v", err)
	}
	if _, err := f.CreateTask(t.Context(), TaskRequest{AccessToken: "t"}); !errors.Is(err, ErrNoKey) {
		t.Fatalf("no key: %v", err)
	}
}

// A 2xx whose room or task is no id is an error, never a task the caller cannot poll.
func TestCreateTaskValidatesItsAnswer(t *testing.T) {
	for _, answer := range []string{`{"task":"abcd2345","room":"../x"}`, `{"task":"abcd2345","room":""}`,
		`{"task":"BAD","room":"abcd2345"}`, `{"room":"abcd2345"}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(answer))
		}))
		_, err := Factory{URL: srv.URL}.CreateTask(t.Context(), TaskRequest{AccessToken: "t", IdempotencyKey: "k"})
		srv.Close()
		if err == nil {
			t.Errorf("%s: accepted", answer)
		}
	}
}

// #644: a cancel posts {discard} to /cancellations with the caller's own token.
func TestCancelTask(t *testing.T) {
	var path, auth, raw string
	answer := `{"result":"discarded"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		raw = string(b)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL}
	res, err := f.CancelTask(t.Context(), "abcd2345", true, "tok")
	if err != nil || res != "discarded" || path != "/v1/tasks/abcd2345/cancellations" || auth != "Bearer tok" || raw != `{"discard":true}` {
		t.Fatal(res, err, path, auth, raw)
	}
	if _, err := f.CancelTask(t.Context(), "abcd2345", false, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("no token: %v", err)
	}
}

func TestHumanTaskActs(t *testing.T) {
	var path, auth, raw string
	var answer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		raw = string(b)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL}

	answer = `{"result":"answered_restarted"}`
	res, err := f.AnswerTaskHuman(t.Context(), "abcd2345", "use task check", "tok-viewer")
	if err != nil || res != "answered_restarted" || path != "/v1/tasks/abcd2345/answers" ||
		auth != "Bearer tok-viewer" || raw != `{"text":"use task check"}` {
		t.Fatalf("answer: %q %v %q %q %q", res, err, path, auth, raw)
	}

	answer = `{"result":"split_accepted"}`
	res, err = f.SplitTaskHuman(t.Context(), "abcd2345", "accept", "tok-maint")
	if err != nil || res != "split_accepted" || path != "/v1/tasks/abcd2345/splits" ||
		auth != "Bearer tok-maint" || raw != `{"decision":"accept"}` {
		t.Fatalf("split: %q %v %q %q %q", res, err, path, auth, raw)
	}

	answer = `{"result":"plan_revised"}`
	res, err = f.PlanTaskHuman(t.Context(), "abcd2345", "revise", "keep cache untouched", "tok-author")
	if err != nil || res != "plan_revised" || path != "/v1/tasks/abcd2345/plans" ||
		auth != "Bearer tok-author" || raw != `{"decision":"revise","note":"keep cache untouched"}` {
		t.Fatalf("plan: %q %v %q %q %q", res, err, path, auth, raw)
	}

	head := "4be1c9d0a1b2c3d4e5f60718293a4b5c6d7e8f90"
	answer = `{"result":"approve_noted"}`
	res, err = f.ApproveTaskHuman(t.Context(), "3buqdlot", head, "tok-maint")
	if err != nil || res != "approve_noted" || path != "/v1/tasks/3buqdlot/approvals" ||
		auth != "Bearer tok-maint" || raw != `{"head":"`+head+`"}` {
		t.Fatalf("approve: %q %v %q %q %q", res, err, path, auth, raw)
	}
}

// A chat act carries its proof word to the factory, and each kind only its own fields (v5 §3.1).
func TestChatTaskActCarriesTheProof(t *testing.T) {
	var path, raw string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		raw = string(b)
		_, _ = w.Write([]byte(`{"result":"stopped"}`))
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL}
	who := "chat:slack:T01ABC/U02"
	for _, c := range []struct {
		act        ChatTaskAct
		path, body string
	}{
		{ChatTaskAct{Kind: "stop", Task: "abcd2345", OnBehalfOf: who, Text: "ignored", Deeper: true, Proof: "signed"},
			"/v1/tasks/abcd2345/stops", `{"onBehalfOf":"` + who + `","proof":"signed"}`},
		{ChatTaskAct{Kind: "retry", Task: "abcd2345", OnBehalfOf: who, Deeper: true, Proof: "unsigned"},
			"/v1/tasks/abcd2345/retries", `{"onBehalfOf":"` + who + `","deeper":true,"proof":"unsigned"}`},
		{ChatTaskAct{Kind: "answer", Task: "abcd2345", OnBehalfOf: who, Text: "use task check", Proof: "signed"},
			"/v1/tasks/abcd2345/answers", `{"onBehalfOf":"` + who + `","text":"use task check","proof":"signed"}`},
	} {
		if _, err := f.ChatAct(t.Context(), c.act, "tok"); err != nil || path != c.path || raw != c.body {
			t.Errorf("%s: %v %q %q", c.act.Kind, err, path, raw)
		}
	}
	for _, bad := range []ChatTaskAct{{Kind: "merge", Task: "abcd2345", Proof: "signed"}, {Kind: "stop", Task: "abcd2345"}} {
		if _, err := f.ChatAct(t.Context(), bad, "tok"); err == nil {
			t.Errorf("%+v: no error", bad)
		}
	}
}

// Phase 3's chat loop: a plan or split decision, and an amendment's check then mirror, each carry
// their own fields and the proof word, and the factory's new closed answers are read back.
func TestChatTaskActLoopKinds(t *testing.T) {
	var path, raw, answer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		raw = string(b)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	f := Factory{URL: srv.URL}
	who := "chat:slack:T01ABC/U02"
	for _, c := range []struct {
		act                ChatTaskAct
		answer, path, body string
		want               RetryResult
	}{
		{ChatTaskAct{Kind: "plan", Task: "abcd2345", OnBehalfOf: who, Decision: "approve", Text: "ignored", Proof: "signed"},
			`{"result":"plan_approved"}`, "/v1/tasks/abcd2345/plans",
			`{"onBehalfOf":"` + who + `","decision":"approve","proof":"signed"}`, RetryResult{Result: "plan_approved"}},
		{ChatTaskAct{Kind: "plan", Task: "abcd2345", OnBehalfOf: who, Decision: "revise", Text: "keep the cache", Proof: "unsigned"},
			`{"result":"already_decided"}`, "/v1/tasks/abcd2345/plans",
			`{"onBehalfOf":"` + who + `","decision":"revise","note":"keep the cache","proof":"unsigned"}`, RetryResult{Result: "already_decided"}},
		{ChatTaskAct{Kind: "split", Task: "abcd2345", OnBehalfOf: who, Decision: "decline", Proof: "signed"},
			`{"result":"split_declined"}`, "/v1/tasks/abcd2345/splits",
			`{"onBehalfOf":"` + who + `","decision":"decline","proof":"signed"}`, RetryResult{Result: "split_declined"}},
		{ChatTaskAct{Kind: "amend", Task: "abcd2345", OnBehalfOf: who, Check: true, Text: "also the CLI", Proof: "signed"},
			`{"result":"amend_allowed"}`, "/v1/tasks/abcd2345/amends",
			`{"onBehalfOf":"` + who + `","check":true,"text":"also the CLI","proof":"signed"}`, RetryResult{Result: "amend_allowed"}},
		{ChatTaskAct{Kind: "amend", Task: "abcd2345", OnBehalfOf: who, Seq: 42, Text: "also the CLI", Proof: "signed"},
			`{"result":"amended","mirror":"pending"}`, "/v1/tasks/abcd2345/amends",
			`{"onBehalfOf":"` + who + `","seq":42,"text":"also the CLI","proof":"signed"}`, RetryResult{Result: "amended", Mirror: "pending"}},
	} {
		answer = c.answer
		got, err := f.ChatAct(t.Context(), c.act, "tok")
		if err != nil || path != c.path || raw != c.body || got != c.want {
			t.Errorf("%s %s: %+v %v %q %q", c.act.Kind, c.act.Decision, got, err, path, raw)
		}
	}
	// An amended answer whose mirror is outside the closed list is not an answer.
	answer = `{"result":"amended","mirror":"maybe"}`
	if _, err := f.ChatAct(t.Context(), ChatTaskAct{Kind: "amend", Task: "abcd2345", OnBehalfOf: who, Seq: 1, Text: "x",
		Proof: "signed"}, "tok"); err == nil {
		t.Error("an unknown mirror was accepted")
	}
	for _, bad := range []ChatTaskAct{
		{Kind: "plan", Task: "abcd2345", Decision: "merge", Proof: "signed"},
		{Kind: "split", Task: "abcd2345", Decision: "approve", Proof: "signed"},
		{Kind: "amend", Task: "abcd2345", Text: "x", Proof: "signed"},                      // neither check nor seq
		{Kind: "amend", Task: "abcd2345", Text: "x", Check: true, Seq: 3, Proof: "signed"}, // both
	} {
		if _, err := f.ChatAct(t.Context(), bad, "tok"); err == nil {
			t.Errorf("%+v: no error", bad)
		}
	}
	// The factory's task_ended refusal is read back as its code.
	srv409 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":"task_ended"}`))
	}))
	defer srv409.Close()
	_, err := Factory{URL: srv409.URL}.ChatAct(t.Context(), ChatTaskAct{Kind: "amend", Task: "abcd2345", OnBehalfOf: who,
		Check: true, Proof: "signed"}, "tok")
	var refused ErrRefused
	if !errors.As(err, &refused) || refused.Reason != "task_ended" {
		t.Fatalf("task_ended: %v", err)
	}
}

// The amendment's mirror call waits on the factory's in-request retries (three bounded attempts,
// 22.5 s worst case): its client outlasts them, header wait included; every other call keeps the
// factory client's own bound.
func TestAmendMirrorClientOutlastsTheFactoryRetries(t *testing.T) {
	for _, mirror := range []bool{false, true} {
		hc, err := Factory{}.clientFor(mirror)
		if err != nil {
			t.Fatal(err)
		}
		tr, ok := hc.Transport.(*http.Transport)
		if !ok {
			t.Fatalf("transport %T", hc.Transport)
		}
		long := hc.Timeout >= AmendMirrorTimeout && tr.ResponseHeaderTimeout >= AmendMirrorTimeout
		if long != mirror {
			t.Errorf("mirror %v: timeout %v, header wait %v", mirror, hc.Timeout, tr.ResponseHeaderTimeout)
		}
	}
	if AmendMirrorTimeout < 25*time.Second {
		t.Fatalf("AmendMirrorTimeout = %v, under the factory's 22.5 s worst case plus slack", AmendMirrorTimeout)
	}
}
