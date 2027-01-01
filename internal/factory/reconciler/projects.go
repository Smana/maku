// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"fmt"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/dependency"
	"github.com/Smana/maku/internal/projectorder"
	"github.com/Smana/maku/internal/projectstart"
	"github.com/Smana/maku/internal/projectwire"
)

// ReasonProjectStopped ends a task that its project's Start speaks for no more.
const ReasonProjectStopped = "project_stopped"

// awaitStart reports whether t may not start yet, and records what for. It is the one place that says so, in the
// order of the project's page: what its project says, the issues its work comes after, the amount left, today's limit.
func (r *Reconciler) awaitStart(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
	if t.Spec.Project != nil && t.Status.PullRequest != nil { // one that runs again: its pull request may merge while it waits
		pr, err := r.readPR(ctx, t)
		if err != nil {
			return true, err
		}
		if ended, err := r.prEnded(ctx, cfg, t, pr); ended || err != nil {
			return true, err
		}
	}
	pr, err := r.project(ctx, t)
	if err != nil {
		return true, err
	}
	if held, err := r.heldByProject(ctx, cfg, t, pr); held || err != nil {
		return true, err
	}
	if waits, err := r.awaitDependencies(ctx, cfg, t, pr); waits || err != nil {
		return true, err
	}
	if short, err := r.awaitAmount(ctx, cfg, t, pr); short || err != nil {
		return true, err
	}
	return r.awaitDay(ctx, cfg, t)
}

// heldByProject reports whether pr, the project whose Start began t, keeps it from starting. A pause sends t back to
// wait. A Start that was stopped, or that no record holds any more, ends it: only the record proves that somebody
// asked for it.
func (r *Reconciler) heldByProject(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr *v1alpha1.Project) (bool, error) {
	switch {
	case t.Spec.Project == nil:
		return false, nil
	case !stillAsked(pr, t):
		return true, r.end(ctx, cfg, t, v1alpha1.PhaseStopped, ReasonProjectStopped)
	case projectstart.Paused(pr):
		r.to(t, v1alpha1.PhaseTriaged, v1alpha1.WaitingProjectPaused)
		t.Status.WaitsFor = nil
		return true, nil
	case t.Status.Reason == v1alpha1.WaitingProjectPaused: // resumed
		t.Status.Reason = ""
	}
	return false, nil
}

// stillAsked reports whether a Start that pr records still speaks for t.
func stillAsked(pr *v1alpha1.Project, t *v1alpha1.Task) bool {
	if pr == nil {
		return false
	}
	s := projectstart.StartOf(pr, t)
	return s != nil && s.Stopped == nil
}

// startsAnew reports whether t's next run starts work on its issue: its first one, and the one that a retry or a
// deeper attempt asks for. A review, a fix or a revision goes on with work that started.
func startsAnew(t *v1alpha1.Task) bool {
	return len(t.Status.Runs) == 0 || t.Status.NextTrigger == "retry" || t.Status.NextTrigger == TriggerEscalation
}

// project is the project whose Start began t, as it is now. nil for a task of none, and once the project is gone or
// this factory follows none.
func (r *Reconciler) project(ctx context.Context, t *v1alpha1.Task) (*v1alpha1.Project, error) {
	if t.Spec.Project == nil || r.Cfg.Current().Projects.Label == "" {
		return nil, nil
	}
	pr := &v1alpha1.Project{}
	err := r.Ledger.Get(ctx, types.NamespacedName{Namespace: r.Namespace, Name: t.Spec.Project.Name}, pr)
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the project of a task: %w", err)
	}
	return pr, nil
}

// memberOf is where t's issue stands among the members of its project pr, -1 for a task of no project and for an issue
// taken out of it since its Start.
func memberOf(pr *v1alpha1.Project, t *v1alpha1.Task) int {
	if pr == nil {
		return -1
	}
	return slices.IndexFunc(pr.Status.Members, func(m v1alpha1.ProjectMember) bool {
		return m.Issue == int32(t.Spec.Issue) && strings.EqualFold(m.Repository, t.Spec.Repository) //nolint:gosec // an issue number
	})
}

// comesAfter is the issues t's work comes after: those its own issue names (spec.dependsOn) and, in a project, those
// its links name. GitHub says what became of one in its repository (own); the project's poller, of any other.
func comesAfter(pr *v1alpha1.Project, t *v1alpha1.Task) (own []int, others []dependency.Issue) {
	own = dependsOn(t)
	i := memberOf(pr, t)
	if i < 0 {
		return own, nil
	}
	for _, b := range pr.Status.Members[i].BlockedBy {
		switch n := int(b.Issue); {
		case !strings.EqualFold(b.Repository, t.Spec.Repository):
			d := dependency.Issue{Repository: b.Repository, Number: n, Why: whyOf(b)}
			if b.Release != nil {
				d.Version = b.Release.Version
			}
			others = append(others, d)
		case !slices.Contains(own, n):
			own = append(own, n)
		}
	}
	return own, others
}

// whyOf is what b still holds back for, as the project's poller wrote it, in the words of a wait: empty once its work
// is done and, where its repository publishes releases, a version that counts has it.
func whyOf(b v1alpha1.ProjectBlocker) string {
	switch {
	case b.Done():
		return ""
	case b.Work == v1alpha1.WorkDone:
		return v1alpha1.WaitRelease
	case b.Work == "":
		return v1alpha1.WaitOpen
	}
	return b.Work // dropped and reverted are the same words
}

// heldByLinks is what t waits for before any issue it comes after is read: one it waits for in a circle, then one
// that GitHub counts and does not show.
func heldByLinks(pr *v1alpha1.Project, t *v1alpha1.Task) *v1alpha1.WaitsFor {
	i := memberOf(pr, t)
	if i < 0 {
		return nil
	}
	switch at := projectorder.Order(pr.Status.Members)[i]; at.Why {
	case projectwire.ReasonCircle:
		for _, b := range at.By {
			if b.Issue != pr.Status.Members[i].Issue || !strings.EqualFold(b.Repository, pr.Status.Members[i].Repository) {
				return awaited(t, dependency.Issue{Repository: b.Repository, Number: int(b.Issue), Why: v1alpha1.WaitCircle})
			}
		}
		if len(at.By) > 0 { // self-cycle fallback
			b := at.By[0]
			return awaited(t, dependency.Issue{Repository: b.Repository, Number: int(b.Issue), Why: v1alpha1.WaitCircle})
		}
	case projectwire.ReasonHidden:
		return &v1alpha1.WaitsFor{Why: v1alpha1.WaitHidden}
	}
	return nil
}

// awaited is d as t's status names it.
func awaited(t *v1alpha1.Task, d dependency.Issue) *v1alpha1.WaitsFor {
	w := &v1alpha1.WaitsFor{Issue: int32(d.Number), Why: d.Why} //nolint:gosec // an int32 of spec.dependsOn, or of a link
	if !strings.EqualFold(d.Repository, t.Spec.Repository) {
		w.Repository = d.Repository
	}
	return w
}
