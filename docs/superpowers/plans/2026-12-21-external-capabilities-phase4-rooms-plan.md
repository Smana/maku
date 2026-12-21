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
- [ ] Introduce `capwire.Action{Kind, RequestID, Room, Run, BindingID, GrantID, OperationID, InputDigest, PolicyDigest, FindingDigest, Destination, Version, ExpiresAt, Proof}` and `capwire.View{Actions, State, Receipt, Preview}`. Use lower camel case. `POST /v1/tasks/{task}/capabilities` accepts only `list`, `preview`, `request`, `approve`, `reject`, `inspect` and `release`. Limit strict JSON to 32 KiB. Map `reject` to the ledger's `deny`.
- [ ] Require the authenticated broker peer and verify the forwarded human independently. [Authenticate](../../../internal/factory/api/authn.go#L88) accepts multiple clients. Require the configured web client, a human principal and `!p.Sponsored`. Refuse user-supplied identity and target fields. Keep this route disabled until the broker transport in task 2 is configured.
- [ ] Read the live Task, room and run by UID. Check `Status.RoomRef`, `Status.Runs[].ID`, repository, unsealed state, `runwatch.Run.Live()` and `killswitch.Engaged`. Supply the factory's `Status.CapabilityClass` proof to phase 1 for human requests. In `TestCapabilityAdmission`, deny an otherwise eligible human after triage overrides the submitted class. Assert `grants == 0`.
- [ ] Fetch current repository and room access plus `Membership(ctx context.Context, subject capwire.Subject) (capwire.Subject, error)` for issuer groups. Require these checks for administrators too. Verified events use the registered source mapping in task 2.
- [ ] Implement `(*Resolver).Recheck(ctx context.Context, g capwire.Grant) (capwire.Inputs, error)` with `Current` and `Resolve`. Verify the active platform revision against its source, the reviewed repository file and both digests at dispatch, renewal, resume and release. Return the reconstructed inputs without extending expiry. A stale local snapshot is insufficient.
- [ ] Resolve reviewers and participants to stable person IDs from linked accounts, forge authorship, request and steering records. Missing attribution blocks independent review. Match the ledger's expected version. Call `Coordinator.Register` before exposing a new pending or active grant. Only a newly active receipt with a live stop record starts work.
- [ ] Repeat the test command. Expect PASS for Alice, the independent reviewer, Bob and a revoked principal. Then run `go test -race -count=1 ./internal/factory/api ./internal/app`.
- [ ] After the gate, commit `feat(factory): admit only verified capability actions`.

### Task 2: Separate the two trusted request origins

**Files:** Create `internal/humanapi/{capabilities.go,capability_stop.go}`, `internal/runrequest/capabilities.go`, `internal/factory/api/{capability_events.go,capability_preview.go,capability_stop.go}` and matching tests. Modify `internal/humanapi/server.go:483`, `internal/app/{broker.go,factory.go}`, `internal/factory/api/{serve.go,server.go,capabilities.go}` and `internal/capwire/actions.go`.

For the stop path, add `internal/app/broker_stop.go` and `charts/maku/templates/broker-stop.yaml`. Modify `internal/app/broker_test.go`, `charts/maku/tests/render.sh` and `charts/agent-factory/templates/web-proxy.yaml`.

**Interfaces:** Consume task 1's wire values. Produce `(*Server).capabilityRoutes(mux *http.ServeMux)` in `humanapi`, `(Factory).Capability(ctx context.Context, access, task string, a capwire.Action) (capwire.View, error)` and `(Factory).StopCapability(ctx context.Context, access, grantID string) error` in `runrequest`. Add `(*Server).capabilityEvent(w http.ResponseWriter, r *http.Request)` and `(*Server).stopCapability(w http.ResponseWriter, r *http.Request)` in the factory API.

- [ ] Write `TestCapabilityOrigin` for cross-origin posts, CLI, MCP, Slack, forged forwarded identity, expired form, copied confirmation and a queued note. Expect `starts == 0`. In `TestCapabilityEvent`, reject a mismatched workload and a stale event. For two deliveries across replicas assert `first.ID == replay.ID && starts == 1`. A fresh verified event may retry only after reconciliation.
- [ ] In `TestCapabilityOrigin`, issue previews for A and submit on replica B. Swap the grant for approval and the operation for release while holding scope, digests and version constant. Also swap destination and finding digest independently. Assert `approvals == 0 && releases == 0`. Replay an identical valid confirmation and assert one transition.
- [ ] In `TestCapabilityStopRoute`, disable the room log, identity link store and ledger. A different replica accepts the original requester or a designated operator. For unattended work, only the operator qualifies. Refuse a new driver, unverified caller and sponsored principal. Assert `roomReads == 0 && ledgerReads == 0` before cancellation.
- [ ] Run `go test -race -count=1 ./internal/humanapi ./internal/runrequest ./internal/factory/api -run 'TestCapability(Origin|Event|StopRoute)'`. Expect FAIL before registration.
- [ ] Implement `POST /api/rooms/{id}/capabilities` with `noMCPApproval`, the same-origin web guard in `policyWriter`, `readRoom` and a server-resolved task. Forward the original access proof via `runrequest.Factory` over mTLS. Validate the broker's client certificate on this route. Keep the other factory clients independent.
- [ ] Issue `Preview{Action, Scope, Inputs}`. Sign a versioned canonical record of `Kind`, issuer, subject, random `RequestID`, full `Scope` (including audience and UIDs), `InputDigest`, `PolicyDigest`, `GrantID`, `Version`, `OperationID`, `Destination`, `FindingDigest` and `ExpiresAt`. Use a dedicated mounted signing key shared by factory replicas. Expire at the earlier of five minutes or grant expiry.
- [ ] Require `Action.Proof` on request, approval, rejection and manual release. Sign an empty grant ID and zero version only for a new request. Approval and rejection require the exact pending grant and version. Release also requires the exact operation and finding digest. Sign absent fields as explicit empty values. Bind the destination to the concrete room UID. Reject unexpected fields or mismatches against current records. Consume the request ID using phase 2's transaction.
- [ ] Route `POST /api/capabilities/{grantID}/stop` directly to `POST /v1/capabilities/{grantID}/stop` over broker mTLS. Both ends verify the unexpired human web identity. Require same-origin JSON at the broker. Use the issuer verifier directly, bypassing [database-backed principal checks](../../../internal/humanapi/server.go#L780), [readRoom](../../../internal/humanapi/gate.go#L66), preview and policy resolution. The only effect is cancellation.
- [ ] Serve that path alone from `maku-broker serve-stop` with its own Deployment and Service behind the authenticated web proxy. Its startup and readiness require verification keys and factory transport, never PostgreSQL. Restrict its peer identity to stop. Test `TestCapabilityStopStartup` and `task chart:check` with the feature on and off.
- [ ] Pass the verified actor to `Coordinator.Stop`. Match issuer and subject against the independent stop record or verify current `capabilityStopGroup` membership with the issuer. Only operators can stop unattended grants through this route. Return `202` after the durable mark, `503` if unconfirmed and a generic refusal for unknown or unauthorized IDs. Never return evidence or grant details.
- [ ] On `POST /v1/capability-events`, require an allowlisted, authenticated system workload with a dedicated audience. Match issuer, subject, event type, resource key, unique ID and timestamp within five minutes. Bind to a verified task and run. Derive the target from the registered mapping, not the body. Use the ledger replay key. Accept only explicitly pre-authorized operations, never reviews or human impersonation.
- [ ] Repeat the focused tests and run `go test -race -count=1 ./internal/app -run TestCapabilityStopStartup`. Expect PASS. Confirm the coding MCP tool list and Slack commands contain no grant, approval or release verb.
- [ ] After the gate, commit `feat(rooms): verify user intent and isolate automated intake`.

### Task 3: Release only a bounded finding

**Files:** Create `internal/store/capability_release.go`, `internal/bridgeapi/capability_release.go`, `providers/reference/service/review.go` and matching tests. Modify `internal/factory/rooms/capabilities.go`, `internal/factory/capability/coordinator.go`, `internal/bridgeapi/server.go`, `internal/envelope/{envelope.go,payloads.go}`, `internal/store/fork_test.go` and `internal/chat/slack/webhooks_test.go`. Add `internal/app/capability_disclosure_test.go`.

**Interfaces:** Use phase 3's `capwire.DecodeFinding`. Add `(*rooms.Client).ReleaseCapability(ctx context.Context, m capwire.Move, findingBytes []byte) (capwire.Receipt, error)` over factory-only `POST /v1/capabilities/release`. The broker passes the validated status and matching digest to `(*Store).ReleaseCapability(ctx context.Context, m capwire.Move, f capwire.Finding) (capwire.Receipt, error)`.

- [ ] Write `TestCapabilityDisclosure` using a unique marker in every private field. Reject duplicate keys, extra fields, wrong case, a second JSON value, 257 bytes for the payments binding, provider prose, the wrong schema and arbitrary strings. Assert `sharedCount == 1` only for a valid result and authorized destination, even after duplicate delivery. Reject stale approvals, closed rooms and destination drift.
- [ ] Assert `!strings.Contains(output, marker)` for each shared event, message, log, metric, trace, brief, memory, snapshot, Slack and forge output. With a valid room finding assert `slackPosts == 0 && forgePosts == 0` unless both destinations have their own policy.
- [ ] In `TestCapabilityDisclosureWire`, run a fake provider through the real factory client and broker handler. Confirm `bytes.Equal(sent, received)` for valid whitespace. Send duplicate keys and a 257-byte representation that shrinks below 256 on re-encoding. Assert `sharedCount == 0` for each, even with a matching digest. Reject a changed byte under an old digest.
- [ ] In `TestCapabilityDisclosureAudience`, use a **valid** status. Simulate a non-repository admin, sponsored watcher, agent, retained reader and fork. If any class is missing from policy, assert `roomEvents == 0 && forkEvents == 0`. For `room-history-v1`, verify one event and the authorized inherited copy. Repeat phase 2's substitution case on the release transaction.
- [ ] Run `go test -race -count=1 ./internal/{app,store,bridgeapi,chat/slack} -run TestCapabilityDisclosure`. Expect FAIL at the release method.
- [ ] Forward phase 3's `FindingBytes` unchanged. At the broker, load the expected schema, limit and digest from the grant and recorded outcome. Check length before parsing, recompute the digest and call `DecodeFinding` before constructing the store request. Only a fixed sentence derived from the allowed enum enters the log.
- [ ] Require `room-history-v1` for the complete D6 audience, including current and future administrative, sponsored, agent, retained and fork access. Check the full readership policy rather than enumerating today's members. Withhold on a narrower or unknown policy. No new reader class inherits a prior audience version without review.
- [ ] Keep exceptions in the provider's authenticated viewer. Check and audit inspection on every read. Require both inspection and release rights to select a permitted finding. Recheck the reviewed status and digest under the same rules. Never proxy the raw content through the room.
- [ ] Bind release to grant, operation, verified peer, finding digest and destination. Require a fresh `CheckActive` before publication, including after recovery. Under the grant lock, verify version, recorded success and digest, consume the confirmation for manual release and append one redacted event with `(*Store).appendTx` in the same transaction. Reject generic `MoveCapability` releases and agent-authored copies of the event type.
- [ ] Deny other destinations by default. Run `go test -race -count=1 ./internal/{app,capwire,store,bridgeapi,envelope,mcp,brief,chat/slack,webhook}` and `go -C providers/reference test -race -count=1 ./service`. Expect PASS and zero unauthorized copies.
- [ ] After the gate, commit `feat(rooms): release verified findings to authorized audiences`.

### Task 4: Make the room controls match the caller

**Files:** Create `web/src/room-capabilities.ts`, `web/test/room-capabilities.test.ts`. Modify `web/src/api.ts`, `web/src/room.ts` (`mountRoom`), `web/src/app.css`, and `web/test/room.test.ts`. Regenerate `internal/humanapi/ui/dist/`.

**Interfaces:** Consume `capwire.View` and `Action` as matching TypeScript types in `api.ts`. Produce `capability(room: string, action: CapabilityAction, signal: AbortSignal): Promise<CapabilityView>` and `mountCapabilities(root: HTMLElement, room: string): () => void`.

- [ ] Write `it('drops a late preview after handoff')` with a delayed fetch. Assert the new user sees neither target nor previous controls. Verify `expect(requests).toHaveLength(0)` for privileged submissions on page load or a chat proposal. Two rapid confirmations send one request. A stale review requires another preview.
- [ ] Run `npm --prefix web test -- test/room-capabilities.test.ts`. Expect FAIL before the module exists.
- [ ] Render server-eligible actions only, using **Investigate database health** and **Request plan**. Show target, inputs, revision, full audience and review requirement. Submit the exact preview action. Keep approval, evidence, release and stop controls distinct. Never persist private URLs or evidence in room state. Cancel stale fetches on teardown, login change, driver handoff and run change.
- [ ] Send stop directly with the grant ID from the caller's private receipt, even when refreshing the room fails. Test `it('can stop during a room outage')`: the only request is task 2's stop endpoint. Distinguish cancellation requested from worker termination.
- [ ] Run `task ui:test`, then `task ui:build`. Stage the generated bundle. Run `task ui:check`. Expect PASS and no bundle drift.
- [ ] After the gate, commit `feat(web): show only eligible cloud actions in a room`.

### Task 5: Prove the boundary before enrollment

**Files:** Create `hack/e2e/capabilities.sh`, `hack/e2e-stub/capabilities.go`, `hack/e2e-stub/capabilities_test.go`, `website/content/docs/install/external-capabilities.md`. Modify `hack/e2e-stub/{personas.go,server.go}`, `taskfile.yaml`, `website/content/docs/{concepts/security.md,reference/config.md,reference/api.md,operate/failures.md}`.

**Interfaces:** Add `task chart:capabilities:k3d` following `chart:multiplayer:k3d`. The fake provider uses phase 3's protocol and counts dispatches by operation ID. Expose no cloud credentials in the test cluster.

- [ ] Write `TestCapabilityDrill` and a shell drill spanning the acceptance table. Assert `aliceCalls == 1 && forgedCalls == 0 && bobCalls == 0` across handoff, replay, fork and retry. Check for one generic denial and no private marker in retained history. Inject revoked access, storage failure before and after dispatch, exporter backlog, a new commit, a provider timeout and a late response.
- [ ] Reserve on replica A, cut PostgreSQL and wait for ordinary broker readiness to fail. Stop through the authenticated web proxy and different replicas. Restore storage before the 30-second lease expires. Assert `renewalsAfterStop == 0 && lateReleases == 0`, one durable stop and one reconciled outcome. Repeat with an unreachable provider and verify local lease expiry.
- [ ] Run `go test -race -count=1 ./hack/e2e-stub -run TestCapabilityDrill`. Expect FAIL before the stub implements the scenarios.
- [ ] Wire the test provider and isolated k3d task. Verify the disposable context before cluster changes. Exercise both runtime policy renderers and the full broker, factory and provider path. Include a configuration upgrade with no opt-in and a rollback after removing both declarations. Publish the approved draw.io sources in `website/static/images/diagrams/`, export with `task site:diagrams`, and link the SVGs from the install page.
- [ ] Run `task chart:capabilities:k3d`, `task docs` and `task site:check`. Expect PASS for all drill assertions and both documentation checks.
- [ ] On disposable AWS and Google Cloud targets, interrupt a running job and force a replacement. Assert one authenticated command attempt and no automatic restart. Match **each** permitted in-job cloud and state API call to an independent audit record by operation, worker identity, target and provider request ID. Remove one API's coverage and prove enrollment fails.
- [ ] Verify that revocation ends renewal, private evidence expires and the apply identity cannot be used. Require recorded results from both clouds before production enrollment.
- [ ] After the gate, commit `test(capabilities): exercise multiplayer access and failure recovery`.
