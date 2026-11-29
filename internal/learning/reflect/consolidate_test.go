// SPDX-License-Identifier: Apache-2.0

package reflect

import (
	"testing"
	"time"

	"github.com/Smana/maku/internal/learning/claims"
	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

func TestConsolidatorEventDrivenMergeContradictionAndNoActivation(t *testing.T) {
	fs := learningtest.NewFakeStore(store.RoleLearningReflect)
	clock := func() time.Time { return time.Date(2026, 11, 29, 15, 0, 0, 0, time.UTC) }
	reflectView := fs.As(store.RoleLearningReflect)

	// Reject unknown / nightly-everything trigger.
	cons := &Consolidator{Store: reflectView, Now: clock}
	if _, err := cons.Run(t.Context(), ConsolidationRequest{Repository: "Smana/maku", Trigger: "nightly_everything"}); err == nil {
		t.Fatal("unknown nightly trigger must be refused")
	}

	// Seed two duplicate quarantined claims.
	c1 := store.LearningClaim{
		ID: "les_dup_a", Repository: "Smana/maku", ScopeType: "repository", DataClass: "public",
		Stage: "verify", Role: "implementer", Kind: claims.KindImplementerPrevention,
		Paths:    []string{"charts/maku/values.yaml", "charts/maku/README.md"},
		Friction: "missing check", Lesson: "Run task chart:check before commit.", ContentSHA: "sha256:a", Status: claims.StatusQuarantined,
	}
	c2 := c1
	c2.ID = "les_dup_b"
	c2.Lesson = "  run   task chart:check   before commit. "
	if _, err := reflectView.CreateClaim(t.Context(), "Smana/maku", c1, "seed"); err != nil {
		t.Fatal(err)
	}
	if _, err := reflectView.CreateClaim(t.Context(), "Smana/maku", c2, "seed"); err != nil {
		t.Fatal(err)
	}

	// Event-driven duplicate merge retires duplicate and links supersedes; NEVER activates.
	res, err := cons.Run(t.Context(), ConsolidationRequest{
		Repository: "Smana/maku",
		Trigger:    TriggerRelatedCorrection,
	})
	if err != nil {
		t.Fatalf("Run related_correction: %v", err)
	}
	if res.MergedDuplicates != 1 {
		t.Fatalf("MergedDuplicates = %d, want 1", res.MergedDuplicates)
	}
	active, _ := reflectView.ListClaims(t.Context(), "Smana/maku", claims.StatusActive, 10)
	if len(active) != 0 {
		t.Fatalf("consolidation must never activate claims, got %d active", len(active))
	}

	// Contradiction links counterevidence and narrows scope.
	resCon, err := cons.Run(t.Context(), ConsolidationRequest{
		Repository:     "Smana/maku",
		Trigger:        TriggerContradiction,
		TargetClaimID:  "les_dup_a",
		ContradictEpID: "ep_counter_1",
		NarrowingPaths: []string{"charts/maku/README.md"},
	})
	if err != nil {
		t.Fatalf("Run contradiction: %v", err)
	}
	if resCon.Contradicted != 1 {
		t.Fatalf("Contradicted = %d, want 1", resCon.Contradicted)
	}
	narrowed := resCon.NarrowedScopes["les_dup_a"]
	if len(narrowed) != 1 || narrowed[0] != "charts/maku/values.yaml" {
		t.Fatalf("NarrowedScopes = %v", narrowed)
	}

	// Threshold trigger moves quarantined to evaluating (never active).
	resEval, err := cons.Run(t.Context(), ConsolidationRequest{
		Repository:    "Smana/maku",
		Trigger:       TriggerThresholdApproaching,
		TargetClaimID: "les_dup_a",
	})
	if err != nil {
		t.Fatalf("Run threshold_approaching: %v", err)
	}
	if resEval.MarkedForEval != 1 {
		t.Fatalf("MarkedForEval = %d, want 1", resEval.MarkedForEval)
	}
	got, _ := reflectView.GetClaim(t.Context(), "Smana/maku", "les_dup_a")
	if got.Status != claims.StatusEvaluating {
		t.Fatalf("status = %q, want evaluating", got.Status)
	}
}
