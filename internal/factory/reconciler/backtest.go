// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/forge"
)

// DecideRecordedPolicy replays one policy's own rows (judge, including protectedFiles, and
// requiresApproval) over a recorded diff and checks, preserving the recorded Paused and Capped
// flags from rows. A policy whose checks do not judge the diff needs a reviewer here as in the gate
// (MR12, MS2): the record names no workflow, so one with no reviewer run stands for one with no reviewer.
// Decisions that stopped before the policy's own rows (front checks or evidence) keep their recorded
// outcome without calling this.
func DecideRecordedPolicy(rows decision.Rows, diff forge.Diff, checks forge.Checks, class string, cl *config.Class) ArmDecision {
	if cl == nil || (!cl.Live && !cl.Shadow) {
		return ArmDecision{Verdict: "human", Reason: reasonNoPolicy}
	}
	resolved := withShape(*cl, class)
	rc := &config.Repository{Merge: config.Merge{MaxPerDay: 1}}
	in := ArmInputs{
		Checks:   checks,
		DiffRead: true,
		Stats:    diff.Files,
		Task:     &v1alpha1.Task{Spec: v1alpha1.TaskSpec{PredictedClass: class}},
	}
	in.Files.Base, in.Files.Head = diff.Base, diff.Head
	if rows.Paused {
		in.PausedByClass = map[string]bool{class: true}
	}
	if rows.Capped {
		in.ArmedToday = rc.Merge.PerDay()
	}
	d, holds := judge(in, rc, class, resolved, rows)
	if holds && rows.Reviewer == noReviewer && !checksJudge(in, resolved) {
		d = ArmDecision{Verdict: "human", Reason: reasonVerdictMissing, Matched: class, Rows: d.Rows}
	}
	return withApproval(d, in, approvalPaths(resolved))
}
