// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/mcpwire"
)

// modern is a 2026-07-28 request's params: p with the revision in _meta.
func modern(p map[string]any) map[string]any {
	if p == nil {
		p = map[string]any{}
	}
	p["_meta"] = map[string]any{
		"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		"io.modelcontextprotocol/clientInfo":         map[string]string{"name": "claude-code", "version": "test"},
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	}
	return p
}

// stdio has no headers: the relay writes the ones the HTTP transport requires from the message.
func TestRelayMirrorsAModernMessageIntoTheHeaders(t *testing.T) {
	b := newMCPBroker(t)
	s := relayTo(t, b, tok)
	s.request(t, 1, "tools/list", modern(nil))
	s.request(t, 2, "tools/call", modern(map[string]any{"name": "task", "arguments": map[string]any{"task": "aaaaaaaa"}}))
	s.request(t, 3, "resources/read", modern(map[string]any{"uri": "skill://maku-handoff/SKILL.md"}))
	s.request(t, 4, "prompts/get", modern(map[string]any{"name": "handoff"}))
	_, headers := b.seen()
	for i, want := range []struct{ method, name string }{
		{"tools/list", ""}, {"tools/call", "task"}, {"resources/read", "skill://maku-handoff/SKILL.md"}, {"prompts/get", "handoff"},
	} {
		h := headers[i]
		if h.Get("MCP-Protocol-Version") != "2026-07-28" || h.Get("Mcp-Method") != want.method || h.Get("Mcp-Name") != want.name {
			t.Errorf("%s: version %q, method %q, name %q", want.method, h.Get("MCP-Protocol-Version"), h.Get("Mcp-Method"), h.Get("Mcp-Name"))
		}
	}
}

// An initialize-generation message keeps today's one header: the revision initialize settled on.
func TestRelayKeepsTheSettledVersionForAnOlderClient(t *testing.T) {
	b := newMCPBroker(t)
	s := relayTo(t, b, tok)
	s.request(t, 1, "initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}})
	s.request(t, 2, "tools/list", map[string]any{})
	_, headers := b.seen()
	if h := headers[1]; h.Get("MCP-Protocol-Version") != "2025-11-25" || h.Get("Mcp-Method") != "" {
		t.Fatalf("version %q, method %q", h.Get("MCP-Protocol-Version"), h.Get("Mcp-Method"))
	}
}

func TestHeaderValue(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"plain ASCII passes":               {"get_weather", "get_weather"},
		"a URI passes":                     {"skill://maku-handoff/SKILL.md", "skill://maku-handoff/SKILL.md"},
		"non-ASCII is wrapped":             {"Hello, 世界", "=?base64?SGVsbG8sIOS4lueVjA==?="},
		"padding spaces are wrapped":       {" padded ", "=?base64?IHBhZGRlZCA=?="},
		"a newline is wrapped":             {"line1\nline2", "=?base64?bGluZTEKbGluZTI=?="},
		"a sentinel look-alike is wrapped": {"=?base64?literal?=", "=?base64?PT9iYXNlNjQ/bGl0ZXJhbD89?="},
	} {
		t.Run(name, func(t *testing.T) {
			if got := headerValue(c.in); got != c.want {
				t.Fatalf("%q, want %q", got, c.want)
			}
		})
	}
}

// A modern broker answers an unknown method with 404 and a JSON-RPC error: that is an answer to
// relay, not a broker without /mcp.
func TestRelayPassesAModernMethodNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m message
		_ = json.NewDecoder(r.Body).Decode(&m)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "method not found: nope"}})
	}))
	t.Cleanup(srv.Close)
	s := relayTo(t, &mcpBroker{srv: srv}, tok)
	out := s.request(t, 1, "nope", modern(nil))
	e, _ := out["error"].(map[string]any)
	if e == nil || e["code"] != float64(-32601) {
		t.Fatalf("%v", out)
	}
	// A 404 with no JSON-RPC body is still a broker with /mcp off.
	plain := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(plain.Close)
	s = relayTo(t, &mcpBroker{srv: plain}, tok)
	out = s.request(t, 1, "tools/call", map[string]any{"name": "task"})
	res, _ := out["result"].(map[string]any)
	sc, _ := res["structuredContent"].(map[string]any)
	if res["isError"] != true || sc["code"] != string(causeTurnedOff) {
		t.Fatalf("%v", out)
	}
}

// resultText is a tools/call answer's first text.
func resultText(out map[string]any) string {
	res, _ := out["result"].(map[string]any)
	content, _ := res["content"].([]any)
	if len(content) == 0 {
		return ""
	}
	text, _ := content[0].(map[string]any)["text"].(string)
	return text
}

// newBrokerTools is the list of a broker that serves the developer loop itself, in its fixed order.
func newBrokerTools() []any {
	var tools []any
	for _, n := range []string{"start", "wait", "answer", "cancel", "task", "inbox", "handoff"} {
		tools = append(tools, map[string]any{"name": n, "description": "the broker's " + n, "inputSchema": map[string]any{"type": "object"}})
	}
	return tools
}

// toolNames is a tools/list answer's names, in order.
func toolNames(t *testing.T, out map[string]any) []string {
	t.Helper()
	res, _ := out["result"].(map[string]any)
	list, ok := res["tools"].([]any)
	if !ok {
		t.Fatalf("no tools: %v", out)
	}
	var names []string
	for _, raw := range list {
		names = append(names, fmt.Sprint(raw.(map[string]any)["name"]))
	}
	return names
}

// D12: the four tools are the broker's. The relay forwards each call once, as the client sent it.
func TestRelayForwardsTheDeveloperLoop(t *testing.T) {
	b := newMCPBroker(t)
	b.tools = newBrokerTools()
	s := relayTo(t, b, tok)
	for i, name := range []string{"start", "wait", "answer", "cancel"} {
		args := map[string]any{"task": "#42", "note": name}
		if out := s.request(t, i+1, "tools/call", map[string]any{"name": name, "arguments": args}); out["error"] != nil {
			t.Fatalf("%s: %v", name, out)
		}
	}
	// One request to the broker per call: no rooms_list to resolve the reference, no handoff_check.
	if methods, _ := b.seen(); len(methods) != 4 {
		t.Fatalf("the broker saw %v, want one request per call", methods)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.calls) != 4 {
		t.Fatalf("the broker saw %+v, want one call per tool", b.calls)
	}
	for i, name := range []string{"start", "wait", "answer", "cancel"} {
		// The reference goes as typed: the broker resolves it now.
		if c := b.calls[i]; c.Name != name || c.Args["task"] != "#42" || c.Args["note"] != name {
			t.Errorf("call %d: %+v", i, c)
		}
	}
}

// The list is the broker's, as it is; --advanced appends the tools that work on this machine.
func TestRelayListsTheBrokersToolsThenItsOwn(t *testing.T) {
	want := []string{"start", "wait", "answer", "cancel", "task", "inbox", "handoff"}
	for name, c := range map[string]struct {
		advanced bool
		local    []string
	}{
		"by default":      {false, nil},
		"with --advanced": {true, []string{"room_checkout", "room_resume", "coordination_checkout", "coordination_open"}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newMCPBroker(t)
			b.tools = newBrokerTools()
			s := relayTo(t, b, tok, func(r *Relay) { r.Advanced = c.advanced })
			out := s.request(t, 1, "tools/list", map[string]any{})
			if got := toolNames(t, out); !slices.Equal(got, append(slices.Clone(want), c.local...)) {
				t.Fatalf("%v", got)
			}
			first := out["result"].(map[string]any)["tools"].([]any)[0].(map[string]any)
			if first["description"] != "the broker's start" {
				t.Errorf("the relay rewrote the broker's entry: %v", first)
			}
		})
	}
}

// The relay polled tasks/get and blocked tasks/result for its client. The client follows its own
// task now: one request in, one request out.
func TestRelayForwardsTasksResultOnce(t *testing.T) {
	b := newMCPBroker(t)
	b.polls = 3
	s := relayTo(t, b, tok)
	s.request(t, 1, "tasks/result", map[string]any{"taskId": "tail.x"})
	if methods, _ := b.seen(); !slices.Equal(methods, []string{"tasks/result"}) {
		t.Fatalf("the broker saw %v", methods)
	}
}

// The relay sends the client no request of its own: no roots/list, no elicitation/create. A client
// that declares both gets answers and nothing else.
func TestRelayAsksTheClientNothing(t *testing.T) {
	b := newMCPBroker(t)
	b.tools = newBrokerTools()
	s := relayTo(t, b, tok, func(r *Relay) { r.Advanced = true; r.Workspace = t.TempDir() })
	s.request(t, 1, "initialize", map[string]any{"protocolVersion": "2025-11-25",
		"capabilities": map[string]any{"roots": map[string]any{}, "elicitation": map[string]any{"form": map[string]any{}, "url": map[string]any{}}}})
	for i, call := range []map[string]any{
		{"name": "handoff", "arguments": map[string]any{"text": "fix the dead link"}},
		{"name": "start", "arguments": map[string]any{"id": "h1"}},
		{"name": "room_checkout", "arguments": map[string]any{"room": "aaaaaaaa"}},
	} {
		out := s.request(t, i+2, "tools/call", call)
		if out["method"] != nil {
			t.Fatalf("the relay asked the client %v", out)
		}
	}
	select {
	case m := <-s.lines:
		t.Fatalf("an unasked message: %v", m)
	case <-time.After(100 * time.Millisecond):
	}
}

// The older-broker rule: a broker that does not serve start yet says "unknown tool", and the relay
// has no copy to fall back to. It says so in one line the model can show.
func TestRelayNamesAnOlderBroker(t *testing.T) {
	b := newMCPBroker(t)
	b.tools = []any{map[string]any{"name": "handoff"}, map[string]any{"name": "task"}, map[string]any{"name": "inbox"}}
	s := relayTo(t, b, tok)
	for i, name := range []string{"start", "wait", "answer", "cancel"} {
		out := s.request(t, i+1, "tools/call", map[string]any{"name": name, "arguments": map[string]any{}})
		res, _ := out["result"].(map[string]any)
		if res["isError"] != true || !strings.HasPrefix(resultText(out), "broker_too_old: ") || !strings.Contains(resultText(out), name) {
			t.Errorf("%s: %v", name, out)
		}
	}
	// Any other unknown tool keeps the broker's own error.
	out := s.request(t, 9, "tools/call", map[string]any{"name": "nope"})
	if e, _ := out["error"].(map[string]any); e == nil || e["code"] != float64(-32602) {
		t.Fatalf("%v", out)
	}
	// And the list offers nothing the broker lacks.
	if got := toolNames(t, s.request(t, 10, "tools/list", map[string]any{})); !slices.Equal(got, []string{"handoff", "task", "inbox"}) {
		t.Fatalf("%v", got)
	}
}

// A local tool's result on a 2026-07-28 call says it is complete, as every result of that revision.
func TestRelayLocalResultIsCompleteOnAModernCall(t *testing.T) {
	b := newMCPBroker(t)
	s := relayTo(t, b, tok, func(r *Relay) {
		r.handlers = map[string]localTool{"room_checkout": func(context.Context, *Relay, localCall) any {
			return mcpwire.ToolError("refused: test")
		}}
	})
	out := s.request(t, 1, "tools/call", modern(map[string]any{"name": "room_checkout", "arguments": map[string]any{}}))
	if res, _ := out["result"].(map[string]any); res["resultType"] != "complete" || res["isError"] != true {
		t.Fatalf("%v", out)
	}
	out = s.request(t, 2, "tools/call", map[string]any{"name": "room_checkout", "arguments": map[string]any{}})
	if res, _ := out["result"].(map[string]any); res["resultType"] != nil {
		t.Fatalf("an initialize-generation result gained a field: %v", out)
	}
}
