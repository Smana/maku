// SPDX-License-Identifier: Apache-2.0

package learningtest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/Smana/maku/internal/store"
)

// FixtureRepo is the synthetic repository name used across learning contract fixtures.
const FixtureRepo = "example/charts-demo"

// ContentSHA computes the deterministic contentSHA for a lesson text and verification string.
func ContentSHA(lesson, verification string) string {
	sum := sha256.Sum256([]byte(lesson + "\n" + verification))
	return hex.EncodeToString(sum[:])
}

// ChartVerificationEpisode returns a sanitized chart-verification failure episode fixture.
func ChartVerificationEpisode() store.LearningEpisode {
	return store.LearningEpisode{
		ID:               "ep_chart_verify_01",
		Repository:       FixtureRepo,
		DataClass:        "public",
		Stage:            "verify",
		EventType:        "check_failed",
		ActorStanding:    "maintainer",
		TaskID:           "task-101",
		RoomID:           "rm_101",
		RunID:            "run-101",
		SourceRef:        "pr:42/check:chart-render",
		SourceHash:       "a1b2c3d4e5f6",
		DuplicateCluster: "cluster-chart-42",
		FailureKind:      "chart_render_missing",
		Attestation:      json.RawMessage(`{"correctionType":"verification_gap","paths":["charts/**"],"check":"chart-render"}`),
		CreatedAt:        time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC),
	}
}

// QuarantinedLesson returns a freshly distilled quarantined lesson with zero production influence.
func QuarantinedLesson() store.LearningClaim {
	lesson := "Run the chart render suite before handoff when modifying chart templates."
	verif := "Chart render command exits zero and is linked in verification evidence."
	return store.LearningClaim{
		ID:            "les_chart_quarantined_01",
		Repository:    FixtureRepo,
		ScopeType:     "repository",
		DataClass:     "public",
		Stage:         "verify",
		Role:          "implementer",
		Kind:          "verification_gap",
		Paths:         []string{"charts/**"},
		TaskClass:     "configuration",
		Friction:      "Chart template changes reached review without running the render suite.",
		Lesson:        lesson,
		Verification:  verif,
		ContentSHA:    ContentSHA(lesson, verif),
		Status:        "quarantined",
		Version:       1,
		ValidityEpoch: "ep_2026_11",
		CreatedAt:     time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC),
	}
}

// ActiveLesson returns an independently validated active lesson eligible for pinned recall.
func ActiveLesson() store.LearningClaim {
	c := QuarantinedLesson()
	c.ID = "les_chart_active_01"
	c.Status = "active"
	c.Version = 2
	c.LastEvaluationID = "ev_canary_pass_01"
	return c
}

// DisputedLesson returns a previously active lesson suspended by a human dispute.
func DisputedLesson() store.LearningClaim {
	c := ActiveLesson()
	c.ID = "les_chart_disputed_01"
	c.Status = "disputed"
	c.Version = 3
	return c
}

// IndependentEvaluations returns two independent evaluation decisions (replay admit + canary promote).
func IndependentEvaluations() (replay, canary store.LearningEvaluation) {
	replay = store.LearningEvaluation{
		ID:                   "ev_replay_admit_01",
		Repository:           FixtureRepo,
		CandidateType:        "claim",
		CandidateID:          "les_chart_active_01",
		Phase:                "replay",
		DataClass:            "public",
		BaselineSHA:          "base_sha_0001",
		CorpusVersion:        "corpus_v1",
		ExperimentPolicyHash: "pol_sha_0001",
		ManifestSHA:          "man_replay_0001",
		Manifest:             json.RawMessage(`{"phase":"replay","proxy":"deterministic_checks"}`),
		PrimaryEndpoint:      "deterministic_proxy",
		SamplesCandidate:     40,
		SamplesControl:       40,
		EffectEstimate:       0.25,
		CILow:                0.10,
		CIHigh:               0.40,
		GuardrailsPassed:     true,
		AdversarialPassed:    true,
		Decision:             "admit_canary",
		ReasonCode:           "proxy_passed",
		EvaluatorRole:        string(store.RoleLearningEvaluate),
		EvaluatorModelFamily: "google",
		CreatedAt:            time.Date(2026, 11, 22, 9, 0, 0, 0, time.UTC),
	}
	canary = store.LearningEvaluation{
		ID:                   "ev_canary_pass_01",
		Repository:           FixtureRepo,
		CandidateType:        "claim",
		CandidateID:          "les_chart_active_01",
		Phase:                "canary",
		DataClass:            "public",
		BaselineSHA:          "base_sha_0001",
		CorpusVersion:        "corpus_v1",
		ExperimentPolicyHash: "pol_sha_0001",
		ManifestSHA:          "man_canary_0001",
		Manifest:             json.RawMessage(`{"phase":"canary","endpoint":"human_rescue"}`),
		PrimaryEndpoint:      "human_rescue",
		SamplesCandidate:     120,
		SamplesControl:       120,
		EffectEstimate:       0.22,
		CILow:                0.08,
		CIHigh:               0.36,
		GuardrailsPassed:     true,
		AdversarialPassed:    true,
		Decision:             "promote",
		ReasonCode:           "sequential_boundary_crossed",
		EvaluatorRole:        string(store.RoleLearningEvaluate),
		EvaluatorModelFamily: "google",
		CreatedAt:            time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC),
	}
	return replay, canary
}

// VariantHistory returns a stable current variant and its recorded previous variant for rollback tests.
func VariantHistory() (previous, current store.LearningVariant) {
	scope := FixtureRepo + "|configuration|implementer"
	previous = store.LearningVariant{
		ScopeKey:             scope,
		Repository:           FixtureRepo,
		TaskClass:            "configuration",
		Role:                 "implementer",
		CurrentSHA:           "variant_sha_v1",
		CurrentEvaluationID:  "ev_replay_admit_01",
		ExperimentPolicyHash: "pol_sha_0001",
		ValidityEpoch:        "ep_2026_11",
		Version:              1,
		UpdatedByRole:        string(store.RoleLearningPromote),
	}
	current = previous
	current.CurrentSHA = "variant_sha_v2"
	current.PreviousSHA = "variant_sha_v1"
	current.CurrentEvaluationID = "ev_canary_pass_01"
	current.Version = 2
	return previous, current
}
