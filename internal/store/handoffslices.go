// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// FiledSlice is one slice of a stored handoff and the GitHub issue it was filed as. It goes with the
// handoff.
type FiledSlice struct{ Slice, Issue int }

// FiledSlices are the slices of handoff that are filed, in order.
func (s *Store) FiledSlices(ctx context.Context, handoff string) ([]FiledSlice, error) {
	rows, err := s.pool.Query(ctx, `SELECT slice, issue FROM handoff_slices WHERE handoff = $1 AND issue IS NOT NULL ORDER BY slice`, handoff)
	if err != nil {
		return nil, fmt.Errorf("store: filed slices: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[FiledSlice])
	if err != nil {
		return nil, fmt.Errorf("store: filed slices: %w", err)
	}
	return out, nil
}

// ClaimHandoffSlice takes one slice for the caller alone until until, before it asks GitHub for the
// issue. ok is false while another caller holds it, and once it is filed. since is zero on a slice's
// first try, and else when that was: it got no number, and may have filed the issue all the same.
func (s *Store) ClaimHandoffSlice(ctx context.Context, handoff string, slice int, now, until time.Time) (since time.Time, ok bool, err error) {
	var again bool
	err = s.pool.QueryRow(ctx, `INSERT INTO handoff_slices AS h (handoff, slice, tried_at, claimed_until)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (handoff, slice) DO UPDATE SET claimed_until = EXCLUDED.claimed_until
			WHERE h.issue IS NULL AND h.claimed_until <= EXCLUDED.tried_at
		RETURNING tried_at, xmax <> 0`, handoff, slice, now.UTC(), until.UTC()).Scan(&since, &again)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return time.Time{}, false, nil
	case err != nil:
		return time.Time{}, false, fmt.Errorf("store: claim handoff slice: %w", err)
	case !again:
		return time.Time{}, true, nil
	}
	return since.UTC(), true, nil
}

// ReleaseHandoffSlice ends a claim that filed nothing, so the next try need not wait for it to lapse.
func (s *Store) ReleaseHandoffSlice(ctx context.Context, handoff string, slice int, now time.Time) error {
	if _, err := s.pool.Exec(ctx, `UPDATE handoff_slices SET claimed_until = $3 WHERE handoff = $1 AND slice = $2 AND issue IS NULL`,
		handoff, slice, now.UTC()); err != nil {
		return fmt.Errorf("store: release handoff slice: %w", err)
	}
	return nil
}

// RecordHandoffSlice gives slice its issue, whoever filed it. A slice keeps its first issue.
func (s *Store) RecordHandoffSlice(ctx context.Context, handoff string, slice, issue int, now time.Time) error {
	if err := recordSlice(ctx, s.pool, handoff, slice, issue, now); err != nil {
		return fmt.Errorf("store: record handoff slice: %w", err)
	}
	return nil
}

// execer is a pool or a transaction.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func recordSlice(ctx context.Context, db execer, handoff string, slice, issue int, now time.Time) error {
	_, err := db.Exec(ctx, `INSERT INTO handoff_slices AS h (handoff, slice, issue, tried_at, claimed_until)
		VALUES ($1, $2, $3, $4, $4)
		ON CONFLICT (handoff, slice) DO UPDATE SET issue = EXCLUDED.issue WHERE h.issue IS NULL`,
		handoff, slice, issue, now.UTC())
	return err
}
