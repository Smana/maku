// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Target kinds and modes stored in room_subscriptions.
const (
	TargetRoom    = "room"
	TargetProject = "project"
	SubFollow     = "follow"
	SubMute       = "mute"
)

// Subscription is one principal's explicit follow or mute choice on a room or project.
type Subscription struct {
	Principal  string
	TargetKind string
	TargetID   string
	Mode       string
	UpdatedAt  time.Time
}

const subscriptionCols = `principal, target_kind, target_id, mode, updated_at`

func scanSubscription(r pgx.Row) (sub Subscription, err error) {
	err = r.Scan(&sub.Principal, &sub.TargetKind, &sub.TargetID, &sub.Mode, &sub.UpdatedAt)
	return sub, err
}

// UpsertSubscription records or updates sub.Principal's subscription mode on (sub.TargetKind,
// sub.TargetID) and returns the stored row.
func (s *Store) UpsertSubscription(ctx context.Context, sub Subscription) (Subscription, error) {
	out, err := scanSubscription(s.pool.QueryRow(ctx, `INSERT INTO room_subscriptions (principal, target_kind, target_id, mode, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (principal, target_kind, target_id) DO UPDATE SET
			mode = EXCLUDED.mode,
			updated_at = now()
		RETURNING `+subscriptionCols,
		sub.Principal, sub.TargetKind, sub.TargetID, sub.Mode))
	if err != nil {
		return Subscription{}, fmt.Errorf("store: upsert subscription: %w", err)
	}
	return out, nil
}

// DeleteSubscription removes principal's subscription on (targetKind, targetID). It returns true
// when a row existed and was deleted.
func (s *Store) DeleteSubscription(ctx context.Context, principal, targetKind, targetID string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM room_subscriptions
		WHERE principal = $1 AND target_kind = $2 AND target_id = $3`,
		principal, targetKind, targetID)
	if err != nil {
		return false, fmt.Errorf("store: delete subscription: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// SubscriptionsFor returns every subscription held by principal, ordered by target kind and id.
// A principal with none receives an empty, non-nil slice.
func (s *Store) SubscriptionsFor(ctx context.Context, principal string) ([]Subscription, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+subscriptionCols+` FROM room_subscriptions
		WHERE principal = $1
		ORDER BY target_kind, target_id`, principal)
	if err != nil {
		return nil, fmt.Errorf("store: subscriptions for principal: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Subscription, error) { return scanSubscription(r) })
	if err != nil {
		return nil, fmt.Errorf("store: subscriptions for principal: %w", err)
	}
	if out == nil {
		out = []Subscription{}
	}
	return out, nil
}

// SubscribersOf returns every subscription targeting (targetKind, targetID), ordered by principal.
// A target with none receives an empty, non-nil slice.
func (s *Store) SubscribersOf(ctx context.Context, targetKind, targetID string) ([]Subscription, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+subscriptionCols+` FROM room_subscriptions
		WHERE target_kind = $1 AND target_id = $2
		ORDER BY principal`, targetKind, targetID)
	if err != nil {
		return nil, fmt.Errorf("store: subscribers of target: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Subscription, error) { return scanSubscription(r) })
	if err != nil {
		return nil, fmt.Errorf("store: subscribers of target: %w", err)
	}
	if out == nil {
		out = []Subscription{}
	}
	return out, nil
}

// PurgeRoomSubscriptions deletes room subscriptions targeting roomID and returns how many rows
// were removed. Under rooms_retention, row-level security restricts deletion to expired sealed
// rooms; under rooms_broker, it removes all rows targeting roomID.
func (s *Store) PurgeRoomSubscriptions(ctx context.Context, roomID string) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM room_subscriptions
		WHERE target_kind = 'room' AND target_id = $1`, roomID)
	if err != nil {
		return 0, fmt.Errorf("store: purge room subscriptions: %w", err)
	}
	return tag.RowsAffected(), nil
}
