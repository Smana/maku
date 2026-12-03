// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"strings"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Smana/maku/internal/fanout"
)

// Slice 1 of the direct connection: /mcp counts each tool call on maku_mcp_calls_total and its
// histogram, keeps the older counter, and gives every request a span.
func TestMCPCallsAreCountedAndTraced(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	e := setup(t, mcpOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.MCPObserver.Tracer = tp.Tracer("test") })
	h := viaRoomctl("dev", "User-Agent", "claude-code/2.1.0", "Traceparent", "00-11111111111111111111111111111111-2222222222222222-01")

	if got := call(t, e, h, "rooms_list", map[string]any{}); got.isError {
		t.Fatalf("rooms_list: %s", got.text)
	}
	if got := call(t, e, h, "rooms_list", map[string]any{"repo": "not a repo"}); !got.isError {
		t.Fatal("a bad repo must be refused")
	}
	if _, out := rpc(t, e, h, "tools/call", map[string]any{"name": "ghp_not_a_tool"}); rpcCode(out) != -32602 {
		t.Fatalf("an unknown tool: %v", out)
	}
	rpc(t, e, h, "tools/list", map[string]any{"_meta": map[string]any{"traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"}})

	body := scrape(t, e)
	for _, want := range []string{
		`maku_mcp_calls_total{client="claude-code",generation="legacy",outcome="ok",server="human",tool="rooms_list"} 1`,
		`maku_mcp_calls_total{client="claude-code",generation="legacy",outcome="refused",server="human",tool="rooms_list"} 1`,
		`maku_mcp_calls_total{client="claude-code",generation="legacy",outcome="protocol_error",server="human",tool="unknown"} 1`,
		`maku_mcp_call_duration_seconds_count{outcome="ok",server="human",tool="rooms_list"} 1`,
		// The older counter is still emitted, with its own outcomes.
		`maku_rooms_human_mcp_calls_total{outcome="ok",tool="rooms_list"} 1`,
		`maku_rooms_human_mcp_calls_total{outcome="refused",tool="rooms_list"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "ghp_not_a_tool") {
		t.Error("the client's tool name reached a label")
	}

	names := map[string]string{} // span name -> trace id
	for _, s := range spans.GetSpans() {
		names[s.Name] = s.SpanContext.TraceID().String()
		if strings.Contains(s.Name, "ghp_not_a_tool") {
			t.Errorf("the client's tool name reached a span: %s", s.Name)
		}
	}
	if names["mcp tools/call rooms_list"] != "11111111111111111111111111111111" {
		t.Errorf("the tool call does not continue the header's trace: %v", names)
	}
	if names["mcp tools/list"] != "0af7651916cd43dd8448eb211c80319c" {
		t.Errorf("the list does not continue _meta's trace: %v", names)
	}
	if _, ok := names["mcp tools/call"]; !ok {
		t.Errorf("the unknown tool's call has no span: %v", names)
	}
}

// A server with no observer serves /mcp as before.
func TestMCPWithoutAnObserver(t *testing.T) {
	e := setup(t, mcpOn, func(s *Server, _ *fanout.Hub, _ *hubView) { s.MCPObserver = nil })
	if got := call(t, e, viaRoomctl("dev"), "rooms_list", map[string]any{}); got.isError {
		t.Fatalf("rooms_list: %s", got.text)
	}
	if strings.Contains(scrape(t, e), "maku_mcp_calls_total{") {
		t.Fatal("counted without an observer")
	}
}
