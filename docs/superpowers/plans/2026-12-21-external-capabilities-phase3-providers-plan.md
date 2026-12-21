# External capabilities, phase 3: Private execution and providers implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Run a bounded diagnostic or reviewed validation job on AWS or Google Cloud while keeping cloud credentials, code execution and raw evidence outside both agents.

**Architecture:** A factory coordinator dispatches work to one registered provider over mTLS. The provider redeems the grant online before each operation. Ship the reference service as a separate Go module and deployment per trust boundary. The core only imports the wire types.

**Tech Stack:** Go 1.27.5, `net/http`, TLS 1.3, AWS SDK for Go v2, Google Cloud client libraries, Kubernetes Jobs, Helm, `httptest`.

**Spec:** [External capabilities](../specs/2026-12-21-external-capabilities-design.md), D1, D2, D5 to D10, D13. Requires [phase 2](2026-12-21-external-capabilities-phase2-grants-plan.md). [Phase 4](2026-12-21-external-capabilities-phase4-rooms-plan.md) connects users and events.

## Global Constraints

- Follow [AGENTS.md](../../../AGENTS.md), including SPDX, `internal/httpx`, cancellation, logging and `go test -race -count=1`. Each commit requires `task check` exit 0. Stage only its files.
- Keep the provider off by default. No connection from a shared run to the provider, cloud, state backend or instance metadata. No shell in the investigator.
- Each provider instance owns one environment and a finite set of allowed targets and operations. No cross-environment identity. A missing mapping or limit denies execution.
- In this plan, `ref/` denotes `providers/reference/` and `cp/` denotes `internal/factory/capability/`. New reference tests run locally against fakes. Use disposable environments for the live drills in phase 4.

## Review Focus

1. A valid certificate for a different provider must fail before redemption (task 1).
2. A disconnected worker must stop on lease expiry even with cached cloud credentials (task 2).
3. A stale, incomplete or wrong-resource metric must never yield a healthy finding (task 3).
4. A branch-supplied provider, backend or command cannot replace the reviewed inputs (task 4).
5. A late callback or worker snapshot must not disclose private results (tasks 2 and 5).

---

## File structure

| Task | Responsibility |
| --- | --- |
| 1 | `internal/capwire` defines the protocol. `cp/` owns authenticated transport and online redemption. |
| 2 | `cp/` owns deadlines, cancellation and recovery. `ref/` owns the private task and evidence lifecycle. |
| 3 | `ref/diagnostics` maps fixed reads to provider-native operations. |
| 4 | `ref/validation` launches one disposable job from trusted templates. |
| 5 | `internal/app`, the charts and the reference entry point wire distinct workloads and network rules. |

### Task 1: Authenticate both sides and reserve the operation

**Files:** Create `internal/capwire/provider.go`, `cp/client.go`, `cp/redeem.go` and `cp/transport_test.go`. Reuse `internal/httpx/client.go:60-79`.

**Interfaces:** `capwire.Dispatch{GrantID, OperationID, Scope, Inputs, InputDigest, PolicyDigest, MappingDigest, Deadline}` and `capwire.Result{OperationID, State, Reason, CorrelationID, Finding}`. `Finding` carries a schema ID and a status enum, never provider text. Create `Client` for one configured endpoint and `Coordinator` with injected clock, ledger and `Recheck(ctx context.Context, g capwire.Grant) (capwire.Inputs, error)`. Consume `rooms.Client.Capability` and `MoveCapability` from phase 2. Refuse dispatch if the phase 4 live reader is absent.

- [ ] In `TestProviderTransport`, use two TLS test peers. For a wrong peer, grant, audience, target, mapping digest, input digest or redirect assert `dispatches == 0`. A reply over 32 KiB holds the result. `TestRedeemOnce` races identical operation IDs. Assert `permits == 1`. Reject stale review and a failed audit write.
- [ ] Run `go test -race -count=1 ./internal/factory/capability ./internal/httpx -run 'TestProvider|TestRedeem'`. Expect FAIL on the missing client.
- [ ] Add `(*Client).Execute(ctx context.Context, d capwire.Dispatch) (capwire.Result, error)`, `Observe(ctx context.Context, id string) (capwire.Result, error)` and `Cancel(ctx context.Context, id string) error`. Use fixed `POST /v1/operations`, `GET /v1/operations/{id}` and `POST /v1/operations/{id}/cancel`. Require exact peer identity, configured origin, no redirects, strict JSON, 32 KiB envelopes and the binding's smaller finding limit. Use `httpx.New` with a cloned TLS transport and `tlsreload.Config` for serving.
- [ ] Add `(*Coordinator).Redeem(ctx context.Context, peer string, d capwire.Dispatch) (capwire.Permit, error)` behind `POST /v1/capabilities/redeem` on a dedicated factory mTLS listener. Derive `peer` from the verified certificate. Load the grant and fresh facts, match each bound field, check expiry, approval, liveness and kill switch, then call `MoveCapability` with `reserve`. Only `Created == true` returns permission. Lost responses require reconciliation, never a second permit.
- [ ] Define `Permit{OperationID, LeaseUntil, Deadline, MaxResultBytes}`. Set `LeaseUntil` to the earlier of the grant deadline and `now.Add(30*time.Second)`. Repeat the test command. Expect PASS, including certificate rotation and refusal of stale peers.
- [ ] After the gate, commit `feat(factory): authenticate and reserve provider operations`.

### Task 2: Confine evidence and bound interrupted work

**Files:** Create `cp/coordinator.go`, `cp/recovery.go`, `cp/recovery_test.go`, `ref/go.mod`, `ref/go.sum`, `ref/service/{server.go,lease.go,journal.go,evidence.go,server_test.go}`. Modify `taskfile.yaml` to include the reference module's race tests in `check:static` so local checks and CI run them once.

**Interfaces:** In `cp/`, consume the three client calls from task 1 through a local `Provider` interface. Produce `(*Coordinator).Start(ctx context.Context, id string) error`, `Stop(ctx context.Context, id string) error` and `Recover(ctx context.Context) error`. The reference service exports `(*Server).Handler() http.Handler` and `Executor.Run(ctx context.Context, d capwire.Dispatch, p capwire.Permit) (capwire.Result, error)`.

- [ ] Write `TestCapabilityRecovery` for cancellation before dispatch, after reserve, after timeout and after a leader change. Assert `retryCalls == 0 && releases == 0` while unknown or on late success. Reject callbacks with the wrong peer, run or operation, a duplicate transition, or an earlier state.
- [ ] Write `TestPrivateLease`: advance a fake clock past 30 seconds during a partition. Assert `stopped && followUpCalls == 0` even while the SDK session remains valid. A duplicate operation cannot restart the worker. Check that expiry deletes private evidence and that snapshots omit it.
- [ ] Run `go test -race -count=1 ./internal/factory/capability -run TestCapabilityRecovery`. Expect FAIL on missing recovery methods. Create `ref/go.mod` as `github.com/Smana/maku/providers/reference` with `replace github.com/Smana/maku => ../..` and require `v0.0.0`. Run `go -C providers/reference test -race -count=1 ./service`. Expect FAIL on the missing handler.
- [ ] `Start` loads the grant by ID and reconstructs `Inputs` through `Recheck`. Match both digests before sending one opaque operation ID per call or job. The provider checks the local mapping digest and D1 ceiling, redeems, then starts a bounded worker. Return `running` without holding an HTTP request open for the job.
- [ ] Persist operation status in a provider-owned encrypted object store with conditional create and versioned updates. Key the journal by operation ID and pin the complete request digest. Reject changed duplicates. A retry reads status only. Use stable job names and mark a missing result after a crash `unknown`.
- [ ] For reads, run a private investigator with only the resolved operation and typed inputs. Start with a deterministic single-tool worker. Give it no repository, chat, writable workspace, direct provider credentials or shared model session. A future model can propose steps only within these same limits. Keep raw records in the provider's encrypted, access-logged evidence store, keyed by operation ID with mandatory expiry. Return only a validated finding or `held`.
- [ ] Add `POST /v1/capabilities/renew` with `(*Coordinator).Renew(ctx context.Context, peer, grantID, operationID string) (capwire.Permit, error)`. Recheck the active reservation and current rights every 10 seconds without extending the grant deadline or consuming another call. A failed audit store blocks renewal.
- [ ] `Stop` revokes the grant and cancels active IDs independently. Use a provider-side cancellation record to fence late starts. If the ledger is down, cancel from the active worker registry and deny renewals. The worker must enforce its own lease deadline even when the supervisor dies.
- [ ] Have a leader sweep `OpenCapabilities` in pages of 100 with a bounded worker pool. Reconcile `Observe` by ID, account for outcomes, and reject cross-run or stale transitions. Never dispatch a reservation twice. Repeat both test commands and `go -C providers/reference mod tidy -diff` after resolving dependencies. Expect PASS.
- [ ] After the gate, commit `feat(capabilities): stop disconnected jobs and reconcile outcomes`.

### Task 3: Implement the first cloud read on both providers

**Files:** Create `ref/diagnostics/{health.go,aws.go,gcp.go,health_test.go}`, `ref/config/{targets.go,targets_test.go}`. Update `ref/go.mod` and `ref/go.sum` with compatible pinned SDK versions. Keep these imports out of the root module.

**Interfaces:** Implement `Executor.Run` for `database.health`. Define `Sample{Resource, Minute, Maximum, Complete}` and `Health(sample Sample, resource string, threshold float64, now time.Time) (capwire.Finding, error)` in `ref/diagnostics/health.go`.

- [ ] Write `TestHealth`: at 14:07:12 UTC accept only the complete 14:06 bucket. With threshold 80, assert `atLimit.Status == "normal"` for 80 and `over.Status == "above_threshold"` for 81. Missing, partial, stale, non-finite, mixed-resource and wrong-project samples yield no finding. In `TestTargetIsolation`, assert `metricCalls == 0` for an unregistered resource, shared sandbox account or production role from staging.
- [ ] Run `go -C providers/reference test -race -count=1 ./diagnostics ./config`. Expect FAIL on the missing mapping and evaluator.
- [ ] Register immutable mappings with environment, account or project, resource, region, metric, period, threshold, evidence deadline, and allowed identity. Verify the effective principal and target against the registration before reading. Reject unknown arguments. Use a fixed metric query, no arbitrary filters. For AWS read `AWS/RDS` `DatabaseConnections` with a fixed DB instance dimension. For Cloud SQL for MySQL read `cloudsql.googleapis.com/database/network/connections` for the registered database. Use the maximum over the previous complete UTC minute. Hold missing data.
- [ ] Give each trusted provider its own Kubernetes service account. Use EKS Pod Identity or GKE workload federation through the platform's identity integration. Obtain the mapped short-lived role or service account for each execution. Keep identity bootstrap outside the general `httpx` client, which [refuses metadata addresses](../../../internal/httpx/client.go#L90). Neither agent gets this path.
- [ ] Record the effective identity and correlation ID. Disable automatic retries and pagination for the single-call read. Refuse other reads until a typed adapter and schema exist.
- [ ] Repeat the tests with fake SDK clients. Expect PASS, including `len(encodedFinding) <= 256`, an exact `status` enum and no database identifiers. Run `go -C providers/reference mod tidy` and stage the resulting module files.
- [ ] After the gate, commit `feat(providers): report a bounded database health finding`.

### Task 4: Run reviewed code in an isolated job

**Files:** Create `ref/validation/{job.go,inputs.go,job_test.go}`, `ref/deploy/{plan-job.yaml,validation-policy.yaml}` and `cp/approval.go` with `cp/approval_test.go`.

**Interfaces:** Consume `capwire.InputDigest` and `Dispatch`. Produce `capability.CheckApproval(g capwire.Grant, review capwire.Review, participants []string) error` with `Review` in `internal/capwire/operation.go` and `validation.BuildJob(d capwire.Dispatch, p capwire.Permit, t config.Target) (*batchv1.Job, error)`.

- [ ] Write `TestApprovalInputs` changing one field at a time: head SHA, backend, workspace, target, inputs, command, image, module or provider digest. Require rejection each time. Reject a requester, author or directing participant as sole production reviewer. In `TestValidationJob`, assert production integration tests and all apply commands return `job == nil`, while reviewed staging tests and independently reviewed production plans pass.
- [ ] Run `go test -race -count=1 ./internal/factory/capability -run TestApprovalInputs` and `go -C providers/reference test -race -count=1 ./validation`. Expect FAIL on missing interfaces.
- [ ] Verify current reviewer rights and stable human identity against the approved digest before `reserve`. Recompute the digest at the executor from the verified source archive, pinned dependency mirror, runner image, command, target and state selection. Refuse unverifiable inputs.
- [ ] Implement `Executor.Run` for `infra.plan` and `integration.test` with the trusted job template. Use a separate short-lived validation identity per environment and operation on both clouds. Never mount the supervisor identity. Block branch-supplied workflows, arbitrary flags, hooks, shared caches, inherited node credentials and apply permissions.
- [ ] Launch a disposable Job in the target's isolated namespace, or use an existing pipeline offering identical checks. Scope state reads and any required locking to that workspace. Allow only the required provider and state destinations, enforce a deadline, cancel on lease loss and clean up success or failure. Run integration tests only against allowed fixtures. Keep logs, state and plans private. Return `plan-status-v1` or `test-status-v1` with only `passed` or `failed` from the trusted supervisor.
- [ ] Repeat both commands. Expect PASS. Assert the same operation cannot start two jobs and a stopped job cannot publish output. Verify the rendered manifest with `yq` and the Kubernetes fake client.
- [ ] After the gate, commit `feat(providers): isolate pinned validation from coding runs`.

### Task 5: Wire trusted peers and prove network separation

**Files:** Create `ref/cmd/provider/main.go`, `ref/app/{run.go,run_test.go}`, `ref/deploy/{provider.yaml,network-policy.yaml}`, `internal/app/factory_capabilities.go` and its tests. Modify `internal/app/factory.go`, `charts/maku-factory/{values.yaml,values.schema.json,templates/deployment.yaml,templates/service.yaml,tests/render.sh}`, `charts/agent-factory/templates/factory-netpol.yaml` and `internal/runctl/{pod_test.go,netpol_test.go,substrate_egress_test.go}`.

**Interfaces:** `app.Run(ctx context.Context, args []string, out io.Writer) error` wires the reference binary. `(*Coordinator).Handler() http.Handler` serves redemption and renewal. Use `killswitch.Engaged(ctx, reader, namespace)` and `config.Live.Subscribe` for cancellations.

- [ ] Write `TestCapabilityIsolation`: reject a provider whose endpoint is reachable through ordinary agent egress. Assert no provider origin, IAM mount, metadata route, private transcript or grant is present in generated pod or Substrate configuration. Test missing client CA, cross-environment peer, worker shutdown and disabled charts. Add render assertions for provider-only inbound policy.
- [ ] Run `go test -race -count=1 ./internal/app ./internal/runctl -run TestCapability` and `go -C providers/reference test -race -count=1 ./app`. Expect FAIL before wiring.
- [ ] Wire the provider handler with scoped cloud clients, evidence storage and a lease supervisor. Wire the factory on a dedicated optional `:8084` mTLS listener with bounded headers, bodies, timeouts and graceful drain. Permit the provider and factory peers only. Keep model and cluster gateway audiences distinct.
- [ ] Register each trusted binding digest before accepting work. Queue cancellations outside the `Live.Subscribe` lock on withdrawal, stop or run termination. A failed refresh must deny new operations even when `Live.Current()` still serves an older snapshot.
- [ ] Run `task install:schemas` and stage updated schema copies. Repeat the two commands, `go -C providers/reference test -race -count=1 ./...` and `task chart:check`. Expect PASS, including an unconfigured installation with no new open port.
- [ ] After the gate, commit `feat(factory): isolate the capability provider trust path`.
