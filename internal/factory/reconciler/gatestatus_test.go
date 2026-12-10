// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

func TestStatusFor(t *testing.T) {
	for _, c := range []struct {
		d                    ArmDecision
		class, state, descrp string
	}{
		{ArmDecision{Verdict: "arm"}, "docs-links", "success", "docs-links: merging"},
		// PR10: a success on a shadow pull request would let any writer merge what the gate
		// handed to a human, once branch protection requires maku/merge-gate.
		{ArmDecision{Verdict: "shadow", Reason: "shadow_would_arm"}, "docs-links", "pending", "docs-links, shadow: would merge; a maintainer merges"},
		{ArmDecision{Verdict: "wait", Reason: "ci_pending"}, "docs-links", "pending", "docs-links: waiting: CI is running"},
		{ArmDecision{Verdict: "human", Reason: "approval_stale"}, "docs", "pending", "docs: a human decides: the approval is of an older head"},
		{ArmDecision{Verdict: "human", Reason: "not_owned"}, "docs-links", "pending", "docs-links: a human decides: the repository does not name this facto…"},
		{ArmDecision{Verdict: "human", Reason: "unknown_custom_reason"}, "docs-links", "pending", "docs-links: a human decides: unknown_custom_reason"},
		{ArmDecision{Verdict: "ci_red", Reason: "ci_red"}, "docs-links", "failure", "docs-links: CI is red"},
		{ArmDecision{Verdict: "ci_cancelled", Reason: "ci_cancelled"}, "docs-links", "failure", "docs-links: a check was cancelled"},
		{ArmDecision{Verdict: "escalate", Reason: "secret_scan_red"}, "docs-links", "failure", "docs-links: escalated: the secret scan found a credential"},
		{ArmDecision{Verdict: "arm"}, "", "success", "no class: merging"},
	} {
		state, d := statusFor(c.d, c.class)
		if state != c.state || d != c.descrp {
			t.Errorf("%+v: got %s %q, want %s %q", c.d, state, d, c.state, c.descrp)
		}
	}
}

func TestStatusForTruncatesToGitHubsLimit(t *testing.T) {
	_, d := statusFor(ArmDecision{Verdict: "human", Reason: "approval_stale"}, strings.Repeat("é", 200))
	if n := len([]rune(d)); n != 140 {
		t.Fatalf("description is %d characters, want 140", n)
	}
}

func TestPostGateStatusTargetURL(t *testing.T) {
	t.Run("sets decision link when roomsURL is configured", func(t *testing.T) {
		g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
		g.r.Cfg.Current().RoomsURL = "https://rooms.example.com/"
		tk := &v1alpha1.Task{
			Spec:   v1alpha1.TaskSpec{Repository: "Smana/cloud-native-ref", PredictedClass: "docs"},
			Status: v1alpha1.TaskStatus{PullRequest: &v1alpha1.PullRequestRef{Number: 42}},
		}
		if err := g.r.postGateStatus(t.Context(), tk, "abc123", forge.Checks{}, ArmDecision{Verdict: "human", Reason: "approval_stale", Matched: "docs"}); err != nil {
			t.Fatalf("postGateStatus: %v", err)
		}
		got := g.f.Statuses("abc123")
		if len(got) != 1 {
			t.Fatalf("expected 1 status, got %d", len(got))
		}
		wantURL := "https://rooms.example.com/policies/Smana/cloud-native-ref/decisions/42"
		if got[0].TargetURL != wantURL {
			t.Fatalf("TargetURL = %q, want %q", got[0].TargetURL, wantURL)
		}
		if got[0].Description != "docs: a human decides: the approval is of an older head" {
			t.Fatalf("Description = %q", got[0].Description)
		}
	})

	t.Run("omits targetURL when roomsURL is empty", func(t *testing.T) {
		g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
		g.r.Cfg.Current().RoomsURL = ""
		tk := &v1alpha1.Task{
			Spec:   v1alpha1.TaskSpec{Repository: "Smana/cloud-native-ref", PredictedClass: "docs"},
			Status: v1alpha1.TaskStatus{PullRequest: &v1alpha1.PullRequestRef{Number: 42}},
		}
		if err := g.r.postGateStatus(t.Context(), tk, "abc123", forge.Checks{}, ArmDecision{Verdict: "human", Reason: "approval_stale", Matched: "docs"}); err != nil {
			t.Fatalf("postGateStatus: %v", err)
		}
		got := g.f.Statuses("abc123")
		if len(got) != 1 || got[0].TargetURL != "" {
			t.Fatalf("expected empty TargetURL, got %+v", got)
		}
	})
}
