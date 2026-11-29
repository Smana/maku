// SPDX-License-Identifier: Apache-2.0

package recall

import (
	"slices"
	"strings"

	"github.com/Smana/maku/internal/store"
)

// ResolveInput queries hints for a specific stage strictly within a pinned Manifest.
type ResolveInput struct {
	Manifest          Manifest
	Stage             string
	ChangedPaths      []string
	WithheldLessonIDs map[string]bool // stopped, disputed, suspended, or forgotten since compile (A11)
}

// ResolveStage filters a pinned Manifest for stage and changedPaths, withholding any lesson
// stopped/disputed/suspended/forgotten after compile (A11) and verifying exact contentSHA against
// claimsByID. Nothing outside m.Entries can ever be added.
func ResolveStage(in ResolveInput, claimsByID map[string]store.LearningClaim) []StageHint {
	if in.Manifest.WithoutRecall || len(in.Manifest.Entries) == 0 {
		return nil
	}
	var out []StageHint
	totalBytes := 0
	for _, e := range in.Manifest.Entries {
		if len(out) >= MaxStageHints {
			break
		}
		if in.WithheldLessonIDs[e.LessonID] {
			continue
		}
		if in.Stage != "" && !slices.Contains(e.Stages, in.Stage) {
			continue
		}
		// Actual changed paths can narrow, never broaden, the compiled entries.
		if len(in.ChangedPaths) > 0 && len(e.Paths) > 0 && !anyPathMatches(e.Paths, in.ChangedPaths) {
			continue
		}
		claim, ok := claimsByID[e.LessonID]
		if !ok {
			continue
		}
		// Live stop check + contentSHA exact pin (A11).
		if claim.Status != "active" || claim.TombstonedAt != nil {
			continue
		}
		if e.ContentSHA != "" && claim.ContentSHA != e.ContentSHA {
			continue
		}
		h := StageHint{
			LessonID:     e.LessonID,
			Version:      e.Version,
			ScopeType:    e.ScopeType,
			Kind:         e.Kind,
			ContentSHA:   e.ContentSHA,
			Lesson:       claim.Lesson,
			Verification: claim.Verification,
		}
		sz := len(h.Lesson) + len(h.Verification) + len(h.LessonID) + 64
		if totalBytes+sz > MaxStageBlockBytes {
			break
		}
		totalBytes += sz
		out = append(out, h)
	}
	return out
}

// SearchSnapshot searches strictly inside a pinned Manifest's active non-withheld entries by
// case-insensitive substring match over lesson/verification/paths.
func SearchSnapshot(m Manifest, query string, limit int, withheld map[string]bool, claimsByID map[string]store.LearningClaim) []StageHint {
	if m.WithoutRecall || len(m.Entries) == 0 {
		return nil
	}
	if limit <= 0 || limit > MaxStageHints {
		limit = MaxStageHints
	}
	q := strings.ToLower(strings.TrimSpace(query))
	var out []StageHint
	for _, e := range m.Entries {
		if len(out) >= limit {
			break
		}
		if withheld[e.LessonID] {
			continue
		}
		claim, ok := claimsByID[e.LessonID]
		if !ok || claim.Status != "active" || claim.TombstonedAt != nil {
			continue
		}
		if e.ContentSHA != "" && claim.ContentSHA != e.ContentSHA {
			continue
		}
		if q != "" {
			hay := strings.ToLower(claim.Lesson + " " + claim.Verification + " " + claim.Friction + " " + strings.Join(claim.Paths, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, StageHint{
			LessonID:     e.LessonID,
			Version:      e.Version,
			ScopeType:    e.ScopeType,
			Kind:         e.Kind,
			ContentSHA:   e.ContentSHA,
			Lesson:       claim.Lesson,
			Verification: claim.Verification,
		})
	}
	return out
}
