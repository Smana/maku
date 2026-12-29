// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"fmt"
	"time"
)

const (
	// ImpactWindow is how long before a fix is sent, and after it is merged, tasks are counted (R12).
	ImpactWindow = 30 * 24 * time.Hour
	// FixKept is how long a merged fix is listed: a room is kept as long by default, so the tasks after
	// the merge can still be counted.
	FixKept = 90 * 24 * time.Hour
)

// Counts are a repository's finished tasks in a window, and those a person said had one pain.
type Counts struct {
	Pain  int
	Total int
}

// ImpactDue reports whether the tasks after a fix merged at mergedAt can be counted: the days are over.
func ImpactDue(mergedAt, now time.Time) bool { return !now.Before(mergedAt.Add(ImpactWindow)) }

// ImpactLine compares the counts before a fix and after it, "" when there is no count before. It
// gives no verdict: a fix is suggested when a pain is at its worst, so some drop is normal. A count
// under FixThreshold (including legacy before counts) is not given: it would tell what one or two
// people said in private.
func ImpactLine(pain string, before, after Counts) string {
	if before.Total == 0 {
		return ""
	}
	beforePain := fmt.Sprintf("%d", before.Pain)
	if before.Pain < FixThreshold {
		beforePain = fmt.Sprintf("fewer than %d", FixThreshold)
	}
	line := fmt.Sprintf("%s: %s of %d finished tasks before", PainLabel(pain), beforePain, before.Total)
	switch {
	case after.Total < FixThreshold:
		return line + ". Too few finished tasks since to compare."
	case after.Pain < FixThreshold:
		return fmt.Sprintf("%s, fewer than %d of %d after.", line, FixThreshold, after.Total)
	}
	return fmt.Sprintf("%s, %d of %d after.", line, after.Pain, after.Total)
}
