// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/mcpwire"
)

// modernMeta is the _meta a 2026-07-28 request carries.
func modernMeta(version string) map[string]any {
	return map[string]any{mcpwire.MetaProtocolVersion: version,
		mcpwire.MetaClientInfo:         map[string]any{"name": "claude-code", "version": "2.1"},
		mcpwire.MetaClientCapabilities: map[string]any{}}
}

// modern sends one 2026-07-28 request as dev: its _meta and the three headers that mirror it.
func modern(t *testing.T, e env, method string, params map[string]any, kv ...string) (int, map[string]any) {
	t.Helper()
	p := maps.Clone(params)
	if p == nil {
		p = map[string]any{}
	}
	p["_meta"] = modernMeta("2026-07-28")
	h := viaRoomctl("dev", "MCP-Protocol-Version", "2026-07-28", "Mcp-Method", method)
	if name, ok := p["name"].(string); ok {
		h.Set("Mcp-Name", name)
	}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] == "" {
			h.Del(kv[i])
		} else {
			h.Set(kv[i], kv[i+1])
		}
	}
	return rpc(t, e, h, method, p)
}

func result(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	res, ok := out["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", out)
	}
	return res
}

func TestMCPModernDiscover(t *testing.T) {
	e := setup(t, mcpOn)
	code, out := modern(t, e, "server/discover", nil)
	res := result(t, out)
	if code != http.StatusOK || res["resultType"] != "complete" || res["cacheScope"] != "private" || res["ttlMs"] != float64(mcpwire.ListTTLMs) {
		t.Fatalf("%d %v", code, res)
	}
	if got := fmt.Sprint(res["supportedVersions"]); got != "[2026-07-28 2025-11-25 2025-06-18]" {
		t.Errorf("supportedVersions %s", got)
	}
	caps := res["capabilities"].(map[string]any)
	if caps["tools"] == nil || caps["prompts"] == nil || caps["tasks"] != nil || caps["extensions"] != nil {
		t.Errorf("capabilities %v: tools and prompts, and no tasks before the broker serves them per request", caps)
	}
	info := res["_meta"].(map[string]any)[mcpwire.MetaServerInfo].(map[string]any)
	if info["name"] != "maku-broker" || info["version"] == "" || !strings.Contains(fmt.Sprint(res["instructions"]), "untrusted: true") {
		t.Errorf("identity %v, instructions %v", info, res["instructions"])
	}
}

func TestMCPModernResults(t *testing.T) {
	e := setup(t, mcpOn)
	t.Run("lists carry resultType and their caching hints", func(t *testing.T) {
		for _, method := range []string{"tools/list", "prompts/list"} {
			_, out := modern(t, e, method, nil)
			res := result(t, out)
			if res["resultType"] != "complete" || res["ttlMs"] != float64(mcpwire.ListTTLMs) || res["cacheScope"] != "private" {
				t.Errorf("%s: %v", method, res)
			}
		}
	})
	t.Run("a tool list is the legacy one, without execution", func(t *testing.T) {
		_, out := modern(t, e, "tools/list", nil)
		names := []string{}
		for _, tool := range result(t, out)["tools"].([]any) {
			entry := tool.(map[string]any)
			names = append(names, fmt.Sprint(entry["name"]))
			if _, has := entry["execution"]; has {
				t.Errorf("%s lists execution: tasks are not served per request yet", entry["name"])
			}
		}
		if got, want := strings.Join(names, ","), toolNames(t, e, viaRoomctl("dev")); got != want {
			t.Errorf("modern list %s, legacy list %s", got, want)
		}
	})
	t.Run("a tool call and a prompt carry resultType", func(t *testing.T) {
		_, out := modern(t, e, "tools/call", map[string]any{"name": "rooms_list", "arguments": map[string]any{}})
		res := result(t, out)
		if res["resultType"] != "complete" || res["content"] == nil || res["structuredContent"] == nil {
			t.Errorf("tools/call: %v", res)
		}
		_, out = modern(t, e, "prompts/get", map[string]any{"name": "inbox"})
		if result(t, out)["resultType"] != "complete" {
			t.Errorf("prompts/get: %v", out)
		}
	})
	t.Run("a legacy result carries none of it", func(t *testing.T) {
		_, out := rpc(t, e, viaRoomctl("dev"), "tools/list", nil)
		res := result(t, out)
		for _, k := range []string{"resultType", "ttlMs", "cacheScope"} {
			if _, has := res[k]; has {
				t.Errorf("a legacy tools/list carries %s", k)
			}
		}
	})
	t.Run("the call is counted under the modern generation", func(t *testing.T) {
		if !strings.Contains(scrape(t, e), `maku_mcp_calls_total{client="claude-code",generation="modern",outcome="ok",server="human",tool="rooms_list"} 1`+"\n") {
			t.Error("no modern count")
		}
	})
}

// Every refusal of a per-request request is a JSON-RPC error with the request's id, under the HTTP
// status the specification names.
func TestMCPModernRefusals(t *testing.T) {
	e := setup(t, mcpOn)
	for name, c := range map[string]struct {
		method  string
		params  map[string]any
		headers []string
		status  int
		code    int
	}{
		"a version header that disagrees with _meta": {"tools/list", nil, []string{"MCP-Protocol-Version", "2025-11-25"}, 400, mcpwire.HeaderMismatch},
		"no version header":                          {"tools/list", nil, []string{"MCP-Protocol-Version", ""}, 400, mcpwire.HeaderMismatch},
		"no Mcp-Method":                              {"tools/list", nil, []string{"Mcp-Method", ""}, 400, mcpwire.HeaderMismatch},
		"Mcp-Method names another method":            {"tools/list", nil, []string{"Mcp-Method", "tools/call"}, 400, mcpwire.HeaderMismatch},
		"no Mcp-Name on a tool call":                 {"tools/call", map[string]any{"name": "rooms_list"}, []string{"Mcp-Name", ""}, 400, mcpwire.HeaderMismatch},
		"Mcp-Name names another tool":                {"tools/call", map[string]any{"name": "rooms_list"}, []string{"Mcp-Name", "room_fork"}, 400, mcpwire.HeaderMismatch},
		"initialize is gone":                         {"initialize", map[string]any{"protocolVersion": "2026-07-28"}, nil, 404, mcpwire.MethodNotFound},
		"ping is gone":                               {"ping", nil, nil, 404, mcpwire.MethodNotFound},
		"the 2025-11-25 task methods are not served": {"tasks/get", map[string]any{"taskId": "x"}, nil, 404, mcpwire.MethodNotFound},
		"an unknown method":                          {"unknown/method", nil, nil, 404, mcpwire.MethodNotFound},
		"an unknown tool":                            {"tools/call", map[string]any{"name": "nope"}, nil, 200, mcpwire.InvalidParams},
	} {
		t.Run(name, func(t *testing.T) {
			code, out := modern(t, e, c.method, c.params, c.headers...)
			if code != c.status || rpcCode(out) != c.code || out["id"] != float64(1) {
				t.Fatalf("%d %v, want %d and %d with id 1", code, out, c.status, c.code)
			}
		})
	}
	t.Run("an unsupported version lists the served ones and echoes the asked one", func(t *testing.T) {
		h := viaRoomctl("dev", "MCP-Protocol-Version", "v999.0.0", "Mcp-Method", "server/discover")
		code, out := rpc(t, e, h, "server/discover", map[string]any{"_meta": modernMeta("v999.0.0")})
		data, _ := out["error"].(map[string]any)["data"].(map[string]any)
		if code != 400 || rpcCode(out) != mcpwire.UnsupportedProtocolVersion || out["id"] != float64(1) ||
			fmt.Sprint(data["supported"]) != "[2026-07-28 2025-11-25 2025-06-18]" || data["requested"] != "v999.0.0" {
			t.Fatalf("%d %v", code, out)
		}
	})
	t.Run("a modern header with no _meta is invalid params", func(t *testing.T) {
		h := viaRoomctl("dev", "MCP-Protocol-Version", "2026-07-28", "Mcp-Method", "tools/list")
		if code, out := rpc(t, e, h, "tools/list", map[string]any{}); code != 400 || rpcCode(out) != mcpwire.InvalidParams {
			t.Fatalf("%d %v", code, out)
		}
	})
	t.Run("a name in the base64 form is accepted", func(t *testing.T) {
		code, out := modern(t, e, "tools/call", map[string]any{"name": "rooms_list", "arguments": map[string]any{}},
			"Mcp-Name", "=?base64?cm9vbXNfbGlzdA==?=")
		if code != 200 || result(t, out)["resultType"] != "complete" {
			t.Fatalf("%d %v", code, out)
		}
	})
}

// The initialize-based generation is served as before, next to the new one.
func TestMCPLegacyIsUnchanged(t *testing.T) {
	e := setup(t, mcpOn)
	h := viaRoomctl("dev", "MCP-Protocol-Version", "2025-11-25")
	if code, out := rpc(t, e, h, "ping", nil); code != 200 || fmt.Sprint(out["result"]) != "map[]" {
		t.Fatalf("ping: %d %v", code, out)
	}
	if code, out := rpc(t, e, h, "server/discover", map[string]any{}); code != 200 || rpcCode(out) != mcpwire.MethodNotFound {
		t.Fatalf("server/discover on the legacy generation: %d %v", code, out)
	}
	if code, out := rpc(t, e, h, "unknown/method", nil); code != 200 || rpcCode(out) != mcpwire.MethodNotFound {
		t.Fatalf("an unknown legacy method keeps its 200: %d %v", code, out)
	}
}
