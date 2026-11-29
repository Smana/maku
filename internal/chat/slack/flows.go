// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
)

func (a *App) mention(ctx context.Context, ev slackEvent) string {
	ch, ok := a.Channels[ev.Channel]
	thread := ev.ThreadTS
	if thread == "" {
		thread = ev.TS
	}
	if !ok || ev.User == a.BotUserID || !userRE.MatchString(ev.User) || !tsRE.MatchString(thread) {
		return "ignored"
	}
	switch command(ev.Text, a.BotUserID) {
	case "link":
		return a.link(ctx, ev, thread)
	case "unlink":
		return a.unlink(ctx, ev, thread)
	}
	if len(ch.Repositories) == 0 || ch.MaxCostUSD < minMaxCost {
		return "ignored"
	}
	code := a.propose(ctx, ev, ch, thread, commandless(ev.Text, a.BotUserID), 1)
	a.proposalUpdate(ctx, countMention)
	return code
}

// command is the mention's one-word command, "link" or "unlink", or "" for a proposal.
func command(text, bot string) string {
	rest, ok := strings.CutPrefix(strings.TrimSpace(text), "<@"+bot+">")
	if !ok {
		return ""
	}
	switch c := strings.ToLower(strings.TrimSpace(rest)); c {
	case "link", "unlink":
		return c
	}
	return ""
}

// whisper answers the user alone, as a direct message from the bot (chat.postMessage with the
// user's id as channel: chat:write only, no im:write): an ephemeral inside a thread is seen only
// while that thread is open and vanishes on reload, so a link code would be lost. The thread gets
// a short pointer, never the text. When the DM fails, an ephemeral in the channel itself (no
// thread_ts) is the fallback.
func (a *App) whisper(ctx context.Context, ev slackEvent, thread, text, outcome string) string {
	if _, err := a.Slack.Post(ctx, ev.User, "", text, nil); err != nil {
		a.log().Warn("slack direct message failed, answering in the channel", "user", ev.User, "err", err)
		if err := a.Slack.PostEphemeral(ctx, ev.Channel, ev.User, "", text); err != nil {
			a.log().Warn("slack ephemeral post failed", "channel", ev.Channel, "err", err)
			return "error"
		}
		return outcome
	}
	if _, err := a.Slack.Post(ctx, ev.Channel, thread, "<@"+ev.User+"> I've sent you the answer in a direct message.", nil); err != nil {
		a.log().Warn("slack pointer post failed", "channel", ev.Channel, "err", err)
	}
	return outcome
}

const linkOff = "Self-serve linking is not turned on here: ask an operator to add you to the factory's `onBehalfOf.slack`."

// link answers `@factory link` with a one-time link to the rooms page, for this Slack user only.
// The name is the page's, display only; without users:read it is empty and the page shows the id.
func (a *App) link(ctx context.Context, ev slackEvent, thread string) string {
	handle, name, err := a.Slack.UserName(ctx, ev.User)
	if err != nil {
		a.log().Info("slack user name unread", "err", err)
	}
	u, err := a.Broker.SlackLinkCode(ctx, a.TeamID, ev.User, handle, name)
	var r Refused
	switch {
	case errors.Is(err, ErrUnknownTool):
		return a.whisper(ctx, ev, thread, linkOff, "refused")
	case errors.As(err, &r):
		return a.whisper(ctx, ev, thread, "Link refused: "+shown(string(r)), "refused")
	case err != nil:
		a.log().Warn("slack_link_code failed", "err", err)
		return a.whisper(ctx, ev, thread, "The link could not be made, mention me with `link` again.", "error")
	}
	return a.whisper(ctx, ev, thread, "Open the link page: <"+u+"|link your Slack user>\n"+u+"\n"+
		"It works once, within 10 minutes, after you sign in. Keep it to yourself and never send it to anyone: "+
		"whoever confirms it is who your :white_check_mark: files as.", "link")
}

// unlink answers `@factory unlink`: this Slack user's self-serve link goes.
func (a *App) unlink(ctx context.Context, ev slackEvent, thread string) string {
	gone, err := a.Broker.SlackUnlink(ctx, a.TeamID, ev.User)
	var r Refused
	switch {
	case errors.Is(err, ErrUnknownTool):
		return a.whisper(ctx, ev, thread, linkOff, "refused")
	case errors.As(err, &r):
		return a.whisper(ctx, ev, thread, "Unlink refused: "+shown(string(r)), "refused")
	case err != nil:
		a.log().Warn("slack_unlink failed", "err", err)
		return a.whisper(ctx, ev, thread, "The unlink could not be made, mention me with `unlink` again.", "error")
	case !gone:
		return a.whisper(ctx, ev, thread, "Nothing to unlink: your Slack user has no self-serve link. "+
			"A link in the factory's config stays until an operator removes it.", "ignored")
	}
	return a.whisper(ctx, ev, thread, "Unlinked: your :white_check_mark: no longer files through your rooms account.", "unlinked")
}

// isCheckMark is a reply that is only a ✅ or a heavy check mark, as an emoji or its Slack code.
func isCheckMark(text string) bool {
	switch strings.TrimSpace(text) {
	case "✅", "✔️", "✔", ":white_check_mark:", ":heavy_check_mark:":
		return true
	}
	return false
}

// checkMarkReply files the thread's live proposal for the replier, like a ✅ reaction on it. Who may
// file is the broker's call (the linked maintainer check), as for the reaction. A thread with no
// proposal is silent: the reply is about nothing the App posted.
func (a *App) checkMarkReply(ctx context.Context, ev slackEvent) string {
	msgs, err := a.Slack.Thread(ctx, ev.Channel, ev.ThreadTS)
	if err != nil {
		a.log().Warn("slack thread fetch failed", "channel", ev.Channel, "err", err)
		if a.retried.allow(ev.ThreadTS+"/"+ev.User+"/slack", a.now()) {
			if _, perr := a.Slack.Post(ctx, ev.Channel, ev.ThreadTS, "Not filed: Slack could not be read just now; reply :white_check_mark: again to retry.", nil); perr != nil {
				a.log().Warn("slack post failed", "channel", ev.Channel, "err", perr)
			}
		}
		return "error"
	}
	if prop, closed := a.threadProposal(msgs); prop != nil && !closed {
		return a.file(ctx, a.TeamID, ev.Channel, prop.TS, ev.User, true)
	}
	return "ignored"
}

// reply revises the thread's live proposal with a reply from the author of the mention, or answers
// the five read questions once the proposal's task is filed (CD25).
func (a *App) reply(ctx context.Context, ev slackEvent) string {
	ch, ok := a.Channels[ev.Channel]
	if !ok || ev.Subtype != "" || ev.ThreadTS == "" || ev.ThreadTS == ev.TS || ev.User == a.BotUserID ||
		!channelRE.MatchString(ev.Channel) || !userRE.MatchString(ev.User) || !tsRE.MatchString(ev.ThreadTS) ||
		strings.TrimSpace(ev.Text) == "" || strings.Contains(ev.Text, "<@"+a.BotUserID+">") {
		return "ignored" // a mention in a reply is the mention flow's, through app_mention
	}
	if isCheckMark(ev.Text) {
		return a.checkMarkReply(ctx, ev)
	}
	unlock := a.edits.lock(ev.Channel, ev.ThreadTS)
	defer unlock()
	msgs, err := a.Slack.Thread(ctx, ev.Channel, ev.ThreadTS)
	if err != nil {
		unlock()
		a.log().Warn("slack thread fetch failed", "channel", ev.Channel, "err", err)
		if errors.Is(err, ErrThreadTooLong) {
			if _, perr := a.Slack.Post(ctx, ev.Channel, ev.ThreadTS, threadTooLongLine, nil); perr != nil {
				return "error"
			}
			return "refused"
		}
		return "error"
	}
	if m, cp, ok := a.coordinationThread(msgs); ok {
		return a.replanCoordination(ctx, ev, ev.ThreadTS, msgs, m, cp)
	}
	prop, closed := a.threadProposal(msgs)
	if closed {
		// Once a thread is closed (filed or cancelled), its proposal is never edited again; release
		// the per-thread lock before read-only broker queries, Slack posts or tier-1 classification.
		unlock()
		if a.threadCancelled(msgs) {
			return "ignored"
		}
		room := a.threadRoom(msgs)
		q := questionOf(ev.Text)
		if (q == QuestionStop && ch.actsOn(actStop)) || ((q == QuestionRetry || q == QuestionRetryDeeper) && ch.actsOn(actRetry)) {
			a.answerCount(ctx, q)
			if !roomRE.MatchString(room) {
				if _, err := a.Slack.Post(ctx, ev.Channel, ev.ThreadTS, unknownRoomLine, nil); err != nil {
					a.log().Warn("slack post failed", "channel", ev.Channel, "err", err)
					return "error"
				}
				return "answered"
			}
			return a.actConfirm(ctx, Thread{Channel: ev.Channel, TS: ev.ThreadTS}, string(q), room, ev.User)
		}
		if q == QuestionUnknown && ch.actsOn(actAnswer) && roomRE.MatchString(room) {
			if hasOpenQuestion(a.taskSummary(ctx, room)) {
				return a.answerConfirm(ctx, Thread{Channel: ev.Channel, TS: ev.ThreadTS}, room, ev.User, ev.Text)
			}
		}
		line := a.answer(ctx, ev, room)
		if _, err := a.Slack.Post(ctx, ev.Channel, ev.ThreadTS, line, nil); err != nil {
			a.log().Warn("slack post failed", "channel", ev.Channel, "err", err)
			return "error"
		}
		if q == QuestionUnknown {
			a.tierOne(ctx, ev, ch, room)
		}
		return "answered"
	}
	if _, q, ok := a.threadAsked(msgs); ok {
		return a.answerAsked(ctx, ev, ch, ev.ThreadTS, q)
	}
	if prop != nil {
		if p, ok := prop.Metadata.proposalPayload(); ok {
			return a.replan(ctx, ev, ch, ev.ThreadTS, msgs, prop, p)
		}
	}
	return "ignored"
}

// reaction files the proposal a ✅ is on.
func (a *App) reaction(ctx context.Context, team string, ev slackEvent) string {
	return a.file(ctx, team, ev.Item.Channel, ev.Item.TS, ev.User, false)
}

// file files the proposal at itemTS for user, as a ✅ reaction on it does or, with viaReply, as a ✅
// reply in its thread does.
func (a *App) file(ctx context.Context, _ string, channel, itemTS, user string, _ bool) string {
	if !channelRE.MatchString(channel) || !userRE.MatchString(user) || !tsRE.MatchString(itemTS) || user == a.BotUserID {
		return "ignored"
	}
	msg, err := a.Slack.Message(ctx, channel, itemTS)
	if err != nil {
		a.log().Warn("slack message fetch failed", "channel", channel, "err", err)
		return "error"
	}
	m := msg.Metadata
	if msg.User == "" || msg.User != a.BotUserID || m == nil {
		return "ignored"
	}
	thread := msg.ThreadTS
	if thread == "" {
		thread = msg.TS
	}
	if !tsRE.MatchString(thread) {
		return "ignored"
	}
	if p, ok := m.proposalTaggedPayload(); ok {
		code, _ := a.fileProposal(ctx, channel, thread, itemTS, user, p, false)
		return code
	}
	return "ignored"
}

// githubLoginRE is a GitHub login, the only sponsor the Filed line names.
var githubLoginRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)

// notFiled is a run_create refusal as the thread says it: the reason and its fix in one line. A
// passing one (the factory could not check just now) is said on every ✅, since reacting again is
// its fix; any other is said once. Codes outside the list are shown as the broker gave them.
//
// confirm is the surface's verb, not a second vocabulary: a ✅ is reacted and a Confirm is pressed, so
// the one line that names who may file names it in the caller's own word (CD8's two callers are one
// code path).
var refusalCodeRE = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func notFiled(refusal, user, repo string, confirm bool) (code, text string, passing bool) {
	code, coded := strings.CutPrefix(refusal, "rejected: ")
	if !coded {
		if head, _, ok := strings.Cut(refusal, ": "); ok && refusalCodeRE.MatchString(head) {
			code, coded = head, true
		}
	}
	who := "<@" + user + ">"
	switch {
	case !coded:
		return "refused", "Not filed: " + shown(refusal), false
	case code == "not_linked":
		return code, "Not filed: " + who + " is not linked to a GitHub account here; mention me with `link` to link it, then react again.", false
	case code == "not_a_maintainer":
		must := "a maintainer must react."
		if confirm {
			must = "a maintainer must confirm it."
		}
		return code, "Not filed: " + who + "'s GitHub account is not a maintainer of " + slackText(repo) + "; " + must, false
	case code == "repository_not_allowed" || code == "repository_not_owned":
		return code, "Not filed: the factory does not take tasks on " + slackText(repo) + " from Slack; ask an operator to add it to the Slack App's repositories.", false
	case code == "kill_switch":
		return code, "Not filed: the factory is paused (kill switch); react again once an operator resumes it.", true
	case code == "plan_changed":
		// The broker checks the stored handoff against the hash shown (UX2, CD27): the message's plan is
		// no longer the one it was asked about, so nothing is filed from it. The same sentence this
		// family's own hash check says before the broker is called.
		return code, planChangedLine, false
	case code == "unresolved_marker":
		return code, "Not filed: the plan needs one answer first; reply in this thread to answer the planner's question.", false
	case code == "handoff_expired":
		return code, "Not filed: this proposal expired; mention me again to plan it.", false
	case code == "principal_budget_exhausted":
		return code, "Not filed: the Slack App's budget for today is spent; react again tomorrow.", false
	case code == "daily_task_cap":
		return code, "Not filed: the factory's daily task cap is reached; react again after 00:00 UTC.", false
	case code == "principal_task_cap":
		return code, "Not filed: the Slack App has the most tasks open it may; react again once one ends.", true
	case slices.Contains([]string{"link_unverified", "ledger_unavailable", "tasks_unavailable", "intake_failed", "meter_unpriced"}, code):
		return code, "Not filed: the factory could not check this just now; react again to retry.", true
	}
	return code, "Not filed: " + shown(refusal), false
}
