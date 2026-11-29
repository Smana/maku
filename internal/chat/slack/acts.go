// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/webhook"
)

const (
	actStop        = "stop"
	actRetry       = "retry"
	actRetryDeeper = "retry_deeper"
	actAnswer      = "answer"

	actStopPrompt         = "<@%s>: stop task #%d? Its run ends now and the pull request stays open."
	actStopPromptNoIssue  = "<@%s>: stop this task? Its run ends now and the pull request stays open."
	actRetryPrompt        = "<@%s>: retry task #%d? It runs again from where it stopped."
	actRetryPromptNoIssue = "<@%s>: retry this task? It runs again from where it stopped."

	actConfirmStopLabel        = "Stop the task"
	actConfirmRetryLabel       = "Retry the task"
	actConfirmRetryDeeperLabel = "Run again deeper"
	actCancelLabel             = "Cancel"
	actLineStopLabel           = "Stop"
	actLineRetryLabel          = "Retry"
	actLineRetryDeeperLabel    = "Run again deeper"

	actOnlyPresserLine   = "Only <@%s> confirms this."
	actExpiredLine       = "This confirmation expired."
	actCancelledLine     = "Cancelled by <@%s>."
	actGoneLine          = "This confirmation is no longer active."
	actUnreadableLine    = "Slack could not be read just now; press the button again."
	actStopDisabledLine  = "Stopping a task from Slack is not turned on in this channel. Apply the `factory/stop` label on the issue."
	actRetryDisabledLine = "Retrying a task from Slack is not turned on in this channel. Comment `/factory retry` on the issue."

	actStoppedLine            = "Stopped."
	actRetriedLine            = "Retried."
	actSteppedUpLine          = "Stepped up and queued."
	actNoDeeperLine           = "This task has no deeper workflow to step up to."
	actTaskCapHoldsLine       = "The task's cap leaves less than a whole run, so a retry would only stop again: raise the cap on a new task."
	actDeeperOverCapLine      = "Stepping up costs more than the cost confirmed for this task. To run the deeper workflow, start the task again with it (New task, or `maku start --workflow <name>`), which confirms its higher cost."
	actStopNotMaintainerLine  = "Only a maintainer of this repository can stop a task."
	actRetryNotMaintainerLine = "Only a maintainer of this repository can retry a task."
	actNotRunningLine         = "This task is not running."
	actNotEscalatedLine       = "This task is not escalated."
	actNotLinkedLine          = "<@%s> is not linked to a GitHub account here. Mention me with `link`, then try again."
	actUnverifiedLine         = "The factory could not check your GitHub account just now; try again in a minute."
	actUnknownTaskLine        = "This task could not be found."
	actUnavailableLine        = "The factory could not be reached just now; try again in a minute."
	actTextChangedLine        = "This confirmation no longer matches what it showed; ask again."
	actTargetChangedLine      = "This confirmation no longer matches its task; ask again."
)

// deeperConfirm formats the confirmation line for a deeper retry, naming the target workflow and
// total ceiling in dollars (WR4).
func deeperConfirm(user string, issue int, workflow string, ceilingUSD float64) string {
	target := "this task"
	if issue > 0 {
		target = fmt.Sprintf("task #%d", issue)
	}
	if ceilingUSD > 0 {
		return fmt.Sprintf("<@%s>: run %s again under %s? It may spend up to $%.2f in all.", user, target, workflow, ceilingUSD)
	}
	return fmt.Sprintf("<@%s>: run %s again under %s?", user, target, workflow)
}

func actValue(action, room string) string {
	return pressVersion + "|act|" + action + "|" + room
}

func parseActValue(v string) (action, room string, ok bool) {
	parts := strings.Split(v, "|")
	if len(parts) != 4 || parts[0] != pressVersion || parts[1] != "act" ||
		(parts[2] != actStop && parts[2] != actRetry && parts[2] != actRetryDeeper && parts[2] != actAnswer) || !roomRE.MatchString(parts[3]) {
		return "", "", false
	}
	return parts[2], parts[3], true
}

// actLineBlocks attaches the Stop button to a waiting-for-human thread line when stop is turned on
// in ch, and the Retry and Run again deeper buttons to an escalated end line when retry is turned
// on in ch.
func actLineBlocks(e webhook.Event, ch Channel, line string, sums ...summary.Summary) json.RawMessage {
	var buttons []slackButton
	switch {
	case e.Type == "room.waiting_for_human" && ch.actsOn(actStop):
		buttons = []slackButton{{
			Type:     "button",
			Text:     &slackBlockText{Type: "plain_text", Text: actLineStopLabel},
			ActionID: actionActStop,
			Value:    actValue(actStop, e.Room),
		}}
	case e.Type == "room.ended" && isEscalatedEnd(e.State) && ch.actsOn(actRetry):
		buttons = []slackButton{{
			Type:     "button",
			Text:     &slackBlockText{Type: "plain_text", Text: actLineRetryLabel},
			ActionID: actionActRetry,
			Value:    actValue(actRetry, e.Room),
		}}
		alreadyStepped := len(sums) > 0 && sums[0].Status.Profile != nil &&
			(sums[0].Status.Profile.Source == "escalation" ||
				(sums[0].Status.Profile.StepUp != nil && (sums[0].Status.Profile.StepUp.Mode == "auto" || sums[0].Status.Profile.StepUp.Mode == "manual")))
		if !alreadyStepped {
			buttons = append(buttons, slackButton{
				Type:     "button",
				Text:     &slackBlockText{Type: "plain_text", Text: actLineRetryDeeperLabel},
				ActionID: actionActRetryDeeper,
				Value:    actValue(actRetryDeeper, e.Room),
			})
		}
	default:
		return nil
	}
	blocks := []slackBlock{
		sectionBlock(line),
		{
			Type:     "actions",
			Elements: buttons,
		},
	}
	raw, err := json.Marshal(blocks)
	if err != nil {
		return nil
	}
	return raw
}

func isEscalatedEnd(state string) bool {
	return webhook.Clip("state", state) == summary.StateFailed || state == "escalated"
}

// actAction deduplicates and enqueues a stop or retry button press or confirmation click.
func (a *App) actAction(ctx context.Context, in interaction) string {
	key := proposalDedupKey(in)
	if !a.events.add(key) {
		return "duplicate"
	}
	if !a.enqueueFor(in, func() {
		hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handleTimeout)
		defer cancel()
		a.count(hctx, "interactions", a.actPress(hctx, in))
	}) {
		a.events.forget(key)
		return "busy"
	}
	return "queued"
}

// actConfirm posts a ten-minute confirmation message in th named to user for stopping or retrying
// the task in room. One sponsored task read supplies the issue number when available, and no
// classifier call is made.
func (a *App) actConfirm(ctx context.Context, th Thread, action, room, user string) string {
	if (action != actStop && action != actRetry && action != actRetryDeeper) || !roomRE.MatchString(room) || !userRE.MatchString(user) {
		return "ignored"
	}
	sum := a.taskSummary(ctx, room)
	issue := 0
	if sum.Status.Issue != nil {
		issue = sum.Status.Issue.Number
	}

	var text, confirmLabel, style string
	switch action {
	case actStop:
		confirmLabel, style = actConfirmStopLabel, "danger"
		if issue > 0 {
			text = fmt.Sprintf(actStopPrompt, user, issue)
		} else {
			text = fmt.Sprintf(actStopPromptNoIssue, user)
		}
	case actRetryDeeper:
		confirmLabel, style = actConfirmRetryDeeperLabel, "primary"
		wf, ceilUSD := "a deeper workflow", 0.0
		if p := sum.Status.Profile; p != nil {
			if p.StepUp != nil && p.StepUp.To != "" {
				wf = p.StepUp.To
				ceilUSD = float64(p.StepUp.CeilingMicroUSD) / 1e6
			} else if p.StepUpCeilingMicroUSD > 0 {
				ceilUSD = float64(p.StepUpCeilingMicroUSD) / 1e6
			}
		}
		text = deeperConfirm(user, issue, wf, ceilUSD)
	default:
		confirmLabel, style = actConfirmRetryLabel, "primary"
		if issue > 0 {
			text = fmt.Sprintf(actRetryPrompt, user, issue)
		} else {
			text = fmt.Sprintf(actRetryPromptNoIssue, user)
		}
	}

	return a.postActConfirm(ctx, th, action, room, user, text, "", confirmLabel, style)
}

// actGrammar is the Confirm's grammar id for each act (R3: one id per kind, never factory_act_confirm).
var actGrammar = map[string]string{
	actStop:        chat.ActionConfirmStop,
	actRetry:       chat.ActionConfirmRetry,
	actRetryDeeper: chat.ActionConfirmRetryDeeper,
	actAnswer:      chat.ActionConfirmAnswer,
}

// postActConfirm posts the ten-minute Confirm card for action on room, for user, in th's thread
// (never ephemeral): head names the act, words — the answer's exact text, "" for stop and retry, whose
// routes carry no text — sit in the maku_text block and are bound by the Confirm's th. The Confirm's
// value is chat.ButtonValue's {room, th, by}; the Cancel is adapter-local and never forwarded.
func (a *App) postActConfirm(ctx context.Context, th Thread, action, room, user, head, words, confirmLabel, style string) string {
	card, err := chat.ConfirmCard(actGrammar[action], chat.ConfirmPayload{Room: room}, words, user)
	if err != nil {
		a.log().Error("act confirm value failed", "action", action, "err", err)
		return "error"
	}
	card.Text = head
	card.Buttons[0].Label, card.Buttons[0].Style = confirmLabel, style
	card.Buttons = append(card.Buttons, chat.Button{ActionID: actionActCancel, Label: actCancelLabel, Value: actValue(action, room)})
	blocks, err := cardBlocks(head, card)
	if err != nil {
		a.log().Error("act confirm blocks marshal failed", "err", err)
		return "error"
	}
	expires := a.now().UTC().Add(a.confirmTTL()).Format(time.RFC3339Nano)
	payload, err := metaPayload(ActPayload{
		Action:  action,
		Room:    room,
		Presser: user,
		Text:    words,
		Expires: expires,
	})
	if err != nil {
		a.log().Error("act confirm metadata marshal failed", "err", err)
		return "error"
	}
	text := head // the fallback a client without blocks, and a notification, shows
	if words != "" {
		text = fmt.Sprintf("%s %q", head, answerText(words))
	}
	if _, err := a.Slack.PostCard(ctx, th.Channel, th.TS, text, blocks, &Metadata{
		EventType:    actEventType,
		EventPayload: payload,
	}); err != nil {
		a.log().Warn("slack post act confirm failed", "channel", th.Channel, "room", room, "err", err)
		return "error"
	}
	return "proposed"
}

// actPress handles a button press on a thread line's Stop/Retry button or on a stop/retry
// confirmation's Confirm/Cancel buttons.
func (a *App) actPress(ctx context.Context, in interaction) string {
	if in.Proof != nil && chat.IsWriteAction(in.ActionID) {
		return a.actSigned(ctx, in)
	}
	unlock := a.edits.lock(in.Channel, in.MessageTS)
	defer unlock()

	msg, err := a.Slack.Message(ctx, in.Channel, in.MessageTS)
	if err != nil {
		a.log().Warn("slack message fetch failed", "channel", in.Channel, "ts", in.MessageTS, "err", err)
		return a.pressAnswer(ctx, in, "", actUnreadableLine, "error")
	}
	thread := msg.ThreadTS
	if thread == "" {
		thread = msg.TS
	}
	if msg.User == "" || msg.User != a.BotUserID {
		return a.pressAnswer(ctx, in, thread, actGoneLine, "refused")
	}

	switch in.ActionID {
	case actionActStop, actionActRetry, actionActRetryDeeper:
		action, room, ok := parseActValue(in.Value)
		if !ok || (in.ActionID == actionActStop && action != actStop) ||
			(in.ActionID == actionActRetry && action != actRetry) ||
			(in.ActionID == actionActRetryDeeper && action != actRetryDeeper) {
			return a.pressAnswer(ctx, in, thread, actGoneLine, "refused")
		}
		gate := action
		if gate == actRetryDeeper {
			gate = actRetry
		}
		if !a.Channels[in.Channel].actsOn(gate) {
			return a.pressAnswer(ctx, in, thread, actDisabledLine(action), "not_enabled")
		}
		return a.actConfirm(ctx, Thread{Channel: in.Channel, TS: thread}, action, room, in.User)

	case actionActCancel:
		p, ok := msg.Metadata.actPayload()
		valAct, valRoom, vok := parseActValue(in.Value)
		if !ok || !vok || p.Action != valAct || p.Room != valRoom || !userRE.MatchString(p.Presser) {
			return a.pressAnswer(ctx, in, thread, actGoneLine, "refused")
		}
		if in.User != p.Presser {
			return a.pressAnswer(ctx, in, thread, fmt.Sprintf(actOnlyPresserLine, p.Presser), "refused")
		}
		line := fmt.Sprintf(actCancelledLine, in.User)
		if err := a.closeActMessage(ctx, in.Channel, in.MessageTS, line); err != nil {
			a.log().Warn("act cancel update failed", "channel", in.Channel, "ts", in.MessageTS, "err", err)
			return a.pressAnswer(ctx, in, thread, actUnreadableLine, "error")
		}
		return "cancelled"

	case chat.ActionConfirmStop, chat.ActionConfirmRetry, chat.ActionConfirmRetryDeeper, chat.ActionConfirmAnswer:
		return a.actConfirmed(ctx, in, msg, thread)
	}
	return "ignored"
}

// actConfirmed is a Confirm's click (R2): the card must still be a live confirmation of this act, and
// chat.CheckConfirm holds the value to the requester it names, the card's age (from its post time,
// which the card's metadata carries) and the text its th binds. Only then is the broker called, with
// the click's raw proof under the Events API.
func (a *App) actConfirmed(ctx context.Context, in interaction, msg Message, thread string) string {
	p, ok := msg.Metadata.actPayload()
	if !ok || actGrammar[p.Action] != in.ActionID || !userRE.MatchString(p.Presser) {
		return a.pressAnswer(ctx, in, thread, actGoneLine, "refused")
	}
	click := chat.ActionClick{ActionID: in.ActionID, Value: in.Value, MessageID: in.MessageTS,
		MessageAt: postedAt(in.MessageTS, p, a.confirmTTL()), BoundText: in.BoundText}
	v, err := chat.CheckConfirm(click, in.User, a.now(), a.confirmTTL())
	switch {
	case errors.Is(err, chat.ErrNotRequester):
		return a.pressAnswer(ctx, in, thread, fmt.Sprintf(actOnlyPresserLine, p.Presser), "refused")
	case errors.Is(err, chat.ErrConfirmExpired):
		if err := a.closeActMessage(ctx, in.Channel, in.MessageTS, actExpiredLine); err != nil {
			a.log().Warn("act expiry update failed", "channel", in.Channel, "ts", in.MessageTS, "err", err)
		}
		return a.pressAnswer(ctx, in, thread, actExpiredLine, "refused")
	case err != nil || v.Room != p.Room:
		return a.pressAnswer(ctx, in, thread, actGoneLine, "refused")
	}
	gate := p.Action
	if gate == actRetryDeeper {
		gate = actRetry
	}
	if !a.channelActsOn(in.Channel, gate) {
		return a.pressAnswer(ctx, in, thread, actDisabledLine(p.Action), "not_enabled")
	}

	req := a.actionRequest(in.Team, in.User, in.Channel, thread, in.ActionID, in.Value, in.Proof)
	req.Room = v.Room
	var res chat.ActionResult
	switch p.Action {
	case actStop:
		res, err = a.Broker.Stop(ctx, req)
	case actRetry, actRetryDeeper:
		res, err = a.Broker.Retry(ctx, req)
	case actAnswer:
		// The words the card showed, which th binds and the broker compares with the signed block.
		req.Text = in.BoundText
		res, err = a.Broker.Answer(ctx, req)
	}
	if err != nil {
		a.log().Warn("slack act failed", "action", p.Action, "err", err)
		return a.pressAnswer(ctx, in, thread, actUnavailableLine, "error")
	}
	outcome, line, keep := actResultLine(p.Action, res.Result, in.User, p.Presser)
	if keep {
		return a.pressAnswer(ctx, in, thread, line, outcome)
	}
	if err := a.closeActMessage(ctx, in.Channel, in.MessageTS, line); err != nil {
		a.log().Warn("act confirm update failed", "action", p.Action, "channel", in.Channel, "ts", in.MessageTS, "err", err)
		_ = a.pressAnswer(ctx, in, thread, line, outcome)
		return "error"
	}
	return outcome
}

// channelActsOn is whether act is turned on where the press was made; a DM has no channels: entry.
func (a *App) channelActsOn(channel, act string) bool { return a.Channels[channel].actsOn(act) }

func (a *App) closeActMessage(ctx context.Context, channel, ts, line string) error {
	return a.Slack.UpdateProposal(ctx, channel, ts, line, json.RawMessage("[]"), &Metadata{
		EventType:    actClosedEventType,
		EventPayload: json.RawMessage("{}"),
	})
}

func actDisabledLine(action string) string {
	switch action {
	case actRetry, actRetryDeeper:
		return actRetryDisabledLine
	case actAnswer:
		return actAnswerDisabledLine
	default:
		return actStopDisabledLine
	}
}

func actResultLine(action, code, user, by string) (outcome, line string, keep bool) {
	switch code {
	case "confirm_expired":
		return "refused", actExpiredLine, false
	case "not_requester":
		// Another member's click: the requester's card stays live.
		return "refused", fmt.Sprintf(actOnlyPresserLine, by), true
	case "text_hash_mismatch":
		return "refused", actTextChangedLine, false
	case "target_mismatch":
		return "refused", actTargetChangedLine, false
	case "unavailable":
		return "error", actUnavailableLine, true
	case "stopped":
		return "decided", actStoppedLine, false
	case "retried":
		return "decided", actRetriedLine, false
	case "stepped_up":
		return "decided", actSteppedUpLine, false
	case "no_deeper_workflow":
		return "refused", actNoDeeperLine, false
	case "deeper_over_cap":
		return "refused", actDeeperOverCapLine, false
	case "task_cap_holds":
		return "refused", actTaskCapHoldsLine, false
	case "answered_restarted":
		return "decided", actAnsweredRestartedLine, false
	case "answered":
		return "decided", actAnsweredLine, false
	case "not_allowed":
		return "refused", actAnswerNotAllowedLine, false
	case "no_question":
		return "refused", actNoQuestionLine, false
	case "not_maintainer", "not_permitted", "repository_permission":
		switch action {
		case actRetry, actRetryDeeper:
			return "refused", actRetryNotMaintainerLine, false
		case actAnswer:
			return "refused", actAnswerNotAllowedLine, false
		default:
			return "refused", actStopNotMaintainerLine, false
		}
	case "not_running":
		return "refused", actNotRunningLine, false
	case "not_escalated":
		return "refused", actNotEscalatedLine, false
	case "not_linked":
		return "refused", fmt.Sprintf(actNotLinkedLine, user), false
	case "link_unverified":
		return "refused", actUnverifiedLine, false
	case "unknown_task":
		return "refused", actUnknownTaskLine, false
	case "rate_limited":
		return "refused", lineRateLimit, false
	default:
		// A code this App does not know: the card stays, and the line says to try again.
		return "refused", actUnavailableLine, true
	}
}

// confirmTTL is how long a Confirm card stays clickable: the configured confirmTTL, else the
// broker's default.
func (a *App) confirmTTL() time.Duration {
	if a.ConfirmTTL > 0 {
		return a.ConfirmTTL
	}
	return chat.DefaultConfirmTTL
}

// postedAt is when the card at ts was posted, as the broker measures it: Slack's message ts, floored
// to the second. A ts that does not parse falls back to the card's metadata expiry, less the TTL.
func postedAt(ts string, p ActPayload, ttl time.Duration) time.Time {
	sec, _, _ := strings.Cut(ts, ".")
	if n, err := strconv.ParseInt(sec, 10, 64); err == nil && tsRE.MatchString(ts) {
		return time.Unix(n, 0)
	}
	if exp, err := time.Parse(time.RFC3339Nano, p.Expires); err == nil {
		return exp.Add(-ttl)
	}
	return time.Time{}
}

// proofRefusals are the broker's answers to a click whose proof did not hold (or that it never
// verified): nobody known pressed it, so nothing is said and the card is left as it is.
var proofRefusals = map[string]bool{
	"forbidden": true, "bad_request": true, "too_large": true, "invalid_signature": true, "stale_timestamp": true,
	"workspace_mismatch": true, "action_mismatch": true, "replay_detected": true, "proof_required": true,
	"unsigned_decisions_disabled": true,
}

// actSigned is a Confirm's click under the Events API (C1): its bytes are verified by the broker
// alone, so the broker is called first and nothing is read, posted or edited until it answers a
// verified outcome. A refused proof, or a broker that could not be asked, is counted and dropped.
func (a *App) actSigned(ctx context.Context, in interaction) string {
	act, ok := actOfGrammar(in.ActionID)
	var v chat.ConfirmPayload
	dec := json.NewDecoder(strings.NewReader(in.Value))
	dec.DisallowUnknownFields()
	if !ok || dec.Decode(&v) != nil || !roomRE.MatchString(v.Room) {
		return "ignored"
	}
	gate := act
	if gate == actRetryDeeper {
		gate = actRetry
	}
	if !a.channelActsOn(in.Channel, gate) {
		// M1: the channel turned the act off (or never on: a DM has no channels: entry, so its acts are
		// the default, none). The bytes are unverified, so nothing is said and the broker is not asked.
		return "not_enabled"
	}
	thread := cmp.Or(in.ThreadTS, in.MessageTS)
	req := a.actionRequest(in.Team, in.User, in.Channel, thread, in.ActionID, in.Value, in.Proof)
	req.Room = v.Room
	var res chat.ActionResult
	var err error
	switch act {
	case actStop:
		res, err = a.Broker.Stop(ctx, req)
	case actRetry, actRetryDeeper:
		res, err = a.Broker.Retry(ctx, req)
	case actAnswer:
		req.Text = in.BoundText
		res, err = a.Broker.Answer(ctx, req)
	}
	if err != nil {
		a.log().Warn("slack signed act not answered", "action", act, "err", err)
		return "error"
	}
	if proofRefusals[res.Result] {
		a.log().Debug("slack click refused by the broker", "code", res.Result)
		return "unverified"
	}
	unlock := a.edits.lock(in.Channel, in.MessageTS)
	defer unlock()
	outcome, line, keep := actResultLine(act, res.Result, in.User, v.By)
	if keep {
		return a.pressAnswer(ctx, in, thread, line, outcome)
	}
	if err := a.closeActMessage(ctx, in.Channel, in.MessageTS, line); err != nil {
		a.log().Warn("act confirm update failed", "action", act, "channel", in.Channel, "ts", in.MessageTS, "err", err)
		_ = a.pressAnswer(ctx, in, thread, line, outcome)
		return "error"
	}
	return outcome
}

// actOfGrammar is the act a Confirm's grammar id confirms.
func actOfGrammar(id string) (string, bool) {
	for act, g := range actGrammar {
		if g == id {
			return act, true
		}
	}
	return "", false
}
