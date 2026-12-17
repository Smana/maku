// SPDX-License-Identifier: Apache-2.0

package project

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

var t0 = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)

// task is a Task on repo#issue, created age minutes after t0.
func task(name, repo string, issue, age int, edit ...func(*v1alpha1.Task)) v1alpha1.Task {
	t := v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "agent-system", CreationTimestamp: metav1.NewTime(t0.Add(time.Duration(age) * time.Minute))},
		Spec:       v1alpha1.TaskSpec{Source: v1alpha1.Source{Kind: "issue"}, Repository: repo, Issue: issue},
		Status:     v1alpha1.TaskStatus{Phase: v1alpha1.PhaseImplementing},
	}
	for _, e := range edit {
		e(&t)
	}
	return t
}

func phase(p string) func(*v1alpha1.Task) { return func(t *v1alpha1.Task) { t.Status.Phase = p } }
func cost(c int64) func(*v1alpha1.Task) {
	return func(t *v1alpha1.Task) { t.Status.Usage.CostMicroUSD = c }
}
func pull(n int) func(*v1alpha1.Task) {
	return func(t *v1alpha1.Task) {
		t.Status.PullRequest = &v1alpha1.PullRequestRef{Number: n, URL: fmt.Sprintf("https://github.com/%s/pull/%d", t.Spec.Repository, n)}
	}
}

// review is a review task of repo's pull request pr.
func review(name, repo string, pr, age int) v1alpha1.Task {
	return task(name, repo, 0, age, func(t *v1alpha1.Task) {
		t.Spec.Source = v1alpha1.Source{Kind: "review", Ref: fmt.Sprintf("%s#%d", repo, pr)}
	})
}

func member(repo string, issue int) v1alpha1.ProjectMember {
	return v1alpha1.ProjectMember{Repository: repo, Issue: int32(issue), State: v1alpha1.ProjectOpen}
}

func TestJoinTasks(t *testing.T) {
	m := []v1alpha1.ProjectMember{member("acme/platform", 413)}
	for name, tc := range map[string]struct {
		tasks    []v1alpha1.Task
		previous []v1alpha1.ProjectTask
		want     []v1alpha1.ProjectTask
	}{
		"newest first, ended from the terminal phase": {
			tasks: []v1alpha1.Task{
				task("aaaaaaa2", "acme/platform", 413, 0, phase(v1alpha1.PhaseDone), cost(100)),
				task("aaaaaaa3", "Acme/Platform", 413, 5, cost(50)), // GitHub compares names without case
				task("aaaaaaa4", "acme/platform", 413, 2, phase(v1alpha1.PhaseEscalated)),
			},
			want: []v1alpha1.ProjectTask{{Name: "aaaaaaa3", CostMicroUSD: 50}, {Name: "aaaaaaa4"}, {Name: "aaaaaaa2", CostMicroUSD: 100, Ended: true}},
		},
		"a fix task carries its issue, so it counts under it": {
			tasks: []v1alpha1.Task{task("aaaaaaa2", "acme/platform", 413, 0, phase(v1alpha1.PhaseDone)), task("fixfixf2", "acme/platform", 413, 9)},
			want:  []v1alpha1.ProjectTask{{Name: "fixfixf2"}, {Name: "aaaaaaa2", Ended: true}},
		},
		"a cost never drops below what was recorded": {
			tasks:    []v1alpha1.Task{task("aaaaaaa2", "acme/platform", 413, 0, cost(50))},
			previous: []v1alpha1.ProjectTask{{Name: "aaaaaaa2", CostMicroUSD: 80}},
			want:     []v1alpha1.ProjectTask{{Name: "aaaaaaa2", CostMicroUSD: 80}},
		},
		"a deleted task stays, ended, with its last cost": {
			tasks:    []v1alpha1.Task{task("aaaaaaa3", "acme/platform", 413, 5, cost(10))},
			previous: []v1alpha1.ProjectTask{{Name: "aaaaaaa3", CostMicroUSD: 10}, {Name: "aaaaaaa2", CostMicroUSD: 500}},
			want:     []v1alpha1.ProjectTask{{Name: "aaaaaaa3", CostMicroUSD: 10}, {Name: "aaaaaaa2", CostMicroUSD: 500, Ended: true}},
		},
		"another issue's and another repository's tasks are not this member's": {
			tasks: []v1alpha1.Task{task("aaaaaaa2", "acme/platform", 414, 0), task("aaaaaaa3", "acme/web", 413, 0)},
		},
	} {
		t.Run(name, func(t *testing.T) {
			prev := []v1alpha1.ProjectMember{member("acme/platform", 413)}
			prev[0].Tasks = tc.previous
			got := join(m, tc.tasks, prev, nil)
			if !reflect.DeepEqual(got[0].Tasks, tc.want) {
				t.Fatalf("tasks = %+v\n   want %+v", got[0].Tasks, tc.want)
			}
		})
	}

	t.Run("eight at most, the newest", func(t *testing.T) {
		var tasks []v1alpha1.Task
		for i := range 10 {
			tasks = append(tasks, task(fmt.Sprintf("task%04d", i), "acme/platform", 413, i))
		}
		got := join(m, tasks, nil, nil)[0].Tasks
		if len(got) != maxTasks || got[0].Name != tasks[9].Name || got[7].Name != tasks[2].Name {
			t.Fatalf("tasks = %+v", got)
		}
	})
	if got := join(m, nil, nil, nil); len(got) != 1 || got[0].Tasks != nil || len(m[0].Tasks) != 0 {
		t.Fatalf("a member without a task = %+v", got)
	}
}

func TestJoinPullRequests(t *testing.T) {
	merged := metav1.NewTime(t0)
	linked := map[key][]v1alpha1.ProjectPullRequest{
		keyOf("acme/platform", 413): {{Repository: "acme/platform", Number: 900, State: "open"}},
		keyOf("acme/web", 7):        {{Repository: "acme/web", Number: 12, State: "merged"}},
	}
	members := []v1alpha1.ProjectMember{member("acme/platform", 413), member("acme/web", 7), member("acme/platform", 414)}
	tasks := []v1alpha1.Task{
		task("aaaaaaa2", "acme/platform", 413, 0, pull(431), phase(v1alpha1.PhaseClosed)),
		task("aaaaaaa3", "acme/platform", 413, 5, pull(440)),
		task("aaaaaaa4", "acme/platform", 413, 6, pull(440)), // the same pull request, once
		task("aaaaaaa5", "acme/platform", 413, 7, pull(450), func(t *v1alpha1.Task) { t.Status.PullRequest.MergedAt = &merged }),
		task("aaaaaaa6", "acme/platform", 413, 8, pull(460), phase(v1alpha1.PhaseDone)),
		task("aaaaaaa7", "acme/platform", 414, 0), // a task and no pull request yet
		review("rrrrrrr2", "acme/platform", 431, 20),
		review("rrrrrrr3", "acme/web", 12, 21),
		review("rrrrrrr4", "acme/web", 999, 22), // no member carries it
	}
	got := join(members, tasks, nil, linked)

	want := []v1alpha1.ProjectPullRequest{
		{Repository: "acme/platform", Number: 460, State: "merged", URL: "https://github.com/acme/platform/pull/460"},
		{Repository: "acme/platform", Number: 450, State: "merged", URL: "https://github.com/acme/platform/pull/450"},
		{Repository: "acme/platform", Number: 440, State: "open", URL: "https://github.com/acme/platform/pull/440"},
		{Repository: "acme/platform", Number: 431, State: "closed", URL: "https://github.com/acme/platform/pull/431"},
	}
	if !reflect.DeepEqual(got[0].PullRequests, want) {
		t.Errorf("a member with tasks shows their pull requests, never the linked ones:\n got %+v\nwant %+v", got[0].PullRequests, want)
	}
	if !reflect.DeepEqual(got[1].PullRequests, linked[keyOf("acme/web", 7)]) {
		t.Errorf("a member without a task shows the linked ones: %+v", got[1].PullRequests)
	}
	if got[2].PullRequests != nil {
		t.Errorf("a member with a task and no pull request shows none: %+v", got[2].PullRequests)
	}
	// A review task counts under the member whose pull request it reviews, linked or its task's.
	if names := taskNames(got[0]); fmt.Sprint(names) != "[rrrrrrr2 aaaaaaa6 aaaaaaa5 aaaaaaa4 aaaaaaa3 aaaaaaa2]" {
		t.Errorf("tasks of acme/platform#413 = %v", names)
	}
	if names := taskNames(got[1]); fmt.Sprint(names) != "[rrrrrrr3]" {
		t.Errorf("tasks of acme/web#7 = %v", names)
	}

	t.Run("five at most", func(t *testing.T) {
		var many []v1alpha1.Task
		for i := range 7 {
			many = append(many, task(fmt.Sprintf("bbbbbbb%d", i+2), "acme/platform", 413, i, pull(500+i)))
		}
		if prs := join(members[:1], many, nil, nil)[0].PullRequests; len(prs) != maxPRs || prs[0].Number != 506 {
			t.Fatalf("pull requests = %+v", prs)
		}
	})
}

func taskNames(m v1alpha1.ProjectMember) []string {
	var out []string
	for _, t := range m.Tasks {
		out = append(out, t.Name)
	}
	return out
}

// A coordination parent's children are issues GitHub does not list under the umbrella: they
// join the project through their parent task.
func TestCoordinationChildren(t *testing.T) {
	child := func(name, repo string, issue int, parent, kind string) v1alpha1.Task {
		return task(name, repo, issue, 1, func(t *v1alpha1.Task) {
			t.Spec.Kind = kind
			t.Spec.CoordinationParent = &v1alpha1.CoordinationParent{Task: parent}
		})
	}
	members := []v1alpha1.ProjectMember{member("acme/platform", 413), member("acme/platform", 414)}
	tasks := []v1alpha1.Task{
		task("ppppppp2", "acme/platform", 413, 0, func(t *v1alpha1.Task) { t.Spec.Kind = v1alpha1.TaskKindCoordination }),
		child("ccccccc2", "acme/web", 7, "ppppppp2", ""),
		child("ccccccc3", "Acme/API", 3, "ppppppp2", ""),
		child("ccccccc4", "acme/web", 7, "ppppppp2", ""),                                // the same issue, once
		child("ccccccc5", "acme/platform", 414, "ppppppp2", ""),                         // already a member
		child("ccccccc6", "acme/platform", 0, "ppppppp2", v1alpha1.TaskKindIntegration), // an integration task has no issue
		child("ccccccc7", "acme/web", 9, "zzzzzzz2", ""),                                // its parent works on no member
		task("zzzzzzz2", "acme/platform", 999, 0),
	}
	got := coordinationChildren(members, tasks)
	if want := []ref{{repo: "Acme/API", issue: 3}, {repo: "acme/web", issue: 7}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("children = %+v, want %+v", got, want)
	}
	if got := coordinationChildren(members, nil); got != nil {
		t.Fatalf("no task, no child: %+v", got)
	}
}

func TestLinkedPRsKeepsWhatTheCRDAccepts(t *testing.T) {
	in := []forge.LinkedPR{
		{Repository: "acme/platform", Number: 431, State: "MERGED", URL: "https://github.com/acme/platform/pull/431"},
		{Repository: "acme/platform", Number: 0, State: "open"},
		{Repository: "not a repository", Number: 5, State: "open"},
		{Repository: "acme/platform", Number: 6, State: "draft"},
		{Repository: "acme/web", Number: 7, State: "closed", URL: "javascript:alert(1)"},
	}
	want := []v1alpha1.ProjectPullRequest{
		{Repository: "acme/platform", Number: 431, State: "merged", URL: "https://github.com/acme/platform/pull/431"},
		{Repository: "acme/web", Number: 7, State: "closed"},
	}
	if got := linkedPRs(in); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	var many []forge.LinkedPR
	for n := 1; n <= 9; n++ {
		many = append(many, forge.LinkedPR{Repository: "acme/platform", Number: n, State: "open"})
	}
	if got := linkedPRs(many); len(got) != maxPRs {
		t.Fatalf("%d kept, want %d", len(got), maxPRs)
	}
}
