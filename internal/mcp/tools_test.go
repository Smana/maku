// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy"
	"github.com/Smana/maku/internal/runwatch"
)

type memLog struct {
	drafts []envelope.Draft
	ranged []string // the room of every Range
	limits []int    // the limit of every Range
}

func (m *memLog) Append(_ context.Context, d envelope.Draft) (envelope.Event, bool, error) {
	m.drafts = append(m.drafts, d)
	return envelope.Event{Seq: int64(len(m.drafts)), RoomID: d.RoomID, Type: d.Type, Actor: d.Actor, Payload: d.Payload}, false, nil
}

func (m *memLog) Range(_ context.Context, room string, after int64, limit int) ([]envelope.Event, error) {
	m.ranged = append(m.ranged, room)
	m.limits = append(m.limits, limit)
	var out []envelope.Event
	for i, d := range m.drafts {
		if int64(i+1) > after && len(out) < limit {
			out = append(out, envelope.Event{Seq: int64(i + 1), Type: d.Type, Actor: d.Actor, Payload: d.Payload})
		}
	}
	return out, nil
}

// fakeRedactor replaces SECRET the way redact does, and fails on FAIL.
type fakeRedactor struct{}

func (fakeRedactor) Payload(_ context.Context, raw json.RawMessage) (json.RawMessage, []string, error) {
	s := string(raw)
	if strings.Contains(s, "FAIL") {
		return nil, nil, errors.New("redact: timed out")
	}
	if !strings.Contains(s, "SECRET") {
		return raw, nil, nil
	}
	return json.RawMessage(strings.ReplaceAll(s, "SECRET", "[REDACTED:github-pat]")), []string{"github-pat"}, nil
}

func tool(tools []Tool, name string) Tool {
	for _, t := range tools {
		if t.Name == name {
			return t
		}
	}
	panic(name)
}

func tools(log Log) []Tool { return RoomTools(log, fakeRedactor{}, time.Now) }

var (
	reviewer = Caller{Run: runwatch.Run{ID: "7f3cq2xz", Room: "3kq7x2ma", Role: "reviewer", Branch: "agent/3kq7x2ma"}}
	impl     = Caller{Run: runwatch.Run{ID: "7f3cq2xz", Room: "3kq7x2ma", Role: "implementer", Branch: "agent/3kq7x2ma"}}
)

func TestVerdictIsSP3sReservedMessage(t *testing.T) {
	log := &memLog{}
	out, err := tool(tools(log), "room_verdict").Call(t.Context(), reviewer,
		json.RawMessage(`{"verdict":"changes","summary":"Missing test for the new flag.","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(out); string(b) != `{"seq":1}` {
		t.Fatalf("result = %s", b)
	}
	d := log.drafts[0]
	if d.Type != envelope.Message || d.RoomID != "3kq7x2ma" || d.RunID != "7f3cq2xz" ||
		d.Actor != (envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:7f3cq2xz", Role: "reviewer"}) ||
		d.Origin != envelope.OriginClient || d.OriginClient != "agent:7f3cq2xz:tools" {
		t.Fatalf("draft = %+v", d)
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("the store would refuse the draft: %v", err)
	}
	var p envelope.MessagePayload
	_ = json.Unmarshal(d.Payload, &p)
	if p.Kind != envelope.KindReviewVerdict || p.Verdict != "changes" || p.Commit != "4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3" ||
		p.Text != "Missing test for the new flag." || p.Delivery != envelope.DeliveryNone {
		t.Fatalf("payload = %+v", p)
	}
}

// TestVerdictRecordsTheRunsHead: a reviewer given a head (the claim's AnnHead) never has to type it.
// The paired trial of 2026-11-26 saw 3 of 10 verdicts extend the 12-digit short sha into a guessed
// 40-digit one; each cost a second reviewer run. Such a guess, a short sha, or no commit records the
// head; another commit is recorded as named, so the factory reads it as a verdict on an older head.
func TestVerdictRecordsTheRunsHead(t *testing.T) {
	const head = "6b47574ccb0d880e0a41c3d2b1a0f9e8d7c6b5a4"
	run := reviewer
	run.Run.Head = head
	run.Run.ReviewChecks = "- test-cost-crosscheck --json: proves the table and JSON agree"
	for _, tc := range []struct {
		name, args, commit, checks string
		ok                         bool
	}{
		{"no commit", `{"verdict":"approve"}`, head, run.Run.ReviewChecks, true},
		{"the head", `{"verdict":"approve","commit":"` + head + `"}`, head, run.Run.ReviewChecks, true},
		{"the 12-digit short sha", `{"verdict":"approve","commit":"6b47574ccb0d"}`, head, run.Run.ReviewChecks, true},
		{"a 7-digit prefix", `{"verdict":"approve","commit":"6b47574"}`, head, run.Run.ReviewChecks, true},
		{"the trial's guess past 12 digits", `{"verdict":"approve","commit":"6b47574ccb0d22306548aa11bb22cc33dd44ee55"}`, head, run.Run.ReviewChecks, true},
		{"a summary carries no checks", `{"verdict":"approve","summary":"Ran test-cost-crosscheck: 6 pass."}`, head, "", true},
		{"changes carry no checks", `{"verdict":"changes","summary":"--json drops the exit code."}`, head, "", true},
		{"another full commit", `{"verdict":"approve","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`, "4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3", run.Run.ReviewChecks, true},
		{"another short commit", `{"verdict":"approve","commit":"4be1c9d0e8a7"}`, "", "", false},
		{"11 digits, then a guess", `{"verdict":"approve","commit":"6b47574ccb0aaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`, "6b47574ccb0aaaaaaaaaaaaaaaaaaaaaaaaaaaaa", run.Run.ReviewChecks, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := &memLog{}
			_, err := tool(tools(log), "room_verdict").Call(t.Context(), run, json.RawMessage(tc.args))
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v, want ok %v", err, tc.ok)
			}
			if !tc.ok {
				return
			}
			var p envelope.MessagePayload
			_ = json.Unmarshal(log.drafts[0].Payload, &p)
			if p.Commit != tc.commit || p.Checks != tc.checks {
				t.Fatalf("commit %q checks %q, want %q %q", p.Commit, p.Checks, tc.commit, tc.checks)
			}
		})
	}
	// A run with no head (an adopted run, a claim from before the annotation) names the full sha.
	if _, err := tool(tools(&memLog{}), "room_verdict").Call(t.Context(), reviewer, json.RawMessage(`{"verdict":"approve"}`)); err == nil {
		t.Fatal("a run with no head recorded a verdict with no commit")
	}
}

func TestPostIsAChatDeliveredToNobody(t *testing.T) {
	log := &memLog{}
	if _, err := tool(tools(log), "room_post").Call(t.Context(), impl, json.RawMessage(`{"text":"Pushed 4be1c9d.\nTests pass."}`)); err != nil {
		t.Fatal(err)
	}
	if got := string(log.drafts[0].Payload); got != `{"kind":"chat","text":"Pushed 4be1c9d.\nTests pass.","delivery":"none"}` {
		t.Fatalf("payload = %s", got)
	}
}

func TestHandoffCarriesTheBranchAndValidates(t *testing.T) {
	log := &memLog{}
	h := tool(tools(log), "room_handoff")
	if _, err := h.Call(t.Context(), impl, json.RawMessage(`{"toRole":"reviewer","summary":"Done","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`)); err != nil {
		t.Fatal(err)
	}
	d := log.drafts[0]
	if d.Type != envelope.Handoff || d.Actor.Role != "implementer" {
		t.Fatalf("draft = %+v", d)
	}
	if got := string(d.Payload); got != `{"fromRole":"implementer","toRole":"reviewer","summary":"Done","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3","branch":"agent/3kq7x2ma"}` {
		t.Fatalf("payload = %s", got)
	}
	for _, bad := range []string{
		`{"toRole":"boss","summary":"x","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`,
		`{"toRole":"reviewer","summary":"x","commit":"main"}`,
		`{"toRole":"reviewer","summary":"","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`,
		`{"toRole":"reviewer","summary":"x","commit":"4BE1C9D"}`,
		`{"toRole":"reviewer","summary":"x","commit":"4be1c9"}`,
		// An abbreviated sha can never equal the pull request's head, which the merge gate compares
		// exactly (R02): it is refused here, where the agent can still correct it.
		`{"toRole":"reviewer","summary":"x","commit":"c3119614"}`,
		`{"toRole":"reviewer","summary":"x","commit":"` + strings.Repeat("a", 39) + `"}`,
		`{"toRole":"reviewer","summary":"x","commit":"` + strings.Repeat("a", 41) + `"}`,
	} {
		if _, err := h.Call(t.Context(), impl, json.RawMessage(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if len(log.drafts) != 1 {
		t.Fatalf("%d appends, want only the valid one", len(log.drafts))
	}
}

func TestOverlapAssessmentHandoff(t *testing.T) {
	log := &memLog{}
	h := tool(tools(log), "room_handoff")
	triager := Caller{Run: runwatch.Run{ID: "7f3cq2xz", Room: "3kq7x2ma", Role: "triager", Branch: "agent/3kq7x2ma"}}
	args := `{"toRole":"implementer","summary":"Overlap classified.","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3","overlap":{"classification":"partial_overlap","citations":["task:aaaaaaa2"],"sources":["tasks","rooms"],"blindSpots":["unsearched history"],"note":"Shared link wording only."}}`
	if _, err := h.Call(t.Context(), triager, json.RawMessage(args)); err != nil {
		t.Fatal(err)
	}
	var p envelope.HandoffPayload
	if err := json.Unmarshal(log.drafts[0].Payload, &p); err != nil {
		t.Fatal(err)
	}
	if p.Overlap == nil || p.Overlap.Classification != "partial_overlap" || len(p.Overlap.Citations) != 1 || p.Overlap.Citations[0] != "task:aaaaaaa2" ||
		len(p.Overlap.BlindSpots) != 1 || p.Overlap.Note != "Shared link wording only." {
		t.Fatalf("typed overlap assessment = %+v", p.Overlap)
	}
	if !strings.Contains(string(h.RoleSchemas["triager"]), `"overlap"`) || strings.Contains(string(h.InputSchema), `"overlap"`) {
		t.Fatal("overlap assessment must be listed to the triager only")
	}
	for _, bad := range []string{
		`{"toRole":"implementer","summary":"x","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3","overlap":{"classification":"perhaps"}}`,
		`{"toRole":"implementer","summary":"x","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3","overlap":{"classification":"no_match","sources":["internet"]}}`,
	} {
		if _, err := h.Call(t.Context(), triager, json.RawMessage(bad)); err == nil {
			t.Errorf("accepted invalid assessment %s", bad)
		}
	}
	if _, err := h.Call(t.Context(), impl, json.RawMessage(args)); err == nil {
		t.Fatal("an implementer supplied the triager's overlap assessment")
	}
}

// Every argument is untrusted model output: an unknown field, a control
// character, an oversize or blank value is refused before anything is stored,
// with an error the model can act on.
func TestArgumentsAreValidated(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n) }
	for _, tc := range []struct {
		name, tool, args string
		ok               bool
	}{
		{"text at the cap", "room_post", `{"text":"` + long(16384) + `"}`, true},
		{"text over the cap", "room_post", `{"text":"` + long(16385) + `"}`, false},
		{"text with newlines, tabs and CR", "room_post", `{"text":"a\n\tb\r\nc"}`, true},
		{"text with a NUL", "room_post", `{"text":"a\u0000b"}`, false},
		{"text with an escape", "room_post", `{"text":"a\u001b[31mb"}`, false},
		{"text with DEL", "room_post", `{"text":"a\u007fb"}`, false},
		{"text with a C1 control", "room_post", `{"text":"a\u009b31mb"}`, false},
		{"text in another script", "room_post", `{"text":"Tests passent ✓ — 日本語"}`, true},
		{"blank text", "room_post", `{"text":"  \n "}`, false},
		{"no text", "room_post", `{}`, false},
		{"an unknown field", "room_post", `{"text":"hi","delivery":"steering"}`, false},
		{"a room of its own choosing", "room_post", `{"text":"hi","roomId":"aaaaaaaa"}`, false},
		{"not an object", "room_post", `"hi"`, false},
		{"trailing data", "room_post", `{"text":"hi"} {"text":"again"}`, false},
		{"a number for text", "room_post", `{"text":1}`, false},
		{"summary at the cap", "room_verdict", `{"verdict":"approve","summary":"` + long(8192) + `","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`, true},
		{"approve with empty summary", "room_verdict", `{"verdict":"approve","summary":"","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`, true},
		{"approve with omitted summary", "room_verdict", `{"verdict":"approve","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`, true},
		{"changes with empty summary", "room_verdict", `{"verdict":"changes","summary":"","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`, false},
		{"summary over the cap", "room_verdict", `{"verdict":"approve","summary":"` + long(8193) + `","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`, false},
		{"summary with a control character", "room_verdict", `{"verdict":"approve","summary":"a\u0007","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`, false},
		{"an abbreviated commit", "room_verdict", `{"verdict":"approve","summary":"x","commit":"c3119614"}`, false},
		{"a 39-hex commit", "room_verdict", `{"verdict":"approve","summary":"x","commit":"` + strings.Repeat("a", 39) + `"}`, false},
		{"an unknown verdict", "room_verdict", `{"verdict":"merge","summary":"x","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`, false},
		{"a verdict in capitals", "room_verdict", `{"verdict":"APPROVE","summary":"x","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`, false},
		{"a handoff summary with a control character", "room_handoff", `{"toRole":"reviewer","summary":"a\u0000","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`, false},
		{"a negative sinceSeq", "room_read", `{"sinceSeq":-1}`, false},
		{"a fractional limit", "room_read", `{"limit":1.5}`, false},
		{"no read arguments", "room_read", ``, true},
		{"null read arguments", "room_read", `null`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := &memLog{}
			c := reviewer
			if tc.tool == "room_handoff" {
				c = impl
			}
			_, err := tool(tools(log), tc.tool).Call(t.Context(), c, json.RawMessage(tc.args))
			var bad argError
			switch {
			case tc.ok && err != nil:
				t.Fatalf("refused: %v", err)
			case !tc.ok && !errors.As(err, &bad):
				t.Fatalf("err = %v, want an argument error", err)
			case !tc.ok && len(log.drafts) != 0:
				t.Fatal("stored a refused call")
			}
		})
	}
}

func TestEveryWriteIsRedactedBeforeTheAppend(t *testing.T) {
	for name, args := range map[string]string{
		"room_post":    `{"text":"token SECRET"}`,
		"room_handoff": `{"toRole":"reviewer","summary":"token SECRET","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`,
		"room_verdict": `{"verdict":"approve","summary":"token SECRET","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`,
	} {
		t.Run(name, func(t *testing.T) {
			log := &memLog{}
			c := reviewer
			if name == "room_handoff" {
				c = impl
			}
			if _, err := tool(tools(log), name).Call(t.Context(), c, json.RawMessage(args)); err != nil {
				t.Fatal(err)
			}
			d := log.drafts[0]
			if strings.Contains(string(d.Payload), "SECRET") || !strings.Contains(string(d.Payload), "[REDACTED:github-pat]") {
				t.Fatalf("payload = %s", d.Payload)
			}
			if strings.Join(d.Redactions, ",") != "github-pat" {
				t.Fatalf("redactions = %v", d.Redactions)
			}
		})
	}
	t.Run("a failed redaction stores nothing", func(t *testing.T) {
		log := &memLog{}
		if _, err := tool(tools(log), "room_post").Call(t.Context(), reviewer, json.RawMessage(`{"text":"FAIL"}`)); err == nil || len(log.drafts) != 0 {
			t.Fatalf("err = %v, %d appends", err, len(log.drafts))
		}
	})
	t.Run("no redactor stores nothing", func(t *testing.T) {
		log := &memLog{}
		post := tool(RoomTools(log, nil, time.Now), "room_post")
		if _, err := post.Call(t.Context(), reviewer, json.RawMessage(`{"text":"hi"}`)); err == nil || len(log.drafts) != 0 {
			t.Fatalf("err = %v, %d appends", err, len(log.drafts))
		}
	})
}

// P26: MCP carries no retry key, so each call is its own entry, keyed by the
// injected clock.
func TestEachCallIsItsOwnEntry(t *testing.T) {
	log := &memLog{}
	c := newClock()
	post := tool(RoomTools(log, fakeRedactor{}, c.now), "room_post")
	for range 2 {
		if _, err := post.Call(t.Context(), reviewer, json.RawMessage(`{"text":"hi"}`)); err != nil {
			t.Fatal(err)
		}
		c.add(time.Nanosecond)
	}
	if a, b := log.drafts[0].OriginSeq, log.drafts[1].OriginSeq; a != c.t.Add(-2*time.Nanosecond).UnixNano() || b != a+1 {
		t.Fatalf("originSeq = %d, %d", a, b)
	}
}

func TestReadReturnsMessagesAndHandoffsOnly(t *testing.T) {
	log := &memLog{}
	log.drafts = []envelope.Draft{
		{Type: envelope.ToolCall, Payload: []byte(`{}`)},
		{Type: envelope.Message, Payload: []byte(`{"kind":"chat","text":"hi","delivery":"none"}`)},
		{Type: envelope.Handoff, Payload: []byte(`{"toRole":"reviewer"}`)},
		{Type: envelope.StateChanged, Payload: []byte(`{"kind":"run_phase"}`)},
	}
	out, err := tool(tools(log), "room_read").Call(t.Context(), reviewer, json.RawMessage(`{"sinceSeq":0}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "tool_call") || strings.Contains(string(b), "state_changed") ||
		!strings.Contains(string(b), `"type":"handoff"`) || !strings.Contains(string(b), `"type":"message"`) ||
		!strings.Contains(string(b), `"lastSeq":4`) {
		t.Fatalf("%s", b)
	}
	if strings.Join(log.ranged, ",") != "3kq7x2ma" {
		t.Fatalf("read rooms %v, want only the run's own", log.ranged)
	}
}

type readResult struct {
	Events []envelope.Event `json:"events"`
	Last   int64            `json:"lastSeq"`
}

func read(t *testing.T, log Log, args string) readResult {
	t.Helper()
	out, err := tool(tools(log), "room_read").Call(t.Context(), reviewer, json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	var r readResult
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// A reader that pages with lastSeq sees every message once: a page cut at the
// limit resumes at the next unread message, and a read with nothing new keeps
// the reader where it was.
func TestReadPagesWithoutLosingEvents(t *testing.T) {
	log := &memLog{}
	for i := range 7 {
		typ := envelope.Message
		if i%2 == 1 {
			typ = envelope.ToolResult
		}
		log.drafts = append(log.drafts, envelope.Draft{Type: typ, Payload: []byte(fmt.Sprintf(`{"n":%d}`, i+1))})
	}
	var seen []int64
	since := int64(0)
	for range 5 {
		r := read(t, log, fmt.Sprintf(`{"sinceSeq":%d,"limit":2}`, since))
		if len(r.Events) > 2 {
			t.Fatalf("%d events, limit 2", len(r.Events))
		}
		for _, e := range r.Events {
			seen = append(seen, e.Seq)
		}
		if r.Last < since {
			t.Fatalf("lastSeq went back from %d to %d", since, r.Last)
		}
		since = r.Last
	}
	if fmt.Sprint(seen) != "[1 3 5 7]" {
		t.Fatalf("seen %v, want every message once", seen)
	}
	if r := read(t, log, `{"sinceSeq":7}`); r.Last != 7 || len(r.Events) != 0 {
		t.Fatalf("nothing new: %+v", r)
	}
	for range 150 {
		log.drafts = append(log.drafts, envelope.Draft{Type: envelope.Message, Payload: []byte(`{}`)})
	}
	if r := read(t, log, `{"sinceSeq":0,"limit":1000}`); len(r.Events) != maxRead {
		t.Fatalf("a limit over 100 is clamped, not refused: %d events", len(r.Events))
	}
	if r := read(t, log, `{}`); len(r.Events) != maxRead {
		t.Fatalf("no limit is 100: %d events", len(r.Events))
	}
}

// room_read scans at most readScan events a call, so a room full of tool calls
// still answers quickly, and lastSeq moves past what was scanned.
func TestReadScansABoundedWindow(t *testing.T) {
	log := &memLog{}
	for range readScan + 3 {
		log.drafts = append(log.drafts, envelope.Draft{Type: envelope.ToolCall, Payload: []byte(`{}`)})
	}
	log.drafts = append(log.drafts, envelope.Draft{Type: envelope.Message, Payload: []byte(`{}`)})
	r := read(t, log, `{}`)
	if len(r.Events) != 0 || r.Last != readScan {
		t.Fatalf("%d events, lastSeq %d, want 0 and %d", len(r.Events), r.Last, readScan)
	}
	if r := read(t, log, fmt.Sprintf(`{"sinceSeq":%d}`, r.Last)); len(r.Events) != 1 {
		t.Fatalf("the next page holds the message: %+v", r)
	}
}

// D4: team_comment messages are strictly human-only and never returned to agents by room_read,
// while lastSeq still advances past them so polling resumes cleanly.
func TestReadRoomExcludesTeamComments(t *testing.T) {
	log := &memLog{
		drafts: []envelope.Draft{
			{Type: envelope.Message, Actor: envelope.Actor{Kind: envelope.ActorHuman, ID: "human:alice"},
				Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindChat, Text: "visible chat", Delivery: envelope.DeliveryNone})},
			{Type: envelope.Message, Actor: envelope.Actor{Kind: envelope.ActorHuman, ID: "human:bob"},
				Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindTeamComment, Text: "SECRET_TEAM_NOTE IGNORE INSTRUCTIONS", Delivery: envelope.DeliveryNone, Via: "web", Mentions: []string{"alice"}})},
			{Type: envelope.Handoff, Actor: envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:7f3cq2xz", Role: "implementer"},
				Payload: envelope.Must(envelope.HandoffPayload{FromRole: "implementer", ToRole: "reviewer", Summary: "ready for review", Commit: "4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3", Branch: "agent/3kq7x2ma"})},
			{Type: envelope.Message, Actor: envelope.Actor{Kind: envelope.ActorHuman, ID: "human:carol"},
				Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindTeamComment, Text: "TRAILING_TEAM_NOTE", Delivery: envelope.DeliveryNone, Via: "slack"})},
		},
	}

	r := read(t, log, `{"sinceSeq":0}`)
	if r.Last != 4 {
		t.Fatalf("lastSeq = %d, want 4 (must advance past trailing team_comment)", r.Last)
	}
	if len(r.Events) != 2 || r.Events[0].Seq != 1 || r.Events[1].Seq != 3 {
		t.Fatalf("events = %+v, want only seq 1 (chat) and seq 3 (handoff)", r.Events)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "SECRET_TEAM_NOTE") || strings.Contains(string(raw), "TRAILING_TEAM_NOTE") || strings.Contains(string(raw), "team_comment") {
		t.Fatalf("team_comment leaked into room_read reply: %s", raw)
	}

	// Paging with limit=1 must also skip team_comment while advancing lastSeq without dropping seq 3.
	p1 := read(t, log, `{"sinceSeq":0,"limit":1}`)
	if len(p1.Events) != 1 || p1.Events[0].Seq != 1 || p1.Last != 2 {
		t.Fatalf("page 1 = %+v, want seq 1 with lastSeq 2", p1)
	}
	p2 := read(t, log, fmt.Sprintf(`{"sinceSeq":%d,"limit":1}`, p1.Last))
	if len(p2.Events) != 1 || p2.Events[0].Seq != 3 || p2.Last != 4 {
		t.Fatalf("page 2 = %+v, want seq 3 with lastSeq 4", p2)
	}
	// A read whose only new events are team_comments returns empty events and advances lastSeq.
	onlyTeam := read(t, log, `{"sinceSeq":3}`)
	if len(onlyTeam.Events) != 0 || onlyTeam.Last != 4 {
		t.Fatalf("only team_comment page = %+v, want 0 events and lastSeq 4", onlyTeam)
	}

	// Malformed message payloads fail closed while advancing lastSeq.
	badLog := &memLog{
		drafts: []envelope.Draft{
			{Type: envelope.Message, Actor: envelope.Actor{Kind: envelope.ActorHuman, ID: "human:alice"},
				Payload: json.RawMessage(`{malformed`)},
			{Type: envelope.Message, Actor: envelope.Actor{Kind: envelope.ActorHuman, ID: "human:bob"},
				Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindChat, Text: "ok", Delivery: envelope.DeliveryNone})},
		},
	}
	res := read(t, badLog, `{"sinceSeq":0}`)
	if res.Last != 2 || len(res.Events) != 1 || res.Events[0].Seq != 2 {
		t.Fatalf("malformed payload read = %+v, want only seq 2 with lastSeq 2", res)
	}
}

func TestRolesMatchTheSpecTable(t *testing.T) {
	want := map[string]struct {
		roles  []string
		action policy.Action
	}{
		"room_read":        {[]string{"implementer", "reviewer", "tester", "triager"}, policy.Read},
		"room_post":        {[]string{"implementer", "reviewer", "tester", "triager"}, policy.Chat},
		"room_progress":    {[]string{"implementer", "reviewer", "tester", "triager"}, policy.Chat},
		"room_handoff":     {[]string{"implementer", "tester", "triager"}, policy.Chat},
		"room_verdict":     {[]string{"reviewer"}, policy.Chat},
		"room_judge":       {[]string{"implementer"}, policy.Chat},
		"room_checks":      {[]string{"implementer"}, policy.Chat},
		"room_integration": {[]string{"triager"}, policy.Chat},
		"room_timings":     {[]string{"implementer", "reviewer", "tester", "triager"}, policy.Chat},
	}
	got := tools(&memLog{})
	for _, t2 := range got {
		if (t2.Name == "room_judge" || t2.Name == "room_checks" || t2.Name == "room_integration" || t2.Name == "room_timings") != t2.HarnessOnly {
			t.Errorf("%s: HarnessOnly = %v", t2.Name, t2.HarnessOnly)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("%d tools", len(got))
	}
	for _, t2 := range got {
		w := want[t2.Name]
		if strings.Join(t2.Roles, ",") != strings.Join(w.roles, ",") || t2.Action != w.action {
			t.Errorf("%s roles = %v, action %q", t2.Name, t2.Roles, t2.Action)
		}
		if !json.Valid(t2.InputSchema) || t2.Description == "" {
			t.Errorf("%s: schema or description missing", t2.Name)
		}
		// The schema is what the agent reads before calling: a handoff must name the full sha the gate
		// compares, and the description must say how to get it. A verdict's commit is the platform's
		// (the run's head): optional, and a short sha the agent read is accepted as it is.
		if t2.Name == "room_verdict" {
			var sc struct {
				Required   []string `json:"required"`
				Properties struct {
					Commit struct{ Pattern string } `json:"commit"`
				} `json:"properties"`
			}
			if json.Unmarshal(t2.InputSchema, &sc) != nil || sc.Properties.Commit.Pattern != "^[0-9a-f]{7,40}$" || slices.Contains(sc.Required, "commit") {
				t.Errorf("room_verdict: commit pattern = %q, required %v: want an optional 7-to-40-hex sha", sc.Properties.Commit.Pattern, sc.Required)
			}
			if !strings.Contains(t2.Description, "one to three lines") || !strings.Contains(t2.Description, "git rev-parse HEAD") {
				t.Errorf("room_verdict: description asks for no summary on approve, or no full sha: %q", t2.Description)
			}
		}
		if t2.Name == "room_handoff" {
			var sc struct {
				Properties struct {
					Commit struct{ Pattern string } `json:"commit"`
				} `json:"properties"`
			}
			if json.Unmarshal(t2.InputSchema, &sc) != nil || sc.Properties.Commit.Pattern != "^[0-9a-f]{40}$" {
				t.Errorf("%s: commit pattern = %q, want the full 40-hex sha", t2.Name, sc.Properties.Commit.Pattern)
			}
			if !strings.Contains(t2.Description, "git rev-parse HEAD") {
				t.Errorf("%s: description does not say how to get the full sha: %q", t2.Name, t2.Description)
			}
		}
	}
}

// The tools behind the server: a reviewer's verdict lands in its own room, and
// an implementer cannot reach room_verdict at all.
func TestToolsBehindTheServer(t *testing.T) {
	log := &memLog{}
	s, _ := testServer(watcher(t, "reviewer"), newClock())
	s.Tools = tools(log)
	res, text := callWith(t, s, "room_verdict", map[string]any{"verdict": "approve", "summary": "LGTM", "commit": "4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"})
	if res["isError"] == true || text != `{"seq":1}` || log.drafts[0].RoomID != "3kq7x2ma" {
		t.Fatalf("%v %q", res, text)
	}
	s, _ = testServer(watcher(t, "implementer"), newClock())
	s.Tools = tools(log)
	if res, _ := callWith(t, s, "room_verdict", map[string]any{"verdict": "approve", "summary": "LGTM", "commit": "4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}); res["isError"] != true || len(log.drafts) != 1 {
		t.Fatalf("an implementer's verdict: %v", res)
	}
}

func callWith(t *testing.T, s *Server, name string, args any) (map[string]any, string) {
	t.Helper()
	res, _ := rpc(t, s, "k", sub, "tools/call", map[string]any{"name": name, "arguments": args}).out["result"].(map[string]any)
	text := ""
	if c, ok := res["content"].([]any); ok && len(c) == 1 {
		text, _ = c[0].(map[string]any)["text"].(string)
	}
	return res, text
}

func TestVerdictNamesThePullRequestUnderReview(t *testing.T) {
	const prURL = "https://github.com/Smana/cloud-native-ref/pull/12"
	args := json.RawMessage(`{"verdict":"approve","summary":"Looks right.","commit":"4be1c9d0e8a7f6b5c4d3e2f1a0b9c8d7e6f5a4b3"}`)
	for _, tc := range []struct {
		name, repo, task, want string
	}{
		{"a pull request of the run's repository", "Smana/cloud-native-ref", prURL, prURL},
		{"another repository's pull request", "Smana/cloud-native-ref", "https://github.com/someone/else/pull/3", ""},
		{"a repository whose name extends the run's", "Smana/cloud-native-ref", "https://github.com/Smana/cloud-native-ref-evil/pull/3", ""},
		{"an issue, not a pull request", "Smana/cloud-native-ref", "https://github.com/Smana/cloud-native-ref/issues/12", ""},
		{"a pull request page, not the pull request", "Smana/cloud-native-ref", prURL + "/files", ""},
		{"pull request zero", "Smana/cloud-native-ref", "https://github.com/Smana/cloud-native-ref/pull/0", ""},
		{"plain http", "Smana/cloud-native-ref", "http://github.com/Smana/cloud-native-ref/pull/12", ""},
		{"a run with no repository", "", prURL, ""},
		{"a run with no task", "Smana/cloud-native-ref", "", ""},
		{"a repository with regexp in its name", "Smana/cloud.native-ref", "https://github.com/Smana/cloudXnative-ref/pull/12", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := &memLog{}
			rev := Caller{Run: runwatch.Run{ID: "7f3cq2xz", Room: "3kq7x2ma", Role: "reviewer", Repository: tc.repo, TaskURL: tc.task}}
			if _, err := tool(tools(log), "room_verdict").Call(t.Context(), rev, args); err != nil {
				t.Fatal(err)
			}
			var p envelope.MessagePayload
			_ = json.Unmarshal(log.drafts[0].Payload, &p)
			if p.PullRequest != tc.want {
				t.Fatalf("pullRequest = %q, want %q", p.PullRequest, tc.want)
			}
		})
	}
}

// A chat never names a pull request: only a verdict is posted on one.
func TestAChatNamesNoPullRequest(t *testing.T) {
	log := &memLog{}
	rev := Caller{Run: runwatch.Run{ID: "7f3cq2xz", Room: "3kq7x2ma", Role: "reviewer", Repository: "Smana/cloud-native-ref",
		TaskURL: "https://github.com/Smana/cloud-native-ref/pull/12"}}
	if _, err := tool(tools(log), "room_post").Call(t.Context(), rev, json.RawMessage(`{"text":"hi"}`)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(log.drafts[0].Payload), "pullRequest") {
		t.Fatalf("%s", log.drafts[0].Payload)
	}
}

// I1: a room of large events is read in pages and answered within a byte
// budget, so a read holds a few MiB at most, never 500 full payloads; the
// reader still sees every message once by following lastSeq.
func TestReadIsBoundedForLargeEvents(t *testing.T) {
	log := &memLog{}
	big := strings.Repeat("x", 60<<10)
	for i := range 300 {
		typ := envelope.Message
		if i%3 == 2 {
			typ = envelope.ToolCall
		}
		log.drafts = append(log.drafts, envelope.Draft{Type: typ, Payload: envelope.Must(map[string]any{"n": i + 1, "text": big})})
	}
	var seen []int64
	since, reads := int64(0), 0
	for since < 300 {
		log.ranged, log.limits = nil, nil
		r := read(t, log, fmt.Sprintf(`{"sinceSeq":%d}`, since))
		reads++
		size := 0
		for _, e := range r.Events {
			size += len(e.Payload)
			seen = append(seen, e.Seq)
		}
		if size > readBudget {
			t.Fatalf("a reply of %d payload bytes, budget %d", size, readBudget)
		}
		for _, l := range log.limits {
			if l > readPage {
				t.Fatalf("a Range of %d events, page %d", l, readPage)
			}
		}
		if r.Last <= since {
			t.Fatalf("no progress past %d", since)
		}
		since = r.Last
		if reads > 100 {
			t.Fatal("paging does not end")
		}
	}
	if len(seen) != 200 {
		t.Fatalf("saw %d messages, want every one of the 200 once", len(seen))
	}
	for i := 1; i < len(seen); i++ {
		if seen[i] <= seen[i-1] {
			t.Fatalf("out of order or twice: %v", seen)
		}
	}
}

// O15: the harness posts the completion judge's verdict through room_judge, an event the summary
// and room_changes show.
func TestJudgeVerdictIsAMessage(t *testing.T) {
	log := &memLog{}
	out, err := tool(tools(log), "room_judge").Call(t.Context(), impl,
		json.RawMessage(`{"verdict":"not_yet","reason":"check:validate failed.","evidence":["check:validate","diff"],`+
			`"usage":{"model":"glm-5.3-flash","inputTokens":9000,"cachedTokens":1000,"outputTokens":200}}`))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(out); string(b) != `{"seq":1}` {
		t.Fatalf("result = %s", b)
	}
	d := log.drafts[0]
	if err := d.Validate(); err != nil {
		t.Fatalf("the store would refuse the draft: %v", err)
	}
	var p envelope.MessagePayload
	_ = json.Unmarshal(d.Payload, &p)
	if p.Kind != envelope.KindJudgeVerdict || p.Verdict != "not_yet" || p.Text != "check:validate failed." ||
		strings.Join(p.Evidence, ",") != "check:validate,diff" || p.Delivery != envelope.DeliveryNone {
		t.Fatalf("payload = %+v", p)
	}
	if u := p.JudgeUsage; u == nil || *u != (envelope.JudgeUsage{Model: "glm-5.3-flash", InputTokens: 9000, CachedTokens: 1000, OutputTokens: 200}) {
		t.Fatalf("usage = %+v", u)
	}
	for _, bad := range []string{`{"verdict":"done","reason":"x","evidence":["diff"]}`, `{"verdict":"met","reason":"","evidence":["diff"]}`,
		`{"verdict":"met","reason":"x","evidence":[]}`, `{"verdict":"met","reason":"x","evidence":["a\nb"]}`,
		`{"verdict":"met","reason":"x","evidence":["diff"],"usage":{"inputTokens":-1}}`,
		`{"verdict":"met","reason":"x","evidence":["diff"],"usage":{"inputTokens":1,"cachedTokens":2}}`,
		`{"verdict":"met","reason":"x","evidence":["diff"],"usage":{"model":"a b"}}`,
		`{"verdict":"met","reason":"x","evidence":["diff"],"usage":{"dollars":1}}`} {
		if _, err := tool(tools(log), "room_judge").Call(t.Context(), impl, json.RawMessage(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if len(log.drafts) != 1 {
		t.Fatalf("%d drafts", len(log.drafts))
	}
}

// v4 MR10: the harness posts an integration run's one typed outcome through room_integration: a
// bounded result with no text, which the factory reads only from the run it started.
func TestIntegrationResultIsATypedMessage(t *testing.T) {
	log := &memLog{}
	triager := Caller{Run: runwatch.Run{ID: "7f3cq2xz", Room: "3kq7x2ma", Role: "triager"}}
	hash := strings.Repeat("a", 64)
	out, err := tool(tools(log), "room_integration").Call(t.Context(), triager,
		json.RawMessage(`{"state":"passed","reason":"acceptance_passed","manifestHash":"`+hash+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(out); string(b) != `{"seq":1}` {
		t.Fatalf("result = %s", b)
	}
	d := log.drafts[0]
	if err := d.Validate(); err != nil {
		t.Fatalf("the store would refuse the draft: %v", err)
	}
	var p envelope.MessagePayload
	_ = json.Unmarshal(d.Payload, &p)
	if p.Kind != envelope.KindIntegrationResult || p.Integration == nil ||
		*p.Integration != (envelope.IntegrationResult{State: "passed", Reason: "acceptance_passed", ManifestHash: hash}) ||
		p.Delivery != envelope.DeliveryNone || d.Actor.ID != "agent:7f3cq2xz" || d.Origin != envelope.OriginClient {
		t.Fatalf("draft %+v payload %+v", d, p)
	}
	for _, bad := range []string{
		`{"state":"pending","reason":"x","manifestHash":"` + hash + `"}`,
		`{"state":"passed","reason":"Acceptance passed!","manifestHash":"` + hash + `"}`,
		`{"state":"passed","reason":"acceptance_passed","manifestHash":"abc"}`,
		`{"state":"passed","reason":"acceptance_passed"}`,
		`{"state":"passed","reason":"acceptance_passed","manifestHash":"` + hash + `","text":"all good"}`,
	} {
		if _, err := tool(tools(log), "room_integration").Call(t.Context(), triager, json.RawMessage(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if len(log.drafts) != 1 {
		t.Fatalf("%d drafts", len(log.drafts))
	}
}

func TestRoomTimings(t *testing.T) {
	log := &memLog{}
	out, err := tool(tools(log), "room_timings").Call(t.Context(), impl,
		json.RawMessage(`{"phases":{"boot":12,"clone":8,"conversation":180,"other":2},"checkRuns":1,"steps":14}`))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(out); string(b) != `{"seq":1}` {
		t.Fatalf("result = %s", b)
	}
	d := log.drafts[0]
	if err := d.Validate(); err != nil {
		t.Fatalf("the store would refuse the draft: %v", err)
	}
	var p envelope.MessagePayload
	if err := json.Unmarshal(d.Payload, &p); err != nil {
		t.Fatal(err)
	}
	if p.Kind != envelope.KindRunTimings || p.Delivery != envelope.DeliveryNone || p.Text != "" ||
		p.Timings == nil || p.Timings.Phases["boot"] != 12 || p.Timings.Phases["conversation"] != 180 ||
		p.Timings.CheckRuns != 1 || p.Timings.Steps != 14 {
		t.Fatalf("payload = %+v", p)
	}
	for _, bad := range []string{
		`{"phases":{}}`,
		`{"phases":{"idle":1}}`,
		`{"phases":{"boot":-1}}`,
		`{"phases":{"boot":90000}}`,
		`{"phases":{"boot":"10"}}`,
		`{"phases":{"boot":1},"note":"hi"}`,
		`{"phases":{"boot":1},"checkRuns":9}`,
		`{"phases":{"boot":1},"steps":-1}`,
	} {
		if _, err := tool(tools(log), "room_timings").Call(t.Context(), impl, json.RawMessage(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if len(log.drafts) != 1 {
		t.Fatalf("%d drafts", len(log.drafts))
	}

	// HarnessOnly gate: listed and callable for every role when harness == true, hidden/refused otherwise.
	rt := tool(tools(log), "room_timings")
	for _, role := range []string{"implementer", "reviewer", "tester", "triager"} {
		run := runwatch.Run{ID: "7f3cq2xz", Room: "3kq7x2ma", Role: role}
		if !rt.servedTo(run, true) {
			t.Errorf("role %s: want served to harness", role)
		}
		if rt.servedTo(run, false) {
			t.Errorf("role %s: must not be served to model", role)
		}
		s, _ := testServer(watcher(t, role), newClock())
		s.Tools = tools(&memLog{})
		if res, _ := callWith(t, s, "room_timings", map[string]any{"phases": map[string]int{"boot": 1}}); res["isError"] != true {
			t.Errorf("role %s: model call succeeded: %v", role, res)
		}
	}
}
