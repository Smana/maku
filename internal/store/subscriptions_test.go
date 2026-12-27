// SPDX-License-Identifier: Apache-2.0

package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestSubscriptionsCRUD(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)

	// Empty lists are non-nil.
	got, err := s.SubscriptionsFor(ctx, "human:alice")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty SubscriptionsFor = (%#v, %v), want empty non-nil slice", got, err)
	}
	subs, err := s.SubscribersOf(ctx, TargetRoom, room)
	if err != nil || subs == nil || len(subs) != 0 {
		t.Fatalf("empty SubscribersOf = (%#v, %v), want empty non-nil slice", subs, err)
	}

	// Upsert room and project subscriptions for two principals.
	first, err := s.UpsertSubscription(ctx, Subscription{
		Principal:  "human:alice",
		TargetKind: TargetRoom,
		TargetID:   room,
		Mode:       SubFollow,
	})
	if err != nil {
		t.Fatalf("upsert room follow: %v", err)
	}
	if first.Principal != "human:alice" || first.TargetKind != TargetRoom || first.TargetID != room || first.Mode != SubFollow || first.UpdatedAt.IsZero() {
		t.Fatalf("unexpected upserted row: %+v", first)
	}

	if _, err := s.UpsertSubscription(ctx, Subscription{
		Principal:  "human:alice",
		TargetKind: TargetProject,
		TargetID:   "k3f7a2qz",
		Mode:       SubFollow,
	}); err != nil {
		t.Fatalf("upsert project follow: %v", err)
	}
	if _, err := s.UpsertSubscription(ctx, Subscription{
		Principal:  "human:bob",
		TargetKind: TargetRoom,
		TargetID:   room,
		Mode:       SubMute,
	}); err != nil {
		t.Fatalf("upsert bob mute: %v", err)
	}

	// Idempotent re-upsert changes mode without creating duplicates.
	updated, err := s.UpsertSubscription(ctx, Subscription{
		Principal:  "human:alice",
		TargetKind: TargetRoom,
		TargetID:   room,
		Mode:       SubMute,
	})
	if err != nil {
		t.Fatalf("re-upsert room mute: %v", err)
	}
	if updated.Mode != SubMute || updated.UpdatedAt.Before(first.UpdatedAt) {
		t.Fatalf("re-upsert = %+v, want mode=%s and updated_at >= %v", updated, SubMute, first.UpdatedAt)
	}

	// SubscriptionsFor returns only alice's rows, sorted by (target_kind, target_id).
	alice, err := s.SubscriptionsFor(ctx, "human:alice")
	if err != nil {
		t.Fatalf("SubscriptionsFor alice: %v", err)
	}
	if len(alice) != 2 {
		t.Fatalf("SubscriptionsFor alice = %+v, want 2 rows", alice)
	}
	if alice[0].TargetKind != TargetProject || alice[0].TargetID != "k3f7a2qz" || alice[0].Mode != SubFollow {
		t.Fatalf("alice[0] = %+v, want project k3f7a2qz follow", alice[0])
	}
	if alice[1].TargetKind != TargetRoom || alice[1].TargetID != room || alice[1].Mode != SubMute {
		t.Fatalf("alice[1] = %+v, want room %s mute", alice[1], room)
	}

	// SubscribersOf returns both principals for the room, sorted by principal.
	roomSubs, err := s.SubscribersOf(ctx, TargetRoom, room)
	if err != nil {
		t.Fatalf("SubscribersOf room: %v", err)
	}
	if len(roomSubs) != 2 || roomSubs[0].Principal != "human:alice" || roomSubs[1].Principal != "human:bob" {
		t.Fatalf("SubscribersOf = %+v, want [human:alice, human:bob]", roomSubs)
	}

	// Delete removes the row and is idempotent on repeat.
	deleted, err := s.DeleteSubscription(ctx, "human:alice", TargetRoom, room)
	if err != nil || !deleted {
		t.Fatalf("DeleteSubscription = (%v, %v), want (true, nil)", deleted, err)
	}
	deletedAgain, err := s.DeleteSubscription(ctx, "human:alice", TargetRoom, room)
	if err != nil || deletedAgain {
		t.Fatalf("second DeleteSubscription = (%v, %v), want (false, nil)", deletedAgain, err)
	}
	alice, err = s.SubscriptionsFor(ctx, "human:alice")
	if err != nil || len(alice) != 1 || alice[0].TargetKind != TargetProject {
		t.Fatalf("SubscriptionsFor after delete = (%+v, %v), want only project row", alice, err)
	}
}

func TestSubscriptionConstraints(t *testing.T) {
	ctx := t.Context()
	s, _, _, _ := open(t)

	cases := []struct {
		name string
		sub  Subscription
	}{
		{"empty principal", Subscription{Principal: "", TargetKind: TargetRoom, TargetID: room, Mode: SubFollow}},
		{"principal too long", Subscription{Principal: strings.Repeat("a", 262), TargetKind: TargetRoom, TargetID: room, Mode: SubFollow}},
		{"invalid target kind", Subscription{Principal: "human:alice", TargetKind: "repo", TargetID: room, Mode: SubFollow}},
		{"invalid target id format", Subscription{Principal: "human:alice", TargetKind: TargetRoom, TargetID: "NOT-BASE32", Mode: SubFollow}},
		{"invalid mode", Subscription{Principal: "human:alice", TargetKind: TargetRoom, TargetID: room, Mode: "watch"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.UpsertSubscription(ctx, tc.sub)
			var pg *pgconn.PgError
			if !errors.As(err, &pg) || pg.Code != "23514" {
				t.Fatalf("UpsertSubscription(%+v) err = %v, want SQLSTATE 23514", tc.sub, err)
			}
		})
	}
}

func TestSubscriptionRetentionAndPurge(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)

	const (
		expiredRoom  = "expiredx"
		expiredRoom2 = "expiredy"
		projID       = "k3f7a2qz"
	)
	for _, id := range []string{expiredRoom, expiredRoom2} {
		if _, err := s.EnsureRoom(ctx, NewRoom{ID: id, Driver: "system:factory", Retention: 24 * time.Hour}); err != nil {
			t.Fatal(err)
		}
	}
	for _, sub := range []Subscription{
		{Principal: "human:alice", TargetKind: TargetRoom, TargetID: room, Mode: SubFollow},
		{Principal: "human:alice", TargetKind: TargetRoom, TargetID: expiredRoom, Mode: SubFollow},
		{Principal: "human:bob", TargetKind: TargetRoom, TargetID: expiredRoom, Mode: SubMute},
		{Principal: "human:alice", TargetKind: TargetRoom, TargetID: expiredRoom2, Mode: SubFollow},
		{Principal: "human:alice", TargetKind: TargetProject, TargetID: projID, Mode: SubFollow},
	} {
		if _, err := s.UpsertSubscription(ctx, sub); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{expiredRoom, expiredRoom2} {
		if err := s.CloseRoom(ctx, id, "done"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AnswerAdvice(ctx, "human:alice", expiredRoom, "off_course"); err != nil {
		t.Fatal(err)
	}
	if err := s.AnswerAdvice(ctx, "human:alice", room, "not_done"); err != nil {
		t.Fatal(err)
	}
	forge(t, super, `UPDATE rooms SET closed_at = now() - interval '2 days' WHERE room_id IN ('expiredx', 'expiredy')`)

	r, err := Open(ctx, retention, RoleRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	// Retention cannot read principals or modes.
	for _, sql := range []string{
		`SELECT principal FROM room_subscriptions`,
		`SELECT mode FROM room_subscriptions`,
		`SELECT * FROM room_subscriptions`,
	} {
		_, err := r.pool.Exec(ctx, sql)
		if pg, ok := errors.AsType[*pgconn.PgError](err); !ok || pg.Code != "42501" {
			t.Fatalf("%s: want SQLSTATE 42501, got %v", sql, err)
		}
	}

	// Retention cannot purge a live room's subscriptions, but can purge an expired room's.
	if n, err := r.PurgeRoomSubscriptions(ctx, room); err != nil || n != 0 {
		t.Fatalf("retention PurgeRoomSubscriptions(live) = (%d, %v), want (0, nil)", n, err)
	}
	if n, err := r.PurgeRoomSubscriptions(ctx, expiredRoom2); err != nil || n != 1 {
		t.Fatalf("retention PurgeRoomSubscriptions(expired) = (%d, %v), want (1, nil)", n, err)
	}

	// PurgeExpired deletes both expired rooms and any remaining subscriptions, keeping live room & project rows.
	purgedRooms, _, err := r.PurgeExpired(ctx)
	if err != nil || purgedRooms != 2 {
		t.Fatalf("PurgeExpired = (%d, %v), want 2 rooms", purgedRooms, err)
	}
	if _, asked, err := s.AdviceAnswer(ctx, "human:alice", expiredRoom); err != nil || asked {
		t.Fatalf("expired room advice answer after purge = (%v, %v), want false", asked, err)
	}
	if got, asked, err := s.AdviceAnswer(ctx, "human:alice", room); err != nil || !asked || got.Answer != "not_done" {
		t.Fatalf("live room advice answer after purge = (%+v, %v, %v), want not_done", got, asked, err)
	}
	expiredSubs, err := s.SubscribersOf(ctx, TargetRoom, expiredRoom)
	if err != nil || len(expiredSubs) != 0 {
		t.Fatalf("expired room subscribers after purge = (%+v, %v), want empty", expiredSubs, err)
	}
	liveSubs, err := s.SubscribersOf(ctx, TargetRoom, room)
	if err != nil || len(liveSubs) != 1 {
		t.Fatalf("live room subscribers after purge = (%+v, %v), want 1", liveSubs, err)
	}
	projSubs, err := s.SubscribersOf(ctx, TargetProject, projID)
	if err != nil || len(projSubs) != 1 {
		t.Fatalf("project subscribers after purge = (%+v, %v), want 1", projSubs, err)
	}

	// Broker can also purge subscriptions for a room directly.
	if n, err := s.PurgeRoomSubscriptions(ctx, room); err != nil || n != 1 {
		t.Fatalf("broker PurgeRoomSubscriptions(live) = (%d, %v), want (1, nil)", n, err)
	}
}
