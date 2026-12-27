// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/filefence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/meaning"
	"github.com/Smana/maku/internal/factory/narrate"
)

const auditPrefix = "factory/audit:"

// AuditLabel marks a pull request a live policy would have merged and asked a maintainer about
// (correctness signals CS4). With AutoMergedLabel it is the whole ledger of the audit: a rebuild
// that loses every Task still counts the merges since the last answered one.
func AuditLabel(class string) string { return auditPrefix + class }

// The hand-offs of a live policy that nothing checks for meaning (CS2, CS4).
const (
	reasonAuditSample  = "audit_sample"     // this one is the maintainer's to answer
	reasonAuditPending = "audit_pending"    // an earlier one is, and the policy merged all it may meanwhile
	reasonUnchecked    = "unchecked_change" // a changed file is not prose, and nothing checks its meaning
)

// auditReads bounds the audits one decision reads, newest first. One that is not read only makes the
// count higher, so the next question comes sooner.
const auditReads = 20

const (
	// auditStateKept is how long one reading of a policy's audits serves the tasks waiting on them. The
	// gate never uses it.
	auditStateKept = time.Minute
)

// auditState is where a policy stands between two answers.
type auditState struct {
	Asked bool // the pull request being decided is itself an audit
	Open  bool // another audit waits for its answer
	On    int  // that audit's pull request, 0 when it is not known
	Alone int  // the merges without a person since the newest answered audit was asked
}

// auditReason is CS4's rule: every every-th decision that would merge waits for a maintainer. While
// one waits the policy goes on until the next is due, and then waits: at most 2*(every-1) merges
// follow an answer, whatever the maintainer does. "" lets the merge go.
func auditReason(a auditState, every int) string {
	switch {
	case a.Asked:
		return reasonAuditSample // a new head of an audited pull request is still the maintainer's
	case a.Alone < every-1:
		return ""
	case !a.Open:
		return reasonAuditSample
	case a.Alone < 2*(every-1):
		return ""
	}
	return reasonAuditPending
}

// audited is d, or the hand-off that replaces it: the last word on every merge a policy makes on
// its own (never on a maintainer's approval), so no unchecked policy merges outside the audit, and no
// pull request asked about merges unanswered, whichever policy its new head falls under. The label is
// written before the hand-off: without it the count would not see the question. A read or a write
// that fails is an error, which merges nothing and which the next pass retries.
func (r *Reconciler) audited(ctx context.Context, cfg *config.Config, rc *config.Repository, in ArmInputs, policy gatePolicy, d ArmDecision) (ArmDecision, error) {
	if d.Verdict != "arm" || d.Reason == "maintainer_approved" {
		return d, nil
	}
	hold := func(reason string) ArmDecision {
		return ArmDecision{Verdict: "human", Reason: reason, Matched: d.Matched, Rows: d.Rows, Shadows: d.Shadows}
	}
	st := auditState{}
	asked, err := r.askedUnder(ctx, rc, in.PR, d.Matched)
	switch {
	case err != nil:
		return d, fmt.Errorf("read whether #%d was asked about: %w", in.PR.Number, err)
	case asked != "":
		d.Matched, st.Asked = asked, true // the question is that policy's until it is answered
	case !meaning.Unchecked(d.Matched, policy.class(rc, d.Matched)):
		return d, nil
	case slices.ContainsFunc(filefence.Paths(in.Stats), func(p string) bool { return !meaning.ProsePath(p) }):
		return hold(reasonUnchecked), nil
	default:
		if st, err = r.auditState(ctx, cfg, rc, d.Matched, in.PR.Number); err != nil {
			return d, err
		}
	}
	why := auditReason(st, cfg.MergeGuardrails.Audit())
	if !st.Asked { // what waits sees this decision too, or it would come back for nothing
		seen := st
		if why == reasonAuditSample {
			seen.Open, seen.On = true, in.PR.Number
		}
		if why == "" {
			seen.Alone++
		}
		r.keepAuditState(rc, d.Matched, seen)
	}
	if why == "" {
		return d, nil
	}
	if why == reasonAuditSample {
		if d.Rows.Change, err = r.changeAt(ctx, in.PR); err != nil {
			return d, fmt.Errorf("read the change to ask about on #%d: %w", in.PR.Number, err)
		}
	}
	if l := AuditLabel(d.Matched); why == reasonAuditSample && !config.HasLabel(in.PR.Labels, l) {
		if err := r.merger(ctx).AddLabels(ctx, in.PR.Number, l); err != nil {
			return d, fmt.Errorf("label the audit of #%d: %w", in.PR.Number, err)
		}
	}
	return hold(why), nil
}

// askedUnder is the policy whose question pull request pr carries, "" when it was never asked about.
// The merger's label events say so, not the label: taking it off is no answer. A label a maintainer
// put counts while it is on, and so does one an App put: it was the merger before merge.mergerLogin
// changed. What GitHub cannot show, a label too new to have its event or a history
// cut short, reads as asked, under class when no label names one: that costs a maintainer one more
// question.
func (r *Reconciler) askedUnder(ctx context.Context, rc *config.Repository, pr forge.PR, class string) (string, error) {
	evs, err := r.gh(ctx).LabelEventsBy(ctx, pr.Number, rc.Merge.MergerLogin, time.Time{})
	cut := errors.Is(err, forge.ErrEventsTruncated)
	if err != nil && !cut {
		return "", err
	}
	for _, e := range evs {
		if name, ok := strings.CutPrefix(rc.FactoryLabel(e.Label), auditPrefix); ok {
			return name, nil
		}
	}
	for _, l := range pr.Labels {
		name, ok := strings.CutPrefix(rc.FactoryLabel(l), auditPrefix)
		if !ok {
			continue
		}
		if cut {
			return name, nil
		}
		evs, err := r.gh(ctx).LabelEvents(ctx, pr.Number, l)
		if err != nil && !errors.Is(err, forge.ErrEventsTruncated) {
			return "", err
		}
		if len(evs) == 0 || slices.ContainsFunc(evs, func(e forge.LabelEvent) bool { return strings.HasSuffix(e.Actor, "[bot]") }) {
			return name, nil
		}
		if by, err := evidence.Trusted(ctx, rc, evs[len(evs)-1].Actor, r.CanWrite); err != nil || by {
			return name, err
		}
	}
	if cut {
		return class, nil
	}
	return "", nil
}

// auditKey names one read kept in Reconciler.audits: when pull request n was asked about (state ""),
// or when an audit whose answer was settled, in state, had been.
type auditKey struct {
	repo, label, state string
	n                  int
}

// askedAt is when label, an audit's, asked about pull request n, false when it did not: when the merger
// first put it, whoever touched it before or since, else when a maintainer first did, while its last adder
// is one too (askedUnder, evidence.AskedAudit). Only the merger's is kept: whose the last hand is changes.
// The events come oldest first, so a history cut short still shows it.
func (r *Reconciler) askedAt(ctx context.Context, rc *config.Repository, n int, label string) (time.Time, bool, error) {
	key := auditKey{repo: rc.Name, label: label, n: n}
	if at, ok := r.audits.Load(key); ok {
		return at.(time.Time), true, nil
	}
	evs, err := r.gh(ctx).LabelEvents(ctx, n, label)
	if err != nil && !errors.Is(err, forge.ErrEventsTruncated) {
		return time.Time{}, false, err
	}
	for _, e := range evs {
		if forge.SameLogin(e.Actor, rc.Merge.MergerLogin) {
			r.audits.Store(key, e.At)
			return e.At, true, nil
		}
	}
	if len(evs) == 0 {
		return time.Time{}, false, nil
	}
	if ok, err := evidence.Trusted(ctx, rc, evs[len(evs)-1].Actor, r.CanWrite); err != nil || !ok {
		return time.Time{}, false, err
	}
	for _, e := range evs { // the last at the latest
		if ok, err := evidence.Trusted(ctx, rc, e.Actor, r.CanWrite); err != nil || ok {
			return e.At, ok, err
		}
	}
	return time.Time{}, false, nil
}

// auditState reads class's audits and merges from GitHub, at every decision: a maintainer answers
// at any time. n is the pull request being decided, which counts for neither. The merges of this
// process whose label is not written yet are on their Tasks.
func (r *Reconciler) auditState(ctx context.Context, cfg *config.Config, rc *config.Repository, class string, n int) (auditState, error) {
	audits, err := r.merger(ctx).PullsWithLabel(ctx, AuditLabel(class))
	if err != nil {
		return auditState{}, fmt.Errorf("read the audits: %w", err)
	}
	var st auditState
	var answered time.Time // when the newest answered audit was asked
	for _, p := range audits[:min(len(audits), auditReads)] {
		switch {
		case p.Number == n:
		case p.State == "OPEN":
			_, ok, err := r.askedAt(ctx, rc, p.Number, AuditLabel(class))
			if err != nil {
				return auditState{}, fmt.Errorf("read the audit of #%d: %w", p.Number, err)
			}
			if ok {
				st.Open, st.On = true, p.Number // the oldest: they are listed newest first
			}
		default:
			at, err := r.settleAudit(ctx, cfg, rc, class, p)
			if err != nil {
				return auditState{}, fmt.Errorf("settle the audit of #%d: %w", p.Number, err)
			}
			if at.After(answered) {
				answered = at
			}
		}
	}
	merged, err := r.merger(ctx).PullsWithLabel(ctx, AutoMergedLabel(class))
	if err != nil {
		return auditState{}, fmt.Errorf("read the merges since the last audit: %w", err)
	}
	alone := map[int]bool{}
	for _, p := range merged {
		if len(alone) >= 2*(cfg.MergeGuardrails.Audit()-1) {
			break // auditReason asks for no more
		}
		if p.Number == n || !p.MergedAt.After(answered) {
			continue
		}
		ok, err := r.mergedAloneBy(ctx, rc, class, p)
		if err != nil {
			return auditState{}, fmt.Errorf("read whose merge #%d is: %w", p.Number, err)
		}
		if ok {
			alone[p.Number] = true
		}
	}
	var l v1alpha1.TaskList
	if err := r.Client.List(ctx, &l, client.InNamespace(r.Namespace)); err != nil {
		return auditState{}, err
	}
	for i := range l.Items {
		o := &l.Items[i]
		if ref := o.Status.PullRequest; ref != nil && ref.ArmedAt != nil && ref.ArmedAt.After(answered) &&
			classOf(o) == class && r.onRepo(cfg, o, rc) {
			alone[ref.Number] = true
		}
	}
	delete(alone, n)
	st.Alone = len(alone)
	return st, nil
}

// mergedKey is the key, in Reconciler.audits, of whether a labelled merge counts (aloneRead).
type mergedKey auditKey

// mergedAloneBy is whether p's factory/auto-merged counts as class's merge, as in the breaker's ledger
// (trustedLabels): the merger's or a maintainer's, or a history that cannot say. A yes or a no is kept
// until the pull request changes; a change of the last minute may not show whole yet.
func (r *Reconciler) mergedAloneBy(ctx context.Context, rc *config.Repository, class string, p forge.LabelledPull) (bool, error) {
	key := mergedKey{repo: rc.Name, label: AutoMergedLabel(class), n: p.Number}
	if v, ok := r.audits.Load(key); ok && p.UpdatedAt.Equal(v.(aloneRead).at) {
		return v.(aloneRead).counts, nil
	}
	trusted, err := r.trustedLabels(ctx, rc, []forge.LabelledPull{p}, key.label)
	if err != nil {
		return false, err
	}
	counts := len(trusted) > 0
	if !p.UpdatedAt.IsZero() && r.Now().Sub(p.UpdatedAt) > wrongKept {
		r.audits.Store(key, aloneRead{p.UpdatedAt, counts})
	}
	return counts, nil
}

// aloneRead is mergedAloneBy's answer and when the pull request had last changed.
type aloneRead struct {
	at     time.Time
	counts bool
}

// auditRead is an auditState and when it was read.
type auditRead struct {
	auditState
	at time.Time
}

func (r *Reconciler) keepAuditState(rc *config.Repository, class string, st auditState) {
	r.auditStates.Store(auditKey{repo: rc.Name, label: AuditLabel(class)}, auditRead{st, r.Now()})
}

// auditAnswered is whether class no longer holds back what waits behind its audit, pull request n among
// it, on a reading at most auditStateKept old: many tasks wait at once, and the gate reads again.
func (r *Reconciler) auditAnswered(ctx context.Context, cfg *config.Config, rc *config.Repository, class string, n int) (bool, error) {
	var st auditState
	if v, ok := r.auditStates.Load(auditKey{repo: rc.Name, label: AuditLabel(class)}); ok && r.Now().Sub(v.(auditRead).at) < auditStateKept {
		st = v.(auditRead).auditState
	} else {
		var err error
		if st, err = r.auditState(ctx, cfg, rc, class, n); err != nil {
			return false, err
		}
		r.keepAuditState(rc, class, st)
	}
	return auditReason(st, cfg.MergeGuardrails.Audit()) != reasonAuditPending, nil
}

// openQuestion is the pull request class's open question is on, as a reading of the last minute has it, else 0.
func (r *Reconciler) openQuestion(rc *config.Repository, class string) int {
	if v, ok := r.auditStates.Load(auditKey{repo: rc.Name, label: AuditLabel(class)}); ok && r.Now().Sub(v.(auditRead).at) < auditStateKept {
		return v.(auditRead).On
	}
	return 0
}

// seenKey names, in Reconciler.audits, the head an audited pull request was last seen at.
type seenKey struct {
	repo string
	n    int
}

// seenHead is the head last seen, and the task's own at the time.
type seenHead struct{ task, head string }

// auditMoved is whether t's audited pull request is at a head the gate has not decided: the gate refuses
// it, which no run reported, so no approval merges it. The head is the one askAgain last saw; before its
// first look at the task's own head, after a revision or a restart, the one Maku last asked at.
func (r *Reconciler) auditMoved(cfg *config.Config, t *v1alpha1.Task) bool {
	if t.Status.Reason != reasonAuditSample || t.Status.PullRequest == nil {
		return false
	}
	if seen, ok := r.audits.Load(seenKey{repo: r.repo(cfg, t).Name, n: t.Status.PullRequest.Number}); ok && seen.(seenHead).task == t.Status.PullRequest.HeadSHA {
		return seen.(seenHead).head != t.Status.PullRequest.HeadSHA
	}
	keys := slices.Clone(t.Status.Narrated)
	for _, o := range t.Status.Outbox {
		keys = append(keys, o.Key)
	}
	prefix := fmt.Sprintf("human-%s-%d head=", reasonAuditSample, len(t.Status.Runs))
	for _, k := range slices.Backward(keys) {
		if head, ok := strings.CutPrefix(k, prefix); ok {
			return head != t.Status.PullRequest.HeadSHA
		}
	}
	return false
}

// movedKey names, in Reconciler.audits, a head of an audited pull request that nothing is to be asked at.
type movedKey struct {
	repo, head string
	n          int
}

// askAgain puts t's audit again at a new head of the same change, an "Update branch" or a rebase, so a
// maintainer's merge there is an agreement. It writes the first record once more, at that head, and
// decides nothing: the gate is not asked. Another change gets no record, and its merge is a wrong call.
func (r *Reconciler) askAgain(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) error {
	ref := t.Status.PullRequest
	if t.Status.Reason != reasonAuditSample || ref == nil || pr.State != "OPEN" || pr.HeadSHA == "" {
		return nil
	}
	r.audits.Store(seenKey{repo: r.repo(cfg, t).Name, n: pr.Number}, seenHead{task: ref.HeadSHA, head: pr.HeadSHA})
	if pr.HeadSHA == ref.HeadSHA {
		return nil
	}
	ev := narrate.AuditMoved(t, pr.HeadSHA)
	if slices.Contains(t.Status.Narrated, ev.Key) || slices.ContainsFunc(t.Status.Outbox, func(o v1alpha1.Narration) bool { return o.Key == ev.Key }) {
		return nil
	}
	rc := r.repo(cfg, t)
	key := movedKey{repo: rc.Name, head: pr.HeadSHA, n: pr.Number}
	if _, ok := r.audits.Load(key); ok {
		return nil
	}
	class, err := r.askedUnder(ctx, rc, pr, classOf(t))
	if err != nil || class == "" {
		return err
	}
	asked, ok, err := r.askedAt(ctx, rc, pr.Number, AuditLabel(class))
	if err != nil || !ok {
		return err
	}
	records, err := r.auditRecords(ctx, cfg, class, pr.Number, asked)
	if err != nil {
		return err
	}
	if len(records) == 0 {
		if r.Now().Sub(asked) > evidence.AuditRecordWithin { // none comes any more
			r.audits.Store(key, true)
		}
		return nil
	}
	first := records[0]
	change, err := r.changeAt(ctx, pr)
	if err != nil {
		return err
	}
	if change == "" || change != first.Change {
		r.audits.Store(key, true)
		return nil
	}
	ev.Body += "\n\n" + strings.Replace(first.Line, " head="+first.Head+" ", " head="+pr.HeadSHA+" ", 1)
	narrateOn(t, pr.Number, ev)
	return nil
}

var (
	// errNoAnswer: the end of an audit is nobody's answer, or cannot be proven one.
	errNoAnswer = errors.New("no answer to the audit")
	// errAuditMoved: the audit is no longer in the state it was listed in.
	errAuditMoved = errors.New("the audit moved since it was listed")
)

// unanswered is the key, in Reconciler.audits, of when an audit that ended without an answer had last
// changed.
type unanswered auditKey

// settleAudit is when class asked about pull request p, now ended, once a maintainer answered: zero
// when the end is no answer. It labels a wrong call; an agreement writes nothing. Both kinds of end are
// kept, no answer until the pull request changes: a change of the last minute may not show whole yet, so
// that reading is not kept.
func (r *Reconciler) settleAudit(ctx context.Context, cfg *config.Config, rc *config.Repository, class string, p forge.LabelledPull) (time.Time, error) {
	key := auditKey{repo: rc.Name, label: AuditLabel(class), n: p.Number, state: p.State}
	if at, ok := r.audits.Load(key); ok {
		return at.(time.Time), nil
	}
	none := time.Time{}
	if read, ok := r.audits.Load(unanswered(key)); ok && p.UpdatedAt.Equal(read.(time.Time)) {
		return none, nil
	}
	at, wrong, err := r.answer(ctx, cfg, rc, class, p)
	switch {
	case errors.Is(err, errNoAnswer):
		if !p.UpdatedAt.IsZero() && r.Now().Sub(p.UpdatedAt) > wrongKept {
			r.audits.Store(unanswered(key), p.UpdatedAt)
		}
		return none, nil
	case errors.Is(err, errAuditMoved): // the next pass lists it as it is
		return none, nil
	case err != nil:
		return none, err
	}
	if wrong {
		if err := r.merger(ctx).AddLabels(ctx, p.Number, WrongLabel); err != nil {
			return none, err
		}
		r.dropWrong(rc) // the read before the merge sees it
	}
	r.audits.Store(key, at)
	return at, nil
}

// answer is when class asked about pull request p, and whether the maintainer's answer is a wrong call
// still to be labelled. A factory/wrong of their own is an answer; the rest is evidence.AnswerAudit's,
// which the promotion count reads too.
func (r *Reconciler) answer(ctx context.Context, cfg *config.Config, rc *config.Repository, class string, p forge.LabelledPull) (at time.Time, wrong bool, err error) {
	at, ok, err := r.askedAt(ctx, rc, p.Number, AuditLabel(class))
	if err != nil {
		return at, false, err
	}
	if !ok {
		return at, false, errNoAnswer
	}
	pr, err := r.gh(ctx).PullRequest(ctx, p.Number)
	if err != nil {
		return at, false, err
	}
	if pr.State != p.State {
		return at, false, errAuditMoved
	}
	called, err := r.calledWrong(ctx, cfg, rc, pr)
	if errors.Is(err, forge.ErrEventsTruncated) {
		r.log().Warn("an audit whose label history is cut short: no answer", "pr", pr.Number, "class", class)
		return at, false, errNoAnswer
	}
	if err != nil || called {
		return at, false, err
	}
	end := evidence.AuditEnd{Merged: pr.State == "MERGED", By: pr.MergedBy, Head: pr.HeadSHA,
		Change: func() (string, error) { return r.change(ctx, pr.Number) }}
	if !end.Merged {
		st, err := r.gh(ctx).IssueState(ctx, pr.Number)
		if err != nil {
			return at, false, err
		}
		end.By = st.ClosedBy
	} else if end.Records, err = r.auditRecords(ctx, cfg, class, pr.Number, at); err != nil {
		return at, false, err
	} else if len(end.Records) == 0 {
		r.log().Warn("an audit without its record: neither an agreement nor a wrong call", "pr", pr.Number, "class", class)
	}
	res, err := evidence.AnswerAudit(ctx, rc, r.CanWrite, end)
	if err != nil {
		return at, false, err
	}
	wrong = res == evidence.AuditChanged
	if res == evidence.AuditUnanswered || wrong && config.HasLabel(pr.Labels, WrongLabel) {
		// With the label: a stranger's, and adding it again would leave no event of the merger's. The
		// poller takes it off.
		return at, false, errNoAnswer
	}
	return at, wrong, nil
}

// change is the fingerprint of pull request n's change, "" when GitHub will never show it whole.
func (r *Reconciler) change(ctx context.Context, n int) (string, error) {
	fs, err := r.merger(ctx).PullFiles(ctx, n)
	if errors.Is(err, forge.ErrDiffTooLarge) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return forge.Fingerprint(fs), nil
}

// changeAt is change at pr's head: GitHub lists a pull request's files at whatever head it has, so a head
// that moved meanwhile is an error, and the next pass decides the new one.
func (r *Reconciler) changeAt(ctx context.Context, pr forge.PR) (string, error) {
	change, err := r.change(ctx, pr.Number)
	if err != nil {
		return "", err
	}
	now, err := r.gh(ctx).PullRequest(ctx, pr.Number)
	if err == nil && now.HeadSHA != pr.HeadSHA {
		err = errors.New("the head moved")
	}
	return change, err
}

// settleFor is how long after its end a pull request's audit is tried again by its own task.
const settleFor = time.Hour

// settleEnded settles the audit of t's own ended pull request at once, its label on or off. The error of
// a known question is returned, so the next pass tries again: another decision of the policy may be far
// off. Past settleFor it is logged, as every other failure is: a refusal for good must not hold the task,
// and the policy's next decision settles every audit it lists.
func (r *Reconciler) settleEnded(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) error {
	if pr.State == "OPEN" {
		return nil
	}
	if ref := t.Status.PullRequest; ref != nil && ref.Number == pr.Number {
		ref.ChangedFiles = pr.ChangedFiles
	}
	rc := r.repo(cfg, t)
	class, err := r.askedUnder(ctx, rc, pr, "")
	if err == nil && class != "" {
		_, err = r.settleAudit(ctx, cfg, rc, class, forge.LabelledPull{Number: pr.Number, State: pr.State})
	}
	if err == nil {
		return nil
	}
	ended := pr.ClosedAt
	if pr.State == "MERGED" {
		ended = pr.MergedAt
	}
	if class != "" && r.Now().Sub(ended) < settleFor {
		return fmt.Errorf("settle the audit of #%d: %w", pr.Number, err)
	}
	r.log().Warn("audit not settled: the policy's next decision does", "task.id", t.Name, "pr", pr.Number, "err", err)
	return nil
}

// calledWrong is whether the merger or a maintainer already called the ended pr wrong (evidence.CalledWrong).
func (r *Reconciler) calledWrong(ctx context.Context, cfg *config.Config, rc *config.Repository, pr forge.PR) (bool, error) {
	evs, err := r.gh(ctx).LabelHistory(ctx, pr.Number, WrongLabel)
	if err != nil {
		return false, err
	}
	ended := pr.ClosedAt
	if pr.State == "MERGED" {
		ended = pr.MergedAt
	}
	_, once, err := evidence.CalledWrong(evs, ended, func(by string) (bool, error) { return evidence.Trusted(ctx, rc, by, r.CanWrite) }, cfg.FactoryLogin, r.Now())
	return once, err
}

// auditRecords are class's audit records on pull request n, oldest first (evidence.AuditRecords), on the
// factory's comments as it last wrote them.
func (r *Reconciler) auditRecords(ctx context.Context, cfg *config.Config, class string, n int, asked time.Time) ([]evidence.AuditRecord, error) {
	p, err := r.gh(ctx).Record(ctx, n)
	if err != nil {
		return nil, err
	}
	if p.CommentsCut { // anyone can write enough comments to push the question out of a record's pages
		if p.Comments, err = r.comments(ctx, cfg, n); err != nil {
			return nil, err
		}
	}
	if p, err = evidence.SettleComments(ctx, p, cfg.FactoryLogin, r.gh(ctx).CommentVersions); err != nil {
		return nil, err
	}
	return evidence.AuditRecords(p, class, cfg.FactoryLogin, asked), nil
}

// comments are all of pull request n's, as a record holds them, oldest first.
func (r *Reconciler) comments(ctx context.Context, cfg *config.Config, n int) ([]evidence.Comment, error) {
	cs, err := r.gh(ctx).AllComments(ctx, n)
	if err != nil {
		return nil, err
	}
	// GitHub dates comments to the second: the ID orders two of one second.
	slices.SortStableFunc(cs, func(a, b forge.Comment) int { return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.ID, b.ID)) })
	out := make([]evidence.Comment, 0, len(cs))
	for _, c := range cs {
		e := evidence.Comment{Node: c.NodeID, Author: evidence.Actor{Login: c.Author}, CreatedAt: c.At, Body: c.Body}
		if c.Edited && forge.SameLogin(c.Author, cfg.FactoryLogin) {
			if e.Editor, e.EditedAt, err = r.gh(ctx).CommentEditor(ctx, c.NodeID); err != nil {
				return nil, err
			}
		}
		out = append(out, e)
	}
	return out, nil
}
