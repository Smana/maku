# Routine Suggestions Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The Routines page tells a maintainer about one routine that would have work today, with the evidence.

**Architecture:** The factory runs a routine's own free check when a maintainer opens the page, and keeps the answer six hours in memory. The API filters by write access, bindings and "not now". The broker forwards. The page shows one line.

**Tech Stack:** Go, Postgres with Atlas migrations, TypeScript without a framework, vitest, esbuild.

**Spec:** [2026-12-28-routine-suggestions-design.md](../specs/2026-12-28-routine-suggestions-design.md)

**How to read the diffs:** they were applied and tested in a throwaway copy of `39bb67ef` (#1191 on 28 December, 22:31), in this order. Save one to a file and use `git apply`, or type it. If the branch has moved, keep the intent and adjust the lines.

## Global Constraints

- One heavy command at a time: `task check`, Go suites, image builds. Always under the memory cap shown.
- Never run a command with `HOME=...` or `env -i`.
- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Links out of the app go through `outLink` (`web/src/links.ts`); `web/test/one-form.test.ts` checks it.
- Commit messages and pull request text are in English, with no co-author line.
- Logs, metrics and errors never hold a person, an answer, or a request's own text.
- **Nothing written by an outsider leaves the factory:** counts, numbers, and names from its own configuration only.
- At least 2 findings; a look kept 6 hours, 10 minutes after a failure, 20 seconds at most; "Not now" lasts 90 days.
- `internal/factory/api` never imports `internal/factory/intake`: shared types live in `internal/factory/upkeep`.


## Before you start

**Already built,** in #1200. [Plan B of 29 December](2026-12-29-repository-suggestions-plan.md) replays it on `main`; this plan stays as its record.

Build this after the [stage 1 fixes](2026-12-28-recommendations-fixes-plan.md) are merged: the broker part uses their switch, and the page their style. One branch from `main`, one pull request: `feat: suggest a routine that would have work`.

## Task 1: What a routine would find

**Files:**
- Modify: `internal/factory/config/routines.go`
- Modify: `internal/factory/intake/schedule.go`
- Create: `internal/factory/intake/suggest.go`
- Create: `internal/factory/upkeep/suggestion.go`
- Test: `internal/factory/intake/suggest_test.go`

**Interfaces:**
- Consumes: `Scheduler.conns`, `gapCandidates`, `kbResources`, `detectorRuns`, `evaluateRuns`
- Produces: `upkeep.Suggestion{Repository, Routine, Description, ProbeKind, Count, Refs}`, `(*intake.Suggester).Suggest(ctx, repository) ([]upkeep.Suggestion, error)`, `(*config.Repository).HasRoutine(name) bool`

- [ ] **Step 1: Write the failing tests**

````diff
--- /dev/null
+++ b/internal/factory/intake/suggest_test.go
@@ -0,0 +1,131 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package intake
+
+import (
+	"errors"
+	"slices"
+	"testing"
+	"time"
+
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/forge/forgetest"
+)
+
+func suggester(t *testing.T, f *forgetest.Fake, now *time.Time, bindings ...config.RoutineBinding) *Suggester {
+	t.Helper()
+	cfg := baseRoutineCfg(config.ResolvedRoutine{Name: "unrelated"})
+	cfg.Repositories[0].Routines = bindings
+	cfg.ServedRoutines = map[string]config.ServedRoutine{
+		"renovate-red": {Spec: config.RoutineSpec{Description: "Fix red Renovate pull requests.", Probe: config.ProbeSpec{Kind: config.ProbeRenovateRed}}},
+		"doc-drift":    {Spec: config.RoutineSpec{Probe: config.ProbeSpec{Kind: config.ProbeNone}}},
+	}
+	s, _, _ := newRoutineScheduler(t, f, cfg, *now)
+	s.Now = func() time.Time { return *now }
+	return &Suggester{Scheduler: s}
+}
+
+func redRenovate(f *forgetest.Fake, now time.Time, numbers ...int) {
+	var open []forge.PRSummary
+	for _, n := range numbers {
+		open = append(open, forge.PRSummary{Number: n, Author: "renovate[bot]", Created: now.Add(-48 * time.Hour)})
+		f.SetChecks(n, forge.Checks{Runs: []forge.Check{{Name: "test", State: "FAILURE"}}})
+	}
+	f.SetOpenPRs(open...)
+}
+
+func TestARoutineWithWorkIsSuggested(t *testing.T) {
+	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
+	f := forgetest.NewFake()
+	redRenovate(f, now, 12, 15)
+	got, err := suggester(t, f, &now).Suggest(t.Context(), "acme/app")
+	if err != nil || len(got) != 1 || got[0].Routine != "renovate-red" || got[0].Count != 2 || !slices.Equal(got[0].Refs, []int{12, 15}) {
+		t.Fatalf("got %+v, %v", got, err)
+	}
+}
+
+func TestWhatIsNotSuggested(t *testing.T) {
+	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
+	for name, tc := range map[string]struct {
+		red  []int
+		bind []config.RoutineBinding
+		not  func(*Scheduler)
+	}{
+		"one finding":            {red: []int{12}},
+		"a bound routine":        {red: []int{12, 15}, bind: []config.RoutineBinding{{Name: "renovate-red", Mode: config.RoutineModePropose}}},
+		"a disabled routine":     {red: []int{12, 15}, bind: []config.RoutineBinding{{Name: "renovate-red", Mode: config.RoutineModeDisabled}}},
+		"another factory's repo": {red: []int{12, 15}, not: func(s *Scheduler) { s.Owned = func(string) bool { return false } }},
+	} {
+		t.Run(name, func(t *testing.T) {
+			f := forgetest.NewFake()
+			redRenovate(f, now, tc.red...)
+			g := suggester(t, f, &now, tc.bind...)
+			if tc.not != nil {
+				tc.not(g.Scheduler)
+			}
+			if got, err := g.Suggest(t.Context(), "acme/app"); err != nil || len(got) != 0 {
+				t.Fatalf("got %+v, %v", got, err)
+			}
+		})
+	}
+}
+
+func TestALookIsKeptAndAFailureIsRetriedSooner(t *testing.T) {
+	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
+	f := forgetest.NewFake()
+	redRenovate(f, now, 12, 15)
+	f.SetChecksError(12, errors.New("boom"))
+	g := suggester(t, f, &now)
+	if _, err := g.Suggest(t.Context(), "acme/app"); err == nil {
+		t.Fatal("a failed look must say so")
+	}
+	f.SetChecksError(12, nil)
+	now = now.Add(suggestRetry)
+	if got, err := g.Suggest(t.Context(), "ACME/app"); err != nil || len(got) != 1 {
+		t.Fatalf("after the retry: %+v, %v", got, err)
+	}
+	f.SetChecks(12, forge.Checks{})
+	f.SetChecks(15, forge.Checks{})
+	now = now.Add(suggestTTL - time.Second)
+	if got, _ := g.Suggest(t.Context(), "acme/app"); len(got) != 1 {
+		t.Fatalf("looked again before the look was old: %+v", got)
+	}
+	now = now.Add(time.Second)
+	if got, _ := g.Suggest(t.Context(), "acme/app"); len(got) != 0 {
+		t.Fatalf("an old look was kept: %+v", got)
+	}
+}
+
+func TestTheOtherChecksSuggestToo(t *testing.T) {
+	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
+	gaps := gapForge()
+	gaps.SetIssue(forge.Issue{Number: 210, Title: "knowledge-gap: flux-system/other", Author: "runlore[bot]", State: "OPEN", CreatedAt: now})
+	links := forgetest.NewFake()
+	found := []byte(`[{"file":"docs/a.md","line":1,"url":"https://example.com/gone","status":"404","archive":"https://web.archive.org/web/2026/https://example.com/gone"},
+		{"file":"docs/a.md","line":2,"url":"https://example.com/lost","status":"404","archive":"https://web.archive.org/web/2026/https://example.com/lost"}]`)
+	links.SetRuns([]forge.WorkflowRun{{ID: 2, Event: "schedule", Branch: "main", Conclusion: "success"},
+		{ID: 1, Event: "schedule", Branch: "main", Conclusion: "success"}}, map[int64][]byte{1: found, 2: found})
+	links.SetMainFiles(map[string]string{"docs/a.md": "[a](https://example.com/gone)\n[b](https://example.com/lost)"})
+	for name, tc := range map[string]struct {
+		forge *forgetest.Fake
+		spec  config.RoutineSpec
+		refs  []int
+	}{
+		"gap issues without an entry": {gaps, config.RoutineSpec{Probe: config.ProbeSpec{Kind: config.ProbeIssues}, ProbeAuthor: "runlore[bot]", ProbeTitlePrefix: "knowledge-gap: "}, []int{194, 201}},
+		"links dead in two runs":      {links, config.RoutineSpec{Probe: config.ProbeSpec{Kind: config.ProbeDeadLinks}}, nil},
+	} {
+		t.Run(name, func(t *testing.T) {
+			g := suggester(t, tc.forge, &now)
+			cfg := g.Scheduler.Cfg.(*config.Config)
+			cfg.ServedRoutines = map[string]config.ServedRoutine{"it": {Spec: tc.spec}}
+			class := linksClass()
+			class.Shadow = true
+			cfg.Repositories[0].Classes = map[string]config.Class{"dead-links": class}
+			got, err := g.Suggest(t.Context(), "acme/app")
+			if err != nil || len(got) != 1 || got[0].Count != 2 || !slices.Equal(got[0].Refs, tc.refs) {
+				t.Fatalf("got %+v, %v", got, err)
+			}
+		})
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- env GOMAXPROCS=4 GOFLAGS=-p=2 go test -count=1 ./internal/factory/intake
```

Expected: FAIL. It does not compile: `undefined: Suggester`.

- [ ] **Step 3: Make them pass**

````diff
--- a/internal/factory/config/routines.go
+++ b/internal/factory/config/routines.go
@@ -389,6 +389,15 @@ func ResolveRoutine(name string, rt RoutineSpec, b RoutineBinding, rc *Repositor
 	return res, "", nil
 }
 
+// HasRoutine reports whether the repository binds name in any mode. A disabled binding counts: someone
+// said no.
+func (r *Repository) HasRoutine(name string) bool {
+	if _, ok := r.ResolvedRoutines[name]; ok {
+		return true
+	}
+	return slices.ContainsFunc(r.Routines, func(b RoutineBinding) bool { return b.Name == name })
+}
+
 // ValidateRoutineSpec validates a standalone Routine object by checking its own shape and running
 // resolveRoutine with synthetic placeholders for parameters supplied by bindings.
 func ValidateRoutineSpec(name string, rt RoutineSpec, c *Config) []string {
--- a/internal/factory/intake/schedule.go
+++ b/internal/factory/intake/schedule.go
@@ -404,23 +404,30 @@ func (s *Scheduler) renovateRed(ctx context.Context, rc *config.Repository, auth
 	return s.renovateRedFindings(ctx, gh, merger, author)
 }
 
-func (s *Scheduler) renovateRedFindings(ctx context.Context, gh ScheduleForge, merger ScheduleMerger, author string) (bool, string, error) {
+// redPR is an open pull request of a dependency bot with a failed check, and that check's name.
+type redPR struct {
+	number int
+	check  string
+}
+
+// renovateRedPRs are author's pull requests open for a day with a failed check, five at most.
+func (s *Scheduler) renovateRedPRs(ctx context.Context, gh ScheduleForge, merger ScheduleMerger, author string) ([]redPR, error) {
 	prs, err := gh.OpenPullRequests(ctx)
 	if err != nil {
-		return false, "", err
+		return nil, err
 	}
-	var red []string
+	var red []redPR
 	for _, p := range prs {
 		if p.Author != author || s.Now().Sub(p.Created) < 24*time.Hour {
 			continue
 		}
 		c, err := merger.PullRequestChecks(ctx, p.Number)
 		if err != nil {
-			return false, "", err
+			return nil, err
 		}
 		for _, x := range c.Runs {
 			if x.State == "FAILURE" {
-				red = append(red, fmt.Sprintf("#%d (%s)", p.Number, x.Name))
+				red = append(red, redPR{p.Number, x.Name})
 				break
 			}
 		}
@@ -428,9 +435,18 @@ func (s *Scheduler) renovateRedFindings(ctx context.Context, gh ScheduleForge, m
 			break
 		}
 	}
-	if len(red) == 0 {
-		return false, "", nil
+	return red, nil
+}
+
+func (s *Scheduler) renovateRedFindings(ctx context.Context, gh ScheduleForge, merger ScheduleMerger, author string) (bool, string, error) {
+	red, err := s.renovateRedPRs(ctx, gh, merger, author)
+	if err != nil || len(red) == 0 {
+		return false, "", err
+	}
+	named := make([]string, len(red))
+	for i, p := range red {
+		named[i] = fmt.Sprintf("#%d (%s)", p.number, p.check)
 	}
-	return true, "Red Renovate PRs: " + strings.Join(red, ", ") +
+	return true, "Red Renovate PRs: " + strings.Join(named, ", ") +
 		". Open one agent PR with the bump and the fix; never push to renovate/**.", nil
 }
--- /dev/null
+++ b/internal/factory/intake/suggest.go
@@ -0,0 +1,172 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package intake
+
+import (
+	"cmp"
+	"context"
+	"errors"
+	"maps"
+	"slices"
+	"strings"
+	"sync"
+	"time"
+
+	"golang.org/x/sync/singleflight"
+
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/forge"
+	"github.com/Smana/maku/internal/factory/upkeep"
+)
+
+const (
+	suggestMin     = 2                // findings below which a routine is not worth suggesting
+	suggestRefs    = 5                // pull requests or issues a suggestion names
+	suggestTTL     = 6 * time.Hour    // how long one look at a repository is kept
+	suggestRetry   = 10 * time.Minute // how long a failed look is
+	suggestTimeout = 20 * time.Second // one look at one repository
+)
+
+// Suggester finds the served routines that would have work on a repository that has not bound them. It
+// looks when asked, never on a timer, reads GitHub only, and starts nothing.
+type Suggester struct {
+	Scheduler *Scheduler
+
+	flight singleflight.Group
+	mu     sync.Mutex
+	kept   map[string]suggestLook
+}
+
+type suggestLook struct {
+	found []upkeep.Suggestion
+	err   error
+	until time.Time
+}
+
+// Suggest is what repository could turn on, from a look at most suggestTTL old.
+func (g *Suggester) Suggest(ctx context.Context, repository string) ([]upkeep.Suggestion, error) {
+	key := strings.ToLower(repository)
+	g.mu.Lock()
+	look, ok := g.kept[key]
+	g.mu.Unlock()
+	if ok && g.Scheduler.Now().Before(look.until) {
+		return look.found, look.err
+	}
+	v, err, _ := g.flight.Do(key, func() (any, error) {
+		// One caller leaving must not cost the others their answer.
+		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), suggestTimeout)
+		defer cancel()
+		found, err := g.look(ctx, repository)
+		keep := suggestTTL
+		if err != nil {
+			keep = suggestRetry
+		}
+		g.mu.Lock()
+		if g.kept == nil {
+			g.kept = map[string]suggestLook{}
+		}
+		g.kept[key] = suggestLook{found, err, g.Scheduler.Now().Add(keep)}
+		g.mu.Unlock()
+		return found, err
+	})
+	found, _ := v.([]upkeep.Suggestion)
+	return found, err
+}
+
+func (g *Suggester) look(ctx context.Context, repository string) ([]upkeep.Suggestion, error) {
+	s := g.Scheduler
+	cfg := s.Cfg.Current()
+	rc := cfg.RepositoryFor(repository)
+	if rc == nil || s.Stopped(ctx) || !s.Owned(rc.Name) {
+		return nil, nil
+	}
+	var out []upkeep.Suggestion
+	for _, name := range slices.Sorted(maps.Keys(cfg.ServedRoutines)) {
+		if rc.HasRoutine(name) {
+			continue
+		}
+		spec := cfg.ServedRoutines[name].Spec
+		n, refs, err := s.wouldFind(ctx, rc, spec)
+		if err != nil {
+			return nil, err
+		}
+		if n >= suggestMin {
+			out = append(out, upkeep.Suggestion{Repository: rc.Name, Routine: name, Description: spec.Description,
+				ProbeKind: spec.Probe.Kind, Count: n, Refs: refs[:min(len(refs), suggestRefs)]})
+		}
+	}
+	return out, nil
+}
+
+// wouldFind counts what spec's own probe would work on rc now. A probe that proves nothing before it runs
+// (none) or that needs a workflow the repository must name first (actions-findings) counts nothing.
+func (s *Scheduler) wouldFind(ctx context.Context, rc *config.Repository, spec config.RoutineSpec) (int, []int, error) {
+	gh, merger, err := s.conns(rc)
+	if err != nil || gh == nil {
+		return 0, nil, err
+	}
+	var refs []int
+	switch spec.Probe.Kind {
+	case config.ProbeRenovateRed:
+		if merger == nil {
+			return 0, nil, nil
+		}
+		red, err := s.renovateRedPRs(ctx, gh, merger, cmp.Or(spec.ProbeAuthor, "renovate[bot]"))
+		if err != nil {
+			return 0, nil, noMerger(err)
+		}
+		for _, p := range red {
+			refs = append(refs, p.number)
+		}
+	case config.ProbeIssues:
+		ir, ok := gh.(issuesProbeForge)
+		if !ok {
+			return 0, nil, nil
+		}
+		issues, err := ir.OpenIssuesBy(ctx, spec.ProbeAuthor)
+		if err != nil && !errors.Is(err, forge.ErrIssuesTruncated) {
+			return 0, nil, err
+		}
+		cands := gapCandidates(issues, spec.ProbeAuthor, spec.ProbeTitlePrefix, nil)
+		if len(cands) < suggestMin {
+			return 0, nil, nil
+		}
+		covered, err := kbResources(ctx, gh, ir)
+		if err != nil {
+			return 0, nil, err
+		}
+		for _, c := range cands {
+			if !covered[c.resource] {
+				refs = append(refs, c.issue.Number)
+			}
+		}
+	case config.ProbeDeadLinks:
+		if merger == nil {
+			return 0, nil, nil
+		}
+		for _, name := range slices.Sorted(maps.Keys(rc.Classes)) {
+			cl := rc.Classes[name]
+			if (!cl.Live && !cl.Shadow) || cl.Oracle == nil || cl.Oracle.Probe != config.ProbeDeadLinks {
+				continue
+			}
+			two, err := detectorRuns(ctx, merger, rc, cl)
+			if err != nil || two == nil {
+				return 0, nil, noMerger(err)
+			}
+			links, err := evaluateRuns(ctx, merger, two, cl, s.log())
+			if errors.Is(err, ErrFindingsRefused) {
+				return 0, nil, nil
+			}
+			return len(links), nil, err
+		}
+	}
+	return len(refs), refs, nil
+}
+
+// noMerger drops the error of a repository with no merger App: there is nothing to read with.
+func noMerger(err error) error {
+	if errors.Is(err, forge.ErrNoMerger) {
+		return nil
+	}
+	return err
+}
--- /dev/null
+++ b/internal/factory/upkeep/suggestion.go
@@ -0,0 +1,15 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package upkeep
+
+// Suggestion is a routine a repository has not bound and that would find work there now. It holds
+// numbers and names the factory chose, never text from GitHub.
+type Suggestion struct {
+	Repository  string `json:"repository"`
+	Routine     string `json:"routine"`
+	Description string `json:"description,omitempty"`
+	ProbeKind   string `json:"probeKind"`
+	Count       int    `json:"count"`
+	// Refs are the pull requests or issues counted, five at most; none for dead links.
+	Refs []int `json:"refs,omitempty"`
+}
````

- [ ] **Step 4: See them pass**

Run the command of step 2 again. Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/config/routines.go internal/factory/intake/schedule.go internal/factory/intake/suggest.go internal/factory/upkeep/suggestion.go internal/factory/intake/suggest_test.go
git commit -m "feat(factory): find the routines that would have work"
```

## Task 2: The factory's two routes, and "Not now"

**Files:**
- Modify: `internal/app/factory.go`
- Modify: `internal/factory/api/routines.go`
- Modify: `internal/factory/api/server.go`
- Create: `internal/factory/api/suggestions.go`
- Modify: `internal/factory/upkeep/state.go`
- Test: `internal/factory/api/suggestions_test.go`

**Interfaces:**
- Consumes: `Suggester.Suggest` and `HasRoutine` from task 1; `routineReader`, `readableRepoList`, `callerCanWrite`, `routineRepoWriterGate`
- Produces: `GET /v1/routines/suggestions`, `POST /v1/routines/{owner}/{name}/{routine}/suggestion/dismiss`, `api.RoutineSuggester`, `(*upkeep.StateStore).DismissSuggestion(ctx, repo, routine, by) error`

- [ ] **Step 1: Write the failing tests**

````diff
--- /dev/null
+++ b/internal/factory/api/suggestions_test.go
@@ -0,0 +1,57 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package api
+
+import (
+	"context"
+	"net/http"
+	"strings"
+	"testing"
+	"time"
+
+	"github.com/Smana/maku/internal/factory/upkeep"
+)
+
+type fakeSuggester map[string][]upkeep.Suggestion
+
+func (f fakeSuggester) Suggest(_ context.Context, repository string) ([]upkeep.Suggestion, error) {
+	return f[repository], nil
+}
+
+func TestRoutineSuggestions(t *testing.T) {
+	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
+	s, _, _, _ := routineWriteTestServer(t, true, now)
+	s.Now = func() time.Time { return now }
+	s.Suggester = fakeSuggester{
+		coordPrimary: {{Repository: coordPrimary, Routine: "doc-drift", ProbeKind: "renovate-red", Count: 3, Refs: []int{1, 2, 3}}},
+		coordOther:   {{Repository: coordOther, Routine: "doc-drift", ProbeKind: "renovate-red", Count: 9}},
+	}
+	h := s.Handler()
+	list := func(token string) string {
+		w := doRoutineReq(h, http.MethodGet, token, "/v1/routines/suggestions", "")
+		if w.Code != http.StatusOK {
+			t.Fatalf("%s: %d %s", token, w.Code, w.Body)
+		}
+		return w.Body.String()
+	}
+	if got := list("maint"); !strings.Contains(got, `"count":3`) || strings.Contains(got, coordOther) {
+		t.Fatalf("a maintainer sees their repositories only: %s", got)
+	}
+	if got := list("nowrite"); !strings.Contains(got, `"suggestions":[]`) {
+		t.Fatalf("someone who cannot write is offered a routine: %s", got)
+	}
+	path := "/v1/routines/" + coordPrimary + "/doc-drift/suggestion/dismiss"
+	if w := doRoutineReq(h, http.MethodPost, "nowrite", path, "{}"); w.Code != http.StatusForbidden {
+		t.Fatalf("dismissed without write access: %d", w.Code)
+	}
+	if w := doRoutineReq(h, http.MethodPost, "maint", path, "{}"); w.Code != http.StatusOK {
+		t.Fatalf("dismiss: %d %s", w.Code, w.Body)
+	}
+	if got := list("maint"); !strings.Contains(got, `"suggestions":[]`) {
+		t.Fatalf("shown after not now: %s", got)
+	}
+	now = now.Add(suggestionQuiet)
+	if got := list("maint"); !strings.Contains(got, `"count":3`) {
+		t.Fatalf("not back after 90 days: %s", got)
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- env GOMAXPROCS=4 GOFLAGS=-p=2 go test -count=1 ./internal/factory/api ./internal/factory/upkeep
```

Expected: FAIL. It does not compile: `s.Suggester undefined`.

- [ ] **Step 3: Make them pass**

````diff
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -1044,6 +1044,7 @@ func runFactory(ctx context.Context, log *slog.Logger, getenv func(string) strin
 	apiSrv.RoutineState = routineState
 	apiSrv.RoutineBindings = routineBindings
 	apiSrv.RoutineTrigger = routineTrigger{s: sched}
+	apiSrv.Suggester = &intake.Suggester{Scheduler: sched}
 	apiSrv.RunLoreRoutines = sched // R14: RunLore's findings through POST /v1/tasks fire on: runlore routines too
 	apiSrv.ConfigKick = src.Kick
 	apiSrv.PolicyFile = fenced.File
--- a/internal/factory/api/routines.go
+++ b/internal/factory/api/routines.go
@@ -40,6 +40,7 @@ type RoutineStateStore interface {
 	Get(ctx context.Context, repo, routine string) (upkeep.RoutineState, error)
 	List(ctx context.Context) (map[string]map[string]upkeep.RoutineState, error)
 	SetPaused(ctx context.Context, repo, routine string, paused bool, reason, by string) error
+	DismissSuggestion(ctx context.Context, repo, routine, by string) error
 }
 
 // RoutineBindingsStore persists opt-in UI routine bindings in agent-factory-routine-bindings.
--- a/internal/factory/api/server.go
+++ b/internal/factory/api/server.go
@@ -189,6 +189,8 @@ type Server struct {
 	RoutineBindings RoutineBindingsStore
 	// RoutineTrigger starts manual upkeep routine tasks via the scheduler without an import cycle.
 	RoutineTrigger RoutineTrigger
+	// Suggester finds routines a repository could turn on; nil serves no suggestion route (404).
+	Suggester RoutineSuggester
 	// RunLoreRoutines routes an internal principal's finding to the repository's matching
 	// on: runlore routine before the default investigation (D15, R14); nil routes none.
 	RunLoreRoutines RunLoreRoutines
@@ -313,6 +315,8 @@ func (s *Server) Handler() http.Handler {
 	mux.HandleFunc("GET /v1/routines", s.listRoutines)
 	mux.HandleFunc("GET /v1/routines/catalog", s.routineCatalog)
 	mux.HandleFunc("GET /v1/routines/digest", s.routineDigest)
+	mux.HandleFunc("GET /v1/routines/suggestions", s.routineSuggestions)
+	mux.HandleFunc("POST /v1/routines/{owner}/{name}/{routine}/suggestion/dismiss", s.dismissSuggestion)
 	mux.HandleFunc("POST /v1/routines/{owner}/{name}/preview", s.previewRoutine)
 	mux.HandleFunc("GET /v1/routines/{owner}/{name}/{routine}", s.getRoutine)
 	mux.HandleFunc("POST /v1/routines/{owner}/{name}/{routine}/runs", s.runRoutine)
--- /dev/null
+++ b/internal/factory/api/suggestions.go
@@ -0,0 +1,113 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package api
+
+import (
+	"cmp"
+	"context"
+	"net/http"
+	"slices"
+	"strings"
+	"time"
+
+	"golang.org/x/sync/errgroup"
+
+	"github.com/Smana/maku/internal/factory/upkeep"
+)
+
+// suggestionQuiet is how long a "not now" lasts, for everyone on the repository.
+const suggestionQuiet = 90 * 24 * time.Hour
+
+// RoutineSuggester finds the unbound routines that would have work on a repository.
+type RoutineSuggester interface {
+	Suggest(ctx context.Context, repository string) ([]upkeep.Suggestion, error)
+}
+
+// routineSuggestions serves GET /v1/routines/suggestions: only for repositories the caller can set a routine
+// up on, the most work first. A repository that cannot be read is left out: a suggestion is a bonus.
+func (s *Server) routineSuggestions(w http.ResponseWriter, r *http.Request) {
+	cfg := s.Cfg.Current()
+	p, ok := s.routineReader(w, r)
+	if !ok {
+		return
+	}
+	if s.Suggester == nil || s.RoutineState == nil {
+		refuse(w, http.StatusNotFound, "not_found")
+		return
+	}
+	states, err := s.RoutineState.List(r.Context())
+	if err != nil {
+		s.log().WarnContext(r.Context(), "routine state list failed", "error", err)
+		refuse(w, http.StatusServiceUnavailable, "routine_state_unavailable")
+		return
+	}
+	repos := s.readableRepoList(r.Context(), cfg, p)
+	found := make([][]upkeep.Suggestion, len(repos))
+	var wg errgroup.Group
+	wg.SetLimit(repoCheckLimit)
+	for i := range repos {
+		rc := &repos[i]
+		wg.Go(func() error {
+			if !s.callerCanWrite(r.Context(), p, rc) {
+				return nil
+			}
+			all, err := s.Suggester.Suggest(r.Context(), rc.Name)
+			if err != nil {
+				s.log().WarnContext(r.Context(), "routine suggestions unavailable", "repository", rc.Name, "error", err)
+				return nil
+			}
+			for _, g := range all { // a look is hours old: the binding and the "not now" are read now
+				at := stateOf(states, rc.Name, g.Routine).SuggestionDismissedAt
+				if !rc.HasRoutine(g.Routine) && (at == nil || s.Now().Sub(*at) >= suggestionQuiet) {
+					found[i] = append(found[i], g)
+				}
+			}
+			return nil
+		})
+	}
+	_ = wg.Wait()
+	out := slices.Concat(found...)
+	slices.SortStableFunc(out, func(a, b upkeep.Suggestion) int { return cmp.Compare(b.Count, a.Count) })
+	if out == nil {
+		out = []upkeep.Suggestion{}
+	}
+	w.Header().Set("Cache-Control", "no-store")
+	reply(w, http.StatusOK, map[string][]upkeep.Suggestion{"suggestions": out})
+}
+
+func stateOf(states map[string]map[string]upkeep.RoutineState, repository, routine string) upkeep.RoutineState {
+	for repo, routines := range states {
+		if strings.EqualFold(repo, repository) {
+			return routines[routine]
+		}
+	}
+	return upkeep.RoutineState{}
+}
+
+// dismissSuggestion serves POST /v1/routines/{owner}/{name}/{routine}/suggestion/dismiss.
+func (s *Server) dismissSuggestion(w http.ResponseWriter, r *http.Request) {
+	_, rc, login, ok := s.routineRepoWriterGate(w, r)
+	if !ok {
+		return
+	}
+	name := r.PathValue("routine")
+	if _, served := s.Cfg.Current().ServedRoutines[name]; !served {
+		refuse(w, http.StatusNotFound, "not_found")
+		return
+	}
+	var in struct{}
+	if !decodeOptionalRoutineJSON(w, r, &in) {
+		return
+	}
+	if s.RoutineState == nil {
+		refuse(w, http.StatusServiceUnavailable, "routines_unavailable")
+		return
+	}
+	if err := s.RoutineState.DismissSuggestion(r.Context(), rc.Name, name, "github:"+strings.ToLower(login)); err != nil {
+		s.log().ErrorContext(r.Context(), "routine suggestion dismiss failed", "repository", rc.Name, "routine", name, "error", err)
+		refuse(w, http.StatusServiceUnavailable, "routine_state_unavailable")
+		return
+	}
+	w.Header().Set("Cache-Control", "no-store")
+	reply(w, http.StatusOK, map[string]string{"repository": rc.Name, "routine": name})
+}
--- a/internal/factory/upkeep/state.go
+++ b/internal/factory/upkeep/state.go
@@ -80,39 +80,47 @@ type RoutineState struct {
 	LastEventTrigger *EventTriggerRecord    `json:"lastEventTrigger,omitempty"`
 	DefaultBranchRed *DefaultBranchRedState `json:"defaultBranchRed,omitempty"`
 
+	// A person's "not now" to a suggested routine (Suggestion).
+	SuggestionDismissedAt *time.Time `json:"suggestionDismissedAt,omitempty"`
+	SuggestionDismissedBy string     `json:"suggestionDismissedBy,omitempty"`
+
 	extra map[string]json.RawMessage
 }
 
 type routineStateAlias struct {
-	Paused           bool                   `json:"paused,omitempty"`
-	PausedReason     string                 `json:"pausedReason,omitempty"`
-	PausedBy         string                 `json:"pausedBy,omitempty"`
-	PausedAt         *time.Time             `json:"pausedAt,omitempty"`
-	Skips            []SkipRecord           `json:"skips,omitempty"`
-	BreakerState     string                 `json:"breakerState,omitempty"`
-	BreakerReason    string                 `json:"breakerReason,omitempty"`
-	TrippedPromptSHA string                 `json:"trippedPromptSHA,omitempty"`
-	TrippedAt        *time.Time             `json:"trippedAt,omitempty"`
-	BreakerResetAt   *time.Time             `json:"breakerResetAt,omitempty"`
-	BreakerHistory   []BreakerEntry         `json:"breakerHistory,omitempty"`
-	LastEventTrigger *EventTriggerRecord    `json:"lastEventTrigger,omitempty"`
-	DefaultBranchRed *DefaultBranchRedState `json:"defaultBranchRed,omitempty"`
+	Paused                bool                   `json:"paused,omitempty"`
+	PausedReason          string                 `json:"pausedReason,omitempty"`
+	PausedBy              string                 `json:"pausedBy,omitempty"`
+	PausedAt              *time.Time             `json:"pausedAt,omitempty"`
+	Skips                 []SkipRecord           `json:"skips,omitempty"`
+	BreakerState          string                 `json:"breakerState,omitempty"`
+	BreakerReason         string                 `json:"breakerReason,omitempty"`
+	TrippedPromptSHA      string                 `json:"trippedPromptSHA,omitempty"`
+	TrippedAt             *time.Time             `json:"trippedAt,omitempty"`
+	BreakerResetAt        *time.Time             `json:"breakerResetAt,omitempty"`
+	BreakerHistory        []BreakerEntry         `json:"breakerHistory,omitempty"`
+	LastEventTrigger      *EventTriggerRecord    `json:"lastEventTrigger,omitempty"`
+	DefaultBranchRed      *DefaultBranchRedState `json:"defaultBranchRed,omitempty"`
+	SuggestionDismissedAt *time.Time             `json:"suggestionDismissedAt,omitempty"`
+	SuggestionDismissedBy string                 `json:"suggestionDismissedBy,omitempty"`
 }
 
 var knownRoutineStateKeys = map[string]bool{
-	"paused":           true,
-	"pausedReason":     true,
-	"pausedBy":         true,
-	"pausedAt":         true,
-	"skips":            true,
-	"breakerState":     true,
-	"breakerReason":    true,
-	"trippedPromptSHA": true,
-	"trippedAt":        true,
-	"breakerResetAt":   true,
-	"breakerHistory":   true,
-	"lastEventTrigger": true,
-	"defaultBranchRed": true,
+	"paused":                true,
+	"pausedReason":          true,
+	"pausedBy":              true,
+	"pausedAt":              true,
+	"skips":                 true,
+	"breakerState":          true,
+	"breakerReason":         true,
+	"trippedPromptSHA":      true,
+	"trippedAt":             true,
+	"breakerResetAt":        true,
+	"breakerHistory":        true,
+	"lastEventTrigger":      true,
+	"defaultBranchRed":      true,
+	"suggestionDismissedAt": true,
+	"suggestionDismissedBy": true,
 }
 
 // UnmarshalJSON decodes RoutineState while retaining unknown future JSON fields.
@@ -129,19 +137,21 @@ func (s *RoutineState) UnmarshalJSON(data []byte) error {
 		delete(raw, k)
 	}
 	*s = RoutineState{
-		Paused:           alias.Paused,
-		PausedReason:     alias.PausedReason,
-		PausedBy:         alias.PausedBy,
-		PausedAt:         alias.PausedAt,
-		Skips:            alias.Skips,
-		BreakerState:     alias.BreakerState,
-		BreakerReason:    alias.BreakerReason,
-		TrippedPromptSHA: alias.TrippedPromptSHA,
-		TrippedAt:        alias.TrippedAt,
-		BreakerResetAt:   alias.BreakerResetAt,
-		BreakerHistory:   alias.BreakerHistory,
-		LastEventTrigger: alias.LastEventTrigger,
-		DefaultBranchRed: alias.DefaultBranchRed,
+		Paused:                alias.Paused,
+		PausedReason:          alias.PausedReason,
+		PausedBy:              alias.PausedBy,
+		PausedAt:              alias.PausedAt,
+		Skips:                 alias.Skips,
+		BreakerState:          alias.BreakerState,
+		BreakerReason:         alias.BreakerReason,
+		TrippedPromptSHA:      alias.TrippedPromptSHA,
+		TrippedAt:             alias.TrippedAt,
+		BreakerResetAt:        alias.BreakerResetAt,
+		BreakerHistory:        alias.BreakerHistory,
+		LastEventTrigger:      alias.LastEventTrigger,
+		DefaultBranchRed:      alias.DefaultBranchRed,
+		SuggestionDismissedAt: alias.SuggestionDismissedAt,
+		SuggestionDismissedBy: alias.SuggestionDismissedBy,
 	}
 	if len(raw) > 0 {
 		s.extra = raw
@@ -152,19 +162,21 @@ func (s *RoutineState) UnmarshalJSON(data []byte) error {
 // MarshalJSON encodes RoutineState while preserving any unknown future JSON fields.
 func (s RoutineState) MarshalJSON() ([]byte, error) {
 	alias := routineStateAlias{
-		Paused:           s.Paused,
-		PausedReason:     s.PausedReason,
-		PausedBy:         s.PausedBy,
-		PausedAt:         s.PausedAt,
-		Skips:            s.Skips,
-		BreakerState:     s.BreakerState,
-		BreakerReason:    s.BreakerReason,
-		TrippedPromptSHA: s.TrippedPromptSHA,
-		TrippedAt:        s.TrippedAt,
-		BreakerResetAt:   s.BreakerResetAt,
-		BreakerHistory:   s.BreakerHistory,
-		LastEventTrigger: s.LastEventTrigger,
-		DefaultBranchRed: s.DefaultBranchRed,
+		Paused:                s.Paused,
+		PausedReason:          s.PausedReason,
+		PausedBy:              s.PausedBy,
+		PausedAt:              s.PausedAt,
+		Skips:                 s.Skips,
+		BreakerState:          s.BreakerState,
+		BreakerReason:         s.BreakerReason,
+		TrippedPromptSHA:      s.TrippedPromptSHA,
+		TrippedAt:             s.TrippedAt,
+		BreakerResetAt:        s.BreakerResetAt,
+		BreakerHistory:        s.BreakerHistory,
+		LastEventTrigger:      s.LastEventTrigger,
+		DefaultBranchRed:      s.DefaultBranchRed,
+		SuggestionDismissedAt: s.SuggestionDismissedAt,
+		SuggestionDismissedBy: s.SuggestionDismissedBy,
 	}
 	if len(s.extra) == 0 {
 		return json.Marshal(alias)
@@ -201,6 +213,10 @@ func (s RoutineState) clone() RoutineState {
 		t := *s.BreakerResetAt
 		out.BreakerResetAt = &t
 	}
+	if s.SuggestionDismissedAt != nil {
+		t := *s.SuggestionDismissedAt
+		out.SuggestionDismissedAt = &t
+	}
 	if s.LastEventTrigger != nil {
 		cp := *s.LastEventTrigger
 		out.LastEventTrigger = &cp
@@ -363,6 +379,14 @@ func (s *StateStore) SetPaused(ctx context.Context, repo, routine string, paused
 	})
 }
 
+// DismissSuggestion records that by does not want routine suggested on repo for now.
+func (s *StateStore) DismissSuggestion(ctx context.Context, repo, routine, by string) error {
+	return s.mutate(ctx, repo, routine, func(st *RoutineState, now time.Time) bool {
+		st.SuggestionDismissedAt, st.SuggestionDismissedBy = &now, by
+		return true
+	})
+}
+
 // RecordSkip persists a bounded skip diagnostic entry deduplicated by slotKey, performing zero
 // API writes when the same (slotKey, reason) is already recorded.
 func (s *StateStore) RecordSkip(ctx context.Context, repo, routine, slotKey, reason string, at time.Time) error {
````

- [ ] **Step 4: See them pass**

Run the command of step 2 again. Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/app/factory.go internal/factory/api/routines.go internal/factory/api/server.go internal/factory/api/suggestions.go internal/factory/upkeep/state.go internal/factory/api/suggestions_test.go
git commit -m "feat(factory): serve routine suggestions to who can act on them"
```

## Task 3: One counter

**Files:**
- Modify: `internal/factory/api/server.go`
- Modify: `internal/factory/api/suggestions.go`
- Modify: `internal/factory/fmetrics/fmetrics.go`
- Test: `internal/factory/api/suggestions_test.go`

**Interfaces:**
- Consumes: the two handlers of task 2
- Produces: `(*fmetrics.Set).RoutineSuggestion(ctx, kind, result string)`, served as `maku_factory_routine_suggestions_total{kind, result}`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/factory/api/suggestions_test.go
+++ b/internal/factory/api/suggestions_test.go
@@ -5,10 +5,12 @@ package api
 import (
 	"context"
 	"net/http"
+	"slices"
 	"strings"
 	"testing"
 	"time"
 
+	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/factory/upkeep"
 )
 
@@ -55,3 +57,36 @@ func TestRoutineSuggestions(t *testing.T) {
 		t.Fatalf("not back after 90 days: %s", got)
 	}
 }
+
+func TestEachSuggestionIsCountedOnce(t *testing.T) {
+	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
+	s, _, _, _ := routineWriteTestServer(t, true, now)
+	s.Now = func() time.Time { return now }
+	const red, gaps = "doc-drift", "dead-code"
+	s.Suggester = fakeSuggester{coordPrimary: {
+		{Repository: coordPrimary, Routine: red, ProbeKind: "renovate-red", Count: 3},
+	}}
+	scrape := scraped(t, s)
+	h := s.Handler()
+	for range 2 {
+		doRoutineReq(h, http.MethodGet, "maint", "/v1/routines/suggestions", "")
+	}
+	for range 2 {
+		doRoutineReq(h, http.MethodPost, "maint", "/v1/routines/"+coordPrimary+"/"+red+"/suggestion/dismiss", "{}")
+	}
+	s.suggested.offer(upkeep.Suggestion{Repository: coordPrimary, Routine: gaps, ProbeKind: "issues"})
+	repos := s.Cfg.(*config.Config).Repositories
+	i := slices.IndexFunc(repos, func(r config.Repository) bool { return r.Name == coordPrimary })
+	repos[i].Routines = append(repos[i].Routines, config.RoutineBinding{Name: gaps})
+	doRoutineReq(h, http.MethodGet, "maint", "/v1/routines/suggestions", "")
+	body := scrape()
+	for _, want := range []string{
+		`maku_factory_routine_suggestions_total{kind="renovate-red",result="offered"} 1`,
+		`maku_factory_routine_suggestions_total{kind="renovate-red",result="put_off"} 1`,
+		`maku_factory_routine_suggestions_total{kind="issues",result="set_up"} 1`,
+	} {
+		if !strings.Contains(body, want+"\n") {
+			t.Errorf("missing %s", want)
+		}
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- env GOMAXPROCS=4 GOFLAGS=-p=2 go test -count=1 ./internal/factory/api ./internal/factory/fmetrics
```

Expected: FAIL. It does not compile: `s.suggested undefined`.

- [ ] **Step 3: Make them pass**

````diff
--- a/internal/factory/api/server.go
+++ b/internal/factory/api/server.go
@@ -191,6 +191,7 @@ type Server struct {
 	RoutineTrigger RoutineTrigger
 	// Suggester finds routines a repository could turn on; nil serves no suggestion route (404).
 	Suggester RoutineSuggester
+	suggested suggested
 	// RunLoreRoutines routes an internal principal's finding to the repository's matching
 	// on: runlore routine before the default investigation (D15, R14); nil routes none.
 	RunLoreRoutines RunLoreRoutines
--- a/internal/factory/api/suggestions.go
+++ b/internal/factory/api/suggestions.go
@@ -8,6 +8,7 @@ import (
 	"net/http"
 	"slices"
 	"strings"
+	"sync"
 	"time"
 
 	"golang.org/x/sync/errgroup"
@@ -23,6 +24,41 @@ type RoutineSuggester interface {
 	Suggest(ctx context.Context, repository string) ([]upkeep.Suggestion, error)
 }
 
+// suggested remembers what this replica offered, so that each suggestion counts once and its end is known.
+type suggested struct {
+	mu   sync.Mutex
+	kind map[[2]string]string // repository and routine, to the kind of check
+}
+
+// offer reports whether g was not on offer yet.
+func (o *suggested) offer(g upkeep.Suggestion) bool {
+	o.mu.Lock()
+	defer o.mu.Unlock()
+	k := [2]string{g.Repository, g.Routine}
+	if _, on := o.kind[k]; on {
+		return false
+	}
+	if o.kind == nil {
+		o.kind = map[[2]string]string{}
+	}
+	o.kind[k] = g.ProbeKind
+	return true
+}
+
+// end takes repository's offers that done accepts off, and returns their kinds of check.
+func (o *suggested) end(repository string, done func(routine string) bool) []string {
+	o.mu.Lock()
+	defer o.mu.Unlock()
+	var kinds []string
+	for k, kind := range o.kind {
+		if k[0] == repository && done(k[1]) {
+			kinds = append(kinds, kind)
+			delete(o.kind, k)
+		}
+	}
+	return kinds
+}
+
 // routineSuggestions serves GET /v1/routines/suggestions: only for repositories the caller can set a routine
 // up on, the most work first. A repository that cannot be read is left out: a suggestion is a bonus.
 func (s *Server) routineSuggestions(w http.ResponseWriter, r *http.Request) {
@@ -51,6 +87,9 @@ func (s *Server) routineSuggestions(w http.ResponseWriter, r *http.Request) {
 			if !s.callerCanWrite(r.Context(), p, rc) {
 				return nil
 			}
+			for _, kind := range s.suggested.end(rc.Name, rc.HasRoutine) {
+				s.Metrics.RoutineSuggestion(r.Context(), kind, "set_up")
+			}
 			all, err := s.Suggester.Suggest(r.Context(), rc.Name)
 			if err != nil {
 				s.log().WarnContext(r.Context(), "routine suggestions unavailable", "repository", rc.Name, "error", err)
@@ -60,6 +99,9 @@ func (s *Server) routineSuggestions(w http.ResponseWriter, r *http.Request) {
 				at := stateOf(states, rc.Name, g.Routine).SuggestionDismissedAt
 				if !rc.HasRoutine(g.Routine) && (at == nil || s.Now().Sub(*at) >= suggestionQuiet) {
 					found[i] = append(found[i], g)
+					if s.suggested.offer(g) {
+						s.Metrics.RoutineSuggestion(r.Context(), g.ProbeKind, "offered")
+					}
 				}
 			}
 			return nil
@@ -108,6 +150,9 @@ func (s *Server) dismissSuggestion(w http.ResponseWriter, r *http.Request) {
 		refuse(w, http.StatusServiceUnavailable, "routine_state_unavailable")
 		return
 	}
+	for _, kind := range s.suggested.end(rc.Name, func(routine string) bool { return routine == name }) {
+		s.Metrics.RoutineSuggestion(r.Context(), kind, "put_off")
+	}
 	w.Header().Set("Cache-Control", "no-store")
 	reply(w, http.StatusOK, map[string]string{"repository": rc.Name, "routine": name})
 }
--- a/internal/factory/fmetrics/fmetrics.go
+++ b/internal/factory/fmetrics/fmetrics.go
@@ -85,6 +85,11 @@ const maxRoutinesPerRepo = 16
 
 var routineRE = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,38}[a-z0-9])?$`)
 
+// routineSuggestionKinds are the checks that can suggest a routine (config.Probe…).
+func routineSuggestionKinds() []string {
+	return []string{"renovate-red", "issues", "dead-links"}
+}
+
 func routineSkipReasons() []string {
 	return []string{
 		"kill_switch", "not_owned", "disabled", "paused_manual", "breaker_paused",
@@ -338,6 +343,7 @@ type Set struct {
 	rolesClaimRefused  metric.Int64Counter
 	routineRuns        metric.Int64Counter
 	routineSkips       metric.Int64Counter
+	routineSuggested   metric.Int64Counter
 	routinePromptReads metric.Int64Counter
 	unservedReplies    metric.Int64Counter
 	configChecks       metric.Int64Counter
@@ -829,6 +835,9 @@ func New(meter metric.Meter, tasks client.Reader, ns string, leader func() bool)
 	s.routineSkips, err = meter.Int64Counter("agent_factory_routine_skips_total",
 		metric.WithDescription("Skipped upkeep routine ticks, by repository, routine and reason."))
 	check(err)
+	s.routineSuggested, err = meter.Int64Counter("agent_factory_routine_suggestions_total",
+		metric.WithDescription("Upkeep routines suggested to a repository's maintainers, by kind of check and result: offered, set_up or put_off."))
+	check(err)
 	s.routinePromptReads, err = meter.Int64Counter("agent_factory_routine_prompt_reads_total",
 		metric.WithDescription("Repo-owned routine prompt and Agent Skill reads, by repository, routine and outcome."))
 	check(err)
@@ -2219,6 +2228,17 @@ func (s *Set) RoutineSkip(ctx context.Context, repository, routine, reason strin
 	))
 }
 
+// RoutineSuggestion records what became of a suggested routine, by its kind of check. Nil-safe.
+func (s *Set) RoutineSuggestion(ctx context.Context, kind, result string) {
+	if s == nil {
+		return
+	}
+	s.routineSuggested.Add(ctx, 1, metric.WithAttributes(
+		attribute.String("kind", oneOf(kind, routineSuggestionKinds())),
+		attribute.String("result", oneOf(result, []string{"offered", "set_up", "put_off"})),
+	))
+}
+
 // RoutinePromptRead records a repo-owned routine prompt and optional Agent Skill load outcome,
 // bounded by repository, configured routine name and closed outcome. Nil-safe.
 func (s *Set) RoutinePromptRead(ctx context.Context, repository, routine, outcome string) {
````

Update the metrics page:

````diff
--- a/website/content/docs/reference/metrics.md
+++ b/website/content/docs/reference/metrics.md
@@ -272,6 +272,7 @@ went. `maku stages` reads the same records from the `Task` objects.
 | `maku_factory_routine_runs_total` | counter | `repository`, `routine`, `outcome`, `trigger` | Ended routine tasks, by what fired them (`cron`, `manual`, `default_branch_red`, `runlore`) |
 | `maku_factory_routine_usd_total` | counter | `repository`, `routine`, `outcome` | USD the ended routine tasks spent |
 | `maku_factory_routine_skips_total` | counter | `repository`, `routine`, `reason` | Ticks and triggers that filed nothing, by closed reason |
+| `maku_factory_routine_suggestions_total` | counter | `kind`, `result` | Routines suggested to maintainers, by kind of check: `offered`, `set_up` or `put_off`. Each replica counts its own, so read shares |
 | `maku_factory_routine_merge_rate` | gauge | `repository`, `routine` | Rolling merge rate, 0 to 1, the yield breaker reads |
 | `maku_factory_routine_paused` | gauge | `repository`, `routine` | 1 while the routine is paused, by hand or by its breaker |
 | `maku_factory_routine_prompt_reads_total` | counter | `repository`, `routine`, `outcome` | Reads of a repository's own routine prompt and skill |
````

- [ ] **Step 4: See them pass**

Run the command of step 2 again. Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/api/server.go internal/factory/api/suggestions.go internal/factory/fmetrics/fmetrics.go internal/factory/api/suggestions_test.go website/content/docs/reference/metrics.md
git commit -m "feat(factory): count routine suggestions"
```

## Task 4: The broker's two routes

**Files:**
- Modify: `internal/humanapi/routines.go`
- Modify: `internal/runrequest/routines.go`
- Test: `internal/humanapi/routine_suggestions_test.go`

**Interfaces:**
- Consumes: the two factory routes from task 2
- Produces: `GET /api/routines/suggestions`, `POST /api/routines/{owner}/{name}/{routine}/suggestion/dismiss`; both 404 when recommendations are off

- [ ] **Step 1: Write the failing tests**

````diff
--- /dev/null
+++ b/internal/humanapi/routine_suggestions_test.go
@@ -0,0 +1,45 @@
+// SPDX-License-Identifier: Apache-2.0
+
+package humanapi
+
+import (
+	"context"
+	"encoding/json"
+	"net/http"
+	"slices"
+	"strings"
+	"testing"
+
+	"github.com/Smana/maku/internal/fanout"
+)
+
+func (f *fakeRoutinesGateway) RoutineSuggestions(_ context.Context, token string) (json.RawMessage, error) {
+	f.tokens = append(f.tokens, token)
+	return json.RawMessage(`{"suggestions":[{"routine":"renovate-red","count":3}]}`), f.err
+}
+
+func (f *fakeRoutinesGateway) DismissRoutineSuggestion(_ context.Context, token, owner, name, routine string) (json.RawMessage, error) {
+	f.tokens = append(f.tokens, token)
+	f.targets = append(f.targets, owner+"/"+name+"/"+routine)
+	return json.RawMessage(`{}`), f.err
+}
+
+func TestRoutineSuggestionsFollowTheRecommendationsSwitch(t *testing.T) {
+	gw := &fakeRoutinesGateway{}
+	on := setup(t, func(s *Server, h *fanout.Hub, v *hubView) { routinesOn(gw)(s, h, v); s.Advice = newFakeAdvice() })
+	if code, body := sendJSON(t, on, http.MethodGet, "/api/routines/suggestions", header("maint"), ""); code != http.StatusOK || !strings.Contains(body, `"count":3`) {
+		t.Fatalf("on: %d %s", code, body)
+	}
+	dismiss := "/api/routines/Smana/maku/renovate-red/suggestion/dismiss"
+	if code, _ := sendJSON(t, on, http.MethodPost, dismiss, web("maint"), "{}"); code != http.StatusOK || !slices.Contains(gw.targets, "Smana/maku/renovate-red") {
+		t.Fatalf("dismiss: %d %v", code, gw.targets)
+	}
+	noOrigin := header("maint", "Content-Type", "application/json")
+	if code, _ := sendJSON(t, on, http.MethodPost, dismiss, noOrigin, "{}"); code != http.StatusForbidden {
+		t.Fatalf("a dismiss with no origin: %d", code)
+	}
+	off := setup(t, routinesOn(gw))
+	if code, _ := sendJSON(t, off, http.MethodGet, "/api/routines/suggestions", header("maint"), ""); code != http.StatusNotFound {
+		t.Fatalf("off: %d, want 404", code)
+	}
+}
````

- [ ] **Step 2: See them fail**

```bash
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- env GOMAXPROCS=4 GOFLAGS=-p=2 go test -count=1 ./internal/humanapi ./internal/runrequest
```

Expected: FAIL. `TestRoutineSuggestionsFollowTheRecommendationsSwitch`: the routes do not exist yet.

- [ ] **Step 3: Make them pass**

````diff
--- a/internal/humanapi/routines.go
+++ b/internal/humanapi/routines.go
@@ -25,6 +25,8 @@ import (
 type RoutinesGateway interface {
 	ListRoutines(ctx context.Context, accessToken, repo string) (json.RawMessage, error)
 	CatalogRoutines(ctx context.Context, accessToken string) (json.RawMessage, error)
+	RoutineSuggestions(ctx context.Context, accessToken string) (json.RawMessage, error)
+	DismissRoutineSuggestion(ctx context.Context, accessToken, owner, name, routine string) (json.RawMessage, error)
 	RoutineDigest(ctx context.Context, accessToken string, repos []string, window string) (json.RawMessage, error)
 	GetRoutine(ctx context.Context, accessToken, owner, name, routine string) (json.RawMessage, error)
 	PreviewRoutine(ctx context.Context, accessToken, owner, name string, body json.RawMessage) (json.RawMessage, error)
@@ -44,6 +46,8 @@ func (s *Server) routineRoutes(mux *http.ServeMux, index http.Handler) {
 	mux.HandleFunc("GET /api/routines", s.listRoutines)
 	mux.HandleFunc("GET /api/routines/catalog", s.catalogRoutines)
 	mux.HandleFunc("GET /api/routines/digest", s.routineDigest)
+	mux.HandleFunc("GET /api/routines/suggestions", s.routineSuggestions)
+	mux.HandleFunc("POST /api/routines/{owner}/{name}/{routine}/suggestion/dismiss", s.dismissRoutineSuggestion)
 	mux.HandleFunc("POST /api/routines/{owner}/{name}/preview", s.previewRoutine)
 	mux.HandleFunc("GET /api/routines/{owner}/{name}/{routine}", s.getRoutine)
 	mux.HandleFunc("POST /api/routines/{owner}/{name}/{routine}/runs", s.runRoutine)
@@ -189,6 +193,38 @@ func validDigestWindow(window string) bool {
 	return err == nil && n >= 1 && n <= 30 && strconv.Itoa(n)+"d" == window
 }
 
+// routineSuggestions serves GET /api/routines/suggestions; not found when the install has
+// recommendations off.
+func (s *Server) routineSuggestions(w http.ResponseWriter, r *http.Request) {
+	p, ok := s.policyCaller(w, r)
+	if !ok {
+		return
+	}
+	if s.Routines == nil || s.Advice == nil {
+		refuseJSON(w, http.StatusNotFound, "routines_unavailable")
+		return
+	}
+	raw, err := s.Routines.RoutineSuggestions(r.Context(), p.AccessToken)
+	writeRoutineAnswer(w, http.StatusOK, raw, err)
+}
+
+func (s *Server) dismissRoutineSuggestion(w http.ResponseWriter, r *http.Request) {
+	p, ok := s.routineWriter(w, r)
+	if !ok {
+		return
+	}
+	if s.Routines == nil || s.Advice == nil {
+		refuseJSON(w, http.StatusNotFound, "routines_unavailable")
+		return
+	}
+	owner, name, routine, ok := routinePathParams(w, r)
+	if !ok {
+		return
+	}
+	raw, err := s.Routines.DismissRoutineSuggestion(r.Context(), p.AccessToken, owner, name, routine)
+	writeRoutineAnswer(w, http.StatusOK, raw, err)
+}
+
 func (s *Server) routineDigest(w http.ResponseWriter, r *http.Request) {
 	p, ok := s.sponsoredPrincipal(r)
 	if ok {
--- a/internal/runrequest/routines.go
+++ b/internal/runrequest/routines.go
@@ -163,6 +163,22 @@ func (f Factory) CatalogRoutines(ctx context.Context, accessToken string) (json.
 	return raw, err
 }
 
+// RoutineSuggestions forwards GET /v1/routines/suggestions with the caller's token.
+func (f Factory) RoutineSuggestions(ctx context.Context, accessToken string) (json.RawMessage, error) {
+	_, raw, err := f.callRoutines(ctx, http.MethodGet, accessToken, "/v1/routines/suggestions", "", nil)
+	return raw, err
+}
+
+// DismissRoutineSuggestion forwards POST /v1/routines/{owner}/{name}/{routine}/suggestion/dismiss.
+func (f Factory) DismissRoutineSuggestion(ctx context.Context, accessToken, owner, name, routine string) (json.RawMessage, error) {
+	if !validRoutineTarget(owner, name, routine) {
+		return nil, fmt.Errorf("runrequest: invalid routine target")
+	}
+	path := "/v1/routines/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/" + url.PathEscape(routine) + "/suggestion/dismiss"
+	_, raw, err := f.callRoutines(ctx, http.MethodPost, accessToken, path, "", json.RawMessage("{}"))
+	return raw, err
+}
+
 // PreviewRoutine forwards POST /v1/routines/{owner}/{name}/preview with the caller's token.
 func (f Factory) PreviewRoutine(ctx context.Context, accessToken, owner, name string, body json.RawMessage) (json.RawMessage, error) {
 	if accessToken == "" {
````

- [ ] **Step 4: See them pass**

Run the command of step 2 again. Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/humanapi/routines.go internal/runrequest/routines.go internal/humanapi/routine_suggestions_test.go
git commit -m "feat(broker): forward routine suggestions"
```

## Task 5: The line on the Routines page

**Files:**
- Modify: `web/src/app.css`
- Create: `web/src/routine-suggest.ts`
- Modify: `web/src/routines.ts`
- Test: `web/test/routine-suggest.test.ts`

**Interfaces:**
- Consumes: `GET /api/routines/suggestions` from task 4
- Produces: `mountRoutineSuggestion(get): HTMLElement`

- [ ] **Step 1: Write the failing tests**

````diff
--- /dev/null
+++ b/web/test/routine-suggest.test.ts
@@ -0,0 +1,46 @@
+// SPDX-License-Identifier: Apache-2.0
+// @vitest-environment jsdom
+import { expect, test } from "vitest";
+import { mountRoutineSuggestion } from "../src/routine-suggest";
+
+const settle = () => new Promise((r) => setTimeout(r));
+const red = { repository: "acme/web", routine: "renovate-red", probeKind: "renovate-red", count: 3, refs: [12, 15] };
+const gaps = { repository: "acme/kb", routine: "kb-gaps", probeKind: "issues", count: 2, refs: [4] };
+async function page(suggestions: object[], write = 200, read = 200) {
+  const sent: string[] = [];
+  const root = mountRoutineSuggestion((async (url: string, init?: RequestInit) => {
+    if (init?.method === "POST") { sent.push(String(url)); return new Response("{}", { status: write }); }
+    return new Response(JSON.stringify({ suggestions }), { status: read });
+  }) as typeof fetch);
+  document.body.replaceChildren(root);
+  await settle();
+  return { root, sent, notNow: async () => { root.querySelector<HTMLButtonElement>("[data-act=suggestion-dismiss]")!.click(); await settle(); } };
+}
+
+test("it shows one routine, the work it would find, and where to set it up", async () => {
+  const { root } = await page([red, gaps]);
+  expect(root.textContent).toContain("3 Renovate pull requests have failed checks for more than a day.");
+  expect(root.textContent).not.toContain("acme/kb");
+  expect([...root.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual([
+    "https://github.com/acme/web/pull/12", "https://github.com/acme/web/pull/15", "/routines/acme/web/renovate-red/edit?from=catalog"]);
+});
+
+test("not now brings the next one, then nothing", async () => {
+  const { root, sent, notNow } = await page([red, gaps]);
+  await notNow();
+  expect(sent).toEqual(["/api/routines/acme/web/renovate-red/suggestion/dismiss"]);
+  expect(root.textContent).toContain("acme/kb");
+  await notNow();
+  expect(root.hidden).toBe(true);
+});
+
+test("a failed not now keeps the line and says so", async () => {
+  const { root, notNow } = await page([red], 503);
+  await notNow();
+  expect(root.textContent).toContain("That was not saved. Try again.");
+  expect(root.hidden).toBe(false);
+});
+
+test("nothing to suggest, an unknown probe or no answer shows nothing", async () => {
+  for (const { root } of [await page([]), await page([{ ...red, probeKind: "later" }]), await page([red], 200, 404)]) expect(root.hidden).toBe(true);
+});
````

- [ ] **Step 2: See them fail**

```bash
cd web && npx vitest run test/routine-suggest.test.ts test/routines.test.ts
```

Expected: FAIL. `routine-suggest` cannot be found.

- [ ] **Step 3: Make them pass**

````diff
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -2836,3 +2836,10 @@ button.secondary:hover { color: var(--foreground); }
 .bottom-more .bell > button[data-act="bell"] { justify-content: flex-start; gap: 12px; padding: 0 12px; border: 0; background: transparent; font-size: var(--text-body); }
 .bottom-more .bell-name { display: inline; }
 .bottom-more .bell-panel { padding: var(--space-2) 0 0; border: 0; border-radius: 0; }
+/* A routine worth setting up: one line above the list. */
+.routine-suggestion { padding: var(--space-3) var(--space-4); margin-bottom: var(--space-4); border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card); }
+.routine-suggestion[hidden] { display: none; }
+.routine-suggestion:focus { outline: none; }
+.routine-suggestion p { margin: 0 0 var(--space-2); }
+.routine-suggestion-acts { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2) var(--space-3); }
+.routine-suggestion-acts > :is(a, button) { display: inline-flex; align-items: center; min-height: var(--hit); }
--- /dev/null
+++ b/web/src/routine-suggest.ts
@@ -0,0 +1,59 @@
+// SPDX-License-Identifier: Apache-2.0
+
+// One line on /routines: a routine this repository has not set up, and the work it would find now. One at a
+// time, the most work first. It is a bonus: when it cannot be read, it is not there.
+
+import { api } from "./api";
+import { button, el } from "./controls";
+import { outLink } from "./links";
+
+export interface RoutineSuggestion { repository: string; routine: string; probeKind: string; count: number; refs?: number[] }
+
+const FOUND: Record<string, (n: number) => string> = {
+  "renovate-red": (n) => `${n} Renovate pull requests have failed checks for more than a day.`,
+  issues: (n) => `${n} knowledge-gap issues have no entry yet.`,
+  "dead-links": (n) => `${n} dead links in the last two link checks.`,
+};
+
+export function mountRoutineSuggestion(get: typeof fetch = fetch): HTMLElement {
+  const root = el("aside", { className: "routine-suggestion", hidden: true, tabIndex: -1 });
+  root.setAttribute("aria-label", "Suggested routine");
+  let left: RoutineSuggestion[] = [];
+  const paint = () => {
+    const s = left[0];
+    root.hidden = !s;
+    if (!s) return root.replaceChildren();
+    const text = el("p");
+    text.append(el("strong", { textContent: `${s.repository}:` }), ` ${FOUND[s.probeKind](s.count)} `);
+    const kind = s.probeKind === "renovate-red" ? "pull" : "issues";
+    for (const n of s.refs ?? []) text.append(outLink(`#${n}`, `https://github.com/${s.repository}/${kind}/${n}`), " ");
+    text.append(`The ${s.routine} routine works on these.`);
+    const setUp = el("a", { className: "routine-suggestion-set-up", href: `/routines/${s.repository}/${s.routine}/edit?from=catalog`, textContent: "Set it up" });
+    const notNow = button("Not now", "suggestion-dismiss", () => void (async () => {
+      notNow.disabled = true;
+      try {
+        const r = await api(`/api/routines/${s.repository}/${s.routine}/suggestion/dismiss`, { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" }, get);
+        if (!r.ok) throw new Error();
+        left = left.slice(1);
+        paint();
+        if (!root.hidden) root.focus();
+      } catch {
+        notNow.disabled = false;
+        hint.textContent = "That was not saved. Try again.";
+      }
+    })());
+    const hint = el("span", { className: "hint", textContent: "Not now hides it for everyone on this repository for 90 days." });
+    hint.setAttribute("role", "status");
+    const acts = el("div", { className: "routine-suggestion-acts" });
+    acts.append(setUp, notNow, hint);
+    root.replaceChildren(text, acts);
+  };
+  void (async () => {
+    const r = await api("/api/routines/suggestions", {}, get);
+    if (!r.ok) return;
+    const body = (await r.json()) as { suggestions?: RoutineSuggestion[] };
+    left = (body.suggestions ?? []).filter((s) => FOUND[s.probeKind]);
+    paint();
+  })().catch(() => {});
+  return root;
+}
--- a/web/src/routines.ts
+++ b/web/src/routines.ts
@@ -1,5 +1,6 @@
 // SPDX-License-Identifier: Apache-2.0
 
+import { mountRoutineSuggestion } from "./routine-suggest";
 import { syncQuery } from "./query";
 import { api, SignInRequired } from "./api";
 import { emptyState, loadingSkeleton, renderFetchError } from "./states";
@@ -469,7 +470,7 @@ function noRoutine(app: HTMLElement, get: typeof fetch, theme?: ThemeController)
 async function mountOverview(app: HTMLElement, get: typeof fetch, theme?: ThemeController, search = ""): Promise<void> {
   const main = settingsFrame(app, "Routines", "/routines", theme, get);
   const body = el("div", undefined, "routines-body");
-  main.append(body);
+  main.append(mountRoutineSuggestion(get), body);
 
   const initParams = new URLSearchParams(search);
   let selectedRepo = initParams.get("repo") ?? "";
````

- [ ] **Step 4: See them pass**

Run the command of step 2 again. Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add web/src/app.css web/src/routine-suggest.ts web/src/routines.ts web/test/routine-suggest.test.ts
git commit -m "feat(web): suggest one routine that would have work"
```

## Task 6: Documentation, bundle and the full check

**Files:**
- Modify: `website/content/docs/use/automation/upkeep-routines.md`, `website/content/docs/reference/api.md`, `web/DESIGN.md`
- Regenerate: `internal/humanapi/ui/dist/`

- [ ] **Step 1: change the pages**

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -781,3 +781,6 @@ tips, cleared on open), and keeps the two switches at the bottom of its panel as
 A press that fails leaves the line in place and says so; a press that works moves the focus to the
 line. The question starts with its reason. In **More** the bell shows its name, and the menu scrolls
 when it is taller than the screen.
+
+A routine worth setting up is one line above the Routines list (`.routine-suggestion`), one at a
+time, for who can act on it.
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -570,6 +570,8 @@ Errors before a WebSocket upgrade are plain-text HTTP errors.
 | `POST /api/advice/tips` | `{"repository", "entry", "act", "room"?}` → `204`. `act` is `shown`, `kept`, `used` or `dismissed`; `room` materializes an unpersisted `stopped` tip on `kept`/`dismissed` |
 | `POST /api/advice/seen` | `204`. Marks the caller's open tips seen to clear the bell's unread dot without extending retention |
 | `PUT /api/advice/switches` | `{"ask", "start"}` → `204`. Saves the caller's two recommendation switches |
+| `GET /api/routines/suggestions` | `{"suggestions": [{"repository", "routine", "description"?, "probeKind", "count", "refs"?}]}`: routines the caller can set up that would find work now. Relayed to the factory; `404` when recommendations are disabled |
+| `POST /api/routines/{owner}/{name}/{routine}/suggestion/dismiss` | `{}` → `200 {"repository", "routine"}`. Hides that suggestion for everyone on the repository for 90 days. Needs write access |
 | `GET /v1/ws?room=<id>` | The live room, over WebSocket |
 | `POST /mcp` | The [MCP server](#post-mcp) a coding agent reaches, directly or through `maku mcp`, when `human.mcp.enabled`; else `404` |
 | `POST /api/chat/verify` | Edge-event signature verification (`transport: events` only) for non-write callbacks and non-write `block_actions` clicks, so the adapter never holds `signing-secret` ([`/api/chat/verify`](#post-apichatverify)) |
--- a/website/content/docs/use/automation/upkeep-routines.md
+++ b/website/content/docs/use/automation/upkeep-routines.md
@@ -147,6 +147,17 @@ routines:
 
 `maxModifiedLines: 90` ranks it stricter than the catalog's `docs` policy (100 lines), so it decides these pull requests. Nothing in a diff proves an entry is new rather than an edit: the maintainer's review and merge do, and `evidence: standard` asks for 20 agreed decisions before a promotion.
 
+## When Maku suggests a routine {#suggestions}
+
+The **Routines** page can show one line about a routine you have not set up: "3 Renovate pull requests
+have failed checks for more than a day." Maku ran that routine's own check, which reads GitHub and uses
+no model, and found at least two things to do. It covers failing Renovate pull requests, dead links and
+knowledge-gap issues.
+
+Only maintainers who can set the routine up see it. **Set it up** opens the editor and turns nothing on
+by itself. **Not now** hides it for everyone on that repository for 90 days.
+`human.recommendations.enabled: false` turns it off.
+
 ## Manage routines {#manage}
 
 <span id="managing-routines-in-the-web-ui"></span><span id="cli-prompts-and-slack"></span>
````

- [ ] **Step 2: check the text**

```bash
bash hack/docs.sh && bash hack/vocabulary.sh && bash hack/claims.sh
```

Expected: exit 0.

- [ ] **Step 3: build and check**

```bash
(cd web && npm run build)
systemd-run --user --scope --quiet -p MemoryMax=6G -p MemorySwapMax=0 -- task check
```

Expected: exit 0.

- [ ] **Step 4: try it on a real repository** with two red Renovate pull requests and no `renovate-red` binding. The line shows; **Set it up** opens the editor on `propose`; **Not now** hides it after a reload, for another maintainer too.

- [ ] **Step 5: commit**

```bash
git add website web/DESIGN.md internal/humanapi/ui/dist
git commit -m "docs: how Maku suggests a routine"
```

## Spec coverage

| Requirement | Task |
|---|---|
| RS1, RS6 | 1 |
| RS2, RS4, RS5 | 2 |
| RS3 | 5 |
| RS7 | 1 (`Suggestion` has no text from GitHub) |
| RS8 | 2, 5 |
| RS9 | 4 |
| RS10 | 3 |
