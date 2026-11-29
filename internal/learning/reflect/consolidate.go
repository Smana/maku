// SPDX-License-Identifier: Apache-2.0

package reflect

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/learning/claims"
	"github.com/Smana/maku/internal/store"
)

// Event-driven consolidation triggers (Q13, Task 4). Fixed nightly-everything sweeps do not exist.
const (
	TriggerRelatedCorrection    = "related_correction"
	TriggerThresholdApproaching = "threshold_approaching"
	TriggerContradiction        = "contradiction"
	TriggerQuietHousekeeping    = "quiet_housekeeping"
)

// ValidConsolidationTriggers returns the closed set of event-driven consolidation triggers.
func ValidConsolidationTriggers() []string {
	return []string{
		TriggerRelatedCorrection,
		TriggerThresholdApproaching,
		TriggerContradiction,
		TriggerQuietHousekeeping,
	}
}

// ConsolidationStore is the consumer-side store subset required for evidence-driven consolidation.
// It exposes zero activation or promotion methods.
type ConsolidationStore interface {
	ListClaims(ctx context.Context, repository, status string, limit int) ([]store.LearningClaim, error)
	TransitionClaimStatus(ctx context.Context, repository, id string, expectedVersion int, newStatus, evaluationID, reasonCode string) (store.LearningClaim, error)
	AddEdge(ctx context.Context, repository string, e store.LearningEdge) error
}

// ConsolidationRequest runs one bounded, event-driven consolidation pass for repository.
type ConsolidationRequest struct {
	Repository      string
	Trigger         string
	ContradictEpID  string // set for TriggerContradiction
	TargetClaimID   string // optional narrow target for contradiction or scope check
	NarrowingPaths  []string
}

// ConsolidationResult summarizes the non-activating graph operations performed.
type ConsolidationResult struct {
	Trigger          string
	MergedDuplicates int
	Contradicted     int
	NarrowedScopes   map[string][]string
	MarkedForEval    int
}

// Consolidator performs event-driven duplicate merging, counterevidence linking, and scope
// narrowing strictly without activating any lesson (Q13, Task 4).
type Consolidator struct {
	Store ConsolidationStore
	Now   func() time.Time
}

// Run executes one event-driven consolidation pass; refuses unknown or unscheduled triggers.
func (c *Consolidator) Run(ctx context.Context, req ConsolidationRequest) (ConsolidationResult, error) {
	if !slices.Contains(ValidConsolidationTriggers(), req.Trigger) {
		return ConsolidationResult{}, fmt.Errorf("reflect: unknown consolidation trigger %q", req.Trigger)
	}
	if c.Store == nil {
		return ConsolidationResult{}, errors.New("reflect: consolidator store is nil")
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	res := ConsolidationResult{
		Trigger:        req.Trigger,
		NarrowedScopes: map[string][]string{},
	}

	quarantined, err := c.Store.ListClaims(ctx, req.Repository, claims.StatusQuarantined, 200)
	if err != nil {
		return res, fmt.Errorf("list quarantined claims: %w", err)
	}

	switch req.Trigger {
	case TriggerRelatedCorrection, TriggerQuietHousekeeping:
		// Merge duplicate quarantined claims sharing (kind, role, stage, normalized friction/lesson signature).
		bySig := map[string]store.LearningClaim{}
		for _, cl := range quarantined {
			sig := duplicateSignature(cl)
			if keeper, exists := bySig[sig]; exists {
				if _, err := c.Store.TransitionClaimStatus(ctx, req.Repository, cl.ID, cl.Version, claims.StatusRetired, "", "duplicate_merged"); err != nil {
					return res, err
				}
				if err := c.Store.AddEdge(ctx, req.Repository, store.LearningEdge{
					ID:         fmt.Sprintf("edg_sup_%s_%s", keeper.ID, cl.ID),
					Repository: req.Repository,
					FromType:   "claim",
					FromID:     keeper.ID,
					ToType:     "claim",
					ToID:       cl.ID,
					Relation:   claims.EdgeSupersedes,
					CreatedAt:  now().UTC(),
				}); err != nil {
					return res, err
				}
				res.MergedDuplicates++
			} else {
				bySig[sig] = cl
			}
		}

	case TriggerContradiction:
		if req.TargetClaimID == "" || req.ContradictEpID == "" {
			return res, errors.New("reflect: contradiction trigger requires targetClaimID and contradictEpID")
		}
		if err := c.Store.AddEdge(ctx, req.Repository, store.LearningEdge{
			ID:         fmt.Sprintf("edg_con_%s_%s", req.ContradictEpID, req.TargetClaimID),
			Repository: req.Repository,
			FromType:   "episode",
			FromID:     req.ContradictEpID,
			ToType:     "claim",
			ToID:       req.TargetClaimID,
			Relation:   claims.EdgeContradicts,
			CreatedAt:  now().UTC(),
		}); err != nil {
			return res, err
		}
		res.Contradicted++
		if len(req.NarrowingPaths) > 0 {
			for _, cl := range quarantined {
				if cl.ID == req.TargetClaimID {
					res.NarrowedScopes[cl.ID] = NarrowPaths(cl.Paths, req.NarrowingPaths)
				}
			}
		}

	case TriggerThresholdApproaching:
		// Queue eligible quarantined claims into evaluating; NEVER into active!
		for _, cl := range quarantined {
			if req.TargetClaimID != "" && cl.ID != req.TargetClaimID {
				continue
			}
			if _, err := c.Store.TransitionClaimStatus(ctx, req.Repository, cl.ID, cl.Version, claims.StatusEvaluating, "", "threshold_ready_for_eval"); err != nil {
				return res, err
			}
			res.MarkedForEval++
		}
	}
	return res, nil
}

// NarrowPaths removes contradicted paths from existing paths (or intersects common parent scopes)
// so a lesson only applies where its evidence actually holds.
func NarrowPaths(existing, contradicted []string) []string {
	if len(existing) == 0 {
		return nil
	}
	out := make([]string, 0, len(existing))
	for _, p := range existing {
		skip := false
		for _, bad := range contradicted {
			if p == bad || strings.HasPrefix(bad, strings.TrimSuffix(p, "/")+"/") || path.Dir(p) == bad {
				skip = true
				break
			}
		}
		if !skip {
			out = append(out, p)
		}
	}
	return out
}

func duplicateSignature(c store.LearningClaim) string {
	normLesson := strings.ToLower(strings.Join(strings.Fields(c.Lesson), " "))
	return c.Kind + "|" + c.Role + "|" + c.Stage + "|" + normLesson
}
