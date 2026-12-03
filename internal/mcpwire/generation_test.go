// SPDX-License-Identifier: Apache-2.0

package mcpwire

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

var (
	legacyVersions = []string{"2025-06-18", "2025-11-25"}
	modernVersions = []string{"2026-07-28"}
)

const goodMeta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"c","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}`

func classify(method, params string, kv ...string) (Envelope, int, *Error) {
	h := http.Header{}
	for i := 0; i+1 < len(kv); i += 2 {
		h.Set(kv[i], kv[i+1])
	}
	return Classify(h, Request{JSONRPC: "2.0", ID: json.RawMessage(`7`), Method: method, Params: json.RawMessage(params)},
		legacyVersions, modernVersions)
}

// The initialize-based generation: no version in _meta, and no header or a served one.
func TestClassifyLegacy(t *testing.T) {
	for name, c := range map[string]struct {
		method, params string
		headers        []string
		version        string
	}{
		"initialize carries no header":                {"initialize", `{"protocolVersion":"2025-11-25"}`, nil, ""},
		"a later call names the negotiated one":       {"tools/list", ``, []string{"MCP-Protocol-Version", "2025-11-25"}, "2025-11-25"},
		"the older served revision":                   {"tools/call", `{"name":"task"}`, []string{"MCP-Protocol-Version", "2025-06-18"}, "2025-06-18"},
		"mirrored headers are not asked of it":        {"tools/call", `{"name":"task"}`, []string{"Mcp-Name", "other"}, ""},
		"trace context alone does not make it modern": {"tools/list", `{"_meta":{"traceparent":"00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"}}`, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			env, status, err := classify(c.method, c.params, c.headers...)
			if err != nil || status != http.StatusOK || env.Generation != Legacy || env.Version != c.version {
				t.Fatalf("env %+v status %d err %+v", env, status, err)
			}
		})
	}
}

// The per-request generation: _meta names the version, and three headers mirror the body.
func TestClassifyModern(t *testing.T) {
	std := func(method string, more ...string) []string {
		return append([]string{"MCP-Protocol-Version", "2026-07-28", "Mcp-Method", method}, more...)
	}
	t.Run("accepted", func(t *testing.T) {
		for name, c := range map[string]struct {
			method, params string
			headers        []string
		}{
			"discover":                      {"server/discover", `{` + goodMeta + `}`, std("server/discover")},
			"a tool call with its name":     {"tools/call", `{"name":"task",` + goodMeta + `}`, std("tools/call", "Mcp-Name", "task")},
			"a name padded with spaces":     {"tools/call", `{"name":"task",` + goodMeta + `}`, std("tools/call", "Mcp-Name", "  task  ")},
			"a name in the base64 form":     {"prompts/get", `{"name":"tâche",` + goodMeta + `}`, std("prompts/get", "Mcp-Name", "=?base64?dMOiY2hl?=")},
			"a resource by its uri":         {"resources/read", `{"uri":"skill://maku-handoff/SKILL.md",` + goodMeta + `}`, std("resources/read", "Mcp-Name", "skill://maku-handoff/SKILL.md")},
			"no clientInfo: it is a SHOULD": {"tools/list", `{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}`, std("tools/list")},
			"a list needs no Mcp-Name":      {"tools/list", `{` + goodMeta + `}`, std("tools/list")},
		} {
			t.Run(name, func(t *testing.T) {
				env, status, err := classify(c.method, c.params, c.headers...)
				if err != nil || status != http.StatusOK || env.Generation != Modern || env.Version != "2026-07-28" {
					t.Fatalf("env %+v status %d err %+v", env, status, err)
				}
			})
		}
	})
	t.Run("refused with 400", func(t *testing.T) {
		v999 := strings.ReplaceAll(goodMeta, "2026-07-28", "v999.0.0")
		for name, c := range map[string]struct {
			method, params string
			headers        []string
			code           int
			data           string // fmt.Sprint of error.data; "" for none
		}{
			"a version nobody serves": {"server/discover", `{` + v999 + `}`, []string{"MCP-Protocol-Version", "v999.0.0", "Mcp-Method", "server/discover"},
				UnsupportedProtocolVersion, "map[requested:v999.0.0 supported:[2026-07-28 2025-11-25 2025-06-18]]"},
			"a legacy version named per request": {"tools/list", `{` + strings.ReplaceAll(goodMeta, "2026-07-28", "2025-11-25") + `}`,
				[]string{"MCP-Protocol-Version", "2025-11-25", "Mcp-Method", "tools/list"},
				UnsupportedProtocolVersion, "map[requested:2025-11-25 supported:[2026-07-28 2025-11-25 2025-06-18]]"},
			"an unserved header and no _meta": {"tools/list", ``, []string{"MCP-Protocol-Version", "2025-03-26"},
				UnsupportedProtocolVersion, "map[requested:2025-03-26 supported:[2026-07-28 2025-11-25 2025-06-18]]"},
			"the header and _meta disagree: the mismatch is told first": {"server/discover", `{` + v999 + `}`, std("server/discover"), HeaderMismatch, ""},
			"no version header":                    {"tools/list", `{` + goodMeta + `}`, []string{"Mcp-Method", "tools/list"}, HeaderMismatch, ""},
			"no Mcp-Method":                        {"tools/list", `{` + goodMeta + `}`, []string{"MCP-Protocol-Version", "2026-07-28"}, HeaderMismatch, ""},
			"Mcp-Method names another method":      {"tools/call", `{"name":"task",` + goodMeta + `}`, std("tools/list", "Mcp-Name", "task"), HeaderMismatch, ""},
			"Mcp-Method differs by case":           {"tools/list", `{` + goodMeta + `}`, []string{"MCP-Protocol-Version", "2026-07-28", "Mcp-Method", "Tools/List"}, HeaderMismatch, ""},
			"no Mcp-Name on a tool call":           {"tools/call", `{"name":"task",` + goodMeta + `}`, std("tools/call"), HeaderMismatch, ""},
			"Mcp-Name names another tool":          {"tools/call", `{"name":"task",` + goodMeta + `}`, std("tools/call", "Mcp-Name", "inbox"), HeaderMismatch, ""},
			"Mcp-Name is broken base64":            {"tools/call", `{"name":"task",` + goodMeta + `}`, std("tools/call", "Mcp-Name", "=?base64?%%%?="), HeaderMismatch, ""},
			"a modern header and no _meta":         {"tools/list", `{}`, std("tools/list"), InvalidParams, ""},
			"no clientCapabilities":                {"tools/list", `{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}`, std("tools/list"), InvalidParams, ""},
			"clientCapabilities that is no object": {"tools/list", `{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":"all"}}`, std("tools/list"), InvalidParams, ""},
		} {
			t.Run(name, func(t *testing.T) {
				env, status, err := classify(c.method, c.params, c.headers...)
				if err == nil || status != http.StatusBadRequest || err.Code != c.code || env.Generation != Modern {
					t.Fatalf("env %+v status %d err %+v, want 400 and %d", env, status, err, c.code)
				}
				got := ""
				if err.Data != nil {
					got = fmt.Sprint(err.Data)
				}
				if got != c.data {
					t.Fatalf("data %q, want %q", got, c.data)
				}
			})
		}
	})
	t.Run("the echoed version is clipped", func(t *testing.T) {
		long := strings.Repeat("9", 200)
		_, _, err := classify("tools/list", ``, "MCP-Protocol-Version", long)
		if err == nil || err.Code != UnsupportedProtocolVersion || len(err.Data.(map[string]any)["requested"].(string)) != 32 {
			t.Fatalf("err %+v", err)
		}
	})
}

func TestSupported(t *testing.T) {
	if got := strings.Join(Supported(legacyVersions, modernVersions), ","); got != "2026-07-28,2025-11-25,2025-06-18" {
		t.Fatalf("Supported = %s", got)
	}
}
