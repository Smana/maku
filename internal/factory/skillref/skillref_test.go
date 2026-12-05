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
