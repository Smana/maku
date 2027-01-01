// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"fmt"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/intake"
)

// ReasonIssueEdited asks a maintainer to read the issue before it runs: someone who may not start tasks in the
// repository edited it after its project was started.
const ReasonIssueEdited = "issue_edited"

// edited is whether t's issue reads otherwise than t does, for a project's task that has not run yet: it may have waited
// for days (PJ15). When whoever last changed its body and its title may start tasks in the repository, or a maintainer
// retried after the question about this very text, t is read again from the start with it. Otherwise t asks. Any other
// task keeps the text it was given.
func (r *Reconciler) edited(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
	if t.Spec.Project == nil || t.Spec.Issue <= 0 || len(t.Status.Runs) > 0 {
		return false, nil
	}
	iss, err := r.gh(ctx).Issue(ctx, t.Spec.Issue)
	if err != nil {
		return false, err // no answer starts nothing
	}
	_, sum, rep := intake.Snapshot(iss)
	if sum == t.Spec.Source.ContentSHA256 {
		t.Status.EditedText = ""
		return false, nil
	}
	ok := sum == t.Status.EditedText // only a maintainer brings a task that asks back here
	if !ok {
		if ok, err = r.mayStart(ctx, cfg, t, iss.EditedSince(t.Spec.Project.Start.Time)); err != nil {
			return false, err
		}
	}
	t.Status.EditedText = sum // written with the phase: a lost write asks again
	if !ok || rep.Withheld {
		return true, r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, ReasonIssueEdited)
	}
	r.to(t, v1alpha1.PhaseReceived, "")
	return true, nil
}

// takeEdited gives t the text that edited let in, before triage reads it. A later edit stays out: edited judges it next.
func (r *Reconciler) takeEdited(ctx context.Context, t *v1alpha1.Task) error {
	if t.Status.EditedText == "" || t.Status.EditedText == t.Spec.Source.ContentSHA256 {
		return nil
	}
	iss, err := r.gh(ctx).Issue(ctx, t.Spec.Issue)
	if err != nil {
		return err
	}
	if text, sum, _ := intake.Snapshot(iss); sum == t.Status.EditedText {
		t.Spec.Text, t.Spec.Source.ContentSHA256 = text, sum
		t.Spec.DependsOn, _ = intake.ParseDependsOn(iss.Body, t.Spec.Repository, t.Spec.Issue)
	}
	return nil
}

// mayStart is whether every one of logins, and there is one, may start tasks on t's repository.
func (r *Reconciler) mayStart(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, logins []string) (bool, error) {
	for _, login := range logins {
		if !r.repo(cfg, t).MayStart(login, cfg.Budgets) || r.CanWrite == nil {
			return false, nil
		}
		if ok, err := r.CanWrite(ctx, t.Spec.Repository, login); err != nil {
			return false, fmt.Errorf("write check of %s: %w", login, err)
		} else if !ok {
			return false, nil
		}
	}
	return len(logins) > 0, nil
}
