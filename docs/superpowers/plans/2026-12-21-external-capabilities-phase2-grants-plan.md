# External capabilities, phase 2: Grants and audit implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let one worker redeem an authorized operation exactly once in PostgreSQL, with durable evidence of the decision and a safe response to uncertain delivery.

**Architecture:** The factory owns decisions. It calls the broker's existing system API for atomic state transitions. The broker alone uses `internal/store`. A separate append-only audit stream keeps these records out of room history and merge approvals.

**Tech Stack:** Go 1.27.5, `pgx`, Atlas, PostgreSQL with row-level security, `testcontainers-go`, TLS 1.3, stdlib `testing` and `httptest`.

**Spec:** [External capabilities](../specs/2026-12-21-external-capabilities-design.md), D3, D4, D7, D9, D11, D13. Requires [phase 1](2026-12-21-external-capabilities-phase1-policy-plan.md). [Phase 3](2026-12-21-external-capabilities-phase3-providers-plan.md) consumes these calls.

## Global Constraints

- Follow [AGENTS.md](../../../AGENTS.md). Use Go SPDX headers, `go test -race -count=1`, and `testcontainers-go` only in `internal/store`. Each commit requires `task check` exit 0 and only its files staged.
- Never widen `events` access, reuse `approval_grants`, or put raw evidence, headers, or provider error text in a record. Parameterize SQL. Inject the clock.
- Distinguish claim ownership from remote execution. An unacknowledged dispatch is unresolved. Stop never depends on audit availability.

## Review Focus

1. A demoted replica cannot rebind an old capability ID after restart (task 1).
2. The same event ID from a different issuer cannot retrieve the first issuer's receipt (task 1).
3. A timeout after commit cannot authorize a second worker (task 2).
4. A late successful response cannot reopen a revoked grant (task 2).
5. A full export queue cannot block cancellation or discard an outcome (task 4).

---

## File structure

| Task | State owner |
| --- | --- |
| 1 | `internal/capwire` defines the lifecycle. `internal/store` holds bindings, requests, grants, operations, and audit records. |
| 2 | `internal/store` serializes reviews, redemption, cancellation, and outcomes. |
| 3 | `internal/bridgeapi` and `internal/factory/rooms` carry a factory-only protocol over `:8443`. |
| 4 | `internal/store` reserves export capacity. The broker runs a bounded exporter and retention sweep. |

### Task 1: Separate proposals from authority

**Files:** Create `internal/capwire/lifecycle.go`, `internal/store/capabilities.go`, `internal/store/capabilities_test.go`, and `internal/store/migrations/20261223120000_capabilities.sql`. Modify `internal/store/migrations/{kustomization.yaml,atlas.sum}`. Use a later UTC version if another migration has landed.

**Interfaces:** Consume `capwire.Grant` and `capwire.DefinitionDigest` from phase 1. Produce `(*Store).ProposeCapability(ctx context.Context, p capwire.Proposal) (capwire.Receipt, error)` and `(*Store).Capability(ctx context.Context, id string) (capwire.Record, error)`.

- [ ] In `TestCapabilityProposal`, use `open(t)` from `store_test.go`. For a reviewed operation assert `first.ID == replay.ID && !replay.Created`, `otherIssuer.ID != first.ID` and `first.State == "pending"`. Assert `errors.Is(err, ErrCapabilityConflict)` on changed inputs under one request ID or a stale replica rebinding an enrolled version after restart.
- [ ] Test both roles: the broker cannot update or delete audit rows, and retention cannot purge unresolved work. Assert `len(events) == 0` for a room range starting after the last ordinary event.
- [ ] Run `go test -race -count=1 ./internal/store -run TestCapabilityProposal`. Expect FAIL on the missing store methods.
- [ ] Define `Proposal{Grant, RequestID, Origin, BindingID, ReviewedMerge, ReviewedAt}`, `Receipt{ID, State, Version, Created}`, and `Record{Grant, Receipt, Reviewer, Operations}` with typed fields. Origin includes issuer, subject and human or event kind. Persist the class proof digest in scope. Store only IDs, limits, digests, times and closed codes. Generate opaque server IDs. Scope replay uniqueness by issuer, subject, kind and request ID. Compare the complete bound request excluding server-generated times on replay.
- [ ] Create `capability_versions`, `capability_grants`, `capability_operations`, `capability_audit` and `capability_exports`. Restrict grants by role and enable RLS on each. Keep versions and audit records insert-only for `rooms_broker`. Limit audit columns to D13 and index open operations by expiry.
- [ ] In `internal/store/retention.go`, let retention purge only expired, resolved records with no pending export. Keep version tombstones. Avoid cascades from room deletion.
- [ ] Add `(*Store).EnrollCapability(ctx context.Context, id, digest string) error`. Persist the first registration time. Reject a changed digest for the same version. On proposal, require matching enrollment before `ReviewedAt`. In one transaction append the decision and create `pending` for review or `active` for `preauthorized`. Refusals create an audit event only. Limit one active grant per request.
- [ ] Register the migration with `yq -i`. Run `atlas migrate hash --dir file://internal/store/migrations`, `task migrations`, then repeat the test. Expect PASS and exit 0.
- [ ] After the gate, commit `feat(store): isolate cloud grants from room approval memory`.

### Task 2: Make redemption and cancellation race safe

**Files:** Create `internal/store/capability_moves.go`, `capability_moves_test.go` beside it, and `internal/capwire/operation.go`.

**Interfaces:** Add `(*Store).MoveCapability(ctx context.Context, m capwire.Move) (capwire.Receipt, error)`. `Move` carries grant ID, expected version, action, actor, request ID, confirmation digest, operation ID, attempt ID, provider ID, input and policy digests, reason, correlation ID, outcome code, schema ID, finding digest and destination. `Receipt.Created` means this transaction won the transition. A new `reserve` is required for dispatch. Phase 3 also checks the independent stop record.

- [ ] Write `TestCapabilityRace` with two connections and a start barrier. Assert `winners == 1 && reservations == 1 && auditDecisions == 1`. Drop the response after commit, then assert `!replay.Created`. Repeat with two grants competing for one target slot.
- [ ] In `TestCapabilityTransitions`, revoke between reservation and a late success. Assert `state == "revoked" && releases == 0`. Inject an audit insert failure and assert `reservations == 0 && callsSpent == 0`.
- [ ] In `TestCapabilityConfirmationReplay`, reuse an actor's approval request ID on a different grant with equal inputs and version. Assert `errors.Is(err, ErrCapabilityConflict)` and no second decision. Repeat with a different operation or destination for release in phase 4.
- [ ] Run `go test -race -count=1 ./internal/store -run 'TestCapability(Race|Transitions|ConfirmationReplay)'`. Expect FAIL on `MoveCapability`.
- [ ] Implement `approve` and `deny` from `pending`, `reserve` from `active`, and `revoke` or `expire` from either. Record the approver and both approved digests. Reserve `release` for phase 4.
- [ ] Consume each human confirmation once across grants. In the transition transaction, enforce uniqueness by issuer, subject and request ID in the audit log. Store a digest of the full confirmed action, including the grant, operation and destination. Only an identical replay returns the original receipt with `Created == false`. Keep system moves idempotent by grant, action and operation ID.
- [ ] Serialize reservations by target using a transaction-scoped lock, then lock the grant and operation in that order. Compare inputs, provider, version, expiry and approval. Enforce both concurrency limits and the grant's call budget. Enforce operation ID uniqueness across grants. Block a fresh attempt for the same task, binding and target while a prior outcome is unknown.
- [ ] Record `complete` or `unknown` for a reserved ID, `reconcile` for an unresolved ID and `hold` for a withheld finding. Match provider, input digest and worker attempt ID. Reject conflicting terminal results. Store only the schema ID and SHA-256 of the exact finding bytes. A completed validation may report `failed` as its finding. An execution failure has no finding.
- [ ] Keep execution state separate from disclosure. An outcome can close a slot after revocation but cannot reactivate authority. `unknown` retains its charge and slot until a verified terminal observation. Never return spent call budget. Accept `release` only for a recorded success with a current grant and a checked finding. Expiry and revoke win over pending work. Repeated stops succeed without extra effects.
- [ ] Run `go test -race -count=1 ./internal/store -run TestCapability`. Expect PASS, including rollback and unresolved operations after reconnect.
- [ ] After the gate, commit `feat(store): serialize capability consumption and revocation`.

### Task 3: Connect the factory to the ledger

**Files:** Create `internal/bridgeapi/capabilities.go`, `internal/factory/rooms/capabilities.go` and their `_test.go` files. Modify `internal/store/capabilities.go`, `internal/bridgeapi/server.go:199-227`, `internal/app/broker.go` near the approval-memory wiring, and `internal/factory/rooms/contract_test.go`.

**Interfaces:** `(*rooms.Client).ProposeCapability`, `Capability`, `EnrollCapability` and `MoveCapability` match tasks 1 and 2 exactly. Add `OpenCapabilities(ctx context.Context, after string, limit int) ([]capwire.Record, error)` on the store and client for recovery and revocation. The broker owns a minimal consumer interface.

- [ ] Write `TestCapabilitySystemRoutes` and `TestCapabilityContract`. Assert `403` for another system principal, no access from an agent, `400` for an unknown field, `413` above 32 KiB, `409` for digest conflicts and `503` for uncertain writes. A factory caller can enroll, propose, approve, reserve, complete and revoke without enabling merge approval memory. Refuse `limit > 100`.
- [ ] Run `go test -race -count=1 ./internal/bridgeapi ./internal/factory/rooms -run TestCapability`. Expect FAIL with missing routes.
- [ ] Register bounded POST routes at `/v1/capabilities/{enroll,propose,get,move,open}` using separate literal paths. Follow `bridgeapi/grants.go` for authenticated factory identity and admission limits, independent of `s.Grants`. Use strict 32 KiB bodies, page open records by stable ID, cap replies at 4 MiB, and reject trailing JSON. Do not expose these routes on either MCP listener.
- [ ] Use `rooms.Client.do` over verified TLS, with route names only in spans. Never replay an ambiguous mutation as a new operation. `open` includes pending, active, unknown and unfinished revoked work. Enroll only from the factory's trusted catalog publisher after phase 3 verifies target readiness. Keep the ledger route distinct from the independent stop path.
- [ ] Run `go test -race -count=1 ./internal/bridgeapi ./internal/factory/rooms ./internal/store ./internal/app`. Expect PASS, including the existing grant contract.
- [ ] After the gate, commit `feat(broker): restrict the capability ledger to the factory`.

### Task 4: Bound delayed audit delivery

**Files:** Create `internal/store/capability_export.go`, `internal/app/capability_export.go`, `internal/metrics/capabilities.go` and matching tests. Modify `internal/store/{capabilities.go,capability_moves.go,retention.go}`, `internal/config/config.go`, `internal/app/broker.go` and `charts/agent-factory/templates/monitoring-rules.yaml`.

**Interfaces:** Consume the ledger transactions above. Produce `(*Store).CapabilityBatch(ctx context.Context, limit int) ([]capwire.AuditEvent, error)`, `(*Store).AckCapabilityEvents(ctx context.Context, ids []int64) error` and `(*capabilityExporter).Run(ctx context.Context) error`. Define `capwire.AuditEvent` in `internal/capwire/lifecycle.go` with D13 metadata and stable event ID.

- [ ] Write `TestCapabilityOutbox` and `TestCapabilityExport`. Simulate queue saturation and two exporters. Assert duplicate delivery keeps one event ID, `acked == persisted`, and new reservations fail before capacity runs out. Complete, revoke and stop under pressure. Prove retention skips unresolved events and pending exports, then purges only eligible expired rows.
- [ ] Run `go test -race -count=1 ./internal/store ./internal/app -run 'TestCapability(Outbox|Export)'`. Expect FAIL on missing delivery methods.
- [ ] In the same transaction as each audit event, enqueue its ID when export is enabled. Require positive capacity and retention. Reserve space for each outstanding operation's terminal, disclosure and cancellation records before admission. Coalesce duplicate state transitions. An unavailable store never yields a dispatch permit. Cancellation also has a provider path in phase 3.
- [ ] Run one owned worker per broker with cancellation and bounded backoff. Claim at most 100 event IDs with an expiring lease. Use `internal/httpx` to send IDs and closed metadata to the configured HTTPS sink. Acknowledge only durable acceptance. Retry with the same IDs.
- [ ] Export `maku_rooms_capability_export_pending` and `maku_rooms_capability_export_failures_total` without request labels. Alert on delivery failure or capacity refusal. Verify the alert rules with `task chart:check`.
- [ ] Repeat the test command. Expect PASS with exporter restart, exhaustion, storage outage and cancellation. Run `task migrations` before the gate.
- [ ] After the gate, commit `feat(audit): preserve outcomes when cloud audit export stalls`.
