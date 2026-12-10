// SPDX-License-Identifier: Apache-2.0

// Package intent is the vocabulary of a Slack reply's second reading (spec SI3, SI4): the closed
// intents (All), the schema check that turns a model's answer into one of them or into unknown, the
// span rule that lets the model choose what to quote but never write it, and the pause each
// phase-bound label needs. It does no I/O: the one model call is model.go's, and who may be
// classified, and which room's facts the pause is read from, is the broker's.
package intent

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// Intent is one of the labels in All a reply can carry.
type Intent string

// The closed vocabulary. A model answer outside it is Unknown with OutcomeInvalidOutput.
const (
	Status       Intent = "status"
	Needs        Intent = "needs"
	Changes      Intent = "changes"
	PR           Intent = "pr"
	Steer        Intent = "steer"
	SteerEdit    Intent = "steer_edit"
	Amend        Intent = "amend"
	Stop         Intent = "stop"
	Retry        Intent = "retry"
	RetryDeeper  Intent = "retry_deeper"
	Answer       Intent = "answer"
	PlanApprove  Intent = "plan_approve"
	PlanRevise   Intent = "plan_revise"
	PlanSplit    Intent = "plan_split"
	SplitAccept  Intent = "split_accept"
	SplitDecline Intent = "split_decline"
	Unknown      Intent = "unknown"
)

// All is every intent, in the order the schemas list them: the model's response format, the broker's
// output schema and Parse all read this one list, so none of them can drift from the others.
var All = []Intent{Status, Needs, Changes, PR, Stop, Retry, RetryDeeper, Answer, PlanApprove, PlanRevise, PlanSplit,
	SplitAccept, SplitDecline, Steer, Amend, Unknown}

// Valid reports whether i is one of All.
func (i Intent) Valid() bool {
	for _, k := range All {
		if i == k {
			return true
		}
	}
	return false
}

// Write reports whether the intent acts on a task once confirmed: stop, retry, steer, amend, an
// answer and the plan and split decisions. The rest are reads or nothing.
func (i Intent) Write() bool {
	switch i {
	case Steer, SteerEdit, Amend, Stop, Retry, RetryDeeper, Answer, PlanApprove, PlanRevise, PlanSplit, SplitAccept, SplitDecline:
		return true
	}
	return false
}

// carriesText is the four intents whose extracted text survives parsing: it is what the human is
// asked to confirm. Every other intent drops any text the model returned.
func (i Intent) carriesText() bool { return i == Steer || i == Amend || i == Answer || i == PlanRevise }

// The task pauses a phase-bound label needs: the factory's phase and reason while it waits.
const (
	pausePlanReview    = "plan_review"
	pauseSplitProposed = "split_proposed"
	pauseNeedsAuthor   = "needs_author"
)

// PhaseBound reports whether i is read only in a pause (InPause): the plan and split decisions and
// an answer.
func (i Intent) PhaseBound() bool {
	switch i {
	case PlanApprove, PlanRevise, PlanSplit, SplitAccept, SplitDecline, Answer:
		return true
	}
	return false
}

// InPause reports whether i may be read in a task at taskPhase with reason, the room's own task facts
// (never a word the caller sent): a plan decision only while the plan waits for review
// (AwaitingHuman, plan_review), a split decision only while a split is proposed (Escalated,
// split_proposed), an answer only while the scoper's question waits on the author (Escalated,
// needs_author). Every other intent has no pause and is always in one.
func (i Intent) InPause(taskPhase, reason string) bool {
	switch i {
	case PlanApprove, PlanRevise, PlanSplit:
		return taskPhase == "AwaitingHuman" && reason == pausePlanReview
	case SplitAccept, SplitDecline:
		return taskPhase == "Escalated" && reason == pauseSplitProposed
	case Answer:
		return taskPhase == "Escalated" && reason == pauseNeedsAuthor
	}
	return true
}

// Outcome is how a classification ended, as maku_intent_classify_total{outcome} counts it.
type Outcome string

// The outcomes Parse decides; the caller adds timeout, capped, error, private_unavailable and
// phase_gated.
const (
	OutcomeOK            Outcome = "ok"
	OutcomeLowConfidence Outcome = "low_confidence"
	OutcomeInvalidOutput Outcome = "invalid_output"
	OutcomeTimeout       Outcome = "timeout"
	OutcomeCapped        Outcome = "capped"
	OutcomeError         Outcome = "error"
	// OutcomePrivateUnavailable is a private repository's reply with no internal route: no call made.
	OutcomePrivateUnavailable Outcome = "private_unavailable"
	// OutcomePhaseGated is a phase-bound label the model gave outside its pause, answered unknown.
	OutcomePhaseGated Outcome = "phase_gated"
)

// Result is a classification: the label, the span of the reply it acts on (steer, amend, answer and
// plan_revise only) and the model's confidence.
type Result struct {
	Intent     Intent
	Text       string
	Confidence float64
}

// wire is the model's answer: exactly these three fields, none missing.
type wire struct {
	Intent     *string  `json:"intent"`
	Text       *string  `json:"text"`
	Confidence *float64 `json:"confidence"`
}

// Parse reads the model's raw answer against reply. Anything that is not the closed shape, names an
// intent outside All or carries a confidence outside 0 to 1 is Unknown with OutcomeInvalidOutput;
// a confidence under minConfidence is Unknown with OutcomeLowConfidence. Steer, amend, answer and
// plan_revise keep the span of reply the model quoted (Span), every other intent drops its text.
func Parse(raw []byte, reply string, minConfidence float64) (Result, Outcome) {
	invalid := Result{Intent: Unknown}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var w wire
	if err := dec.Decode(&w); err != nil {
		return invalid, OutcomeInvalidOutput
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return invalid, OutcomeInvalidOutput
	}
	if w.Intent == nil || w.Text == nil || w.Confidence == nil {
		return invalid, OutcomeInvalidOutput
	}
	c := *w.Confidence
	if math.IsNaN(c) || c < 0 || c > 1 {
		return invalid, OutcomeInvalidOutput
	}
	i := Intent(*w.Intent)
	if !i.Valid() {
		return invalid, OutcomeInvalidOutput
	}
	if c < minConfidence {
		return Result{Intent: Unknown, Confidence: c}, OutcomeLowConfidence
	}
	res := Result{Intent: i, Confidence: c}
	if i.carriesText() {
		res.Text = Span(reply, *w.Text)
	}
	return res, OutcomeOK
}

// fold lowercases s and collapses every run of whitespace to one space, remembering for each byte of
// the folded string where its rune starts in s, so a folded match maps back to the reply's spelling.
func fold(s string) (string, []int) {
	var b strings.Builder
	var at []int
	space := true // leading whitespace is dropped
	for i, r := range s {
		if unicode.IsSpace(r) {
			if !space {
				b.WriteByte(' ')
				at = append(at, i)
			}
			space = true
			continue
		}
		space = false
		for _, lr := range strings.ToLower(string(r)) {
			n := len(string(lr))
			b.WriteRune(lr)
			for range n {
				at = append(at, i)
			}
		}
	}
	return strings.TrimRight(b.String(), " "), at
}

// Span is what a text-bearing intent (steer, amend, answer, plan_revise) acts on: text if it is a contiguous span of reply once case and
// whitespace are folded, returned as the reply spelled it; otherwise, an empty text included, the
// whole reply. The model chooses what to quote and never writes it (SI4).
func Span(reply, text string) string {
	ft, _ := fold(text)
	if ft == "" {
		return reply
	}
	fr, at := fold(reply)
	i := strings.Index(fr, ft)
	if i < 0 {
		return reply
	}
	start := at[i]
	end := len(reply)
	if j := i + len(ft); j < len(at) {
		end = at[j]
	}
	return reply[start:end]
}

// TextHash is the value the confirm binds to: "sha256:" and the hex of the span's SHA-256.
func TextHash(text string) string {
	return "sha256:" + textDigest(text)
}

// ConfirmHash is th, the free-text binding a chat Confirm button's signed value carries (v5 §3.3):
// the first 32 hex characters of the digest TextHash names, over the exact UTF-8 bytes sent as
// text, with no trimming, folding or unescaping. The broker and the chat adapter both call it, so
// neither carries its own copy.
func ConfirmHash(text string) string {
	return textDigest(text)[:32]
}

// DecideLine is the text a signed decide card shows in its maku_text block, which the broker derives
// from the approval itself (v5 §3.3 step 5): "Push to <repository> <branch>, bundle <first 12 of
// digest>", the bundle left out for an approval that binds no digest.
func DecideLine(repository, branch, digest string) string {
	line := "Push to " + repository + " " + branch
	if digest != "" {
		line += ", bundle " + digest[:min(12, len(digest))]
	}
	return line
}

// TaskLine is the text a signed confirm:task card shows in its maku_text block: "<repository>:
// <title>", the stored plan's repository and its (first) issue's title (v5 §3.3 step 5).
func TaskLine(repository, title string) string {
	return repository + ": " + title
}

// PauseLine is the fixed text a signed plan or split Confirm shows in its maku_text block (R2):
// "Approve plan for #<issue>", "Split task #<issue> as planned", "Accept split for #<issue>" or
// "Decline split for #<issue>", "this task" in place of "#<issue>" when the task has no issue. The
// broker derives it from the room's own task facts and refuses a signed click on a card that showed
// anything else. "" for every other action: a plan revise binds its note, not a fixed line.
func PauseLine(action string, issue int) string {
	target := "this task"
	if issue > 0 {
		target = "#" + strconv.Itoa(issue)
	}
	switch action {
	case "plan:approve":
		return "Approve plan for " + target
	case "plan:split":
		if issue > 0 {
			return "Split task " + target + " as planned"
		}
		return "Split this task as planned"
	case "split:accept":
		return "Accept split for " + target
	case "split:decline":
		return "Decline split for " + target
	}
	return ""
}

// The bounds a chat loop text is confirmed and sent within (R15): the adapter caps before it draws
// the Confirm, so the bound text is what is sent, and the broker re-checks. An amendment's is
// envelope.MaxAmendText.
const (
	// MaxPlanNote is a plan revise's note, as the factory caps it.
	MaxPlanNote = 1 << 10
	// MaxSteerText is a steer, as the next run's brief quotes a queued message.
	MaxSteerText = 1 << 10
)

// OneLine is s with every run of whitespace collapsed to one space and the ends trimmed: a plan
// revise's note as the factory records it.
func OneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// PlanNoteOK reports whether note is a plan revise's note as it must be bound: non-empty, at most
// MaxPlanNote bytes, and already its own OneLine form, so the factory records the text confirmed.
func PlanNoteOK(note string) bool {
	return note != "" && len(note) <= MaxPlanNote && note == OneLine(note)
}

// textDigest is the hex of text's SHA-256.
func textDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// Phases is the closed list of words a thread's phase may be sent as (SI3): the kinds of
// summary.StatusLine, which the App reads from the one room_summary it makes, and "unknown" for a
// room whose status that summary cannot name. The classifier reads no room; the broker refuses any
// other word, so a caller cannot smuggle text in through the phase.
var Phases = []string{"queued", "running", "waiting-you", "waiting-other", "waiting-pr", "waiting", "done", "failed", "stopped", "unknown"}

// ValidPhase reports whether p is one of Phases.
func ValidPhase(p string) bool {
	for _, k := range Phases {
		if p == k {
			return true
		}
	}
	return false
}
