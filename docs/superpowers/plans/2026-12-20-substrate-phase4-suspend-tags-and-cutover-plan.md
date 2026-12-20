# Agent Substrate runtime, phase 4: suspend, tags, preflight, and cutover: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Complete Agent Substrate parity and enterprise features (`VOLUMES` approval suspend/resume, active-Task & Room Fork cross-run `Tag` handoff + GC, `maku preflight` Substrate validation & S3 posture warning, `task demo` on `kind` + RustFS), prove the full stack live end-to-end, and hard-delete the legacy Kubernetes Pod runtime so Agent Substrate is Maku's unique sandboxing system.

**Architecture:** Three sequential PRs:
1. **`VOLUMES` suspend/resume & active-Task / Room Fork `Tag` lifecycle:** `maku-run-controller` translates `internal/suspend`'s existing `agents.ogenki.io/operating-mode: Suspended|Running` annotations into `SuspendActor(VOLUMES)` / `ResumeActor` + `/maku/start(resumed: true)`. On clean implementer completion (or Room Fork), `maku-run-controller` captures `VOLUMES` `Tag` `tag-<runID>` into `AgentRun.status.snapshotTag`. `maku-factory` stores the latest active implementer `Tag` on `Task.status.latestSnapshotTag`, passes `spec.sourceTag` on revision implementer runs, and patches `agents.ogenki.io/release-tag: "true"` on superseded or terminal `Task` runs (and `roomctrl` on Room seal) so `maku-run-controller` deletes the `Tag` immediately while keeping `maku-factory` and `maku-broker` 100% free of `ateapi`. A 10-minute `TagGC` sweep enforces the hard `tagTTL` (default 7 d) and deletes orphaned `Tag`s.
2. **Preflight, S3 posture warning, umbrella Helm values & `task demo` on `kind` + RustFS:** Adds Substrate checks to `maku preflight` (Atespaces/OpenFGA, `WorkerPool` + `requireMicroVM`, `ate-idp-server` JWKS, `atenet-router` mTLS, `maku-factory` `CredentialProvider`) and surfaces `install.unsafe` code `substrate_s3_shared_snapshot_role` whenever `storageBackend` is `s3` or `rustfs`. Wires integrated Substrate values in `charts/agent-factory` and migrates `hack/quickstart/` (`task demo`) to Agent Substrate on `kind` + RustFS.
3. **Live E2E proof, legacy Pod runtime deletion & docs/ADR-0065:** After passing the live end-to-end validation checklist on a real Substrate cluster, deletes `runtime.mode: pod`, Pod/CNP/NetPol/`egress-proxy` rendering, per-run `<run>-git` Secrets & Secret VAP & `RunTokens` Secret-apply loop, legacy in-pod `maku-bridge`, and legacy ServiceAccount run-identity paths; publishes **ADR-0065** and updates all reader pages and `AGENTS.md`.

**Tech Stack:** Go 1.27.5 (stdlib `testing`, controller-runtime v0.25.3 + envtest 1.36.x), kubebuilder CRD generation (`task crd:gen`), Helm (`charts/agent-factory-crds`, `charts/maku`, `charts/maku-factory`, `charts/maku-gateway`, `charts/agent-factory`), Bash (`hack/quickstart/`, `shellcheck`, `lib_test.sh`), Hugo reader docs (`website/content/docs/`).

**Spec:** [`docs/superpowers/specs/2026-12-20-agent-substrate-runtime-design.md`](../specs/2026-12-20-agent-substrate-runtime-design.md), Phase 4 (Decisions 2, 6, 13, 15, 16; Design §1, §8, Security, Failure Modes, Reader pages). Consumes Phases 1–3 contracts.

## Global Constraints

- TDD: failing test first, then the least code that passes it. Always run `go test -race -count=1`.
- stdlib `testing` only: no testify, gomock, or mockery; hand-written fakes (`substratetest.Fake`); table-driven `t.Run`.
- `task check` must exit 0 before each PR (Docker running for store tests). Run one Go package at a time on this laptop while iterating.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- `log/slog` injected only; `ctx context.Context` first; errors wrapped with `%w`; injectable clock; no `time.Sleep` outside tests.
- **Single-driver boundary preserved:** `maku-factory` and `maku-broker` NEVER import `internal/substrate` or `ateapi`; tag retention/release flows strictly through `AgentRun.status.snapshotTag`, `AgentRun.spec.sourceTag`, and `agents.ogenki.io/release-tag: "true"`.
- **Do NOT execute PR 12's hard deletion until Task 5's live end-to-end validation checklist is green on a real Substrate cluster.**
- Reader pages and ADR-0065 must pass `task docs`, `task vocabulary`, and `task names`: no per-row status tags (`Planned`, `in review`, `Not merged`), no internal decision IDs (`D1`, `Q14`), no dead relative links or anchors, no banned vocabulary (`"harness profile"`, `"capability profile"`, `"egress profile"`, `"trio"`), and no pre-rebrand metric/API names outside Go.
- One branch and one PR per slice, in order. PR titles/descriptions and commit messages in English; Conventional Commits; **no `Co-Authored-By` trailer and no "Generated with" line**.
- Never run commands with `HOME=...` or `env -i`.

### PR slices

| PR | Branch | Tasks | Title |
|---|---|---|---|
| 10 | `feat/substrate-suspend-and-tags` | 1, 2 | `feat(runctl): add VOLUMES approval suspend/resume and active-Task Tag handoff` |
| 11 | `feat/substrate-preflight-and-demo` | 3, 4 | `feat(preflight): add Substrate preflight checks, S3 warning and kind+RustFS demo` |
| 12 | `refactor/substrate-cutover-and-docs` | 5, 6, 7 | `refactor(runtime): complete Agent Substrate cutover, remove Pod runtime and add ADR-0065` |

PR 10 depends on Phase 3 (PR 9); PR 11 depends on PR 10; PR 12 depends on PR 11 and Task 5's live E2E proof. Each task ends in a commit; each PR ends with `task check` exit 0.

### Cross-plan contract (finalized state after Phase 4)

```go
// internal/runwatch/run.go
// Annotation patched by maku-factory (on superseded/terminal Task) or maku-broker (on Room seal)
// telling maku-run-controller to delete AgentRun.status.snapshotTag in Substrate:
const ReleaseTagAnnotation = "agents.ogenki.io/release-tag"

// api/factory/v1alpha1/task_types.go
// TaskStatus gains:
type SnapshotTagRef struct {
	Tag       string      `json:"tag"`
	Atespace  string      `json:"atespace"`
	RunID     string      `json:"runID"`
	CreatedAt metav1.Time `json:"createdAt"`
}
// TaskStatus.LatestSnapshotTag *SnapshotTagRef `json:"latestSnapshotTag,omitempty"`

// internal/config/config.go
const UnsafeSubstrateS3SharedSnapshotRole = "substrate_s3_shared_snapshot_role"
```

---

## Verified before planning (read at `caade330`)

| Question | Answer |
|---|---|
| Suspend trigger in `maku-broker` | `internal/suspend/suspend.go:46-59` (`Decide`) patches `agents.ogenki.io/operating-mode: Suspended` + `agents.ogenki.io/remaining-seconds` on idle attended approval waits, and patches `Running` + `agents.ogenki.io/resumed-at` once approvals clear. Requires zero changes to `internal/suspend`! |
| Revision implementer creation in `maku-factory` | `internal/factory/reconciler/implement.go:234` constructs `runs.Spec{TaskID: t.Name, Role: "implementer", ...}`; `internal/factory/reconciler/revised.go` handles PR revision restarts; `api/factory/v1alpha1/task_types.go:641` holds `TaskStatus`. |
| Room Fork run start | `internal/humanapi/startrun.go:75-160` (`startRun`) builds `runrequest.Request` (which `internal/factory/api` converts into `runs.Spec`); `internal/roomctrl/reconciler.go:166` (`ForkedFrom = "agents.ogenki.io/forked-from"`) links forked Rooms to `<sourceRoom>@<seq>`. |
| Install unsafe codes & banner | `internal/config/config.go:1055-1085` defines `Install.Unsafe` closed codes (`UnsafeAllowRunc`, `UnsafeNetworkPolicyNone`, `UnsafeSharedGitToken`, `UnsafeModelKeyInSandbox`, `UnsafeDBSingleReplica`, `UnsafeDBBackupsOff`) rendered by the broker's UI banner. |
| Preflight & quickstart | `internal/preflight/` (`catalog.go`, `cluster.go`, `runner.go`, `serve.go`), `internal/runctl/preflight*.go`; `hack/quickstart/{up.sh,down.sh,lib.sh,lib_test.sh,check.sh,versions.env,manifests/}` validated by `task quickstart:check`. |
| Legacy Pod runtime files to delete in PR 12 | `internal/runctl/{pod,cnp,netpol,objects,probe,preflight_network}.go` + tests; `charts/maku/templates/{egress-proxy,run-pod-policy,run-controller-runtimeclass,runs-quota,run-controller-cnp}.yaml`; `charts/maku-factory/templates/run-token-policy.yaml`; `internal/factory/minter/runs.go` (`RunTokens` Secret-apply loop); legacy single-run `internal/app/bridge.go`; legacy `AudienceRun` `:8443` path & `SubjectModeServiceAccount`. |

---

## File structure

| File | Responsibility |
|---|---|
| `internal/runwatch/run.go` (modify) | Add `ReleaseTagAnnotation = "agents.ogenki.io/release-tag"` |
| `internal/runctl/substrate_reconciler.go`, `substrate_reconciler_test.go` (modify) | Handle `OperatingModeAnnotation` (`Suspended` → `SuspendActor(VOLUMES)`, `Running` → `ResumeActor` + `/maku/start(resumed: true)` + `RemainingSeconds` deadline), capture `VOLUMES` `Tag` on clean implementer completion / fork request, delete `Tag` when `ReleaseTagAnnotation == "true"` |
| `internal/runctl/substrate_gc.go`, `substrate_gc_test.go` (modify) | Extend 10-min GC runnable to sweep expired (`> tagTTL`) and orphaned `Tag`s across both Atespaces and update `rooms_substrate_active_tags` gauge |
| `api/factory/v1alpha1/task_types.go`, `config/crd/`, `charts/agent-factory-crds/files/` (modify/generate) | Add `TaskStatus.LatestSnapshotTag` (`*SnapshotTagRef`) + `task crd:gen` |
| `internal/factory/reconciler/{implement.go,revised.go,roomclose.go}` + tests (modify) | Record latest implementer `Tag` on `Task.status.latestSnapshotTag`, pass `spec.sourceTag` on revision implementer runs (same dataClass/Atespace), patch `ReleaseTagAnnotation: "true"` on superseded runs and terminal Tasks |
| `internal/humanapi/startrun.go`, `internal/runrequest/request.go`, `internal/factory/api/server.go`, `internal/roomctrl/reconciler.go` (modify) | Propagate source Room's latest `SnapshotTag` on Room Fork (`SourceTag` on `runrequest.Request` → `runs.Spec.SourceTag`) and patch `ReleaseTagAnnotation: "true"` when a Room seals |
| `internal/runctl/substrate_preflight.go`, `substrate_preflight_test.go` (create) | Substrate preflight checks (Atespaces/OpenFGA, `ListWorkers` + `requireMicroVM`, `ate-idp-server` JWKS, `atenet-router` mTLS, `CredentialProvider` health) |
| `internal/config/config.go`, `internal/preflight/catalog.go`, `web/src/` (modify if banner maps unsafe codes) | Add `UnsafeSubstrateS3SharedSnapshotRole = "substrate_s3_shared_snapshot_role"` + `preflight` catalog entry |
| `charts/agent-factory/`, `charts/maku/`, `charts/maku-factory/`, `charts/maku-gateway/` (modify) | Integrated Substrate values & goldens; in PR 12, delete legacy Pod/CNP/egress-proxy/run-token-policy templates |
| `hack/quickstart/{up.sh,down.sh,lib.sh,lib_test.sh,check.sh,versions.env,manifests/}` (modify) | Migrate `task demo` to `kind` + Agent Substrate + RustFS (`quickstart:check` green) |
| `website/content/docs/decisions/0065-agent-substrate-runtime.md` (create) | ADR-0065 recording Agent Substrate as Maku's unique sandboxing system (superseding ADR-0041 & ADR-0062, amending ADR-0044) |
| `website/content/docs/{concepts,install,get-started,reference,operate}/` & `AGENTS.md` (modify) | Update reader docs and package map for Substrate-only architecture |

---

## Task 1: Implement `VOLUMES` approval suspend/resume in `maku-run-controller` (PR 10)

**Files:**
- Modify: `internal/runctl/substrate_reconciler.go`
- Modify: `internal/runctl/substrate_reconciler_test.go`

- [ ] **Step 1: Write failing suspend/resume tests in `substrate_reconciler_test.go`**

Test scenarios (using `substratetest.Fake` + fake client):
1. Running `AgentRun` with `spec.suspendable: true` gets annotation `agents.ogenki.io/operating-mode: Suspended` and `agents.ogenki.io/remaining-seconds: "1800"` (as written by `internal/suspend`):
   - Reconciler calls `SuspendActor(atespace, name, SNAPSHOT_FIDELITY_VOLUMES, mode=SYNC)` (never `MEMORY`!), records `rooms_substrate_actor_ops_total{op="suspend",result="ok"}`, and updates `status.phase = "Suspended"`.
   - Re-reconciling while `Suspended` does NOT trigger deadline expiry and does NOT count against `maxConcurrentActors`.
2. Annotation flips to `agents.ogenki.io/operating-mode: Running` + `resumed-at`:
   - Reconciler calls `ResumeActor` + `POST /maku/start` with `resumed: true, waitInstallClose: false` (reattaching persisted OpenHands/OpenCode session from `/workspace`), sets `status.phase = "Running"`, and enforces the deadline using `remaining-seconds` from `resumed-at` (never exceeding `spec.budget.maxMinutes`).
3. Non-suspendable `AgentRun` (`spec.suspendable: false`) ignores `operating-mode: Suspended`.
4. Revocation (`AnnRevoked != ""`) while `Suspended` still deletes `EgressPolicy` + `Actor` immediately and marks `Revoked`.

- [ ] **Step 2: Implement `VOLUMES` suspend/resume handling in `substrate_reconciler.go`**

Keep deadline calculation aligned with `internal/suspend/suspend.go:65-77` (`minSeconds = 60`).

- [ ] **Step 3: Run tests**

Run:
```bash
go test -race -count=1 ./internal/runctl/... -run "TestSubstrate.*Suspend"
```
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add internal/runctl/substrate_reconciler.go internal/runctl/substrate_reconciler_test.go
git commit -m "feat(runctl): implement Substrate VOLUMES suspend and resume for approval waits"
```

---

## Task 2: Implement active-Task & Room Fork `Tag` lifecycle and GC (PR 10)

**Files:**
- Modify: `internal/runwatch/run.go` (`ReleaseTagAnnotation`)
- Modify: `api/factory/v1alpha1/task_types.go` (`TaskStatus.LatestSnapshotTag`), regenerate CRDs via `task crd:gen`
- Modify: `internal/runctl/substrate_reconciler.go`, `substrate_gc.go` + tests
- Modify: `internal/factory/reconciler/{implement.go,revised.go,reconciler.go}` + tests
- Modify: `internal/humanapi/startrun.go`, `internal/runrequest/request.go`, `internal/factory/api/server.go`, `internal/roomctrl/reconciler.go` + tests

- [ ] **Step 1: Add `TaskStatus.LatestSnapshotTag` and regenerate CRDs**

Add `SnapshotTagRef{Tag, Atespace, RunID, CreatedAt}` with kubebuilder `maxLength` bounds to `api/factory/v1alpha1/task_types.go`, run `task crd:gen && task crd:check`, and add CRD test assertions.

- [ ] **Step 2: Write failing tests for Tag capture, handoff, release, and GC**

Test across each boundary:
1. **`internal/runctl`:**
   - When an `implementer` `AgentRun` finishes cleanly (`exitCode == 0`, not revoked, not deadline-exceeded), reconciler calls `SuspendActor(VOLUMES)` → `CreateTag(atespace, name="tag-"+runID, actorName)` → writes `status.snapshotTag = "tag-" + runID` → `DeleteActorEgressPolicy` → `DeleteActor` → `status.phase = "Succeeded"`.
   - `reviewer`, `tester`, and `triager` runs do **not** capture Tags (skip straight to `DeleteActor`).
   - If `CreateTag` fails, log warning and still mark run `Succeeded` with empty `snapshotTag` (tag capture is an acceleration, never fails a green implementer run).
   - When `AgentRun` receives `agents.ogenki.io/release-tag: "true"`, reconciler calls `DeleteTag(atespace, status.snapshotTag)` (ignoring `ErrNotFound`) and clears `status.snapshotTag`.
   - `OrphanGC` (10-min sweep) lists all `Tag`s in `maku-public` and `maku-internal`, updates `rooms_substrate_active_tags`, and deletes any `Tag` whose `CreatedAt` is older than `cfg.Substrate.TagTTL` (7 d) OR whose owning `AgentRun` is missing or carries `ReleaseTagAnnotation == "true"`.
2. **`internal/factory/reconciler`:**
   - When an implementer run succeeds with `run.SnapshotTag != ""`, reconciler stores it in `task.Status.LatestSnapshotTag` AND patches `ReleaseTagAnnotation: "true"` on the previous `LatestSnapshotTag.RunID` `AgentRun` (so at most 1 Tag is retained per active Task!).
   - When starting a revision implementer run on the same Task (`revised.go` / `implement.go`), if `task.Status.LatestSnapshotTag != nil` and `LatestSnapshotTag.Atespace == kind.AtespaceFor(dataClass)`, sets `runs.Spec.SourceTag = task.Status.LatestSnapshotTag.Tag`.
   - When a `Task` transitions to any terminal phase (`TerminalPhase(phase)`), reconciler patches `ReleaseTagAnnotation: "true"` on `LatestSnapshotTag.RunID` and clears `LatestSnapshotTag`.
3. **Room Fork (`internal/humanapi`, `internal/factory/api`, `internal/roomctrl`):**
   - `room_fork` / `startRun` in a forked Room resolves the source Room's latest `AgentRun.SnapshotTag` (only if `sourceRoom.Spec.DataClass == room.Spec.DataClass` — never cross-Atespace!) and passes `SourceTag` on `runrequest.Request` → `factory/api` → `runs.Spec.SourceTag`.
   - When `roomctrl` seals a `Room`, it patches `ReleaseTagAnnotation: "true"` on any `AgentRun` in that Room still holding a non-empty `status.snapshotTag`.

- [ ] **Step 3: Implement Tag capture, handoff, release, and GC**

Verify `maku-factory` and `maku-broker` remain 100% free of `internal/substrate` imports (`go list -f '{{.Imports}}' ./internal/factory/... ./internal/roomctrl/... ./internal/humanapi/... | grep substrate` returns empty except `credproviderv1`).

- [ ] **Step 4: Run tests & PR 10 quality gate**

Run:
```bash
go test -race -count=1 ./internal/runctl/...
go test -race -count=1 ./internal/factory/reconciler/... -run "TestImplement|TestRevised|TestSnapshotTag"
go test -race -count=1 ./internal/humanapi/... ./internal/roomctrl/... ./internal/factory/api/...
task check
```
Expected: `task check` exits 0.

- [ ] **Step 5: Commit & open PR 10**

```bash
git add api/factory/v1alpha1 config/crd charts/agent-factory-crds/files internal/runwatch internal/runctl internal/factory internal/humanapi internal/runrequest internal/roomctrl
git commit -m "feat(runctl): add VOLUMES approval suspend/resume and active-Task Tag handoff"
```

---

## Task 3: Add `maku preflight` Substrate checks & `substrate_s3_shared_snapshot_role` warning (PR 11)

**Files:**
- Create: `internal/runctl/substrate_preflight.go`, `substrate_preflight_test.go`
- Modify: `internal/config/config.go`, `internal/config/config_test.go`
- Modify: `internal/preflight/catalog.go`, `internal/preflight/catalog_test.go`
- Modify: `internal/app/runcontroller.go`, `web/src/` (if `install.unsafe` has human-readable copy in the UI — check and rebuild `task ui:build` if touched)

- [ ] **Step 1: Write failing tests for Substrate preflight checks and S3 posture warning**

1. `substrate_preflight_test.go`:
   - Checks `GetAtespace(maku-public)` and `GetAtespace(maku-internal)` succeed (fails clearly naming missing Atespace or OpenFGA permission).
   - Checks `ListWorkers` finds at least one available worker matching `public.workerSelector` and `internal.workerSelector`; when `internal.requireMicroVM` is true, verifies the `internal` pool reports `microvm` sandbox runtime (fails clearly if only `gvisor` is available!).
   - Checks `ate-idp-server` JWKS URL responds `200` over TLS using `substrate.caFile` and serves at least one valid signing key.
   - Checks `atenet-router` accepts mTLS handshake with `maku-run-controller`'s client cert.
   - Checks `maku-factory` `:8083` `CredentialProvider` endpoint is reachable when configured.
   - When `storageBackend` is `s3` or `rustfs`, emits a **Warning** check (`substrate_s3_shared_snapshot_role`) explaining that Substrate S3 snapshots currently use `atelet`'s shared pod role (linking upstream envelope-encryption issue `#3998`), without failing readiness.
2. `internal/config/config_test.go`:
   - `install.unsafe` accepts `UnsafeSubstrateS3SharedSnapshotRole = "substrate_s3_shared_snapshot_role"` and rejects duplicates.

- [ ] **Step 2: Implement Substrate preflight checks and register `UnsafeSubstrateS3SharedSnapshotRole`**

Wire `SubstratePreflight` into `internal/app/runcontroller.go` under `runtimeMode == "substrate"`, exposing it on `:9090/preflight` (consumed by `maku preflight`) and checking UI rendering of `install.unsafe` codes (rebuilding `internal/humanapi/ui/dist/` via `task ui:build` if `web/src/` is updated).

- [ ] **Step 3: Run tests**

Run:
```bash
go test -race -count=1 ./internal/runctl/... ./internal/preflight/... ./internal/config/...
```
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add internal/runctl internal/preflight internal/config internal/app/runcontroller.go web internal/humanapi/ui/dist
git commit -m "feat(preflight): add Substrate cluster readiness checks and S3 posture warning"
```

---

## Task 4: Wire umbrella Substrate values and migrate `task demo` (`hack/quickstart/`) to `kind` + Substrate + RustFS (PR 11)

**Files:**
- Modify: `charts/agent-factory/values.yaml`, `values.schema.json`, `tests/render.sh`, `tests/schema.sh`
- Modify: `charts/maku/values.yaml`, `templates/broker-config.yaml` (emit `substrate_s3_shared_snapshot_role` into `install.unsafe` when `storageBackend` is `s3`/`rustfs`)
- Modify: `hack/quickstart/versions.env`, `lib.sh`, `lib_test.sh`, `up.sh`, `down.sh`, `check.sh`, `manifests/`
- Modify: `charts/maku/values-quickstart.yaml` (Substrate + RustFS demo values)

- [ ] **Step 1: Add umbrella Helm Substrate values & render test**

In `charts/agent-factory`:
- Add shared `global.substrate` block (`enabled`, `apiEndpoint`, `routerURL`, `idpIssuer`, `caConfigMap`, `storageBackend`, `atespaces.{public,internal}`) wired consistently across `maku` (broker + run-controller + external bridge), `maku-factory` (`credProvider`), and `maku-gateway` (`runIdentity`).
- Add render test in `charts/agent-factory/tests/render.sh` proving all four subcharts agree on Atespace names, `ate-idp-server` issuer, CA ConfigMap, `room-broker-bridge` audience, and `maku-github` provider name, and that `storageBackend: s3` surfaces `substrate_s3_shared_snapshot_role` in `maku-broker`'s `install.unsafe`.

- [ ] **Step 2: Migrate `hack/quickstart/` to `kind` + Agent Substrate + RustFS**

Update `hack/quickstart/`:
- Pin upstream Substrate chart (`charts/substrate`, `#4149` / `#4688`) + RustFS version in `versions.env`.
- Install RustFS + Agent Substrate (`ate-system`, gVisor `WorkerPool`, `maku-public` and `maku-internal` Atespaces, OpenFGA grants for `maku-run-controller`, `atenet-router` ingress allowlist for `maku-run-controller` & `maku-bridge`, and `CredentialProvider` registration pointing at `maku-factory:8083`).
- Drop `fetch-runsc.sh` / Cilium-L7-egress-only hacks no longer needed for Maku's sandboxes (Substrate installs and manages its own gVisor worker runtime).
- Update `hack/quickstart/check.sh` and `lib_test.sh` so offline checks (`bash -n`, `shellcheck`, cross-file name agreement between `up.sh`, manifests, and `charts/maku`) pass cleanly.

- [ ] **Step 3: Sync schemas and run PR 11 quality gate**

Run:
```bash
task install:schemas
task chart:check
task quickstart:check
task check
```
Expected: `task check` exits 0.

- [ ] **Step 4: Commit & open PR 11**

```bash
git add charts hack/quickstart internal/install/schema
git commit -m "feat(quickstart): integrate Substrate umbrella values and kind+RustFS demo"
```

---

## Task 5: Live end-to-end validation gate (REQUIRED BEFORE Task 6 deletion) (PR 12)

> [!CAUTION]
> **Hard gate:** Do NOT run Task 6 (deletion of the legacy Pod runtime) until every box below has been verified live against a real Agent Substrate cluster (staging/GKE or `kind` + RustFS + Kata/microVM verification pool) and logged in the PR 12 description.

- [ ] **Step 1: Verify `maku preflight` green** against live Substrate cluster (Atespaces, OpenFGA, `ate-idp-server`, `atenet-router`, `maku-factory:8083`, `requireMicroVM` on `internal`).
- [ ] **Step 2: Verify zero credentials inside sandbox:** during a live `public` and `internal` run, inspect `/proc/*/environ`, `/workspace`, `/tmp`, and `/run` inside the Actor — confirm zero GitHub tokens, zero LLM API keys, zero `room-broker` tokens, zero `room-tools` tokens, and zero `cluster-tools` tokens exist on disk or in env.
- [ ] **Step 3: Verify two-phase install close:** on a checks-enabled `public` run, confirm `agent-checks --install` fetches packages, `maku-run-controller` calls `UpdateActorEgressPolicy`, and `install-check.maku.invalid` resolves `NXDOMAIN` before the LLM conversation starts.
- [ ] **Step 4: Verify `maku-gateway` & `meter` accounting:** confirm LLM requests carry `ActorJwt` (`sub=actor/maku-<class>/run-<id>`), cross-Atespace tokens fail on the opposite listener, `maku-gateway` emits `ar_agent`, and `maku-factory` `meter` prices the run accurately in USD.
- [ ] **Step 5: Verify `maku-broker:8090` room tools & `maku-browser` screenshots:** confirm `room_*` tools work via `ActorJwt(aud=["room-tools"])` and external `maku-bridge` relays harness events, steers, approvals, and `maku-browser-gate` `/shots` over `atenet-router`.
- [ ] **Step 6: Verify `VOLUMES` suspend/resume & cross-run `Tag`s:** confirm an idle attended approval suspends (`VOLUMES`) and resumes cleanly; confirm a PR revision implementer run and a Room Fork inherit `sourceTag` and skip cold clone/install; confirm old/terminal `Tag`s are deleted.
- [ ] **Step 7: Verify HA failover & crash recovery:** kill the active `maku-bridge` leader mid-run (confirm zero lost room events on standby takeover), restart one `maku-factory` replica during `FetchSecret`, and kill a worker (`ACTOR_STATE_CRASHED` → `AgentRun` `Failed / Disrupted` → automatic `maku-factory` resume).
- [ ] **Step 8: Verify hard deadline, manual revoke, and orphan GC:** confirm `AnnRevoked` cuts egress immediately and deletes the Actor; confirm an injected orphaned Actor and expired `Tag` are deleted by the 10-min GC sweep.

---

## Task 6: Hard deletion of legacy Kubernetes Pod runtime (PR 12)

**Files to delete / prune:**
- Delete legacy `internal/runctl` Pod stack: `pod.go`, `pod_test.go`, `cnp.go`, `netpol.go`, `netpol_test.go`, `objects.go`, `objects_test.go`, `probe.go`, `probe_test.go`, `probe_scaleup_test.go`, `preflight_network.go`, `render_test.go`, `perrun_test.go`, `perrun_envtest_test.go`, `gittoken_test.go`, and transitional `RuntimeModePod` switch in `internal/runctl/config.go` & `internal/app/runcontroller.go` (Substrate becomes the sole unconditional runtime).
- Delete legacy `<run>-git` Secret path: remove `RunTokens` Secret-apply loop from `internal/factory/minter/runs.go` and `perRunTokens` wiring in `internal/app/factory.go` (keeping `minter.Minter`, `TableHR12`, `PublisherTokens`, and `bound()` helper used by `credprovider`), delete `charts/maku-factory/templates/run-token-policy.yaml`.
- Delete legacy in-pod `maku-bridge` & `AudienceRun`: remove single-run in-pod `RunBridge` from `internal/app/bridge.go` (making `maku-bridge` external-only), remove legacy `AudienceRun` (`room-broker`) branch from `internal/bridgeapi/server.go` and `internal/authn/jwt.go`, remove `SUBSTRATE_MODE` legacy fallback in `images/maku-harness/` and `images/maku-opencode/` (Substrate bootstrap becomes the sole entrypoint), remove `EGRESS_INSTALL_CLOSE_URL` / `BRIDGE_URL` in-pod paths.
- Delete legacy `SubjectModeServiceAccount` from `internal/runwatch/kind.go` (Substrate `actor/<atespace>/<prefix><id>` becomes unconditional) and legacy `serviceaccount` run listener path from `charts/maku-gateway` (`clients` listener retains K8s SA JWKS for `maku-broker`).
- Delete legacy Pod/CNI/egress-proxy Helm templates from `charts/maku/templates/`: `egress-proxy.yaml`, `run-pod-policy.yaml`, `run-controller-runtimeclass.yaml`, `runs-quota.yaml`, `run-controller-cnp.yaml`, and remove legacy `networkPolicy: cilium|kubernetes|none` & `sandbox.unsafeAllowRunc` & `model.mode: secret` values/code (update `internal/config/config.go` `refuseRemoved` with clear upgrade errors pointing to `docs/operate/upgrading.md` for operators upgrading from pod-mode configs!).
- Update `charts/agent-factory/tests/golden/*.yaml` via `UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh`, sync `task install:schemas`, and prune dead `cmd/` binaries if any (`egress-proxy` command if standalone).

- [ ] **Step 1: Delete legacy Pod/CNP/egress-proxy/in-pod-bridge/git-Secret code and switches cleanly**

Work slice-by-slice inside the PR branch (`runctl` → `minter` → `bridge`/`bridgeapi`/`authn` → `runwatch`/`gateway` → `harness` → `charts`), running the affected package's `go test -race -count=1` after each deletion step so every broken test or dangling reference is caught immediately.

- [ ] **Step 2: Add explicit `refuseRemoved` upgrade messages in config loaders**

Following Maku's convention (`internal/config/config.go:refuseRemoved` and `internal/runwatch/kind.go:removedXRGroup`), make `maku-run-controller` and `maku-broker` refuse removed pod-mode keys (`networkPolicy`, `egressProxy`, `runtimeClassName`, `allowUnsandboxed`, `gitSecret`, `model.mode: secret`) with a clear error pointing to `docs/operate/upgrading.md#agent-substrate-runtime`.

- [ ] **Step 3: Regenerate goldens, schemas, and run full verification**

Run:
```bash
UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh
task install:schemas
task harness:test
task check
```
Expected: `task check` and `task harness:test` exit 0.

- [ ] **Step 4: Commit**

```bash
git add -A
git commit -m "refactor(runtime): remove legacy Pod runtime and make Agent Substrate sole sandbox"
```

---

## Task 7: Write ADR-0065 and update all reader docs and `AGENTS.md` (PR 12)

**Files:**
- Create: `website/content/docs/decisions/0065-agent-substrate-runtime.md`
- Modify: `website/content/docs/decisions/0041-*.md`, `0044-*.md`, `0062-*.md` (status cross-links: superseded/amended by ADR-0065)
- Modify: `website/content/docs/concepts/architecture.md`
- Modify: `website/content/docs/concepts/security.md`
- Modify: `website/content/docs/concepts/alternatives.md` (reflect completed migration cleanly without status tags)
- Modify: `website/content/docs/install/_index.md`, `gateway.md`, `sandbox-nodes.md`, `integration.md`
- Modify: `website/content/docs/get-started/quickstart.md`, `pilot.md`
- Modify: `website/content/docs/reference/components.md`, `config.md`, `metrics.md`, `security-controls.md`
- Modify: `website/content/docs/operate/upgrading.md` (add `#agent-substrate-runtime` migration guide), `failures.md`
- Modify: `AGENTS.md` (update package map: `internal/substrate`, `internal/substrateproto`, `internal/factory/credprovider`, external `maku-bridge`, Substrate `internal/runctl`)

- [ ] **Step 1: Write ADR-0065 (`website/content/docs/decisions/0065-agent-substrate-runtime.md`)**

Cover:
- Context: why Maku dropped `kagent` and adopted direct upstream CNCF Agent Substrate as its unique sandboxing runtime.
- Decision: summary of all architectural choices (1 Actor per `AgentRun`, two Atespaces `maku-public`/`maku-internal`, `microvm` for internal, external 2-replica `maku-bridge` over `atenet-router` amending ADR-0044, embedded `maku-factory` `CredentialProvider`, `maku-gateway` + `maku-broker:8090` `ate-idp-server` JWKS, narrow MITM + `tls_passthrough` + two-phase install close, `MEMORY` golden + `VOLUMES` suspend/Tag handoff, `maku-skillspector` stays K8s Job, S3 posture transparency).
- Consequences: eliminated threats (zero secrets in sandbox, CNI-agnostic default-deny DNS/egress, hardware microVM option), new operational requirements (external Substrate install, dedicated worker pools, S3 vs GCS snapshot posture), superseded ADRs (`ADR-0041`, `ADR-0062`) and amended boundary (`ADR-0044`).

- [ ] **Step 2: Update all reader pages and `AGENTS.md`**

Ensure:
- Mermaid diagrams in `architecture.md` and `security.md` reflect the Substrate control & data planes.
- `reference/metrics.md` documents `maku_factory_cred_provider_requests_total`, `maku_rooms_substrate_actor_ops_total`, `maku_rooms_substrate_actor_start_seconds`, `maku_rooms_substrate_active_actors`, `maku_rooms_substrate_active_tags`, and `maku_rooms_bridge_active_runs`.
- `operate/upgrading.md` includes `#agent-substrate-runtime` matching the anchor cited in `refuseRemoved`.
- No banned vocabulary, no design IDs, no per-row status tags, no pre-rebrand names.

- [ ] **Step 3: Run all docs, vocabulary, names, quickstart, chart, and full repo checks**

Run:
```bash
task docs
task names
task quickstart:check
task chart:check
task check
```
Expected: every gate exits 0.

- [ ] **Step 4: Commit & open PR 12**

```bash
git add website AGENTS.md
git commit -m "docs: add ADR-0065 and update reader docs for Agent Substrate runtime"
```

---

## Phase 4 exit checklist

- [ ] Attended rooms suspend (`VOLUMES`) on idle approval waits and resume cleanly with remaining deadline preserved.
- [ ] Active Tasks retain max 1 latest implementer `Tag` (used by PR revisions and same-dataClass Room Forks), cleaned up on superseding run, Task terminal, Room seal, or 7-day `tagTTL` sweep.
- [ ] `maku preflight` validates live Substrate readiness (including `requireMicroVM` on `internal`) and emits `substrate_s3_shared_snapshot_role` on S3/RustFS.
- [ ] `task demo` runs cleanly on `kind` + Agent Substrate + RustFS.
- [ ] Live end-to-end checklist (Task 5) passed on a real Substrate cluster before Task 6 deletion.
- [ ] Zero legacy Pod/CNP/NetPol/`egress-proxy`/`<run>-git` Secret/in-pod bridge code remains; Agent Substrate is Maku's unique sandboxing system.
- [ ] ADR-0065, reader docs, and `AGENTS.md` pass `task docs`, `task names`, and `task check`.
