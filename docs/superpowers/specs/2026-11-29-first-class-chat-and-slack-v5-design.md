# First-Class Conversational Chat & Slack v5 Security Model — Design Spec

**Date:** 2026-11-29
**Status:** Design decided (Q1–Q10 settled by owner); ready for phased implementation
**Track:** v5 conversational chat & Slack security model (incorporating `ai-native-ref` v5 Q17)
**Builds on:**
- `docs/superpowers/specs/2026-10-28-slack-self-serve-link-design.md`
- `docs/superpowers/specs/2026-11-11-slack-intents-design.md` (SI1–SI26)
- `ai-native-ref/docs/superpowers/specs/2026-11-05-v3x-conversational-devex-design.md`
- `ai-native-ref/docs/superpowers/specs/2026-11-05-v3x-slack-push-approval-design.md`
- `ai-native-ref/docs/superpowers/specs/2026-11-23-v5-slack-security-model-design.md` (SS1–SS7, AC1–AC8)
**Amends / Supersedes:**
- Supersedes the unbuilt / shadow-only sections of `2026-11-11-slack-intents-design.md` (tier-1 live graduation, queued `steer`, spec `amend`, `plan_review` / `split_proposed` replies) and consolidates the six `human.slack*` broker config blocks into `human.chat`.
- Amends `run_create` (`POST /v1/tasks` and `/mcp`) to derive `dataClass` server-side instead of refusing every non-`"public"` chat filing, and amends `ledger.Reservation` so a linked human's chat task charges both the human's daily budget and the chat principal's outer daily breaker.
- Amends `ai-native-ref`'s v5 Slack security model (SS1–SS7) by unifying it into Maku's provider-agnostic chat seam (`internal/chat`), moving thread state out of Kubernetes ConfigMaps into broker Postgres, and adding signed button `textHash` binding for free-text write actions.
**Scope:**
1. Provider-agnostic core chat seam (`internal/chat`, Postgres storage, `/api/chat/*` routes, `human.chat` config, per-person + aggregate ledger budgets, private-repo support).
2. Slack v5 adapter (`internal/chat/slack`: Socket Mode default + Hardened Events API, 1:1 DM cockpit, App Home dashboard, optional team-channel feed, zero Kubernetes API access).
3. Full async conversational loop (`plan_review`, `split_proposed`, `answer`, `stop`, `retry`/`retry_deeper`, queued `steer`, spec `amend`, `forge.push`, top-level `inbox`/`my tasks`/`help`, live Tier-1 `intent_classify`).
4. Explicit multi-chat adapter contract for future **Microsoft Teams** and **Matrix** adapters.
**Not in this spec:** Live mid-turn steering into a running agent (Invariant 8 / SS5 stays closed); shipping the Teams or Matrix adapter binaries (their contracts are specified here; their implementations belong to focused follow-up plans); auto-migrating historical `factory-slack-threads` ConfigMap entries.

---

## Executive Summary

Maku's current Slack integration behaves like a bolted-on intake bot with partial lifecycle wiring, a broad Kubernetes-backed confused-deputy surface, and six fragmented broker config blocks. This design promotes chat to a **first-class, provider-agnostic conversational interface** to the factory while hardening Slack under the v5 security model:

1. **Zero-ingress default + hardened deputy boundary:** `maku-slack` runs in **Socket Mode** by default (outbound WebSocket via `xapp-`, no public HTTP ingress, no stale Request URLs after cluster rebuilds). In **Events API** mode (Tier-2 Hardened), Slack's `signing-secret` moves **exclusively to `maku-broker`**, which verifies raw signed HTTP payloads, enforces a durable Postgres replay fence, and checks a cryptographic `textHash` bound into Confirm button values so a compromised adapter cannot forge clicks or alter user-authored free text. In Socket Mode (where Slack delivers no HMAC), `forge.push` approval buttons fail closed to a read-only link to the OIDC Room Web UI unless an operator explicitly enables `allowUnsignedDecisions: true` (surfacing a persistent `chat_unsigned_deputy` install banner warning).
2. **Zero Kubernetes API access in the chat adapter:** `room ↔ thread` mappings and replay protection move into broker Postgres (`chat_threads`, `chat_replay_fence`), deleting `factory-slack-threads`, `controller-runtime`, ServiceAccount token mounting, Role/RoleBinding, apiserver NetworkPolicy egress, and GitOps drift patches from `maku-slack`.
3. **Full async conversational loop — DM cockpit to merge:** Users can start tasks in a 1:1 DM (with dynamic per-user repository discovery and optional team-channel lifecycle feed), check `inbox` / `my tasks` / `help` at top level or in Slack App Home, plan first (`approve`/`revise`/`split`), accept or decline scoper splits, answer scoper questions, queue next-run `steer` notes (SI8, four-eyes preserved), `amend` the task specification (SI9), `stop`, `retry`/`retry_deeper`, and approve `forge.push` (when cryptographically verified or explicitly opted in). Tier-1 `intent_classify` graduates from shadow to live with strict author-only Confirm/Cancel cards on every write action.
4. **Private repositories & honest per-person budgets:** Broker and factory derive `dataClass` server-side (`internal` for private repos, `public` for public), gated behind three independent locks (`Repository.spec.privateCode.acknowledged`, `human.intake.plan.internal`, and per-provider `allowPrivateRepos: true`). Chat tasks filed by a linked human charge `github:<login>` under `budgets.perPerson` while preserving `system:<principal>` as an outer daily aggregate breaker.
5. **Clean multi-chat seam:** Broker storage (`chat_links`, `chat_threads`, `chat_replay_fence`), identity (`chat:<provider>:<workspace>/<user>`), routes (`/api/chat/*`), `ProofVerifier` interface, and `internal/chat` domain core are provider-agnostic so Microsoft Teams and Matrix plug in without re-plumbing broker, store, or factory.

```mermaid
flowchart TB
  subgraph Chat["Chat Platforms"]
    Slack["Slack Workspace"]
    Teams["Teams (future adapter)"]
    Matrix["Matrix (future adapter)"]
  end

  subgraph Adapter["maku-slack Pod (automountServiceAccountToken: false, zero K8s API)"]
    Core["internal/chat\n(router, state machine, webhook projector)"]
    SAdapt["internal/chat/slack\n(Socket Mode WSS | Events API edge,\nDM cockpit, App Home)"]
    Core --- SAdapt
  end

  subgraph Broker["maku-broker"]
    Proof["Chat ProofVerifier\n(Slack HMAC + Postgres replay fence +\nsigned textHash | unsigned policy)"]
    ChatAPI["/api/chat/* + /mcp\n(verify, threads, repos, links,\ndecide, plan, split, answer, stop,\nretry, steer, amend, intent_classify)"]
    PG[("Postgres\nchat_links, chat_link_codes,\nchat_threads, chat_replay_fence,\nevents (append-only)")]
    Proof --> ChatAPI --> PG
  end

  subgraph Factory["maku-factory"]
    FAPI["/v1/tasks, /v1/tasks/{id}/{plans,splits,answers,stops,retries}"]
    Ledger["Daily Budget Ledger\n(fleet + github:<login> + system:<sponsor>)"]
    FAPI --> Ledger
  end

  Slack <-->|"Socket Mode WSS (default)\nor Events API HTTPS"| SAdapt
  SAdapt -->|"Bearer JWT + raw signed payload\n(or unsigned transport header)"| Proof
  Broker -->|"Standard Webhooks\n(id-only, signed)"| Core
  ChatAPI -->|"mTLS :8082"| FAPI
```

---

## Current-State Audit: Live Bugs & Gaps Closed

The codebase audit verified eight concrete defects and missing wires in the current Slack implementation. Every item below is explicitly closed by this spec and its implementation plans:

| # | Verified gap / bug | Current code location | Resolution in this spec |
|---|---|---|---|
| 1 | Hardcoded `dataClass: "public"` blocks all private repos from Slack even when `human.intake.plan.internal` is configured | `internal/slackapp/broker.go:294`, `internal/humanapi/runcreate.go:44,199`, `internal/factory/api/tasks.go:157` | Derive `dataClass` server-side from repo visibility; require 3 explicit locks for private repos (§2.2) |
| 2 | `Plan first` and `split_proposed` UI buttons exist or factory routes exist, but broker & adapter have zero wiring for `plans`/`splits` | `internal/slackapp/proposal.go:633-634`, `internal/factory/api/acts.go:70-406` | Wire broker `/api/chat/plans` & `/api/chat/splits`, adapter cards, and thread-reply capture (§4.3) |
| 3 | Tier-1 `intent_classify` is permanently shadow-only (posts fallback text and drops the classification) and omits `retry_deeper` from the JSON schema | `internal/slackapp/intents.go:58-94`, `internal/humanapi/intentclassify.go:176-178` | Graduate Tier-1 to live when `intents: on`, add `retry_deeper` to schema, guard private repos with internal classifier route (§4.2) |
| 4 | Any user `@mention`ing the bot inside another author's open proposal thread overwrites the proposal in place and steals `Author` | `internal/slackapp/proposal.go:845-928` | Enforce strict author ownership on open proposal threads; non-authors receive an ephemeral/thread pointer to start their own thread (§4.5) |
| 5 | Non-author replies in filed threads still trigger `answerConfirm` and spend `tierOne` classifier budget | `internal/slackapp/app.go:673-686` | Restrict write-capture and `tierOne` classification to the task author/authorized linked actor; allow only read-only status replies for other linked repo readers (§4.5) |
| 6 | `channelRE` (`^[CG][A-Z0-9]{2,20}$`) rejects Slack DM channel IDs (`D...`) across adapter and broker | `internal/slackapp/app.go:47`, `internal/humanapi/slackdecide.go:74`, `internal/humanapi/slackacts.go:126` | Accept provider-validated channel/DM IDs (`^[CGD][A-Z0-9]{2,20}$` for Slack) with DM-scoped rules (§5.2) |
| 7 | `stopTask` / `retryTask` require `IsMaintainer(login)` whereas `cancel.go` allows the task's own starter under `MayStart` | `internal/factory/api/acts.go:513` vs `internal/factory/api/cancel.go:41-43` | Align `stop` / `retry` standing with `MayStart` for a task's own starter when `access.start: write` is configured (§2.4) |
| 8 | Interactive `room.pr_opened` omits the clickable PR URL, and `wholePlans` stores secondary rooms without `Author`/`Filer` | `internal/slackapp/app.go:1071-1072`, `internal/slackapp/proposal.go:1828-1834` | Format interactive PR opened lines with clickable URL (matching `upkeep.go`) and stamp `Author`/`Filer` on every secondary room in `wholePlans` (§4.6) |

---

## Owner Decisions (Q1–Q10)

Every architectural branch was settled during design review on 2026-11-29:

| ID | Question | Settled Decision | Rejected Alternatives |
|---|---|---|---|
| **Q1** | Multi-chat seam vs Slack-only | Generalize broker/store/factory seams now (`chat_links`, `chat:<provider>:<workspace>/<user>` with `slack:<team>/<user>` alias, `/api/chat/*`, `internal/chat` core + `internal/chat/slack` adapter) while keeping `maku-slack` binary and `charts/maku-slack` name. | Keep everything Slack-specific; or build full multi-adapter daemon now. |
| **Q2** | Post-filing action scope & Invariant 8 | Full async loop: `plan_review`, `split_proposed`, `answer`, `stop`, `retry`/`retry_deeper`, `forge.push` (when verified/opted-in), **plus** SI8 queued `steer` (next-run brief + four-eyes SI17) and SI9 spec `amend` (`KindTaskAmended` + GitHub mirror). No live mid-turn steering. | Minimal loop without `steer`/`amend`; or breaking Invariant 8 for live steering. |
| **Q3** | Conversational routing & confirmations | Two-tier router: filed threads use Tier-0 deterministic phrases + state-aware capture (`needs_author`/`plan_review`) → live Tier-1 `intent_classify`; every write intent always requires an author-only 10-min Confirm/Cancel card. Top level (DM/mention) handles `link`, `unlink`, `help`, `inbox`, `my tasks` at Tier-0 without invoking the planner. | Deterministic-only (no LLM classifier); or direct write execution without confirmation. |
| **Q4** | Personal DM cockpit & App Home | 1:1 DM intake with dynamic per-user eligible repo resolution, top-level DM commands, optional read-only team-channel feed for DM lifecycle summaries (SS6, no DM text), plus lightweight Slack App Home dashboard (`app_home_opened`). | Channel-only intake; or DM without App Home / team feed. |
| **Q5** | Transport & deputy hardening | Dual transport: **Socket Mode** default (zero ingress, confirm-gated lifecycle allowed, `forge.push` fails closed unless `allowUnsignedDecisions: true` + `chat_unsigned_deputy` banner); **Events API** Tier-2 Hardened (`signing-secret` exclusively in `maku-broker`, `POST /api/chat/verify` for non-action edge events, raw signed payloads + Postgres replay fence + signed button `textHash` binding for all writes). | Events API only; or keeping `signing-secret` in `maku-slack`. |
| **Q6** | Private repositories from chat | Remove client-chosen `dataClass`; derive server-side. Private repos from chat require ALL 3: `Repository.spec.privateCode.acknowledged: true`, `human.intake.plan.internal`, and per-provider `allowPrivateRepos: true` (default `false`). Private-repo `intent_classify` uses internal classifier route only (or skips Tier-1 cleanly). | Public-only forever; or allowing private repos automatically whenever `acknowledged: true`. |
| **Q7** | Thread store & zero-K8s adapter | Move `room ↔ thread` mappings (`chat_threads`) and replay fence (`chat_replay_fence`) into broker Postgres with `maku-broker retention` pruning. Delete ConfigMap, `controller-runtime`, RBAC, apiserver egress, and Flux/Argo drift patch from `maku-slack` (`automountServiceAccountToken: false`). No auto-migration of old ConfigMap entries. | Keep `factory-slack-threads` ConfigMap; or store state in an adapter-local SQLite/PVC. |
| **Q8** | Budgets & DM ceilings | Linked human chat tasks charge `github:<lowercase-login>` under `budgets.perPerson` while keeping `system:<principal>` as an outer daily aggregate breaker (both enforced atomically in the daily ledger). DM `max_cost` defaults to `min(workflow ceiling, principal.maxCostUSD)`; channel `max_cost` uses `min(workflow ceiling, channel.maxCostUSD, principal.maxCostUSD)`. | Charge only `system:<principal>` (shared team bucket); or require static per-user DM channel config. |
| **Q9** | Config & Helm UX | Consolidate the 6 `human.slack*` broker blocks into one provider-keyed `human.chat` block (legacy `human.slack*` accepted with deprecation warning for 1 release cycle). Safe defaults on enable (`allowPrivateRepos: false`, `allowUnsignedDecisions: false`). Use umbrella `global` values + `maku install` to eliminate cross-chart duplication. | Keep 6 separate `human.slack*` blocks; or hard-break existing config without deprecation window. |
| **Q10** | Deliverables | One unified design spec (Core Chat Seam + Slack v5 + explicit Teams & Matrix adapter contracts) + phased, PR-sized implementation plans for Core Chat Seam + Slack v5. | Split into separate unrelated specs; or plan Teams/Matrix code before Slack v5 lands. |

---

## §1. Provider-Agnostic Core Seam & Broker Storage

### 1.1 Postgres Schema (`internal/store/migrations/`)

All SQL remains exclusively in `internal/store`, parameterised (`$1`, `$2`). **`events` remains strictly append-only for `rooms_broker` (`SELECT, INSERT` + RLS, never `UPDATE` or `DELETE`).**

A new Atlas migration (next timestamp after `20261126120000_run_screenshots.sql`, re-hashed via `atlas migrate hash` and validated by `task migrations`) introduces generalized tables and migrates existing Slack link rows in place without downtime:

| Table | Primary Key / Unique | Columns | Grants (`rooms_broker` / `rooms_retention`) | Retention |
|---|---|---|---|---|
| `chat_links` | `(provider, workspace_id, user_id)` | `provider TEXT NOT NULL`, `workspace_id TEXT NOT NULL`, `user_id TEXT NOT NULL`, `sub TEXT NOT NULL`, `linked_at TIMESTAMPTZ NOT NULL`, `updated_at TIMESTAMPTZ NOT NULL` + index on `(sub)` | `rooms_broker`: `SELECT, INSERT, UPDATE, DELETE` (RLS on); `rooms_retention`: `SELECT, DELETE` | Retained until unlinked or `sub` removed |
| `chat_link_codes` | `code_hash BYTEA PRIMARY KEY` | `provider TEXT NOT NULL`, `workspace_id TEXT NOT NULL`, `user_id TEXT NOT NULL`, `created_at TIMESTAMPTZ NOT NULL`, `expires_at TIMESTAMPTZ NOT NULL`, `consumed_at TIMESTAMPTZ` | `rooms_broker`: `SELECT, INSERT, UPDATE, DELETE` (RLS on); `rooms_retention`: `SELECT, DELETE` | Pruned after `expires_at + 1 day` |
| `chat_threads` | `(provider, workspace_id, channel_id, thread_id)` + unique index on `(provider, workspace_id, room_id)` | `provider TEXT NOT NULL`, `workspace_id TEXT NOT NULL`, `channel_id TEXT NOT NULL`, `thread_id TEXT NOT NULL`, `room_id TEXT NOT NULL`, `repository TEXT NOT NULL`, `author_user_id TEXT NOT NULL`, `filer_user_id TEXT NOT NULL`, `is_dm BOOLEAN NOT NULL DEFAULT FALSE`, `feed_channel_id TEXT NOT NULL DEFAULT ''`, `feed_message_id TEXT NOT NULL DEFAULT ''`, `pinned_message_id TEXT NOT NULL DEFAULT ''`, `task_id TEXT NOT NULL DEFAULT ''`, `created_at TIMESTAMPTZ NOT NULL`, `updated_at TIMESTAMPTZ NOT NULL`, `expires_at TIMESTAMPTZ NOT NULL` | `rooms_broker`: `SELECT, INSERT, UPDATE, DELETE` (RLS on); `rooms_retention`: `SELECT, DELETE` | Default 30 days (`expires_at`, refreshed on activity); pruned by `maku-broker retention` |
| `chat_replay_fence` | `(provider, workspace_id, replay_key)` | `provider TEXT NOT NULL`, `workspace_id TEXT NOT NULL`, `replay_key TEXT NOT NULL`, `seen_at TIMESTAMPTZ NOT NULL`, `expires_at TIMESTAMPTZ NOT NULL` | `rooms_broker`: `SELECT, INSERT, DELETE` (RLS on); `rooms_retention`: `SELECT, DELETE` | `expires_at = seen_at + 10m` (double Slack's ±5 min skew); expired rows pruned on insert opportunistically and in `maku-broker retention` |

**Migration from `slack_links` / `slack_link_codes`:**
- Copy all existing rows from `slack_links` into `chat_links` with `provider = 'slack'`, `workspace_id = team_id`, `user_id = slack_user_id` (`ON CONFLICT DO NOTHING`).
- Copy unexpired `slack_link_codes` into `chat_link_codes` with `provider = 'slack'`.
- Keep `slack_links` and `slack_link_codes` tables dropped or read-only views? **Drop the legacy tables only in the next minor** OR replace `internal/store/slacklinks.go` with `internal/store/chatlinks.go` operating exclusively on `chat_links`/`chat_link_codes` after migrating rows in the same transactional migration, and drop `slack_links`/`slack_link_codes` only after verifying no rollback dependency (simplest safe migration: migrate data into `chat_links` / `chat_link_codes` in the migration and keep legacy tables dropped in a subsequent cleanup migration, or drop empty `slack_link_codes` immediately and keep `slack_links` untouched as a read-only backup table for one release). **Decision:** keep `slack_links` untouched for one release after copying rows into `chat_links`; drop `slack_link_codes` (codes expire in 10 min anyway); all Go store code reads/writes `chat_links` and `chat_link_codes` exclusively.

**Why `chat_threads` moves out of Kubernetes ConfigMaps (Q7):**
- Eliminates the `factory-slack-threads` 1 MiB ConfigMap ceiling and optimistic-lock contention.
- Removes `controller-runtime`, `client-go`, `Role`/`RoleBinding`, Kubernetes apiserver egress rules, and Flux/Argo CD drift patches from `maku-slack`.
- Sets `automountServiceAccountToken: false` on the `maku-slack` pod.
- Existing entries in `factory-slack-threads` are not auto-migrated; threads age out within 30 days and room links posted in Slack remain clickable.

### 1.2 Broker Chat API Surface (`/api/chat/*`)

All chat adapter calls authenticate as a configured **sponsored principal** (`human.chat.providers.<name>.principal`, which must be declared in `human.mcp.sponsored`). Legacy `/api/slack/*` routes remain registered as thin aliases delegating to `/api/chat/*` (with `provider = "slack"`) for one release cycle, logging a single startup deprecation warning if configured via `human.slack*`.

| Endpoint | Method | Purpose | Proof Required |
|---|---|---|---|
| `/api/chat/verify` | `POST` | Edge-event cryptographic verification (`url_verification`, `app_mention`, `message`, `app_home_opened`) so the adapter never holds `signing-secret` | Provider signature headers + raw body (Events API / signed providers) |
| `/api/chat/repos` | `GET` | Dynamic eligible repositories for `(provider, workspace, user)` — resolves `chat_links → sub → GitHub login → owned repos where user has write/MayStart`, plus per-repo `private`, `allowChatPrivate`, default workflow, and effective `maxCostUSD` | Sponsored bearer only (read-only; returns empty list if unlinked) |
| `/api/chat/threads` | `GET` / `PUT` | Lookup by `(provider, workspace, channel, thread)` or `(provider, workspace, room)`; upsert thread mapping (`channel`, `thread`, `room`, `author`, `filer`, `isDM`, `feedChannel`, `feedMessage`, `pinnedMessage`) | Sponsored bearer only; scoped strictly to the caller's configured `(provider, workspace)` |
| `/api/chat/threads/{room}` | `GET` / `PATCH` | Fetch or update metadata (`pinnedMessage`, `feedMessage`, `taskID`) for one room's thread | Sponsored bearer; scoped to `(provider, workspace)` |
| `/api/chat/decisions` | `POST` | Record a `forge.push` approval decision (`approve` / `deny`) | Full proof verification (Events API raw signed payload + replay fence; Socket Mode fails closed unless `allowUnsignedDecisions: true`) |
| `/api/chat/plans` | `POST` | Act on a `plan_review` pause (`approve` / `revise` / `split`) | Full proof verification (+ `textHash` binding for `revise`) |
| `/api/chat/splits` | `POST` | Act on a `split_proposed` pause (`accept` / `decline`) | Full proof verification |
| `/api/chat/answers` | `POST` | Submit a scoper clarification answer (`needs_author`) | Full proof verification (+ `textHash` binding) |
| `/api/chat/stops` | `POST` | Stop / cancel an open task | Full proof verification |
| `/api/chat/retries` | `POST` | Retry (`retry` or `retry_deeper`) a stalled/failed task | Full proof verification |
| `/api/chat/steers` | `POST` | Queue a next-run steering note (`DeliveryQueued`, SI8 + four-eyes SI17) | Full proof verification (+ `textHash` binding) |
| `/api/chat/amends` | `POST` | Append a task specification amendment (`KindTaskAmended`, SI9) + mirror GitHub issue comment | Full proof verification (+ `textHash` binding) |
| `/link/chat/{provider}` | `GET` / `POST` | Browser self-serve OIDC linking page (with `/link/slack` preserved as an alias redirecting/rendering `provider = "slack"`) | Human OIDC session (`oauth2-proxy`) |

Existing `/mcp` tools (`handoff`, `run_create`, `needs_list`, `rooms_list`, `room_summary`, `room_status`, `room_changes`, `room_pr`, `chat_link_code` / `slack_link_code`, `chat_unlink` / `slack_unlink`, `intent_classify`) remain on `POST /mcp` for sponsored principals, updated to accept `chat:<provider>:<workspace>/<user>` in `onBehalfOf` (with `slack:<team>/<user>` normalized to `chat:slack:<team>/<user>`).

---

## §2. Identity, Dynamic Repo Resolution, Private Repos & Budgets

### 2.1 Canonical Principal Identity

- Canonical `onBehalfOf` format: `chat:<provider>:<workspace>/<user>` (e.g. `chat:slack:T01234567/U01234567`, `chat:teams:<tenantId>/<aadObjectId>`, `chat:matrix:<homeserver>/<localpart>`).
- **Backward-compatible alias:** `slack:<team>/<user>` is accepted everywhere (`internal/humanapi`, `internal/bridgeapi`, `internal/factory/api`, `api/factory/v1alpha1`) and normalized to `chat:slack:<team>/<user>` before lookup.
- Every chat action resolves `chat_links(provider, workspace, user) → sub → GitHub login` (`ghidentity.Resolver`) at request time and checks `ActiveWindow` (freshness of the GitHub link). Unlinked or expired users fail closed with `not_linked` / `github_link_expired`.
- Audit trail on every room event (`Actor.Kind = ActorHuman`, `Actor.ID = sub`, or `Sponsored` actor metadata recording both `sub` and `chat:<provider>:<workspace>/<user>`) preserves the exact human who clicked Confirm.

### 2.2 Server-Derived `dataClass` & Three-Lock Private Repo Gate (Q6)

Client-supplied `dataClass` is **deprecated and ignored** on chat filings (`run_create` and `POST /v1/tasks` from sponsored chat principals). Instead, the broker and factory derive `dataClass` directly from the repository's GitHub visibility / `Repository` spec (`private: true → "internal"`, `private: false → "public"`):

1. **Public repository:** `dataClass = "public"` — permitted whenever the repository is owned by the factory and the linked human has standing (`MayStart`).
2. **Private repository from chat:** permitted **if and only if all three locks hold simultaneously**:
   - **Lock 1 (Repo owner consent):** `Repository.spec.privateCode.acknowledged: true` on the `Repository` CR (existing v4 D3 rule).
   - **Lock 2 (Internal planner route):** `human.intake.plan.internal` is configured in `maku-broker` so planning text from private repos never crosses an external/public-only model route.
   - **Lock 3 (Per-provider chat opt-in):** `human.chat.providers.<name>.allowPrivateRepos: true` in `maku-broker` (defaults to **`false`** for SaaS providers like Slack and Teams, because SaaS chat platforms retain message history on vendor infrastructure; self-hosted Matrix operators may opt in explicitly).
3. If any of the three locks is absent, the broker refuses cleanly with a distinct bounded reason code (`private_code_unacknowledged`, `private_planner_unavailable`, or `chat_private_repos_disabled`) and renders a clear one-line explanation in the chat thread pointing to the OIDC Web UI / `maku` CLI instead.
4. **Private-repo classifier guard:** When `intent_classify` is called on a room whose repository is private (`dataClass == "internal"`):
   - It routes **exclusively** over `human.chat.intents.internalURL` (with `internalAPIKeyFile`) if configured.
   - If no internal classifier route is configured, `intent_classify` returns `{intent: "unknown", reason: "private_classifier_unavailable"}` without calling the public classifier gateway; Tier-0 deterministic phrases and state-aware button/reply capture continue to work offline with zero LLM egress.

### 2.3 Dynamic Per-User Repository Resolution (`GET /api/chat/repos`)

Static channel-to-repository bindings (`channels:`) remain supported for team channels, but **1:1 DMs require no static channel entry**:
- The adapter calls `GET /api/chat/repos?provider=<p>&workspace=<w>&user=<u>` with its sponsored bearer.
- The broker computes the intersection of:
  1. Repositories owned by the factory and allowed by `sp.Repositories` (wildcard `["*"]` or explicit list — when `sp.Repositories` is configured, it remains the hard outer ceiling),
  2. Repositories where the linked human's current GitHub login passes `MayStart` (write access or maintainer per `access.start`),
  3. Private-repo eligibility (excludes private repos — or marks them `eligible: false, reason: "chat_private_repos_disabled"` — when Lock 1/2/3 fails).
- Shared helper with `GET /api/handoffs/repositories` (`internal/humanapi/handoff.go`) avoids duplicate access-check logic.
- In a DM, if the user has exactly 1 eligible repo, planning defaults to it automatically; if multiple, `handoff` infers from context or asks the single repo-choice gap question (using Slack interactive dropdown / buttons when ≤ 5 repos).

### 2.4 Budgets, DM Cost Ceilings & Starter Standing (Q8)

#### Atomic Three-Key Ledger Attribution (`internal/factory/ledger`)
Today `ledger.Reservation` holds `{Principal, Person}` where `Task` runs set `Principal = system:factory` and `Person = t.Sponsored()` (e.g. `system:slack-intake`), hiding the linked human's per-person daily cap.

We add an optional `Sponsor string `json:"sponsor,omitempty"`` field to `ledger.Reservation`:

```go
type Reservation struct {
    Principal   string `json:"principal"`         // fleet: system:factory (or direct API caller)
    Person      string `json:"person,omitempty"`  // linked human: github:<lowercase-login>
    Sponsor     string `json:"sponsor,omitempty"` // outer chat principal breaker: system:<principal>
    Room        string `json:"room,omitempty"`
    MaxMicroUSD int64  `json:"maxMicroUSD"`
    Repository  string `json:"repository,omitempty"`
    Role        string `json:"role,omitempty"`
    Branch      string `json:"branch,omitempty"`
}
```

- When a sponsored chat task carries a resolved GitHub login (`onBehalfOf` → `github:<login>`):
  - `Reservation.Principal = runs.PrincipalFactory` (checked against fleet `dailyUSD`)
  - `Reservation.Person = v1alpha1.Person(login)` (`github:<lowercase-login>`, checked against `budgets.perPerson.dailyUSD` when `budgets.perPerson.enabled`)
  - `Reservation.Sponsor = t.Sponsored()` (`system:<principal>`, **always enforced** against `sp.DailyUSD` as the outer aggregate daily circuit breaker, regardless of `budgets.enforcePrincipal`).
- `ledger.Reserve` checks `Person` first (`ErrPersonOverBudget`), then `Sponsor` (`ErrSponsorOverBudget`), then `Principal` (`ErrOverBudget`), and writes one single `reserved.<runId>` key in one atomic ConfigMap `Update` (`resourceVersion` CAS).
- `dayUsage` sums reservations matching `v.Principal == key || v.Person == key || v.Sponsor == key`.
- `internal/factory/meter` settles actual spend into `spent` for all non-empty keys (`Principal`, `Person`, `Sponsor`) on the same tick, and `runs.TaskPayer` reports `Person` (when linked) so attribution metrics (`maku_factory_run_charge_info`) credit the human while preserving the `sponsor` aggregate breaker.
- For sponsored tasks without a linked human (e.g. machine-only principals like RunLore or CI bots), `Sponsor` stays empty and `Person = t.Sponsored()` (100% backward compatible).

#### Effective `max_cost` Derivation
- **In a bound team channel:** `max_cost = min(workflowCeiling, channel.maxCostUSD, principal.maxCostUSD)`.
- **In a 1:1 DM (no static channel cap):** `max_cost = min(workflowCeiling, principal.maxCostUSD)` (where `workflowCeiling` is the selected workflow/class task ceiling from the factory catalogue, falling back to `principal.maxCostUSD` if no class cap is lower).
- Confirmed plans continue to display the exact estimated/ceiling USD figure before the user clicks **Confirm**.

#### Starter Standing for `stop` and `retry`
- `internal/factory/api/acts.go` (`stopTask` and `retryTask`) is aligned with `internal/factory/api/cancel.go`: a linked human may stop or retry a task if **either** `rc.IsMaintainer(login)` **or** (`t.Spec.Starter == v1alpha1.Person(login)` **and** `rc.MayStart(ctx, login)` — i.e., the task's own starter still holds GitHub write access when `access.start: write` is enabled).

---

## §3. Dual Transport & Broker-Authoritative Proof Verification (Q5 / SS1–SS7)

### 3.1 Threat Model: Confused-Deputy Prevention

The chat adapter pod (`maku-slack`) sits at the network boundary to an external SaaS provider. If an attacker compromises the adapter pod (memory read, RCE, or tampered binary), they hold the adapter's sponsored OIDC/JWT token, which is trusted only to **relay** user intent — never to **invent** approvals or rewrite user instructions.

| Transport Mode | Where `signing-secret` Lives | Inbound Public Ingress | Lifecycle Writes (`Confirm`, `plan`, `split`, `answer`, `stop`, `retry`, `steer`, `amend`) | `forge.push` Approval Buttons |
|---|---|---|---|---|
| **Socket Mode** (`transport: socket`, **default** for Tier-1 Pilot & Sovereign) | Not used (`xapp-` app-level token in adapter only) | **None** (`expose.slack` omitted; zero public URL) | Allowed (each write requires explicit author Confirm click; broker still checks `chat_links`, GitHub `MayStart`/`IsMaintainer`, room membership, and four-eyes) | **Fail-closed by default**: adapter renders read-only summary + link to OIDC Room Web UI. Opt-in via `allowUnsignedDecisions: true` raises `chat_unsigned_deputy` install banner warning (SS4). |
| **Events API** (`transport: events`, **Tier-2 Hardened**) | **Exclusively in `maku-broker`** (never mounted in `maku-slack`) | HTTPS webhook ingress (`expose.slack` / HTTPRoute) | Broker verifies raw signed HTTP payload (`X-Slack-Signature` + `X-Slack-Request-Timestamp`), checks Postgres `chat_replay_fence`, parses actor/action from verified bytes, and checks `textHash` binding | **Allowed** — broker verifies raw signed interactive payload, replay fence, linked human, repo maintainer standing, four-eyes, and push bundle `digest` (HR28) |

### 3.2 Edge Verification (`POST /api/chat/verify`)

In Events API mode, `maku-slack` never mounts Slack's `signing-secret`. To handle non-action edge events (`url_verification` challenges, `app_mention`, `message`, `app_home_opened`, slash commands) without delaying Slack's 3-second ACK window:
- `maku-slack` sends the raw request body (capped at 1 MiB) and signature headers (`X-Slack-Signature`, `X-Slack-Request-Timestamp`) to in-cluster `POST /api/chat/verify` over the existing broker client connection (2 s timeout, < 1 ms local HMAC-SHA256 verification).
- `maku-broker` verifies the HMAC-SHA256 signature and ±5 min timestamp window against the mounted `signingSecretFile` (read at use so secret rotation needs no restart) and returns `200 {"ok": true, "workspace": "<team_id>"}` or `401 {"ok": false}`.
- Non-action events do not consume replay-fence rows (Slack retries on slow ACKs; adapter deduplicates on `event_id` in memory).

### 3.3 Broker-Authoritative Action Verification & Signed `textHash` Binding

Every state-changing `/api/chat/{decisions,plans,splits,answers,stops,retries,steers,amends}` request sends a structured envelope:

```json
{
  "provider": "slack",
  "transport": "events",
  "room": "r-...",
  "action": "steer",
  "text": "Also add a unit test for empty headers",
  "proof": {
    "headers": {
      "X-Slack-Signature": "v0=...",
      "X-Slack-Request-Timestamp": "1764420000"
    },
    "rawBodyBase64": "..."
  }
}
```

In **Events API** mode, `maku-broker` **ignores any top-level actor/workspace/action claims** and executes the following strict verification pipeline before any side effect:
1. **Size & clock skew check:** Decode `rawBody` (≤ 1 MiB); reject if `|now - timestamp| > 5m`.
2. **Cryptographic proof check:** Delegate to `ProofVerifier.Verify(ctx, provider, workspace, proof)` — for Slack, constant-time HMAC-SHA256 over `v0:<ts>:<rawBody>` using `signingSecretFile` (re-read at use).
3. **Durable replay fence (`chat_replay_fence`):** Derive `replayKey = sha256(provider || workspace || signature || action_ts || trigger_id)` and `INSERT ... ON CONFLICT DO NOTHING` with `expires_at = now + 10m`. A conflict returns `409 replay_detected` (SS3).
4. **Authoritative parsing:** Parse `team.id`, `user.id`, `channel.id`, `message.ts` / `container.thread_ts`, `actions[0].action_id`, and `actions[0].value` **solely from the verified `rawBody`**. Reject if `team.id` does not match the provider's configured `workspaceID`.
5. **Signed `textHash` binding (free-text tamper prevention):** For actions carrying user-authored free text (`answer`, `steer`, `amend`, `plan:revise`), the Confirm button's `value` embedded in Slack's interactive payload MUST include `"th":"<first 32 hex chars of sha256(canonicalText)>"` (written when the Confirm card was posted, and echo-signed by Slack when the user clicks Confirm). The broker computes `sha256(req.Text)` and rejects with `400 text_hash_mismatch` if it does not match the verified button value. Thus even a fully compromised `maku-slack` pod cannot silently swap `"fix typo"` into `"exfiltrate secrets"` between Confirm click and broker API call.
   - Additionally, for `Confirm` of a `handoff` plan (filing a new task), the Confirm button `value` binds `handoffID` and `planHash` (signed by Slack); the broker reads the stored plan from Postgres `handoffs` by `(handoffID, planHash)` rather than trusting adapter-supplied title/text.
6. **Redaction first:** Run `redact` on `req.Text` before any store write, factory call, log, or error. If secrets are found, refuse cleanly (`400 secret_detected`).
7. **Authorization & four-eyes:** Resolve `chat_links → sub → GitHub login`, check `ActiveWindow`, repository standing (`MayStart` / `IsMaintainer`), room membership, and four-eyes (`ApprovalRequestedPayload.Prompters` for `forge.push`, plus SI17 four-eyes for `steer`).

In **Socket Mode** (`transport: socket`), the broker verifies that the provider's config explicitly sets `transport: socket`:
- If `transport` in config is `events`, an unsigned `transport: socket` request is **always rejected (`403 proof_required`)** — an attacker cannot downgrade a hardened Events API install to unsigned mode!
- If `transport` in config is `socket`:
  - `POST /api/chat/decisions` (`forge.push`) returns `403 unsigned_decisions_disabled` unless `allowUnsignedDecisions: true` is set.
  - All other confirm-gated lifecycle routes (`plans`, `splits`, `answers`, `stops`, `retries`, `steers`, `amends`) accept the sponsored principal's verified identity envelope (`workspace`, `user`, `channel`, `thread`, `action`, `text`) and still enforce every broker-side check: `chat_links`, `ActiveWindow`, GitHub `MayStart`/`IsMaintainer`, redaction, room/task ownership, and four-eyes.

### 3.4 Install Banner Warning (`chat_unsigned_deputy`)

When any configured chat provider runs with `transport: socket` **and** `allowUnsignedDecisions: true`:
- `maku-broker` automatically adds `config.UnsafeChatUnsignedDeputy` (`"chat_unsigned_deputy"`) to `GET /api/install`'s `unsafe` array (just like `db_single_replica` and `db_backups_off` in `internal/config/config.go:954-955`).
- `web/src/install-banner.ts` displays a persistent warning banner:
  > `"Chat push approvals run over an unsigned transport (allowUnsignedDecisions is set): a compromised chat adapter could forge forge.push decisions. Switch to Events API mode or approve pushes in the Room UI."`
- Socket Mode with `allowUnsignedDecisions: false` (the default) emits **no** warning banner, because `forge.push` fails closed to the OIDC Room Web UI.

---

## §4. `internal/chat` Core Engine & First-Class Conversational Loop

### 4.1 Package Split (Maku Pipeline-Stage Shape)

```
internal/chat/                 # Provider-agnostic domain core (zero Slack SDK imports)
  types.go                     # Event, Action, Card, Button, ThreadRef, Actor, ConfirmPayload
  provider.go                  # Provider interface (send, update, ephemeral, modal/blocks, verify)
  router.go                    # Top-level Tier-0 + filed-thread Tier-0 / state-capture / Tier-1
  confirm.go                   # 10-min author-only confirm state + textHash calculation
  proposal.go                  # Handoff planning state machine (author-isolated)
  threads.go                   # Broker /api/chat/threads HTTP client (replaces K8s ConfigMap)
  projector.go                 # Outbound Standard Webhooks -> chat thread + optional team feed
  commands.go                  # Top-level link, unlink, help, inbox, my tasks formatters
  broker.go                    # Broker /mcp & /api/chat/* HTTP client

internal/chat/slack/           # Slack v5 adapter (only package speaking Slack API / Block Kit)
  adapter.go                   # Implements chat.Provider (Block Kit rendering, reactions, pins)
  socket.go                    # Socket Mode WSS client (apps.connections.open, auto-reconnect, ack)
  events.go                    # Events API HTTP handler (calls broker /api/chat/verify, raw forwarding)
  home.go                      # App Home dashboard (views.publish on app_home_opened)
  config.go                    # Strict YAML/JSON Load + ApplyDefaults + Validate
```

`cmd/maku-slack` and `internal/app/slackapp.go` stay thin entry points wiring `internal/chat` + `internal/chat/slack`. (Existing `internal/slackapp` is migrated cleanly into `internal/chat` + `internal/chat/slack`.)

### 4.2 Two-Tier Conversational Router (Q3)

```mermaid
flowchart TD
  Msg["Incoming chat message"] --> Scope{"Inside a filed\nroom thread?"}

  Scope -->|"No (DM or @factory mention)"| Top0{"Top-level Tier-0?\nlink | unlink | help |\ninbox | my tasks"}
  Top0 -->|"Match"| TopExec["Execute immediately\n(zero LLM / planner spend)"]
  Top0 -->|"No match"| Handoff["Enter handoff planner\n(resolve repo, ask ≤1 gap,\npost Confirm/Cancel card)"]

  Scope -->|"Yes (filed room thread)"| Auth{"Author or\nauthorized reader?"}
  Auth -->|"Unlinked / no repo read"| Ignore["Ignore or ephemeral link prompt"]
  Auth -->|"Non-author linked reader"| ReadOnly["Read-only Tier-0 only\n(status / pr / changes / needs)"]
  Auth -->|"Task author / maintainer"| StateCap{"Room paused on\nneeds_author or\nplan_review?"}

  StateCap -->|"Yes (and not a read phrase)"| ConfirmCard["Post author-only 10-min\nConfirm/Cancel card\n(with signed textHash)"]
  StateCap -->|"No"| Thread0{"Filed-thread Tier-0?\nstatus | pr | changes | needs |\nstop | retry | retry deeper |\nsteer: ... | amend: ..."}
  Thread0 -->|"Read match"| ReadAnswer["Answer immediately\nfrom broker read API"]
  Thread0 -->|"Write match"| ConfirmCard
  Thread0 -->|"Miss & intents: on"| Tier1["Call broker intent_classify\n(tier-light; internal route if private repo;\nSI4 verbatim substring span check)"]
  Tier1 -->|"Read intent >= minConfidence"| ReadAnswer
  Tier1 -->|"Write intent >= minConfidence"| ConfirmCard
  Tier1 -->|"unknown / low conf / cap hit"| Fallback["Post concise help hint\n(no action taken)"]
```

**Top-level Tier-0 commands (DM or `@factory <cmd>`, zero LLM cost):**
- `link` / `unlink`: self-serve OIDC account linking (`chat_link_code` / `chat_unlink`).
- `help`: short cheat sheet of DM commands, thread phrases, and web UI URL.
- `inbox` / `needs me` / `what needs me`: calls `needs_list` on behalf of the linked user and renders actionable items (pending `forge.push`, `plan_review`, `split_proposed`, `needs_author`) with deep links to the Slack thread and Room UI.
- `my tasks` / `tasks` / `status`: calls `rooms_list` filtered to the user's open/recent tasks with phase, repo, PR link, and thread link.

**Tier-1 `intent_classify` graduation & fixes:**
- Remove shadow-only drop in `internal/slackapp/intents.go`: when `intents: on`, classifications meeting `minConfidence` (default `0.7`) and passing the verbatim substring span rule (SI4) **execute**:
  - Read intents (`status`, `needs`, `changes`, `pr`) answer immediately.
  - Write intents (`stop`, `retry`, `retry_deeper`, `answer`, `plan_approve`, `plan_revise`, `plan_split`, `split_accept`, `split_decline`, `steer`, `amend`) **always post an author-only 10-min Confirm/Cancel card** carrying the verbatim extracted span and its `textHash`.
- Keep `intents: shadow` available as an explicit opt-in mode for operators who want to collect labelled samples first; default when classifier is wired is `intents: on`.
- Fix `intentClassifyOutput` JSON schema in `internal/humanapi/intentclassify.go:176-178` to include `retry_deeper`, `plan_approve`, `plan_revise`, `plan_split`, `split_accept`, `split_decline`, `steer`, and `amend` (synced 1:1 with `internal/intent/intent.go` constants, pinned by a unit test so schema and enum can never drift again).
- Enforce the private-repo guard (§2.2): if the room's repo is private and `internalURL` is unset, skip Tier-1 cleanly.

### 4.3 Full Post-Filing Async Action Matrix (Q2)

Every write action executes **only** on an explicit Confirm button click (never directly from free text):

| Action | Trigger (Button or Text → Confirm) | Broker Endpoint | Factory / Store Side Effect | Invariant 8 / Four-Eyes |
|---|---|---|---|---|
| `plan_review: approve` | Card button `[Approve plan]` or `"approve plan"` → Confirm | `POST /api/chat/plans` | `POST /v1/tasks/{task}/plans` (`action: approve`) | Async pause; starts implementer |
| `plan_review: revise` | Card button `[Revise]` or thread reply while paused → Confirm (`textHash`) | `POST /api/chat/plans` | `POST /v1/tasks/{task}/plans` (`action: revise, note`) | Async pause; re-plans next run |
| `plan_review: split` | Card button `[Split]` or `"split"` → Confirm | `POST /api/chat/plans` | `POST /v1/tasks/{task}/plans` (`action: split`) | Async pause; triggers splitter |
| `split_proposed: accept` | Card button `[Accept split]` or `"accept split"` → Confirm | `POST /api/chat/splits` | `POST /v1/tasks/{task}/splits` (`action: accept`) | Async pause; files child tasks |
| `split_proposed: decline` | Card button `[Keep as one]` or `"decline split"` → Confirm | `POST /api/chat/splits` | `POST /v1/tasks/{task}/splits` (`action: decline`) | Async pause; runs whole task |
| `needs_author: answer` | Thread reply while paused or `"answer: ..."` → Confirm (`textHash`) | `POST /api/chat/answers` | `POST /v1/tasks/{task}/answers` | Async pause; resumes scoper |
| `stop` | `"stop"` / `"cancel"` → Confirm | `POST /api/chat/stops` | `POST /v1/tasks/{task}/stops` | Maintainer OR starter with `MayStart` |
| `retry` / `retry_deeper` | `"retry"` / `"retry deeper"` → Confirm | `POST /api/chat/retries` | `POST /v1/tasks/{task}/retries` (`deeper: bool`) | Maintainer OR starter with `MayStart` |
| `steer` (SI8) | `"steer: <note>"` / `"next run: <note>"` → Confirm (`textHash`) | `POST /api/chat/steers` | Appends `envelope.Message{Kind: KindChat, Delivery: DeliveryQueued, Text}` (redacted) to room log | **Never interrupts or injects into a live turn.** Quoted in next run's brief via `brief.Build`. Adds author to room prompters so **four-eyes (SI17)** blocks self-approval of that run's `forge.push`. |
| `amend` (SI9) | `"amend: <spec change>"` → Confirm (`textHash`) | `POST /api/chat/amends` | Appends `envelope.Message{Kind: KindTaskAmended, Delivery: DeliveryNone, Text}` (redacted) to room log + posts mirrored comment on GitHub issue as factory App | Quoted in a dedicated `"Task amendments since the task was filed:\n"` section inside the `ROOM-DATA-<nonce>` fence of **every subsequent run's brief** in `brief.Build`. |
| `forge.push` decide | Card buttons `[Approve push]` / `[Deny push]` (Events API or `allowUnsignedDecisions: true`) | `POST /api/chat/decisions` | Records `approval_decided` bound to push bundle `digest` (HR28) | Maintainer only, four-eyes enforced, unsigned transport fails closed by default (SS4). |

### 4.4 `KindTaskAmended` & `brief.Build` Contract (SI9)

- Add `KindTaskAmended MessageKind = "task_amended"` in `internal/envelope/payloads.go` (additive within C4 v1; `MessagePayload.Validate` permits `KindTaskAmended` with `Delivery == DeliveryNone` and bounded `Text` ≤ 2 KiB, redacted prior to append).
- Update `brief.Build(roomID, role, evs, queued, nonce)` in `internal/brief/brief.go` to collect all `KindTaskAmended` events in chronological order and render them inside the existing `ROOM-DATA-<nonce>` untrusted-data fence before `queued` notes, bounded by `maxQuote` total bytes (newest preserved if truncated, pointing to `room_read`).
- `POST /api/chat/amends` also forwards an amendment mirror request to `maku-factory` (`POST /v1/tasks/{task}/amends`) so the GitHub issue remains the complete human-readable record of scope changes (redacted, attributed to `@<github-login>`).

### 4.5 Strict Author Isolation (Fixes Bugs #4 and #5)

- **Open proposal threads (pre-filing):** Every open proposal in `internal/chat/proposal.go` is keyed by `(provider, workspace, channel, thread)` and binds `AuthorUserID`. If any user other than `AuthorUserID` mentions the bot or replies in that proposal thread, the adapter **never modifies the proposal** and posts an ephemeral notice (or short thread hint) telling them to start their own mention/DM. Only `AuthorUserID` can answer gaps, revise the draft, or click Confirm/Cancel.
- **Filed room threads (post-filing):**
  - Non-authors who are linked repo readers may run **read-only Tier-0 queries** (`status`, `pr`, `changes`, `needs`) — verified by the broker on every call.
  - Non-authors **cannot** trigger state-aware `answer`/`plan_review` capture or spend `tierOne` classifier calls, unless they are a repository maintainer responding to a maintainer-only card (`forge.push` approval where four-eyes *requires* a second maintainer!).
  - Confirm cards for write intents (`answer`, `plan`, `split`, `stop`, `retry`, `steer`, `amend`) bind `RequestedByUserID` in the signed button payload and reject clicks from any other user with an ephemeral `"Only the requester can confirm this action."`

### 4.6 Interactive PR Links & Multi-Issue (`wholePlans`) Attribution (Fixes Bug #8)

- Interactive `room.pr_opened` webhook projection renders `<PR_URL|Pull request #N>` (using the broker-supplied canonical PR URL, matching `upkeep.go`) rather than plain text `"Pull request #N opened."`.
- When `wholePlans` files multiple issues (issues 2..N), every secondary room row inserted into `chat_threads` stamps the original `author_user_id`, `filer_user_id`, and `is_dm` flag so subsequent mentions and webhook updates preserve user attribution.

---

## §5. Slack v5 Adapter (`internal/chat/slack`)

### 5.1 Dual Transport Configuration

`maku-slack` supports `transport: socket` (default) and `transport: events`:

- **Socket Mode (`transport: socket`):**
  - Reads `appTokenFile` (`xapp-...` with `connections:write`) and `botTokenFile` (`xoxb-...`) at use (no secrets on argv).
  - Opens an outbound TLS WebSocket via `apps.connections.open` (Slack's standard Socket Mode protocol) using `internal/httpx` for the REST call and `nhooyr.io/websocket` / `github.com/coder/websocket` (already in `go.mod`!) with bounded reconnect backoff, ping/pong liveness, clean `disconnect` refresh handling (Slack rotates Socket Mode connections every ~2–4 hours with a `refresh_requested` frame), and immediate envelope ACK (`envelope_id`) before async dispatch on a bounded worker pool.
  - Serves only internal `/webhooks` (from `maku-broker` over cluster network) and `/healthz` / `/readyz` / `/metrics` on loopback/ops port — **zero public ingress listener needed**.
  - Required Slack App scopes: `connections:write` (App-Level Token) + Bot Token scopes `app_mentions:read`, `chat:write`, `im:history`, `im:read`, `im:write`, `channels:history`, `groups:history`, `pins:write`, `reactions:write`, `users:read` (and `app_home_opened` event subscription).
- **Events API (`transport: events`):**
  - Serves `/slack/events` and `/slack/interactions` over HTTPS/ingress.
  - **Does NOT mount `signing-secret` (`signingSecretFile` is refused if set on `maku-slack` config!).**
  - Every incoming HTTP request is read with `io.LimitReader(r.Body, 1<<20)` (1 MiB cap):
    - Non-action events (`url_verification`, `event_callback`) call `POST /api/chat/verify` before processing.
    - Interactive actions (`block_actions`) forward the raw bytes + `X-Slack-Signature` + `X-Slack-Request-Timestamp` verbatim inside `proof` to the target `/api/chat/*` broker route.

### 5.2 Personal 1:1 DM Cockpit & Optional Team-Channel Feed (Q4 / SS6)

- **DM channel detection:** Slack DM channel IDs (`D...`) are accepted alongside public (`C...`) and private (`G...`) channels.
- **Zero-config DM intake:** A user messages the bot directly in their 1:1 DM. No `channels:` entry is required.
  - Top-level Tier-0 commands (`link`, `unlink`, `help`, `inbox`, `my tasks`) answer immediately in the DM.
  - Any other message enters `handoff` planning using `GET /api/chat/repos` to discover eligible repositories for that linked user.
  - Every DM task runs in its own Slack thread rooted at the user's initiating DM message (so multiple concurrent DM tasks stay cleanly separated).
- **Optional read-only team-channel feed (SS6):**
  - Configured via `dmFeedChannel: "C..."` (or per-repo `feedChannel`) in `maku-slack` config.
  - When a DM-originated task is filed, reaches `plan_review`/`needs_author`/`forge.push`, opens a PR, or completes/fails, the projector posts/updates **one concise lifecycle summary line** in the feed channel: repository, issue/PR link, phase, Room UI link, and GitHub `@login` — **never the raw DM prompt text or DM conversation replies**.
  - Feed messages carry no interactive write buttons (read-only awareness).

### 5.3 Lightweight Slack App Home Dashboard (`app_home_opened`)

- Subscribes to Slack's `app_home_opened` event (`tab == "home"`).
- Calls the broker's existing read-only `/mcp` tools (`needs_list` + `rooms_list`) on behalf of `chat:slack:<team>/<user>`, plus a fast `chat_link` status check.
- Publishes a clean Block Kit Home View (`views.publish`) containing:
  1. **Account status:** linked GitHub `@login` + `[Unlink]` (or `[Link GitHub Account]` button if unlinked).
  2. **Needs your attention:** pending `forge.push`, `plan_review`, `split_proposed`, `needs_author` items with deep links to their Slack thread and Room UI.
  3. **Your active tasks:** up to 10 open rooms with phase badge, repo, PR link, and `[Open Room]` link.
  4. **Quick hint:** `"DM me any task to start, or type inbox / my tasks / help."`
- Purely read-only UI inside `internal/chat/slack/home.go`; requires zero new broker APIs.

---

## §6. Multi-Chat Adapter Contract (Slack, Microsoft Teams, Matrix)

To make Teams and Matrix clean plug-ins rather than rewrites, `maku-broker` and `internal/chat` expose two narrow contracts:

### 6.1 Broker `ProofVerifier` Registry (`internal/humanapi/chatproof.go`)

```go
// VerifiedAction is the broker-authoritative action extracted solely from a cryptographically
// verified provider payload (never from adapter-supplied JSON fields).
type VerifiedAction struct {
    Provider    string // "slack" | "teams" | "matrix"
    WorkspaceID string // Slack team_id | Teams tenant_id | Matrix homeserver
    ChannelID   string // Slack channel/DM | Teams conversation_id | Matrix room_id
    ThreadID    string // Slack thread_ts | Teams replyToId | Matrix thread_root_event_id
    UserID      string // Slack U... | Teams AAD objectId | Matrix @user:server
    ActionID    string // e.g. "confirm:steer", "decide:approve", "plan:approve"
    Value       []byte // provider-echoed button/card payload (holds handoffID/planHash/textHash/approvalID)
    ReplayKey   string // deterministic unique key inserted into chat_replay_fence
    Signed      bool   // true when cryptographically verified by broker; false on unsigned transports
}

type ProofVerifier interface {
    Provider() string
    VerifyEdge(ctx context.Context, cfg ProviderConfig, proof RawProof) (workspaceID string, err error)
    VerifyAction(ctx context.Context, cfg ProviderConfig, proof RawProof) (VerifiedAction, error)
}
```

### 6.2 Adapter `chat.Provider` Interface (`internal/chat/provider.go`)

```go
type Provider interface {
    Name() string
    PostMessage(ctx context.Context, ref ThreadRef, msg Message) (messageID string, err error)
    UpdateMessage(ctx context.Context, ref ThreadRef, messageID string, msg Message) error
    PostEphemeral(ctx context.Context, ref ThreadRef, userID string, text string) error
    PostCard(ctx context.Context, ref ThreadRef, card Card) (messageID string, err error)
    PinMessage(ctx context.Context, ref ThreadRef, messageID string) error
    Run(ctx context.Context, onEvent func(context.Context, IncomingEvent)) error
}
```

### 6.3 Provider Mapping Table (Slack vs Teams vs Matrix)

| Capability | **Slack v5** (implemented in Phases 1–4) | **Microsoft Teams** (follow-up adapter) | **Matrix** (follow-up adapter) |
|---|---|---|---|
| **Canonical `onBehalfOf`** | `chat:slack:<team_id>/<user_id>` | `chat:teams:<tenant_id>/<aad_object_id>` | `chat:matrix:<homeserver>/<localpart>` |
| **Transport** | Socket Mode WSS (default, zero ingress) OR Events API HTTPS (hardened) | Bot Framework HTTPS webhook (`POST /api/messages`) | Outbound `/sync` long-poll (`GET /_matrix/client/v3/sync`, zero ingress, sovereign-friendly) |
| **Broker Cryptographic Proof** | Events API: HMAC-SHA256 (`signingSecretFile` in broker) + Postgres `chat_replay_fence` + `textHash`. Socket Mode: unsigned (SS4 applies). | **Bot Framework JWT** (`Authorization: Bearer <token>` on Activity) verified in `maku-broker` against Microsoft OpenID/JWKS (`aud == appID`, `serviceUrl` pinned, `activity.id` in `chat_replay_fence`, `aadObjectId` + `conversation.tenantId` parsed from verified body + `textHash` in Adaptive Card `Action.Submit.data`). | **Unsigned transport (same SS4 rule as Slack Socket Mode):** Matrix client-server `/sync` carries no end-user cryptographic signature verifiable by broker against a compromised bot pod. Homeserver trust requires: (a) adapter verifies bot identity via `GET /_matrix/client/v3/account/whoami`, (b) invite-only rooms (prevents arbitrary external spoofed reactions), (c) sender anchored strictly to `event.sender` (never client-supplied metadata). **`forge.push` fails closed to OIDC Room UI by default** (opt-in `allowUnsignedDecisions: true` raises `chat_unsigned_deputy` banner). |
| **Interactive Cards / Confirm UX** | Block Kit buttons with JSON `value` (`{act, id, th}`) | Adaptive Cards v1.5 `Action.Submit` with typed `data` (`{act, id, th}`) | Text/HTML card + reaction confirmations (`✅` / `❌` on the confirm event ID, verified against `event.sender == author` and `relates_to.event_id`) or reply command |
| **Private Repos Default** | `allowPrivateRepos: false` (SaaS) | `allowPrivateRepos: false` (SaaS) | `allowPrivateRepos: false` by default; sovereign/self-hosted Synapse/Conduit operators can opt in to `true` safely |
| **DM & Home Cockpit** | 1:1 DM (`D...`) + App Home (`views.publish`) | 1:1 Personal Chat (`conversationType: "personal"`) + optional Personal Tab | 1:1 Direct Room (`is_direct: true`, invite-only) |
| **Broker / Store Changes Needed** | Built in Phase 1 | Zero schema changes; register `teams` `ProofVerifier` + `maku-teams` binary | Zero schema changes; register `matrix` `ProofVerifier` + `maku-matrix` binary |

---

## §7. Consolidated `human.chat` Broker Config & Umbrella Helm UX (Q9)

### 7.1 Consolidated Broker Config (`internal/config/config.go`)

The six fragmented `human.slack*` blocks (`slackLink`, `slackDecide`, `slackStop`, `slackRetry`, `slackAnswer`, `slackIntents`) consolidate into one `human.chat` block:

```yaml
human:
  chat:
    intents:                       # optional; enables Tier-1 intent_classify for all chat providers
      url: http://maku-gateway.maku.svc.cluster.local:8080/clients/classifier/v1
      apiKeyFile: /var/run/secrets/classifier/token
      internalURL: ""              # optional; required for Tier-1 classification on private repos
      internalAPIKeyFile: ""
      mode: on                     # on (default when url set) | shadow | off
      minConfidence: 0.7
      confirmTTL: 10m
      maxInputChars: 2000
      dailyCalls: 500
      perUserPerHour: 20
      retentionDays: 30
    providers:
      slack:
        enabled: true
        principal: slack-intake    # must exist in human.mcp.sponsored
        workspaceID: T01234567     # Slack team ID
        transport: socket          # socket (default) | events
        signingSecretFile: ""      # required when transport == events; forbidden when socket
        allowPrivateRepos: false   # default false (Lock 3)
        allowUnsignedDecisions: false # default false (SS4); true under socket raises chat_unsigned_deputy
        linkRepository: owner/repo # optional; if empty, uses first owned repo for GitHub App login display
```

**Backward compatibility & safe defaults:**
- Turning `providers.slack.enabled: true` automatically enables self-serve linking, DM intake, thread storage, and all lifecycle routes (`plans`, `splits`, `answers`, `stops`, `retries`, `steers`, `amends`), plus `decisions` (subject to transport/SS4 rules) and `intents: on` when `human.chat.intents.url` is set.
- Legacy `human.slackLink`, `human.slackDecide`, `human.slackStop`, `human.slackRetry`, `human.slackAnswer`, and `human.slackIntents` remain accepted for **one release cycle**: `ApplyDefaults` synthesizes `human.chat.providers.slack` from them (defaulting legacy setups to `transport: events` ONLY if `signingSecretFile` is provided, else warning and mapping cleanly) and appends a deprecation warning to `cfg.Warnings`. Declaring *both* `human.chat.providers.slack` and any legacy `human.slack*` fails `Validate()` with a clear conflict error.

### 7.2 Umbrella Helm Chart & `maku install` Consolidation

In `charts/agent-factory` (umbrella), `charts/maku`, `charts/maku-slack`, and `charts/maku-factory`:
- **Single-source `global` values:** Move duplicated `slack.principal` (default `slack-intake`), `slack.teamID`, `slack.transport` (default `socket`), `roomsURL`, `issuerURL`, and `networkPolicy.mode` into shared umbrella helpers (`charts/agent-factory/templates/_seams.tpl` and `_helpers.tpl`) so operators flip **one** toggle:
  ```yaml
  slack:
    enabled: true
    teamID: T01234567
    # transport: socket  # default! Zero public ingress, no signing-secret needed.
  ```
- **Socket Mode defaults (`profile: pilot` and default):**
  - `charts/maku-slack`: mounts `bot-token` (`xoxb-`) and `app-token` (`xapp-`); `automountServiceAccountToken: false`; **no** `Role`, **no** `RoleBinding`, **no** `factory-slack-threads` ConfigMap, **no** Kubernetes apiserver NetworkPolicy/CNP egress.
  - `charts/agent-factory`: omits `expose.slack` HTTPRoute / Ingress when `slack.transport == "socket"`.
  - Egress policy allows only `maku-broker` (cluster) and `slack.com` / `wss-primary.slack.com` / `wss-backup.slack.com` (HTTPS/WSS 443).
- **Events API mode (`slack.transport: events`):**
  - Mounts `signing-secret` **only in `maku-broker`** (never in `maku-slack`; `charts/maku-slack/tests/render.sh` asserts `signing-secret` never appears in `maku-slack` Deployment env or volumes!).
  - Renders `expose.slack` HTTPRoute / Ingress pointing to `maku-slack`.
- **`maku install` (`internal/install`):** Add optional Slack onboarding question (`transport: socket` default, `teamID`, secret names) generating the minimal umbrella values without cross-chart duplication.

---

## Security Analysis & Invariants

### Updated Invariant 8 (Conversational Safety)

> **Invariant 8 (Asynchronous-only conversational writes, broker-verified identity):**
> 1. No chat message ever injects directly into a live agent turn. Post-filing guidance is either an async pause response (`answer`, `plan_review`, `split_proposed`), a queued note (`steer`, `DeliveryQueued`) quoted in the *next* run's fenced brief (triggering four-eyes SI17), or a spec amendment (`amend`, `KindTaskAmended`) quoted in future fenced briefs and mirrored to the GitHub issue.
> 2. No free-text chat reply ever executes a state-changing action directly; every write requires an explicit author-only Confirm click within `confirmTTL` (10 min).
> 3. Under signed transports (Slack Events API, Teams Bot Framework), `maku-broker` verifies the cryptographic signature, enforces a durable replay fence, parses actor/action solely from the verified bytes, and checks `textHash` binding; the chat adapter never holds signing secrets.
> 4. Under unsigned transports (Slack Socket Mode, Matrix `/sync`), `forge.push` approval buttons fail closed to the OIDC Room Web UI unless an operator explicitly enables `allowUnsignedDecisions: true` (raising `chat_unsigned_deputy`).
> 5. Nothing unredacted leaves any broker request; `redact` runs before append, factory forwarding, logging, or error replies.

### Threat Matrix & Named Tests

| Threat | Defense | Pinning Test |
|---|---|---|
| Compromised `maku-slack` forges `forge.push` approval in Events API mode | `signing-secret` absent from `maku-slack`; broker verifies raw HMAC-SHA256 | `TestChatDecide_RefusesInvalidSignature`, `render.sh` asserts no `signing-secret` in `maku-slack` |
| Compromised `maku-slack` downgrades Events API install to unsigned mode | Broker checks configured `transport == "events"` and rejects `transport: "socket"` payloads | `TestChatProof_RefusesTransportDowngrade` |
| Compromised `maku-slack` replays a captured Confirm/Approve HTTP payload | Durable Postgres `chat_replay_fence` (10-min TTL) rejects duplicate `replayKey` across replicas | `TestStore_ChatReplayFence_RejectsDuplicate`, `TestChatDecide_ReplayRejected` |
| Compromised `maku-slack` tampers with free text (`answer`/`steer`/`amend`/`plan:revise`) after user clicks Confirm | Broker checks `sha256(req.Text)` matches `th` inside Slack-signed button `value` | `TestChatProof_RefusesTextHashMismatch` |
| Compromised `maku-slack` in Socket Mode attempts `forge.push` approval | Broker refuses `403 unsigned_decisions_disabled` by default | `TestChatDecide_SocketModeFailsClosedByDefault` |
| User B steals User A's open proposal thread or injects answer into User A's filed thread | Strict `AuthorUserID` binding on proposals & Confirm cards; non-author write replies ignored | `TestProposal_IgnoresNonAuthorMention`, `TestRouter_NonAuthorReadOnlyOnly` |
| Private repo code leaks via Slack or public classifier | 3-lock private gate + server-derived `dataClass` + internal-only classifier route | `TestRunCreate_PrivateRepoRequiresAllThreeLocks`, `TestIntentClassify_PrivateRepoRequiresInternalRoute` |
| Single user drains team's shared Slack daily budget | Atomic 3-key ledger charges `github:<login>` alongside `system:<principal>` and fleet | `TestLedger_ReserveChargesFleetPersonAndSponsorAtomically` |
| Compromised `maku-slack` queries Kubernetes API or reads cluster secrets | Zero K8s client, `automountServiceAccountToken: false`, no RBAC, no apiserver NetworkPolicy | `charts/maku-slack/tests/render.sh` asserts `automountServiceAccountToken: false` and zero Role/RoleBinding |

---

## Observability

All metrics follow Maku's convention: Go instruments use `rooms_*` / `agent_factory_*` prefixes and are exported under `maku_*` via `metrics.MakuName`. Label cardinality is strictly bounded (never message text, user ID, channel ID, or room ID on counters).

| Go Instrument | Scraped Prometheus Metric | Labels | Purpose |
|---|---|---|---|
| `rooms_chat_proof_total` | `maku_rooms_chat_proof_total` | `provider`, `transport`, `result` (`ok`, `invalid_sig`, `stale`, `replay`, `text_hash_mismatch`, `downgrade_refused`, `unsigned_refused`) | Deputy verification audit & intrusion signal |
| `rooms_chat_actions_total` | `maku_rooms_chat_actions_total` | `provider`, `action` (`plan`, `split`, `answer`, `stop`, `retry`, `steer`, `amend`, `decide`), `result` (`ok`, `refused`, `error`) | First-class conversational action health |
| `rooms_chat_intent_total` | `maku_rooms_chat_intent_total` | `provider`, `tier` (`top0`, `thread0`, `state`, `tier1`), `intent`, `outcome` (`executed`, `confirm_posted`, `shadowed`, `unknown`, `private_skipped`, `capped`) | Conversational router funnel & Tier-1 accuracy |
| `rooms_chat_socket_state` | `maku_rooms_chat_socket_state` | `provider` (on adapter ops port) | `1` connected / `0` disconnected for Socket Mode health alert |
| `rooms_chat_verify_duration_seconds` | `maku_rooms_chat_verify_duration_seconds` | `provider` | Latency of `POST /api/chat/verify` (SLO: p99 < 25 ms) |

**Logging:** `log/slog` structured fields record `provider`, `workspace`, `room`, `task`, `action`, `tier`, `intent`, and `reason` — **never** message text, button payload prose, tokens, or signature values.

---

## Acceptance Criteria (AC1–AC12)

| AC | Criterion |
|---|---|
| **AC1 (SS1 Zero-Ingress Default)** | `profile: pilot` and default `slack.enabled: true` start `maku-slack` in Socket Mode with zero public ingress (`expose.slack` absent) and complete DM intake → Confirm → PR opened end to end. |
| **AC2 (SS2 Broker-Only Secret)** | In `transport: events`, `signing-secret` exists exclusively in `maku-broker`. `charts/maku-slack/tests/render.sh` fails if `signing-secret` appears anywhere in `maku-slack` manifests. |
| **AC3 (SS3 Replay & Tamper Fence)** | Replaying a signed interactive payload returns `409 replay_detected` across broker replicas (Postgres `chat_replay_fence`). Altering free text (`answer`/`steer`/`amend`/`plan:revise`) after signing returns `400 text_hash_mismatch`. |
| **AC4 (SS4 Unsigned Fail-Closed + Banner)** | In `transport: socket`, `forge.push` renders a read-only Room UI link and broker returns `403 unsigned_decisions_disabled`. Setting `allowUnsignedDecisions: true` enables the buttons and surfaces `chat_unsigned_deputy` in `GET /api/install` and the Web UI banner. |
| **AC5 (SS5 Invariant 8)** | Zero path from any chat event injects into a live agent turn. `steer` appends `DeliveryQueued` for the next run's brief and triggers four-eyes (SI17); `amend` appends `KindTaskAmended` quoted in every subsequent brief and mirrors a GitHub issue comment. |
| **AC6 (SS6 DM Cockpit + Team Feed + App Home)** | A linked user can DM the bot with no static `channels:` config, run `inbox` / `my tasks` / `help` at zero LLM cost, file a task on an eligible repo, view their dashboard in Slack App Home, and optionally mirror read-only lifecycle summaries (without DM text) to a team channel. |
| **AC7 (Zero-K8s Adapter)** | `maku-slack` runs with `automountServiceAccountToken: false`, zero `Role`/`RoleBinding`, zero `controller-runtime` import, zero apiserver egress, and persists all thread mappings in broker Postgres (`chat_threads`) pruned by `maku-broker retention`. |
| **AC8 (Full Async Loop & Live Tier-1)** | `plan_review` (`approve`/`revise`/`split`), `split_proposed` (`accept`/`decline`), `needs_author` (`answer`), `stop`, `retry`, `retry_deeper`, `steer`, and `amend` all work via both buttons and natural-language replies (Tier-0 + live Tier-1 `intent_classify`), always gated by an author-only 10-min Confirm/Cancel card. |
| **AC9 (Private Repos 3-Lock Gate)** | Private repos derive `dataClass: "internal"` server-side and succeed from chat iff `privateCode.acknowledged`, `human.intake.plan.internal`, and `allowPrivateRepos: true` are all set; private-repo Tier-1 classification uses only `internalURL` or skips cleanly. |
| **AC10 (Honest Per-Person + Aggregate Budgets)** | Chat tasks with `onBehalfOf` charge `github:<login>` under `budgets.perPerson` AND `system:<principal>` as outer daily breaker atomically in one `ledger.Reserve` transaction; DM `max_cost` uses `min(workflowCeiling, principal.maxCostUSD)`. |
| **AC11 (Author Isolation & Parity Fixes)** | Non-author mentions cannot hijack open proposals; non-author thread replies cannot trigger writes or spend classifier budget; interactive PR opened includes clickable URL; `wholePlans` secondary rooms preserve `Author`/`Filer`; task starters with `MayStart` can stop/retry their own tasks. |
| **AC12 (Consolidated Config & Clean Multi-Chat Seam)** | `human.chat` replaces all 6 `human.slack*` blocks (with 1-release deprecation shim); `internal/chat` imports zero Slack SDK packages; broker `ProofVerifier` and Postgres schema require zero schema/route rewrites for future Teams and Matrix adapters. |

---

## Phased Implementation Roadmap

Work is decomposed into four independently shippable, PR-sized plans under `docs/superpowers/plans/`:

1. **[Phase 1 — Core Chat Seam, Postgres Storage, Broker Proof Verifier & Budgets](../plans/2026-11-29-chat-phase1-core-seam-and-storage-plan.md):** Postgres migration (`chat_links`, `chat_link_codes`, `chat_threads`, `chat_replay_fence` + retention), `human.chat` config (+ deprecation shim), `chat_unsigned_deputy` install banner, `/api/chat/*` verification/threads/repos routes, server-derived `dataClass` + 3-lock private repo gate, 3-key atomic ledger reservation, and `stop`/`retry` starter standing alignment.
2. **[Phase 2 — `internal/chat` Core, Slack v5 Socket Mode, DM Cockpit, App Home & Zero-K8s Adapter](../plans/2026-11-29-chat-phase2-socket-mode-dm-and-adapter-plan.md):** Extract `internal/chat` + `internal/chat/slack`, implement Socket Mode WSS & hardened Events API (zero `signing-secret` in adapter), broker-backed `chat_threads` client (removing K8s client/ConfigMap), 1:1 DM cockpit + dynamic repo resolution + optional team-channel feed + App Home, and fix author-isolation / PR-link / `wholePlans` bugs.
3. **[Phase 3 — First-Class Conversational Loop (`plan`/`split`/`steer`/`amend` & Live Tier-1 Intents)](../plans/2026-11-29-chat-phase3-conversational-loop-plan.md):** Wire `plan_review` and `split_proposed` end to end, implement `KindTaskAmended` + `brief.Build` + GitHub mirror (SI9) and queued `steer` + four-eyes (SI8/SI17), graduate Tier-1 `intent_classify` from shadow to live (fixing `retry_deeper` schema + private-repo classifier guard), and add top-level DM/mention Tier-0 commands (`inbox`, `my tasks`, `help`).
4. **[Phase 4 — Helm Consolidation, `maku install`, Docs & Live Proof](../plans/2026-11-29-chat-phase4-helm-install-and-docs-plan.md):** Consolidate `charts/agent-factory`, `charts/maku`, `charts/maku-slack`, and `charts/maku-factory` (Socket Mode default, zero K8s RBAC/apiserver egress, `signing-secret` broker-only assertion in `render.sh`, umbrella `global` wiring), update `internal/install` wizard, update reader docs (`website/content/docs/use/slack.md`, `reference/security-controls.md`, `status.md`), and verify AC1–AC12.

---

## Not in This Spec

- **Live mid-turn steering:** Injecting human chat text into an actively executing agent turn remains prohibited (Invariant 8 / SS5).
- **Teams and Matrix adapter implementations:** Their contracts, proof verification rules, and identity shapes are settled in §6; shipping `cmd/maku-teams` and `cmd/maku-matrix` belongs to separate follow-up implementation plans once Slack v5 is live.
- **Historical `factory-slack-threads` ConfigMap migration:** In-flight 30-day threads keep clickable Room UI URLs in Slack and cycle out naturally without a one-off K8s-to-Postgres migration job.
- **Slack Workflow Builder / Canvas / Huddles / voice notes:** Out of scope.
