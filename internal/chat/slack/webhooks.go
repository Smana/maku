// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/factory/narrate/notify"
	"github.com/Smana/maku/internal/summary"
	"github.com/Smana/maku/internal/webhook"
)

// Webhooks is the webhooks listener's handler, with no team feed: WebhooksWithFeed(nil).
func (a *App) Webhooks() http.Handler { return a.WebhooksWithFeed(nil) }

// WebhooksWithFeed is the webhooks listener's handler: chat.Projector verifies a delivery with the
// broker's keys (read at use) before it is decoded and dedups it by its webhook-id, the App tells the
// room's thread, and feed, when not nil, tells the DM team feed. It answers once the thread is told,
// so a Slack failure is a 502 and the broker's at-least-once retry brings the event back.
func (a *App) WebhooksWithFeed(feed *chat.Feed) http.Handler {
	return &chat.Projector{
		Keys:    a.WebhookKeys,
		Deliver: a.deliverEvent,
		Feed:    feed,
		Seen:    seenDedup{&a.deliveries},
		Count:   func(ctx context.Context, outcome string) { a.count(ctx, "webhooks", outcome) },
		Now:     a.now,
		Logger:  a.log(),
	}
}

// seenDedup is the App's delivery set as the projector dedups with it.
type seenDedup struct{ s *seen }

func (d seenDedup) Add(id string) bool { return d.s.add(id) }
func (d seenDedup) Forget(id string)   { d.s.forget(id) }

// FeedFacts is what the DM team feed reads of a room (chat.FeedFactsReader): the broker's task read
// for the restricted stub and the issue and PR numbers, and the filer's linked GitHub login. Nothing
// else of either answer reaches the feed.
func (a *App) FeedFacts(ctx context.Context, th chat.Thread) (chat.FeedFacts, error) {
	tv, err := a.Broker.Task(ctx, th.Room)
	if err != nil {
		return chat.FeedFacts{}, err
	}
	if tv.Restricted {
		return chat.FeedFacts{Restricted: true}, nil
	}
	var facts chat.FeedFacts
	st := tv.Summary().Status
	if st.Issue != nil {
		facts.Issue = st.Issue.Number
	}
	if st.PR != nil {
		facts.PR = st.PR.Number
	}
	filer := th.Filer
	if filer == "" {
		filer = th.Author
	}
	if a.Repos != nil && userRE.MatchString(filer) {
		if r, err := a.Repos.Repos(ctx, filer); err == nil {
			facts.Login = r.Login
		} else {
			a.log().Warn("feed login unreadable", "room", th.Room, "err", err)
		}
	}
	return facts, nil
}

// countedInPlace is the outcome a path returns when it counted its own word instead of handing one
// back: the approval-close path does (closeCard, counted in deliver, D10), so one request keeps one
// outcome and its word never becomes the 502 the broker retries.
const countedInPlace = chat.OutcomeCounted

// deliver is one delivery's body as the thread hears it.
func (a *App) deliver(ctx context.Context, body []byte) string {
	var e webhook.Event
	if json.Unmarshal(body, &e) != nil || !slices.Contains(webhook.Types(), e.Type) {
		return "ignored"
	}
	return a.deliverEvent(ctx, e)
}

// deliverEvent is one decoded event as the thread hears it; its answer is the request's outcome.
func (a *App) deliverEvent(ctx context.Context, e webhook.Event) string {
	if e.Type == "routine.paused" {
		return a.deliverRoutinePaused(ctx, e)
	}
	if e.Type == "project.updated" {
		return a.deliverProjectUpdated(ctx, e)
	}
	if !roomRE.MatchString(e.Room) {
		return "ignored"
	}
	// Serialize per-room webhook handling so concurrent events for the same room never race to open
	// duplicate feed roots or overwrite newer root state with an older transition.
	unlock := a.rooms.lockKey(e.Room)
	defer unlock()

	if e.Type != "room.waiting_for_human" && e.Type != "room.team_comment" {
		// Any other transition ends the room's pause round, however it was decided (Slack, GitHub or
		// the Room UI): its next pause is a new card.
		a.pauses.settle(e.Room)
	}
	// The thread is read before the dispatch: the card needs it as much as the line does, and the
	// line's own template is decided after it.
	th, found, err := a.Threads.Get(ctx, e.Room)
	if err != nil {
		a.log().Warn("thread map get failed", "room", e.Room, "err", err)
		return "error"
	}
	rootHandled := false
	if !found {
		if e.Source == "routine" {
			return a.deliverUpkeep(ctx, e)
		}
		var opened, restricted bool
		var out string
		th, opened, restricted, out = a.deliverFeedOpen(ctx, e)
		if out == "error" || out == "ignored" {
			return out
		}
		if opened {
			// room.task_triaged is announced by the root message itself; restricted private rooms
			// never post repo-bearing thread replies (Lock 3). Actionable opening events (quiet mode
			// or missed triage) fall through to post their thread card/line and record EndMessage.
			if e.Type == "room.task_triaged" || restricted {
				return "posted"
			}
			rootHandled = true
		}
	}
	// D9: mirror non-Slack Team comments into the bound non-DM thread (Lock 3 enforced by broker).
	if e.Type == "room.team_comment" {
		return a.deliverTeamComment(ctx, th, e)
	}
	// v4: a coordination parent's thread is told only what its channel may see of the family now.
	if th.Coordination {
		ch, served := a.Channels[th.Channel]
		if !served || !coordinationNotifies(ch, e.Type) {
			return "ignored"
		}
		return a.deliverCoordination(ctx, th, ch, e.Room)
	}
	ch, served := a.channelOf(th.Channel)
	if !served {
		return "ignored"
	}
	// D8 + Lock 3: for universal feed threads, update the live-edited root message in place on
	// meaningful transitions and enforce Lock 3 restriction across ALL events so private rooms never
	// post unredacted replies under the restricted stub.
	if th.RootMessageID != "" && !th.IsDM && !rootHandled {
		if feedUpdateEvent(e.Type) {
			restricted, uerr := a.updateFeedRoot(ctx, e, th, ch)
			if uerr != nil {
				return "error"
			}
			if restricted {
				return "posted"
			}
			rootHandled = true
		} else {
			restricted, retryable := a.feedThreadRestricted(ctx, e)
			if retryable {
				return "error"
			}
			if restricted {
				return "ignored"
			}
		}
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
		if ch.Approvals {
			a.count(ctx, "webhooks", a.closeCard(ctx, th, e))
			return countedInPlace
		}
	}
	isUpkeep := ch.Upkeep != nil && e.Source == "routine"
	if isUpkeep && e.Type == "room.ended" && e.Reason == "no_op" {
		return "ignored"
	}
	// Recommendations Stage 3: on a non-routine room end or revert, check if the starter should
	// receive a private DM question (never posted to the channel or teammates; deduplicated per
	// (room, user)).
	if e.Source != "routine" && (e.Type == "room.ended" || e.Type == "room.reverted") {
		a.maybeSendAdviceDM(ctx, e.Room, th)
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
			if rootHandled {
				return "posted"
			}
			return "ignored"
		}
		return a.upsertEndLine(ctx, e.Room, th, doneEndLine(e, a.taskSummary(ctx, e.Room), th), nil, true)
	case "room.reverted":
		wantLine := ch.Notify != nil && slices.Contains(ch.Notify, "room.reverted")
		if isUpkeep {
			wantLine = ch.Upkeep.Notify != nil && slices.Contains(ch.Upkeep.Notify, "room.reverted")
		}
		if th.EndTS == "" && !wantLine {
			if rootHandled {
				return "posted"
			}
			return "ignored"
		}
		if th.EndTS != "" {
			text := doneEndLine(e, a.taskSummary(ctx, e.Room), th)
			if err := a.Slack.Update(ctx, th.Channel, th.EndTS, text, json.RawMessage("[]")); err != nil {
				a.log().Warn("slack update failed", "room", e.Room, "err", err)
				return "error"
			}
			if !th.DoneMentioned {
				a.markDone(ctx, e.Room)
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
		if rootHandled {
			return "posted"
		}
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
	case "room.pr_opened":
		var checks string
		if a.Broker != nil {
			checks = a.taskSummary(ctx, e.Room).Status.Evidence.ChecksLine()
		}
		text := chat.PROpenedLine(cmp.Or(e.Repo, th.Repository), e.PR, checks)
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
		tv, read := a.taskView(ctx, e.Room)
		sum := tv.Summary()
		// Phase 3 (R2): a plan review or a proposed split is the pause card where its act is on. A task
		// that could not be read is drawn as a restricted one: the Room UI link alone.
		if kind := pauseKind(e, sum); kind != "" && a.channelActsOn(th.Channel, kind) {
			return a.postPauseCard(ctx, th, e, kind, sum, tv.Restricted || !read)
		}
		text := waitingLine(e, sum, th, a.RoomsURL, a.escalationStop())
		actsOn := func(act string) bool { return a.channelActsOn(th.Channel, act) }
		if blocks := actLineBlocksWith(e, actsOn, text, sum); len(blocks) > 0 {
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
	tv, _ := a.taskView(ctx, room)
	return tv.Summary()
}

// taskView is the broker's task read of room, and whether it answered: a failed read is logged and
// is the empty task.
func (a *App) taskView(ctx context.Context, room string) (TaskResult, bool) {
	tv, err := a.Broker.Task(ctx, room)
	if err != nil {
		a.log().Warn("task read for webhook failed", "room", room, "err", err)
		return TaskResult{}, false
	}
	return tv, true
}

func (a *App) upsertEndLine(ctx context.Context, room string, th Thread, text string, blocks json.RawMessage, isDone bool) string {
	if th.EndTS != "" {
		b := blocks
		if len(b) == 0 {
			b = json.RawMessage("[]")
		}
		if err := a.Slack.Update(ctx, th.Channel, th.EndTS, text, b); err != nil {
			a.log().Warn("slack update failed", "room", room, "err", err)
			return "error"
		}
		if isDone && !th.DoneMentioned {
			a.markDone(ctx, room)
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
	p := chat.ThreadPatch{EndMessage: &ts}
	if isDone && !th.DoneMentioned {
		done := true
		p.DoneMentioned = &done
	}
	if err := a.Threads.Patch(ctx, room, p); err != nil {
		a.log().Warn("thread map patch failed", "room", room, "err", err)
	}
	return "posted"
}

// line is the event's thread template. Every value is clipped to the broker's own vocabulary
// first (M4), so no free text reaches Slack (invariant 7).
func (a *App) line(e webhook.Event, th Thread) (string, bool) {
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
		// Bug #8a: a link once the repository is known. The event carries one for an upkeep room; an
		// interactive room's comes from its thread row, which the broker's thread store holds.
		return chat.PROpenedLine(cmp.Or(e.Repo, th.Repository), e.PR), true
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
