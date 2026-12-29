// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/Smana/maku/internal/skills"
)

// MaxImportCards bounds the trusted sources' skills suggested at once.
const MaxImportCards = 5

// stackSlugs are two-character technical stack slugs kept by words so checks like "go-test" or
// "ci-lint" match a trusted skill. Three-character slugs such as "k8s" are kept by length.
var stackSlugs = []string{"go", "ci", "js", "ts", "py", "rs", "sh", "db", "ui"}

// commonWords are short English stop words and common check words that name no tool: "unit tests"
// or "to in" is no reason to import a skill.
var commonWords = []string{
	"to", "in", "of", "on", "or", "is", "at", "by", "an", "as", "if", "it", "no", "so", "up", "be", "do", "we",
	"all", "and", "build", "check", "checks", "code", "default", "e2e", "for", "integration", "job",
	"lint", "linter", "main", "pull", "push", "release", "request", "run", "test", "tests", "the", "unit", "validate", "verify", "with",
}

// ImportCards is import over fs: the trusted sources' skills that name a check failing in
// MinCIFailureRooms or more tasks, one card per skill, without the installed ones.
func ImportCards(fs []CIFailure, trusted []skills.TrustedEntry, installed []string) []Card {
	var out []Card
	for _, f := range fs {
		if f.Count < MinCIFailureRooms {
			continue
		}
		named := words(f.Check)
		for _, t := range trusted {
			key := string(RuleImport) + ":" + t.Name
			had := slices.Contains(installed, t.Name) || slices.ContainsFunc(out, func(c Card) bool { return c.Key == key })
			about := words(t.Name + " " + t.Description)
			if len(out) == MaxImportCards || had || !skills.ValidName(t.Name) ||
				!slices.ContainsFunc(named, func(w string) bool { return slices.Contains(about, w) }) {
				continue
			}
			src := t
			out = append(out, Card{Key: key, Rule: RuleImport, Check: boundCheck(f.Check), Tasks: f.Count, Source: &src,
				Rooms: f.Rooms[:min(len(f.Rooms), MaxEvidenceRooms)], Runs: f.Runs[:min(len(f.Runs), MaxEvidenceRooms)],
				Suggestion: fmt.Sprintf("Import %s from %s", t.Name, plain(t.Repo, maxCheckTitle)),
				Detail:     fmt.Sprintf("For %s, failing in %d tasks", plain(f.Check, maxCheckTitle), f.Count),
				Why:        plain(t.Description, maxWhy)})
		}
	}
	return out
}

// words is s's lower-cased tokens that may name a tool: three letters or more, plus known
// two-character stack slugs, excluding stop words and generic CI words.
func words(s string) []string {
	ws := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return slices.DeleteFunc(ws, func(w string) bool {
		if slices.Contains(commonWords, w) {
			return true
		}
		return len(w) < 3 && !slices.Contains(stackSlugs, w)
	})
}
