// SPDX-License-Identifier: Apache-2.0

package store

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

// A slice is filed by one caller at a time, keeps its first issue, and goes with its handoff.
func TestHandoffSlicesAreFiledOnce(t *testing.T) {
	ctx := t.Context()
	s, _, retention, _ := open(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	const id = "abcdefghijklmnopqrstuvwx27"
	put := func(expires time.Time) {
		t.Helper()
		if err := s.PutHandoff(ctx, Handoff{ID: id, Principal: "human:alice", Args: json.RawMessage(`{}`), Plan: json.RawMessage(`{}`),
			Hash: "sha256:7777777777777777777777777777777777777777777777777777777777777777", CreatedAt: now, ExpiresAt: expires}); err != nil {
			t.Fatal(err)
		}
	}
	put(now.Add(time.Hour))
	until := now.Add(31 * time.Second)
	claim := func(slice int, at time.Time) (time.Time, bool) {
		t.Helper()
		since, ok, err := s.ClaimHandoffSlice(ctx, id, slice, at, at.Add(30*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		return since, ok
	}

	// A first try is one whatever the clock's precision: Postgres keeps microseconds.
	if since, ok := claim(1, now.Add(300*time.Nanosecond)); !ok || !since.IsZero() {
		t.Fatalf("the first claim = %v %v, want no earlier try and true", since, ok)
	}
	if _, ok := claim(1, now.Add(time.Second)); ok {
		t.Fatal("two callers hold one slice")
	}
	if since, ok := claim(1, until); !ok || !since.Equal(now) {
		t.Fatalf("a claim that lapsed = %v %v, want the first try's time and true", since, ok)
	}
	later := until.Add(time.Second)
	if err := s.ReleaseHandoffSlice(ctx, id, 1, later); err != nil {
		t.Fatal(err)
	}
	if since, ok := claim(1, later); !ok || !since.Equal(now) {
		t.Fatalf("a released slice = %v %v, want the first try's time and true", since, ok)
	}
	// Release and reclaim within the same microsecond still reports the prior attempt so callers look for the issue.
	if since, ok := claim(4, now); !ok || !since.IsZero() {
		t.Fatalf("slice 4 first claim = %v %v, want zero and true", since, ok)
	}
	if err := s.ReleaseHandoffSlice(ctx, id, 4, now); err != nil {
		t.Fatal(err)
	}
	if since, ok := claim(4, now); !ok || !since.Equal(now) {
		t.Fatalf("slice 4 same-microsecond reclaim = %v %v, want %v and true", since, ok, now)
	}

	// Filed through the App: the start's record and the slice's issue are one write.
	start := HandoffStart{Repository: "Smana/Maku", Issue: 101, Slice: 1, Handoff: id, Principal: "human:alice", Sub: "alice", Login: "Smana",
		StartedAt: later, ExpiresAt: later.Add(HandoffStartTTL)}
	if err := s.RecordHandoffStart(ctx, start); err != nil {
		t.Fatal(err)
	}
	if _, ok := claim(1, later.Add(time.Hour)); ok {
		t.Fatal("a filed slice was claimed again")
	}
	// Filed by the developer's own gh, and told twice: the first issue stays.
	for _, issue := range []int{102, 999} {
		if err := s.RecordHandoffSlice(ctx, id, FiledSlice{Slice: 2, Issue: issue}, later); err != nil {
			t.Fatal(err)
		}
	}
	// A start the database refuses gives its slice no issue.
	if _, ok := claim(3, later); !ok {
		t.Fatal("slice 3 was not claimed")
	}
	again := start
	again.Slice = 3
	if err := s.RecordHandoffStart(ctx, again); err == nil {
		t.Fatal("one issue has two start records")
	}

	put(now.Add(time.Hour)) // as every check of the plan does
	got, err := s.FiledSlices(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if want := []FiledSlice{{Slice: 1, Issue: 101}, {Slice: 2, Issue: 102}}; !slices.Equal(got, want) {
		t.Fatalf("filed = %+v, want %+v", got, want)
	}
	if none, err := s.FiledSlices(ctx, "another"); err != nil || len(none) != 0 {
		t.Fatalf("another handoff has filed slices %v, %v", none, err)
	}

	r, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	put(now.Add(-time.Minute))
	if _, err := r.PruneHandoffs(ctx, now); err != nil {
		t.Fatal(err)
	}
	if left, err := s.FiledSlices(ctx, id); err != nil || len(left) != 0 {
		t.Fatalf("a pruned handoff left slices %v, %v", left, err)
	}
}

// A plan in a project keeps the umbrella issue that it made, and which of its issues wait for their start: the
// App files all of them first.
func TestHandoffSlicesOfAProjectAreStartedLast(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	const id = "abcdefghijklmnopqrstuvwx27"
	if err := s.PutHandoff(ctx, Handoff{ID: id, Principal: "human:alice", Args: json.RawMessage(`{}`), Plan: json.RawMessage(`{}`),
		Hash: "sha256:7777777777777777777777777777777777777777777777777777777777777777", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	filed := func(want ...FiledSlice) {
		t.Helper()
		got, err := s.FiledSlices(ctx, id)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("filed = %+v, %v, want %+v", got, err, want)
		}
	}
	first, byHand, third := FiledSlice{Slice: 1, Issue: 101, ToStart: true}, FiledSlice{Slice: 2, Issue: 42}, FiledSlice{Slice: 3, Issue: 7, ToStart: true}
	umbrella := FiledSlice{Slice: UmbrellaSlice, Issue: 100}
	for _, f := range []FiledSlice{umbrella, first, byHand, third} {
		if _, ok, err := s.ClaimHandoffSlice(ctx, id, f.Slice, now, now.Add(time.Minute)); !ok || err != nil {
			t.Fatalf("slice %d is not free: %v", f.Slice, err)
		}
		if err := s.RecordHandoffSlice(ctx, id, f, now); err != nil {
			t.Fatal(err)
		}
	}
	filed(first, byHand, third, umbrella)
	if _, ok, err := s.ClaimHandoffSlice(ctx, id, 1, now.Add(time.Hour), now.Add(2*time.Hour)); ok || err != nil {
		t.Fatalf("an issue that is filed is filed again: %v %v", ok, err)
	}
	if err := s.RecordSlicesStarted(ctx, id, []int{1}); err != nil {
		t.Fatal(err)
	}
	first.ToStart = false
	filed(first, byHand, third, umbrella)
}
