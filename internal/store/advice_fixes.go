// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// RecurringPain summarizes a pain that reached the recurring threshold on one repository within a
// rolling window (R11). No principal is returned.
type RecurringPain struct {
	Repository string
	Pain       string
	Count      int
	RoomIDs    []string
}

// AdviceFix tracks one stage-2 repository fix per (repository, fix_id). No person is stored.
type AdviceFix struct {
	Repository  string
	FixID       string
	Pain        string
	Kind        string // "rule" or "issue"
	State       string // "open", "sent", "merged", "dismissed"
	URL         string
	TaskRooms   []string
	SentAt      *time.Time
	MergedAt    *time.Time
	BeforePain  int
	BeforeTotal int
	AfterPain   int
	AfterTotal  int
	UpdatedAt   time.Time
}

// PainCounts holds the count of distinct tasks with a specific pain and total distinct answered
// tasks in a time window for one repository (R12).
type PainCounts struct {
	Pain  int
	Total int
}

// RecordAdviceRepository stores the lowercase repository on principal's advice answer row for room.
func (s *Store) RecordAdviceRepository(ctx context.Context, principal, room, repository string) error {
	repo := strings.ToLower(strings.TrimSpace(repository))
	if repo == "" {
		return nil
	}
	if _, err := s.pool.Exec(ctx, `UPDATE advice_answers SET repository = $3 WHERE room_id = $1 AND principal = $2 AND repository <> $3`,
		room, principal, repo); err != nil {
		return fmt.Errorf("store: record advice repository: %w", err)
	}
	return nil
}

// RecurringPains returns every (repository, pain) with at least threshold distinct tasks answered
// since the given time. When principal is non-empty, only groups where principal had at least one
// of those tasks are returned (R11). No principal identifiers are included in the result.
func (s *Store) RecurringPains(ctx context.Context, principal string, since time.Time, threshold int) ([]RecurringPain, error) {
	if threshold <= 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT repository, answer,
			COUNT(DISTINCT room_id)::int AS task_count,
			array_agg(DISTINCT room_id ORDER BY room_id) AS rooms
		FROM advice_answers
		WHERE repository <> ''
			AND answer IN ('off_course', 'not_done', 'hard_to_review', 'stopped')
			AND asked_at >= $2
		GROUP BY repository, answer
		HAVING COUNT(DISTINCT room_id) >= $3
			AND ($1 = '' OR bool_or(principal = $1))
		ORDER BY repository, answer
		LIMIT 200`, principal, since.UTC(), threshold)
	if err != nil {
		return nil, fmt.Errorf("store: recurring pains: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (p RecurringPain, err error) {
		err = r.Scan(&p.Repository, &p.Pain, &p.Count, &p.RoomIDs)
		return p, err
	})
	if err != nil {
		return nil, fmt.Errorf("store: recurring pains: %w", err)
	}
	return out, nil
}

func scanAdviceFix(r pgx.CollectableRow) (f AdviceFix, err error) {
	err = r.Scan(
		&f.Repository, &f.FixID, &f.Pain, &f.Kind, &f.State, &f.URL, &f.TaskRooms,
		&f.SentAt, &f.MergedAt, &f.BeforePain, &f.BeforeTotal, &f.AfterPain, &f.AfterTotal, &f.UpdatedAt,
	)
	return f, err
}

// AdviceFixes returns all recorded fixes for the given repositories (lowercased). An empty
// repositories slice returns nil without querying (fail closed).
func (s *Store) AdviceFixes(ctx context.Context, repositories []string) ([]AdviceFix, error) {
	if len(repositories) == 0 {
		return nil, nil
	}
	lower := make([]string, 0, len(repositories))
	for _, r := range repositories {
		if l := strings.ToLower(strings.TrimSpace(r)); l != "" {
			lower = append(lower, l)
		}
	}
	if len(lower) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT repository, fix_id, pain, kind, state, url, task_rooms,
			sent_at, merged_at, before_pain, before_total, after_pain, after_total, updated_at
		FROM advice_fixes
		WHERE repository = ANY($1)
		ORDER BY repository, fix_id
		LIMIT 200`, lower)
	if err != nil {
		return nil, fmt.Errorf("store: advice fixes: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanAdviceFix)
	if err != nil {
		return nil, fmt.Errorf("store: advice fixes: %w", err)
	}
	return out, nil
}

// AdviceFixByKey returns the recorded fix for (repository, fixID), or false when absent.
func (s *Store) AdviceFixByKey(ctx context.Context, repository, fixID string) (AdviceFix, bool, error) {
	var f AdviceFix
	err := s.pool.QueryRow(ctx, `SELECT repository, fix_id, pain, kind, state, url, task_rooms,
			sent_at, merged_at, before_pain, before_total, after_pain, after_total, updated_at
		FROM advice_fixes
		WHERE repository = $1 AND fix_id = $2`, strings.ToLower(strings.TrimSpace(repository)), fixID).Scan(
		&f.Repository, &f.FixID, &f.Pain, &f.Kind, &f.State, &f.URL, &f.TaskRooms,
		&f.SentAt, &f.MergedAt, &f.BeforePain, &f.BeforeTotal, &f.AfterPain, &f.AfterTotal, &f.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdviceFix{}, false, nil
	}
	if err != nil {
		return AdviceFix{}, false, fmt.Errorf("store: advice fix by key: %w", err)
	}
	return f, true, nil
}

// MergedAdviceFixes returns recorded fixes in the merged state so maintainers can view 30-day
// before/after impact for repositories they maintain (R12).
func (s *Store) MergedAdviceFixes(ctx context.Context) ([]AdviceFix, error) {
	rows, err := s.pool.Query(ctx, `SELECT repository, fix_id, pain, kind, state, url, task_rooms,
			sent_at, merged_at, before_pain, before_total, after_pain, after_total, updated_at
		FROM advice_fixes
		WHERE state = 'merged'
		ORDER BY repository, fix_id
		LIMIT 200`)
	if err != nil {
		return nil, fmt.Errorf("store: merged advice fixes: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanAdviceFix)
	if err != nil {
		return nil, fmt.Errorf("store: merged advice fixes: %w", err)
	}
	return out, nil
}

// RecordAdviceFixSent records that a repository fix was sent to maintainers via Maku's App.
// Already-merged fixes are left intact.
func (s *Store) RecordAdviceFixSent(ctx context.Context, fix AdviceFix, now time.Time) error {
	repo := strings.ToLower(strings.TrimSpace(fix.Repository))
	rooms := fix.TaskRooms
	if rooms == nil {
		rooms = []string{}
	}
	ts := now.UTC()
	if _, err := s.pool.Exec(ctx, `INSERT INTO advice_fixes (repository, fix_id, pain, kind, state, url, task_rooms, sent_at, updated_at)
		VALUES ($1, $2, $3, $4, 'sent', $5, $6, $7, $7)
		ON CONFLICT (repository, fix_id) DO UPDATE SET
			pain = EXCLUDED.pain,
			kind = EXCLUDED.kind,
			state = 'sent',
			url = EXCLUDED.url,
			task_rooms = EXCLUDED.task_rooms,
			sent_at = COALESCE(advice_fixes.sent_at, EXCLUDED.sent_at),
			updated_at = EXCLUDED.updated_at
		WHERE advice_fixes.state <> 'merged'`,
		repo, fix.FixID, fix.Pain, fix.Kind, fix.URL, rooms, ts); err != nil {
		return fmt.Errorf("store: record advice fix sent: %w", err)
	}
	return nil
}

// DismissAdviceFix marks a recurring-pain fix as dismissed for repository. Sent or merged fixes are
// not overwritten.
func (s *Store) DismissAdviceFix(ctx context.Context, repository, fixID, pain, kind string, now time.Time) error {
	repo := strings.ToLower(strings.TrimSpace(repository))
	ts := now.UTC()
	if _, err := s.pool.Exec(ctx, `INSERT INTO advice_fixes (repository, fix_id, pain, kind, state, updated_at)
		VALUES ($1, $2, $3, $4, 'dismissed', $5)
		ON CONFLICT (repository, fix_id) DO UPDATE SET
			state = 'dismissed',
			updated_at = EXCLUDED.updated_at
		WHERE advice_fixes.state NOT IN ('sent', 'merged')`,
		repo, fixID, pain, kind, ts); err != nil {
		return fmt.Errorf("store: dismiss advice fix: %w", err)
	}
	return nil
}

// RecordAdviceFixMerged records that a sent repository fix merged at mergedAt along with its
// 30-day before and after pain counts (R12).
func (s *Store) RecordAdviceFixMerged(ctx context.Context, repository, fixID string, mergedAt time.Time, before, after PainCounts, now time.Time) error {
	repo := strings.ToLower(strings.TrimSpace(repository))
	if _, err := s.pool.Exec(ctx, `UPDATE advice_fixes
		SET state = 'merged',
			merged_at = COALESCE(merged_at, $3),
			before_pain = $4,
			before_total = $5,
			after_pain = $6,
			after_total = $7,
			updated_at = $8
		WHERE repository = $1 AND fix_id = $2`,
		repo, fixID, mergedAt.UTC(), before.Pain, before.Total, after.Pain, after.Total, now.UTC()); err != nil {
		return fmt.Errorf("store: record advice fix merged: %w", err)
	}
	return nil
}

// PainWindowCounts counts distinct tasks with pain and total distinct answered tasks for repository
// in the half-open time window [start, end).
func (s *Store) PainWindowCounts(ctx context.Context, repository, pain string, start, end time.Time) (PainCounts, error) {
	repo := strings.ToLower(strings.TrimSpace(repository))
	var out PainCounts
	err := s.pool.QueryRow(ctx, `SELECT
			COUNT(DISTINCT room_id) FILTER (WHERE answer = $2)::int AS pain_count,
			COUNT(DISTINCT room_id) FILTER (WHERE answer NOT IN ('', 'closed'))::int AS total_count
		FROM advice_answers
		WHERE repository = $1
			AND asked_at >= $3
			AND asked_at < $4`, repo, pain, start.UTC(), end.UTC()).Scan(&out.Pain, &out.Total)
	if err != nil {
		return PainCounts{}, fmt.Errorf("store: pain window counts: %w", err)
	}
	return out, nil
}

// PurgeAdviceFixes deletes dismissed repository fixes older than tipRetention (90 days).
// Retention's role runs it.
func (s *Store) PurgeAdviceFixes(ctx context.Context, now time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM advice_fixes WHERE state = 'dismissed' AND updated_at < $1`, now.UTC().Add(-tipRetention))
	if err != nil {
		return 0, fmt.Errorf("store: purge advice fixes: %w", err)
	}
	return tag.RowsAffected(), nil
}
