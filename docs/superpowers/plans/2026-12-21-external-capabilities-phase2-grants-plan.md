# External capabilities (v1), phase 2: Grants ledger and append-only audit

> **For agentic workers:** Implement task-by-task using TDD. Each commit requires `task check` exit 0.

**Goal:** Persist capability grants, serialize redemptions so each operation executes at most once, record append-only audit decisions in PostgreSQL, and expose the ledger strictly to the factory over `:8443` mTLS.

**Architecture:** The factory owns policy decisions and calls the broker's system API for atomic state transitions. `internal/store` alone speaks SQL, with separate RLS-protected tables and insert-only audit rows for `rooms_broker`.

**Tech Stack:** Go 1.27.5, `pgx`, Atlas, PostgreSQL with row-level security, `testcontainers-go`, TLS 1.3, stdlib `testing` and `httptest`.

**Spec:** [External capabilities](../specs/2026-12-21-external-capabilities-design.md), D3, D4, D9, D11, D13. Requires [phase 1](2026-12-21-external-capabilities-phase1-policy-plan.md). [Phase 3](2026-12-21-external-capabilities-phase3-providers-plan.md) consumes these calls. External audit outbox export is deferred to v2.

## Global Constraints

- Follow [AGENTS.md](../../../AGENTS.md): SPDX headers, parameterized SQL only, `go test -race -count=1`, `testcontainers-go` only in `internal/store`.
- Never widen `events` grants, reuse `approval_grants`, or store raw provider evidence, headers, or free-form provider error strings in the ledger.
- Distinguish reservation from remote completion: an unacknowledged dispatch becomes `unknown` until reconciled.

## Review Focus

1. Widening a previously enrolled `-v1` scope digest is rejected; operational threshold changes do not break existing versions (Task 1).
2. Fresh DB recovery does not lock out previously reviewed repository opt-ins (no `EnrolledAt <= ReviewedAt` clock gate) (Task 1).
3. Two workers racing on one operation ID or one target concurrency slot yield at most one winner (Task 2).
4. A late success after revocation cannot reopen authority or publish to the room (Tasks 2 & 3).

---

## File structure

| Task | State owner |
| --- | --- |
| 1 | `internal/capwire/lifecycle.go` and `internal/store/capabilities.go` own schema, enrollment, and proposals. |
| 2 | `internal/store/capability_moves.go` and `internal/store/capability_release.go` serialize transitions and verified room release. |
| 3 | `internal/bridgeapi/capabilities.go` and `internal/factory/rooms/capabilities.go` carry the factory-only `:8443` protocol. |

### Task 1: Isolate capability grants and append-only audit tables

**Files:** Create `internal/capwire/lifecycle.go`, `internal/store/{capabilities.go,capabilities_test.go}`, `internal/store/migrations/20261223120000_capabilities.sql`. Modify `internal/store/migrations/{kustomization.yaml,atlas.sum}`, `internal/store/retention.go`.

**Interfaces:** Produce `(*Store).EnrollCapability(ctx context.Context, id, scopeDigest string) error`, `(*Store).ProposeCapability(ctx context.Context, p capwire.Proposal) (capwire.Receipt, error)`, `(*Store).Capability(ctx context.Context, id string) (capwire.Record, error)`, and `(*Store).OpenCapabilities(ctx context.Context, after string, limit int) ([]capwire.Record, error)`.

- [ ] Write `TestCapabilityProposal` (and store unit tests): `ProposeCapability` is idempotent per `(issuer, subject, requestID)`, returns `ErrCapabilityConflict` on changed inputs under the same `requestID` or on a changed `scopeDigest` under an enrolled version ID, creates `active` for `preauthorized` and `pending` for `review`, and leaves `events` untouched.
- [ ] Verify DB role rules: `rooms_broker` has `SELECT, INSERT` only on `capability_versions` and `capability_audit` (no `UPDATE`/`DELETE`), RLS is enabled on all four tables, and `retention` purges only expired, resolved records while preserving version tombstones.
- [ ] Add migration creating `capability_versions`, `capability_grants`, `capability_operations`, and `capability_audit`, register in `kustomization.yaml`, re-hash with `atlas migrate hash --dir file://internal/store/migrations`, and run `task migrations`.

### Task 2: Serialize approvals, redemptions, cancellation, and verified finding release

**Files:** Create `internal/capwire/operation.go`, `internal/store/{capability_moves.go,capability_release.go,capability_moves_test.go}`.

**Interfaces:** Produce `(*Store).MoveCapability(ctx context.Context, m capwire.Move) (capwire.Receipt, error)` and `(*Store).ReleaseCapability(ctx context.Context, m capwire.Move, f capwire.Finding, sentence string) (capwire.Receipt, error)`.

- [ ] Write `TestCapabilityRace`, `TestCapabilityTransitions`, and `TestCapabilityConfirmationReplay`: concurrent `reserve` calls yield `winners == 1`; target concurrency limit is enforced with a transaction-scoped lock; reusing a human confirmation `requestID` on a different grant returns `ErrCapabilityConflict`; `revoke` before a late `complete` keeps `state == "revoked"` and blocks release; `unknown` keeps its budget charge and blocks fresh attempts on the same `(task, binding, target)` until reconciled.
- [ ] Implement `approve`, `deny`, `reserve`, `complete`, `unknown`, `reconcile`, `hold`, `revoke`, and `expire`.
- [ ] Implement `ReleaseCapability`: under the grant row lock, verify the grant is not revoked/expired, the operation succeeded with matching finding digest, the room is unsealed, and append one `capability_finding` event via `(*Store).appendTx` in the same transaction (idempotent per operation ID so duplicate deliveries append at most once).

### Task 3: Expose the capability ledger strictly to the factory over `:8443`

**Files:** Create `internal/bridgeapi/{capabilities.go,capabilities_test.go}`, `internal/factory/rooms/{capabilities.go,capabilities_test.go}`. Modify `internal/bridgeapi/server.go`, `internal/app/broker.go`, `internal/factory/rooms/contract_test.go`.

**Interfaces:** Register factory-only POST routes `/v1/capabilities/{enroll,propose,get,move,open,release}` on `:8443` and matching methods on `(*rooms.Client)`.

- [ ] Write `TestCapabilitySystemRoutes` and `TestCapabilityContract`: assert `403` for non-factory principals, `400` for unknown JSON fields or trailing JSON, `413` over 32 KiB, `409` on conflict, `503` on store failure, and `limit > 100` refusal. On `/v1/capabilities/release`, validate exact raw `findingBytes` length, SHA-256 digest, and `capwire.DecodeFinding` before invoking `ReleaseCapability`.
- [ ] Wire `s.Capabilities` on `bridgeapi.Server` (independent of merge-approval memory) and mirror methods in `rooms.Client` over verified TLS 1.3 with route-only trace spans.
- [ ] Run `go test -race -count=1 ./internal/bridgeapi ./internal/factory/rooms ./internal/app`.
