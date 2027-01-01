// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/dependency"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
)

// Dependency wait and drop reasons (phase H2).
const (
	ReasonWaitingDependency = "waiting_dependency"
	ReasonDependencyDropped = "dependency_dropped"
)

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
func (r *Reconciler) sayClosed(ctx context.Context, t *v1alpha1.Task, d dependency.Issue) error {
	if d.Closed == "" {
		return nil
	}
	return narrate.Room(ctx, r.Rooms, t, "dependency-"+strconv.Itoa(d.Number), d.Closed+".", func(ctx context.Context) error {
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
		if d.Why != "" && (w == nil || lost(d.Why) && !lost(w.Why)) {
			w = &v1alpha1.WaitsFor{Issue: int32(d.Number), Why: d.Why} //nolint:gosec // an int32 of spec.dependsOn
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
func (r *Reconciler) dependencies(ctx context.Context, repository string, numbers []int) ([]dependency.Issue, error) {
	rd, err := r.dependencyReader(ctx, repository)
	if err != nil {
		return nil, err
	}
	deps, err := rd.Read(ctx, numbers)
	if err != nil || slices.ContainsFunc(deps, func(d dependency.Issue) bool { return d.Why != "" }) {
		return deps, err
	}
	return deps, rd.Reverts(ctx, deps)
}

// readDependencies is dependencies without the search for a person's revert.
func (r *Reconciler) readDependencies(ctx context.Context, repository string, numbers []int) ([]dependency.Issue, error) {
	rd, err := r.dependencyReader(ctx, repository)
	if err != nil {
		return nil, err
	}
	return rd.Read(ctx, numbers)
}

// dependencyReader reads the issues of repository, the one this pass serves.
func (r *Reconciler) dependencyReader(ctx context.Context, repository string) (dependency.Reader, error) {
	var tasks v1alpha1.TaskList
	if err := r.Client.List(ctx, &tasks, client.InNamespace(r.Namespace)); err != nil {
		return dependency.Reader{}, fmt.Errorf("list the tasks a task waits for: %w", err)
	}
	return dependency.Reader{Forge: r.gh(ctx), Repository: repository, Tasks: tasks.Items, Now: r.Now()}, nil
}
