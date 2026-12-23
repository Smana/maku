// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/summary"
)

// pauseRig is actsRig whose task waits in the pause reason names: plan_review (AwaitingHuman, with a
// proposed plan whose text is agent-written) or split_proposed (Escalated).
func pauseRig(t *testing.T, reason string, intentActions ...string) (*appRig, *answerBroker) {
	t.Helper()
	rig, ab := actsRig(t, intentActions...)
	asRequested(rig)
	ab.sum.Status.ReasonCode = reason
	switch reason {
	case "plan_review":
		ab.sum.Status.Phase = "AwaitingHuman"
		ab.sum.Status.ProposedPlan = &summary.ProposedPlan{Task: "Fix the *dead* <!channel> link",
			Steps: []string{"Find the link", "Replace it with <https://evil.example|docs>"}}
	case "split_proposed":
		ab.sum.Status.Phase = "Escalated"
	}
	return rig, ab
}

// asRequested binds the rig's room to a thread U02DEF asked for and U07GHI filed (R13: an opener
// answers those two only).
func asRequested(rig *appRig) {
	rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Author: "U02DEF", Filer: "U07GHI"})
}

func pauseEvent(reason string) string {
	return `{"type":"room.waiting_for_human","room":"` + answerRoom + `","reason":"` + reason + `"}`
}

// pauseButtons is the pause card's buttons: its last block, an actions block.
func pauseButtons(t *testing.T, p post) []slackButton {
	t.Helper()
	blocks := blocksOf(t, p.blocks)
	if len(blocks) < 2 || blocks[len(blocks)-1].Type != "actions" {
		t.Fatalf("pause card blocks = %s, want sections then actions", p.blocks)
	}
	return blocks[len(blocks)-1].buttons(t)
}

// blockTexts is every section text of a posted card, one per line, as Slack shows them.
func blockTexts(t *testing.T, p post) string {
	t.Helper()
	var out []string
	for _, b := range blocksOf(t, p.blocks) {
		if b.Text != nil {
			out = append(out, b.Text.Text)
		}
	}
	return strings.Join(out, "\n")
}

// loopValue decodes a Confirm's value strictly, as the adapter reads it back.
func loopValue(t *testing.T, v string) chat.ConfirmPayload {
	t.Helper()
	var out chat.ConfirmPayload
	dec := json.NewDecoder(strings.NewReader(v))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("confirm value %q: %v", v, err)
	}
	return out
}

// boundOf is a posted card's maku_text block, "" when it has none.
func boundOf(t *testing.T, p post) string {
	t.Helper()
	var blocks []echoBlock
	if err := json.Unmarshal(p.blocks, &blocks); err != nil {
		t.Fatal(err)
	}
	s, _ := boundTextOf(blocks)
	return s
}

// R2, B1: a plan_review pause is one card with adapter-local openers (no grammar id: a pause outlives
// any Confirm's ten minutes and knows no requester), the agent's plan rendered inert, and the
// reply-to-revise hint. An opener posts a fresh Confirm for its clicker whose maku_text is the fixed
// line; that Confirm's click is the one write, POST /api/chat/plans.
func TestPlanReviewPostsInteractiveCard(t *testing.T) {
	rig, _ := pauseRig(t, "plan_review", "plan", "split")
	rig.webhook(pauseEvent("plan_review"))

	card := rig.lastPost()
	if card.thread != proposalThreadTS {
		t.Fatalf("pause card in thread %q, want %q", card.thread, proposalThreadTS)
	}
	raw := blockTexts(t, card)
	for _, want := range []string{"#42", "reply in this thread", answerPage, "Find the link", "&lt;!channel&gt;", "&lt;https://evil.example|docs&gt;"} {
		if !strings.Contains(raw, want) {
			t.Fatalf("pause card %s lacks %q", raw, want)
		}
	}
	if strings.Contains(raw, "<!channel>") || strings.Contains(raw, "<https://evil") {
		t.Fatalf("pause card %s renders the agent's markup live", raw)
	}
	btns := pauseButtons(t, card)
	if len(btns) != 3 || btns[0].ActionID != actionPlanApprove || btns[0].Value != pauseValue(actPlanApprove, answerRoom) ||
		btns[1].ActionID != actionPlanSplit || btns[1].Value != pauseValue(actPlanSplit, answerRoom) ||
		btns[2].ActionID != actionModalPlanRevise || btns[2].Value != modalValue(modalActionPlanRevise, answerRoom) {
		t.Fatalf("pause buttons = %+v", btns)
	}
	for _, b := range btns {
		if chat.IsWriteAction(b.ActionID) {
			t.Fatalf("pause button %s is a grammar id; the pause card carries openers only", b.ActionID)
		}
	}

	pressAct(t, rig, "U07GHI", card.ts, actionPlanApprove, btns[0].Value, "1729.0601")
	confirm := rig.lastPost()
	id, value := confirmOf(t, confirm)
	v := loopValue(t, value)
	if id != chat.ActionPlanApprove || v.Room != answerRoom || v.By != "U07GHI" || v.TH != "" || v.Nonce == "" {
		t.Fatalf("confirm %s %+v, want plan:approve for U07GHI with a nonce and no th", id, v)
	}
	if got, want := boundOf(t, confirm), intent.PauseLine(chat.ActionPlanApprove, 42); got != want {
		t.Fatalf("maku_text = %q, want %q", got, want)
	}
	if confirm.thread != proposalThreadTS || !strings.Contains(confirm.text, "<@U07GHI>") {
		t.Fatalf("confirm = %+v", confirm)
	}

	pressConfirm(t, rig, "U07GHI", confirm, "1729.0602")
	calls := rig.broker.loopCalls(&rig.broker.plans)
	if len(calls) != 1 || calls[0].Action != chat.ActionPlanApprove || calls[0].Room != answerRoom ||
		calls[0].Text != "" || calls[0].Value != value || calls[0].User != "U07GHI" {
		t.Fatalf("plans = %+v, want one plan:approve with no text", calls)
	}
	settled(t, rig, confirm, card, actPlanApprovedLine)

	// m2: the closed pause card's opener, pressed from a stale client, opens nothing.
	posts := len(rig.posts())
	pressAct(t, rig, "U07GHI", card.ts, actionPlanApprove, btns[0].Value, "1729.0603")
	if len(rig.posts()) != posts {
		t.Fatalf("a closed pause card's opener posted a Confirm")
	}
}

// settled asserts a decision closed both the Confirm and the pause card it was opened from: each
// rewritten to the one outcome line, its buttons removed.
func settled(t *testing.T, rig *appRig, confirm, card post, line string) {
	t.Helper()
	edits := rig.slack.proposalEdits()
	if len(edits) != 2 || edits[0].ts != confirm.ts || edits[1].ts != card.ts {
		t.Fatalf("edits = %+v, want the Confirm then the pause card", edits)
	}
	for _, e := range edits {
		if e.text != line || string(e.blocks) != "[]" {
			t.Fatalf("edit = %+v, want %q with no blocks", e, line)
		}
	}
}

// The plan's split opener confirms plan:split with its own fixed line, to the same route.
func TestPlanSplitOpenerConfirmsPlanSplit(t *testing.T) {
	rig, _ := pauseRig(t, "plan_review", "plan")
	rig.webhook(pauseEvent("plan_review"))
	btns := pauseButtons(t, rig.lastPost())
	pressAct(t, rig, "U02DEF", rig.lastPost().ts, actionPlanSplit, btns[1].Value, "1729.0601")
	confirm := rig.lastPost()
	if id, _ := confirmOf(t, confirm); id != chat.ActionPlanSplit {
		t.Fatalf("confirm id = %s", id)
	}
	if got, want := boundOf(t, confirm), intent.PauseLine(chat.ActionPlanSplit, 42); got != want {
		t.Fatalf("maku_text = %q, want %q", got, want)
	}
	rig.broker.actAnswer = "plan_split"
	pressConfirm(t, rig, "U02DEF", confirm, "1729.0602")
	if calls := rig.broker.loopCalls(&rig.broker.plans); len(calls) != 1 || calls[0].Action != chat.ActionPlanSplit {
		t.Fatalf("plans = %+v", calls)
	}
}

// A split_proposed pause offers Accept split and Keep as one; Accept confirms split:accept and calls
// POST /api/chat/splits, Keep as one split:decline.
func TestSplitProposedPostsInteractiveCard(t *testing.T) {
	for _, tc := range []struct {
		opener, act, grammar, answer, line string
		idx                                int
	}{
		{actionSplitAccept, actSplitAccept, chat.ActionSplitAccept, "split_accepted", actSplitAcceptedLine, 0},
		{actionSplitDecline, actSplitDecline, chat.ActionSplitDecline, "split_declined", actSplitDeclinedLine, 1},
	} {
		t.Run(tc.act, func(t *testing.T) {
			rig, _ := pauseRig(t, "split_proposed", "split")
			rig.webhook(pauseEvent("split_proposed"))
			card := rig.lastPost()
			raw := blockTexts(t, card)
			if !strings.Contains(raw, "#42") || !strings.Contains(raw, answerPage) {
				t.Fatalf("split card %s, want the issue and the room", raw)
			}
			btns := pauseButtons(t, card)
			if len(btns) != 2 || btns[0].ActionID != actionSplitAccept || btns[0].Text.Text != "Accept split" ||
				btns[1].ActionID != actionSplitDecline || btns[1].Text.Text != "Keep as one" {
				t.Fatalf("split buttons = %+v", btns)
			}
			pressAct(t, rig, "U02DEF", card.ts, tc.opener, btns[tc.idx].Value, "1729.0601")
			confirm := rig.lastPost()
			if id, _ := confirmOf(t, confirm); id != tc.grammar {
				t.Fatalf("confirm id = %s, want %s", id, tc.grammar)
			}
			if got, want := boundOf(t, confirm), intent.PauseLine(tc.grammar, 42); got != want {
				t.Fatalf("maku_text = %q, want %q", got, want)
			}
			rig.broker.actAnswer = tc.answer
			pressConfirm(t, rig, "U02DEF", confirm, "1729.0602")
			calls := rig.broker.loopCalls(&rig.broker.splits)
			if len(calls) != 1 || calls[0].Action != tc.grammar || calls[0].Text != "" {
				t.Fatalf("splits = %+v", calls)
			}
			settled(t, rig, confirm, card, tc.line)
		})
	}
}

// The adapter holds no maintainer list: a non-author or non-maintainer's Confirm reaches the broker,
// whose factory answers not_allowed (plan) or not_maintainer (split), and the line says who may.
// Another member clicking someone's Confirm is refused locally, ephemerally, before any call.
func TestPauseRefusals(t *testing.T) {
	for _, tc := range []struct {
		reason, opener, answer, line string
		calls                        func(*stubBroker) *[]chat.ActionRequest
	}{
		{"plan_review", actionPlanApprove, "not_allowed", actPlanNotAllowedLine, func(b *stubBroker) *[]chat.ActionRequest { return &b.plans }},
		{"split_proposed", actionSplitAccept, "not_maintainer", actSplitNotMaintainerLine, func(b *stubBroker) *[]chat.ActionRequest { return &b.splits }},
		{"plan_review", actionPlanApprove, "already_decided", actAlreadyDecidedLine, func(b *stubBroker) *[]chat.ActionRequest { return &b.plans }},
		{"plan_review", actionPlanApprove, "no_plan", actNoPlanLine, func(b *stubBroker) *[]chat.ActionRequest { return &b.plans }},
		{"split_proposed", actionSplitAccept, "no_split", actNoSplitLine, func(b *stubBroker) *[]chat.ActionRequest { return &b.splits }},
		{"split_proposed", actionSplitAccept, "task_ended", actTaskEndedLine, func(b *stubBroker) *[]chat.ActionRequest { return &b.splits }},
	} {
		t.Run(tc.answer, func(t *testing.T) {
			rig, _ := pauseRig(t, tc.reason, "plan", "split")
			rig.webhook(pauseEvent(tc.reason))
			card := rig.lastPost()
			pressAct(t, rig, "U02DEF", card.ts, tc.opener, pauseButtons(t, card)[0].Value, "1729.0601")
			confirm := rig.lastPost()

			pressConfirm(t, rig, "U09XYZ", confirm, "1729.0602")
			if n := len(rig.broker.loopCalls(tc.calls(rig.broker))); n != 0 {
				t.Fatalf("another member's click reached the broker %d times", n)
			}
			if w := rig.slack.whispers(); len(w) != 1 || w[0].user != "U09XYZ" || w[0].text != "Only <@U02DEF> confirms this." {
				t.Fatalf("whispers = %+v", w)
			}

			rig.broker.actAnswer = tc.answer
			pressConfirm(t, rig, "U02DEF", confirm, "1729.0603")
			if n := len(rig.broker.loopCalls(tc.calls(rig.broker))); n != 1 {
				t.Fatalf("broker calls = %d, want 1", n)
			}
			if !pauseSettled(tc.answer) {
				// A refusal of this person leaves the pause card open for someone who may decide.
				if edits := rig.slack.proposalEdits(); len(edits) != 1 || edits[0].ts != confirm.ts || edits[0].text != tc.line {
					t.Fatalf("edits = %+v, want %q on the Confirm only", edits, tc.line)
				}
				return
			}
			settled(t, rig, confirm, card, tc.line)
		})
	}
	if !strings.Contains(actAlreadyDecidedLine, "/factory plan") {
		t.Fatalf("already_decided line %q does not point to /factory plan", actAlreadyDecidedLine)
	}
}

// Splitting a plan that proposes no parts is answered on the Confirm only: the plan's card keeps its openers.
func TestSplittingAPlanWithNoPartsLeavesItsCardOpen(t *testing.T) {
	rig, _ := pauseRig(t, "plan_review", "plan", "split")
	rig.webhook(pauseEvent("plan_review"))
	card := rig.lastPost()
	pressAct(t, rig, "U02DEF", card.ts, actionPlanSplit, pauseButtons(t, card)[1].Value, "1729.0601")
	confirm := rig.lastPost()
	rig.broker.actAnswer = "no_split"
	pressConfirm(t, rig, "U02DEF", confirm, "1729.0602")
	if edits := rig.slack.proposalEdits(); len(edits) != 1 || edits[0].ts != confirm.ts || edits[0].text != actNoSplitLine {
		t.Fatalf("edits = %+v, want %q on the Confirm only", edits, actNoSplitLine)
	}
}

// m5: a split decided twice points to the split's own GitHub commands, not /factory plan.
func TestSplitAlreadyDecidedNamesTheSplitCommands(t *testing.T) {
	_, line, _ := loopResultLine(actSplitAccept, "already_decided", "", "U02DEF", "U02DEF")
	if line != actSplitAlreadyDecidedLine || strings.Contains(line, "/factory plan") || !strings.Contains(line, "/factory split") {
		t.Fatalf("split already_decided = %q", line)
	}
	if _, line, _ := loopResultLine(actPlanApprove, "already_decided", "", "U02DEF", "U02DEF"); line != actAlreadyDecidedLine {
		t.Fatalf("plan already_decided = %q", line)
	}
}

// D10: plan, stop, and retry openers allow any linked teammate in the thread to open a Confirm
// bound to themselves; the broker and factory enforce unified GitHub standing (D2).
func TestOpenersAllowCoMaintainers(t *testing.T) {
	for _, tc := range []struct {
		name, reason, opener, value, wantGrammar string
		acts                                     []string
	}{
		{"plan", "plan_review", actionPlanApprove, pauseValue(actPlanApprove, answerRoom), chat.ActionPlanApprove, []string{"plan"}},
		{"stop", "plan_review", actionActStop, actValue(actStop, answerRoom), chat.ActionConfirmStop, []string{"stop"}},
		{"retry", "plan_review", actionActRetry, actValue(actRetry, answerRoom), chat.ActionConfirmRetry, []string{"retry"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig, _ := pauseRig(t, tc.reason, tc.acts...)
			rig.slack.seed(Message{TS: "1729.3000", ThreadTS: proposalThreadTS, User: "U0BOT", Text: "a line"})
			pressAct(t, rig, "U09XYZ", "1729.3000", tc.opener, tc.value, "1729.0601")
			if w := rig.slack.whispers(); len(w) != 0 {
				t.Fatalf("whispers = %+v, want none", w)
			}
			confirm := rig.lastPost()
			id, v := confirmOf(t, confirm)
			if id != tc.wantGrammar || loopValue(t, v).By != "U09XYZ" {
				t.Fatalf("Confirm = %s %s, want %s bound to U09XYZ", id, v, tc.wantGrammar)
			}
		})
	}
}

// Final review I2: a split card is a maintainer's card (spec §4.5): anyone in the thread opens its
// Confirm, which is bound to them (by); the factory decides whether they maintain the repository.
func TestSplitOpenerIsOpenToTheThread(t *testing.T) {
	for _, tc := range []struct{ opener, act string }{{actionSplitAccept, actSplitAccept}, {actionSplitDecline, actSplitDecline}} {
		rig, _ := pauseRig(t, "split_proposed", "split")
		rig.slack.seed(Message{TS: "1729.3000", ThreadTS: proposalThreadTS, User: "U0BOT", Text: "a line"})
		pressAct(t, rig, "U09XYZ", "1729.3000", tc.opener, pauseValue(tc.act, answerRoom), "1729.0601")
		if w := rig.slack.whispers(); len(w) != 0 {
			t.Fatalf("%s: whispers %+v", tc.act, w)
		}
		confirm := rig.lastPost()
		id, v := confirmOf(t, confirm)
		if id != actGrammar[tc.act] || loopValue(t, v).By != "U09XYZ" {
			t.Fatalf("%s: Confirm %s %s, want one bound to the clicker", tc.act, id, v)
		}
		pressConfirm(t, rig, "U09XYZ", confirm, "1729.0602")
		if calls := rig.broker.loopCalls(&rig.broker.splits); len(calls) != 1 || calls[0].User != "U09XYZ" {
			t.Fatalf("%s: splits %+v", tc.act, calls)
		}
	}
}

// m1: a fixed Confirm needs the task's issue, so a failed or restricted task read draws none.
func TestLoopConfirmFailsClosedOnTheTaskRead(t *testing.T) {
	th := Thread{Channel: "C03", TS: proposalThreadTS}
	rig, ab := pauseRig(t, "plan_review", "plan")
	ab.sumErr = errors.New("broker down")
	if got := rig.app.loopConfirm(t.Context(), th, actPlanApprove, answerRoom, "U02DEF", ""); got != "unavailable" {
		t.Fatalf("failed read = %q, want unavailable", got)
	}
	rig2, ab2 := pauseRig(t, "plan_review", "plan")
	rig2.app.Broker = restrictedBroker{ab2}
	if got := rig2.app.loopConfirm(t.Context(), th, actPlanApprove, answerRoom, "U02DEF", ""); got != "restricted" {
		t.Fatalf("restricted read = %q, want restricted", got)
	}
	if len(rig.posts())+len(rig2.posts()) != 0 {
		t.Fatal("a Confirm was drawn without the task's issue")
	}
}

// m3: the same pause announced again (another webhook id) is one card; a revised plan is a new one.
func TestRepeatedPauseIsOneCard(t *testing.T) {
	rig, ab := pauseRig(t, "plan_review", "plan")
	rig.webhook(pauseEvent("plan_review"))
	rig.webhook(pauseEvent("plan_review"))
	if n := len(rig.posts()); n != 1 {
		t.Fatalf("a repeated pause posted %d cards, want 1", n)
	}
	ab.sum.Status.ProposedPlan = &summary.ProposedPlan{Task: "Fix the link, revised"}
	rig.webhook(pauseEvent("plan_review"))
	if n := len(rig.posts()); n != 2 {
		t.Fatalf("a revised plan posted %d cards in all, want 2", n)
	}
	// N1: a later round's identical pause, after the task moved on (any other room event), is a card.
	rig.webhook(`{"type":"room.run_started","room":"` + answerRoom + `"}`)
	rig.webhook(pauseEvent("plan_review"))
	if n := countPauseCards(t, rig); n != 3 {
		t.Fatalf("an identical pause in a later round posted %d cards in all, want 3", n)
	}

	// N1: a split decided from Slack, then proposed again identically, is a second card.
	rig2, _ := pauseRig(t, "split_proposed", "split")
	rig2.webhook(pauseEvent("split_proposed"))
	card := rig2.lastPost()
	pressAct(t, rig2, "U02DEF", card.ts, actionSplitDecline, pauseButtons(t, card)[1].Value, "1729.0601")
	rig2.broker.actAnswer = "split_declined"
	pressConfirm(t, rig2, "U02DEF", rig2.lastPost(), "1729.0602")
	rig2.webhook(pauseEvent("split_proposed"))
	if n := countPauseCards(t, rig2); n != 2 {
		t.Fatalf("a split proposed again after its decision posted %d cards in all, want 2", n)
	}
}

// countPauseCards is how many pause cards the rig posted: posts whose blocks end in openers.
func countPauseCards(t *testing.T, rig *appRig) int {
	t.Helper()
	n := 0
	for _, p := range rig.posts() {
		if strings.Contains(string(p.blocks), pauseBlockID) {
			n++
		}
	}
	return n
}

// restrictedBroker answers Lock 3's stub for every task read.
type restrictedBroker struct{ *answerBroker }

func (b restrictedBroker) Task(ctx context.Context, room string) (TaskResult, error) {
	tv, err := b.answerBroker.Task(ctx, room)
	tv.Restricted = true
	return tv, err
}

// Lock 3: a restricted room's pause is the Room UI link alone: no plan text, no split, no button.
func TestRestrictedPauseIsTheLinkOnly(t *testing.T) {
	for _, reason := range []string{"plan_review", "split_proposed"} {
		t.Run(reason, func(t *testing.T) {
			rig, ab := pauseRig(t, reason, "plan", "split")
			rig.app.Broker = restrictedBroker{ab}
			rig.webhook(pauseEvent(reason))
			p := rig.lastPost()
			if len(p.blocks) != 0 || !strings.Contains(p.text, answerPage) || strings.Contains(p.text, "Find the link") ||
				strings.Contains(p.text, "#42") {
				t.Fatalf("restricted pause = %+v, want the Room UI link only", p)
			}
		})
	}
}

// A channel that lists neither plan nor split keeps today's waiting line: no opener is drawn.
func TestPauseWithoutTheActKeepsTheLine(t *testing.T) {
	rig, _ := pauseRig(t, "plan_review")
	rig.webhook(pauseEvent("plan_review"))
	p := rig.lastPost()
	if len(p.blocks) != 0 || !strings.Contains(p.text, "Needs you (plan_review)") {
		t.Fatalf("post = %+v, want the plain waiting line", p)
	}
	// An opener pressed anyway (an old card) is answered with where the decision lives.
	pressAct(t, rig, "U02DEF", p.ts, actionPlanApprove, pauseValue(actPlanApprove, answerRoom), "1729.0601")
	if w := rig.slack.whispers(); len(w) != 1 || w[0].text != actPlanDisabledLine {
		t.Fatalf("whispers = %+v", w)
	}
	if len(rig.posts()) != 1 {
		t.Fatalf("a disabled opener posted a Confirm: %+v", rig.posts())
	}
}

// R4: a DM thread draws the pause card and confirms plan and split with no channels: entry; stop and
// retry stay off there.
func TestDMPauseCard(t *testing.T) {
	const dm = "D0DMCHAN1"
	rig, _ := pauseRig(t, "plan_review")
	rig.threads.put(answerRoom, Thread{Channel: dm, TS: proposalThreadTS, Author: "U02DEF"})
	rig.webhook(pauseEvent("plan_review"))
	card := rig.lastPost()
	if card.channel != dm || len(pauseButtons(t, card)) != 3 {
		t.Fatalf("DM pause = %+v", card)
	}
	press := func(msgTS, id, value, ts string) {
		t.Helper()
		message := map[string]any{"ts": msgTS}
		for _, p := range rig.posts() {
			if p.ts == msgTS {
				message["blocks"] = p.blocks
			}
		}
		if st := rig.interact(pressPayload(t, func(m map[string]any) {
			m["channel"] = map[string]any{"id": dm}
			m["container"] = map[string]any{"type": "message", "message_ts": msgTS, "channel_id": dm}
			m["message"] = message
			m["actions"] = []any{map[string]any{"action_id": id, "value": value, "action_ts": ts}}
		})); st != http.StatusOK {
			t.Fatalf("press: %d", st)
		}
	}
	press(card.ts, actionPlanApprove, pauseButtons(t, card)[0].Value, "1729.0601")
	confirm := rig.lastPost()
	id, value := confirmOf(t, confirm)
	press(confirm.ts, id, value, "1729.0602")
	if calls := rig.broker.loopCalls(&rig.broker.plans); len(calls) != 1 || calls[0].Channel != dm {
		t.Fatalf("plans = %+v, want one from the DM", calls)
	}
	for _, act := range []string{actPlanApprove, actSplitAccept, actAnswer, actSteer, actAmend} {
		if !rig.app.channelActsOn(dm, actGate(act)) {
			t.Fatalf("%s is off in a DM", act)
		}
	}
	for _, act := range []string{actStop, actRetry, actRetryDeeper} {
		if rig.app.channelActsOn(dm, actGate(act)) {
			t.Fatalf("%s is on in a DM", act)
		}
	}
}

// Every Confirm carries a fresh per-card nonce: two Confirms of the same act for the same person
// are two values, so the broker's socket idempotency keeps them two acts.
func TestConfirmValuesCarryAFreshNonce(t *testing.T) {
	rig, _ := pauseRig(t, "plan_review", "plan")
	rig.webhook(pauseEvent("plan_review"))
	card := rig.lastPost()
	v := pauseButtons(t, card)[0].Value
	pressAct(t, rig, "U02DEF", card.ts, actionPlanApprove, v, "1729.0601")
	_, first := confirmOf(t, rig.lastPost())
	pressAct(t, rig, "U02DEF", card.ts, actionPlanApprove, v, "1729.0602")
	_, second := confirmOf(t, rig.lastPost())
	if first == second || loopValue(t, first).Nonce == "" {
		t.Fatalf("two Confirms carry %q and %q, want two fresh nonces", first, second)
	}
}

// The loop Confirm helper T5 calls: revise, steer and amend bind their text as both th and maku_text,
// and each Confirm's click reaches its own route with that text. A text over its bound is refused
// before any card is drawn.
func TestLoopConfirmBindsTheText(t *testing.T) {
	for _, tc := range []struct {
		act, grammar, text string
		calls              func(*stubBroker) *[]chat.ActionRequest
	}{
		{actPlanRevise, chat.ActionPlanRevise, "use the v2 link instead", func(b *stubBroker) *[]chat.ActionRequest { return &b.plans }},
		{actSteer, chat.ActionConfirmSteer, "prefer the smaller diff", func(b *stubBroker) *[]chat.ActionRequest { return &b.steers }},
		{actAmend, chat.ActionConfirmAmend, "also fix the CONTRIBUTING link", func(b *stubBroker) *[]chat.ActionRequest { return &b.amends }},
	} {
		t.Run(tc.act, func(t *testing.T) {
			rig, _ := pauseRig(t, "plan_review", "plan", "steer", "amend")
			th := Thread{Channel: "C03", TS: proposalThreadTS}
			if got := rig.app.loopConfirm(t.Context(), th, tc.act, answerRoom, "U02DEF", tc.text); got != "proposed" {
				t.Fatalf("loopConfirm = %q", got)
			}
			confirm := rig.lastPost()
			id, value := confirmOf(t, confirm)
			v := loopValue(t, value)
			if id != tc.grammar || v.TH != intent.ConfirmHash(tc.text) || v.By != "U02DEF" || v.Nonce == "" || boundOf(t, confirm) != tc.text {
				t.Fatalf("confirm %s %+v bound %q", id, v, boundOf(t, confirm))
			}
			pressConfirm(t, rig, "U02DEF", confirm, "1729.0602")
			calls := rig.broker.loopCalls(tc.calls(rig.broker))
			if len(calls) != 1 || calls[0].Action != tc.grammar || calls[0].Text != tc.text {
				t.Fatalf("calls = %+v", calls)
			}
		})
	}
	rig, _ := pauseRig(t, "plan_review", "plan", "steer", "amend")
	th := Thread{Channel: "C03", TS: proposalThreadTS}
	for act, text := range map[string]string{
		actPlanRevise: "two\nlines", actSteer: strings.Repeat("s", intent.MaxSteerText+1), actAmend: " ",
	} {
		if got := rig.app.loopConfirm(t.Context(), th, act, answerRoom, "U02DEF", text); got != "ignored" {
			t.Fatalf("%s with %q = %q, want ignored", act, text, got)
		}
	}
	if n := len(rig.posts()); n != 0 {
		t.Fatalf("a refused text drew %d cards", n)
	}
	// A channel without the act draws nothing.
	rig2, _ := pauseRig(t, "plan_review")
	if got := rig2.app.loopConfirm(t.Context(), th, actSteer, answerRoom, "U02DEF", "x"); got != "not_enabled" {
		t.Fatalf("steer with the act off = %q", got)
	}
}

// The amendment's result line says what became of its issue comment.
func TestAmendResultLineNamesTheMirror(t *testing.T) {
	for mirror, want := range map[string]string{
		chat.MirrorPosted: actAmendedLine, chat.MirrorDuplicate: actAmendedLine,
		chat.MirrorPending: actAmendedPendingLine, chat.MirrorNoIssue: actAmendedNoIssueLine,
		chat.MirrorNotAllowed: actAmendedPendingLine,
	} {
		if _, line, _ := loopResultLine(actAmend, "amended", mirror, "U02DEF", "U02DEF"); line != want {
			t.Fatalf("mirror %s: %q, want %q", mirror, line, want)
		}
	}
}

// Under the Events API a loop Confirm's click is the broker's to verify: nothing is read before it
// answers, and a proof refusal or an unreachable broker says nothing. rate_limited is a verified
// answer and must reach the presser.
func TestSignedPauseConfirmIsSilentUntilVerified(t *testing.T) {
	for _, tc := range []struct {
		answer    string
		wantEdits int
		wantLine  string
	}{
		{"invalid_signature", 0, ""},
		{"unavailable", 0, ""},
		{"rate_limited", 1, lineRateLimit},
		{"plan_approved", 1, actPlanApprovedLine},
	} {
		t.Run(tc.answer, func(t *testing.T) {
			rig, _ := pauseRig(t, "plan_review", "plan")
			rig.webhook(pauseEvent("plan_review"))
			card := rig.lastPost()
			pressAct(t, rig, "U02DEF", card.ts, actionPlanApprove, pauseButtons(t, card)[0].Value, "1729.0601")
			confirm := rig.lastPost()
			f := newFakeVerify(t)
			eventsTransport(rig, f)
			rig.broker.actAnswer = tc.answer
			reads := len(rig.slack.readsMade())
			id, value := confirmOf(t, confirm)
			body := formBody(pressPayload(t, func(m map[string]any) {
				m["container"] = map[string]any{"type": "message", "message_ts": confirm.ts, "channel_id": "C03"}
				m["message"] = map[string]any{"ts": confirm.ts, "blocks": confirm.blocks}
				m["actions"] = action(id, value)
			}))
			if st := rig.postInteraction(body); st != http.StatusOK {
				t.Fatalf("press: %d", st)
			}
			calls := rig.broker.loopCalls(&rig.broker.plans)
			if len(calls) != 1 || calls[0].Proof == nil || calls[0].User != "" || calls[0].Text != "" {
				t.Fatalf("plans = %+v, want the click's proof alone", calls)
			}
			// Nothing is read before the broker answered a verified outcome; after a settled one,
			// the Confirm's metadata is read to close its pause card.
			if n := len(rig.slack.readsMade()) - reads; (tc.wantEdits == 0 && n != 0) || n > 1 {
				t.Fatalf("a signed click read Slack %d times", n)
			}
			if tc.answer == "plan_approved" {
				settled(t, rig, confirm, card, tc.wantLine)
				return
			}
			if tc.wantEdits > 0 {
				edits := rig.slack.proposalEdits()
				if len(edits) != tc.wantEdits || edits[0].ts != confirm.ts || edits[0].text != tc.wantLine || string(edits[0].blocks) != "[]" {
					t.Fatalf("%s: edits = %+v, want confirm updated with %q", tc.answer, edits, tc.wantLine)
				}
				return
			}
			if got := len(rig.slack.proposalEdits()) + len(rig.slack.whispers()); got != tc.wantEdits {
				t.Fatalf("%s: %d visible effects, want %d", tc.answer, got, tc.wantEdits)
			}
		})
	}
}

// Every new grammar id and opener reaches the act family: dispatch and knownAction agree.
func TestLoopIDsAreDispatched(t *testing.T) {
	for _, id := range []string{chat.ActionPlanApprove, chat.ActionPlanRevise, chat.ActionPlanSplit, chat.ActionSplitAccept,
		chat.ActionSplitDecline, chat.ActionConfirmSteer, chat.ActionConfirmAmend,
		actionPlanApprove, actionPlanSplit, actionSplitAccept, actionSplitDecline} {
		if !knownAction(id) {
			t.Fatalf("%s is not a known action", id)
		}
		rig, _ := pauseRig(t, "plan_review", "plan")
		in := interaction{Team: "T01ABC", User: "U02DEF", Channel: "C03", MessageTS: "1729.5000", ActionID: id,
			ActionTS: "1729.06" + strconv.Itoa(len(id)), Value: "v1|pause|x|" + answerRoom, inline: true}
		if got := rig.app.dispatch(t.Context(), in); got == "ignored" {
			t.Fatalf("%s was ignored by dispatch", id)
		}
	}
}

// Final review M1: a revise (on either transport) or a phrase-opened decision settles the round,
// so its pause card is closed (no stale opener approves the next round's plan) and the next
// plan_review is a new card even with the same text.
func TestReviseClosesThePauseCard(t *testing.T) {
	assertClosed := func(t *testing.T, rig *appRig, cardTS string) {
		t.Helper()
		var closed bool
		for _, e := range rig.slack.proposalEdits() {
			if e.ts == cardTS && string(e.blocks) == "[]" {
				closed = true
			}
		}
		if !closed {
			t.Fatalf("the pause card %s was not closed: %+v", cardTS, rig.slack.proposalEdits())
		}
		before := len(rig.posts())
		rig.webhook(pauseEvent("plan_review"))
		if len(rig.posts()) != before+1 {
			t.Fatal("the next round's identical pause posted no card")
		}
	}

	t.Run("socket revise", func(t *testing.T) {
		rig, _ := pauseRig(t, "plan_review", "plan")
		rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Author: "U02DEF"})
		rig.webhook(pauseEvent("plan_review"))
		card := rig.lastPost()
		rig.broker.actAnswer = "plan_revised"
		rig.threadMention("U02DEF", "1729.9001", "use the v2 link instead")
		confirm := rig.lastPost()
		if id, _ := confirmOf(t, confirm); id != chat.ActionPlanRevise {
			t.Fatalf("Confirm %s", id)
		}
		pressConfirm(t, rig, "U02DEF", confirm, "1729.0601")
		assertClosed(t, rig, card.ts)
	})

	t.Run("events revise", func(t *testing.T) {
		rig, _ := pauseRig(t, "plan_review", "plan")
		rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Author: "U02DEF"})
		rig.webhook(pauseEvent("plan_review"))
		card := rig.lastPost()
		rig.threadMention("U02DEF", "1729.9001", "use the v2 link instead")
		confirm := rig.lastPost()
		id, value := confirmOf(t, confirm)
		if id != chat.ActionPlanRevise {
			t.Fatalf("Confirm %s", id)
		}
		eventsTransport(rig, newFakeVerify(t))
		rig.broker.actAnswer = "plan_revised"
		body := formBody(pressPayload(t, func(m map[string]any) {
			m["container"] = map[string]any{"type": "message", "message_ts": confirm.ts, "channel_id": "C03"}
			m["message"] = map[string]any{"ts": confirm.ts, "blocks": confirm.blocks}
			m["actions"] = action(id, value)
		}))
		if st := rig.postInteraction(body); st != http.StatusOK {
			t.Fatalf("press: %d", st)
		}
		assertClosed(t, rig, card.ts)
	})

	t.Run("phrase approve closes pause card", func(t *testing.T) {
		rig, _ := pauseRig(t, "plan_review", "plan")
		rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Author: "U02DEF"})
		rig.webhook(pauseEvent("plan_review"))
		card := rig.lastPost()
		rig.broker.actAnswer = "plan_approved"
		rig.threadMention("U02DEF", "1729.9001", "approve plan")
		confirm := rig.lastPost()
		if id, _ := confirmOf(t, confirm); id != chat.ActionPlanApprove {
			t.Fatalf("Confirm %s", id)
		}
		pressConfirm(t, rig, "U02DEF", confirm, "1729.0601")
		assertClosed(t, rig, card.ts)
	})
}

// Final review M2: a standing refusal on a plan, split or amend says who may, never the stop line.
func TestLoopStandingRefusalLines(t *testing.T) {
	for _, code := range []string{"not_allowed", "not_maintainer", "not_permitted", "repository_permission"} {
		for act, want := range map[string]string{actPlanApprove: actPlanNotAllowedLine, actPlanRevise: actPlanNotAllowedLine,
			actSplitAccept: actSplitNotMaintainerLine, actAmend: actAmendNotAllowedLine} {
			if _, line, _ := loopResultLine(act, code, "", "U02DEF", "U02DEF"); line != want {
				t.Errorf("%s %s = %q, want %q", act, code, line, want)
			}
		}
	}
}

// D9: receiving room.team_comment during an active pause must not settle a.pauses, or a redelivered
// waiting_for_human webhook would post a duplicate pause card.
func TestTeamCommentDoesNotSettlePauseCard(t *testing.T) {
	rig, _ := pauseRig(t, "plan_review", "plan", "split")
	rig.webhook(pauseEvent("plan_review"))
	if got := len(rig.posts()); got != 1 {
		t.Fatalf("initial pause posts = %d, want 1", got)
	}
	rig.webhook(`{"type":"room.team_comment","room":"` + answerRoom + `","repo":"Smana/ai-native-ref","seq":42}`)
	rig.webhook(pauseEvent("plan_review"))
	if got := len(rig.posts()); got != 1 {
		t.Fatalf("posts after team_comment + redelivered pause = %d, want 1 (pause must stay settled=false)", got)
	}
}
