// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/projectwire"
	"github.com/Smana/maku/internal/runrequest"
)

// ProjectActor sends the factory what a person decided about a project, with their own token; runrequest.Factory
// satisfies it.
type ProjectActor interface {
	ActOnProject(ctx context.Context, accessToken, project, act string, body any) error
}

// maxProjectActBody is enough for a Start of every issue that a project may have.
const maxProjectActBody = 32 << 10

// projectActRoutes are the buttons of a project's page, for the web UI alone: they spend money, so neither a coding
// agent nor a script presses them with the person's token. What costs money comes with what the page showed, and the
// factory, which keeps the record, checks it all again. An act that is done answers {}: the page reads the project anew.
func (s *Server) projectActRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/projects/{id}/start", s.startProject)
	mux.HandleFunc("POST /api/projects/{id}/add", s.addToProject)
	for _, act := range []string{"pause", "resume", "stop"} {
		mux.HandleFunc("POST /api/projects/{id}/"+act, func(w http.ResponseWriter, r *http.Request) {
			s.projectAct(w, r, act, &struct{}{}, ownRepository)
		})
	}
}

func (s *Server) startProject(w http.ResponseWriter, r *http.Request) {
	var in runrequest.ProjectStart
	s.projectAct(w, r, "start", &in, func(projectwire.View) []string {
		var out []string
		for _, i := range in.Issues {
			if !slices.ContainsFunc(out, func(repo string) bool { return strings.EqualFold(repo, i.Repository) }) {
				out = append(out, i.Repository)
			}
		}
		return out
	})
}

func (s *Server) addToProject(w http.ResponseWriter, r *http.Request) {
	s.projectAct(w, r, "add", &runrequest.ProjectAdd{}, ownRepository)
}

func ownRepository(view projectwire.View) []string { return []string{view.Repository} }

// projectAct reads in from the request and sends act to the factory, for a person who sees the project and may start
// tasks in each of the repositories that where names.
func (s *Server) projectAct(w http.ResponseWriter, r *http.Request, act string, in any, where func(projectwire.View) []string) {
	p, ok := s.policyWriter(w, r)
	if !ok {
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxProjectActBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(in); err != nil || dec.More() {
		refuseJSON(w, http.StatusBadRequest, "bad_json")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	view, _, err := s.projectFor(ctx, r.PathValue("id"), p)
	switch {
	case errors.Is(err, errNoSuchProject):
		refuseJSON(w, http.StatusNotFound, "project_unknown")
		return
	case errors.Is(err, errAccessUnverified):
		refuseJSON(w, http.StatusServiceUnavailable, "access_unverified")
		return
	case err != nil || s.ProjectActs == nil || s.Catalogue == nil:
		refuseJSON(w, http.StatusServiceUnavailable, "projects_unavailable")
		return
	}
	for _, repository := range where(view) {
		if !strings.EqualFold(repository, view.Repository) && !slices.ContainsFunc(view.Groups, func(g projectwire.Group) bool { return strings.EqualFold(g.Repository, repository) }) {
			refuseJSON(w, http.StatusConflict, "project_changed") // nothing of it on the page they see now
			return
		}
		may, err := s.mayStartTasks(ctx, p, repository)
		if err != nil {
			s.log().Warn("who may start tasks is unverified", "repository", logSafe(repository), errAttr(err))
			refuseJSON(w, http.StatusServiceUnavailable, "access_unverified")
			return
		}
		if !may {
			refuseJSON(w, http.StatusForbidden, "may_not_start")
			return
		}
	}
	err = s.ProjectActs.ActOnProject(ctx, p.AccessToken, view.ID, act, in)
	var refused runrequest.ErrRefused
	switch {
	case errors.As(err, &refused):
		refuseJSON(w, refused.Status, refused.Reason)
	case err != nil:
		s.log().Warn("project act not sent", "project", view.ID, "act", act, errAttr(err))
		refuseJSON(w, http.StatusServiceUnavailable, "projects_unavailable")
	default:
		writeJSON(w, struct{}{})
	}
}
