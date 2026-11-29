// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"context"
	"errors"
	"fmt"

	"github.com/Smana/maku/internal/store"
)

// RollbackStore is the consumer-side store subset for atomic previous-hash variant rollback.
// Both learning_promote and learning_api can call RollbackVariant under PostgreSQL's trigger.
type RollbackStore interface {
	RollbackVariant(ctx context.Context, repository, scopeKey string, dispute store.LearningDispute, reasonCode string) (store.LearningVariant, error)
}

// LiveRunRevoker connects ONLY to the existing frozen run-control path to revoke live runs during
// a verified security containment event (Global Constraints, Task 9 step 2).
type LiveRunRevoker interface {
	RevokeRunsForVariant(ctx context.Context, repository, variantSHA, reasonCode string) (revoked int, err error)
}

// RollbackRequest rolls a variant scope back to its exact previous_sha.
type RollbackRequest struct {
	Repository          string
	ScopeKey            string
	DisputeID           string
	ActorSubject        string
	ReasonCode          string
	SanitizedReason     string
	SecurityContainment bool // ONLY true for frozen security policy violations
}

// RollbackResult reports the restored variant pointer and any live runs revoked under security containment.
type RollbackResult struct {
	Variant         store.LearningVariant
	RevokedLiveRuns int
}

// RollbackService performs previous-hash variant rollbacks cleanly for new runs, and invokes
// live-run revocation strictly on security containment events.
type RollbackService struct {
	Store   RollbackStore
	Revoker LiveRunRevoker
}

// Rollback atomically restores previous_sha and records the dispute + promotion audit entry.
func (s *RollbackService) Rollback(ctx context.Context, req RollbackRequest) (RollbackResult, error) {
	if s.Store == nil {
		return RollbackResult{}, errors.New("promote: rollback store is nil")
	}
	if req.Repository == "" || req.ScopeKey == "" || req.DisputeID == "" || req.ActorSubject == "" || req.ReasonCode == "" {
		return RollbackResult{}, errors.New("promote: repository, scopeKey, disputeID, actorSubject, and reasonCode are required")
	}
	v, err := s.Store.RollbackVariant(ctx, req.Repository, req.ScopeKey, store.LearningDispute{
		ID:                 req.DisputeID,
		Repository:         req.Repository,
		Scope:              "adaptation",
		TargetID:           req.ScopeKey,
		Action:             "rollback_adaptation",
		ActorSubject:       req.ActorSubject,
		ReasonCode:         req.ReasonCode,
		SanitizedReason:    req.SanitizedReason,
		ContainmentApplied: "rolled_back_to_previous_sha",
	}, req.ReasonCode)
	if err != nil {
		return RollbackResult{}, fmt.Errorf("rollback variant: %w", err)
	}
	res := RollbackResult{Variant: v}
	// Normal rollbacks affect new runs ONLY; live runs keep their pinned manifest unless a frozen
	// security containment event explicitly requests revocation.
	if req.SecurityContainment && s.Revoker != nil {
		revoked, err := s.Revoker.RevokeRunsForVariant(ctx, req.Repository, v.PreviousSHA, req.ReasonCode)
		if err != nil {
			return res, fmt.Errorf("security containment revoke live runs: %w", err)
		}
		res.RevokedLiveRuns = revoked
	}
	return res, nil
}
