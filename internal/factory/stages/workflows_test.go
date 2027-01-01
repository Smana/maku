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

// WP2: a change is another version of the workflow, and a task falls on the side of the version it ran.
func TestBeforeAndSinceTheLastChange(t *testing.T) {
	cfg := acme(t)
	now := cfg.WorkflowHash("standard")
	day := func(n int) time.Time { return monday.AddDate(0, 0, n) }
	// ran is a task of that version of standard: triaged on day took, run on day at, and merged or not.
	ran := func(version string, took, at int, merged bool) v1alpha1.Task {
		tk := taskIn("standard", day(at))
		tk.CreationTimestamp, tk.Status.Profile.Hash = metav1.NewTime(day(took).Add(-time.Hour)), version
		if ends(v1alpha1.PhaseClosed, "closed")(&tk); merged {
			ends(v1alpha1.PhaseDone, "accepted")(&tk)
		}
		return tk
	}
	started := func(version string, n int) v1alpha1.Task {
		tk := ran(version, n, n, false)
		ends(v1alpha1.PhaseImplementing, "")(&tk)
		return tk
	}
	stepped := func(from string, took, at int) v1alpha1.Task {
		tk := ran("", took, at, false)
		stepsUp(&tk, 1)
		tk.Status.Profile.StepUp.FromHash = from
		return tk
	}
	type figures = offer.Figures
	for name, tc := range map[string]struct {
		tasks         []v1alpha1.Task
		firstUsed     time.Time
		before, since figures
		unchanged     bool
	}{
		"never changed":                     {tasks: []v1alpha1.Task{ran(now, 0, 0, true), ran(now, 1, 1, true)}, unchanged: true},
		"no version was recorded before it": {tasks: []v1alpha1.Task{ran("", 0, 0, true), ran(now, 1, 1, true)}, unchanged: true},
		"no task":                           {unchanged: true},
		"nothing had ended before it":       {tasks: []v1alpha1.Task{started("old", 0), stepped("old", 0, 0), ran(now, 1, 1, true)}, unchanged: true},
		"changed once": {
			[]v1alpha1.Task{ran("old", 0, 0, true), ran("", 1, 1, true), ran("old", 2, 2, false), ran(now, 3, 3, true), ran(now, 4, 4, false)},
			day(3), figures{Tasks: 3, Merged: 2}, figures{Tasks: 2, Merged: 1}, false,
		},
		"changed twice": {
			[]v1alpha1.Task{ran("older", 0, 0, true), ran("old", 1, 1, true), ran(now, 2, 2, true)},
			day(2), figures{Tasks: 2, Merged: 2}, figures{Tasks: 1, Merged: 1}, false,
		},
		"changed twice, and back each time": {
			[]v1alpha1.Task{ran("older", 0, 0, true), ran(now, 1, 1, true), ran("old", 2, 2, true), ran(now, 3, 3, true)},
			day(3), figures{Tasks: 3, Merged: 3}, figures{Tasks: 1, Merged: 1}, false,
		},
		"changed, and changed back": {
			[]v1alpha1.Task{ran(now, 0, 0, true), ran("old", 1, 1, true), ran(now, 2, 2, false)},
			day(2), figures{Tasks: 2, Merged: 2}, figures{Tasks: 1}, false,
		},
		"a task took the old version and waited": {
			[]v1alpha1.Task{ran("old", 0, 5, true), ran(now, 2, 2, false)},
			day(2), figures{Tasks: 1, Merged: 1}, figures{Tasks: 1}, false,
		},
		"nobody has run the new one": {
			[]v1alpha1.Task{ran("old", 0, 0, true)},
			time.Time{}, figures{Tasks: 1, Merged: 1}, figures{}, false,
		},
		"its first task is still running": {
			[]v1alpha1.Task{ran("old", 0, 0, true), started(now, 1)},
			day(1), figures{Tasks: 1, Merged: 1}, figures{}, false,
		},
		"a task of no known version goes by its date": {
			[]v1alpha1.Task{ran("old", 0, 0, true), ran(now, 2, 2, true), ran("", 1, 1, true), ran("", 3, 3, false)},
			day(2), figures{Tasks: 2, Merged: 2}, figures{Tasks: 2, Merged: 1}, false,
		},
		"a task that stepped up counts by the version it left": {
			[]v1alpha1.Task{ran("old", 0, 0, true), stepped("old", 0, 0), stepped("old", 1, 4), stepped(now, 2, 2)},
			day(2), figures{Tasks: 1, Merged: 1, SteppedUp: 2, SteppedUpTo: "careful"}, figures{SteppedUp: 1, SteppedUpTo: "careful"}, false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := Results(cfg, tc.tasks)["standard"].LastChange
			if tc.unchanged {
				if got != nil {
					t.Fatalf("a change: %+v", got)
				}
				return
			}
			if got == nil || !got.FirstUsed.Equal(tc.firstUsed) || got.Before != tc.before || got.Since != tc.since || got.From != offer.FromYours {
				t.Fatalf("got %+v, want %s, %+v before, %+v since, by the platform", got, tc.firstUsed, tc.before, tc.since)
			}
		})
	}

	// A step dates the version of the next workflow: after the last run before it, and by the first run there.
	careful := func(version string, n int) v1alpha1.Task {
		tk := ran(version, n, n, true)
		tk.Status.Profile.Name = "careful"
		return tk
	}
	current := cfg.WorkflowHash("careful")
	to := func(version string, took, at int) v1alpha1.Task {
		tk := stepped("", took, at)
		tk.Status.Profile.Hash = version
		return tk
	}
	for name, tc := range map[string]struct {
		tasks     []v1alpha1.Task
		firstUsed time.Time
	}{
		"to the new version":         {[]v1alpha1.Task{careful("old", 0), to(current, 1, 1)}, day(1).Add(10 * time.Minute)},
		"to the old one, days later": {[]v1alpha1.Task{careful(current, 2), to("old", 0, 5), careful(current, 7)}, day(7)},
	} {
		if got := Results(cfg, tc.tasks)["careful"].LastChange; got == nil || !got.FirstUsed.Equal(tc.firstUsed) {
			t.Errorf("a step %s: %+v, want %s", name, got, tc.firstUsed)
		}
	}
}

// The line says whose change it was: an upgrade's, when what the platform writes did not change.
func TestWhoChangedAWorkflow(t *testing.T) {
	cfg := acme(t)
	older, old := taskIn("standard", monday), taskIn("standard", monday.AddDate(0, 0, 1))
	older.Status.Profile.Hash, old.Status.Profile.Hash = "older", "old"
	ends(v1alpha1.PhaseDone, "accepted")(&older)
	for from, upgraded := range map[string]bool{offer.FromYours: false, offer.FromShipped: true} {
		got := results(cfg, []v1alpha1.Task{older, old}, func(name, was string) bool { return upgraded && name == "standard" && was == "old" })
		if c := got["standard"].LastChange; c == nil || c.From != from {
			t.Errorf("%+v, want %s", c, from)
		}
	}
}
