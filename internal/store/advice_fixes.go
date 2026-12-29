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

// PainCounts are the finished tasks of one repository in a time window, and those with one pain (R12).
type PainCounts struct {
	Pain  int
	Total int
}

// PainWindow is what PainWindowCounts counts: one repository's tasks in [Start, End).
type PainWindow struct {
	Repository, Pain string
	Start, End       time.Time
	Ended            []string // the phases a task stays in
	Nobody           []string // the sources of tasks no person asked for, left out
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

// RecurringPains returns every (repository, pain) with at least threshold distinct tasks since the
// given time, its latest tasks first. A principal keeps the ones in which they had a task, a repository
// its own; empty means any (R11). No principal is returned.
func (s *Store) RecurringPains(ctx context.Context, principal, repository string, since time.Time, threshold int) ([]RecurringPain, error) {
	if threshold <= 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT repository, answer, count(*)::int, array_agg(room_id ORDER BY asked DESC, room_id)
		FROM (SELECT repository, answer, room_id, max(asked_at) AS asked, bool_or(principal = $1) AS mine
			FROM advice_answers
			WHERE repository <> '' AND ($2 = '' OR repository = $2)
				AND answer IN ('off_course', 'not_done', 'hard_to_review', 'stopped')
				AND asked_at >= $3
			GROUP BY repository, answer, room_id) tasks
		GROUP BY repository, answer
		HAVING count(*) >= $4 AND ($1 = '' OR bool_or(mine))
		ORDER BY repository, answer
		LIMIT 200`, principal, strings.ToLower(repository), since.UTC(), threshold)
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

// RecordAdviceFixSent records that a repository fix was sent to maintainers via Maku's App, with the
// counts of the days before it. Already-merged fixes are left intact.
func (s *Store) RecordAdviceFixSent(ctx context.Context, fix AdviceFix, now time.Time) error {
	repo := strings.ToLower(strings.TrimSpace(fix.Repository))
	rooms := fix.TaskRooms
	if rooms == nil {
		rooms = []string{}
	}
	ts := now.UTC()
	if _, err := s.pool.Exec(ctx, `INSERT INTO advice_fixes (repository, fix_id, pain, kind, state, url, task_rooms, before_pain, before_total, sent_at, updated_at)
		VALUES ($1, $2, $3, $4, 'sent', $5, $6, $7, $8, $9, $9)
		ON CONFLICT (repository, fix_id) DO UPDATE SET
			pain = EXCLUDED.pain,
			kind = EXCLUDED.kind,
			state = 'sent',
			url = EXCLUDED.url,
			task_rooms = EXCLUDED.task_rooms,
			before_pain = EXCLUDED.before_pain,
			before_total = EXCLUDED.before_total,
			sent_at = COALESCE(advice_fixes.sent_at, EXCLUDED.sent_at),
			updated_at = EXCLUDED.updated_at
		WHERE advice_fixes.state <> 'merged'`,
		repo, fix.FixID, fix.Pain, fix.Kind, fix.URL, rooms, fix.BeforePain, fix.BeforeTotal, ts); err != nil {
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

// SettleAdviceFix records what became of a sent fix on GitHub at at: state merged, or dismissed when it
// was closed without merging, so that PurgeAdviceFixes lets it be suggested again. True the first time.
func (s *Store) SettleAdviceFix(ctx context.Context, repository, fixID, state string, at time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE advice_fixes
		SET state = $3, merged_at = CASE WHEN $3 = 'merged' THEN $4::timestamptz END, updated_at = $4
		WHERE repository = $1 AND fix_id = $2 AND state = 'sent'`,
		strings.ToLower(strings.TrimSpace(repository)), fixID, state, at.UTC())
	if err != nil {
		return false, fmt.Errorf("store: settle advice fix: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// RecordAdviceFixAfter keeps the counts of the days after a merged fix, once: retention deletes the log
// they were read from.
func (s *Store) RecordAdviceFixAfter(ctx context.Context, repository, fixID string, after PainCounts) error {
	if _, err := s.pool.Exec(ctx, `UPDATE advice_fixes SET after_pain = $3, after_total = $4
		WHERE repository = $1 AND fix_id = $2 AND state = 'merged' AND after_total = 0`,
		strings.ToLower(strings.TrimSpace(repository)), fixID, after.Pain, after.Total); err != nil {
		return fmt.Errorf("store: record advice fix after: %w", err)
	}
	return nil
}

// painWindowSQL counts the window's tasks with the pain, and those tasks plus every other one that
// ended in it. A task's last facts date its end and name its repository; its inner predicate matches
// the events_task_facts partial index verbatim. Facts below a room's forked_from record are its
// source's, counted there.
const painWindowSQL = `
WITH pained AS (
	SELECT DISTINCT room_id FROM advice_answers
	WHERE repository = $1 AND answer = $2 AND asked_at >= $3 AND asked_at < $4
), ended AS (
	SELECT room_id FROM (
		SELECT DISTINCT ON (room_id) room_id, seq, ts, payload
		FROM events
		WHERE type = 'state_changed' AND payload->>'kind' = 'task'
		ORDER BY room_id, seq DESC
	) t
	WHERE ts >= $3 AND ts < $4
		AND payload->>'phase' = ANY($5)
		AND coalesce(payload->>'source', '') <> ALL($6)
		AND lower(coalesce(
			substring(payload->'pr'->>'url' FROM '^https://github\.com/([^/]+/[^/]+)/pull/'),
			substring(payload->'issue'->>'url' FROM '^https://github\.com/([^/]+/[^/]+)/issues/')
		)) = $1
		AND NOT EXISTS (SELECT 1 FROM events f WHERE f.room_id = t.room_id AND f.seq > t.seq
			AND f.type = 'state_changed' AND f.payload->>'kind' = 'forked_from')
)
SELECT (SELECT count(*) FROM pained)::int,
	(SELECT count(*) FROM (SELECT room_id FROM pained UNION SELECT room_id FROM ended) tasks)::int`

// PainWindowCounts counts w's finished tasks, and those with its pain.
func (s *Store) PainWindowCounts(ctx context.Context, w PainWindow) (out PainCounts, err error) {
	if err := s.pool.QueryRow(ctx, painWindowSQL, strings.ToLower(strings.TrimSpace(w.Repository)), w.Pain,
		w.Start.UTC(), w.End.UTC(), w.Ended, w.Nobody).Scan(&out.Pain, &out.Total); err != nil {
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
