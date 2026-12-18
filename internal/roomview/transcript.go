// SPDX-License-Identifier: Apache-2.0

package roomview

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/Smana/maku/internal/envelope"
)

// TranscriptLimit is the default window of recent events rendered into a local takeover transcript
// (spec A7).
const TranscriptLimit = 200

// Transcript renders a room's events as inert plain-text lines for a local takeover pack (D13):
// noisy plumbing (tool calls, tool results, turns, presence/status heartbeats) is folded into
// single count lines, and all untrusted text is stripped of control, zero-width and bidi runes.
func Transcript(w io.Writer, events []envelope.Event) error {
	var foldedCount int
	var foldedStart, foldedEnd int64
	flushFolded := func() error {
		if foldedCount == 0 {
			return nil
		}
		var err error
		if foldedCount == 1 {
			_, err = fmt.Fprintf(w, "- #%d (folded 1 plumbing event)\n", foldedStart)
		} else {
			_, err = fmt.Fprintf(w, "- #%d..#%d (folded %d plumbing events)\n", foldedStart, foldedEnd, foldedCount)
		}
		foldedCount = 0
		return err
	}

	for _, ev := range events {
		line, plumbing := transcriptLine(ev)
		if plumbing {
			if foldedCount == 0 {
				foldedStart = ev.Seq
			}
			foldedEnd = ev.Seq
			foldedCount++
			continue
		}
		if err := flushFolded(); err != nil {
			return err
		}
		if line == "" {
			continue
		}
		if _, err := io.WriteString(w, line+"\n"); err != nil {
			return err
		}
	}
	return flushFolded()
}

func transcriptLine(ev envelope.Event) (line string, plumbing bool) {
	switch ev.Type {
	case envelope.ToolCall, envelope.ToolResult, envelope.Turn, envelope.Participant:
		return "", true
	}

	ts := ""
	if !ev.TS.IsZero() {
		ts = ev.TS.UTC().Format("15:04:05") + " "
	}
	who := strip(ev.Actor.ID)
	if ev.Actor.Role != "" {
		who = strip(ev.Actor.Role) + " (" + who + ")"
	}
	prefix := fmt.Sprintf("- #%d %s%s", ev.Seq, ts, who)

	var p map[string]any
	_ = json.Unmarshal(ev.Payload, &p)
	field := func(k string) string {
		if v, ok := p[k]; ok && v != nil {
			return strip(fmt.Sprint(v))
		}
		return ""
	}
	rawField := func(k string) string {
		if v, ok := p[k]; ok && v != nil {
			return cleanBlock(fmt.Sprint(v))
		}
		return ""
	}

	switch ev.Type {
	case envelope.Message:
		kind := field("kind")
		delivery := field("delivery")
		label := "message"
		switch {
		case kind == string(envelope.KindReviewVerdict):
			label = "review_verdict"
			if v := field("verdict"); v != "" {
				label += " " + v
			}
		case kind != "" && kind != string(envelope.KindChat):
			label = kind
		case delivery != "" && delivery != string(envelope.DeliveryNone):
			label = "message (" + delivery + ")"
		}
		return formatTranscriptBody(prefix+" "+label, rawField("text")), false

	case envelope.Handoff:
		label := "handoff"
		if to := field("toRole"); to != "" {
			label += " -> " + to
		}
		if c := field("commit"); c != "" {
			if len(c) > 12 {
				c = c[:12]
			}
			label += " @" + c
		}
		return formatTranscriptBody(prefix+" "+label, rawField("summary")), false

	case envelope.ApprovalRequested:
		label := "approval_requested"
		if id := field("approvalId"); id != "" {
			label += " " + id
		}
		return formatTranscriptBody(prefix+" "+label, rawField("what")), false

	case envelope.ApprovalDecided:
		label := "approval_decided"
		if d := field("decision"); d != "" {
			label += " " + d
		}
		if id := field("approvalId"); id != "" {
			label += " " + id
		}
		return formatTranscriptBody(prefix+" "+label, rawField("reason")), false

	case envelope.Driver:
		parts := []string{"driver"}
		if to := field("driver"); to != "" {
			parts = append(parts, "-> "+to)
		}
		if r := field("reason"); r != "" {
			parts = append(parts, "("+r+")")
		}
		return prefix + " " + strings.Join(parts, " "), false

	case envelope.Screenshot:
		label := "screenshot"
		if caption := field("caption"); caption != "" {
			return formatTranscriptBody(prefix+" "+label, caption), false
		}
		return prefix + " " + label, false

	case envelope.StateChanged:
		kind := field("kind")
		switch kind {
		case "harness_status", "presence", "heartbeat", "usage", "step":
			return "", true
		}
		parts := []string{kind}
		if phase := field("phase"); phase != "" {
			parts = append(parts, phase)
		}
		if reason := field("reason"); reason != "" {
			parts = append(parts, reason)
		}
		return prefix + " " + strings.Join(parts, " "), false

	default:
		return "", true
	}
}

func formatTranscriptBody(head, body string) string {
	body = strings.TrimSpace(body)
	if body == "" {
		return head
	}
	if !strings.Contains(body, "\n") {
		return head + ": " + body
	}
	lines := strings.Split(body, "\n")
	for i := range lines {
		lines[i] = "  " + lines[i]
	}
	return head + ":\n" + strings.Join(lines, "\n")
}
