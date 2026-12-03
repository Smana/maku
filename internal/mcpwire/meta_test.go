// SPDX-License-Identifier: Apache-2.0

package mcpwire

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestReadMeta(t *testing.T) {
	const tp = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	for name, c := range map[string]struct {
		method, params string
		want           Meta
		gen            Generation
	}{
		"no params is a legacy request": {"tools/list", ``, Meta{}, Legacy},
		"null params":                   {"tools/list", `null`, Meta{}, Legacy},
		"params that are no object":     {"tools/list", `[1]`, Meta{}, Legacy},
		"initialize names the client": {"initialize", `{"protocolVersion":"2025-11-25","clientInfo":{"name":"claude-code","version":"2.1"}}`,
			Meta{ClientName: "claude-code"}, Legacy},
		"clientInfo outside initialize is not read": {"tools/call", `{"name":"task","clientInfo":{"name":"claude-code"}}`, Meta{}, Legacy},
		"a per-request version is the modern generation": {"tools/call",
			`{"name":"task","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"opencode","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}`,
			Meta{ProtocolVersion: "2026-07-28", ClientName: "opencode", Capabilities: true}, Modern},
		"_meta's client wins over initialize's": {"initialize",
			`{"clientInfo":{"name":"a"},"_meta":{"io.modelcontextprotocol/clientInfo":{"name":"b"}}}`, Meta{ClientName: "b"}, Legacy},
		"trace context rides in _meta": {"tools/call", `{"name":"task","_meta":{"traceparent":"` + tp + `","tracestate":"k=v"}}`,
			Meta{Traceparent: tp, Tracestate: "k=v"}, Legacy},
		"a traceparent that is not 55 bytes is dropped": {"tools/call", `{"_meta":{"traceparent":"00-abc-def-01","tracestate":"k=v"}}`, Meta{}, Legacy},
		"an oversized tracestate is dropped":            {"tools/call", `{"_meta":{"traceparent":"` + tp + `","tracestate":"` + strings.Repeat("a", 513) + `"}}`, Meta{Traceparent: tp}, Legacy},
		"a version that is no string is no version":     {"tools/call", `{"_meta":{"io.modelcontextprotocol/protocolVersion":7}}`, Meta{}, Legacy},
	} {
		t.Run(name, func(t *testing.T) {
			got := ReadMeta(Request{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: c.method, Params: json.RawMessage(c.params)})
			if got != c.want || got.Generation() != c.gen {
				t.Fatalf("ReadMeta = %+v (%s), want %+v (%s)", got, got.Generation(), c.want, c.gen)
			}
		})
	}
}
