// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/narrate"
	"github.com/Smana/maku/internal/factory/promote"
)

func (s *Server) policyMaintainer(w http.ResponseWriter, r *http.Request, p authn.Principal, repository string) string {
	cfg := s.Cfg.Current()
	repo := s.readable(cfg, w, r, p, repository)
	if repo == "" {
		return ""
	}
	switch can, err := s.Access.CanWrite(r.Context(), p, repo); {
	case err != nil:
		refuse(w, http.StatusServiceUnavailable, reasonLinkUnverified)
		return ""
	case !can:
		refuse(w, http.StatusForbidden, "not_a_maintainer")
		return ""
	}
	return repo
}

// listedMaintainer is policyMaintainer for what the merger writes at once on the caller's word: a label
// that counts as its own, a revert it opens. Only a login in the repository's maintainers list that can
// write to it may ask.
func (s *Server) listedMaintainer(w http.ResponseWriter, r *http.Request, p authn.Principal, repository string) string {
	repo := s.policyMaintainer(w, r, p, repository)
	if repo == "" {
		return ""
	}
	rc := s.Cfg.Current().RepositoryFor(repo)
	if rc == nil {
		refuse(w, http.StatusForbidden, "not_a_maintainer")
		return ""
	}
	switch can, err := s.callerWrites(r.Context(), p, rc); {
	case err != nil:
		refuse(w, http.StatusServiceUnavailable, "access_unverified")
		return ""
	case !can:
		refuse(w, http.StatusForbidden, "not_a_maintainer")
		return ""
	}
	return repo
}

func decodePromotion(w http.ResponseWriter, r *http.Request, in any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(in); err != nil || dec.More() {
		refuse(w, http.StatusBadRequest, "bad_json")
		return false
	}
	return true
}

// policyPromote opens a one-line promotion pull request for a maintainer.
func (s *Server) policyPromote(w http.ResponseWriter, r *http.Request) {
	p, ok := s.policyReader(w, r)
	if !ok {
		return
	}
	var in struct {
		Repository string `json:"repository"`
		Class      string `json:"class"`
		Minimum    int    `json:"minimum"`
	}
	if !decodePromotion(w, r, &in) {
		return
	}
	repo := s.policyMaintainer(w, r, p, in.Repository)
	if repo == "" {
		return
	}
	out, err := s.Editor.Promote(r.Context(), repo, in.Class, p.ID, in.Minimum)
	if err != nil {
		code, reason, blockers := promoteRefusal(err)
		// The code only, never the error's text, which can echo a policy file's values (DigestOf). A
		// refusal is routine, at warn; promotion_unavailable is the factory failing, an error.
		if s.Log != nil {
			level := slog.LevelWarn
			if reason == reasonPromotionUnavailable {
				level = slog.LevelError
			}
			attrs := []any{"repository", repo, "class", in.Class, "code", reason}
			if reason == reasonPromotionUnavailable {
				attrs = append(attrs, "cause", promoteCause(err))
			}
			s.Log.Log(r.Context(), level, "policy promote: "+reason, attrs...)
		}
		if blockers != nil {
			reply(w, code, map[string]any{"error": reason, "blockers": blockers})
			return
		}
		refuse(w, code, reason)
		return
	}
	reply(w, http.StatusOK, out)
}

// policyDrill opens a labelled rollback-drill revert for a maintainer.
func (s *Server) policyDrill(w http.ResponseWriter, r *http.Request) {
	p, ok := s.policyReader(w, r)
	if !ok {
		return
	}
	var in struct {
		Repository  string `json:"repository"`
		PullRequest int    `json:"pullRequest"`
	}
	if !decodePromotion(w, r, &in) {
		return
	}
	if in.PullRequest < 1 {
		refuse(w, http.StatusBadRequest, "pr_required")
		return
	}
	repo := s.listedMaintainer(w, r, p, in.Repository)
	if repo == "" {
		return
	}
	out, err := s.Editor.Drill(r.Context(), repo, in.PullRequest)
	if err != nil {
		code, reason := drillRefusal(err)
		if s.Log != nil {
			s.Log.ErrorContext(r.Context(), "policy drill: "+reason, "repository", repo, "pullRequest", in.PullRequest, "error", err)
		}
		refuse(w, code, reason)
		return
	}
	reply(w, http.StatusOK, out)
}

// policyWrong labels a merge a wrong call for a maintainer, with their reason (CS6).
func (s *Server) policyWrong(w http.ResponseWriter, r *http.Request) {
	p, ok := s.policyReader(w, r)
	if !ok {
		return
	}
	var in struct {
		Repository  string `json:"repository"`
		PullRequest int    `json:"pullRequest"`
		Reason      string `json:"reason"`
	}
	if !decodePromotion(w, r, &in) {
		return
	}
	if in.PullRequest < 1 {
		refuse(w, http.StatusBadRequest, "pr_required")
		return
	}
	if refusal := narrate.ReasonRefusal(in.Reason); refusal != "" {
		refuse(w, http.StatusBadRequest, refusal)
		return
	}
	repo := s.listedMaintainer(w, r, p, in.Repository)
	if repo == "" {
		return
	}
	out, err := s.Editor.Wrong(r.Context(), repo, in.PullRequest, in.Reason)
	if err != nil {
		code, reason := wrongRefusal(err)
		if s.Log != nil { // never the maintainer's reason
			s.Log.ErrorContext(r.Context(), "policy wrong: "+reason, "repository", repo, "pullRequest", in.PullRequest, "error", err)
		}
		refuse(w, code, reason)
		return
	}
	if s.Log != nil {
		s.Log.InfoContext(r.Context(), "policy wrong recorded", "principal", p.ID, "repository", repo, "pullRequest", in.PullRequest)
	}
	reply(w, http.StatusOK, out)
}

// wrongRefusal names why a wrong call was not recorded.
func wrongRefusal(err error) (int, string) {
	switch {
	case errors.Is(err, promote.ErrReasonNotPosted):
		return http.StatusBadGateway, "wrong_reason_not_posted"
	case errors.Is(err, promote.ErrNotMerged):
		return http.StatusConflict, "wrong_not_merged"
	case errors.Is(err, promote.ErrUnknownRepository):
		return http.StatusNotFound, "not_found"
	case errors.Is(err, promote.ErrNoConnection), errors.Is(err, promote.ErrNoMerger):
		return http.StatusServiceUnavailable, "wrong_no_connection"
	}
	return http.StatusBadGateway, "wrong_failed"
}

// drillRefusal names why a drill opened nothing, so `maku policy drill` says which: a pull request
// that is not merged, a repository the factory cannot reach, or GitHub refusing the revert.
func drillRefusal(err error) (int, string) {
	switch {
	case errors.Is(err, promote.ErrNotMerged):
		return http.StatusConflict, "drill_not_merged"
	case errors.Is(err, promote.ErrUnknownRepository):
		return http.StatusNotFound, "not_found"
	case errors.Is(err, promote.ErrNoConnection):
		return http.StatusServiceUnavailable, "drill_no_connection"
	case errors.Is(err, promote.ErrNoMerger):
		return http.StatusServiceUnavailable, "drill_no_merger"
	}
	return http.StatusBadGateway, "drill_revert_failed"
}

// promoteRefusal names why a promotion opened nothing (RP5, RP12, RP13), so the page and
// `maku policy promote` say which, with an ineligible class's blockers in the evidence's order;
// anything else is promotion_unavailable.
func promoteRefusal(err error) (code int, reason string, blockers []string) {
	var ne *promote.NotEligibleError
	switch {
	case errors.As(err, &ne):
		return http.StatusConflict, "not_eligible", append([]string{}, ne.Blockers...)
	case errors.Is(err, promote.ErrNotEligible):
		return http.StatusConflict, "not_eligible", nil
	case errors.Is(err, promote.ErrPolicyMoving):
		return http.StatusConflict, "policy_moving", nil
	case errors.Is(err, promote.ErrNoWriteConnection):
		return http.StatusServiceUnavailable, "no_write_connection", nil
	case errors.Is(err, promote.ErrPromotionSuperseded):
		return http.StatusConflict, "promotion_superseded", nil
	case errors.Is(err, promote.ErrPromotionBranch):
		return http.StatusConflict, "promotion_branch_exists", nil
	case errors.Is(err, promote.ErrNotPromotable):
		return http.StatusConflict, "not_promotable", nil
	case errors.Is(err, promote.ErrNoRepositoryObject):
		return http.StatusServiceUnavailable, "no_repository_object", nil
	case errors.Is(err, promote.ErrRequesterTooLong):
		return http.StatusBadRequest, "requester_too_long", nil
	case errors.Is(err, promote.ErrEvidencePending):
		return http.StatusConflict, "evidence_pending", nil
	}
	return http.StatusServiceUnavailable, reasonPromotionUnavailable, nil
}

// reasonPromotionUnavailable is a promotion the factory failed to open for a reason that is not
// about the promotion.
const reasonPromotionUnavailable = "promotion_unavailable"

// policyPromotionStatus reads the PR and served-mode facts that close a promotion record.
func (s *Server) policyPromotionStatus(w http.ResponseWriter, r *http.Request) {
	p, ok := s.policyReader(w, r)
	if !ok {
		return
	}
	number, err := strconv.Atoi(r.URL.Query().Get("pr"))
	if err != nil || number < 1 {
		refuse(w, http.StatusBadRequest, "pr_required")
		return
	}
	repo := s.readable(s.Cfg.Current(), w, r, p, r.URL.Query().Get("repository"))
	if repo == "" {
		return
	}
	out, err := s.Editor.PromotionStatus(r.Context(), repo, r.URL.Query().Get("class"), number)
	if err != nil {
		refuse(w, http.StatusServiceUnavailable, "promotion_unavailable")
		return
	}
	reply(w, http.StatusOK, out)
}

// promoteCause is a bounded class of why a promotion was unavailable, logged beside the code: read
// with errors.As and errors.Is from the forge's, apimachinery's and the context's errors, never from
// the error's text, which can echo a policy file's values.
func promoteCause(err error) string {
	var ne net.Error
	switch status := forge.HTTPStatus(err); {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout(),
		apierrors.IsTimeout(err), apierrors.IsServerTimeout(err):
		return "timeout"
	case status >= 500:
		return "github_5xx"
	case status >= 400:
		return "github_4xx"
	case apierrors.IsConflict(err):
		return "kube_conflict"
	}
	var st apierrors.APIStatus
	if errors.As(err, &st) {
		return "kube_other"
	}
	return "other"
}
