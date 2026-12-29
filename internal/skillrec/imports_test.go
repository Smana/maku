// SPDX-License-Identifier: Apache-2.0

package skillrec

import (
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/skillrequest"
	"github.com/Smana/maku/internal/skills"
)

func trusted(name, description string) skills.TrustedEntry {
	return skills.TrustedEntry{Repo: "anthropics/skills", Commit: strings.Repeat("a", 40), Path: "skills/" + name, Name: name, Description: description}
}

// A trusted skill is suggested for a check that keeps failing and that it names, never for a guess.
func TestImportCards(t *testing.T) {
	entries := []skills.TrustedEntry{
		trusted("terraform-style", "Write Terraform that tflint accepts."),
		trusted("unit-testing", "Write unit tests that build and run."),
		trusted("helm-charts", "Lint Helm charts."),
		trusted("go-style", "Write idiomatic Go code."),
		trusted("ci-workflows", "Debug CI workflow failures."),
		trusted("k8s-manifests", "Review k8s manifests."),
	}
	failing := func(check string, tasks int) []CIFailure {
		return []CIFailure{{Check: check, Count: tasks, Rooms: []string{"k2m4p6qa", "k2m4p6qb", "k2m4p6qc"}}}
	}
	for name, c := range map[string]struct {
		fs        []CIFailure
		installed []string
		want      []string
	}{
		"the check is in its description":      {fs: failing("ci / tflint", 3), want: []string{"import:terraform-style", "import:ci-workflows"}},
		"the check is in its name":             {fs: failing("helm-docs", 4), want: []string{"import:helm-charts"}},
		"go-test matches a Go skill":           {fs: failing("go-test", 3), want: []string{"import:go-style"}},
		"ci-lint matches a CI skill":           {fs: failing("ci-lint", 3), want: []string{"import:ci-workflows"}},
		"k8s-check matches a k8s skill":        {fs: failing("k8s-check", 3), want: []string{"import:k8s-manifests"}},
		"two-letter stop words match nothing":  {fs: failing("to-in-of-on-or-is-at-by-an-as-if-it-no-so-up-be-do-we", 5)},
		"two tasks are not a repeated failure": {fs: failing("tflint", 2)},
		"a common word names no tool":          {fs: failing("Build and unit tests / lint", 9)},
		"an installed skill is not suggested":  {fs: failing("tflint", 3), installed: []string{"terraform-style"}},
		"one card for a skill two checks name": {fs: append(failing("tflint", 3), failing("terraform validate", 5)...), want: []string{"import:terraform-style"}},
		"nothing failing suggests nothing":     {},
	} {
		t.Run(name, func(t *testing.T) {
			if got := keys(ImportCards(c.fs, entries, c.installed)); !slices.Equal(got, c.want) && len(got)+len(c.want) > 0 {
				t.Fatalf("cards %v, want %v", got, c.want)
			}
		})
	}

	many := make([]skills.TrustedEntry, 0, 8)
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		many = append(many, trusted("tflint-"+n, ""))
	}
	if got := ImportCards(failing("tflint", 3), many, nil); len(got) != MaxImportCards {
		t.Fatalf("%d cards, want %d", len(got), MaxImportCards)
	}
}

// The factory reads an import's draft as `skill: import`, pinned; the source's own words stay out of it.
func TestAnImportDraftIsPinnedAndCarriesNoForeignText(t *testing.T) {
	e := trusted("terraform-style", "tflint. "+injection)
	c := ImportCards([]CIFailure{{Check: "tflint", Count: 3, Rooms: []string{"k2m4p6qa", "k2m4p6qb", "k2m4p6qc"}}}, []skills.TrustedEntry{e}, nil)[0]
	if c.Suggestion != "Import terraform-style from anthropics/skills" || c.Detail != "For tflint, failing in 3 tasks" || !strings.HasPrefix(c.Why, "tflint. ") {
		t.Fatalf("card %#v", c)
	}
	is, err := Draft(c, "Smana/maku", "https://rooms.example")
	if err != nil {
		t.Fatal(err)
	}
	r, ok, err := skillrequest.Parse(is.Body)
	want := skillrequest.Source{Repository: e.Repo, Path: e.Path, Ref: e.Commit}
	if err != nil || !ok || r.Kind != skillrequest.Import || r.Source != want || !slices.Equal(r.Roles, []string{"implementer"}) {
		t.Fatalf("request %#v, %v, %v; want %v", r, ok, err, want)
	}
	if strings.Contains(is.Title+is.Body, "Ignore") || !strings.Contains(is.Body, "https://rooms.example/r/k2m4p6qa") {
		t.Fatalf("draft %q:\n%s", is.Title, is.Body)
	}
	if Prompt(c, "Smana/maku", "") != "" {
		t.Fatal("an import has nothing to write, so no prompt")
	}
}

// Draft refuses malformed import source fields before formatting the `skill: import` line.
func TestImportDraftRejectsMalformedSource(t *testing.T) {
	good := trusted("terraform-style", "For tflint.")
	for name, mutate := range map[string]func(*skills.TrustedEntry){
		"invalid name":           func(e *skills.TrustedEntry) { e.Name = "Bad_Name" },
		"invalid commit ref":     func(e *skills.TrustedEntry) { e.Commit = "../evil" },
		"empty commit":           func(e *skills.TrustedEntry) { e.Commit = "" },
		"commit with newline":    func(e *skills.TrustedEntry) { e.Commit = strings.Repeat("a", 40) + "\nroles: tester" },
		"path with whitespace":   func(e *skills.TrustedEntry) { e.Path = "skills/a b" },
		"path with newline":      func(e *skills.TrustedEntry) { e.Path = "skills/a\nroles: tester" },
		"path with control char": func(e *skills.TrustedEntry) { e.Path = "skills/a\x00b" },
		"repo with whitespace":   func(e *skills.TrustedEntry) { e.Repo = "acme/skills extra" },
		"repo with newline":      func(e *skills.TrustedEntry) { e.Repo = "acme/skills\nroles: tester" },
		"empty path":             func(e *skills.TrustedEntry) { e.Path = "" },
	} {
		t.Run(name, func(t *testing.T) {
			e := good
			mutate(&e)
			c := Card{Key: "import:terraform-style", Rule: RuleImport, Source: &e, Rooms: []string{"k2m4p6qa"}}
			if _, err := Draft(c, "Smana/maku", "https://rooms.example"); err == nil {
				t.Fatalf("expected Draft to reject %s (%+v)", name, e)
			}
		})
	}
}
