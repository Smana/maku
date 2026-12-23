// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/narrate"
)

// #182: a wait verdict past merge.awaitingCIFor hands the task to a human, naming what never
// reported; inside the bound, or with no bound (written 0s), it keeps waiting.
func TestAwaitingCIIsBounded(t *testing.T) {
	for name, c := range map[string]struct {
		bound, since  time.Duration
		phase, reason string
	}{
		"no bound, a week waiting": {0, 7 * 24 * time.Hour, v1alpha1.PhaseAwaitingCI, "holdout_pending"},
		"inside the bound":         {24 * time.Hour, 23 * time.Hour, v1alpha1.PhaseAwaitingCI, "holdout_pending"},
		"exactly at the bound":     {24 * time.Hour, 24 * time.Hour, v1alpha1.PhaseAwaitingHuman, "ci_wait_expired"},
		"past the bound":           {24 * time.Hour, 25 * time.Hour, v1alpha1.PhaseAwaitingHuman, "ci_wait_expired"},
	} {
		t.Run(name, func(t *testing.T) {
			g := declaredRig(t)
			g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: c.bound}
			g.f.SetChecks(12, green("SUCCESS")) // the holdout never reports
			g.setPhaseSince(t, "3buqdlot", now.Add(-c.since))
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Phase != c.phase || tk.Status.Reason != c.reason {
				t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
			}
			if c.reason == "ci_wait_expired" && !contains(g.f.Comments(12), "External links 🔗") {
				t.Fatalf("the hand-off names the check that never reported: %q", g.f.Comments(12))
			}
		})
	}
}

// ci_pending is a wait like any other: a required check that never reports is bounded too.
func TestAPendingRequiredCheckIsBounded(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: time.Hour}
	checks := green("SUCCESS")
	checks.Runs = checks.Runs[1:] // one required check missing
	g.f.SetChecks(12, checks)
	g.setPhaseSince(t, "3buqdlot", now.Add(-2*time.Hour))
	if tk := g.reconcile(t, "3buqdlot", 1); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "ci_wait_expired" {
		t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
	}
}

// The hand-off names the checks of the policy that waited, whatever the task's label predicted and
// wherever the policy is written.
func TestAnExpiredWaitNamesThePolicysCheck(t *testing.T) {
	for name, authority := range map[string]bool{"central": false, "repository": true} {
		t.Run(name, func(t *testing.T) {
			docs := config.Class{Live: true, AllowedFiles: []string{`^.+\.md$`}, HoldoutChecks: []string{"Never reported"}}
			g := reviewedRig(t, map[string]config.Class{"docs": docs}, authority)
			g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: 24 * time.Hour}
			g.setPhaseSince(t, "3buqdlot", now.Add(-24*time.Hour))
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "ci_wait_expired" {
				t.Fatalf("%s %s, want AwaitingHuman ci_wait_expired", tk.Status.Phase, tk.Status.Reason)
			}
			if got := g.f.Comments(12); !contains(got, "checks that had not reported as completed: Never reported. ") {
				t.Fatalf("the hand-off names the policy's check: %q", got)
			}
		})
	}
}

// A shadow policy's check that never reports holds the task 30 minutes after the required checks are
// green, whatever merge.awaitingCIFor says: the policy is then only considered, and the pull request
// goes to whatever decides without it. A live policy's check keeps the whole bound, since the merge
// depends on it.
func TestAShadowPolicyWaitsHalfAnHour(t *testing.T) {
	const pending = "holdout_pending"
	for name, c := range map[string]struct {
		green         time.Duration // since the required checks completed; 0, GitHub did not say when
		since         time.Duration // since the task began to wait
		live          bool
		besideLive    bool // a looser live policy holds: no shadow check ever delays its merge
		phase, reason string
		considered    string
	}{
		"inside its half hour":          {green: 29 * time.Minute, since: 29 * time.Minute, phase: v1alpha1.PhaseAwaitingCI, reason: pending},
		"past it":                       {green: 30 * time.Minute, since: time.Minute, phase: v1alpha1.PhaseAwaitingHuman, reason: reasonNoPolicy, considered: "docs:" + pending},
		"green long after the wait":     {green: time.Minute, since: 5 * time.Hour, phase: v1alpha1.PhaseAwaitingCI, reason: pending},
		"the completion time unknown":   {since: 30 * time.Minute, phase: v1alpha1.PhaseAwaitingHuman, reason: reasonNoPolicy, considered: "docs:" + pending},
		"unknown, inside its half hour": {since: 29 * time.Minute, phase: v1alpha1.PhaseAwaitingCI, reason: pending},
		"a live policy":                 {green: 5 * time.Hour, since: 5 * time.Hour, live: true, phase: v1alpha1.PhaseAwaitingCI, reason: pending},
		"beside a live policy":          {green: time.Minute, since: time.Minute, besideLive: true, phase: v1alpha1.PhaseAutoMerging},
	} {
		t.Run(name, func(t *testing.T) {
			docs := twoPolicies()["docs"]
			docs.HoldoutChecks = []string{"Never reported"}
			docs.Live, docs.Shadow = c.live, !c.live
			classes := map[string]config.Class{"docs": docs}
			if c.besideLive {
				classes["prose"] = config.Class{Live: true, AllowedFiles: docs.AllowedFiles, MaxModifiedLines: 200}
			}
			g := reviewedRig(t, classes, false)
			g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: 24 * time.Hour}
			g.greenSince(c.green)
			g.setPhaseSince(t, "3buqdlot", now.Add(-c.since))
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Phase != c.phase || tk.Status.Reason != c.reason {
				t.Fatalf("%s %s, want %s %s", tk.Status.Phase, tk.Status.Reason, c.phase, c.reason)
			}
			if got := g.f.Comments(12); c.considered != "" && (!contains(got, " considered="+c.considered+" ") || contains(got, "shadow_would_arm")) {
				t.Fatalf("want considered=%s and no would-merge in %q", c.considered, got)
			}
		})
	}
}

// greenSince makes the pull request's required checks green, completed ago before now; 0 leaves the
// time out, as GitHub may.
func (g *rig) greenSince(ago time.Duration) {
	checks := green("SUCCESS")
	for i := range checks.Runs {
		if ago > 0 {
			checks.Runs[i].CompletedAt = now.Add(-ago)
		}
	}
	g.f.SetChecks(12, checks)
}

// A task decided on its one shadow policy has no other to go to: past the half hour a maintainer
// decides, and the hand-off names the check.
func TestAnExpiredShadowWaitNamesItsCheck(t *testing.T) {
	for name, authority := range map[string]bool{"central": false, "repository": true} {
		t.Run(name, func(t *testing.T) {
			docs := config.Class{Shadow: true, AllowedFiles: []string{`^.+\.md$`}, HoldoutChecks: []string{"Never reported"}}
			g := reviewedRig(t, map[string]config.Class{"docs": docs}, authority)
			g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: 24 * time.Hour}
			g.greenSince(30 * time.Minute)
			g.patch(t, func(tk *v1alpha1.Task) { // findings: decided on its one class
				tk.Spec.PredictedClass, tk.Spec.Findings = "docs", []v1alpha1.Finding{{File: testFile, URL: "gone.md"}}
			})
			g.setPhaseSince(t, "3buqdlot", now.Add(-30*time.Minute))
			tk := g.reconcile(t, "3buqdlot", 1)
			if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "ci_wait_expired" {
				t.Fatalf("%s %s, want AwaitingHuman ci_wait_expired", tk.Status.Phase, tk.Status.Reason)
			}
			if got := g.f.Comments(12); !contains(got, "waited 30m0s for checks that had not reported as completed: Never reported. ") {
				t.Fatalf("the hand-off names the policy's check: %q", got)
			}
		})
	}
}

// oneClassRig is a task decided on its one class, cl, under a 24 h bound: it has findings.
func oneClassRig(t *testing.T, cl config.Class) *rig {
	t.Helper()
	g := reviewedRig(t, map[string]config.Class{"docs": cl}, false)
	g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: 24 * time.Hour}
	g.patch(t, func(tk *v1alpha1.Task) {
		tk.Spec.PredictedClass, tk.Spec.Findings = "docs", []v1alpha1.Finding{{File: testFile, URL: "gone.md"}}
	})
	return g
}

// A holdout with a green run and one still going has not reported, live or shadow: the hand-off names it.
func TestAnExpiredWaitNamesAHoldoutStillRunning(t *testing.T) {
	for name, live := range map[string]bool{"live": true, "shadow": false} {
		t.Run(name, func(t *testing.T) {
			g := oneClassRig(t, config.Class{Live: live, Shadow: !live, AllowedFiles: []string{`^.+\.md$`}, HoldoutChecks: []string{"H"}})
			g.setPhaseSince(t, "3buqdlot", now.Add(-24*time.Hour))
			checks := green("SUCCESS")
			checks.Runs = append(checks.Runs, forge.Check{Name: "H", State: "SUCCESS", App: forge.ActionsApp, Conclusion: "SUCCESS"},
				forge.Check{Name: "H", State: "PENDING", App: forge.ActionsApp})
			g.f.SetChecks(12, checks)
			tk := g.reconcile(t, "3buqdlot", 1)
			if got := g.f.Comments(12); tk.Status.Reason != "ci_wait_expired" || !contains(got, "waited 24h0m0s for checks that had not reported as completed: H. ") {
				t.Fatalf("%s %s: %q", tk.Status.Phase, tk.Status.Reason, got)
			}
		})
	}
}

// A shadow policy's limit runs from green, and so does the time the hand-off says it waited.
func TestAnExpiredShadowWaitSaysHowLongSinceGreen(t *testing.T) {
	g := oneClassRig(t, config.Class{Shadow: true, AllowedFiles: []string{`^.+\.md$`}, HoldoutChecks: []string{"H"}})
	g.greenSince(31 * time.Minute)
	g.setPhaseSince(t, "3buqdlot", now.Add(-time.Minute))
	tk := g.reconcile(t, "3buqdlot", 1)
	if got := g.f.Comments(12); tk.Status.Reason != "ci_wait_expired" || !contains(got, "waited 31m0s for checks") {
		t.Fatalf("%s %s: %q", tk.Status.Phase, tk.Status.Reason, got)
	}
}

// A wait that is not on a check says what it was on, never an empty list of checks.
func TestAnExpiredWaitOnNoCheckSaysWhy(t *testing.T) {
	for name, c := range map[string]struct {
		task  string
		pr    int
		bound time.Duration
		rig   func(*testing.T) *rig
		want  string
	}{
		"the policy file unreadable": {"3buqdlot", 12, 24 * time.Hour, func(t *testing.T) *rig {
			docs := mergepolicy.Resolved{Class: config.Class{Live: true, HoldoutChecks: []string{"H"}}}
			g := cutOverRig(t, snapshotOf(map[string]mergepolicy.Resolved{"docs-links": docs}), mergepolicy.ErrStale)
			g.f.SetChecks(12, green("SUCCESS"))
			return g
		}, "waited 24h0m0s: the repository's merge policy file could not be read. Nothing was merged"},
		"a push GitHub has not recorded": {adoptTask, 30, 5 * time.Minute, func(t *testing.T) *rig {
			g := adoptRig(t)
			g.editPR(func(pr *forge.PR) { pr.HeadCommittedAt = now })
			g.f.SetActivity("renovate/kyverno-3.x")
			return g
		}, "waited 5m0s: " + narrate.Reason("push_unrecorded") + ". Nothing was merged"},
	} {
		t.Run(name, func(t *testing.T) {
			g := c.rig(t)
			g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: c.bound}
			g.setPhaseSince(t, c.task, now.Add(-c.bound))
			tk := g.reconcile(t, c.task, 1)
			if got := g.f.Comments(c.pr); tk.Status.Reason != "ci_wait_expired" || !contains(got, c.want) {
				t.Fatalf("%s %s: %q, want %q", tk.Status.Phase, tk.Status.Reason, got, c.want)
			}
		})
	}
}

// The hand-off is once: a later pass finds the task in AwaitingHuman and posts nothing more, and
// the comment says how long the wait was, on the reconciler's clock.
func TestTheExpiredWaitIsHandedOffOnce(t *testing.T) {
	g := declaredRig(t)
	g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: time.Hour}
	g.f.SetChecks(12, green("SUCCESS"))
	g.setPhaseSince(t, "3buqdlot", now.Add(-90*time.Minute))
	g.reconcile(t, "3buqdlot", 1)
	first := g.f.Comments(12)
	if !contains(first, "waited 1h30m0s for checks that had not reported as completed") {
		t.Fatalf("the comment says how long it waited: %q", first)
	}
	tk := g.reconcile(t, "3buqdlot", 2)
	if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != "ci_wait_expired" || len(g.f.Comments(12)) != len(first) {
		t.Fatalf("%s %s, %d comments then %d", tk.Status.Phase, tk.Status.Reason, len(first), len(g.f.Comments(12)))
	}
}

// A task with no PhaseSince (a legacy object) has no clock to bound: it keeps waiting.
func TestNoPhaseSinceIsNotBounded(t *testing.T) {
	g := declaredRig(t)
	g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: time.Hour}
	g.f.SetChecks(12, green("SUCCESS"))
	var tk v1alpha1.Task
	if err := g.c.Get(t.Context(), keyFor("3buqdlot"), &tk); err != nil {
		t.Fatal(err)
	}
	tk.Status.PhaseSince = nil
	if err := g.c.Status().Update(t.Context(), &tk); err != nil {
		t.Fatal(err)
	}
	if got := g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingCI || got.Status.Reason != "holdout_pending" {
		t.Fatalf("%s %s", got.Status.Phase, got.Status.Reason)
	}
}

// A release-age status the adopted login posted as PENDING is working as designed (Renovate's
// stability days run for days): the awaitingCIFor bound does not hand the PR off as a check that
// never reported. It has its own, longer bound; a status never posted is still a check that never
// reported and expires at awaitingCIFor.
func TestAPendingReleaseAgeOutlastsTheCIBound(t *testing.T) {
	for name, c := range map[string]struct {
		edit          func(g *rig)
		since         time.Duration
		phase, reason string
	}{
		"pending, past the CI bound": {func(g *rig) { g.setStatus(30, ageCheck, "PENDING", bot) }, 25 * time.Hour,
			v1alpha1.PhaseAwaitingCI, "release_age_pending"},
		"pending, past its own bound": {func(g *rig) { g.setStatus(30, ageCheck, "PENDING", bot) }, releaseAgeWaitMax,
			v1alpha1.PhaseAwaitingHuman, "ci_wait_expired"},
		"never posted, past the CI bound": {func(g *rig) {
			c, _ := g.f.PullRequestChecks(t.Context(), 30)
			c.Statuses = c.Statuses[:1]
			g.f.SetChecks(30, c)
		}, 25 * time.Hour, v1alpha1.PhaseAwaitingHuman, "ci_wait_expired"},
	} {
		t.Run(name, func(t *testing.T) {
			g := adoptRig(t)
			g.r.Cfg.Current().Repositories[0].Merge.AwaitingCIFor = &config.Duration{Duration: 24 * time.Hour}
			c.edit(g)
			g.setPhaseSince(t, adoptTask, now.Add(-c.since))
			tk := g.reconcile(t, adoptTask, 1)
			if tk.Status.Phase != c.phase || tk.Status.Reason != c.reason {
				t.Fatalf("%s %s", tk.Status.Phase, tk.Status.Reason)
			}
		})
	}
}
