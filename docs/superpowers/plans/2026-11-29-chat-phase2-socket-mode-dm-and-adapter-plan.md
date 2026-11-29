# First-Class Chat Phase 2 — `internal/chat` Core, Slack v5 Socket Mode, DM Cockpit, App Home & Zero-K8s Adapter

> **For agentic workers:** Depends on Phase 1 merged (`chat_threads`, `/api/chat/verify`, `/api/chat/threads`, `/api/chat/repos`, `human.chat`). Follow TDD strictly (failing test first, minimal implementation, `-race` pass, clean commit).

**Goal:** Refactor `internal/slackapp` into a clean provider-agnostic `internal/chat` core + `internal/chat/slack` v5 adapter featuring zero-ingress **Socket Mode** (default), hardened **Events API** (zero `signing-secret` in adapter), broker-backed Postgres threads (removing all Kubernetes API/ConfigMap dependencies from `maku-slack`), 1:1 DM cockpit with dynamic repository discovery, optional read-only team-channel feed, Slack App Home dashboard, and author-isolation/PR-link/multi-issue parity fixes.

**Architecture:**
- `internal/chat`: domain types, `Provider` interface, proposal state machine, author-only confirm state with `textHash`, broker `/api/chat/threads` client, Standard Webhooks projector + optional DM feed. Imports **zero** Slack SDK or Kubernetes packages.
- `internal/chat/slack`: Block Kit rendering, Socket Mode WSS client (`apps.connections.open` + `github.com/coder/websocket`), Events API HTTP handler (edge check via `POST /api/chat/verify` + raw signed body forwarding), and `app_home_opened` App Home dashboard.
- `cmd/maku-slack` & `internal/app/slackapp.go`: thin wiring with **zero** `k8s.io/*` or `sigs.k8s.io/controller-runtime` dependencies.

**Tech Stack:** Go 1.24+, `github.com/coder/websocket` (already in `go.mod`), `internal/httpx`, stdlib `testing` + `httptest`, Helm 3 and `charts/maku-slack/tests/render.sh` (Task 8).

**Spec:** [`docs/superpowers/specs/2026-11-29-first-class-chat-and-slack-v5-design.md`](../specs/2026-11-29-first-class-chat-and-slack-v5-design.md) (§1.2, §2.2 item 5, §3.3, §4.1, §4.5, §4.6, §5, §6.2, and the [Review amendments](../specs/2026-11-29-first-class-chat-and-slack-v5-design.md#review-amendments-2026-11-29); closes Bugs #4, #6-adapter, #8; satisfies AC1-binary, AC2, AC3-filing, AC4-adapter, AC6, AC7, AC9-reads, AC11-partial, AC12-seam).

---

## Global Constraints

- **SPDX header** on every `.go` file (`// SPDX-License-Identifier: Apache-2.0`).
- **No Slack SDK or K8s imports in `internal/chat`**, and **zero K8s (`k8s.io/*`, `controller-runtime`) imports anywhere under `cmd/maku-slack`**.
- **One audited egress client (`internal/httpx`)** for all outbound HTTP (Slack Web API, broker calls); tests use `httptest.Server.Client()`.
- **Bounded concurrency:** fixed worker pool (`sync.WaitGroup` / semaphore) for Socket Mode and webhook dispatch; never an unbounded goroutine per event.
- **Injectable clock** (`now func() time.Time`); no `time.Sleep` outside tests.
- **No secrets on argv; files read at use** (`botTokenFile`, `appTokenFile`, webhook secret). `signingSecretFile` MUST be rejected by `internal/chat/slack` config loader.
- **Never log user prompt text, DM text, tokens, or raw signatures** (`log/slog` injected).
- **Lint through `task lint`**; finish with `task check`. English conventional commits, no trailers.
- **One wire vocabulary, fixed by Phase 1** (spec §3.3): action strings are a closed set per kind on both transports (Phase 1 final review I4, `chatActions` in `internal/humanapi/chatproof.go`): `confirm:stop`, `confirm:answer`, `confirm:steer`, `confirm:amend`; `confirm:retry` and `confirm:retry_deeper` (never `retry:deeper`); `decide:approve` and `decide:deny` (no `confirm:decide`); `plan:approve`, `plan:revise`, `plan:split`; `split:accept`, `split:decline`; Task 0 adds `confirm:task`. Every signed click but `decide:*` carries `by` in its value and is held to `confirmTTL`, so the adapter writes `by` on every card it posts; a button's `value` is `{"room", "approval", "branch", "handoff", "planHash", "th", "by"}` with only the keys that apply; `th` comes from the helper in `internal/intent`, never a second implementation; a Confirm card is an in-thread message (never ephemeral) whose bound text sits in a `section` block with `block_id: maku_text` and `plain_text`.
- **Adapter metrics are the adapter's family:** `slack_*`, served as `maku_slack_*` by the adapter's own recorder. Nothing in this phase registers an instrument in the broker's `internal/metrics` set for something the adapter counts.
- **The chart moves with the loader.** `task chart:check` renders `charts/maku-slack` and loads its config with the adapter's strict loader (`charts/maku/tests/loadconfig slack-app`, called from `charts/maku-slack/tests/render.sh`). Changing the loader without the chart fails the gate, so Task 8 is in this phase, not Phase 4.

---

### Task 0: Broker Prerequisites the Adapter Is the First Caller Of

**Files:**
- Modify: `internal/humanapi/chatacts.go` (add `POST /api/chat/tasks`: the proof-verified filing of a confirmed `handoff` plan)
- Modify: `internal/humanapi/runcreate.go`, `internal/humanapi/handoff.go` (refuse `proof_required` when the caller is an `events` provider's principal and `on_behalf_of` is set)
- Modify: `internal/humanapi/chatproof.go` (the display binding, `by` and the card's age, if Phase 1 did not land them)
- Modify: the read tools in `internal/humanapi` (`rooms_list`, `needs_list`, `room_summary`, `room_status`, `room_changes`, `room_pr`: an internal room is a stub for a chat principal whose provider has `allowPrivateRepos: false`)
- Modify: `internal/humanapi/server.go`; tests beside each file
- Modify: `internal/app/broker.go` (native `human.chat` wiring Phase 1 left out, final review I1: build the `SlackLinker` and set `api.ChatLinks` / `api.LinkReader` from `human.chat.providers.slack`, not only from `human.slackLink`, so a native install's `onBehalfOf` resolves instead of answering `not_linked`; build `intent_classify` from `human.chat.intents` (`cfg.ChatIntents()`), not only `cfg.SlackIntents()`), and make the fields Phase 1 loads but never reads live: `providers.slack.linkRepository` (the link page's repository), `human.chat.intents.url`, `internalURL` / `internalAPIKeyFile`, `mode` (`on` / `shadow` / `off`) and the caps (`minConfidence`, `confirmTTL`, `maxInputChars`, `dailyCalls`, `perUserPerHour`, `retentionDays`). Once this lands, the deprecation warning (`legacyChatWarning`) and `upgrading.md` say when to move from `human.slack*` to `human.chat`

- [ ] **Step 1: Write failing tests**
  - `TestChatTasks_FilesStoredPlanFromSignedConfirm`: a signed `confirm:task` whose value binds `handoff` and `planHash` files the plan the broker stored, takes no title or text from the request, and inserts the `chat_threads` row from the verified channel, thread and user; a `maku_text` block that is not `<repository>: <stored plan title>` is refused; a replay is `409`. The route counts its answer through `ChatProof.settle(ctx, principal, kind, result)` (with the task kind it adds) as the other chat action routes do (`VerifyAction` counts only its own refusals), so a filed task adds exactly one `rooms_chat_proof_total{result="ok"}` and a route refusal counts as itself.
  - `TestRunCreate_EventsProviderRequiresProof`: on an `events` provider, `run_create` and the handoff start with a chat `on_behalf_of` are refused `proof_required`; a `socket` provider's principal and a principal that is no chat provider's (RunLore) file as before.
  - `TestChatReads_InternalRoomIsAStubWithoutLock3`: with `allowPrivateRepos: false`, every read tool answers an internal room as `{room, restricted: true, url}` with no title, repository, summary or diff; with it `true`, and for a principal that is no chat provider's, the answer is unchanged.
  - The Phase 1 proof tests for the display binding, `not_requester` and `confirm_expired`, if they are not on `main` yet.
  - `TestBroker_NativeHumanChatServesLinksAndClassifier`: a file with only `human.chat` (no `human.slack*`) serves `slack_link_code` and the link page with `linkRepository`, resolves a linked user's `onBehalfOf` on `/v1/tasks` and the act routes, and lists `intent_classify` with the `human.chat.intents` caps and mode.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/humanapi -run 'TestChatTasks|TestRunCreate_EventsProvider|TestChatReads|TestChatProof'`
- [ ] **Step 3: Implement the route, the two refusals and the stub**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/humanapi/... ./internal/app/...`
- [ ] **Step 5: Commit**
  `feat(broker): add proof-verified chat filing and restrict private-room reads from chat`

---

### Task 1: Provider-Agnostic `internal/chat` Core, Broker Thread Client & Confirm `textHash`

**Files:**
- Create: `internal/chat/types.go` (`ThreadRef`, `Actor`, `IncomingEvent`, `ActionClick`, `Message`, `Card`, `Button`, `RawProof`, `ConfirmPayload`)
- Create: `internal/chat/provider.go` (`Provider` interface)
- Create: `internal/chat/confirm.go` (10-min author-only pending confirm store; `th` from the helper in `internal/intent`, the one the broker uses: `internal/chat` never imports `internal/humanapi` and never reimplements the hash)
- Create: `internal/chat/threads.go` (`ThreadStore` interface + `BrokerThreadStore` calling `GET/PUT/PATCH /api/chat/threads`)
- Create: `internal/chat/broker.go` (`BrokerClient` calling `/mcp`, `/api/chat/verify`, `/api/chat/repos`, `/api/chat/*`)
- Create: `internal/chat/confirm_test.go`, `internal/chat/threads_test.go`, `internal/chat/broker_test.go`

- [ ] **Step 1: Write failing unit tests**
  - `TestConfirm_BindsAuthorTTLAndTextHash`: creating a confirm card returns a button payload in the spec's one shape (`room`, the target, `th`, `by`) where `th` is the `internal/intent` helper over the exact text that will be sent, and a card whose `maku_text` block is that same text; clicking after `confirmTTL` fails cleanly as expired; clicking by a different user ID is rejected without consuming the pending entry.
  - `TestBrokerThreadStore_UpsertLookupPatch`: against `httptest.NewTLSServer`, tests `Put`, `ByThread`, `ByRoom`, `Patch` with bearer token read at use.
  - `TestBrokerClient_ForwardsRawProof`: verifies Events API action requests send `rawBodyBase64` + headers verbatim; Socket Mode requests send `transport: "socket"` without `proof`, with the same `action` strings and the button's `value`.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/chat/...`
- [ ] **Step 3: Implement `types.go`, `provider.go`, `confirm.go`, `threads.go`, `broker.go`**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/chat/...`
- [ ] **Step 5: Commit**
  `feat(chat): add provider-agnostic chat core, broker thread client, and confirm textHash`

---

### Task 2: Author-Isolated Proposal Engine, DM Dynamic Repo Discovery & `wholePlans` Attribution

**Files:**
- Create: `internal/chat/proposal.go` (migrated & cleaned from `internal/slackapp/proposal.go` + `proposalaction.go`)
- Create: `internal/chat/proposal_test.go`

- [ ] **Step 1: Write failing tests (`internal/chat/proposal_test.go`)**
  - `TestProposal_IgnoresNonAuthorMention` (Bug #4): User A starts a proposal in thread T; User B `@mentions` the bot in thread T → proposal remains unchanged (`Author == User A`), User B receives ephemeral notice to open their own thread.
  - `TestProposal_DM_SingleEligibleRepo`: DM with no static `channels:` entry resolves 1 eligible repo via `GET /api/chat/repos`, skips repo gap question, uses DM `max_cost` ceiling (`min(workflowCeiling, principal.maxCostUSD)`), posts Confirm/Cancel card.
  - `TestProposal_DM_MultipleEligibleRepos`: DM with 3 eligible repos prompts with interactive selection / single gap question; private repo locked by `chat_private_repos_disabled` renders concise explanation pointing to Room UI.
  - `TestProposal_ConfirmBindsHandoffIDAndPlanHash`: Confirm button `value` embeds `handoff` and `planHash`, and the card's `maku_text` block is `<repository>: <plan title>`; clicking Confirm calls `POST /api/chat/tasks` (Task 0) on both transports, never `run_create`, and the broker writes the thread row (the adapter then patches only its presentation columns).
  - `TestProposal_WholePlansStampsAuthorOnSecondaryRooms` (Bug #8b): filing a 3-issue whole plan leaves all 3 rooms in `chat_threads` with `author_user_id` and `filer_user_id` set on issues 1, 2, and 3 (`is_dm` is the broker's, derived from the channel).
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/chat -run TestProposal`
- [ ] **Step 3: Implement `internal/chat/proposal.go`**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/chat/...`
- [ ] **Step 5: Commit**
  `feat(chat): enforce proposal author isolation, DM dynamic repo discovery, and wholePlans attribution`

---

### Task 3: Webhook Projector, Clickable PR Links, Socket Mode `forge.push` Fail-Closed & Team Feed

**Files:**
- Create: `internal/chat/projector.go` (migrated from `internal/slackapp/app.go` webhook handlers + `card.go` + `endline.go` + `pin.go` + `upkeep.go`)
- Create: `internal/chat/projector_test.go`

- [ ] **Step 1: Write failing tests (`internal/chat/projector_test.go`)**
  - `TestProjector_InteractivePROpenedHasClickableURL` (Bug #8a): `room.pr_opened` on an interactive room renders a clickable link to the PR URL built from the thread row's repository and the event's PR number (the webhook is id-only and carries no URL), not plain text `"Pull request #42 opened."`.
  - `TestProjector_SocketModePushApprovalRendersReadOnlyLink` (SS4 / AC4): when `transport == "socket"` and `allowUnsignedDecisions == false`, `approval.requested` (`forge.push`) posts summary + Room UI link with **zero** Approve/Deny buttons. When `allowUnsignedDecisions == true` or `transport == "events"`, Approve/Deny buttons render as `decide:approve` / `decide:deny` with values binding the room, the approval and the branch, on a card whose `maku_text` block is the line the broker derives from the approval (spec §3.3).
  - `TestProjector_DMFeedPostsLifecycleOnlyNeverDMText` (SS6 / AC6): when `thread.IsDM && feedChannel != ""`, filing, PR opened, and completion post/update one summary line in `feedChannel` containing repo, issue/PR link, phase, Room UI URL, and `@github-login` — explicitly asserting raw DM text and the issue title never appear in any message sent to `feedChannel`, and zero interactive buttons appear on feed posts. A restricted (internal) room posts only its phase and Room UI link: no repository, no issue or PR link.
  - `TestProjector_VerifiesStandardWebhookSignature`: invalid Standard Webhooks signature returns 401.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/chat -run TestProjector`
- [ ] **Step 3: Implement `internal/chat/projector.go`**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/chat/...`
- [ ] **Step 5: Commit**
  `feat(chat): add webhook projector with PR links, SS4 push fail-closed, and optional DM team feed`

---

### Task 4: Slack v5 Adapter Config, Block Kit Provider & Hardened Events API Handler

**Files:**
- Create: `internal/chat/slack/config.go` (`Load`, `ApplyDefaults`, `Validate`: strict decode; `transport: socket` default; `appTokenFile` required for `socket`; **`signingSecretFile` explicitly refused with clear error explaining broker owns signing-secret**; `dmFeedChannel`; `channels:` optional when DM enabled; a bare YAML `on` / `off` for a channel's `intents` read back from `"true"` / `"false"`, as `internal/slackapp/config.go` does today)
- Create: `internal/chat/slack/adapter.go` (implements `chat.Provider` over Slack Web API using `internal/httpx`, Block Kit cards/buttons, `^[CGD][A-Z0-9]{2,20}$` channel/DM validation fixing Bug #6)
- Create: `internal/chat/slack/events.go` (Events API HTTP handler: 1 MiB body cap, calls broker `POST /api/chat/verify` for `url_verification` / `event_callback`, forwards raw bytes + Slack signature headers verbatim in `chat.RawProof` on `block_actions`, in-memory bounded `event_id` dedup ring)
- Create: `internal/chat/slack/config_test.go`, `internal/chat/slack/events_test.go`, `internal/chat/slack/adapter_test.go`

- [ ] **Step 1: Write failing tests**
  - `TestSlackConfig_RefusesSigningSecret`: setting `signingSecretFile` fails `Load` with message naming `maku-broker`.
  - `TestSlackConfig_SocketDefaultAndOptionalChannels`: `transport` defaults to `"socket"`, requires `appTokenFile` + `botTokenFile`, allows empty `channels` (DM-only deployment).
  - `TestSlackEvents_CallsBrokerVerifyAndNeverHoldsSecret`: `url_verification` returns challenge only after broker `POST /api/chat/verify` returns 200; broker 401 returns 401; `block_actions` passes raw form body + `X-Slack-Signature` + `X-Slack-Request-Timestamp` unchanged into `IncomingEvent.Proof`.
  - `TestSlackAdapter_AcceptsDMChannels`: `D01234567`, `C01234567`, `G01234567` accepted; malformed channel IDs rejected.
  - `TestSlackAdapter_ConfirmCardEchoesBoundText`: against a `block_actions` payload captured from Slack and committed under `testdata/` (not hand-written), the `maku_text` block of a Confirm card comes back as the broker expects it for text containing `&`, `<`, `>`, a newline and non-ASCII characters. This is the fixture the broker's display-binding test shares.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/chat/slack/...`
- [ ] **Step 3: Implement `config.go`, `adapter.go`, `events.go`**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/chat/slack/...`
- [ ] **Step 5: Commit**
  `feat(slack): add Slack v5 adapter, DM channel support, and zero-secret Events API edge`

---

### Task 5: Slack Socket Mode WSS Client

**Files:**
- Create: `internal/chat/slack/socket.go` (`SocketRunner`: calls `apps.connections.open` with `appTokenFile` read at use via `internal/httpx`, dials WSS via `github.com/coder/websocket`, ACKs every `envelope_id` immediately before handing event to bounded worker pool, handles `hello`, `disconnect` (`refresh_requested` / `warning`), `events_api`, `interactive`, reconnects with capped jittered backoff, exports the adapter's `slack_socket_state` gauge `1`/`0`, served as `maku_slack_socket_state`)
- Create: `internal/chat/slack/socket_test.go`

- [ ] **Step 1: Write failing tests (`internal/chat/slack/socket_test.go`)**
  Using an in-process `httptest.NewTLSServer` simulating `apps.connections.open` + `github.com/coder/websocket` server:
  - `TestSocketMode_ConnectsAcksAndDispatchesEvents`: receives `hello`, then `events_api` (`message` in DM) and `interactive` (`block_actions`) envelopes; verifies immediate `{"envelope_id": "..."}` ACK frame and dispatch to handler; verifies `slack_socket_state` transitions `0 -> 1`.
  - `TestSocketMode_ReconnectsOnDisconnectFrame`: server sends `{"type": "disconnect", "reason": "refresh_requested"}` → client cleanly reconnects via fresh `apps.connections.open` without losing context or leaking goroutines.
  - `TestSocketMode_DrainsCleanlyOnContextCancel`: cancelling `ctx` closes websocket cleanly and waits for worker pool via `sync.WaitGroup` (`-race` clean).
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/chat/slack -run TestSocketMode`
- [ ] **Step 3: Implement `internal/chat/slack/socket.go`**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/chat/slack/...`
- [ ] **Step 5: Commit**
  `feat(slack): implement outbound Socket Mode WebSocket client with clean reconnect`

---

### Task 6: Lightweight Slack App Home Dashboard (`app_home_opened`)

**Files:**
- Create: `internal/chat/slack/home.go` (`PublishHome`: handles `app_home_opened` with `tab == "home"`, fetches link status + `needs_list` + `rooms_list` from broker for `chat:slack:<team>/<user>`, builds concise Block Kit Home view, calls `views.publish`)
- Create: `internal/chat/slack/home_test.go`

- [ ] **Step 1: Write failing tests (`internal/chat/slack/home_test.go`)**
  - `TestAppHome_UnlinkedUserShowsLinkCTA`: publishes view showing link button/instructions and does not fail on unlinked `needs_list`.
  - `TestAppHome_LinkedUserShowsNeedsAndActiveTasks`: renders linked GitHub handle, pending items from `needs_list` (with thread + Room UI links), up to 10 open rooms from `rooms_list`, and quick DM hint; ignores `tab == "messages"` events; restricted rooms render as a count with the web UI link.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/chat/slack -run TestAppHome`
- [ ] **Step 3: Implement `internal/chat/slack/home.go`**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/chat/slack/...`
- [ ] **Step 5: Commit**
  `feat(slack): add read-only App Home dashboard on app_home_opened`

---

### Task 7: Rewire `cmd/maku-slack` & `internal/app/slackapp.go` and Drop Kubernetes Dependencies

**Files:**
- Modify: `internal/app/slackapp.go` (wire `internal/chat` + `internal/chat/slack`; remove `ctrl.GetConfig`, `client.New`, and ConfigMap thread store; serve only internal `/webhooks` + ops `/healthz`/`/readyz`/`/metrics` when `transport: socket`, adding `/slack/events` + `/slack/interactions` only when `transport: events`)
- Modify: `cmd/maku-slack/main.go` (verify thin entry point)
- Delete: `internal/slackapp/` (after confirming every existing behavior and test has been migrated into `internal/chat` / `internal/chat/slack`)
- Modify: `internal/app/slackapp_test.go` (it exists, and `hack/names.sh` allow-lists it by path: startup/shutdown smoke tests for both `socket` and `events` modes + dep-boundary test)
- Modify: `charts/maku/tests/loadconfig/main.go` (its `slack-app` mode loads through `internal/chat/slack`'s loader once `internal/slackapp` is gone)
- Modify: `AGENTS.md` (Package map: `internal/chat`, `internal/chat/slack` in, `internal/slackapp` out, in the same commit that deletes the package)

- [ ] **Step 1: Write failing app tests & dependency guard**
  - `TestRunSlackApp_SocketModeStartsWithoutKubeconfig`: runs `RunSlackApp` with `KUBECONFIG` unset and no in-cluster service account files, connects to fake Socket Mode WSS + fake broker, serves `/readyz` 200 and drains cleanly on `ctx` cancel.
  - `TestRunSlackApp_EventsModeServesEdgeWithoutSigningSecret`: runs in `events` mode, verifies `/slack/events` delegates to broker `/api/chat/verify`.
- [ ] **Step 2: Rewire `internal/app/slackapp.go`, migrate remaining tests, delete `internal/slackapp/`**
- [ ] **Step 3: Verify zero Kubernetes imports in `cmd/maku-slack`**
  Run:
  ```bash
  go list -deps ./cmd/maku-slack | grep -E '(k8s\.io|controller-runtime)' && exit 1 || echo "OK: zero K8s deps"
  ```
- [ ] **Step 4: Run tests & tidy check**
  Run: `go test -race -count=1 ./internal/chat/... ./internal/app/... ./cmd/maku-slack/...`
- [ ] **Step 5: Commit**
  `refactor(maku-slack): switch to internal/chat + slack v5 adapter and drop K8s dependencies`

---

### Task 8: `charts/maku-slack` for the New Loader (Socket Mode Default, Zero K8s Access, Zero Signing Secret)

Moved here from Phase 4, whole.

**Files:**
- Modify: `charts/maku-slack/values.yaml` and `values.schema.json` (`transport: socket` default, `appTokenSecret`, `botTokenSecret`, `dmFeedChannel`, optional `channels`; remove `signingSecret`, the threads ConfigMap and `rbac`)
- Delete: `charts/maku-slack/templates/rbac.yaml`, `charts/maku-slack/templates/threads-configmap.yaml`
- Modify: `charts/maku-slack/templates/deployment.yaml` (`automountServiceAccountToken: false`; mount `app-token` when `transport == "socket"`; never mount `signing-secret`; the events port only when `transport == "events"`), `templates/serviceaccount.yaml`, `templates/service.yaml`
- Modify: `charts/maku-slack/templates/config.yaml` (render `internal/chat/slack`'s config; `intents` quoted)
- Modify: `charts/maku-slack/templates/networkpolicy.yaml`, `templates/cnp.yaml` (drop apiserver egress; allow Slack's Web API and Socket Mode hosts on 443 and the in-cluster broker; no ingress from the gateway when `transport == "socket"`)
- Modify: `charts/maku-slack/tests/render.sh`

**Assertions to add first:**
- Socket Mode (default): `automountServiceAccountToken: false`, `transport: socket`, `app-token` and `bot-token` mounted, **zero** `Role` / `RoleBinding` / `factory-slack-threads`, **zero** `signing-secret`, **zero** apiserver egress, **zero** public ingress port.
- Events API (`transport=events`): the `/slack/events` port and its ingress policy, and still **zero** `signing-secret`, RBAC and apiserver egress.
- A `signingSecret` value fails the render with a message that names `maku-broker`.
- The rendered config of both modes still loads through `loadconfig slack-app`.

In one line: `transport: socket` default, `app-token` and `bot-token` mounted, `automountServiceAccountToken: false`, `templates/rbac.yaml` and `templates/threads-configmap.yaml` deleted, apiserver egress dropped and Slack's WSS hosts allowed, `signingSecret` refused by a template `fail` that names `maku-broker`, `values.schema.json` updated and copied by `task install:schemas`, and `tests/render.sh` asserting all of it negatively for both transports, with the rendered config still loaded by `loadconfig slack-app`.

- [ ] **Step 1: Add the failing assertions to `charts/maku-slack/tests/render.sh`** (the existing assertions on the Role, the RoleBinding and `signingSecretFile` flip to their negations)
- [ ] **Step 2: Run** `bash charts/maku-slack/tests/render.sh` **and see it fail**
- [ ] **Step 3: Update the chart's templates, values and schema**, and whatever in the umbrella passes values to this subchart (`charts/agent-factory/values*.yaml`, `templates/externalsecrets.yaml`, `templates/secrets.yaml`, `tests/render.sh` and its goldens, `hack/gen-seams.go` if a seam changes) as far as `task chart:check` needs to stay green. The one-toggle consolidation stays in Phase 4.
- [ ] **Step 4: Run** `task chart:check`
- [ ] **Step 5: Commit**
  `feat(charts/maku-slack): default to Socket Mode and remove K8s RBAC and signing-secret`

---

## Final Verification (Phase 2 Gate)

- [ ] Run full repository gate:
  ```bash
  task check
  ```
- [ ] Verify `go list -deps ./internal/chat` has zero Slack or K8s imports and `go list -deps ./cmd/maku-slack` has zero K8s imports.
- [ ] **Ship boundary:** Phase 2 ships a fully working, zero-K8s, Socket Mode `maku-slack` with DM cockpit, App Home, team feed, and all security/parity fixes, installable from `charts/maku-slack` on its own. Hardened Events API works in the binary and its chart; the broker's `signing-secret` mount and the `human.chat` rendering in `charts/maku` and the umbrella are Phase 4's, so until then an Events API install sets `human.chat` in the broker's config by hand. Say so in the release note, and do not cut a release between Phase 2 and Phase 4 that advertises Events API from the umbrella.
