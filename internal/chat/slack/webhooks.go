// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/factory/narrate/notify"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/webhook"
)

// Webhooks is the webhooks listener's handler: the delivery is verified with the broker's keys
// (read at use) before it is decoded. It answers once the thread is told, so a Slack failure is a
// 502 and the broker's at-least-once retry brings the event back.
func (a *App) Webhooks() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBody+1))
		keys, kerr := a.WebhookKeys()
		if kerr != nil {
			// Our own key problem, not a bad signature: a 503 so it is told apart in the metrics. It is
			// not a hold: the broker retries a non-2xx after 10s, 1m and 5m, then counts a failure, and
			// three given-up deliveries disable the subscriber until its generation is bumped.
			a.log().Error("webhook keys unreadable")
			a.count(ctx, "webhooks", "no_key")
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		if err != nil || len(body) > maxWebhookBody {
			a.count(ctx, "webhooks", "bad_signature")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		id, err := webhook.Verify(keys, r.Header, body, a.now())
		if err != nil {
			a.count(ctx, "webhooks", "bad_signature")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		// Known race (M3): two concurrent redeliveries of one id can both pass add before either
		// finishes; the worst case is one duplicate thread line, and a failure forgets the id.
		if !a.deliveries.add(id) {
			a.count(ctx, "webhooks", "duplicate")
			w.WriteHeader(http.StatusOK)
			return
		}
		hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handleTimeout)
		defer cancel()
		outcome := a.deliver(hctx, body)
		if outcome == "error" {
			a.deliveries.forget(id)
			a.count(ctx, "webhooks", outcome)
			http.Error(w, "try again", http.StatusBadGateway)
			return
		}
		// One request has one outcome: the approval-close path counts its own word where it happens
		// (closeCard), so it hands back countedInPlace and has nothing left to add here.
		if outcome != countedInPlace {
			a.count(ctx, "webhooks", outcome)
		}
		w.WriteHeader(http.StatusOK)
	})
}

// countedInPlace is the outcome a path returns when it counted its own word instead of handing one
// back: the approval-close path does (closeCard, counted in deliver, D10), so one request keeps one
// outcome and its word never becomes the 502 the broker retries.
const countedInPlace = ""

func (a *App) deliver(ctx context.Context, body []byte) string {
	var e webhook.Event
	if json.Unmarshal(body, &e) != nil || !slices.Contains(webhook.Types(), e.Type) {
		return "ignored"
	}
	if e.Type == "routine.paused" {
		return a.deliverRoutinePaused(ctx, e)
	}
	if !roomRE.MatchString(e.Room) {
		return "ignored"
	}
	// The thread is read before the dispatch: the card needs it as much as the line does, and the
	// line's own template is decided after it.
	th, found, err := a.Threads.Get(ctx, e.Room)
	if err != nil {
		a.log().Warn("thread map get failed", "room", e.Room, "err", err)
		return "error"
	}
	if !found {
		if e.Source == "routine" {
			return a.deliverUpkeep(ctx, e)
		}
		return "ignored" // a room that was not filed from Slack
	}
	// v4: a coordination parent's thread is told only what its channel may see of the family now.
	if th.Coordination {
		ch, served := a.Channels[th.Channel]
		if !served || !coordinationNotifies(ch, e.Type) {
			return "ignored"
		}
		return a.deliverCoordination(ctx, th, ch, e.Room)
	}
	// §5: a forge.push wait in a channel that draws cards is one card, posted or updated by its
	// approval id. Everything else keeps today's line, with no button.
	if e.Type == "room.waiting_for_human" && a.cardWanted(e, th) {
		return a.postOrUpdateCard(ctx, th, e)
	}
	// D10: a closed approval makes its card inert, in a channel that draws cards; a channel that
	// draws none had the wait as a text line, so its close is the thread's line instead. The card is
	// a view, never the fence: the close's word is counted here rather than by the handler, so the
	// delivery itself is never the `error` the broker retries — a card the App cannot rewrite stays
	// readable, and the store refuses a press on it anyway.
	if e.Type == "room.approval_closed" {
		if ch, served := a.Channels[th.Channel]; served && ch.Approvals {
			a.count(ctx, "webhooks", a.closeCard(ctx, th, e))
			return countedInPlace
		}
	}
	ch, served := a.Channels[th.Channel]
	if !served {
		return "ignored"
	}
	isUpkeep := ch.Upkeep != nil && e.Source == "routine"
	if isUpkeep && e.Type == "room.ended" && e.Reason == "no_op" {
		return "ignored"
	}
	// UX7, G6: room.merged and room.reverted edit the thread's one end line before the notify filter.
	// Done mentions the one actor once across the entire end-line sequence (th.DoneMentioned).
	switch e.Type {
	case "room.merged":
		wantMerged := ch.notifies("room.ended") || ch.notifies("room.merged")
		if isUpkeep {
			wantMerged = ch.Upkeep.notifies("room.ended") || ch.Upkeep.notifies("room.merged")
		}
		if th.EndTS == "" && !wantMerged {
			return "ignored"
		}
		return a.upsertEndLine(ctx, e.Room, th, doneEndLine(e, a.taskSummary(ctx, e.Room), th), nil, true)
	case "room.reverted":
		wantLine := ch.Notify != nil && slices.Contains(ch.Notify, "room.reverted")
		if isUpkeep {
			wantLine = ch.Upkeep.Notify != nil && slices.Contains(ch.Upkeep.Notify, "room.reverted")
		}
		if th.EndTS == "" && !wantLine {
			return "ignored"
		}
		if th.EndTS != "" {
			text := doneEndLine(e, a.taskSummary(ctx, e.Room), th)
			if err := a.Slack.Update(ctx, th.Channel, th.EndTS, text, nil); err != nil {
				a.log().Warn("slack update failed", "room", e.Room, "err", err)
				return "error"
			}
			if !th.DoneMentioned {
				th.DoneMentioned = true
				if th.At.IsZero() {
					th.At = a.now()
				}
				if err := a.Threads.Put(ctx, e.Room, th); err != nil {
					a.log().Warn("thread map put failed", "room", e.Room, "err", err)
				}
			}
		}
		if wantLine {
			return a.postWaitLine(ctx, th, e)
		}
		return "posted"
	}
	// UX8, CD11: a line is posted only for a transition the thread's channel is told about (its notify
	// list, defaultNotify when it gave none), so a run start says nothing by default.
	notifies := ch.notifies(e.Type)
	if isUpkeep {
		notifies = ch.Upkeep.notifies(e.Type)
	}
	if !notifies {
		return "ignored"
	}
	switch e.Type {
	case "room.ended":
		sum := a.taskSummary(ctx, e.Room)
		if notificationClass(e) == notify.NeedsYou {
			text := escalatedEndLine(e, sum, th, ch, a.RoomsURL, a.escalationStop())
			return a.upsertEndLine(ctx, e.Room, th, text, actLineBlocks(e, ch, text, sum), false)
		}
		text := doneEndLine(e, sum, th)
		return a.upsertEndLine(ctx, e.Room, th, text, actLineBlocks(e, ch, text, sum), true)
	case "room.task_triaged":
		// ClassChanged: one line in the thread, no mention.
		sum := a.taskSummary(ctx, e.Room)
		url := strings.TrimSuffix(a.RoomsURL, "/") + "/r/" + e.Room
		text := "Started. Room: " + url
		if sum.Status.Issue != nil && sum.Status.Issue.Number > 0 {
			text = fmt.Sprintf("Started #%d. Room: %s", sum.Status.Issue.Number, url)
		}
		if _, err := a.Slack.Post(ctx, th.Channel, th.TS, text, nil); err != nil {
			a.log().Warn("slack post failed", "room", e.Room, "err", err)
			return "error"
		}
		return "posted"
	case "room.stepped_up":
		// ClassChanged: one line in the thread, no mention.
		if !a.stepped.add(e.Room) {
			return "duplicate"
		}
		text := stepUpLine(e)
		if _, err := a.Slack.Post(ctx, th.Channel, th.TS, text, nil); err != nil {
			a.log().Warn("slack post failed", "room", e.Room, "err", err)
			return "error"
		}
		return "posted"
	case "room.waiting_for_human":
		// ClassNeedsYou: mention the one actor, state the action and what happens if nothing is done.
		sum := a.taskSummary(ctx, e.Room)
		text := waitingLine(e, sum, th, a.RoomsURL, a.escalationStop())
		if blocks := actLineBlocks(e, ch, text); len(blocks) > 0 {
			if _, err := a.Slack.PostCard(ctx, th.Channel, th.TS, text, blocks, nil); err != nil {
				a.log().Warn("slack post card failed", "room", e.Room, "err", err)
				return "error"
			}
			return "posted"
		}
		if _, err := a.Slack.Post(ctx, th.Channel, th.TS, text, nil); err != nil {
			a.log().Warn("slack post failed", "room", e.Room, "err", err)
			return "error"
		}
		return "posted"
	}
	return a.postWaitLine(ctx, th, e)
}

func (a *App) taskSummary(ctx context.Context, room string) summary.Summary {
	tv, err := a.Broker.Task(ctx, room)
	if err != nil {
		a.log().Warn("task read for webhook failed", "room", room, "err", err)
		return summary.Summary{}
	}
	return tv.Summary()
}

func (a *App) upsertEndLine(ctx context.Context, room string, th Thread, text string, blocks json.RawMessage, isDone bool) string {
	if th.EndTS != "" {
		if err := a.Slack.Update(ctx, th.Channel, th.EndTS, text, blocks); err != nil {
			a.log().Warn("slack update failed", "room", room, "err", err)
			return "error"
		}
		if isDone && !th.DoneMentioned {
			th.DoneMentioned = true
			if th.At.IsZero() {
				th.At = a.now()
			}
			if err := a.Threads.Put(ctx, room, th); err != nil {
				a.log().Warn("thread map put failed", "room", room, "err", err)
			}
		}
		return "posted"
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
		a.log().Warn("slack post failed", "room", room, "err", err)
		return "error"
	}
	th.EndTS = ts
	if isDone {
		th.DoneMentioned = true
	}
	if th.At.IsZero() {
		th.At = a.now()
	}
	if err := a.Threads.Put(ctx, room, th); err != nil {
		a.log().Warn("thread map put failed", "room", room, "err", err)
	}
	return "posted"
}

// line is the event's thread template. Every value is clipped to the broker's own vocabulary
// first (M4), so no free text reaches Slack (invariant 7).
func (a *App) line(e webhook.Event) (string, bool) {
	url := strings.TrimSuffix(a.RoomsURL, "/") + "/r/" + e.Room
	reason, limit, state := webhook.Clip("reason", e.Reason), webhook.Clip("limit", e.Limit), webhook.Clip("state", e.State)
	switch e.Type {
	case "room.task_triaged":
		return "Started. Room: " + url, true
	case "room.run_started":
		return "A run started.", true
	case "room.waiting_for_human":
		return fmt.Sprintf("Needs you (%s): answer it on the room page, %s. Nothing posted here reaches the run. %s",
			reason, url, needsYouDefault(e, summary.Summary{}, a.escalationStop())), true
	case "room.pr_opened":
		return fmt.Sprintf("Pull request #%d opened.", e.PR), true
	case "room.verdict_posted":
		return fmt.Sprintf("A review verdict is on #%d.", e.PR), true
	case "room.merged":
		return fmt.Sprintf("#%d merged.", e.PR), true
	case "room.reverted":
		return fmt.Sprintf("#%d reverted.", e.PR), true
	case "room.budget_reached":
		return fmt.Sprintf("A budget was reached (%s).", limit), true
	case "room.stepped_up":
		return stepUpLine(e), true
	case "room.ended":
		return fmt.Sprintf("Ended: %s. Room: %s", state, url), true
	case "room.approval_closed":
		// D10: the thread that draws no card still hears how its wait closed; a channel that draws
		// cards has the card itself as that message (closeCard), and this line is never reached.
		return fmt.Sprintf("The approval closed: %s. Room: %s", webhook.Clip("decision", e.Decision), url), true
	}
	return "", false
}

func coordinationNotifies(ch Channel, event string) bool {
	if ch.notifies(event) {
		return true
	}
	return ch.Notify == nil && (event == "room.merged" || event == "room.reverted")
}
