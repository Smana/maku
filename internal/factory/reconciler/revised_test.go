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
)

const (
	headBefore = "1111111aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	headAfter  = "a431a2f6bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// Review-driven narration goes where the maintainer reviewed: the pull request once there is one,
// the issue otherwise (cloud-native-ref#2737).
func TestReviewTarget(t *testing.T) {
	for name, c := range map[string]struct {
		issue, pr, want int
	}{
		"the pull request when there is one": {issue: 7, pr: 12, want: 12},
		"the issue before a pull request":    {issue: 7, want: 7},
		"a task without an issue":            {pr: 12, want: 12},
		"nowhere":                            {},
	} {
		t.Run(name, func(t *testing.T) {
			tk := &v1alpha1.Task{Spec: v1alpha1.TaskSpec{Issue: c.issue}}
			if c.pr > 0 {
				tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: c.pr}
			}
			if got := reviewTarget(tk); got != c.want {
				t.Fatalf("reviewTarget = %d, want %d", got, c.want)
			}
		})
	}
}

// The task's own paths: its `## Files` lines and the paths its acceptance check names in code spans.
func TestTaskPaths(t *testing.T) {
	text := "# x\n\n## Acceptance check\n\n`opentofu/AGENTS.md` names the error text; `task check` passes.\n\n" +
		"## Files\n\n- `docs/a.md`\n- `opentofu/AGENTS.md`\n"
	got := taskPaths(text)
	if len(got) != 2 || got[0] != "docs/a.md" || got[1] != "opentofu/AGENTS.md" {
		t.Fatalf("%q", got)
	}
}

// After a maintainer's Request changes, the revision run's end is narrated once on the pull request:
// the new head, the files it changed, and, when it took a path the task names out of the pull request,
// that the scope changed, which the task's reason carries to the room's summary.
func TestRevisionEndIsNarratedOnThePR(t *testing.T) {
	const snapshot = "# opentofu: name the error\n\n## Acceptance check\n\n`opentofu/AGENTS.md` names the error text.\n\n" +
		"## Files\n\n- `opentofu/AGENTS.md`\n"
	for name, c := range map[string]struct {
		head        string
		changed     []string
		prFiles     []string
		factoryHead bool
		want        []string
		unwanted    []string
		wantPhase   string
		wantReason  string
		wantHead    string
	}{
		"a kept path": {
			head: headAfter, changed: []string{"opentofu/AGENTS.md"}, prFiles: []string{"opentofu/AGENTS.md"},
			factoryHead: true,
			want:        []string{"[`a431a2f`](https://github.com/Smana/cloud-native-ref/commit/" + headAfter + ")", "`opentofu/AGENTS.md`", "The reviewer is checking it, then the gate decides."},
			unwanted:    []string{"Scope changed", "re-review"},
			wantPhase:   v1alpha1.PhaseReviewing,
			wantHead:    headAfter,
		},
		"a dropped path": {
			head: headAfter, changed: []string{"opentofu/AGENTS.md", "website/content/docs/reference/commands.md"},
			prFiles:    []string{"website/content/docs/reference/commands.md"},
			want:       []string{"**Scope changed:**", "took `opentofu/AGENTS.md` out of the pull request", "confirm the scope change"},
			wantPhase:  v1alpha1.PhaseAwaitingHuman,
			wantReason: "scope_changed",
			wantHead:   headAfter,
		},
		"no new commit": {
			head:      headBefore,
			want:      []string{"the revision ended without a new commit; read the room for why"},
			unwanted:  []string{"Scope changed", "re-review", "The reviewer is checking it"},
			wantPhase: v1alpha1.PhaseAwaitingHuman,
		},
	} {
		t.Run(name, func(t *testing.T) {
			tk := awaiting()
			tk.Spec.Template = "pair"
			tk.Spec.Text = snapshot
			g := newRig(t, tk, roomOf("3buqdlot"))
			pr := pr12(changes(901, "Smana", "AGENTS.md is a gate path", 5*time.Minute))
			pr.HeadSHA = headBefore
			g.f.SetPR(pr)
			got := g.reconcile(t, "3buqdlot", 2) // Request changes → Queued → the revision runs
			if got.Status.Phase != v1alpha1.PhaseImplementing || got.Status.Runs[1].HeadSHA != headBefore {
				t.Fatalf("%s %+v", got.Status.Phase, got.Status.Runs)
			}
			if cs := g.f.Comments(12); len(cs) != 1 || !strings.Contains(cs[0], "revising after @Smana's review") {
				t.Fatalf("Revising goes on the pull request: PR %q, issue %q", cs, eventCommentBodies(g.f, 7))
			}
			if is := strings.Join(eventCommentBodies(g.f, 7), "\n"); strings.Contains(is, "revis") {
				t.Fatalf("nothing review-driven on the issue (a run's start stays there): %q", is)
			}
			pr.HeadSHA = c.head
			if c.factoryHead {
				g.r.Cfg.Current().AgentsLogin = "ogenki-agents[bot]"
				pr.Author = "ogenki-agents[bot]"
				pr.HeadMessage = "revise\n\nAgent-Run: " + rid(1)
				g.log.handoff(rid(1), c.head)
			}
			g.f.SetPR(pr)
			g.f.SetChangedFiles(headBefore, headAfter, c.changed, nil)
			var fs []forge.FilePatch
			for _, p := range c.prFiles {
				fs = append(fs, forge.FilePatch{Path: p, Status: "modified"})
			}
			g.f.SetPullFiles(12, fs...)
			g.runs.set(rid(1), "Succeeded")
			g.log.end(rid(1), "Succeeded", "agent_finished")
			got = g.reconcile(t, "3buqdlot", 3) // replays included: once per revision
			if got.Status.Phase != c.wantPhase || got.Status.Reason != c.wantReason {
				t.Fatalf("%s %q, want %s %q", got.Status.Phase, got.Status.Reason, c.wantPhase, c.wantReason)
			}
			if c.wantHead != "" && got.Status.PullRequest.HeadSHA != c.wantHead {
				t.Fatalf("HeadSHA = %q, want %q", got.Status.PullRequest.HeadSHA, c.wantHead)
			}
			var revised []string
			for _, b := range g.f.Comments(12) {
				if strings.Contains(b, "event=revised-") {
					revised = append(revised, b)
				}
			}
			if len(revised) != 1 {
				t.Fatalf("one Revised comment on the pull request, got %d: %q", len(revised), g.f.Comments(12))
			}
			for _, w := range c.want {
				if !strings.Contains(revised[0], w) {
					t.Errorf("missing %q in\n%s", w, revised[0])
				}
			}
			for _, w := range c.unwanted {
				if strings.Contains(revised[0], w) {
					t.Errorf("unexpected %q in\n%s", w, revised[0])
				}
			}
			if strings.Contains(revised[0], "AGENTS.md is a gate path") {
				t.Errorf("the review's text is never quoted:\n%s", revised[0])
			}
			if is := strings.Join(eventCommentBodies(g.f, 7), "\n"); strings.Contains(is, "revis") {
				t.Fatalf("nothing review-driven on the issue (a run's start stays there): %q", is)
			}
		})
	}
}

// #887 (D1): after a maintainer requests changes and the revision pushes a new head, the task
// records the revised head, runs the reviewer on it, reaches the merge gate, and returns to the
// gate when the maintainer approves the revised head. A human commit pushed during the revision
// still hands off as human_commit_in_pr without narrating a reviewer pass.
func TestRevisionAfterRequestChangesReachesGateAndApproves(t *testing.T) {
	t.Run("revised head runs reviewer, reaches gate, and merges on approval", func(t *testing.T) {
		g := mergeRig(t, v1alpha1.PhaseAwaitingHuman)
		g.patch(t, func(tk *v1alpha1.Task) {
			tk.Spec.Template = "pair"
			tk.Spec.PredictedClass = "docs-links"
			tk.Status.PullRequest.HeadSHA = headBefore
		})
		g.r.Cfg.Current().Repositories[0].Classes = map[string]config.Class{"docs-links": {Shadow: true}}
		g.r.Cfg.Current().Repositories[0].Merge.ApproveToMerge = true

		pr := forge.PR{
			Number: 12, NodeID: "PR_12", State: "OPEN", Title: "docs: fix a link",
			Author: "ogenki-agents[bot]", BaseRef: "main", HeadRef: "agent/3buqdlot",
			HeadSHA: headBefore, HeadMessage: "docs: fix\n\nAgent-Run: " + rid(0),
			HeadCommittedAt: now.Add(-time.Hour),
			Reviews:         []forge.Review{changes(901, "Smana", "fix the phrasing", 5*time.Minute)},
		}
		g.f.SetPR(pr)

		// Request changes → Queued → revision implementer runs (rid(1)).
		got := g.reconcile(t, "3buqdlot", 2)
		if got.Status.Phase != v1alpha1.PhaseImplementing || len(got.Status.Runs) != 2 || got.Status.Runs[1].HeadSHA != headBefore {
			t.Fatalf("expected revision run on %s, got %s %+v", headBefore, got.Status.Phase, got.Status.Runs)
		}

		// Revision pushes headAfter and finishes.
		pr.HeadSHA = headAfter
		pr.HeadMessage = "docs: revise phrasing\n\nAgent-Run: " + rid(1)
		g.f.SetPR(pr)
		g.f.SetChangedFiles(headBefore, headAfter, []string{testFile}, nil)
		g.log.handoff(rid(1), headAfter)
		g.runs.set(rid(1), "Succeeded")
		g.log.end(rid(1), "Succeeded", "agent_finished")

		// afterWriter updates HeadSHA and queues the reviewer (rid(2)), then starts it on headAfter.
		got = g.reconcile(t, "3buqdlot", 2)
		if got.Status.Phase != v1alpha1.PhaseReviewing || current(got).Role != "reviewer" || current(got).HeadSHA != headAfter {
			t.Fatalf("expected reviewer on %s, got %s %+v", headAfter, got.Status.Phase, current(got))
		}
		if got.Status.PullRequest.HeadSHA != headAfter {
			t.Fatalf("HeadSHA = %q, want %q", got.Status.PullRequest.HeadSHA, headAfter)
		}

		// Reviewer approves headAfter → AwaitingCI → gate sees shadow → AwaitingHuman on headAfter.
		revID := current(got).ID
		g.log.verdict(revID, "approve", headAfter, "looks good")
		g.runs.set(revID, "Succeeded")
		g.log.end(revID, "Succeeded", "agent_finished")
		g.f.SetChecks(12, green("SUCCESS"))

		// Move clock past the revision run's end so the approval binds cleanly.
		finished := metav1.NewTime(now)
		g.patch(t, func(tk *v1alpha1.Task) {
			if len(tk.Status.Runs) >= 2 && tk.Status.Runs[1].Finished == nil {
				tk.Status.Runs[1].Finished = &finished
			}
		})
		got = g.reconcile(t, "3buqdlot", 3)
		if got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.PullRequest.HeadSHA != headAfter {
			t.Fatalf("expected AwaitingHuman on %s after shadow gate, got %s %q head=%q",
				headAfter, got.Status.Phase, got.Status.Reason, got.Status.PullRequest.HeadSHA)
		}

		// Maintainer approves headAfter → approvalReturn re-enters the gate → arms merge on headAfter.
		approvedAt := now.Add(5 * time.Minute)
		g.r.Now = func() time.Time { return approvedAt }
		pr.Reviews = append(pr.Reviews, forge.Review{
			ID: 902, Author: "Smana", State: "APPROVED", Commit: headAfter, At: approvedAt,
		})
		g.f.SetPR(pr)
		got = g.reconcile(t, "3buqdlot", 1)
		if got.Status.Phase != v1alpha1.PhaseAwaitingCI || got.Status.Reason != "reentered_approved" {
			t.Fatalf("expected reentered_approved, got %s %q", got.Status.Phase, got.Status.Reason)
		}
		g.approvalSettles()
		got = g.reconcile(t, "3buqdlot", 1)
		if got.Status.Phase != v1alpha1.PhaseAutoMerging || len(g.f.Armed()) != 1 || g.f.Armed()[0] != "PR_12 "+headAfter {
			t.Fatalf("expected AutoMerging on %s, got %s %q armed=%v", headAfter, got.Status.Phase, got.Status.Reason, g.f.Armed())
		}
	})

	t.Run("human commit during revision hands off without reviewer", func(t *testing.T) {
		tk := awaiting()
		tk.Spec.Template = "pair"
		g := newRig(t, tk, roomOf("3buqdlot"))
		pr := pr12(changes(901, "Smana", "fix it", 5*time.Minute))
		pr.HeadSHA = headBefore
		g.f.SetPR(pr)
		got := g.reconcile(t, "3buqdlot", 2)
		if got.Status.Phase != v1alpha1.PhaseImplementing {
			t.Fatalf("expected Implementing, got %s", got.Status.Phase)
		}
		// Head moved without room handoff / trailer (human commit).
		pr.HeadSHA = headAfter
		g.f.SetPR(pr)
		g.f.SetChangedFiles(headBefore, headAfter, []string{"docs/a.md"}, nil)
		g.runs.set(rid(1), "Succeeded")
		g.log.end(rid(1), "Succeeded", "agent_finished")

		got = g.reconcile(t, "3buqdlot", 2)
		if got.Status.Phase != v1alpha1.PhaseAwaitingHuman || got.Status.Reason != "human_commit_in_pr" {
			t.Fatalf("expected human_commit_in_pr, got %s %q", got.Status.Phase, got.Status.Reason)
		}
		for _, b := range g.f.Comments(12) {
			if strings.Contains(b, "event=revised-") {
				t.Fatalf("unexpected Revised comment on human_commit_in_pr: %s", b)
			}
		}
	})
}
