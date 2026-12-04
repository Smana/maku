// SPDX-License-Identifier: Apache-2.0

package envelope

import (
	"errors"
	"regexp"
	"slices"
)

// The broker's two skill messages (skills for task runs): what a run was offered, and each skill it
// loaded. Names, a commit and codes only; a skill's text never enters the log.
const (
	KindSkillsPinned MessageKind = "skills_pinned"
	KindSkillLoaded  MessageKind = "skill_loaded"
)

// SkillRefusal is a skill marked for the run that was not offered, and why.
type SkillRefusal struct {
	Name string `json:"name"`
	Code string `json:"code"`
}

// SkillRecord is a skills_pinned record (Commit, Role, Outcome, Offered, Refused) or a skill_loaded
// one (Commit, Name).
type SkillRecord struct {
	Commit  string         `json:"commit,omitempty"`
	Role    string         `json:"role,omitempty"`
	Outcome string         `json:"outcome,omitempty"`
	Name    string         `json:"name,omitempty"`
	Offered []string       `json:"offered,omitempty"`
	Refused []SkillRefusal `json:"refused,omitempty"`
}

var (
	skillName   = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?$`)
	skillCode   = regexp.MustCompile(`^[a-z][a-z_]{0,31}$`)
	skillCommit = regexp.MustCompile(`^([0-9a-f]{40})?$`)
)

// Validate holds r to its kind's shape; no field can hold free text.
func (r SkillRecord) Validate(k MessageKind) error {
	if !skillCommit.MatchString(r.Commit) {
		return errors.New("skill: the commit is a full sha")
	}
	switch k {
	case KindSkillLoaded:
		if !skillName.MatchString(r.Name) || r.Commit == "" {
			return errors.New("skill: a load names a skill and a commit")
		}
		return nil
	case KindSkillsPinned:
		if !slices.Contains([]string{"implementer", "tester", "reviewer"}, r.Role) ||
			!slices.Contains([]string{"pinned", "empty", "unavailable"}, r.Outcome) || len(r.Offered) > 20 || len(r.Refused) > 256 {
			return errors.New("skill: a pin's role, outcome or size")
		}
		for _, n := range r.Offered {
			if !skillName.MatchString(n) {
				return errors.New("skill: an offered name")
			}
		}
		for _, x := range r.Refused {
			if !skillName.MatchString(x.Name) || !skillCode.MatchString(x.Code) {
				return errors.New("skill: a refused name or code")
			}
		}
		return nil
	}
	return errors.New("skill: not a skill message")
}
