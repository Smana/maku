// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/catalogue"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/stages"
)

// workflowsRoute is the Workflows page's path: GET /v1/workflows.
const workflowsRoute = "GET /v1/workflows"

// workflows is GET /v1/workflows: every workflow, with what its stages run on, where each setting comes from and how it
// has done, and what a change may name, for a human caller (or the broker on behalf of a local-mode human) that reads
// one of this factory's repositories. It names and counts only the ones they read.
func (s *Server) workflows(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg.Current()
	readable, ok, err := s.readableRepositories(w, r, cfg, false)
	switch {
	case !ok:
	case len(readable) > 0:
		out := catalogue.Workflows(cfg, readable)
		if err == nil { // else GitHub did not answer for a repository: figures without it would read as all of them
			s.addResults(r.Context(), cfg, readable, out)
		}
		w.Header().Set("Cache-Control", "no-store")
		models := cfg.ModelChoices()
		judges := cfg.JudgeChoices()
		reply(w, http.StatusOK, catalogue.WorkflowList{
			Workflows: out,
			Choices: &catalogue.Choices{
				Models:      models,
				Judges:      judges,
				ModelLabels: cfg.ModelLabels(append(slices.Clone(models), judges...)...),
			},
		})
	case err != nil:
		refuse(w, http.StatusServiceUnavailable, reasonLinkUnverified)
	default:
		refuse(w, http.StatusNotFound, "not_found")
	}
}

// addResults puts on each workflow of list how it has done in the repositories readable (WP2), and nothing when the
// tasks cannot be read: the page is about the workflows first.
func (s *Server) addResults(ctx context.Context, cfg *config.Config, readable []string, list []catalogue.Workflow) {
	reader := s.taskReader()
	if reader == nil {
		return
	}
	var tasks v1alpha1.TaskList
	if err := reader.List(ctx, &tasks, client.InNamespace(s.Namespace)); err != nil {
		if s.Log != nil {
			s.Log.WarnContext(ctx, "workflow results: tasks unread", "err", err)
		}
		return
	}
	own := slices.DeleteFunc(tasks.Items, func(t v1alpha1.Task) bool {
		return !slices.ContainsFunc(readable, func(name string) bool { return strings.EqualFold(name, t.Spec.Repository) })
	})
	results := stages.Results(cfg, own)
	for i := range list {
		r := results[list[i].Name]
		list[i].Results = &r
	}
}
