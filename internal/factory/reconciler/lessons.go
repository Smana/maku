// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/rooms"
)

// defaultRecallTimeout bounds broker recall latency so an unavailable or slow broker never delays
// starting a run.
const defaultRecallTimeout = 2 * time.Second

// LessonClient is the broker's system API for repository lessons as the reconciler uses it
// (*rooms.Client).
type LessonClient interface {
	Teach(ctx context.Context, in rooms.TeachRequest) (rooms.Lesson, error)
	StopLesson(ctx context.Context, repository string, number int, actor string) (rooms.Lesson, error)
	Recall(ctx context.Context, in rooms.RecallRequest) (rooms.Recall, error)
}

var _ LessonClient = (*rooms.Client)(nil)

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
