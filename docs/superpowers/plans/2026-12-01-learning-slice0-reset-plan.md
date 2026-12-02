# Learning slice 0, reset: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Remove the November learning implementation from `main`, keep it recoverable under a tag,
and leave `main` with no learning feature and docs that say so.

**Architecture:** Pure removal, in dependency order so the tree compiles after every task: surfaces
first, then the factory side, then the control plane and its store, then charts, harness and docs.
One field survives: `Task.spec.learning.withoutRecall` and its request plumbing, which slice 1 uses.

**Tech Stack:** Go, TypeScript (vitest), Helm, Python, Hugo.

**Spec:** [`docs/superpowers/specs/2026-12-01-learning-teach-first-design.md`](../specs/2026-12-01-learning-teach-first-design.md) (L4, L10, Delivery slice 0).

## Global Constraints

- `task check` exits 0 at the end of every task (CLAUDE.md quality gate). Store tests need Docker.
- Every `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- Conventional commits, one concern per commit; no `Co-Authored-By` trailer.
- Generated files are regenerated, never hand-edited: `task crd:gen` (CRDs, deepcopy, chart CRD
  copies), `task install:schemas` (`internal/install/schema/*.json`), `task ui:check` (the committed
  `internal/humanapi/ui/dist/` bundle).
- Kept on purpose: `TaskSpec.Learning` / `TaskLearning{WithoutRecall}` (`api/factory/v1alpha1/task_types.go:204-215`)
  with its CEL rule (`:90`), `internal/factory/api/tasks.go:68-70,492-493`,
  `internal/runrequest/tasks.go:34-35,318-319`, `internal/humanapi/runcreate.go:83,310,444`, and the
  `learning_` → `maku_learning_` case in `metrics.MakuName` (`internal/metrics/metrics.go:102-103`).
- Done means this command prints nothing:

```bash
git grep -n -i -E 'internal/learning|maku-learning|learning_owner|learning_api|PrepareRunLearning|LearningBuildInfo|AnnLearning|AGENT_LEARNING|MAKU_LEARNING|FactoryLearning|RepositoryLearning|mountLearning|learning-explain' \
  -- . ':!docs/superpowers' ':!website/content/docs/decisions'
```

## Review Focus

1. **A cluster running `main` has `spec.learning` on a `Factory` or `Repository` object.** Strict
   decode would refuse the whole object with an "unknown field" error and no hint. Expected: the
   loader refuses with `spec.learning was removed (ADR-0063): delete it from Factory/<name>` (Task 2).
2. **A database bootstrapped with `--learning` still has the `learning` schema and six roles.** The
   broker's migrate and `maku db bootstrap` must succeed and leave them alone, and the docs give the
   two statements that drop them (Tasks 3 and 6).
3. **A chart upgrade from a `main` install with learning workloads.** `helm upgrade` removes them;
   no template or schema still accepts `learning.*` values silently. Expected: an old
   `learning.enabled` value fails `helm lint --strict` against the schema (Task 4).
4. **An `AgentRun` created on `main` carries learning annotations.** With the admission rule gone,
   updating such a run must still succeed (Task 2's admission test).
5. **A bookmarked `/learning` URL or a link to the removed docs pages.** The SPA path answers 404 and
   the docs URLs redirect to the in-development page (Tasks 1 and 6).

---

### Task 0: Tag the attempt

**Files:** none.

- [ ] **Step 1: Create the annotated tag on the commit before any removal**

```bash
git tag -a learning-v1-attempt -m "November developer-journey learning attempt, removed by ADR-0063" "$(git merge-base HEAD origin/main)"
git show --no-patch learning-v1-attempt
```

Expected: the tag points at the `main` commit this branch started from.

- [ ] **Step 2: Record it for the owner.** Pushing the tag (`git push origin learning-v1-attempt`) is
  the owner's action at merge time; list it in the PR description's checklist.

### Task 1: Remove the human surfaces

**Files:**
- Delete: `internal/humanapi/learning.go`, `learning_test.go`, `mcp_learning.go`, `mcp_learning_test.go`, `personal_learning.go`, `personal_learning_test.go`
- Delete: `internal/app/maku_learning.go`, `maku_learning_test.go`, `internal/maku/learning.go`, `learning_test.go`
- Delete: `internal/chat/slack/learning.go`, `learning_test.go`, `learning_digest.go`, `learning_digest_test.go`
- Delete: `internal/intent/learning.go`, `learning_test.go`; `internal/mcp/learning.go`, `learning_test.go`
- Delete: `web/src/learning.ts`, `learning-api.ts`, `learning-explain.ts`, `learning-value.ts`, `web/test/learning*.test.ts`
- Modify: `internal/humanapi/server.go:189-195,381-386`; `internal/humanapi/mcp.go:120-121`; `internal/humanapi/handoff.go:1630-1641` (drop `WithoutRecall` from the start body and its refusal text)
- Modify: `internal/app/maku.go:405-406`; `web/src/main.ts:6,32`; `web/src/room.ts:28,67`; `web/src/settingslink.ts:9,64-108`; `web/src/newtask.ts:394-413,484-489`; `web/src/app.css` (the learning rules from `:1859`, and `.learning-nav-link` at `:1490`)
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Produces: `startHandoff(id: string, hash: string)` in `web/src/newtask.ts` without the third argument; `NavSection = "rooms" | "routines" | "settings"`.

- [ ] **Step 1: Write the failing tests**
  - `internal/humanapi/handoff_test.go`: `TestHandoffStartRefusesWithoutRecall` posts
    `{"hash":"…","withoutRecall":true}` and asserts `400` with code `invalid_arguments`.
  - `web/test/settingslink.test.ts`: `mountPrimaryNav` renders exactly Rooms, Routines, Settings and
    issues no request to `/api/learning`.
  - `internal/humanapi/server_test.go`: `TestLearningPathIsNotServed` asserts `GET /learning` is `404`.
- [ ] **Step 2: Run them to verify they fail:** `go test ./internal/humanapi -run 'TestHandoffStartRefusesWithoutRecall|TestLearningPathIsNotServed'` and `cd web && npx vitest run test/settingslink.test.ts`. Expected: FAIL.
- [ ] **Step 3: Delete the files and edit the call sites listed above.**
- [ ] **Step 4: Run** `go build ./... && go test -race ./internal/humanapi ./internal/app ./internal/chat/... ./internal/intent ./internal/mcp ./internal/maku` and `task ui:test ui:check`. Expected: PASS, and the rebuilt bundle is committed.
- [ ] **Step 5: Commit** `refactor(learning)!: remove the learning human surfaces`.

### Task 2: Remove the factory side and the CRD fields

**Files:**
- Delete: `internal/factory/reconciler/learning.go`, `learning_test.go`, `learning_prompt.go`, `learning_prompt_test.go`
- Delete: `internal/factory/configsource/learning_variant.go`, `learning_variant_test.go`
- Delete: `internal/factory/config/learning.go`, `learning_test.go`
- Delete: `internal/runctl/learning_image_test.go`
- Modify: `internal/factory/reconciler/reconciler.go:45,238-243`; `internal/factory/config/config.go:175-176,434-435,1915,2420,2453`; `api/factory/v1alpha1/factoryconfig_types.go:102-104,216-219`
- Modify: `api/v1alpha1/agentrun_types.go:47-49,146-178`; `internal/factory/runs/runs.go:98-105,208-214,326,488-520,573`; `internal/runctl/objects.go:64-78`; `internal/runctl/pod.go:184-201,266`
- Modify: `internal/factory/minter/roles.go:42,47,83,94` (+ `roles_test.go`); `internal/factory/resources/assemble.go:81,438`
- Modify: `charts/maku/templates/run-pod-policy.yaml:70-72`; `charts/maku/tests/admission/agentrun_test.go:98-100`
- Regenerate: `task crd:gen` (CRDs, deepcopy, `charts/agent-factory-crds/files/*`), the umbrella goldens `charts/agent-factory/tests/golden/{demo,production-cnref-like}.yaml`

**Interfaces:**
- Produces: `config.ErrLearningRemoved` (sentinel) returned by the Factory and Repository loaders when the raw object has a `spec.learning` key.

- [ ] **Step 1: Write the failing tests**
  - `internal/factory/config/config_test.go`: `TestSpecLearningIsRefusedWithAPointer`, table over a
    `Factory` and a `Repository` manifest each carrying `learning: {mode: observe}`; asserts
    `errors.Is(err, ErrLearningRemoved)` and that `err.Error()` contains
    `spec.learning was removed (ADR-0063): delete it from Factory/` (resp. `Repository/`) and the object name.
  - `charts/maku/tests/admission/agentrun_test.go`: an `AgentRun` created with the old annotation
    `agents.ogenki.io/learning-manifest-sha` can be updated with a changed value (the rule is gone).
  - `internal/factory/minter/roles_test.go`: `Roles` has no `learning` key.
- [ ] **Step 2: Run them to verify they fail:** `go test ./internal/factory/config -run TestSpecLearningIsRefusedWithAPointer` (FAIL: strict decode's generic error), `go test ./internal/factory/minter`.
- [ ] **Step 3: Remove the code and fields listed above.** In the config loader, check the decoded
  object's `spec` for a `learning` key before strict decoding, and return `ErrLearningRemoved` wrapped
  with the kind and name. This refusal replaces only the unknown-field error, so the object keeps
  its last accepted generation at runtime as any refused object does.
- [ ] **Step 4: Run** `task crd:gen && task crd:check chart:check && go test -race ./internal/factory/... ./internal/runctl ./api/... ./charts/maku/tests/admission/...`. Expected: PASS.
- [ ] **Step 5: Commit** `refactor(learning)!: remove learning from the factory, the run controller and the CRDs`.

### Task 3: Remove the control plane and its store

**Files:**
- Delete: `cmd/maku-learning/`, `images/maku-learning/`, `internal/app/learning.go`, `internal/app/learning_test.go`, `internal/learning/` (all), `hack/e2e-learning/`
- Delete: `internal/store/learning.go`, `learning_models.go`, `learning_migrate.go`, `learning_migrate_test.go`, `learning_test.go`, `internal/store/learningmigrations/`
- Modify: `internal/store/check.go:29-67,189-` (learning roles, `LearningRoles`, `LearningLoginRoles`, `checkLearningSQL`, `CheckLearning`); `internal/store/bootstrap.go:22-32,133-136,209-223` (`IncludeLearning`) and `bootstrap_test.go`
- Modify: `internal/app/maku_db.go:54-60,83-89,127,147-154`
- Modify: `internal/config/config.go:953-976,1239` (the broker's `Learning LearningConfig{URL, CAFile, TokenFile, Insecure}` and its validation; slice 1 adds a different `learning` block)
- Modify: `internal/metrics/metrics.go:54-59,134-136` (`LearningBuildInfo` and its `NewExporter` case; keep the `learning_` prefix case)
- Modify: `taskfile.yaml:109` (the `learningmigrations` validate line)

**Interfaces:**
- Produces: `store.BootstrapOptions{Database string; RotatePasswords bool; Rand io.Reader}`.

- [ ] **Step 1: Write the failing test** in `internal/store/bootstrap_test.go`:
  `TestBootstrapLeavesLeftoverLearningRolesAlone` creates `learning_owner` and `learning_api` plus
  schema `learning` on the test server, runs `Bootstrap` with `RotatePasswords: true`, and asserts
  it succeeds, creates or rotates only the three `rooms_*` roles, and leaves the two learning roles
  and the schema in place (`to_regrole`, `to_regnamespace`).
- [ ] **Step 2: Run it to verify it fails:** `go test ./internal/store -run TestBootstrapLeavesLeftoverLearningRolesAlone`. Expected: FAIL to compile on the removed option, or the role assertions fail if `IncludeLearning` paths touch them.
- [ ] **Step 3: Delete and edit as listed.** `maku db bootstrap` loses `--learning` and its six
  `--learning-*-secret` flags; its summary names the three room roles only.
- [ ] **Step 4: Run** `go build ./... && go test -race ./internal/store ./internal/app ./internal/metrics && task migrations vuln tidy`. Expected: PASS.
- [ ] **Step 5: Commit** `refactor(learning)!: remove the maku-learning control plane and its schema`.

### Task 4: Remove the chart objects and values

**Files:**
- Delete: `charts/maku/templates/learning-workloads.yaml`, `charts/maku/templates/learning-netpol.yaml`
- Modify: `charts/maku/values.yaml:501-528`, `charts/maku/values.schema.json:445-490`, `charts/maku/tests/render.sh:951-984`
- Modify: `charts/maku-factory/values.yaml:114-120`, `charts/maku-factory/values.schema.json:78-88`
- Regenerate: `task install:schemas`

- [ ] **Step 1: Write the failing test** in `charts/maku/tests/render.sh`: replace the learning
  section with one case asserting `helm lint --strict charts/maku --set learning.enabled=true`
  fails with an `additional properties 'learning'` schema error, and that the default render
  contains no object whose name starts with `maku-learning`. Add the same lint case for
  `charts/maku-factory`.
- [ ] **Step 2: Run** `task chart:check`. Expected: FAIL (both charts still accept `learning`).
- [ ] **Step 3: Delete the templates and the values and schema blocks; run `task install:schemas`.**
- [ ] **Step 4: Run** `task chart:check quickstart:check`. Expected: PASS.
- [ ] **Step 5: Commit** `refactor(charts)!: remove the learning workloads and values`.

### Task 5: Remove the harness module

**Files:**
- Delete: `images/maku-harness/learning.py`, `images/maku-harness/tests/test_learning.py`
- Modify: `images/maku-harness/Dockerfile:79` (drop `learning.py` from the `COPY`)

- [ ] **Step 1: Run** `grep -rn learning images/maku-harness` after the edit. Expected: no output.
- [ ] **Step 2: Run** `task harness:test`. Expected: PASS.
- [ ] **Step 3: Commit** `refactor(harness): remove the unused learning module`.

### Task 6: Remove the learning docs and screenshots

**Files:**
- Delete: `website/content/docs/reference/learning.md`, `website/content/docs/get-started/learning-pilot.md`, `docs/assets/web-ui/learning-1280-{dark,light}.png` (served at `/images/web-ui/` by the site's mount)
- Modify: `website/content/docs/use/learning.md` (add aliases `/docs/reference/learning/` and `/docs/get-started/learning-pilot/`; add a "Leftovers from a `main` install" section)
- Modify, removing the learning mentions: `website/content/docs/_index.md:7-16`, `concepts/architecture.md:36`, `concepts/security.md:264-266`, `get-started/_index.md:12`, `install/observability.md:177`, `reference/_index.md:21-22`, `reference/components.md:27-37,194`, `reference/config.md:203`, `reference/metrics.md` (the learning section, `:233-250`, and `:4,8,20`), `use/_index.md:4-15`, `use/cli.md:118-122`, `use/slack.md:397-399`, `use/web-ui.md:95-99`, `website/layouts/home.html:177-179,203,242-249`

- [ ] **Step 1: Write the "Leftovers" section** with exactly these statements, run as the database superuser after the upgrade:

```sql
DROP SCHEMA IF EXISTS learning CASCADE;
DROP ROLE IF EXISTS learning_api, learning_reflect, learning_evaluate, learning_promote, learning_retention, learning_owner;
```

  and the six Secret names `learning-{owner,api,reflect,evaluate,promote,retention}-dsn` to delete.
- [ ] **Step 2: Edit the pages listed above.**
- [ ] **Step 3: Run** `task docs names` and the Global Constraints grep. Expected: `task` exits 0 and the grep prints nothing.
- [ ] **Step 4: Run** `task check`. Expected: exit 0.
- [ ] **Step 5: Commit** `docs(learning): remove the pages of the withdrawn implementation`.
