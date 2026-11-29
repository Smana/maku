// SPDX-License-Identifier: Apache-2.0

package ledger

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

type fakeMonthlyReader struct {
	used int64
}

func (f fakeMonthlyReader) MonthUsedMicroUSD(_ context.Context, _, _ string) (int64, error) {
	return f.used, nil
}

func TestBudgetLedgerDailyMonthlyAndZeroDefaultCap(t *testing.T) {
	fs := learningtest.NewFakeStore(store.RoleLearningReflect)
	now := time.Date(2026, 11, 29, 21, 30, 0, 0, time.UTC)
	en := true

	// 1. Default zero budget refuses reservations (capture-only observe, Q17).
	zeroCfg := &config.Config{
		Learning: config.FactoryLearning{Enabled: &en},
	}
	bl := &BudgetLedger{Store: fs.As(store.RoleLearningReflect), Now: func() time.Time { return now }}
	if _, err := bl.Reserve(t.Context(), zeroCfg, "Smana/maku", "reflect", 100_000); !errors.Is(err, store.ErrBudgetExceeded) {
		t.Fatalf("zero default budget must fail with ErrBudgetExceeded, got %v", err)
	}

	// 2. Positive daily & monthly budget reserves and settles cleanly across workers.
	cfg := &config.Config{
		Learning: config.FactoryLearning{
			Enabled: &en,
			Budgets: config.LearningBudgets{DailyUSD: 1.0, MonthlyUSD: 10.0},
		},
	}
	if _, err := bl.Reserve(t.Context(), cfg, "Smana/maku", "reflect", 600_000); err != nil {
		t.Fatalf("Reserve 0.60 USD: %v", err)
	}
	// Exceeding remaining daily budget pauses cleanly with ErrBudgetExceeded.
	if _, err := bl.Reserve(t.Context(), cfg, "Smana/maku", "evaluate", 500_000); !errors.Is(err, store.ErrBudgetExceeded) {
		t.Fatalf("over daily ceiling must return ErrBudgetExceeded, got %v", err)
	}
	// Settle reflect at 200_000 micro-USD frees 400_000 so evaluate fits!
	if _, err := bl.Settle(t.Context(), "Smana/maku", "reflect", 600_000, 200_000); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if _, err := bl.Reserve(t.Context(), cfg, "Smana/maku", "evaluate", 500_000); err != nil {
		t.Fatalf("Reserve after settle: %v", err)
	}

	// 3. Monthly ceiling blocks even when daily room exists.
	bl.Monthly = fakeMonthlyReader{used: 9_900_000}
	if _, err := bl.Reserve(t.Context(), cfg, "Smana/maku", "reflect", 200_000); !errors.Is(err, store.ErrBudgetExceeded) {
		t.Fatalf("over monthly ceiling must return ErrBudgetExceeded, got %v", err)
	}
}
