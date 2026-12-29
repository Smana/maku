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

// handedBackReasons are the reasons Maku gave a task back to a person with the work not done.
var handedBackReasons = []string{"not_met", "ci_red", "review_rounds_exhausted"}

// ended are the phases a task stays in.
var ended = []string{"Merged", "Done", "Reverted", "Escalated", "Closed"}

// Countable is what a repository's finished tasks are counted by: the phases a task stays in, and the
// sources to leave out, whose tasks no person asked for.
func Countable() (phases, notSources []string) {
	return slices.Clone(ended), slices.Clone(writtenByNobody)
}

// Why a person is asked: the first signal that holds, as the page words it.
const (
	WhyClosed       = "closed"
	WhyReverted     = "reverted"
	WhyHandedBack   = "handed_back"
	WhyChangesAsked = "changes_asked"
	WhyHumanCommits = "human_commits"
	WhySteered      = "steered"
)

// Why is the signal that someone had to redo t's work, "" when none holds.
func Why(t Task) string {
	f := t.Facts
	switch {
	case f.Phase == "Closed" && f.PR != nil:
		return WhyClosed
	case f.Phase == "Reverted":
		return WhyReverted
	case f.Phase == "Escalated" && slices.Contains(handedBackReasons, f.Reason):
		return WhyHandedBack
	case slices.ContainsFunc(f.Runs, func(r envelope.RunFact) bool { return r.Trigger == "human" }):
		return WhyChangesAsked
	case f.PR != nil && f.PR.HumanCommits:
		return WhyHumanCommits
	case t.Steered >= steeredRun:
		return WhySteered
	}
	return ""
}

// Judge says what to do about t. A task someone stopped by hand, or that had nothing to do, is Nothing.
func Judge(t Task) Outcome {
	f := t.Facts
	if !slices.Contains(ended, f.Phase) || slices.Contains(writtenByNobody, f.Source) {
		return Nothing
	}
	if slices.Contains(stoppedReasons, f.Reason) {
		return Known
	}
	if Why(t) != "" {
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
