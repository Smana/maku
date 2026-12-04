// SPDX-License-Identifier: Apache-2.0

// Package mcpobs observes one MCP request on either of the broker's servers, the humans' /mcp and
// the runs' :8090: a server span named "mcp <method> <tool>" that continues the caller's W3C trace
// context (from _meta first, the HTTP header second), and, for a tool call, one count and one
// duration. It answers nothing and refuses nothing. A span and a label carry the server's own
// names and closed lists only: a method, a tool or a client string the caller sent is mapped
// first, and no argument, result, header value or error text is ever recorded.
package mcpobs

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/Smana/maku/internal/mcpwire"
)

// The server label's two values.
const (
	ServerHuman = "human" // POST /mcp on :8080
	ServerRun   = "run"   // :8090
)

// The outcome of a tool call.
const (
	OutcomeOK            = "ok"             // a result
	OutcomeToolError     = "tool_error"     // the call ran and failed
	OutcomeRefused       = "refused"        // the tool or the server refused it, in words the model reads
	OutcomeProtocolError = "protocol_error" // the answer was a JSON-RPC error
)

// toolCall is the one method that is always counted; unknownTool is its tool when none resolved.
const (
	toolCall    = "tools/call"
	unknownTool = "unknown"
	other       = "other"
)

// methods are the method names a span may carry; any other reads "other".
var methods = []string{"initialize", "ping", "server/discover", "tools/list", toolCall, "prompts/list", "prompts/get",
	"tasks/get", "tasks/result", "tasks/update", "tasks/cancel", "resources/read", "skills/list", "skills/get"}

// Recorder counts one tool call; *metrics.Set implements it.
type Recorder interface {
	MCPCall(ctx context.Context, server, tool, outcome, client, generation string, seconds float64)
}

// Observer observes one server's requests. Tracer nil starts no span, Calls nil counts nothing,
// Now nil reads the wall clock. A nil *Observer observes nothing.
type Observer struct {
	Server string
	Tracer trace.Tracer
	Calls  Recorder
	Now    func() time.Time
}

func (o *Observer) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// Call is one observed request, owned by the goroutine that serves it: not for concurrent use.
// Every method is safe on a nil *Call.
type Call struct {
	o                          *Observer
	span                       trace.Span
	start                      time.Time
	method, client, generation string
	tool, outcome, room        string
	ended                      bool
}

type callKey struct{}

// From is the call Start put in ctx, or nil.
func From(ctx context.Context) *Call {
	c, _ := ctx.Value(callKey{}).(*Call)
	return c
}

// Start opens req's span and returns the context that carries it and its Call. h is the request's
// headers: the fallback trace context and client name are read from them, and nothing else.
func (o *Observer) Start(ctx context.Context, h http.Header, req mcpwire.Request) (context.Context, *Call) {
	if o == nil {
		return ctx, nil
	}
	meta := mcpwire.ReadMeta(req)
	c := &Call{o: o, start: o.now(), method: other, client: Client(clientName(meta, h)), generation: string(meta.Generation())}
	if slices.Contains(methods, req.Method) {
		c.method = req.Method
	}
	if o.Tracer != nil {
		ctx, c.span = o.Tracer.Start(remote(ctx, meta, h), "mcp "+c.method, trace.WithSpanKind(trace.SpanKindServer),
			trace.WithTimestamp(c.start), trace.WithAttributes(attribute.String("mcp.method.name", c.method),
				attribute.String("maku.mcp.server", o.Server), attribute.String("maku.mcp.client", c.client),
				attribute.String("maku.mcp.generation", c.generation)))
	}
	return context.WithValue(ctx, callKey{}, c), c
}

// remote is ctx with the caller's span context: _meta's traceparent when it is a valid one, else
// the Traceparent header's.
func remote(ctx context.Context, meta mcpwire.Meta, h http.Header) context.Context {
	var tc propagation.TraceContext
	if meta.Traceparent != "" {
		in := tc.Extract(ctx, propagation.MapCarrier{"traceparent": meta.Traceparent, "tracestate": meta.Tracestate})
		if trace.SpanContextFromContext(in).IsValid() {
			return in
		}
	}
	return tc.Extract(ctx, propagation.HeaderCarrier(h))
}

// clientName is what the request calls its client: clientInfo's name, else User-Agent's product.
func clientName(meta mcpwire.Meta, h http.Header) string {
	if meta.ClientName != "" {
		return meta.ClientName
	}
	product, _, _ := strings.Cut(h.Get("User-Agent"), "/")
	return product
}

// clients maps a normalised name's prefix to the fixed client names, first match first.
var clients = []struct{ prefix, client string }{
	{"claude-code", "claude-code"}, {"opencode", "opencode"}, {"codex", "codex"}, {"gemini-cli", "gemini-cli"},
	{"cursor", "cursor"}, {"github-copilot", "copilot"}, {"copilot", "copilot"}, {"visual-studio-code", "copilot"},
	{"vscode", "copilot"}, {"maku", "maku"}, {"agent-run", "maku"},
}

// Client maps a client's own name (clientInfo.name, or a User-Agent product) to one of
// claude-code, opencode, codex, gemini-cli, cursor, copilot, maku or other, so that a client
// cannot mint a label value.
func Client(name string) string {
	n := strings.NewReplacer(" ", "-", "_", "-").Replace(strings.ToLower(strings.TrimSpace(name)))
	for _, c := range clients {
		if strings.HasPrefix(n, c.prefix) {
			return c.client
		}
	}
	return other
}

// Tool names the tool the call resolved to: the server's own name for it, never the caller's.
func (c *Call) Tool(name string) {
	if c == nil || name == "" {
		return
	}
	c.tool = name
	if c.span != nil {
		c.span.SetName("mcp " + c.method + " " + name)
	}
}

// Room names the room the call is about, by its id.
func (c *Call) Room(id string) {
	if c != nil {
		c.room = id
	}
}

// Settle records how the tool call ended: one of the Outcome constants, under tool.
func (c *Call) Settle(tool, outcome string) {
	if c == nil {
		return
	}
	c.Tool(tool)
	c.outcome = outcome
}

// End closes the span and counts the call once: a tools/call always, and any other request that
// was settled (a task read that failed). An unsettled tools/call was answered with a JSON-RPC
// error. ctx is the request's, for the count alone.
func (c *Call) End(ctx context.Context) {
	if c == nil || c.ended {
		return
	}
	c.ended = true
	counted := c.method == toolCall || c.outcome != ""
	outcome, tool := c.outcome, c.tool
	if counted && outcome == "" {
		outcome = OutcomeProtocolError
	}
	if counted && tool == "" {
		tool = unknownTool
	}
	end := c.o.now()
	if c.span != nil {
		if tool != "" {
			c.span.SetAttributes(attribute.String("gen_ai.tool.name", tool))
		}
		if outcome != "" {
			c.span.SetAttributes(attribute.String("maku.mcp.outcome", outcome))
		}
		if c.room != "" {
			c.span.SetAttributes(attribute.String("agent.room_id", c.room))
		}
		if outcome == OutcomeToolError || outcome == OutcomeProtocolError {
			c.span.SetStatus(codes.Error, outcome) // the code only: an error's text can echo a value
		}
		c.span.End(trace.WithTimestamp(end))
	}
	if counted && c.o.Calls != nil {
		c.o.Calls.MCPCall(ctx, c.o.Server, tool, outcome, c.client, c.generation, end.Sub(c.start).Seconds())
	}
}
