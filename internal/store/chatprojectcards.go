// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// ChatProjectCardTTL is how long a channel's live-edited Project card binding stays active past its
// last refresh.
const ChatProjectCardTTL = 30 * 24 * time.Hour

// ChatProjectCard binds one Project to the single live-edited card message posted in one chat
// channel.
type ChatProjectCard struct {
	Provider  string
	Workspace string
	ProjectID string
	ChannelID string
	MessageID string
	UpdatedAt time.Time
	ExpiresAt time.Time
}

const chatProjectCardColumns = `provider, workspace_id, project_id, channel_id, message_id, updated_at, expires_at`

func scanChatProjectCard(r pgx.Row) (c ChatProjectCard, err error) {
	err = r.Scan(&c.Provider, &c.Workspace, &c.ProjectID, &c.ChannelID, &c.MessageID, &c.UpdatedAt, &c.ExpiresAt)
	return c, err
}

// UpsertChatProjectCard inserts or replaces the card binding for (provider, workspace, projectID,
// channelID), refreshing updated_at to now and expires_at to now + ChatProjectCardTTL.
func (s *Store) UpsertChatProjectCard(ctx context.Context, c ChatProjectCard, now time.Time) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO chat_project_cards (`+chatProjectCardColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (provider, workspace_id, project_id, channel_id) DO UPDATE SET
			message_id = EXCLUDED.message_id,
			updated_at = EXCLUDED.updated_at,
			expires_at = EXCLUDED.expires_at`,
		c.Provider, c.Workspace, c.ProjectID, c.ChannelID, c.MessageID, now, now.Add(ChatProjectCardTTL))
	if err != nil {
		return fmt.Errorf("store: upsert chat project card: %w", err)
	}
	return nil
}

// GetChatProjectCard reads a live (unexpired) card binding for one project in one channel.
func (s *Store) GetChatProjectCard(ctx context.Context, provider, workspace, projectID, channelID string, now time.Time) (ChatProjectCard, bool, error) {
	c, err := scanChatProjectCard(s.pool.QueryRow(ctx, `SELECT `+chatProjectCardColumns+` FROM chat_project_cards
		WHERE provider = $1 AND workspace_id = $2 AND project_id = $3 AND channel_id = $4 AND expires_at > $5`,
		provider, workspace, projectID, channelID, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return ChatProjectCard{}, false, nil
	}
	if err != nil {
		return ChatProjectCard{}, false, fmt.Errorf("store: get chat project card: %w", err)
	}
	return c, true, nil
}

// ListChatProjectCards reads every live (unexpired) card binding for projectID in (provider,
// workspace), ordered by channel_id; none returns an empty, non-nil slice.
func (s *Store) ListChatProjectCards(ctx context.Context, provider, workspace, projectID string, now time.Time) ([]ChatProjectCard, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+chatProjectCardColumns+` FROM chat_project_cards
		WHERE provider = $1 AND workspace_id = $2 AND project_id = $3 AND expires_at > $4
		ORDER BY channel_id`, provider, workspace, projectID, now)
	if err != nil {
		return nil, fmt.Errorf("store: list chat project cards: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ChatProjectCard, error) { return scanChatProjectCard(r) })
	if err != nil {
		return nil, fmt.Errorf("store: list chat project cards: %w", err)
	}
	if out == nil {
		out = []ChatProjectCard{}
	}
	return out, nil
}

// PurgeChatProjectCards deletes project card bindings expired at or before now; called as
// rooms_retention.
func (s *Store) PurgeChatProjectCards(ctx context.Context, now time.Time) (int64, error) {
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT to_regclass('public.chat_project_cards') IS NOT NULL`).Scan(&exists); err != nil {
		return 0, fmt.Errorf("store: purge chat project cards: %w", err)
	}
	if !exists {
		return 0, nil
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM chat_project_cards WHERE expires_at <= $1`, now)
	if err != nil {
		return 0, fmt.Errorf("store: purge chat project cards: %w", err)
	}
	return tag.RowsAffected(), nil
}
