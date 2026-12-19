// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/intake"
	"github.com/Smana/maku/internal/intent"
)

// The id that presses a button in the tests below and the one that owns the seeded proposal: v5 §4.5
// makes every control of a proposal its author's, so the presser is the author unless a case says.
const (
	proposalAuthor  = "U02DEF"
	proposalPresser = "U02DEF"
)

// fixtureHash is a hash of the right shape that binds no plan: the value a button drawn for another
// message carries, refused before anything else is read.
var fixtureHash = "sha256:" + strings.Repeat("a", 64)

// proposalPressOf is the payload of a press on the proposal at ts: one action whose value is the one
// the message drew, and the id Slack signed the click with.
func proposalPressOf(t *testing.T, ts, user, actionID, value string) string {
	t.Helper()
	return pressPayload(t, func(m map[string]any) {
		m["user"] = map[string]any{"id": user}
		m["container"] = map[string]any{"type": "message", "message_ts": ts, "channel_id": "C03"}
		m["message"] = map[string]any{"ts": ts}
		m["actions"] = action(actionID, value)
	})
}

// pressSaid is the press's one answer: one chat.postEphemeral to the id Slack signed the click with,
// in the proposal's thread, and no line posted into the thread itself.
func pressSaid(t *testing.T, rig *appRig, user, thread, want string) {
	t.Helper()
	e := rig.slack.whispers()
	if len(e) != 1 || e[0].user != user || e[0].channel != "C03" || e[0].thread != thread || e[0].text != want {
		t.Fatalf("the presser saw %+v, want one %q in the thread", e, want)
	}
	if n := len(rig.posts()); n != 0 {
		t.Fatalf("%d thread posts: a press's verdict goes to the presser alone", n)
	}
}

// CD7 and the live proof's row 9: a maintainer's Confirm files the plan the metadata holds and turns
// the message into the Filed line; the hash in the button must equal the hash in the metadata.
func TestProposalConfirm(t *testing.T) {
	t.Run("the author's Confirm opens the signed Confirm card, whose Confirm files the plan", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		rig.broker.room = "26zfnuxm"
		card := openConfirm(t, rig, ts, plan, 1)
		line := intent.TaskLine(plan.Repository, plan.Issues[0].Title)
		if card.thread != proposalThreadTS || card.text != "Confirm filing this task? Up to $1.50." {
			t.Fatalf("the Confirm card: %+v", card)
		}
		if got := makuText(t, card); got != line {
			t.Fatalf("maku_text = %q, want %q", got, line)
		}
		var v chat.ConfirmPayload
		if err := json.Unmarshal([]byte(confirmValue(t, card)), &v); err != nil {
			t.Fatal(err)
		}
		if v.Handoff != defaultHandoffID || v.PlanHash != intake.Hash(plan) || v.By != proposalAuthor ||
			v.TH != "" || v.Room != "" {
			t.Fatalf("the Confirm's value: %+v", v)
		}
		if e := rig.slack.whispers(); len(e) != 0 {
			t.Fatalf("opening the Confirm said %+v", e)
		}

		if got := pressTask(t, rig, card, proposalAuthor); got != "filed" {
			t.Fatalf("confirm:task: %q", got)
		}
		rig.broker.mu.Lock()
		tasks := slices.Clone(rig.broker.tasks)
		rig.broker.mu.Unlock()
		if len(tasks) != 1 {
			t.Fatalf("%d filings, want one", len(tasks))
		}
		if c := tasks[0]; c.Action != chat.ActionConfirmTask || c.Handoff != defaultHandoffID || c.PlanHash != intake.Hash(plan) ||
			c.Room != "" || c.Transport != chat.TransportSocket || c.User != proposalAuthor || c.Channel != "C03" ||
			c.Thread != proposalThreadTS || c.Value != confirmValue(t, card) {
			t.Fatalf("the filing: %+v", c)
		}

		// The proposal becomes the Filed line in place, with the tag that closes the thread and no
		// button left on it: one message from the mention to the room.
		filed := "Filed #42 for <@" + proposalAuthor + ">; the factory starts it. Room: https://rooms.example/r/26zfnuxm"
		edits := rig.slack.proposalEdits()
		if len(edits) != 1 || edits[0].ts != ts || edits[0].channel != "C03" || edits[0].text != filed || string(edits[0].blocks) != "[]" {
			t.Fatalf("the message was not turned into the Filed line: %+v", edits)
		}
		if mark, ok := edits[0].meta.markerPayload(); !ok || mark.Room != "26zfnuxm" || mark.Repo != plan.Repository {
			t.Fatalf("the rewritten message's marker: %+v %v", mark, ok)
		}
		// The Confirm card has done its job: its buttons go.
		if u := rig.slack.updatesMade(); len(u) != 1 || u[0].ts != card.ts || string(u[0].blocks) != "[]" {
			t.Fatalf("the Confirm card was not made inert: %+v", u)
		}
		if th, ok := rig.threads.get("26zfnuxm"); !ok || th.Channel != "C03" || th.TS != proposalThreadTS ||
			th.Author != proposalAuthor || th.Filer != proposalAuthor || th.Repository == "" {
			t.Fatalf("the thread map: %+v %v", th, ok)
		}
		if e := rig.slack.whispers(); len(e) != 1 || e[0].user != proposalAuthor || e[0].text != filed {
			t.Fatalf("the presser saw %+v", e)
		}
		if n := rig.metrics.count("interactions", "confirm_posted"); n != 1 {
			t.Fatalf("the open-confirm was counted %d times", n)
		}
	})

	// §6 step 4's dedup, on this family's own key: Slack's retry of one press answers 200 and does
	// nothing else, so one press is one Confirm card.
	t.Run("a second press of the same button answers 200 and posts one Confirm card", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		press := formBody(proposalPressOf(t, ts, proposalPresser, actionProposalConfirm,
			proposalValue(intake.Hash(plan), 1)))
		for i := range 2 {
			if st := rig.postInteraction(press); st != http.StatusOK {
				t.Fatalf("press %d: %d, want 200", i, st)
			}
		}
		if n := len(rig.posts()); n != 1 {
			t.Fatalf("a retried press posted %d cards", n)
		}
		if n := rig.metrics.count("interactions", "duplicate"); n != 1 {
			t.Fatalf("interactions/duplicate counted %d times, want 1", n)
		}
	})

	// v5 §4.5: a Confirm binds its requester; anyone else's click files nothing.
	t.Run("another user's click on the Confirm card files nothing", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		card := openConfirm(t, rig, ts, plan, 1)
		if got := pressTask(t, rig, card, "U07GHI"); got != "not_requester" {
			t.Fatalf("a bystander's Confirm: %q", got)
		}
		if e := rig.slack.whispers(); len(e) != 1 || e[0].user != "U07GHI" || e[0].text != chat.NotRequesterLine {
			t.Fatalf("the bystander saw %+v", e)
		}
		rig.broker.mu.Lock()
		n := len(rig.broker.tasks)
		rig.broker.mu.Unlock()
		if n != 0 {
			t.Fatalf("a bystander's Confirm filed %d tasks", n)
		}
	})

	// The signed transport: the Confirm carries the raw click to the broker and nothing else, and the
	// proposal's own controls act only once the broker verified them (R-B3).
	t.Run("events transport forwards the proof and verifies the open-confirm", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		rig.app.Transport = chat.TransportEvents
		proof := &chat.RawProof{Headers: map[string]string{"X-Slack-Signature": "v0=abc"}, Body: []byte("payload=%7B%7D")}
		open := chat.IncomingEvent{Kind: chat.EventAction, Transport: chat.TransportEvents, Ref: chat.ThreadRef{Workspace: "T01ABC", Channel: "C03"},
			Actor: chat.Actor{Workspace: "T01ABC", User: proposalAuthor}, MessageID: ts,
			Action: &chat.ActionClick{ActionID: actionProposalConfirm, Value: proposalValue(intake.Hash(plan), 1), MessageID: ts}}
		if got := rig.app.proposalClick(t.Context(), open); got != "unverified" || len(rig.posts()) != 0 {
			t.Fatalf("an unproved control: %q, %d posts", got, len(rig.posts()))
		}
		open.Proof = proof
		if got := rig.app.proposalClick(t.Context(), open); got != "confirm_posted" {
			t.Fatalf("a verified open-confirm: %q", got)
		}
		rig.broker.mu.Lock()
		verified := len(rig.broker.verified)
		rig.broker.mu.Unlock()
		if verified != 1 {
			t.Fatalf("%d verifies, want the one proved click", verified)
		}
		card := confirmCardPost(t, rig)
		click := taskClick(t, rig, card, proposalAuthor)
		if got := rig.app.proposalClick(t.Context(), click); got != "unverified" {
			t.Fatalf("an unproved confirm:task: %q", got)
		}
		click.Proof = proof
		if got := rig.app.proposalClick(t.Context(), click); got != "filed" {
			t.Fatalf("a proved confirm:task: %q", got)
		}
		rig.broker.mu.Lock()
		tasks := slices.Clone(rig.broker.tasks)
		rig.broker.mu.Unlock()
		if len(tasks) != 1 || tasks[0].Proof == nil || tasks[0].User != "" || tasks[0].Transport != chat.TransportEvents ||
			tasks[0].Handoff != defaultHandoffID || tasks[0].PlanHash != intake.Hash(plan) {
			t.Fatalf("the events filing: %+v", tasks)
		}
	})

	// The title is the planner's, drawn from user text: Slack reads a message's top-level text as
	// mrkdwn, so the Confirm card's fallback is fixed words and the line rides plain_text alone.
	t.Run("a hostile title stays inert on the Confirm card", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		hostile := clonePlan(t, plan)
		hostile.Issues[0].Title = "docs: <!channel> see <https://x.example|y>"
		rig.broker.setPlan(hostile, false, nil)
		p, err := newProposal(hostile, intake.Hash(hostile), proposalAuthor, 1)
		if err != nil {
			t.Fatalf("newProposal: %v", err)
		}
		rig.slack.seed(Message{TS: ts, ThreadTS: proposalThreadTS, User: "U0BOT", Text: "Proposal v1 · " + p.Hash,
			Metadata: metaOf(t, proposalEventType, p)})
		card := openConfirm(t, rig, ts, hostile, 1)
		if strings.Contains(card.text, "<!channel>") || strings.Contains(card.text, "<https://") {
			t.Fatalf("the fallback text carries live markup: %q", card.text)
		}
		for _, b := range cardBlocksOf(t, card) {
			if b.Text != nil && b.Text.Type == "mrkdwn" && strings.Contains(b.Text.Text, "<!channel>") {
				t.Fatalf("a mrkdwn block carries the title: %+v", b)
			}
		}
		if got := makuText(t, card); got != intent.TaskLine(hostile.Repository, hostile.Issues[0].Title) {
			t.Fatalf("maku_text = %q", got)
		}
	})

	// M1: a thread-map write that failed is restored by the next Confirm: the broker answers the same
	// room again, and the map does not hold it yet.
	t.Run("a failed thread-map write is restored by the next Confirm", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		rig.broker.room = "aaaaaaaa"
		card := openConfirm(t, rig, ts, plan, 1)
		rig.threads.putFail = 1
		rig.slack.failProposalUpdates, rig.slack.failPosts = 1, 1 // the proposal stays live: no Filed line lands
		pressTask(t, rig, card, proposalAuthor)
		if _, ok := rig.threads.get("aaaaaaaa"); ok {
			t.Fatal("the failed Put left an entry")
		}
		again := openConfirm(t, rig, ts, plan, 1)
		if got := pressTask(t, rig, again, proposalAuthor); got != "filed" {
			t.Fatalf("the second Confirm: %q", got)
		}
		if th, ok := rig.threads.get("aaaaaaaa"); !ok || th.TS != proposalThreadTS || th.Author != proposalAuthor {
			t.Fatalf("the second Confirm did not restore the thread: %+v %v", th, ok)
		}
	})

	// Bug #8b: a whole plan's secondary rooms are followed in the thread with their author and filer.
	t.Run("a whole plan's rooms are all followed with their author and filer", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		rig.broker.taskResult = &chat.ActionResult{Result: "filed", Room: "aaaaaaaa", Issue: 41, Issues: []chat.FiledIssue{
			{Room: "aaaaaaaa", Issue: 41}, {Room: "bbbbbbbb", Issue: 42}, {Room: "cccccccc", Issue: 43}}}
		card := openConfirm(t, rig, ts, plan, 1)
		if got := pressTask(t, rig, card, proposalAuthor); got != "filed" {
			t.Fatalf("confirm:task: %q", got)
		}
		for _, room := range []string{"aaaaaaaa", "bbbbbbbb", "cccccccc"} {
			if th, ok := rig.threads.get(room); !ok || th.TS != proposalThreadTS || th.Author != proposalAuthor || th.Filer != proposalAuthor {
				t.Fatalf("room %s: %+v %v", room, th, ok)
			}
		}
	})

	// Review Focus 1 through the button: a value whose hash the metadata does not carry binds a plan
	// the message no longer says. Nothing is filed from either, and the message is drawn again from
	// its own metadata — no planner, no broker — so its buttons bind what it shows again.
	t.Run("a button whose hash the message no longer carries re-renders it and files nothing", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		if st := rig.interact(proposalPressOf(t, ts, proposalPresser, actionProposalConfirm,
			proposalValue(fixtureHash, 1))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		if calls := rig.broker.all(); len(calls) != 0 {
			t.Fatalf("a stale button reached the broker: %+v", calls)
		}
		pressSaid(t, rig, proposalPresser, proposalThreadTS, planChangedLine)
		edits := rig.slack.proposalEdits()
		if len(edits) != 1 || edits[0].ts != ts {
			t.Fatalf("the message was not redrawn once: %+v", edits)
		}
		p, ok := edits[0].meta.proposalPayload()
		if !ok || p.Hash != intake.Hash(plan) || p.Rev != 1 {
			t.Fatalf("the redrawn message's payload: %+v (%v)", p, ok)
		}
		if !strings.Contains(string(edits[0].blocks), proposalValue(intake.Hash(plan), 1)) {
			t.Fatalf("the redrawn buttons do not bind the message's own hash: %s", edits[0].blocks)
		}
		if n := rig.metrics.count("interactions", "refused"); n != 1 {
			t.Fatalf("interactions/refused counted %d times, want 1", n)
		}
	})

	// A plan/v1 or a plan edited after it was shown is the broker's plan_changed (/api/chat/tasks
	// answers it for both): nothing is filed and the proposal stays as it is.
	t.Run("a filing the broker answers plan_changed files nothing", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		rig.broker.taskResult = &chat.ActionResult{Result: "plan_changed"}
		card := openConfirm(t, rig, ts, plan, 1)
		if got := pressTask(t, rig, card, proposalAuthor); got != "refused" {
			t.Fatalf("confirm:task: %q", got)
		}
		if e := rig.slack.whispers(); len(e) != 1 || e[0].text != planChangedLine {
			t.Fatalf("the presser saw %+v", e)
		}
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("a refused filing rewrote the proposal %d times", n)
		}
	})
	t.Run("taskConfirm honors configured confirmTTL", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		rig.app.ConfirmTTL = 2 * time.Minute
		card := openConfirm(t, rig, ts, plan, 1)
		click := taskClick(t, rig, card, proposalAuthor)
		click.Action.MessageAt = rig.now.Add(-3 * time.Minute)
		if got := rig.app.proposalClick(t.Context(), click); got != "expired" {
			t.Fatalf("confirm past ConfirmTTL = %q, want expired", got)
		}
		if e := rig.slack.whispers(); len(e) != 1 || !strings.Contains(e[0].text, "expired") {
			t.Fatalf("whispers = %+v", e)
		}
	})

	t.Run("rate_limited under events transport is not silently dropped", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		rig.app.Transport = chat.TransportEvents
		card := openConfirm(t, rig, ts, plan, 1)
		rig.broker.taskResult = &chat.ActionResult{Result: "rate_limited"}
		click := taskClick(t, rig, card, proposalAuthor)
		click.Proof = &chat.RawProof{Headers: map[string]string{"X-Slack-Signature": "v0=abc"}, Body: []byte("payload=%7B%7D")}
		if got := rig.app.proposalClick(t.Context(), click); got != "error" {
			t.Fatalf("rate_limited under events = %q, want error (surfaced to user)", got)
		}
		if e := rig.slack.whispers(); len(e) != 1 || !strings.Contains(e[0].text, "Not filed:") {
			t.Fatalf("rate_limited whispers = %+v", e)
		}
	})
}

// One line per refusal, no oracle about people or repositories, and every one of them an ephemeral
// to the presser: a stale value, a non-maintainer, a message whose metadata no longer holds, a
// channel that no longer serves the plan's repository. No refusal posts a second thread message.
func TestProposalConfirmRefusals(t *testing.T) {
	t.Run("the broker refuses the presser as not a maintainer", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		rig.broker.taskResult = &chat.ActionResult{Result: "not_a_maintainer"}
		card := openConfirm(t, rig, ts, plan, 1)
		if got := pressTask(t, rig, card, proposalAuthor); got != "refused" {
			t.Fatalf("confirm:task: %q", got)
		}
		want := "Not filed: <@" + proposalAuthor + ">'s GitHub account may not start tasks in " + plan.Repository + "; ask a maintainer."
		if e := rig.slack.whispers(); len(e) != 1 || e[0].text != want {
			t.Fatalf("the presser saw %+v, want %q", e, want)
		}
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("a refusal rewrote the message %d times", n)
		}
	})

	t.Run("a message whose metadata no longer holds a proposal", func(t *testing.T) {
		rig, _, _ := proposalAt(t, 1)
		rig.slack.seed(Message{TS: "1729.0003", ThreadTS: proposalThreadTS, User: "U0BOT", Text: "Proposal v1 · " + fixtureHash})
		if st := rig.interact(proposalPressOf(t, "1729.0003", proposalPresser, actionProposalConfirm,
			proposalValue(fixtureHash, 1))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		pressSaid(t, rig, proposalPresser, proposalThreadTS, proposalGoneLine)
		if calls := rig.broker.all(); len(calls) != 0 {
			t.Fatalf("a message with no proposal reached the broker: %+v", calls)
		}
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("a message with no proposal was rewritten %d times", n)
		}
	})

	// Review Focus 3 and CD24: the channel's repository list is a generated value and will change
	// under a live proposal. A Confirm is refused, never filed against a channel that stopped
	// serving the plan's repository.
	t.Run("a channel that stopped serving the plan's repository", func(t *testing.T) {
		rig := newAppRig(t, Channel{Repositories: []string{"Smana/cloud-native-ref"}, MaxCostUSD: 2})
		plan := planFixture(t, "slack-one-issue")
		rig.slack.seed(Message{TS: proposalThreadTS, User: proposalAuthor, Text: "<@U0BOT> " + mentionWords})
		p, err := newProposal(plan, intake.Hash(plan), proposalAuthor, 1)
		if err != nil {
			t.Fatalf("newProposal: %v", err)
		}
		rig.slack.seed(Message{TS: "1729.0002", ThreadTS: proposalThreadTS, User: "U0BOT",
			Text: "Proposal v1 · " + p.Hash, Metadata: metaOf(t, proposalEventType, p)})
		if st := rig.interact(proposalPressOf(t, "1729.0002", proposalPresser, actionProposalConfirm,
			proposalValue(p.Hash, 1))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		want := "Not filed: " + plan.Repository + " isn't served in this channel any more; ask an operator."
		pressSaid(t, rig, proposalPresser, proposalThreadTS, want)
		if calls := rig.broker.all(); len(calls) != 0 {
			t.Fatalf("a re-pointed channel reached the broker: %+v", calls)
		}
	})

	t.Run("a button this family cannot parse", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		value := "v1|proposal|" + strings.Repeat("a", 64) + "|1" // no hash shape: the family's own refusal
		if st := rig.interact(proposalPressOf(t, ts, proposalPresser, actionProposalConfirm, value)); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		pressSaid(t, rig, proposalPresser, proposalThreadTS, proposalButtonLine)
		if calls := rig.broker.all(); len(calls) != 0 {
			t.Fatalf("an unparseable button reached the broker: %+v", calls)
		}
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("an unparseable button rewrote the message %d times", n)
		}
		if n := rig.metrics.count("interactions", "refused"); n != 1 {
			t.Fatalf("interactions/refused counted %d times, want 1", n)
		}
		_ = plan
	})

	// The same hash check the Confirm's own case asserts, here as the one refusal whose message is
	// redrawn: nothing is filed and no planner is called.
	t.Run("the plan changed after the button was drawn", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		if st := rig.interact(proposalPressOf(t, ts, proposalPresser, actionProposalConfirm,
			proposalValue(fixtureHash, 2))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		pressSaid(t, rig, proposalPresser, proposalThreadTS, planChangedLine)
		if n := rig.broker.newIssues(); n != 0 {
			t.Fatalf("a stale button filed %d issues", n)
		}
		edits := rig.slack.proposalEdits()
		if len(edits) != 1 {
			t.Fatalf("%d edits, want the one re-render: %+v", len(edits), edits)
		}
		if p, ok := edits[0].meta.proposalPayload(); !ok || p.Hash != intake.Hash(plan) {
			t.Fatalf("the re-render's payload: %+v (%v)", p, ok)
		}
	})

	// Review Focus 1 again, from the thread's side: an edit in place keeps the ts, so a message the
	// thread has moved past is the one case the ts cannot catch. The press is refused, never filed,
	// and nothing is rewritten — the newer message is the live one and already shows the plan.
	t.Run("a Confirm on a message the thread replaced", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		newer, err := newProposal(plan, intake.Hash(plan), proposalAuthor, 2)
		if err != nil {
			t.Fatalf("newProposal: %v", err)
		}
		rig.slack.seed(Message{TS: "1729.0003", ThreadTS: proposalThreadTS, User: "U0BOT",
			Text: "Proposal v2 · " + newer.Hash, Metadata: metaOf(t, proposalEventType, newer)})
		if st := rig.interact(proposalPressOf(t, ts, proposalPresser, actionProposalConfirm,
			proposalValue(intake.Hash(plan), 1))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		pressSaid(t, rig, proposalPresser, proposalThreadTS, proposalStaleLine)
		if calls := rig.broker.all(); len(calls) != 0 {
			t.Fatalf("a replaced message reached the broker: %+v", calls)
		}
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("a replaced message was rewritten %d times", n)
		}
		if n := rig.metrics.count("interactions", "refused"); n != 1 {
			t.Fatalf("interactions/refused counted %d times, want 1", n)
		}
		if n := rig.metrics.count("interactions", "ignored"); n != 0 {
			t.Fatalf("a press with an answer was counted ignored %d times", n)
		}
	})

	// A thread whose task was filed or cancelled closes to presses too: the message a person pressed
	// may still decode as a proposal (a reposted card's metadata survives the close), so the thread's
	// marker decides, and the presser is told rather than left with silence.
	t.Run("a Confirm on a closed thread", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		rig.slack.seed(Message{TS: "1729.0003", ThreadTS: proposalThreadTS, User: "U0BOT",
			Text:     "Filed #42 for <@" + proposalAuthor + ">; the factory starts it. Room: https://rooms.example/r/26zfnuxm",
			Metadata: metaOf(t, filedEventType, MarkerPayload{Repo: plan.Repository, Room: "26zfnuxm"})})
		if st := rig.interact(proposalPressOf(t, ts, proposalPresser, actionProposalConfirm,
			proposalValue(intake.Hash(plan), 1))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		pressSaid(t, rig, proposalPresser, proposalThreadTS, proposalClosedPressLine)
		if calls := rig.broker.all(); len(calls) != 0 {
			t.Fatalf("a closed thread reached the broker: %+v", calls)
		}
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("a closed thread was rewritten %d times", n)
		}
		if n := rig.metrics.count("interactions", "refused"); n != 1 {
			t.Fatalf("interactions/refused counted %d times, want 1", n)
		}
	})

	// A message the App cannot read: the press is answered as a passing failure, so the press is its
	// own retry, and nothing is filed from a message nobody read.
	t.Run("a message Slack will not answer for", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		rig.slack.msgErr = errors.New("slack is down")
		if st := rig.interact(proposalPressOf(t, ts, proposalPresser, actionProposalConfirm,
			proposalValue(intake.Hash(plan), 1))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		pressSaid(t, rig, proposalPresser, "", proposalUnreadableLine)
		if calls := rig.broker.all(); len(calls) != 0 {
			t.Fatalf("an unreadable message reached the broker: %+v", calls)
		}
		if n := rig.metrics.count("interactions", "error"); n != 1 {
			t.Fatalf("interactions/error counted %d times, want 1", n)
		}
	})
}

// Cancel is the author's and nobody else's, and a cancelled proposal cannot be filed afterwards.
func TestProposalCancel(t *testing.T) {
	t.Run("the author's Cancel closes the proposal in place", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		if st := rig.interact(proposalPressOf(t, ts, proposalAuthor, actionProposalCancel,
			proposalValue(intake.Hash(plan), 1))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		want := "Proposal cancelled by <@" + proposalAuthor + ">; mention me again to plan another."
		edits := rig.slack.proposalEdits()
		if len(edits) != 1 || edits[0].ts != ts || edits[0].channel != "C03" || edits[0].text != want {
			t.Fatalf("the message was not cancelled in place: %+v", edits)
		}
		if string(edits[0].blocks) != "[]" {
			t.Fatalf("the cancelled message's blocks are %q, want an emptied list", edits[0].blocks)
		}
		if edits[0].meta == nil || edits[0].meta.EventType != filedEventType {
			t.Fatalf("the cancelled message's tag: %+v", edits[0].meta)
		}
		if mark, ok := edits[0].meta.markerPayload(); !ok || mark.Repo != plan.Repository || mark.Room != "" {
			t.Fatalf("the cancelled message's marker: %+v %v", mark, ok)
		}
		pressSaid(t, rig, proposalAuthor, proposalThreadTS, want)
		if n := len(rig.broker.all()); n != 0 {
			t.Fatalf("a cancel reached the broker: %+v", rig.broker.all())
		}
		if n := rig.metrics.count("interactions", "cancelled"); n != 1 {
			t.Fatalf("the cancellation was counted %d times", n)
		}
	})

	t.Run("a press by anyone else keeps the buttons", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		if st := rig.interact(proposalPressOf(t, ts, "U07GHI", actionProposalCancel,
			proposalValue(intake.Hash(plan), 1))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		pressSaid(t, rig, "U07GHI", proposalThreadTS, chat.NotAuthorLine)
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("a bystander's cancel rewrote the message %d times", n)
		}
		if live := liveProposals(t, rig.slack); len(live) != 1 || live[0].TS != ts {
			t.Fatalf("the thread has %d live proposals: %+v", len(live), live)
		}
		if n := len(rig.broker.all()); n != 0 {
			t.Fatalf("a bystander's cancel reached the broker: %+v", rig.broker.all())
		}
	})

	// A thread the App cannot read is not a thread it closes: the author is told, the message keeps
	// its buttons, and the press is the retry.
	t.Run("a thread Slack will not answer for", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		rig.slack.threadErr = errors.New("slack is down")
		if st := rig.interact(proposalPressOf(t, ts, proposalAuthor, actionProposalCancel,
			proposalValue(intake.Hash(plan), 1))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		pressSaid(t, rig, proposalAuthor, proposalThreadTS, proposalUnreadableLine)
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("an unreadable thread was rewritten %d times", n)
		}
		if n := rig.metrics.count("interactions", "error"); n != 1 {
			t.Fatalf("interactions/error counted %d times, want 1", n)
		}
	})

	// A Cancel Slack refuses to write leaves the proposal live and its buttons working, and its author
	// is told the one thing to do — never that it was cancelled.
	t.Run("a cancel Slack refuses to write", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		rig.slack.failProposalUpdates = 1
		if st := rig.interact(proposalPressOf(t, ts, proposalAuthor, actionProposalCancel,
			proposalValue(intake.Hash(plan), 1))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		pressSaid(t, rig, proposalAuthor, proposalThreadTS, proposalCancelFailedLine)
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("a refused cancel was recorded as %d edits", n)
		}
		if live := liveProposals(t, rig.slack); len(live) != 1 || live[0].TS != ts {
			t.Fatalf("the thread has %d live proposals: %+v", len(live), live)
		}
		if n := rig.metrics.count("interactions", "error"); n != 1 {
			t.Fatalf("interactions/error counted %d times, want 1", n)
		}
		if n := rig.metrics.count("interactions", "cancelled"); n != 0 {
			t.Fatalf("a refused cancel was counted cancelled %d times", n)
		}
	})
}

// One dispatcher, two families: a proposal action never reaches the approval path, an approval
// action never reaches this one, and an unknown action id is dropped as it is today.
func TestProposalInteractionDispatch(t *testing.T) {
	// CD29: the two families share one door and one set of ids, and neither family's flag gates the
	// other's — a proposal press in a channel that draws no cards is still the proposal's.
	t.Run("a proposal press in a channel without the approvals flag is the proposal's", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		if st := rig.interact(proposalPressOf(t, ts, proposalPresser, actionProposalConfirm,
			proposalValue(intake.Hash(plan), 1))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		if _, ok := rig.lastPost().meta.taskConfirmPayload(); !ok {
			t.Fatalf("no Confirm card: the card branch's flag gated the proposal's")
		}
		if got := rig.broker.decided(); len(got) != 0 {
			t.Fatalf("a proposal press reached the decide route: %+v", got)
		}
	})

	t.Run("an approval press in a channel with proposals on is the card's", func(t *testing.T) {
		rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2, Approvals: true})
		rig.app.AllowUnsignedDecisions = true
		seedCard(t, rig, cardTS, cardApprovalID)
		if st := rig.interact(pressPayload(t, nil)); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		if got := rig.broker.decided(); len(got) != 1 {
			t.Fatalf("the broker was asked to record %+v, want one press", got)
		}
		if n := len(rig.broker.filings()); n != 0 {
			t.Fatalf("a card press filed %d issues", n)
		}
	})

	t.Run("an unknown action id is dropped", func(t *testing.T) {
		rig, _, ts := proposalAt(t, 1)
		if st := rig.interact(proposalPressOf(t, ts, proposalPresser, "factory_unknown", proposalValue(fixtureHash, 1))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		if n := rig.metrics.count("interactions", "ignored"); n != 1 {
			t.Fatalf("interactions/ignored counted %d times, want 1", n)
		}
		if calls := rig.broker.all(); len(calls) != 0 {
			t.Fatalf("an unknown action id reached the broker: %+v", calls)
		}
		if e := rig.slack.whispers(); len(e) != 0 {
			t.Fatalf("an unknown action id said something: %+v", e)
		}
	})

	// The split itself: a value is read inside the family its action id belongs to, so a proposal
	// press carrying a card's value is this family's refusal — one line, no filing, never ignored.
	t.Run("a proposal press carrying an approval's value is the proposal family's refusal", func(t *testing.T) {
		rig, _, ts := proposalAt(t, 1)
		if st := rig.interact(proposalPressOf(t, ts, proposalPresser, actionProposalConfirm,
			cardValue(cardApprovalID, cardBranch))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		pressSaid(t, rig, proposalPresser, proposalThreadTS, proposalButtonLine)
		if n := rig.metrics.count("interactions", "refused"); n != 1 {
			t.Fatalf("interactions/refused counted %d times, want 1", n)
		}
		if n := rig.metrics.count("interactions", "ignored"); n != 0 {
			t.Fatalf("the split dropped a proposal's value as ignored %d times", n)
		}
		if calls := rig.broker.all(); len(calls) != 0 {
			t.Fatalf("a card's value on a proposal button reached the broker: %+v", calls)
		}
	})

	// And the other direction: the card's own case answers a value it cannot read exactly as it
	// always has — 200 ignored, no line, no broker call — never this family's refusal.
	t.Run("an approval press carrying a proposal's value is the card family's", func(t *testing.T) {
		rig := approvalsRig(t)
		seedCard(t, rig, cardTS, cardApprovalID)
		if st := rig.interact(pressPayload(t, func(m map[string]any) {
			m["actions"] = action(actionApprove, proposalValue(fixtureHash, 1))
		})); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		if n := rig.metrics.count("interactions", "ignored"); n != 1 {
			t.Fatalf("interactions/ignored counted %d times, want 1", n)
		}
		if e := rig.slack.whispers(); len(e) != 0 {
			t.Fatalf("the card's case answered a value it cannot read: %+v", e)
		}
		if got := rig.broker.decided(); len(got) != 0 {
			t.Fatalf("a proposal's value on a card reached the decide route: %+v", got)
		}
	})
}

// replannedSlack is the seam a re-plan needs to be put inside one filing: it answers the read a press
// (or a ✅) makes with the message as that person saw it, and then lets an in-place revision land —
// same ts, next rev, another plan — before the filing path reads the thread under the App's edit lock.
type replannedSlack struct {
	*fakeSlack
	once    sync.Once
	inPlace Message
}

func (s *replannedSlack) Message(ctx context.Context, channel, ts string) (Message, error) {
	m, err := s.fakeSlack.Message(ctx, channel, ts)
	s.once.Do(func() { s.seed(s.inPlace) }) // the revision lands in place, at the same ts
	return m, err
}

// A revision is written in place, so a re-plan that lands between the caller's read and the locked
// thread read keeps the ts the press named: only the payload the thread holds says which plan is live
// (CD14, CD20). Neither path files the plan the message no longer shows — the filing path is the one
// place the comparison is made, so both are covered by the same check.
func TestProposalPlanChangedUnderTheLock(t *testing.T) {
	// replanned is the rig with the seam in place: the message at ts gains a revision carrying another
	// plan the first time anything reads it.
	replanned := func(t *testing.T, rig *appRig, plan intake.Plan, ts string) {
		t.Helper()
		next := clonePlan(t, plan)
		next.Issues[0].Title = "docs: the plan the thread's reply produced"
		p, err := newProposal(next, intake.Hash(next), proposalAuthor, 2)
		if err != nil {
			t.Fatalf("newProposal: %v", err)
		}
		rig.app.Slack = &replannedSlack{fakeSlack: rig.slack, inPlace: Message{
			TS: ts, ThreadTS: proposalThreadTS, User: "U0BOT",
			Text: "Proposal v2 · " + p.Hash, Metadata: metaOf(t, proposalEventType, p)}}
	}

	t.Run("a Confirm refuses a plan the thread re-planned under it", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		replanned(t, rig, plan, ts)
		if st := rig.interact(proposalPressOf(t, ts, proposalPresser, actionProposalConfirm,
			proposalValue(intake.Hash(plan), 1))); st != http.StatusOK {
			t.Fatalf("%d, want 200", st)
		}
		pressSaid(t, rig, proposalPresser, proposalThreadTS, planChangedLine)
		if calls := rig.broker.all(); len(calls) != 0 {
			t.Fatalf("the plan moved under the press and %+v was filed", calls)
		}
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("a refused filing rewrote the message %d times", n)
		}
		if n := rig.metrics.count("interactions", "refused"); n != 1 {
			t.Fatalf("interactions/refused counted %d times, want 1", n)
		}
	})
}

// openConfirm presses the Confirm of the proposal at ts as its author and answers the Confirm card
// the press posted.
func openConfirm(t *testing.T, rig *appRig, ts string, plan intake.Plan, rev int) post {
	t.Helper()
	if st := rig.interact(proposalPressOf(t, ts, proposalAuthor, actionProposalConfirm, proposalValue(intake.Hash(plan), rev))); st != http.StatusOK {
		t.Fatalf("open-confirm: %d", st)
	}
	return confirmCardPost(t, rig)
}

// confirmCardPost is the newest Confirm card posted.
func confirmCardPost(t *testing.T, rig *appRig) post {
	t.Helper()
	posts := rig.posts()
	for i := len(posts) - 1; i >= 0; i-- {
		if _, ok := posts[i].meta.taskConfirmPayload(); ok {
			return posts[i]
		}
	}
	t.Fatalf("no Confirm card among %+v (whispers %+v)", posts, rig.slack.whispers())
	return post{}
}

// confirmBlock is one block of a posted card's blocks as Slack reads them.
type confirmBlock struct {
	Type    string `json:"type"`
	BlockID string `json:"block_id"`
	Text    *struct {
		Type, Text string
	} `json:"text"`
	Elements []struct {
		ActionID string `json:"action_id"`
		Value    string `json:"value"`
	} `json:"elements"`
}

func cardBlocksOf(t *testing.T, card post) []confirmBlock {
	t.Helper()
	var bs []confirmBlock
	if err := json.Unmarshal(card.blocks, &bs); err != nil {
		t.Fatalf("blocks: %v", err)
	}
	return bs
}

// makuText is the Confirm card's bound line: the plain_text section the broker reads back.
func makuText(t *testing.T, card post) string {
	t.Helper()
	for _, b := range cardBlocksOf(t, card) {
		if b.BlockID == "maku_text" {
			if b.Type != "section" || b.Text == nil || b.Text.Type != "plain_text" {
				t.Fatalf("maku_text block: %+v", b)
			}
			return b.Text.Text
		}
	}
	t.Fatal("no maku_text block")
	return ""
}

// confirmValue is the confirm:task button's value.
func confirmValue(t *testing.T, card post) string {
	t.Helper()
	for _, b := range cardBlocksOf(t, card) {
		for _, e := range b.Elements {
			if e.ActionID == chat.ActionConfirmTask {
				return e.Value
			}
		}
	}
	t.Fatal("no confirm:task button")
	return ""
}

// taskClick is a confirm:task click on card by user, as the door hands it over.
func taskClick(t *testing.T, rig *appRig, card post, user string) chat.IncomingEvent {
	t.Helper()
	return chat.IncomingEvent{Kind: chat.EventAction, Transport: rig.app.transport(),
		Ref: chat.ThreadRef{Workspace: "T01ABC", Channel: "C03"}, Actor: chat.Actor{Workspace: "T01ABC", User: user}, MessageID: card.ts,
		Action: &chat.ActionClick{ActionID: chat.ActionConfirmTask, Value: confirmValue(t, card), MessageID: card.ts, MessageAt: rig.app.now()}}
}

// pressTask clicks card's Confirm as user and answers the outcome.
func pressTask(t *testing.T, rig *appRig, card post, user string) string {
	t.Helper()
	return rig.app.proposalClick(t.Context(), taskClick(t, rig, card, user))
}
