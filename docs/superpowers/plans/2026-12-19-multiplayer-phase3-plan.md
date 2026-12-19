# Multiplayer, phase 3: Slack v6 (calm threads, universal feed, Team sync, Modals and Project cards): implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Transform `maku-slack` into a calm, universal, multi-player team surface that works first-class over Socket Mode on local k3d: threads stay silent unless `@maku` is mentioned or a button/modal is clicked (retiring the Tier-1 LLM classifier); every task on a configured repository opens one live-edited root message + thread regardless of origin (MCP, Web UI, CLI, GitHub, Slack); human replies sync bidirectionally with the Web UI `Team` panel under Lock 3 and active `/link/slack` checks; co-maintainers can act in threads through native Slack Modals (`Answer`, `Revise plan`, `Queue note`); each Project maintains one live-edited Project card in its umbrella channel; and high-risk approvals (`forge.push`) and live `Steer now` stay strictly in the OIDC Web UI under Socket Mode.

**Architecture:** One Atlas migration adds `chat_comment_dedup` and `chat_project_cards` tables plus `root_message_id` / `project_id` on `chat_threads` (leaving `events` append-only). `internal/bridgeapi` adds `POST /v1/events/project-updated` (mirroring `routinepaused.go`), driven by `internal/factory/project/poller.go` to emit ID-only `project.updated` webhooks. `internal/humanapi` adds `/api/chat/comments` (POST inbound Slack reply + GET outbound redacted comment under Lock 3), `/api/chat/projects/{id}` (Lock 3 project read for chat), and `/api/chat/project-cards` (state store), and retires `intent_classify`. `internal/chat/slack` drops non-`@maku` command interception in filed threads, routes non-`@maku` replies to `POST /api/chat/comments` (with a one-time ephemeral link nudge for unlinked users), opens live-edited root messages for non-Slack tasks (`feedMode: all | quiet`), removes the adapter-side requester-only write gate (deferring to unified GitHub standing D2), adds `views.open` and `view_submission` handling (both Socket Mode and Events API), and projects debounced Project cards. `maku-slack` keeps zero Kubernetes imports (`hack/slackdeps.sh`) and zero signing secrets.

**Tech Stack:** Go 1.27.4 (stdlib `testing`, `httptest`, testcontainers Postgres for `internal/store`), Atlas SQL migrations, Slack Block Kit + Modals + Socket Mode (`slack-go/slack`), Helm charts (`charts/maku`, `charts/maku-slack`, `charts/agent-factory`), Hugo reader pages.

**Spec:** [`docs/superpowers/specs/2026-12-19-multiplayer-design.md`](../specs/2026-12-19-multiplayer-design.md), decisions D7, D8, D9, D10, D11, D12, and D17. Builds on [phase 1](2026-12-19-multiplayer-phase1-plan.md) and [phase 2](2026-12-19-multiplayer-phase2-plan.md).

## Global Constraints

- **TDD.** Failing test first, minimal implementation, commit per task. `go test -race -count=1`, stdlib `testing` only.
- **Gate:** `task check` exits 0 before each PR (Docker running). Lint via `task lint`.
- **Zero-Kubernetes Slack adapter:** `hack/slackdeps.sh` must exit 0 on every PR touching `internal/chat` or `internal/app/slackapp`. Never import `k8s.io` or `controller-runtime`.
- **Broker-only signing secrets:** `maku-slack` never reads `signingSecretFile`; Socket Mode never enables unsigned `forge.push` buttons by default (D12).
- **ID-only webhooks (R19):** `room.team_comment` and `project.updated` carry IDs and closed enums only — zero comment text, zero titles.
- **Lock 3 on private repositories:** every chat read/write route checks `dataClass != "public" && !cfg.AllowPrivateRepos` before returning or accepting text.
- **SPDX first line** on every new `.go` file (`// SPDX-License-Identifier: Apache-2.0`).
- **Config backward compatibility (D7):** accept legacy `intents` / `collectReplies` keys on `maku-slack` and `human.chat.intents` / `human.slackIntents` on `maku-broker` for one release cycle with a structured deprecation warning and no-op behavior so existing Helm configs do not crash on upgrade.
- **Reader pages** pass `task docs` and `task names`.
- **One branch and one PR per slice.** Conventional Commits in English. **No `Co-Authored-By` trailer and no "Generated with" line.**
- **Never run a command with `HOME=...` or `env -i`.** Ignore `.worktrees/`.

## Verified before planning (read at `89c6c7bc`)

| Question | Answer |
|---|---|
| Where does `maku-slack` intercept non-`@maku` replies in filed threads? | `internal/chat/slack/flows.go:228-236` (`reply` → `filedReply`) and `internal/chat/slack/events.go:228` (`ev.Type == "message"` → `a.reply`). |
| Where does `maku-slack` drop non-Slack tasks? | `internal/chat/slack/webhooks.go:103-110` (`if !found { if e.Source == "routine" { return a.deliverUpkeep(...) } return "ignored" }`). |
| Where is the requester-only thread write lock enforced? | `internal/chat/slack/replyroute.go:53,118-136` (`standing.requester`) and `internal/chat/router.go` (`RouteRequesterOnly`). |
| Does `interactionPayload` already parse `TriggerID`? | Yes: `internal/chat/slack/interactions.go:102` (`TriggerID string json:"trigger_id"`). |
| Where does `view_submission` currently get dropped? | `internal/chat/slack/interactions.go` (`handleInteraction`) and `internal/chat/slack/socketdoor.go` (`SocketInteractive`), verified by `interactions_test.go:178` and `socketdoor_test.go:53`. |
| What is the existing factory-to-broker ID-only push pattern? | `internal/bridgeapi/routinepaused.go:18-50` (`POST /v1/events/routine-paused` → `webhook.Emitter.RoutinePaused`). |
| Where does `maku-factory` write updated `Project` status? | `internal/factory/project/poller.go` (writes status only when mirror differs). |
| Where does `maku-slack` check `ev.BotID` to avoid echo loops? | `internal/chat/slack/events.go:220` (`if ... ev.BotID != "" { return "ignored" }`). |

## Cross-plan contract

Names frozen here:

- Broker chat routes:
  - `GET /api/chat/comments/{room}/{seq}` → `{room, seq, author, via, text, restricted}`
  - `POST /api/chat/comments` → `{result: "recorded"|"duplicate"|"not_linked"|"not_permitted"|"restricted"|"sealed", seq?}`
  - `GET /api/chat/projects/{id}` → Lock-3 filtered `projectwire.View` (or restricted stub)
  - `GET /api/chat/project-cards?project=<id>` & `PUT /api/chat/project-cards`
- Factory-to-broker system route: `POST /v1/events/project-updated` (`{project, repository, state}`).
- Webhook event: `project.updated` (`{type: "project.updated", project, repo, state}`, ID-only).
- Channel config keys in `internal/chat/slack/config.go`: `feedMode` (`"all"` default, `"quiet"`, `"off"`), `syncTeamComments` (`*bool`, default `true` when `feedMode != "off"`), `projectCards` (`*bool`, default `true` when `feedMode != "off"`).
- Metrics Go names: `slack_modal_submissions_total{action,outcome}`, `slack_feed_threads_total{mode,outcome}`, `slack_project_cards_total{outcome}` (served under `maku_`).

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `internal/store/migrations/<ts>_chat_multiplayer.sql`, `atlas.sum` | create / hash | `chat_comment_dedup`, `chat_project_cards`, additive columns on `chat_threads` |
| `internal/store/chatcomments.go`, `chatcomments_test.go`, `chatprojectcards.go`, `chatprojectcards_test.go`, `chatthreads.go` | create / modify | Store methods for comment dedup, project cards, and `root_message_id`/`project_id` |
| `internal/humanapi/chatcomments.go`, `chatcomments_test.go`, `chatprojects.go`, `chatprojects_test.go`, `chatthreads.go`, `server.go` | create / modify | Broker chat routes for comments, Lock-3 project views, and project-card bindings |
| `internal/humanapi/intentclassify.go`, `mcp.go`, `internal/config/chat.go`, `internal/config/config.go`, `internal/app/broker.go` | modify | Deprecate/disable Tier-1 `intent_classify` with startup warning (no-op, zero model calls) |
| `internal/webhook/webhook.go`, `events.go`, `meaningful.go`, `emitter.go` | modify | `project.updated` ID-only webhook type & `Emitter.ProjectUpdated` |
| `internal/bridgeapi/projectupdated.go`, `projectupdated_test.go`, `server.go`, `internal/factory/rooms/client.go`, `internal/factory/project/poller.go` | create / modify | Factory push notification on meaningful `Project` status change |
| `internal/chat/broker.go`, `router.go`, `types.go`, `threads.go` | modify | Broker client calls for comments/projects/cards; remove `RouteRequesterOnly` & Tier-1 classify routing |
| `internal/chat/slack/config.go`, `flows.go`, `replyroute.go`, `intents.go`, `events.go` | modify | Silent threads unless `@maku`/buttons/modals; retire Tier-1 calls; `feedMode`, `syncTeamComments`, `projectCards` |
| `internal/chat/slack/feed.go`, `feed_test.go`, `webhooks.go` | create / modify | Universal repo channel feed (live-edited root message + thread for all origins, DM stays private) |
| `internal/chat/slack/teamsync.go`, `teamsync_test.go` | create | Bidirectional `Team` ↔ Slack thread sync + one-time ephemeral unlinked nudge (D9, D17) |
| `internal/chat/slack/modals.go`, `modals_test.go`, `adapter.go`, `interactions.go`, `socketdoor.go`, `plancard.go`, `card.go` | create / modify | `views.open` client method, `view_submission` dispatch, native Modals for `Answer`/`Revise plan`/`Queue note`, Socket Mode fail-closed check (D10, D12) |
| `internal/chat/slack/projectcard.go`, `projectcard_test.go` | create | Debounced live-edited Project cards in umbrella channel + `@maku project <id>` (D11) |
| `charts/maku/values.schema.json`, `charts/maku-slack/`, `charts/agent-factory/` | modify | Add `room.team_comment` and `project.updated` to Slack webhook defaults; expose `feedMode`, `syncTeamComments`, `projectCards`; update render tests |
| `website/content/docs/use/interfaces/slack.md`, `reference/slack.md`, `reference/api.md`, `reference/metrics.md` | modify | Document Slack v6 calm threads, universal feed, Team sync, Modals, Project cards, Socket Mode boundary |

## PR Slices

| PR | Branch | Tasks | Ships |
|---|---|---|---|
| 1 | `feat/multiplayer-slack-broker-seam` | 1 to 4 | Postgres migration + broker routes for chat comments, Lock-3 project views, project cards, `project.updated` webhook, and Tier-1 no-op deprecation |
| 2 | `feat/multiplayer-slack-calm-feed-sync` | 5 to 8 | Silent threads (`@maku` only), Tier-1 removal in `maku-slack`, universal repo channel feed (`feedMode`), and bidirectional `Team` ↔ Slack sync with unlinked nudge |
| 3 | `feat/multiplayer-slack-modals-projects` | 9 to 12 | Co-maintainer standing in Slack, native Slack Modals (`Answer`/`Revise plan`/`Queue note`), Socket Mode boundary, live debounced Project cards, charts & reader docs |

---

## PR 1: `feat/multiplayer-slack-broker-seam`

### Task 1: Postgres migration and store methods for `chat_comment_dedup`, `chat_project_cards`, and `chat_threads` extensions

**Files:** `internal/store/migrations/<YYYYMMDDHHMMSS>_chat_multiplayer.sql` (create), `internal/store/migrations/atlas.sum`, `internal/store/chatcomments.go` (create), `internal/store/chatcomments_test.go` (create), `internal/store/chatprojectcards.go` (create), `internal/store/chatprojectcards_test.go` (create), `internal/store/chatthreads.go`

- [ ] Write Atlas migration creating `chat_comment_dedup` and `chat_project_cards` with RLS + `rooms_broker` / `rooms_retention` grants, and adding `root_message_id text NOT NULL DEFAULT ''` and `project_id text NOT NULL DEFAULT ''` to `chat_threads`.
- [ ] Run `atlas migrate hash --dir file://internal/store/migrations` and `atlas migrate validate --dir file://internal/store/migrations`.
- [ ] Write failing testcontainers tests for `RecordChatCommentDedup` (returns `duplicate=true` on repeat), `UpsertChatProjectCard`, `GetChatProjectCard`, `ListChatProjectCards`, and `chat_threads` `RootMessageID` / `ProjectID` persistence.
- [ ] Implement store methods and run `go test -race -count=1 ./internal/store/...`.
- [ ] Commit: `feat(store): add chat comment dedup, project cards and thread root columns`

### Task 2: Broker chat routes for comments, Lock-3 project reads, and project-card bindings

**Files:** `internal/humanapi/chatcomments.go` (create), `internal/humanapi/chatcomments_test.go` (create), `internal/humanapi/chatprojects.go` (create), `internal/humanapi/chatprojects_test.go` (create), `internal/humanapi/chatthreads.go`, `internal/humanapi/server.go`

- [ ] Write failing tests in `chatcomments_test.go` verifying:
  - `GET /api/chat/comments/{room}/{seq}` returns redacted `KindTeamComment` text + author GitHub login; refuses non-`KindTeamComment` events (`404`); enforces Lock 3 (`restricted: true`, no text) when `dataClass != "public"` and `!allowPrivateRepos`.
  - `POST /api/chat/comments` verifies active `chat_links` (`not_linked` if missing/inactive, D17), checks `CanRead` on `room.Spec.Repository` (`not_permitted` if denied, D5), enforces Lock 3 (`restricted` on private repo without opt-in), deduplicates on `(provider, workspace, channel, messageTS)` (`duplicate`), redacts text, extracts `@mentions` into `team_mentions`, and appends `KindTeamComment` (`via: "slack"`, `ExternalID: "slack:<ch>:<ts>"`).
- [ ] Write failing tests in `chatprojects_test.go` verifying:
  - `GET /api/chat/projects/{id}` returns Lock-3 filtered `projectwire.View` for the sponsored chat principal (hiding private-repo member titles when `!allowPrivateRepos`).
  - `GET /api/chat/project-cards` and `PUT /api/chat/project-cards` scope strictly to the caller's `(provider, workspace)`.
- [ ] Implement routes and register them in `internal/humanapi/server.go`.
- [ ] Run `go test -race -count=1 ./internal/humanapi/...` and verify pass.
- [ ] Commit: `feat(humanapi): add broker chat routes for team comments and project cards`

### Task 3: Factory-to-broker `project.updated` ID-only webhook and Tier-1 classifier deprecation

**Files:** `internal/webhook/webhook.go`, `internal/webhook/events.go`, `internal/webhook/meaningful.go`, `internal/webhook/emitter.go`, `internal/bridgeapi/projectupdated.go` (create), `internal/bridgeapi/projectupdated_test.go` (create), `internal/bridgeapi/server.go`, `internal/factory/rooms/client.go`, `internal/factory/project/poller.go`, `internal/factory/project/poller_test.go`, `internal/humanapi/mcp.go`, `internal/app/broker.go`

- [ ] Write failing tests for:
  - `webhook.Types()` includes `"project.updated"` with `Event{Type: "project.updated", Project, Repo, State}` (zero titles/text).
  - `POST /v1/events/project-updated` (`system:*` only) validates `Project` (`^[a-z2-7]{8}$`), `Repository`, and `State` (`open`|`closed`), then enqueues `Emitter.ProjectUpdated`.
  - `project.Poller` calls `NotifyProjectUpdated` only when a Project's visible status actually changed (not on periodic heartbeat `observedAt` rewrites).
  - Broker stops listing `intent_classify` in sponsored MCP tools and logs a one-time deprecation warning if `human.chat.intents` / `human.slackIntents` is set in config (never calling the model gateway).
- [ ] Implement `project.updated` pipeline and Tier-1 deprecation.
- [ ] Run `go test -race -count=1 ./internal/webhook ./internal/bridgeapi ./internal/factory/project ./internal/humanapi`.
- [ ] Commit: `feat(webhook,factory,broker): add ID-only project.updated event and retire Tier-1 intent classifier`

### Task 4: PR 1 gate

- [ ] Run `task check` and confirm exit 0.

---

## PR 2: `feat/multiplayer-slack-calm-feed-sync`

### Task 5: Silent filed threads (`@maku` only) and Tier-1 removal in `maku-slack`

**Files:** `internal/chat/router.go`, `internal/chat/router_test.go`, `internal/chat/slack/flows.go`, `internal/chat/slack/flows_test.go`, `internal/chat/slack/replyroute.go`, `internal/chat/slack/intents.go`, `internal/chat/slack/config.go`

- [ ] Write failing tests in `internal/chat/slack/flows_test.go` asserting:
  - In a filed thread, a human reply **without** `<@botUserID>` NEVER posts `"I only understand these here…"` and NEVER calls `IntentClassify`.
  - In a filed thread, `@maku status`, `@maku queue: <text>`, `@maku stop`, `@maku pr` still answer cleanly via Tier-0 `app_mention`.
  - In an open pre-filing proposal/question thread, author replies still re-plan/answer as before.
  - Legacy `channels.<id>.intents` / `collectReplies` config keys parse with a deprecation log warning and perform no classification.
- [ ] Update `flows.go`, `replyroute.go`, `router.go`, and `config.go` (adding `FeedMode`, `SyncTeamComments`, `ProjectCards` with validation and defaults).
- [ ] Run `go test -race -count=1 ./internal/chat/...` and `./hack/slackdeps.sh`.
- [ ] Commit: `feat(slack): make filed threads silent unless @maku is mentioned and retire Tier-1`

### Task 6: Universal repository channel feed (`feedMode: all | quiet | off`)

**Files:** `internal/chat/slack/feed.go` (create), `internal/chat/slack/feed_test.go` (create), `internal/chat/slack/webhooks.go`, `internal/chat/slack/webhooks_test.go`, `internal/chat/slack/app.go`

- [ ] Write failing tests in `internal/chat/slack/feed_test.go` verifying:
  - A room filed from MCP/Web/CLI/GitHub (not in `chat_threads`) on a repository served by a channel with `feedMode: all` opens **one root message** at `room.task_triaged` showing status, repo#issue, title (inert), `By @login`, optional `Project: <title> (done/total)` badge, `[Open Room]`, and footer *"Replies mirror to Maku Team · mention `@maku` to command"*, and stores `root_message_id` in `chat_threads`.
  - Subsequent events (`room.pr_opened`, `room.waiting_for_human`, `room.ended`, `room.merged`, `room.reverted`) update the root message **in place** (`chat.update`) and post only compact milestone/card entries in the thread.
  - Under `feedMode: quiet`, `room.task_triaged` posts nothing; the root message opens on `room.pr_opened`, `room.waiting_for_human`, or escalated `room.ended`.
  - Under `feedMode: off`, non-Slack rooms remain ignored.
  - A DM-filed task (already in `chat_threads` with `is_dm: true`) never opens a channel feed thread (stays private to the DM).
  - Private repo with `!allowPrivateRepos` posts a restricted stub root message with no title or repo leak.
- [ ] Implement `internal/chat/slack/feed.go`, wire into `webhooks.go`, and count `slack_feed_threads_total{mode,outcome}`.
- [ ] Run `go test -race -count=1 ./internal/chat/...` and `./hack/slackdeps.sh`.
- [ ] Commit: `feat(slack): open live-edited universal feed threads for all task origins`

### Task 7: Bidirectional `Team` ↔ Slack thread sync with unlinked nudge

**Files:** `internal/chat/broker.go`, `internal/chat/slack/teamsync.go` (create), `internal/chat/slack/teamsync_test.go` (create), `internal/chat/slack/flows.go`, `internal/chat/slack/webhooks.go`

- [ ] Write failing tests in `internal/chat/slack/teamsync_test.go` covering:
  - **Outbound (`room.team_comment` webhook)**: fetches `GET /api/chat/comments/{room}/{seq}`, posts `*@alice* (Web): <inert text>` into the bound thread with metadata `maku_team_mirror`; skips DM threads, channels with `syncTeamComments: false`, and restricted private rooms; ignores bot echo (`ev.BotID != ""`).
  - **Inbound (non-`@maku` thread reply)**: posts to `POST /api/chat/comments`; on `recorded` / `duplicate` stays silent in thread; on `not_linked` sends **at most one** ephemeral nudge per `(user, thread)` (D17); on `restricted` stays silent.
- [ ] Implement `teamsync.go` and broker client helpers (`GetComment`, `PostComment`).
- [ ] Run `go test -race -count=1 ./internal/chat/...` and `./hack/slackdeps.sh`.
- [ ] Commit: `feat(slack): sync Team comments bidirectionally with filed Slack threads`

### Task 8: PR 2 gate

- [ ] Run `task check` and confirm exit 0.

---

## PR 3: `feat/multiplayer-slack-modals-projects`

### Task 9: Lift requester-only thread gate and implement native Slack Modals (`views.open` / `view_submission`)

**Files:** `internal/chat/router.go`, `internal/chat/slack/replyroute.go`, `internal/chat/slack/adapter.go`, `internal/chat/slack/modals.go` (create), `internal/chat/slack/modals_test.go` (create), `internal/chat/slack/interactions.go`, `internal/chat/slack/socketdoor.go`, `internal/chat/slack/plancard.go`, `internal/chat/slack/card.go`

- [ ] Write failing tests verifying:
  - A linked co-maintainer (not the task's `author`/`filer`) can invoke `@maku stop`, `@maku retry`, `@maku queue: ...`, `Approve plan`, and modal triggers; broker/factory standing (D2) is the authority and returns a clear ephemeral refusal when lacking write permission.
  - Pressing **Answer**, **Revise plan**, or **Queue note** calls `views.open` with `trigger_id` and bounded `private_metadata` (`{action, room, channel, thread, cardTS}`).
  - Submitting the modal (`type: "view_submission"`, both over Socket Mode `SocketInteractive` and Events API `handleInteraction`) dispatches to `/api/chat/answers`, `/api/chat/plans`, or `/api/chat/steers`, updates the pause card in place on success, posts an ephemeral confirmation, and counts `slack_modal_submissions_total{action,outcome}`.
  - Under `transport: socket`, `forge.push` approval cards render read-only with **Open in Maku ↗** (no decide buttons, D12), and `@maku steer now ...` replies with an ephemeral link to the room page composer.
- [ ] Implement `OpenView` on `slack.Client` (`adapter.go`), `modals.go`, `view_submission` routing in `interactions.go` and `socketdoor.go`, and update pause/root cards.
- [ ] Run `go test -race -count=1 ./internal/chat/...` and `./hack/slackdeps.sh`.
- [ ] Commit: `feat(slack): enable co-maintainer thread acts and native Slack Modals`

### Task 10: Debounced live Project cards in Slack (`project.updated` + `@maku project`)

**Files:** `internal/chat/broker.go`, `internal/chat/slack/projectcard.go` (create), `internal/chat/slack/projectcard_test.go` (create), `internal/chat/slack/webhooks.go`, `internal/chat/slack/flows.go`

- [ ] Write failing tests in `internal/chat/slack/projectcard_test.go` covering:
  - `project.updated` webhook schedules a 5-second debounced refresh per `(channel, project)` (injectable clock, no `time.Sleep`), reads `GET /api/chat/projects/{id}`, posts or edits one card in the channel serving the umbrella repository (`chat_project_cards`), renders progress (`4/6 done`), per-member `@author`, status, PR link, and thread deep link (capped at 15 members with `+N more`), and respects Lock 3 for private repositories.
  - `@maku project <id|owner/name#N>` posts the current Project card in-channel or in DM on demand.
  - Counts `slack_project_cards_total{outcome}`.
- [ ] Implement `projectcard.go` and wire into `webhooks.go` and `flows.go`.
- [ ] Run `go test -race -count=1 ./internal/chat/...` and `./hack/slackdeps.sh`.
- [ ] Commit: `feat(slack): maintain live debounced Project cards in umbrella channels`

### Task 11: Charts, Helm render tests, and Slack reader documentation

**Files:** `charts/maku/templates/broker-config.yaml`, `charts/maku-slack/values.yaml`, `charts/maku-slack/values.schema.json`, `charts/maku-slack/templates/configmap.yaml`, `charts/maku-slack/tests/render.sh`, `charts/agent-factory/templates/`, `charts/agent-factory/tests/render.sh`, `website/content/docs/use/interfaces/slack.md`, `website/content/docs/reference/slack.md`, `website/content/docs/reference/api.md`, `website/content/docs/reference/metrics.md`

- [ ] Add `room.team_comment` and `project.updated` to the umbrella chart's default Slack webhook event list; thread `feedMode`, `syncTeamComments`, and `projectCards` in `charts/maku-slack`.
- [ ] Update `use/interfaces/slack.md`, `reference/slack.md`, `reference/api.md`, and `reference/metrics.md` (reflecting silent threads, `@maku` commands, universal feed, Team sync, Modals, Project cards, Socket Mode boundary, and retired Tier-1).
- [ ] Run `task chart:check && task docs && task names`.
- [ ] Commit: `feat(charts,docs): wire Slack v6 multiplayer config and update Slack documentation`

### Task 12: PR 3 gate

- [ ] Run `task check` and confirm exit 0.
