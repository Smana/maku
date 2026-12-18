// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"errors"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
)

const (
	reuseHeadA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	reuseHeadB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func reuseTestConfig(ar *config.ApprovalReuse) *config.Config {
	cfg := armCfg()
	cfg.Repositories[0].Merge.ApproveToMerge = true
	cfg.Repositories[0].Merge.ApprovalReuse = ar
	cfg.Repositories[0].Maintainers = []string{"Smana", "octocat"}
	cfg.Repositories[0].Classes["protected-class"] = config.Class{
		ProtectedFiles:   []string{`^infra/secret\.yaml$`},
		RequiresApproval: []config.ApprovalLeaf{{ChangedFiles: []string{`^api/v1/`}}},
	}
	return cfg
}

func reuseTestInputs(cfg *config.Config, trigger string, reused int) ArmInputs {
	ended := metav1.NewTime(now.Add(-2 * time.Minute))
	boundAt := metav1.NewTime(now.Add(-5 * time.Minute))
	tk := &v1alpha1.Task{
		Spec: v1alpha1.TaskSpec{
			Repository:     cfg.Repositories[0].Name,
			PredictedClass: "review",
			Template:       "pair",
		},
		Status: v1alpha1.TaskStatus{
			Verdict: "approve",
			Runs: []v1alpha1.RunRecord{
				{ID: "run00001", Role: "implementer", Trigger: "initial", Finished: &ended},
				{ID: "run00002", Role: "implementer", Trigger: trigger, Finished: &ended},
			},
			PullRequest: &v1alpha1.PullRequestRef{
				Number:  12,
				HeadSHA: reuseHeadB,
				Approval: &v1alpha1.ApprovalRef{
					By:       "Smana",
					Commit:   reuseHeadA,
					ReviewID: 77,
					BoundAt:  &boundAt,
					Reused:   reused,
				},
			},
		},
	}
	return ArmInputs{
		PR: forge.PR{
			Number:  12,
			State:   "OPEN",
			BaseRef: "main",
			HeadRef: "agent/3buqdlot",
			HeadSHA: reuseHeadB,
			Author:  cfg.AgentsLogin,
			Reviews: []forge.Review{
				{ID: 77, Author: "Smana", State: "APPROVED", Commit: reuseHeadA, At: now.Add(-5 * time.Minute)},
			},
		},
		Checks:       green("SUCCESS"),
		Task:         tk,
		Cfg:          cfg,
		ReportedHead: reuseHeadB,
		HeadPushedAt: now.Add(-3 * time.Minute),
		Verifiers: []v1alpha1.RunRecord{
			{ID: "rev00001", Role: "reviewer", Verdict: "approve", HeadSHA: reuseHeadB, Finished: &ended},
		},
		DiffRead: true,
		Stats:    []forge.FileStat{{Path: "pkg/a.go", Status: "modified", Additions: 2, Deletions: 1}},
		Reuse: ReuseRead{
			Read:      true,
			Delta:     []forge.FileStat{{Path: "pkg/a.go", Status: "modified", Additions: 2, Deletions: 1}},
			BasePaths: []string{"pkg/a.go", "pkg/b.go"},
		},
	}
}

func TestApprovalReuseDecideArmRules(t *testing.T) {
	defaultAR := func() *config.ApprovalReuse {
		return &config.ApprovalReuse{
			SameFiles:  true,
			CIFixPaths: []string{`^go\.sum$`, `_test\.go$`},
			MaxLines:   40,
			MaxPushes:  2,
		}
	}

	cases := map[string]struct {
		mutate      func(in *ArmInputs, cfg *config.Config)
		wantVerdict string
		wantReason  string
		wantDetail  string
		wantReuse   string
		wantOutcome string
	}{
		"same_files success": {
			mutate:      func(*ArmInputs, *config.Config) {},
			wantVerdict: "arm",
			wantReason:  "maintainer_approved",
			wantReuse:   reuseHeadA[:12] + ":same_files",
			wantOutcome: "reused",
		},
		"ci_fix success": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.Reuse.Delta = []forge.FileStat{{Path: "go.sum", Status: "modified", Additions: 5, Deletions: 2}}
				in.Reuse.BasePaths = []string{"pkg/a.go"}
			},
			wantVerdict: "arm",
			wantReason:  "maintainer_approved",
			wantReuse:   reuseHeadA[:12] + ":ci_fix",
			wantOutcome: "reused",
		},
		"ci_fix refused when trigger is not ci": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.Task.Status.Runs[1].Trigger = "human"
				in.Reuse.Delta = []forge.FileStat{{Path: "go.sum", Status: "modified", Additions: 2, Deletions: 0}}
				in.Reuse.BasePaths = []string{"pkg/a.go"}
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
			wantDetail:  "same_files",
			wantOutcome: "same_files",
		},
		"same_files failed on new file": {
			mutate: func(in *ArmInputs, cfg *config.Config) {
				cfg.Repositories[0].Merge.ApprovalReuse.CIFixPaths = nil
				in.Reuse.Delta = []forge.FileStat{{Path: "pkg/new.go", Status: "added", Additions: 3}}
				in.Reuse.BasePaths = []string{"pkg/a.go"}
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
			wantDetail:  "same_files",
			wantOutcome: "same_files",
		},
		"ci_fix_paths failed on unmatched file": {
			mutate: func(in *ArmInputs, cfg *config.Config) {
				cfg.Repositories[0].Merge.ApprovalReuse.SameFiles = false
				in.Reuse.Delta = []forge.FileStat{{Path: "pkg/other.go", Status: "modified", Additions: 3}}
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
			wantDetail:  "ci_fix_paths",
			wantOutcome: "ci_fix_paths",
		},
		"max_lines exceeded": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.Reuse.Delta = []forge.FileStat{{Path: "pkg/a.go", Status: "modified", Additions: 25, Deletions: 16}}
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
			wantDetail:  "max_lines",
			wantOutcome: "max_lines",
		},
		"third push exceeds maxPushes 2": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.Task.Status.PullRequest.Approval.Reused = 2
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
			wantDetail:  "max_pushes",
			wantOutcome: "max_pushes",
		},
		"not_descendant on rebase or force push": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.Reuse.NotDescendant = true
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
			wantDetail:  "not_descendant",
			wantOutcome: "not_descendant",
		},
		"unreadable on truncated compare": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.Reuse.Unreadable = true
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
			wantDetail:  "unreadable",
			wantOutcome: "unreadable",
		},
		"guarded gate path": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.Reuse.Delta = []forge.FileStat{{Path: ".github/workflows/ci.yml", Status: "modified", Additions: 1}}
				in.Reuse.BasePaths = []string{".github/workflows/ci.yml"}
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
			wantDetail:  "guarded_path",
			wantOutcome: "guarded_path",
		},
		"guarded steering path": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.Reuse.Delta = []forge.FileStat{{Path: ".github/agent-factory/steering/review.md", Status: "modified", Additions: 1}}
				in.Reuse.BasePaths = []string{".github/agent-factory/steering/review.md"}
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
			wantDetail:  "guarded_path",
			wantOutcome: "guarded_path",
		},
		"guarded upkeep path": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.Reuse.Delta = []forge.FileStat{{Path: ".github/agent-factory/upkeep/deps.md", Status: "modified", Additions: 1}}
				in.Reuse.BasePaths = []string{".github/agent-factory/upkeep/deps.md"}
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
			wantDetail:  "guarded_path",
			wantOutcome: "guarded_path",
		},
		"guarded skill path": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.Reuse.Delta = []forge.FileStat{{Path: ".agents/skills/demo/SKILL.md", Status: "modified", Additions: 1}}
				in.Reuse.BasePaths = []string{".agents/skills/demo/SKILL.md"}
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
			wantDetail:  "guarded_path",
			wantOutcome: "guarded_path",
		},
		"guarded protectedFiles": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.Reuse.Delta = []forge.FileStat{{Path: "infra/secret.yaml", Status: "modified", Additions: 1}}
				in.Reuse.BasePaths = []string{"infra/secret.yaml"}
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
			wantDetail:  "guarded_path",
			wantOutcome: "guarded_path",
		},
		"guarded requiresApproval": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.Reuse.Delta = []forge.FileStat{{Path: "api/v1/types.go", Status: "modified", Additions: 1}}
				in.Reuse.BasePaths = []string{"api/v1/types.go"}
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
			wantDetail:  "guarded_path",
			wantOutcome: "guarded_path",
		},
		"veto by another maintainer stops reuse": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.PR.Reviews = append(in.PR.Reviews, forge.Review{
					ID: 88, Author: "octocat", State: "CHANGES_REQUESTED", Commit: reuseHeadB, At: now.Add(-1 * time.Minute),
				})
			},
			wantVerdict: "human",
			wantReason:  "changes_requested",
		},
		"dismissed bound approval stops reuse": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.PR.Reviews = append(in.PR.Reviews,
					forge.Review{ID: 78, Author: "Smana", State: "DISMISSED", Commit: reuseHeadA, At: now.Add(-1 * time.Minute)},
					forge.Review{ID: 79, Author: "octocat", State: "APPROVED", Commit: reuseHeadA, At: now.Add(-4 * time.Minute)},
				)
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
		},
		"stale reviewer verdict on B holds for re-review": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.Verifiers[0].HeadSHA = reuseHeadA
			},
			wantVerdict: "human",
			wantReason:  "verdict_stale",
		},
		"push after runs ended hands off as human_commit_in_pr": {
			mutate: func(in *ArmInputs, _ *config.Config) {
				in.HeadPushedAt = now.Add(-30 * time.Second)
			},
			wantVerdict: "human",
			wantReason:  "human_commit_in_pr",
		},
		"approvalReuse off stays stale": {
			mutate: func(_ *ArmInputs, cfg *config.Config) {
				cfg.Repositories[0].Merge.ApprovalReuse = nil
			},
			wantVerdict: "human",
			wantReason:  "approval_stale",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := reuseTestConfig(defaultAR())
			in := reuseTestInputs(cfg, "ci", 0)
			tc.mutate(&in, cfg)
			d := DecideArm(in)
			if d.Verdict != tc.wantVerdict || d.Reason != tc.wantReason {
				t.Fatalf("DecideArm = (%s, %s, detail=%q), want (%s, %s, detail=%q)",
					d.Verdict, d.Reason, d.Detail, tc.wantVerdict, tc.wantReason, tc.wantDetail)
			}
			if d.Detail != tc.wantDetail {
				t.Fatalf("Detail = %q, want %q", d.Detail, tc.wantDetail)
			}
			if d.Rows.Reuse != tc.wantReuse {
				t.Fatalf("Rows.Reuse = %q, want %q", d.Rows.Reuse, tc.wantReuse)
			}
			if d.ReuseOutcome != tc.wantOutcome {
				t.Fatalf("ReuseOutcome = %q, want %q", d.ReuseOutcome, tc.wantOutcome)
			}
		})
	}
}

func TestReconcilerApprovalReuseSameFilesAndCIFix(t *testing.T) {
	for name, tc := range map[string]struct {
		trigger   string
		delta     []forge.FileStat
		baseFiles []forge.FilePatch
		wantRule  string
		wantText  string
	}{
		"same_files": {
			trigger:   "human",
			delta:     []forge.FileStat{{Path: "pkg/a.go", Status: "modified", Additions: 3, Deletions: 1}},
			baseFiles: []forge.FilePatch{{Path: "pkg/a.go", Status: "modified"}},
			wantRule:  "same_files",
			wantText:  "inside the files approved",
		},
		"ci_fix": {
			trigger:   "ci",
			delta:     []forge.FileStat{{Path: "go.sum", Status: "modified", Additions: 4, Deletions: 2}},
			baseFiles: []forge.FilePatch{{Path: "pkg/a.go", Status: "modified"}},
			wantRule:  "ci_fix",
			wantText:  "matching the repository's CI-fix paths",
		},
	} {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
			g.r.Cfg.Current().Repositories[0].Merge.ApprovalReuse = &config.ApprovalReuse{
				SameFiles:  true,
				CIFixPaths: []string{`^go\.sum$`},
				MaxLines:   40,
				MaxPushes:  2,
			}
			ended := metav1.NewTime(now.Add(-2 * time.Minute))
			boundAt := metav1.NewTime(now.Add(-10 * time.Minute))
			g.patch(t, func(tk *v1alpha1.Task) {
				tk.Spec.Template = "solo"
				tk.Status.Runs = []v1alpha1.RunRecord{
					{ID: rid(0), Role: "implementer", Trigger: tc.trigger, Finished: &ended},
				}
				tk.Status.PullRequest.HeadSHA = reuseHeadB
				tk.Status.PullRequest.Approval = &v1alpha1.ApprovalRef{
					By:       "Smana",
					Commit:   reuseHeadA,
					ReviewID: 77,
					BoundAt:  &boundAt,
					Reused:   0,
				}
			})
			g.log.handoff(rid(0), reuseHeadB)
			pr := gatePR(reuseHeadB, rid(0))
			pr.Reviews = []forge.Review{
				{ID: 77, Author: "Smana", State: "APPROVED", Commit: reuseHeadA, At: now.Add(-10 * time.Minute)},
			}
			g.f.SetPR(pr)
			g.f.SetChecks(12, green("SUCCESS"))
			g.f.SetActivity("agent/3buqdlot",
				forge.Push{Type: "push", Actor: g.r.Cfg.Current().AgentsLogin, Before: reuseHeadA, After: reuseHeadB, At: now.Add(-3 * time.Minute)},
				forge.Push{Type: "branch_creation", Actor: g.r.Cfg.Current().AgentsLogin, After: reuseHeadA, At: now.Add(-15 * time.Minute)},
			)
			g.f.SetFileStats(tc.delta...)
			g.f.SetChangedFileStats(reuseHeadA, reuseHeadB, tc.delta, nil)
			g.f.SetCompareFiles("main", reuseHeadA, tc.baseFiles...)

			got := g.reconcile(t, "3buqdlot", 1)
			if got.Status.Phase != v1alpha1.PhaseAutoMerging || got.Status.PullRequest.MergedHow != "approved" {
				t.Fatalf("got phase=%s reason=%s mergedHow=%s", got.Status.Phase, got.Status.Reason, got.Status.PullRequest.MergedHow)
			}
			if got.Status.PullRequest.Approval == nil || got.Status.PullRequest.Approval.Reused != 1 {
				t.Fatalf("Approval = %+v, want Reused=1", got.Status.PullRequest.Approval)
			}
			comments := g.f.Comments(12)
			var reuseIdx, armedIdx = -1, -1
			for i, body := range comments {
				if strings.Contains(body, "carried to `"+reuseHeadB[:12]+"`") {
					reuseIdx = i
					if !strings.Contains(body, tc.wantText) || !strings.Contains(body, "Request changes to stop it.") {
						t.Fatalf("reuse narration = %q", body)
					}
				}
				if strings.Contains(body, "reuse="+reuseHeadA[:12]+":"+tc.wantRule) {
					armedIdx = i
				}
			}
			if reuseIdx < 0 {
				t.Fatalf("missing reuse narration in PR comments: %+v", comments)
			}
			if armedIdx < 0 {
				t.Fatalf("missing reuse= marker in armed comment: %+v", comments)
			}
			if reuseIdx > armedIdx {
				t.Fatalf("reuse narration (%d) posted after armed comment (%d)", reuseIdx, armedIdx)
			}
			wantMetric := "approval_reuse " + tc.wantRule + " reused"
			if !strings.Contains(strings.Join(g.metrics.recorded, "\n"), wantMetric) {
				t.Fatalf("metrics %v missing %q", g.metrics.recorded, wantMetric)
			}
		})
	}
}

func TestReconcilerApprovalReuseBindsOnFreshApproval(t *testing.T) {
	g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
	g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
	g.r.Cfg.Current().Repositories[0].Merge.ApprovalReuse = &config.ApprovalReuse{
		SameFiles: true,
		MaxLines:  40,
		MaxPushes: 2,
	}
	ended := metav1.NewTime(now.Add(-10 * time.Minute))
	g.patch(t, func(tk *v1alpha1.Task) {
		tk.Spec.Template = "solo"
		tk.Status.Runs = []v1alpha1.RunRecord{
			{ID: rid(0), Role: "implementer", Trigger: "initial", Finished: &ended},
		}
		tk.Status.PullRequest.HeadSHA = reuseHeadA
	})
	g.log.handoff(rid(0), reuseHeadA)
	pr := gatePR(reuseHeadA, rid(0))
	pr.Reviews = []forge.Review{
		{ID: 77, Author: "Smana", State: "APPROVED", Commit: reuseHeadA, At: now.Add(-1 * time.Minute)},
	}
	g.f.SetPR(pr)
	g.f.SetChecks(12, green("SUCCESS"))
	g.f.SetActivity("agent/3buqdlot", forge.Push{
		Type: "branch_creation", Actor: g.r.Cfg.Current().AgentsLogin, After: reuseHeadA, At: now.Add(-15 * time.Minute),
	})
	g.f.SetFileStats(forge.FileStat{Path: "pkg/a.go", Status: "modified", Additions: 2})

	got := g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseAutoMerging {
		t.Fatalf("got phase=%s reason=%s", got.Status.Phase, got.Status.Reason)
	}
	ap := got.Status.PullRequest.Approval
	if ap == nil || ap.By != "Smana" || ap.Commit != reuseHeadA || ap.ReviewID != 77 || ap.BoundAt == nil || ap.Reused != 0 {
		t.Fatalf("Approval = %+v, want bound approval of %s", ap, reuseHeadA)
	}
}

func TestReconcilerApprovalReuseFailClosedAndThirdPush(t *testing.T) {
	cases := map[string]struct {
		reused     int
		deltaErr   error
		wantDetail string
	}{
		"rebase not descendant": {
			deltaErr:   forge.ErrNotDescendant,
			wantDetail: "not_descendant",
		},
		"truncated compare": {
			deltaErr:   forge.ErrDiffTooLarge,
			wantDetail: "unreadable",
		},
		"compare api error": {
			deltaErr:   errors.New("github 502"),
			wantDetail: "unreadable",
		},
		"third push hits maxPushes": {
			reused:     2,
			wantDetail: "max_pushes",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			g := mergeRig(t, v1alpha1.PhaseAwaitingCI)
			g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true
			g.r.Cfg.Current().Repositories[0].Merge.ApprovalReuse = &config.ApprovalReuse{
				SameFiles: true,
				MaxLines:  40,
				MaxPushes: 2,
			}
			ended := metav1.NewTime(now.Add(-2 * time.Minute))
			boundAt := metav1.NewTime(now.Add(-10 * time.Minute))
			g.patch(t, func(tk *v1alpha1.Task) {
				tk.Spec.Template = "solo"
				tk.Status.Runs = []v1alpha1.RunRecord{
					{ID: rid(0), Role: "implementer", Trigger: "ci", Finished: &ended},
				}
				tk.Status.PullRequest.HeadSHA = reuseHeadB
				tk.Status.PullRequest.Approval = &v1alpha1.ApprovalRef{
					By:       "Smana",
					Commit:   reuseHeadA,
					ReviewID: 77,
					BoundAt:  &boundAt,
					Reused:   tc.reused,
				}
			})
			g.log.handoff(rid(0), reuseHeadB)
			pr := gatePR(reuseHeadB, rid(0))
			pr.Reviews = []forge.Review{
				{ID: 77, Author: "Smana", State: "APPROVED", Commit: reuseHeadA, At: now.Add(-10 * time.Minute)},
			}
			g.f.SetPR(pr)
			g.f.SetChecks(12, green("SUCCESS"))
			g.f.SetActivity("agent/3buqdlot",
				forge.Push{Type: "push", Actor: g.r.Cfg.Current().AgentsLogin, Before: reuseHeadA, After: reuseHeadB, At: now.Add(-3 * time.Minute)},
				forge.Push{Type: "branch_creation", Actor: g.r.Cfg.Current().AgentsLogin, After: reuseHeadA, At: now.Add(-15 * time.Minute)},
			)
			g.f.SetChangedFileStats(reuseHeadA, reuseHeadB, []forge.FileStat{{Path: "pkg/a.go", Status: "modified", Additions: 1}}, tc.deltaErr)
			g.f.SetCompareFiles("main", reuseHeadA, forge.FilePatch{Path: "pkg/a.go", Status: "modified"})

			got := g.reconcile(t, "3buqdlot", 1)
			if got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "approval_stale" {
				t.Fatalf("got phase=%s reason=%s, want AwaitingHuman approval_stale", got.Status.Phase, got.Status.Reason)
			}
			if !strings.Contains(got.Status.PullRequest.Decision, tc.wantDetail) {
				t.Fatalf("Decision = %q, want substring %q", got.Status.PullRequest.Decision, tc.wantDetail)
			}
		})
	}
}
