// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/runs"
)

// scoperDue: the task's mode is scoper and its scoper has not ended (scoper plan S13). A resumed or
// retried scoper is due again; once status.scope is set, every later run is an implementer's.
func scoperDue(t *v1alpha1.Task) bool { return scoperPlanned(t) && t.Status.Scope == nil }

// scoperPlanned: the task runs a scoper at some point, before or after it has. A part of a split
// carries its scope in its spec: it never runs a scoper (splitter design SL5).
func scoperPlanned(t *v1alpha1.Task) bool {
	return t.Spec.ScopeMode == string(config.ScopeScoper) && t.Spec.Scope == nil
}

// scoperSpec is the scoper's claim: a triager run at the configured planTier's model and run caps
// (light when unset, WR6). The tier label is what the meter caps the run's USD by. Its spend
// counts toward the task's caps as every run's does.
func (r *Reconciler) scoperSpec(cfg *config.Config, t *v1alpha1.Task, text string) runs.Spec {
	s := r.implementerSpec(cfg, t, text)
	s.PRDraft = false
	s.Role = "triager"
	s.Persona = "scoper"
	planTier := cfg.Scoper.PlanTierOr()
	// Offered a split, the scoper also plans every part, and the light tier's run cap is what ended drill
	// 6ysg5vvt's (budget-run at $0.51 in cache reads, before any handoff): it runs at the higher of the
	// task's tier and planTier. Without a split, it runs at planTier (light when unset).
	if t.Spec.Split == nil || (cfg.Scoper.PlanTier != "" && slices.Index(tiers, planTier) > slices.Index(tiers, s.Tier)) {
		tier := cfg.Tiers[planTier]
		s.Tier, s.MaxTokens, s.MaxMinutes = planTier, tier.RunTokens, tier.RunMinutes
		if tier.Model != "" {
			s.Model = tier.Model
		}
	}
	if (t.Spec.Source.Kind == "api" || t.Spec.Source.Kind == v1alpha1.SourceKindRoutine) && t.Spec.Budget.RunTokens > 0 { // never above the ceiling-derived run (C4)
		s.MaxTokens = min(s.MaxTokens, t.Spec.Budget.RunTokens)
	}
	return s
}

// startScoper starts the scoper run, a plan revision's included, or resumes a lost one with its own
// brief. Either quotes the room's queued messages, and the run consumes what it quoted.
func (r *Reconciler) startScoper(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	text, refs, err := r.briefWithQueue(ctx, t, func(nonce string) string {
		return ScoperBrief(t, nonce, cfg.Scoper, r.profileChoices(cfg, t), r.implementerSkills(ctx, t))
	})
	if err != nil {
		return err
	}
	return r.startConsuming(ctx, cfg, t, r.scoperSpec(cfg, t, text), nextTrigger(t), refs)
}

// The bounce's reason and label (SC8). The label is an output the factory never reads.
const (
	ReasonNeedsAuthor = "needs_author"
	LabelNeedsAuthor  = "factory/needs-author"
)

// escalatesScoper are the scoper ends that escalate as any run's (scoper plan S14): a person
// stopped it, or the task, its payer or the fleet has no budget left, or the cluster had no
// capacity (run_unschedulable) or the task no budget (resume_budget) for it: capacity and budget
// ends, not the scoper's failure. Every other end without a handoff goes to scoperFailed.
var escalatesScoper = []string{"manual", "revoked", "deleted", "budget-task", "budget-principal", "budget-fleet", "budget-person", "budget-upkeep",
	"run_unschedulable", "resume_budget"}

// scoped ends the scoper run (SC8, SC11): the implementer is queued with the scope, or without it
// when the run left none; a question bounces the task to its issue's author.
func (r *Reconciler) scoped(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, phase, reason string) error {
	if slices.Contains(escalatesScoper, reason) {
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, reason)
	}
	sc, split, seq, summary, err := r.lastScope(ctx, t)
	if err != nil {
		return err
	}
	if t.Spec.Split != nil && split == nil && sc != nil && sc.State == envelope.ScopeReady && mentionsSplit(summary) {
		r.unstatedSplit(ctx, t)
	}
	if split != nil && sc != nil && sc.State != envelope.ScopeReady {
		r.ignoreSplit(ctx, t, seq) // a question bounces alone (splitter design SL2)
		split = nil
	}
	switch {
	case sc == nil && phase == "Succeeded" && planOwed(t):
		return r.planMissing(ctx, cfg, t, "missing")
	case sc == nil && phase == "Succeeded":
		// It finished and handed off no scope: the agent's own end, which fails open, said in the room.
		return r.scopeNotChecked(ctx, cfg, t, "the scoper finished without handing off a scope", "missing", "missing")
	case sc == nil:
		return r.scoperFailed(ctx, cfg, t, reason)
	case sc.State == envelope.ScopeReady && planGateApplies(t):
		if r.repo(cfg, t).PlanGateMode() == "auto" {
			return r.autoApprovePlanGate(ctx, cfg, t, sc, split, seq)
		}
		r.countScoper(ctx, t, "ready")
		return r.enterPlanGate(ctx, cfg, t, sc, split, seq, "ready")
	case sc.State == envelope.ScopeReady && split != nil:
		return r.splitHandoff(ctx, cfg, t, sc, split, seq)
	case sc.State == envelope.ScopeReady:
		return r.scopeEnd(ctx, cfg, t, sc, "ready", seq)
	case t.Spec.Issue == 0 && planOwed(t): // nobody to ask, and a plan to approve: it shows its assumptions
		r.countScoper(ctx, t, "assumed")
		return r.enterPlanGate(ctx, cfg, t, assumed(*sc), nil, seq, "assumed")
	case t.Spec.Issue == 0: // a schedule has no author to ask
		return r.scopeEnd(ctx, cfg, t, assumed(*sc), "assumed", seq)
	}
	return r.bounce(ctx, cfg, t, sc, seq)
}

// lastScope is the scoper run's scope and split: the last handoff of the current run that carries
// a valid scope, after the run's start seq, its split if any, and that handoff's seq. The factory
// checks the scope again here and the split where it is used: the broker stored them redacted.
func (r *Reconciler) lastScope(ctx context.Context, t *v1alpha1.Task) (*envelope.Scope, *envelope.Split, int64, string, error) {
	cur := current(t)
	evs, _, err := r.roomTail(ctx, t.Status.RoomRef, cur.StartSeq, func(e envelope.Event) bool {
		return e.Type == envelope.Handoff && e.RunID == cur.ID
	})
	if err != nil {
		return nil, nil, 0, "", err
	}
	for i := len(evs) - 1; i >= 0; i-- {
		var p envelope.HandoffPayload
		// Only the handoff to the implementer carries a scope the factory uses.
		if json.Unmarshal(evs[i].Payload, &p) == nil && p.ToRole == "implementer" && p.Scope != nil && p.Scope.Validate() == nil {
			return p.Scope, p.Split, evs[i].Seq, p.Summary, nil
		}
	}
	return nil, nil, 0, "", nil
}

// scoperFailed is a scoper run that ended without a handoff. Its own limits, the run cap and the
// tool-call limit (HR2: the harness's budget_calls), fail open as designed (drill 6ysg5vvt): the
// task runs whole, unscoped, and the room says the scope was not checked. A plan-first task stops there
// instead (planMissing): its promise is no code before an approved plan. Every other end is a
// failure of the scoper or its infrastructure, and the implementer never starts unscoped after it
// (#451): the task escalates as scoper_failed, the issue and the room saying the scope was not
// checked. A provider's refusal never reaches here: it holds the task like any run's (#450). A run cap
// and the tool-call limit are each counted apart from other failures. The note is best effort.
func (r *Reconciler) scoperFailed(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, reason string) error {
	switch {
	case reason == "budget-run" && planOwed(t):
		return r.planMissing(ctx, cfg, t, "budget")
	case reason == envelope.EndBudgetCalls && planOwed(t):
		return r.planMissing(ctx, cfg, t, envelope.EndBudgetCalls)
	case reason == "budget-run":
		return r.scopeNotChecked(ctx, cfg, t, "the scoper ran out of budget before handing off", "failed", "budget")
	case reason == envelope.EndBudgetCalls:
		return r.scopeNotChecked(ctx, cfg, t, "the scoper reached its tool-call limit before handing off", "failed", envelope.EndBudgetCalls)
	}
	r.log().Warn("the scoper failed; the task escalates instead of running unscoped", "task.id", t.Name, "reason", reason)
	r.countScoper(ctx, t, "failed")
	r.notePlanFailed(t)
	return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, ReasonScoperFailed)
}

// ReasonScoperFailed is the escalation of a task whose scoper failed (#451): its scope was not checked.
const ReasonScoperFailed = "scoper_failed"

// scopeNotChecked is a scoper end the design lets the task go on after, with no scope: the room says
// the scope was not checked, and the implementer is queued. The note is best effort.
func (r *Reconciler) scopeNotChecked(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, what, state, outcome string) error {
	r.log().Warn("the scoper ended without a handoff; the task runs whole, scope not checked", "task.id", t.Name, "what", what)
	if err := narrate.Room(ctx, r.Rooms, t, "scope-failed", "Agent factory: "+what+"; scope not checked, so the task runs whole, with no scope or split.",
		func(ctx context.Context) error { return r.Client.Status().Update(ctx, t) }); err != nil {
		r.log().Warn("the scoper's failure note not posted", "task.id", t.Name, "err", err)
	}
	return r.scopeEndAs(ctx, cfg, t, nil, state, 0, outcome)
}

// mentionsSplit: the handoff's summary speaks of splitting the task.
func mentionsSplit(summary string) bool { return strings.Contains(strings.ToLower(summary), "split") }

// SplitUnstated is a split the scoper described but did not hand off: its handoff carries no split.
const SplitUnstated = "unstated"

// unstatedSplit makes drill ziawgisq's silent case visible: offered a split, the scoper wrote one in its
// summary and handed off none, so the task runs whole. Logged, counted, and said in the room; best effort.
func (r *Reconciler) unstatedSplit(ctx context.Context, t *v1alpha1.Task) {
	class := t.Spec.PredictedClass
	r.log().Warn("the scoper's summary describes a split its handoff does not carry; the task runs whole", "task.id", t.Name)
	record(ctx, func(ctx context.Context) { r.Metrics.Split(ctx, class, SplitUnstated) })
	text := "The scoper's summary describes a split, but its room_handoff carried no split {why, children}, so no split " +
		"is proposed and the task runs whole on its scope."
	if err := narrate.Room(ctx, r.Rooms, t, "split-unstated", text,
		func(ctx context.Context) error { return r.Client.Status().Update(ctx, t) }); err != nil {
		r.log().Warn("the unstated split's room note not posted", "task.id", t.Name, "err", err)
	}
}

// countScoper counts one ended scoper run by its outcome.
func (r *Reconciler) countScoper(ctx context.Context, t *v1alpha1.Task, outcome string) {
	class := t.Spec.PredictedClass
	record(ctx, func(ctx context.Context) { r.Metrics.ScoperRun(ctx, class, outcome) })
}

// scopeEnd records the scoper's outcome, resolves the profile on sc (nil: no scope) and queues the
// implementer's first run.
func (r *Reconciler) scopeEnd(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, sc *envelope.Scope, state string, seq int64) error {
	return r.scopeEndAs(ctx, cfg, t, sc, state, seq, state)
}

// scopeEndAs is scopeEnd counted under outcome, which may say more than the recorded state.
func (r *Reconciler) scopeEndAs(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, sc *envelope.Scope, state string, seq int64, outcome string) error {
	if err := r.resolveProfile(ctx, cfg, t, sc); err != nil {
		return err
	}
	if sc != nil && len(sc.Touches) > 0 {
		if err := r.applyLatePlanRequires(ctx, cfg, t, sc.Touches); err != nil {
			return err
		}
	}
	t.Status.Scope = &v1alpha1.ScopeStatus{State: state, Seq: seq}
	r.noteStage(t, "plan", planEffect(nil, scopeForEffect(sc), false, sc != nil))
	if state == "ready" {
		r.noteResult(t, "plan", ResultPassed, current(t).ID, "")
	} else {
		r.notePlanFailed(t)
	}
	if state == "assumed" {
		r.noteStage(t, "ask", "asked_assumed")
	}
	if t.Spec.Split != nil && t.Status.Split == nil {
		r.noteStage(t, "split", "not_proposed")
	}
	r.countScoper(ctx, t, outcome)
	t.Status.NextTrigger = "initial" // the scoper's run was no attempt at the work
	r.to(t, v1alpha1.PhaseQueued, "")
	return nil
}

// bounce is SC8: Escalated, needs_author, one comment and the label. Not end(): its Ended comment
// would be a second one, and a question says nothing of the tier.
func (r *Reconciler) bounce(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, sc *envelope.Scope, seq int64) error {
	t.Status.Scope = &v1alpha1.ScopeStatus{State: "question", Seq: seq}
	r.noteStage(t, "plan", planEffect(nil, nil, true, true))
	r.notePlanFailed(t)
	n, name := t.Spec.Issue, t.Name
	r.countScoper(ctx, t, "question")
	record(ctx, func(ctx context.Context) {
		if err := r.gh(ctx).AddLabels(ctx, n, LabelNeedsAuthor); err != nil {
			r.log().Warn("label not added", "task.id", name, "label", LabelNeedsAuthor, "err", err)
		}
	})
	r.releaseUnheld(ctx, t)
	r.to(t, v1alpha1.PhaseEscalated, ReasonNeedsAuthor)
	narrateLater(t, narrate.NeedsAuthor(t, sc.Question, sc.Assumptions[0], r.repo(cfg, t).Maintainers, cfg.RoomsURL))
	r.outcome(ctx, cfg, t)
	return nil
}

// scoperRun: the task's current run is its scoper's, not yet ended into status.scope. An investigate
// task is never in scoper mode, so R38's end is untouched.
func scoperRun(t *v1alpha1.Task) bool {
	return scoperDue(t) && len(t.Status.Runs) > 0 && current(t).Role == "triager"
}

// taskScope is the task's scope for an implementer brief: the handoff status.scope names, nil when
// the scoper left none or never ran.
func (r *Reconciler) taskScope(ctx context.Context, t *v1alpha1.Task) (*Scoped, error) {
	if t.Spec.Scope != nil { // a part of a split: its scope is its spec's, approved with the split (SL5, SL9)
		return &Scoped{Scope: envelopeScope(t.Spec.Scope), Part: t.Spec.Parent}, nil
	}
	st := t.Status.Scope
	if st == nil || st.Seq == 0 {
		return nil, nil
	}
	evs, _, err := r.Rooms.EventsSince(ctx, t.Status.RoomRef, st.Seq-1, func(e envelope.Event) bool {
		return e.Seq == st.Seq && e.Type == envelope.Handoff
	})
	if err != nil {
		return nil, err
	}
	if len(evs) == 0 {
		r.log().Warn("scope handoff not in the room: the brief goes unscoped", "task.id", t.Name, "seq", st.Seq, "state", st.State)
		return nil, nil
	}
	var p envelope.HandoffPayload
	// Checked again: the room is the broker's, but this text reaches a prompt.
	if json.Unmarshal(evs[0].Payload, &p) != nil || p.Scope == nil || p.FromRole != "triager" || p.ToRole != "implementer" || p.Scope.Validate() != nil {
		return nil, nil
	}
	return &Scoped{Scope: *p.Scope, Seq: st.Seq, Assumed: st.State == "assumed"}, nil
}

// unbounce readies an escalated task's scope for its next run. One that still owes a plan is planned again,
// whatever scope and proposed parts it kept. A bounced one runs on without its author's answer (SC8 (b)): on
// the scoper's first assumption, with no second scoper run.
func (r *Reconciler) unbounce(ctx context.Context, t *v1alpha1.Task) {
	r.leaveBounce(ctx, t, "retry")
	switch {
	case planOwed(t):
		t.Status.Scope = nil
		if sp := t.Status.Split; sp != nil && sp.State == SplitProposed {
			t.Status.Split = nil
		}
	case t.Status.Reason == ReasonNeedsAuthor && t.Status.Scope != nil: // nil: bounced at intake, before any scoper
		t.Status.Scope.State = "assumed"
	}
}

// leaveBounce is a needs_author task leaving Escalated (SC8, SC12): the label goes, and exit, when
// one of the three, is counted (best effort: a replayed reconcile can count an exit twice). Called before the transition, while the reason still says so.
func (r *Reconciler) leaveBounce(ctx context.Context, t *v1alpha1.Task, exit string) {
	if t.Status.Phase != v1alpha1.PhaseEscalated || t.Status.Reason != ReasonNeedsAuthor {
		return
	}
	switch exit {
	case "retry":
		r.noteStage(t, "ask", "asked_assumed")
	case "relabel":
		r.noteStage(t, "ask", "asked_answered")
	}
	class, n, name := t.Spec.PredictedClass, t.Spec.Issue, t.Name
	if exit != "" {
		record(ctx, func(ctx context.Context) { r.Metrics.ScopeBounce(ctx, class, exit) })
	}
	record(ctx, func(ctx context.Context) {
		if err := r.gh(ctx).RemoveLabel(ctx, n, LabelNeedsAuthor); err != nil {
			r.log().Warn("label not removed", "task.id", name, "label", LabelNeedsAuthor, "err", err)
		}
	})
}
