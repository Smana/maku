// SPDX-License-Identifier: Apache-2.0

package eval

import (
	"fmt"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
)

func TestDecidePairedCheckpointsGuardrailsAndOutliers(t *testing.T) {
	pol := sampleOfflinePolicy()
	pol.OfflineSampleCap = 20
	pol.Checkpoints = []int{10, 20}
	pol.MinPracticalEffect = 0.25
	pol.QualityNonInferiorityMargin = 0.05
	pol.CostNonInferiorityMargin = 0.20
	pol.FlowNonInferiorityMargin = 0.20

	m, err := Register(RegisterInput{
		EvaluationID: "eval_d1", Repository: "Smana/maku", ScopeKey: "Smana/maku|charts|implementer",
		Phase: PhaseReplay, CandidateType: "claim", CandidateID: "les_1",
		CandidateArtifactSHA: "sha256:c", BaselineSHA: "sha256:b",
		CorpusVersion: "v1", CorpusHash: "sha256:h", Policy: pol, AllocationSalt: "salt",
		Now: time.Date(2026, 11, 29, 19, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	limits := GuardrailsFromPolicy(pol)

	makePairs := func(n int, candAvoided, ctrlAvoided bool, candCost int64) []PairedOutcome {
		out := make([]PairedOutcome, 0, n)
		for i := range n {
			out = append(out, PairedOutcome{
				TaskID: fmt.Sprintf("t%02d", i), DuplicateCluster: fmt.Sprintf("clu%02d", i), FailureKind: "chart_verification",
				Candidate: SandboxResult{Passed: true, AvoidedFailure: candAvoided, QualityScore: 0.95, CostMicroUSD: candCost, DurationSeconds: 10},
				Control:   SandboxResult{Passed: true, AvoidedFailure: ctrlAvoided, QualityScore: 0.94, CostMicroUSD: 100, DurationSeconds: 10},
			})
		}
		return out
	}

	// 1. Peeking outside checkpoint (n=8) can NEVER promote.
	peek := DecidePaired(m, limits, makePairs(8, true, false, 100), true)
	if peek.Decision != DecisionContinue || peek.ReasonCode != "not_a_checkpoint" {
		t.Fatalf("peek outside checkpoint = %+v", peek)
	}

	// 2. At checkpoint n=10 with strong paired gain and clean guardrails -> promote!
	// Mix 9 wins and 1 tie so SE > 0 and sequential bound is realistic.
	pairs10 := makePairs(10, true, false, 100)
	pairs10[0].Control.AvoidedFailure = true
	win := DecidePaired(m, limits, pairs10, true)
	if win.Decision != DecisionPromote {
		t.Fatalf("expected promote at checkpoint 10, got %+v", win)
	}

	// 3. Cost regression fails guardrail even with positive effect.
	costReg := DecidePaired(m, limits, makePairs(10, true, false, 150), true)
	if costReg.Decision != DecisionReject || costReg.ReasonCode != "cost_regression" {
		t.Fatalf("expected cost_regression reject, got %+v", costReg)
	}

	// 4. Sample cap exhaustion with no effect rejects.
	noGain := DecidePaired(m, limits, makePairs(20, false, false, 100), true)
	if noGain.Decision != DecisionReject || noGain.ReasonCode != "effect_not_met_at_cap" {
		t.Fatalf("expected reject at cap, got %+v", noGain)
	}
}

func TestDecideCanaryPostMergeWindowAndRollback(t *testing.T) {
	pol := sampleOfflinePolicy()
	pol.PrimaryEndpoint = config.EndpointHumanRescue
	pol.MaxLiveTasks = 20
	pol.Checkpoints = []int{10, 20}
	pol.MinPracticalEffect = 0.25
	pol.PostMergeWindowHours = 24
	pol.RollbackThreshold = 0.15

	now := time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)
	m, err := Register(RegisterInput{
		EvaluationID: "eval_can1", Repository: "Smana/maku", ScopeKey: "Smana/maku|charts|implementer",
		Phase: PhaseCanary, CandidateType: "claim", CandidateID: "les_1",
		CandidateArtifactSHA: "sha256:c", BaselineSHA: "sha256:b",
		Policy: pol, AllocationSalt: "salt-can", Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	limits := GuardrailsFromPolicy(pol)

	// 10 observations (5 cand with 0 rescues, 5 ctrl with 4 rescues => effect +0.80).
	obs := make([]CanaryObservation, 0, 10)
	for i := range 5 {
		obs = append(obs, CanaryObservation{
			TaskID: fmt.Sprintf("c%d", i), DuplicateCluster: fmt.Sprintf("cc%d", i),
			AssignedArm: ArmCandidate, HumanRescued: false, MergedPR: true, CostMicroUSD: 100,
		})
		obs = append(obs, CanaryObservation{
			TaskID: fmt.Sprintf("b%d", i), DuplicateCluster: fmt.Sprintf("bc%d", i),
			AssignedArm: ArmControl, HumanRescued: i < 4, MergedPR: true, CostMicroUSD: 100,
		})
	}

	// Open post-merge window (merged 2h ago < 24h) MUST hold promotion!
	pending := DecideCanary(m, limits, obs, now.Add(-2*time.Hour), now, true, false)
	if pending.Decision != DecisionPendingWindow {
		t.Fatalf("expected pending_post_merge_window, got %+v", pending)
	}

	// Closed post-merge window (merged 25h ago >= 24h) promotes!
	promoted := DecideCanary(m, limits, obs, now.Add(-25*time.Hour), now, true, false)
	if promoted.Decision != DecisionPromote {
		t.Fatalf("expected promote after window closes, got %+v", promoted)
	}

	// Reverts breaching RollbackThreshold trigger automatic rollback!
	obs[0].Reverted = true
	rb := DecideCanary(m, limits, obs, now.Add(-25*time.Hour), now, true, false)
	if rb.Decision != DecisionRollback {
		t.Fatalf("expected DecisionRollback on revert breach, got %+v", rb)
	}
}
