// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Smana/maku/internal/mcpobs"
)

type toolCount struct{ server, tool, outcome, client, generation string }

type fakeCalls struct{ got []toolCount }

func (f *fakeCalls) MCPCall(_ context.Context, server, tool, outcome, client, generation string, _ float64) {
	f.got = append(f.got, toolCount{server, tool, outcome, client, generation})
}

// Slice 1 of the direct connection: a run's tool call on :8090 is counted by tool and outcome and
// carries a span with its room; lists and initialize are spans only.
func TestRunToolCallsAreCountedAndTraced(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	c := newClock()
	s, _ := testServer(watcher(t, "reviewer"), c)
	calls := &fakeCalls{}
	s.Observer = &mcpobs.Observer{Server: mcpobs.ServerRun, Tracer: tp.Tracer("test"), Calls: calls}

	args := map[string]any{"arguments": map[string]any{}}
	named := func(name string) map[string]any { return map[string]any{"name": name, "arguments": args["arguments"]} }
	for _, req := range []struct {
		method string
		params any
	}{
		{"initialize", map[string]any{"protocolVersion": "2025-11-25", "clientInfo": map[string]any{"name": "agent-run", "version": "1"}}},
		{"tools/list", nil},
		{"tools/call", named("room_read")},     // ok
		{"tools/call", named("room_sealed")},   // the tool failed
		{"tools/call", named("room_badargs")},  // the tool refused its arguments: still the tool's failure
		{"tools/call", named("room_judge")},    // not the reviewer's: refused
		{"tools/call", named("ghp_not_a_tool")}, // unknown: refused, tool unknown
		{"tools/call", map[string]any{}},       // no name: a JSON-RPC error
	} {
		c.add(time.Second)
		rpc(t, s, "k", sub, req.method, req.params)
	}

	want := []toolCount{
		{"run", "room_read", "ok", "other", "legacy"},
		{"run", "room_sealed", "tool_error", "other", "legacy"},
		{"run", "room_badargs", "tool_error", "other", "legacy"},
		{"run", "room_judge", "refused", "other", "legacy"},
		{"run", "unknown", "refused", "other", "legacy"},
		{"run", "unknown", "protocol_error", "other", "legacy"},
	}
	if len(calls.got) != len(want) {
		t.Fatalf("counted %+v", calls.got)
	}
	for i := range want {
		if calls.got[i] != want[i] {
			t.Errorf("call %d = %+v, want %+v", i, calls.got[i], want[i])
		}
	}

	got := spans.GetSpans()
	if len(got) != 8 {
		t.Fatalf("%d spans, want one per answered request", len(got))
	}
	if got[0].Name != "mcp initialize" || got[1].Name != "mcp tools/list" || got[2].Name != "mcp tools/call room_read" {
		t.Errorf("span names %q %q %q", got[0].Name, got[1].Name, got[2].Name)
	}
	room, client := "", ""
	for _, kv := range got[2].Attributes {
		switch string(kv.Key) {
		case "agent.room_id":
			room = kv.Value.AsString()
		}
	}
	for _, kv := range got[0].Attributes {
		if string(kv.Key) == "maku.mcp.client" {
			client = kv.Value.AsString()
		}
	}
	if room != "3kq7x2ma" || client != "maku" {
		t.Errorf("room %q client %q, want the run's room and the harness as maku", room, client)
	}
}

// A refusal before the message is read (no key, a dead run, the rate limit) is neither a span nor
// a count: it stays on rooms_rejected_actions_total.
func TestARefusedRequestIsNotObserved(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	s, _ := testServer(watcher(t, "reviewer"), newClock())
	calls := &fakeCalls{}
	s.Observer = &mcpobs.Observer{Server: mcpobs.ServerRun, Tracer: tp.Tracer("test"), Calls: calls}
	if out := rpc(t, s, "wrong", sub, "tools/call", map[string]any{"name": "room_read"}); out.status != 401 {
		t.Fatalf("a wrong key: %d", out.status)
	}
	if len(calls.got) != 0 || len(spans.GetSpans()) != 0 {
		t.Fatalf("observed a refused request: %+v, %d spans", calls.got, len(spans.GetSpans()))
	}
}
