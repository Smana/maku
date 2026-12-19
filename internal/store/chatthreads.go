// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrChatThreadConflict is a write that names a live room with another identity (thread,
// repository, author or filer): a room is bound to its thread at its first write (v5 §1.1).
var ErrChatThreadConflict = errors.New("store: the chat room is bound to another thread or identity")

// ChatThreadTTL is how long a thread binding lives past its last activity.
const ChatThreadTTL = 30 * 24 * time.Hour

// ChatThread binds one room to the provider's thread (or DM) its task is followed in. A thread
// hosts several rooms (a wholePlans plan's secondary rooms, a coordination family); an upkeep row
// names no author or filer.
type ChatThread struct {
	Provider, Workspace, Channel, Thread string
	RoomID, Repository                   string
	AuthorUser, FilerUser                string
	IsDM                                 bool
	FeedChannelID, FeedMessageID         string
	PinnedMessageID, TaskID              string
	// EndMessageID is the room's one end line in the thread; DoneMentioned records that its done
	// notification already mentioned once; Coordination marks a coordination parent's row.
	// RootMessageID tracks the live-edited universal feed root message (D8); ProjectID links the
	// room's Project when known (D11).
	EndMessageID                    string
	DoneMentioned                   bool
	Coordination                    string
	RootMessageID, ProjectID        string
	CreatedAt, UpdatedAt, ExpiresAt time.Time
}

// ChatThreadPatch sets the fields that are non-nil, and always refreshes the expiry.
type ChatThreadPatch struct {
	FeedChannelID, FeedMessageID, PinnedMessageID, TaskID *string
	EndMessageID, Coordination                            *string
	DoneMentioned                                         *bool
	RootMessageID, ProjectID                              *string
}

const chatThreadColumns = `provider, workspace_id, channel_id, thread_id, room_id, repository, author_user_id, filer_user_id,
	is_dm, feed_channel_id, feed_message_id, pinned_message_id, task_id, end_message_id, done_mentioned, coordination,
	root_message_id, project_id, created_at, updated_at, expires_at`

func scanChatThread(r pgx.Row) (t ChatThread, err error) {
	err = r.Scan(&t.Provider, &t.Workspace, &t.Channel, &t.Thread, &t.RoomID, &t.Repository, &t.AuthorUser, &t.FilerUser,
		&t.IsDM, &t.FeedChannelID, &t.FeedMessageID, &t.PinnedMessageID, &t.TaskID, &t.EndMessageID, &t.DoneMentioned,
		&t.Coordination, &t.RootMessageID, &t.ProjectID, &t.CreatedAt, &t.UpdatedAt, &t.ExpiresAt)
	return t, err
}

// UpsertChatThread binds t's room at its first write and refreshes its expiry to now +
// ChatThreadTTL. The same binding again only refreshes the expiry: the presentation and state
// columns are PatchChatThread's. A live row holding t's room under another identity is
// ErrChatThreadConflict; an expired one binds nothing and is replaced whole. Other rooms of the
// same thread are no conflict.
func (s *Store) UpsertChatThread(ctx context.Context, t ChatThread, now time.Time) error {
	tag, err := s.pool.Exec(ctx, `INSERT INTO chat_threads (`+chatThreadColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $19, $20)
		ON CONFLICT (provider, workspace_id, room_id) DO UPDATE SET
			channel_id = EXCLUDED.channel_id, thread_id = EXCLUDED.thread_id, repository = EXCLUDED.repository,
			author_user_id = EXCLUDED.author_user_id, filer_user_id = EXCLUDED.filer_user_id, is_dm = EXCLUDED.is_dm,
			feed_channel_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.feed_channel_id ELSE chat_threads.feed_channel_id END,
			feed_message_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.feed_message_id ELSE chat_threads.feed_message_id END,
			pinned_message_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.pinned_message_id ELSE chat_threads.pinned_message_id END,
			task_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.task_id ELSE chat_threads.task_id END,
			end_message_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.end_message_id ELSE chat_threads.end_message_id END,
			done_mentioned = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.done_mentioned ELSE chat_threads.done_mentioned END,
			coordination = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.coordination ELSE chat_threads.coordination END,
			root_message_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.root_message_id ELSE chat_threads.root_message_id END,
			project_id = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.project_id ELSE chat_threads.project_id END,
			created_at = CASE WHEN chat_threads.expires_at <= $19 THEN EXCLUDED.created_at ELSE chat_threads.created_at END,
			updated_at = EXCLUDED.updated_at, expires_at = EXCLUDED.expires_at
		WHERE chat_threads.expires_at <= $19 OR (chat_threads.channel_id = EXCLUDED.channel_id AND
			chat_threads.thread_id = EXCLUDED.thread_id AND chat_threads.repository = EXCLUDED.repository AND
			chat_threads.author_user_id = EXCLUDED.author_user_id AND chat_threads.filer_user_id = EXCLUDED.filer_user_id)`,
		t.Provider, t.Workspace, t.Channel, t.Thread, t.RoomID, t.Repository, t.AuthorUser, t.FilerUser,
		t.IsDM, t.FeedChannelID, t.FeedMessageID, t.PinnedMessageID, t.TaskID, t.EndMessageID, t.DoneMentioned,
		t.Coordination, t.RootMessageID, t.ProjectID, now, now.Add(ChatThreadTTL))
	if err != nil {
		return fmt.Errorf("store: upsert chat thread: %w", err)
	}
	if tag.RowsAffected() == 0 { // the room is live under another identity
		return ErrChatThreadConflict
	}
	return nil
}

// ChatThreads reads every live (unexpired) room bound to a thread, oldest binding first; an
// unbound thread is an empty, non-nil list.
func (s *Store) ChatThreads(ctx context.Context, provider, workspace, channel, thread string, now time.Time) ([]ChatThread, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+chatThreadColumns+` FROM chat_threads
		WHERE provider = $1 AND workspace_id = $2 AND channel_id = $3 AND thread_id = $4 AND expires_at > $5
		ORDER BY created_at, room_id`, provider, workspace, channel, thread, now)
	if err != nil {
		return nil, fmt.Errorf("store: chat threads: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ChatThread, error) { return scanChatThread(r) })
	if err != nil {
		return nil, fmt.Errorf("store: chat threads: %w", err)
	}
	if out == nil {
		out = []ChatThread{}
	}
	return out, nil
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

// PatchChatThread sets p's non-nil fields on a room's live binding and refreshes its expiry; found
// is false when there is no live binding.
func (s *Store) PatchChatThread(ctx context.Context, provider, workspace, roomID string, p ChatThreadPatch, now time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE chat_threads SET
			feed_channel_id = COALESCE($4, feed_channel_id), feed_message_id = COALESCE($5, feed_message_id),
			pinned_message_id = COALESCE($6, pinned_message_id), task_id = COALESCE($7, task_id),
			end_message_id = COALESCE($8, end_message_id), done_mentioned = COALESCE($9, done_mentioned),
			coordination = COALESCE($10, coordination), root_message_id = COALESCE($11, root_message_id),
			project_id = COALESCE($12, project_id), updated_at = $13, expires_at = $14
		WHERE provider = $1 AND workspace_id = $2 AND room_id = $3 AND expires_at > $13`,
		provider, workspace, roomID, p.FeedChannelID, p.FeedMessageID, p.PinnedMessageID, p.TaskID,
		p.EndMessageID, p.DoneMentioned, p.Coordination, p.RootMessageID, p.ProjectID, now, now.Add(ChatThreadTTL))
	if err != nil {
		return false, fmt.Errorf("store: patch chat thread: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// PurgeChatThreads deletes the bindings that expired before now: what the retention job calls, as
// rooms_retention. It returns how many it deleted.
func (s *Store) PurgeChatThreads(ctx context.Context, now time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM chat_threads WHERE expires_at < $1`, now)
	return tag.RowsAffected(), err
}
