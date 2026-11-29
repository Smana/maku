// SPDX-License-Identifier: Apache-2.0

// Package claims defines typed learning lessons, closed evidence graph relations, lifecycle
// transition rules, scope-aware disputes, validity-epoch suspension, and retention marking.
package claims

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
)

// Closed lesson kinds (Evaluation Plan Task 1, design.md Q7/Q11).
const (
	KindImplementerPrevention = "implementer_prevention"
	KindReviewerPrecision     = "reviewer_precision"
	KindVerificationGap       = "verification_gap"
	KindIntakeGap             = "intake_gap"
	KindHandoffGap            = "handoff_gap"
	KindWorkflowFriction      = "workflow_friction"
	KindHarnessDefect         = "harness_defect"
	KindPersonalPreference    = "personal_preference"
)

// AllKinds lists the closed set of lesson kinds.
func AllKinds() []string {
	return []string{
		KindImplementerPrevention,
		KindReviewerPrecision,
		KindVerificationGap,
		KindIntakeGap,
		KindHandoffGap,
		KindWorkflowFriction,
		KindHarnessDefect,
		KindPersonalPreference,
	}
}

// Closed evidence graph edge relations (exhaustive).
const (
	EdgeDerivedFrom = "derived_from"
	EdgeSupports    = "supports"
	EdgeContradicts = "contradicts"
	EdgeValidatedBy = "validated_by"
	EdgeAppliedIn   = "applied_in"
	EdgeSupersedes  = "supersedes"
	EdgeCodifiedBy  = "codified_by"
)

// AllEdgeRelations lists the exhaustive set of edge relations.
func AllEdgeRelations() []string {
	return []string{
		EdgeDerivedFrom,
		EdgeSupports,
		EdgeContradicts,
		EdgeValidatedBy,
		EdgeAppliedIn,
		EdgeSupersedes,
		EdgeCodifiedBy,
	}
}

// Closed claim lifecycle statuses.
const (
	StatusQuarantined = "quarantined"
	StatusEvaluating  = "evaluating"
	StatusActive      = "active"
	StatusDisputed    = "disputed"
	StatusSuspended   = "suspended"
	StatusCodified    = "codified"
	StatusRejected    = "rejected"
	StatusDormant     = "dormant"
	StatusRetired     = "retired"
)

// Closed claim scope types.
const (
	ScopeRepository = "repository"
	ScopeFederated  = "federated"
	ScopePersonal   = "personal"
)

// Closed stages a lesson may apply to.
var validStages = []string{"scope", "implement", "verify", "review", "handoff"}

// Closed run roles a lesson may target.
var validRoles = []string{"implementer", "reviewer", "tester", "scoper"}

// Closed graph node types.
var validNodeTypes = []string{"claim", "episode", "evaluation", "adaptation", "run", "dispute", "artifact"}

// Closed retrieval namespaces ensuring reviewer precision and implementer prevention can never
// be accidentally joined (Task 1 step 3, Q11).
const (
	NamespaceImplementer = "implementer"
	NamespaceReviewer    = "reviewer"
	NamespacePersonal    = "personal"
	NamespaceWorkflow    = "workflow"
)

// NamespaceForKind returns the isolated retrieval namespace for kind.
func NamespaceForKind(kind string) string {
	switch kind {
	case KindReviewerPrecision:
		return NamespaceReviewer
	case KindPersonalPreference:
		return NamespacePersonal
	case KindImplementerPrevention, KindVerificationGap:
		return NamespaceImplementer
	default:
		return NamespaceWorkflow
	}
}

// Draft is the structured lesson content before persistence or content-hashing.
type Draft struct {
	ID            string   `json:"id"`
	Repository    string   `json:"repository"`
	ScopeType     string   `json:"scopeType"`
	OwnerSubject  string   `json:"ownerSubject,omitempty"`
	DataClass     string   `json:"dataClass"`
	Stage         string   `json:"stage"`
	Role          string   `json:"role"`
	Kind          string   `json:"kind"`
	Paths         []string `json:"paths,omitempty"`
	Symbols       []string `json:"symbols,omitempty"`
	TaskClass     string   `json:"taskClass,omitempty"`
	Friction      string   `json:"friction"`
	Lesson        string   `json:"lesson"`
	Verification  string   `json:"verification,omitempty"`
	ValidityEpoch string   `json:"validityEpoch,omitempty"`
	// SourceEventType is the originating journey event type (used to enforce reviewer-rejection isolation).
	SourceEventType string `json:"sourceEventType,omitempty"`
}

// ContentHash computes the canonical SHA-256 hex digest of a lesson's semantic fields so
// path/symbol ordering or whitespace variations cannot produce inconsistent hashes.
func ContentHash(d Draft) string {
	paths := sortedUnique(d.Paths)
	symbols := sortedUnique(d.Symbols)
	canonical := struct {
		Repository   string   `json:"repository"`
		ScopeType    string   `json:"scopeType"`
		OwnerSubject string   `json:"ownerSubject,omitempty"`
		DataClass    string   `json:"dataClass"`
		Stage        string   `json:"stage"`
		Role         string   `json:"role"`
		Kind         string   `json:"kind"`
		Paths        []string `json:"paths,omitempty"`
		Symbols      []string `json:"symbols,omitempty"`
		TaskClass    string   `json:"taskClass,omitempty"`
		Friction     string   `json:"friction"`
		Lesson       string   `json:"lesson"`
		Verification string   `json:"verification,omitempty"`
	}{
		Repository:   strings.TrimSpace(d.Repository),
		ScopeType:    strings.TrimSpace(d.ScopeType),
		OwnerSubject: strings.TrimSpace(d.OwnerSubject),
		DataClass:    strings.TrimSpace(d.DataClass),
		Stage:        strings.TrimSpace(d.Stage),
		Role:         strings.TrimSpace(d.Role),
		Kind:         strings.TrimSpace(d.Kind),
		Paths:        paths,
		Symbols:      symbols,
		TaskClass:    strings.TrimSpace(d.TaskClass),
		Friction:     strings.TrimSpace(d.Friction),
		Lesson:       strings.TrimSpace(d.Lesson),
		Verification: strings.TrimSpace(d.Verification),
	}
	b, err := json.Marshal(canonical)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func sortedUnique(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil
	}
	slices.Sort(out)
	return slices.Compact(out)
}
