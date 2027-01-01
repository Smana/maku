// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"slices"
	"time"
)

// What became of the work on an issue, for whatever comes after it. Empty: it is still to do.
const (
	WorkDone     = "done"       // merged, or closed as completed, and not reverted since
	WorkDropped  = WaitDropped  // closed as not planned, or as a duplicate
	WorkReverted = WaitReverted // done, then its change was reverted
)

const (
	// ReasonChildrenMerged ends a split task whose parts all merged.
	ReasonChildrenMerged = "children_merged"
	// NarratedRevertClosed is in status.narrated once a task's revert pull request was closed without
	// merging: its change stays.
	NarratedRevertClosed = "revert-end-closed"
)

// MergedAt is when t's change last merged, zero when t records no merge: its pull request's own time, else
// since when t is in a phase that only follows one. now stands in for a time t does not record.
func MergedAt(t *Task, now time.Time) time.Time {
	ref := t.Status.PullRequest
	switch p := t.Status.Phase; {
	case ref != nil && ref.MergedAt != nil:
		return ref.MergedAt.Time
	case p == PhaseMerged, p == PhaseVerifying, p == PhaseDone && (ref != nil || t.Status.Reason == ReasonChildrenMerged):
		return phaseSince(t, now)
	}
	return time.Time{}
}

// RevertedAt is when Maku took t's change back, zero when it did not.
func RevertedAt(t *Task, now time.Time) time.Time {
	if t.Status.Phase != PhaseReverted || slices.Contains(t.Status.Narrated, NarratedRevertClosed) {
		return time.Time{}
	}
	return phaseSince(t, now)
}

func phaseSince(t *Task, now time.Time) time.Time {
	if t.Status.PhaseSince == nil {
		return now
	}
	return t.Status.PhaseSince.Time
}

// WorkOf is what became of an issue, from when a change of it last merged and was last reverted, when the last
// of its tasks without a merge began (each zero for never), and how GitHub says it was closed. A merge no longer
// counts once the issue is open again with such a task begun since. A revert leaves the issue closed as completed,
// so a close counts only when it came after. A dependency's wait and a project's steps both read this rule.
func WorkOf(merged, reverted, begun time.Time, closed bool, closedAt time.Time, reason string) string {
	again := !closed && begun.After(merged)
	closed = closed && (reverted.IsZero() || closedAt.After(reverted))
	switch {
	case merged.After(reverted) && again:
		return ""
	case merged.After(reverted):
		return WorkDone
	case closed && (reason == "not_planned" || reason == "duplicate"):
		return WorkDropped
	case closed:
		return WorkDone
	case !reverted.IsZero():
		return WorkReverted
	}
	return ""
}
