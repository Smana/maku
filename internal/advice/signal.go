// SPDX-License-Identifier: Apache-2.0

package advice

import (
	"slices"

	"github.com/Smana/maku/internal/envelope"
)

const (
	largeChange = 10 // changed files, above which a change is large
	steeredRun  = 2  // messages to one run, from which people redid its work
)

// Task is what the rules read about an ended task.
type Task struct {
	Facts   envelope.TaskFacts
	Steered int // the most messages people sent to one run
}

// Outcome is what Maku does when a task has ended.
type Outcome int

// Outcomes.
const (
	Nothing Outcome = iota // it went well, or nobody wrote it
	Ask                    // someone redid work: ask what went wrong
	Known                  // it stopped, and Maku knows why
)

// writtenByNobody are the sources whose tasks no person asked for.
var writtenByNobody = []string{"routine", "schedule", "adopt", "runlore"}

// stoppedReasons are the reasons a task ended on before it was finished.
var stoppedReasons = []string{"budget-task", "budget-run", "stalled", "stuck", "agent_stuck"}

// ended are the phases a task stays in.
var ended = []string{"Merged", "Done", "Reverted", "Escalated", "Closed"}

// Judge says what to do about t. A task someone stopped by hand, or that had nothing to do, is Nothing.
func Judge(t Task) Outcome {
	f := t.Facts
	if !slices.Contains(ended, f.Phase) || slices.Contains(writtenByNobody, f.Source) {
		return Nothing
	}
	if slices.Contains(stoppedReasons, f.Reason) {
		return Known
	}
	redone := f.Phase == "Closed" && f.PR != nil || f.Phase == "Reverted" ||
		f.PR != nil && f.PR.HumanCommits || t.Steered >= steeredRun ||
		slices.ContainsFunc(f.Runs, func(r envelope.RunFact) bool { return r.Trigger == "human" })
	if redone {
		return Ask
	}
	return Nothing
}

// conditions are the closed list an entry's when is one of. What is not known holds for none of them.
var conditions = map[string]func(Task) bool{
	"always":              func(Task) bool { return true },
	"no_acceptance_check": func(t Task) bool { return t.Facts.Request != nil && !t.Facts.Request.Acceptance },
	"no_scope":            func(t Task) bool { return t.Facts.Request != nil && !t.Facts.Request.Scope },
	"large_change":        func(t Task) bool { return t.Facts.PR != nil && t.Facts.PR.ChangedFiles > largeChange },
}

// Choose is the tip for pain on t: the first entry of entries whose condition holds and that is not
// dismissed. False when none is left, and for Other.
func Choose(entries []Entry, pain string, t Task, dismissed []string) (Entry, bool) {
	for _, e := range entries {
		if e.Pain == pain && !slices.Contains(dismissed, e.ID) && conditions[e.When](t) {
			return e, true
		}
	}
	return Entry{}, false
}
