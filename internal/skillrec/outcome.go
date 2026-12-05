// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"fmt"
	"slices"

	"github.com/Smana/maku/internal/envelope"
)

// TaskOutcome is one task's end as the outcome line reads it (spec, The outcome line (D41)).
type TaskOutcome struct {
	Ended       bool   // the last facts' phase is terminal
	Merged      bool   // Verifying, or Done with a merged reason
	Clean       bool   // merged with no run triggered by review or ci
	FirstReview string // the first reviewer verdict: approve, changes, or ""
}

var (
	endedPhases   = []string{"Done", "Verifying", "Escalated", "Closed", "Stopped", "Reverted", "NoOp", "Rejected"}
	mergedReasons = []string{"merged", "merged_verified", "merged_unverified"}
)

// FoldTask is f's outcome. It reads closed fields only (phase, reason, each run's role, trigger
// and verdict), never text.
func FoldTask(f envelope.TaskFacts) TaskOutcome {
	var o TaskOutcome
	o.Ended = slices.Contains(endedPhases, f.Phase)
	o.Merged = f.Phase == "Verifying" || (f.Phase == "Done" && slices.Contains(mergedReasons, f.Reason))
	revised := false
	for _, r := range f.Runs {
		if r.Trigger == "review" || r.Trigger == "ci" {
			revised = true
		}
		if o.FirstReview == "" && r.Role == "reviewer" && (r.Verdict == "approve" || r.Verdict == "changes") {
			o.FirstReview = r.Verdict
		}
	}
	o.Clean = o.Merged && !revised
	return o
}

// RoomUse is one room's offer of one skill: whether any of its runs loaded it, and its task's end.
type RoomUse struct {
	Room, Skill string
	Loaded      bool
	Task        TaskOutcome
}

// OutcomeOf folds one skill's uses; a task not yet ended is not counted.
func OutcomeOf(uses []RoomUse) Outcome {
	var o Outcome
	for _, u := range uses {
		if !u.Task.Ended {
			continue
		}
		g := &o.NotLoaded
		if u.Loaded {
			g = &o.Loaded
		}
		g.Tasks++
		if u.Task.Merged {
			g.Merged++
		}
		if u.Task.Clean {
			g.Clean++
		}
		if u.Task.FirstReview != "" {
			g.Reviewed++
			if u.Task.FirstReview == "approve" {
				g.Approved++
			}
		}
	}
	return o
}

// Ended is the ended tasks in both groups.
func (o Outcome) Ended() int { return o.Loaded.Tasks + o.NotLoaded.Tasks }

// Enough reports whether the line has MinOutcomeTasks ended tasks to show (D41).
func (o Outcome) Enough() bool { return o.Ended() >= MinOutcomeTasks }

// Line is the outcome line: counts only, no rate, no score (D41).
func (o Outcome) Line() string {
	if !o.Enough() {
		return fmt.Sprintf("30 days: not enough runs yet (%d)", o.Ended())
	}
	g := func(x Group) string {
		return fmt.Sprintf("%d merged, %d without a revision, first review approve in %d of %d", x.Merged, x.Clean, x.Approved, x.Reviewed)
	}
	return fmt.Sprintf("30 days: loaded in %d tasks: %s · offered, not loaded, in %d: %s", o.Loaded.Tasks, g(o.Loaded), o.NotLoaded.Tasks, g(o.NotLoaded))
}
