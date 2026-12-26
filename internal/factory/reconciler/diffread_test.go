// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"slices"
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
				if tk.Status.Reason != reasonNoPolicy || tk.Status.PullRequest.Policy != v1alpha1.PolicyNone {
					t.Fatalf("%s %s under %q", tk.Status.Phase, tk.Status.Reason, tk.Status.PullRequest.Policy)
				}
			})
		}
	}
}

// A maintainer's merge counts for the policy that decided the pull request, whatever class triage
// predicted. One no policy decided says nothing about any, so the breaker of docs-links stays open.
func TestAMergeCountsForThePolicyThatDecided(t *testing.T) {
	retarget := func(g *rig) { g.changes(testFile, "[x](old.md)", "[x](new.md)") }
	for name, c := range map[string]struct {
		change func(*rig)
		open   bool
	}{
		"a code change":      {func(g *rig) { g.changes("cmd/main.go", "a", "b") }, true},
		"a diff too large":   {func(g *rig) { retarget(g); g.unreadable(forge.ErrDiffTooLarge) }, true},
		"an unreadable diff": {func(g *rig) { retarget(g); g.unreadable(forge.ErrNotAFile) }, true},
		"required CI runs": {func(g *rig) {
			retarget(g)
			g.f.SetChecks(12, ciRunning())
		}, true},
		"a retarget": {retarget, false},
	} {
		for _, predicted := range []string{"review", "docs-links"} {
			for _, approved := range []bool{false, true} {
				if approved && name == "required CI runs" {
					continue // no approval merges a pull request whose CI runs
				}
				by := map[bool]string{false: "by hand", true: "on an approval"}[approved]
				t.Run(name+"/"+predicted+"/"+by, func(t *testing.T) {
					classes := twoPolicies()
					delete(classes, "docs")
					g := reviewedRig(t, classes, false)
					g.patch(t, func(tk *v1alpha1.Task) { tk.Spec.PredictedClass = predicted })
					g.pauseDocsLinks()
					c.change(g)
					cfg := g.r.Cfg.Current()
					rc := &cfg.Repositories[0]
					rc.Merge.Breaker, rc.Merge.ApproveToMerge = config.Breaker{Window: 1, MaxReverts: 1}, approved
					pr, err := g.f.PullRequest(t.Context(), 12)
					if err != nil {
						t.Fatal(err)
					}
					pr.MergedBy = "Smana"
					if approved { // before the gate decided: no earlier hand-off named a policy
						pr.MergedBy = "ogenki-agent-merger[bot]"
						pr.Reviews = []forge.Review{{ID: 1, Author: "Smana", State: "APPROVED", Commit: "abc", At: now}}
						g.f.SetPR(pr)
						g.approvalSettles()
					}
					if tk := g.reconcile(t, "3buqdlot", 1); approved != (tk.Status.PullRequest.MergedHow == "approved") {
						t.Fatalf("%s %s %+v", tk.Status.Phase, tk.Status.Reason, tk.Status.PullRequest)
					}
					pr.State, pr.MergedAt, pr.MergeCommitSHA = "MERGED", now, "m1"
					g.f.SetPR(pr)
					if tk := g.reconcile(t, "3buqdlot", 2); tk.Status.Phase != v1alpha1.PhaseDone {
						t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
					}
					if open, err := g.r.paused(t.Context(), cfg, rc, "docs-links"); err != nil || open != c.open {
						t.Fatalf("docs-links' breaker is open: %v (%v), want %v", open, err, c.open)
					}
					if labelled := slices.Contains(g.f.Added(12), MergedLabel("docs-links")); labelled && c.open {
						t.Fatal("the merge is labelled as docs-links'")
					}
				})
			}
		}
	}
}

// unreadable makes the diff fail with err; GitHub's list of the pull request's files still reads.
func (g *rig) unreadable(err error) {
	g.f.SetDiffError(err)
	g.f.SetPullFiles(12, forge.FilePatch{Path: testFile, Status: "modified"})
}

// GitHub's list of a diff too large to read has no line counts, so no policy's caps were checked: the
// approved merge counts for none.
func TestAnApprovalOfAnUnreadDiffNamesNoPolicy(t *testing.T) {
	classes := twoPolicies()
	delete(classes, "docs-links")
	g := reviewedRig(t, classes, false)
	g.unreadable(forge.ErrDiffTooLarge)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	pr, err := g.f.PullRequest(t.Context(), 12)
	if err != nil {
		t.Fatal(err)
	}
	pr.Reviews = []forge.Review{{ID: 1, Author: "Smana", State: "APPROVED", Commit: "abc", At: now}}
	g.f.SetPR(pr)
	g.approvalSettles()
	if ref := g.reconcile(t, "3buqdlot", 1).Status.PullRequest; ref.MergedHow != "approved" || ref.Policy != v1alpha1.PolicyNone {
		t.Fatalf("merged %q under %q", ref.MergedHow, ref.Policy)
	}
}

// ciRunning is every check green but one required run still going.
func ciRunning() forge.Checks {
	checks := green("SUCCESS")
	checks.Runs[0].State, checks.Runs[0].Conclusion = "PENDING", ""
	return checks
}

// Whatever came before the merge the factory made, its revert opens the breaker of the policy that
// decided it, triage's class or not. Every state goes through the API server: the merge is written as a
// patch, which leaves out a field that is empty on both sides.
func TestARevertedMergeOpensItsPolicysBreaker(t *testing.T) {
	wait := func(t *testing.T, g *rig) {
		g.f.SetChecks(12, ciRunning())
		if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != "ci_pending" || tk.Status.PullRequest.Policy != v1alpha1.PolicyNone {
			t.Fatalf("%s %s under %q", tk.Status.Phase, tk.Status.Reason, tk.Status.PullRequest.Policy)
		}
		g.f.SetChecks(12, green("SUCCESS"))
	}
	pull := func(t *testing.T, g *rig, edit func(*forge.PR)) {
		pr, err := g.f.PullRequest(t.Context(), 12)
		if err != nil {
			t.Fatal(err)
		}
		edit(&pr)
		g.f.SetPR(pr)
	}
	restart := func(g *rig) { g.r.ledger, g.r.diffs = mergeLedger{}, diffCache{} }
	for name, before := range map[string]func(*testing.T, *rig){
		"a wait": wait,
		"a wait and a restart": func(t *testing.T, g *rig) {
			wait(t, g)
			restart(g)
		},
		"a wait and a hand-off": func(t *testing.T, g *rig) {
			wait(t, g)
			pull(t, g, func(pr *forge.PR) { pr.Labels = []string{LabelHold} })
			if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != "held" {
				t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
			}
			restart(g)
			pull(t, g, func(pr *forge.PR) { pr.Labels = nil })
			g.f.SetEvents(12, forge.LabelEvent{Actor: "Smana", Label: LabelHold, At: now.Add(-time.Minute), Removed: true})
			if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAwaitingCI {
				t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
			}
		},
		"a wait and an approval": func(t *testing.T, g *rig) {
			wait(t, g)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
			pull(t, g, func(pr *forge.PR) {
				pr.Reviews = []forge.Review{{ID: 1, Author: "Smana", State: "APPROVED", Commit: "abc", At: now}}
			})
			g.approvalSettles()
		},
	} {
		for _, predicted := range []string{"docs-links", "review"} {
			t.Run(name+"/"+predicted, func(t *testing.T) {
				classes := twoPolicies()
				delete(classes, "docs")
				g := reviewedRig(t, classes, false)
				g.patch(t, func(tk *v1alpha1.Task) { tk.Spec.PredictedClass = predicted })
				g.changes(testFile, "[x](old.md)", "[x](new.md)")
				before(t, g)
				if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAutoMerging || tk.Status.PullRequest.Policy != "docs-links" {
					t.Fatalf("%s %s under %q, want docs-links", tk.Status.Phase, tk.Status.Reason, tk.Status.PullRequest.Policy)
				}
				pull(t, g, func(pr *forge.PR) {
					pr.State, pr.MergedBy, pr.MergedAt, pr.MergeCommitSHA = "MERGED", "ogenki-agent-merger[bot]", now, "m1"
				})
				g.reconcile(t, "3buqdlot", 1)
				g.revertOpensDocsLinks(t)
			})
		}
	}
}

// revertOpensDocsLinks has a maintainer revert the task's merge, and reads docs-links' breaker.
func (g *rig) revertOpensDocsLinks(t *testing.T) {
	t.Helper()
	cfg := g.r.Cfg.Current()
	if open, err := g.r.paused(t.Context(), cfg, &cfg.Repositories[0], "docs-links"); err != nil || open {
		t.Fatalf("open before the revert: %v (%v)", open, err)
	}
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), keyFor("3buqdlot"), &tk); err != nil {
		t.Fatal(err)
	}
	tk.Annotations = map[string]string{v1alpha1.AnnotationRevert: "label"}
	if err := g.c.Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseReverted {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
	if open, err := g.r.paused(t.Context(), cfg, &cfg.Repositories[0], "docs-links"); err != nil || !open {
		t.Fatalf("docs-links' breaker is open: %v (%v), want true", open, err)
	}
}

// The merge landed and its write was lost, so the task still holds the wait's mark: the factory's own
// merge counts all the same, for triage's class.
func TestAMergeWhoseWriteWasLostStillCounts(t *testing.T) {
	g := reviewedRig(t, twoPolicies(), false)
	g.patch(t, func(tk *v1alpha1.Task) {
		tk.Spec.PredictedClass, tk.Status.PullRequest.Policy = "docs-links", v1alpha1.PolicyNone
	})
	pr, err := g.f.PullRequest(t.Context(), 12)
	if err != nil {
		t.Fatal(err)
	}
	pr.State, pr.MergedBy, pr.MergedAt, pr.MergeCommitSHA = "MERGED", "ogenki-agent-merger[bot]", now, "m1"
	g.f.SetPR(pr)
	g.reconcile(t, "3buqdlot", 1)
	g.revertOpensDocsLinks(t)
}

// A repository policy that cannot be read decides nothing: its hand-off names triage's class, and the
// merge counts for none.
func TestAnInvalidPolicyFileNamesNoPolicy(t *testing.T) {
	in, p := selectInputs(), gatePolicy{on: true, err: mergepolicy.ErrInvalid}
	in.Task.Spec.PredictedClass = "docs-links"
	d := decideUnder(in, p)
	if got := decidedPolicy(in, p, d, true, true); d.Reason != reasonPolicyInvalid || got != v1alpha1.PolicyNone {
		t.Fatalf("%s:%s counts for %q", d.Verdict, d.Reason, got)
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
		"a missing stage": {func(in *ArmInputs) { needsTests(in, "docs"); needsTests(in, "docs-links") }, reasonRequiredStageMissing, true},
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

// An adopted pull request has no run, so the stages its class requires are not read.
func TestAnAdoptedPolicyReadsNoStage(t *testing.T) {
	for _, stage := range []string{"plan", "tests", "review", "judge"} {
		t.Run(stage, func(t *testing.T) {
			g := adoptRig(t)
			cl := depsPatchClass()
			cl.Requires = []string{stage}
			g.r.Cfg.Current().Repositories[0].Classes["deps-patch"] = cl
			if tk := g.reconcile(t, adoptTask, 1); tk.Status.Reason != "shadow_would_arm" {
				t.Fatalf("%s %s, want shadow_would_arm", tk.Status.Phase, tk.Status.Reason)
			}
		})
	}
}

// diffReads counts the reads of the pull request's diff.
type diffReads struct {
	forge.Merger
	n    *int
	last *forge.Diff // the newest one read, when set
}

func (m diffReads) Diff(ctx context.Context, base, head string) (forge.Diff, error) {
	*m.n++
	d, err := m.Merger.Diff(ctx, base, head)
	if m.last != nil {
		*m.last = d
	}
	return d, err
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

// waitingRig is a retarget docs-links holds for, waiting on its holdout.
func waitingRig(t *testing.T) *rig {
	t.Helper()
	classes := twoPolicies()
	delete(classes, "docs")
	links := classes["docs-links"]
	links.HoldoutChecks = []string{"Never reported"}
	classes["docs-links"] = links
	g := reviewedRig(t, classes, false)
	g.changes(testFile, "[x](old.md)", "[x](new.md)")
	return g
}

// A page can take seconds to parse, so a waiting task parses its head's pages once, as it reads them.
func TestAWaitingTaskParsesItsDiffOnce(t *testing.T) {
	g := waitingRig(t)
	reads, last := 0, forge.Diff{}
	g.r.Merger = diffReads{Merger: g.f, n: &reads, last: &last}
	g.reconcile(t, "3buqdlot", 1)
	last.Head[testFile] = "reworded" // a second parse would see it, and refuse the shape
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Reason != "holdout_pending" || reads != 1 {
		t.Fatalf("%s %s after %d reads: the diff was parsed again", tk.Status.Phase, tk.Status.Reason, reads)
	}
}

// A head's diff is kept for the wait only.
func TestAKeptDiffGoesWithTheWait(t *testing.T) {
	for name, end := range map[string]func(*testing.T, *rig){
		"decided": func(_ *testing.T, g *rig) {
			checks := green("SUCCESS")
			checks.Runs = append(checks.Runs, forge.Check{Name: "Never reported", State: "FAILURE", App: forge.ActionsApp, Conclusion: "FAILURE"})
			g.f.SetChecks(12, checks)
		},
		"merged by hand": func(t *testing.T, g *rig) {
			pr, err := g.f.PullRequest(t.Context(), 12)
			if err != nil {
				t.Fatal(err)
			}
			pr.State, pr.MergedBy, pr.MergedAt, pr.MergeCommitSHA = "MERGED", "Smana", now, "m1"
			g.f.SetPR(pr)
		},
		"expired": func(_ *testing.T, g *rig) {
			g.r.Now = func() time.Time { return now.Add(24 * time.Hour) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := waitingRig(t)
			g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: time.Hour}
			if g.reconcile(t, "3buqdlot", 1); len(g.r.diffs.items) != 1 {
				t.Fatalf("%d diffs kept for a waiting task, want 1", len(g.r.diffs.items))
			}
			end(t, g)
			if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase == v1alpha1.PhaseAwaitingCI || len(g.r.diffs.items) != 0 || g.r.diffs.bytes != 0 {
				t.Fatalf("%s %s: %d diffs, %d bytes kept", tk.Status.Phase, tk.Status.Reason, len(g.r.diffs.items), g.r.diffs.bytes)
			}
		})
	}
}

// The cache is bounded in entries, in bytes and by diff: the oldest head goes first, and a diff over
// its own bound is read again on every pass.
func TestTheDiffCacheIsBounded(t *testing.T) {
	page := func(n int) parsedDiff {
		return parsed(forge.Diff{Head: map[string]string{"a.md": strings.Repeat("x", n)}})
	}
	var c diffCache
	c.put("too big", page(diffCacheEntryBytes+1))
	if _, ok := c.get("too big"); ok {
		t.Fatal("a diff over the bound of one is kept")
	}
	fit := diffCacheBytes / diffCacheEntryBytes
	for i := range fit + 1 {
		c.put(strings.Repeat("b", i+1), page(diffCacheEntryBytes))
	}
	if _, ok := c.get("b"); ok || len(c.items) != fit || c.bytes != diffCacheBytes {
		t.Fatalf("%d entries, %d bytes, want the oldest out", len(c.items), c.bytes)
	}
	for i := range diffCacheEntries + 1 {
		c.put(strings.Repeat("h", i+1), page(0))
	}
	if _, ok := c.get("h"); ok || len(c.items) != diffCacheEntries || c.bytes != 0 {
		t.Fatalf("%d entries, %d bytes", len(c.items), c.bytes)
	}
	c.drop("hh")
	c.drop("never kept")
	if _, ok := c.get("hh"); ok || len(c.items) != diffCacheEntries-1 || len(c.order) != len(c.items) {
		t.Fatalf("%d entries, %d in order", len(c.items), len(c.order))
	}
}
