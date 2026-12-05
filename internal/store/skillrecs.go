// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"fmt"
	"strings"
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
