// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/chat"
)

// The action ids of the question sent by private message, and of its tip (adapter-local, never forwarded
// to /api/chat/*; verified by /api/chat/verify under Events API before dispatch).
const (
	actionAdviceOffCourse    = "advice_answer_off_course"
	actionAdviceNotDone      = "advice_answer_not_done"
	actionAdviceHardToReview = "advice_answer_hard_to_review"
	actionAdviceOther        = "advice_answer_other"
	actionAdviceFine         = "advice_answer_fine"
	actionAdviceClose        = "advice_answer_close"
	actionAdviceStop         = "advice_stop"
	actionAdviceTipKeep      = "advice_tip_keep"
	actionAdviceTipDismiss   = "advice_tip_dismiss"
)

// adviceStop is Stop asking's value: it turns the question off, and is no answer about the task.
const adviceStop = "stop"

// adviceNotSaved is what a press that failed says: the web page's words.
const adviceNotSaved = "That was not saved. Try again."

// adviceSavedNoUpdate tells the person when the broker saved their press but Slack failed to replace the card.
const adviceSavedNoUpdate = "Saved, though Slack could not update this message."

type adviceAnswerButton struct {
	actionID string
	answer   string
	label    string
}

// adviceAnswerButtons is the web page's answers (web/src/advice.ts), in its order, then the two that
// answer nothing.
var adviceAnswerButtons = []adviceAnswerButton{
	{actionID: actionAdviceOffCourse, answer: "off_course", label: "Off course"},
	{actionID: actionAdviceNotDone, answer: "not_done", label: "Not really done"},
	{actionID: actionAdviceHardToReview, answer: "hard_to_review", label: "Hard to review"},
	{actionID: actionAdviceOther, answer: "other", label: "Something else"},
	{actionID: actionAdviceFine, answer: "fine", label: "Nothing"},
	{actionID: actionAdviceClose, answer: "closed", label: "Close"},
	{actionID: actionAdviceStop, answer: adviceStop, label: "Stop asking"},
}

// adviceWhy is the web page's sentence for each signal behind the question.
var adviceWhy = map[string]string{
	"closed":        "The pull request was closed without merging.",
	"reverted":      "The change was reverted.",
	"handed_back":   "Maku handed this back unfinished.",
	"changes_asked": "Someone asked for changes.",
	"human_commits": "Someone pushed commits to the pull request.",
	"steered":       "People stepped in during a run.",
}

func adviceAnswerForAction(actionID string) (string, bool) {
	for _, b := range adviceAnswerButtons {
		if b.actionID == actionID {
			return b.answer, true
		}
	}
	return "", false
}

func isAdviceAction(actionID string) bool {
	if actionID == actionAdviceTipKeep || actionID == actionAdviceTipDismiss {
		return true
	}
	_, ok := adviceAnswerForAction(actionID)
	return ok
}

func adviceAnswerValue(room, answer string) string {
	return pressVersion + "|advice|" + room + "|" + answer
}

func parseAdviceAnswerValue(v string) (room, answer string, ok bool) {
	parts := strings.Split(v, "|")
	if len(parts) != 4 || parts[0] != pressVersion || parts[1] != "advice" || !roomRE.MatchString(parts[2]) {
		return "", "", false
	}
	for _, b := range adviceAnswerButtons {
		if b.answer == parts[3] {
			return parts[2], parts[3], true
		}
	}
	return "", "", false
}

func adviceTipValue(act, room, entry, repo string) string {
	return pressVersion + "|advice_tip|" + act + "|" + room + "|" + entry + "|" + repo
}

func parseAdviceTipValue(v string) (act, room, entry, repo string, ok bool) {
	parts := strings.Split(v, "|")
	if len(parts) != 6 || parts[0] != pressVersion || parts[1] != "advice_tip" {
		return "", "", "", "", false
	}
	act, room, entry, repo = parts[2], parts[3], parts[4], parts[5]
	if (act != "kept" && act != "dismissed") || !roomRE.MatchString(room) || entry == "" || len(entry) > 40 || !repoRE.MatchString(repo) {
		return "", "", "", "", false
	}
	return act, room, entry, repo, true
}

func openInMaku(roomsURL, room string) string {
	if roomsURL == "" {
		return ""
	}
	return "<" + strings.TrimSuffix(roomsURL, "/") + "/r/" + room + "|Open in Maku>"
}

func safeSourceLink(source string) string {
	if !strings.HasPrefix(source, "https://") || strings.ContainsAny(source, "|>< \t\r\n") {
		return ""
	}
	return "<" + slackText(source) + "|Source>"
}

func adviceButton(b adviceAnswerButton, value string) kitButton {
	return kitButton{Type: "button", Text: &kitText{Type: "plain_text", Text: b.label}, ActionID: b.actionID, Value: value}
}

func adviceQuestionMessage(room, repo, why, roomsURL string) (string, json.RawMessage) {
	whyLine := adviceWhy[why]
	var head string
	switch {
	case repo != "" && whyLine != "":
		head = fmt.Sprintf("*%s*: %s", slackText(repo), whyLine)
	case repo != "":
		head = fmt.Sprintf("*%s*", slackText(repo))
	default:
		head = whyLine
	}
	var parts []string
	if head != "" {
		parts = append(parts, head)
	}
	if open := openInMaku(roomsURL, room); open != "" {
		parts = append(parts, open)
	}
	text := "What went wrong?"
	if len(parts) > 0 {
		text = strings.Join(parts, " ") + "\nWhat went wrong?"
	}
	var answers, others []kitButton
	for _, b := range adviceAnswerButtons {
		row := &answers
		if b.answer == "closed" || b.answer == adviceStop {
			row = &others
		}
		*row = append(*row, adviceButton(b, adviceAnswerValue(room, b.answer)))
	}
	raw, _ := json.Marshal([]any{
		kitBlock{Type: "section", Text: &kitText{Type: "mrkdwn", Text: text}},
		kitBlock{Type: "actions", BlockID: "maku_advice_answers", Elements: answers},
		kitBlock{Type: "actions", BlockID: "maku_advice_dismiss", Elements: others},
		cardBlock{Type: "context", Elements: []any{cardText{Type: cardMrkdwn, Text: "Maku asks at most once a day. Nobody else sees your answer."}}},
	})
	return text, raw
}

func adviceTipMessage(room string, tip *chat.AdviceTip, roomsURL string) (string, json.RawMessage) {
	text := slackText(tip.Line)
	if tip.Repository != "" {
		text = fmt.Sprintf("*%s*: %s", slackText(tip.Repository), text)
	}
	var links []string
	if src := safeSourceLink(tip.Source); src != "" {
		links = append(links, src)
	}
	if open := openInMaku(roomsURL, room); open != "" {
		links = append(links, open)
	}
	if len(links) > 0 {
		text += " " + strings.Join(links, " · ")
	}
	keep := adviceButton(adviceAnswerButton{actionID: actionAdviceTipKeep, label: "Add to my next task"}, adviceTipValue("kept", room, tip.Entry, tip.Repository))
	keep.Style = chat.StylePrimary
	dismiss := adviceButton(adviceAnswerButton{actionID: actionAdviceTipDismiss, label: "Dismiss"}, adviceTipValue("dismissed", room, tip.Entry, tip.Repository))
	raw, _ := json.Marshal([]kitBlock{
		{Type: "section", Text: &kitText{Type: "mrkdwn", Text: text}},
		{Type: "actions", BlockID: "maku_advice_tip", Elements: []kitButton{keep, dismiss}},
	})
	return text, raw
}

func adviceInertMessage(text string) (string, json.RawMessage) {
	blocks := []kitBlock{
		{Type: "section", Text: &kitText{Type: "mrkdwn", Text: text}},
	}
	raw, _ := json.Marshal(blocks)
	return text, raw
}

// maybeSendAdviceDM asks a finished task's Slack starter what went wrong, as a private message to them
// alone, when the broker says it is their one message of the day. The broker keeps count: a delivery Slack
// or the broker repeats, and a restart of the App, send nothing twice.
func (a *App) maybeSendAdviceDM(ctx context.Context, room string, th Thread) {
	if a.Broker == nil || a.Slack == nil {
		return
	}
	user := th.actorFor("needs_author") // who asked for the task; nobody in the thread of one started outside Slack
	if user == "" {
		return
	}
	adv, err := a.Broker.ClaimAdviceDM(ctx, room, user)
	if err != nil {
		a.log().Warn("advice message claim failed", "room", room, "err", err)
		return
	}
	if !adv.Ask {
		return
	}
	text, blocks := adviceQuestionMessage(room, th.Repository, adv.Why, a.RoomsURL)
	if _, err := a.Slack.PostCard(ctx, user, "", text, blocks, nil); err != nil {
		a.log().Warn("advice message post failed", "room", room, "err", err)
	}
}

// adviceAction is a press on the question or its tip.
func (a *App) adviceAction(ctx context.Context, in interaction) string {
	// The question and its tip are sent to one person's DM only.
	if !isDM(in.Channel) {
		return "ignored"
	}
	if expectedAnswer, isAnswer := adviceAnswerForAction(in.ActionID); isAnswer {
		room, answer, ok := parseAdviceAnswerValue(in.Value)
		if !ok || answer != expectedAnswer {
			return "ignored"
		}
		key := "adv|" + room + "/" + in.User + "/" + in.ActionID + "/" + in.ActionTS
		if !a.events.add(key) {
			return "duplicate"
		}
		if !a.enqueueFor(in, func() {
			hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handleTimeout)
			defer cancel()
			a.count(hctx, "interactions", a.handleAdviceAnswer(hctx, in, room, answer))
		}) {
			a.events.forget(key)
			return "busy"
		}
		return "queued"
	}

	act, room, entry, repo, ok := parseAdviceTipValue(in.Value)
	if !ok || (in.ActionID == actionAdviceTipKeep && act != "kept") || (in.ActionID == actionAdviceTipDismiss && act != "dismissed") {
		return "ignored"
	}
	key := "advtip|" + room + "/" + entry + "/" + in.User + "/" + in.ActionID + "/" + in.ActionTS
	if !a.events.add(key) {
		return "duplicate"
	}
	if !a.enqueueFor(in, func() {
		hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handleTimeout)
		defer cancel()
		a.count(hctx, "interactions", a.handleAdviceTip(hctx, in, room, repo, entry, act))
	}) {
		a.events.forget(key)
		return "busy"
	}
	return "queued"
}

func (a *App) handleAdviceAnswer(ctx context.Context, in interaction, room, answer string) string {
	var res chat.RoomAdvice
	var err error
	if answer == adviceStop {
		err = a.Broker.StopAdvice(ctx, in.User)
	} else {
		res, err = a.Broker.AnswerRoomAdvice(ctx, room, in.User, answer)
	}
	if err != nil {
		return a.adviceFailed(ctx, in, room, err)
	}
	text, blocks := adviceInertMessage("Noted.")
	switch {
	case answer == adviceStop:
		text, blocks = adviceInertMessage(fmt.Sprintf("Maku will not ask you again. To change that, open <%s/system|System> in Maku.", strings.TrimSuffix(a.RoomsURL, "/")))
	case res.Tip != nil:
		text, blocks = adviceTipMessage(room, res.Tip, a.RoomsURL)
	case answer == "closed":
		text, blocks = adviceInertMessage("Closed.")
	}
	return a.adviceDone(ctx, in, room, text, blocks)
}

func (a *App) handleAdviceTip(ctx context.Context, in interaction, room, repo, entry, act string) string {
	if err := a.Broker.ActOnAdviceTip(ctx, in.User, chat.AdviceTipAction{Repository: repo, Entry: entry, Act: act, Room: room}); err != nil {
		return a.adviceFailed(ctx, in, room, err)
	}
	line := "It will be in your next request on *%s*."
	if act == "dismissed" {
		line = "Dismissed for 90 days on *%s*."
	}
	text, blocks := adviceInertMessage(fmt.Sprintf(line, slackText(repo)))
	return a.adviceDone(ctx, in, room, text, blocks)
}

// adviceDone replaces the message a press was on with what came of it. If Slack fails to update
// the message after the broker already saved the press, post a brief ephemeral notice so the
// buttons do not silently appear stuck.
func (a *App) adviceDone(ctx context.Context, in interaction, room, text string, blocks json.RawMessage) string {
	if err := a.Slack.Update(ctx, in.Channel, in.MessageTS, text, blocks); err != nil {
		a.log().Warn("advice message update failed", "room", room, "err", err)
		if eerr := a.Slack.PostEphemeral(ctx, in.Channel, in.User, "", adviceSavedNoUpdate); eerr != nil {
			a.log().Warn("slack ephemeral post failed", "channel", in.Channel, "err", eerr)
		}
		return "error"
	}
	return "ok"
}

// adviceFailed leaves the message as it was, buttons included, and tells the person their press was lost.
func (a *App) adviceFailed(ctx context.Context, in interaction, room string, err error) string {
	a.log().Warn("advice press failed", "room", room, "action", in.ActionID, "err", err)
	if err := a.Slack.PostEphemeral(ctx, in.Channel, in.User, "", adviceNotSaved); err != nil {
		a.log().Warn("slack ephemeral post failed", "channel", in.Channel, "err", err)
	}
	return "error"
}
