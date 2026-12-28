// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/factory/triage"
	"github.com/Smana/maku/internal/lessons"
)

type fakeLessons struct {
	mu      sync.Mutex
	taught  []rooms.TeachRequest
	stopped []struct {
		repo   string
		number int
		actor  string
	}
	recalled []rooms.RecallRequest

	teachRes rooms.Lesson
	teachErr error
	stopRes  rooms.Lesson
	stopErr  error
	recallFn func(context.Context, rooms.RecallRequest) (rooms.Recall, error)
}

func (f *fakeLessons) Teach(_ context.Context, in rooms.TeachRequest) (rooms.Lesson, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.taught = append(f.taught, in)
	if f.teachErr != nil {
		return rooms.Lesson{}, f.teachErr
	}
	res := f.teachRes
	if res.ID == "" {
		res = rooms.Lesson{
			ID:      lessons.ID(len(f.taught)),
			Number:  len(f.taught),
			Version: 1,
			Text:    in.Text,
			Class:   in.Class,
			Paths:   in.Paths,
			State:   string(lessons.Active),
		}
	}
	return res, nil
}

func (f *fakeLessons) StopLesson(_ context.Context, repository string, number int, actor string) (rooms.Lesson, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, struct {
		repo   string
		number int
		actor  string
	}{repo: repository, number: number, actor: actor})
	if f.stopErr != nil {
		return rooms.Lesson{}, f.stopErr
	}
	res := f.stopRes
	if res.ID == "" {
		res = rooms.Lesson{
			ID:     lessons.ID(number),
			Number: number,
			State:  string(lessons.Stopped),
		}
	}
	return res, nil
}

func (f *fakeLessons) Recall(ctx context.Context, in rooms.RecallRequest) (rooms.Recall, error) {
	f.mu.Lock()
	f.recalled = append(f.recalled, in)
	fn := f.recallFn
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, in)
	}
	return rooms.Recall{Outcome: "empty"}, nil
}

func doneTask(daysAgo time.Duration) *v1alpha1.Task {
	tk := issueTask("3buqdlot", 7, "fix it")
	since := metav1.NewTime(now.Add(-daysAgo))
	tk.Spec.PredictedClass = "docs"
	tk.Spec.DataClass = "public"
	tk.Status = v1alpha1.TaskStatus{
		Phase:        v1alpha1.PhaseDone,
		PhaseSince:   &since,
		RoomRef:      "3buqdlot",
		UsageSettled: true,
		PullRequest:  &v1alpha1.PullRequestRef{Number: 12, URL: "https://github.com/Smana/cloud-native-ref/pull/12"},
	}
	return tk
}

func TestRecallForUsesTheNextRunIDAndTimesOut(t *testing.T) {
	tk := issueTask("3buqdlot", 7, "fix it")
	tk.Spec.DataClass = "internal"
	tk.Spec.PredictedClass = "docs"
	tk.Spec.Learning = &v1alpha1.TaskLearning{WithoutRecall: true}
	tk.Status.RoomRef = "3buqdlot"
	tk.Status.Runs = []v1alpha1.RunRecord{{ID: rid(0), Role: "implementer"}}

	fl := &fakeLessons{
		recallFn: func(_ context.Context, _ rooms.RecallRequest) (rooms.Recall, error) {
			return rooms.Recall{
				Outcome: "served",
				Lessons: []rooms.Lesson{{ID: "L-1", Number: 1, Text: "Use Helm"}},
			}, nil
		},
	}
	g := newRig(t, tk)
	g.r.Lessons = fl

	// Non-implementer/non-reviewer roles get no recall.
	if got := g.r.recallFor(t.Context(), tk, "scoper"); got != nil {
		t.Fatalf("scoper recall = %+v, want nil", got)
	}
	if len(fl.recalled) != 0 {
		t.Fatalf("scoper must not call Recall: %+v", fl.recalled)
	}

	got := g.r.recallFor(t.Context(), tk, "implementer")
	if len(got) != 1 || got[0].ID != "L-1" {
		t.Fatalf("recallFor = %+v", got)
	}
	if len(fl.recalled) != 1 {
		t.Fatalf("recalled = %+v", fl.recalled)
	}
	req := fl.recalled[0]
	if req.RunID != rid(1) || req.DataClass != "internal" || req.Class != "docs" || req.RoomID != "3buqdlot" || !req.Skip {
		t.Fatalf("Recall request = %+v, want RunID=%s internal docs 3buqdlot Skip=true", req, rid(1))
	}

	// Blocking server times out at 2s and logs one warning with task and room.
	synctest.Test(t, func(t *testing.T) {
		var logBuf bytes.Buffer
		slow := &fakeLessons{
			recallFn: func(ctx context.Context, _ rooms.RecallRequest) (rooms.Recall, error) {
				<-ctx.Done()
				return rooms.Recall{}, ctx.Err()
			},
		}
		r := &Reconciler{
			Lessons: slow,
			Log:     slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})),
		}
		start := time.Now()
		res := r.recallFor(t.Context(), tk, "reviewer")
		elapsed := time.Since(start)
		if res != nil {
			t.Fatalf("timed-out recall = %+v, want nil", res)
		}
		if elapsed != 2*time.Second {
			t.Fatalf("elapsed = %v, want 2s", elapsed)
		}
		msg := logBuf.String()
		if strings.Count(msg, "level=WARN") != 1 || !strings.Contains(msg, "3buqdlot") {
			t.Fatalf("expected 1 warning with task and room, got: %s", msg)
		}
	})
}

func TestImplementerAndReviewerRunsReceiveRecalledLessons(t *testing.T) {
	tk := issueTask("3buqdlot", 7, "fix it")
	tk.Spec.Template = "pair"
	fl := &fakeLessons{
		recallFn: func(_ context.Context, _ rooms.RecallRequest) (rooms.Recall, error) {
			return rooms.Recall{
				Outcome: "served",
				Lessons: []rooms.Lesson{{ID: "L-12", Number: 12, Text: "Run task chart:check."}},
			}, nil
		},
	}
	g := newRig(t, tk)
	g.r.Triage = triage.Static{Template: "pair"}
	g.r.Lessons = fl

	// First implementer run.
	tk = g.reconcile(t, "3buqdlot", 3) // Received -> Triaged -> Queued -> Implementing
	if tk.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("phase = %s", tk.Status.Phase)
	}
	implBrief := g.runs.specs[rid(0)].TaskText
	if !strings.Contains(implBrief, "LESSONS-n0nce234") || !strings.Contains(implBrief, "L-12: Run task chart:check.") {
		t.Fatalf("implementer brief missing lessons:\n%s", implBrief)
	}
	if got := g.runs.specs[rid(0)].Lessons; !slices.Equal(got, []string{"L-12"}) {
		t.Fatalf("implementer Spec.Lessons = %v, want [L-12]", got)
	}

	// Open PR and finish implementer -> Queued for reviewer -> Reviewer run starts.
	g.runs.set(rid(0), "Succeeded")
	g.log.end(rid(0), "Succeeded", "agent_finished")
	g.f.SetBranch("agent/3buqdlot", 12)
	g.f.SetPR(forge.PR{Number: 12, URL: "https://github.com/Smana/cloud-native-ref/pull/12", State: "OPEN", HeadRef: "agent/3buqdlot", HeadSHA: head1})
	tk = g.reconcile(t, "3buqdlot", 2) // Implementing -> Queued(NextRole=reviewer) -> Reviewing
	if tk.Status.Phase != v1alpha1.PhaseReviewing {
		t.Fatalf("phase = %s", tk.Status.Phase)
	}
	revBrief := g.runs.specs[rid(1)].TaskText
	if !strings.Contains(revBrief, "LESSONS-n0nce234") || !strings.Contains(revBrief, "L-12: Run task chart:check.") {
		t.Fatalf("reviewer brief missing lessons:\n%s", revBrief)
	}
	if got := g.runs.specs[rid(1)].Lessons; !slices.Equal(got, []string{"L-12"}) {
		t.Fatalf("reviewer Spec.Lessons = %v, want [L-12]", got)
	}

	// Reviewer requests changes -> second implementer run (revision brief) receives recalled lessons.
	g.runs.set(rid(1), "Succeeded")
	g.log.verdict(rid(1), "changes", head1, "fix chart check")
	g.log.end(rid(1), "Succeeded", "agent_finished")
	tk = g.reconcile(t, "3buqdlot", 2) // Reviewing -> Queued -> Implementing
	if tk.Status.Phase != v1alpha1.PhaseImplementing {
		t.Fatalf("revision phase = %s", tk.Status.Phase)
	}
	reviseImplBrief := g.runs.specs[rid(2)].TaskText
	if !strings.Contains(reviseImplBrief, "LESSONS-n0nce234") || !strings.Contains(reviseImplBrief, "L-12: Run task chart:check.") {
		t.Fatalf("revision implementer brief missing lessons:\n%s", reviseImplBrief)
	}
	if got := g.runs.specs[rid(2)].Lessons; !slices.Equal(got, []string{"L-12"}) {
		t.Fatalf("revision implementer Spec.Lessons = %v, want [L-12]", got)
	}
}

func TestResumedImplementerRecallsAndRefreshesLessons(t *testing.T) {
	t.Run("recalls for resumed runID and refreshes LESSONS block without duplicating", func(t *testing.T) {
		tk := issueTask("3buqdlot", 7, "fix it")
		currentLessons := []rooms.Lesson{{ID: "L-2", Number: 2, Text: "Run task check."}}
		fl := &fakeLessons{
			recallFn: func(_ context.Context, _ rooms.RecallRequest) (rooms.Recall, error) {
				if len(currentLessons) == 0 {
					return rooms.Recall{Outcome: "empty"}, nil
				}
				return rooms.Recall{Outcome: "served", Lessons: slices.Clone(currentLessons)}, nil
			},
		}
		g := newRig(t, tk)
		g.r.Lessons = fl
		nonceSeq := 0
		g.r.Nonce = func() string {
			nonceSeq++
			return fmt.Sprintf("n0nce%03d", nonceSeq)
		}

		// Run 0 (initial) receives L-2.
		tk = g.reconcile(t, "3buqdlot", 3)
		if tk.Status.Phase != v1alpha1.PhaseImplementing {
			t.Fatalf("phase = %s", tk.Status.Phase)
		}
		s0 := g.runs.specs[rid(0)]
		if !slices.Equal(s0.Lessons, []string{"L-2"}) || !strings.Contains(s0.TaskText, "L-2: Run task check.") {
			t.Fatalf("run 0 lessons=%v brief:\n%s", s0.Lessons, s0.TaskText)
		}
		if len(fl.recalled) != 1 || fl.recalled[0].RunID != rid(0) || fl.recalled[0].Skip {
			t.Fatalf("run 0 recalled = %+v", fl.recalled)
		}

		// Run 0 fails with model_unavailable_quota -> Run 1 (resume) recalls L-2 for rid(1),
		// sets Spec.Lessons, replaces the old LESSONS block cleanly, and emits model_unavailable notice.
		g.refuse(rid(0), "model_unavailable_quota")
		g.reconcile(t, "3buqdlot", 1)
		at := now.Add(time.Hour)
		g.r.Now = func() time.Time { return at }
		tk = g.reconcile(t, "3buqdlot", 1)
		if tk.Status.Phase != v1alpha1.PhaseImplementing || tk.Status.Runs[1].Trigger != "resume" {
			t.Fatalf("phase=%s runs=%+v", tk.Status.Phase, tk.Status.Runs)
		}
		s1 := g.runs.specs[rid(1)]
		if len(fl.recalled) != 2 || fl.recalled[1].RunID != rid(1) || fl.recalled[1].Skip {
			t.Fatalf("run 1 recalled = %+v, want RunID=%s Skip=false", fl.recalled, rid(1))
		}
		if !slices.Equal(s1.Lessons, []string{"L-2"}) {
			t.Fatalf("run 1 Spec.Lessons = %v, want [L-2]", s1.Lessons)
		}
		if got := strings.Count(s1.TaskText, "LESSONS-"); got != 2 {
			t.Fatalf("run 1 expected exactly 1 LESSONS block (2 fence markers), got %d:\n%s", got, s1.TaskText)
		}
		if !strings.Contains(s1.TaskText, "L-2: Run task check.") {
			t.Fatalf("run 1 brief missing L-2:\n%s", s1.TaskText)
		}
		if !strings.Contains(s1.TaskText, "model provider was temporarily unavailable") || strings.Contains(s1.TaskText, "spot reclaim") {
			t.Fatalf("run 1 notice wrong:\n%s", s1.TaskText[:min(len(s1.TaskText), 400)])
		}

		// Maintainer forgets L-2 and teaches L-3 before Run 1 is spot-reclaimed -> Run 2 gets only L-3.
		currentLessons = []rooms.Lesson{{ID: "L-3", Number: 3, Text: "Verify Helm chart."}}
		g.lose(rid(1), runs.ReasonDisrupted)
		g.reconcile(t, "3buqdlot", 2)
		s2 := g.runs.specs[rid(2)]
		if len(fl.recalled) != 3 || fl.recalled[2].RunID != rid(2) {
			t.Fatalf("run 2 recalled = %+v", fl.recalled)
		}
		if !slices.Equal(s2.Lessons, []string{"L-3"}) {
			t.Fatalf("run 2 Spec.Lessons = %v, want [L-3]", s2.Lessons)
		}
		if got := strings.Count(s2.TaskText, "LESSONS-"); got != 2 {
			t.Fatalf("run 2 expected exactly 1 LESSONS block (2 fence markers), got %d:\n%s", got, s2.TaskText)
		}
		if strings.Contains(s2.TaskText, "L-2:") || !strings.Contains(s2.TaskText, "L-3: Verify Helm chart.") {
			t.Fatalf("run 2 brief did not refresh lessons:\n%s", s2.TaskText)
		}

		// Maintainer forgets L-3 before Run 2 is spot-reclaimed -> Run 3 strips LESSONS block and clears Spec.Lessons.
		currentLessons = nil
		g.lose(rid(2), runs.ReasonPodLost)
		g.reconcile(t, "3buqdlot", 2)
		s3 := g.runs.specs[rid(3)]
		if len(fl.recalled) != 4 || fl.recalled[3].RunID != rid(3) {
			t.Fatalf("run 3 recalled = %+v", fl.recalled)
		}
		if len(s3.Lessons) != 0 || strings.Contains(s3.TaskText, "LESSONS-") || strings.Contains(s3.TaskText, "L-3:") {
			t.Fatalf("run 3 should have stripped lessons: Spec.Lessons=%v\n%s", s3.Lessons, s3.TaskText)
		}
	})

	t.Run("respects withoutRecall on resumed run and records skipped recall", func(t *testing.T) {
		tk := issueTask("3buqdlot", 7, "fix it")
		tk.Spec.Learning = &v1alpha1.TaskLearning{WithoutRecall: true}
		fl := &fakeLessons{
			recallFn: func(_ context.Context, in rooms.RecallRequest) (rooms.Recall, error) {
				if in.Skip {
					return rooms.Recall{Outcome: "skipped"}, nil
				}
				return rooms.Recall{
					Outcome: "served",
					Lessons: []rooms.Lesson{{ID: "L-2", Number: 2, Text: "Should be skipped."}},
				}, nil
			},
		}
		g := newRig(t, tk)
		g.r.Lessons = fl

		g.reconcile(t, "3buqdlot", 3)
		g.refuse(rid(0), "model_unavailable_quota")
		g.reconcile(t, "3buqdlot", 1)
		g.r.Now = func() time.Time { return now.Add(time.Hour) }
		tk = g.reconcile(t, "3buqdlot", 1)

		if tk.Status.Phase != v1alpha1.PhaseImplementing || tk.Status.Runs[1].Trigger != "resume" {
			t.Fatalf("phase=%s runs=%+v", tk.Status.Phase, tk.Status.Runs)
		}
		if len(fl.recalled) != 2 || fl.recalled[1].RunID != rid(1) || !fl.recalled[1].Skip {
			t.Fatalf("recalled = %+v, want second call with RunID=%s Skip=true", fl.recalled, rid(1))
		}
		s1 := g.runs.specs[rid(1)]
		if len(s1.Lessons) != 0 || strings.Contains(s1.TaskText, "LESSONS-") {
			t.Fatalf("withoutRecall resumed run must carry no lessons: Spec.Lessons=%v\n%s", s1.Lessons, s1.TaskText)
		}
	})

	t.Run("inserts lessons taught before resume when lost brief had none and does not duplicate later", func(t *testing.T) {
		tk := issueTask("3buqdlot", 7, "fix it")
		var active []rooms.Lesson
		fl := &fakeLessons{
			recallFn: func(_ context.Context, _ rooms.RecallRequest) (rooms.Recall, error) {
				if len(active) == 0 {
					return rooms.Recall{Outcome: "empty"}, nil
				}
				return rooms.Recall{Outcome: "served", Lessons: slices.Clone(active)}, nil
			},
		}
		g := newRig(t, tk)
		g.r.Lessons = fl

		// Run 0 has no lessons.
		g.reconcile(t, "3buqdlot", 3)
		if s0 := g.runs.specs[rid(0)]; len(s0.Lessons) != 0 || strings.Contains(s0.TaskText, "LESSONS-") {
			t.Fatalf("run 0 unexpectedly had lessons: %v", s0.Lessons)
		}

		// Teach L-5 before Run 0 is interrupted -> Run 1 gets L-5.
		active = []rooms.Lesson{{ID: "L-5", Number: 5, Text: "Keep manifests sorted."}}
		g.lose(rid(0), runs.ReasonDisrupted)
		g.reconcile(t, "3buqdlot", 2)
		s1 := g.runs.specs[rid(1)]
		if !slices.Equal(s1.Lessons, []string{"L-5"}) || strings.Count(s1.TaskText, "LESSONS-") != 2 ||
			!strings.Contains(s1.TaskText, "L-5: Keep manifests sorted.") {
			t.Fatalf("run 1 lessons=%v brief:\n%s", s1.Lessons, s1.TaskText)
		}

		// Second resume still has exactly one LESSONS block.
		g.lose(rid(1), runs.ReasonPodLost)
		g.reconcile(t, "3buqdlot", 2)
		s2 := g.runs.specs[rid(2)]
		if !slices.Equal(s2.Lessons, []string{"L-5"}) || strings.Count(s2.TaskText, "LESSONS-") != 2 {
			t.Fatalf("run 2 lessons=%v count=%d brief:\n%s", s2.Lessons, strings.Count(s2.TaskText, "LESSONS-"), s2.TaskText)
		}
	})

	t.Run("resumed revision brief refreshes lessons and preserves review text", func(t *testing.T) {
		g := pairRig(t)
		fl := &fakeLessons{
			recallFn: func(_ context.Context, _ rooms.RecallRequest) (rooms.Recall, error) {
				return rooms.Recall{
					Outcome: "served",
					Lessons: []rooms.Lesson{{ID: "L-12", Number: 12, Text: "Run task lint."}},
				}, nil
			},
		}
		g.r.Lessons = fl

		g.log.verdict(rid(1), "changes", head1, "Add a test for the new link.")
		g.finish(rid(1), "Succeeded", "agent_finished")
		g.reconcile(t, "3buqdlot", 2) // -> revision implementer rid(2)
		g.lose(rid(2), runs.ReasonDisrupted)
		tk := g.reconcile(t, "3buqdlot", 2) // -> resumed revision rid(3)
		s3 := g.runs.specs[rid(3)]
		if tk.Status.Runs[3].Trigger != "resume" || !slices.Equal(s3.Lessons, []string{"L-12"}) {
			t.Fatalf("run 3 trigger=%s lessons=%v", tk.Status.Runs[3].Trigger, s3.Lessons)
		}
		if strings.Count(s3.TaskText, "LESSONS-") != 2 || !strings.Contains(s3.TaskText, "L-12: Run task lint.") ||
			!strings.Contains(s3.TaskText, "Add a test for the new link.") {
			t.Fatalf("run 3 brief wrong:\n%s", s3.TaskText)
		}
		if len(fl.recalled) != 2 || fl.recalled[0].RunID != rid(2) || fl.recalled[1].RunID != rid(3) {
			t.Fatalf("recalled = %+v, want [rid(2), rid(3)]", fl.recalled)
		}
	})
}

// Keep unused import check happy when interceptor isn't needed yet.
var _ = interceptor.Funcs{}
