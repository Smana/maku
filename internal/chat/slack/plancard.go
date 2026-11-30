// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/webhook"
)

// The conversational loop's pauses and Confirms (chat v5 Phase 3, R2). A task that waits in plan
// review or on a proposed split arrives as room.waiting_for_human with that reason, and its thread
// gets one pause card. The card's buttons are adapter-local openers, never the grammar: a pause waits
// for hours and nobody has pressed yet, while a plan:* or split:* value names its requester and
// expires ten minutes after its card was posted. An opener posts, for its clicker, a fresh Confirm
// in the thread with the grammar id and the fixed line (intent.PauseLine) as its maku_text; that
// Confirm's click is the one write the broker verifies. Revise, steer and amend are replies: the
// reply flow posts their Confirm through loopConfirm, bound to the reply's text.

// The loop's acts, as a Confirm's metadata names them (ActPayload.Action) and actGrammar maps them.
const (
	actPlanApprove  = "plan_approve"
	actPlanRevise   = "plan_revise"
	actPlanSplit    = "plan_split"
	actSplitAccept  = "split_accept"
	actSplitDecline = "split_decline"
	actSteer        = "steer"
	actAmend        = "amend"
)

// The intentActions words that turn the pause openers on (R4).
const (
	gatePlan  = "plan"
	gateSplit = "split"
)

// The pause card's openers: adapter-local, verified through /api/chat/verify under the Events API,
// never forwarded.
const (
	actionPlanApprove  = "factory_plan_approve"
	actionPlanSplit    = "factory_plan_split"
	actionSplitAccept  = "factory_split_accept"
	actionSplitDecline = "factory_split_decline"
)

// pauseOpeners is each opener's act.
var pauseOpeners = map[string]string{
	actionPlanApprove:  actPlanApprove,
	actionPlanSplit:    actPlanSplit,
	actionSplitAccept:  actSplitAccept,
	actionSplitDecline: actSplitDecline,
}

// maxPauseSteps is how many of the proposed plan's steps the card lists; the room shows them all.
const maxPauseSteps = 5

const (
	pauseBlockID = "maku_pause"

	pausePlanHead       = "The plan for %s is ready for review."
	pausePlanTail       = "Approve it, split it as planned, or reply in this thread with what to change. Room: %s. %s"
	pauseSplitHead      = "The scoper proposes splitting %s into smaller tasks."
	pauseSplitTail      = "The proposed parts are on the issue and in the Room UI: %s. Accept the split, or keep it as one task. %s"
	pausePlanRestricted = "A plan waits for review in the Room UI: %s"
	pauseSplitRestrict  = "A proposed split waits for a decision in the Room UI: %s"

	pauseApproveLabel = "Approve plan"
	pauseSplitLabel   = "Split"
	pauseAcceptLabel  = "Accept split"
	pauseDeclineLabel = "Keep as one"

	actPlanDisabledLine  = "Deciding a plan from Slack is not turned on in this channel. Comment `/factory plan` on the issue."
	actSplitDisabledLine = "Deciding a split from Slack is not turned on in this channel. Comment `/factory split` or `/factory retry` on the issue."
	actSteerDisabledLine = "Queuing a note for the next run from Slack is not turned on in this channel. Use the room page."
	actAmendDisabledLine = "Amending a task from Slack is not turned on in this channel. Edit the issue on GitHub."
)

// loopConfirmText is one loop act's Confirm: its prompt (the requester, then the task), its Confirm
// label and style.
type loopConfirmText struct{ prompt, label, style string }

var loopConfirms = map[string]loopConfirmText{
	actPlanApprove:  {"<@%s>: approve the plan for %s? The task runs as planned.", "Approve plan", chat.StylePrimary},
	actPlanSplit:    {"<@%s>: split %s into the parts the plan proposes?", "Split as planned", chat.StylePrimary},
	actSplitAccept:  {"<@%s>: accept the proposed split of %s? Each part becomes its own task.", "Accept split", chat.StylePrimary},
	actSplitDecline: {"<@%s>: keep %s as one task? It runs whole, without the split.", "Keep as one", chat.StylePrimary},
	actPlanRevise:   {"<@%s>: send this revision of the plan for %s? The scoper plans again with it.", "Send revision", chat.StylePrimary},
	actSteer:        {"<@%s>: queue this note for the next run of %s? A running agent does not see it.", "Queue note", chat.StylePrimary},
	actAmend:        {"<@%s>: amend %s with this? It is added to the task and posted on the issue.", "Amend task", chat.StylePrimary},
}

// fixedLine reports whether act's Confirm binds the fixed pause line rather than a person's text: its
// value carries no th and its route no text (the broker compares the maku_text with the same line).
func fixedLine(act string) bool {
	switch act {
	case actPlanApprove, actPlanSplit, actSplitAccept, actSplitDecline:
		return true
	}
	return false
}

// textAct reports whether act's route carries the Confirm's bound text.
func textAct(act string) bool {
	switch act {
	case actAnswer, actPlanRevise, actSteer, actAmend:
		return true
	}
	return false
}

// confirmNonce is a Confirm card's own nonce (the value's "n").
func confirmNonce() string { return rand.Text() }

func pauseValue(act, room string) string { return pressVersion + "|pause|" + act + "|" + room }

func parsePauseValue(v string) (act, room string, ok bool) {
	parts := strings.Split(v, "|")
	if len(parts) != 4 || parts[0] != pressVersion || parts[1] != "pause" || !fixedLine(parts[2]) || !roomRE.MatchString(parts[3]) {
		return "", "", false
	}
	return parts[2], parts[3], true
}

// pauseKind is the intentActions word of the pause e announces, "" when it is no loop pause. The
// event's reason is read first, the task's own reason code when the event's says nothing.
func pauseKind(e webhook.Event, sum summary.Summary) string {
	reason := webhook.Clip("reason", e.Reason)
	if reason == "" || reason == "other" {
		reason = sum.Status.ReasonCode
	}
	switch reason {
	case "plan_review":
		return gatePlan
	case "split_proposed":
		return gateSplit
	}
	return ""
}

// taskTarget names the task in a sentence: "#42", or "this task" without an issue.
func taskTarget(issue int, prefix string) string {
	if issue > 0 {
		return fmt.Sprintf("%s#%d", prefix, issue)
	}
	return "this task"
}

func issueOf(sum summary.Summary) int {
	if sum.Status.Issue != nil {
		return sum.Status.Issue.Number
	}
	return 0
}

// pauseCard is the thread's pause card for kind: the fallback text and its blocks. A restricted room
// (Lock 3), or one whose task could not be read, is the Room UI link alone, with no block: no plan
// text, no split and no button. The proposed plan is agent text and is shown inert (answerText).
func pauseCard(e webhook.Event, kind string, th Thread, sum summary.Summary, restricted bool, roomsURL, stop string) (string, json.RawMessage) {
	url := strings.TrimSuffix(roomsURL, "/") + "/r/" + e.Room
	reason := "plan_review"
	if kind == gateSplit {
		reason = "split_proposed"
	}
	mention := mentionPrefix(th.actorFor(reason))
	if restricted {
		if kind == gateSplit {
			return mention + fmt.Sprintf(pauseSplitRestrict, url), nil
		}
		return mention + fmt.Sprintf(pausePlanRestricted, url), nil
	}
	target := taskTarget(issueOf(sum), "")
	var head, tail string
	var buttons []kitButton
	var plan string
	if kind == gateSplit {
		head, tail = fmt.Sprintf(pauseSplitHead, target), fmt.Sprintf(pauseSplitTail, url, stop)
		buttons = []kitButton{
			{Type: "button", Text: &kitText{Type: "plain_text", Text: pauseAcceptLabel}, ActionID: actionSplitAccept, Value: pauseValue(actSplitAccept, e.Room), Style: chat.StylePrimary},
			{Type: "button", Text: &kitText{Type: "plain_text", Text: pauseDeclineLabel}, ActionID: actionSplitDecline, Value: pauseValue(actSplitDecline, e.Room)},
		}
	} else {
		head, tail = fmt.Sprintf(pausePlanHead, target), fmt.Sprintf(pausePlanTail, url, stop)
		plan = planSummary(sum.Status.ProposedPlan)
		buttons = []kitButton{
			{Type: "button", Text: &kitText{Type: "plain_text", Text: pauseApproveLabel}, ActionID: actionPlanApprove, Value: pauseValue(actPlanApprove, e.Room), Style: chat.StylePrimary},
			{Type: "button", Text: &kitText{Type: "plain_text", Text: pauseSplitLabel}, ActionID: actionPlanSplit, Value: pauseValue(actPlanSplit, e.Room)},
		}
	}
	text := mention + head
	blocks := []kitBlock{{Type: "section", Text: &kitText{Type: "mrkdwn", Text: text}}}
	if plan != "" {
		blocks = append(blocks, kitBlock{Type: "section", Text: &kitText{Type: "mrkdwn", Text: plan}})
	}
	blocks = append(blocks,
		kitBlock{Type: "section", Text: &kitText{Type: "mrkdwn", Text: strings.TrimSpace(tail)}},
		kitBlock{Type: "actions", BlockID: pauseBlockID, Elements: buttons})
	raw, err := json.Marshal(blocks)
	if err != nil {
		return text + " " + strings.TrimSpace(tail), nil
	}
	return text, raw
}

// planSummary is the proposed plan as the card shows it: its task and its first steps, each one line
// and inert. "" when there is none.
func planSummary(p *summary.ProposedPlan) string {
	if p == nil || strings.TrimSpace(p.Task) == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("Plan: " + answerText(p.Task))
	for i, s := range p.Steps {
		if i == maxPauseSteps {
			fmt.Fprintf(&b, "\n…and %d more steps in the room.", len(p.Steps)-maxPauseSteps)
			break
		}
		b.WriteString("\n• " + answerText(s))
	}
	return b.String()
}

// postPauseCard posts the pause card for kind in th's thread.
func (a *App) postPauseCard(ctx context.Context, th Thread, e webhook.Event, kind string, sum summary.Summary, restricted bool) string {
	text, blocks := pauseCard(e, kind, th, sum, restricted, a.RoomsURL, needsYouDefault(e, sum, a.escalationStop()))
	var err error
	if len(blocks) > 0 {
		_, err = a.Slack.PostCard(ctx, th.Channel, th.TS, text, blocks, nil)
	} else {
		_, err = a.Slack.Post(ctx, th.Channel, th.TS, text, nil)
	}
	if err != nil {
		a.log().Warn("slack post pause card failed", "room", e.Room, "err", err)
		return "error"
	}
	return "posted"
}

// pauseOpen is an opener's press: the opener and its value must agree, then the Confirm is posted
// for the clicker, or the clicker alone is told where the decision lives when the act is off here.
func (a *App) pauseOpen(ctx context.Context, in interaction, thread string) string {
	act, room, ok := parsePauseValue(in.Value)
	if !ok || pauseOpeners[in.ActionID] != act {
		return a.pressAnswer(ctx, in, thread, actGoneLine, "refused")
	}
	out := a.loopConfirm(ctx, Thread{Channel: in.Channel, TS: thread}, act, room, in.User, "")
	if out == "not_enabled" {
		return a.pressAnswer(ctx, in, thread, actDisabledLine(act), out)
	}
	return out
}

// loopConfirm posts the ten-minute Confirm card of one loop act on room for user in th's thread, and
// is the one helper every loop Confirm is drawn by: the pause openers' (plan_approve, plan_split,
// split_accept, split_decline; text ""), and the reply flow's (plan_revise with the note, steer and
// amend with the text, each already in the form it is sent). A fixed act binds
// intent.PauseLine(its grammar id, the task's issue) as its maku_text with no th; a text act binds
// text as both th and maku_text. It answers "proposed" once the card is posted, "not_enabled" when
// the act is off where th is (no card, nothing said), "ignored" for a target or text out of bounds,
// and "error" when Slack refused the card. One task read supplies the issue.
func (a *App) loopConfirm(ctx context.Context, th Thread, act, room, user, text string) string {
	l, ok := loopConfirms[act]
	if !ok || !roomRE.MatchString(room) || !userRE.MatchString(user) {
		return "ignored"
	}
	if !a.channelActsOn(th.Channel, actGate(act)) {
		return "not_enabled"
	}
	switch act {
	case actPlanRevise:
		ok = intent.PlanNoteOK(text)
	case actSteer:
		ok = strings.TrimSpace(text) != "" && len(text) <= intent.MaxSteerText
	case actAmend:
		ok = strings.TrimSpace(text) != "" && len(text) <= envelope.MaxAmendText
	default:
		ok = text == ""
	}
	if !ok {
		return "ignored"
	}
	issue := issueOf(a.taskSummary(ctx, room))
	words := text
	if fixedLine(act) {
		words = intent.PauseLine(actGrammar[act], issue)
	}
	head := fmt.Sprintf(l.prompt, user, taskTarget(issue, "task "))
	return a.postActConfirm(ctx, th, act, room, user, head, words, l.label, l.style)
}
