// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
)

func TestTranscriptFoldsPlumbingAndKeepsTextInert(t *testing.T) {
	ts := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	mustJSON := func(v any) json.RawMessage {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	events := []envelope.Event{
		{Seq: 1, TS: ts, Actor: envelope.Actor{Kind: envelope.ActorHuman, ID: "human:alice"}, Type: envelope.Message,
			Payload: mustJSON(map[string]any{"kind": "chat", "delivery": "none", "text": "Fix the bug\u202e\x1b[31m"})},
		{Seq: 2, TS: ts, Actor: envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:run1", Role: "implementer"}, Type: envelope.Turn,
			Payload: mustJSON(map[string]any{"turn": 1})},
		{Seq: 3, TS: ts, Actor: envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:run1", Role: "implementer"}, Type: envelope.ToolCall,
			Payload: mustJSON(map[string]any{"tool": "bash"})},
		{Seq: 4, TS: ts, Actor: envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:run1", Role: "implementer"}, Type: envelope.ToolResult,
			Payload: mustJSON(map[string]any{"status": "ok"})},
		{Seq: 5, TS: ts, Actor: envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:run1", Role: "implementer"}, Type: envelope.StateChanged,
			Payload: mustJSON(map[string]any{"kind": "harness_status", "effort": "high"})},
		{Seq: 6, TS: ts, Actor: envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:run1", Role: "implementer"}, Type: envelope.Handoff,
			Payload: mustJSON(map[string]any{"toRole": "reviewer", "commit": "a1b2c3d4e5f60000", "summary": "Line one\nLine two"})},
		{Seq: 7, TS: ts, Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: "system:broker"}, Type: envelope.StateChanged,
			Payload: mustJSON(map[string]any{"kind": "run_phase", "phase": "Succeeded"})},
		{Seq: 8, TS: ts, Actor: envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:run1", Role: "implementer"}, Type: envelope.Participant,
			Payload: mustJSON(map[string]any{"event": "left"})},
	}

	var buf bytes.Buffer
	if err := Transcript(&buf, events); err != nil {
		t.Fatal(err)
	}
	got := buf.String()

	if strings.Contains(got, "\u202e") || strings.Contains(got, "\x1b") {
		t.Fatalf("transcript kept control/bidi rune:\n%s", got)
	}
	for _, want := range []string{
		"- #1 10:00:00 human:alice message: Fix the bug[31m",
		"- #2..#5 (folded 4 plumbing events)",
		"- #6 10:00:00 implementer (agent:run1) handoff -> reviewer @a1b2c3d4e5f6:\n  Line one\n  Line two",
		"- #7 10:00:00 system:broker run_phase Succeeded",
		"- #8 (folded 1 plumbing event)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("transcript missing %q:\n%s", want, got)
		}
	}
}
