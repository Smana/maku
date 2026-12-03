// SPDX-License-Identifier: Apache-2.0

package mcpobs

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/Smana/maku/internal/mcpwire"
)

type counted struct {
	server, tool, outcome, client, generation string
	seconds                                   float64
}

type fakeRecorder struct{ calls []counted }

func (f *fakeRecorder) MCPCall(_ context.Context, server, tool, outcome, client, generation string, seconds float64) {
	f.calls = append(f.calls, counted{server, tool, outcome, client, generation, seconds})
}

// harness is an Observer over an in-memory span exporter, a fake recorder and a clock that
// advances two seconds per reading.
func harness(t *testing.T) (*Observer, *tracetest.InMemoryExporter, *fakeRecorder) {
	t.Helper()
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	rec := &fakeRecorder{}
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	return &Observer{Server: ServerHuman, Tracer: tp.Tracer("test"), Calls: rec,
		Now: func() time.Time { now = now.Add(2 * time.Second); return now }}, spans, rec
}

func request(method, params string) mcpwire.Request {
	return mcpwire.Request{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: method, Params: json.RawMessage(params)}
}

func attr(s tracetest.SpanStub, key string) string {
	for _, kv := range s.Attributes {
		if string(kv.Key) == key {
			return kv.Value.AsString()
		}
	}
	return ""
}

const (
	metaParent   = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	headerParent = "00-11111111111111111111111111111111-2222222222222222-01"
)

func TestAToolCallIsOneSpanAndOneCount(t *testing.T) {
	o, spans, rec := harness(t)
	h := http.Header{"User-Agent": {"claude-code/2.1.0 (cli)"}, "Traceparent": {headerParent}}
	ctx, call := o.Start(t.Context(), h, request("tools/call", `{"name":"whatever the client typed","arguments":{"room":"3kq7x2ma"}}`))
	if From(ctx) != call || !trace.SpanContextFromContext(ctx).IsValid() {
		t.Fatal("the context carries neither the call nor its span")
	}
	call.Tool("room_tail")
	call.Room("3kq7x2ma")
	call.Settle("room_tail", OutcomeRefused)
	call.End(ctx)
	call.End(ctx) // a second End does nothing

	if len(rec.calls) != 1 || rec.calls[0] != (counted{"human", "room_tail", "refused", "claude-code", "legacy", 2}) {
		t.Fatalf("counted %+v", rec.calls)
	}
	got := spans.GetSpans()
	if len(got) != 1 {
		t.Fatalf("%d spans", len(got))
	}
	s := got[0]
	if s.Name != "mcp tools/call room_tail" || s.SpanKind != trace.SpanKindServer {
		t.Errorf("span %q kind %v", s.Name, s.SpanKind)
	}
	if s.SpanContext.TraceID().String() != "11111111111111111111111111111111" || s.Parent.SpanID().String() != "2222222222222222" {
		t.Errorf("not a child of the header's traceparent: %s %s", s.SpanContext.TraceID(), s.Parent.SpanID())
	}
	for key, want := range map[string]string{"mcp.method.name": "tools/call", "gen_ai.tool.name": "room_tail",
		"maku.mcp.server": "human", "maku.mcp.outcome": "refused", "maku.mcp.client": "claude-code",
		"maku.mcp.generation": "legacy", "agent.room_id": "3kq7x2ma"} {
		if attr(s, key) != want {
			t.Errorf("%s = %q, want %q", key, attr(s, key), want)
		}
	}
	if s.Status.Code == codes.Error {
		t.Error("a refusal is no span error")
	}
	if s.EndTime.Sub(s.StartTime) != 2*time.Second {
		t.Errorf("span lasted %s", s.EndTime.Sub(s.StartTime))
	}
}

func TestMetaTraceparentWinsOverTheHeader(t *testing.T) {
	o, spans, _ := harness(t)
	h := http.Header{"Traceparent": {headerParent}}
	ctx, call := o.Start(t.Context(), h, request("tools/list", `{"_meta":{"traceparent":"`+metaParent+`"}}`))
	call.End(ctx)
	if got := spans.GetSpans()[0].SpanContext.TraceID().String(); got != "0af7651916cd43dd8448eb211c80319c" {
		t.Fatalf("trace %s, want _meta's", got)
	}
	ctx, call = o.Start(t.Context(), h, request("tools/list", `{"_meta":{"traceparent":"00-00000000000000000000000000000000-0000000000000000-01"}}`))
	call.End(ctx)
	if got := spans.GetSpans()[1].SpanContext.TraceID().String(); got != "11111111111111111111111111111111" {
		t.Fatalf("an invalid _meta traceparent must fall back to the header's: %s", got)
	}
}

func TestOnlyToolCallsAreCounted(t *testing.T) {
	for name, c := range map[string]struct {
		method      string
		settle      [2]string // tool, outcome; empty: never settled
		want        []counted
		span        string
		spanIsError bool
	}{
		"a list is a span and no count":         {"tools/list", [2]string{}, nil, "mcp tools/list", false},
		"an unsettled call is a protocol error": {"tools/call", [2]string{}, []counted{{"human", "unknown", "protocol_error", "other", "legacy", 2}}, "mcp tools/call", true},
		"a failed task read counts under its tool": {"tasks/result", [2]string{"room_tail", OutcomeToolError},
			[]counted{{"human", "room_tail", "tool_error", "other", "legacy", 2}}, "mcp tasks/result room_tail", true},
		"a method the server does not know is other": {"x/secret ghp_abc", [2]string{}, nil, "mcp other", false},
	} {
		t.Run(name, func(t *testing.T) {
			o, spans, rec := harness(t)
			ctx, call := o.Start(t.Context(), http.Header{}, request(c.method, `{}`))
			if c.settle[0] != "" {
				call.Settle(c.settle[0], c.settle[1])
			}
			call.End(ctx)
			if len(rec.calls) != len(c.want) || (len(c.want) == 1 && rec.calls[0] != c.want[0]) {
				t.Errorf("counted %+v, want %+v", rec.calls, c.want)
			}
			s := spans.GetSpans()[0]
			if s.Name != c.span || (s.Status.Code == codes.Error) != c.spanIsError {
				t.Errorf("span %q status %v", s.Name, s.Status)
			}
		})
	}
}

func TestANilObserverAndANilCallDoNothing(t *testing.T) {
	var o *Observer
	ctx, call := o.Start(t.Context(), http.Header{}, request("tools/call", `{}`))
	call.Tool("task")
	call.Room("3kq7x2ma")
	call.Settle("task", OutcomeOK)
	call.End(ctx)
	if call != nil || From(ctx) != nil || From(t.Context()) != nil {
		t.Fatal("a nil observer made a call")
	}
	bare := &Observer{Server: ServerRun} // no tracer, no recorder, no clock
	ctx, call = bare.Start(t.Context(), http.Header{}, request("tools/call", `{}`))
	call.Settle("room_read", OutcomeOK)
	call.End(ctx)
}

func TestClient(t *testing.T) {
	for in, want := range map[string]string{
		"claude-code": "claude-code", "Claude Code": "claude-code", "claude-code/2.1.0": "claude-code",
		"opencode": "opencode", "OpenCode": "opencode",
		"codex": "codex", "codex-mcp-client": "codex", "codex_cli_rs": "codex",
		"gemini-cli": "gemini-cli", "gemini-cli-mcp-client": "gemini-cli",
		"cursor": "cursor", "cursor-vscode": "cursor",
		"github-copilot": "copilot", "Visual Studio Code": "copilot", "copilot": "copilot",
		"maku": "maku", "maku-mcp": "maku", "agent-run": "maku",
		"": "other", "curl": "other", "Go-http-client": "other", "claude": "other", `x",tool="y`: "other",
	} {
		if got := Client(in); got != want {
			t.Errorf("Client(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTheClientIsReadInOrder(t *testing.T) {
	o, _, rec := harness(t)
	for name, c := range map[string]struct {
		ua, method, params, want string
	}{
		"_meta first":                {"cursor/1", "tools/call", `{"_meta":{"io.modelcontextprotocol/clientInfo":{"name":"opencode"}}}`, "opencode"},
		"then initialize's":          {"cursor/1", "initialize", `{"clientInfo":{"name":"codex-mcp-client"}}`, "codex"},
		"then the User-Agent":        {"claude-code/2.1.0 (cli)", "tools/call", `{}`, "claude-code"},
		"and nothing known is other": {"", "tools/call", `{}`, "other"},
	} {
		t.Run(name, func(t *testing.T) {
			rec.calls = nil
			ctx, call := o.Start(t.Context(), http.Header{"User-Agent": {c.ua}}, request(c.method, c.params))
			call.Settle("task", OutcomeOK)
			call.End(ctx)
			if len(rec.calls) != 1 || rec.calls[0].client != c.want {
				t.Fatalf("counted %+v, want client %s", rec.calls, c.want)
			}
		})
	}
}
