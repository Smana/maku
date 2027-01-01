// SPDX-License-Identifier: Apache-2.0

package stages

import (
	"fmt"
	"os"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/catalogue/offer"
	"github.com/Smana/maku/internal/factory/config"
)

// acme is the platform of the catalogue's tests: standard steps up to careful.
func acme(t *testing.T) *config.Config {
	t.Helper()
	raw, err := os.ReadFile("../catalogue/testdata/workflows.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

var monday = time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)

// taskIn is a task of workflow, whose one run started at at and is not over.
func taskIn(workflow string, at time.Time) v1alpha1.Task {
	start := metav1.NewTime(at)
	return v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "aaaaaaaa", CreationTimestamp: metav1.NewTime(at.Add(-time.Hour))},
		Spec:       v1alpha1.TaskSpec{Repository: "acme/api", Template: "pair"},
		Status: v1alpha1.TaskStatus{Phase: v1alpha1.PhaseImplementing, Profile: &v1alpha1.ProfileStatus{Name: workflow},
			Runs: []v1alpha1.RunRecord{{Role: "implementer", Started: &start}}},
	}
}

// ends ends a task.
func ends(phase, outcome string) func(*v1alpha1.Task) {
	return func(tk *v1alpha1.Task) { tk.Status.Phase, tk.Status.Outcome = phase, outcome }
}

// stepsUp moves a task of standard to careful, then runs it there so many times.
func stepsUp(tk *v1alpha1.Task, runs int) {
	tk.Status.RunsBeforeStep = int32(len(tk.Status.Runs))
	tk.Status.Profile = &v1alpha1.ProfileStatus{Name: "careful", StepUp: &v1alpha1.StepUpStatus{From: "standard", To: "careful", Mode: "auto"}}
	for range runs {
		start := metav1.NewTime(tk.Status.Runs[len(tk.Status.Runs)-1].Started.Add(10 * time.Minute))
		tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{Role: "implementer", Started: &start})
	}
}

// WP5: a task counts once it has ended after a run, in the workflow it ended in, whatever ended it.
func TestWhichTasksCountInAWorkflow(t *testing.T) {
	type figures = offer.Figures
	cfg := acme(t)
	for name, tc := range map[string]struct {
		task              func(*v1alpha1.Task)
		standard, careful figures
	}{
		"merged":                                {ends(v1alpha1.PhaseDone, "accepted"), figures{Tasks: 1, Merged: 1}, figures{}},
		"merged with a person's commits":        {ends(v1alpha1.PhaseDone, "merged_human"), figures{Tasks: 1, Merged: 1}, figures{}},
		"merged, then reverted":                 {ends(v1alpha1.PhaseReverted, "accepted"), figures{Tasks: 1, Merged: 1}, figures{}},
		"reverted before its checks were over":  {ends(v1alpha1.PhaseReverted, "reverted"), figures{Tasks: 1}, figures{}},
		"closed by a person":                    {ends(v1alpha1.PhaseClosed, "closed"), figures{Tasks: 1}, figures{}},
		"stopped by a person":                   {ends(v1alpha1.PhaseStopped, "stopped"), figures{Tasks: 1}, figures{}},
		"nothing to change":                     {ends(v1alpha1.PhaseNoOp, "no_op"), figures{Tasks: 1}, figures{}},
		"still running":                         {ends(v1alpha1.PhaseImplementing, ""), figures{}, figures{}},
		"waiting for a person":                  {ends(v1alpha1.PhaseEscalated, ""), figures{}, figures{}},
		"stopped before it ran":                 {func(tk *v1alpha1.Task) { ends(v1alpha1.PhaseStopped, "stopped")(tk); tk.Status.Runs = nil }, figures{}, figures{}},
		"stepped up, then merged":               {func(tk *v1alpha1.Task) { stepsUp(tk, 2); ends(v1alpha1.PhaseDone, "accepted")(tk) }, figures{SteppedUp: 1, SteppedUpTo: "careful"}, figures{Tasks: 1, Merged: 1, SteppedIn: 1}},
		"stepped up, and closed":                {func(tk *v1alpha1.Task) { stepsUp(tk, 1); ends(v1alpha1.PhaseClosed, "closed")(tk) }, figures{SteppedUp: 1, SteppedUpTo: "careful"}, figures{Tasks: 1, SteppedIn: 1}},
		"stepped up, and still running":         {func(tk *v1alpha1.Task) { stepsUp(tk, 1) }, figures{SteppedUp: 1, SteppedUpTo: "careful"}, figures{}},
		"stepped up, and stopped before it ran": {func(tk *v1alpha1.Task) { stepsUp(tk, 0); ends(v1alpha1.PhaseStopped, "stopped")(tk) }, figures{SteppedUp: 1, SteppedUpTo: "careful"}, figures{}},
		"offered a step nobody took": {func(tk *v1alpha1.Task) {
			tk.Status.Profile.StepUp = &v1alpha1.StepUpStatus{From: "standard", To: "careful", Mode: "offered"}
			ends(v1alpha1.PhaseStopped, "stopped")(tk)
		}, figures{Tasks: 1}, figures{}},
		// Only a model a person picked gives these a workflow's name, and they have nothing to merge.
		"a review": {func(tk *v1alpha1.Task) { tk.Spec.Template = "review"; ends(v1alpha1.PhaseDone, "accepted")(tk) }, figures{}, figures{}},
		"a report": {func(tk *v1alpha1.Task) {
			tk.Spec.Template = "investigate"
			ends(v1alpha1.PhaseDone, "accepted")(tk)
		}, figures{}, figures{}},
		"a task without a workflow": {func(tk *v1alpha1.Task) { tk.Status.Profile = nil; ends(v1alpha1.PhaseDone, "accepted")(tk) }, figures{}, figures{}},
	} {
		t.Run(name, func(t *testing.T) {
			tk := taskIn("standard", monday)
			tc.task(&tk)
			got := Results(cfg, []v1alpha1.Task{tk})
			if got["standard"].Figures != tc.standard || got["careful"].Figures != tc.careful {
				t.Fatalf("standard %+v, want %+v; careful %+v, want %+v", got["standard"].Figures, tc.standard, got["careful"].Figures, tc.careful)
			}
			if len(got) != len(cfg.WorkflowNames()) {
				t.Fatalf("results of %d workflows, want one of each", len(got))
			}
		})
	}

	// A platform that changed stepUp has tasks that moved on to another workflow: the figures then name none.
	up, other := taskIn("standard", monday), taskIn("standard", monday)
	stepsUp(&up, 1)
	stepsUp(&other, 1)
	other.Status.Profile.Name, other.Status.Profile.StepUp.To = "thorough", "thorough"
	if got := Results(cfg, []v1alpha1.Task{up, up, other, up})["standard"].Figures; got != (figures{SteppedUp: 4}) {
		t.Errorf("moved on to two workflows: %+v", got)
	}
}

// The median merged task: all that it cost, its failed workflow and its parts included, from its first run to its merge.
func TestATypicalTaskOfAWorkflow(t *testing.T) {
	merged := func(tk *v1alpha1.Task, usd float64, after time.Duration) {
		at := metav1.NewTime(tk.Status.Runs[0].Started.Add(after))
		tk.Status.Phase, tk.Status.Outcome, tk.Status.Usage.CostMicroUSD = v1alpha1.PhaseDone, "accepted", config.MicroUSD(usd)
		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 9, MergedAt: &at}
	}
	cfg := acme(t)
	for name, tc := range map[string]struct {
		n        int
		workflow string
		tasks    func(i int) []v1alpha1.Task // the i-th task, with its parts
		usd      float64
		minutes  int
	}{
		"ten merged tasks": {10, "standard", func(i int) []v1alpha1.Task {
			tk := taskIn("standard", monday)
			merged(&tk, 0.1*float64(i+1), time.Duration(i+1)*10*time.Minute)
			return []v1alpha1.Task{tk}
		}, 0.55, 55},
		"nine are too few": {9, "standard", func(int) []v1alpha1.Task {
			tk := taskIn("standard", monday)
			merged(&tk, 0.5, 40*time.Minute)
			return []v1alpha1.Task{tk}
		}, 0, 0},
		"a task that did not merge is none": {10, "standard", func(int) []v1alpha1.Task {
			tk, dear := taskIn("standard", monday), taskIn("standard", monday)
			merged(&tk, 0.5, 40*time.Minute)
			merged(&dear, 9, 9*time.Hour)
			ends(v1alpha1.PhaseClosed, "closed")(&dear)
			return []v1alpha1.Task{tk, dear}
		}, 0.5, 40},
		"with what it cost before it stepped up": {10, "careful", func(int) []v1alpha1.Task {
			tk := taskIn("standard", monday)
			stepsUp(&tk, 1)
			merged(&tk, 2.26, 2*time.Hour)
			return []v1alpha1.Task{tk}
		}, 2.26, 120},
		"a stepped-up task whose first run has no start time": {10, "careful", func(int) []v1alpha1.Task {
			tk := taskIn("standard", monday)
			stepsUp(&tk, 1)
			merged(&tk, 2.26, 2*time.Hour)
			tk.Status.Runs[0].Started = nil
			return []v1alpha1.Task{tk}
		}, 2.26, 0},
		"with its parts, to the last one's merge": {10, "careful", func(i int) []v1alpha1.Task {
			whole := taskIn("careful", monday)
			merged(&whole, 0.2, 0)
			whole.Name, whole.Status.PullRequest = fmt.Sprintf("whole%d", i), nil
			out := []v1alpha1.Task{whole}
			for k, cost := range []float64{0.1, 0.5, 0.7} {
				part := taskIn("careful", monday.Add(time.Hour))
				merged(&part, cost, time.Duration(k)*time.Hour)
				part.Spec.Parent, part.Status.Profile = &v1alpha1.Parent{Task: whole.Name}, nil
				if k == 0 { // its first try, closed
					part.Status.PullRequest = nil
					ends(v1alpha1.PhaseClosed, "closed")(&part)
				}
				out = append(out, part)
			}
			return out
		}, 1.5, 180},
		"a run that nobody priced": {10, "standard", func(int) []v1alpha1.Task {
			tk := taskIn("standard", monday)
			merged(&tk, 0.5, 40*time.Minute)
			tk.Status.Runs[0].Unpriced = "unpriced"
			return []v1alpha1.Task{tk}
		}, 0, 40},
		"one of ten has no price and no merge time": {10, "standard", func(i int) []v1alpha1.Task {
			tk := taskIn("standard", monday)
			merged(&tk, 0.5, 40*time.Minute)
			if i == 0 {
				tk.Status.Usage.CostMicroUSD, tk.Status.PullRequest = 0, nil
			}
			return []v1alpha1.Task{tk}
		}, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			var tasks []v1alpha1.Task
			for i := range tc.n {
				tasks = append(tasks, tc.tasks(i)...)
			}
			got := Results(cfg, tasks)[tc.workflow].Figures
			if got.Merged != tc.n || got.TypicalUSD != tc.usd || got.TypicalMinutes != tc.minutes {
				t.Fatalf("got %+v, want %d merged, $%.2f, %d minutes", got, tc.n, tc.usd, tc.minutes)
			}
		})
	}
}
