// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/store"
)

// ReadinessStore keeps the maintainers' dismissals of a repository's setup checks, and counts its
// finished tasks. *store.Store implements it.
type ReadinessStore interface {
	AdviceReadinessDismissed(ctx context.Context, repository string, since time.Time) (bool, error)
	DismissAdviceReadiness(ctx context.Context, principal, repository string, now time.Time) error
	FinishedTaskCounts(ctx context.Context, repositories []string) (map[string]int, error)
}

var _ ReadinessStore = (*store.Store)(nil)

// ReadinessInspector reads a repository's default branch for the three R13 readiness files
// (AGENTS.md, .github/agent-checks.yaml, and an acceptance-check issue template).
type ReadinessInspector interface {
	InspectReadiness(ctx context.Context, repository string) (advice.ReadinessInput, error)
}

// adviceReadiness serves GET /api/advice/readiness?repository=owner/name (R13): what a repository with no
// finished task still misses, for its maintainers, unless one of them dismissed it in the last 90 days.
func (s *Server) adviceReadiness(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	repo := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("repository")))
	maintainer, ok := s.adviceRepository(ctx, w, r, p, repo)
	if !ok {
		return
	}
	findings := []advice.ReadinessFinding{}
	if maintainer && s.Readiness != nil && s.ReadinessCheck != nil {
		found, err := s.setupChecks(ctx, repo)
		if err != nil {
			s.adviceDown(w, r, err)
			return
		}
		findings = append(findings, found...)
	}
	writeJSON(w, map[string]any{"findings": findings})
}

func (s *Server) setupChecks(ctx context.Context, repo string) ([]advice.ReadinessFinding, error) {
	dismissed, err := s.Readiness.AdviceReadinessDismissed(ctx, repo, s.now().Add(-advice.DismissedFor))
	if err != nil || dismissed {
		return nil, err
	}
	finished, err := s.Readiness.FinishedTaskCounts(ctx, []string{repo})
	if err != nil || finished[repo] > 0 { // GitHub is read only for a repository that may miss something
		return nil, err
	}
	in, err := s.ReadinessCheck.InspectReadiness(ctx, repo)
	if err != nil {
		return nil, err
	}
	return advice.CheckReadiness(in), nil
}

// adviceReadinessDismiss serves POST /api/advice/readiness/dismiss {"repository": "owner/name"}: a
// maintainer hides the setup checks from everyone on the repository for 90 days.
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
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	maintainer, ok := s.adviceRepository(ctx, w, r, p, in.Repository)
	switch {
	case !ok:
		return
	case !maintainer || s.Readiness == nil:
		http.Error(w, "not permitted", http.StatusForbidden)
		return
	}
	if err := s.Readiness.DismissAdviceReadiness(ctx, p.ID, in.Repository, s.now()); err != nil {
		s.adviceDown(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
