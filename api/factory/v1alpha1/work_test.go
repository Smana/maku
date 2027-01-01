// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// When a task's change merged, and when Maku took it back, as the Task alone tells it.
func TestMergedAtAndRevertedAt(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	merged, since := now.Add(-3*time.Hour), now.Add(-time.Hour)
	at := func(ts time.Time) *metav1.Time { return &metav1.Time{Time: ts} }
	none := time.Time{}
	for name, tc := range map[string]struct {
		status           TaskStatus
		merged, reverted time.Time
	}{
		"at work, with an open pull request": {TaskStatus{Phase: PhaseReviewing, PhaseSince: at(since), PullRequest: &PullRequestRef{Number: 9}}, none, none},
		"its pull request says when":         {TaskStatus{Phase: PhaseDone, PhaseSince: at(since), PullRequest: &PullRequestRef{Number: 9, MergedAt: at(merged)}}, merged, none},
		"verifying what merged":              {TaskStatus{Phase: PhaseVerifying, PhaseSince: at(since), PullRequest: &PullRequestRef{Number: 9}}, since, none},
		"done with a pull request":           {TaskStatus{Phase: PhaseDone, PhaseSince: at(since), PullRequest: &PullRequestRef{Number: 9}}, since, none},
		"done with no time recorded":         {TaskStatus{Phase: PhaseDone, PullRequest: &PullRequestRef{Number: 9}}, now, none},
		"every part of a split task merged":  {TaskStatus{Phase: PhaseDone, PhaseSince: at(since), Reason: ReasonChildrenMerged}, since, none},
		"done with no change":                {TaskStatus{Phase: PhaseDone, PhaseSince: at(since), Reason: "answered"}, none, none},
		"closed":                             {TaskStatus{Phase: PhaseClosed, PhaseSince: at(since), PullRequest: &PullRequestRef{Number: 9}}, none, none},
		"reverted by Maku":                   {TaskStatus{Phase: PhaseReverted, PhaseSince: at(since), PullRequest: &PullRequestRef{Number: 9, MergedAt: at(merged)}}, merged, since},
		"its revert was closed, so the change stays": {TaskStatus{Phase: PhaseReverted, PhaseSince: at(since), Narrated: []string{"merged", NarratedRevertClosed},
			PullRequest: &PullRequestRef{Number: 9, MergedAt: at(merged)}}, merged, none},
	} {
		t.Run(name, func(t *testing.T) {
			task := &Task{Status: tc.status}
			if got := MergedAt(task, now); !got.Equal(tc.merged) {
				t.Errorf("merged %v, want %v", got, tc.merged)
			}
			if got := RevertedAt(task, now); !got.Equal(tc.reverted) {
				t.Errorf("reverted %v, want %v", got, tc.reverted)
			}
		})
	}
}

// What became of an issue: a merge after the last revert, unless it is open again with a task begun since, else how it was
// closed since that revert.
func TestWorkOf(t *testing.T) {
	first := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	second, third := first.Add(time.Hour), first.Add(2*time.Hour)
	none := time.Time{}
	for name, tc := range map[string]struct {
		merged, reverted time.Time
		begun            time.Time // its last task without a merge
		closedAt         time.Time // zero: open
		reason           string
		want             string
	}{
		"open":                                {want: ""},
		"reopened":                            {reason: "reopened", want: ""},
		"merged, the issue still open":        {merged: first, want: WorkDone},
		"merged, reopened and taken up again": {merged: second, begun: third, reason: "reopened", want: ""},
		"merged since that task began":        {merged: third, begun: second, reason: "reopened", want: WorkDone},
		"merged, a later task, closed again":  {merged: first, begun: second, closedAt: third, reason: "not_planned", want: WorkDone},
		"closed as completed":                 {closedAt: first, reason: "completed", want: WorkDone},
		"closed with no reason given":         {closedAt: first, want: WorkDone},
		"closed as not planned":               {closedAt: first, reason: "not_planned", want: WorkDropped},
		"closed as a duplicate":               {closedAt: first, reason: "duplicate", want: WorkDropped},
		"merged, then closed as not planned":  {merged: first, closedAt: second, reason: "not_planned", want: WorkDone},
		"reverted, still closed by its merge": {merged: first, reverted: second, closedAt: first, reason: "completed", want: WorkReverted},
		"reverted and reopened":               {merged: first, reverted: second, reason: "reopened", want: WorkReverted},
		"reverted, then merged again":         {merged: third, reverted: second, closedAt: first, reason: "completed", want: WorkDone},
		"reverted, its new task at work":      {merged: first, reverted: second, begun: third, reason: "reopened", want: WorkReverted},
		"reverted, closed as completed since": {merged: first, reverted: second, closedAt: third, reason: "completed", want: WorkDone},
		"reverted, given up since":            {merged: first, reverted: second, closedAt: third, reason: "not_planned", want: WorkDropped},
	} {
		t.Run(name, func(t *testing.T) {
			if got := WorkOf(tc.merged, tc.reverted, tc.begun, tc.closedAt != none, tc.closedAt, tc.reason); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
