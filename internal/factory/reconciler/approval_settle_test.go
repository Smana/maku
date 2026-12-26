// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/runs"
)

// approvedInputs is an agents pull request whose head the task's run pushed ten minutes before it
// ended at now, with the reviews given.
func approvedInputs(reviews ...forge.Review) ArmInputs {
	cfg := armCfg()
	cfg.Repositories[0].Merge.ApproveToMerge = true
	cfg.Repositories[0].Maintainers = append(cfg.Repositories[0].Maintainers, "octocat")
	cfg.Repositories[0].Classes["docs-links"] = config.Class{Shadow: true}
	pr := agentPR()
	pr.Reviews = reviews
	tk := armTask("docs-links", "solo", "")
	end := metav1.NewTime(now)
	tk.Status.Runs[1].Finished = &end
	return ArmInputs{PR: pr, Checks: green("SUCCESS"), Task: tk, Cfg: cfg, ReportedHead: head, HeadPushedAt: now.Add(-10 * time.Minute),
		Files: changed("[a](old.md)", "[a](new.md)"), DiffRead: true}
}

// approvalSettles moves the clock past pushRecordGrace for an approval given up to ten minutes after now.
func (g *rig) approvalSettles() {
	g.r.Now = func() time.Time { return now.Add(10*time.Minute + pushRecordGrace) }
}

// #304 R1: GitHub records a push a little after it lands, so a push the approval could have bound to
// may be missing from the activity the gate reads. An approval arms only once it is older than
// pushRecordGrace: every push before it is recorded by then.
func TestAnApprovalWaitsForThePushRecord(t *testing.T) {
	at := now.Add(10 * time.Minute)
	fresh := forge.Review{ID: 2, Author: "Smana", State: "APPROVED", Commit: head, At: at}
	settled := forge.Review{ID: 1, Author: "octocat", State: "APPROVED", Commit: head, At: at.Add(-pushRecordGrace)}
	veto := forge.Review{ID: 3, Author: "octocat", State: "CHANGES_REQUESTED", Commit: head, At: at}
	for name, c := range map[string]struct {
		reviews         []forge.Review
		at              time.Time
		verdict, reason string
	}{
		"just approved waits":                         {[]forge.Review{fresh}, at, "wait", "approval_settling"},
		"a second under the grace waits":              {[]forge.Review{fresh}, at.Add(pushRecordGrace - time.Second), "wait", "approval_settling"},
		"at the grace arms":                           {[]forge.Review{fresh}, at.Add(pushRecordGrace), "arm", "maintainer_approved"},
		"an older valid approval beside it arms":      {[]forge.Review{fresh, settled}, at, "arm", "maintainer_approved"},
		"a request for changes vetoes without a wait": {[]forge.Review{fresh, veto}, at, "human", "changes_requested"},
	} {
		t.Run(name, func(t *testing.T) {
			in := approvedInputs(c.reviews...)
			in.Now = c.at
			if d := DecideArm(in); d.Verdict != c.verdict || d.Reason != c.reason {
				t.Fatalf("%s %s, want %s %s", d.Verdict, d.Reason, c.verdict, c.reason)
			}
		})
	}
}

// #304 R1 at the gate: a fresh approval stays in AwaitingCI, past the CI bound included, since the
// wait is its own and short; the next pass past the grace merges on it.
func TestTheGateMergesAnApprovalOnceItSettles(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.r.Cfg.Current().Repositories[0].Classes["docs-links"] = config.Class{}                                           // unarmed: only the approval can merge it
	g.r.Cfg.Current().Repositories[0].Classes["revert"] = config.Class{Live: true, Oracle: &config.Oracle{Probe: "x"}} // live, never a diff's (MR1)
	g.setPhaseSince(t, "3buqdlot", now.Add(-48*time.Hour))
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.Reviews = []forge.Review{{ID: 77, Author: "Smana", State: "APPROVED", Commit: "abc", At: now}}
	g.f.SetPR(pr)
	g.f.SetChecks(12, green("SUCCESS"))
	if got := g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingCI || got.Status.Reason != "approval_settling" || len(g.f.Armed()) != 0 {
		t.Fatalf("%s %s armed %v, want AwaitingCI approval_settling", got.Status.Phase, got.Status.Reason, g.f.Armed())
	}
	g.r.Now = func() time.Time { return now.Add(pushRecordGrace) }
	if got := g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAutoMerging || got.Status.PullRequest.MergedHow != "approved" {
		t.Fatalf("%s %s, want AutoMerging", got.Status.Phase, got.Status.Reason)
	}
}

// #304 R1: an approval submitted again between the decision and the merge call is a fresh one: the
// task goes back to wait, with nothing merged and nothing asked of a human.
func TestAnApprovalRenewedBeforeTheMergeWaits(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.r.Cfg.Current().Repositories[0].Classes["docs-links"] = config.Class{}
	g.r.Cfg.Current().Repositories[0].Classes["revert"] = config.Class{Live: true, Oracle: &config.Oracle{Probe: "x"}}
	pr, _ := g.f.PullRequest(t.Context(), 12)
	pr.Reviews = []forge.Review{{ID: 77, Author: "Smana", State: "APPROVED", Commit: "abc", At: now.Add(-pushRecordGrace)}}
	g.f.SetPR(pr)
	g.f.SetChecks(12, green("SUCCESS"))
	g.r.Forge = &pullRequestRace{TaskForge: g.f, store: g.f.SetPR, mutate: func(pr *forge.PR) {
		pr.Reviews = []forge.Review{{ID: 78, Author: "Smana", State: "APPROVED", Commit: "abc", At: now}}
	}}
	if got := g.reconcile(t, "3buqdlot", 1); got.Status.Phase != v1alpha1.PhaseAwaitingCI || got.Status.Reason != "approval_settling" || len(g.f.Armed()) != 0 {
		t.Fatalf("%s %s armed %v, want AwaitingCI approval_settling", got.Status.Phase, got.Status.Reason, g.f.Armed())
	}
}

// #304 R2: during a factory outage a run's Finished is stamped late. A push after the run's own end
// is not the run's, whenever the factory noticed; retrySkew covers the cluster's clock against GitHub's.
func TestAPushAfterTheRunsOwnEndIsNotTheRuns(t *testing.T) {
	own := now.Add(-20 * time.Minute) // the factory saw the end at now
	for name, c := range map[string]struct {
		endedAt         *metav1.Time
		pushed          time.Time
		verdict, reason string
	}{
		"pushed in the gap the outage left":         {&metav1.Time{Time: own}, now.Add(-10 * time.Minute), "human", "human_commit_in_pr"},
		"pushed before the run's own end":           {&metav1.Time{Time: own}, own.Add(-time.Second), "arm", "maintainer_approved"},
		"pushed within the clock skew of that end":  {&metav1.Time{Time: own}, own.Add(retrySkew), "arm", "maintainer_approved"},
		"pushed past that skew":                     {&metav1.Time{Time: own}, own.Add(retrySkew + time.Second), "human", "human_commit_in_pr"},
		"no end reported: the factory's own stamp":  {nil, now.Add(-10 * time.Minute), "arm", "maintainer_approved"},
		"the skew never passes the factory's stamp": {&metav1.Time{Time: now}, now.Add(time.Second), "human", "human_commit_in_pr"},
	} {
		t.Run(name, func(t *testing.T) {
			in := approvedInputs(forge.Review{ID: 1, Author: "Smana", State: "APPROVED", Commit: head, At: now.Add(time.Hour)})
			in.Task.Status.Runs[1].EndedAt, in.HeadPushedAt = c.endedAt, c.pushed
			if d := DecideArm(in); d.Verdict != c.verdict || d.Reason != c.reason {
				t.Fatalf("%s %s, want %s %s", d.Verdict, d.Reason, c.verdict, c.reason)
			}
		})
	}
}

// #304 R2: the run's own finish time reaches its record when the factory first sees the end.
func TestARunsOwnEndIsRecorded(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.reconcile(t, "3buqdlot", 3)
	own := now.Add(-20 * time.Minute)
	g.runs.set(rid(0), "Succeeded")
	r := g.runs.runs[rid(0)]
	r.Finished = own
	g.runs.runs[rid(0)] = r
	rec := g.reconcile(t, "3buqdlot", 1).Status.Runs[0]
	if rec.EndedAt == nil || !rec.EndedAt.Time.Equal(own) || rec.Finished == nil || !rec.Finished.Time.Equal(now) {
		t.Fatalf("endedAt %v finished %v, want %v and %v", rec.EndedAt, rec.Finished, own, now)
	}
}

// closeRuns records it too, and a claim that reported no end leaves it unset.
func TestCloseRunsRecordsTheRunsOwnEnd(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	tk := g.reconcile(t, "3buqdlot", 3)
	own := now.Add(-20 * time.Minute)
	g.runs.runs[rid(0)] = runs.Run{ID: rid(0), Phase: "Succeeded", Finished: own}
	tk.Status.Runs = append(tk.Status.Runs, v1alpha1.RunRecord{ID: rid(1), Role: "implementer", Trigger: "retry"}) // its claim is gone
	g.r.closeRuns(t.Context(), tk, "Failed", "stuck")
	if rec := tk.Status.Runs[0]; rec.EndedAt == nil || !rec.EndedAt.Time.Equal(own) {
		t.Fatalf("endedAt %v, want %v", rec.EndedAt, own)
	}
	if rec := tk.Status.Runs[1]; rec.EndedAt != nil || rec.Finished == nil {
		t.Fatalf("endedAt %v finished %v, want none and a stamp", rec.EndedAt, rec.Finished)
	}
}
