// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/envelope"
	"github.com/Smana/maku/internal/factory/skillpin"
	"github.com/Smana/maku/internal/factory/skillsource"
	"github.com/Smana/maku/internal/skills"
)

const (
	// skillsRoute is the Skills tab's list: every marked skill on the default branch, no text.
	skillsRoute = "GET /v1/skills/{owner}/{name}"
	// skillRoute is one marked skill with its SKILL.md text at the head commit.
	skillRoute = "GET /v1/skills/{owner}/{name}/{skill}"
	// skillSourcesRoute lists the resolved skills from the factory's configured trusted public
	// sources for a repository, pinned to commit (recommendations R14).
	skillSourcesRoute = "GET /v1/skill-sources/{owner}/{name}"
)

// SkillLister reads a repository's marked run skills on its default branch; *skillpin.Reader
// implements it.
type SkillLister interface {
	MarkedSkills(ctx context.Context, repository string) (string, []skillpin.Marked, error)
}

var _ SkillLister = (*skillpin.Reader)(nil)

// brokerRead reports the broker's own system token (D33): the one system caller the skills routes,
// the served repository list and the workflows admit, for a local-mode human, whose standing the
// broker has already checked.
func brokerRead(p authn.Principal) bool {
	return p.Kind == envelope.ActorSystem && p.ID == BrokerPrincipal && !p.Sponsored && !p.Internal
}

// skillRepository authenticates a human caller, as the workflows catalogue does, or the broker
// (D33), and resolves the repository they read and this factory owns (the fence). The broker skips
// the per-human GitHub read check only. It writes the refusal and returns "".
func (s *Server) skillRepository(w http.ResponseWriter, r *http.Request) string {
	if s.Skills == nil {
		http.NotFound(w, r)
		return ""
	}
	cfg := s.Cfg.Current()
	p, err := s.Auth.Authenticate(r)
	asked := r.PathValue("owner") + "/" + r.PathValue("name")
	var repo string
	switch {
	case errors.Is(err, authn.ErrForbidden):
		refuse(w, http.StatusForbidden, "not_permitted")
		return ""
	case err != nil:
		refuse(w, http.StatusUnauthorized, "unauthenticated")
		return ""
	case brokerRead(p):
		if repo = s.configured(cfg, asked); repo == "" {
			refuse(w, http.StatusNotFound, "not_found")
			return ""
		}
	case p.Internal || p.Sponsored || p.Kind != envelope.ActorHuman || p.Sub == "":
		refuse(w, http.StatusForbidden, "human_only")
		return ""
	default:
		if repo = s.readable(cfg, w, r, p, asked); repo == "" {
			return ""
		}
	}
	if s.Owned == nil || !s.Owned(repo) { // v2 D7: another factory's skills are not this one's to read
		refuse(w, http.StatusNotFound, "not_found")
		return ""
	}
	return repo
}

// listSkills is GET /v1/skills/{owner}/{name}: every marked skill on the default branch, validated,
// for the broker's Skills tab. Read-only; it records nothing and returns no file contents.
func (s *Server) listSkills(w http.ResponseWriter, r *http.Request) {
	repo := s.skillRepository(w, r)
	if repo == "" {
		return
	}
	commit, marked, err := s.Skills.MarkedSkills(r.Context(), repo)
	if err != nil {
		s.log().Warn("skills: the default branch could not be read", "repository", repo, "err", err)
		refuse(w, http.StatusServiceUnavailable, "skills_unavailable")
		return
	}
	out := skills.Listing{Commit: commit, Skills: make([]skills.Listed, 0, len(marked))}
	for _, m := range marked {
		out.Skills = append(out.Skills, m.Listed)
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, http.StatusOK, out)
}

// getSkill is GET /v1/skills/{owner}/{name}/{skill}: one marked skill and its SKILL.md text at the
// head commit, for the tab's detail view. A name not marked on the default branch is a 404.
func (s *Server) getSkill(w http.ResponseWriter, r *http.Request) {
	repo := s.skillRepository(w, r)
	if repo == "" {
		return
	}
	name := r.PathValue("skill")
	if !skills.ValidName(name) {
		refuse(w, http.StatusBadRequest, "bad_skill")
		return
	}
	commit, marked, err := s.Skills.MarkedSkills(r.Context(), repo)
	if err != nil {
		s.log().Warn("skills: the default branch could not be read", "repository", repo, "err", err)
		refuse(w, http.StatusServiceUnavailable, "skills_unavailable")
		return
	}
	for _, m := range marked {
		if m.Name == name {
			w.Header().Set("Cache-Control", "no-store")
			reply(w, http.StatusOK, skills.ListedSkill{Commit: commit, Skill: m.Listed, Text: m.Text})
			return
		}
	}
	refuse(w, http.StatusNotFound, "not_found")
}

// listTrustedSkillSources is GET /v1/skill-sources/{owner}/{name}: resolved skills from the
// factory's configured skills.trustedSources (public repositories only, cached per commit).
func (s *Server) listTrustedSkillSources(w http.ResponseWriter, r *http.Request) {
	repo := s.skillRepository(w, r)
	if repo == "" {
		return
	}
	out := skills.TrustedListing{Entries: []skills.TrustedEntry{}}
	cfg := s.Cfg.Current()
	if s.SkillSources != nil && len(cfg.Skills.TrustedSources) > 0 {
		if res := s.SkillSources(r.Context(), repo); res != nil {
			for _, src := range res.Resolve(r.Context(), cfg.Skills.TrustedSources) {
				if src.Unavailable {
					continue
				}
				for _, e := range src.Entries {
					out.Entries = append(out.Entries, skills.TrustedEntry{
						Repo:        e.Repo,
						Commit:      e.SHA,
						Path:        e.Path,
						Name:        e.Name,
						Description: e.Description,
					})
				}
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, http.StatusOK, out)
}

var _ = (*skillsource.Resolver)(nil)
