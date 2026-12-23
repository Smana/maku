// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
)

// twoPolicies are docs-links (a shape, one merge a day) and docs (prose), both live.
func twoPolicies() map[string]config.Class {
	return map[string]config.Class{
		"docs-links": {Live: true, DiffShape: "links-only", AllowedFiles: []string{`^.+\.md$`}, MaxModifiedLines: 20, MaxPerDay: 1},
		"docs":       {Live: true, AllowedFiles: []string{`^.+\.md$`}, MaxModifiedLines: 100},
	}
}

// reviewedRig is a reviewed task under classes, whose pull request rewords a page: prose, which
// docs-links refuses. authority reads the classes from the repository's own policy file.
func reviewedRig(t *testing.T, classes map[string]config.Class, authority bool) *rig {
	t.Helper()
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	if authority {
		resolved := map[string]mergepolicy.Resolved{}
		for name, cl := range classes {
			resolved[name] = mergepolicy.Resolved{Class: cl}
		}
		g = cutOverRig(t, snapshotOf(resolved), nil)
	} else {
		g.r.Cfg.Current().Repositories[0].Classes = classes
	}
	g.f.SetChecks(12, green("SUCCESS"))
	g.changes(testFile, "old prose", "new prose")
	ended := metav1.NewTime(now.Add(-20 * time.Minute))
	g.patch(t, func(tk *v1alpha1.Task) {
		tk.Spec.PredictedClass, tk.Spec.Template = "review", "pair"
		tk.Status.Verdict = "approve"
		tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: "rev00001", Role: "reviewer", Trigger: "review", Verdict: "approve", HeadSHA: "abc", Finished: &ended})
	})
	return g
}

// changes makes the pull request modify one line of one file.
func (g *rig) changes(path, from, to string) {
	g.f.SetFiles(map[string]string{path: from}, map[string]string{path: to})
	g.f.SetFileStats(forge.FileStat{Path: path, Status: "modified", Additions: 1, Deletions: 1})
}

// pauseDocsLinks opens docs-links' breaker: one of its merges was reverted. capDocsLinks fills its day.
func (g *rig) pauseDocsLinks() {
	g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedBy: "ogenki-agent-merger[bot]", MergedAt: now.Add(-48 * time.Hour), Labels: []string{AutoMergedLabel("docs-links")}})
	g.f.SetPR(forge.PR{Number: 30, State: "MERGED", MergedAt: now.Add(-47 * time.Hour), Labels: []string{RevertOfLabel(9)}})
}

func (g *rig) capDocsLinks() {
	g.f.SetPR(forge.PR{Number: 9, State: "MERGED", MergedBy: "ogenki-agent-merger[bot]", MergedAt: now.Add(-time.Hour), Labels: []string{AutoMergedLabel("docs-links")}})
}

// No policy decides on a diff it has not read: a paused or capped policy whose conditions refuse the
// diff leaves it to the policy they hold for, or to no policy, under either authority.
func TestAPolicyThatRefusesTheDiffHoldsNothing(t *testing.T) {
	stop := map[string]func(*rig){"paused": (*rig).pauseDocsLinks, "at its day": (*rig).capDocsLinks}
	for name, blocked := range stop {
		for _, authority := range []bool{false, true} {
			where := map[bool]string{false: "central", true: "repository"}[authority]
			t.Run(name+"/"+where+"/prose merges under docs", func(t *testing.T) {
				g := reviewedRig(t, twoPolicies(), authority)
				blocked(g)
				tk := g.reconcile(t, "3buqdlot", 1)
				if tk.Status.Phase != v1alpha1.PhaseAutoMerging || classOf(tk) != "docs" || len(g.f.Armed()) != 1 {
					t.Fatalf("%s %s under %q, armed %v", tk.Status.Phase, tk.Status.Reason, classOf(tk), g.f.Armed())
				}
			})
			t.Run(name+"/"+where+"/a code change is no policy's", func(t *testing.T) {
				g := reviewedRig(t, twoPolicies(), authority)
				blocked(g)
				g.changes("cmd/main.go", "a", "b")
				tk := g.reconcile(t, "3buqdlot", 1)
				if tk.Status.Reason != reasonNoPolicy || tk.Status.PullRequest.Policy != "" {
					t.Fatalf("%s %s under %q", tk.Status.Phase, tk.Status.Reason, tk.Status.PullRequest.Policy)
				}
			})
		}
	}
}

// A maintainer's merge of a change docs-links never held for says nothing about docs-links, so its
// breaker stays open.
func TestAnUnrelatedMergeLeavesTheBreakerOpen(t *testing.T) {
	for name, change := range map[string]func(*rig){
		"a code change":      func(g *rig) { g.changes("cmd/main.go", "a", "b") },
		"a diff too large":   func(g *rig) { g.f.SetDiffError(forge.ErrDiffTooLarge) },
		"an unreadable diff": func(g *rig) { g.f.SetDiffError(forge.ErrNotAFile) },
	} {
		t.Run(name, func(t *testing.T) {
			classes := twoPolicies()
			delete(classes, "docs")
			g := reviewedRig(t, classes, false)
			g.pauseDocsLinks()
			change(g)
			cfg := g.r.Cfg.Current()
			rc := &cfg.Repositories[0]
			rc.Merge.Breaker = config.Breaker{Window: 1, MaxReverts: 1}
			g.reconcile(t, "3buqdlot", 1)
			pr, err := g.f.PullRequest(t.Context(), 12)
			if err != nil {
				t.Fatal(err)
			}
			pr.State, pr.MergedBy, pr.MergedAt, pr.MergeCommitSHA = "MERGED", "Smana", now, "m1"
			g.f.SetPR(pr)
			if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Phase != v1alpha1.PhaseDone {
				t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
			}
			if open, err := g.r.paused(t.Context(), cfg, rc, "docs-links"); err != nil || !open {
				t.Fatalf("docs-links' breaker is open: %v (%v)", open, err)
			}
		})
	}
}

// No would-merge is recorded on a diff nobody read: with docs-links at its day, a shadow docs says
// nothing of a code change, and says it on the prose it does hold for.
func TestAShadowRecordAlwaysCountsItsDiff(t *testing.T) {
	for name, c := range map[string]struct {
		path string
		want string
	}{
		"a code change": {"cmd/main.go", "decision=human:no_policy_matched files=1/0 lines=2/0 "},
		"prose":         {testFile, "class=docs decision=shadow:shadow_would_arm files=1/0 lines=2/100 "},
	} {
		t.Run(name, func(t *testing.T) {
			classes := twoPolicies()
			docs := classes["docs"]
			docs.Live, docs.Shadow = false, true
			classes["docs"] = docs
			g := reviewedRig(t, classes, false)
			g.capDocsLinks()
			g.changes(c.path, "a", "b")
			g.reconcile(t, "3buqdlot", 1)
			got := strings.Join(g.f.Comments(12), "\n")
			if !strings.Contains(got, c.want) || strings.Contains(got, "files=-") {
				t.Fatalf("want %q and no files=- in:\n%s", c.want, got)
			}
		})
	}
}

// An unread diff leaves every decision a policy made provisional, and only those: a decision of the
// rows no policy changes stands without it.
func TestAPolicysDecisionOnAnUnreadDiffIsProvisional(t *testing.T) {
	for name, c := range map[string]struct {
		tweak  func(*ArmInputs)
		reason string
		judged bool
	}{
		"arm":             {func(*ArmInputs) {}, "", true},
		"shadow":          {func(in *ArmInputs) { shadowOnly(in, "docs"); shadowOnly(in, "docs-links") }, "shadow_would_arm", true},
		"paused":          {func(in *ArmInputs) { in.PausedByClass = map[string]bool{"docs-links": true} }, "class_paused", true},
		"at its day":      {func(in *ArmInputs) { in.ArmedByClass = map[string]int{"docs-links": 1} }, "auto_merge_cap", true},
		"a missing stage": {func(in *ArmInputs) { needsTests(in, "docs"); needsTests(in, "docs-links") }, reasonNoPolicy, true},
		"no verdict": {func(in *ArmInputs) {
			delete(in.Cfg.Repositories[0].Classes, "docs-links")
			in.Task.Spec.Template, in.Task.Status.Verdict, in.Verifiers = "solo", "", nil
		}, reasonNoPolicy, true},
		"no candidate":     {func(in *ArmInputs) { clear(in.Cfg.Repositories[0].Classes) }, reasonNoPolicy, false},
		"head not known":   {func(in *ArmInputs) { in.ReportedHead = "" }, "head_unreported", false},
		"required CI runs": {func(in *ArmInputs) { in.Checks.Runs[0].State = "PENDING" }, "ci_pending", false},
	} {
		t.Run(name, func(t *testing.T) {
			in := selectInputs()
			in.DiffRead, in.Stats, in.Files.Base, in.Files.Head = false, nil, nil, nil
			c.tweak(&in)
			if d := DecideArm(in); d.Reason != c.reason || d.Judged != c.judged {
				t.Fatalf("%s:%s judged %v, want %s judged %v", d.Verdict, d.Reason, d.Judged, c.reason, c.judged)
			}
		})
	}
}

func needsTests(in *ArmInputs, name string) {
	setClass(in, name, func(cl *config.Class) { cl.Requires = []string{"tests"} })
}

// An adopted pull request waits days for its release age: a diff its class refuses is handed off now,
// not once the age has passed.
func TestAnAdoptedWaitIsJudgedOnItsDiff(t *testing.T) {
	g := adoptRig(t)
	g.setStatus(30, ageCheck, "PENDING", bot)
	g.f.SetFileStats(forge.FileStat{Path: depFile, Status: "modified", Additions: 400, Deletions: 400})
	tk := g.reconcile(t, adoptTask, 1)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "patch_too_large" {
		t.Fatalf("%s %s, want AwaitingHuman patch_too_large", tk.Status.Phase, tk.Status.Reason)
	}
}

// diffReads counts the reads of the pull request's diff.
type diffReads struct {
	forge.Merger
	n *int
}

func (m diffReads) Diff(ctx context.Context, base, head string) (forge.Diff, error) {
	*m.n++
	return m.Merger.Diff(ctx, base, head)
}

// A task waiting on a check is polled every pass, and its head's diff is read once: again only for a
// new head, and for the arm, which never decides on a kept diff.
func TestAWaitingTaskReadsItsDiffOnce(t *testing.T) {
	classes := twoPolicies()
	docs := classes["docs"]
	docs.HoldoutChecks = []string{"Never reported"}
	classes["docs"] = docs
	g := reviewedRig(t, classes, false)
	reads := 0
	g.r.Merger = diffReads{Merger: g.f, n: &reads}
	if tk := g.reconcile(t, "3buqdlot", 4); tk.Status.Reason != "holdout_pending" || reads != 1 {
		t.Fatalf("%s %s after %d reads, want holdout_pending after 1", tk.Status.Phase, tk.Status.Reason, reads)
	}
	checks := green("SUCCESS")
	checks.Runs = append(checks.Runs, forge.Check{Name: "Never reported", State: "SUCCESS", App: forge.ActionsApp, Conclusion: "SUCCESS"})
	g.f.SetChecks(12, checks)
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging || reads != 2 {
		t.Fatalf("%s %s after %d reads, want an arm on a second read", tk.Status.Phase, tk.Status.Reason, reads)
	}
}

// The cache is bounded in entries and in bytes: the oldest head goes first, and the newest stays
// whatever its size, so the task that just read it does not read it on every pass.
func TestTheDiffCacheIsBounded(t *testing.T) {
	var c diffCache
	big := forge.Diff{Head: map[string]string{"a.md": strings.Repeat("x", diffCacheBytes+1)}}
	c.put("small", forge.Diff{Head: map[string]string{"a.md": "x"}})
	c.put("big", big)
	if _, ok := c.get("small"); ok {
		t.Fatal("the oldest entry stays past the byte bound")
	}
	if _, ok := c.get("big"); !ok {
		t.Fatal("the newest entry is kept whatever its size")
	}
	for i := range diffCacheEntries + 1 {
		c.put(strings.Repeat("h", i+1), forge.Diff{})
	}
	if _, ok := c.get("h"); ok || len(c.items) != diffCacheEntries || c.bytes != 0 {
		t.Fatalf("%d entries, %d bytes", len(c.items), c.bytes)
	}
}
