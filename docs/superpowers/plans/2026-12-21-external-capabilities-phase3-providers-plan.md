# External capabilities (v1), phase 3: Diagnostic provider and coordinator

> **For agentic workers:** Implement task-by-task using TDD. Each commit requires `task check` exit 0.

**Goal:** Run a bounded read-only database health diagnostic on AWS RDS or Google Cloud SQL through an isolated mTLS provider, with online redemption, 10-second renewal / 30-second lease auto-stop, and private evidence expiry — keeping cloud credentials and raw metrics outside both the coding sandbox and the broker.

**Architecture:** The factory's `capability.Coordinator` dispatches operations over mTLS to a configured provider. The provider redeems each operation online before calling AWS or Google Cloud and renews every 10 seconds against a 30-second hard lease. Ship the reference provider as a separate Go module (`providers/reference`) so cloud SDKs stay out of the root module. Isolated validation jobs (`infra.plan` / `integration.test`) are deferred to v2.

**Tech Stack:** Go 1.27.5, `net/http`, TLS 1.3, AWS SDK for Go v2, Google Cloud Monitoring client libraries, Helm, `httptest`.

**Spec:** [External capabilities](../specs/2026-12-21-external-capabilities-design.md), D1, D2, D5, D6, D8, D9, D10, D13. Requires [phase 2](2026-12-21-external-capabilities-phase2-grants-plan.md). [Phase 4](2026-12-21-external-capabilities-phase4-rooms-plan.md) connects room users.

## Global Constraints

- Follow [AGENTS.md](../../../AGENTS.md): SPDX headers, `internal/httpx`, injected clocks, `go test -race -count=1`.
- Off by default. Coding pods and Substrate egress receive zero provider endpoints, cloud credentials, or metadata access.
- Each provider instance owns one environment and a finite set of registered targets; cross-environment or unregistered targets fail before any cloud call.

## Review Focus

1. A valid TLS certificate for another provider fails before redemption (Task 1).
2. A disconnected worker stops on 30-second lease expiry even while cached cloud credentials remain valid (Task 2).
3. Stale, partial, or wrong-resource samples return `no_data`, never `normal` (Task 3).
4. Coding pod and Substrate egress configurations contain no provider origin or IAM mount (Task 4).

---

## File structure

| Task | Responsibility |
| --- | --- |
| 1 | `internal/capwire/provider.go` defines the mTLS wire protocol; `internal/factory/capability/{client,redeem}.go` owns transport and online redemption. |
| 2 | `internal/factory/capability/{coordinator,recovery}.go` owns dispatch, cancellation, renewal, and reconciliation; `providers/reference/service` owns worker execution, lease supervision, operation journal, and private expiring evidence. |
| 3 | `providers/reference/{config,diagnostics}` implements `database.health` for AWS RDS and Google Cloud SQL. |
| 4 | `providers/reference/{cmd/provider,app,deploy}`, `internal/app/factory_capabilities.go`, charts, and `internal/runctl` isolation tests wire the trust path. |

### Task 1: Authenticate both sides and reserve operations online

**Files:** Create `internal/capwire/provider.go`, `internal/factory/capability/{client.go,redeem.go,transport_test.go}`.

**Interfaces:** `capwire.Dispatch`, `capwire.Permit`, `capwire.Result`; `(*Client).Execute`, `Observe`, `Cancel`; `(*Coordinator).Redeem`, `Renew`.

- [ ] Write `TestProviderTransport` and `TestRedeemOnce` using `tlsreloadtest.WritePair`: wrong peer identity, wrong origin, redirect, or mismatched digest yields `dispatches == 0`; racing two redemptions for the same operation ID returns `permits == 1`.
- [ ] Implement `Client` over `httpx.New` with TLS 1.3 client certs, exact peer-identity verification, no redirects, and strict 32 KiB JSON envelopes.
- [ ] Implement `Redeem` (`POST /v1/capabilities/redeem`) and `Renew` (`POST /v1/capabilities/renew`) deriving peer identity from the verified TLS certificate, rechecking live facts, expiry, revocation, and kill switch, reserving atomically via `MoveCapability(reserve)`, and capping `LeaseUntil` at `min(deadline, now+30s)`.

### Task 2: Coordinate execution, 30-second lease enforcement, and recovery

**Files:** Create `internal/factory/capability/{coordinator.go,recovery.go,recovery_test.go}`, `providers/reference/{go.mod,go.sum}`, `providers/reference/service/{server.go,lease.go,journal.go,evidence.go,server_test.go}`. Modify `taskfile.yaml` to run `providers/reference` race tests in `check:static`.

**Interfaces:** `(*Coordinator).Start`, `Stop`, `Recover`, `Handler`; `(*service.Server).Handler` and `Executor.Run`.

- [ ] Write `TestCapabilityRecovery` (cancel before dispatch, after reserve, after timeout; `unknown` blocks retries until reconciled; late results after revocation never publish) and `TestPrivateLease` (advancing fake clock past 30 s during a partition stops the worker with `followUpCalls == 0`; private evidence expires on TTL).
- [ ] Implement `Coordinator.Start` (fresh recheck → single opaque operation ID → `Client.Execute`), `Stop` (idempotent `MoveCapability(revoke)` + `Client.Cancel`), and `Recover` (leader sweep of `OpenCapabilities` reconciling `Observe` by ID).
- [ ] Implement `providers/reference/service`: HTTP mTLS handler (`POST /v1/operations`, `GET /v1/operations/{id}`, `POST /v1/grants/{grantID}/cancel`), operation journal keyed by operation ID with request-digest pinning (idempotent status read on retry), 10-second renewal / 30-second hard lease supervisor, and expiring in-memory/encrypted private evidence store.

### Task 3: Implement `database.health` for AWS RDS and Google Cloud SQL

**Files:** Create `providers/reference/config/{targets.go,targets_test.go}`, `providers/reference/diagnostics/{health.go,aws.go,gcp.go,health_test.go}`.

**Interfaces:** `diagnostics.Sample`, `diagnostics.Evaluate(sample Sample, resource string, threshold float64, now time.Time) capwire.Finding`, and `Executor` adapters for AWS CloudWatch (`AWS/RDS` `DatabaseConnections`) and GCP Cloud Monitoring (`cloudsql.googleapis.com/database/network/connections`).

- [ ] Write `TestHealth` and `TestTargetIsolation`: at `14:07:12Z`, only the complete `14:06` UTC minute counts; `80 <= 80` yields `normal`, `81 > 80` yields `above_threshold`; missing, partial, stale, non-finite, or wrong-resource samples yield `no_data`; unregistered targets or cross-environment requests perform zero cloud calls.
- [ ] Implement immutable target registration (`environment`, `accountOrProject`, `resource`, `region`, `threshold`, `evidenceTTL`, `roleOrServiceAccount`) with EKS Pod Identity / GKE Workload Identity Federation hooks (behind testable client interfaces so unit tests run completely offline).
- [ ] Encode exact UTF-8 JSON bytes (`{"status":"..."}`), verify `<= 256` bytes and SHA-256 digest, and store raw samples only in the private expiring evidence store.

### Task 4: Wire factory listener, reference binary, and network isolation tests

**Files:** Create `providers/reference/cmd/provider/main.go`, `providers/reference/app/{run.go,run_test.go}`, `providers/reference/deploy/{provider.yaml,network-policy.yaml}`, `internal/app/{factory_capabilities.go,factory_capabilities_test.go}`. Modify `internal/app/factory.go`, `charts/maku-factory/{values.yaml,values.schema.json,templates/deployment.yaml,templates/service.yaml,tests/render.sh}`, `charts/agent-factory/templates/factory-netpol.yaml`, `internal/runctl/{pod_test.go,netpol_test.go,substrate_egress_test.go}`.

- [ ] Write `TestCapabilityIsolation`: assert no provider origin, IAM mount, metadata route, or grant enters generated coding pod or Substrate configs; verify `:8084` mTLS listener stays closed when capabilities are unconfigured.
- [ ] Wire optional `:8084` mTLS listener in `internal/app/factory.go` and cancel active grants on config withdrawal, kill switch, or task stop.
- [ ] Run `task install:schemas`, `task chart:check`, `go test -race -count=1 ./internal/app ./internal/runctl`, and `go -C providers/reference test -race -count=1 ./...`.
