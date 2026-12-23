// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Smana/maku/internal/factory/config"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/summary"
)

// The team engine (§3). Runs are sequential and only the implementer writes (S4): a reviewer
// starts from agent/<taskId> with the pull request as its task (R25) and holds no forge
// write. Its own room_verdict decides the next step; a human steers through GitHub only (R36).
// Every run, a verifier's included, starts in Queued: the caps and the human-driver rule (C4) stay
// in one place.

// roomLogPatience is how long after a review run's end an unreadable room is waited for before the
// task escalates: the verdict is there, and only the room holds it.
const roomLogPatience = 30 * time.Minute

// compiledStagesForTask returns the ordered stages for t from its workflow's compiled stage list,
// adding any stage forced on this task outside the workflow definition (such as plan-first outcome,
// class requires, or legacy template-only tests).
func (r *Reconciler) compiledStagesForTask(cfg *config.Config, t *v1alpha1.Task) []config.StageDef {
	wf := r.workflow(cfg, t)
	list := slices.Clone(cfg.CompiledStages(wf))
	hasRole := func(role string) bool {
		return slices.ContainsFunc(list, func(s config.StageDef) bool { return s.Role == role })
	}
	if len(list) == 0 {
		if scoperDue(t) {
			list = append(list, config.StageDef{Role: "scoper"})
		}
		if r.testerDue(cfg, t) {
			list = append(list, config.StageDef{Role: "tester"})
		}
		list = append(list, config.StageDef{Role: "implementer"})
		if slices.Contains(cfg.Templates[t.Spec.Template].Roles, "reviewer") {
			list = append(list, config.StageDef{Role: "reviewer", MaxRounds: cfg.Templates[t.Spec.Template].MaxReviewRounds})
		}
		return list
	}
	if scoperDue(t) && !hasRole("scoper") {
		list = append([]config.StageDef{{Role: "scoper"}}, list...)
	}
	if r.testerDue(cfg, t) && !hasRole("tester") {
		implIdx := slices.IndexFunc(list, func(s config.StageDef) bool { return s.Role == "implementer" })
		if implIdx < 0 {
			implIdx = 0
		}
		list = slices.Insert(list, implIdx, config.StageDef{Role: "tester"})
	}
	if slices.Contains(cfg.Templates[t.Spec.Template].Roles, "reviewer") && !hasRole("reviewer") {
		implIdx := slices.IndexFunc(list, func(s config.StageDef) bool { return s.Role == "implementer" })
		rev := config.StageDef{Role: "reviewer", MaxRounds: cfg.Templates[t.Spec.Template].MaxReviewRounds}
		if implIdx >= 0 {
			list = slices.Insert(list, implIdx+1, rev)
		} else {
			list = append(list, rev)
		}
	}
	return list
}

// nextVerifier is the next post-implementer read-only stage (built-in reviewer or declared custom
// read role) after role in the compiled stage list, or "" when none follows (WR11).
func (r *Reconciler) nextVerifier(cfg *config.Config, t *v1alpha1.Task, after string) string {
	stages := r.compiledStagesForTask(cfg, t)
	i := slices.IndexFunc(stages, func(s config.StageDef) bool { return s.Role == after })
	if i < 0 {
		return ""
	}
	for _, s := range stages[i+1:] {
		if s.Role == "reviewer" || cfg.IsCustomReadRole(s.Role) {
			return s.Role
		}
	}
	return ""
}

// otherTier is the reviewer's rule (§3): run where the implementer did not.
func otherTier(tier string) string {
	if tier == "frontier" {
		return "standard"
	}
	return "frontier"
}

// verifierSpec: a read-only role starts from the task's branch with the pull request as its task (R25);
// startVerifier adds a reviewer's brief (HR4), which needs the room. A custom role declared under
// cfg.Roles runs with its capability profile's run role (reviewer for read: read-only token) and
// carries its declared name as Persona, along with its model, effort and brief (WR11).
func (r *Reconciler) verifierSpec(cfg *config.Config, t *v1alpha1.Task, role string) runs.Spec {
	s := r.implementerSpec(cfg, t, "")
	s.PRDraft = false
	runRole := role
	customDef, isCustom := cfg.Roles[role]
	if isCustom {
		if capRole, ok := cfg.RoleRunRole(role); ok {
			runRole = capRole
		} else {
			runRole = "reviewer"
		}
	}
	s.Role, s.Persona, s.TaskText, s.TaskURL, s.BaseRef = runRole, role, "", t.Status.PullRequest.URL, "agent/"+t.Name
	s.MaxTokens = runCapTokens(cfg, t, runRole) // #475: a reviewer admitted on a partial remainder is capped at it
	s.MaxMicroUSD = runCapMicroUSD(t, runRole)
	r.withChecks(cfg, &s, t)
	if runRole == "reviewer" { // "on a different tier from the implementer where possible" (§3); R47
		s.Tier = otherTier(t.Spec.Budget.Tier)
		s.Model = cfg.Tiers[s.Tier].Model
		if !isCustom {
			if m := cfg.Templates[t.Spec.Template].ReviewerModel; m != "" {
				s.Model = m
			}
		}
	}
	if isCustom {
		if customDef.Model != "" && (t.Spec.DataClass == "public" || !config.PublicOnly(customDef.Model)) {
			s.Model = customDef.Model
		}
		if customDef.Effort != "" {
			s.Effort = customDef.Effort
		}
		s.TaskText = cfg.RoleBrief(role)
	}
	return s
}

// requestVerifier sends the task back to Queued for a reviewer run.
func (r *Reconciler) requestVerifier(t *v1alpha1.Task, role string) {
	t.Status.NextRole = role
	r.to(t, v1alpha1.PhaseQueued, "")
}

// isReviewOnly reports whether t is a standalone read-only PR review task (phase F4):
// one reviewer run, one verdict comment on the PR, never a write token, push, merge, or second run.
func isReviewOnly(cfg *config.Config, t *v1alpha1.Task) bool {
	return cfg.ReviewsOnly(t.Spec.Template) || t.Spec.Source.Kind == "review" || t.Spec.Outcome == config.OutcomeReview
}

// startReviewOnly starts the single read-only reviewer run for a review outcome task (phase F4).
func (r *Reconciler) startReviewOnly(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) error {
	s := r.implementerSpec(cfg, t, "")
	baseRef := pr.HeadRef
	if baseRef == "" {
		baseRef = "main"
	}
	// The reviewer starts from the pull request's head (BaseRef) on the run's own agent/<task>
	// branch, which implementerSpec set: a person's head (docs/x) is no agent branch, and the
	// AgentRun schema admits agent/* only, the branch an agent may push. The reviewer pushes to none.
	s.Role, s.Persona = "reviewer", "reviewer"
	s.TaskURL = pr.URL
	s.BaseRef = baseRef
	s.MaxTokens = runCapTokens(cfg, t, "reviewer")
	s.MaxMicroUSD = runCapMicroUSD(t, "reviewer")
	r.withChecks(cfg, &s, t)
	s.Tier = otherTier(t.Spec.Budget.Tier)
	if tierCfg, ok := cfg.Tiers[s.Tier]; ok && tierCfg.Model != "" {
		s.Model = tierCfg.Model
	}
	if m := cfg.Templates[t.Spec.Template].ReviewerModel; m != "" {
		s.Model = m
	}
	s.TaskText = ForeignReviewerBrief(t, pr, r.Nonce())
	s.ReviewChecks = reviewChecks(t, nil)
	s.Head = pr.HeadSHA
	if err := r.startRun(ctx, cfg, t, s, "review"); err != nil {
		return err
	}
	t.Status.NextRole = ""
	return nil
}

// startVerifier starts the NextRole run from Queued, past the caps, C4 and lateReviews, on pr as
// queued checked it (open), and records its head: the run's approve counts for that commit only
// (F1). The verifiers of one chain all review one head: when the head moved since the run before,
// the chain starts again from the template's first verifier, so a ready task holds every
// verifier's approve of the same head. When a chain begins the run before is the implementer, whose
// record has no head, and NextRole is the first verifier already.
func (r *Reconciler) startVerifier(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) error {
	role := t.Status.NextRole
	if role == "tester" { // queued before the tester became the test writer: it is the reviewer's turn
		if role = r.nextVerifier(cfg, t, "implementer"); role == "" {
			t.Status.NextRole = ""
			return r.ready(ctx, t)
		}
	}
	if current(t).HeadSHA != pr.HeadSHA {
		role = r.nextVerifier(cfg, t, "implementer")
	}
	s := r.verifierSpec(cfg, t, role)
	if role == "reviewer" { // HR4: the factory's brief rides beside the pull request (task.url)
		sc, err := r.taskScope(ctx, t)
		if err != nil {
			return err
		}
		ls := r.recallFor(ctx, t, "reviewer")
		checks := r.sandboxChecksFor(ctx, cfg, t, pr.HeadSHA)
		implSkills := r.implementerSkillsFor(ctx, t)
		s.TaskText = ReviewerBriefWithSkills(t, r.Nonce(), sc, pr.HeadSHA, ls, checks, implSkills)
		s.ReviewChecks = reviewChecks(t, sc)
		s.Lessons = lessonIDs(ls)
	}
	s.Head = pr.HeadSHA // rides the claim (AnnHead): a replay that records the run knows its head
	if err := r.startRun(ctx, cfg, t, s, "review"); err != nil {
		return err
	}
	t.Status.NextRole = ""
	return nil
}

// ready: the work is done and reviewed; CI and the merge gate decide the rest (§4).
func (r *Reconciler) ready(_ context.Context, t *v1alpha1.Task) error {
	r.to(t, v1alpha1.PhaseAwaitingCI, "")
	return nil
}

// implementerSkillsFor folds the broker's skills_pinned and skill_loaded events for the task's
// implementer runs through D13's summary fold (D15). Fails open to nil if the room log cannot be
// read so a reviewer run is never blocked by skill telemetry.
func (r *Reconciler) implementerSkillsFor(ctx context.Context, t *v1alpha1.Task) []summary.RunSkills {
	if r.Rooms == nil || t.Status.RoomRef == "" {
		return nil
	}
	implRuns := map[string]bool{}
	var minSeq int64
	for _, rec := range t.Status.Runs {
		if rec.Role != "implementer" {
			continue
		}
		if len(implRuns) == 0 || rec.StartSeq < minSeq {
			minSeq = rec.StartSeq
		}
		implRuns[rec.ID] = true
	}
	if len(implRuns) == 0 {
		return nil
	}
	evs, _, err := r.roomTail(ctx, t.Status.RoomRef, minSeq, func(e envelope.Event) bool {
		return e.Type == envelope.Message && e.Origin == envelope.OriginBroker && implRuns[e.RunID]
	})
	if err != nil {
		return nil
	}
	return summary.Fold(evs).RunSkills()
}

// stageMaxRounds returns the round cap for verifier stage role (built-in reviewer or custom read
// role) from the compiled stage list, falling back to the task template for built-in reviewer.
func (r *Reconciler) stageMaxRounds(cfg *config.Config, t *v1alpha1.Task, role string) int32 {
	fallback := ""
	if role == "reviewer" {
		fallback = t.Spec.Template
	}
	return cfg.StageMaxRoundsFor(r.workflow(cfg, t), role, fallback)
}

// roundsUsed is how many review rounds verifier role has used on t: its runs before the current one, since the task
// last stepped up, that asked for changes or gave no verdict. Another role's rounds never count.
func roundsUsed(t *v1alpha1.Task, role string) int32 {
	var n int32
	for i := int(t.Status.RunsBeforeStep); i < len(t.Status.Runs)-1; i++ {
		rec := t.Status.Runs[i]
		if cmp.Or(rec.Persona, rec.Role) == role && (rec.Verdict == "changes" || rec.Verdict == "none") {
			n++
		}
	}
	// A task that stepped up before runsBeforeStep existed: no role used more than all of them did since.
	return min(n, t.Status.ReviewRounds)
}

// roleFindingsText extracts the final message or handoff text from the current custom role run
// when it finished without emitting a room_verdict event.
func (r *Reconciler) roleFindingsText(ctx context.Context, t *v1alpha1.Task) string {
	if r.Rooms == nil {
		return ""
	}
	cur := current(t)
	evs, _, err := r.roomTail(ctx, t.Status.RoomRef, cur.StartSeq, func(e envelope.Event) bool {
		return e.RunID == cur.ID && (e.Type == envelope.Message || e.Type == envelope.Handoff)
	})
	if err != nil {
		return ""
	}
	var text string
	for _, e := range evs {
		switch e.Type {
		case envelope.Message:
			var p envelope.MessagePayload
			if json.Unmarshal(e.Payload, &p) == nil && strings.TrimSpace(p.Text) != "" {
				if p.Kind == envelope.KindProgress || p.Kind == envelope.KindReviewVerdict || p.Kind == envelope.KindChat {
					text = p.Text
				}
			}
		case envelope.Handoff:
			var p envelope.HandoffPayload
			if json.Unmarshal(e.Payload, &p) == nil && strings.TrimSpace(p.Summary) != "" {
				text = p.Summary
			}
		}
	}
	return text
}

// reviewing waits for the reviewer or custom read-role run to end, then acts on its verdict:
// built-in reviewer approve of an unmoved head advances to the next verifier or ready, and changes
// send the task back to Queued until rounds run out. A custom read role posts its findings as a PR
// comment, never writes Task.status.verdict (which the merge gate reads from built-in reviewer
// only), and sends changes back to the implementer only when its stage declares maxRounds > 0.
func (r *Reconciler) reviewing(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	run, found, err := r.observe(ctx, t)
	if err != nil {
		return err
	}
	if !found {
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, r.lostReason(ctx, t))
	}
	if ended, err := r.boundPending(ctx, cfg, t, run); err != nil || ended {
		return err
	}
	if !runs.Terminal(run.Phase) {
		if s, err := r.stuck(ctx, t, run); err != nil || s {
			if err != nil {
				return err
			}
			return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, "stuck")
		}
		return nil
	}
	reason := r.finished(ctx, t, run)
	if reason == "" {
		return nil
	}
	cur := current(t)
	cur.Reason = reason
	if envelope.ModelUnavailable(reason) { // D19, #943: the reviewer's provider refusal holds the task as the implementer's does
		return r.holdForModel(ctx, cfg, t, reason)
	}
	clearModelHold(t)
	stageRole := cmp.Or(cur.Persona, cur.Role)
	isCustom := stageRole != "reviewer"
	maxR := r.stageMaxRounds(cfg, t, stageRole)
	r.interventions(ctx, cfg, t)
	v, why, err := r.verdict(ctx, t)
	if err != nil {
		return r.roomUnreadable(ctx, cfg, t, err)
	}
	if isReviewOnly(cfg, t) {
		if why != "" {
			cur.Verdict, t.Status.Verdict = "none", "none"
			return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, "no_verdict")
		}
		cur.Verdict, t.Status.Verdict = v.Verdict, v.Verdict
		r.releaseUnheld(ctx, t)
		r.to(t, v1alpha1.PhaseDone, ReasonReviewPosted)
		if t.Status.PullRequest != nil && t.Status.PullRequest.Number > 0 {
			narrateOn(t, t.Status.PullRequest.Number, narrate.ReviewPosted(t, v, cfg.RoomsURL))
		}
		r.outcome(ctx, cfg, t)
		return nil
	}
	if why != "" {
		switch {
		case r.resumable(cfg, t, run):
			r.resume(ctx, cfg, t, run)
			return nil
		case infraLost(run) && !runFitsForCfg(cfg, t, run.Role) && cfg.Budgets.EnforceTask:
			// As a lost implementer: noVerdict would narrate a review run that queued() then refuses.
			return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, "resume_budget")
		}
		if isCustom && maxR == 0 {
			cur.Verdict = "none"
			if text := r.roleFindingsText(ctx, t); strings.TrimSpace(text) != "" {
				if t.Status.PullRequest != nil {
					narrateOn(t, t.Status.PullRequest.Number, narrate.RoleFindings(t, stageRole, cur.ID, "comment", text))
				}
				r.noteStage(t, stageRole, "findings_posted")
			} else {
				r.noteStage(t, stageRole, "no_verdict")
			}
			if next := r.nextVerifier(cfg, t, stageRole); next != "" {
				r.requestVerifier(t, next)
				return nil
			}
			return r.ready(ctx, t)
		}
		return r.noVerdict(ctx, cfg, t, why)
	}
	if isCustom && strings.TrimSpace(v.Text) != "" && t.Status.PullRequest != nil {
		narrateOn(t, t.Status.PullRequest.Number, narrate.RoleFindings(t, stageRole, cur.ID, v.Verdict, v.Text))
	}
	if v.Verdict == "approve" {
		// A pull request merged or closed meanwhile ends the task through ready's AwaitingCI, or
		// the next Queued's lateReviews.
		pr, err := r.readPR(ctx, t)
		if err != nil {
			return err
		}
		// Never approve a moved head: the verdict names the commit the run was given, which is
		// still the pull request's head. An adopted run's head is "", which no commit matches. A
		// commit whose first 12 digits are the head's is the head: an agent that guessed the rest of
		// a short sha costs no second review run (paired trial 2026-11-26).
		if pr.HeadSHA != cur.HeadSHA || !envelope.VerdictOf(cur.HeadSHA, v.Commit) {
			if isCustom && maxR == 0 {
				cur.Verdict = "none"
				r.noteStage(t, stageRole, "verdict_stale")
				if next := r.nextVerifier(cfg, t, stageRole); next != "" {
					r.requestVerifier(t, next)
					return nil
				}
				return r.ready(ctx, t)
			}
			return r.noVerdict(ctx, cfg, t, "verdict_stale")
		}
		cur.Verdict = v.Verdict
		if !isCustom {
			t.Status.Verdict = v.Verdict
			r.noteReviewStage(t, false)
			r.noteResult(t, "review", ResultPassed, cur.ID, cur.HeadSHA)
			r.recordReady(ctx, t, &pr)
		} else {
			r.noteStage(t, stageRole, "approve")
		}
		if next := r.nextVerifier(cfg, t, stageRole); next != "" {
			r.requestVerifier(t, next)
			return nil
		}
		return r.ready(ctx, t)
	}
	// A maintainer may approve the head while the reviewer asks for changes: bind it now, so the
	// revision's head is judged by the reuse rules rather than read stale.
	r.bindReviewedHead(ctx, cfg, t)
	cur.Verdict = v.Verdict
	if isCustom {
		r.noteStage(t, stageRole, v.Verdict)
		if maxR == 0 {
			if next := r.nextVerifier(cfg, t, stageRole); next != "" {
				r.requestVerifier(t, next)
				return nil
			}
			return r.ready(ctx, t)
		}
		if roundsUsed(t, stageRole) >= maxR {
			return r.roundsExhausted(ctx, cfg, t, v)
		}
		t.Status.ReviewRounds++
		t.Status.NextTrigger = "review"
		r.to(t, v1alpha1.PhaseQueued, "")
		return nil
	}
	t.Status.Verdict = v.Verdict
	r.noteReviewStage(t, false)
	r.noteResult(t, "review", ResultFailed, cur.ID, cur.HeadSHA)
	if roundsUsed(t, stageRole) >= maxR {
		return r.roundsExhausted(ctx, cfg, t, v)
	}
	t.Status.ReviewRounds++
	t.Status.NextTrigger = "review"
	r.to(t, v1alpha1.PhaseQueued, "")
	return nil
}

// roomUnreadable: the run ended and its verdict is in a room the factory cannot read. The task
// says so while it retries; a room the broker has no log for escalates at once, and any other
// failure roomLogPatience after the run's end. Never an approve.
func (r *Reconciler) roomUnreadable(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, err error) error {
	if errors.Is(err, rooms.ErrNoRoom) || r.Now().Sub(current(t).Finished.Time) >= roomLogPatience {
		r.log().Warn("review verdict unreadable", "task.id", t.Name, "run.id", current(t).ID, "err", err)
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, "room_log_unreadable")
	}
	t.Status.Reason = "waiting_room_log"
	return err
}

// verdict is the current run's own verdict, read from the room after the run's start and before its
// first end (F3, M6). why names what made it none: a log too long to read to its end gives none,
// since an older verdict must never pass for the newest (F2).
func (r *Reconciler) verdict(ctx context.Context, t *v1alpha1.Task) (rooms.Verdict, string, error) {
	cur := current(t)
	evs, complete, err := r.roomTail(ctx, t.Status.RoomRef, cur.StartSeq, func(e envelope.Event) bool { return e.RunID == cur.ID })
	if err != nil {
		return rooms.Verdict{}, "", err
	}
	if !complete {
		return rooms.Verdict{}, "room_log_too_long", nil
	}
	if end, ok := rooms.FirstRunEnd(evs, cur.ID); ok {
		evs = slices.DeleteFunc(evs, func(e envelope.Event) bool { return e.Seq > end.Seq })
	}
	v, ok := rooms.LastVerdict(evs, cur.ID)
	if !ok {
		return rooms.Verdict{}, "verdict_missing", nil
	}
	return v, "", nil
}

// noVerdict fails closed: a review run that ended without a verdict the factory can act on is never
// an approve. A new run of the same role is queued while that role has review rounds left; then the task
// escalates.
func (r *Reconciler) noVerdict(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, why string) error {
	cur := current(t)
	stageRole := cmp.Or(cur.Persona, cur.Role)
	isCustom := stageRole != "reviewer"
	cur.Verdict = "none"
	if !isCustom {
		t.Status.Verdict = "none"
		r.noteReviewStage(t, false)
		r.noteResult(t, "review", ResultFailed, cur.ID, cur.HeadSHA)
	} else {
		r.noteStage(t, stageRole, "no_verdict")
	}
	if roundsUsed(t, stageRole) >= r.stageMaxRounds(cfg, t, stageRole) {
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, "no_verdict")
	}
	t.Status.ReviewRounds++
	// Past an enforced cap queued() escalates budget-task, after lateReviews (#30): never narrate a
	// review run it refuses.
	if runFitsForCfg(cfg, t, cur.Role) || !cfg.Budgets.EnforceTask {
		narrateLater(t, narrate.NoVerdict(t, cur.ID, why))
	}
	r.requestVerifier(t, stageRole)
	return nil
}

// roundsExhausted escalates a task out of review rounds unless it steps; only an escalation narrates the verdict.
func (r *Reconciler) roundsExhausted(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, v rooms.Verdict) error {
	const reason = "review_rounds_exhausted"
	if stepped, err := r.stepUp(ctx, cfg, t, reason); stepped || err != nil {
		return err
	}
	cur := current(t)
	role := cmp.Or(cur.Persona, cur.Role)
	narrateOn(t, t.Status.PullRequest.Number, narrate.RoundsExhausted(t, v, role, roundsUsed(t, role)))
	r.ended(ctx, cfg, t, v1alpha1.PhaseEscalated, reason)
	return nil
}
