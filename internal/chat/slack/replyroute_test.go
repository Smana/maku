// SPDX-License-Identifier: Apache-2.0

package slack

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/chat"
	"github.com/Smana/maku/internal/intent"
	"github.com/Smana/maku/internal/summary"
)

// Home is the stub broker's /api/chat/home: an unlinked user. cmdBroker answers what a test sets.
func (b *stubBroker) Home(context.Context, string, string) (chat.Home, error) {
	return chat.Home{}, nil
}

type cmdBroker struct {
	*stubBroker
	home  chat.Home
	err   error
	asked []string
}

func (b *cmdBroker) Home(_ context.Context, team, user string) (chat.Home, error) {
	b.asked = append(b.asked, team+"/"+user)
	return b.home, b.err
}

const (
	readerUser = "U09XYZ"
	filerUser  = "U05FIL"
	otherRoom  = "bbbbbbbb"
)

// routerRig is a filed thread in C03 with intents set and the listed acts on, whose binding names
// U02DEF as the requester and U05FIL as the filer; the task waits in pause ("" for none).
func routerRig(t *testing.T, intents, pause string, intentActions ...string) (*appRig, *answerBroker) {
	t.Helper()
	rig, ab := actsRig(t, intentActions...)
	ch := rig.app.Channels["C03"]
	ch.Intents = intents
	rig.app.Channels["C03"] = ch
	rig.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS, Author: "U02DEF", Filer: filerUser})
	switch pause {
	case chat.PauseNeedsAuthor:
		ab.sum.Status.Phase, ab.sum.Status.ReasonCode, ab.sum.Status.Question = "Escalated", "needs_author", "which database?"
	case chat.PausePlanReview:
		ab.sum.Status.Phase, ab.sum.Status.ReasonCode = "AwaitingHuman", "plan_review"
	}
	return rig, ab
}

// confirms is every Confirm card the App posted.
func confirms(rig *appRig) []post {
	var out []post
	for _, p := range rig.posts() {
		if _, ok := p.meta.actPayload(); ok {
			out = append(out, p)
		}
	}
	return out
}

// Bug #5, R13: a linked reader reads; a write, a capture or tier 1 is the requester's or the filer's.
func TestRouter_NonAuthorReadOnlyOnly(t *testing.T) {
	rig, _ := routerRig(t, IntentsOn, chat.PauseNeedsAuthor, "stop", "steer", "amend", "answer")
	rig.broker.intentResult = IntentResult{Intent: "stop", Confidence: 0.99}

	rig.replySaid(readerUser, "1729.9001", "status")
	if p := rig.lastPost(); p.thread != proposalThreadTS || !strings.HasPrefix(p.text, "State: ") {
		t.Fatalf("a reader's status = %+v", p)
	}
	for i, text := range []string{"stop", "steer: x", "use postgres 17"} {
		rig.replySaid(readerUser, "1729.910"+string(rune('0'+i)), text)
	}
	if c := confirms(rig); len(c) != 0 {
		t.Fatalf("a reader drew %d Confirms", len(c))
	}
	if n := len(rig.broker.intents); n != 0 {
		t.Fatalf("a reader spent %d intent_classify calls", n)
	}
	w := rig.slack.whispers()
	stopLine := "Only <@U02DEF> or <@U05FIL> can do this from Slack. Maintainers: apply the `factory/stop` label on the issue." + readsStayLine
	steerLine := "Only <@U02DEF> or <@U05FIL> can do this from Slack. Maintainers: queue a note on the room page." + readsStayLine
	if len(w) != 2 || w[0].user != readerUser || w[0].thread != proposalThreadTS || w[0].text != stopLine || w[1].text != steerLine {
		t.Fatalf("whispers = %+v, want the requester-only lines, to the reader alone", w)
	}
	if p := rig.lastPost(); !strings.HasPrefix(p.text, "I only understand these here") {
		t.Fatalf("a reader's free text = %q, want the unknown line", p.text)
	}

	// The filer acts as the requester does.
	rig.replySaid(filerUser, "1729.9201", "stop")
	if c := confirms(rig); len(c) != 1 {
		t.Fatalf("the filer's stop drew %d Confirms", len(c))
	} else if m, _ := c[0].meta.actPayload(); m.Presser != filerUser || m.Action != actStop {
		t.Fatalf("the filer's Confirm = %+v", m)
	}
}

func TestRouter_StateAwareCapture_NeedsAuthorAndPlanReview(t *testing.T) {
	t.Run("needs_author", func(t *testing.T) {
		rig, _ := routerRig(t, IntentsOn, chat.PauseNeedsAuthor, "answer")
		rig.replySaid("U02DEF", "1729.9001", "use postgres 17")
		c := confirms(rig)
		if len(c) != 1 {
			t.Fatalf("Confirms = %d", len(c))
		}
		id, value := confirmOf(t, c[0])
		if v := loopValue(t, value); id != chat.ActionConfirmAnswer || v.TH != intent.ConfirmHash("use postgres 17") || v.By != "U02DEF" {
			t.Fatalf("answer Confirm %s %+v", id, v)
		}
		if n := len(rig.broker.intents); n != 0 {
			t.Fatalf("the capture spent %d classifications", n)
		}
	})
	t.Run("plan_review", func(t *testing.T) {
		rig, _ := routerRig(t, IntentsOn, chat.PausePlanReview, "plan")
		rig.replySaid("U02DEF", "1729.9001", "also update\n  docs")
		c := confirms(rig)
		if len(c) != 1 {
			t.Fatalf("Confirms = %d", len(c))
		}
		id, value := confirmOf(t, c[0])
		if v := loopValue(t, value); id != chat.ActionPlanRevise || v.TH != intent.ConfirmHash("also update docs") || boundOf(t, c[0]) != "also update docs" {
			t.Fatalf("revise Confirm %s %+v", id, v)
		}
		if n := len(rig.broker.intents); n != 0 {
			t.Fatalf("the capture spent %d classifications", n)
		}
	})
	// The DM carry-forward: a DM's answer is on (R4), so a DM capture draws its Confirm.
	t.Run("needs_author in a DM", func(t *testing.T) {
		rig, _ := routerRig(t, IntentsOff, chat.PauseNeedsAuthor)
		dmReply(rig, "use postgres 17")
		if c := confirms(rig); len(c) != 1 || c[0].channel != dmChan {
			t.Fatalf("DM Confirms = %+v", c)
		}
	})
	// R14: a thread following two rooms refuses the capture with the room page, and skips tier 1.
	t.Run("two rooms", func(t *testing.T) {
		rig, _ := routerRig(t, IntentsOn, chat.PauseNeedsAuthor, "answer", "stop")
		rig.slack.seed(Message{TS: "1729.0003", ThreadTS: proposalThreadTS, User: "U0BOT", Text: "Filed #43",
			Metadata: metaOf(t, filedEventType, MarkerPayload{Repo: "Smana/ai-native-ref", Room: otherRoom})})
		rig.threads.put(otherRoom, Thread{Channel: "C03", TS: proposalThreadTS, Author: "U02DEF"})
		rig.replySaid("U02DEF", "1729.9001", "use postgres 17")
		rig.replySaid("U02DEF", "1729.9002", "stop")
		rig.replySaid("U02DEF", "1729.9003", "status")
		w := rig.slack.whispers()
		if len(confirms(rig)) != 0 || len(rig.broker.intents) != 0 || len(w) != 2 ||
			!strings.HasPrefix(w[0].text, manyRoomsLine) || !strings.Contains(w[0].text, "/r/"+otherRoom) {
			t.Fatalf("two rooms: confirms %d, intents %d, whispers %+v", len(confirms(rig)), len(rig.broker.intents), w)
		}
		if p := rig.lastPost(); !strings.HasPrefix(p.text, "State: ") {
			t.Fatalf("a read in two rooms = %q, want the latest room's status", p.text)
		}
		// Free text with no capture on is the unknown line: tier 1 is skipped, not asked.
		rig2, _ := routerRig(t, IntentsOn, "", "stop")
		rig2.slack.seed(Message{TS: "1729.0003", ThreadTS: proposalThreadTS, User: "U0BOT", Text: "Filed #43",
			Metadata: metaOf(t, filedEventType, MarkerPayload{Repo: "Smana/ai-native-ref", Room: otherRoom})})
		rig2.threads.put(otherRoom, Thread{Channel: "C03", TS: proposalThreadTS, Author: "U02DEF"})
		rig2.replySaid("U02DEF", "1729.9001", "how about the other one")
		if len(rig2.broker.intents) != 0 || !strings.HasPrefix(rig2.lastPost().text, "I only understand these here") {
			t.Fatalf("two rooms asked tier 1: %d", len(rig2.broker.intents))
		}
	})
}

// Bug #3a: under the broker's live mode a label earns its Confirm or its answer; shadow records only.
func TestRouter_Tier1LiveGraduatesReadAndWrite(t *testing.T) {
	live := func(t *testing.T, intents string, res IntentResult) *appRig {
		t.Helper()
		rig, _ := routerRig(t, intents, "", "retry")
		rig.broker.intentResult = res
		rig.replySaid("U02DEF", "1729.9001", "can you bump to a stronger model and try again?")
		return rig
	}
	t.Run("a live write label posts its Confirm", func(t *testing.T) {
		rig := live(t, IntentsOn, IntentResult{Intent: "retry_deeper", Confidence: 0.91})
		c := confirms(rig)
		if len(c) != 1 {
			t.Fatalf("Confirms = %d", len(c))
		}
		if id, v := confirmOf(t, c[0]); id != chat.ActionConfirmRetryDeeper || loopValue(t, v).By != "U02DEF" {
			t.Fatalf("Confirm %s %s", id, v)
		}
		if got := intentCounts(rig); got["1/retry_deeper/proposed"] != 1 {
			t.Fatalf("counted %v", got)
		}
		if n := len(rig.broker.retriedCalls()); n != 0 {
			t.Fatalf("a label acted: %d retries", n)
		}
	})
	t.Run("a live read label answers", func(t *testing.T) {
		rig := live(t, IntentsOn, IntentResult{Intent: "pr", Confidence: 0.95})
		if p := rig.lastPost(); p.text != noPRLine {
			t.Fatalf("answer = %q", p.text)
		}
		if got := intentCounts(rig); got["1/pr/answered"] != 1 {
			t.Fatalf("counted %v", got)
		}
	})
	t.Run("unknown or low confidence hints", func(t *testing.T) {
		rig := live(t, IntentsOn, IntentResult{Intent: "unknown", Confidence: 0.4})
		if p := rig.lastPost(); !strings.HasPrefix(p.text, "I only understand these here") || len(confirms(rig)) != 0 {
			t.Fatalf("hint = %q", p.text)
		}
		if got := intentCounts(rig); got["1/unknown/hinted"] != 1 {
			t.Fatalf("counted %v", got)
		}
	})
	for name, tc := range map[string]struct {
		intents string
		res     IntentResult
	}{
		"the broker marks shadow": {IntentsOn, IntentResult{Intent: "retry_deeper", Confidence: 0.91, Shadow: true}},
		"the channel is shadow":   {IntentsShadow, IntentResult{Intent: "retry_deeper", Confidence: 0.91}},
	} {
		t.Run(name, func(t *testing.T) {
			rig := live(t, tc.intents, tc.res)
			if len(confirms(rig)) != 0 || !strings.HasPrefix(rig.lastPost().text, "I only understand these here") {
				t.Fatalf("shadow acted: %+v", rig.posts())
			}
			if got := intentCounts(rig); got["1/retry_deeper/shadowed"] != 1 {
				t.Fatalf("counted %v", got)
			}
		})
	}
	t.Run("off never asks", func(t *testing.T) {
		rig := live(t, IntentsOff, IntentResult{Intent: "retry_deeper", Confidence: 0.91})
		if n := len(rig.broker.intents); n != 0 {
			t.Fatalf("%d classifications", n)
		}
	})
	t.Run("an act that is off narrows the label", func(t *testing.T) {
		rig, _ := routerRig(t, IntentsOn, "", "retry")
		rig.broker.intentResult = IntentResult{Intent: "amend", Text: "also the docs", Confidence: 0.9}
		rig.replySaid("U02DEF", "1729.9001", "oh and also the docs")
		if len(confirms(rig)) != 0 || rig.lastPost().text != actAmendDisabledLine {
			t.Fatalf("posts %+v", rig.posts())
		}
		if got := intentCounts(rig); got["1/amend/act_off"] != 1 {
			t.Fatalf("counted %v", got)
		}
	})
	t.Run("a DM follows the broker", func(t *testing.T) {
		rig, _ := routerRig(t, IntentsOff, "")
		rig.broker.intentResult = IntentResult{Intent: "amend", Text: "also the docs", Confidence: 0.9}
		dmReply(rig, "oh and also the docs")
		c := confirms(rig)
		if len(rig.broker.intents) != 1 || len(c) != 1 || boundOf(t, c[0]) != "also the docs" {
			t.Fatalf("DM: intents %d, confirms %+v", len(rig.broker.intents), c)
		}
	})
}

// The click on a reply's Confirm is the one write: its route, the bound text, and Cancel dismisses.
func TestRouter_ConfirmClickExecutesActionWithTextHash(t *testing.T) {
	t.Run("steer under socket", func(t *testing.T) {
		rig, _ := routerRig(t, IntentsOff, "", "steer", "amend")
		rig.replySaid("U02DEF", "1729.9001", "steer: prefer the smaller diff")
		c := confirms(rig)
		if len(c) != 1 {
			t.Fatalf("Confirms = %d", len(c))
		}
		id, v := confirmOf(t, c[0])
		if id != chat.ActionConfirmSteer || loopValue(t, v).TH != intent.ConfirmHash("prefer the smaller diff") {
			t.Fatalf("Confirm %s %s", id, v)
		}
		pressConfirm(t, rig, "U02DEF", c[0], "1729.0601")
		calls := rig.broker.loopCalls(&rig.broker.steers)
		if len(calls) != 1 || calls[0].Text != "prefer the smaller diff" || calls[0].Action != chat.ActionConfirmSteer {
			t.Fatalf("steers = %+v", calls)
		}
		if e := rig.slack.proposalEdits(); len(e) != 1 || e[0].text != actQueuedLine {
			t.Fatalf("edits = %+v", e)
		}
	})
	t.Run("edit queued note and withdraw", func(t *testing.T) {
		rig, ab := routerRig(t, IntentsOff, "", "steer")
		ab.sum.Queued.Items = []summary.QueuedNote{{Ref: 11, Author: "human:u2", Text: "old typo"}}
		rig.broker.steerSeq = 15
		rig.replySaid("U02DEF", "1729.9001", "edit: fixed note")
		c := confirms(rig)
		if len(c) != 1 {
			t.Fatalf("Confirms = %d", len(c))
		}
		if !strings.Contains(c[0].text, "old typo") {
			t.Fatalf("Confirm does not show old text: %q", c[0].text)
		}
		id, v := confirmOf(t, c[0])
		val := loopValue(t, v)
		if id != chat.ActionConfirmSteerEdit || val.Ref != 11 || val.TH != intent.ConfirmHash("fixed note") {
			t.Fatalf("Confirm %s %+v", id, val)
		}
		pressConfirm(t, rig, "U02DEF", c[0], "1729.0601")
		calls := rig.broker.loopCalls(&rig.broker.steers)
		if len(calls) != 1 || calls[0].Action != chat.ActionConfirmSteerEdit || calls[0].Ref != 11 || calls[0].Text != "fixed note" {
			t.Fatalf("steers = %+v", calls)
		}
		// Ack edit attaches a Withdraw button bound to seq 15.
		edits := rig.slack.proposalEdits()
		if len(edits) != 1 || edits[0].text != actEditedLine || !strings.Contains(string(edits[0].blocks), chat.ActionConfirmSteerWithdraw) {
			t.Fatalf("edits = %+v", edits)
		}
	})
	t.Run("amend cancelled", func(t *testing.T) {
		rig, _ := routerRig(t, IntentsOff, "", "amend")
		rig.replySaid("U02DEF", "1729.9001", "amend: also fix the docs")
		c := confirms(rig)
		if len(c) != 1 {
			t.Fatalf("Confirms = %d", len(c))
		}
		pressAct(t, rig, "U02DEF", c[0].ts, actionActCancel, "v1|act|amend|"+answerRoom, "1729.0601")
		if n := len(rig.broker.loopCalls(&rig.broker.amends)); n != 0 {
			t.Fatalf("a cancelled amendment reached the broker %d times", n)
		}
		if e := rig.slack.proposalEdits(); len(e) != 1 || e[0].text != "Cancelled by <@U02DEF>." {
			t.Fatalf("edits = %+v", e)
		}
	})
	t.Run("steer under events carries the raw proof", func(t *testing.T) {
		rig, _ := routerRig(t, IntentsOff, "", "steer")
		rig.replySaid("U02DEF", "1729.9001", "steer: prefer the smaller diff")
		confirm := confirms(rig)[0]
		eventsTransport(rig, newFakeVerify(t))
		rig.broker.actAnswer = "queued"
		id, value := confirmOf(t, confirm)
		body := formBody(pressPayload(t, func(m map[string]any) {
			m["container"] = map[string]any{"type": "message", "message_ts": confirm.ts, "channel_id": "C03"}
			m["message"] = map[string]any{"ts": confirm.ts, "blocks": confirm.blocks}
			m["actions"] = action(id, value)
		}))
		if st := rig.postInteraction(body); st != http.StatusOK {
			t.Fatalf("press: %d", st)
		}
		calls := rig.broker.loopCalls(&rig.broker.steers)
		if len(calls) != 1 || calls[0].Proof == nil || calls[0].User != "" || calls[0].Text != "prefer the smaller diff" {
			t.Fatalf("steers = %+v, want the proof and the bound text the broker compares", calls)
		}
	})
}

// Tier 0's loop phrases: a phase-bound write outside its pause, and an act that is off.
func TestRouterTier0LoopPhrases(t *testing.T) {
	rig, _ := routerRig(t, IntentsOff, "", "plan")
	rig.replySaid("U02DEF", "1729.9001", "approve plan")
	if p := rig.lastPost(); p.text != actNoPlanLine {
		t.Fatalf("approve plan while running = %q", p.text)
	}
	rig.replySaid("U02DEF", "1729.9002", "amend: x")
	if p := rig.lastPost(); p.text != actAmendDisabledLine {
		t.Fatalf("amend off = %q", p.text)
	}
	rig2, _ := routerRig(t, IntentsOff, chat.PausePlanReview, "plan")
	rig2.replySaid("U02DEF", "1729.9001", "approve plan")
	c := confirms(rig2)
	if len(c) != 1 {
		t.Fatalf("Confirms = %d", len(c))
	}
	if id, _ := confirmOf(t, c[0]); id != chat.ActionPlanApprove || boundOf(t, c[0]) != intent.PauseLine(chat.ActionPlanApprove, 42) {
		t.Fatalf("approve Confirm %s %q", id, boundOf(t, c[0]))
	}
}

const dmChan = "D0123ABC"

// dmReply is a reply from U02DEF in the filed thread when it is the user's DM with the App.
func dmReply(rig *appRig, text string) {
	rig.t.Helper()
	rig.app.Repos = &stubRepos{repos: map[string]chat.Repos{"U02DEF": {Linked: true, Repositories: []chat.Repo{
		{Repository: "Smana/ai-native-ref", Eligible: true, MaxCostUSD: 3}}}}}
	rig.threads.put(answerRoom, Thread{Channel: dmChan, TS: proposalThreadTS, Author: "U02DEF"})
	rig.slack.seed(Message{TS: "1729.9001", ThreadTS: proposalThreadTS, User: "U02DEF", Text: text})
	rig.event(`{"type":"message","channel":"` + dmChan + `","user":"U02DEF","thread_ts":"` + proposalThreadTS +
		`","ts":"1729.9001","text":` + jsonString(text) + `}`)
}

// R12: inbox, my tasks and help answer without a model, privately: whispered from a channel, inline
// in a DM. An item's text is a person's words, rendered inert.
func TestTopLevelCommands(t *testing.T) {
	home := chat.Home{Linked: true,
		Needs: []chat.HomeNeed{{What: "approve <!channel> push", URL: "https://rooms.example/r/aaaaaaaa", Channel: "C03", Thread: "1729.0001"}},
		Rooms: []chat.HomeRoom{{Room: "aaaaaaaa", Title: "fix *the* link", Repository: "Smana/x", Phase: "Running", URL: "https://rooms.example/r/aaaaaaaa"}}}
	rigOf := func(t *testing.T) (*appRig, *cmdBroker) {
		rig, _ := withProposals(t)
		cb := &cmdBroker{stubBroker: rig.broker, home: home}
		rig.app.Broker = cb
		return rig, cb
	}
	t.Run("a channel mention whispers", func(t *testing.T) {
		rig, cb := rigOf(t)
		rig.mention("C03", "1729.0100", "<@U0BOT> inbox")
		dms := rig.slack.dms("U02DEF")
		if len(dms) != 1 || len(cb.asked) != 1 || len(rig.broker.handoffCalls()) != 0 {
			t.Fatalf("dms %+v, home reads %v, handoffs %d", dms, cb.asked, len(rig.broker.handoffCalls()))
		}
		want := "Waiting on you:\n• approve &lt;!channel&gt; push: <https://rooms.example/r/aaaaaaaa|open> | <https://slack.com/archives/C03/p17290001|thread>"
		if dms[0].text != want {
			t.Fatalf("inbox = %q, want %q", dms[0].text, want)
		}
		for _, p := range rig.posts() {
			if p.channel == "C03" && strings.Contains(p.text, "push") {
				t.Fatalf("the inbox reached the channel: %q", p.text)
			}
		}
	})
	t.Run("status at the top of a channel is my tasks", func(t *testing.T) {
		rig, _ := rigOf(t)
		rig.mention("C03", "1729.0100", "<@U0BOT> status")
		if dms := rig.slack.dms("U02DEF"); len(dms) != 1 || !strings.Contains(dms[0].text, "fix *the* link | Smana/x | Running") {
			t.Fatalf("my tasks = %+v", dms)
		}
	})
	t.Run("a DM answers inline", func(t *testing.T) {
		for _, text := range []string{"my tasks", "help"} {
			rig, _ := rigOf(t)
			got := rig.app.dm(t.Context(), slackEvent{Type: "message", Channel: dmChan, User: "U02DEF", TS: "1729.0001", Text: text})
			if p := rig.lastPost(); got != "answered" || p.channel != dmChan || p.thread != "1729.0001" || len(rig.broker.handoffCalls()) != 0 {
				t.Fatalf("%s: %q %+v", text, got, p)
			}
		}
	})
	t.Run("help names the Room UI", func(t *testing.T) {
		rig, _ := rigOf(t)
		rig.app.dm(t.Context(), slackEvent{Type: "message", Channel: dmChan, User: "U02DEF", TS: "1729.0001", Text: "help"})
		if p := rig.lastPost(); !strings.Contains(p.text, "`steer: …`") || !strings.HasSuffix(p.text, "Room UI: <https://rooms.example|rooms.example>") {
			t.Fatalf("help = %q", p.text)
		}
	})
	t.Run("an unreadable home says so", func(t *testing.T) {
		rig, cb := rigOf(t)
		cb.err = errors.New("down")
		rig.app.dm(t.Context(), slackEvent{Type: "message", Channel: dmChan, User: "U02DEF", TS: "1729.0001", Text: "inbox"})
		if p := rig.lastPost(); p.text != homeUnreadLine {
			t.Fatalf("line = %q", p.text)
		}
	})
	t.Run("status inside a thread is not a command", func(t *testing.T) {
		if _, ok := topLevelCommand(slackEvent{TS: "1729.0101", ThreadTS: "1729.0001"}, "status"); ok {
			t.Fatal("a threaded status read as my tasks")
		}
		for _, text := range []string{"needs me", "what needs me?"} {
			if _, ok := topLevelCommand(slackEvent{TS: "1729.0101", ThreadTS: "1729.0001"}, text); ok {
				t.Fatalf("a threaded %q read as inbox", text)
			}
		}
		if c, ok := topLevelCommand(slackEvent{TS: "1729.0101", ThreadTS: "1729.0001"}, "inbox"); !ok || c != chat.CmdInbox {
			t.Fatal("a threaded inbox is still a command")
		}
	})
}

// loopConfirm's refusals reach the thread: a task the broker could not read, or a restricted room.
func TestRouterLoopConfirmRefusalsAreSaid(t *testing.T) {
	rig, ab := routerRig(t, IntentsOff, chat.PausePlanReview, "plan")
	ab.sumErr = errLogUnreadable
	rig.replySaid("U02DEF", "1729.9001", "approve plan")
	if len(confirms(rig)) != 0 || rig.lastPost().text != actUnavailableLine {
		t.Fatalf("unreadable task: %+v", rig.posts())
	}
	rig2, ab2 := routerRig(t, IntentsOff, chat.PausePlanReview, "plan")
	rig2.app.Broker = restrictedBroker{ab2}
	rig2.replySaid("U02DEF", "1729.9001", "approve plan")
	if len(confirms(rig2)) != 0 || rig2.lastPost().text != actPrivateLine {
		t.Fatalf("restricted task: %+v", rig2.posts())
	}
}

// R13 fails closed: no binding, a binding naming no one, or a thread map that could not be read gives
// nobody standing — not even the thread's root author — so nothing is captured, confirmed or classified.
func TestRouterRequesterFailsClosed(t *testing.T) {
	for name, tc := range map[string]struct {
		bind func(*appRig)
		line string
	}{
		"no binding":            {func(r *appRig) { r.threads.m = map[string]Thread{} }, "Only the task's requester can do this from Slack. Maintainers: apply the `factory/stop` label on the issue." + readsStayLine},
		"a binding of no one":   {func(r *appRig) { r.threads.put(answerRoom, Thread{Channel: "C03", TS: proposalThreadTS}) }, "Only the task's requester can do this from Slack. Maintainers: apply the `factory/stop` label on the issue." + readsStayLine},
		"an unreadable binding": {func(r *appRig) { r.app.Threads = failingThreads{r.threads} }, actUnavailableLine},
	} {
		t.Run(name, func(t *testing.T) {
			rig, _ := routerRig(t, IntentsOn, chat.PauseNeedsAuthor, "stop", "answer")
			rig.broker.intentResult = IntentResult{Intent: "stop", Confidence: 0.99}
			tc.bind(rig)
			rig.replySaid("U02DEF", "1729.9001", "use postgres 17") // the thread's root author
			rig.replySaid("U02DEF", "1729.9002", "stop")
			if len(confirms(rig)) != 0 || len(rig.broker.intents) != 0 {
				t.Fatalf("confirms %d, classifications %d", len(confirms(rig)), len(rig.broker.intents))
			}
			if w := rig.slack.whispers(); len(w) != 1 || w[0].text != tc.line {
				t.Fatalf("whispers = %+v, want %q", w, tc.line)
			}
		})
	}
}

// spec §4.3: `answer: …` and `next run: …` are tier 0 phrases.
func TestRouterAnswerAndNextRunPrefixes(t *testing.T) {
	rig, _ := routerRig(t, IntentsOff, chat.PauseNeedsAuthor, "answer", "steer")
	rig.replySaid("U02DEF", "1729.9001", "answer: postgres 17")
	rig.replySaid("U02DEF", "1729.9002", "next run: prefer the smaller diff")
	c := confirms(rig)
	if len(c) != 2 {
		t.Fatalf("Confirms = %d", len(c))
	}
	if id, _ := confirmOf(t, c[0]); id != chat.ActionConfirmAnswer || boundOf(t, c[0]) != "postgres 17" {
		t.Fatalf("answer: Confirm %s %q", id, boundOf(t, c[0]))
	}
	if id, _ := confirmOf(t, c[1]); id != chat.ActionConfirmSteer || boundOf(t, c[1]) != "prefer the smaller diff" {
		t.Fatalf("next run: Confirm %s %q", id, boundOf(t, c[1]))
	}
}

// Final review I2: anyone in the thread may say `accept split` or `decline split`; the Confirm is
// theirs, and a plan decision stays the requester's.
func TestRouterSplitPhrasesAreOpenToTheThread(t *testing.T) {
	rig, ab := routerRig(t, IntentsOff, "", "split", "plan")
	ab.sum.Status.Phase, ab.sum.Status.ReasonCode = "Escalated", "split_proposed"
	rig.replySaid(readerUser, "1729.9001", "decline split")
	c := confirms(rig)
	if len(c) != 1 {
		t.Fatalf("Confirms = %d, whispers %+v", len(c), rig.slack.whispers())
	}
	if id, v := confirmOf(t, c[0]); id != chat.ActionSplitDecline || loopValue(t, v).By != readerUser {
		t.Fatalf("Confirm %s %s", id, v)
	}
	rig.replySaid(readerUser, "1729.9002", "approve plan")
	if w := rig.slack.whispers(); len(w) != 1 || !strings.Contains(w[0].text, "/factory plan") {
		t.Fatalf("a reader's approve plan: %+v", w)
	}
}
