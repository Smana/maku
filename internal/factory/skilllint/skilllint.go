// SPDX-License-Identifier: Apache-2.0

// Package skilllint is the best-practice lint of one skill directory (skills design D47): the
// description says what the skill does and when to use it, the body stays small, the frontmatter keys
// are the standard's, the scripts it cites exist (in the skill directory or at the repository root)
// and make no obvious network call. It informs a reviewer beside the security scan and never holds
// a pull request. Pure and Kubernetes-free; a note names a rule and a path, never the skill's text.
package skilllint

import (
	"errors"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Smana/maku/internal/skills"
)

// The rules.
const (
	RuleFrontmatter      = "frontmatter"
	RuleKeys             = "keys"
	RuleDescriptionShort = "description_short"
	RuleDescriptionWhen  = "description_when"
	RuleBodySize         = "body_size"
	RuleScriptMissing    = "script_missing"
	RuleNetworkCall      = "network_call"
)

// MaxNotes bounds one directory's notes, so the comment stays bounded.
const MaxNotes = 20

const (
	minDescription = 40
	maxBodyLines   = 500
)

// Note is one finding of the lint: the rule, the file and a fixed message.
type Note struct{ Rule, Path, Msg string }

var (
	knownKeys = []string{"name", "description", "license", "allowed-tools", "compatibility", "metadata"}
	// whenRE is a "use when|for|to" phrase, or a clause opening on when, before, after, whenever
	// or if with a word after it: "…before opening a pull request…" says when as plainly.
	whenRE = regexp.MustCompile(`(?i)\buse (it |this )?(when|for|to)\b|\b(when|before|after|whenever|if)\s+\w`)
	citeRE = regexp.MustCompile("`((?:\\./|scripts/)[A-Za-z0-9._/-]+)`|\\]\\(((?:\\./)?scripts/[A-Za-z0-9._/-]+)\\)")
	netRE  = regexp.MustCompile(`\b(curl|wget|Invoke-WebRequest|nc |requests\.|urllib|http\.Get|fetch\()|/dev/tcp/`)
)

// Lint returns files' notes, at most MaxNotes, sorted by rule then path, each note once. A script
// SKILL.md cites is found in the skill directory (files) or, when inRepo is not nil, at that path
// from the repository root: a skill may run a repository script such as scripts/checksum.sh.
func Lint(files map[string][]byte, inRepo func(path string) bool) []Note {
	var out []Note
	add := func(rule, p, msg string) {
		if n := (Note{Rule: rule, Path: p, Msg: msg}); !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	md := string(files["SKILL.md"])
	fm, err := skills.Parse(md)
	if err != nil && !errors.Is(err, skills.ErrRoles) {
		add(RuleFrontmatter, "SKILL.md", "the frontmatter does not parse or breaks the name or description rule")
	}
	if keys, ok := frontmatterKeys(md); ok {
		for _, k := range keys {
			if !slices.Contains(knownKeys, k) {
				add(RuleKeys, "SKILL.md", "a frontmatter key outside the Agent Skills standard's; put it under metadata")
				break
			}
		}
	}
	if err == nil || errors.Is(err, skills.ErrRoles) {
		if len(fm.Description) < minDescription {
			add(RuleDescriptionShort, "SKILL.md", "the description is under 40 bytes: say what the skill does and when to use it")
		}
		if !describesWhen(fm.Description) {
			add(RuleDescriptionWhen, "SKILL.md", "the description does not say when to use the skill")
		}
	}
	if strings.Count(md, "\n") > maxBodyLines || len(md) > skills.MaxSkillMD*8/10 {
		add(RuleBodySize, "SKILL.md", "SKILL.md is over 500 lines or near its size limit: move detail into referenced files")
	}
	for _, m := range citeRE.FindAllStringSubmatch(md, -1) {
		p := path.Clean(strings.TrimPrefix(m[1]+m[2], "./"))
		if _, ok := files[p]; !ok && (inRepo == nil || !inRepo(p)) {
			add(RuleScriptMissing, p, "SKILL.md cites a file the directory does not have")
		}
	}
	names := make([]string, 0, len(files))
	for p := range files {
		names = append(names, p)
	}
	sort.Strings(names)
	for _, p := range names {
		if p != "SKILL.md" && !strings.HasSuffix(p, ".md") && netRE.Match(files[p]) {
			add(RuleNetworkCall, p, "the script makes a network call: a run's sandbox may refuse it, and a reviewer should read it")
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Rule+out[i].Path < out[j].Rule+out[j].Path })
	return out[:min(len(out), MaxNotes)]
}

// describesWhen reports whether a description says when to use the skill.
func describesWhen(desc string) bool { return whenRE.MatchString(desc) }

// frontmatterKeys is the top-level keys of md's frontmatter; false when it has none or does not decode.
func frontmatterKeys(md string) ([]string, bool) {
	rest, ok := strings.CutPrefix(md, "---\n")
	if !ok {
		return nil, false
	}
	head, _, ok := strings.Cut(rest, "\n---")
	if !ok {
		return nil, false
	}
	var raw map[string]any
	if yaml.Unmarshal([]byte(head), &raw) != nil {
		return nil, false
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys, true
}
