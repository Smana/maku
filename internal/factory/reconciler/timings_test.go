// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/runs"
)

func TestSizeBucket(t *testing.T) {
	for name, c := range map[string]struct {
		lines int
		want  string
	}{
		"zero":      {0, "le50"},
		"at 50":     {50, "le50"},
		"at 51":     {51, "le200"},
		"at 200":    {200, "le200"},
		"over 200":  {201, "gt200"},
		"negative?": {-1, "le50"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := sizeBucket(c.lines); got != c.want {
				t.Fatalf("sizeBucket(%d) = %q, want %q", c.lines, got, c.want)
			}
		})
	}
}

func TestRunTimingsOnRunEnd(t *testing.T) {
	t.Run("run ends with timings summary fills RunRecord.Timings, StageRecord.Seconds, and metrics once", func(t *testing.T) {
		g := newRig(t)
		start := now.Add(-5 * time.Minute)
		started := metav1.NewTime(start)
		tk := issueTask("t-timings", 1, "fix thing")
		tk.Status.Phase = v1alpha1.PhaseImplementing
		tk.Status.RoomRef = "room-1"
		tk.Status.Runs = []v1alpha1.RunRecord{{
			ID:       "rrrrrrrr",
			Role:     "implementer",
			Trigger:  "initial",
			Started:  &started,
			StartSeq: 1,
		}}
		g.log.evs = []envelope.Event{{
			Seq:    2,
			Type:   envelope.Message,
			RunID:  "rrrrrrrr",
			Origin: envelope.OriginClient,
			Actor:  envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:rrrrrrrr", Role: "implementer"},
			Payload: envelope.Must(envelope.MessagePayload{
				Kind:     envelope.KindRunTimings,
				Delivery: envelope.DeliveryNone,
				Timings: &envelope.RunTimings{
					Phases:    map[string]int{"boot": 10, "clone": 5, "conversation": 120, "checks": 30, "other": 5},
					CheckRuns: 2,
					Steps:     12,
				},
			}),
		}}
		g.log.end("rrrrrrrr", "Succeeded", "succeeded")

		run := runs.Run{ID: "rrrrrrrr", Role: "implementer", Phase: "Succeeded", Model: "claude-sonnet-4-6"}
		reason := g.r.finished(t.Context(), tk, run)
		if reason != "succeeded" {
			t.Fatalf("reason = %q, want succeeded", reason)
		}
		syncStageCosts(tk)

		cur := current(tk)
		if cur.Timings == nil {
			t.Fatal("cur.Timings = nil, want populated")
		}
		if cur.Timings.Boot == nil || *cur.Timings.Boot != 10 ||
			cur.Timings.Conversation == nil || *cur.Timings.Conversation != 120 ||
			cur.Timings.Install != nil || cur.Timings.Fix != nil ||
			cur.Timings.CheckRuns == nil || *cur.Timings.CheckRuns != 2 ||
			cur.Timings.Steps == nil || *cur.Timings.Steps != 12 {
			t.Fatalf("cur.Timings = %+v", cur.Timings)
		}
		if len(tk.Status.Stages) == 0 || tk.Status.Stages[0].Seconds != 300 {
			t.Fatalf("stages = %+v, want seconds=300", tk.Status.Stages)
		}
		for _, want := range []string{
			"run_duration implementer initial 300",
			"run_phase implementer boot 10",
			"run_phase implementer clone 5",
			"run_phase implementer conversation 120",
			"run_phase implementer checks 30",
			"run_phase implementer other 5",
			"run_step implementer claude-sonnet-4-6 10.00",
			"check_runs implementer 2",
		} {
			if !slices.Contains(g.metrics.recorded, want) {
				t.Errorf("metrics missing %q in %v", want, g.metrics.recorded)
			}
		}
		for _, rec := range g.metrics.recorded {
			if strings.Contains(rec, "run_phase implementer install") || strings.Contains(rec, "run_phase implementer fix") {
				t.Errorf("unexpected absent phase recorded: %s", rec)
			}
		}

		// Calling finished again once cur.Finished is set must not double-emit or overwrite Timings.
		beforeCount := len(g.metrics.recorded)
		_ = g.r.finished(t.Context(), tk, run)
		if len(g.metrics.recorded) != beforeCount {
			t.Fatalf("re-calling finished emitted extra metrics: %v", g.metrics.recorded[beforeCount:])
		}
	})

	t.Run("run ends without timings summary (A7) records duration and stage seconds only", func(t *testing.T) {
		g := newRig(t)
		start := now.Add(-2 * time.Minute)
		started := metav1.NewTime(start)
		tk := issueTask("t-oom", 2, "fix thing")
		tk.Status.Phase = v1alpha1.PhaseImplementing
		tk.Status.RoomRef = "room-2"
		tk.Status.Runs = []v1alpha1.RunRecord{{
			ID:       "oooooooo",
			Role:     "implementer",
			Trigger:  "retry",
			Started:  &started,
			StartSeq: 1,
		}}
		run := runs.Run{ID: "oooooooo", Role: "implementer", Phase: "Failed", Reason: "OOMKilled", Model: "glm-5"}
		_ = g.r.finished(t.Context(), tk, run)
		syncStageCosts(tk)

		cur := current(tk)
		if cur.Timings != nil {
			t.Fatalf("cur.Timings = %+v, want nil", cur.Timings)
		}
		if len(tk.Status.Stages) == 0 || tk.Status.Stages[0].Seconds != 120 {
			t.Fatalf("stages = %+v, want seconds=120", tk.Status.Stages)
		}
		if !slices.Contains(g.metrics.recorded, "run_duration implementer retry 120") {
			t.Fatalf("metrics = %v, want run_duration", g.metrics.recorded)
		}
		for _, rec := range g.metrics.recorded {
			if strings.HasPrefix(rec, "run_phase ") || strings.HasPrefix(rec, "run_step ") || strings.HasPrefix(rec, "check_runs ") {
				t.Errorf("unexpected summary metric without run_timings: %s", rec)
			}
		}
	})

	t.Run("zero steps or zero conversation omits run_step_seconds", func(t *testing.T) {
		g := newRig(t)
		start := now.Add(-1 * time.Minute)
		started := metav1.NewTime(start)
		tk := issueTask("t-nosteps", 3, "fix thing")
		tk.Status.Phase = v1alpha1.PhaseImplementing
		tk.Status.RoomRef = "room-3"
		tk.Status.Runs = []v1alpha1.RunRecord{{
			ID:       "nnnnnnnn",
			Role:     "implementer",
			Trigger:  "initial",
			Started:  &started,
			StartSeq: 1,
		}}
		g.log.evs = []envelope.Event{{
			Seq:    2,
			Type:   envelope.Message,
			RunID:  "nnnnnnnn",
			Origin: envelope.OriginClient,
			Actor:  envelope.Actor{Kind: envelope.ActorAgent, ID: "agent:nnnnnnnn", Role: "implementer"},
			Payload: envelope.Must(envelope.MessagePayload{
				Kind:     envelope.KindRunTimings,
				Delivery: envelope.DeliveryNone,
				Timings:  &envelope.RunTimings{Phases: map[string]int{"boot": 5, "conversation": 40}, Steps: 0},
			}),
		}}
		_ = g.r.finished(t.Context(), tk, runs.Run{ID: "nnnnnnnn", Role: "implementer", Phase: "Succeeded", Model: "glm-5"})
		for _, rec := range g.metrics.recorded {
			if strings.HasPrefix(rec, "run_step ") {
				t.Errorf("unexpected run_step with steps=0: %s", rec)
			}
		}
	})
}

func TestTimeToReady(t *testing.T) {
	t.Run("latches once on reviewer approve and ignores later handoff", func(t *testing.T) {
		g := newRig(t)
		tk := issueTask("t-ready-approve", 4, "fix thing")
		tk.Status.Phase = v1alpha1.PhaseReviewing
		tk.CreationTimestamp = metav1.NewTime(now.Add(-8 * time.Minute))
		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 12, HeadSHA: "abc123"}
		pr := forge.PR{Number: 12, HeadSHA: "abc123", Additions: 20, Deletions: 10}

		g.r.recordReady(t.Context(), tk, &pr)
		if tk.Status.PullRequest.ReadyAt == nil {
			t.Fatal("ReadyAt not set")
		}
		if !slices.Contains(g.metrics.recorded, "time_to_ready standard le50 480") {
			t.Fatalf("metrics = %v, want time_to_ready standard le50 480", g.metrics.recorded)
		}

		// Subsequent call (e.g. later hand-off or re-reconcile) must be a no-op.
		before := len(g.metrics.recorded)
		g.r.Now = func() time.Time { return now.Add(5 * time.Minute) }
		g.r.recordReady(t.Context(), tk, nil)
		if len(g.metrics.recorded) != before {
			t.Fatalf("double recorded time_to_ready: %v", g.metrics.recorded)
		}
	})

	t.Run("no PR (e.g. plan review AwaitingHuman) does not record time_to_ready", func(t *testing.T) {
		g := newRig(t)
		tk := issueTask("t-plan-wait", 5, "fix thing")
		tk.Status.Phase = v1alpha1.PhaseAwaitingHuman
		tk.CreationTimestamp = metav1.NewTime(now.Add(-4 * time.Minute))
		tk.Status.Reason = ReasonPlanReview
		g.r.recordReady(t.Context(), tk, nil)
		for _, rec := range g.metrics.recorded {
			if strings.HasPrefix(rec, "time_to_ready ") {
				t.Errorf("unexpected time_to_ready without PR: %s", rec)
			}
		}
	})

	t.Run("AwaitingHuman with PR reads PR size via forge when pr is nil", func(t *testing.T) {
		g := newRig(t)
		tk := issueTask("t-handoff", 6, "fix thing")
		tk.Status.Phase = v1alpha1.PhaseAwaitingHuman
		tk.CreationTimestamp = metav1.NewTime(now.Add(-12 * time.Minute))
		tk.Status.Profile = &v1alpha1.ProfileStatus{Name: "careful"}
		tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 15, HeadSHA: "def456"}
		g.f.SetPR(forge.PR{Number: 15, Additions: 80, Deletions: 40})

		g.r.recordReady(t.Context(), tk, nil)
		if tk.Status.PullRequest.ReadyAt == nil {
			t.Fatal("ReadyAt not set")
		}
		if !slices.Contains(g.metrics.recorded, "time_to_ready careful le200 720") {
			t.Fatalf("metrics = %v, want time_to_ready careful le200 720", g.metrics.recorded)
		}
	})
}

func TestTimeToMerge(t *testing.T) {
	for _, how := range []string{"auto", "approved", "human"} {
		t.Run(how, func(t *testing.T) {
			g := newRig(t)
			tk := issueTask("t-merge-"+how, 7, "fix thing")
			tk.Status.Phase = v1alpha1.PhaseAutoMerging
			tk.CreationTimestamp = metav1.NewTime(now.Add(-15 * time.Minute))
			mergedAt := metav1.NewTime(now)
			tk.Status.PullRequest = &v1alpha1.PullRequestRef{Number: 20, MergedAt: &mergedAt}
			pr := forge.PR{Number: 20, Additions: 150, Deletions: 100, MergedAt: now}

			g.r.recordMerged(t.Context(), tk, pr, how)
			want := "time_to_merge standard gt200 " + how + " 900"
			if !slices.Contains(g.metrics.recorded, want) {
				t.Fatalf("metrics = %v, want %q", g.metrics.recorded, want)
			}
		})
	}
}
