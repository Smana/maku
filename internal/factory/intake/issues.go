// SPDX-License-Identifier: Apache-2.0

// Package intake turns triggers into Tasks (§1). GitHub never redelivers a failed webhook, so the
// factory polls for labels and exposes no public endpoint: one list call a minute for
// factory/ready, one for factory/stop, and a few calls per labelled issue. The RunLore intake is
// the one push endpoint, tailnet-only behind a bearer token (FR-9, FA-8).
package intake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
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
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/fmetrics"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/killswitch"
	"github.com/Smana/maku/internal/factory/ledger"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/sanitize"
	"github.com/Smana/maku/internal/factory/taskid"
	"github.com/Smana/maku/internal/factory/upkeep"
	"github.com/Smana/maku/internal/hardening"
)

// LabelStop asks the factory to stop the task of the issue or PR carrying it (§6.1).
const LabelStop = "factory/stop"

// LabelRevert asks the factory to revert the auto-merged task whose PR carries it (§6.4).
const LabelRevert = "factory/revert"

// LabelDrill marks the revert factory/revert asks for as a maintainer's drill (human path AM6):
// read with factory/revert, so it must be on the pull request before factory/revert is.
const LabelDrill = "factory/drill"

// LabelWrong says a merge was a wrong call (correctness signals CS6). It stays on the pull request:
// the breaker, the evidence and the public record read it.
const LabelWrong = "factory/wrong"

// Outcome labels read alongside factory/ready (phase F6) and the pull-request review trigger (phase F4).
const (
	LabelPlanFirst = "plan-first"
	LabelReport    = "report"
	LabelReview    = "factory/review"
)

// maxSnapshot bounds the stored text for etcd (the Task CRD's maxLength); admission refuses
// anything above caps.maxTextBytes anyway (R6).
const maxSnapshot = 65536

// issueForge is the part of the forge the poller uses, as the factory App.
type issueForge interface {
	Labeled(ctx context.Context, label string) ([]forge.Item, error)
	LabelEvents(ctx context.Context, number int, label string) ([]forge.LabelEvent, error)
	LabelHistory(ctx context.Context, number int, label string) ([]forge.LabelEvent, error)
	// LabelEventsBy says which policy a pull request was asked about under (CS4).
	LabelEventsBy(ctx context.Context, number int, actor string, since time.Time) ([]forge.LabelEvent, error)
	Issue(ctx context.Context, number int) (forge.Issue, error)
	// PullRequest reads a pull request's current labels: a factory/drill removed after it was added
	// makes no drill (AM6). Issue cannot: GraphQL's issue(number:) does not resolve a pull request.
	PullRequest(ctx context.Context, number int) (forge.PR, error)
	RemoveLabel(ctx context.Context, number int, label string) error
	RecentComments(ctx context.Context, number int) ([]forge.Comment, error)
	AllComments(ctx context.Context, number int) ([]forge.Comment, error)
	Comment(ctx context.Context, number int, body string) error
	AgentPulls(ctx context.Context) ([]forge.AgentPull, error)
	AddLabels(ctx context.Context, number int, labels ...string) error
	CreateIssue(ctx context.Context, title, body string, labels []string) (forge.Issue, error)
	IssuesLabelled(ctx context.Context, label string) ([]forge.Issue, error)
	// RenderMarkdown is the publish gate's reading of a draft, as GitHub would show it.
	RenderMarkdown(ctx context.Context, text string) (string, error)
	// Public reports whether the repository is public (demo mode serves public repositories only).
	Public(ctx context.Context) (bool, error)
}

// errorCounter counts a failed poll, a label left for the next one, and a label refused on its
// labeller's day (fmetrics.Set).
type errorCounter interface {
	IntakeError(ctx context.Context, source string)
	LabelEventsTruncated(ctx context.Context, label string)
	AdmissionRefused(ctx context.Context, reason string)
}

// IssuePoller is a leader-only manager.Runnable: it reads factory/ready and factory/stop labels
// and creates or stops Tasks. Stopped reports the kill switch: intake pauses while it holds, stop
// labels do not.
type IssuePoller struct {
	Forge     issueForge
	Client    client.Client
	Namespace string
	Cfg       config.Source
	// Repository names the config entry this poller serves, and Forge must be bound to it (v2
	// D1). With one entry it may be left empty.
	Repository string
	// CanWrite is v2 D5's GitHub half: whether login holds write or higher on this poller's
	// repository. A maintainers entry drifts from GitHub silently; this does not. nil starts
	// nothing: a label is never trusted on the list alone.
	CanWrite func(ctx context.Context, login string) (bool, error)
	// HandoffStarts reads the broker's records of web New task starts, and Logins resolves a
	// record's sub to its GitHub login (broker-confirmed handoff): the factory App's factory/ready on
	// an issue the broker filed for a maintainer starts that maintainer's task. Either nil confirms
	// nothing: the App's label is refused like any non-maintainer's.
	HandoffStarts HandoffStarts
	Logins        Logins
	// Projects reads the Projects live: the App's label on an issue that a project's Start covers is the label of
	// whoever pressed Start. nil confirms none.
	Projects client.Reader
	// Owned is v2 D7's fence: whether the repository's default branch names this factory. Not
	// owned, the poller still honours stops and the control issue, and starts nothing; nil owns
	// nothing.
	Owned   func(repository string) bool
	Stopped func(context.Context) bool
	Errors  errorCounter
	// Skills counts skill requests refused at intake; nil counts nothing.
	Skills skillRequestCounter
	Log    *slog.Logger
	// Demo is demo mode (config demo): a private repository's label is refused before any Task
	// exists, acknowledged or not, and a failed visibility read leaves the label for the next poll.
	// Outside the demo, only an unacknowledged private repository's label is refused (v4 D3).
	Demo bool
	// Ticker starts the period; nil means a time.Ticker.
	Ticker func(d time.Duration) (c <-chan time.Time, stop func())
	// Sanitize is the snapshot's sanitiser; nil means sanitize.Text. A test forces a withheld text.
	Sanitize func(string) (string, sanitize.Report)
	// Ledger reads the day ledgers live (v2 per-person caps D4): a labeller past their day is
	// refused before any Task exists. nil: intake reads no ledger, and Queued alone refuses.
	Ledger client.Reader
	// Now is the clock the ledger is read on; nil means time.Now.
	Now func() time.Time
	// Proposal reads an investigate task's proposal for factory/publish (RunLore RA9); it answers
	// ErrNoProposal when there is none. nil publishes nothing.
	Proposal func(context.Context, *v1alpha1.Task) (string, error)
	// Redact scans a proposal before it is published; nil publishes nothing (fails closed).
	Redact interface {
		String(string) (string, []string)
	}
	// Breaker records proposal acceptance/rejection outcomes for propose-mode routines.
	Breaker RoutineBreaker

	// The wrong calls said or left, watched for removal; the time is when one was first found off the
	// list with no removal, else zero. Poll's alone.
	wrong map[int]time.Time
}

// repo is the poller's repository entry; nil when the published config no longer serves it.
func (p *IssuePoller) repo(cfg *config.Config) *config.Repository {
	return cfg.RepositoryFor(p.Repository)
}

// controlIssue is the kill switch's issue when it lives on this poller's repository, else 0.
func (p *IssuePoller) controlIssue(cfg *config.Config) int {
	if ctl := cfg.ControlFor(); ctl.Issue > 0 && strings.EqualFold(ctl.Repository, p.repo(cfg).Name) {
		return ctl.Issue
	}
	return 0
}

// owns: the task is on this poller's repository, by name only. A task of a repository a publish
// removed is nobody's, even when one entry is left; legacy tasks carry the entry's name.
func (p *IssuePoller) owns(cfg *config.Config, t *v1alpha1.Task) bool {
	return strings.EqualFold(t.Spec.Repository, p.repo(cfg).Name)
}

// NeedLeaderElection is true: two pollers would race each label.
func (p *IssuePoller) NeedLeaderElection() bool { return true }

func (p *IssuePoller) log() *slog.Logger {
	if p.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return p.Log
}

// labelEvents reads label's events on issue n. ok is false when the poller should leave the label
// for the next poll: GitHub has not listed its event yet, or the events passed the forge's cap
// and the newest, the one that counts, is unread (ruling SP).
func (p *IssuePoller) labelEvents(ctx context.Context, n int, label string) ([]forge.LabelEvent, bool, error) {
	evs, err := p.Forge.LabelEvents(ctx, n, label)
	if errors.Is(err, forge.ErrEventsTruncated) {
		p.log().Warn("label events truncated: the label waits", "issue", n, "label", label, "events", len(evs))
		if p.Errors != nil {
			p.Errors.LabelEventsTruncated(ctx, label)
		}
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return evs, len(evs) > 0, nil
}

func (p *IssuePoller) narrator(cfg *config.Config) narrate.Narrator {
	return narrate.Narrator{Forge: p.Forge, Login: cfg.FactoryLogin}
}

// Start polls at once, then every poll.issues, until ctx ends. A failed poll is counted and
// logged, and the next one retries.
func (p *IssuePoller) Start(ctx context.Context) error {
	cfg := p.Cfg.Current()
	every := cfg.Poll.Issues.Duration
	if every <= 0 {
		return fmt.Errorf("intake: the issue poll period %s is not positive", every)
	}
	tick := p.Ticker
	if tick == nil {
		tick = func(d time.Duration) (<-chan time.Time, func()) { t := time.NewTicker(d); return t.C, t.Stop }
	}
	c, stop := tick(every)
	defer stop()
	name := p.Repository
	if rc := p.repo(cfg); rc != nil {
		name = rc.Name // a poller built with no name serves its one entry
	}
	ctx = fmetrics.WithRepository(ctx, name) // v2 D10: this poller's errors are its repository's
	for {
		if err := p.Poll(ctx); err != nil {
			if p.Errors != nil {
				p.Errors.IntakeError(ctx, "issue")
			}
			p.log().Warn("issue poll failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-c:
		}
	}
}

// Poll is one pass: the control issue's label first (§6.1), then stop labels, honoured even with
// intake paused, then reverts (§6.4's rollback path is a maintainer's, not new work), then each
// issue carrying the trigger label, then the orphan scan (R51), which also runs on leader start —
// this poll is the first thing Start runs. One item's failure, in any pass, does not keep the
// others or the later passes waiting (F-6): the poll reports every failure once all have run. An
// unread control issue alone stops the pass, since whether intake may start work is then unknown.
func (p *IssuePoller) Poll(ctx context.Context) error {
	cfg := p.Cfg.Current()
	if p.repo(cfg) == nil {
		return nil // a publish removed this poller's repository (factory resources D12): the pass is skipped
	}
	var errs []error
	engaged := false // reflects the stop label this pass saw or set, so the reader's cache may not hold it yet; it errs safe if the publish fails
	if n := p.controlIssue(cfg); n > 0 {
		iss, err := p.Forge.Issue(ctx, n)
		if err != nil {
			return err
		}
		on := config.HasLabel(iss.Labels, LabelStop)
		engaged = on
		// A failed publish must not hold back the stop labels and reverts of this pass.
		if err := killswitch.PublishIssue(ctx, p.Client, p.Namespace, on); err != nil {
			errs = append(errs, err)
		}
	}
	if err := p.stops(ctx, cfg); err != nil {
		errs = append(errs, err)
	}
	if p.Owned == nil || !p.Owned(p.repo(cfg).Name) {
		return errors.Join(errs...) // another factory's, or nobody's: its labels wait for the owner (v2 D7)
	}
	if err := p.reverts(ctx, cfg); err != nil {
		errs = append(errs, err)
	}
	if err := p.wrongs(ctx, cfg); err != nil {
		errs = append(errs, err)
	}
	if engaged || p.Stopped(ctx) {
		return errors.Join(errs...)
	}
	items, err := p.Forge.Labeled(ctx, p.repo(cfg).TriggerLabel)
	if err != nil {
		return errors.Join(append(errs, fmt.Errorf("intake: %w", err))...)
	}
	started, err := p.publishes(ctx, cfg)
	if err != nil { // before factory/ready: the maintainer reads the filed issue, then starts it
		errs = append(errs, err)
	}
	for _, it := range items {
		if it.PullRequest {
			continue // factory/ready starts work from issues only
		}
		if started[it.Number] {
			continue // a publish started its fix this pass: the cache may not hold it yet, the next poll answers the label
		}
		if err := p.one(ctx, cfg, it.Number); err != nil {
			errs = append(errs, fmt.Errorf("#%d: %w", it.Number, err))
		}
	}
	if err := p.reviews(ctx, cfg); err != nil {
		errs = append(errs, err)
	}
	if err := p.orphans(ctx, cfg); err != nil {
		errs = append(errs, fmt.Errorf("orphans: %w", err))
	}
	return errors.Join(errs...)
}

// Generation is the latest label's place among every label event of the trigger label, whoever
// labelled (R4, F-5): GitHub never deletes an event, so each label keeps its generation and a
// later one is always higher. Counting maintainers' labels only, a maintainer removed from the
// config lowered the count, and a fresh label collided with an earlier label's task. ok is false
// when the latest label is not a maintainer's: that is the label currently on the issue, and it
// starts nothing (§1).
func Generation(evs []forge.LabelEvent, isMaintainer func(string) bool) (int, forge.LabelEvent, bool) {
	return forge.Generation(evs, isMaintainer)
}

// Snapshot is the text the task keeps, sanitised (G2), and the sha256 of the issue as the
// maintainer labelled it, so they can match it (§1). sanitize.Text folds compatibility forms and
// neutralises look-alikes of the brief's fence (Batch A I1) along with images and markup.
func Snapshot(i forge.Issue) (string, string, sanitize.Report) { return snapshot(i, sanitize.Text) }

func snapshot(i forge.Issue, clean func(string) (string, sanitize.Report)) (string, string, sanitize.Report) {
	text, rep := clean(forge.SnapshotRaw(i))
	if len(text) > maxSnapshot {
		text = strings.ToValidUTF8(text[:maxSnapshot], "")
	}
	return text, forge.SnapshotSHA256(i), rep
}

// MaxDependsOn is TaskSpec.DependsOn's CRD MaxItems bound (phase H2).
const MaxDependsOn = 4

var (
	dependsOnMarkerRE = regexp.MustCompile(`(?i)<!--\s*maku\s+depends-on:\s*([^>]+?)\s*-->`)
	// A name glued to the # is a repository's: owner/name, 140 characters at most; issue number bounded to 9 digits.
	dependsOnIssueRE = regexp.MustCompile(`([A-Za-z0-9._/-]{0,140})#([1-9][0-9]{0,8})`)
)

// ParseDependsOn extracts the dependencies of issue selfIssue of repository from hidden
// `<!-- maku depends-on: #12, #13 -->` markers in its body (phase H2). Positive integers other than
// selfIssue are kept in order, deduplicated, and bounded to MaxDependsOn. elsewhere is the first issue of
// another repository a marker names, such as acme/lib#12, "" when none does: it is no issue here.
func ParseDependsOn(body, repository string, selfIssue int) (issues []int32, elsewhere string) {
	for _, m := range dependsOnMarkerRE.FindAllStringSubmatch(body, -1) {
		for _, ref := range dependsOnIssueRE.FindAllStringSubmatch(m[1], -1) {
			if ref[1] != "" && !strings.EqualFold(ref[1], repository) {
				return issues, ref[0]
			}
			v, err := strconv.ParseInt(ref[2], 10, 32)
			if err != nil || v <= 0 || v > math.MaxInt32 || int(v) == selfIssue {
				continue
			}
			if n32 := int32(v); len(issues) < MaxDependsOn && !slices.Contains(issues, n32) {
				issues = append(issues, n32)
			}
		}
	}
	return issues, ""
}

// issueTask is the Task of issue n's snapshot, requested by requestedBy.
func (p *IssuePoller) issueTask(cfg *config.Config, n int, key, requestedBy string, iss forge.Issue, text, sum string) *v1alpha1.Task {
	labels := map[string]string{v1alpha1.LabelIssue: strconv.Itoa(n)}
	if config.HasLabel(iss.Labels, hardening.DrillInjectionLabel) && cfg.DrillTask(p.repo(cfg).Name) { // a planted drill issue (HR38)
		labels[v1alpha1.LabelDrillInjection] = "true"
	}
	dependsOn, _ := ParseDependsOn(iss.Body, p.repo(cfg).Name, n)
	return &v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: taskid.Name(key), Namespace: p.Namespace, Labels: labels},
		Spec: v1alpha1.TaskSpec{
			Source: v1alpha1.Source{Kind: "issue", Ref: fmt.Sprintf("%s#%d", p.repo(cfg).Name, n), Key: key,
				RequestedBy: requestedBy, Trust: "untrusted", ContentSHA256: sum},
			Repository: p.repo(cfg).Name, Issue: n, DependsOn: dependsOn, IssueAuthor: iss.Author, Text: text, DataClass: cfg.Defaults.DataClass,
		},
	}
}

func (p *IssuePoller) one(ctx context.Context, cfg *config.Config, n int) error {
	label := p.repo(cfg).TriggerLabel
	evs, ok, err := p.labelEvents(ctx, n, label)
	if err != nil || !ok {
		return err
	}
	rc := p.repo(cfg)
	// A maintainer's label, or, with access.start: write in effect, anyone's but a bot's: the write
	// check below then decides (developer review gap 1, D1).
	gen, last, ok := Generation(evs, func(login string) bool {
		return rc.MayStart(login, cfg.Budgets) && !forge.SameLogin(login, cfg.FactoryLogin)
	})
	requester, approved := last.Actor, last.At
	var handoff *handoffConfirmation
	var project *v1alpha1.TaskProject
	if !ok && rc.WriteStartsConfigured() && !rc.WriteStarts(cfg.Budgets) && !rc.IsMaintainer(last.Actor) &&
		!forge.SameLogin(last.Actor, cfg.FactoryLogin) {
		// Set but not in effect: say why rather than refuse as for any labeller.
		return p.refuse(ctx, cfg, n, last, ReasonAccessStartInactive)
	}
	if ok {
		switch w, err := p.writer(ctx, last.Actor); {
		case err != nil:
			return err // no answer is no refusal: the label waits for the next poll
		case !w:
			return p.refuse(ctx, cfg, n, last, "unauthorised_labeller")
		}
	} else if by, login, err := p.startedBy(ctx, cfg, n, last); err != nil {
		return err // no answer is no refusal either
	} else if by != nil {
		project, requester, approved = by, login, by.Start.Time
	} else {
		// Broker-confirmed handoff: the factory App's label on an issue the broker filed for a
		// maintainer is that maintainer's; any other non-maintainer's label is refused.
		c, wait, reason, err := p.confirmedHandoff(ctx, cfg, n, gen, last)
		switch {
		case err != nil:
			return err
		case wait:
			return nil
		case c == nil:
			return p.refuse(ctx, cfg, n, last, reason)
		}
		requester, handoff = c.Login, c
	}
	// The demo serves public repositories only; elsewhere private code needs its acknowledgement (v4
	// D3, step 8 R9). No answer is no refusal: the label waits for the next poll (fail closed). A task
	// already past this door is not touched: it finishes.
	if p.Demo || !p.repo(cfg).PrivateCodeAcknowledged() {
		switch public, err := p.Forge.Public(ctx); {
		case err != nil:
			return fmt.Errorf("repository visibility: %w", err)
		case !public && p.Demo:
			return p.refuse(ctx, cfg, n, last, "private_repository")
		case !public:
			return p.refuse(ctx, cfg, n, last, "private_code_unacknowledged")
		}
	}
	iss, err := p.Forge.Issue(ctx, n)
	if err != nil {
		return err
	}
	// An umbrella groups its sub-issues and never becomes a task: the label goes, with one comment.
	if projectUmbrella(cfg, iss) {
		return p.refuse(ctx, cfg, n, last, reasonProjectUmbrella)
	}
	author := requester                               // who stands for the text: a maintainer, for a skill request
	if by := iss.EditedSince(approved); len(by) > 0 { // R5: the body and the title are the snapshot
		if project == nil {
			return p.refuse(ctx, cfg, n, last, "edited_after_label")
		}
		if ok, err := p.mayStart(ctx, cfg, by...); err != nil {
			return err
		} else if !ok {
			return p.refuse(ctx, cfg, n, last, reasonEditedAfterStart)
		}
		if i := slices.IndexFunc(by, func(login string) bool { return !rc.IsMaintainer(login) }); i >= 0 {
			author = by[i]
		}
	}
	if _, elsewhere := ParseDependsOn(iss.Body, rc.Name, n); elsewhere != "" {
		return p.answer(ctx, cfg, n, narrate.WaitsElsewhere(elsewhere, last.At))
	}
	clean := p.Sanitize
	if clean == nil {
		clean = sanitize.Text
	}
	// Skills design D15, R14: a request is read from the issue as labelled, by a maintainer only.
	skillReq, skillKind, skillRefusal := skillRequestOf(p.repo(cfg), cfg.Skills.TrustedSources, author, iss.Body, clean)
	if skillRefusal != "" {
		p.countSkillRequest(ctx, skillKind, "refused")
		if skillRefusal == ReasonSkillSourceUntrusted {
			return p.answer(ctx, cfg, n, narrate.SkillSourceUntrusted(n, last.At))
		}
		return p.refuse(ctx, cfg, n, last, skillRefusal)
	}
	text, sum, rep := snapshot(iss, clean)
	if rep.Withheld {
		return p.refuse(ctx, cfg, n, last, "unsanitisable") // ruling SM: no task runs on a withheld text
	}
	if rep.Changed() {
		p.log().Info("issue text sanitised", "issue", n, "report", rep.String())
	}
	key := taskid.IssueKey(p.repo(cfg).Name, n, gen)
	name := taskid.Name(key)
	open, err := p.openTasks(ctx, cfg, n)
	if err != nil {
		return err
	}
	// R4: any other task still moving refuses the label; escalated ones are superseded, but only
	// when nothing else is running, so a label never ends one task beside a live one.
	var superseded []*v1alpha1.Task
	for _, t := range open {
		switch {
		case t.Name == name:
		case t.Status.Phase == v1alpha1.PhaseEscalated:
			superseded = append(superseded, t)
		default:
			return p.refuse(ctx, cfg, n, last, "task_active")
		}
	}
	// A created Task is past the door. A project's waits for the day it can start, if this one is spent (PJ10).
	if project == nil && !slices.ContainsFunc(open, func(t *v1alpha1.Task) bool { return t.Name == name }) {
		if spent, err := p.personSpent(ctx, cfg, n, requester, last); err != nil || spent {
			return err
		}
	}
	for _, t := range superseded {
		if err := p.annotateStop(ctx, t, "superseded"); err != nil {
			return err
		}
	}
	t := p.issueTask(cfg, n, key, "github:"+requester, iss, text, sum)
	t.Spec.SkillRequest = skillReq
	if handoff != nil {
		// The intake record names the confirmed human, so the App's workflow pin is theirs: triage
		// applies it only while they maintain the repository (P6), and attributes it to them.
		t.Spec.Intake = &v1alpha1.TaskIntake{Profile: handoff.Workflow, Login: handoff.Login, StepUpShown: handoff.StepUpShown}
	}
	if project != nil {
		t.Spec.Project, t.Labels[v1alpha1.LabelProject] = project, project.Name
		// The Start speaks for whoever pressed it: the workflow they saw, and a step up while the project's amount covers it (PJ6).
		t.Spec.Intake = &v1alpha1.TaskIntake{Profile: startedWorkflow(cfg, iss.Labels), Login: requester, StepUpShown: true}
	}
	var outcomes []string
	if config.HasLabel(iss.Labels, LabelPlanFirst) {
		outcomes = append(outcomes, config.OutcomePlanFirst)
	}
	if config.HasLabel(iss.Labels, LabelReport) {
		outcomes = append(outcomes, config.OutcomeReport)
	}
	switch len(outcomes) {
	case 1:
		t.Spec.Outcome = outcomes[0]
	case 0:
	default:
		if err := p.narrator(cfg).PostOnce(ctx, n, fmt.Sprintf("issue-%d", n),
			narrate.OutcomeConflict(n, outcomes, last.At)); err != nil {
			return err
		}
		t.Spec.Outcome = config.OutcomeChange
	}
	parent, err := p.childOf(ctx, cfg, n, iss)
	if err != nil {
		return err
	}
	if parent != nil { // a re-labelled part: its parent's spec comes at its triage (splitter SR11)
		t.Spec.Parent = parent
		t.Labels[v1alpha1.LabelParent] = parent.Task
	}
	if o, err := p.originOf(ctx, cfg, n); err != nil {
		return err
	} else if o != nil {
		// RA9: the factory's own record, never the issue's text; K5: the class it inferred.
		t.Spec.Origin, t.Spec.PredictedClass = o.Name, o.Status.Published.Class
	}
	if err := p.Client.Create(ctx, t); err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("create task %s: %w", name, err) // AlreadyExists is the dedup (S2)
	}
	// Developer review gap 5: images no run will see are named, once, so the author can put them in
	// words. A repository with screenshots hands them to a run whose model can see them.
	if rep.Images > 0 && p.repo(cfg).Screenshots == nil {
		if err := p.narrator(cfg).PostOnce(ctx, n, fmt.Sprintf("issue-%d", n), narrate.ImagesRemoved(n, rep.Images)); err != nil {
			return err
		}
	}
	if config.HasLabel(iss.Labels, "factory/proposed") && p.Breaker != nil {
		p.recordProposalAccepted(ctx, cfg, iss)
	}
	return p.Forge.RemoveLabel(ctx, n, label)
}

// childOf links a re-labelled part's new generation to its parent (splitter design SL12, SR16): only
// when the issue's child-of label was last applied by the factory App, and an earlier generation of
// the issue holds the link, which the API server keeps fixed. Anyone else's child-of label links
// nothing: the task is an ordinary one.
func (p *IssuePoller) childOf(ctx context.Context, cfg *config.Config, n int, iss forge.Issue) (*v1alpha1.Parent, error) {
	label := ""
	for _, l := range iss.Labels {
		if _, ok := v1alpha1.ParseChildOf(l); ok {
			label = l
			break
		}
	}
	if label == "" {
		return nil, nil
	}
	evs, ok, err := p.labelEvents(ctx, n, label)
	if err != nil || !ok {
		return nil, err
	}
	if by := evs[len(evs)-1].Actor; !forge.SameLogin(by, cfg.FactoryLogin) {
		p.log().Info("child-of label not applied by the factory: ignored", "issue", n, "actor", by)
		return nil, nil
	}
	var l v1alpha1.TaskList
	if err := p.Client.List(ctx, &l, client.InNamespace(p.Namespace), client.MatchingLabels{v1alpha1.LabelIssue: strconv.Itoa(n)}); err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	for i := range l.Items {
		if par := l.Items[i].Spec.Parent; par != nil && p.owns(cfg, &l.Items[i]) {
			c := *par
			return &c, nil
		}
	}
	return nil, nil
}

// personSpent is D4 at intake: with per-person caps on and enforced, a requester whose day is spent
// (login: the labeller, or a broker-confirmed handoff's human) gets a comment naming them, their
// cap and the reset, no Task, and the label removed, so re-labelling tomorrow retries. Queued's reservation stays the exact check (D3): this one only
// keeps an exhausted day from queueing work until midnight. In shadow it refuses nothing.
func (p *IssuePoller) personSpent(ctx context.Context, cfg *config.Config, n int, login string, last forge.LabelEvent) (bool, error) {
	b := cfg.Budgets
	if !b.PerPerson.Enabled || p.Ledger == nil {
		return false, nil
	}
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	person := v1alpha1.Person(login)
	used, err := ledger.DayUsed(ctx, p.Ledger, p.Namespace, person, now())
	if err != nil {
		return false, err // no answer is no refusal: the label waits for the next poll
	}
	day := b.DailyMicroUSD(person)
	if used < day {
		return false, nil
	}
	if !b.EnforcePrincipal {
		p.log().Info("labeller's day is spent (shadow)", "issue", n, "person", person, "used_micro_usd", used, "cap_micro_usd", day)
		return false, nil
	}
	if err := p.narrator(cfg).PostOnce(ctx, n, fmt.Sprintf("issue-%d", n),
		narrate.PersonOverBudget(n, person, day, last.At)); err != nil {
		return false, err
	}
	if p.Errors != nil {
		p.Errors.AdmissionRefused(fmetrics.WithPrincipal(ctx, person), "person_budget_exhausted") // the labeller (SI4)
	}
	return true, p.Forge.RemoveLabel(ctx, n, p.repo(cfg).TriggerLabel)
}

// writer is v2 D5's GitHub check on login; without CanWrite nobody is one.
func (p *IssuePoller) writer(ctx context.Context, login string) (bool, error) {
	if p.CanWrite == nil {
		return false, nil
	}
	ok, err := p.CanWrite(ctx, login)
	if err != nil {
		return false, fmt.Errorf("write check of %s: %w", login, err)
	}
	return ok, nil
}

// refuse answers the label once, keyed by its time, then consumes it (R4).
func (p *IssuePoller) refuse(ctx context.Context, cfg *config.Config, n int, last forge.LabelEvent, reason string) error {
	return p.answer(ctx, cfg, n, narrate.Refused(n, reason, last.At))
}

// answer posts a refusal once, then consumes the trigger label.
func (p *IssuePoller) answer(ctx context.Context, cfg *config.Config, n int, e narrate.Event) error {
	if err := p.narrator(cfg).PostOnce(ctx, n, fmt.Sprintf("issue-%d", n), e); err != nil {
		return err
	}
	return p.Forge.RemoveLabel(ctx, n, p.repo(cfg).TriggerLabel)
}

// openTasks are this repository's issue n's tasks that have not ended.
func (p *IssuePoller) openTasks(ctx context.Context, cfg *config.Config, n int) ([]*v1alpha1.Task, error) {
	var l v1alpha1.TaskList
	if err := p.Client.List(ctx, &l, client.InNamespace(p.Namespace), client.MatchingLabels{v1alpha1.LabelIssue: strconv.Itoa(n)}); err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	var open []*v1alpha1.Task
	for i := range l.Items {
		// The issue label is a number, and two repositories share numbers: only this one's count.
		if !v1alpha1.TerminalPhase(l.Items[i].Status.Phase) && p.owns(cfg, &l.Items[i]) {
			open = append(open, &l.Items[i])
		}
	}
	return open, nil
}

// annotateStop asks the reconciler to stop t: a merge patch of the one annotation.
func (p *IssuePoller) annotateStop(ctx context.Context, t *v1alpha1.Task, why string) error {
	body, err := json.Marshal(map[string]any{"metadata": map[string]any{"annotations": map[string]string{v1alpha1.AnnotationStop: why}}})
	if err != nil {
		return fmt.Errorf("stop patch: %w", err)
	}
	obj := &v1alpha1.Task{ObjectMeta: metav1.ObjectMeta{Name: t.Name, Namespace: t.Namespace}}
	if err := p.Client.Patch(ctx, obj, client.RawPatch(types.MergePatchType, body)); err != nil {
		return fmt.Errorf("stop task %s: %w", t.Name, err)
	}
	return nil
}

// stops maps a maintainer's factory/stop on an issue or a PR to its running task (≤ 60 s, §6.1),
// then consumes the label. A maintainer's stop with no running task stays, so a task started later
// on that issue stops at once. Anyone else's is removed and answered once (ruling SP): left on,
// it would stop that later task on their say.
func (p *IssuePoller) stops(ctx context.Context, cfg *config.Config) error {
	items, err := p.Forge.Labeled(ctx, LabelStop)
	if err != nil {
		return fmt.Errorf("intake: %w", err)
	}
	if len(items) == 0 {
		return nil
	}
	var l v1alpha1.TaskList
	if err := p.Client.List(ctx, &l, client.InNamespace(p.Namespace)); err != nil {
		return fmt.Errorf("list tasks: %w", err)
	}
	var errs []error
	for _, it := range items {
		if it.Number == p.controlIssue(cfg) {
			continue // the control issue keeps its factory/stop: removing it is how a human resumes (§6.1)
		}
		if err := p.stop(ctx, cfg, it.Number, l.Items); err != nil {
			errs = append(errs, fmt.Errorf("stop #%d: %w", it.Number, err)) // its label stays: the next poll retries it
		}
	}
	return errors.Join(errs...)
}

// stop serves the factory/stop on issue or pull request n, given every task of the namespace.
func (p *IssuePoller) stop(ctx context.Context, cfg *config.Config, n int, all []v1alpha1.Task) error {
	evs, ok, err := p.labelEvents(ctx, n, LabelStop)
	if err != nil || !ok {
		return err
	}
	if _, last, byMaintainer := Generation(evs, p.repo(cfg).IsMaintainer); !byMaintainer {
		if err := p.narrator(cfg).PostOnce(ctx, n, fmt.Sprintf("issue-%d", n),
			narrate.StopIgnored(n, "unauthorised_stopper", last.At)); err != nil {
			return err
		}
		return p.Forge.RemoveLabel(ctx, n, LabelStop)
	}
	hit := false
	for i := range all {
		t := &all[i]
		if v1alpha1.TerminalPhase(t.Status.Phase) || !p.owns(cfg, t) {
			continue
		}
		// SL13: a stop on a parent's issue stops its parts too, found by spec.parent, never by name.
		if t.Spec.Issue == n || (t.Status.PullRequest != nil && t.Status.PullRequest.Number == n) ||
			(t.Spec.Parent != nil && t.Spec.Parent.Issue == n) {
			if err := p.annotateStop(ctx, t, "label"); err != nil {
				return err
			}
			hit = true
		}
	}
	if !hit {
		return nil
	}
	return p.Forge.RemoveLabel(ctx, n, LabelStop)
}

// reverts maps a maintainer's factory/revert on an auto-merged PR to its task (§6.4). Merged
// PRs are closed, so this lists labelled items in every state. A maintainer's factory/drill on the
// same PR, newest event, marks the revert a drill (AM6); it is read here only, so it must be on
// the PR before factory/revert.
func (p *IssuePoller) reverts(ctx context.Context, cfg *config.Config) error {
	items, err := p.Forge.Labeled(ctx, LabelRevert)
	if err != nil || len(items) == 0 {
		return err
	}
	var l v1alpha1.TaskList
	if err := p.Client.List(ctx, &l, client.InNamespace(p.Namespace)); err != nil {
		return fmt.Errorf("list tasks: %w", err)
	}
	var errs []error
	for _, it := range items {
		if err := p.revert(ctx, cfg, it.Number, l.Items); err != nil {
			errs = append(errs, fmt.Errorf("revert #%d: %w", it.Number, err)) // its label stays: the next poll retries it
		}
	}
	return errors.Join(errs...)
}

// revert serves the factory/revert on pull request n, given every task of the namespace.
func (p *IssuePoller) revert(ctx context.Context, cfg *config.Config, n int, all []v1alpha1.Task) error {
	evs, ok, err := p.labelEvents(ctx, n, LabelRevert)
	if err != nil || !ok {
		return nil // GitHub has not listed it yet, or its newest events are unread: it waits
	}
	actor := evs[len(evs)-1].Actor
	if !p.repo(cfg).IsMaintainer(actor) {
		return p.Forge.RemoveLabel(ctx, n, LabelRevert) // remove so unauthorised labels cannot fill Labeled's page
	}
	w, err := p.writer(ctx, actor)
	if err != nil {
		return nil // transient write-check error: wait for the next poll
	}
	if !w {
		return p.Forge.RemoveLabel(ctx, n, LabelRevert) // a revert opens a pull request: a write, so D5's check holds it too
	}
	ann := map[string]string{v1alpha1.AnnotationRevert: "label"}
	drill, err := p.drill(ctx, cfg, n)
	if err != nil {
		return nil // unread, the drill is unknown: the revert waits rather than count as a revert
	}
	if drill {
		ann[v1alpha1.AnnotationDrill] = "true"
	}
	matched := false
	for i := range all {
		t := &all[i]
		if ref := t.Status.PullRequest; ref != nil && ref.Number == n && (ref.AutoMerged || ref.MergedHow == "approved") && p.owns(cfg, t) {
			matched = true
			body, _ := json.Marshal(map[string]any{"metadata": map[string]any{"annotations": ann}})
			obj := &v1alpha1.Task{ObjectMeta: metav1.ObjectMeta{Name: t.Name, Namespace: t.Namespace}}
			if err := p.Client.Patch(ctx, obj, client.RawPatch(types.MergePatchType, body)); err != nil {
				return fmt.Errorf("revert task %s: %w", t.Name, err)
			}
		}
	}
	if !matched {
		// The label reverts only what the merger merged (§6.4: human merges are never reverted). Say so
		// on the pull request, and name the drill that does work on any merged pull request, rather
		// than consume the label in silence.
		e := narrate.RevertNotFactoryMerged(p.repo(cfg).Name, n, evs[len(evs)-1].At)
		if err := p.narrator(cfg).PostOnce(ctx, n, fmt.Sprintf("pr-%d", n), e); err != nil {
			return err
		}
	}
	return p.Forge.RemoveLabel(ctx, n, LabelRevert)
}

// drill reports whether the revert of pull request n is a maintainer's drill (AM6): the newest
// factory/drill event is a maintainer's and the label is still on the pull request. Truncated
// events verify nothing: the revert is a plain one, which counts towards the breaker.
func (p *IssuePoller) drill(ctx context.Context, cfg *config.Config, n int) (bool, error) {
	evs, err := p.Forge.LabelEvents(ctx, n, LabelDrill)
	if errors.Is(err, forge.ErrEventsTruncated) {
		p.log().Warn("drill label events truncated: the revert is not a drill", "pr", n, "events", len(evs))
		if p.Errors != nil {
			p.Errors.LabelEventsTruncated(ctx, LabelDrill)
		}
		return false, nil
	}
	if err != nil || len(evs) == 0 || !p.repo(cfg).IsMaintainer(evs[len(evs)-1].Actor) {
		return false, err
	}
	if w, err := p.writer(ctx, evs[len(evs)-1].Actor); err != nil || !w {
		return false, err
	}
	pr, err := p.Forge.PullRequest(ctx, n)
	if err != nil {
		return false, err
	}
	return config.HasLabel(pr.Labels, LabelDrill), nil
}

func (p *IssuePoller) recordProposalAccepted(ctx context.Context, cfg *config.Config, iss forge.Issue) {
	rc := p.repo(cfg)
	if rc == nil {
		return
	}
	var routine string
	for _, lbl := range iss.Labels {
		if name, ok := strings.CutPrefix(strings.ToLower(lbl), "factory/routine:"); ok && name != "" {
			routine = name
			break
		}
	}
	if routine == "" {
		return
	}
	var brSpec config.ResolvedBreaker
	if rr, ok := rc.ResolvedRoutines[routine]; ok {
		brSpec = rr.Breaker
	}
	promptSHA := upkeep.DefaultPromptEffectiveSHA(rc.ResolvedRoutines[routine].DefaultPrompt)
	var list v1alpha1.TaskList
	if err := p.Client.List(ctx, &list, client.InNamespace(p.Namespace), client.MatchingLabels{v1alpha1.LabelRoutine: routine}); err == nil {
		for i := range list.Items {
			tk := &list.Items[i]
			if strings.EqualFold(tk.Spec.Repository, rc.Name) && tk.Spec.Issue == iss.Number && tk.Spec.Routine != nil && tk.Spec.Routine.PromptSHA != "" {
				promptSHA = tk.Spec.Routine.PromptSHA
				break
			}
		}
	}
	if _, err := p.Breaker.Record(ctx, rc.Name, routine, brSpec, upkeep.BreakerOutcome{
		ID:        fmt.Sprintf("proposal:%d", iss.Number),
		Outcome:   upkeep.OutcomeProposalAccepted,
		PromptSHA: promptSHA,
		At:        p.now(),
	}); err != nil {
		p.log().Warn("routine breaker proposal_accepted failed", "repository", rc.Name, "routine", routine, "issue", iss.Number, "err", err)
	}
}
