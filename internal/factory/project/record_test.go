// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"errors"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/projectstart"
)

const usd = int64(1e6)

// begin is the Start a person pressed for ns of repo at t0, as the factory's API writes it.
func (r *rig) begin(by, repo string, umbrella int, microUSD int64, ns ...int32) v1alpha1.ProjectStart {
	r.t.Helper()
	var issues []v1alpha1.ProjectStartIssue
	for _, n := range ns {
		issues = append(issues, v1alpha1.ProjectStartIssue{Repository: repo, Issue: n})
	}
	p := r.must(repo, umbrella)
	var start v1alpha1.ProjectStart
	if err := Change(r.t.Context(), r.c, p, func(p *v1alpha1.Project) error {
		start = *projectstart.Begin(p, by, r.now, issues, microUSD)
		return nil
	}); err != nil {
		r.t.Fatal(err)
	}
	return start
}

// began is a task that start began.
func began(project string, start v1alpha1.ProjectStart, capMicroUSD int64) func(*v1alpha1.Task) {
	return func(t *v1alpha1.Task) {
		t.Spec.Project = &v1alpha1.TaskProject{Name: project, Start: start.At}
		t.Spec.Budget.TaskMicroUSD = capMicroUSD
	}
}

// Only the record proves a Start: a pass that mirrors GitHub never loses it, whatever else it changes.
func TestPollKeepsTheRecord(t *testing.T) {
	r := sso(t)
	r.poll()
	r.begin("sam", "acme/platform", 412, 10*usd, 413)
	want := r.must("acme/platform", 412)

	r.after(time.Minute)
	if got := r.must("acme/platform", 412); got.ResourceVersion != want.ResourceVersion {
		t.Fatal("a record alone is no change of the mirror, yet the next pass wrote the project")
	}
	renamed := sub("acme/platform", 413, 0)
	renamed.Title = "Add the claim to the token"
	r.gh["acme/platform"].SetSubIssues(412, renamed)
	r.after(time.Minute)
	got := r.must("acme/platform", 412)
	if got.Status.Members[0].Title != "Add the claim to the token" || projectstart.Covering(got.Status.Record, "acme/platform", 413) == nil {
		t.Fatalf("after a change on GitHub: %+v, record %+v", got.Status.Members, got.Status.Record)
	}

	r.gh["acme/platform"].SetLabeled(projectLabel)
	r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "CLOSED", ClosedAt: r.now})
	r.after(time.Minute)
	if got := r.must("acme/platform", 412); got.Status.State != v1alpha1.ProjectClosed || projectstart.Covering(got.Status.Record, "acme/platform", 413) == nil {
		t.Fatalf("once its umbrella closed: %s, record %+v", got.Status.State, got.Status.Record)
	}
}

// Someone presses Start while a pass reads GitHub: the pass writes its mirror beside the new record.
func TestAPassAndAStartLoseNothingOfEachOther(t *testing.T) {
	r := startable(t)
	r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 413, 0), sub("acme/platform", 414, 0))
	forges, pressed := r.p.Forges, false
	r.p.Forges = func(repo string) (Forge, bool) {
		if !pressed {
			pressed = true
			r.begin("sam", "acme/platform", 412, 5*usd, 413)
		}
		return forges(repo)
	}
	r.after(time.Minute)
	got := r.must("acme/platform", 412)
	if len(got.Status.Members) != 2 || projectstart.Covering(got.Status.Record, "acme/platform", 413) == nil {
		t.Fatalf("members %v, record %+v", issues(got.Status.Members), got.Status.Record)
	}
	if r.m.results[resultError] != 0 {
		t.Fatalf("the pass failed: %+v", r.m.results)
	}
}

// Change writes what it was asked for over whatever was written meanwhile, and gives up in the end.
func TestChange(t *testing.T) {
	r := sso(t)
	r.poll()
	stale := r.must("acme/platform", 412)
	r.begin("ana", "acme/platform", 412, 5*usd, 413)
	pause := func(p *v1alpha1.Project) error { projectstart.Pause(p, "sam", r.now); return nil }
	if err := Change(t.Context(), r.c, stale, pause); err != nil {
		t.Fatal(err)
	}
	if got := r.must("acme/platform", 412).Status.Record; got.Paused == nil || len(got.Starts) != 1 {
		t.Fatalf("record = %+v", got)
	}

	before := r.must("acme/platform", 412)
	if err := Change(t.Context(), r.c, before.DeepCopy(), pause); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	if err := Change(t.Context(), r.c, before.DeepCopy(), func(p *v1alpha1.Project) error { p.Status.Record = nil; return refused }); !errors.Is(err, refused) {
		t.Fatalf("err = %v", err)
	}
	if got := r.must("acme/platform", 412); got.ResourceVersion != before.ResourceVersion {
		t.Fatal("a change that changes nothing, or that is refused, wrote the project")
	}

	writes := 0
	busy := interceptor.NewClient(r.c.(client.WithWatch), interceptor.Funcs{
		SubResourceUpdate: func(context.Context, client.Client, string, client.Object, ...client.SubResourceUpdateOption) error {
			writes++
			return apierrors.NewConflict(schema.GroupResource{Resource: "projects"}, before.Name, errors.New("modified"))
		}})
	if err := Change(t.Context(), busy, before.DeepCopy(), func(p *v1alpha1.Project) error { projectstart.Resume(p); return nil }); !apierrors.IsConflict(err) || writes != changeTries {
		t.Fatalf("after %d writes: %v", writes, err)
	}
}

// What the tasks of a project's Starts cost and hold of its amount, and what each issue may spend.
func TestPollCountsTheAmount(t *testing.T) {
	r := sso(t)
	r.p.Cfg = &config.Config{Projects: config.Projects{Label: projectLabel}, Caps: config.Caps{TasksPerDay: 30},
		Tiers:           map[string]config.Tier{"standard": {TaskUSD: 5}, "frontier": {TaskUSD: 15}},
		HarnessProfiles: map[string]config.HarnessProfile{"standard": {Budget: "standard"}, "thorough": {Budget: "frontier"}},
		Repositories:    []config.Repository{{Name: "acme/platform"}, {Name: "acme/web", Workflow: config.RepositoryWorkflow{Default: "thorough"}}}}
	r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 413, 0), sub("acme/platform", 414, 0, "Workflow:thorough"),
		sub("acme/platform", 415, 0, "workflow:unknown"), sub("acme/web", 7, 0))
	r.poll()
	p := r.must("acme/platform", 412)
	got := map[int32]int64{}
	for _, m := range p.Status.Members {
		got[m.Issue] = m.CeilingMicroUSD / usd
	}
	if got[413] != 5 || got[414] != 15 || got[415] != 5 || got[7] != 15 {
		t.Fatalf("ceilings in dollars = %v: its label's workflow, else its repository's", got)
	}
	if p.Status.SpentMicroUSD != 0 || p.Status.HeldMicroUSD != 0 {
		t.Fatalf("a project nobody started holds %d", p.Status.HeldMicroUSD)
	}
	if p.Status.TasksPerDay != 30 {
		t.Fatalf("its page would say that today's %d tasks are used", p.Status.TasksPerDay)
	}

	start := r.begin("sam", "acme/platform", 412, 20*usd, 413, 414)
	runs := task("aaaaaaa2", "acme/platform", 413, 1, cost(1*usd), began(p.Name, start, 5*usd))
	runs.Spec.Budget.Tier = "frontier"                       // it stepped up
	alone := task("aaaaaaa3", "acme/web", 7, 1, cost(4*usd)) // someone labelled it by hand
	for _, tk := range []*v1alpha1.Task{&runs, &alone} {
		if err := r.c.Create(t.Context(), tk); err != nil {
			t.Fatal(err)
		}
	}
	r.after(time.Minute)
	st := r.must("acme/platform", 412).Status
	if st.SpentMicroUSD != 1*usd || st.HeldMicroUSD != 5*usd {
		t.Fatalf("spent %d, held %d: a running task counts at its cap, one started by hand does not count", st.SpentMicroUSD, st.HeldMicroUSD)
	}
	if got := st.Members[0].CeilingMicroUSD; got != 15*usd {
		t.Fatalf("its task stepped up and may cost %d, want what its new workflow allows", got)
	}
	if row := st.Members[0].Tasks[0]; !row.Start.Equal(&start.At) {
		t.Fatalf("the task's Start = %v", row.Start)
	}
	if row := st.Members[3].Tasks[0]; row.Start != nil {
		t.Fatalf("a task started by hand has the Start %v", row.Start)
	}
}

// An ended task that had stepped up does not inflate CeilingMicroUSD for future Starts.
func TestEndedSteppedUpTaskDoesNotInflateCeiling(t *testing.T) {
	ended := task("aaaaaaa2", "acme/platform", 413, 1, phase(v1alpha1.PhaseDone), cost(1*usd))
	ended.Spec.Budget.Tier = "frontier"
	r := sso(t, &ended)
	r.p.Cfg = &config.Config{Projects: config.Projects{Label: projectLabel},
		Tiers:           map[string]config.Tier{"standard": {TaskUSD: 5}, "frontier": {TaskUSD: 15}},
		HarnessProfiles: map[string]config.HarnessProfile{"standard": {Budget: "standard"}, "thorough": {Budget: "frontier"}},
		Repositories:    []config.Repository{{Name: "acme/platform"}}}
	r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 413, 0))
	r.poll()

	st := r.must("acme/platform", 412).Status
	if got := st.Members[0].CeilingMicroUSD; got != 5*usd {
		t.Fatalf("ceiling = %d, want %d (ended stepped-up task must not inflate ceiling)", got, 5*usd)
	}
}

// Marking a project unsynced during a concurrent Start preserves the new record and still writes the condition.
func TestMarkUsesChangeOnConflict(t *testing.T) {
	r := startable(t)
	r.gh["acme/platform"].FailSubIssueLists(errors.New("github is down"))
	forges, pressed := r.p.Forges, false
	r.p.Forges = func(repo string) (Forge, bool) {
		if !pressed {
			pressed = true
			r.begin("sam", "acme/platform", 412, 5*usd, 413)
		}
		return forges(repo)
	}
	r.after(time.Minute)

	got := r.must("acme/platform", 412)
	if projectstart.Covering(got.Status.Record, "acme/platform", 413) == nil {
		t.Fatalf("concurrent Start lost: record %+v", got.Status.Record)
	}
	if c := r.synced(got); c.Status != metav1.ConditionFalse || c.Reason != v1alpha1.ReasonProjectGitHubUnavailable {
		t.Fatalf("condition = %+v, want False/%s", c, v1alpha1.ReasonProjectGitHubUnavailable)
	}
}

// heldFor is a task that waits before its first run, for reason.
func heldFor(reason string) func(*v1alpha1.Task) {
	return func(t *v1alpha1.Task) { t.Status.Reason = reason }
}

func TestJoinSaysWhatATaskWaitsFor(t *testing.T) {
	at := metav1.NewTime(t0)
	start := func(t *v1alpha1.Task) { t.Spec.Project = &v1alpha1.TaskProject{Name: "zrhrt6hq", Start: at} }
	for name, tc := range map[string]struct {
		task v1alpha1.Task
		want v1alpha1.ProjectTask
	}{
		"an issue":   {task("aaaaaaa2", "acme/platform", 413, 0, start, phase(v1alpha1.PhaseTriaged), waits(412), heldFor("waiting_dependency")), v1alpha1.ProjectTask{Waiting: true, Reason: "waiting_dependency"}},
		"the amount": {task("aaaaaaa2", "acme/platform", 413, 0, start, phase(v1alpha1.PhaseTriaged), heldFor(v1alpha1.WaitingProjectAmount)), v1alpha1.ProjectTask{Waiting: true, Reason: v1alpha1.WaitingProjectAmount}},
		"a place":    {task("aaaaaaa2", "acme/platform", 413, 0, start, phase(v1alpha1.PhaseQueued), heldFor("waiting_run_slot")), v1alpha1.ProjectTask{Reason: "waiting_run_slot"}},
		"nothing":    {task("aaaaaaa2", "acme/platform", 413, 0, start, phase(v1alpha1.PhaseImplementing)), v1alpha1.ProjectTask{}},
		"a person":   {task("aaaaaaa2", "acme/platform", 413, 0, start, phase(v1alpha1.PhaseEscalated), heldFor("budget-task")), v1alpha1.ProjectTask{}},
	} {
		t.Run(name, func(t *testing.T) {
			tc.want.Name, tc.want.Start = "aaaaaaa2", &at
			got := join([]v1alpha1.ProjectMember{member("acme/platform", 413)}, []v1alpha1.Task{tc.task}, nil, nil)[0].Tasks[0]
			if got.Name != tc.want.Name || got.Waiting != tc.want.Waiting || got.Reason != tc.want.Reason || !got.Start.Equal(tc.want.Start) {
				t.Fatalf("row = %+v, want %+v", got, tc.want)
			}
		})
	}
}
