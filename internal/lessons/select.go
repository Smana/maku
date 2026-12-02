// SPDX-License-Identifier: Apache-2.0

package lessons

import (
	"cmp"
	"slices"
	"time"
)

// Candidate is an active lesson eligible for recall selection.
type Candidate struct {
	Number    int
	Version   int
	Text      string
	Class     string
	Paths     []string
	DataClass string
	UpdatedAt time.Time
}

// RunContext describes the run requesting lesson recall.
type RunContext struct {
	DataClass string
	Class     string
}

// Select filters, ranks, and caps lesson candidates for run.
// Internal lessons are excluded from non-internal runs, and class-scoped lessons
// must match run.Class. Class-specific lessons rank ahead of general lessons,
// then newest UpdatedAt first (with Number descending as a deterministic tie-breaker).
// At most MaxRecallLessons lessons and MaxRecallBytes bytes of Text are chosen;
// oversized candidates are skipped whole while smaller subsequent ones may still fit.
func Select(c []Candidate, run RunContext) (chosen []Candidate, omitted int) {
	eligible := make([]Candidate, 0, len(c))
	for _, cand := range c {
		if cand.DataClass == "internal" && run.DataClass != "internal" {
			continue
		}
		if cand.Class != "" && cand.Class != run.Class {
			continue
		}
		eligible = append(eligible, cand)
	}

	slices.SortStableFunc(eligible, func(a, b Candidate) int {
		aClass := a.Class != ""
		bClass := b.Class != ""
		if aClass != bClass {
			if aClass {
				return -1
			}
			return 1
		}
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			if a.UpdatedAt.After(b.UpdatedAt) {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.Number, a.Number)
	})

	usedBytes := 0
	for _, cand := range eligible {
		if len(chosen) >= MaxRecallLessons {
			omitted++
			continue
		}
		if usedBytes+len(cand.Text) > MaxRecallBytes {
			omitted++
			continue
		}
		chosen = append(chosen, cand)
		usedBytes += len(cand.Text)
	}
	return chosen, omitted
}
