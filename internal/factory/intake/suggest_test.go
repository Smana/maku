// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
)

func suggester(t *testing.T, f *forgetest.Fake, now *time.Time, bindings ...config.RoutineBinding) *Suggester {
	t.Helper()
	cfg := baseRoutineCfg(config.ResolvedRoutine{Name: "unrelated"})
	cfg.Repositories[0].Routines = bindings
	cfg.ServedRoutines = map[string]config.ServedRoutine{
		"renovate-red": {Spec: config.RoutineSpec{Description: "Fix red Renovate pull requests.", Probe: config.ProbeSpec{Kind: config.ProbeRenovateRed}}},
		"doc-drift":    {Spec: config.RoutineSpec{Probe: config.ProbeSpec{Kind: config.ProbeNone}}},
	}
	s, _, _ := newRoutineScheduler(t, f, cfg, *now)
	s.Now = func() time.Time { return *now }
	return &Suggester{Scheduler: s}
}

func redRenovate(f *forgetest.Fake, now time.Time, numbers ...int) {
	var open []forge.PRSummary
	for _, n := range numbers {
		open = append(open, forge.PRSummary{Number: n, Author: "renovate[bot]", Created: now.Add(-48 * time.Hour)})
		f.SetChecks(n, forge.Checks{Runs: []forge.Check{{Name: "test", State: "FAILURE"}}})
	}
	f.SetOpenPRs(open...)
}

func TestARoutineWithWorkIsSuggested(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	f := forgetest.NewFake()
	redRenovate(f, now, 12, 15)
	got, err := suggester(t, f, &now).Suggest(t.Context(), "acme/app")
	if err != nil || len(got) != 1 || got[0].Routine != "renovate-red" || got[0].Count != 2 || !slices.Equal(got[0].Refs, []int{12, 15}) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestWhatIsNotSuggested(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		red  []int
		bind []config.RoutineBinding
		not  func(*Scheduler)
	}{
		"one finding":            {red: []int{12}},
		"a bound routine":        {red: []int{12, 15}, bind: []config.RoutineBinding{{Name: "renovate-red", Mode: config.RoutineModePropose}}},
		"a disabled routine":     {red: []int{12, 15}, bind: []config.RoutineBinding{{Name: "renovate-red", Mode: config.RoutineModeDisabled}}},
		"another factory's repo": {red: []int{12, 15}, not: func(s *Scheduler) { s.Owned = func(string) bool { return false } }},
	} {
		t.Run(name, func(t *testing.T) {
			f := forgetest.NewFake()
			redRenovate(f, now, tc.red...)
			g := suggester(t, f, &now, tc.bind...)
			if tc.not != nil {
				tc.not(g.Scheduler)
			}
			if got, err := g.Suggest(t.Context(), "acme/app"); err != nil || len(got) != 0 {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestALookIsKeptAndAFailureIsRetriedSooner(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	f := forgetest.NewFake()
	redRenovate(f, now, 12, 15)
	f.SetChecksError(12, errors.New("boom"))
	g := suggester(t, f, &now)
	if _, err := g.Suggest(t.Context(), "acme/app"); err == nil {
		t.Fatal("a failed look must say so")
	}
	f.SetChecksError(12, nil)
	now = now.Add(suggestRetry)
	if got, err := g.Suggest(t.Context(), "ACME/app"); err != nil || len(got) != 1 {
		t.Fatalf("after the retry: %+v, %v", got, err)
	}
	f.SetChecks(12, forge.Checks{})
	f.SetChecks(15, forge.Checks{})
	now = now.Add(suggestTTL - time.Second)
	if got, _ := g.Suggest(t.Context(), "acme/app"); len(got) != 1 {
		t.Fatalf("looked again before the look was old: %+v", got)
	}
	now = now.Add(time.Second)
	if got, _ := g.Suggest(t.Context(), "acme/app"); len(got) != 0 {
		t.Fatalf("an old look was kept: %+v", got)
	}
}

func TestTheOtherChecksSuggestToo(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	gaps := gapForge()
	gaps.SetIssue(forge.Issue{Number: 210, Title: "knowledge-gap: flux-system/other", Author: "runlore[bot]", State: "OPEN", CreatedAt: now})
	links := forgetest.NewFake()
	found := []byte(`[{"file":"docs/a.md","line":1,"url":"https://example.com/gone","status":"404","archive":"https://web.archive.org/web/2026/https://example.com/gone"},
		{"file":"docs/a.md","line":2,"url":"https://example.com/lost","status":"404","archive":"https://web.archive.org/web/2026/https://example.com/lost"}]`)
	links.SetRuns([]forge.WorkflowRun{{ID: 2, Event: "schedule", Branch: "main", Conclusion: "success"},
		{ID: 1, Event: "schedule", Branch: "main", Conclusion: "success"}}, map[int64][]byte{1: found, 2: found})
	links.SetMainFiles(map[string]string{"docs/a.md": "[a](https://example.com/gone)\n[b](https://example.com/lost)"})
	for name, tc := range map[string]struct {
		forge *forgetest.Fake
		spec  config.RoutineSpec
		refs  []int
	}{
		"gap issues without an entry": {gaps, config.RoutineSpec{Probe: config.ProbeSpec{Kind: config.ProbeIssues}, ProbeAuthor: "runlore[bot]", ProbeTitlePrefix: "knowledge-gap: "}, []int{194, 201}},
		"links dead in two runs":      {links, config.RoutineSpec{Probe: config.ProbeSpec{Kind: config.ProbeDeadLinks}}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			g := suggester(t, tc.forge, &now)
			cfg := g.Scheduler.Cfg.(*config.Config)
			cfg.ServedRoutines = map[string]config.ServedRoutine{"it": {Spec: tc.spec}}
			class := linksClass()
			class.Shadow = true
			cfg.Repositories[0].Classes = map[string]config.Class{"dead-links": class}
			got, err := g.Suggest(t.Context(), "acme/app")
			if err != nil || len(got) != 1 || got[0].Count != 2 || !slices.Equal(got[0].Refs, tc.refs) {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}
