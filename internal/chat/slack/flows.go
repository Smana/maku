// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/chat"
)

func (a *App) mention(ctx context.Context, ev slackEvent) string {
	ch, ok := a.Channels[ev.Channel]
	if !ok && dmRE.MatchString(ev.Channel) {
		return a.dm(ctx, ev)
	}
	thread := ev.ThreadTS
	if thread == "" {
		thread = ev.TS
	}
	if !ok || ev.User == a.BotUserID || !userRE.MatchString(ev.User) || !tsRE.MatchString(thread) {
		return "ignored"
	}
	text := commandless(ev.Text, a.BotUserID)
	if c, ok := topLevelCommand(ev, text); ok {
		return a.topLevel(ctx, ev, thread, c, false)
	}
	if arg, ok := parseProjectCommand(text); ok {
		return a.answerProject(ctx, ev, ch, false, thread, arg)
	}
	if ev.ThreadTS != "" && ev.ThreadTS != ev.TS {
		msgs, err := a.Slack.Thread(ctx, ev.Channel, ev.ThreadTS)
		if errors.Is(err, ErrThreadTooLong) {
			if _, perr := a.Slack.Post(ctx, ev.Channel, ev.ThreadTS, threadTooLongLine, nil); perr != nil {
				return "error"
			}
			return "refused"
		}
		if err == nil {
			if _, closed := a.threadProposal(msgs); closed && !a.threadCancelled(msgs) {
				if text == "" {
					return "ignored"
				}
				ev.Text = text
				return a.filedReply(ctx, ev, ch, false, msgs)
			}
		}
	}
	if len(ch.Repositories) == 0 || ch.MaxCostUSD < minMaxCost {
		return "ignored"
	}
	code := a.propose(ctx, ev, ch, thread, text, 1)
	a.proposalUpdate(ctx, countMention)
	return code
}

// dmRE is a Slack direct-message channel id: a 1:1 DM needs no channels: entry (v5 §5.2).
var dmRE = regexp.MustCompile(`^D[A-Z0-9]{2,20}$`)

// dm answers a message in the user's 1:1 DM with the App (v5 §5.2): the top-level commands (`link`,
// `unlink`, `help`, `inbox`, `my tasks`) answered inline, a reply in a thread as a reply, and anything
// else is a request planned over the repositories the broker answers for this user (§2.3), under the
// DM ceiling (§2.4).
func (a *App) dm(ctx context.Context, ev slackEvent) string {
	if ev.ThreadTS != "" && ev.ThreadTS != ev.TS {
		return a.reply(ctx, ev)
	}
	thread := ev.TS
	if !dmRE.MatchString(ev.Channel) || ev.User == a.BotUserID || ev.Subtype != "" || !userRE.MatchString(ev.User) ||
		!tsRE.MatchString(thread) || strings.TrimSpace(ev.Text) == "" {
		return "ignored"
	}
	text := commandless(ev.Text, a.BotUserID)
	if c, ok := topLevelCommand(ev, text); ok {
		return a.topLevel(ctx, ev, thread, c, true)
	}
	if arg, ok := parseProjectCommand(text); ok {
		return a.answerProject(ctx, ev, Channel{}, true, thread, arg)
	}
	ch, line, ok := a.dmChannel(ctx, ev.User)
	if !ok {
		if line == "" {
			return "ignored"
		}
		return a.refusedLine(ctx, ev.Channel, thread, line)
	}
	if ch.locked != "" {
		// A private repository chat may not file in is named once, at the request, with where to go.
		a.sayLine(ctx, ev.Channel, thread, ch.locked)
	}
	code := a.propose(ctx, ev, ch.Channel, thread, text, 1)
	a.proposalUpdate(ctx, countMention)
	return code
}

// dmChannel is a DM's binding, read from GET /api/chat/repos: the repositories the user may file in
// from chat and the lowest of their principal caps. One repository is the plan's with no question;
// several are the planner's candidates, which it infers from or asks its single gap question about.
// Not ok comes with the line the thread says, or none when DMs are not set up here.
func (a *App) dmChannel(ctx context.Context, user string) (dmBinding, string, bool) {
	if a.Repos == nil {
		return dmBinding{}, "", false
	}
	repos, err := a.Repos.Repos(ctx, user)
	switch {
	case err != nil:
		a.log().Warn("chat repositories unread", "err", err)
		return dmBinding{}, "Not proposed: your repositories could not be read just now; message me again in a minute.", false
	case !repos.Linked:
		_, line, _ := notProposed("not_linked", user)
		return dmBinding{}, line, false
	}
	choice := chat.ChooseRepos(repos)
	locked := chat.LockedLine(choice.Locked, a.RoomsURL)
	if len(choice.Eligible) == 0 {
		return dmBinding{}, strings.TrimSpace("Not proposed: you may file in no repository from Slack. " + locked), false
	}
	ch := Channel{}
	caps := make([]float64, 0, len(choice.Eligible))
	for _, r := range choice.Eligible {
		ch.Repositories = append(ch.Repositories, r.Repository)
		caps = append(caps, r.MaxCostUSD)
	}
	// The lowest cap of the candidates: the planner bounds it by the workflow's ceiling, and the broker
	// re-derives the chosen repository's DM ceiling at filing (§2.4), so a higher-capped repository is
	// planned conservatively, never over its cap.
	ch.MaxCostUSD = chat.MaxCost(caps...)
	return dmBinding{Channel: ch, locked: locked}, "", true
}

// dmBinding is a DM's binding and the line naming the private repositories chat may not file in.
type dmBinding struct {
	Channel
	locked string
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
		"whoever confirms it is who your Confirm files as.", "link")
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
	return a.whisper(ctx, ev, thread, "Unlinked: your Confirm no longer files through your rooms account.", "unlinked")
}

// reply revises the thread's live proposal with a reply from the author of the mention, or, once the
// proposal's task is filed, routes the reply through filedReply (CD25, Phase 3).
func (a *App) reply(ctx context.Context, ev slackEvent) string {
	ch, served := a.Channels[ev.Channel]
	isDM := !served && dmRE.MatchString(ev.Channel)
	if (!served && !isDM) || ev.Subtype != "" || ev.ThreadTS == "" || ev.ThreadTS == ev.TS || ev.User == a.BotUserID ||
		!channelRE.MatchString(ev.Channel) || !userRE.MatchString(ev.User) || !tsRE.MatchString(ev.ThreadTS) ||
		strings.TrimSpace(ev.Text) == "" {
		return "ignored"
	}
	if !isDM && strings.Contains(ev.Text, "<@"+a.BotUserID+">") {
		return "ignored" // a mention in a channel reply is the mention flow's, through app_mention
	}
	mentionedBot := a.BotUserID != "" && strings.Contains(ev.Text, "<@"+a.BotUserID+">")
	if isDM {
		ev.Text = commandless(ev.Text, a.BotUserID)
		if ev.Text == "" {
			return "ignored"
		}
	}
	unlock := a.edits.lock(ev.Channel, ev.ThreadTS)
	defer unlock()
	msgs, err := a.Slack.Thread(ctx, ev.Channel, ev.ThreadTS)
	if err != nil {
		unlock()
		a.log().Warn("slack thread fetch failed", "channel", ev.Channel, "err", err)
		if errors.Is(err, ErrThreadTooLong) {
			if !isDM {
				// D7: bare non-@maku replies in long channel threads stay silent.
				return "ignored"
			}
			if _, perr := a.Slack.Post(ctx, ev.Channel, ev.ThreadTS, threadTooLongLine, nil); perr != nil {
				return "error"
			}
			return "refused"
		}
		return "error"
	}
	if isDM {
		if dmRoom, ok := a.teamDMThreadRoom(msgs); ok {
			unlock()
			if mentionedBot {
				return a.filedReply(ctx, ev, ch, true, withThreadRoomMarker(msgs, a.BotUserID, dmRoom))
			}
			return a.syncSlackDMComment(ctx, ev, dmRoom)
		}
	}
	prop, closed := a.threadProposal(msgs)
	if closed {
		// Once a thread is closed (filed or cancelled), its proposal is never edited again; release
		// the per-thread lock before read-only broker queries or Slack posts.
		unlock()
		if a.threadCancelled(msgs) {
			return "ignored"
		}
		if !isDM {
			// D7, D9: filed channel threads stay silent to @maku commands unless explicitly
			// mentioned (app_mention). When Team sync is enabled, mirror the human reply to Maku.
			if ch.syncTeamComments() {
				return a.syncSlackComment(ctx, ev, ch, msgs)
			}
			return "ignored"
		}
		return a.filedReply(ctx, ev, ch, true, msgs)
	}
	_, q, hasAsked := a.threadAsked(msgs)
	var (
		p       ProposalPayload
		hasProp bool
	)
	if !hasAsked && prop != nil {
		p, hasProp = prop.Metadata.proposalPayload()
	}
	if !hasAsked && !hasProp {
		return "ignored"
	}
	if isDM {
		// A DM thread's binding is the user's own repositories (v5 §2.3), read only for open
		// proposals and questions so already-filed DM threads are never blocked on /api/chat/repos.
		dc, line, ok := a.dmChannel(ctx, ev.User)
		if !ok {
			if line == "" {
				return "ignored"
			}
			return a.refusedLine(ctx, ev.Channel, ev.ThreadTS, line)
		}
		ch = dc.Channel
	}
	if hasAsked {
		return a.answerAsked(ctx, ev, ch, ev.ThreadTS, q)
	}
	return a.replan(ctx, ev, ch, ev.ThreadTS, msgs, prop, p)
}

// githubLoginRE is a GitHub login, the only sponsor the Filed line names.
var githubLoginRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)

// refusalCodeRE is a closed refusal code's shape.
var refusalCodeRE = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// notFiled is a filing refusal as its presser reads it: the reason and its fix in one line. passing
// marks the ones whose fix is to press Confirm again. Codes outside the list are shown as the broker
// gave them.
func notFiled(refusal, user, repo string) (code, text string, passing bool) {
	code, coded := strings.CutPrefix(refusal, "rejected: ")
	if !coded && refusalCodeRE.MatchString(refusal) { // a chat route's closed code, bare
		code, coded = refusal, true
	}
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
		return code, "Not filed: " + who + " is not linked to a GitHub account here; mention me with `link` to link it, then press Confirm again.", false
	case code == "not_a_maintainer":
		return code, "Not filed: " + who + "'s GitHub account may not start tasks in " + slackText(repo) + "; ask a maintainer.", false
	case code == "repository_permission":
		return code, "Not filed: " + who + "'s GitHub account cannot write to " + slackText(repo) + ".", false
	case code == "private_code_unacknowledged":
		return code, "Not filed: " + slackText(repo) + " is private and has not been acknowledged for the factory; ask an operator to set spec.privateCode.acknowledged.", false
	case code == "repository_not_allowed" || code == "repository_not_owned":
		return code, "Not filed: the factory does not take tasks on " + slackText(repo) + " from Slack; ask an operator to add it to the Slack App's repositories.", false
	case code == "kill_switch":
		return code, "Not filed: the factory is paused (kill switch); press Confirm again once an operator resumes it.", true
	case code == "not_requester":
		return code, chat.NotRequesterLine, false
	case code == "confirm_expired":
		return code, "Not filed: this confirmation expired; press Confirm on the proposal again.", false
	case code == "text_hash_mismatch":
		return code, "Not filed: this card no longer matches the proposal; press Confirm on the proposal again.", false
	case code == "replay_detected":
		return code, "Already handled: that click was received once.", false
	case code == "unavailable" || code == "rate_limited":
		return code, "Not filed: the broker could not take this just now; press Confirm again.", true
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
		return code, "Not filed: the Slack App's budget for today is spent; press Confirm again tomorrow.", false
	case code == "person_budget_exhausted":
		return code, "Not filed: " + who + "'s daily budget is spent; press Confirm again tomorrow.", false
	case code == "daily_task_cap":
		return code, "Not filed: the factory's daily task cap is reached; press Confirm again after 00:00 UTC.", false
	case code == "principal_task_cap":
		return code, "Not filed: the Slack App has the most tasks open it may; press Confirm again once one ends.", true
	case slices.Contains([]string{"link_unverified", "ledger_unavailable", "tasks_unavailable", "intake_failed", "meter_unpriced"}, code):
		return code, "Not filed: the factory could not check this just now; press Confirm again.", true
	}
	return code, "Not filed: " + shown(refusal), false
}
