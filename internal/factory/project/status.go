// SPDX-License-Identifier: Apache-2.0

package project

import (
	"slices"
	"time"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

// The Synced condition's messages: fixed words, one per reason, never an error's text, which
// could echo an issue's.
var syncedMessage = map[string]string{
	v1alpha1.ReasonProjectSynced:            "The last pass read GitHub.",
	v1alpha1.ReasonProjectGitHubUnavailable: "GitHub could not be read. This is the last mirror.",
	v1alpha1.ReasonProjectUnserved:          "This factory no longer serves the umbrella's repository. This is the last mirror.",
	v1alpha1.ReasonProjectOverLimit:         "More projects are open than this factory mirrors. This one is not refreshed.",
}

// heartbeat is how old observedAt may grow on a project nothing changed in: one and a half
// periods, so an unchanged project is written every second pass and never every pass.
func heartbeat(period time.Duration) time.Duration { return period + period/2 }

// synced is the status to store after a pass that read GitHub, and whether to write it. built
// is the mirror just read: no condition, no observedAt, and no record, which is no part of it and
// stays as stored. The status is written when it differs from the stored one, observedAt aside, or
// when observedAt is a heartbeat old; observedAt moves on every write and only then.
func synced(stored, built v1alpha1.ProjectStatus, now time.Time, period time.Duration) (v1alpha1.ProjectStatus, bool) {
	next := *built.DeepCopy()
	next.Record = stored.Record
	next.Conditions = slices.Clone(stored.Conditions)
	meta.SetStatusCondition(&next.Conditions, condition(metav1.ConditionTrue, v1alpha1.ReasonProjectSynced, now))
	next.ObservedAt = stored.ObservedAt
	stale := stored.ObservedAt == nil || now.Sub(stored.ObservedAt.Time) >= heartbeat(period)
	if !stale && apiequality.Semantic.DeepEqual(stored, next) {
		return stored, false
	}
	at := metav1.NewTime(now.Truncate(time.Second))
	next.ObservedAt = &at
	return next, true
}

// visibleChanged reports whether built differs from stored on any user-visible project field
// (title, URL, state, closedAt, members, unserved, truncated, or what its tasks cost), ignoring
// observedAt heartbeats, Synced condition transitions and the record, which built never holds.
func visibleChanged(stored, built v1alpha1.ProjectStatus) bool {
	prev := *stored.DeepCopy()
	prev.Conditions = nil
	prev.ObservedAt = nil
	prev.Record = nil
	return !apiequality.Semantic.DeepEqual(prev, built)
}

// unsynced is the status to store after a pass that could not refresh the mirror, and whether to
// write it: the last mirror and its observedAt untouched, Synced False with reason. It is
// written once, when the condition changes.
func unsynced(stored v1alpha1.ProjectStatus, reason string, now time.Time) (v1alpha1.ProjectStatus, bool) {
	next := *stored.DeepCopy()
	changed := meta.SetStatusCondition(&next.Conditions, condition(metav1.ConditionFalse, reason, now))
	return next, changed
}

func condition(status metav1.ConditionStatus, reason string, now time.Time) metav1.Condition {
	return metav1.Condition{Type: v1alpha1.ConditionProjectSynced, Status: status, Reason: reason,
		Message: syncedMessage[reason], LastTransitionTime: metav1.NewTime(now.Truncate(time.Second))}
}
