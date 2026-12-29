// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/skillrec"
	"github.com/Smana/maku/internal/store"
)

// adviceDigest serves GET /api/advice/digest?repository=owner/name to a chat app, on the repositories it
// serves: {"open": true} when the repository has a suggestion open. It never says which, how many, or whose
// tasks brought it.
func (s *Server) adviceDigest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p, cfg, ok := s.chatCaller(w, r)
	if !ok {
		return
	}
	if p.Internal {
		http.Error(w, "not permitted", http.StatusForbidden)
		return
	}
	if !s.readAllowed(w, r, p) {
		return
	}
	repo := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("repository")))
	if !s.sponsoredRepoAllowed(p.ID, repo) {
		http.Error(w, "not permitted", http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()
	if !cfg.AllowPrivateRepos {
		pub, err := s.chatRepoPublic(ctx, repo)
		if err != nil {
			s.log().WarnContext(ctx, "advice digest visibility unverified, held private", "repository", logSafe(repo), errAttr(err))
		}
		if err != nil || !pub {
			writeJSON(w, map[string]bool{"open": false})
			return
		}
	}
	open, err := s.openSuggestions(ctx, p, repo)
	if err != nil {
		s.adviceDown(w, r, err)
		return
	}
	writeJSON(w, map[string]bool{"open": open})
}

// openSuggestions reports whether repo's Suggestions tab has one that Maku sees with nobody signed in: a sent
// fix still open on GitHub, a setup check, or a skill for a check that keeps failing. A fix nobody has sent
// yet is private to the people whose tasks brought it, so it does not count; removal, model and import skill
// cards are left out too.
func (s *Server) openSuggestions(ctx context.Context, p authn.Principal, repo string) (bool, error) {
	fixes, err := s.Advice.AdviceFixes(ctx, []string{repo})
	if err != nil {
		return false, err
	}
	s.settleFixes(ctx, p, fixes)
	if slices.ContainsFunc(fixes, func(f store.AdviceFix) bool { return f.State == "sent" }) {
		return true, nil
	}
	if s.Readiness != nil && s.ReadinessCheck != nil {
		if found, err := s.setupChecks(ctx, repo); err != nil || len(found) > 0 {
			return len(found) > 0, err
		}
	}
	if !s.skillsEnabled() || s.Recommendations == nil {
		return false, nil
	}
	now := s.now()
	ci, err := s.Recommendations.TaskEvidenceCounts(ctx, repo, store.EvidenceCIFailure, now.Add(-skillrec.CIWindow), maxRecCIChecks)
	if err != nil {
		return false, err
	}
	failures := make([]skillrec.CIFailure, 0, len(ci))
	for _, c := range ci {
		failures = append(failures, skillrec.CIFailure{Check: c.Item, Count: c.Count, Rooms: c.Rooms})
	}
	cards := skillrec.CICards(failures)
	if len(cards) == 0 {
		return false, nil
	}
	dismissed, err := s.Recommendations.RecDismissals(ctx, repo, now.Add(-advice.DismissedFor))
	if err != nil {
		return false, err
	}
	return len(skillrec.Visible(cards, dismissed)) > 0, nil
}
