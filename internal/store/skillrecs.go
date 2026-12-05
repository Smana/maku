// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// RecDismissal is one maintainer's dismissal of a recommendation, with the evidence it saw.
type RecDismissal struct {
	Repository, Key, Actor string
	Evidence               []string
}

// DismissRecommendation appends d. The schema refuses a key or an evidence id outside their
// closed forms, so nothing a lesson, a check or a model wrote is stored here.
func (s *Store) DismissRecommendation(ctx context.Context, d RecDismissal) error {
	if _, err := s.pool.Exec(ctx, `INSERT INTO skill_rec_dismissals (repository, key, evidence, actor) VALUES ($1, $2, $3, $4)`,
		strings.ToLower(d.Repository), d.Key, d.Evidence, d.Actor); err != nil {
		return fmt.Errorf("store: dismiss recommendation: %w", err)
	}
	return nil
}

// RecDismissals is repository's newest dismissal per key, with Key and Evidence set.
func (s *Store) RecDismissals(ctx context.Context, repository string) ([]RecDismissal, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT ON (key) key, evidence FROM skill_rec_dismissals
		WHERE repository = $1 ORDER BY key, dismissal_id DESC`, strings.ToLower(repository))
	if err != nil {
		return nil, fmt.Errorf("store: recommendation dismissals: %w", err)
	}
	defer rows.Close()
	var out []RecDismissal
	for rows.Next() {
		var d RecDismissal
		if err := rows.Scan(&d.Key, &d.Evidence); err != nil {
			return nil, fmt.Errorf("store: recommendation dismissals: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: recommendation dismissals: %w", err)
	}
	return out, nil
}

// maxSkillRoomUses bounds SkillRoomUses' room-skill pairs.
const maxSkillRoomUses = 2000

// RoomUseRow is one room's offer of one skill: whether any of its runs loaded it, and the room's
// last task facts as stored (nil when it has none). The consumer folds them.
type RoomUseRow struct {
	Room, Skill string
	Loaded      bool
	Facts       json.RawMessage
}

// skillRoomUsesSQL: the facts lateral keeps the events_task_facts index's predicate verbatim
// (lastTaskStateSQL), bounded below by the room's fork point as LastTaskState is: a fork's copied
// prefix holds its source's task, which the source counts already. The fork point is the seq the
// room's own forked_from record names, the highest such seq in its log (a fork of a fork copies
// its source's record, at a lower seq naming a lower point); 0 for a room that is no fork.
const skillRoomUsesSQL = `
		WITH offers AS (
			SELECT p.room_id, e.name, max(p.at) AS at,
			       bool_or(EXISTS (SELECT 1 FROM skill_loads l WHERE l.run_id = p.run_id AND l.name = e.name AND l.outcome = 'served')) AS loaded
			FROM skill_pins p JOIN skill_pin_entries e ON e.run_id = p.run_id
			WHERE p.repository = $1 AND p.at >= $2 AND e.offered
			GROUP BY p.room_id, e.name
			ORDER BY max(p.at) DESC, p.room_id, e.name
			LIMIT $3)
		SELECT o.room_id, o.name, o.loaded, t.payload
		FROM offers o
		CROSS JOIN LATERAL (SELECT coalesce(max(CASE WHEN payload->>'seq' ~ '^[0-9]{1,18}$' THEN (payload->>'seq')::bigint END), 0) AS after
			FROM events WHERE room_id = o.room_id AND type = 'state_changed' AND payload->>'kind' = 'forked_from') f
		LEFT JOIN LATERAL (SELECT payload FROM events
			WHERE room_id = o.room_id AND type = 'state_changed' AND payload->>'kind' = 'task' AND seq > f.after
			ORDER BY seq DESC LIMIT 1) t ON true
		ORDER BY o.at DESC, o.room_id, o.name`

// SkillRoomUses is, per room of repository with a pin since since and per skill that pin offered,
// whether any run of the room had a served load of it, and the room's last task facts (a fork's
// own only). At most 2,000 pairs, the newest rooms first.
func (s *Store) SkillRoomUses(ctx context.Context, repository string, since time.Time) ([]RoomUseRow, error) {
	rows, err := s.pool.Query(ctx, skillRoomUsesSQL, strings.ToLower(repository), since, maxSkillRoomUses)
	if err != nil {
		return nil, fmt.Errorf("store: skill room uses: %w", err)
	}
	defer rows.Close()
	var out []RoomUseRow
	for rows.Next() {
		var u RoomUseRow
		if err := rows.Scan(&u.Room, &u.Skill, &u.Loaded, &u.Facts); err != nil {
			return nil, fmt.Errorf("store: skill room uses: %w", err)
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: skill room uses: %w", err)
	}
	return out, nil
}

// RecCard is one stored Find more card: its pass, place, strings and evidence ids.
type RecCard struct {
	Pass       int64
	Ordinal    int
	Suggestion string
	Why        string
	Evidence   []string
	At         time.Time
}

// LatestRecCards is repository's newest Find more pass's cards made since since. Filled in by plan
// 4 Task 19; until then there are none.
func (s *Store) LatestRecCards(_ context.Context, _ string, _ time.Time) ([]RecCard, error) {
	return nil, nil
}
