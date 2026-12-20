# Agent Substrate as Maku's unique sandboxing runtime: design

**Status:** decided with the owner (grilling session, 2026-12-20); not built.
**Scope:** `api/v1alpha1` (`AgentRun` additive fields), `internal/runwatch`, `internal/authn`,
`internal/bridgeapi`, `internal/mcp`, `internal/bridge`, `internal/app` (`bridge.go`, `broker.go`,
`factory.go`, `runcontroller.go`, `mcp.go`, `jwks.go`), `internal/factory/minter`,
`internal/factory/credprovider` (new), `internal/factory/meter`, `internal/factory/reconciler`,
`internal/factory/runs`, `internal/factory/config`, `internal/substrate` (new client & contracts),
`internal/runctl` (rewritten to Substrate; legacy Pod/CNP/NetPol/egress-proxy removed in Phase 4),
`internal/suspend`, `internal/preflight`, `images/maku-harness`, `images/maku-opencode`,
`charts/maku`, `charts/maku-factory`, `charts/maku-gateway`, `charts/agent-factory`,
`charts/agent-factory-crds`, `hack/quickstart/`, `website/content/docs/` (ADR-0065 + reader pages).
**Not here:** everything listed under [Left out](#left-out).

**Sources:** codebase audit at `caade330`; live upstream audit on 2026-12-20 against
`agent-substrate/substrate@v1.1.0` (2026-12-15) and `main` (`6a1ae7c539`, 2026-12-19) — specifically
`api/ateapi/v1/ateapi.proto`, `api/credprovider/v1/credprovider.proto`, `docs/guides/actor-jwts.md`,
`docs/guides/egress-credential-injection.md`, `docs/guides/egress-traffic.md`,
`docs/guides/egress-trust-bundle.md`, `docs/reference/sandbox-classes.md`,
`docs/security/security.md`, `docs/security/threat-model.md`, and
`cmd/atecontroller/internal/controllers/workerpool_apply.go`; and
[alternatives.md](../../../website/content/docs/concepts/alternatives.md) (December 2026
re-evaluation dropping `kagent`).

## Goal

**Replace Maku's custom Kubernetes Pod runtime (`maku-run-controller` pods, Cilium/NetworkPolicy
egress stacks, `egress-proxy`, per-run `<run>-git` Secrets, and in-pod `maku-bridge`) with direct
upstream Agent Substrate as Maku's unique sandboxing system.**

For enterprise deployments, this moves Maku to:

- **Zero credentials inside sandboxes:** GitHub App tokens, model gateway JWTs, room-tools JWTs,
  cluster-tools JWTs, and room-broker credentials never touch container filesystems, environment
  variables, process memory, or snapshots.
- **CNI-agnostic default-deny egress:** one DNS relay (`NXDOMAIN` on unlisted hosts) + L7 egress
  gateway (`atenet-egress`) replacing Maku's split `cilium` and `kubernetes` (`egress-proxy`) modes.
- **Hardware microVM and gVisor parity:** Kata 4.4 / Cloud Hypervisor v53.1 `microvm` pools and
  gVisor pools behind one uniform API, separated into `maku-public` and `maku-internal` Atespaces.
- **Warm starts, hot revisions, and stateful room forks:** ~3 s golden harness boots, `VOLUMES`
  suspend/resume during approval waits, and cross-run `Tag` handoff for PR revisions and forked
  rooms.
- **Zero `kagent` middle layer:** `maku-factory`, `maku-broker`, `maku-gateway` (`agentgateway`),
  and OpenCode/OpenHands remain Maku's; Maku speaks directly to CNCF Agent Substrate.

## Evidence

### Maku seams verified at `caade330`

| Fact | Where |
|---|---|
| `AgentRun` is immutable on `role`, `repository`, `baseRef`, `branch`, `principal`, `model`, `effort`, `dataClass`, `harness`, `size`, `egress`, `roomRef`, `queueName`, `suspendable`, `prDraft`, `meteredBy`, `loop`, `screenshots`, `image`, `services` | `api/v1alpha1/agentrun_types.go:34-156` |
| `maku-factory` (`runs.Client`, `reconciler`, `api`, `meter`, `killswitch`, `applier`, `drills`) and `maku-broker` (`runwatch`, `roomctrl`, `bridgeapi`, `mcp`, `humanapi`, `suspend`) all consume `AgentRun` — zero other packages construct Pods | `internal/factory/runs/runs.go`, `internal/runwatch/run.go`, `internal/app/broker.go:899-915`, `internal/app/factory.go:1370-1384` |
| `minter.Minter.Mint(ctx, repo, role, enforced)` mints single-repo 1 h GitHub App installation tokens with strict scope verification against `TableHR12` and immediate revocation on mismatch; `RunTokens` wraps it to apply `<run>-git` Secrets | `internal/factory/minter/minter.go:44-95`, `roles.go:68-116`, `runs.go:72-379` |
| `internal/authn/jwt.go` already validates `RS256` and `ES256` OIDC JWTs offline via JWKS with exact single-audience check; `runwatch.Kind.RunSubject()` builds the subject regex for `meter` (`ar_agent` / `x_ar_agent`) | `internal/authn/jwt.go:64-67,219-271`, `internal/runwatch/kind.go:89-92`, `internal/factory/meter/vm.go:161-176`, `vl.go:72-74` |
| `charts/maku-gateway` validates JWT `iss`/`jwks` (`Strict`), checks `jwt.sub.matches(...)` and `jwt.aud.exists(a, a.startsWith("<prefix>.<class>."))` per listener, pins `"<prefix>.<class>.<alias>" in jwt.aud` per route, and sets `x-ar-agent`, `ar_agent`, `x_ar_agent` from `jwt.sub` | `charts/maku-gateway/templates/policies-identity.yaml:6-152`, `routes.yaml:68-75` |
| `maku-broker:8090` (`internal/mcp`) derives `runID` from `SubPatterns` and role/gates solely from watched `AgentRun`; `maku-broker:8443` (`internal/bridgeapi`) checks `s.Runs.Authenticate` + `s.Watch.Live(runID)` + room lease | `internal/mcp/server.go:194-258`, `internal/bridgeapi/server.go:384-427` |
| `agent_run.py` reads `TASK_FILE`, `RULES_FILE`, and pod env at PID 1; starts `agent-server` (`:8000`) or `opencode serve` (`:8000`); runs blobless clone, `agent-checks --install`, `close_install`, polling loop, `final_checks`, `POST $BRIDGE_URL/final-read`, and 15 s `SIGTERM` `disrupted()` checkpoint-push | `images/maku-harness/agent_run.py:991-1064,1734-1776,2706-2970`, `images/maku-opencode/opencode_driver.py:139-281` |
| Module already runs Go 1.27.5, `k8s.io/api v0.37.3`, `google.golang.org/protobuf v1.36.12`, and `controller-runtime v0.25.3` | `go.mod:3-45` |

### Upstream Agent Substrate contracts verified at `v1.1.0` / `main` (`6a1ae7c539`)

| Fact | Where |
|---|---|
| `Actor` carries only `metadata` (`atespace`, `name`, `uid`), `actor_template`, `worker_selector`, `source_tag`, `status` — no per-actor `env`, no ConfigMap mounts, no `ActiveDeadlineSeconds` | `api/ateapi/v1/ateapi.proto:614-663` |
| `ActorTemplate` is immutable: up to 10 `containers` sharing localhost (digest-pinned images), up to 32 `volumes` (`durableDir`, read-only OCI `image`, `systemInfo` trust bundle, preview CSI `external`), required `resources.limits` (`cpu_millicores`, `memory_bytes`), `snapshot_config` (`VOLUMES`/`ROOTFS`/`MEMORY`, golden mode) | `api/ateapi/v1/ateapi.proto:1565-1960` |
| `EgressPolicy` (singleton `default` per `Actor`) matches `(hostname, port)` only: `http`, `https` (MITM with `replace_headers`), or `tls_passthrough`. DNS relay answers `NXDOMAIN` for unlisted hosts (~5 s update); gateway policy cache default 10 s | `api/ateapi/v1/ateapi.proto:664-1123`, `docs/guides/egress-traffic.md` |
| `ActorJwtSource` mints `ES256`/`RS256` JWTs from `ate-idp-server` (`iss: https://idp.<ns>.svc`, `sub: actor/<atespace>/<name>`, `aud: [1..16 audiences]`, `actor.ate.dev: {atespace, actorName, actorUID}`, 300–3600 s) | `docs/guides/actor-jwts.md` |
| `CredentialProvider` is one mTLS gRPC RPC: `FetchSecret(uri, actor_spiffe_id) -> opaque_bytes` | `api/credprovider/v1/credprovider.proto` |
| `atenet-router` reaches any actor container port over mTLS HTTP or HTTP `CONNECT` (`:8444`) with `ate-target-actor: <atespace>/<actor>` header, restricted by `--ingress-allowed-spiffe-ids` | `docs/reference/api-guide.md:220-255` |
| `ate-api-server` always enforces embedded OpenFGA authorization (global + per-atespace roles); upstream flat Helm chart merged in `#4149` (backport `#4688`) | `docs/guides/authorization.md`, PR `#4149` |
| Worker pods run `privileged: false`, `UID 0`, `SYS_ADMIN`/`NET_ADMIN`, unconfined AppArmor/seccomp (`#2750` open for worker seccomp); per-actor snapshot tokens exist on GCS only (S3 uses shared `atelet` role; `#3998` envelope encryption, `#2240` AWS install, `#1657` gVisor CPU leveling, `#4674` egress UID binding remain open) | `cmd/atecontroller/internal/controllers/workerpool_apply.go:402-501`, `docs/security/security.md` |

## Decisions

Numbered 1–16 matching the grilling session (Q1–Q16):

1. **Keep the `AgentRun` CRD and rewrite `maku-run-controller` as the Substrate driver.** `maku-factory` and `maku-broker` keep their `AgentRun` contract; all Substrate gRPC (`ateapi`) calls stay confined to `maku-run-controller` (and its new `internal/substrate` client). All Pod/CNP/NetPol/egress-proxy rendering is removed at cutover.
2. **1 UUID `Actor` per `AgentRun` + optional cross-run `Tag` handoff.** Every `AgentRun` owns exactly one Actor named `<namePrefix><runID>` (`run-<8 base32>`), preventing name reuse (`substrate#2208`) and preserving immutable role, egress, model, and budget accounting. Within a live run, an attended Actor suspends during approval waits and resumes hot; at implementer run end (or Room Fork), `maku-run-controller` may snapshot a `VOLUMES` `Tag` (`AgentRun.status.snapshotTag`) that a follow-up revision or forked `AgentRun` references via `spec.sourceTag`.
3. **Move `maku-bridge` outside the sandbox over `atenet-router` mTLS.** Because Substrate egress identity is per-Actor (not per-container), keeping `maku-bridge` inside the Actor would let prompt-injected harness code impersonate `maku-bridge` to `:8443`. An external `maku-bridge` Deployment in `agent-system` polls/streams each live Actor's harness `:8000` and `maku-browser-gate` `/shots` over `atenet-router` under its own SPIFFE ID (separate from human-facing `maku-broker` and `maku-run-controller`). This formally supersedes `ADR-0044`'s strict push-only rule in favor of SPIFFE-allowlisted `atenet-router` ingress with zero `room-broker` credentials in sandboxes (recorded in ADR-0065).
4. **Two static Atespaces (`maku-public`, `maku-internal`) + configurable `WorkerPool` selectors per data class.** `dataClass: public` maps to `maku-public`; `dataClass: internal` maps to `maku-internal`. Substrate enforces hard OpenFGA, `Tag`, and snapshot-prefix isolation between public and private repositories. Operators configure `workerSelector` per data class, with `microvm` recommended and enforceable (`requireMicroVMForInternal`) for private code and `gvisor` or `microvm` for public code.
5. **Bounded generic harness `ActorTemplate`s with Golden Snapshots + one-shot HTTP `/maku/start` bootstrap.** `maku-run-controller` reconciles generic templates keyed by `(atespace, harness, size, browser, services, imageDigest)` (~4–12 templates per Atespace, zero Substrate Preview gates). Golden snapshots warm the idle harness binary (~3 s start). On `AgentRun` creation, `maku-run-controller` resumes the Actor and POSTs the per-run bootstrap JSON (`task`, `rules`, `RUN_ID`, `ROLE`, `REPOSITORY`, `BRANCH`, `AGENT_LOOP`, `AGENT_LESSONS`, `SAFE_OUTPUTS`, `TRACEPARENT`, etc.) once to `/maku/start` over `atenet-router` mTLS (subsequent calls return `409 Conflict`). Optional per-repo GA OCI `image` volume seeds remain an additive Phase-2 enhancement.
6. **`MEMORY` for idle generic harness golden starts; `VOLUMES` for all runtime suspends and cross-run `Tag`s.** Idle golden snapshots are small (~200–400 MiB) for ~3 s starts; all live approval suspends, PR revision `Tag`s, and Room Fork `Tag`s use `SNAPSHOT_FIDELITY_VOLUMES` (`/workspace`: git repo, build caches, `.toolchain`, harness session DB) so durable checkpoints stay small, survive Substrate `SandboxConfig` CVE upgrades, never hit `#1657` CPU-feature drift across nodes, and never freeze parent sockets or env.
7. **Embedded mTLS gRPC `CredentialProvider` inside `maku-factory` (served on all replicas).** `maku-factory` exposes `substrate.credprovider.v1.CredentialProvider` on a dedicated mTLS listener (`:8083`, authenticating `atenet-egress`'s SPIFFE cert), reusing `internal/factory/minter`, `config.Live`, and the `AgentRun`/`Task` caches. It validates `actor_spiffe_id` against the live `AgentRun` and Atespace, and serves both `ate-secret://maku-github/<runID>/bearer` (for `api.github.com`) and `ate-secret://maku-github/<runID>/git-basic` (base64 `x-access-token:<tok>` for `github.com` git smart HTTP). Per-run `<run>-git` Secrets, Secret VAP, and `RunTokens` Secret-apply loops are deleted at cutover.
8. **Keep `maku-gateway` (`agentgateway`) behind `atenet-egress`, authenticating runs via `ate-idp-server` `ActorJwt`s.** `maku-gateway`'s `public` and `internal` listeners verify `ate-idp-server` JWKS (`https://idp.<ate-ns>.svc`) and match `sub` against `^actor/maku-public/run-[a-z2-7]{8}$` and `^actor/maku-internal/run-[a-z2-7]{8}$` (keeping K8s SA JWKS on the `clients` listener for `maku-broker`). Each Actor's `EgressPolicy` injects: (a) `ActorJwt` to `maku-gateway` with the run's exact allowed alias audiences (`model`, optional `judge`, optional `light`, 1–3 entries), (b) `ActorJwt` with `["room-tools"]` to `maku-broker:8090` (verified offline via `ate-idp-server` JWKS), and (c) `ActorJwt` to `cluster-tools` when enabled. `internal/factory/meter` matches `ar_agent`/`x_ar_agent` against `actor/maku-(public|internal)/run-([a-z2-7]{8})`.
9. **Narrow MITM (`HttpsRule`) only on credential-injected endpoints; `TlsPassthroughRule` on package registries and external hosts.** Only `github.com`, `api.github.com`, `maku-gateway`, `maku-broker:8090`, and `cluster-tools` use `https` MITM (requiring Substrate's `trust-bundle.pem` on the harness's `git`, `gh`, LLM, and MCP clients). Package registries (`pypi`, `npm`, `golang`, `crates`, `maven`, `node`) and install hosts use `tls_passthrough` + DNS relay (`NXDOMAIN`), avoiding CA friction in customer toolchains.
10. **Controller-driven two-phase `UpdateEgressPolicy` + fail-closed sentinel probe for toolchain install.** On checks-enabled runs, `maku-run-controller` includes install hosts + sentinel `install-check.maku.invalid` in the initial `EgressPolicy`. After `agent_run.py` completes clone + `agent-checks --install`, it pauses in `install_done`; `maku-run-controller` strips install hosts and the sentinel via `UpdateEgressPolicy`, and `agent_run.py` verifies the sentinel fails closed (`NXDOMAIN`/refused within 20 s) before starting the LLM conversation.
11. **Dedicated 2-replica leader-elected `maku-bridge` Deployment authenticating to `maku-broker:8443` with allow-listed bridge SA (`aud: room-broker-bridge`) + explicit `runID`.** `maku-bridge` holds zero Substrate create/delete rights and zero GitHub keys; `maku-broker:8443` verifies the bridge SA token, live `AgentRun` state, and room lease fencing. On leader failover, the new leader resumes every live run from `POST /v1/bridge/hello`'s stored cursor.
12. **Keep `maku-skillspector` as an ephemeral zero-network K8s Job; run `maku-browser` & loopback `postgres`/`redis` inside multi-container `ActorTemplate`s.** `maku-factory` stays 100% free of Substrate gRPC (`ateapi`); `maku-browser` (`maku-browser-gate` on `:8086`) and loopback services run as sibling containers sharing localhost inside the Actor, with external `maku-bridge` reading `/shots` over `atenet-router` `CONNECT`.
13. **External Substrate prerequisite (upstream `charts/substrate` or GKE Substrate) + Maku preflight; `task demo` uses Substrate on `kind` + RustFS.** `charts/maku` does not vendor Substrate's DaemonSet/CRDs; it configures Substrate endpoints, CA bundles, Atespaces, and `WorkerPool` selectors, and `maku preflight` validates end-to-end Substrate + `CredentialProvider` + `ate-idp-server` readiness. `task demo` provisions Substrate on `kind` + RustFS.
14. **Controller-enforced hard deadlines, `maxConcurrentActors`, and orphan-Actor GC; `SIGTERM` checkpoint + `CRASHED → ReasonDisrupted`.** `maku-run-controller` enforces `spec.budget.maxMinutes` (deleting `EgressPolicy` immediately, then `DeleteActor`), caps active Actors per Atespace (`maxConcurrentActors`, requeuing cleanly on `RESOURCE_EXHAUSTED`), and sweeps orphaned Actors. On worker drain, `agent_run.py` runs its 15 s `SIGTERM` `disrupted()` checkpoint-push; on crash, `maku-run-controller` marks `AgentRun` `Failed / Disrupted` so `maku-factory` resumes automatically from branch + room log (or last `Tag`).
15. **Active-Task `Tag` retention (max 1 latest implementer `Tag` per active `Task`, deleted on `Task` terminal / `Room` seal, `tagTTL` default 7 d, orphan-Tag sweep) + explicit S3 posture warning (`substrate_s3_shared_snapshot_role`).** Bounds snapshot storage while enabling hot PR revisions and Room Forking; surfaces honest S3 posture until upstream closes per-actor S3 tokens and `#3998` envelope encryption.
16. **Phased, independently mergeable slices on `main`, live-proven, ending with hard deletion of legacy Pod runtime code.** Four phased implementation plans ship behind a temporary `runtime.mode: pod | substrate` switch during Phases 1–3; Phase 4 proves Substrate live and deletes all legacy Pod, Cilium CNP, NetworkPolicy, `egress-proxy`, per-run `<run>-git` Secret, and in-pod bridge paths so Agent Substrate is Maku's unique sandboxing system.

## Design

### System architecture

```mermaid
flowchart LR
  subgraph Control["agent-system (Maku Control Plane)"]
    factory["maku-factory<br/>triage · workflows · merge gate<br/>+ mTLS gRPC CredentialProvider :8083"]
    broker["maku-broker<br/>Postgres 3-role RLS log<br/>:8443 bridge · :8090 MCP · :8080 UI"]
    runctl["maku-run-controller<br/>AgentRun → Actor, EgressPolicy,<br/>Tags, deadlines, GC"]
    bridge["maku-bridge (2-replica leader)<br/>harness :8000 & browser :8086 /shots"]
    agw["maku-gateway (agentgateway)<br/>ate-idp-server JWKS · USD budgets"]
  end

  subgraph Substrate["ate-system + Dedicated WorkerPools (Agent Substrate)"]
    ateapi["ate-api-server (OpenFGA)<br/>ate-idp-server (OIDC JWKS)"]
    router["atenet-router (mTLS ingress)"]
    egress["atenet-egress + DNS relay<br/>narrow MITM + tls_passthrough"]
    actor["Actor (maku-public / maku-internal)<br/>gVisor or Kata/CHV microVM<br/>harness (+ opt-in browser / pg / redis)<br/>ZERO credentials on disk"]
  end

  factory -->|"AgentRun CRD"| runctl
  runctl -->|"gRPC (Actor/Template/Egress/Tag)"| ateapi
  runctl -->|"POST /maku/start (mTLS)"| router
  bridge -->|"poll/steer :8000 & /shots :8086"| router
  router --> actor
  bridge -->|"batches + SSE :8443<br/>(aud: room-broker-bridge)"| broker
  actor -->|"atunnel"| egress
  egress -->|"FetchSecret(uri, actor_spiffe_id)"| factory
  egress -->|"ActorJwt (allowed aliases)"| agw
  egress -->|"ActorJwt (room-tools)"| broker
  egress -->|"GitHub Basic/Bearer (MITM)"| gh["GitHub"]
  egress -->|"tls_passthrough"| pkg["Package registries"]
```

### One run's lifecycle

```mermaid
sequenceDiagram
  participant F as maku-factory
  participant RC as maku-run-controller
  participant S as ate-api-server
  participant R as atenet-router
  participant A as Substrate Actor (harness)
  participant E as atenet-egress
  participant B as maku-bridge (external)
  participant K as maku-broker

  F->>RC: Create AgentRun (run-xxxxxxxx, spec + optional sourceTag)
  RC->>S: CreateActor(atespace, name=run-xxxxxxxx, template, sourceTag)
  RC->>S: CreateEgressPolicy(allow github/gateway/broker + install hosts + sentinel)
  RC->>S: ResumeActor(run-xxxxxxxx) (~3 s from golden or VOLUMES Tag)
  RC->>R: POST /maku/start (task, rules, runID, role, branch, loop, lessons)
  R->>A: Deliver bootstrap JSON (one-shot)
  B->>K: POST /v1/bridge/hello (aud: room-broker-bridge, runID)
  K-->>B: 200 resume (cursor, lease)
  A->>E: git clone + agent-checks --install (placeholder auth -> GitHub Basic injected)
  A-->>RC: GET /maku/status -> phase=install_done
  RC->>S: UpdateEgressPolicy(drop install hosts + sentinel)
  A->>E: DNS probe install-check.maku.invalid -> NXDOMAIN (fail-closed)
  A->>E: LLM calls (placeholder -> ActorJwt injected) -> maku-gateway -> provider
  B->>R: Poll :8000 events / :8086 /shots; forward steer/approvals
  B->>K: POST /v1/bridge/events (batches)
  Note over A,K: If attended room idle on approval -> broker sets operating-mode=Suspended
  RC->>S: SuspendActor(VOLUMES) -> frees worker; resumes on approval decision
  A-->>RC: phase=finished (exitCode=0)
  B->>R: final-read flush -> K
  opt Implementer run eligible for revision / fork Tag
    RC->>S: SuspendActor(VOLUMES) + CreateTag -> status.snapshotTag
  end
  RC->>S: DeleteEgressPolicy + DeleteActor
  RC-->>F: AgentRun status.phase=Succeeded
```

### 1. `AgentRun` CRD contract (`api/v1alpha1/agentrun_types.go`)

Minimal additive fields on the existing `AgentRun` CRD (all immutable once set on `spec`):

```go
// AgentRunSpec additions:
SourceTag string `json:"sourceTag,omitempty"` // optional Substrate Tag name in this run's Atespace (same dataClass only)

// AgentRunStatus additions:
ActorUID     string `json:"actorUID,omitempty"`     // Substrate Actor.metadata.uid for audit & orphan matching
Atespace     string `json:"atespace,omitempty"`     // maku-public | maku-internal
SandboxClass string `json:"sandboxClass,omitempty"` // gvisor | microvm (resolved from pool/status)
SnapshotTag  string `json:"snapshotTag,omitempty"`  // VOLUMES Tag name captured before Actor deletion (implementer/forkable runs)
```

CEL validation rules on `AgentRunSpec`:
- `sourceTag`: immutable, DNS-1123 label (`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`), max 63 chars.
- `Task.status` adds `latestSnapshotTag {tag, atespace, runID, createdAt}` so `maku-factory` can pass `spec.sourceTag` on revision implementer runs and delete stale tags when a newer implementer run succeeds or when the `Task` becomes terminal.

### 2. Substrate Atespaces, `WorkerPool`s, and OpenFGA RBAC

Two static Atespaces provisioned by the operator (validated by `maku preflight`):
- `maku-public` (for `dataClass: public`)
- `maku-internal` (for `dataClass: internal`)

Least-privilege OpenFGA grants:
- `maku-run-controller` SPIFFE / ServiceAccount identity: Atespace editor (`Create/Update/Delete` on `ActorTemplate`, `Actor`, `EgressPolicy`, `Tag`; `Resume/Suspend` on `Actor`) scoped **only** to `maku-public` and `maku-internal` (never global `owner`).
- `maku-bridge` SPIFFE identity: **zero** `ate-api-server` OpenFGA permissions; admitted **only** in `atenet-router`'s `--ingress-allowed-spiffe-ids` allowlist.
- `maku-run-controller` SPIFFE identity: also in `atenet-router`'s `--ingress-allowed-spiffe-ids` allowlist (strictly for `/maku/start` and `/maku/status`).
- `maku-broker` and `maku-factory`: **zero** `ate-api-server` OpenFGA permissions and **zero** `atenet-router` ingress access.

`maku-run-controller` configuration maps each data class to a `workerSelector`:
```yaml
substrate:
  apiEndpoint: dns:///api.ate-system.svc:443
  routerURL: https://atenet-router.ate-system.svc:8444
  idpIssuer: https://idp.ate-system.svc
  caFile: /etc/substrate-ca/ca.crt
  clientCertFile: /run/substrate-podidentity/credential-bundle.pem
  storageBackend: gcs # gcs | s3 | rustfs (drives S3 posture warning)
  atespaces:
    public:
      name: maku-public
      workerSelector: {maku.ogenki.io/pool: public-gvisor}
      maxConcurrentActors: 20
    internal:
      name: maku-internal
      workerSelector: {maku.ogenki.io/pool: internal-microvm}
      requireMicroVM: true
      maxConcurrentActors: 10
  tagTTL: 168h # 7 days hard cap
```

### 3. `CredentialProvider` inside `maku-factory` (`internal/factory/credprovider`)

`maku-factory` runs an mTLS gRPC server on `:8083` on **all replicas** (not leader-only, using the replica's live `config.Live` and cached `AgentRun`/`Task` informers), implementing `substrate.credprovider.v1.CredentialProvider`:

- **Client authentication:** mTLS client certificate verified against the configured Substrate CA, requiring the peer SAN URI to match the configured `atenet-egress` SPIFFE ID (`spiffe://<trustDomain>/ns/<ateNs>/sa/atenet-egress`).
- **URI format:** `ate-secret://maku-github/<runID>/<format>` where `<format>` is `bearer` (raw GitHub App installation token for `api.github.com`) or `git-basic` (`base64("x-access-token:" + token)` for `github.com` git smart HTTP).
- **Authorization checks on every `FetchSecret` call:**
  1. Parse `actor_spiffe_id` (`spiffe://substrate-actor.local/ateom-for-actor/<atespace>/<actorName>`); extract `<atespace>` and `<runID>` from `<actorName> == <namePrefix><runID>`.
  2. Verify `<runID>` from `actor_spiffe_id` **exactly equals** `<runID>` in `uri` (an actor can never request another run's token).
  3. Look up the live `AgentRun` in `runs` namespace: must exist, be non-terminal, not revoked (`AnnRevoked == ""`), and match `<atespace>` to `spec.dataClass` (`public` → `maku-public`, `internal` → `maku-internal`).
  4. Verify `bound()` (identical to existing `minter/runs.go:308-334`: valid live `Task` or held API reservation, matching `repository` and `role`, refusing `publisher`).
  5. If `<format> == "bearer"` and `AnnForgeAPI == "deny"` (H4 enforce), return `PermissionDenied`.
  6. Mint (or return in-memory cached token valid for `> 10m`) via `Minter.Mint(ctx, repo, role, enforced)` using `TableHR12`.
- **Revocation:** On terminal/deleted/revoked `AgentRun` (observed via informer event + periodic sweep), `credprovider` evicts the cached token and calls `Minter.Revoke(ctx, token)`.

### 4. `maku-gateway`, `maku-broker:8090`, and `meter` Identity

- **Subject format:** Substrate `ActorJwt` sets `sub = "actor/<atespace>/<namePrefix><runID>"`.
  - `runwatch.Kind` gains `SubjectMode` (`substrate` vs transitional `serviceaccount`) and `Atespaces{Public, Internal}` so `Kind.RunSubject()` compiles `^actor/(?:<public>|<internal>)/<namePrefix>([a-z2-7]{8})$`.
- **`charts/maku-gateway`:**
  - Supports a separate `runIdentity` block (or `identity` + `clientsIdentity`) so `public` and `internal` listeners verify `ate-idp-server` JWKS (`https://idp.ate-system.svc` over TLS with Substrate CA mounted into `agentgateway`), while the `clients` listener continues verifying K8s SA tokens for `maku-broker`.
  - `public` listener CEL: `jwt.sub.matches("^actor/<publicAtespace>/<namePrefix>[a-z2-7]{8}$")` and `jwt.aud.exists(a, a.startsWith("<prefix>.public."))`.
  - `internal` listener CEL: `jwt.sub.matches("^actor/<internalAtespace>/<namePrefix>[a-z2-7]{8}$")` and `jwt.aud.exists(a, a.startsWith("<prefix>.internal."))`.
  - Existing per-alias `HTTPRoute` policies (`"<prefix>.<class>.<alias>" in jwt.aud`) and `ar_agent` / `x_ar_agent` telemetry remain **unchanged** — `internal/factory/meter` extracts `runID` via the updated `Kind.RunSubject()`.
- **`maku-broker:8090` (`internal/mcp`):**
  - Uses existing offline JWKS `Verifier` (`internal/authn/jwt.go`, already supporting `ES256`/`RS256` and exact single-audience check) pointed at `ate-idp-server` with audience `"room-tools"` and `SubPattern: ^actor/(?:maku-public|maku-internal)/run-([a-z2-7]{8})$`.
  - Verifies `sub` starts with `actor/` (explicitly rejecting `worker-for-actor/` per `docs/guides/actor-jwts.md`), checks `s.Runs.Live(runID)`, and derives `role`, `SafeOutputs`, `ForgeAPIDenied`, and `SkillsCommit` solely from the watched `AgentRun`.

### 5. Per-Actor `EgressPolicy` & Two-Phase Install Close

Each Actor gets a singleton `EgressPolicy` (`default`) generated by `maku-run-controller`:

| Destination | Rule Type | Credential Effect | Condition |
|---|---|---|---|
| `maku-gateway` (`:8080` public / `:8081` internal) | `https` (MITM) | `Authorization: Bearer <ActorJwt(aud=[<prefix>.<class>.<model>, ...judge, ...light])>` | Always |
| `maku-broker:8090` (room MCP tools) | `https` (MITM) | `Authorization: Bearer <ActorJwt(aud=["room-tools"])>` | When `spec.roomRef != ""` |
| `cluster-tools` gateway | `https` (MITM) | `Authorization: Bearer <ActorJwt(aud=["<prefix>.<role>.<class>"])>` | When `ClusterToolsFor(r)` |
| `github.com:443` | `https` (MITM) | `Authorization: Basic <ate-secret://maku-github/<runID>/git-basic>` | Always |
| `api.github.com:443` | `https` (MITM) | `Authorization: Bearer <ate-secret://maku-github/<runID>/bearer>` | Unless `AnnForgeAPI == "deny"` |
| OTLP collector | `http` or `https` | None | When tracing enabled |
| Package registries (`spec.egress.profiles`, e.g., PyPI, npm, Go proxy, crates, Maven, Node) | `tls_passthrough` | None (DNS relay + SNI only) | `dataClass == "public"` only |
| Install hosts (`objects.githubusercontent.com`, `mise-java.jdx.dev`, etc.) + `install-check.maku.invalid` | `tls_passthrough` | None | **Phase 1 only** (checks-enabled runs); removed via `UpdateEgressPolicy` before LLM start |

- **Two-phase install close:** When `spec.loop.checks` is true (and the run is not resuming a pre-installed `sourceTag` or OCI seed), `maku-run-controller` creates the initial `EgressPolicy` with install hosts + `install-check.maku.invalid`. After `agent-checks --install` finishes, `agent_run.py` exposes `phase: "install_done"` on its local control endpoint (`:8084`). `maku-run-controller` polls `/maku/status`, calls `UpdateEgressPolicy` without install hosts or the sentinel, and POSTs `/maku/begin-agent`. Before launching the LLM conversation, `agent_run.py` probes `install-check.maku.invalid` (retrying up to 20 s to clear Substrate's 5–10 s DNS/egress cache TTL) and **fails closed** (`EgressInstallOpen`, exit 1) if the sentinel still resolves or connects.

### 6. `ActorTemplate` Catalog & Harness Bootstrap (`/maku/start`)

`maku-run-controller` maintains deterministic, immutable `ActorTemplate`s per Atespace keyed by a short SHA-256 hash of `(harness, size, browser, sorted(services), harnessImageDigest, browserImageDigest, serviceImageDigests, ociSeedDigest)`:

- **Containers (up to 4):**
  1. `harness`: `maku-harness` or `maku-opencode` (digest-pinned, UID `10001`, `drop: ALL`, wakeup probe `GET :8084/maku/readyz`).
  2. `browser` (opt-in when `screenshots.enabled`): `maku-browser` running Playwright MCP + `maku-browser-gate` on loopback (`:8086`), no secrets.
  3. `postgres` / `redis` (opt-in per `spec.services`): pinned images on loopback (`:5432` / `:6379`).
- **Volumes:**
  - `workspace` (`durableDir`, mounted at `/workspace`) — holds git clone, `.toolchain`, `.opencode/` or OpenHands store.
  - `egress-trust` (`systemInfo` `trustBundle`: `egress-mitm.ate.dev` + `system-roots.ate.dev`, mounted at `/run/ate/egress-trust-bundle/trust-bundle.pem`).
  - Optional `seed` (`image` read-only OCI volume, Phase-2 follow-up).
- **Golden snapshot:** `snapshot_config: {preferred_fidelity: MEMORY, golden_snapshot_config: {mode: ENABLED}}`. The idle container boots the lightweight `/maku/start` supervisor (plus pre-imported Python runtime / pre-started idle server) and answers `200` on `:8084/maku/readyz`, so Substrate captures a small ~200–400 MiB golden snapshot.
- **One-shot `/maku/start` contract (on loopback `:8084`, reached via `atenet-router` `CONNECT`):**
  - `POST /maku/start` accepts bounded JSON (`max 512 KiB`) carrying `runID`, `role`, `repository`, `baseRef`, `branch`, `model`, `effort`, `dataClass`, `conversationID`, `roomID`, `taskID`, `taskURL`, `task` (`task.md`), `rules` (`rules.md`), `loop`, `safeOutputs`, `forgeRead`, `lessons`, `skillsCheckout`, `prDraft`, `routine`, `maxMicroUSD`/`maxTokens`, `traceparent`, `resumedFromTag`, `waitInstallClose`, and gateway/MCP URLs (never any real credential — placeholders only!).
  - **Idempotent on identical `runID`**, returns `409 Conflict` if already started with a different `runID`.
  - Writes `/tmp/maku-bootstrap/task.md` & `rules.md`, configures `GIT_SSL_CAINFO`, `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `NODE_EXTRA_CA_CERTS` (merging any corporate CA if present in image), sets placeholder headers (`Authorization: Basic <placeholder>` for `git` via `http.extraHeader` / credential helper, `GH_TOKEN=maku-egress-injected`, `LLM_API_KEY=maku-egress-injected`, `MCP_TOKEN=maku-egress-injected`), and starts the existing `agent_run.py` flow!
  - `GET /maku/status` returns `{phase: "idle"|"booting"|"installing"|"install_done"|"running"|"finished"|"failed", exitCode, endReason, opencodeSessionID, opencodePassword}` (note: `opencodePassword` is ephemeral per actor and shared only with external `maku-bridge` over mTLS `atenet-router`, replacing the old shared `/workspace` read-only volume mount!).
  - `POST /maku/stop` triggers the existing `SIGTERM` `disrupted()` checkpoint-push cleanly before `DeleteActor`.

### 7. External `maku-bridge` Deployment & `:8443` Auth

- **Deployment:** 2 replicas in `agent-system`, controller-runtime leader election (`Lease: maku-bridge`), watching `AgentRun`s in `runs.namespace`. Zero `ate-api-server` permissions, zero GitHub keys, `automountServiceAccountToken` projected strictly for `aud: room-broker-bridge` (600 s TTL) + Substrate `PodCertificateRequest` for `atenet-router` mTLS.
- **Per-run worker:** For every live `AgentRun` with `spec.roomRef != ""` and `status.actorUID != ""`, `maku-bridge` spawns one bounded goroutine (`errgroup` / semaphore capped at `maxRuns`) that:
  1. Dials `maku-broker:8443` `POST /v1/bridge/hello` with `Authorization: Bearer <bridge-sa-token>` and `X-Maku-Run-ID: <runID>` (new auth path in `internal/authn` + `internal/bridgeapi`: accepts dedicated `bridgePrincipals` allowlist with `aud: room-broker-bridge` and binds `p.RunID = header` after `ValidID` + `s.Watch.Live(runID)` check!).
  2. Connects its `HarnessAPI` (OpenHands or OpenCode) and `Shots` client (`maku-browser-gate :8086`) through an `httpx`-wrapped `atenet-router` mTLS `CONNECT` dialer carrying `ate-target-actor: <atespace>/<claimName>`.
  3. Runs the **exact existing** `bridge.Bridge` event-mapping, confirmation-policy, steering SSE, and screenshot-relay loops — zero changes to the room event envelope (`internal/envelope`) or room UI (`web/`)!
  4. On `AgentRun` entering `Suspended` (operating mode), cleanly pauses polling without dropping the room lease until resume; on `phase=finished|failed` in `/maku/status`, executes `final-read` flush and exits the goroutine.

### 8. Deadlines, Quotas, Suspend/Resume, `Tag`s, and Cleanup

- **Hard deadlines & revocation:** `maku-run-controller` checks `spec.budget.maxMinutes` (adjusted by `RemainingSeconds` on resume) and `agents.ogenki.io/revoked`. On expiry or revocation: (1) `DeleteActorEgressPolicy` immediately (severs all external/model traffic within cache TTL), (2) best-effort `POST /maku/stop` (for graceful checkpoint on deadline, skipped on `revoked=manual`), (3) `DeleteActor`, (4) write terminal `AgentRun.status`.
- **Concurrency safety net:** `maku-run-controller` enforces `maxConcurrentActors` per Atespace (counting non-terminal, non-suspended `AgentRun`s); exceeding it or receiving Substrate `RESOURCE_EXHAUSTED` sets `Pending / PoolCapacity` and requeues after 15 s.
- **Approval suspend/resume:** Existing `internal/suspend` continues patching `agents.ogenki.io/operating-mode: Suspended|Running` on `AgentRun`. `maku-run-controller` translates `Suspended` → `SuspendActor(SNAPSHOT_FIDELITY_VOLUMES, mode=SYNC)` and `Running` → `ResumeActor` + `/maku/start` (`resumed: true`, reattaching OpenHands/OpenCode session from `/workspace`).
- **Cross-run `Tag`s & GC:**
  - When an implementer `AgentRun` completes cleanly (or when a user forks an active Room), `maku-run-controller` calls `SuspendActor(VOLUMES)` + `CreateTag(name=tag-<runID>)`, writes `AgentRun.status.snapshotTag`, and then calls `DeleteActor`.
  - `maku-factory` records the latest implementer `Tag` on `Task.status.latestSnapshotTag` (replacing and deleting any prior `Tag` on that Task), passes `spec.sourceTag` to revision implementer runs, and requests `Tag` deletion when the `Task` enters a terminal phase (and `maku-broker` / `roomctrl` when a Room seals).
  - `maku-run-controller` runs a periodic sweep (every 10 min) deleting: (a) orphaned Actors in `maku-public`/`maku-internal` with no live `AgentRun`, and (b) orphaned or expired `Tag`s older than `tagTTL` (default 7 d) or belonging to terminal/absent Tasks.
- **Crash / eviction recovery:** If Substrate reports `ACTOR_STATE_CRASHED` (and `agent_run.py` did not record `finished`), `maku-run-controller` deletes the Actor and sets `AgentRun.status.phase = Failed, reason = Disrupted`, triggering `maku-factory`'s existing disruption retry from branch + room log (or `sourceTag`).

## Security

Threat-model delta against [Security](../../../website/content/docs/concepts/security.md):

| Threat | Before (Pod runtime) | After (Agent Substrate) | Residual / New Control |
|---|---|---|---|
| **T-New-1: Secret exfiltration from sandbox** | Short-lived GitHub App token, model JWTs, `room-tools` JWT, and `cluster-tools` JWT mounted inside `harness` container | **Eliminated:** zero credentials inside the sandbox; `atenet-egress` injects GitHub tokens (via `maku-factory` `CredentialProvider`) and `ActorJwt`s outside the sandbox | Placeholder headers only; `maku-factory` binds `actor_spiffe_id` to `uri` and live `AgentRun` |
| **T-New-2: DNS tunneling & CNI egress drift** | `kubernetes` mode (`egress-proxy`) left DNS open; `cilium` mode left install hosts open all run | **Eliminated:** Substrate DNS relay answers `NXDOMAIN` for unlisted hosts on every CNI; `UpdateEgressPolicy` closes install hosts before LLM start | 5–10 s cache TTL verified by fail-closed sentinel probe |
| **T-New-3: Escape from sandbox** | gVisor Sentry escape hits single-run `restricted` Pod | **`microvm` pools:** KVM + Cloud Hypervisor hardware VM isolation (stronger than gVisor). **`gvisor` pools:** escape reaches shared `ateworker` (`UID 0`, `SYS_ADMIN`/`NET_ADMIN`) | Recommend/enforce `microvm` for `dataClass: internal`; taint dedicated worker nodes; track `substrate#2750` (worker seccomp) |
| **T12: Broker / bridge compromise & `C4` relaxation** | Push-only (`C4`); broker cannot dial into pods | `maku-bridge` and `maku-run-controller` dial Actors via `atenet-router` mTLS; human-facing `maku-broker` stays **excluded** from `atenet-router`'s allowlist | Compromised `maku-bridge` can talk to live harnesses and post bridge batches for live runs only (cannot create runs, approve, read GitHub keys, or rewrite Postgres RLS log) |
| **T-New-4: Snapshot storage multi-tenancy** | No workspace snapshots (ephemeral `emptyDir`) | GCS uses per-actor scoped transfer tokens; S3 uses `atelet`'s shared pod role until upstream adds S3 scoping & `#3998` envelope encryption | Active-Task `Tag` retention cap (`tagTTL` 7 d), separate `maku-public`/`maku-internal` Atespaces, explicit `substrate_s3_shared_snapshot_role` install-posture warning on S3 |
| **T-New-5: Forged `/maku/start` or replay** | Immutable K8s ConfigMap + env at pod creation | One-shot `/maku/start` over mTLS `atenet-router` (only `maku-run-controller` SPIFFE ID allowed to call `/maku/start`; refuses second `runID` with `409`) | Network path unreachable from outside `atenet-router` |

## Metrics & Observability

Created in Go with existing prefixes (`rooms_*` / `agent_factory_*`), served under `maku_*` via `metrics.MakuName`; all labels are closed sets:

| Metric | Owner | Type | Labels |
|---|---|---|---|
| `agent_factory_cred_provider_requests_total` | `maku-factory` | counter | `format` (`bearer`, `git_basic`), `role`, `result` (`ok`, `denied`, `not_live`, `scope_mismatch`, `error`) |
| `rooms_substrate_actor_ops_total` | `maku-run-controller` | counter | `atespace_class` (`public`, `internal`), `op` (`create`, `resume`, `suspend`, `delete`, `egress_update`, `tag_create`, `tag_delete`), `result` (`ok`, `exhausted`, `error`) |
| `rooms_substrate_actor_start_seconds` | `maku-run-controller` | histogram | `atespace_class`, `source` (`golden`, `tag`, `cold`) |
| `rooms_substrate_active_actors` | `maku-run-controller` | gauge | `atespace_class`, `sandbox_class` (`gvisor`, `microvm`) |
| `rooms_substrate_active_tags` | `maku-run-controller` | gauge | `atespace_class` |
| `rooms_bridge_active_runs` | `maku-bridge` | gauge | — |

Substrate's own OTLP Weaver metrics (`ate-api-server`, `atelet`, `atenet-router`, `atenet-egress`) feed the existing VictoriaMetrics/Grafana dashboards alongside Maku's.

## Failure Modes

| Failure | Behaviour |
|---|---|
| `ate-api-server` unreachable | `maku-run-controller` preflight flips unhealthy; new runs wait (`Pending / PreflightPending`); live runs keep executing on workers |
| `WorkerPool` full (`RESOURCE_EXHAUSTED`) | `maku-run-controller` sets `Pending / PoolCapacity` and requeues after 15 s (no run failure) |
| `maku-factory` replica restarts during `FetchSecret` | HA 2-replica `maku-factory` serves `FetchSecret` on every replica; `atenet-egress` retries against the other replica; new replica rebuilds cache on demand |
| `maku-bridge` leader restarts mid-run | Standby replica acquires Lease, lists live `AgentRun`s, calls `hello`, receives stored cursor, reconnects over `atenet-router`, and resumes without event loss |
| Worker node drain / crash (`ACTOR_STATE_CRASHED`) | `SIGTERM` triggers `agent_run.py` `disrupted()` checkpoint-push; controller deletes crashed Actor and writes `Failed / Disrupted`; `maku-factory` resumes on a fresh Actor |
| Install sentinel still reachable after `UpdateEgressPolicy` | `agent_run.py` exits `1` (`EgressInstallOpen`) before launching the LLM conversation |
| Orphaned Actor or `Tag` after controller crash | 10-minute GC sweep in `maku-run-controller` deletes any Actor with no live `AgentRun` and any `Tag` past `tagTTL` or belonging to a terminal/absent Task |

## Phases

Delivered in **four independently mergeable phases** (one superpowers plan per phase). During Phases 1–3, a temporary `runtime.mode: pod | substrate` switch keeps the reference cluster live on pods while each Substrate seam is merged and verified; Phase 4 cuts over, proves Substrate live, and deletes the legacy Pod runtime completely.

| Phase | Plan | Scope | Exit Proof |
|---|---|---|---|
| **Phase 1: Identity & Credentials** | [`2026-12-20-substrate-phase1-identity-and-credentials-plan.md`](../plans/2026-12-20-substrate-phase1-identity-and-credentials-plan.md) | `internal/factory/credprovider` (mTLS gRPC `CredentialProvider` on `maku-factory:8083`), `runwatch.Kind` Substrate subject mode, `charts/maku-gateway` `ate-idp-server` JWKS & `actor/maku-*` CEL, `maku-broker:8090` offline `ate-idp-server` JWKS, `internal/factory/meter` subject matching | Unit + mTLS gRPC tests + `maku-gateway` Helm render tests; zero behaviour change under `pod` mode |
| **Phase 2: Harness & External Bridge** | [`2026-12-20-substrate-phase2-harness-and-external-bridge-plan.md`](../plans/2026-12-20-substrate-phase2-harness-and-external-bridge-plan.md) | One-shot `/maku/start`, `/maku/status`, `/maku/stop`, MITM CA bundle merge, placeholder creds, and sentinel probe in `maku-harness` & `maku-opencode`; external 2-replica leader-elected `maku-bridge` over `atenet-router` `CONNECT`; `maku-broker:8443` `room-broker-bridge` auth | Python harness tests + Go bridge/router/broker tests (`-race`) |
| **Phase 3: Substrate Run Controller** | [`2026-12-20-substrate-phase3-run-controller-plan.md`](../plans/2026-12-20-substrate-phase3-run-controller-plan.md) | `AgentRun` CRD additions (`sourceTag`, `actorUID`, `atespace`, `sandboxClass`, `snapshotTag`), `internal/substrate` gRPC client & fakes, Substrate reconciler in `internal/runctl` (`ActorTemplate` catalog, `Actor` + `EgressPolicy`, two-phase install close, multi-container `maku-browser` + Postgres/Redis, deadlines, `maxConcurrentActors`, orphan GC, `CRASHED → Disrupted`), metrics | Envtest + fake `ateapi` full lifecycle & failure-mode suite |
| **Phase 4: Suspend, Tags, Preflight & Cutover** | [`2026-12-20-substrate-phase4-suspend-tags-and-cutover-plan.md`](../plans/2026-12-20-substrate-phase4-suspend-tags-and-cutover-plan.md) | `VOLUMES` approval suspend/resume, active-Task `Tag` handoff for PR revisions & Room Forking + `tagTTL`/orphan GC, `maku preflight` Substrate checks & `substrate_s3_shared_snapshot_role` warning, `task demo` on `kind` + RustFS, live E2E proof, **deletion** of legacy Pod/CNP/NetPol/egress-proxy/per-run-git-Secret code, ADR-0065 & reader docs | Live end-to-end proof + `task check` green with Substrate as the sole runtime |

## Left out

- **`kagent` adoption:** permanently dropped (see [alternatives.md](../../../website/content/docs/concepts/alternatives.md)).
- **Per-repository golden `ActorTemplate`s with `GoldenEgressPolicy`:** deferred until `GoldenEgressPolicy` leaves Substrate Preview; Phase-2 optional per-repo OCI `image` volume seeds (`Volume.image`, GA) remain separate follow-up work.
- **Sender-constrained `EgressClientCertificates` (`cnf.x5t#S256`):** deferred until that Substrate Preview gate graduates.
- **Moving `maku-skillspector` onto Substrate:** stays an ephemeral zero-network Kubernetes Job.
- **Collapsing `maku-gateway` into `atenet-egress`:** stays a clean two-hop separation (`atenet-egress` → `maku-gateway`).
- **Mid-run transparent worker-drain migration:** handled via `SIGTERM` checkpoint-push + `Disrupted` retry.

## Reader pages

Updated in Phase 4 alongside cutover:
- New **ADR-0065** (`website/content/docs/decisions/0065-agent-substrate-runtime.md`, superseding `ADR-0041`, `ADR-0062`, and amending `ADR-0044`'s push-only boundary)
- `website/content/docs/concepts/architecture.md`, `security.md`, `alternatives.md`
- `website/content/docs/install/_index.md`, `gateway.md`, `sandbox-nodes.md`, `integration.md`
- `website/content/docs/get-started/quickstart.md`, `pilot.md`
- `website/content/docs/reference/components.md`, `config.md`, `metrics.md`, `security-controls.md`
- `website/content/docs/operate/upgrading.md`, `failures.md`, `AGENTS.md`

## Live validation addendum (2026-12-20)

Validated live on EKS `1.37.1` with upstream Agent Substrate `v1.1.0`.

### Dual-runtime decision (amends Goal & Decision 16)

- **`runtimeMode: pod | substrate` is retained indefinitely** rather than deleting the legacy `pod` runtime in Phase 4.
- Keeping `pod` mode preserves support for clusters that cannot run Agent Substrate today — specifically EKS `<=1.36` (missing `PodCertificateRequest` / `ClusterTrustBundle`), OpenShift, and local developer laptops.

### Live EKS `1.37.1` verification timings

| Operation | Measured |
|---|---|
| Cold boot + golden snapshot capture | `7.65 s` |
| Golden-snapshot Actor creation | `0.71 s` |
| Sync `VOLUMES` suspend to S3 | `1.26 s` |
| Hot resume from S3 | `0.86 s` |

### Live operational findings

1. **`PodCertificateRequest` & `ClusterTrustBundle` require Kubernetes `1.37+`:** EKS `1.36` lacks both APIs, blocking `podcertificate-controller`. Upgrading EKS to `1.37.1` enables both in `certificates.k8s.io/v1` (GA), which Substrate `v1.1.0` prefers automatically. Legacy `1.36` nodes in a mixed-version cluster cannot mount `podCertificate` volumes (`ContainerCreating`: `credential bundle is not issued yet`) and must be cordoned/replaced.
2. **In-Actor HTTP servers must bind `0.0.0.0` under `SUBSTRATE_MODE=1`:** `wakeupProbe` and `atenet-router` dial the Actor's veth IP (`169.254.17.2`), not `127.0.0.1`; `maku-harness` (`:8084`), `openhands_driver.py`, and `opencode_driver.py` must bind `0.0.0.0`.
3. **gVisor workers require AL2023 nodes, not Bottlerocket:** `ateworker-gvisor:v1.1.0` fails `runsc create` on Bottlerocket with `ENOSPC` (`gvisor-sentry-prewarmer: no space left on device`). Pin the gVisor `WorkerPool` to AL2023 nodes and give `atelet` tolerations matching the worker node taints.
4. **Short `.svc` serving SANs and SPIFFE OpenFGA principals:** `servicedns.podcert.ate.dev/identity` issues certs with SAN `<svc>.<ns>.svc` (omitting `.cluster.local`), so clients like `agentgateway` `AgentgatewayBackend` must set `static.host` to `<svc>.<ns>.svc`. `podidentity.podcert.ate.dev/identity` authenticates to OpenFGA as `user:spiffe://cluster.local/ns/<ns>/sa/<sa>` (not `user:system:serviceaccount:...`).
