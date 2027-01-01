// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"

	"github.com/Smana/maku/internal/factory/catalogue"
)

// workflowsRoute is the Workflows page's path: GET /v1/workflows.
const workflowsRoute = "GET /v1/workflows"

// workflows is GET /v1/workflows: every workflow, with what its stages run on and where each setting comes from, for a
// human caller (or the broker on behalf of a local-mode human) that reads one of this factory's repositories. It names
// only the ones they read.
func (s *Server) workflows(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg.Current()
	readable, ok, err := s.readableRepositories(w, r, cfg, false)
	switch {
	case !ok:
	case len(readable) > 0:
		w.Header().Set("Cache-Control", "no-store")
		reply(w, http.StatusOK, map[string][]catalogue.Workflow{"workflows": catalogue.Workflows(cfg, readable)})
	case err != nil:
		refuse(w, http.StatusServiceUnavailable, reasonLinkUnverified)
	default:
		refuse(w, http.StatusNotFound, "not_found")
	}
}
