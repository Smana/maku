# Multiplayer, phase 1: unified GitHub standing, subscriptions, presence and k3d harness: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every non-admin teammate with GitHub write access (`CanWrite`) automatically gets `Collaborator` standing (and `Approver` when listed as a repository maintainer or room `github:` approver) across Web UI, CLI, MCP, and Slack — on both factory and ad-hoc rooms — without manual `human:<uuid>` invitations; room and project lists show who started each task (`By @login`); teammates can one-click `Follow` rooms or projects and see who is currently watching a room; and `hack/e2e-stub` plus k3d documentation let developers verify multi-persona collaboration locally.

**Architecture:** `internal/policy` gains `GitHubStanding` input to `ResolveWithGitHub` so one pure function computes standing from OIDC groups, Room CR overrides, and cached GitHub permissions (`CanRead`, `CanWrite`, `IsMaintainer`). `internal/humanapi` threads this standing into `Server.you`, `Actor.HandleVia`, `chatLoopStanding`, and `decideAs`, eliminating both the non-admin `Watcher` lockout on factory rooms and the `not_permitted` failure in `POST /api/chat/steers`. `invite` gains `@github-login` resolution through a reverse index on `github_links`. One Atlas migration adds `room_subscriptions` (`follow` / `mute`) with RLS and `rooms_retention` grants (leaving `events` untouched). `internal/fanout.Hub` tracks ephemeral viewer presence per room in memory and broadcasts `wire.FrameTransient` presence updates with zero database writes. `roomRow` and `projectwire.Member` carry `Author` (`By @login`), and `web/` surfaces `By`, `Following`, the `Follow` toggle, `@github-login` invite, and `Watching now`.

**Tech Stack:** Go 1.27.4 (stdlib `testing`, `httptest`, testcontainers Postgres for `internal/store` only, controller-runtime fake client), Atlas SQL migrations, vanilla TypeScript with vitest + jsdom, Helm charts, Hugo reader pages.

**Spec:** [`docs/superpowers/specs/2026-12-19-multiplayer-design.md`](../specs/2026-12-19-multiplayer-design.md), decisions D1, D2, D13 (Follow, Presence, `By @login`) and D16. Phases 2, 3, and 4 have their own plans and consume the contracts in "Cross-plan contract" below.

## Global Constraints

- **TDD.** Write the failing test first, run it to see it fail, then write the least code that passes it. Every task ends in a commit.
- **Go tests:** `go test -race -count=1`, stdlib `testing` only, table-driven `t.Run`, hand-written fakes. No testify, no gomock. Testcontainers Postgres in `internal/store` only.
- **Gate:** `task check` must exit 0 before each PR (Docker running for store tests). Lint through `task lint`, never bare `golangci-lint run`. Run one package suite at a time while iterating; run `task check` once per PR.
- **SPDX first line** on every new `.go` and `web/src/*.ts` / `web/test/*.ts` file (`// SPDX-License-Identifier: Apache-2.0`).
- **Append-only `events` (SC-10):** never widen grants or disable RLS on `events`. Any migration runs `atlas migrate hash` and passes `atlas migrate validate --dir file://internal/store/migrations`.
- **Nothing unredacted leaves the request.** Never log, trace, or count raw logins or tokens in metric labels; labels stay bounded closed sets.
- **Web:** no framework, no `innerHTML`, tokens from `web/src/app.css` only, untrusted GitHub logins set via `textContent`. Rebuild and commit `internal/humanapi/ui/dist/` (`task ui:check`). Web strings pass `web/test/vocabulary.test.ts`.
- **Reader pages** pass `task docs` and `task names` (no decision ids `D1`/`D2`, no banned vocabulary, no pre-rebrand names).
- **One branch and one PR per slice.** Conventional Commits in English. **No `Co-Authored-By` trailer and no "Generated with" line.**
- **Never run a command with `HOME=...` or `env -i`.** Ignore `.worktrees/`.

## Verified before planning (read at `89c6c7bc`)

| Question | Answer |
|---|---|
| Where does `Groups.Resolve` live? | `internal/policy/policy.go:86-117` — currently takes `(room, p, driver, webUI)` and explicitly skips `github:` members (`!strings.HasPrefix(m.Principal, v1alpha1.GitHubMemberPrefix)` at `:108`). |
| Where is `GitHubApprovers` used today? | Only `internal/humanapi/slackdecide.go:336`; nowhere in Web UI `you()` or `acts.go`. |
| Why does Slack `steer:` fail on factory rooms? | `internal/humanapi/chatloop.go:286-290` calls `policy.Groups{}.Resolve(...)` with empty groups and requires `policy.Queue` (`Collaborator`), which no human has on a factory room. |
| Where is `s.standing` computed? | `internal/humanapi/rooms.go:322-339` already resolves `gh.Login`, `gh.MayWrite`, and `gh.Reviewers` per `(room, p)` via cached `s.Identity` and `s.Access`. |
| Where does `invite` validate principals? | `internal/humanapi/acts.go:210,966-995` checks `memberPrincipal` (`^human:...`) and updates `Room.Spec.Members`. |
| Where is `github_links` stored? | `internal/store/` (`githublinks.go`) stores `(sub, github_id, ...)` keyed by `sub` with unique `github_id`. |
| What frame type handles non-durable WebSocket messages? | `wire.FrameTransient = "transient"` already exists in `internal/wire/browser.go:20`. |
| Where does `fanout.Hub` track subscriptions? | `internal/fanout/hub.go:111-180` (`Subscribe(ctx, roomID)`, `Unsubscribe(s)`). |
| Does `Room.Status.Task` already carry author fields? | Yes: `IssueAuthor`, `LabelledBy`, `PRAuthor`, `PRReviewers` in `api/v1alpha1/room_types.go:140-153`. |
| Where does `projectwire.Member` live? | `internal/projectwire/wire.go:53-65` (stdlib-only). `projectview.Live` populates live room fields in `internal/projectview/filter.go`. |
| Where is `hack/e2e-stub` OIDC issuer implemented? | `hack/e2e-stub/oidc.go`, `authorize.go`, `token.go`, `github.go`. |

## Cross-plan contract

Names frozen here and consumed by Phases 2–4 (do not rename):

- `policy.GitHubStanding{Login string, CanRead, CanWrite, IsMaintainer bool}` and `(g Groups) ResolveWithGitHub(room *v1alpha1.Room, p authn.Principal, driver string, webUI bool, gh GitHubStanding) Subject`.
- `store.Subscription{Principal, TargetKind, TargetID, Mode string, UpdatedAt time.Time}` with `TargetRoom = "room"`, `TargetProject = "project"`, `SubFollow = "follow"`, `SubMute = "mute"`.
- HTTP routes: `PUT /api/subscriptions/{kind}/{id}`, `DELETE /api/subscriptions/{kind}/{id}`, `GET /api/rooms?following=1`.
- JSON fields: `roomRow.Author`, `roomRow.Following`, `projectwire.Member.Author`, `wire.Viewer{Principal, Login string}`, `wire.ServerFrame.Presence []wire.Viewer`.
- Metric Go name `rooms_subscriptions_total` (served as `maku_rooms_subscriptions_total{target,action}`).

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `internal/policy/policy.go`, `policy_test.go` | modify | `GitHubStanding`, `ResolveWithGitHub`, `IsGitHubApprover` |
| `internal/store/githublinks.go`, `githublinks_test.go` | modify | `SubByGitHubID` reverse lookup for `@github-login` invite |
| `internal/store/migrations/<ts>_room_subscriptions.sql`, `atlas.sum` | create / hash | `room_subscriptions` table, RLS, `rooms_broker` + `rooms_retention` grants |
| `internal/store/subscriptions.go`, `subscriptions_test.go` | create | `UpsertSubscription`, `DeleteSubscription`, `SubscriptionsFor`, `SubscribersOf`, `PurgeSubscriptions` |
| `internal/fanout/hub.go`, `hub_test.go` | modify | `Viewer` metadata on `Sub`, in-memory presence list per room, `Presence(roomID)` & transient broadcast callback |
| `internal/wire/browser.go` | modify | `Viewer` struct and `ServerFrame.Presence` field |
| `internal/humanapi/standing.go`, `standing_test.go` | create | `resolveSubject` unifying GitHub standing for Web UI, CLI, MCP, and chat routes |
| `internal/humanapi/rooms.go`, `acts.go`, `chatloop.go`, `slackdecide.go`, `ws.go`, `server.go` | modify | Wire `resolveSubject`, `@github-login` invite, `Author`/`Following` on `roomRow`, presence `FrameTransient`, subscription routes |
| `internal/humanapi/subscriptions.go`, `subscriptions_test.go` | create | `PUT/DELETE /api/subscriptions/{kind}/{id}`, `following=1` filter |
| `internal/projectwire/wire.go`, `internal/projectview/filter.go`, `internal/humanapi/projects.go` | modify | `Member.Author` propagated from `roomRow.Author` |
| `internal/metrics/metrics.go` | modify | `rooms_subscriptions_total` |
| `web/src/conn.ts`, `room-state.ts`, `strip.ts`, `room.ts`, `rooms-table.ts`, `view.ts`, `projects.ts`, `controls.ts`, `app.css` + tests | modify | `By @login`, `Following` filter, `Follow` button, `Watching now` presence strip, `@github-login` invite hint |
| `internal/humanapi/ui/dist/` | rebuild | Committed UI bundle |
| `hack/e2e-stub/oidc.go`, `github.go`, `main_test.go`, `hack/e2e/multiplayer.sh`, `taskfile.yaml` | modify / create | Multi-persona (`alice`/`bob`/`carol`) stub support and `task chart:multiplayer:k3d` |
| `website/content/docs/install/k3d-multiplayer.md`, `reference/web-ui-settings.md`, `reference/api.md`, `reference/metrics.md` | create / modify | ZITADEL + Socket Mode on k3d guide; updated standing matrix & routes |

## PR Slices

| PR | Branch | Tasks | Ships |
|---|---|---|---|
| 1 | `feat/multiplayer-github-standing` | 1 to 4 | Unified GitHub standing across Web UI, CLI, MCP, Slack (`policy`, `humanapi`, `chatLoopStanding`, `decideAs`) + `@github-login` invite |
| 2 | `feat/multiplayer-subscriptions-presence` | 5 to 8 | `room_subscriptions` migration & API, `By @login` on rooms & projects, `fanout` live WebSocket presence |
| 3 | `feat/multiplayer-phase1-web` | 9 to 11 | Web UI `By @login`, `Following` filter, `Follow` buttons, `Watching now` presence, `@github-login` invite placeholder, rebuilt bundle |
| 4 | `feat/multiplayer-k3d-harness` | 12 to 13 | `hack/e2e-stub` multi-persona support (`alice`/`bob`/`carol`), `task chart:multiplayer:k3d`, and reader docs |

Each PR passes `task check` independently and merges in order.

---

## PR 1: `feat/multiplayer-github-standing`

### Task 1: Add `GitHubStanding` and `ResolveWithGitHub` in `internal/policy`

**Files:** `internal/policy/policy.go`, `internal/policy/policy_test.go`

- [ ] Write failing table-driven tests in `internal/policy/policy_test.go` covering:
  - `agents-member` with `CanRead` only on factory room (`owner: system:factory`) → `Watcher`, `Approver: false`.
  - `agents-member` with `CanWrite` on factory room (not maintainer) → `Collaborator`, `Approver: false`.
  - `agents-member` with `CanWrite` + `IsMaintainer` (or login matching `github:<login>` approver, case-insensitive) → `Collaborator`, `Approver: true`.
  - `agents-member` with `CanWrite` on an ad-hoc human-owned room (`owner: human:alice`, `repository: acme/api`) → `Collaborator` (D16).
  - Sponsored principal with `GitHubStanding` supplied → still ignores GitHub standing and stays `Watcher` (R13 preserved).
  - Explicit `Room.spec.members` `owner` entry overrides `CanWrite` upward without downgrading.
  - `agents-admin` stays `Owner, Approver: true` regardless of `GitHubStanding`.
- [ ] Run `go test -race -count=1 ./internal/policy/...` and confirm failure.
- [ ] Implement `GitHubStanding` struct and `(g Groups) ResolveWithGitHub(...)` in `internal/policy/policy.go`; keep `Resolve` calling `ResolveWithGitHub(..., GitHubStanding{})` so callers migrate safely.
- [ ] Run `go test -race -count=1 ./internal/policy/...` and verify pass.
- [ ] Commit: `feat(policy): derive room collaborator and approver standing from GitHub`

### Task 2: Wire unified GitHub standing into Web UI, CLI, MCP, and Slack routes

**Files:** `internal/humanapi/standing.go` (create), `internal/humanapi/standing_test.go` (create), `internal/humanapi/rooms.go`, `internal/humanapi/acts.go`, `internal/humanapi/chatloop.go`, `internal/humanapi/slackdecide.go`, `internal/humanapi/ws.go`

- [ ] Write failing tests in `internal/humanapi/standing_test.go` verifying:
  - Non-admin (`agents-member`) with `CanWrite` on a factory room gets `you.role == "collaborator"` on WebSocket snapshot and can `Queue`, `SteerNow`, `answer`, `retry`, `plan`, `stop`.
  - Non-admin maintainer (`CanWrite` + in `github:` approvers) gets `you.approver == true` and can `decide` an approval on the Web UI.
  - Non-admin reader (`CanRead`, `!CanWrite`) stays `Watcher` and is refused `Queue`/`SteerNow`/`Decide`.
  - `POST /api/chat/steers` (`chatLoopStanding`) succeeds for a linked `CanWrite` developer on a factory room (fixing the `not_permitted` bug) and fails closed (`access_unverified` / `repository_permission`) when GitHub denies or errors.
  - `decideAs` (`internal/humanapi/slackdecide.go`) uses the same helper and preserves `forge.push` standing checks.
- [ ] Run `go test -race -count=1 ./internal/humanapi -run 'TestStanding|TestChatSteer|TestSlackDecide'` and confirm failure.
- [ ] Implement `(*Server).githubStanding(ctx, room, p)` and `(*Server).resolveSubject(ctx, room, p, driver, webUI)` in `internal/humanapi/standing.go`, reading cached `s.Identity` + `s.Access` + `policy.GitHubApprovers(room)` (plus optional catalogue maintainer check when wired).
- [ ] Wire `resolveSubject` into `Server.you`, `Actor.HandleVia` (via injected `Actor.Standing` hook wired in `Server.Routes`), `chatLoopStanding`, and `decideAs`.
- [ ] Run `go test -race -count=1 ./internal/humanapi/...` and verify pass.
- [ ] Commit: `feat(humanapi): unify GitHub standing across web, CLI, MCP and chat routes`

### Task 3: Reverse GitHub link lookup and `@github-login` support in `invite`

**Files:** `internal/store/githublinks.go`, `internal/store/githublinks_test.go`, `internal/humanapi/acts.go`, `internal/humanapi/acts_test.go`, `internal/humanapi/server.go`

- [ ] Write failing store test in `internal/store/githublinks_test.go` for `SubByGitHubID(ctx, githubID int64) (sub string, found bool, err error)` (returns active link's `sub`, empty when missing).
- [ ] Write failing `humanapi` test in `internal/humanapi/acts_test.go` for `invite` accepting `"@bob"` (resolves GitHub login → GitHub ID via `ghidentity` / `Access` → `sub` via `SubByGitHubID` → writes `human:<sub>` into `Room.Spec.Members`), refusing unlinked login with `not_linked`, and keeping raw `human:<sub>` working.
- [ ] Implement `SubByGitHubID` in `internal/store/githublinks.go` and `@<login>` resolution in `Actor.invite` (`internal/humanapi/acts.go`), injected via `Actor.ResolveGitHubLogin func(ctx context.Context, repo, login string) (string, string)` wired in `Server.Routes`.
- [ ] Run `go test -race -count=1 ./internal/store ./internal/humanapi` and verify pass.
- [ ] Commit: `feat(humanapi,store): allow inviting room overrides by GitHub login`

### Task 4: PR 1 gate

- [ ] Run `task check` and confirm exit 0.

---

## PR 2: `feat/multiplayer-subscriptions-presence`

### Task 5: Postgres migration and store methods for `room_subscriptions`

**Files:** `internal/store/migrations/<YYYYMMDDHHMMSS>_room_subscriptions.sql` (create), `internal/store/migrations/atlas.sum` (update), `internal/store/subscriptions.go` (create), `internal/store/subscriptions_test.go` (create)

- [ ] Create Atlas migration defining `room_subscriptions (principal, target_kind, target_id, mode, updated_at)` with `CHECK` constraints, index on `(target_kind, target_id)`, `GRANT SELECT, INSERT, UPDATE, DELETE ON room_subscriptions TO rooms_broker`, `GRANT DELETE ON room_subscriptions TO rooms_retention`, and RLS policy `broker_room_subscriptions`. Do not touch `events`.
- [ ] Run `atlas migrate hash --dir file://internal/store/migrations` and `atlas migrate validate --dir file://internal/store/migrations`.
- [ ] Write failing testcontainers tests in `internal/store/subscriptions_test.go` covering `UpsertSubscription`, `DeleteSubscription`, `SubscriptionsFor(ctx, principal)`, `SubscribersOf(ctx, kind, id)`, idempotent re-upsert, invalid kind/mode rejection, and SC-10 `events` grant test still passing.
- [ ] Implement `internal/store/subscriptions.go`.
- [ ] Run `go test -race -count=1 ./internal/store/...` and verify pass.
- [ ] Commit: `feat(store): add room_subscriptions migration and store methods`

### Task 6: Subscription API routes, `following=1` filter, and `By @login` on rooms & projects

**Files:** `internal/humanapi/subscriptions.go` (create), `internal/humanapi/subscriptions_test.go` (create), `internal/humanapi/rooms.go`, `internal/humanapi/projects.go`, `internal/humanapi/server.go`, `internal/projectwire/wire.go`, `internal/projectview/filter.go`, `internal/projectview/filter_test.go`, `internal/metrics/metrics.go`, `internal/app/broker.go`

- [ ] Write failing tests for:
  - `PUT /api/subscriptions/room/{id}` and `PUT /api/subscriptions/project/{id}` with `{"mode":"follow"}` and `{"mode":"mute"}`; `404` when caller cannot read the room/project; `DELETE` removes row; counts `rooms_subscriptions_total{target,action}`.
  - `GET /api/rooms?following=1` returns explicitly followed rooms and rooms belonging to explicitly followed projects (filtered by `CanRead`).
  - `roomRow.Author` populated from `Task.LabelledBy` → `Task.IssueAuthor` → owner login, and `roomRow.Following` set for followed rooms.
  - `projectwire.Member.Author` populated via `projectview.Live{..., Author: row.Author}`.
- [ ] Implement `internal/humanapi/subscriptions.go`, wire routes in `server.go` and store in `internal/app/broker.go`, add `Author` + `Following` to `roomRow`, add `Author` to `projectwire.Member` and `projectview.Live`, and register `rooms_subscriptions_total` in `internal/metrics/metrics.go`.
- [ ] Run `go test -race -count=1 ./internal/projectwire ./internal/projectview ./internal/humanapi ./internal/metrics` and verify pass.
- [ ] Commit: `feat(humanapi,projectwire): add follow subscriptions, following filter and task author`

### Task 7: Ephemeral live WebSocket room presence in `internal/fanout` and `internal/humanapi/ws.go`

**Files:** `internal/wire/browser.go`, `internal/fanout/hub.go`, `internal/fanout/hub_test.go`, `internal/humanapi/ws.go`, `internal/humanapi/ws_test.go`

- [ ] Add `Viewer{Principal string, Login string}` and `Presence []Viewer` (`json:"presence,omitempty"`) to `wire.ServerFrame` in `internal/wire/browser.go`.
- [ ] Write failing tests in `internal/fanout/hub_test.go` verifying:
  - `SubscribeWithViewer(ctx, roomID, viewer)` adds viewer, deduplicates two tabs of the same principal, caps at 20, notifies room subscribers on join and leave, and forgets room on last unsubscribe.
- [ ] Write failing WebSocket test in `internal/humanapi/ws_test.go` verifying:
  - Two humans connecting to the same room receive `wire.FrameTransient` frames listing both viewers (`login` when linked, short principal otherwise); disconnecting one emits an updated presence list.
- [ ] Implement presence tracking in `internal/fanout/hub.go` (non-blocking channel/callback so slow clients never block event fanout) and wire in `internal/humanapi/ws.go` (send initial presence right after `FrameState` and push changes on `FrameTransient`).
- [ ] Run `go test -race -count=1 ./internal/fanout ./internal/humanapi` and verify pass.
- [ ] Commit: `feat(fanout,humanapi): broadcast ephemeral live room viewer presence`

### Task 8: PR 2 gate

- [ ] Run `task check` and confirm exit 0.

---

## PR 3: `feat/multiplayer-phase1-web`

### Task 9: Display `By @login` and `Following` filter on Rooms list and Projects page

**Files:** `web/src/rooms-table.ts`, `web/src/view.ts`, `web/src/projects.ts`, `web/src/app.css`, `web/test/view.test.ts`, `web/test/projects.test.ts`

- [ ] Write failing vitest tests in `web/test/view.test.ts` and `web/test/projects.test.ts`:
  - Room row renders `by @alice` chip (set via `textContent`, untrusted-safe) when `row.author` is present.
  - Room list filter bar includes **Following** toggle syncing `?following=1` to `GET /api/rooms?following=1`.
  - Project page member row displays `@alice` author chip and a **Follow** / **Following** button in the project header calling `PUT`/`DELETE /api/subscriptions/project/{id}`.
- [ ] Implement changes in `web/src/rooms-table.ts`, `web/src/view.ts`, `web/src/projects.ts`, and `web/src/app.css`.
- [ ] Run `npm --prefix web test` and verify pass.
- [ ] Commit: `feat(web): show task authors, following filter and project follow button`

### Task 10: Room header `Follow` button, `Watching now` presence strip, and `@github-login` invite hint

**Files:** `web/src/conn.ts`, `web/src/room-state.ts`, `web/src/strip.ts`, `web/src/room.ts`, `web/src/controls.ts`, `web/src/app.css`, `web/test/room.test.ts`, `web/test/controls.test.ts`

- [ ] Write failing vitest tests verifying:
  - Incoming `transient` frame with `presence: [{principal, login}]` renders `Watching now: @alice, @bob` in the room header strip (hidden when only `you` is connected).
  - Clicking **Follow** / **Following** toggles `PUT`/`DELETE /api/subscriptions/room/{id}` with accessible `aria-pressed` state.
  - Invite input label/placeholder reads `@github-login` (while still accepting `human:<sub>`).
- [ ] Implement updates across `conn.ts`, `room-state.ts`, `strip.ts`, `room.ts`, `controls.ts`, `app.css`.
- [ ] Rebuild UI bundle (`task ui:build`) and run `task ui:test && task ui:check`.
- [ ] Commit: `feat(web): add room presence strip, follow toggle and GitHub-login invite`

### Task 11: PR 3 gate

- [ ] Run `task check` and confirm exit 0.

---

## PR 4: `feat/multiplayer-k3d-harness`

### Task 12: Multi-persona support in `hack/e2e-stub` and k3d proof script

**Files:** `hack/e2e-stub/oidc.go`, `hack/e2e-stub/github.go`, `hack/e2e-stub/oidc_test.go`, `hack/e2e/multiplayer.sh` (create), `taskfile.yaml`

- [ ] Write failing tests in `hack/e2e-stub/oidc_test.go` verifying three configurable stub personas:
  - `alice`: `groups: [agents-admin]`, GitHub write + maintainer.
  - `bob`: `groups: [agents-member]`, GitHub write + maintainer.
  - `carol`: `groups: [agents-member]`, GitHub read only (`CanWrite: false`).
- [ ] Extend `hack/e2e-stub` to mint distinct OIDC JWTs and GitHub permission answers per persona.
- [ ] Create `hack/e2e/multiplayer.sh` and `chart:multiplayer:k3d` task proving on local k3d: `bob` (`agents-member`, `CanWrite`) gets `Collaborator` + `Approver` on a factory room without manual invite, `carol` (`CanRead`) gets `Watcher`, `bob` follows a room and shows up in `Watching now`, and `alice` invites `@carol` as collaborator override.
- [ ] Run `go test -race -count=1 ./hack/e2e-stub/...` and `bash -n hack/e2e/multiplayer.sh && shellcheck hack/e2e/multiplayer.sh`.
- [ ] Commit: `feat(e2e): add multi-persona stub support and k3d multiplayer proof`

### Task 13: Reader documentation for k3d multiplayer (ZITADEL + Socket Mode) and updated standing matrix

**Files:** `website/content/docs/install/k3d-multiplayer.md` (create), `website/content/docs/install/_index.md`, `website/content/docs/reference/web-ui-settings.md`, `website/content/docs/reference/api.md`, `website/content/docs/reference/metrics.md`

- [ ] Write `website/content/docs/install/k3d-multiplayer.md` documenting how a small team runs Maku on local k3d with ZITADEL + Slack Socket Mode (`transport: socket`, zero public ingress, reachable `roomsURL`) and how contributors run `task chart:multiplayer:k3d` with `hack/e2e-stub`.
- [ ] Update `web-ui-settings.md` (unified GitHub standing table, `Follow`, `Watching now`), `api.md` (`/api/subscriptions/*`, `following=1`, `presence`), and `metrics.md` (`maku_rooms_subscriptions_total`).
- [ ] Run `task docs && task names && task check` and confirm exit 0.
- [ ] Commit: `docs: document unified GitHub standing, follow, presence and k3d multiplayer setup`
