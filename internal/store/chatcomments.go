// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ChatCommentDedupTTL is how long an inbound chat-to-Team message id is remembered for deduplication.
const ChatCommentDedupTTL = 7 * 24 * time.Hour

// ChatCommentDedup records one inbound provider message mirrored into a room's log as a
// team_comment event, preventing duplicate appends when a chat adapter retries delivery.
type ChatCommentDedup struct {
	Provider  string
	Workspace string
	Channel   string
	MessageID string
	RoomID    string
	Seq       int64
}

// RecordChatCommentDedup inserts d into chat_comment_dedup with an expiry of now +
// ChatCommentDedupTTL. duplicate is true when (provider, workspace, channel, messageID) was
// already recorded, leaving the original row untouched.
func (s *Store) RecordChatCommentDedup(ctx context.Context, d ChatCommentDedup, now time.Time) (duplicate bool, err error) {
	tag, err := s.pool.Exec(ctx, `INSERT INTO chat_comment_dedup
		(provider, workspace_id, channel_id, message_id, room_id, seq, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (provider, workspace_id, channel_id, message_id) DO NOTHING`,
		d.Provider, d.Workspace, d.Channel, d.MessageID, d.RoomID, d.Seq, now, now.Add(ChatCommentDedupTTL))
	if err != nil {
		return false, fmt.Errorf("store: record chat comment dedup: %w", err)
	}
	return tag.RowsAffected() == 0, nil
}

// LookupChatCommentDedup checks whether (provider, workspace, channel, messageID) was already
// recorded, returning its room id and event seq when found.
func (s *Store) LookupChatCommentDedup(ctx context.Context, provider, workspace, channel, messageID string) (roomID string, seq int64, found bool, err error) {
	err = s.pool.QueryRow(ctx, `SELECT room_id, seq FROM chat_comment_dedup
		WHERE provider = $1 AND workspace_id = $2 AND channel_id = $3 AND message_id = $4`,
		provider, workspace, channel, messageID).Scan(&roomID, &seq)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, fmt.Errorf("store: lookup chat comment dedup: %w", err)
	}
	return roomID, seq, true, nil
}

// PurgeChatCommentDedup deletes dedup entries expired at or before now; called as rooms_retention.
func (s *Store) PurgeChatCommentDedup(ctx context.Context, now time.Time) (int64, error) {
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('public.chat_comment_dedup') IS NOT NULL`).Scan(&exists); err != nil {
		return 0, fmt.Errorf("store: purge chat comment dedup: %w", err)
	}
	if !exists {
		return 0, nil
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM chat_comment_dedup WHERE expires_at <= $1`, now)
	if err != nil {
		return 0, fmt.Errorf("store: purge chat comment dedup: %w", err)
	}
	return tag.RowsAffected(), nil
}
