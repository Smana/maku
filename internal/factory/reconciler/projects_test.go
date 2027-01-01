// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/projectstart"
)

const home, projectID = "Smana/cloud-native-ref", "zrhrt6hq"

// pressed is when sam pressed Start on the test project.
var pressed = now.Add(-time.Hour)

// member is issue n of the project, open, after the issues its links name.
func member(n int32, after ...v1alpha1.ProjectBlocker) v1alpha1.ProjectMember {
	return v1alpha1.ProjectMember{Repository: home, Issue: n, State: v1alpha1.ProjectOpen, BlockedBy: after}
}

func after(n int32) v1alpha1.ProjectBlocker {
	return v1alpha1.ProjectBlocker{Repository: home, Issue: n}
}

// elsewhere is issue 7 of another repository, as the project's poller read it.
func elsewhere(work string) v1alpha1.ProjectBlocker {
	return v1alpha1.ProjectBlocker{Repository: "acme/web", Issue: 7, Work: work}
}

// released is that issue, done, and how far the version that has it is: its repository publishes releases.
func released(state, version string) v1alpha1.ProjectBlocker {
	b := elsewhere(v1alpha1.WorkDone)
	b.Release = &v1alpha1.ProjectRelease{State: state, Version: version}
	return b
}

// started is a project of members, and the Start that names them all.
func started(members ...v1alpha1.ProjectMember) *v1alpha1.Project {
	pr := &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: projectID, Namespace: "agent-system"},
		Spec: v1alpha1.ProjectSpec{Repository: home, Issue: 10}, Status: v1alpha1.ProjectStatus{State: v1alpha1.ProjectOpen, Members: members,
			Conditions: []metav1.Condition{{Type: v1alpha1.ConditionProjectSynced, Status: metav1.ConditionTrue}}}}
	var issues []v1alpha1.ProjectStartIssue
	for _, m := range members {
		issues = append(issues, v1alpha1.ProjectStartIssue{Repository: m.Repository, Issue: m.Issue})
	}
	projectstart.Begin(pr, "sam", pressed, issues, 100_000_000)
	return pr
}

// projectRig is a rig with pr, its issues open on GitHub, and the task that its Start began on each.
func projectRig(t *testing.T, pr *v1alpha1.Project) *rig {
	t.Helper()
	g := newRig(t, pr)
	g.r.Cfg.Current().Projects.Label = "maku/project"
	for _, m := range pr.Status.Members {
		iss := forge.Issue{Number: int(m.Issue), State: "OPEN", Title: "A change", Body: "## Acceptance check\n- tests pass"}
		g.f.SetIssue(iss)
		tk := issueTask(projectTask(m.Issue), int(m.Issue), forge.SnapshotRaw(iss))
		tk.Spec.Source.ContentSHA256 = forge.SnapshotSHA256(iss)
		tk.Spec.Project, tk.Labels = &v1alpha1.TaskProject{Name: pr.Name, Start: metav1.NewTime(pressed)}, map[string]string{v1alpha1.LabelProject: pr.Name}
		if err := g.c.Create(t.Context(), tk); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

// projectTask names the task of an issue below 100: a name holds no digit above 7.
func projectTask(issue int32) string {
	return "issue2" + string('a'+issue/10) + string('a'+issue%10)
}

// project changes the stored project.
func (g *rig) project(t *testing.T, change func(pr *v1alpha1.Project)) {
	t.Helper()
	var pr v1alpha1.Project
	if err := g.c.Get(t.Context(), types.NamespacedName{Namespace: "agent-system", Name: projectID}, &pr); err != nil {
		t.Fatal(err)
	}
	change(&pr)
	if err := g.c.Update(t.Context(), &pr); err != nil {
		t.Fatal(err)
	}
}

func pause(pr *v1alpha1.Project)   { projectstart.Pause(pr, "sam", now) }
func resume(pr *v1alpha1.Project)  { projectstart.Resume(pr) }
func stopped(pr *v1alpha1.Project) { projectstart.Stop(pr, "sam", now) }

// stands is where tk is, and what it waits for.
func stands(tk *v1alpha1.Task) string {
	out := strings.TrimSpace(tk.Status.Phase + " " + tk.Status.Reason)
	if w := tk.Status.WaitsFor; w != nil {
		out += ":"
		if w.Issue > 0 {
			out += fmt.Sprintf(" %s#%d", w.Repository, w.Issue)
		}
		out += " " + w.Why
	}
	return out
}

// The task that a project's Start began runs once every row of the project's page holds: the first that does not is
// what it waits for.
func TestWhenAProjectsIssueStarts(t *testing.T) {
	const (
		runs    = "Implementing"
		stop    = "Stopped project_stopped"
		paused  = "Triaged waiting_project_paused"
		waiting = "Triaged waiting_dependency: "
	)
	done := func(g *rig, n int) {
		g.f.SetIssue(forge.Issue{Number: n, State: "CLOSED", StateReason: "COMPLETED", ClosedAt: now.Add(-30 * time.Minute)})
	}
	for name, tc := range map[string]struct {
		members []v1alpha1.ProjectMember
		given   func(t *testing.T, g *rig)
		want    string // where the task of issue 13 stands
	}{
		"nothing comes before it": {[]v1alpha1.ProjectMember{member(13)}, nil, runs},
		"the project was stopped": {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) { g.project(t, stopped) }, stop},
		"no record names its Start, after a rebuild": {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) {
			g.project(t, func(pr *v1alpha1.Project) { pr.Status.Record = nil })
		}, stop},
		"the project is gone": {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) {
			if err := g.c.Delete(t.Context(), started()); err != nil {
				t.Fatal(err)
			}
		}, stop},
		"projects are off": {[]v1alpha1.ProjectMember{member(13)}, func(_ *testing.T, g *rig) { g.r.Cfg.Current().Projects.Label = "" }, stop},
		"paused":           {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) { g.project(t, pause) }, paused},
		"its umbrella issue is closed": {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) {
			g.project(t, func(pr *v1alpha1.Project) { pr.Status.State = v1alpha1.ProjectClosed })
		}, paused},
		"paused, and an issue comes first": {[]v1alpha1.ProjectMember{member(12), member(13, after(12))}, func(t *testing.T, g *rig) { g.project(t, pause) }, paused},
		"two issues wait for each other":   {[]v1alpha1.ProjectMember{member(12, after(13)), member(13, after(12))}, nil, waiting + "#12 circle"},
		"an issue waits for itself":        {[]v1alpha1.ProjectMember{member(13, after(13))}, nil, waiting + "#13 circle"},
		"an issue Maku can't see": {[]v1alpha1.ProjectMember{{Repository: home, Issue: 13, State: v1alpha1.ProjectOpen, HiddenBlockers: 1}}, nil,
			waiting + "hidden"},
		"an open issue comes first":  {[]v1alpha1.ProjectMember{member(12), member(13, after(12))}, nil, waiting + "#12 open"},
		"done since the last mirror": {[]v1alpha1.ProjectMember{member(12), member(13, after(12))}, func(_ *testing.T, g *rig) { done(g, 12) }, runs},
		"dropped since":              {[]v1alpha1.ProjectMember{member(12), member(13, after(12))}, func(_ *testing.T, g *rig) { g.f.DeleteIssue(12) }, "Escalated dependency_dropped: #12 missing"},
		"done, and a person reverted": {[]v1alpha1.ProjectMember{member(13, v1alpha1.ProjectBlocker{Repository: home, Issue: 12, Work: v1alpha1.WorkDone})}, func(_ *testing.T, g *rig) {
			done(g, 12)
			g.f.SetLinkedPRs(12, forge.LinkedPR{Repository: home, Number: 90, State: "merged", MergedAt: now.Add(-30 * time.Minute)})
			g.f.SetReverts(evidence.Revert{Number: 91, State: "MERGED", MergedAt: now.Add(-time.Minute), Body: "Reverts " + home + "#90"})
		}, waiting + "#12 reverted"},
		"an issue in another repository comes first": {[]v1alpha1.ProjectMember{member(13, elsewhere(""))}, nil, waiting + "acme/web#7 open"},
		"that one is done, the project says":         {[]v1alpha1.ProjectMember{member(13, elsewhere(v1alpha1.WorkDone))}, nil, runs},
		"that one is done, and no version has it":    {[]v1alpha1.ProjectMember{member(13, released(v1alpha1.ReleaseWaiting, ""))}, nil, waiting + "acme/web#7 release"},
		"a version has it, and a check failed":       {[]v1alpha1.ProjectMember{member(13, released(v1alpha1.ReleaseFailed, "v1"))}, nil, waiting + "acme/web#7 release"},
		"a version that has it counts":               {[]v1alpha1.ProjectMember{member(13, released(v1alpha1.ReleaseDone, "v1"))}, nil, runs},
		"that one was reverted":                      {[]v1alpha1.ProjectMember{member(13, elsewhere(v1alpha1.WorkReverted))}, nil, waiting + "acme/web#7 reverted"},
		"that one was dropped":                       {[]v1alpha1.ProjectMember{member(13, elsewhere(v1alpha1.WorkDropped))}, nil, "Escalated dependency_dropped: acme/web#7 dropped"},
		"its own text names an issue too": {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) {
			g.f.SetIssue(forge.Issue{Number: 11, State: "OPEN"})
			g.change(t, projectTask(13), func(tk *v1alpha1.Task) { tk.Spec.DependsOn = []int32{11} })
		}, waiting + "#11 open"},
		"stopped while it asks about a dropped one": {[]v1alpha1.ProjectMember{member(12), member(13, after(12))}, func(t *testing.T, g *rig) {
			g.f.DeleteIssue(12)
			if got := g.reconcile(t, projectTask(13), 3); got.Status.Phase != v1alpha1.PhaseEscalated {
				t.Fatalf("%s", stands(got))
			}
			g.project(t, stopped)
		}, stop},
		"its issue left the project since": {[]v1alpha1.ProjectMember{member(12), member(13, after(12))}, func(t *testing.T, g *rig) {
			g.project(t, func(pr *v1alpha1.Project) { pr.Status.Members = pr.Status.Members[:1] })
		}, runs},
		"the last mirror could not be read": {[]v1alpha1.ProjectMember{member(13)}, func(t *testing.T, g *rig) {
			g.project(t, func(pr *v1alpha1.Project) { pr.Status.Conditions[0].Status = metav1.ConditionFalse })
		}, "Triaged"},
	} {
		t.Run(name, func(t *testing.T) {
			g := projectRig(t, started(tc.members...))
			if tc.given != nil {
				tc.given(t, g)
			}
			got := g.reconcile(t, projectTask(13), 4)
			if stands(got) != tc.want || (len(g.runs.specs) > 0) != (tc.want == runs) {
				t.Fatalf("%s, %d runs: want %s", stands(got), len(g.runs.specs), tc.want)
			}
		})
	}
}

// Whatever a task came after is at hand once it starts: what Maku merged in its repository, with the commit, and what
// the project says of another one.
func TestWhatAProjectsTaskCameAfter(t *testing.T) {
	g := projectRig(t, started(member(12), member(13, after(12), elsewhere(v1alpha1.WorkDone))))
	merged := metav1.NewTime(now.Add(-time.Minute))
	first := g.reconcile(t, projectTask(12), 0)
	first.Status.Phase = v1alpha1.PhaseDone
	first.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 90, MergeCommitSHA: "abc123", MergedAt: &merged}
	if err := g.c.Status().Update(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	got, err := g.r.blockers(t.Context(), g.reconcile(t, projectTask(13), 0))
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if b := got[0]; b.Repository != home || b.Number != 12 || b.Why != "" || b.Pull != 90 || b.Commit != "abc123" || !b.At.Equal(merged.Time) {
		t.Errorf("%+v", b)
	}
	if b := got[1]; b.Repository != "acme/web" || b.Number != 7 || b.Why != "" {
		t.Errorf("%+v", b)
	}
}

// change edits a stored task's spec, or its annotations.
func (g *rig) change(t *testing.T, name string, edit func(tk *v1alpha1.Task)) {
	t.Helper()
	tk := g.reconcile(t, name, 0)
	edit(tk)
	if err := g.c.Update(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
}

// A maintainer may start an issue of a project before what comes first is done. Nothing starts past a pause.
func TestAProjectsIssueIsStartedAnyway(t *testing.T) {
	for without, m := range map[string]v1alpha1.ProjectMember{
		"#12": member(13, after(12)), "#14": member(13, after(14)), "an issue in another repository": member(13, elsewhere("")),
		"a release of another repository": member(13, released(v1alpha1.ReleaseUnseen, "")),
		"an issue Maku can't see":         {Repository: home, Issue: 13, State: v1alpha1.ProjectOpen, HiddenBlockers: 1},
	} {
		t.Run(without, func(t *testing.T) {
			g := projectRig(t, started(member(12), m, member(14, after(13))))
			if got := g.reconcile(t, projectTask(13), 3); !got.Waits() {
				t.Fatalf("%s: a retry must start it", stands(got))
			}
			g.project(t, pause)
			g.reconcile(t, projectTask(13), 1)
			g.f.SetComments(13, retryBy(77, "Smana", 0))
			if got := g.reconcile(t, projectTask(13), 2); got.Status.Phase != v1alpha1.PhaseTriaged || got.Status.StartAnyway {
				t.Fatalf("%s, while the project is paused", stands(got))
			}
			g.project(t, resume)
			if got := g.reconcile(t, projectTask(13), 3); got.Status.Phase != v1alpha1.PhaseImplementing || !got.Status.StartAnyway {
				t.Fatalf("%s", stands(got))
			}
			want := "any other issue"
			if strings.HasPrefix(without, "#") { // a room names it
				want = without + " or any other issue"
			}
			if said := strings.Join(eventCommentBodies(g.f, 13), "\n"); !strings.Contains(said, "starts without waiting for "+want+", as @Smana asked.") {
				t.Fatalf("%s", said)
			}
		})
	}
}

// A pause and a stop also reach a task that waits for a slot. Resumed, it runs.
func TestAPauseReachesTheQueue(t *testing.T) {
	g := projectRig(t, started(member(13)))
	g.r.Cfg.Current().Caps.ConcurrentRuns = 0
	if got := g.reconcile(t, projectTask(13), 3); stands(got) != "Queued waiting_run_slot" {
		t.Fatalf("%s", stands(got))
	}
	g.project(t, pause)
	if got := g.reconcile(t, projectTask(13), 1); stands(got) != "Triaged waiting_project_paused" {
		t.Fatalf("%s", stands(got))
	}
	g.r.Cfg.Current().Caps.ConcurrentRuns = 1
	g.project(t, resume)
	if got := g.reconcile(t, projectTask(13), 2); got.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("resumed: %s", stands(got))
	}

	g = projectRig(t, started(member(13)))
	g.r.Cfg.Current().Caps.ConcurrentRuns = 0
	g.reconcile(t, projectTask(13), 3)
	g.project(t, stopped)
	if got := g.reconcile(t, projectTask(13), 1); stands(got) != "Stopped project_stopped" {
		t.Fatalf("%s", stands(got))
	}
}

// Running work goes on during a pause, its reviews and fixes included. Running an issue again is a start: it waits,
// and its pull request may merge meanwhile.
func TestWhatAPauseHolds(t *testing.T) {
	ran := func(t *testing.T, phase, reason, next string) *rig {
		t.Helper()
		g := projectRig(t, started(member(13)))
		tk := g.reconcile(t, projectTask(13), 3)
		tk.Status.Runs[0].Phase = "Succeeded"
		tk.Status.Phase, tk.Status.Reason, tk.Status.NextTrigger = phase, reason, next
		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 101, URL: "https://github.com/" + home + "/pull/101"}
		if err := g.c.Status().Update(t.Context(), tk); err != nil {
			t.Fatal(err)
		}
		g.runs.set(tk.Status.Runs[0].ID, "Succeeded")
		g.f.SetPR(forge.PR{Number: 101, State: "OPEN", HeadRef: "agent/" + tk.Name})
		g.project(t, pause)
		return g
	}
	for _, next := range []string{"review", "human", "resume"} {
		g := ran(t, v1alpha1.PhaseQueued, "", next)
		if got := g.reconcile(t, projectTask(13), 1); got.Status.Phase == v1alpha1.PhaseTriaged || len(got.Status.Runs) != 2 {
			t.Errorf("%s: %s, %d runs: want the next one", next, stands(got), len(got.Status.Runs))
		}
	}

	again := func(t *testing.T) *rig {
		g := ran(t, v1alpha1.PhaseEscalated, "stalled", "")
		g.f.SetComments(13, retryBy(77, "Smana", 0))
		if got := g.reconcile(t, projectTask(13), 2); stands(got) != "Triaged waiting_project_paused" || len(got.Status.Runs) != 1 {
			t.Fatalf("a retry: %s, %d runs", stands(got), len(got.Status.Runs))
		}
		return g
	}
	g := again(t)
	g.project(t, resume)
	if got := g.reconcile(t, projectTask(13), 2); got.Status.Phase != v1alpha1.PhaseImplementing || len(got.Status.Runs) != 2 {
		t.Fatalf("resumed: %s, %d runs", stands(got), len(got.Status.Runs))
	}
	g = again(t)
	g.f.SetPR(forge.PR{Number: 101, State: "MERGED", MergedAt: now, HeadRef: "agent/" + projectTask(13)})
	if got := g.reconcile(t, projectTask(13), 1); stands(got) != "Done merged" {
		t.Fatalf("merged meanwhile: %s", stands(got))
	}
}

// Whoever reads a room may not be able to read the other repository: neither the room nor the issue names the one
// that comes first there. The project's page does, to whoever may.
func TestAnIssueOfAnotherRepositoryIsNotNamed(t *testing.T) {
	g := projectRig(t, started(member(13, elsewhere(""))))
	got := g.reconcile(t, projectTask(13), 3)
	if f := g.log.facts[got.Status.Facts.Seq]; f.WaitsFor == nil || *f.WaitsFor != (envelope.WaitsForFact{Elsewhere: true, Why: envelope.WaitOpen}) {
		t.Fatalf("the room reads %+v", f.WaitsFor)
	}
	g.project(t, func(pr *v1alpha1.Project) { pr.Status.Members[0].BlockedBy[0] = released(v1alpha1.ReleaseFailed, "v1") })
	got = g.reconcile(t, projectTask(13), 1)
	if f := g.log.facts[got.Status.Facts.Seq]; f.WaitsFor == nil || *f.WaitsFor != (envelope.WaitsForFact{Elsewhere: true, Why: envelope.WaitRelease}) {
		t.Fatalf("once it is done and its release is not, the room reads %+v", f.WaitsFor)
	}
	g.project(t, func(pr *v1alpha1.Project) { pr.Status.Members[0].BlockedBy[0] = elsewhere(v1alpha1.WorkDropped) })
	g.reconcile(t, projectTask(13), 2)
	said := eventCommentBodies(g.f, 13)
	if len(said) != 1 || !strings.HasPrefix(said[0], "An issue in another repository was dropped. ") || strings.Contains(said[0], "acme") || strings.Contains(said[0], "#7") {
		t.Fatalf("%q", said)
	}
}

// Dropping what asks about a lost issue takes what waits behind it along, by the project's links and across its
// repositories.
func TestDropAllFollowsTheProjectsLinks(t *testing.T) {
	web := v1alpha1.ProjectMember{Repository: "acme/web", Issue: 14, State: v1alpha1.ProjectOpen, BlockedBy: []v1alpha1.ProjectBlocker{after(13)}}
	g := projectRig(t, started(member(12), member(13, after(12)), web, member(15, v1alpha1.ProjectBlocker{Repository: "acme/web", Issue: 14}), member(16)))
	g.change(t, projectTask(14), func(tk *v1alpha1.Task) { tk.Spec.Repository = "acme/web" })
	g.f.DeleteIssue(12)
	got := g.reconcile(t, projectTask(13), 3)
	if stands(got) != "Escalated dependency_dropped: #12 missing" || got.Status.WaitsFor.Behind != 2 {
		t.Fatalf("%s, %d behind: want 14 and 15", stands(got), got.Status.WaitsFor.Behind)
	}
	g.change(t, projectTask(13), func(tk *v1alpha1.Task) { tk.Annotations = map[string]string{v1alpha1.AnnotationStop: "discard"} })
	g.reconcile(t, projectTask(13), 1)
	var asked []string
	for _, n := range []int32{12, 14, 15, 16} {
		if g.reconcile(t, projectTask(n), 0).Annotations[v1alpha1.AnnotationStop] == "discard" {
			asked = append(asked, fmt.Sprint(n))
		}
	}
	if !slices.Equal(asked, []string{"14", "15"}) {
		t.Fatalf("dropped with it: %v", asked)
	}
}
