// SPDX-License-Identifier: Apache-2.0

package metrics

import (
	"context"
	"errors"
	"regexp"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// mcpCallBuckets sit on the bounds that end a call: :8090's 15 s, /mcp's 25 s under the web proxy
// and the 50 s of a bounded wait.
var mcpCallBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 15, 25, 50}

// The closed label lists of the mcp_* family; anything else reads "other".
var (
	mcpServers     = map[string]bool{"human": true, "run": true}
	mcpOutcomes    = map[string]bool{"ok": true, "tool_error": true, "refused": true, "protocol_error": true}
	mcpClients     = map[string]bool{"claude-code": true, "opencode": true, "codex": true, "gemini-cli": true, "cursor": true, "copilot": true, "maku": true, "other": true}
	mcpGenerations = map[string]bool{"legacy": true, "modern": true}
	mcpWaitModes   = map[string]bool{"task": true, "bounded": true}
	mcpWaitEnds    = map[string]bool{"settled": true, "needs_you": true, "timeout": true}
	mcpAskModes    = map[string]bool{"form": true, "text": true}
	mcpAskEnds     = map[string]bool{"answered": true, "abandoned": true}
	// mcpToolRE is a tool's name as either server spells its own; a caller passes the server's
	// name or "unknown", never the client's string, and this holds the label to that shape anyway.
	mcpToolRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

// registerMCP makes the four mcp_* instruments.
func (s *Set) registerMCP() error {
	var errs []error
	var err error
	s.mcpCalls, err = s.meter.Int64Counter("mcp_calls_total",
		metric.WithDescription("Tool calls on the MCP servers, by server, tool, outcome, client and protocol generation."))
	errs = append(errs, err)
	s.mcpCallSeconds, err = s.meter.Float64Histogram("mcp_call_duration_seconds",
		metric.WithDescription("One MCP tool call, from its decoded request to its answer."),
		metric.WithExplicitBucketBoundaries(mcpCallBuckets...))
	errs = append(errs, err)
	s.mcpWaits, err = s.meter.Int64Counter("mcp_waits_total",
		metric.WithDescription("Waits on a task over MCP, by mode and how they ended."))
	errs = append(errs, err)
	s.mcpQuestions, err = s.meter.Int64Counter("mcp_questions_total",
		metric.WithDescription("Planner questions put over MCP, by mode and outcome."))
	errs = append(errs, err)
	return errors.Join(errs...)
}

// MCPCall counts one tool call and records how long it took. server is human (/mcp) or run
// (:8090); tool the server's own name for it, or unknown; outcome ok, tool_error, refused or
// protocol_error; client one of the fixed client names; generation legacy or modern.
func (s *Set) MCPCall(ctx context.Context, server, tool, outcome, client, generation string, seconds float64) {
	if !mcpToolRE.MatchString(tool) {
		tool = "other"
	}
	server, outcome = closed(mcpServers, server), closed(mcpOutcomes, outcome)
	s.mcpCalls.Add(ctx, 1, metric.WithAttributes(attribute.String("server", server), attribute.String("tool", tool),
		attribute.String("outcome", outcome), attribute.String("client", closed(mcpClients, client)),
		attribute.String("generation", closed(mcpGenerations, generation))))
	s.mcpCallSeconds.Record(ctx, seconds, metric.WithAttributes(attribute.String("server", server),
		attribute.String("tool", tool), attribute.String("outcome", outcome)))
}

// MCPWait counts one wait: mode task (a native MCP task) or bounded, and outcome settled,
// needs_you or timeout.
func (s *Set) MCPWait(ctx context.Context, mode, outcome string) {
	s.mcpWaits.Add(ctx, 1, metric.WithAttributes(attribute.String("mode", closed(mcpWaitModes, mode)),
		attribute.String("outcome", closed(mcpWaitEnds, outcome))))
}

// MCPQuestion counts one planner question: mode form or text, and outcome answered or abandoned.
func (s *Set) MCPQuestion(ctx context.Context, mode, outcome string) {
	s.mcpQuestions.Add(ctx, 1, metric.WithAttributes(attribute.String("mode", closed(mcpAskModes, mode)),
		attribute.String("outcome", closed(mcpAskEnds, outcome))))
}
