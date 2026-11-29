// SPDX-License-Identifier: Apache-2.0

// Package promote implements atomic evidence-bound promotion, previous-hash rollback, and scoped
// circuit breakers for developer-journey learning (Q20, Q26, Q40, A3, A12, A20).
package promote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Smana/maku/internal/learning/claims"
	"github.com/Smana/maku/internal/learning/eval"
	"github.com/Smana/maku/internal/store"
)

// Closed fail-closed promotion refusal sentinels.
var (
	ErrUnauthorizedEvaluator = errors.New("promote: evaluation was not authored by learning_evaluate")
	ErrIncompleteEvidence    = errors.New("promote: evaluation did not pass decision, guardrails, and adversarial gates")
	ErrManifestDigestInvalid = errors.New("promote: evaluation manifest digest mismatch")
	ErrPolicyHashMismatch    = errors.New("promote: experiment policy hash does not match current human-owned policy")
	ErrArtifactHashMismatch  = errors.New("promote: candidate artifact hash changed since evaluation")
	ErrCorpusHashMismatch    = errors.New("promote: corpus hash mismatch")
	ErrScopeWideningRefused  = errors.New("promote: target scope is broader than evaluated scope")
	ErrValidityEpochMismatch = errors.New("promote: validity epoch drifted since evaluation")
)

// PromoteStore is the consumer-side store subset used by Promoter (runs as learning_promote).
type PromoteStore interface {
	GetEvaluation(ctx context.Context, repository, id string) (store.LearningEvaluation, error)
	GetClaim(ctx context.Context, repository, id string) (store.LearningClaim, error)
	TransitionClaimStatus(ctx context.Context, repository, id string, expectedVersion int, newStatus, evaluationID, reasonCode string) (store.LearningClaim, error)
	PromoteVariant(ctx context.Context, repository string, val store.LearningVariant, expectedBaseSHA, triggeredBy, reasonCode string) (store.LearningVariant, error)
}

// PromoteVariantRequest promotes a variant pointer atomically after verifying frozen evidence.
type PromoteVariantRequest struct {
	Repository           string
	ScopeKey             string
	TaskClass            string
	Role                 string
	EvaluationID         string
	CandidateSHA         string
	ExpectedBaseSHA      string
	CurrentPolicyHash    string
	ExpectedCorpusHash   string
	CurrentValidityEpoch string
	TriggeredBy          string
	ReasonCode           string
}

// PromoteClaimRequest activates an evaluating lesson claim after verifying frozen evidence.
type PromoteClaimRequest struct {
	Repository           string
	ClaimID              string
	ExpectedVersion      int
	EvaluationID         string
	CurrentPolicyHash    string
	CurrentValidityEpoch string
	ReasonCode           string
}

// Promoter atomically advances active lesson/variant pointers strictly from verified evaluations
// authored by learning_evaluate. It cannot generate artifacts or override failed/incomplete gates.
type Promoter struct {
	Store PromoteStore
}

// PromoteVariant verifies evaluator authorship, manifest integrity, policy/corpus/artifact/epoch
// hashes, scope fidelity, and CAS base hash before moving learning.variants atomically.
func (p *Promoter) PromoteVariant(ctx context.Context, req PromoteVariantRequest) (store.LearningVariant, error) {
	if p.Store == nil {
		return store.LearningVariant{}, errors.New("promote: store is nil")
	}
	ev, manifest, err := p.verifyEvaluation(ctx, req.Repository, req.EvaluationID, req.CurrentPolicyHash, req.CurrentValidityEpoch)
	if err != nil {
		return store.LearningVariant{}, err
	}
	if manifest.ScopeKey != req.ScopeKey {
		return store.LearningVariant{}, fmt.Errorf("%w: eval=%q req=%q", ErrScopeWideningRefused, manifest.ScopeKey, req.ScopeKey)
	}
	if manifest.CandidateArtifactSHA != req.CandidateSHA {
		return store.LearningVariant{}, ErrArtifactHashMismatch
	}
	if req.ExpectedCorpusHash != "" && manifest.CorpusHash != req.ExpectedCorpusHash {
		return store.LearningVariant{}, ErrCorpusHashMismatch
	}
	if req.ExpectedBaseSHA != "" && manifest.BaselineSHA != req.ExpectedBaseSHA {
		return store.LearningVariant{}, store.ErrBaseMismatch
	}
	reason := req.ReasonCode
	if reason == "" {
		reason = "evidence_verified_promotion"
	}
	triggeredBy := req.TriggeredBy
	if triggeredBy == "" {
		triggeredBy = "system:learning-promote"
	}
	return p.Store.PromoteVariant(ctx, req.Repository, store.LearningVariant{
		ScopeKey:             req.ScopeKey,
		Repository:           req.Repository,
		TaskClass:            req.TaskClass,
		Role:                 req.Role,
		CurrentSHA:           req.CandidateSHA,
		CurrentEvaluationID:  ev.ID,
		ExperimentPolicyHash: ev.ExperimentPolicyHash,
		ValidityEpoch:        req.CurrentValidityEpoch,
	}, req.ExpectedBaseSHA, triggeredBy, reason)
}

// PromoteClaim transitions an evaluating claim to active strictly after verifying its evaluation.
func (p *Promoter) PromoteClaim(ctx context.Context, req PromoteClaimRequest) (store.LearningClaim, error) {
	if p.Store == nil {
		return store.LearningClaim{}, errors.New("promote: store is nil")
	}
	ev, manifest, err := p.verifyEvaluation(ctx, req.Repository, req.EvaluationID, req.CurrentPolicyHash, req.CurrentValidityEpoch)
	if err != nil {
		return store.LearningClaim{}, err
	}
	cl, err := p.Store.GetClaim(ctx, req.Repository, req.ClaimID)
	if err != nil {
		return store.LearningClaim{}, err
	}
	if cl.Status != claims.StatusEvaluating {
		return store.LearningClaim{}, fmt.Errorf("%w: claim %s is %s, want evaluating", claims.ErrIllegalTransition, cl.ID, cl.Status)
	}
	if manifest.CandidateID != cl.ID || manifest.CandidateArtifactSHA != cl.ContentSHA {
		return store.LearningClaim{}, ErrArtifactHashMismatch
	}
	reason := req.ReasonCode
	if reason == "" {
		reason = "evaluation_passed"
	}
	return p.Store.TransitionClaimStatus(ctx, req.Repository, cl.ID, req.ExpectedVersion, claims.StatusActive, ev.ID, reason)
}

func (p *Promoter) verifyEvaluation(ctx context.Context, repo, evalID, currentPolicyHash, currentEpoch string) (store.LearningEvaluation, eval.Manifest, error) {
	ev, err := p.Store.GetEvaluation(ctx, repo, evalID)
	if err != nil {
		return store.LearningEvaluation{}, eval.Manifest{}, fmt.Errorf("load evaluation %s: %w", evalID, err)
	}
	if ev.EvaluatorRole != string(store.RoleLearningEvaluate) {
		return store.LearningEvaluation{}, eval.Manifest{}, ErrUnauthorizedEvaluator
	}
	if ev.Decision != eval.DecisionPromote || !ev.GuardrailsPassed || !ev.AdversarialPassed {
		return store.LearningEvaluation{}, eval.Manifest{}, ErrIncompleteEvidence
	}
	var manifest eval.Manifest
	if len(ev.Manifest) == 0 || json.Unmarshal(ev.Manifest, &manifest) != nil {
		return store.LearningEvaluation{}, eval.Manifest{}, ErrManifestDigestInvalid
	}
	if eval.ManifestDigest(manifest) != ev.ManifestSHA || manifest.ManifestSHA != ev.ManifestSHA {
		return store.LearningEvaluation{}, eval.Manifest{}, ErrManifestDigestInvalid
	}
	if currentPolicyHash != "" && (ev.ExperimentPolicyHash != currentPolicyHash || manifest.ExperimentPolicyHash != currentPolicyHash) {
		return store.LearningEvaluation{}, eval.Manifest{}, ErrPolicyHashMismatch
	}
	if currentEpoch != "" && manifest.ValidityEpoch != "" && manifest.ValidityEpoch != currentEpoch {
		return store.LearningEvaluation{}, eval.Manifest{}, ErrValidityEpochMismatch
	}
	return ev, manifest, nil
}
