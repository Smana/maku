// SPDX-License-Identifier: Apache-2.0

package store

import (
	"testing"
	"time"
)

func TestStore_ChatCommentDedup(t *testing.T) {
	ctx := t.Context()
	s, broker, retention, super := open(t)
	now := time.Now().UTC().Truncate(time.Second)

	first := ChatCommentDedup{
		Provider:  "slack",
		Workspace: "T01ABC",
		Channel:   "C01TEAM",
		MessageID: "1700000001.000100",
		RoomID:    "3kq7x2ma",
		Seq:       7,
	}
	dup, err := s.RecordChatCommentDedup(ctx, first, now)
	if err != nil || dup {
		t.Fatalf("first RecordChatCommentDedup = (%v, %v), want (false, nil)", dup, err)
	}

	gotRoom, gotSeq, found, err := s.LookupChatCommentDedup(ctx, "slack", "T01ABC", "C01TEAM", "1700000001.000100")
	if err != nil || !found || gotRoom != "3kq7x2ma" || gotSeq != 7 {
		t.Fatalf("LookupChatCommentDedup = (%q, %d, %v, %v), want (3kq7x2ma, 7, true, nil)", gotRoom, gotSeq, found, err)
	}

	// Same key again is a duplicate and keeps the first (room_id, seq).
	repeat := first
	repeat.RoomID = "4kq7x2mb"
	repeat.Seq = 99
	dup, err = s.RecordChatCommentDedup(ctx, repeat, now.Add(time.Minute))
	if err != nil || !dup {
		t.Fatalf("repeat RecordChatCommentDedup = (%v, %v), want (true, nil)", dup, err)
	}
	gotRoom, gotSeq, found, err = s.LookupChatCommentDedup(ctx, "slack", "T01ABC", "C01TEAM", "1700000001.000100")
	if err != nil || !found || gotRoom != "3kq7x2ma" || gotSeq != 7 {
		t.Fatalf("LookupChatCommentDedup after dup = (%q, %d, %v, %v), want (3kq7x2ma, 7, true, nil)", gotRoom, gotSeq, found, err)
	}

	// Distinct workspace, channel, or message is not a duplicate.
	for name, d := range map[string]ChatCommentDedup{
		"other workspace": {Provider: "slack", Workspace: "T02XYZ", Channel: "C01TEAM", MessageID: "1700000001.000100", RoomID: "3kq7x2ma", Seq: 8},
		"other channel":   {Provider: "slack", Workspace: "T01ABC", Channel: "C02TEAM", MessageID: "1700000001.000100", RoomID: "3kq7x2ma", Seq: 9},
		"other message":   {Provider: "slack", Workspace: "T01ABC", Channel: "C01TEAM", MessageID: "1700000002.000200", RoomID: "3kq7x2ma", Seq: 10},
	} {
		t.Run(name, func(t *testing.T) {
			dup, err := s.RecordChatCommentDedup(ctx, d, now)
			if err != nil || dup {
				t.Fatalf("RecordChatCommentDedup = (%v, %v), want (false, nil)", dup, err)
			}
		})
	}

	if _, _, found, err := s.LookupChatCommentDedup(ctx, "slack", "T01ABC", "C01TEAM", "missing"); err != nil || found {
		t.Fatalf("LookupChatCommentDedup(missing) = (found=%v, err=%v), want (false, nil)", found, err)
	}

	// Broker holds SELECT, INSERT only (no UPDATE or DELETE).
	if err := run(ctx, broker, `UPDATE chat_comment_dedup SET seq = 123`); err == nil {
		t.Fatal("rooms_broker updated chat_comment_dedup")
	}
	if err := run(ctx, broker, `DELETE FROM chat_comment_dedup`); err == nil {
		t.Fatal("rooms_broker deleted from chat_comment_dedup")
	}

	// Retention purges only expired rows (via PurgeExpired and PurgeChatCommentDedup) and cannot
	// read non-expiry columns (Ruling AX).
	if err := run(ctx, retention, `SELECT message_id FROM chat_comment_dedup`); err == nil {
		t.Fatal("rooms_retention selected message_id from chat_comment_dedup")
	}
	exec(t, super, `UPDATE chat_comment_dedup SET expires_at = now() - interval '1 minute' WHERE message_id = '1700000001.000100' AND workspace_id = 'T01ABC' AND channel_id = 'C01TEAM'`)
	r := chatRetention(t, retention)
	if _, _, err := r.PurgeExpired(ctx); err != nil {
		t.Fatalf("PurgeExpired: %v", err)
	}
	if got := query(t, super, `SELECT count(*)::text FROM chat_comment_dedup`); got != "3" {
		t.Fatalf("rows left after PurgeExpired = %s, want 3", got)
	}
	exec(t, super, `UPDATE chat_comment_dedup SET expires_at = now() - interval '1 minute' WHERE workspace_id = 'T02XYZ'`)
	if n, err := r.PurgeChatCommentDedup(ctx, time.Now().UTC()); err != nil || n != 1 {
		t.Fatalf("PurgeChatCommentDedup = (%d, %v), want (1, nil)", n, err)
	}
	if got := query(t, super, `SELECT count(*)::text FROM chat_comment_dedup`); got != "2" {
		t.Fatalf("rows left after PurgeChatCommentDedup = %s, want 2", got)
	}
}
