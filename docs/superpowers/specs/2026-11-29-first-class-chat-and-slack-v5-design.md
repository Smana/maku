# First-Class Conversational Chat & Slack v5 Security Model — Design Spec

**Date:** 2026-11-29
**Status:** Design decided (Q1–Q10 settled by owner); ready for phased implementation. Amended 2026-11-29 after an independent review and the Phase 1 implementation rulings: see [Review amendments](#review-amendments-2026-11-29).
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

1. **Zero-ingress default + hardened deputy boundary:** `maku-slack` runs in **Socket Mode** by default (outbound WebSocket via `xapp-`, no public HTTP ingress, no stale Request URLs after cluster rebuilds). In **Events API** mode (Tier-2 Hardened), Slack's `signing-secret` moves **exclusively to `maku-broker`**, which verifies raw signed HTTP payloads, enforces a durable Postgres replay fence, and checks a cryptographic `textHash` bound into Confirm button values so a compromised adapter cannot forge clicks, replay one, or change the text the user was shown (the exact guarantee and what it leaves open are in §3.1). In Socket Mode (where Slack delivers no HMAC), `forge.push` approval buttons fail closed to a read-only link to the OIDC Room Web UI unless an operator explicitly enables `allowUnsignedDecisions: true` (surfacing a persistent `chat_unsigned_deputy` install banner warning).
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
| 6 | `channelRE` (`^[CG][A-Z0-9]{2,20}$`) rejects Slack DM channel IDs (`D...`) across adapter and broker | `internal/slackapp/app.go:47`, `internal/humanapi/slackdecide.go:74` (the one broker pattern, which `slackacts.go:126` and the answer route reuse), `internal/humanapi/intentclassify.go:171` (`intent_classify`'s own copy) | Accept provider-validated channel/DM IDs (`^[CGD][A-Z0-9]{2,20}$` for Slack) with DM-scoped rules (§5.2) |
| 7 | `stopTask` / `retryTask` require `IsMaintainer(login)` whereas `cancel.go` also allows the task's own requester (`requestedBy`) who still writes the repository | `internal/factory/api/acts.go:513` vs `internal/factory/api/cancel.go:95-108` | Let a task's own requester stop or retry it where `MayStart` holds for them (§2.4) |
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
| `chat_links` | `(provider, workspace_id, user_id)` | `provider TEXT NOT NULL`, `workspace_id TEXT NOT NULL`, `user_id TEXT NOT NULL`, `sub TEXT NOT NULL`, `linked_at TIMESTAMPTZ NOT NULL`, `updated_at TIMESTAMPTZ NOT NULL`, plus the display-only `handle` and `display_name` columns `slack_links` already has (a lossless copy; nothing authorizes on them) + index on `(sub)` | `rooms_broker`: `SELECT, INSERT, UPDATE, DELETE` (RLS on); `rooms_retention`: `SELECT, DELETE` | Retained until unlinked or `sub` removed |
| `chat_link_codes` | `code_hash BYTEA PRIMARY KEY` | `provider TEXT NOT NULL`, `workspace_id TEXT NOT NULL`, `user_id TEXT NOT NULL`, `created_at TIMESTAMPTZ NOT NULL`, `expires_at TIMESTAMPTZ NOT NULL`, `consumed_at TIMESTAMPTZ`, and the same display-only `handle` and `display_name` | `rooms_broker`: `SELECT, INSERT, UPDATE, DELETE` (RLS on); `rooms_retention`: `SELECT, DELETE` | Pruned after `expires_at + 1 day` |
| `chat_threads` | `(provider, workspace_id, room_id)` + index on `(provider, workspace_id, channel_id, thread_id)` (Phase 2, R-B2: a thread hosts several rooms) | `provider TEXT NOT NULL`, `workspace_id TEXT NOT NULL`, `channel_id TEXT NOT NULL`, `thread_id TEXT NOT NULL`, `room_id TEXT NOT NULL`, `repository TEXT NOT NULL`, `author_user_id TEXT NOT NULL`, `filer_user_id TEXT NOT NULL`, `is_dm BOOLEAN NOT NULL DEFAULT FALSE`, `feed_channel_id TEXT NOT NULL DEFAULT ''`, `feed_message_id TEXT NOT NULL DEFAULT ''`, `pinned_message_id TEXT NOT NULL DEFAULT ''`, `task_id TEXT NOT NULL DEFAULT ''`, `end_message_id TEXT NOT NULL DEFAULT ''`, `done_mentioned BOOLEAN NOT NULL DEFAULT FALSE`, `coordination TEXT NOT NULL DEFAULT ''`, `created_at TIMESTAMPTZ NOT NULL`, `updated_at TIMESTAMPTZ NOT NULL`, `expires_at TIMESTAMPTZ NOT NULL` | `rooms_broker`: `SELECT, INSERT, UPDATE, DELETE` (RLS on); `rooms_retention`: `SELECT, DELETE` | Default 30 days (`expires_at`, pushed out by every upsert, patch and verified action on the row); pruned by `maku-broker retention` |
| `chat_replay_fence` | `(provider, workspace_id, replay_key)` | `provider TEXT NOT NULL`, `workspace_id TEXT NOT NULL`, `replay_key TEXT NOT NULL`, `seen_at TIMESTAMPTZ NOT NULL`, `expires_at TIMESTAMPTZ NOT NULL` | `rooms_broker`: `SELECT, INSERT, DELETE` (RLS on); `rooms_retention`: `SELECT, DELETE` | `expires_at` = the later of `seen_at + 10m` and the payload's signed timestamp `+ 6m` (the ±5 min window plus a minute), so a row always outlives the last instant its payload would still verify, whatever the skew between replicas; expired rows pruned on insert opportunistically and in `maku-broker retention` |

**Migration from `slack_links` / `slack_link_codes`:**
- Copy all existing rows from `slack_links` into `chat_links` with `provider = 'slack'`, `workspace_id = team_id`, `user_id = slack_user_id` (`ON CONFLICT DO NOTHING`).
- `slack_link_codes` is not copied: a code lives 10 minutes, and a person mid-link at the deploy asks for a new one.
- **Decision (ruling R1, reversed after review):** keep both `slack_links` and `slack_link_codes` untouched for one release after copying `slack_links`' rows into `chat_links`; all Go store code reads and writes `chat_links` and `chat_link_codes`, with one exception: every unlink (`UnlinkChat` for provider `slack`, the user's and the account's) also deletes the matching `slack_links` row in the same transaction. The next minor's cleanup migration copies `slack_links` into `chat_links` once more, then drops both legacy tables; because the new broker's unlinks reach `slack_links` too, that copy brings back no link removed after the upgrade.
- **Rollout and rollback, stated so nobody rediscovers them:**
  - The chart migrates in an init container, so replicas of the previous release keep serving for the length of the rolling update. Their link routes keep working against the legacy tables, which this migration leaves in place, but a link they complete in that window is written to `slack_links` after the copy, so the new broker answers that user `not_linked` until they link again or the cleanup migration copies it.
  - An unlink made on an old replica in that window deletes the `slack_links` row only; the `chat_links` copy stays, so the new broker still holds the link and the user unlinks again.
  - The cleanup migration of the next minor therefore copies `slack_links` into `chat_links` once more (`ON CONFLICT DO NOTHING`) before it drops both legacy tables. The release that ships it also drops the `slack_links` delete from `UnlinkChat`.
  - Rolling back to the previous release keeps every link made before the upgrade (`slack_links` is intact) and loses the ones made after it. The upgrade notes say both.
- **Thread rows are bound at their first write, one per room.** `PUT /api/chat/threads` inserts; a second write naming the same `(provider, workspace, room)` with a different channel, thread, repository, author or filer is refused `409 thread_conflict` (a store sentinel, never the raw unique-violation error). Another room in the same thread is no conflict (Phase 2, R-B2: a wholePlans plan's secondary rooms and a coordination family share the request's thread); `author`/`filer` may be empty for an upkeep room. Only the presentation and state columns (`feed_*`, `pinned_message_id`, `task_id`, `end_message_id`, `done_mentioned`, `coordination`, `expires_at`) change afterwards, through `PATCH`. `is_dm` is not the adapter's to say: the broker derives it from the channel id (a Slack `D…` channel).

**Why `chat_threads` moves out of Kubernetes ConfigMaps (Q7):**
- Eliminates the `factory-slack-threads` 1 MiB ConfigMap ceiling and optimistic-lock contention.
- Removes `controller-runtime`, `client-go`, `Role`/`RoleBinding`, Kubernetes apiserver egress rules, and Flux/Argo CD drift patches from `maku-slack`.
- Sets `automountServiceAccountToken: false` on the `maku-slack` pod.
- Existing entries in `factory-slack-threads` are not auto-migrated; threads age out within 30 days and room links posted in Slack remain clickable. A reply in a thread filed before the upgrade finds no row and is answered with the room link, never treated as a new request.

### 1.2 Broker Chat API Surface (`/api/chat/*`)

All chat adapter calls authenticate as a configured **sponsored principal** (`human.chat.providers.<name>.principal`, which must be declared in `human.mcp.sponsored`). **Legacy `/api/slack/*` routes (one release cycle).** They keep today's request shape and today's checks, with no proof envelope, because the `maku-slack` of the previous release must keep working against the new broker; they gain only DM channel ids. They are registered **only from the legacy `human.slack*` blocks**, exactly as today (one route per block), and a file that declares `human.chat` natively has none of those blocks (§7.1 refuses both together), so its `/api/slack/*` paths are the mux's 404. This is what keeps the alias from being a way around the proof: an install that asked for `transport: events` never serves an unproofed decision route. A startup deprecation warning is logged once when the legacy blocks are set. The legacy routes and blocks are removed in the next minor, with the cleanup migration of §1.1.

**One principal, one provider, one workspace.** A sponsored principal is the adapter of at most one provider, and two providers never share a principal. On every `/api/chat/*` route and every `/mcp` tool, an `onBehalfOf` (or `provider`/`workspace` pair) that does not name the calling principal's own configured provider and `workspaceID` is refused `not_permitted` before any read: the Slack adapter's bearer never speaks for a Teams tenant or a second Slack workspace.

| Endpoint | Method | Purpose | Proof Required |
|---|---|---|---|
| `/api/chat/verify` | `POST` | Edge-event cryptographic verification (`url_verification`, `app_mention`, `message`, `app_home_opened`, and — Phase 2, R-B3 — a `block_actions` click whose every `action_id` is outside the write grammar, unfenced) so the adapter never holds `signing-secret` | Provider signature headers + raw body (Events API / signed providers) |
| `/api/chat/repos` | `GET` | Dynamic eligible repositories for `(provider, workspace, user)` — resolves `chat_links → sub → GitHub login → owned repos where user has write/MayStart`, plus per-repo `private`, `allowChatPrivate`, default workflow, and effective `maxCostUSD`; `login` (the linked GitHub login, display only; Phase 2, R11) | Sponsored bearer only (read-only; returns empty list if unlinked) |
| `/api/chat/tasks` | `POST` | File the task of a confirmed `handoff` plan: the broker files the plan it stored under `(handoffID, planHash)` and writes the thread row itself | Full proof verification. On an `events` provider this is the only way its principal files for a human: `run_create` and `handoff`'s start with a chat `on_behalf_of` are refused `proof_required` on `/mcp` (§3.3) |
| `/api/chat/threads` | `GET` / `PUT` | Lookup by `(provider, workspace, channel, thread)` (`{"threads": [...]}`, every room of the thread) or `(provider, workspace, room)`; insert a thread mapping (`channel`, `thread`, `room`, `author`, `filer`, `feedChannel`, `feedMessage`, `pinnedMessage`), bound at its first write (§1.1) | Sponsored bearer only; scoped strictly to the caller's configured `(provider, workspace)`. The room must exist; a row is presentation state and never grants standing (§3.3) |
| `/api/chat/threads/{room}` | `GET` / `PATCH` | Fetch or update metadata (`pinnedMessage`, `feedMessage`, `taskID`, `endMessage`, `doneMentioned`, `coordination`) for one room's thread | Sponsored bearer; scoped to `(provider, workspace)` |
| `/api/chat/decisions` | `POST` | Record a `forge.push` approval decision (`approve` / `deny`) | Full proof verification (Events API raw signed payload + replay fence; Socket Mode fails closed unless `allowUnsignedDecisions: true`) |
| `/api/chat/plans` | `POST` | Act on a `plan_review` pause (`approve` / `revise` / `split`) | Full proof verification (+ `textHash` binding for `revise`) |
| `/api/chat/splits` | `POST` | Act on a `split_proposed` pause (`accept` / `decline`) | Full proof verification |
| `/api/chat/answers` | `POST` | Submit a scoper clarification answer (`needs_author`) | Full proof verification (+ `textHash` binding) |
| `/api/chat/stops` | `POST` | Stop / cancel an open task | Full proof verification |
| `/api/chat/retries` | `POST` | Retry (`retry` or `retry_deeper`) a stalled/failed task | Full proof verification |
| `/api/chat/steers` | `POST` | Queue a next-run steering note (`DeliveryQueued`, SI8 + four-eyes SI17) | Full proof verification (+ `textHash` binding) |
| `/api/chat/amends` | `POST` | Append a task specification amendment (`KindTaskAmended`, SI9) + mirror GitHub issue comment | Full proof verification (+ `textHash` binding) |
| `/link/chat/{provider}` | `GET` / `POST` | Browser self-serve OIDC linking page (with `/link/slack` preserved as an alias redirecting/rendering `provider = "slack"`) | Human OIDC session (`oauth2-proxy`) |

Existing `/mcp` tools (`handoff`, `run_create`, `needs_list`, `rooms_list`, `room_summary`, `room_status`, `room_changes`, `room_pr`, `chat_link_code` / `slack_link_code`, `chat_unlink` / `slack_unlink`, `intent_classify`) remain on `POST /mcp` for sponsored principals, updated to accept `chat:<provider>:<workspace>/<user>` in `onBehalfOf` (with `slack:<team>/<user>` normalized to `chat:slack:<team>/<user>`). The tool schemas that pin the Slack shape today (`run_create`'s and `handoff`'s `on_behalf_of`, `intent_classify`'s `team`/`user`/`channel`) take both forms; a stored `Task.spec.source.onBehalfOf` keeps the form it was sent in (display only), and every comparison and lookup normalizes first.

---

## §2. Identity, Dynamic Repo Resolution, Private Repos & Budgets

### 2.1 Canonical Principal Identity

- Canonical `onBehalfOf` format: `chat:<provider>:<workspace>/<user>` (e.g. `chat:slack:T01234567/U01234567`, `chat:teams:<tenantId>/<aadObjectId>`, `chat:matrix:<homeserver>/<localpart>`).
- **Backward-compatible alias:** `slack:<team>/<user>` is accepted everywhere (`internal/humanapi`, `internal/bridgeapi`, `internal/factory/api`, `api/factory/v1alpha1`) and normalized to `chat:slack:<team>/<user>` before lookup.
- **The identity grammar is wider than what is served.** The parser and the `Task` CRD's pattern accept `slack`, `teams` and `matrix` (so the CRD does not change when an adapter lands; its `onBehalfOf` grows to 300 characters for a Matrix homeserver), but `human.chat.providers` accepts only a provider with a registered `ProofVerifier`: `slack` in this spec. A `teams` or `matrix` identity therefore resolves `not_linked` everywhere until its adapter ships.
- **The factory's `onBehalfOf.slackLinks` switch keeps its name** for the legacy window and gates the link lookup for the principal's provider, whichever it is; the broker serves a provider-keyed link route beside the Slack one for that lookup. Renaming it is the Teams plan's job, when a second provider makes the name wrong.
- Every chat action resolves `chat_links(provider, workspace, user) → sub → GitHub login` (`ghidentity.Resolver`) at request time and checks `ActiveWindow` (freshness of the GitHub link). Unlinked or expired users fail closed with `not_linked` / `github_link_expired`.
- Audit trail on every room event (`Actor.Kind = ActorHuman`, `Actor.ID = sub`, or `Sponsored` actor metadata recording both `sub` and `chat:<provider>:<workspace>/<user>`) preserves the exact human who clicked Confirm.

### 2.2 Server-Derived `dataClass` & Three-Lock Private Repo Gate (Q6)

Client-supplied `dataClass` is **deprecated and ignored** on chat filings (`run_create` and `POST /v1/tasks` from sponsored chat principals). Instead, the broker and factory derive `dataClass` directly from the repository's GitHub visibility / `Repository` spec (`private: true → "internal"`, `private: false → "public"`). `dataClass` stays in `run_create`'s schema and in `POST /v1/tasks` as an optional `public | internal` field so today's clients keep working, and its value is never read: a client that sends `public` for a private repository gets the gate below, not a public run. The derivation fails closed: a visibility that cannot be read (GitHub unreachable, the repository unknown to the factory) refuses the filing as `access_unverified`, and never falls back to `public`.

1. **Public repository:** `dataClass = "public"` — permitted whenever the repository is owned by the factory and the linked human has standing (`MayStart`).
2. **Private repository from chat:** permitted **if and only if all three locks hold simultaneously**:
   - **Lock 1 (Repo owner consent):** `Repository.spec.privateCode.acknowledged: true` on the `Repository` CR (existing v4 D3 rule).
   - **Lock 2 (Internal planner route):** `human.intake.plan.internal` is configured in `maku-broker` so planning text from private repos never crosses an external/public-only model route.
   - **Lock 3 (Per-provider chat opt-in):** `human.chat.providers.<name>.allowPrivateRepos: true` in `maku-broker` (defaults to **`false`** for SaaS providers like Slack and Teams, because SaaS chat platforms retain message history on vendor infrastructure; self-hosted Matrix operators may opt in explicitly).
   The locks are checked where their facts live: Lock 1 by the factory (`privateRefused`, as today) and Locks 2 and 3 by the broker, which is the only caller the factory accepts a chat principal's filing from (the adapter's egress reaches the broker alone, §7.2). One helper evaluates the three for `run_create`, `/api/chat/tasks` and `GET /api/chat/repos`, so the list a user is shown and the filing they then make cannot disagree.
3. If any of the three locks is absent, the broker refuses cleanly with a distinct bounded reason code (`private_code_unacknowledged`, `private_planner_unavailable`, or `chat_private_repos_disabled`) and renders a clear one-line explanation in the chat thread pointing to the OIDC Web UI / `maku` CLI instead.
4. **Private-repo classifier guard:** When `intent_classify` is called on a room whose repository is private (`dataClass == "internal"`):
   - It routes **exclusively** over `human.chat.intents.internalURL` (with `internalAPIKeyFile`) if configured.
   - If no internal classifier route is configured, `intent_classify` returns `{intent: "unknown", reason: "private_classifier_unavailable"}` without calling the public classifier gateway; Tier-0 deterministic phrases and state-aware button/reply capture continue to work offline with zero LLM egress.
   - `intent_classify` takes no room today (`team`, `user`, `channel`, `reply`, `phase`, `collect`: the classifier reads no room), so the guard needs a new required `room` argument. The broker reads the class from the `Room` itself (`spec.dataClass`), never from a flag the adapter sends, and a room it cannot read is treated as internal. Replies of an internal room are never stored as samples, whatever `collect` says, and a DM never collects (SI19's opt-in is a channel's).
5. **Lock 3 covers what is read, not only what is filed.** A room on a private repository can be filed from the web UI or the CLI and then show up in chat through `my tasks`, `inbox`, App Home, a thread's `status` or `changes`, or the team feed. While a provider's `allowPrivateRepos` is `false`, every read its principal makes (`rooms_list`, `needs_list`, `room_summary`, `room_status`, `room_changes`, `room_pr`) answers an internal room (`spec.dataClass: internal`) as a stub: the room id, `restricted: true` and the Room UI link, with no title, repository, summary or diff text. The adapter renders it as "1 task on a private repository: open it in the web UI". The broker's outbound webhooks are id-only already, so the projector learns nothing more from them.

### 2.3 Dynamic Per-User Repository Resolution (`GET /api/chat/repos`)

Static channel-to-repository bindings (`channels:`) remain supported for team channels, but **1:1 DMs require no static channel entry**:
- The adapter calls `GET /api/chat/repos?provider=<p>&workspace=<w>&user=<u>` with its sponsored bearer.
- The broker computes the intersection of:
  1. Repositories owned by the factory and listed in the principal's `repositories` in the factory's config (an explicit list, matched exactly: there is no wildcard, and a principal with an empty list files nowhere). The list, `maxCostUSD` and `dailyUSD` are the factory's, not the broker's, so the broker reads them through the factory's catalogue route, as `GET /api/handoffs/repositories` does,
  2. Repositories where the linked human's current GitHub login passes `MayStart` (write access or maintainer per `access.start`),
  3. Private-repo eligibility (excludes private repos — or marks them `eligible: false, reason: "chat_private_repos_disabled"` — when Lock 1/2/3 fails).
- Shared helper with `GET /api/handoffs/repositories` (`internal/humanapi/handoff.go`) avoids duplicate access-check logic.
- The `user` in the query is the adapter's word in both transports: this is a read made as a deputy, and it returns repository names and caps only. It is the reason Lock 3 exists.
- Planning text keeps its route. The planner already sends a call over the internal route whenever a candidate repository is not public (`intake.Candidates`' `hasPrivate`); with Lock 3 off, private repositories are not candidates of a chat request at all, so a DM's text never rides on a private repository's context.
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
- **With `budgets.perPerson` off**, a linked chat task keeps today's keys (`Person = t.Sponsored()`, no `Sponsor`): the human is charged "under `budgets.perPerson`", and forcing the third key on would apply a per-person cap nobody configured. Attribution metrics then credit the principal, as they do today.
- **A retry keeps its keys.** A retried task whose `onBehalfOf` resolved to a human still reserves under `Sponsor`: "always enforced" has no exception for the second run.
- **The meter revokes on the same keys admission reserved on.** A live run is stopped when the person's day or the sponsor's day is spent, not only the fleet's, and the narration and the issue line name the cap that fired (the person's own, the chat principal's, or the fleet's), never a generic one.
- **The run carries the sponsor it was charged to** as the claim annotation `agents.ogenki.io/charged-sponsor`, beside the existing charged-to annotation, so the meter settles without re-deriving it. It is a new name on the `internal/factory/runs` seam: the Seams table in `AGENTS.md` lists it, and cloud-native-ref's `AgentRun` XRD has to accept it before a cluster on that runtime takes this release.
- The run-request API (`POST /v1/runs`) reserves as it does today: it has no linked human and no chat sponsor.

#### Effective `max_cost` Derivation
- **In a bound team channel:** `max_cost = min(workflowCeiling, channel.maxCostUSD, principal.maxCostUSD)`.
- **In a 1:1 DM (no static channel cap):** `max_cost = min(workflowCeiling, principal.maxCostUSD)` (where `workflowCeiling` is the selected workflow/class task ceiling from the factory catalogue, falling back to `principal.maxCostUSD` if no class cap is lower).
- Confirmed plans continue to display the exact estimated/ceiling USD figure before the user clicks **Confirm**.

#### Starter Standing for `stop` and `retry`
- `internal/factory/api/acts.go` (`stopTask` and `retryTask`) moves toward `internal/factory/api/cancel.go`. Today `cancel.go` lets through a maintainer or the task's own requester (`requestedBy(t, login)`: the issue's author, or `spec.source.requestedBy == "github:<login>"`), and then requires GitHub write now (`actLoginWrites`); `acts.go` lets through maintainers only.
- The rule for `stop` and `retry`: `rc.IsMaintainer(login) || (requestedBy(t, login) && rc.MayStart(login, cfg.Budgets))`, followed by the same `actLoginWrites` check as today. `MayStart` takes the login and the budgets, not a context, and is true for a non-maintainer only where `access.start: write` is in effect (`WriteStarts`: write starts asked for, per-person caps enabled and enforced). There is no `spec.starter` field: `requestedBy` is the one definition of "the task's own starter".
- This is deliberately one step stricter than `cancel.go` for a requester (who cancels on the room page with write access alone): a retry spends money, so it asks what starting the task asked. `cancel.go` itself is unchanged.

---

## §3. Dual Transport & Broker-Authoritative Proof Verification (Q5 / SS1–SS7)

### 3.1 Threat Model: Confused-Deputy Prevention

The chat adapter pod (`maku-slack`) sits at the network boundary to an external SaaS provider. If an attacker compromises the adapter pod (memory read, RCE, or tampered binary), they hold the adapter's sponsored OIDC/JWT token, which is trusted only to **relay** user intent — never to **invent** approvals or rewrite user instructions.

| Transport Mode | Where `signing-secret` Lives | Inbound Public Ingress | Lifecycle Writes (`Confirm`, `plan`, `split`, `answer`, `stop`, `retry`, `steer`, `amend`) | `forge.push` Approval Buttons |
|---|---|---|---|---|
| **Socket Mode** (`transport: socket`, **default** for Tier-1 Pilot & Sovereign) | Not used (`xapp-` app-level token in adapter only) | **None** (`expose.slack` omitted; zero public URL) | Allowed, on the adapter's word (the Confirm click is enforced by the adapter and cannot be proven to the broker; the broker still checks `chat_links`, GitHub `MayStart`/`IsMaintainer`, room membership, and four-eyes for the user the adapter names) | **Fail-closed by default**: adapter renders read-only summary + link to OIDC Room Web UI. Opt-in via `allowUnsignedDecisions: true` raises `chat_unsigned_deputy` install banner warning (SS4). |
| **Events API** (`transport: events`, **Tier-2 Hardened**) | **Exclusively in `maku-broker`** (never mounted in `maku-slack`) | HTTPS webhook ingress (`expose.slack` / HTTPRoute) | Broker verifies raw signed HTTP payload (`X-Slack-Signature` + `X-Slack-Request-Timestamp`), checks Postgres `chat_replay_fence`, parses actor/action from verified bytes, and checks `textHash` binding | **Allowed** — broker verifies raw signed interactive payload, replay fence, linked human, repo maintainer standing, four-eyes, and push bundle `digest` (HR28) |

**What each transport proves, exactly.** The adapter writes every card: its text, its buttons, and the `value` each button carries. Slack signs what was clicked, not that the card was honest. So:

- **Events API (signed).** A write happens only if a real Slack user, linked and with standing on the target, clicked a button whose signed `value` names that target, at most once, within the card's lifetime, and (for free text and for a filing) the text the broker acts on is the text the signed snapshot of the card displayed (§3.3 step 5). What remains open to a compromised adapter is dressing: it can surround the bound line with misleading blocks, or post a card nobody asked for and wait for a click. It cannot act without a click, act as someone who did not click, act on a target the clicker has no standing on, reuse a click, or change the bound text.
- **Socket Mode (unsigned).** Nothing is proven. A compromised adapter holding the sponsored bearer can make every lifecycle write (`plan`, `split`, `answer`, `stop`, `retry`, `steer`, `amend`) and file tasks as any linked user of the workspace, within that user's own standing, per-person budget and the principal's daily breaker. `steer` and `amend` text it invents reaches a later run's fenced brief, and an `amend` is mirrored to the GitHub issue under the user's login. What it cannot do is release anything: `forge.push` fails closed, and four-eyes still counts the named user as a prompter. Q5 accepts this for the zero-ingress default; the docs say it in these words, and every event a chat action appends records `proof: signed` or `proof: unsigned` in its sponsored-actor metadata so an audit can tell the two apart. The mirrored issue comment of an unsigned amend reads `via Slack (unverified transport)`.
- **Both.** Reads (`rooms_list`, `room_summary`, `GET /api/chat/repos`, `GET /api/chat/home`, …) are made as a deputy for a user the adapter names. That is what Lock 3 bounds (§2.2). `GET /api/chat/home` (§5.3) is the one read made *as* the linked person rather than through the App's own room membership (R13): it assumes the agents-group standing the person had when they linked, without re-checking it (no live group check exists; ZITADEL's active state is checked), and it is not bounded by the rooms the App belongs to. A compromised adapter holding the sponsored bearer can therefore read any linked user's own rooms and needs, rooms filed from the web UI or `maku` included; Lock 3 still stubs non-public rooms while `allowPrivateRepos` is false. Revocation is ZITADEL deactivation or `chat_unlink`; removing the person from the agents group alone does not stop it (open item below).

### 3.2 Edge Verification (`POST /api/chat/verify`)

In Events API mode, `maku-slack` never mounts Slack's `signing-secret`. To handle non-action edge events (`url_verification` challenges, `app_mention`, `message`, `app_home_opened`, slash commands) without delaying Slack's 3-second ACK window:
- `maku-slack` sends the raw request body (capped at 1 MiB) and signature headers (`X-Slack-Signature`, `X-Slack-Request-Timestamp`) to in-cluster `POST /api/chat/verify` over the existing broker client connection (2 s timeout, < 1 ms local HMAC-SHA256 verification).
- `maku-broker` verifies the HMAC-SHA256 signature and ±5 min timestamp window against the mounted `signingSecretFile` (read at use so secret rotation needs no restart) and returns `200 {"ok": true, "workspace": "<team_id>"}` or `401 {"ok": false}`.
- Non-action events do not consume replay-fence rows (Slack retries on slow ACKs; adapter deduplicates on `event_id` in memory).
- `team_id` in the verified body must equal the provider's `workspaceID`, with one exception: a `url_verification` challenge carries no team and is answered on its signature alone.
- A write click is never sent here: `/api/chat/verify` refuses any `block_actions` whose `action_id` an action route accepts, so a write cannot be "verified" without being fenced. A non-write click (cancel, profile pin, plan-first, the open-Confirm buttons) is verified here unfenced (Phase 2, R-B3).

### 3.3 Broker-Authoritative Action Verification & Signed `textHash` Binding

Every state-changing `/api/chat/{decisions,plans,splits,answers,stops,retries,steers,amends}` request sends a structured envelope:

```json
{
  "provider": "slack",
  "transport": "events",
  "room": "r-...",
  "action": "confirm:steer",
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
3. **Route match, then the durable replay fence (`chat_replay_fence`):** The verified `action_id` must belong to the route it was sent to (`403 action_mismatch` otherwise: a signed `stop` click is never an approval). Then derive `replayKey = sha256(provider, workspace, signature, action_ts, trigger_id)` (all five read from the verified request, joined so that no two inputs collide) and `INSERT ... ON CONFLICT DO NOTHING` with the expiry of §1.1. A conflict returns `409 replay_detected` (SS3).
   - **A signed click is single-use from this point.** The row is written at verification, before the text check, authorization and any downstream call. If the factory then fails, a retry of the same payload is a replay: the user clicks again. Routes must therefore not ask the adapter to retry a signed action; `unavailable` is shown to the user as "try again".
4. **Authoritative parsing:** Parse `team.id`, `user.id`, `channel.id`, `message.ts` / `container.thread_ts`, `actions[0].action_id`, `actions[0].value`, and the clicked message's `blocks` **solely from the verified `rawBody`**. Reject if `team.id` does not match the provider's configured `workspaceID`.
   - **Action grammar, one for both transports:** `confirm:<kind>` for the Confirm of a free-text or phrase-triggered write (`confirm:steer`, `confirm:stop`, `confirm:task`), and `<kind>:<sub>` for a card's own buttons (`decide:approve`, `decide:deny`, `plan:approve`, `plan:revise`, `plan:split`, `split:accept`, `split:decline`). The decisions route accepts `decide:approve` and `decide:deny` only: there is no `confirm:decide`, the sub-action is read from the signed `action_id`, never from the request. The set is closed per kind (final review I4): stop and answer accept only `confirm:stop` and `confirm:answer`; retry accepts `confirm:retry` and `confirm:retry_deeper` (a retry one tier up); steer and amend only their Confirm; plan accepts `plan:approve`, `plan:revise` and `plan:split`; split `split:accept` and `split:decline`; anything else is `403 action_mismatch`. A Socket Mode request sends the same strings in `action`.
   - **Signed value, one shape:** `{"room": "...", "approval": "...", "branch": "...", "handoff": "...", "planHash": "...", "th": "...", "by": "U..."}`, each key present only where it applies. Under a signed transport the request's `room` and its target (`approval` and `branch` for a decision, `handoff` and `planHash` for a filing) must equal the value's (`403 target_mismatch`): a click captured in one room cannot be replayed against another, and the request can add no target the click did not name.
   - **Thread binding:** where the room has a `chat_threads` row, the verified `channel.id` and thread must be that row's (`403 target_mismatch`). Rows are bound at their first write (§1.1), so a click in one thread cannot be pointed at a room that lives in another.
5. **Signed `textHash` binding (free-text tamper prevention):** For actions carrying user-authored free text (`answer`, `steer`, `amend`, `plan:revise`), the Confirm button's `value` embedded in Slack's interactive payload MUST include `"th"` (written when the Confirm card was posted, and echo-signed by Slack when the user clicks Confirm). The broker recomputes it over `req.Text` and rejects with `400 text_hash_mismatch` if it does not match the verified button value; a request with text and no `th`, or a text kind with no `th`, is the same refusal.
   - **`th` is one function, in one place.** It is the first 32 hex characters of the SHA-256 of the exact UTF-8 bytes sent as `text`: the digest `intent.TextHash` already returns as `sha256:<64 hex>` in `intent_classify`'s answer, without the prefix and cut to 32. There is no other canonicalization (no trimming, folding or unescaping), so the adapter hashes the very string it will send. The helper lives in `internal/intent`, which is pure and which both the broker and `internal/chat` import; neither package carries its own copy.
   - **`th` alone does not prove what the user saw**, because the adapter writes both the card and the value: it could display `"fix typo"` and bind the hash of something else. So a Confirm card shows its bound text in one block the broker can find: a `section` whose `block_id` is `maku_text` and whose text is `plain_text`. The signed payload carries the clicked message as Slack rendered it; the broker requires that block's text (after undoing Slack's three entity escapes `&amp;`, `&lt;`, `&gt;`) to equal `req.Text`, and refuses `400 text_hash_mismatch` otherwise. A Confirm card is therefore a real in-thread message, never an ephemeral one (an ephemeral message's payload has no snapshot). Phase 2 pins the block's exact echo with a payload captured from Slack, not a hand-written fixture.
   - **`by` and the card's age are the broker's to check, too.** The value's `by` must equal the verified `user.id` (`403 not_requester`), and every signed click but a `decide:*` one is refused `409 confirm_expired` once the signed `message.ts` is older than `confirmTTL`. The adapter still answers both itself for a good message; under a signed transport it is no longer the only one enforcing them. A `decide:*` button has no `by` and no card TTL: any maintainer may decide, and the approval has its own expiry.
   - For `confirm:task` (filing a `handoff` plan), the value binds `handoff` and `planHash` (signed by Slack); `POST /api/chat/tasks` files the plan the broker stored in Postgres `handoffs` under that pair and takes no title or text from the adapter. Its `maku_text` block must equal `<repository>: <stored plan title>`. The broker writes the thread row itself from the verified channel and thread, with the verified user as author and filer. On an `events` provider, `run_create` and `handoff`'s start are refused `proof_required` when the caller is that provider's principal and `on_behalf_of` is set: otherwise the unproofed `/mcp` tool would be a way to file for anyone.
   - For `decide:*`, the `maku_text` block must equal the line the broker itself derives from the approval (`Push to <repository> <branch>, bundle <first 12 of digest>`), so the approval a maintainer reads is the one the value names.
6. **Redaction first:** Run `redact` on `req.Text` before any store write, factory call, log, or error. If secrets are found, refuse cleanly (`400 secret_detected`): the text is refused, never rewritten, so what is appended is always what was hashed and shown. Steps 1 to 5 only compare and hash the text; none of them logs, counts or echoes it.
7. **Authorization & four-eyes:** Resolve `chat_links → sub → GitHub login`, check `ActiveWindow`, repository standing (`MayStart` / `IsMaintainer`), room membership, and four-eyes (`ApprovalRequestedPayload.Prompters` for `forge.push`, plus SI17 four-eyes for `steer`).

In **Socket Mode** (`transport: socket`), the broker verifies that the provider's config explicitly sets `transport: socket`:
- If `transport` in config is `events`, an unsigned `transport: socket` request is **always rejected (`403 proof_required`)** — an attacker cannot downgrade a hardened Events API install to unsigned mode!
- If `transport` in config is `socket`:
  - `POST /api/chat/decisions` (`forge.push`) returns `403 unsigned_decisions_disabled` unless `allowUnsignedDecisions: true` is set.
  - All other confirm-gated lifecycle routes (`tasks`, `plans`, `splits`, `answers`, `stops`, `retries`, `steers`, `amends`) accept the identity envelope the sponsored principal asserts (`workspace`, `user`, `channel`, `thread`, `action`, `value`, `text`; the bearer is verified, the click is not) and still enforce every broker-side check that needs no signature: the action grammar and route match, `workspace` equal to the configured `workspaceID`, `chat_links`, `ActiveWindow`, GitHub `MayStart`/`IsMaintainer`, redaction, room/task ownership, and four-eyes. No fence row is written (there is no signature to key it on); the factory's idempotency and each route's state check (a pause answered once, a task stopped once) are what make a repeat harmless.
- If `transport` in config is `socket`, a request claiming `transport: events` is refused `403 proof_required` as well: the broker holds no secret to verify it with.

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
- **Who owns the switch.** `human.chat.intents.mode` in the broker is the authority: `off` lists no `intent_classify`, and under `shadow` the answer carries `shadow: true` and the adapter records the label and acts on nothing. The adapter's per-channel `intents:` (`off` / `shadow` / `on`, SI20) and `intentActions` (SI21) stay, and can only narrow what the broker allows for that channel; they are how one channel is rolled back without touching the others (SI10). A DM has no channel entry and follows the broker's mode with every action on.
- **`on` is a boolean to YAML 1.1.** A bare `on` or `off` reaches the loader as `true` or `false` through Helm, as `internal/slackapp/config.go` already documents for the channel switch. `human.chat.intents.mode` reads `"true"`/`"false"` back as `on`/`off` before it validates, the charts quote the value, and the docs show it quoted.
- Fix `intentClassifyOutput` JSON schema in `internal/humanapi/intentclassify.go:176-178`, which today lists nine labels and omits `retry_deeper` although `internal/intent/intent.go` has it. The schema is then generated from the package's list, pinned by a unit test so schema and enum can never drift again.
- `answer`, `plan_approve`, `plan_revise`, `plan_split`, `split_accept` and `split_decline` are **new** labels: `internal/intent` has ten today (`status`, `needs`, `changes`, `pr`, `steer`, `amend`, `stop`, `retry`, `retry_deeper`, `unknown`). Adding them means new constants, a new classifier prompt and new rows in the committed synthetic set (`internal/intent/testdata/replies.jsonl`, SI19a), which CI runs model-free. A label the room's phase cannot take is answered `unknown` by the broker before any confirm (`plan_*` outside `plan_review`, `split_*` outside `split_proposed`, `answer` outside `needs_author`): the phase is already an argument.
- **SI4 is unchanged, and it does not reject.** For a text-bearing label (`steer`, `amend`, `answer`, `plan_revise`), the model's `text` is used only if it is a contiguous span of the reply once case and whitespace are folded; otherwise **the whole reply** is the text (`intent.Span`). The Confirm card shows that text and binds its `th`, so the human confirms their own words either way.
- Enforce the private-repo guard (§2.2): if the room's repo is private and `internalURL` is unset, skip Tier-1 cleanly. `intent_classify` gains the `room` argument the guard reads, and its `channel` pattern takes a DM id.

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
| `steer` (SI8) | `"steer: <note>"` / `"next run: <note>"` → Confirm (`textHash`) | `POST /api/chat/steers` | Enqueues the note exactly as the room page's queue does (the store's queue insert: the `queue` row with `author = human:<sub>` and its `DeliveryQueued` message, redacted) | **Never interrupts or injects into a live turn.** Quoted in next run's brief via `brief.Build`. The run that consumes the note has its author among its prompters (`store.Prompters` reads `queue.author`), so **four-eyes (SI17)** blocks self-approval of that run's `forge.push`. A bare `message` append with no `queue` row would be quoted by nothing and would make nobody a prompter. |
| `amend` (SI9) | `"amend: <spec change>"` → Confirm (`textHash`) | `POST /api/chat/amends` | Appends `envelope.Message{Kind: KindTaskAmended, Delivery: DeliveryNone, Text}` (redacted) to room log + posts mirrored comment on GitHub issue as factory App | Quoted in a dedicated `"Task amendments since the task was filed:\n"` section inside the `ROOM-DATA-<nonce>` fence of **every subsequent run's brief** in `brief.Build`. Because it is quoted to every later run, its author is a prompter of every later run (§4.4): four-eyes refuses them as approver, as it does a steerer. |
| `forge.push` decide | Card buttons `[Approve push]` / `[Deny push]` (Events API or `allowUnsignedDecisions: true`) | `POST /api/chat/decisions` | Records `approval_decided` bound to push bundle `digest` (HR28) | Maintainer only, four-eyes enforced, unsigned transport fails closed by default (SS4). |

### 4.4 `KindTaskAmended` & `brief.Build` Contract (SI9)

- Add `KindTaskAmended MessageKind = "task_amended"` in `internal/envelope/payloads.go` (additive within C4 v1; `MessagePayload.Validate` permits `KindTaskAmended` with `Delivery == DeliveryNone` and bounded `Text` ≤ 2 KiB, redacted prior to append).
- Update `brief.Build(roomID, role, evs, queued, nonce)` in `internal/brief/brief.go` to collect all `KindTaskAmended` events in chronological order and render them inside the existing `ROOM-DATA-<nonce>` untrusted-data fence before `queued` notes, bounded by `maxQuote` total bytes (newest preserved if truncated, pointing to `room_read`).
- `POST /api/chat/amends` also forwards an amendment mirror request to `maku-factory` (`POST /v1/tasks/{task}/amends`) so the GitHub issue remains the complete human-readable record of scope changes (redacted, attributed to `@<github-login>`).
- **The append is the commit point; the mirror is not.** A signed click is single-use (§3.3), so the route cannot ask for a retry after the event is in the log. It appends, then mirrors; a mirror that fails leaves the amendment in force, is retried by the broker a bounded number of times, and is otherwise reported in the thread ("the amendment is recorded; the issue comment could not be posted"). The factory route is idempotent on the room event's `seq`, which the broker sends, so a retry never posts two comments.
- **An amender is a prompter (the gap SI17 left).** SI17 makes a steerer a prompter because their words reach the next run. An amendment's words reach every later run, and `store.Prompters` today reads only steering messages, `run_requested` and `queue.author`. It gains a fourth source: the human actors of the room's `task_amended` messages appended before the run's approval was requested. Without it a maintainer could amend the spec from chat and approve the resulting push alone under four-eyes. The query stays in `internal/store`.
- **The kind is rendered wherever message kinds are.** `web/src` (`chat.ts`, `render.ts`, `summary.ts`), `internal/summary` and `internal/roomview` show an amendment as the human's, marked as a change to the task; a reader that does not know the kind must not drop the event. The scoper reads it when no run has started yet (SI9).

### 4.5 Strict Author Isolation (Fixes Bugs #4 and #5)

- **Open proposal threads (pre-filing):** Every open proposal in `internal/chat/proposal.go` is keyed by `(provider, workspace, channel, thread)` and binds `AuthorUserID`. If any user other than `AuthorUserID` mentions the bot or replies in that proposal thread, the adapter **never modifies the proposal** and posts an ephemeral notice (or short thread hint) telling them to start their own mention/DM. Only `AuthorUserID` can answer gaps, revise the draft, or click Confirm/Cancel.
- **Filed room threads (post-filing):**
  - Non-authors who are linked repo readers may run **read-only Tier-0 queries** (`status`, `pr`, `changes`, `needs`) — verified by the broker on every call.
  - Non-authors **cannot** trigger state-aware `answer`/`plan_review` capture or spend `tierOne` classifier calls, unless they are a repository maintainer responding to a maintainer-only card (`forge.push` approval where four-eyes *requires* a second maintainer!).
  - Confirm cards for write intents (`answer`, `plan`, `split`, `stop`, `retry`, `steer`, `amend`) bind `RequestedByUserID` in the signed button payload (the value's `by`) and reject clicks from any other user with an ephemeral `"Only the requester can confirm this action."`. The adapter answers that message; under a signed transport the broker refuses the same click on its own (`not_requester`, §3.3), so author isolation does not rest on the adapter alone.

### 4.6 Interactive PR Links & Multi-Issue (`wholePlans`) Attribution (Fixes Bug #8)

- Interactive `room.pr_opened` webhook projection renders `<PR_URL|Pull request #N>` (the URL built from the thread row's repository and the event's PR number, or read through `room_pr`, as `upkeep.go` does: the broker's webhooks are id-only and carry no URL) rather than plain text `"Pull request #N opened."`.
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
  - The line carries no issue title either: a title filed from a DM is derived from the DM's text.
  - A task on a private repository (an internal room) posts to the feed only the phase and the Room UI link, with no repository name and no issue or PR link: a team channel's members are not the repository's readers. With `allowPrivateRepos: false` the projector has nothing more than that to post anyway (§2.2).

### 5.3 Lightweight Slack App Home Dashboard (`app_home_opened`)

- Subscribes to Slack's `app_home_opened` event (`tab == "home"`).
- Calls the broker's `GET /api/chat/home?user=<user>&workspace=<team>` (one delegated read, §3.1: the person's needs as `GET /api/needs` derives them, each with its room's `channel`/`thread` binding, and up to 10 of their open rooms as `rooms_list {mine}` selects them, Lock 3 stubs and a `restrictedCount`), plus the `GET /api/chat/repos` link status. `needs_list` and `rooms_list` could not serve it: the App's own reads are per room (R13), never per login.
- Publishes a clean Block Kit Home View (`views.publish`) containing:
  1. **Account status:** linked GitHub `@login`, or, unlinked, how to start linking (`link` in a DM), as text: the view has no button (ruling, Phase 2 T6: minting a link code on view is a side effect).
  2. **Needs your attention:** pending `forge.push`, `plan_review`, `split_proposed`, `needs_author` items with deep links to their Slack thread and Room UI.
  3. **Your active tasks:** up to 10 open rooms with phase badge, repo, PR link, and `[Open Room]` link.
  4. **Quick hint:** `"DM me any task to start, or type inbox / my tasks / help."`
- Purely read-only UI inside `internal/chat/slack/home.go`; its one new broker API is `GET /api/chat/home` (client `chat.Broker.Home`). Restricted rooms (§2.2, item 5) are shown as a count with the web UI link. The view writes nothing: linking and unlinking are the DM's `link` and `unlink` commands (`chat_link_code` / `chat_unlink`).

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
    ReplayKey   string // deterministic unique key inserted into chat_replay_fence; empty when unsigned
    Signed      bool   // true when cryptographically verified by broker; false on unsigned transports
    BoundText   string // the card's maku_text block as the provider echoed it in the signed payload (§3.3 step 5); empty when unsigned
    MessageAt   time.Time // when the clicked card was posted, from the signed payload: what confirmTTL is measured from
    SignedAt    time.Time // the provider's signed timestamp: what the fence row's expiry is derived from
}

type ProofVerifier interface {
    Provider() string
    VerifyEdge(ctx context.Context, cfg ProviderConfig, proof RawProof) (workspaceID string, err error)
    VerifyAction(ctx context.Context, cfg ProviderConfig, proof RawProof) (VerifiedAction, error)
}
```

A verifier that cannot produce `BoundText` for its provider (no signed snapshot of the card) is not a signed transport for free-text writes and decisions, and says so by leaving `Signed` false: the SS4 rule then applies to it.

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
      mode: "on"                   # "on" (default when url set) | shadow | off; quoted, a bare on is a YAML 1.1 boolean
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
- Legacy `human.slackLink`, `human.slackDecide`, `human.slackStop`, `human.slackRetry`, `human.slackAnswer`, and `human.slackIntents` remain accepted for **one release cycle**: `ApplyDefaults` synthesizes `human.chat.providers.slack` from them and appends one deprecation warning to `cfg.Warnings` (once per load, not once per `Validate()`). Declaring *both* `human.chat` (a provider or `intents`) and any legacy `human.slack*` fails `Validate()` with a clear conflict error: one source of truth per install, so an operator moves the six blocks and the intents together.
- **What the shim synthesizes:** `transport: socket`, `allowPrivateRepos: false`, `allowUnsignedDecisions: false`. No legacy block has a signing-secret field (the previous `maku-slack` holds the secret itself), so there is nothing to map to `events`. `allowUnsignedDecisions` stays `false` even when `human.slackDecide` is set: the legacy `/api/slack/decisions` route keeps deciding from its own block exactly as today and never consults the synthesized provider, so setting the flag would only raise `chat_unsigned_deputy` on every legacy install. The cost: a legacy install has no push approvals on the new `/api/chat/decisions` route until it declares `human.chat`.
- **Version skew, both ways.** New broker with the previous `maku-slack`: the legacy blocks and routes serve it. New `maku-slack` with a legacy broker config: it calls `/api/chat/*` against the synthesized socket provider, so it must itself run `transport: socket`. A native `human.chat` file serves no `/api/slack/*` route (§1.2), so the broker config and the adapter move together in that step; the upgrade notes give the order.
- **`Validate()` on `human.chat`:** a provider key must be one with a registered verifier (`slack`); `principal` must be in `human.mcp.sponsored` and unique across providers; `workspaceID` must match the provider's id shape; `transport: events` requires `signingSecretFile` and `socket` refuses it; `allowUnsignedDecisions: true` under `events` changes nothing and raises no banner; `internalURL` and `internalAPIKeyFile` are set together; `mode` is `on`, `shadow` or `off`. `human.chat` is refused in `mode: local`, as the six blocks are.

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
  - Egress policy allows only `maku-broker` (cluster) and `slack.com` / `wss-primary.slack.com` / `wss-backup.slack.com` (HTTPS/WSS 443). The adapter never reaches `maku-factory`: Locks 2 and 3 are the broker's (§2.2), so the factory's API must not be a second way in.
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
> 3. Under signed transports (Slack Events API, Teams Bot Framework), `maku-broker` verifies the cryptographic signature, enforces a durable replay fence, parses actor, action, target and the card's bound text solely from the verified bytes, and checks the `textHash` and display binding; the chat adapter never holds signing secrets. This proves a real click by a user with standing on the named target, once; it does not prove the rest of the card was honest (§3.1).
> 4. Under unsigned transports (Slack Socket Mode, Matrix `/sync`), every other chat write rests on the adapter's word and is recorded as `proof: unsigned`, and `forge.push` approval buttons fail closed to the OIDC Room Web UI unless an operator explicitly enables `allowUnsignedDecisions: true` (raising `chat_unsigned_deputy`).
> 5. Nothing unredacted leaves any broker request; `redact` runs before append, factory forwarding, logging, or error replies.

### Threat Matrix & Named Tests

| Threat | Defense | Pinning Test |
|---|---|---|
| Compromised `maku-slack` forges `forge.push` approval in Events API mode | `signing-secret` absent from `maku-slack`; broker verifies raw HMAC-SHA256 | `TestChatVerify_RejectsInvalidAndStaleSignature`, `TestChatProof_EventsModeParsesVerifiedBytesOnly` (an altered body or no proof is `401 invalid_signature`), `render.sh` asserts no `signing-secret` in `maku-slack` (Phase 2) |
| Compromised `maku-slack` downgrades Events API install to unsigned mode | Broker checks configured `transport == "events"` and rejects `transport: "socket"` payloads | `TestChatProof_RefusesTransportDowngrade` |
| Compromised `maku-slack` replays a captured Confirm/Approve HTTP payload | Durable Postgres `chat_replay_fence` (10-min TTL) rejects duplicate `replayKey` across replicas | `TestStore_ChatReplayFence_RejectsDuplicate`, `TestChatProof_ReplayRejected`, `TestChatActs_AcceptsDMChannelsAndProof` (a replayed stop is `409 replay_detected`) |
| Compromised `maku-slack` tampers with free text (`answer`/`steer`/`amend`/`plan:revise`) after user clicks Confirm | Broker checks `sha256(req.Text)` matches `th` inside Slack-signed button `value` | `TestChatProof_RefusesTextHashMismatch` |
| Compromised `maku-slack` shows one text on the Confirm card and binds the hash of another | The signed snapshot's `maku_text` block must equal `req.Text` | `TestChatProof_RefusesDisplayMismatch` (Phase 2 Task 0: the display binding needs a captured Slack payload) |
| Compromised `maku-slack` replays a real click against another room, approval or route | Signed value binds room and target; `action_id` must match the route; thread row bound at first write | `TestChatActs_AcceptsDMChannelsAndProof` (room swap, decision target and thread binding are `403 target_mismatch`; a retry click on the stop route and a closed sub-action are `403 action_mismatch`), `TestChatProof_EventsModeParsesVerifiedBytesOnly` (a plan click on the split route), `TestChatProof_ActionGrammarClosedPerKind`, `TestStore_ChatThreads_BoundAtFirstWrite` |
| Compromised `maku-slack` presents one user's click as another's, or an expired card's | Value `by` must equal the verified user; signed `message.ts` within `confirmTTL` | `TestChatActs_AcceptsDMChannelsAndProof` (another user's Confirm and a Confirm naming no one are `403 not_requester`, a deeper retry by another user too; a card older than `confirmTTL` is `409 confirm_expired`) |
| Compromised `maku-slack` files a task for a user who confirmed nothing (Events API) | `/api/chat/tasks` needs the signed Confirm; `run_create` with `on_behalf_of` refused `proof_required` for an `events` provider's principal | `TestChatTasks_FilesStoredPlanFromSignedConfirm`, `TestRunCreate_EventsProviderRequiresProof` (Phase 2 Task 0) |
| Compromised `maku-slack` reaches the unproofed legacy decision route on a hardened install | `/api/slack/*` registered from the legacy blocks only; a native `human.chat` file has none | `TestServer_NativeChatConfigServesNoLegacySlackRoutes` |
| An upgrade of a legacy `human.slack*` install grants the chat routes authority the file never gave | A synthesized provider serves `/api/chat/{decisions,stops,retries,answers}` only where `slackDecide`, `slackStop`, `slackRetry` or `slackAnswer` is set | `TestServer_SynthesizedChatServesOnlyItsLegacyRoutes` |
| The adapter of one provider or workspace speaks for another | One principal per provider; `onBehalfOf` must name the caller's own provider and workspace | `TestChat_RefusesForeignProviderOrWorkspace` |
| A maintainer amends the task from chat, then approves the push alone | Amenders are prompters of every later run | `TestStore_PromptersIncludeAmenders` (Phase 3) |
| Private-repository text reaches a SaaS chat through a read (`my tasks`, `status`, the feed) | Lock 3 stubs internal rooms on every read of the provider's principal | `TestChatReads_InternalRoomIsAStubWithoutLock3` (Phase 2 Task 0) |
| Compromised `maku-slack` in Socket Mode attempts `forge.push` approval | Broker refuses `403 unsigned_decisions_disabled` by default | `TestChatProof_SocketModeDecideFailClosed`, `TestChatActs_AcceptsDMChannelsAndProof` (a socket decision is `403 unsigned_decisions_disabled`) |
| User B steals User A's open proposal thread or injects answer into User A's filed thread | Strict `AuthorUserID` binding on proposals & Confirm cards; non-author write replies ignored | `TestProposal_IgnoresNonAuthorMention` (Phase 2), `TestRouter_NonAuthorReadOnlyOnly` (Phase 3) |
| Private repo code leaks via Slack or public classifier | 3-lock private gate + server-derived `dataClass` + internal-only classifier route | `TestRunCreate_PrivateRepoRequiresAllThreeLocks`, `TestIntentClassify_PrivateRepoRequiresInternalRoute` (Phase 3) |
| Single user drains team's shared Slack daily budget | Atomic 3-key ledger charges `github:<login>` alongside `system:<principal>` and fleet | `TestLedger_ReserveChargesFleetPersonAndSponsorAtomically` |
| Compromised `maku-slack` queries Kubernetes API or reads cluster secrets | Zero K8s client, `automountServiceAccountToken: false`, no RBAC, no apiserver NetworkPolicy | `charts/maku-slack/tests/render.sh` asserts `automountServiceAccountToken: false` and zero Role/RoleBinding |

---

## Observability

All metrics follow Maku's convention: Go instruments use `rooms_*` / `agent_factory_*` prefixes and are exported under `maku_*` via `metrics.MakuName`. Label cardinality is strictly bounded (never message text, user ID, channel ID, workspace ID, or room ID on counters). The first three families are the broker's (`internal/metrics`). The last two are counted in the adapter, which has its own recorder and its own family: `slack_*`, served as `maku_slack_*` (`metrics.MakuName` already maps it, and `maku_slack_intents_total` exists today). An adapter instrument is not registered in the broker's set, and a Teams adapter brings its own family.

| Go Instrument | Scraped Prometheus Metric | Labels | Purpose |
|---|---|---|---|
| `rooms_chat_proof_total` | `maku_rooms_chat_proof_total` | `provider`, `transport`, `result` (`ok`, `invalid_sig`, `stale`, `replay`, `text_hash_mismatch`, `action_mismatch`, `target_mismatch`, `not_requester`, `confirm_expired`, `downgrade_refused`, `unsigned_refused`, `too_large`, `malformed`, `unavailable`, `not_permitted`, `thread_conflict`): a closed set, every refusal of §3.3 one value, plus the scope refusal of §1.2 (`not_permitted`: another provider or workspace than the caller's own, claimed or verified; a verified team that is not `workspaceID` answers `workspace_mismatch` and counts as `not_permitted`) and the thread binding's `409 thread_conflict` of §1.1. Each request counts once: `VerifyAction` counts its own refusals, and a route counts its answer through `ChatProof.settle`, which records `target_mismatch`, `action_mismatch`, `not_requester` and `confirm_expired` as themselves and every other answer, the route's own post-proof refusals (`bad_request`, `secret_detected`, `not_linked`, …) included, as `ok`: the proof passed, and `rooms_chat_actions_total` carries the route's outcome | Deputy verification audit & intrusion signal |
| `rooms_chat_actions_total` | `maku_rooms_chat_actions_total` | `provider`, `action` (`task`, `plan`, `split`, `answer`, `stop`, `retry`, `steer`, `amend`, `decide`), `proof` (`signed`, `unsigned`), `result` (`ok`, `refused`, `error`) | First-class conversational action health |
| `slack_intents_total` (adapter; the existing family, two labels added) | `maku_slack_intents_total` | `tier` (`top0`, `thread0`, `state`, `tier1`), `intent` (the closed list of `internal/intent`, plus the top-level command names), `outcome` (`executed`, `confirm_posted`, `shadowed`, `unknown`, `private_skipped`, `capped`) | Conversational router funnel & Tier-1 accuracy |
| `slack_socket_state` (adapter) | `maku_slack_socket_state` | none (on the adapter's ops port) | `1` connected / `0` disconnected for Socket Mode health alert |
| `rooms_chat_verify_duration_seconds` | `maku_rooms_chat_verify_duration_seconds` | `provider` | Latency of `POST /api/chat/verify` (SLO: p99 < 25 ms); buckets: 1, 2.5, 5, 10, 25, 50, 100, 250, 500 ms, 1 and 2 s (25 ms among them for the SLO) |

The legacy families (`maku_rooms_slack_links_total`, `maku_rooms_slack_decisions_total` and the stop, retry and answer counters) keep their names and keep counting the legacy routes until those are removed; the link counter also counts `/link/chat/slack`, so no dashboard goes blank during the window.

**Logging:** `log/slog` structured fields record `provider`, `workspace`, `room`, `task`, `action`, `tier`, `intent`, and `reason` — **never** message text, button payload prose, tokens, or signature values.

---

## Acceptance Criteria (AC1–AC12)

| AC | Criterion |
|---|---|
| **AC1 (SS1 Zero-Ingress Default)** | `profile: pilot` and default `slack.enabled: true` start `maku-slack` in Socket Mode with zero public ingress (`expose.slack` absent) and complete DM intake → Confirm → PR opened end to end. |
| **AC2 (SS2 Broker-Only Secret)** | In `transport: events`, `signing-secret` exists exclusively in `maku-broker`. `charts/maku-slack/tests/render.sh` fails if `signing-secret` appears anywhere in `maku-slack` manifests. |
| **AC3 (SS3 Replay & Tamper Fence)** | Replaying a signed interactive payload returns `409 replay_detected` across broker replicas (Postgres `chat_replay_fence`). Altering free text (`answer`/`steer`/`amend`/`plan:revise`) after signing, or binding a hash the card did not display, returns `400 text_hash_mismatch`. A signed click sent to another route, room or target returns `403 action_mismatch` / `target_mismatch`. On an `events` provider, a task is filed for a human only through a signed Confirm, and a native `human.chat` install serves no `/api/slack/*` route. |
| **AC4 (SS4 Unsigned Fail-Closed + Banner)** | In `transport: socket`, `forge.push` renders a read-only Room UI link and broker returns `403 unsigned_decisions_disabled`. Setting `allowUnsignedDecisions: true` enables the buttons and surfaces `chat_unsigned_deputy` in `GET /api/install` and the Web UI banner. |
| **AC5 (SS5 Invariant 8)** | Zero path from any chat event injects into a live agent turn. `steer` appends `DeliveryQueued` for the next run's brief and triggers four-eyes (SI17); `amend` appends `KindTaskAmended` quoted in every subsequent brief and mirrors a GitHub issue comment. Both the steerer and the amender are prompters of the runs their words reach, so four-eyes refuses either as that push's approver. |
| **AC6 (SS6 DM Cockpit + Team Feed + App Home)** | A linked user can DM the bot with no static `channels:` config, run `inbox` / `my tasks` / `help` at zero LLM cost, file a task on an eligible repo, view their dashboard in Slack App Home, and optionally mirror read-only lifecycle summaries (without DM text) to a team channel. |
| **AC7 (Zero-K8s Adapter)** | `maku-slack` runs with `automountServiceAccountToken: false`, zero `Role`/`RoleBinding`, zero `controller-runtime` import, zero apiserver egress, and persists all thread mappings in broker Postgres (`chat_threads`) pruned by `maku-broker retention`. |
| **AC8 (Full Async Loop & Live Tier-1)** | `plan_review` (`approve`/`revise`/`split`), `split_proposed` (`accept`/`decline`), `needs_author` (`answer`), `stop`, `retry`, `retry_deeper`, `steer`, and `amend` all work via both buttons and natural-language replies (Tier-0 + live Tier-1 `intent_classify`), always gated by an author-only 10-min Confirm/Cancel card. |
| **AC9 (Private Repos 3-Lock Gate)** | Private repos derive `dataClass: "internal"` server-side and succeed from chat iff `privateCode.acknowledged`, `human.intake.plan.internal`, and `allowPrivateRepos: true` are all set; private-repo Tier-1 classification uses only `internalURL` or skips cleanly. With `allowPrivateRepos` unset, no read made for a chat principal returns an internal room's title, repository, summary or diff. |
| **AC10 (Honest Per-Person + Aggregate Budgets)** | With `budgets.perPerson` enabled, chat tasks with `onBehalfOf` charge `github:<login>` under `budgets.perPerson` AND `system:<principal>` as outer daily breaker atomically in one `ledger.Reserve` transaction; DM `max_cost` uses `min(workflowCeiling, principal.maxCostUSD)`. |
| **AC11 (Author Isolation & Parity Fixes)** | Non-author mentions cannot hijack open proposals; non-author thread replies cannot trigger writes or spend classifier budget; interactive PR opened includes clickable URL; `wholePlans` secondary rooms preserve `Author`/`Filer`; task starters with `MayStart` can stop/retry their own tasks. |
| **AC12 (Consolidated Config & Clean Multi-Chat Seam)** | `human.chat` replaces all 6 `human.slack*` blocks (with 1-release deprecation shim); `internal/chat` imports zero Slack SDK packages; broker `ProofVerifier` and Postgres schema require zero schema/route rewrites for future Teams and Matrix adapters. |

---

## Phased Implementation Roadmap

Work is decomposed into four independently shippable, PR-sized plans under `docs/superpowers/plans/`:

1. **[Phase 1 — Core Chat Seam, Postgres Storage, Broker Proof Verifier & Budgets](../plans/2026-11-29-chat-phase1-core-seam-and-storage-plan.md):** Postgres migration (`chat_links`, `chat_link_codes`, `chat_threads`, `chat_replay_fence` + retention), `human.chat` config (+ deprecation shim), `chat_unsigned_deputy` install banner, `/api/chat/*` verification/threads/repos routes, server-derived `dataClass` + 3-lock private repo gate, 3-key atomic ledger reservation, and `stop`/`retry` starter standing alignment.
2. **[Phase 2 — `internal/chat` Core, Slack v5 Socket Mode, DM Cockpit, App Home & Zero-K8s Adapter](../plans/2026-11-29-chat-phase2-socket-mode-dm-and-adapter-plan.md):** Extract `internal/chat` + `internal/chat/slack`, implement Socket Mode WSS & hardened Events API (zero `signing-secret` in adapter), broker-backed `chat_threads` client (removing K8s client/ConfigMap), 1:1 DM cockpit + dynamic repo resolution + optional team-channel feed + App Home, and fix author-isolation / PR-link / `wholePlans` bugs. It also carries the broker work the adapter is the first caller of (`/api/chat/tasks`, the display binding if Phase 1 left it out, Lock 3 on reads) and the `charts/maku-slack` change, because `task chart:check` loads the chart's rendered config with the adapter's own loader: the loader and the chart cannot change in different pull requests.
3. **[Phase 3 — First-Class Conversational Loop (`plan`/`split`/`steer`/`amend` & Live Tier-1 Intents)](../plans/2026-11-29-chat-phase3-conversational-loop-plan.md):** Wire `plan_review` and `split_proposed` end to end, implement `KindTaskAmended` + `brief.Build` + GitHub mirror (SI9) and queued `steer` + four-eyes (SI8/SI17), graduate Tier-1 `intent_classify` from shadow to live (fixing `retry_deeper` schema + private-repo classifier guard), and add top-level DM/mention Tier-0 commands (`inbox`, `my tasks`, `help`).
4. **[Phase 4 — Helm Consolidation, `maku install`, Docs & Live Proof](../plans/2026-11-29-chat-phase4-helm-install-and-docs-plan.md):** Consolidate `charts/agent-factory`, `charts/maku`, `charts/maku-slack`, and `charts/maku-factory` (Socket Mode default, zero K8s RBAC/apiserver egress, `signing-secret` broker-only assertion in `render.sh`, umbrella `global` wiring), update `internal/install` wizard, update reader docs (`website/content/docs/use/slack.md`, `reference/security-controls.md`, `status.md`), and verify AC1–AC12.

---

## Not in This Spec

- **Live mid-turn steering:** Injecting human chat text into an actively executing agent turn remains prohibited (Invariant 8 / SS5).
- **Teams and Matrix adapter implementations:** Their contracts, proof verification rules, and identity shapes are settled in §6; shipping `cmd/maku-teams` and `cmd/maku-matrix` belongs to separate follow-up implementation plans once Slack v5 is live.
- **Historical `factory-slack-threads` ConfigMap migration:** In-flight 30-day threads keep clickable Room UI URLs in Slack and cycle out naturally without a one-off K8s-to-Postgres migration job.
- **Slack Workflow Builder / Canvas / Huddles / voice notes:** Out of scope.

## Open items

- **App Home group standing (§3.1, §5.3):** `GET /api/chat/home` assumes the agents-group standing from link time. Follow-up: record the person's group standing on the `chat_links` row (or re-verify it at their next web sign-in), and unlink, or answer as unlinked, a person whose standing has lapsed.
- **Live-capture fixture (§3.2):** the `block_actions` fixture the broker's Slack verifier and the adapter test against is built from Slack's documented shape, not a live capture. A mismatch fails closed (`text_hash_mismatch`). Follow-up: replace it with a captured request before calling the Events transport hardened.
- **Fence-free verify mode for write clicks (§3.2, R-B3):** `/api/chat/verify` refuses a write-grammar click (`action_mismatch`), so under the Events API the adapter cannot verify a `confirm:task` it refuses locally (a stale or closed proposal, a changed plan) and stays silent. Follow-up: a verify mode that checks only the signature, the timestamp and the workspace of a write click, writing no fence, so those refusals can be said.
- **Maintainer filing dropped (R-B3b):** a maintainer can no longer file someone else's proposal from Slack (no ✅, author-only Confirm). Follow-up if wanted: a delegated Confirm for maintainers, held to the same proof.
- **Filed line without its sponsor (§4.6):** `/api/chat/tasks` does not answer the GitHub sponsor, so the Filed line no longer names it. Follow-up: return the sponsor's login from the route and restore the line.
- **DM thread policy (§5.2):** a DM-filed task's thread has the default notify list and no decision card. Phase 3 (ruling R4) turned on plan, split, answer, steer and amend there (the pause cards, the phrases, the captures, and Tier-1 following the broker's mode); Stop and Retry stay off, and a signed Stop or Retry clicked in a DM is dropped. Follow-up: a `dm:` block in the adapter's config (`notify`, `intentActions`) so an install can turn Stop and Retry on in DMs.
- **`my tasks` names no pull request (§4.2, R10):** `GET /api/chat/home`'s rooms carry no PR, so `my tasks` lists title, repository and phase with the Room UI link. Follow-up: add the room's PR number and URL to the home read and show them.
- **Split children do not see amendments (§4.4, SI9):** a child task is created from the parent's spec text in its own room, so an amendment made before `split_accepted` is quoted to no child run. Follow-up: carry the parent's amendments into each child's spec, or quote the parent room's amendments in a child's first brief.
- **The scoper and triager briefs do not quote amendments (§4.4, SI9):** every implementer brief does (the room page's run start through `store.BriefSources`, the factory's first brief in its `AMEND-DATA` fence, and its revision brief, which reads the room's amendments from its first event), and so does any run `brief.Build` briefs. The scoper's and triager's briefs (`reconciler.ScoperBrief`, `TriagerBriefWithRoutineHistory`, through `briefWithQueue`) are built from the task's spec and the room's queue, not its log, so a plan revision's scoper run does not see an amendment made during plan review. Follow-up: quote `amendBlock` in `briefWithQueue`'s first-brief path as `nextImplementer` does.
- **The factory reads a whole room for its amendments (§4.4, SI9):** every factory implementer brief pages the room's log from its first event to find its `task_amended` messages, while the broker answers the same question from the `events_amendments` index (`store.BriefSources`). This is bounded today only because a room's event cap equals the read cap. Follow-up: a broker system route serving the room's newest amendments from that index, which the reconciler calls instead of the whole-room read.
- **A pending amendment mirror is never retried (§4.4, SI9, R6):** `POST /api/chat/amends` answers `amended` with `mirror: "pending"` when the factory's three in-request attempts fail, the factory cannot be reached, or the route's 27 s budget cuts the mirror; the amendment stands in the room log and the click is not asked for again, but nothing posts its issue comment later. Follow-up: a sweep that re-mirrors `task_amended` events whose seq is not in the task's `amend-mirrored` annotation, owned by the factory (reading the amendments from the broker) or by a broker system route.
- **A mention in a filed thread skips the filed router (§4.2):** a reply in a filed thread goes through the router, but a mention there (`@maku status`, `@maku stop`, `@maku steer: …`) reaches the mention flow, which answers the proposal's "already filed" line (Phase 2's `reply()` ignores a message carrying the mention). Inside a thread, `status`, `needs me` and `what needs me` are not top-level commands, so they are not read as `my tasks` or `inbox`. Follow-up: route a mention inside a filed thread, its mention stripped, through the same filed router.

---

## Review amendments (2026-11-29)

An independent review of this spec and its four plans, read against the code and against the rulings Phase 1's implementation had to make. One line each: what changed, and why.

**Security**
- §3.1, §3.3, §6.1, Invariant 8: a signed `th` is written by the adapter, so it never proved what the user saw; the card's bound text is now checked against the signed snapshot (`maku_text`), and §3.1 states what each transport proves and what it leaves open.
- §3.3: the signed value binds the room and the target, the `action_id` must match the route, `by` and the card's age are checked by the broker (Phase 1 ruling, Task 4): a real click cannot be replayed against another room, route or user.
- §1.2, §3.3, threat matrix: `POST /api/chat/tasks` added, and `run_create` with `on_behalf_of` refused for an `events` provider's principal; filing was the one write with no proof on a hardened install, and no plan built the handoff binding the spec described.
- §1.2, §7.1: legacy `/api/slack/*` routes keep today's unproofed shape (ruling R3) and are registered from the legacy blocks only; as "aliases" on every install they would have been a way around the proof.
- §1.2, §2.1: one principal per provider, and `onBehalfOf` must name the caller's own provider and workspace; the generalized identity otherwise let one adapter's bearer speak for another workspace.
- §2.2 item 5, §5.2, §5.3: Lock 3 now covers reads and the team feed; a private-repository room filed from the web UI would otherwise show its title and summary in a SaaS chat.
- §4.3, §4.4: an amender is a prompter of every later run; `store.Prompters` did not see amendments, so four-eyes could be walked around from chat. A steer goes through the queue insert, which is what makes its author a prompter.
- §3.1, §3.3: Socket Mode writes are described as the adapter's word and recorded `proof: unsigned`; the table said "requires explicit author Confirm click", which the broker cannot know.
- §1.1, §3.3: the fence row's expiry follows the signed timestamp, and a signed click is single-use from verification (Phase 1 ruling, Task 4).
- §1.1, §1.2: a thread row is bound at its first write and `is_dm` is derived by the broker.

**Facts against the code**
- §2.4: `spec.starter` does not exist and `MayStart` takes `(login, budgets)`; the rule is now `IsMaintainer || (requestedBy && MayStart)` then `actLoginWrites`, with `cancel.go`'s real rule cited.
- §2.3: a sponsored principal's `repositories` has no wildcard and lives in the factory's config, not the broker's.
- §2.2, §4.2: `intent_classify` takes no room today, so the private-repository guard had nothing to read; a `room` argument is added and the class comes from the `Room`.
- §4.2: six of the "missing" intents are new labels, not schema drift; SI4 falls back to the whole reply and does not reject.
- §3.3: `th` is defined once, over exact bytes, on the digest `intent.TextHash` already computes (ruling R4), and lives in `internal/intent`.
- Bug table rows 6 and 7: corrected locations (`intentclassify.go:171` added; `cancel.go:95-108`).
- §4.6: the broker's webhooks are id-only; the PR URL is built from the thread row, not supplied.
- Observability: the socket gauge and the router funnel are the adapter's instruments (`slack_*`, served `maku_slack_*`), not the broker's `rooms_*`; refusal labels completed; histogram buckets named.

**Contradictions and gaps**
- §1.1: the migration paragraph argued with itself; it now states the decision (ruling R1), the extra display columns (Task 1 ruling) and the rollout and rollback consequences.
- §7.1: the legacy shim synthesizes `socket` with `allowUnsignedDecisions: false` (ruling R2 as amended in Task 2), since no legacy block holds a signing secret; version skew and the `human.chat` validation rules are written down.
- §2.1: the identity grammar accepts three providers while config enables one; the CRD length change and the factory's `slackLinks` switch are stated (Task 3 rulings).
- §2.2: `dataClass` stays in the schemas, optional and unread (ruling R6); the derivation fails closed; the three locks name where each is checked and share one helper (ruling R5).
- §2.4: the ledger rulings of Task 7 (per-person off, retries, the meter, narration, the `charged-sponsor` annotation).
- §4.2, §7.1: who owns the intents switch, and the YAML 1.1 `on` trap.
- §4.4: the amend's commit point and mirror retries, and where the new kind is rendered.
- Roadmap and plans: `charts/maku-slack` moves to Phase 2 (the chart test loads its config with the adapter's loader), Phase 3 and 4 gain the tasks the acceptance criteria had no owner for.

**Flagged, not applied** (kept as ruled; see the review report)
- Dropping `slack_link_codes` in the same migration (R1) broke link-code minting on old replicas during a rolling update. Applied after the flag: R1 is reversed, and §1.1 now keeps both legacy tables until the next minor's cleanup migration.

## Review amendments (Phase 3)

What shipped differs from the text above in these places; the sections stand as written for history.

- **§4.5, R13: reads are thread-scoped.** Filed-thread reads (`status`, `pr`, `changes`, `needs`) answer anyone in the thread with no per-reader broker check: no per-reader read API exists, and the thread already narrates the room. Writes, the state capture and Tier-1 are the thread binding's Author or Filer only, failing closed on a missing binding, a binding naming neither, or an unreadable thread store. The maintainer-card exemption holds for the split decision only: anyone in the thread may draw a split Confirm, bound to them, and the factory decides their maintainer standing; plan openers stay requester-only (the plan route accepts the issue's author).
- **§5.2, R4: DM threads.** See the amended Open item: plan, split, answer, steer and amend are on in a DM; Stop and Retry are off.
- **Observability: `slack_intents_total` as shipped.** `tier` is `"1"` only; `intent` is one of `intent.All`'s sixteen labels; `outcome` is `shadowed`, `refused`, `not_enabled`, `answered`, `proposed`, `hinted` or `act_off`. Tier 0 stays on `slack_thread_answers_total{question}`, whose label is tier 0's reading (a subset of `intent.All`). Top-level commands are not counted.
- **§4.3: revise is reply-only.** The plan-review card carries `[Approve plan]` and `[Split]` openers and no `[Revise]` button: a revise note is the requester's reply while the plan waits, captured into a `plan:revise` Confirm. Tier 0 also reads `answer: …` and `next run: …` (a steer), as the table lists.
- **§4.3: the split card lists no child titles.** Neither `summary/v1` nor `task/v1` carries the proposed parts, so the card points at the issue and the Room UI.
- **§4.2: help and inbox.** `help` lists the top-level commands, the filed-thread phrases and the Room UI URL; `inbox` links each need's Room UI page and its Slack thread. A mention inside a filed thread still reaches the mention flow (Open item).
