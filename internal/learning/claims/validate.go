// SPDX-License-Identifier: Apache-2.0

package claims

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/store"
)

// Validation bounds for claim fields.
const (
	MaxFrictionBytes     = 1024
	MaxLessonBytes       = 2048
	MaxVerificationBytes = 1024
	MaxPaths             = 16
	MaxSymbols           = 16
)

// Closed lifecycle transition errors.
var (
	ErrIllegalTransition    = errors.New("claims: illegal lifecycle transition")
	ErrEvaluationRequired   = errors.New("claims: complete evaluation id is required for activation")
	ErrReviewerNamespace    = errors.New("claims: reviewer rejection may create reviewer_precision only")
	ErrNamespaceRoleClash   = errors.New("claims: lesson kind and role belong to incompatible namespaces")
	ErrNonWriterSupportEdge = errors.New("claims: non-writer episode may link as derived_from context only, never supports")
)

// ValidateDraft checks all closed vocabularies, scope invariants, byte limits, and namespace rules.
func ValidateDraft(d Draft) error {
	if strings.TrimSpace(d.ID) == "" || len(d.ID) > 128 {
		return errors.New("claims: id is required (<= 128 chars)")
	}
	if strings.TrimSpace(d.Repository) == "" {
		return errors.New("claims: repository is required")
	}
	if !slices.Contains(AllKinds(), d.Kind) {
		return fmt.Errorf("claims: unknown kind %q", d.Kind)
	}
	if d.DataClass != "public" && d.DataClass != "internal" {
		return fmt.Errorf("claims: invalid dataClass %q", d.DataClass)
	}
	if !slices.Contains([]string{ScopeRepository, ScopeFederated, ScopePersonal}, d.ScopeType) {
		return fmt.Errorf("claims: invalid scopeType %q", d.ScopeType)
	}
	if d.ScopeType == ScopePersonal {
		if strings.TrimSpace(d.OwnerSubject) == "" {
			return errors.New("claims: personal scope requires ownerSubject")
		}
		if d.Kind != KindPersonalPreference {
			return fmt.Errorf("claims: personal scope permits %s only, not %s", KindPersonalPreference, d.Kind)
		}
	} else {
		if d.OwnerSubject != "" {
			return errors.New("claims: non-personal scope forbids ownerSubject")
		}
		if d.Kind == KindPersonalPreference {
			return errors.New("claims: personal_preference requires scopeType=personal")
		}
	}
	if !slices.Contains(validStages, d.Stage) {
		return fmt.Errorf("claims: invalid stage %q", d.Stage)
	}
	if !slices.Contains(validRoles, d.Role) {
		return fmt.Errorf("claims: invalid role %q", d.Role)
	}
	// Namespace separation: reviewer_precision belongs to reviewer only; implementer_prevention
	// never targets reviewer; a rejected reviewer finding can only become reviewer_precision.
	if d.Kind == KindReviewerPrecision && d.Role != "reviewer" {
		return fmt.Errorf("%w: reviewer_precision requires role reviewer, got %q", ErrNamespaceRoleClash, d.Role)
	}
	if d.Kind == KindImplementerPrevention && d.Role == "reviewer" {
		return fmt.Errorf("%w: implementer_prevention cannot target reviewer", ErrNamespaceRoleClash)
	}
	if isReviewerRejectionEvent(d.SourceEventType) && d.Kind != KindReviewerPrecision {
		return fmt.Errorf("%w: event %q produced %q", ErrReviewerNamespace, d.SourceEventType, d.Kind)
	}
	if len(d.Paths) > MaxPaths {
		return fmt.Errorf("claims: paths count %d exceeds %d", len(d.Paths), MaxPaths)
	}
	if len(d.Symbols) > MaxSymbols {
		return fmt.Errorf("claims: symbols count %d exceeds %d", len(d.Symbols), MaxSymbols)
	}
	if f := strings.TrimSpace(d.Friction); f == "" || len(f) > MaxFrictionBytes {
		return fmt.Errorf("claims: friction must be 1..%d bytes", MaxFrictionBytes)
	}
	if l := strings.TrimSpace(d.Lesson); l == "" || len(l) > MaxLessonBytes {
		return fmt.Errorf("claims: lesson must be 1..%d bytes", MaxLessonBytes)
	}
	if len(d.Verification) > MaxVerificationBytes {
		return fmt.Errorf("claims: verification exceeds %d bytes", MaxVerificationBytes)
	}
	return nil
}

func isReviewerRejectionEvent(eventType string) bool {
	return eventType == "reviewer_finding_rejected" || eventType == "review_false_positive" || eventType == "reviewer_rejected"
}

// ValidateEdge verifies closed relation and node types.
func ValidateEdge(e store.LearningEdge) error {
	if strings.TrimSpace(e.ID) == "" {
		return errors.New("claims: edge id is required")
	}
	if strings.TrimSpace(e.Repository) == "" {
		return errors.New("claims: edge repository is required")
	}
	if !slices.Contains(validNodeTypes, e.FromType) || strings.TrimSpace(e.FromID) == "" {
		return fmt.Errorf("claims: invalid edge from (%q, %q)", e.FromType, e.FromID)
	}
	if !slices.Contains(validNodeTypes, e.ToType) || strings.TrimSpace(e.ToID) == "" {
		return fmt.Errorf("claims: invalid edge to (%q, %q)", e.ToType, e.ToID)
	}
	if !slices.Contains(AllEdgeRelations(), e.Relation) {
		return fmt.Errorf("claims: unknown edge relation %q", e.Relation)
	}
	return nil
}

// legalTransitions defines the exact allowed lifecycle state graph.
var legalTransitions = map[string][]string{
	StatusQuarantined: {StatusEvaluating, StatusRejected, StatusRetired},
	StatusEvaluating:  {StatusActive, StatusRejected, StatusQuarantined, StatusSuspended},
	StatusActive:      {StatusDisputed, StatusSuspended, StatusCodified, StatusDormant, StatusRetired},
	StatusDisputed:    {StatusActive, StatusSuspended, StatusEvaluating, StatusRetired},
	StatusSuspended:   {StatusActive, StatusEvaluating, StatusDormant, StatusRetired},
	StatusDormant:     {StatusEvaluating, StatusRetired},
	StatusRejected:    {StatusRetired},
	StatusCodified:    {StatusRetired},
	StatusRetired:     nil,
}

// ValidateTransition checks whether transitioning from -> to is permitted with evaluationID and
// actorRole. Direct reflection-driven activation (quarantined -> active, or reflect -> active)
// is always refused.
func ValidateTransition(from, to, evaluationID string, actorRole store.Role) error {
	allowed, ok := legalTransitions[from]
	if !ok || !slices.Contains(allowed, to) {
		return fmt.Errorf("%w: %s -> %s", ErrIllegalTransition, from, to)
	}
	if to == StatusActive {
		if actorRole == store.RoleLearningReflect {
			return fmt.Errorf("%w: reflection cannot activate claims", ErrIllegalTransition)
		}
		if from == StatusEvaluating && strings.TrimSpace(evaluationID) == "" {
			return ErrEvaluationRequired
		}
	}
	if to == StatusCodified && actorRole == store.RoleLearningReflect {
		return fmt.Errorf("%w: reflection cannot codify claims", ErrIllegalTransition)
	}
	return nil
}
