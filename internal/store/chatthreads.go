// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ChatThreadTTL is how long a thread binding lives past its last activity.
const ChatThreadTTL = 30 * 24 * time.Hour

// ChatThread binds a provider's thread (or DM) to the room its task runs in.
type ChatThread struct {
	Provider, Workspace, Channel, Thread string
	RoomID, Repository                   string
	AuthorUser, FilerUser                string
	IsDM                                 bool
	FeedChannelID, FeedMessageID         string
	PinnedMessageID, TaskID              string
	CreatedAt, UpdatedAt, ExpiresAt      time.Time
}

// ChatThreadPatch sets the fields that are non-nil, and always refreshes the expiry.
type ChatThreadPatch struct {
	FeedChannelID, FeedMessageID, PinnedMessageID, TaskID *string
}

const chatThreadColumns = `provider, workspace_id, channel_id, thread_id, room_id, repository, author_user_id, filer_user_id,
	is_dm, feed_channel_id, feed_message_id, pinned_message_id, task_id, created_at, updated_at, expires_at`

func scanChatThread(r pgx.Row) (t ChatThread, err error) {
	err = r.Scan(&t.Provider, &t.Workspace, &t.Channel, &t.Thread, &t.RoomID, &t.Repository, &t.AuthorUser, &t.FilerUser,
		&t.IsDM, &t.FeedChannelID, &t.FeedMessageID, &t.PinnedMessageID, &t.TaskID, &t.CreatedAt, &t.UpdatedAt, &t.ExpiresAt)
	return t, err
}

// UpsertChatThread stores t, replacing the binding of the same thread, and refreshes its expiry to
// now + ChatThreadTTL. created_at keeps its first value.
func (s *Store) UpsertChatThread(ctx context.Context, t ChatThread, now time.Time) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO chat_threads (`+chatThreadColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $14, $15)
		ON CONFLICT (provider, workspace_id, channel_id, thread_id) DO UPDATE SET
			room_id = EXCLUDED.room_id, repository = EXCLUDED.repository, author_user_id = EXCLUDED.author_user_id,
			filer_user_id = EXCLUDED.filer_user_id, is_dm = EXCLUDED.is_dm, feed_channel_id = EXCLUDED.feed_channel_id,
			feed_message_id = EXCLUDED.feed_message_id, pinned_message_id = EXCLUDED.pinned_message_id,
			task_id = EXCLUDED.task_id, updated_at = EXCLUDED.updated_at, expires_at = EXCLUDED.expires_at`,
		t.Provider, t.Workspace, t.Channel, t.Thread, t.RoomID, t.Repository, t.AuthorUser, t.FilerUser,
		t.IsDM, t.FeedChannelID, t.FeedMessageID, t.PinnedMessageID, t.TaskID, now, now.Add(ChatThreadTTL))
	return err
}

// ChatThread reads a live (unexpired) binding by thread; found is false when there is none.
func (s *Store) ChatThread(ctx context.Context, provider, workspace, channel, thread string, now time.Time) (ChatThread, bool, error) {
	t, err := scanChatThread(s.pool.QueryRow(ctx, `SELECT `+chatThreadColumns+` FROM chat_threads
		WHERE provider = $1 AND workspace_id = $2 AND channel_id = $3 AND thread_id = $4 AND expires_at > $5`,
		provider, workspace, channel, thread, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return ChatThread{}, false, nil
	}
	return t, err == nil, err
}

// ChatThreadByRoom reads a live binding by its room; found is false when there is none.
func (s *Store) ChatThreadByRoom(ctx context.Context, provider, workspace, roomID string, now time.Time) (ChatThread, bool, error) {
	t, err := scanChatThread(s.pool.QueryRow(ctx, `SELECT `+chatThreadColumns+` FROM chat_threads
		WHERE provider = $1 AND workspace_id = $2 AND room_id = $3 AND expires_at > $4`,
		provider, workspace, roomID, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return ChatThread{}, false, nil
	}
	return t, err == nil, err
}

// PatchChatThread sets p's non-nil fields on a live binding and refreshes its expiry; found is
// false when there is no live binding.
func (s *Store) PatchChatThread(ctx context.Context, provider, workspace, channel, thread string, p ChatThreadPatch, now time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE chat_threads SET
			feed_channel_id = COALESCE($5, feed_channel_id), feed_message_id = COALESCE($6, feed_message_id),
			pinned_message_id = COALESCE($7, pinned_message_id), task_id = COALESCE($8, task_id),
			updated_at = $9, expires_at = $10
		WHERE provider = $1 AND workspace_id = $2 AND channel_id = $3 AND thread_id = $4 AND expires_at > $9`,
		provider, workspace, channel, thread, p.FeedChannelID, p.FeedMessageID, p.PinnedMessageID, p.TaskID, now, now.Add(ChatThreadTTL))
	return tag.RowsAffected() > 0, err
}

// PurgeChatThreads deletes the bindings that expired before now: what the retention job calls, as
// rooms_retention. It returns how many it deleted.
func (s *Store) PurgeChatThreads(ctx context.Context, now time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM chat_threads WHERE expires_at < $1`, now)
	return tag.RowsAffected(), err
}
