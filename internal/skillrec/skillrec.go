// SPDX-License-Identifier: Apache-2.0

// Package skillrec is skill recommendations (run skills design, Recommendations, D37–D44): the
// rules that turn a repository's lessons, runs and CI failures into cards, each task's outcome as a
// skill's outcome line reads it, the issue a card drafts and the prompt it copies, and Find more's
// one model call. It is Kubernetes-free and, but for Model, pure: the broker reads the inputs from
// its store and renders the outputs. A card suggests; it never acts.
package skillrec

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"time"
)

// Rule names a card's source; a closed word, safe as a metric label.
type Rule string

// The rules (spec, Rules (D39)) and the model's cards.
const (
	RuleLessonsClass   Rule = "lessons_class"
	RuleLessonsPaths   Rule = "lessons_paths"
	RuleLessonRecalled Rule = "lesson_recalled"
	RuleCICheck        Rule = "ci_check"
	RuleRemoveUnloaded Rule = "remove_unloaded"
	RuleRemoveWorse    Rule = "remove_worse"
	RuleModel          Rule = "model"
)

// Rules lists every Rule, in display order.
var Rules = []Rule{RuleLessonsClass, RuleLessonsPaths, RuleLessonRecalled, RuleCICheck, RuleRemoveUnloaded, RuleRemoveWorse, RuleModel}

// The thresholds (D39, D41, D44, RC5). Constants until a trial shows a need.
const (
	MinGroupLessons    = 3
	MinRecalls         = 10
	MinCIFailureRooms  = 3
	CIWindow           = 30 * 24 * time.Hour
	OutcomeWindow      = 30 * 24 * time.Hour
	MinOutcomeTasks    = 5
	RemovalWindow      = 60 * 24 * time.Hour
	MinUnloadedOffers  = 20
	MinWorseTasks      = 5
	WorseGapPoints     = 25 // percentage points; compared in integers, so 25 exactly is worse
	MaxRuleCards       = 10
	MaxEvidenceLessons = 8
	MaxEvidenceRooms   = 10
)

// Lesson is an active lesson no pull request is codifying, as the rules read it.
type Lesson struct {
	Number      int
	Class       string
	Paths       []string
	RecallCount int
	Internal    bool   // data_class internal: counted on a non-public repository, never quoted or sent
	Text        string // evidence only: never part of a suggestion
}

// Group counts ended tasks: merged, merged without a revision, reviewed, approved on first review.
type Group struct{ Tasks, Merged, Clean, Reviewed, Approved int }

// Outcome is one skill's two groups over a window: tasks that loaded it, and tasks offered it
// that did not.
type Outcome struct{ Loaded, NotLoaded Group }

// maxGroupEvidence bounds a group card's dismissal evidence, under the schema's 64 ids.
const maxGroupEvidence = 60

// maxEvidence is a dismissal's bound on its evidence ids (skill_rec_dismissals).
const maxEvidence = 64

// safeClass is the shape of a class a suggestion may name; any other is "one class".
var safeClass = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// hashKey is rule's key for a free-form value: its SHA-256's first 12 hex digits, so neither a
// dismissal nor a URL carries the value.
func hashKey(rule Rule, s string) string {
	sum := sha256.Sum256([]byte(s))
	return string(rule) + ":" + hex.EncodeToString(sum[:])[:12]
}

// Card is one recommendation. Suggestion is its title, what was learnt: a lesson's first line, a
// failing check and its most common failure, a skill to remove; every untrusted string in it is
// made inert (quote) and bounded. Detail is the second line, the counts, from closed values only.
// Neither enters Key or Evidence, so a dismissal never depends on the wording.
type Card struct {
	Key        string
	Rule       Rule
	Suggestion string
	Detail     string
	Lessons    []Lesson // shown: the top MaxEvidenceLessons
	Group      []int    // group cards: every lesson number, at most maxGroupEvidence, for dismissal evidence
	Rooms      []string
	Runs       []CIRun  // ci_check: what each room recorded of the failure, newest first
	Check      string   // ci_check: the failing check's name, evidence only
	Tasks      int      // ci_check: the distinct tasks it failed in
	Offers     int      // remove_unloaded: the runs offered the skill in RemovalWindow
	Skill      string   // removal rules: the skill's name
	Outcome    *Outcome // remove_worse: the outcome the rule read
	Why        string   // model cards: the model's reason, bounded and defused
	Pass       int64    // model cards: the pass that made it
	Ordinal    int      // model cards: its place in the pass
	At         time.Time
	ModelIDs   []string // model cards: the input ids it cited, already checked
}

// Removal reports whether c proposes removing a skill.
func (c Card) Removal() bool { return c.Rule == RuleRemoveUnloaded || c.Rule == RuleRemoveWorse }

// Evidence is c's evidence ids, sorted: what a dismissal records and compares. At most
// maxEvidence: the pass and the skill, then a group card's whole group, then the shown lessons and
// the rooms, as many as fit.
func (c Card) Evidence() []string {
	var out []string
	add := func(id string) {
		if len(out) < maxEvidence && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if c.Rule == RuleModel {
		add(fmt.Sprintf("pass:%d:%d", c.Pass, c.Ordinal))
	}
	if c.Skill != "" {
		add("skill:" + c.Skill)
	}
	for _, n := range c.Group {
		add(fmt.Sprintf("L-%d", n))
	}
	for _, l := range c.Lessons {
		add(fmt.Sprintf("L-%d", l.Number))
	}
	for _, r := range c.Rooms {
		add("room:" + r)
	}
	slices.Sort(out)
	return out
}
