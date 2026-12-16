// SPDX-License-Identifier: Apache-2.0

package reconciler

import (
	"context"
	"slices"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/runs"
)

// reasonApprovedEarly ends a reviewer run a maintainer's approval made unnecessary (D17).
const reasonApprovedEarly = "approved_early"

// approveNow is D16 and D17: the annotation maku approve leaves names a head a maintainer approved.
// While the reviewer still reads that head and GitHub holds a maintainer's approval of it, the
// reviewer is stopped to save its spend and the task goes to the merge gate, which arms on the
// approval as on any other (approvesHead, its one-minute settle included). Anything else leaves the
// task as it is: the annotation only says "look now".
func (r *Reconciler) approveNow(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (bool, error) {
	head := t.Annotations[v1alpha1.AnnotationApprovedHead]
	rc := r.repo(cfg, t)
	if head == "" || !rc.Merge.ApproveToMerge || t.Status.PullRequest == nil || len(t.Status.Runs) == 0 {
		return false, nil
	}
	cur := current(t)
	held := t.Status.Phase == v1alpha1.PhaseQueued && t.Status.NextRole != "" && cur.Role == "reviewer" && envelope.ModelUnavailable(cur.Reason)
	if !held && (t.Status.Phase != v1alpha1.PhaseReviewing || cur.Role != "reviewer") || cur.HeadSHA != head {
		return false, nil
	}
	pr, err := r.readPR(ctx, t)
	if err != nil {
		return false, err
	}
	approved := slices.ContainsFunc(pr.Reviews, func(rv forge.Review) bool {
		return rv.State == "APPROVED" && rv.Commit == head && rc.IsMaintainer(rv.Author)
	})
	if pr.State != "OPEN" || pr.HeadSHA != head || !approved {
		return false, nil
	}
	if !held {
		if err := r.Runs.Annotate(ctx, cur.ID, map[string]string{runs.AnnRevoked: "manual"}); err != nil {
			return false, err
		}
		if err := r.deleteRun(ctx, cur.ID); err != nil {
			return false, err
		}
		ended := metav1.NewTime(r.Now())
		cur.Phase, cur.Reason, cur.Finished = "Revoked", reasonApprovedEarly, &ended
	} else {
		t.Status.NextRole = ""
		clearModelHold(t)
	}
	t.Status.PullRequest.HeadSHA = head
	r.to(t, v1alpha1.PhaseAwaitingCI, "maintainer_approved")
	r.log().Info("a maintainer approved the head under review: the reviewer is stopped", "task.id", t.Name,
		"run.id", cur.ID, "head", head)
	return true, nil
}
