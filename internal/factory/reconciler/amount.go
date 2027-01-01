// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"cmp"
	"context"
	"fmt"

	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/triage"
	"github.com/Smana/maku/internal/projectstart"
)

// awaitAmount gives t its part of the amount of pr, its project: t's cap becomes the lower of its workflow's ceiling
// and what the project's other tasks leave. It reports whether that part is too small for t's next run: t then waits
// for more, and holds none of it meanwhile. One that its workflow's ceiling stops is not waiting, and one whose
// project was stopped since it started keeps the cap it has.
func (r *Reconciler) awaitAmount(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, pr *v1alpha1.Project) (bool, error) {
	if !stillAsked(pr, t) {
		return false, nil
	}
	share, err := r.share(ctx, t, pr)
	if err != nil {
		return true, err
	}
	next, role := t.DeepCopy(), nextRunRole(cfg, t)
	next.Spec.Budget = ownBudget(cfg, t)
	allowed := runFitsForCfg(cfg, next, role)
	next.Spec.Budget = triage.Share(next.Spec.Budget, share)
	if allowed && !runFitsForCfg(cfg, next, role) {
		r.to(t, v1alpha1.PhaseTriaged, v1alpha1.WaitingProjectAmount)
		return true, nil
	}
	if t.Spec.Budget == next.Spec.Budget {
		return false, nil
	}
	t.Spec.Budget = next.Spec.Budget
	status := t.Status // Update returns the server's status into t; keep ours
	if err := r.Client.Update(ctx, t); err != nil {
		return true, fmt.Errorf("write a task's part of its project's amount: %w", err)
	}
	t.Status = status
	return false, nil
}

// share is the most t may cost in all, as far as the amount of pr, its project, goes. The project's tasks are read past
// the cache: of two issues that become ready in the same second, the second knows what the first took.
func (r *Reconciler) share(ctx context.Context, t *v1alpha1.Task, pr *v1alpha1.Project) (int64, error) {
	if pr == nil {
		return 0, nil
	}
	var tasks v1alpha1.TaskList
	if err := r.Ledger.List(ctx, &tasks, client.InNamespace(r.Namespace), client.MatchingLabels{v1alpha1.LabelProject: pr.Name}); err != nil {
		return 0, fmt.Errorf("list a project's tasks: %w", err)
	}
	return projectstart.Share(pr, tasks.Items, t), nil
}

// ownBudget is what t's workflow lets it spend, whatever its project has left. A tier capped in tokens alone counts at
// the reference rate, as in the day's ledger (TC7).
func ownBudget(cfg *config.Config, t *v1alpha1.Task) v1alpha1.Budget {
	b := triage.Ceiling(triage.BudgetFor(cfg, t.Spec.Budget.Tier), t.Spec.MaxMicroUSD)
	b.RunMicroUSD, b.TaskMicroUSD = runMicroUSD(b), cmp.Or(b.TaskMicroUSD, config.RefMicroUSD(b.TaskTokens))
	return b
}

// awaitDay reports whether a project's task, about to start, must wait for the next day because today's tasks are
// used (PJ10). Any other task is refused at its admission instead (admit).
func (r *Reconciler) awaitDay(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
	if t.Spec.Project == nil || len(t.Status.Runs) > 0 {
		return false, nil
	}
	used, err := r.dayUsed(ctx, cfg, t)
	if used {
		t.Status.Reason = v1alpha1.WaitingTaskLimit
	}
	return used || err != nil, err
}

// dayUsed reports whether the tasks other than t used today's limit (§6.2).
func (r *Reconciler) dayUsed(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
	today, err := r.countTasks(ctx, func(o *v1alpha1.Task) bool {
		return o.Name != t.Name && v1alpha1.SpendsDailyCap(o, r.Now())
	})
	return err == nil && today >= cfg.Caps.TasksPerDay, err
}
