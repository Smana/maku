// SPDX-License-Identifier: Apache-2.0

package humanapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/advice"
	"github.com/Smana/maku/internal/factory/skillrequest"
	"github.com/Smana/maku/internal/fanout"
	"github.com/Smana/maku/internal/skills"
	"github.com/Smana/maku/internal/store"
)

const testTrustedCommit = "0123456789abcdef0123456789abcdef01234567"

type fakeTrustedSkills struct {
	byRepo map[string]skills.TrustedListing
	err    error
}

func (f fakeTrustedSkills) TrustedSkills(_ context.Context, _, repo string) (skills.TrustedListing, error) {
	if f.err != nil {
		return skills.TrustedListing{}, f.err
	}
	if l, ok := f.byRepo[repo]; ok {
		return l, nil
	}
	return f.byRepo["*"], nil
}

type kindRecs struct {
	byRepoCI    map[string][]store.EvidenceCount
	byRepoPaths map[string][]store.EvidenceCount
}

func (f *kindRecs) TaskEvidenceCounts(_ context.Context, repo, kind string, _ time.Time, _ int) ([]store.EvidenceCount, error) {
	if kind == store.EvidenceChangedPath {
		return f.byRepoPaths[repo], nil
	}
	return f.byRepoCI[repo], nil
}
func (f *kindRecs) TaskEvidenceRooms(context.Context, string, string, []string, time.Time, int) ([]store.EvidenceRoom, error) {
	return nil, nil
}
func (f *kindRecs) SkillOutcomes(context.Context, string, time.Time) (map[string]store.SkillOutcome, error) {
	return map[string]store.SkillOutcome{}, nil
}
func (f *kindRecs) SkillWindowUsage(context.Context, string, time.Time) (map[string]store.SkillUsage, error) {
	return map[string]store.SkillUsage{}, nil
}
func (f *kindRecs) RecDismissals(context.Context, string, time.Time) ([]string, error) {
	return nil, nil
}
func (f *kindRecs) DismissRecommendation(context.Context, store.RecDismissal) error { return nil }
func (f *kindRecs) LatestRecCards(context.Context, string, time.Time) ([]store.RecCard, error) {
	return nil, nil
}

func setupAdviceSkills(t *testing.T, recs RecommendationStore, trusted TrustedSkillCatalogue, repos []string, enableAdvice bool) env {
	t.Helper()
	return skillsSetupWith(t, &memSkillStore{}, func(s *Server, _ *fanout.Hub, _ *hubView) {
		s.Recommendations = recs
		s.TrustedSkills = trusted
		s.Catalogue = NewCatalogueCache(&fakeFactoryCatalogue{repos: repos}, nil, nil)
		if enableAdvice {
			entries, err := advice.Catalogue(nil)
			if err != nil {
				t.Fatal(err)
			}
			s.Advice = newFakeAdvice()
			s.AdviceEntries = entries
		}
	})
}

func TestAdviceSkillsRoute(t *testing.T) {
	t.Run("disabled when human.recommendations.enabled is false", func(t *testing.T) {
		e := setupAdviceSkills(t, &kindRecs{}, nil, []string{"Smana/maku"}, false)
		code, _ := get(t, e, "/api/advice/skills", reader(true))
		if code != http.StatusNotFound {
			t.Fatalf("code = %d, want 404 when advice disabled", code)
		}
	})

	t.Run("maintainer gets aggregated skillrec cards, trusted import candidates, and public skills link", func(t *testing.T) {
		recs := &kindRecs{
			byRepoCI: map[string][]store.EvidenceCount{
				"Smana/maku": {
					{Item: "tflint", Count: 3, Rooms: []string{"k2m4p6qa", "k2m4p6qb", "k2m4p6qc"}},
				},
			},
			byRepoPaths: map[string][]store.EvidenceCount{
				"Smana/maku": {
					{Item: "charts/maku", Count: 2},
				},
			},
		}
		trusted := fakeTrustedSkills{byRepo: map[string]skills.TrustedListing{
			"*": {Entries: []skills.TrustedEntry{
				{
					Repo:        "anthropics/skills",
					Commit:      testTrustedCommit,
					Path:        "skills/terraform-lint",
					Name:        "terraform-lint",
					Description: "Fix tflint warnings in Terraform modules",
				},
				{
					Repo:        "anthropics/skills",
					Commit:      testTrustedCommit,
					Path:        "skills/unrelated",
					Name:        "unrelated",
					Description: "Write haikus",
				},
			}},
		}}
		e := setupAdviceSkills(t, recs, trusted, []string{"Smana/maku"}, true)
		code, body := get(t, e, "/api/advice/skills", reader(true))
		if code != http.StatusOK {
			t.Fatalf("code = %d: %s", code, body)
		}
		var out adviceSkillsResponse
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatalf("decode: %v\n%s", err, body)
		}
		if len(out.Repositories) != 1 || out.Repositories[0].Repository != "Smana/maku" {
			t.Fatalf("repositories = %+v", out.Repositories)
		}
		repoOut := out.Repositories[0]
		if len(repoOut.Cards) != 2 || repoOut.Cards[0].Rule != "ci_check" || repoOut.Cards[0].Draft == nil ||
			repoOut.Cards[1].Rule != "import" || repoOut.Cards[1].Draft == nil || repoOut.Cards[1].Source == nil ||
			repoOut.Cards[1].Source.Name != "terraform-lint" {
			t.Fatalf("cards = %+v, want ci_check and import cards with maintainer drafts", repoOut.Cards)
		}
		if len(repoOut.Imports) != 1 || repoOut.Imports[0].Name != "terraform-lint" || repoOut.Imports[0].Commit != testTrustedCommit {
			t.Fatalf("imports = %+v, want terraform-lint pinned to %s", repoOut.Imports, testTrustedCommit)
		}
		// Verify the import draft parses cleanly as a valid skill: import request!
		if repoOut.Imports[0].Draft == nil {
			t.Fatal("import candidate missing draft")
		}
		parsed, isReq, err := skillrequest.Parse(repoOut.Imports[0].Draft.Body)
		if err != nil || !isReq || parsed.Kind != skillrequest.Import ||
			parsed.Source.Repository != "anthropics/skills" || parsed.Source.Path != "skills/terraform-lint" ||
			parsed.Source.Ref != testTrustedCommit {
			t.Fatalf("Parse(import draft) = (%+v, %v, %v)", parsed, isReq, err)
		}
		if repoOut.PublicSkills == nil || !strings.Contains(repoOut.PublicSkills.Label, "Terraform") ||
			!strings.HasPrefix(repoOut.PublicSkills.URL, "https://github.com/search?") {
			t.Fatalf("repo publicSkills = %+v", repoOut.PublicSkills)
		}
		if out.PublicSkills == nil || out.PublicSkills.URL != repoOut.PublicSkills.URL {
			t.Fatalf("top publicSkills = %+v", out.PublicSkills)
		}
	})

	t.Run("non-maintainer sees zero repositories in aggregate and 403 on explicit repo", func(t *testing.T) {
		recs := &kindRecs{
			byRepoCI: map[string][]store.EvidenceCount{
				"Smana/maku": {
					{Item: "tflint", Count: 4, Rooms: []string{"k2m4p6qa", "k2m4p6qb", "k2m4p6qc", "k2m4p6qd"}},
				},
			},
		}
		e := setupAdviceSkills(t, recs, nil, []string{"Smana/maku"}, true)

		code, body := get(t, e, "/api/advice/skills", reader(false))
		if code != http.StatusOK {
			t.Fatalf("aggregate code = %d: %s", code, body)
		}
		var out adviceSkillsResponse
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Repositories) != 0 {
			t.Fatalf("non-maintainer saw %d repositories: %+v", len(out.Repositories), out.Repositories)
		}

		code, body = get(t, e, "/api/advice/skills?repo=Smana/maku", reader(false))
		if code != http.StatusForbidden {
			t.Fatalf("explicit repo code = %d: %s, want 403", code, body)
		}
	})

	t.Run("query stack parameter is sanitized into publicSkills link", func(t *testing.T) {
		e := setupAdviceSkills(t, &kindRecs{}, nil, []string{"Smana/maku"}, true)
		code, body := get(t, e, "/api/advice/skills?repo=Smana/maku&stack=terraform&stack=org:evil", reader(true))
		if code != http.StatusOK {
			t.Fatalf("code = %d: %s", code, body)
		}
		var out adviceSkillsResponse
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		if out.PublicSkills == nil || out.PublicSkills.Label != "Browse public Terraform skills on GitHub" ||
			strings.Contains(out.PublicSkills.URL, "evil") {
			t.Fatalf("publicSkills = %+v", out.PublicSkills)
		}
	})
}
