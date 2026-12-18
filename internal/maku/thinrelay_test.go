// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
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
