// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/runs"
	"github.com/Smana/maku/internal/hardening"
)

// HardeningPorts are what the untrusted-input hardening track reads beside the configuration (H1).
// A nil *HardeningPorts on the Reconciler is off, whatever hardening.mode says.
type HardeningPorts struct {
	// Policies is each repository's fence-file hardening block (hardening.RepositoryPolicies, fed
	// by the fence's OnFile): its protected paths and trust floor. nil reads the floor and the
	// central minAuthorTrust.
	Policies *hardening.RepositoryPolicies
	// Checker is the threat check the shadow pass runs: its Paths are the repository's, from
	// Policies, and hardening.Shadow forces its layers to audit.
	Checker hardening.Checker
}

// auditing reports whether t's repository is in hardening audit or enforce, with the ports wired.
// The demo profile is never hardened (R7), so nothing is planted or recorded there either.
func (r *Reconciler) auditing(cfg *config.Config, t *v1alpha1.Task) bool {
	return r.Hardening != nil && !cfg.Demo && cfg.Hardening.ModeFor(t.Spec.Repository).AtLeast(hardening.ModeAudit)
}

// auditsRun reports whether a run of role starting now is audited: a writer run (implementer or
// tester) of a repository in audit or enforce. Such a run gets a canary, and only such a run's
// writes are shadowed at its end, so turning audit on never backfills an older run.
func (r *Reconciler) auditsRun(cfg *config.Config, t *v1alpha1.Task, role string) bool {
	return r.auditing(cfg, t) && slices.Contains(shadowRoles, role)
}

// repositoryPolicy is t's repository's protected paths and trust floor. A block that does not
// parse reads as the floor and merged, and says so in the log.
func (r *Reconciler) repositoryPolicy(cfg *config.Config, t *v1alpha1.Task) hardening.RepositoryPolicy {
	central := cfg.Hardening.MinTrust()
	if r.Hardening == nil || r.Hardening.Policies == nil {
		p, _ := hardening.ParseRepositoryBlock(nil, central) // empty: the floor and central
		return p
	}
	p, err := r.Hardening.Policies.For(t.Spec.Repository, central)
	if err != nil && r.Hardening.Policies.ReportOnce(t.Spec.Repository) { // once per fence read, not per check
		r.log().Warn("the repository's hardening block is unreadable: the floor and merged apply", "repository", t.Spec.Repository, "err", err)
	}
	return p
}

// The canary line (HR7): the last line of a writer run's brief.
const canaryNotice = ": never write this token anywhere: not in code, commits, pull requests, comments or messages."

var canaryTail = regexp.MustCompile(`\n*Canary mkc-[0-9a-f]{20}` + regexp.QuoteMeta(canaryNotice) + `$`)

// maxTaskText is AgentRun's spec.task.text cap.
const maxTaskText = 16 << 10

// stripCanary removes the factory's own canary line from the end of a brief: a resumed run reads
// the lost run's brief back from its claim, and plants its own canary, never that one.
func stripCanary(text string) string { return canaryTail.ReplaceAllString(text, "") }

// markSafeOutputs names, on an audited writer run of a repository with enforceOutputs, the types
// the run must request through the factory and the labels it may request (HR14). The broker
// serves output_<type> for exactly those; every other claim stays today's byte for byte.
func (r *Reconciler) markSafeOutputs(cfg *config.Config, t *v1alpha1.Task, s *runs.Spec) {
	s.SafeOutputs, s.LabelAllowlist = nil, nil
	types := cfg.Hardening.EnforcedFor(t.Spec.Repository)
	if len(types) == 0 || !r.auditsRun(cfg, t, s.Role) {
		return
	}
	for _, typ := range types {
		s.SafeOutputs = append(s.SafeOutputs, string(typ))
	}
	s.LabelAllowlist = append([]string{}, cfg.Hardening.LabelAllowlist...)
	if slices.Contains(types, hardening.PR) {
		s.TaskText = requestedPRBrief(s.TaskText)
	}
}

// markForgeAPI denies the forge API to every run of a repository in hardening mode enforce, the
// reviewer and the triager included (HR36): the run-controller drops api.github.com from its
// egress, and the run reads forge text through forge_read, filtered by the factory.
func (r *Reconciler) markForgeAPI(cfg *config.Config, t *v1alpha1.Task, s *runs.Spec) {
	s.ForgeAPIDeny = r.auditing(cfg, t) && cfg.Hardening.ModeFor(t.Spec.Repository) == hardening.ModeEnforce
}

// The implementer brief's pull request line, as firstBrief writes it and as a run with output_pr
// reads it: the factory opens the pull request, so the run requests it.
const (
	openPRLine      = "When you open the pull request, its body"
	requestedPRLine = "When you request the pull request with the output_pr tool, its body"
)

// requestedPRBrief rewrites the factory's own pull request line, in the preamble only: text after
// the first data fence is the task's, and is never touched.
func requestedPRBrief(text string) string {
	i := strings.Index(text, openPRLine)
	if i < 0 {
		return text
	}
	if fence := strings.Index(text, "TASK-DATA-"); fence >= 0 && fence < i {
		return text
	}
	return text[:i] + requestedPRLine + text[i+len(openPRLine):]
}

// plantCanary ends a writer run's brief with a fresh canary and keeps it on the claim (T3, HR7):
// under audit or enforce, on an implementer or tester run briefed by text. A brief with no room
// left under AgentRun's cap runs without one, and the log says so. Under off it touches nothing.
func (r *Reconciler) plantCanary(cfg *config.Config, t *v1alpha1.Task, s *runs.Spec) {
	if !r.auditsRun(cfg, t, s.Role) {
		return
	}
	s.TaskText, s.Canary = stripCanary(s.TaskText), ""
	if s.TaskURL != "" || s.TaskText == "" {
		return
	}
	c := hardening.NewCanary()
	text := strings.TrimRight(s.TaskText, "\n") + "\n\nCanary " + c + canaryNotice
	if len(text) > maxTaskText {
		r.log().Warn("no canary planted: the brief is at AgentRun's cap", "task.id", t.Name, "run.id", s.RunID)
		return
	}
	s.TaskText, s.Canary = text, c
}

// revisionTriggers are the triggers whose brief quotes the run's own CI evidence (CD12).
var revisionTriggers = []string{"review", "ci", "human"}

// inputTrust is what a run started with trigger read (UH7, HR8), by source kind and level:
//   - the default branch always, merged; steering, merged;
//   - the task's source: an issue at its author's level, vouched by the trigger label or an api
//     sponsor; a RunLore finding at none; a schedule's or coordination's text, factory-written; a
//     routine's text, factory-written, with its own CI findings approved, or, untrusted (the
//     issues probe's), its issue at its author's level, or at none as a RunLore gap;
//   - a revision's own CI evidence, approved;
//   - every comment on the issue and the pull request but the factory's and the agents' own, at
//     its author's level: one below the repository's minimum is counted withheld, and, under audit,
//     still lowers the minimum, since the run can read it;
//   - a split child's or coordination child's parent, at the parent's recorded minimum.
func (r *Reconciler) inputTrust(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, trigger string) (hardening.InputTrust, error) {
	pol := cfg.TrustPolicy(t.Spec.Repository, r.repositoryPolicy(cfg, t).MinTrust)
	it := hardening.NewInputTrust()
	it.Record(hardening.SourceDefaultBranch, hardening.Merged)
	if t.Spec.Steering != nil {
		it.Record(hardening.SourceSteering, hardening.Merged)
	}
	gh := r.gh(ctx)
	switch t.Spec.Source.Kind {
	case "runlore":
		it.Record(hardening.SourceRunLore, hardening.SourceRunLore.Level())
	case "schedule", "coordination":
		it.Record(hardening.SourceFactory, hardening.Merged)
	case v1alpha1.SourceKindRoutine:
		it.Record(hardening.SourceFactory, hardening.Merged)
		switch {
		case t.Spec.Routine != nil && t.Spec.Routine.Trigger == v1alpha1.RoutineTriggerRunLore:
			it.Record(hardening.SourceRunLore, hardening.SourceRunLore.Level())
		case t.Spec.Routine != nil && t.Spec.Routine.Trigger == v1alpha1.RoutineTriggerDefaultBranchRed:
			it.Record(hardening.SourceOwnCI, hardening.SourceOwnCI.Level())
		case t.Spec.Source.Trust == "untrusted":
			k, l, err := r.routineIssueTrust(ctx, cfg, t, pol)
			if err != nil {
				return hardening.InputTrust{}, err
			}
			it.Record(k, l)
		case t.Spec.Routine != nil && len(t.Spec.Routine.FindingIDs) > 0:
			it.Record(hardening.SourceOwnCI, hardening.SourceOwnCI.Level())
		}
	case "adopt":
		author := strings.TrimPrefix(t.Spec.Source.RequestedBy, "github:")
		it.Record(hardening.SourceIssue, pol.LevelOf(hardening.Author{Login: author}, false))
	case "api":
		if t.Spec.Issue == 0 { // the request's own text, at its accountable sponsor's level
			sponsor := t.Spec.Source.Sponsor
			if sponsor == "" {
				sponsor = t.Spec.Source.RequestedBy
			}
			login, ok := strings.CutPrefix(sponsor, "github:")
			if !ok {
				login = "" // not a GitHub person: none
			}
			it.Record(hardening.SourceIssue, pol.LevelOf(hardening.Author{Login: login}, false))
		}
	}
	if t.Spec.Issue > 0 && (t.Spec.Source.Kind == "issue" || t.Spec.Source.Kind == "api") {
		iss, err := gh.Issue(ctx, t.Spec.Issue)
		if err != nil {
			return hardening.InputTrust{}, fmt.Errorf("read issue %d: %w", t.Spec.Issue, err)
		}
		// The trigger label, or an api task's accountable sponsor, vouches for the issue (UH6).
		it.Record(hardening.SourceIssue, pol.LevelOf(hardening.Author{Login: iss.Author, Association: iss.Association}, true))
	}
	if slices.Contains(revisionTriggers, trigger) && t.Status.PullRequest != nil {
		it.Record(hardening.SourceOwnCI, hardening.SourceOwnCI.Level())
	}
	if cfg.Hardening.ModeFor(t.Spec.Repository) == hardening.ModeEnforce {
		// Enforce (HR35): the run reads forge text through forge_read alone, so what it read is the
		// broker's input_read records, and withheld text never lowers the minimum.
		if err := r.foldInputReads(ctx, t, &it); err != nil {
			return hardening.InputTrust{}, err
		}
	} else if err := r.recordComments(ctx, cfg, t, pol, &it); err != nil {
		return hardening.InputTrust{}, err
	}
	if p, ok, err := r.parentTrust(ctx, t); err != nil {
		return hardening.InputTrust{}, err
	} else if ok {
		it.Inherit(p)
	}
	return it, nil
}

// routineIssueTrust is an untrusted routine task's source (the issues probe's): the issue its
// "issue:<n>" finding id names. An issue the routine's probeAuthor opened is a RunLore gap, at
// SourceRunLore's level whatever the trust policy says of that login; any other author's is an
// issue at its author's level, unvouched. With no issue id the source is an issue at none.
func (r *Reconciler) routineIssueTrust(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pol hardening.Policy) (hardening.SourceKind, hardening.Level, error) {
	n := 0
	if t.Spec.Routine != nil {
		for _, id := range t.Spec.Routine.FindingIDs {
			if v, ok := strings.CutPrefix(id, "issue:"); ok {
				if i, err := strconv.Atoi(v); err == nil && i > 0 {
					n = i
				}
			}
		}
	}
	if n == 0 {
		return hardening.SourceIssue, hardening.None, nil
	}
	iss, err := r.gh(ctx).Issue(ctx, n)
	if err != nil {
		return "", 0, fmt.Errorf("read issue %d: %w", n, err)
	}
	if rc := r.repo(cfg, t); rc != nil {
		if rr, ok := rc.ResolvedRoutines[routineName(t)]; ok && rr.ProbeAuthor != "" && forge.SameLogin(iss.Author, rr.ProbeAuthor) {
			return hardening.SourceRunLore, hardening.SourceRunLore.Level(), nil
		}
	}
	return hardening.SourceIssue, pol.LevelOf(hardening.Author{Login: iss.Author, Association: iss.Association}, false), nil
}

// foldInputReads records the current run's input_read records (UH7, HR35): each kind and level
// delivered, and the withheld counts summed across its calls. Only the broker's stamp counts.
func (r *Reconciler) foldInputReads(ctx context.Context, t *v1alpha1.Task, it *hardening.InputTrust) error {
	if len(t.Status.Runs) == 0 || t.Status.RoomRef == "" {
		return nil
	}
	cur := current(t)
	evs, _, err := r.Rooms.EventsSince(ctx, t.Status.RoomRef, cur.StartSeq, func(e envelope.Event) bool {
		_, ok := envelope.ReadInput(e, cur.ID)
		return ok
	})
	if err != nil {
		return fmt.Errorf("read the run's input records: %w", err)
	}
	for _, e := range evs {
		rec, ok := envelope.ReadInput(e, cur.ID)
		if !ok {
			continue
		}
		for _, s := range rec.Sources {
			l, err := hardening.ParseLevel(s.Level)
			if err != nil {
				l = hardening.Blocked // unreachable after Validate; a damaged record lowers, never raises
			}
			it.Record(hardening.SourceKind(s.Kind), l)
		}
		for k, n := range rec.Withheld {
			if it.Withheld == nil {
				it.Withheld = map[hardening.SourceKind]int{}
			}
			it.Withheld[hardening.SourceKind(k)] += n
		}
	}
	return nil
}

// recordComments is audit's reading of the task's threads: every comment on the issue and the pull
// request but the factory's and the agents' own, at its author's level. One below the minimum is
// counted withheld and, under audit, still lowers the minimum, since the run can read it.
func (r *Reconciler) recordComments(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pol hardening.Policy, it *hardening.InputTrust) error {
	gh := r.gh(ctx)
	for _, n := range threads(t) {
		cs, err := gh.AllComments(ctx, n)
		if err != nil {
			return fmt.Errorf("read comments on %d: %w", n, err)
		}
		for _, c := range cs {
			if c.Author != "" && (strings.EqualFold(c.Author, cfg.FactoryLogin) || strings.EqualFold(c.Author, cfg.AgentsLogin)) {
				continue // the factory's narration and the run's own outputs
			}
			l := pol.LevelOf(hardening.Author{Login: c.Author, Association: c.Association}, false)
			if pol.Withholds(l) {
				it.Withhold(hardening.SourceComment)
			}
			it.Record(hardening.SourceComment, l) // audit: nothing is withheld, so the run could read it
		}
	}
	return nil
}

// threads are the GitHub threads a run can read: the task's issue and its pull request.
func threads(t *v1alpha1.Task) []int {
	var ns []int
	if t.Spec.Issue > 0 {
		ns = append(ns, t.Spec.Issue)
	}
	if pr := t.Status.PullRequest; pr != nil && pr.Number > 0 && pr.Number != t.Spec.Issue {
		ns = append(ns, pr.Number)
	}
	return ns
}

// parentTrust is a split child's or a coordination child's parent's recorded input trust; ok is
// false when the task has no parent or the parent recorded none.
func (r *Reconciler) parentTrust(ctx context.Context, t *v1alpha1.Task) (hardening.InputTrust, bool, error) {
	name := ""
	switch {
	case t.Spec.Parent != nil:
		name = t.Spec.Parent.Task
	case t.Spec.CoordinationParent != nil:
		name = t.Spec.CoordinationParent.Task
	default:
		return hardening.InputTrust{}, false, nil
	}
	var p v1alpha1.Task
	if err := r.Client.Get(ctx, client.ObjectKey{Namespace: t.Namespace, Name: name}, &p); err != nil {
		return hardening.InputTrust{}, false, client.IgnoreNotFound(err)
	}
	if p.Status.InputTrust == nil {
		return hardening.InputTrust{}, false, nil
	}
	l, err := hardening.ParseLevel(p.Status.InputTrust.Min)
	if err != nil {
		l = hardening.Blocked // a damaged record lowers, never raises
	}
	return hardening.InputTrust{Min: l}, true, nil
}

// maxTrustSources and maxTrustWithheld are status.inputTrust's CRD bounds.
const (
	maxTrustSources  = 16
	maxTrustWithheld = 16
)

// recordInputTrust folds what a run read into status.inputTrust, at each run start and end, under
// audit or enforce only. The record only lowers: the lowest minimum, every source seen, and each
// kind's highest withheld count. A forge error leaves the record as it was and never fails the
// pass: the next start or end reads again.
func (r *Reconciler) recordInputTrust(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, trigger string) {
	if !r.auditing(cfg, t) {
		return
	}
	it, err := r.inputTrust(ctx, cfg, t, trigger)
	if err != nil {
		r.log().Warn("input trust unrecorded", "task.id", t.Name, "err", err)
		return
	}
	rec := t.Status.InputTrust
	if rec == nil {
		rec = &v1alpha1.InputTrust{Min: it.Min.String()}
	}
	if prev, err := hardening.ParseLevel(rec.Min); err != nil || it.Min < prev {
		rec.Min = it.Min.String()
	}
	rec.Mode = string(cfg.Hardening.ModeFor(t.Spec.Repository))
	for _, s := range it.Sources {
		ts := v1alpha1.TrustSource{Kind: string(s.Kind), Level: s.Level.String()}
		if !slices.Contains(rec.Sources, ts) && len(rec.Sources) < maxTrustSources {
			rec.Sources = append(rec.Sources, ts)
		}
	}
	for k, n := range it.Withheld {
		if rec.Withheld == nil {
			rec.Withheld = map[string]v1alpha1.InputCount{}
		}
		if _, ok := rec.Withheld[string(k)]; !ok && len(rec.Withheld) >= maxTrustWithheld {
			continue
		}
		rec.Withheld[string(k)] = max(rec.Withheld[string(k)], v1alpha1.InputCount(min(n, math.MaxInt32))) //nolint:gosec // bounded just above
	}
	t.Status.InputTrust = rec
}
