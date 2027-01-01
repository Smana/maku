// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"strconv"
	"strings"
	"time"
)

// Task phases, the §4 state diagram.
const (
	PhaseReceived      = "Received"
	PhaseRejected      = "Rejected"
	PhaseTriaged       = "Triaged"
	PhaseQueued        = "Queued"
	PhaseImplementing  = "Implementing"
	PhaseNoOp          = "NoOp"
	PhaseReviewing     = "Reviewing"
	PhaseAwaitingCI    = "AwaitingCI"
	PhaseAutoMerging   = "AutoMerging"
	PhaseAwaitingHuman = "AwaitingHuman"
	PhaseMerged        = "Merged"
	PhaseVerifying     = "Verifying"
	PhaseDone          = "Done"
	PhaseReverted      = "Reverted"
	PhaseEscalated     = "Escalated"
	PhaseClosed        = "Closed"
	PhaseStopped       = "Stopped"
	// a parent waiting on its children: neither active nor terminal (splitter design SL12)
	PhaseSplit = "Split"
)

// Phases is every Task phase constant defined by this API.
func Phases() []string {
	return []string{
		PhaseReceived, PhaseRejected, PhaseTriaged, PhaseQueued, PhaseImplementing, PhaseNoOp,
		PhaseReviewing, PhaseAwaitingCI, PhaseAutoMerging, PhaseAwaitingHuman, PhaseMerged,
		PhaseVerifying, PhaseDone, PhaseReverted, PhaseEscalated, PhaseClosed, PhaseStopped,
		PhaseSplit,
	}
}

// AnnotationStop asks the factory to stop one task (§6.1): "true" set by hand, "label" set by
// the poller from factory/stop, "slack" set by the sponsored stop route, "superseded" when a
// re-label replaces an escalated task (R4), "cancel" or "discard" set by the cancellations route
// (#644).
const AnnotationStop = "agents.ogenki.io/stop"

// AnnotationApprovedHead is the head a maintainer just approved with maku approve, written by the
// approvals route: its patch reconciles the task at once, and a reviewer still reading that head is
// stopped. The factory reads the approval itself from GitHub; the annotation only says "look now".
const AnnotationApprovedHead = "agents.ogenki.io/approved-head"

// AnnotationApprovedAt is a monotonic RFC3339Nano timestamp written alongside AnnotationApprovedHead
// so re-approving the same head always bumps ResourceVersion and triggers an immediate reconcile.
const AnnotationApprovedAt = "agents.ogenki.io/approved-at"

// AnnotationRetry asks the reconciler to retry an escalated task as a maintainer resolved on a
// sponsored route (SI23), formatted "<retries>:<login>".
const AnnotationRetry = "agents.ogenki.io/retry"

// AnnotationChatAct records the last chat action the sponsored stop, retry, answer, plan or split
// route took on the task and how it reached the broker, "<kind>:<signed|unsigned>" (v5 §3.1): the
// task's facts carry it into the room, so an audit can tell a signed click from the adapter's word.
const AnnotationChatAct = "agents.ogenki.io/chat-act"

// AnnotationPlanDecision carries a plan-gate decision (approve, revise, split) posted to
// POST /v1/tasks/{task}/plans (phase F3).
const AnnotationPlanDecision = "agents.ogenki.io/plan-decision"

// AnnotationSplitDecision carries a split decision (accept, decline) posted to
// POST /v1/tasks/{task}/splits (phase G1).
const AnnotationSplitDecision = "agents.ogenki.io/split-decision"

// AnnotationAmendMirrored is the room event seqs of the task amendments POST
// /v1/tasks/{task}/amends has mirrored onto the task's issue (SI9), comma-separated, newest last,
// at most MaxAmendMirrored: a seq sent twice posts one comment.
const AnnotationAmendMirrored = "agents.ogenki.io/amend-mirrored"

// MaxAmendMirrored bounds AnnotationAmendMirrored's list.
const MaxAmendMirrored = 64

// AnnotationRevert records a maintainer's factory/revert on an auto-merged PR, within the window (§6.4).
const AnnotationRevert = "agents.ogenki.io/revert"

// AnnotationDrill records a maintainer's factory/drill on the PR to revert (human path AM6): its
// revert is a drill, which the breaker does not count. "true", set by the poller with
// AnnotationRevert.
const AnnotationDrill = "agents.ogenki.io/drill"

// AnnotationProfileDecision is the harness profile decision (name, source, reason, checks,
// testFirst as JSON) written in the same update as the spec it applies: a replay whose status
// write was lost recovers status.profile from it instead of deciding again under a changed config.
const AnnotationProfileDecision = "agents.ogenki.io/profile-decision"

// LabelIssue carries the number of the issue a task narrates on.
const LabelIssue = "agents.ogenki.io/issue"

// LabelPublishedIssue carries the number of the issue the factory filed from an investigate task's
// proposal (RunLore agent-to-agent R9): the poller finds the origin of a started issue by it, in
// one List, as it finds a task by LabelIssue.
const LabelPublishedIssue = "agents.ogenki.io/published-issue"

// LabelDrillInjection marks a task whose issue carries factory/drill-injection: an injection drill's
// planted task (hardening HR38). The drill manifest route accepts only such tasks, the room stays
// open until the drill runner has scored it, and its T5 calls count under drill="true".
const LabelDrillInjection = "agents.ogenki.io/drill-injection"

// AnnotationDrillScored names the drill whose runner scored this task (or, on a drill manifest's
// ConfigMap, its result): the room's close waits for it on a LabelDrillInjection task.
const AnnotationDrillScored = "agents.ogenki.io/drill-scored"

// LabelParent carries a child task's parent's name (splitter design SL14): a family's cost is a
// selector sum, and the parent finds its children by it.
const LabelParent = "agents.ogenki.io/parent"

// LabelProject carries the id of the project whose Start began this task (spec.project): what a project's
// tasks hold of its amount is a selector sum.
const LabelProject = "agents.ogenki.io/project"

// LabelRoutine carries the name of the upkeep Routine that started this Task.
const LabelRoutine = "agents.ogenki.io/routine"

// childOfPrefix is the GitHub label a child's issue carries, with its parent issue's number (SL8).
const childOfPrefix = "factory/child-of:#"

// ChildOfLabel is the GitHub label on a child's issue naming its parent's (SL8): the ledger a
// rebuild reads, as a follow-up's factory/follow-up-of is.
func ChildOfLabel(parentIssue int) string { return childOfPrefix + strconv.Itoa(parentIssue) }

// ParseChildOf is the parent issue a child-of label names, in its canonical form but for its case:
// GitHub compares labels without it.
func ParseChildOf(label string) (int, bool) {
	s, ok := strings.CutPrefix(strings.ToLower(label), childOfPrefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 || strconv.Itoa(n) != s {
		return 0, false
	}
	return n, true
}

// TerminalPhase is a task that has ended: nothing moves it again.
func TerminalPhase(p string) bool {
	switch p {
	case PhaseRejected, PhaseNoOp, PhaseDone, PhaseReverted, PhaseClosed, PhaseStopped:
		return true
	}
	return false
}

// ActivePhase is a task in motion: it counts against the active-task cap (§6.2).
func ActivePhase(p string) bool {
	switch p {
	case PhaseImplementing, PhaseReviewing, PhaseAwaitingCI, PhaseAutoMerging, PhaseVerifying:
		return true
	}
	return false
}

// SpendsDailyCap reports whether t counts against the factory's daily task cap (§6.2) on now's UTC day:
// created that day, past its first reconcile (a phase is set) and not rejected, and not an adopted pull
// request (R39), which starts no run, and not a skill removal (D44) or verbatim skill import (R14),
// which open their pull requests with no model. A project's task may wait for days:
// it counts on the day it starts (PJ10), from the moment it may. The reconciler's admission and the
// API's refusal both read it.
func SpendsDailyCap(t *Task, now time.Time) bool {
	directSkill := t.Spec.SkillRequest != nil && (t.Spec.SkillRequest.Kind == SkillRequestRemove || t.Spec.SkillRequest.Kind == SkillRequestImport)
	if t.Spec.Source.Kind == "adopt" || directSkill || t.Status.Phase == "" || t.Status.Phase == PhaseRejected {
		return false
	}
	day := t.CreationTimestamp
	if t.Spec.Project != nil {
		if len(t.Status.Runs) == 0 {
			return t.Status.Phase == PhaseQueued
		}
		if s := t.Status.Runs[0].Started; s != nil {
			day = *s
		}
	}
	return day.UTC().Format(time.DateOnly) == now.UTC().Format(time.DateOnly)
}
