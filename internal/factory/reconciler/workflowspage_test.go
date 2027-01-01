// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"os"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/factory/triage"
)

// The Workflows page says what a task's runs get. Each stage is started here as a task starts it, and held to that.
func TestTheWorkflowsPageSaysWhatRuns(t *testing.T) {
	raw, err := os.ReadFile("../catalogue/testdata/workflows.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range catalogue.Workflows(cfg, nil) {
		for _, dataClass := range []string{"public", "internal"} {
			t.Run(w.Name+" on "+dataClass+" code", func(t *testing.T) {
				cfg.Repositories[0].Workflow.Default = w.Name
				tk := issueTask("3buqdlot", 7, "Fix the dead link.\n\nAcceptance: the link check passes.")
				tk.Spec.Repository, tk.Spec.DataClass = "acme/api", dataClass
				g := newRig(t, tk)
				g.r.Cfg, g.r.Triage = cfg, triage.Static{}
				tk = g.reconcile(t, "3buqdlot", 1)
				if tk.Status.Phase != v1alpha1.PhaseTriaged || tk.Spec.Budget.TaskMicroUSD != config.MicroUSD(w.CeilingUSD) {
					t.Fatalf("%s %s, a ceiling of %d: want $%.2f", tk.Status.Phase, tk.Status.Reason, tk.Spec.Budget.TaskMicroUSD, w.CeilingUSD)
				}
				tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 9, URL: "https://github.com/acme/api/pull/9"}
				for _, st := range w.Stages {
					want := st.Model
					if dataClass == "internal" {
						want = cmp.Or(st.PrivateModel, st.Model)
					}
					var s runs.Spec
					switch st.Role {
					case "judge":
						if l := tk.Spec.Loop; l == nil || l.JudgeModel != want || l.Continuations != st.Rounds {
							t.Errorf("the judge: %+v, want %s and %d rounds", l, want, st.Rounds)
						}
						continue
					case "scoper":
						s = g.r.scoperSpec(cfg, tk, "x")
					case "tester":
						s = g.r.testerSpec(cfg, tk, "x")
					case "implementer":
						s = g.r.implementerSpec(cfg, tk, "x")
					default:
						s = g.r.verifierSpec(cfg, tk, st.Role)
					}
					if err := g.r.startRun(t.Context(), cfg, tk, s, "test"); err != nil {
						t.Fatal(err)
					}
					got := g.runs.specs[rid(len(tk.Status.Runs)-1)]
					if got.Model != want || cmp.Or(got.Effort, "high") != st.Effort || got.Tier != st.Tier || got.Search != st.Search {
						t.Errorf("the %s runs %s at %s effort on the %s tier, search %t; the page says %s, %s, %s, %t",
							st.Role, got.Model, got.Effort, got.Tier, got.Search, want, st.Effort, st.Tier, st.Search)
					}
					if l := got.Loop; st.Role == "implementer" && (l == nil) != (st.StallSteps == 0) || l != nil && l.StallSteps != st.StallSteps {
						t.Errorf("the implementer's loop %+v, and the page says %d steps", l, st.StallSteps)
					}
				}
			})
		}
	}
}
