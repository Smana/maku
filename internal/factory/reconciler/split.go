// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/coordination"
	"github.com/Smana/maku/internal/factory/fmetrics"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/ledger"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/taskid"
	"github.com/Smana/maku/internal/factory/triage"
)

// splitAtTriage offers the scoper a split (splitter design SL3, SP1, plan SR5): a task with an issue,
// in mode scoper, whose workflow's row (row, RowFor) resolves a split, on C7's own frontier verdict —
// status.classification.tier, which the control group never changes (OD-14), unless the row sets
// split.anyTier (SP1's option (b)): then every task of the class. Recorded at triage, so
// a config change never moves a task already triaged.
func (r *Reconciler) splitAtTriage(cfg *config.Config, t *v1alpha1.Task, row string, cl v1alpha1.Classification) {
	t.Spec.Split = nil
	if t.Spec.Issue == 0 || t.Spec.MaxMicroUSD > 0 || t.Spec.ScopeMode != string(config.ScopeScoper) {
		return
	}
	if p := cfg.SplitFor(t.Spec.Repository, t.Spec.PredictedClass, row); p != nil && (cl.Tier == "frontier" || p.AnyTier) {
		spec := &v1alpha1.SplitSpec{MaxChildren: p.MaxChildren, FamilyMicroUSD: config.MicroUSD(p.FamilyUSD), ChildTier: p.ChildTier}
		if p.Parallel > 1 {
			spec.Parallel = int32(min(p.Parallel, config.MaxParallelParts))
		}
		t.Spec.Split = spec
	}
}

// The split's reasons, label and verb (splitter design SL4, SL10, SL12; plan SR18).
const (
	ReasonSplitProposed  = "split_proposed"
	ReasonChildrenMerged = "children_merged"
	ReasonChildDropped   = "child_dropped"
	ReasonBudgetFamily   = "budget-family"
	LabelSplitProposed   = "factory/split-proposed"
	cmdSplit             = "/factory split"
)

// A split's states on its parent (SL14), and a child's outcomes.
const (
	SplitProposed   = "proposed"
	SplitApproved   = "approved"
	SplitDeclined   = "declined"
	SplitSuperseded = "superseded"
	SplitExpired    = "expired"
	SplitIgnored    = "ignored"
	// StopFamilyDropped is the stop annotation of a part stopped because its family ended Closed.
	StopFamilyDropped = "family_dropped"
	ChildLanded       = "landed"
	ChildDropped      = "dropped"
	ChildReverted     = "reverted"
)

// splitHandoff is the scoper's second answer (SL4, SR6): a split the task was offered goes to a
// maintainer; any other is ignored and counted, and the task runs on its scope.
func (r *Reconciler) splitHandoff(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, sc *envelope.Scope, sp *envelope.Split, seq int64) error {
	if t.Spec.Split == nil || len(sp.Children) > int(t.Spec.Split.MaxChildren) || sp.Validate() != nil {
		r.ignoreSplit(ctx, t, seq)
		return r.scopeEnd(ctx, cfg, t, sc, "ready", seq)
	}
	return r.proposeSplit(ctx, cfg, t, sc, sp, seq)
}

// ignoreSplit records and counts a split the factory will not propose (SL14).
func (r *Reconciler) ignoreSplit(ctx context.Context, t *v1alpha1.Task, seq int64) {
	t.Status.Split = &v1alpha1.SplitStatus{State: SplitIgnored, Seq: seq}
	r.noteStage(t, "split", "not_proposed")
	class := t.Spec.PredictedClass
	record(ctx, func(ctx context.Context) { r.Metrics.Split(ctx, class, SplitIgnored) })
}

// proposeSplit is SL4 (SR7): Escalated, split_proposed, one comment and the label, no child. Not
// end(), as bounce is not: the comment is the plan, and a proposal says nothing of the tier. The
// whole task's scope is recorded ready, so a /factory retry runs it whole with no second scoper run.
// The scoper's recommendation is noted on the still unresolved profile: an approved family counts
// on the parent, under its triage profile (R32), and the row keeps the counterfactual.
func (r *Reconciler) proposeSplit(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, sc *envelope.Scope, sp *envelope.Split, seq int64) error {
	r.recommend(cfg, t, t.Status.Profile, sc)
	t.Status.Scope = &v1alpha1.ScopeStatus{State: "ready", Seq: seq}
	t.Status.Split = &v1alpha1.SplitStatus{State: SplitProposed, Seq: seq, Of: int32(len(sp.Children))} //nolint:gosec // Validate bounds it to 2..5
	r.noteStage(t, "plan", planEffect(nil, scopeForEffect(sc), false, true))
	r.noteResult(t, "plan", ResultPassed, current(t).ID, "")
	class, n, name := t.Spec.PredictedClass, t.Spec.Issue, t.Name
	record(ctx, func(ctx context.Context) { r.Metrics.ScoperRun(ctx, class, "ready") })
	record(ctx, func(ctx context.Context) {
		if err := r.gh(ctx).AddLabels(ctx, n, LabelSplitProposed); err != nil {
			r.log().Warn("label not added", "task.id", name, "label", LabelSplitProposed, "err", err)
		}
	})
	tasks := make([]string, 0, len(sp.Children))
	for _, c := range sp.Children {
		tasks = append(tasks, c.Task)
	}
	r.releaseUnheld(ctx, t)
	r.to(t, v1alpha1.PhaseEscalated, ReasonSplitProposed)
	narrateLater(t, narrate.SplitProposed(t, sp.Why, tasks, r.repo(cfg, t).Maintainers, cfg.RoomsURL))
	r.outcome(ctx, cfg, t)
	return nil
}

// SplitDecisionAnnotation is the JSON shape stored on AnnotationSplitDecision by
// POST /v1/tasks/{task}/splits (phase G1).
type SplitDecisionAnnotation struct {
	Decision string `json:"decision"` // accept | decline
	By       string `json:"by"`
	Seq      int64  `json:"seq"`
}

// escalatedSplit is the escalated wait of a task with a split (SL4, SR8, SR9, phase G1). A
// proposed split waits for POST /v1/tasks/{task}/splits or /factory split, read before
// /factory retry. An approved parent, escalated on its family's budget, never runs an implementer:
// only its expiry ends it. done is false when escalated goes on as for any task.
func (r *Reconciler) escalatedSplit(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr forge.PR) (bool, error) {
	sp := t.Status.Split
	switch {
	case sp == nil:
		return false, nil
	case sp.State == SplitApproved:
		return true, r.expireEscalation(ctx, cfg, t)
	case sp.State != SplitProposed || t.Status.Reason != ReasonSplitProposed:
		return false, nil
	}
	if decision, c, ok, err := r.splitDecisionAnnotation(ctx, cfg, t); err != nil || ok {
		if err != nil {
			return false, err
		}
		if decision == "decline" {
			return true, r.declineSplit(ctx, cfg, t, c)
		}
		return true, r.approveSplit(ctx, cfg, t, c)
	}
	c, ok, err := r.command(ctx, cfg, t, pr, cmdSplit)
	if err != nil || !ok {
		return false, err
	}
	return true, r.approveSplit(ctx, cfg, t, c)
}

func (r *Reconciler) splitDecisionAnnotation(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (string, forge.Comment, bool, error) {
	raw := t.Annotations[v1alpha1.AnnotationSplitDecision]
	if raw == "" {
		return "", forge.Comment{}, false, nil
	}
	var dec SplitDecisionAnnotation
	if err := json.Unmarshal([]byte(raw), &dec); err != nil {
		return "", forge.Comment{}, false, nil
	}
	if dec.Seq != t.Status.Split.Seq || dec.By == "" || (dec.Decision != "accept" && dec.Decision != "decline") {
		return "", forge.Comment{}, false, nil
	}
	id := retryAnnotationID("split:" + raw)
	if slices.Contains(t.Status.Handled, id) || !r.repo(cfg, t).IsMaintainer(dec.By) || r.CanWrite == nil {
		return "", forge.Comment{}, false, nil
	}
	w, err := r.CanWrite(ctx, t.Spec.Repository, dec.By)
	if err != nil {
		return "", forge.Comment{}, false, fmt.Errorf("write check of %s: %w", dec.By, err)
	}
	if !w {
		return "", forge.Comment{}, false, nil
	}
	return dec.Decision, forge.Comment{ID: id, Author: dec.By, At: r.Now()}, true, nil
}

// declineSplit is SL4 (b) via POST /v1/tasks/{task}/splits (phase G1): the split is declined and
// the task runs whole on its existing scope, matching /factory retry on a proposed split.
func (r *Reconciler) declineSplit(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, c forge.Comment) error {
	if err := r.resolveRetried(ctx, cfg, t); err != nil {
		return err
	}
	markHandled(t, c.ID)
	r.leaveSplit(ctx, t, SplitDeclined)
	after := t.Status.Reason
	t.Status.Retries++
	t.Status.RetriedBy = v1alpha1.Person(c.Author)
	t.Status.NextTrigger = "retry"
	r.intervention(ctx, cfg, t, "retry")
	next := v1alpha1.PhaseQueued
	if t.Status.RoomRef == "" {
		next = v1alpha1.PhaseTriaged
	}
	r.to(t, next, "")
	narrateLater(t, narrate.Retrying(t, c.Author, after))
	return nil
}

// approveSplit is SL4 (a) and SL11: the approver pays for every part, so their day is checked first,
// as intake checks a labeller's (D4). The command is handled only once the ledger has answered, in
// the same status write as the outcome: a ledger read that fails leaves it for the next pass. A
// spent day is said once and the split keeps waiting; the approver comments `/factory split` again
// tomorrow. Approved, the parent waits in Split, and its next pass opens part 1.
func (r *Reconciler) approveSplit(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, c forge.Comment) error {
	person := v1alpha1.Person(c.Author)
	spent, err := r.daySpent(ctx, cfg, t, person)
	if err != nil {
		return err
	}
	markHandled(t, c.ID)
	if spent {
		narrateLater(t, narrate.ApproverOverBudget(t.Spec.Issue, person, cfg.Budgets.DailyMicroUSD(person), c.At))
		record(ctx, func(ctx context.Context) {
			r.Metrics.AdmissionRefused(fmetrics.WithPrincipal(ctx, person), "person_budget_exhausted") // the approver (SI4)
		})
		return nil
	}
	r.leaveSplit(ctx, t, SplitApproved)
	t.Status.Split.ApprovedBy = person
	r.intervention(ctx, cfg, t, "split")
	r.to(t, v1alpha1.PhaseSplit, "")
	return nil
}

// daySpent is D4 for an approver: with per-person caps on, person's day already spent. Enforced it
// refuses; in shadow it only logs. Queued's reservation per run stays the exact check (D3).
func (r *Reconciler) daySpent(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, person string) (bool, error) {
	b := cfg.Budgets
	if !b.PerPerson.Enabled || r.Ledger == nil {
		return false, nil
	}
	used, err := ledger.DayUsed(ctx, r.Ledger, r.Namespace, person, r.Now())
	if err != nil {
		return false, err // no answer is no refusal: the command waits for the next pass
	}
	day := b.DailyMicroUSD(person)
	if used < day {
		return false, nil
	}
	if !b.EnforcePrincipal {
		r.log().Info("approver's day is spent (shadow)", "task.id", t.Name, "person", person, "used_micro_usd", used, "cap_micro_usd", day)
		return false, nil
	}
	return true, nil
}

// leaveSplit is a split_proposed task leaving its wait (SL4, SL14): the label goes, and the split's
// state is set and counted once. Called before the transition, while the reason still says so.
func (r *Reconciler) leaveSplit(ctx context.Context, t *v1alpha1.Task, state string) {
	sp := t.Status.Split
	if sp == nil || sp.State != SplitProposed || t.Status.Phase != v1alpha1.PhaseEscalated || t.Status.Reason != ReasonSplitProposed {
		return
	}
	sp.State = state
	switch state {
	case SplitApproved:
		r.noteStage(t, "split", "proposed_accepted")
	case SplitDeclined, SplitSuperseded, SplitExpired:
		r.noteStage(t, "split", "proposed_declined")
	}
	class, n, name := t.Spec.PredictedClass, t.Spec.Issue, t.Name
	record(ctx, func(ctx context.Context) { r.Metrics.Split(ctx, class, state) })
	record(ctx, func(ctx context.Context) {
		if err := r.gh(ctx).RemoveLabel(ctx, n, LabelSplitProposed); err != nil {
			r.log().Warn("label not removed", "task.id", name, "label", LabelSplitProposed, "err", err)
		}
	})
}

// family is the parent's children (SL14, SR4): the newest generation of each part by index, and
// every generation for the family's spend, read through the label the factory and the intake set.
func (r *Reconciler) family(ctx context.Context, p *v1alpha1.Task) (map[int32]*v1alpha1.Task, []v1alpha1.Task, error) {
	var l v1alpha1.TaskList
	if err := r.Client.List(ctx, &l, client.InNamespace(r.Namespace), client.MatchingLabels{v1alpha1.LabelParent: p.Name}); err != nil {
		return nil, nil, err
	}
	newest := map[int32]*v1alpha1.Task{}
	var all []v1alpha1.Task
	for i := range l.Items {
		c := &l.Items[i]
		if c.Spec.Parent == nil || c.Spec.Parent.Task != p.Name {
			continue // a label anyone could set names no family; the spec, which CEL fixes, does
		}
		all = append(all, *c)
		if o, ok := newest[c.Spec.Parent.Index]; !ok || newer(c, o) {
			newest[c.Spec.Parent.Index] = c
		}
	}
	return newest, all, nil
}

// newer: a's generation follows b's (SR13). The API server stamps creation to the second; on a tie,
// a re-labelled generation (an issue key) follows the factory's own (a split key); then the name.
func newer(a, b *v1alpha1.Task) bool {
	if !a.CreationTimestamp.Equal(&b.CreationTimestamp) {
		return b.CreationTimestamp.Before(&a.CreationTimestamp)
	}
	ai, bi := strings.HasPrefix(a.Spec.Source.Key, "github:issue:"), strings.HasPrefix(b.Spec.Source.Key, "github:issue:")
	if ai != bi {
		return ai
	}
	return a.Name > b.Name // a deterministic last resort, the same whichever list order
}

// spend is what a task's runs cost, a run the meter could not price at the reference rate the day
// ledger charges it (TC7), and one with no tokens at all at its whole reservation (review #518):
// a family's cap never counts an unpriced run as $0 (coordination.RunCharge).
func spend(t *v1alpha1.Task) int64 {
	var sum int64
	for _, rec := range t.Status.Runs {
		sum += coordination.RunCharge(t.Spec.Budget, rec)
	}
	return sum
}

// familyLeft is SL10: the family's cap less what the parent and every child (the Tasks whose
// spec.parent names it, as family() reads them), of every generation, spent. Read when a part opens and at its triage: parts run one at a time, so nothing else spends.
func (r *Reconciler) familyLeft(ctx context.Context, p *v1alpha1.Task) (int64, error) {
	_, all, err := r.family(ctx, p)
	if err != nil {
		return 0, err
	}
	left := p.Spec.Split.FamilyMicroUSD - spend(p)
	for i := range all {
		left -= spend(&all[i])
	}
	return left, nil
}

// childBudget is a part's caps (SL9, SL10): its tier's, its task cap no more than the family has left.
func (r *Reconciler) childBudget(cfg *config.Config, p *v1alpha1.Task, left int64) v1alpha1.Budget {
	b := triage.BudgetFor(cfg, p.Spec.Split.ChildTier)
	b.TaskMicroUSD = min(b.TaskMicroUSD, left)
	// A run the meter cannot price holds the part to TaskTokens (usdCapped), and spend() charges
	// such a run at the reference rate: bound the tokens by what the family has left at that rate,
	// so the fallback cannot spend past the family's USD cap, and a priced run is still USD-capped.
	// Chosen over refusing the unpriced part's next run: the part keeps working inside a bound.
	if lt := int64(float64(max(left, 0)) / config.RefUSDPerMToken); b.TaskTokens <= 0 || lt < b.TaskTokens {
		b.TaskTokens = lt
	}
	return b
}

// partFits: the part's cap holds one whole run (runFits' rule, owner 2026-10-07). A tier with a USD
// price is USD-capped, so only dollars decide; one without keeps its token cap, which the family's
// remaining dollars narrow (childBudget).
func (r *Reconciler) partFits(cfg *config.Config, p *v1alpha1.Task, left int64) bool {
	b := r.childBudget(cfg, p, left)
	if cfg.Tiers[p.Spec.Split.ChildTier].TaskUSD > 0 {
		return b.TaskMicroUSD > 0 && b.TaskMicroUSD >= b.RunMicroUSD
	}
	return b.TaskTokens > 0 && b.TaskTokens >= b.RunTokens
}

// splitPlan reads the parent's validated split from the room handoff status.split names.
func (r *Reconciler) splitPlan(ctx context.Context, p *v1alpha1.Task) (*envelope.Split, error) {
	seq := p.Status.Split.Seq
	evs, _, err := r.Rooms.EventsSince(ctx, p.Status.RoomRef, seq-1, func(e envelope.Event) bool {
		return e.Seq == seq && e.Type == envelope.Handoff
	})
	if err != nil {
		return nil, err
	}
	var h envelope.HandoffPayload
	if len(evs) == 0 || json.Unmarshal(evs[0].Payload, &h) != nil || h.FromRole != "triager" || h.Split == nil ||
		h.Split.Validate() != nil {
		return nil, fmt.Errorf("task %s: the handoff at seq %d holds no valid split", p.Name, seq)
	}
	return h.Split, nil
}

// childScope is part k of the parent's split: the handoff status.split names, checked again.
func (r *Reconciler) childScope(ctx context.Context, p *v1alpha1.Task, k int32) (*envelope.Scope, error) {
	sp, err := r.splitPlan(ctx, p)
	if err != nil {
		return nil, err
	}
	if int(k) < 1 || int(k) > len(sp.Children) {
		return nil, fmt.Errorf("task %s: the handoff at seq %d holds no part %d", p.Name, p.Status.Split.Seq, k)
	}
	return &sp.Children[k-1], nil
}

// taskScopeOf is a part's scope as the Task keeps it.
func taskScopeOf(s *envelope.Scope) *v1alpha1.TaskScope {
	out := &v1alpha1.TaskScope{
		State: s.State, Task: s.Task, Touches: s.Touches, Leave: s.Leave, Plan: s.Plan, Assumptions: s.Assumptions,
		Files: slices.Clone(s.Files), Checks: slices.Clone(s.Checks),
	}
	for _, a := range s.Acceptance {
		out.Acceptance = append(out.Acceptance, v1alpha1.TaskAcceptance{Check: a.Check, Proves: a.Proves})
	}
	return out
}

// envelopeScope is taskScopeOf's inverse: a part's scope as the brief renders it.
func envelopeScope(s *v1alpha1.TaskScope) envelope.Scope {
	out := envelope.Scope{
		State: s.State, Task: s.Task, Touches: s.Touches, Leave: s.Leave, Plan: s.Plan, Assumptions: s.Assumptions,
		Files: slices.Clone(s.Files), Checks: slices.Clone(s.Checks),
	}
	for _, a := range s.Acceptance {
		out.Acceptance = append(out.Acceptance, envelope.Acceptance{Check: a.Check, Proves: a.Proves})
	}
	return out
}

// openChild opens part k (SL7, SL8, SR10): its issue, found by its marker or created, and its Task,
// recorded on the parent in this pass. Each step is idempotent, so a replay after a lost status
// write opens no second issue and creates no second Task.
func (r *Reconciler) openChild(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, k int32) error {
	sp := t.Status.Split
	sc, err := r.childScope(ctx, t, k)
	if err != nil {
		return err
	}
	iss, err := r.childIssue(ctx, cfg, t, k, sc)
	if err != nil {
		return err
	}
	key := taskid.SplitKey(t.Name, int(k))
	name := taskid.Name(key)
	c := &v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: r.Namespace,
			Labels: map[string]string{v1alpha1.LabelIssue: strconv.Itoa(iss.Number), v1alpha1.LabelParent: t.Name}},
		Spec: v1alpha1.TaskSpec{
			Source: v1alpha1.Source{Kind: "issue", Ref: fmt.Sprintf("%s#%d", t.Spec.Repository, iss.Number), Key: key,
				RequestedBy: sp.ApprovedBy, Trust: t.Spec.Source.Trust, ContentSHA256: t.Spec.Source.ContentSHA256},
			Repository: t.Spec.Repository, Issue: iss.Number, IssueAuthor: t.Spec.IssueAuthor, Text: t.Spec.Text, DataClass: t.Spec.DataClass,
			Parent: &v1alpha1.Parent{Task: t.Name, Issue: t.Spec.Issue, Index: k, Of: sp.Of},
			Scope:  taskScopeOf(sc),
		},
	}
	if err := r.Client.Create(ctx, c); err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("open part %d of %s: %w", k, t.Name, err)
	}
	if !slices.ContainsFunc(sp.Children, func(c v1alpha1.SplitChild) bool { return c.Index == k }) {
		sp.Children = append(sp.Children, v1alpha1.SplitChild{Index: k, Issue: iss.Number, Task: name})
	}
	narrateLater(t, narrate.SplitPart(t, k, iss.Number))
	return nil
}

// childIssue is part k's issue (SL8): the one the factory opened already, by its marker among the
// issues labelled child-of the parent, open or closed; else a new one, whose sub-issue link is a
// view for people and never blocks.
func (r *Reconciler) childIssue(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, k int32, sc *envelope.Scope) (forge.Issue, error) {
	label, marker := v1alpha1.ChildOfLabel(t.Spec.Issue), narrate.SplitMarker(t.Name, int(k))
	found, err := r.gh(ctx).IssuesLabelled(ctx, label)
	if err != nil {
		return forge.Issue{}, err
	}
	for _, i := range found {
		if forge.SameLogin(i.Author, cfg.FactoryLogin) && strings.Contains(i.Body, marker) {
			return i, nil // a replay: the issue exists, its record was lost
		}
	}
	labels := []string{label}
	if c := t.Spec.PredictedClass; c != "" && c != "review" {
		labels = append(labels, "class:"+c) // the parent's class (SL6), applied by the factory: never read as a prediction (T3)
	}
	title, body := narrate.ChildIssue(t, k, sc, cfg.RoomsURL)
	iss, err := r.gh(ctx).CreateIssue(ctx, title, body, labels)
	if err != nil {
		return forge.Issue{}, err
	}
	if err := r.gh(ctx).AddSubIssue(ctx, t.Spec.Issue, iss.ID); err != nil {
		r.log().Warn("sub-issue link not added", "task.id", t.Name, "issue", iss.Number, "err", err)
	}
	return iss, nil
}

// receivedChild is a part's triage (SL5, SL9, SL10, SR11): its parent's spec but for its part, its
// tier and its cap; C7 is never asked. Every generation passes here, the factory's and a re-labelled
// one, so they are built alike.
func (r *Reconciler) receivedChild(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	reason, err := r.inherit(ctx, cfg, t)
	if err != nil {
		return err
	}
	if reason != "" {
		return r.end(ctx, cfg, t, v1alpha1.PhaseRejected, reason)
	}
	status := t.Status // Update returns the server's status into t; keep ours
	if err := r.Client.Update(ctx, t); err != nil {
		return err
	}
	t.Status = status
	t.Status.Classification = &v1alpha1.Classification{Tier: t.Spec.Budget.Tier, Classifier: "split", Fallback: "static"}
	r.noteResult(t, "plan", ResultPassed, "", "") // the approved split's
	recordConfig(cfg, t)
	r.to(t, v1alpha1.PhaseTriaged, "")
	return nil
}

// inherit fills a part's spec from its parent; reason is why it cannot run.
func (r *Reconciler) inherit(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (string, error) {
	var p v1alpha1.Task
	switch err := r.Client.Get(ctx, types.NamespacedName{Namespace: r.Namespace, Name: t.Spec.Parent.Task}, &p); {
	case apierrors.IsNotFound(err):
		return "parent_missing", nil
	case err != nil:
		return "", err
	}
	if p.Status.Phase != v1alpha1.PhaseSplit || p.Spec.Split == nil || p.Status.Split == nil {
		return "parent_not_split", nil
	}
	left, err := r.familyLeft(ctx, &p)
	if err != nil {
		return "", err
	}
	if !r.partFits(cfg, &p, left) {
		return ReasonBudgetFamily, nil
	}
	b := r.childBudget(cfg, &p, left)
	if t.Spec.Scope == nil { // a re-labelled generation: the part's scope from the parent's split
		sc, err := r.childScope(ctx, &p, t.Spec.Parent.Index)
		if err != nil {
			return "", err
		}
		t.Spec.Scope = taskScopeOf(sc)
	}
	// SC9: the snapshot a maintainer labelled wins over an agent's reading, so a part keeps it whole.
	t.Spec.Text, t.Spec.Source.ContentSHA256 = p.Spec.Text, p.Spec.Source.ContentSHA256
	t.Spec.PredictedClass, t.Spec.DataClass = p.Spec.PredictedClass, p.Spec.DataClass // SL6: the parent's class
	t.Spec.Steering, t.Spec.ScopeMode, t.Spec.Loop, t.Spec.Search = p.Spec.Steering, p.Spec.ScopeMode, p.Spec.Loop, p.Spec.Search
	t.Spec.Template, t.Spec.Budget = triage.Matrix(p.Spec.PredictedClass, "issue", b.Tier), b
	// R39: the family's membership in the evaluation is written here, the one place a part reads
	// its parent; its merge reads the mark and never the parent.
	t.Status.Evaluated = p.Status.Profile != nil
	if t.Labels == nil {
		t.Labels = map[string]string{}
	}
	t.Labels[v1alpha1.LabelParent] = p.Name
	return "", nil
}

// splitting is the parent's wait in Split (SL7, SL12, SR13, phase H3): it records each part's
// outcome from its newest generation, ends the family on a revert or a drop, opens the next
// eligible part(s) (at most 2 when parallel == 2, disjoint files, valid checks, and no dependency
// between them; 1 otherwise or after outside_declared_files serialises the family), and closes the
// parent when every part lands.
func (r *Reconciler) splitting(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	if _, _, err := r.observe(ctx, t); err != nil { // the scoper's late readings land (R49)
		return err
	}
	sp := t.Status.Split
	newest, _, err := r.family(ctx, t)
	if err != nil {
		return err
	}
	landedByIdx := make(map[int]bool, len(sp.Children))
	openedByIdx := make(map[int32]bool, len(sp.Children))
	var openChildren []v1alpha1.SplitChild
	anyEscalated := false
	for i := range sp.Children {
		c := &sp.Children[i]
		openedByIdx[c.Index] = true
		n := newest[c.Index]
		if n != nil {
			c.Task = n.Name
			if n.Status.Phase == v1alpha1.PhaseReverted {
				c.Outcome = ChildReverted
				return r.endFamily(ctx, cfg, t, newest, v1alpha1.PhaseClosed, ReasonChildDropped)
			}
		}
		if c.Outcome == ChildLanded {
			landedByIdx[int(c.Index)] = true
			continue
		}
		switch {
		case n == nil: // the part's create was lost with its write: open it again, by its marker
			return r.openChild(ctx, cfg, t, c.Index)
		case n.Status.Phase == v1alpha1.PhaseDone:
			c.Outcome = ChildLanded
			landedByIdx[int(c.Index)] = true
		case n.Status.Phase == v1alpha1.PhaseRejected && n.Status.Reason == ReasonBudgetFamily:
			return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, ReasonBudgetFamily)
		case v1alpha1.TerminalPhase(n.Status.Phase) || n.Status.Phase == v1alpha1.PhaseEscalated:
			if n.Status.Phase == v1alpha1.PhaseEscalated && n.Status.Reason == ReasonOutsideDeclaredFiles {
				sp.Serialised = true
			}
			iss, err := r.gh(ctx).Issue(ctx, c.Issue)
			if err != nil {
				return err
			}
			if iss.State == "CLOSED" {
				c.Outcome = ChildDropped
				return r.endFamily(ctx, cfg, t, newest, v1alpha1.PhaseClosed, ReasonChildDropped)
			}
			if n.Status.Phase == v1alpha1.PhaseEscalated {
				anyEscalated = true
			}
			openChildren = append(openChildren, *c)
		default:
			openChildren = append(openChildren, *c)
		}
	}
	if len(landedByIdx) == int(sp.Of) {
		if err := r.gh(ctx).CloseIssue(ctx, t.Spec.Issue); err != nil {
			return err // closing a closed issue is no error, so a replay closes again harmlessly
		}
		return r.endFamily(ctx, cfg, t, newest, v1alpha1.PhaseDone, ReasonChildrenMerged)
	}
	limit := 1
	if t.Spec.Split != nil && t.Spec.Split.Parallel >= config.MaxParallelParts && !sp.Serialised {
		limit = config.MaxParallelParts
	}
	if anyEscalated || len(openChildren) >= limit {
		return nil
	}
	left, err := r.familyLeft(ctx, t)
	if err != nil {
		return err
	}
	if len(openChildren) == 0 && !r.partFits(cfg, t, left) {
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, ReasonBudgetFamily) // SL10
	}
	if len(openChildren) > 0 && left <= 0 {
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, ReasonBudgetFamily)
	}
	var plan *envelope.Split
	if limit > 1 {
		plan, err = r.splitPlan(ctx, t)
		if err != nil {
			return err
		}
	}
	rc := r.repo(cfg, t)
	runReserve := runMicroUSD(triage.BudgetFor(cfg, t.Spec.Split.ChildTier))
	for len(openChildren) < limit {
		var nextIdx int32
		for k := int32(1); k <= sp.Of; k++ {
			if openedByIdx[k] {
				continue
			}
			if plan != nil {
				scK := plan.Children[k-1]
				depsReady := true
				for _, d := range scK.DependsOn {
					if !landedByIdx[d] {
						depsReady = false
						break
					}
				}
				if !depsReady {
					continue
				}
				if len(openChildren) > 0 {
					parallelOK := true
					for _, oc := range openChildren {
						if !partsCanRunTogether(k, scK, oc.Index, plan.Children[oc.Index-1], rc) {
							parallelOK = false
							break
						}
					}
					if !parallelOK {
						continue
					}
				}
			}
			nextIdx = k
			break
		}
		if nextIdx == 0 {
			break
		}
		effectiveLeft := left - int64(len(openChildren))*runReserve
		if !r.partFits(cfg, t, effectiveLeft) {
			if len(openChildren) == 0 {
				return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, ReasonBudgetFamily)
			}
			break
		}
		if err := r.openChild(ctx, cfg, t, nextIdx); err != nil {
			return err
		}
		openedByIdx[nextIdx] = true
		openChildren = append(openChildren, sp.Children[len(sp.Children)-1])
	}
	return nil
}

// endFamily ends the parent (SL12, SR14): one comment listing the parts and their pull requests,
// each part counted once, the tier unscored.
func (r *Reconciler) endFamily(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, newest map[int32]*v1alpha1.Task, phase, reason string) error {
	sp := t.Status.Split
	if phase == v1alpha1.PhaseClosed { // a part still running must not outlive its family (SL12)
		if err := r.stopOpenParts(ctx, sp, newest); err != nil {
			return err
		}
	}
	var parts []narrate.Part
	for _, c := range sp.Children {
		p := narrate.Part{Index: c.Index, Issue: c.Issue, Outcome: c.Outcome}
		if n := newest[c.Index]; n != nil && n.Status.PullRequest != nil {
			p.PR = n.Status.PullRequest.URL
		}
		parts = append(parts, p)
	}
	r.finish(ctx, cfg, t, phase, reason, narrate.SplitEnded(t, phase, reason, parts, r.repo(cfg, t).Maintainers...))
	return nil
}

// merged: the part's pull request has landed, so its watch (verify, revert) must finish (SL12).
func merged(n *v1alpha1.Task) bool {
	if n.Status.Phase == v1alpha1.PhaseMerged || n.Status.Phase == v1alpha1.PhaseVerifying {
		return true
	}
	return n.Status.PullRequest != nil && n.Status.PullRequest.MergedAt != nil
}

// stopOpenParts annotates the stop on every part whose newest generation has not ended, so a
// running part never merges on a tree without the part before it; each is recorded dropped.
func (r *Reconciler) stopOpenParts(ctx context.Context, sp *v1alpha1.SplitStatus, newest map[int32]*v1alpha1.Task) error {
	for i := range sp.Children {
		c := &sp.Children[i]
		n := newest[c.Index]
		if n == nil || v1alpha1.TerminalPhase(n.Status.Phase) || c.Outcome != "" || merged(n) {
			continue
		}
		patch := client.MergeFrom(n.DeepCopy())
		if n.Annotations == nil {
			n.Annotations = map[string]string{}
		}
		n.Annotations[v1alpha1.AnnotationStop] = StopFamilyDropped
		if err := r.Client.Patch(ctx, n, patch); err != nil {
			return client.IgnoreNotFound(err)
		}
		c.Outcome = ChildDropped
	}
	return nil
}

// countFamily counts each opened part once, with its recorded outcome (SL14), when an approved
// parent ends; a part still running when its parent stops has none and is not counted.
func (r *Reconciler) countFamily(ctx context.Context, t *v1alpha1.Task) {
	sp := t.Status.Split
	if sp == nil || sp.State != SplitApproved {
		return
	}
	class := t.Spec.PredictedClass
	for _, c := range sp.Children {
		if o := c.Outcome; o != "" {
			record(ctx, func(ctx context.Context) { r.Metrics.SplitChild(ctx, class, o) })
		}
	}
}

// tellParent is SP6: a part reverted after its parent closed, or while it waits Escalated on its
// family's budget, comments on the parent issue, once. While the parent is in Split, its own pass
// ends the family on the revert (SL12). It is best effort: GitHub's revert is not idempotent, so a
// failure here must never fail the revert that already opened its pull request.
func (r *Reconciler) tellParent(ctx context.Context, t *v1alpha1.Task, revert int) {
	if t.Spec.Parent == nil {
		return
	}
	closed, tell := false, false
	err := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		var p v1alpha1.Task // fresh on every attempt: the conflict is a newer write
		if err := r.Client.Get(ctx, types.NamespacedName{Namespace: r.Namespace, Name: t.Spec.Parent.Task}, &p); err != nil {
			return client.IgnoreNotFound(err)
		}
		switch {
		case p.Status.Phase == v1alpha1.PhaseDone:
			closed, tell = true, true
		case p.Status.Phase == v1alpha1.PhaseEscalated && p.Status.Split != nil && p.Status.Split.State == SplitApproved:
			// Waiting on budget-family: the part no longer stands, so the parent's expiry must not count it landed.
			for i := range p.Status.Split.Children {
				if c := &p.Status.Split.Children[i]; c.Index == t.Spec.Parent.Index {
					c.Outcome = ChildReverted
				}
			}
			if err := r.Client.Status().Update(ctx, &p); err != nil {
				return err
			}
			tell = true
		}
		return nil
	})
	if err != nil {
		r.log().Warn("the parent was not told of a reverted part", "task.id", t.Name, "parent", t.Spec.Parent.Task, "err", err)
	}
	if tell {
		narrateOn(t, t.Spec.Parent.Issue, narrate.PartReverted(t, revert, closed))
	}
}
