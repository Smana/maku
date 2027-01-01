// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/stages"
	"github.com/Smana/maku/internal/runrequest"
)

// StagesSource reads the workflows, a repository's per-stage report and a workflow's dry-run from
// the factory with the caller's token (WP3, WR5, WR11); runrequest.Factory satisfies it.
type StagesSource interface {
	Workflows(ctx context.Context, accessToken string) ([]catalogue.Workflow, error)
	Stages(ctx context.Context, accessToken, repository, class string, last int) (stages.Report, error)
	WorkflowDryRun(ctx context.Context, accessToken string, in stages.DryRunRequest) (stages.DryRunResult, error)
}

// workflowsRoute is GET /api/workflows: forwards to the factory's GET /v1/workflows.
func (s *Server) workflowsRoute(w http.ResponseWriter, r *http.Request) {
	tok, system, ok := s.workflowsToken(w, r, "stages_unavailable")
	if !ok {
		return
	}
	out, err := s.Stages.Workflows(r.Context(), tok)
	if err != nil {
		s.refuseWorkflows(w, r, err, system, "stages_unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string][]catalogue.Workflow{"workflows": out})
}

// workflowsToken is the token that a person's question about the workflows goes to the factory with: their own or, for
// the local operator, who has none, the broker's (D33): system says which. It answers anybody else, and returns ok=false.
func (s *Server) workflowsToken(w http.ResponseWriter, r *http.Request, unavailable string) (tok string, system, ok bool) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowedJSON(w, r, p) {
		return "", false, false
	}
	tok, system, err := s.skillTokenFor(p)
	switch {
	case p.Kind != envelope.ActorHuman || p.Sponsored || !system && tok == "":
		refuseJSON(w, http.StatusForbidden, "human_only")
	case err != nil:
		s.refuseWorkflows(w, r, err, system, unavailable)
	default:
		return tok, system, true
	}
	return "", system, false
}

// refuseWorkflows answers err of a question about the workflows: the factory's own refusal, or unavailable. "refused" is
// an older factory's 404: it has no such route. Any refusal of the broker's own token but of what was asked is a setting
// to fix, not something the local operator did.
func (s *Server) refuseWorkflows(w http.ResponseWriter, r *http.Request, err error, system bool, unavailable string) {
	var ref runrequest.ErrRefused
	asked := errors.As(err, &ref) && ref.Reason != "refused" &&
		(!system || ref.Status == http.StatusNotFound || ref.Status == http.StatusBadRequest)
	switch {
	case asked && ref.Detail != "":
		refuseJSONBody(w, ref.Status, map[string]string{"error": ref.Reason, "detail": ref.Detail})
	case asked:
		refuseJSON(w, ref.Status, ref.Reason)
	default:
		s.log().WarnContext(r.Context(), "the workflows are unavailable", "err", err)
		refuseJSON(w, http.StatusServiceUnavailable, unavailable)
	}
}

// stagesRoute is GET /api/stages?repository=<owner/name>[&class=<c>][&last=<n>]: forwards to the
// factory's GET /v1/stages with the caller's own token.
func (s *Server) stagesRoute(w http.ResponseWriter, r *http.Request) {
	p, ok := s.principal(w, r)
	if !ok || !s.readAllowedJSON(w, r, p) {
		return
	}
	if p.Kind != envelope.ActorHuman || p.Sponsored || p.AccessToken == "" {
		refuseJSON(w, http.StatusForbidden, "human_only")
		return
	}
	if s.Stages == nil {
		refuseJSON(w, http.StatusNotFound, "stages_unavailable")
		return
	}
	q := r.URL.Query()
	repo := q.Get("repository")
	if repo == "" {
		refuseJSON(w, http.StatusBadRequest, "repository_required")
		return
	}
	last := 0
	if raw := q.Get("last"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			refuseJSON(w, http.StatusBadRequest, "bad_last")
			return
		}
		last = n
	}
	rep, err := s.Stages.Stages(r.Context(), p.AccessToken, repo, q.Get("class"), last)
	if err != nil {
		var ref runrequest.ErrRefused
		if errors.As(err, &ref) && ref.Status > 0 {
			refuseJSON(w, ref.Status, ref.Reason)
			return
		}
		refuseJSON(w, http.StatusServiceUnavailable, "stages_unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, rep)
}

// maxWorkflowDryRunBody bounds a POST /api/workflows/dry-run request body.
const maxWorkflowDryRunBody = 128 << 10

// workflowDryRunRoute is POST /api/workflows/dry-run: forwards to the factory's POST /v1/workflows/dry-run, for those
// who read the workflows (WR11, WP3).
func (s *Server) workflowDryRunRoute(w http.ResponseWriter, r *http.Request) {
	tok, system, ok := s.workflowsToken(w, r, "dry_run_unavailable")
	if !ok {
		return
	}
	var in stages.DryRunRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxWorkflowDryRunBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		refuseJSON(w, http.StatusBadRequest, "bad_json")
		return
	}
	if in.Workflow == "" {
		refuseJSON(w, http.StatusBadRequest, "workflow_required")
		return
	}
	if in.Last < 0 {
		refuseJSON(w, http.StatusBadRequest, "bad_last")
		return
	}
	res, err := s.Stages.WorkflowDryRun(r.Context(), tok, in)
	if err != nil {
		s.refuseWorkflows(w, r, err, system, "dry_run_unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}
