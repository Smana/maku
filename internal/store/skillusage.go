// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Smana/maku/internal/skills"
)

// Never-loaded thresholds (spec D13).
const (
	neverLoadedMinOffers = 20
	neverLoadedMinAge    = 21 * 24 * time.Hour
)

// SkillUsage is one skill's bookkeeping in one repository: never a verdict.
type SkillUsage struct {
	Name         string
	Offered      int
	Loaded       int
	FirstOffered *time.Time
	LastLoad     *time.Time
	// LastRefusal is secret_found when the newest pin naming the skill refused it so: the broker's
	// redactor decides it, so the default branch cannot show it. Empty otherwise.
	LastRefusal string
}

// SkillLoadRun is one run that loaded a skill at least once.
type SkillLoadRun struct {
	RunID, RoomID, Role, Commit string
	At                          time.Time
}

// RoomSkillRun is what one run of a room was offered, refused and loaded.
type RoomSkillRun struct {
	RunID, Role, Commit, Outcome string
	Offered                      []string
	Refused                      map[string]string
	Loaded                       []string
	StoppedAfterLoad             []string
	At                           time.Time
}

// NeverLoaded reports the D13 flag: offered to at least 20 runs, first offer at least 21 days
// before now, and no served load. It asks a human to look; it decides nothing.
func NeverLoaded(u SkillUsage, now time.Time) bool {
	return u.Loaded == 0 && u.Offered >= neverLoadedMinOffers && u.FirstOffered != nil &&
		now.Sub(*u.FirstOffered) >= neverLoadedMinAge
}

// skillUsageSQL counts per skill name; $2, when not null, bounds the pins to those at or after it.
const skillUsageSQL = `
		SELECT e.name,
		       count(DISTINCT p.run_id) FILTER (WHERE e.offered),
		       count(DISTINCT l.run_id),
		       min(p.at) FILTER (WHERE e.offered),
		       max(l.at),
		       (array_agg(e.refusal ORDER BY p.at DESC, p.run_id DESC))[1]
		FROM skill_pins p
		JOIN skill_pin_entries e ON e.run_id = p.run_id
		LEFT JOIN skill_loads l ON l.run_id = p.run_id AND l.name = e.name AND l.outcome = 'served'
		WHERE p.repository = $1 AND ($2::timestamptz IS NULL OR p.at >= $2)
		GROUP BY e.name`

// SkillUsage counts, per skill named in repository's pins, the runs that were offered it and the
// runs that loaded it (a served load), with the first offer, the last load, and a broker refusal.
// Counts cover the pins retention keeps: they go with their room.
func (s *Store) SkillUsage(ctx context.Context, repository string) (map[string]SkillUsage, error) {
	return s.skillUsage(ctx, repository, nil)
}

// SkillWindowUsage is SkillUsage over the pins made at or after since only.
func (s *Store) SkillWindowUsage(ctx context.Context, repository string, since time.Time) (map[string]SkillUsage, error) {
	return s.skillUsage(ctx, repository, &since)
}

func (s *Store) skillUsage(ctx context.Context, repository string, since *time.Time) (map[string]SkillUsage, error) {
	rows, err := s.pool.Query(ctx, skillUsageSQL, strings.ToLower(repository), since)
	if err != nil {
		return nil, fmt.Errorf("store: skill usage: %w", err)
	}
	defer rows.Close()
	out := map[string]SkillUsage{}
	for rows.Next() {
		var u SkillUsage
		var last string
		if err := rows.Scan(&u.Name, &u.Offered, &u.Loaded, &u.FirstOffered, &u.LastLoad, &last); err != nil {
			return nil, fmt.Errorf("store: skill usage: %w", err)
		}
		if last == skills.RefusedSecret {
			u.LastRefusal = last
		}
		out[u.Name] = u
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: skill usage: %w", err)
	}
	return out, nil
}

// SkillLoadRuns is the newest limit runs of repository that loaded name, each at its first served load.
func (s *Store) SkillLoadRuns(ctx context.Context, repository, name string, limit int) ([]SkillLoadRun, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.run_id, p.room_id, p.role, p.commit_sha, min(l.at) AS first_load
		FROM skill_pins p
		JOIN skill_loads l ON l.run_id = p.run_id AND l.name = $2 AND l.outcome = 'served'
		WHERE p.repository = $1
		GROUP BY p.run_id, p.room_id, p.role, p.commit_sha
		ORDER BY first_load DESC
		LIMIT $3`, strings.ToLower(repository), name, limit)
	if err != nil {
		return nil, fmt.Errorf("store: skill load runs: %w", err)
	}
	defer rows.Close()
	var out []SkillLoadRun
	for rows.Next() {
		var r SkillLoadRun
		if err := rows.Scan(&r.RunID, &r.RoomID, &r.Role, &r.Commit, &r.At); err != nil {
			return nil, fmt.Errorf("store: skill load runs: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RoomSkills is every pinned run of roomID, oldest first, with what it was offered, refused and
// loaded, and which loaded skills were stopped after their first load.
func (s *Store) RoomSkills(ctx context.Context, roomID string) ([]RoomSkillRun, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.run_id, p.role, p.commit_sha, p.outcome, p.at,
		       coalesce(array_agg(e.name ORDER BY e.name) FILTER (WHERE e.offered), '{}'),
		       coalesce(array_agg(e.name ORDER BY e.name) FILTER (WHERE NOT e.offered), '{}'),
		       coalesce(array_agg(e.refusal ORDER BY e.name) FILTER (WHERE NOT e.offered), '{}'),
		       coalesce((SELECT array_agg(DISTINCT l.name) FROM skill_loads l
		                 WHERE l.run_id = p.run_id AND l.outcome = 'served'), '{}'),
		       coalesce((SELECT array_agg(DISTINCT l.name) FROM skill_loads l
		                 JOIN skill_stops st ON st.repository = p.repository AND st.name = l.name AND st.state = 'stopped'
		                 WHERE l.run_id = p.run_id AND l.outcome = 'served'), '{}')
		FROM skill_pins p
		LEFT JOIN skill_pin_entries e ON e.run_id = p.run_id
		WHERE p.room_id = $1
		GROUP BY p.run_id, p.role, p.commit_sha, p.outcome, p.at, p.repository
		ORDER BY p.at`, roomID)
	if err != nil {
		return nil, fmt.Errorf("store: room skills: %w", err)
	}
	defer rows.Close()
	var out []RoomSkillRun
	for rows.Next() {
		var r RoomSkillRun
		var refusedNames, refusedCodes []string
		if err := rows.Scan(&r.RunID, &r.Role, &r.Commit, &r.Outcome, &r.At,
			&r.Offered, &refusedNames, &refusedCodes, &r.Loaded, &r.StoppedAfterLoad); err != nil {
			return nil, fmt.Errorf("store: room skills: %w", err)
		}
		r.Refused = make(map[string]string, len(refusedNames))
		for i, n := range refusedNames {
			r.Refused[n] = refusedCodes[i]
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
