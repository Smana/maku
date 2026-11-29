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
  - Copy existing `slack_links` into `chat_links` (`provider = 'slack'`, `ON CONFLICT DO NOTHING`); drop `slack_link_codes` (ephemeral 10-min codes); leave `slack_links` intact for one-release rollback safety.
  - Run `atlas migrate hash --dir file://internal/store/migrations` and `task migrations`.
- [ ] **Step 4: Implement `chatlinks.go`, `chatthreads.go`, `chatreplay.go` and wire `runRetention` in `internal/app/broker.go`**
  - Add `PurgeChatLinkCodes`, `PurgeChatThreads`, and `PurgeChatReplayFence` (plus opportunistic cleanup of expired replay keys on insert).
  - Keep `slacklinks.go` methods thin wrappers over `chatlinks.go` (`provider = "slack"`) until all callers switch in Task 3.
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
    - `TestConfig_HumanChat_LegacyDeprecationShim`: legacy `human.slackLink`/`slackDecide`/`slackStop`/`slackRetry`/`slackAnswer`/`slackIntents` synthesize `human.chat.providers.slack` and emit a `Warnings` entry; declaring both `human.chat.providers.slack` and any `human.slack*` fails `Validate()`.
    - `TestConfig_HumanChat_IntentsInternalURL`: validates `internalURL` + `internalAPIKeyFile` pair (setting one without the other fails).
  - `web/src/install-banner.test.ts`: asserts `renderInstallBanner(["chat_unsigned_deputy"])` renders warning text without `"Use this install for demos only."`.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/config -run TestConfig_HumanChat` and `npm --prefix web test`
- [ ] **Step 3: Implement `internal/config/chat.go`, update `config.go`, update `web/src/install-banner.ts`, rebuild UI**
  - Keep strict JSON decoding (`DisallowUnknownFields`).
  - Expose `Config.EffectiveUnsafe()` (merging `Install.Unsafe` with auto-derived `UnsafeChatUnsignedDeputy` when any enabled provider has `transport == "socket" && allowUnsignedDecisions`).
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
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/sponsored/... ./internal/humanapi/... ./internal/bridgeapi/... ./internal/factory/api/... ./api/...`
- [ ] **Step 5: Commit**
  `feat(identity): support canonical chat:<provider>:<workspace>/<user> with slack alias`

---

### Task 4: Broker `ProofVerifier`, `POST /api/chat/verify`, Replay Fence & Signed `textHash` Binding

**Files:**
- Create: `internal/humanapi/chatproof.go` (`ProofVerifier` interface, `VerifiedAction`, `RawProof`, `SlackVerifier`, `TextHash(text string) string`, replay fence check, unsigned transport policy)
- Create: `internal/humanapi/chatproof_test.go`
- Modify: `internal/metrics/metrics.go` (add `rooms_chat_proof_total`, `rooms_chat_actions_total`, `rooms_chat_verify_duration_seconds`)
- Modify: `internal/humanapi/server.go` (register `POST /api/chat/verify`)

- [ ] **Step 1: Write failing tests (`internal/humanapi/chatproof_test.go`)**
  - `TestChatVerify_ValidSlackSignature`: returns `200 {"ok": true, "workspace": "T0123"}`; re-reads `signingSecretFile` on rotation without restart.
  - `TestChatVerify_RejectsInvalidAndStaleSignature`: wrong HMAC → 401; timestamp skew > 5m → 401; body > 1 MiB → 413.
  - `TestChatProof_EventsModeParsesVerifiedBytesOnly`: mismatched top-level JSON user/action vs signed `rawBody` uses verified bytes (or rejects mismatch).
  - `TestChatProof_ReplayRejected`: second submission of same signed payload returns `409 replay_detected` via replay store.
  - `TestChatProof_RefusesTextHashMismatch`: signed button `value` contains `th = sha256("orig")[:32]`, request carries `text = "tampered"` → `400 text_hash_mismatch`.
  - `TestChatProof_RefusesTransportDowngrade`: provider configured as `transport: "events"` rejects `transport: "socket"` payload with `403 proof_required`.
  - `TestChatProof_SocketModeDecideFailClosed`: `transport: "socket"` with `allowUnsignedDecisions: false` refuses `forge.push` decision with `403 unsigned_decisions_disabled`; allows when `allowUnsignedDecisions: true`; allows non-decision lifecycle actions (`stop`/`retry`/`answer`/`plan`/`split`/`steer`/`amend`).
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/humanapi -run 'TestChatVerify|TestChatProof'`
- [ ] **Step 3: Implement `chatproof.go`, metrics, and `POST /api/chat/verify` route**
  - Enforce 1 MiB body limit (`http.MaxBytesReader`), constant-time `hmac.Equal`, injectable `Now` clock, bounded Prometheus labels (`provider`, `transport`, `result`).
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/humanapi/... ./internal/metrics/...`
- [ ] **Step 5: Commit**
  `feat(broker): add broker-authoritative chat ProofVerifier, replay fence, and /api/chat/verify`

---

### Task 5: Broker `/api/chat/threads`, `/api/chat/repos` & Generalized Action Routes

**Files:**
- Create: `internal/humanapi/chatthreads.go` (`GET/PUT /api/chat/threads`, `GET/PATCH /api/chat/threads/{room}`)
- Create: `internal/humanapi/chatrepos.go` (`GET /api/chat/repos`, sharing eligibility helper with `handoffRepositoriesRoute` in `internal/humanapi/handoff.go`)
- Create: `internal/humanapi/chatacts.go` (generalized `/api/chat/decisions`, `/api/chat/stops`, `/api/chat/retries`, `/api/chat/answers` backed by `ProofVerifier`, delegating legacy `/api/slack/*` paths)
- Create: `internal/humanapi/chatthreads_test.go`, `internal/humanapi/chatrepos_test.go`
- Modify: `internal/humanapi/slackdecide.go`, `internal/humanapi/slackacts.go`, `internal/humanapi/slackanswer.go` (accept Slack DM IDs `^[CGD][A-Z0-9]{2,20}$` and route through `ProofVerifier`)
- Modify: `internal/humanapi/server.go`, `internal/app/broker.go` (wire chat routes from `cfg.Human.Chat`)

- [ ] **Step 1: Write failing tests**
  - `TestChatThreads_ScopedToCallerProviderWorkspace`: upsert, fetch by thread, fetch by room, patch `pinnedMessage`/`feedMessage`; caller cannot read/write another workspace's rows.
  - `TestChatRepos_ResolvesLinkedUserEligibleRepos`: returns only factory-owned repos allowed by `sp.Repositories` where linked user has `MayStart`, flagging private repo lock status (`allowChatPrivate`, `reason`), empty/403 when unlinked.
  - `TestChatActs_AcceptsDMChannelsAndProof`: verifies DM channel ID (`D01234567`) passes validation and proof check runs on `/api/chat/{decisions,stops,retries,answers}` and legacy `/api/slack/*`.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/humanapi -run 'TestChatThreads|TestChatRepos|TestChatActs'`
- [ ] **Step 3: Implement `chatthreads.go`, `chatrepos.go`, `chatacts.go` and wire in `server.go` / `app/broker.go`**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/humanapi/... ./internal/app/...`
- [ ] **Step 5: Commit**
  `feat(broker): add /api/chat/threads, /api/chat/repos, and proof-verified chat action routes`

---

### Task 6: Server-Derived `dataClass`, Three-Lock Private-Repo Gate & Starter Standing on `stop`/`retry`

**Files:**
- Modify: `internal/humanapi/runcreate.go` (remove hardcoded `"public"` check; derive `dataClass` from repo visibility; enforce Lock 1 `privateCode.acknowledged`, Lock 2 `human.intake.plan.internal`, Lock 3 `provider.allowPrivateRepos`; support DM `max_cost` default `min(workflowCeiling, principal.maxCostUSD)`)
- Modify: `internal/factory/api/tasks.go` (derive `dataClass` server-side from repository visibility instead of refusing `in.DataClass != "public"` at line 157; preserve `s.privateRefused(in.Repository)` Lock 1)
- Modify: `internal/factory/api/acts.go` (align `stopTask`/`retryTask` standing at line 513 with `cancel.go`: allow `rc.IsMaintainer(login)` OR task's own starter with `rc.MayStart(ctx, login)`)
- Test: `internal/humanapi/runcreate_test.go`, `internal/factory/api/tasks_test.go`, `internal/factory/api/acts_test.go`

- [ ] **Step 1: Write failing tests**
  - `TestRunCreate_PrivateRepoRequiresAllThreeLocks`: table-driven over all 8 combinations of `(acknowledged, internalPlanner, allowPrivateRepos)` — only `(true, true, true)` succeeds with server-derived `dataClass: "internal"`; each missing lock returns its exact reason code (`private_code_unacknowledged`, `private_planner_unavailable`, `chat_private_repos_disabled`); client-supplied `dataClass: "public"` on a private repo cannot bypass the gate.
  - `TestCreateTask_DerivesDataClassServerSide`: sponsored `POST /v1/tasks` on acknowledged private repo derives `internal`, on public repo derives `public`.
  - `TestStopAndRetry_AllowsStarterWithMayStart`: non-maintainer starter with GitHub `write` under `access.start: write` can stop/retry their own task; another non-maintainer cannot.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/humanapi ./internal/factory/api -run 'TestRunCreate_PrivateRepo|TestCreateTask_DerivesDataClass|TestStopAndRetry_AllowsStarter'`
- [ ] **Step 3: Implement server-derived `dataClass`, 3-lock gate, DM `max_cost` default, and starter standing**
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
- [ ] **Ship boundary:** Phase 1 is independently mergeable (existing `maku-slack` continues working seamlessly via legacy `human.slack*` shim and `/api/slack/*` aliases).
