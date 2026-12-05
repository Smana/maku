// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"errors"
	"fmt"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/skillremove"
)

// SkillRemover opens a removal pull request on a repository (run skills plan 4, D44).
type SkillRemover interface {
	RemoveSkill(ctx context.Context, repository, name string, issue int, evidence string) (skillremove.Result, error)
}

// receivedSkillRemoval acts on a `skill: remove` task at Received, before admission, overlap and
// triage: no room, no run, no model, and no daily task budget spent. It comments the outcome on the
// issue and ends the task; the pull request is held for a human like any skill change.
func (r *Reconciler) receivedSkillRemoval(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error {
	name := t.Spec.SkillRequest.Name
	if r.SkillRemover == nil {
		return r.end(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_removal_off")
	}
	res, err := r.SkillRemover.RemoveSkill(ctx, t.Spec.Repository, name, t.Spec.Issue, skillremove.Evidence(t.Spec.Text))
	switch {
	case errors.Is(err, skillremove.ErrOff):
		return r.end(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_removal_off")
	case errors.Is(err, skillremove.ErrNotFound):
		r.removalComment(ctx, t, fmt.Sprintf("There is no run skill `%s` on the default branch, so nothing was removed.", name))
		r.countRemoval(ctx, "refused")
		return r.end(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_not_found")
	case errors.Is(err, skillremove.ErrBranchExists):
		r.removalComment(ctx, t, fmt.Sprintf("The branch `maku/skill-remove-%s` is left from an earlier removal; "+
			"a maintainer deletes it, then files the request again.", name))
		r.countRemoval(ctx, "refused")
		return r.end(ctx, cfg, t, v1alpha1.PhaseRejected, "skill_removal_branch_exists")
	case err != nil:
		return err // transient: the next reconcile tries again, and Open reuses what it made
	}
	r.removalComment(ctx, t, fmt.Sprintf("Opened %s to remove `%s`. A human reviews and merges it.", res.URL, name))
	if res.Created {
		r.countRemoval(ctx, "opened")
	}
	return r.end(ctx, cfg, t, v1alpha1.PhaseDone, "skill_pr_opened")
}

// removalComment posts body on t's issue. Best effort: the task's end carries the reason either way.
func (r *Reconciler) removalComment(ctx context.Context, t *v1alpha1.Task, body string) {
	if t.Spec.Issue == 0 {
		return
	}
	if err := r.gh(ctx).Comment(ctx, t.Spec.Issue, body); err != nil {
		r.log().Warn("skill removal: comment not posted", "task.id", t.Name, "err", err)
	}
}

// countRemoval counts a removal request's outcome, a closed word.
func (r *Reconciler) countRemoval(ctx context.Context, outcome string) {
	if r.SkillMetrics != nil {
		r.SkillMetrics.SkillRequest(ctx, "remove", outcome)
	}
}
