# First-Class Chat Phase 1 — Core Chat Seam, Postgres Storage, Broker Proof Verifier & Budgets

> **For agentic workers:** Follow TDD strictly (failing test first, minimal implementation, `-race` pass, clean commit). Check off tasks as completed.

**Goal:** Build the provider-agnostic chat backbone in `maku-broker`, `internal/store`, `internal/config`, and `maku-factory` so Slack v5 (Phase 2–3) and future Teams/Matrix adapters plug into one secure, Postgres-backed, broker-verified seam with honest per-person + aggregate budgets and three-lock private-repo support.

**Architecture:** Generalized Postgres tables (`chat_links`, `chat_link_codes`, `chat_threads`, `chat_replay_fence`), consolidated `human.chat` broker config (with one-release legacy `human.slack*` deprecation shim), pluggable `ProofVerifier` registry in `internal/humanapi` (Slack HMAC + durable replay fence + signed `textHash` binding + Socket Mode unsigned fail-closed policy), server-derived `dataClass` + 3-lock private-repo gate, starter standing alignment on `stop`/`retry`, and atomic 3-key (`Principal`, `Person`, `Sponsor`) ledger charging in `maku-factory`.

**Tech Stack:** Go 1.24+, PostgreSQL + Atlas migrations (`internal/store/migrations/`), testcontainers-go (for `internal/store` only), stdlib `testing`, TypeScript + Vitest (`web/` for `install-banner.ts`).

**Spec:** [`docs/superpowers/specs/2026-11-29-first-class-chat-and-slack-v5-design.md`](../specs/2026-11-29-first-class-chat-and-slack-v5-design.md) (§1, §2, §3, §6.1, §7.1; closes Bugs #1, #6-broker, #7; satisfies AC2-broker, AC3, AC4-broker, AC7-broker, AC9, AC10, AC12-broker).

---

## Global Constraints

- **SPDX header** on every new `.go` file: `// SPDX-License-Identifier: Apache-2.0`.
- **SQL only in `internal/store`, parameterised (`$1`, `$2`).** Never widen grants or allow `UPDATE`/`DELETE` for `rooms_broker` on `events` (SC-10 tests must stay green).
- **After adding or editing SQL migrations:** run `atlas migrate hash --dir file://internal/store/migrations` and verify `task migrations`.
- **No secrets on argv; files read at use** (`signingSecretFile` re-read per verification so secret rotation needs no restart).
- **Nothing unredacted leaves the request:** `redact` runs before append, factory forwarding, logging, or error replies. Never log message text, signatures, or tokens.
- **Injectable clock** (`now func() time.Time`); never `time.Sleep` outside tests.
- **Metrics:** register Go instruments with `rooms_*` / `agent_factory_*` prefixes (exported as `maku_*` by `metrics.MakuName`).
- **Lint through `task lint`** (never bare `golangci-lint run`). Run `task check` before finishing.
- **Commits:** English conventional commits, no `Co-Authored-By` or agent attribution trailers.
- **Never override `HOME`** (mise shim fork-bomb risk).
- **Rulings are part of the plan.** The spec's [Review amendments](../specs/2026-11-29-first-class-chat-and-slack-v5-design.md#review-amendments-2026-11-29) fold in the rulings made while this phase was implemented (R1 to R6 and the per-task ones). Each task below carries the ones that bind it under "Rulings and review notes"; where a note and an earlier step disagree, the note wins.

---

### Task 1: Postgres Migration & Store Methods (`chat_links`, `chat_link_codes`, `chat_threads`, `chat_replay_fence`)

**Files:**
- Create: `internal/store/migrations/20261129120000_chat_seam.sql`
- Modify: `internal/store/migrations/atlas.sum` (via `atlas migrate hash`)
- Create: `internal/store/chatlinks.go`
- Create: `internal/store/chatthreads.go`
- Create: `internal/store/chatreplay.go`
- Create: `internal/store/chat_test.go`
- Modify: `internal/store/slacklinks.go` (delegate to `chatlinks.go` or remove once callers updated)
- Modify: `internal/app/broker.go` (`runRetention`: prune expired `chat_link_codes`, `chat_threads`, `chat_replay_fence`)

- [ ] **Step 1: Write failing store tests (`internal/store/chat_test.go`)**
  Cover with testcontainers Postgres:
  - `TestStore_ChatLinks_UpsertLookupUnlink`: upsert `(provider, workspace_id, user_id) -> sub`, lookup by provider/workspace/user and by `sub`, unlink, verify `slack_links` migration data copied cleanly into `chat_links` with `provider = 'slack'`.
  - `TestStore_ChatLinkCodes_MintConsumeExpire`: mint hashed code, single-use consume succeeds once and fails second time, expired code refused, `PurgeChatLinkCodes` deletes expired rows.
  - `TestStore_ChatThreads_UpsertGetByThreadAndRoom`: upsert thread row (including `is_dm`, `author_user_id`, `filer_user_id`, `feed_channel_id`, `feed_message_id`, `pinned_message_id`), lookup by `(provider, workspace, channel, thread)` and by `(provider, workspace, room_id)`, patch metadata, verify `PurgeChatThreads` deletes expired rows and preserves active ones.
  - `TestStore_ChatReplayFence_RejectsDuplicate`: first `RecordChatReplay(provider, workspace, key, ttl)` returns `inserted=true`, immediate second call returns `inserted=false` (replay), after expiry window + purge a fresh key inserts cleanly.
  - Verify existing SC-10 grant tests confirm `rooms_broker` still has `SELECT, INSERT` ONLY on `events`.
- [ ] **Step 2: Run targeted store test to confirm failure**
  Run: `go test -race -count=1 ./internal/store -run TestStore_Chat`
- [ ] **Step 3: Write SQL migration `20261129120000_chat_seam.sql` & re-hash**
  - Create `chat_links`, `chat_link_codes`, `chat_threads`, `chat_replay_fence` with RLS enabled and explicit policies/grants matching `20261028120000_slack_links.sql`.
  - Copy existing `slack_links` into `chat_links` (`provider = 'slack'`, `ON CONFLICT DO NOTHING`); do not copy `slack_link_codes` (ephemeral 10-min codes); leave both `slack_links` and `slack_link_codes` intact for one release (R1 reversed), so old replicas keep serving their link routes during the rolling update and a rollback keeps the links made before the upgrade. The next minor's cleanup migration re-copies `slack_links`, then drops both.
  - Run `atlas migrate hash --dir file://internal/store/migrations` and `task migrations`.
- [ ] **Step 4: Implement `chatlinks.go`, `chatthreads.go`, `chatreplay.go` and wire `runRetention` in `internal/app/broker.go`**
  - Add `PurgeChatLinkCodes`, `PurgeChatThreads`, and `PurgeChatReplayFence` (plus opportunistic cleanup of expired replay keys on insert).
  - Keep `slacklinks.go` methods thin wrappers over `chatlinks.go` (`provider = "slack"`) until all callers switch in Task 3.
- **Rulings and review notes (spec §1.1):**
  - R1 (reversed after the spec review): neither legacy table is dropped; `slack_link_codes` is not copied, and both stay untouched until the next minor's cleanup migration. `chat_links` and `chat_link_codes` keep `slack_links`' display-only `handle` and `display_name` columns, so the copy is lossless.
  - Thread rows are bound at their first write: a second upsert that would change a row's room, thread, repository, author or filer returns a store sentinel (`store.ErrChatThreadConflict`), never the raw unique-violation error; only the presentation columns are patched. `is_dm` is the broker's to derive, not a caller's argument to trust.
  - The fence row's `expires_at` is the later of `seen_at + 10m` and the signed timestamp `+ 6m`; `RecordChatReplay` takes the signed timestamp. A row then outlives its payload's window on every replica, whatever their clocks.
  - The migration-copy test selects the `chat_seam` migration by name, so it does not skip itself once a later migration lands.
  - Release note: both legacy tables stay for one release; a link completed on an old replica during the rolling update lands in `slack_links` only (the user links again, or the cleanup migration copies it), and a rollback loses the links made after the upgrade.
- [ ] **Step 5: Run store tests and retention tests**
  Run: `go test -race -count=1 ./internal/store/... ./internal/app -run 'TestStore_Chat|TestGrants|TestRetention'`
- [ ] **Step 6: Commit**
  `feat(store): add provider-agnostic chat links, threads, and replay fence tables`

---

### Task 2: Consolidated `human.chat` Broker Config, Legacy Deprecation Shim & `chat_unsigned_deputy` Banner

**Files:**
- Create: `internal/config/chat.go`
- Create: `internal/config/chat_test.go`
- Modify: `internal/config/config.go` (add `Human.Chat`, `UnsafeChatUnsignedDeputy`, legacy `human.slack*` synthesis + deprecation warning, conflict check)
- Modify: `web/src/install-banner.ts` (add `chat_unsigned_deputy` message)
- Modify: `web/src/install-banner.test.ts` (test `chat_unsigned_deputy` rendering, non-`DEMOS_ONLY`)
- Update: `internal/humanapi/ui/dist/` (rebuild via `task ui:build`)

- [ ] **Step 1: Write failing config and UI tests**
  - `internal/config/chat_test.go`:
    - `TestConfig_HumanChat_DefaultsSafe`: `providers.slack.enabled: true` defaults `transport: "socket"`, `allowPrivateRepos: false`, `allowUnsignedDecisions: false`, `intents.mode: "on"` when `intents.url` set.
    - `TestConfig_HumanChat_TransportValidation`: `transport: "events"` requires `signingSecretFile`; `transport: "socket"` refuses `signingSecretFile`; unknown transport refused; `allowUnsignedDecisions: true` under `socket` appends `UnsafeChatUnsignedDeputy` to effective unsafe codes (not under `events`).
    - `TestConfig_HumanChat_LegacyDeprecationShim`: legacy `human.slackLink`/`slackDecide`/`slackStop`/`slackRetry`/`slackAnswer`/`slackIntents` synthesize `human.chat.providers.slack` (`transport: socket`, `allowPrivateRepos: false`, `allowUnsignedDecisions: false`, and no `chat_unsigned_deputy`) and emit one `Warnings` entry however often `Validate()` runs; declaring `human.chat` (a provider or `intents`) together with any `human.slack*` fails `Validate()`.
    - `TestConfig_HumanChat_ProviderRules`: an unknown provider key (`teams`, `matrix`: no verifier yet) is refused; `principal` must be in `human.mcp.sponsored` and unique across providers; `mode: true` / `mode: false` (a bare YAML `on` / `off`) are read as `on` / `off`.
    - `TestConfig_HumanChat_IntentsInternalURL`: validates `internalURL` + `internalAPIKeyFile` pair (setting one without the other fails).
  - `web/src/install-banner.test.ts`: asserts `renderInstallBanner(["chat_unsigned_deputy"])` renders warning text without `"Use this install for demos only."`.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/config -run TestConfig_HumanChat` and `npm --prefix web test`
- [ ] **Step 3: Implement `internal/config/chat.go`, update `config.go`, update `web/src/install-banner.ts`, rebuild UI**
  - Keep strict JSON decoding (`DisallowUnknownFields`).
  - Expose `Config.EffectiveUnsafe()` (merging `Install.Unsafe` with auto-derived `UnsafeChatUnsignedDeputy` when any enabled provider has `transport == "socket" && allowUnsignedDecisions`).
- **Rulings and review notes (spec §7.1):** R2 as amended: the shim always synthesizes `socket` with `allowUnsignedDecisions: false`, because no legacy block carries a signing secret and the legacy decision route never reads the synthesized provider. The legacy blocks themselves are kept as loaded: the legacy routes are registered from them (Task 5), which is what keeps a native `human.chat` install from serving an unproofed `/api/slack/*` route.
  - Run `task ui:test` and `task ui:check` (rebuilding `internal/humanapi/ui/dist/` if needed).
- [ ] **Step 4: Re-run tests**
  Run: `go test -race -count=1 ./internal/config/... && task ui:test && task ui:check`
- [ ] **Step 5: Commit**
  `feat(config): consolidate human.chat provider config and chat_unsigned_deputy banner`

---

### Task 3: Canonical `chat:<provider>:<workspace>/<user>` Identity & `slack:<team>/<user>` Alias

**Files:**
- Create: `internal/sponsored/chat.go` (canonical parser/formatter `ParseChatIdentity`, `FormatChatIdentity`, normalizing `slack:<team>/<user>` → `chat:slack:<team>/<user>`)
- Create: `internal/sponsored/chat_test.go`
- Modify: `internal/humanapi/slacklink.go` (generalize to `chatlink.go` + `/link/chat/{provider}` with `/link/slack` alias + `chat_link_code`/`chat_unlink` MCP tools alongside `slack_link_code`/`slack_unlink`)
- Modify: `internal/bridgeapi/slacklinks.go` (accept `chat:<provider>:<workspace>/<user>` + legacy `slack:` alias)
- Modify: `internal/factory/api/tasks.go` (`sponsorOf` accepts `chat:<provider>:<workspace>/<user>` + `slack:` alias)
- Modify: `api/factory/v1alpha1/person.go` (validate canonical chat sponsor string if constrained)

- [ ] **Step 1: Write failing tests**
  - `internal/sponsored/chat_test.go`: parse `chat:slack:T123/U456`, `chat:teams:tenant-1/oid-2`, `chat:matrix:matrix.org/alice`, normalize `slack:T123/U456` → `chat:slack:T123/U456`, reject control chars, empty parts, unknown providers, traversal chars.
  - `internal/humanapi/chatlink_test.go`: `/link/chat/slack`, `/link/slack` alias, `chat_link_code` & `slack_link_code` MCP tools both resolve against `chat_links`.
  - `internal/factory/api/tasks_test.go`: `POST /v1/tasks` accepts `onBehalfOf: "chat:slack:T123/U456"` and `"slack:T123/U456"` identically.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/sponsored ./internal/humanapi ./internal/bridgeapi ./internal/factory/api -run 'TestParseChat|TestChatLink|TestSponsorOf'`
- [ ] **Step 3: Implement canonical identity helper and wire broker + bridgeapi + factory**
- **Rulings and review notes (spec §1.2, §2.1):**
  - `run_create`'s and `handoff`'s `on_behalf_of` schema patterns pin the Slack shape today (`internal/humanapi/runcreate.go:45`); both take the two forms, and every comparison normalizes first (a raw string compare of two spellings of one identity is a bug).
  - `Task.spec.source.onBehalfOf` is stored as received and grows to 300 characters; that is a CRD change, so `task crd:gen` and the chart's CRD copy are part of this task (`crd:check`).
  - The parser accepts `teams` and `matrix`; nothing serves them yet, so they resolve `not_linked`.
  - Add `TestChat_RefusesForeignProviderOrWorkspace`: a principal's `on_behalf_of` naming another provider, or another workspace than its configured `workspaceID`, is refused before any read, on `/mcp` and on `/api/chat/*`.
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/sponsored/... ./internal/humanapi/... ./internal/bridgeapi/... ./internal/factory/api/... ./api/...`
- [ ] **Step 5: Commit**
  `feat(identity): support canonical chat:<provider>:<workspace>/<user> with slack alias`

---

### Task 4: Broker `ProofVerifier`, `POST /api/chat/verify`, Replay Fence & Signed `textHash` Binding

**Files:**
- Create: `internal/humanapi/chatproof.go` (`ProofVerifier` interface, `VerifiedAction`, `RawProof`, `SlackVerifier`, replay fence check, unsigned transport policy)
- Modify: `internal/intent/intent.go` (the `th` helper beside `TextHash`: the first 32 hex characters of the same digest; the one implementation the broker and, in Phase 2, `internal/chat` both import)
- Create: `internal/humanapi/chatproof_test.go`
- Modify: `internal/metrics/metrics.go` (add `rooms_chat_proof_total`, `rooms_chat_actions_total`, `rooms_chat_verify_duration_seconds`)
- Modify: `internal/humanapi/server.go` (register `POST /api/chat/verify`)

- [ ] **Step 1: Write failing tests (`internal/humanapi/chatproof_test.go`)**
  - `TestChatVerify_ValidSlackSignature`: returns `200 {"ok": true, "workspace": "T0123"}`; re-reads `signingSecretFile` on rotation without restart.
  - `TestChatVerify_RejectsInvalidAndStaleSignature`: wrong HMAC → 401; timestamp skew > 5m → 401; body > 1 MiB → 413.
  - `TestChatProof_EventsModeParsesVerifiedBytesOnly`: mismatched top-level JSON user/action vs signed `rawBody` uses verified bytes (or rejects mismatch).
  - `TestChatProof_ReplayRejected`: second submission of same signed payload returns `409 replay_detected` via replay store.
  - `TestChatProof_RefusesTextHashMismatch`: signed button `value` contains `th` = the first 32 hex characters of `hex(sha256("orig"))` (R4), request carries `text = "tampered"` → `400 text_hash_mismatch`.
  - `TestChatProof_RefusesDisplayMismatch`: `th` matches `req.Text` but the signed message's `maku_text` block shows another text (or the message has no such block) → `400 text_hash_mismatch`.
  - `TestChatProof_RefusesActionMismatch`: a signed `confirm:stop` sent to the retries route → `403 action_mismatch`; the decisions route accepts `decide:approve` and `decide:deny` only.
  - `TestChatProof_RefusesOtherUsersConfirm` / `TestChatProof_RefusesExpiredConfirm`: the value's `by` differs from the verified user → `403 not_requester`; the signed `message.ts` is older than `confirmTTL` → `409 confirm_expired`.
  - `TestChatProof_RefusesTransportDowngrade`: provider configured as `transport: "events"` rejects `transport: "socket"` payload with `403 proof_required`.
  - `TestChatProof_SocketModeDecideFailClosed`: `transport: "socket"` with `allowUnsignedDecisions: false` refuses `forge.push` decision with `403 unsigned_decisions_disabled`; allows when `allowUnsignedDecisions: true`; allows non-decision lifecycle actions (`stop`/`retry`/`answer`/`plan`/`split`/`steer`/`amend`).
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/humanapi -run 'TestChatVerify|TestChatProof'`
- [ ] **Step 3: Implement `chatproof.go`, metrics, and `POST /api/chat/verify` route**
  - Enforce 1 MiB body limit (`http.MaxBytesReader`), constant-time `hmac.Equal`, injectable `Now` clock (the verify route's histogram included), bounded Prometheus labels (`provider`, `transport`, `result`; the `result` values are the closed list in the spec's Observability table).
- **Rulings and review notes (spec §3.3, §6.1):**
  - The fence row is written at verification: a signed payload is single-use even when a downstream call then fails.
  - One action grammar for both transports (`confirm:<kind>`, `<kind>:<sub>`); the spec's envelope example is `confirm:steer`.
  - `VerifiedAction` carries `BoundText`, `MessageAt` and `SignedAt` from the signed payload; the Slack verifier reads the clicked message's `maku_text` block. An interactive payload is accepted in Slack's form encoding only (`payload=<json>`), never as bare JSON.
  - `/api/chat/verify` answers for edge event types only, never for an interactive payload, and allows a missing team on `url_verification` alone.
  - If the display binding is not landed in this phase, it is Phase 2's Task 0 and must merge before any adapter posts a Confirm card: say which in the pull request.
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/humanapi/... ./internal/metrics/...`
- [ ] **Step 5: Commit**
  `feat(broker): add broker-authoritative chat ProofVerifier, replay fence, and /api/chat/verify`

---

### Task 5: Broker `/api/chat/threads`, `/api/chat/repos` & Generalized Action Routes

**Files:**
- Create: `internal/humanapi/chatthreads.go` (`GET/PUT /api/chat/threads`, `GET/PATCH /api/chat/threads/{room}`)
- Create: `internal/humanapi/chatrepos.go` (`GET /api/chat/repos`, sharing eligibility helper with `handoffRepositoriesRoute` in `internal/humanapi/handoff.go`)
- Create: `internal/humanapi/chatacts.go` (generalized `/api/chat/decisions`, `/api/chat/stops`, `/api/chat/retries`, `/api/chat/answers` backed by `ProofVerifier`, sharing one core with the legacy `/api/slack/*` routes, which keep their own request shape)
- Create: `internal/humanapi/chatthreads_test.go`, `internal/humanapi/chatrepos_test.go`
- Modify: `internal/humanapi/slackdecide.go`, `internal/humanapi/slackacts.go`, `internal/humanapi/slackanswer.go` (accept Slack DM IDs `^[CGD][A-Z0-9]{2,20}$`; the legacy routes do **not** go through `ProofVerifier`, R3), `internal/humanapi/intentclassify.go` (its own channel pattern at line 171 takes a DM id too)
- Modify: `internal/humanapi/server.go`, `internal/app/broker.go` (wire chat routes from `cfg.Human.Chat`)

- [ ] **Step 1: Write failing tests**
  - `TestChatThreads_ScopedToCallerProviderWorkspace`: upsert, fetch by thread, fetch by room, patch `pinnedMessage`/`feedMessage`; caller cannot read/write another workspace's rows.
  - `TestChatRepos_ResolvesLinkedUserEligibleRepos`: returns only factory-owned repos in the principal's `repositories` (the factory's list, matched exactly: there is no wildcard) where linked user has `MayStart`, flagging private repo lock status (`allowChatPrivate`, `reason`), empty/403 when unlinked.
  - `TestChatActs_AcceptsDMChannelsAndProof`: verifies DM channel ID (`D01234567`) passes validation on both families, and the proof check runs on `/api/chat/{decisions,stops,retries,answers}`; the legacy `/api/slack/*` routes accept today's body with no proof envelope.
  - `TestServer_NativeChatConfigServesNoLegacySlackRoutes`: a config with `human.chat.providers.slack` and no legacy block answers 404 on every `/api/slack/*` path; a legacy config serves them, and serves `/api/chat/*` against the synthesized socket provider.
  - `TestChatActs_RefusesTargetMismatch`: under a signed transport the request's room, approval and branch must equal the signed value's, and the verified channel and thread must be the room's thread row where one exists → `403 target_mismatch`.
  - `TestStore_ChatThreads_FirstWriteWins` (store) and its route: a `PUT` that would rebind an existing row answers `409 thread_conflict`.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/humanapi -run 'TestChatThreads|TestChatRepos|TestChatActs'`
- [ ] **Step 3: Implement `chatthreads.go`, `chatrepos.go`, `chatacts.go` and wire in `server.go` / `app/broker.go`**
- **Rulings and review notes (spec §1.2, §3.3):**
  - R3: legacy routes keep today's shape and checks and are registered from the legacy blocks only. This registration rule is a security property, not a convenience: registered on a native `events` install they would be an unproofed decision route.
  - R5: one helper evaluates private eligibility for `/api/chat/repos` and, in Task 6, for `run_create`.
  - Every `/api/chat/*` action binds `req.Room` and its target to the signed value before any side effect (Task 4 ruling); under Socket Mode the same grammar and route match apply, with no fence row.
  - `rooms_chat_actions_total` takes the `proof` label (`signed` / `unsigned`), and every event a chat action appends records the same word in its sponsored-actor metadata.
  - Wiring fails closed: an `events` provider with no replay store or no verifier is a startup error, not a route that skips the fence.
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/humanapi/... ./internal/app/...`
- [ ] **Step 5: Commit**
  `feat(broker): add /api/chat/threads, /api/chat/repos, and proof-verified chat action routes`

---

### Task 6: Server-Derived `dataClass`, Three-Lock Private-Repo Gate & Starter Standing on `stop`/`retry`

**Files:**
- Modify: `internal/humanapi/runcreate.go` (remove hardcoded `"public"` check; derive `dataClass` from repo visibility; enforce Lock 1 `privateCode.acknowledged`, Lock 2 `human.intake.plan.internal`, Lock 3 `provider.allowPrivateRepos`; support DM `max_cost` default `min(workflowCeiling, principal.maxCostUSD)`)
- Modify: `internal/factory/api/tasks.go` (derive `dataClass` server-side from repository visibility instead of refusing `in.DataClass != "public"` at line 157; preserve `s.privateRefused(in.Repository)` Lock 1)
- Modify: `internal/factory/api/acts.go` (`stopTask`/`retryTask` standing at line 513: `rc.IsMaintainer(login) || (requestedBy(t, login) && rc.MayStart(login, cfg.Budgets))`, then the existing `actLoginWrites` check; `requestedBy` is `cancel.go`'s helper, there is no `spec.starter`, and `MayStart` takes no context)
- Test: `internal/humanapi/runcreate_test.go`, `internal/factory/api/tasks_test.go`, `internal/factory/api/acts_test.go`

- [ ] **Step 1: Write failing tests**
  - `TestRunCreate_PrivateRepoRequiresAllThreeLocks`: table-driven over all 8 combinations of `(acknowledged, internalPlanner, allowPrivateRepos)` — only `(true, true, true)` succeeds with server-derived `dataClass: "internal"`; each missing lock returns its exact reason code (`private_code_unacknowledged`, `private_planner_unavailable`, `chat_private_repos_disabled`); client-supplied `dataClass: "public"` on a private repo cannot bypass the gate.
  - `TestCreateTask_DerivesDataClassServerSide`: sponsored `POST /v1/tasks` on acknowledged private repo derives `internal`, on public repo derives `public`.
  - `TestStopAndRetry_AllowsStarterWithMayStart`: non-maintainer requester with GitHub `write` where write starts are in effect (`access.start: write`, per-person caps enabled and enforced) can stop/retry their own task; another non-maintainer cannot; the same requester is refused where `access.start` is `maintainers`, and when GitHub no longer lets them write.
  - `TestRunCreate_DataClassIsOptionalAndUnread` (R6): `run_create` without `dataClass`, with `public` and with `internal` all behave the same; the schema no longer requires it.
  - `TestCreateTask_VisibilityUnknownFailsClosed`: a repository whose visibility cannot be read is refused (`access_unverified`), never filed as `public`.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/humanapi ./internal/factory/api -run 'TestRunCreate_PrivateRepo|TestCreateTask_DerivesDataClass|TestStopAndRetry_AllowsStarter'`
- [ ] **Step 3: Implement server-derived `dataClass`, 3-lock gate, DM `max_cost` default, and starter standing**
- **Rulings and review notes (spec §2.2, §2.4):** Lock 1 is the factory's (`privateRefused`), Locks 2 and 3 the broker's; the broker's check uses Task 5's helper (R5). Lock 3 on reads (internal rooms answered as stubs to a chat principal) is Phase 2's Task 0, before the DM cockpit can list rooms: if it is cheap to land here, land it here.
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/humanapi/... ./internal/factory/api/...`
- [ ] **Step 5: Commit**
  `feat(intake): derive dataClass server-side with 3-lock private gate and starter stop/retry standing`

---

### Task 7: Atomic Three-Key Budget Ledger (`Principal` + `Person` + `Sponsor`)

**Files:**
- Modify: `internal/factory/ledger/ledger.go` (add `Sponsor string` to `Reservation`, `ErrSponsorOverBudget`, optional `sponsorLimit` check in `Reserve`, include `v.Sponsor == principal` in `dayUsage`)
- Modify: `internal/factory/reconciler/implement.go` (`reserveFactoryDay`: pass linked human `Person` + sponsored outer breaker `Sponsor` when task has both `t.Sponsored() != ""` and `t.Payer() != ""`)
- Modify: `internal/factory/runs/payer.go` (`TaskPayer` credits linked human `Person` when present while preserving `Sponsor` outer key)
- Modify: `internal/factory/meter/meter.go` (settle actual spend against all non-empty keys `Principal`, `Person`, `Sponsor` in one ledger update)
- Modify: `internal/factory/api/tasks.go` (check both `person` and `sponsor` daily usage at admission when `onBehalfOf` resolves to a GitHub login)
- Test: `internal/factory/ledger/ledger_test.go`, `internal/factory/meter/sponsored_test.go`, `internal/factory/reconciler/` tests

- [ ] **Step 1: Write failing tests**
  - `TestLedger_ReserveChargesFleetPersonAndSponsorAtomically`: single `Reserve` with `{Principal: "system:factory", Person: "github:alice", Sponsor: "system:slack-intake"}` checks all 3 caps in order (`ErrPersonOverBudget`, `ErrSponsorOverBudget`, `ErrOverBudget`) and accounts against all 3 keys in `dayUsage`.
  - `TestMeter_SettlesSponsorAndPersonTogether`: meter tick settles micro-USD into `spent["system:factory"]`, `spent["github:alice"]`, and `spent["system:slack-intake"]` in one write without double-charging on leader failover.
  - `TestReconciler_SponsoredChatTaskChargesHumanAndSponsor`: linked chat task stops at Alice's per-person cap before exhausting team `system:slack-intake` cap, and also stops if `system:slack-intake` aggregate cap is hit.
  - Machine-only sponsored tasks (no linked human) stay 100% backward compatible (`Sponsor == ""`, `Person == system:<name>`).
- **Rulings and review notes (spec §2.4):**
  - With `budgets.perPerson` off, a linked chat task keeps `Person = principal` and no `Sponsor`.
  - A retried linked chat task keeps its `Sponsor` key.
  - The meter revokes a live run on the person's day and on the sponsor's day, and narration names the cap that fired (the issue-status footer included).
  - The new claim annotation `agents.ogenki.io/charged-sponsor` goes into the Seams table in `AGENTS.md` (`internal/factory/runs` row) in this task, and needs cloud-native-ref's XRD to accept it: open that follow-up before the release.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/factory/ledger ./internal/factory/meter ./internal/factory/reconciler ./internal/factory/runs -run 'TestLedger_ReserveCharges|TestMeter_SettlesSponsor|TestReconciler_SponsoredChat'`
- [ ] **Step 3: Implement 3-key `Reservation`, reconciler wiring, admission check, and meter settlement**
- [ ] **Step 4: Run full factory test suite**
  Run: `go test -race -count=1 ./internal/factory/...`
- [ ] **Step 5: Commit**
  `feat(budget): atomically charge linked human and chat sponsor in daily ledger`

---

## Final Verification (Phase 1 Gate)

- [ ] Run full repository gate:
  ```bash
  task check
  ```
- [ ] Confirm `git status` is clean, `atlas.sum` is updated, `internal/humanapi/ui/dist/` matches `web/`, and zero tests were skipped or had `-race` dropped.
- [ ] **Ship boundary:** Phase 1 is independently mergeable (existing `maku-slack` continues working through the legacy `human.slack*` blocks and the `/api/slack/*` routes registered from them, which keep today's request shape). Nothing calls `/api/chat/*` until Phase 2's adapter does.
- [ ] Reader docs touched by this phase alone: `website/content/docs/reference/metrics.md` (the three `maku_rooms_chat_*` families) and `website/content/docs/operate/upgrading.md` (the migration's rollout and rollback notes). The rest of the reader docs are Phase 4's.
