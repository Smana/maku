// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"slices"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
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

// noteJudgeResult records the completion judge's last word in the implementer run that just ended, about the
// commit that run reported. A run with no verdict leaves an earlier record on the commit it was about.
func (r *Reconciler) noteJudgeResult(ctx context.Context, t *v1alpha1.Task, verdict string) {
	result := ResultFailed
	switch verdict {
	case "met":
		result = ResultPassed
	case "":
		if stageRecord(t, "judge").Result == "" {
			r.noteResult(t, "judge", ResultSkipped, current(t).ID, "")
		}
		return
	}
	head, err := r.reportedHead(ctx, t)
	if err != nil { // recorded on no commit, a verdict never counts at the gate
		r.log().Warn("the judged commit was not read", "task.id", t.Name, "err", err)
	}
	r.noteResult(t, "judge", result, current(t).ID, head)
}

// stageRecord is t's record of stage, zero when it has none.
func stageRecord(t *v1alpha1.Task, stage string) v1alpha1.StageRecord {
	if i := slices.IndexFunc(t.Status.Stages, func(st v1alpha1.StageRecord) bool { return st.Stage == stage }); i >= 0 {
		return t.Status.Stages[i]
	}
	return v1alpha1.StageRecord{}
}
