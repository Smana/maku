# External capabilities (v1), phase 4: Room UX, Needs you, and rollout

> **For agentic workers:** Implement task-by-task using TDD. Each commit requires `task check` exit 0.

**Goal:** Let a verified developer run a pre-authorized cloud diagnostic in one click from a room, route any reviewed capability through Maku's unified **Needs you** inbox and Slack link, fold released findings into `summary/v1`, and prove every trust boundary end to end.

**Architecture:** Human web actions flow `web UI -> maku-broker (/api/rooms/{id}/capabilities, same-origin + noMCPApproval) -> maku-factory (/v1/tasks/{task}/capabilities over mTLS)`. Pending approvals surface in the existing `Needs you` feed (`web/src/needs.ts`, `maku needs`, Slack `needs_you` deep link), and released findings enter the room log as a `capability_finding` event folded into `summary/v1`. Existing task stop also cancels active capability grants.

**Tech Stack:** Go 1.27.5, `httptest`, vanilla TypeScript, Vitest, `jsdom`, Helm, Hugo.

**Spec:** [External capabilities](../specs/2026-12-21-external-capabilities-design.md), D1 to D13 (v1). Requires [phase 1](2026-12-21-external-capabilities-phase1-policy-plan.md), [phase 2](2026-12-21-external-capabilities-phase2-grants-plan.md), and [phase 3](2026-12-21-external-capabilities-phase3-providers-plan.md).

## Global Constraints

- Follow [AGENTS.md](../../../AGENTS.md): SPDX headers, `go test -race -count=1`, `textContent` only in web UI, rebuild and commit `internal/humanapi/ui/dist/`.
- Server checks apply on every request; room ownership, repo write access, chat, CLI, and MCP grant no cloud rights.
- Never leak hidden targets to unauthorized callers; always give *eligible* callers plain, actionable status text.

## Review Focus

1. Pre-authorized zero-input checks run in one click while still submitting a signed preview bound to actor, room UID, scope digest, and expiry (Tasks 1 & 4).
2. Pending capability reviews appear in **Needs you** (`needs.ts`, `maku needs`, Slack link) and disappear once decided (Tasks 3 & 4).
3. Released findings appear in `summary/v1`, `maku status`, and the room stream with zero raw markers leaked anywhere (Tasks 3 & 5).
4. Driver handoff or login change drops in-flight UI fetches and never shows the previous user's controls (Task 4).

---

## File structure

| Task | Files and responsibility |
| --- | --- |
| 1 | `internal/factory/capability/facts.go`, `internal/factory/api/{capabilities.go,capability_preview.go}`, `internal/capwire/actions.go` own live facts, signed previews, and verified admission. |
| 2 | `internal/humanapi/capabilities.go` and `internal/runrequest/capabilities.go` proxy same-origin web actions and cascade room stop to active grants. |
| 3 | `internal/envelope`, `internal/summary`, `internal/roomview`, and `internal/humanapi/needs.go` fold released findings into `summary/v1` and surface pending capability reviews in **Needs you**. |
| 4 | `web/src/{room-capabilities.ts,room.ts,needs.ts,api.ts,app.css}` renders one-click actions, progressive-disclosure reviews, plain disabled reasons, and rebuilt `internal/humanapi/ui/dist/`. |
| 5 | `internal/app/capability_e2e_test.go`, `internal/app/maku_repo_check.go`, and `website/content/docs/install/external-capabilities.md` prove multiplayer boundaries and document setup. |

### Task 1: Assemble live facts, signed previews, and verified factory admission

**Files:** Create `internal/capwire/actions.go`, `internal/factory/capability/facts.go`, `internal/app/factory_capability_facts.go`, `internal/factory/api/{capabilities.go,capability_preview.go,capabilities_test.go}`. Modify `internal/factory/api/server.go`, `internal/app/factory.go`.

**Interfaces:** `capwire.Action` (`list`, `request`, `approve`, `reject`, `stop`), `capwire.View` (eligible actions with pre-signed preview tokens + disabled reasons, active/pending grants, and plain summary text); `POST /v1/tasks/{task}/capabilities` and `GET /v1/capabilities/pending` (for the broker's **Needs you** aggregation).

- [ ] Write `TestCapabilityAdmission`: `list` returns eligible actions with pre-signed preview tokens for Alice (including plain disabled reasons when `maxCalls` is exhausted or an `unknown` check is reconciling), and an empty list for Bob (zero target disclosure). Reject direct CLI/MCP/sponsored callers (`403`), unreadable rooms (`404`), expired or tampered previews (`409`), and cross-grant confirmation swaps (`409`).
- [ ] Implement HMAC-SHA256 preview signing (mounted key shared by factory replicas, 5-minute TTL) binding `kind`, `issuer`, `subject`, `requestID`, full `Scope`, `inputDigest`, `scopeDigest`, `grantID`, `version`, `roomUID`, and `expiresAt`.
- [ ] On `request`: verify preview, persist via `ProposeCapability`, and immediately invoke `Coordinator.Start` when `preauthorized`. On `approve`: verify reviewer membership (`review` group) and distinct actor when required, transition via `MoveCapability(approve)`, and invoke `Coordinator.Start`. On `stop`: verify requester or admin/operator, invoke `Coordinator.Stop`.

### Task 2: Wire the broker same-origin route and cascade room stop

**Files:** Create `internal/humanapi/{capabilities.go,capabilities_test.go}`, `internal/runrequest/{capabilities.go,capabilities_test.go}`. Modify `internal/humanapi/server.go`, `internal/app/broker.go`, `internal/factory/api/acts.go`.

- [ ] Write `TestCapabilityOrigin`: cross-origin requests, MCP tokens (`noMCPApproval`), CLI tokens, and Slack requests receive `403` with `starts == 0`. Stopping/cancelling a task via existing room stop also invokes `Coordinator.Stop` for any active grants of that task.
- [ ] Implement `POST /api/rooms/{id}/capabilities` in `humanapi` verifying web session, same-origin guard, `readRoom`, and server-resolved task ID, forwarding through `runrequest.Factory` over mTLS.

### Task 3: Fold findings into `summary/v1` and surface pending reviews in `Needs you`

**Files:** Modify `internal/envelope/{envelope.go,payloads.go}`, `internal/summary/{summary.go,fold.go,waiting.go}`, `internal/roomview/`, `internal/humanapi/needs.go`, `internal/chat/slack/webhooks_test.go`. Add tests beside each package.

- [ ] Write tests asserting: (a) a released `capability_finding` event renders in the room transcript, folds into `summary/v1` (`summary.Capabilities`), and appears in `maku status` / `roomview` without leaking any private marker; (b) a pending capability review surfaces as a `capability_approval` item in `/api/needs` (`maku needs`, room **Needs you** panel, and Slack `needs_you` deep-link `<room>#capability-<grantID>`) only for eligible reviewers; (c) agent-authored `capability_finding` events are rejected by `bridgeapi`.
- [ ] Add `EventCapabilityFinding` (`capability_finding`) payload (`bindingID`, `operation`, `targetLabel`, `status`, `sentence`) — broker/factory-system origin only — and integrate into `summary` and `needs`.

### Task 4: Render one-click room controls and unified `Needs you` cards

**Files:** Create `web/src/{room-capabilities.ts,../test/room-capabilities.test.ts}`. Modify `web/src/{api.ts,room.ts,needs.ts,summary.ts,app.css}` and `web/test/{room.test.ts,needs.test.ts}`. Rebuild `internal/humanapi/ui/dist/`.

- [ ] Write Vitest specs: (a) pre-authorized zero-input check renders a 1-line summary + **Investigate database health** button and submits the pre-signed preview in one click; (b) two rapid clicks send one request; (c) eligible caller sees plain disabled status when already used or reconciling; (d) pending review renders inside **Needs you** with a 3-line summary + collapsible `<details>` provenance and Approve/Reject buttons, anchored at `#capability-<grantID>`; (e) late fetch after driver handoff or login change is dropped and exposes no target or controls to the next user.
- [ ] Implement `room-capabilities.ts` using `textContent` and existing CSS tokens, hook into `mountRoom`, and run `task ui:test && task ui:build && task ui:check`.

### Task 5: End-to-end multiplayer boundary test, CLI check, and docs

**Files:** Create `internal/app/capability_e2e_test.go`, `website/content/docs/install/external-capabilities.md`. Modify `internal/app/maku_repo_check.go`, `website/content/docs/{concepts/security.md,reference/config.md,reference/api.md}`. Publish updated diagrams to `website/static/images/diagrams/`.

- [ ] Write `TestCapabilityEndToEnd` exercising the real broker, store/fake-ledger, factory API, coordinator, and `providers/reference` over mTLS: Alice runs a check in one click -> finding enters room log and `summary/v1` -> Bob takes over, sees no unauthorized targets, cannot redirect or replay -> raw marker absent from every shared output -> partition stops worker at 30 s lease -> stop cancels active check.
- [ ] Extend `maku repo check` to report capability opt-in validity clearly.
- [ ] Run `task check` and confirm exit 0.
