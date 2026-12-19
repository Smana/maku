// SPDX-License-Identifier: Apache-2.0

package maku

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/mcpwire"
)

// noToken is a developer whose login expired: the token file is gone, or its refresh was refused.
func noToken(context.Context) (string, error) { return "", errors.New("refresh failed") }

func texts(t *testing.T, res map[string]any) []string {
	t.Helper()
	result, ok := res["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", res)
	}
	var out []string
	for _, c := range result["content"].([]any) {
		out = append(out, fmt.Sprint(c.(map[string]any)["text"]))
	}
	return out
}

// setStatus makes the broker refuse every later request with status; 0 lets it answer again.
func (b *mcpBroker) setStatus(status int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.status = status
}

// A relay's failure is one of a closed set of causes; the broker's own JSON-RPC error is none.
func TestCauseOf(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want cause
	}{
		"no error":                        {nil, causeNone},
		"the broker's own JSON-RPC error": {relayed{json.RawMessage(`{"code":-32601}`)}, causeNone},
		"no token":                        {fmt.Errorf("%w: %w", errToken, errors.New("refresh failed")), causeSignedOut},
		"a refused token":                 {&Refusal{Op: "mcp", Code: http.StatusUnauthorized}, causeSignedOut},
		"an inactive user":                {&Refusal{Op: "mcp", Code: http.StatusUnauthorized, Reason: userInactive}, causeRefused},
		"a token that is not maku's":      {&Refusal{Op: "mcp", Code: http.StatusForbidden, Reason: mcpNeedsMaku}, causeWrongToken},
		"its older spelling":              {&Refusal{Op: "mcp", Code: http.StatusForbidden, Reason: mcpNeedsRoomctl}, causeWrongToken},
		"the route is off":                {&Refusal{Op: "mcp", Code: http.StatusNotFound}, causeTurnedOff},
		"a gateway error":                 {&Refusal{Op: "mcp", Code: http.StatusBadGateway}, causeUnreachable},
		"a transport error":               {fmt.Errorf("mcp: %w", errors.New("dial tcp: connection refused")), causeUnreachable},
		"another refusal":                 {&Refusal{Op: "mcp", Code: http.StatusForbidden}, causeRefused},
	} {
		t.Run(name, func(t *testing.T) {
			if got := causeOf(c.err); got != c.want {
				t.Fatalf("cause %q, want %q", got, c.want)
			}
		})
	}
}

// A tool call the broker did not answer reads as one sentence for the developer and a code for the
// model; any other request still reads as a JSON-RPC error.
func TestARefusedCallNamesItsCause(t *testing.T) {
	for name, c := range map[string]struct {
		status           int
		token            func(context.Context) (string, error)
		code, text, rpc  string
		wantNextToDoctor bool
	}{
		"no token":           {0, noToken, "signed_out_terminal", "**You are signed out of Maku.** Run `maku login` in a terminal", "not_logged_in", false},
		"a refused token":    {http.StatusUnauthorized, tok, "signed_out_terminal", "No restart is needed.", "not_logged_in", false},
		"the route is off":   {http.StatusNotFound, tok, "turned_off", "**Maku's tools are turned off on this deployment.**", "mcp_off", false},
		"the broker is down": {http.StatusServiceUnavailable, tok, "unreachable", "**Maku cannot be reached right now.**", "mcp: 503", true},
	} {
		t.Run(name, func(t *testing.T) {
			b := newMCPBroker(t)
			b.status = c.status
			s := relayTo(t, b, c.token)
			res := s.request(t, 1, "tools/call", map[string]any{"name": "rooms_list"})
			got, ok := res["result"].(map[string]any)
			if !ok || got["isError"] != true {
				t.Fatalf("a tool call reads it as a tool error: %v", res)
			}
			sc, _ := got["structuredContent"].(map[string]any)
			lines := texts(t, res)
			if sc["code"] != c.code || !strings.Contains(lines[0], c.text) {
				t.Fatalf("code %v, text %q; want %s and %q", sc["code"], lines, c.code, c.text)
			}
			if next, _ := sc["next"].(string); c.wantNextToDoctor != strings.Contains(next, "`maku doctor`") ||
				c.wantNextToDoctor != (len(lines) == 2 && lines[1] == "next: "+next) {
				t.Fatalf("next %q in %q", next, lines)
			}
			if strings.Contains(fmt.Sprint(got), "Bad Gateway") || strings.Contains(fmt.Sprint(got), "Service Unavailable") {
				t.Fatalf("a transport's own words reached the result: %v", got)
			}
			if res := s.request(t, 2, "ping", nil); !strings.Contains(fmt.Sprint(res["error"]), c.rpc) {
				t.Fatalf("any other request as a JSON-RPC error: %v", res)
			}
		})
	}
}

// The handshake never fails: whatever the broker answers, the client gets a result, so it keeps the
// server and lists its tools. The result carries the broker's instructions and a changeable list.
func TestTheHandshakeNeverFails(t *testing.T) {
	for name, c := range map[string]struct {
		status         int
		token          func(context.Context) (string, error)
		down           bool
		asked, version string
	}{
		"no token":               {0, noToken, false, "2025-11-25", "2025-11-25"},
		"a refused token (401)":  {http.StatusUnauthorized, tok, false, "2025-06-18", "2025-06-18"},
		"the route is off (404)": {http.StatusNotFound, tok, false, "2025-11-25", "2025-11-25"},
		"a gateway error (502)":  {http.StatusBadGateway, tok, false, "2024-11-05", "2025-06-18"},
		"a transport error":      {0, tok, true, "", "2025-06-18"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newMCPBroker(t)
			b.status = c.status
			s := relayTo(t, b, c.token)
			if c.down {
				b.srv.Close()
			}
			res := s.request(t, 1, "initialize", map[string]any{"protocolVersion": c.asked})
			got, ok := res["result"].(map[string]any)
			if !ok || res["error"] != nil {
				t.Fatalf("the handshake failed: %v", res)
			}
			if fmt.Sprint(got["capabilities"]) != "map[tools:map[listChanged:true]]" {
				t.Errorf("capabilities %v", got["capabilities"])
			}
			if got["instructions"] != mcpwire.Instructions || got["protocolVersion"] != c.version {
				t.Errorf("instructions %q, version %v, want %s", got["instructions"], got["protocolVersion"], c.version)
			}
			if info, _ := got["serverInfo"].(map[string]any); info["name"] != "maku" || info["version"] == "" {
				t.Errorf("serverInfo %v", got["serverInfo"])
			}
		})
	}
}

// After a handshake the relay answered, a forwarded call carries the revision it settled on.
func TestALocalHandshakeSettlesTheVersion(t *testing.T) {
	b := newMCPBroker(t)
	b.status = http.StatusBadGateway
	s := relayTo(t, b, tok)
	s.request(t, 1, "initialize", map[string]any{"protocolVersion": "2025-06-18"})
	b.setStatus(0)
	s.send(t, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "rooms_list"}})
	s.next(t) // notifications/tools/list_changed
	s.next(t)
	_, headers := b.seen()
	if got := headers[len(headers)-1].Get("MCP-Protocol-Version"); got != "2025-06-18" {
		t.Fatalf("MCP-Protocol-Version %q", got)
	}
}

// Once the broker answers again, the client is told, once, to read the tool list again.
func TestTheClientIsToldOnceWhenTheBrokerIsBack(t *testing.T) {
	b := newMCPBroker(t)
	b.status = http.StatusBadGateway
	s := relayTo(t, b, tok)
	s.request(t, 1, "initialize", map[string]any{"protocolVersion": "2025-11-25"})
	b.setStatus(0)
	call := func(id int) {
		s.send(t, map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{"name": "rooms_list"}})
	}
	call(2)
	if note, res := s.next(t), s.next(t); note["method"] != "notifications/tools/list_changed" || res["id"] != 2.0 || res["result"] == nil {
		t.Fatalf("%v then %v", note, res)
	}
	call(3)
	if res := s.next(t); res["id"] != 3.0 {
		t.Fatalf("a second notification: %v", res)
	}
}

func toolNamesOf(t *testing.T, res map[string]any) string {
	t.Helper()
	result, ok := res["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", res)
	}
	var names []string
	for _, raw := range result["tools"].([]any) {
		names = append(names, fmt.Sprint(raw.(map[string]any)["name"]))
	}
	return strings.Join(names, ",")
}

// While the broker does not answer, tools/list serves the last list it gave, else the everyday
// tools by name; --advanced keeps a list of its own.
func TestTheToolListSurvivesTheBroker(t *testing.T) {
	t.Run("the last list the broker gave", func(t *testing.T) {
		dir := t.TempDir()
		b := newMCPBroker(t)
		s := relayTo(t, b, tok, func(r *Relay) { r.Dir = dir })
		online := toolNamesOf(t, s.request(t, 1, "tools/list", nil))
		fi, err := os.Stat(filepath.Join(dir, "tools-default.json"))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("the list is not saved owner-only: %v %v", fi, err)
		}
		b.setStatus(http.StatusBadGateway)
		if offline := toolNamesOf(t, s.request(t, 2, "tools/list", nil)); offline != online || online == "" {
			t.Fatalf("offline %q, online %q", offline, online)
		}
	})
	t.Run("the everyday tools by name, with no saved list", func(t *testing.T) {
		b := newMCPBroker(t)
		b.status = http.StatusUnauthorized
		s := relayTo(t, b, tok, func(r *Relay) { r.Dir = t.TempDir() })
		res := s.request(t, 1, "tools/list", nil)
		if got := toolNamesOf(t, res); got != strings.Join(mcpwire.ToolOrder, ",") {
			t.Fatalf("tools %s, want %s", got, strings.Join(mcpwire.ToolOrder, ","))
		}
		for _, raw := range res["result"].(map[string]any)["tools"].([]any) {
			tool := raw.(map[string]any)
			if n := tool["name"]; (n == "handoff" || n == "inbox" || n == "task" || n == "project") &&
				(fmt.Sprint(tool["inputSchema"]) != "map[type:object]" || tool["description"] == "") {
				t.Errorf("%s: schema %v, description %q", n, tool["inputSchema"], tool["description"])
			}
		}
	})
	t.Run("--advanced reads its own file", func(t *testing.T) {
		dir := t.TempDir()
		for file, tool := range map[string]string{"tools-default.json": "only_default", "tools-advanced.json": "only_advanced"} {
			if err := writeFile(filepath.Join(dir, file), []byte(`{"tools":[{"name":"`+tool+`"}]}`)); err != nil {
				t.Fatal(err)
			}
		}
		b := newMCPBroker(t)
		b.status = http.StatusBadGateway
		s := relayTo(t, b, tok, func(r *Relay) { r.Dir, r.Advanced = dir, true })
		if got := toolNamesOf(t, s.request(t, 1, "tools/list", nil)); got != "only_advanced" {
			t.Fatalf("tools %s", got)
		}
	})
	t.Run("a saved file that is no tool list is not served", func(t *testing.T) {
		dir := t.TempDir()
		if err := writeFile(filepath.Join(dir, "tools-default.json"), []byte(`{"tools":"x"}`)); err != nil {
			t.Fatal(err)
		}
		b := newMCPBroker(t)
		b.status = http.StatusBadGateway
		s := relayTo(t, b, tok, func(r *Relay) { r.Dir = dir })
		if got := toolNamesOf(t, s.request(t, 1, "tools/list", nil)); !strings.HasPrefix(got, "start,wait,answer") {
			t.Fatalf("tools %s", got)
		}
	})
}

// prompts/list has nothing to offer while the broker does not answer, and no error to show for it.
func TestPromptsListIsEmptyWhileTheBrokerDoesNotAnswer(t *testing.T) {
	b := newMCPBroker(t)
	b.status = http.StatusUnauthorized
	s := relayTo(t, b, tok)
	if res := s.request(t, 1, "prompts/list", nil); fmt.Sprint(res["result"]) != "map[prompts:[]]" || res["error"] != nil {
		t.Fatalf("%v", res)
	}
}
