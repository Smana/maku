// SPDX-License-Identifier: Apache-2.0

package meaning

import (
	"fmt"
	"strings"
)

// Counts are a policy's evidence as its words read them: agreed (the wire `clean`) of the
// minimum since the last wrong call, which RestartedBy names (0 for none); in all, the shadow
// decisions Merged unchanged, Changed and Closed; the wrong calls (`bad`), the live merges and the
// quiet ones among them, and the repository's rollback drill.
type Counts struct {
	Refusal                             string // why the binding would be refused live
	Agreed, Minimum, RestartedBy        int
	Merged, Changed, Closed, WrongCalls int
	Merges, Quiet                       int
	// Alone are the merges nobody decided, Audited the ones a maintainer was asked about and agreed
	// with: both of a live policy that nothing checks (CS4).
	Alone, Audited int
	// AloneKnown: the factory says which Merges were Maku's alone. An older one does not, and then
	// Merges may include a maintainer's.
	AloneKnown bool
	// Adopted: the policy takes another bot's pull requests, which run no plan and no tests stage.
	Adopted bool
	Drill   string
	Unread  []int // pull requests that may hide a wrong call
}

// WrongKind is how a decision was found wrong (evidence.WrongCall's Kind), in words.
func WrongKind(kind string) string {
	switch kind {
	case "reverted":
		return "its merge was reverted"
	case "changes_requested":
		return "a maintainer requested changes on the commit it would have merged"
	case "regression":
		return "main regressed after it merged"
	case "follow_up":
		return "a later fix corrected it"
	case "audit":
		return "a maintainer closed or changed the pull request Maku asked them about"
	case "reported":
		return "a maintainer reported it as wrong"
	}
	return strings.ReplaceAll(kind, "_", " ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// DrillWords is the repository's rollback drill in words.
func DrillWords(drill string) string {
	switch drill {
	case "passed":
		return "done"
	case "", "none":
		return "not done"
	}
	return strings.ReplaceAll(drill, "_", " ")
}

// Progress is a policy's progress line: in shadow, the agreed decisions toward the minimum with
// their judge; once live, the merges with what checked them. A number is always followed by its
// judge, never "clean" or "healthy".
func Progress(mode string, s Sentence, c Counts) string {
	wrong := plural(c.WrongCalls, "wrong call", "wrong calls")
	if mode == "live" {
		if s.Signal == None && s.Prose { // CS4: audited, so the checked and the unchecked are told apart
			return fmt.Sprintf("Live. %s. %d quiet. %s.", Audit(c), c.Quiet, wrong)
		}
		line := "Live. " + c.live()
		switch {
		case s.Signal != None && s.Signal != "":
			line += ", all signal-checked by `" + string(s.Signal) + "`"
		default:
			line += ", unchecked: nothing checks their meaning"
		}
		return fmt.Sprintf("%s. %d quiet. %s.", line, c.Quiet, wrong)
	}
	tail := fmt.Sprintf("unchanged, changed %d", c.Changed)
	if c.Closed > 0 {
		tail += fmt.Sprintf(", closed %d", c.Closed)
	}
	tail += fmt.Sprintf(". %s. Rollback drill: %s.", wrong, DrillWords(c.Drill))
	if c.RestartedBy > 0 {
		return fmt.Sprintf("%s: in all, you merged or approved %d %s", c.since(), c.Merged, tail)
	}
	return fmt.Sprintf("%s: you merged or approved %d %s", c.since(), c.Agreed, tail)
}

// live is what a live line counts: the merges Maku made alone, or, when the factory does not say
// which those are, all that merged.
func (c Counts) live() string {
	if c.AloneKnown {
		return fmt.Sprintf("%d merged alone", c.Alone)
	}
	return fmt.Sprintf("%d merged", c.Merges)
}

// Audit is what an audited policy merged unchecked, and what a maintainer was asked about and agreed
// with (CS4): two sets, the second merged by the maintainer.
func Audit(c Counts) string {
	s := c.live() + ", unchecked"
	if c.Audited > 0 {
		s += fmt.Sprintf(". %d audited and agreed", c.Audited)
	}
	return s
}

// since is the count toward the minimum, and what restarted it.
func (c Counts) since() string {
	s := fmt.Sprintf("%d of %d agreed", c.Agreed, c.Minimum)
	if c.RestartedBy > 0 {
		s += fmt.Sprintf(" since the wrong call on #%d", c.RestartedBy)
	}
	return s
}

// Blocker is why promotion is refused, in words, and the next step: one per code the evidence
// names. The plan 2 codes (Unchecked, candidates_open) have words only under the rules that emit
// them.
func Blocker(code string, c Counts, r Rules) (says, next string) {
	says, next, _ = blocker(code, &c, r)
	return says, next
}

// UncountedBlocker is Blocker for when the counts are unknown, as in a refusal or a veto: a blocker
// that counts is said with no count, since a made-up one would be wrong. known is false for a code
// these words do not know; says is then the code in words.
func UncountedBlocker(code string, r Rules) (says, next string, known bool) {
	return blocker(code, nil, r)
}

func blocker(code string, c *Counts, r Rules) (says, next string, known bool) {
	switch code {
	case "below_minimum":
		says = "Needs more decisions you agree with."
		if c != nil {
			says = "Needs " + plural(max(1, c.Minimum-c.Agreed), "more decision", "more decisions") + " you agree with"
			if c.RestartedBy > 0 {
				says += ": " + c.since()
			}
			says += "."
		}
		return says, "Merge unchanged the pull requests it would have merged.", true
	case "bad_outcome":
		says = "Wrong calls among its recent merges."
		if c != nil {
			says = plural(max(1, c.WrongCalls), "wrong call", "wrong calls") + " among its recent merges."
		}
		return says, "The count restarted after the last one: promote again once enough decisions agree.", true
	case "no_drill", "drill_not_passed":
		return "No rollback drill on this repository yet.",
			"Run `maku policy drill owner/name#PR` on a merged pull request, then merge the revert it opens.", true
	case "history_unread":
		of := "a pull request"
		if c != nil && len(c.Unread) > 0 {
			of = strings.ReplaceAll(strings.Trim(fmt.Sprint(c.Unread), "[]"), " ", ", #")
			of = "#" + of
		}
		return "Maku cannot read who changed " + of + ", or what it said when it merged: it may hide a wrong call.",
			"As a maintainer, edit its text on GitHub and save it. One with more than 100 label changes, or 2,000 comments, blocks until 180 days after its merge. If Maku's question on it is gone, it blocks until 180 days after its merge, unless you label it `factory/wrong`.", true
	case "Unchecked":
		if r.UncheckedStaysShadow {
			next = "Add a signal: require a plan and tests, or a shape."
			if c != nil && c.Adopted {
				next = "Add a shape."
			}
			return "Nothing checks what these changes mean, so this policy cannot merge alone.", next, true
		}
	case "live_refused":
		if c != nil && c.Refusal != "" { // config's own words, which name what to change
			return "The factory would refuse it live: " + c.Refusal + ".", "", true
		}
		return "The factory would refuse it live.", "Read why with `maku policy explain`.", true
	case "candidates_open":
		if r.WrongLabel {
			return "Later fixes may have corrected a merge of this policy. Answer them first.", "Answer each candidate.", true
		}
	}
	return strings.ReplaceAll(code, "_", " ") + ".", "", false
}
