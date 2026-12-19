// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/taskid"
)

const ns = "agent-system"

// recorder is the poller's metrics, as a test reads them.
type recorder struct {
	results      map[string]int
	open, closed int
	passes       int
}

func (r *recorder) Projects(_ context.Context, open, closed int) {
	r.open, r.closed = open, closed
	r.passes++
}
func (r *recorder) ProjectSync(_ context.Context, result string) { r.results[result]++ }

// rig is a poller over one fake GitHub per repository and a fake cluster.
type rig struct {
	t       *testing.T
	p       *Poller
	c       client.Client
	gh      map[string]*forgetest.Fake
	unowned map[string]bool
	now     time.Time
	m       *recorder
}

func newRig(t *testing.T, repos []string, objs ...client.Object) *rig {
	t.Helper()
	s := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, gh: map[string]*forgetest.Fake{}, unowned: map[string]bool{}, now: t0, m: &recorder{results: map[string]int{}},
		c: fake.NewClientBuilder().WithScheme(s).WithStatusSubresource(&v1alpha1.Project{}).WithObjects(objs...).Build()}
	for _, repo := range repos {
		r.gh[repo] = forgetest.NewFake()
	}
	r.p = &Poller{
		Cfg:          &config.Config{Projects: config.Projects{Label: projectLabel}},
		Repositories: func() []string { return repos },
		Forges: func(repo string) (Forge, bool) {
			f, ok := r.gh[repo]
			if !ok {
				return nil, false
			}
			return f, true
		},
		Owned: func(repo string) bool { return !r.unowned[repo] },
		Tasks: r.c, Projects: r.c, Namespace: ns, Now: func() time.Time { return r.now }, Metrics: r.m,
		Log: slog.New(slog.DiscardHandler),
	}
	return r
}

func (r *rig) poll() {
	r.t.Helper()
	if err := r.p.Poll(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
}

// after moves the clock and polls.
func (r *rig) after(d time.Duration) {
	r.t.Helper()
	r.now = r.now.Add(d)
	r.poll()
}

func id(repo string, issue int) string { return taskid.Name(taskid.ProjectKey(repo, issue)) }

// project reads the Project of repo#issue; nil when there is none.
func (r *rig) project(repo string, issue int) *v1alpha1.Project {
	r.t.Helper()
	var p v1alpha1.Project
	err := r.c.Get(r.t.Context(), client.ObjectKey{Namespace: ns, Name: id(repo, issue)}, &p)
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		r.t.Fatal(err)
	}
	return &p
}

func (r *rig) must(repo string, issue int) *v1alpha1.Project {
	r.t.Helper()
	p := r.project(repo, issue)
	if p == nil {
		r.t.Fatalf("no Project for %s#%d", repo, issue)
	}
	return p
}

func (r *rig) synced(p *v1alpha1.Project) metav1.Condition {
	r.t.Helper()
	c := meta.FindStatusCondition(p.Status.Conditions, v1alpha1.ConditionProjectSynced)
	if c == nil {
		r.t.Fatalf("%s has no Synced condition", p.Name)
	}
	return *c
}

func umbrellaItem(repo string, n int, title string) forge.Item {
	return forge.Item{Number: n, Title: title, URL: fmt.Sprintf("https://github.com/%s/issues/%d", repo, n)}
}

// sso is the rig most tests start from: acme/platform#412 is an umbrella over one issue of its
// own repository, one of acme/web and one of a repository this factory does not serve.
func sso(t *testing.T, objs ...client.Object) *rig {
	t.Helper()
	r := newRig(t, []string{"acme/platform", "acme/web"}, objs...)
	r.gh["acme/platform"].SetLabeled(projectLabel, umbrellaItem("acme/platform", 412, "SSO for tenants"))
	r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 413, 0), sub("acme/web", 7, 0), sub("acme/secret", 9, 0))
	return r
}

func existing(repo string, issue int, st v1alpha1.ProjectStatus) *v1alpha1.Project {
	return &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: id(repo, issue), Namespace: ns},
		Spec: v1alpha1.ProjectSpec{Repository: repo, Issue: int32(issue)}, Status: st}
}

func TestPollReadsNothingWhenProjectsAreOff(t *testing.T) {
	p := &Poller{
		Cfg:          &config.Config{},
		Repositories: func() []string { t.Fatal("the repositories were read"); return nil },
		Forges:       func(string) (Forge, bool) { t.Fatal("a forge was read"); return nil, false },
	}
	if err := p.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !p.NeedLeaderElection() {
		t.Fatal("the poller is the leader's")
	}
}

func TestPollMirrorsAnUmbrella(t *testing.T) {
	done := task("aaaaaaa2", "acme/platform", 413, 0, phase(v1alpha1.PhaseDone), cost(1200), pull(431))
	r := sso(t, &done)
	r.gh["acme/web"].SetLinkedPRs(7, forge.LinkedPR{Repository: "acme/web", Number: 12, State: "open", URL: "https://github.com/acme/web/pull/12"})
	r.poll()

	p := r.must("acme/platform", 412)
	if p.Name != "zrhrt6hq" || p.Spec.Repository != "acme/platform" || p.Spec.Issue != 412 {
		t.Fatalf("project = %s %+v", p.Name, p.Spec)
	}
	st := p.Status
	if st.Title != "SSO for tenants" || st.URL != "https://github.com/acme/platform/issues/412" || st.State != v1alpha1.ProjectOpen || st.ClosedAt != nil {
		t.Errorf("umbrella = %+v", st)
	}
	if fmt.Sprint(issues(st.Members)) != "[acme/platform#413 acme/web#7]" || st.Unserved != 1 || st.Truncated != 0 {
		t.Fatalf("members = %v, unserved %d, truncated %d", issues(st.Members), st.Unserved, st.Truncated)
	}
	first := st.Members[0]
	if len(first.Tasks) != 1 || first.Tasks[0] != (v1alpha1.ProjectTask{Name: "aaaaaaa2", CostMicroUSD: 1200, Ended: true}) {
		t.Errorf("tasks = %+v", first.Tasks)
	}
	if len(first.PullRequests) != 1 || first.PullRequests[0] != (v1alpha1.ProjectPullRequest{Repository: "acme/platform", Number: 431, State: "merged", URL: "https://github.com/acme/platform/pull/431"}) {
		t.Errorf("a member with a task shows its pull request: %+v", first.PullRequests)
	}
	second := st.Members[1]
	if len(second.Tasks) != 0 || len(second.PullRequests) != 1 || second.PullRequests[0].Number != 12 || second.PullRequests[0].State != "open" {
		t.Errorf("a member without a task shows GitHub's linked pull requests: %+v", second)
	}
	if slices.Contains(r.gh["acme/platform"].Calls(), "linked-prs 413") {
		t.Error("a member with a task costs no linked pull request read")
	}
	if c := r.synced(p); c.Status != metav1.ConditionTrue || c.Reason != v1alpha1.ReasonProjectSynced {
		t.Errorf("condition = %+v", c)
	}
	if st.ObservedAt == nil || !st.ObservedAt.Time.Equal(t0) {
		t.Errorf("observedAt = %v", st.ObservedAt)
	}
	if r.m.results[resultOK] != 1 || len(r.m.results) != 1 || r.m.open != 1 || r.m.closed != 0 {
		t.Errorf("metrics = %+v", r.m)
	}
}

func TestPollLeavesOtherFactoriesAndPullRequestsAlone(t *testing.T) {
	r := sso(t)
	r.unowned["acme/web"] = true
	r.gh["acme/web"].SetLabeled(projectLabel, umbrellaItem("acme/web", 5, "Another factory's"))
	r.gh["acme/platform"].SetLabeled(projectLabel, umbrellaItem("acme/platform", 412, "SSO for tenants"),
		forge.Item{Number: 430, PullRequest: true, Title: "A labelled pull request"})
	r.poll()

	if r.project("acme/web", 5) != nil || r.project("acme/platform", 430) != nil {
		t.Fatal("a repository another factory owns, or a pull request, became a project")
	}
	// A member in a repository this factory does not own is not stored either.
	if st := r.must("acme/platform", 412).Status; fmt.Sprint(issues(st.Members)) != "[acme/platform#413]" || st.Unserved != 2 {
		t.Fatalf("members = %v, unserved %d", issues(st.Members), st.Unserved)
	}
	if len(r.gh["acme/web"].Calls()) != 0 {
		t.Fatalf("an unowned repository was read: %q", r.gh["acme/web"].Calls())
	}
}

func TestPollWritesOnlyWhenTheMirrorChanged(t *testing.T) {
	r := sso(t)
	r.poll()
	first := r.must("acme/platform", 412)

	r.after(time.Minute)
	if got := r.must("acme/platform", 412); got.ResourceVersion != first.ResourceVersion {
		t.Fatal("an unchanged project was written on the next pass")
	}
	r.after(time.Minute)
	beat := r.must("acme/platform", 412)
	if beat.ResourceVersion == first.ResourceVersion || !beat.Status.ObservedAt.Time.Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("the second pass refreshes observedAt: %v", beat.Status.ObservedAt)
	}
	renamed := sub("acme/platform", 413, 0)
	renamed.Title = "Add the claim to the token"
	r.gh["acme/platform"].SetSubIssues(412, renamed, sub("acme/web", 7, 0), sub("acme/secret", 9, 0))
	r.after(time.Minute)
	if got := r.must("acme/platform", 412); got.ResourceVersion == beat.ResourceVersion || got.Status.Members[0].Title != "Add the claim to the token" {
		t.Fatalf("a changed member is written at once: %+v", got.Status.Members[0])
	}
}

func TestPollRetires(t *testing.T) {
	gone := func(r *rig) {
		r.t.Helper()
		if r.project("acme/platform", 412) != nil {
			r.t.Fatal("the Project is still there")
		}
	}
	for name, tc := range map[string]struct {
		change func(r *rig)
		check  func(r *rig)
	}{
		"a closed umbrella closes the project at GitHub's time, with a last mirror": {
			change: func(r *rig) {
				r.gh["acme/platform"].SetLabeled(projectLabel)
				r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "CLOSED", ClosedAt: t0.Add(30 * time.Second)})
				done := sub("acme/platform", 413, 0)
				done.State = "closed"
				r.gh["acme/platform"].SetSubIssues(412, done)
			},
			check: func(r *rig) {
				st := r.must("acme/platform", 412).Status
				if st.State != v1alpha1.ProjectClosed || st.ClosedAt == nil || !st.ClosedAt.Time.Equal(t0.Add(30*time.Second)) {
					r.t.Fatalf("state %q, closedAt %v", st.State, st.ClosedAt)
				}
				if st.Title != "SSO for tenants" || len(st.Members) != 1 || st.Members[0].State != v1alpha1.ProjectClosed {
					r.t.Fatalf("the last mirror = %+v", st)
				}
				if r.m.open != 0 || r.m.closed != 1 {
					r.t.Fatalf("gauge = %d open, %d closed", r.m.open, r.m.closed)
				}
			},
		},
		"an open umbrella that lost its label is deleted at once": {
			change: func(r *rig) {
				r.gh["acme/platform"].SetLabeled(projectLabel)
				r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "OPEN"})
			},
			check: gone,
		},
		"a deleted umbrella is deleted": {
			change: func(r *rig) {
				r.gh["acme/platform"].SetLabeled(projectLabel)
				r.gh["acme/platform"].DeleteIssue(412)
			},
			check: gone,
		},
		"a failed listing retires nothing": {
			change: func(r *rig) { r.gh["acme/platform"].FailLabeled(errors.New("github is down")) },
			check: func(r *rig) {
				p := r.must("acme/platform", 412)
				if c := r.synced(p); c.Status != metav1.ConditionFalse || c.Reason != v1alpha1.ReasonProjectGitHubUnavailable {
					r.t.Fatalf("condition = %+v", c)
				}
				if len(p.Status.Members) != 2 || r.m.results[resultError] != 1 {
					r.t.Fatalf("members %d, results %+v", len(p.Status.Members), r.m.results)
				}
			},
		},
		"a repository this factory stopped owning keeps its project and says so": {
			change: func(r *rig) { r.unowned["acme/platform"] = true },
			check: func(r *rig) {
				p := r.must("acme/platform", 412)
				if c := r.synced(p); c.Status != metav1.ConditionFalse || c.Reason != v1alpha1.ReasonProjectUnserved {
					r.t.Fatalf("condition = %+v", c)
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := sso(t)
			r.poll()
			r.must("acme/platform", 412)
			tc.change(r)
			r.after(time.Minute)
			tc.check(r)
		})
	}
}

func TestPollKeepsAClosedProjectThirtyDaysThenRevivesOrDeletes(t *testing.T) {
	closedAt := metav1.NewTime(t0)
	closed := v1alpha1.ProjectStatus{Title: "SSO for tenants", State: v1alpha1.ProjectClosed, ClosedAt: &closedAt,
		Members: []v1alpha1.ProjectMember{member("acme/platform", 413)}}

	t.Run("kept, unread, until 30 days after it closed", func(t *testing.T) {
		r := newRig(t, []string{"acme/platform"}, existing("acme/platform", 412, closed))
		r.after(ClosedRetention - time.Second)
		if p := r.must("acme/platform", 412); len(p.Status.Members) != 1 || r.m.closed != 1 {
			t.Fatalf("a closed project is frozen: %+v", p.Status)
		}
		if calls := r.gh["acme/platform"].Calls(); len(calls) != 0 {
			t.Fatalf("a closed project costs no read: %q", calls)
		}
		r.after(time.Second)
		if r.project("acme/platform", 412) != nil || r.m.closed != 0 {
			t.Fatal("a project closed 30 days ago is deleted")
		}
	})
	t.Run("revived when its umbrella is open and labelled again", func(t *testing.T) {
		r := newRig(t, []string{"acme/platform"}, existing("acme/platform", 412, closed))
		r.gh["acme/platform"].SetLabeled(projectLabel, umbrellaItem("acme/platform", 412, "SSO for tenants, again"))
		r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 414, 0))
		r.after(time.Hour)
		st := r.must("acme/platform", 412).Status
		if st.State != v1alpha1.ProjectOpen || st.ClosedAt != nil || st.Title != "SSO for tenants, again" || fmt.Sprint(issues(st.Members)) != "[acme/platform#414]" {
			t.Fatalf("status = %+v", st)
		}
	})
}

// Past 20 open projects, the lowest numbers of the first repositories win; the rest are counted
// and not mirrored, and one already mirrored keeps its last mirror.
func TestPollBoundsOpenProjects(t *testing.T) {
	displaced := existing("acme/web", 8, v1alpha1.ProjectStatus{Title: "Mirrored before the others", State: v1alpha1.ProjectOpen})
	r := newRig(t, []string{"acme/web", "acme/platform"}, displaced)
	var platform, web []forge.Item
	for n := 30; n >= 16; n-- { // 15, listed newest first as GitHub does
		platform = append(platform, umbrellaItem("acme/platform", n, "p"))
	}
	for n := 8; n >= 1; n-- { // 8
		web = append(web, umbrellaItem("acme/web", n, "w"))
	}
	r.gh["acme/platform"].SetLabeled(projectLabel, platform...)
	r.gh["acme/web"].SetLabeled(projectLabel, web...)
	r.poll()

	var all v1alpha1.ProjectList
	if err := r.c.List(t.Context(), &all, client.InNamespace(ns)); err != nil {
		t.Fatal(err)
	}
	if len(all.Items) != MaxOpenProjects+1 {
		t.Fatalf("%d projects, want the %d mirrored and the one already there", len(all.Items), MaxOpenProjects)
	}
	for _, kept := range []struct {
		repo  string
		issue int
	}{{"acme/platform", 16}, {"acme/platform", 30}, {"acme/web", 1}, {"acme/web", 5}} {
		r.must(kept.repo, kept.issue)
	}
	if r.project("acme/web", 6) != nil || r.project("acme/web", 7) != nil {
		t.Fatal("a project past the bound was mirrored")
	}
	if c := r.synced(r.must("acme/web", 8)); c.Status != metav1.ConditionFalse || c.Reason != v1alpha1.ReasonProjectOverLimit {
		t.Fatalf("a displaced project says so: %+v", c)
	}
	if r.m.results[resultRefused] != 3 || r.m.results[resultOK] != MaxOpenProjects || r.m.open != MaxOpenProjects+1 {
		t.Fatalf("metrics = %+v", r.m)
	}
}

func TestPollKeepsTheLastMirrorWhenGitHubFails(t *testing.T) {
	r := sso(t)
	r.poll()
	r.gh["acme/platform"].FailSubIssueLists(errors.New("boom: the text of a private issue"))
	r.after(time.Minute)

	p := r.must("acme/platform", 412)
	c := r.synced(p)
	if c.Status != metav1.ConditionFalse || c.Reason != v1alpha1.ReasonProjectGitHubUnavailable || strings.Contains(c.Message, "boom") {
		t.Fatalf("condition = %+v", c)
	}
	if len(p.Status.Members) != 2 || !p.Status.ObservedAt.Time.Equal(t0) || p.Status.State != v1alpha1.ProjectOpen {
		t.Fatalf("the last mirror and its age stay: %+v", p.Status)
	}
	if r.m.results[resultError] != 1 || r.m.open != 1 {
		t.Fatalf("metrics = %+v", r.m)
	}

	r.gh["acme/platform"].FailSubIssueLists(nil)
	r.after(time.Minute)
	p = r.must("acme/platform", 412)
	if c := r.synced(p); c.Status != metav1.ConditionTrue || !p.Status.ObservedAt.Time.Equal(r.now) {
		t.Fatalf("a pass that reads GitHub again heals it: %+v, %v", c, p.Status.ObservedAt)
	}
}

// GitHub allows a longer title than the CRD stores (maxLength 256, counted in characters): the
// umbrella's and a member's are cut before the write, so the API server never refuses a status
// for a title's length.
func TestPollTruncatesTitlesToTheCRDBound(t *testing.T) {
	long := strings.Repeat("é", 300)
	r := newRig(t, []string{"acme/platform"})
	r.gh["acme/platform"].SetLabeled(projectLabel, umbrellaItem("acme/platform", 412, long))
	m := sub("acme/platform", 413, 0)
	m.Title = long
	r.gh["acme/platform"].SetSubIssues(412, m)
	r.poll()

	st := r.must("acme/platform", 412).Status
	if n := utf8.RuneCountInString(st.Title); n != 256 {
		t.Errorf("the umbrella's title has %d characters, want 256", n)
	}
	if n := utf8.RuneCountInString(st.Members[0].Title); n != 256 {
		t.Errorf("a member's title has %d characters, want 256", n)
	}
}

func TestPollTruncatesPastAHundredMembers(t *testing.T) {
	r := newRig(t, []string{"acme/platform"})
	r.gh["acme/platform"].SetLabeled(projectLabel, umbrellaItem("acme/platform", 5000, "A very large umbrella"))
	var subs []forge.SubIssue
	for n := 1; n <= MaxMembers+3; n++ {
		s := sub("acme/platform", n, 0)
		s.State = "closed" // a closed member's linked pull requests are read once
		subs = append(subs, s)
	}
	r.gh["acme/platform"].SetSubIssues(5000, subs...)
	r.poll()
	st := r.must("acme/platform", 5000).Status
	if len(st.Members) != MaxMembers || st.Truncated != 3 || r.m.results[resultTruncated] != 1 {
		t.Fatalf("%d members, %d truncated, %+v", len(st.Members), st.Truncated, r.m.results)
	}
	// One pass reads a bounded number of members' pull requests; the next passes read the rest.
	if n := linkedReads(r.gh["acme/platform"]); n != maxReadsPerPass {
		t.Fatalf("%d linked pull request reads in one pass, want %d", n, maxReadsPerPass)
	}
	r.after(time.Minute)
	if n := linkedReads(r.gh["acme/platform"]); n != MaxMembers {
		t.Fatalf("%d linked pull request reads after two passes, want %d", n, MaxMembers)
	}
}

func linkedReads(f *forgetest.Fake) int {
	n := 0
	for _, c := range f.Calls() {
		if strings.HasPrefix(c, "linked-prs ") {
			n++
		}
	}
	return n
}

// A member no task works on: its linked pull requests are read when it changed and, while it is
// open, every ten minutes; a failed read keeps the last ones.
func TestPollReadsLinkedPullRequestsOnChangeAndAtTheFloor(t *testing.T) {
	r := newRig(t, []string{"acme/platform"})
	f := r.gh["acme/platform"]
	f.SetLabeled(projectLabel, umbrellaItem("acme/platform", 412, "SSO for tenants"))
	m := sub("acme/platform", 413, 0)
	m.UpdatedAt = t0
	f.SetSubIssues(412, m)
	f.SetLinkedPRs(413, forge.LinkedPR{Repository: "acme/platform", Number: 431, State: "open"})
	prs := func() string {
		var out []string
		for _, pr := range r.must("acme/platform", 412).Status.Members[0].PullRequests {
			out = append(out, fmt.Sprintf("%d %s", pr.Number, pr.State))
		}
		return strings.Join(out, ", ")
	}
	steps := []struct {
		name   string
		change func()
		after  time.Duration
		reads  int
		prs    string
	}{
		{"the first pass reads", func() {}, 0, 1, "431 open"},
		{"an unchanged member is not read again", func() {}, time.Minute, 1, "431 open"},
		{"a changed member is read", func() {
			m.UpdatedAt = t0.Add(90 * time.Second)
			f.SetSubIssues(412, m)
			f.SetLinkedPRs(413, forge.LinkedPR{Repository: "acme/platform", Number: 431, State: "merged"})
		}, time.Minute, 2, "431 merged"},
		{"an open member is read again ten minutes later", func() {}, LinkedPRFloor, 3, "431 merged"},
		{"a failed read keeps the last ones", func() { f.FailLinkedPRs(errors.New("github is down")) }, LinkedPRFloor, 4, "431 merged"},
		{"and is not retried before the floor", func() {}, time.Minute, 4, "431 merged"},
		{"a closed member is read when it changes", func() {
			f.FailLinkedPRs(nil)
			m.State, m.UpdatedAt = "closed", t0.Add(time.Hour)
			f.SetSubIssues(412, m)
		}, time.Minute, 5, "431 merged"},
		{"and never again while it stays as it is", func() {}, 3 * LinkedPRFloor, 5, "431 merged"},
	}
	for _, s := range steps {
		s.change()
		r.after(s.after)
		if got := linkedReads(f); got != s.reads || prs() != s.prs {
			t.Fatalf("%s: %d reads, pull requests %q; want %d, %q", s.name, got, prs(), s.reads, s.prs)
		}
	}
}

// A coordination parent's children are not sub-issues on GitHub: they join the project through
// their parent task, each read once and then every ten minutes at most.
func TestPollAddsCoordinationChildren(t *testing.T) {
	parent := task("ppppppp2", "acme/platform", 413, 0, func(t *v1alpha1.Task) { t.Spec.Kind = v1alpha1.TaskKindCoordination })
	child := task("ccccccc2", "acme/web", 21, 5, cost(700), func(t *v1alpha1.Task) {
		t.Spec.CoordinationParent = &v1alpha1.CoordinationParent{Task: "ppppppp2"}
	})
	elsewhere := task("ccccccc3", "acme/secret", 4, 5, func(t *v1alpha1.Task) {
		t.Spec.CoordinationParent = &v1alpha1.CoordinationParent{Task: "ppppppp2"}
	})
	r := sso(t, &parent, &child, &elsewhere)
	r.gh["acme/web"].SetIssue(forge.Issue{Number: 21, Title: "Tenant login page", URL: "https://github.com/acme/web/issues/21", State: "OPEN"})
	r.poll()

	st := r.must("acme/platform", 412).Status
	if fmt.Sprint(issues(st.Members)) != "[acme/platform#413 acme/web#7 acme/web#21]" || st.Unserved != 2 {
		t.Fatalf("members = %v, unserved %d", issues(st.Members), st.Unserved)
	}
	got := st.Members[2]
	if got.Title != "Tenant login page" || got.State != v1alpha1.ProjectOpen || len(got.Tasks) != 1 || got.Tasks[0] != (v1alpha1.ProjectTask{Name: "ccccccc2", CostMicroUSD: 700}) {
		t.Fatalf("child = %+v", got)
	}

	r.gh["acme/web"].SetIssue(forge.Issue{Number: 21, Title: "Renamed", URL: "https://github.com/acme/web/issues/21", State: "CLOSED"})
	r.after(time.Minute)
	if got := r.must("acme/platform", 412).Status.Members[2]; got.Title != "Tenant login page" {
		t.Fatalf("a child is not read every pass: %+v", got)
	}
	r.after(LinkedPRFloor)
	if got := r.must("acme/platform", 412).Status.Members[2]; got.Title != "Renamed" || got.State != v1alpha1.ProjectClosed {
		t.Fatalf("a child is read again after ten minutes: %+v", got)
	}
}

func TestStartPollsAtOnceThenOnEveryTick(t *testing.T) {
	r := sso(t)
	ticks := make(chan time.Time)
	var period time.Duration
	r.p.Ticker = func(d time.Duration) (<-chan time.Time, func()) { period = d; return ticks, func() {} }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- r.p.Start(ctx) }()
	ticks <- time.Time{} // received once the first pass is over
	ticks <- time.Time{} // received once the second is
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if period != time.Minute || r.m.passes < 2 {
		t.Fatalf("period %v, %d passes", period, r.m.passes)
	}

	off := &Poller{Cfg: &config.Config{Poll: config.Poll{Projects: &config.Duration{}}}}
	if err := off.Start(t.Context()); err == nil {
		t.Fatal("a period that is not positive is refused")
	}
}

func TestPollerNotifiesProjectUpdatedOnlyOnVisibleChange(t *testing.T) {
	type call struct{ project, repo, state string }
	var calls []call
	var notifyErr error

	r := sso(t)
	r.p.NotifyProjectUpdated = func(_ context.Context, project, repository, state string) error {
		calls = append(calls, call{project, repository, state})
		return notifyErr
	}

	// First pass creates the Project and writes its initial status -> notifies once (open).
	r.poll()
	wantID := id("acme/platform", 412)
	if len(calls) != 1 || calls[0] != (call{wantID, "acme/platform", v1alpha1.ProjectOpen}) {
		t.Fatalf("after initial sync: calls = %+v", calls)
	}

	// Immediate second pass with no changes -> no status write, no notification.
	r.after(30 * time.Second)
	if len(calls) != 1 {
		t.Fatalf("unchanged pass notified: calls = %+v", calls)
	}

	// Heartbeat pass past 1.5*period with no visible change -> ObservedAt rewrites, NO notification!
	beforeObserved := r.must("acme/platform", 412).Status.ObservedAt.Time
	r.after(2 * time.Minute)
	afterObserved := r.must("acme/platform", 412).Status.ObservedAt.Time
	if !afterObserved.After(beforeObserved) {
		t.Fatalf("expected heartbeat ObservedAt rewrite (%v -> %v)", beforeObserved, afterObserved)
	}
	if len(calls) != 1 {
		t.Fatalf("heartbeat ObservedAt rewrite must not notify: calls = %+v", calls)
	}

	// Transient GitHub outage and recovery with no visible change -> NO notification!
	r.gh["acme/platform"].FailLabeled(errors.New("502"))
	r.after(time.Minute)
	r.gh["acme/platform"].FailLabeled(nil)
	r.after(time.Minute)
	if len(calls) != 1 {
		t.Fatalf("condition-only recovery must not notify: calls = %+v", calls)
	}

	// Member issue closes -> visible status changed -> notifies (open).
	closed413 := sub("acme/platform", 413, 0)
	closed413.State = "closed"
	r.gh["acme/platform"].SetSubIssues(412, closed413, sub("acme/web", 7, 0), sub("acme/secret", 9, 0))
	notifyErr = errors.New("broker blip") // best-effort: must not fail the sync result
	beforeErrors := r.m.results[resultError]
	r.after(time.Minute)
	if len(calls) != 2 || calls[1] != (call{wantID, "acme/platform", v1alpha1.ProjectOpen}) {
		t.Fatalf("member change did not notify: calls = %+v", calls)
	}
	if r.m.results[resultError] != beforeErrors {
		t.Fatalf("notify failure must be best-effort, not increment resultError")
	}

	// Umbrella closes -> retire syncs ProjectClosed -> notifies (closed).
	notifyErr = nil
	r.gh["acme/platform"].SetLabeled(projectLabel)
	r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "CLOSED", ClosedAt: r.now})
	r.after(time.Minute)
	if len(calls) != 3 || calls[2] != (call{wantID, "acme/platform", v1alpha1.ProjectClosed}) {
		t.Fatalf("umbrella close did not notify closed: calls = %+v", calls)
	}
}
