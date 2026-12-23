// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"slices"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/rooms"
)

// The results of status.stages[].result: a closed list. Empty is a stage that has not ended.
const (
	ResultPassed  = "passed"
	ResultFailed  = "failed"
	ResultSkipped = "skipped"
)

// noteResult records how stage ended: run produced it ("" for a person's answer, or an approved split's part) and
// commit is the head it speaks about ("" for a plan). A stage that runs again replaces its result.
func (r *Reconciler) noteResult(t *v1alpha1.Task, stage, result, run, commit string) {
	r.noteStage(t, stage, "")
	for i := range t.Status.Stages {
		if st := &t.Status.Stages[i]; st.Stage == stage {
			st.Result, st.Run, st.Commit = result, run, commit
		}
	}
}

// notePlanFailed records that t's last scoper run left no plan to work from. Without one, nothing is recorded.
func (r *Reconciler) notePlanFailed(t *v1alpha1.Task) {
	for i := len(t.Status.Runs) - 1; i >= 0; i-- {
		if stageOfTaskRun(t, t.Status.Runs[i]) == "plan" {
			r.noteResult(t, "plan", ResultFailed, t.Status.Runs[i].ID, "")
			return
		}
	}
}

// clearResult takes away the result that the task's current run, just started, is to give: a run that ends without
// one leaves none, never the result of the run before it. A plan and a contract are not run again once they passed.
func clearResult(t *v1alpha1.Task) {
	stage := ""
	switch cur := *current(t); {
	case cur.Role == "implementer":
		stage = "judge"
	case isBuiltInReviewer(cur):
		stage = "review"
	}
	for i := range t.Status.Stages {
		if st := &t.Status.Stages[i]; st.Stage == stage {
			st.Result, st.Run, st.Commit = "", "", ""
		}
	}
}

// noteJudgeResult records how the completion judge left the implementer run that just ended for reason, about the
// commit that run leaves. Only a verdict of that run passes: one of a run it resumed was about other work. A room
// that cannot be read is retried for roomLogPatience, as a reviewer's verdict is; past it, and for a log too long
// to read, which only grows, no result is recorded and a maintainer decides.
func (r *Reconciler) noteJudgeResult(ctx context.Context, t *v1alpha1.Task, reason string) error {
	cur := current(t)
	said, complete, err := r.judgeMessages(ctx, t)
	head := ""
	if err == nil && complete {
		head, err = r.reportedHead(ctx, t)
	}
	if err != nil {
		if !errors.Is(err, rooms.ErrNoRoom) && r.Now().Sub(cur.Finished.Time) < roomLogPatience {
			t.Status.Reason = "waiting_room_log"
			return err
		}
		r.log().Warn("the judge's verdict was not read, so no result is recorded", "task.id", t.Name, "run.id", cur.ID, "err", err)
	}
	read := err == nil && complete
	if read && len(said) > 0 {
		if eff := judgeEffect(said[len(said)-1].Verdict, false); eff != "" {
			r.noteStage(t, "judge", eff)
		}
	}
	verdict := ""
	for _, m := range said {
		if m.run == cur.ID {
			verdict = m.Verdict
		}
	}
	switch {
	case reason == envelope.EndNotMet || reason == envelope.EndJudgeImpossible: // the harness's last word, posted or not
		r.noteResult(t, "judge", ResultFailed, cur.ID, head)
	case !read || verdict == "met" && head == "":
		r.noteResult(t, "judge", "", "", "")
	case verdict == "":
		r.noteResult(t, "judge", ResultSkipped, cur.ID, "")
	case verdict == "met":
		r.noteResult(t, "judge", ResultPassed, cur.ID, head)
	default:
		r.noteResult(t, "judge", ResultFailed, cur.ID, head)
	}
	return nil
}

// stageRecord is t's record of stage, zero when it has none.
func stageRecord(t *v1alpha1.Task, stage string) v1alpha1.StageRecord {
	if i := slices.IndexFunc(t.Status.Stages, func(st v1alpha1.StageRecord) bool { return st.Stage == stage }); i >= 0 {
		return t.Status.Stages[i]
	}
	return v1alpha1.StageRecord{}
}
