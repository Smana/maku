// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"time"
)

// ChatReplayTTL is how long a signed request's key is remembered at least: twice Slack's +-5 minute
// skew.
const ChatReplayTTL = 10 * time.Minute

// ChatReplaySignedMargin is how long after its signed timestamp a key is remembered at least: the
// +-5 minute acceptance window plus a minute, so a row outlives the last instant its payload would
// still verify on any replica, whatever their skew (v5 §1.1).
const ChatReplaySignedMargin = 6 * time.Minute

// RecordChatReplay remembers key until the later of now + ChatReplayTTL and signedAt +
// ChatReplaySignedMargin, after deleting the expired keys. signedAt is the request's signed
// timestamp. inserted is false when the key is already remembered: the request is a replay.
func (s *Store) RecordChatReplay(ctx context.Context, provider, workspace, key string, signedAt, now time.Time) (inserted bool, err error) {
	expires := now.Add(ChatReplayTTL)
	if late := signedAt.Add(ChatReplaySignedMargin); late.After(expires) {
		expires = late
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM chat_replay_fence WHERE expires_at <= $1`, now); err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO chat_replay_fence (provider, workspace_id, replay_key, seen_at, expires_at)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, provider, workspace, key, now, expires)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, tx.Commit(ctx)
}

// PurgeChatReplayFence deletes the keys that expired by now: what the retention job calls, as
// rooms_retention. It returns how many it deleted.
func (s *Store) PurgeChatReplayFence(ctx context.Context, now time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM chat_replay_fence WHERE expires_at <= $1`, now)
	return tag.RowsAffected(), err
}
