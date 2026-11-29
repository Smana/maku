// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/learning/claims"
	"github.com/Smana/maku/internal/learning/eval"
	"github.com/Smana/maku/internal/learning/learningtest"
	"github.com/Smana/maku/internal/store"
)

func seedPassingEvaluation(t *testing.T, fs *learningtest.FakeStore, evalID, scopeKey, candID, candSHA, baseSHA, epoch string, pol config.ExperimentPolicy) eval.Manifest {
	t.Helper()
	m, err := eval.Register(eval.RegisterInput{
		EvaluationID: evalID, Repository: "Smana/maku", ScopeKey: scopeKey,
		Phase: eval.PhaseReplay, CandidateType: "claim", CandidateID: candID,
		CandidateArtifactSHA: candSHA, BaselineSHA: baseSHA,
		CorpusVersion: "v1", CorpusHash: "sha256:corpus1",
		Policy: pol, AllocationSalt: "salt1", ValidityEpoch: epoch,
		Now: time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	rawM, _ := json.Marshal(m)
	if err := fs.As(store.RoleLearningEvaluate).InsertEvaluation(t.Context(), "Smana/maku", store.LearningEvaluation{
		ID:                   evalID,
		Repository:           "Smana/maku",
		CandidateType:        "claim",
		CandidateID:          candID,
		Phase:                eval.PhaseReplay,
		DataClass:            "public",
		BaselineSHA:          baseSHA,
		CorpusVersion:        "v1",
		ExperimentPolicyHash: m.ExperimentPolicyHash,
		ManifestSHA:          m.ManifestSHA,
		Manifest:             rawM,
		PrimaryEndpoint:      pol.PrimaryEndpoint,
		SamplesCandidate:     10,
		SamplesControl:       10,
		EffectEstimate:       0.5,
		CILow:                0.2,
		CIHigh:               0.8,
		GuardrailsPassed:     true,
		AdversarialPassed:    true,
		Decision:             eval.DecisionPromote,
	}); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPromoterEnforcesAuthorshipHashesScopeAndCAS(t *testing.T) {
	fs := learningtest.NewFakeStore(store.RoleLearningPromote)
	pol := config.ExperimentPolicy{
		Kind: config.AdaptationLessonRetrieval, PrimaryEndpoint: config.EndpointDeterministicProxy,
		MinPracticalEffect: 0.2, Confidence: 0.95, SequentialMethod: config.SequentialOBrienFleming,
		Checkpoints: []int{5, 10}, OfflineSampleCap: 10, MaxCanaryPercent: 10, MaxLiveTasks: 20,
		PostMergeWindowHours: 24, RollbackThreshold: 0.15,
	}
	policyHash := config.PolicyHash(pol)
	scope := "Smana/maku|charts|implementer"

	// Initial promotion onto empty base succeeds.
	m1 := seedPassingEvaluation(t, fs, "eval_p1", scope, "les_1", "sha256:v1", "builtin-baseline-v1", "ep_1", pol)
	prom := &Promoter{Store: fs.As(store.RoleLearningPromote)}

	// Refuses policy hash drift!
	if _, err := prom.PromoteVariant(t.Context(), PromoteVariantRequest{
		Repository: "Smana/maku", ScopeKey: scope, EvaluationID: "eval_p1",
		CandidateSHA: "sha256:v1", ExpectedBaseSHA: "", CurrentPolicyHash: "sha256:different",
	}); !errors.Is(err, ErrPolicyHashMismatch) {
		t.Fatalf("want ErrPolicyHashMismatch, got %v", err)
	}

	// Refuses broader scope than evaluated!
	if _, err := prom.PromoteVariant(t.Context(), PromoteVariantRequest{
		Repository: "Smana/maku", ScopeKey: "Smana/maku|*|*", EvaluationID: "eval_p1",
		CandidateSHA: "sha256:v1", ExpectedBaseSHA: "", CurrentPolicyHash: policyHash,
	}); !errors.Is(err, ErrScopeWideningRefused) {
		t.Fatalf("want ErrScopeWideningRefused, got %v", err)
	}

	// Refuses changed artifact hash!
	if _, err := prom.PromoteVariant(t.Context(), PromoteVariantRequest{
		Repository: "Smana/maku", ScopeKey: scope, EvaluationID: "eval_p1",
		CandidateSHA: "sha256:tampered", ExpectedBaseSHA: "", CurrentPolicyHash: policyHash,
	}); !errors.Is(err, ErrArtifactHashMismatch) {
		t.Fatalf("want ErrArtifactHashMismatch, got %v", err)
	}

	// Valid promotion succeeds and records currentSHA=sha256:v1.
	v1, err := prom.PromoteVariant(t.Context(), PromoteVariantRequest{
		Repository: "Smana/maku", ScopeKey: scope, EvaluationID: "eval_p1",
		CandidateSHA: "sha256:v1", ExpectedBaseSHA: "", CurrentPolicyHash: policyHash,
		ExpectedCorpusHash: m1.CorpusHash, CurrentValidityEpoch: "ep_1",
	})
	if err != nil || v1.CurrentSHA != "sha256:v1" {
		t.Fatalf("valid PromoteVariant failed: v=%+v err=%v", v1, err)
	}

	// Stale base CAS fails with store.ErrBaseMismatch!
	seedPassingEvaluation(t, fs, "eval_p2", scope, "les_2", "sha256:v2", "sha256:stale", "ep_1", pol)
	if _, err := prom.PromoteVariant(t.Context(), PromoteVariantRequest{
		Repository: "Smana/maku", ScopeKey: scope, EvaluationID: "eval_p2",
		CandidateSHA: "sha256:v2", ExpectedBaseSHA: "sha256:stale", CurrentPolicyHash: policyHash,
	}); !errors.Is(err, store.ErrBaseMismatch) {
		t.Fatalf("want ErrBaseMismatch on stale base, got %v", err)
	}

	// PromoteClaim activates an evaluating claim matching evaluation artifact hash.
	c := learningtest.ActiveLesson()
	c.ID = "les_1"
	c.Repository = "Smana/maku"
	c.ContentSHA = "sha256:v1"
	c.Status = claims.StatusQuarantined
	c.Version = 1
	if _, err := fs.As(store.RoleLearningReflect).CreateClaim(t.Context(), c.Repository, c, "seed"); err != nil {
		t.Fatal(err)
	}
	evClaim, err := fs.As(store.RoleLearningReflect).TransitionClaimStatus(t.Context(), c.Repository, c.ID, 1, claims.StatusEvaluating, "", "ev")
	if err != nil {
		t.Fatal(err)
	}
	act, err := prom.PromoteClaim(t.Context(), PromoteClaimRequest{
		Repository: c.Repository, ClaimID: c.ID, ExpectedVersion: evClaim.Version,
		EvaluationID: "eval_p1", CurrentPolicyHash: policyHash, CurrentValidityEpoch: "ep_1",
	})
	if err != nil || act.Status != claims.StatusActive {
		t.Fatalf("PromoteClaim failed: act=%+v err=%v", act, err)
	}
}
