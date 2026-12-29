// SPDX-License-Identifier: Apache-2.0

package store

import (
	"testing"
	"time"

	"github.com/Smana/maku/internal/envelope"
)

// One maintainer's dismissal counts for everyone on the repository, for as long as the caller says.
func TestAdviceReadinessDismissed(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	now := time.Now()
	since := now.Add(-90 * 24 * time.Hour)
	dismissed := func(repository string) bool {
		t.Helper()
		on, err := s.AdviceReadinessDismissed(ctx, repository, since)
		if err != nil {
			t.Fatal(err)
		}
		return on
	}
	if dismissed("acme/web") {
		t.Fatal("dismissed before anyone pressed it")
	}
	if err := s.DismissAdviceReadiness(ctx, "human:alice", "Acme/Web", now.Add(-91*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if dismissed("acme/web") {
		t.Fatal("a dismissal of 91 days ago still hides it")
	}
	if err := s.DismissAdviceReadiness(ctx, "human:alice", "acme/web", now); err != nil { // again, on the same row
		t.Fatal(err)
	}
	if !dismissed("Acme/Web") || dismissed("acme/api") {
		t.Fatal("a dismissal hides its own repository only")
	}
}

func TestFinishedTaskCounts(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	for _, id := range []string{"a2b3c4d5", "b2c3d4e5", "c2d3e4f5"} {
		if _, err := s.EnsureRoom(ctx, NewRoom{ID: id, Driver: "system:factory", Retention: 24 * time.Hour}); err != nil {
			t.Fatal(err)
		}
	}

	// Room 1 (acme/done): moved from Implementing -> Done.
	appendTaskFacts(t, s, "a2b3c4d5", 1, envelope.TaskFacts{
		Phase: "Implementing",
		Issue: &envelope.IssueFact{Number: 1, URL: "https://github.com/Acme/Done/issues/1"},
	})
	appendTaskFacts(t, s, "a2b3c4d5", 2, envelope.TaskFacts{
		Phase: "Done",
		PR:    &envelope.PRFact{Number: 2, URL: "https://github.com/Acme/Done/pull/2"},
	})

	// Room 2 (acme/done): escalated task on same repo -> total 2.
	appendTaskFacts(t, s, "b2c3d4e5", 1, envelope.TaskFacts{
		Phase: "Escalated",
		Issue: &envelope.IssueFact{Number: 3, URL: "https://github.com/acme/done/issues/3"},
	})

	// Room 3 (acme/active): still running -> 0 finished.
	appendTaskFacts(t, s, "c2d3e4f5", 1, envelope.TaskFacts{
		Phase: "Implementing",
		Issue: &envelope.IssueFact{Number: 1, URL: "https://github.com/acme/active/issues/1"},
	})

	counts, err := s.FinishedTaskCounts(ctx, []string{"Acme/Done", "acme/active", "acme/fresh"})
	if err != nil {
		t.Fatal(err)
	}
	if counts["acme/done"] != 2 {
		t.Errorf("acme/done = %d, want 2", counts["acme/done"])
	}
	if counts["acme/active"] != 0 {
		t.Errorf("acme/active = %d, want 0", counts["acme/active"])
	}
	if counts["acme/fresh"] != 0 {
		t.Errorf("acme/fresh = %d, want 0", counts["acme/fresh"])
	}
}
