// SPDX-License-Identifier: Apache-2.0

// Package ledger manages UTC daily and monthly learning budget reservations and settlement in
// learning.budget_days, separated by repository and worker. Learning spend is never charged to a
// person, sponsor, or the fleet's task cap (Q17, Task 9 step 3).
package ledger

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/store"
)

// BudgetStore is the consumer-side store subset for UTC learning budget accounting.
type BudgetStore interface {
	ReserveLearningBudget(ctx context.Context, repository, utcDay, worker string, amountMicroUSD, dailyLimitMicroUSD int64) (store.LearningBudgetDay, error)
	SettleLearningBudget(ctx context.Context, repository, utcDay, worker string, reservedReleaseMicroUSD, actualSpentMicroUSD int64) (store.LearningBudgetDay, error)
}

// MonthlySpendReader optionally provides month-to-date settled+reserved spend for a repository.
type MonthlySpendReader interface {
	MonthUsedMicroUSD(ctx context.Context, repository, utcMonth string) (int64, error)
}

// BudgetLedger enforces both UTC daily and monthly effective repository learning ceilings.
// Exhausting the budget returns store.ErrBudgetExceeded so learning pauses without affecting tasks.
type BudgetLedger struct {
	Store   BudgetStore
	Monthly MonthlySpendReader // optional; checked before Reserve when configured
	Now     func() time.Time
}

// Reserve atomically checks effective daily and monthly USD ceilings from cfg and reserves
// amountMicroUSD for (repository, worker) on the current UTC day. A zero budget always refuses
// with store.ErrBudgetExceeded (capture-only observe mode, Q17).
func (l *BudgetLedger) Reserve(ctx context.Context, cfg *config.Config, repository, worker string, amountMicroUSD int64) (store.LearningBudgetDay, error) {
	if l.Store == nil {
		return store.LearningBudgetDay{}, errors.New("learning ledger: store is nil")
	}
	if cfg == nil || !cfg.Learning.IsEnabled() {
		return store.LearningBudgetDay{}, store.ErrBudgetExceeded
	}
	dailyUSD, monthlyUSD := cfg.EffectiveLearningBudgets(repository)
	dailyMicro := config.MicroUSD(dailyUSD)
	monthlyMicro := config.MicroUSD(monthlyUSD)
	if dailyMicro <= 0 || monthlyMicro <= 0 {
		return store.LearningBudgetDay{}, store.ErrBudgetExceeded
	}
	nowFn := l.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn().UTC()
	if l.Monthly != nil {
		used, err := l.Monthly.MonthUsedMicroUSD(ctx, repository, now.Format("2006-01"))
		if err != nil {
			return store.LearningBudgetDay{}, fmt.Errorf("read monthly learning spend: %w", err)
		}
		if used+amountMicroUSD > monthlyMicro {
			return store.LearningBudgetDay{}, store.ErrBudgetExceeded
		}
	}
	return l.Store.ReserveLearningBudget(ctx, repository, now.Format("2006-01-02"), worker, amountMicroUSD, dailyMicro)
}

// Settle releases reservedReleaseMicroUSD and records actualSpentMicroUSD for the current UTC day.
func (l *BudgetLedger) Settle(ctx context.Context, repository, worker string, reservedReleaseMicroUSD, actualSpentMicroUSD int64) (store.LearningBudgetDay, error) {
	if l.Store == nil {
		return store.LearningBudgetDay{}, errors.New("learning ledger: store is nil")
	}
	nowFn := l.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return l.Store.SettleLearningBudget(ctx, repository, nowFn().UTC().Format("2006-01-02"), worker, reservedReleaseMicroUSD, actualSpentMicroUSD)
}
