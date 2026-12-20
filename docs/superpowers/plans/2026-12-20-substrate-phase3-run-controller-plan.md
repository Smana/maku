# Agent Substrate runtime, phase 3: Substrate run controller: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the Agent Substrate driver inside `maku-run-controller` behind a transitional `runtime.mode: pod | substrate` switch — reconciling `AgentRun`s into Substrate `ActorTemplate`s, `Actor`s, narrow-MITM / `tls_passthrough` `EgressPolicy`s, one-shot `/maku/start` bootstraps, two-phase install close, multi-container browser & loopback services, hard deadlines, concurrency limits, orphan-Actor GC, crash-to-`Disrupted` mapping, and `maku_rooms_substrate_*` metrics.

**Architecture:** Three sequential, independently mergeable PRs:
1. **`AgentRun` CRD & `runwatch` / `runs` additive fields (`api/v1alpha1`, `internal/runwatch`, `internal/factory/runs`):** Adds immutable `spec.sourceTag` and status fields `actorUID`, `atespace`, `sandboxClass`, `snapshotTag` with CEL validation, regenerated CRDs, and decoders in `runwatch` and `runs`.
2. **Substrate gRPC & router client (`internal/substrateproto/ateapiv1`, `internal/substrate`):** Vendors Apache-2.0 `ateapi.proto` (`v1.1.0`), generates Go stubs (zero `go.ate.dev/substrate` module import), and provides `internal/substrate` (mTLS gRPC `Control` client with live cert reload, typed sentinel errors, `atenet-router` `/maku/{start,status,begin-agent,stop}` HTTP client reusing Phase 2's `CONNECT` transport pattern, and `substratetest.Fake` for deterministic unit/envtest suites).
3. **Substrate `runctl` reconciler, templates, egress, GC, and metrics (`internal/runctl`, `internal/metrics`, `internal/app/runcontroller.go`, `charts/maku`):** Implements the complete Substrate reconciliation path behind `runtime.mode: substrate` (defaulting to `pod` until Phase 4 cutover) with full envtest + fake `ateapi` coverage of every lifecycle, error, deadline, capacity, and orphan-GC scenario.

**Tech Stack:** Go 1.27.5 (stdlib `testing`, `google.golang.org/grpc`, `google.golang.org/protobuf v1.36.12`, controller-runtime v0.25.3 + envtest 1.36.x), kubebuilder CRD generation (`task crd:gen`), `protoc`, OpenTelemetry Prometheus metrics (`internal/metrics`), Helm (`charts/agent-factory-crds`, `charts/maku`).

**Spec:** [`docs/superpowers/specs/2026-12-20-agent-substrate-runtime-design.md`](../specs/2026-12-20-agent-substrate-runtime-design.md), Phase 3 (Decisions 1, 2, 4, 5, 6, 8, 9, 10, 12, 14; Design §1, §2, §5, §6, §8, Metrics, Failure Modes). Consumes Phase 1 (`credprovider` URI contract, `runwatch.Kind.AtespaceFor`) and Phase 2 (`internal/wire/substrate.go`, `/maku/{start,status,begin-agent,stop}`).

## Global Constraints

- TDD: failing test first, then the least code that passes it. Always run `go test -race -count=1`.
- stdlib `testing` only: no testify, gomock, or mockery; hand-written `substratetest.Fake`; table-driven `t.Run`.
- `task check` must exit 0 before each PR (Docker running for store tests; envtest 1.36.x for CRD & `runctl` tests). Run one package at a time on this laptop while iterating.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- `log/slog` injected only; `ctx context.Context` first; errors wrapped with `%w`; injectable clock (`Now func() time.Time`); no `time.Sleep` outside tests; bounded concurrency and owned goroutines.
- Never import `go.ate.dev/substrate` in `go.mod`; `internal/substrate` imports only `internal/substrateproto/ateapiv1`, stdlib, `google.golang.org/grpc`, and `internal/wire` / `internal/tlsreload`.
- **Single-driver boundary:** only `maku-run-controller` (`internal/runctl` + `internal/app/runcontroller.go`) imports `internal/substrate`. Neither `maku-factory` nor `maku-broker` nor `maku-bridge` imports `ateapi` or `internal/substrate`.
- A CRD change is followed by `task crd:gen`, and `config/crd/`, `charts/agent-factory-crds/files/`, and `api/v1alpha1/zz_generated.deepcopy.go` are committed (`task crd:check`).
- Metrics are created as `rooms_substrate_*` in Go (`internal/metrics`) and served as `maku_rooms_substrate_*` (`metrics.MakuName`); label values are closed sets (`atespace_class`, `op`, `result`, `source`, `sandbox_class` — never `runID`, `actorUID`, or `repository`).
- One branch and one PR per slice, in order. PR titles/descriptions and commit messages in English; Conventional Commits; **no `Co-Authored-By` trailer and no "Generated with" line**.
- Never run commands with `HOME=...` or `env -i`.

### PR slices

| PR | Branch | Tasks | Title |
|---|---|---|---|
| 7 | `feat/substrate-agentrun-fields` | 1, 2 | `feat(api): add Substrate actor and tag fields to AgentRun` |
| 8 | `feat/substrate-client` | 3, 4 | `feat(substrate): add ateapi v1 gRPC client, router bootstrapper and test fake` |
| 9 | `feat/substrate-run-controller` | 5, 6, 7, 8, 9 | `feat(runctl): add Agent Substrate reconciler behind runtime.mode switch` |

PR 7 and PR 8 are independent on `main` (PR 8 consumes Phase 2's `internal/wire/substrate.go`); PR 9 depends on PR 7 and PR 8 (and Phases 1–2). Each task ends in a commit; each PR ends with `task check` exit 0.

### Cross-plan contract (fixed: Phase 4 consumes these names)

```go
// api/v1alpha1/agentrun_types.go
// AgentRunSpec gains:
//   SourceTag string `json:"sourceTag,omitempty"` // immutable DNS-1123 label, max 63 chars
// AgentRunStatus gains:
//   ActorUID     string `json:"actorUID,omitempty"`
//   Atespace     string `json:"atespace,omitempty"`
//   SandboxClass string `json:"sandboxClass,omitempty"` // "gvisor" | "microvm"
//   SnapshotTag  string `json:"snapshotTag,omitempty"`

// internal/runwatch/run.go
// Run gains: ActorUID, Atespace, SandboxClass, SnapshotTag string

// internal/factory/runs/runs.go
// Spec gains: SourceTag string
// Run gains:  SnapshotTag, ActorUID, Atespace, SandboxClass string

// internal/substrate
var (
	ErrNotFound          = errors.New("substrate: not found")
	ErrAlreadyExists     = errors.New("substrate: already exists")
	ErrResourceExhausted = errors.New("substrate: resource exhausted")
	ErrPermissionDenied  = errors.New("substrate: permission denied")
)
// Control client interface (minimal, consumer-owned in internal/runctl; implemented by *substrate.Client and *substratetest.Fake):
//   GetAtespace, ListWorkers, CreateActorTemplate, GetActorTemplate, ListActorTemplates,
//   CreateActor, GetActor, ListActors, ResumeActor, SuspendActor, DeleteActor,
//   CreateActorEgressPolicy, UpdateActorEgressPolicy, DeleteActorEgressPolicy,
//   CreateTag, GetTag, ListTags, DeleteTag

// internal/runctl/config.go
const (
	RuntimeModePod       = "pod"       // transitional default in Phase 3; removed in Phase 4
	RuntimeModeSubstrate = "substrate"
)
// Config gains: RuntimeMode string `json:"runtimeMode,omitempty"`; Substrate SubstrateConfig `json:"substrate,omitzero"`
// DefaultTagTTL = 7 * 24 * time.Hour

// internal/metrics/metrics.go (served under maku_*)
// rooms_substrate_actor_ops_total{atespace_class, op, result}
// rooms_substrate_actor_start_seconds{atespace_class, source}
// rooms_substrate_active_actors{atespace_class, sandbox_class}
// rooms_substrate_active_tags{atespace_class}
```

---

## Verified before planning (read at `caade330`)

| Question | Answer |
|---|---|
| `AgentRun` CRD & immutability rules | `api/v1alpha1/agentrun_types.go:34-156` uses kubebuilder CEL `XValidation` on `AgentRunSpec` (e.g., `has(self.X) == has(oldSelf.X) && (!has(self.X) || self.X == oldSelf.X)`). `task crd:gen` writes `config/crd/maku.ogenki.io_agentruns.yaml` and copies to `charts/agent-factory-crds/files/`. |
| `AgentRun` status writers & readers | `internal/runctl/reconciler.go:40-120` is the sole status writer; `internal/runwatch/run.go:79-125` decodes `AgentRun` fields for `maku-broker` and `maku-bridge`; `internal/factory/runs/runs.go:130-160` builds `AgentRun` specs for `maku-factory`. |
| Substrate `service Control` RPCs | `agent-substrate/substrate@v1.1.0` `api/ateapi/v1/ateapi.proto:25-345`: `GetActor`, `CreateActor`, `SuspendActor`, `ResumeActor`, `DeleteActor`, `ListActors`, `CreateActorEgressPolicy`, `UpdateActorEgressPolicy`, `DeleteActorEgressPolicy`, `CreateActorTemplate`, `GetActorTemplate`, `ListActorTemplates`, `DeleteActorTemplate`, `CreateTag`, `GetTag`, `ListTags`, `DeleteTag`, `GetAtespace`, `ListWorkers`. Imports only `google/protobuf/descriptor.proto` and `google/protobuf/timestamp.proto`. |
| `EgressPolicy` & `ActorTemplate` bounds | `ateapi.proto`: max 10 containers per `ActorTemplate`, max 32 volumes (`durableDir`, `systemInfo` trustBundle, `image`), required `resources.limits` (`cpu_millicores`, `memory_bytes`), `snapshot_config` (`MEMORY`/`VOLUMES`, golden `ENABLED`); `EgressPolicy` name `"default"`, rules (`http`, `https` with `replace_headers`, `tls_passthrough`), `ActorJwtSource` (`audiences: [1..16]`), `ExternalSecretSource` (`uri: "ate-secret://..."`). |
| Existing `runctl` config & app wiring | `internal/runctl/config.go:38-110` (`Config`), `internal/app/runcontroller.go:1-98` (`RunController` builds manager, preflight, and `runctl.Reconciler`). `charts/maku/templates/run-controller-*.yaml` renders Deployment, ConfigMap, RBAC, and NetworkPolicy. |

---

## File structure

| File | Responsibility |
|---|---|
| `api/v1alpha1/agentrun_types.go`, `agentrun_crd_test.go` (modify) | Add `spec.sourceTag`, `status.{actorUID,atespace,sandboxClass,snapshotTag}`, CEL rules, CRD & envtest admission tests |
| `config/crd/maku.ogenki.io_agentruns.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_agentruns.yaml`, `api/v1alpha1/zz_generated.deepcopy.go` (generated) | `task crd:gen` outputs |
| `internal/runwatch/run.go`, `runwatch_test.go` (modify) | Decode `ActorUID`, `Atespace`, `SandboxClass`, `SnapshotTag` from `AgentRun` status |
| `internal/factory/runs/runs.go`, `runs_test.go` (modify) | Write `spec.sourceTag` when set; decode `status.snapshotTag`, `actorUID`, `atespace`, `sandboxClass` |
| `third_party/substrate/proto/ateapi/v1/ateapi.proto` (create) | Vendored Apache-2.0 Substrate `v1.1.0` `ateapi.proto` |
| `internal/substrateproto/ateapiv1/*.pb.go`, `doc.go` (generate/create) | Generated protobuf/gRPC stubs via `hack/substrate-proto.sh` |
| `internal/substrate/doc.go`, `errors.go`, `client.go`, `router.go`, `client_test.go` (create) | mTLS gRPC `Control` client, error mapping, `atenet-router` `/maku/{start,status,begin-agent,stop}` HTTP client |
| `internal/substrate/substratetest/fake.go`, `fake_test.go` (create) | Thread-safe in-memory fake `Control` + harness control server for `runctl` unit & envtest tests |
| `internal/metrics/substrate.go` (create), `metrics.go` (modify) | Register `rooms_substrate_actor_ops_total`, `rooms_substrate_actor_start_seconds`, `rooms_substrate_active_actors`, `rooms_substrate_active_tags` |
| `internal/runctl/substrate_config.go`, `substrate_config_test.go` (create), `config.go` (modify) | `RuntimeMode` (`pod` \| `substrate`) and `SubstrateConfig` strict validation |
| `internal/runctl/substrate_template.go`, `substrate_template_test.go` (create) | Deterministic `ActorTemplate` builder (harness + browser + postgres/redis containers, `durableDir`, `systemInfo` trust bundle, `MEMORY` golden snapshot) |
| `internal/runctl/substrate_egress.go`, `substrate_egress_test.go` (create) | Per-Actor `EgressPolicy` builder (Phase 1 with install hosts + sentinel; Phase 2 runtime-only; narrow MITM + `tls_passthrough`) |
| `internal/runctl/substrate_reconciler.go`, `substrate_reconciler_test.go`, `substrate_envtest_test.go` (create) | Substrate `Reconciler` state machine: create/resume/bootstrap, install-close handshake, deadlines, revocation, `maxConcurrentActors` + `RESOURCE_EXHAUSTED`, `CRASHED → Disrupted` |
| `internal/runctl/substrate_gc.go`, `substrate_gc_test.go` (create) | 10-minute orphan-Actor sweep (`manager.Runnable`, leader-only) |
| `internal/app/runcontroller.go` (modify) | Dispatch `pod` vs `substrate` reconciler + orphan GC + metrics wiring based on `cfg.EffectiveRuntimeMode()` |
| `charts/maku/values.yaml`, `values.schema.json`, `templates/run-controller-{config,deployment,networkpolicy}.yaml`, `tests/render.sh` (modify) | Support `runController.runtimeMode: substrate` + Substrate endpoint/CA/cert mounts and NetworkPolicy |

---

## Task 1: Add `sourceTag` and Substrate status fields to `AgentRun` CRD (PR 7)

**Files:**
- Modify: `api/v1alpha1/agentrun_types.go`
- Modify: `api/v1alpha1/curlyquotes_test.go` (verify CEL strings pass)
- Modify: `api/v1alpha1/agentrun_crd_test.go` (create if not present; follow `project_crd_test.go` / `task_crd_test.go` pattern)
- Regenerate: `config/crd/maku.ogenki.io_agentruns.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_agentruns.yaml`, `api/v1alpha1/zz_generated.deepcopy.go`

- [ ] **Step 1: Write failing CRD & admission tests**

Test via `startAdmission(t)` (envtest):
1. Creating an `AgentRun` with `spec.sourceTag: "tag-abcdefgh"` succeeds.
2. Mutating, adding, or removing `spec.sourceTag` after creation is rejected by CEL (`"sourceTag is immutable and cannot be added or removed after creation"`).
3. Invalid `spec.sourceTag` (`"UPPER"`, `"../bad"`, `> 63` chars) is rejected.
4. Writing `status.{actorUID, atespace, sandboxClass, snapshotTag}` via status subresource succeeds, and `status.sandboxClass` enum accepts only `gvisor` or `microvm` (when non-empty).
5. All new string fields satisfy `bounded(t, ...)` (`maxLength` or enum present in generated CRD schema).

- [ ] **Step 2: Add fields and CEL markers to `api/v1alpha1/agentrun_types.go`**

On `AgentRunSpec` CEL header:
```go
// +kubebuilder:validation:XValidation:rule="has(self.sourceTag) == has(oldSelf.sourceTag) && (!has(self.sourceTag) || self.sourceTag == oldSelf.sourceTag)",message="sourceTag is immutable and cannot be added or removed after creation"
```
Field on `AgentRunSpec`:
```go
	// SourceTag names a VOLUMES Snapshot Tag in this run's Atespace (same dataClass) to seed
	// /workspace from (PR revision or Room Fork). Immutable once set.
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	// +optional
	SourceTag string `json:"sourceTag,omitempty"`
```
Fields on `AgentRunStatus`:
```go
	// ActorUID is the Substrate Actor's metadata.uid for audit and orphan matching.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	ActorUID string `json:"actorUID,omitempty"`
	// Atespace is the Substrate Atespace hosting the Actor (maku-public or maku-internal).
	// +kubebuilder:validation:MaxLength=63
	// +optional
	Atespace string `json:"atespace,omitempty"`
	// SandboxClass is the resolved Substrate sandbox isolation class.
	// +kubebuilder:validation:Enum=gvisor;microvm
	// +optional
	SandboxClass string `json:"sandboxClass,omitempty"`
	// SnapshotTag is the VOLUMES Tag captured before Actor deletion for revision or fork reuse.
	// +kubebuilder:validation:MaxLength=63
	// +optional
	SnapshotTag string `json:"snapshotTag,omitempty"`
```

- [ ] **Step 3: Regenerate CRDs and run tests**

Run:
```bash
task crd:gen
task crd:check
go test -race -count=1 ./api/v1alpha1/...
```
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add api/v1alpha1 config/crd charts/agent-factory-crds/files
git commit -m "feat(api): add sourceTag and Substrate status fields to AgentRun"
```

---

## Task 2: Decode new `AgentRun` fields in `internal/runwatch` and `internal/factory/runs` (PR 7)

**Files:**
- Modify: `internal/runwatch/run.go`, `internal/runwatch/runwatch_test.go`
- Modify: `internal/factory/runs/runs.go`, `internal/factory/runs/runs_test.go`

- [ ] **Step 1: Write failing tests in `runwatch_test.go` and `runs_test.go`**

Assert:
- `runwatch` extracts `status.actorUID`, `status.atespace`, `status.sandboxClass`, and `status.snapshotTag` from unstructured `AgentRun`s.
- `runs.Build` writes `spec.sourceTag` only when `Spec.SourceTag != ""` (omitted when empty so existing manifests stay byte-identical).
- `runs.decode` populates `Run.SnapshotTag`, `Run.ActorUID`, `Run.Atespace`, `Run.SandboxClass`.

- [ ] **Step 2: Implement field decoding/encoding**

Update `internal/runwatch/run.go` and `internal/factory/runs/runs.go`.

- [ ] **Step 3: Run tests & PR 7 quality gate**

Run:
```bash
go test -race -count=1 ./internal/runwatch/... ./internal/factory/runs/...
task check
```
Expected: `task check` exits 0.

- [ ] **Step 4: Commit & open PR 7**

```bash
git add internal/runwatch internal/factory/runs
git commit -m "feat(runwatch): decode Substrate status and sourceTag fields on AgentRun"
```

---

## Task 3: Vendor `ateapi.proto` and generate `internal/substrateproto/ateapiv1` (PR 8)

**Files:**
- Create: `third_party/substrate/proto/ateapi/v1/ateapi.proto`
- Modify: `hack/substrate-proto.sh`
- Create: `internal/substrateproto/ateapiv1/doc.go`, `proto_test.go`
- Generate: `internal/substrateproto/ateapiv1/ateapi.pb.go`, `ateapi_grpc.pb.go`

- [ ] **Step 1: Vendor `ateapi.proto` (`agent-substrate/substrate@v1.1.0`) and extend `hack/substrate-proto.sh`**

Add `ateapi/v1/ateapi.proto` generation to `hack/substrate-proto.sh` (with `--go_opt=Mateapi/v1/ateapi.proto=github.com/Smana/maku/internal/substrateproto/ateapiv1` and SPDX header check).

- [ ] **Step 2: Write wire-name pinning test (`internal/substrateproto/ateapiv1/proto_test.go`)**

Pin `Control_ServiceDesc.ServiceName == "ate.api.v1.Control"` and confirm key RPCs (`CreateActor`, `SuspendActor`, `ResumeActor`, `DeleteActor`, `ListActors`, `CreateActorEgressPolicy`, `UpdateActorEgressPolicy`, `DeleteActorEgressPolicy`, `CreateActorTemplate`, `GetActorTemplate`, `CreateTag`, `ListTags`, `DeleteTag`, `GetAtespace`, `ListWorkers`) exist.

- [ ] **Step 3: Run tests and SPDX check**

Run:
```bash
go mod tidy
go test -race -count=1 ./internal/substrateproto/...
./hack/spdx.sh
```
Expected: PASS; `go.mod` adds zero new third-party modules.

- [ ] **Step 4: Commit**

```bash
git add third_party/substrate/proto/ateapi/v1/ateapi.proto internal/substrateproto/ateapiv1 hack/substrate-proto.sh
git commit -m "feat(substrate): generate ateapi v1 gRPC stubs"
```

---

## Task 4: Build `internal/substrate` client, router bootstrapper, and `substratetest.Fake` (PR 8)

**Files:**
- Create: `internal/substrate/doc.go`
- Create: `internal/substrate/errors.go`
- Create: `internal/substrate/client.go`
- Create: `internal/substrate/router.go`
- Create: `internal/substrate/client_test.go`
- Create: `internal/substrate/substratetest/fake.go`
- Create: `internal/substrate/substratetest/fake_test.go`

- [ ] **Step 1: Write failing tests in `internal/substrate/client_test.go`**

Spin up an in-process mTLS gRPC server implementing `ateapiv1.ControlServer` and a mock mTLS `atenet-router` `CONNECT` server:
1. `Client` dials over TLS 1.3 with Substrate CA + dynamically reloaded client cert (`GetClientCertificate`), maps gRPC status codes (`NotFound`, `AlreadyExists`, `ResourceExhausted`, `PermissionDenied`) into `ErrNotFound`, `ErrAlreadyExists`, `ErrResourceExhausted`, `ErrPermissionDenied` wrapped with `%w`.
2. `Router.Start(ctx, atespace, actorName, req)` POSTs `wire.BootstrapRequest` to `http://127.0.0.1:8084/maku/start` over `atenet-router` `CONNECT`, returning `ErrAlreadyStarted` on `409` and `nil` on `200`.
3. `Router.Status`, `Router.BeginAgent`, and `Router.Stop` hit `/maku/status`, `/maku/begin-agent`, and `/maku/stop` with bounded timeouts and response caps.
4. `substratetest.Fake` enforces real Substrate invariants in memory: immutable `ActorTemplate` (409 on mismatched recreate), unique `(atespace, actorName)` (`AlreadyExists`), `EgressPolicy` create/update/delete, `SuspendActor(VOLUMES)` + `CreateTag` + `ResumeActor`, `Exhausted` failure injection, `CrashActor(atespace, name)` helper, and per-actor harness phase control.

- [ ] **Step 2: Implement `internal/substrate` and `internal/substrate/substratetest`**

Keep `internal/substrate` completely free of Kubernetes `client-go` or `controller-runtime` imports (pure Substrate client seam).

- [ ] **Step 3: Run tests & PR 8 quality gate**

Run:
```bash
go test -race -count=1 ./internal/substrate/...
task check
```
Expected: `task check` exits 0.

- [ ] **Step 4: Commit & open PR 8**

```bash
git add internal/substrate
git commit -m "feat(substrate): add mTLS ateapi client, router bootstrapper and test fake"
```

---

## Task 5: Add Substrate `runctl` config and `rooms_substrate_*` metrics (PR 9)

**Files:**
- Create: `internal/runctl/substrate_config.go`, `substrate_config_test.go`
- Modify: `internal/runctl/config.go`
- Create: `internal/metrics/substrate.go`, `substrate_test.go`
- Modify: `internal/metrics/metrics.go`

- [ ] **Step 1: Write failing config & metric tests**

Config tests (`substrate_config_test.go`):
- `runtimeMode: ""` or `"pod"` leaves existing pod config validation untouched.
- `runtimeMode: "substrate"` requires `substrate.apiEndpoint`, `substrate.routerURL`, `substrate.idpIssuer`, `substrate.caFile`, `substrate.clientCertFile`, distinct `atespaces.public.name` & `atespaces.internal.name` (defaulting to `maku-public` / `maku-internal`), non-empty `workerSelector` per Atespace, `maxConcurrentActors >= 1`, `storageBackend` in `{gcs, s3, rustfs}`, and `model.mode == "gateway"` (Substrate runs never mount raw provider API keys).
- `tagTTL` defaults to `168h` (7 d), bounded `[1h, 720h]`.
- `atespaces.internal.requireMicroVM` defaults to `true` when unset (explicit `false` opt-out allowed with config warning).
- Refuses unknown `runtimeMode` or `allowUnsandboxed: true` under `runtimeMode: substrate`.

Metric tests (`internal/metrics/substrate_test.go`):
- Verify `maku_rooms_substrate_actor_ops_total`, `maku_rooms_substrate_actor_start_seconds`, `maku_rooms_substrate_active_actors`, and `maku_rooms_substrate_active_tags` scrape with closed labels only.

- [ ] **Step 2: Implement `substrate_config.go` and `internal/metrics/substrate.go`**

Wire `Substrate` validation into `Config.Load` / `Validate` when `c.EffectiveRuntimeMode() == RuntimeModeSubstrate`.

- [ ] **Step 3: Run tests**

Run:
```bash
go test -race -count=1 ./internal/runctl/... -run TestSubstrateConfig
go test -race -count=1 ./internal/metrics/...
```
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add internal/runctl/config.go internal/runctl/substrate_config.go internal/runctl/substrate_config_test.go internal/metrics
git commit -m "feat(runctl): add Substrate runtime config and metrics"
```

---

## Task 6: Implement deterministic `ActorTemplate` catalog builder (PR 9)

**Files:**
- Create: `internal/runctl/substrate_template.go`
- Create: `internal/runctl/substrate_template_test.go`

- [ ] **Step 1: Write failing unit tests in `substrate_template_test.go`**

Table-driven tests verifying:
1. Deterministic template name `maku-<harness>-<size>-<12-hex-sha>` across identical inputs; changes when image digest, browser flag, services list, or size changes; independent of `services` ordering (`[redis, postgres]` == `[postgres, redis]`).
2. `harness` container: digest-pinned image (`@sha256:...`), env `SUBSTRATE_MODE=1`, `HOME=/workspace`, UID `10001`, `drop: ALL`, `readOnlyRootFilesystem: false` (or writable `/tmp` + `/workspace`), wakeup probe `GET :8084/maku/readyz`, required `resources.limits` (`cpu_millicores`, `memory_bytes` mapped from `small`/`medium`/`large`).
3. Volumes: `workspace` (`durableDir` at `/workspace`, sized per `size`) + `egress-trust` (`systemInfo` `trustBundle` with `egress-mitm.ate.dev` and `system-roots.ate.dev` mounted at `/run/ate/egress-trust-bundle/trust-bundle.pem`).
4. Golden snapshot config: `preferred_fidelity: MEMORY`, `golden_snapshot_config.mode: ENABLED`.
5. Opt-in `browser` container when `spec.screenshots.enabled`: pinned `images.browser` running Playwright MCP + `maku-browser-gate` on loopback `:8086`, zero secrets.
6. Opt-in `postgres` (`:5432`) and `redis` (`:6379`) containers when named in `spec.services`.
7. Refuses non-digest-pinned images (Substrate requires digest-pinned images for deterministic snapshots).
8. Refuses custom `spec.image` outside `runtime.allowedImages` (matching existing rule).
9. Zero real credentials, zero task text, zero repository names, and zero `runID`s appear anywhere in the generated `ActorTemplate` (ensuring templates remain generic and bounded across repositories!).

- [ ] **Step 2: Implement `internal/runctl/substrate_template.go`**

Add pure `BuildActorTemplate(cfg Config, run *v1alpha1.AgentRun) (templateName string, tpl *ateapiv1.ActorTemplate, err error)` and `ensureTemplate(ctx, ctl, atespace, tpl)` (calls `CreateActorTemplate`, treating `ErrAlreadyExists` as success and caching known `(atespace, templateName)` in memory).

- [ ] **Step 3: Run tests**

Run:
```bash
go test -race -count=1 ./internal/runctl/... -run TestBuildActorTemplate
```
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add internal/runctl/substrate_template.go internal/runctl/substrate_template_test.go
git commit -m "feat(runctl): add deterministic Substrate ActorTemplate catalog builder"
```

---

## Task 7: Implement per-Actor narrow-MITM & two-phase `EgressPolicy` builder (PR 9)

**Files:**
- Create: `internal/runctl/substrate_egress.go`
- Create: `internal/runctl/substrate_egress_test.go`

- [ ] **Step 1: Write failing table-driven tests in `substrate_egress_test.go`**

Cover every row of Spec Design §5:
1. **Model gateway (`https` MITM):** exact host & port (`8080` public / `8081` internal) with `replace_headers` injecting `Authorization: Bearer <ActorJwt(audiences=[<prefix>.<class>.<model>, ...judge, ...light])>` — deduplicated, 1–3 audiences strictly matching the run's allowed aliases (never wildcards).
2. **Room tools (`https` MITM):** when `spec.roomRef != ""`, opens `maku-broker:8090` with `ActorJwt(audiences=["room-tools"])`; omitted when `spec.roomRef == ""`.
3. **Cluster tools (`https` MITM):** opened with `ActorJwt(audiences=[<prefix>.<role>.<class>])` only when `cfg.ClusterToolsFor(run)` matches.
4. **GitHub git (`https` MITM):** `github.com:443` with `replace_headers` injecting `Authorization: Basic <ExternalSecret("ate-secret://maku-github/<runID>/git-basic")>`.
5. **GitHub API (`https` MITM):** `api.github.com:443` with `Authorization: Bearer <ExternalSecret("ate-secret://maku-github/<runID>/bearer")>` — **omitted completely** when `run.Annotations[runwatch.ForgeAPIAnnotation] == "deny"`.
6. **OTLP collector:** opened (plain `http` or `https` without credential injection) only when `cfg.Tracing.enabled()`.
7. **Package registries (`tls_passthrough`, never MITM):** added from `spec.egress.profiles` for `dataClass == "public"` ONLY; strictly empty for `dataClass == "internal"`.
8. **Two-phase install window:**
   - `BuildEgressPolicy(cfg, run, runID, phaseInstall)`: when `spec.loop.checks && spec.sourceTag == ""`, appends `cfg.InstallEgress` hosts AND `install-check.maku.invalid:443` as `tls_passthrough`.
   - `BuildEgressPolicy(cfg, run, runID, phaseRuntime)`: strips all install hosts and `install-check.maku.invalid`.
9. **Zero broker `:8443` egress:** `maku-broker:8443` is NEVER in any Actor's `EgressPolicy` (external `maku-bridge` owns `:8443`).

- [ ] **Step 2: Implement `internal/runctl/substrate_egress.go`**

Pure function `BuildEgressPolicy(cfg Config, run *v1alpha1.AgentRun, runID string, installOpen bool) (*ateapiv1.EgressPolicy, error)`.

- [ ] **Step 3: Run tests**

Run:
```bash
go test -race -count=1 ./internal/runctl/... -run TestBuildEgressPolicy
```
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add internal/runctl/substrate_egress.go internal/runctl/substrate_egress_test.go
git commit -m "feat(runctl): add per-Actor narrow-MITM and two-phase EgressPolicy builder"
```

---

## Task 8: Implement Substrate `Reconciler` state machine & orphan-Actor GC (PR 9)

**Files:**
- Create: `internal/runctl/substrate_reconciler.go`
- Create: `internal/runctl/substrate_gc.go`
- Create: `internal/runctl/substrate_reconciler_test.go`
- Create: `internal/runctl/substrate_gc_test.go`
- Create: `internal/runctl/substrate_envtest_test.go`

- [ ] **Step 1: Write failing reconciler lifecycle & failure-mode tests (`substrate_reconciler_test.go`)**

Using controller-runtime fake client + `substratetest.Fake`:
1. **Happy path (golden start, non-checks run):** `CreateActorTemplate` → `CreateActor(atespace=maku-public, name=run-<id>, workerSelector)` → `CreateActorEgressPolicy(installOpen=false)` → `ResumeActor` → `POST /maku/start` (verify zero real credentials in payload!) → writes `status.{phase: Running, actorUID, atespace, sandboxClass}` → when `/maku/status` reports `finished (exitCode=0)` → `DeleteActorEgressPolicy` → `DeleteActor` → writes `status.{phase: Succeeded, finishedAt}`.
2. **Two-phase install close (checks run):** initial `EgressPolicy` has install hosts + `install-check.maku.invalid`; when `/maku/status` reports `phase: "install_done"`, reconciler calls `UpdateActorEgressPolicy(installOpen=false)` and `POST /maku/begin-agent`; run proceeds to `running` and `Succeeded`.
3. **`sourceTag` start:** `AgentRun` with `spec.sourceTag: "tag-prev1234"` passes `source_tag: "tag-prev1234"` to `CreateActor` and sets `resumed: false, waitInstallClose: false` (skips Phase 1 install window when tag already holds toolchain) — and records `source="tag"` on `rooms_substrate_actor_start_seconds`.
4. **Data-class isolation & `requireMicroVM`:** `dataClass: internal` creates Actor in `maku-internal` with `internal.workerSelector`; refuses run (`Failed / Refused`) if `requireMicroVM: true` and resolved pool/selector is not `microvm`.
5. **Hard deadline (`spec.budget.maxMinutes`):** once `now.Sub(startedAt) >= maxMinutes`, reconciler immediately calls `DeleteActorEgressPolicy`, calls best-effort `POST /maku/stop` (bounded 5 s), deletes Actor, and sets `Failed / DeadlineExceeded`.
6. **Revocation (`AnnRevoked != ""`):** immediately calls `DeleteActorEgressPolicy` + `DeleteActor` (skips `/maku/stop` on manual revoke) and writes `Revoked`.
7. **Concurrency cap & `RESOURCE_EXHAUSTED`:** when active non-terminal non-suspended `AgentRun`s in an Atespace equal `maxConcurrentActors`, OR `ResumeActor` returns `substrate.ErrResourceExhausted`, reconciler sets `Pending / PoolCapacity` and returns `RequeueAfter: 15 * time.Second` (never fails the run).
8. **Crash recovery (`ACTOR_STATE_CRASHED`):** when `GetActor` reports `ACTOR_STATE_CRASHED` without `finished` in `/maku/status`, reconciler deletes the Actor and sets `status.phase = Failed, status.reason = ReasonDisrupted` (matching `maku-factory`'s existing auto-resume trigger).
9. **Idempotency across restarts:** re-reconciling a `Running` `AgentRun` whose Actor already exists skips `CreateActor`, handles `POST /maku/start` idempotently (`200` on same `runID`), and polls `/maku/status`.
10. **Orphan-Actor GC (`substrate_gc_test.go`):** periodic sweep lists Actors in `maku-public` and `maku-internal`, skips Actors younger than a 2-minute creation grace window (avoiding racing a freshly created `AgentRun`), and deletes any Actor whose `AgentRun` does not exist or is in a terminal phase.

- [ ] **Step 2: Implement `substrate_reconciler.go` and `substrate_gc.go`**

- Consumer-side `SubstrateControl` and `HarnessRouter` interfaces declared in `internal/runctl`.
- `SubstrateReconciler` watches `&v1alpha1.AgentRun{}` only (no Pod watch!) and requeues active runs every `5s` (or configurable `PollInterval` for instant tests) to observe `/maku/status` and Actor state.
- `OrphanGC` implements `manager.Runnable` with `NeedLeaderElection() bool { return true }`, ticking every 10 min via `select` over `ctx.Done()` and injectable ticker.
- Record `rooms_substrate_actor_ops_total`, `rooms_substrate_actor_start_seconds`, and `rooms_substrate_active_actors` at every transition.

- [ ] **Step 3: Add envtest integration test (`substrate_envtest_test.go`)**

Run `SubstrateReconciler` against real envtest API server with the generated `AgentRun` CRD + `substratetest.Fake`, asserting CRD status transitions, CEL immutability, and terminal status persistence.

- [ ] **Step 4: Run tests**

Run:
```bash
go test -race -count=1 ./internal/runctl/...
```
Expected: PASS (both legacy `pod` tests and new `substrate` tests green).

- [ ] **Step 5: Commit**

```bash
git add internal/runctl
git commit -m "feat(runctl): implement Agent Substrate reconciler, two-phase egress and orphan GC"
```

---

## Task 9: Wire `runtime.mode: substrate` into `internal/app/runcontroller.go` and `charts/maku` (PR 9)

**Files:**
- Modify: `internal/app/runcontroller.go`
- Modify: `charts/maku/values.yaml`
- Modify: `charts/maku/values.schema.json`
- Modify: `charts/maku/templates/run-controller-config.yaml`
- Modify: `charts/maku/templates/run-controller-deployment.yaml`
- Modify: `charts/maku/templates/run-controller-networkpolicy.yaml` (and `run-controller-cnp.yaml`)
- Modify: `charts/maku/tests/render.sh`

- [ ] **Step 1: Wire `RunController` dispatch in `internal/app/runcontroller.go`**

When `cfg.EffectiveRuntimeMode() == runctl.RuntimeModeSubstrate`:
- Construct `*substrate.Client` and `*substrate.Router` from `cfg.Substrate` (fail fast if CA/cert unreadable).
- Register `*runctl.SubstrateReconciler` and `*runctl.OrphanGC` on the manager (no Pod watch, no legacy Pod preflight probe).
- When `pod`, preserve exact existing behavior.

- [ ] **Step 2: Add failing chart render tests in `charts/maku/tests/render.sh`**

Assert:
1. Default render (`runController.runtimeMode` unset / `pod`) stays byte-for-byte identical.
2. Render with `runController.runtimeMode=substrate` + Substrate endpoints/CA/cert:
   - ConfigMap parses cleanly through `runctl.LoadConfig`
   - Deployment mounts Substrate CA & client cert bundle (`PodCertificateRequest` or Secret)
   - NetworkPolicy allows egress to `ate-api-server:443` and `atenet-router:8444` (and drops Pod/Cilium egress-proxy references)
   - RBAC in `substrate` mode still manages `agentruns` and `agentruns/status` only (no Pod/Secret write needed once cut over in Phase 4).

- [ ] **Step 3: Update chart templates, sync schemas, and run full PR 9 gate**

Run:
```bash
task install:schemas
task chart:check
task check
```
Expected: `task check` exits 0.

- [ ] **Step 4: Commit & open PR 9**

```bash
git add internal/app/runcontroller.go charts/maku internal/install/schema
git commit -m "feat(runctl): wire Substrate runtime mode in run-controller app and chart"
```

---

## Phase 3 exit checklist

- [ ] `AgentRun` carries immutable `spec.sourceTag` and `status.{actorUID,atespace,sandboxClass,snapshotTag}` with CRD CEL + `runwatch`/`runs` decoding.
- [ ] `internal/substrate` speaks mTLS gRPC `ateapi v1` + `atenet-router` `CONNECT` with zero `go.ate.dev/substrate` module dependency, confined strictly to `maku-run-controller`.
- [ ] `internal/runctl` reconciles full Substrate run lifecycles (bounded golden `ActorTemplate` catalog, narrow-MITM + `tls_passthrough` `EgressPolicy`, two-phase install close, multi-container browser & loopback Postgres/Redis, deadlines, revocation, `maxConcurrentActors` + `RESOURCE_EXHAUSTED`, `CRASHED → Disrupted`, 10-min orphan-Actor GC, and `maku_rooms_substrate_*` metrics).
- [ ] `task check` exits 0 with both `pod` and `substrate` modes passing.
