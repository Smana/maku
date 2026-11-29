# First-Class Chat Phase 2 — `internal/chat` Core, Slack v5 Socket Mode, DM Cockpit, App Home & Zero-K8s Adapter

> **For agentic workers:** Depends on Phase 1 merged (`chat_threads`, `/api/chat/verify`, `/api/chat/threads`, `/api/chat/repos`, `human.chat`). Follow TDD strictly (failing test first, minimal implementation, `-race` pass, clean commit).

**Goal:** Refactor `internal/slackapp` into a clean provider-agnostic `internal/chat` core + `internal/chat/slack` v5 adapter featuring zero-ingress **Socket Mode** (default), hardened **Events API** (zero `signing-secret` in adapter), broker-backed Postgres threads (removing all Kubernetes API/ConfigMap dependencies from `maku-slack`), 1:1 DM cockpit with dynamic repository discovery, optional read-only team-channel feed, Slack App Home dashboard, and author-isolation/PR-link/multi-issue parity fixes.

**Architecture:**
- `internal/chat`: domain types, `Provider` interface, proposal state machine, author-only confirm state with `textHash`, broker `/api/chat/threads` client, Standard Webhooks projector + optional DM feed. Imports **zero** Slack SDK or Kubernetes packages.
- `internal/chat/slack`: Block Kit rendering, Socket Mode WSS client (`apps.connections.open` + `github.com/coder/websocket`), Events API HTTP handler (edge check via `POST /api/chat/verify` + raw signed body forwarding), and `app_home_opened` App Home dashboard.
- `cmd/maku-slack` & `internal/app/slackapp.go`: thin wiring with **zero** `k8s.io/*` or `sigs.k8s.io/controller-runtime` dependencies.

**Tech Stack:** Go 1.24+, `github.com/coder/websocket` (already in `go.mod`), `internal/httpx`, stdlib `testing` + `httptest`.

**Spec:** [`docs/superpowers/specs/2026-11-29-first-class-chat-and-slack-v5-design.md`](../specs/2026-11-29-first-class-chat-and-slack-v5-design.md) (§4.1, §4.5, §4.6, §5, §6.2; closes Bugs #4, #6-adapter, #8; satisfies AC1-binary, AC2-binary, AC4-adapter, AC6, AC7-binary, AC11-partial, AC12-seam).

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

---

### Task 1: Provider-Agnostic `internal/chat` Core, Broker Thread Client & Confirm `textHash`

**Files:**
- Create: `internal/chat/types.go` (`ThreadRef`, `Actor`, `IncomingEvent`, `ActionClick`, `Message`, `Card`, `Button`, `RawProof`, `ConfirmPayload`)
- Create: `internal/chat/provider.go` (`Provider` interface)
- Create: `internal/chat/confirm.go` (10-min author-only pending confirm store + deterministic `TextHash` matching `humanapi.TextHash`)
- Create: `internal/chat/threads.go` (`ThreadStore` interface + `BrokerThreadStore` calling `GET/PUT/PATCH /api/chat/threads`)
- Create: `internal/chat/broker.go` (`BrokerClient` calling `/mcp`, `/api/chat/verify`, `/api/chat/repos`, `/api/chat/*`)
- Create: `internal/chat/confirm_test.go`, `internal/chat/threads_test.go`, `internal/chat/broker_test.go`

- [ ] **Step 1: Write failing unit tests**
  - `TestConfirm_BindsAuthorTTLAndTextHash`: creating a confirm card returns a button payload containing `{act, id, th}` where `th == sha256(canonicalText)[:32]`; clicking after `confirmTTL` fails cleanly as expired; clicking by a different user ID is rejected without consuming the pending entry.
  - `TestBrokerThreadStore_UpsertLookupPatch`: against `httptest.NewTLSServer`, tests `Put`, `ByThread`, `ByRoom`, `Patch` with bearer token read at use.
  - `TestBrokerClient_ForwardsRawProof`: verifies Events API action requests send `rawBodyBase64` + headers verbatim; Socket Mode requests send `transport: "socket"` without `proof`.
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
  - `TestProposal_ConfirmBindsHandoffIDAndPlanHash`: Confirm button `value` embeds `handoffID` and `planHash` (verified by broker in Events API mode); clicking Confirm creates task and writes thread row to `BrokerThreadStore`.
  - `TestProposal_WholePlansStampsAuthorOnSecondaryRooms` (Bug #8b): filing a 3-issue whole plan inserts all 3 rooms into `BrokerThreadStore` with `AuthorUserID`, `FilerUserID`, and `IsDM` set on issues 1, 2, and 3.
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
  - `TestProjector_InteractivePROpenedHasClickableURL` (Bug #8a): `room.pr_opened` on an interactive room renders a clickable link to the canonical PR URL (not plain text `"Pull request #42 opened."`).
  - `TestProjector_SocketModePushApprovalRendersReadOnlyLink` (SS4 / AC4): when `transport == "socket"` and `allowUnsignedDecisions == false`, `approval.requested` (`forge.push`) posts summary + Room UI link with **zero** Approve/Deny buttons. When `allowUnsignedDecisions == true` or `transport == "events"`, Approve/Deny buttons render with digest-bound values.
  - `TestProjector_DMFeedPostsLifecycleOnlyNeverDMText` (SS6 / AC6): when `thread.IsDM && feedChannel != ""`, filing, PR opened, and completion post/update one summary line in `feedChannel` containing repo, issue/PR link, phase, Room UI URL, and `@github-login` — explicitly asserting raw DM text never appears in any message sent to `feedChannel`, and zero interactive buttons appear on feed posts.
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
- Create: `internal/chat/slack/config.go` (`Load`, `ApplyDefaults`, `Validate`: strict decode; `transport: socket` default; `appTokenFile` required for `socket`; **`signingSecretFile` explicitly refused with clear error explaining broker owns signing-secret**; `dmFeedChannel`; `channels:` optional when DM enabled)
- Create: `internal/chat/slack/adapter.go` (implements `chat.Provider` over Slack Web API using `internal/httpx`, Block Kit cards/buttons, `^[CGD][A-Z0-9]{2,20}$` channel/DM validation fixing Bug #6)
- Create: `internal/chat/slack/events.go` (Events API HTTP handler: 1 MiB body cap, calls broker `POST /api/chat/verify` for `url_verification` / `event_callback`, forwards raw bytes + Slack signature headers verbatim in `chat.RawProof` on `block_actions`, in-memory bounded `event_id` dedup ring)
- Create: `internal/chat/slack/config_test.go`, `internal/chat/slack/events_test.go`, `internal/chat/slack/adapter_test.go`

- [ ] **Step 1: Write failing tests**
  - `TestSlackConfig_RefusesSigningSecret`: setting `signingSecretFile` fails `Load` with message naming `maku-broker`.
  - `TestSlackConfig_SocketDefaultAndOptionalChannels`: `transport` defaults to `"socket"`, requires `appTokenFile` + `botTokenFile`, allows empty `channels` (DM-only deployment).
  - `TestSlackEvents_CallsBrokerVerifyAndNeverHoldsSecret`: `url_verification` returns challenge only after broker `POST /api/chat/verify` returns 200; broker 401 returns 401; `block_actions` passes raw form body + `X-Slack-Signature` + `X-Slack-Request-Timestamp` unchanged into `IncomingEvent.Proof`.
  - `TestSlackAdapter_AcceptsDMChannels`: `D01234567`, `C01234567`, `G01234567` accepted; malformed channel IDs rejected.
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
- Create: `internal/chat/slack/socket.go` (`SocketRunner`: calls `apps.connections.open` with `appTokenFile` read at use via `internal/httpx`, dials WSS via `github.com/coder/websocket`, ACKs every `envelope_id` immediately before handing event to bounded worker pool, handles `hello`, `disconnect` (`refresh_requested` / `warning`), `events_api`, `interactive`, reconnects with capped jittered backoff, exports `rooms_chat_socket_state` gauge `1`/`0`)
- Create: `internal/chat/slack/socket_test.go`

- [ ] **Step 1: Write failing tests (`internal/chat/slack/socket_test.go`)**
  Using an in-process `httptest.NewTLSServer` simulating `apps.connections.open` + `github.com/coder/websocket` server:
  - `TestSocketMode_ConnectsAcksAndDispatchesEvents`: receives `hello`, then `events_api` (`message` in DM) and `interactive` (`block_actions`) envelopes; verifies immediate `{"envelope_id": "..."}` ACK frame and dispatch to handler; verifies `rooms_chat_socket_state` transitions `0 -> 1`.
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
  - `TestAppHome_LinkedUserShowsNeedsAndActiveTasks`: renders linked GitHub handle, pending items from `needs_list` (with thread + Room UI links), up to 10 open rooms from `rooms_list`, and quick DM hint; ignores `tab == "messages"` events.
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
- Create: `internal/app/slackapp_test.go` (startup/shutdown smoke tests for both `socket` and `events` modes + dep-boundary test)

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

## Final Verification (Phase 2 Gate)

- [ ] Run full repository gate:
  ```bash
  task check
  ```
- [ ] Verify `go list -deps ./internal/chat` has zero Slack or K8s imports and `go list -deps ./cmd/maku-slack` has zero K8s imports.
- [ ] **Ship boundary:** Phase 2 ships a fully working, zero-K8s, Socket Mode + Hardened Events API `maku-slack` with DM cockpit, App Home, team feed, and all security/parity fixes.
