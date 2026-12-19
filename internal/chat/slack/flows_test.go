// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/intake"
)

// Invariant 8, as the `forge.push` card amends it: no tool and no Slack *reply* approves or steers.
// The App reads no reply in a thread as a command, so the four replies a person would try reach no
// broker and decide nothing, and a ✅ reply files nothing either (v5 R-B3b: only the author's signed
// Confirm files). A thread that holds a card changes none of
// that: its replies and its reactions act on nothing, and only a card's two action ids decide.
func TestSlackNeverDecidesOnAThreadReply(t *testing.T) {
	t.Run("a reply is never a decision", func(t *testing.T) {
		rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
		rig.threads.put("aaaaaaaa", Thread{Channel: "C03", TS: "1729.0001"})
		for _, text := range []string{"approve", "/factory retry", "<@U0BOT> approve aaaaaaaa", "stop"} {
			rig.message("C03", "1729.0001", "U02DEF", text)
		}
		if calls := rig.broker.all(); len(calls) != 0 {
			t.Fatalf("a thread message reached the broker: %+v", calls)
		}
		if d := rig.broker.decided(); len(d) != 0 {
			t.Fatalf("a thread message decided %+v", d)
		}
	})

	// v5 R-B3b: a ✅ reply is a word like any other; it files nothing and decides nothing.
	t.Run("a ✅ reply files nothing", func(t *testing.T) {
		rig, _, _ := proposalSeeded(t)
		rig.reply("U02DEF", "✅")
		rig.broker.mu.Lock()
		filed := len(rig.broker.tasks)
		rig.broker.mu.Unlock()
		if n := len(rig.broker.filings()); n != 0 || filed != 0 {
			t.Fatalf("a ✅ reply filed %d+%d proposals, want none", n, filed)
		}
		if d := rig.broker.decided(); len(d) != 0 {
			t.Fatalf("a ✅ reply decided %+v", d)
		}
	})

	// The amendment's first new case: the thread holds a card, and a reply in it is read no
	// differently — the card's buttons are the surface, its thread is not.
	t.Run("a reply in a card's thread", func(t *testing.T) {
		rig := approvalsRig(t)
		seedCard(t, rig, cardTS, cardApprovalID)
		for _, text := range []string{"approve", "deny", "/factory retry", "<@U0BOT> approve aaaaaaaa"} {
			rig.message("C03", pressThread, "U02DEF", text)
		}
		if calls := rig.broker.all(); len(calls) != 0 {
			t.Fatalf("a reply in a card's thread reached the broker: %+v", calls)
		}
		if d := rig.broker.decided(); len(d) != 0 {
			t.Fatalf("a reply in a card's thread decided %+v", d)
		}
		if u := rig.slack.updatesMade(); len(u) != 0 {
			t.Fatalf("a reply in a card's thread rewrote the card: %+v", u)
		}
	})

	// The amendment's second new case: a reaction on the card's own message is not a press. The
	// card is the bot's message carrying an approval tag, so it is not a draft either: nothing files.
	t.Run("a reaction on the card", func(t *testing.T) {
		rig := approvalsRig(t)
		seedCard(t, rig, cardTS, cardApprovalID)
		for _, reaction := range []string{"white_check_mark", "+1", "thumbsup"} {
			rig.event(`{"type":"reaction_added","user":"U02DEF","reaction":"` + reaction + `","item":{"type":"message","channel":"C03","ts":"` + cardTS + `"}}`)
		}
		if calls := rig.broker.all(); len(calls) != 0 {
			t.Fatalf("a reaction on the card reached the broker: %+v", calls)
		}
		if d := rig.broker.decided(); len(d) != 0 {
			t.Fatalf("a reaction on the card decided %+v", d)
		}
		if e := rig.slack.whispers(); len(e) != 0 {
			t.Fatalf("a reaction on the card was answered: %+v", e)
		}
	})
}

// M5: a mention from a malformed user id, or any event with bot_id, is ignored.
func TestMentionSenderChecks(t *testing.T) {
	rig := newAppRig(t, Channel{Repositories: []string{"Smana/ai-native-ref"}, MaxCostUSD: 2})
	rig.event(`{"type":"app_mention","channel":"C03","user":"u<!channel>","ts":"1729.0001","text":` + jsonString(draftText) + `}`)
	rig.event(`{"type":"app_mention","channel":"C03","user":"U02DEF","bot_id":"B01","ts":"1729.0002","text":` + jsonString(draftText) + `}`)
	rig.event(`{"type":"reaction_added","user":"U02DEF","bot_id":"B01","reaction":"white_check_mark","item":{"type":"message","channel":"C03","ts":"1729.0001"}}`)
	if len(rig.posts()) != 0 || len(rig.broker.all()) != 0 {
		t.Fatal("handled")
	}
}

// M7: a task was filed under a room id that cannot be followed: say so, with no free text.
func TestUnfollowableRoomIsSaid(t *testing.T) {
	rig, plan, ts := proposalAt(t, 1)
	rig.broker.room = "../evil <!channel>"
	card := openConfirm(t, rig, ts, plan, 1)
	if got := pressTask(t, rig, card, proposalAuthor); got != "error" {
		t.Fatalf("confirm:task: %q", got)
	}
	p := rig.lastPost().text
	if !strings.Contains(p, "filed") || !strings.Contains(p, "cannot be followed") || strings.Contains(p, "evil") || strings.Contains(p, "channel>") {
		t.Fatalf("%q", p)
	}
	if len(rig.threads.m) != 0 {
		t.Fatal("an invalid room was mapped")
	}
}

// With proposals on, a bare non-@maku reply in a too-long channel thread stays silent (D7), while
// an explicit @maku mention answers with threadTooLongLine naming no draft.
func TestLongProposalThreadSaysNoDraft(t *testing.T) {
	rig, _, _ := proposalAt(t, 1)
	rig.slack.seed(Message{TS: "1729.0003", ThreadTS: proposalThreadTS, User: "U0BOT", Text: "Filed #42",
		Metadata: metaOf(t, filedEventType, MarkerPayload{Repo: "Smana/ai-native-ref", Room: "26zfnuxm"})})
	rig.slack.threadErr = ErrThreadTooLong
	rig.replySaid("U02DEF", "1729.9001", "status")
	if len(rig.posts()) != 0 {
		t.Fatalf("bare reply on too-long channel thread posted %+v, want silence", rig.posts())
	}
	rig.threadMention("U02DEF", "1729.9002", "status")
	if p := rig.lastPost(); p.text != threadTooLongLine || strings.Contains(p.text, "draft") {
		t.Fatalf("the mention got %q, want %q", p.text, threadTooLongLine)
	}
	if got := rig.metrics.count("events", "refused"); got != 1 {
		t.Fatalf("events/refused counted %d times, want 1", got)
	}
}

// CD1 and the Slack journey: with proposals on, a mention in plain words is planned by the broker and
// posted as one proposal — the App parses no repository line, guesses no repository and files nothing.
func TestMentionProposes(t *testing.T) {
	t.Run("a mention in plain words is planned and posted as one proposal", func(t *testing.T) {
		rig, plan := withProposals(t)
		rig.mention("C03", "1729.0001", "<@U0BOT> "+mentionWords)

		posts := rig.posts()
		if len(posts) != 1 {
			t.Fatalf("%d posts, want the one proposal: %+v", len(posts), posts)
		}
		p := posts[0]
		if p.channel != "C03" || p.thread != "1729.0001" || len(p.blocks) == 0 {
			t.Fatalf("the proposal is not one card in the mention's thread: %+v", p)
		}
		if p.meta == nil || p.meta.EventType != proposalEventType {
			t.Fatalf("the message's tag: %+v", p.meta)
		}
		prop, ok := p.meta.proposalPayload()
		if !ok || prop.Rev != 1 || prop.Author != "U02DEF" || prop.Hash != intake.Hash(plan) {
			t.Fatalf("the message's payload: %+v (%v)", prop, ok)
		}
		for _, want := range []string{plan.Repository, plan.Issues[0].Title, actionProposalConfirm, actionProposalCancel} {
			if !strings.Contains(string(p.blocks), want) {
				t.Fatalf("the blocks do not carry %q: %s", want, p.blocks)
			}
		}

		// The call is intake_plan's contract: the requester's own words, the channel's repositories
		// as the candidate set, the App's principal and the channel's ceiling. No repository the App
		// picked, and no context it does not have — a mention is the person's words alone (CD1).
		calls := rig.broker.handoffCalls()
		if len(calls) != 1 {
			t.Fatalf("%d handoff calls, want one", len(calls))
		}
		want := HandoffRequest{Text: mentionWords, OnBehalfOf: "slack:T01ABC/U02DEF",
			Candidates: []string{"Smana/ai-native-ref", "Smana/cloud-native-ref"}, CeilingUSD: 2}
		if !reflect.DeepEqual(calls[0], want) {
			t.Fatalf("the handoff request is %+v, want %+v", calls[0], want)
		}
		if n := len(rig.broker.all()); n != 1 { // the handoff, and nothing else: no draft, no filing
			t.Fatalf("%d broker calls, want the handoff alone: %+v", n, rig.broker.all())
		}
		if got := rig.metrics.count("events", "proposed"); got != 1 {
			t.Fatalf("the proposal went uncounted: %d", got)
		}
	})

}

// A thread is the kind it started as. The planner went away after a proposal was posted: a reply
// cannot re-plan it, and a mention there plans nothing beside it — both say the same line, which
// names the two ways left.
func TestProposalThreadWithoutPlanner(t *testing.T) {
	t.Run("a proposal thread whose planner went away plans nothing", func(t *testing.T) {
		rig, _, _ := proposalAt(t, 1)
		rig.broker.handoffErr = ErrUnknownTool
		rig.replySaid("U02DEF", "1729.9001", "it belongs in owner/docs")
		if p := rig.lastPost(); p.text != planUnsupported || p.meta != nil {
			t.Fatalf("the reply got %+v, want %q", p, planUnsupported)
		}
		rig.mention("C03", proposalThreadTS, "<@U0BOT> Smana/ai-native-ref docs: fix a dead link")
		posts := rig.posts()
		if len(posts) != 2 || posts[1].text != planUnsupported || posts[1].meta != nil {
			t.Fatalf("the mention got %+v, want the one line %q", posts, planUnsupported)
		}
		if n := len(rig.broker.calls); n != 2 { // the two handoffs asked for
			t.Fatalf("%d broker calls, want the two handoff calls: %+v", n, rig.broker.all())
		}
		if got := rig.metrics.count("events", "refused"); got != 2 {
			t.Fatalf("events/refused counted %d times, want 2", got)
		}
	})

	t.Run("a reply in a proposal thread re-plans in place", func(t *testing.T) {
		rig, _, ts := proposalAt(t, 1)
		rig.replySaid("U02DEF", "1729.9001", "Acceptance: the link resolves")
		if n := len(rig.posts()); n != 0 {
			t.Fatalf("%d posts: the reply did not re-plan in place", n)
		}
		if edits := rig.slack.proposalEdits(); len(edits) != 1 || edits[0].ts != ts {
			t.Fatalf("the proposal was not re-planned in place: %+v", edits)
		}
	})
}

// The refusals a person actually meets, one fixed line each, and the one that names where to go
// instead: a private repository, a model that is down, a plan too large, more than one issue.
func TestProposalRefusals(t *testing.T) {
	for _, tc := range []struct {
		name    string
		setup   func(t *testing.T, b *stubBroker)
		want    string
		outcome string
	}{
		{
			name: "a private repository points at the coding agent",
			setup: func(_ *testing.T, b *stubBroker) {
				b.handoffErr = Refused("private_repository_unsupported: the planner's internal route is not configured, and this repository is not public; configure human.intake.plan.internal to plan private repositories, or file the issue on GitHub")
			},
			want:    "Not proposed: the planner's internal route is not configured for private repositories; ask an operator to enable human.intake.plan.internal, or file the issue on GitHub.",
			outcome: "refused",
		},
		{
			name: "planner_unavailable says when to mention again",
			setup: func(_ *testing.T, b *stubBroker) {
				b.handoffErr = Refused("planner_unavailable: the plan service is unavailable; try again later")
			},
			want:    "Not proposed: the plan service is unavailable; mention me again in a minute.",
			outcome: "error", // a passing failure: the person's fix is to mention again
		},
		{
			name: "planner_timeout has its own line",
			setup: func(_ *testing.T, b *stubBroker) {
				b.handoffErr = Refused("planner_timeout: the plan service did not answer inside its deadline; try again")
			},
			want:    "Not proposed: the plan service did not answer in time; mention me again in a minute.",
			outcome: "error",
		},
		{
			name: "planner_invalid has its own line",
			setup: func(_ *testing.T, b *stubBroker) {
				b.handoffErr = Refused("planner_invalid: the plan is not the shape the contract asks for (issues: 0, the contract asks for 1 to 3); ask again")
			},
			want:    "Not proposed: the plan service answered something that is not a plan; mention me again, or hand it off from your coding agent.",
			outcome: "refused",
		},
		{
			name: "daily_plans_reached has its own line",
			setup: func(_ *testing.T, b *stubBroker) {
				b.handoffErr = Refused("daily_plans_reached: you have used today's plans; the cap resets at 00:00 UTC")
			},
			want:    "Not proposed: you have used today's plans; mention me again after 00:00 UTC, or hand it off from your coding agent.",
			outcome: "refused",
		},
		{
			name: "an unknown refusal is shown as the broker gave it",
			setup: func(_ *testing.T, b *stubBroker) {
				b.handoffErr = Refused(`invalid_class: the class is not one this broker's config defines (issue 1: class "nope")`)
			},
			want:    `Not proposed: invalid_class: the class is not one this broker's config defines (issue 1: class "nope")`,
			outcome: "refused",
		},
		{
			name: "a plan with two issues is refused whole",
			setup: func(t *testing.T, b *stubBroker) {
				plan := clonePlan(t, b.storedPlan)
				second := plan.Issues[0]
				second.Index, second.DependsOn = 2, []int{1}
				plan.Issues = append(plan.Issues, second)
				b.setPlan(plan, false, nil)
			},
			want:    "Proposal not posted: this plan covers 2 issues and Slack files one: use your coding agent or New task on https://rooms.example.",
			outcome: "multi_issue",
		},
		{
			name: "a plan over 7 KiB is refused whole",
			setup: func(t *testing.T, b *stubBroker) {
				plan := clonePlan(t, b.storedPlan)
				plan.Issues[0].Body = strings.Repeat("a", maxProposalPlanBytes)
				b.setPlan(plan, false, nil)
			},
			want:    "Proposal not posted: the plan is too long for Slack; use your coding agent or the web UI.",
			outcome: "too_large",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig, _ := withProposals(t)
			tc.setup(t, rig.broker)
			rig.mention("C03", "1729.0001", "<@U0BOT> "+mentionWords)
			posts := rig.posts()
			if len(posts) != 1 || posts[0].text != tc.want || posts[0].meta != nil {
				t.Fatalf("the thread says %+v, want one line %q and no metadata", posts, tc.want)
			}
			if n := len(rig.broker.handoffCalls()); n != 1 {
				t.Fatalf("%d handoff calls, want the one the refusal came from", n)
			}
			if n := len(rig.broker.filings()); n != 0 {
				t.Fatalf("a refused plan filed %d issues", n)
			}
			if got := rig.metrics.count("events", tc.outcome); got != 1 {
				t.Fatalf("the refusal was counted %d times as %q", got, tc.outcome)
			}
		})
	}

	// The bound is measured on the planner's input, not on the HTTP body: a request past intake_plan's
	// 16 KiB is refused here, before the broker is called at all.
	t.Run("a request past 16 KiB is refused before the planner is called", func(t *testing.T) {
		rig, _ := withProposals(t)
		rig.mention("C03", "1729.0001", "<@U0BOT> "+strings.Repeat("a", maxProposalRequestBytes+1))
		posts := rig.posts()
		if len(posts) != 1 || posts[0].text != RequestedTextTooLong.Error() || posts[0].meta != nil {
			t.Fatalf("the thread says %+v, want %q", posts, RequestedTextTooLong.Error())
		}
		if n := len(rig.broker.handoffCalls()); n != 0 {
			t.Fatalf("%d handoff calls for an oversized request", n)
		}
		if got := rig.metrics.count("events", "too_large"); got != 1 {
			t.Fatalf("the refusal was counted %d times as too_large", got)
		}
	})

	// The idempotency key is the thread, so a thread whose task is filed plans nothing more: the line
	// names the room the marker holds, which is the one place a closed thread says where it went.
	t.Run("a thread that already filed its issue names the room", func(t *testing.T) {
		rig, _ := withProposals(t)
		rig.slack.seed(Message{TS: "1729.0002", ThreadTS: "1729.0001", User: "U0BOT",
			Text:     "Filed #42 for <@U02DEF>; the factory starts it. Room: https://rooms.example/r/26zfnuxm",
			Metadata: metaOf(t, filedEventType, MarkerPayload{Repo: "Smana/ai-native-ref", Room: "26zfnuxm"})})
		rig.mention("C03", "1729.0001", "<@U0BOT> "+mentionWords)
		want := "Not proposed: this thread's task is already filed, in room https://rooms.example/r/26zfnuxm; start a new mention for another."
		if p := rig.lastPost(); p.text != want || p.meta != nil {
			t.Fatalf("%q, want %q", p.text, want)
		}
		if n := len(rig.broker.handoffCalls()); n != 0 {
			t.Fatalf("a closed thread planned %d times", n)
		}
	})

	// CD18: a degraded plan is the composer's template, and the proposal says so in its header — the
	// person is never left to believe a planner read the request.
	t.Run("a degraded plan posts, and its header says it is a template", func(t *testing.T) {
		rig, plan := withProposals(t)
		rig.broker.setPlan(plan, true, nil)
		rig.mention("C03", "1729.0001", "<@U0BOT> "+mentionWords)
		posts := rig.posts()
		if len(posts) != 1 || len(posts[0].blocks) == 0 {
			t.Fatalf("%d posts, want the one proposal: %+v", len(posts), posts)
		}
		if !strings.Contains(string(posts[0].blocks), "template draft: the plan service is unavailable") {
			t.Fatalf("the header does not say the plan is a template: %s", posts[0].blocks)
		}
		prop, ok := posts[0].meta.proposalPayload()
		if !ok || !prop.Degraded {
			t.Fatalf("the payload does not carry the label a restart reads: %+v (%v)", prop, ok)
		}
	})
}

// CD7 and CD14: a reply is the same message's next revision, with the sections that moved marked and
// the header saying a new confirmation is required; five replies are still one message.
func TestReplyReplansInPlace(t *testing.T) {
	t.Run("a reply re-plans the one message and marks what moved", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		moved := clonePlan(t, plan)
		moved.Repository = "Smana/cloud-native-ref" // the channel's other repository: what the reply named
		rig.broker.setNextPlan(moved, false)
		rig.replySaid("U02DEF", "1729.9001", "it belongs in owner/docs")

		if n := len(rig.posts()); n != 0 {
			t.Fatalf("%d posts: a re-plan edits the message, it does not post beside it", n)
		}
		edits := rig.slack.proposalEdits()
		if len(edits) != 1 || edits[0].ts != ts || edits[0].channel != "C03" {
			t.Fatalf("the proposal was not edited in place: %+v", edits)
		}
		next, ok := edits[0].meta.proposalPayload()
		if !ok || next.Rev != 2 || next.Hash != intake.Hash(moved) || next.Author != "U02DEF" {
			t.Fatalf("the edit's payload: %+v (%v)", next, ok)
		}
		if next.Hash == intake.Hash(plan) {
			t.Fatal("the reply did not move the plan")
		}
		// The material set moved, so the section a click would file differently is marked and the
		// header asks for a new confirmation (CD14, CD27).
		if !strings.Contains(string(edits[0].blocks), "*Repository ‹changed›*") {
			t.Fatalf("the repository section is not marked: %s", edits[0].blocks)
		}
		if !strings.Contains(string(edits[0].blocks), "requires a new confirmation") {
			t.Fatalf("the header does not ask for a new confirmation: %s", edits[0].blocks)
		}
		// Handoff continues by id and answer: the App holds no plan and sends no reconstructed history.
		calls := rig.broker.handoffCalls()
		if len(calls) != 1 {
			t.Fatalf("%d handoff calls, want one", len(calls))
		}
		want := HandoffRequest{ID: defaultHandoffID, Answer: "it belongs in owner/docs",
			OnBehalfOf: "slack:T01ABC/U02DEF", CeilingUSD: 2}
		if !reflect.DeepEqual(calls[0], want) {
			t.Fatalf("the handoff request is %+v, want %+v", calls[0], want)
		}
		if n := len(rig.broker.filings()); n != 0 {
			t.Fatalf("a re-plan filed %d issues", n)
		}
		if live := liveProposals(t, rig.slack); len(live) != 1 || live[0].TS != ts {
			t.Fatalf("the thread has %d live proposals: %+v", len(live), live)
		}
		if got := rig.metrics.count("events", "updated"); got != 1 {
			t.Fatalf("the re-plan was counted %d times as updated", got)
		}
	})

	t.Run("five replies are still one message", func(t *testing.T) {
		rig, _, ts := proposalAt(t, 1)
		for i := 1; i <= 5; i++ {
			rig.replySaid("U02DEF", fmt.Sprintf("1729.900%d", i), fmt.Sprintf("and the table, note %d", i))
		}
		if n := len(rig.posts()); n != 0 {
			t.Fatalf("%d posts: five replies posted beside the proposal", n)
		}
		edits := rig.slack.proposalEdits()
		if len(edits) != 5 {
			t.Fatalf("%d edits, want one per reply: %+v", len(edits), edits)
		}
		for i, e := range edits {
			p, ok := e.meta.proposalPayload()
			if !ok || p.Rev != i+2 || e.ts != ts {
				t.Fatalf("edit %d is %+v (%v) on %q", i, p, ok, e.ts)
			}
		}
		if live := liveProposals(t, rig.slack); len(live) != 1 || live[0].TS != ts {
			t.Fatalf("the thread has %d live proposals: %+v", len(live), live)
		}
		if n := len(rig.broker.filings()); n != 0 {
			t.Fatalf("five revisions filed %d issues", n)
		}
	})

	// Review Focus 1, reached through the reply: an edit Slack refuses is reposted and the message it
	// replaced is made inert, so the thread still holds one live proposal and one set of buttons.
	t.Run("an edit Slack refuses is reposted, and the thread still holds one proposal", func(t *testing.T) {
		rig, plan, ts := proposalAt(t, 1)
		moved := clonePlan(t, plan)
		moved.Repository = "Smana/cloud-native-ref"
		rig.broker.setNextPlan(moved, false)
		rig.slack.failProposalUpdates = 1
		rig.replySaid("U02DEF", "1729.9001", "it belongs in owner/docs")

		posts := rig.posts()
		if len(posts) != 1 {
			t.Fatalf("%d posts, want the repost beside the card it replaced", len(posts))
		}
		if p, ok := posts[0].meta.proposalPayload(); !ok || p.Rev != 2 || p.Hash != intake.Hash(moved) {
			t.Fatalf("the repost's payload: %+v (%v)", p, ok)
		}
		var inert []post
		for _, u := range rig.slack.updatesMade() {
			if u.ts == ts {
				inert = append(inert, u)
			}
		}
		if len(inert) != 1 || inert[0].text != proposalReplacedLine || string(inert[0].blocks) != "[]" {
			t.Fatalf("the replaced card: %+v", inert)
		}
		if live := liveProposals(t, rig.slack); len(live) != 1 || live[0].TS != posts[0].ts {
			t.Fatalf("the thread has %d live proposals: %+v", len(live), live)
		}
		if got := rig.metrics.count("events", "reposted"); got != 1 {
			t.Fatalf("the repost was counted %d times", got)
		}
	})
}

// Review Focus 2: two replies inside one re-plan serialise on the App's edit lock; the thread ends
// with one message carrying the last plan at revision N+2, and neither word is lost from the
// planner's context — the second reply's re-plan reads the thread again under the lock.
func TestReplySerialised(t *testing.T) {
	rig, plan, ts := proposalAt(t, 1)
	seen := 0
	rig.broker.handoffAnswer = func(in HandoffRequest) intake.Plan {
		seen++
		next := plan
		next.Issues = append([]intake.Issue(nil), plan.Issues...)
		next.Issues[0].Title = fmt.Sprintf("docs: planned from %d replies (%s)", seen, in.Answer)
		return next
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	rig.broker.handoffGate = func() { once.Do(func() { close(entered); <-release }) } // the first plan blocks

	const first, second = "it belongs in owner/docs", "and the acceptance check is one click"
	rig.slack.seed(Message{TS: "1729.9001", ThreadTS: proposalThreadTS, User: "U02DEF", Text: first})
	// The waits are bounded so a reply that stopped re-planning fails this test instead of hanging it.
	bounded, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	outcomes := make(chan string, 2)
	go func() { outcomes <- rig.app.reply(bounded, replyEvent("U02DEF", "1729.9001", first)) }()
	select {
	case <-entered: // the first re-plan is inside the planner, holding the lock
	case <-bounded.Done():
		t.Fatal("the first re-plan never reached the planner: a reply no longer re-plans")
	}
	// The second reply lands while the first plan is in flight: its re-plan's read is after the first
	// one's write, so its revision is 3 and the message shows the second plan.
	rig.slack.seed(Message{TS: "1729.9002", ThreadTS: proposalThreadTS, User: "U02DEF", Text: second})
	go func() { outcomes <- rig.app.reply(bounded, replyEvent("U02DEF", "1729.9002", second)) }()
	close(release)
	for range 2 {
		select {
		case code := <-outcomes:
			if code != "updated" {
				t.Fatalf("a re-plan answered %q, want updated", code)
			}
		case <-bounded.Done():
			t.Fatal("a re-plan never finished")
		}
	}

	calls := rig.broker.handoffCalls()
	if len(calls) != 2 {
		t.Fatalf("%d handoff calls, want two: %+v", len(calls), calls)
	}
	if calls[0].ID != defaultHandoffID || calls[0].Answer != first {
		t.Fatalf("first handoff continuation: %+v", calls[0])
	}
	if calls[1].ID != defaultHandoffID || calls[1].Answer != second {
		t.Fatalf("second handoff continuation: %+v", calls[1])
	}

	edits := rig.slack.proposalEdits()
	if len(edits) != 2 || edits[0].ts != ts || edits[1].ts != ts {
		t.Fatalf("the edits: %+v", edits)
	}
	second2, ok := edits[0].meta.proposalPayload()
	if !ok || second2.Rev != 2 {
		t.Fatalf("the first edit's revision: %+v (%v)", second2, ok)
	}
	last, ok := edits[1].meta.proposalPayload()
	if !ok || last.Rev != 3 || !strings.Contains(edits[1].text, "docs: planned from 2 replies ("+second+")") {
		t.Fatalf("the last edit holds %+v (%v), text %q", last, ok, edits[1].text)
	}
	if live := liveProposals(t, rig.slack); len(live) != 1 || live[0].TS != ts {
		t.Fatalf("the thread has %d live proposals: %+v", len(live), live)
	}
}

// CD14's bound, and the rules the draft path already has: over maxProposalRevisions the thread says to
// confirm, only the proposal's author's replies edit it, a closed thread is never edited, and a
// deployment that closed the switch re-plans nothing.
func TestReplyBounds(t *testing.T) {
	t.Run("a thread at the revision cap says to confirm", func(t *testing.T) {
		rig, _, _ := proposalAt(t, maxProposalRevisions)
		rig.replySaid("U02DEF", "1729.9001", "one more change")
		if p := rig.lastPost(); p.text != replyPlannedMost || p.meta != nil {
			t.Fatalf("%q, want %q", p.text, replyPlannedMost)
		}
		if n := len(rig.broker.handoffCalls()); n != 0 {
			t.Fatalf("a capped thread planned %d times", n)
		}
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("a capped thread was edited %d times", n)
		}
	})

	// The planner's text on a re-plan is the thread's first message, so the 16 KiB bound that guards a
	// mention guards it too (CD1): a thread rooted in the mention that planned it, and a thread rooted
	// in someone else's message the mention was typed into, both refuse before the broker is called —
	// a plan drawn from part of a request is a plan nobody read.
	t.Run("an overlong parent mention is refused before the planner", func(t *testing.T) {
		rig, _, _ := proposalAt(t, 1)
		rig.slack.seed(Message{TS: proposalThreadTS, User: "U02DEF",
			Text: "<@U0BOT> " + strings.Repeat("a", maxProposalRequestBytes+1)})
		rig.replySaid("U02DEF", "1729.9001", "it belongs in owner/docs")
		if p := rig.lastPost(); p.text != RequestedTextTooLong.Error() || p.meta != nil {
			t.Fatalf("the thread says %+v, want %q", p, RequestedTextTooLong.Error())
		}
		if n := len(rig.broker.handoffCalls()); n != 0 {
			t.Fatalf("an oversized request planned %d times", n)
		}
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("an oversized request edited the proposal %d times", n)
		}
		if got := rig.metrics.count("events", "too_large"); got != 1 {
			t.Fatalf("the refusal was counted %d times as too_large", got)
		}
	})

	t.Run("an overlong thread root is refused before the planner", func(t *testing.T) {
		rig, _, _ := proposalAt(t, 1)
		// A thread the mention was typed into: its root is the other person's message, and nothing
		// bounded it when they wrote it.
		rig.slack.seed(Message{TS: proposalThreadTS, User: "U07GHI",
			Text: strings.Repeat("a pasted log line\n", maxProposalRequestBytes/len("a pasted log line\n")+1)})
		rig.replySaid("U02DEF", "1729.9001", "it belongs in owner/docs")
		if p := rig.lastPost(); p.text != RequestedTextTooLong.Error() || p.meta != nil {
			t.Fatalf("the thread says %+v, want %q", p, RequestedTextTooLong.Error())
		}
		if n := len(rig.broker.handoffCalls()); n != 0 {
			t.Fatalf("an oversized thread root planned %d times", n)
		}
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("an oversized thread root edited the proposal %d times", n)
		}
		if got := rig.metrics.count("events", "too_large"); got != 1 {
			t.Fatalf("the refusal was counted %d times as too_large", got)
		}
	})

	// v5 §4.5: someone else's reply changes nothing, and they alone are told to start their own.
	t.Run("a reply that is not the author's is told so, alone", func(t *testing.T) {
		rig, _, _ := proposalAt(t, 1)
		rig.replySaid("U07GHI", "1729.9001", "it belongs in owner/docs")
		if n := len(rig.posts()); n != 0 {
			t.Fatalf("someone else's reply was answered in the thread: %+v", rig.posts())
		}
		if e := rig.slack.whispers(); len(e) != 1 || e[0].user != "U07GHI" || e[0].text != chat.NotAuthorLine {
			t.Fatalf("the replier saw %+v", e)
		}
		if n := len(rig.broker.handoffCalls()); n != 0 {
			t.Fatalf("someone else's reply planned %d times", n)
		}
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("someone else's reply edited the proposal %d times", n)
		}
		if got := rig.metrics.count("events", "not_author"); got != 1 {
			t.Fatalf("the reply was counted %d times as not_author", got)
		}
	})

	t.Run("a closed thread is never edited and stays silent without @maku", func(t *testing.T) {
		rig, _, _ := proposalAt(t, 1)
		rig.slack.seed(Message{TS: "1729.0003", ThreadTS: proposalThreadTS, User: "U0BOT",
			Text:     "Filed #42 for <@U02DEF>; the factory starts it. Room: https://rooms.example/r/26zfnuxm",
			Metadata: metaOf(t, filedEventType, MarkerPayload{Repo: "Smana/ai-native-ref", Room: "26zfnuxm"})})
		rig.replySaid("U02DEF", "1729.9001", "it belongs in owner/docs")
		if n := len(rig.slack.proposalEdits()); n != 0 {
			t.Fatalf("a filed thread was edited: %+v", rig.slack.proposalEdits())
		}
		// D7: a filed channel thread stays silent on human replies without @maku.
		if posts := rig.posts(); len(posts) != 0 {
			t.Fatalf("a filed thread answered without @maku: %+v", posts)
		}
		if n := len(rig.broker.handoffCalls()); n != 0 {
			t.Fatalf("a filed thread planned %d times", n)
		}
		if n := len(rig.broker.intents); n != 0 {
			t.Fatalf("a filed thread classified %d times", n)
		}
		if got := rig.metrics.count("events", "ignored"); got != 1 {
			t.Fatalf("the silent reply was counted %d times as ignored", got)
		}
	})

}

// The context intake_plan is given is the requester's own words: the parent is the request and not a
// reply, the App's messages are not words at all, a bystander's reply is not the requester's, and the
// 4 KiB bound keeps the most recent replies whole and cuts an oversized one rather than dropping it.
func TestFollowUps(t *testing.T) {
	const bot, author = "U0BOT", "U02DEF"
	msgs := []Message{
		{TS: "1.1", User: author, Text: "<@U0BOT> the install link is dead"},
		{TS: "1.2", ThreadTS: "1.1", User: bot, Text: "Proposal v1 · sha256:…"},
		{TS: "1.3", ThreadTS: "1.1", User: author, Text: "  it belongs in owner/docs  "},
		{TS: "1.4", ThreadTS: "1.1", User: "U07GHI", Text: "and while you are there, ship it"},
		{TS: "1.5", ThreadTS: "1.1", User: author, Text: "the acceptance check is one click"},
	}
	if got, want := followUps(msgs, "1.1", bot, author, maxProposalContextBytes),
		"Reply 1: it belongs in owner/docs\nReply 2: the acceptance check is one click"; got != want {
		t.Fatalf("the context is %q, want %q", got, want)
	}
	// The bound keeps the most recent whole replies: the oldest goes first.
	last := "Reply 1: the acceptance check is one click"
	if got := followUps(msgs, "1.1", bot, author, len(last)); got != last {
		t.Fatalf("the trimmed context is %q, want %q", got, last)
	}
	// One reply larger than the whole bound is cut to it, never dropped: it is the word the re-plan
	// was asked for. Nothing longer than the bound ever leaves here.
	long := []Message{
		{TS: "1.1", User: author, Text: "the link"},
		{TS: "1.2", ThreadTS: "1.1", User: author, Text: strings.Repeat("a", 64)},
	}
	if got := followUps(long, "1.1", bot, author, 32); len(got) != 32 || !strings.HasPrefix(got, "Reply 1: aaa") {
		t.Fatalf("an oversized reply: %q (%d bytes)", got, len(got))
	}
	// No replies at all is no context: the thread's opening message is the request, never a reply.
	if got := followUps(msgs[:1], "1.1", bot, author, maxProposalContextBytes); got != "" {
		t.Fatalf("a thread with no reply has the context %q", got)
	}
}

// CD7 and Review Focus 1: a thread holds one live proposal, so a second mention revises the message it
// already has instead of posting a second card whose buttons bind another hash.
func TestSecondMentionUpdatesTheProposal(t *testing.T) {
	// revised changes the plan the planner answers with, so the update has something material to mark.
	revised := func(t *testing.T, b *stubBroker) intake.Plan {
		t.Helper()
		plan := clonePlan(t, b.storedPlan)
		plan.Issues[0].Title = "docs: the install link points at the page it moved to"
		b.setNextPlan(plan, false)
		return plan
	}

	t.Run("a second mention is the same message's next revision", func(t *testing.T) {
		rig, _ := withProposals(t)
		rig.mention("C03", "1729.0001", "<@U0BOT> "+mentionWords)
		first := rig.lastPost()
		plan := revised(t, rig.broker)
		rig.mention("C03", "1729.0001", "<@U0BOT> the install link still points at the moved page")

		if n := len(rig.posts()); n != 1 {
			t.Fatalf("%d posts: a second mention posted a second proposal", n)
		}
		edits := rig.slack.proposalEdits()
		if len(edits) != 1 || edits[0].ts != first.ts || edits[0].channel != "C03" {
			t.Fatalf("the live proposal was not edited in place: %+v", edits)
		}
		prop, ok := edits[0].meta.proposalPayload()
		if !ok || prop.Rev != 2 || prop.Hash != intake.Hash(plan) {
			t.Fatalf("the edit's payload: %+v (%v)", prop, ok)
		}
		if !strings.Contains(edits[0].text, plan.Issues[0].Title) {
			t.Fatalf("the revised message does not show the new plan: %q", edits[0].text)
		}
		if live := liveProposals(t, rig.slack); len(live) != 1 || live[0].TS != first.ts {
			t.Fatalf("the thread has %d live proposals: %+v", len(live), live)
		}
		if n := len(rig.broker.filings()); n != 0 {
			t.Fatalf("a revision filed %d issues", n)
		}
		if got := rig.metrics.count("events", "updated"); got != 1 {
			t.Fatalf("the revision went uncounted: %d", got)
		}
	})

	t.Run("an edit Slack refuses is reposted, and the old card is made inert", func(t *testing.T) {
		rig, _ := withProposals(t)
		rig.mention("C03", "1729.0001", "<@U0BOT> "+mentionWords)
		first := rig.lastPost()
		plan := revised(t, rig.broker)
		rig.slack.failProposalUpdates = 1
		rig.mention("C03", "1729.0001", "<@U0BOT> the install link still points at the moved page")

		posts := rig.posts()
		if len(posts) != 2 {
			t.Fatalf("%d posts, want the repost beside the card it replaced", len(posts))
		}
		newest := posts[1]
		if p, ok := newest.meta.proposalPayload(); !ok || p.Rev != 2 || p.Hash != intake.Hash(plan) {
			t.Fatalf("the repost's payload: %+v (%v)", p, ok)
		}
		// The replaced card keeps its place in the thread and loses its buttons, so no click binds a
		// hash its metadata no longer holds.
		var inert []post
		for _, u := range rig.slack.updatesMade() {
			if u.ts == first.ts {
				inert = append(inert, u)
			}
		}
		if len(inert) != 1 || inert[0].text != proposalReplacedLine || string(inert[0].blocks) != "[]" {
			t.Fatalf("the replaced card: %+v", inert)
		}
		if live := liveProposals(t, rig.slack); len(live) != 1 || live[0].TS != newest.ts {
			t.Fatalf("the thread has %d live proposals: %+v", len(live), live)
		}
		if n := len(rig.broker.filings()); n != 0 {
			t.Fatalf("a revision filed %d issues", n)
		}
	})

	// The cap is the thread's, not a mention's, so the reply flow's re-plan meets the same line.
	t.Run("a thread at the revision cap refuses another revision", func(t *testing.T) {
		rig, plan := withProposals(t)
		full, err := newProposal(plan, intake.Hash(plan), "U02DEF", maxProposalRevisions)
		if err != nil {
			t.Fatalf("newProposal: %v", err)
		}
		rig.slack.seed(Message{TS: "1729.0002", ThreadTS: "1729.0001", User: "U0BOT", Text: "Proposal v40",
			Metadata: metaOf(t, proposalEventType, full)})
		rig.mention("C03", "1729.0001", "<@U0BOT> "+mentionWords)
		want := "Not proposed: this thread has all the revisions one proposal may have; confirm it, or start a new mention."
		if p := rig.lastPost(); p.text != want || p.meta != nil {
			t.Fatalf("%q, want %q", p.text, want)
		}
		if n := len(rig.broker.handoffCalls()); n != 0 {
			t.Fatalf("a capped thread planned %d times", n)
		}
	})
}

// ---- the proposal counter, one action per series (CD7) ----

// CD7's evidence at the App: maku_slack_proposal_updates_total{six closed actions} says what the App
// did with a proposal, one count per action and none on a path that answered nothing. The counter's
// vocabulary is the six actions; a refusal code stays on maku_slack_app_requests_total{route, outcome},
// where a dashboard can read both without the label values leaking into each other.
func TestProposalActionsCounted(t *testing.T) {
	// moved is the plan a reply or a second mention re-plans to: one the thread's message does not
	// carry, so the update has something material to mark.
	moved := func(t *testing.T, rig *appRig, plan intake.Plan) intake.Plan {
		t.Helper()
		next := clonePlan(t, plan)
		next.Repository = "Smana/cloud-native-ref"
		rig.broker.setNextPlan(next, false)
		return next
	}
	for _, tc := range []struct {
		name string
		run  func(t *testing.T) *appRig
		want map[string]int
	}{
		{
			name: "a mention counts mention",
			run: func(t *testing.T) *appRig {
				rig, _ := withProposals(t)
				rig.mention("C03", proposalThreadTS, "<@U0BOT> "+mentionWords)
				return rig
			},
			want: map[string]int{"mention": 1},
		},
		{
			// A plan the broker refuses is still the one action the mention took: the refusal code is
			// the other counter's business, and no other action happened.
			name: "a refused plan counts nothing but mention",
			run: func(t *testing.T) *appRig {
				rig, _ := withProposals(t)
				rig.broker.handoffErr = Refused("planner_unavailable: the plan service is unavailable; try again later")
				rig.mention("C03", proposalThreadTS, "<@U0BOT> "+mentionWords)
				return rig
			},
			want: map[string]int{"mention": 1},
		},
		{
			name: "a reply counts reply",
			run: func(t *testing.T) *appRig {
				rig, plan, _ := proposalAt(t, 1)
				moved(t, rig, plan)
				rig.replySaid(proposalAuthor, "1729.9001", "it belongs in owner/docs")
				return rig
			},
			want: map[string]int{"reply": 1},
		},
		{
			// Someone else's reply is told the proposal is not theirs: no plan, and so no action to count.
			name: "a reply that is not the author's counts nothing",
			run: func(t *testing.T) *appRig {
				rig, plan, _ := proposalAt(t, 1)
				moved(t, rig, plan)
				rig.replySaid("U07GHI", "1729.9001", "it belongs in owner/docs")
				return rig
			},
			want: map[string]int{},
		},
		{
			// Review Focus 1: Slack refuses the edit and the App reposts, which is two actions — the
			// re-plan the person asked for and the write the refusal forced.
			name: "an edit Slack refuses counts repost as well as reply",
			run: func(t *testing.T) *appRig {
				rig, plan, _ := proposalAt(t, 1)
				moved(t, rig, plan)
				rig.slack.failProposalUpdates = 1
				rig.replySaid(proposalAuthor, "1729.9001", "it belongs in owner/docs")
				return rig
			},
			want: map[string]int{"reply": 1, "repost": 1},
		},
		{
			name: "a Confirm counts confirm",
			run: func(t *testing.T) *appRig {
				rig, plan, ts := proposalAt(t, 1)
				rig.broker.room = "26zfnuxm"
				rig.interact(proposalPressOf(t, ts, proposalPresser, actionProposalConfirm,
					proposalValue(intake.Hash(plan), 1)))
				return rig
			},
			want: map[string]int{"confirm": 1},
		},
		{
			// The Filed line could not be written in place, so it went to the thread: the App did both
			// the action the press asked for and the write Slack refused.
			name: "a Confirm whose Filed line Slack refuses counts unrewritten as well as confirm",
			run: func(t *testing.T) *appRig {
				rig, plan, ts := proposalAt(t, 1)
				rig.broker.room = "26zfnuxm"
				card := openConfirm(t, rig, ts, plan, 1)
				rig.slack.failProposalUpdates = 1
				pressTask(t, rig, card, proposalAuthor)
				return rig
			},
			want: map[string]int{"confirm": 1, "unrewritten": 1},
		},
		{
			name: "a Cancel counts cancel",
			run: func(t *testing.T) *appRig {
				rig, plan, ts := proposalAt(t, 1)
				rig.interact(proposalPressOf(t, ts, proposalAuthor, actionProposalCancel,
					proposalValue(intake.Hash(plan), 1)))
				return rig
			},
			want: map[string]int{"cancel": 1},
		},
		{
			// Slack retries a press it did not see answered: the dedup set answers the second one, and
			// one press is one action whatever Slack sends.
			name: "a second press of the same button counts nothing",
			run: func(t *testing.T) *appRig {
				rig, plan, ts := proposalAt(t, 1)
				rig.broker.room = "26zfnuxm"
				press := proposalPressOf(t, ts, proposalPresser, actionProposalConfirm,
					proposalValue(intake.Hash(plan), 1))
				rig.interact(press)
				rig.interact(press)
				return rig
			},
			want: map[string]int{"confirm": 1},
		},
		{
			// A value this family cannot read is refused before any control is taken up: the person is
			// answered, and no action of the six is what happened.
			name: "a press whose value is another family's counts nothing",
			run: func(t *testing.T) *appRig {
				rig, _, ts := proposalAt(t, 1)
				rig.interact(proposalPressOf(t, ts, proposalPresser, actionProposalConfirm, "v1|forge.push|99|main"))
				return rig
			},
			want: map[string]int{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := tc.run(t)
			if got := rig.metrics.counted("proposal"); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("the proposal counter holds %v, want %v", got, tc.want)
			}
		})
	}
}

// §5: a card's metadata decodes as an approval payload; an unknown event type or an unreadable
// payload is not one — no payload, no panic.
func TestMetadataShapes(t *testing.T) {
	card := metaOf(t, approvalEventType, ApprovalPayload{ApprovalID: "ap1", Class: "forge.push", Branch: "agent/x"})
	if p, ok := card.approvalPayload(); !ok || p.ApprovalID != "ap1" || p.Class != "forge.push" || p.Branch != "agent/x" {
		t.Fatalf("a card's payload: %+v %v", p, ok)
	}
	for name, meta := range map[string]*Metadata{
		"nil":                   nil,
		"another event type":    metaOf(t, filedEventType, ApprovalPayload{ApprovalID: "ap1"}),
		"an unreadable payload": {EventType: approvalEventType, EventPayload: json.RawMessage(`"nope"`)},
	} {
		if _, ok := meta.approvalPayload(); ok {
			t.Fatalf("%s decoded as a card", name)
		}
	}
}

// v5 §5.2 and §2.3: a 1:1 DM needs no channels: entry. One eligible repository is the plan's with no
// question, under the principal's cap; several are the planner's candidates; none says why, naming
// the private repository chat may not file in and the Room UI that can.
func TestDMProposesOverTheUsersRepositories(t *testing.T) {
	dm := func(text string) slackEvent {
		return slackEvent{Type: "message", Channel: "D0123ABC", User: "U02DEF", TS: "1729.0001", Text: text}
	}
	t.Run("one eligible repository", func(t *testing.T) {
		rig, _ := withProposals(t)
		rig.app.Repos = &stubRepos{repos: map[string]chat.Repos{"U02DEF": {Linked: true, Repositories: []chat.Repo{
			{Repository: "Smana/ai-native-ref", Eligible: true, MaxCostUSD: 3},
			{Repository: "Smana/secret", Private: true, Reason: chat.ReasonPrivateDisabled}}}}}
		if got := rig.app.dm(t.Context(), dm(mentionWords)); got != "proposed" {
			t.Fatalf("dm: %q; posts %+v", got, rig.posts())
		}
		calls := rig.broker.handoffCalls()
		if len(calls) != 1 || !slices.Equal(calls[0].Candidates, []string{"Smana/ai-native-ref"}) || calls[0].CeilingUSD != 3 ||
			calls[0].Text != mentionWords {
			t.Fatalf("handoff = %+v", calls)
		}
		lockedSaid(t, rig)
		if p := rig.lastPost(); p.channel != "D0123ABC" || p.thread != "1729.0001" {
			t.Fatalf("the proposal is not in the DM's own thread: %+v", p)
		} else if _, ok := p.meta.proposalPayload(); !ok {
			t.Fatalf("not a proposal: %+v", p)
		}
	})
	// The planner's single gap question is the repository choice (controller ruling, Phase 2); the
	// locked private repository is still named, whatever else is eligible.
	t.Run("several eligible repositories are the planner's candidates", func(t *testing.T) {
		rig, _ := withProposals(t)
		rig.app.Repos = &stubRepos{repos: map[string]chat.Repos{"U02DEF": {Linked: true, Repositories: []chat.Repo{
			{Repository: "Smana/ai-native-ref", Eligible: true, MaxCostUSD: 3},
			{Repository: "Smana/cloud-native-ref", Eligible: true, MaxCostUSD: 2},
			{Repository: "Smana/secret", Private: true, Reason: chat.ReasonPrivateDisabled}}}}}
		rig.app.dm(t.Context(), dm(mentionWords))
		calls := rig.broker.handoffCalls()
		if len(calls) != 1 || len(calls[0].Candidates) != 2 || calls[0].CeilingUSD != 2 {
			t.Fatalf("handoff = %+v", calls)
		}
		lockedSaid(t, rig)
	})
	t.Run("no eligible repository", func(t *testing.T) {
		rig, _ := withProposals(t)
		rig.app.Repos = &stubRepos{repos: map[string]chat.Repos{"U02DEF": {Linked: true, Repositories: []chat.Repo{
			{Repository: "Smana/secret", Private: true, Reason: chat.ReasonPrivateDisabled}}}}}
		if got := rig.app.dm(t.Context(), dm(mentionWords)); got != "refused" {
			t.Fatalf("dm: %q", got)
		}
		if p := rig.lastPost().text; !strings.Contains(p, "Smana/secret") || !strings.Contains(p, "https://rooms.example") {
			t.Fatalf("the line: %q", p)
		}
		if n := len(rig.broker.handoffCalls()); n != 0 {
			t.Fatalf("planned %d times", n)
		}
	})
}

// v5 §4.5 (Bug #4): a mention in someone else's open proposal thread never revises it; the
// mentioner alone is told to start their own.
func TestMentionInAnotherUsersProposalChangesNothing(t *testing.T) {
	rig, _, _ := proposalAt(t, 1)
	rig.event(`{"type":"app_mention","channel":"C03","user":"U07GHI","ts":"1729.9001","thread_ts":"` + proposalThreadTS +
		`","text":"<@U0BOT> make it about the quickstart"}`)
	if n := len(rig.broker.handoffCalls()); n != 0 {
		t.Fatalf("someone else's mention planned %d times", n)
	}
	if n := len(rig.slack.proposalEdits()); n != 0 || len(rig.posts()) != 0 {
		t.Fatalf("someone else's mention wrote %d edits, %d posts", n, len(rig.posts()))
	}
	if e := rig.slack.whispers(); len(e) != 1 || e[0].user != "U07GHI" || e[0].text != chat.NotAuthorLine {
		t.Fatalf("the mentioner saw %+v", e)
	}
	if live := liveProposals(t, rig.slack); len(live) != 1 {
		t.Fatalf("%d live proposals", len(live))
	} else if p, _ := live[0].Metadata.proposalPayload(); p.Author != proposalAuthor {
		t.Fatalf("the proposal's author moved to %q", p.Author)
	}
}

// lockedSaid asserts the DM thread named the chat-locked private repository and the Room UI, once.
func lockedSaid(t *testing.T, rig *appRig) {
	t.Helper()
	n := 0
	for _, p := range rig.posts() {
		if strings.Contains(p.text, "Smana/secret") {
			if !strings.Contains(p.text, "https://rooms.example") || p.thread != "1729.0001" {
				t.Fatalf("the locked line: %+v", p)
			}
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the locked repository was named %d times: %+v", n, rig.posts())
	}
}

// v5 §4.5 fails closed: a mention inside a thread Slack will not show may be in someone else's
// proposal, so nothing is planned there; a top-level mention has no thread to read and plans.
func TestMentionInAnUnreadableThreadPlansNothing(t *testing.T) {
	rig, _, _ := proposalAt(t, 1)
	rig.slack.threadErr = errors.New("ratelimited")
	rig.event(`{"type":"app_mention","channel":"C03","user":"U07GHI","ts":"1729.9001","thread_ts":"` + proposalThreadTS +
		`","text":"<@U0BOT> make it about the quickstart"}`)
	if n := len(rig.broker.handoffCalls()); n != 0 {
		t.Fatalf("an unreadable thread planned %d times", n)
	}
	if p := rig.lastPost(); p.text != threadUnreadLine || p.thread != proposalThreadTS {
		t.Fatalf("the thread was told %+v", p)
	}

	top, _ := withProposals(t)
	top.slack.threadErr = errors.New("ratelimited")
	top.mention("C03", "1729.0005", "<@U0BOT> "+mentionWords)
	if n := len(top.broker.handoffCalls()); n != 1 {
		t.Fatalf("a top-level mention planned %d times, want 1", n)
	}
}

// v5 §4.5 covers a coordination proposal too: another user's two-repository mention in its thread
// plans nothing and rewrites nothing.
func TestMentionInAnotherUsersCoordinationChangesNothing(t *testing.T) {
	rig := coordRig(t)
	rig.mention("C03", "1729.0001", "<@U0BOT> publish the v1 schema in "+repoContracts+" and consume it in "+repoConsumer)
	before := len(rig.posts())
	rig.event(`{"type":"app_mention","channel":"C03","user":"U07GHI","ts":"1729.9001","thread_ts":"1729.0001",` +
		`"text":"<@U0BOT> publish v2 in ` + repoContracts + ` and consume it in ` + repoConsumer + `"}`)
	if n := len(rig.broker.coordPlans); n != 1 {
		t.Fatalf("another user's mention planned the coordination again: %d plans", n)
	}
	if len(rig.posts()) != before || len(rig.slack.proposalEdits()) != 0 || len(rig.slack.updatesMade()) != 0 {
		t.Fatalf("another user's mention wrote: posts %+v edits %+v", rig.posts(), rig.slack.proposalEdits())
	}
	if e := rig.slack.whispers(); len(e) != 1 || e[0].user != "U07GHI" || e[0].text != chat.NotAuthorLine {
		t.Fatalf("the mentioner saw %+v", e)
	}
}

func TestMentionInFiledThreadDispatchesToFiledReply(t *testing.T) {
	t.Run("filed channel thread routes @factory mention to filedReply", func(t *testing.T) {
		rig, _ := actsRig(t, "stop")
		rig.event(`{"type":"app_mention","channel":"C03","user":"U02DEF","ts":"1729.9001","thread_ts":"` + proposalThreadTS +
			`","text":"<@U0BOT> status"}`)
		if len(rig.broker.handoffCalls()) != 0 {
			t.Fatalf("threaded mention in filed thread called handoff: %+v", rig.broker.handoffCalls())
		}
		p := rig.lastPost()
		if !strings.HasPrefix(p.text, "State: ") || p.thread != proposalThreadTS {
			t.Fatalf("filed mention answered %+v, want status in thread", p)
		}
	})

	t.Run("cancelled channel thread does not dispatch to filedReply", func(t *testing.T) {
		rig, _ := withProposals(t)
		rig.slack.seed(Message{TS: "1729.0002", ThreadTS: proposalThreadTS, User: "U0BOT",
			Text:     "Proposal cancelled by <@U02DEF>; mention me again to plan another.",
			Metadata: metaOf(t, filedEventType, MarkerPayload{Repo: "Smana/ai-native-ref", Cancelled: true})})
		rig.event(`{"type":"app_mention","channel":"C03","user":"U02DEF","ts":"1729.9001","thread_ts":"` + proposalThreadTS +
			`","text":"<@U0BOT> status"}`)
		p := rig.lastPost()
		if !strings.Contains(p.text, "already filed or cancelled") {
			t.Fatalf("cancelled thread mention answered %q", p.text)
		}
	})

	t.Run("filed channel thread ignores human messages without @maku and never classifies", func(t *testing.T) {
		rig, _ := actsRig(t, "stop", "retry", "steer", "amend", "answer", "plan", "split")
		ch := rig.app.Channels["C03"]
		ch.Intents = IntentsOn
		ch.CollectReplies = true
		rig.app.Channels["C03"] = ch
		rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Author: "U02DEF"})
		rig.broker.intentResult = IntentResult{Intent: "stop", Confidence: 0.99}

		for i, text := range []string{
			"hey @bob should we bump the timeout?",
			"status",
			"stop",
			"queue: prefer the CLI",
			"please stop the task",
		} {
			rig.replySaid("U02DEF", fmt.Sprintf("1729.91%02d", i), text)
		}
		if posts := rig.posts(); len(posts) != 0 {
			t.Fatalf("silent filed thread posted %+v, want zero posts", posts)
		}
		if n := len(rig.broker.intents); n != 0 {
			t.Fatalf("retired Tier-1 called IntentClassify %d times, want 0", n)
		}
	})

	t.Run("explicit @maku mentions in filed thread route Tier-0 commands including queue:", func(t *testing.T) {
		rig, ab := actsRig(t, "stop", "retry", "steer", "amend", "answer", "plan", "split")
		rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Author: "U02DEF"})

		rig.threadMention("U02DEF", "1729.9201", "status")
		if p := rig.lastPost(); !strings.HasPrefix(p.text, "State: ") {
			t.Fatalf("status = %+v", p)
		}
		rig.threadMention("U02DEF", "1729.9202", "queue: use smaller batches")
		if c := confirms(rig); len(c) != 1 {
			t.Fatalf("queue: confirms = %d, want 1", len(c))
		} else if id, _ := confirmOf(t, c[0]); id != chat.ActionConfirmSteer {
			t.Fatalf("queue: action = %s, want %s", id, chat.ActionConfirmSteer)
		}
		rig.threadMention("U02DEF", "1729.9203", "stop")
		if c := confirms(rig); len(c) != 2 {
			t.Fatalf("stop confirms = %d, want 2", len(c))
		}
		ab.sum.Status.Phase, ab.sum.Status.ReasonCode, ab.sum.Status.Question = "Escalated", "needs_author", "which db?"
		rig.threadMention("U02DEF", "1729.9204", "answer: postgres 17")
		if c := confirms(rig); len(c) != 3 {
			t.Fatalf("answer: confirms = %d, want 3", len(c))
		}
		ab.sum.Status.Phase, ab.sum.Status.ReasonCode = "AwaitingHuman", "plan_review"
		rig.threadMention("U02DEF", "1729.9205", "approve plan")
		if c := confirms(rig); len(c) != 4 {
			t.Fatalf("approve plan confirms = %d, want 4", len(c))
		}
		ab.sum.Status.Phase, ab.sum.Status.ReasonCode = "Escalated", "split_proposed"
		rig.threadMention("U02DEF", "1729.9206", "accept split")
		if c := confirms(rig); len(c) != 5 {
			t.Fatalf("accept split confirms = %d, want 5", len(c))
		}
		if n := len(rig.broker.intents); n != 0 {
			t.Fatalf("Tier-1 called %d times, want 0", n)
		}
	})
}

func TestDMThreadRepliesAndMentions(t *testing.T) {
	t.Run("filed DM thread strips bot mention and never blocks on dmChannel", func(t *testing.T) {
		rig, _ := actsRig(t, "stop")
		repos := &stubRepos{err: errors.New("broker repos unavailable")}
		rig.app.Repos = repos
		rig.slack.seed(Message{TS: proposalThreadTS, User: "U02DEF", Text: "fix the link"})
		rig.slack.seed(Message{TS: "1729.0002", ThreadTS: proposalThreadTS, User: "U0BOT",
			Text:     "Filed #42",
			Metadata: metaOf(t, filedEventType, MarkerPayload{Repo: "Smana/ai-native-ref", Room: answerRoom})})
		rig.threads.put(answerRoom, Thread{Channel: "D0123ABC", TS: proposalThreadTS, Author: "U02DEF"})

		rig.event(`{"type":"message","channel":"D0123ABC","user":"U02DEF","ts":"1729.9001","thread_ts":"` + proposalThreadTS +
			`","text":"<@U0BOT> status"}`)
		if p := rig.lastPost(); p.channel != "D0123ABC" || !strings.HasPrefix(p.text, "State: ") {
			t.Fatalf("DM filed reply with @mention answered %+v, want status", p)
		}
		repos.mu.Lock()
		asked := len(repos.asked)
		repos.mu.Unlock()
		if asked != 0 {
			t.Fatalf("filed DM thread called Repos %d times, want 0", asked)
		}
	})

	t.Run("DM subtype and non-thread messages are ignored before calling dmChannel", func(t *testing.T) {
		rig, _ := withProposals(t)
		repos := &stubRepos{repos: map[string]chat.Repos{}}
		rig.app.Repos = repos

		for _, ev := range []slackEvent{
			{Type: "message", Subtype: "message_changed", Channel: "D0123ABC", User: "U02DEF", TS: "1729.9001", ThreadTS: proposalThreadTS, Text: "edited"},
			{Type: "message", Channel: "D0123ABC", User: "U02DEF", TS: "1729.9002", ThreadTS: proposalThreadTS, Text: "   "},
			{Type: "message", Channel: "D0123ABC", User: "U02DEF", TS: "1729.9003", ThreadTS: proposalThreadTS, Text: "<@U0BOT>"},
		} {
			if got := rig.app.reply(t.Context(), ev); got != "ignored" {
				t.Fatalf("reply(%+v) = %q, want ignored", ev, got)
			}
		}
		repos.mu.Lock()
		asked := len(repos.asked)
		repos.mu.Unlock()
		if asked != 0 {
			t.Fatalf("filtered DM replies called Repos %d times, want 0", asked)
		}
	})
}

func TestNotFiledAdditionalCodes(t *testing.T) {
	for _, tc := range []struct {
		code string
		want string
	}{
		{"person_budget_exhausted", "Not filed: <@U02DEF>'s daily budget is spent; press Confirm again tomorrow."},
		{"repository_permission", "Not filed: <@U02DEF>'s GitHub account cannot write to Smana/ai-native-ref."},
		{"private_code_unacknowledged", "Not filed: Smana/ai-native-ref is private and has not been acknowledged for the factory; ask an operator to set spec.privateCode.acknowledged."},
	} {
		code, line, passing := notFiled(tc.code, "U02DEF", "Smana/ai-native-ref")
		if code != tc.code || line != tc.want || passing {
			t.Errorf("notFiled(%q) = (%q, %q, %v), want (%q, %q, false)", tc.code, code, line, passing, tc.code, tc.want)
		}
	}
}
