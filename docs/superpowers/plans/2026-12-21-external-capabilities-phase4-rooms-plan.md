# External capabilities, phase 4: Room actions and evidence release implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let a verified developer or a registered event request a check and share only a permitted finding with the room.

**Architecture:** Route human actions through the broker to the factory. Keep automated intake separate. Release typed results through a single broker transaction. The browser shows the allowed actions but never decides who may use them.

**Tech Stack:** Go 1.27.5, `httptest`, PostgreSQL, vanilla TypeScript, Vitest, `jsdom`, Helm, k3d, Hugo.

**Spec:** [External capabilities](../specs/2026-12-21-external-capabilities-design.md), D1 to D13. Requires [phase 1](2026-12-21-external-capabilities-phase1-policy-plan.md), [phase 2](2026-12-21-external-capabilities-phase2-grants-plan.md) and [phase 3](2026-12-21-external-capabilities-phase3-providers-plan.md).

## Global Constraints

- Follow [AGENTS.md](../../../AGENTS.md). Use SPDX headers, stdlib Go tests with `-race -count=1`, `testcontainers-go` only in `internal/store`, and `task check` exit 0 before each scoped commit.
- A room driver, owner, approver, or repository writer has no implicit cloud rights. Server-side checks apply even on direct HTTP calls. Chat and the coding harness may suggest work only.
- Never pass raw evidence to the broker or factory. Never store an evidence link in the room. Keep diagnostics private and use fixed status messages in shared views.
- Use `textContent` and `web/src/app.css` design variables. Rebuild and stage `internal/humanapi/ui/dist/` after UI changes.

## Review Focus

1. A second login for the requester must not satisfy the independent review check (task 1).
2. A copied confirmation from another room or a stale tab cannot authorize a different action (task 2).
3. A valid event signed by the wrong workload must fail. Retries require a fresh verified event (task 2).
4. A valid result for another audience, a duplicate JSON field, or unexpected free text must remain private (task 3).
5. A driver handoff during an in-flight UI request must not show private controls to the next user (task 4).

---

## File structure

| Task | Files and responsibility |
| --- | --- |
| 1 | `internal/factory/capability` assembles current facts. `internal/factory/api` owns decisions. |
| 2 | `internal/humanapi` and `internal/runrequest` bind the human request. `internal/factory/api` handles automation. |
| 3 | `internal/capwire`, `internal/store`, and `internal/bridgeapi` enforce disclosure. The reference service holds the evidence. |
| 4 | `web/src` renders actions and safe findings. |
| 5 | `hack/e2e-stub`, `hack/e2e`, and `website/content/docs` cover rollout and operator drills. |

### Task 1: Derive live facts and verify approval

**Files:** Create `internal/factory/capability/facts.go`, `internal/app/factory_capability_facts.go`, `internal/factory/api/capabilities.go`, `internal/capwire/actions.go` and adjacent Go tests. Modify `internal/factory/api/server.go:249-311` and `internal/app/factory.go`.

**Interfaces:** Consume `capability.Resolve`, `CheckApproval`, `Coordinator.Start`, `Coordinator.Stop`, `repoConns.ReviewedCapabilities` and the phase 2 ledger. Produce `(*Server).capabilityAction(w http.ResponseWriter, r *http.Request)` and `(*Resolver).Current(ctx context.Context, subject capwire.Subject, scope capwire.Scope) (Facts, error)` in the factory API and capability packages respectively.

- [ ] Write `TestCapabilityAdmission` using a fake client and verified human fixtures. Assert `403` for a lost group or direct CLI call, `404` for an unreadable room, `409` on revision drift and `503` for unavailable facts. Deny a second account for the same human, anyone who directed the change and any unverifiable production reviewer. Require `starts == 0` for pending review and `starts == 1` after valid approval.
- [ ] Run `go test -race -count=1 ./internal/factory/{api,capability} ./internal/app -run TestCapability`. Expect FAIL for missing routes.
- [ ] Introduce `capwire.Action{Kind, RequestID, Room, Run, BindingID, GrantID, OperationID, InputDigest, PolicyDigest, FindingDigest, Version}` and `capwire.View{Actions, State, Receipt, Preview}`. Use lower camel case. `POST /v1/tasks/{task}/capabilities` accepts only `list`, `preview`, `request`, `approve`, `reject`, `stop`, `inspect` and `release`. Limit strict JSON to 32 KiB. Map `reject` to the ledger's `deny`.
- [ ] Require the authenticated broker peer and verify the forwarded human independently. [Authenticate](../../../internal/factory/api/authn.go#L88) accepts multiple clients. Require the configured web client, a human principal and `!p.Sponsored`. Refuse user-supplied identity and target fields. Keep this route disabled until the broker transport in task 2 is configured.
- [ ] Read the live Task, room and run by UID. Check `Status.RoomRef`, `Status.Runs[].ID`, repository, admission class, unsealed state, `runwatch.Run.Live()` and `killswitch.Engaged`. Use fresh repository and room access plus `Membership(ctx context.Context, subject capwire.Subject) (capwire.Subject, error)` for current issuer groups. Require these checks for administrators too.
- [ ] Implement `(*Resolver).Recheck(ctx context.Context, g capwire.Grant) (capwire.Inputs, error)` with `Current` and `Resolve`. Verify the active platform revision against its source, the reviewed repository file and both digests at dispatch, renewal, resume and release. Return the reconstructed inputs without extending expiry. A stale local snapshot is insufficient.
- [ ] Resolve reviewers and participants to stable person IDs from linked accounts, forge authorship, request and steering records. Missing attribution blocks independent review. Match the ledger's expected version. Only a newly active receipt starts work. Give stop its own authorization check so a failed policy read cannot prevent cancellation.
- [ ] Repeat the test command. Expect PASS for Alice, the independent reviewer, Bob and a revoked principal. Then run `go test -race -count=1 ./internal/factory/api ./internal/app`.
- [ ] After the gate, commit `feat(factory): admit only verified capability actions`.

### Task 2: Separate the two trusted request origins

**Files:** Create `internal/humanapi/capabilities.go`, `internal/runrequest/capabilities.go`, `internal/factory/api/capability_events.go`, `internal/factory/api/capability_preview.go` and matching tests. Modify `internal/humanapi/server.go:483`, `internal/app/{broker.go,factory.go}`, `internal/factory/api/{serve.go,server.go,capabilities.go}` and `internal/capwire/actions.go`.

**Interfaces:** Consume task 1's wire values. Produce `(*Server).capabilityRoutes(mux *http.ServeMux)` in `humanapi`, `(Factory).Capability(ctx context.Context, access, task string, a capwire.Action) (capwire.View, error)` in `runrequest`, and `(*Server).capabilityEvent(w http.ResponseWriter, r *http.Request)` in the factory API.

- [ ] Write `TestCapabilityOrigin` for cross-origin posts, CLI, MCP, Slack, forged forwarded identity, expired form, copied confirmation and a queued note. Expect `starts == 0`. In `TestCapabilityEvent`, reject a mismatched workload and a stale event. For two deliveries across replicas assert `first.ID == replay.ID && starts == 1`. A fresh verified event may retry only after reconciliation.
- [ ] Run `go test -race -count=1 ./internal/humanapi ./internal/runrequest ./internal/factory/api -run 'TestCapability(Origin|Event)'`. Expect FAIL before registration.
- [ ] Implement `POST /api/rooms/{id}/capabilities` with `noMCPApproval`, the same-origin web guard in `policyWriter`, `readRoom` and a server-resolved task. Forward the original access proof via `runrequest.Factory` over mTLS. Validate the broker's client certificate on this route. Keep the other factory clients independent.
- [ ] Have the factory issue `Preview{RequestID, Kind, Scope, Inputs, ExpiresAt, Proof}`. Sign the action, actor, scope, version, digests, expiry and random request ID with a dedicated mounted signing key shared by factory replicas. Expire at the earlier of five minutes or grant expiry.
- [ ] Require the returned `Action.Proof` for requests, approvals and manual releases. Verify against freshly resolved values. Consume the request ID through the phase 2 transaction so identical repeats only return status. In `TestCapabilityOrigin`, confirm a second replica accepts the same valid proof only for its original action.
- [ ] On `POST /v1/capability-events`, require an allowlisted, authenticated system workload with a dedicated audience. Match issuer, subject, event type, resource key, unique ID and timestamp within five minutes. Bind to a verified task and run. Derive the target from the registered mapping, not the body. Use the ledger replay key. Accept only explicitly pre-authorized operations, never reviews or human impersonation.
- [ ] Repeat both focused tests. Expect PASS. Confirm the coding MCP tool list and Slack commands contain no grant, approval or release verb.
- [ ] After the gate, commit `feat(rooms): verify user intent and isolate automated intake`.

### Task 3: Release only a bounded finding

**Files:** Create `internal/capwire/finding.go`, `internal/store/capability_release.go`, `internal/bridgeapi/capability_release.go`, `providers/reference/service/review.go` and matching tests. Modify `internal/factory/rooms/capabilities.go`, `internal/factory/capability/coordinator.go`, `internal/bridgeapi/server.go`, `internal/envelope/{envelope.go,payloads.go}` and `internal/chat/slack/webhooks_test.go`.

**Interfaces:** Produce `capwire.DecodeFinding(schema string, raw []byte, limit int) (capwire.Finding, error)` and `(*Store).ReleaseCapability(ctx context.Context, m capwire.Move, f capwire.Finding) (capwire.Receipt, error)`. Expose the latter via the phase 2 factory-only client and `POST /v1/capabilities/release`.

- [ ] Write `TestCapabilityDisclosure` using a unique marker in every private field. Reject duplicate keys, extra fields, wrong case, a second JSON value, 257 bytes for the payments binding, provider prose, the wrong schema and arbitrary strings. Assert `sharedCount == 1` only for a valid result and authorized destination, even after duplicate delivery. Reject stale approvals, closed rooms and destination drift.
- [ ] Assert `!strings.Contains(output, marker)` for each shared event, message, log, metric, trace, brief, memory, snapshot, Slack and forge output. With a valid room finding assert `slackPosts == 0 && forgePosts == 0` unless both destinations have their own policy.
- [ ] Run `go test -race -count=1 ./internal/{capwire,store,bridgeapi,chat/slack} -run TestCapabilityDisclosure`. Expect FAIL at the decoder or release method.
- [ ] Decode the original finding bytes at the provider and broker before converting to a struct. Accept only one `status` field with the D6 enum or the phase 3 plan/test enums. Render a fixed message from the validated code. Allow automatic release only for a binding's declared schema and audience.
- [ ] Keep exceptions in the provider's authenticated viewer. Check and audit inspection on every read. Require both inspection and release rights to select a permitted finding. Recheck the reviewed status and digest under the same rules. Never proxy the raw content through the room.
- [ ] Bind release to operation ID, verified peer, exact finding digest and destination. Withhold unless safe for future readers and permitted agent reuse. Verify the grant version and completed outcome, record release and use `(*Store).appendTx` in one transaction. Append one redacted, broker-stamped finding. Reject generic `MoveCapability` releases and agent-authored copies of the event type.
- [ ] Deny other destinations by default. Run `go test -race -count=1 ./internal/{capwire,store,bridgeapi,envelope,mcp,brief,chat/slack,webhook}` and `go -C providers/reference test -race -count=1 ./service`. Expect PASS and zero unauthorized copies.
- [ ] After the gate, commit `feat(rooms): release verified findings to authorized audiences`.

### Task 4: Make the room controls match the caller

**Files:** Create `web/src/room-capabilities.ts`, `web/test/room-capabilities.test.ts`. Modify `web/src/api.ts`, `web/src/room.ts` (`mountRoom`), `web/src/app.css`, and `web/test/room.test.ts`. Regenerate `internal/humanapi/ui/dist/`.

**Interfaces:** Consume `capwire.View` and `Action` as matching TypeScript types in `api.ts`. Produce `capability(room: string, action: CapabilityAction, signal: AbortSignal): Promise<CapabilityView>` and `mountCapabilities(root: HTMLElement, room: string): () => void`.

- [ ] Write `it('drops a late preview after handoff')` with a delayed fetch. Assert the new user sees neither target nor previous controls. Verify `expect(requests).toHaveLength(0)` for privileged submissions on page load or a chat proposal. Two rapid confirmations send one request. A stale review requires another preview.
- [ ] Run `npm --prefix web test -- test/room-capabilities.test.ts`. Expect FAIL before the module exists.
- [ ] Render server-eligible actions only, using **Investigate database health** and **Request plan**. Show the precise target, inputs, revision, audience and review requirement before confirmation. Keep approval, evidence, release and stop controls distinct. Never embed raw evidence or private URLs in persisted room state. Cancel stale fetches on teardown, login change, driver handoff and run change. Re-fetch rights before each action.
- [ ] Run `task ui:test`, then `task ui:build`. Stage the generated bundle. Run `task ui:check`. Expect PASS and no bundle drift.
- [ ] After the gate, commit `feat(web): show only eligible cloud actions in a room`.

### Task 5: Prove the boundary before enrollment

**Files:** Create `hack/e2e/capabilities.sh`, `hack/e2e-stub/capabilities.go`, `hack/e2e-stub/capabilities_test.go`, `website/content/docs/install/external-capabilities.md`. Modify `hack/e2e-stub/{personas.go,server.go}`, `taskfile.yaml`, `website/content/docs/{concepts/security.md,reference/config.md,reference/api.md,operate/failures.md}`.

**Interfaces:** Add `task chart:capabilities:k3d` following `chart:multiplayer:k3d`. The fake provider uses phase 3's protocol and counts dispatches by operation ID. Expose no cloud credentials in the test cluster.

- [ ] Write `TestCapabilityDrill` and a shell drill spanning the acceptance table. Assert `aliceCalls == 1 && forgedCalls == 0 && bobCalls == 0` across handoff, replay, fork and retry. Check for one generic denial and no private marker in retained history. Inject revoked access, storage failure before and after dispatch, exporter backlog, a new commit, a provider timeout and a late response.
- [ ] Run `go test -race -count=1 ./hack/e2e-stub -run TestCapabilityDrill`. Expect FAIL before the stub implements the scenarios.
- [ ] Wire the test provider and isolated k3d task. Verify the disposable context before cluster changes. Exercise both runtime policy renderers and the full broker, factory and provider path. Include a configuration upgrade with no opt-in and a rollback after removing both declarations. Publish the approved draw.io sources in `website/static/images/diagrams/`, export with `task site:diagrams`, and link the SVGs from the install page.
- [ ] Run `task chart:capabilities:k3d`, `task docs` and `task site:check`. Expect PASS for all drill assertions and both documentation checks.
- [ ] In authorized disposable AWS and Google Cloud targets, compare actor, operation, target and correlation IDs with provider audit records. Verify that revocation ends renewal, private evidence expires and the apply identity cannot be used. Require recorded results from both before production enrollment.
- [ ] After the gate, commit `test(capabilities): exercise multiplayer access and failure recovery`.
