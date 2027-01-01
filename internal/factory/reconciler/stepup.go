// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"encoding/json"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/narrate"
)

// TriggerEscalation is the trigger of the run a step queues.
const TriggerEscalation = "escalation"

// group is the escalation group of an escalated reason; "" goes to the human.
func group(reason string) string {
	switch reason {
	case "budget-run", "stalled", "budget-task":
		return "out_of_budget"
	case "not_met", "review_rounds_exhausted":
		return "not_converged"
	case "ci_red":
		return "ci_red"
	}
	return ""
}

func stepUpRoleMatches(reason, role string) bool {
	switch reason {
	case "budget-task":
		// The task cap stops the next run before it starts, whichever role it is: the role of the
		// run before it (a reviewer's, after a rescue retry) says nothing about the step.
		return true
	case "review_rounds_exhausted":
		return role == "reviewer"
	case "ci_red":
		return role == "implementer" || role == "reviewer"
	default:
		return role == "implementer"
	}
}

func alreadyStepped(p *v1alpha1.ProfileStatus) bool {
	if p == nil {
		return false
	}
	if p.Source == "escalation" {
		return true
	}
	return p.StepUp != nil && (p.StepUp.Mode == "auto" || p.StepUp.Mode == "manual")
}

// deeper is what running t under a deeper workflow comes to. The step up, the command, its API and every text read
// it, so none quotes another ceiling or names a retry another refuses.
type deeper struct {
	// CeilingMicroUSD is the task budget t is held to there; past the confirmed cost, the one it would need.
	CeilingMicroUSD int64
	OverConfirmed   bool           // the workflow costs more than the cost confirmed for t
	Fits            bool           // the step is taken: within the confirmed cost, with a run's budget left
	trial           *v1alpha1.Task // t with the workflow's spec
}

// deeperUnder is t stepped to workflow target, which cfg defines.
func deeperUnder(cfg *config.Config, t *v1alpha1.Task, target string) deeper {
	v, _ := cfg.Workflow(target)
	d := deeper{trial: t.DeepCopy()}
	if t.Spec.Project != nil { // its cap may be what its project had left: the workflow's own is the one to quote
		d.trial.Spec.Budget = ownBudget(cfg, t)
	}
	profileSpec(cfg, d.trial, target, v)
	d.CeilingMicroUSD = d.trial.Spec.Budget.TaskMicroUSD
	tier := cfg.TaskTier(cfg.RepositoryFor(t.Spec.Repository), target, t.Spec.Budget.Tier)
	if full := int64(cfg.Tiers[tier].TaskUSD * 1e6); t.Spec.MaxMicroUSD > 0 && full > t.Spec.MaxMicroUSD {
		d.CeilingMicroUSD, d.OverConfirmed = full, true
	}
	d.Fits = !d.OverConfirmed && runFits(cfg, d.trial)
	return d
}

// DeeperRetry is what /factory retry deeper does to t: the workflow it runs, "" when there is none to step to, the
// task ceiling there, and whether the retry is taken rather than refused at a cap.
func DeeperRetry(cfg *config.Config, t *v1alpha1.Task) (target string, ceilingMicroUSD int64, taken bool) {
	p := t.Status.Profile
	// One that owes a plan has no scope to settle its workflow: the one it was given steps.
	if p == nil || (!p.Resolved && !planOwed(t)) || alreadyStepped(p) {
		return "", 0, false
	}
	if p.StepUp != nil && p.StepUp.Mode == "offered" && cfg.IsWorkflow(p.StepUp.To) {
		target = p.StepUp.To // the one every text names
	} else {
		target = cfg.StepUpFor(p.Name, "stalled")
	}
	if target == "" || target == p.Name || !cfg.IsWorkflow(target) {
		return "", 0, false
	}
	d := deeperUnder(cfg, t, target)
	return target, d.CeilingMicroUSD, d.Fits
}

// deeperOffered: a step is offered on t, and /factory retry deeper would take it.
func deeperOffered(cfg *config.Config, t *v1alpha1.Task) bool {
	if p := t.Status.Profile; p == nil || p.StepUp == nil || p.StepUp.Mode != "offered" {
		return false
	}
	_, _, taken := DeeperRetry(cfg, t)
	return taken
}

// stepUp runs t once more under the workflow its own workflow's stepUp (or legacy escalation) names
// for reason, instead of escalating it (WR4). When auto step-up is held back (a run of a role the
// reason does not step, a workflow-evaluation arm, pinned workflow, capped below target ceiling,
// repository stepUp: ask, or a confirmed plan that did not show the stepped-up figure), it records
// StepUp{Mode: "offered"} and lets the task escalate with the offer and its reason. Two cases escalate
// without one: a repository's stepUp: off, and a deeper workflow whose cap leaves less than one run.
func (r *Reconciler) stepUp(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, reason string) (bool, error) {
	p := t.Status.Profile
	if p == nil || !p.Resolved || len(t.Status.Runs) == 0 {
		return false, nil
	}
	if d, ok := decided(t); ok && d.Source == "escalation" && p.Source != "escalation" {
		// The step's spec write landed and its status write did not: the persisted step binds, not today's config.
		r.stepped(t, d)
		return true, nil
	}
	g := group(reason)
	if g == "" {
		return false, nil
	}
	target := cfg.StepUpFor(p.Name, reason)
	if target == "" || target == p.Name || alreadyStepped(p) {
		return false, nil // the same workflow again rarely converges: a maintainer decides (P10)
	}
	mode := r.repo(cfg, t).StepUpMode()
	if mode == "off" {
		return false, nil
	}
	v, ok := cfg.Workflow(target)
	if !ok {
		return false, nil
	}
	rc := r.repo(cfg, t)
	next := deeperUnder(cfg, t, target)
	ceiling := next.CeilingMicroUSD
	if !next.OverConfirmed && !next.Fits {
		// No offer: /factory retry deeper would be refused. The task escalates, and says what stopped the step.
		byRepository := cfg.TaskTier(rc, target, t.Spec.Budget.Tier) != cfg.TaskTier(nil, target, t.Spec.Budget.Tier)
		left := int64(-1) // held by its tokens, a run of it being unpriced
		if usdCapped(next.trial) {
			left = max(ceiling-chargedMicroUSD(t), 0)
		}
		p.StepUp = nil // an offer made while a run still fitted
		narrateLater(t, narrate.StepUpCapped(p.Name, target, reason, ceiling, left, byRepository))
		return false, nil
	}

	offer := func(why string) (bool, error) {
		p.StepUp = &v1alpha1.StepUpStatus{
			From:            p.Name,
			To:              target,
			Trigger:         reason,
			Mode:            "offered",
			CeilingMicroUSD: ceiling,
		}
		r.noteStage(t, "step_up", stepUpEffect("offered", "left"))
		narrateLater(t, narrate.StepUpOffered(t, p.Name, target, reason, ceiling, why))
		return false, nil
	}
	// A step exists from here on: every path that does not take it offers it, saying why.
	if next.OverConfirmed {
		return offer("capped") // first: /factory retry deeper, which every other offer names, would be refused
	}
	if !stepUpRoleMatches(reason, current(t).Role) {
		return offer("role")
	}
	if p.Source == "treatment" || p.Cohort == "control" {
		return offer("measured") // either arm of the workflow evaluation keeps what triage drew (WF8)
	}
	if p.Source == "label" {
		return offer("pinned")
	}
	if mode == "ask" {
		return offer("ask")
	}
	if t.Spec.Intake != nil && !t.Spec.Intake.StepUpShown {
		return offer("not_shown")
	}
	if t.Spec.Project != nil { // whoever pressed Start agreed to a step within the project's amount (PJ6)
		pr, err := r.project(ctx, t)
		if err != nil {
			return false, err
		}
		share, err := r.share(ctx, t, pr)
		if err != nil {
			return false, err
		}
		if share < ceiling {
			return offer("amount")
		}
	}
	// TestFirst stays: the tester branches from main, which an implementer run has already left.
	su := &v1alpha1.StepUpStatus{
		From:            p.Name,
		FromHash:        p.Hash,
		To:              target,
		Trigger:         reason,
		Mode:            "auto",
		CeilingMicroUSD: ceiling,
	}
	d := profileDecision{Name: target, Hash: cfg.WorkflowHash(target), Source: "escalation", Reason: g, Checks: p.Checks || v.EffectiveChecks(), TestFirst: p.TestFirst,
		Recommended: p.Recommended, Why: p.Why, Offered: len(r.profileChoices(cfg, t)) > 0, StepUp: su}
	// The spec is written before any status change, so a refused write replays the whole step.
	if err := r.applyProfile(ctx, cfg, t, d); err != nil {
		return false, err
	}
	r.stepped(t, d)
	return true, nil
}

// stepUpBy runs t once more under the next workflow on its ladder on a maintainer's explicit
// request (`/factory retry deeper`, API `deeper: true`, or `maku retry --deeper`). It uses the
// task's one step, skips the automatic "ask" guards (pinned, ask mode, unshown plan), and still
// enforces the target ceiling and remaining budget (WR4).
func (r *Reconciler) stepUpBy(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, by string, handledID int64) error {
	p := t.Status.Profile
	target, ceiling, taken := DeeperRetry(cfg, t)
	if !taken {
		if handledID != 0 {
			markHandled(t, handledID)
			if target != "" {
				t.Status.NextTrigger = "" // no run is next (F-4)
				narrateLater(t, narrate.TaskCapHolds(t, handledID))
			}
		}
		return nil
	}
	v, _ := cfg.Workflow(target)
	wasOffered := p.StepUp != nil && p.StepUp.Mode == "offered"
	su := &v1alpha1.StepUpStatus{
		From:            p.Name,
		FromHash:        p.Hash,
		To:              target,
		Trigger:         "manual",
		Mode:            "manual",
		By:              by,
		CeilingMicroUSD: ceiling,
	}
	d := profileDecision{Name: target, Hash: cfg.WorkflowHash(target), Source: "escalation", Reason: "manual", Checks: p.Checks || v.EffectiveChecks(), TestFirst: p.TestFirst,
		Recommended: p.Recommended, Why: p.Why, Offered: len(r.profileChoices(cfg, t)) > 0, StepUp: su}
	if err := r.applyProfile(ctx, cfg, t, d); err != nil {
		return err
	}
	if wasOffered {
		r.noteStage(t, "step_up", stepUpEffect("offered", "taken"))
	}
	if handledID != 0 {
		markHandled(t, handledID)
	}
	r.leaveSplit(ctx, t, SplitDeclined)
	r.unbounce(ctx, t)
	t.Status.Retries++
	t.Status.RetriedBy = v1alpha1.Person(by)
	r.intervention(ctx, cfg, t, "retry")
	p.Resolved = true // only now: a refused step leaves the choice to the next scoper
	startAnyway(t, t.Status.Reason)
	r.stepped(t, d)
	return nil
}

// stepped is the status half of a step whose spec is written: the profile, a fresh review loop, a
// fresh CI-repair allowance (R33) and the queued run, by way of Triaged for a task that never ran.
func (r *Reconciler) stepped(t *v1alpha1.Task, d profileDecision) {
	p := t.Status.Profile
	from := p.Name
	d.restore(p)
	t.Status.ReviewRounds, t.Status.RunsBeforeStep, t.Status.FixRunsBeforeStep = 0, int32(len(t.Status.Runs)), t.Status.FixRuns //nolint:gosec // runs are bounded far below int32
	t.Status.NextTrigger = TriggerEscalation
	r.to(t, retryPhase(t), "")
	trigger := d.Reason
	ceiling := t.Spec.Budget.TaskMicroUSD
	if d.StepUp != nil {
		if d.StepUp.Trigger != "" {
			trigger = d.StepUp.Trigger
		}
		if d.StepUp.CeilingMicroUSD > 0 {
			ceiling = d.StepUp.CeilingMicroUSD
		}
	}
	judged := t.Spec.Loop != nil && t.Spec.Loop.JudgeModel != ""
	narrateLater(t, narrate.ProfileEscalated(from, d.Name, trigger, ceiling, len(t.Status.Runs), t.Status.Usage.CostMicroUSD, scoperDue(t), judged))
}

// lastJudge is the completion judge's newest verdict text across t's newest implementer run and
// the runs it resumed; "" when there is none, or when the room's log could not be read to its end.
func (r *Reconciler) lastJudge(ctx context.Context, t *v1alpha1.Task) (string, error) {
	p, ok, err := r.lastJudgeMessage(ctx, t)
	if err != nil || !ok {
		return "", err
	}
	return p.Text, nil
}

// lastJudgeVerdict is the completion judge's newest verdict word (met, not_yet, impossible) across
// t's newest implementer run and the runs it resumed.
func (r *Reconciler) lastJudgeVerdict(ctx context.Context, t *v1alpha1.Task) (string, error) {
	p, ok, err := r.lastJudgeMessage(ctx, t)
	if err != nil || !ok {
		return "", err
	}
	return p.Verdict, nil
}

func (r *Reconciler) lastJudgeMessage(ctx context.Context, t *v1alpha1.Task) (envelope.MessagePayload, bool, error) {
	said, complete, err := r.judgeMessages(ctx, t)
	if err != nil || !complete || len(said) == 0 {
		return envelope.MessagePayload{}, false, err
	}
	return said[len(said)-1].MessagePayload, true, nil
}

// judgeMessage is one verdict of the completion judge, with the run it judged.
type judgeMessage struct {
	run string
	envelope.MessagePayload
}

// judgeMessages are the completion judge's verdicts, oldest first, across t's newest implementer run and the runs
// it resumed. complete is false when the room's log was not read to its end: a newer verdict may exist.
func (r *Reconciler) judgeMessages(ctx context.Context, t *v1alpha1.Task) (said []judgeMessage, complete bool, err error) {
	i := len(t.Status.Runs) - 1
	for i >= 0 && t.Status.Runs[i].Role != "implementer" {
		i--
	}
	if i < 0 {
		return nil, true, nil
	}
	chain := map[string]bool{t.Status.Runs[i].ID: true}
	for i > 0 && t.Status.Runs[i].Trigger == "resume" {
		i--
		chain[t.Status.Runs[i].ID] = true
	}
	evs, complete, err := r.roomTail(ctx, t.Status.RoomRef, t.Status.Runs[i].StartSeq, func(e envelope.Event) bool {
		return chain[e.RunID] && e.Origin == envelope.OriginClient && e.Actor.Kind == envelope.ActorAgent &&
			e.Actor.ID == "agent:"+e.RunID && e.Type == envelope.Message
	})
	for _, e := range evs {
		var p envelope.MessagePayload
		if json.Unmarshal(e.Payload, &p) == nil && p.Kind == envelope.KindJudgeVerdict {
			said = append(said, judgeMessage{e.RunID, p})
		}
	}
	return said, complete, err
}
