// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/evidence"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
)

// Dependency wait and drop reasons (phase H2).
const (
	ReasonWaitingDependency = "waiting_dependency"
	ReasonDependencyDropped = "dependency_dropped"
)

// revertEndClosed marks a task whose revert pull request was closed without merging (revertWatch).
const revertEndClosed = "revert-end-closed"

// dependency is one issue a task's work comes after, as this pass read it.
type dependency struct {
	issue    int
	why      string    // v1alpha1.Wait*, "" once its work is done
	done     time.Time // when its work was last done
	merged   time.Time // when one of its pull requests last merged, zero for none known
	reverted time.Time // when one of them was last reverted, zero for never
	pulls    []int     // its pull requests, as far as they are known
	closed   string    // who closed it as completed, in words, when no merge Maku knows of did the work
	open     bool      // its issue is open, as this pass read it
}

// awaitDependencies reports whether t still waits for an issue it depends on, and records which: it holds
// no run and no slot until then, or until a maintainer starts it anyway (WS12). One that is dropped or
// missing is asked about (WS6). A read that fails leaves it waiting, and the retried pass asks again.
func (r *Reconciler) awaitDependencies(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
	if len(t.Spec.DependsOn) == 0 || t.Status.StartAnyway {
		return false, nil
	}
	if t.Status.WaitsFor == nil {
		t.Status.WaitsFor = &v1alpha1.WaitsFor{Issue: t.Spec.DependsOn[0], Why: v1alpha1.WaitOpen}
	} else if started, err := r.startedAnyway(ctx, cfg, t); started || err != nil {
		return !started, err
	}
	t.Status.Reason = ReasonWaitingDependency
	w, err := r.waitsFor(ctx, t)
	if err != nil {
		return true, err
	}
	t.Status.WaitsFor = w
	if w != nil && lost(w.Why) {
		r.to(t, v1alpha1.PhaseEscalated, ReasonDependencyDropped)
		narrateLater(t, narrate.DependencyLost(t, r.repo(cfg, t).Maintainers, cfg.RoomsURL))
		r.outcome(ctx, cfg, t)
	}
	return w != nil, nil
}

// dependencyReturn sends t, which asks about a dependency, back to Triaged once that issue is open again or
// done after all, and reports whether it did. A read that fails is no answer: the question stays.
func (r *Reconciler) dependencyReturn(ctx context.Context, t *v1alpha1.Task) bool {
	if t.Status.Reason != ReasonDependencyDropped {
		return false
	}
	w, err := r.waitsFor(ctx, t)
	if err != nil {
		r.log().Warn("dependency unreadable", "task.id", t.Name, "err", err)
		return false
	}
	t.Status.WaitsFor = w
	if w == nil {
		r.to(t, v1alpha1.PhaseTriaged, "")
	} else if !lost(w.Why) {
		r.to(t, v1alpha1.PhaseTriaged, ReasonWaitingDependency)
	}
	return t.Status.Phase == v1alpha1.PhaseTriaged
}

// startedAnyway applies a maintainer's plain retry of a task that waits, or of a split that asks about a
// part. It is read before the issues it waits for, so one that GitHub cannot read never holds it for good.
func (r *Reconciler) startedAnyway(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
	c, deeper, ok, err := r.retryAnnotation(ctx, cfg, t)
	if err == nil && (!ok || deeper) {
		c, ok, err = r.command(ctx, cfg, t, forge.PR{}, cmdRetry)
	}
	if err != nil || !ok {
		return false, err
	}
	r.retried(ctx, cfg, t, c, t.Status.Reason)
	return true, nil
}

// startAnyway is what a retry means to a task that waited for an issue or asked about one, its reason until
// then: it waits for none of them any more. A split goes on without the part it asked about.
func startAnyway(t *v1alpha1.Task, reason string) {
	switch reason {
	case ReasonWaitingDependency, ReasonDependencyDropped:
		t.Status.StartAnyway, t.Status.WaitsFor = true, nil
	case ReasonChildDropped:
		if c := askedPart(t); c != nil {
			c.Without = true
		}
		t.Status.WaitsFor = nil
	}
}

// sayWhoDidTheWork posts in t's room who closed the issues it waited for, once each: no merge of Maku's
// tells a reader why the task starts. It comes after the snapshot, the room's first message.
func (r *Reconciler) sayWhoDidTheWork(ctx context.Context, t *v1alpha1.Task) error {
	if len(t.Spec.DependsOn) == 0 || t.Status.StartAnyway { // started anyway, it waited for nobody's work
		return nil
	}
	deps, err := r.readDependencies(ctx, t.Spec.Repository, dependsOn(t))
	if err != nil {
		return err
	}
	for _, d := range deps {
		if err := r.sayClosed(ctx, t, d); err != nil {
			return err
		}
	}
	return nil
}

// sayClosed posts in t's room, once, who closed d's issue as completed, when nobody's merge says it. It
// writes a copy of t, since an update replaces what its caller still points into.
func (r *Reconciler) sayClosed(ctx context.Context, t *v1alpha1.Task, d dependency) error {
	if d.closed == "" {
		return nil
	}
	return narrate.Room(ctx, r.Rooms, t, "dependency-"+strconv.Itoa(d.issue), d.closed+".", func(ctx context.Context) error {
		written := t.DeepCopy()
		err := r.Client.Status().Update(ctx, written)
		t.ResourceVersion = written.ResourceVersion
		return err
	})
}

// waitsFor is the dependency that holds t back (spec.dependsOn), nil when none does. A dropped or a
// missing one comes before one still waited for, then the order the issue names them in.
func (r *Reconciler) waitsFor(ctx context.Context, t *v1alpha1.Task) (*v1alpha1.WaitsFor, error) {
	deps, err := r.dependencies(ctx, t.Spec.Repository, dependsOn(t))
	if err != nil {
		return nil, err
	}
	var w *v1alpha1.WaitsFor
	for _, d := range deps {
		if d.why != "" && (w == nil || lost(d.why) && !lost(w.Why)) {
			w = &v1alpha1.WaitsFor{Issue: int32(d.issue), Why: d.why} //nolint:gosec // an int32 of spec.dependsOn
		}
	}
	if w != nil && lost(w.Why) {
		behind, err := r.behind(ctx, t)
		if err != nil {
			return nil, err
		}
		w.Behind = int32(len(behind)) //nolint:gosec // tasks of one namespace
	}
	return w, nil
}

// behind are the tasks that wait for t's issue, directly or through one another, and never ran.
func (r *Reconciler) behind(ctx context.Context, t *v1alpha1.Task) ([]*v1alpha1.Task, error) {
	var tasks v1alpha1.TaskList
	if err := r.Client.List(ctx, &tasks, client.InNamespace(r.Namespace)); err != nil {
		return nil, fmt.Errorf("list the tasks that wait behind one: %w", err)
	}
	var out []*v1alpha1.Task
	for issues := []int{t.Spec.Issue}; len(issues) > 0; issues = issues[1:] {
		for i := range tasks.Items {
			b := &tasks.Items[i]
			waits := len(b.Status.Runs) == 0 && !b.Status.StartAnyway && !v1alpha1.TerminalPhase(b.Status.Phase) && slices.Contains(dependsOn(b), issues[0])
			if waits && b.Name != t.Name && strings.EqualFold(b.Spec.Repository, t.Spec.Repository) && !slices.Contains(out, b) {
				out, issues = append(out, b), append(issues, b.Spec.Issue)
			}
		}
	}
	return out, nil
}

// dropBehind discards what waits behind t with it, while t asks about a dropped dependency or a lost part
// (WS6): each is told before t's own issue closes as not planned, or it would ask about that one in its turn.
func (r *Reconciler) dropBehind(ctx context.Context, t *v1alpha1.Task) error {
	if t.Status.Phase != v1alpha1.PhaseEscalated || t.Status.Reason != ReasonDependencyDropped && !asksAboutPart(t) {
		return nil
	}
	behind, err := r.behind(ctx, t)
	if err != nil {
		return err
	}
	for _, b := range behind {
		if err := r.askStop(ctx, b, "discard"); err != nil {
			return err
		}
	}
	return nil
}

// askStop annotates the stop value on t, for its own next pass; a task gone meanwhile needs none.
func (r *Reconciler) askStop(ctx context.Context, t *v1alpha1.Task, value string) error {
	patch := client.MergeFrom(t.DeepCopy())
	if t.Annotations == nil {
		t.Annotations = map[string]string{}
	}
	t.Annotations[v1alpha1.AnnotationStop] = value
	return client.IgnoreNotFound(r.Client.Patch(ctx, t, patch))
}

// dependsOn is the issues t's work comes after, in the order its issue names them.
func dependsOn(t *v1alpha1.Task) []int {
	out := make([]int, 0, len(t.Spec.DependsOn))
	for _, n := range t.Spec.DependsOn {
		out = append(out, int(n))
	}
	return out
}

// lost reports a dependency no wait brings back on its own: a person decides.
func lost(why string) bool { return why == v1alpha1.WaitDropped || why == v1alpha1.WaitMissing }

// dependencies are issues of repository, in their order. It looks for a revert on GitHub only when every
// one of them reads as done, since only then is their task about to start.
func (r *Reconciler) dependencies(ctx context.Context, repository string, issues []int) ([]dependency, error) {
	deps, err := r.readDependencies(ctx, repository, issues)
	if err != nil || slices.ContainsFunc(deps, func(d dependency) bool { return d.why != "" }) {
		return deps, err
	}
	return deps, r.readReverts(ctx, repository, deps)
}

// readDependencies is dependencies without the search for a person's revert.
func (r *Reconciler) readDependencies(ctx context.Context, repository string, issues []int) ([]dependency, error) {
	var tasks v1alpha1.TaskList
	if err := r.Client.List(ctx, &tasks, client.InNamespace(r.Namespace)); err != nil {
		return nil, fmt.Errorf("list the tasks a task waits for: %w", err)
	}
	deps := make([]dependency, 0, len(issues))
	for _, n := range issues {
		d := dependency{issue: n, pulls: []int{n}} // the number may be a pull request's own
		for i := range tasks.Items {
			if dt := &tasks.Items[i]; dt.Spec.Issue == n && strings.EqualFold(dt.Spec.Repository, repository) {
				if err := r.readTask(ctx, dt, &d); err != nil {
					return nil, err
				}
			}
		}
		if err := r.settleDependency(ctx, &d); err != nil {
			return nil, err
		}
		deps = append(deps, d)
	}
	return deps, nil
}

// readTask adds to d what dt, a task on its issue, says: when its pull request merged and when Maku reverted it.
func (r *Reconciler) readTask(ctx context.Context, dt *v1alpha1.Task, d *dependency) error {
	ref, since := dt.Status.PullRequest, cmp.Or(dt.Status.PhaseSince, &metav1.Time{Time: r.Now()}).Time
	if dt.Status.Phase == v1alpha1.PhaseReverted && !slices.Contains(dt.Status.Narrated, revertEndClosed) {
		d.reverted = latest(d.reverted, since)
	}
	if ref != nil && ref.Number > 0 {
		d.pulls = append(d.pulls, ref.Number)
	}
	switch {
	case ref != nil && ref.MergedAt != nil:
		d.merged = latest(d.merged, ref.MergedAt.Time)
	case dt.Status.Phase == v1alpha1.PhaseMerged, dt.Status.Phase == v1alpha1.PhaseVerifying,
		dt.Status.Phase == v1alpha1.PhaseDone && (ref != nil || dt.Status.Reason == ReasonChildrenMerged):
		d.merged = latest(d.merged, since)
	case ref != nil && ref.Number > 0: // a person may merge it after its task ended
		pr, err := r.gh(ctx).PullRequest(ctx, ref.Number)
		if err != nil {
			return fmt.Errorf("read the pull request a task waits for: %w", err)
		}
		if pr.State == "MERGED" {
			d.merged = latest(d.merged, pr.MergedAt)
		}
	}
	return nil
}

// settleDependency says from what d holds, and from its issue unless a merge already settles it, whether
// its work is done. A revert comes first: Maku's own leaves the issue closed as completed.
func (r *Reconciler) settleDependency(ctx context.Context, d *dependency) error {
	d.why, d.closed, d.open, d.done = "", "", false, d.merged
	if d.merged.After(d.reverted) {
		return nil
	}
	st, err := r.gh(ctx).IssueState(ctx, d.issue)
	if err != nil {
		return fmt.Errorf("read the issue a task waits for: %w", err)
	}
	d.open = !st.Closed && !st.Gone && !st.Moved
	closed := st.Closed && (d.reverted.IsZero() || st.ClosedAt.After(d.reverted))
	switch {
	case st.Gone, st.Moved:
		d.why = v1alpha1.WaitMissing
	case closed && (st.Reason == "not_planned" || st.Reason == "duplicate"):
		d.why = v1alpha1.WaitDropped
	case closed:
		d.done, d.closed = st.ClosedAt, fmt.Sprintf("#%d was closed as completed", d.issue)
		if st.ClosedBy != "" {
			d.closed += " by @" + st.ClosedBy
		}
	case !d.reverted.IsZero():
		d.why = v1alpha1.WaitReverted
	default:
		d.why = v1alpha1.WaitOpen
	}
	return nil
}

// readReverts settles again each of deps, all done, that a merged revert took back: one a person made
// with GitHub's button too, which no task records. An issue's linked pull requests are read only when
// some revert merged since the work was done.
func (r *Reconciler) readReverts(ctx context.Context, repository string, deps []dependency) error {
	since := r.Now()
	for _, d := range deps {
		if !d.done.IsZero() && d.done.Before(since) {
			since = d.done
		}
	}
	rs, err := r.gh(ctx).MergedReverts(ctx, since)
	if err != nil {
		return fmt.Errorf("look for a revert of what a task waits for: %w", err)
	}
	reverts := standingReverts(rs, repository)
	if len(reverts) == 0 {
		return nil
	}
	for i := range deps {
		d := &deps[i]
		if _, own := reverts[d.issue]; !own { // a pull request's number has no linked ones
			linked, err := r.gh(ctx).LinkedPullRequests(ctx, d.issue)
			if err != nil {
				return fmt.Errorf("read the pull requests of an issue a task waits for: %w", err)
			}
			for _, l := range linked {
				if l.State == "merged" && strings.EqualFold(l.Repository, repository) {
					d.pulls, d.merged = append(d.pulls, l.Number), latest(d.merged, l.MergedAt)
				}
			}
		}
		for _, n := range d.pulls {
			d.reverted = latest(d.reverted, reverts[n])
		}
		if !d.reverted.IsZero() {
			if err := r.settleDependency(ctx, d); err != nil {
				return err
			}
		}
	}
	return nil
}

// standingReverts are the pull requests a merged revert took back, and when, by the merge gate's rule
// (evidence.Reverted). A revert that was itself reverted since takes nothing back.
func standingReverts(rs []evidence.Revert, repository string) map[int]time.Time {
	slices.SortFunc(rs, func(a, b evidence.Revert) int { return b.MergedAt.Compare(a.MergedAt) }) // newest first
	out := map[int]time.Time{}
	for _, rv := range rs {
		if _, undone := out[rv.Number]; undone {
			continue
		}
		for n, at := range evidence.Reverted([]evidence.Revert{rv}, repository) {
			out[n] = latest(out[n], at)
		}
	}
	return out
}

// latest is the later of two times; the zero one is before every other.
func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
