// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

func pricedTask(usedMicro, usedTokens int64, unpriced string) *v1alpha1.Task {
	tk := issueTask("3buqdlot", 7, "x")
	tk.Spec.Budget.RunTokens, tk.Spec.Budget.TaskTokens = 1_500_000, 3_000_000
	tk.Spec.Budget.RunMicroUSD, tk.Spec.Budget.TaskMicroUSD = 2_550_000, 5_100_000
	tk.Status.Runs = []v1alpha1.RunRecord{{ID: "aaaaaaaa", Role: "implementer", Tokens: usedTokens, CostMicroUSD: usedMicro, Unpriced: unpriced}}
	tk.Status.Usage.Tokens, tk.Status.Usage.CostMicroUSD = usedTokens, usedMicro
	return tk
}

// D11: dollars bind whenever every run is priced (the token caps then do not), with a reviewer's
// quarter-run floor in dollars; an unpriced run holds the task to its tokens.
func TestDollarsBindWhenPriced(t *testing.T) {
	for name, c := range map[string]struct {
		usedMicro, usedTokens int64
		unpriced, role        string
		fits                  bool
	}{
		"tokens spent, dollars left: an implementer starts": {1_000_000, 2_900_000, "", "implementer", true},
		"dollars short of a whole run":                      {3_000_000, 100, "", "implementer", false},
		"a reviewer needs a quarter run of dollars":         {4_400_000, 100, "", "reviewer", true},
		"a reviewer short of a quarter":                     {4_600_000, 100, "", "reviewer", false},
		"unpriced: the tokens bind":                         {0, 2_900_000, "unpriced", "implementer", false},
		"unpriced: a reviewer's quarter in tokens":          {0, 2_500_000, "unpriced", "reviewer", true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := runFitsForCfg(nil, pricedTask(c.usedMicro, c.usedTokens, c.unpriced), c.role); got != c.fits {
				t.Fatalf("fits %t, want %t", got, c.fits)
			}
		})
	}
	tk := pricedTask(4_400_000, 100, "")
	if got := runCapMicroUSD(tk, "reviewer"); got != 700_000 {
		t.Fatalf("the reviewer's cap %d, want what the task has left, 700000", got)
	}
	if got := runCapMicroUSD(tk, "implementer"); got != 2_550_000 {
		t.Fatalf("the implementer's cap %d, want the run cap", got)
	}
	if got := taskLimit(nil, tk, "implementer"); got != "task-usd" {
		t.Fatalf("limit %q", got)
	}

	// D12: startRun stamps the binding USD cap on every priced run so it reaches the pod.
	t.Run("first implementer spec carries its USD cap", func(t *testing.T) {
		g := newRig(t, issueTask("3buqdlot", 7, "x"))
		tier := g.r.Cfg.Current().Tiers["standard"]
		tier.RunUSD, tier.TaskUSD = 2.55, 5.10
		g.r.Cfg.Current().Tiers["standard"] = tier
		g.reconcile(t, "3buqdlot", 3)
		if got := g.runs.specs[rid(0)].MaxMicroUSD; got != 2_550_000 {
			t.Fatalf("MaxMicroUSD = %d, want 2550000", got)
		}
	})
}

// D15 (#945): a revision after the reviewer asked for changes is admitted like a reviewer: a
// quarter run left is enough, and its cap is what remains, so it never takes the task past its cap.
func TestARevisionIsAdmittedOnAQuarterAndCappedAtWhatRemains(t *testing.T) {
	g := pairRig(t)
	g.r.Cfg.Current().Budgets.EnforceTask = true
	g.patch(t, func(tk *v1alpha1.Task) {
		tk.Spec.Budget.RunMicroUSD, tk.Spec.Budget.TaskMicroUSD = 2_550_000, 5_100_000
		tk.Status.Usage.CostMicroUSD = 4_100_000 // $1.00 left: under a whole run, over a quarter
	})
	g.log.verdict(rid(1), "changes", head1, "Add a test.")
	g.finish(rid(1), "Succeeded", "agent_finished")
	tk := g.reconcile(t, "3buqdlot", 2)
	if tk.Status.Phase != v1alpha1.PhaseImplementing || tk.Status.Runs[2].Trigger != "review" {
		t.Fatalf("%s %s: the revision did not start", tk.Status.Phase, tk.Status.Reason)
	}
	if got := g.runs.specs[rid(2)].MaxMicroUSD; got != 1_000_000 {
		t.Fatalf("the revision's cap %d, want what remains, 1000000", got)
	}
}
