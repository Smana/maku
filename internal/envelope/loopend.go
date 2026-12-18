// SPDX-License-Identifier: Apache-2.0

package envelope

import "slices"

// HarnessEnd is the state_changed kind a bridge records when agent-run reports why the loop
// policy, or the scoper's tool-call limit, ended its run (loops design, "How a run ends"):
// {"kind":"harness_end","reason":…}.
const HarnessEnd = "harness_end"

// The loop policy's end reasons, as agent-run sends them on its final read (harness R13, skills feedback D14).
const (
	EndJudgeImpossible = "judge_impossible"
	EndStalled         = "stalled"
	EndNotMet          = "not_met"
	EndNoChange        = "no_change"
)

// EndBudgetCalls is the harness's end of a scoper run stopped at its tool-call limit before any
// handoff (harness roles HR2). The factory fails it open, as a missing scope.
const EndBudgetCalls = "budget_calls"

// EndBudgetRun is the harness's own stop at the run's binding cap (D12); the meter's revocation
// reads the same.
const EndBudgetRun = "budget-run"

// LoopEnd reports whether reason is one of the harness's end reasons: the loop policy's four,
// the scoper's tool-call limit, and the harness's own budget stop.
func LoopEnd(reason string) bool {
	return slices.Contains([]string{EndJudgeImpossible, EndStalled, EndNotMet, EndNoChange, EndBudgetCalls, EndBudgetRun}, reason)
}
