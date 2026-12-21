// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// expired is a room sealed longer ago than its retention (OD-17). The retention
// role's row-level security exposes only those for DELETE: this clause is the
// belt, RLS the braces.
const expired = `sealed AND closed_at IS NOT NULL AND closed_at < now() - retention`

// purgeStatementTimeout bounds one room's purge transaction, replacing the
// session's 15 s. It is a retention-only bound: the purged room is expired and
// sealed, so a long DELETE blocks no writer. The broker's 15 s bound is unchanged.
const purgeStatementTimeout = 10 * time.Minute

// PurgeExpired deletes every expired room's log, then its row, one room per
// transaction, so each stays bounded by the room limits (100 000 events). Each
// transaction runs under its own purgeStatementTimeout (SET LOCAL), not the
// session's statement_timeout. It runs as rooms_retention; the broker's role
// holds no DELETE and fails. Every table referencing rooms (queue, approvals, and
// webhook_cursors, output_bundles and run_screenshots when their migrations ran) is deleted
// before the room's row.
func (s *Store) PurgeExpired(ctx context.Context) (rooms, events int64, err error) {
	ids, err := s.expiredRooms(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("store: list expired rooms: %w", err)
	}
	for _, id := range ids {
		n, err := s.purge(ctx, id)
		if err != nil {
			return rooms, events, fmt.Errorf("store: purge room %s: %w", id, err)
		}
		rooms, events = rooms+1, events+n
	}
	return rooms, events, nil
}

func (s *Store) expiredRooms(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT room_id FROM rooms WHERE `+expired+` ORDER BY closed_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (s *Store) purge(ctx context.Context, roomID string) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// SET LOCAL needs no grant and lasts this transaction only.
	if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL statement_timeout = %d", purgeStatementTimeout.Milliseconds())); err != nil {
		return 0, err
	}
	// queue and approvals reference events, so they go first.
	if _, err := tx.Exec(ctx, `DELETE FROM queue WHERE room_id = $1
		AND room_id IN (SELECT room_id FROM rooms WHERE `+expired+`)`, roomID); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM approvals WHERE room_id = $1
		AND room_id IN (SELECT room_id FROM rooms WHERE `+expired+`)`, roomID); err != nil {
		return 0, err
	}
	// An older schema has no webhook_cursors: the table is checked in this transaction, so a
	// migration cannot land between the check and the DELETE.
	var cursors bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('public.webhook_cursors') IS NOT NULL`).Scan(&cursors); err != nil {
		return 0, err
	}
	if cursors {
		if _, err := tx.Exec(ctx, `DELETE FROM webhook_cursors WHERE room_id = $1
		AND room_id IN (SELECT room_id FROM rooms WHERE `+expired+`)`, roomID); err != nil {
			return 0, err
		}
	}
	// output_bundles, run_screenshots, lesson_recall_runs, skill_pins, task_evidence and team_mentions
	// likewise, from 20261113120000_output_bundles.sql, 20261126120000_run_screenshots.sql,
	// 20261202120000_lessons.sql, 20261212120000_run_skills.sql, 20261220120000_task_evidence.sql and
	// 20261222130000_team_mentions.sql.
	for _, table := range []string{"output_bundles", "run_screenshots", "lesson_recall_runs", "skill_pins", "task_evidence", "team_mentions"} {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT to_regclass('public.' || $1) IS NOT NULL`, table).Scan(&exists); err != nil {
			return 0, err
		}
		if !exists {
			continue
		}
		// table is one of the constants above, never input.
		if _, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE room_id = $1
		AND room_id IN (SELECT room_id FROM rooms WHERE `+expired+`)`, roomID); err != nil {
			return 0, err
		}
	}
	var subs bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('public.room_subscriptions') IS NOT NULL`).Scan(&subs); err != nil {
		return 0, err
	}
	if subs {
		if _, err := tx.Exec(ctx, `DELETE FROM room_subscriptions WHERE target_kind = 'room' AND target_id = $1
		AND target_id IN (SELECT room_id FROM rooms WHERE `+expired+`)`, roomID); err != nil {
			return 0, err
		}
	}
	tag, err := tx.Exec(ctx, `DELETE FROM events WHERE room_id = $1
		AND room_id IN (SELECT room_id FROM rooms WHERE `+expired+`)`, roomID)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM rooms WHERE room_id = $1 AND `+expired, roomID); err != nil {
		return 0, err
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}

// PurgeExpiredCapabilities deletes expired, resolved capability grants, their settled operations,
// and old audit rows under rooms_retention's RLS policies. Unresolved operations (reserved/unknown)
// and capability_versions tombstones are never purged.
func (s *Store) PurgeExpiredCapabilities(ctx context.Context) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('public.capability_grants') IS NOT NULL`).Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		return 0, nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM capability_operations
		WHERE state NOT IN ('reserved', 'unknown')
		  AND grant_id IN (
		    SELECT grant_id FROM capability_grants
		    WHERE state IN ('revoked', 'expired') AND expires_at < now() - interval '30 days'
		  )`); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM capability_grants
		WHERE state IN ('revoked', 'expired')
		  AND expires_at < now() - interval '30 days'
		  AND NOT EXISTS (
		    SELECT 1 FROM capability_operations op
		    WHERE op.grant_id = capability_grants.grant_id
		      AND op.state IN ('reserved', 'unknown')
		  )`)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM capability_audit
		WHERE at < now() - interval '90 days'
		  AND (grant_id = '' OR grant_id NOT IN (SELECT grant_id FROM capability_grants))`); err != nil {
		return 0, err
	}
	var outboxExists bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('public.capability_audit_outbox') IS NOT NULL`).Scan(&outboxExists); err != nil {
		return 0, err
	}
	if outboxExists {
		if _, err := tx.Exec(ctx, `DELETE FROM capability_audit_outbox
			WHERE delivered_at IS NOT NULL AND delivered_at < now() - interval '14 days'`); err != nil {
			return 0, err
		}
	}
	return tag.RowsAffected(), tx.Commit(ctx)
}
