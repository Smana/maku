// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

// stoppedRig runs a pair task's implementer, rid(0), to a stop with PR 12 open at head1: commits
// are the PR's commits, pushes the branch's activity, newest first.
func stoppedRig(t *testing.T, phase, reason string, commits []forge.Commit, pushes ...forge.Push) *rig {
	t.Helper()
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.r.Cfg.Current().AgentsLogin = agentsApp
	g.r.Triage = staticWith("pair")
	g.reconcile(t, "3buqdlot", 3)
	g.f.SetBranch("agent/3buqdlot", 12)
	g.f.SetPR(pr12At(head1))
	g.f.SetCommits(12, commits...)
	g.f.SetActivity("agent/3buqdlot", pushes...)
	g.finish(rid(0), phase, reason)
	return g
}

func agentCommit(sha string) forge.Commit {
	return forge.Commit{SHA: sha, Message: "feat: x\n\nAgent-Run: " + rid(0)}
}

func appCreated(head string) forge.Push {
	return forge.Push{Type: "branch_creation", Actor: agentsApp, Before: strings.Repeat("0", 40), After: head}
}

// D13: a run stopped with its pull request open, whose head the factory can vouch for (every commit
// claims one of the task's implementer runs, every push is the agents App's), goes to the reviewer
// instead of escalating, and the gate then treats the head as reported.
func TestAStoppedRunsPullRequestGoesToTheReviewer(t *testing.T) {
	for _, c := range []struct{ phase, reason string }{
		{"BudgetExhausted", "budget-run"}, {"Failed", "stalled"}, {"Failed", "not_met"},
	} {
		t.Run(c.reason, func(t *testing.T) {
			g := stoppedRig(t, c.phase, c.reason, []forge.Commit{agentCommit(head1)}, appCreated(head1))
			tk := g.reconcile(t, "3buqdlot", 2)
			if tk.Status.Phase != v1alpha1.PhaseReviewing || g.runs.specs[rid(1)].Role != "reviewer" {
				t.Fatalf("%s %s: want a reviewer", tk.Status.Phase, tk.Status.Reason)
			}
			if got := tk.Status.Runs[0].VouchedHeadSHA; got != head1 {
				t.Fatalf("vouched %q, want %q", got, head1)
			}
			if got, err := g.r.reportedHead(t.Context(), tk); err != nil || got != head1 {
				t.Fatalf("reported %q %v: the vouched head is the reported one", got, err)
			}
		})
	}
}

// The security note of D13: a human commit or a human push on a stopped run's branch never reaches
// the reviewer or the merger; the task escalates as it did before.
func TestAStoppedRunsHeadWithAHumanCommitStaysByHand(t *testing.T) {
	human := "9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d9d"
	for name, c := range map[string]struct {
		commits []forge.Commit
		pushes  []forge.Push
	}{
		"a commit without the trailer": {[]forge.Commit{agentCommit(human[:40]), {SHA: head1, Message: "fix by hand"}},
			[]forge.Push{appCreated(head1)}},
		"a push by a person": {[]forge.Commit{agentCommit(head1)},
			[]forge.Push{{Type: "push", Actor: "Smana", Before: human, After: head1}, appCreated(human)}},
		"the commit list truncated": {nil, []forge.Push{appCreated(head1)}},
	} {
		t.Run(name, func(t *testing.T) {
			g := stoppedRig(t, "BudgetExhausted", "budget-run", c.commits, c.pushes...)
			if c.commits == nil {
				g.f.SetCommitsTruncated(12)
			}
			g.r.Now = func() time.Time { return now.Add(time.Hour) } // past pushRecordGrace
			tk := g.reconcile(t, "3buqdlot", 2)
			if tk.Status.Phase == v1alpha1.PhaseReviewing || tk.Status.Runs[0].VouchedHeadSHA != "" {
				t.Fatalf("%s vouched %q: a head the factory cannot vouch for reached the reviewer", tk.Status.Phase, tk.Status.Runs[0].VouchedHeadSHA)
			}
			for _, s := range g.runs.specs {
				if s.Role == "reviewer" {
					t.Fatalf("a reviewer started on %s", name)
				}
			}
		})
	}
}
