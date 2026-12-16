// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/envelope"
)

// ApproveRoute is maku approve's "read it now" (D16): the developer's gh has posted the approval;
// this only annotates the task, whose patch reconciles it at once.
const ApproveRoute = "POST /v1/tasks/{task}/approvals"

// ApproveRequest names the head the maintainer approved.
type ApproveRequest struct {
	Head string `json:"head"`
}

// ActApproveNoted is the approvals route's success.
const ActApproveNoted = "approve_noted"

// approveTask annotates a live task with a pull request with the head a maintainer approved. The
// caller is a human resolved to their GitHub login through their own link, a maintainer of the
// task's repository with write there now.
func (s *Server) approveTask(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg.Current()
	p, ok := s.coordinationCaller(w, r)
	if !ok {
		return
	}
	if p.Sponsored || p.Internal || p.Kind != envelope.ActorHuman {
		refuse(w, http.StatusForbidden, "human_only")
		return
	}
	var in ApproveRequest
	if !decodeStrict(w, r, &in) {
		return
	}
	if !envelope.ValidCommit(in.Head) || len(in.Head) != 40 {
		refuse(w, http.StatusBadRequest, "bad_head")
		return
	}
	ctx := r.Context()
	name := r.PathValue("task")
	if !envelope.ValidID(name) {
		reply(w, http.StatusOK, ActResult{Result: ActUnknownTask})
		return
	}
	for attempt := 1; ; attempt++ {
		t, found, err := s.existing(ctx, name)
		if err != nil {
			s.failAct(ctx, w, p.ID, "tasks_unavailable", err)
			return
		}
		if !found {
			reply(w, http.StatusOK, ActResult{Result: ActUnknownTask})
			return
		}
		if attempt == 1 {
			rc := cfg.RepositoryFor(t.Spec.Repository)
			if rc == nil {
				refuse(w, http.StatusForbidden, "repository_not_allowed")
				return
			}
			login, code, reason := s.linkedLogin(ctx, p, t.Spec.Repository)
			switch reason {
			case "":
			case "not_linked":
				reply(w, http.StatusOK, ActResult{Result: ActNotLinked})
				return
			default:
				refuse(w, code, reason)
				return
			}
			canWrite, err := s.actLoginWrites(ctx, t.Spec.Repository, login)
			if err != nil {
				s.failAct(ctx, w, p.ID, "access_unverified", err)
				return
			}
			if !rc.IsMaintainer(login) || !canWrite {
				reply(w, http.StatusOK, ActResult{Result: ActNotMaintainer})
				return
			}
		}
		if factoryv1.TerminalPhase(t.Status.Phase) || t.Status.PullRequest == nil {
			reply(w, http.StatusOK, ActResult{Result: ActNotRunning})
			return
		}
		base := t.DeepCopy()
		if t.Annotations == nil {
			t.Annotations = map[string]string{}
		}
		now := time.Now
		if s.Now != nil {
			now = s.Now
		}
		t.Annotations[factoryv1.AnnotationApprovedHead] = in.Head
		t.Annotations[factoryv1.AnnotationApprovedAt] = now().UTC().Format(time.RFC3339Nano)
		err = s.Rooms.Patch(ctx, t, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
		if err == nil {
			reply(w, http.StatusOK, ActResult{Result: ActApproveNoted})
			return
		}
		if !apierrors.IsConflict(err) || attempt == 3 {
			s.failAct(ctx, w, p.ID, "tasks_unavailable", err)
			return
		}
	}
}
