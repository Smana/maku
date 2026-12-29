# Recommendations Repairs Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A press in the bell answers, the bell is personal again, and a repository's fix is sent once and followed to its end.

**Architecture:** The bell returns to its stage 1 version. The broker lists the fixes of one repository at a time and reads their state from GitHub, through the factory, when someone looks. Two counts replace the verdict. The model pass and the public skills link are deleted.

**Tech Stack:** Go, Postgres, TypeScript without a framework, vitest, esbuild.

**Spec:** [2026-12-29-recommendations-repairs-design.md](../specs/2026-12-29-recommendations-repairs-design.md)

**How to read the diffs:** they were applied and tested in this order in a throwaway copy, starting from `b88dc0b9` (`v0.67.0-rc.3`). Save one to a file and use `git apply`, or type it. If the branch has moved, keep the intent and adjust the lines.

## Global Constraints

- One heavy command at a time: `task check`, Go suites, image builds. Put them under a memory cap: `systemd-run --user --scope -q -p MemoryMax=6G env GOFLAGS=-p=4 GOMEMLIMIT=3GiB <command>`.
- Never run a command with `HOME=...` or `env -i`.
- Every new `.go` and `.ts` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Links out of the app go through `outLink` (`web/src/links.ts`).
- Commit messages and pull request text are in English, with no co-author line.
- Logs, metrics and errors never hold a person, an answer, or a request's own text.
- Store tests need Docker. Lint only through `task lint`.
- A problem repeats at 3 tasks in 30 days. A fix links the latest 20. A dismissal lasts 90 days. A merged fix is listed for 90 days.
- A count below 3 after a fix reads "fewer than 3". No text says that a fix worked.
- No migration: `advice_fixes` already has every column.

## Before you start

One branch from `main`, one pull request. **Do not cut a release between this plan and plan B:** the web shows no suggestion for the team in between.

## Task 1: A press inside a panel never closes it

The press handler redraws the panel, so the pressed button is no longer in it when the document's own listener runs. `composedPath()` is the path the press took, whatever has been redrawn since.

**Files:**
- Modify: `web/src/disclosure.ts`
- Test: `web/test/disclosure.test.ts`
- Rebuild: `internal/humanapi/ui/dist/`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/web/test/disclosure.test.ts
+++ b/web/test/disclosure.test.ts
@@ -40,6 +40,15 @@ describe("disclosure", () => {
     act(m);
     expect(m.panel.hidden).toBe(true);
   });
+  it("stays open when the press repaints the panel, though the button pressed is gone from it", () => {
+    const { btn, panel } = mount();
+    btn.click();
+    const act = document.createElement("button");
+    act.addEventListener("click", () => panel.replaceChildren("Done."));
+    panel.append(act);
+    act.click();
+    expect([panel.textContent, panel.hidden]).toEqual(["Done.", false]);
+  });
   it("slides an open panel back into the window", () => {
     const { btn, panel } = mount();
     vi.spyOn(panel, "getBoundingClientRect").mockReturnValue({ left: -144, right: 121 } as DOMRect);
````

- [ ] **Step 2: Run them, and see them fail**

```bash
(cd web && npx vitest run test/disclosure.test.ts && npx tsc --noEmit -p .)
```

Expected: 1 failed, "stays open when the press repaints the panel, though the button pressed is gone from it".

- [ ] **Step 3: Write the code**

````diff
--- a/web/src/disclosure.ts
+++ b/web/src/disclosure.ts
@@ -25,7 +25,9 @@ export function disclosure(btn: HTMLButtonElement, panel: HTMLElement): Disclosu
     const dx = inWindow(r.left, r.right, document.documentElement.clientWidth);
     if (dx) panel.style.translate = `${dx}px 0`;
   };
-  const away = (e: Event) => { if (!inside(e.target)) show(false); };
+  // The press's own path, not the page as it is now: a panel that repaints on a press has already
+  // removed the button pressed when this runs.
+  const away = (e: Event) => { if (!e.composedPath().some((n) => n === panel || n === btn)) show(false); };
   const show = (on: boolean) => {
     panel.hidden = !on;
     btn.setAttribute("aria-expanded", String(on));
````

- [ ] **Step 4: Rebuild the page**

```bash
(cd web && npm run build)
```

Commit `internal/humanapi/ui/dist/` with this task: `task ui:check` compares it.

- [ ] **Step 5: Run the tests again**

```bash
(cd web && npx vitest run test/disclosure.test.ts && npx tsc --noEmit -p .)
```

Expected: every test passes.

- [ ] **Step 6: Commit**

```bash
git add internal/humanapi web/src web/test
git commit -m "fix(web): a press inside a panel never closes it"
```

## Task 2: Remove the model pass

Nothing calls it. A configuration that still has `modelPass:` then fails at start, like any unknown key.

**Files:**
- Delete: `internal/advice/modelpass.go`
- Delete: `internal/advice/modelpass_test.go`
- Modify: `internal/config/config.go`
- Test: `internal/config/config_test.go`
- Modify: `website/content/docs/reference/config.md`
- Modify: `website/content/docs/use/recommendations.md`

- [ ] **Step 1: Remove what goes**

First check that nobody changed these files since the plan was written. The first command must print nothing; if it does print something, make the change by hand.

```bash
git diff --stat b88dc0b9 HEAD -- internal/config/config.go internal/config/config_test.go
```

```bash
git rm internal/advice/modelpass.go \
  internal/advice/modelpass_test.go
git restore --source=000325c1 -- internal/config/config.go \
  internal/config/config_test.go
```

- [ ] **Step 2: Take it out of the documentation**

````diff
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -516,7 +516,7 @@ fetch at start fails the rollout too; the `human` issuer does not: until it answ
 | `webhooks[]` | `{name, network, url, events, secretFile, repositories, generation?}`: subscribers to room events, signed as Standard Webhooks sign them (the Slack App is one). `network` is `cluster` or `internet`. A subscriber the broker disabled after repeated failures comes back when `generation` changes |
 | `install.unsafe[]` | The chart's unsafe settings (`unsafe_allow_runc`, `network_policy_none`, `shared_git_token`, `model_key_in_sandbox`, `db_single_replica`, `db_backups_off`): the web UI shows a banner on every page while the list is non-empty. The chart writes it |
 | `human.approvalMemory` | `true` serves saved approval grants (merge policy stage 5): [the page and its API]({{< relref "/docs/reference/api.md" >}}) to humans, and `POST /v1/grants/lookup`, `/v1/grants/{id}/use` and `/v1/grants/{id}/disable` on `:8443` to the factory alone. Off by default: every path is a `404` and the factory's lookups are refused. The factory consults grants only under `policyManagement.stage: manage` (the default) |
-| `human.recommendations` | `{enabled?, disabledEntries?, modelPass?}`: recommendations — the optional question after an ended task that went badly, its tips from the built-in catalogue, the line at the next start, the bell, the maintainer digest (`GET /api/advice/digest`), and the optional scheduled model pass. On unless `enabled: false`. `disabledEntries` lists built-in entry ids this install omits; unknown ids fail startup. `modelPass` (`{enabled?, schedule?, endpoint?, model?, apiKeyFile?, maxTokens?, minCorrections?}`) is `false` by default (zero impact when disabled); when `enabled: true`, it requires `human.recommendations.enabled`, an `http(s)` `endpoint`, `apiKeyFile` (read at use), a 5-field cron `schedule` (default `0 9 * * 1`), `model` in `tier-light`/`tier-standard` (default)/`tier-frontier`, `maxTokens` (`1`–`4096`, default `600`), and `minCorrections` (`>= 1`, default `3`). It reads only secret-redacted corrections authored by humans with write access and proposes one plain-text `AGENTS.md` rule (max 160 chars) for maintainer review |
+| `human.recommendations` | `{enabled?, disabledEntries?}`: recommendations — the optional question after an ended task that went badly, its tips from the built-in catalogue, the line at the next start, the bell and the maintainer digest (`GET /api/advice/digest`). On unless `enabled: false`. `disabledEntries` lists built-in entry ids this install omits; unknown ids fail startup. |
 | `human.skillRecommendations` | `{url, apiKeyFile, model?, dailyPasses?, internal?: {enabled, url, apiKeyFile}}`: enables **Find more** on the Repositories › Skills tab ([Run skills reference]({{< relref "/docs/reference/learning.md#run-skills" >}})). Absent, rule-based cards still show and `POST /api/skills/recommendations/find-more` returns `404 find_more_off`. `url` (absolute `http(s)://` gateway chat/completions base route) and `apiKeyFile` (client bearer, read at use) are required; `model` is one of `tier-light`, `tier-standard` (default) or `tier-frontier`; `dailyPasses` caps passes across all repositories per UTC day (`>= 0`, default `20`). `internal` configures the governed model route for non-public repositories: when `internal.enabled: true`, both `internal.url` and `internal.apiKeyFile` are required; without it, non-public repositories fail closed (`403 {outcome: "private"}`) before any model call |
 | `human.dashboards[]` | `{label, url}`: links the room page shows in its title strip, such as Grafana dashboards, e.g. `- {label: Room metrics, url: "https://grafana.example.com/d/agent-room/rooms?var-room={room}"}`. None by default, and the strip then shows no group. The page fills `{room}` (the room id), `{run}` (its current or last run), `{task}` (its Task, named as the room), `{created}` (when the room was created, in epoch milliseconds) and `{ended}` (when its log was sealed, in epoch milliseconds, or the literal `now` while it runs) with `encodeURIComponent`, and hides a link whose placeholder the room has no value for. `…&from={created}&to={ended}` opens a Grafana dashboard on the room's own lifetime. At most 8; `label` is 1 to 40 printable characters; `url` is an absolute `https://` URL with no userinfo, its placeholders only `{room}`, `{run}`, `{task}`, `{created}` and `{ended}` and only in the path, query or fragment. Any other `{…}`, an unmatched brace or an unknown key fails startup. Allowed in local mode too |
 | `factoryURL` | The factory's run API on the factory Service's `api` port: `https://agent-factory.agent-system.svc:8082` once the factory serves `api.tls`. The broker forwards each human's bearer token there, so an `http://` URL is refused at start unless `factoryInsecure` is `true`. The upgrade step is in [operations]({{< relref "/docs/operate/rooms.md#upgrades" >}}). It moves with the factory chart's port and its `api.listen`. Unset: `start_run` returns a manifest for the owner to apply |
--- a/website/content/docs/use/recommendations.md
+++ b/website/content/docs/use/recommendations.md
@@ -105,13 +105,3 @@ the bell groups three additional sections by repository (omitting any empty sect
   from `GET /api/advice/digest?repository=<owner/name>&days=7`. The digest reports aggregate counts
   only (answers by pain kind, tips offered/used, and fixes sent), skips quiet weeks with zero
   activity, and never names or lists any individual.
-
-## Optional scheduled model pass {#model-pass}
-
-Off by default (`human.recommendations.modelPass.enabled: false`). When enabled in the broker
-config (`schedule`, `endpoint`, `model`, `apiKeyFile`, `maxTokens`, `minCorrections` defaulting to
-`3`), a bounded pass reads only secret-redacted text authored by humans with write access (change
-requests, review comments, and run notes) — explicitly dropping agent transcripts, code diffs, and
-tool output — and proposes at most one plain-text rule (max 160 characters) with cited task
-references for `AGENTS.md`. Proposed rules always go through the standard maintainer approval and
-rules pull request flow and are never auto-merged.
````

- [ ] **Step 3: Check**

```bash
go vet ./... && go test -count=1 ./internal/advice ./internal/config && ! grep -rni modelpass internal website/content
```

Expected: every test passes.

- [ ] **Step 4: Commit**

```bash
git add internal/advice internal/config website/content
git commit -m "refactor(advice)!: remove the model pass that nothing called"
```

## Task 3: The bell shows the person's own tips only

The bell, its calls and its tests go back to their version of stage 1 (`36086649`). The route that served skills to the bell goes, and so does the public skills link.

**Files:**
- Delete: `internal/advice/publicskills.go`
- Delete: `internal/advice/publicskills_test.go`
- Modify: `internal/app/broker.go`
- Delete: `internal/humanapi/advice_skills.go`
- Delete: `internal/humanapi/advice_skills_test.go`
- Modify: `internal/humanapi/server.go`
- Modify: `internal/humanapi/skillrecs.go`
- Modify: `web/src/advice-api.ts`
- Modify: `web/src/app.css`
- Modify: `web/src/bell.ts`
- Test: `web/test/bell.test.ts`
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: nothing from an earlier task
- Produces: `fetchAdvice(get)` as the bell's only read

- [ ] **Step 1: Remove what goes**

First check that nobody changed these files since the plan was written. The first command must print nothing; if it does print something, make the change by hand.

```bash
git diff --stat b88dc0b9 HEAD -- web/src/bell.ts web/src/advice-api.ts web/test/bell.test.ts
```

```bash
git rm internal/advice/publicskills.go \
  internal/advice/publicskills_test.go \
  internal/humanapi/advice_skills.go \
  internal/humanapi/advice_skills_test.go
git restore --source=36086649 -- web/src/bell.ts \
  web/src/advice-api.ts \
  web/test/bell.test.ts
```

- [ ] **Step 2: Remove what is left of them**

````diff
--- a/internal/app/broker.go
+++ b/internal/app/broker.go
@@ -422,7 +422,6 @@ func serveBroker(ctx context.Context, log *slog.Logger, getenv func(string) stri
 	if cfg.FactoryURL != "" { // the default branch's skills and isolated cloud capabilities, read with each human's own token
 		factoryClient := runrequest.Factory{URL: cfg.FactoryURL, CAFile: cfg.FactoryCAFile}
 		humans.SkillCatalogue = factoryClient
-		humans.TrustedSkills = factoryClient
 		humans.Capabilities = factoryClient
 		humans.Rules = factoryClient
 		humans.AdviceFixes = factoryClient
--- a/internal/humanapi/server.go
+++ b/internal/humanapi/server.go
@@ -305,9 +305,6 @@ type Server struct {
 	// SkillCatalogue reads the default branch's run skills through the factory with the caller's
 	// token, or LocalSkills' (D33); nil (no factoryURL) turns the Skills tab off.
 	SkillCatalogue SkillCatalogue
-	// TrustedSkills reads resolved skills from the factory's configured skills.trustedSources
-	// (recommendations R14); nil omits trusted-source import candidates in /api/advice/skills.
-	TrustedSkills TrustedSkillCatalogue
 	// LocalSkills is set under human.mode local (D33): the local human carries no token to forward,
 	// so the catalogue is read with the broker's own system token. Nil, every read is the human's.
 	LocalSkills *LocalSkillReads
@@ -433,7 +430,6 @@ func (s *Server) Routes() http.Handler {
 		mux.HandleFunc("POST /api/rooms/{id}/advice", s.roomAdviceRoute)
 		mux.HandleFunc("GET /api/advice", s.adviceList)
 		mux.HandleFunc("GET /api/advice/digest", s.adviceDigest)
-		mux.HandleFunc("GET /api/advice/skills", s.adviceSkills)
 		mux.HandleFunc("POST /api/advice/tips", s.adviceAct)
 		mux.HandleFunc("POST /api/advice/seen", s.adviceSeen)
 		mux.HandleFunc("PUT /api/advice/switches", s.adviceSwitches)
--- a/internal/humanapi/skillrecs.go
+++ b/internal/humanapi/skillrecs.go
@@ -134,8 +134,8 @@ func (s *Server) cardsFor(ctx context.Context, w http.ResponseWriter, p authn.Pr
 	return cards, true
 }
 
-// cardsForRepo reads repo's inputs and runs skillrec's rules without writing an HTTP response, so
-// both /api/skills/recommendations and /api/advice/skills share the exact same evaluation.
+// cardsForRepo reads repo's inputs and runs skillrec's rules without writing an HTTP response; what
+// names the read that failed.
 func (s *Server) cardsForRepo(ctx context.Context, p authn.Principal, repo string) ([]skillrec.Card, string, error) {
 	now := s.now()
 	in := skillrec.Inputs{Now: now}
--- a/web/src/app.css
+++ b/web/src/app.css
@@ -2826,15 +2826,6 @@ button.secondary:hover { color: var(--foreground); }
 .bell-panel h3 { margin: var(--space-2) 0 var(--space-1); font-size: var(--text-small); font-weight: 500; color: var(--muted-foreground); }
 .bell-panel ul { list-style: none; margin: 0 0 var(--space-2); padding: 0; display: grid; gap: var(--space-2); }
 .bell-panel li { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
-.bell-panel li.bell-item { display: grid; gap: var(--space-1); }
-.bell-item-title { font-weight: 700; }
-.bell-item-meta, .bell-item-hint { color: var(--muted-foreground); }
-.bell-item-actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2); }
-.bell-impact { font-variant-numeric: tabular-nums; }
-.bell-error { color: var(--destructive-text); font-weight: 700; }
-.bell-readiness-repo { display: grid; gap: var(--space-2); margin-bottom: var(--space-2); }
-.bell-readiness-repo ul { margin-bottom: 0; }
-.bell-public-skills { margin: var(--space-1) 0 var(--space-2); }
 .bell-switches, .settings-switches { display: grid; gap: var(--space-2); padding-top: var(--space-2); border-top: 1px solid var(--border); }
 .bottom-more .bell-panel { position: static; width: auto; max-height: none; margin-top: var(--space-2); translate: none !important; }
 .advice:focus, .bell-panel [role="status"]:focus { outline: none; }
````

- [ ] **Step 3: Rebuild the page**

```bash
(cd web && npm run build)
```

Commit `internal/humanapi/ui/dist/` with this task: `task ui:check` compares it.

- [ ] **Step 4: Check**

```bash
go vet ./... && go test -count=1 ./internal/advice ./internal/humanapi && (cd web && npx tsc --noEmit -p . && npx vitest run test/bell.test.ts)
```

Expected: every test passes.

- [ ] **Step 5: Commit**

```bash
git add internal/advice internal/app internal/humanapi web/src web/test
git commit -m "refactor(web)!: the bell shows the person's own tips only"
```

## Task 4: The factory files a fix once, and says what became of it

The rulebook loses the "replace this rule first" option: no rule is replaced because of a count any more.

**Files:**
- Modify: `internal/advice/fixes.go`
- Test: `internal/advice/fixes_test.go`
- Modify: `internal/factory/api/advice_fixes.go`
- Test: `internal/factory/api/advice_fixes_test.go`
- Modify: `internal/factory/api/server.go`
- Modify: `internal/factory/rulebook/rulebook.go`
- Test: `internal/factory/rulebook/rulebook_test.go`
- Modify: `internal/factory/rulebook/section.go`
- Test: `internal/factory/rulebook/section_test.go`

**Interfaces:**
- Consumes: nothing from an earlier task
- Produces: `advice.MaxFixTasks`, `Fix.Text() string`, `FixMarker(id string) string`, and the factory route `GET /v1/advice/fixes/state?repository=&kind=rule|issue&number=` → `{"state": "open"|"done"|"closed", "at"?}`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/advice/fixes_test.go
+++ b/internal/advice/fixes_test.go
@@ -3,6 +3,7 @@
 package advice
 
 import (
+	"fmt"
 	"strings"
 	"testing"
 )
@@ -101,12 +102,14 @@ func TestAnonymousFixPayloads(t *testing.T) {
 	}
 
 	issueFix, _ := FixForPain(NotDone)
-	title, body := BuildFixIssue(issueFix, 4, urls)
+	title, body := BuildFixIssue(issueFix, 3, urls)
 	if title == "" {
 		t.Fatal("empty issue title")
 	}
 	for _, want := range []string{
-		"4 tasks in this repository were not really done over the last 30 days.",
+		"3 tasks in this repository were not really done over the last 30 days.",
+		"### Affected tasks",
+		FixMarker("declared-checks"),
 		".github/agent-checks.yaml",
 		"https://rooms.example.com/r/aaaaaaaa",
 		"without a `factory/ready` label",
@@ -121,3 +124,15 @@ func TestAnonymousFixPayloads(t *testing.T) {
 		}
 	}
 }
+
+func TestAFixLinksTheLatestTasksAndCountsThemAll(t *testing.T) {
+	urls := make([]string, 0, MaxFixTasks+5)
+	for i := range MaxFixTasks + 5 {
+		urls = append(urls, fmt.Sprintf("https://rooms.example.com/r/%08d", i))
+	}
+	fix, _ := FixForPain(OffCourse)
+	got := FormatRuleFixEvidence(fix, len(urls), urls)
+	if !strings.HasPrefix(got, "25 tasks in the last 30 days went off course. The latest 20:") || strings.Count(got, "/r/") != MaxFixTasks || !strings.Contains(got, urls[0]) {
+		t.Fatalf("evidence:\n%s", got)
+	}
+}
--- a/internal/factory/api/advice_fixes_test.go
+++ b/internal/factory/api/advice_fixes_test.go
@@ -3,140 +3,163 @@
 package api
 
 import (
-	"context"
+	"errors"
+	"fmt"
 	"net/http"
 	"net/http/httptest"
-	"slices"
 	"strings"
 	"testing"
+	"time"
 
 	"github.com/Smana/maku/internal/advice"
 	"github.com/Smana/maku/internal/authn"
 	"github.com/Smana/maku/internal/envelope"
 	"github.com/Smana/maku/internal/factory/config"
 	"github.com/Smana/maku/internal/factory/forge"
-	"github.com/Smana/maku/internal/factory/rulebook"
+	"github.com/Smana/maku/internal/factory/forge/forgetest"
 )
 
-type fakePriorityRules struct {
-	fakeRules
-	opts []rulebook.ProposeOptions
-}
-
-func (f *fakePriorityRules) ProposeWith(ctx context.Context, repository string, rule rulebook.Rule, opts rulebook.ProposeOptions) (rulebook.Result, error) {
-	f.opts = append(f.opts, opts)
-	return f.Propose(ctx, repository, rule)
-}
-
-type fakeFixIssueFiler struct {
-	title  string
-	body   string
-	labels []string
-	err    error
-}
-
-func (f *fakeFixIssueFiler) CreateIssue(_ context.Context, title, body string, labels []string) (forge.Issue, error) {
-	f.title, f.body, f.labels = title, body, slices.Clone(labels)
-	if f.err != nil {
-		return forge.Issue{}, f.err
-	}
-	return forge.Issue{Number: 91, URL: "https://github.com/Smana/cloud-native-ref/issues/91"}, nil
-}
-
-func postAdviceFix(t *testing.T, rules RuleService, filer IssueFiler, token, body string, configure ...func(*Server)) *httptest.ResponseRecorder {
-	t.Helper()
+func fixServer(rules RuleService, filer IssueFiler) http.Handler {
 	s, _ := evidenceServer(false)
 	s.Auth.(byToken)["internal"] = authn.Principal{Kind: envelope.ActorHuman, ID: "human:99", Sub: "99", Internal: true}
-	s.Cfg.(*config.Config).RoomsURL = "https://rooms.example.com"
+	cfg := s.Cfg.(*config.Config)
+	cfg.RoomsURL, cfg.FactoryLogin = "https://rooms.example.com", "ogenki-agent-factory[bot]"
 	s.Owned = func(string) bool { return true }
+	s.Now = time.Now
 	s.Rules = rules
 	if filer != nil {
 		s.Forges = func(string) IssueFiler { return filer }
 	}
-	for _, fn := range configure {
-		fn(s)
-	}
+	return s.Handler()
+}
+
+func postAdviceFix(t *testing.T, h http.Handler, token, body string) *httptest.ResponseRecorder {
+	t.Helper()
 	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/advice/fixes", strings.NewReader(body))
 	req.Header.Set("Authorization", "Bearer "+token)
 	w := httptest.NewRecorder()
-	s.Handler().ServeHTTP(w, req)
+	h.ServeHTTP(w, req)
 	return w
 }
 
-func TestAdviceFixRuleOpensAnonymousPRWithReplacePriority(t *testing.T) {
-	rules := &fakePriorityRules{}
-	body := `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":3,"roomIds":["aaaaaaaa","bbbbbbbb","cccccccc"],"replaceFirst":["Old unhelpful rule."],"extraField":1}`
-	// Unknown field is rejected.
-	if w := postAdviceFix(t, rules, nil, "onlyreader", body); w.Code != http.StatusBadRequest {
-		t.Fatalf("unknown field: %d %s", w.Code, w.Body)
+// fixBody asks for a fix backed by n tasks.
+func fixBody(id string, n int) string {
+	rooms := make([]string, n)
+	for i := range rooms {
+		rooms[i] = fmt.Sprintf(`"aaaaaa%c%c"`, 'a'+i/26, 'a'+i%26)
 	}
+	return fmt.Sprintf(`{"repository":%q,"fixId":%q,"taskCount":%d,"roomIds":[%s]}`, coordPrimary, id, n, strings.Join(rooms, ","))
+}
 
-	valid := `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":3,"roomIds":["aaaaaaaa","bbbbbbbb","cccccccc"],"replaceFirst":["Old unhelpful rule."]}`
-	w := postAdviceFix(t, rules, nil, "onlyreader", valid)
-	if w.Code != http.StatusOK {
+func TestAdviceFixRuleOpensAnonymousPR(t *testing.T) {
+	rules := &fakeRules{}
+	h := fixServer(rules, nil)
+	if w := postAdviceFix(t, h, "onlyreader", strings.Replace(fixBody("agents-scope", 3), "{", `{"replaceFirst":["Old rule."],`, 1)); w.Code != http.StatusBadRequest {
+		t.Fatalf("unknown field: %d %s", w.Code, w.Body)
+	}
+	w := postAdviceFix(t, h, "onlyreader", fixBody("agents-scope", 3))
+	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"kind":"rule"`) || !strings.Contains(w.Body.String(), `"url":"https://github.com/o/r/pull/57"`) {
 		t.Fatalf("rule fix = %d %s", w.Code, w.Body)
 	}
-	if !strings.Contains(w.Body.String(), `"kind":"rule"`) || !strings.Contains(w.Body.String(), `"url":"https://github.com/o/r/pull/57"`) {
-		t.Fatalf("unexpected response: %s", w.Body)
+	fix, _ := advice.FixByID("agents-scope")
+	if len(rules.rules) != 1 || rules.rules[0].Text != fix.RuleText || rules.rules[0].Source != "" {
+		t.Fatalf("rules = %+v", rules.rules)
 	}
-	if len(rules.rules) != 1 || len(rules.opts) != 1 {
-		t.Fatalf("rules=%+v opts=%+v", rules.rules, rules.opts)
+	evidence := rules.rules[0].Evidence
+	for _, want := range []string{"3 tasks in the last 30 days went off course.", "https://rooms.example.com/r/aaaaaaaa", "https://rooms.example.com/r/aaaaaaac"} {
+		if !strings.Contains(evidence, want) {
+			t.Errorf("evidence missing %q:\n%s", want, evidence)
+		}
 	}
-	if !slices.Equal(rules.opts[0].ReplaceFirst, []string{"Old unhelpful rule."}) {
-		t.Fatalf("ReplaceFirst = %v", rules.opts[0].ReplaceFirst)
+	for _, forbidden := range []string{"filed by", "Filed by", "onlyreader", "@"} {
+		if strings.Contains(evidence, forbidden) {
+			t.Errorf("evidence leaked %q:\n%s", forbidden, evidence)
+		}
 	}
-	gotRule := rules.rules[0]
-	fix, _ := advice.FixByID("agents-scope")
-	if gotRule.Text != fix.RuleText || gotRule.Source != "" {
-		t.Fatalf("rule = %+v", gotRule)
-	}
-	for _, want := range []string{
-		"3 tasks in the last 30 days went off course.",
-		"https://rooms.example.com/r/aaaaaaaa",
-		"https://rooms.example.com/r/bbbbbbbb",
-		"https://rooms.example.com/r/cccccccc",
-	} {
-		if !strings.Contains(gotRule.Evidence, want) {
-			t.Errorf("evidence missing %q:\n%s", want, gotRule.Evidence)
+}
+
+func TestAdviceFixIssueIsAnonymousAndFiledOnce(t *testing.T) {
+	gh := forgetest.NewFake()
+	h := fixServer(nil, gh)
+	for press := range 2 { // the broker lost the first answer: the second press finds the same issue
+		if w := postAdviceFix(t, h, "onlyreader", fixBody("declared-checks", 4)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"number":501`) {
+			t.Fatalf("press %d = %d %s", press+1, w.Code, w.Body)
+		}
+	}
+	created := gh.Created()
+	if len(created) != 1 {
+		t.Fatalf("%d issues filed, want 1", len(created))
+	}
+	if !strings.HasSuffix(created[0], "\nlabels: ") {
+		t.Fatalf("a fix's issue carries no label, never factory/ready:\n%s", created[0])
+	}
+	for _, want := range []string{"4 tasks in this repository were not really done over the last 30 days.", "https://rooms.example.com/r/aaaaaaaa"} {
+		if !strings.Contains(created[0], want) {
+			t.Errorf("issue missing %q:\n%s", want, created[0])
 		}
 	}
 	for _, forbidden := range []string{"filed by", "Filed by", "onlyreader", "@"} {
-		if strings.Contains(gotRule.Evidence, forbidden) {
-			t.Errorf("evidence leaked %q:\n%s", forbidden, gotRule.Evidence)
+		if strings.Contains(created[0], forbidden) {
+			t.Errorf("issue leaked %q:\n%s", forbidden, created[0])
 		}
 	}
 }
 
-func TestAdviceFixIssueOpensAnonymousIssueWithoutReadyLabel(t *testing.T) {
-	filer := &fakeFixIssueFiler{}
-	valid := `{"repository":"` + coordPrimary + `","fixId":"declared-checks","taskCount":4,"roomIds":["aaaaaaaa","bbbbbbbb","cccccccc"]}`
-	w := postAdviceFix(t, nil, filer, "onlyreader", valid)
-	if w.Code != http.StatusOK {
-		t.Fatalf("issue fix = %d %s", w.Code, w.Body)
-	}
-	if !strings.Contains(w.Body.String(), `"kind":"issue"`) || !strings.Contains(w.Body.String(), `issues/91`) {
-		t.Fatalf("unexpected response: %s", w.Body)
-	}
-	if len(filer.labels) != 0 {
-		t.Fatalf("anonymous fix issue must carry NO labels (never factory/ready), got %v", filer.labels)
-	}
-	for _, want := range []string{
-		"4 tasks in this repository were not really done over the last 30 days.",
-		"https://rooms.example.com/r/aaaaaaaa",
+func TestAnotherPersonsIssueIsNeverTakenForAFix(t *testing.T) {
+	gh := forgetest.NewFake()
+	gh.SetIssue(forge.Issue{Number: 7, State: "OPEN", Author: "mallory", Body: advice.FixMarker("declared-checks"), CreatedAt: time.Now()})
+	if w := postAdviceFix(t, fixServer(nil, gh), "onlyreader", fixBody("declared-checks", 3)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"number":501`) {
+		t.Fatalf("got %d %s, want a new issue", w.Code, w.Body)
+	}
+	gh.FailLists(errors.New("GitHub is down"))
+	if w := postAdviceFix(t, fixServer(nil, gh), "onlyreader", fixBody("budget-scoping", 3)); w.Code != http.StatusServiceUnavailable || len(gh.Created()) != 1 {
+		t.Fatalf("a failed lookup files nothing: %d, %d filed", w.Code, len(gh.Created()))
+	}
+}
+
+func TestAdviceFixState(t *testing.T) {
+	at := time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
+	gh := forgetest.NewFake()
+	for n, state := range map[int]string{1: "OPEN", 2: "MERGED", 3: "CLOSED"} {
+		gh.SetPR(forge.PR{Number: n, State: state, MergedAt: at, ClosedAt: at})
+	}
+	gh.SetIssue(forge.Issue{Number: 11, State: "OPEN"})
+	gh.SetIssue(forge.Issue{Number: 12, State: "CLOSED", StateReason: "completed", ClosedAt: at})
+	gh.SetIssue(forge.Issue{Number: 13, State: "CLOSED", StateReason: "not_planned", ClosedAt: at})
+	h := fixServer(nil, gh)
+	for query, want := range map[string]string{
+		"kind=rule&number=1":   `{"state":"open"}`,
+		"kind=rule&number=2":   `{"state":"done","at":"2027-01-05T10:00:00Z"}`,
+		"kind=rule&number=3":   `{"state":"closed","at":"2027-01-05T10:00:00Z"}`,
+		"kind=issue&number=11": `{"state":"open"}`,
+		"kind=issue&number=12": `{"state":"done","at":"2027-01-05T10:00:00Z"}`,
+		"kind=issue&number=13": `{"state":"closed","at":"2027-01-05T10:00:00Z"}`,
 	} {
-		if !strings.Contains(filer.body, want) {
-			t.Errorf("issue body missing %q:\n%s", want, filer.body)
+		if w := getAs(h, "onlyreader", "/v1/advice/fixes/state?repository="+coordPrimary+"&"+query); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != want {
+			t.Errorf("%s: %d %s, want %s", query, w.Code, w.Body, want)
 		}
 	}
-	for _, forbidden := range []string{"filed by", "Filed by", "onlyreader", "@"} {
-		if strings.Contains(filer.body, forbidden) {
-			t.Errorf("issue body leaked %q:\n%s", forbidden, filer.body)
+	for name, tc := range map[string]struct {
+		token, query string
+		want         int
+	}{
+		"not a reader":       {"reader", "kind=rule&number=1", http.StatusNotFound},
+		"no token":           {"", "kind=rule&number=1", http.StatusUnauthorized},
+		"no such kind":       {"onlyreader", "kind=pull&number=1", http.StatusBadRequest},
+		"no number":          {"onlyreader", "kind=rule", http.StatusBadRequest},
+		"GitHub has no such": {"onlyreader", "kind=rule&number=99", http.StatusServiceUnavailable},
+	} {
+		if w := getAs(h, tc.token, "/v1/advice/fixes/state?repository="+coordPrimary+"&"+tc.query); w.Code != tc.want {
+			t.Errorf("%s: %d %s, want %d", name, w.Code, w.Body, tc.want)
 		}
 	}
 }
 
 func TestAdviceFixValidationAndAuth(t *testing.T) {
-	valid := `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":3,"roomIds":["aaaaaaaa","bbbbbbbb","cccccccc"]}`
+	valid := fixBody("agents-scope", 3)
+	rooms := func(ids string) string {
+		return `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":3,"roomIds":[` + ids + `]}`
+	}
 	for name, tc := range map[string]struct {
 		token string
 		body  string
@@ -145,19 +168,21 @@ func TestAdviceFixValidationAndAuth(t *testing.T) {
 		"unauthenticated":     {"", valid, http.StatusUnauthorized},
 		"non-reader":          {"reader", valid, http.StatusNotFound},
 		"internal human":      {"internal", valid, http.StatusForbidden},
-		"below threshold":     {"onlyreader", `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":2,"roomIds":["aaaaaaaa","bbbbbbbb"]}`, http.StatusBadRequest},
-		"duplicate rooms < 3": {"onlyreader", `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":3,"roomIds":["aaaaaaaa","aaaaaaaa","bbbbbbbb"]}`, http.StatusBadRequest},
-		"bad room id":         {"onlyreader", `{"repository":"` + coordPrimary + `","fixId":"agents-scope","taskCount":3,"roomIds":["aaaaaaaa","bbbbbbbb","../evil"]}`, http.StatusBadRequest},
-		"unknown fix id":      {"onlyreader", `{"repository":"` + coordPrimary + `","fixId":"bogus-fix","taskCount":3,"roomIds":["aaaaaaaa","bbbbbbbb","cccccccc"]}`, http.StatusBadRequest},
+		"below threshold":     {"onlyreader", fixBody("agents-scope", 2), http.StatusBadRequest},
+		"twenty tasks":        {"onlyreader", fixBody("agents-scope", 20), http.StatusOK},
+		"more than twenty":    {"onlyreader", fixBody("agents-scope", 21), http.StatusBadRequest},
+		"duplicate rooms < 3": {"onlyreader", rooms(`"aaaaaaaa","aaaaaaaa","bbbbbbbb"`), http.StatusBadRequest},
+		"bad room id":         {"onlyreader", rooms(`"aaaaaaaa","bbbbbbbb","../evil"`), http.StatusBadRequest},
+		"unknown fix id":      {"onlyreader", fixBody("bogus-fix", 3), http.StatusBadRequest},
 	} {
 		t.Run(name, func(t *testing.T) {
-			rules := &fakePriorityRules{}
-			w := postAdviceFix(t, rules, &fakeFixIssueFiler{}, tc.token, tc.body)
+			rules := &fakeRules{}
+			w := postAdviceFix(t, fixServer(rules, forgetest.NewFake()), tc.token, tc.body)
 			if w.Code != tc.want {
 				t.Fatalf("got %d %s, want %d", w.Code, w.Body, tc.want)
 			}
-			if len(rules.rules) != 0 {
-				t.Fatalf("unexpected rule proposed: %+v", rules.rules)
+			if sent := len(rules.rules) == 1; sent != (tc.want == http.StatusOK) {
+				t.Fatalf("rules proposed: %+v", rules.rules)
 			}
 		})
 	}
--- a/internal/factory/rulebook/rulebook_test.go
+++ b/internal/factory/rulebook/rulebook_test.go
@@ -250,39 +250,16 @@ func TestProposeRefusesBeforeItWrites(t *testing.T) {
 	}
 }
 
-func TestProposeWithReplacesUnhelpfulAndRendersAnonymousEvidence(t *testing.T) {
-	text := "# A\n"
-	var existing []string
-	for _, c := range "abcde" {
-		r := strings.Repeat(string(c), 400)
-		existing = append(existing, r)
-		text, _ = add(text, r, 0)
-	}
-	git := repo(map[string]string{"AGENTS.md": text})
-	s := service(t, git)
-	res, err := s.ProposeWith(t.Context(), "o/r", Rule{
+func TestAFixGivesItsEvidenceInsteadOfASource(t *testing.T) {
+	git := repo(map[string]string{"AGENTS.md": "# A\n"})
+	if _, err := service(t, git).Propose(t.Context(), "o/r", Rule{
 		Text:     "Keep pull request diffs small.",
+		Source:   "https://github.com/o/r/pull/7",
 		Evidence: "3 tasks in the last 30 days were hard to review. Affected tasks:\n  - https://rooms.example.com/r/aaaaaaaa",
-	}, ProposeOptions{ReplaceFirst: []string{existing[2]}})
-	if err != nil {
+	}); err != nil {
 		t.Fatal(err)
 	}
-	if res.Status != Proposed || len(res.Removed) != 1 || res.Removed[0] != existing[2] {
-		t.Fatalf("res = %+v", res)
-	}
-	if has(git.files[Branch]["AGENTS.md"], existing[2]) || !has(git.files[Branch]["AGENTS.md"], existing[0]) {
-		t.Fatal("expected unhelpful rule c to be replaced before oldest rule a")
-	}
-	for _, want := range []string{
-		"3 tasks in the last 30 days were hard to review.",
-		"https://rooms.example.com/r/aaaaaaaa",
-		"Removes a rule that did not help",
-	} {
-		if !strings.Contains(git.pr.Body, want) {
-			t.Errorf("PR body missing %q:\n%s", want, git.pr.Body)
-		}
-	}
-	if strings.Contains(git.pr.Body, "where it was taught") {
-		t.Errorf("anonymous rule PR should not include 'where it was taught':\n%s", git.pr.Body)
+	if b := git.pr.Body; !strings.Contains(b, "  - 3 tasks in the last 30 days were hard to review.") || !strings.Contains(b, "    - https://rooms.example.com/r/aaaaaaaa") || strings.Contains(b, "where it was taught") {
+		t.Fatalf("PR body:\n%s", b)
 	}
 }
--- a/internal/factory/rulebook/section_test.go
+++ b/internal/factory/rulebook/section_test.go
@@ -58,31 +58,3 @@ func TestHasIgnoresTheReference(t *testing.T) {
 		t.Fatal("a rule is found by its text, in the section only")
 	}
 }
-
-func TestAddWithPriorityReplacesUnhelpfulRuleFirst(t *testing.T) {
-	text := "# Repo\n"
-	rules := make([]string, 0, 5)
-	for _, c := range "abcde" {
-		r := strings.Repeat(string(c), 380)
-		rules = append(rules, r)
-		text, _ = add(text, r, 0)
-	}
-	// Mark the 4th rule ("d") as unhelpful: even though "a" is oldest, "d" must be evicted first.
-	newRule := strings.Repeat("f", 380)
-	got, removed := addWithPriority(text, newRule, 0, []string{rules[3]})
-	if !slices.Equal(removed, []string{rules[3]}) {
-		t.Fatalf("removed = %.20v, want unhelpful rule d", removed)
-	}
-	if !has(got, rules[0]) || has(got, rules[3]) || !has(got, newRule) {
-		t.Fatalf("expected oldest rule a and new rule f to stay and unhelpful rule d to be removed")
-	}
-	// When multiple rules must be removed, unhelpful rules go first and oldest fills any remainder.
-	huge := strings.Repeat("g", 500)
-	got2, removed2 := addWithPriority(text, huge, 0, []string{rules[3]})
-	if len(removed2) != 2 || removed2[0] != rules[3] || removed2[1] != rules[0] {
-		t.Fatalf("removed2 len=%d, want [d, a]", len(removed2))
-	}
-	if has(got2, rules[3]) || has(got2, rules[0]) || !has(got2, rules[1]) || !has(got2, huge) {
-		t.Fatal("unexpected section contents after removing unhelpful then oldest")
-	}
-}
````

- [ ] **Step 2: Run them, and see them fail**

```bash
go vet ./... && go test -count=1 ./internal/advice ./internal/factory/api ./internal/factory/rulebook
```

Expected: the build of both test packages fails with `undefined: FixMarker` and `undefined: MaxFixTasks`.

- [ ] **Step 3: The words, the marker and the limit**

````diff
--- a/internal/advice/fixes.go
+++ b/internal/advice/fixes.go
@@ -22,7 +22,8 @@ const (
 	// FixKindIssue opens a plain GitHub issue without the factory/ready label.
 	FixKindIssue = "issue"
 
-	maxFixTaskLinks = 20
+	// MaxFixTasks bounds the tasks a fix links: the latest ones. Its count is of all of them.
+	MaxFixTasks = 20
 )
 
 // Fix is one built-in stage-2 repository fix proposed when a pain recurs (R11).
@@ -37,6 +38,17 @@ type Fix struct {
 	Source    string
 }
 
+// Text is what a fix puts in front of the maintainers: the rule, or the issue's advice.
+func (f Fix) Text() string {
+	if f.Kind == FixKindRule {
+		return f.RuleText
+	}
+	return f.IssueBody
+}
+
+// FixMarker names, in an issue Maku filed, the fix it is for: a second press finds it by this.
+func FixMarker(id string) string { return "<!-- maku:advice-fix " + id + " -->" }
+
 var builtInFixes = []Fix{
 	{
 		ID:       "agents-scope",
@@ -142,7 +154,7 @@ func painClause(pain string) string {
 
 // safeTaskURLs keeps only valid http(s) URLs, deduplicated and bounded.
 func safeTaskURLs(raw []string) []string {
-	out := make([]string, 0, min(len(raw), maxFixTaskLinks))
+	out := make([]string, 0, min(len(raw), MaxFixTasks))
 	seen := make(map[string]bool, len(raw))
 	for _, s := range raw {
 		s = strings.TrimSpace(s)
@@ -155,13 +167,21 @@ func safeTaskURLs(raw []string) []string {
 		}
 		seen[s] = true
 		out = append(out, u.String())
-		if len(out) >= maxFixTaskLinks {
+		if len(out) >= MaxFixTasks {
 			break
 		}
 	}
 	return out
 }
 
+// tasksTitle introduces links tasks out of count.
+func tasksTitle(links, count int) string {
+	if count > links {
+		return fmt.Sprintf("The latest %d", links)
+	}
+	return "Affected tasks"
+}
+
 // FormatRuleFixEvidence formats the anonymous evidence summary for a rules pull request (R11).
 // It states how many tasks were affected and links them; it never names who was asked, who answered,
 // or who sent the fix.
@@ -170,7 +190,7 @@ func FormatRuleFixEvidence(fix Fix, taskCount int, taskURLs []string) string {
 	var b strings.Builder
 	fmt.Fprintf(&b, "%d tasks in the last 30 days %s.", taskCount, painClause(fix.Pain))
 	if len(links) > 0 {
-		b.WriteString(" Affected tasks:")
+		b.WriteString(" " + tasksTitle(len(links), taskCount) + ":")
 		for _, u := range links {
 			fmt.Fprintf(&b, "\n  - %s", u)
 		}
@@ -191,12 +211,12 @@ func BuildFixIssue(fix Fix, taskCount int, taskURLs []string) (title, body strin
 		b.WriteString("\n\n")
 	}
 	if len(links) > 0 {
-		b.WriteString("### Affected tasks\n\n")
+		b.WriteString("### " + tasksTitle(len(links), taskCount) + "\n\n")
 		for _, u := range links {
 			fmt.Fprintf(&b, "- %s\n", u)
 		}
 		b.WriteString("\n")
 	}
-	b.WriteString("Maku opened this issue without a `factory/ready` label so maintainers can decide whether to adopt this change.\n")
+	b.WriteString("Maku opened this issue without a `factory/ready` label so maintainers can decide whether to adopt this change.\n\n" + FixMarker(fix.ID) + "\n")
 	return title, b.String()
 }
````

- [ ] **Step 4: Drop the replacement option from the rulebook**

````diff
--- a/internal/factory/rulebook/rulebook.go
+++ b/internal/factory/rulebook/rulebook.go
@@ -83,13 +83,6 @@ type Rule struct {
 	Ref      int
 }
 
-// ProposeOptions configures optional behavior when proposing a rule.
-type ProposeOptions struct {
-	// ReplaceFirst lists existing rule texts whose 30-day before/after impact showed no improvement
-	// (R12). When the section is full, matching rules are removed before older rules.
-	ReplaceFirst []string
-}
-
 // Result is where a rule is now. Number and URL are zero for AlreadyMerged.
 type Result struct {
 	Status  string   `json:"status"`
@@ -185,11 +178,6 @@ func pick(ctx context.Context, git Git, ref string) (file, error) {
 // Propose adds rule to repository's open rules pull request, or opens one. The same rule twice writes
 // nothing. A *RefusedError or *FileTooLargeError is the person's to fix.
 func (s *Service) Propose(ctx context.Context, repository string, rule Rule) (Result, error) {
-	return s.ProposeWith(ctx, repository, rule, ProposeOptions{})
-}
-
-// ProposeWith is Propose with additional options such as R12 replacement priority for unhelpful rules.
-func (s *Service) ProposeWith(ctx context.Context, repository string, rule Rule, opts ProposeOptions) (Result, error) {
 	text, err := CleanText(rule.Text, s.Redact)
 	if err != nil {
 		return Result{}, err
@@ -201,16 +189,16 @@ func (s *Service) ProposeWith(ctx context.Context, repository string, rule Rule,
 	}
 	unlock := s.lock(repository)
 	defer unlock()
-	res, err := propose(ctx, git, rule, opts)
+	res, err := propose(ctx, git, rule)
 	if isRetryable(err) {
-		if res, err = propose(ctx, git, rule, opts); isRetryable(err) {
+		if res, err = propose(ctx, git, rule); isRetryable(err) {
 			return Result{}, ErrBusy
 		}
 	}
 	return res, err
 }
 
-func propose(ctx context.Context, git Git, rule Rule, opts ProposeOptions) (Result, error) {
+func propose(ctx context.Context, git Git, rule Rule) (Result, error) {
 	info, err := git.RepositoryInfo(ctx)
 	if err != nil {
 		return Result{}, fmt.Errorf("rulebook: read the default branch: %w", err)
@@ -235,7 +223,7 @@ func propose(ctx context.Context, git Git, rule Rule, opts ProposeOptions) (Resu
 			return Result{Status: AlreadyProposed, File: f.path, Text: rule.Text, Number: pr.Number, URL: pr.URL}, nil
 		}
 	}
-	updated, removed := addWithPriority(f.text, rule.Text, rule.Ref, opts.ReplaceFirst)
+	updated, removed := add(f.text, rule.Text, rule.Ref)
 	if len(updated) > MaxFileBytes {
 		return Result{}, &FileTooLargeError{File: f.path, Size: len(updated)}
 	}
@@ -251,7 +239,7 @@ func propose(ctx context.Context, git Git, rule Rule, opts ProposeOptions) (Resu
 	if err := git.UpdateFile(ctx, f.path, Branch, prTitle, []byte(updated), f.blob); err != nil {
 		return Result{}, fmt.Errorf("rulebook: write %s: %w", f.path, err)
 	}
-	item := entry(rule, removed, opts.ReplaceFirst)
+	item := entry(rule, removed)
 	if pr.Number == 0 {
 		pr, err = git.CreatePR(ctx, base, Branch, prTitle, newBody(f, item), false)
 	} else {
@@ -283,7 +271,7 @@ func openPR(ctx context.Context, git Git, base string) (forge.PR, error) {
 }
 
 // entry is rule in the pull request's description, with what it removed.
-func entry(rule Rule, removed, replaceFirst []string) string {
+func entry(rule Rule, removed []string) string {
 	var b strings.Builder
 	b.WriteString("- " + rule.Text)
 	if rule.Evidence == "" && rule.Source != "" {
@@ -297,18 +285,8 @@ func entry(rule Rule, removed, replaceFirst []string) string {
 			fmt.Fprintf(&b, "  %s\n", extra)
 		}
 	}
-	unhelpful := make(map[string]bool, len(replaceFirst))
-	for _, u := range replaceFirst {
-		if trimmed := strings.TrimSpace(u); trimmed != "" {
-			unhelpful[trimmed] = true
-		}
-	}
 	for _, r := range removed {
-		if unhelpful[r] {
-			fmt.Fprintf(&b, "  - Removes a rule that did not help, to stay under %d bytes: %s\n", MaxSectionBytes, r)
-		} else {
-			fmt.Fprintf(&b, "  - Removes the oldest rule, to stay under %d bytes: %s\n", MaxSectionBytes, r)
-		}
+		fmt.Fprintf(&b, "  - Removes the oldest rule, to stay under %d bytes: %s\n", MaxSectionBytes, r)
 	}
 	return b.String()
 }
--- a/internal/factory/rulebook/section.go
+++ b/internal/factory/rulebook/section.go
@@ -69,12 +69,6 @@ func has(text, rule string) bool {
 // add is text with rule appended to its section, and the oldest rules it removed to keep the section
 // within MaxSectionBytes. A line a person wrote under a rule goes with that rule.
 func add(text, rule string, ref int) (updated string, removed []string) {
-	return addWithPriority(text, rule, ref, nil)
-}
-
-// addWithPriority is add, preferring to remove any existing rule whose text appears in replaceFirst
-// (R12: a rule that did not help is replaced before older rules) when the section exceeds MaxSectionBytes.
-func addWithPriority(text, rule string, ref int, replaceFirst []string) (updated string, removed []string) {
 	before, body, after, _ := split(text)
 	var intro []string // what a person wrote above the first rule
 	var rules [][]string
@@ -100,24 +94,9 @@ func addWithPriority(text, rule string, ref int, replaceFirst []string) (updated
 		}
 		return strings.Join(out, "\n") + "\n"
 	}
-	unhelpful := make(map[string]bool, len(replaceFirst))
-	for _, u := range replaceFirst {
-		if trimmed := strings.TrimSpace(u); trimmed != "" {
-			unhelpful[trimmed] = true
-		}
-	}
 	for len(rules) > 1 && len(render()) > MaxSectionBytes {
-		evict := 0
-		if len(unhelpful) > 0 {
-			for i := 0; i < len(rules)-1; i++ {
-				if unhelpful[ruleOf(rules[i][0])] {
-					evict = i
-					break
-				}
-			}
-		}
-		removed = append(removed, ruleOf(rules[evict][0]))
-		rules = slices.Delete(rules, evict, evict+1)
+		removed = append(removed, ruleOf(rules[0][0]))
+		rules = rules[1:]
 	}
 	if before = strings.TrimRight(before, "\n"); before != "" {
 		before += "\n\n"
````

- [ ] **Step 5: File once, and read the state**

````diff
--- a/internal/factory/api/advice_fixes.go
+++ b/internal/factory/api/advice_fixes.go
@@ -8,29 +8,42 @@ import (
 	"errors"
 	"net/http"
 	"slices"
+	"strconv"
 	"strings"
+	"time"
 
 	"github.com/Smana/maku/internal/advice"
 	"github.com/Smana/maku/internal/authn"
 	"github.com/Smana/maku/internal/envelope"
+	"github.com/Smana/maku/internal/factory/config"
+	"github.com/Smana/maku/internal/factory/forge"
 	"github.com/Smana/maku/internal/factory/rulebook"
 )
 
 const (
 	// AdviceFixesRoute is the factory route for anonymous stage-2 recurring-pain repository fixes (R11).
 	AdviceFixesRoute = "POST /v1/advice/fixes"
-	maxAdviceFixBody = 16 << 10
-	maxFixRoomIDs    = 20
-	maxReplaceFirst  = 20
+	// AdviceFixStateRoute answers what became of a sent fix on GitHub (R12).
+	AdviceFixStateRoute = "GET /v1/advice/fixes/state"
+	maxAdviceFixBody    = 16 << 10
 )
 
-// RulePriorityService is an optional extension of RuleService supporting R12 replacement priority
-// for rules flagged as not helping; *rulebook.Service implements it.
-type RulePriorityService interface {
-	ProposeWith(ctx context.Context, repository string, rule rulebook.Rule, opts rulebook.ProposeOptions) (rulebook.Result, error)
+// What became of a sent fix. An issue closed as completed is done, like a merged pull request.
+const (
+	fixOpen   = "open"
+	fixDone   = "done"
+	fixClosed = "closed"
+)
+
+// fixForge is what a repository fix needs of GitHub; *forge.GitHub implements it.
+type fixForge interface {
+	IssueFiler
+	IssuesByAuthorSince(ctx context.Context, login string, since time.Time) ([]forge.Issue, error)
+	IssueState(ctx context.Context, number int) (forge.IssueStatus, error)
+	PullRequest(ctx context.Context, number int) (forge.PR, error)
 }
 
-var _ RulePriorityService = (*rulebook.Service)(nil)
+var _ fixForge = (*forge.GitHub)(nil)
 
 type adviceFixResponse struct {
 	URL    string `json:"url"`
@@ -39,30 +52,72 @@ type adviceFixResponse struct {
 	Status string `json:"status,omitempty"`
 }
 
-// sendAdviceFix handles POST /v1/advice/fixes: Maku's App opens an anonymous rules pull request or
-// an anonymous GitHub issue (without factory/ready and without a "filed by" line) for a recurring
-// pain on a repository (R11). Task links are derived strictly from RoomsURL and validated room IDs.
-func (s *Server) sendAdviceFix(w http.ResponseWriter, r *http.Request) {
+type adviceFixStateResponse struct {
+	State string    `json:"state"`
+	At    time.Time `json:"at,omitzero"`
+}
+
+// adviceFixCaller is a person, or the broker for its local human. It writes the refusal otherwise.
+func (s *Server) adviceFixCaller(w http.ResponseWriter, r *http.Request) (authn.Principal, bool) {
 	p, err := s.Auth.Authenticate(r)
 	switch {
 	case errors.Is(err, authn.ErrForbidden):
 		refuse(w, http.StatusForbidden, "not_permitted")
-		return
 	case err != nil:
 		refuse(w, http.StatusUnauthorized, "unauthenticated")
-		return
 	case brokerRead(p):
+		return p, true
 	case p.Kind != envelope.ActorHuman || p.Sponsored || p.Internal || p.Sub == "":
 		refuse(w, http.StatusForbidden, "human_only")
-		return
+	default:
+		return p, true
 	}
+	return p, false
+}
 
+// adviceFixRepository is the repository asked for, as the config spells it: one the caller reads and
+// this factory owns. It writes the refusal and returns "" otherwise.
+func (s *Server) adviceFixRepository(cfg *config.Config, w http.ResponseWriter, r *http.Request, p authn.Principal, asked string) string {
+	broker := brokerRead(p)
+	repo := s.configured(cfg, asked)
+	if !broker {
+		if repo = s.readable(cfg, w, r, p, asked); repo == "" {
+			return ""
+		}
+	}
+	if repo == "" || s.Owned == nil || !s.Owned(repo) {
+		refuse(w, http.StatusNotFound, "not_found")
+		return ""
+	}
+	if broker && !slices.ContainsFunc(cfg.API.SystemRepositories[BrokerPrincipal], func(allowed string) bool { return strings.EqualFold(allowed, repo) }) {
+		refuse(w, http.StatusForbidden, "not_permitted")
+		return ""
+	}
+	return repo
+}
+
+// fixForgeOf is repo's connection for fixes, nil when it has none that can write.
+func (s *Server) fixForgeOf(repo string) fixForge {
+	if s.Forges == nil {
+		return nil
+	}
+	f, _ := s.Forges(repo).(fixForge)
+	return f
+}
+
+// sendAdviceFix handles POST /v1/advice/fixes: Maku's App opens an anonymous rules pull request or
+// an anonymous GitHub issue (without factory/ready and without a "filed by" line) for a recurring
+// pain on a repository (R11). Task links are derived strictly from RoomsURL and validated room IDs.
+func (s *Server) sendAdviceFix(w http.ResponseWriter, r *http.Request) {
+	p, ok := s.adviceFixCaller(w, r)
+	if !ok {
+		return
+	}
 	var in struct {
-		Repository   string   `json:"repository"`
-		FixID        string   `json:"fixId"`
-		TaskCount    int      `json:"taskCount"`
-		RoomIDs      []string `json:"roomIds"`
-		ReplaceFirst []string `json:"replaceFirst,omitempty"`
+		Repository string   `json:"repository"`
+		FixID      string   `json:"fixId"`
+		TaskCount  int      `json:"taskCount"`
+		RoomIDs    []string `json:"roomIds"`
 	}
 	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAdviceFixBody))
 	dec.DisallowUnknownFields()
@@ -79,7 +134,7 @@ func (s *Server) sendAdviceFix(w http.ResponseWriter, r *http.Request) {
 		refuse(w, http.StatusBadRequest, "unknown_fix")
 		return
 	}
-	if !advice.IsRecurring(in.TaskCount) || len(in.RoomIDs) < advice.FixThreshold || len(in.RoomIDs) > maxFixRoomIDs || len(in.ReplaceFirst) > maxReplaceFirst {
+	if !advice.IsRecurring(in.TaskCount) || len(in.RoomIDs) < advice.FixThreshold || len(in.RoomIDs) > advice.MaxFixTasks {
 		refuse(w, http.StatusBadRequest, "threshold_not_met")
 		return
 	}
@@ -101,31 +156,9 @@ func (s *Server) sendAdviceFix(w http.ResponseWriter, r *http.Request) {
 	}
 
 	cfg := s.Cfg.Current()
-	var repo string
-	if brokerRead(p) {
-		if repo = s.configured(cfg, in.Repository); repo == "" {
-			refuse(w, http.StatusNotFound, "not_found")
-			return
-		}
-		if s.Owned == nil || !s.Owned(repo) {
-			refuse(w, http.StatusNotFound, "not_found")
-			return
-		}
-		if !slices.ContainsFunc(cfg.API.SystemRepositories[BrokerPrincipal], func(allowed string) bool {
-			return strings.EqualFold(allowed, repo)
-		}) {
-			refuse(w, http.StatusForbidden, "not_permitted")
-			return
-		}
-	} else {
-		repo = s.readable(cfg, w, r, p, in.Repository)
-		if repo == "" {
-			return
-		}
-		if s.Owned == nil || !s.Owned(repo) {
-			refuse(w, http.StatusNotFound, "not_found")
-			return
-		}
+	repo := s.adviceFixRepository(cfg, w, r, p, in.Repository)
+	if repo == "" {
+		return
 	}
 
 	var taskURLs []string
@@ -146,15 +179,7 @@ func (s *Server) sendAdviceFix(w http.ResponseWriter, r *http.Request) {
 			Text:     fix.RuleText,
 			Evidence: advice.FormatRuleFixEvidence(fix, in.TaskCount, taskURLs),
 		}
-		var (
-			res rulebook.Result
-			err error
-		)
-		if prio, ok := s.Rules.(RulePriorityService); ok {
-			res, err = prio.ProposeWith(r.Context(), repo, rule, rulebook.ProposeOptions{ReplaceFirst: in.ReplaceFirst})
-		} else {
-			res, err = s.Rules.Propose(r.Context(), repo, rule)
-		}
+		res, err := s.Rules.Propose(r.Context(), repo, rule)
 		if err != nil {
 			code, message, known := rulebook.Explain(err)
 			status := http.StatusUnprocessableEntity
@@ -178,17 +203,13 @@ func (s *Server) sendAdviceFix(w http.ResponseWriter, r *http.Request) {
 		})
 
 	case advice.FixKindIssue:
-		var filer IssueFiler
-		if s.Forges != nil {
-			filer = s.Forges(repo)
-		}
+		filer := s.fixForgeOf(repo)
 		if filer == nil {
 			reply(w, http.StatusServiceUnavailable, ruleRefusal{Error: "no_connection", Message: "Maku's GitHub App cannot write to this repository."})
 			return
 		}
 		title, body := advice.BuildFixIssue(fix, in.TaskCount, taskURLs)
-		// Anonymous issue with NO labels (specifically never factory/ready) and no "filed by" line (R11).
-		iss, err := filer.CreateIssue(r.Context(), title, body, nil)
+		iss, err := s.fileFixOnce(r.Context(), filer, cfg.FactoryLogin, fix.ID, title, body)
 		if err != nil {
 			if s.Log != nil {
 				s.Log.ErrorContext(r.Context(), "advice fix issue failed", "repository", repo, "fixId", fix.ID, "err", err)
@@ -204,3 +225,80 @@ func (s *Server) sendAdviceFix(w http.ResponseWriter, r *http.Request) {
 		})
 	}
 }
+
+// fileFixOnce is the fix's issue: the one an earlier press filed when the broker lost the answer, else a
+// new one, with no label (never factory/ready) and no "filed by" line (R11). A lookup that fails files
+// nothing: the person can press again.
+func (s *Server) fileFixOnce(ctx context.Context, f fixForge, login, fixID, title, body string) (forge.Issue, error) {
+	s.fixMu.Lock()
+	defer s.fixMu.Unlock()
+	filed, err := f.IssuesByAuthorSince(ctx, login, s.Now().Add(-advice.FixWindow))
+	if err != nil && !errors.Is(err, forge.ErrIssuesTruncated) {
+		return forge.Issue{}, err
+	}
+	for _, i := range filed {
+		if forge.SameLogin(i.Author, login) && strings.Contains(i.Body, advice.FixMarker(fixID)) {
+			return i, nil
+		}
+	}
+	return f.CreateIssue(ctx, title, body, nil)
+}
+
+// adviceFixState handles GET /v1/advice/fixes/state?repository=&kind=&number=: whether a sent fix is
+// still open, done or closed, and since when.
+func (s *Server) adviceFixState(w http.ResponseWriter, r *http.Request) {
+	p, ok := s.adviceFixCaller(w, r)
+	if !ok {
+		return
+	}
+	q := r.URL.Query()
+	number, err := strconv.Atoi(q.Get("number"))
+	kind := q.Get("kind")
+	if err != nil || number < 1 || (kind != advice.FixKindRule && kind != advice.FixKindIssue) || strings.TrimSpace(q.Get("repository")) == "" {
+		refuse(w, http.StatusBadRequest, "bad_query")
+		return
+	}
+	repo := s.adviceFixRepository(s.Cfg.Current(), w, r, p, q.Get("repository"))
+	if repo == "" {
+		return
+	}
+	f := s.fixForgeOf(repo)
+	if f == nil {
+		reply(w, http.StatusServiceUnavailable, ruleRefusal{Error: "no_connection", Message: "Maku's GitHub App cannot read this repository."})
+		return
+	}
+	out, err := fixState(r.Context(), f, kind, number)
+	if err != nil {
+		if s.Log != nil {
+			s.Log.WarnContext(r.Context(), "advice fix state unread", "repository", repo, "number", number, "err", err)
+		}
+		reply(w, http.StatusServiceUnavailable, ruleRefusal{Error: "state_unavailable", Message: "GitHub could not be read right now. Try again in a moment."})
+		return
+	}
+	reply(w, http.StatusOK, out)
+}
+
+func fixState(ctx context.Context, f fixForge, kind string, number int) (adviceFixStateResponse, error) {
+	if kind == advice.FixKindRule {
+		pr, err := f.PullRequest(ctx, number)
+		switch {
+		case err != nil:
+			return adviceFixStateResponse{}, err
+		case pr.State == "MERGED":
+			return adviceFixStateResponse{State: fixDone, At: pr.MergedAt}, nil
+		case pr.State == "CLOSED":
+			return adviceFixStateResponse{State: fixClosed, At: pr.ClosedAt}, nil
+		}
+		return adviceFixStateResponse{State: fixOpen}, nil
+	}
+	i, err := f.IssueState(ctx, number)
+	switch {
+	case err != nil:
+		return adviceFixStateResponse{}, err
+	case i.Closed && i.Reason == "completed":
+		return adviceFixStateResponse{State: fixDone, At: i.ClosedAt}, nil
+	case i.Closed || i.Gone:
+		return adviceFixStateResponse{State: fixClosed, At: i.ClosedAt}, nil
+	}
+	return adviceFixStateResponse{State: fixOpen}, nil
+}
--- a/internal/factory/api/server.go
+++ b/internal/factory/api/server.go
@@ -17,6 +17,7 @@ import (
 	"regexp"
 	"slices"
 	"strings"
+	"sync"
 	"time"
 
 	corev1 "k8s.io/api/core/v1"
@@ -211,6 +212,8 @@ type Server struct {
 	SkillSources func(ctx context.Context, repository string) *skillsource.Resolver
 	// forgeReads is forge_read's per-(run, target) answer cache (forgeReadTTL).
 	forgeReads *forgeReadCache
+	// fixMu holds one repository-fix issue at a time: two presses at once would each file one.
+	fixMu sync.Mutex
 }
 
 // SlackLinkReader is the broker's self-serve link records: the ZITADEL sub a Slack user linked;
@@ -342,6 +345,7 @@ func (s *Server) Handler() http.Handler {
 		mux.HandleFunc("POST /v1/rules", s.proposeRule)
 	}
 	mux.HandleFunc(AdviceFixesRoute, s.sendAdviceFix)
+	mux.HandleFunc(AdviceFixStateRoute, s.adviceFixState)
 	mux.HandleFunc(CapabilitiesRoute, s.capabilityAction)
 	mux.HandleFunc(PendingCapabilitiesRoute, s.pendingCapabilities)
 	mux.HandleFunc(CapabilityEventsRoute, s.capabilityEvent)
````

- [ ] **Step 6: Run the tests again**

```bash
go vet ./... && go test -count=1 ./internal/advice ./internal/factory/api ./internal/factory/rulebook
```

Expected: every test passes.

- [ ] **Step 7: Commit**

```bash
git add internal/advice internal/factory
git commit -m "fix(factory): a repository fix is filed once, and its state can be read"
```

## Task 5: A repository's fixes: listed there, sent once, followed on GitHub

The largest task. The four parts depend on each other, so the tests pass only after the last one.

**Files:**
- Modify: `internal/advice/impact.go`
- Test: `internal/advice/impact_test.go`
- Modify: `internal/advice/signal.go`
- Modify: `internal/humanapi/advice.go`
- Modify: `internal/humanapi/advice_fixes.go`
- Test: `internal/humanapi/advice_fixes_test.go`
- Test: `internal/humanapi/advice_test.go`
- Modify: `internal/metrics/metrics.go`
- Modify: `internal/runrequest/advice_fixes.go`
- Test: `internal/runrequest/advice_fixes_test.go`
- Modify: `internal/store/advice_fixes.go`
- Test: `internal/store/advice_fixes_test.go`

**Interfaces:**
- Consumes: `advice.MaxFixTasks`, `Fix.Text`, and the factory's state route from Task 4
- Produces: `advice.Counts`, `advice.ImpactLine`, `advice.Countable()`; `(*Store).RecurringPains(ctx, principal, repository, since, threshold)`, `PainWindowCounts`, `SettleAdviceFix`, `RecordAdviceFixAfter`; `runrequest.Factory.AdviceFixState`; in `humanapi`, `adviceRepository(ctx, w, r, p, repo) (maintainer, ok bool)` and `settleFixes(ctx, p, fixes)`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/advice/impact_test.go
+++ b/internal/advice/impact_test.go
@@ -3,69 +3,35 @@
 package advice
 
 import (
-	"strings"
 	"testing"
 	"time"
 )
 
-func TestHelped(t *testing.T) {
+func TestImpactLineGivesCountsAndNoVerdict(t *testing.T) {
 	for name, tc := range map[string]struct {
-		bp, bt, ap, at int
-		want           bool
+		before, after Counts
+		want          string
 	}{
-		"improved rate":              {5, 14, 2, 11, true},
-		"zero pain after":            {3, 10, 0, 5, true},
-		"equal counts":               {3, 10, 3, 10, false},
-		"equal rate different total": {2, 10, 4, 20, false},
-		"worse rate":                 {2, 10, 4, 10, false},
-		"zero before pain":           {0, 10, 0, 10, false},
-		"zero after total":           {5, 14, 0, 0, false},
-		"zero before total":          {3, 0, 1, 10, false},
-		"negative after pain":        {3, 10, -1, 10, false},
+		"both counts":                    {Counts{5, 14}, Counts{4, 20}, "Off course: 5 of 14 finished tasks before, 4 of 20 after."},
+		"a small count is not given":     {Counts{3, 10}, Counts{1, 20}, "Off course: 3 of 10 finished tasks before, fewer than 3 of 20 after."},
+		"none reads like one or two":     {Counts{3, 10}, Counts{0, 20}, "Off course: 3 of 10 finished tasks before, fewer than 3 of 20 after."},
+		"too few tasks since":            {Counts{3, 10}, Counts{2, 2}, "Off course: 3 of 10 finished tasks before. Too few finished tasks since to compare."},
+		"no count kept from the sending": {Counts{}, Counts{1, 20}, ""},
 	} {
 		t.Run(name, func(t *testing.T) {
-			if got := Helped(tc.bp, tc.bt, tc.ap, tc.at); got != tc.want {
-				t.Errorf("Helped(%d,%d,%d,%d) = %v, want %v", tc.bp, tc.bt, tc.ap, tc.at, got, tc.want)
+			if got := ImpactLine(OffCourse, tc.before, tc.after); got != tc.want {
+				t.Fatalf("got  %q\nwant %q", got, tc.want)
 			}
 		})
 	}
 }
 
-func TestFormatImpactUsesCountsNeverPercentages(t *testing.T) {
-	got := FormatImpact(OffCourse, 5, 14, 2, 11)
-	want := "Off course: 5 of 14 tasks before, 2 of 11 after."
-	if got != want {
-		t.Fatalf("FormatImpact improved = %q, want %q", got, want)
+func TestImpactDue(t *testing.T) {
+	merged := time.Date(2027, 1, 5, 12, 0, 0, 0, time.UTC)
+	if ImpactDue(merged, merged.Add(ImpactWindow-time.Hour)) {
+		t.Error("counted before its days are over")
 	}
-	if strings.Contains(got, "%") {
-		t.Errorf("FormatImpact must never use percentages: %q", got)
-	}
-
-	noChange := FormatImpact(OffCourse, 5, 14, 5, 14)
-	if !strings.Contains(noChange, "no change") || !strings.Contains(noChange, "5 of 14") || strings.Contains(noChange, "%") {
-		t.Fatalf("FormatImpact equal = %q", noChange)
-	}
-
-	worse := FormatImpact(HardToReview, 2, 10, 4, 10)
-	if !strings.Contains(worse, "no change") || !strings.Contains(worse, "Hard to review: 2 of 10 tasks before, 4 of 10 after") || strings.Contains(worse, "%") {
-		t.Fatalf("FormatImpact worse = %q", worse)
-	}
-
-	imp := MeasureImpact(NotDone, 4, 12, 1, 10)
-	if !imp.Helped || imp.Summary != "Not really done: 4 of 12 tasks before, 1 of 10 after." {
-		t.Fatalf("MeasureImpact = %+v", imp)
-	}
-}
-
-func TestImpactReady(t *testing.T) {
-	merged := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
-	if ImpactReady(time.Time{}, merged.Add(40*24*time.Hour)) {
-		t.Error("zero mergedAt should not be ready")
-	}
-	if ImpactReady(merged, merged.Add(29*24*time.Hour+23*time.Hour)) {
-		t.Error("under 30 days should not be ready")
-	}
-	if !ImpactReady(merged, merged.Add(30*24*time.Hour)) {
-		t.Error("at 30 days should be ready")
+	if !ImpactDue(merged, merged.Add(ImpactWindow)) {
+		t.Error("not counted once its days are over")
 	}
 }
--- a/internal/humanapi/advice_fixes_test.go
+++ b/internal/humanapi/advice_fixes_test.go
@@ -5,7 +5,10 @@ package humanapi
 import (
 	"context"
 	"encoding/json"
+	"errors"
+	"fmt"
 	"net/http"
+	"slices"
 	"strings"
 	"testing"
 	"time"
@@ -17,22 +20,34 @@ import (
 )
 
 type fakeAdviceFixSender struct {
-	reqs []runrequest.AdviceFixRequest
-	res  runrequest.AdviceFixResult
-	err  error
+	reqs   []runrequest.AdviceFixRequest
+	res    runrequest.AdviceFixResult
+	err    error
+	asked  []string // "kind number" of each state read
+	state  runrequest.AdviceFixState
+	unread bool // the state cannot be read
 }
 
 func (f *fakeAdviceFixSender) SendAdviceFix(_ context.Context, _ string, in runrequest.AdviceFixRequest) (runrequest.AdviceFixResult, error) {
 	f.reqs = append(f.reqs, in)
-	if f.err != nil {
-		return runrequest.AdviceFixResult{}, f.err
+	return f.res, f.err
+}
+
+func (f *fakeAdviceFixSender) AdviceFixState(_ context.Context, _, _, kind string, number int) (runrequest.AdviceFixState, error) {
+	f.asked = append(f.asked, fmt.Sprint(kind, " ", number))
+	if f.unread {
+		return runrequest.AdviceFixState{}, errors.New("GitHub is down")
 	}
-	return f.res, nil
+	return f.state, nil
 }
 
+// setupAdviceFixes is a broker on acme/web, which maint and maint2 maintain and dev1, dev2 and reader read.
 func setupAdviceFixes(t *testing.T, st *fakeAdvice, sender AdviceFixSender, now time.Time) env {
 	t.Helper()
 	return setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
+		w := world(map[string][]string{"acme/web": {"dev1", "dev2", "reader", "maint", "maint2"}})
+		w.writes = map[string][]string{"acme/web": {"maint", "maint2"}}
+		w.gate(s)
 		s.Humans = tokenAuth{}
 		s.Advice = st
 		s.AdviceEntries = mustCatalogue(t)
@@ -41,154 +56,207 @@ func setupAdviceFixes(t *testing.T, st *fakeAdvice, sender AdviceFixSender, now
 	})
 }
 
-func seedRecurringOffCourse(st *fakeAdvice, now time.Time) {
+// repeat records that each of who had tasks with pain on acme/web, two days before now.
+func repeat(st *fakeAdvice, now time.Time, pain string, who ...string) {
 	st.mu.Lock()
 	defer st.mu.Unlock()
-	for _, r := range []struct {
-		principal, room string
-	}{
-		{"human:dev1", "a2b3c4d5"},
-		{"human:dev1", "b2c3d4e5"},
-		{"human:dev2", "c2d3e4f5"},
-	} {
-		st.answers[r.principal+"|"+r.room] = fakeAdviceRow{
-			AdviceAnswer: store.AdviceAnswer{Answer: advice.OffCourse},
-			repository:   "acme/web",
-			askedAt:      now.Add(-2 * 24 * time.Hour),
-		}
+	for i, user := range who {
+		st.answers[fmt.Sprintf("human:%s|%s%c", user, "a2b3c4d", 'a'+i)] = fakeAdviceRow{
+			AdviceAnswer: store.AdviceAnswer{Answer: pain}, repository: "acme/web", askedAt: now.Add(-48 * time.Hour)}
 	}
 }
 
-func TestAdviceFixesEligibilityAnonymityAndSend(t *testing.T) {
+func listFixes(t *testing.T, e env, user string) []adviceFixView {
+	t.Helper()
+	code, body := doReq(t, e, http.MethodGet, "/api/advice/fixes?repository=Acme/Web", "", header(user))
+	if code != http.StatusOK {
+		t.Fatalf("%s lists: %d %s", user, code, body)
+	}
+	if strings.Contains(body, "human:") || strings.Contains(body, "dev1") || strings.Contains(body, "dev2") {
+		t.Fatalf("the list names a person: %s", body)
+	}
+	var out struct {
+		Fixes []adviceFixView `json:"fixes"`
+	}
+	if err := json.Unmarshal([]byte(body), &out); err != nil {
+		t.Fatal(err)
+	}
+	return out.Fixes
+}
+
+func actOnFix(t *testing.T, e env, user, fix, act string) (int, string) {
+	t.Helper()
+	return doReq(t, e, http.MethodPost, "/api/advice/fixes", fmt.Sprintf(`{"repository":"acme/web","fixId":%q,"act":%q}`, fix, act), header(user))
+}
+
+func TestAFixIsForThePeopleItCameFromUntilItIsSent(t *testing.T) {
 	now := time.Now().UTC().Truncate(time.Second)
 	st := newFakeAdvice()
-	seedRecurringOffCourse(st, now)
-	sender := &fakeAdviceFixSender{
-		res: runrequest.AdviceFixResult{URL: "https://github.com/acme/web/pull/57", Kind: advice.FixKindRule},
-	}
+	st.counted = store.PainCounts{Pain: 3, Total: 10}
+	repeat(st, now, advice.OffCourse, "dev1", "dev1", "maint")
+	sender := &fakeAdviceFixSender{state: runrequest.AdviceFixState{State: runrequest.AdviceFixOpen},
+		res: runrequest.AdviceFixResult{URL: "https://github.com/acme/web/pull/57", Kind: advice.FixKindRule}}
 	e := setupAdviceFixes(t, st, sender, now)
+	rule, _ := advice.FixByID("agents-scope")
 
-	// dev1 and dev2 each had >=1 of the 3 recurring tasks; dev3 had none.
-	code, body := doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("dev1"))
-	if code != http.StatusOK || !strings.Contains(body, `"fixId":"agents-scope"`) || !strings.Contains(body, `"taskCount":3`) {
-		t.Fatalf("dev1 list: %d %s", code, body)
+	for user, dismisses := range map[string]bool{"dev1": false, "maint": true} {
+		got := listFixes(t, e, user)
+		if len(got) != 1 || got[0].FixID != rule.ID || got[0].State != "open" || got[0].TaskCount != 3 || got[0].Text != rule.RuleText || got[0].CanDismiss != dismisses {
+			t.Fatalf("%s sees %+v", user, got)
+		}
 	}
-	for _, forbidden := range []string{"dev1", "dev2", "human:", "askedBy", "sentBy"} {
-		if strings.Contains(body, forbidden) {
-			t.Errorf("fix list leaked %q: %s", forbidden, body)
+	for _, user := range []string{"dev2", "maint2"} { // Q11: not involved, not told, not even a maintainer
+		if got := listFixes(t, e, user); len(got) != 0 {
+			t.Fatalf("%s sees %+v before it is sent", user, got)
+		}
+		if code, _ := actOnFix(t, e, user, rule.ID, "send"); code != http.StatusForbidden {
+			t.Fatalf("%s sends: %d, want 403", user, code)
 		}
 	}
-	code, body = doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("dev3"))
-	if code != http.StatusOK || strings.TrimSpace(body) != `{"fixes":[]}` {
-		t.Fatalf("dev3 should see no fixes: %d %s", code, body)
+	if code, _ := doReq(t, e, http.MethodGet, "/api/advice/fixes?repository=acme/web", "", header("dev3")); code != http.StatusForbidden {
+		t.Fatalf("someone who cannot read the repository: %d, want 403", code)
 	}
-	// dev3 cannot send or dismiss the fix.
-	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/fixes", `{"repository":"acme/web","fixId":"agents-scope","act":"send"}`, header("dev3")); code != http.StatusForbidden {
-		t.Fatalf("dev3 send = %d, want 403", code)
+	if code, _ := doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("dev1")); code != http.StatusBadRequest {
+		t.Fatalf("no repository: %d, want 400", code)
 	}
 
-	// dev2 sends the fix -> opens anonymous PR through factory and persists sent state.
-	code, body = doReq(t, e, http.MethodPost, "/api/advice/fixes", `{"repository":"acme/web","fixId":"agents-scope","act":"send"}`, header("dev2"))
-	if code != http.StatusOK || !strings.Contains(body, `"url":"https://github.com/acme/web/pull/57"`) || !strings.Contains(body, `"kind":"rule"`) {
-		t.Fatalf("dev2 send = %d %s", code, body)
+	for range 2 { // the second press sends nothing
+		if code, body := actOnFix(t, e, "dev1", rule.ID, "send"); code != http.StatusOK || strings.TrimSpace(body) != `{"status":"sent","kind":"rule","url":"https://github.com/acme/web/pull/57"}` {
+			t.Fatalf("send = %d %s", code, body)
+		}
 	}
 	if len(sender.reqs) != 1 || sender.reqs[0].TaskCount != 3 || len(sender.reqs[0].RoomIDs) != 3 {
-		t.Fatalf("factory reqs = %+v", sender.reqs)
+		t.Fatalf("sent %+v", sender.reqs)
 	}
-
-	// Sending again is idempotent: returns cached URL without calling factory again.
-	code, body = doReq(t, e, http.MethodPost, "/api/advice/fixes", `{"repository":"acme/web","fixId":"agents-scope","act":"send"}`, header("dev1"))
-	if code != http.StatusOK || !strings.Contains(body, `"url":"https://github.com/acme/web/pull/57"`) || len(sender.reqs) != 1 {
-		t.Fatalf("repeat send = %d %s, reqs=%d", code, body, len(sender.reqs))
+	if f := st.fixes["acme/web|agents-scope"]; f.BeforePain != 3 || f.BeforeTotal != 10 {
+		t.Fatalf("counts before = %+v", f)
+	}
+	if w := st.windows; len(w) != 1 || !w[0].Start.Equal(now.Add(-advice.ImpactWindow)) || !w[0].End.Equal(now) || !slices.Contains(w[0].Nobody, "routine") {
+		t.Fatalf("counted %+v", w)
+	}
+	for _, user := range []string{"dev2", "maint2"} { // sent: on GitHub, so every reader sees it
+		if got := listFixes(t, e, user); len(got) != 1 || got[0].State != "sent" || got[0].URL == "" || got[0].TaskCount != 0 || got[0].CanDismiss {
+			t.Fatalf("%s sees %+v once it is sent", user, got)
+		}
 	}
 }
 
-func TestAdviceFixesDismissAndImpactAndReplaceFirst(t *testing.T) {
-	now := time.Now().UTC().Truncate(time.Second)
+func TestAFixLinksTheLatestTasksAndCountsThemAll(t *testing.T) {
+	now := time.Now().UTC()
 	st := newFakeAdvice()
-	seedRecurringOffCourse(st, now)
-
-	// Also seed a recurring hard_to_review pain on the same repo, and a merged unhelpful off_course rule.
-	mergedAt := now.Add(-35 * 24 * time.Hour)
-	st.mu.Lock()
-	for _, room := range []string{"d2e3f4a5", "e2f3a4b5", "f2a3b4c5"} {
-		st.answers["human:dev1|"+room] = fakeAdviceRow{
-			AdviceAnswer: store.AdviceAnswer{Answer: advice.HardToReview},
-			repository:   "acme/web",
-			askedAt:      now.Add(-1 * 24 * time.Hour),
-		}
+	repeat(st, now, advice.OffCourse, slices.Repeat([]string{"dev1"}, 25)...)
+	sender := &fakeAdviceFixSender{res: runrequest.AdviceFixResult{URL: "https://github.com/acme/web/pull/57", Kind: advice.FixKindRule}}
+	if code, body := actOnFix(t, setupAdviceFixes(t, st, sender, now), "dev1", "agents-scope", "send"); code != http.StatusOK {
+		t.Fatalf("send = %d %s", code, body)
 	}
-	st.fixes["acme/web|agents-scope"] = store.AdviceFix{
-		Repository:  "acme/web",
-		FixID:       "agents-scope",
-		Pain:        advice.OffCourse,
-		Kind:        advice.FixKindRule,
-		State:       "merged",
-		URL:         "https://github.com/acme/web/pull/40",
-		MergedAt:    &mergedAt,
-		BeforePain:  5,
-		BeforeTotal: 14,
-		AfterPain:   5,
-		AfterTotal:  14, // no change -> unhelpful!
-		UpdatedAt:   mergedAt,
-	}
-	st.mu.Unlock()
-
-	sender := &fakeAdviceFixSender{
-		res: runrequest.AdviceFixResult{URL: "https://github.com/acme/web/pull/60", Kind: advice.FixKindRule},
+	if got := sender.reqs[0]; got.TaskCount != 25 || len(got.RoomIDs) != advice.MaxFixTasks {
+		t.Fatalf("sent %d tasks, %d links", got.TaskCount, len(got.RoomIDs))
 	}
-	e := setupAdviceFixes(t, st, sender, now)
+}
 
-	// GET /api/advice/fixes shows the 30-day before/after impact with counts and "no change".
-	code, body := doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("dev1"))
-	if code != http.StatusOK {
-		t.Fatalf("list = %d %s", code, body)
+func TestOnlyAMaintainerDismissesAFixAndForEveryone(t *testing.T) {
+	now := time.Now().UTC()
+	st := newFakeAdvice()
+	repeat(st, now, advice.NotDone, "dev1", "maint", "maint")
+	sender := &fakeAdviceFixSender{}
+	e := setupAdviceFixes(t, st, sender, now)
+	if code, _ := actOnFix(t, e, "dev1", "declared-checks", "dismiss"); code != http.StatusForbidden {
+		t.Fatalf("a developer dismisses: %d, want 403", code)
 	}
-	var resp struct {
-		Fixes []adviceFixView `json:"fixes"`
+	if code, _ := actOnFix(t, e, "maint", "declared-checks", "dismiss"); code != http.StatusNoContent {
+		t.Fatalf("a maintainer dismisses: %d, want 204", code)
 	}
-	if err := json.Unmarshal([]byte(body), &resp); err != nil {
-		t.Fatal(err)
+	if got := listFixes(t, e, "dev1"); len(got) != 0 {
+		t.Fatalf("still listed: %+v", got)
 	}
-	var sawImpact bool
-	for _, f := range resp.Fixes {
-		if f.FixID == "agents-scope" && f.Impact != nil {
-			sawImpact = true
-			if f.Impact.Helped || !strings.Contains(f.Impact.Summary, "no change") || strings.Contains(f.Impact.Summary, "%") {
-				t.Fatalf("unexpected impact: %+v", f.Impact)
-			}
-		}
+	// Their page was open: Send tells them why, and sends nothing.
+	if code, body := actOnFix(t, e, "dev1", "declared-checks", "send"); code != http.StatusConflict || !strings.Contains(body, "dismissed") || len(sender.reqs) != 0 {
+		t.Fatalf("send after a dismissal = %d %s", code, body)
+	}
+}
+
+func TestARuleTheRepositoryHasIsNotReportedAsSent(t *testing.T) {
+	now := time.Now().UTC()
+	st := newFakeAdvice()
+	repeat(st, now, advice.OffCourse, "dev1", "dev1", "dev1")
+	e := setupAdviceFixes(t, st, &fakeAdviceFixSender{res: runrequest.AdviceFixResult{Kind: advice.FixKindRule, Status: "already_merged"}}, now)
+	if code, body := actOnFix(t, e, "dev1", "agents-scope", "send"); code != http.StatusOK || strings.TrimSpace(body) != `{"status":"already","kind":"rule"}` {
+		t.Fatalf("send = %d %s", code, body)
 	}
-	if !sawImpact {
-		t.Fatalf("expected impact on merged agents-scope fix: %s", body)
+	if got := listFixes(t, e, "dev1"); len(got) != 0 {
+		t.Fatalf("still suggested: %+v", got)
 	}
+}
 
-	// Sending the hard_to_review rule fix passes the unhelpful agents-scope rule text in ReplaceFirst (R12).
-	code, _ = doReq(t, e, http.MethodPost, "/api/advice/fixes", `{"repository":"acme/web","fixId":"agents-small-diffs","act":"send"}`, header("dev1"))
-	if code != http.StatusOK || len(sender.reqs) != 1 {
-		t.Fatalf("send hard_to_review = %d, reqs=%+v", code, sender.reqs)
+func TestAFailedSendSaysWhyAndRecordsNothing(t *testing.T) {
+	now := time.Now().UTC()
+	st := newFakeAdvice()
+	repeat(st, now, advice.OffCourse, "dev1", "dev1", "dev1")
+	sender := &fakeAdviceFixSender{err: &runrequest.RuleRefusedError{Status: http.StatusServiceUnavailable, Reason: "no_connection", Message: "Maku's GitHub App cannot write to this repository."}}
+	e := setupAdviceFixes(t, st, sender, now)
+	if code, body := actOnFix(t, e, "dev1", "agents-scope", "send"); code != http.StatusServiceUnavailable || !strings.Contains(body, "cannot write") {
+		t.Fatalf("send = %d %s", code, body)
 	}
-	unhelpfulFix, _ := advice.FixByID("agents-scope")
-	if len(sender.reqs[0].ReplaceFirst) != 1 || sender.reqs[0].ReplaceFirst[0] != unhelpfulFix.RuleText {
-		t.Fatalf("ReplaceFirst = %v, want [%q]", sender.reqs[0].ReplaceFirst, unhelpfulFix.RuleText)
+	if got := listFixes(t, e, "dev1"); len(got) != 1 || got[0].State != "open" {
+		t.Fatalf("after a failed send: %+v", got)
 	}
+}
 
-	// Dismissing another recurring pain (stopped) hides it from the list.
-	st.mu.Lock()
-	for _, room := range []string{"g2a3b4c5", "h2a3b4c5", "j2a3b4c5"} {
-		st.answers["human:dev1|"+room] = fakeAdviceRow{
-			AdviceAnswer: store.AdviceAnswer{Answer: advice.Stopped},
-			repository:   "acme/web",
-			askedAt:      now.Add(-1 * 24 * time.Hour),
-		}
+func TestAMergedFixGivesCountsOnceItsDaysAreOver(t *testing.T) {
+	now := time.Now().UTC().Truncate(time.Second)
+	for name, tc := range map[string]struct {
+		merged time.Duration // before now
+		want   string
+		listed bool
+	}{
+		"just merged":            {24 * time.Hour, "", true},
+		"30 days later":          {31 * 24 * time.Hour, "Off course: 3 of 10 finished tasks before, fewer than 3 of 20 after.", true},
+		"90 days later, it goes": {90 * 24 * time.Hour, "", false},
+	} {
+		t.Run(name, func(t *testing.T) {
+			st := newFakeAdvice()
+			st.counted = store.PainCounts{Pain: 1, Total: 20}
+			st.fixes["acme/web|agents-scope"] = store.AdviceFix{Repository: "acme/web", FixID: "agents-scope", Pain: advice.OffCourse, Kind: advice.FixKindRule,
+				State: "sent", URL: "https://github.com/acme/web/pull/40", BeforePain: 3, BeforeTotal: 10}
+			sender := &fakeAdviceFixSender{state: runrequest.AdviceFixState{State: runrequest.AdviceFixDone, At: now.Add(-tc.merged)}}
+			e := setupAdviceFixes(t, st, sender, now)
+			for range 2 { // counted once, and GitHub asked once: the second visit reads what was kept
+				got := listFixes(t, e, "reader")
+				if !tc.listed {
+					if len(got) != 0 {
+						t.Fatalf("still listed: %+v", got)
+					}
+					continue
+				}
+				if len(got) != 1 || got[0].State != "merged" || got[0].MergedAt == nil || got[0].Outcome != tc.want {
+					t.Fatalf("listed %+v, want outcome %q", got, tc.want)
+				}
+			}
+			if !slices.Equal(sender.asked, []string{"rule 40"}) || len(st.windows) > 1 {
+				t.Fatalf("asked GitHub %v, counted %d times", sender.asked, len(st.windows))
+			}
+		})
 	}
-	st.mu.Unlock()
-	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/fixes", `{"repository":"acme/web","fixId":"budget-scoping","act":"dismiss"}`, header("dev1")); code != http.StatusNoContent {
-		t.Fatalf("dismiss = %d, want 204", code)
+}
+
+func TestAFixClosedOnGitHubIsNoLongerSuggested(t *testing.T) {
+	now := time.Now().UTC()
+	st := newFakeAdvice()
+	repeat(st, now, advice.NotDone, "dev1", "dev1", "dev1")
+	sent := store.AdviceFix{Repository: "acme/web", FixID: "declared-checks", Pain: advice.NotDone, Kind: advice.FixKindIssue,
+		State: "sent", URL: "https://github.com/acme/web/issues/91"}
+	st.fixes["acme/web|declared-checks"] = sent
+	sender := &fakeAdviceFixSender{unread: true}
+	e := setupAdviceFixes(t, st, sender, now)
+	if got := listFixes(t, e, "dev1"); len(got) != 1 || got[0].State != "sent" {
+		t.Fatalf("GitHub unread: %+v, want it still sent", got)
 	}
-	_, body = doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("dev1"))
-	if strings.Contains(body, `"budget-scoping"`) {
-		t.Fatalf("dismissed fix still listed: %s", body)
+	sender.unread, sender.state = false, runrequest.AdviceFixState{State: runrequest.AdviceFixClosed, At: now}
+	if got := listFixes(t, e, "dev1"); len(got) != 0 {
+		t.Fatalf("closed, still listed: %+v", got)
+	}
+	if f := st.fixes["acme/web|declared-checks"]; f.State != "dismissed" || !slices.Equal(sender.asked, []string{"issue 91", "issue 91"}) {
+		t.Fatalf("recorded %+v, asked %v", f, sender.asked)
 	}
 }
 
@@ -200,46 +268,3 @@ func TestAdviceFixesDisabledReturns404(t *testing.T) {
 		}
 	}
 }
-
-func TestAdviceFixesMaintainerSeesMergedImpactWithoutBeingInRecurringTasks(t *testing.T) {
-	now := time.Now().UTC().Truncate(time.Second)
-	mergedAt := now.Add(-31 * 24 * time.Hour)
-	st := newFakeAdvice()
-	st.mu.Lock()
-	st.fixes["acme/web|agents-scope"] = store.AdviceFix{
-		Repository:  "acme/web",
-		FixID:       "agents-scope",
-		Pain:        advice.OffCourse,
-		Kind:        advice.FixKindRule,
-		State:       "merged",
-		URL:         "https://github.com/acme/web/pull/40",
-		MergedAt:    &mergedAt,
-		BeforePain:  5,
-		BeforeTotal: 14,
-		AfterPain:   2,
-		AfterTotal:  11,
-		UpdatedAt:   mergedAt,
-	}
-	st.mu.Unlock()
-
-	e := setup(t, func(s *Server, _ *fanout.Hub, _ *hubView) {
-		w := world(map[string][]string{"acme/web": {"maint", "reader"}})
-		w.writes = map[string][]string{"acme/web": {"maint"}}
-		w.gate(s)
-		s.Humans = tokenAuth{}
-		s.Advice = st
-		s.AdviceEntries = mustCatalogue(t)
-		s.Now = func() time.Time { return now }
-	})
-
-	// Maintainer sees the 30-day before/after impact with counts, never percentages.
-	code, body := doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("maint"))
-	if code != http.StatusOK || !strings.Contains(body, `"Off course: 5 of 14 tasks before, 2 of 11 after."`) || !strings.Contains(body, `"helped":true`) {
-		t.Fatalf("maintainer list = %d %s", code, body)
-	}
-	// Reader without write access and without recurring tasks sees nothing.
-	code, body = doReq(t, e, http.MethodGet, "/api/advice/fixes", "", header("reader"))
-	if code != http.StatusOK || strings.TrimSpace(body) != `{"fixes":[]}` {
-		t.Fatalf("reader list = %d %s", code, body)
-	}
-}
--- a/internal/humanapi/advice_test.go
+++ b/internal/humanapi/advice_test.go
@@ -30,6 +30,8 @@ type fakeAdvice struct {
 	tips    map[string]store.Tip         // key: principal|repo|entry
 	prefs   map[string]store.AdvicePrefs // key: principal
 	fixes   map[string]store.AdviceFix   // key: repo|fixId
+	counted store.PainCounts             // what PainWindowCounts answers
+	windows []store.PainWindow           // what it was asked
 }
 
 func newFakeAdvice() *fakeAdvice {
@@ -113,7 +115,7 @@ func (f *fakeAdvice) RecordAdviceRepository(_ context.Context, principal, room,
 	return nil
 }
 
-func (f *fakeAdvice) RecurringPains(_ context.Context, principal string, since time.Time, threshold int) ([]store.RecurringPain, error) {
+func (f *fakeAdvice) RecurringPains(_ context.Context, principal, repository string, since time.Time, threshold int) ([]store.RecurringPain, error) {
 	f.mu.Lock()
 	defer f.mu.Unlock()
 	type groupKey struct{ repo, pain string }
@@ -123,7 +125,7 @@ func (f *fakeAdvice) RecurringPains(_ context.Context, principal string, since t
 	}
 	groups := map[groupKey]*group{}
 	for k, row := range f.answers {
-		if row.repository == "" || row.askedAt.Before(since) {
+		if row.repository == "" || repository != "" && row.repository != repository || row.askedAt.Before(since) {
 			continue
 		}
 		switch row.Answer {
@@ -188,18 +190,6 @@ func (f *fakeAdvice) AdviceFixByKey(_ context.Context, repository, fixID string)
 	return fix, ok, nil
 }
 
-func (f *fakeAdvice) MergedAdviceFixes(_ context.Context) ([]store.AdviceFix, error) {
-	f.mu.Lock()
-	defer f.mu.Unlock()
-	var out []store.AdviceFix
-	for _, fix := range f.fixes {
-		if fix.State == "merged" {
-			out = append(out, fix)
-		}
-	}
-	return out, nil
-}
-
 func (f *fakeAdvice) RecordAdviceFixSent(_ context.Context, fix store.AdviceFix, now time.Time) error {
 	f.mu.Lock()
 	defer f.mu.Unlock()
@@ -236,26 +226,38 @@ func (f *fakeAdvice) DismissAdviceFix(_ context.Context, repository, fixID, pain
 	return nil
 }
 
-func (f *fakeAdvice) PainWindowCounts(_ context.Context, repository, pain string, start, end time.Time) (store.PainCounts, error) {
+func (f *fakeAdvice) SettleAdviceFix(_ context.Context, repository, fixID, state string, at time.Time) (bool, error) {
 	f.mu.Lock()
 	defer f.mu.Unlock()
-	repo := strings.ToLower(repository)
-	painRooms := map[string]bool{}
-	totalRooms := map[string]bool{}
-	for k, row := range f.answers {
-		if row.repository != repo || row.askedAt.Before(start) || !row.askedAt.Before(end) {
-			continue
-		}
-		if row.Answer == "" || row.Answer == answerClosed {
-			continue
-		}
-		_, roomID, _ := strings.Cut(k, "|")
-		totalRooms[roomID] = true
-		if row.Answer == pain {
-			painRooms[roomID] = true
-		}
+	k := repository + "|" + fixID
+	fix, ok := f.fixes[k]
+	if !ok || fix.State != "sent" {
+		return false, nil
 	}
-	return store.PainCounts{Pain: len(painRooms), Total: len(totalRooms)}, nil
+	fix.State, fix.UpdatedAt = state, at
+	if state == "merged" {
+		fix.MergedAt = &at
+	}
+	f.fixes[k] = fix
+	return true, nil
+}
+
+func (f *fakeAdvice) RecordAdviceFixAfter(_ context.Context, repository, fixID string, after store.PainCounts) error {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	k := repository + "|" + fixID
+	fix := f.fixes[k]
+	fix.AfterPain, fix.AfterTotal = after.Pain, after.Total
+	f.fixes[k] = fix
+	return nil
+}
+
+// PainWindowCounts answers counted, once per window asked for.
+func (f *fakeAdvice) PainWindowCounts(_ context.Context, w store.PainWindow) (store.PainCounts, error) {
+	f.mu.Lock()
+	defer f.mu.Unlock()
+	f.windows = append(f.windows, w)
+	return f.counted, nil
 }
 
 func (f *fakeAdvice) OfferTip(_ context.Context, t store.Tip) (bool, error) {
--- a/internal/runrequest/advice_fixes_test.go
+++ b/internal/runrequest/advice_fixes_test.go
@@ -9,6 +9,7 @@ import (
 	"net/http/httptest"
 	"slices"
 	"testing"
+	"time"
 )
 
 func TestSendAdviceFix(t *testing.T) {
@@ -25,11 +26,10 @@ func TestSendAdviceFix(t *testing.T) {
 
 	f := Factory{URL: srv.URL, HC: srv.Client()}
 	in := AdviceFixRequest{
-		Repository:   "o/r",
-		FixID:        "declared-checks",
-		TaskCount:    3,
-		RoomIDs:      []string{"aaaaaaaa", "bbbbbbbb", "cccccccc"},
-		ReplaceFirst: []string{"Old rule."},
+		Repository: "o/r",
+		FixID:      "declared-checks",
+		TaskCount:  3,
+		RoomIDs:    []string{"aaaaaaaa", "bbbbbbbb", "cccccccc"},
 	}
 	if _, err := f.SendAdviceFix(t.Context(), "", in); !errors.Is(err, ErrForbidden) {
 		t.Fatalf("no token: %v", err)
@@ -38,7 +38,7 @@ func TestSendAdviceFix(t *testing.T) {
 	if err != nil || res.Kind != "issue" || res.URL != "https://github.com/o/r/issues/91" || auth != "POST /v1/advice/fixes Bearer tok" {
 		t.Fatalf("res=%+v err=%v auth=%q", res, err, auth)
 	}
-	if got.Repository != in.Repository || got.FixID != in.FixID || got.TaskCount != in.TaskCount || !slices.Equal(got.RoomIDs, in.RoomIDs) || !slices.Equal(got.ReplaceFirst, in.ReplaceFirst) {
+	if got.Repository != in.Repository || got.FixID != in.FixID || got.TaskCount != in.TaskCount || !slices.Equal(got.RoomIDs, in.RoomIDs) {
 		t.Fatalf("body = %+v, want %+v", got, in)
 	}
 
@@ -48,3 +48,30 @@ func TestSendAdviceFix(t *testing.T) {
 		t.Fatalf("err = %v", err)
 	}
 }
+
+func TestAdviceFixState(t *testing.T) {
+	var asked string
+	status, answer := http.StatusOK, `{"state":"done","at":"2027-01-05T10:00:00Z"}`
+	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
+		asked = r.Method + " " + r.URL.RequestURI() + " " + r.Header.Get("Authorization")
+		w.WriteHeader(status)
+		_, _ = w.Write([]byte(answer))
+	}))
+	defer srv.Close()
+	f := Factory{URL: srv.URL, HC: srv.Client()}
+	got, err := f.AdviceFixState(t.Context(), "tok", "o/r", "issue", 91)
+	if err != nil || got.State != AdviceFixDone || !got.At.Equal(time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)) {
+		t.Fatalf("state = %+v %v", got, err)
+	}
+	if asked != "GET /v1/advice/fixes/state?kind=issue&number=91&repository=o%2Fr Bearer tok" {
+		t.Fatalf("asked %q", asked)
+	}
+	status, answer = http.StatusNotFound, `{"error":"not_found"}`
+	var refused *RuleRefusedError
+	if _, err := f.AdviceFixState(t.Context(), "tok", "o/r", "issue", 91); !errors.As(err, &refused) || refused.Status != http.StatusNotFound {
+		t.Fatalf("err = %v", err)
+	}
+	if _, err := f.AdviceFixState(t.Context(), "", "o/r", "issue", 91); !errors.Is(err, ErrForbidden) {
+		t.Fatalf("no token: %v", err)
+	}
+}
--- a/internal/store/advice_fixes_test.go
+++ b/internal/store/advice_fixes_test.go
@@ -3,10 +3,11 @@
 package store
 
 import (
-	"fmt"
 	"slices"
 	"testing"
 	"time"
+
+	"github.com/Smana/maku/internal/envelope"
 )
 
 func TestRecurringPainsAndPrivacy(t *testing.T) {
@@ -38,123 +39,150 @@ func TestRecurringPainsAndPrivacy(t *testing.T) {
 		}
 	}
 	forge(t, super, `UPDATE advice_answers SET asked_at = now() - interval '35 days' WHERE repository = 'acme/old'`)
+	forge(t, super, `UPDATE advice_answers SET asked_at = now() - interval '5 days' WHERE room_id = 'a2b3c4d5'`)
+	forge(t, super, `UPDATE advice_answers SET asked_at = now() - interval '9 days' WHERE room_id = 'c2d3e4f5'`)
 
 	since := now.Add(-30 * 24 * time.Hour)
-	alicePains, err := s.RecurringPains(ctx, "human:alice", since, 3)
+	alicePains, err := s.RecurringPains(ctx, "human:alice", "", since, 3)
 	if err != nil {
 		t.Fatal(err)
 	}
 	if len(alicePains) != 1 || alicePains[0].Repository != "acme/web" || alicePains[0].Pain != "off_course" || alicePains[0].Count != 3 {
 		t.Fatalf("alice recurring = %+v", alicePains)
 	}
-	if !slices.Equal(alicePains[0].RoomIDs, []string{"a2b3c4d5", "b2c3d4e5", "c2d3e4f5"}) {
-		t.Fatalf("alice rooms = %v", alicePains[0].RoomIDs)
+	if !slices.Equal(alicePains[0].RoomIDs, []string{"b2c3d4e5", "a2b3c4d5", "c2d3e4f5"}) {
+		t.Fatalf("alice rooms = %v, want the latest first", alicePains[0].RoomIDs)
+	}
+	if other, err := s.RecurringPains(ctx, "human:alice", "acme/api", since, 3); err != nil || len(other) != 0 {
+		t.Fatalf("another repository = %+v, %v", other, err)
 	}
 
-	bobPains, err := s.RecurringPains(ctx, "human:bob", since, 3)
+	bobPains, err := s.RecurringPains(ctx, "human:bob", "Acme/Web", since, 3)
 	if err != nil || len(bobPains) != 1 || bobPains[0].Count != 3 {
 		t.Fatalf("bob recurring = %+v, %v", bobPains, err)
 	}
 
 	// Carol had none of the three acme/web tasks and her acme/old tasks are outside the 30-day window.
-	carolPains, err := s.RecurringPains(ctx, "human:carol", since, 3)
+	carolPains, err := s.RecurringPains(ctx, "human:carol", "", since, 3)
 	if err != nil || len(carolPains) != 0 {
 		t.Fatalf("carol recurring = %+v, %v", carolPains, err)
 	}
 }
 
-func TestAdviceFixesLifecycleAndImpactCounts(t *testing.T) {
+func TestAdviceFixLifecycle(t *testing.T) {
 	ctx := t.Context()
 	s, _, retention, super := open(t)
 	now := time.Now().UTC().Truncate(time.Second)
+	fix := func(id string) AdviceFix {
+		t.Helper()
+		f, ok, err := s.AdviceFixByKey(ctx, "Acme/Web", id)
+		if err != nil || !ok {
+			t.Fatalf("%s: found %v, %v", id, ok, err)
+		}
+		return f
+	}
 
-	// Dismissing an open fix records dismissed; sending transitions open/dismissed to sent.
 	if err := s.DismissAdviceFix(ctx, "acme/web", "declared-checks", "not_done", "issue", now); err != nil {
 		t.Fatal(err)
 	}
-	got, ok, err := s.AdviceFixByKey(ctx, "Acme/Web", "declared-checks")
-	if err != nil || !ok || got.State != "dismissed" {
-		t.Fatalf("dismissed = %+v %v %v", got, ok, err)
+	if got := fix("declared-checks"); got.State != "dismissed" {
+		t.Fatalf("dismissed = %+v", got)
 	}
 
-	sent := AdviceFix{
-		Repository: "Acme/Web",
-		FixID:      "agents-scope",
-		Pain:       "off_course",
-		Kind:       "rule",
-		URL:        "https://github.com/acme/web/pull/57",
-		TaskRooms:  []string{"a2b3c4d5", "b2c3d4e5", "c2d3e4f5"},
-	}
-	if err := s.RecordAdviceFixSent(ctx, sent, now); err != nil {
-		t.Fatal(err)
+	for _, id := range []string{"agents-scope", "agents-small-diffs"} {
+		if err := s.RecordAdviceFixSent(ctx, AdviceFix{Repository: "Acme/Web", FixID: id, Pain: "off_course", Kind: "rule",
+			URL: "https://github.com/acme/web/pull/57", BeforePain: 3, BeforeTotal: 10}, now); err != nil {
+			t.Fatal(err)
+		}
 	}
-	// Dismiss must not overwrite a sent fix.
 	if err := s.DismissAdviceFix(ctx, "acme/web", "agents-scope", "off_course", "rule", now); err != nil {
 		t.Fatal(err)
 	}
-	got, ok, err = s.AdviceFixByKey(ctx, "acme/web", "agents-scope")
-	if err != nil || !ok || got.State != "sent" || got.URL != sent.URL || got.SentAt == nil {
-		t.Fatalf("sent = %+v %v %v", got, ok, err)
+	if got := fix("agents-scope"); got.State != "sent" || got.SentAt == nil || got.BeforePain != 3 || got.BeforeTotal != 10 {
+		t.Fatalf("a sent fix is never dismissed: %+v", got)
 	}
 
-	// PainWindowCounts before and after merge.
-	for _, r := range []struct {
-		id, ans string
-		ageDays int
-	}{
-		{"a2b3c4d5", "off_course", 40},
-		{"b2c3d4e5", "off_course", 38},
-		{"c2d3e4f5", "fine", 36},
-		{"d2e3f4a5", "off_course", 10},
-		{"e2f3a4b5", "fine", 8},
-		{"f2a3b4c5", "closed", 7}, // closed is excluded from total
-	} {
-		if err := s.AnswerAdvice(ctx, "human:alice", r.id, r.ans); err != nil {
-			t.Fatal(err)
-		}
-		if err := s.RecordAdviceRepository(ctx, "human:alice", r.id, "acme/web"); err != nil {
+	// Merged: dated, and its counts after are kept once.
+	mergedAt := now.Add(-31 * 24 * time.Hour)
+	if first, err := s.SettleAdviceFix(ctx, "acme/web", "agents-scope", "merged", mergedAt); err != nil || !first {
+		t.Fatalf("settle = %v %v, want the first", first, err)
+	}
+	for _, after := range []PainCounts{{1, 20}, {0, 4}} {
+		if err := s.RecordAdviceFixAfter(ctx, "acme/web", "agents-scope", after); err != nil {
 			t.Fatal(err)
 		}
-		forge(t, super, fmt.Sprintf(`UPDATE advice_answers SET asked_at = now() - interval '%d days' WHERE room_id = '%s'`, r.ageDays, r.id))
 	}
-	mergedAt := now.Add(-31 * 24 * time.Hour)
-	before, err := s.PainWindowCounts(ctx, "acme/web", "off_course", mergedAt.Add(-30*24*time.Hour), mergedAt)
-	if err != nil || before.Pain != 2 || before.Total != 3 {
-		t.Fatalf("before = %+v %v, want {2 3}", before, err)
+	if got := fix("agents-scope"); got.State != "merged" || got.MergedAt == nil || !got.MergedAt.Equal(mergedAt) || got.AfterPain != 1 || got.AfterTotal != 20 {
+		t.Fatalf("merged = %+v", got)
 	}
-	after, err := s.PainWindowCounts(ctx, "acme/web", "off_course", mergedAt, mergedAt.Add(30*24*time.Hour))
-	if err != nil || after.Pain != 1 || after.Total != 2 {
-		t.Fatalf("after = %+v %v, want {1 2}", after, err)
+	if again, err := s.SettleAdviceFix(ctx, "acme/web", "agents-scope", "dismissed", now); err != nil || again || fix("agents-scope").State != "merged" {
+		t.Fatalf("only a sent fix settles: %v %v %+v", again, err, fix("agents-scope"))
 	}
 
-	if err := s.RecordAdviceFixMerged(ctx, "acme/web", "agents-scope", mergedAt, before, after, now); err != nil {
+	// Closed without merging: hidden, its URL kept, until the purge lets it come back.
+	if _, err := s.SettleAdviceFix(ctx, "acme/web", "agents-small-diffs", "dismissed", now); err != nil {
 		t.Fatal(err)
 	}
-	merged, err := s.MergedAdviceFixes(ctx)
-	if err != nil || len(merged) != 1 || merged[0].BeforePain != 2 || merged[0].AfterPain != 1 {
-		t.Fatalf("merged = %+v %v", merged, err)
+	if got := fix("agents-small-diffs"); got.State != "dismissed" || got.URL == "" || got.MergedAt != nil {
+		t.Fatalf("closed = %+v", got)
 	}
 
-	// Empty repository filter fails closed.
 	if empty, err := s.AdviceFixes(ctx, nil); err != nil || len(empty) != 0 {
-		t.Fatalf("empty repos = %+v %v", empty, err)
+		t.Fatalf("no repository = %+v %v", empty, err)
 	}
-
-	// Retention purges dismissed fixes older than 90 days only.
-	forge(t, super, `UPDATE advice_fixes SET updated_at = now() - interval '91 days' WHERE fix_id = 'declared-checks'`)
+	forge(t, super, `UPDATE advice_fixes SET updated_at = now() - interval '91 days' WHERE fix_id <> 'declared-checks'`)
 	ret, err := Open(ctx, retention, RoleRetention)
 	if err != nil {
 		t.Fatal(err)
 	}
 	defer ret.Close()
 	if n, err := ret.PurgeAdviceFixes(ctx, now); err != nil || n != 1 {
-		t.Fatalf("purged = %d %v, want 1", n, err)
+		t.Fatalf("purged = %d %v, want the closed one only", n, err)
+	}
+	if left, err := s.AdviceFixes(ctx, []string{"acme/web"}); err != nil || len(left) != 2 {
+		t.Fatalf("left = %+v %v", left, err)
+	}
+}
+
+// R12: the total is every finished task a person asked for, not only the ones somebody answered about.
+func TestPainWindowCountsFinishedTasks(t *testing.T) {
+	ctx := t.Context()
+	s, _, _, super := open(t)
+	web := &envelope.PRFact{Number: 2, URL: "https://github.com/Acme/Web/pull/2"}
+	for id, f := range map[string]envelope.TaskFacts{
+		"a2b3c4d5": {Phase: "Done", PR: web}, // off course
+		"b2c3d4e5": {Phase: "Done", PR: web}, // nobody answered
+		"c2d3e4f5": {Phase: "Escalated", Issue: &envelope.IssueFact{Number: 3, URL: "https://github.com/acme/web/issues/3"}},
+		"d2e3f4a5": {Phase: "Implementing", PR: web},                                                       // not over
+		"e2f3a4b5": {Phase: "Done", PR: web, Source: "routine", Routine: "tidy"},                           // nobody asked for it
+		"f2a3b4c5": {Phase: "Done", PR: &envelope.PRFact{Number: 4, URL: "https://github.com/a/b/pull/4"}}, // elsewhere
+		"g2a3b4c5": {Phase: "Done", PR: web},                                                               // too old
+	} {
+		if _, err := s.EnsureRoom(ctx, NewRoom{ID: id, Driver: "system:factory", Retention: 90 * 24 * time.Hour}); err != nil {
+			t.Fatal(err)
+		}
+		appendTaskFacts(t, s, id, 1, f)
+	}
+	forge(t, super, `UPDATE events SET ts = now() - interval '40 days' WHERE room_id = 'g2a3b4c5'`)
+	// A fork's copy of its source's task is not another task.
+	if _, err := s.Fork(ctx, "b2c3d4e5", 1, NewRoom{ID: "h2a3b4c5", Driver: "system:factory", Retention: 90 * 24 * time.Hour},
+		envelope.Draft{Actor: envelope.Actor{Kind: envelope.ActorSystem, ID: "system:broker"}, Origin: envelope.OriginBroker, OriginClient: "fork", OriginSeq: 1}, nil); err != nil {
+		t.Fatal(err)
 	}
-	if _, ok, err := s.AdviceFixByKey(ctx, "acme/web", "declared-checks"); err != nil || ok {
-		t.Fatalf("old dismissed fix survived purge: ok=%v err=%v", ok, err)
+	// Off course; the second one's log is already gone.
+	for _, id := range []string{"a2b3c4d5", "j2a3b4c5"} {
+		if err := s.AnswerAdvice(ctx, "human:alice", id, "off_course"); err != nil {
+			t.Fatal(err)
+		}
+		if err := s.RecordAdviceRepository(ctx, "human:alice", id, "acme/web"); err != nil {
+			t.Fatal(err)
+		}
 	}
-	if _, ok, err := s.AdviceFixByKey(ctx, "acme/web", "agents-scope"); err != nil || !ok {
-		t.Fatalf("merged fix was purged: ok=%v err=%v", ok, err)
+	now := time.Now()
+	got, err := s.PainWindowCounts(ctx, PainWindow{Repository: "Acme/Web", Pain: "off_course", Start: now.Add(-30 * 24 * time.Hour), End: now.Add(time.Hour),
+		Ended: []string{"Done", "Escalated"}, Nobody: []string{"routine"}})
+	if err != nil || got != (PainCounts{Pain: 2, Total: 4}) {
+		t.Fatalf("counts = %+v %v, want 2 of 4", got, err)
 	}
 }
 
````

- [ ] **Step 2: Run them, and see them fail**

```bash
go vet ./... && go test -count=1 ./internal/advice ./internal/store ./internal/runrequest ./internal/humanapi ./internal/metrics
```

Expected: the build of the test packages fails, first with `undefined: Counts`, `undefined: ImpactLine` and `f.AdviceFixState undefined`.

- [ ] **Step 3: Two counts, and no verdict**

````diff
--- a/internal/advice/impact.go
+++ b/internal/advice/impact.go
@@ -7,59 +7,36 @@ import (
 	"time"
 )
 
-// ImpactWindow is how long after a repository fix merges before Maku compares before and after
-// pain counts (R12).
-const ImpactWindow = 30 * 24 * time.Hour
-
-// Impact compares how often a pain occurred in the 30 days before a fix merged against the 30 days
-// after it merged (R12).
-type Impact struct {
-	Pain        string
-	BeforePain  int
-	BeforeTotal int
-	AfterPain   int
-	AfterTotal  int
-	Helped      bool
-	Summary     string
-}
+const (
+	// ImpactWindow is how long before a fix is sent, and after it is merged, tasks are counted (R12).
+	ImpactWindow = 30 * 24 * time.Hour
+	// FixKept is how long a merged fix is listed: a room is kept as long by default, so the tasks after
+	// the merge can still be counted.
+	FixKept = 90 * 24 * time.Hour
+)
 
-// ImpactReady reports whether at least ImpactWindow has elapsed since mergedAt.
-func ImpactReady(mergedAt, now time.Time) bool {
-	if mergedAt.IsZero() {
-		return false
-	}
-	return !now.Before(mergedAt.Add(ImpactWindow))
+// Counts are a repository's finished tasks in a window, and those a person said had one pain.
+type Counts struct {
+	Pain  int
+	Total int
 }
 
-// Helped reports whether the pain rate strictly improved after the fix merged:
-// afterPain/afterTotal < beforePain/beforeTotal, with beforePain > 0, beforeTotal > 0,
-// afterTotal > 0, and non-negative counts. Integer cross-multiplication avoids float rounding.
-func Helped(beforePain, beforeTotal, afterPain, afterTotal int) bool {
-	if beforePain <= 0 || beforeTotal <= 0 || afterTotal <= 0 || afterPain < 0 {
-		return false
-	}
-	return int64(afterPain)*int64(beforeTotal) < int64(beforePain)*int64(afterTotal)
-}
+// ImpactDue reports whether the tasks after a fix merged at mergedAt can be counted: the days are over.
+func ImpactDue(mergedAt, now time.Time) bool { return !now.Before(mergedAt.Add(ImpactWindow)) }
 
-// FormatImpact formats the 30-day before/after comparison using counts, never percentages (R12).
-// When the rate did not strictly improve, it explicitly says "no change".
-func FormatImpact(pain string, beforePain, beforeTotal, afterPain, afterTotal int) string {
-	label := PainLabel(pain)
-	if Helped(beforePain, beforeTotal, afterPain, afterTotal) {
-		return fmt.Sprintf("%s: %d of %d tasks before, %d of %d after.", label, beforePain, beforeTotal, afterPain, afterTotal)
+// ImpactLine compares the counts before a fix and after it, "" when there is no count before. It
+// gives no verdict: a fix is suggested when a pain is at its worst, so some drop is normal. A count
+// under FixThreshold is not given: it would tell what one or two people said in private.
+func ImpactLine(pain string, before, after Counts) string {
+	if before.Total == 0 {
+		return ""
 	}
-	return fmt.Sprintf("%s: %d of %d tasks before, %d of %d after — no change.", label, beforePain, beforeTotal, afterPain, afterTotal)
-}
-
-// MeasureImpact constructs the full Impact value for a merged fix.
-func MeasureImpact(pain string, beforePain, beforeTotal, afterPain, afterTotal int) Impact {
-	return Impact{
-		Pain:        pain,
-		BeforePain:  beforePain,
-		BeforeTotal: beforeTotal,
-		AfterPain:   afterPain,
-		AfterTotal:  afterTotal,
-		Helped:      Helped(beforePain, beforeTotal, afterPain, afterTotal),
-		Summary:     FormatImpact(pain, beforePain, beforeTotal, afterPain, afterTotal),
+	line := fmt.Sprintf("%s: %d of %d finished tasks before", PainLabel(pain), before.Pain, before.Total)
+	switch {
+	case after.Total < FixThreshold:
+		return line + ". Too few finished tasks since to compare."
+	case after.Pain < FixThreshold:
+		return fmt.Sprintf("%s, fewer than %d of %d after.", line, FixThreshold, after.Total)
 	}
+	return fmt.Sprintf("%s, %d of %d after.", line, after.Pain, after.Total)
 }
--- a/internal/advice/signal.go
+++ b/internal/advice/signal.go
@@ -41,6 +41,12 @@ var handedBackReasons = []string{"not_met", "ci_red", "review_rounds_exhausted"}
 // ended are the phases a task stays in.
 var ended = []string{"Merged", "Done", "Reverted", "Escalated", "Closed"}
 
+// Countable is what a repository's finished tasks are counted by: the phases a task stays in, and the
+// sources to leave out, whose tasks no person asked for.
+func Countable() (phases, notSources []string) {
+	return slices.Clone(ended), slices.Clone(writtenByNobody)
+}
+
 // Why a person is asked: the first signal that holds, as the page words it.
 const (
 	WhyClosed       = "closed"
````

- [ ] **Step 4: Count finished tasks, and record what became of a fix**

````diff
--- a/internal/store/advice_fixes.go
+++ b/internal/store/advice_fixes.go
@@ -39,13 +39,20 @@ type AdviceFix struct {
 	UpdatedAt   time.Time
 }
 
-// PainCounts holds the count of distinct tasks with a specific pain and total distinct answered
-// tasks in a time window for one repository (R12).
+// PainCounts are the finished tasks of one repository in a time window, and those with one pain (R12).
 type PainCounts struct {
 	Pain  int
 	Total int
 }
 
+// PainWindow is what PainWindowCounts counts: one repository's tasks in [Start, End).
+type PainWindow struct {
+	Repository, Pain string
+	Start, End       time.Time
+	Ended            []string // the phases a task stays in
+	Nobody           []string // the sources of tasks no person asked for, left out
+}
+
 // RecordAdviceRepository stores the lowercase repository on principal's advice answer row for room.
 func (s *Store) RecordAdviceRepository(ctx context.Context, principal, room, repository string) error {
 	repo := strings.ToLower(strings.TrimSpace(repository))
@@ -59,25 +66,24 @@ func (s *Store) RecordAdviceRepository(ctx context.Context, principal, room, rep
 	return nil
 }
 
-// RecurringPains returns every (repository, pain) with at least threshold distinct tasks answered
-// since the given time. When principal is non-empty, only groups where principal had at least one
-// of those tasks are returned (R11). No principal identifiers are included in the result.
-func (s *Store) RecurringPains(ctx context.Context, principal string, since time.Time, threshold int) ([]RecurringPain, error) {
+// RecurringPains returns every (repository, pain) with at least threshold distinct tasks since the
+// given time, its latest tasks first. A principal keeps the ones in which they had a task, a repository
+// its own; empty means any (R11). No principal is returned.
+func (s *Store) RecurringPains(ctx context.Context, principal, repository string, since time.Time, threshold int) ([]RecurringPain, error) {
 	if threshold <= 0 {
 		return nil, nil
 	}
-	rows, err := s.pool.Query(ctx, `SELECT repository, answer,
-			COUNT(DISTINCT room_id)::int AS task_count,
-			array_agg(DISTINCT room_id ORDER BY room_id) AS rooms
-		FROM advice_answers
-		WHERE repository <> ''
-			AND answer IN ('off_course', 'not_done', 'hard_to_review', 'stopped')
-			AND asked_at >= $2
+	rows, err := s.pool.Query(ctx, `SELECT repository, answer, count(*)::int, array_agg(room_id ORDER BY asked DESC, room_id)
+		FROM (SELECT repository, answer, room_id, max(asked_at) AS asked, bool_or(principal = $1) AS mine
+			FROM advice_answers
+			WHERE repository <> '' AND ($2 = '' OR repository = $2)
+				AND answer IN ('off_course', 'not_done', 'hard_to_review', 'stopped')
+				AND asked_at >= $3
+			GROUP BY repository, answer, room_id) tasks
 		GROUP BY repository, answer
-		HAVING COUNT(DISTINCT room_id) >= $3
-			AND ($1 = '' OR bool_or(principal = $1))
+		HAVING count(*) >= $4 AND ($1 = '' OR bool_or(mine))
 		ORDER BY repository, answer
-		LIMIT 200`, principal, since.UTC(), threshold)
+		LIMIT 200`, principal, strings.ToLower(repository), since.UTC(), threshold)
 	if err != nil {
 		return nil, fmt.Errorf("store: recurring pains: %w", err)
 	}
@@ -149,27 +155,8 @@ func (s *Store) AdviceFixByKey(ctx context.Context, repository, fixID string) (A
 	return f, true, nil
 }
 
-// MergedAdviceFixes returns recorded fixes in the merged state so maintainers can view 30-day
-// before/after impact for repositories they maintain (R12).
-func (s *Store) MergedAdviceFixes(ctx context.Context) ([]AdviceFix, error) {
-	rows, err := s.pool.Query(ctx, `SELECT repository, fix_id, pain, kind, state, url, task_rooms,
-			sent_at, merged_at, before_pain, before_total, after_pain, after_total, updated_at
-		FROM advice_fixes
-		WHERE state = 'merged'
-		ORDER BY repository, fix_id
-		LIMIT 200`)
-	if err != nil {
-		return nil, fmt.Errorf("store: merged advice fixes: %w", err)
-	}
-	out, err := pgx.CollectRows(rows, scanAdviceFix)
-	if err != nil {
-		return nil, fmt.Errorf("store: merged advice fixes: %w", err)
-	}
-	return out, nil
-}
-
-// RecordAdviceFixSent records that a repository fix was sent to maintainers via Maku's App.
-// Already-merged fixes are left intact.
+// RecordAdviceFixSent records that a repository fix was sent to maintainers via Maku's App, with the
+// counts of the days before it. Already-merged fixes are left intact.
 func (s *Store) RecordAdviceFixSent(ctx context.Context, fix AdviceFix, now time.Time) error {
 	repo := strings.ToLower(strings.TrimSpace(fix.Repository))
 	rooms := fix.TaskRooms
@@ -177,18 +164,20 @@ func (s *Store) RecordAdviceFixSent(ctx context.Context, fix AdviceFix, now time
 		rooms = []string{}
 	}
 	ts := now.UTC()
-	if _, err := s.pool.Exec(ctx, `INSERT INTO advice_fixes (repository, fix_id, pain, kind, state, url, task_rooms, sent_at, updated_at)
-		VALUES ($1, $2, $3, $4, 'sent', $5, $6, $7, $7)
+	if _, err := s.pool.Exec(ctx, `INSERT INTO advice_fixes (repository, fix_id, pain, kind, state, url, task_rooms, before_pain, before_total, sent_at, updated_at)
+		VALUES ($1, $2, $3, $4, 'sent', $5, $6, $7, $8, $9, $9)
 		ON CONFLICT (repository, fix_id) DO UPDATE SET
 			pain = EXCLUDED.pain,
 			kind = EXCLUDED.kind,
 			state = 'sent',
 			url = EXCLUDED.url,
 			task_rooms = EXCLUDED.task_rooms,
+			before_pain = EXCLUDED.before_pain,
+			before_total = EXCLUDED.before_total,
 			sent_at = COALESCE(advice_fixes.sent_at, EXCLUDED.sent_at),
 			updated_at = EXCLUDED.updated_at
 		WHERE advice_fixes.state <> 'merged'`,
-		repo, fix.FixID, fix.Pain, fix.Kind, fix.URL, rooms, ts); err != nil {
+		repo, fix.FixID, fix.Pain, fix.Kind, fix.URL, rooms, fix.BeforePain, fix.BeforeTotal, ts); err != nil {
 		return fmt.Errorf("store: record advice fix sent: %w", err)
 	}
 	return nil
@@ -211,38 +200,62 @@ func (s *Store) DismissAdviceFix(ctx context.Context, repository, fixID, pain, k
 	return nil
 }
 
-// RecordAdviceFixMerged records that a sent repository fix merged at mergedAt along with its
-// 30-day before and after pain counts (R12).
-func (s *Store) RecordAdviceFixMerged(ctx context.Context, repository, fixID string, mergedAt time.Time, before, after PainCounts, now time.Time) error {
-	repo := strings.ToLower(strings.TrimSpace(repository))
-	if _, err := s.pool.Exec(ctx, `UPDATE advice_fixes
-		SET state = 'merged',
-			merged_at = COALESCE(merged_at, $3),
-			before_pain = $4,
-			before_total = $5,
-			after_pain = $6,
-			after_total = $7,
-			updated_at = $8
-		WHERE repository = $1 AND fix_id = $2`,
-		repo, fixID, mergedAt.UTC(), before.Pain, before.Total, after.Pain, after.Total, now.UTC()); err != nil {
-		return fmt.Errorf("store: record advice fix merged: %w", err)
+// SettleAdviceFix records what became of a sent fix on GitHub at at: state merged, or dismissed when it
+// was closed without merging, so that PurgeAdviceFixes lets it be suggested again. True the first time.
+func (s *Store) SettleAdviceFix(ctx context.Context, repository, fixID, state string, at time.Time) (bool, error) {
+	tag, err := s.pool.Exec(ctx, `UPDATE advice_fixes
+		SET state = $3, merged_at = CASE WHEN $3 = 'merged' THEN $4::timestamptz END, updated_at = $4
+		WHERE repository = $1 AND fix_id = $2 AND state = 'sent'`,
+		strings.ToLower(strings.TrimSpace(repository)), fixID, state, at.UTC())
+	if err != nil {
+		return false, fmt.Errorf("store: settle advice fix: %w", err)
+	}
+	return tag.RowsAffected() == 1, nil
+}
+
+// RecordAdviceFixAfter keeps the counts of the days after a merged fix, once: retention deletes the log
+// they were read from.
+func (s *Store) RecordAdviceFixAfter(ctx context.Context, repository, fixID string, after PainCounts) error {
+	if _, err := s.pool.Exec(ctx, `UPDATE advice_fixes SET after_pain = $3, after_total = $4
+		WHERE repository = $1 AND fix_id = $2 AND state = 'merged' AND after_total = 0`,
+		strings.ToLower(strings.TrimSpace(repository)), fixID, after.Pain, after.Total); err != nil {
+		return fmt.Errorf("store: record advice fix after: %w", err)
 	}
 	return nil
 }
 
-// PainWindowCounts counts distinct tasks with pain and total distinct answered tasks for repository
-// in the half-open time window [start, end).
-func (s *Store) PainWindowCounts(ctx context.Context, repository, pain string, start, end time.Time) (PainCounts, error) {
-	repo := strings.ToLower(strings.TrimSpace(repository))
-	var out PainCounts
-	err := s.pool.QueryRow(ctx, `SELECT
-			COUNT(DISTINCT room_id) FILTER (WHERE answer = $2)::int AS pain_count,
-			COUNT(DISTINCT room_id) FILTER (WHERE answer NOT IN ('', 'closed'))::int AS total_count
-		FROM advice_answers
-		WHERE repository = $1
-			AND asked_at >= $3
-			AND asked_at < $4`, repo, pain, start.UTC(), end.UTC()).Scan(&out.Pain, &out.Total)
-	if err != nil {
+// painWindowSQL counts the window's tasks with the pain, and those tasks plus every other one that
+// ended in it. A task's last facts date its end and name its repository; its inner predicate matches
+// the events_task_facts partial index verbatim. Facts below a room's forked_from record are its
+// source's, counted there.
+const painWindowSQL = `
+WITH pained AS (
+	SELECT DISTINCT room_id FROM advice_answers
+	WHERE repository = $1 AND answer = $2 AND asked_at >= $3 AND asked_at < $4
+), ended AS (
+	SELECT room_id FROM (
+		SELECT DISTINCT ON (room_id) room_id, seq, ts, payload
+		FROM events
+		WHERE type = 'state_changed' AND payload->>'kind' = 'task'
+		ORDER BY room_id, seq DESC
+	) t
+	WHERE ts >= $3 AND ts < $4
+		AND payload->>'phase' = ANY($5)
+		AND coalesce(payload->>'source', '') <> ALL($6)
+		AND lower(coalesce(
+			substring(payload->'pr'->>'url' FROM '^https://github\.com/([^/]+/[^/]+)/pull/'),
+			substring(payload->'issue'->>'url' FROM '^https://github\.com/([^/]+/[^/]+)/issues/')
+		)) = $1
+		AND NOT EXISTS (SELECT 1 FROM events f WHERE f.room_id = t.room_id AND f.seq > t.seq
+			AND f.type = 'state_changed' AND f.payload->>'kind' = 'forked_from')
+)
+SELECT (SELECT count(*) FROM pained)::int,
+	(SELECT count(*) FROM (SELECT room_id FROM pained UNION SELECT room_id FROM ended) tasks)::int`
+
+// PainWindowCounts counts w's finished tasks, and those with its pain.
+func (s *Store) PainWindowCounts(ctx context.Context, w PainWindow) (out PainCounts, err error) {
+	if err := s.pool.QueryRow(ctx, painWindowSQL, strings.ToLower(strings.TrimSpace(w.Repository)), w.Pain,
+		w.Start.UTC(), w.End.UTC(), w.Ended, w.Nobody).Scan(&out.Pain, &out.Total); err != nil {
 		return PainCounts{}, fmt.Errorf("store: pain window counts: %w", err)
 	}
 	return out, nil
````

- [ ] **Step 5: Read the state from the factory**

````diff
--- a/internal/runrequest/advice_fixes.go
+++ b/internal/runrequest/advice_fixes.go
@@ -7,23 +7,27 @@ import (
 	"context"
 	"encoding/json"
 	"fmt"
+	"io"
 	"net/http"
+	"net/url"
+	"strconv"
+	"time"
 
 	"github.com/Smana/maku/internal/httpx"
 )
 
 // AdviceFixRequest asks the factory to open an anonymous recurring-pain repository fix (R11).
-// It carries only the repository, built-in fix id, affected task count, room ids, and optional
-// unhelpful rule texts to replace first (R12) — never who was asked, answered, or clicked Send.
+// It carries only the repository, built-in fix id, how many tasks were affected and the latest of
+// them — never who was asked, answered, or clicked Send.
 type AdviceFixRequest struct {
-	Repository   string   `json:"repository"`
-	FixID        string   `json:"fixId"`
-	TaskCount    int      `json:"taskCount"`
-	RoomIDs      []string `json:"roomIds"`
-	ReplaceFirst []string `json:"replaceFirst,omitempty"`
+	Repository string   `json:"repository"`
+	FixID      string   `json:"fixId"`
+	TaskCount  int      `json:"taskCount"`
+	RoomIDs    []string `json:"roomIds"`
 }
 
-// AdviceFixResult is the factory's response after opening an anonymous rule PR or issue.
+// AdviceFixResult is the factory's response after opening an anonymous rule PR or issue. URL is empty
+// when the rule is already in the repository's guidance file: nothing was sent.
 type AdviceFixResult struct {
 	URL    string `json:"url"`
 	Kind   string `json:"kind"`
@@ -31,6 +35,19 @@ type AdviceFixResult struct {
 	Status string `json:"status,omitempty"`
 }
 
+// What became of a sent fix. An issue closed as completed is done, like a merged pull request.
+const (
+	AdviceFixOpen   = "open"
+	AdviceFixDone   = "done"
+	AdviceFixClosed = "closed"
+)
+
+// AdviceFixState is what became of a sent fix on GitHub, and since when.
+type AdviceFixState struct {
+	State string    `json:"state"`
+	At    time.Time `json:"at"`
+}
+
 // SendAdviceFix calls POST /v1/advice/fixes with the caller's token (or the broker's system token
 // under human.mode local).
 func (f Factory) SendAdviceFix(ctx context.Context, accessToken string, in AdviceFixRequest) (AdviceFixResult, error) {
@@ -41,31 +58,52 @@ func (f Factory) SendAdviceFix(ctx context.Context, accessToken string, in Advic
 	if err != nil {
 		return AdviceFixResult{}, fmt.Errorf("runrequest: %w", err)
 	}
-	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.URL+"/v1/advice/fixes", bytes.NewReader(body))
+	var out AdviceFixResult
+	err = f.adviceFix(ctx, accessToken, http.MethodPost, "/v1/advice/fixes", bytes.NewReader(body), &out)
+	return out, err
+}
+
+// AdviceFixState calls GET /v1/advice/fixes/state for the pull request or issue number a fix of kind
+// opened in repository, with SendAdviceFix's token.
+func (f Factory) AdviceFixState(ctx context.Context, accessToken, repository, kind string, number int) (AdviceFixState, error) {
+	if accessToken == "" {
+		return AdviceFixState{}, ErrForbidden
+	}
+	q := url.Values{"repository": {repository}, "kind": {kind}, "number": {strconv.Itoa(number)}}
+	var out AdviceFixState
+	err := f.adviceFix(ctx, accessToken, http.MethodGet, "/v1/advice/fixes/state?"+q.Encode(), http.NoBody, &out)
+	return out, err
+}
+
+// adviceFix sends one request to the factory's fixes routes and decodes its answer into out, or its
+// refusal into a *RuleRefusedError.
+func (f Factory) adviceFix(ctx context.Context, accessToken, method, path string, body io.Reader, out any) error {
+	req, err := http.NewRequestWithContext(ctx, method, f.URL+path, body)
 	if err != nil {
-		return AdviceFixResult{}, fmt.Errorf("runrequest: %w", err)
+		return fmt.Errorf("runrequest: %w", err)
 	}
 	req.Header.Set("Authorization", "Bearer "+accessToken)
-	req.Header.Set("Content-Type", "application/json")
+	if method == http.MethodPost {
+		req.Header.Set("Content-Type", "application/json")
+	}
 	hc, err := f.client()
 	if err != nil {
-		return AdviceFixResult{}, err
+		return err
 	}
 	resp, err := hc.Do(req)
 	if err != nil {
-		return AdviceFixResult{}, fmt.Errorf("runrequest: factory: %w", err)
+		return fmt.Errorf("runrequest: factory: %w", err)
 	}
 	defer func() { _ = resp.Body.Close() }()
 	raw, err := httpx.ReadBody(resp.Body, maxResponse)
 	if err != nil {
-		return AdviceFixResult{}, fmt.Errorf("runrequest: factory: %w", err)
+		return fmt.Errorf("runrequest: factory: %w", err)
 	}
 	if resp.StatusCode == http.StatusOK {
-		var out AdviceFixResult
-		if err := json.Unmarshal(raw, &out); err != nil {
-			return AdviceFixResult{}, fmt.Errorf("runrequest: factory answer: %w", err)
+		if err := json.Unmarshal(raw, out); err != nil {
+			return fmt.Errorf("runrequest: factory answer: %w", err)
 		}
-		return out, nil
+		return nil
 	}
 	var refusal struct {
 		Error   string `json:"error"`
@@ -76,5 +114,5 @@ func (f Factory) SendAdviceFix(ctx context.Context, accessToken string, in Advic
 	if coordinationCode.MatchString(refusal.Error) {
 		reason = refusal.Error
 	}
-	return AdviceFixResult{}, &RuleRefusedError{Status: resp.StatusCode, Reason: reason, Message: refusal.Message}
+	return &RuleRefusedError{Status: resp.StatusCode, Reason: reason, Message: refusal.Message}
 }
````

- [ ] **Step 6: The routes**

````diff
--- a/internal/humanapi/advice.go
+++ b/internal/humanapi/advice.go
@@ -34,13 +34,14 @@ type AdviceStore interface {
 	AdvicePrefs(ctx context.Context, principal string) (store.AdvicePrefs, error)
 	SetAdvicePrefs(ctx context.Context, principal string, p store.AdvicePrefs) error
 	AdviceDigest(ctx context.Context, repository string, roomIDs []string, since time.Time) (store.AdviceDigest, error)
-	RecurringPains(ctx context.Context, principal string, since time.Time, threshold int) ([]store.RecurringPain, error)
+	RecurringPains(ctx context.Context, principal, repository string, since time.Time, threshold int) ([]store.RecurringPain, error)
 	AdviceFixes(ctx context.Context, repositories []string) ([]store.AdviceFix, error)
 	AdviceFixByKey(ctx context.Context, repository, fixID string) (store.AdviceFix, bool, error)
-	MergedAdviceFixes(ctx context.Context) ([]store.AdviceFix, error)
 	RecordAdviceFixSent(ctx context.Context, fix store.AdviceFix, now time.Time) error
 	DismissAdviceFix(ctx context.Context, repository, fixID, pain, kind string, now time.Time) error
-	PainWindowCounts(ctx context.Context, repository, pain string, start, end time.Time) (store.PainCounts, error)
+	SettleAdviceFix(ctx context.Context, repository, fixID, state string, at time.Time) (bool, error)
+	RecordAdviceFixAfter(ctx context.Context, repository, fixID string, after store.PainCounts) error
+	PainWindowCounts(ctx context.Context, w store.PainWindow) (store.PainCounts, error)
 }
 
 // answerClosed is the answer of someone who closed the question.
--- a/internal/humanapi/advice_fixes.go
+++ b/internal/humanapi/advice_fixes.go
@@ -3,56 +3,74 @@
 package humanapi
 
 import (
-	"cmp"
 	"context"
 	"errors"
 	"net/http"
 	"slices"
+	"strconv"
 	"strings"
 	"time"
 
+	"golang.org/x/sync/errgroup"
+
 	"github.com/Smana/maku/internal/advice"
+	"github.com/Smana/maku/internal/authn"
 	"github.com/Smana/maku/internal/runrequest"
 	"github.com/Smana/maku/internal/store"
 )
 
-// AdviceFixSender sends an anonymous recurring-pain fix through the factory (R11);
-// runrequest.Factory implements it.
+// AdviceFixSender sends an anonymous recurring-pain fix through the factory, and reads what became of
+// one on GitHub (R11, R12); runrequest.Factory implements it.
 type AdviceFixSender interface {
 	SendAdviceFix(ctx context.Context, accessToken string, in runrequest.AdviceFixRequest) (runrequest.AdviceFixResult, error)
+	AdviceFixState(ctx context.Context, accessToken, repository, kind string, number int) (runrequest.AdviceFixState, error)
 }
 
 var _ AdviceFixSender = runrequest.Factory{}
 
-type adviceFixImpact struct {
-	BeforePain  int    `json:"beforePain"`
-	BeforeTotal int    `json:"beforeTotal"`
-	AfterPain   int    `json:"afterPain"`
-	AfterTotal  int    `json:"afterTotal"`
-	Helped      bool   `json:"helped"`
-	Summary     string `json:"summary"`
-}
+// settleWait bounds the reads of what became of the sent fixes: a slow GitHub costs that news, not the list.
+const settleWait = 5 * time.Second
 
 type adviceFixView struct {
-	Repository string           `json:"repository"`
-	FixID      string           `json:"fixId"`
-	Pain       string           `json:"pain"`
-	Kind       string           `json:"kind"`
-	Title      string           `json:"title"`
-	Summary    string           `json:"summary"`
-	Source     string           `json:"source"`
-	State      string           `json:"state"`
-	TaskCount  int              `json:"taskCount,omitempty"`
-	URL        string           `json:"url,omitempty"`
-	SentAt     *time.Time       `json:"sentAt,omitempty"`
-	MergedAt   *time.Time       `json:"mergedAt,omitempty"`
-	Impact     *adviceFixImpact `json:"impact,omitempty"`
+	Repository string     `json:"repository"`
+	FixID      string     `json:"fixId"`
+	Pain       string     `json:"pain"`
+	Kind       string     `json:"kind"`
+	Title      string     `json:"title"`
+	Summary    string     `json:"summary"`
+	Text       string     `json:"text"` // the rule, or the issue's advice, as Send words it
+	Source     string     `json:"source"`
+	State      string     `json:"state"` // open, sent or merged
+	TaskCount  int        `json:"taskCount,omitempty"`
+	CanDismiss bool       `json:"canDismiss,omitempty"`
+	URL        string     `json:"url,omitempty"`
+	SentAt     *time.Time `json:"sentAt,omitempty"`
+	MergedAt   *time.Time `json:"mergedAt,omitempty"`
+	Outcome    string     `json:"outcome,omitempty"`
+}
+
+// adviceRepository reports whether p maintains repo, once they are known to read it. It writes the
+// refusal and returns ok=false otherwise.
+func (s *Server) adviceRepository(ctx context.Context, w http.ResponseWriter, r *http.Request, p authn.Principal, repo string) (maintainer, ok bool) {
+	if len(repo) > 140 || !repositoryRE.MatchString(repo) {
+		http.Error(w, "repository is owner/name", http.StatusBadRequest)
+		return false, false
+	}
+	read, write, _, err := s.skillRepoStanding(ctx, p, repo)
+	switch {
+	case err != nil:
+		s.adviceDown(w, r, err)
+	case !read:
+		http.Error(w, "not permitted", http.StatusForbidden)
+	default:
+		return write, true
+	}
+	return false, false
 }
 
-// adviceFixList serves GET /api/advice/fixes: the caller's eligible recurring-pain repository fixes
-// (repositories where the caller had at least one of the >=3 tasks with the same pain in 30 days)
-// plus 30-day before/after impacts for merged fixes on repositories the caller maintains (R11, R12).
-// Never exposes who was asked, who answered, or who clicked Send.
+// adviceFixList serves GET /api/advice/fixes?repository=owner/name, in the catalogue's order. A fix not
+// sent yet is listed for the people whose tasks brought it, and nobody else; a sent or merged one for
+// every reader of the repository, as on GitHub. It never tells who was asked, answered or pressed Send.
 func (s *Server) adviceFixList(w http.ResponseWriter, r *http.Request) {
 	p, ok := s.adviceCaller(w, r)
 	if !ok {
@@ -60,187 +78,134 @@ func (s *Server) adviceFixList(w http.ResponseWriter, r *http.Request) {
 	}
 	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
 	defer cancel()
+	repo := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("repository")))
+	maintainer, ok := s.adviceRepository(ctx, w, r, p, repo)
+	if !ok {
+		return
+	}
 	now := s.now()
-
-	recurring, err := s.Advice.RecurringPains(ctx, p.ID, now.Add(-advice.FixWindow), advice.FixThreshold)
+	mine, err := s.Advice.RecurringPains(ctx, p.ID, repo, now.Add(-advice.FixWindow), advice.FixThreshold)
 	if err != nil {
 		s.adviceDown(w, r, err)
 		return
 	}
-	merged, err := s.Advice.MergedAdviceFixes(ctx)
+	stored, err := s.Advice.AdviceFixes(ctx, []string{repo})
 	if err != nil {
 		s.adviceDown(w, r, err)
 		return
 	}
-
-	type key struct{ repo, fixID string }
-	recByKey := make(map[key]store.RecurringPain, len(recurring))
-	repoSet := make(map[string]bool, len(recurring))
-	for _, rec := range recurring {
-		fix, ok := advice.FixForPain(rec.Pain)
-		if !ok {
-			continue
+	s.settleFixes(ctx, p, stored)
+	out := []adviceFixView{}
+	for _, fix := range advice.FixCatalogue() {
+		f := store.AdviceFix{State: "open"}
+		if i := slices.IndexFunc(stored, func(f store.AdviceFix) bool { return f.FixID == fix.ID }); i >= 0 {
+			f = stored[i]
 		}
-		repo := strings.ToLower(rec.Repository)
-		recByKey[key{repo, fix.ID}] = rec
-		repoSet[repo] = true
-	}
-
-	// Maintainers see 30-day before/after impacts for merged fixes on repositories they maintain.
-	maintainerCache := make(map[string]bool)
-	mergedForCaller := make([]store.AdviceFix, 0, len(merged))
-	for _, m := range merged {
-		repo := strings.ToLower(m.Repository)
-		if repoSet[repo] {
-			mergedForCaller = append(mergedForCaller, m)
+		v := adviceFixView{Repository: repo, FixID: fix.ID, Pain: fix.Pain, Kind: fix.Kind, Title: fix.Title, Summary: fix.Summary,
+			Text: fix.Text(), Source: fix.Source, State: f.State, URL: f.URL, SentAt: f.SentAt, MergedAt: f.MergedAt}
+		switch f.State {
+		case "open":
+			i := slices.IndexFunc(mine, func(m store.RecurringPain) bool { return m.Pain == fix.Pain })
+			if i < 0 {
+				continue
+			}
+			v.TaskCount, v.CanDismiss = mine[i].Count, maintainer
+		case "sent":
+		case "merged":
+			if f.MergedAt == nil || !now.Before(f.MergedAt.Add(advice.FixKept)) {
+				continue
+			}
+			v.Outcome = s.fixOutcome(ctx, f, now)
+		default: // dismissed
 			continue
 		}
-		write, checked := maintainerCache[repo]
-		if !checked {
-			_, wPerm, _, err := s.skillRepoStanding(ctx, p, repo)
-			write = err == nil && wPerm
-			maintainerCache[repo] = write
-		}
-		if write {
-			repoSet[repo] = true
-			mergedForCaller = append(mergedForCaller, m)
-		}
+		out = append(out, v)
 	}
+	writeJSON(w, map[string]any{"fixes": out})
+}
 
-	repos := make([]string, 0, len(repoSet))
-	for repo := range repoSet {
-		repos = append(repos, repo)
-	}
-	stored, err := s.Advice.AdviceFixes(ctx, repos)
-	if err != nil {
-		s.adviceDown(w, r, err)
+// settleFixes records what became of the sent ones among fixes, and updates them. One that cannot be read
+// stays sent: the next visit asks again.
+func (s *Server) settleFixes(ctx context.Context, p authn.Principal, fixes []store.AdviceFix) {
+	tok, _, err := s.skillTokenFor(p)
+	if err != nil || tok == "" || s.AdviceFixes == nil {
 		return
 	}
-	storedByKey := make(map[key]store.AdviceFix, len(stored))
-	for _, f := range stored {
-		storedByKey[key{strings.ToLower(f.Repository), f.FixID}] = f
-	}
-
-	seen := make(map[key]bool)
-	out := make([]adviceFixView, 0, len(recByKey)+len(mergedForCaller))
-
-	addItem := func(repo, fixID string, rec *store.RecurringPain, st *store.AdviceFix) {
-		k := key{repo, fixID}
-		if seen[k] {
-			return
-		}
-		fix, ok := advice.FixByID(fixID)
-		if !ok {
-			return
-		}
-		state := "open"
-		if st != nil && st.State != "" {
-			state = st.State
-		}
-		if state == "dismissed" {
-			return
-		}
-		seen[k] = true
-		v := adviceFixView{
-			Repository: repo,
-			FixID:      fix.ID,
-			Pain:       fix.Pain,
-			Kind:       fix.Kind,
-			Title:      fix.Title,
-			Summary:    fix.Summary,
-			Source:     fix.Source,
-			State:      state,
-		}
-		if rec != nil {
-			v.TaskCount = rec.Count
+	ctx, cancel := context.WithTimeout(ctx, settleWait)
+	defer cancel()
+	var g errgroup.Group // at most one per fix of the catalogue
+	for i := range fixes {
+		f := &fixes[i]
+		number, err := strconv.Atoi(f.URL[strings.LastIndexByte(f.URL, '/')+1:])
+		if f.State != "sent" || err != nil {
+			continue
 		}
-		if st != nil {
-			v.URL = st.URL
-			v.SentAt = st.SentAt
-			v.MergedAt = st.MergedAt
-			if st.State == "merged" && st.MergedAt != nil && advice.ImpactReady(*st.MergedAt, now) {
-				imp := s.resolveImpact(ctx, repo, fix.Pain, *st)
-				v.Impact = &adviceFixImpact{
-					BeforePain:  imp.BeforePain,
-					BeforeTotal: imp.BeforeTotal,
-					AfterPain:   imp.AfterPain,
-					AfterTotal:  imp.AfterTotal,
-					Helped:      imp.Helped,
-					Summary:     imp.Summary,
-				}
+		g.Go(func() error {
+			if err := s.settleFix(ctx, tok, f, number); err != nil {
+				s.log().WarnContext(ctx, "advice fix state unread", "repository", logSafe(f.Repository), "fix", f.FixID, errAttr(err))
 			}
-		}
-		out = append(out, v)
+			return nil
+		})
 	}
+	_ = g.Wait()
+}
 
-	for k, rec := range recByKey {
-		recCopy := rec
-		var stPtr *store.AdviceFix
-		if st, ok := storedByKey[k]; ok {
-			stCopy := st
-			stPtr = &stCopy
-		}
-		addItem(k.repo, k.fixID, &recCopy, stPtr)
+func (s *Server) settleFix(ctx context.Context, tok string, f *store.AdviceFix, number int) error {
+	got, err := s.AdviceFixes.AdviceFixState(ctx, tok, f.Repository, f.Kind, number)
+	if err != nil {
+		return err
 	}
-	for _, m := range mergedForCaller {
-		mCopy := m
-		k := key{strings.ToLower(m.Repository), m.FixID}
-		var recPtr *store.RecurringPain
-		if rec, ok := recByKey[k]; ok {
-			recCopy := rec
-			recPtr = &recCopy
-		}
-		addItem(k.repo, k.fixID, recPtr, &mCopy)
+	state, result := "merged", "merged"
+	switch got.State {
+	case runrequest.AdviceFixDone:
+	case runrequest.AdviceFixClosed: // refused: hidden, and suggested again after 90 days
+		state, result = "dismissed", "closed"
+	default:
+		return nil
 	}
-
-	slices.SortFunc(out, func(a, b adviceFixView) int {
-		if c := cmp.Compare(a.Repository, b.Repository); c != 0 {
-			return c
-		}
-		return cmp.Compare(a.FixID, b.FixID)
-	})
-	writeJSON(w, struct {
-		Fixes []adviceFixView `json:"fixes"`
-	}{Fixes: out})
-}
-
-func (s *Server) resolveImpact(ctx context.Context, repo, pain string, st store.AdviceFix) advice.Impact {
-	bp, bt, ap, at := st.BeforePain, st.BeforeTotal, st.AfterPain, st.AfterTotal
-	if bt == 0 && at == 0 && st.MergedAt != nil {
-		before, errB := s.Advice.PainWindowCounts(ctx, repo, pain, st.MergedAt.Add(-advice.ImpactWindow), *st.MergedAt)
-		after, errA := s.Advice.PainWindowCounts(ctx, repo, pain, *st.MergedAt, st.MergedAt.Add(advice.ImpactWindow))
-		if errB == nil && errA == nil {
-			bp, bt, ap, at = before.Pain, before.Total, after.Pain, after.Total
-		}
+	if got.At.IsZero() {
+		got.At = s.now()
+	}
+	first, err := s.Advice.SettleAdviceFix(ctx, f.Repository, f.FixID, state, got.At)
+	if err != nil {
+		return err
+	}
+	if first {
+		s.Metrics.AdviceFix(ctx, f.Kind, result)
 	}
-	return advice.MeasureImpact(pain, bp, bt, ap, at)
+	f.State, f.MergedAt = state, &got.At
+	return nil
 }
 
-// unhelpfulRuleTexts collects the rule texts of merged rule fixes on repo whose 30-day impact
-// showed no improvement, so rulebook replaces them first when AGENTS.md is full (R12).
-func (s *Server) unhelpfulRuleTexts(ctx context.Context, repo string, now time.Time) []string {
-	fixes, err := s.Advice.AdviceFixes(ctx, []string{repo})
-	if err != nil {
-		return nil
+// fixOutcome compares the finished tasks before a merged fix with those after it, "" until the days after
+// it are over.
+func (s *Server) fixOutcome(ctx context.Context, f store.AdviceFix, now time.Time) string {
+	if !advice.ImpactDue(*f.MergedAt, now) {
+		return ""
 	}
-	var out []string
-	for _, f := range fixes {
-		if f.Kind != advice.FixKindRule || f.State != "merged" || f.MergedAt == nil || !advice.ImpactReady(*f.MergedAt, now) {
-			continue
+	after := store.PainCounts{Pain: f.AfterPain, Total: f.AfterTotal}
+	if after.Total == 0 {
+		var err error
+		if after, err = s.painCounts(ctx, f.Repository, f.Pain, *f.MergedAt); err == nil {
+			err = s.Advice.RecordAdviceFixAfter(ctx, f.Repository, f.FixID, after)
 		}
-		imp := s.resolveImpact(ctx, repo, f.Pain, f)
-		if imp.Helped {
-			continue
-		}
-		if cat, ok := advice.FixByID(f.FixID); ok && cat.RuleText != "" {
-			out = append(out, cat.RuleText)
+		if err != nil {
+			s.log().WarnContext(ctx, "advice fix not counted", "repository", logSafe(f.Repository), "fix", f.FixID, errAttr(err))
+			return ""
 		}
 	}
-	return out
+	return advice.ImpactLine(f.Pain, advice.Counts{Pain: f.BeforePain, Total: f.BeforeTotal}, advice.Counts(after))
+}
+
+// painCounts counts repo's finished tasks in the days from start, and those with pain.
+func (s *Server) painCounts(ctx context.Context, repo, pain string, start time.Time) (store.PainCounts, error) {
+	phases, notSources := advice.Countable()
+	return s.Advice.PainWindowCounts(ctx, store.PainWindow{Repository: repo, Pain: pain,
+		Start: start, End: start.Add(advice.ImpactWindow), Ended: phases, Nobody: notSources})
 }
 
-// adviceFixAct serves POST /api/advice/fixes: {"repository", "fixId", "act": "send" | "dismiss"}.
-// Only a caller whose task was one of the >=3 recurring tasks in the last 30 days may act.
+// adviceFixAct serves POST /api/advice/fixes: {"repository", "fixId", "act": "send" | "dismiss"}. Both
+// take one of the tasks that brought the fix; dismissing hides it from everyone, so it takes a maintainer.
 func (s *Server) adviceFixAct(w http.ResponseWriter, r *http.Request) {
 	p, ok := s.adviceCaller(w, r)
 	if !ok {
@@ -254,37 +219,29 @@ func (s *Server) adviceFixAct(w http.ResponseWriter, r *http.Request) {
 	if !adviceBody(w, r, &in) {
 		return
 	}
-	if (in.Act != "send" && in.Act != "dismiss") || len(in.Repository) > 140 || !repositoryRE.MatchString(in.Repository) {
-		http.Error(w, "repository and act (send or dismiss) are required", http.StatusBadRequest)
+	fix, known := advice.FixByID(in.FixID)
+	if !known || (in.Act != "send" && in.Act != "dismiss") {
+		http.Error(w, "fixId is a known fix, and act is send or dismiss", http.StatusBadRequest)
 		return
 	}
-	fix, ok := advice.FixByID(in.FixID)
+	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
+	defer cancel()
+	repo := strings.ToLower(in.Repository)
+	maintainer, ok := s.adviceRepository(ctx, w, r, p, repo)
 	if !ok {
-		http.Error(w, "unknown fixId", http.StatusBadRequest)
 		return
 	}
-	ctx, cancel := context.WithTimeout(r.Context(), routeTimeout)
-	defer cancel()
 	now := s.now()
-	repo := strings.ToLower(in.Repository)
-
-	recurring, err := s.Advice.RecurringPains(ctx, p.ID, now.Add(-advice.FixWindow), advice.FixThreshold)
+	mine, err := s.Advice.RecurringPains(ctx, p.ID, repo, now.Add(-advice.FixWindow), advice.FixThreshold)
 	if err != nil {
 		s.adviceDown(w, r, err)
 		return
 	}
-	var match *store.RecurringPain
-	for i := range recurring {
-		if strings.EqualFold(recurring[i].Repository, repo) && recurring[i].Pain == fix.Pain {
-			match = &recurring[i]
-			break
-		}
-	}
-	if match == nil {
+	i := slices.IndexFunc(mine, func(m store.RecurringPain) bool { return m.Pain == fix.Pain })
+	if i < 0 || (in.Act == "dismiss" && !maintainer) {
 		http.Error(w, "not permitted", http.StatusForbidden)
 		return
 	}
-
 	if in.Act == "dismiss" {
 		if err := s.Advice.DismissAdviceFix(ctx, repo, fix.ID, fix.Pain, fix.Kind, now); err != nil {
 			s.adviceDown(w, r, err)
@@ -294,72 +251,71 @@ func (s *Server) adviceFixAct(w http.ResponseWriter, r *http.Request) {
 		w.WriteHeader(http.StatusNoContent)
 		return
 	}
-
 	existing, found, err := s.Advice.AdviceFixByKey(ctx, repo, fix.ID)
-	if err != nil {
+	switch {
+	case err != nil:
 		s.adviceDown(w, r, err)
-		return
-	}
-	if found && (existing.State == "sent" || existing.State == "merged") && existing.URL != "" {
-		writeJSON(w, struct {
-			URL  string `json:"url"`
-			Kind string `json:"kind"`
-		}{URL: existing.URL, Kind: fix.Kind})
-		return
+	case found && existing.State == "dismissed":
+		http.Error(w, "The maintainers of this repository have dismissed this suggestion.", http.StatusConflict)
+	case found && existing.URL != "":
+		writeJSON(w, adviceFixSent{Status: "sent", Kind: fix.Kind, URL: existing.URL})
+	default:
+		s.sendFix(ctx, w, r, p, fix, mine[i], now)
 	}
+}
+
+// adviceFixSent is what Send did: sent, with the pull request or issue; or already, when the repository
+// had the rule and nothing was sent.
+type adviceFixSent struct {
+	Status string `json:"status"`
+	Kind   string `json:"kind"`
+	URL    string `json:"url,omitempty"`
+}
 
-	if s.AdviceFixes == nil {
+func (s *Server) sendFix(ctx context.Context, w http.ResponseWriter, r *http.Request, p authn.Principal, fix advice.Fix, pain store.RecurringPain, now time.Time) {
+	tok, _, err := s.skillTokenFor(p)
+	switch {
+	case s.AdviceFixes == nil:
 		http.Error(w, "recommendations unavailable", http.StatusServiceUnavailable)
 		return
-	}
-	tok, system, err := s.skillTokenFor(p)
-	switch {
 	case err != nil:
 		s.adviceDown(w, r, err)
 		return
-	case !system && tok == "":
+	case tok == "":
 		http.Error(w, "not permitted", http.StatusForbidden)
 		return
 	}
-
-	req := runrequest.AdviceFixRequest{
-		Repository: in.Repository,
-		FixID:      fix.ID,
-		TaskCount:  match.Count,
-		RoomIDs:    match.RoomIDs,
-	}
-	if fix.Kind == advice.FixKindRule {
-		req.ReplaceFirst = s.unhelpfulRuleTexts(ctx, repo, now)
+	// The counts come first: once the fix is on GitHub, only its record is left to write.
+	before, err := s.painCounts(ctx, pain.Repository, fix.Pain, now.Add(-advice.ImpactWindow))
+	if err != nil {
+		s.adviceDown(w, r, err)
+		return
 	}
-	res, err := s.AdviceFixes.SendAdviceFix(ctx, tok, req)
+	rooms := pain.RoomIDs[:min(len(pain.RoomIDs), advice.MaxFixTasks)]
+	res, err := s.AdviceFixes.SendAdviceFix(ctx, tok, runrequest.AdviceFixRequest{
+		Repository: pain.Repository, FixID: fix.ID, TaskCount: pain.Count, RoomIDs: rooms})
 	if err != nil {
 		s.Metrics.AdviceFix(ctx, fix.Kind, "error")
 		var refused *runrequest.RuleRefusedError
-		if errors.As(err, &refused) {
-			msg := refused.Message
-			if msg == "" {
-				msg = "the fix could not be sent"
-			}
-			http.Error(w, msg, refused.Status)
+		if errors.As(err, &refused) && refused.Message != "" {
+			http.Error(w, refused.Message, refused.Status)
 			return
 		}
 		s.adviceDown(w, r, err)
 		return
 	}
-	if err := s.Advice.RecordAdviceFixSent(ctx, store.AdviceFix{
-		Repository: repo,
-		FixID:      fix.ID,
-		Pain:       fix.Pain,
-		Kind:       fix.Kind,
-		URL:        res.URL,
-		TaskRooms:  match.RoomIDs,
-	}, now); err != nil {
+	out := adviceFixSent{Status: "sent", Kind: fix.Kind, URL: res.URL}
+	if res.URL == "" {
+		out.Status = "already"
+		err = s.Advice.DismissAdviceFix(ctx, pain.Repository, fix.ID, fix.Pain, fix.Kind, now)
+	} else {
+		err = s.Advice.RecordAdviceFixSent(ctx, store.AdviceFix{Repository: pain.Repository, FixID: fix.ID, Pain: fix.Pain, Kind: fix.Kind,
+			URL: res.URL, TaskRooms: rooms, BeforePain: before.Pain, BeforeTotal: before.Total}, now)
+	}
+	if err != nil {
 		s.adviceDown(w, r, err)
 		return
 	}
-	s.Metrics.AdviceFix(ctx, fix.Kind, "sent")
-	writeJSON(w, struct {
-		URL  string `json:"url"`
-		Kind string `json:"kind"`
-	}{URL: res.URL, Kind: fix.Kind})
+	s.Metrics.AdviceFix(ctx, fix.Kind, out.Status)
+	writeJSON(w, out)
 }
--- a/internal/metrics/metrics.go
+++ b/internal/metrics/metrics.go
@@ -648,7 +648,7 @@ var (
 	adviceAnswers    = map[string]bool{advice.OffCourse: true, advice.NotDone: true, advice.HardToReview: true, advice.Other: true, advice.Fine: true, "closed": true}
 	adviceResults    = map[string]bool{"offered": true, "shown": true, "kept": true, "used": true, "dismissed": true}
 	adviceFixKinds   = map[string]bool{advice.FixKindRule: true, advice.FixKindIssue: true}
-	adviceFixResults = map[string]bool{"sent": true, "dismissed": true, "merged": true, "error": true}
+	adviceFixResults = map[string]bool{"sent": true, "already": true, "dismissed": true, "merged": true, "closed": true, "error": true}
 )
 
 // AdviceAsked counts one recommendations question asked for an ended task. Safe on a nil *Set.
@@ -679,7 +679,7 @@ func (s *Set) AdviceTip(ctx context.Context, entry, result string) {
 		attribute.String("result", closed(adviceResults, result))))
 }
 
-// AdviceFix counts one stage-2 repository fix outcome (sent, dismissed, merged, error) by kind
+// AdviceFix counts one stage-2 repository fix outcome (sent, already, dismissed, merged, closed, error) by kind
 // (rule, issue). Values outside the closed sets count as other. Safe on a nil *Set.
 func (s *Set) AdviceFix(ctx context.Context, kind, result string) {
 	if s == nil {
````

- [ ] **Step 7: Run the tests again**

```bash
go vet ./... && go test -count=1 ./internal/advice ./internal/store ./internal/runrequest ./internal/humanapi ./internal/metrics
```

Expected: every test passes.

- [ ] **Step 8: Commit**

```bash
git add internal/advice internal/humanapi internal/metrics internal/runrequest internal/store
git commit -m "fix(advice)!: a repository's fixes are listed there, sent once, and followed on GitHub"
```

## Task 6: A stopped task counts by itself

**Files:**
- Modify: `internal/humanapi/advice.go`
- Test: `internal/humanapi/advice_test.go`

- [ ] **Step 1: Write the failing tests**

````diff
--- a/internal/humanapi/advice_test.go
+++ b/internal/humanapi/advice_test.go
@@ -477,8 +477,14 @@ func TestAStoppedTaskBringsATipAndNoQuestion(t *testing.T) {
 	f.Phase, f.Reason = "Escalated", "budget-task"
 	st := newFakeAdvice()
 	e := endedRoom(t, st, f)
-	if _, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); !strings.Contains(body, `"ask":false`) || !strings.Contains(body, `"entry":"smaller"`) || st.rows() != 0 {
-		t.Fatalf("%s, %d rows (GET on stopped must not write)", body, st.rows())
+	for range 2 { // a retried GET writes the same row, and never the tip
+		if _, body := doReq(t, e, http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); !strings.Contains(body, `"ask":false`) || !strings.Contains(body, `"entry":"smaller"`) || len(st.tips) != 0 {
+			t.Fatalf("%s, %d tips", body, len(st.tips))
+		}
+	}
+	// Kept without a word from the person: three such tasks are a repeated problem of the repository.
+	if got := st.answers["human:dev1|"+roomID]; len(st.answers) != 1 || got.Answer != advice.Stopped || got.repository != "acme/web" {
+		t.Fatalf("recorded %+v", st.answers)
 	}
 	if code, _ := doReq(t, e, http.MethodPost, "/api/advice/tips", `{"repository":"acme/web","entry":"scope","act":"kept","room":"`+roomID+`"}`, header("dev1")); code != http.StatusNotFound {
 		t.Fatalf("unmatched entry for stopped room: %d, want 404", code)
@@ -507,8 +513,8 @@ func TestTheAskSwitchCoversAStoppedTask(t *testing.T) {
 	f.Phase, f.Reason = "Escalated", "budget-task"
 	st := newFakeAdvice()
 	st.prefs["human:dev1"] = store.AdvicePrefs{Start: true}
-	if _, body := doReq(t, endedRoom(t, st, f), http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); strings.TrimSpace(body) != `{"ask":false}` {
-		t.Fatalf("switched off, still shown: %s", body)
+	if _, body := doReq(t, endedRoom(t, st, f), http.MethodGet, "/api/rooms/"+roomID+"/advice", "", header("dev1")); strings.TrimSpace(body) != `{"ask":false}` || st.rows() != 0 {
+		t.Fatalf("switched off, still shown or recorded: %s, %d rows", body, st.rows())
 	}
 }
 
````

- [ ] **Step 2: Run them, and see them fail**

```bash
go test -count=1 ./internal/humanapi
```

Expected: `TestAStoppedTaskBringsATipAndNoQuestion` fails with `recorded map[]`.

- [ ] **Step 3: Write the code**

````diff
--- a/internal/humanapi/advice.go
+++ b/internal/humanapi/advice.go
@@ -188,8 +188,17 @@ func (s *Server) adviceOf(ctx context.Context, room *v1alpha1.Room, t advice.Tas
 		if !prefs.Ask {
 			return out, nil
 		}
-		// Compute stopped tips purely on read (idempotent under Ingress/Envoy retries); POST /api/advice/tips
-		// persists the row once the user keeps or dismisses it.
+		// Maku knows the answer, and keeps it so that a repository's repeated problems count this task: a
+		// retried GET writes the same row. The tip is computed on read; POST /api/advice/tips persists it
+		// once the user keeps or dismisses it.
+		if said.Answer != advice.Stopped {
+			if err := s.Advice.AnswerAdvice(ctx, p.ID, room.Name, advice.Stopped); err != nil {
+				return out, err
+			}
+			if err := s.Advice.RecordAdviceRepository(ctx, p.ID, room.Name, room.Spec.Repository); err != nil {
+				return out, err
+			}
+		}
 		out.Answer = advice.Stopped
 	case said.Answer == "":
 		if !prefs.Ask {
````

- [ ] **Step 4: Run the tests again**

```bash
go test -count=1 ./internal/humanapi
```

Expected: every test passes.

- [ ] **Step 5: Commit**

```bash
git add internal/humanapi
git commit -m "fix(advice): a stopped task counts towards the repeated ones"
```

## Task 7: Documentation

**Files:**
- Modify: `web/DESIGN.md`
- Modify: `website/content/docs/reference/api.md`
- Modify: `website/content/docs/reference/metrics.md`
- Modify: `website/content/docs/use/learning/skill-authoring.md`
- Modify: `website/content/docs/use/recommendations.md`

- [ ] **Step 1: Say what is true now**

````diff
--- a/web/DESIGN.md
+++ b/web/DESIGN.md
@@ -774,18 +774,9 @@ Recommendations stay quiet beside Maku's main workflow: one line under an ended
 outcome (`.advice`), one line at the bottom of the **New task** form (`.new-task-tip`; with the
 plan when the repository is on **Auto**), and a bell
 icon (`.bell`) immediately before the theme toggle (and inside **More** on a phone). The bell is
-hidden until the person has at least one tip, repository fix, day-one readiness check, or
-maintainer skill suggestion, carries no numeric badge (only a dot for unseen open tips, open
-recurring fixes, or day-one readiness checks), and keeps the two switches at the bottom of its
-panel as well as on `/system`.
-
-Inside the bell panel, non-empty sections are separated by 1 px hairlines: **Open** and **History**
-tips, **Repository fixes** (open recurring fixes with anonymous **Send to maintainers** /
-**Dismiss** actions, sent fixes linking to the opened PR or issue, and merged fixes showing 30-day
-before/after counts in tabular numerals), **Day-one readiness** checks for maintainers with a
-per-repository **Dismiss**, and **Skills for maintainers** (links to the repository's Skills tab,
-trusted-source import candidates pinned to a commit in mono, and at most one `outLink` to a public
-GitHub search).
+hidden until the person has at least one tip, carries no numeric badge (only a dot for unseen open
+tips), and keeps the two switches at the bottom of its panel as well as on `/system`. It holds the
+person's own tips only: **Open**, then **History**.
 
 A press that fails leaves the item in place and says so inline in `--destructive-text`; a press
 that works moves the focus to the status line. The question starts with its reason. In **More** the
--- a/website/content/docs/reference/api.md
+++ b/website/content/docs/reference/api.md
@@ -565,17 +565,16 @@ Errors before a WebSocket upgrade are plain-text HTTP errors.
 | `GET /api/projects` | The [projects]({{< relref "/docs/concepts/projects.md" >}}) the caller may read, one [row](#get-apiprojects) each; `?closed=1` adds the closed ones. Registered while `human.projects.enabled` is on; off, `404` |
 | `GET /api/projects/{id}` | One project as the caller may read it: [`project/v1`](#get-apiprojectsid) |
 | `PUT` / `DELETE /api/subscriptions/{kind}/{id}` | Sets (`{"mode": "follow" \| "mute"}` → `200 {kind, id, mode, updatedAt}`) or deletes (`204`) the caller's explicit subscription on a readable `room` or `project` (`id` is an 8-character id). Checks target read access first; unreadable and missing targets both answer `404` |
-| `GET` / `POST /api/rooms/{id}/advice` | Caller-only recommendations for an ended task (`GET` returns `{"ask", "why"?, "answer"?, "tip"?}`, where `why` is the signal behind the question: `closed`, `reverted`, `handed_back`, `changes_asked`, `human_commits` or `steered`; `POST {"answer"}` records `off_course`, `not_done`, `hard_to_review`, `other`, `fine` (nothing was wrong) or `closed`). Read-only for `stopped` tasks; absent (`404`) when `human.recommendations.enabled` is `false`. A configured chat provider's sponsored principal may call on behalf of an active linked user via `?user=<chatUser>` (enforcing `SponsoredRepositories` and Lock 3); other sponsored callers get `403` |
+| `GET` / `POST /api/rooms/{id}/advice` | Caller-only recommendations for an ended task (`GET` returns `{"ask", "why"?, "answer"?, "tip"?}`, where `why` is the signal behind the question: `closed`, `reverted`, `handed_back`, `changes_asked`, `human_commits` or `steered`; `POST {"answer"}` records `off_course`, `not_done`, `hard_to_review`, `other`, `fine` (nothing was wrong) or `closed`). `GET` records `stopped` for a task that stopped before its end; absent (`404`) when `human.recommendations.enabled` is `false`. A configured chat provider's sponsored principal may call on behalf of an active linked user via `?user=<chatUser>` (enforcing `SponsoredRepositories` and Lock 3); other sponsored callers get `403` |
 | `GET /api/advice` | Caller's tips (`{tips, ask, start}`) for the bell, the start form and `/system` switches. On a tip, `startLine` is its words at a start and `atStart` says the next start on its repository shows it. Returns `404` when recommendations are disabled |
 | `GET /api/advice/digest` | `?repository=<owner/name>&days=7` (`days` 1–90, default 7). Maintainer-only (write access on the repository, or a repository-scoped sponsored chat principal) aggregate counts for the window: `{"repository", "days", "answers", "tipsOffered", "tipsUsed", "tipsKept", "tipsDismissed", "fixesSent"}`. Never names or lists any individual; returns `404` when recommendations are disabled |
-| `GET /api/advice/skills` | Maintainer skill suggestions for the bell (`{repositories: [{repository, cards, imports?, publicSkills?}], publicSkills?}`). Reuses `skillrec` across the repositories where the caller has write access (or `?repo=owner/name`, `403` when not a maintainer), adds matching commit-pinned `skill: import` drafts from configured `skills.trustedSources`, and builds a browser-only GitHub search link (`publicSkills`, optional `?stack=`) without running any server-side search. Returns `404` when recommendations are disabled; `403` for sponsored callers |
 | `POST /api/advice/tips` | `{"repository", "entry", "act", "room"?}` → `204`. `act` is `shown`, `kept`, `used` or `dismissed`; `room` materializes an unpersisted `stopped` tip on `kept`/`dismissed`. Also accepts delegated `?user=<chatUser>` from a configured chat provider for allowed repositories |
 | `POST /api/advice/seen` | `204`. Marks the caller's open tips seen to clear the bell's unread dot without extending retention |
 | `PUT /api/advice/switches` | `{"ask", "start"}` → `204`. Saves the caller's two recommendation switches |
 | `GET /api/advice/readiness` | Day-one repository readiness check (`{"items": [{"repository", "findings": [{"id", "title", "detail"}]}]}`) for maintainers (verified GitHub write access) of repositories with zero finished tasks and not yet dismissed by the caller. Shares its three rules (`no_agents_md`, `no_declared_checks`, `no_acceptance_template`) with `maku repo check`. Non-maintainers receive `{"items": []}`; sponsored callers get `403`; returns `404` when `human.recommendations.enabled` is `false` |
 | `POST /api/advice/readiness/dismiss` | `{"repository": "owner/name"}` → `204`. Marks the day-one readiness check dismissed for the caller and repository so it is shown once. Requires maintainer write access (`403` otherwise); returns `404` when recommendations are disabled |
-| `GET /api/advice/fixes` | Stage-2 recurring-pain repository fixes (`{"fixes": [...]}`) for repositories where the caller had at least one of 3+ tasks with the same pain in the last 30 days, plus 30-day before/after count impacts for merged fixes on repositories the caller maintains. Never exposes who was asked, answered or sent a fix; `404` when `human.recommendations.enabled` is `false` |
-| `POST /api/advice/fixes` | `{"repository", "fixId", "act": "send" \| "dismiss"}` → `200 {"url", "kind"}` on `send` (opens an anonymous `AGENTS.md` rules PR or a plain GitHub issue without `factory/ready` and without a "filed by" line via the factory's `POST /v1/advice/fixes`) or `204` on `dismiss`. `403` when the caller did not have one of the recurring tasks |
+| `GET /api/advice/fixes` | `?repository=<owner/name>`. The repository's recurring-pain fixes for a caller who can read it (`403` otherwise): `{"fixes": [{"repository", "fixId", "pain", "kind", "title", "summary", "text", "source", "state", "taskCount"?, "canDismiss"?, "url"?, "sentAt"?, "mergedAt"?, "outcome"?}]}`. `state` is `open` (listed only for a caller with one of the 3+ tasks that had the pain in the last 30 days), `sent` or `merged` (listed for every reader, a merged one for 90 days). The state of a sent fix is read from GitHub on each call. `outcome` gives the counts before and after, from 30 days after the merge. Never tells who was asked, answered or sent a fix; `404` when `human.recommendations.enabled` is `false` |
+| `POST /api/advice/fixes` | `{"repository", "fixId", "act": "send" \| "dismiss"}` from a caller with one of the tasks (`403` otherwise). `send` → `200 {"status", "kind", "url"?}`: `sent`, with the `AGENTS.md` pull request or the plain GitHub issue (no `factory/ready` label, no "filed by" line), or `already` when the repository has the rule and nothing was sent; `409` once a maintainer dismissed it. `dismiss` → `204`, needs write access, and hides the fix from everyone for 90 days |
 | `GET /v1/ws?room=<id>` | The live room, over WebSocket |
 | `POST /mcp` | The [MCP server](#post-mcp) a coding agent reaches, directly or through `maku mcp`, when `human.mcp.enabled`; else `404` |
 | `POST /api/chat/verify` | Edge-event signature verification (`transport: events` only) for non-write callbacks and non-write `block_actions` clicks, so the adapter never holds `signing-secret` ([`/api/chat/verify`](#post-apichatverify)) |
--- a/website/content/docs/reference/metrics.md
+++ b/website/content/docs/reference/metrics.md
@@ -81,7 +81,7 @@ Prometheus metric series exported by the broker, its MCP servers, the Slack adap
 | `maku_rooms_advice_questions_total` | counter | — | Stage-1 recommendations questions asked for ended tasks. No repository or person label |
 | `maku_rooms_advice_answers_total` | counter | `answer` | Stage-1 recommendations answers (`off_course`, `not_done`, `hard_to_review`, `other`, `fine`, `closed`). No repository or person label |
 | `maku_rooms_advice_tips_total` | counter | `entry`, `result` | Stage-1 recommendations tips by catalogue entry id (`other` outside the built-in set) and result (`offered`, `shown`, `kept`, `used`, `dismissed`). No repository or person label |
-| `maku_rooms_advice_fixes_total` | counter | `kind`, `result` | Stage-2 recommendations repository fixes by kind (`rule`, `issue`, `other`) and result (`sent`, `dismissed`, `merged`, `error`, `other`). No repository or person label |
+| `maku_rooms_advice_fixes_total` | counter | `kind`, `result` | Repository fixes by kind (`rule`, `issue`, `other`) and result (`sent`, `already` when the repository had the rule, `dismissed`, `merged`, `closed` on GitHub without merging, `error`, `other`). No repository or person label |
 
 
 ### MCP server metrics
--- a/website/content/docs/use/learning/skill-authoring.md
+++ b/website/content/docs/use/learning/skill-authoring.md
@@ -149,15 +149,6 @@ Each card lists its evidence and offers:
 - **Find more** (maintainers, when `human.skillRecommendations` is configured): runs the on-demand
   90-day model pass described above.
 
-### Maintainer suggestions in the bell {#maintainer-bell-suggestions}
-
-When `human.recommendations.enabled` is on, maintainers can also fetch their skill recommendations
-across all maintained repositories via `GET /api/advice/skills`. It reuses the same `skillrec` cards
-from the Skills tab, adds commit-pinned `skill: import` drafts when a configured trusted source in
-`skills.trustedSources` matches a recurring failing check or repository stack, and provides a
-browser-only GitHub search link (for example, **Browse public Terraform skills on GitHub**) built
-from sanitized stack names without running any server-side search or fetching external text.
-
 ## The outcome line {#the-outcome-line}
 
 Each skill shows its last 30 days of ended public-room tasks (internal-class rooms are excluded):
--- a/website/content/docs/use/recommendations.md
+++ b/website/content/docs/use/recommendations.md
@@ -24,8 +24,8 @@ The line starts with the reason. Press **Nothing** when nothing was wrong: it br
 tells the install how often the question is misplaced.
 
 Tasks that stopped on a budget, stalled or got stuck skip the question and show the `smaller` tip
-directly (without writing a row until you keep or dismiss it). Routines, schedules, adopted
-updates and RunLore tasks never ask.
+directly: Maku records that they stopped, and the tip only once you keep or dismiss it. Routines,
+schedules, adopted updates and RunLore tasks never ask.
 
 ## Who sees it
 
@@ -61,27 +61,24 @@ tip, only **Noted.** and **Change**.
   **Auto** the tip comes with the plan: **Add** then changes your request, so press **Plan** again.
 - Tips also appear once in `maku start` and the MCP start form.
 - The **bell** icon sits beside the theme button (and in **More** on a phone) once you have at
-  least one tip, repository fix, day-one readiness item, or maintainer skill suggestion. A dot
-  marks unseen open tips, open recurring fixes, or day-one readiness checks; opening the panel
-  clears unseen tips.
-
-## Repository fixes, readiness, and skills
-
-When the install exposes the Stage 2 and Stage 3 endpoints under `human.recommendations.enabled`,
-the bell groups three additional sections by repository (omitting any empty section):
-
-- **Repository fixes.** When the same pain recurs across three tasks in 30 days, anyone involved
-  sees the proposed repository change with **Send to maintainers** (which opens a rules pull
-  request or an issue anonymously, without naming who answered or sent it) and **Dismiss**. Once
-  sent, the row links to the pull request or issue; 30 days after a fix merges, it shows the
-  before-and-after counts for that pain.
-- **Day-one readiness.** Maintainers of a repository with no finished tasks see a one-time
-  readiness check (missing `AGENTS.md`, declared checks, or acceptance-check template) with a
-  **Dismiss** button.
-- **Skills for maintainers.** Maintainers see skill suggestions linked to the repository's
-  **Skills** tab, trusted-source skill import candidates pinned to a commit (with **Copy import
-  draft** when a draft is provided), and a quiet external search link to browse public skills on
-  GitHub when offered.
+  least one tip. A dot marks tips you have not seen; opening the panel clears it.
+
+## Fixes for the whole repository
+
+When three tasks of a repository had the same problem in 30 days, Maku suggests a change to the
+repository itself. The [fixes routes]({{< relref "/docs/reference/api.md" >}}) serve it:
+
+- **Before it is sent**, only the people whose tasks had the problem see it. One of them sends it,
+  or a maintainer among them dismisses it for everyone, for 90 days.
+- **Sending** opens a pull request that adds a rule to `AGENTS.md`, or an issue. It gives the number
+  of tasks and links the latest 20. It names nobody, but a teammate who opens the tasks can see who
+  started them. Sending twice opens nothing new, and a rule the repository already has is not sent.
+- **After that**, everyone who can read the repository sees where it went. Closing it on GitHub
+  counts as a no: Maku does not suggest it again for 90 days.
+- **30 days after it is merged**, two counts say what changed, such as "Off course: 3 of 10 finished
+  tasks before, 4 of 20 after". A count below 3 reads "fewer than 3", so that nobody's own answer
+  shows. Maku draws no conclusion from them: a fix is suggested when a problem is at its worst, so
+  some drop is normal.
 
 ## Controls and storage
 
````

- [ ] **Step 2: Check**

```bash
hack/docs.sh && hack/names.sh && hack/claims.sh && hack/vocabulary.sh
```

Expected: each ends without an error.

- [ ] **Step 3: Commit**

```bash
git add web/DESIGN.md website/content
git commit -m "docs(advice): the bell holds tips, and the repository's fixes have their own rules"
```

## Finish

- [ ] **Step 1: The whole gate**

```bash
task check
```

Expected: exit 0.

- [ ] **Step 2: What the tests cannot show**

In a browser, at 1280 and 390 px: open the bell, press **Dismiss** on a tip, and check that the panel stays open, says what happened and keeps the keyboard focus.

- [ ] **Step 3: Open the pull request**

Title: `fix(advice)!: repair the bell and the repository fixes`. Say what was checked and what was not.
