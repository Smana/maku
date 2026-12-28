// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/issuebody"
)

func changedFiles(paths ...string) []forge.FileStat {
	var out []forge.FileStat
	for i, p := range paths {
		out = append(out, forge.FileStat{Path: p, Status: "modified", Additions: 10 * (i + 1), Deletions: i})
	}
	return out
}

func TestLookFirstBlock(t *testing.T) {
	const title = "**Where to look first**\n\n"
	for name, tc := range map[string]struct {
		stats []forge.FileStat
		scope issuebody.IssueScope
		tests []string
		want  string
	}{
		"nothing to say": {stats: changedFiles("docs/a.md"), want: ""},
		"outside a scope of paths": {
			stats: changedFiles("internal/store/a_test.go", "internal/store/a.go", "go.mod"),
			scope: issuebody.IssueScope{Touches: []string{"`internal/store/`"}},
			want:  title + "- Outside the issue's scope: `go.mod`\n- Largest change: `go.mod` (+30 −2)",
		},
		"extensionless root file counts as a scope path": {
			stats: changedFiles("Makefile", "cmd/main.go"),
			scope: issuebody.IssueScope{Touches: []string{"`Makefile`"}},
			want:  title + "- Outside the issue's scope: `cmd/main.go`\n- Code changed and no test did\n- Largest change: `cmd/main.go` (+20 −1)",
		},
		"a scope in words says nothing about paths": {
			stats: changedFiles("a_test.go"), scope: issuebody.IssueScope{Touches: []string{"internal/", "the login page"}}, want: "",
		},
		"a leave-alone path": {
			stats: changedFiles("web/a.test.ts"), scope: issuebody.IssueScope{Leave: []string{"web", "web/**"}},
			want: title + "- In a path the issue says to leave alone: `web/a.test.ts`",
		},
		"code and no test":         {stats: changedFiles("cmd/main.go"), want: title + "- Code changed and no test did"},
		"a manifest needs no test": {stats: changedFiles("deploy/app.yaml"), want: ""},
		"declared test paths decide": {
			stats: changedFiles("main.go", "checks/a.go"), tests: []string{"checks/"}, want: title + "- Largest change: `checks/a.go` (+20 −1)",
		},
		"the largest skips what a machine wrote": {
			stats: changedFiles("a_test.go", "a.go", "go.sum", "vendor/x/y.go", "zz_generated.deepcopy.go"), want: title + "- Largest change: `a.go` (+20 −1)",
		},
		"single human file plus lockfile emits no largest change": {
			stats: changedFiles("a.go", "go.sum"), want: title + "- Code changed and no test did",
		},
		"five files, then a count": {
			stats: changedFiles("a.md", "b.md", "c.md", "d.md", "e.md", "f.md", "g.md"), scope: issuebody.IssueScope{Touches: []string{"docs/"}},
			want: title + "- Outside the issue's scope: `a.md`, `b.md`, `c.md`, `d.md`, `e.md` and 2 more\n- Largest change: `g.md` (+70 −6)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := lookFirstBlock(tc.stats, tc.scope, tc.tests); got != tc.want {
				t.Fatalf("got\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

func TestLookFirstCannotWriteMarkdown(t *testing.T) {
	got := lookFirstBlock(changedFiles("a.go", "x`\n[click](https://evil.example) .go"), issuebody.IssueScope{}, nil)
	if strings.Count(got, "`") != 2 || strings.Contains(got, "\n[") {
		t.Fatalf("got %q", got)
	}
}

func TestLookFirstLineByteClamp(t *testing.T) {
	longPath := "internal/" + strings.Repeat("a", 600) + ".go"
	lines := lookFirstLines(changedFiles(longPath, "b.go"), issuebody.IssueScope{Touches: []string{"docs/"}}, nil)
	if len(lines) == 0 {
		t.Fatal("expected look-first lines")
	}
	for i, line := range lines {
		if len(line) > envelope.MaxLookFirstBytes {
			t.Errorf("line[%d] exceeds %d bytes: len=%d", i, envelope.MaxLookFirstBytes, len(line))
		}
	}
}

// The hand-off of an agent's pull request says where to look, once, under its own words,
// and caches the same lines for TaskFacts / summary/v1.
func TestTheHandOffSaysWhereToLookFirst(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.f.SetChecks(12, green("PENDING"))
	g.f.SetPullFiles(12, forge.FilePatch{Path: "cmd/main.go", Status: "modified", Additions: 12, Deletions: 3},
		forge.FilePatch{Path: "README.md", Status: "modified", Additions: 1})
	tk := g.reconcile(t, "3buqdlot", 2)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	body := strings.Join(append(eventCommentBodies(g.f, 7), eventCommentBodies(g.f, 12)...), "\n")
	want := "**Where to look first**\n\n- Code changed and no test did\n- Largest change: `cmd/main.go` (+12 −3)"
	if strings.Count(body, want) != 1 {
		t.Fatalf("want once:\n%s\nin:\n%s", want, body)
	}
	if f := g.r.factsForCtx(t.Context(), g.r.Cfg.Current(), tk); f.PR == nil || len(f.PR.LookFirst) != 2 {
		t.Fatalf("expected 2 LookFirst lines in TaskFacts, got %+v", f.PR)
	}
	// Cache miss (as after a restart) lazily reloads from the merger, and ended tasks ignore LookFirst in factsKey.
	g.r.lookFirsts.forget(tk.Name)
	f := g.r.factsForCtx(t.Context(), g.r.Cfg.Current(), tk)
	if f.PR == nil || len(f.PR.LookFirst) != 2 {
		t.Fatalf("expected lazy reload of 2 LookFirst lines, got %+v", f.PR)
	}
	endedWith := f
	endedWith.Phase = v1alpha1.PhaseDone
	endedWithout := endedWith
	prCopy := *endedWithout.PR
	prCopy.LookFirst = nil
	endedWithout.PR = &prCopy
	if factsKey(endedWith) != factsKey(endedWithout) {
		t.Fatal("ended task factsKey must ignore PR.LookFirst")
	}
}
