// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/mergepolicy"
	"github.com/Smana/maku/internal/factory/reasons"
	"github.com/Smana/maku/internal/summary"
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
	approve12 := func(t *testing.T, g *rig) { approve(g, t, 77, "abc"); g.approvalSettles() }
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
	onAgent := func(edit func(g *rig, rc *config.Repository, pr *forge.PR)) func(*testing.T) *rig {
		return func(t *testing.T) *rig {
			g := approves(mergeRig(t, v1alpha1.PhaseAwaitingCI), true)
			g.f.SetChecks(12, green("SUCCESS"))
			pr := gatePR("abc", rid(0))
			edit(g, repo(g), &pr)
			g.f.SetPR(pr)
			return g
		}
	}
	setPR := func(edit func(*forge.PR)) func(*testing.T, *rig) {
		return func(t *testing.T, g *rig) {
			pr, _ := g.f.PullRequest(t.Context(), 12)
			edit(&pr)
			g.f.SetPR(pr)
		}
	}
	closing := onAgent(func(g *rig, _ *config.Repository, pr *forge.PR) {
		g.patch(t, func(tk *v1alpha1.Task) {
			tk.Spec.Parent = &v1alpha1.Parent{Task: "paarent2", Issue: 5, Index: 1, Of: 2}
		})
		pr.Body = "Fixes #5"
	})
	vetoed := func(on bool) func(*testing.T) *rig {
		return onAgent(func(g *rig, rc *config.Repository, pr *forge.PR) {
			rc.Merge.ApproveToMerge = on
			rc.Classes["docs-links"], rc.Classes["revert"] = config.Class{Live: true, AllowedFiles: []string{`^nowhere/`}}, config.Class{}
			g.patch(t, func(tk *v1alpha1.Task) { tk.Status.Handled = []int64{70} })
			pr.Reviews = []forge.Review{{ID: 70, Author: "Smana", State: "CHANGES_REQUESTED", Commit: "old", At: now.Add(-2 * time.Hour)}}
			g.handedOff(t, "changes_requested", 0)
		})
	}
	classPaused := func(t *testing.T) *rig {
		old := metav1.NewTime(now.Add(-3 * time.Hour))
		reverted := awaiting()
		reverted.Name, reverted.Spec.PredictedClass, reverted.Status.Phase = "1reverted", "docs-links", v1alpha1.PhaseReverted
		reverted.Status.PullRequest.Number, reverted.Status.PullRequest.AutoMerged = 9, true
		reverted.Status.PullRequest.MergedAt, reverted.Status.Runs = &old, nil
		g := approves(mergeRig(t, v1alpha1.PhaseAwaitingCI, reverted), true)
		repo(g).Classes = map[string]config.Class{"docs-links": {Live: true}}
		g.f.SetChecks(12, green("SUCCESS"))
		return g
	}
	truncated := func(t *testing.T) *rig {
		g := approves(declaredRig(t), true)
		followUpBreaker(g)
		for i := range ledgerPage {
			ago := 100*time.Hour + time.Duration(ledgerPage-i)*3*time.Hour
			if i == 0 {
				ago = 90 * time.Hour
			}
			g.f.SetPR(forge.PR{Number: 200 + i, State: "MERGED", MergedAt: now.Add(-ago), Labels: []string{MergedLabel("dead-links")}})
		}
		return g
	}
	const byHand, switched, noApproval = "by hand", "where `approveToMerge` is on", "an approval does not merge it"

	type step = func(*testing.T, *rig)
	for name, tc := range map[string]struct {
		rig         func(*testing.T) *rig
		task        string // agent unless set
		reason      string
		steps       []step
		approval    bool // the one step is an approval: the room asks for it exactly when it merges
		merges      bool
		says, never string
		room        string // the room's own step holds this
	}{
		"a protected file, approved": {rig: protected, reason: "gate_path", steps: []step{approve12}, approval: true, says: "by hand; " + noApproval, room: noApproval},

		"no policy-bot status, approved": {rig: noPolicyBot, reason: "policy_absent", steps: []step{approve12}, approval: true, says: byHand, never: "approv", room: "get policy-bot to pass this head"},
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

		"an invalid policy, approved":           {rig: invalid, reason: "policy_invalid", steps: []step{approve12}, approval: true, says: "fix the policy file"},
		"an invalid policy, fixed":              {rig: invalid, reason: "policy_invalid", steps: []step{fixPolicy}, says: byHand},
		"an invalid policy, fixed and approved": {rig: invalid, reason: "policy_invalid", steps: []step{fixPolicy, approve12}, merges: true, says: switched},

		"the day's cap, tomorrow":                    {rig: capped(true), reason: "auto_merge_cap", steps: []step{tomorrow}, merges: true, says: "midnight UTC"},
		"the day's cap, approved":                    {rig: capped(true), reason: "auto_merge_cap", steps: []step{approve12}, approval: true, merges: true, says: "approval"},
		"the day's cap without approveToMerge":       {rig: capped(false), reason: "auto_merge_cap", steps: []step{tomorrow}, says: switched},
		"the day's cap of an adopted one":            {rig: cappedAdopted, task: adoptTask, reason: "auto_merge_cap", steps: []step{tomorrow}, says: "an agent's"},
		"a file to approve, approved":                {rig: subset(true), reason: "approval_required", steps: []step{approve12}, approval: true, merges: true, says: switched},
		"a file to approve without approveToMerge":   {rig: subset(false), reason: "approval_required", steps: []step{approve12}, approval: true, says: byHand},
		"no policy, approved":                        {rig: unmatched(true), reason: "no_policy_matched", steps: []step{approve12}, approval: true, merges: true, says: switched},
		"no policy, approved without approveToMerge": {rig: unmatched(false), reason: "no_policy_matched", steps: []step{approve12}, approval: true, says: byHand},
		"an adopted file outside its policy, approved": {rig: func(t *testing.T) *rig {
			g := live(kbRig(t), kbClass())
			g.f.SetFileStats(forge.FileStat{Path: "notes/x.md", Status: "added", Additions: 48},
				forge.FileStat{Path: "index.md", Status: "modified", Additions: 1}, forge.FileStat{Path: "log.md", Status: "modified", Additions: 4})
			return g
		}, task: adoptTask, reason: "file_not_allowed", steps: []step{approve30}, approval: true, says: "an agent's"},

		"no class on, approved": {rig: onAgent(func(_ *rig, rc *config.Repository, _ *forge.PR) {
			rc.Classes = map[string]config.Class{"docs-links": {}}
		}), reason: "merge_gate_off", steps: []step{approve12}, approval: true},
		"a cut ledger, approved": {rig: truncated, reason: "ledger_truncated", steps: []step{approve12}, approval: true},
		"on hold, approved": {rig: onAgent(func(_ *rig, _ *config.Repository, pr *forge.PR) { pr.Labels = []string{LabelHold} }),
			reason: "held", steps: []step{approve12}, approval: true, room: "removes the `factory/hold` label"},
		"cut labels, approved": {rig: onAgent(func(_ *rig, _ *config.Repository, pr *forge.PR) { pr.LabelsTruncated = true }),
			reason: "labels_truncated", steps: []step{approve12}, approval: true, room: byHand},
		"a contract with no check, approved": {rig: onAgent(func(g *rig, _ *config.Repository, _ *forge.PR) {
			g.patch(t, func(tk *v1alpha1.Task) { tk.Status.Contract = &v1alpha1.ContractStatus{} })
		}), reason: "contract_check_unset", steps: []step{approve12}, approval: true},
		"a cancelled check, approved": {rig: onAgent(func(g *rig, _ *config.Repository, _ *forge.PR) {
			c := green("SUCCESS")
			c.Runs[0].State = "CANCELLED"
			g.f.SetChecks(12, c)
			g.handedOff(t, "ci_cancelled", 0)
		}), reason: "ci_cancelled", steps: []step{approve12}, approval: true, room: "re-run the cancelled check"},
		"a part that closes its parent, approved": {rig: closing, reason: "closes_parent", steps: []step{approve12}, approval: true, room: "closing word"},
		"a part that closes its parent, edited and approved": {rig: closing, reason: "closes_parent",
			steps: []step{setPR(func(pr *forge.PR) { pr.Body = "" }), approve12}, merges: true, says: switched},

		"a repository pause, approved": {rig: onAgent(func(_ *rig, rc *config.Repository, _ *forge.PR) {
			rc.Merge.Paused = &config.MergePause{Reason: "freeze"}
		}), reason: "paused", steps: []step{approve12}, approval: true, merges: true},
		"a paused policy, approved": {rig: classPaused, reason: "class_paused", steps: []step{approve12}, approval: true, merges: true, room: "approves"},
		"a shadow policy, approved": {rig: onAgent(func(_ *rig, rc *config.Repository, _ *forge.PR) {
			rc.Classes = map[string]config.Class{"docs-links": {Shadow: true}}
		}), reason: "shadow_would_arm", steps: []step{approve12}, approval: true, merges: true, room: "approves"},
		"an audit, approved": {rig: func(t *testing.T) *rig {
			g := approves(auditRig(t), true)
			mergedAlone(g, 4)
			return g
		}, reason: reasonAuditSample, steps: []step{approve12}, approval: true, merges: true, says: "merges it unchanged", room: "approves"},
		"behind an audit, approved": {rig: func(t *testing.T) *rig {
			g := approves(auditRig(t), true)
			mergedAlone(g, 8)
			asked(g, 50, "OPEN", "asked", 4*time.Hour)
			return g
		}, reason: reasonAuditPending, steps: []step{approve12}, approval: true, merges: true, says: byHand, room: "approves"},
		"a file that is not prose, approved": {rig: func(t *testing.T) *rig {
			g := approves(auditRig(t), true)
			repo(g).Classes["docs"] = config.Class{Live: true}
			g.f.SetFiles(map[string]string{"main.go": "a\n"}, map[string]string{"main.go": "b\n"})
			return g
		}, reason: reasonUnchecked, steps: []step{approve12}, approval: true, merges: true, says: switched, room: "approves"},
		"no approving verdict, approved": {rig: onAgent(func(g *rig, _ *config.Repository, _ *forge.PR) {
			g.patch(t, func(tk *v1alpha1.Task) { tk.Spec.Template = "pair" })
		}), reason: "no_approving_verdict", steps: []step{approve12}, approval: true, merges: true, room: "approves"},
		"an approval of an older commit, approved again": {rig: onAgent(func(_ *rig, _ *config.Repository, pr *forge.PR) {
			pr.Reviews = []forge.Review{{ID: 70, Author: "Smana", State: "APPROVED", Commit: "old", At: now}}
		}), reason: "approval_stale", steps: []step{approve12}, approval: true, merges: true, room: "approves"},
		"a check that never reported, then green and approved": {rig: onAgent(func(g *rig, _ *config.Repository, _ *forge.PR) {
			g.f.SetChecks(12, forge.Checks{Statuses: green("SUCCESS").Statuses})
			g.handedOff(t, "ci_wait_expired", 0)
		}), reason: "ci_wait_expired", steps: []step{func(_ *testing.T, g *rig) { g.f.SetChecks(12, green("SUCCESS")) }, approve12}, merges: true,
			room: "check the workflow"},

		"changes requested, then approved": {rig: vetoed(true), reason: "changes_requested", steps: []step{approve12}, merges: true, says: "the reviewer approves"},
		"changes requested, then approved without approveToMerge": {rig: vetoed(false), reason: "changes_requested", steps: []step{approve12},
			says: "if that merges nothing, a maintainer merges it by hand", room: "if that merges nothing, a maintainer merges it by hand"},
	} {
		t.Run(name, func(t *testing.T) {
			task := tc.task
			if task == "" {
				task = agent
			}
			g := tc.rig(t)
			tk := g.reconcile(t, task, 1)
			if tk.Status.Phase != v1alpha1.PhaseAwaitingHuman || tk.Status.Reason != tc.reason {
				t.Fatalf("hand-off: %s %s, want %s", tk.Status.Phase, tk.Status.Reason, tc.reason)
			}
			facts := g.r.factsFor(g.r.Cfg.Current(), tk)
			_, room := summary.Waiting(&facts)
			if tc.approval && facts.MergeByApproval != tc.merges {
				t.Errorf("the room asks for an approval: %t, and one merges: %t", facts.MergeByApproval, tc.merges)
			}
			if tc.approval && !tc.merges && (strings.Contains(room, "the merger App merges") || (strings.Contains(room, "approv") && !strings.Contains(room, switched) && !strings.Contains(room, noApproval))) {
				t.Errorf("the room's step is an approval, which merges nothing: %q", room)
			}
			if !strings.Contains(room, tc.room) {
				t.Errorf("the room's step %q, want %q", room, tc.room)
			}
			for _, s := range tc.steps {
				s(t, g)
			}
			tk = g.reconcile(t, task, 3)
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

// Every other hand-off the room asks an approval for was refused after the row that reads one, so the
// approval arms before that condition is read again.
func TestTheRoomAsksForAnApprovalThatMerges(t *testing.T) {
	for _, reason := range []string{"", "class_mismatch", "class_unarmed", "file_added_or_deleted", "file_not_allowed", "reviewer_verdict_missing",
		"verdict_stale", "scope_changed", reasonRequiredStageMissing, "oracle_finding_open", "oracle_unrequested"} {
		t.Run(reason, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingHuman)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
			g.f.SetChecks(12, green("SUCCESS"))
			g.handedOff(t, reason, 0)
			tk := g.reconcile(t, "3buqdlot", 1)
			if f := g.r.factsFor(g.r.Cfg.Current(), tk); tk.Status.Reason != reason || !f.MergeByApproval {
				t.Fatalf("%s, asks for an approval: %t", tk.Status.Reason, f.MergeByApproval)
			}
			approve(g, t, 77, "abc")
			g.approvalSettles()
			if g.reconcile(t, "3buqdlot", 3); len(g.f.Armed()) != 1 {
				t.Fatalf("the approval merges nothing: %v", g.f.Armed())
			}
		})
	}
}
