// SPDX-License-Identifier: Apache-2.0

package recall

import (
	"cmp"
	"encoding/json"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/learning/journey"
	"github.com/Smana/maku/internal/store"
)

// Compile deterministically selects active, eligible lessons into a bounded immutable Manifest.
// Rules enforced:
//   - Only status == "active" with non-expired, non-tombstoned, matching validity epoch enters.
//   - Directional data-class filter (A4): internal lessons never enter a public run.
//   - Role namespace isolation: reviewer_precision never enters implementer recall and vice versa.
//   - Narrowest scope precedence (Q24): repository > federated; personal applies only to owner & presentation.
//   - without_recall returns zero entries while preserving StableVariantSHA (Q22).
//   - Bounded to MaxManifestEntries (20) and MaxManifestBytes (64 KiB).
func Compile(in CompileInput, claims []store.LearningClaim) CompileResult {
	variant := in.StableVariantSHA
	if variant == "" {
		variant = BuiltInBaselineSHA
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	m := Manifest{
		SchemaVersion:       SchemaVersion,
		Repository:          in.Repository,
		DataClass:           in.DataClass,
		StableVariantSHA:    variant,
		ExperimentPolicySHA: in.ExperimentPolicySHA,
		ValidityEpoch:       in.ValidityEpoch,
		WithoutRecall:       in.WithoutRecall,
		Entries:             []ManifestEntry{},
	}

	if in.WithoutRecall {
		m.AbstentionReason = AbstainWithoutRecall
		m.RecallSnapshotSHA = SnapshotDigest(m)
		return CompileResult{Manifest: m, Outcome: "without_recall"}
	}

	// Collect active eligible claims, applying hard filters before ranking.
	type scored struct {
		claim store.LearningClaim
		score float64
	}
	var eligible []scored
	for _, c := range claims {
		if !claimEligible(in, c, now) {
			continue
		}
		sc := scoreClaim(in, c)
		eligible = append(eligible, scored{claim: c, score: sc})
	}

	if len(eligible) == 0 {
		m.AbstentionReason = AbstainNoEligibleClaims
		m.RecallSnapshotSHA = SnapshotDigest(m)
		return CompileResult{
			Manifest:       m,
			CandidatesSeen: len(claims),
			Outcome:        "abstained",
		}
	}

	// Scope conflict suppression (Q24): if a repository claim covers the same (stage, kind, taskClass),
	// suppress broader federated claims in that slot so narrowest scope wins deterministically.
	repoSlots := map[string]bool{}
	for _, e := range eligible {
		if e.claim.ScopeType == "repository" {
			repoSlots[slotKey(e.claim)] = true
		}
	}
	var kept []scored
	suppressed := 0
	for _, e := range eligible {
		if e.claim.ScopeType == "federated" && repoSlots[slotKey(e.claim)] {
			suppressed++
			continue
		}
		kept = append(kept, e)
	}

	// Deterministic sort: scope priority (repository > personal > federated), score DESC, ID ASC.
	slices.SortFunc(kept, func(a, b scored) int {
		if p := cmp.Compare(scopePriority(a.claim.ScopeType), scopePriority(b.claim.ScopeType)); p != 0 {
			return p
		}
		if a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.claim.ID, b.claim.ID)
	})

	for _, s := range kept {
		if len(m.Entries) >= MaxManifestEntries {
			break
		}
		entry := ManifestEntry{
			LessonID:   s.claim.ID,
			Version:    s.claim.Version,
			ScopeType:  s.claim.ScopeType,
			Kind:       s.claim.Kind,
			Role:       s.claim.Role,
			Stages:     []string{s.claim.Stage},
			Paths:      slices.Clone(s.claim.Paths),
			Symbols:    slices.Clone(s.claim.Symbols),
			TaskClass:  s.claim.TaskClass,
			ContentSHA: s.claim.ContentSHA,
			Score:      s.score,
		}
		candidate := m
		candidate.Entries = append(slices.Clone(m.Entries), entry)
		if b, err := json.Marshal(candidate); err == nil && len(b) > MaxManifestBytes {
			break
		}
		m.Entries = append(m.Entries, entry)
	}

	outcome := "applied"
	if len(m.Entries) == 0 {
		m.AbstentionReason = AbstainNoEligibleClaims
		outcome = "abstained"
	}
	m.RecallSnapshotSHA = SnapshotDigest(m)
	return CompileResult{
		Manifest:        m,
		CandidatesSeen:  len(claims),
		SuppressedCount: suppressed,
		Outcome:         outcome,
	}
}

func claimEligible(in CompileInput, c store.LearningClaim, now time.Time) bool {
	// Hard lifecycle gate: ONLY active claims enter a production snapshot.
	if c.Status != "active" || c.TombstonedAt != nil {
		return false
	}
	if c.ExpiresAt != nil && !c.ExpiresAt.After(now) {
		return false
	}
	// Repository boundary (federated claims must already be locally activated on in.Repository).
	if c.Repository != in.Repository {
		return false
	}
	// Personal memory isolation (Q23): strictly owner-only and presentation kind only.
	if c.ScopeType == "personal" {
		if in.OwnerSubject == "" || c.OwnerSubject != in.OwnerSubject || c.Kind != "personal_preference" {
			return false
		}
	}
	// Directional data-class gate (A4): internal lessons never enter public runs.
	if !journey.RoutePermitsEvidence(in.DataClass, c.DataClass) {
		return false
	}
	// Validity epoch compatibility (Q35): when both specify an epoch, they must match.
	if in.ValidityEpoch != "" && c.ValidityEpoch != "" && c.ValidityEpoch != in.ValidityEpoch {
		return false
	}
	// Role & namespace isolation (implementer_prevention vs reviewer_precision never cross).
	if in.Role != "" && c.Role != "" && c.Role != "all" && c.Role != in.Role {
		return false
	}
	if in.Role == "implementer" && c.Kind == "reviewer_precision" {
		return false
	}
	if in.Role == "reviewer" && c.Kind == "implementer_prevention" {
		return false
	}
	// Task class filter when both specified.
	if in.TaskClass != "" && c.TaskClass != "" && c.TaskClass != in.TaskClass {
		return false
	}
	// Exact path filter when both the claim specifies paths and the run already knows paths.
	if len(c.Paths) > 0 && len(in.Paths) > 0 && !anyPathMatches(c.Paths, in.Paths) {
		return false
	}
	return true
}

func scoreClaim(in CompileInput, c store.LearningClaim) float64 {
	score := 1.0
	if c.TaskClass != "" && c.TaskClass == in.TaskClass {
		score += 2.0
	}
	if len(c.Paths) > 0 && anyPathMatches(c.Paths, in.Paths) {
		score += 3.0
	}
	for _, sym := range c.Symbols {
		if slices.Contains(in.Symbols, sym) {
			score += 2.0
			break
		}
	}
	return score
}

func scopePriority(scopeType string) int {
	switch scopeType {
	case "repository":
		return 0
	case "personal":
		return 1
	default:
		return 2
	}
}

func slotKey(c store.LearningClaim) string {
	return c.Stage + "|" + c.Kind + "|" + c.TaskClass
}

func anyPathMatches(patterns, files []string) bool {
	for _, f := range files {
		clean := path.Clean(strings.TrimPrefix(f, "./"))
		for _, pat := range patterns {
			if matchPathPattern(pat, clean) {
				return true
			}
		}
	}
	return false
}

func matchPathPattern(pattern, target string) bool {
	p := path.Clean(strings.TrimPrefix(pattern, "./"))
	if p == target {
		return true
	}
	if ok, err := path.Match(p, target); err == nil && ok {
		return true
	}
	if strings.HasSuffix(p, "/**") {
		pref := strings.TrimSuffix(p, "/**")
		return target == pref || strings.HasPrefix(target, pref+"/")
	}
	return false
}
