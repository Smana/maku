// SPDX-License-Identifier: Apache-2.0

package journey

import "testing"

func TestEvidenceViewPolicyAndDataClassTightening(t *testing.T) {
	t.Run("data class only tightens", func(t *testing.T) {
		if got := TightenDataClass(DataClassPublic, DataClassInternal, DataClassPublic); got != DataClassInternal {
			t.Fatalf("TightenDataClass = %q, want internal", got)
		}
		if got := TightenDataClass(DataClassPublic, DataClassPublic); got != DataClassPublic {
			t.Fatalf("TightenDataClass = %q, want public", got)
		}
		if RoutePermitsEvidence(DataClassPublic, DataClassInternal) {
			t.Fatal("public route must never read internal evidence (A4)")
		}
		if !RoutePermitsEvidence(DataClassInternal, DataClassPublic) {
			t.Fatal("internal route may read public evidence")
		}
	})

	t.Run("reflect cannot request holdout_evaluation", func(t *testing.T) {
		req := EvidenceViewRequest{
			Repository: "acme/app", EpisodeIDs: []string{"ep1"},
			Purpose: PurposeHoldoutEvaluation, ModelRouteClass: DataClassPublic,
		}
		if err := req.Validate("reflect"); err == nil {
			t.Fatal("reflect must be denied holdout_evaluation")
		}
		if err := req.Validate("evaluate"); err != nil {
			t.Fatalf("evaluate holdout_evaluation unexpected error: %v", err)
		}
	})

	t.Run("unresolved_question requires question id and bounded span", func(t *testing.T) {
		req := EvidenceViewRequest{
			Repository: "acme/app", EpisodeIDs: []string{"ep1"},
			Purpose: PurposeUnresolvedQuestion, ModelRouteClass: DataClassInternal,
		}
		if err := req.Validate("reflect"); err == nil {
			t.Fatal("expected error without unresolvedQuestion")
		}
		req.UnresolvedQuestion = "q_missing_chart_check"
		req.MaxSpanEvents = 25
		if err := req.Validate("reflect"); err != nil {
			t.Fatalf("valid unresolved_question failed: %v", err)
		}
		req.MaxSpanEvents = MaxEvidenceSpanEvents + 1
		if err := req.Validate("reflect"); err == nil {
			t.Fatal("span above cap must fail")
		}
	})
}
