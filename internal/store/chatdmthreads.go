// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// ChatDMThreadTTL is how long a per-participant DM thread binding lives past its last activity.
	ChatDMThreadTTL = 30 * 24 * time.Hour
	// ChatMentionDeliveryTTL is how long a mention delivery record is retained to prevent duplicates.
	ChatMentionDeliveryTTL = 30 * 24 * time.Hour
)

// ChatDMThread binds one participant's DM thread to a team room and tracks the highest event seq
// delivered into that thread.
type ChatDMThread struct {
	Provider  string
	Workspace string
	RoomID    string
	UserID    string
	Channel   string
	Thread    string
	LastSeq   int64
	CreatedAt time.Time
	UpdatedAt time.Time
	ExpiresAt time.Time
}

const chatDMThreadColumns = `provider, workspace_id, room_id, user_id, channel_id, thread_id, last_seq, created_at, updated_at, expires_at`

func scanChatDMThread(r pgx.Row) (t ChatDMThread, err error) {
	err = r.Scan(&t.Provider, &t.Workspace, &t.RoomID, &t.UserID, &t.Channel, &t.Thread,
		&t.LastSeq, &t.CreatedAt, &t.UpdatedAt, &t.ExpiresAt)
	return t, err
}

// UpsertChatDMThread inserts or updates the DM thread binding for (provider, workspace, roomID,
// userID), keeping GREATEST(last_seq) and refreshing updated_at to now and expires_at to now +
// ChatDMThreadTTL.
func (s *Store) UpsertChatDMThread(ctx context.Context, t ChatDMThread, now time.Time) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO chat_dm_threads (`+chatDMThreadColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8, $9)
		ON CONFLICT (provider, workspace_id, room_id, user_id) DO UPDATE SET
			channel_id = EXCLUDED.channel_id,
			thread_id = EXCLUDED.thread_id,
			last_seq = GREATEST(chat_dm_threads.last_seq, EXCLUDED.last_seq),
			updated_at = EXCLUDED.updated_at,
			expires_at = EXCLUDED.expires_at`,
		t.Provider, t.Workspace, t.RoomID, t.UserID, t.Channel, t.Thread, t.LastSeq, now, now.Add(ChatDMThreadTTL))
	if err != nil {
		return fmt.Errorf("store: upsert chat dm thread: %w", err)
	}
	return nil
}

// ChatDMThreadsByRoom reads up to 50 live (unexpired) DM thread bindings for roomID in (provider,
// workspace), ordered by (created_at, user_id); none returns an empty, non-nil slice.
func (s *Store) ChatDMThreadsByRoom(ctx context.Context, provider, workspace, roomID string, now time.Time) ([]ChatDMThread, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+chatDMThreadColumns+` FROM chat_dm_threads
		WHERE provider = $1 AND workspace_id = $2 AND room_id = $3 AND expires_at > $4
		ORDER BY created_at, user_id
		LIMIT 50`, provider, workspace, roomID, now)
	if err != nil {
		return nil, fmt.Errorf("store: chat dm threads by room: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ChatDMThread, error) { return scanChatDMThread(r) })
	if err != nil {
		return nil, fmt.Errorf("store: chat dm threads by room: %w", err)
	}
	if out == nil {
		out = []ChatDMThread{}
	}
	return out, nil
}

// ChatDMThreadByChannel reads a live (unexpired) DM thread binding by (channelID, threadID); found
// is false when none exists.
func (s *Store) ChatDMThreadByChannel(ctx context.Context, provider, workspace, channelID, threadID string, now time.Time) (ChatDMThread, bool, error) {
	t, err := scanChatDMThread(s.pool.QueryRow(ctx, `SELECT `+chatDMThreadColumns+` FROM chat_dm_threads
		WHERE provider = $1 AND workspace_id = $2 AND channel_id = $3 AND thread_id = $4 AND expires_at > $5`,
		provider, workspace, channelID, threadID, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return ChatDMThread{}, false, nil
	}
	if err != nil {
		return ChatDMThread{}, false, fmt.Errorf("store: chat dm thread by channel: %w", err)
	}
	return t, true, nil
}

// ChatMentionDeliveredUsers returns the set of user IDs that already received a live (unexpired)
// mention delivery for (provider, workspace, roomID, seq).
func (s *Store) ChatMentionDeliveredUsers(ctx context.Context, provider, workspace, roomID string, seq int64, now time.Time) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT user_id FROM chat_mention_deliveries
		WHERE provider = $1 AND workspace_id = $2 AND room_id = $3 AND seq = $4 AND expires_at > $5`,
		provider, workspace, roomID, seq, now)
	if err != nil {
		return nil, fmt.Errorf("store: chat mention delivered users: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var userID string
		if err := rows.Scan(&userID); err != nil {
			return nil, fmt.Errorf("store: chat mention delivered users: %w", err)
		}
		out[userID] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: chat mention delivered users: %w", err)
	}
	return out, nil
}

// RecordChatMentionDelivery records a mention delivery for (provider, workspace, roomID, seq,
// userID) with expiry now + ChatMentionDeliveryTTL. alreadyDelivered is true when a row already
// existed for that key.
func (s *Store) RecordChatMentionDelivery(ctx context.Context, provider, workspace, roomID string, seq int64, userID string, now time.Time) (alreadyDelivered bool, err error) {
	tag, err := s.pool.Exec(ctx, `INSERT INTO chat_mention_deliveries
		(provider, workspace_id, room_id, seq, user_id, delivered_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (provider, workspace_id, room_id, seq, user_id) DO NOTHING`,
		provider, workspace, roomID, seq, userID, now, now.Add(ChatMentionDeliveryTTL))
	if err != nil {
		return false, fmt.Errorf("store: record chat mention delivery: %w", err)
	}
	return tag.RowsAffected() == 0, nil
}

// PurgeChatDMThreads deletes DM thread bindings expired at or before now; called as
// rooms_retention.
func (s *Store) PurgeChatDMThreads(ctx context.Context, now time.Time) (int64, error) {
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('public.chat_dm_threads') IS NOT NULL`).Scan(&exists); err != nil {
		return 0, fmt.Errorf("store: purge chat dm threads: %w", err)
	}
	if !exists {
		return 0, nil
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM chat_dm_threads WHERE expires_at <= $1`, now)
	if err != nil {
		return 0, fmt.Errorf("store: purge chat dm threads: %w", err)
	}
	return tag.RowsAffected(), nil
}

// PurgeChatMentionDeliveries deletes mention delivery records expired at or before now; called as
// rooms_retention.
func (s *Store) PurgeChatMentionDeliveries(ctx context.Context, now time.Time) (int64, error) {
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('public.chat_mention_deliveries') IS NOT NULL`).Scan(&exists); err != nil {
		return 0, fmt.Errorf("store: purge chat mention deliveries: %w", err)
	}
	if !exists {
		return 0, nil
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM chat_mention_deliveries WHERE expires_at <= $1`, now)
	if err != nil {
		return 0, fmt.Errorf("store: purge chat mention deliveries: %w", err)
	}
	return tag.RowsAffected(), nil
}
