// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/store"
)

// Closed breaker states.
const (
	BreakerHealthy = "healthy"
	BreakerTripped = "tripped"
)

// BreakerStore is the consumer-side store subset for scoped learning circuit breakers.
type BreakerStore interface {
	UpsertBreaker(ctx context.Context, repository string, b store.LearningBreaker) error
	ListBreakers(ctx context.Context, repository string) ([]store.LearningBreaker, error)
}

// BreakerSignal is the latest rolling health observation for one (repository, scopeKey).
type BreakerSignal struct {
	Repository             string
	ScopeKey               string
	TaskClass              string
	Role                   string
	ValidityEpoch          string
	RejectedStreak         int
	RollbackRate           float64
	DisputeRate            float64
	SustainedNegativeValue bool
}

// BreakerDecision reports the persisted breaker state and effective fallback mode.
type BreakerDecision struct {
	Breaker       store.LearningBreaker
	Tripped       bool
	EffectiveMode string // config.LearningModeObserve when tripped; empty when healthy
}

// BreakerController evaluates scoped learning health and trips evolve -> observe without
// affecting stable tasks or deleting evidence (Q40, Task 9 step 4).
type BreakerController struct {
	Store  BreakerStore
	Limits config.LearningBreakerPolicy
	Now    func() time.Time
}

// Evaluate checks sig against configured breaker ceilings and persists any transition.
func (c *BreakerController) Evaluate(ctx context.Context, sig BreakerSignal) (BreakerDecision, error) {
	if c.Store == nil {
		return BreakerDecision{}, errors.New("promote: breaker store is nil")
	}
	nowFn := c.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn().UTC()

	maxStreak := c.Limits.MaxRejectedStreak
	if maxStreak <= 0 {
		maxStreak = 5
	}
	maxRollback := c.Limits.MaxRollbackRate
	if maxRollback <= 0 {
		maxRollback = 0.25
	}
	maxDispute := c.Limits.MaxDisputeRate
	if maxDispute <= 0 {
		maxDispute = 0.25
	}

	reason := ""
	switch {
	case sig.RejectedStreak >= maxStreak:
		reason = "rejected_streak_exceeded"
	case sig.RollbackRate >= maxRollback:
		reason = "rollback_rate_exceeded"
	case sig.DisputeRate >= maxDispute:
		reason = "dispute_rate_exceeded"
	case sig.SustainedNegativeValue:
		reason = "sustained_negative_value"
	}

	b := store.LearningBreaker{
		ScopeKey:       sig.ScopeKey,
		Repository:     sig.Repository,
		TaskClass:      sig.TaskClass,
		Role:           sig.Role,
		State:          BreakerHealthy,
		RejectedStreak: sig.RejectedStreak,
		RollbackRate:   sig.RollbackRate,
		DisputeRate:    sig.DisputeRate,
		ValidityEpoch:  sig.ValidityEpoch,
		UpdatedAt:      now,
	}
	dec := BreakerDecision{}
	if reason != "" {
		b.State = BreakerTripped
		b.ReasonCode = reason
		b.TrippedAt = &now
		dec.Tripped = true
		dec.EffectiveMode = config.LearningModeObserve
	}
	if err := c.Store.UpsertBreaker(ctx, sig.Repository, b); err != nil {
		return BreakerDecision{}, err
	}
	dec.Breaker = b
	return dec, nil
}

// Recover transitions a tripped breaker back to healthy strictly via bounded shadow proof or
// explicit maintainer action (Q40).
func (c *BreakerController) Recover(ctx context.Context, repository, scopeKey, recoveryKind string) (store.LearningBreaker, error) {
	if recoveryKind != "shadow_passed" && recoveryKind != "maintainer_action" {
		return store.LearningBreaker{}, fmt.Errorf("promote: invalid breaker recovery kind %q", recoveryKind)
	}
	if c.Store == nil {
		return store.LearningBreaker{}, errors.New("promote: breaker store is nil")
	}
	nowFn := c.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn().UTC()
	b := store.LearningBreaker{
		ScopeKey:    scopeKey,
		Repository:  repository,
		State:       BreakerHealthy,
		ReasonCode:  "recovered_" + recoveryKind,
		RecoveredAt: &now,
		UpdatedAt:   now,
	}
	if err := c.Store.UpsertBreaker(ctx, repository, b); err != nil {
		return store.LearningBreaker{}, err
	}
	return b, nil
}
