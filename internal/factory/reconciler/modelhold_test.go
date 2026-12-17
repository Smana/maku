// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"slices"
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/runs"
)

// refuse ends run id as the broker records a run the model provider refused (#450).
func (g *rig) refuse(id, reason string) {
	r := g.runs.runs[id]
	r.Phase = "Failed"
	g.runs.runs[id] = r
	g.log.end(id, "Failed", reason)
}

// #450: the provider refused the run (an empty wallet). The task holds in Queued with the reason
// and a backoff, the room and the issue say so, and nothing escalates to a human.
func TestAProviderRefusalHoldsTheTaskWithABackoff(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.reconcile(t, "3buqdlot", 3)
	g.refuse(rid(0), "model_unavailable_billing")
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseQueued || tk.Status.Reason != "model_unavailable_billing" || tk.Status.ModelHolds != 1 ||
		tk.Status.ModelHoldUntil == nil || len(g.runs.specs) != 1 {
		t.Fatalf("%s %q holds=%d until=%v runs=%d", tk.Status.Phase, tk.Status.Reason, tk.Status.ModelHolds, tk.Status.ModelHoldUntil, len(g.runs.specs))
	}
	if !slices.Contains(g.metrics.recorded, "model_refused billing implementer") {
		t.Fatalf("metrics %v", g.metrics.recorded)
	}
	if c := strings.Join(g.f.Comments(7), "\n"); !strings.Contains(c, "the model provider refused: billing") || strings.Contains(c, "stopped on an error") {
		t.Fatalf("%q", c)
	}
	// Still inside the backoff: no run starts.
	g.reconcile(t, "3buqdlot", 2)
	if len(g.runs.specs) != 1 {
		t.Fatalf("a run started inside the backoff: %d", len(g.runs.specs))
	}
	// Past it, the same work runs again as a resume.
	g.r.Now = func() time.Time { return now.Add(time.Hour) }
	tk = g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseImplementing || len(g.runs.specs) != 2 || tk.Status.Runs[1].Trigger != "resume" {
		t.Fatalf("%s runs=%d %+v", tk.Status.Phase, len(g.runs.specs), tk.Status.Runs)
	}
}

// The hold is bounded: past ModelHoldLimit consecutive refusals the task escalates, with the
// provider's cause as its reason, so it cannot loop forever.
func TestProviderRefusalHoldsAreBounded(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.reconcile(t, "3buqdlot", 3)
	at := now
	for i := range modelHoldLimit {
		g.refuse(rid(i), "model_unavailable_quota")
		tk := g.reconcile(t, "3buqdlot", 1)
		if tk.Status.Phase != v1alpha1.PhaseQueued || int(tk.Status.ModelHolds) != i+1 {
			t.Fatalf("hold %d: %s holds=%d", i+1, tk.Status.Phase, tk.Status.ModelHolds)
		}
		at = at.Add(time.Hour)
		g.r.Now = func() time.Time { return at }
		g.reconcile(t, "3buqdlot", 1) // the next run starts
	}
	g.refuse(rid(modelHoldLimit), "model_unavailable_quota")
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseEscalated || tk.Status.Reason != "model_unavailable_quota" {
		t.Fatalf("%s %q", tk.Status.Phase, tk.Status.Reason)
	}
}

// An ordinary run end clears the count: the bound is on consecutive refusals.
func TestAnotherEndResetsTheModelHolds(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.reconcile(t, "3buqdlot", 3)
	g.refuse(rid(0), "model_unavailable_auth")
	g.reconcile(t, "3buqdlot", 1)
	g.r.Now = func() time.Time { return now.Add(time.Hour) }
	g.reconcile(t, "3buqdlot", 1)
	g.runs.set(rid(1), "Failed")
	g.log.end(rid(1), "Failed", "agent_error")
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.ModelHolds != 0 || tk.Status.ModelHoldUntil != nil {
		t.Fatalf("holds=%d until=%v", tk.Status.ModelHolds, tk.Status.ModelHoldUntil)
	}
}

// #450 with #451: a scoper the provider refused holds like any run, and runs again.
func TestAProviderRefusalHoldsTheScoper(t *testing.T) {
	g := scoperRig(t)
	g.runs.set(rid(0), "Failed")
	g.log.end(rid(0), "Failed", "model_unavailable_billing")
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseQueued || tk.Status.Scope != nil || tk.Status.ModelHolds != 1 || len(g.runs.specs) != 1 {
		t.Fatalf("%s scope=%+v holds=%d runs=%d", tk.Status.Phase, tk.Status.Scope, tk.Status.ModelHolds, len(g.runs.specs))
	}
	g.r.Now = func() time.Time { return now.Add(time.Hour) }
	tk = g.reconcile(t, "3buqdlot", 1)
	if s := g.runs.specs[rid(1)]; s.Role != "triager" || tk.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("%s %+v", tk.Status.Phase, s)
	} else if !strings.Contains(s.TaskText, "model provider was temporarily unavailable") || strings.Contains(s.TaskText, "spot reclaim") {
		t.Fatalf("scoper resumed after model_unavailable must not blame spot reclaim:\n%s", s.TaskText[:min(len(s.TaskText), 500)])
	}
}

// Chained resumes across different interruption causes (model_unavailable -> Disrupted -> model_unavailable)
// always emit exactly one ResumeNotice matching the most recent interruption.
func TestMixedCauseChainedResumesKeepOneAccurateResumeNotice(t *testing.T) {
	g := newRig(t, issueTask("3buqdlot", 7, "x"))
	g.reconcile(t, "3buqdlot", 3)

	// Run 0 fails with model_unavailable_quota -> Run 1 gets model_unavailable notice.
	g.refuse(rid(0), "model_unavailable_quota")
	g.reconcile(t, "3buqdlot", 1)
	at := now.Add(time.Hour)
	g.r.Now = func() time.Time { return at }
	tk := g.reconcile(t, "3buqdlot", 1)
	s1 := g.runs.specs[rid(1)]
	if !strings.HasPrefix(s1.TaskText, ResumeNotice(tk)) || !strings.Contains(s1.TaskText, "model provider was temporarily unavailable") || strings.Contains(s1.TaskText, "spot reclaim") {
		t.Fatalf("run 1 notice wrong:\n%s", s1.TaskText[:min(len(s1.TaskText), 500)])
	}

	// Run 1 is spot-reclaimed -> Run 2 strips old model_unavailable notice and emits spot-reclaim notice once.
	g.lose(rid(1), runs.ReasonDisrupted)
	tk = g.reconcile(t, "3buqdlot", 2)
	s2 := g.runs.specs[rid(2)]
	if !strings.HasPrefix(s2.TaskText, ResumeNotice(tk)) || !strings.Contains(s2.TaskText, "spot reclaim or eviction") ||
		strings.Contains(s2.TaskText, "model provider was temporarily unavailable") || strings.Count(s2.TaskText, "The previous run of agent factory task") != 1 {
		t.Fatalf("run 2 notice wrong:\n%s", s2.TaskText[:min(len(s2.TaskText), 700)])
	}

	// Run 2 fails with model_unavailable_auth -> Run 3 strips spot-reclaim notice and emits model_unavailable notice once.
	g.refuse(rid(2), "model_unavailable_auth")
	g.reconcile(t, "3buqdlot", 1)
	at = at.Add(time.Hour)
	g.r.Now = func() time.Time { return at }
	tk = g.reconcile(t, "3buqdlot", 1)
	s3 := g.runs.specs[rid(3)]
	if !strings.HasPrefix(s3.TaskText, ResumeNotice(tk)) || !strings.Contains(s3.TaskText, "model provider was temporarily unavailable") ||
		strings.Contains(s3.TaskText, "spot reclaim") || strings.Count(s3.TaskText, "The previous run of agent factory task") != 1 {
		t.Fatalf("run 3 notice wrong:\n%s", s3.TaskText[:min(len(s3.TaskText), 700)])
	}
}

// D19, #943: a reviewer refused by its provider is held with the implementer's backoff, spends no
// review round, and is narrated as the provider's refusal, not as a review without a verdict.
func TestAReviewerRefusedByItsProviderIsHeld(t *testing.T) {
	g := pairRig(t)
	g.refuse(rid(1), "model_unavailable_quota")
	tk := g.reconcile(t, "3buqdlot", 1)
	if tk.Status.Phase != v1alpha1.PhaseQueued || tk.Status.Reason != "model_unavailable_quota" || tk.Status.ModelHolds != 1 ||
		tk.Status.ReviewRounds != 0 || tk.Status.Verdict == "none" || tk.Status.NextRole != "reviewer" {
		t.Fatalf("%s %s holds %d rounds %d verdict %q next %q", tk.Status.Phase, tk.Status.Reason, tk.Status.ModelHolds,
			tk.Status.ReviewRounds, tk.Status.Verdict, tk.Status.NextRole)
	}
	if c := strings.Join(g.f.Comments(7), "\n"); strings.Contains(c, "without a verdict") || !strings.Contains(c, "the model provider refused: quota") {
		t.Fatalf("narration:\n%s", c)
	}
	g.reconcile(t, "3buqdlot", 2) // inside the backoff: no run starts
	if len(g.runs.specs) != 2 {
		t.Fatalf("%d runs inside the backoff", len(g.runs.specs))
	}
	g.r.Now = func() time.Time { return now.Add(time.Hour) }
	tk = g.reconcile(t, "3buqdlot", 2)
	if tk.Status.Phase != v1alpha1.PhaseReviewing || g.runs.specs[rid(2)].Role != "reviewer" {
		t.Fatalf("%s: the reviewer runs again after the backoff", tk.Status.Phase)
	}
	g.finish(rid(2), "Succeeded", "agent_finished")
	if tk = g.reconcile(t, "3buqdlot", 1); tk.Status.ModelHolds != 0 {
		t.Fatalf("another end resets the holds: %d", tk.Status.ModelHolds)
	}
}
