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

// SkillStopAction is one stop or resume of a run skill, by name, in one repository.
type SkillStopAction struct {
	Repository string
	Name       string
	Action     string // "stop" or "resume"
	Actor      string
	Reason     string
}

// SkillStop is a skill's stop state and its latest action.
type SkillStop struct {
	Repository string
	Name       string
	State      string
	UpdatedAt  time.Time
	By         string
	Reason     string
}

// SkillStopHistoryEntry is one recorded stop or resume.
type SkillStopHistoryEntry struct {
	Action, Actor, Reason string
	At                    time.Time
}

// ErrSkillReasonRequired refuses a stop with no reason.
var ErrSkillReasonRequired = errors.New("store: a skill stop needs a reason")

// ErrSkillBadTransition refuses a stop of a stopped skill or a resume of one that is not stopped.
var ErrSkillBadTransition = errors.New("store: skill action does not apply to its current state")

// ActOnSkill stops or resumes a.Name in a.Repository, recording the action in the same
// transaction. The stop only ever subtracts: it never adds or edits a skill.
func (s *Store) ActOnSkill(ctx context.Context, a SkillStopAction) (SkillStop, error) {
	repo := strings.ToLower(a.Repository)
	a.Reason = strings.TrimSpace(a.Reason)
	var next string
	switch a.Action {
	case "stop":
		if a.Reason == "" {
			return SkillStop{}, ErrSkillReasonRequired
		}
		next = "stopped"
	case "resume":
		next = "active"
	default:
		return SkillStop{}, fmt.Errorf("store: skill action %q: %w", a.Action, ErrSkillBadTransition)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return SkillStop{}, fmt.Errorf("store: act on skill: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var current string
	err = tx.QueryRow(ctx, `SELECT state FROM skill_stops WHERE repository = $1 AND name = $2 FOR UPDATE`, repo, a.Name).Scan(&current)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		current = "active"
	case err != nil:
		return SkillStop{}, fmt.Errorf("store: lock skill stop: %w", err)
	}
	if current == next {
		return SkillStop{}, ErrSkillBadTransition
	}
	// The row first (the action's foreign key), the action second; the deferred trigger checks both.
	if _, err := tx.Exec(ctx, `INSERT INTO skill_stops (repository, name, state, updated_at) VALUES ($1, $2, $3, now())
		ON CONFLICT (repository, name) DO UPDATE SET state = EXCLUDED.state, updated_at = now()`, repo, a.Name, next); err != nil {
		return SkillStop{}, fmt.Errorf("store: write skill stop: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO skill_stop_actions (repository, name, action, actor, reason) VALUES ($1, $2, $3, $4, $5)`,
		repo, a.Name, a.Action, a.Actor, a.Reason); err != nil {
		return SkillStop{}, fmt.Errorf("store: record skill action: %w", err)
	}
	out, err := scanSkillStop(tx.QueryRow(ctx, skillStopSelect+` WHERE s.repository = $1 AND s.name = $2`, repo, a.Name))
	if err != nil {
		return SkillStop{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return SkillStop{}, fmt.Errorf("store: act on skill commit: %w", err)
	}
	return out, nil
}

const skillStopSelect = `SELECT s.repository, s.name, s.state, s.updated_at, a.actor, a.reason
	FROM skill_stops s
	JOIN LATERAL (SELECT actor, reason FROM skill_stop_actions x
	              WHERE x.repository = s.repository AND x.name = s.name
	              ORDER BY x.action_id DESC LIMIT 1) a ON true`

func scanSkillStop(row pgx.Row) (SkillStop, error) {
	var out SkillStop
	if err := row.Scan(&out.Repository, &out.Name, &out.State, &out.UpdatedAt, &out.By, &out.Reason); err != nil {
		return SkillStop{}, fmt.Errorf("store: read skill stop: %w", err)
	}
	return out, nil
}

// SkillStopped reports whether name is stopped in the repository runID's pin was made for: the
// check skill_list and skill_load make. A run with no pin has no stopped skill.
func (s *Store) SkillStopped(ctx context.Context, runID, name string) (bool, error) {
	var stopped bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM skill_pins p
		JOIN skill_stops st ON st.repository = p.repository AND st.name = $2 AND st.state = 'stopped'
		WHERE p.run_id = $1)`, runID, name).Scan(&stopped)
	if err != nil {
		return false, fmt.Errorf("store: skill stopped: %w", err)
	}
	return stopped, nil
}

// StoppedSkills is every stopped skill of repository, by name.
func (s *Store) StoppedSkills(ctx context.Context, repository string) (map[string]SkillStop, error) {
	rows, err := s.pool.Query(ctx, skillStopSelect+` WHERE s.repository = $1 AND s.state = 'stopped'`, strings.ToLower(repository))
	if err != nil {
		return nil, fmt.Errorf("store: stopped skills: %w", err)
	}
	defer rows.Close()
	out := map[string]SkillStop{}
	for rows.Next() {
		st, err := scanSkillStop(rows)
		if err != nil {
			return nil, err
		}
		out[st.Name] = st
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: stopped skills: %w", err)
	}
	return out, nil
}

// SkillStopHistory is name's stops and resumes in repository, newest first.
func (s *Store) SkillStopHistory(ctx context.Context, repository, name string) ([]SkillStopHistoryEntry, error) {
	rows, err := s.pool.Query(ctx, `SELECT action, actor, reason, at FROM skill_stop_actions
		WHERE repository = $1 AND name = $2 ORDER BY action_id DESC LIMIT 100`, strings.ToLower(repository), name)
	if err != nil {
		return nil, fmt.Errorf("store: skill stop history: %w", err)
	}
	defer rows.Close()
	var out []SkillStopHistoryEntry
	for rows.Next() {
		var e SkillStopHistoryEntry
		if err := rows.Scan(&e.Action, &e.Actor, &e.Reason, &e.At); err != nil {
			return nil, fmt.Errorf("store: skill stop history: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
