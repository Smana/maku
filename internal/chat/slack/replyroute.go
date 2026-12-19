// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/summary"
)

const (
	// manyRoomsLine refuses a write or a capture in a thread that follows more than one task (R14).
	manyRoomsLine  = "This thread follows more than one task, so I won't guess which one you mean. Do it on the room page: "
	homeUnreadLine = "Your rooms could not be read just now; try again in a minute."
)

// filedReply answers one explicit @maku mention in a filed channel thread or a reply in a filed DM
// thread (CD25, Phase 3, D7, D10, D12). chat.ReadPhrase and chat.RouteReply decide (R1) from the
// message and the thread's facts: how many rooms it hosts (its markers, the latest being the room
// it answers for), the act switches where it was said and, only when the decision depends on it,
// the latest room's pause. Tier-1 classification is retired (D7), and any linked teammate may act
// in the thread with unified GitHub standing enforced by the broker/factory (D2, D10). Live
// mid-run steering (`steer now …`) stays on the OIDC room page (D12). No reply acts by itself; the
// most one earns is a Confirm.
func (a *App) filedReply(ctx context.Context, ev slackEvent, ch Channel, isDM bool, msgs []Message) string {
	reply := slackDecode(ev.Text)
	if arg, ok := parseProjectCommand(reply); ok {
		return a.answerProject(ctx, ev, ch, isDM, ev.ThreadTS, arg)
	}
	rooms := a.threadRooms(msgs)
	room := ""
	if n := len(rooms); n > 0 {
		room = rooms[n-1]
	}
	th := Thread{Channel: ev.Channel, TS: ev.ThreadTS}
	if !roomRE.MatchString(room) { // no marker names a room, or one this App could not have minted
		a.answerCount(ctx, QuestionUnknown)
		return a.threadLine(ctx, th, unknownRoomLine)
	}
	if isSteerNowPhrase(reply) {
		return a.tellSpeaker(ctx, ev, a.steerNowLine(room))
	}
	p := chat.ReadPhrase(reply)
	a.answerCount(ctx, Question(p.Intent))
	f := chat.ThreadFacts{
		Rooms: len(rooms),
		Acts:  func(i intent.Intent) bool { return a.channelActsOn(ev.Channel, actGate(string(i))) },
	}
	if chat.NeedsPause(p, f) {
		tv, ok := a.taskView(ctx, room)
		if !ok { // a pause that cannot be read is neither guessed at nor taken as none
			return a.threadLine(ctx, th, actUnavailableLine)
		}
		f.Pause = pauseOf(tv.Summary())
	}
	d := chat.RouteReply(p, f)
	return a.routed(ctx, ev, th, room, d, msgs)
}

// routed does what d names for ev in th, room being the thread's latest.
func (a *App) routed(ctx context.Context, ev slackEvent, th Thread, room string, d chat.Decision, msgs []Message) string {
	switch d.Route {
	case chat.RouteAnswer:
		return a.threadLine(ctx, th, a.answer(ctx, ev, room, Question(d.Intent)))
	case chat.RouteConfirm:
		return a.confirmIntent(ctx, th, room, ev.User, d, msgs)
	case chat.RouteManyRooms:
		return a.tellSpeaker(ctx, ev, manyRoomsLine+a.roomLink(room))
	case chat.RouteNotEnabled:
		return a.threadLine(ctx, th, actDisabledLine(string(d.Intent)))
	case chat.RouteNotPaused:
		return a.threadLine(ctx, th, notPausedLine(d.Intent))
	}
	// RouteUnknown: the line that says what the thread understands.
	return a.threadLine(ctx, th, a.answer(ctx, ev, room, QuestionUnknown))
}

// confirmIntent draws d's Confirm for user: stop and retry through actConfirm, an answer through
// answerConfirm, every loop act through loopConfirm, whose refusals the thread is told.
func (a *App) confirmIntent(ctx context.Context, th Thread, room, user string, d chat.Decision, msgs []Message) string {
	switch d.Intent {
	case intent.Stop, intent.Retry, intent.RetryDeeper:
		return a.actConfirm(ctx, th, string(d.Intent), room, user)
	case intent.Answer:
		return a.answerConfirm(ctx, th, room, user, d.Text)
	}
	var out string
	if d.Intent == intent.SteerEdit {
		out = a.steerEditConfirm(ctx, th, room, user, d.Text, msgs)
	} else {
		out = a.loopConfirm(ctx, th, string(d.Intent), room, user, d.Text)
	}
	switch out {
	case "not_enabled":
		return a.threadLine(ctx, th, actDisabledLine(string(d.Intent)))
	case "unavailable":
		a.threadLine(ctx, th, actUnavailableLine)
		return "error"
	case "restricted":
		a.threadLine(ctx, th, actPrivateLine)
		return "refused"
	}
	return out
}

// notPausedLine says the task is not waiting on i's decision.
func notPausedLine(i intent.Intent) string {
	switch i {
	case intent.SplitAccept, intent.SplitDecline:
		return actNoSplitLine
	case intent.Answer:
		return actNoQuestionLine
	}
	return actNoPlanLine
}

// pauseOf is the pause sum's task waits in, as chat.ThreadFacts names it: the plan's review and the
// proposed split as the factory reports them, and an open question to the author as the question
// line reads it (hasOpenQuestion).
func pauseOf(sum summary.Summary) string {
	switch {
	case intent.PlanApprove.InPause(sum.Status.Phase, sum.Status.ReasonCode):
		return chat.PausePlanReview
	case intent.SplitAccept.InPause(sum.Status.Phase, sum.Status.ReasonCode):
		return chat.PauseSplitProposed
	case hasOpenQuestion(sum):
		return chat.PauseNeedsAuthor
	}
	return ""
}

// threadRooms is every room the App's markers in msgs name, each once, ordered by its latest marker:
// the last is the room the thread answers for (threadRoom's).
func (a *App) threadRooms(msgs []Message) []string {
	var rooms []string
	for i := range msgs {
		m := &msgs[i]
		if m.User == "" || m.User != a.BotUserID || m.Metadata == nil {
			continue
		}
		if mark, ok := m.Metadata.markerPayload(); ok && roomRE.MatchString(mark.Room) {
			rooms = append(slices.DeleteFunc(rooms, func(r string) bool { return r == mark.Room }), mark.Room)
		}
	}
	return rooms
}

// threadLine posts line in th's thread.
func (a *App) threadLine(ctx context.Context, th Thread, line string) string {
	if _, err := a.Slack.Post(ctx, th.Channel, th.TS, line, nil); err != nil {
		a.log().Warn("slack post failed", "channel", th.Channel, "err", err)
		return "error"
	}
	return "answered"
}

// tellSpeaker answers ev's speaker alone, in the thread, as an ephemeral.
func (a *App) tellSpeaker(ctx context.Context, ev slackEvent, line string) string {
	if err := a.Slack.PostEphemeral(ctx, ev.Channel, ev.User, ev.ThreadTS, line); err != nil {
		a.log().Warn("slack ephemeral post failed", "channel", ev.Channel, "err", err)
		return "error"
	}
	return "refused"
}

// topLevelCommand reads a top-level message (a mention, its mention stripped, or a DM) as one of
// chat.TopLevel's commands. Inside a thread, a phrase that is also the thread's own question
// (`status`, `needs me`, `what needs me`) is the thread's, never `my tasks` or `inbox`.
func topLevelCommand(ev slackEvent, text string) (chat.Command, bool) {
	c, ok := chat.TopLevel(text)
	if ok && ev.ThreadTS != "" && ev.ThreadTS != ev.TS {
		if i := chat.ReadPhrase(text).Intent; i == intent.Status || i == intent.Needs {
			return "", false
		}
	}
	return c, ok
}

// topLevel answers a top-level command without a model (R12): link and unlink as before; help, inbox
// and my tasks inline in a DM, and through whisper (the user's DM) from a channel mention, since they
// name the user's rooms across the workspace.
func (a *App) topLevel(ctx context.Context, ev slackEvent, thread string, c chat.Command, inline bool) string {
	switch c {
	case chat.CmdLink:
		return a.link(ctx, ev, thread)
	case chat.CmdUnlink:
		return a.unlink(ctx, ev, thread)
	}
	text, outcome := a.commandText(ctx, ev.User, c)
	if inline {
		if out := a.threadLine(ctx, Thread{Channel: ev.Channel, TS: thread}, text); out == "error" {
			return out
		}
		return outcome
	}
	return a.whisper(ctx, ev, thread, text, outcome)
}

// commandText is c's answer for user, read from the broker's Home when c needs it.
func (a *App) commandText(ctx context.Context, user string, c chat.Command) (string, string) {
	var home chat.Home
	if c.NeedsHome() {
		h, err := a.Broker.Home(ctx, a.TeamID, user)
		if err != nil {
			a.log().Warn("chat home read failed", "err", err)
			return homeUnreadLine, "error"
		}
		home = h
	}
	text := commandReply(chat.Respond(c, home))
	if c == chat.CmdHelp {
		if u, err := url.Parse(a.RoomsURL); err == nil {
			if link := brokerLink(a.RoomsURL, u.Host); link != "" {
				text += "\nRoom UI: " + link
			}
		}
	}
	return text, "answered"
}

// commandReply renders r: its fixed text and footer as written, each item's untrusted text inert
// (answerText), its Room UI URL only when the broker built an https one, and the Slack thread it is
// followed in (the channel alone when no thread is named).
func commandReply(r chat.Reply) string {
	lines := []string{r.Text}
	for _, it := range r.Items {
		line := "• " + answerText(it.Text)
		thread := homeThreadURL(it.Channel, it.Thread)
		if thread == "" && channelRE.MatchString(it.Channel) && !isDM(it.Channel) {
			line += " in <#" + it.Channel + ">"
		}
		var links []string
		if link := brokerLink(it.URL, "open"); link != "" {
			links = append(links, link)
		}
		if thread != "" {
			links = append(links, "<"+thread+"|thread>")
		}
		if len(links) > 0 {
			line += ": " + strings.Join(links, " | ")
		}
		lines = append(lines, line)
	}
	if r.Footer != "" {
		lines = append(lines, r.Footer)
	}
	return strings.Join(lines, "\n")
}
