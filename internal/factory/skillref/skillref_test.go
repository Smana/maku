// SPDX-License-Identifier: Apache-2.0

package skillref

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestCites(t *testing.T) {
	md := "Read `docs/release.md` and `./CHANGELOG.md`, then run `task release:notes`.\n" +
		"Do not make sure of anything with prose: make sure.\n" +
		"```bash\nmake lint\ntask --list\nbash /workspace/skills/x/check.sh\n```\n" +
		"Ignore `https://example.com/a.md`, `v1.2.3`, `--flag`, `/etc/passwd`, `../up.md` and `docs/release.md` again.\n"
	want := []Cite{
		{KindPath, "docs/release.md"}, {KindPath, "CHANGELOG.md"}, {KindTask, "release:notes"}, {KindMake, "lint"},
	}
	if got := Cites(md); !reflect.DeepEqual(got, want) {
		t.Fatalf("Cites = %+v\nwant %+v", got, want)
	}
	if got := Cites("see `a/b.md`", "", "again `a/b.md`"); !reflect.DeepEqual(got, []Cite{{KindPath, "a/b.md"}}) {
		t.Fatalf("several texts are one deduplicated list: %+v", got)
	}
}

func TestCitesIsBounded(t *testing.T) {
	var b strings.Builder
	for i := range 100 {
		b.WriteString("`d/f" + strings.Repeat("x", i) + ".md` ")
	}
	if got := Cites(b.String()); len(got) != MaxCites {
		t.Fatalf("%d cites, want %d", len(got), MaxCites)
	}
}

type mapSource map[string]string

func (m mapSource) Exists(_ context.Context, p string) (bool, error) {
	if p == "boom" {
		return false, errors.New("read failed")
	}
	_, ok := m[p]
	return ok, nil
}

func (m mapSource) Text(_ context.Context, p string) (string, bool, error) {
	s, ok := m[p]
	return s, ok, nil
}

func TestCheck(t *testing.T) {
	src := mapSource{
		"docs/release.md": "x",
		"Taskfile.yml":    "version: '3'\nincludes:\n  ui: ./web/Taskfile.yml\ntasks:\n  release:notes:\n    cmds: [echo]\n  check: {}\n",
		"Makefile":        "lint:\n\techo\n",
	}
	got := Check(t.Context(), src, []Cite{
		{KindPath, "docs/release.md"}, {KindPath, "docs/gone.md"}, {KindPath, "boom"},
		{KindTask, "release:notes"}, {KindTask, "ui:build"}, {KindTask, "deploy"},
		{KindMake, "lint"}, {KindMake, "test"},
	})
	want := []Result{
		{Cite: Cite{KindPath, "docs/release.md"}, Found: true}, {Cite: Cite{KindPath, "docs/gone.md"}},
		{Cite: Cite{KindPath, "boom"}, Unchecked: true},
		{Cite: Cite{KindTask, "release:notes"}, Found: true}, {Cite: Cite{KindTask, "ui:build"}, Found: true},
		{Cite: Cite{KindTask, "deploy"}},
		{Cite: Cite{KindMake, "lint"}, Found: true}, {Cite: Cite{KindMake, "test"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Check = %+v\nwant %+v", got, want)
	}
	if got := Check(t.Context(), mapSource{}, []Cite{{KindTask, "x"}}); !got[0].Unchecked {
		t.Fatalf("no Taskfile: %+v, want unchecked", got)
	}
}

func TestCheckResolvesSkillLocalPaths(t *testing.T) {
	src := mapSource{
		".agents/skills/chart-bump/scripts/check.sh":     "#!/bin/sh\n",
		".agents/skills/chart-bump/references/values.md": "# Values\n",
		".agents/skills/chart-bump/assets/template.yaml": "kind: ConfigMap\n",
		".agents/skills/chart-bump/docs/other.md":        "not a skill-local subdir\n",
	}
	cites := []Cite{
		{KindPath, "scripts/check.sh"},
		{KindPath, "references/values.md"},
		{KindPath, "assets/template.yaml"},
		{KindPath, "scripts/missing.sh"},
		{KindPath, "docs/other.md"},
	}
	got := Check(t.Context(), src, cites, ".agents/skills/chart-bump")
	want := []Result{
		{Cite: Cite{KindPath, "scripts/check.sh"}, Found: true},
		{Cite: Cite{KindPath, "references/values.md"}, Found: true},
		{Cite: Cite{KindPath, "assets/template.yaml"}, Found: true},
		{Cite: Cite{KindPath, "scripts/missing.sh"}},
		{Cite: Cite{KindPath, "docs/other.md"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Check = %+v\nwant %+v", got, want)
	}
}

func TestRender(t *testing.T) {
	out := Render(strings.Repeat("ab", 20), []Result{
		{Cite: Cite{KindPath, "docs/release.md"}, Found: true}, {Cite: Cite{KindTask, "deploy"}},
		{Cite: Cite{KindPath, "boom"}, Unchecked: true},
	}, []string{"go.mod"})
	for _, want := range []string{
		"`abababababab`", "| `docs/release.md` | path | found |", "| `task deploy` | task | missing |",
		"| `boom` | path | not checked |", "`go.mod`", "does not block",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Render lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(Render("abc", nil, nil), "cites no repository path") {
		t.Error("no cites says so")
	}
}

// A path that path.Clean changes is not cited: a doubled slash, a dot segment or a parent hop.
func TestCitesSkipsAnUncleanPath(t *testing.T) {
	for _, span := range []string{"a//b.md", "a/../b.md", "a/./b.md", "../b.md", "a/b/../../../c.md"} {
		if got := Cites("see `" + span + "`"); len(got) != 0 {
			t.Errorf("%q cited as %+v", span, got)
		}
	}
}

// Untrusted text stays inside its code span and its table cell: a pipe, a backtick or a line break
// in a cite or a path neither opens a cell nor ends the span or the row.
func TestRenderKeepsHostileTextInert(t *testing.T) {
	hostile := []string{"a|b.md", "a`b.md", "a\nb.md", "a\r\n| x | y | z |"}
	var results []Result
	for _, v := range hostile {
		results = append(results, Result{Cite: Cite{KindPath, v}})
	}
	out := Render("abc", results, hostile)
	lines := strings.Split(out, "\n")
	rows := 0
	for _, l := range lines {
		if !strings.HasPrefix(l, "| ") || strings.HasPrefix(l, "| Cited") {
			continue
		}
		rows++
		if n := strings.Count(l, "|"); n != 4 {
			t.Errorf("row %q has %d pipes, want 4", l, n)
		}
		if n := strings.Count(l, "`"); n != 2 {
			t.Errorf("row %q has %d backticks, want 2", l, n)
		}
	}
	if rows != len(hostile) {
		t.Fatalf("%d rows, want %d:\n%s", rows, len(hostile), out)
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "Files outside") && strings.Count(l, "`")%2 != 0 {
			t.Errorf("outside line %q has an odd number of backticks", l)
		}
	}
}

// A pull request that changes thousands of files outside a skill directory lists the first
// MaxOutside, then how many more, each clipped: the comment stays far below GitHub's 65,536
// characters even with MaxCites rows.
func TestRenderBoundsTheOutsideList(t *testing.T) {
	outside := make([]string, 5000)
	for i := range outside {
		outside[i] = strings.Repeat("d/", 1000) + "f" + strings.Repeat("x", i%7) + ".go"
	}
	results := make([]Result, MaxCites)
	for i := range results {
		results[i] = Result{Cite: Cite{KindPath, strings.Repeat("p", 199) + string(rune('a'+i%26))}}
	}
	out := Render(strings.Repeat("a", 40), results, outside)
	if len(out) > 32<<10 {
		t.Fatalf("comment is %d bytes", len(out))
	}
	if want := "and 4980 more"; !strings.Contains(out, want) {
		t.Fatalf("lacks %q", want)
	}
	if strings.Count(out, "`d/d/") != MaxOutside {
		t.Fatalf("%d listed, want %d", strings.Count(out, "`d/d/"), MaxOutside)
	}
}
