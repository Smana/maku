# Agent Substrate runtime, phase 2: harness bootstrap and external bridge: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Enable `maku-harness` and `maku-opencode` to boot idle into Substrate golden snapshots and receive per-run configuration via a one-shot `/maku/start` control endpoint with zero real credentials on disk, and run `maku-bridge` as a dedicated 2-replica leader-elected Deployment in `agent-system` communicating with sandboxes over `atenet-router` mTLS and with `maku-broker:8443` via an allowlisted `room-broker-bridge` identity.

**Architecture:** Three sequential, independently mergeable PRs:
1. **Harness Substrate bootstrap (`images/maku-harness` & `images/maku-opencode`):** When started with `SUBSTRATE_MODE=1`, PID 1 launches a lightweight loopback HTTP control server on `:8084` (`/maku/readyz`, one-shot `POST /maku/start`, `GET /maku/status`, `POST /maku/begin-agent`, `POST /maku/stop`). Substrate captures the golden `MEMORY` snapshot once `/maku/readyz` returns `200`. On run assignment, `POST /maku/start` writes `/tmp/maku-bootstrap/{task.md,rules.md}`, merges Substrate's `trust-bundle.pem` into `GIT_SSL_CAINFO`/`SSL_CERT_FILE`/`REQUESTS_CA_BUNDLE`/`NODE_EXTRA_CA_CERTS`, injects placeholder credentials (real credentials are injected outside the sandbox by `atenet-egress`), and invokes `agent_run.py` with controller-driven two-phase install close and fail-closed `install-check.maku.invalid` DNS probe.
2. **Broker `:8443` dedicated bridge auth (`internal/authn`, `internal/config`, `internal/bridgeapi`, `internal/app/broker.go`):** Adds `AudienceBridge = "room-broker-bridge"` and `bridgePrincipals` allowlist on `maku-broker:8443`. When authenticated as an allowlisted bridge principal, `bridgeAuth` reads `X-Maku-Run-ID`, validates `envelope.ValidID(runID)`, and runs the exact existing `s.Watch.Live(runID)` + room + lease checks — keeping zero `room-broker` tokens inside sandboxes while preserving legacy per-run tokens during the Phases 1–3 transition.
3. **External 2-replica leader-elected `maku-bridge` (`internal/bridge`, `internal/app/bridge_external.go`, `charts/maku`):** Adds an `atenet-router` mTLS `CONNECT` dialer (`ate-target-actor: <atespace>/<claimName>`) that feeds the **exact existing** `OpenHands`, `OpenCode`, and `Shots` adapters; adds a bounded multi-run manager (`maku-bridge serve`, leader-elected via Lease `maku-bridge`) watching live `AgentRun`s, polling `/maku/status` (fetching the ephemeral OpenCode password over mTLS instead of a shared volume), handling suspend/resume without dropping leases, triggering `final-read` on `finished`/`failed`, exporting `rooms_bridge_active_runs`, and shipping a disabled-by-default Deployment + RBAC + NetworkPolicy in `charts/maku`.

**Tech Stack:** Python 3.12+ (`pytest`, stdlib `http.server` / `threading` / `socket` — zero new Python dependencies), Go 1.27.5 (stdlib `testing`, `net/http`, `crypto/tls`, `controller-runtime v0.25.3` fake client + Lease leader election, `httptest`), OpenTelemetry Prometheus metrics (`internal/metrics`), Helm (`charts/maku`).

**Spec:** [`docs/superpowers/specs/2026-12-20-agent-substrate-runtime-design.md`](../specs/2026-12-20-agent-substrate-runtime-design.md), Phase 2 (Decisions 3, 5, 9, 10, 11, 12; Design §5, §6, §7). Consumes Phase 1's cross-plan contract (`internal/runwatch` `AtespaceFor`, `internal/config` `IssuerConfig.CAFile`).

## Global Constraints

- TDD: failing test first, then the least code that passes it. Go tests always `-race -count=1`; Python harness tests via `task harness:test` (or `pytest` in `images/maku-harness` & `images/maku-opencode`).
- stdlib `testing` only in Go; hand-written fakes; table-driven `t.Run`.
- `task check` must exit 0 before each PR (plus `task harness:test` for PR 4). Run one test suite at a time on this laptop.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`; every new `.py` file starts with `# SPDX-License-Identifier: Apache-2.0`.
- `log/slog` injected only; `ctx context.Context` first; errors wrapped with `%w`; injectable clock; no `time.Sleep` outside tests; bounded concurrency (`semaphore` capped at `MaxRuns`) with `WaitGroup`/`errgroup` ownership.
- Every `http.Client` in Go goes through `internal/httpx` (never `http.DefaultClient` or hand-rolled `&http.Client{}`); the `atenet-router` dialer wraps a transport built from `httpx` bounds.
- `maku-bridge` must never hold `ate-api-server` OpenFGA permissions, GitHub keys, or `rooms-system` credentials; `maku-broker` must never dial `atenet-router`.
- Zero changes to `internal/envelope` event schemas or `web/` UI.
- One branch and one PR per slice, in order. PR titles/descriptions and commit messages in English; Conventional Commits; **no `Co-Authored-By` trailer and no "Generated with" line**.
- Never run commands with `HOME=...` or `env -i`.

### PR slices

| PR | Branch | Tasks | Title |
|---|---|---|---|
| 4 | `feat/substrate-harness-bootstrap` | 1, 2, 3 | `feat(harness): add Substrate /maku/start bootstrap, MITM CA trust and sentinel install close` |
| 5 | `feat/broker-bridge-auth` | 4, 5 | `feat(bridgeapi): authenticate external maku-bridge with room-broker-bridge audience` |
| 6 | `feat/external-bridge` | 6, 7, 8, 9 | `feat(bridge): add external leader-elected maku-bridge over atenet-router mTLS` |

PR 4 and PR 5 are independent on `main`; PR 6 depends on PR 5 (and consumes PR 4's `/maku/status` wire contract). Each task ends in a commit; each PR ends with `task check` (and `task harness:test` for PR 4) exit 0.

### Cross-plan contract (fixed: Phases 3–4 consume these names)

```
# Harness control server inside Actor (loopback :8084, reached via atenet-router CONNECT)
ControlPort = 8084
SentinelHost = "install-check.maku.invalid"
TrustBundlePath = "/run/ate/egress-trust-bundle/trust-bundle.pem"
MaxStartBodyBytes = 512 * 1024

GET  /maku/readyz        -> 200 {"ok":true}  (Substrate golden wakeup probe)
POST /maku/start         -> 200 {"phase":"booting"} | 409 {"error":"already_started"} (idempotent on same runID)
GET  /maku/status        -> 200 {
    "runID": "abcdefgh",
    "phase": "idle|booting|installing|install_done|running|finished|failed",
    "exitCode": 0,
    "endReason": "",
    "opencodeSessionID": "",
    "opencodePassword": "",
    "opencodeTerminal": false
}
POST /maku/begin-agent   -> 200 {"ok":true}  (controller signals UpdateEgressPolicy finished)
POST /maku/stop          -> 200 {"ok":true}  (triggers SIGTERM disrupted() checkpoint-push)

# POST /maku/start JSON payload (BootstrapRequest, shared in internal/wire/substrate.go)
{
  "runID", "role", "persona", "repository", "baseRef", "branch",
  "model", "lightModel", "judgeModel", "effort", "dataClass",
  "conversationID", "roomID", "taskID", "taskURL",
  "task", "rules",
  "harness", "gatewayURL", "lightGatewayURL", "judgeGatewayURL",
  "roomToolsURL", "clusterToolsURL", "otlpEndpoint", "traceparent",
  "browserGateURL", "services": ["postgres", "redis"],
  "loop": {"checks": true, "stallSteps": 80, "continuations": 2},
  "safeOutputs": ["pr", "push"], "labelAllowlist": [...],
  "forgeRead": false, "lessons": ["L-12"], "skillsCheckout": false,
  "prDraft": false, "routine": "", "routinePromptSHA": "",
  "maxTokens": 0, "maxMicroUSD": 0, "maxMinutes": 60,
  "resumed": false, "waitInstallClose": true
}
// NEVER carries real credentials: placeholders only.
```

```go
// internal/authn/jwt.go
const AudienceBridge = "room-broker-bridge"

// internal/bridgeapi
const RunIDHeader = "X-Maku-Run-ID"

// internal/config/config.go
// Config gains:
// BridgeIssuer     *IssuerConfig     `json:"bridgeIssuer,omitempty"`     // defaults to SystemIssuer when unset
// BridgePrincipals map[string]string `json:"bridgePrincipals,omitempty"` // subject -> principal ("system:bridge")

// internal/metrics/metrics.go
// Gauge: rooms_bridge_active_runs (served as maku_rooms_bridge_active_runs)

// internal/bridge/router.go
// Header: "ate-target-actor" = "<atespace>/<actorName>"
```

---

## Verified before planning (read at `caade330`)

| Question | Answer |
|---|---|
| `agent_run.py` entrypoint & install close | `images/maku-harness/agent_run.py`: `close_install(env)` `:1004-1037` raises `EgressInstallOpen`, writes `CHECKS_DIR/CLOSED`; `disrupted()` `:2706-2729` runs pause + checkpoint + `final-read` within 15 s on `SIGTERM`; `main()` `:2769-2970` reads `os.environ` and runs `driver_for(env)`. |
| `maku-harness` & `maku-opencode` credentials | `images/maku-harness/git_credential_agent.py:41-98` reads `GITHUB_TOKEN_FILE`; `openhands_driver.py:135-342` reads `LLM_API_KEY` / `LLM_TOKEN_FILE`; `images/maku-opencode/opencode_driver.py:139-281` writes `opencodeSessionFile`, `opencodePasswordFile`, `opencodeTerminalFile`; `mcp_proxy.py:56-160` injects bearer from `MCP_TOKEN_FILE`. |
| `maku-broker:8443` auth | `internal/bridgeapi/server.go:384-406` (`bridgeAuth` calls `s.Runs.Authenticate(r)`, checks `s.Watch.Live(p.RunID)` and `envelope.ValidID(run.Room)`). `internal/authn/systems.go:22` (`NewSystems(v, allow)` already implements allowlist-mapped SA verification on a dedicated audience). |
| `maku-bridge` adapters | `internal/app/bridge.go:29-140` constructs `bridge.OpenHands`, `bridge.OpenCode`, `bridge.Shots`, `bridge.Uploader`, and `bridge.Bridge`; `internal/bridge/bridge.go:40-85` holds all batching, heartbeat, lease fencing, and flush logic independent of how HTTP connects to `:8000` or `:8086`. |
| `atenet-router` ingress wire protocol | `agent-substrate/substrate` `docs/reference/api-guide.md:220-255`: HTTP `CONNECT 127.0.0.1:<port> HTTP/1.1` over TLS (mTLS client cert) to `atenet-router:8444` with header `ate-target-actor: <atespace>/<actorName>`, returning `200 Connection Established`, then raw TCP stream to the actor container's loopback port. |

---

## File structure

| File | Responsibility |
|---|---|
| `images/maku-harness/substrate_bootstrap.py` (create) | `:8084` HTTP control server (`/maku/readyz`, `/maku/start`, `/maku/status`, `/maku/begin-agent`, `/maku/stop`), CA trust bundle merge, placeholder credential setup, child `agent_run.py` lifecycle & signal dispatch |
| `images/maku-harness/agent_run.py`, `git_credential_agent.py`, `openhands_driver.py` (modify) | Substrate mode hooks: controller-driven `close_install` + `install-check.maku.invalid` DNS probe, placeholder git/gh/LLM/MCP tokens, skip `BRIDGE_URL` `/admission` and `/final-read` push (handled by external `maku-bridge`), expose terminal state to bootstrap |
| `images/maku-opencode/opencode_driver.py`, `mcp_proxy.py`, `Dockerfile` (modify) | Placeholder credentials when `SUBSTRATE_MODE=1`, report session ID + ephemeral password + terminal flag to bootstrap status file, entrypoint honoring `SUBSTRATE_MODE=1` |
| `images/maku-harness/tests/test_substrate_bootstrap.py` (create) | pytest suite covering `/maku/readyz`, one-shot `/maku/start` idempotency + 409, CA bundle merge, placeholder env (no secrets), two-phase install close + sentinel fail-closed, `/maku/stop` SIGTERM dispatch |
| `internal/wire/substrate.go` (create) | Shared `BootstrapRequest` & `HarnessStatus` Go structs (used by `maku-bridge` and Phase 3 `maku-run-controller`) |
| `internal/authn/jwt.go`, `systems.go`, `authn_test.go` (modify) | `AudienceBridge = "room-broker-bridge"` and bridge authenticator helper (`NewBridge` or parameterized `NewSystemsWithAudience`) |
| `internal/config/config.go`, `config_test.go` (modify) | `BridgeIssuer`, `BridgePrincipals` config keys & validation |
| `internal/bridgeapi/server.go`, `server_test.go` (modify) | Accept allowlisted `room-broker-bridge` caller + `X-Maku-Run-ID` in `bridgeAuth` while keeping `s.Watch.Live(runID)` + room lease enforcement |
| `internal/app/jwks.go`, `broker.go` (modify) | Wire `a.bridges` authenticator into `bridgeapi.Server` |
| `internal/bridge/router.go`, `router_test.go` (create) | mTLS `atenet-router` `CONNECT` dialer (`ate-target-actor`), `httpx`-bounded `*http.Client` factory, `/maku/status` poller |
| `internal/bridge/uploader.go` (modify) | Support sending `X-Maku-Run-ID` header alongside `Authorization: Bearer` when running in external mode |
| `internal/bridge/opencode.go` (modify) | Allow fetching OpenCode session ID, ephemeral password, and terminal flag via an injected status callback (from `/maku/status`) instead of local disk files |
| `internal/bridge/manager.go`, `manager_test.go` (create) | Bounded multi-run supervisor (`MaxRuns` semaphore, per-run goroutine ownership, suspend-pause without dropping lease, `final-read` on `finished`/`failed`, `rooms_bridge_active_runs` gauge) |
| `internal/metrics/metrics.go` (modify) | Register `rooms_bridge_active_runs` gauge |
| `internal/app/bridge_external.go`, `cmd/maku-bridge/main.go` (create/modify) | `maku-bridge serve` subcommand: controller-runtime leader election (`Lease: maku-bridge`), `AgentRun` informer, `atenet-router` cert reload, `:9090` ops/metrics listener |
| `charts/maku/values.yaml`, `values.schema.json`, `templates/bridge-{deployment,rbac,networkpolicy,service}.yaml`, `tests/render.sh` (modify/create) | Optional `bridge.external.enabled` 2-replica Deployment, Lease + `AgentRun` read-only RBAC, projected `room-broker-bridge` token, NetworkPolicy (zero `ate-api-server` egress) |

---

## Task 1: Build `images/maku-harness/substrate_bootstrap.py` and wire `SUBSTRATE_MODE=1` (PR 4)

**Files:**
- Create: `images/maku-harness/substrate_bootstrap.py`
- Create: `images/maku-harness/tests/test_substrate_bootstrap.py`
- Modify: `images/maku-harness/Dockerfile`, `images/maku-opencode/Dockerfile`

- [ ] **Step 1: Write failing pytest tests in `images/maku-harness/tests/test_substrate_bootstrap.py`**

Cover:
1. `GET /maku/readyz` answers `200 {"ok": true}` immediately while `phase == "idle"`.
2. `POST /maku/start` with valid `BootstrapRequest` JSON (`runID: "abcdefgh"`, `task`, `rules`, `repository`, `branch`, `role`, `gatewayURL`) writes `/tmp/maku-bootstrap/task.md` and `rules.md`, merges `trust-bundle.pem` into `SSL_CERT_FILE`/`GIT_SSL_CAINFO`/`REQUESTS_CA_BUNDLE`/`NODE_EXTRA_CA_CERTS`, launches the runner callback with placeholder env (`GH_TOKEN=maku-egress-injected`, `LLM_API_KEY=maku-egress-injected`, `MCP_TOKEN=maku-egress-injected`), and returns `200`.
3. Re-posting `POST /maku/start` with the **same** `runID` is idempotent (`200`), without launching a second runner.
4. Posting `POST /maku/start` with a **different** `runID` returns `409 Conflict` (`{"error": "already_started"}`).
5. Oversized `POST /maku/start` body (`> 512 KiB`) returns `413 Payload Too Large`.
6. Unknown/invalid JSON or missing required fields (`runID`, `role`, `repository`) returns `400 Bad Request`.
7. `GET /maku/status` tracks phase transitions (`idle` → `booting` → `installing` → `install_done` → `running` → `finished`/`failed`), `exitCode`, `endReason`, and OpenCode metadata read from the local state file.
8. `POST /maku/begin-agent` unblocks the `install_done` wait event and transitions phase to `running`.
9. `POST /maku/stop` sends `SIGTERM` to the active runner process group and returns `200`.

- [ ] **Step 2: Implement `images/maku-harness/substrate_bootstrap.py`**

Key requirements:
- Bind strictly on `127.0.0.1:8084` (`ThreadingHTTPServer` with request size cap `512 * 1024` bytes and `socket.timeout`).
- State protected by `threading.Lock`: `started_run_id`, `phase`, `exit_code`, `end_reason`, `begin_event = threading.Event()`, `proc` (`subprocess.Popen` in its own process group `start_new_session=True`).
- `merge_trust_bundle(bundle_path, extra_ca_path, out_path)`: concatenates `/run/ate/egress-trust-bundle/trust-bundle.pem` (when present) and any existing corporate CA bundle into `/tmp/maku-bootstrap/ca-bundle.pem`, setting `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `GIT_SSL_CAINFO`, `CURL_CA_BUNDLE`, and `NODE_EXTRA_CA_CERTS`.
- `build_runner_env(req, bootstrap_dir, ca_bundle)`: populates all `agent_run.py` env vars from `BootstrapRequest`, setting `SUBSTRATE_MODE=1`, `MAKU_STATUS_FILE=/tmp/maku-bootstrap/state.json`, `MAKU_BEGIN_FILE=/tmp/maku-bootstrap/begin`, `TASK_FILE`, `RULES_FILE`, `GH_TOKEN=maku-egress-injected`, `LLM_API_KEY=maku-egress-injected`, `MCP_TOKEN=maku-egress-injected`, and **explicitly unsetting** `BRIDGE_URL` and `GITHUB_TOKEN_FILE` so no in-pod bridge call or local Secret read runs.
- On `SIGTERM` to PID 1 (`substrate_bootstrap.py`): forwards `SIGTERM` to the child `agent_run.py` process group and waits up to 15 s so `disrupted()` completes its checkpoint-push cleanly.

- [ ] **Step 3: Wire `SUBSTRATE_MODE=1` entrypoint in Dockerfiles**

Update `images/maku-harness/Dockerfile` and `images/maku-opencode/Dockerfile` entrypoints so when `SUBSTRATE_MODE=1`, PID 1 runs `python3 /app/substrate_bootstrap.py`; otherwise it runs `agent_run.py` directly (zero impact on existing `pod`-mode runs).

- [ ] **Step 4: Run pytest**

Run:
```bash
pytest images/maku-harness/tests/test_substrate_bootstrap.py -v
```
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add images/maku-harness/substrate_bootstrap.py images/maku-harness/tests/test_substrate_bootstrap.py images/maku-harness/Dockerfile images/maku-opencode/Dockerfile
git commit -m "feat(harness): add Substrate one-shot /maku/start bootstrap control server"
```

---

## Task 2: Update `agent_run.py`, `git_credential_agent.py`, and `maku-opencode` for Substrate mode (PR 4)

**Files:**
- Modify: `images/maku-harness/agent_run.py`
- Modify: `images/maku-harness/git_credential_agent.py`
- Modify: `images/maku-harness/openhands_driver.py`
- Modify: `images/maku-opencode/opencode_driver.py`
- Modify: `images/maku-opencode/mcp_proxy.py`
- Create/Modify: `images/maku-harness/tests/test_substrate_close_install.py`

- [ ] **Step 1: Write failing tests for Substrate install close, placeholder auth, and status reporting**

In `images/maku-harness/tests/test_substrate_close_install.py`:
1. `close_install(env)` under `SUBSTRATE_MODE=1` + `WAIT_INSTALL_CLOSE=1`:
   - writes `phase: "install_done"` to `MAKU_STATUS_FILE`
   - waits until `MAKU_BEGIN_FILE` appears (created by `POST /maku/begin-agent`)
   - probes `install-check.maku.invalid` via injectable resolver function: succeeds once `socket.gaierror` (`NXDOMAIN`) is returned, writing `CHECKS_DIR/CLOSED`
   - raises `EgressInstallOpen` if the sentinel still resolves past the 20 s deadline, OR if `MAKU_BEGIN_FILE` never appears within `INSTALL_CLOSE_WAIT_S` (default 60 s).
2. `git_credential_agent.py` under `SUBSTRATE_MODE=1` emits `username=x-access-token\npassword=maku-egress-injected\n` without requiring `GITHUB_TOKEN_FILE` (so `git` always sends an `Authorization: Basic ...` header for `atenet-egress` to replace via `replace_headers`).
3. `mcp_proxy.py` under `SUBSTRATE_MODE=1` sends `Authorization: Bearer maku-egress-injected` without requiring `MCP_TOKEN_FILE` (replaced by `atenet-egress` with `ActorJwt(aud=["room-tools"])`).
4. `agent_run.py` under `SUBSTRATE_MODE=1` writes final `{phase: "finished"|"failed", exitCode, endReason}` to `MAKU_STATUS_FILE` and skips posting to `$BRIDGE_URL/final-read` (external `maku-bridge` drives final-read when it observes `phase=finished|failed` on `/maku/status`).
5. `opencode_driver.py` under `SUBSTRATE_MODE=1` writes `{opencodeSessionID, opencodePassword, opencodeTerminal}` into `MAKU_STATUS_FILE` so external `maku-bridge` can read them over mTLS `/maku/status`.

- [ ] **Step 2: Implement the Substrate mode branches cleanly**

Keep every legacy (`SUBSTRATE_MODE != "1"`) path untouched during Phases 1–3 so existing `pod`-mode tests stay 100% green.

- [ ] **Step 3: Run full harness test suite**

Run:
```bash
task harness:test
```
Expected: PASS (both legacy and new Substrate tests green).

- [ ] **Step 4: Commit**

```bash
git add images/maku-harness images/maku-opencode
git commit -m "feat(harness): add Substrate placeholder creds, status reporting and sentinel install close"
```

---

## Task 3: Add shared `internal/wire/substrate.go` contract types (PR 4)

**Files:**
- Create: `internal/wire/substrate.go`
- Create: `internal/wire/substrate_test.go`

- [ ] **Step 1: Write round-trip JSON test in `internal/wire/substrate_test.go`**

Pin JSON field names (`runID`, `opencodeSessionID`, `opencodePassword`, `opencodeTerminal`, `waitInstallClose`, `resumed`, `endReason`, `exitCode`) and `HarnessPhase` constants (`idle`, `booting`, `installing`, `install_done`, `running`, `finished`, `failed`) matching `substrate_bootstrap.py`.

- [ ] **Step 2: Implement `internal/wire/substrate.go`**

Define `ControlPort = 8084`, `SentinelHost = "install-check.maku.invalid"`, `MaxStartBodyBytes = 512 << 10`, `BootstrapRequest`, `BootstrapLoop`, and `HarnessStatus`.

- [ ] **Step 3: Run tests & PR 4 quality gate**

Run:
```bash
go test -race -count=1 ./internal/wire/...
task check
```
Expected: PASS.

- [ ] **Step 4: Commit & open PR 4**

```bash
git add internal/wire/substrate.go internal/wire/substrate_test.go
git commit -m "feat(wire): add Substrate harness bootstrap and status wire types"
```

---

## Task 4: Add `AudienceBridge` and `bridgePrincipals` config to `authn` and `config` (PR 5)

**Files:**
- Modify: `internal/authn/jwt.go`
- Modify: `internal/authn/systems.go`
- Modify: `internal/authn/authn_test.go`
- Modify: `internal/config/config.go`
- Modify: `internal/config/config_test.go`

- [ ] **Step 1: Write failing tests in `internal/authn/authn_test.go` and `internal/config/config_test.go`**

Tests:
- `authn.NewBridge(v, allow)` verifies a JWT strictly for `aud == "room-broker-bridge"` (rejecting `room-broker`, `rooms-system`, and `room-tools` tokens!) and maps allowlisted subject to `Principal{Kind: KindSystem, ID: ...}`.
- A non-allowlisted subject with valid `aud: room-broker-bridge` returns `authn.ErrForbidden`.
- `config.Config`:
  - `bridgePrincipals` unset is valid (external bridge disabled; legacy `:8443` runs auth unchanged).
  - `bridgePrincipals` set without either `bridgeIssuer` or `systemIssuer` fails `Validate()`.
  - `bridgePrincipals` values must start with `"system:"` (matching `systemPrincipals` rules).
  - `bridgeIssuer` validates identically to `systemIssuer` (no `subPattern`, supports `jwks` with optional `caFile` or `tokenreview`).

- [ ] **Step 2: Implement `AudienceBridge`, `NewBridge`, and config keys**

In `internal/authn/jwt.go`:
```go
// AudienceBridge is the external maku-bridge Deployment's :8443 audience. It is
// separate from AudienceRun (legacy in-pod bridge) and AudienceSystem (maku-factory),
// so a bridge token can never call system queue/approval routes and a factory token
// cannot post bridge event batches.
const AudienceBridge = "room-broker-bridge"
```

In `internal/authn/systems.go`, factor a small `allowlisted` authenticator parameterized by `audience` so `NewSystems` passes `AudienceSystem` and `NewBridge` passes `AudienceBridge` (zero duplicated verification logic).

In `internal/config/config.go`, add `BridgeIssuer *IssuerConfig` and `BridgePrincipals map[string]string` with validation.

- [ ] **Step 3: Run tests**

Run:
```bash
go test -race -count=1 ./internal/authn/...
go test -race -count=1 ./internal/config/...
```
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add internal/authn internal/config
git commit -m "feat(authn): add room-broker-bridge audience and bridgePrincipals config"
```

---

## Task 5: Admit allowlisted external `maku-bridge` on `maku-broker:8443` (PR 5)

**Files:**
- Modify: `internal/bridgeapi/server.go`
- Modify: `internal/bridgeapi/server_test.go`
- Modify: `internal/app/jwks.go`
- Modify: `internal/app/broker.go`

- [ ] **Step 1: Write failing tests in `internal/bridgeapi/server_test.go`**

Test table for `bridgeAuth` on `POST /v1/bridge/hello`, `POST /v1/bridge/events`, `GET /v1/bridge/stream`, and `POST /v1/bridge/screenshots`:
1. Valid `room-broker-bridge` token + `X-Maku-Run-ID: abcdefgh` for live `AgentRun` in an active room → admitted with `Principal.RunID == "abcdefgh"`, room lease acquired under `abcdefgh`, originClient unchanged (`agent:abcdefgh:...`).
2. Valid `room-broker-bridge` token with **missing** or **malformed** (`../bad`, empty, multi-valued) `X-Maku-Run-ID` → `401` / `400` refused.
3. Valid `room-broker-bridge` token + valid `X-Maku-Run-ID` for a **terminal or unknown** `AgentRun` → `403 run_not_live`.
4. Valid `room-broker-bridge` token calling a **system route** (`/v1/system/...`) → `401` (wrong audience; bridge cannot impersonate `maku-factory`).
5. Valid `rooms-system` token calling `/v1/bridge/hello` with `X-Maku-Run-ID` → `401` (factory cannot post bridge batches).
6. Legacy per-run token (`aud: room-broker`, no `X-Maku-Run-ID`) continues working identically while `s.Runs != nil`.
7. Rate limiter keys by `p.RunID` (not shared `"system:bridge"`) so one chatty run cannot starve other live runs sharing the external `maku-bridge` Deployment!

- [ ] **Step 2: Implement `Bridges` authenticator on `bridgeapi.Server` and wire in `internal/app`**

In `internal/bridgeapi/server.go`:
- Add `const RunIDHeader = "X-Maku-Run-ID"` and field `Bridges Authenticator` (optional) on `Server`.
- In `bridgeAuth`: if `r.Header.Values(RunIDHeader)` is present and `s.Bridges != nil`:
  - Authenticate with `s.Bridges.Authenticate(r)`.
  - Require `len(vals) == 1 && envelope.ValidID(vals[0])`.
  - Set `p.RunID = vals[0]` and `p.ID = "agent:" + vals[0]` (preserving downstream rate-limit & audit attribution per run).
  - Proceed into the exact existing `s.Watch.Live(p.RunID)` and `envelope.ValidID(run.Room)` checks.
- Otherwise fall through to existing `s.Runs.Authenticate(r)` path (removed in Phase 4 cutover).
- In `internal/app/jwks.go` & `broker.go`: construct `a.bridges` from `cfg.BridgeIssuer` (defaulting to `cfg.SystemIssuer`) + `cfg.BridgePrincipals` and set `api.Bridges = a.bridges`.

- [ ] **Step 3: Run tests and full PR 5 quality gate**

Run:
```bash
go test -race -count=1 ./internal/bridgeapi/... ./internal/app/...
task check
```
Expected: `task check` exits 0.

- [ ] **Step 4: Commit & open PR 5**

```bash
git add internal/bridgeapi internal/app
git commit -m "feat(bridgeapi): admit external maku-bridge via room-broker-bridge and X-Maku-Run-ID"
```

---

## Task 6: Implement `atenet-router` mTLS `CONNECT` dialer and `/maku/status` client (PR 6)

**Files:**
- Create: `internal/bridge/router.go`
- Create: `internal/bridge/router_test.go`

- [ ] **Step 1: Write failing tests in `internal/bridge/router_test.go`**

Using an in-process TLS `httptest` / `tls.Listen` mock `atenet-router` verifying client certificates and inspecting `CONNECT 127.0.0.1:8000 HTTP/1.1` + `ate-target-actor: maku-public/run-abcdefgh`:
1. Successful `CONNECT` tunnel proxies HTTP requests to a local backend server (simulating harness `:8000`, bootstrap `:8084`, and `maku-browser-gate` `:8086`).
2. `Router.Status(ctx, atespace, actorName)` calls `GET http://127.0.0.1:8084/maku/status` through the tunnel and decodes `wire.HarnessStatus`.
3. Non-`200` `CONNECT` response (e.g., `403`, `404`, `502`) returns a wrapped typed error without leaking headers or hanging.
4. Context cancellation aborts an in-flight `CONNECT` dial promptly.
5. Client cert rotation reloads automatically via `GetClientCertificate` (reads updated PEM from mounted `PodCertificateRequest` bundle without restart).
6. Rejects invalid `atespace` / `actorName` (e.g., CR/LF injection or `/`) before dialing.

- [ ] **Step 2: Implement `internal/bridge/router.go`**

Key design:
- `RouterClient` holds `RouterAddr`, `TLSConfig` (TLS 1.3 minimum, Substrate CA roots, dynamic `GetClientCertificate` reloading PEM on mtime change), and `DialTimeout`.
- `HTTPClient(atespace, actorName string, timeout time.Duration) *http.Client`: returns an `*http.Client` (no redirects, bounded timeouts matching `internal/httpx`) whose custom `DialContext` opens TLS to `RouterAddr`, writes `CONNECT <addr> HTTP/1.1\r\nHost: <addr>\r\nate-target-actor: <atespace>/<actorName>\r\n\r\n`, reads the HTTP response via `bufio.Reader` (preserving any buffered bytes via a thin `net.Conn` wrapper!), checks `StatusCode == 200`, and hands the tunneled `net.Conn` to `http.Transport`!
- `Status(ctx, atespace, actorName) (wire.HarnessStatus, error)` reads `GET http://127.0.0.1:8084/maku/status` with a bounded 64 KiB body reader.

- [ ] **Step 3: Run tests**

Run:
```bash
go test -race -count=1 ./internal/bridge/... -run TestRouter
```
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add internal/bridge/router.go internal/bridge/router_test.go
git commit -m "feat(bridge): add atenet-router mTLS CONNECT dialer and harness status client"
```

---

## Task 7: Support `X-Maku-Run-ID` in `bridge.Uploader` and status-callback OpenCode auth (PR 6)

**Files:**
- Modify: `internal/bridge/uploader.go` (or wherever `:8443` requests add `Authorization`)
- Modify: `internal/bridge/opencode.go`
- Modify: `internal/bridge/bridge_test.go`, `internal/bridge/opencode_test.go`

- [ ] **Step 1: Write failing tests**

1. When `Uploader.RunIDHeader != ""`, every request (`hello`, `events`, `stream`, `screenshots`) includes `X-Maku-Run-ID: <runID>` alongside `Authorization: Bearer <token>`. When empty, header is omitted (legacy in-pod behavior unchanged).
2. `OpenCode` adapter accepts an optional `StatusFunc func(ctx context.Context) (sessionID, password string, terminal bool, err error)`: when set, it reads session ID, ephemeral password, and terminal flag from `StatusFunc` instead of reading `/workspace/.opencode/*` files on disk.

- [ ] **Step 2: Implement both minimal hooks**

Keep existing file-based OpenCode constructor and headerless uploader behavior untouched for `pod` mode.

- [ ] **Step 3: Run tests**

Run:
```bash
go test -race -count=1 ./internal/bridge/...
```
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add internal/bridge
git commit -m "feat(bridge): support X-Maku-Run-ID uploader header and remote OpenCode status callback"
```

---

## Task 8: Build bounded multi-run external `bridge.Manager`, `rooms_bridge_active_runs`, and `maku-bridge serve` (PR 6)

**Files:**
- Modify: `internal/metrics/metrics.go` (register `rooms_bridge_active_runs` gauge, served as `maku_rooms_bridge_active_runs`)
- Create: `internal/bridge/manager.go`
- Create: `internal/bridge/manager_test.go`
- Create: `internal/app/bridge_external.go`
- Modify: `cmd/maku-bridge/main.go`

- [ ] **Step 1: Write failing tests in `internal/bridge/manager_test.go`**

Table-driven / scenario tests using hand-written fakes (`fakeActorSource`, fake `HarnessStatus`, `httptest` broker):
1. Live `AgentRun` with `spec.roomRef != ""` and `status.actorUID != ""` starts exactly one worker; calling `Sync` repeatedly does not spawn duplicates; `rooms_bridge_active_runs` equals `1`.
2. `AgentRun` without `roomRef`, without `actorUID`, or in terminal phase does not start a worker.
3. Bounded concurrency: when active workers reach `MaxRuns` (e.g., 2), a 3rd run is deferred (logged once) and starts once a slot frees.
4. Suspend/resume: when `AgentRun` annotation `agents.ogenki.io/operating-mode == "Suspended"`, the worker pauses harness polling without dropping the room lease or failing `/healthz`; when switched back to `Running`, polling resumes seamlessly.
5. Completion: when `/maku/status` reports `phase == "finished"` or `"failed"`, the manager calls `bridge.FinalRead(ctx, status.EndReason)` to flush remaining events and screenshots to `maku-broker:8443`, then stops the worker cleanly.
6. Leader failover / shutdown: cancelling `ctx` drains every active worker cleanly within `FlushGrace` and waits for all goroutines (`WaitGroup`) before returning; starting a fresh `Manager` for the same live run calls `hello`, receives the broker's stored cursor, and resumes with zero duplicate events.
7. Screenshots: when `AgentRun` has `spec.screenshots.enabled`, the worker wires `Shots` over the same `atenet-router` `CONNECT` client to `127.0.0.1:8086`.

- [ ] **Step 2: Implement `internal/bridge/manager.go` and `internal/metrics/metrics.go`**

- Register `rooms_bridge_active_runs` (`Int64Gauge`) in `internal/metrics`.
- `Manager` owns a `map[string]*runWorker`, a `sync.WaitGroup`, and a concurrency cap `MaxRuns` (default 100). Each worker runs one `bridge.Bridge` + periodic `/maku/status` watcher (every 2 s via `select` over `ctx.Done()` and ticker) to feed OpenCode metadata and detect `finished`/`failed`.
- Never stores `ctx` in a struct; passes per-worker derived `ctx, cancel` and waits on `wg.Wait()` at shutdown.

- [ ] **Step 3: Wire `maku-bridge serve` in `internal/app/bridge_external.go` and `cmd/maku-bridge/main.go`**

- `cmd/maku-bridge/main.go` dispatches `serve` → `app.RunBridgeExternal(ctx, log, getenv)`, while no-arg retains legacy in-pod `app.RunBridge(ctx, log, getenv)` (deleted in Phase 4 cutover).
- `RunBridgeExternal` loads strict YAML config (`BRIDGE_CONFIG` + `POD_NAMESPACE`), starts `:9090` ops/metrics (`/healthz`, `/readyz`, `/metrics`), runs controller-runtime `Manager` with `LeaderElection: true`, `LeaderElectionID: "maku-bridge"`, watching `AgentRun`s in `cfg.Runs.Namespace`, and runs `bridge.Manager` as a leader-only `manager.Runnable`.

- [ ] **Step 4: Run tests**

Run:
```bash
go test -race -count=1 ./internal/bridge/... ./internal/metrics/... ./internal/app/... -run "TestBridge|TestManager|TestRouter"
```
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/bridge internal/metrics internal/app/bridge_external.go cmd/maku-bridge/main.go
git commit -m "feat(bridge): add leader-elected multi-run external bridge manager"
```

---

## Task 9: Add optional external `maku-bridge` Deployment to `charts/maku` (PR 6)

**Files:**
- Modify: `charts/maku/values.yaml`
- Modify: `charts/maku/values.schema.json`
- Modify: `charts/maku/templates/broker-config.yaml` (render `bridgePrincipals` when `bridge.external.enabled`)
- Create: `charts/maku/templates/bridge-deployment.yaml`
- Create: `charts/maku/templates/bridge-rbac.yaml`
- Create: `charts/maku/templates/bridge-networkpolicy.yaml`
- Create: `charts/maku/templates/bridge-config.yaml`
- Modify: `charts/maku/tests/render.sh`

- [ ] **Step 1: Add failing chart render tests in `charts/maku/tests/render.sh`**

Assert:
1. Default render (`bridge.external.enabled: false`) emits **no** `maku-bridge` Deployment, RBAC, or `bridgePrincipals` (zero diff on existing goldens).
2. Render with `bridge.external.enabled=true`, `bridge.external.substrate.routerURL=https://atenet-router.ate-system.svc:8444`, `bridge.external.substrate.caConfigMap=substrate-ca`:
   - Renders 2-replica `maku-bridge` Deployment (`args: ["serve"]`, `runAsNonRoot: true`, `readOnlyRootFilesystem: true`, `drop: ["ALL"]`)
   - Projects SA token strictly for `audience: room-broker-bridge` (`expirationSeconds: 600`), no default token automount
   - Mounts Substrate client cert bundle (`PodCertificateRequest` or cert Secret) + CA + broker CA
   - RBAC grants **only**: `leases` (get/create/update in `agent-system`) and `agentruns` (get/list/watch in `runs.namespace`) — **zero** Secret reads, **zero** Pod/Task writes
   - NetworkPolicy allows egress **only** to `maku-broker:8443`, `atenet-router:8444`, and Kubernetes API server (for Lease & `AgentRun` watch) — **zero** egress to `ate-api-server` or GitHub
   - `maku-broker` ConfigMap includes `bridgePrincipals` mapping `maku-bridge`'s ServiceAccount subject to `"system:bridge"`, and passes `maku-broker`'s strict config loader (`config.Load`).

- [ ] **Step 2: Implement chart templates, values, and schema**

Mirror `charts/maku/templates/run-controller-*.yaml` structure and PodSecurity `restricted` settings.

- [ ] **Step 3: Sync schemas and run full PR 6 verification**

Run:
```bash
task install:schemas
task chart:check
task check
```
Expected: `task check` exits 0.

- [ ] **Step 4: Commit & open PR 6**

```bash
git add charts/maku internal/install/schema
git commit -m "feat(chart): add optional external 2-replica maku-bridge deployment"
```

---

## Phase 2 exit checklist

- [ ] `maku-harness` and `maku-opencode` boot idle under `SUBSTRATE_MODE=1`, serve `:8084` (`/maku/readyz`, one-shot `/maku/start`, `/maku/status`, `/maku/begin-agent`, `/maku/stop`), trust Substrate's MITM CA bundle, hold zero real credentials, and enforce fail-closed sentinel install close.
- [ ] `maku-broker:8443` authenticates allowlisted external `maku-bridge` via `aud: room-broker-bridge` + `X-Maku-Run-ID` while preserving per-run live/room/lease enforcement and rate limiting.
- [ ] External 2-replica leader-elected `maku-bridge` relays harness events, steers, approvals, and `maku-browser-gate` `/shots` over `atenet-router` mTLS `CONNECT` with zero Substrate API permissions and zero `room-broker` credentials inside sandboxes.
- [ ] `task check` and `task harness:test` pass with zero regressions on existing `pod`-mode clusters.
