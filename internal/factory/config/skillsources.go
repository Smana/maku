// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"regexp"
	"strings"
)

// MaxTrustedSources bounds skills.trustedSources: every source costs a visibility read, a ref
// resolution and a listing at each draft (skills design D48).
const MaxTrustedSources = 8

var (
	trustedRepoRE = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
	trustedRefRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,127}$`)
)

// SkillsConfig is the factory's run-skills settings (plan 4): off unless it names a source.
type SkillsConfig struct {
	// TrustedSources are public repositories whose skills a drafting run may adapt (D48, S5).
	// A private repository is never read, whatever the list says.
	TrustedSources []TrustedSource `json:"trustedSources,omitempty"`
}

// TrustedSource is one public repository a skill draft may read, pinned to a commit when the draft
// starts.
type TrustedSource struct {
	// Repo is owner/name.
	Repo string `json:"repo"`
	// Ref is a branch or tag; empty is the repository's default branch.
	Ref string `json:"ref,omitempty"`
	// Path is the directory holding one directory per skill, such as skills; empty is the root.
	Path string `json:"path,omitempty"`
}

// cleanSourcePath reports whether p is a relative slash path with no empty, "." or ".." segment.
func cleanSourcePath(p string) bool {
	if p == "" {
		return true
	}
	if len(p) > 256 || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") || strings.ContainsAny(p, "\\\x00\n\t ") {
		return false
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func (c *Config) validateSkills(bad func(string, ...any)) {
	srcs := c.Skills.TrustedSources
	if len(srcs) > MaxTrustedSources {
		bad("skills.trustedSources: %d sources, use at most %d", len(srcs), MaxTrustedSources)
	}
	seen := map[[2]string]bool{}
	for i, s := range srcs {
		at := fmt.Sprintf("skills.trustedSources[%d]", i)
		repoOK := trustedRepoRE.MatchString(s.Repo) && s.Repo[strings.IndexByte(s.Repo, '/')+1:] != ".." &&
			s.Repo[strings.IndexByte(s.Repo, '/')+1:] != "."
		if !repoOK {
			bad("%s.repo %q is not owner/name", at, s.Repo)
		}
		if s.Ref != "" && (!trustedRefRE.MatchString(s.Ref) || strings.Contains(s.Ref, "..")) {
			bad("%s.ref %q is not a branch or tag name", at, s.Ref)
		}
		if !cleanSourcePath(s.Path) {
			bad("%s.path %q must be relative, with no empty, . or .. segment", at, s.Path)
		}
		key := [2]string{strings.ToLower(s.Repo), s.Path}
		if repoOK && seen[key] {
			bad("%s: %s with path %q is listed twice", at, s.Repo, s.Path)
		}
		seen[key] = true
	}
}
