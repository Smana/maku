# Multiplayer, phase 2: Guide agent bar, isolated Team panel, mentions and CLI comment: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Eliminate every ambiguity in the room message box by splitting it into (1) a clean **Guide agent** bar (1 Send button + contextual 2-mode selector `Now (next step)` / `Next run`, removing `Room`, the disabled `Steer` radio, and the duplicate button) and (2) a dedicated **Team** discussion tab in the right rail (`Runs` | `Team`) strictly isolated from agent `room_read` and briefs, writable by any repository reader (`Watcher+`), supporting `@mentions` into `inbox`, a manual **Use as agent note** promotion button for `Collaborator+`, and `maku comment <room> <text>` from the CLI.

**Architecture:** `internal/envelope` adds `KindTeamComment` (`delivery: "none"`, `Via`, `Mentions`, `ExternalID`) with `ValidateTeamComment`. `internal/mcp/tools.go` (`readRoom`) and all brief builders explicitly filter out `KindTeamComment` so human team chat never reaches any model. `internal/policy/matrix` adds `TeamComment` allowed for `Watcher+`. One Atlas migration adds `team_mentions` (with unread index and RLS) without modifying `events` grants. `Actor.HandleVia` gains `kind: "team_comment"`, extracts `@mentions` against room/repository participants, appends the redacted event, records unread mentions, and emits an ID-only `room.team_comment` webhook (consumed by Phase 3 Slack sync). `inbox`/`needs` folds unread mentions for the caller. In `web/`, `railpane.ts` hosts `Runs | Team` tabs with unread indicator, `team-panel.ts` renders the Team stream + `@mention` autocomplete + **Use as agent note**, and `controls.ts` replaces `mountComposer` with the two-mode *Guide agent* bar. CLI adds `maku comment <room> <text>`.

**Tech Stack:** Go 1.27.4 (stdlib `testing`, `httptest`, testcontainers Postgres for `internal/store`), Atlas SQL migrations, vanilla TypeScript with vitest + jsdom, Hugo reader pages.

**Spec:** [`docs/superpowers/specs/2026-12-19-multiplayer-design.md`](../specs/2026-12-19-multiplayer-design.md), decisions D3, D4, D5, D6, D13 (Mentions), and D15 (`maku comment`). Builds on [phase 1](2026-12-19-multiplayer-phase1-plan.md).

## Global Constraints

- **TDD.** Failing test first, minimal implementation, commit per task. `go test -race -count=1`, stdlib `testing` only.
- **Gate:** `task check` exits 0 before each PR (Docker running). Lint via `task lint`.
- **SPDX first line** on every new `.go` and `.ts` file (`// SPDX-License-Identifier: Apache-2.0`).
- **Strict agent isolation (D4):** `KindTeamComment` must never appear in `room_read`, run briefs, handoffs, or `Prompters` (four-eyes). Dedicated regression tests pin each boundary.
- **Redaction before persistence:** every `team_comment` passes `Redactor.Payload` before `Log.Append`; `team_mentions` stores only validated lowercase GitHub logins (`<= 39` chars), never message text.
- **Append-only `events` (SC-10):** `rooms_broker` grants on `events` stay `SELECT, INSERT` only. Run `atlas migrate hash` + `atlas migrate validate`.
- **Web:** vanilla TypeScript, no `innerHTML`, `web/src/app.css` tokens only, rebuild and commit `internal/humanapi/ui/dist/` (`task ui:check`), pass `web/test/vocabulary.test.ts`.
- **Reader pages** pass `task docs` and `task names`.
- **One branch and one PR per slice.** Conventional Commits in English. **No `Co-Authored-By` trailer and no "Generated with" line.**
- **Never run a command with `HOME=...` or `env -i`.** Ignore `.worktrees/`.

## Verified before planning (read at `89c6c7bc`)

| Question | Answer |
|---|---|
| Where are message kinds declared and validated? | `internal/envelope/payloads.go:19-75` (`KindChat`, `KindTaskAmended`, `ValidateTaskAmended`). |
| Where does an agent read room messages? | `internal/mcp/tools.go:305-327` (`readRoom` filters `e.Type == envelope.Message \|\| e.Type == envelope.Handoff`). |
| Where do run briefs read human messages? | `internal/brief/brief.go` (reads `KindTaskAmended` and consumed queue notes) and `internal/factory/reconciler/team.go:305` (checks `KindProgress`, `KindReviewVerdict`, `KindChat`). |
| Where are composer deliveries rendered? | `web/src/controls.ts:563-805` (`deliveries`, `mountComposer`) and `web/src/chat.ts:220-260` (`bubble`). |
| Where is the right rail mounted? | `web/src/railpane.ts:39-120` (`mountRailPane`), called by `web/src/room.ts:130-150`. |
| Where are inbox need kinds ranked? | `internal/summary/needs.go:15-65` (`NeedQuestion`, `TypeQuestion`, `kindOrder`, `typeOrder`). |
| Where does `maku post` live in the CLI? | `internal/app/maku.go` (`case "post":` calls `Client.Post` over WebSocket act `kind: "message"`). |
| Where are webhook types listed? | `internal/webhook/events.go:17-22` (`types`) and `internal/webhook/meaningful.go:14-31` (`notify`). |

## Cross-plan contract

Names frozen here and consumed by Phases 3 and 4:

- `envelope.KindTeamComment MessageKind = "team_comment"`, `MessagePayload.Via`, `MessagePayload.Mentions`, `MessagePayload.ExternalID`, `MessagePayload.ValidateTeamComment()`.
- `policy.TeamComment = matrix.TeamComment` (`Action = "team_comment"`).
- `webhook.Event{Type: "room.team_comment", Room, Repo, Seq int64}` (ID-only, no text).
- `store.TeamMention{ID, Seq int64, RoomID, TargetLogin, AuthorLogin string, CreatedAt time.Time, ReadAt *time.Time}`.
- HTTP routes: `POST /api/rooms/{id}/mentions/read`, `GET /api/rooms/{id}/participants` (lightweight list of known GitHub logins for `@mention` autocomplete).
- `summary.NeedMention = "mention"` (folded into `inbox` / `needs/v1`).
- Metrics Go names: `rooms_team_comments_total{via,outcome}`, `rooms_mentions_total{via,outcome}`.

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `internal/envelope/payloads.go`, `payloads_test.go` | modify | `KindTeamComment`, `Via`, `Mentions`, `ExternalID`, `ValidateTeamComment`, `ExtractMentions` |
| `internal/policy/matrix/matrix.go`, `matrix_test.go`, `internal/policy/policy.go` | modify | `TeamComment` action (`Watcher+`) |
| `internal/mcp/tools.go`, `tools_test.go` | modify | Exclude `KindTeamComment` in `readRoom` |
| `internal/brief/brief_test.go`, `internal/factory/reconciler/team_test.go` | modify | Regression tests pinning `KindTeamComment` exclusion from briefs & team folds |
| `internal/store/migrations/<ts>_team_mentions.sql`, `atlas.sum` | create / hash | `team_mentions` table, unread index, RLS, broker + retention grants |
| `internal/store/mentions.go`, `mentions_test.go` | create | `RecordMentions`, `UnreadMentions`, `MarkMentionsRead`, `LatestTeamComments` |
| `internal/webhook/webhook.go`, `events.go`, `meaningful.go`, `events_test.go` | modify | Add `Seq` field and `room.team_comment` ID-only webhook type |
| `internal/humanapi/acts.go`, `acts_test.go` | modify | `team_comment` act handler: redact, append, record mentions, count metrics |
| `internal/humanapi/mentions.go`, `mentions_test.go`, `needs.go`, `inbox.go`, `server.go` | create / modify | `POST /api/rooms/{id}/mentions/read`, `GET /api/rooms/{id}/participants`, merge unread mentions into `needsScan` / `inbox` |
| `internal/summary/needs.go`, `needs_test.go` | modify | `NeedMention` kind & ranking |
| `internal/metrics/metrics.go` | modify | `rooms_team_comments_total`, `rooms_mentions_total` |
| `web/src/team-panel.ts`, `web/test/team-panel.test.ts` | create | Dedicated `Team` panel, `@mention` autocomplete, **Use as agent note** button |
| `web/src/railpane.ts`, `room.ts`, `chat.ts`, `controls.ts`, `app.css` + tests | modify | Tabbed `Runs \| Team` rail with unread dot; filter `team_comment` out of agent transcript; 2-mode **Guide agent** bar |
| `internal/humanapi/ui/dist/` | rebuild | Committed UI bundle |
| `internal/maku/client.go`, `internal/app/maku.go`, `maku_test.go` | modify | `maku comment <room> <text>` CLI command |
| `website/content/docs/use/workflow/following-and-steering.md`, `use/interfaces/web-ui.md`, `use/interfaces/cli.md`, `reference/api.md`, `reference/web-ui-settings.md` | modify | Document Guide agent, Team panel, `@mentions`, `maku comment` |

## PR Slices

| PR | Branch | Tasks | Ships |
|---|---|---|---|
| 1 | `feat/multiplayer-team-comment-core` | 1 to 4 | `KindTeamComment`, `policy.TeamComment`, strict `readRoom`/brief exclusion, `room.team_comment` ID-only webhook |
| 2 | `feat/multiplayer-mentions-act` | 5 to 7 | `team_mentions` migration/store, `team_comment` WS act, unread mentions in `needs`/`inbox`, `maku comment` CLI |
| 3 | `feat/multiplayer-room-ux` | 8 to 11 | Web UI **Guide agent** 2-mode bar + **Team** rail tab + **Use as agent note** + `@mention` picker + reader docs |

---

## PR 1: `feat/multiplayer-team-comment-core`

### Task 1: Add `KindTeamComment` and mention parser to `internal/envelope`

**Files:** `internal/envelope/payloads.go`, `internal/envelope/payloads_test.go`

- [ ] Write failing table-driven tests in `internal/envelope/payloads_test.go`:
  - `ValidateTeamComment` accepts non-empty UTF-8 text ≤ `MaxHumanMessage` with `DeliveryNone`, optional `Via` in `{"web","slack","cli",""}`, and ≤ 10 valid GitHub logins in `Mentions`.
  - Refuses `DeliveryQueued`, `DeliverySteering`, empty/whitespace text, oversized text, invalid mention logins, or > 10 mentions.
  - `ExtractMentions(text)` extracts deduplicated lowercase GitHub logins from `@alice` tokens while ignoring emails (`foo@bar.com`) and code blocks.
- [ ] Run `go test -race -count=1 ./internal/envelope/...` and confirm failure.
- [ ] Implement `KindTeamComment`, additive `MessagePayload` fields (`Via`, `Mentions`, `ExternalID`), `ValidateTeamComment`, and `ExtractMentions`.
- [ ] Run `go test -race -count=1 ./internal/envelope/...` and verify pass.
- [ ] Commit: `feat(envelope): add team_comment message kind and mention extraction`

### Task 2: Add `policy.TeamComment` (`Watcher+`) and pin strict agent isolation

**Files:** `internal/policy/matrix/matrix.go`, `internal/policy/matrix/matrix_test.go`, `internal/policy/policy.go`, `internal/mcp/tools.go`, `internal/mcp/tools_test.go`, `internal/brief/brief_test.go`, `internal/factory/reconciler/team_test.go`

- [ ] Write failing policy table test in `internal/policy/matrix/matrix_test.go`: `TeamComment` allowed for `ActorHuman` with `Role >= Watcher || Driver` regardless of `WebUI`; refused for `Sponsored` and `ActorAgent`.
- [ ] Write failing test `TestReadRoomExcludesTeamComments` in `internal/mcp/tools_test.go`: append a `KindChat`, a `KindTeamComment`, and a `Handoff`, then call `room_read` and assert the `KindTeamComment` is never returned while `lastSeq` advances past it.
- [ ] Add regression tests in `internal/brief/brief_test.go` and `internal/factory/reconciler/team_test.go` confirming `KindTeamComment` never appears in generated run briefs or agent-team summaries.
- [ ] Implement `TeamComment` in `matrix.go` / `policy.go` and filter `KindTeamComment` inside `readRoom` (`internal/mcp/tools.go`).
- [ ] Run `go test -race -count=1 ./internal/policy/... ./internal/mcp/... ./internal/brief/... ./internal/factory/reconciler/...` and verify pass.
- [ ] Commit: `feat(policy,mcp): allow Watcher team comments and exclude them from agent reads`

### Task 3: Add ID-only `room.team_comment` webhook event

**Files:** `internal/webhook/webhook.go`, `internal/webhook/events.go`, `internal/webhook/meaningful.go`, `internal/webhook/events_test.go`

- [ ] Write failing tests in `internal/webhook/events_test.go`:
  - `room.team_comment` is in `webhook.Types()` and `webhook.Meaningful("room.team_comment")` is `true`.
  - Mapping a `KindTeamComment` room event emits `Event{Type: "room.team_comment", Room: id, Repo: repo, Seq: ev.Seq}` with zero payload text, skipping comments whose `ExternalID` starts with `"slack:"`? No — emit for all `team_comment` except let subscribers dedup or carry `Via`? Wait: keep `Event` closed-enum only (`Via` in `{"web","cli","slack"}` or emit only when `Via != "slack"` so `maku-slack` never receives webhooks for its own inbound Slack comments!). Document and test: `room.team_comment` is emitted only when `Via != "slack"` (or carries closed `Source: via`), carrying `{Type, Room, Repo, Seq}` and zero text.
- [ ] Implement `Seq int64` on `webhook.Event`, add `"room.team_comment"` to `types` and `notify`, and emit it in `events.go` when `e.Type == envelope.Message && p.Kind == envelope.KindTeamComment`.
- [ ] Run `go test -race -count=1 ./internal/webhook/...` and verify pass.
- [ ] Commit: `feat(webhook): emit ID-only room.team_comment events`

### Task 4: PR 1 gate

- [ ] Run `task check` and confirm exit 0.

---

## PR 2: `feat/multiplayer-mentions-act`

### Task 5: Postgres migration and store methods for `team_mentions`

**Files:** `internal/store/migrations/<YYYYMMDDHHMMSS>_team_mentions.sql` (create), `internal/store/migrations/atlas.sum`, `internal/store/mentions.go` (create), `internal/store/mentions_test.go` (create)

- [ ] Create Atlas migration for `team_mentions` (`mention_id`, `room_id`, `seq`, `target_login`, `author_login`, `created_at`, `read_at`), partial index on `(target_login, created_at DESC) WHERE read_at IS NULL`, RLS, `rooms_broker` (`SELECT, INSERT, UPDATE`) and `rooms_retention` (`DELETE`) grants.
- [ ] Run `atlas migrate hash --dir file://internal/store/migrations` and `atlas migrate validate --dir file://internal/store/migrations`.
- [ ] Write failing testcontainers tests in `internal/store/mentions_test.go` covering `RecordMentions` (idempotent on conflict), `UnreadMentions(ctx, login, roomFilter)`, `MarkMentionsRead(ctx, roomID, login, now)`, and `LatestTeamComments(ctx, roomID, limit)` (reads only `KindTeamComment` events from `events` via JSON kind filter).
- [ ] Implement `internal/store/mentions.go`.
- [ ] Run `go test -race -count=1 ./internal/store/...` and verify pass.
- [ ] Commit: `feat(store): add team_mentions table and latest team comment query`

### Task 6: `team_comment` act, mention read route, inbox integration, and `maku comment` CLI

**Files:** `internal/summary/needs.go`, `internal/summary/needs_test.go`, `internal/humanapi/acts.go`, `internal/humanapi/acts_test.go`, `internal/humanapi/mentions.go` (create), `internal/humanapi/mentions_test.go` (create), `internal/humanapi/needs.go`, `internal/humanapi/server.go`, `internal/metrics/metrics.go`, `internal/app/broker.go`, `internal/maku/client.go`, `internal/app/maku.go`, `internal/app/maku_test.go`

- [ ] Write failing tests covering:
  - `Actor.HandleVia` with `kind: "team_comment"`: allowed for `Watcher+`, refused on sealed room, redacts text, extracts `@mentions` (ignoring self-mention), records `team_mentions`, increments `rooms_team_comments_total{via,outcome}` and `rooms_mentions_total{via,outcome}`.
  - `POST /api/rooms/{id}/mentions/read` marks caller's unread mentions in `{id}` as read (gates on `CanRead`).
  - `GET /api/rooms/{id}/participants` returns deduplicated known GitHub logins for `{id}` (task author, PR author/reviewers, room `github:` approvers, past commenters) for `@mention` autocomplete.
  - `needsScan` includes caller's unread `team_mentions` as `summary.Need{Kind: summary.NeedMention, ...}` (still gated on `CanRead`, dropped on sealed rooms).
  - CLI `maku comment <room> "<text>"` sends `kind: "team_comment"` (`via: "cli"`) and prints confirmation.
- [ ] Implement `team_comment` act, `internal/humanapi/mentions.go`, `summary.NeedMention`, metrics, broker wiring, and `maku comment` CLI subcommand.
- [ ] Run `go test -race -count=1 ./internal/summary ./internal/humanapi ./internal/maku ./internal/app` and verify pass.
- [ ] Commit: `feat(humanapi,maku): add team_comment act, mention inbox items and maku comment`

### Task 7: PR 2 gate

- [ ] Run `task check` and confirm exit 0.

---

## PR 3: `feat/multiplayer-room-ux`

### Task 8: Replace overloaded room composer with two-mode **Guide agent** bar

**Files:** `web/src/controls.ts`, `web/src/room.ts`, `web/src/app.css`, `web/test/controls.test.ts`

- [ ] Write failing vitest tests in `web/test/controls.test.ts` asserting:
  - No `Room` delivery radio exists in the Guide agent composer; placeholder reads `"Guide the agent…"` (when running) or `"Add instruction for next run…"` (when idle).
  - While a run is live under `system:factory`, only **one** `Send` button renders with a 2-option segmented toggle: **`Now (next step)`** (default, sends `{kind: "steer_now"}`) and **`Next run`** (sends `{kind: "message", delivery: "queued"}`). No disabled `Steer` radio and no second `Steer now` button.
  - While the viewer holds the driver token and a run is live, **`Now (next step)`** sends `{kind: "message", delivery: "steering"}`.
  - While another human holds the driver token, **`Now (next step)`** is replaced by an inline cue naming the holder and sends `{kind: "steer_now"}` (which queues for them per D4 of steer-from-anywhere).
  - When no run is live, only **`Next run`** is active.
  - Four-eyes notice renders only on the Guide agent bar; the entire Guide agent bar is hidden for `Watcher` and on sealed rooms.
  - `prefillGuide(text)` populates and focuses the textarea (used by both MCP `?steer=` drafts and Team's **Use as agent note**).
- [ ] Implement the simplified `mountGuideComposer` in `web/src/controls.ts` and update `web/src/room.ts` and `web/src/app.css`.
- [ ] Run `npm --prefix web test` and verify pass.
- [ ] Commit: `feat(web): replace room composer with two-mode Guide agent bar`

### Task 9: Build dedicated **Team** panel tab in right rail (`Runs` | `Team`)

**Files:** `web/src/team-panel.ts` (create), `web/test/team-panel.test.ts` (create), `web/src/railpane.ts`, `web/src/chat.ts`, `web/src/room.ts`, `web/src/app.css`, `web/test/chat.test.ts`

- [ ] Write failing vitest tests in `web/test/team-panel.test.ts` and `web/test/chat.test.ts`:
  - `chat.ts` skips `payload.kind === "team_comment"` in the main agent transcript.
  - `railpane.ts` renders two tabs (`Runs` | `Team (N)`), shows an unread dot on `Team` when a live `team_comment` arrives while `Runs` is active, and calls `POST /api/rooms/{id}/mentions/read` when opening `Team`.
  - `team-panel.ts` renders each `team_comment` with author (`@login` / `you`), optional `via Slack` / `via CLI` chip, untrusted-safe markdown body (`textContent` / T10), and timestamp.
  - Team composer is visible to `Watcher+` (D5) when room is open, sends `{kind: "team_comment", text}`, and offers `@` autocomplete from `GET /api/rooms/{id}/participants`.
  - **Use as agent note** button appears on team comments only for `Collaborator+` when room is open, calling `onPromote(plainText)` to pre-fill and focus the Guide agent bar without auto-sending.
- [ ] Implement `web/src/team-panel.ts`, update `railpane.ts`, `chat.ts`, `room.ts`, and `app.css`.
- [ ] Rebuild bundle (`task ui:build`) and run `task ui:test && task ui:check`.
- [ ] Commit: `feat(web): add isolated Team discussion tab in room rail with mentions and note promotion`

### Task 10: Update reader documentation for Guide agent, Team panel, and `maku comment`

**Files:** `website/content/docs/use/workflow/following-and-steering.md`, `website/content/docs/use/interfaces/web-ui.md`, `website/content/docs/use/interfaces/cli.md`, `website/content/docs/reference/web-ui-settings.md`, `website/content/docs/reference/api.md`, `website/content/docs/reference/metrics.md`

- [ ] Update the room page diagram/sections in `following-and-steering.md`, `web-ui.md`, and `web-ui-settings.md` to explain the two surfaces (**Guide agent** vs **Team**), reader commenting, `@mentions`, and **Use as agent note**.
- [ ] Document `maku comment` in `cli.md`, `team_comment` & `/api/rooms/{id}/mentions/read` in `api.md`, and the two new metrics in `metrics.md`.
- [ ] Run `task docs && task names`.
- [ ] Commit: `docs: document Guide agent bar, Team panel, mentions and maku comment`

### Task 11: PR 3 gate

- [ ] Run `task check` and confirm exit 0.
