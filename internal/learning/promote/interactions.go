// SPDX-License-Identifier: Apache-2.0

package promote

import (
	"errors"
	"fmt"
	"slices"
)

// Closed interaction/bundle errors (PR 8 Task 8).
var (
	ErrInteractingSeparatePromotion = errors.New("promote: interacting candidates must share one bundle evaluation and rollback")
	ErrLiveScopeVariableConflict    = errors.New("promote: scope already has an active independent live variable")
)

// OfflineCandidate describes one candidate evaluated in parallel offline alongside others.
type OfflineCandidate struct {
	ID           string
	ScopeKey     string
	BundleID     string
	TouchedPaths []string
	Role         string
	Stage        string
	EvaluationID string
	PassedAlone  bool
}

// InteractionBundle binds dependent/interacting candidates into one atomic evaluation and rollback unit.
type InteractionBundle struct {
	BundleID     string
	ScopeKey     string
	MemberIDs    []string
	EvaluationID string
}

// CandidatesInteract reports whether a and b overlap on scope/stage/role or touched paths.
func CandidatesInteract(a, b OfflineCandidate) bool {
	if a.ScopeKey != b.ScopeKey {
		return false
	}
	if a.Role == b.Role && a.Stage == b.Stage {
		return true
	}
	for _, p := range a.TouchedPaths {
		if slices.Contains(b.TouchedPaths, p) {
			return true
		}
	}
	return false
}

// AdmitLivePromotion enforces:
//   - parallel offline candidates are allowed,
//   - at most ONE independent live variable per scope at a time,
//   - independently successful interacting variants CANNOT be promoted separately: they must share
//     one BundleID and one combined EvaluationID (and therefore one atomic rollback).
func AdmitLivePromotion(candidate OfflineCandidate, activeLive []OfflineCandidate) error {
	for _, live := range activeLive {
		if live.ScopeKey != candidate.ScopeKey || live.ID == candidate.ID {
			continue
		}
		if CandidatesInteract(candidate, live) {
			if candidate.BundleID == "" || candidate.BundleID != live.BundleID || candidate.EvaluationID != live.EvaluationID {
				return fmt.Errorf("%w: %s interacts with %s (bundle=%q vs %q)",
					ErrInteractingSeparatePromotion, candidate.ID, live.ID, candidate.BundleID, live.BundleID)
			}
			continue
		}
		// Distinct independent live variable in the same scope is refused until the active one settles.
		return fmt.Errorf("%w: scope %s already runs %s", ErrLiveScopeVariableConflict, candidate.ScopeKey, live.ID)
	}
	return nil
}

// GroupInteractionBundle creates a single InteractionBundle for dependent candidates so they share
// one evaluation and rollback unit.
func GroupInteractionBundle(bundleID, scopeKey, evaluationID string, members []OfflineCandidate) (InteractionBundle, error) {
	if bundleID == "" || scopeKey == "" || evaluationID == "" || len(members) == 0 {
		return InteractionBundle{}, errors.New("promote: bundleID, scopeKey, evaluationID, and members are required")
	}
	ids := make([]string, 0, len(members))
	for _, m := range members {
		if m.ScopeKey != scopeKey {
			return InteractionBundle{}, fmt.Errorf("promote: member %s scope %q differs from bundle scope %q", m.ID, m.ScopeKey, scopeKey)
		}
		ids = append(ids, m.ID)
	}
	slices.Sort(ids)
	return InteractionBundle{
		BundleID:     bundleID,
		ScopeKey:     scopeKey,
		MemberIDs:    ids,
		EvaluationID: evaluationID,
	}, nil
}
