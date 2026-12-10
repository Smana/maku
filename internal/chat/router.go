// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"slices"
	"strings"
	"unicode"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/intent"
)

// The router reads one reply in a filed thread (R1): the reply and the thread's facts in, a route,
// an intent and a text out. It reads nothing, posts nothing and acts on nothing; the adapter does
// what the decision names. Tier 0 is the closed phrase table below, tier 1 the broker's
// intent_classify, which the router only graduates (Graduate). No decision ever executes a write:
// the most a reply earns is RouteConfirm, a Confirm card only the requester can press.

// The pauses a filed task can wait in, as the factory's reason codes name them.
const (
	PausePlanReview    = "plan_review"
	PauseSplitProposed = "split_proposed"
	PauseNeedsAuthor   = "needs_author"
)

// MaxAnswerText is an answer's bound in bytes, as the factory caps the answer it records.
const MaxAnswerText = 2 << 10

// Route is what the adapter does with a reply.
type Route string

// The routes.
const (
	// RouteAnswer answers a read (status, needs, changes, pr) from the room, or a stop or retry whose
	// act is off with the line that says where it is done.
	RouteAnswer Route = "answer"
	// RouteConfirm draws Intent's author-only Confirm card, bound to Text for a text act.
	RouteConfirm Route = "confirm"
	// RouteRequesterOnly tells the speaker alone that only the requester acts here (R13).
	RouteRequesterOnly Route = "requester_only"
	// RouteManyRooms refuses a write or a capture in a thread hosting more than one room, with the
	// room page instead (R14).
	RouteManyRooms Route = "many_rooms"
	// RouteNotEnabled says Intent's act is off here.
	RouteNotEnabled Route = "not_enabled"
	// RouteNotPaused says the task is not waiting on Intent's decision.
	RouteNotPaused Route = "not_paused"
	// RouteClassify asks tier 1; its answer goes through Graduate.
	RouteClassify Route = "classify"
	// RouteShadow is a tier 1 label recorded and never acted on: the thread gets the unknown line.
	RouteShadow Route = "shadow"
	// RouteUnknown is the unknown line: the phrases the thread understands and the room page.
	RouteUnknown Route = "unknown"
)

// Decision is the router's answer.
type Decision struct {
	Route  Route
	Intent intent.Intent
	// Text is a text act's bound text (R15), exactly what its Confirm shows and its route is sent.
	Text string
}

// ThreadFacts is what the adapter knows of the reply's thread.
type ThreadFacts struct {
	// Requester is whether the speaker is the thread's requester or filer (R13).
	Requester bool
	// Rooms is how many rooms the thread hosts (R14).
	Rooms int
	// Pause is the latest room's pause (PausePlanReview and the others), "" when it waits on none.
	// The adapter reads it only when NeedsPause says the decision depends on it.
	Pause string
	// Acts is whether a write intent's act is on where the reply was made; nil is every act off.
	Acts func(intent.Intent) bool
	// Classify is whether tier 1 reads an unknown reply here; Live whether its label may act. A
	// channel narrows the broker (off: neither; shadow: Classify; on: both), and a DM follows the
	// broker's mode (both, with the broker's shadow flag the authority).
	Classify, Live bool
}

func (f ThreadFacts) on(i intent.Intent) bool { return f.Acts != nil && f.Acts(i) }

// Phrase is a reply as tier 0 reads it: an intent from the closed table, the text after one of the
// text prefixes, or intent.Unknown with the whole reply.
type Phrase struct {
	Intent intent.Intent
	Text   string
}

// tier0 is the closed phrase table. A phrase is matched whole, after lowercasing, collapsing the
// whitespace and dropping the punctuation a question ends with; a sentence that holds one is not it.
var tier0 = map[string]intent.Intent{
	"status": intent.Status, "how is it going": intent.Status, "how's it going": intent.Status,
	"where is it": intent.Status, "what's the status": intent.Status,
	"needs": intent.Needs, "needs me": intent.Needs, "what needs me": intent.Needs,
	"changes": intent.Changes, "what changed": intent.Changes, "what has changed": intent.Changes,
	"pr": intent.PR, "the pr": intent.PR, "the pull request": intent.PR,
	"stop": intent.Stop, "stop it": intent.Stop, "how do i stop it": intent.Stop, "cancel": intent.Stop,
	"retry": intent.Retry, "try again": intent.Retry,
	"retry deeper": intent.RetryDeeper, "run it again deeper": intent.RetryDeeper, "retry with careful": intent.RetryDeeper,
	"approve plan": intent.PlanApprove, "approve the plan": intent.PlanApprove,
	"split": intent.PlanSplit, "split as planned": intent.PlanSplit,
	"accept split": intent.SplitAccept, "accept the split": intent.SplitAccept,
	"decline split": intent.SplitDecline, "decline the split": intent.SplitDecline,
}

// The prefixes whose text is the act's (spec §4.3): `steer: …` and `next run: …` (a note queued for
// the next run), `amend: …`, and `answer: …` (read only while the task waits on its author).
var textPrefixes = []struct {
	prefix string
	intent intent.Intent
}{{"steer:", intent.Steer}, {"next run:", intent.Steer}, {"edit:", intent.SteerEdit}, {"amend:", intent.Amend}, {"answer:", intent.Answer}}

// ReadPhrase reads text, already decoded from its transport, against tier 0.
func ReadPhrase(text string) Phrase {
	trimmed := strings.TrimSpace(text)
	for _, tp := range textPrefixes {
		if len(trimmed) > len(tp.prefix) && strings.EqualFold(trimmed[:len(tp.prefix)], tp.prefix) {
			if rest := strings.TrimSpace(trimmed[len(tp.prefix):]); rest != "" {
				return Phrase{Intent: tp.intent, Text: rest}
			}
		}
	}
	s := strings.TrimRight(strings.Join(strings.Fields(strings.ToLower(trimmed)), " "), "?.!")
	if i, ok := tier0[s]; ok {
		return Phrase{Intent: i}
	}
	return Phrase{Intent: intent.Unknown, Text: text}
}

// Phrases is tier 0's table, sorted: every phrase a thread understands without a model.
func Phrases() []string {
	out := make([]string, 0, len(tier0))
	for p := range tier0 {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// pauseOf is the pause a phase-bound intent is read in.
func pauseOf(i intent.Intent) string {
	switch i {
	case intent.PlanApprove, intent.PlanRevise, intent.PlanSplit:
		return PausePlanReview
	case intent.SplitAccept, intent.SplitDecline:
		return PauseSplitProposed
	case intent.Answer:
		return PauseNeedsAuthor
	}
	return ""
}

// NeedsPause reports whether RouteReply reads f.Pause for p, so the adapter reads the room's task
// only then: a requester's phase-bound write whose act is on, or a requester's free text where a
// capture (answer, plan revise) is on.
func NeedsPause(p Phrase, f ThreadFacts) bool {
	if !f.Requester && !OpenToThread(p.Intent) {
		return false
	}
	if p.Intent == intent.Unknown {
		return f.on(intent.Answer) || f.on(intent.PlanRevise)
	}
	return p.Intent.PhaseBound() && f.on(p.Intent) && f.Rooms <= 1
}

// OpenToThread reports whether anyone in the thread may draw i's Confirm, not only its requester:
// the split decisions, a maintainer's card (spec §4.5's exemption from author isolation). The
// Confirm stays bound to whoever drew it, and the factory decides their standing (a maintainer with
// write). Every other write is the requester's or the filer's (R13).
func OpenToThread(i intent.Intent) bool { return i == intent.SplitAccept || i == intent.SplitDecline }

// RouteReply routes a tier 0 reading. A read answers anyone. A write is the requester's (a split
// decision anyone's, OpenToThread), in a
// single-room thread, in its pause, behind its Confirm. Free text from the requester is captured
// while the task waits on it (needs_author: an answer; plan_review: a revise note), else goes to
// tier 1 where it is served; anything else is the unknown line.
func RouteReply(p Phrase, f ThreadFacts) Decision {
	switch {
	case p.Intent == intent.Unknown:
		return freeText(p.Text, f)
	case !p.Intent.Write():
		return Decision{Route: RouteAnswer, Intent: p.Intent}
	}
	return write(p.Intent, p.Text, f, false)
}

// Graduate routes tier 1's answer to reply (Bug #3a). A label the broker marks shadow, or one read
// where the place is not live, is recorded only. A read label answers; a write label earns its
// Confirm under the same rules as tier 0's, never an action. The broker gated a phase-bound label
// against the room's own pause already, so it is not checked again here.
func Graduate(res IntentResult, reply string, f ThreadFacts) Decision {
	i := intent.Intent(res.Intent)
	if !i.Valid() {
		i = intent.Unknown
	}
	switch {
	case res.Shadow || !f.Live:
		return Decision{Route: RouteShadow, Intent: i}
	case i == intent.Unknown:
		return Decision{Route: RouteUnknown, Intent: i}
	case !i.Write():
		return Decision{Route: RouteAnswer, Intent: i}
	}
	text := res.Text
	if Bound(i, text) == "" { // no span, or one that bounds to nothing: the whole reply (SI4)
		text = reply
	}
	return write(i, text, f, true)
}

func freeText(text string, f ThreadFacts) Decision {
	unknown := Decision{Route: RouteUnknown, Intent: intent.Unknown}
	if !f.Requester {
		return unknown
	}
	var capture intent.Intent
	switch {
	case f.Pause == PauseNeedsAuthor && f.on(intent.Answer):
		capture = intent.Answer
	case f.Pause == PausePlanReview && f.on(intent.PlanRevise):
		capture = intent.PlanRevise
	}
	if capture != "" {
		if f.Rooms > 1 {
			return Decision{Route: RouteManyRooms, Intent: capture}
		}
		if b := Bound(capture, text); b != "" {
			return Decision{Route: RouteConfirm, Intent: capture, Text: b}
		}
		return unknown
	}
	if f.Rooms > 1 || !f.Classify {
		return unknown
	}
	return Decision{Route: RouteClassify, Intent: intent.Unknown}
}

// write routes a write intent. tier1 is a label the broker read: its phase gate was the broker's,
// and a stop or retry whose act is off says so as the loop acts do, where tier 0's phrase keeps the
// line that says where it is done.
func write(i intent.Intent, text string, f ThreadFacts, tier1 bool) Decision {
	switch {
	case !f.on(i) && !tier1 && (i == intent.Stop || i == intent.Retry || i == intent.RetryDeeper):
		return Decision{Route: RouteAnswer, Intent: i}
	case !f.on(i):
		return Decision{Route: RouteNotEnabled, Intent: i}
	case !f.Requester && !OpenToThread(i):
		return Decision{Route: RouteRequesterOnly, Intent: i}
	case f.Rooms > 1:
		return Decision{Route: RouteManyRooms, Intent: i}
	case !tier1 && i.PhaseBound() && f.Pause != pauseOf(i):
		return Decision{Route: RouteNotPaused, Intent: i}
	}
	if !textIntent(i) {
		return Decision{Route: RouteConfirm, Intent: i}
	}
	if b := Bound(i, text); b != "" {
		return Decision{Route: RouteConfirm, Intent: i, Text: b}
	}
	return Decision{Route: RouteUnknown, Intent: intent.Unknown}
}

func textIntent(i intent.Intent) bool {
	return i == intent.Steer || i == intent.SteerEdit || i == intent.Amend || i == intent.Answer || i == intent.PlanRevise
}

// Bound is text as i's Confirm binds it and its route is sent it (R15): no control or format
// character, and within i's bound in bytes, cut on a rune. A revise note and an answer are one line,
// as the factory records them; a steer and an amendment keep their lines. "" for an intent that
// carries no text, or a text that is blank.
func Bound(i intent.Intent, text string) string {
	var limit int
	oneLine := false
	switch i {
	case intent.PlanRevise:
		limit, oneLine = intent.MaxPlanNote, true
	case intent.Answer:
		limit, oneLine = MaxAnswerText, true
	case intent.Steer, intent.SteerEdit:
		limit = intent.MaxSteerText
	case intent.Amend:
		limit = envelope.MaxAmendText
	default:
		return ""
	}
	s := strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, text)
	fit := func(s string) string {
		if oneLine {
			return intent.OneLine(s)
		}
		return strings.TrimSpace(s)
	}
	s = fit(s)
	if len(s) > limit {
		s = fit(strings.ToValidUTF8(s[:limit], ""))
	}
	return s
}
