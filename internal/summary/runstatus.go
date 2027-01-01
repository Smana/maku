// SPDX-License-Identifier: Apache-2.0

package summary

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/policy/matrix"
)

// ApprovalCounts is a room's live approvals as its status line counts them for a viewer.
type ApprovalCounts struct {
	Mine   int `json:"mine"`   // the viewer may decide them
	Others int `json:"others"` // only others may
}

// Decidable reports whether web, the viewer as the web UI, may decide an approval its prompters
// prompted: the Decide right, and under four-eyes not one of them (OD-16), as the page's
// decideStatus and the act's check say.
func Decidable(web matrix.Subject, fourEyes bool, prompters []string) bool {
	return matrix.Allowed(web, matrix.Decide) && (!fourEyes || !slices.Contains(prompters, web.ID))
}

// CountApprovals counts the live approvals of st for web: one past its deadline that the sweep
// has not decided is none, as needsYou drops it. nil when none is live.
func (st State) CountApprovals(web matrix.Subject, fourEyes bool, now time.Time) *ApprovalCounts {
	var c ApprovalCounts
	for _, a := range st.Pending {
		switch {
		case !a.ExpiresAt.IsZero() && now.After(a.ExpiresAt):
		case Decidable(web, fourEyes, a.Prompters):
			c.Mine++
		default:
			c.Others++
		}
	}
	if c == (ApprovalCounts{}) {
		return nil
	}
	return &c
}

// Run status kinds: the first thing a room says, so a reader sees at a glance where it stands.
// web/src/run-status.ts mirrors this file; internal/summary/runstatus_cases.json is the
// cases both pass.
const (
	KindRunning      = "running"
	KindQueued       = "queued"
	KindWaitingYou   = "waiting-you"
	KindWaitingOther = "waiting-other"
	KindWaitingPR    = "waiting-pr"
	KindWaiting      = "waiting"
	KindDone         = "done"
	KindFailed       = "failed"
	KindStopped      = "stopped"
)

// RunStatus is a room's status line: a kind (the page colours by it), an icon and words. The words
// are fixed phrases, numbers and a role the broker bounds: never text an agent wrote.
type RunStatus struct {
	Kind  string `json:"kind"`
	Icon  string `json:"icon"`
	Words string `json:"words"`
}

// String is the line as text: "● Running — implementer, 4 min".
func (s RunStatus) String() string { return s.Icon + " " + s.Words }

// StatusIn is what StatusLine reads, all of it from the summary and the viewer's approvals.
type StatusIn struct {
	State, Phase string
	ReasonCode   string    // the factory's raw reason code (the summary's reasonCode), never its prose
	RunRole      string    // the run's role
	RunStart     time.Time // zero when unknown
	RunPresent   bool      // an agent is present now
	PR, Issue    int
	MergedByHand bool // a person merged the pull request, not Maku and not another App
	Mine, Others int  // live approvals the viewer may decide, and those only others may
	Step         *Step
	Now          time.Time
	// WaitsFor is the issue the task waits for before it starts, or asks about.
	WaitsFor *envelope.WaitsForFact
}

var roleRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)

// failureWords is why a task failed, in words, by the factory's reason code.
func failureWords() map[string]string {
	return map[string]string{
		"budget-task": "too little task budget left for a run", "resume_budget": "too little task budget left to resume", "ci_red": "CI stayed red",
		"ci_cancelled": "a check was cancelled", "deadline": "time limit reached", "agent_error": "the agent stopped on an error",
		"model_unavailable_billing": "the model provider refused: billing", "model_unavailable_auth": "the model provider refused: auth",
		"model_unavailable_quota": "the model provider refused: quota", "scoper_failed": "the scope was not checked",
		"plan_missing": "no plan was produced",
		"agent_stuck":  "the agent was stuck", "stuck": "no activity", "stalled": "no progress",
		"not_met": "the acceptance checks are unmet", "judge_impossible": "cannot be done as asked", "pod_lost": "the sandbox was lost",
		"run_unschedulable": "no capacity for the run", "secret_scan_red": "the secret scan failed",
		"review_rounds_exhausted": "the review did not settle", "no_verdict": "no review verdict",
		reasonIssueEdited: "its issue was edited",
	}
}

// Elapsed is a duration at a glance, by the one duration rule (Span): "40 s", "4 min", "1 h 5 min".
func Elapsed(from, now time.Time) string { return Span(now.Sub(from)) }

// StatusLine is the room's status, "" kind when the state is one this broker does not know.
func StatusLine(in StatusIn) RunStatus {
	s := func(kind, icon, words string) RunStatus { return RunStatus{kind, icon, words} }
	fail := func() RunStatus {
		w := failureWords()[in.ReasonCode]
		switch {
		case w != "":
		case in.Phase == "Rejected":
			w = "rejected"
		case in.Phase == "Reverted":
			w = "the merge was reverted"
		}
		if w == "" {
			return s(KindFailed, "✗", "Failed")
		}
		return s(KindFailed, "✗", "Failed — "+w)
	}
	switch {
	case in.State == StateDone && in.Phase == "NoOp":
		return s(KindDone, "✓", "Done — nothing to change")
	case in.State == StateDone && in.PR > 0 && in.MergedByHand:
		return s(KindDone, "✓", "Done — merged by hand")
	case in.State == StateDone && in.PR > 0:
		return s(KindDone, "✓", "Done — merged")
	case in.State == StateDone:
		return s(KindDone, "✓", "Done")
	case in.State == StateFailed:
		return fail()
	case in.State == StateStopped || in.Phase == "Closed" || in.Phase == "Sealed":
		if w := stopWords()[in.ReasonCode]; w != "" { // #644: a cancel, a discard, a deleted issue
			return s(KindStopped, "■", "Stopped — "+w)
		}
		return s(KindStopped, "■", "Stopped")
	case in.Mine == 1:
		return s(KindWaitingYou, "⏳", "Waiting for you — approve a pending action")
	case in.Mine > 1:
		return s(KindWaitingYou, "⏳", fmt.Sprintf("Waiting for you — decide %d approvals", in.Mine))
	case in.Others > 0:
		return s(KindWaitingOther, "⏳", "Waiting for another approver")
	case in.Step != nil && in.Step.Kind == StepPR && in.PR > 0 && in.Step.Approve:
		return s(KindWaitingPR, "⏳", fmt.Sprintf("Waiting — review and approve PR #%d", in.PR))
	case in.Step != nil && in.Step.Kind == StepPR && in.PR > 0:
		return s(KindWaitingPR, "⏳", fmt.Sprintf("Waiting — review and merge PR #%d", in.PR))
	case in.Step != nil && in.Step.Kind == StepAnswer && in.Issue > 0:
		return s(KindWaiting, "⏳", fmt.Sprintf("Waiting — answer the question on issue #%d", in.Issue))
	case in.Phase == "Escalated":
		if w := cmp.Or(LostWords(in.WaitsFor), failureWords()[in.ReasonCode]); w != "" {
			return s(KindWaiting, "⏳", "Escalated — "+w)
		}
		return s(KindWaiting, "⏳", "Escalated — a maintainer decides")
	case in.Phase == "AwaitingHuman":
		return s(KindWaiting, "⏳", "Waiting on a maintainer")
	case in.State == StateWaiting:
		return s(KindWaiting, "⏳", "Waiting — for the next message or run")
	case in.Phase == "Triaged" && in.WaitsFor != nil:
		w := "Waits for " + AwaitedWords(*in.WaitsFor)
		switch in.WaitsFor.Why {
		case envelope.WaitReverted:
			w += ": its change was reverted"
		case envelope.WaitCircle:
			w += ", which waits for it too"
		}
		return s(KindWaiting, "⏳", w)
	case in.Phase == "Triaged" && waitWords()[in.ReasonCode] != "":
		return s(KindWaiting, "⏳", "Waiting — "+waitWords()[in.ReasonCode])
	case in.State == StateQueued:
		return s(KindQueued, "○", "Queued")
	case in.State == StateRunning && in.RunPresent:
		parts := ""
		if roleRE.MatchString(in.RunRole) {
			parts = in.RunRole
		}
		if !in.RunStart.IsZero() {
			if parts != "" {
				parts += ", "
			}
			parts += Elapsed(in.RunStart, in.Now)
		}
		if parts == "" {
			return s(KindRunning, "●", "Running")
		}
		return s(KindRunning, "●", "Running — "+parts)
	// The headline is the task's state, never the last run's: a run that ended leaves the task
	// reviewing or waiting on CI, not finished.
	case in.State == StateRunning && in.PR > 0 && in.Phase == "Reviewing":
		return s(KindRunning, "●", fmt.Sprintf("Reviewing — PR #%d handed to the reviewer", in.PR))
	case in.State == StateRunning && in.Phase == "AwaitingCI" && in.PR > 0:
		return s(KindWaiting, "⏳", fmt.Sprintf("Waiting on CI — PR #%d", in.PR))
	case in.State == StateRunning && in.Phase == "AwaitingCI":
		return s(KindWaiting, "⏳", "Waiting on CI")
	case in.State == StateRunning:
		return s(KindRunning, "●", "Running — between runs")
	}
	return RunStatus{}
}

// StatusOf is the status of a summary, as the caller holds it: now is the clock the run's age reads.
func StatusOf(s Summary, now time.Time) RunStatus {
	in := StatusIn{State: s.Status.State, Phase: s.Status.Phase, ReasonCode: s.Status.ReasonCode, Step: s.Step, Now: now}
	if in.State == "" {
		in.State = Coarse(s.Status.Phase, s.Status.Phase, false)
	}
	if r := s.Status.Run; r != nil {
		in.RunRole, in.RunStart, in.RunPresent = r.Role, r.StartedAt, r.EndedAt.IsZero()
	}
	if s.Status.PR != nil {
		in.PR = s.Status.PR.Number
		f := envelope.TaskFacts{PR: s.Status.PR}
		if p := s.Status.Policy; p != nil {
			f.Policy = &p.PolicyFact
		}
		in.MergedByHand = MergedByHand(&f)
	}
	if s.Status.Issue != nil {
		in.Issue = s.Status.Issue.Number
	}
	if w := s.Status.WaitsFor; w != nil {
		in.WaitsFor = &w.WaitsForFact
	}
	if a := s.Status.Approvals; a != nil {
		in.Mine, in.Others = a.Mine, a.Others
	} else { // a broker without the counts: what needs the caller is theirs
		for _, n := range s.NeedsYou {
			if n.Kind == "approval" {
				in.Mine++
			}
		}
	}
	return StatusLine(in)
}

// ClosedLine is a closed room's status, whole on one line: the status line, and for a stopped room who
// closed it and what the task had stopped on ("Stopped by @ada, budget spent"). by is a GitHub login,
// "" when nobody the broker can name closed it. The factory's task facts say neither for a stop.
func ClosedLine(in StatusIn, by string) RunStatus {
	s := StatusLine(in)
	if s.Kind != KindStopped {
		return s
	}
	why := stopWords()[in.ReasonCode]
	if why == "" {
		why = failureWords()[in.ReasonCode]
	}
	if strings.HasPrefix(in.ReasonCode, "budget-") {
		why = "budget spent"
	}
	switch {
	case by != "" && why != "":
		s.Words = "Stopped by @" + by + ", " + why
	case by != "":
		s.Words = "Stopped by @" + by
	case why != "":
		s.Words = "Stopped — " + why
	}
	return s
}

// stopWords are the stops the status line names (#644); web/src/run-status.ts holds the same.
func stopWords() map[string]string {
	return map[string]string{"cancelled": "cancelled", "discarded": "discarded", "issue_deleted": "issue deleted", "project_stopped": "its project was stopped"}
}

// waitWords is what holds back a task that waits for no issue and may not start yet; web/src/run-status.ts holds the same.
func waitWords() map[string]string {
	return map[string]string{"waiting_project_paused": "its project is paused", "waiting_project_amount": "its project's amount is used up",
		"waiting_task_limit": "today's tasks are used"}
}
