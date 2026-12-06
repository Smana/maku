// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"fmt"
	"time"
)

// The fold of a task's facts into an Outcome (D41, RC2, RC7) is the store's, in SQL
// (store.SkillOutcomes), so every room in the window counts.

// Ended is the ended tasks in both groups.
func (o Outcome) Ended() int { return o.Loaded.Tasks + o.NotLoaded.Tasks }

// Enough reports whether the line has MinOutcomeTasks ended tasks to show (D41).
func (o Outcome) Enough() bool { return o.Ended() >= MinOutcomeTasks }

// Line is the outcome line over window, the span o was counted on: counts only, no rate, no
// score (D41).
func (o Outcome) Line(window time.Duration) string {
	days := fmt.Sprintf("%d days", int(window/(24*time.Hour)))
	if !o.Enough() {
		return fmt.Sprintf("%s: not enough runs yet (%d)", days, o.Ended())
	}
	g := func(x Group) string {
		return fmt.Sprintf("%d merged, %d without a revision, first review approve in %d of %d", x.Merged, x.Clean, x.Approved, x.Reviewed)
	}
	return fmt.Sprintf("%s: loaded in %d tasks: %s · offered, not loaded, in %d: %s", days, o.Loaded.Tasks, g(o.Loaded), o.NotLoaded.Tasks, g(o.NotLoaded))
}
