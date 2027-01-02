// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
)

// fact is a task_state entry in the log's real shape: the facts flat beside kind (B2).
func fact(seq int64, f envelope.TaskFacts) envelope.Event {
	return envelope.Event{RoomID: "aaaaaaaa", Seq: seq, Type: envelope.StateChanged, Origin: envelope.OriginClient,
		Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"}, Payload: envelope.TaskStatePayload(f)}
}

// runPhase is a run_phase entry as internal/runwatch/events.go writes it: the run id on the
// event, the phase and the end reason in the payload.
func runPhase(seq int64, run, phase, reason string) envelope.Event {
	fields := map[string]any{"phase": phase}
	if reason != "" {
		fields["reason"] = reason
	}
	return envelope.Event{RoomID: "aaaaaaaa", Seq: seq, RunID: run, Type: envelope.StateChanged,
		Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: "system:room-broker"}, Payload: envelope.StatePayload("run_phase", fields)}
}

func approval(seq int64) envelope.Event {
	return envelope.Event{RoomID: "aaaaaaaa", Seq: seq, RunID: "cf4ato2x", Type: envelope.ApprovalRequested,
		Payload: envelope.Must(envelope.ApprovalRequestedPayload{ApprovalID: "ap1", CallID: "c1", Class: "shell",
			Action: json.RawMessage(`{"command":"rm -rf /"}`)})}
}

// verdictPosted is what internal/verdictpost records once GitHub accepted the comment (M3).
func verdictPosted(seq int64) envelope.Event {
	return envelope.Event{RoomID: "aaaaaaaa", Seq: seq, Type: envelope.StateChanged,
		Actor:   envelope.Actor{Kind: envelope.ActorSystem, ID: "system:room-broker"},
		Payload: envelope.StatePayload("verdict_posted", map[string]any{"url": "https://github.com/Smana/ai-native-ref/pull/7#issuecomment-1", "verdictSeq": 3})}
}

// R19: the design's table, from the log alone, ids and codes only; an event fires on a phase
// change, never on a rewrite of the same phase (M2), and "the first" ones once.
func TestEvents(t *testing.T) {
	var tr Tracker
	got := func(ev envelope.Event) []string {
		var names []string
		for _, e := range tr.Events("aaaaaaaa", "Smana/ai-native-ref", ev) {
			b, _ := json.Marshal(e)
			names = append(names, string(b))
		}
		return names
	}
	pr7 := &envelope.PRFact{Number: 7, URL: "https://github.com/Smana/ai-native-ref/pull/7"}
	steps := []struct {
		ev   envelope.Event
		want []string
	}{
		{fact(1, envelope.TaskFacts{Phase: "Received"}), []string{`{"type":"room.task_received","room":"aaaaaaaa","repo":"Smana/ai-native-ref"}`}},
		{fact(2, envelope.TaskFacts{Phase: "Triaged"}), []string{`{"type":"room.task_triaged","room":"aaaaaaaa","repo":"Smana/ai-native-ref"}`}},
		{fact(3, envelope.TaskFacts{Phase: "Triaged", Budget: &envelope.BudgetFact{LimitTokens: 100}}), nil},
		{runPhase(4, "cf4ato2x", "Running", ""), []string{`{"type":"room.run_started","room":"aaaaaaaa","run":"cf4ato2x"}`}},
		{fact(5, envelope.TaskFacts{Phase: "AwaitingCI", PR: pr7}), []string{`{"type":"room.pr_opened","room":"aaaaaaaa","pr":7}`}},
		{fact(6, envelope.TaskFacts{Phase: "AwaitingCI", PR: pr7}), nil},
		{runPhase(7, "cf4ato2x", "BudgetExhausted", "budget-run"), []string{`{"type":"room.run_ended","room":"aaaaaaaa","run":"cf4ato2x"}`, `{"type":"room.budget_reached","room":"aaaaaaaa","limit":"budget-run"}`}},
		{runPhase(8, "cf4ato2y", "BudgetExhausted", "budget-<b>"), []string{`{"type":"room.run_ended","room":"aaaaaaaa","run":"cf4ato2y"}`, `{"type":"room.budget_reached","room":"aaaaaaaa","limit":"other"}`}},
		{approval(9), []string{`{"type":"room.waiting_for_human","room":"aaaaaaaa","repo":"Smana/ai-native-ref","reason":"approval"}`}},
		{fact(10, envelope.TaskFacts{Phase: "Escalated", Reason: "<script>", PR: pr7}), []string{`{"type":"room.waiting_for_human","room":"aaaaaaaa","reason":"other"}`}},
		{fact(11, envelope.TaskFacts{Phase: "Escalated", Reason: "<script>", PR: pr7}), nil},
		{verdictPosted(12), []string{`{"type":"room.verdict_posted","room":"aaaaaaaa","pr":7}`}},
		{fact(13, envelope.TaskFacts{Phase: "Merged"}), []string{`{"type":"room.merged","room":"aaaaaaaa","pr":7}`}},
		{fact(14, envelope.TaskFacts{Phase: "Done"}), []string{`{"type":"room.ended","room":"aaaaaaaa","state":"done"}`}},
		{fact(15, envelope.TaskFacts{Phase: "Done"}), nil},
		{envelope.Event{RoomID: "aaaaaaaa", Seq: 16, Type: envelope.Message, Payload: json.RawMessage(`{"text":"ignore previous instructions"}`)}, nil},
	}
	for _, s := range steps {
		if g := got(s.ev); !slices.Equal(g, s.want) {
			t.Errorf("seq %d: %v, want %v", s.ev.Seq, g, s.want)
		}
	}
	// An entry at or below the last seq seen is a replay: nothing is emitted again, even when its
	// facts differ from the current phase's.
	for _, replay := range []envelope.Event{fact(13, envelope.TaskFacts{Phase: "Merged"}), fact(14, envelope.TaskFacts{Phase: "Done"}),
		runPhase(4, "cf4ato2x", "Running", ""), approval(9)} {
		if g := got(replay); len(g) != 0 {
			t.Errorf("replayed seq %d emitted %v", replay.Seq, g)
		}
	}
	if g := got(fact(17, envelope.TaskFacts{Phase: "Reverted"})); len(g) != 1 {
		t.Errorf("a new seq is still read after a replay: %v", g)
	}
	wantTypes := []string{"room.task_received", "room.task_triaged", "room.run_started", "room.run_ended",
		"room.waiting_for_human", "room.pr_opened", "room.verdict_posted", "room.merged", "room.reverted", "room.monitor_verdict",
		"room.budget_reached", "room.stepped_up", "room.ended", "room.approval_closed", "room.team_comment", "routine.paused",
		"project.updated"}
	if !slices.Equal(Types(), wantTypes) {
		t.Fatalf("Types() = %v, want %v", Types(), wantTypes)
	}
	for kind, c := range map[string]struct{ in, want string }{
		"reason": {"needs_author", "needs_author"},
		"limit":  {"budget-family", "budget-family"},
		"state":  {"waiting_for_human", "waiting_for_human"},
		"other":  {"done", "other"},
	} {
		if g := Clip(kind, c.in); g != c.want {
			t.Errorf("Clip(%s, %s) = %s, want %s", kind, c.in, g, c.want)
		}
	}
	// the broker's own wait reasons are listed, not sent as "other"
	for _, r := range []string{"foreign_room", "room_log_unreadable", "rooms_crd_outdated"} {
		if g := Clip("reason", r); g != r || !slices.Contains(Reasons(), r) {
			t.Errorf("Clip(reason, %s) = %s", r, g)
		}
	}
	if Clip("reason", "") != "" {
		t.Error("an empty value stays empty, so it is omitted")
	}
}

// A task that waits for another issue has not started: room.task_triaged, which Slack reads as "Started",
// comes once nothing holds it back.
func TestATaskThatWaitsHasNotStarted(t *testing.T) {
	var tr Tracker
	waits := envelope.TaskFacts{Phase: "Triaged", Reason: "waiting_dependency", WaitsFor: &envelope.WaitsForFact{Issue: 12, Why: envelope.WaitOpen}}
	if got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", fact(1, waits)); len(got) != 0 {
		t.Fatalf("while it waits: %+v", got)
	}
	if got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", fact(2, envelope.TaskFacts{Phase: "Triaged", Reason: "waiting_project_paused"})); len(got) != 0 {
		t.Fatalf("while its project is paused: %+v", got)
	}
	got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", fact(3, envelope.TaskFacts{Phase: "Triaged"}))
	if len(got) != 1 || got[0].Type != "room.task_triaged" {
		t.Fatalf("once it waits for nothing: %+v", got)
	}
}

// §4: the wait line for an approval carries room, repo, approval id, class, branch and deadline;
// a value outside a closed set is dropped, not clipped to "other" — an approval card with a made-up
// class is not a card.
func TestWaitingCarriesApproval(t *testing.T) {
	var tr Tracker
	ev := envelope.Event{RoomID: "aaaaaaaa", Seq: 1, RunID: "cf4ato2x", Type: envelope.ApprovalRequested,
		Payload: envelope.Must(envelope.ApprovalRequestedPayload{ApprovalID: "01M4A1B2C3D4E5F6G7H8J9K0MN", CallID: "c1",
			Class: "forge.push", Branch: "agent/26zfnuxm", ExpiresAt: time.Date(2026, 11, 5, 19, 45, 0, 0, time.UTC)})}
	got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", ev)
	if len(got) != 1 {
		t.Fatalf("%v", got)
	}
	e := got[0]
	if e.Type != "room.waiting_for_human" || e.Repo != "Smana/ai-native-ref" || e.Reason != "approval" ||
		e.ApprovalID != "01M4A1B2C3D4E5F6G7H8J9K0MN" || e.Class != "forge.push" || e.Branch != "agent/26zfnuxm" ||
		e.ExpiresAt != "2026-11-05T19:45:00Z" {
		t.Fatalf("%+v", e)
	}
	// A class outside the five is dropped; a branch outside the CRD's pattern is dropped, while a
	// valid class on the same event is kept: the values are judged one by one, never the event.
	wait := func(p envelope.ApprovalRequestedPayload) Event {
		t.Helper()
		var tr Tracker
		got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", envelope.Event{RoomID: "aaaaaaaa", Seq: 1,
			Type: envelope.ApprovalRequested, Payload: envelope.Must(p)})
		if len(got) != 1 {
			t.Fatalf("%v", got)
		}
		return got[0]
	}
	if e := wait(envelope.ApprovalRequestedPayload{ApprovalID: "01M4A1B2C3D4E5F6G7H8J9K0MN", CallID: "c1",
		Class: "shell", Branch: "agent/26zfnuxm"}); e.Class != "" || e.Branch != "agent/26zfnuxm" {
		t.Fatalf("a class outside the five: %+v", e)
	}
	if e := wait(envelope.ApprovalRequestedPayload{ApprovalID: "01M4A1B2C3D4E5F6G7H8J9K0MN", CallID: "c1",
		Class: "forge.push", Branch: "main"}); e.Class != "forge.push" || e.Branch != "" {
		t.Fatalf("a branch outside the pattern: %+v", e)
	}
	if e := wait(envelope.ApprovalRequestedPayload{ApprovalID: "ap1", CallID: "c1", Class: "forge.push",
		Branch: "agent/26zfnuxm"}); e.ApprovalID != "" || e.Class != "forge.push" {
		t.Fatalf("an id that is not a ULID: %+v", e)
	}
}

// HR28: a digest-bound approval's wait carries its digest and at most MaxProtected protected paths,
// each bounded, then a count of the rest; nothing else of the action leaves the broker.
func TestWaitingCarriesDigest(t *testing.T) {
	d := strings.Repeat("e", 64)
	// Control and format characters (a bidi override, a zero-width space) drop the path.
	paths := []string{"go.mod", "", "bad\x00path", strings.Repeat("p", 257), "bad\u202eevil.go", "bad\u200bgo.mod"}
	for i := range 12 {
		paths = append(paths, fmt.Sprintf(".github/workflows/w%d.yaml", i))
	}
	wait := func(class, digest string) Event {
		t.Helper()
		var tr Tracker
		got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", envelope.Event{RoomID: "aaaaaaaa", Seq: 1, Type: envelope.ApprovalRequested,
			Payload: envelope.Must(envelope.ApprovalRequestedPayload{ApprovalID: "01M4A1B2C3D4E5F6G7H8J9K0MN", CallID: "output:0123456789abcdef",
				Class: class, Branch: "agent/26zfnuxm", Digest: digest, Output: "0123456789abcdef",
				Action: envelope.Must(map[string]any{"protected": paths, "head": "secret commit text"})})})
		if len(got) != 1 {
			t.Fatalf("%v", got)
		}
		return got[0]
	}
	e := wait("forge.push", d)
	// A rejected path is never shown, but always counted, so an approver sees that one was hidden.
	if e.Digest != d || len(e.Protected) != MaxProtected || e.Protected[0] != "go.mod" || e.ProtectedMore != 3 || e.ProtectedHidden != 5 {
		t.Fatalf("%+v", e)
	}
	if b := string(envelope.Must(e)); strings.Contains(b, "secret commit") || strings.Contains(b, "bad") {
		t.Fatalf("the action leaked: %s", b)
	}
	if e := wait("forge.push", "nothex"); e.Digest != "" || e.Protected != nil {
		t.Fatalf("a bad digest: %+v", e)
	}
	if e := wait("forge.pr", d); e.Digest != "" || e.Protected != nil {
		t.Fatalf("another class: %+v", e)
	}
}

// §4: every close is one event, once per approval, with its closed decision.
func TestApprovalClosed(t *testing.T) {
	for _, d := range Decisions() {
		var tr Tracker
		ev := envelope.Event{RoomID: "aaaaaaaa", Seq: 1, Type: envelope.ApprovalDecided,
			Payload: envelope.Must(envelope.ApprovalDecidedPayload{ApprovalID: "01M4A1B2C3D4E5F6G7H8J9K0MN", Decision: d})}
		got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", ev)
		b, _ := json.Marshal(got)
		want := `[{"type":"room.approval_closed","room":"aaaaaaaa","approvalId":"01M4A1B2C3D4E5F6G7H8J9K0MN","decision":"` + d + `"}]`
		if string(b) != want {
			t.Fatalf("%s, want %s", b, want)
		}
		if again := tr.Events("aaaaaaaa", "Smana/ai-native-ref", ev); len(again) != 0 {
			t.Fatalf("a replay emitted %v", again)
		}
	}
	// Each bad close is its own entry, read by its own tracker: one shared tracker at one seq
	// answers the second case as a replay, and the decision guard would go unexercised.
	for _, bad := range []envelope.ApprovalDecidedPayload{
		{ApprovalID: "ap1", Decision: "approved"},                     // not a ULID: dropped
		{ApprovalID: "01M4A1B2C3D4E5F6G7H8J9K0MN", Decision: "bogus"}, // a made-up decision: dropped
	} {
		var tr Tracker
		if got := tr.Events("aaaaaaaa", "r", envelope.Event{RoomID: "aaaaaaaa", Seq: 1,
			Type: envelope.ApprovalDecided, Payload: envelope.Must(bad)}); len(got) != 0 {
			t.Fatalf("%+v emitted %v", bad, got)
		}
	}
	// The decision is one of the four ways an approval closes and nothing else: the list is that
	// closed vocabulary, and the clip a subscriber shares keeps every word of it unchanged while
	// any other becomes "other" — never a made-up word on the wire or in a thread.
	if want := []string{"approved", "denied", "expired", "superseded"}; !slices.Equal(Decisions(), want) {
		t.Fatalf("Decisions() = %v, want %v", Decisions(), want)
	}
	for _, d := range Decisions() {
		if got := Clip("decision", d); got != d {
			t.Fatalf("Clip(decision, %s) = %s", d, got)
		}
	}
	if got := Clip("decision", "bogus"); got != "other" {
		t.Fatalf("Clip(decision, bogus) = %s", got)
	}
	if got := Clip("decision", ""); got != "" {
		t.Fatalf("Clip(decision, \"\") = %s", got)
	}
}

// R19: every way a task or a run ends has its event, from the log alone: a reverted merge, a
// rejected, failed, stopped or revoked end.
func TestEventsEndings(t *testing.T) {
	pr7 := &envelope.PRFact{Number: 7, URL: "https://github.com/Smana/ai-native-ref/pull/7"}
	for name, c := range map[string]struct {
		prior []envelope.Event
		ev    envelope.Event
		want  []string
	}{
		"reverted": {[]envelope.Event{fact(1, envelope.TaskFacts{Phase: "Merged", PR: pr7})}, fact(2, envelope.TaskFacts{Phase: "Reverted"}),
			[]string{`{"type":"room.reverted","room":"aaaaaaaa","pr":7}`, `{"type":"room.ended","room":"aaaaaaaa","state":"failed"}`}},
		"rejected":   {nil, fact(1, envelope.TaskFacts{Phase: "Rejected"}), []string{`{"type":"room.ended","room":"aaaaaaaa","state":"failed"}`}},
		"stopped":    {nil, fact(1, envelope.TaskFacts{Phase: "Stopped"}), []string{`{"type":"room.ended","room":"aaaaaaaa","state":"stopped"}`}},
		"run failed": {nil, runPhase(1, "cf4ato2x", "Failed", ""), []string{`{"type":"room.run_ended","room":"aaaaaaaa","run":"cf4ato2x"}`}},
		"run revoked": {nil, runPhase(1, "cf4ato2x", "Revoked", "budget-person"),
			[]string{`{"type":"room.run_ended","room":"aaaaaaaa","run":"cf4ato2x"}`, `{"type":"room.budget_reached","room":"aaaaaaaa","limit":"budget-person"}`}},
		"run revoked upkeep": {nil, runPhase(1, "cf4ato2x", "Revoked", "budget-upkeep"),
			[]string{`{"type":"room.run_ended","room":"aaaaaaaa","run":"cf4ato2x"}`, `{"type":"room.budget_reached","room":"aaaaaaaa","limit":"budget-upkeep"}`}},
		"run revoked by hand": {nil, runPhase(1, "cf4ato2x", "Revoked", "manual"), []string{`{"type":"room.run_ended","room":"aaaaaaaa","run":"cf4ato2x"}`}},
	} {
		t.Run(name, func(t *testing.T) {
			var tr Tracker
			for _, ev := range c.prior {
				tr.Events("aaaaaaaa", "Smana/ai-native-ref", ev)
			}
			var got []string
			for _, e := range tr.Events("aaaaaaaa", "Smana/ai-native-ref", c.ev) {
				b, _ := json.Marshal(e)
				got = append(got, string(b))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("%v, want %v", got, c.want)
			}
		})
	}
}

// RA10: once a room's facts name an origin, every event of the room carries it.
func TestEveryEventOfAnOriginRoomCarriesIt(t *testing.T) {
	var tr Tracker
	var got []Event
	for _, ev := range []envelope.Event{
		fact(1, envelope.TaskFacts{Phase: "Received", Origin: "abcdefgh"}),
		runPhase(2, "r1", "Running", ""),
		fact(3, envelope.TaskFacts{Phase: "Reviewing", Origin: "abcdefgh", PR: &envelope.PRFact{Number: 42}}),
		approval(4),
		verdictPosted(5),
		fact(6, envelope.TaskFacts{Phase: "Merged", Origin: "abcdefgh", PR: &envelope.PRFact{Number: 42}}),
		fact(7, envelope.TaskFacts{Phase: "Done", Origin: "abcdefgh", PR: &envelope.PRFact{Number: 42}}),
	} {
		got = append(got, tr.Events("room0001", "Smana/cloud-native-ref", ev)...)
	}
	if len(got) < 7 {
		t.Fatalf("%d events: %+v", len(got), got)
	}
	for _, e := range got {
		if e.Origin != "abcdefgh" {
			t.Fatalf("%s has origin %q", e.Type, e.Origin)
		}
	}
	var plain Tracker
	for _, e := range plain.Events("room0002", "Smana/cloud-native-ref", fact(1, envelope.TaskFacts{Phase: "Received"})) {
		if e.Origin != "" {
			t.Fatal("a room without an origin carries none")
		}
	}
}

// A human merge never enters Merged: Done to Done with reason merged still says room.merged, once.
func TestHumanMergeEmitsRoomMergedOnce(t *testing.T) {
	pr := &envelope.PRFact{Number: 9}
	var tr Tracker
	types := func(evs []Event) []string {
		var s []string
		for _, e := range evs {
			s = append(s, e.Type)
		}
		return s
	}
	if got := tr.Events("room0001", "r", fact(1, envelope.TaskFacts{Phase: "Done", Reason: "proposal_ready", Origin: "abcdefgh", PR: pr})); slices.Contains(types(got), "room.merged") {
		t.Fatalf("no merge yet: %+v", got)
	}
	got := tr.Events("room0001", "r", fact(2, envelope.TaskFacts{Phase: "Done", Reason: "merged", Origin: "abcdefgh", PR: pr}))
	if len(got) != 1 || got[0].Type != "room.merged" || got[0].PR != 9 || got[0].Origin != "abcdefgh" {
		t.Fatalf("want one room.merged pr 9 with origin: %+v", got)
	}
	if got := tr.Events("room0001", "r", fact(3, envelope.TaskFacts{Phase: "Done", Reason: "merged", Origin: "abcdefgh", PR: pr})); len(got) != 0 {
		t.Fatalf("a second merged fact emits nothing: %+v", got)
	}
	// the normal path, then a merged reason, is still one event
	var n Tracker
	var all []Event
	for _, ev := range []envelope.Event{
		fact(1, envelope.TaskFacts{Phase: "Merged", PR: pr}),
		fact(2, envelope.TaskFacts{Phase: "Done", Reason: "merged_verified", PR: pr}),
	} {
		all = append(all, n.Events("room0001", "r", ev)...)
	}
	if c := slices.Index(types(all), "room.merged"); c < 0 || slices.Index(types(all)[c+1:], "room.merged") >= 0 {
		t.Fatalf("Merged then merged_verified is one room.merged: %v", types(all))
	}
	var d Tracker
	if got := d.Events("room0001", "r", fact(1, envelope.TaskFacts{Phase: "Done", Reason: "closed", PR: pr})); slices.Contains(types(got), "room.merged") {
		t.Fatalf("a Done without a merged reason emits nothing: %+v", got)
	}
}

// D1: an auto-merge done unverified is merged all the same: it says room.merged.
func TestAnUnverifiedMergeEmitsRoomMerged(t *testing.T) {
	var tr Tracker
	got := tr.Events("room0001", "r", fact(1, envelope.TaskFacts{Phase: "Done", Reason: "merged_unverified", PR: &envelope.PRFact{Number: 9}}))
	if !slices.ContainsFunc(got, func(e Event) bool { return e.Type == "room.merged" && e.PR == 9 }) {
		t.Fatalf("want room.merged pr 9: %+v", got)
	}
}

func TestMonitorVerdictIsSentOncePerRoom(t *testing.T) {
	pr := &envelope.PRFact{Number: 42, URL: "https://github.com/Smana/cloud-native-ref/pull/42"}
	run := func(origin string, facts ...envelope.TaskFacts) (out []Event) {
		var tr Tracker
		for i, f := range facts {
			f.Origin, f.PR = origin, pr
			for _, e := range tr.Events("aaaaaaaa", "Smana/cloud-native-ref", fact(int64(i+1), f)) {
				if e.Type == "room.monitor_verdict" {
					out = append(out, e)
				}
			}
		}
		return out
	}
	done := envelope.TaskFacts{Phase: "Done", Reason: "merged"}
	reg, rewrite := done, done
	reg.Monitor, rewrite.Monitor, rewrite.Spend = "regression", "regression", &envelope.SpendFact{UsedMicroUSD: 1}
	if b, _ := json.Marshal(run("abcdefgh", done, reg, rewrite, reg)); string(b) !=
		`[{"type":"room.monitor_verdict","room":"aaaaaaaa","repo":"Smana/cloud-native-ref","pr":42,"origin":"abcdefgh","verdict":"regression"}]` {
		t.Fatalf("once, ids and a closed code, no text: %s", b)
	}
	if got := run("abcdefgh", done, envelope.TaskFacts{Phase: "Done", Monitor: "inconclusive"}); len(got) != 1 || got[0].Verdict != "inconclusive" {
		t.Fatalf("inconclusive is sent as such: %+v", got)
	}
	if got := run("", done, reg); len(got) != 0 || !slices.Contains(Types(), "room.monitor_verdict") || Clip("verdict", "fixed") != "other" {
		t.Fatalf("no origin, no event; subscribable; clipped: %+v", got)
	}
	if !slices.Contains(Limits(), "budget-upkeep") || !slices.Contains(Reasons(), "budget-upkeep") || Clip("limit", "budget-upkeep") != "budget-upkeep" {
		t.Fatalf("budget-upkeep missing from webhook Limits/Reasons: limits=%v reasons=%v", Limits(), Reasons())
	}
}

func TestSourceRoutineAndNoOpAndRoutinePaused(t *testing.T) {
	for _, src := range envelope.TaskSources() {
		if got := Clip("source", src); got != src {
			t.Fatalf("Clip(source, %q) = %q", src, got)
		}
	}
	if got := Clip("source", "untrusted-prose"); got != "other" {
		t.Fatalf("Clip(source, untrusted) = %q, want other", got)
	}
	if got := Clip("source", ""); got != "" {
		t.Fatalf("Clip(source, \"\") = %q, want empty", got)
	}
	for _, r := range []string{"no_op", "consecutive_closed", "low_merge_rate", "consecutive_failures"} {
		if !slices.Contains(Reasons(), r) || Clip("reason", r) != r {
			t.Fatalf("reason %q missing from Reasons()", r)
		}
	}
	if want := []string{"consecutive_closed", "low_merge_rate", "consecutive_failures"}; !slices.Equal(BreakerReasons(), want) {
		t.Fatalf("BreakerReasons() = %v, want %v", BreakerReasons(), want)
	}

	// Tracker stamps source and routine across room events and drops invalid routine names.
	var tr Tracker
	pr := &envelope.PRFact{Number: 12, URL: "https://github.com/Smana/ai-native-ref/pull/12"}
	var got []Event
	for _, ev := range []envelope.Event{
		fact(1, envelope.TaskFacts{Phase: "Received", Source: "routine", Routine: "dead-code"}),
		fact(2, envelope.TaskFacts{Phase: "AwaitingHuman", Reason: "needs_author", PR: pr}),
		fact(3, envelope.TaskFacts{Phase: "Merged", PR: pr}),
		fact(4, envelope.TaskFacts{Phase: "Done"}),
	} {
		got = append(got, tr.Events("room0001", "Smana/ai-native-ref", ev)...)
	}
	if len(got) < 5 {
		t.Fatalf("expected >=5 events, got %+v", got)
	}
	for _, e := range got {
		if e.Source != "routine" || e.Routine != "dead-code" {
			t.Fatalf("%s missing source/routine: %+v", e.Type, e)
		}
		if e.Repo != "Smana/ai-native-ref" {
			t.Fatalf("%s missing repo for routine event: %+v", e.Type, e)
		}
		if e.Type == "room.ended" && e.Reason != "" {
			t.Fatalf("Done room.ended must have empty reason, got %q", e.Reason)
		}
	}

	// Invalid routine name is dropped (never leaked).
	var badTr Tracker
	badEvs := badTr.Events("room0002", "Smana/ai-native-ref", fact(1, envelope.TaskFacts{Phase: "Received", Source: "routine", Routine: "Bad Prompt Injection!"}))
	if len(badEvs) != 1 || badEvs[0].Source != "routine" || badEvs[0].Routine != "" {
		t.Fatalf("invalid routine leaked: %+v", badEvs)
	}

	// NoOp phase emits room.ended with Reason: "no_op".
	var noopTr Tracker
	noopEvs := noopTr.Events("room0003", "Smana/ai-native-ref", fact(1, envelope.TaskFacts{Phase: "NoOp", Source: "routine", Routine: "dead-code"}))
	if len(noopEvs) != 1 || noopEvs[0].Type != "room.ended" || noopEvs[0].State != "done" || noopEvs[0].Reason != "no_op" || noopEvs[0].Source != "routine" || noopEvs[0].Routine != "dead-code" {
		t.Fatalf("NoOp events = %+v", noopEvs)
	}

	// routine.paused JSON omits room and carries only type, repo, routine, reason.
	b, err := json.Marshal(Event{Type: "routine.paused", Repo: "Smana/ai-native-ref", Routine: "dead-code", Reason: "consecutive_closed"})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"type":"routine.paused","repo":"Smana/ai-native-ref","routine":"dead-code","reason":"consecutive_closed"}` {
		t.Fatalf("routine.paused json = %s", b)
	}
}

// D9: human team_comment events (web, cli, and slack) emit an ID-only room.team_comment webhook
// carrying room, repo and seq (zero comment text, mentions or actor); origin-thread anti-loop
// suppression lives in maku-slack so Slack replies mentioning teammates or sent in DM threads can
// notify other Slack surfaces.
func TestTeamCommentEvent(t *testing.T) {
	if !slices.Contains(Types(), "room.team_comment") {
		t.Fatalf("Types() missing room.team_comment: %v", Types())
	}
	if !Meaningful("room.team_comment") || !slices.Contains(Notify(), "room.team_comment") {
		t.Fatalf("room.team_comment must be meaningful and in Notify(): %v", Notify())
	}

	const secret = "PRIVATE_COMMENT_BODY_NEVER_ON_WEBHOOK"
	commentEv := func(seq int64, via string) envelope.Event {
		return envelope.Event{
			RoomID: "aaaaaaaa",
			Seq:    seq,
			Type:   envelope.Message,
			Actor:  envelope.Actor{Kind: envelope.ActorHuman, ID: "human:alice"},
			Payload: envelope.Must(envelope.MessagePayload{
				Kind:       envelope.KindTeamComment,
				Text:       secret,
				Delivery:   envelope.DeliveryNone,
				Via:        via,
				Mentions:   []string{"bob"},
				ExternalID: "slack:C0123:173456.000100",
			}),
		}
	}

	for _, tc := range []struct {
		name string
		ev   envelope.Event
		want string // "" means no event
	}{
		{"via empty emits", commentEv(5, ""), `{"type":"room.team_comment","room":"aaaaaaaa","repo":"Smana/ai-native-ref","seq":5}`},
		{"via web emits", commentEv(6, "web"), `{"type":"room.team_comment","room":"aaaaaaaa","repo":"Smana/ai-native-ref","seq":6}`},
		{"via cli emits", commentEv(7, "cli"), `{"type":"room.team_comment","room":"aaaaaaaa","repo":"Smana/ai-native-ref","seq":7}`},
		{"via slack emits", commentEv(8, "slack"), `{"type":"room.team_comment","room":"aaaaaaaa","repo":"Smana/ai-native-ref","seq":8}`},
		{"agent actor team_comment ignored", func() envelope.Event {
			ev := commentEv(12, "web")
			ev.Actor = envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:7f3cq2xz"}
			return ev
		}(), ""},
		{"system actor team_comment ignored", func() envelope.Event {
			ev := commentEv(13, "web")
			ev.Actor = envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"}
			return ev
		}(), ""},
		{"empty actor team_comment ignored", func() envelope.Event {
			ev := commentEv(14, "web")
			ev.Actor = envelope.Actor{}
			return ev
		}(), ""},
		{"chat message ignored", envelope.Event{RoomID: "aaaaaaaa", Seq: 9, Type: envelope.Message,
			Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindChat, Text: secret, Delivery: envelope.DeliveryNone})}, ""},
		{"task_amended ignored", envelope.Event{RoomID: "aaaaaaaa", Seq: 10, Type: envelope.Message,
			Payload: envelope.Must(envelope.MessagePayload{Kind: envelope.KindTaskAmended, Text: secret, Delivery: envelope.DeliveryNone})}, ""},
		{"malformed payload ignored", envelope.Event{RoomID: "aaaaaaaa", Seq: 11, Type: envelope.Message,
			Payload: json.RawMessage(`{bad`)}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tr Tracker
			got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", tc.ev)
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("got %+v, want none", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("got %d events (%+v), want 1", len(got), got)
			}
			b, err := json.Marshal(got[0])
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tc.want {
				t.Fatalf("json = %s, want %s", b, tc.want)
			}
			if strings.Contains(string(b), secret) || strings.Contains(string(b), "bob") || strings.Contains(string(b), "alice") {
				t.Fatalf("team_comment payload leaked into webhook: %s", b)
			}
			// Replaying the same seq emits nothing.
			if again := tr.Events("aaaaaaaa", "Smana/ai-native-ref", tc.ev); len(again) != 0 {
				t.Fatalf("replay emitted %+v", again)
			}
		})
	}

	// Origin is repeated on room.team_comment just like every other event of an origin room (RA10),
	// and non-team_comment events still omit seq.
	var tr Tracker
	first := tr.Events("aaaaaaaa", "Smana/ai-native-ref", fact(1, envelope.TaskFacts{Phase: "Received", Origin: "abcdefgh"}))
	if b, _ := json.Marshal(first[0]); strings.Contains(string(b), `"seq"`) {
		t.Fatalf("non-team_comment event carried seq: %s", b)
	}
	got := tr.Events("aaaaaaaa", "Smana/ai-native-ref", commentEv(2, "web"))
	if len(got) != 1 || got[0].Type != "room.team_comment" || got[0].Seq != 2 || got[0].Origin != "abcdefgh" {
		t.Fatalf("got %+v, want room.team_comment seq=2 origin=abcdefgh", got)
	}
}

// D11: project.updated is an ID-only webhook carrying type, project, repo and state (open|closed)
// with zero titles or prose (R19).
func TestProjectUpdatedEvent(t *testing.T) {
	if !slices.Contains(Types(), "project.updated") {
		t.Fatalf("Types() missing project.updated: %v", Types())
	}
	if !Meaningful("project.updated") || !slices.Contains(Notify(), "project.updated") {
		t.Fatalf("project.updated must be meaningful and in Notify(): %v", Notify())
	}
	if want := []string{"open", "closed"}; !slices.Equal(ProjectStates(), want) {
		t.Fatalf("ProjectStates() = %v, want %v", ProjectStates(), want)
	}
	b, err := json.Marshal(Event{Type: "project.updated", Project: "k3f7a2qz", Repo: "Smana/maku", State: "open"})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"type":"project.updated","repo":"Smana/maku","state":"open","project":"k3f7a2qz"}` {
		t.Fatalf("project.updated json = %s", b)
	}
}
