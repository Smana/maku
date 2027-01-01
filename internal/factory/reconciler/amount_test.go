// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/factory/triage"
	"github.com/Smana/maku/internal/projectstart"
)

const usd = 1_000_000

const shortOfMoney = "Triaged waiting_project_amount"

// amountRig is a project of issues 12 and 13, started with amount micro-dollars. A run may cost $2, and a task $6.
func amountRig(t *testing.T, amount int64) *rig {
	t.Helper()
	pr := started(member(12), member(13))
	pr.Status.Record.Starts[0].AmountMicroUSD = amount
	g := projectRig(t, pr)
	g.r.Cfg.Current().Tiers["standard"] = config.Tier{Model: "agent-default", RunTokens: 1_500_000, TaskTokens: 3_000_000, RunMinutes: 45, RunUSD: 2, TaskUSD: 6}
	return g
}

// began puts issue n's task in phase after a first run that cost micro-dollars.
func (g *rig) began(t *testing.T, n int32, phase string, cost int64, edit func(*v1alpha1.Task)) {
	t.Helper()
	tk := g.reconcile(t, projectTask(n), 3)
	if tk.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("issue %d: %s", n, stands(tk))
	}
	g.runs.set(tk.Status.Runs[0].ID, "Succeeded")
	tk.Status.Runs[0].Phase, tk.Status.Runs[0].CostMicroUSD = "Succeeded", cost
	tk.Status.Phase, tk.Status.Usage.CostMicroUSD = phase, cost
	if edit != nil {
		edit(tk)
	}
	if err := g.c.Status().Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
}

// add is ana adding dollars to the project's amount.
func add(dollars int64) func(*v1alpha1.Project) {
	return func(pr *v1alpha1.Project) { projectstart.Begin(pr, "ana", now, nil, dollars*usd) }
}

// A task's cap is the lower of its workflow's ceiling and what its project has left. A task that runs holds its whole cap
// until it ends, so issues that run side by side cannot pass the amount together.
func TestAProjectsAmountCapsItsTasks(t *testing.T) {
	for name, tc := range map[string]struct {
		amount int64
		first  string // where issue 12's task is, after a run that cost $1. Empty: it has not started
		want   string
		capped int64
	}{
		"more than its workflow's ceiling":      {20, "", "Implementing", 6},
		"less than that":                        {5, "", "Implementing", 5},
		"one run":                               {2, "", "Implementing", 2},
		"less than one run":                     {1, "", shortOfMoney, 0},
		"another task runs":                     {9, v1alpha1.PhaseReviewing, "Implementing", 3},
		"another runs, and leaves too little":   {7, v1alpha1.PhaseReviewing, shortOfMoney, 0},
		"that one waits for a review on GitHub": {7, v1alpha1.PhaseAwaitingHuman, shortOfMoney, 0},
		"that one ended":                        {7, v1alpha1.PhaseDone, "Implementing", 6},
		"that one failed, and asks a person":    {7, v1alpha1.PhaseEscalated, "Implementing", 6},
	} {
		t.Run(name, func(t *testing.T) {
			g := amountRig(t, tc.amount*usd)
			if tc.first != "" {
				g.began(t, 12, tc.first, 1*usd, nil)
			}
			got := g.reconcile(t, projectTask(13), 3)
			if stands(got) != tc.want {
				t.Fatalf("%s, want %s", stands(got), tc.want)
			}
			if tc.capped == 0 {
				if _, ran := g.runs.specs[runID(got.Name, 0)]; ran {
					t.Fatal("it ran")
				}
				return
			}
			if got.Spec.Budget.TaskMicroUSD != tc.capped*usd || g.runs.specs[runID(got.Name, 0)].MaxMicroUSD != 2*usd {
				t.Fatalf("a task of at most %d, a run of %d", got.Spec.Budget.TaskMicroUSD, g.runs.specs[runID(got.Name, 0)].MaxMicroUSD)
			}
		})
	}
}

// behind is a cache that has seen nothing written since tasks.
type behind struct {
	client.Client
	tasks v1alpha1.TaskList
}

func (b behind) List(ctx context.Context, l client.ObjectList, opts ...client.ListOption) error {
	if l, ok := l.(*v1alpha1.TaskList); ok {
		b.tasks.DeepCopyInto(l)
		return nil
	}
	return b.Client.List(ctx, l, opts...)
}

// Two issues that become ready in the same second never both take the last dollars: the cache may not know yet that the
// first one started.
func TestTheLastDollarsGoOnce(t *testing.T) {
	g := amountRig(t, 7*usd)
	for _, n := range []int32{12, 13} {
		if got := g.reconcile(t, projectTask(n), 1); stands(got) != "Triaged" {
			t.Fatalf("issue %d: %s", n, stands(got))
		}
	}
	old := behind{Client: g.c}
	if err := g.c.List(t.Context(), &old.tasks); err != nil {
		t.Fatal(err)
	}
	g.r.Client = old
	for range 2 {
		g.reconcile(t, projectTask(12), 1)
		g.reconcile(t, projectTask(13), 1)
	}
	first, second := g.reconcile(t, projectTask(12), 0), g.reconcile(t, projectTask(13), 0)
	if stands(first) != "Implementing" || stands(second) != shortOfMoney || len(g.runs.specs) != 1 {
		t.Fatalf("%s, %s, %d runs", stands(first), stands(second), len(g.runs.specs))
	}
}

// What a task cost counts when it runs again, for a retry, a fix or after a lost node. Too little left, it waits without
// holding any of the amount, and goes on once someone adds to it.
func TestWorkThatBeganWaitsForTheAmount(t *testing.T) {
	for name, tc := range map[string]struct {
		cost  int64
		again func(t *testing.T, g *rig, cost int64)
	}{
		"a retry": {3 * usd, func(t *testing.T, g *rig, cost int64) {
			g.began(t, 13, v1alpha1.PhaseEscalated, cost, func(tk *v1alpha1.Task) { tk.Status.Reason = "agent_error" })
			g.f.SetComments(13, retryBy(77, "Smana", 0))
			g.reconcile(t, projectTask(13), 1)
		}},
		"a revision, a quarter of a run": {3_600_000, func(t *testing.T, g *rig, cost int64) { g.reviewed(t, cost) }},
		"a run lost with its node": {3 * usd, func(t *testing.T, g *rig, cost int64) {
			g.began(t, 13, v1alpha1.PhaseImplementing, cost, func(tk *v1alpha1.Task) { tk.Status.Runs[0].Phase = "Running" })
			g.lose(runID(projectTask(13), 0), runs.ReasonDisrupted)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			g := amountRig(t, 4*usd)
			tc.again(t, g, tc.cost)
			got := g.reconcile(t, projectTask(13), 2)
			if stands(got) != shortOfMoney || len(got.Status.Runs) != 1 || projectstart.Hold(got) != tc.cost {
				t.Fatalf("%s, %d runs, holds %d", stands(got), len(got.Status.Runs), projectstart.Hold(got))
			}
			g.project(t, add(5))
			got = g.reconcile(t, projectTask(13), 2)
			if got.Status.Phase != v1alpha1.PhaseImplementing || len(got.Status.Runs) != 2 || got.Spec.Budget.TaskMicroUSD != 6*usd {
				t.Fatalf("$5 added: %s, %d runs, at most %d", stands(got), len(got.Status.Runs), got.Spec.Budget.TaskMicroUSD)
			}
		})
	}
}

// reviewed puts issue 13's task, which cost micro-dollars, before the run that answers a review of its pull request.
func (g *rig) reviewed(t *testing.T, cost int64) {
	t.Helper()
	g.began(t, 13, v1alpha1.PhaseQueued, cost, func(tk *v1alpha1.Task) {
		tk.Status.NextTrigger = "human"
		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 101, URL: "https://github.com/" + home + "/pull/101"}
	})
	g.f.SetPR(forge.PR{Number: 101, State: "OPEN", HeadRef: "agent/" + projectTask(13)})
}

// Dollars cap a run that has a price, so what the amount cuts never starves one of tokens.
func TestTheAmountLeavesAPricedRunItsTokens(t *testing.T) {
	tk := issueTask("3buqdlot", 7, "x")
	tk.Spec.Project = &v1alpha1.TaskProject{Name: projectID}
	tk.Spec.Budget = triage.Share(v1alpha1.Budget{Tier: "standard", RunTokens: 1_500_000, TaskTokens: 3_000_000, RunMicroUSD: 2 * usd, TaskMicroUSD: 6 * usd}, 2*usd)
	tk.Status.Usage = v1alpha1.Usage{Tokens: 1_200_000, CostMicroUSD: usd / 2}
	tk.Status.Runs = []v1alpha1.RunRecord{{ID: rid(0), Tokens: 1_200_000, CostMicroUSD: usd / 2}}
	if got := runCapTokens(newRig(t).r.Cfg.Current(), tk, "reviewer"); got != 1_500_000 {
		t.Fatalf("a review of at most %d tokens", got)
	}
}

// "Stop here" ends the account, and running work finishes within the cap it began with.
func TestAStoppedProjectLeavesRunningWorkItsCap(t *testing.T) {
	g := amountRig(t, 5*usd)
	g.reviewed(t, 1*usd)
	g.project(t, stopped)
	got := g.reconcile(t, projectTask(13), 1)
	if got.Status.Phase != v1alpha1.PhaseImplementing || len(got.Status.Runs) != 2 || got.Spec.Budget.TaskMicroUSD != 5*usd {
		t.Fatalf("%s, %d runs, at most %d", stands(got), len(got.Status.Runs), got.Spec.Budget.TaskMicroUSD)
	}
}

// A person approved the sum of the ceilings: one task never spends another's part, even where a task's cap is only
// counted (enforceTask: false).
func TestAProjectsTaskNeverPassesItsCeiling(t *testing.T) {
	g := amountRig(t, 100*usd)
	g.began(t, 13, v1alpha1.PhaseQueued, 5*usd, func(tk *v1alpha1.Task) { tk.Status.NextTrigger = "ci" })
	if got := g.reconcile(t, projectTask(13), 1); stands(got) != "Escalated budget-task" || !RetryHeld(g.r.Cfg.Current(), got) {
		t.Fatalf("%s", stands(got))
	}
}

// A project's task steps up by itself while the project can pay for the next workflow's ceiling. Else a person decides,
// and the issue says why.
func TestAProjectsTaskStepsUpWithinTheAmount(t *testing.T) {
	const because = "Maku did not step it up because too little is left of its project's amount."
	for name, tc := range map[string]struct {
		from    string
		amount  int64
		stopped bool
		to      string // empty: it asks
		ceiling int64
	}{
		"the amount covers it":                 {config.WorkflowStandard, 14, false, config.WorkflowCareful, 14},
		"the amount does not":                  {config.WorkflowStandard, 13, false, "", 14},
		"the same budget, its own cap was cut": {config.WorkflowQuick, 6, false, config.WorkflowStandard, 6},
		"the project was stopped":              {config.WorkflowStandard, 14, true, "", 14},
	} {
		t.Run(name, func(t *testing.T) {
			cf := ladderCfg()
			cf.Projects.Label = "maku/project"
			cf.Tiers["standard"] = config.Tier{Model: "agent-default", RunTokens: 1_500_000, TaskTokens: 3_000_000, RunMinutes: 45, RunUSD: 2, TaskUSD: 6}
			cf.Tiers["frontier"] = config.Tier{Model: "tier-frontier", RunTokens: 4_000_000, TaskTokens: 8_000_000, RunMinutes: 90, RunUSD: 7, TaskUSD: 14}
			g, tk := stepRig(t, cf, func(tk *v1alpha1.Task) {
				tk.Status.Profile.Name = tc.from
				tk.Status.Runs[0].CostMicroUSD, tk.Status.Usage.CostMicroUSD = 3*usd, 3*usd
				tk.Labels = map[string]string{v1alpha1.LabelProject: projectID}
				tk.Spec.Project = &v1alpha1.TaskProject{Name: projectID, Start: metav1.NewTime(pressed)}
				tk.Spec.Intake = &v1alpha1.TaskIntake{Login: "sam", StepUpShown: true}
			})
			st := tk.Status
			tk.Spec.Budget.TaskMicroUSD = 4 * usd // what was left when it began
			if err := g.c.Update(t.Context(), tk); err != nil {
				t.Fatal(err)
			}
			tk.Status = st
			pr := started(member(7))
			pr.Status.Record.Starts[0].AmountMicroUSD = tc.amount * usd
			if tc.stopped {
				stopped(pr)
			}
			if err := errors.Join(g.c.Create(t.Context(), pr), g.c.Delete(t.Context(), roomOf(tk.Name))); err != nil { // the pass makes its own room
				t.Fatal(err)
			}

			got := g.fail(t, tk, "stalled")
			step := got.Status.Profile.StepUp
			if step == nil || step.CeilingMicroUSD != tc.ceiling*usd {
				t.Fatalf("the step is %+v, want at most $%d", step, tc.ceiling)
			}
			if tc.to == "" {
				if stands(got) != "Escalated stalled" || step.Mode != "offered" || !strings.Contains(outbox(got), because) {
					t.Fatalf("%s, %+v, says\n%s", stands(got), step, outbox(got))
				}
				return
			}
			got = g.reconcile(t, got.Name, 1)
			if stands(got) != "Queued" || got.Status.Profile.Name != tc.to || step.Mode != "auto" || got.Spec.Budget.TaskMicroUSD != tc.ceiling*usd {
				t.Fatalf("%s under %s, at most %d, %+v", stands(got), got.Status.Profile.Name, got.Spec.Budget.TaskMicroUSD, step)
			}
		})
	}
}

// Past today's limit an ordinary task is refused. A project's waits for the next day and counts on the day it starts,
// not on the day someone pressed Start.
func TestAProjectsTaskWaitsForTheNextDay(t *testing.T) {
	g := amountRig(t, 100*usd)
	g.r.Cfg.Current().Caps.TasksPerDay = 1
	g.began(t, 12, v1alpha1.PhaseTriaged, 1*usd, func(tk *v1alpha1.Task) { tk.Status.NextTrigger = "retry" })
	if got := g.reconcile(t, projectTask(13), 3); stands(got) != "Triaged waiting_task_limit" {
		t.Fatalf("the second: %s", stands(got))
	}
	ordinary := issueTask("3buqdlot", 7, "x")
	if err := g.c.Create(t.Context(), ordinary); err != nil {
		t.Fatal(err)
	}
	if got := g.reconcile(t, "3buqdlot", 1); stands(got) != "Rejected daily_task_cap" {
		t.Fatalf("one that a label started: %s", stands(got))
	}
	g.r.Now = func() time.Time { return now.Add(24 * time.Hour) }
	if got := g.reconcile(t, projectTask(13), 2); stands(got) != "Implementing" {
		t.Fatalf("the next day: %s", stands(got))
	}
	if got := g.reconcile(t, projectTask(12), 1); stands(got) != "Queued" {
		t.Fatalf("the first runs again, and spent its place the day before: %s", stands(got))
	}
}

// The same holds for the day of whoever pressed Start: a Start can be days old, so its tasks wait and ask nobody.
func TestAProjectsTaskWaitsForItsPersonsNextDay(t *testing.T) {
	g := amountRig(t, 100*usd)
	if err := g.c.Create(t.Context(), spentLedger(map[string]int64{"github:smana": 5 * usd})); err != nil {
		t.Fatal(err)
	}
	g.r.Cfg.Current().Budgets = personBudgets(true, true)
	if got := g.reconcile(t, projectTask(13), 3); stands(got) != "Queued waiting_daily_budget" {
		t.Fatalf("%s", stands(got))
	}
	g.r.Now = func() time.Time { return now.Add(24 * time.Hour) }
	if got := g.reconcile(t, projectTask(13), 1); stands(got) != "Implementing" {
		t.Fatalf("the next day: %s", stands(got))
	}
}

// The parts of a split spend a cap of their own, out of any project's amount: a project's task is never split.
func TestAProjectsTaskIsNeverSplit(t *testing.T) {
	for _, of := range []*v1alpha1.TaskProject{nil, {Name: projectID, Start: metav1.NewTime(pressed)}} {
		g := splitRigWith(t, "frontier", false, func(tk *v1alpha1.Task) { tk.Spec.Project = of })
		if got := g.reconcile(t, "3buqdlot", 1); (got.Spec.Split != nil) != (of == nil) {
			t.Errorf("of %+v: split %+v", of, got.Spec.Split)
		}
	}
}

// Nobody was asked what the work is done by when they pressed Start: the intake record of a project's task answers
// no question.
func TestAProjectsStartAnswersNoQuestion(t *testing.T) {
	g := amountRig(t, 100*usd)
	g.r.Cfg.Current().Loops = map[string]config.Loop{"default": {Ask: new(true)}}
	g.change(t, projectTask(13), func(tk *v1alpha1.Task) { tk.Spec.Intake = &v1alpha1.TaskIntake{Login: "sam", StepUpShown: true} })
	if got := stageEffectOf(g.reconcile(t, projectTask(13), 1), "ask"); got != "not_needed" {
		t.Fatalf("the question: %s", got)
	}
}
