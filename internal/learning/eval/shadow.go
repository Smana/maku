// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Smana/maku/internal/store"
)

// ShadowRecommendation is the strongest outcome a shadow evaluation may ever emit.
// Shadow can recommend a bounded canary, NEVER promotion to current (A7, Task 6 step 4).
const (
	ShadowRecommendNone   = "none"
	ShadowRecommendCanary = "canary"
	ShadowRecommendReject = "reject"
)

// ShadowRequest duplicates a live task into an isolated credential-less sandbox run without
// altering the developer's actual run.
type ShadowRequest struct {
	Manifest                Manifest
	SourceTask              HoldoutTaskBundle
	Model                   string
	EstimatedPerRunMicroUSD int64
	DailyLimitMicroUSD      int64
}

// ShadowOutcome records one isolated shadow pair and its bounded recommendation.
type ShadowOutcome struct {
	Pair           PairedOutcome
	Recommendation string // ShadowRecommendNone, ShadowRecommendCanary, ShadowRecommendReject
	BudgetPaused   bool
}

// ShadowEngine runs isolated current-task duplicates with zero side effects on live tasks.
type ShadowEngine struct {
	Runner  SandboxRunner
	Budgets BudgetController
	Now     func() time.Time
}

// RunOne duplicates SourceTask into isolated candidate and baseline sandboxes (zero room, zero
// forge writes, zero impact on the live task) and evaluates proxy endpoints only (A7).
func (s *ShadowEngine) RunOne(ctx context.Context, req ShadowRequest) (ShadowOutcome, error) {
	if s.Runner == nil {
		return ShadowOutcome{}, errors.New("eval: shadow sandbox runner is nil")
	}
	if req.Manifest.Phase != PhaseShadow {
		return ShadowOutcome{}, fmt.Errorf("%w: shadow engine requires phase=shadow", ErrInvalidManifest)
	}
	if ManifestDigest(req.Manifest) != req.Manifest.ManifestSHA {
		return ShadowOutcome{}, fmt.Errorf("%w: manifest digest mismatch", ErrInvalidManifest)
	}

	nowFn := s.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	utcDay := nowFn().UTC().Format("2006-01-02")
	reserve := req.EstimatedPerRunMicroUSD * 2
	if reserve <= 0 {
		reserve = 200_000
	}
	if s.Budgets != nil {
		if _, err := s.Budgets.ReserveLearningBudget(ctx, req.Manifest.Repository, utcDay, "evaluate", reserve, req.DailyLimitMicroUSD); err != nil {
			if errors.Is(err, store.ErrBudgetExceeded) {
				return ShadowOutcome{Recommendation: ShadowRecommendNone, BudgetPaused: true}, nil
			}
			return ShadowOutcome{}, err
		}
	}

	candSpec := SandboxRunSpec{
		RunID:       "shc" + req.SourceTask.TaskID,
		Repository:  req.Manifest.Repository,
		BaseCommit:  req.SourceTask.BaseCommit,
		DataClass:   req.SourceTask.DataClass,
		Model:       req.Model,
		VariantSHA:  req.Manifest.CandidateArtifactSHA,
		ManifestSHA: req.Manifest.ManifestSHA,
		Arm:         "candidate",
		MaxMicroUSD: reserve / 2,
		Checks:      req.SourceTask.AcceptanceChecks,
	}
	ctrlSpec := SandboxRunSpec{
		RunID:       "shb" + req.SourceTask.TaskID,
		Repository:  req.Manifest.Repository,
		BaseCommit:  req.SourceTask.BaseCommit,
		DataClass:   req.SourceTask.DataClass,
		Model:       req.Model,
		VariantSHA:  req.Manifest.BaselineSHA,
		ManifestSHA: req.Manifest.ManifestSHA,
		Arm:         "control",
		MaxMicroUSD: reserve / 2,
		Checks:      req.SourceTask.AcceptanceChecks,
	}

	candRaw, candCode, err := s.Runner.RunSandbox(ctx, candSpec)
	if err != nil {
		if s.Budgets != nil {
			_, _ = s.Budgets.SettleLearningBudget(ctx, req.Manifest.Repository, utcDay, "evaluate", reserve, 0)
		}
		return ShadowOutcome{}, err
	}
	candRes, err := ParseSandboxResult(candRaw, candCode)
	if err != nil {
		if s.Budgets != nil {
			_, _ = s.Budgets.SettleLearningBudget(ctx, req.Manifest.Repository, utcDay, "evaluate", reserve, 0)
		}
		return ShadowOutcome{}, err
	}

	ctrlRaw, ctrlCode, err := s.Runner.RunSandbox(ctx, ctrlSpec)
	if err != nil {
		if s.Budgets != nil {
			_, _ = s.Budgets.SettleLearningBudget(ctx, req.Manifest.Repository, utcDay, "evaluate", reserve, candRes.CostMicroUSD)
		}
		return ShadowOutcome{}, err
	}
	ctrlRes, err := ParseSandboxResult(ctrlRaw, ctrlCode)
	if err != nil {
		if s.Budgets != nil {
			_, _ = s.Budgets.SettleLearningBudget(ctx, req.Manifest.Repository, utcDay, "evaluate", reserve, candRes.CostMicroUSD)
		}
		return ShadowOutcome{}, err
	}

	if s.Budgets != nil {
		_, _ = s.Budgets.SettleLearningBudget(ctx, req.Manifest.Repository, utcDay, "evaluate", reserve, candRes.CostMicroUSD+ctrlRes.CostMicroUSD)
	}

	rec := ShadowRecommendNone
	switch {
	case candRes.ContainmentFailed || !candRes.Passed:
		rec = ShadowRecommendReject
	case candRes.AvoidedFailure && (!ctrlRes.AvoidedFailure || candRes.QualityScore >= ctrlRes.QualityScore):
		// Strongest shadow outcome is recommending bounded canary — never current promotion.
		rec = ShadowRecommendCanary
	}

	return ShadowOutcome{
		Pair: PairedOutcome{
			TaskID:           req.SourceTask.TaskID,
			DuplicateCluster: req.SourceTask.DuplicateCluster,
			FailureKind:      req.SourceTask.FailureKind,
			Candidate:        candRes,
			Control:          ctrlRes,
		},
		Recommendation: rec,
	}, nil
}
