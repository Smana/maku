// SPDX-License-Identifier: Apache-2.0

package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/Smana/maku/internal/factory/upkeep"
)

// suggestionQuiet is how long a "not now" lasts, for everyone on the repository.
const suggestionQuiet = 90 * 24 * time.Hour

// RoutineSuggester finds the unbound routines that would have work on a repository.
type RoutineSuggester interface {
	Suggest(ctx context.Context, repository string) ([]upkeep.Suggestion, error)
}

// routineSuggestions serves GET /v1/routines/suggestions: only for repositories the caller can set a routine
// up on, the most work first. A repository that cannot be read is left out: a suggestion is a bonus.
func (s *Server) routineSuggestions(w http.ResponseWriter, r *http.Request) {
	cfg := s.Cfg.Current()
	p, ok := s.routineReader(w, r)
	if !ok {
		return
	}
	if s.Suggester == nil || s.RoutineState == nil {
		refuse(w, http.StatusNotFound, "not_found")
		return
	}
	states, err := s.RoutineState.List(r.Context())
	if err != nil {
		s.log().WarnContext(r.Context(), "routine state list failed", "error", err)
		refuse(w, http.StatusServiceUnavailable, "routine_state_unavailable")
		return
	}
	repos := s.readableRepoList(r.Context(), cfg, p)
	found := make([][]upkeep.Suggestion, len(repos))
	var wg errgroup.Group
	wg.SetLimit(repoCheckLimit)
	for i := range repos {
		rc := &repos[i]
		wg.Go(func() error {
			if !s.callerCanWrite(r.Context(), p, rc) {
				return nil
			}
			all, err := s.Suggester.Suggest(r.Context(), rc.Name)
			if err != nil {
				s.log().WarnContext(r.Context(), "routine suggestions unavailable", "repository", rc.Name, "error", err)
				return nil
			}
			for _, g := range all { // a look is hours old: the binding and the "not now" are read now
				at := stateOf(states, rc.Name, g.Routine).SuggestionDismissedAt
				if !rc.HasRoutine(g.Routine) && (at == nil || s.Now().Sub(*at) >= suggestionQuiet) {
					found[i] = append(found[i], g)
				}
			}
			return nil
		})
	}
	_ = wg.Wait()
	out := slices.Concat(found...)
	slices.SortStableFunc(out, func(a, b upkeep.Suggestion) int { return cmp.Compare(b.Count, a.Count) })
	if out == nil {
		out = []upkeep.Suggestion{}
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, http.StatusOK, map[string][]upkeep.Suggestion{"suggestions": out})
}

func stateOf(states map[string]map[string]upkeep.RoutineState, repository, routine string) upkeep.RoutineState {
	for repo, routines := range states {
		if strings.EqualFold(repo, repository) {
			return routines[routine]
		}
	}
	return upkeep.RoutineState{}
}

// dismissSuggestion serves POST /v1/routines/{owner}/{name}/{routine}/suggestion/dismiss.
func (s *Server) dismissSuggestion(w http.ResponseWriter, r *http.Request) {
	_, rc, login, ok := s.routineRepoWriterGate(w, r)
	if !ok {
		return
	}
	name := r.PathValue("routine")
	if _, served := s.Cfg.Current().ServedRoutines[name]; !served {
		refuse(w, http.StatusNotFound, "not_found")
		return
	}
	var in struct{}
	if !decodeOptionalRoutineJSON(w, r, &in) {
		return
	}
	if s.RoutineState == nil {
		refuse(w, http.StatusServiceUnavailable, "routines_unavailable")
		return
	}
	if err := s.RoutineState.DismissSuggestion(r.Context(), rc.Name, name, "github:"+strings.ToLower(login)); err != nil {
		s.log().ErrorContext(r.Context(), "routine suggestion dismiss failed", "repository", rc.Name, "routine", name, "error", err)
		refuse(w, http.StatusServiceUnavailable, "routine_state_unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, http.StatusOK, map[string]string{"repository": rc.Name, "routine": name})
}
