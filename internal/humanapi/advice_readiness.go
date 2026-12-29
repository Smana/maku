// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/api/v1alpha1"
	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/store"
)

// ReadinessStore persists per-maintainer dismissals of the day-one repository readiness check
// and counts finished tasks per repository. *store.Store implements it.
type ReadinessStore interface {
	AdviceReadinessDismissals(ctx context.Context, principal string) (map[string]bool, error)
	DismissAdviceReadiness(ctx context.Context, principal, repository string) error
	FinishedTaskCounts(ctx context.Context, repositories []string) (map[string]int, error)
}

var _ ReadinessStore = (*store.Store)(nil)

// ReadinessInspector reads a repository's default branch for the three R13 readiness files
// (AGENTS.md, .github/agent-checks.yaml, and an acceptance-check issue template).
type ReadinessInspector interface {
	InspectReadiness(ctx context.Context, repository string) (advice.ReadinessInput, error)
}

// maxReadinessRepos bounds how many candidate repositories GET /api/advice/readiness evaluates.
const maxReadinessRepos = 50

type readinessItem struct {
	Repository string                    `json:"repository"`
	Findings   []advice.ReadinessFinding `json:"findings"`
}

// isMaintainer reports whether p has write standing on repository: the local operator under
// human.mode local, or verified GitHub write permission via Identity + Access.
func (s *Server) isMaintainer(ctx context.Context, repository string, p authn.Principal) (bool, error) {
	if s.localOperator(p) {
		return true, nil
	}
	return s.writesRepository(ctx, repository, p)
}

// readinessCandidates collects unique, sorted repositories known to the broker for p (from the
// factory's served list and active Room objects), capped at maxReadinessRepos.
func (s *Server) readinessCandidates(ctx context.Context, p authn.Principal) []string {
	byLower := map[string]string{}
	add := func(repo string) {
		repo = strings.TrimSpace(repo)
		if len(repo) == 0 || len(repo) > 140 || !repositoryRE.MatchString(repo) {
			return
		}
		key := strings.ToLower(repo)
		if _, exists := byLower[key]; !exists {
			byLower[key] = repo
		}
	}
	if repos, err := s.planRepositories(ctx, p); err == nil {
		spelled := s.repoSpellings(ctx, p)
		for _, r := range repos {
			if canonical, ok := spelled[strings.ToLower(r)]; ok {
				add(canonical)
			} else {
				add(r)
			}
		}
	}
	if s.Rooms != nil {
		var list v1alpha1.RoomList
		if err := s.Rooms.List(ctx, &list, client.InNamespace(s.Namespace)); err == nil {
			for i := range list.Items {
				add(list.Items[i].Spec.Repository)
			}
		}
	}
	out := make([]string, 0, len(byLower))
	for _, repo := range byLower {
		out = append(out, repo)
	}
	slices.SortFunc(out, func(a, b string) int {
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	if len(out) > maxReadinessRepos {
		out = out[:maxReadinessRepos]
	}
	return out
}

// adviceReadiness serves GET /api/advice/readiness (R13): for maintainers of repositories with
// zero finished tasks and not yet dismissed by the caller, returns the day-one readiness findings.
func (s *Server) adviceReadiness(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	out := struct {
		Items []readinessItem `json:"items"`
	}{Items: []readinessItem{}}
	if s.Readiness == nil || s.ReadinessCheck == nil {
		writeJSON(w, out)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	candidates := s.readinessCandidates(ctx, p)
	if len(candidates) == 0 {
		writeJSON(w, out)
		return
	}
	dismissed, err := s.Readiness.AdviceReadinessDismissals(ctx, p.ID)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	var maintRepos []string
	for _, repo := range candidates {
		if dismissed[strings.ToLower(repo)] {
			continue
		}
		maint, err := s.isMaintainer(ctx, repo, p)
		if err != nil {
			s.log().WarnContext(ctx, "readiness access unverified", "repository", logSafe(repo), errAttr(err))
			continue
		}
		if !maint {
			continue
		}
		maintRepos = append(maintRepos, repo)
	}
	if len(maintRepos) == 0 {
		writeJSON(w, out)
		return
	}
	finished, err := s.Readiness.FinishedTaskCounts(ctx, maintRepos)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	for _, repo := range maintRepos {
		count := finished[strings.ToLower(repo)]
		if count > 0 {
			continue
		}
		in, err := s.ReadinessCheck.InspectReadiness(ctx, repo)
		if err != nil {
			s.log().WarnContext(ctx, "readiness inspection failed", "repository", logSafe(repo), errAttr(err))
			continue
		}
		in.Repository = repo
		in.FinishedTasks = count
		if findings := advice.CheckReadiness(in); len(findings) > 0 {
			out.Items = append(out.Items, readinessItem{Repository: repo, Findings: findings})
		}
	}
	writeJSON(w, out)
}

// adviceReadinessDismiss serves POST /api/advice/readiness/dismiss {"repository": "owner/name"}:
// marks the day-one check dismissed for the caller and repository so it is shown once.
func (s *Server) adviceReadinessDismiss(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	var in struct {
		Repository string `json:"repository"`
	}
	if !adviceBody(w, r, &in) {
		return
	}
	if len(in.Repository) > 140 || !repositoryRE.MatchString(in.Repository) {
		http.Error(w, "repository is owner/name", http.StatusBadRequest)
		return
	}
	if s.Readiness == nil {
		s.adviceDown(w, r, errors.New("readiness store not configured"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	maint, err := s.isMaintainer(ctx, in.Repository, p)
	if err != nil {
		http.Error(w, reasonAccessUnverified, http.StatusServiceUnavailable)
		return
	}
	if !maint {
		http.Error(w, "not permitted", http.StatusForbidden)
		return
	}
	if err := s.Readiness.DismissAdviceReadiness(ctx, p.ID, in.Repository); err != nil {
		s.adviceDown(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
