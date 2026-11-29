// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"testing"
	"time"

	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

func TestDisputeServiceSeveritiesNarrowScopeAndUndo(t *testing.T) {
	fs := learningtest.NewFakeStore(store.RoleLearningReflect)
	clock := func() time.Time { return time.Date(2026, 11, 29, 16, 0, 0, 0, time.UTC) }

	// Seed an active claim via reflect -> evaluating -> promote active.
	c := learningtest.ActiveLesson()
	c.Status = StatusQuarantined
	c.Version = 1
	if _, err := fs.As(store.RoleLearningReflect).CreateClaim(t.Context(), c.Repository, c, "seed"); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.As(store.RoleLearningReflect).TransitionClaimStatus(t.Context(), c.Repository, c.ID, 1, StatusEvaluating, "", "eval"); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.As(store.RoleLearningPromote).TransitionClaimStatus(t.Context(), c.Repository, c.ID, 2, StatusActive, "eval_1", "promote"); err != nil {
		t.Fatal(err)
	}

	svc := NewDisputeService(fs.As(store.RoleLearningAPI), clock)

	// 1. not_relevant_here records narrow scope without disabling the active lesson globally.
	nr, err := svc.File(t.Context(), DisputeInput{
		DisputeID: "disp_1", Repository: c.Repository, ClaimID: c.ID,
		Action: ActionNotRelevantHere, Scope: "path", ActorSubject: "oidc:alice",
	})
	if err != nil {
		t.Fatalf("not_relevant_here: %v", err)
	}
	if nr.Claim.Status != StatusActive || nr.ContainmentApplied != "excluded_narrow_scope:path" {
		t.Fatalf("nr = %+v", nr)
	}

	// 2. Ambiguous stop_lesson disputes and schedules re-evaluation.
	amb, err := svc.File(t.Context(), DisputeInput{
		DisputeID: "disp_2", Repository: c.Repository, ClaimID: c.ID,
		Action: ActionStopLesson, Severity: SeverityAmbiguous, ActorSubject: "oidc:alice",
	})
	if err != nil {
		t.Fatalf("ambiguous stop_lesson: %v", err)
	}
	if amb.Claim.Status != StatusDisputed || !amb.ScheduleReeval {
		t.Fatalf("amb = %+v", amb)
	}

	// 3. Undo restores active WITHOUT deleting history.
	restored, err := svc.Undo(t.Context(), c.Repository, c.ID, "disp_3", "disp_2", "oidc:alice")
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if restored.Status != StatusActive {
		t.Fatalf("restored status = %q, want active", restored.Status)
	}

	// 4. Deterministic/security counterexample suspends immediately and links contradicts edge.
	sec, err := svc.File(t.Context(), DisputeInput{
		DisputeID: "disp_4", Repository: c.Repository, ClaimID: c.ID,
		Action: ActionStopLesson, Severity: SeveritySecurity, ActorSubject: "oidc:bob",
		CounterEpID: "ep_sec_counter",
	})
	if err != nil {
		t.Fatalf("security stop_lesson: %v", err)
	}
	if sec.Claim.Status != StatusSuspended || sec.ScheduleReeval {
		t.Fatalf("sec = %+v", sec)
	}

	hist, _ := fs.As(store.RoleLearningAPI).ListClaimHistory(t.Context(), c.Repository, c.ID)
	if len(hist) < 6 {
		t.Fatalf("expected append-only history preserved across dispute/undo/suspend, got %d rows", len(hist))
	}
}
