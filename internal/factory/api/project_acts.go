// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	factoryv1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/project"
	"github.com/Smana/maku/internal/projectstart"
)

// The acts on a project that runs, which the broker sends with the person's own token. They write the record in the
// Project's status and nothing on GitHub: the project poller, on the leader, puts the labels on and comments. What
// costs money comes with what the person saw, so an old page never spends another amount than it showed, and a second
// press changes nothing. Each is a 404 while projects.label is unset, and answers 200 with no body.
const (
	ProjectStartRoute  = "POST /v1/projects/{project}/start"
	ProjectAddRoute    = "POST /v1/projects/{project}/add"
	ProjectPauseRoute  = "POST /v1/projects/{project}/pause"
	ProjectResumeRoute = "POST /v1/projects/{project}/resume"
	ProjectStopRoute   = "POST /v1/projects/{project}/stop"
)

// ProjectStartRequest is a Start as the person saw it: its issues, and the most they may spend together.
type ProjectStartRequest struct {
	Issues         []ProjectIssue `json:"issues"`
	AmountMicroUSD int64          `json:"amountMicroUSD"`
}

// ProjectIssue is one issue of a project.
type ProjectIssue struct {
	Repository string `json:"repository"`
	Issue      int32  `json:"issue"`
}

// ProjectAddRequest adds to a project's amount, on top of the amount the person saw approved.
type ProjectAddRequest struct {
	AmountMicroUSD   int64 `json:"amountMicroUSD"`
	ApprovedMicroUSD int64 `json:"approvedMicroUSD"`
}

// refusal is an act's answer when it is not done.
type refusal struct {
	code   int
	reason string
}

func (r refusal) Error() string { return r.reason }

var (
	errMayNotStart    = refusal{http.StatusForbidden, "may_not_start"}
	errProjectChanged = refusal{http.StatusConflict, "project_changed"} // the page is older than the project
	errProjectClosed  = refusal{http.StatusConflict, "project_closed"}
	errProjectFull    = refusal{http.StatusConflict, "project_full"}
)

// startProject records one Start: who, when, which issues and how much.
func (s *Server) startProject(w http.ResponseWriter, r *http.Request) {
	var in ProjectStartRequest
	p, ok := s.humanAct(w, r, &in)
	if !ok {
		return
	}
	asked, repositories := in.asked()
	if len(asked) == 0 || in.AmountMicroUSD <= 0 {
		refuse(w, http.StatusBadRequest, "bad_start")
		return
	}
	s.actOnProject(w, r, p, "start", repositories, func(pr *factoryv1.Project, by string) error {
		if projectstart.Started(pr, asked) {
			return nil
		}
		next, ok := agreed(pr, asked, in.AmountMicroUSD)
		switch err := s.notNow(pr, repositories); {
		case err != nil:
			return err
		case !ok:
			return errProjectChanged
		case full(pr):
			return errProjectFull
		}
		projectstart.Begin(pr, by, s.nowTime(), next, in.AmountMicroUSD)
		return nil
	})
}

// notNow is why no Start of pr in repositories is taken now, nil when one is.
func (s *Server) notNow(pr *factoryv1.Project, repositories []string) error {
	switch {
	case pr.Status.State == factoryv1.ProjectClosed:
		return errProjectClosed
	case projectstart.Paused(pr):
		return refusal{http.StatusConflict, "project_paused"}
	case slices.ContainsFunc(repositories, s.privateRefused): // v4 D3
		return refusal{http.StatusForbidden, "private_code_unacknowledged"}
	case len(s.Cfg.Current().Meter.Prices) == 0:
		return refusal{http.StatusServiceUnavailable, "meter_unpriced"} // an amount could not be counted
	}
	return nil
}

// asked is the issues a Start names, none when one of them is no issue of a page, and their repositories, each once.
func (in ProjectStartRequest) asked() (issues []factoryv1.ProjectStartIssue, repositories []string) {
	for _, i := range in.Issues {
		if !projectRepository.MatchString(i.Repository) || i.Issue <= 0 {
			return nil, nil
		}
		issues = append(issues, factoryv1.ProjectStartIssue{Repository: i.Repository, Issue: i.Issue})
		if !among(repositories, i.Repository) {
			repositories = append(repositories, i.Repository)
		}
	}
	return issues, repositories
}

// among reports whether repositories has one of this name, as GitHub compares them.
func among(repositories []string, name string) bool {
	return slices.ContainsFunc(repositories, func(r string) bool { return strings.EqualFold(r, name) })
}

// agreed is what a Start of pr covers now in the repositories of asked, in the project's order, and whether that is
// still what the person saw: the same issues, for the same amount.
func agreed(pr *factoryv1.Project, asked []factoryv1.ProjectStartIssue, microUSD int64) ([]factoryv1.ProjectStartIssue, bool) {
	var repositories, saw, now []string
	for _, i := range asked {
		repositories, saw = append(repositories, i.Repository), append(saw, issueKey(i))
	}
	next, most, _ := projectstart.Next(pr, func(repository string) bool { return among(repositories, repository) })
	for _, i := range next {
		now = append(now, issueKey(i))
	}
	slices.Sort(saw)
	slices.Sort(now)
	return next, most == microUSD && slices.Equal(saw, now)
}

func issueKey(i factoryv1.ProjectStartIssue) string {
	return fmt.Sprintf("%s#%d", strings.ToLower(i.Repository), i.Issue)
}

// addToProject adds to the amount of a project that runs.
func (s *Server) addToProject(w http.ResponseWriter, r *http.Request) {
	var in ProjectAddRequest
	p, ok := s.humanAct(w, r, &in)
	if !ok {
		return
	}
	if in.AmountMicroUSD <= 0 || in.AmountMicroUSD > envelope.MaxMicroUSD || in.ApprovedMicroUSD < 0 {
		refuse(w, http.StatusBadRequest, "bad_amount")
		return
	}
	s.actOnProject(w, r, p, "add", nil, func(pr *factoryv1.Project, by string) error {
		switch approved := projectstart.Approved(pr.Status.Record); {
		case pr.Status.State == factoryv1.ProjectClosed:
			return errProjectClosed
		case approved == in.ApprovedMicroUSD+in.AmountMicroUSD:
			return nil
		case approved != in.ApprovedMicroUSD || approved == 0: // a stopped project needs a Start, not money
			return errProjectChanged
		case full(pr):
			return errProjectFull
		}
		projectstart.Begin(pr, by, s.nowTime(), nil, in.AmountMicroUSD)
		return nil
	})
}

// controlProject is an act that needs no more than who asks: pause, resume and stop.
func (s *Server) controlProject(act string, change func(pr *factoryv1.Project, by string, now time.Time)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := s.humanAct(w, r, &struct{}{})
		if !ok {
			return
		}
		s.actOnProject(w, r, p, act, nil, func(pr *factoryv1.Project, by string) error {
			change(pr, by, s.nowTime())
			return nil
		})
	}
}

// full reports whether pr's record has no room for another Start or added amount.
func full(pr *factoryv1.Project) bool {
	return pr.Status.Record != nil && len(pr.Status.Record.Starts) >= projectstart.MaxStarts
}

// humanAct is the person who sends an act with their own token, its body read into in.
func (s *Server) humanAct(w http.ResponseWriter, r *http.Request, in any) (authn.Principal, bool) {
	p, ok := s.caller(w, r)
	if !ok {
		return p, false
	}
	if p.Sponsored || p.Internal || p.Kind != envelope.ActorHuman {
		refuse(w, http.StatusForbidden, "human_only")
		return p, false
	}
	return p, decodeStrict(w, r, in)
}

// actOnProject applies change to the project of the request, for a person who may read its umbrella and start tasks in
// each of repositories, the umbrella's when it names none. change sees the Project as it is stored, once more when
// someone else wrote it meanwhile, and a refusal it returns is the answer.
func (s *Server) actOnProject(w http.ResponseWriter, r *http.Request, p authn.Principal, act string, repositories []string,
	change func(pr *factoryv1.Project, by string) error) {
	ctx := r.Context()
	pr, ok := s.visibleProject(ctx, w, p, r.PathValue("project"))
	if !ok {
		return
	}
	if len(repositories) == 0 {
		repositories = []string{pr.Spec.Repository}
	}
	if login, ok := s.mayAct(ctx, w, p, pr.Spec.Repository, repositories); ok && s.changeProject(ctx, w, p, act, pr, login, change) {
		w.WriteHeader(http.StatusOK)
	}
}

// mayAct is p's GitHub login, read on umbrella's connection, when they may start tasks in each of repositories.
// Otherwise it has answered.
func (s *Server) mayAct(ctx context.Context, w http.ResponseWriter, p authn.Principal, umbrella string, repositories []string) (string, bool) {
	login, code, reason := s.linkedLogin(ctx, p, umbrella)
	if reason != "" {
		refuse(w, code, reason)
		return "", false
	}
	for _, repository := range repositories {
		may, err := s.mayStart(ctx, s.Cfg.Current(), repository, login)
		if err != nil {
			s.failAct(ctx, w, p.ID, "access_unverified", err)
			return "", false
		}
		if !may {
			refuse(w, errMayNotStart.code, errMayNotStart.reason)
			return "", false
		}
	}
	return login, true
}

// changeProject writes change to pr for login, and reports whether it did. Otherwise it has answered.
func (s *Server) changeProject(ctx context.Context, w http.ResponseWriter, p authn.Principal, act string, pr *factoryv1.Project, login string,
	change func(pr *factoryv1.Project, by string) error) bool {
	err := project.Change(ctx, s.Rooms, pr, func(pr *factoryv1.Project) error { return change(pr, login) })
	var no refusal
	switch {
	case errors.As(err, &no):
		refuse(w, no.code, no.reason)
	case err != nil:
		s.failAct(ctx, w, p.ID, "projects_unavailable", err)
	default:
		s.log().InfoContext(ctx, "project act", "project", pr.Name, "act", act, "principal", p.ID)
		return true
	}
	return false
}

// mayStart is whether login may start tasks in repository (PJ13): one this factory serves and owns, whose rule lets
// them, and that GitHub lets them write. The broker asserts nothing, so it is asked here again.
func (s *Server) mayStart(ctx context.Context, cfg *config.Config, repository, login string) (bool, error) {
	rc := cfg.RepositoryFor(repository)
	if rc == nil || s.Owned == nil || !s.Owned(rc.Name) || !rc.MayStart(login, cfg.Budgets) {
		return false, nil
	}
	writes, err := s.actLoginWrites(ctx, rc.Name, login)
	if err != nil {
		return false, fmt.Errorf("read who may write %s: %w", rc.Name, err)
	}
	return writes, nil
}
