// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"context"
	"fmt"
	"time"

	"github.com/Smana/maku/internal/store"
)

// ClaimStore is the consumer-side subset of LearningStore used by Service.
type ClaimStore interface {
	CreateClaim(ctx context.Context, repository string, c store.LearningClaim, reasonCode string) (store.LearningClaim, error)
	GetClaim(ctx context.Context, repository, id string) (store.LearningClaim, error)
	ListClaims(ctx context.Context, repository, status string, limit int) ([]store.LearningClaim, error)
	TransitionClaimStatus(ctx context.Context, repository, id string, expectedVersion int, newStatus, evaluationID, reasonCode string) (store.LearningClaim, error)
	ListClaimHistory(ctx context.Context, repository, claimID string) ([]store.LearningClaimHistory, error)
	AddEdge(ctx context.Context, repository string, e store.LearningEdge) error
	ListEdges(ctx context.Context, repository, nodeID string) ([]store.LearningEdge, error)
}

// EvidenceLink describes one episode cited when creating a quarantined claim.
// Supporting is true ONLY when the episode comes from a writer/maintainer or a deterministic
// system check; non-writer human input may link only as derived_from context (A5).
type EvidenceLink struct {
	EpisodeID         string
	CorrectiveAllowed bool
}

// Service manages typed lessons, evidence graph edges, and optimistic lifecycle transitions.
type Service struct {
	store ClaimStore
	role  store.Role
	now   func() time.Time
}

// NewService constructs a claims Service bound to store and actor role.
func NewService(st ClaimStore, role store.Role, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: st, role: role, now: now}
}

// CreateQuarantined validates d, hashes its canonical content, stores it strictly in quarantined
// status (never active), and links cited episodes according to actor-standing authority (A5).
func (s *Service) CreateQuarantined(ctx context.Context, d Draft, evidence []EvidenceLink, reasonCode string) (store.LearningClaim, error) {
	if err := ValidateDraft(d); err != nil {
		return store.LearningClaim{}, err
	}
	if len(evidence) == 0 {
		return store.LearningClaim{}, fmt.Errorf("claims: at least one cited episode is required")
	}
	now := s.now().UTC()
	c := store.LearningClaim{
		ID:            d.ID,
		Repository:    d.Repository,
		ScopeType:     d.ScopeType,
		OwnerSubject:  d.OwnerSubject,
		DataClass:     d.DataClass,
		Stage:         d.Stage,
		Role:          d.Role,
		Kind:          d.Kind,
		Paths:         sortedUnique(d.Paths),
		Symbols:       sortedUnique(d.Symbols),
		TaskClass:     d.TaskClass,
		Friction:      d.Friction,
		Lesson:        d.Lesson,
		Verification:  d.Verification,
		ContentSHA:    ContentHash(d),
		Status:        StatusQuarantined,
		Version:       1,
		ValidityEpoch: d.ValidityEpoch,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	created, err := s.store.CreateClaim(ctx, d.Repository, c, reasonCode)
	if err != nil {
		return store.LearningClaim{}, fmt.Errorf("create quarantined claim: %w", err)
	}
	for i, ev := range evidence {
		if ev.EpisodeID == "" {
			continue
		}
		edge := store.LearningEdge{
			ID:         fmt.Sprintf("edg_%s_der_%d", created.ID, i),
			Repository: d.Repository,
			FromType:   "claim",
			FromID:     created.ID,
			ToType:     "episode",
			ToID:       ev.EpisodeID,
			Relation:   EdgeDerivedFrom,
			CreatedAt:  now,
		}
		if err := s.store.AddEdge(ctx, d.Repository, edge); err != nil {
			return store.LearningClaim{}, fmt.Errorf("link derived_from edge: %w", err)
		}
		if ev.CorrectiveAllowed {
			sup := store.LearningEdge{
				ID:         fmt.Sprintf("edg_%s_sup_%d", created.ID, i),
				Repository: d.Repository,
				FromType:   "episode",
				FromID:     ev.EpisodeID,
				ToType:     "claim",
				ToID:       created.ID,
				Relation:   EdgeSupports,
				CreatedAt:  now,
			}
			if err := s.store.AddEdge(ctx, d.Repository, sup); err != nil {
				return store.LearningClaim{}, fmt.Errorf("link supports edge: %w", err)
			}
		}
	}
	return created, nil
}

// Transition validates the lifecycle graph and actor authority, then performs an optimistic CAS
// status transition on claimID.
func (s *Service) Transition(ctx context.Context, repository, claimID string, expectedVersion int, newStatus, evaluationID, reasonCode string) (store.LearningClaim, error) {
	cur, err := s.store.GetClaim(ctx, repository, claimID)
	if err != nil {
		return store.LearningClaim{}, fmt.Errorf("get claim for transition: %w", err)
	}
	if cur.Version != expectedVersion {
		return store.LearningClaim{}, store.ErrVersionConflict
	}
	if err := ValidateTransition(cur.Status, newStatus, evaluationID, s.role); err != nil {
		return store.LearningClaim{}, err
	}
	updated, err := s.store.TransitionClaimStatus(ctx, repository, claimID, expectedVersion, newStatus, evaluationID, reasonCode)
	if err != nil {
		return store.LearningClaim{}, fmt.Errorf("transition claim status: %w", err)
	}
	if evaluationID != "" && (newStatus == StatusActive || newStatus == StatusRejected) {
		_ = s.store.AddEdge(ctx, repository, store.LearningEdge{
			ID:           fmt.Sprintf("edg_%s_val_%s", claimID, evaluationID),
			Repository:   repository,
			FromType:     "claim",
			FromID:       claimID,
			ToType:       "evaluation",
			ToID:         evaluationID,
			Relation:     EdgeValidatedBy,
			EvaluationID: evaluationID,
			CreatedAt:    s.now().UTC(),
		})
	}
	return updated, nil
}

// Codify marks an active claim as codified by a durable repository artifact (e.g. check or doc),
// removing it from prompt recall while preserving its full history and linking codified_by.
func (s *Service) Codify(ctx context.Context, repository, claimID string, expectedVersion int, artifactID, evaluationID string) (store.LearningClaim, error) {
	if artifactID == "" {
		return store.LearningClaim{}, fmt.Errorf("claims: artifactID is required to codify")
	}
	updated, err := s.Transition(ctx, repository, claimID, expectedVersion, StatusCodified, evaluationID, "codified_in_repo")
	if err != nil {
		return store.LearningClaim{}, err
	}
	if err := s.store.AddEdge(ctx, repository, store.LearningEdge{
		ID:         fmt.Sprintf("edg_%s_cod_%s", claimID, artifactID),
		Repository: repository,
		FromType:   "claim",
		FromID:     claimID,
		ToType:     "artifact",
		ToID:       artifactID,
		Relation:   EdgeCodifiedBy,
		CreatedAt:  s.now().UTC(),
	}); err != nil {
		return store.LearningClaim{}, fmt.Errorf("link codified_by edge: %w", err)
	}
	return updated, nil
}

// LinkEvidence links a typed edge after enforcing A5 non-writer standing rules: an episode with
// correctiveAllowed == false may never be linked with relation "supports".
func (s *Service) LinkEvidence(ctx context.Context, repository string, edge store.LearningEdge, correctiveAllowed bool) error {
	if err := ValidateEdge(edge); err != nil {
		return err
	}
	if edge.Relation == EdgeSupports && edge.FromType == "episode" && !correctiveAllowed {
		return ErrNonWriterSupportEdge
	}
	return s.store.AddEdge(ctx, repository, edge)
}

// History returns the append-only audit history of claimID.
func (s *Service) History(ctx context.Context, repository, claimID string) ([]store.LearningClaimHistory, error) {
	return s.store.ListClaimHistory(ctx, repository, claimID)
}
