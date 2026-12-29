// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/authn"
	"github.com/Smana/maku/internal/runrequest"
	"github.com/Smana/maku/internal/skillrec"
	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
)

// maxAdviceSkillRepos bounds how many repositories GET /api/advice/skills inspects in one call.
const maxAdviceSkillRepos = 32

// TrustedSkillCatalogue reads the resolved skills from the factory's configured
// skills.trustedSources for a repository (recommendations R14); runrequest.Factory implements it.
type TrustedSkillCatalogue interface {
	TrustedSkills(ctx context.Context, accessToken, repository string) (skills.TrustedListing, error)
}

var _ TrustedSkillCatalogue = runrequest.Factory{}

// importCandidateView is one trusted-source import suggestion with a ready-to-file skill: import
// issue draft pinned to an exact commit SHA.
type importCandidateView struct {
	Repo        string          `json:"repo"`
	Commit      string          `json:"commit"`
	Path        string          `json:"path"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	MatchedOn   string          `json:"matchedOn"`
	Roles       []string        `json:"roles"`
	Draft       *skillrec.Issue `json:"draft,omitempty"`
}

// adviceSkillsRepo groups one maintained repository's skillrec cards, trusted-source import
// candidates, and browser-only GitHub public-skills search link.
type adviceSkillsRepo struct {
	Repository   string                     `json:"repository"`
	Cards        []cardView                 `json:"cards"`
	Imports      []importCandidateView      `json:"imports,omitempty"`
	PublicSkills *advice.PublicSkillsSearch `json:"publicSkills,omitempty"`
}

type adviceSkillsResponse struct {
	Repositories []adviceSkillsRepo         `json:"repositories"`
	PublicSkills *advice.PublicSkillsSearch `json:"publicSkills,omitempty"`
}

// adviceSkills serves GET /api/advice/skills (gated by human.recommendations.enabled): maintainer
// skill suggestions for the bell (recommendations R14 + Stage 3 public skills search link).
// Reuses cardsForRepo / skillrec directly with no duplicated rules, strictly filtered to
// repositories where the caller has maintainer standing (repoaccess write or local operator).
func (s *Server) adviceSkills(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adviceCaller(w, r)
	if !ok {
		return
	}
	explicitRepo := strings.TrimSpace(r.URL.Query().Get("repo"))
	if explicitRepo != "" && (len(explicitRepo) > 140 || !repositoryRE.MatchString(explicitRepo)) {
		writeRepoError(w, http.StatusBadRequest, "bad_repository", "Specify the repository as owner/name.")
		return
	}
	var queryStacks []string
	for _, raw := range r.URL.Query()["stack"] {
		for part := range strings.SplitSeq(raw, ",") {
			if part = strings.TrimSpace(part); part != "" {
				queryStacks = append(queryStacks, part)
			}
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
	defer cancel()

	var repos []string
	if explicitRepo != "" {
		_, write, _, err := s.skillRepoStanding(ctx, p, explicitRepo)
		switch {
		case err != nil:
			writeRepoError(w, http.StatusServiceUnavailable, reasonAccessUnverified, "GitHub access could not be verified right now; retry in a moment.")
			return
		case !write:
			writeRepoError(w, http.StatusForbidden, "not_maintainer", "Only a maintainer of this repository sees its skill suggestions.")
			return
		}
		repos = []string{explicitRepo}
	} else {
		repos = s.maintainedSkillRepos(ctx, p)
	}

	out := adviceSkillsResponse{Repositories: []adviceSkillsRepo{}}
	allStacks := append([]string(nil), queryStacks...)
	spellings := s.repoSpellings(ctx, p)
	for _, repo := range repos {
		entry, repoStacks, err := s.adviceSkillsForRepo(ctx, p, repo, spellings, queryStacks)
		if err != nil {
			if explicitRepo != "" {
				s.log().Warn("advice skills: read failed", "repository", logSafe(repo), errAttr(err))
				writeRepoError(w, http.StatusServiceUnavailable, "recommendations_unavailable", "The skill suggestions could not be read right now; retry in a moment.")
				return
			}
			s.log().Warn("advice skills: skipping unreadable repository", "repository", logSafe(repo), errAttr(err))
			continue
		}
		allStacks = append(allStacks, repoStacks...)
		if explicitRepo != "" || len(entry.Cards) > 0 || len(entry.Imports) > 0 || entry.PublicSkills != nil {
			out.Repositories = append(out.Repositories, entry)
		}
	}
	out.PublicSkills = advice.PublicSkillsLink(allStacks)
	writeJSON(w, out)
}

// maintainedSkillRepos lists the served repositories where p has maintainer standing, sorted and
// bounded to maxAdviceSkillRepos. Repositories where p lacks write access (or access cannot be
// verified) are omitted.
func (s *Server) maintainedSkillRepos(ctx context.Context, p authn.Principal) []string {
	spellings := s.repoSpellings(ctx, p)
	candidates := make([]string, 0, len(spellings))
	for _, name := range spellings {
		candidates = append(candidates, name)
	}
	slices.Sort(candidates)
	var out []string
	for _, repo := range candidates {
		if len(out) >= maxAdviceSkillRepos {
			break
		}
		_, write, _, err := s.skillRepoStanding(ctx, p, repo)
		if err != nil || !write {
			continue
		}
		out = append(out, repo)
	}
	return out
}

func (s *Server) adviceSkillsForRepo(ctx context.Context, p authn.Principal, repo string, spellings map[string]string, extraStacks []string) (adviceSkillsRepo, []string, error) {
	shown := repo
	if sp, ok := spellings[strings.ToLower(repo)]; ok {
		shown = sp
	}
	entry := adviceSkillsRepo{Repository: shown, Cards: []cardView{}}
	var (
		checks []string
		paths  []string
		terms  []string
	)
	if s.skillsEnabled() && s.Recommendations != nil {
		cards, _, err := s.cardsForRepo(ctx, p, repo)
		if err != nil {
			return adviceSkillsRepo{}, nil, err
		}
		for _, c := range cards {
			entry.Cards = append(entry.Cards, s.cardViewOf(c, repo, shown, true))
			if c.Check != "" {
				checks = append(checks, c.Check)
				terms = append(terms, c.Check)
			}
			if c.Suggestion != "" {
				terms = append(terms, c.Suggestion)
			}
		}
		// Best-effort read of recent changed paths to enrich stack inference for Stage 3 search
		// links and trusted-source matching; a read failure never blocks cards.
		if dirRows, err := s.Recommendations.TaskEvidenceCounts(ctx, repo, store.EvidenceChangedPath, s.now().Add(-skillrec.CIWindow), maxFindMorePaths); err == nil {
			for _, row := range dirRows {
				paths = append(paths, row.Item)
			}
		}
	}
	stacks := append([]string(nil), extraStacks...)
	stacks = append(stacks, advice.InferStacks(checks, paths)...)
	entry.PublicSkills = advice.PublicSkillsLink(stacks)
	if entry.PublicSkills != nil {
		stacks = entry.PublicSkills.Stacks
	}

	if s.TrustedSkills != nil {
		if tok, _, err := s.skillTokenFor(p); err == nil {
			if trusted, err := s.TrustedSkills.TrustedSkills(ctx, tok, repo); err == nil && len(trusted.Entries) > 0 {
				installed := s.installedSkillNames(ctx, tok, repo)
				matched := advice.MatchTrustedSkills(trusted.Entries, stacks, terms, installed)
				for _, m := range matched {
					entry.Imports = append(entry.Imports, importCandidateViewOf(m))
				}
			}
		}
	}
	return entry, stacks, nil
}

func (s *Server) installedSkillNames(ctx context.Context, tok, repo string) []string {
	if s.SkillCatalogue == nil {
		return nil
	}
	list, err := s.SkillCatalogue.Skills(ctx, tok, repo)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(list.Skills))
	for _, sk := range list.Skills {
		if skills.ValidName(sk.Name) {
			out = append(out, sk.Name)
		}
	}
	return out
}

func importCandidateViewOf(c advice.ImportCandidate) importCandidateView {
	roles := []string{"implementer"}
	body := fmt.Sprintf(
		"skill: import %s %s %s\nroles: %s\n\n## Why\n\n%s.\n\nPinned to `%s@%s/%s`; SkillSpector scans the pull request automatically before a human merges.\n",
		c.Repo, c.Path, c.Commit, strings.Join(roles, " "), c.MatchedOn, c.Repo, c.Commit, c.Path,
	)
	return importCandidateView{
		Repo:        c.Repo,
		Commit:      c.Commit,
		Path:        c.Path,
		Name:        c.Name,
		Description: c.Description,
		MatchedOn:   c.MatchedOn,
		Roles:       roles,
		Draft: &skillrec.Issue{
			Title: "skills: import " + c.Name,
			Body:  body,
		},
	}
}
