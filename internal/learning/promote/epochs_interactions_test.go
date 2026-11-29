// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"errors"
	"slices"
	"testing"
)

func TestScopedDriftAndInteractionBundles(t *testing.T) {
	oldFP := EpochFingerprint{
		ModelFamily: "gemini-2.5", HarnessRelease: "v1.4.0", ToolchainSHA: "go1.27", SteeringSHA: "st1",
	}
	newFP := oldFP
	newFP.ModelFamily = "gemini-3.0" // model family drifted; toolchain and steering unchanged!

	plan := PlanScopedDrift(oldFP, newFP, "sha_current_stable", []ScopedArtifact{
		{ID: "prompt_wording_1", ScopeKey: "Smana/maku|charts|implementer", DependsOnAxes: []string{AxisModelFamily}},
		{ID: "chart_schema_invariant", ScopeKey: "Smana/maku|charts|implementer", DependsOnAxes: []string{AxisToolchain}, Invariant: true},
		{ID: "go_check_1", ScopeKey: "Smana/maku|go|implementer", DependsOnAxes: []string{AxisToolchain}},
	})

	if !slices.Equal(plan.DriftedAxes, []string{AxisModelFamily}) {
		t.Fatalf("DriftedAxes = %v, want [model_family]", plan.DriftedAxes)
	}
	if !slices.Equal(plan.SuspendForShadowIDs, []string{"prompt_wording_1"}) {
		t.Fatalf("SuspendForShadowIDs = %v, want only prompt_wording_1", plan.SuspendForShadowIDs)
	}
	if len(plan.KeepActiveIDs) != 2 || !slices.Contains(plan.KeepActiveIDs, "chart_schema_invariant") || !slices.Contains(plan.KeepActiveIDs, "go_check_1") {
		t.Fatalf("KeepActiveIDs = %v, want unrelated invariant and toolchain check active", plan.KeepActiveIDs)
	}
	if plan.BaselineForReproof != "sha_current_stable" {
		t.Fatalf("post-drift comparison must use current stable, got %q", plan.BaselineForReproof)
	}

	// Independently successful interacting candidates cannot be promoted separately.
	liveA := OfflineCandidate{
		ID: "cand-prompt", ScopeKey: "Smana/maku|charts|implementer",
		Role: "implementer", Stage: "verify", TouchedPaths: []string{".maku/learning/prompts/charts.md"},
		EvaluationID: "eval-a", PassedAlone: true,
	}
	candB := OfflineCandidate{
		ID: "cand-check", ScopeKey: "Smana/maku|charts|implementer",
		Role: "implementer", Stage: "verify", TouchedPaths: []string{".maku/learning/checks/charts.json"},
		EvaluationID: "eval-b", PassedAlone: true,
	}
	if err := AdmitLivePromotion(candB, []OfflineCandidate{liveA}); !errors.Is(err, ErrInteractingSeparatePromotion) {
		t.Fatalf("separate promotion of interacting variants: got %v, want ErrInteractingSeparatePromotion", err)
	}

	// Bundled together under one BundleID and EvaluationID succeeds.
	liveA.BundleID, liveA.EvaluationID = "bnd-1", "eval-bundle-1"
	candB.BundleID, candB.EvaluationID = "bnd-1", "eval-bundle-1"
	if err := AdmitLivePromotion(candB, []OfflineCandidate{liveA}); err != nil {
		t.Fatalf("bundled promotion should succeed: %v", err)
	}
	bnd, err := GroupInteractionBundle("bnd-1", "Smana/maku|charts|implementer", "eval-bundle-1", []OfflineCandidate{liveA, candB})
	if err != nil || len(bnd.MemberIDs) != 2 {
		t.Fatalf("GroupInteractionBundle: (%+v, %v)", bnd, err)
	}

	// Unrelated candidate in same scope still blocked by one-variable-per-scope rule.
	unrelated := OfflineCandidate{
		ID: "cand-other", ScopeKey: "Smana/maku|charts|implementer",
		Role: "reviewer", Stage: "review", EvaluationID: "eval-other",
	}
	if err := AdmitLivePromotion(unrelated, []OfflineCandidate{liveA}); !errors.Is(err, ErrLiveScopeVariableConflict) {
		t.Fatalf("two independent live variables in same scope: got %v, want ErrLiveScopeVariableConflict", err)
	}
}
