// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

// D14, D22: a run stopped at its budget without a pull request leaves its work on the branch; the
// escalation says /factory retry continues from it, the retried brief says not to start over, and a
// second stop at the budget advises a split instead.
func TestARetryContinuesFromTheBranchThenASecondStopAdvisesASplit(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.reconcile(t, "3buqdlot", 3)
	g.f.SetActivity("agent/3buqdlot", forge.Push{Type: "branch_creation", Actor: agentsApp, Before: strings.Repeat("0", 40), After: head1})
	g.finish(rid(0), "BudgetExhausted", "budget-run")
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseEscalated {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	if c := strings.Join(eventCommentBodies(g.f, 7), "\n"); !strings.Contains(c, "saved on branch `agent/3buqdlot`") || strings.Contains(c, "retry deeper") {
		t.Fatalf("first stop's advice:\n%s", c)
	}
	g.f.SetComments(7, retryBy(77, "Smana", -time.Minute))
	g.reconcile(t, "3buqdlot", 3)
	if text := g.runs.specs[rid(1)].TaskText; !strings.Contains(text, "continue from it; do not start over") {
		t.Fatalf("the retried brief:\n%s", text)
	}
	g.finish(rid(1), "BudgetExhausted", "budget-run")
	g.reconcile(t, "3buqdlot", 1)
	if c := strings.Join(eventCommentBodies(g.f, 7), "\n"); !strings.Contains(c, "too large for one run") {
		t.Fatalf("second stop's advice:\n%s", c)
	}
}
