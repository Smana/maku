// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"slices"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

// D23: a merge the merger did not make is human_merged only when a maintainer approved the merged
// head, by_hand_merged on a path the gate never merges, and bypass_merged otherwise. The Task
// records the same path the metric counts.
func TestAHumanMergeIsRecordedByItsPath(t *testing.T) {
	for name, c := range map[string]struct {
		phase, reason string
		reviews       []forge.Review
		outcome, path string
	}{
		"an approved head, merged by hand": {v1alpha1.PhaseAwaitingHuman, "class_unarmed",
			[]forge.Review{{ID: 1, Author: "Smana", State: "APPROVED", Commit: "abc"}}, "human_merged", "human"},
		"an approval of an older head": {v1alpha1.PhaseAwaitingHuman, "class_unarmed",
			[]forge.Review{{ID: 1, Author: "Smana", State: "APPROVED", Commit: "old"}}, "bypass_merged", "bypass"},
		"an approval by a stranger": {v1alpha1.PhaseAwaitingHuman, "class_unarmed",
			[]forge.Review{{ID: 1, Author: "someone", State: "APPROVED", Commit: "abc"}}, "bypass_merged", "bypass"},
		"no approval, at the gate":   {v1alpha1.PhaseAwaitingCI, "", nil, "bypass_merged", "bypass"},
		"a gate path, by design":     {v1alpha1.PhaseAwaitingHuman, "gate_path", nil, "by_hand_merged", "by_hand"},
		"a run skill, by design":     {v1alpha1.PhaseAwaitingHuman, "skill_path", nil, "by_hand_merged", "by_hand"},
		"an escalated task's bypass": {v1alpha1.PhaseEscalated, "budget-run", nil, "bypass_merged", "bypass"},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, c.phase)
			g.patch(t, func(tk *v1alpha1.Task) { tk.Status.Reason = c.reason })
			g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "Smana", MergeCommitSHA: "def",
				Author: "ogenki-agents[bot]", HeadRef: "agent/3buqdlot", HeadSHA: "abc", Reviews: c.reviews})
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Phase != v1alpha1.PhaseDone || tk.Status.PullRequest.MergePath != c.path {
				t.Fatalf("%s %s path %q, want Done %q", tk.Status.Phase, tk.Status.Reason, tk.Status.PullRequest.MergePath, c.path)
			}
			if !slices.Contains(g.metrics.recorded, "pr docs-links "+c.outcome) {
				t.Fatalf("want %s: %q", c.outcome, g.metrics.recorded)
			}
		})
	}
}

// The merger's own merges carry their path too.
func TestTheMergersMergeRecordsItsPath(t *testing.T) {
	for how, want := range map[string]string{"class": "auto", "approved": "approved"} {
		t.Run(how, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAutoMerging)
			g.patch(t, func(tk *v1alpha1.Task) { tk.Status.PullRequest.MergedHow = how })
			g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "MERGED", MergedBy: "ogenki-agent-merger[bot]",
				MergeCommitSHA: "def", Author: "ogenki-agents[bot]", HeadRef: "agent/3buqdlot", HeadSHA: "abc"})
			if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.PullRequest.MergePath != want {
				t.Fatalf("path %q, want %q", tk.Status.PullRequest.MergePath, want)
			}
		})
	}
}
