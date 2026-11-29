// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Smana/maku/internal/store"
)

// Closed dispute severities and human escape-hatch actions (Q30, Q34, Task 4).
const (
	SeverityDeterministic = "deterministic"
	SeveritySecurity      = "security"
	SeverityAmbiguous     = "ambiguous"

	ActionNotRelevantHere = "not_relevant_here"
	ActionStopLesson      = "stop_lesson"
	ActionUndoDispute     = "undo_dispute"
)

// DisputeStore is the consumer-side store subset required by DisputeService.
type DisputeStore interface {
	GetClaim(ctx context.Context, repository, id string) (store.LearningClaim, error)
	TransitionClaimStatus(ctx context.Context, repository, id string, expectedVersion int, newStatus, evaluationID, reasonCode string) (store.LearningClaim, error)
	AddEdge(ctx context.Context, repository string, e store.LearningEdge) error
	InsertDispute(ctx context.Context, repository string, d store.LearningDispute) error
	ListDisputes(ctx context.Context, repository string) ([]store.LearningDispute, error)
}

// DisputeInput represents one scoped human or deterministic dispute against a lesson.
type DisputeInput struct {
	DisputeID       string
	Repository      string
	ClaimID         string
	Action          string // ActionStopLesson or ActionNotRelevantHere
	Severity        string // SeverityDeterministic, SeveritySecurity, or SeverityAmbiguous
	Scope           string // "run", "path", "lesson", "repository"
	ActorSubject    string
	CounterEpID     string // optional counterexample episode ID
	ReasonCode      string
	SanitizedReason string
}

// DisputeOutcome reports immediate containment applied and whether bounded re-evaluation is queued.
type DisputeOutcome struct {
	Claim              store.LearningClaim
	Dispute            store.LearningDispute
	ContainmentApplied string
	ScheduleReeval     bool
}

// DisputeService handles severity-dependent disputes, narrowest-scope exclusions, and history-preserving undo.
type DisputeService struct {
	store DisputeStore
	now   func() time.Time
}

// NewDisputeService builds a DisputeService.
func NewDisputeService(st DisputeStore, now func() time.Time) *DisputeService {
	if now == nil {
		now = time.Now
	}
	return &DisputeService{store: st, now: now}
}

// File applies immediate containment based on action and severity before optional reason processing:
//   - deterministic / security counterexample -> suspends the active claim immediately.
//   - ambiguous mismatch / stop_lesson -> disputes the claim and schedules bounded re-evaluation.
//   - not_relevant_here -> records a narrowest-scope ("run" or "path") exclusion without globally
//     retiring an unrelated active lesson.
func (d *DisputeService) File(ctx context.Context, in DisputeInput) (DisputeOutcome, error) {
	if in.DisputeID == "" || in.Repository == "" || in.ClaimID == "" || in.ActorSubject == "" {
		return DisputeOutcome{}, errors.New("claims: disputeID, repository, claimID, and actorSubject are required")
	}
	cur, err := d.store.GetClaim(ctx, in.Repository, in.ClaimID)
	if err != nil {
		return DisputeOutcome{}, err
	}
	now := d.now().UTC()
	out := DisputeOutcome{Claim: cur}

	switch in.Action {
	case ActionNotRelevantHere:
		scope := in.Scope
		if scope != "run" && scope != "path" {
			scope = "run"
		}
		out.ContainmentApplied = "excluded_narrow_scope:" + scope
		disp := store.LearningDispute{
			ID:                 in.DisputeID,
			Repository:         in.Repository,
			Scope:              scope,
			TargetID:           cur.ID,
			Action:             ActionNotRelevantHere,
			ActorSubject:       in.ActorSubject,
			ReasonCode:         in.ReasonCode,
			SanitizedReason:    in.SanitizedReason,
			ContainmentApplied: out.ContainmentApplied,
			CreatedAt:          now,
		}
		if err := d.store.InsertDispute(ctx, in.Repository, disp); err != nil {
			return DisputeOutcome{}, err
		}
		out.Dispute = disp
		return out, nil

	case ActionStopLesson:
		targetStatus := StatusDisputed
		containment := "disputed"
		scheduleReeval := true
		if in.Severity == SeverityDeterministic || in.Severity == SeveritySecurity {
			targetStatus = StatusSuspended
			containment = "suspended_immediate"
			scheduleReeval = false
		}
		updated, err := d.store.TransitionClaimStatus(ctx, in.Repository, cur.ID, cur.Version, targetStatus, "", "dispute_"+in.Severity)
		if err != nil {
			return DisputeOutcome{}, err
		}
		if in.CounterEpID != "" {
			_ = d.store.AddEdge(ctx, in.Repository, store.LearningEdge{
				ID:         fmt.Sprintf("edg_con_%s_%s", in.CounterEpID, cur.ID),
				Repository: in.Repository,
				FromType:   "episode",
				FromID:     in.CounterEpID,
				ToType:     "claim",
				ToID:       cur.ID,
				Relation:   EdgeContradicts,
				CreatedAt:  now,
			})
		}
		disp := store.LearningDispute{
			ID:                 in.DisputeID,
			Repository:         in.Repository,
			Scope:              "lesson",
			TargetID:           cur.ID,
			Action:             ActionStopLesson,
			ActorSubject:       in.ActorSubject,
			ReasonCode:         in.ReasonCode,
			SanitizedReason:    in.SanitizedReason,
			ContainmentApplied: containment,
			CreatedAt:          now,
		}
		if err := d.store.InsertDispute(ctx, in.Repository, disp); err != nil {
			return DisputeOutcome{}, err
		}
		out.Claim = updated
		out.Dispute = disp
		out.ContainmentApplied = containment
		out.ScheduleReeval = scheduleReeval
		return out, nil

	default:
		return DisputeOutcome{}, fmt.Errorf("claims: unknown dispute action %q", in.Action)
	}
}

// Undo restores a disputed or suspended claim back to active while appending an undo_dispute
// record and preserving all prior claim history and dispute rows (Task 4 step 2).
func (d *DisputeService) Undo(ctx context.Context, repository, claimID, undoDisputeID, originalDisputeID, actorSubject string) (store.LearningClaim, error) {
	if undoDisputeID == "" || originalDisputeID == "" || actorSubject == "" {
		return store.LearningClaim{}, errors.New("claims: undoDisputeID, originalDisputeID, and actorSubject are required")
	}
	cur, err := d.store.GetClaim(ctx, repository, claimID)
	if err != nil {
		return store.LearningClaim{}, err
	}
	if cur.Status != StatusDisputed && cur.Status != StatusSuspended {
		return store.LearningClaim{}, fmt.Errorf("%w: cannot undo dispute on %s claim", ErrIllegalTransition, cur.Status)
	}
	restored, err := d.store.TransitionClaimStatus(ctx, repository, cur.ID, cur.Version, StatusActive, "", "undo_dispute")
	if err != nil {
		return store.LearningClaim{}, err
	}
	if err := d.store.InsertDispute(ctx, repository, store.LearningDispute{
		ID:                 undoDisputeID,
		Repository:         repository,
		Scope:              "lesson",
		TargetID:           cur.ID,
		Action:             ActionUndoDispute,
		ActorSubject:       actorSubject,
		ReasonCode:         "undo_dispute",
		ContainmentApplied: "restored_active",
		UndoneDisputeID:    originalDisputeID,
		CreatedAt:          d.now().UTC(),
	}); err != nil {
		return store.LearningClaim{}, err
	}
	return restored, nil
}
