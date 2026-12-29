// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"fmt"
	"time"
)

// ImpactWindow is how long after a repository fix merges before Maku compares before and after
// pain counts (R12).
const ImpactWindow = 30 * 24 * time.Hour

// Impact compares how often a pain occurred in the 30 days before a fix merged against the 30 days
// after it merged (R12).
type Impact struct {
	Pain        string
	BeforePain  int
	BeforeTotal int
	AfterPain   int
	AfterTotal  int
	Helped      bool
	Summary     string
}

// ImpactReady reports whether at least ImpactWindow has elapsed since mergedAt.
func ImpactReady(mergedAt, now time.Time) bool {
	if mergedAt.IsZero() {
		return false
	}
	return !now.Before(mergedAt.Add(ImpactWindow))
}

// Helped reports whether the pain rate strictly improved after the fix merged:
// afterPain/afterTotal < beforePain/beforeTotal, with beforePain > 0, beforeTotal > 0,
// afterTotal > 0, and non-negative counts. Integer cross-multiplication avoids float rounding.
func Helped(beforePain, beforeTotal, afterPain, afterTotal int) bool {
	if beforePain <= 0 || beforeTotal <= 0 || afterTotal <= 0 || afterPain < 0 {
		return false
	}
	return int64(afterPain)*int64(beforeTotal) < int64(beforePain)*int64(afterTotal)
}

// FormatImpact formats the 30-day before/after comparison using counts, never percentages (R12).
// When the rate did not strictly improve, it explicitly says "no change".
func FormatImpact(pain string, beforePain, beforeTotal, afterPain, afterTotal int) string {
	label := PainLabel(pain)
	if Helped(beforePain, beforeTotal, afterPain, afterTotal) {
		return fmt.Sprintf("%s: %d of %d tasks before, %d of %d after.", label, beforePain, beforeTotal, afterPain, afterTotal)
	}
	return fmt.Sprintf("%s: %d of %d tasks before, %d of %d after — no change.", label, beforePain, beforeTotal, afterPain, afterTotal)
}

// MeasureImpact constructs the full Impact value for a merged fix.
func MeasureImpact(pain string, beforePain, beforeTotal, afterPain, afterTotal int) Impact {
	return Impact{
		Pain:        pain,
		BeforePain:  beforePain,
		BeforeTotal: beforeTotal,
		AfterPain:   afterPain,
		AfterTotal:  afterTotal,
		Helped:      Helped(beforePain, beforeTotal, afterPain, afterTotal),
		Summary:     FormatImpact(pain, beforePain, beforeTotal, afterPain, afterTotal),
	}
}
