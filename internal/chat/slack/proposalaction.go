// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/intent"
)

// Confirm and Cancel (CD7's two controls), riding the approval design's one interactivity branch: the
// same signed body, the same door, the same dedup discipline (§6, CD29). What is this file's is the
// family's own decode: a card's value names an approval, a proposal's names the hash and the revision
// it was drawn for, and the dispatcher stops at the value's version prefix (the design's §6 step 3,
// the conversational design's interactivity row). A value this family cannot read is this family's
// refusal, said to the person who pressed — never the dispatcher's silence, and never a filing.
//
// Nothing a Confirm or a Cancel does is written into the thread: the proposal message is the thread's
// one conversation, and a press is one person's act on it. Every verdict is one chat.postEphemeral to
// the id Slack signed the click with, in the proposal's thread, as the card path's answers are.

// The lines one press is answered with. They are a closed vocabulary on the same rule as the card's
// (§6's refusal table): one fixed sentence per reason, naming no repository, branch, GitHub login or
// other person beyond the ids Slack signed and the message's own metadata.
const (
	// planChangedLine is the one sentence for a plan that moved after it was drawn: the button's hash
	// is no longer the metadata's, or run_create recomposed a different plan. Two reaches — this
	// family's own check before the broker and its refusal after — and one spelling.
	planChangedLine = "Not filed: the plan changed after this was drawn; mention me again to re-plan it."
	// proposalGoneLine is a press on a message whose metadata is no longer a proposal: the plan lives
	// nowhere else (CD20) and no rendered text is ever parsed to recover one, so the fix is a new
	// mention.
	proposalGoneLine = "Not filed: this proposal can no longer be read; mention me again."
	// proposalButtonLine is a press whose value this family cannot parse: the button and the message no
	// longer belong together, and the fix is to read the message again.
	proposalButtonLine = "Not filed: this proposal's button no longer matches it; open the message again."
	// proposalRepoGoneLine is Review Focus 3 and CD24: the channel's repository list is a generated
	// value that changes under a live proposal, so a Confirm is refused rather than filed against a
	// channel that stopped serving the plan's repository.
	proposalRepoGoneLine = "Not filed: %s isn't served in this channel any more; ask an operator."
	// proposalStaleLine is a press on a message the thread has already replaced. An inert repost keeps
	// the replaced message's metadata — Slack keeps it through an update that carries none — so only
	// the thread says which card is live, and the live one's buttons are the ones to press (Review
	// Focus 1).
	proposalStaleLine = "Not filed: a newer revision of this proposal is in this thread; press that message's buttons."
	// proposalClosedPressLine is a press in a thread whose task is already filed or cancelled: the
	// thread's message already says so, and the press files nothing.
	proposalClosedPressLine = "Not filed: this thread's task is already filed or cancelled; mention me again to plan another."
	// proposalUnreadableLine is a press whose message or thread the App could not read just now: a
	// passing failure, so pressing again is the fix.
	proposalUnreadableLine = "Not filed: Slack could not be read just now; press the button again."
	// proposalUnverifiedLine is a click on a signed transport the broker did not verify (R-B3): nothing
	// is done with it.
	proposalUnverifiedLine = "Not done: this click could not be verified; press it again."
	// taskDismissedLine is what a Confirm card becomes on its Cancel: the proposal above stays open.
	taskDismissedLine = "Not filed: confirmation dismissed. The proposal above is still open."
	// taskConfirmedLine is what a Confirm card becomes once its press is taken up.
	taskConfirmedLine = "Confirmed by <@%s>."
	// proposalCancelledLine is what the message becomes on Cancel, and what its presser reads: one
	// spelling for the thread and the person.
	proposalCancelledLine = "Proposal cancelled by <@%s>; mention me again to plan another."
	// proposalCancelFailedLine is a Cancel Slack refused to write: the message keeps its buttons, and
	// its author is told the one thing to do.
	proposalCancelFailedLine = "Not cancelled: Slack could not rewrite the message just now; press Cancel again."
)

// proposalAction is Confirm and Cancel at the door: the family's own switch, its own dedup key, and
// the work queued behind Slack's three-second answer — the door must answer 200 inside Slack's window
// (§6 step 2), and a filing is a broker call. It is the same shape as the card's own case, because
// both families ride one branch (CD29).
//
// The value is decoded inside this case and never by the dispatcher: parseProposalValue's four parts
// are this family's shape, so a card's value on one of these buttons is this family's refusal.
//
// The outcome is the door's word — "not_enabled", "duplicate", "busy" or "queued", whose work counts
// its own ("filed", "duplicate", "unrewritten", "cancelled", "refused", "replanned", "error", "ignored").
func (a *App) proposalAction(ctx context.Context, in interaction) string {
	// Stable across Slack's retries of one press and distinct from the card's key, which is keyed by
	// the approval it binds: a proposal press binds a message and a moment, not an approval (F-10).
	key := proposalDedupKey(in)
	if !a.events.add(key) {
		return "duplicate"
	}
	if !a.enqueueFor(in, func() {
		hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handleTimeout)
		defer cancel()
		a.count(hctx, "interactions", a.routeProposalClick(hctx, a.clickOf(in), in.verified))
	}) {
		a.events.forget(key)
		return "busy"
	}
	return "queued"
}

// proposalDedupKey is one proposal press's identity (§6 step 4): the button, the person, the moment
// Slack stamped the press with and the message it was made on. It is stable across Slack's retries of
// one interaction and distinct from the card's key, which names the approval a press binds.
func proposalDedupKey(in interaction) string {
	return "i|" + in.ActionID + "/" + in.User + "/" + in.ActionTS + "/" + in.MessageTS
}

// proposalPress is the press's work, after the 200 (under handleTimeout). The message it was made on
// is read once and decides everything: the plan, its author, the hash its buttons were drawn for
// (CD20 — the metadata is the whole proposal, so an App that has just restarted reads exactly what an
// App that watched the mention would). Nothing is taken from a rendered word, and no URL from the
// body is ever dialled.
func (a *App) proposalPress(ctx context.Context, in interaction) string {
	msg, err := a.Slack.Message(ctx, in.Channel, in.MessageTS)
	if err != nil {
		a.log().Warn("slack message fetch failed", "channel", in.Channel, "ts", in.MessageTS, "err", err)
		return a.pressAnswer(ctx, in, "", proposalUnreadableLine, "error")
	}
	thread := msg.ThreadTS
	if thread == "" {
		thread = msg.TS
	}
	// Only the App's own message carrying a proposal whose hash binds its plan, and whose author is an
	// id this workspace could hold, is one: the same decoder the thread's flows read, so a draft, a
	// Filed line or a foreign message is no more a proposal to a press than to a reply.
	// A coordination proposal has no Confirm or Cancel: a press on one is forged, and decides nothing.
	if line := a.coordinationPress(ctx, msg.Metadata); line != "" && msg.User == a.BotUserID {
		return a.pressAnswer(ctx, in, thread, line, "refused")
	}
	if tc, ok := msg.Metadata.taskConfirmPayload(); ok && msg.User == a.BotUserID && in.ActionID == actionProposalCancel {
		return a.dismissTaskConfirm(ctx, in, thread, tc)
	}
	p, ok := msg.Metadata.proposalPayload()
	if msg.User != a.BotUserID || !ok || !userRE.MatchString(p.Author) {
		return a.pressAnswer(ctx, in, thread, proposalGoneLine, "refused")
	}
	if p.Author != in.User {
		// v5 §4.5: every control of a proposal is its author's; anyone else's press changes nothing.
		return a.pressAnswer(ctx, in, thread, chat.NotAuthorLine, "not_author")
	}
	// The value is this family's, read here rather than by the dispatcher: the version, the family,
	// the hash's shape and the revision.
	value, profile := in.Value, ""
	if in.ActionID == actionProposalProfile {
		var cut bool
		if value, profile, cut = cutProfileValue(in.Value); !cut {
			return a.pressAnswer(ctx, in, thread, proposalButtonLine, "refused")
		}
	}
	hash, _, ok := parseProposalValue(value)
	if !ok {
		return a.pressAnswer(ctx, in, thread, proposalButtonLine, "refused")
	}
	if hash != p.Hash {
		// The buttons bind a hash the message no longer says (Review Focus 1): nothing is filed from
		// either side of the disagreement, and the message is drawn again from its own metadata — no
		// planner, no broker, no thread line — so its buttons bind what it shows again.
		a.redrawProposal(ctx, in.Channel, in.MessageTS, p)
		return a.pressAnswer(ctx, in, thread, planChangedLine, "refused")
	}
	switch in.ActionID {
	case actionProposalConfirm:
		// The press is taken up as a Confirm from here: one action, whatever the filing or the broker
		// answers, and the outcome word says what came of it (CD7).
		a.proposalUpdate(ctx, countConfirm)
		return a.openTaskConfirm(ctx, in, thread, p)
	case actionProposalPlanFirst:
		return a.planFirstProposal(ctx, in, thread, p)
	case actionProposalCancel:
		a.proposalUpdate(ctx, countCancel)
		return a.cancelProposal(ctx, in, thread, p)
	case actionProposalProfile:
		return a.pinProposal(ctx, in, thread, p, profile)
	}
	return "ignored"
}

// pressAnswer is the press's one answer: one chat.postEphemeral to the id Slack signed the click
// with, in the proposal's thread, success included — as the card path's answer is. code is the
// outcome the caller counts; a failed answer is "error", because the person was told nothing and that
// is what the counter should say.
func (a *App) pressAnswer(ctx context.Context, in interaction, thread, line, code string) string {
	if err := a.Slack.PostEphemeral(ctx, in.Channel, in.User, thread, line); err != nil {
		a.log().Warn("slack ephemeral post failed", "channel", in.Channel, "err", err)
		return "error"
	}
	return code
}

// redrawProposal rewrites the message from the stored handoff its metadata names: the sections the
// plan renders, the buttons binding the hash and the revision it carries, and the same metadata back.
// Nothing is planned or filed, and its failure is logged and dropped — the presser's line already says
// nothing was filed, and a repost would give the thread two live proposals.
func (a *App) redrawProposal(ctx context.Context, channel, ts string, p ProposalPayload) {
	if p.Plan.APIVersion == "" {
		checked, err := a.Broker.HandoffCheck(ctx, p.ID, "slack:"+a.TeamID+"/"+p.Author, nil)
		if err != nil || checked.Hash != p.Hash {
			a.log().Warn("proposal redraw check failed", "channel", channel, "ts", ts, "err", err)
			return
		}
		p.Plan = checked.Plan
		p.WholePlans = p.WholePlans || checked.WholePlans
	}
	text, blocks, err := proposalSections(p, nil, nil, channel)
	if err != nil {
		a.log().Warn("proposal redraw failed", "channel", channel, "ts", ts, "err", err)
		return
	}
	meta, err := proposalMeta(p)
	if err != nil {
		a.log().Warn("proposal redraw metadata failed", "channel", channel, "ts", ts, "err", err)
		return
	}
	if err := a.Slack.UpdateProposal(ctx, channel, ts, text, blocks, meta); err != nil {
		a.log().Warn("proposal redraw update failed", "channel", channel, "ts", ts, "err", err)
	}
}

// cancelProposal withdraws the author's own proposal (CD7): the message becomes the cancelled line in
// place, its blocks are emptied so no button survives it, and its metadata becomes a Filed line's
// marker — which is what closes the thread to a later reply or mention, since threadProposal reads
// a marker as closed. A cancellation starts no room, so the marker carries the repository alone.
//
// The thread is read under the edit lock the re-plans take, and before anything is written: a revision
// in flight finishes first, and the message cancelled is the one the thread shows — a press on a
// message a repost replaced cancels nothing, since the thread's live card would otherwise be left with
// working buttons on a closed thread (Review Focus 1).
func (a *App) cancelProposal(ctx context.Context, in interaction, thread string, p ProposalPayload) string {
	// The lock is taken and released around the write alone: the answer to the presser is a Slack call
	// of its own, and holding the App's edits shut while it runs would make one press wait out another.
	unlock := a.edits.lock(in.Channel, thread)
	code, line := a.cancelInPlace(ctx, in, thread, p)
	unlock()
	return a.pressAnswer(ctx, in, thread, line, code)
}

// cancelInPlace is cancelProposal's work under the thread's edit lock: the thread read, the check that the pressed
// message is the one the thread shows, and the write that closes it. It posts nothing, so the answer
// to the presser never holds the App's edits.
func (a *App) cancelInPlace(ctx context.Context, in interaction, thread string, p ProposalPayload) (code, line string) {
	msgs, err := a.Slack.Thread(ctx, in.Channel, thread)
	if err != nil {
		a.log().Warn("slack thread fetch failed", "channel", in.Channel, "err", err)
		return "error", proposalUnreadableLine
	}
	if code, line := a.threadPress(in, msgs); code != "" {
		return code, line
	}
	line = fmt.Sprintf(proposalCancelledLine, in.User)
	mark, err := metaPayload(MarkerPayload{Repo: p.Repo, Cancelled: true}) // no room: a cancellation starts none
	if err != nil {
		a.log().Error("cancel mark payload: the proposal stays editable", "err", err)
		mark = json.RawMessage(`{}`)
	}
	// An emptied block list, not none: chat.update leaves a message's blocks as they are when the key
	// is absent, so nil would keep Confirm and Cancel live on a cancelled proposal (the same write
	// repostProposal and App.inert make).
	if err := a.Slack.UpdateProposal(ctx, in.Channel, in.MessageTS, line, json.RawMessage("[]"),
		&Metadata{EventType: filedEventType, EventPayload: mark}); err != nil {
		a.log().Warn("proposal cancel failed", "channel", in.Channel, "ts", in.MessageTS, "err", err)
		return "error", proposalCancelFailedLine
	}
	return "cancelled", line
}

// threadPress is the thread's verdict on a press, read from the messages alone: nothing when the
// pressed message is the thread's newest valid proposal and the thread is open, else the outcome and
// the line the presser reads. An inert repost keeps the replaced message's metadata, so the metadata
// alone cannot tell a live proposal from a replaced one — the thread can.
func (a *App) threadPress(in interaction, msgs []Message) (code, line string) {
	latest, closed := a.threadProposal(msgs)
	switch {
	case closed:
		return "refused", proposalClosedPressLine
	case latest == nil || latest.TS != in.MessageTS:
		return "refused", proposalStaleLine
	}
	return "", ""
}

// ---- the signed Confirm of a filing (v5 §3.3, R-B3b): the proposal's Confirm opens it ----

// taskConfirmEventType tags the Confirm card a proposal's Confirm posts: its payload is the proposal
// it files and the line its maku_text block shows.
const taskConfirmEventType = "factory_task_confirm"

// TaskConfirmPayload is the Confirm card's metadata: the proposal message it was opened from, the
// handoff and hash it binds, the author it is bound to, and the repository and title its bound line
// was drawn with.
type TaskConfirmPayload struct {
	Proposal string `json:"proposal"`
	ID       string `json:"id"`
	Hash     string `json:"hash"`
	Author   string `json:"author"`
	Rev      int    `json:"rev"`
	Repo     string `json:"repo"`
	Title    string `json:"title"`
}

// taskConfirmPayload decodes a Confirm card's metadata; false when it is anything else.
func (m *Metadata) taskConfirmPayload() (TaskConfirmPayload, bool) {
	if m == nil || m.EventType != taskConfirmEventType {
		return TaskConfirmPayload{}, false
	}
	var p TaskConfirmPayload
	if err := json.Unmarshal(m.EventPayload, &p); err != nil || !userRE.MatchString(p.Author) || !tsRE.MatchString(p.Proposal) {
		return TaskConfirmPayload{}, false
	}
	return p, true
}

// clickOf is a press as the provider-agnostic click: the message it was made on (MessageID), when Slack
// stamped that message, the bound text the click echoed and, under the Events API, its raw request.
func (a *App) clickOf(in interaction) chat.IncomingEvent {
	ev := in.event()
	ev.Transport = a.transport()
	ev.Ref.Thread = in.ThreadTS
	ev.Action.MessageAt = slackTime(in.MessageTS)
	return ev
}

// pressOf is the click as this family's press.
func clickPress(ev chat.IncomingEvent) interaction {
	return interaction{Team: ev.Actor.Workspace, User: ev.Actor.User, Channel: ev.Ref.Channel, MessageTS: ev.Action.MessageID,
		ActionID: ev.Action.ActionID, Value: ev.Action.Value}
}

// slackTime is a message ts as the time Slack stamped it; zero when it is not one.
func slackTime(ts string) time.Time {
	sec, frac, ok := strings.Cut(ts, ".")
	s, err := strconv.ParseInt(sec, 10, 64)
	if !ok || err != nil || !tsRE.MatchString(ts) {
		return time.Time{}
	}
	us, _ := strconv.ParseInt((frac + "000000")[:6], 10, 64)
	return time.Unix(s, us*1000).UTC()
}

// proposalClick is the proposal family's press, whichever door it came through: the proposal's own
// controls (adapter-local, never forwarded) and confirm:task. On transport events a control is acted on
// only once the broker verified its signed bytes (R-B3); confirm:task carries its proof to the broker,
// which verifies it there.
func (a *App) proposalClick(ctx context.Context, ev chat.IncomingEvent) string {
	return a.routeProposalClick(ctx, ev, false)
}

// routeProposalClick is proposalClick for a click the door may already have had verified: Slack's
// Events API door verifies every non-write click before dispatch (R-B3), and one verification is
// enough (a second would ask the broker about the same bytes twice).
func (a *App) routeProposalClick(ctx context.Context, ev chat.IncomingEvent, doorVerified bool) string {
	if ev.Action == nil {
		return "ignored"
	}
	in := clickPress(ev)
	if ev.Action.ActionID == chat.ActionConfirmTask {
		return a.taskConfirm(ctx, ev, in)
	}
	if !doorVerified && !a.clickVerified(ctx, ev) {
		return a.pressAnswer(ctx, in, "", proposalUnverifiedLine, "unverified")
	}
	return a.proposalPress(ctx, in)
}

// clickVerified is R-B3's check: nothing to verify under socket; under events a proof the broker
// accepts.
func (a *App) clickVerified(ctx context.Context, ev chat.IncomingEvent) bool {
	if a.transport() != chat.TransportEvents {
		return true
	}
	if ev.Proof == nil {
		return false
	}
	vctx, cancel := context.WithTimeout(ctx, verifyTimeout)
	defer cancel()
	if _, err := a.Broker.Verify(vctx, *ev.Proof); err != nil {
		a.log().Info("slack click not verified", "err", err)
		return false
	}
	return true
}

// servesHere reports whether a proposal for repo may still be filed from channel: a bound channel
// must still serve it (CD24, Review Focus 3); a DM's repositories are the broker's to check.
func (a *App) servesHere(channel, repo string) bool {
	if ch, ok := a.Channels[channel]; ok {
		return servesRepo(ch.Repositories, repo)
	}
	return dmRE.MatchString(channel)
}

// openTaskConfirm answers the proposal's Confirm with the signed Confirm card, a fresh in-thread
// message: its maku_text block is `<repository>: <title>` and its confirm:task button binds the
// handoff, the hash, th and the author. A fresh message is what the confirm TTL is measured from, which
// the proposal itself, edited in place, could not be.
func (a *App) openTaskConfirm(ctx context.Context, in interaction, thread string, p ProposalPayload) string {
	if !a.servesHere(in.Channel, p.Repo) {
		return a.pressAnswer(ctx, in, thread, fmt.Sprintf(proposalRepoGoneLine, slackText(p.Repo)), "refused")
	}
	unlock := a.edits.lock(in.Channel, thread)
	code, line := a.taskConfirmInPlace(ctx, in, thread, p)
	unlock()
	if line == "" {
		return code
	}
	return a.pressAnswer(ctx, in, thread, line, code)
}

func (a *App) taskConfirmInPlace(ctx context.Context, in interaction, thread string, p ProposalPayload) (code, line string) {
	msgs, err := a.Slack.Thread(ctx, in.Channel, thread)
	if err != nil {
		a.log().Warn("slack thread fetch failed", "channel", in.Channel, "err", err)
		return "error", proposalUnreadableLine
	}
	if code, line := a.threadPress(in, msgs); code != "" {
		return code, line
	}
	latest, _ := a.threadProposal(msgs)
	if current, ok := latest.Metadata.proposalPayload(); !ok || current.Hash != p.Hash || current.ID != p.ID {
		return "refused", planChangedLine
	}
	plan := p.Plan
	if plan.APIVersion == "" {
		checked, err := a.Broker.HandoffCheck(ctx, p.ID, "slack:"+a.TeamID+"/"+p.Author, nil)
		if err != nil {
			a.log().Warn("handoff_check before confirm failed", "err", err)
			return "error", proposalUnreadableLine
		}
		if checked.Hash != p.Hash {
			return "refused", planChangedLine
		}
		plan = checked.Plan
	}
	if len(plan.Issues) == 0 {
		return "refused", "Not filed: this proposal carries no issue; mention me again to re-plan it."
	}
	repo := plan.Repository
	if repo == "" {
		repo = p.Repo
	}
	ceiling := plan.Budget.CeilingUSD
	if ceiling == 0 {
		ceiling = p.DefaultCeilingUSD
	}
	tc := TaskConfirmPayload{Proposal: latest.TS, ID: p.ID, Hash: p.Hash, Author: p.Author, Rev: p.Rev, Repo: repo, Title: plan.Issues[0].Title}
	card, err := chat.TaskConfirm(chat.Proposal{Handoff: p.ID, Hash: p.Hash, Author: p.Author, Repository: repo, Title: tc.Title, CeilingUSD: ceiling})
	if err != nil {
		a.log().Warn("confirm card not built", "err", err)
		return "error", proposalUnreadableLine
	}
	blocks, err := taskConfirmBlocks(card, proposalValue(p.Hash, p.Rev))
	if err != nil {
		return "error", proposalUnreadableLine
	}
	payload, err := metaPayload(tc)
	if err != nil {
		return "error", proposalUnreadableLine
	}
	if _, err := a.Slack.PostCard(ctx, in.Channel, thread, card.Text, blocks, &Metadata{EventType: taskConfirmEventType, EventPayload: payload}); err != nil {
		a.log().Warn("slack post failed", "channel", in.Channel, "err", err)
		return "error", proposalUnreadableLine
	}
	return "confirm_posted", ""
}

// taskConfirmBlocks is the Confirm card: the question, the bound line alone in a plain_text section
// whose block_id is maku_text (what the broker reads back from the signed snapshot), Confirm and Cancel.
func taskConfirmBlocks(card chat.Card, cancelValue string) (json.RawMessage, error) {
	confirm := card.Buttons[0]
	head := card.Text
	if head == "" {
		head = "Confirm filing this task?"
	}
	blocks := []slackBlock{
		sectionBlock("*" + head + "*"),
		{Type: "section", BlockID: "maku_text", Text: &slackBlockText{Type: "plain_text", Text: card.BoundText}},
		{Type: "actions", Elements: []slackButton{
			{Type: "button", Text: &slackBlockText{Type: "plain_text", Text: confirm.Label}, ActionID: confirm.ActionID,
				Value: confirm.Value, Style: confirm.Style},
			{Type: "button", Text: &slackBlockText{Type: "plain_text", Text: "Cancel"}, ActionID: actionProposalCancel,
				Value: cancelValue, Style: "danger"},
		}},
	}
	return json.Marshal(blocks)
}

// dismissTaskConfirm is the Confirm card's Cancel: the card turns inert, and the proposal stays open.
func (a *App) dismissTaskConfirm(ctx context.Context, in interaction, thread string, tc TaskConfirmPayload) string {
	if tc.Author != in.User {
		return a.pressAnswer(ctx, in, thread, chat.NotAuthorLine, "not_author")
	}
	if err := a.Slack.Update(ctx, in.Channel, in.MessageTS, taskDismissedLine, json.RawMessage("[]")); err != nil {
		a.log().Warn("confirm card dismiss failed", "channel", in.Channel, "err", err)
		return a.pressAnswer(ctx, in, thread, proposalUnreadableLine, "error")
	}
	return "dismissed"
}

// taskConfirm files the plan a Confirm card binds, for its author alone, through POST /api/chat/tasks
// on either transport (never run_create): the click is checked here as the broker checks it again (by,
// the card's age, th), the thread must still show that proposal, and every room filed is followed in
// the thread with its author and filer.
//
// Under the Events API the click's bytes are the broker's to verify (C1), so nothing is said before it
// answers a verified outcome: every refusal found first is counted and dropped, a broker that cannot be
// asked or refuses the proof is silent too, and the requester and age checks are left to the broker,
// whose verified not_requester and confirm_expired are then answered with the same lines.
func (a *App) taskConfirm(ctx context.Context, ev chat.IncomingEvent, in interaction) string {
	signed := ev.Proof != nil
	say := func(thread, line, code string) string {
		if signed || line == "" {
			return code
		}
		return a.pressAnswer(ctx, in, thread, line, code)
	}
	if a.transport() == chat.TransportEvents && !signed {
		return "unverified"
	}
	msg, err := a.Slack.Message(ctx, in.Channel, in.MessageTS)
	if err != nil {
		a.log().Warn("slack message fetch failed", "channel", in.Channel, "err", err)
		return say("", proposalUnreadableLine, "error")
	}
	thread := msg.ThreadTS
	if thread == "" {
		thread = msg.TS
	}
	tc, ok := msg.Metadata.taskConfirmPayload()
	if msg.User != a.BotUserID || !ok {
		return say(thread, proposalGoneLine, "refused")
	}
	click := *ev.Action
	if click.BoundText == "" {
		// The socket door has no snapshot: the line is the one this card was drawn with.
		click.BoundText = intent.TaskLine(tc.Repo, tc.Title)
	}
	if click.MessageAt.IsZero() {
		click.MessageAt = slackTime(msg.TS)
	}
	v, err := chat.CheckConfirm(click, in.User, a.now(), a.confirmTTL())
	if signed && (errors.Is(err, chat.ErrNotRequester) || errors.Is(err, chat.ErrConfirmExpired)) {
		// The broker holds the verified click to the same two checks and answers them itself.
		v, err = confirmValueOf(click.Value)
	}
	switch {
	case errors.Is(err, chat.ErrNotRequester):
		return say(thread, chat.NotRequesterLine, "not_requester")
	case errors.Is(err, chat.ErrConfirmExpired):
		return say(thread, "Not filed: this confirmation expired; press Confirm on the proposal again.", "expired")
	case err != nil:
		return say(thread, proposalButtonLine, "refused")
	case v.Handoff != tc.ID || v.PlanHash != tc.Hash || v.By != tc.Author:
		return say(thread, planChangedLine, "refused")
	case !a.servesHere(in.Channel, tc.Repo):
		return say(thread, fmt.Sprintf(proposalRepoGoneLine, slackText(tc.Repo)), "refused")
	}
	unlock := a.edits.lock(in.Channel, thread) // a re-plan in flight finishes first
	code, line, verified := a.fileInPlace(ctx, ev, in, thread, tc, v)
	unlock()
	if signed && !verified {
		return code
	}
	return a.pressAnswer(ctx, in, thread, line, code)
}

// confirmValueOf is a Confirm button's value, strictly decoded and checked for nothing else.
func confirmValueOf(value string) (chat.ConfirmPayload, error) {
	var v chat.ConfirmPayload
	dec := json.NewDecoder(strings.NewReader(value))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil || dec.More() {
		return chat.ConfirmPayload{}, chat.ErrConfirmMalformed
	}
	return v, nil
}

// signedSilent are the broker's answers to a signed click that say nothing verified about it: a proof
// it refused, or no verdict at all. Under the Events API they are counted and dropped (C1).
func signedSilent(code string) bool {
	return proofRefusals[code] || code == "unavailable"
}

// fileInPlace is taskConfirm's work under the thread's edit lock: the thread must still show the
// proposal the card was opened from, then the filing, then the proposal becomes the Filed line.
//
// verified is whether the broker answered a verified outcome: until it has, a signed click's line is
// not said (taskConfirm).
func (a *App) fileInPlace(ctx context.Context, ev chat.IncomingEvent, in interaction, thread string, tc TaskConfirmPayload,
	v chat.ConfirmPayload) (code, line string, verified bool) {
	msgs, err := a.Slack.Thread(ctx, in.Channel, thread)
	if err != nil {
		a.log().Warn("slack thread fetch failed", "channel", in.Channel, "err", err)
		return "error", proposalUnreadableLine, false
	}
	latest, closed := a.threadProposal(msgs)
	switch {
	case closed:
		return "refused", proposalClosedPressLine, false
	case latest == nil || latest.TS != tc.Proposal:
		return "refused", proposalStaleLine, false
	}
	if current, ok := latest.Metadata.proposalPayload(); !ok || current.Hash != tc.Hash || current.ID != tc.ID {
		return "refused", planChangedLine, false
	}
	req := a.actionRequest(a.TeamID, in.User, in.Channel, thread, chat.ActionConfirmTask, ev.Action.Value, ev.Proof)
	req.Handoff, req.PlanHash = v.Handoff, v.PlanHash
	res, err := chat.FileConfirmed(ctx, a.Broker, slackRooms{a}, req, chat.Filing{
		Ref: chat.ThreadRef{Workspace: a.TeamID, Channel: in.Channel, Thread: thread}, Author: tc.Author, Filer: in.User, Repository: tc.Repo}, a.log())
	if err != nil {
		a.log().Warn("chat filing failed", "err", err)
		return "error", "Not filed: the factory could not be reached; press Confirm again.", false
	}
	if ev.Proof != nil && signedSilent(res.Result) {
		a.log().Debug("slack click refused by the broker", "code", res.Result)
		return "unverified", "", false
	}
	if res.Result != "filed" {
		_, text, passing := notFiled(res.Result, in.User, tc.Repo)
		if passing {
			return "error", text, true
		}
		return "refused", text, true
	}
	// The Confirm card has done its one job: its buttons go.
	if err := a.Slack.Update(ctx, in.Channel, in.MessageTS, fmt.Sprintf(taskConfirmedLine, in.User), json.RawMessage("[]")); err != nil {
		a.log().Warn("confirm card inert update failed", "channel", in.Channel, "err", err)
	}
	// The marker names the repository as the channel spells it; the bound line kept the stored plan's.
	markRepo := tc.Repo
	if ch, ok := a.Channels[in.Channel]; ok {
		if c, ok := canonicalRepo(ch.Repositories, tc.Repo); ok {
			markRepo = c
		}
	}
	mark := func(room string) *Metadata {
		payload, perr := metaPayload(MarkerPayload{Repo: markRepo, Room: room})
		if perr != nil {
			a.log().Error("filed mark payload: the proposal stays editable", "err", perr)
			payload = json.RawMessage(`{}`)
		}
		return &Metadata{EventType: filedEventType, EventPayload: payload}
	}
	if !roomRE.MatchString(res.Room) {
		a.log().Warn("the filing answered an unusable room id")
		line := fmt.Sprintf("The task is filed (#%d, for <@%s>), but its room cannot be followed here.", res.Issue, in.User)
		if _, err := a.Slack.Post(ctx, in.Channel, thread, line, mark("")); err != nil {
			a.log().Warn("slack post failed", "channel", in.Channel, "err", err)
		}
		return "error", line, true
	}
	// The Filed line replaces the proposal in place: one message from the mention to the room. An
	// emptied block list, not none — chat.update leaves a message's blocks as they are when the key is
	// absent (Review Focus 1, the same write repostProposal and App.inert make).
	filed := mark(res.Room)
	line = a.filedText(RunResult{Room: res.Room, Issue: res.Issue, Duplicate: res.Duplicate, Issues: res.Issues}, in.User)
	if err := a.Slack.UpdateProposal(ctx, in.Channel, tc.Proposal, line, json.RawMessage("[]"), filed); err != nil {
		a.log().Warn("proposal filed update failed", "channel", in.Channel, "ts", tc.Proposal, "err", err)
		a.proposalUpdate(ctx, countUnrewritten)
		if _, err := a.Slack.Post(ctx, in.Channel, thread, line, filed); err != nil {
			a.log().Warn("slack post failed", "channel", in.Channel, "err", err)
		}
		return "unrewritten", line, true
	}
	if res.Duplicate {
		return "duplicate", line, true
	}
	return "filed", line, true
}

// errUnfollowableRoom is a filed room id the thread map refuses.
var errUnfollowableRoom = errors.New("slack: the room id cannot be followed")

// slackRooms is the App's thread map as the chat filing reads and writes it: a room the map already
// follows is left as it is.
type slackRooms struct{ a *App }

func (r slackRooms) ByRoom(ctx context.Context, room string) (chat.Thread, bool, error) {
	t, ok, err := r.a.Threads.Get(ctx, room)
	return chat.Thread{Channel: t.Channel, Thread: t.TS, Room: room, Repository: t.Repository, Author: t.Author, Filer: t.Filer}, ok, err
}

func (r slackRooms) Put(ctx context.Context, t chat.Thread) error {
	if !roomRE.MatchString(t.Room) {
		return errUnfollowableRoom // a room id off the shape is never mapped
	}
	return r.a.Threads.Put(ctx, t.Room, Thread{Channel: t.Channel, TS: t.Thread, Repository: t.Repository, Author: t.Author, Filer: t.Filer})
}
