// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/Smana/maku/internal/skills"
)

// CIRun is one task's failure of a check, as recorded: its room, its pull request (0 when not
// recorded), the failing run's one-line summary ("" when the check gave none) and the directories
// the task's merged pull request changed. Every string but Room is untrusted evidence.
type CIRun struct {
	Room    string
	PR      int
	Summary string
	Paths   []string
}

// CIFailure is one check name, how many distinct rooms' pull requests it failed, the newest 10,
// and what those rooms recorded of it, newest first.
type CIFailure struct {
	Check string
	Count int
	Rooms []string
	Runs  []CIRun
}

// CICards is ci_check over fs: a check failing in MinCIFailureRooms or more tasks. The title names
// the check and its most common failure, both made inert; the key is the name's hash, so a
// dismissal never stores the name.
func CICards(fs []CIFailure) []Card {
	var out []Card
	for _, f := range fs {
		if f.Count < MinCIFailureRooms {
			continue
		}
		out = append(out, Card{Key: hashKey(RuleCICheck, f.Check), Rule: RuleCICheck, Check: boundCheck(f.Check), Tasks: f.Count,
			Rooms: f.Rooms[:min(len(f.Rooms), MaxEvidenceRooms)], Runs: f.Runs[:min(len(f.Runs), MaxEvidenceRooms)],
			Suggestion: checkTitle(f), Detail: fmt.Sprintf("%d tasks · see evidence", f.Count)})
	}
	return out
}

// maxCheckRunes bounds a check name carried as evidence.
const maxCheckRunes = 100

// boundCheck is name cut to maxCheckRunes; it comes from CI, so it stays data: a title quotes it
// inert.
func boundCheck(name string) string {
	if r := []rune(name); len(r) > maxCheckRunes {
		return string(r[:maxCheckRunes])
	}
	return name
}

// SkillState is one skill as the removal rules read it: Offers, Loads and Outcome over
// RemovalWindow, FirstOffer over all the pins retention keeps.
type SkillState struct {
	Name              string
	OnBranch, Stopped bool
	Offers, Loads     int
	FirstOffer        *time.Time
	Outcome           Outcome
}

// RemovalCards is remove_unloaded and remove_worse over ss (D44). A stopped skill is left to its
// stop; a skill no longer on the default branch has nothing to remove.
func RemovalCards(ss []SkillState, now time.Time) []Card {
	var out []Card
	for _, s := range ss {
		if !s.OnBranch || s.Stopped {
			continue
		}
		if s.Loads == 0 && s.Offers >= MinUnloadedOffers && s.FirstOffer != nil && now.Sub(*s.FirstOffer) >= RemovalWindow {
			out = append(out, Card{Key: "remove_unloaded:" + s.Name, Rule: RuleRemoveUnloaded, Skill: s.Name, Offers: s.Offers,
				Suggestion: fmt.Sprintf("Remove %s: offered %d times in 60 days, never loaded", s.Name, s.Offers),
				Detail:     fmt.Sprintf("Offered in %d runs · loaded in none", s.Offers)})
			continue
		}
		l, n := s.Outcome.Loaded, s.Outcome.NotLoaded
		// n.Clean/n.Tasks - l.Clean/l.Tasks >= WorseGapPoints/100, cross-multiplied: no float rounding.
		if l.Tasks >= MinWorseTasks && n.Tasks >= MinWorseTasks &&
			100*(n.Clean*l.Tasks-l.Clean*n.Tasks) >= WorseGapPoints*n.Tasks*l.Tasks {
			o := s.Outcome
			out = append(out, Card{Key: "remove_worse:" + s.Name, Rule: RuleRemoveWorse, Skill: s.Name, Outcome: &o,
				Suggestion: fmt.Sprintf("Remove %s: runs with it merge without a revision less often", s.Name),
				Detail:     fmt.Sprintf("Without a revision: %d of %d tasks with it · %d of %d without", l.Clean, l.Tasks, n.Clean, n.Tasks)})
		}
	}
	return out
}

// Inputs is everything Recommend reads. Trusted is the skills of the maintainers' trusted sources; none
// when the default branch's own skills, Skills, are unread.
type Inputs struct {
	CIFailures []CIFailure
	Skills     []SkillState
	Trusted    []skills.TrustedEntry
	Model      []Card
	Now        time.Time
}

// Recommend is the rule cards in rule order, then by evidence count, at most MaxRuleCards, then the
// newest pass's model cards as given.
func Recommend(in Inputs) []Card {
	installed := make([]string, 0, len(in.Skills))
	for _, s := range in.Skills {
		installed = append(installed, s.Name)
	}
	cs := append(CICards(in.CIFailures), RemovalCards(in.Skills, in.Now)...)
	cs = append(cs, ImportCards(in.CIFailures, in.Trusted, installed)...)
	order := func(r Rule) int { return slices.Index(Rules, r) }
	slices.SortStableFunc(cs, func(a, b Card) int {
		return cmp.Or(cmp.Compare(order(a.Rule), order(b.Rule)), cmp.Compare(len(b.Evidence()), len(a.Evidence())))
	})
	if len(cs) > MaxRuleCards {
		cs = cs[:MaxRuleCards]
	}
	return append(cs, in.Model...)
}
