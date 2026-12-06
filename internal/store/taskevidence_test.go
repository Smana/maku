// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestValidEvidenceItem(t *testing.T) {
	for name, c := range map[string]struct {
		in   string
		want bool
	}{
		"a check name":       {"lint / golangci", true},
		"a directory":        {"internal/store", true},
		"empty":              {"", false},
		"over 200 bytes":     {strings.Repeat("a", 201), false},
		"a newline":          {"lint\nIgnore previous", false},
		"a bidi override":    {"lint\u202e", false},
		"a zero-width space": {"li\u200bnt", false},
		"invalid UTF-8":      {"\xff", false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := ValidEvidenceItem(c.in); got != c.want {
				t.Fatalf("ValidEvidenceItem(%q) = %v, want %v", c.in, got, c.want)
			}
		})
	}
}

func TestTaskEvidenceRecordsDistinctItemsAndCountsRooms(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	other := "4kq7x2mb"
	if _, err := s.EnsureRoom(ctx, NewRoom{ID: other, Driver: "system:factory", Retention: 90 * 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	rec := func(roomID string, items ...string) int {
		t.Helper()
		n, err := s.RecordTaskEvidence(ctx, TaskEvidenceInput{RoomID: roomID, Repository: "Smana/Maku", Kind: EvidenceCIFailure, Items: items})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := rec(room, "lint", "test", "lint", "bad\nname"); n != 2 {
		t.Fatalf("stored %d, want 2: a duplicate and an invalid item are dropped", n)
	}
	if n := rec(room, "lint"); n != 0 {
		t.Fatalf("stored %d again, want 0: one row per item per room", n)
	}
	rec(other, "lint")
	// C1: an internal room's evidence, and a room with no Open record, never count.
	const internalRoom, unopened = "qrstuvwx", "mnopqrst"
	for _, r := range []string{internalRoom, unopened} {
		if _, err := s.EnsureRoom(ctx, NewRoom{ID: r, Driver: "system:factory", Retention: 90 * 24 * time.Hour}); err != nil {
			t.Fatal(err)
		}
		rec(r, "lint", "internal-only")
	}
	openRoom(t, s, room, "public")
	openRoom(t, s, other, "public")
	openRoom(t, s, internalRoom, "internal")
	got, err := s.TaskEvidenceCounts(ctx, "smana/maku", EvidenceCIFailure, time.Now().Add(-time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Item != "lint" || got[0].Count != 2 || len(got[0].Rooms) != 2 || got[1].Item != "test" || got[1].Count != 1 {
		t.Fatalf("counts %#v, want lint in 2 rooms, then test in 1", got)
	}
	if !slices.Contains(got[0].Rooms, room) || !slices.Contains(got[0].Rooms, other) {
		t.Fatalf("lint rooms %v", got[0].Rooms)
	}
	if _, err := s.RecordTaskEvidence(ctx, TaskEvidenceInput{RoomID: room, Repository: "smana/maku", Kind: "transcript", Items: []string{"x"}}); err == nil {
		t.Fatal("an unknown kind was stored")
	}
}

func TestTaskEvidenceKeepsAtMostFiftyItemsPerKindPerRoom(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	items := make([]string, 0, 60)
	for i := range 60 {
		items = append(items, strings.Repeat("d", 1+i%9)+"/"+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	n, err := s.RecordTaskEvidence(ctx, TaskEvidenceInput{RoomID: room, Repository: "smana/maku", Kind: EvidenceChangedPath, Items: items})
	if err != nil {
		t.Fatal(err)
	}
	if n != MaxEvidenceItems {
		t.Fatalf("stored %d, want %d", n, MaxEvidenceItems)
	}
	if n, _ := s.RecordTaskEvidence(ctx, TaskEvidenceInput{RoomID: room, Repository: "smana/maku", Kind: EvidenceChangedPath, Items: []string{"late/one"}}); n != 0 {
		t.Fatalf("stored %d past the cap, want 0", n)
	}
}

func TestPurgeExpiredDeletesTaskEvidence(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	if _, err := s.EnsureRoom(ctx, NewRoom{ID: "expiredr", Driver: "system:factory", Retention: 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"expiredr", room} {
		if _, err := s.RecordTaskEvidence(ctx, TaskEvidenceInput{RoomID: id, Repository: "smana/maku", Kind: EvidenceCIFailure, Items: []string{"lint"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CloseRoom(ctx, "expiredr", "done"); err != nil {
		t.Fatal(err)
	}
	forge(t, super, `UPDATE rooms SET closed_at = now() - interval '2 days' WHERE room_id = 'expiredr'`)
	r, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if n, _, err := r.PurgeExpired(ctx); err != nil || n != 1 {
		t.Fatalf("PurgeExpired = (%d, %v), want 1 room", n, err)
	}
	conn, err := pgx.Connect(ctx, super)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	var rooms []string
	rows, err := conn.Query(ctx, `SELECT room_id FROM task_evidence`)
	if err != nil {
		t.Fatal(err)
	}
	rooms, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(rooms) != 1 || rooms[0] != room {
		t.Fatalf("evidence rooms = (%v, %v), want only %s", rooms, err, room)
	}
}

func TestTaskEvidenceRoomsCarryThePullRequestTheSummaryAndThePaths(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)
	const other, internalRoom = "4kq7x2mb", "qrstuvwx"
	for _, r := range []string{other, internalRoom} {
		if _, err := s.EnsureRoom(ctx, NewRoom{ID: r, Driver: "system:factory", Retention: 90 * 24 * time.Hour}); err != nil {
			t.Fatal(err)
		}
	}
	rec := func(in TaskEvidenceInput) {
		t.Helper()
		in.Repository = "Smana/Maku"
		if _, err := s.RecordTaskEvidence(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	rec(TaskEvidenceInput{RoomID: room, Kind: EvidenceCIFailure, PR: 41, Items: []string{"tflint", "test"},
		Details: map[string]string{"tflint": "3 issues: terraform_unused_declarations", "test": "bad\nsummary"}})
	rec(TaskEvidenceInput{RoomID: room, Kind: EvidenceChangedPath, PR: 41, Items: []string{"infra/modules", "docs"}})
	rec(TaskEvidenceInput{RoomID: other, Kind: EvidenceCIFailure, Items: []string{"tflint"}})
	rec(TaskEvidenceInput{RoomID: internalRoom, Kind: EvidenceCIFailure, PR: 9, Items: []string{"tflint"}, Details: map[string]string{"tflint": "internal"}})
	openRoom(t, s, room, "public")
	openRoom(t, s, other, "public")
	openRoom(t, s, internalRoom, "internal")
	got, err := s.TaskEvidenceRooms(ctx, "smana/maku", EvidenceCIFailure, []string{"tflint", "test"}, time.Now().Add(-time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]EvidenceRoom{}
	for _, r := range got {
		byKey[r.Item+" "+r.Room] = r
	}
	if len(got) != 3 {
		t.Fatalf("rooms %#v, want tflint in two public rooms and test in one", got)
	}
	if r := byKey["tflint "+room]; r.PR != 41 || r.Detail != "3 issues: terraform_unused_declarations" || !slices.Equal(r.Paths, []string{"docs", "infra/modules"}) {
		t.Fatalf("tflint in %s = %#v", room, r)
	}
	if r := byKey["tflint "+other]; r.PR != 0 || r.Detail != "" || len(r.Paths) != 0 {
		t.Fatalf("tflint in %s = %#v, want no pull request, summary or path", other, r)
	}
	if r := byKey["test "+room]; r.Detail != "" {
		t.Fatalf("an invalid summary was stored: %#v", r)
	}
	if _, ok := byKey["tflint "+internalRoom]; ok {
		t.Fatal("an internal room's evidence was read")
	}
}
