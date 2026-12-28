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

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/decision"
	"github.com/Smana/maku/internal/factory/filefence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/meaning"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/hardening"
)

// mergedOutcome is the outcome of a merge the merger App did not make (D23): agent_merged when the
// agents App made it (PR12, logged at error level), by_hand_merged on a by-design path,
// human_merged when a maintainer approved the merged head, else bypass_merged.
func (r *Reconciler) mergedOutcome(cfg *config.Config, t *v1alpha1.Task, pr forge.PR) string {
	if cfg.AgentsLogin != "" && forge.SameLogin(pr.MergedBy, cfg.AgentsLogin) {
		r.log().Error("the agents App merged a pull request: an agent token merged past the factory's own merge",
			"task.id", t.Name, "pr", pr.Number, "merged_by", pr.MergedBy, "merge_commit", pr.MergeCommitSHA)
		return "agent_merged"
	}
	ref := t.Status.PullRequest
	switch {
	case byDesignReasons[t.Status.Reason] || (ref != nil && byDesignReasons[ref.HandedOffReason]):
		return "by_hand_merged"
	case approvedMergedHead(r.repo(cfg, t), pr):
		return "human_merged"
	}
	return "bypass_merged"
}

// awaitingCI is §4's merge gate: §5.1's rule decides the pull request, and a decided "arm"
// merges it now at the head that was decided (R52). A maintainer's Request changes is honoured
// here as it is in AwaitingHuman (Δ5): the gate's wait must not silence a review.
func (r *Reconciler) awaitingCI(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	n := t.Status.PullRequest.Number
	pr, err := r.readPR(ctx, t)
	if err != nil {
		return err
	}
	headKey := t.Spec.Repository + "@" + pr.HeadSHA
	defer func() {
		if t.Status.Phase != v1alpha1.PhaseAwaitingCI { // decided, expired, or merged by hand: the wait is over
			r.diffs.drop(headKey)
		}
	}()
	if err := r.settleEnded(ctx, cfg, t, pr); err != nil {
		return err
	}
	switch pr.State {
	case "MERGED": // a maintainer merged it through the bypass…
		if !forge.SameLogin(pr.MergedBy, r.repo(cfg, t).Merge.MergerLogin) {
			if err := r.mergedHumanCommits(ctx, cfg, t, pr); err != nil {
				return err
			}
			t.Status.PullRequest.MergedBy, t.Status.PullRequest.MergeCommitSHA = pr.MergedBy, pr.MergeCommitSHA
			noteMergedHead(t, pr)
			// R41: a human merge records when, so it counts in the class's breaker window.
			now := r.mergedAt(pr)
			t.Status.PullRequest.MergedAt = &now
			class, outcome := classOf(t), r.mergedOutcome(cfg, t, pr)
			r.countMerge(ctx, t, class, outcome)
			r.handedOffMerged(ctx, t, "human")
			r.recordMerged(ctx, t, pr, "human")
			return r.end(ctx, cfg, t, v1alpha1.PhaseDone, "merged")
		}
		// …or our own merge landed but its write was lost: it verifies like the auto-merge it is.
		r.to(t, v1alpha1.PhaseAutoMerging, "")
		return r.autoMerging(ctx, cfg, t)
	case "CLOSED":
		class := classOf(t)
		record(ctx, func(ctx context.Context) { r.Metrics.PROutcome(ctx, class, "closed") })
		return r.end(ctx, cfg, t, v1alpha1.PhaseClosed, "pr_closed")
	}
	if escalated, err := r.checkDeclaredFiles(ctx, cfg, t); err != nil || escalated {
		return err
	}
	r.countApproves(ctx, cfg, t, pr)
	policy := r.gatePolicy(cfg, r.repo(cfg, t), t.Spec.Repository) // stage 4: one read for the pass
	// An adopted pull request is Renovate's: a maintainer's veto is the gate's changes_requested
	// hand-off, never a revision run.
	if rvs := r.changesRequested(cfg, t, pr); len(rvs) > 0 && !adoptedTask(t) {
		return r.revise(ctx, cfg, t, pr, rvs)
	}
	if adoptedTask(t) && (!policy.on || policy.err == nil) && !gateOf(r.repo(cfg, t), t.Spec.PredictedClass).Adopted() {
		// The class was removed, renamed or lost its author: there is no gate to decide this pull
		// request by, and no room to ask (an adopted Task never had one).
		r.to(t, v1alpha1.PhaseAwaitingHuman, "class_mismatch")
		narrateLater(t, narrate.WaitingForHuman(t, "class_mismatch"))
		return nil
	}
	if !cfg.NeedsMerger() {
		reason := "merge_gate_off"
		switch {
		case draftModeMismatch(t, pr):
			reason = "draft_mode_mismatch"
		case pr.Draft:
			reason = "draft_pr"
		}
		// No class is live or in shadow, so the factory may hold no merger key: there is no gate to
		// read. A maintainer owns the pull request, as in any other hand-off.
		r.to(t, v1alpha1.PhaseAwaitingHuman, reason)
		narrateLater(t, narrate.WaitingForHuman(t, reason))
		return nil
	}
	checks, err := r.merger(ctx).PullRequestChecks(ctx, n)
	if err != nil {
		return err
	}
	paused, err := r.paused(ctx, cfg, r.repo(cfg, t), t.Spec.PredictedClass)
	if errors.Is(err, errLedgerTruncated) {
		r.to(t, v1alpha1.PhaseAwaitingHuman, "ledger_truncated")
		narrateLater(t, narrate.WaitingForHuman(t, "ledger_truncated"))
		return nil
	}
	if err != nil {
		return err
	}
	today, err := r.armedToday(ctx, cfg, r.repo(cfg, t))
	if err != nil {
		return err
	}
	classToday, err := r.armedTodayOf(ctx, cfg, r.repo(cfg, t), t.Spec.PredictedClass)
	if err != nil {
		return err
	}
	shadowWaited := r.shadowWaited(cfg, t, checks)
	in := ArmInputs{PR: pr, Checks: checks, Task: t, Cfg: cfg, Now: r.Now(), ArmedToday: today, ClassArmedToday: classToday, Paused: paused,
		NotOwned: r.Owned == nil || !r.Owned(t.Spec.Repository), ShadowWaitOver: shadowWaited >= shadowWaitMax}
	byDiff := !selectsOne(r.repo(cfg, t).Classes, t)
	if byDiff { // MR1: every candidate's breaker and day, so the strictest that holds is capped on its own
		in.PausedByClass, in.ArmedByClass, err = r.candidateCounts(ctx, cfg, r.repo(cfg, t), policy, t)
		if errors.Is(err, errLedgerTruncated) {
			r.to(t, v1alpha1.PhaseAwaitingHuman, "ledger_truncated")
			narrateLater(t, narrate.WaitingForHuman(t, "ledger_truncated"))
			return nil
		}
		if err != nil {
			return err
		}
	}
	if in.Integration, err = r.integrationGate(ctx, t, pr.HeadSHA); err != nil {
		return err
	}
	cl := gateOf(r.repo(cfg, t), t.Spec.PredictedClass)
	adopted := cl.Adopted()
	if adopted && CIState(checks, requiredFor(r.repo(cfg, t), t)) == "SUCCESS" {
		// Read once, before any decision that could arm or shadow: the evidence never passes unread.
		if in.Adoption, err = r.adoption(ctx, t, pr, cl); err != nil {
			return err
		}
	}
	if !adopted && CIState(checks, requiredFor(r.repo(cfg, t), t)) == "SUCCESS" {
		// An adopted task has no room and no run (M12): the head is the pull request's, as read.
		// R02/R03: the rule can only speak about a commit the room reported and the verifiers
		// approved. Neither read matters while CI decides on its own, so they wait for green.
		in.ReportedHead, err = r.reportedHead(ctx, t)
		if err != nil {
			return err
		}
		in.Verifiers = verifiers(t)
		if r.repo(cfg, t).Merge.ApproveToMerge { // row 3 binds an approval to the head's push (AM1)
			in.HeadPushedAt = r.headPushedAt(ctx, pr)
			if r.repo(cfg, t).Merge.ApprovalReuse != nil {
				in.Reuse = r.readReuse(ctx, cfg, t, pr, policy)
			}
		}
		if c := t.Status.Contract; c != nil {
			// Row 2c: one compare per decision, read once CI is green. A head that is not the contract's
			// descendant (a rebase), or too many files to list, changed every contract file: fail closed.
			files, err := r.merger(ctx).ChangedFiles(ctx, c.Commit, pr.HeadSHA)
			switch {
			case errors.Is(err, forge.ErrNotDescendant), errors.Is(err, forge.ErrDiffTooLarge):
				files = c.Files
			case err != nil:
				return err
			}
			in.Contract = ContractRead{Read: true, Changed: files}
		}
	}
	d := decideUnder(in, policy)
	evaluated := d // the evaluator's own decision, before the rows read after it, for dual evaluation
	proofRead := false
	decideOn := func(diff parsedDiff) error {
		in.setDiff(diff)
		if p := policy.proofClass(r.repo(cfg, t), t.Spec.PredictedClass); p != nil && !proofRead {
			read, err := r.readProof(ctx, t, p, checks, pr)
			if err != nil {
				if !r.proofWaitOver(cfg, t, policy, in.ShadowWaitOver) {
					return err
				}
				r.log().Warn("the rendered proof stays unreadable: handing off", "task.id", t.Name, "head", pr.HeadSHA, "err", err)
				read = ProofRead{Check: p.Check, Failed: true}
			}
			in.Proof, proofRead = read, true // once a pass, also when an arm reads its diff again
		}
		if r.grantsOn(cfg) && needsGrantsUnder(in, cfg, policy) {
			// Stages 4 and 5, and B13 under central authority: the grants of the deciding
			// class(es) are read here, immediately before the decision, under their resolved hashes.
			r.readGrantsUnder(ctx, cfg, t, &in, policy)
		}
		d = decideUnder(in, policy)
		evaluated = d
		return nil
	}
	// The diff is read late, once the rows no policy changes hold: it costs 2N+1 API calls. The first
	// pass held the policies' conditions on it vacuously, so every decision one of them made, a pause,
	// a cap or a wait included, is made again on the diff itself (MS3). Every arm reads it too, whatever
	// the class declares: no head that touches .agents/skills/ merges on any path (D22), a maintainer's
	// approval with policy-bot on included. On an approval the diff decides the paths no approval covers
	// only (skill, upkeep, and without policy-bot a gate path: S9, D11); the approval itself is never
	// re-judged on it (AM1).
	readsDiff, whole := d.Judged || d.Verdict == "arm", false // whole: read, contents included
	if diff, kept := r.diffs.get(headKey); readsDiff && kept {
		if err := decideOn(diff); err != nil {
			return err
		}
		whole = true
		readsDiff = d.Verdict == "arm" // an arm decides on a diff read in its own pass, never on a kept one
	}
	if readsDiff {
		diff, ferr := r.merger(ctx).Diff(ctx, "main", pr.HeadSHA)
		whole = ferr == nil
		if (errors.Is(ferr, forge.ErrDiffTooLarge) || errors.Is(ferr, forge.ErrNotAFile)) && d.Verdict == "arm" && d.Reason == "maintainer_approved" {
			// Final review I1: an approval arms on the human's judgement of a diff too large to
			// compare, or holding a file the contents API cannot inline (over 1 MB, a symlink, a
			// submodule), which the class's diff_unreadable hand-off asked the maintainer to inspect.
			// The paths no approval covers are still read, on GitHub's list of the pull request's
			// files (3,000 at most, renames' old paths included); a list cut there is no proof of none.
			diff.Files, ferr = r.listedFiles(ctx, pr.Number)
		}
		switch {
		case errors.Is(ferr, forge.ErrDiffTooLarge):
			// A compare at GitHub's 300-file cap may hide files: hand it off, as the gate does.
			d = undecided(in, d, "patch_too_large", byDiff)
		case errors.Is(ferr, forge.ErrNotAFile):
			d = undecided(in, d, "diff_unreadable", byDiff)
		case ferr != nil:
			return ferr
		default:
			read := parsed(diff)
			if err := decideOn(read); err != nil {
				return err
			}
			if whole && d.Verdict == "wait" {
				r.diffs.put(headKey, read) // the next pass asks again in seconds
			}
		}
	}
	// D18: before asking for an approval, the paths no approval covers decide; the list of the
	// pull request's files is enough (renames' old paths included). Unreadable, the approval-time
	// check still holds.
	if d.Verdict == "human" && r.approvalReturns(cfg, t, d.Reason) {
		probe, ferr := in, error(nil)
		if !in.DiffRead {
			probe.Stats, ferr = r.listedFiles(ctx, pr.Number)
			probe.DiffRead = true
		}
		if ferr == nil {
			d = byHandUpFront(d, probe, r.repo(cfg, t), gateOf(r.repo(cfg, t), t.Spec.PredictedClass).ProtectedFiles)
		} else {
			r.log().Warn("pull request files unreadable: the by-hand paths are read at approval", "task.id", t.Name, "pr", pr.Number, "err", ferr)
		}
	}
	if d.Verdict == "arm" && !in.DiffRead {
		// Fail closed (D22): an arm on a diff it never read could merge a skill. The read above
		// makes this unreachable; it stays so no later path can arm past it.
		d = ArmDecision{Verdict: "human", Reason: "diff_unreadable", Matched: d.Matched, Rows: d.Rows}
	}
	if adopted && d.Reason == "push_unrecorded" && r.pushRecordWait(t, pr) {
		// GitHub records a push a little after it lands: wait for the head's, then hand off.
		d = ArmDecision{Verdict: "wait", Reason: "push_unrecorded", Matched: d.Matched}
	}
	if !adopted && (d.Verdict == "arm" || d.Verdict == "shadow" || len(d.Shadows) > 0) {
		// #82: R02 and R03 pass on a human's push the agent pulled and pushed on top of, before the
		// first gate or during a revision run. Only who moved the branch tells it apart, as on a CI
		// fix (humanCommit), so every path into a merge reads it, and every shadow record of one.
		pushed, err := r.factoryPushed(ctx, cfg, t, pr.HeadSHA)
		if err != nil {
			return err
		}
		if pushed == pushUnrecorded && r.Now().Before(pushDeadline(t)) {
			r.log().Info("the head's push is not recorded yet: waiting", "task.id", t.Name, "head", pr.HeadSHA)
			return nil
		}
		d = provenance(d, adopted, pushed)
	}
	if d.Verdict == "arm" && closesParent(t, pr.Body) { // a part closes its own issue only: the parent closes with the last part
		d = ArmDecision{Verdict: "human", Reason: "closes_parent", Matched: d.Matched, Rows: d.Rows}
	}
	if d.Verdict == "arm" && d.Reason == "maintainer_approved" && whole {
		// The approval has decided. What each shadow policy would have done is its evidence: judged
		// here, for the record only.
		d.Shadows = shadowsOnApproval(in, policy)
	}
	if d, err = r.audited(ctx, cfg, r.repo(cfg, t), in, policy, d); err != nil { // CS4: the last row before the merge
		return err
	}
	// D11: an arm's success is posted last, after every check that can still hold it and
	// immediately before the merge call; every other decision is posted now, on agent pull requests
	// only (owner ruling). An adopted pull request gets the merger's success alone, just before its
	// merge, so the status is accurate whether or not the gate's ruleset lets the merger bypass it.
	armStatus := r.repo(cfg, t).Merge.PostsGateStatus()
	gateStatus := armStatus && !adopted
	if gateStatus && d.Verdict != "arm" {
		_ = r.postGateStatus(ctx, t, pr.HeadSHA, checks, d)
	}
	if reason := policy.loadError(); reason != "" {
		record(ctx, func(ctx context.Context) { r.Metrics.PolicyLoadError(ctx, t.Spec.Repository, reason) })
	}
	// A wait names its policy too: a maintainer may merge before it ends.
	t.Status.PullRequest.Policy = decidedPolicy(in, policy, d, byDiff, whole)
	if d.Verdict != "wait" {
		r.diffs.drop(headKey)
		class, verdict, reason := classOf(t), d.Verdict, cmp.Or(d.Reason, "armed")
		record(ctx, func(ctx context.Context) { r.Metrics.MergeDecision(ctx, class, verdict, reason) })
		if d.ReuseOutcome != "" {
			rule, outcome := d.ReuseRule, d.ReuseOutcome
			record(ctx, func(ctx context.Context) { r.Metrics.ApprovalReuse(ctx, rule, outcome) })
		}
		for _, candidate := range strings.Split(d.Rows.Considered, ",") {
			name, refusal, ok := strings.Cut(candidate, ":")
			if ok && name != "" && refusal != "" {
				record(ctx, func(ctx context.Context) { r.Metrics.PolicyConsidered(ctx, t.Spec.Repository, name, refusal) })
			}
		}
		for _, sh := range d.Shadows { // MR1: each shadow policy that held is a decision of its own
			name, reason := sh.Name, sh.Reason
			record(ctx, func(ctx context.Context) { r.Metrics.MergeDecision(ctx, name, "shadow", reason) })
		}
		r.dual(ctx, cfg, t, in, evaluated, &d)
		r.log().Info("merge decision", "task.id", t.Name, "head", pr.HeadSHA, "verdict", d.Verdict, "reason", reason, "rows", d.Rows)
	}
	if !adopted && (d.Verdict == "wait" || d.Verdict == "ci_red" || d.Verdict == "ci_cancelled") {
		// No merge call follows: an approval of this head binds now, so the head a fix run or a
		// re-run pushes on top of it is judged by the reuse rules rather than read stale.
		r.bindHeadApproval(ctx, cfg, t, pr)
	}
	switch d.Verdict {
	case "wait":
		b := r.repo(cfg, t).Merge.AwaitingCIBound()
		if b > 0 && d.Reason == "release_age_pending" {
			// A release-age status posted PENDING is the adopted author's stability window running, not a
			// check that never reported: it outlasts the CI bound, up to its own (releaseAgeWaitMax).
			// A status never posted is unreported and keeps the CI bound.
			if state, _ := in.Checks.StatusOf(cl.ReleaseAgeCheck); state == "PENDING" {
				b = max(b, releaseAgeWaitMax)
			}
		}
		waiting := d.Matched // the policy whose check is pending; a required check names none
		if waiting == "" && !byDiff {
			waiting = t.Spec.PredictedClass
		}
		judged := policy.class(r.repo(cfg, t), waiting)
		// MS6: a task decided on its one shadow policy has no other to go to. A release age is a
		// stability window, not a check that never reported: it keeps its own bound.
		shadowOver := in.ShadowWaitOver && (d.Reason == "holdout_pending" || d.Reason == reasonProofPending) && !judged.Live
		if t.Status.PhaseSince != nil && (shadowOver || b > 0 && d.Reason != reasonIntegrationPending && d.Reason != reasonApprovalSettling && r.Now().Sub(t.Status.PhaseSince.Time) >= b) {
			// #182: a check that never reports (a typo in a holdout, a workflow not set up) must not
			// hold the task silently. Nothing merged: the hand-off says what is missing (MS7).
			t.Status.PullRequest.HeadSHA = pr.HeadSHA
			waited := r.Now().Sub(t.Status.PhaseSince.Time) // before to: it restarts PhaseSince
			if shadowOver {
				waited = shadowWaited
			}
			var missing []string
			if d.Reason != reasonPolicyUnavailable { // no policy was read, so none waits on a check
				missing = unreported(in, judged)
			}
			ev := narrate.WaitExpired(t, waited, missing, d.Reason)
			r.to(t, v1alpha1.PhaseAwaitingHuman, "ci_wait_expired")
			narrateOn(t, pr.Number, ev)
			return nil
		}
		t.Status.Reason = d.Reason
		return nil
	case "ci_red", "ci_cancelled":
		if adopted {
			// R45, L15: the pull request is another author's and nothing of the factory's runs on
			// it: no fix run, no re-run of its CI. A maintainer or its author takes it from here.
			t.Status.PullRequest.HeadSHA = pr.HeadSHA
			r.to(t, v1alpha1.PhaseAwaitingHuman, d.Reason)
			narrateOn(t, pr.Number, r.withRecord(cfg, narrate.WaitingForHuman(t, d.Reason), t, d, pr.HeadSHA))
			return nil
		}
		if d.Verdict == "ci_red" {
			return r.fixCI(ctx, cfg, t, pr, checks)
		}
		return r.rerunCancelled(ctx, cfg, t, pr, checks)
	case "escalate": // R42: nothing the factory may fix
		narrateOn(t, pr.Number, r.withRecord(cfg, narrate.WaitingForHuman(t, d.Reason), t, d, pr.HeadSHA))
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, d.Reason)
	case "human":
		if !byDiff && d.Matched != "" && d.Matched != t.Spec.PredictedClass {
			pred, matched := t.Spec.PredictedClass, d.Matched
			record(ctx, func(ctx context.Context) { r.Metrics.ClassMismatch(ctx, pred, matched) })
		}
		// R02 held before verdict_stale: the head is the factory's, so there is nothing for a human
		// to judge yet, only a verdict of this head to get (N1).
		if d.Reason == "verdict_stale" && t.Status.GateReentries < maxGateReentries &&
			r.nextVerifier(cfg, t, "implementer") != "" && !r.engagedSince(cfg, t, pr, t.Status.PhaseSince) {
			r.backToGate(cfg, t, d.Reason, "rereview_verdict_stale", pr.HeadSHA)
			return nil
		}
		t.Status.PullRequest.HeadSHA = pr.HeadSHA // what reenter holds the hand-off to
		r.onSkillRequestPR(ctx, t, false)         // the reference check at the head shown for review (R8)
		r.to(t, v1alpha1.PhaseAwaitingHuman, d.Reason)
		ev := r.handOff(cfg, t, d.Reason, adopted)
		if d.Reason == reasonAuditSample {
			ev = narrate.Audit(t, d.Matched, cfg.MergeGuardrails.Audit(), !adopted && r.approvalMerges(cfg, t, d.Reason))
		}
		if !adopted {
			lines := r.lookFirst(ctx, t, pr.Number, in.Stats, in.DiffRead)
			r.lookFirsts.set(t.Name, pr.HeadSHA, lines)
			ev = withLookFirst(ev, formatLookFirst(lines))
		}
		narrateOn(t, pr.Number, r.withRecord(cfg, ev, t, d, pr.HeadSHA))
		return nil
	case "shadow": // R32: the decision is recorded and narrated; a maintainer merges or closes
		d.Rows = r.shadowProgress(ctx, cfg, t, d)
		r.to(t, v1alpha1.PhaseAwaitingHuman, d.Reason)
		// The head judged is the head an approval must be of to return the task (AM2); for an adopted
		// task (R46), the head awaitingHuman compares with Renovate's next push.
		t.Status.PullRequest.HeadSHA = pr.HeadSHA
		if adoptedTask(t) {
			t.Status.PullRequest.DecidedHeadSHA = pr.HeadSHA
			narrateOn(t, pr.Number, r.withRecord(cfg, narrate.WouldArmAdopted(t, cl, r.sentence(cfg, t, d.Matched), d.Matched, pr.HeadSHA, d.Paused, d.Capped, d.Rows.Clean, d.Rows.Minimum), t, d, pr.HeadSHA))
			return nil
		}
		ev := narrate.WouldArm(t, r.sentence(cfg, t, d.Matched), d.Matched, pr.HeadSHA, d.Paused, d.Capped, d.Rows.Clean, d.Rows.Minimum)
		if !adopted {
			lines := r.lookFirst(ctx, t, pr.Number, in.Stats, in.DiffRead)
			r.lookFirsts.set(t.Name, pr.HeadSHA, lines)
			ev = withLookFirst(ev, formatLookFirst(lines))
		}
		narrateOn(t, pr.Number, r.withRecord(cfg, ev, t, d, pr.HeadSHA))
		return nil
	}
	if held, err := r.integrationRecheck(ctx, t, pr.HeadSHA, &d); held || err != nil { // MR9: the decision-to-call race
		if gateStatus && err == nil {
			_ = r.postGateStatus(ctx, t, pr.HeadSHA, checks, d)
		}
		return err
	}
	if !r.grantHolds(ctx, cfg, t, d) { // merge policy stage 5: the grant read again before the call (MP12, MP13)
		d = ArmDecision{Verdict: "human", Reason: reasonApprovalRequired, Matched: d.Matched, Rows: d.Rows}
		d.Rows.Grant = ""
		if gateStatus {
			_ = r.postGateStatus(ctx, t, pr.HeadSHA, checks, d)
		}
		t.Status.PullRequest.HeadSHA = pr.HeadSHA
		r.to(t, v1alpha1.PhaseAwaitingHuman, d.Reason)
		narrateOn(t, pr.Number, r.withRecord(cfg, r.handOff(cfg, t, d.Reason, adopted), t, d, pr.HeadSHA))
		return nil
	}
	if held, err := r.preMergeRecheck(ctx, cfg, t, pr, in, &d, gateStatus, adopted); held || err != nil {
		return err
	}
	var reuseEv *narrate.Event
	if d.Reason == "maintainer_approved" && d.Rows.Reuse != "" && t.Status.PullRequest.Approval != nil {
		ev := narrate.ApprovalReused(t, d.Approver, t.Status.PullRequest.Approval.Commit, pr.HeadSHA, d.ReuseRule, filefence.Paths(in.Reuse.Delta))
		if !slices.Contains(t.Status.Narrated, ev.Key) &&
			!slices.ContainsFunc(t.Status.Outbox, func(o v1alpha1.Narration) bool { return o.Key == ev.Key }) {
			reuseEv = &ev
		}
	}
	// The decided head, pinned: GitHub checks it at merge time, so a push that landed since the
	// read refuses the merge (409) and the new head is decided again — never merged on this
	// decision (SC-14). A merge GitHub does not allow as it stands (405) is a human's to fix.
	if armStatus { // D11: a success that cannot be posted is no merge: the next pass tries again
		if err := r.postGateStatus(ctx, t, pr.HeadSHA, checks, d); err != nil {
			return err
		}
	}
	if err := r.merger(ctx).Merge(ctx, pr.NodeID, pr.HeadSHA); err != nil {
		// Persist a fresh approval binding even when the merge did not land (e.g. conflict or
		// moved head) so a subsequent descendant push can evaluate approval reuse against it.
		if d.Reason == "maintainer_approved" && d.Rows.Reuse == "" && d.Approver != "" {
			bindApproval(t.Status.PullRequest, d.Approver, d.ApprovalReviewID, pr.HeadSHA, r.Now())
		}
		switch {
		case errors.Is(err, forge.ErrHeadMoved):
			if armStatus {
				r.withdrawGateStatus(ctx, t, pr.HeadSHA, ArmDecision{Verdict: "wait", Reason: "head_moved", Matched: d.Matched})
			}
			r.to(t, v1alpha1.PhaseAwaitingCI, "head_moved")
			return nil
		case errors.Is(err, forge.ErrMergeConflict) && !adoptedTask(t) && r.fixRunsLeft(cfg, t):
			if armStatus {
				r.withdrawGateStatus(ctx, t, pr.HeadSHA, ArmDecision{Verdict: "wait", Reason: "not_mergeable", Matched: d.Matched})
			}
			return r.rebase(ctx, cfg, t, pr)
		case errors.Is(err, forge.ErrNotMergeable):
			if armStatus {
				r.withdrawGateStatus(ctx, t, pr.HeadSHA, ArmDecision{Verdict: "human", Reason: "not_mergeable", Matched: d.Matched})
			}
			r.to(t, v1alpha1.PhaseAwaitingHuman, "not_mergeable")
			narrateOn(t, pr.Number, r.withRecord(cfg, narrate.WaitingForHuman(t, "not_mergeable"), t, d, pr.HeadSHA))
			return nil
		default:
			if armStatus {
				r.withdrawGateStatus(ctx, t, pr.HeadSHA, ArmDecision{Verdict: "wait", Reason: "merge_failed", Matched: d.Matched})
			}
			return err
		}
	}
	base := t.DeepCopy()
	base.Status.PullRequest.Policy = "" // the policy merged under, never "", rides with the merge's write (MR1)
	ref := t.Status.PullRequest
	ref.HeadSHA, ref.DecidedHeadSHA = pr.HeadSHA, pr.HeadSHA
	if d.Reason == "maintainer_approved" {
		// AM1: a human judged it. Outside the caps (no ArmedAt), Done once merged, never reverted
		// on main_red; the approval is the record.
		ref.MergedHow, ref.ApprovedBy = "approved", d.Approver
		if d.Rows.Reuse == "" && d.Approver != "" {
			bindApproval(ref, d.Approver, d.ApprovalReviewID, pr.HeadSHA, r.Now())
		} else if reuseEv != nil && ref.Approval != nil {
			ref.Approval.Reused++
		}
	} else {
		armed := metav1.NewTime(r.Now())
		ref.ArmedAt, ref.MergedHow = &armed, "class"
		r.grantUsed(ctx, cfg, t, ref, d, pr.HeadSHA)
	}
	r.to(t, v1alpha1.PhaseAutoMerging, "")
	ev := r.withRecord(cfg, narrate.Armed(t, r.sentence(cfg, t, cmp.Or(d.Matched, t.Spec.PredictedClass)), d.Matched), t, d, pr.HeadSHA)
	if ref.MergedHow == "approved" {
		ev = r.withRecord(cfg, narrate.ArmedByApproval(t, d.Approver, r.repo(cfg, t).Merge.UsesPolicyBot()), t, d, pr.HeadSHA)
	}
	// A failed patch leaves the pass's own write to carry the decision: the narration rides with it.
	err = r.decidedWrite(ctx, t, base)
	if reuseEv != nil {
		narrateOn(t, pr.Number, *reuseEv)
	}
	narrateOn(t, pr.Number, ev)
	return err
}

// decidedWrite writes what an irreversible GitHub action decided the moment GitHub took it (N6): a
// merge or a revert cannot be undone, so it must not ride on the pass's status write. A conflict
// there drops the whole pass, and the replay, finding the pull request merged by the merger in
// AwaitingCI, took an approved merge for a class's auto-merge (factory/auto-merged, Verifying,
// revertable on main_red), or opened a second revert. The write is a merge patch of the decided
// fields only, without the resourceVersion, so it lands on whatever another write made of the task
// meanwhile and keeps that write. t comes back as the server holds it, so the pass's own write that
// follows does not conflict; the pass's handled entries are carried over (an approval countApproves
// counted before the decision), and the pass's effects run now: what caused them is written or
// rides on t.
func (r *Reconciler) decidedWrite(ctx context.Context, t, base *v1alpha1.Task) error {
	handled := slices.Clone(t.Status.Handled)
	if err := r.Client.Status().Patch(ctx, t, client.MergeFrom(base)); err != nil {
		return err
	}
	for _, id := range handled {
		if !slices.Contains(t.Status.Handled, id) {
			t.Status.Handled = append(t.Status.Handled, id)
		}
	}
	if fx, ok := ctx.Value(effectsKey{}).(*effects); ok {
		for _, f := range fx.after {
			f(ctx)
		}
		fx.after = nil
	}
	return nil
}

// shadowProgress adds the policy's promotion minimum and, when cached evidence is available, the
// clean count this pull request would reach if a maintainer merges it unchanged.
func (r *Reconciler) shadowProgress(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, d ArmDecision) decision.Rows {
	rows := d.Rows
	rows.Minimum = r.repo(cfg, t).Classes[d.Matched].MinClean(d.Matched)
	if r.CleanDecisions != nil {
		if clean, ok := r.CleanDecisions(ctx, t.Spec.Repository, d.Matched); ok {
			rows.Clean = clean + 1
		}
	}
	return rows
}

// withRecord (with the MergePolicy generation of cfg, D5) appends the decision's record (AM8) to the comment that narrates it: the hand-off,
// the would-arm or the arm. It is a marker line of its own (R-m11), so the event's marker, and the
// tally that reads it, are unchanged.
func (r *Reconciler) withRecord(cfg *config.Config, ev narrate.Event, t *v1alpha1.Task, d ArmDecision, head string) narrate.Event {
	class := recordClass(r.repo(cfg, t), t, d)
	classes := r.repo(cfg, t).Classes
	p := r.gatePolicy(cfg, r.repo(cfg, t), t.Spec.Repository)
	if p.on {
		classes = snapClasses(p.snap.Classes)
	}
	r.recordVersion(cfg, t, p, class, &d.Rows)
	details := narrate.DecisionDetails(d.Rows, classes)
	if missing := missingStagesOf(t, d, class, classes, head); missing != "" {
		if details != "" {
			details += "; "
		}
		details += missing
	}
	if d.Detail != "" {
		label := "Paused: " + d.Detail
		if d.Reason == "approval_stale" {
			label = "Approval reuse refused: " + d.Detail
		}
		if details == "" {
			details = label
		} else {
			details += "; " + label
		}
	}
	t.Status.PullRequest.Decision = details
	if details != "" {
		ev.Body += "\n\n" + details
	}
	ev.Body = decision.Inert(ev.Body) // what it quotes is no record
	d.Rows.At = r.Now()
	reason := cmp.Or(d.Reason, "armed")
	if held := (d.Verdict == "arm" && reason == "armed") || reason == "shadow_would_arm" || reason == reasonAuditSample; held && class != "" {
		d.Rows.Signal = signalOf(classes, class, t)
	}
	ev.Body += "\n\n" + decision.Marker(head, class, d.Verdict, reason, d.Rows)
	ev = ev.AtHead(t, head) // a hand-off's key names the commit its record judged
	if r.Decisions != nil && class != "" {
		r.Decisions.Record(t.Spec.Repository, class, d.Verdict, reason, r.Now(), d.Rows.Generation)
	}
	// MR1, MS5: each other shadow policy that held records its own decision under its own version, a
	// line of its own, so a maintainer's unchanged merge counts for it as for the one that decided.
	for _, sh := range d.Shadows {
		r.recordVersion(cfg, t, p, sh.Name, &sh.Rows)
		sh.Rows.At = r.Now()
		if sh.Reason == "shadow_would_arm" {
			sh.Rows.Signal = signalOf(classes, sh.Name, t)
		}
		ev.Body += "\n\n" + decision.Marker(head, sh.Name, "shadow", sh.Reason, sh.Rows)
		if r.Decisions != nil {
			r.Decisions.Record(t.Spec.Repository, sh.Name, "shadow", sh.Reason, r.Now(), sh.Rows.Generation)
		}
	}
	return ev
}

// sentence is what the repository serves under policy name, in words (correctness signals CS7): the
// decision messages print its signal line.
func (r *Reconciler) sentence(cfg *config.Config, t *v1alpha1.Task, name string) meaning.Sentence {
	if s := meaning.OfRepository(r.repo(cfg, t), name, meaning.RulesOf(cfg)); s != nil {
		return *s
	}
	return meaning.Build(meaning.Input{Name: name, Rules: meaning.RulesOf(cfg)})
}

// signalOf is the record's signal= for a decision class held on (correctness signals CS1): what
// judged its meaning, from the class that decided. A contract counts only when t ran under one.
func signalOf(classes map[string]config.Class, class string, t *v1alpha1.Task) string {
	return meaning.Record(meaning.Of(class, classes[class]), t.Status.Contract != nil)
}

// maxGateReentries bounds the returns to the gate per task: an input that flaps between a
// transient hand-off and its clearing (a policy-bot status) returns this many times, then stays
// with a human.
const maxGateReentries = 3

// byHandReasons are the hand-offs a human fixes on the pull request itself, which no approval
// returns to the gate (human path AM2): the gate would refuse them again, or GitHub would.
// changes_requested is refused while the request is outstanding only (see approvalReturn).
// human_commit_in_pr is the ninth, beyond the spec's eight: the push check reads the same head
// the same way after any approval, so only a human's merge takes it (final review I1).
// head_unreported is the tenth: row 3 refuses every approval of a head no implementer run reported,
// so an approval cannot return it; the room's report does (reenter), or a human's merge.
var byHandReasons = map[string]bool{"not_agent_authored": true, "gate_path": true, "contract_modified": true,
	"contract_check_not_run": true, "checks_truncated": true, "base_not_main": true, "not_owned": true,
	"steering_path": true, "upkeep_path": true, "skill_path": true, "skill_security": true, "foreign_trailer": true, "not_mergeable": true, "changes_requested": true, "human_commit_in_pr": true,
	"head_unreported": true, "draft_pr": true, "draft_mode_mismatch": true}

func draftModeMismatch(t *v1alpha1.Task, pr forge.PR) bool {
	if t == nil || t.Spec.Source.Kind != v1alpha1.SourceKindRoutine ||
		t.Spec.Routine == nil || t.Spec.Routine.Mode != config.RoutineModeDraft || pr.Draft {
		return false
	}
	if ref := t.Status.PullRequest; ref != nil && (ref.WasDraft || ref.HandedOffReason == "draft_pr") {
		return false
	}
	return t.Status.Reason != "draft_pr" && t.Status.Reason != "reentered_ready"
}

// handOff is the gate's hand-off comment (AM3): with approveToMerge, "approve this pull request"
// for an agents pull request an approval can merge; the bypass instructions for an adopted one and
// for the by-hand reasons, which no approval returns.
func (r *Reconciler) handOff(cfg *config.Config, t *v1alpha1.Task, reason string, adopted bool) narrate.Event {
	if !adopted && r.approvalMerges(cfg, t, reason) {
		return narrate.WaitingForApproval(t, reason)
	}
	if reason == "changes_requested" && !adopted && r.repo(cfg, t).Merge.ApproveToMerge {
		return narrate.ChangesRequested(t)
	}
	return narrate.WaitingForHuman(t, reason, r.repo(cfg, t).Merge.UsesPolicyBot())
}

// approvalReturns is whether a maintainer's approval returns t's hand-off for reason to the gate
// (AM2, AM3): approveToMerge on, an agents class, and a reason no human must fix on the pull
// request.
func (r *Reconciler) approvalReturns(cfg *config.Config, t *v1alpha1.Task, reason string) bool {
	return r.repo(cfg, t).Merge.ApproveToMerge && !gateOf(r.repo(cfg, t), t.Spec.PredictedClass).Adopted() && !byHandReasons[reason]
}

// approvalMerges is whether the approval that returns t's hand-off for reason also merges it. For
// these reasons the gate reads the same refusal again, before or after the approval, so the words ask
// for something else. The hand-off comment and the room's facts both read it, so they never disagree.
func (r *Reconciler) approvalMerges(cfg *config.Config, t *v1alpha1.Task, reason string) bool {
	switch reason {
	case "policy_absent", reasonPolicyInvalid, "merge_gate_off", "ledger_truncated", "held", "labels_truncated",
		"contract_check_unset", "ci_cancelled", "closes_parent":
		return false
	case "file_protected": // without policy-bot the approval meets gate_path (withGatePath)
		if !r.repo(cfg, t).Merge.UsesPolicyBot() {
			return false
		}
	}
	return r.approvalReturns(cfg, t, reason)
}

// approvalReturn is AM2's return: a maintainer's APPROVED review of the hand-off head, submitted
// after the hand-off and not yet handled, on a repository with approveToMerge. Once per review,
// uncounted against maxGateReentries: a human act is not a flap. countApproves already puts every
// approval's id in status.handled, so this return records the negated id (ruling R-B3). A
// changes_requested hand-off returns once no maintainer's newest review is a request for changes:
// the request is lifted, not outstanding (ruling on Task 2).
func (r *Reconciler) approvalReturn(cfg *config.Config, t *v1alpha1.Task, pr forge.PR) bool {
	rc := r.repo(cfg, t)
	why := t.Status.Reason
	if !rc.Merge.ApproveToMerge || pr.HeadSHA == "" || pr.HeadSHA != t.Status.PullRequest.HeadSHA || t.Status.PhaseSince == nil {
		return false
	}
	if byHandReasons[why] {
		if _, st := approval(ArmInputs{PR: pr}, rc); why != "changes_requested" || st == "veto" {
			return false
		}
	}
	for _, rv := range pr.Reviews {
		if rv.State == "APPROVED" && rc.IsMaintainer(rv.Author) && rv.Commit == pr.HeadSHA &&
			rv.At.After(t.Status.PhaseSince.Add(-retrySkew)) && !slices.Contains(t.Status.Handled, -rv.ID) {
			markHandled(t, -rv.ID)
			t.Status.GateReentries-- // backToGate counts one; an approval is uncounted
			r.backToGate(cfg, t, why, "reentered_approved", pr.HeadSHA)
			return true
		}
	}
	return false
}

// escalatedReturn is #628: an Escalated task's way back to the merge gate, read on each escalated
// pass. A maintainer's approval of the pull request's current head returns it as approvalReturn
// returns an AwaitingHuman task (reentered_approved, uncounted, once per review): an escalation on
// the budget or on CI leaves a correct pull request a human may still approve. A ci_red escalation
// returns once the head's required checks are green (reentered_ci_green, counted). Any other one
// stays with a human, but a maku/merge-gate still at ci_red on a green head is replaced by what is
// true: a human decides, for the escalation's reason. The current head is the gate's to judge: its
// push check hands a human's commit off as on any other pass.
func (r *Reconciler) escalatedReturn(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) (bool, error) {
	ref, why, rc := t.Status.PullRequest, t.Status.Reason, r.repo(cfg, t)
	if ref == nil || pr.State != "OPEN" || pr.HeadSHA == "" || t.Status.PhaseSince == nil || adoptedTask(t) ||
		gateOf(rc, t.Spec.PredictedClass).Adopted() || !cfg.NeedsMerger() || why == ReasonSplitProposed || why == ReasonNeedsAuthor {
		return false, nil
	}
	if rc.Merge.ApproveToMerge && !byHandReasons[why] {
		for _, rv := range pr.Reviews {
			if rv.State == "APPROVED" && rc.IsMaintainer(rv.Author) && rv.Commit == pr.HeadSHA &&
				rv.At.After(t.Status.PhaseSince.Add(-retrySkew)) && !slices.Contains(t.Status.Handled, -rv.ID) {
				markHandled(t, -rv.ID)
				ref.HeadSHA = pr.HeadSHA
				t.Status.GateReentries-- // backToGate counts one; an approval is uncounted
				r.backToGate(cfg, t, why, "reentered_approved", pr.HeadSHA)
				return true, nil
			}
		}
	}
	if why != "ci_red" && !rc.Merge.PostsGateStatus() {
		return false, nil // nothing to return and no status to refresh: no checks read
	}
	c, err := r.merger(ctx).PullRequestChecks(ctx, pr.Number)
	if err != nil {
		return false, err
	}
	if CIState(c, requiredFor(rc, t)) != "SUCCESS" {
		return false, nil
	}
	if why == "ci_red" && t.Status.GateReentries < maxGateReentries {
		ref.HeadSHA = pr.HeadSHA
		r.backToGate(cfg, t, why, "reentered_ci_green", pr.HeadSHA)
		return true, nil
	}
	if st, _ := c.StatusOf(GateStatusContext); rc.Merge.PostsGateStatus() && strings.EqualFold(st, "failure") {
		desc := c.DescriptionOf(GateStatusContext)
		if strings.HasSuffix(desc, ": "+reasonWords("ci_red")) || strings.HasSuffix(desc, ": ci_red") {
			_ = r.postGateStatus(ctx, t, pr.HeadSHA, c, ArmDecision{Verdict: "human", Reason: why})
		}
	}
	return false, nil
}

// reenter returns a transient hand-off to the merge gate (N1). A hand-off is transient when its
// reason is one the gate's inputs can clear by themselves, and, with approveToMerge, the day's cap,
// the class's pause and the audit's wait (AM5: auto_merge_cap returns on the next UTC day, class_paused once
// paused reads false, audit_pending once the audit is answered; off, all stay with a human as before the
// switch existed);
// every other one — a verdict of changes, a maintainer's review, a class rule — was a human's to
// judge, and stays theirs unless that human approves the head (AM2, approvalReturn). Even a
// transient one returns only on the head it was handed off at, while no maintainer has reviewed or
// commented since: no factory run is in flight in AwaitingHuman, so a push meanwhile is a human's,
// and a later revision must never auto-merge what a human was asked to judge. head_unreported
// returns only once the room reports that head from one of the task's implementer runs, so the
// factory pushed it (R02). verdict_stale never reaches here unless past the cap: the gate
// re-reviews it itself.
func (r *Reconciler) reenter(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) (bool, error) {
	why := t.Status.Reason
	if why == "draft_pr" {
		ref := t.Status.PullRequest
		if ref == nil || pr.Draft || pr.HeadSHA == "" || pr.HeadSHA != ref.HeadSHA {
			return false, nil
		}
		ref.WasDraft = true
		t.Status.GateReentries-- // marking Ready for review is a human gate transition, not a flap
		r.backToGate(cfg, t, why, "reentered_ready", pr.HeadSHA)
		return true, nil
	}
	if why == "held" { // MR10: only a maintainer's removal lets the next pass decide, on the held head
		if config.HasLabel(pr.Labels, LabelHold) || pr.LabelsTruncated || t.Status.GateReentries >= maxGateReentries ||
			pr.HeadSHA == "" || pr.HeadSHA != t.Status.PullRequest.HeadSHA {
			return false, nil
		}
		evs, err := r.gh(ctx).LabelHistory(ctx, pr.Number, LabelHold)
		if errors.Is(err, forge.ErrEventsTruncated) {
			return false, nil
		}
		if err != nil || len(evs) == 0 {
			return false, err
		}
		last := evs[len(evs)-1]
		rc := r.repo(cfg, t)
		if !last.Removed || !rc.IsMaintainer(last.Actor) {
			return false, nil
		}
		if r.CanWrite != nil {
			ok, err := r.CanWrite(ctx, rc.Name, last.Actor)
			if err != nil || !ok {
				return false, err
			}
		}
		r.backToGate(cfg, t, why, "reentered_unheld", pr.HeadSHA)
		return true, nil
	}
	if gateOf(r.repo(cfg, t), t.Spec.PredictedClass).Adopted() {
		// An adopted hand-off the author's next push can clear returns on that new head (the whole
		// gate decides it again, a veto and the push chain included); a diff, a fork or a veto
		// never comes back. The cap bounds the returns.
		switch why {
		case reasonAuditPending:
			return r.auditReturn(ctx, cfg, t, pr, true)
		case "human_commit_in_pr", "ci_red", "release_age_red", "push_unrecorded", reasonProofRed, reasonProofUnreadable,
			"policy_pending", "policy_absent", "ci_cancelled", "ci_wait_expired",
			"auto_merge_cap", "class_paused": // a live class's; a shadow decision meets neither (AM4)
		default:
			return false, nil
		}
		if t.Status.GateReentries >= maxGateReentries || pr.HeadSHA == "" || pr.HeadSHA == t.Status.PullRequest.HeadSHA {
			return false, nil
		}
		r.backToGate(cfg, t, why, "reentered_new_head", pr.HeadSHA)
		return true, nil
	}
	if r.approvalReturn(cfg, t, pr) {
		return true, nil
	}
	switch why {
	case "policy_pending", "policy_absent", "head_unreported", "ci_cancelled":
	case reasonAuditPending:
		return r.auditReturn(ctx, cfg, t, pr, false)
	case "auto_merge_cap", "class_paused": // AM5 is the human path's: off by default
		if !r.repo(cfg, t).Merge.ApproveToMerge {
			return false, nil
		}
	default:
		return false, nil
	}
	if t.Status.GateReentries >= maxGateReentries || pr.HeadSHA == "" || pr.HeadSHA != t.Status.PullRequest.HeadSHA ||
		r.engagedSince(cfg, t, pr, t.Status.PhaseSince) {
		return false, nil
	}
	if why == "head_unreported" {
		reported, err := r.reportedHead(ctx, t)
		if err != nil || reported != pr.HeadSHA {
			return false, err
		}
		r.backToGate(cfg, t, why, "reentered_head_reported", pr.HeadSHA)
		return true, nil
	}
	switch why {
	case "auto_merge_cap": // AM5: the day turned
		if sameUTCDay(t.Status.PhaseSince.Time, r.Now()) {
			return false, nil
		}
		r.backToGate(cfg, t, why, "reentered_day_turned", pr.HeadSHA)
		return true, nil
	case "class_paused": // AM5: the pause lifted
		paused, err := r.paused(ctx, cfg, r.repo(cfg, t), classOf(t))
		if err != nil || paused {
			return false, err
		}
		r.backToGate(cfg, t, why, "reentered_unpaused", pr.HeadSHA)
		return true, nil
	}
	c, err := r.merger(ctx).PullRequestChecks(ctx, pr.Number)
	if err != nil {
		return false, err
	}
	if why == "ci_cancelled" {
		if CIState(c, requiredFor(r.repo(cfg, t), t)) != "SUCCESS" {
			return false, nil
		}
		r.backToGate(cfg, t, why, "reentered_ci_green", pr.HeadSHA)
		return true, nil
	}
	if state, creator := c.StatusOf("policy-bot: main"); state != "SUCCESS" || !forge.SameLogin(creator, r.repo(cfg, t).Merge.PolicyBotLogin) {
		return false, nil
	}
	r.backToGate(cfg, t, why, "reentered_policy", pr.HeadSHA)
	return true, nil
}

// auditReturn is the return of what waited behind an audit (CS4), once a maintainer answered that one:
// with approveToMerge, and while no maintainer took the pull request up. It is uncounted, as an approval
// is: an answer is a human act, and many wait for the same one. Maku's own returns on the head that waited
// only. An adopted one returns on any head: its author rebases it meanwhile, and the gate decides that head
// whole.
func (r *Reconciler) auditReturn(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR, adopted bool) (bool, error) {
	rc := r.repo(cfg, t)
	if !rc.Merge.ApproveToMerge || pr.HeadSHA == "" || !adopted && pr.HeadSHA != t.Status.PullRequest.HeadSHA ||
		r.engagedSince(cfg, t, pr, t.Status.PhaseSince) {
		return false, nil
	}
	answered, err := r.auditAnswered(ctx, cfg, rc, classOf(t), pr.Number)
	if err != nil || !answered {
		return false, err
	}
	t.Status.GateReentries-- // backToGate counts one
	r.backToGate(cfg, t, t.Status.Reason, "reentered_audit_answered", pr.HeadSHA)
	return true, nil
}

// backToGate is one return to the merge gate, counted against maxGateReentries: to AwaitingCI,
// or to Queued for the first verifier when only a verdict of the head clears the hand-off. The
// reason is the status reason, which the room's facts record, and it is narrated.
func (r *Reconciler) backToGate(cfg *config.Config, t *v1alpha1.Task, why, reason, head string) {
	t.Status.GateReentries++
	next := v1alpha1.PhaseAwaitingCI
	if reason == "rereview_verdict_stale" {
		next, t.Status.NextRole = v1alpha1.PhaseQueued, r.nextVerifier(cfg, t, "implementer")
	}
	r.to(t, next, reason)
	narrateLater(t, narrate.BackToGate(t, reason, t.Status.GateReentries, r.repo(cfg, t).Merge.UsesPolicyBot()))
	r.log().Info("transient hand-off returns to the merge gate", "task.id", t.Name, "handoff", why, "reason", reason,
		"head", head, "reentries", t.Status.GateReentries)
}

// humanCommit hands a CI fix's pull request to a human when its head is not the one the room last
// reported from one of the task's implementer runs: a human pushed, and a fix on top, reviewed and
// approved by the factory, would merge that human's commit (owner: a human-authored change never
// auto-merges through the factory). A log read short of its end reports no head, so it hands off.
//
// A reported head is not enough (#74): a human's push during the fix run, pulled and pushed on by
// the agent, ends under the agent's own head. So every commit of the pull request must claim one
// of the task's implementer runs in its Agent-Run trailer (only a claim: see factoryCommits) — the
// whole list, since an agent's squash or rebase rewrites every SHA — and every push to the branch
// must be the agents App's (#76, factoryPushed): what binds the commits to the factory, since a
// human can copy a trailer but cannot push as the App without access to the agents namespace or
// the App key. The binding is to the App, not the task: the implementer's minted token is
// repository-wide, so any implementer run of any task can push as the bot, and only the trailer, a claim, narrows that to
// this task's runs. The author login is never read: it is whatever GitHub matched the commit's
// email to, which anyone can set. A merge from GitHub's "Update branch" carries no trailer and
// hands off here as it already did on its head; that stays the fail-safe side. A pull request
// past GitHub's 250 listed commits cannot be read whole, so it hands off too.
//
// It returns true when the caller must stop: the task was handed off, or GitHub has not recorded
// the head's push yet and the task waits, unchanged, for a later reconcile (pushRecordGrace).
func (r *Reconciler) humanCommit(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, head string) (bool, error) {
	factoryMade, err := r.factoryMade(ctx, t, head)
	if err != nil {
		return false, err
	}
	if factoryMade {
		pushed, err := r.factoryPushed(ctx, cfg, t, head)
		if err != nil {
			return false, err
		}
		switch {
		case pushed == pushFactory:
			return false, nil
		case pushed == pushUnrecorded && r.Now().Before(pushDeadline(t)):
			r.log().Info("the head's push is not recorded yet: waiting", "task.id", t.Name, "head", head)
			return true, nil
		}
	}
	t.Status.NextTrigger = ""
	t.Status.PullRequest.HeadSHA = head
	r.to(t, v1alpha1.PhaseAwaitingHuman, "human_commit_in_pr")
	narrateLater(t, narrate.WaitingForHuman(t, "human_commit_in_pr"))
	return true, nil
}

// factoryMade: head is the commit the room last reported from one of the task's implementer runs,
// and every commit of the pull request claims one (factoryCommits). The commits' provenance alone,
// without the push record.
func (r *Reconciler) factoryMade(ctx context.Context, t *v1alpha1.Task, head string) (bool, error) {
	reported, err := r.reportedHead(ctx, t)
	if err != nil || reported != head {
		return false, err
	}
	return r.factoryCommits(ctx, t, head)
}

// mergedHumanCommits records whether a pull request merged outside the gate's arm carries a human's
// commit, as the gate reads a CI fix: factoryMade and factoryPushed, never an author login or who
// merged. The push record is read past the branch's deletion, which usually follows a merge and is
// nobody's push; a record not yet written is not waited for, the pull request being merged. What
// cannot be proven the factory's is a human's. An adopted pull request has no run to claim its
// commits and is left as it is. The read is the evaluation's (R39): a task it does not count, with
// no profile and no mark from a parent with one, completes whatever the read says. Its answer goes to
// Edited, which only the room's facts carry.
func (r *Reconciler) mergedHumanCommits(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) error {
	ref := t.Status.PullRequest
	if ref.HumanCommits || ref.Edited || adoptedTask(t) {
		return nil
	}
	human, err := r.humanCommits(ctx, cfg, t, pr)
	if !evaluated(t) {
		if err != nil {
			r.log().Warn("cannot tell whether a person changed the pull request", "task.id", t.Name, "pr", pr.Number, "err", err)
		}
		ref.Edited = human && err == nil
		return nil
	}
	ref.HumanCommits = human && err == nil
	return err
}

func (r *Reconciler) humanCommits(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) (bool, error) {
	made, err := r.factoryMade(ctx, t, pr.HeadSHA)
	if err != nil || !made {
		return !made, err
	}
	pushed, err := r.pushedUntilDeleted(ctx, "agent/"+t.Name, []string{cfg.AgentsLogin}, pr.HeadSHA)
	return pushed != pushFactory, err
}

// evaluated: t's outcome is counted by the team evaluation, under its own profile or, for a split's
// part, its parent's (R32), as its triage marked it. Nothing is read: a part's merge must not wait
// on its parent (R39).
func evaluated(t *v1alpha1.Task) bool {
	return t.Status.Profile != nil || t.Status.Evaluated
}

// engagedSince: a maintainer reviewed or commented on the pull request after since.
func (r *Reconciler) engagedSince(cfg *config.Config, t *v1alpha1.Task, pr forge.PR, since *metav1.Time) bool {
	if since == nil {
		return true // no hand-off time to read activity against: never assume there was none
	}
	for _, rv := range pr.Reviews {
		if r.repo(cfg, t).IsMaintainer(rv.Author) && rv.At.After(since.Time) {
			return true
		}
	}
	for _, c := range pr.Comments {
		if r.repo(cfg, t).IsMaintainer(c.Author) && c.At.After(since.Time) {
			return true
		}
	}
	return false
}

// reportedHead is the commit of the latest handoff or final room event whose broker-stamped
// actor is one of the task's implementer runs (R02's input to DecideArm). A log that could not
// be read to its end reports nothing: the newest event may be past what was read, and deciding
// on a stale newest-commit is exactly what R02 refuses.
func (r *Reconciler) reportedHead(ctx context.Context, t *v1alpha1.Task) (string, error) {
	impl := implementerRuns(t)
	evs, complete, err := r.roomTail(ctx, t.Status.RoomRef, 0, briefEvent)
	if err != nil {
		return "", err
	}
	if !complete {
		return "", nil
	}
	head := ""
	for _, e := range evs {
		if !impl[e.RunID] {
			continue
		}
		if c := eventCommit(e); c != "" {
			head = c
		}
	}
	if v := vouchedHead(t); v != "" {
		return v, nil // D13: the newest implementer run stopped and the factory vouched for its head
	}
	return head, nil
}

// factoryCommits: head is among the pull request's commits, and each of them claims one of the
// task's implementer runs. The claim authenticates nothing: run IDs are public (the PR footer,
// every agent commit on the branch) and an amend or a cherry-pick keeps the trailer. factoryPushed
// is what binds the commits to the factory; the claim stays because it narrows that to this task's
// implementer runs, where the App's push identity is shared by every implementer run of any task.
func (r *Reconciler) factoryCommits(ctx context.Context, t *v1alpha1.Task, head string) (bool, error) {
	cs, err := r.gh(ctx).PullRequestCommits(ctx, t.Status.PullRequest.Number)
	if errors.Is(err, forge.ErrCommitsTruncated) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// GitHub orders the list by commit date, not ancestry, so the head is looked for, not assumed
	// last. A force-push between the two reads drops it, and hands off; a push on top adds a
	// commit, which the trailer test below then reads.
	if !slices.ContainsFunc(cs, func(c forge.Commit) bool { return c.SHA == head }) {
		return false, nil
	}
	impl := implementerRuns(t)
	return !slices.ContainsFunc(cs, func(c forge.Commit) bool { return !impl[c.Trailer("Agent-Run")] }), nil
}

// pushRecordGrace is how long after the task's last implementer run finished the gate waits for
// GitHub's activity to record the run's push; past it, an unrecorded head hands off. It is also the
// age an approval must reach before it merges: every push it could have bound to is recorded by then.
const pushRecordGrace = 2 * time.Minute

// provenance is the gate's last row on an agents pull request, after the evaluator: every move of
// its branch the factory App's (#82). An unrecorded push has waited out its deadline before this. A
// decision that stands without it, such as a cap, stands, and the shadow policies beside it record nothing.
// Simulation applies it as the gate does, so a fixture's decision includes it (MP16).
func provenance(d ArmDecision, adopted bool, pushed pushCheck) ArmDecision {
	if !adopted && (d.Verdict == "arm" || d.Verdict == "shadow") && pushed != pushFactory {
		return ArmDecision{Verdict: "human", Reason: "human_commit_in_pr", Rows: d.Rows}
	}
	if !adopted && pushed != pushFactory {
		d.Shadows = nil
	}
	return d
}

// pushCheck is factoryPushed's answer.
type pushCheck int

const (
	pushStranger   pushCheck = iota // a move not the App's, a broken chain, or a history not read whole
	pushFactory                     // every move the App's, chained from the creation to the head
	pushUnrecorded                  // the App's history so far, but the head's push not in it yet
)

// pushDeadline is when an unrecorded head stops being waited for: pushRecordGrace after the
// latest finish of the task's implementer runs; zero, so no wait, when none has finished.
func pushDeadline(t *v1alpha1.Task) time.Time {
	var last time.Time
	for _, rec := range t.Status.Runs {
		if rec.Role == "implementer" && rec.Finished != nil && rec.Finished.After(last) {
			last = rec.Finished.Time
		}
	}
	if last.IsZero() {
		return last
	}
	return last.Add(pushRecordGrace)
}

// factoryPushed: GitHub records every move of the task's branch, since its latest creation, as
// the agents App's (cfg.agentsLogin, the identity the minter mints implementer tokens as), in one
// unbroken chain from that creation to head (#76). The pusher is GitHub's record of whose
// credential moved the ref, so a commit with a copied trailer, a force-push or GitHub's "Update
// branch" by anyone else is a stranger's. The chain is what makes the read whole: a gap, or a
// history past the page cap, is a stranger's too. One case waits instead: an empty history, or
// one wholly the App's whose newest move is not yet the head — GitHub records a push a little
// after it lands. A read error is returned, as factoryCommits's is: the caller retries.
func (r *Reconciler) factoryPushed(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, head string) (pushCheck, error) {
	return r.pushedBy(ctx, "agent/"+t.Name, []string{cfg.AgentsLogin}, head)
}

// adoption reads what an adopted class's author mode decides on: the required label's newest actor, every commit's author, the head
// among them, and who pushed the branch. A list past GitHub's cap, or one without the head, is a
// stranger's. An adopted task never waits for a push to be recorded: there is no run to finish.
func (r *Reconciler) adoption(ctx context.Context, t *v1alpha1.Task, pr forge.PR, cl config.Class) (a Adoption, err error) {
	a.Read = true
	cs, err := r.gh(ctx).PullRequestCommits(ctx, t.Status.PullRequest.Number)
	switch {
	case errors.Is(err, forge.ErrCommitsTruncated):
		a.CommitAuthors = []string{""}
		return a, nil
	case err != nil:
		return a, err
	}
	for _, c := range cs {
		a.CommitAuthors = append(a.CommitAuthors, c.Author)
	}
	if !slices.ContainsFunc(cs, func(c forge.Commit) bool { return c.SHA == pr.HeadSHA }) {
		a.CommitAuthors = append(a.CommitAuthors, "") // the head is not among them: a push since
	}
	if l := cl.RequiredLabel; l != "" {
		// Oldest first: the newest event is the last. A list cut at the page cap leaves it unread.
		evs, err := r.gh(ctx).LabelEvents(ctx, pr.Number, l)
		switch {
		case errors.Is(err, forge.ErrEventsTruncated):
		case err != nil:
			return a, err
		case len(evs) > 0:
			a.LabelledBy = evs[len(evs)-1].Actor
		}
	}
	a.Pushed, err = r.pushedBy(ctx, pr.HeadRef, cl.Author.Adopt.Logins, pr.HeadSHA)
	return a, err
}

// pushRecordWaitAdopted is how long, from the head's commit time, an adopted head's push is waited
// for in GitHub's activity before the task hands off: there is no run whose finish could date it.
const pushRecordWaitAdopted = 10 * time.Minute

// pushRecordWait: still within the wait, which ends pushRecordWaitAdopted after the head's commit
// time or after the task entered AwaitingCI, whichever comes first: the committer's date is its
// own claim, and a future one must not extend the wait. No phase time, no wait.
func (r *Reconciler) pushRecordWait(t *v1alpha1.Task, pr forge.PR) bool {
	if t.Status.PhaseSince == nil {
		return false
	}
	end := pr.HeadCommittedAt.Add(pushRecordWaitAdopted)
	if since := t.Status.PhaseSince.Add(pushRecordWaitAdopted); since.Before(end) {
		end = since
	}
	return r.Now().Before(end)
}

// pushedBy is factoryPushed over any branch and any set of logins.
func (r *Reconciler) pushedBy(ctx context.Context, branch string, logins []string, head string) (pushCheck, error) {
	ps, err := r.gh(ctx).BranchActivity(ctx, branch)
	if errors.Is(err, forge.ErrActivityTruncated) {
		return pushStranger, nil
	}
	if err != nil {
		return pushStranger, err
	}
	return pushChain(ps, logins, head), nil
}

// pushedUntilDeleted is pushedBy for a branch deleted at head, as a merged pull request's usually
// is: the deletion, nobody's push, is read past when it removed the head; anything else newer than
// the head's push is a stranger's, as the chain reads it.
func (r *Reconciler) pushedUntilDeleted(ctx context.Context, branch string, logins []string, head string) (pushCheck, error) {
	ps, err := r.gh(ctx).BranchActivity(ctx, branch)
	if errors.Is(err, forge.ErrActivityTruncated) {
		return pushStranger, nil
	}
	if err != nil {
		return pushStranger, err
	}
	if len(ps) > 0 && ps[0].Type == "branch_deletion" && ps[0].Before == head {
		ps = ps[1:]
	}
	return pushChain(ps, logins, head), nil
}

// pushChain reads GitHub's record of a branch, newest first, as one unbroken chain of the logins'
// moves from its creation to head.
func pushChain(ps []forge.Push, logins []string, head string) pushCheck {
	if len(ps) == 0 {
		return pushUnrecorded
	}
	want := ps[0].After // newest first
	for _, p := range ps {
		if p.Actor == "" || !slices.ContainsFunc(logins, func(l string) bool { return forge.SameLogin(p.Actor, l) }) || p.After != want {
			return pushStranger
		}
		if p.Type == "branch_creation" {
			if ps[0].After != head {
				return pushUnrecorded
			}
			return pushFactory
		}
		want = p.Before
	}
	return pushStranger // the creation was never read
}

// implementerRuns are the IDs of the task's implementer runs.
func implementerRuns(t *v1alpha1.Task) map[string]bool {
	impl := make(map[string]bool, len(t.Status.Runs))
	for _, rec := range t.Status.Runs {
		if rec.Role == "implementer" {
			impl[rec.ID] = true
		}
	}
	return impl
}

// eventCommit is the commit a handoff or a review verdict names, "" when it names none.
func eventCommit(e envelope.Event) string {
	if e.Type == envelope.Handoff {
		var p envelope.HandoffPayload
		if json.Unmarshal(e.Payload, &p) == nil {
			return p.Commit
		}
		return ""
	}
	var p envelope.MessagePayload
	if json.Unmarshal(e.Payload, &p) == nil && p.Kind == envelope.KindReviewVerdict {
		return p.Commit
	}
	return ""
}

// verifiers are the task's reviewer run records, each carrying the head it was
// given (R03's input to DecideArm).
func verifiers(t *v1alpha1.Task) []v1alpha1.RunRecord {
	var out []v1alpha1.RunRecord
	for _, rec := range t.Status.Runs {
		if rec.Role == "reviewer" {
			out = append(out, rec)
		}
	}
	return out
}

func failing(c forge.Checks, required []string) []string {
	var out []string
	for _, x := range c.Runs {
		if x.App == forge.ActionsApp && x.State == "FAILURE" && slices.Contains(required, x.Name) && !slices.Contains(out, x.Name) {
			out = append(out, x.Name)
		}
	}
	return out
}

// rerunCancelled re-runs the cancelled required checks, up to merge.checkReruns per task, then
// hands the task to a human. A cancellation is the runner's or a concurrency group's, not the
// diff's: a fix run has nothing to change and spent 405k tokens on an empty commit (#40). The
// re-run is not a "wait": the checks read PENDING on the next pass, which is what waits.
func (r *Reconciler) rerunCancelled(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR, c forge.Checks) error {
	var ids []int64
	for _, x := range c.Runs {
		if x.App == forge.ActionsApp && x.State == "CANCELLED" && slices.Contains(requiredFor(r.repo(cfg, t), t), x.Name) {
			ids = append(ids, x.ID)
		}
	}
	if t.Status.CheckRerunsHead != pr.HeadSHA { // a new head gets a fresh budget
		t.Status.CheckReruns, t.Status.CheckRerunsHead = 0, pr.HeadSHA
	}
	if t.Status.CheckReruns >= r.repo(cfg, t).Merge.CheckReruns {
		t.Status.PullRequest.HeadSHA = pr.HeadSHA
		r.to(t, v1alpha1.PhaseAwaitingHuman, "ci_cancelled")
		narrateLater(t, narrate.WaitingForHuman(t, "ci_cancelled"))
		return nil
	}
	// Every cancelled job is tried; the first error is returned after the loop. A re-run is spent
	// only once one has gone through, so a refused call leaves the budget for the next pass.
	var first error
	done := false
	for _, id := range ids {
		if err := r.merger(ctx).RerunCheck(ctx, id); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		done = true
	}
	if done {
		t.Status.CheckReruns++
		t.Status.Reason = "ci_rerun"
	}
	return first
}

// fixCI: two fix runs, then escalate with the failure on the PR (§6.3). The allowance counts from
// the escalation step when there was one (R33); FixRuns itself keeps counting, so every repair's
// room message and narration has an id of its own.
func (r *Reconciler) fixCI(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR, c forge.Checks) error {
	names := failing(c, requiredFor(r.repo(cfg, t), t))
	r.noteFailingChecks(ctx, t, names, c.Runs)
	if t.Status.FixRuns-t.Status.FixRunsBeforeStep >= r.repo(cfg, t).Merge.FixRuns {
		narrateOn(t, pr.Number, narrate.CIExhausted(t, names))
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, "ci_red")
	}
	t.Status.FixRuns++
	var why []string
	for _, x := range c.Runs {
		if slices.Contains(names, x.Name) {
			why = append(why, fmt.Sprintf("`%s`: %s", x.Name, strings.ToLower(x.State)))
		}
	}
	narrateLater(t, narrate.CIFixing(t, pr.Number, pr.HeadSHA, why, int(t.Status.FixRuns-t.Status.FixRunsBeforeStep), int(r.repo(cfg, t).Merge.FixRuns)))
	msg := fmt.Sprintf("CI failed on %s: %s. Read the failing jobs with `gh pr checks %d`, and their logs with forge_read (target checks) if you have that tool, and fix them on the same branch.",
		pr.HeadSHA, strings.Join(names, ", "), pr.Number)
	if r.auditing(cfg, t) && cfg.Hardening.ModeFor(t.Spec.Repository) == hardening.ModeEnforce { // HR37: no gh reads
		msg = fmt.Sprintf("CI failed on %s: %s. Read the failing jobs with forge_read (target checks) and fix them on the same branch.",
			pr.HeadSHA, strings.Join(names, ", "))
	}
	if err := r.Rooms.Enqueue(ctx, t.Status.RoomRef, "ci", msg, int64(t.Status.FixRuns)); err != nil {
		return err
	}
	t.Status.NextTrigger = "ci"
	r.to(t, v1alpha1.PhaseQueued, "")
	return nil
}

// fixRunsLeft is whether the task may still start a CI fix run (merge.fixRuns, counted from the
// escalation step when there was one, R33).
func (r *Reconciler) fixRunsLeft(cfg *config.Config, t *v1alpha1.Task) bool {
	return t.Status.FixRuns-t.Status.FixRunsBeforeStep < r.repo(cfg, t).Merge.FixRuns
}

// rebase starts one run that rebases the task's branch onto main (developer review gap 7): a merge
// GitHub refused for conflicts. It spends a CI fix run, so a branch that keeps conflicting ends as
// not_mergeable with a person, as before.
func (r *Reconciler) rebase(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) error {
	t.Status.FixRuns++
	n, limit := int(t.Status.FixRuns-t.Status.FixRunsBeforeStep), int(r.repo(cfg, t).Merge.FixRuns)
	narrateLater(t, narrate.Rebasing(t, pr.Number, pr.HeadSHA, n, limit))
	msg := fmt.Sprintf("Pull request #%d conflicts with main at %s, so it cannot merge. Fetch origin, rebase agent/%s onto "+
		"origin/main, and resolve each conflict keeping both this change's intent and what main changed. Run the checks "+
		"again, then push the rebased branch.", pr.Number, pr.HeadSHA, t.Name)
	if err := r.Rooms.Enqueue(ctx, t.Status.RoomRef, "ci", msg, int64(t.Status.FixRuns)); err != nil {
		return err
	}
	t.Status.NextTrigger = "ci"
	r.to(t, v1alpha1.PhaseQueued, "")
	return nil
}

// preMergeRecheck re-reads the human-controlled pull-request state immediately before the success
// status. The policy decision is still for pr's head; a hold, base retarget, new maintainer veto or
// truncated review/label state since that decision keeps the merge with a human.
func (r *Reconciler) preMergeRecheck(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR,
	in ArmInputs, d *ArmDecision, gateStatus, adopted bool) (bool, error) {
	current, err := r.gh(ctx).PullRequest(ctx, pr.Number)
	if err != nil {
		return true, err
	}
	rc := r.repo(cfg, t)
	why := ""
	switch {
	case current.HeadSHA != pr.HeadSHA:
		why = "head_moved"
	case current.LabelsTruncated:
		why = "labels_truncated"
	case config.HasLabel(current.Labels, LabelHold):
		why = "held"
	case current.BaseRef != "main":
		why = "base_not_main"
	case current.ReviewsTruncated || slices.ContainsFunc(openChangeRequests(current.Reviews, true), func(rv forge.Review) bool {
		return rc.IsMaintainer(rv.Author)
	}):
		why = "changes_requested"
	case current.State != "OPEN":
		why = "not_mergeable"
	case d.Reason == "maintainer_approved":
		in.PR = current
		switch _, state := approval(in, rc); state {
		case "approved", "reused":
		case "settling": // approved again since the decision
			why = reasonApprovalSettling
		default:
			why = "approval_stale"
		}
	}
	// CS6: a policy's merge reads its wrong calls fresh, past the minute the breaker's read serves. A
	// maintainer's approval is no policy's, and the breaker does not hold it.
	if why == "" && d.Reason != "maintainer_approved" {
		r.dropWrong(rc)
		paused, err := r.paused(ctx, cfg, rc, d.Matched)
		if err != nil {
			return true, err
		}
		if paused {
			why = "class_paused"
		}
	}
	if why == "" {
		return false, nil
	}
	*d = ArmDecision{Verdict: "human", Reason: why, Matched: d.Matched, Rows: d.Rows}
	waits := why == "head_moved" || why == reasonApprovalSettling
	if waits {
		d.Verdict = "wait"
	}
	if gateStatus {
		if err := r.postGateStatus(ctx, t, current.HeadSHA, in.Checks, *d); err != nil {
			return true, err
		}
	}
	t.Status.PullRequest.HeadSHA = current.HeadSHA
	if waits {
		r.to(t, v1alpha1.PhaseAwaitingCI, why)
		return true, nil
	}
	r.to(t, v1alpha1.PhaseAwaitingHuman, why)
	narrateOn(t, current.Number, r.withRecord(cfg, r.handOff(cfg, t, why, adopted), t, *d, current.HeadSHA))
	return true, nil
}

// autoMerging watches the merge the decision issued. R52 armed nothing on GitHub — the merge
// either landed or did not — so there is no disarm path: an open pull request whose head moved
// never merged, and the new head is decided again from AwaitingCI.
func (r *Reconciler) autoMerging(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	pr, err := r.readPR(ctx, t)
	if err != nil {
		return err
	}
	ref := t.Status.PullRequest
	class := classOf(t)
	switch {
	case pr.State == "MERGED":
		now := r.mergedAt(pr)
		ref.MergedBy, ref.MergeCommitSHA, ref.MergedAt = pr.MergedBy, pr.MergeCommitSHA, &now
		merger := forge.SameLogin(pr.MergedBy, r.repo(cfg, t).Merge.MergerLogin)
		if merger && ref.MergedHow == "approved" {
			// AM1: the merger's merge on a maintainer's approval is a human merge in the ledger.
			if policy := countsFor(t); policy != "" {
				r.label(ctx, pr, MergedLabel(policy))
			}
			r.label(ctx, pr, ApprovedMergeLabel)
			r.countMerge(ctx, t, class, "approved_merged")
			r.handedOffMerged(ctx, t, "approved")
			r.recordMerged(ctx, t, pr, "approved")
			return r.end(ctx, cfg, t, v1alpha1.PhaseDone, "merged")
		}
		if merger {
			r.label(ctx, pr, AutoMergedLabel(class))
		}
		ref.AutoMerged = merger // AutoMerged: merged by the merger App on the class's conditions (R52)
		if !ref.AutoMerged {
			if err := r.mergedHumanCommits(ctx, cfg, t, pr); err != nil {
				return err
			}
			ref.MergedHow, ref.ApprovedBy = "", "" // a human's merge, not the merger's: nothing to revert (AM1)
			outcome := r.mergedOutcome(cfg, t, pr)
			r.countMerge(ctx, t, class, outcome)
			r.handedOffMerged(ctx, t, "human")
			r.recordMerged(ctx, t, pr, "human")
			return r.end(ctx, cfg, t, v1alpha1.PhaseDone, "merged")
		}
		r.countMerge(ctx, t, class, "auto_merged")
		r.recordMerged(ctx, t, pr, "auto")
		r.noteMerged(ctx, t)
		r.to(t, v1alpha1.PhaseVerifying, "")
	case pr.State == "CLOSED":
		record(ctx, func(ctx context.Context) { r.Metrics.PROutcome(ctx, class, "closed") })
		return r.end(ctx, cfg, t, v1alpha1.PhaseClosed, "pr_closed")
	case pr.HeadSHA != ref.HeadSHA:
		// The arm is spent: whoever merges the new head, the gate decides it again (AM1). A stale
		// "approved" would make a maintainer's later merge read as the merger's, and revertable.
		ref.MergedHow, ref.ApprovedBy = "", ""
		r.to(t, v1alpha1.PhaseAwaitingCI, "head_moved")
	}
	return nil
}

// mergerMerged: the merger made the task's merge, on the class's conditions (AutoMerged) or on a
// maintainer's approval (AM1); only such a merge is the factory's to revert.
func mergerMerged(ref *v1alpha1.PullRequestRef) bool {
	return ref.AutoMerged || ref.MergedHow == "approved"
}

// mergedAt is when the pull request merged, as GitHub says (L6): every window of the merge, the
// breaker's and the monitor's, counts from it. The factory's own clock stands in only when the
// read carries none.
func (r *Reconciler) mergedAt(pr forge.PR) metav1.Time {
	if !pr.MergedAt.IsZero() {
		return metav1.NewTime(pr.MergedAt)
	}
	return metav1.NewTime(r.Now())
}

// releaseAgeWaitMax bounds the wait on a PENDING release-age status (MC11): longer than any
// stability window a repository sets, so a status stuck pending still reaches a human.
const releaseAgeWaitMax = 7 * 24 * time.Hour

// MainState is §6.4's watch of main's CI on the merge commit: FAILURE if a watched check that ran
// failed, PENDING while one that ran is still running, else SUCCESS. A watched check that never
// ran is not failing: a path-filtered push workflow never reports on a docs merge. The marker of a
// truncated listing (D3) reads PENDING whatever is watched; a failure still wins.
func MainState(runs []forge.Check, watched []string) string {
	return mainState(runs, watched, false)
}

// verifyState is MainState for verifying, which ends merged_verified on it: a watched check absent
// from the commit's check runs reads PENDING there, not green. Right after the merge nothing has
// reported yet, and a check that never reports leaves the merge unverified past twice verifyFor
// (D1) rather than verified on nothing.
func verifyState(runs []forge.Check, watched []string) string {
	return mainState(runs, watched, true)
}

func mainState(runs []forge.Check, watched []string, absentPending bool) string {
	state := "SUCCESS"
	seen := map[string]bool{}
	for _, c := range runs {
		if c.Name == forge.CheckListTruncated {
			state = "PENDING"
			continue
		}
		if !slices.Contains(watched, c.Name) {
			continue
		}
		seen[c.Name] = true
		switch c.State {
		case "FAILURE":
			return "FAILURE"
		case "PENDING", "CANCELLED": // a cancelled check on main is not green and not red: keep watching
			state = "PENDING"
		}
	}
	if absentPending {
		for _, w := range watched {
			if !seen[w] {
				state = "PENDING"
			}
		}
	}
	return state
}

// verifying watches main's CI on the merge commit for merge.verifyFor (§6.4). Red, or a
// maintainer's factory/revert, reverts; not red for the whole window, with nothing still running,
// is done. A check cancelled on main (cancel-in-progress) or one that never finishes gives no
// verdict: past twice verifyFor the merge is done unverified (D1), which frees the task's slot and
// leaves the revert to a maintainer's factory/revert within revertWindow.
func (r *Reconciler) verifying(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	if t.Annotations[v1alpha1.AnnotationRevert] != "" {
		return r.revert(ctx, cfg, t, "revert_requested")
	}
	ref, mg := t.Status.PullRequest, r.repo(cfg, t).Merge
	runs, err := r.merger(ctx).CommitChecks(ctx, ref.MergeCommitSHA)
	if err != nil {
		return err
	}
	switch verifyState(runs, mg.VerifyChecks) {
	case "FAILURE":
		return r.revert(ctx, cfg, t, "main_red")
	case "SUCCESS":
		if ref.MergedAt != nil && r.Now().Sub(ref.MergedAt.Time) >= mg.VerifyFor.Duration {
			if err := r.keepMergeLabel(ctx, cfg, t); err != nil {
				return err
			}
			return r.end(ctx, cfg, t, v1alpha1.PhaseDone, "merged_verified")
		}
	}
	since := ref.MergedAt
	if since == nil {
		since = t.Status.PhaseSince // a status without MergedAt still has the phase's clock
	}
	if since != nil && r.Now().Sub(since.Time) >= 2*mg.VerifyFor.Duration {
		if err := r.keepMergeLabel(ctx, cfg, t); err != nil {
			return err
		}
		r.finish(ctx, cfg, t, v1alpha1.PhaseDone, "merged_unverified", narrate.MergedUnverified(t, since.Add(mg.RevertWindow.Duration)))
	}
	return nil
}

// keepMergeLabel makes sure AutoMergedLabel is on t's merge before t is done with it, since autoMerging
// waits for no label. The Task counts the merge while it lives; the breaker and the audit's count
// (CS4) then have the label alone. A failure is retried by the next pass, which still honours a revert,
// until twice verifyFor: a label GitHub refuses for good must not hold the task, and its slot, for ever.
func (r *Reconciler) keepMergeLabel(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	ref := t.Status.PullRequest
	if !ref.AutoMerged {
		return nil
	}
	l := AutoMergedLabel(classOf(t))
	pr, err := r.gh(ctx).PullRequest(ctx, ref.Number)
	if err == nil && !config.HasLabel(pr.Labels, l) {
		err = r.merger(ctx).AddLabels(ctx, ref.Number, l)
	}
	since := cmp.Or(ref.MergedAt, t.Status.PhaseSince) // as verifying's
	if err != nil && since != nil && r.Now().Sub(since.Time) >= 2*r.repo(cfg, t).Merge.VerifyFor.Duration {
		r.log().Error("merge not labelled: once its task is gone, no count sees it", "task.id", t.Name, "pr", ref.Number, "label", l, "err", err)
		return nil
	}
	return err
}

// revertable: a Done task the merger merged, on the class's conditions or on a maintainer's
// approval (AM1), that a maintainer asked to revert inside the window.
// A Done task whose revert PR is already open is one whose revert pass was lost after the revert
// was written (N6): it is stepped until revert finishes it, window or not.
func (r *Reconciler) revertable(cfg *config.Config, t *v1alpha1.Task) bool {
	ref := t.Status.PullRequest
	if t.Status.Phase != v1alpha1.PhaseDone || ref == nil {
		return false
	}
	if ref.RevertNumber > 0 {
		return true
	}
	return t.Annotations[v1alpha1.AnnotationRevert] != "" && mergerMerged(ref) && ref.MergedAt != nil &&
		r.Now().Sub(ref.MergedAt.Time) <= r.repo(cfg, t).Merge.RevertWindow.Duration
}

// revert opens the merger-authored revert PR and records the exact head GitHub created. The watch
// merges that head explicitly once its checks are green; native auto-merge is never enabled. Human
// merges are never reverted: only a task the merger merged reaches here (revertable).
func (r *Reconciler) revert(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, why string) error {
	ref := t.Status.PullRequest
	var rv forge.Revert
	if ref.RevertNumber > 0 {
		// A lost write's replay: the revert exists. Never open a second; finish what its pass did not
		// (N6): the outcome, the narration (deduplicated by key), the parent and the end.
		p, err := r.gh(ctx).PullRequest(ctx, ref.RevertNumber)
		if err != nil {
			return err
		}
		rv = forge.Revert{Number: p.Number, NodeID: p.NodeID, HeadSHA: ref.RevertHeadSHA}
	} else {
		pr, err := r.gh(ctx).PullRequest(ctx, ref.Number)
		if err != nil {
			return err
		}
		if ref.AutoMerged { // an approved merge keeps its two labels (AM1)
			r.label(ctx, pr, AutoMergedLabel(classOf(t))) // a second chance: its revert is read against it
		}
		if rv, err = r.merger(ctx).RevertPR(ctx, forge.RevertOf{Number: ref.Number, NodeID: ref.NodeID,
			Title: fmt.Sprintf("Revert %q", pr.Title), By: r.repo(cfg, t).Merge.MergerLogin,
			Body: fmt.Sprintf("Reverts #%d (agent factory task `%s`): %s.", ref.Number, t.Name, narrate.Reason(why))}); err != nil {
			return err
		}
		base := t.DeepCopy()
		ref.RevertNumber, ref.RevertHeadSHA = rv.Number, rv.HeadSHA
		if why == "revert_requested" && t.Annotations[v1alpha1.AnnotationDrill] == "true" { // AM6: never a main_red
			ref.Drill = true
			if err := r.merger(ctx).AddLabels(ctx, rv.Number, DrillLabel); err != nil {
				r.log().Error("label the drill revert", "pr", rv.Number, "err", err)
			}
		}
		// The revert PR exists on GitHub: its number, original head, and whether it is a drill are
		// written now, or a conflict would drop them and the replay open a second revert (N6).
		if err := r.decidedWrite(ctx, t, base); err != nil {
			return err
		}
		ref = t.Status.PullRequest
	}
	if !ref.Drill { // a drill exercises the revert path, never the grant (AM6)
		if err := r.disableGrant(ctx, cfg, t, why); err != nil {
			return err
		}
	}
	class := classOf(t)
	// A drill counts as reverted here too: the outcome is what happened to the pull request, the
	// breaker's exemption is the ledger's (AM6).
	record(ctx, func(ctx context.Context) { r.Metrics.PROutcome(ctx, class, "reverted") })
	narrateOn(t, ref.Number, narrate.RevertOpened(t, rv.Number, why, ref.Drill))
	if n := r.controlIssue(cfg, t); n > 0 { // R41: where the kill switch lives
		if ref.Drill {
			narrateOn(t, n, narrate.ClassDrill(t))
		} else {
			b := r.repo(cfg, t).Merge.Breaker
			narrateOn(t, n, narrate.ClassDemoted(t, b.Window, b.MaxReverts))
		}
	}
	r.tellParent(ctx, t, ref.RevertNumber)
	r.tellCoordinationParent(ctx, t, ref.RevertNumber)
	return r.end(ctx, cfg, t, v1alpha1.PhaseReverted, why)
}

// revertPending: a Reverted task whose revert PR has not been seen merged, closed or stalled.
func (r *Reconciler) revertPending(t *v1alpha1.Task) bool {
	ref := t.Status.PullRequest
	return t.Status.Phase == v1alpha1.PhaseReverted && ref != nil && ref.RevertNumber > 0 &&
		!slices.ContainsFunc(t.Status.Narrated, func(k string) bool { return strings.HasPrefix(k, "revert-end-") })
}

// revertWatch: a revert opened while main is red for another reason never goes green, and must
// not stay armed indefinitely. Merged or closed ends the watch; still open after verifyFor is
// disarmed and handed to a maintainer (§6.4). The narration key ends the watch, once.
func (r *Reconciler) revertWatch(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	ref := t.Status.PullRequest
	pr, err := r.gh(ctx).PullRequest(ctx, ref.RevertNumber)
	if err != nil {
		return err
	}
	r.label(ctx, pr, RevertOfLabel(ref.Number)) // every pass until it holds: the watch reads it again
	if pr.State == "MERGED" || pr.State == "CLOSED" {
		t.Status.Narrated = append(t.Status.Narrated, "revert-end-"+strings.ToLower(pr.State))
		return nil
	}
	if merged, err := r.mergeGreenRevert(ctx, cfg, t, pr); err != nil || merged {
		return err
	}
	if t.Status.PhaseSince == nil || r.Now().Sub(t.Status.PhaseSince.Time) < r.repo(cfg, t).Merge.VerifyFor.Duration {
		return nil
	}
	if err := r.merger(ctx).DisableAutoMerge(ctx, pr.NodeID); err != nil {
		return err
	}
	return r.narrator(ctx, cfg).Post(ctx, t, ref.Number, narrate.RevertStalled(t, ref.RevertNumber))
}

// revertTrusted reports whether pr is a merger-authored, same-repository revert targeting main
// whose branch history is wholly the merger App's up to pr.HeadSHA.
func (r *Reconciler) revertTrusted(ctx context.Context, rc *config.Repository, pr forge.PR) (bool, error) {
	if !forge.SameLogin(pr.Author, rc.Merge.MergerLogin) || pr.CrossRepository || pr.BaseRef != "main" || pr.HeadRef == "" || pr.HeadSHA == "" {
		return false, nil
	}
	pushed, err := r.pushedBy(ctx, pr.HeadRef, []string{rc.Merge.MergerLogin}, pr.HeadSHA)
	if err != nil {
		return false, err
	}
	return pushed == pushFactory, nil
}

// listedFiles is a pull request's changed files as GitHub lists them, without their lines: what an
// approved head whose compare is past 300 files is read on.
func (r *Reconciler) listedFiles(ctx context.Context, number int) ([]forge.FileStat, error) {
	fs, err := r.merger(ctx).PullFiles(ctx, number)
	if err != nil {
		return nil, err
	}
	out := make([]forge.FileStat, 0, len(fs))
	for _, f := range fs {
		out = append(out, forge.FileStat{Path: f.Path, Previous: f.Previous, Status: f.Status, Additions: f.Additions, Deletions: f.Deletions})
	}
	return out, nil
}

// mergeGreenRevert merges a green revert only at the head GitHub created and the Task persisted.
// A missing pinned head (a pre-upgrade Task) or any later push leaves the revert with a maintainer.
func (r *Reconciler) mergeGreenRevert(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) (bool, error) {
	rc := r.repo(cfg, t)
	expected := t.Status.PullRequest.RevertHeadSHA
	enabled := rc.Merge.AutoRevert || rc.Classes["revert"].Live // the binding is the deprecated compatibility path
	if !enabled || expected == "" || pr.HeadSHA != expected {
		return false, nil
	}
	trusted, err := r.revertTrusted(ctx, rc, pr)
	if err != nil || !trusted {
		return false, err
	}
	checks, err := r.merger(ctx).PullRequestChecks(ctx, pr.Number)
	if err != nil || CIState(checks, requiredFor(rc, t)) != "SUCCESS" {
		return false, err
	}
	// D22, any path: a revert merges no change to a run skill either, and a diff not read whole is
	// no proof of none. Either stays with a maintainer.
	diff, err := r.merger(ctx).Diff(ctx, "main", expected)
	switch {
	case errors.Is(err, forge.ErrDiffTooLarge), errors.Is(err, forge.ErrNotAFile):
		return false, nil
	case err != nil:
		return false, err
	case touchesSkills(diff.Files), touchesPolicyFile(diff.Files):
		return false, nil
	}
	// D11: the merger's own merge carries maku/merge-gate's success, so the status is accurate
	// whether or not the gate's ruleset lets the merger bypass it. A rollback is never held on it:
	// a failed post is logged, and the merger's bypass carries the merge.
	revert := ArmDecision{Verdict: "arm", Matched: "revert"}
	if rc.Merge.PostsGateStatus() {
		_ = r.postStatusAs(ctx, t, expected, "revert", revert)
	}
	switch err := r.merger(ctx).Merge(ctx, pr.NodeID, expected); {
	case err == nil:
		t.Status.Narrated = append(t.Status.Narrated, "revert-end-merged")
		return true, nil
	case errors.Is(err, forge.ErrHeadMoved), errors.Is(err, forge.ErrNotMergeable):
		if rc.Merge.PostsGateStatus() {
			r.withdrawStatusAs(ctx, t, expected, "revert", ArmDecision{Verdict: "human", Reason: "not_mergeable"})
		}
		return false, nil // the stall clock still runs: a revert GitHub refuses goes to a maintainer
	default:
		if rc.Merge.PostsGateStatus() {
			r.withdrawStatusAs(ctx, t, expected, "revert", ArmDecision{Verdict: "wait", Reason: "merge_failed"})
		}
		return false, err
	}
}

// paused: the circuit breaker (§6.4, extended by R41 for review G5). It reads outcomes, not the
// config: a class whose last merge.breaker.window merges hold merge.breaker.maxReverts reverts
// (a maintainer's factory/revert, or main_red) is demoted to human review, whatever the config
// hash. Maintainers' merges of a demoted class refill the window, so clean ones lift it. The
// merges are the Tasks' united with GitHub's labelled ones (v2 D1), so a rebuild that lost every
// Task still reads a demoted class as demoted. Only auto-merges carry a label: maintainers' merges
// before a rebuild are not on GitHub's side, which can only keep a class demoted longer. A revert
// made with GitHub's Revert button counts as the factory's own does.
func (r *Reconciler) paused(ctx context.Context, cfg *config.Config, rc *config.Repository, class string) (bool, error) {
	gh, err := r.githubLedger(ctx, rc)
	if err != nil {
		return false, err
	}
	native, err := r.nativeReverts(ctx, rc, gh)
	if err != nil {
		return false, err
	}
	var l v1alpha1.TaskList
	if err := r.Client.List(ctx, &l, client.InNamespace(r.Namespace)); err != nil {
		return false, err
	}
	var tasks []Merge
	for i := range l.Items {
		o := &l.Items[i]
		if ref := o.Status.PullRequest; countsFor(o) == class && ref != nil && ref.MergedAt != nil && r.onRepo(cfg, o, rc) &&
			!undecidedAdoptedMerge(o, rc) { // as the label ledger: Renovate's merge of an undecided head is not the class's
			mg := Merge{Number: ref.Number, At: ref.MergedAt.Time, Reverted: o.Status.Phase == v1alpha1.PhaseReverted && !ref.Drill,
				Auto: ref.ArmedAt != nil}
			// The running process's own monitor outcomes: the GitHub ledger is read once per process,
			// so without them the breaker under-demotes until a restart.
			if mo := o.Status.Monitor; mo != nil {
				mg.FollowUp, mg.Regression = len(mo.FollowUps) > 0, mo.Verdict == "regression"
			}
			tasks = append(tasks, mg)
		}
	}
	merges, ripe := uniteMerges(tasks, gh[class]), maturity(rc, class)
	// CS6: read where it counts, so a repository that sets no maxFollowUps pays no read it did not. A
	// wrong call always counts for an audited policy (CS4).
	cl, _ := rc.Class(class)
	audited := cl.Live && meaning.Unchecked(class, cl)
	if rc.Merge.Breaker.MaxFollowUps > 0 || audited {
		if merges, err = r.markWrong(ctx, cfg, rc, class, audited, merges); err != nil {
			return false, err
		}
	}
	for i := range merges { // on the united view, so GitHub's merge time decides (AM7)
		merges[i].Mature = r.Now().Sub(merges[i].At) > ripe
		merges[i].Reverted = merges[i].Reverted || native[merges[i].Number]
		merges[i].ReportFresh = merges[i].Wrong && r.Now().Sub(merges[i].WrongAt) <= wrongCounts
	}
	demoted, _ := Demoted(merges, rc.Merge.Breaker)
	// AM9: at once, not after the write: a gauge holds the latest verdict, so a retried pass that
	// records it again changes nothing.
	r.Metrics.ClassPaused(ctx, rc.Name, class, demoted)
	return demoted, nil
}

// maturity is how long after a merge its outcome is known (AM7): the class's follow-up window, or
// the revert window for a class without a monitor.
func maturity(rc *config.Repository, class string) time.Duration {
	if m := rc.Classes[class].Monitor; m != nil && m.FollowUpWindow.Duration > 0 {
		return m.FollowUpWindow.Duration
	}
	return rc.Merge.RevertWindow.Duration
}

// Demoted reports whether the newest b.Window merges hold at least b.MaxReverts reverts, or (when
// b.MaxFollowUps is set) that many merges with a follow-up or a regression, and how many reverts
// they hold. A wrong call counts beside those, in the window or while its report is fresh (CS6), and
// for an audited class with MaxFollowUps at 0 too (CS4): paused reads wrong calls only where they
// count. A zero-value breaker demotes every
// class (0 ≥ 0): fail-closed; strict decode and Validate keep it off the production path, so a test
// rig that builds config.Merge by hand must set a breaker. With b.RecoverAfter set, a demoted class
// resumes once recovered (AM7).
func Demoted(merges []Merge, b config.Breaker) (bool, int) {
	newestFirst(merges)
	reverts, followUps := 0, 0
	var reported time.Time // the newest report that counts
	for i, m := range merges {
		inWindow := i < b.Window
		if inWindow && m.Reverted {
			reverts++
		}
		wrong := m.Wrong && (inWindow || m.ReportFresh)
		if wrong && m.WrongAt.After(reported) {
			reported = m.WrongAt
		}
		if wrong || (inWindow && b.MaxFollowUps > 0 && (m.FollowUp || m.Regression)) {
			followUps++
		}
	}
	demoted := reverts >= b.MaxReverts || (followUps > 0 && followUps >= b.MaxFollowUps)
	if demoted && b.RecoverAfter > 0 && recovered(merges, b.RecoverAfter, reported) {
		return false, reverts
	}
	return demoted, reverts
}

// recovered: at least n mature clean merges are newer than the newest bad merge (of any maturity),
// and none newer than it is bad (AM7, R-I8). An immature clean merge is unknown: skipped, neither
// counted nor blocking. A clean merge made before a wrong call's report, at reported, proves nothing
// against it (CS6). merges is sorted newest first.
func recovered(merges []Merge, n int, reported time.Time) bool {
	clean := 0
	for _, m := range merges {
		if m.Reverted || m.FollowUp || m.Regression || m.Wrong {
			return clean >= n
		}
		if m.Mature && m.At.After(reported) {
			clean++
		}
	}
	return false // no bad merge in sight: demoted on none, so nothing to recover from
}

// armedToday counts the merges the factory issued today: Arming is recorded whichever way the
// merge itself went, and §5.1's cap counts the decisions, not their outcomes. GitHub's merges of
// today the merger made (AutoMergedLabel), of every class, count too (v2 D1), once per pull
// request; a maintainer's or Renovate's (factory/merged alone) do not (M1).
func (r *Reconciler) armedToday(ctx context.Context, cfg *config.Config, rc *config.Repository) (int, error) {
	return r.armedTodayOf(ctx, cfg, rc, "")
}

// armedTodayOf is armedToday for one class's merges (its maxPerDay), every class's when class is "".
func (r *Reconciler) armedTodayOf(ctx context.Context, cfg *config.Config, rc *config.Repository, class string) (int, error) {
	gh, err := r.githubLedger(ctx, rc)
	if err != nil {
		return 0, err
	}
	var l v1alpha1.TaskList
	if err := r.Client.List(ctx, &l, client.InNamespace(r.Namespace)); err != nil {
		return 0, err
	}
	n, seen := 0, map[int]bool{}
	for i := range l.Items {
		if ref := l.Items[i].Status.PullRequest; ref != nil && ref.ArmedAt != nil && sameUTCDay(ref.ArmedAt.Time, r.Now()) &&
			r.onRepo(cfg, &l.Items[i], rc) && (class == "" || classOf(&l.Items[i]) == class) {
			n++
			seen[ref.Number] = true
		}
	}
	for c, ms := range gh {
		if class != "" && c != class {
			continue
		}
		for _, m := range ms {
			// Only the merger's merges fill the day: a maintainer's or Renovate's (factory/merged) do not (M1).
			if m.Auto && sameUTCDay(m.At, r.Now()) && !seen[m.Number] {
				n++
				seen[m.Number] = true
			}
		}
	}
	return n, nil
}

var closingRefRE = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)[: ]+#(\d+)\b`)

// closesParent: a part's pull request body carries a closing keyword for its parent's issue, which
// GitHub would close when the part merges, whatever the brief asked.
func closesParent(t *v1alpha1.Task, body string) bool {
	if t.Spec.Parent == nil {
		return false
	}
	want := strconv.Itoa(t.Spec.Parent.Issue)
	for _, m := range closingRefRE.FindAllStringSubmatch(body, -1) {
		if m[1] == want {
			return true
		}
	}
	return false
}
