// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/upkeep"
)

type fakeSuggester map[string][]upkeep.Suggestion

func (f fakeSuggester) Suggest(_ context.Context, repository string) ([]upkeep.Suggestion, error) {
	return f[repository], nil
}

func TestRoutineSuggestions(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	s, _, _, _ := routineWriteTestServer(t, true, now)
	s.Now = func() time.Time { return now }
	s.Suggester = fakeSuggester{
		coordPrimary: {{Repository: coordPrimary, Routine: "doc-drift", ProbeKind: "renovate-red", Count: 3, Refs: []int{1, 2, 3}}},
		coordOther:   {{Repository: coordOther, Routine: "doc-drift", ProbeKind: "renovate-red", Count: 9}},
	}
	h := s.Handler()
	list := func(token string, repository ...string) string {
		path := "/v1/routines/suggestions"
		if len(repository) > 0 {
			path += "?repository=" + repository[0]
		}
		w := doRoutineReq(h, http.MethodGet, token, path, "")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", token, w.Code, w.Body)
		}
		return w.Body.String()
	}
	if got := list("maint"); !strings.Contains(got, `"count":3`) || strings.Contains(got, coordOther) {
		t.Fatalf("a maintainer sees their repositories only: %s", got)
	}
	if got := list("maint", strings.ToUpper(coordPrimary)); !strings.Contains(got, `"count":3`) {
		t.Fatalf("one repository's own suggestions: %s", got)
	}
	if got := list("maint", "acme/none"); !strings.Contains(got, `"suggestions":[]`) {
		t.Fatalf("another repository's suggestions: %s", got)
	}
	for _, bad := range []string{"../evil", "not-a-repo", "a/b/c", "acme/..", strings.Repeat("a", 71) + "/" + strings.Repeat("b", 71)} {
		if w := doRoutineReq(h, http.MethodGet, "maint", "/v1/routines/suggestions?repository="+bad, ""); w.Code != http.StatusBadRequest {
			t.Fatalf("bad repository %q: got %d %s, want 400", bad, w.Code, w.Body)
		}
	}
	if got := list("nowrite"); !strings.Contains(got, `"suggestions":[]`) {
		t.Fatalf("someone who cannot write is offered a routine: %s", got)
	}
	path := "/v1/routines/" + coordPrimary + "/doc-drift/suggestion/dismiss"
	if w := doRoutineReq(h, http.MethodPost, "nowrite", path, "{}"); w.Code != http.StatusForbidden {
		t.Fatalf("dismissed without write access: %d", w.Code)
	}
	if w := doRoutineReq(h, http.MethodPost, "maint", path, "{}"); w.Code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", w.Code, w.Body)
	}
	if got := list("maint"); !strings.Contains(got, `"suggestions":[]`) {
		t.Fatalf("shown after not now: %s", got)
	}
	now = now.Add(suggestionQuiet)
	if got := list("maint"); !strings.Contains(got, `"count":3`) {
		t.Fatalf("not back after 90 days: %s", got)
	}
}

func TestEachSuggestionIsCountedOnce(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	s, _, _, _ := routineWriteTestServer(t, true, now)
	s.Now = func() time.Time { return now }
	const red, gaps = "doc-drift", "dead-code"
	s.Suggester = fakeSuggester{coordPrimary: {
		{Repository: coordPrimary, Routine: red, ProbeKind: "renovate-red", Count: 3},
	}}
	scrape := scraped(t, s)
	h := s.Handler()
	for range 2 {
		doRoutineReq(h, http.MethodGet, "maint", "/v1/routines/suggestions", "")
	}
	for range 2 {
		doRoutineReq(h, http.MethodPost, "maint", "/v1/routines/"+coordPrimary+"/"+red+"/suggestion/dismiss", "{}")
	}
	s.suggested.offer(upkeep.Suggestion{Repository: coordPrimary, Routine: gaps, ProbeKind: "issues"})
	repos := s.Cfg.(*config.Config).Repositories
	i := slices.IndexFunc(repos, func(r config.Repository) bool { return r.Name == coordPrimary })
	repos[i].Routines = append(repos[i].Routines, config.RoutineBinding{Name: gaps})
	doRoutineReq(h, http.MethodGet, "maint", "/v1/routines/suggestions", "")
	body := scrape()
	for _, want := range []string{
		`maku_factory_routine_suggestions_total{kind="renovate-red",result="offered"} 1`,
		`maku_factory_routine_suggestions_total{kind="renovate-red",result="put_off"} 1`,
		`maku_factory_routine_suggestions_total{kind="issues",result="set_up"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
}
