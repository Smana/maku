// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/runs"
)

// D16, D17: an approval of the head the reviewer is reading, announced by maku approve's
// annotation, stops the reviewer (its spend saved) and takes the task to the merge gate at once.
func TestAnEarlyApprovalStopsTheReviewer(t *testing.T) {
	for name, c := range map[string]struct {
		approved, annotated string
		toGate              bool
	}{
		"the head the reviewer reads":   {head1, head1, true},
		"no approval on GitHub yet":     {"", head1, false},
		"an approval of another head":   {head2, head1, false},
		"an annotation of another head": {head1, head2, false},
	} {
		t.Run(name, func(t *testing.T) {
			g := pairRig(t)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
			p := pr12At(head1)
			if c.approved != "" {
				p.Reviews = []forge.Review{{ID: 9, Author: "Smana", State: "APPROVED", Commit: c.approved, At: now}}
			}
			g.f.SetPR(p)
			g.patch(t, func(tk *v1alpha1.Task) {
				tk.Annotations = map[string]string{v1alpha1.AnnotationApprovedHead: c.annotated}
			})
			tk := g.reconcile(t, "3buqdlot", 1)
			stopped := g.runs.patches[rid(1)][runs.AnnRevoked] == "manual"
			if c.toGate != (tk.Status.Phase == v1alpha1.PhaseAwaitingCI) || c.toGate != stopped {
				t.Fatalf("%s %s, reviewer stopped %t, want to the gate %t", tk.Status.Phase, tk.Status.Reason, stopped, c.toGate)
			}
			if c.toGate && tk.Status.Runs[1].Reason != "approved_early" {
				t.Fatalf("the reviewer's record: %+v", tk.Status.Runs[1])
			}
		})
	}
}

// D16: an Escalated task with an open pull request is read on the task poll, so a maintainer's
// approval or hand merge is seen within 30 s; without one it keeps the slow escalated poll.
func TestAnEscalatedTaskWithAnOpenPullRequestIsReadOnTheTaskPoll(t *testing.T) {
	g := newRig(t, escalatedTask(true), roomOf("3buqdlot"))
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "OPEN", HeadSHA: "abc", HeadRef: "agent/3buqdlot", Author: "ogenki-agents[bot]"})
	res, err := g.r.Reconcile(t.Context(), reqFor("3buqdlot"))
	if err != nil || res.RequeueAfter != 30*time.Second {
		t.Fatalf("%v %v, want the 30 s task poll", res, err)
	}
}

// D19: while a reviewer is held on its provider, maku approve still takes the task to the gate.
func TestAnApprovalTakesAHeldReviewToTheGate(t *testing.T) {
	g := pairRig(t)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.refuse(rid(1), "model_unavailable_quota")
	g.reconcile(t, "3buqdlot", 1)
	p := pr12At(head1)
	p.Reviews = []forge.Review{{ID: 9, Author: "Smana", State: "APPROVED", Commit: head1, At: now}}
	g.f.SetPR(p)
	g.patch(t, func(tk *v1alpha1.Task) { tk.Annotations = map[string]string{v1alpha1.AnnotationApprovedHead: head1} })
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingCI || tk.Status.ModelHolds != 0 || tk.Status.NextRole != "" {
		t.Fatalf("%s holds %d next %q", tk.Status.Phase, tk.Status.ModelHolds, tk.Status.NextRole)
	}
}
