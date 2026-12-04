// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Smana/maku/internal/skills"
)

// SkillLoadOutcomes are skill_loads.outcome's values, the schema's CHECK.
var SkillLoadOutcomes = []string{"served", "stopped", "unknown", "error"}

// SkillPinInput is one run's pin as the factory read it.
type SkillPinInput struct {
	RunID, RoomID, Repository, Role string
	Pin                             skills.Pin
}

// PinSkills stores in.Pin for in.RunID in one transaction. The first pin a run is given is the one
// it keeps (D23): a later call returns the stored pin and false. The answer carries no text.
func (s *Store) PinSkills(ctx context.Context, in SkillPinInput) (skills.Pin, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return skills.Pin{}, false, fmt.Errorf("store: pin skills: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `INSERT INTO skill_pins (run_id, room_id, repository, role, commit_sha, outcome)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (run_id) DO NOTHING`,
		in.RunID, in.RoomID, strings.ToLower(in.Repository), in.Role, in.Pin.Commit, in.Pin.Outcome)
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23503" { // foreign_key_violation: no such room
			return skills.Pin{}, false, ErrNoRoom
		}
		return skills.Pin{}, false, fmt.Errorf("store: pin skills: %w", err)
	}
	if tag.RowsAffected() == 0 {
		p, _, err := loadSkillPin(ctx, tx, in.RunID)
		return p, false, err
	}
	for _, e := range in.Pin.Entries {
		files := e.Files
		if files == nil {
			files = []skills.File{}
		}
		raw, err := json.Marshal(files)
		if err != nil {
			return skills.Pin{}, false, fmt.Errorf("store: pin skills: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO skill_pin_entries (run_id, name, offered, refusal, description, skill_md_sha256, text, files)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, in.RunID, e.Name, e.Offered, e.Refusal, e.Description, e.SHA256, e.Text, raw); err != nil {
			// A PgError's Detail echoes the failing row, SKILL.md text included: never wrap it.
			var pg *pgconn.PgError
			if errors.As(err, &pg) {
				return skills.Pin{}, false, fmt.Errorf("store: pin skills: entry %q refused by %s (%s)", e.Name, pg.ConstraintName, pg.Code)
			}
			return skills.Pin{}, false, fmt.Errorf("store: pin skill entry %q: %w", e.Name, err)
		}
	}
	p, _, err := loadSkillPin(ctx, tx, in.RunID)
	if err != nil {
		return skills.Pin{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return skills.Pin{}, false, fmt.Errorf("store: pin skills commit: %w", err)
	}
	return p, true, nil
}

// SkillPin is runID's pin, entries in name order, without texts.
func (s *Store) SkillPin(ctx context.Context, runID string) (skills.Pin, bool, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return skills.Pin{}, false, fmt.Errorf("store: skill pin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return loadSkillPin(ctx, tx, runID)
}

func loadSkillPin(ctx context.Context, tx pgx.Tx, runID string) (skills.Pin, bool, error) {
	var p skills.Pin
	err := tx.QueryRow(ctx, `SELECT commit_sha, outcome FROM skill_pins WHERE run_id = $1`, runID).Scan(&p.Commit, &p.Outcome)
	if errors.Is(err, pgx.ErrNoRows) {
		return skills.Pin{}, false, nil
	}
	if err != nil {
		return skills.Pin{}, false, fmt.Errorf("store: skill pin: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT name, offered, refusal, description, skill_md_sha256, files
		FROM skill_pin_entries WHERE run_id = $1 ORDER BY name COLLATE "C"`, runID)
	if err != nil {
		return skills.Pin{}, false, fmt.Errorf("store: skill pin entries: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e skills.Entry
		var raw []byte
		if err := rows.Scan(&e.Name, &e.Offered, &e.Refusal, &e.Description, &e.SHA256, &raw); err != nil {
			return skills.Pin{}, false, fmt.Errorf("store: skill pin entry: %w", err)
		}
		if err := json.Unmarshal(raw, &e.Files); err != nil {
			return skills.Pin{}, false, fmt.Errorf("store: skill pin files: %w", err)
		}
		if len(e.Files) == 0 {
			e.Files = nil
		}
		p.Entries = append(p.Entries, e)
	}
	return p, true, rows.Err()
}

// SkillText is the SKILL.md text and SHA-256 runID was offered under name; found is false for a
// skill not offered to the run.
func (s *Store) SkillText(ctx context.Context, runID, name string) (string, string, bool, error) {
	var text, sha string
	err := s.pool.QueryRow(ctx, `SELECT text, skill_md_sha256 FROM skill_pin_entries
		WHERE run_id = $1 AND name = $2 AND offered`, runID, name).Scan(&text, &sha)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("store: skill text: %w", err)
	}
	return text, sha, true, nil
}

// RecordSkillLoad appends one skill_load call of runID's.
func (s *Store) RecordSkillLoad(ctx context.Context, runID, name, outcome string) error {
	if !slices.Contains(SkillLoadOutcomes, outcome) {
		return fmt.Errorf("store: skill load outcome %q", outcome)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO skill_loads (run_id, name, outcome) VALUES ($1, $2, $3)`, runID, name, outcome); err != nil {
		return fmt.Errorf("store: record skill load: %w", err)
	}
	return nil
}

// SkillsLoaded is the names runID was served by skill_load, each once, in name order.
func (s *Store) SkillsLoaded(ctx context.Context, runID string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT name FROM skill_loads
		WHERE run_id = $1 AND outcome = 'served' GROUP BY name ORDER BY name COLLATE "C"`, runID)
	if err != nil {
		return nil, fmt.Errorf("store: skills loaded: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("store: skills loaded: %w", err)
	}
	return names, nil
}
