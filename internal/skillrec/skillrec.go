// SPDX-License-Identifier: Apache-2.0

// Package skillrec is skill recommendations (run skills design, Recommendations, D37–D44): the
// rules that turn a repository's runs and CI failures into cards, each task's outcome as a
// skill's outcome line reads it, the issue a card drafts and the prompt it copies, and Find more's
// one model call. It is Kubernetes-free and, but for Model, pure: the broker reads the inputs from
// its store and renders the outputs. A card suggests; it never acts.
package skillrec

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"github.com/Smana/maku/internal/skills"
)

// Rule names a card's source; a closed word, safe as a metric label.
type Rule string

// The rules (spec, Rules (D39)) and the model's cards.
const (
	RuleCICheck        Rule = "ci_check"
	RuleImport         Rule = "import"
	RuleRemoveUnloaded Rule = "remove_unloaded"
	RuleRemoveWorse    Rule = "remove_worse"
	RuleModel          Rule = "model"
)

// Rules lists every Rule, in display order. Removal rules sit before RuleImport so import cards
// cannot crowd them out under MaxRuleCards.
var Rules = []Rule{RuleCICheck, RuleRemoveUnloaded, RuleRemoveWorse, RuleImport, RuleModel}

// The thresholds (D39, D41, D44, RC5). Constants until a trial shows a need.
const (
	MinCIFailureRooms = 3
	CIWindow          = 30 * 24 * time.Hour
	OutcomeWindow     = 30 * 24 * time.Hour
	MinOutcomeTasks   = 5
	RemovalWindow     = 60 * 24 * time.Hour
	MinUnloadedOffers = 20
	MinWorseTasks     = 5
	WorseGapPoints    = 25 // percentage points; compared in integers, so 25 exactly is worse
	MaxRuleCards      = 10
	MaxEvidenceRooms  = 10
)

// Group counts ended tasks: merged, merged without a revision, reviewed, approved on first review.
type Group struct{ Tasks, Merged, Clean, Reviewed, Approved int }

// Outcome is one skill's two groups over a window: tasks that loaded it, and tasks offered it
// that did not.
type Outcome struct{ Loaded, NotLoaded Group }

// maxEvidence is a dismissal's bound on its evidence ids (skill_rec_dismissals).
const maxEvidence = 64

// hashKey is rule's key for a free-form value: its SHA-256's first 12 hex digits, so neither a
// dismissal nor a URL carries the value.
func hashKey(rule Rule, s string) string {
	sum := sha256.Sum256([]byte(s))
	return string(rule) + ":" + hex.EncodeToString(sum[:])[:12]
}

// Card is one recommendation. Suggestion is its title, what was learnt: a failing check and its
// most common failure, a skill to remove; every untrusted string in it is made inert (quote) and
// bounded. Detail is the second line, the counts, from closed values only. Neither enters Key or
// Evidence, so a dismissal never depends on the wording.
type Card struct {
	Key        string
	Rule       Rule
	Suggestion string
	Detail     string
	Rooms      []string
	Runs       []CIRun              // ci_check, import: what each room recorded of the failure, newest first
	Check      string               // ci_check, import: the failing check's name, evidence only
	Tasks      int                  // ci_check, import: the distinct tasks it failed in
	Source     *skills.TrustedEntry // import: the skill at its trusted source, pinned
	Offers     int                  // remove_unloaded: the runs offered the skill in RemovalWindow
	Skill      string               // removal rules: the skill's name
	Outcome    *Outcome             // remove_worse: the outcome the rule read
	Why        string               // model cards: the model's reason; import: the source's description. Bounded, inert
	Pass       int64                // model cards: the pass that made it
	Ordinal    int                  // model cards: its place in the pass
	At         time.Time
	ModelIDs   []string // model cards: the input ids it cited, already checked
}

// Removal reports whether c proposes removing a skill.
func (c Card) Removal() bool { return c.Rule == RuleRemoveUnloaded || c.Rule == RuleRemoveWorse }

// Evidence is c's evidence ids, sorted: what a dismissal records. At most
// maxEvidence: the pass and the skill, then the rooms, as many as fit.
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
	for _, r := range c.Rooms {
		add("room:" + r)
	}
	slices.Sort(out)
	return out
}
