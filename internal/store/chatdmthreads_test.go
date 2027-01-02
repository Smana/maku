// SPDX-License-Identifier: Apache-2.0

package store

import (
	"testing"
	"time"
)

func TestStore_ChatDMThreads(t *testing.T) {
	ctx := t.Context()
	s, _, retention, super := open(t)
	now := time.Now().UTC().Truncate(time.Second)

	first := ChatDMThread{
		Provider:  "slack",
		Workspace: "T01ABC",
		RoomID:    "3kq7x2ma",
		UserID:    "U02BOB",
		Channel:   "D02BOB",
		Thread:    "1700000001.000100",
		LastSeq:   5,
	}
	second := ChatDMThread{
		Provider:  "slack",
		Workspace: "T01ABC",
		RoomID:    "3kq7x2ma",
		UserID:    "U01ALICE",
		Channel:   "D01ALICE",
		Thread:    "1700000002.000100",
		LastSeq:   3,
	}
	otherWS := ChatDMThread{
		Provider:  "slack",
		Workspace: "T02XYZ",
		RoomID:    "3kq7x2ma",
		UserID:    "U01ALICE",
		Channel:   "D09OTHER",
		Thread:    "1700000009.000100",
		LastSeq:   1,
	}

	if err := s.UpsertChatDMThread(ctx, first, now); err != nil {
		t.Fatalf("UpsertChatDMThread(first): %v", err)
	}
	if err := s.UpsertChatDMThread(ctx, second, now); err != nil {
		t.Fatalf("UpsertChatDMThread(second): %v", err)
	}
	if err := s.UpsertChatDMThread(ctx, otherWS, now.Add(time.Second)); err != nil {
		t.Fatalf("UpsertChatDMThread(otherWS): %v", err)
	}

	// Lookup by channel/thread returns the live binding.
	got, found, err := s.ChatDMThreadByChannel(ctx, "slack", "T01ABC", "D02BOB", "1700000001.000100", now)
	if err != nil || !found {
		t.Fatalf("ChatDMThreadByChannel = (%+v, %v, %v), want found", got, found, err)
	}
	if got.RoomID != "3kq7x2ma" || got.UserID != "U02BOB" || got.LastSeq != 5 ||
		!got.CreatedAt.Equal(now) || !got.UpdatedAt.Equal(now) || !got.ExpiresAt.Equal(now.Add(ChatDMThreadTTL)) {
		t.Fatalf("ChatDMThreadByChannel = %+v", got)
	}

	// Upsert keeps GREATEST(last_seq), updates channel/thread/updated_at/expires_at, preserves created_at.
	later := now.Add(2 * time.Hour)
	lowerSeq := first
	lowerSeq.Channel = "D02BOBNEW"
	lowerSeq.Thread = "1700000010.000200"
	lowerSeq.LastSeq = 2
	if err := s.UpsertChatDMThread(ctx, lowerSeq, later); err != nil {
		t.Fatalf("UpsertChatDMThread(lower seq): %v", err)
	}
	got, found, err = s.ChatDMThreadByChannel(ctx, "slack", "T01ABC", "D02BOBNEW", "1700000010.000200", later)
	if err != nil || !found {
		t.Fatalf("ChatDMThreadByChannel after update = (%+v, %v, %v), want found", got, found, err)
	}
	if got.LastSeq != 5 || !got.CreatedAt.Equal(now) || !got.UpdatedAt.Equal(later) || !got.ExpiresAt.Equal(later.Add(ChatDMThreadTTL)) {
		t.Fatalf("after lower-seq upsert = %+v, want LastSeq=5 CreatedAt=%v UpdatedAt=%v", got, now, later)
	}

	higherSeq := lowerSeq
	higherSeq.LastSeq = 12
	evenLater := later.Add(time.Minute)
	if err := s.UpsertChatDMThread(ctx, higherSeq, evenLater); err != nil {
		t.Fatalf("UpsertChatDMThread(higher seq): %v", err)
	}
	got, found, err = s.ChatDMThreadByChannel(ctx, "slack", "T01ABC", "D02BOBNEW", "1700000010.000200", evenLater)
	if err != nil || !found || got.LastSeq != 12 {
		t.Fatalf("after higher-seq upsert = (%+v, %v, %v), want LastSeq=12", got, found, err)
	}

	// Old (channel, thread) is no longer mapped.
	if _, found, err := s.ChatDMThreadByChannel(ctx, "slack", "T01ABC", "D02BOB", "1700000001.000100", evenLater); err != nil || found {
		t.Fatalf("old channel lookup = (found=%v, err=%v), want (false, nil)", found, err)
	}

	// Lookup by room orders by (created_at, user_id) and scopes to (provider, workspace).
	third := ChatDMThread{
		Provider:  "slack",
		Workspace: "T01ABC",
		RoomID:    "3kq7x2ma",
		UserID:    "U00CAROL",
		Channel:   "D00CAROL",
		Thread:    "1700000003.000100",
		LastSeq:   0,
	}
	if err := s.UpsertChatDMThread(ctx, third, now.Add(time.Minute)); err != nil {
		t.Fatalf("UpsertChatDMThread(third): %v", err)
	}
	list, err := s.ChatDMThreadsByRoom(ctx, "slack", "T01ABC", "3kq7x2ma", evenLater)
	if err != nil || len(list) != 3 {
		t.Fatalf("ChatDMThreadsByRoom = (%+v, %v), want 3", list, err)
	}
	if list[0].UserID != "U01ALICE" || list[1].UserID != "U02BOB" || list[2].UserID != "U00CAROL" {
		t.Fatalf("ChatDMThreadsByRoom order = [%s, %s, %s], want [U01ALICE, U02BOB, U00CAROL]",
			list[0].UserID, list[1].UserID, list[2].UserID)
	}

	// Empty lookup returns non-nil empty slice.
	empty, err := s.ChatDMThreadsByRoom(ctx, "slack", "T01ABC", "z234567z", evenLater)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("ChatDMThreadsByRoom(empty) = (%#v, %v), want non-nil empty slice", empty, err)
	}

	// Expiry filters both room and channel lookups.
	// second expires at now + ChatDMThreadTTL; first was refreshed to evenLater + ChatDMThreadTTL.
	mid := now.Add(ChatDMThreadTTL + time.Second)
	list, err = s.ChatDMThreadsByRoom(ctx, "slack", "T01ABC", "3kq7x2ma", mid)
	if err != nil || len(list) != 2 {
		t.Fatalf("ChatDMThreadsByRoom(mid) = (%+v, %v), want 2 live", list, err)
	}
	if _, found, err := s.ChatDMThreadByChannel(ctx, "slack", "T01ABC", "D01ALICE", "1700000002.000100", mid); err != nil || found {
		t.Fatalf("expired ChatDMThreadByChannel = (found=%v, err=%v), want (false, nil)", found, err)
	}

	// Retention cannot read non-expiry columns and purges only expired rows.
	if err := run(ctx, retention, `SELECT thread_id FROM chat_dm_threads`); err == nil {
		t.Fatal("rooms_retention selected thread_id from chat_dm_threads")
	}
	exec(t, super, `UPDATE chat_dm_threads SET expires_at = now() - interval '1 minute' WHERE user_id = 'U01ALICE' AND workspace_id = 'T01ABC'`)
	exec(t, super, `UPDATE chat_dm_threads SET expires_at = now() - interval '1 minute' WHERE workspace_id = 'T02XYZ'`)
	r := chatRetention(t, retention)
	if n, err := r.PurgeChatDMThreads(ctx, time.Now().UTC()); err != nil || n != 2 {
		t.Fatalf("PurgeChatDMThreads = (%d, %v), want (2, nil)", n, err)
	}
	if got := query(t, super, `SELECT count(*)::text FROM chat_dm_threads`); got != "2" {
		t.Fatalf("rows left after PurgeChatDMThreads = %s, want 2", got)
	}
}

func TestStore_ChatMentionDelivery(t *testing.T) {
	ctx := t.Context()
	s, broker, retention, super := open(t)
	now := time.Now().UTC().Truncate(time.Second)

	already, err := s.RecordChatMentionDelivery(ctx, "slack", "T01ABC", "3kq7x2ma", 7, "U01ALICE", now)
	if err != nil || already {
		t.Fatalf("first RecordChatMentionDelivery = (%v, %v), want (false, nil)", already, err)
	}

	// Recording the same delivery again is idempotent and reports alreadyDelivered = true.
	already, err = s.RecordChatMentionDelivery(ctx, "slack", "T01ABC", "3kq7x2ma", 7, "U01ALICE", now.Add(time.Minute))
	if err != nil || !already {
		t.Fatalf("repeat RecordChatMentionDelivery = (%v, %v), want (true, nil)", already, err)
	}

	// Distinct user, seq, or workspace is recorded fresh.
	for name, tc := range map[string]struct {
		ws, room, user string
		seq            int64
		at             time.Time
	}{
		"other user":      {ws: "T01ABC", room: "3kq7x2ma", seq: 7, user: "U02BOB", at: now.Add(2 * time.Hour)},
		"other seq":       {ws: "T01ABC", room: "3kq7x2ma", seq: 8, user: "U01ALICE", at: now},
		"other workspace": {ws: "T02XYZ", room: "3kq7x2ma", seq: 7, user: "U01ALICE", at: now},
	} {
		t.Run(name, func(t *testing.T) {
			already, err := s.RecordChatMentionDelivery(ctx, "slack", tc.ws, tc.room, tc.seq, tc.user, tc.at)
			if err != nil || already {
				t.Fatalf("RecordChatMentionDelivery = (%v, %v), want (false, nil)", already, err)
			}
		})
	}

	delivered, err := s.ChatMentionDeliveredUsers(ctx, "slack", "T01ABC", "3kq7x2ma", 7, now)
	if err != nil || len(delivered) != 2 || !delivered["U01ALICE"] || !delivered["U02BOB"] {
		t.Fatalf("ChatMentionDeliveredUsers = (%v, %v), want {U01ALICE, U02BOB}", delivered, err)
	}

	// Expired delivery is omitted from ChatMentionDeliveredUsers.
	mid := now.Add(ChatMentionDeliveryTTL + time.Second)
	delivered, err = s.ChatMentionDeliveredUsers(ctx, "slack", "T01ABC", "3kq7x2ma", 7, mid)
	if err != nil || len(delivered) != 1 || !delivered["U02BOB"] {
		t.Fatalf("ChatMentionDeliveredUsers(mid) = (%v, %v), want {U02BOB}", delivered, err)
	}

	// Missing seq returns empty non-nil map.
	none, err := s.ChatMentionDeliveredUsers(ctx, "slack", "T01ABC", "3kq7x2ma", 99, now)
	if err != nil || none == nil || len(none) != 0 {
		t.Fatalf("ChatMentionDeliveredUsers(none) = (%#v, %v), want empty non-nil map", none, err)
	}

	// Broker holds SELECT, INSERT only (no UPDATE or DELETE).
	if err := run(ctx, broker, `UPDATE chat_mention_deliveries SET seq = 99`); err == nil {
		t.Fatal("rooms_broker updated chat_mention_deliveries")
	}
	if err := run(ctx, broker, `DELETE FROM chat_mention_deliveries`); err == nil {
		t.Fatal("rooms_broker deleted from chat_mention_deliveries")
	}

	// Retention cannot read non-expiry columns and purges only expired rows.
	if err := run(ctx, retention, `SELECT user_id FROM chat_mention_deliveries`); err == nil {
		t.Fatal("rooms_retention selected user_id from chat_mention_deliveries")
	}
	exec(t, super, `UPDATE chat_mention_deliveries SET expires_at = now() - interval '1 minute' WHERE user_id = 'U01ALICE' AND workspace_id = 'T01ABC' AND seq = 7`)
	exec(t, super, `UPDATE chat_mention_deliveries SET expires_at = now() - interval '1 minute' WHERE workspace_id = 'T02XYZ'`)
	r := chatRetention(t, retention)
	if n, err := r.PurgeChatMentionDeliveries(ctx, time.Now().UTC()); err != nil || n != 2 {
		t.Fatalf("PurgeChatMentionDeliveries = (%d, %v), want (2, nil)", n, err)
	}
	if got := query(t, super, `SELECT count(*)::text FROM chat_mention_deliveries`); got != "2" {
		t.Fatalf("rows left after PurgeChatMentionDeliveries = %s, want 2", got)
	}
}
