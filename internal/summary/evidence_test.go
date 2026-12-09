// SPDX-License-Identifier: Apache-2.0

package summary_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/summary"
)

func checksEv(seq int64, run string, origin envelope.Origin, actor envelope.Actor, res envelope.ChecksResult) envelope.Event {
	b, err := json.Marshal(envelope.MessagePayload{
		Kind:         envelope.KindChecksResult,
		Text:         "sandbox checks finished",
		Delivery:     envelope.DeliveryNone,
		ChecksResult: &res,
	})
	if err != nil {
		panic(err)
	}
	return envelope.Event{
		Seq:     seq,
		TS:      time.Date(2026, 12, 9, 10, int(seq), 0, 0, time.UTC),
		RunID:   run,
		Origin:  origin,
		Actor:   actor,
		Type:    envelope.Message,
		Payload: b,
	}
}

func shotEv(seq int64, run string, n int) envelope.Event {
	b, err := json.Marshal(envelope.ScreenshotPayload{
		Run:    run,
		N:      n,
		Digest: fmt.Sprintf("%064d", seq),
		Mime:   "image/png",
		Width:  1280,
		Height: 800,
		Bytes:  1024,
		Source: "browser",
	})
	if err != nil {
		panic(err)
	}
	return envelope.Event{
		Seq:     seq,
		TS:      time.Date(2026, 12, 9, 10, int(seq), 0, 0, time.UTC),
		RunID:   run,
		Origin:  envelope.OriginHarness,
		Actor:   envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:" + run, Role: "implementer"},
		Type:    envelope.Screenshot,
		Payload: b,
	}
}

func sampleChecks(head string, round int) envelope.ChecksResult {
	return envelope.ChecksResult{
		Head:        head,
		Tree:        strings.Repeat("b", 40),
		Declaration: strings.Repeat("c", 40),
		Round:       round,
		Seconds:     41.2,
		Steps: []envelope.ChecksStep{
			{Name: "kustomize-build", CI: "validate / kustomize", Result: "pass", Seconds: 41},
			{Name: "docs-links", CI: "validate / docs", Result: "skip", Reason: "not selected"},
			{Name: "unit-tests", CI: "test / unit", Result: "fail", Seconds: 0.2, Tail: []string{"FAIL: secret-tail"}},
		},
	}
}

func TestFoldEvidenceMatchesChainAndHead(t *testing.T) {
	headA := "a1b2c3d4" + strings.Repeat("0", 32)
	headB := "b2c3d4e5" + strings.Repeat("0", 32)
	agent := func(run string) envelope.Actor {
		return envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:" + run, Role: "implementer"}
	}
	commentURL := "https://github.com/acme/api/pull/42#issuecomment-999"

	factoryActor := envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"}
	evs := []envelope.Event{
		// Older implementer chain run: must be ignored once a newer chain exists.
		checksEv(1, "oldrun1", envelope.OriginClient, agent("oldrun1"), sampleChecks(headB, 1)),
		shotEv(2, "oldrun1", 1),
		// Current implementer chain: impl1 + resumed impl2.
		checksEv(3, "impl1", envelope.OriginClient, agent("impl1"), sampleChecks(headA, 1)),
		shotEv(4, "impl1", 1),
		shotEv(5, "impl1", 2),
		// Forged checks_result by a human actor: must be ignored.
		checksEv(6, "impl2", envelope.OriginClient, envelope.Actor{Kind: envelope.ActorHuman, ID: "human:alice"}, sampleChecks(headB, 2)),
		// Forged checks_result with mismatched Actor.ID: must be ignored.
		checksEv(7, "impl2", envelope.OriginClient, agent("other"), sampleChecks(headB, 2)),
		// Valid checks_result from resumed impl2 on headB.
		checksEv(8, "impl2", envelope.OriginClient, agent("impl2"), sampleChecks(headB, 2)),
		shotEv(9, "impl2", 1),
		// Reviewer run after implementer: chain stays impl1..impl2.
		ev(10, envelope.StateChanged, factoryActor, envelope.TaskStatePayload(envelope.TaskFacts{
			Phase: "AwaitingHuman",
			PR: &envelope.PRFact{
				Number:          42,
				URL:             "https://github.com/acme/api/pull/42",
				Head:            headB,
				EvidenceComment: commentURL,
			},
			Runs: []envelope.RunFact{
				{ID: "oldrun1", Role: "implementer"},
				{ID: "impl1", Role: "implementer"},
				{ID: "impl2", Role: "implementer", Trigger: "resume"},
				{ID: "rev1", Role: "reviewer"},
			},
		})),
	}

	s := view(summary.Fold(evs), "26zfnuxm", "https://rooms.example/r/26zfnuxm", watcher(), 0, time.Now())
	got := s.Status.Evidence
	if got == nil {
		t.Fatal("status.evidence = nil, want populated")
	}
	if got.Head != headB {
		t.Fatalf("head = %q, want %q", got.Head, headB)
	}
	if got.Stale != "" {
		t.Fatalf("stale = %q, want empty", got.Stale)
	}
	if got.Comment != commentURL {
		t.Fatalf("comment = %q, want %q", got.Comment, commentURL)
	}
	if got.Checks == nil || got.Checks.Round != 2 || len(got.Checks.Steps) != 3 {
		t.Fatalf("checks = %+v, want round 2 with 3 steps", got.Checks)
	}
	// Tails must never leak into summary/v1 JSON.
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal evidence: %v", err)
	}
	if strings.Contains(string(raw), "secret-tail") {
		t.Fatalf("tail leaked into summary/v1: %s", raw)
	}
	if len(got.Shots) != 2 || got.Shots[0] != (summary.EvidenceShot{Run: "impl1", Count: 2}) || got.Shots[1] != (summary.EvidenceShot{Run: "impl2", Count: 1}) {
		t.Fatalf("shots = %+v, want [{impl1 2} {impl2 1}]", got.Shots)
	}
}

func TestFoldEvidenceStaleWhenHeadMoved(t *testing.T) {
	headOld := "a1b2c3d4" + strings.Repeat("0", 32)
	headNew := "f9e8d7c6" + strings.Repeat("0", 32)
	agent := envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:impl1", Role: "implementer"}

	factoryActor := envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"}
	evs := []envelope.Event{
		checksEv(1, "impl1", envelope.OriginClient, agent, sampleChecks(headOld, 1)),
		ev(2, envelope.StateChanged, factoryActor, envelope.TaskStatePayload(envelope.TaskFacts{
			Phase: "AwaitingHuman",
			PR: &envelope.PRFact{
				Number: 42,
				URL:    "https://github.com/acme/api/pull/42",
				Head:   headNew,
			},
			Runs: []envelope.RunFact{{ID: "impl1", Role: "implementer"}},
		})),
	}

	s := view(summary.Fold(evs), "26zfnuxm", "https://rooms.example/r/26zfnuxm", watcher(), 0, time.Now())
	got := s.Status.Evidence
	if got == nil {
		t.Fatal("status.evidence = nil, want stale evidence")
	}
	if got.Head != headNew {
		t.Fatalf("head = %q, want %q", got.Head, headNew)
	}
	if got.Checks != nil {
		t.Fatalf("checks = %+v, want nil when head moved", got.Checks)
	}
	if got.Stale != summary.StaleHeadMoved {
		t.Fatalf("stale = %q, want %q", got.Stale, summary.StaleHeadMoved)
	}
}

func TestFoldEvidenceAbsentWhenNothingRecorded(t *testing.T) {
	factoryActor := envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"}
	evs := []envelope.Event{
		ev(1, envelope.StateChanged, factoryActor, envelope.TaskStatePayload(envelope.TaskFacts{
			Phase: "AwaitingHuman",
			PR: &envelope.PRFact{
				Number: 42,
				URL:    "https://github.com/acme/api/pull/42",
				Head:   "a1b2c3d4" + strings.Repeat("0", 32),
			},
			Runs: []envelope.RunFact{{ID: "impl1", Role: "implementer"}},
		})),
	}
	s := view(summary.Fold(evs), "26zfnuxm", "https://rooms.example/r/26zfnuxm", watcher(), 0, time.Now())
	if s.Status.Evidence != nil {
		t.Fatalf("status.evidence = %+v, want nil when no checks/shots/comment recorded", s.Status.Evidence)
	}
}

func TestFoldEvidenceResetOnForkAndCloneIndependent(t *testing.T) {
	head := "a1b2c3d4" + strings.Repeat("0", 32)
	agent := envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:impl1", Role: "implementer"}

	st := summary.Fold([]envelope.Event{
		checksEv(1, "impl1", envelope.OriginClient, agent, sampleChecks(head, 1)),
		shotEv(2, "impl1", 1),
	})
	cloned := st.Clone()
	cloned.Add([]envelope.Event{shotEv(3, "impl1", 2)})

	sOrig := view(st, "r", "u", watcher(), 0, time.Now())
	sClone := view(cloned, "r", "u", watcher(), 0, time.Now())
	if len(sOrig.Status.Evidence.Shots) != 1 || sOrig.Status.Evidence.Shots[0].Count != 1 {
		t.Fatalf("orig shots mutated by clone: %+v", sOrig.Status.Evidence.Shots)
	}
	if len(sClone.Status.Evidence.Shots) != 1 || sClone.Status.Evidence.Shots[0].Count != 2 {
		t.Fatalf("clone shots = %+v, want count 2", sClone.Status.Evidence.Shots)
	}

	forked := ev(4, envelope.StateChanged, envelope.Actor{Kind: envelope.ActorSystem, ID: "system:room-broker"},
		envelope.StatePayload("forked_from", map[string]any{"room": "src", "seq": 3}))
	cloned.Add([]envelope.Event{forked})
	if sFork := view(cloned, "r", "u", watcher(), 0, time.Now()); sFork.Status.Evidence != nil {
		t.Fatalf("evidence survived forked_from: %+v", sFork.Status.Evidence)
	}
}

func TestEvidenceChecksLine(t *testing.T) {
	head := "a1b2c3d4" + strings.Repeat("0", 32)
	cases := []struct {
		name string
		ev   *summary.Evidence
		want string
	}{
		{"nil", nil, ""},
		{"shots only", &summary.Evidence{Shots: []summary.EvidenceShot{{Run: "r1", Count: 2}}}, ""},
		{"pass and skip", &summary.Evidence{
			Head: head,
			Checks: &summary.EvidenceChecks{
				Round: 1,
				Steps: []summary.EvidenceCheckStep{
					{Name: "a", Result: "pass", CI: "ci/a"},
					{Name: "b", Result: "pass", CI: "ci/b"},
					{Name: "c", Result: "skip", CI: "ci/c"},
				},
			},
		}, "checks 2 pass, 1 skip on a1b2c3d"},
		{"fail and timeout", &summary.Evidence{
			Head: head,
			Checks: &summary.EvidenceChecks{
				Round: 1,
				Steps: []summary.EvidenceCheckStep{
					{Name: "a", Result: "fail", CI: "ci/a"},
					{Name: "b", Result: "timeout", CI: "ci/b"},
				},
			},
		}, "checks 1 fail, 1 timeout on a1b2c3d"},
		{"skipped run", &summary.Evidence{
			Head:   head,
			Checks: &summary.EvidenceChecks{Round: 1, Skipped: "deadline"},
		}, "checks skipped (deadline) on a1b2c3d"},
		{"stale", &summary.Evidence{
			Head:  head,
			Stale: summary.StaleHeadMoved,
		}, "checks stale on a1b2c3d"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.ev.ChecksLine(); got != tc.want {
				t.Fatalf("ChecksLine() = %q, want %q", got, tc.want)
			}
		})
	}
}
