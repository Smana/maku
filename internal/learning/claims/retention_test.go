// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

func TestTwoHalfRetentionForgetAndValidityEpochs(t *testing.T) {
	baseTime := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	now := baseTime
	clock := func() time.Time { return now }

	fs := learningtest.NewFakeStore(store.RoleLearningReflect)
	fs.SetClock(clock)
	repo := learningtest.FixtureRepo
	reflectView := fs.As(store.RoleLearningReflect)
	promoteView := fs.As(store.RoleLearningPromote)
	retView := fs.As(store.RoleLearningRetention)

	// Seed: 1 quarantined claim, 1 rejected claim, 2 active claims (different kinds/epochs), 1 dependent claim.
	seed := func(id, kind, epoch string) store.LearningClaim {
		c := store.LearningClaim{
			ID: id, Repository: repo, ScopeType: ScopeRepository, DataClass: "public",
			Stage: "verify", Role: "implementer", Kind: kind,
			Friction: "f", Lesson: "lesson " + id, ContentSHA: "sha256:" + id,
			Status: StatusQuarantined, ValidityEpoch: epoch,
		}
		out, err := reflectView.CreateClaim(t.Context(), repo, c, "seed")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	qOld := seed("les_q_old", KindImplementerPrevention, "ep_1")
	rejOld := seed("les_rej_old", KindImplementerPrevention, "ep_1")
	_, _ = reflectView.TransitionClaimStatus(t.Context(), repo, rejOld.ID, 1, StatusRejected, "", "eval_failed")

	actIdle := seed("les_act_idle", KindImplementerPrevention, "ep_1")
	_, _ = reflectView.TransitionClaimStatus(t.Context(), repo, actIdle.ID, 1, StatusEvaluating, "", "ev")
	_, _ = promoteView.TransitionClaimStatus(t.Context(), repo, actIdle.ID, 2, StatusActive, "eval_1", "ok")

	actDrift := seed("les_act_drift", KindHarnessDefect, "ep_1")
	_, _ = reflectView.TransitionClaimStatus(t.Context(), repo, actDrift.ID, 1, StatusEvaluating, "", "ev")
	_, _ = promoteView.TransitionClaimStatus(t.Context(), repo, actDrift.ID, 2, StatusActive, "eval_2", "ok")

	actUnrelated := seed("les_act_keep", KindVerificationGap, "ep_1")
	_, _ = reflectView.TransitionClaimStatus(t.Context(), repo, actUnrelated.ID, 1, StatusEvaluating, "", "ev")
	_, _ = promoteView.TransitionClaimStatus(t.Context(), repo, actUnrelated.ID, 2, StatusActive, "eval_3", "ok")

	// Link actUnrelated as dependent of actDrift to verify Forget suspends dependents.
	_ = reflectView.AddEdge(t.Context(), repo, store.LearningEdge{
		ID: "edg_dep", Repository: repo, FromType: "claim", FromID: actUnrelated.ID,
		ToType: "claim", ToID: actDrift.ID, Relation: EdgeDerivedFrom,
	})

	marker := &RetentionMarker{Store: reflectView, Now: clock}

	// 1. Validity epoch drift suspends ONLY affected kind (harness_defect), leaving verification_gap active.
	suspended, err := marker.ApplyValidityEpochDrift(t.Context(), repo, config.ValidityTriggerHarnessRelease, "ep_2", []string{KindHarnessDefect})
	if err != nil {
		t.Fatalf("ApplyValidityEpochDrift: %v", err)
	}
	if len(suspended) != 1 || suspended[0] != actDrift.ID {
		t.Fatalf("suspended = %v, want [%s]", suspended, actDrift.ID)
	}
	keepCheck, _ := reflectView.GetClaim(t.Context(), repo, actUnrelated.ID)
	if keepCheck.Status != StatusActive {
		t.Fatalf("unrelated active claim should stay active, got %q", keepCheck.Status)
	}

	// 2. Advance clock 95 days: Half 1 marks quarantined (30d), rejected (90d), and idle active (90d) WITHOUT deleting.
	now = baseTime.Add(95 * 24 * time.Hour)
	sweepRes, err := marker.Sweep(t.Context(), repo)
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if sweepRes.QuarantinedExpired != 1 || sweepRes.RejectedExpired != 1 || sweepRes.ActiveMarkedDormant != 2 {
		t.Fatalf("sweepRes = %+v (want Q=1, R=1, Dormant=2)", sweepRes)
	}
	// Rows still exist until Half 2 (learning_retention) runs.
	if _, err := reflectView.GetClaim(t.Context(), repo, qOld.ID); err != nil {
		t.Fatalf("Half 1 must not delete expired claim: %v", err)
	}

	// Re-activate actUnrelated briefly to test Forget dependent suspension.
	curU, _ := reflectView.GetClaim(t.Context(), repo, actUnrelated.ID)
	_, _ = reflectView.TransitionClaimStatus(t.Context(), repo, actUnrelated.ID, curU.Version, StatusEvaluating, "", "reval")
	_, _ = promoteView.TransitionClaimStatus(t.Context(), repo, actUnrelated.ID, curU.Version+1, StatusActive, "eval_4", "reval_ok")

	forgetRes, err := marker.Forget(t.Context(), repo, actDrift.ID)
	if err != nil {
		t.Fatalf("Forget: %v", err)
	}
	if forgetRes.Claim.TombstonedAt == nil || len(forgetRes.SuspendedDependent) != 1 || forgetRes.SuspendedDependent[0] != actUnrelated.ID {
		t.Fatalf("forgetRes = %+v", forgetRes)
	}

	// 3. Half 2: learning_retention prunes expired/tombstoned rows (qOld, rejOld, actDrift).
	pruned, err := retView.PruneExpiredLearning(t.Context())
	if err != nil {
		t.Fatalf("PruneExpiredLearning: %v", err)
	}
	if pruned.ClaimsDeleted != 3 {
		t.Fatalf("ClaimsDeleted = %d, want 3", pruned.ClaimsDeleted)
	}
}
