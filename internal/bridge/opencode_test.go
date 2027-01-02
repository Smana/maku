// SPDX-License-Identifier: Apache-2.0

package bridge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/wire"
)

type fakeOpenCodeServer struct {
	mu          sync.Mutex
	sessionID   string
	password    string
	outcome     string
	variant     string
	active      bool
	messages    []json.RawMessage
	permissions []map[string]any
	jobs        []map[string]any
	prompts     []map[string]any
	replies     []map[string]any
	interrupted int
	killedShell []string
	killedChild []string
}

func (f *fakeOpenCodeServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.password != "" {
			want := "Basic " + base64.StdEncoding.EncodeToString([]byte("opencode:"+f.password))
			if r.Header.Get("Authorization") != want {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/session/active":
			active := map[string]any{}
			if f.active {
				active[f.sessionID] = map[string]string{"type": "running"}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": active})
		case r.Method == http.MethodGet && r.URL.Path == "/api/session/"+f.sessionID:
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"id":      f.sessionID,
				"outcome": f.outcome,
				"model":   map[string]string{"providerID": "maku", "id": "agent-default", "variant": f.variant},
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/session/"+f.sessionID+"/message":
			q := r.URL.Query()
			if q.Get("cursor") != "" && q.Get("order") != "" {
				http.Error(w, `{"_tag":"InvalidCursorError","message":"Cursor cannot be combined with order"}`, http.StatusBadRequest)
				return
			}
			if q.Get("cursor") == "page-end" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data":   []json.RawMessage{},
					"cursor": map[string]any{"next": nil},
				})
				return
			}
			var next any
			if len(f.messages) > 0 {
				next = "page-end"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":   f.messages,
				"cursor": map[string]any{"next": next},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/session/"+f.sessionID+"/prompt":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.prompts = append(f.prompts, body)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"id": "inb_1"}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/session/"+f.sessionID+"/permission":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": f.permissions})
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/session/"+f.sessionID+"/permission/") && strings.HasSuffix(r.URL.Path, "/reply"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			body["path"] = r.URL.Path
			f.replies = append(f.replies, body)
			f.permissions = nil
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]bool{"ok": true}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/session/"+f.sessionID+"/interrupt":
			f.interrupted++
			f.active = false
			f.outcome = "interrupted"
			_ = json.NewEncoder(w).Encode(map[string]any{"interrupted": true})
		case r.Method == http.MethodGet && r.URL.Path == "/api/experimental/job":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": f.jobs})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/shell/"):
			f.killedShell = append(f.killedShell, strings.TrimPrefix(r.URL.Path, "/api/shell/"))
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/session/") && strings.HasSuffix(r.URL.Path, "/interrupt"):
			child := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/session/"), "/interrupt")
			f.killedChild = append(f.killedChild, child)
			_ = json.NewEncoder(w).Encode(map[string]any{"interrupted": true})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func setupOpenCodeFiles(t *testing.T, sid, pw string) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	sf := filepath.Join(dir, ".agent-opencode-session-id")
	pf := filepath.Join(dir, ".agent-opencode-password")
	tf := filepath.Join(dir, ".agent-opencode-terminal.json")
	if sid != "" {
		if err := os.WriteFile(sf, []byte(sid+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if pw != "" {
		if err := os.WriteFile(pf, []byte(pw+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return sf, pf, tf
}

func TestOpenCodeToolMapsToTheExistingRoomShape(t *testing.T) {
	b, err := os.ReadFile("testdata/opencode-tool.json")
	if err != nil {
		t.Fatal(err)
	}
	var msgs []json.RawMessage
	if err := json.Unmarshal(b, &msgs); err != nil {
		t.Fatal(err)
	}
	raws := normalizeOpenCode(msgs[0])
	if len(raws) != 2 {
		t.Fatalf("got %d raw events, want 2 (action + observation)", len(raws))
	}
	mapped := Map(raws[0], runID)
	if len(mapped) != 2 || mapped[0].Type != envelope.Message || mapped[1].Type != envelope.ToolCall {
		t.Fatalf("mapped action = %+v, want [message, tool_call]", mapped)
	}
	var p envelope.ToolCallPayload
	if err := json.Unmarshal(mapped[1].Payload, &p); err != nil {
		t.Fatal(err)
	}
	if p.CallID != "call-1" || p.Tool != "shell" {
		t.Fatalf("tool_call = %+v", p)
	}
	c := Classifier{Branch: "agent/3kq7x2ma"}
	if got := c.Classify(p.Tool, p.Args, p.Risk); got != ForgePush {
		t.Fatalf("Classify(shell git push) = %q, want %q", got, ForgePush)
	}
	obs := Map(raws[1], runID)
	if len(obs) != 1 || obs[0].Type != envelope.ToolResult {
		t.Fatalf("mapped obs = %+v", obs)
	}
}

func TestOpenCodeUnknownMalformedAndOversizeStayBounded(t *testing.T) {
	unknown := normalizeOpenCode(json.RawMessage(`{"id":"m1","type":"future_kind","secret":"never-leak"}`))
	if len(unknown) != 1 {
		t.Fatalf("unknown len = %d", len(unknown))
	}
	mapped := Map(unknown[0], runID)
	if len(mapped) != 1 || mapped[0].Type != envelope.StateChanged ||
		!strings.Contains(string(mapped[0].Payload), `"harnessKind":"future_kind"`) ||
		strings.Contains(string(mapped[0].Payload), "never-leak") {
		t.Fatalf("unknown mapped = %+v", mapped)
	}

	malformed := normalizeOpenCode(json.RawMessage(`{"type":"user","text":"missing id"}`))
	if len(malformed) != 1 || !malformed[0].Malformed {
		t.Fatalf("malformed = %+v", malformed)
	}
	mm := Map(malformed[0], runID)
	if len(mm) != 1 || !strings.Contains(string(mm[0].Payload), `"harnessKind":"malformed"`) {
		t.Fatalf("malformed mapped = %+v", mm)
	}

	huge := strings.Repeat("x", envelope.MaxPayload+4096)
	rawOversize, _ := json.Marshal(map[string]any{
		"id":   "m2",
		"type": "assistant",
		"content": []map[string]any{{
			"type": "tool", "id": "c-big", "name": "shell",
			"state": map[string]any{
				"status":  "completed",
				"input":   map[string]string{"command": huge},
				"content": []map[string]string{{"type": "text", "text": huge}},
			},
		}},
	})
	evs := normalizeOpenCode(rawOversize)
	for _, e := range evs {
		for _, m := range Map(e, runID) {
			if len(m.Payload) > envelope.MaxPayload {
				t.Fatalf("mapped payload %s exceeded MaxPayload: %d", m.Type, len(m.Payload))
			}
		}
	}
}

func TestOpenCodeReplaySkipsAcknowledgedEventsAndDeduplicates(t *testing.T) {
	ctx := bounded(t)
	f := &fakeOpenCodeServer{
		sessionID: "ses_abc123",
		password:  "secret-pw",
		active:    true,
		messages: []json.RawMessage{
			json.RawMessage(`{"id":"m1","type":"user","text":"hello"}`),
			json.RawMessage(`{"id":"m2","type":"assistant","content":[{"type":"text","text":"working"}]}`),
			json.RawMessage(`{"id":"m2","type":"assistant","content":[{"type":"text","text":"working"}]}`), // duplicate
			json.RawMessage(`{"id":"m3","type":"assistant","content":[{"type":"text","text":"done"}]}`),
		},
	}
	srv := f.start(t)
	sf, pf, tf := setupOpenCodeFiles(t, f.sessionID, f.password)
	h := NewOpenCodeHarnessWithFiles(srv.URL, sf, pf, tf)

	cur, err := h.Skip(ctx, 2)
	if err != nil || cur.Count != 2 || cur.LastID != "m2:assistant" {
		t.Fatalf("Skip(2) = %+v, %v", cur, err)
	}
	evs, next, err := h.Next(ctx, cur)
	if err != nil || !slices.Equal(ids(evs), []string{"m3:assistant"}) || next.Count != 3 {
		t.Fatalf("Next after Skip = %v %+v %v", ids(evs), next, err)
	}
	// Idle poll returns nothing and holds cursor.
	again, still, err := h.Next(ctx, next)
	if err != nil || len(again) != 0 || still != next {
		t.Fatalf("idle Next = %v %+v %v", ids(again), still, err)
	}
	// Missing cursor ID returns ErrCursorLost.
	if _, _, err := h.Next(ctx, Cursor{LastID: "missing", Count: 1}); !errors.Is(err, ErrCursorLost) {
		t.Fatalf("missing cursor err = %v, want ErrCursorLost", err)
	}
}

func TestOpenCodeMissingOrInvalidSessionFileIs404(t *testing.T) {
	ctx := bounded(t)
	sf, pf, tf := setupOpenCodeFiles(t, "", "pw")
	h := NewOpenCodeHarnessWithFiles("http://127.0.0.1:1", sf, pf, tf)
	if err := h.Ready(ctx); err == nil {
		t.Fatal("missing session file should fail Ready")
	} else if se, ok := errors.AsType[*StatusError](err); !ok || se.Code != http.StatusNotFound {
		t.Fatalf("got %v, want 404 StatusError", err)
	}
	if err := os.WriteFile(sf, []byte("../evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.Ready(ctx); err == nil {
		t.Fatal("invalid session id should fail Ready")
	}
}

func TestOpenCodeStatusPermissionsSteeringInterruptAndStuckPrecedence(t *testing.T) {
	ctx := bounded(t)
	f := &fakeOpenCodeServer{
		sessionID:   "ses_ctrl01",
		password:    "pw-ctrl",
		active:      true,
		variant:     "medium",
		permissions: []map[string]any{{"id": "perm_1", "action": "shell", "resources": []string{"git push"}}},
		jobs: []map[string]any{
			{"kind": "shell", "status": "running", "shellID": "sh_1"},
			{"kind": "subagent", "status": "running", "childSessionID": "ses_child1"},
		},
	}
	srv := f.start(t)
	sf, pf, tf := setupOpenCodeFiles(t, f.sessionID, f.password)
	h := NewOpenCodeHarnessWithFiles(srv.URL, sf, pf, tf)

	if err := h.AlwaysConfirm(ctx); err != nil {
		t.Fatalf("AlwaysConfirm: %v", err)
	}
	c, err := h.Conversation(ctx)
	if err != nil || c.Status != statusWaiting || c.Effort != "medium" {
		t.Fatalf("waiting Conversation = %+v, %v", c, err)
	}
	// Run while active returns 409.
	if err := h.Run(ctx); err == nil {
		t.Fatal("Run while active should return 409")
	} else if se, ok := errors.AsType[*StatusError](err); !ok || se.Code != http.StatusConflict {
		t.Fatalf("Run err = %v, want 409", err)
	}
	// Respond rejects with reason, never sending "always".
	if err := h.Respond(ctx, false, "denied by policy"); err != nil {
		t.Fatalf("Respond reject: %v", err)
	}
	if len(f.replies) != 1 || f.replies[0]["decision"] != "reject" || f.replies[0]["message"] != "denied by policy" {
		t.Fatalf("replies = %+v", f.replies)
	}
	// Steering sends via prompt (queue when run=false).
	if err := h.Message(ctx, "queued note", false); err != nil {
		t.Fatalf("Message queue: %v", err)
	}
	if err := h.Send(ctx, "steer now"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if len(f.prompts) != 2 || f.prompts[0]["delivery"] != "queue" || f.prompts[1]["text"] != "steer now" {
		t.Fatalf("prompts = %+v", f.prompts)
	}
	// Interrupt stops session AND owned shell/subagent jobs.
	if err := h.Interrupt(ctx); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	if f.interrupted != 1 || !slices.Equal(f.killedShell, []string{"sh_1"}) || !slices.Equal(f.killedChild, []string{"ses_child1"}) {
		t.Fatalf("interrupt side effects: int=%d shells=%v children=%v", f.interrupted, f.killedShell, f.killedChild)
	}
	c, err = h.Conversation(ctx)
	if err != nil || c.Status != statusPaused {
		t.Fatalf("after interrupt Conversation = %+v, %v", c, err)
	}
	// Invalid terminal marker does NOT change status.
	if err := os.WriteFile(tf, []byte(`{"reason":"stuck","pattern":"unknown_pattern"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := h.Conversation(ctx); err != nil || c.Status != statusPaused {
		t.Fatalf("invalid marker changed status to %+v, %v", c, err)
	}
	// Valid stuck marker takes precedence over interrupted/paused.
	if err := os.WriteFile(tf, []byte(`{"reason":"stuck","pattern":"repeated_action"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := h.Conversation(ctx); err != nil || c.Status != "stuck" {
		t.Fatalf("valid stuck marker Conversation = %+v, %v", c, err)
	}
}

func TestOpenCodeFinalReadMirrorsLastEventThroughBridge(t *testing.T) {
	f := &fakeOpenCodeServer{
		sessionID: "ses_final1",
		password:  "pw-final",
		outcome:   "succeeded",
		messages: []json.RawMessage{
			json.RawMessage(`{"id":"m1","type":"assistant","content":[{"type":"text","text":"all done"}]}`),
		},
	}
	srv := f.start(t)
	sf, pf, tf := setupOpenCodeFiles(t, f.sessionID, f.password)
	fb := &fakeBroker{}
	r := newRig(t, NewOpenCodeHarnessWithFiles(srv.URL, sf, pf, tf), fb)
	ctx, stop := r.run(t)
	res, err := r.b.FinalRead(ctx, "stalled")
	if err != nil {
		t.Fatalf("FinalRead: %v", err)
	}
	if res.Events != 1 || res.Unmirrored != 0 {
		t.Fatalf("FinalRead = %+v, want 1 event, 0 unmirrored", res)
	}
	stop()
	if !slices.ContainsFunc(fb.stored(wire.StreamEvents), func(it wire.Item) bool { return payloadHas(it, `"all done"`) }) {
		t.Fatalf("events = %+v, want final message mirrored", fb.stored(wire.StreamEvents))
	}
	if !slices.ContainsFunc(fb.stored(wire.StreamStatus), func(it wire.Item) bool { return payloadHas(it, `"harness_end"`) }) {
		t.Fatalf("status = %+v, want harness_end mirrored", fb.stored(wire.StreamStatus))
	}
}

func TestHarnessKindSelectsOpenCode(t *testing.T) {
	got, err := NewHarnessForKind(HarnessOpenCode, "http://127.0.0.1:8000", conv)
	if err != nil {
		t.Fatalf("NewHarnessForKind(opencode): %v", err)
	}
	if _, ok := got.(*OpenCodeHarness); !ok {
		t.Fatalf("got %T, want *OpenCodeHarness", got)
	}
}

func TestOpenCodeStatusFuncSuppliesSessionPasswordAndTerminal(t *testing.T) {
	f := &fakeOpenCodeServer{
		sessionID: "ses_remote1",
		password:  "pw-ephemeral-1",
		outcome:   "succeeded",
		active:    true,
		messages: []json.RawMessage{
			json.RawMessage(`{"id":"m1","type":"assistant","content":[{"type":"text","text":"via remote status"}]}`),
		},
	}
	srv := f.start(t)

	var (
		mu       sync.Mutex
		sid      = ""
		pw       = ""
		terminal = false
	)
	h := NewOpenCodeHarnessWithStatus(srv.URL, srv.Client(), func(_ context.Context) (string, string, bool, error) {
		mu.Lock()
		defer mu.Unlock()
		return sid, pw, terminal, nil
	})

	ctx := t.Context()
	// Before sessionID is reported, Ready returns 404.
	var se *StatusError
	if err := h.Ready(ctx); !errors.As(err, &se) || se.Code != http.StatusNotFound {
		t.Fatalf("Ready before sessionID = %v, want 404", err)
	}

	// Once StatusFunc reports sessionID + password, Ready, Conversation, and Next work with zero disk files.
	mu.Lock()
	sid, pw = f.sessionID, f.password
	mu.Unlock()

	if err := h.Ready(ctx); err != nil {
		t.Fatalf("Ready: %v", err)
	}
	c, err := h.Conversation(ctx)
	if err != nil || c.Status != statusRunning {
		t.Fatalf("Conversation = %+v, %v", c, err)
	}
	evs, _, err := h.Next(ctx, Cursor{})
	if err != nil || len(evs) != 1 {
		t.Fatalf("Next = %d events, %v", len(evs), err)
	}

	// Terminal flag from StatusFunc reports stuck immediately.
	mu.Lock()
	terminal = true
	mu.Unlock()
	if c, err := h.Conversation(ctx); err != nil || c.Status != "stuck" {
		t.Fatalf("Conversation when terminal = %+v, %v", c, err)
	}
}

func TestOpenCodeToolAddedAfterStreamingTextIsNotDropped(t *testing.T) {
	ctx := bounded(t)
	f := &fakeOpenCodeServer{
		sessionID: "ses_stream1",
		password:  "pw-stream1",
		active:    true,
		messages: []json.RawMessage{
			json.RawMessage(`{"id":"m1","type":"assistant","content":[{"type":"text","text":"Let me check that."}]}`),
		},
	}
	srv := f.start(t)
	sf, pf, tf := setupOpenCodeFiles(t, f.sessionID, f.password)
	h := NewOpenCodeHarnessWithFiles(srv.URL, sf, pf, tf)

	// Poll 1: streaming assistant text arrives before the tool call is added.
	evs, cur, err := h.Next(ctx, Cursor{})
	if err != nil || !slices.Equal(ids(evs), []string{"m1:assistant"}) || cur != (Cursor{LastID: "m1:assistant", Count: 1}) {
		t.Fatalf("poll 1 = %v %+v %v, want [m1:assistant] Count=1", ids(evs), cur, err)
	}

	// Poll 2: OpenCode mutates m1 in place, adding a running shell tool c1.
	// normalizeOpenCodeAssistant places m1:tool:c1:call before m1:assistant, so
	// slicing after c.LastID without canonical ordering would permanently drop it.
	f.mu.Lock()
	f.messages[0] = json.RawMessage(`{"id":"m1","type":"assistant","content":[
		{"type":"text","text":"Let me check that."},
		{"type":"tool","id":"c1","name":"shell","state":{"status":"running","input":{"command":"git status"}}}
	]}`)
	f.mu.Unlock()

	evs, next, err := h.Next(ctx, cur)
	if err != nil || !slices.Equal(ids(evs), []string{"m1:tool:c1:call"}) || next != (Cursor{LastID: "m1:tool:c1:call", Count: 2}) {
		t.Fatalf("poll 2 = %v %+v %v, want [m1:tool:c1:call] Count=2", ids(evs), next, err)
	}
	// Idle poll returns nothing and holds cursor.
	again, still, err := h.Next(ctx, next)
	if err != nil || len(again) != 0 || still != next {
		t.Fatalf("idle poll = %v %+v %v", ids(again), still, err)
	}
}

func TestOpenCodeToolResultAfterAssistantTextAndParallelTools(t *testing.T) {
	t.Run("text and tool completes in place", func(t *testing.T) {
		ctx := bounded(t)
		f := &fakeOpenCodeServer{
			sessionID: "ses_obs1",
			password:  "pw-obs1",
			active:    true,
			messages: []json.RawMessage{
				json.RawMessage(`{"id":"m1","type":"assistant","content":[
					{"type":"tool","id":"c1","name":"shell","state":{"status":"running","input":{"command":"ls"}}},
					{"type":"text","text":"Running ls."}
				]}`),
			},
		}
		srv := f.start(t)
		sf, pf, tf := setupOpenCodeFiles(t, f.sessionID, f.password)
		h := NewOpenCodeHarnessWithFiles(srv.URL, sf, pf, tf)

		evs, cur, err := h.Next(ctx, Cursor{})
		if err != nil || !slices.Equal(ids(evs), []string{"m1:tool:c1:call", "m1:assistant"}) || cur.Count != 2 {
			t.Fatalf("poll 1 = %v %+v %v", ids(evs), cur, err)
		}

		f.mu.Lock()
		f.messages[0] = json.RawMessage(`{"id":"m1","type":"assistant","content":[
			{"type":"tool","id":"c1","name":"shell","state":{"status":"completed","input":{"command":"ls"},"content":[{"type":"text","text":"ok"}]}},
			{"type":"text","text":"Running ls."}
		]}`)
		f.mu.Unlock()

		evs, next, err := h.Next(ctx, cur)
		if err != nil || !slices.Equal(ids(evs), []string{"m1:tool:c1:obs"}) || next != (Cursor{LastID: "m1:tool:c1:obs", Count: 3}) {
			t.Fatalf("poll 2 = %v %+v %v, want [m1:tool:c1:obs] Count=3", ids(evs), next, err)
		}
	})

	t.Run("parallel tools c1 completes while c2 stays running", func(t *testing.T) {
		ctx := bounded(t)
		f := &fakeOpenCodeServer{
			sessionID: "ses_obs2",
			password:  "pw-obs2",
			active:    true,
			messages: []json.RawMessage{
				json.RawMessage(`{"id":"m1","type":"assistant","content":[
					{"type":"tool","id":"c1","name":"shell","state":{"status":"running","input":{"command":"cmd1"}}},
					{"type":"tool","id":"c2","name":"shell","state":{"status":"running","input":{"command":"cmd2"}}}
				]}`),
			},
		}
		srv := f.start(t)
		sf, pf, tf := setupOpenCodeFiles(t, f.sessionID, f.password)
		h := NewOpenCodeHarnessWithFiles(srv.URL, sf, pf, tf)

		evs, cur, err := h.Next(ctx, Cursor{})
		if err != nil || !slices.Equal(ids(evs), []string{"m1:tool:c1:call", "m1:tool:c2:call"}) || cur.Count != 2 {
			t.Fatalf("poll 1 = %v %+v %v", ids(evs), cur, err)
		}

		f.mu.Lock()
		f.messages[0] = json.RawMessage(`{"id":"m1","type":"assistant","content":[
			{"type":"tool","id":"c1","name":"shell","state":{"status":"completed","input":{"command":"cmd1"},"content":[{"type":"text","text":"out1"}]}},
			{"type":"tool","id":"c2","name":"shell","state":{"status":"running","input":{"command":"cmd2"}}}
		]}`)
		f.mu.Unlock()

		evs, next, err := h.Next(ctx, cur)
		if err != nil || !slices.Equal(ids(evs), []string{"m1:tool:c1:obs"}) || next != (Cursor{LastID: "m1:tool:c1:obs", Count: 3}) {
			t.Fatalf("poll 2 = %v %+v %v, want [m1:tool:c1:obs] Count=3", ids(evs), next, err)
		}

		f.mu.Lock()
		f.messages[0] = json.RawMessage(`{"id":"m1","type":"assistant","content":[
			{"type":"tool","id":"c1","name":"shell","state":{"status":"completed","input":{"command":"cmd1"},"content":[{"type":"text","text":"out1"}]}},
			{"type":"tool","id":"c2","name":"shell","state":{"status":"completed","input":{"command":"cmd2"},"content":[{"type":"text","text":"out2"}]}}
		]}`)
		f.mu.Unlock()

		evs, final, err := h.Next(ctx, next)
		if err != nil || !slices.Equal(ids(evs), []string{"m1:tool:c2:obs"}) || final != (Cursor{LastID: "m1:tool:c2:obs", Count: 4}) {
			t.Fatalf("poll 3 = %v %+v %v, want [m1:tool:c2:obs] Count=4", ids(evs), final, err)
		}
	})
}

func TestOpenCodeConfirmerSettlesToolAfterStreamingText(t *testing.T) {
	f := &fakeOpenCodeServer{
		sessionID: "ses_confirm1",
		password:  "pw-confirm1",
		active:    true,
		messages: []json.RawMessage{
			json.RawMessage(`{"id":"m1","type":"assistant","content":[{"type":"text","text":"Checking repo status."}]}`),
		},
	}
	srv := f.start(t)
	sf, pf, tf := setupOpenCodeFiles(t, f.sessionID, f.password)
	fb := &fakeBroker{resume: wire.Resume{Approvals: wire.ApprovalPolicy{Profile: "attended"}}}
	r := newRig(t, NewOpenCodeHarnessWithFiles(srv.URL, sf, pf, tf), fb)
	c := confirming(r)

	var (
		rawMu   sync.Mutex
		rawSeen []string
	)
	r.b.OnRaw = func(e RawEvent) {
		rawMu.Lock()
		rawSeen = append(rawSeen, e.ID)
		rawMu.Unlock()
		c.Observe(e)
	}

	ctx, stop := r.run(t)
	eventually(ctx, t, "partial assistant text is mirrored", func() bool {
		return len(fb.stored(wire.StreamEvents)) == 1
	})

	// Mutate m1 in place with a running shell tool and park OpenCode waiting for permission.
	f.mu.Lock()
	f.messages[0] = json.RawMessage(`{"id":"m1","type":"assistant","content":[
		{"type":"text","text":"Checking repo status."},
		{"type":"tool","id":"c1","name":"shell","state":{"status":"running","input":{"command":"git status"}}}
	]}`)
	f.permissions = []map[string]any{{"id": "perm_1", "action": "shell", "resources": []string{"git status"}}}
	f.mu.Unlock()

	eventually(ctx, t, "Confirmer answers the pending permission after observing m1:tool:c1:call", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.replies) == 1
	})
	stop()

	rawMu.Lock()
	seen := slices.Clone(rawSeen)
	rawMu.Unlock()
	if !slices.Contains(seen, "m1:tool:c1:call") {
		t.Fatalf("OnRaw saw %v, want m1:tool:c1:call", seen)
	}

	f.mu.Lock()
	replies := slices.Clone(f.replies)
	f.mu.Unlock()
	wantPath := "/api/session/" + f.sessionID + "/permission/perm_1/reply"
	if len(replies) != 1 || replies[0]["path"] != wantPath || replies[0]["decision"] != "once" {
		t.Fatalf("permission replies = %+v, want single 'once' reply to %s", replies, wantPath)
	}
	if !slices.ContainsFunc(fb.stored(wire.StreamEvents), func(it wire.Item) bool {
		return it.Type == envelope.ToolCall && payloadHas(it, `"callId":"c1"`)
	}) {
		t.Fatalf("events = %+v, want tool_call c1 mirrored", fb.stored(wire.StreamEvents))
	}
}

func TestOpenCodeBackpressureCursorAndAheadStayConsistent(t *testing.T) {
	ctx := bounded(t)
	f := &fakeOpenCodeServer{
		sessionID: "ses_bp1",
		password:  "pw-bp1",
		active:    true,
		messages: []json.RawMessage{
			json.RawMessage(`{"id":"m0","type":"user","text":"run tests"}`),
		},
	}
	srv := f.start(t)
	sf, pf, tf := setupOpenCodeFiles(t, f.sessionID, f.password)
	h := NewOpenCodeHarnessWithFiles(srv.URL, sf, pf, tf)

	// Both cursors start past m0:user before backpressure begins.
	evs, base, err := h.Next(ctx, Cursor{})
	if err != nil || !slices.Equal(ids(evs), []string{"m0:user"}) {
		t.Fatalf("base = %v %+v %v", ids(evs), base, err)
	}
	ahead, cursor := base, base
	var aheadIDs []string

	// Advance ahead across m1 mutating in place: text -> tool:call -> tool:obs.
	stages := []json.RawMessage{
		json.RawMessage(`{"id":"m1","type":"assistant","content":[{"type":"text","text":"Running tests."}]}`),
		json.RawMessage(`{"id":"m1","type":"assistant","content":[
			{"type":"text","text":"Running tests."},
			{"type":"tool","id":"c1","name":"shell","state":{"status":"running","input":{"command":"go test ./..."}}}
		]}`),
		json.RawMessage(`{"id":"m1","type":"assistant","content":[
			{"type":"text","text":"Running tests."},
			{"type":"tool","id":"c1","name":"shell","state":{"status":"completed","input":{"command":"go test ./..."},"content":[{"type":"text","text":"PASS"}]}}
		]}`),
	}
	for i, msg := range stages {
		f.mu.Lock()
		if len(f.messages) == 1 {
			f.messages = append(f.messages, msg)
		} else {
			f.messages[1] = msg
		}
		f.mu.Unlock()

		var got []RawEvent
		got, ahead, err = h.Next(ctx, ahead)
		if err != nil {
			t.Fatalf("ahead stage %d: %v", i, err)
		}
		aheadIDs = append(aheadIDs, ids(got)...)
	}

	// Now advance the lagging cursor from before m1.
	lagEvs, cursor, err := h.Next(ctx, cursor)
	if err != nil {
		t.Fatalf("lagging cursor Next: %v", err)
	}
	wantIDs := []string{"m1:assistant", "m1:tool:c1:call", "m1:tool:c1:obs"}
	if !slices.Equal(aheadIDs, wantIDs) {
		t.Fatalf("ahead IDs = %v, want %v", aheadIDs, wantIDs)
	}
	if !slices.Equal(ids(lagEvs), aheadIDs) || cursor != ahead {
		t.Fatalf("lagging cursor saw %v (%+v), ahead saw %v (%+v)", ids(lagEvs), cursor, aheadIDs, ahead)
	}
}

func TestOpenCodeCanonicalOrderPreservesMalformedAndSessionSwitch(t *testing.T) {
	ctx := bounded(t)
	f := &fakeOpenCodeServer{
		sessionID: "ses_mal1",
		password:  "pw-mal1",
		active:    true,
		messages: []json.RawMessage{
			json.RawMessage(`{"id":"m1","type":"assistant","content":[{"type":"text","text":"hi"}]}`),
			json.RawMessage(`{"type":"user","text":"missing id"}`),
		},
	}
	srv := f.start(t)
	sf, pf, tf := setupOpenCodeFiles(t, f.sessionID, f.password)
	h := NewOpenCodeHarnessWithFiles(srv.URL, sf, pf, tf)

	// Poll 1: keyed event followed by malformed event.
	evs, cur, err := h.Next(ctx, Cursor{})
	if err != nil || len(evs) != 2 || !evs[1].Malformed || cur != (Cursor{LastID: "m1:assistant", Count: 2, Unkeyed: 1}) {
		t.Fatalf("poll 1 = %+v %+v %v", evs, cur, err)
	}

	// Poll 2: m1 mutates in place adding a tool call before the trailing malformed event.
	f.mu.Lock()
	f.messages[0] = json.RawMessage(`{"id":"m1","type":"assistant","content":[
		{"type":"text","text":"hi"},
		{"type":"tool","id":"c1","name":"shell","state":{"status":"running","input":{"command":"pwd"}}}
	]}`)
	f.mu.Unlock()

	evs, next, err := h.Next(ctx, cur)
	if err != nil || !slices.Equal(ids(evs), []string{"m1:tool:c1:call"}) || next != (Cursor{LastID: "m1:tool:c1:call", Count: 3, Unkeyed: 0}) {
		t.Fatalf("poll 2 = %v %+v %v, want [m1:tool:c1:call] Count=3", ids(evs), next, err)
	}

	// Session switch resets canonical order so old cursor is lost and fresh cursor reads new session.
	f.mu.Lock()
	f.sessionID = "ses_mal2"
	f.messages = []json.RawMessage{
		json.RawMessage(`{"id":"m9","type":"user","text":"new session"}`),
	}
	f.mu.Unlock()
	if err := os.WriteFile(sf, []byte("ses_mal2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.Next(ctx, next); !errors.Is(err, ErrCursorLost) {
		t.Fatalf("old cursor after session switch = %v, want ErrCursorLost", err)
	}
	evs, fresh, err := h.Next(ctx, Cursor{})
	if err != nil || !slices.Equal(ids(evs), []string{"m9:user"}) || fresh != (Cursor{LastID: "m9:user", Count: 1}) {
		t.Fatalf("fresh session poll = %v %+v %v", ids(evs), fresh, err)
	}
}
