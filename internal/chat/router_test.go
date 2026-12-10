// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/intent"
)

// acts is a place whose intentActions turn on exactly the listed intents.
func acts(on ...intent.Intent) func(intent.Intent) bool {
	return func(i intent.Intent) bool { return slices.Contains(on, i) }
}

// allActs turns every write intent on.
var allActs = acts(intent.Stop, intent.Retry, intent.RetryDeeper, intent.Answer, intent.PlanApprove, intent.PlanRevise,
	intent.PlanSplit, intent.SplitAccept, intent.SplitDecline, intent.Steer, intent.Amend)

// route reads text as the router does: the phrase, the pause only when the router asks for it, then
// the decision.
func route(text string, f ThreadFacts, pause string) Decision {
	p := ReadPhrase(text)
	if NeedsPause(p, f) {
		f.Pause = pause
	}
	return RouteReply(p, f)
}

func TestReadPhrase_Tier0Vocabulary(t *testing.T) {
	for text, want := range map[string]Phrase{
		"status":                 {Intent: intent.Status},
		"What's the status?":     {Intent: intent.Status},
		"pr":                     {Intent: intent.PR},
		"changes":                {Intent: intent.Changes},
		"what changed":           {Intent: intent.Changes},
		"needs":                  {Intent: intent.Needs},
		"needs me":               {Intent: intent.Needs},
		"stop":                   {Intent: intent.Stop},
		"cancel":                 {Intent: intent.Stop},
		"retry":                  {Intent: intent.Retry},
		"retry   deeper!":        {Intent: intent.RetryDeeper},
		"approve plan":           {Intent: intent.PlanApprove},
		"split":                  {Intent: intent.PlanSplit},
		"accept split":           {Intent: intent.SplitAccept},
		"decline split":          {Intent: intent.SplitDecline},
		"steer: prefer the CLI":  {Intent: intent.Steer, Text: "prefer the CLI"},
		"edit: fix typo":         {Intent: intent.SteerEdit, Text: "fix typo"},
		"Amend:  also\nthe docs": {Intent: intent.Amend, Text: "also\nthe docs"},
		"steer:":                 {Intent: intent.Unknown, Text: "steer:"},
		"please stop it now":     {Intent: intent.Unknown, Text: "please stop it now"},
	} {
		if got := ReadPhrase(text); got != want {
			t.Errorf("ReadPhrase(%q) = %+v, want %+v", text, got, want)
		}
	}
	for _, p := range Phrases() {
		if ReadPhrase(p).Intent == intent.Unknown {
			t.Errorf("listed phrase %q reads as unknown", p)
		}
	}
}

// Bug #5, R13: reads answer anyone; writes, state capture and tier 1 are the requester's alone.
func TestRouter_NonAuthorReadOnlyOnly(t *testing.T) {
	reader := ThreadFacts{Rooms: 1, Acts: allActs, Classify: true, Live: true}
	for _, text := range []string{"status", "pr", "what changed", "needs me"} {
		if d := route(text, reader, ""); d.Route != RouteAnswer {
			t.Errorf("reader %q = %+v, want an answer", text, d)
		}
	}
	// Final review I2: a split decision is a maintainer card (spec §4.5): anyone in the thread may
	// draw its Confirm, which stays bound to them; the factory decides their standing.
	for _, text := range []string{"accept split", "decline split"} {
		if !NeedsPause(ReadPhrase(text), reader) {
			t.Errorf("a reader's %q did not ask for the pause", text)
		}
		if d := route(text, reader, PauseSplitProposed); d.Route != RouteConfirm {
			t.Errorf("reader %q = %+v, want its Confirm", text, d)
		}
	}
	for _, text := range []string{"stop", "steer: x", "amend: y", "approve plan", "retry deeper"} {
		if d := route(text, reader, PausePlanReview); d.Route != RouteRequesterOnly {
			t.Errorf("reader %q = %+v, want requester_only", text, d)
		}
	}
	// A reader's free text during a pause is neither captured nor classified.
	for _, pause := range []string{PauseNeedsAuthor, PausePlanReview, ""} {
		p := ReadPhrase("use postgres 17")
		if NeedsPause(p, reader) {
			t.Errorf("a reader's reply asked for the pause")
		}
		if d := route("use postgres 17", reader, pause); d.Route != RouteUnknown {
			t.Errorf("reader free text in %q = %+v, want unknown (no capture, no tier 1)", pause, d)
		}
	}
}

func TestRouter_StateAwareCapture_NeedsAuthorAndPlanReview(t *testing.T) {
	author := ThreadFacts{Requester: true, Rooms: 1, Acts: allActs, Classify: true, Live: true}
	if d := route("use postgres 17", author, PauseNeedsAuthor); d != (Decision{Route: RouteConfirm, Intent: intent.Answer, Text: "use postgres 17"}) {
		t.Fatalf("needs_author capture = %+v", d)
	}
	if d := route("also update\n the  docs", author, PausePlanReview); d != (Decision{Route: RouteConfirm, Intent: intent.PlanRevise, Text: "also update the docs"}) {
		t.Fatalf("plan_review capture = %+v", d)
	}
	// Not paused, or the capture's act off: tier 1 reads it instead.
	if d := route("use postgres 17", author, ""); d.Route != RouteClassify {
		t.Fatalf("no pause = %+v, want classify", d)
	}
	off := author
	off.Acts = acts(intent.Stop)
	if d := route("use postgres 17", off, PauseNeedsAuthor); d.Route != RouteClassify {
		t.Fatalf("answer off = %+v, want classify", d)
	}
	// R14: a thread hosting two rooms refuses the capture and skips tier 1.
	many := author
	many.Rooms = 2
	if d := route("use postgres 17", many, PauseNeedsAuthor); d.Route != RouteManyRooms {
		t.Fatalf("multi-room capture = %+v", d)
	}
	if d := route("hello there", many, ""); d.Route != RouteUnknown {
		t.Fatalf("multi-room free text = %+v, want unknown without tier 1", d)
	}
	for _, text := range []string{"stop", "steer: x", "approve plan"} {
		if d := route(text, many, PausePlanReview); d.Route != RouteManyRooms {
			t.Errorf("multi-room %q = %+v", text, d)
		}
	}
	if d := route("status", many, ""); d.Route != RouteAnswer {
		t.Fatalf("multi-room read = %+v", d)
	}
}

func TestRouter_Tier0Writes(t *testing.T) {
	author := ThreadFacts{Requester: true, Rooms: 1, Acts: allActs}
	for text, want := range map[string]Decision{
		"stop":           {Route: RouteConfirm, Intent: intent.Stop},
		"cancel":         {Route: RouteConfirm, Intent: intent.Stop},
		"retry deeper":   {Route: RouteConfirm, Intent: intent.RetryDeeper},
		"steer: smaller": {Route: RouteConfirm, Intent: intent.Steer, Text: "smaller"},
		"amend: a\nb":    {Route: RouteConfirm, Intent: intent.Amend, Text: "a\nb"},
		"approve plan":   {Route: RouteConfirm, Intent: intent.PlanApprove},
		"split":          {Route: RouteConfirm, Intent: intent.PlanSplit},
	} {
		if d := route(text, author, PausePlanReview); d != want {
			t.Errorf("%q = %+v, want %+v", text, d, want)
		}
	}
	if d := route("answer: use 17", author, PauseNeedsAuthor); d != (Decision{Route: RouteConfirm, Intent: intent.Answer, Text: "use 17"}) {
		t.Errorf("answer: in its pause = %+v", d)
	}
	if d := route("answer: use 17", author, ""); d != (Decision{Route: RouteNotPaused, Intent: intent.Answer}) {
		t.Errorf("answer: outside its pause = %+v", d)
	}
	if d := route("accept split", author, PausePlanReview); d != (Decision{Route: RouteNotPaused, Intent: intent.SplitAccept}) {
		t.Errorf("accept split outside its pause = %+v", d)
	}
	if d := route("decline split", author, PauseSplitProposed); d != (Decision{Route: RouteConfirm, Intent: intent.SplitDecline}) {
		t.Errorf("decline split in its pause = %+v", d)
	}
	// An act that is off: stop and retry keep their help line, the loop acts say they are off.
	none := ThreadFacts{Requester: true, Rooms: 1, Acts: acts()}
	if d := route("stop", none, ""); d != (Decision{Route: RouteAnswer, Intent: intent.Stop}) {
		t.Errorf("stop off = %+v", d)
	}
	if d := route("steer: x", none, ""); d != (Decision{Route: RouteNotEnabled, Intent: intent.Steer}) {
		t.Errorf("steer off = %+v", d)
	}
	if d := route("steer: x", ThreadFacts{Requester: true, Rooms: 1}, ""); d.Route != RouteNotEnabled {
		t.Errorf("nil Acts = %+v, want every act off", d)
	}
}

// Bug #3a: the broker's mode is the authority; the place only narrows it.
func TestRouter_Tier1LiveGraduatesReadAndWrite(t *testing.T) {
	live := ThreadFacts{Requester: true, Rooms: 1, Acts: allActs, Classify: true, Live: true}
	reply := "can you bump to a stronger model and try again?"
	if d := Graduate(IntentResult{Intent: "retry_deeper", Confidence: 0.91}, reply, live); d != (Decision{Route: RouteConfirm, Intent: intent.RetryDeeper}) {
		t.Fatalf("retry_deeper = %+v, want its Confirm", d)
	}
	if d := Graduate(IntentResult{Intent: "pr", Confidence: 0.95}, "what's the PR link?", live); d != (Decision{Route: RouteAnswer, Intent: intent.PR}) {
		t.Fatalf("pr = %+v, want the answer", d)
	}
	for _, res := range []IntentResult{{Intent: "unknown", Confidence: 0.4}, {Intent: "unknown", Reason: "phase_gated"}, {Intent: "tenth_label", Confidence: 0.99}} {
		if d := Graduate(res, reply, live); d.Route != RouteUnknown {
			t.Fatalf("%+v = %+v, want the hint", res, d)
		}
	}
	if d := Graduate(IntentResult{Intent: "retry_deeper", Confidence: 0.91, Shadow: true}, reply, live); d.Route != RouteShadow {
		t.Fatalf("a shadow answer = %+v, want recorded only", d)
	}
	shadowPlace := live
	shadowPlace.Live = false
	if d := Graduate(IntentResult{Intent: "stop", Confidence: 0.99}, reply, shadowPlace); d.Route != RouteShadow {
		t.Fatalf("a shadow channel = %+v, want recorded only", d)
	}
	// Text labels carry their span, or the whole reply when the span is empty, within R15's bounds.
	if d := Graduate(IntentResult{Intent: "steer", Text: "use the CLI"}, "please use the CLI", live); d != (Decision{Route: RouteConfirm, Intent: intent.Steer, Text: "use the CLI"}) {
		t.Fatalf("steer = %+v", d)
	}
	if d := Graduate(IntentResult{Intent: "amend"}, "also the docs", live); d != (Decision{Route: RouteConfirm, Intent: intent.Amend, Text: "also the docs"}) {
		t.Fatalf("amend = %+v", d)
	}
	narrowed := live
	narrowed.Acts = acts(intent.Stop)
	if d := Graduate(IntentResult{Intent: "amend", Text: "x"}, "x", narrowed); d.Route != RouteNotEnabled {
		t.Fatalf("amend with the act off = %+v", d)
	}
	// A span that bounds to nothing falls back to the whole reply (SI4).
	if d := Graduate(IntentResult{Intent: "steer", Text: "\u200b"}, "use the CLI", live); d != (Decision{Route: RouteConfirm, Intent: intent.Steer, Text: "use the CLI"}) {
		t.Fatalf("empty-bound span = %+v", d)
	}
	// A tier 1 stop with its act off says it is off (counted act_off), not tier 0's help line.
	if d := Graduate(IntentResult{Intent: "stop"}, "x", narrowed); d.Route != RouteConfirm {
		t.Fatalf("stop with its act on = %+v", d)
	}
	noStop := live
	noStop.Acts = acts()
	if d := Graduate(IntentResult{Intent: "retry"}, "x", noStop); d != (Decision{Route: RouteNotEnabled, Intent: intent.Retry}) {
		t.Fatalf("retry label with the act off = %+v", d)
	}
	reader := live
	reader.Requester = false
	if d := Graduate(IntentResult{Intent: "stop"}, "x", reader); d.Route != RouteRequesterOnly {
		t.Fatalf("a reader's label = %+v", d)
	}
}

func TestRouter_OffNeverClassifies(t *testing.T) {
	off := ThreadFacts{Requester: true, Rooms: 1, Acts: allActs}
	if d := route("could you look at this", off, ""); d.Route != RouteUnknown {
		t.Fatalf("intents off = %+v, want unknown", d)
	}
}

// R15: the adapter caps before it draws the Confirm.
func TestBound_CapsEachText(t *testing.T) {
	long := strings.Repeat("é", 3000)
	for _, tc := range []struct {
		i   intent.Intent
		max int
		one bool
	}{
		{intent.PlanRevise, intent.MaxPlanNote, true},
		{intent.Answer, MaxAnswerText, true},
		{intent.Steer, intent.MaxSteerText, false},
		{intent.Amend, envelope.MaxAmendText, false},
	} {
		got := Bound(tc.i, "a\n b\x00\u202e "+long)
		if len(got) > tc.max || !strings.HasPrefix(got, "a") || strings.ContainsAny(got, "\x00\u202e") {
			t.Errorf("%s: %d bytes, prefix %q", tc.i, len(got), got[:4])
		}
		if tc.one && strings.Contains(got, "\n") {
			t.Errorf("%s kept a newline", tc.i)
		}
		if !tc.one && !strings.Contains(got, "\n") {
			t.Errorf("%s lost its newline", tc.i)
		}
	}
	if !intent.PlanNoteOK(Bound(intent.PlanRevise, " x  "+strings.Repeat("y ", 600))) {
		t.Fatal("a capped revise note is not PlanNoteOK")
	}
	if Bound(intent.Stop, "x") != "" || Bound(intent.Steer, " \n ") != "" {
		t.Fatal("a textless act or a blank text bound something")
	}
}
