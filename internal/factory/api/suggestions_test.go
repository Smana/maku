// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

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
	list := func(token string) string {
		w := doRoutineReq(h, http.MethodGet, token, "/v1/routines/suggestions", "")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", token, w.Code, w.Body)
		}
		return w.Body.String()
	}
	if got := list("maint"); !strings.Contains(got, `"count":3`) || strings.Contains(got, coordOther) {
		t.Fatalf("a maintainer sees their repositories only: %s", got)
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
