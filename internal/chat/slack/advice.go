// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Smana/maku/internal/chat"
)

// Action IDs for recommendations Stage 3 DM interactions (adapter-local, never forwarded to
// /api/chat/*; verified by /api/chat/verify under Events API before dispatch).
const (
	actionAdviceOffCourse    = "advice_answer_off_course"
	actionAdviceNotDone      = "advice_answer_not_done"
	actionAdviceHardToReview = "advice_answer_hard_to_review"
	actionAdviceOther        = "advice_answer_other"
	actionAdviceFine         = "advice_answer_fine"
	actionAdviceClose        = "advice_answer_close"
	actionAdviceTipKeep      = "advice_tip_keep"
	actionAdviceTipDismiss   = "advice_tip_dismiss"
)

type adviceAnswerButton struct {
	actionID string
	answer   string
	label    string
}

var adviceAnswerButtons = []adviceAnswerButton{
	{actionID: actionAdviceOffCourse, answer: "off_course", label: "Off course"},
	{actionID: actionAdviceNotDone, answer: "not_done", label: "Not really done"},
	{actionID: actionAdviceHardToReview, answer: "hard_to_review", label: "Hard to review"},
	{actionID: actionAdviceOther, answer: "other", label: "Something else"},
	{actionID: actionAdviceFine, answer: "fine", label: "Nothing was wrong"},
	{actionID: actionAdviceClose, answer: "closed", label: "Close"},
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

func adviceWhyLine(why string) string {
	switch why {
	case "closed":
		return "The pull request was closed without merging."
	case "reverted":
		return "The change was reverted."
	case "handed_back":
		return "The task was handed back unfinished."
	case "changes_asked":
		return "A person asked for changes on the pull request."
	case "human_commits":
		return "A person pushed commits before the merge."
	case "steered":
		return "People stepped in during the run."
	default:
		return "Someone had to redo work on this task."
	}
}

func adviceQuestionMessage(room, repo, why, roomsURL string) (string, json.RawMessage) {
	head := adviceWhyLine(why)
	if repo != "" {
		head = fmt.Sprintf("*%s*: %s", slackText(repo), head)
	}
	if roomsURL != "" {
		url := strings.TrimSuffix(roomsURL, "/") + "/r/" + room
		head += fmt.Sprintf(" (<%s|Room %s>)", url, room)
	}
	prompt := head + "\nWhat went wrong?"
	row1 := make([]kitButton, 0, 4)
	row2 := make([]kitButton, 0, 2)
	for i, b := range adviceAnswerButtons {
		btn := kitButton{
			Type:     "button",
			Text:     &kitText{Type: "plain_text", Text: b.label},
			ActionID: b.actionID,
			Value:    adviceAnswerValue(room, b.answer),
		}
		if i < 4 {
			row1 = append(row1, btn)
		} else {
			row2 = append(row2, btn)
		}
	}
	blocks := []kitBlock{
		{Type: "section", Text: &kitText{Type: "mrkdwn", Text: prompt}},
		{Type: "actions", BlockID: "maku_advice_answers", Elements: row1},
		{Type: "actions", BlockID: "maku_advice_dismiss", Elements: row2},
	}
	raw, _ := json.Marshal(blocks)
	return prompt, raw
}

func adviceTipMessage(room string, tip *chat.AdviceTip, roomsURL string) (string, json.RawMessage) {
	text := slackText(tip.Line)
	if roomsURL != "" {
		url := strings.TrimSuffix(roomsURL, "/") + "/r/" + room
		text += fmt.Sprintf(" (<%s|Room %s>)", url, room)
	}
	blocks := []kitBlock{
		{Type: "section", Text: &kitText{Type: "mrkdwn", Text: text}},
		{
			Type:    "actions",
			BlockID: "maku_advice_tip",
			Elements: []kitButton{
				{
					Type:     "button",
					Text:     &kitText{Type: "plain_text", Text: "Add to my next task"},
					ActionID: actionAdviceTipKeep,
					Value:    adviceTipValue("kept", room, tip.Entry, tip.Repository),
					Style:    chat.StylePrimary,
				},
				{
					Type:     "button",
					Text:     &kitText{Type: "plain_text", Text: "Dismiss"},
					ActionID: actionAdviceTipDismiss,
					Value:    adviceTipValue("dismissed", room, tip.Entry, tip.Repository),
				},
			},
		},
	}
	raw, _ := json.Marshal(blocks)
	return text, raw
}

func adviceInertMessage(text string) (string, json.RawMessage) {
	blocks := []kitBlock{
		{Type: "section", Text: &kitText{Type: "mrkdwn", Text: text}},
	}
	raw, _ := json.Marshal(blocks)
	return text, raw
}

// maybeSendAdviceDM checks GET /api/rooms/{id}/advice for the task's Slack starter when a
// non-routine room ends. If ask == true, it sends a private DM to that user alone — never to a
// channel and never to teammates — deduplicated per (room, user).
func (a *App) maybeSendAdviceDM(ctx context.Context, room string, th Thread) {
	if a.Broker == nil || a.Slack == nil {
		return
	}
	user := th.Author
	if !userRE.MatchString(user) {
		user = th.Filer
	}
	if !userRE.MatchString(user) {
		return
	}
	dedupKey := room + "\x00" + user
	if !a.adviceAsked.add(dedupKey) {
		return
	}
	adv, err := a.Broker.RoomAdvice(ctx, room, user)
	if err != nil {
		a.adviceAsked.forget(dedupKey)
		a.log().Warn("room advice fetch failed", "room", room, "err", err)
		return
	}
	if !adv.Ask {
		a.adviceAsked.forget(dedupKey)
		return
	}
	text, blocks := adviceQuestionMessage(room, th.Repository, adv.Why, a.RoomsURL)
	// Always post directly to user (DM), never to th.Channel or any teammate.
	if _, err := a.Slack.PostCard(ctx, user, "", text, blocks, nil); err != nil {
		a.adviceAsked.forget(dedupKey)
		a.log().Warn("advice DM post failed", "room", room, "err", err)
	}
}

// adviceAction handles DM button clicks for the recommendations question and offered tip.
func (a *App) adviceAction(ctx context.Context, in interaction) string {
	// Recommendations buttons live exclusively in private DMs.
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
	res, err := a.Broker.AnswerRoomAdvice(ctx, room, in.User, answer)
	if err != nil {
		a.log().Warn("advice answer failed", "room", room, "err", err)
		return "error"
	}
	var text string
	var blocks json.RawMessage
	switch {
	case res.Tip != nil:
		text, blocks = adviceTipMessage(room, res.Tip, a.RoomsURL)
	case answer == "closed":
		text, blocks = adviceInertMessage("Dismissed.")
	case answer == "fine":
		text, blocks = adviceInertMessage("Got it — nothing was wrong.")
	default:
		text, blocks = adviceInertMessage("Noted.")
	}
	if err := a.Slack.Update(ctx, in.Channel, in.MessageTS, text, blocks); err != nil {
		a.log().Warn("advice DM update failed", "room", room, "err", err)
		return "error"
	}
	return "ok"
}

func (a *App) handleAdviceTip(ctx context.Context, in interaction, room, repo, entry, act string) string {
	err := a.Broker.ActOnAdviceTip(ctx, in.User, chat.AdviceTipAction{
		Repository: repo,
		Entry:      entry,
		Act:        act,
		Room:       room,
	})
	if err != nil {
		a.log().Warn("advice tip action failed", "room", room, "entry", entry, "act", act, "err", err)
		return "error"
	}
	var line string
	if act == "kept" {
		line = fmt.Sprintf("Saved — this tip will show before your next task on *%s*.", slackText(repo))
	} else {
		line = fmt.Sprintf("Dismissed — this tip won't be suggested again for *%s*.", slackText(repo))
	}
	text, blocks := adviceInertMessage(line)
	if err := a.Slack.Update(ctx, in.Channel, in.MessageTS, text, blocks); err != nil {
		a.log().Warn("advice tip DM update failed", "room", room, "err", err)
		return "error"
	}
	return "ok"
}
