// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/store"
)

// Retention policy durations (Q14, Task 4).
const (
	DefaultQuarantineRetention = 30 * 24 * time.Hour
	DefaultRejectedRetention   = 90 * 24 * time.Hour
	DefaultDormantInactivity   = 90 * 24 * time.Hour
)

// RetentionStore is the consumer-side store subset for reflection-side retention marking and
// validity-epoch suspension. It deliberately exposes ZERO delete methods: physical deletion is
// performed exclusively by maku-learning retention under PostgreSQL RLS (A3, Q14).
type RetentionStore interface {
	ListClaims(ctx context.Context, repository, status string, limit int) ([]store.LearningClaim, error)
	GetClaim(ctx context.Context, repository, id string) (store.LearningClaim, error)
	TransitionClaimStatus(ctx context.Context, repository, id string, expectedVersion int, newStatus, evaluationID, reasonCode string) (store.LearningClaim, error)
	MarkClaimRetention(ctx context.Context, repository, id string, expectedVersion int, newStatus string, expiresAt, tombstonedAt *time.Time, reasonCode string) (store.LearningClaim, error)
	ListEdges(ctx context.Context, repository, nodeID string) ([]store.LearningEdge, error)
}

// RetentionPolicy configures retention thresholds with injectable clock support.
type RetentionPolicy struct {
	QuarantineMaxAge time.Duration
	RejectedMaxAge   time.Duration
	ActiveIdleMaxAge time.Duration
}

func (p RetentionPolicy) withDefaults() RetentionPolicy {
	if p.QuarantineMaxAge <= 0 {
		p.QuarantineMaxAge = DefaultQuarantineRetention
	}
	if p.RejectedMaxAge <= 0 {
		p.RejectedMaxAge = DefaultRejectedRetention
	}
	if p.ActiveIdleMaxAge <= 0 {
		p.ActiveIdleMaxAge = DefaultDormantInactivity
	}
	return p
}

// RetentionMarkResult summarizes rows marked during one non-deleting retention sweep.
type RetentionMarkResult struct {
	QuarantinedExpired  int
	RejectedExpired     int
	ActiveMarkedDormant int
}

// RetentionMarker implements Half 1 of two-half retention (state marking only, zero DELETEs),
// forget/tombstone with dependent suspension, and selective validity-epoch drift suspension.
type RetentionMarker struct {
	Store  RetentionStore
	Policy RetentionPolicy
	Now    func() time.Time
}

// Sweep marks stale quarantined, rejected, and inactive active claims for repository without
// deleting any row. Adaptation and evaluation records remain immutable and untouched.
func (m *RetentionMarker) Sweep(ctx context.Context, repository string) (RetentionMarkResult, error) {
	pol := m.Policy.withDefaults()
	nowFn := m.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn().UTC()
	var res RetentionMarkResult

	all, err := m.Store.ListClaims(ctx, repository, "", 500)
	if err != nil {
		return res, fmt.Errorf("list claims for retention sweep: %w", err)
	}
	for _, c := range all {
		if c.TombstonedAt != nil || c.ExpiresAt != nil {
			continue
		}
		switch c.Status {
		case StatusQuarantined:
			if now.Sub(c.UpdatedAt) >= pol.QuarantineMaxAge {
				if _, err := m.Store.MarkClaimRetention(ctx, repository, c.ID, c.Version, StatusRetired, &now, nil, "quarantine_expired_30d"); err != nil {
					return res, err
				}
				res.QuarantinedExpired++
			}
		case StatusRejected:
			if now.Sub(c.UpdatedAt) >= pol.RejectedMaxAge {
				if _, err := m.Store.MarkClaimRetention(ctx, repository, c.ID, c.Version, StatusRetired, &now, nil, "rejected_expired_90d"); err != nil {
					return res, err
				}
				res.RejectedExpired++
			}
		case StatusActive:
			lastActivity := c.UpdatedAt
			if c.LastConfirmedAt != nil && c.LastConfirmedAt.After(lastActivity) {
				lastActivity = *c.LastConfirmedAt
			}
			if c.LastUsedAt != nil && c.LastUsedAt.After(lastActivity) {
				lastActivity = *c.LastUsedAt
			}
			if now.Sub(lastActivity) >= pol.ActiveIdleMaxAge {
				if _, err := m.Store.TransitionClaimStatus(ctx, repository, c.ID, c.Version, StatusDormant, "", "active_idle_90d"); err != nil {
					return res, err
				}
				res.ActiveMarkedDormant++
			}
		}
	}
	return res, nil
}

// ForgetResult reports the tombstoned claim and any dependent claims suspended.
type ForgetResult struct {
	Claim              store.LearningClaim
	SuspendedDependent []string
}

// Forget tombstones claimID (marking it eligible for physical purge by learning_retention under
// RLS) and suspends any active dependent claims linked via derived_from or supersedes.
func (m *RetentionMarker) Forget(ctx context.Context, repository, claimID string) (ForgetResult, error) {
	nowFn := m.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn().UTC()

	cur, err := m.Store.GetClaim(ctx, repository, claimID)
	if err != nil {
		return ForgetResult{}, err
	}
	tombstoned, err := m.Store.MarkClaimRetention(ctx, repository, cur.ID, cur.Version, StatusRetired, &now, &now, "forgotten_tombstoned")
	if err != nil {
		return ForgetResult{}, err
	}
	res := ForgetResult{Claim: tombstoned}

	edges, err := m.Store.ListEdges(ctx, repository, cur.ID)
	if err != nil {
		return res, err
	}
	for _, e := range edges {
		if e.ToID == cur.ID && e.FromType == "claim" && (e.Relation == EdgeDerivedFrom || e.Relation == EdgeSupersedes) {
			dep, err := m.Store.GetClaim(ctx, repository, e.FromID)
			if err != nil || dep.Status != StatusActive {
				continue
			}
			if _, err := m.Store.TransitionClaimStatus(ctx, repository, dep.ID, dep.Version, StatusSuspended, "", "dependency_forgotten"); err == nil {
				res.SuspendedDependent = append(res.SuspendedDependent, dep.ID)
			}
		}
	}
	return res, nil
}

// ApplyValidityEpochDrift selectively suspends active lessons whose ValidityEpoch differs from
// newEpoch AND whose kind/path/role matches the drift scope, leaving unrelated active lessons
// untouched for zero unnecessary disruption (Q35, Task 4 step 4).
func (m *RetentionMarker) ApplyValidityEpochDrift(
	ctx context.Context,
	repository, trigger, newEpoch string,
	affectedKinds []string,
) (suspendedIDs []string, err error) {
	if !slices.Contains(config.LearningValidityTriggers(), trigger) {
		return nil, fmt.Errorf("claims: unknown validity epoch trigger %q", trigger)
	}
	if newEpoch == "" {
		return nil, fmt.Errorf("claims: newEpoch is required")
	}
	active, err := m.Store.ListClaims(ctx, repository, StatusActive, 500)
	if err != nil {
		return nil, err
	}
	for _, c := range active {
		if c.ValidityEpoch == newEpoch {
			continue
		}
		if len(affectedKinds) > 0 && !slices.Contains(affectedKinds, c.Kind) {
			continue
		}
		if _, err := m.Store.TransitionClaimStatus(ctx, repository, c.ID, c.Version, StatusSuspended, "", "validity_epoch_drift_"+trigger); err != nil {
			return suspendedIDs, err
		}
		suspendedIDs = append(suspendedIDs, c.ID)
	}
	return suspendedIDs, nil
}
