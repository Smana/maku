// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"slices"
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/runs"
)

// #811: an issue closed while its task waits in Queued stops the task as issue_closed right after
// slotFree admits it (off the 5-minute probe clock), without creating any run claim.
func TestIssueClosedInQueuedStopsBeforeClaim(t *testing.T) {
	tk := issueTask("3buqdlot", 7, "fix the broken link")
	g := newRig(t, tk)
	c := cfg()
	c.Caps.ConcurrentRuns = 1
	g.r.Cfg = c
	clock := now
	g.r.Now = func() time.Time { return clock }

	// Occupy the single concurrent run slot with another task's run.
	g.runs.runs["other-run-1"] = runs.Run{ID: "other-run-1", TaskID: "other", Principal: runs.PrincipalFactory, Phase: "Running"}
	g.f.SetIssue(forge.Issue{Number: 7, State: "OPEN", Title: "link"})

	// Advance through Received -> Triaged -> Queued (held on waiting_concurrent_runs).
	// The 5-minute probe clock is now stamped at T=0.
	got := g.reconcile(t, "3buqdlot", 4)
	if got.Status.Phase != v1alpha1.PhaseQueued || len(g.runs.specs) != 0 {
		t.Fatalf("phase=%s specs=%d, want Queued with 0 claims", got.Status.Phase, len(g.runs.specs))
	}

	// Only 10 seconds later (well inside the 5-minute probe clock), the issue closes and the slot frees.
	clock = clock.Add(10 * time.Second)
	if err := g.f.CloseIssue(t.Context(), 7); err != nil {
		t.Fatalf("CloseIssue: %v", err)
	}
	delete(g.runs.runs, "other-run-1")

	got = g.reconcile(t, "3buqdlot", 2)
	if got.Status.Phase != v1alpha1.PhaseStopped || got.Status.Reason != StopIssueClosed {
		t.Fatalf("phase=%s reason=%s, want Stopped/%s", got.Status.Phase, got.Status.Reason, StopIssueClosed)
	}
	if len(g.runs.specs) != 0 {
		t.Fatalf("created %d run claims after issue closed, want 0", len(g.runs.specs))
	}
	comments := g.f.Comments(7)
	if !slices.ContainsFunc(comments, func(c string) bool { return strings.Contains(c, "its issue was closed on GitHub") }) {
		t.Fatalf("issue comments %q lack closed-issue stop narration", comments)
	}
	if slices.ContainsFunc(g.metrics.recorded, func(s string) bool { return strings.HasPrefix(s, "intervention stop") }) {
		t.Fatalf("issue_closed counted as a human stop intervention: %v", g.metrics.recorded)
	}
}

// #811: an issue closed after the task already has a pull request does not stop the task; instead,
// its room receives one note saying the pull request stays for a maintainer.
func TestIssueClosedWithPRDoesNotStopAndNotesRoomOnce(t *testing.T) {
	tk := issueTask("3buqdlot", 7, "fix the broken link")
	g := newRig(t, tk)
	clock := now
	g.r.Now = func() time.Time { return clock }
	g.f.SetIssue(forge.Issue{Number: 7, State: "OPEN", Title: "link"})

	// Advance to Implementing, then attach an open PR as if the implementer opened one.
	got := g.reconcile(t, "3buqdlot", 4)
	if got.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("phase=%s, want Implementing", got.Status.Phase)
	}
	pr, err := g.f.CreatePR(t.Context(), "main", "agent/3buqdlot", "fix", "body", false)
	if err != nil {
		t.Fatalf("CreatePR: %v", err)
	}
	got.Status.PullRequest = &v1alpha1.PullRequestRef{Number: pr.Number, URL: pr.URL, HeadSHA: pr.HeadSHA}
	got.Status.Phase = v1alpha1.PhaseAwaitingHuman
	if err := g.c.Status().Update(t.Context(), got); err != nil {
		t.Fatalf("status update: %v", err)
	}

	// Close the issue and advance past the 5-minute probe clock.
	if err := g.f.CloseIssue(t.Context(), 7); err != nil {
		t.Fatalf("CloseIssue: %v", err)
	}
	clock = clock.Add(issueProbeEvery + time.Second)
	got = g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase == v1alpha1.PhaseStopped {
		t.Fatalf("task with PR was stopped (reason=%s), want it to continue", got.Status.Reason)
	}

	// Advance another 5 minutes and reconcile again: room note must appear only once.
	clock = clock.Add(issueProbeEvery + time.Second)
	got = g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase == v1alpha1.PhaseStopped {
		t.Fatalf("task with PR was stopped on second probe (reason=%s)", got.Status.Reason)
	}

	var notes int
	for _, msg := range g.log.states {
		if msg == issueClosedPRNote {
			notes++
		}
	}
	if notes != 1 {
		t.Fatalf("room notes %v = %d occurrences of %q, want 1", g.log.states, notes, issueClosedPRNote)
	}
}

// #811: an issue closed while a task is Implementing (before any PR) stops on the 5-minute probe
// clock, revoking its run; reopening the issue does not revive the stopped task.
func TestIssueClosedBeforePRStopsOnClockAndReopenDoesNotRevive(t *testing.T) {
	tk := issueTask("3buqdlot", 7, "fix the broken link")
	g := newRig(t, tk)
	clock := now
	g.r.Now = func() time.Time { return clock }
	g.f.SetIssue(forge.Issue{Number: 7, State: "OPEN", Title: "link"})

	got := g.reconcile(t, "3buqdlot", 4)
	if got.Status.Phase != v1alpha1.PhaseImplementing || len(g.runs.runs) != 1 {
		t.Fatalf("phase=%s runs=%d, want Implementing with 1 run", got.Status.Phase, len(g.runs.runs))
	}

	if err := g.f.CloseIssue(t.Context(), 7); err != nil {
		t.Fatalf("CloseIssue: %v", err)
	}
	// Within the 5-minute window: still running.
	clock = clock.Add(time.Minute)
	got = g.reconcile(t, "3buqdlot", 1)
	if got.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("phase=%s before probe clock elapsed, want Implementing", got.Status.Phase)
	}

	// After 5 minutes: probed and stopped.
	clock = clock.Add(issueProbeEvery)
	got = g.reconcile(t, "3buqdlot", 2)
	if got.Status.Phase != v1alpha1.PhaseStopped || got.Status.Reason != StopIssueClosed {
		t.Fatalf("phase=%s reason=%s, want Stopped/%s", got.Status.Phase, got.Status.Reason, StopIssueClosed)
	}
	if len(g.runs.runs) != 0 {
		t.Fatalf("runs remaining after stop = %d, want 0", len(g.runs.runs))
	}

	// Reopen the issue: a Stopped task is never revived.
	g.f.SetIssue(forge.Issue{Number: 7, State: "OPEN", Title: "link"})
	clock = clock.Add(issueProbeEvery)
	got = g.reconcile(t, "3buqdlot", 2)
	if got.Status.Phase != v1alpha1.PhaseStopped || got.Status.Reason != StopIssueClosed {
		t.Fatalf("phase=%s reason=%s after reopen, want Stopped/%s", got.Status.Phase, got.Status.Reason, StopIssueClosed)
	}
}
