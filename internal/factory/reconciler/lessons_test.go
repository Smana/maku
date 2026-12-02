// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/rooms"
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

func TestRememberOnMergedPRTwoDaysLater(t *testing.T) {
	tk := doneTask(48 * time.Hour)
	fl := &fakeLessons{}
	g := newRig(t, tk)
	g.r.Lessons = fl
	g.f.SetPR(forge.PR{
		Number:  12,
		State:   "MERGED",
		HeadRef: "agent/3buqdlot",
		Comments: []forge.Comment{
			{ID: 501, Author: "Smana", Body: "/factory remember Run x", At: now.Add(-time.Hour)},
		},
	})

	requeue, err := g.r.lessonCommands(t.Context(), g.r.Cfg.Current(), tk)
	if err != nil {
		t.Fatalf("lessonCommands error: %v", err)
	}
	if requeue != 10*time.Minute {
		t.Fatalf("requeue = %v, want 10m", requeue)
	}
	if len(fl.taught) != 1 {
		t.Fatalf("taught = %+v, want 1 call", fl.taught)
	}
	req := fl.taught[0]
	if req.Repository != "Smana/cloud-native-ref" || req.Text != "Run x" || req.Class != "docs" ||
		req.DataClass != "public" || req.Author != "Smana" ||
		req.SourceURL != "https://github.com/Smana/cloud-native-ref/pull/12#issuecomment-501" {
		t.Fatalf("Teach request = %+v", req)
	}
	if !slices.Contains(tk.Status.Handled, 501) {
		t.Fatalf("Handled = %v, want 501", tk.Status.Handled)
	}
	if len(tk.Status.Outbox) != 1 || tk.Status.Outbox[0].Number != 12 || tk.Status.Outbox[0].Key != "lesson-learned-501" {
		t.Fatalf("Outbox = %+v", tk.Status.Outbox)
	}

	// Also verify full Reconcile on a terminal task: drains outbox to PR #12, persists Handled
	// before draining, never calls monitor (even when PullRequest is nil), and requeues at 10m.
	tk2 := doneTask(48 * time.Hour)
	tk2.Status.PullRequest = nil // r.monitor would panic on nil PullRequest if stepPhase ran
	fl2 := &fakeLessons{}
	g2 := newRig(t, tk2)
	g2.r.Lessons = fl2
	g2.f.SetComments(7, forge.Comment{ID: 601, Author: "Smana", Body: "/factory remember Always run checks", At: now.Add(-time.Hour)})
	var handledPersistedBeforeComment bool
	origClient := g2.c
	g2.r.Client = &statusCheckClient{Client: origClient, onStatusUpdate: func(o client.Object) {
		if updated, ok := o.(*v1alpha1.Task); ok && slices.Contains(updated.Status.Handled, 601) && len(g2.f.Comments(7)) == 1 {
			handledPersistedBeforeComment = true
		}
	}}
	res, err := g2.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}})
	if err != nil {
		t.Fatalf("Reconcile error: %v", err)
	}
	if !handledPersistedBeforeComment {
		t.Fatal("Handled must be persisted before the reply comment is posted")
	}
	if res.RequeueAfter != 10*time.Minute {
		t.Fatalf("RequeueAfter = %v, want 10m", res.RequeueAfter)
	}
	if len(fl2.taught) != 1 || len(eventCommentBodies(g2.f, 7)) != 2 || !strings.Contains(eventCommentBodies(g2.f, 7)[1], "Learned **L-1**") {
		t.Fatalf("taught=%d comments=%q", len(fl2.taught), eventCommentBodies(g2.f, 7))
	}
}

type statusCheckClient struct {
	client.Client
	onStatusUpdate func(client.Object)
}

func (s *statusCheckClient) Status() client.SubResourceWriter {
	return &statusCheckWriter{SubResourceWriter: s.Client.Status(), onUpdate: s.onStatusUpdate}
}

type statusCheckWriter struct {
	client.SubResourceWriter
	onUpdate func(client.Object)
}

func (w *statusCheckWriter) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	if w.onUpdate != nil {
		w.onUpdate(obj)
	}
	return w.SubResourceWriter.Update(ctx, obj, opts...)
}

func TestWindowClosesAfter14Days(t *testing.T) {
	tk := doneTask(15 * 24 * time.Hour)
	fl := &fakeLessons{}
	g := newRig(t, tk)
	g.r.Lessons = fl
	g.f.SetPR(forge.PR{
		Number:  12,
		State:   "MERGED",
		HeadRef: "agent/3buqdlot",
		Comments: []forge.Comment{
			{ID: 501, Author: "Smana", Body: "/factory remember Run x", At: now.Add(-time.Hour)},
		},
	})

	requeue, err := g.r.lessonCommands(t.Context(), g.r.Cfg.Current(), tk)
	if err != nil || requeue != 0 {
		t.Fatalf("lessonCommands = (%v, %v), want (0, nil)", requeue, err)
	}
	res, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}})
	if err != nil || res.RequeueAfter != 0 {
		t.Fatalf("Reconcile = (%+v, %v), want zero requeue", res, err)
	}
	if len(fl.taught) != 0 || len(g.f.Calls()) != 0 {
		t.Fatalf("expected no forge or teach calls past 14d, taught=%d calls=%v", len(fl.taught), g.f.Calls())
	}
}

func TestRememberIsIdempotent(t *testing.T) {
	tk := doneTask(48 * time.Hour)
	fl := &fakeLessons{}
	g := newRig(t, tk)
	g.r.Lessons = fl
	g.f.SetPR(forge.PR{
		Number:  12,
		State:   "MERGED",
		HeadRef: "agent/3buqdlot",
		Comments: []forge.Comment{
			{ID: 501, Author: "Smana", Body: "/factory remember Run x", At: now.Add(-time.Hour)},
		},
	})

	if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}}); err != nil {
		t.Fatal(err)
	}
	// Simulate factory restart (fresh Reconciler without in-memory scan cache) + 10m later poll.
	r2 := &Reconciler{
		Client: g.r.Client, Ledger: g.r.Ledger, Namespace: g.r.Namespace, Cfg: g.r.Cfg,
		Forge: g.r.Forge, Merger: g.r.Merger, Runs: g.r.Runs, Rooms: g.r.Rooms, Lessons: g.r.Lessons,
		Triage: g.r.Triage, Metrics: g.r.Metrics, RoutineMetrics: g.r.RoutineMetrics,
		Now: func() time.Time { return now.Add(10 * time.Minute) }, Nonce: g.r.Nonce, Log: g.r.Log,
		Owned: g.r.Owned, CanWrite: g.r.CanWrite,
	}
	if _, err := r2.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}}); err != nil {
		t.Fatal(err)
	}
	if len(fl.taught) != 1 || len(g.f.Comments(12)) != 1 {
		t.Fatalf("taught=%d comments=%q", len(fl.taught), g.f.Comments(12))
	}
}

func TestBareRememberOnAnOutsidersCommentIsRefused(t *testing.T) {
	tk := doneTask(48 * time.Hour)
	tk.Status.PullRequest = nil
	fl := &fakeLessons{}
	g := newRig(t, tk)
	g.r.Lessons = fl
	g.f.SetComments(7, forge.Comment{ID: 502, Author: "Smana", Body: "/factory remember", At: now.Add(-time.Minute)})

	if _, err := g.r.lessonCommands(t.Context(), g.r.Cfg.Current(), tk); err != nil {
		t.Fatal(err)
	}
	if len(fl.taught) != 0 {
		t.Fatalf("bare remember must not call Teach: %+v", fl.taught)
	}
	if !slices.Contains(tk.Status.Handled, 502) {
		t.Fatalf("Handled = %v, want 502", tk.Status.Handled)
	}
	if len(tk.Status.Outbox) != 1 || !strings.Contains(tk.Status.Outbox[0].Body, "Write the lesson text after `/factory remember`.") {
		t.Fatalf("Outbox = %+v", tk.Status.Outbox)
	}
}

func TestNonMaintainerIsRefusedOncePerHour(t *testing.T) {
	tk := doneTask(48 * time.Hour)
	tk.Status.PullRequest = nil
	fl := &fakeLessons{}
	g := newRig(t, tk)
	g.r.Lessons = fl
	g.f.SetComments(7,
		forge.Comment{ID: 503, Author: "outsider", Body: "/factory remember secret", At: now.Add(-2 * time.Minute)},
		forge.Comment{ID: 504, Author: "outsider", Body: "/factory forget L-1", At: now.Add(-time.Minute)},
	)

	if _, err := g.r.lessonCommands(t.Context(), g.r.Cfg.Current(), tk); err != nil {
		t.Fatal(err)
	}
	if len(fl.taught) != 0 || len(fl.stopped) != 0 {
		t.Fatalf("non-maintainer must not mutate lessons: taught=%d stopped=%d", len(fl.taught), len(fl.stopped))
	}
	if !slices.Contains(tk.Status.Handled, 503) || !slices.Contains(tk.Status.Handled, 504) {
		t.Fatalf("both comments must be handled: %v", tk.Status.Handled)
	}
	if len(tk.Status.Outbox) != 1 || !strings.Contains(tk.Status.Outbox[0].Body, "was not acted on") {
		t.Fatalf("expected 1 throttled refusal reply, got %+v", tk.Status.Outbox)
	}
}

func TestDisabledBrokerAnswersOnce(t *testing.T) {
	tk := doneTask(48 * time.Hour)
	tk.Status.PullRequest = nil
	fl := &fakeLessons{teachErr: rooms.ErrLearningDisabled}
	g := newRig(t, tk)
	g.r.Lessons = fl
	g.f.SetComments(7, forge.Comment{ID: 505, Author: "Smana", Body: "/factory remember Run x", At: now.Add(-time.Minute)})

	if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}}); err != nil {
		t.Fatal(err)
	}
	// Run again with fresh scan cache: should not re-ask or post twice.
	r2 := &Reconciler{
		Client: g.r.Client, Ledger: g.r.Ledger, Namespace: g.r.Namespace, Cfg: g.r.Cfg,
		Forge: g.r.Forge, Merger: g.r.Merger, Runs: g.r.Runs, Rooms: g.r.Rooms, Lessons: g.r.Lessons,
		Triage: g.r.Triage, Metrics: g.r.Metrics, RoutineMetrics: g.r.RoutineMetrics,
		Now: g.r.Now, Nonce: g.r.Nonce, Log: g.r.Log,
		Owned: g.r.Owned, CanWrite: g.r.CanWrite,
	}
	if _, err := r2.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}}); err != nil {
		t.Fatal(err)
	}
	if len(fl.taught) != 1 {
		t.Fatalf("taught = %d, want 1", len(fl.taught))
	}
	cs := eventCommentBodies(g.f, 7)
	if len(cs) != 2 || !strings.Contains(cs[1], "Learning is off for this Maku install.") {
		t.Fatalf("comments = %q", cs)
	}
}

func TestBrokerUnreachableRetries(t *testing.T) {
	tk := doneTask(48 * time.Hour)
	tk.Status.PullRequest = nil
	fl := &fakeLessons{teachErr: errors.New("dial tcp: connection refused")}
	g := newRig(t, tk)
	g.r.Lessons = fl
	g.f.SetComments(7, forge.Comment{ID: 506, Author: "Smana", Body: "/factory remember Run x", At: now.Add(-time.Minute)})

	_, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}})
	if err == nil {
		t.Fatal("expected transport error")
	}
	var stored v1alpha1.Task
	if err := g.c.Get(t.Context(), client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}, &stored); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(stored.Status.Handled, 506) || len(stored.Status.Outbox) != 0 || len(eventCommentBodies(g.f, 7)) != 1 {
		t.Fatalf("transport error must not mark handled or post: handled=%v outbox=%+v comments=%q", stored.Status.Handled, stored.Status.Outbox, eventCommentBodies(g.f, 7))
	}

	// Next reconcile when broker recovers succeeds.
	fl.teachErr = nil
	if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}}); err != nil {
		t.Fatalf("retry reconcile failed: %v", err)
	}
	cs := eventCommentBodies(g.f, 7)
	if len(fl.taught) != 2 || len(cs) != 2 || !strings.Contains(cs[1], "Learned **L-2**") {
		t.Fatalf("taught=%d comments=%q", len(fl.taught), cs)
	}
}

func TestForgetStopsTheLesson(t *testing.T) {
	tk := doneTask(48 * time.Hour)
	fl := &fakeLessons{stopRes: rooms.Lesson{ID: "L-3", Number: 3, Text: "Run x", State: "stopped"}}
	g := newRig(t, tk)
	g.r.Lessons = fl
	g.f.SetPR(forge.PR{
		Number:  12,
		State:   "MERGED",
		HeadRef: "agent/3buqdlot",
		Comments: []forge.Comment{
			{ID: 507, Author: "Smana", Body: "/factory forget L-3", At: now.Add(-time.Minute)},
		},
	})

	if _, err := g.r.lessonCommands(t.Context(), g.r.Cfg.Current(), tk); err != nil {
		t.Fatal(err)
	}
	if len(fl.stopped) != 1 || fl.stopped[0].repo != "Smana/cloud-native-ref" || fl.stopped[0].number != 3 || fl.stopped[0].actor != "Smana" {
		t.Fatalf("stopped = %+v", fl.stopped)
	}
	if !slices.Contains(tk.Status.Handled, 507) || len(tk.Status.Outbox) != 1 ||
		tk.Status.Outbox[0].Number != 12 || !strings.Contains(tk.Status.Outbox[0].Body, "Stopped **L-3**") {
		t.Fatalf("handled=%v outbox=%+v", tk.Status.Handled, tk.Status.Outbox)
	}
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

// Keep unused import check happy when interceptor isn't needed yet.
var _ = interceptor.Funcs{}

func TestStoppedTaskClosesLessonWindow(t *testing.T) {
	tk := doneTask(time.Hour)
	tk.Status.Phase = v1alpha1.PhaseStopped
	fl := &fakeLessons{}
	g := newRig(t, tk)
	g.r.Lessons = fl
	g.f.SetPR(forge.PR{
		Number:  12,
		State:   "OPEN",
		HeadRef: "agent/3buqdlot",
		Comments: []forge.Comment{
			{ID: 501, Author: "Smana", Body: "/factory remember Run x", At: now.Add(-time.Minute)},
		},
	})

	if lessonWindowOpen(tk, now) {
		t.Fatal("lessonWindowOpen(PhaseStopped) = true, want false")
	}
	requeue, err := g.r.lessonCommands(t.Context(), g.r.Cfg.Current(), tk)
	if err != nil || requeue != 0 {
		t.Fatalf("lessonCommands = (%v, %v), want (0, nil)", requeue, err)
	}
	res, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}})
	if err != nil || res.RequeueAfter != 0 {
		t.Fatalf("Reconcile = (%+v, %v), want zero requeue", res, err)
	}
	if len(fl.taught) != 0 || len(g.f.Calls()) != 0 {
		t.Fatalf("stopped task must not poll comments or teach: taught=%d calls=%v", len(fl.taught), g.f.Calls())
	}
}

func TestStatusConflictClearsLessonScans(t *testing.T) {
	tk := doneTask(48 * time.Hour)
	tk.Status.PullRequest = nil
	fl := &fakeLessons{}
	g := newRig(t, tk)
	g.r.Lessons = fl
	g.f.SetComments(7, forge.Comment{ID: 701, Author: "Smana", Body: "/factory remember Run checks", At: now.Add(-time.Minute)})

	failOnce := true
	g.r.Client = &conflictStatusClient{
		Client: g.c,
		fail: func() bool {
			if failOnce {
				failOnce = false
				return true
			}
			return false
		},
	}

	// First Reconcile hits 409 Conflict on Status().Update: must clear lessonScans so immediate replay re-scans.
	res, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}})
	if err != nil || res.RequeueAfter != conflictRequeue {
		t.Fatalf("conflict reconcile = (%+v, %v), want conflictRequeue", res, err)
	}
	if !g.r.lessonScans.due(tk.Name, now, lessonTerminalPoll) {
		t.Fatal("lessonScans must be cleared after Status().Update failure")
	}

	// Immediate replay (same timestamp) re-scans and persists Handled + posts reply.
	if _, err := g.r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "agent-system", Name: "3buqdlot"}}); err != nil {
		t.Fatalf("replay reconcile: %v", err)
	}
	if len(fl.taught) != 2 || len(eventCommentBodies(g.f, 7)) != 2 || !strings.Contains(eventCommentBodies(g.f, 7)[1], "Learned **L-2**") {
		t.Fatalf("taught=%d comments=%q", len(fl.taught), eventCommentBodies(g.f, 7))
	}
}

type conflictStatusClient struct {
	client.Client
	fail func() bool
}

func (c *conflictStatusClient) Status() client.SubResourceWriter {
	return &conflictStatusWriter{SubResourceWriter: c.Client.Status(), fail: c.fail}
}

type conflictStatusWriter struct {
	client.SubResourceWriter
	fail func() bool
}

func (w *conflictStatusWriter) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	if w.fail != nil && w.fail() {
		return apierrors.NewConflict(schema.GroupResource{Group: "factory.maku.ogenki.io", Resource: "tasks"}, obj.GetName(), errors.New("conflict"))
	}
	return w.SubResourceWriter.Update(ctx, obj, opts...)
}
