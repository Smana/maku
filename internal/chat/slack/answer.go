// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/webhook"
)

const (
	actConfirmAnswerLabel    = "Confirm"
	actAnswerHead            = "I understood: answer"
	actAnswerDisabledLine    = "Answering a task's question from Slack is not turned on in this channel. Edit the issue's `## Decisions` section on GitHub."
	actAnsweredRestartedLine = "Answered. The task starts again with your answer."
	actAnsweredLine          = "Answered. A maintainer must restart the task."
	actAnswerNotAllowedLine  = "Only the issue's author or a maintainer of this repository can answer a question."
	actNoQuestionLine        = "This task has no open question."
)

// reasonChildDropped is the wait of a split about a part it lost.
const reasonChildDropped = "child_dropped"

// asksAboutLost reports a wait about a lost issue, one the task waited for or a part of its split: a retry goes
// on without it, or the task is dropped.
func asksAboutLost(reason string) bool {
	return reason == "dependency_dropped" || reason == reasonChildDropped
}

// waitingLine renders a room.waiting_for_human thread line under the needs_you class (G6):
// mentions the one actor who can act (when recorded), states what is asked and the recommended
// action, and names what happens if nothing is done.
func waitingLine(e webhook.Event, sum summary.Summary, th Thread, roomsURL, stop string) string {
	reason := webhook.Clip("reason", e.Reason)
	if reason == "" || reason == "other" {
		reason = sum.Status.ReasonCode
	}
	if q := questionForWait(e, sum); q != "" {
		return mentionPrefix(th.actorFor("needs_author")) + "The scoper asks: " + q + ". Reply to answer. " + needsYouDefault(e, sum, stop)
	}
	url := strings.TrimSuffix(roomsURL, "/") + "/r/" + e.Room
	if w := sum.Status.WaitsFor; w != nil && asksAboutLost(reason) {
		lost, retry := summary.AskWords(reason, &w.WaitsForFact)
		return mentionPrefix(th.actorFor(reason)) + "Needs you: " + summary.LostWords(&w.WaitsForFact) + "; " + lost + ". " + strings.ToUpper(retry[:1]) + retry[1:] +
			" (`/factory retry` on the issue), or drop " + summary.DropWords(&w.WaitsForFact) + " on the room page, " + url + ". " + needsYouDefault(e, sum, stop)
	}
	head := "Needs you (" + webhook.Clip("reason", e.Reason) + ")"
	if gp := gatePart(sum); gp != "" {
		head += " · " + gp
	}
	return mentionPrefix(th.actorFor(reason)) + head + ": answer it on the room page, " + url + ". Nothing posted here reaches the run. " + needsYouDefault(e, sum, stop)
}

// questionForWait returns the broker's clipped question text when the wait is a scoper question, or
// "" when none is available. It reads only the summary's question field, never the webhook's raw
// fields or agent notes.
func questionForWait(e webhook.Event, sum summary.Summary) string {
	if webhook.Clip("reason", e.Reason) != "needs_author" && sum.Status.ReasonCode != "needs_author" && !hasOpenQuestion(sum) {
		return ""
	}
	return answerText(sum.Status.Question)
}

func hasOpenQuestion(sum summary.Summary) bool {
	if strings.TrimSpace(sum.Status.Question) != "" {
		return true
	}
	if sum.Status.Phase == "Escalated" && (sum.Status.ReasonCode == "needs_author" || strings.Contains(sum.Status.Reason, "author")) {
		return true
	}
	return slices.ContainsFunc(sum.NeedsYou, func(n summary.Need) bool {
		return n.Kind == summary.NeedQuestion
	})
}

// answerConfirm posts a ten-minute confirmation showing the reply author's exact words with Confirm
// and Cancel buttons. Only the reply's author may press Confirm or Cancel (SI5). words are the
// answer as chat.Bound bound it (R15): one line, at most chat.MaxAnswerText bytes.
func (a *App) answerConfirm(ctx context.Context, th Thread, room, user, words string) string {
	if !roomRE.MatchString(room) || !userRE.MatchString(user) || words == "" || words != chat.Bound(intent.Answer, words) {
		return "ignored"
	}
	return a.postActConfirm(ctx, th, actAnswer, room, user, actAnswerHead, words, actConfirmAnswerLabel, chat.StylePrimary)
}
