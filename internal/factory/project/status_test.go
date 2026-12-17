// SPDX-License-Identifier: Apache-2.0

package project

import (
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

const minute = time.Minute

func mirror(titles ...string) v1alpha1.ProjectStatus {
	st := v1alpha1.ProjectStatus{Title: "SSO for tenants", State: v1alpha1.ProjectOpen}
	for i, title := range titles {
		st.Members = append(st.Members, v1alpha1.ProjectMember{Repository: "acme/platform", Issue: int32(413 + i), Title: title, State: v1alpha1.ProjectOpen})
	}
	return st
}

func syncedCondition(t *testing.T, st v1alpha1.ProjectStatus) metav1.Condition {
	t.Helper()
	c := meta.FindStatusCondition(st.Conditions, v1alpha1.ConditionProjectSynced)
	if c == nil {
		t.Fatalf("no Synced condition in %+v", st.Conditions)
	}
	return *c
}

// The write rule: a status is written when the mirror changed, or when observedAt is one and a
// half periods old. An unchanged project is therefore written every second pass.
func TestSyncedWritesOnChangeOrHeartbeat(t *testing.T) {
	first, write := synced(v1alpha1.ProjectStatus{}, mirror("Add the claim"), t0, minute)
	if !write || !first.ObservedAt.Time.Equal(t0) {
		t.Fatalf("a first mirror is written at the pass's time: %v, %+v", write, first.ObservedAt)
	}
	if c := syncedCondition(t, first); c.Status != metav1.ConditionTrue || c.Reason != v1alpha1.ReasonProjectSynced || !c.LastTransitionTime.Time.Equal(t0) {
		t.Fatalf("condition = %+v", c)
	}

	for name, tc := range map[string]struct {
		built v1alpha1.ProjectStatus
		after time.Duration
		write bool
	}{
		"nothing changed, the next pass":     {mirror("Add the claim"), minute, false},
		"nothing changed, a heartbeat later": {mirror("Add the claim"), 90 * time.Second, true},
		"nothing changed, the second pass":   {mirror("Add the claim"), 2 * minute, true},
		"a member's title changed":           {mirror("Add the claim to the token"), minute, true},
		"a member joined":                    {mirror("Add the claim", "Tenant login"), minute, true},
		"an empty list is no change from a nil one": {func() v1alpha1.ProjectStatus {
			m := mirror("Add the claim")
			m.Members[0].Tasks = []v1alpha1.ProjectTask{}
			return m
		}(), minute, false},
	} {
		t.Run(name, func(t *testing.T) {
			now := t0.Add(tc.after)
			next, write := synced(first, tc.built, now, minute)
			if write != tc.write {
				t.Fatalf("write = %v, want %v", write, tc.write)
			}
			want := t0
			if tc.write {
				want = now
			}
			if !next.ObservedAt.Time.Equal(want) {
				t.Fatalf("observedAt = %v, want %v", next.ObservedAt, want)
			}
			if c := syncedCondition(t, next); !c.LastTransitionTime.Time.Equal(t0) {
				t.Fatalf("the condition did not change, so its transition time stays: %+v", c)
			}
		})
	}
}

// A pass that could not read GitHub keeps the mirror and its age, and says why once, in fixed
// words.
func TestUnsyncedKeepsTheLastMirror(t *testing.T) {
	first, _ := synced(v1alpha1.ProjectStatus{}, mirror("Add the claim"), t0, minute)

	failed, write := unsynced(first, v1alpha1.ReasonProjectGitHubUnavailable, t0.Add(minute))
	if !write {
		t.Fatal("the first failure is written")
	}
	c := syncedCondition(t, failed)
	if c.Status != metav1.ConditionFalse || c.Reason != "github_unavailable" || c.Message != "GitHub could not be read. This is the last mirror." {
		t.Fatalf("condition = %+v", c)
	}
	if !failed.ObservedAt.Time.Equal(t0) || len(failed.Members) != 1 || failed.Members[0].Title != "Add the claim" {
		t.Fatalf("the mirror or its age moved: %+v", failed)
	}
	if _, write := unsynced(failed, v1alpha1.ReasonProjectGitHubUnavailable, t0.Add(2*minute)); write {
		t.Fatal("the same failure is not written twice")
	}
	if other, write := unsynced(failed, v1alpha1.ReasonProjectOverLimit, t0.Add(2*minute)); !write || syncedCondition(t, other).Reason != "over_limit" {
		t.Fatal("another reason is written")
	}

	// The next pass that reads GitHub writes, whatever the mirror: the condition changed.
	healed, write := synced(failed, mirror("Add the claim"), t0.Add(70*time.Second), minute)
	if c := syncedCondition(t, healed); !write || c.Status != metav1.ConditionTrue || !c.LastTransitionTime.Time.Equal(t0.Add(70*time.Second)) {
		t.Fatalf("write = %v, condition = %+v", write, c)
	}
	for reason, message := range syncedMessage {
		if message == "" || len(message) > 120 {
			t.Errorf("%s has no bounded message", reason)
		}
	}
}
