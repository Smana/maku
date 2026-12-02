// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/lessons"
)

const (
	// lessonTerminalWindow is how long after a task becomes terminal `/factory remember` and
	// `/factory forget` comments are still read on its issue and pull request.
	lessonTerminalWindow = 14 * 24 * time.Hour

	// lessonTerminalPoll is how often a terminal task in the 14-day window is polled for lesson
	// commands.
	lessonTerminalPoll = 10 * time.Minute

	// defaultRecallTimeout bounds broker recall latency so an unavailable or slow broker never delays
	// starting a run.
	defaultRecallTimeout = 2 * time.Second
)

// LessonClient is the broker's system API for repository lessons as the reconciler uses it
// (*rooms.Client).
type LessonClient interface {
	Teach(ctx context.Context, in rooms.TeachRequest) (rooms.Lesson, error)
	StopLesson(ctx context.Context, repository string, number int, actor string) (rooms.Lesson, error)
	Recall(ctx context.Context, in rooms.RecallRequest) (rooms.Recall, error)
}

var _ LessonClient = (*rooms.Client)(nil)

// lessonWindowOpen reports whether lesson commands should be read for t at now: always true while
// non-terminal, and for 14 days after entering a terminal phase other than PhaseStopped (superseded
// or cancelled tasks do not poll comments).
func lessonWindowOpen(t *v1alpha1.Task, now time.Time) bool {
	if t.Status.Phase == v1alpha1.PhaseStopped {
		return false
	}
	if !v1alpha1.TerminalPhase(t.Status.Phase) {
		return true
	}
	return t.Status.PhaseSince != nil && now.Sub(t.Status.PhaseSince.Time) <= lessonTerminalWindow
}

// lessonScans throttles per-process GitHub scans for lesson commands so repeated reconciles
// within the scan interval (30s non-terminal, 10m terminal) do not re-fetch comments.
// Failed scans are not recorded so controller-runtime backoff retries immediately.
type lessonScans struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (s *lessonScans) due(task string, now time.Time, every time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.last[task]
	if !ok || now.Before(last) {
		return true
	}
	return now.Sub(last) >= every
}

func (s *lessonScans) mark(task string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		s.last = map[string]time.Time{}
	}
	s.last[task] = now
}

func (s *lessonScans) forget(task string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.last, task)
}

type lessonCandidate struct {
	comment   forge.Comment
	number    int
	sourceURL string
	cmd       lessonCommand
}

// lessonCommands reads `/factory remember` and `/factory forget` comments from the task's pull
// request (when present) and issue, executes them against the broker, marks each processed comment
// handled before queuing its reply in status.outbox, and returns the terminal requeue interval
// while the 14-day window is open.
func (r *Reconciler) lessonCommands(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (time.Duration, error) {
	now := r.Now()
	if r.Lessons == nil || !lessonWindowOpen(t, now) {
		return 0, nil
	}
	terminal := v1alpha1.TerminalPhase(t.Status.Phase)
	var requeue time.Duration
	if terminal {
		requeue = lessonTerminalPoll
	}
	if (t.Status.PullRequest == nil || t.Status.PullRequest.Number <= 0) && t.Spec.Issue <= 0 {
		return requeue, nil
	}
	every := heldScanEvery
	if terminal {
		every = lessonTerminalPoll
	}
	if !r.lessonScans.due(t.Name, now, every) {
		return requeue, nil
	}

	var raw []lessonCandidate
	if t.Status.PullRequest != nil && t.Status.PullRequest.Number > 0 {
		prNum := t.Status.PullRequest.Number
		pr, err := r.gh(ctx).PullRequest(ctx, prNum)
		if err != nil {
			return requeue, err
		}
		for _, c := range pr.Comments {
			raw = append(raw, lessonCandidate{
				comment:   c,
				number:    prNum,
				sourceURL: fmt.Sprintf("https://github.com/%s/pull/%d#issuecomment-%d", t.Spec.Repository, prNum, c.ID),
			})
		}
	}
	if t.Spec.Issue > 0 {
		cs, err := r.gh(ctx).RecentComments(ctx, t.Spec.Issue)
		if err != nil {
			return requeue, err
		}
		for _, c := range cs {
			raw = append(raw, lessonCandidate{
				comment:   c,
				number:    t.Spec.Issue,
				sourceURL: fmt.Sprintf("https://github.com/%s/issues/%d#issuecomment-%d", t.Spec.Repository, t.Spec.Issue, c.ID),
			})
		}
	}

	var cands []lessonCandidate
	for _, cand := range raw {
		c := cand.comment
		if c.Edited || slices.Contains(t.Status.Handled, c.ID) || forge.SameLogin(c.Author, cfg.FactoryLogin) {
			continue
		}
		cmd, ok := parseLessonCommand(c.Body)
		if !ok {
			continue
		}
		cand.cmd = cmd
		cands = append(cands, cand)
	}
	slices.SortFunc(cands, func(a, b lessonCandidate) int {
		if d := a.comment.At.Compare(b.comment.At); d != 0 {
			return d
		}
		return cmp.Compare(a.comment.ID, b.comment.ID)
	})

	for _, cand := range cands {
		if err := r.handleLessonCandidate(ctx, cfg, t, cand); err != nil {
			return requeue, err
		}
	}
	r.lessonScans.mark(t.Name, now)
	return requeue, nil
}

func (r *Reconciler) handleLessonCandidate(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, cand lessonCandidate) error {
	c := cand.comment
	allowed, err := r.canCommand(ctx, cfg, t, c.Author)
	if err != nil {
		return err
	}
	if !allowed {
		r.refuseInput(cfg, t, c.ID, c.Author, cand.number, "`/factory "+cand.cmd.Verb+"`")
		return nil
	}

	switch cand.cmd.Verb {
	case "remember":
		if cand.cmd.Text == "" {
			markHandled(t, c.ID)
			narrateOn(t, cand.number, narrate.LessonRefused(t, c.ID, c.Author, narrate.LessonRefusalReason(lessons.TextEmpty, "")))
			return nil
		}
		l, err := r.Lessons.Teach(ctx, rooms.TeachRequest{
			Repository: t.Spec.Repository,
			Text:       cand.cmd.Text,
			Class:      t.Spec.PredictedClass,
			DataClass:  t.Spec.DataClass,
			Author:     c.Author,
			SourceURL:  cand.sourceURL,
		})
		if err != nil {
			return r.replyLessonError(t, cand, err)
		}
		markHandled(t, c.ID)
		narrateOn(t, cand.number, narrate.LessonLearned(t, c.ID, l))
		return nil

	case "forget":
		l, err := r.Lessons.StopLesson(ctx, t.Spec.Repository, cand.cmd.Number, c.Author)
		if err != nil {
			return r.replyLessonError(t, cand, err)
		}
		markHandled(t, c.ID)
		narrateOn(t, cand.number, narrate.LessonForgotten(t, c.ID, l))
		return nil
	}
	return nil
}

func (r *Reconciler) replyLessonError(t *v1alpha1.Task, cand lessonCandidate, err error) error {
	c := cand.comment
	var ref *rooms.LessonRefusedError
	switch {
	case errors.Is(err, rooms.ErrLearningDisabled):
		markHandled(t, c.ID)
		narrateOn(t, cand.number, narrate.LessonRefused(t, c.ID, c.Author, narrate.LessonRefusalReason(lessons.Disabled, "")))
		return nil
	case errors.Is(err, rooms.ErrNoLesson):
		markHandled(t, c.ID)
		narrateOn(t, cand.number, narrate.LessonRefused(t, c.ID, c.Author, narrate.LessonRefusalReason(lessons.NoSuchLesson, "")))
		return nil
	case errors.As(err, &ref):
		markHandled(t, c.ID)
		narrateOn(t, cand.number, narrate.LessonRefused(t, c.ID, c.Author, narrate.LessonRefusalReason(lessons.Refusal(ref.Code), ref.Detail)))
		return nil
	default:
		return err
	}
}

// recallFor fetches active repository lessons for an implementer or reviewer run within a 2s
// timeout. When learning is disabled or recall fails/times out, it returns nil so the run proceeds
// without lessons.
func (r *Reconciler) recallFor(ctx context.Context, t *v1alpha1.Task, role string) []rooms.Lesson {
	if r.Lessons == nil || (role != "implementer" && role != "reviewer") {
		return nil
	}
	timeout := r.recallTimeout
	if timeout <= 0 {
		timeout = defaultRecallTimeout
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req := rooms.RecallRequest{
		Repository: t.Spec.Repository,
		DataClass:  t.Spec.DataClass,
		Class:      t.Spec.PredictedClass,
		RoomID:     t.Status.RoomRef,
		RunID:      runID(t.Name, len(t.Status.Runs)),
		Skip:       t.Spec.Learning != nil && t.Spec.Learning.WithoutRecall,
	}
	res, err := r.Lessons.Recall(rctx, req)
	if err != nil {
		if errors.Is(err, rooms.ErrLearningDisabled) {
			return nil
		}
		r.log().Warn("lesson recall failed; starting run without lessons",
			"task.id", t.Name, "room", t.Status.RoomRef, "run.id", req.RunID, "role", role, "err", err)
		return nil
	}
	return res.Lessons
}
