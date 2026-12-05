// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The task evidence kinds (run skills plan 4): what the factory alone sees about a task.
const (
	EvidenceCIFailure   = "ci_failure"
	EvidenceChangedPath = "changed_path"
)

// Bounds of task evidence: an item's bytes, and the items one room keeps per kind.
const (
	MaxEvidenceItem  = 200
	MaxEvidenceItems = 50
)

// ValidEvidenceItem reports whether s may be stored as an evidence item: 1 to MaxEvidenceItem bytes
// of UTF-8 with no control, format (bidi, zero-width) or line-separator character. A workflow's job
// name and an agent's path are attacker-influenced; anything else is dropped, never cleaned.
func ValidEvidenceItem(s string) bool {
	if s == "" || len(s) > MaxEvidenceItem || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return false
		}
	}
	return true
}

// TaskEvidenceInput is one post of one kind for one room.
type TaskEvidenceInput struct {
	RoomID, Repository, Kind string
	Items                    []string
}

var errEvidenceKind = errors.New("store: task evidence kind is ci_failure or changed_path")

// RecordTaskEvidence stores in's valid, distinct items not yet stored for its room and kind, up to
// MaxEvidenceItems per room and kind, and returns how many it stored. Invalid items are dropped.
func (s *Store) RecordTaskEvidence(ctx context.Context, in TaskEvidenceInput) (int, error) {
	if in.Kind != EvidenceCIFailure && in.Kind != EvidenceChangedPath {
		return 0, errEvidenceKind
	}
	var items []string
	for _, it := range in.Items {
		if ValidEvidenceItem(it) && !slices.Contains(items, it) {
			items = append(items, it)
		}
	}
	if len(items) == 0 {
		return 0, nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("store: task evidence: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// One writer per room and kind at a time, so the cap holds under concurrent posts.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('task_evidence:' || $1::text || ':' || $2::text))`, in.RoomID, in.Kind); err != nil {
		return 0, fmt.Errorf("store: task evidence: %w", err)
	}
	var have int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM task_evidence WHERE room_id = $1 AND kind = $2`, in.RoomID, in.Kind).Scan(&have); err != nil {
		return 0, fmt.Errorf("store: task evidence: %w", err)
	}
	stored := 0
	for _, it := range items {
		if have+stored >= MaxEvidenceItems {
			break
		}
		tag, err := tx.Exec(ctx, `INSERT INTO task_evidence (room_id, repository, kind, item) VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`, in.RoomID, strings.ToLower(in.Repository), in.Kind, it)
		if err != nil {
			return 0, fmt.Errorf("store: task evidence: %w", err)
		}
		stored += int(tag.RowsAffected())
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("store: task evidence: %w", err)
	}
	return stored, nil
}

// EvidenceCount is one item, how many distinct rooms recorded it, and the newest 10 of them.
type EvidenceCount struct {
	Item  string
	Count int
	Rooms []string
}

// TaskEvidenceCounts is repository's items of kind recorded since since in public rooms (an
// internal room's never feed a card or Find more: C1), the most rooms first, at most limit items,
// each with its room count and its newest 10 rooms.
func (s *Store) TaskEvidenceCounts(ctx context.Context, repository, kind string, since time.Time, limit int) ([]EvidenceCount, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.item, count(*), (array_agg(e.room_id ORDER BY e.at DESC))[1:10]
		FROM task_evidence e
		WHERE e.repository = $1 AND e.kind = $2 AND e.at >= $3 AND `+publicRoomSQL+`
		GROUP BY e.item
		ORDER BY count(*) DESC, e.item
		LIMIT $4`, strings.ToLower(repository), kind, since, limit)
	if err != nil {
		return nil, fmt.Errorf("store: task evidence counts: %w", err)
	}
	defer rows.Close()
	var out []EvidenceCount
	for rows.Next() {
		var c EvidenceCount
		if err := rows.Scan(&c.Item, &c.Count, &c.Rooms); err != nil {
			return nil, fmt.Errorf("store: task evidence counts: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: task evidence counts: %w", err)
	}
	return out, nil
}
