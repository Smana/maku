// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"fmt"
	"strings"
)

// AdviceReadinessDismissals returns the set of lowercased repositories whose day-one readiness
// check principal has dismissed.
func (s *Store) AdviceReadinessDismissals(ctx context.Context, principal string) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT repository FROM advice_readiness_dismissals WHERE principal = $1`, principal)
	if err != nil {
		return nil, fmt.Errorf("store: advice readiness dismissals: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var repo string
		if err := rows.Scan(&repo); err != nil {
			return nil, fmt.Errorf("store: advice readiness dismissals: %w", err)
		}
		out[repo] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: advice readiness dismissals: %w", err)
	}
	return out, nil
}

// DismissAdviceReadiness records that principal dismissed the day-one readiness check for
// repository. Repeated dismissals are a no-op.
func (s *Store) DismissAdviceReadiness(ctx context.Context, principal, repository string) error {
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO advice_readiness_dismissals (principal, repository) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		principal, strings.ToLower(repository)); err != nil {
		return fmt.Errorf("store: dismiss advice readiness: %w", err)
	}
	return nil
}

// finishedTaskCountsSQL counts rooms whose latest task state event has a finished phase, grouped
// by lowercased repository extracted from the task's PR or issue URL. Its inner predicate matches
// the events_task_facts partial index verbatim.
const finishedTaskCountsSQL = `
SELECT repo, count(*)
FROM (
	SELECT DISTINCT ON (room_id)
		payload->>'phase' AS phase,
		lower(coalesce(
			substring(payload->'pr'->>'url' FROM '^https://github\.com/([^/]+/[^/]+)/pull/'),
			substring(payload->'issue'->>'url' FROM '^https://github\.com/([^/]+/[^/]+)/issues/')
		)) AS repo
	FROM events
	WHERE type = 'state_changed' AND payload->>'kind' = 'task'
	ORDER BY room_id, seq DESC
) t
WHERE repo = ANY($1)
	AND phase IN ('Merged', 'Done', 'Verifying', 'Escalated', 'Closed', 'Stopped', 'Reverted', 'NoOp', 'Rejected')
GROUP BY repo`

// FinishedTaskCounts returns the number of rooms with a finished task phase per lowercased
// repository in repositories. Repositories with zero finished tasks are omitted from the map.
func (s *Store) FinishedTaskCounts(ctx context.Context, repositories []string) (map[string]int, error) {
	out := map[string]int{}
	if len(repositories) == 0 {
		return out, nil
	}
	lower := make([]string, 0, len(repositories))
	seen := make(map[string]bool, len(repositories))
	for _, r := range repositories {
		k := strings.ToLower(r)
		if k != "" && !seen[k] {
			seen[k] = true
			lower = append(lower, k)
		}
	}
	if len(lower) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, finishedTaskCountsSQL, lower)
	if err != nil {
		return nil, fmt.Errorf("store: finished task counts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var repo string
		var n int
		if err := rows.Scan(&repo, &n); err != nil {
			return nil, fmt.Errorf("store: finished task counts: %w", err)
		}
		out[repo] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: finished task counts: %w", err)
	}
	return out, nil
}
