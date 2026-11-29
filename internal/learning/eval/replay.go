// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Smana/maku/internal/store"
)

// BudgetController is the consumer-side interface for UTC daily learning budget reservation and
// settlement around each replay/shadow group (Q17, Task 6 step 6).
type BudgetController interface {
	ReserveLearningBudget(ctx context.Context, repository, utcDay, worker string, amountMicroUSD, dailyLimitMicroUSD int64) (store.LearningBudgetDay, error)
	SettleLearningBudget(ctx context.Context, repository, utcDay, worker string, reservedReleaseMicroUSD, actualSpentMicroUSD int64) (store.LearningBudgetDay, error)
}

// PairedOutcome records one matched pair (candidate vs stable control) on the exact same task,
// base commit, model, and harness (Task 6 step 2).
type PairedOutcome struct {
	TaskID           string
	DuplicateCluster string
	FailureKind      string
	Candidate        SandboxResult
	Control          SandboxResult
}

// ReplayRequest invokes a pre-registered forward-only replay over a holdout slice.
type ReplayRequest struct {
	Manifest                Manifest
	Slice                   HoldoutSlice
	CandidateNewestEvidence time.Time
	Model                   string
	EstimatedPerRunMicroUSD int64
	DailyLimitMicroUSD      int64
}

// ReplaySummary reports paired outcomes and budget accounting for a replay pass.
type ReplaySummary struct {
	ManifestSHA    string
	Pairs          []PairedOutcome
	TotalCostMicro int64
	BudgetPaused   bool
}

// ReplayEngine executes paired candidate-vs-control sandbox replays under a pre-registered
// manifest and UTC learning budget. Exhausting the budget pauses learning without failing tasks.
type ReplayEngine struct {
	Runner  SandboxRunner
	Budgets BudgetController
	Now     func() time.Time
}

// Run verifies manifest & corpus hashes, filters forward-only tasks, reserves learning budget
// before each pair, executes candidate and control on identical base commits, and settles spend.
func (e *ReplayEngine) Run(ctx context.Context, req ReplayRequest) (ReplaySummary, error) {
	if e.Runner == nil {
		return ReplaySummary{}, errors.New("eval: replay sandbox runner is nil")
	}
	if req.Manifest.Phase != PhaseReplay {
		return ReplaySummary{}, fmt.Errorf("%w: replay engine requires phase=replay", ErrInvalidManifest)
	}
	if ManifestDigest(req.Manifest) != req.Manifest.ManifestSHA {
		return ReplaySummary{}, fmt.Errorf("%w: manifest digest mismatch", ErrInvalidManifest)
	}
	if CorpusVersionHash(req.Manifest.Repository, req.Slice.Tasks) != req.Manifest.CorpusHash {
		return ReplaySummary{}, ErrCorpusHashMismatch
	}
	eligible := FilterForwardOnly(req.Slice.Tasks, req.CandidateNewestEvidence)
	if len(eligible) == 0 {
		return ReplaySummary{}, ErrNoForwardTasks
	}

	nowFn := e.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	utcDay := nowFn().UTC().Format("2006-01-02")
	perPairReserve := req.EstimatedPerRunMicroUSD * 2
	if perPairReserve <= 0 {
		perPairReserve = 200_000
	}

	out := ReplaySummary{ManifestSHA: req.Manifest.ManifestSHA}
	limit := len(eligible)
	if req.Manifest.MaxSampleCap > 0 && req.Manifest.MaxSampleCap < limit {
		limit = req.Manifest.MaxSampleCap
	}

	for i := 0; i < limit; i++ {
		task := eligible[i]
		if e.Budgets != nil {
			if _, err := e.Budgets.ReserveLearningBudget(ctx, req.Manifest.Repository, utcDay, "evaluate", perPairReserve, req.DailyLimitMicroUSD); err != nil {
				if errors.Is(err, store.ErrBudgetExceeded) {
					out.BudgetPaused = true
					return out, nil
				}
				return out, err
			}
		}

		candSpec := SandboxRunSpec{
			RunID:       fmt.Sprintf("evc%05d", i),
			Repository:  req.Manifest.Repository,
			BaseCommit:  task.BaseCommit,
			DataClass:   task.DataClass,
			Model:       req.Model,
			VariantSHA:  req.Manifest.CandidateArtifactSHA,
			ManifestSHA: req.Manifest.ManifestSHA,
			Arm:         "candidate",
			MaxMicroUSD: perPairReserve / 2,
			Checks:      task.AcceptanceChecks,
		}
		ctrlSpec := SandboxRunSpec{
			RunID:       fmt.Sprintf("evb%05d", i),
			Repository:  req.Manifest.Repository,
			BaseCommit:  task.BaseCommit,
			DataClass:   task.DataClass,
			Model:       req.Model,
			VariantSHA:  req.Manifest.BaselineSHA,
			ManifestSHA: req.Manifest.ManifestSHA,
			Arm:         "control",
			MaxMicroUSD: perPairReserve / 2,
			Checks:      task.AcceptanceChecks,
		}

		candRaw, candCode, err := e.Runner.RunSandbox(ctx, candSpec)
		if err != nil {
			if e.Budgets != nil {
				_, _ = e.Budgets.SettleLearningBudget(ctx, req.Manifest.Repository, utcDay, "evaluate", perPairReserve, 0)
			}
			return out, err
		}
		candRes, err := ParseSandboxResult(candRaw, candCode)
		if err != nil {
			if e.Budgets != nil {
				_, _ = e.Budgets.SettleLearningBudget(ctx, req.Manifest.Repository, utcDay, "evaluate", perPairReserve, 0)
			}
			return out, err
		}

		ctrlRaw, ctrlCode, err := e.Runner.RunSandbox(ctx, ctrlSpec)
		if err != nil {
			if e.Budgets != nil {
				_, _ = e.Budgets.SettleLearningBudget(ctx, req.Manifest.Repository, utcDay, "evaluate", perPairReserve, candRes.CostMicroUSD)
			}
			return out, err
		}
		ctrlRes, err := ParseSandboxResult(ctrlRaw, ctrlCode)
		if err != nil {
			if e.Budgets != nil {
				_, _ = e.Budgets.SettleLearningBudget(ctx, req.Manifest.Repository, utcDay, "evaluate", perPairReserve, candRes.CostMicroUSD)
			}
			return out, err
		}

		pairCost := candRes.CostMicroUSD + ctrlRes.CostMicroUSD
		if e.Budgets != nil {
			_, _ = e.Budgets.SettleLearningBudget(ctx, req.Manifest.Repository, utcDay, "evaluate", perPairReserve, pairCost)
		}
		out.TotalCostMicro += pairCost
		out.Pairs = append(out.Pairs, PairedOutcome{
			TaskID:           task.TaskID,
			DuplicateCluster: task.DuplicateCluster,
			FailureKind:      task.FailureKind,
			Candidate:        candRes,
			Control:          ctrlRes,
		})
	}
	return out, nil
}
