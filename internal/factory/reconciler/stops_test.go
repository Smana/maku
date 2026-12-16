// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

// D20.1, D20.2: a run stopped with its pull request open that the factory cannot vouch for says so
// on the pull request, a comment and a maku/merge-gate status, and says that approving the head
// returns it to the gate.
func TestAStoppedRunSaysSoOnItsPullRequest(t *testing.T) {
	const head1 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.r.Merger = g.f
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.r.Cfg.Current().Repositories[0].Merge.GateStatus = new(true)
	g.reconcile(t, "3buqdlot", 3)
	g.f.SetBranch("agent/3buqdlot", 12)
	g.f.SetPR(forge.PR{Number: 12, NodeID: "PR_12", State: "OPEN", HeadRef: "agent/3buqdlot", HeadSHA: head1, URL: "https://github.com/Smana/cloud-native-ref/pull/12"})
	g.runs.set(rid(0), "BudgetExhausted")
	g.log.end(rid(0), "BudgetExhausted", "budget-run")
	tk := g.reconcile(t, "3buqdlot", 2)
	if tk.Status.Phase != v1alpha1.PhaseEscalated {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	c := strings.Join(g.f.Comments(12), "\n")
	if !strings.Contains(c, "stopped before this pull request was reviewed") || !strings.Contains(c, "approving the current head returns it to the merge gate") {
		t.Fatalf("PR comments:\n%s", c)
	}
	if st := g.f.Statuses(head1); len(st) == 0 || st[len(st)-1].Context != GateStatusContext {
		t.Fatalf("statuses %+v", st)
	}
}

// D20.3 (#945): a provider billing hold that meets the task cap escalates as the provider's
// refusal, not as budget-task.
func TestABillingHoldIsNotOverwrittenByTheTaskCap(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.r.Cfg.Current().Budgets.EnforceTask = true
	g.reconcile(t, "3buqdlot", 3)
	r := g.runs.runs[rid(0)]
	r.Tokens = 3_000_000 // the whole task cap
	g.runs.runs[rid(0)] = r
	g.refuse(rid(0), "model_unavailable_billing")
	g.reconcile(t, "3buqdlot", 1)
	g.r.Now = func() time.Time { return now.Add(time.Hour) }
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != "model_unavailable_billing" {
		t.Fatalf("%s %s, want Escalated model_unavailable_billing", tk.Status.Phase, tk.Status.Reason)
	}
}

// D20.5 (#156): a pod that failed after its claim lived its whole runMinutes hit its deadline.
func TestAPodDeadlineIsNarratedAsADeadline(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	tk := g.reconcile(t, "3buqdlot", 3)
	r := g.runs.runs[rid(0)]
	r.Phase, r.Reason = "Failed", "PodFailed"
	r.Created, r.Finished = now.Add(-time.Duration(tk.Spec.Budget.RunMinutes+1)*time.Minute), now
	g.runs.runs[rid(0)] = r
	g.log.end(rid(0), "Failed", "pod_lost")
	tk = g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Runs[0].Reason != "deadline" {
		t.Fatalf("reason %q, want deadline", tk.Status.Runs[0].Reason)
	}
	if c := strings.Join(eventCommentBodies(g.f, 7), "\n"); strings.Contains(c, "failed on its own") {
		t.Fatalf("narrated as a sandbox fault:\n%s", c)
	}
}
