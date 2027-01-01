// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/api/meta"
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

// awaitDependencies reports whether t, a task of pr when that is set, still waits for an issue its work comes
// after, and records which: it holds no run and no slot until then, or until a maintainer starts it anyway
// (WS12). One that is dropped or missing is asked about (WS6). A read that fails leaves it waiting, and the
// retried pass asks again.
func (r *Reconciler) awaitDependencies(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr *v1alpha1.Project) (bool, error) {
	if t.Status.StartAnyway || len(t.Status.Runs) > 0 {
		return false, nil
	}
	if t.Status.WaitsFor != nil {
		if started, err := r.startedAnyway(ctx, cfg, t); started || err != nil {
			return !started, err
		}
	}
	if pr != nil && !meta.IsStatusConditionTrue(pr.Status.Conditions, v1alpha1.ConditionProjectSynced) {
		return true, nil // GitHub could not be read: its links may have changed since
	}
	if first := firstNamed(pr, t); first == nil {
		t.Status.WaitsFor = nil
		return false, nil
	} else if t.Status.WaitsFor == nil {
		t.Status.WaitsFor = first
	}
	t.Status.Reason = ReasonWaitingDependency
	w, err := r.waitsFor(ctx, t, pr)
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

// firstNamed is the first that t waits for before any is read, nil when its work comes after none.
func firstNamed(pr *v1alpha1.Project, t *v1alpha1.Task) *v1alpha1.WaitsFor {
	own, others := comesAfter(pr, t)
	switch w := heldByLinks(pr, t); {
	case w != nil:
		return w
	case len(own) > 0:
		return &v1alpha1.WaitsFor{Issue: int32(own[0]), Why: v1alpha1.WaitOpen} //nolint:gosec // an int32 of spec.dependsOn, or of a link
	case len(others) > 0:
		return awaited(t, others[0])
	}
	return nil
}

// dependencyReturn sends t, which asks about a dependency, back to Triaged once that issue is open again or
// done after all, or once its project was stopped, and reports whether it did. A read that fails is no answer:
// the question stays.
func (r *Reconciler) dependencyReturn(ctx context.Context, t *v1alpha1.Task) bool {
	if t.Status.Reason != ReasonDependencyDropped {
		return false
	}
	pr, err := r.project(ctx, t)
	var w *v1alpha1.WaitsFor
	if err == nil && (t.Spec.Project == nil || stillAsked(pr, t)) {
		w, err = r.waitsFor(ctx, t, pr)
	}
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
	if t.Status.StartAnyway { // it waited for nobody's work
		return nil
	}
	deps, err := r.blockers(ctx, t)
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

// blockers are the issues that t's work comes after, with what became of each: its merge commit and time, or its
// closing time when nobody merged anything. It doesn't look for a person's revert, and says no more than that it is
// done for one of another repository.
func (r *Reconciler) blockers(ctx context.Context, t *v1alpha1.Task) ([]dependency.Issue, error) {
	pr, err := r.project(ctx, t)
	if err != nil {
		return nil, err
	}
	own, others := comesAfter(pr, t)
	if len(own) == 0 {
		return others, nil
	}
	deps, err := r.readDependencies(ctx, t.Spec.Repository, own)
	return append(deps, others...), err
}

// waitsFor is what holds t back among the issues its work comes after, nil when none does. A dropped or a
// missing one comes before one still waited for, then the order they are named in.
func (r *Reconciler) waitsFor(ctx context.Context, t *v1alpha1.Task, pr *v1alpha1.Project) (*v1alpha1.WaitsFor, error) {
	if w := heldByLinks(pr, t); w != nil {
		return w, nil
	}
	own, others := comesAfter(pr, t)
	read := r.dependencies
	if slices.ContainsFunc(others, unmet) {
		read = r.readDependencies // it waits whatever a search for reverts says
	}
	deps, err := read(ctx, t.Spec.Repository, own)
	if err != nil {
		return nil, err
	}
	var w *v1alpha1.WaitsFor
	for _, d := range append(deps, others...) {
		if unmet(d) && (w == nil || lost(d.Why) && !lost(w.Why)) {
			w = awaited(t, d)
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
	projects := map[string]*v1alpha1.Project{} // each read once
	after := make([][]string, len(tasks.Items))
	for i := range tasks.Items {
		b := &tasks.Items[i]
		if b.Name == t.Name || len(b.Status.Runs) > 0 || b.Status.StartAnyway || v1alpha1.TerminalPhase(b.Status.Phase) {
			continue
		}
		var pr *v1alpha1.Project
		if b.Spec.Project != nil {
			known := false
			if pr, known = projects[b.Spec.Project.Name]; !known {
				var err error
				if pr, err = r.project(ctx, b); err != nil {
					return nil, err
				}
				projects[b.Spec.Project.Name] = pr
			}
		}
		own, others := comesAfter(pr, b)
		for _, n := range own {
			after[i] = append(after[i], issueName(b.Spec.Repository, n))
		}
		for _, d := range others {
			after[i] = append(after[i], issueName(d.Repository, d.Number))
		}
	}
	var out []*v1alpha1.Task
	for issues := []string{issueName(t.Spec.Repository, t.Spec.Issue)}; len(issues) > 0; issues = issues[1:] {
		for i := range tasks.Items {
			if b := &tasks.Items[i]; slices.Contains(after[i], issues[0]) && !slices.Contains(out, b) {
				out, issues = append(out, b), append(issues, issueName(b.Spec.Repository, b.Spec.Issue))
			}
		}
	}
	return out, nil
}

// issueName is an issue across repositories, whose names GitHub compares without case.
func issueName(repository string, n int) string {
	return strings.ToLower(repository) + "#" + strconv.Itoa(n)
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

// unmet reports a dependency whose work is not done.
func unmet(d dependency.Issue) bool { return d.Why != "" }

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
	if err != nil || slices.ContainsFunc(deps, unmet) {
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
