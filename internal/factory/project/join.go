// SPDX-License-Identifier: Apache-2.0

package project

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

// repositoryName is the Project CRD's pattern for an owner/name.
var repositoryName = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// sourceReview is the source kind of a review task: it has no issue, its ref is "<repo>#<pr>".
const sourceReview = "review"

// ref names an issue to add as a member.
type ref struct {
	repo  string
	issue int
}

// byIssue groups the Tasks that work on an issue: the first task, its retries and its fix tasks
// all carry the issue's repository and number.
func byIssue(tasks []v1alpha1.Task) map[key][]*v1alpha1.Task {
	out := map[key][]*v1alpha1.Task{}
	for i := range tasks {
		t := &tasks[i]
		if t.Spec.Issue < 1 || t.Spec.Source.Kind == sourceReview {
			continue
		}
		k := keyOf(t.Spec.Repository, t.Spec.Issue)
		out[k] = append(out[k], t)
	}
	return out
}

// coordinationChildren are the issues of the child tasks whose coordination parent works on a
// member: they belong to the project though GitHub does not list them as sub-issues. Those
// already members are left out; the order is by repository, then issue.
func coordinationChildren(members []v1alpha1.ProjectMember, tasks []v1alpha1.Task) []ref {
	member := map[key]bool{}
	for _, m := range members {
		member[keyOf(m.Repository, int(m.Issue))] = true
	}
	parents := map[string]bool{} // the names of the tasks working on a member
	for i := range tasks {
		t := &tasks[i]
		if t.Spec.Issue > 0 && member[keyOf(t.Spec.Repository, t.Spec.Issue)] {
			parents[t.Name] = true
		}
	}
	var out []ref
	for i := range tasks {
		t := &tasks[i]
		p := t.Spec.CoordinationParent
		if p == nil || t.Spec.Kind != "" || t.Spec.Issue < 1 || !parents[p.Task] {
			continue
		}
		k := keyOf(t.Spec.Repository, t.Spec.Issue)
		if member[k] {
			continue
		}
		member[k] = true
		out = append(out, ref{repo: t.Spec.Repository, issue: t.Spec.Issue})
	}
	slices.SortFunc(out, func(a, b ref) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.repo), strings.ToLower(b.repo)), cmp.Compare(a.issue, b.issue))
	})
	return out
}

// join fills each member's tasks and pull requests.
//
// Tasks: the live ones newest first, then those a previous pass recorded and that are gone, kept
// as ended with their last cost, eight at most. A task's cost never drops below what was recorded.
// A review task counts under the member whose pull request it reviews.
//
// Pull requests: a member with a live task shows its tasks' pull requests; one without shows
// linked, what GitHub links to the issue as closing it.
func join(members []v1alpha1.ProjectMember, tasks []v1alpha1.Task, previous []v1alpha1.ProjectMember, linked map[key][]v1alpha1.ProjectPullRequest) []v1alpha1.ProjectMember {
	live := byIssue(tasks)
	exists := map[string]bool{}
	for i := range tasks {
		exists[tasks[i].Name] = true
	}
	before := map[key][]v1alpha1.ProjectTask{}
	for _, m := range previous {
		before[keyOf(m.Repository, int(m.Issue))] = m.Tasks
	}

	out := slices.Clone(members)
	working := make([][]*v1alpha1.Task, len(out))
	carrier := map[key]int{} // a pull request's member
	for i := range out {
		k := keyOf(out[i].Repository, int(out[i].Issue))
		working[i] = slices.Clone(live[k])
		newestFirst(working[i])
		out[i].PullRequests = linked[k]
		if len(working[i]) > 0 {
			out[i].PullRequests = taskPRs(out[i].Repository, working[i])
		}
		if len(out[i].PullRequests) > maxPRs {
			out[i].PullRequests = out[i].PullRequests[:maxPRs]
		}
		for _, pr := range out[i].PullRequests {
			if _, taken := carrier[keyOf(pr.Repository, int(pr.Number))]; !taken {
				carrier[keyOf(pr.Repository, int(pr.Number))] = i
			}
		}
	}
	for i := range tasks {
		t := &tasks[i]
		if t.Spec.Source.Kind != sourceReview {
			continue
		}
		if at, ok := carrier[reviewed(t)]; ok {
			working[at] = append(working[at], t)
		}
	}
	for i := range out {
		newestFirst(working[i])
		k := keyOf(out[i].Repository, int(out[i].Issue))
		cost := map[string]int64{}
		for _, pt := range before[k] {
			cost[pt.Name] = pt.CostMicroUSD
		}
		var rows []v1alpha1.ProjectTask
		for _, t := range working[i] {
			rows = append(rows, v1alpha1.ProjectTask{Name: t.Name, Ended: v1alpha1.TerminalPhase(t.Status.Phase),
				CostMicroUSD: max(cost[t.Name], t.Status.Usage.CostMicroUSD)})
		}
		for _, pt := range before[k] {
			if !exists[pt.Name] { // the Task is gone: its last cost stays
				rows = append(rows, v1alpha1.ProjectTask{Name: pt.Name, CostMicroUSD: pt.CostMicroUSD, Ended: true})
			}
		}
		if len(rows) > maxTasks {
			rows = rows[:maxTasks]
		}
		out[i].Tasks = rows
	}
	return out
}

func newestFirst(ts []*v1alpha1.Task) {
	slices.SortStableFunc(ts, func(a, b *v1alpha1.Task) int {
		return cmp.Or(b.CreationTimestamp.Compare(a.CreationTimestamp.Time), cmp.Compare(a.Name, b.Name))
	})
}

// taskPRs are the pull requests of a member's tasks, newest task first, each number once.
func taskPRs(repository string, ts []*v1alpha1.Task) []v1alpha1.ProjectPullRequest {
	var out []v1alpha1.ProjectPullRequest
	seen := map[int]bool{}
	for _, t := range ts {
		pr := t.Status.PullRequest
		if pr == nil || pr.Number < 1 || seen[pr.Number] {
			continue
		}
		seen[pr.Number] = true
		out = append(out, v1alpha1.ProjectPullRequest{Repository: repository, Number: int32(pr.Number), //nolint:gosec // a pull request number, GitHub's int32
			State: prState(t), URL: link(pr.URL)})
	}
	return out
}

// prState reads a task's pull request state from what the Task records, since a Task stores no
// such field: merged once a merge is recorded or the task is past its merge, closed when the
// task ended Closed, open otherwise.
func prState(t *v1alpha1.Task) string {
	pr := t.Status.PullRequest
	switch {
	case pr.MergedAt != nil || pr.MergeCommitSHA != "":
		return "merged"
	case slices.Contains([]string{v1alpha1.PhaseMerged, v1alpha1.PhaseVerifying, v1alpha1.PhaseDone, v1alpha1.PhaseReverted}, t.Status.Phase):
		return "merged"
	case t.Status.Phase == v1alpha1.PhaseClosed:
		return "closed"
	default:
		return "open"
	}
}

// reviewed is the pull request a review task reviews, from its source ref "<repo>#<number>".
func reviewed(t *v1alpha1.Task) key {
	repo, num, ok := strings.Cut(t.Spec.Source.Ref, "#")
	n, err := strconv.Atoi(num)
	if !ok || err != nil || n < 1 {
		return key{}
	}
	return keyOf(repo, n)
}

// linkedPRs are GitHub's linked pull requests as the Project stores them: a known state, a
// repository name the CRD accepts, five at most.
func linkedPRs(in []forge.LinkedPR) []v1alpha1.ProjectPullRequest {
	var out []v1alpha1.ProjectPullRequest
	for _, p := range in {
		if p.Number < 1 || len(p.Repository) > 140 || !repositoryName.MatchString(p.Repository) || len(out) == maxPRs {
			continue
		}
		st := strings.ToLower(p.State)
		if st != "open" && st != "closed" && st != "merged" {
			continue
		}
		out = append(out, v1alpha1.ProjectPullRequest{Repository: p.Repository, Number: int32(p.Number), State: st, URL: link(p.URL)}) //nolint:gosec // a pull request number, GitHub's int32
	}
	return out
}
