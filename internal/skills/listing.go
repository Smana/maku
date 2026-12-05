// SPDX-License-Identifier: Apache-2.0

package skills

// Listed is one marked skill on a repository's default branch as the Skills tab reads it: its
// roles, its validation refusal or the roles whose cap it falls past, its size and files, never
// its text.
type Listed struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Roles       []string          `json:"roles"`
	Refusal     string            `json:"refusal,omitempty"`
	OverLimit   []string          `json:"overLimit,omitempty"`
	SkillMDSize int64             `json:"skillMDSize"`
	Files       []File            `json:"files"`
	Source      map[string]string `json:"source,omitempty"`
}

// Listing is every marked skill on a repository's default branch at Commit, in name order.
type Listing struct {
	Commit string   `json:"commit"`
	Skills []Listed `json:"skills"`
}

// ListedSkill is one marked skill with its SKILL.md text at Commit; Text is empty for a refused one.
type ListedSkill struct {
	Commit string `json:"commit"`
	Skill  Listed `json:"skill"`
	Text   string `json:"text"`
}
