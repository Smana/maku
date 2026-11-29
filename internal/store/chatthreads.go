// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrChatThreadConflict is a write that names a live thread, or a live thread's room, with another
// identity (room, thread, repository, author or filer): a row is bound at its first write (v5 §1.1).
var ErrChatThreadConflict = errors.New("store: the chat thread is bound to another identity")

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

// UpsertChatThread binds t at its first write and refreshes its expiry to now + ChatThreadTTL. The
// same binding again only refreshes the expiry: the presentation columns are PatchChatThread's. A
// live row naming t's thread or room with another identity is ErrChatThreadConflict; an expired one
// binds nothing and is replaced.
func (s *Store) UpsertChatThread(ctx context.Context, t ChatThread, now time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: upsert chat thread: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// An expired row holding the room would otherwise trip the room index for a new thread.
	if _, err := tx.Exec(ctx, `DELETE FROM chat_threads WHERE provider = $1 AND workspace_id = $2 AND room_id = $3
		AND expires_at <= $4 AND (channel_id, thread_id) <> ($5, $6)`, t.Provider, t.Workspace, t.RoomID, now, t.Channel, t.Thread); err != nil {
		return fmt.Errorf("store: upsert chat thread: drop an expired binding: %w", err)
	}
	tag, err := tx.Exec(ctx, `INSERT INTO chat_threads (`+chatThreadColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $14, $15)
		ON CONFLICT (provider, workspace_id, channel_id, thread_id) DO UPDATE SET
			room_id = EXCLUDED.room_id, repository = EXCLUDED.repository, author_user_id = EXCLUDED.author_user_id,
			filer_user_id = EXCLUDED.filer_user_id, is_dm = EXCLUDED.is_dm,
			feed_channel_id = CASE WHEN chat_threads.expires_at <= $14 THEN EXCLUDED.feed_channel_id ELSE chat_threads.feed_channel_id END,
			feed_message_id = CASE WHEN chat_threads.expires_at <= $14 THEN EXCLUDED.feed_message_id ELSE chat_threads.feed_message_id END,
			pinned_message_id = CASE WHEN chat_threads.expires_at <= $14 THEN EXCLUDED.pinned_message_id ELSE chat_threads.pinned_message_id END,
			task_id = CASE WHEN chat_threads.expires_at <= $14 THEN EXCLUDED.task_id ELSE chat_threads.task_id END,
			created_at = CASE WHEN chat_threads.expires_at <= $14 THEN EXCLUDED.created_at ELSE chat_threads.created_at END,
			updated_at = EXCLUDED.updated_at, expires_at = EXCLUDED.expires_at
		WHERE chat_threads.expires_at <= $14 OR (chat_threads.room_id = EXCLUDED.room_id AND
			chat_threads.repository = EXCLUDED.repository AND chat_threads.author_user_id = EXCLUDED.author_user_id AND
			chat_threads.filer_user_id = EXCLUDED.filer_user_id)`,
		t.Provider, t.Workspace, t.Channel, t.Thread, t.RoomID, t.Repository, t.AuthorUser, t.FilerUser,
		t.IsDM, t.FeedChannelID, t.FeedMessageID, t.PinnedMessageID, t.TaskID, now, now.Add(ChatThreadTTL))
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.Code == "23505" { // unique_violation: a live row holds the room
		return ErrChatThreadConflict
	}
	if err != nil {
		return fmt.Errorf("store: upsert chat thread: %w", err)
	}
	if tag.RowsAffected() == 0 { // the thread is live under another identity
		return ErrChatThreadConflict
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: upsert chat thread: %w", err)
	}
	return nil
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
