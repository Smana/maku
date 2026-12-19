// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// v2 D10: the task, outcome, intake, intervention and time-to-PR series carry a repository label
// whose values come from the config list only; anything else, an empty one included, is other.
func TestTheRepositoryLabelIsBoundedByTheList(t *testing.T) {
	onA, stray := tk("a", "Implementing"), tk("s", "Implementing")
	onA.Spec.Repository, stray.Spec.Repository = "smana/A", "Evil/repo"
	c := fake.NewClientBuilder().WithScheme(scheme()).WithObjects(onA, stray).Build()
	s, scrape := rig(t, c, func() bool { return true })
	s.ListRepositories("Smana/a", "Smana/b")
	b := WithRepository(t.Context(), "SMANA/b")
	s.PROutcome(b, "docs-links", "closed")
	s.TimeToPR(b, time.Minute, "issue", "standard", "solo")
	s.TaskTokens(b, 1000, "standard", "solo", "review")
	s.Intervention(b, "stop", "none", "none", "none")
	s.IntakeError(b, "issue")
	s.PROutcome(WithRepository(t.Context(), "Evil/repo"), "docs-links", "closed")
	s.Intervention(t.Context(), "retry", "none", "none", "none")
	out := scrape()
	for _, want := range []string{
		`maku_factory_pr_outcomes_total{class="docs-links",outcome="closed",principal="other",repository="Smana/b"`,
		`maku_factory_pr_outcomes_total{class="docs-links",outcome="closed",principal="other",repository="other"`,
		`maku_factory_time_to_pr_seconds_count{repository="Smana/b",source="issue",template="solo",tier="standard"}`,
		`maku_factory_human_interventions_total{cohort="none",kind="stop",profile="none",recommended="none",repository="Smana/b"`,
		`maku_factory_human_interventions_total{cohort="none",kind="retry",profile="none",recommended="none",repository="other"`,
		`maku_factory_intake_errors_total{repository="Smana/b",source="issue"`,
		`predicted_class="review",principal="system:factory",repository="Smana/a"`,
		`predicted_class="review",principal="system:factory",repository="other"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(out, "Evil/repo") || strings.Contains(out, "SMANA") {
		t.Fatal("a label value outside the list")
	}
}

// v2 D7 and the admission paths: one gauge per listed repository, and refusals counted by
// repository and reason; a reason outside the repository codes is not counted here.
func TestOwnershipAndAdmissionRefusals(t *testing.T) {
	s, scrape := rig(t, nil, func() bool { return true })
	s.ListRepositories("Smana/a", "Smana/b")
	s.RepositoryOwned(t.Context(), "Smana/a", true)
	s.RepositoryOwned(t.Context(), "smana/b", false)
	s.AdmissionRefused(WithRepository(t.Context(), "Smana/b"), "repository_not_owned")
	s.AdmissionRefused(WithRepository(t.Context(), "Smana/a"), "repository_permission")
	s.AdmissionRefused(WithRepository(t.Context(), "Smana/a"), "room_busy")
	out := scrape()
	for _, want := range []string{
		`maku_factory_repository_owned{repository="Smana/a"} 1`,
		`maku_factory_repository_owned{repository="Smana/b"} 0`,
		`maku_factory_admission_refusals_total{principal="other",reason="repository_not_owned",repository="Smana/b"} 1`,
		`maku_factory_admission_refusals_total{principal="other",reason="repository_permission",repository="Smana/a"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(out, "room_busy") {
		t.Fatal("only the repository refusals are counted")
	}
}

// Merge policy: bounded by the repository list and the closed reason list (MP18).
func TestPolicyMetricsAreBounded(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(scheme()).Build()
	s, scrape := rig(t, c, func() bool { return true })
	s.ListRepositories("Smana/a")
	s.PolicyLoadError(t.Context(), "Smana/a", "invalid")
	s.PolicyLoadError(t.Context(), "Smana/a", "not-a-reason")
	s.PolicyDivergence(t.Context(), "Smana/a", 2)
	s.PolicyDualDecision(t.Context(), "Smana/a", "docs-links", "unexplained")
	s.PolicyDualDecision(t.Context(), "Smana/a", "docs-links", "not-an-agreement")
	s.ApprovalGrantsActive(t.Context(), "Smana/a", "docs-broad", 3)
	s.ApprovalGrantEvent(t.Context(), "Smana/a", "docs-broad", "disabled")
	s.ApprovalGrantEvent(t.Context(), "Smana/a", "docs-broad", "not-an-event")
	s.PolicyLoadError(t.Context(), "Smana/a", "stale")
	s.PolicyChange(t.Context(), "Smana/a", "docs-links", "relaxation")
	s.PolicyChange(t.Context(), "Smana/a", "docs-links", "not-a-change")
	s.PolicyPromotion(t.Context(), "Smana/a", "docs-links", "opened")
	s.PolicyPromotion(t.Context(), "Smana/a", "docs-links", "not-an-outcome")
	s.PolicyDemoted(t.Context(), "Smana/a", "docs-links", true)
	s.PolicyShadowTally(t.Context(), "Smana/a", "docs-links", "clean", 4)
	s.PolicyShadowTally(t.Context(), "Smana/a", "docs-links", "changed", 1)
	s.PolicyShadowTally(t.Context(), "Smana/a", "docs-links", "reverted", 0)
	s.PolicyShadowTally(t.Context(), "Smana/a", "docs-links", "not-a-result", 9)
	s.PolicyPromotionETA(t.Context(), "Smana/a", "docs-links", 2)
	s.PolicyPromotionETA(t.Context(), "Smana/a", "docs-zero", 0)
	out := scrape()
	for _, want := range []string{
		`maku_factory_policy_load_errors_total{reason="invalid",repository="Smana/a"`,
		`maku_factory_policy_central_divergence{repository="Smana/a"`,
		`maku_factory_policy_dual_decisions_total{agreement="unexplained",class="docs-links",repository="Smana/a"`,
		`maku_factory_approval_grants_active{class="docs-broad",repository="Smana/a"`,
		`maku_factory_approval_grant_events_total{class="docs-broad",event="disabled",repository="Smana/a"`,
		`maku_factory_policy_load_errors_total{reason="stale",repository="Smana/a"`,
		`maku_factory_policy_changes_total{change="relaxation",class="docs-links",repository="Smana/a"`,
		`maku_factory_policy_promotions_total{class="docs-links",outcome="opened",repository="Smana/a"`,
		`maku_factory_policy_demoted{class="docs-links",repository="Smana/a"} 1`,
		`maku_factory_policy_shadow_tally{class="docs-links",repository="Smana/a",result="clean"} 4`,
		`maku_factory_policy_shadow_tally{class="docs-links",repository="Smana/a",result="changed"} 1`,
		`maku_factory_policy_shadow_tally{class="docs-links",repository="Smana/a",result="reverted"} 0`,
		`maku_factory_policy_promotion_eta_weeks{class="docs-links",repository="Smana/a"} 2`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in\n%s", want, out)
		}
	}
	if strings.Contains(out, "not-a-reason") || strings.Contains(out, "not-an-agreement") || strings.Contains(out, "not-an-event") ||
		strings.Contains(out, "not-a-change") || strings.Contains(out, "not-a-result") || strings.Contains(out, "docs-zero") ||
		strings.Contains(out, "not-an-outcome") {
		t.Fatal("a reason outside the list")
	}
	s.PolicyDemoted(t.Context(), "Smana/a", "docs-links", false)
	if want := `maku_factory_policy_demoted{class="docs-links",repository="Smana/a"} 0`; !strings.Contains(scrape(), want) {
		t.Fatalf("missing %s", want)
	}
}

// Factory resources D12: a repository a publish could not wire is counted under its config name.
func TestConfigWireErrorsCountByRepository(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(scheme()).Build()
	s, scrape := rig(t, c, func() bool { return true })
	s.ConfigWireError(t.Context(), "Smana/new")
	s.ConfigWireError(t.Context(), "Smana/new")
	if want := `maku_factory_config_wire_errors_total{repository="Smana/new"} 2`; !strings.Contains(scrape(), want) {
		t.Fatalf("missing %s", want)
	}
}

// The divergence series leaves the scrape when the file is no longer compared, or when the fence
// forgets the repository, so MakuFactoryPolicyDivergence clears without a restart.
func TestPolicyDivergenceSeriesCanBeForgotten(t *testing.T) {
	for name, forget := range map[string]func(*Set){
		"no longer compared":     func(s *Set) { s.ForgetPolicyDivergence("smana/a") },
		"forgotten by the fence": func(s *Set) { s.ForgetRepository("Smana/a") },
	} {
		t.Run(name, func(t *testing.T) {
			c := fake.NewClientBuilder().WithScheme(scheme()).Build()
			s, scrape := rig(t, c, func() bool { return true })
			s.ListRepositories("Smana/a", "Smana/b")
			s.PolicyDivergence(t.Context(), "Smana/a", 1)
			s.PolicyDivergence(t.Context(), "Smana/b", 0)
			if want := `maku_factory_policy_central_divergence{repository="Smana/a"} 1`; !strings.Contains(scrape(), want) {
				t.Fatalf("missing %s", want)
			}
			forget(s)
			out := scrape()
			if strings.Contains(out, `maku_factory_policy_central_divergence{repository="Smana/a"`) {
				t.Fatalf("the series stayed:\n%s", out)
			}
			if want := `maku_factory_policy_central_divergence{repository="Smana/b"} 0`; !strings.Contains(out, want) {
				t.Fatalf("missing %s", want)
			}
		})
	}
}
