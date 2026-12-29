// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	roomv1 "github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/intake"
	"github.com/Smana/maku/internal/factory/ledger"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/repofiles"
	"github.com/Smana/maku/internal/factory/rooms"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/factory/taskid"
	"github.com/Smana/maku/internal/factory/tracing"
	"github.com/Smana/maku/internal/factory/triage"
	"github.com/Smana/maku/internal/hardening"
	"github.com/Smana/maku/internal/runwatch"
)

// runEndGrace is how long a finished run waits for the room's end reason before falling back to
// the AgentRun's phase: SP2 knows why a run ended, the AgentRun only says Failed.
const runEndGrace = time.Minute

// slotFree: the active-task and concurrent-run caps (§6.2), and never while a human drives (C4).
func (r *Reconciler) slotFree(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, string, error) {
	active, err := r.countTasks(ctx, func(o *v1alpha1.Task) bool {
		return o.Name != t.Name && o.Spec.Source.Kind != "adopt" && v1alpha1.ActivePhase(o.Status.Phase)
	})
	if err != nil {
		return false, "", err
	}
	if active >= cfg.Caps.ActiveTasks {
		return false, "waiting_active_tasks", nil
	}
	// A live class may auto-merge its PR, so human review WIP is not its bottleneck; the shadow
	// and unclassified work is exactly what lands on the review queue.
	if len(t.Status.Runs) == 0 && !r.repo(cfg, t).Classes[t.Spec.PredictedClass].Live {
		wip, err := r.countTasks(ctx, func(o *v1alpha1.Task) bool {
			return o.Spec.Source.Kind != "adopt" && o.Status.Phase == v1alpha1.PhaseAwaitingHuman
		})
		if err != nil {
			return false, "", err
		}
		if wip >= cfg.Caps.AwaitingHumanWIP {
			return false, "waiting_review_wip", nil // back-pressure on the reviewers (§6.2)
		}
		if t.Spec.Source.Kind == v1alpha1.SourceKindRoutine {
			upkeepWIP, err := r.countTasks(ctx, func(o *v1alpha1.Task) bool {
				return o.Spec.Source.Kind == v1alpha1.SourceKindRoutine && o.Status.Phase == v1alpha1.PhaseAwaitingHuman
			})
			if err != nil {
				return false, "", err
			}
			if upkeepWIP >= cfg.Caps.UpkeepWIP() {
				return false, "waiting_upkeep_review_wip", nil
			}
		}
	}
	all, err := r.Runs.List(ctx)
	if err != nil {
		return false, "", err
	}
	live := 0
	for _, x := range all {
		if runs.Terminal(x.Phase) {
			continue
		}
		if x.Principal == runs.PrincipalFactory {
			live++
		}
		// One live run per room (C3: a room's runs share its branch). The task's own was recorded
		// before this; anyone else's, a run a human started in the room, is waited for.
		if x.RoomRef == t.Status.RoomRef && x.TaskID != t.Name {
			return false, "waiting_room_busy", nil
		}
	}
	if live >= cfg.Caps.ConcurrentRuns {
		return false, "waiting_run_slot", nil
	}
	if t.Spec.Source.Kind == v1alpha1.SourceKindRoutine {
		waiting, err := r.humanWaiting(ctx, t)
		if err != nil {
			return false, "", err
		}
		if waiting {
			return false, "waiting_human_priority", nil
		}
	}
	// CD22: a revision goes first. preferRevisions waits only for a task whose next run continues it and
	// which a *slot* holds: a neighbour stopped by any other cap is not waiting for the slot, and priority
	// never overrides a limit. A first run waits one slot-time; nothing is reserved.
	if cfg.Caps.PreferRevisions && len(t.Status.Runs) == 0 {
		waiting, err := r.revisionWaiting(ctx, t)
		if err != nil {
			return false, "", err
		}
		if waiting {
			record(ctx, func(ctx context.Context) { r.Metrics.RevisionDeferred(ctx) })
			return false, "waiting_revision_first", nil
		}
	}
	var room roomv1.Room
	if err := r.Client.Get(ctx, types.NamespacedName{Namespace: r.Namespace, Name: t.Status.RoomRef}, &room); err != nil {
		return false, "", err
	}
	if rooms.HumanDriver(&room) {
		return false, "waiting_human_driver", nil
	}
	return true, "", nil
}

// revisionWaiting is CD22's condition: whether another task of the factory is queued for a slot to
// run a run that continues it. Only waiting_run_slot counts: a task a cap holds waits for that cap,
// so yielding to it would starve the first runs while the backlog is already bounded.
func (r *Reconciler) revisionWaiting(ctx context.Context, t *v1alpha1.Task) (bool, error) {
	queued, err := r.countTasks(ctx, func(o *v1alpha1.Task) bool {
		return o.Name != t.Name && o.Status.Phase == v1alpha1.PhaseQueued && len(o.Status.Runs) > 0 &&
			o.Status.Reason == "waiting_run_slot"
	})
	return queued > 0, err
}

// humanWaiting reports whether any non-routine, non-schedule, non-adopt task is queued for a run slot.
func (r *Reconciler) humanWaiting(ctx context.Context, t *v1alpha1.Task) (bool, error) {
	queued, err := r.countTasks(ctx, func(o *v1alpha1.Task) bool {
		return o.Name != t.Name &&
			o.Spec.Source.Kind != v1alpha1.SourceKindRoutine &&
			o.Spec.Source.Kind != "schedule" &&
			o.Spec.Source.Kind != "adopt" &&
			o.Status.Phase == v1alpha1.PhaseQueued &&
			o.Status.Reason == "waiting_run_slot"
	})
	return queued > 0, err
}

func routineName(t *v1alpha1.Task) string {
	if t.Spec.Routine != nil && t.Spec.Routine.Name != "" {
		return t.Spec.Routine.Name
	}
	return t.Spec.Source.Ref
}

// runID is the deterministic id of a task's nth run (R48): the claim a replay recomputes, so a
// lost status write finds the run it created instead of minting another. A C2 id, like a Task
// name, so the claim's name is always <runs.namePrefix><id>.
func runID(task string, n int) string { return taskid.Run(task, n) }

// waitSinceEnded is the end of the task's most recent run, or nil while that run is still going:
// the wait a new launch would answer (CP1). Only the latest run governs.
func waitSinceEnded(t *v1alpha1.Task) *metav1.Time {
	if len(t.Status.Runs) == 0 {
		return nil
	}
	return t.Status.Runs[len(t.Status.Runs)-1].Finished
}

// runWait records the wait this launch answers (CP1): from the most recent run's end to the new
// run's start, by the new run's role. A first run, or one launched while its predecessor is still
// running, records nothing.
func (r *Reconciler) runWait(ctx context.Context, t *v1alpha1.Task, role string, started time.Time) {
	if ended := waitSinceEnded(t); ended != nil {
		record(ctx, func(ctx context.Context) { r.Metrics.RunWait(ctx, role, started.Sub(ended.Time)) })
	}
}

// recordExisting records a claim the task's status does not know (R48): the run was created and
// the write that recorded it was lost, so the replay found the claim by its deterministic id.
// The claim is the record — its own role, start seq, head and tokens, whatever its phase — never
// the replay's spec, which may hold a newer brief or a later room seq.
func (r *Reconciler) recordExisting(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, x runs.Run) error {
	if x.TaskID != t.Name {
		return fmt.Errorf("record run %s of task %s: the id belongs to task %q", x.ID, t.Name, x.TaskID)
	}
	// A verifier's trigger is always "review", and the lost write is what cleared NextRole; an
	// implementer's survives in NextTrigger, which the same write would have cleared.
	trigger := nextTrigger(t)
	if x.Role == "reviewer" {
		trigger = "review"
	}
	started := metav1.NewTime(r.Now())
	if !x.Created.IsZero() {
		started = metav1.NewTime(x.Created) // when the claim really was created, not the replay
	}
	r.runWait(ctx, t, x.Role, started.Time)
	t.Status.Runs = append(t.Status.Runs, v1alpha1.RunRecord{ID: x.ID, Role: x.Role, Persona: cmp.Or(x.Persona, personaOf(t, v1alpha1.RunRecord{Role: x.Role})), Trigger: trigger,
		Round: t.Status.ReviewRounds, Phase: x.Phase, Tokens: x.Tokens, StartSeq: x.StartSeq, HeadSHA: x.Head,
		Started: &started, ChargedTo: x.ChargedTo, Provenance: v1alpha1.RunProvenance{ModelSource: r.modelSourceOf(cfg, t, x), Harness: x.Harness, Screenshots: x.Screenshots > 0},
		Audited: x.Canary != "" && r.auditsRun(cfg, t, x.Role)}) // the claim says whether it started under audit
	clearResult(t)
	if overlapPending(t) && x.Role == "triager" {
		t.Status.Overlap.ScoperRun = x.ID
	}
	t.Status.NextTrigger, t.Status.NextRole = "", ""
	r.to(t, phaseFor(x.Role), "adopted")
	return nil
}

func phaseFor(role string) string {
	if role == "reviewer" {
		return v1alpha1.PhaseReviewing
	}
	return v1alpha1.PhaseImplementing
}

// sourceURL is the issue a task narrates on, the harness footer's Agent-Task (ruling SF).
func sourceURL(t *v1alpha1.Task) string {
	if t.Spec.Issue == 0 {
		return ""
	}
	return fmt.Sprintf("https://github.com/%s/issues/%d", t.Spec.Repository, t.Spec.Issue)
}

// implementerSpec: every run of a task writes agent/<taskId> (C3); baseRef main, because the
// harness resumes origin/<branch> when an earlier run pushed it (SP1 R7).
func (r *Reconciler) implementerSpec(cfg *config.Config, t *v1alpha1.Task, text string) runs.Spec {
	s := runs.Spec{TaskID: t.Name, Role: "implementer", Persona: "implementer", Repository: t.Spec.Repository, BaseRef: "main",
		Branch: "agent/" + t.Name, TaskText: text, Principal: runs.PrincipalFactory, DataClass: t.Spec.DataClass,
		Model: t.Spec.Budget.Model, RoomRef: t.Status.RoomRef, SourceURL: sourceURL(t),
		MaxTokens: t.Spec.Budget.RunTokens, MaxMinutes: t.Spec.Budget.RunMinutes, Traceparent: traceparent(t), Tier: t.Spec.Budget.Tier,
		CoordinationArtifacts: t.Spec.CoordinationArtifacts}
	if t.Spec.Source.Kind == v1alpha1.SourceKindRoutine && t.Spec.Routine != nil {
		s.PRDraft = t.Spec.Routine.Mode == config.RoutineModeDraft
		s.Routine = t.Spec.Routine.Name
		s.RoutinePromptSHA = short12(t.Spec.Routine.PromptSHA)
	}
	if tag := t.Status.LatestSnapshotTag; tag != nil && tag.Tag != "" {
		if atespace, ok := r.Kind.AtespaceFor(t.Spec.DataClass); ok && tag.Atespace == atespace {
			s.SourceTag = tag.Tag
		}
	}
	r.withChecks(cfg, &s, t)
	return s
}

// recordSnapshotTag stores a clean implementer run's Substrate VOLUMES Snapshot Tag on the Task
// for hot PR revision reuse, releasing any older Tag held by the Task so at most one Tag is
// retained per active Task.
func (r *Reconciler) recordSnapshotTag(ctx context.Context, t *v1alpha1.Task, run runs.Run) {
	if run.Role != "implementer" || run.Phase != "Succeeded" || run.SnapshotTag == "" {
		return
	}
	if prev := t.Status.LatestSnapshotTag; prev != nil {
		if prev.RunID == run.ID && prev.Tag == run.SnapshotTag && prev.Atespace == run.Atespace {
			return
		}
		if prev.RunID != "" && prev.RunID != run.ID {
			r.releaseSnapshotTag(ctx, t, prev)
		}
	}
	t.Status.LatestSnapshotTag = &v1alpha1.SnapshotTagRef{
		Tag:       run.SnapshotTag,
		Atespace:  run.Atespace,
		RunID:     run.ID,
		CreatedAt: metav1.NewTime(r.Now()),
	}
}

// clearSnapshotTag patches runwatch.ReleaseTagAnnotation on the Task's latest retained implementer
// run (if any) and clears TaskStatus.LatestSnapshotTag. Called on every transition to a terminal
// phase.
func (r *Reconciler) clearSnapshotTag(ctx context.Context, t *v1alpha1.Task) {
	if t.Status.LatestSnapshotTag == nil {
		return
	}
	r.releaseSnapshotTag(ctx, t, t.Status.LatestSnapshotTag)
	t.Status.LatestSnapshotTag = nil
}

func (r *Reconciler) releaseSnapshotTag(ctx context.Context, t *v1alpha1.Task, ref *v1alpha1.SnapshotTagRef) {
	if ref == nil || ref.RunID == "" || r.Runs == nil {
		return
	}
	if err := r.Runs.Annotate(ctx, ref.RunID, map[string]string{runwatch.ReleaseTagAnnotation: "true"}); err != nil && !apierrors.IsNotFound(err) {
		r.log().Warn("snapshot tag release annotation failed; TagGC will sweep it",
			"task.id", t.Name, "run.id", ref.RunID, "tag", ref.Tag, "err", err)
	}
}

func short12(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// withRuntime gives an implementer, tester or reviewer run its repository's image and size
// (developer review gap 2); any other run is the harness image, small.
func (r *Reconciler) withRuntime(cfg *config.Config, s *runs.Spec, t *v1alpha1.Task) {
	if s.Role != "implementer" && s.Role != "reviewer" && s.Role != "tester" {
		return
	}
	rt := r.repo(cfg, t).Runtime
	s.Image, s.Size = rt.Image, rt.Size
	s.Services = nil
	for _, v := range rt.Services {
		s.Services = append(s.Services, string(v))
	}
}

// withChecks switches the repository's checks on for a public implementer or tester run of a
// workflow that has them (v3 feature 3, RC8, WF7): spec.loop.checks and the repository's
// checks.egress. Reviewer runs and any other run, an internal one included, carry neither.
func (r *Reconciler) withChecks(cfg *config.Config, s *runs.Spec, t *v1alpha1.Task) {
	r.withRuntime(cfg, s, t)
	if !r.runsChecks(cfg, t) || (s.Role != "implementer" && s.Role != "tester") {
		s.Checks, s.ChecksCommit, s.EgressProfiles = false, "", nil
		return
	}
	rc := r.repo(cfg, t)
	egress := rc.Checks.Egress
	if t.Spec.Source.Kind == v1alpha1.SourceKindRoutine {
		if rr, ok := rc.ResolvedRoutines[routineName(t)]; ok && len(rr.Egress) > 0 {
			egress = rr.Egress
		}
	}
	s.Checks, s.EgressProfiles = true, slices.Clone(egress)
	if r.ConfigFiles != nil {
		s.ChecksCommit = r.ConfigFiles.LastValidChecksCommit(t.Spec.Repository)
	}
}

// runsChecks: t's implementer and tester runs run the repository's checks: its workflow did not turn
// them off, it is public, and it declares some on its default branch (better defaults B4).
func (r *Reconciler) runsChecks(cfg *config.Config, t *v1alpha1.Task) bool {
	_, declared := r.ConfigFiles.LastValid(t.Spec.Repository, repofiles.ChecksPath)
	return declared && r.checksOn(cfg, t) && t.Spec.DataClass == "public"
}

// checksOn: a decision frozen at triage survives later config changes; a task without one (a split
// part, a RunLore task) reads its repository's default workflow's, live (WF7).
func (r *Reconciler) checksOn(cfg *config.Config, t *v1alpha1.Task) bool {
	if t.Status.Profile != nil {
		return t.Status.Profile.Checks
	}
	w, _ := cfg.Workflow(r.repo(cfg, t).DefaultWorkflow())
	return w.EffectiveChecks()
}

// reserveFactoryDay is §6.2's "SP3 at admission" for the factory's own principal (R34), admitted
// as the API admits (#78): the run about to start is reserved in the day's ledger under its
// deterministic id before its claim exists, so runs started on one reading cannot overshoot the
// day, and a replay re-reserves the same entry, never a second. The meter drops it when the run
// ends. No room: the factory's room exclusion is slotFree's, on the claims, and a reservation
// that names the room would hold the task's next run until the meter's next tick.
//
// With per-person caps on, the same entry also charges the person who caused the run (D2, D3); a
// linked human's chat task charges that human and, as its third key, the chat principal whose
// aggregate day is the outer breaker (chat v5 §2.4).
func (r *Reconciler) reserveFactoryDay(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, limit int64) (string, error) {
	if r.Ledger == nil {
		return "", errors.New("the daily cap needs the ledger client")
	}
	person, sponsor := r.person(cfg, t), r.sponsor(cfg, t)
	// F4, ledger ruling I1: a sponsored principal's day is a bound, not a shadow, whatever
	// budgets.enforcePrincipal says, and whatever the fleet's own day.
	// Upkeep routines charged to system:upkeep are likewise always enforced against upkeepDailyUSD.
	enforce := cfg.Budgets.EnforcePrincipal || r.sponsored(cfg, t) || person == config.PrincipalUpkeep
	var sponsorLimit int64
	if sponsor != "" {
		sponsorLimit = cfg.Budgets.DailyMicroUSD(sponsor) // the principal's dailyUSD (F4)
	}
	return ledger.ReserveSponsored(ctx, r.Ledger, r.Namespace, r.Now(), runID(t.Name, len(t.Status.Runs)),
		ledger.Reservation{Principal: runs.PrincipalFactory, Person: person, Sponsor: sponsor, MaxMicroUSD: runMicroUSD(t.Spec.Budget)}, limit,
		cfg.Budgets.DailyMicroUSD(person), sponsorLimit, enforce)
}

// sponsored is whether the task's runs are charged to a declared sponsored principal, as their
// person or, for a linked human's chat task, as their sponsor.
func (r *Reconciler) sponsored(cfg *config.Config, t *v1alpha1.Task) bool {
	if s := r.sponsor(cfg, t); s != "" && cfg.PrincipalBy(s) != nil {
		return true
	}
	return cfg.PrincipalBy(r.person(cfg, t)) != nil
}

// sponsor is the third key the task's runs are charged to (chat v5 §2.4): the chat principal of a
// linked human's api task while per-person caps are on, else "".
func (r *Reconciler) sponsor(cfg *config.Config, t *v1alpha1.Task) string {
	return runs.TaskSponsor(t, cfg.Budgets.PerPerson.Enabled)
}

// runMicroUSD is what one run of the task may spend, as the day ledger reserves it: its USD run
// cap, or its token cap at the reference rate for a tier capped in tokens (TC7).
func runMicroUSD(b v1alpha1.Budget) int64 {
	if b.RunMicroUSD > 0 {
		return b.RunMicroUSD
	}
	return config.RefMicroUSD(b.RunTokens)
}

// person is the key the task's runs are charged to beside the fleet: a linked human's chat task's
// human while per-person caps are on (chat v5 §2.4), else an api task's principal always (R7),
// system:upkeep for routine tasks unless per-person caps charge a GitHub payer (Q15),
// otherwise the person while per-person caps are on.
func (r *Reconciler) person(cfg *config.Config, t *v1alpha1.Task) string {
	if r.sponsor(cfg, t) != "" && t.Status.RetriedBy == "" {
		return t.Spec.Source.Sponsor
	}
	if p := t.Sponsored(); p != "" && t.Status.RetriedBy == "" {
		return p
	}
	if t.Spec.Source.Kind == v1alpha1.SourceKindRoutine {
		if cfg.Budgets.PerPerson.Enabled {
			if p := t.Payer(); p != "" {
				return p
			}
		}
		return config.PrincipalUpkeep
	}
	if !cfg.Budgets.PerPerson.Enabled {
		return ""
	}
	return t.Payer()
}

// traceparent is the task span's W3C header for its runs (R46); empty when tracing is off.
func traceparent(t *v1alpha1.Task) string {
	if t.Status.Trace == nil {
		return ""
	}
	return tracing.Traceparent(t.Status.Trace.TraceID, t.Status.Trace.SpanID)
}

// harnessFor returns the frozen harness for t's runs. Integration-only (no-model) runs are forced
// to OpenHands; otherwise the task's frozen ProfileStatus.Harness applies (empty for legacy tasks).
func harnessFor(t *v1alpha1.Task, s runs.Spec) string {
	if t.Spec.Kind == "integration" || s.CoordinationManifest != "" {
		return config.HarnessOpenHands
	}
	if p := t.Status.Profile; p != nil && p.Harness != "" {
		return p.Harness
	}
	return ""
}

// stampScreenshots gives an implementer or tester run the task's browser opt-in, frozen at triage
// (v5 Q16); an integration task's runs, every other role and a task triaged before the field get
// none.
func stampScreenshots(t *v1alpha1.Task, s *runs.Spec) {
	s.Screenshots = 0
	if p := t.Status.Profile; p != nil && t.Spec.Kind != "integration" {
		if n, ok := p.Screenshots.For(s.Role); ok {
			s.Screenshots = n
		}
	}
}

func (r *Reconciler) startRun(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, s runs.Spec, trigger string) error {
	// The room's lastSeq before the run: its handoff, verdict and end are read after it, never
	// from the start of a long room (EventsSince stops at 10,000 events). It rides the claim
	// (AnnStartSeq), so a replay that finds the claim records the seq the run was given.
	last, err := r.Rooms.LastSeq(ctx, t.Status.RoomRef)
	if err != nil {
		return err
	}
	s.RunID, s.StartSeq, s.ChargedTo, s.ChargedSponsor = runID(t.Name, len(t.Status.Runs)), last, r.person(cfg, t), r.sponsor(cfg, t)
	if p := t.Status.Profile; p != nil { // the meter labels the run's cost with them (R34)
		s.Cohort, s.Profile = p.Cohort, p.Name
	}
	if t.Spec.MaxMicroUSD > 0 && s.MaxMicroUSD == 0 { // F4, C-1: the meter holds an api task's run to its own cap, not the tier's
		s.MaxMicroUSD = runMicroUSD(t.Spec.Budget)
	}
	if s.MaxMicroUSD == 0 { // D12: every priced run carries its binding cap, for the pod
		s.MaxMicroUSD = runCapMicroUSD(t, s.Role)
	}
	// The loop policy closes implementer runs only (L2); every one of them, revisions and CI fixes
	// included, carries the task's policy, read at triage.
	if l := t.Spec.Loop; l != nil && s.Role == "implementer" {
		s.Loop = &runs.Loop{StallSteps: l.StallSteps, Continuations: l.Continuations, JudgeModel: l.JudgeModel}
	}
	// Search rides every implementer claim of a task triaged with it (v3 feature 5, ST9), the loop's
	// keys only when its loop is on.
	s.Search = t.Spec.Search && s.Role == "implementer"
	// A skill request's implementer writes .agents/skills/, so its checkout keeps it (D35), as does a
	// custom write verifier's, which runs as an implementer with write access already; every other
	// claim leaves it out (D29).
	s.SkillsCheckout = t.Spec.SkillRequest != nil && s.Role == "implementer"
	// Only implementer runs seed from the Task's latest VOLUMES Snapshot Tag; other roles that
	// derive their base spec from implementerSpec (scoper, tester, reviewer, triager) never do.
	if s.Role != "implementer" {
		s.SourceTag = ""
	}
	source := r.pinModel(cfg, t, &s)
	wf := r.workflow(cfg, t)
	if eff := cfg.EffortFor(wf, cmp.Or(s.Persona, s.Role)); eff != "" {
		s.Effort = eff
	} else if s.Effort == "" {
		s.Effort = cfg.EffortFor(wf, s.Role)
	}
	s.Harness = harnessFor(t, s)
	if chosen := s.Harness; cfg.HarnessCannot(chosen, s.DataClass, s.Model) {
		// Whichever choice made it that harness, the whole task moves, recorded and said once.
		s.Harness = cfg.HarnessInstead(s.DataClass, s.Model)
		if p := t.Status.Profile; p != nil {
			p.Harness, p.HarnessSource = s.Harness, triage.HarnessSourceModel
		}
		narrateLater(t, narrate.HarnessForModel(chosen, s.Harness, s.Model))
	}
	stampScreenshots(t, &s)
	r.attachRequestImages(ctx, t, &s) // v5 Q16 B3: screenshots runs of an issue task only
	r.plantCanary(cfg, t, &s)         // hardening audit or enforce only (HR7)
	r.markSafeOutputs(cfg, t, &s)     // the repository's enforceOutputs only (HR14)
	r.markForgeAPI(cfg, t, &s)        // mode enforce only (HR36)
	r.pinSkills(ctx, t, &s)           // skills for task runs: read on the default branch, stored on the broker
	err = r.Runs.Create(ctx, s)
	unbriefed := false
	if refusedSchema(err) && s.Role == "reviewer" && s.TaskText != "" && s.TaskURL != "" {
		// HR4: a schema that predates it (the host's XRD, or an AgentRun CRD not upgraded) refuses
		// text beside url. Degrade to today's reviewer, the URL alone, rather than block the task.
		r.log().Warn("the AgentRun schema refuses the reviewer's brief beside its pull request; the reviewer runs without it",
			"task.id", t.Name, "run.id", s.RunID, "err", err)
		s.TaskText, unbriefed = "", true
		err = r.Runs.Create(ctx, s)
	}
	if err != nil {
		// The deterministic id already has a claim: the run was created and its record lost
		// (R48). Recorded, never re-created.
		if !apierrors.IsAlreadyExists(err) {
			// The cluster refused the claim's shape: retrying cannot help, so hand the task to a
			// maintainer instead of backing off forever. Only a refusal of spec.loop (checks and
			// search included: Strict validation, the host's XRD lacks it) is loop_unsupported; any
			// other refused field is run_refused, and the log names it.
			if (s.Loop != nil || s.Checks || s.Search || s.Screenshots > 0 || s.PRDraft || unbriefed) && refusedSchema(err) {
				fields := refusedFields(err)
				if refusedLoop(err, fields) {
					r.log().Warn("loop, repository checks or search claim refused by the cluster", "task.id", t.Name, "err", err)
					return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, "loop_unsupported")
				}
				r.log().Warn("run claim refused by the cluster", "task.id", t.Name, "run.id", s.RunID,
					"role", s.Role, "fields", strings.Join(fields, ","), "err", err)
				return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, "run_refused")
			}
			return err
		}
		x, found, gerr := r.Runs.Get(ctx, s.RunID)
		if gerr != nil {
			return errors.Join(err, gerr)
		}
		if !found {
			return err
		}
		return r.recordExisting(ctx, cfg, t, x)
	}
	started := narrate.Started(t, s, cfg.RoomsURL)
	if note := r.sandboxNote(ctx, t, s); note != "" {
		started.Body += "\n\n" + note
	}
	now := metav1.NewTime(r.Now())
	r.runWait(ctx, t, s.Role, now.Time)
	t.Status.Runs = append(t.Status.Runs, v1alpha1.RunRecord{ID: s.RunID, Role: s.Role, Persona: s.Persona, Trigger: trigger,
		Round: t.Status.ReviewRounds, StartSeq: last, HeadSHA: s.Head, Started: &now, ChargedTo: s.ChargedTo,
		Provenance: v1alpha1.RunProvenance{ModelSource: source, Harness: s.Harness, Screenshots: s.Screenshots > 0}, Audited: r.auditsRun(cfg, t, s.Role)})
	clearResult(t)
	t.Status.NextTrigger = ""
	r.recordInputTrust(ctx, cfg, t, trigger) // hardening audit or enforce only (UH7)
	r.to(t, phaseFor(s.Role), "")
	narrateLater(t, started)
	if unbriefed {
		r.unbriefedReviewer(ctx, t)
	}
	return nil
}

// refusedSchema: the cluster refused the claim's shape, which no retry of the same claim changes.
func refusedSchema(err error) bool { return apierrors.IsInvalid(err) || apierrors.IsBadRequest(err) }

// refusedFields are the claim fields a schema refusal names (spec.branch, spec.loop.checks, ...).
func refusedFields(err error) []string {
	var st apierrors.APIStatus
	if !errors.As(err, &st) || st.Status().Details == nil {
		return nil
	}
	var fields []string
	for _, c := range st.Status().Details.Causes {
		if c.Field != "" && !slices.Contains(fields, c.Field) {
			fields = append(fields, c.Field)
		}
	}
	return fields
}

// refusedLoop: the refusal concerns spec.loop (the loop policy, checks or search). A refusal that
// names its fields is read from them; one that names none (Strict validation's unknown field, a
// BadRequest) from its message.
func refusedLoop(err error, fields []string) bool {
	if len(fields) == 0 {
		return strings.Contains(err.Error(), "spec.loop")
	}
	return slices.ContainsFunc(fields, func(f string) bool { return f == "spec.loop" || strings.HasPrefix(f, "spec.loop.") })
}

// The evidence a revision brief reads from GitHub (CD12, fast-follow 6).
const (
	// maxEvidenceChecks bounds the failing checks a brief reads annotations for: a check's own
	// words are context, and one read is one GitHub call the whole factory shares.
	maxEvidenceChecks = 5
	// evidenceUnread is the one sentence a check the merger App cannot read leaves in the brief
	// (fast-follow 6): what failed, and the permission that fixes it.
	evidenceUnread = "the factory could not read the failing check's details: the merger App needs checks: read on this repository"
)

// evidence is what a revision brief quotes from GitHub (CD12): the open change requests' bodies and
// their comments, and the failing checks' annotations. Every string is a reviewer's or a check's, so
// the block renders it as data. A source that cannot be read yields one plain sentence — one however
// many checks failed, since it is one permission and one fix — and never fails the pass (fast-follow
// 6); with brief.ciEvidence off it reads nothing at all.
func (r *Reconciler) evidence(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (items []evidenceItem, notes []string) {
	if !cfg.Brief.CIEvidence || t.Status.PullRequest == nil || t.Status.PullRequest.Number == 0 {
		return nil, nil
	}
	n := t.Status.PullRequest.Number
	pr, err := r.gh(ctx).PullRequest(ctx, n)
	switch {
	case err != nil:
		r.log().Warn("the revision brief's review is unread", "task.id", t.Name, "pr", n, "err", err)
		notes = append(notes, fmt.Sprintf("the factory could not read pull request #%d's review: it is on the pull request.", n))
	default:
		// The open change requests by a maintainer: the same reviews that send a task back for a
		// revision, whatever its earlier runs have acted on. A stranger's review is advice to a
		// maintainer (Δ5), and a request its author approved over is lifted.
		for _, rv := range openChangeRequests(pr.Reviews, false) {
			if !r.repo(cfg, t).IsMaintainer(rv.Author) {
				continue
			}
			items = append(items, evidenceItem{source: evidenceReview, where: reviewWhere(rv, n), text: rv.Body})
			for _, c := range rv.Comments {
				items = append(items, evidenceItem{source: evidenceReview, where: commentWhere(rv, c), text: c.Body})
			}
		}
	}
	checks, err := r.merger(ctx).PullRequestChecks(ctx, n)
	if err != nil {
		r.log().Warn("the revision brief's checks are unread", "task.id", t.Name, "pr", n, "err", err)
		return items, append(notes, evidenceUnread)
	}
	var failing []forge.Check
	for _, c := range checks.Runs {
		if c.State == "FAILURE" {
			failing = append(failing, c)
		}
	}
	unread := false
	for i, c := range failing {
		if i == maxEvidenceChecks {
			notes = append(notes, fmt.Sprintf("the factory quotes the first %d failing checks; %d more are on the pull request.",
				maxEvidenceChecks, len(failing)-i))
			break
		}
		as, err := r.merger(ctx).CheckAnnotations(ctx, c.ID)
		if err != nil { // the merger App lacks checks: read, or the run is gone: never a lost brief
			r.log().Warn("the revision brief's annotations are unread", "task.id", t.Name, "pr", n, "check", c.ID, "err", err)
			unread = true
			continue
		}
		for _, a := range as {
			items = append(items, evidenceItem{source: evidenceCI, where: annotationWhere(c, a), text: a.Message})
		}
	}
	if unread { // one sentence however many checks failed: it is one permission, and one fix
		notes = append(notes, evidenceUnread)
	}
	return items, notes
}

// revisionBrief is the revision brief as the factory builds it: the room's log and queue, and, with
// brief.ciEvidence, what the review asked for and what CI said (CD12). One place, so a test that
// renders the brief renders what production does.
func (r *Reconciler) revisionBrief(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, evs []envelope.Event, queued []rooms.Queued, sc *Scoped, tail string) (string, []int64) {
	items, notes := r.evidence(ctx, cfg, t)
	return reviseBrief(t, evs, queued, r.Nonce(), sc, evidenceSet{items: items, notes: notes, tail: tail})
}

// reviewWhere is where a review's body came from, as the brief names it.
func reviewWhere(rv forge.Review, n int) string {
	if rv.Author == "" {
		return fmt.Sprintf("a review on #%d", n)
	}
	return fmt.Sprintf("review by @%s on #%d", rv.Author, n)
}

// commentWhere is where one inline comment came from: its reviewer's login and its place in the diff.
func commentWhere(rv forge.Review, c forge.ReviewComment) string {
	at := c.Path
	if c.Line > 0 {
		at = fmt.Sprintf("%s:%d", c.Path, c.Line)
	}
	if rv.Author == "" {
		return "comment on " + at
	}
	return fmt.Sprintf("comment by @%s on %s", rv.Author, at)
}

// annotationWhere is where one annotation came from: the check run, its level, and the line it
// marked. A log the factory's egress policy will not fetch leaves this and the message (CD12).
func annotationWhere(c forge.Check, a forge.Annotation) string {
	level := a.Level
	if level == "" {
		level = "failure"
	}
	at := a.Path
	switch {
	case at == "" && a.StartLine > 0:
		at = fmt.Sprintf("line %d", a.StartLine)
	case at != "" && a.StartLine > 0:
		at = fmt.Sprintf("%s:%d", a.Path, a.StartLine)
	}
	where := fmt.Sprintf("check %s (run %d), %s", c.Name, c.ID, level)
	if at != "" {
		where += " on " + at
	}
	return where
}

// unbriefedReviewer says in the room, once per task and best effort, that a reviewer runs on the
// pull request alone because the AgentRun schema refuses its brief beside it (HR4).
func (r *Reconciler) unbriefedReviewer(ctx context.Context, t *v1alpha1.Task) {
	text := "Agent factory: the reviewer runs without its brief, on the pull request alone: the cluster's AgentRun " +
		"schema refuses task.text beside task.url. The platform's AgentRun schema needs the update that lets a reviewer carry both."
	if err := narrate.Room(ctx, r.Rooms, t, "reviewer-unbriefed", text,
		func(ctx context.Context) error { return r.Client.Status().Update(ctx, t) }); err != nil {
		r.log().Warn("the unbriefed reviewer's room note not posted", "task.id", t.Name, "err", err)
	}
}

// workflow is the workflow t runs: the one frozen at triage, else its repository's default.
func (r *Reconciler) workflow(cfg *config.Config, t *v1alpha1.Task) string {
	if p := t.Status.Profile; p != nil {
		return p.Name
	}
	return r.repo(cfg, t).DefaultWorkflow()
}

// pinModel applies the workflow's per-role model override, else its loops row's public provider
// alias for the role and tier (CP10, F3, WF10), and returns which config chose it for provenance.
// An internal run accepts only a tier alias; with no override it keeps its tier's model, or the
// template's reviewerModel.
func (r *Reconciler) pinModel(cfg *config.Config, t *v1alpha1.Task, s *runs.Spec) string {
	if m, source := profileModel(t, s.Role); m != "" {
		s.Model = m
		return source
	}
	if s.Persona != "" && s.Persona != s.Role {
		if _, custom := cfg.Roles[s.Persona]; custom {
			if m := cfg.ModelFor(r.workflow(cfg, t), s.DataClass, s.Persona, s.Tier); m != "" {
				s.Model = m
				return v1alpha1.ModelSourceClassModels
			}
			return v1alpha1.ModelSourceTier
		}
	}
	if m := cfg.ModelFor(r.workflow(cfg, t), s.DataClass, s.Role, s.Tier); m != "" {
		s.Model = m
		return v1alpha1.ModelSourceClassModels
	}
	if s.Role == "reviewer" && cfg.Templates[t.Spec.Template].ReviewerModel != "" {
		return v1alpha1.ModelSourceReviewerModel
	}
	return v1alpha1.ModelSourceTier
}

// modelSourceOf is pinModel's answer for a run adopted from its claim (R48), derived from the
// claim's model: a provider alias came from the loops or workflows models, and a reviewer on the
// template's reviewerModel ran on it.
func (r *Reconciler) modelSourceOf(cfg *config.Config, t *v1alpha1.Task, x runs.Run) string {
	switch rm := cfg.Templates[t.Spec.Template].ReviewerModel; {
	case x.Model != "" && x.Model == profileModelName(t, x.Role):
		_, source := profileModel(t, x.Role)
		return source
	case config.PublicOnly(x.Model):
		return v1alpha1.ModelSourceClassModels
	case x.Role == "reviewer" && rm != "" && x.Model == rm:
		return v1alpha1.ModelSourceReviewerModel
	}
	return v1alpha1.ModelSourceTier
}

// profileModel is the alias the task's profile froze for role, and why (Gemini plan A7, A8): a
// model:<alias> label (the implementer and the reviewer) or the evaluation's treatment (its roles);
// "" for any other role or task.
func profileModel(t *v1alpha1.Task, role string) (model, source string) {
	p := t.Status.Profile
	if p == nil || p.Model == "" {
		return "", ""
	}
	roles := p.ModelRoles
	if len(roles) == 0 {
		roles = []string{"implementer", "reviewer"}
	}
	if !slices.Contains(roles, role) {
		return "", ""
	}
	return p.Model, cmp.Or(p.ModelSource, v1alpha1.ModelSourceLabel)
}

// profileModelName is profileModel's alias alone.
func profileModelName(t *v1alpha1.Task, role string) string {
	m, _ := profileModel(t, role)
	return m
}

// current is the task's last run record.
func current(t *v1alpha1.Task) *v1alpha1.RunRecord { return &t.Status.Runs[len(t.Status.Runs)-1] }

// observe lists the task's claims once and copies each one's usage into its record, so a
// reading the meter annotated after a run ended — the current run or any before it — still
// lands (R49). A record's tokens never go down, since a stale read of a run must not lower
// them, so neither does the sum; a deleted claim leaves its record's last reading in place.
// Nor does its phase go back to Pending: the composition reports a started run whose Sandbox
// is not Ready as Pending (its harness exited and the sidecars drain, or a probe fails), and
// the record is what remembers it was admitted.
func (r *Reconciler) observe(ctx context.Context, t *v1alpha1.Task) (runs.Run, bool, error) {
	if len(t.Status.Runs) == 0 {
		return runs.Run{}, false, nil
	}
	all, err := r.Runs.List(ctx)
	if err != nil {
		return runs.Run{}, false, err
	}
	x, found := absorb(t, all)
	r.price(ctx, t)
	return x, found, nil
}

// absorb is observe on claims already listed: each record takes its claim's usage, and the
// current run's claim is returned. A stop calls it before deleting the claims (#55).
func absorb(t *v1alpha1.Task, all []runs.Run) (runs.Run, bool) {
	claims := make(map[string]runs.Run, len(all))
	for _, x := range all {
		claims[x.ID] = x
	}
	cur := current(t)
	var sum int64
	for i := range t.Status.Runs {
		rec := &t.Status.Runs[i]
		if x, ok := claims[rec.ID]; ok {
			rec.Tokens = max(rec.Tokens, x.Tokens)
			stamp(&rec.Provenance, x)
			if advances(rec.Phase, x.Phase) {
				rec.Phase = x.Phase
			}
		}
		sum += rec.Tokens
	}
	t.Status.Usage.Tokens = sum
	x, found := claims[cur.ID]
	return x, found
}

// advances: a claim's phase moves its record forward, any record, not only the current run's, so
// a run that ends after the task moved on still lands. Never backward: a recorded terminal phase
// stays (closeRuns may have closed a run whose claim still reads Running), and a started record
// never goes back to Pending.
func advances(recorded, claim string) bool {
	switch {
	case runs.Terminal(recorded):
		return false
	case runs.Terminal(claim):
		return true
	}
	return !pending(claim) || pending(recorded)
}

// closeRuns closes every record a live claim no longer holds when the task ends or escalates: its
// claim is gone or being deleted (the stuck and Pending bounds, a stop, an out-of-band delete) or
// ended, so no later observe can move it, and the room's facts and maku task would show it
// running forever. A gone run that never reported a terminal phase takes gone ("Revoked" for a
// stop, which revoked it, else "Failed"); its reason is its own, else its claim's, else the
// task's. A run whose claim is still live is left to observe.
func (r *Reconciler) closeRuns(ctx context.Context, t *v1alpha1.Task, gone, reason string) {
	if !slices.ContainsFunc(t.Status.Runs, func(rec v1alpha1.RunRecord) bool { return rec.Finished == nil }) {
		return
	}
	all, err := r.Runs.List(ctx)
	if err != nil {
		r.log().Warn("run records not closed; the settle observes them", "task.id", t.Name, "err", err)
		return
	}
	claims := make(map[string]runs.Run, len(all))
	for _, x := range all {
		claims[x.ID] = x
	}
	now := metav1.NewTime(r.Now())
	for i := range t.Status.Runs {
		rec := &t.Status.Runs[i]
		x, ok := claims[rec.ID]
		if rec.Finished != nil || (ok && !x.Deleting && !runs.Terminal(x.Phase)) {
			continue
		}
		rec.Finished = &now
		if ok {
			rec.EndedAt = ownEnd(x)
		}
		switch {
		case runs.Terminal(rec.Phase):
		case ok && runs.Terminal(x.Phase):
			rec.Phase = x.Phase
		default:
			rec.Phase = gone
		}
		if ok {
			rec.Reason = cmp.Or(rec.Reason, x.Reason)
		}
		rec.Reason = cmp.Or(rec.Reason, reason)
	}
}

// pending is a claim that exists but never started: not admitted, no phase written yet.
func pending(phase string) bool { return phase == "" || phase == "Pending" }

// boundPending ends a run that never started (P): nothing else bounds Pending —
// activeDeadlineSeconds counts from the pod's start, and the runs quota holds a run back forever.
// A run still Pending past caps.maxPendingMinutes whose record never saw it start (observe) and
// whose claim carries no usage never ran, so deleting it loses no usage; the task escalates as
// run_unschedulable, and a maintainer's /factory retry starts a fresh run. ended is true when the
// run was deleted and the task ended, so the caller must return without further work.
func (r *Reconciler) boundPending(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, run runs.Run) (bool, error) {
	if !pending(current(t).Phase) || run.Tokens > 0 || run.Created.IsZero() ||
		r.Now().Sub(run.Created) < time.Duration(cfg.Caps.MaxPendingMinutes)*time.Minute {
		return false, nil
	}
	if err := r.deleteRun(ctx, run.ID); err != nil {
		return false, err
	}
	if overlapScoperRun(t) {
		return true, r.finishOverlap(ctx, cfg, t, nil, "overlap scoper claim was never scheduled")
	}
	return true, r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, "run_unschedulable")
}

// deleteRun deletes a claim and releases its reservation (#55): a claim deleted while live
// never reaches the terminal phase the meter releases on. The release is best effort: end
// releases again by run id, and the meter's sweep is the floor under both.
func (r *Reconciler) deleteRun(ctx context.Context, id string) error {
	if err := r.Runs.Delete(ctx, id); err != nil {
		return err
	}
	r.release(ctx, id)
	return nil
}

// release drops ids' reservations from today's ledger, the only one admission reads. A failure
// is logged, never returned: an ending task must not wait on the ledger, and the meter releases
// an unclaimed reservation after its grace.
func (r *Reconciler) release(ctx context.Context, ids ...string) {
	if r.Ledger == nil || len(ids) == 0 {
		return
	}
	if err := ledger.Release(ctx, r.Ledger, r.Namespace, r.Now(), ids...); err != nil {
		r.log().Warn("reservation not released; the meter will", "run.ids", ids, "err", err)
	}
}

// releaseUnheld releases every reservation of the task that no claim holds (#55): its recorded
// runs whose claims are gone or being deleted, and the next run's id, which Queued may have
// reserved without its claim ever being created. By run id, so a replay of a stop whose claims
// are already gone still releases them. An ended claim's is the meter's, as before.
func (r *Reconciler) releaseUnheld(ctx context.Context, t *v1alpha1.Task) {
	if r.Ledger == nil {
		return
	}
	all, err := r.Runs.List(ctx)
	if err != nil {
		r.log().Warn("reservations not released; the meter will", "task.id", t.Name, "err", err)
		return
	}
	held := map[string]bool{}
	for _, x := range all {
		if !x.Deleting {
			held[x.ID] = true
		}
	}
	var ids []string
	for _, id := range append(recordIDs(t), runID(t.Name, len(t.Status.Runs))) {
		if !held[id] {
			ids = append(ids, id)
		}
	}
	r.release(ctx, ids...)
}

func recordIDs(t *v1alpha1.Task) []string {
	ids := make([]string, 0, len(t.Status.Runs)+1)
	for _, rec := range t.Status.Runs {
		ids = append(ids, rec.ID)
	}
	return ids
}

// roomReason is the broker's end reason for the task's current run, if the room has it.
func (r *Reconciler) roomReason(ctx context.Context, t *v1alpha1.Task) (string, bool) {
	cur := current(t)
	evs, _, err := r.roomTail(ctx, t.Status.RoomRef, cur.StartSeq, func(e envelope.Event) bool {
		return e.Type == envelope.StateChanged && e.RunID == cur.ID
	})
	if err != nil {
		r.log().Warn("room log unreadable", "task.id", t.Name, "run.id", cur.ID, "err", err)
		return "", false
	}
	end, ok := rooms.LastRunEnd(evs, cur.ID)
	return end.Reason, ok
}

// ownEnd is the finish time the run's own status reports, nil without one.
func ownEnd(run runs.Run) *metav1.Time {
	if run.Finished.IsZero() {
		return nil
	}
	at := metav1.NewTime(run.Finished)
	return &at
}

// finished returns the run's end reason once the room has recorded it, or after runEndGrace
// without it ("" while waiting).
func (r *Reconciler) finished(ctx context.Context, t *v1alpha1.Task, run runs.Run) string {
	cur := current(t)
	if cur.Finished == nil {
		now := metav1.NewTime(r.Now())
		cur.Finished, cur.EndedAt = &now, ownEnd(run)
		// What the run could read up to its end (UH7): comments posted while it ran count too.
		r.recordInputTrust(ctx, r.Cfg.Current(), t, cur.Trigger)
		r.recordRunTimings(ctx, t, cur, run)
	}
	if reason, ok := r.roomReason(ctx, t); ok {
		return reason
	}
	if r.Now().Sub(cur.Finished.Time) < runEndGrace {
		return ""
	}
	if run.Revoked != "" {
		return run.Revoked
	}
	switch run.Reason {
	case runs.ReasonDisrupted, runs.ReasonPodLost, runs.ReasonPodFailed:
		return run.Reason // the composition read the pod (disruption design §3)
	}
	return strings.ToLower(run.Phase)
}

func (r *Reconciler) implementing(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	run, found, err := r.observe(ctx, t)
	if err != nil {
		return err
	}
	if !found {
		if overlapScoperRun(t) {
			return r.finishOverlap(ctx, cfg, t, nil, "overlap scoper claim was missing")
		}
		why := r.lostReason(ctx, t)
		if scoperRun(t) && why == "run_lost" { // SC11, #451: a scoper whose claim vanished is a failed scoper
			return r.scoperFailed(ctx, cfg, t, why)
		}
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, why)
	}
	if ended, err := r.boundPending(ctx, cfg, t, run); err != nil || ended {
		return err
	}
	if t.Status.PullRequest == nil {
		if err := r.detectPR(ctx, t, run); err != nil {
			return err
		}
	}
	if !runs.Terminal(run.Phase) {
		if s, err := r.stuck(ctx, t, run); err != nil || s {
			if err != nil {
				return err
			}
			if overlapScoperRun(t) {
				return r.finishOverlap(ctx, cfg, t, nil, "overlap scoper became stuck")
			}
			if scoperRun(t) { // SC11, #451: a stuck scoper is a failed scoper
				return r.scoperFailed(ctx, cfg, t, "stuck")
			}
			return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, "stuck")
		}
		return nil
	}
	reason := r.finished(ctx, t, run)
	if reason == "" {
		return nil
	}
	// H2: a writer run's end waits for the applier's answers first (HR19); the tester's shadow pass
	// runs in testerEnded.
	if wait, err := r.awaitOutputs(ctx, cfg, t, run); err != nil || wait {
		return err
	}
	if run.Role == "implementer" {
		r.shadowPending(ctx, cfg, t) // H1: the run's writes, before its outcome (audit only)
	}
	if reason == "pod_lost" {
		switch run.Reason {
		case runs.ReasonDisrupted, runs.ReasonPodLost, runs.ReasonPodFailed, runs.ReasonSandboxUnavailable:
			reason = run.Reason // the broker's pod_lost reads the same for a drain, a deletion and a crash; the AgentRun read the pod
		}
	}
	if reason == runs.ReasonPodFailed && deadlineEnd(run, t.Spec.Budget.RunMinutes) {
		reason = "deadline"
	}
	current(t).Reason = reason
	if envelope.ModelUnavailable(reason) { // #450: the provider's refusal holds the task, whatever the role
		return r.holdForModel(ctx, cfg, t, reason)
	}
	clearModelHold(t)
	r.interventions(ctx, cfg, t)
	if infraLost(run) {
		done, err := r.handedOff(ctx, t)
		if err != nil {
			return err
		}
		switch why := r.resumeBlock(cfg, t); {
		case done:
			run.Phase = "Succeeded" // it finished before its sandbox was lost: nothing to resume
		case why == "":
			r.resume(ctx, cfg, t, run)
			return nil
		default:
			reason = why
		}
	}
	if sandboxUnavailable(run) && r.sandboxRetry(cfg, t) {
		r.retrySandbox(ctx, t, run)
		return nil
	}
	if overlapScoperRun(t) {
		return r.overlapScoperEnded(ctx, cfg, t)
	}
	if testerRun(t) {
		return r.testerEnded(ctx, cfg, t, reason)
	}
	if t.Spec.Loop != nil && current(t).Role == "implementer" {
		end := "other"
		switch {
		case envelope.LoopEnd(reason):
			end = reason
		case run.Phase == "Succeeded":
			end = "finished"
		}
		if t.Spec.Loop.JudgeModel != "" && r.Rooms != nil {
			if err := r.noteJudgeResult(ctx, cfg, t, reason); err != nil {
				return err // before the run is counted: the pass is retried
			}
		}
		record(ctx, func(ctx context.Context) { r.Metrics.LoopRun(ctx, t.Spec.PredictedClass, end) })
	}
	if scoperRun(t) {
		return r.scoped(ctx, cfg, t, run.Phase, reason)
	}
	// R38: the triager's output reaches a public implementer only through a human. Its summary
	// stays in the room (internal); the issue gets the room link and the next step, nothing else.
	// Phase F5: a public report task posts its findings directly on the issue with a /factory fix offer.
	if current(t).Role == "triager" {
		if run.Phase != "Succeeded" {
			return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, reason)
		}
		evs, _, err := r.Rooms.EventsSince(ctx, t.Status.RoomRef, current(t).StartSeq, handoffTo("implementer"))
		if err != nil {
			return err
		}
		if len(evs) == 0 {
			return r.end(ctx, cfg, t, v1alpha1.PhaseNoOp, "no_action")
		}
		if isProposeRoutine(t) {
			return r.finishProposeRoutine(ctx, cfg, t)
		}
		if t.Spec.Outcome == config.OutcomeReport && t.Spec.Source.Kind != "runlore" && cfg.InternalBy(t.Spec.Source.RequestedBy) == nil {
			findings := lastHandoffSummary(evs)
			r.finish(ctx, cfg, t, v1alpha1.PhaseDone, ReasonFindingsPosted, narrate.FindingsPosted(t, findings, cfg.RoomsURL))
			return nil
		}
		narrateLater(t, narrate.ProposalReady(t, cfg.RoomsURL, cfg.PublishStarts(t.Spec.Source.Kind, t.Spec.Source.RequestedBy)))
		return r.end(ctx, cfg, t, v1alpha1.PhaseDone, "proposal_ready")
	}
	r.recordSnapshotTag(ctx, t, run)
	// F3-R7: an implementer that holds a contract and hands off to the tester disputes it. No dispute
	// round (TF6): a maintainer decides, whatever the run's phase.
	if t.Status.Contract != nil && current(t).Role == "implementer" {
		evs, _, err := r.roomTail(ctx, t.Status.RoomRef, current(t).StartSeq, func(e envelope.Event) bool {
			return handoffTo("tester")(e) && e.RunID == current(t).ID
		})
		if err != nil {
			return err
		}
		if len(evs) > 0 {
			r.noteStage(t, "tests", testsEffect("", true, false))
			return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, "contract_disputed")
		}
	}
	switch {
	case run.Phase == "Succeeded" && t.Status.PullRequest != nil:
		return r.afterWriter(ctx, cfg, t)
	case t.Status.PullRequest != nil && current(t).Role == "implementer" && stoppedWithPR[reason]:
		return r.afterStoppedWriter(ctx, cfg, t, reason)
	case run.Phase == "Succeeded":
		why, err := r.noPRReason(ctx, cfg, t)
		if err != nil {
			return err
		}
		if why == "no_pr" {
			if reason == envelope.EndNoChange {
				why = envelope.EndNoChange
			}
			return r.end(ctx, cfg, t, v1alpha1.PhaseNoOp, why)
		}
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, why) // #476, #1179: work is never a no-op
	default:
		return r.escalateOnPR(ctx, cfg, t, reason)
	}
}

// deadlineEnd: the run's pod failed after its claim had lived its whole runMinutes, so it met its
// wall clock (#156), not a fault of its own. The claim is created before the pod starts, so a
// claim that lived less cannot have met the pod's deadline.
func deadlineEnd(run runs.Run, minutes int64) bool {
	return run.Reason == runs.ReasonPodFailed && minutes > 0 && !run.Created.IsZero() && !run.Finished.IsZero() &&
		run.Finished.Sub(run.Created) >= time.Duration(minutes)*time.Minute
}

// Reasons of an implementer run that committed and opened no pull request (#476).
const (
	reasonCommittedNoPR = "committed_no_pr" // the commit never left the sandbox: the work is lost
	reasonPushedNoPR    = "pushed_no_pr"    // the branch is on the remote: a maintainer can open the pull request

	// The run edited files and committed none (#1179): the edits are lost with the sandbox.
	reasonUncommittedNoPR = "uncommitted_no_pr"
)

// uncommittedNote is the harness's room note (agent_run.py's UNCOMMITTED_NOTE) that says so.
const uncommittedNote = "Harness (implementer): the agent ended with uncommitted changes and no commit."

// committedNotes are the harness's room notes that say the run committed or pushed.
var committedNotes = []string{"Harness (implementer): the agent committed.", "Harness (implementer): the agent pushed its branch."}

// noPRReason is why a run that finished without a pull request ended: no_pr when the agent
// changed nothing (a no-op), pushed_no_pr when its branch reached the remote, committed_no_pr when
// it committed and the commit exists nowhere else, uncommitted_no_pr when it only edited. The harness never opens the pull request or
// pushes on a commit: the agent does both, so a note of a commit with no push is a lost commit. On a
// repository that enforces push, a run whose push requests the factory refused, the last one
// included and none applied, is push_refused (HR29): its work did not reach the branch.
func (r *Reconciler) noPRReason(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (string, error) {
	cur := current(t)
	if slices.Contains(cfg.Hardening.EnforcedFor(t.Spec.Repository), hardening.Push) {
		l, err := r.taskOutputs(ctx, t)
		if err != nil {
			return "", err
		}
		if l.pushRefused(cur.ID) {
			return reasonPushRefused, nil
		}
	}
	pushed, err := r.branchPushed(ctx, "agent/"+t.Name)
	if err != nil {
		return "", err
	}
	if pushed {
		return reasonPushedNoPR, nil
	}
	evs, _, err := r.roomTail(ctx, t.Status.RoomRef, cur.StartSeq, func(e envelope.Event) bool {
		return e.Type == envelope.Message && e.RunID == cur.ID
	})
	if err != nil {
		return "", err
	}
	why := "no_pr"
	for _, e := range evs {
		var p envelope.MessagePayload
		if json.Unmarshal(e.Payload, &p) != nil || p.Kind != envelope.KindProgress {
			continue
		}
		if slices.Contains(committedNotes, p.Text) {
			return reasonCommittedNoPR, nil
		}
		if p.Text == uncommittedNote {
			why = reasonUncommittedNoPR
		}
	}
	return why, nil
}

// branchPushed reports whether the branch exists on the remote: its newest recorded push is not a deletion.
func (r *Reconciler) branchPushed(ctx context.Context, branch string) (bool, error) {
	ps, err := r.gh(ctx).BranchActivity(ctx, branch)
	if err != nil && !errors.Is(err, forge.ErrActivityTruncated) {
		return false, err
	}
	for _, p := range ps { // newest first, as BranchActivity returns it
		switch p.Type {
		case "push", "force_push", "branch_creation":
			return true, nil
		case "branch_deletion":
			return false, nil
		}
	}
	return false, nil
}

// handoffTo selects the handoffs to role: the triager's proposal exists only if it made one (R38).
func handoffTo(role string) func(envelope.Event) bool {
	return func(e envelope.Event) bool {
		var p envelope.HandoffPayload
		return e.Type == envelope.Handoff && json.Unmarshal(e.Payload, &p) == nil && p.ToRole == role
	}
}

// lostReason is why a run of the task vanished: SP2 records a deleted claim as Revoked, reason
// deleted (its P15); say so when it has.
func (r *Reconciler) lostReason(ctx context.Context, t *v1alpha1.Task) string {
	if why, ok := r.roomReason(ctx, t); ok && why == "deleted" {
		return why
	}
	return "run_lost"
}

// infraLost: the AgentRun says its pod was disrupted or lost (disruption design §3). The room's
// pod_lost is no trigger: it reads the same for a harness that crashed, and a crashing agent must
// never be resumed in a loop.
// A revoked run is never resumed: someone stopped it.
func infraLost(run runs.Run) bool {
	return run.Phase == "Failed" && run.Revoked == "" && (run.Reason == runs.ReasonDisrupted || run.Reason == runs.ReasonPodLost)
}

// resumeBlock is why a run lost to its infrastructure is not resumed, "" when it is: no automatic
// resume is left (resume.maxPerTask), or the task's token cap cannot hold one more run (runFits). The
// cap is enforced here whatever budgets.enforceTask says: a resume is the factory's own decision,
// so it never spends past the cap, even while the cap is shadow elsewhere (disruption design §4).
// The usage it reads can trail the meter by one poll.meter, so a resume can overshoot the cap by
// what the lost run spent in its last poll, and no more.
func (r *Reconciler) resumeBlock(cfg *config.Config, t *v1alpha1.Task) string {
	if int(t.Status.Resumes) >= cfg.Resume.MaxPerTask {
		return "resumes_exhausted"
	}
	if !runFitsForCfg(cfg, t, current(t).Role) {
		return "resume_budget"
	}
	return ""
}

// resumable: the run was lost to its infrastructure and resumeBlock lets it resume.
func (r *Reconciler) resumable(cfg *config.Config, t *v1alpha1.Task, run runs.Run) bool {
	return infraLost(run) && r.resumeBlock(cfg, t) == ""
}

// handedOff: the room holds a handoff of the task's current run, so its agent finished its work
// before the sandbox was lost: a resume would run finished work again.
func (r *Reconciler) handedOff(ctx context.Context, t *v1alpha1.Task) (bool, error) {
	cur := current(t)
	evs, _, err := r.roomTail(ctx, t.Status.RoomRef, cur.StartSeq, func(e envelope.Event) bool {
		return e.Type == envelope.Handoff && e.RunID == cur.ID
	})
	return len(evs) > 0, err
}

// resumeBrief is a resumed run's brief: ResumeNotice before the lost run's own, read back from its
// claim. A brief built now would miss what the lost one carried: the queued messages it quoted are
// consumed, and the room after its start holds no verdict it revises. ok is false for a run that
// resumes nothing, and once the lost run's claim is gone. A scoper's marker line stays first, the
// notice after it (HR2): the harness reads it at offset 0 only.
func (r *Reconciler) resumeBrief(ctx context.Context, t *v1alpha1.Task) (string, bool, error) {
	if nextTrigger(t) != "resume" || len(t.Status.Runs) == 0 {
		return "", false, nil
	}
	x, found, err := r.Runs.Get(ctx, current(t).ID)
	if err != nil || !found || x.TaskText == "" {
		return "", false, err
	}
	marker, text := "", x.TaskText
	if (scoperRun(t) || overlapScoperRun(t)) && strings.HasPrefix(text, runs.ScoperMarkerPrefix) {
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			marker, text = text[:i+1], text[i+1:]
		}
	}
	return marker + ResumeNotice(t) + stripResumeNotice(t, text), true, nil
}

// resume sends the task back to Queued for a new run of the lost run's role, on the same branch
// and in the same room (disruption design §4). The new run is a new AgentRun with the task's next
// deterministic id (R48), so a replay after a lost status write never starts two; the lost one
// stays Failed. A reviewer's re-run spends no review round.
func (r *Reconciler) resume(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, run runs.Run) {
	t.Status.Resumes++
	n, why := int(t.Status.Resumes), run.Reason
	record(ctx, func(ctx context.Context) { r.Metrics.Resumed(ctx, why) })
	r.runAgain(t, run)
	narrateLater(t, narrate.Resuming(t, run.ID, run.Role, n, cfg.Resume.MaxPerTask))
}

// runAgain queues a new run of run's role, on the same branch and in the same room.
func (r *Reconciler) runAgain(t *v1alpha1.Task, run runs.Run) {
	if run.Role == "reviewer" {
		r.requestVerifier(t, cmp.Or(run.Persona, run.Role)) // no ReviewRounds++: the loss was the platform's, not the review's
	} else {
		t.Status.NextTrigger = "resume"
		r.to(t, v1alpha1.PhaseQueued, "")
	}
}

// sandboxUnavailable: the run-controller ended the run before creating its pod, the sandbox's nodes
// unavailable for its whole wait (a pool scaling from zero that never came up). Nothing ran.
func sandboxUnavailable(run runs.Run) bool {
	return run.Phase == "Failed" && run.Revoked == "" && run.Reason == runs.ReasonSandboxUnavailable
}

// sandboxRetry: the task's current run is its first to end SandboxUnavailable, and the task's budget
// holds one more run. A second escalates: a pool that stays down twice needs an operator.
func (r *Reconciler) sandboxRetry(cfg *config.Config, t *v1alpha1.Task) bool {
	n := 0
	for _, rec := range t.Status.Runs {
		if rec.Reason == runs.ReasonSandboxUnavailable {
			n++
		}
	}
	return n == 1 && runFitsForCfg(cfg, t, current(t).Role)
}

// retrySandbox runs the task's current run again, once, on its own: it never started, so it spends
// no resume (resume.maxPerTask counts runs lost while working).
func (r *Reconciler) retrySandbox(ctx context.Context, t *v1alpha1.Task, run runs.Run) {
	record(ctx, func(ctx context.Context) { r.Metrics.Resumed(ctx, runs.ReasonSandboxUnavailable) })
	r.runAgain(t, run)
	narrateLater(t, narrate.SandboxRetry(t, run.ID))
}

// cause is why the current implementer run's work exists: a resumed run carries on the run it
// replaces, so it takes that run's trigger, and a revision a maintainer asked for still goes back
// to the maintainer.
func cause(t *v1alpha1.Task) string {
	for i := len(t.Status.Runs) - 1; i >= 0; i-- {
		if tr := t.Status.Runs[i].Trigger; tr != "resume" {
			return tr
		}
	}
	return "initial"
}

// afterWriter: a revision a maintainer asked for records its new head and goes back through
// review, CI, and the merge gate unless it pushed no new commit or dropped a task-named path
// (scope_changed), both of which stay with the maintainer. Otherwise the template's first verifier
// after the implementer runs, or the task is ready (solo). A CI fix is verified like any revision:
// it moved the head, and the gate only arms on a verdict of the head it decides (R03), so skipping
// the review would hand it off as verdict_stale (N1).
func (r *Reconciler) afterWriter(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	if escalated, err := r.checkDeclaredFiles(ctx, cfg, t); err != nil || escalated {
		return err
	}
	if cause(t) == "human" {
		pr, err := r.readPR(ctx, t)
		if err != nil {
			return err
		}
		rv := r.revision(ctx, t, pr)
		if rv.Head == "" || rv.Head == rv.From {
			r.to(t, v1alpha1.PhaseAwaitingHuman, "")
			narrateOn(t, reviewTarget(t), narrate.Revised(t, rv, cfg.RoomsURL))
			return nil
		}
		if t.Status.PullRequest != nil {
			t.Status.PullRequest.HeadSHA = pr.HeadSHA
		}
		if len(rv.Dropped) > 0 { // never "ready" silently: the maintainer confirms the scope change
			r.to(t, v1alpha1.PhaseAwaitingHuman, "scope_changed")
			narrateOn(t, reviewTarget(t), narrate.Revised(t, rv, cfg.RoomsURL))
			return nil
		}
		if handed, err := r.humanCommit(ctx, cfg, t, pr.HeadSHA); err != nil || handed {
			return err
		}
		narrateOn(t, reviewTarget(t), narrate.Revised(t, rv, cfg.RoomsURL))
	}
	if cause(t) == "ci" { // a push after the fix's own is a human's: never reviewed into a merge
		pr, err := r.readPR(ctx, t)
		if err != nil {
			return err
		}
		if handed, err := r.humanCommit(ctx, cfg, t, pr.HeadSHA); err != nil || handed {
			return err
		}
	}
	if err := r.applyLateDiffRequires(ctx, cfg, t); err != nil {
		return err
	}
	if err := r.checkSizeDiff(ctx, cfg, t); err != nil {
		return err
	}
	if next := r.nextVerifier(cfg, t, "implementer"); next != "" {
		r.requestVerifier(t, next)
		return nil
	}
	return r.ready(ctx, t)
}

func (r *Reconciler) detectPR(ctx context.Context, t *v1alpha1.Task, run runs.Run) error {
	first := t.Status.PullRequest == nil
	n, err := r.gh(ctx).PullRequestForBranch(ctx, "agent/"+t.Name)
	if err != nil || n == 0 {
		return err
	}
	pr, err := r.gh(ctx).PullRequest(ctx, n)
	if err != nil {
		return err
	}
	t.Status.PullRequest = &v1alpha1.PullRequestRef{Number: pr.Number, URL: pr.URL, NodeID: pr.NodeID, HeadSHA: pr.HeadSHA}
	notePR(t.Status.PullRequest, pr)
	if err := r.Runs.Annotate(ctx, run.ID, map[string]string{runs.AnnPullRequest: pr.URL}); err != nil {
		return err
	}
	labels := []string{"factory/class:" + t.Spec.PredictedClass}
	if t.Spec.Source.Kind == v1alpha1.SourceKindRoutine {
		if name := routineName(t); name != "" {
			labels = append(labels, "factory/routine:"+name)
		}
	}
	if err := r.gh(ctx).AddLabels(ctx, pr.Number, labels...); err != nil {
		return err
	}
	r.onSkillRequestPR(ctx, t, first) // after the writes that can fail: a retry counts nothing twice (R8)
	d, source, tier, tmpl := r.Now().Sub(t.CreationTimestamp.Time), t.Spec.Source.Kind, t.Spec.Budget.Tier, t.Spec.Template
	record(ctx, func(ctx context.Context) {
		r.Metrics.TimeToPR(ctx, d, source, tier, tmpl)
		r.Metrics.PROpened(ctx)
	})
	narrateLater(t, narrate.PROpened(t, pr.Number, pr.URL, run.ID))
	return nil
}

func (r *Reconciler) awaitingHuman(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	if t.Status.Reason == ReasonPlanReview {
		return r.awaitingPlanReview(ctx, cfg, t)
	}
	pr, err := r.readPR(ctx, t)
	if err != nil {
		return err
	}
	if ended, err := r.prEnded(ctx, cfg, t, pr); ended || err != nil {
		return err
	}
	r.countApproves(ctx, cfg, t, pr)
	if err := r.askAgain(ctx, cfg, t, pr); err != nil { // the next pass tries again; nothing else waits for it
		r.log().Warn("audit not asked again at its new head", "task.id", t.Name, "pr", pr.Number, "err", err)
	}
	if adoptedTask(t) {
		return r.awaitingHumanAdopted(ctx, cfg, t, pr)
	}
	if rvs := r.changesRequested(cfg, t, pr); len(rvs) > 0 {
		return r.revise(ctx, cfg, t, pr, rvs)
	}
	r.answerCommentReviews(cfg, t, pr)
	// A return the factory cannot read is no return: it never blocks the reminder and stale close.
	if back, err := r.reenter(ctx, cfg, t, pr); err != nil {
		r.log().Warn("merge gate return unreadable", "task.id", t.Name, "reason", t.Status.Reason, "err", err)
	} else if back {
		return nil
	}
	r.showApproval(cfg, t, pr)
	return r.remind(ctx, cfg, t, pr)
}

// showApproval shows a maintainer's approval of an agents pull request with merge.approveToMerge off,
// where an approval returns nothing to the gate (AM2) and so would go unsaid: status.pullRequest
// .approval names who approved which commit, and whether it is stale, for the room's facts, and the
// approval is narrated once per review (its key). It never changes the reason: reenter's returns and
// every by-hand reason's guidance read it. A dismissed or vetoed approval is shown no longer. It
// reads the pull request awaitingHuman already holds: no GitHub call of its own. With approveToMerge
// on, or an adopted class, an approval is the gate's to read (approvalReturn, reenter).
func (r *Reconciler) showApproval(cfg *config.Config, t *v1alpha1.Task, pr forge.PR) {
	if r.repo(cfg, t).Merge.ApproveToMerge || gateOf(r.repo(cfg, t), t.Spec.PredictedClass).Adopted() {
		return
	}
	ref := t.Status.PullRequest
	rv, st := shownApproval(pr, r.repo(cfg, t), runsEnded(t))
	if st != "approved" && st != envelope.ApprovalOlderCommit && st != envelope.ApprovalBeforeRunsEnded {
		ref.Approval = nil
		return
	}
	first := ref.Approval == nil
	stale := st // the cause of a stale approval; a current one has none
	if st == "approved" {
		stale = ""
	}
	ref.Approval = &v1alpha1.ApprovalRef{By: rv.Author, Commit: rv.Commit, Stale: stale}
	ev := narrate.ApprovalShown(t, rv.ID, rv.Author, rv.Commit, stale)
	if first && st == "approved" && t.Status.Reason == "maintainer_approved" {
		// The gate's own hand-off already said a maintainer approved: record the key, post nothing.
		if !slices.Contains(t.Status.Narrated, ev.Key) {
			narrate.Abandon(t, ev.Key)
		}
		return
	}
	narrateLater(t, ev)
}

// countApproves counts each maintainer's APPROVED review once (§7: how dark the factory is):
// a gate that still needed a human's approve is not dark. The review id rides status.handled,
// the same list that dedups request-changes reviews and commands.
func (r *Reconciler) countApproves(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) {
	for _, rv := range pr.Reviews {
		if rv.State == "APPROVED" && r.repo(cfg, t).IsMaintainer(rv.Author) && !slices.Contains(t.Status.Handled, rv.ID) {
			markHandled(t, rv.ID)
			r.intervention(ctx, cfg, t, "approve")
		}
	}
}

// prEnded ends the task when its pull request was merged or closed. A closed one carrying
// factory/stale was the stale close's (remind): its replay after a lost status write still says so.
func (r *Reconciler) prEnded(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) (bool, error) {
	class := t.Spec.PredictedClass
	if err := r.settleEnded(ctx, cfg, t, pr); err != nil { // CS4: at once, while the task still watches it
		return false, err
	}
	switch pr.State {
	case "MERGED":
		if err := r.mergedHumanCommits(ctx, cfg, t, pr); err != nil {
			return false, err
		}
		t.Status.PullRequest.MergedBy, t.Status.PullRequest.MergeCommitSHA = pr.MergedBy, pr.MergeCommitSHA
		noteMergedHead(t, pr)
		// R41: like the CI gate's bypass record, the timestamp is what puts the merge in the
		// class's breaker window — without it a demoted class' human merges never refill it.
		now := r.mergedAt(pr)
		t.Status.PullRequest.MergedAt = &now
		outcome := r.mergedOutcome(cfg, t, pr) // an agents token's merge is agent_merged here too (PR12)
		r.countMerge(ctx, t, class, outcome)
		r.handedOffMerged(ctx, t, "human")
		r.recordMerged(ctx, t, pr, "human")
		return true, r.end(ctx, cfg, t, v1alpha1.PhaseDone, "merged")
	case "CLOSED":
		reason := "pr_closed"
		if config.HasLabel(pr.Labels, labelStale) {
			reason = "stale"
		}
		record(ctx, func(ctx context.Context) { r.Metrics.PROutcome(ctx, class, "closed") })
		return true, r.end(ctx, cfg, t, v1alpha1.PhaseClosed, reason)
	}
	return false, nil
}

// stamp fills what the run ran on from its claim (R10): each field once, never changed, so a later
// read of a claim a newer CompositionRevision re-bound still records the one the run started on.
// A claim without a factory version predates the field: its run stays empty, as the spec says. A
// value over its CRD bound is not recorded, since the API server would refuse every status write.
func stamp(p *v1alpha1.RunProvenance, x runs.Run) {
	fill := func(dst *string, v string, bound int) {
		if len(v) <= bound {
			*dst = cmp.Or(*dst, v)
		}
	}
	fill(&p.FactoryVersion, x.FactoryVersion, maxFactoryVersionLen)
	if x.FactoryVersion == "" {
		return
	}
	fill(&p.CompositionRevision, x.CompositionRevision, maxCompositionRevisionLen)
	fill(&p.HarnessImage, x.HarnessImage, maxHarnessImageLen)
}

// served adds the models the meter saw serve the run (R10): a set that only grows, sorted, and
// bounded by the CRD's maxItems and maxLength. A longer name is skipped, never truncated: a
// truncated name would be a guess, and an unbounded label would wedge the task's status writes.
func served(p *v1alpha1.RunProvenance, models []string) {
	for _, m := range models {
		if m != "" && len(m) <= maxServedModelLen && !slices.Contains(p.ServedModels, m) && len(p.ServedModels) < maxServedModels {
			p.ServedModels = append(p.ServedModels, m)
		}
	}
	slices.Sort(p.ServedModels)
}

// The CRD's bounds on RunProvenance (Interfaces table of the run-provenance spec).
const (
	maxFactoryVersionLen      = 64
	maxCompositionRevisionLen = 253
	maxHarnessImageLen        = 320
	maxServedModelLen         = 64
)

// maxServedModels is RunProvenance.ServedModels' maxItems.
const maxServedModels = 8

var proposeRenderedLive = regexp.MustCompile(`(?i)<a[\s>/]|class="[^"]*\b(?:user-mention|team-mention|issue-link|commit-link)\b`)

func isProposeRoutine(t *v1alpha1.Task) bool {
	return t != nil && t.Spec.Source.Kind == v1alpha1.SourceKindRoutine &&
		t.Spec.Routine != nil && t.Spec.Routine.Mode == config.RoutineModePropose
}

func (r *Reconciler) finishProposeRoutine(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	marker := intake.PublishedFromLabel(t.Name)
	found, err := r.gh(ctx).IssuesLabelled(ctx, marker)
	if err != nil {
		return fmt.Errorf("propose routine lookup: %w", err)
	}
	var filed forge.Issue
	for _, i := range found {
		if !forge.SameLogin(i.Author, cfg.FactoryLogin) {
			continue
		}
		if filed.Number == 0 || i.Number < filed.Number {
			filed = i
		}
	}
	name := cmp.Or(routineName(t), t.Spec.Source.Ref)
	if filed.Number == 0 {
		var title, body string
		if t.Spec.DataClass == "public" {
			var reason string
			title, body, reason, err = r.publicRoutineProposal(ctx, cfg, t, name)
			if err != nil {
				return err
			}
			if reason != "" {
				return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, reason)
			}
		} else {
			title = fmt.Sprintf("Upkeep proposal from routine `%s` (%s)", name, t.Name)
			body = fmt.Sprintf("Upkeep routine `%s` task `%s` proposed a change in [the room](%s/r/%s).\n\n"+
				"Apply `factory/publish` to publish a sanitised public issue from this proposal.",
				name, t.Name, strings.TrimSuffix(cfg.RoomsURL, "/"), t.Status.RoomRef)
		}
		filed, err = r.gh(ctx).CreateIssue(ctx, title, body, []string{"factory/proposed", "factory/routine:" + name, marker})
		if err != nil {
			return fmt.Errorf("create proposed issue: %w", err)
		}
	}
	wantLabel := strconv.Itoa(filed.Number)
	if t.Spec.Issue != filed.Number || t.Labels[v1alpha1.LabelIssue] != wantLabel {
		patch, _ := json.Marshal(map[string]any{
			"metadata": map[string]any{"labels": map[string]string{v1alpha1.LabelIssue: wantLabel}},
			"spec":     map[string]any{"issue": filed.Number},
		})
		obj := &v1alpha1.Task{ObjectMeta: metav1.ObjectMeta{Name: t.Name, Namespace: t.Namespace}}
		if err := r.Client.Patch(ctx, obj, client.RawPatch(types.MergePatchType, patch)); err != nil {
			return fmt.Errorf("patch proposed issue on task: %w", err)
		}
		t.ResourceVersion = obj.ResourceVersion
		t.Spec.Issue = filed.Number
		if t.Labels == nil {
			t.Labels = map[string]string{}
		}
		t.Labels[v1alpha1.LabelIssue] = wantLabel
	}
	reason := "proposal_ready"
	if t.Spec.DataClass == "public" {
		reason = "proposal_filed"
	}
	return r.end(ctx, cfg, t, v1alpha1.PhaseDone, reason)
}

func (r *Reconciler) publicRoutineProposal(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, name string) (title, body, reason string, err error) {
	proposal, err := r.Proposal(ctx, t)
	switch {
	case errors.Is(err, ErrNoProposal):
		return "", "", "no_proposal", nil
	case err != nil:
		return "", "", "", err
	}
	first, rest, _ := strings.Cut(proposal, "\n")
	d, err := sanitize.CheckFinalDraft(strings.TrimLeft(first, "# \t"), rest)
	if err != nil {
		return "", "", "invalid_draft", nil
	}
	if r.Redact == nil {
		return "", "", "redacted", nil
	}
	foldedTitle, _ := sanitize.Text(d.Title)
	foldedBody, _ := sanitize.Text(d.Body)
	for _, text := range []string{d.Title + "\n" + d.Body, foldedTitle + "\n" + foldedBody} {
		if _, rules := r.Redact.String(text); len(rules) > 0 {
			return "", "", "redacted", nil
		}
	}
	title, tr := sanitize.Public(d.Title)
	body, br := sanitize.Public(d.Body)
	if tr.Withheld || br.Withheld {
		return "", "", "live_reference", nil
	}
	if _, rules := r.Redact.String(title + "\n" + body); len(rules) > 0 {
		return "", "", "redacted", nil
	}
	for _, text := range []string{title, body} {
		page, err := r.gh(ctx).RenderMarkdown(ctx, text)
		if err != nil {
			return "", "", "", fmt.Errorf("render proposed issue: %w", err)
		}
		if proposeRenderedLive.MatchString(page) {
			return "", "", "live_reference", nil
		}
	}
	body += fmt.Sprintf("\n\n---\nProposed by upkeep routine `%s` ([the room](%s/r/%s)). Apply `factory/ready` to implement this proposal.",
		name, strings.TrimSuffix(cfg.RoomsURL, "/"), t.Status.RoomRef)
	return title, body, "", nil
}
