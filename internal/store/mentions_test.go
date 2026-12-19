// SPDX-License-Identifier: Apache-2.0

package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Smana/maku/internal/envelope"
)

func teamCommentDraft(roomID, client string, n int64, text string, mentions []string) envelope.Draft {
	return envelope.Draft{
		RoomID:       roomID,
		Actor:        envelope.Actor{Kind: envelope.ActorHuman, ID: "human:bob"},
		Type:         envelope.Message,
		Origin:       envelope.OriginClient,
		OriginClient: client,
		OriginSeq:    n,
		Payload: envelope.Must(envelope.MessagePayload{
			Kind:     envelope.KindTeamComment,
			Text:     text,
			Delivery: envelope.DeliveryNone,
			Via:      "web",
			Mentions: mentions,
		}),
	}
}

func TestMentionsCRUDAndIdempotency(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)

	const room2 = "4kq7x2mb"
	if _, err := s.EnsureRoom(ctx, NewRoom{ID: room2, Driver: "system:factory", Retention: 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}

	// Empty lists are non-nil.
	got, err := s.UnreadMentions(ctx, "bob", "")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty UnreadMentions = (%#v, %v), want empty non-nil slice", got, err)
	}
	if n, err := s.RecordMentions(ctx, room, 2, "alice", nil); err != nil || n != 0 {
		t.Fatalf("RecordMentions(nil) = (%d, %v), want (0, nil)", n, err)
	}

	// Recording mentions (including an intra-call duplicate) inserts each target once.
	n, err := s.RecordMentions(ctx, room, 2, "alice", []string{"bob", "carol", "bob"})
	if err != nil || n != 2 {
		t.Fatalf("RecordMentions first = (%d, %v), want (2, nil)", n, err)
	}
	// Replay on same (room, seq, target) is idempotent; a new target is still recorded.
	n, err = s.RecordMentions(ctx, room, 2, "alice", []string{"bob", "dave"})
	if err != nil || n != 1 {
		t.Fatalf("RecordMentions replay+new = (%d, %v), want (1, nil)", n, err)
	}
	// Second mention for bob in room2.
	if n, err := s.RecordMentions(ctx, room2, 3, "carol", []string{"bob"}); err != nil || n != 1 {
		t.Fatalf("RecordMentions room2 = (%d, %v), want (1, nil)", n, err)
	}

	// UnreadMentions matches case-insensitively and returns newest first.
	bobAll, err := s.UnreadMentions(ctx, "BOB", "")
	if err != nil {
		t.Fatalf("UnreadMentions(BOB, all): %v", err)
	}
	if len(bobAll) != 2 {
		t.Fatalf("UnreadMentions(BOB, all) = %+v, want 2 rows", bobAll)
	}
	if bobAll[0].RoomID != room2 || bobAll[0].Seq != 3 || bobAll[0].AuthorLogin != "carol" || bobAll[0].TargetLogin != "bob" || bobAll[0].ReadAt != nil || bobAll[0].ID <= 0 || bobAll[0].CreatedAt.IsZero() {
		t.Fatalf("bobAll[0] = %+v, want room2 seq 3 from carol", bobAll[0])
	}
	if bobAll[1].RoomID != room || bobAll[1].Seq != 2 || bobAll[1].AuthorLogin != "alice" || bobAll[1].TargetLogin != "bob" || bobAll[1].ReadAt != nil {
		t.Fatalf("bobAll[1] = %+v, want room seq 2 from alice", bobAll[1])
	}

	// Room filter restricts results to one room.
	bobRoom, err := s.UnreadMentions(ctx, "bob", room)
	if err != nil || len(bobRoom) != 1 || bobRoom[0].RoomID != room {
		t.Fatalf("UnreadMentions(bob, room) = (%+v, %v), want 1 row in %s", bobRoom, err, room)
	}

	// MarkMentionsRead marks only bob's unread mentions in room, leaving room2 and carol unread.
	readAt := time.Date(2026, 12, 22, 14, 0, 0, 0, time.UTC)
	marked, err := s.MarkMentionsRead(ctx, room, "Bob", readAt)
	if err != nil || marked != 1 {
		t.Fatalf("MarkMentionsRead = (%d, %v), want (1, nil)", marked, err)
	}
	// Repeat is idempotent and does not overwrite read_at.
	markedAgain, err := s.MarkMentionsRead(ctx, room, "bob", readAt.Add(time.Hour))
	if err != nil || markedAgain != 0 {
		t.Fatalf("MarkMentionsRead repeat = (%d, %v), want (0, nil)", markedAgain, err)
	}
	var storedReadAt time.Time
	if err := s.pool.QueryRow(ctx, `SELECT read_at FROM team_mentions WHERE room_id = $1 AND seq = 2 AND target_login = 'bob'`, room).Scan(&storedReadAt); err != nil {
		t.Fatalf("read stored read_at: %v", err)
	}
	if !storedReadAt.Equal(readAt) {
		t.Fatalf("stored read_at = %v, want %v", storedReadAt, readAt)
	}

	// bob still has room2 unread; carol still has room unread.
	bobAfter, err := s.UnreadMentions(ctx, "bob", "")
	if err != nil || len(bobAfter) != 1 || bobAfter[0].RoomID != room2 {
		t.Fatalf("bob after mark read = (%+v, %v), want only room2", bobAfter, err)
	}
	carolAfter, err := s.UnreadMentions(ctx, "carol", "")
	if err != nil || len(carolAfter) != 1 || carolAfter[0].RoomID != room {
		t.Fatalf("carol after bob mark read = (%+v, %v), want 1 row in room", carolAfter, err)
	}

	// Empty login is a safe no-op.
	if empty, err := s.UnreadMentions(ctx, "", ""); err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("UnreadMentions empty login = (%#v, %v), want empty non-nil slice", empty, err)
	}
	if n, err := s.MarkMentionsRead(ctx, room, "", time.Time{}); err != nil || n != 0 {
		t.Fatalf("MarkMentionsRead empty login = (%d, %v), want (0, nil)", n, err)
	}
}

func TestMentionConstraints(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)

	cases := []struct {
		name        string
		roomID      string
		seq         int64
		authorLogin string
		targets     []string
	}{
		{"invalid room id", "NOT-BASE32", 1, "alice", []string{"bob"}},
		{"non-positive seq", room, 0, "alice", []string{"bob"}},
		{"empty target login", room, 1, "alice", []string{""}},
		{"uppercase target login", room, 1, "alice", []string{"Bob"}},
		{"target login too long", room, 1, "alice", []string{strings.Repeat("a", 40)}},
		{"author login too long", room, 1, strings.Repeat("a", 40), []string{"bob"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.RecordMentions(ctx, tc.roomID, tc.seq, tc.authorLogin, tc.targets)
			var pg *pgconn.PgError
			if !errors.As(err, &pg) || pg.Code != "23514" {
				t.Fatalf("RecordMentions(%+v) err = %v, want SQLSTATE 23514", tc, err)
			}
		})
	}
}

func TestLatestTeamComments(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)

	// Empty room returns empty non-nil slice.
	empty, err := s.LatestTeamComments(ctx, room, 5)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty LatestTeamComments = (%#v, %v), want empty non-nil slice", empty, err)
	}

	// Interleave regular chat, state_changed, task_amended, and 4 team_comment events.
	if _, _, err := s.Append(ctx, draft("agent:x", 1)); err != nil {
		t.Fatal(err)
	}
	tc1, _, err := s.Append(ctx, teamCommentDraft(room, "human:alice:s1", 1, "first note", []string{"bob"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Append(ctx, envelope.Draft{
		RoomID:       room,
		Actor:        envelope.Actor{Kind: envelope.ActorHuman, ID: "human:alice"},
		Type:         envelope.Message,
		Origin:       envelope.OriginClient,
		OriginClient: "human:alice:s1",
		OriginSeq:    2,
		Payload: envelope.Must(envelope.MessagePayload{
			Kind:     envelope.KindTaskAmended,
			Text:     "amendment",
			Delivery: envelope.DeliveryNone,
		}),
	}); err != nil {
		t.Fatal(err)
	}
	tc2, _, err := s.Append(ctx, teamCommentDraft(room, "human:alice:s1", 3, "second note", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Append(ctx, envelope.Draft{
		RoomID:       room,
		Actor:        envelope.Actor{Kind: envelope.ActorSystem, ID: "system:factory"},
		Type:         envelope.StateChanged,
		Origin:       envelope.OriginClient,
		OriginClient: "system:factory:s1",
		OriginSeq:    1,
		Payload:      envelope.StatePayload("task", map[string]any{"phase": "Implementing"}),
	}); err != nil {
		t.Fatal(err)
	}
	tc3, _, err := s.Append(ctx, teamCommentDraft(room, "human:alice:s1", 4, "third note", nil))
	if err != nil {
		t.Fatal(err)
	}
	tc4, _, err := s.Append(ctx, teamCommentDraft(room, "human:alice:s1", 5, "fourth note", nil))
	if err != nil {
		t.Fatal(err)
	}
	// Defense-in-depth: an agent-authored message carrying kind=team_comment must be ignored.
	if _, _, err := s.Append(ctx, envelope.Draft{
		RoomID:       room,
		RunID:        "7f3cq2xz",
		Actor:        envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:7f3cq2xz", Role: "implementer"},
		Type:         envelope.Message,
		Origin:       envelope.OriginHarness,
		OriginClient: "agent:x",
		OriginSeq:    2,
		Payload: envelope.Must(envelope.MessagePayload{
			Kind:     envelope.KindTeamComment,
			Text:     "spoofed by agent",
			Delivery: envelope.DeliveryNone,
		}),
	}); err != nil {
		t.Fatal(err)
	}

	// limit <= 0 returns empty non-nil slice.
	zero, err := s.LatestTeamComments(ctx, room, 0)
	if err != nil || zero == nil || len(zero) != 0 {
		t.Fatalf("limit=0 LatestTeamComments = (%#v, %v), want empty non-nil slice", zero, err)
	}

	// Bounded limit=3 returns the 3 newest team_comments deterministically (seq DESC).
	got, err := s.LatestTeamComments(ctx, room, 3)
	if err != nil {
		t.Fatalf("LatestTeamComments(3): %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len(LatestTeamComments(3)) = %d, want 3", len(got))
	}
	wantSeqs := []int64{tc4.Seq, tc3.Seq, tc2.Seq}
	for i, want := range wantSeqs {
		if got[i].Seq != want {
			t.Fatalf("got[%d].Seq = %d, want %d (all seqs: %v)", i, got[i].Seq, want, []int64{got[0].Seq, got[1].Seq, got[2].Seq})
		}
		if got[i].Type != envelope.Message || got[i].RoomID != room {
			t.Fatalf("got[%d] = %+v, want message in %s", i, got[i], room)
		}
	}

	// Higher limit returns all 4 and never includes non-team_comment events.
	all, err := s.LatestTeamComments(ctx, room, 20)
	if err != nil || len(all) != 4 || all[3].Seq != tc1.Seq {
		t.Fatalf("LatestTeamComments(20) = (%d events, %v), want 4 ending at seq %d", len(all), err, tc1.Seq)
	}

	// D4: team_comment events (by human:bob) never enter the agent queue or four-eyes Prompters
	// (only human:alice's task_amended above is a prompter).
	prompters, err := s.Prompters(ctx, room, "7f3cq2xz")
	if err != nil {
		t.Fatalf("Prompters: %v", err)
	}
	if len(prompters) != 1 || prompters[0] != "human:alice" {
		t.Fatalf("Prompters after team_comment = %v, want [human:alice] only", prompters)
	}
	q, err := s.Queue(ctx, room)
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	if len(q) != 0 {
		t.Fatalf("Queue after team_comment = %+v, want empty", q)
	}
}

func TestMentionRetentionAndGrants(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)

	const expiredRoom = "expiredm"
	if _, err := s.EnsureRoom(ctx, NewRoom{ID: expiredRoom, Driver: "system:factory", Retention: 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordMentions(ctx, room, 2, "alice", []string{"bob"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordMentions(ctx, expiredRoom, 2, "alice", []string{"bob", "carol"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseRoom(ctx, expiredRoom, "done"); err != nil {
		t.Fatal(err)
	}
	// Sealed rooms are excluded from UnreadMentions even before retention purges their rows.
	if sealedMentions, err := s.UnreadMentions(ctx, "bob", expiredRoom); err != nil || len(sealedMentions) != 0 {
		t.Fatalf("UnreadMentions for sealed room = (%+v, %v), want empty", sealedMentions, err)
	}
	forge(t, super, `UPDATE rooms SET closed_at = now() - interval '2 days' WHERE room_id = 'expiredm'`)

	// Broker cannot DELETE from team_mentions, and SC-10 events grants stay append-only.
	for _, sql := range []string{
		`DELETE FROM team_mentions`,
		`UPDATE events SET payload = '{}'`,
		`DELETE FROM events`,
	} {
		_, err := s.pool.Exec(ctx, sql)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "42501" {
			t.Fatalf("broker %s: want SQLSTATE 42501, got %v", sql, err)
		}
	}

	r, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	// Retention cannot read logins or full rows from team_mentions.
	for _, sql := range []string{
		`SELECT target_login FROM team_mentions`,
		`SELECT author_login FROM team_mentions`,
		`SELECT * FROM team_mentions`,
	} {
		_, err := r.pool.Exec(ctx, sql)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "42501" {
			t.Fatalf("retention %s: want SQLSTATE 42501, got %v", sql, err)
		}
	}

	// Retention cannot delete mentions of a live room.
	tag, err := r.pool.Exec(ctx, fmt.Sprintf(`DELETE FROM team_mentions WHERE room_id = '%s'`, room))
	if err != nil || tag.RowsAffected() != 0 {
		t.Fatalf("retention DELETE live room = (%d, %v), want (0, nil)", tag.RowsAffected(), err)
	}

	// PurgeExpired deletes the expired room and its mentions while keeping live room mentions.
	purgedRooms, _, err := r.PurgeExpired(ctx)
	if err != nil || purgedRooms != 1 {
		t.Fatalf("PurgeExpired = (%d, %v), want 1 room", purgedRooms, err)
	}
	var remainingExpired int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM team_mentions WHERE room_id = $1`, expiredRoom).Scan(&remainingExpired); err != nil || remainingExpired != 0 {
		t.Fatalf("expired room team_mentions rows after purge = (%d, %v), want 0", remainingExpired, err)
	}
	liveMentions, err := s.UnreadMentions(ctx, "bob", room)
	if err != nil || len(liveMentions) != 1 {
		t.Fatalf("live room mentions after purge = (%+v, %v), want 1", liveMentions, err)
	}
}
