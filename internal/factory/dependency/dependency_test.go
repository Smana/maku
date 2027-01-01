// SPDX-License-Identifier: Apache-2.0

package dependency

import (
	"cmp"
	"errors"
	"fmt"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

const repo = "acme/web"

var t0 = time.Date(2027, 4, 1, 9, 0, 0, 0, time.UTC)

// at is the hour h of the day of t0.
func at(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }

// done is a task on issue n of repository whose pull request merged as commit at hour h; not at all for 0.
func done(repository string, n, pull int, commit string, h int) v1alpha1.Task {
	t := v1alpha1.Task{Spec: v1alpha1.TaskSpec{Repository: repository, Issue: n}}
	t.Status.Phase = v1alpha1.PhaseClosed
	t.Status.PullRequest = &v1alpha1.PullRequestRef{Number: pull}
	if h > 0 {
		m := metav1.NewTime(at(h))
		t.Status.Phase, t.Status.PullRequest.MergedAt, t.Status.PullRequest.MergeCommitSHA = v1alpha1.PhaseDone, &m, commit
	}
	return t
}

// said is i in a line: "acme/web#7 done by #31 as abc at 2h", "acme/web#7 open".
func said(i Issue) string {
	out := fmt.Sprintf("%s#%d %s", i.Repository, i.Number, cmp.Or(i.Why, "done"))
	if i.Why != "" {
		return out
	}
	if i.Pull > 0 {
		out += fmt.Sprintf(" by #%d", i.Pull)
	}
	if i.Commit != "" {
		out += " as " + i.Commit
	}
	out += fmt.Sprintf(" at %s", i.At.Sub(t0).String()[:2])
	if i.Closed != "" {
		out += ": " + i.Closed
	}
	return out
}

// What did the work on an issue, for what comes after it: the merge itself, or the time it was closed without one.
func TestWhatDidTheWork(t *testing.T) {
	again := v1alpha1.Task{Spec: v1alpha1.TaskSpec{Repository: repo, Issue: 7}}
	again.CreationTimestamp = metav1.NewTime(at(4))
	closed := func(f *forgetest.Fake, reason string, h int) {
		f.SetIssue(forge.Issue{Number: 7, State: "CLOSED", StateReason: reason, ClosedAt: at(h)})
	}
	for name, tc := range map[string]struct {
		tasks []v1alpha1.Task
		given func(f *forgetest.Fake)
		want  string
	}{
		"nothing yet":                  {nil, nil, "acme/web#7 open"},
		"its task's pull request":      {[]v1alpha1.Task{done(repo, 7, 31, "abc", 2)}, nil, "acme/web#7 done by #31 as abc at 2h"},
		"the last of two":              {[]v1alpha1.Task{done(repo, 7, 35, "def", 4), done(repo, 7, 31, "abc", 2)}, nil, "acme/web#7 done by #35 as def at 4h"},
		"another repository's issue 7": {[]v1alpha1.Task{done("acme/platform", 7, 31, "abc", 2)}, nil, "acme/web#7 open"},
		"a person merged it, much later": {[]v1alpha1.Task{done(repo, 7, 31, "", 0)}, func(f *forgetest.Fake) {
			f.SetPR(forge.PR{Number: 31, State: "MERGED", MergedAt: at(3), MergeCommitSHA: "fed"})
		}, "acme/web#7 done by #31 as fed at 3h"},
		"open again, with a new task": {[]v1alpha1.Task{done(repo, 7, 31, "abc", 2), again}, nil, "acme/web#7 open"},
		"that one dropped": {[]v1alpha1.Task{done(repo, 7, 31, "abc", 2), again}, func(f *forgetest.Fake) {
			closed(f, "NOT_PLANNED", 5)
		}, "acme/web#7 done by #31 as abc at 2h"},
		"that one's work done by a person": {[]v1alpha1.Task{done(repo, 7, 31, "abc", 2), again}, func(f *forgetest.Fake) {
			closed(f, "COMPLETED", 5)
		}, "acme/web#7 done at 5h: #7 was closed as completed"},
		"closed without one": {nil, func(f *forgetest.Fake) {
			closed(f, "COMPLETED", 5)
			f.SetClosedBy(7, "sam")
		}, "acme/web#7 done at 5h: #7 was closed as completed by @sam"},
		"closed as completed since a revert": {[]v1alpha1.Task{done(repo, 7, 31, "abc", 2)}, func(f *forgetest.Fake) {
			closed(f, "COMPLETED", 5)
			f.SetReverts(evidence.Revert{Number: 32, State: "MERGED", MergedAt: at(3), Body: "Reverts acme/web#31"})
		}, "acme/web#7 done at 5h: #7 was closed as completed"},
		"reverted with GitHub's button": {[]v1alpha1.Task{done(repo, 7, 31, "abc", 2)}, func(f *forgetest.Fake) {
			closed(f, "COMPLETED", 2)
			f.SetReverts(evidence.Revert{Number: 32, State: "MERGED", MergedAt: at(3), Body: "Reverts acme/web#31"})
		}, "acme/web#7 reverted"},
		"closed by a person's, while another change was reverted": {nil, func(f *forgetest.Fake) {
			closed(f, "COMPLETED", 2)
			f.SetLinkedPRs(7, forge.LinkedPR{Repository: repo, Number: 31, State: "merged", MergedAt: at(2)})
			f.SetReverts(evidence.Revert{Number: 32, State: "MERGED", MergedAt: at(3), Body: "Reverts acme/web#30"})
		}, "acme/web#7 done at 2h: #7 was closed as completed"},
		"merged again by another pull request": {nil, func(f *forgetest.Fake) {
			closed(f, "COMPLETED", 2)
			f.SetLinkedPRs(7, forge.LinkedPR{Repository: repo, Number: 31, State: "merged", MergedAt: at(2)}, forge.LinkedPR{Repository: repo, Number: 35, State: "merged", MergedAt: at(4)})
			f.SetReverts(evidence.Revert{Number: 32, State: "MERGED", MergedAt: at(3), Body: "Reverts acme/web#31"})
		}, "acme/web#7 done by #35 at 4h"},
	} {
		t.Run(name, func(t *testing.T) {
			f := forgetest.NewFake()
			if tc.given != nil {
				tc.given(f)
			}
			r := Reader{Forge: f, Repository: repo, Tasks: tc.tasks, Now: at(8)}
			got, err := r.Read(t.Context(), []int{7})
			if err == nil {
				err = r.Reverts(t.Context(), got)
			}
			if err != nil {
				t.Fatal(err)
			}
			if said(got[0]) != tc.want {
				t.Fatalf("got %s, want %s", said(got[0]), tc.want)
			}
		})
	}
}

// A read that fails is never an answer.
func TestAReadThatFails(t *testing.T) {
	f := forgetest.NewFake()
	r := Reader{Forge: f, Repository: repo, Tasks: []v1alpha1.Task{done(repo, 7, 31, "", 0)}, Now: at(8)} // its pull request is unknown
	if got, err := r.Read(t.Context(), []int{7}); err == nil {
		t.Fatalf("got %+v", got)
	}
	f.SetRevertsError(errors.New("boom"))
	if err := r.Reverts(t.Context(), []Issue{{Repository: repo, Number: 7, At: at(2)}}); err == nil {
		t.Fatal("a search that failed found no revert")
	}
}
