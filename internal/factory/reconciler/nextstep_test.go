// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/reasons"
)

// The next step of a refusal must clear it. Each row hands a pull request off for its reason, takes
// one step, and says whether the gate then merges it; the reason's sentence says what works (says)
// and never what does not (never).
func TestTheNextStepOfARefusalClearsIt(t *testing.T) {
	const agent, holdout = "3buqdlot", "External links 🔗"
	repo := func(g *rig) *config.Repository { return &g.r.Cfg.Current().Repositories[0] }
	approves := func(g *rig, on bool) *rig { repo(g).Merge.ApproveToMerge = on; return g }
	live := func(g *rig, cl config.Class) *rig {
		cl.Shadow, cl.Live = false, true
		repo(g).Classes["deps-patch"] = cl
		return approves(g, true)
	}
	approve12 := func(t *testing.T, g *rig) { approve(g, t, 77, "abc") }
	approve30 := func(_ *testing.T, g *rig) {
		g.editPR(func(p *forge.PR) {
			p.Reviews = []forge.Review{{ID: 77, Author: "Smana", State: "APPROVED", Commit: p.HeadSHA, At: now.Add(time.Minute)}}
		})
	}
	tomorrow := func(_ *testing.T, g *rig) {
		repo(g).Merge.MaxPerDay = 10
		g.r.Now = func() time.Time { return now.Add(26 * time.Hour) }
	}
	setHoldout := func(g *rig, state string) {
		c := green("SUCCESS")
		c.Runs = append(c.Runs, forge.Check{Name: holdout, State: state, Conclusion: state, App: forge.ActionsApp})
		g.f.SetChecks(12, c)
	}
	rerun := func(_ *testing.T, g *rig) { setHoldout(g, "SUCCESS") }
	fixPolicy := func(_ *testing.T, g *rig) {
		snap := snapshotOf(map[string]mergepolicy.Resolved{"docs-links": resolvedLive("docs-links")})
		g.r.Authority = func(string) (mergepolicy.Snapshot, error) { return snap, nil }
	}

	protected := func(t *testing.T) *rig {
		g := approves(mergeRig(t, v1alpha1.PhaseAwaitingCI), true)
		repo(g).Merge.PolicyBot = new(false)
		repo(g).Classes = map[string]config.Class{"docs-links": {Live: true, ProtectedFiles: []string{`.*`}}}
		g.f.SetChecks(12, green("SUCCESS"))
		return g
	}
	noPolicyBot := func(t *testing.T) *rig {
		g := approves(mergeRig(t, v1alpha1.PhaseAwaitingCI), true)
		c := green("SUCCESS")
		c.Statuses = nil
		g.f.SetChecks(12, c)
		return g
	}
	policyBot30 := func(g *rig, statuses ...forge.Status) {
		c, _ := g.f.PullRequestChecks(t.Context(), 30)
		c.Statuses = append([]forge.Status{{Context: ageCheck, State: "SUCCESS", Creator: bot}}, statuses...)
		g.f.SetChecks(30, c)
	}
	passes30 := func(_ *testing.T, g *rig) {
		policyBot30(g, forge.Status{Context: "policy-bot: main", State: "SUCCESS", Creator: "ogenki-merge-gate[bot]"})
	}
	adoptedNoPolicyBot := func(t *testing.T) *rig {
		g := live(adoptRig(t), depsPatchClass())
		policyBot30(g)
		return g
	}
	pending := func(on bool) func(*testing.T) *rig {
		return func(t *testing.T) *rig {
			g := approves(mergeRig(t, v1alpha1.PhaseAwaitingCI), on)
			g.f.SetChecks(12, green("PENDING"))
			return g
		}
	}
	botPasses := func(_ *testing.T, g *rig) { g.f.SetChecks(12, green("SUCCESS")) } // policy-bot counts the approval
	redHoldout := func(t *testing.T) *rig {
		g := approves(declaredRig(t), true)
		setHoldout(g, "FAILURE")
		return g
	}
	noLabel := func(t *testing.T) *rig {
		g := live(kbRig(t), kbClass())
		g.editPR(func(p *forge.PR) { p.Labels = nil })
		return g
	}
	tooYoung := func(t *testing.T) *rig {
		g := live(adoptRig(t), depsPatchClass())
		g.setStatus(30, ageCheck, "FAILURE", bot)
		return g
	}
	invalid := func(t *testing.T) *rig {
		return approves(cutOverRig(t, mergepolicy.Snapshot{}, mergepolicy.ErrInvalid), true)
	}
	capped := func(on bool) func(*testing.T) *rig {
		return func(t *testing.T) *rig {
			g := approves(mergeRig(t, v1alpha1.PhaseAwaitingCI), on)
			repo(g).Merge.MaxPerDay = 0
			g.f.SetChecks(12, green("SUCCESS"))
			return g
		}
	}
	cappedAdopted := func(t *testing.T) *rig {
		g := live(adoptRig(t), depsPatchClass())
		repo(g).Merge.MaxPerDay = 0
		return g
	}
	subset := func(on bool) func(*testing.T) *rig {
		return func(t *testing.T) *rig { return approves(centralApprovalRig(t, config.Class{Live: true}), on) }
	}
	unmatched := func(on bool) func(*testing.T) *rig {
		return func(t *testing.T) *rig {
			g := approves(mergeRig(t, v1alpha1.PhaseAwaitingCI), on)
			repo(g).Classes = map[string]config.Class{"docs-links": {Live: true, AllowedFiles: []string{`^nowhere/`}}}
			g.f.SetChecks(12, green("SUCCESS"))
			return g
		}
	}
	const byHand, switched = "by hand", "where `approveToMerge` is on"

	type step = func(*testing.T, *rig)
	for name, tc := range map[string]struct {
		rig         func(*testing.T) *rig
		task        string // agent unless set
		reason      string
		steps       []step
		merges      bool
		says, never string
	}{
		"a protected file, approved": {rig: protected, reason: "file_protected", steps: []step{approve12}, says: byHand, never: "approv"},

		"no policy-bot status, approved": {rig: noPolicyBot, reason: "policy_absent", steps: []step{approve12}, says: byHand, never: "approv"},
		"no policy-bot status, then it passes": {rig: noPolicyBot, reason: "policy_absent",
			steps: []step{func(_ *testing.T, g *rig) { g.f.SetChecks(12, green("SUCCESS")) }}, merges: true, says: "get policy-bot to pass"},

		"no policy-bot status on an adopted one, then it passes": {rig: adoptedNoPolicyBot, task: adoptTask, reason: "policy_absent",
			steps: []step{passes30}, says: "an adopted pull request also needs a new head"},
		"no policy-bot status on an adopted one, then a new head": {rig: adoptedNoPolicyBot, task: adoptTask, reason: "policy_absent",
			steps: []step{passes30, func(_ *testing.T, g *rig) { g.cleanHead(newHead) }}, merges: true, says: "an adopted pull request also needs a new head"},

		"a pending policy-bot, approved":                        {rig: pending(true), reason: "policy_pending", steps: []step{approve12, botPasses}, merges: true, says: switched},
		"a pending policy-bot, approved without approveToMerge": {rig: pending(false), reason: "policy_pending", steps: []step{approve12, botPasses}, says: byHand},

		"a red holdout, run again": {rig: redHoldout, reason: "holdout_red", steps: []step{rerun}, says: byHand},
		"a red holdout, a person's fix approved": {rig: redHoldout, reason: "holdout_red", steps: []step{func(t *testing.T, g *rig) {
			g.f.SetPR(gatePR("def", rid(0)))
			g.f.SetActivity("agent/3buqdlot", forge.Push{Type: "push", Actor: "Smana", Before: "abc", After: "def", At: now})
			setHoldout(g, "SUCCESS")
			approve(g, t, 77, "def")
		}}, never: "push"},
		"a red holdout, run again and approved": {rig: redHoldout, reason: "holdout_red", steps: []step{rerun, approve12}, merges: true, says: switched},

		"a missing label, added": {rig: noLabel, task: adoptTask, reason: "label_missing",
			steps: []step{func(_ *testing.T, g *rig) { g.editPR(func(p *forge.PR) { p.Labels = []string{kbLabel} }) }}, says: byHand, never: "adds the label"},

		"a young release, checked again": {rig: tooYoung, task: adoptTask, reason: "release_age_red",
			steps: []step{func(_ *testing.T, g *rig) { g.setStatus(30, ageCheck, "SUCCESS", bot) }}, says: byHand, never: "run it again"},
		"a young release, then a new head": {rig: tooYoung, task: adoptTask, reason: "release_age_red",
			steps: []step{func(_ *testing.T, g *rig) { g.cleanHead(newHead) }}, merges: true, says: "next push"},

		"an invalid policy, approved":           {rig: invalid, reason: "policy_invalid", steps: []step{approve12}, says: "fix the policy file"},
		"an invalid policy, fixed":              {rig: invalid, reason: "policy_invalid", steps: []step{fixPolicy}, says: byHand},
		"an invalid policy, fixed and approved": {rig: invalid, reason: "policy_invalid", steps: []step{fixPolicy, approve12}, merges: true, says: switched},

		"the day's cap, tomorrow":                    {rig: capped(true), reason: "auto_merge_cap", steps: []step{tomorrow}, merges: true, says: "midnight UTC"},
		"the day's cap, approved":                    {rig: capped(true), reason: "auto_merge_cap", steps: []step{approve12}, merges: true, says: "approval"},
		"the day's cap without approveToMerge":       {rig: capped(false), reason: "auto_merge_cap", steps: []step{tomorrow}, says: switched},
		"the day's cap of an adopted one":            {rig: cappedAdopted, task: adoptTask, reason: "auto_merge_cap", steps: []step{tomorrow}, says: "an agent's"},
		"a file to approve, approved":                {rig: subset(true), reason: "approval_required", steps: []step{approve12}, merges: true, says: switched},
		"a file to approve without approveToMerge":   {rig: subset(false), reason: "approval_required", steps: []step{approve12}, says: byHand},
		"no policy, approved":                        {rig: unmatched(true), reason: "no_policy_matched", steps: []step{approve12}, merges: true, says: switched},
		"no policy, approved without approveToMerge": {rig: unmatched(false), reason: "no_policy_matched", steps: []step{approve12}, says: byHand},
		"an adopted file outside its policy, approved": {rig: func(t *testing.T) *rig {
			g := live(kbRig(t), kbClass())
			g.f.SetFileStats(forge.FileStat{Path: "notes/x.md", Status: "added", Additions: 48},
				forge.FileStat{Path: "index.md", Status: "modified", Additions: 1}, forge.FileStat{Path: "log.md", Status: "modified", Additions: 4})
			return g
		}, task: adoptTask, reason: "file_not_allowed", steps: []step{approve30}, says: "an agent's"},
	} {
		t.Run(name, func(t *testing.T) {
			task := tc.task
			if task == "" {
				task = agent
			}
			g := tc.rig(t)
			if tk := g.reconcile(t, task, 1); tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != tc.reason {
				t.Fatalf("hand-off: %s %s, want %s", tk.Status.Phase, tk.Status.Reason, tc.reason)
			}
			for _, s := range tc.steps {
				s(t, g)
			}
			tk := g.reconcile(t, task, 3)
			if merges := len(g.f.Armed()) == 1; merges != tc.merges || (!merges && tk.Status.Phase != v1alpha1.PhaseAwaitingHuman) {
				t.Errorf("after the step: %s %s, merged %v, want merged %t", tk.Status.Phase, tk.Status.Reason, g.f.Armed(), tc.merges)
			}
			next := reasons.For(tc.reason).Next
			if !strings.Contains(next, tc.says) || (tc.never != "" && strings.Contains(next, tc.never)) {
				t.Errorf("%s says %q, want %q and never %q", tc.reason, next, tc.says, tc.never)
			}
		})
	}
}
