// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
)

// stoppedWithPR are the implementer run ends whose open pull request goes to the reviewer (D13):
// the run spent its cap, stalled, or its judge was not satisfied. The reviewer decides whether the
// work is complete.
var stoppedWithPR = map[string]bool{"budget-run": true, envelope.EndStalled: true, envelope.EndNotMet: true}

// vouchedHead is the head the factory vouched for on the task's newest implementer run, "" when
// that run reported its own head or was not vouched for.
func vouchedHead(t *v1alpha1.Task) string {
	for i := len(t.Status.Runs) - 1; i >= 0; i-- {
		if t.Status.Runs[i].Role == "implementer" {
			return t.Status.Runs[i].VouchedHeadSHA
		}
	}
	return ""
}

// afterStoppedWriter is D13: a stopped run never reports its head, so the factory vouches for it
// with the evidence humanCommit reads, the commits' trailers and the App's pushes. Vouched, the
// head is recorded on the run and the task goes on as a finished writer does; otherwise the pull
// request stays by-hand and the task escalates for reason, as before.
func (r *Reconciler) afterStoppedWriter(ctx context.Context, cfg *config.Config, t *v1alpha1.Task, reason string) error {
	pr, err := r.readPR(ctx, t)
	if err != nil {
		return err
	}
	if pr.State != "OPEN" || pr.HeadSHA == "" {
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, reason)
	}
	ok, err := r.factoryCommits(ctx, t, pr.HeadSHA)
	if err != nil {
		return err
	}
	if ok {
		pushed, err := r.factoryPushed(ctx, cfg, t, pr.HeadSHA)
		if err != nil {
			return err
		}
		switch {
		case pushed == pushUnrecorded && r.Now().Before(pushDeadline(t)):
			return nil // GitHub records the push a little after it lands: the next reconcile reads it again
		case pushed != pushFactory:
			ok = false
		}
	}
	if !ok {
		return r.end(ctx, cfg, t, v1alpha1.PhaseEscalated, reason)
	}
	current(t).VouchedHeadSHA = pr.HeadSHA
	t.Status.PullRequest.HeadSHA = pr.HeadSHA
	r.log().Info("a stopped run's head is vouched for: the reviewer reads it", "task.id", t.Name,
		"run.id", current(t).ID, "reason", reason, "head", pr.HeadSHA)
	return r.afterWriter(ctx, cfg, t)
}
