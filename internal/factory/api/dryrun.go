// SPDX-License-Identifier: Apache-2.0

package api

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/meter"
	"github.com/Smana/maku/internal/factory/stages"
)

// workflowDryRunRoute is the workflow dry-run path: POST /v1/workflows/dry-run.
const workflowDryRunRoute = "POST /v1/workflows/dry-run"

// maxDryRunBody bounds a POST /v1/workflows/dry-run request body.
const maxDryRunBody = 128 << 10

// workflowDryRun is POST /v1/workflows/dry-run (WR11, WP3): a workflow as it is, as a definition writes it or with changes
// to its stages, over recent ended tasks. Its callers are the people who see the Workflows page, and its tasks are those of
// the repositories they read. It writes nothing.
func (s *Server) workflowDryRun(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg.Current()
	// Authenticate once inside readableRepositories with allowSponsored=false (rejects sponsored principals with human_only).
	readable, ok, unverified := s.readableRepositories(w, r, cfg, false)
	if !ok {
		return
	}
	var req stages.DryRunRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDryRunBody))
	dec.DisallowUnknownFields()
	if derr := dec.Decode(&req); derr != nil {
		refuse(w, http.StatusBadRequest, "bad_json")
		return
	}
	if req.Repository != "" {
		readable = slices.DeleteFunc(readable, func(name string) bool { return !strings.EqualFold(name, req.Repository) })
		if len(readable) > 0 {
			unverified = nil // another one's
		}
	}
	_, exists := cfg.Workflow(req.Workflow)
	defined := strings.TrimSpace(req.Definition) != ""
	switch {
	case req.Workflow == "":
		refuse(w, http.StatusBadRequest, "workflow_required")
		return
	case req.Last < 0:
		refuse(w, http.StatusBadRequest, "bad_last")
		return
	case defined && len(req.Changes) > 0:
		refuse(w, http.StatusBadRequest, "changes_or_definition")
		return
	case len(readable) == 0 && unverified != nil:
		refuse(w, http.StatusServiceUnavailable, reasonLinkUnverified)
		return
	case len(readable) == 0:
		refuse(w, http.StatusNotFound, "not_found")
		return
	case !exists && !defined:
		refuse(w, http.StatusNotFound, "unknown_workflow")
		return
	}

	// What is tried is checked in memory and never stored. Changes are checked as the document to copy, so that it loads.
	tried, entry := cfg, ""
	var err error
	if len(req.Changes) > 0 {
		entry, err = cfg.ChangedWorkflow(req.Workflow, req.Changes)
	}
	if text := cmp.Or(entry, req.Definition); err == nil && strings.TrimSpace(text) != "" {
		tried, err = cfg.CompileCandidate(req.Workflow, []byte(text))
	}
	if err != nil {
		reply(w, http.StatusBadRequest, map[string]string{"error": "invalid_definition", "detail": err.Error()})
		return
	}

	reader := s.taskReader()
	if reader == nil {
		refuse(w, http.StatusServiceUnavailable, "tasks_unavailable")
		return
	}
	var list v1alpha1.TaskList
	if err := reader.List(r.Context(), &list, client.InNamespace(s.Namespace)); err != nil {
		refuse(w, http.StatusServiceUnavailable, "tasks_unavailable")
		return
	}
	visible := slices.DeleteFunc(list.Items, func(t v1alpha1.Task) bool {
		return !slices.ContainsFunc(readable, func(name string) bool { return strings.EqualFold(name, t.Spec.Repository) })
	})

	last := min(cmp.Or(req.Last, stages.DefaultDryRunLast), stages.MaxLast)
	res := stages.DryRun(tried, req.Workflow, tried.HarnessProfiles[req.Workflow], "", visible, last)
	if req.Repository != "" {
		res.Repository = readable[0]
	}
	if tried != cfg {
		after, _ := catalogue.WorkflowOf(tried, readable, req.Workflow)
		res.Entry, res.After = entry, &after
		// GitHub did not answer for a repository: an estimate without its tasks would read as one from all of them.
		if before, ok := catalogue.WorkflowOf(cfg, nil, req.Workflow); ok && unverified == nil {
			res.Estimate = stages.EstimateOf(cfg, before, after, visible, last, priceOf(cfg, visible))
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, http.StatusOK, res)
}

// priceOf is what a run's tokens cost on the model an alias names, as the meter prices what serves it. A provider's alias
// pins that model. Only the gateway knows it for a name of its own, such as agent-default: it is then the one that
// answered the last implementer of tasks that asked for that name.
func priceOf(cfg *config.Config, tasks []v1alpha1.Task) stages.Price {
	type asked struct{ alias, dataClass string }
	last := map[asked]v1alpha1.RunRecord{}
	for _, t := range tasks {
		for _, run := range t.Status.Runs[min(int(t.Status.RunsBeforeStep), len(t.Status.Runs)):] { // the ones on this budget
			k := asked{t.Spec.Budget.Model, t.Spec.DataClass}
			if run.Role == "implementer" && run.Provenance.ModelSource == v1alpha1.ModelSourceTier && len(run.Provenance.ServedModels) == 1 &&
				run.Started != nil && (last[k].Started == nil || last[k].Started.Before(run.Started)) {
				last[k] = run
			}
		}
	}
	return func(alias, dataClass string, n v1alpha1.TokenKinds) (int64, bool) {
		models := append([]string{config.ServedModel(alias)}, last[asked{alias, dataClass}].Provenance.ServedModels...)
		return meter.PriceOf(cfg.Meter.Prices, meter.ModelUsage{Input: n.Input, CacheRead: n.CacheRead, CacheWrite: n.CacheWrite, Output: n.Output}, append(models, alias)...)
	}
}
