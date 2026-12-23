// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
)

// twoShadows are docs-links and docs in shadow: a relative retarget satisfies both.
func twoShadows() map[string]config.Class {
	out := twoPolicies()
	for name, cl := range out {
		cl.Live, cl.Shadow = false, true
		out[name] = cl
	}
	return out
}

// shadowMergedUnchanged is what the gate's own comments are worth to policy name's promotion, once a
// maintainer merged the pull request at the head they judged.
func shadowMergedUnchanged(g *rig, name string, cl config.Class) int {
	l := evidence.Logins{Factory: "factory[bot]", Merger: "merger[bot]", Maintainers: []string{"Smana"}}
	pr := evidence.PR{Number: 12, HeadRefOid: "abc", MergedBy: &evidence.Actor{Login: "Smana"}}
	for _, c := range g.f.Comments(12) {
		pr.Comments = append(pr.Comments, evidence.Comment{Author: evidence.Actor{Login: l.Factory}, Body: c})
	}
	return evidence.ShadowUnder([]evidence.PR{pr}, nil, name, "o/r", cl, nil, l).MergedUnchanged
}

// Every shadow policy that holds records its own would-merge under its own version, so a maintainer's
// unchanged merge counts for each, under either authority.
func TestEveryShadowPolicyRecordsItsOwnVersion(t *testing.T) {
	for name, authority := range map[string]bool{"central": false, "repository": true} {
		t.Run(name, func(t *testing.T) {
			classes := twoShadows()
			g := reviewedRig(t, classes, authority)
			g.changes(testFile, "[x](old.md)", "[x](new.md)")
			gens := map[string]int64{"docs-links": 4, "docs": 5}
			g.r.Cfg.Current().Generations = config.Generations{Repos: map[string]config.RepoGenerations{
				strings.ToLower(awaiting().Spec.Repository): {Repository: 7, Classes: map[string]config.ClassGeneration{
					"docs-links": {Policy: gens["docs-links"]}, "docs": {Policy: gens["docs"]}}}}}
			if authority {
				resolved := map[string]mergepolicy.Resolved{}
				for n, cl := range classes {
					gens[n] += 10 // the file's own bindings, not the central config's
					resolved[n] = mergepolicy.Resolved{Class: cl, PolicyGeneration: gens[n]}
				}
				g.r.Authority = func(string) (mergepolicy.Snapshot, error) { return snapshotOf(resolved), nil }
			}
			g.r.Decisions = &decision.Recorder{}
			tk := g.reconcile(t, "3buqdlot", 1)
			got := strings.Join(g.f.Comments(12), "\n")
			for n, cl := range classes {
				want := fmt.Sprintf(` class=%s decision=shadow:shadow_would_arm .* policygen=%d repogen=7 resolved=%s `, n, gens[n], config.ShortHash(config.ResolvedHash(cl)))
				if !regexp.MustCompile(want).MatchString(got) {
					t.Errorf("no record matches %q in:\n%s", want, got)
				}
				if c := shadowMergedUnchanged(g, n, cl); c != 1 {
					t.Errorf("%s: merged unchanged counts %d, want 1", n, c)
				}
				if d := g.r.Decisions.Latest(tk.Spec.Repository)[n]; d.Generation != gens[n] {
					t.Errorf("%s: the last decision has generation %d, want %d", n, d.Generation, gens[n])
				}
			}
		})
	}
}

// A shadow policy beside the one that decided, whose diff changes a path it asks a maintainer about,
// records that, and it is no agreed decision.
func TestAShadowBesideTheDecisionKeepsItsOwnReason(t *testing.T) {
	classes := twoShadows()
	docs := classes["docs"]
	docs.RequiresApproval = []config.ApprovalLeaf{{ChangedFiles: []string{`^website/`}}}
	classes["docs"] = docs
	g := reviewedRig(t, classes, false)
	g.changes(testFile, "[x](old.md)", "[x](new.md)")
	g.reconcile(t, "3buqdlot", 1)
	got := strings.Join(g.f.Comments(12), "\n")
	for _, want := range []string{" class=docs-links decision=shadow:shadow_would_arm ", " class=docs decision=shadow:shadow_would_require_approval "} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if c := shadowMergedUnchanged(g, "docs", docs); c != 0 {
		t.Errorf("docs counts %d agreed decisions, want 0", c)
	}
}

// A would-merge is recorded for a head only the factory pushed to, so for a shadow policy beside a
// live one at its day as for one alone.
func TestAShadowBesideTheDecisionNeedsTheFactorysPush(t *testing.T) {
	for name, c := range map[string]struct {
		actor string
		want  int
	}{"the factory's push": {"ogenki-agents[bot]", 1}, "a human's push": {"Smana", 0}} {
		t.Run(name, func(t *testing.T) {
			classes := twoPolicies()
			docs := classes["docs"]
			docs.Live, docs.Shadow = false, true
			classes["docs"] = docs
			g := reviewedRig(t, classes, false)
			g.capDocsLinks()
			g.changes(testFile, "[x](old.md)", "[x](new.md)")
			pr, err := g.f.PullRequest(t.Context(), 12)
			if err != nil {
				t.Fatal(err)
			}
			g.f.SetActivity(pr.HeadRef, forge.Push{Type: "push", Actor: c.actor, Before: "c1", After: "abc"},
				forge.Push{Type: "branch_creation", Actor: "ogenki-agents[bot]", After: "c1"})
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Reason != "auto_merge_cap" {
				t.Fatalf("%s %s, want auto_merge_cap", tk.Status.Phase, tk.Status.Reason)
			}
			got := strings.Join(g.f.Comments(12), "\n")
			if n := strings.Count(got, " class=docs decision=shadow:"); n != c.want || shadowMergedUnchanged(g, "docs", docs) != c.want {
				t.Fatalf("%d shadow records, %d agreed decisions, want %d in:\n%s", n, shadowMergedUnchanged(g, "docs", docs), c.want, got)
			}
		})
	}
}
