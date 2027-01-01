// SPDX-License-Identifier: Apache-2.0

package api

import (
	"errors"
	"net/http"
	"slices"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/project"
	"github.com/Smana/maku/internal/projectstart"
)

// PlanStartRoute starts the issues of a plan that the broker has just filed, by their umbrella issue: no pass of the
// project poller may have seen that one yet, so the route reads the umbrella itself. It answers the project's id, and
// the same one again when the same Start is sent twice.
const PlanStartRoute = "POST /v1/projects"

// PlanStartRequest is a plan's Start as the person approved it.
type PlanStartRequest struct {
	Umbrella ProjectIssue `json:"umbrella"`
	ProjectStartRequest
}

// startPlan records the Start of a plan's issues on their project. What it records is at most what the issues it newly
// covers may cost now, whatever amount the plan had.
func (s *Server) startPlan(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in PlanStartRequest
	p, ok := s.humanAct(w, r, &in)
	if !ok {
		return
	}
	asked, repositories := in.asked()
	if !projectRepository.MatchString(in.Umbrella.Repository) || in.Umbrella.Issue <= 0 || len(asked) == 0 || in.AmountMicroUSD <= 0 {
		refuse(w, http.StatusBadRequest, "bad_start")
		return
	}
	if reads, err := s.reads(ctx, p, in.Umbrella.Repository); err != nil || !reads {
		refuse(w, http.StatusNotFound, reasonProjectUnknown)
		return
	}
	login, ok := s.mayAct(ctx, w, p, in.Umbrella.Repository, repositories)
	if !ok {
		return
	}
	if s.Mirror == nil {
		refuse(w, http.StatusServiceUnavailable, "projects_unavailable")
		return
	}
	pr, err := s.Mirror(ctx, in.Umbrella.Repository, int(in.Umbrella.Issue))
	switch {
	case errors.Is(err, project.ErrNoUmbrella):
		refuse(w, http.StatusNotFound, reasonProjectUnknown)
	case errors.Is(err, project.ErrUmbrellaClosed):
		refuse(w, errProjectClosed.code, errProjectClosed.reason)
	case errors.Is(err, project.ErrTooManyProjects):
		refuse(w, http.StatusConflict, "projects_full")
	case err != nil:
		s.failAct(ctx, w, p.ID, "projects_unavailable", err)
	case s.changeProject(ctx, w, p, "start", pr, login, func(pr *factoryv1.Project, by string) error {
		if projectstart.Started(pr, asked) {
			return nil
		}
		next, most, listed := newly(pr, asked)
		switch err := s.notNow(pr, repositories); {
		case err != nil:
			return err
		case !listed && pr.Status.Truncated > 0, full(pr):
			return errProjectFull
		case !listed:
			return errProjectChanged
		case len(next) > 0: // none: each one is done, or someone works on it
			projectstart.Begin(pr, by, s.nowTime(), next, min(in.AmountMicroUSD, most))
		}
		return nil
	}):
		reply(w, http.StatusOK, map[string]string{"project": pr.Name})
	}
}

// newly is those of asked that a Start of pr would cover now, in the project's order, and the most they may cost.
// listed is whether pr has every one of asked.
func newly(pr *factoryv1.Project, asked []factoryv1.ProjectStartIssue) (next []factoryv1.ProjectStartIssue, microUSD int64, listed bool) {
	missing := map[string]bool{}
	for _, i := range asked {
		missing[issueKey(i)] = true
	}
	for i, m := range pr.Status.Members {
		is := factoryv1.ProjectStartIssue{Repository: m.Repository, Issue: m.Issue}
		if !slices.ContainsFunc(asked, func(a factoryv1.ProjectStartIssue) bool { return issueKey(a) == issueKey(is) }) {
			continue
		}
		delete(missing, issueKey(is))
		if projectstart.Startable(pr, i) {
			next, microUSD = append(next, is), microUSD+m.CeilingMicroUSD
		}
	}
	return next, microUSD, len(missing) == 0
}
