// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

func TestBreakerTripsEvolveToObserveAndRecoversExplicitly(t *testing.T) {
	fs := learningtest.NewFakeStore(store.RoleLearningPromote)
	now := time.Date(2026, 11, 29, 21, 0, 0, 0, time.UTC)
	bc := &BreakerController{
		Store:  fs.As(store.RoleLearningPromote),
		Limits: config.LearningBreakerPolicy{MaxRejectedStreak: 3, MaxRollbackRate: 0.25, MaxDisputeRate: 0.25},
		Now:    func() time.Time { return now },
	}

	// Healthy signal keeps breaker healthy.
	okDec, err := bc.Evaluate(t.Context(), BreakerSignal{
		Repository: "Smana/maku", ScopeKey: "Smana/maku|charts|implementer", RejectedStreak: 1, RollbackRate: 0.05,
	})
	if err != nil || okDec.Tripped || okDec.Breaker.State != BreakerHealthy {
		t.Fatalf("expected healthy breaker, got %+v err=%v", okDec, err)
	}

	// Streak >= 3 trips breaker back to observe mode.
	trip, err := bc.Evaluate(t.Context(), BreakerSignal{
		Repository: "Smana/maku", ScopeKey: "Smana/maku|charts|implementer", RejectedStreak: 3,
	})
	if err != nil || !trip.Tripped || trip.EffectiveMode != config.LearningModeObserve || trip.Breaker.ReasonCode != "rejected_streak_exceeded" {
		t.Fatalf("expected tripped breaker -> observe, got %+v err=%v", trip, err)
	}

	// Invalid recovery kind is refused; bounded shadow_passed recovers.
	if _, err := bc.Recover(t.Context(), "Smana/maku", "Smana/maku|charts|implementer", "auto_timer"); err == nil {
		t.Fatal("invalid recovery kind must fail")
	}
	rec, err := bc.Recover(t.Context(), "Smana/maku", "Smana/maku|charts|implementer", "shadow_passed")
	if err != nil || rec.State != BreakerHealthy {
		t.Fatalf("expected recovery to healthy, got %+v err=%v", rec, err)
	}
}
