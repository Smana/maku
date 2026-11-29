# First-Class Chat Phase 3 — Conversational Loop (`plan`/`split`/`steer`/`amend` & Live Tier-1 Intents)

> **For agentic workers:** Depends on Phase 1 and Phase 2 merged. Follow TDD strictly (failing test first, minimal implementation, `-race` pass, clean commit).

**Goal:** Complete Maku's first-class async conversational loop in chat: end-to-end `plan_review` (`approve`/`revise`/`split`) and `split_proposed` (`accept`/`decline`), queued next-run `steer` (SI8 + four-eyes SI17), spec `amend` (SI9 via `KindTaskAmended` + `brief.Build` + GitHub issue mirror), top-level DM/mention Tier-0 commands (`inbox`, `my tasks`, `help`), and live Tier-1 `intent_classify` graduation (fixing `retry_deeper` schema drift, private-repo classifier isolation, and non-author reply isolation).

**Architecture:**
- `internal/envelope` + `internal/brief` + `internal/factory/api`: additive `KindTaskAmended` message kind quoted inside the fenced untrusted-data section of every subsequent run's brief and mirrored onto the GitHub issue.
- `internal/humanapi`: broker endpoints `POST /api/chat/{plans,splits,steers,amends}` behind `ProofVerifier` + `textHash` binding + redaction + four-eyes, plus fixed `intent_classify` JSON schema and private-repo internal classifier route guard.
- `internal/chat`: two-tier conversational router (`commands.go` for top-level Tier-0; `router.go` for filed-thread Tier-0, state-aware capture, live Tier-1, author-only Confirm/Cancel cards) + `plan_review` / `split_proposed` cards in `projector.go`.

**Tech Stack:** Go 1.24+, stdlib `testing` + `httptest`.

**Spec:** [`docs/superpowers/specs/2026-11-29-first-class-chat-and-slack-v5-design.md`](../specs/2026-11-29-first-class-chat-and-slack-v5-design.md) (§2.2 classifier guard, §3.3, §4.2–§4.5, and the [Review amendments](../specs/2026-11-29-first-class-chat-and-slack-v5-design.md#review-amendments-2026-11-29); closes Bugs #2, #3, #5; satisfies AC5, AC8, AC9-classifier, AC11-router).

---

## Global Constraints

- **Invariant 8 (SS5) stays absolute:** `steer` writes `DeliveryQueued` for the *next* run's brief and **never** sends a live turn message to a running harness; `amend` writes `KindTaskAmended` (`DeliveryNone`).
- **Every write intent requires an explicit author-only Confirm click** (with `textHash` verified by broker in Events API mode); no free-text message ever executes a write directly.
- **Redaction first:** run `redact` on every `revise` note, `answer`, `steer`, and `amend` text before store append, factory forwarding, logging, or error return.
- **No `KindTaskAmended` or `steer` text in logs, traces, or metric labels.**
- **Four-eyes follows the words.** Whoever's text reaches a run is a prompter of that run: a steerer through the queue (SI17), an amender through `store.Prompters` (new in Task 2).
- **A signed click is single-use.** No route in this phase asks the adapter to retry a signed action after a downstream failure; the append is the commit point and what follows it is retried by the broker or reported.
- **The wire vocabulary is Phase 1's** (`confirm:<kind>`, `<kind>:<sub>`, the one value shape, `th` from `internal/intent`, the `maku_text` block). The adapter's counters are `slack_*`.
- **SPDX headers**, stdlib `testing` only, injectable clocks, `task lint`, `task check`, English conventional commits without trailers.

---

### Task 1: `KindTaskAmended`, `brief.Build` Quoting & Factory GitHub Amendment Mirror (SI9)

**Files:**
- Modify: `internal/envelope/payloads.go` (add `KindTaskAmended MessageKind = "task_amended"`, validate `Delivery == DeliveryNone` and bounded `Text` ≤ 2 KiB)
- Modify: `internal/envelope/payloads_test.go`
- Modify: `internal/brief/brief.go` (render chronological `KindTaskAmended` events inside `ROOM-DATA-<nonce>` fence under `"Task amendments since the task was filed:\n"`, bounded by `maxQuote`)
- Modify: `internal/brief/brief_test.go`
- Modify: `internal/factory/api/acts.go` (add `POST /v1/tasks/{task}/amends`: verify standing [the stop/retry rule of spec §2.4: maintainer, or `requestedBy` with `MayStart`, then `actLoginWrites`], redact text, post formatted amendment comment attributed to `@<github-login>` via `forge`, idempotent on the room event's `seq` the broker sends, return `200`; the comment of an unsigned-transport amend ends `via Slack (unverified transport)`)
- Modify: `web/src/chat.ts`, `web/src/render.ts`, `web/src/summary.ts` and their tests, `internal/summary`, `internal/roomview` (render a `task_amended` message as the human's change to the task; an unknown kind is never dropped), then rebuild `internal/humanapi/ui/dist/` (`task ui:check`)
- Modify: `internal/factory/api/server.go` (register `POST /v1/tasks/{task}/amends`)
- Modify: `internal/factory/api/acts_test.go`

- [ ] **Step 1: Write failing tests**
  - `TestMessagePayload_KindTaskAmendedValidation`: accepts `KindTaskAmended` with `DeliveryNone` and non-empty text ≤ 2 KiB; rejects `DeliverySteering` / `DeliveryQueued` / empty / oversized text.
  - `TestBriefBuild_IncludesTaskAmendmentsInsideNonceFence`: multiple `KindTaskAmended` events appear in chronological order between the two `ROOM-DATA-<nonce>` lines; truncation preserves newest amendments and points to `room_read`; existing handoff/verdict/queued tests remain green.
  - `TestFactoryAPI_AmendTaskMirrorsToGitHub`: authorized requester or maintainer mirrors redacted amendment comment to the task's GitHub issue; unredacted secret returns 400; unauthorized caller returns 403; sealed/terminal task returns 409; the same `seq` sent twice posts one comment.
  - A `web/` vitest case and a `summary` case: a `task_amended` message renders, attributed, in the room page and in `maku status`.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/envelope ./internal/brief ./internal/factory/api -run 'TestMessagePayload_KindTaskAmended|TestBriefBuild_IncludesTaskAmendments|TestFactoryAPI_AmendTask'`
- [ ] **Step 3: Implement `KindTaskAmended`, `brief.Build` amendment section, and factory `POST /v1/tasks/{task}/amends`**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/envelope/... ./internal/brief/... ./internal/factory/api/... ./internal/summary/... ./internal/roomview/... && task ui:test && task ui:check`
- [ ] **Step 5: Commit**
  `feat(brief): add KindTaskAmended event, brief quoting, and factory issue mirror`

---

### Task 2: Broker `/api/chat/{plans,splits,steers,amends}` Endpoints & SI17 Four-Eyes

**Files:**
- Modify: `internal/humanapi/chatacts.go` (add `chatPlan`, `chatSplit`, `chatSteer`, `chatAmend` behind `ProofVerifier` + `textHash` verification + redaction + `rooms_chat_actions_total`)
- Modify: `internal/humanapi/server.go` (register `POST /api/chat/plans`, `/api/chat/splits`, `/api/chat/steers`, `/api/chat/amends`)
- Modify: `internal/runrequest/tasks.go` (the factory client the broker's stop, retry and answer routes already use: add the `Plan`, `Split`, `Amend` forwarding methods over TLS `:8082`)
- Modify: `internal/store/approvals.go` (`Prompters`: a fourth source, the human actors of the room's `task_amended` messages appended before the run's approval was requested) and `internal/store` tests (testcontainers)
- Create: `internal/humanapi/chatloop_test.go`

- [ ] **Step 1: Write failing tests (`internal/humanapi/chatloop_test.go`)**
  - `TestChatPlan_ForwardsApproveReviseSplit`: verifies proof, enforces `textHash` on `revise`, forwards to factory `POST /v1/tasks/{task}/plans`, refuses secret in `revise` note.
  - `TestChatSplit_ForwardsAcceptDecline`: verifies proof, forwards to factory `POST /v1/tasks/{task}/splits`.
  - `TestChatSteer_AppendsQueuedMessageAndTriggersFourEyes` (SI8 + SI17): verifies proof + `textHash`, redacts text, enqueues the note through the store's queue insert, exactly as the room page's queue does (the `queue` row with `author = human:<sub>` and its `DeliveryQueued` message; never `DeliverySteering`, and never a bare message append, which nothing would quote), and verifies that the run which consumes the note has the steerer among its prompters, so a `forge.push` approval of that run by the same human is refused by four-eyes.
  - `TestChatAmend_AppendsKindTaskAmendedAndMirrorsIssue` (SI9): verifies proof + `textHash`, redacts text, appends `KindTaskAmended` to room log, and calls factory `POST /v1/tasks/{task}/amends` with the event's `seq`. A mirror that fails leaves the amendment appended and answers `ok` with the mirror reported as pending; the broker retries it a bounded number of times and never asks for the click again.
  - `TestStore_PromptersIncludeAmenders` (store): after a human's `task_amended`, that human is among the prompters of every later run of the room, and four-eyes refuses them as approver; a run whose approval was requested before the amendment is unaffected.
  - `TestChatLoop_PhaseGuards`: `plans` outside `plan_review`, `splits` outside `split_proposed` and a second answer to an answered pause are refused with a closed code and no side effect, on both transports (under Socket Mode this state check is what stands in for the replay fence).
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/humanapi -run 'TestChatPlan|TestChatSplit|TestChatSteer|TestChatAmend'`
- [ ] **Step 3: Implement routes, factory forwarding methods, and four-eyes prompter recording**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/humanapi/... ./internal/runrequest/... ./internal/store/...`
- [ ] **Step 5: Commit**
  `feat(broker): add proof-verified /api/chat/{plans,splits,steers,amends} routes`

---

### Task 3: Fix `intent_classify` Schema Drift & Private-Repo Classifier Guard

**Files:**
- Modify: `internal/intent/intent.go` (export canonical `AllIntents()` slice including `status`, `needs`, `changes`, `pr`, `stop`, `retry`, `retry_deeper`, `answer`, `plan_approve`, `plan_revise`, `plan_split`, `split_accept`, `split_decline`, `steer`, `amend`, `unknown`; the six `answer` / `plan_*` / `split_*` labels are new constants, not renames; SI4's span rule (`intent.Span`, unchanged: a non-span falls back to the whole reply) applies to all text-bearing intents: `answer`, `plan_revise`, `steer`, `amend`)
- Modify: `internal/intent/model.go` and `internal/intent/testdata/replies.jsonl` (the classifier prompt names the new labels and when each applies; the committed synthetic set gains rows for each, which CI runs model-free)
- Modify: `internal/intent/intent_test.go`
- Modify: `internal/humanapi/intentclassify.go` (build `intentClassifyOutput` JSON schema directly from `intent.AllIntents()` so it can never drift again [Bug #3b]; add the required `room` argument and the DM form of `channel` to `intentClassifySchema`, which today takes no room; enforce the private-repo guard from the `Room`'s own `spec.dataClass`, an unreadable room counting as internal: when the room is internal, use `InternalURL`/`InternalAPIKeyFile` exclusively, or return `{intent: "unknown", reason: "private_classifier_unavailable"}` with zero calls to public `URL`)
- Modify: `internal/humanapi/intentclassify_test.go`

- [ ] **Step 1: Write failing tests**
  - `TestIntent_SchemaMatchesAllIntents`: verifies every constant in `intent.AllIntents()` (including `retry_deeper`, `plan_*`, `split_*`, `steer`, `amend`) is accepted by `intentClassifyOutput` schema and `intent.Parse`.
  - `TestIntent_SpanRuleCoversSteerAmendAndPlanRevise`: text the model wrote that is not a contiguous span of the user's reply (case and whitespace folded) is discarded and the whole reply is used, for all four text-bearing labels (SI4, as `intent.Span` does today); the answer's `textHash` is over the text returned.
  - `TestIntentClassify_PhaseGatesNewLabels`: `plan_*` outside `plan_review`, `split_*` outside `split_proposed` and `answer` outside `needs_author` are answered `unknown`.
  - `TestIntentClassify_ShadowModeAndSamples`: under `human.chat.intents.mode: shadow` the answer carries `shadow: true`; an internal room's reply and a DM's reply are never stored as samples, whatever `collect` says.
  - `TestIntentClassify_PrivateRepoRequiresInternalRoute` (AC9): room on private repo with `InternalURL == ""` returns `unknown` + `private_classifier_unavailable` and records zero requests to public gateway; with `InternalURL` set, calls only `InternalURL`.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/intent ./internal/humanapi -run 'TestIntent|TestIntentClassify'`
- [ ] **Step 3: Implement schema sync, SI4 text-intent spans, and private-repo classifier guard**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/intent/... ./internal/humanapi/...`
- [ ] **Step 5: Commit**
  `fix(intent): sync intent_classify schema with all intents and guard private-repo routing`

---

### Task 4: Top-Level DM/Mention Tier-0 Commands (`inbox`, `my tasks`, `help`, `link`, `unlink`)

**Files:**
- Create: `internal/chat/commands.go` (deterministic parser & formatter for top-level DM / `@factory` messages: `link`, `unlink`, `help`, `inbox` / `needs me` / `what needs me`, `my tasks` / `tasks` / `status`)
- Create: `internal/chat/commands_test.go`

- [ ] **Step 1: Write failing tests (`internal/chat/commands_test.go`)**
  - `TestTopLevelCommands_BypassPlanner`: table-driven over `"link"`, `"unlink"`, `"help"`, `"inbox"`, `"needs me"`, `"my tasks"`, `"tasks"` (case/whitespace insensitive) — asserts zero calls to `handoff` planner.
  - `TestTopLevelCommands_InboxRendersNeedsWithLinks`: calls broker `needs_list` for linked user and formats pending `forge.push`, `plan_review`, `split_proposed`, `needs_author` with clickable thread + Room UI links; unlinked user gets friendly `link` prompt.
  - `TestTopLevelCommands_MyTasksRendersOpenRooms`: calls broker `rooms_list` filtered to user's open/recent rooms with phase, repo, PR link, and Room UI link.
  - Non-command messages (`"fix flaky test in api"`) return `matched=false` so they proceed into `handoff` planning.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/chat -run TestTopLevelCommands`
- [ ] **Step 3: Implement `internal/chat/commands.go`**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/chat/...`
- [ ] **Step 5: Commit**
  `feat(chat): add zero-LLM top-level DM and mention commands (inbox, my tasks, help)`

---

### Task 5: Filed-Thread Two-Tier Router, Author Isolation & Live Tier-1 Graduation

**Files:**
- Create: `internal/chat/router.go` (dispatches top-level vs filed-thread messages; implements strict author/reader isolation [Bug #5], state-aware capture when paused on `needs_author` or `plan_review`, filed-thread Tier-0 deterministic phrases [`status`, `pr`, `changes`, `needs`, `stop`, `cancel`, `retry`, `retry deeper`, `approve plan`, `split`, `accept split`, `decline split`, `steer: ...`, `amend: ...`], and live Tier-1 `intent_classify` graduation [Bug #3a]: the broker's `human.chat.intents.mode` is the authority (an answer marked `shadow: true` is recorded and never acted on), a channel's own `intents` and `intentActions` only narrow it, and a DM follows the broker's mode; posts author-only 10-min Confirm/Cancel card with `textHash` on every write intent)
- Create: `internal/chat/router_test.go`
- Modify: the adapter's recorder (the existing `slack_intents_total` family gains the `tier` and `intent` labels; it is the adapter's instrument, so nothing is added to the broker's `internal/metrics` set)

- [ ] **Step 1: Write failing tests (`internal/chat/router_test.go`)**
  - `TestRouter_NonAuthorReadOnlyOnly` (Bug #5): in a filed room thread owned by User A, linked reader User B saying `"status"` gets room status; User B saying `"stop"`, `"steer: x"`, or replying during `needs_author` does **not** post a confirm card and spends **zero** `intent_classify` calls.
  - `TestRouter_StateAwareCapture_NeedsAuthorAndPlanReview`: author replying `"use postgres 17"` while paused on `needs_author` posts Confirm/Cancel `answer` card with `textHash` (zero Tier-1 spend); author replying `"also update docs"` while paused on `plan_review` posts Confirm/Cancel `plan_revise` card with `textHash`.
  - `TestRouter_Tier1LiveGraduatesReadAndWrite` (Bug #3a): with `intents: on`, natural-language `"can you bump to a stronger model and try again?"` classified as `retry_deeper` (`confidence: 0.91`) posts author-only Confirm/Cancel card (does NOT drop as shadow); `"what's the PR link?"` classified as `pr` answers immediately; low-confidence or `unknown` posts concise help hint; a `shadow: true` answer, or a channel set to `intents: shadow`, preserves shadow-only recording; a channel set to `off` never asks the broker.
  - `TestRouter_ConfirmClickExecutesActionWithTextHash`: clicking Confirm dispatches to `/api/chat/{plans,splits,answers,stops,retries,steers,amends}` with `RawProof` and updates card to confirmed/refused state; clicking Cancel dismisses cleanly.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/chat -run TestRouter`
- [ ] **Step 3: Implement `internal/chat/router.go` and connect to `internal/chat/slack` event loop**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/chat/... ./internal/app/...`
- [ ] **Step 5: Commit**
  `feat(chat): implement two-tier thread router, author isolation, and live Tier-1 intents`

---

### Task 6: End-to-End `plan_review` & `split_proposed` Cards and Button Actions

**Files:**
- Modify: `internal/chat/projector.go` (project `task.state_changed` / `plan_review` and `split_proposed` webhook events into interactive cards with `[Approve plan]`, `[Revise (reply in thread)]`, `[Split]` and `[Accept split]`, `[Keep as one]` buttons carrying author/task-bound payloads)
- Modify: `internal/chat/slack/adapter.go` (render `plan_review` and `split_proposed` Block Kit cards cleanly, including concise plan summary / split child list + Room UI link)
- Modify: `internal/chat/projector_test.go`, `internal/chat/slack/adapter_test.go`

- [ ] **Step 1: Write failing tests**
  - `TestProjector_PlanReviewPostsInteractiveCard`: `plan_review` pause posts card with Approve/Split buttons and reply-to-revise hint; clicking Approve calls `POST /api/chat/plans` (`action: "approve"`).
  - `TestProjector_SplitProposedPostsInteractiveCard`: `split_proposed` pause renders proposed child slice titles with `[Accept split]` / `[Keep as one]`; clicking Accept calls `POST /api/chat/splits` (`action: "accept"`).
  - Verify non-author / non-maintainer clicking `[Approve plan]` or `[Accept split]` gets ephemeral refusal.
  - The buttons are `plan:approve`, `plan:split`, `split:accept`, `split:decline`, with values binding the room (the broker resolves the room's task itself); a restricted (internal) room's pause posts only the Room UI link, no plan summary and no child titles.
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/chat/... -run 'TestProjector_PlanReview|TestProjector_SplitProposed'`
- [ ] **Step 3: Implement `plan_review` and `split_proposed` card rendering and click dispatch**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/chat/... ./internal/app/...`
- [ ] **Step 5: Commit**
  `feat(chat): wire plan_review and split_proposed cards and actions end to end`

---

## Final Verification (Phase 3 Gate)

- [ ] Run full repository gate:
  ```bash
  task check
  ```
- [ ] Verify no live steering path exists anywhere in `internal/chat/` or `internal/humanapi/chat*` (`grep -n DeliverySteering internal/chat internal/humanapi/chat*` returns nothing).
- [ ] **Ship boundary:** Phase 3 completes the full first-class async conversational loop (`plan`, `split`, `answer`, `stop`, `retry`/`retry_deeper`, `steer`, `amend`, `forge.push`, `inbox`, `my tasks`, live Tier-1) across both Socket Mode and Events API.
