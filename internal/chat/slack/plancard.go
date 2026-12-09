// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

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
	actPlanApprove   = "plan_approve"
	actPlanRevise    = "plan_revise"
	actPlanSplit     = "plan_split"
	actSplitAccept   = "split_accept"
	actSplitDecline  = "split_decline"
	actSteer         = "steer"
	actSteerEdit     = "steer_edit"
	actSteerWithdraw = "steer_withdraw"
	actAmend         = "amend"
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
	actOnlyRequesterLine = "Only %s can do this from Slack. Maintainers: %s."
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
	actSteerEdit:    {"<@%s>: replace queued note #%d on %s?\nWas: %s", "Replace note", chat.StylePrimary},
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
	case actAnswer, actPlanRevise, actSteer, actSteerEdit, actAmend:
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

// postPauseCard posts the pause card for kind in th's thread, once per room, kind and content: a
// pause announced again (a re-sent event, another webhook id) is not a second card, while a revised
// plan, whose text differs, is.
func (a *App) postPauseCard(ctx context.Context, th Thread, e webhook.Event, kind string, sum summary.Summary, restricted bool) string {
	text, blocks := pauseCard(e, kind, th, sum, restricted, a.RoomsURL, needsYouDefault(e, sum, a.escalationStop()))
	digest := sha256.Sum256(append([]byte(text), blocks...))
	key := "pause|" + e.Room + "|" + kind + "|" + hex.EncodeToString(digest[:8])
	if !a.pauses.claim(e.Room, key) {
		return "duplicate"
	}
	var (
		ts  string
		err error
	)
	if len(blocks) > 0 {
		ts, err = a.Slack.PostCard(ctx, th.Channel, th.TS, text, blocks, nil)
	} else {
		ts, err = a.Slack.Post(ctx, th.Channel, th.TS, text, nil)
	}
	if err != nil {
		a.pauses.release(e.Room, key)
		a.log().Warn("slack post pause card failed", "room", e.Room, "err", err)
		return "error"
	}
	if len(blocks) > 0 {
		a.pauses.posted(e.Room, key, th.Channel, ts)
	}
	return "posted"
}

// pauseMemo is the key of the pause card each room shows now: a pause announced again with the same
// key is not a second card. A room's key is replaced by its next round's card, and dropped once its
// pause settles (a decision from Slack, or any later room event), so an identical pause in a later
// round (a split declined then proposed again) is a new card. Bounded by seenCap rooms.
type pauseMemo struct {
	mu     sync.Mutex
	byRoom map[string]pauseCardRef
}

// pauseCardRef is a room's current pause card: its key, and where it was posted once it was (a
// card with buttons), so a decision made elsewhere in the thread can close it.
type pauseCardRef struct{ key, channel, ts string }

// claim reports whether key is not room's current card, and makes it so.
func (m *pauseMemo) claim(room, key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.byRoom[room].key == key {
		return false
	}
	if m.byRoom == nil {
		m.byRoom = map[string]pauseCardRef{}
	}
	if _, ok := m.byRoom[room]; !ok && len(m.byRoom) >= seenCap {
		for r := range m.byRoom { // drop one: at worst its pause is posted once more
			delete(m.byRoom, r)
			break
		}
	}
	m.byRoom[room] = pauseCardRef{key: key}
	return true
}

// posted records where room's card key was posted, while it is still room's card.
func (m *pauseMemo) posted(room, key, channel, ts string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.byRoom[room].key == key {
		m.byRoom[room] = pauseCardRef{key: key, channel: channel, ts: ts}
	}
}

// release drops key when it is still room's card: its post failed, so a retry posts it.
func (m *pauseMemo) release(room, key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.byRoom[room].key == key {
		delete(m.byRoom, room)
	}
}

// settle drops room's card, its pause being over, and answers where it was posted ("" when not).
func (m *pauseMemo) settle(room string) (channel, ts string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.byRoom[room]
	delete(m.byRoom, room)
	return c.channel, c.ts
}

// pauseOpen is an opener's press on the pause card msg: the card must still be open and the opener
// and its value must agree; the act must be on here; and, except for split decisions (which anyone
// in the thread may open under spec §4.5), the clicker must be the thread's requester or filer
// (R13). Only then is the Confirm posted for the clicker. Every refusal is told to the clicker
// alone, and posts nothing in the thread.
func (a *App) pauseOpen(ctx context.Context, in interaction, msg Message, thread string) string {
	act, room, ok := parsePauseValue(in.Value)
	if !ok || pauseOpeners[in.ActionID] != act || (msg.Metadata != nil && msg.Metadata.EventType == actClosedEventType) {
		return a.pressAnswer(ctx, in, thread, actGoneLine, "refused")
	}
	if !a.channelActsOn(in.Channel, actGate(act)) {
		return a.pressAnswer(ctx, in, thread, actDisabledLine(act), "not_enabled")
	}
	if !chat.OpenToThread(intent.Intent(act)) { // a split is a maintainer's card: anyone may open it (spec §4.5)
		if line, ok := a.requesterOnly(ctx, room, act, in.User); !ok {
			return a.pressAnswer(ctx, in, thread, line, "refused")
		}
	}
	out := a.loopConfirmFrom(ctx, Thread{Channel: in.Channel, TS: thread}, act, room, in.User, "", in.MessageTS)
	switch out {
	case "not_enabled":
		return a.pressAnswer(ctx, in, thread, actDisabledLine(act), out)
	case "unavailable":
		return a.pressAnswer(ctx, in, thread, actUnavailableLine, "error")
	case "restricted":
		return a.pressAnswer(ctx, in, thread, actPrivateLine, "refused")
	}
	return out
}

// upkeepOpenThread reports whether th is an upkeep room's thread, which has no Slack author or filer:
// channel members may open its Confirm card (which still binds by: user, and the broker and factory
// enforce GitHub maintainer+write standing). Non-upkeep channels keep R13's fail-closed rule.
func (a *App) upkeepOpenThread(th Thread) bool {
	if th.Author != "" || th.Filer != "" {
		return false
	}
	ch, ok := a.Channels[th.Channel]
	return ok && ch.Upkeep != nil
}

// requesterOnly is R13's check on an opener: user must be the requester (Author) or the filer
// (Filer) of room's thread, or any channel member in an upkeep room's thread. Otherwise it answers
// the line the clicker alone is told, naming who may and where a maintainer decides instead. A
// thread that cannot be read refuses (fail closed).
func (a *App) requesterOnly(ctx context.Context, room, act, user string) (string, bool) {
	th, found, err := a.Threads.Get(ctx, room)
	if err != nil {
		a.log().Warn("thread map get failed", "room", room, "err", err)
		return actUnavailableLine, false
	}
	if found && userRE.MatchString(user) && (user == th.Author || user == th.Filer || a.upkeepOpenThread(th)) {
		return "", true
	}
	var who []string
	for _, u := range []string{th.Author, th.Filer} {
		if found && userRE.MatchString(u) && !slices.Contains(who, "<@"+u+">") {
			who = append(who, "<@"+u+">")
		}
	}
	name := "the task's requester"
	if len(who) > 0 {
		name = strings.Join(who, " or ")
	}
	return fmt.Sprintf(actOnlyRequesterLine, name, maintainerHint(act)), false
}

// maintainerHint is where a maintainer takes act on GitHub instead.
func maintainerHint(act string) string {
	switch actGate(act) {
	case gatePlan:
		return "comment `/factory plan` on the issue"
	case gateSplit:
		return "comment `/factory split` or `/factory retry` on the issue"
	case actRetry:
		return "comment `/factory retry` on the issue"
	default:
		return "apply the `factory/stop` label on the issue"
	}
}

// pauseSettled reports whether code leaves no decision for the pause card's openers to open: a
// decision recorded, one recorded before, no pause any more, or a task that ended.
func pauseSettled(code string) bool {
	switch code {
	case "plan_approved", "plan_split", "split_accepted", "split_declined",
		"already_decided", "no_plan", "no_split", "task_ended", "sealed":
		return true
	}
	return false
}

// closePause settles the room's pause round and rewrites its pause card to the one outcome line,
// its openers removed and its metadata closed. A Confirm opened from a card names it in p.Card; a
// phrase-opened Confirm or a revise names none, so the room's pause memo names it. A card the App
// cannot rewrite is logged: its openers then answer the same settled code.
func (a *App) closePause(ctx context.Context, channel string, p ActPayload, code, line string) {
	settled := (p.Action == actPlanRevise && code == "plan_revised") || (fixedLine(p.Action) && pauseSettled(code))
	if !settled {
		return
	}
	// The round is over: the room's next pause, identical or not, is a new card.
	memoCh, memoTS := a.pauses.settle(p.Room)
	ch, ts := channel, p.Card
	if !tsRE.MatchString(ts) {
		ch, ts = memoCh, memoTS
	}
	if ch == "" || !tsRE.MatchString(ts) {
		return
	}
	unlock := a.edits.lock(ch, ts)
	defer unlock()
	if err := a.closeActMessage(ctx, ch, ts, line); err != nil {
		a.log().Warn("pause card close failed", "channel", ch, "ts", ts, "err", err)
	}
}

// loopConfirm posts the ten-minute Confirm card of one loop act on room for user in th's thread, and
// is the one helper every loop Confirm is drawn by: the pause openers' (plan_approve, plan_split,
// split_accept, split_decline; text ""), and the reply flow's (plan_revise with the note, steer and
// amend with the text, each already in the form it is sent). A fixed act binds
// intent.PauseLine(its grammar id, the task's issue) as its maku_text with no th; a text act binds
// text as both th and maku_text. It answers "proposed" once the card is posted, "not_enabled" when
// the act is off where th is (no card, nothing said), "ignored" for a target or text out of bounds,
// "unavailable" when the task could not be read and "restricted" when it is a restricted room (fixed
// acts only: their line needs the task's issue, which a restricted read does not give), "error" when
// Slack refused the card. One task read supplies the issue.
func (a *App) loopConfirm(ctx context.Context, th Thread, act, room, user, text string) string {
	return a.loopConfirmFrom(ctx, th, act, room, user, text, "")
}

// loopConfirmFrom is loopConfirm for a Confirm opened from the pause card at card (its ts).
func (a *App) loopConfirmFrom(ctx context.Context, th Thread, act, room, user, text, card string) string {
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
	tv, read := a.taskView(ctx, room)
	switch {
	case !read:
		return "unavailable"
	case tv.Restricted && fixedLine(act):
		return "restricted"
	}
	issue := issueOf(tv.Summary())
	words := text
	if fixedLine(act) {
		words = intent.PauseLine(actGrammar[act], issue)
	}
	head := fmt.Sprintf(l.prompt, user, taskTarget(issue, "task "))
	return a.postActConfirmFrom(ctx, th, act, room, user, head, words, l.label, l.style, card)
}

// steerEditConfirm posts the Confirm card to replace user's newest queued note in room with text,
// showing both the previous and new text (D8).
func (a *App) steerEditConfirm(ctx context.Context, th Thread, room, user, text string, msgs []Message) string {
	if !roomRE.MatchString(room) || !userRE.MatchString(user) ||
		strings.TrimSpace(text) == "" || len(text) > intent.MaxSteerText {
		return "ignored"
	}
	if !a.channelActsOn(th.Channel, actSteer) {
		return "not_enabled"
	}
	tv, read := a.taskView(ctx, room)
	if !read {
		return "unavailable"
	}
	sum := tv.Summary()
	items := sum.Queued.Items
	if len(items) == 0 {
		return a.threadLine(ctx, th, actNoQueuedNoteLine)
	}
	target := latestQueuedFor(items, msgs, room, user)
	issue := issueOf(sum)
	l := loopConfirms[actSteerEdit]
	head := fmt.Sprintf(l.prompt, user, target.Ref, taskTarget(issue, "task "), answerText(target.Text))
	return a.postActConfirmRef(ctx, th, actSteerEdit, room, user, head, text, l.label, l.style, "", target.Ref)
}

// latestQueuedFor picks the newest queued note in items that user queued in this thread (from its
// ack metadata), falling back to the newest queued note overall when none came from Slack.
func latestQueuedFor(items []summary.QueuedNote, msgs []Message, room, user string) summary.QueuedNote {
	byRef := make(map[int64]summary.QueuedNote, len(items))
	for _, it := range items {
		byRef[it.Ref] = it
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		p, ok := msgs[i].Metadata.actPayload()
		if ok && p.Action == actSteerWithdraw && p.Room == room && p.Presser == user && p.Ref > 0 {
			if it, live := byRef[p.Ref]; live {
				return it
			}
		}
	}
	return items[len(items)-1]
}
