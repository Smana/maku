// SPDX-License-Identifier: Apache-2.0

package metrics

import (
	"strings"
	"testing"
)

// The spec's series are maku_mcp_*: MakuName can only produce them from mcp_* instruments, and
// every label is a closed list, so a client cannot mint a series.
func TestMCPInstruments(t *testing.T) {
	ctx := t.Context()
	exp, err := NewExporter(BrokerBuildInfo, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exp.Shutdown(ctx) }()
	s, err := New(exp.Meter())
	if err != nil {
		t.Fatal(err)
	}
	s.MCPCall(ctx, "human", "task", "ok", "claude-code", "legacy", 0.2)
	s.MCPCall(ctx, "run", "room_post", "tool_error", "maku", "modern", 16)
	s.MCPCall(ctx, "edge", "Drop Table", "exploded", "my-client", "2031", 1)
	s.MCPWait(ctx, "task", "settled")
	s.MCPWait(ctx, "poll", "gone")
	s.MCPQuestion(ctx, "form", "answered")
	s.MCPQuestion(ctx, "voice", "lost")
	body := scrape(t, exp.Handler())
	for _, want := range []string{
		`maku_mcp_calls_total{client="claude-code",generation="legacy",outcome="ok",server="human",tool="task"} 1`,
		`maku_mcp_calls_total{client="maku",generation="modern",outcome="tool_error",server="run",tool="room_post"} 1`,
		`maku_mcp_calls_total{client="other",generation="other",outcome="other",server="other",tool="other"} 1`,
		`maku_mcp_call_duration_seconds_bucket{outcome="ok",server="human",tool="task",le="0.25"} 1`,
		`maku_mcp_call_duration_seconds_bucket{outcome="tool_error",server="run",tool="room_post",le="15"} 0`,
		`maku_mcp_call_duration_seconds_bucket{outcome="tool_error",server="run",tool="room_post",le="25"} 1`,
		`maku_mcp_call_duration_seconds_count{outcome="ok",server="human",tool="task"} 1`,
		`maku_mcp_waits_total{mode="task",outcome="settled"} 1`,
		`maku_mcp_waits_total{mode="other",outcome="other"} 1`,
		`maku_mcp_questions_total{mode="form",outcome="answered"} 1`,
		`maku_mcp_questions_total{mode="other",outcome="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	for _, leak := range []string{"Drop Table", "my-client", "exploded", "2031"} {
		if strings.Contains(body, leak) {
			t.Errorf("an unbounded value reached a label: %s", leak)
		}
	}
	for _, old := range []string{"\nmcp_calls_total", "\nmaku_rooms_mcp_calls_total"} {
		if strings.Contains(body, old) {
			t.Errorf("served under another name: %s", old)
		}
	}
}

func TestMakuNameCoversMCP(t *testing.T) {
	for in, want := range map[string]string{
		"mcp_calls_total":           "maku_mcp_calls_total",
		"mcp_call_duration_seconds": "maku_mcp_call_duration_seconds",
		"mcp":                       "",
		"mcpx_total":                "",
	} {
		if got := MakuName(in); got != want {
			t.Fatalf("MakuName(%q) = %q, want %q", in, got, want)
		}
	}
}
