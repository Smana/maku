// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"testing"
	"time"

	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

func TestShadowEngineRecommendsCanaryNeverPromotion(t *testing.T) {
	fixtures := loadReplayFixtures(t)
	now := time.Date(2026, 11, 29, 18, 30, 0, 0, time.UTC)
	fs := learningtest.NewFakeStore(store.RoleLearningEvaluate)

	pol := sampleOfflinePolicy()
	pol.OfflineSampleCap = 10
	pol.Checkpoints = []int{5, 10}
	m, err := Register(RegisterInput{
		EvaluationID: "eval_sh_1", Repository: "Smana/maku", ScopeKey: "Smana/maku|charts|implementer",
		Phase: PhaseShadow, CandidateType: "claim", CandidateID: "les_1",
		CandidateArtifactSHA: "sha256:cand1", BaselineSHA: "sha256:base1",
		CorpusVersion: "v1", CorpusHash: "sha256:shadow", Policy: pol, AllocationSalt: "salt-sh", Now: now,
	})
	if err != nil {
		t.Fatalf("Register shadow: %v", err)
	}
	runner := &fakeSandboxRunner{}
	eng := &ShadowEngine{Runner: runner, Budgets: fs.As(store.RoleLearningEvaluate), Now: func() time.Time { return now }}
	out, err := eng.RunOne(t.Context(), ShadowRequest{
		Manifest:                m,
		SourceTask:              fixtures[0],
		Model:                   "agent-default",
		EstimatedPerRunMicroUSD: 50_000,
		DailyLimitMicroUSD:      1_000_000,
	})
	if err != nil {
		t.Fatalf("ShadowEngine.RunOne: %v", err)
	}
	if out.Recommendation != ShadowRecommendCanary {
		t.Fatalf("Recommendation = %q, want %q (never current promotion)", out.Recommendation, ShadowRecommendCanary)
	}
	if runner.specs[0].RoomRef != "" || len(runner.specs[0].SafeOutputs) != 0 {
		t.Fatalf("shadow run must stay isolated from live room/forge: %+v", runner.specs[0])
	}
}
