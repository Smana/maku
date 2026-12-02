# Developer-journey learning, foundations and stable recall: implementation plan

> **Superseded (2026-12-01)** with its spec by [repository lessons, taught first](../specs/2026-12-01-learning-teach-first-design.md). Do not execute.

**Spec:** [`docs/superpowers/specs/2026-11-29-developer-journey-learning-design.md`](../specs/2026-11-29-developer-journey-learning-design.md) (Q1–Q44).

**Goal:** Establish the learning schema, isolated process identities, journey ingestion, stable variant and recall manifests, and `off`/`observe`/`without_recall` behavior without allowing any generated lesson to influence a run.

**Architecture:** Three sequential PRs. PR 1 adds strict human-owned config and PostgreSQL learning state. PR 2 adds the four `maku-learning` process roles, their APIs, chart, and id-only journey outbox. PR 3 pins stable variant/recall manifests through factory, broker, run-controller, and harness. Reflection and activation remain unimplemented until the [evaluation plan](2026-11-29-developer-journey-learning-evaluation-plan.md); full adaptation lives in the [self-evolution plan](2026-11-29-developer-journey-learning-self-evolution-plan.md).

**Read against:** Maku `origin/main` at `90bcd070`.

| PR | Branch | Tasks | Depends on | Main surface |
|---|---|---|---|---|
| 1 | `feat/learning-foundation-store` | 1–3 | `main` | `api/factory/v1alpha1`, `internal/factory/config`, `internal/store`, `internal/store/learningmigrations` |
| 2 | `feat/learning-control-plane` | 4–7 | PR 1 | `cmd/maku-learning`, `internal/app`, `internal/learning`, `charts/maku`, `charts/maku-factory`, `charts/agent-factory`, factory outbox |
| 3 | `feat/learning-stable-recall` | 8–11 | PR 2 | recall API, broker MCP, factory/run-controller/harness provenance |

## Global constraints

- Execute each implementation PR in a clean worktree from the previous landed PR. `task check` exits 0 before every commit; lint only through `task lint`.
- Every new Go file starts with `// SPDX-License-Identifier: Apache-2.0`; use stdlib `testing`, table-driven cases, hand-written fakes, and `-race` throughout.
- API type changes run `task crd:gen && task crd:check`; chart changes run `task chart:check`; learning migrations run `atlas migrate hash --dir file://internal/store/learningmigrations` and real-PostgreSQL store tests.
- SQL stays in `internal/store`. Learning migrations live in `internal/store/learningmigrations/` with their own ledger (`learning.revisions`) and owner (`learning_owner`); nothing is added to `internal/store/migrations/`, whose `atlas.sum`, `kustomization.yaml` and linear history stay the broker's (spec amendment A2). A migration never widens `rooms_broker`, disables room RLS, or grants a learning role anything on a room table. Store tests prove the negative grants, not only the positive schema.
- Candidate or model-written code never executes in a learning role's process (spec amendment A1). Nothing in this plan executes any.
- `cmd/maku-learning/main.go` only builds context/logger and calls `app.RunLearning`. Servers set all HTTP bounds; streaming exceptions use per-route deadlines. TLS uses `internal/tlsreload`; no `InsecureSkipVerify`.
- Workers use injected clocks, strict config, bounded queues/workers, owned goroutines, and an audited `internal/httpx` client. No payload text in logs, traces, webhook payloads, errors, or metric labels.
- `observe` may capture and evaluate but has zero behavioral influence. No code in this plan may serve quarantined content to a run. `without_recall` means no direct recall; it does not select a different factory adaptation.
- Do not claim `assist` or `evolve` is complete after these PRs. They land behind `learning.enabled` and repository modes with stable behavior as the only production path.

## Review focus

1. Learning roles cannot read or mutate room events through their own database grants, and `rooms_broker` is byte-for-byte unchanged in authority. An install whose database has no learning roles still migrates and starts its broker exactly as before.
2. Omitted repository learning config produces `observe`; global `learning.enabled: false` prevents all capture before upgrade.
3. Recall is pinned by SHA at run creation. Later activation, rollback, or a mid-run resolve cannot change the snapshot.
4. A learning outage never fails or mutates an ordinary task. Promotion is absent in this plan, so all new activation routes fail closed by construction.
5. The holdout grant is usable only by `evaluate`; `api` and `reflect` cannot read it even with a valid learning token.

---

## PR 1: strict config and PostgreSQL learning state

### Task 1: human-owned learning config and API types

**Files:**
- Create: `internal/factory/config/learning.go`, `internal/factory/config/learning_test.go`
- Modify: `api/factory/v1alpha1/factoryconfig_types.go`, `api/factory/v1alpha1/factoryconfig_crd_test.go`
- Modify: `internal/factory/config/config.go`, `internal/factory/config/runtime.go`, `internal/factory/config/definition.go`
- Regenerate: `api/factory/v1alpha1/zz_generated.deepcopy.go`, `config/crd/`, `charts/agent-factory-crds/files/`

**Contract:** `Factory.spec.learning` holds enablement, models, references, budgets, retention and frozen experiment policies; `Repository.spec.learning` holds `mode`, tighter budgets, adaptation allow-list, standing canary policy and federation. Modes are `off`, `observe`, `assist`, `evolve`; omitted repository config resolves to `observe`.

**Steps:**
1. Write failing table tests for defaults and strict decode: omitted mode is `observe` with a zero default budget (`dailyUSD: 0, monthlyUSD: 0`, capture-only until an operator sets a positive budget per Q17 ruling); install-wide disabled wins over every repository; `evolve` requires a named frozen experiment policy, positive learning budget, adaptation list, and standing canary policy; `assist` requires a positive learning budget and a standing canary policy and accepts the `lesson-retrieval` kind only (a lesson is activated through a canary, spec amendment A6); `observe` with a zero budget is capture only; repository values can only tighten factory ceilings.
2. Add tests for closed experiment-policy shapes: primary endpoint, practical effect, confidence/checkpoints, non-inferiority margins, offline/live caps, rollback thresholds, required adversarial suites, evaluator family and the adaptable-path allow-list are all required and bounded. An empty allow-list admits nothing; a pattern that matches the fence file, a steering note, a CI workflow, a Dockerfile or a dependency manifest fails validation. Unknown endpoint, mode, adaptation kind, checkpoint, or federation scope fails startup. Add `PolicyHash`, the one pure function over canonical JSON every component uses for `experimentPolicySHA`, with a test that field order and defaults do not change it.
3. Add CEL/envtest cases proving optional oldSelf guards are correct, every new CRD field carries `omitempty`/`omitzero` + `+optional` (spec amendment A26), optimizer-mutable fields are absent from run/task requests, and existing Factory/Repository objects decode unchanged.
4. Implement types, defaults and validation; run `task crd:gen`.
5. Verify: `go test -race -count=1 ./internal/factory/config/... ./api/factory/v1alpha1/... && task crd:check`.
6. Commit: `feat(config): define human-owned learning policies and repository modes`.

### Task 2: learning schema, separate role, and graph store

**Files:**
- Create: `internal/store/learning.go`, `internal/store/learning_test.go`, `internal/store/learning_models.go`
- Create: `internal/store/learningmigrations/<timestamp>_learning_schema.sql`, `internal/store/learningmigrations/atlas.sum`, `internal/store/learningmigrations/embed.go`
- Create: `internal/store/learning_migrate.go`, `internal/store/learning_migrate_test.go`
- Modify: `internal/store/bootstrap.go`, `internal/store/check.go`, `internal/app/maku_db.go` (the six learning roles and the empty schema, only when asked for)
- Modify: `internal/store/store.go`, the store's migration test helpers, and `taskfile.yaml` (`migrations` validates both directories)

**Steps:**
1. Write testcontainers tests for episodes, claims/history, edges, retrievals, adaptations, evaluations, variants, disputes, budget days and breakers. Cover optimistic claim versions, closed edge/lifecycle enums, unique current variant per scope, compare-and-swap base hash, append-only evaluation/promotion/dispute history, and UTC budget reservation/settlement.
2. Write negative-grant tests connecting as each of `learning_api`, `learning_reflect`, `learning_evaluate`, `learning_promote` and `learning_retention`: room `events` select/insert/update/delete is denied to all five and to `learning_owner`; `learning_retention` deletes only expired or tombstoned learning rows and no room row; `learning_reflect` has no `DELETE` anywhere; `rooms_broker` has no learning privilege. Verify room RLS and immutable-trigger tests still pass.
3. Write the authority-table tests at the database: only `learning_evaluate` inserts into `learning.evaluations` and reads `learning.holdout_tasks`; only `learning_promote` moves a variant pointer forward; `learning_api` can set a pointer to its recorded `previous` hash with a rollback record in the same transaction and to nothing else; `learning_reflect` writes episodes and quarantined claims and cannot set a claim `active`. Include expired attestation deletion without deleting source rooms.
4. Write migration-runner and role-check tests: add `CheckLearning` (spec amendment A25) enforcing `NOSUPERUSER`, `NOBYPASSRLS`, non-membership in `rooms_owner` and (for non-owner learning roles) non-membership in `learning_owner`, plus existence of all five login roles for `learning_owner`. `MigrateLearning` refuses any role but `learning_owner`, refuses to start while a learning role is missing, records into `learning.revisions` under its own advisory lock, and leaves `public.room_broker_revisions` untouched. Prove `Bootstrap` with the learning option creates the six roles, `SCHEMA learning AUTHORIZATION learning_owner`, and `GRANT CONNECT`; prove the broker's `Migrate` and `Check` pass unchanged on a database with no learning roles, and that `Bootstrap` without the learning option creates exactly the three roles it creates today.
5. Add the migration and its `atlas.sum`; implement consumer-side store interfaces in the packages that call them rather than leaking `*store.Store` into workers. Every store method takes the repository scope as a required argument.
6. Verify: `go test -race -count=1 ./internal/store/... && atlas migrate validate --dir file://internal/store/learningmigrations && atlas migrate validate --dir file://internal/store/migrations`.
7. Commit: `feat(store): add isolated learning evidence and lifecycle state`.

### Task 3: store fakes and end-to-end migration fixtures

**Files:**
- Create: `internal/learning/learningtest/store.go`, `internal/learning/learningtest/fixtures.go`
- Create: `internal/store/testdata/learning/`
- Modify: affected existing fake-store composition tests

**Steps:**
1. Add hand-written in-memory fakes for the consumer interfaces, with optimistic concurrency and lifecycle enforcement so later tests cannot accidentally activate invalid claims.
2. Add fixtures for a chart-verification episode, quarantined lesson, active lesson, disputed lesson, two independent evaluation decisions, stable variant and previous variant. Do not include real repository text or credentials.
3. Prove migration up, repeated startup, and current-variant rollback against real PostgreSQL; prove fake behavior matches the same contract tests.
4. Verify: `go test -race -count=1 ./internal/store/... ./internal/learning/learningtest/...`.
5. Commit: `test(learning): add contract fixtures and consumer fakes`.

---

## PR 2: `maku-learning`, chart, identities, and journey ingestion

### Task 4: thin binary, strict runtime config, and four process roles

**Files:**
- Create: `cmd/maku-learning/main.go`, `internal/app/learning.go`, `internal/app/learning_test.go`
- Create: `internal/learning/config/config.go`, `internal/learning/config/config_test.go`
- Create: `internal/learning/api/server.go`, `internal/learning/api/server_test.go`
- Create: `images/maku-learning/Dockerfile`

**Steps:**
1. Write startup tests for `api`, `reflect`, `evaluate`, `promote`, `retention`, and `migrate`: each receives only its own login role's DSN (from a mounted file or the environment, never argv), token files, model aliases, store client and logger. A role started with another role's DSN fails closed on the connection's `current_user`; unknown config fields fail startup. `retention` and `migrate` run to completion and serve nothing.
2. Implement the thin binary and role wiring. Use projected audiences `maku-learning-api`, `maku-learning-reflect`, `maku-learning-evaluate`, and `maku-learning-promote`; do not widen existing `room-broker` or `rooms-system` principals.
3. Add the bounded HTTP server on `:8083` and metrics on `:9090`, optional `api.tls` through `tlsreload`, graceful SIGINT/SIGTERM drain, and strict health/readiness behavior. No route exists yet for promotion unless its role and evidence validator are wired.
4. Add `LearningBuildInfo = "learning_build_info"` to `metrics.NewExporter`'s allow-list (spec amendment A26) and a `learning_` case in `metrics.MakuName`, served as `maku_learning_build_info`, with a test of both. `MakuName` returns "" for a name it does not know and the family keeps its own name (`internal/metrics/metrics.go`), so there is no "dropped" behaviour to test.
5. Verify: `go test -race -count=1 ./cmd/maku-learning/... ./internal/app/... ./internal/learning/config/... ./internal/learning/api/... ./internal/metrics/...`.
6. Commit: `feat(learning): add isolated learning control-plane binary`.

### Task 5: chart, identities, database bootstrap, and network boundaries

**Files:**
- Create: `charts/maku/templates/learning-*.yaml` (four Deployments, the retention CronJob, the migrate init container)
- Modify: `charts/maku/values.yaml`, `charts/maku/values.schema.json`, `charts/maku/templates/preflight*.yaml`
- Modify: `charts/maku-factory/values.yaml`, `charts/maku-factory/values.schema.json`, its config and network-policy templates (the learning API URL, CA and token audience the factory's outbox and recall client use)
- Modify: `charts/agent-factory/` (umbrella wiring, the demo database's learning roles, monitoring rules), `charts/agent-factory/tests/monitoring.sh`
- Modify: `charts/maku/tests/render.sh`, `charts/maku-factory/tests/render.sh`, `hack/quickstart/` consistency fixtures as required
- Sync: `internal/install/schema/*.json` via `task install:schemas` and `internal/install` secret seams via `task chart:seams` (spec amendment A24)
- Modify: `.github/workflows/release.yaml`, `taskfile.yaml` image/build targets

The roles themselves are created by `store.Bootstrap` (Task 2), by CNPG's managed roles, or by the umbrella's demo database; no chart template creates a role in an external database.

**Steps:**
1. Add failing render tests for four Deployments/ServiceAccounts, distinct token audiences and Secret references, learning API Service, TLS certificate, metrics, database role bootstrap, default-deny NetworkPolicies, bounded resources, and no `Repository`/`Factory` write RBAC.
2. Test `learning.enabled: true` with its database Secrets renders `observe` behavior; `true` without them renders no learning workload, no factory outbox and a preflight message naming the missing step (enabled but unprovisioned is inert, spec amendment A17); `false` renders no learning workloads, capture webhook subscription or egress. Test the upgrade of an existing values file explicitly, and run `task chart:contract`: every added key is compatible.
3. Implement chart and image wiring, default-deny except required broker/factory/model/DB hops, and preflight checks for DB, roles, model aliases, evaluator-family separation and unreachable learning API. `evolve` without a different semantic evaluator family stays inert when such judgment is required.
4. Verify: `task chart:check && task quickstart:check`.
5. Commit: `feat(chart): deploy isolated learning roles with least privilege`.

### Task 6: journey event contract and bounded outbox

**Files:**
- Create: `internal/learning/journey/events.go`, `internal/learning/journey/events_test.go`, `internal/learning/journey/outbox.go`, `internal/learning/journey/outbox_test.go`
- Modify: `internal/factory/reconciler/reconciler.go`, `internal/factory/reconciler/outcome.go`, `internal/factory/reconciler/watch.go`, `internal/factory/reconciler/team.go`
- Modify: `internal/webhook/webhook.go`, `internal/factory/rooms/client.go`

**Steps:**
1. Write schema tests for closed journey events and id-only payloads, each carrying its actor's standing as a closed enum (`maintainer`, `writer`, `other`, `system`) resolved by the existing author-trust and repository-access checks, never a principal string: `scope_bounce`, `issue_revision`, `room_steer`, `review_changes`, `check_failed`, `ci_fix`, `human_review`, `human_commit`, `takeover`, `accepted_remediation`, `manual_dispute`, `variant_rollback`. Unknown stage/source and payload text are refused.
2. Write reconciler tests proving a learning outage or full outbox never changes phase, admission, review, merge, or task budget. A later success replays each id exactly once; oldest-first ordering and a hard capacity are preserved.
3. Implement a consumer-side `LearningSink` and asynchronous bounded outbox. Do not add learning calls to the synchronous task path or raw room text to notifications.
4. Add a Standard Webhooks subscriber for id-only delivery and an authenticated pull fallback for missed intervals. SQL or payload reconstruction remains in existing broker/factory boundaries.
5. Verify: `go test -race -count=1 ./internal/learning/journey/... ./internal/factory/reconciler/... ./internal/webhook/...`.
6. Commit: `feat(learning): ingest developer-journey events without task coupling`.

### Task 7: authenticated learning store API and evidence-view skeleton

**Files:**
- Create: `internal/learning/api/episodes.go`, `internal/learning/api/evidence.go`, corresponding `_test.go`
- Create: `internal/learning/journey/evidence.go`, `internal/learning/journey/evidence_test.go`
- Create: `internal/learning/client/client.go`, `internal/learning/client/client_test.go` (the one learning API client, over `internal/httpx`; the broker and the factory both use it through consumer-side interfaces)
- Modify: `internal/authn/jwt.go`, `internal/bridgeapi/server.go`, `internal/app/broker.go`, `internal/config/config.go` (the broker's `learning:` block)

**Steps:**
1. Write API tests for idempotent `POST /v1/learning/episodes`, role-specific `POST /v1/learning/evidence:view`, strict bodies, caller/data-class/repository checks, redaction-before-storage, and no error-body echoes.
2. Test that an episode's data class is the task's server-derived `spec.dataClass` and that a view is refused when its declared model route is less restricted than any evidence in it. Test purpose-limited views: initial structured metadata only; broader room ranges require a declared unresolved question, maximum span and the original data-class/model route. Reflect cannot request the holdout purpose; evaluate cannot mutate an episode.
3. Implement routes and broker evidence forwarding with short-lived credentials and all server/client bounds. Store only sanitized attestations and source hashes in this plan.
4. Verify: `go test -race -count=1 ./internal/learning/... ./internal/authn/... ./internal/bridgeapi/... ./internal/app/...`.
5. Commit: `feat(learning): serve authorized episodes and sanitized evidence views`.

---

## PR 3: stable variant and recall manifests

### Task 8: pure recall compiler and lifecycle filter

**Files:**
- Create: `internal/learning/recall/model.go`, `internal/learning/recall/compile.go`, `internal/learning/recall/resolve.go`, corresponding `_test.go`

**Steps:**
1. Write table tests for scope precedence, exact path/symbol matching, role/stage/task-class/data-class/epoch filters, conflicts, personal-versus-repository behavior, and `without_recall`. Data class is directional: an `internal` lesson never enters a `public` run's manifest; a `public` lesson may enter either.
2. Prove quarantined, evaluating, disputed, suspended, dormant, rejected, codified and expired lessons never enter a production snapshot. Active claims with incompatible validity or superseded versions are excluded.
3. Implement deterministic compilation with stable sorting, at most 20 entries and 64 KiB, content SHA over canonical JSON, and an explicit abstention reason enum. Semantic similarity is a later rank input only, never a way to bypass hard filters.
4. Implement stage/path resolution against a supplied immutable manifest. Each entry carries the `contentSHA` of the lesson text version it pins. Actual changed paths can narrow, never broaden, the compiled entries; the one live read is the set of entries stopped, disputed, suspended or forgotten since compile, which are withheld (spec amendment A11). Test that nothing activated after compile is ever returned.
5. Verify: `go test -race -count=1 ./internal/learning/recall/...`.
6. Commit: `feat(learning): compile bounded immutable recall manifests`.

### Task 9: recall API, broker proxy, and read-only run tools

**Files:**
- Create: `internal/learning/api/recall.go`, `internal/learning/api/recall_test.go`
- Create: `internal/mcp/learning.go`, `internal/mcp/learning_test.go`
- Modify: `internal/learning/client/` (recall calls; `internal/runrequest` asks the factory for runs and is not the place for a learning client)
- Modify: `internal/mcp/server.go`, `internal/mcp/tools.go`, `internal/mcpwire/`, `internal/runctl/pod.go`

**Steps:**
1. Write API tests for `recall:compile`, `recall:resolve`, and `recall:search`: no repository/data-class crossing, no quarantined content, required manifest SHA, stable response for an unchanged snapshot, and no direct run-to-learning-service network path.
2. Add MCP `learning_search` and `learning_get` with strict schemas, snapshot and role checks, response caps, and closed outcomes, and `learning_resolve` for the harness's stage resolution. They appear only for eligible runs and are listed read-only to the bridge. `learning_get` serves the text whose hash equals the entry's `contentSHA` or nothing. There is no `learning_write`.
3. Implement the broker proxy through `internal/learning/client`, using the audited HTTP client, bounded responses, and existing run identity.
4. Verify: `go test -race -count=1 ./internal/learning/api/... ./internal/learning/client/... ./internal/mcp/... ./internal/mcpwire/... ./internal/runctl/...`.
5. Commit: `feat(learning): serve snapshot-bound read-only recall`.

### Task 10: factory and run-controller provenance

**Files:**
- Create: `internal/factory/reconciler/learning.go`, `internal/factory/reconciler/learning_test.go`
- Modify: `internal/factory/reconciler/implement.go`, `internal/factory/reconciler/team.go`, `internal/factory/reconciler/text.go`
- Modify: `internal/factory/runs/runs.go`, `internal/factory/runs/runs_test.go`, `internal/runctl/objects.go`, `internal/runctl/pod.go`
- Modify: `api/factory/v1alpha1/task_types.go` (`spec.learning.withoutRecall`, immutable), `internal/factory/api/tasks.go`, `internal/humanapi/runcreate.go`, `internal/runrequest/tasks.go` (the start option's path from a caller to the `Task`), then `task crd:gen`
- Modify: `charts/maku/tests/admission/` (the two new annotations are CREATE-only under the existing `agentrun-policies.yaml`)

**Steps:**
1. Write tests that run creation pins `agents.ogenki.io/learning-manifest-sha` and `learning-variant-sha` at CREATE only. Later activation, rollback or annotation mutation fails without changing an existing run. Test the factory-local stop: with `learning.enabled: false` or the repository in `off`, no learning call is made and new runs pin the built-in baseline.
2. Test `without_recall`: empty recall entries and hash, same stable variant, same acceptance checks and unchanged platform rules. A true pre-learning baseline cannot be requested through this flag.
3. Implement manifest mounting separately from the 16 KiB task brief and render only the current stage's bounded sanitized block. The lesson block is built through `internal/factory/sanitize` and placed inside the brief's untrusted fence (`internal/brief`), never in a role or system prompt. If learning resolution fails before create, start the run on the release's built-in baseline with an empty optional recall block and record that in provenance (no cached pointer, spec amendment A12); if it fails after create, keep the pinned manifest.
4. Record hashes and ids in room provenance without lesson statements or evidence text.
5. Verify: `go test -race -count=1 ./internal/factory/reconciler/... ./internal/factory/runs/... ./internal/runctl/...`.
6. Commit: `feat(factory): pin stable learning provenance into every run`.

### Task 11: harness stage resolution and stable end-to-end proof

**Files:**
- Create: `images/maku-harness/learning.py`, `images/maku-harness/tests/test_learning.py`
- Create: `hack/e2e-learning/`, `hack/e2e-learning/run.sh`, `hack/e2e-learning/stub/`
- Modify: `images/maku-harness/agent_run.py`, `images/maku-harness/README.md`, `internal/runctl/pod.go`
- Modify: `website/content/docs/reference/config.md`, `website/content/docs/reference/event-envelope.md`, `website/content/docs/reference/metrics.md`

**Steps:**
1. Write harness tests for scoping, implementation, pre-handoff and review resolution. Pre-handoff sends actual changed paths and the original SHA; a newly activated lesson is absent; a resolver timeout produces no optional hint and no run failure.
2. Implement bounded snapshot resolution and optional read-only search. No memory write, mid-run refresh, or quarantined fallback is possible.
3. Add an end-to-end fake-model run proving `off`, zero-config `observe`, and `without_recall`; assert stable task text and decisions are unchanged apart from provenance ids, and learning outage never blocks completion. Include an install whose database has no learning roles: the broker migrates and runs, and learning is inert.
4. Document configuration, run provenance, read-only tools and new metric families; run `task harness:test`, the learning e2e, `task docs`, and `task check`.
5. Commit: `feat(harness): resolve prior lessons only from pinned snapshots`.

## Foundation completion gate

Do not merge the next plan's work until all are true:

- `task check` exits 0 on the final stacked deliverable, including real store tests and chart checks.
- The stable e2e passes with learning available, unavailable, and disabled.
- A security review confirms the four identities, negative DB grants, holdout isolation, no sandbox write tool, and unchanged room append-only guarantees.
- A UX review confirms zero new routine notifications and a clear explanation that `observe` has no behavioral influence and `without_recall` does not mean pre-learning baseline.
