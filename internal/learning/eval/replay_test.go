// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

type fakeSandboxRunner struct {
	specs []SandboxRunSpec
}

func (f *fakeSandboxRunner) RunSandbox(_ context.Context, spec SandboxRunSpec) ([]byte, int, error) {
	f.specs = append(f.specs, spec)
	avoided := spec.Arm == "candidate"
	raw, _ := json.Marshal(map[string]any{
		"runID":           spec.RunID,
		"avoidedFailure":  avoided,
		"qualityScore":    0.9,
		"costMicroUSD":    50_000,
		"durationSeconds": 5.0,
	})
	return raw, 0, nil
}

func TestReplayEnginePairedForwardOnlyAndBudgetPause(t *testing.T) {
	fixtures := loadReplayFixtures(t)
	now := time.Date(2026, 11, 29, 18, 0, 0, 0, time.UTC)
	fs := learningtest.NewFakeStore(store.RoleLearningEvaluate)
	fs.SetClock(func() time.Time { return now })

	pol := sampleOfflinePolicy()
	pol.OfflineSampleCap = 4
	pol.Checkpoints = []int{2, 4}
	m, err := Register(RegisterInput{
		EvaluationID: "eval_rep_1", Repository: "Smana/maku", ScopeKey: "Smana/maku|charts|implementer",
		Phase: PhaseReplay, CandidateType: "claim", CandidateID: "les_1",
		CandidateArtifactSHA: "sha256:cand1", BaselineSHA: "sha256:base1",
		CorpusVersion: "v1", CorpusHash: CorpusVersionHash("Smana/maku", fixtures),
		Policy: pol, AllocationSalt: "salt1", Now: now,
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	runner := &fakeSandboxRunner{}
	eng := &ReplayEngine{Runner: runner, Budgets: fs.As(store.RoleLearningEvaluate), Now: func() time.Time { return now }}
	// Daily budget allows 2 pairs (4 runs * 50_000 = 200_000) then pauses gracefully without error!
	sum, err := eng.Run(t.Context(), ReplayRequest{
		Manifest:                m,
		Slice:                   HoldoutSlice{Repository: "Smana/maku", CorpusVersion: "v1", CorpusHash: m.CorpusHash, Tasks: fixtures},
		CandidateNewestEvidence: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		Model:                   "agent-default",
		EstimatedPerRunMicroUSD: 50_000,
		DailyLimitMicroUSD:      200_000,
	})
	if err != nil {
		t.Fatalf("ReplayEngine.Run: %v", err)
	}
	if !sum.BudgetPaused || len(sum.Pairs) != 2 {
		t.Fatalf("expected budget pause after 2 pairs, got paused=%v pairs=%d", sum.BudgetPaused, len(sum.Pairs))
	}
	// Verify candidate & control received identical base commit and model.
	if runner.specs[0].BaseCommit != runner.specs[1].BaseCommit || runner.specs[0].Model != runner.specs[1].Model {
		t.Fatalf("pair specs diverged: %+v vs %+v", runner.specs[0], runner.specs[1])
	}
}
