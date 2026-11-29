// SPDX-License-Identifier: Apache-2.0

package journey

import (
	"errors"
	"fmt"
)

// Closed evidence-view purposes (Q31, A4, A8).
const (
	PurposeStructuredMetadata = "structured_metadata"
	PurposeUnresolvedQuestion = "unresolved_question"
	PurposeHoldoutEvaluation  = "holdout_evaluation"
)

// MaxEvidenceSpanEvents bounds how many room events a broader evidence view may ever span.
const MaxEvidenceSpanEvents = 50

// EvidenceViewRequest requests a purpose-limited, sanitized evidence view from maku-learning.
type EvidenceViewRequest struct {
	Repository         string   `json:"repository"`
	EpisodeIDs         []string `json:"episodeIDs"`
	Purpose            string   `json:"purpose"`
	ModelRouteClass    string   `json:"modelRouteClass"` // "public" or "internal"
	UnresolvedQuestion string   `json:"unresolvedQuestion,omitempty"`
	MaxSpanEvents      int      `json:"maxSpanEvents,omitempty"`
}

// Validate checks closed purpose, caller authority, bounded span, and data-class tightening (A4, A8).
func (r EvidenceViewRequest) Validate(callerRole string) error {
	if r.Repository == "" {
		return errors.New("repository is required")
	}
	if len(r.EpisodeIDs) == 0 || len(r.EpisodeIDs) > 20 {
		return errors.New("episodeIDs must contain 1..20 entries")
	}
	if r.ModelRouteClass != DataClassPublic && r.ModelRouteClass != DataClassInternal {
		return fmt.Errorf("modelRouteClass %q must be public or internal", r.ModelRouteClass)
	}
	switch r.Purpose {
	case PurposeStructuredMetadata:
	case PurposeUnresolvedQuestion:
		if r.UnresolvedQuestion == "" {
			return errors.New("unresolvedQuestion is required for broader room evidence views")
		}
		if r.MaxSpanEvents <= 0 || r.MaxSpanEvents > MaxEvidenceSpanEvents {
			return fmt.Errorf("maxSpanEvents must be 1..%d", MaxEvidenceSpanEvents)
		}
	case PurposeHoldoutEvaluation:
		if callerRole != "evaluate" {
			return errors.New("holdout_evaluation purpose is restricted to evaluate role (A8)")
		}
	default:
		return fmt.Errorf("unknown evidence view purpose %q", r.Purpose)
	}
	return nil
}

// TightenDataClass returns the most restrictive data class across classes ("internal" wins over
// "public", spec amendment A4).
func TightenDataClass(classes ...string) string {
	for _, c := range classes {
		if c == DataClassInternal {
			return DataClassInternal
		}
	}
	return DataClassPublic
}

// RoutePermitsEvidence reports whether a model route of routeClass may legally read evidence of
// evidenceClass (A4: internal evidence may NEVER reach a public route).
func RoutePermitsEvidence(routeClass, evidenceClass string) bool {
	if evidenceClass == DataClassInternal {
		return routeClass == DataClassInternal
	}
	return routeClass == DataClassPublic || routeClass == DataClassInternal
}
