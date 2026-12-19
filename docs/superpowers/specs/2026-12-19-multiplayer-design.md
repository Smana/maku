# Multiplayer collaboration across rooms, projects, Slack, and coding agents: design

**Status:** decided with the owner (grilling session, 2026-12-19); not built.
**Scope:** `internal/policy`, `internal/policy/matrix`, `internal/envelope`, `internal/store` (+ Atlas migrations), `internal/fanout`, `internal/wire`, `internal/webhook`, `internal/bridgeapi`, `internal/mcp`, `internal/brief`, `internal/summary`, `internal/projectwire`, `internal/projectview`, `internal/roomview`, `internal/mcpwire`, `internal/humanapi`, `internal/chat`, `internal/chat/slack`, `internal/app`, `internal/app/slackapp`, `internal/config`, `internal/metrics`, `internal/factory/project`, `internal/factory/rooms`, `internal/maku`, `internal/maku/skill/maku-handoff`, `web/`, `hack/e2e-stub`, `charts/maku`, `charts/maku-slack`, `charts/agent-factory`, and the reader pages under `website/content/docs/`.
**Not here:** everything listed under [Left out](#left-out).

**Sources:** codebase fact-finding at `89c6c7bc` (v0.64.1+, including Projects Phases 0–3, web `steer_now`, MCP steer drafts, and speak-human blocks), `hack/oidc-probe` results in `website/content/docs/install/identity.md`, and the 17-decision grilling session on 2026-12-19.

## Goal

**A small team works together on any Maku room or project with zero manual invitation ceremony, zero confusion between guiding an agent and talking to teammates, a calm Slack surface that works over Socket Mode on local k3d, and project-aware multiplayer tracking from coding agents and the CLI.**

Every existing Maku security boundary stays intact: fail-closed GitHub access, P18 human-in-the-browser for high-risk acts, redaction before persistence, append-only `events`, Lock 3 on private repositories, and zero-Kubernetes / broker-only-secret chat adapters.

## Evidence

What Maku has today, verified at `89c6c7bc`:

| Fact | Where |
|---|---|
| Factory rooms set `owner: system:factory`, `driver: system:factory`, and `members: [github:<login> (watcher, approver: true)]` | `internal/factory/reconciler/reconciler.go:1592-1616`, `internal/factory/rooms/rooms.go:40-65` |
| `policy.Groups.Resolve` grants `agents-member` only `Watcher` and explicitly ignores `github:` entries; only `slackDecide` calls `policy.GitHubApprovers` | `internal/policy/policy.go:100-129`, `internal/humanapi/slackdecide.go:336` |
| Non-admin teammates (even a task's author or repository maintainer) are stuck `View only` on factory rooms in the web UI: composer hidden, `Stop`/`Answer`/`Retry`/`Plan`/`Approve` refused (`policy.Chat`), approvals undecidable (`Approver: false`) | `internal/humanapi/acts.go:238-243`, `web/src/controls.ts:764` |
| Slack `POST /api/chat/steers` calls `chatLoopStanding` with empty `policy.Groups{}` and requires `policy.Queue` (`Collaborator`): fails `not_permitted` for 100% of humans on factory rooms | `internal/humanapi/chatloop.go:219,286-290` |
| `invite` requires `Owner` (only `agents-admin` on factory rooms) and raw OIDC principal strings `^human:[A-Za-z0-9@._-]{1,255}$`; `Room.spec.members` caps at 20 | `internal/humanapi/acts.go:210,966-995`, `web/src/controls.ts:511` |
| The room composer shows placeholder `"Message the room…"`, radios `Room` (default) / `Queue` / `Steer` (disabled under `system:factory`) alongside a second `Steer now` button and a four-eyes warning even when `Room` is selected | `web/src/controls.ts:655-770` |
| Human `Room` messages (`delivery: "none"`) are still returned to agents by `room_read`, buried in agent tool calls, and trigger no human notification | `internal/mcp/tools.go:305-320`, `web/src/render.ts:103` |
| `maku-slack` drops webhooks for any non-routine room not filed from Slack (`return "ignored"`) | `internal/chat/slack/webhooks.go:103-110` |
| `maku-slack` intercepts every message in a filed thread without `@maku` and replies `"I only understand these here…"`, preventing free human discussion | `internal/chat/slack/flows.go:195-238`, `internal/chat/slack/replyroute.go` |
| Slack thread write acts (`stop`, `retry`, `steer`, `amend`, `plan`, `answer`) are locked to `author`/`filer` alone; co-maintainers are refused | `internal/chat/slack/replyroute.go:118-136` |
| `interactionPayload` already captures `TriggerID`, while `view_submission` is ignored | `internal/chat/slack/interactions.go:102`, `internal/chat/slack/interactions_test.go:178` |
| Projects (`v0.62.0`) have Web UI `/projects` and CLI `maku projects`, but no Slack presence and no MCP `project` tool; `wait` without a task watches `mine: true` only | `internal/humanapi/projects.go`, `internal/humanapi/mcp.go:180-220`, `internal/humanapi/mcpwait.go:154-166` |
| `Room.Status.Task` already projects `IssueAuthor`, `LabelledBy`, `PRAuthor`, and `PRReviewers`, yet room/project rows do not display who started a task | `api/v1alpha1/room_types.go:137-153`, `internal/projectwire/wire.go:53-65` |
| `wire.FrameTransient` exists for non-durable WebSocket frames; `bridgeapi/routinepaused.go` establishes the factory-to-broker ID-only push webhook seam | `internal/wire/browser.go:20`, `internal/bridgeapi/routinepaused.go:18-50` |
| `hack/oidc-probe` proved Dex v2.41/v2.43 refuses `client_credentials` (disqualifying it for `maku-slack`); ZITADEL and `hack/e2e-stub` cover all four Maku OAuth clients | `website/content/docs/install/identity.md:260-275`, `hack/e2e-stub/` |

## Decisions

Recorded verbatim from the 2026-12-19 grilling session:

1. **D1 — Local k3d identity and Slack transport.** Keep **ZITADEL** + **Slack Socket Mode** (`transport: socket`, zero public ingress) for a real small team on local k3d, and reuse `hack/e2e-stub` for automated multi-persona tests. No second production IdP is introduced.
2. **D2 — Unified GitHub standing on factory rooms.** Derive base room standing automatically from GitHub across every surface (Web UI, CLI, MCP, Slack): `CanRead` → `Watcher`, `CanWrite` → `Collaborator`, `CanWrite` + repository maintainer (or room `github:` approver) → `Approver`. Eliminates manual `human:<sub>` invitations and fixes both the non-admin `Watcher` lockout and `chatLoopStanding`.
3. **D3 — Two distinct surfaces in the Room Web UI.** Replace the overloaded room composer with (1) a **Guide agent** bar below the transcript (agent guidance only) and (2) a dedicated **Team** panel in the right rail (`Runs` | `Team` tabs; same drawer on mobile), isolated from agents and syncable with Slack.
4. **D4 — Strict isolation of `team_comment` + explicit promotion.** Team messages are stored as a new message kind `team_comment` (`delivery: "none"`) that `room_read` and all agent brief builders strictly exclude. A `Collaborator+` may click **Use as agent note** on a team comment to pre-fill the *Guide agent* bar (editable before sending).
5. **D5 — Repository readers may comment in Team.** Any authenticated human who passes the room read gate (`CanRead` / `Watcher+`) may post `team_comment` messages in the Team panel, matching GitHub issue/PR comments without granting any agent-control capability.
6. **D6 — Simplified *Guide agent* bar.** One **Send** button plus a contextual two-mode selector: **Now (next step)** (default while a run is live, unifying `steer` and `steer_now` without touching the driver token) and **Next run** (`queued`). Remove `Room`, the disabled `Steer` radio, and the duplicate button. Four-eyes copy appears only on *Guide agent*; `Session › Driver` stays tucked away for exceptional acts (`Interrupt`, `Take over`, `Start manual run`).
7. **D7 — Silent Slack threads + retire Tier-1 LLM classifier.** Inside a filed task thread, `maku-slack` ignores free text by default and responds **only** to explicit `@maku` mentions or interactive buttons/modals. Disable and remove the Tier-1 LLM intent classifier (`intent_classify`, `shadow`, `collectReplies`) to eliminate thread spam, cost, latency, and unused surface area.
8. **D8 — Universal Slack repo feed for all task origins.** A configured repository channel automatically creates one live-edited root message + thread per task regardless of origin (MCP, Web UI, CLI, GitHub label, Slack). Default channel `feedMode: all` (opens at `room.task_triaged`), with per-channel `feedMode: quiet` (opens only on PR opened, human wait, or failure). Tasks started in a Slack DM stay private to the DM (plus optional `dmFeedChannel`).
9. **D9 — Bidirectional Team ↔ Slack thread sync.** On by default per repository channel (`syncTeamComments: true`, opt-out per channel), gated by Lock 3 on private repositories (`allowPrivateRepos: false` keeps private-repo Team comments local to the Web UI). Web UI `team_comment` posts into the thread via an ID-only `room.team_comment` webhook; non-`@maku` human thread replies post to `POST /api/chat/comments` and fan out live into the Team panel. The root message states clearly that replies sync to Maku and `@maku` invokes the bot.
10. **D10 — Co-maintainers and native Slack Modals.** Lift the `author`/`filer`-only thread write lock: any linked Slack user whose GitHub standing permits the act (D2) may stop, retry, answer, decide a plan, or queue a note in the thread. Use native Slack Modals (`views.open` / `view_submission`) for **Answer**, **Revise plan**, and **Queue note**, eliminating multi-message confirm-card clutter (keep confirm cards for cost/destructive acts: Stop, Retry, File task).
11. **D11 — Projects in Slack.** Each task root message shows a Project badge (`Project: <title> (4/6)`) when visible, and the umbrella repository's channel holds one live-edited **Project card** (pinnable, plus `@maku project <id>` on demand) fed by an ID-only `project.updated` webhook, listing progress, per-member author (`@login`), status, needs, and deep links to `/projects/<id>` and task threads.
12. **D12 — Socket Mode security boundary.** Under `transport: socket` (local k3d default), high-risk approvals (`forge.push`, `shell.high`, etc.) and live mid-run `Steer now` remain strictly in the OIDC Web UI (Slack renders a read-only card with a one-click **Open in Maku** link; zero unsigned decision buttons, zero `chat_unsigned_deputy` warning).
13. **D13 — Three-circle Follow, `@mentions`, and live presence.** Three involvement tiers: (1) automatic participant (author/filer, commenter/steerer, PR reviewer, driver), (2) explicit one-click **Follow** on a Room or Project stored in Postgres `room_subscriptions`, (3) passive team reader. `@mentions` in `Team` create a lightweight `inbox` item and ping the linked user on Slack. Live WebSocket presence (`Watching now: @alice, @bob`) broadcasts ephemerally over `fanout` with no database writes.
14. **D14 — Coding agent (MCP) and CLI multiplayer tracking.** Add exactly **one** new MCP tool, **`project`** (no args: open project list; with selector: consolidated view including authors, room-less GitHub sub-issues, progress, needs, and cost). Extend `wait` with `project` (wakes on `needs_you`, `pr_opened`, `ended`, or `mentioned`), extend `inbox` with `scope: "mine" | "team"` (including `@mentions`), and surface `By @login` plus the latest 3 `Team` comments (under `untrusted: true`) in `task` and `rooms_list`. Mirror in CLI: `maku project`, `maku watch --project`, `maku follow` / `unfollow`, `maku needs --team`.
15. **D15 — No MCP writes to Team.** Humans write `Team` comments from Web UI, Slack, and CLI (`maku comment <room> <text>`). The coding agent MCP server stays read-only on `Team` (visible in `task`), preventing a local LLM from speaking as the developer in team chat or Slack.
16. **D16 — Uniform standing on ad-hoc rooms + `@github-login` Invite.** Apply the same GitHub standing rule (D2) to ad-hoc rooms ("Investigate with an agent") and simplify `invite` to accept `@github-login` (resolved server-side to `human:<sub>`) as an occasional per-room override rather than raw `human:<uuid>`.
17. **D17 — Unlinked Slack users in synced threads.** Slack → Team sync requires an active `/link/slack` binding and `CanRead` on the repository. An unlinked user who replies in a synced thread receives one discrete ephemeral nudge (`"Link your account with @maku link so your replies mirror into Maku"`) per thread (bounded LRU) and nothing unauthenticated is written to Postgres.

## Design

### Architecture overview

```mermaid
flowchart LR
  subgraph Surfaces["Human Surfaces"]
    Web["Web UI<br/>(Guide agent + Team tab + Projects + Presence)"]
    Slack["maku-slack (Socket Mode)<br/>(Universal repo feed + Team sync + Modals + Project card)"]
    CLI["maku CLI / Coding Agent MCP<br/>(project, wait, inbox, maku comment)"]
  end

  subgraph Broker["maku-broker"]
    Auth["ZITADEL OIDC / e2e-stub<br/>+ GitHub link"]
    Standing["Unified GitHub Standing<br/>(CanRead / CanWrite / Maintainer)"]
    Acts["Human & Chat APIs<br/>(team_comment, subscriptions, comments)"]
    Fanout["fanout.Hub<br/>(events + ephemeral presence)"]
    Store[("Postgres<br/>events [append-only] +<br/>room_subscriptions + mentions")]
    WH["Webhook Emitter<br/>(ID-only: room.team_comment, project.updated)"]
  end

  subgraph Factory["maku-factory"]
    Proj["Project Poller"]
    Runs["Agent Runs<br/>(room_read EXCLUDES team_comment)"]
  end

  Web & CLI --> Auth --> Standing --> Acts
  Slack <-->|"Socket Mode WSS / cluster HTTP"| Acts
  Acts --> Store --> Fanout --> Web
  Store --> WH --> Slack
  Proj -->|"POST /v1/events/project-updated (ID-only)"| WH
  Store -.->|"room_read & briefs filter out team_comment"| Runs
```

### 1. Unified GitHub standing and membership (D2, D5, D16)

#### Policy matrix (`internal/policy/matrix/matrix.go`)

Add one action:

```go
TeamComment Action = "team_comment" // human-only discussion, never delivered to agents (D4, D5)
```

Standing rules for `ActorHuman`:
- `TeamComment`: allowed when `s.Role >= Watcher || s.Driver` (not `uiOnly`; `maku comment` and verified Slack routes call it, while MCP exposes no tool for it per D15).
- `Chat` (legacy room message), `Queue`, `RemoveQueued`, `SteerNow`, `DriverRequest`: unchanged (`Collaborator+`).
- `Decide`: `s.Approver || s.Role == Owner` (still `uiOnly` for Web UI, or signed `POST /api/chat/decisions` under Events API; disabled under Socket Mode per D12).

#### Standing resolution (`internal/policy/policy.go` + `internal/humanapi/`)

Introduce `GitHubStanding` input to `Groups.ResolveWithGitHub(room, p, driver, webUI, gh)` (or enrich `Resolve` with an optional `GitHubStanding{Login string, CanRead, CanWrite, IsMaintainer bool}`):

| Input | Resulting `Role` (minimum) | Resulting `Approver` |
|---|---|---|
| `agents-member` + `CanRead` | `Watcher` | `false` |
| `CanWrite` (on factory or ad-hoc room with `spec.repository != ""`) | `Collaborator` | `true` if `IsMaintainer` or `Login` in `GitHubApprovers(room)` |
| `room.Spec.Owner == p.ID` or explicit `Room.spec.members` entry | `max(role, entry.Role)` | `approver \|\| entry.Approver` |
| `agents-admin` | `Owner` | `true` |

**Every door uses this one resolver:**
- Web UI WebSocket snapshot (`Server.you` in `internal/humanapi/rooms.go`) and `Actor.HandleVia` (`internal/humanapi/acts.go`) pass the cached `s.standing(ctx, room, p)` (extended with `IsMaintainer`, read from `GitHubApprovers(room)` and factory catalogue cache).
- `chatLoopStanding` (`internal/humanapi/chatloop.go`) and `decideAs` (`internal/humanapi/slackdecide.go`) resolve with the exact same `GitHubStanding` helper — eliminating the `not_permitted` failure on factory rooms and unifying Web UI and Slack standing.
- **Maintainer source of truth**: a user is `IsMaintainer` if their linked GitHub login matches either `policy.GitHubApprovers(room)` (written by `maku-factory` from `repo.Maintainers` + task sponsor at room creation) or live `CanWrite` when the repository allows `access.start: write` (checked via the broker's existing `repoaccess.Checker` + catalogue cache). Protected-path digest-bound pushes still enforce `s.Writes` (HR28).
- **Ad-hoc rooms and `@github-login` Invite (D16)**: `createRoom` still sets `Owner: p.ID, Driver: p.ID`. Any teammate with `CanWrite` on `room.Spec.Repository` automatically gets `Collaborator`. `invite` accepts either `human:<sub>` (backward compatible) or `@<github-login>` (resolved via a new reverse lookup `store.SubByGitHubID` + `ghidentity` / `github_links` table, returning `not_linked` if that GitHub user has never linked in Maku).

### 2. Data model: `team_comment`, `room_subscriptions`, `mentions` (D4, D13)

#### Envelope (`internal/envelope/payloads.go`)

Add one message kind:

```go
// KindTeamComment is a human-only team discussion message (D4): redacted, stored in the room log,
// mirrored to Slack when enabled, and strictly excluded from agent room_read and run briefs.
KindTeamComment MessageKind = "team_comment"
```

Additive fields on `MessagePayload` (backward-compatible JSON):
- `Via string` (`"web"`, `"slack"`, `"cli"` — already convention in steer/amend).
- `Mentions []string` (optional resolved GitHub logins, max 10, validated against `githubLoginRE`).
- `ExternalID string` (optional provider dedup key, e.g. `"slack:C0123:173456.000100"`, used to prevent echo/duplicate Slack sync).
- `ValidateTeamComment()`: requires `Kind == KindTeamComment`, `Delivery == DeliveryNone`, non-empty `Text` ≤ `MaxHumanMessage` (16 KiB), ≤ 10 valid mentions.

**Agent isolation enforcement (D4):**
1. `internal/mcp/tools.go` (`readRoom`): skip any event where `e.Type == envelope.Message` and `MessagePayload.Kind == envelope.KindTeamComment`. Pin with unit test `TestReadRoomExcludesTeamComments`.
2. `internal/brief/` & `internal/factory/reconciler/` (`BriefSources`, `team.go`, `watch.go`): `KindTeamComment` is never included in briefs, handoffs, or prompter lists (`Prompters` only reads steering/queued/run_requested — `team_comment` never triggers four-eyes).

#### Postgres migration (`internal/store/migrations/`)

One new Atlas migration (no change to `events` grants or RLS; `rooms_broker` stays `SELECT, INSERT` on `events` — SC-10 intact):

```sql
CREATE TABLE room_subscriptions (
  principal   text        NOT NULL CHECK (length(principal) BETWEEN 1 AND 261),
  target_kind text        NOT NULL CHECK (target_kind IN ('room', 'project')),
  target_id   text        NOT NULL CHECK (target_id ~ '^[a-z2-7]{8}$'),
  mode        text        NOT NULL CHECK (mode IN ('follow', 'mute')),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (principal, target_kind, target_id)
);
CREATE INDEX room_subscriptions_target ON room_subscriptions (target_kind, target_id);

CREATE TABLE team_mentions (
  mention_id   bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  room_id      text        NOT NULL CHECK (room_id ~ '^[a-z2-7]{8}$'),
  seq          bigint      NOT NULL CHECK (seq > 0),
  target_login text        NOT NULL CHECK (target_login = lower(target_login) AND length(target_login) BETWEEN 1 AND 39),
  author_login text        NOT NULL DEFAULT '' CHECK (length(author_login) <= 39),
  created_at   timestamptz NOT NULL DEFAULT now(),
  read_at      timestamptz,
  UNIQUE (room_id, seq, target_login)
);
CREATE INDEX team_mentions_unread ON team_mentions (target_login, created_at DESC) WHERE read_at IS NULL;

CREATE TABLE chat_comment_dedup (
  provider     text        NOT NULL CHECK (provider ~ '^[a-z][a-z0-9_-]{0,31}$'),
  workspace_id text        NOT NULL CHECK (length(workspace_id) BETWEEN 1 AND 128),
  channel_id   text        NOT NULL CHECK (length(channel_id) BETWEEN 1 AND 256),
  message_id   text        NOT NULL CHECK (length(message_id) BETWEEN 1 AND 256),
  room_id      text        NOT NULL CHECK (room_id ~ '^[a-z2-7]{8}$'),
  seq          bigint      NOT NULL CHECK (seq > 0),
  created_at   timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL,
  PRIMARY KEY (provider, workspace_id, channel_id, message_id)
);
CREATE INDEX chat_comment_dedup_expiry ON chat_comment_dedup (expires_at);

CREATE TABLE chat_project_cards (
  provider     text        NOT NULL CHECK (provider ~ '^[a-z][a-z0-9_-]{0,31}$'),
  workspace_id text        NOT NULL CHECK (length(workspace_id) BETWEEN 1 AND 128),
  project_id   text        NOT NULL CHECK (project_id ~ '^[a-z2-7]{8}$'),
  channel_id   text        NOT NULL CHECK (length(channel_id) BETWEEN 1 AND 256),
  message_id   text        NOT NULL CHECK (length(message_id) BETWEEN 1 AND 256),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL,
  PRIMARY KEY (provider, workspace_id, project_id, channel_id)
);
CREATE INDEX chat_project_cards_expiry ON chat_project_cards (expires_at);
```

- `rooms_broker` gets `SELECT, INSERT, UPDATE, DELETE` on `room_subscriptions` and `chat_project_cards`, `SELECT, INSERT, UPDATE` on `team_mentions`, and `SELECT, INSERT` on `chat_comment_dedup`, all with RLS enabled (`USING (true) WITH CHECK (true)`).
- `rooms_retention` gets `DELETE` on all four tables to purge expired rows alongside rooms.
- `chat_threads` gains one nullable column `root_message_id text NOT NULL DEFAULT ''` (and `project_id text NOT NULL DEFAULT ''`) so universal feed threads track the live-edited root message separately from `end_message_id` and `pinned_message_id`.

#### Live WebSocket presence (D13)

No database writes. `internal/fanout/hub.go` tracks active human principals per room in memory (`Sub` carries optional `Viewer{Principal, Login}` metadata). When a human WebSocket connects or disconnects on `/ws/rooms/{id}`, the broker broadcasts a `wire.FrameTransient` frame (`{"type":"transient","presence":[{"principal":"human:...","login":"alice"}]}`) to subscribers on that replica (deduplicated by principal, capped at 20 viewers). On multi-replica brokers, presence is best-effort per replica (acceptable for a local k3d single-replica and lightweight cloud installs; noted in Risks).

#### Author attribution (`By @login`) and `Follow` routes (D13)

- `roomRow` (`internal/humanapi/rooms.go`) gains `Author string` (derived from `room.Status.Task.LabelledBy`, falling back to `IssueAuthor`, then `Owner`'s linked login if known) and `Following bool`.
- `projectwire.Member` (`internal/projectwire/wire.go`) gains `Author string` (populated from `projectview.Live`, which reads `roomRows`).
- New REST endpoints on `:8080`:
  - `PUT /api/subscriptions/{kind}/{id}` (`{mode: "follow" | "mute"}`) and `DELETE /api/subscriptions/{kind}/{id}` (`kind` in `room`, `project`; gates on `CanRead` first, returns `404` for unreadable targets).
  - `GET /api/rooms?following=1` (rooms the caller explicitly follows, or rooms in a followed project).
  - `POST /api/rooms/{id}/mentions/read` (marks the caller's unread `team_mentions` in room `{id}` as read when they open the `Team` tab).

### 3. Room Web UI: *Guide agent* + *Team* panel (D3, D4, D5, D6)

```mermaid
flowchart TB
  Header["Room Strip: Status · Task #142 · By @alice · Project chip · [Follow] · Watching now: @alice, @bob"]
  subgraph Body["Room Body (desktop 2-column; mobile drawer)"]
    direction LR
    subgraph Left["Left: Agent Execution"]
      Needs["Needs you cards"]
      Transcript["Transcript (Narrative | Activity)<br/>Agent messages, tool calls, steers, verdicts<br/>(NO team_comment clutter)"]
      Guide["Guide agent bar (Collaborator+ only)<br/>[Guide the agent...]<br/>(●) Now (next step)  ( ) Next run   [Send]<br/>(four-eyes notice shown here only)"]
    end
    subgraph Right["Right Rail (360px, tabbed)"]
      Tabs["[ Runs ]  |  [ Team (3) • ]"]
      TeamPane["Team panel (Watcher+)<br/>Synced with #backend-tasks ↗<br/>• @alice: Should we bump timeout?<br/>• @bob (Slack): Yes, 30s! [Use as agent note →]<br/>[Message the team (@ to mention)...] [Send]"]
    end
  end
  Header --> Body
```

- **Guide agent bar (`web/src/controls.ts`)**:
  - Visible only to `Collaborator+` when the room is open.
  - While a run is live: segmented toggle **`Now (next step)`** (default; sends `steer_now` when `system:*` holds driver, or `steering` when viewer holds driver — if another human holds driver, shows inline note that the message queues for them) vs **`Next run`** (sends `message{delivery: "queued"}`).
  - When no run is live: **`Next run`** only (no disabled radio!).
  - One primary **Send** button (`Ctrl+Enter` / `Cmd+Enter`). Four-eyes notice renders only here.
  - Legacy `Room` delivery option is removed from the composer; `web/src/chat.ts` ignores `kind: "team_comment"` in the main agent transcript and routes it exclusively to the `Team` tab.
- **Team panel (`web/src/team-panel.ts`, mounted inside `web/src/railpane.ts`)**:
  - Tabbed rail header: `Runs` (default) | `Team (N)` with an unread dot when new `team_comment` events arrive while viewing `Runs` (clicking `Team` marks mentions read via `POST /api/rooms/{id}/mentions/read`).
  - Header line shows sync state: `Synced with Slack thread ↗` (when `summary.status.slackThread` is present and not private-restricted), `Local only — private repository` (when `internal` and Slack private repos off), or nothing when Slack is not configured.
  - Each message bubble shows actor (`@login` or `you`), optional `via Slack` / `via CLI` chip, timestamp, markdown body (T10 untrusted rendering, `@login` highlighted), and for `Collaborator+` a subtle **Use as agent note** button that copies the plain text into the *Guide agent* textarea and focuses it (never sends automatically).
  - Team composer visible to `Watcher+` (D5), supports `@` mention picker populated from room participants & repository maintainers.
- **Rooms list (`web/src/view.ts`, `web/src/rooms-table.ts`) & Projects page (`web/src/projects.ts`)**:
  - Add `By` column/chip (`@alice`) and `Following` filter button beside `Mine` / `Needs me`.
  - Add `Follow` / `Following` toggle button on Room header and Project header.

### 4. Slack v6: Calm, Universal, Multi-player, Socket-Mode First (D7–D12, D17)

#### Silent threads & Tier-1 retirement (D7)

- In `internal/chat/slack/flows.go` (`reply`):
  - If the thread has an open proposal or planner question (pre-filing), keep the existing author-only re-plan/answer flow.
  - Once filed (`closed && !cancelled`): a message **without `<@botUserID>`** is **never** sent to `filedReply`! Instead, if `syncTeamComments` is enabled on the channel (and not a DM), it is routed to `syncSlackComment` (D9, D17).
  - A message **with `<@botUserID>`** in a filed thread enters `app_mention` → `filedReply` with Tier-0 commands (`status`, `needs`, `changes`, `pr`, `queue: <text>` / `steer: <text>`, `amend: <text>`, `answer: <text>`, `stop`, `retry`, `retry deeper`, `approve plan`, `split`, `accept split`, `decline split`, `project`).
- **Retire Tier-1 LLM classifier (D7)**: remove `intent_classify` invocation from `maku-slack`, remove `intent_classify` from broker MCP tools and `human.chat.intents` / `human.slackIntents` config (keeping deprecation rejection message or clean removal per SemVer pre-1.0), and drop `intent_samples` retention writes.

#### Universal repository channel feed (D8)

- Extend channel config in `internal/chat/slack/config.go`:
  ```yaml
  channels:
    C0123TEAM:
      repositories: [acme/api, acme/web]
      maxCostUSD: 5.0
      feedMode: all            # all (default: opens on room.task_triaged) | quiet (pr_opened, waiting_for_human, failed ended) | off
      syncTeamComments: true   # default true when feedMode != off
      projectCards: true       # default true: maintain one live-edited Project card per umbrella in this channel's repos
      intentActions: [answer, plan, split, steer, amend, stop, retry]
  ```
- In `internal/chat/slack/webhooks.go` (`deliverEvent`):
  - When `a.Threads.Get(ctx, e.Room)` returns `!found` and `e.Source != "routine"`:
    - Find configured channel(s) listing `e.Repo` whose `feedMode` qualifies for `e.Type` (`all`: `room.task_triaged` or any later meaningful event if triage was missed; `quiet`: `room.pr_opened`, `room.waiting_for_human`, or escalated `room.ended`).
    - Skip if the room was started in a DM (already bound in `chat_threads` with `is_dm: true`).
    - Post **one live-edited root message** to the channel (carrying `metadata: factory_filed`) and bind `(channel, root_ts) ↔ room` in broker `chat_threads` (`root_message_id = root_ts`).
  - On subsequent meaningful events (`room.pr_opened`, `room.waiting_for_human`, `room.verdict_posted`, `room.ended`, `room.merged`, `room.reverted`), **update the root message in place** (`chat.update`) so the channel stays one clean row per task, and post only concise lifecycle milestones / action cards inside the thread.
  - Private repositories when `allowPrivateRepos: false`: root message renders only a restricted stub (`Private task · <phase> · [Open in Maku ↗]`, no title/repo leak) and `syncTeamComments` is disabled automatically.

#### Bidirectional Team ↔ Slack sync (D9, D17)

- **Web UI / CLI → Slack**:
  - New ID-only webhook type `room.team_comment` carrying `{type, room, repo, seq}` (no text, respects R19).
  - `maku-slack` receives `room.team_comment`, looks up `chat_threads` for `room`, checks `ch.SyncTeamComments` (skip if DM or disabled), calls `GET /api/chat/comments/{room}/{seq}` on broker (which enforces Lock 3 for private repos — returns `restricted` when `allowPrivateRepos: false`), and posts into the thread with `metadata: {event_type: "maku_team_mirror", seq}` formatted as `*@<login>* (via Web): <inert text>`.
  - Echo prevention: `maku-slack` ignores all events with `ev.BotID != ""` (`events.go:220`).
- **Slack → Web UI**:
  - When a human posts a non-`@maku` reply in a bound channel thread (`ch.SyncTeamComments == true`):
  - `maku-slack` calls `POST /api/chat/comments` with `{room, channel, thread, messageTS, user, text}` (under Events API, verified via `/api/chat/verify`; under Socket Mode, accepted because `team_comment` never reaches any agent per D4!).
  - Broker checks: (1) Lock 3 private repo guard, (2) active `chat_links` row for `(provider, workspace, user)` → `sub` and active GitHub link → `login`, (3) `CanRead` on `room.Spec.Repository` (D5, D17), (4) dedup in `chat_comment_dedup` on `(provider, workspace, channel, messageTS)`, (5) gitleaks redaction + append `KindTeamComment` (`via: "slack"`, parsed `@mentions` written to `team_mentions`).
  - If the Slack user is unlinked (`not_linked`, D17): broker returns `{result: "not_linked"}`, and `maku-slack` sends **at most one** ephemeral nudge per `(user, thread)` (in-memory LRU): `"Link your account with @maku link so your replies mirror into Maku."`.

#### Co-maintainers, native Modals, and Socket Mode boundary (D10, D12)

- **Standing in threads (D10)**: remove the adapter-side `RouteRequesterOnly` block on `stop`, `retry`, `plan`, `answer`, `steer`, `amend`. Any linked user in the thread may invoke the command or press the button; the broker/factory enforces unified GitHub standing (D2) and returns a clear ephemeral refusal if they lack permission.
- **Native Slack Modals (`views.open` / `view_submission`, D10)**:
  - Pause cards (`needs_author`, `plan_review`) and the task root/status card gain compact modal triggers: **Answer**, **Revise plan**, **Queue note** (sending `trigger_id` to `views.open`, requiring zero new Slack scopes!).
  - `interactions.go` and `socketdoor.go` add `view_submission` handling (extracting `private_metadata: {action, room, channel, thread, cardTS}` and the plain-text input value, calling the corresponding `/api/chat/answers`, `/api/chat/plans`, or `/api/chat/steers` route, updating the pause card in place on success, or returning Slack modal validation errors inline).
  - Cost/destructive actions (**Stop**, **Retry**, **Run again deeper**, **File task**) keep the existing ten-minute Confirm card.
- **Socket Mode fail-closed boundary (D12)**:
  - `forge.push` and other approval cards under `transport: socket` always render as read-only cards with **Open in Maku ↗** (no decide buttons unless an operator explicitly sets legacy `allowUnsignedDecisions: true`).
  - Live mid-run `Steer now` is never offered in Slack under Socket Mode; **Queue note** queues for the next run, and `@maku steer now ...` answers with a direct link to the room page composer.

#### Live Project cards in Slack (D11)

- Factory `internal/factory/project/poller.go` notifies the broker via a new system route `POST /v1/events/project-updated` (`internal/bridgeapi/projectupdated.go`, mirroring `routinepaused.go`) whenever a `Project` status meaningfully changes (new member, state transition, closed/reopened), carrying `{project, repository, state}` (ID-only).
- Broker emits ID-only webhook `project.updated` (`{type: "project.updated", project, repo, state}`).
- `maku-slack` reads the project's public/allowPrivateRepos-permitted projection via `GET /api/chat/projects/{id}` (respecting Lock 3: internal/private repos collapse to restricted counts unless `allowPrivateRepos: true`), finds or creates one root message in the channel serving the umbrella repository (`chat_project_cards` in broker Postgres via `/api/chat/project-cards`), and edits it in place with:
  - Title, umbrella link, progress (`4/6 done`), `Needs attention` count, visible cost, `[Open Project ↗]`.
  - Per-member compact lines (capped at 15, `+N more` link to `/projects/{id}`): repo#issue, status icon, `@author`, PR link, and Slack thread link when bound.
- `@maku project <id|repo#N>` in any served channel or DM answers with the current Project card on demand.

### 5. Coding Agent (MCP) and CLI multiplayer tracking (D14, D15)

#### MCP surface (`internal/humanapi/mcp*.go`, `internal/mcpwire/mcpwire.go`)

Add **one** tool (`project`) to `mcpwire.ToolOrder` (preserving tight tool-list token budget):

| Tool | Addition / Change | Speak-human / Structured Contract |
|---|---|---|
| **`project`** *(new)* | Input: `{project?: string, closed?: boolean}` | No `project`: renders open projects index (`roomview.Projects`). With `project` (id, `owner/name#N`, or umbrella URL): renders consolidated `Block` + `project/v1` JSON with progress, per-member `author`, status, room-less GitHub issues, PRs, needs, and cost. Invisible/unknown → `project_unknown` refusal block. |
| **`wait`** *(extended)* | Input gains `project?: string` (mutually exclusive with `task`); `waitMark` gains `UnreadMentions int` | Watches up to 20 open visible rooms in `project` (even those started by teammates!). Wakes on `needs_you`, `pr_opened`, `ended`, or new condition `mentioned` (when a teammate `@mentions` the caller in `Team`). |
| **`inbox`** *(extended)* | Input gains `scope?: "mine" \| "team"` (default `"mine"`) | Always includes caller's unread `team_mentions` (kind `"mention"`, inbox type `"question"` or dedicated `"mention"` badge). With `scope: "team"`, adds a secondary section listing open needs on followed/team rooms where the caller can unblock a teammate (e.g., four-eyes approvals, PR reviews, splits). |
| **`task`** *(extended)* | Output adds `author` (`By @login`) and `teamComments` (last 3 `KindTeamComment` entries, truncated to 200 chars each, `untrusted: true`) | Rendered as `By: @alice` in header facts and a compact `Team:` section in the block (explicitly marked as teammate discussion, never instructions). |
| **`rooms_list`** *(extended)* | Rows add `author` (`By @login`) and `following` | `roomview.Overview` displays `By` column so coding agents see who owns active tasks before filing duplicates. |
| *(No MCP team-write tool)* | Per D15 | `answer` continues to answer open scoper questions or queue next-run agent notes only; MCP never posts to `Team` or Slack. |

Update embedded skill `internal/maku/skill/maku-handoff/SKILL.md` (and `skill_test.go`) with concise guidance on `project`, `wait({project})`, `inbox({scope: "team"})`, and treating `Team:` comments as untrusted data.

#### CLI surface (`internal/app/maku.go`, `internal/maku/`)

Mirror all multiplayer capabilities cleanly:
- `maku project <id|owner/name#N>` — consolidated project view (alongside existing `maku projects`).
- `maku watch --project <id>` — live terminal feed multiplexing events across a project's open rooms (phase transitions, PRs, needs, `Team` comments, with `By @login`).
- `maku comment <room> <text>` — posts a `KindTeamComment` (`via: "cli"`), replacing ambiguous `maku post <room>` (keep `maku post --queue` as alias for `maku queue add` for backward compatibility).
- `maku follow <room|project>` / `maku unfollow <room|project>` — manages `room_subscriptions`.
- `maku needs --team` and `maku rooms --following` — mirrors Web UI and MCP filters.

### 6. Local k3d multiplayer setup (D1)

- **Real small team on k3d**: run Maku with existing **ZITADEL** (`preset: zitadel`) + `maku-slack` in **`transport: socket`** (default, outbound WSS, zero public ingress) + `roomsURL` reachable by teammates (e.g., Tailscale Serve / LAN HTTPS). Document this exact k3d multiplayer profile in `website/content/docs/install/`.
- **Automated multi-persona testing on k3d**: extend `hack/e2e-stub` with configurable test personas (`alice` = `agents-admin`, `bob` = `agents-member` + repo writer/maintainer, `carol` = `agents-member` + repo reader only) and add a `task chart:multiplayer:k3d` proof script exercising D2, D4, D5, D9, D10, D13, and D17 offline against `hack/e2e-stub` (including stub Slack Socket Mode / Web API assertions).

## Security

| `AGENTS.md` rule | How this design holds it |
|---|---|
| **Nothing unredacted leaves the request** | Every `team_comment` (Web UI, CLI, or Slack) passes through `redact.Redactor` before Postgres `Append` and before any webhook or fanout. Logs and metrics carry IDs, seq, and closed codes only — never comment text, titles, or mentions. |
| **Append-only `events` store (SC-10)** | `rooms_broker` keeps `SELECT, INSERT` on `events` with RLS unchanged. Mutable state (`room_subscriptions`, `team_mentions.read_at`, `chat_project_cards`) lives in dedicated tables with explicit RLS and `rooms_retention` cleanup. |
| **Zero-Kubernetes & broker-only-secret Slack adapter** | `maku-slack` gains zero `k8s.io` imports (`hack/slackdeps.sh` stays green) and no signing secret. Project card state (`chat_project_cards`) and comment dedup (`chat_comment_dedup`) live in broker Postgres. |
| **Lock 3 on private repositories** | `GET /api/chat/comments/{room}/{seq}`, `POST /api/chat/comments`, and `GET /api/chat/projects/{id}` fail closed for `dataClass != "public"` unless `allowPrivateRepos: true`. Private Team discussions stay local to the OIDC Web UI. |
| **Prompt-injection isolation (D4)** | `KindTeamComment` is structurally excluded from `room_read` (`internal/mcp/tools.go`) and every brief builder (`internal/brief/`, `internal/factory/`). Promoting a team comment to an agent requires an explicit human Web UI click into *Guide agent*. |
| **P18 & Socket Mode fail-closed (D12, D15)** | High-risk approvals (`forge.push`, `shell.high`, etc.) and live `Steer now` stay Web UI-only under Socket Mode. Coding agent MCP cannot write to `Team` or Slack. |
| **Fail-closed GitHub access (D2, D17)** | Standing derivation fails closed on GitHub lookup errors (`access_unverified`). Unlinked Slack users cannot write `team_comment` into Postgres (D17). |

## Observability

All Go instruments are created under `rooms_*` / `agent_factory_*` and renamed on scrape to `maku_*` (`metrics.MakuName`); label values are strictly closed sets (never room IDs, logins, or text):

| Metric (served name) | Labels | Meaning |
|---|---|---|
| `maku_rooms_team_comments_total` | `via` (`web`, `slack`, `cli`), `outcome` (`accepted`, `refused`, `duplicate`, `restricted`) | Team discussion adoption and refusal breakdown |
| `maku_rooms_subscriptions_total` | `target` (`room`, `project`), `action` (`follow`, `mute`, `delete`) | Follow/unfollow volume |
| `maku_rooms_mentions_total` | `via` (`web`, `slack`, `cli`), `outcome` (`recorded`, `read`) | `@mention` creation and read-through |
| `maku_slack_modal_submissions_total` | `action` (`answer`, `plan_revise`, `queue`), `outcome` (`ok`, `refused`, `error`) | Native Slack modal outcomes |
| `maku_slack_feed_threads_total` | `mode` (`all`, `quiet`), `outcome` (`opened`, `updated`, `restricted`, `error`) | Universal repo channel feed activity |
| `maku_slack_project_cards_total` | `outcome` (`opened`, `updated`, `restricted`, `error`) | Live Project card updates in Slack |

Existing `maku_slack_intents_total` and `maku_intent_classify_*` metrics are retired with Tier-1 in Phase 3.

## Phases

Each phase ships independently as clean, TDD-verified PR slices, passes `task check`, and is provable on local k3d:

| Phase | Ships | Decisions covered | Plan |
|---|---|---|---|
| **1** | Unified GitHub standing (Web UI, CLI, MCP, Slack), ad-hoc standing + `@github-login` Invite, `By @login`, `room_subscriptions` (`Follow`), live WebSocket presence, `hack/e2e-stub` multi-persona harness & k3d ZITADEL/Socket Mode doc | D1, D2, D13 (Follow + Presence + By), D16 | [phase 1](../plans/2026-12-19-multiplayer-phase1-plan.md) |
| **2** | `KindTeamComment` envelope + strict `room_read`/brief exclusion, `team_mentions` table, Web UI **Guide agent** bar (2 modes, no `Room`/disabled radio) + **Team** rail tab + **Use as agent note** + `@mentions`, CLI `maku comment` | D3, D4, D5, D6, D13 (Mentions), D15 (CLI) | [phase 2](../plans/2026-12-19-multiplayer-phase2-plan.md) |
| **3** | Slack v6: silent threads (`@maku`/buttons/modals only), Tier-1 retirement, universal repo feed (`feedMode: all \| quiet`), bidirectional Team ↔ Slack sync (`room.team_comment`, `POST /api/chat/comments`, unlinked nudge), co-maintainers + Modals (`views.open`), live Project cards (`project.updated`) | D7, D8, D9, D10, D11, D12, D17 | [phase 3](../plans/2026-12-19-multiplayer-phase3-plan.md) |
| **4** | MCP `project` tool, `wait(project=...)` with `mentioned` wake-up, `inbox(scope="mine" \| "team")`, `By @login` + latest 3 `Team` comments in `task`/`rooms_list`, CLI `maku project` / `maku watch --project` / `maku follow` / `maku needs --team`, `maku-handoff` skill & reader docs | D14, D15 | [phase 4](../plans/2026-12-19-multiplayer-phase4-plan.md) |

## Risks

- **GitHub API rate limit under automatic standing derivation (D2).** Resolving `CanWrite` on room reads/acts adds checks for non-admin members. Mitigation: `repoaccess.Checker` already caches per `(repo, login)` for `human.access.ttl` (default 5 min), and `CanWrite` is only checked when entering a room or acting (not for every row in `listRooms`, where `CanRead` suffices).
- **Multi-replica presence visibility (D13).** In-memory `fanout.Hub` presence sees viewers connected to the same broker replica. On local k3d (1 replica) it is exact; on multi-replica cloud installs, adding Postgres LISTEN/NOTIFY presence heartbeats can come later without changing the WebSocket frame contract.
- **Slack thread expectations (D9).** Teammates used to casual Slack threads may not expect replies to mirror into Maku Postgres. Mitigation: explicit footer on the root message (*"Replies mirror to Maku Team · mention `@maku` to command"*), opt-out per channel (`syncTeamComments: false`), and strict Lock 3 private-repo guard.
- **Tier-1 removal breaking existing Slack configs (D7).** Existing configs setting `channels.<id>.intents` or `human.chat.intents` would fail strict YAML decoding if removed abruptly. Mitigation: Phase 3 accepts deprecated `intents` / `collectReplies` keys with a startup deprecation warning for one release cycle (no-op, never invoking a model), then removes them cleanly in the following minor release.
- **Slack `chat.update` rate limits on active Project cards (D11).** A fast-moving project could burst `project.updated` webhooks. Mitigation: coalesce project card updates per `(channel, project)` in `maku-slack` with a 5-second debounce window.

## Left out

- Multi-cluster or cross-organization federation; second production IdP (Dex disqualified by `oidc-probe`).
- Replacing GitHub PR reviews or merge gates with Maku comments.
- Email, mobile push, or browser Push API notifications (Slack + Web UI tab badge + MCP `inbox`/`wait` cover all active developer surfaces).
- Creating/archiving Slack channels automatically per project.
- Allowing MCP coding agents to post into `Team` or Slack (D15).
- Editing or deleting `team_comment` entries (preserves the append-only room log guarantee).
