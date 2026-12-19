// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Smana/maku/internal/envelope"
)

// maxLatestTeamComments bounds how many team_comment events LatestTeamComments may read in one call.
const (
	maxLatestTeamComments = 100
	maxUnreadMentions     = 500
)

// TeamMention is one @mention of a GitHub user recorded for a room's team_comment event.
type TeamMention struct {
	ID          int64
	RoomID      string
	Seq         int64
	TargetLogin string
	AuthorLogin string
	CreatedAt   time.Time
	ReadAt      *time.Time
}

const mentionCols = `m.mention_id, m.room_id, m.seq, m.target_login, m.author_login, m.created_at, m.read_at`

func scanMention(r pgx.Row) (m TeamMention, err error) {
	err = r.Scan(&m.ID, &m.RoomID, &m.Seq, &m.TargetLogin, &m.AuthorLogin, &m.CreatedAt, &m.ReadAt)
	return m, err
}

// RecordMentions records each target login mentioned by authorLogin in roomID at event seq.
// Duplicate (roomID, seq, target) rows are ignored so replays and repeated targets stay idempotent.
// Returns how many new mention rows were inserted.
func (s *Store) RecordMentions(ctx context.Context, roomID string, seq int64, authorLogin string, targets []string) (int, error) {
	if len(targets) == 0 {
		return 0, nil
	}
	tag, err := s.pool.Exec(ctx, `INSERT INTO team_mentions (room_id, seq, target_login, author_login)
		SELECT $1, $2, t, $3 FROM unnest($4::text[]) AS t
		ON CONFLICT (room_id, seq, target_login) DO NOTHING`,
		roomID, seq, authorLogin, targets)
	if err != nil {
		return 0, fmt.Errorf("store: record mentions in room %s: %w", roomID, err)
	}
	return int(tag.RowsAffected()), nil
}

// UnreadMentions returns up to maxUnreadMentions unread mentions targeting login
// (case-insensitive) in open (unsealed) rooms, optionally narrowed to roomFilter when non-empty,
// ordered newest first (created_at DESC, mention_id DESC). When login is empty or has no unread
// mentions, it returns an empty, non-nil slice.
func (s *Store) UnreadMentions(ctx context.Context, login, roomFilter string) ([]TeamMention, error) {
	target := strings.ToLower(strings.TrimSpace(login))
	if target == "" {
		return []TeamMention{}, nil
	}
	var (
		rows pgx.Rows
		err  error
	)
	if roomFilter != "" {
		rows, err = s.pool.Query(ctx, `SELECT `+mentionCols+` FROM team_mentions m
			JOIN rooms r ON r.room_id = m.room_id AND NOT r.sealed
			WHERE m.target_login = $1 AND m.room_id = $2 AND m.read_at IS NULL
			ORDER BY m.created_at DESC, m.mention_id DESC
			LIMIT $3`, target, roomFilter, maxUnreadMentions)
	} else {
		rows, err = s.pool.Query(ctx, `SELECT `+mentionCols+` FROM team_mentions m
			JOIN rooms r ON r.room_id = m.room_id AND NOT r.sealed
			WHERE m.target_login = $1 AND m.read_at IS NULL
			ORDER BY m.created_at DESC, m.mention_id DESC
			LIMIT $2`, target, maxUnreadMentions)
	}
	if err != nil {
		return nil, fmt.Errorf("store: unread mentions: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TeamMention, error) { return scanMention(r) })
	if err != nil {
		return nil, fmt.Errorf("store: unread mentions: %w", err)
	}
	if out == nil {
		out = []TeamMention{}
	}
	return out, nil
}

// MarkMentionsRead marks every unread mention of login (case-insensitive) in roomID as read at now
// (defaulting to s.Now() when now is zero) and returns how many rows were updated.
func (s *Store) MarkMentionsRead(ctx context.Context, roomID, login string, now time.Time) (int64, error) {
	target := strings.ToLower(strings.TrimSpace(login))
	if target == "" {
		return 0, nil
	}
	if now.IsZero() {
		now = s.Now()
	}
	tag, err := s.pool.Exec(ctx, `UPDATE team_mentions
		SET read_at = $1
		WHERE room_id = $2 AND target_login = $3 AND read_at IS NULL`,
		now.UTC(), roomID, target)
	if err != nil {
		return 0, fmt.Errorf("store: mark mentions read in room %s: %w", roomID, err)
	}
	return tag.RowsAffected(), nil
}

// LatestTeamComments returns up to limit newest human-authored team_comment events in roomID,
// ordered newest first (seq DESC). Non-positive limits return an empty, non-nil slice; limits above
// maxLatestTeamComments are capped.
func (s *Store) LatestTeamComments(ctx context.Context, roomID string, limit int) ([]envelope.Event, error) {
	if limit <= 0 {
		return []envelope.Event{}, nil
	}
	if limit > maxLatestTeamComments {
		limit = maxLatestTeamComments
	}
	rows, err := s.pool.Query(ctx, `SELECT `+cols+` FROM events
		WHERE room_id = $1 AND type = $2 AND actor_kind = $3 AND payload->>'kind' = $4
		ORDER BY seq DESC LIMIT $5`,
		roomID, string(envelope.Message), string(envelope.ActorHuman), string(envelope.KindTeamComment), limit)
	if err != nil {
		return nil, fmt.Errorf("store: latest team comments in room %s: %w", roomID, err)
	}
	defer rows.Close()
	out := []envelope.Event{}
	for rows.Next() {
		ev, err := scan(rows, roomID)
		if err != nil {
			return nil, fmt.Errorf("store: latest team comments in room %s: %w", roomID, err)
		}
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: latest team comments in room %s: %w", roomID, err)
	}
	return out, nil
}
