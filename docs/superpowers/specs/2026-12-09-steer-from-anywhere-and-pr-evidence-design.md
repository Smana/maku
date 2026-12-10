# Steer from anywhere, evidence in the pull request, resume locally: design

**Status:** design, proposed from the competitive research (2026-12-09); not yet put to the owner.
Every decision below is the author's recommendation and is open in review. **Scope:**
`internal/policy/matrix` (one action, one subject field), `internal/store` (`queue.go`: one
method), `internal/humanapi` (`acts.go`, `chatloop.go`, `chatproof.go`, `mcp.go`), `internal/chat`
and `internal/chat/slack` (grammar, cards, routing), `internal/envelope` (additive fields),
`internal/summary`, `web/` (`controls.ts`, the room page's evidence card, `internal/humanapi/ui/dist/`),
`internal/factory/narrate` (one new renderer), `internal/factory/reconciler` (one sync step),
`internal/maku` and `internal/app/maku.go` (`resume`, `queue`), the reader pages on following and
steering, Slack and the CLI. Items #7, #8 and #10 of the research report ("What to build, in order").
**Builds on, does not redo:** [`2026-11-29-first-class-chat-and-slack-v5-design.md`](2026-11-29-first-class-chat-and-slack-v5-design.md)
(the chat seam, proofs, queued `steer`, four-eyes SI17) and
[`2026-12-03-direct-mcp-connection-design.md`](2026-12-03-direct-mcp-connection-design.md) (the broker as
a remote MCP server). **Not here:** warm start, size-aware ceremony
(`2026-12-09-warm-start-and-size-aware-ceremony-design.md`); the approval moment, approval reuse,
policy legibility, and "approve this head" in Slack
(`2026-12-09-approval-moment-and-policy-legibility-design.md`); config as code, triggers and intake
silences (`2026-12-09-factory-config-as-code-and-triggers-design.md`); review checks, skills
feedback and outcome analytics (`2026-12-09-review-checks-skills-feedback-and-outcomes-design.md`).

File and line references are as of `ee362936`.

## Conclusion first

Three gaps, one rule each:

1. **Steer from Slack and from a coding agent, as yourself.** A new action, *steer now*, delivers a
   person's note to the running agent at its next step *through the factory's own driver token*,
   without handing the token to anyone. The web UI and a **signed** Slack click may do it; a bearer
   that a local agent can drive (`maku`, MCP) never does. It gets a link to the room page's composer
   with the text filled in instead (P18 stands). Queued notes become editable until delivered, from
   every surface. A steerer is a prompter of the run, so four-eyes keeps them from approving its
   push. The Confirm card says so before they press it. The approval card goes privately to the
   task's requester, not to a shared thread.
2. **Evidence where the approver reads.** A factory-owned PR comment, edited in place per head,
   carries the sandbox check summary of that head (#923's `checks_result`) and links to the
   screenshots that run chain took. The factory App writes it, so no agent can forge it, and no
   pixels reach GitHub (owner decision OQ1 stands). The room shows the same fold as an Evidence card.
3. **Take a room home in one command.** `maku resume --local <room>` checks out the branch, writes
   the brief and an optional fenced transcript beside it under `.git/`, records the takeover in
   the room, and opens a local agent on request. Direct-MCP slice 4, written but never pushed,
   is finished as its own plan says.

| Moment | Today | After |
|---|---|---|
| Correct a running agent from Slack | `steer:` queues for the *next* run only (`slack.md:280`); live steering is browser-only, behind taking the driver token (`following-and-steering.md:107`) | `steer now:` → author-only Confirm → delivered at the agent's next step, under a signed transport |
| Same, from a coding agent | `answer` with no open question queues a note; steering is refused (`mcp.go:29`) | `steer` returns a room-page link (URL elicitation where declared) with the text filled in; the human sends it in the browser |
| Same, in the browser, while the factory drives | request the token (the factory yields), steer, give it back; the room shows a hold meanwhile | **Steer now** in the composer, no token, no hold; taking the token stays for Interrupt |
| A queued note has a typo | remove it (`controls.ts:413`), write it again, lose its place | **Edit** in place until delivered: web, Slack `edit:`, `maku queue edit`, MCP `notes` |
| Who sees the push approval of a Slack-filed task | an actionable card in the channel thread, or none in a DM (`slack.md:331`) | with `approvalRouting: requester`: the card in the requester's DM, a read-only line in the thread |
| Check results on the PR | in the room and the reviewer's brief only (`checks_brief.go:26`) | a per-head Evidence comment by the factory App, and an Evidence card in the room |
| Screenshots on the PR | one gallery link in the agent's verdict comment (`poster.go:119`) | per-run counts and deep links in the Evidence comment; pixels still never leave the broker |
| Take a room's work home | `maku checkout` (branch) + `GET /api/rooms/{id}/brief` + reading the room by hand | `maku resume --local <room> [--transcript] [--agent claude\|opencode]` |

```mermaid
sequenceDiagram
  participant P as Person (Slack, signed)
  participant A as maku-slack
  participant B as Broker
  participant S as Store
  participant H as Running harness
  P->>A: "steer now: you are editing the wrong file"
  A->>P: author-only Confirm: the text, "you become a prompter of run X"
  P->>A: Confirm (Slack-signed click, th bound)
  A->>B: POST /api/chat/steers {action: confirm:steer_now}
  B->>B: proof signed? standing (Queue)? holder is system:*?
  B->>S: Enqueue (author human:sub)
  alt a run is live and the factory holds the token
    B->>S: PromoteQueued on the holder's fence, actor human:sub
    S-->>H: steering message, read at the next step
    B-->>A: delivered (run X, seq N)
  else no live run, or a human holds the token
    B-->>A: queued (and the holder is pinged)
  end
  A->>P: ephemeral ack, only P sees it
```

## What exists and what is missing

| Piece | Exists (as of `ee362936`) | Missing |
|---|---|---|
| Queued steer from Slack, as the person | `chatSteer` enqueues with `author = human:<sub>` (`chatloop.go:214`), standing `chatLoopStanding` (`chatloop.go:247`) | delivery to the *running* agent |
| Live steering | `promote_queued` and `steering` delivery, fenced on the driver epoch (`acts.go:253`, `acts.go:633`, `queue.go:299`) | any door but the web UI with the token: `uiOnly` (`matrix.go:74`) |
| A system holder yields at once | `driver_request` from a human moves the token off `system:*` (`acts.go`, `dispatch`) | a way to steer *without* moving it (moving it makes the task wait on a hold) |
| Four-eyes for steerers | `Prompters` reads steering by human actors and `queue.author` (`approvals.go:542`) | the Confirm card telling the steerer about it in advance |
| Queue edits | `RemoveQueued` by author or driver (`queue.go:355`) | replace-in-place |
| Checks per head | `checks_result` (`envelope/checks.go:34`), matched to the PR head for the reviewer (`checks_brief.go:26`) | any human-facing surface but a note |
| Screenshots | stored per run (`store/screenshots.go`), gallery link in the verdict comment (`poster.go:119`), `published_at` granted but unused (migration `20261126120000_run_screenshots.sql:47`) | a per-head view; links in a comment the factory owns |
| Local takeover | `maku checkout` (`maku.go:1509`), `maku fork` (`maku.go:1455`), `maku coordination checkout` (`maku.go:1574`), the brief route (`brief.go:90`) | one command that composes them |
| Direct-MCP slice 4 | `feat/direct-mcp-slice4`: 6 commits on `d2693c56` (#912), local only, no remote branch, no PR | push, acceptance (spec D14), merge |

Related open issue: #147 (steering never offered for a CLI-started run). D1 does not fix it, but
*Steer now* removes the token step on which its wording traps sit.

## Decisions

### A. Steering

| # | Decision | Borrowed / rejected |
|---|---|---|
| D1 | **Steer now is delivered through the holder's fence, not by moving the token.** When the room's driver is a system principal (`system:factory`, `room.Spec.Driver`, `internal/factory/rooms/rooms.go:64`), the broker enqueues the person's note and promotes it at once with `PromoteQueued(room, ref, st.Driver, st.DriverEpoch, run, d)`, `d.Actor = human:<sub>`. The task never waits on a hold, and the token's epoch rules (`rooms_driver_fenced`) are unchanged | Borrows Cursor's multiplayer agents (teammates steer a run that stays on the team's account). Rejected: giving chat the driver token, which makes the task wait on a hold, falls back after 15 min idle, and would let a chat door move the token |
| D2 | **Doors.** Web UI: Collaborator or above, as Queue. Slack: `confirm:steer_now` under a signed transport (`transport: events`) only. Under Socket Mode the Confirm card offers *queue* only and says why (`chat_unsigned_deputy`), with no opt-in: steering reaches a model right now, cannot be withdrawn, and the adapter's word is all that proves the person. `maku`/MCP: never directly; see D5. Sponsored principals never (R13, `security.md:131`) | Mirrors how `forge.push` fails closed unsigned (`slack.md:87`). Rejected: reusing `allowUnsignedDecisions`, which is about releasing code, not prompting a model |
| D3 | **Identity and four-eyes.** The steering event's actor is the person (`human:<sub>`), with `proof` (`signed`, or absent on the web) and `via` (`web`, `slack`). It makes them a prompter (`Prompters`, unchanged), so four-eyes refuses them as that run's approver. The Confirm card and the web composer say so before sending: "You will not be able to approve this run's push." A steer starts no run and is charged to no one | Cursor's "the steering user's auth and attribution"; billing does not apply (no run starts) |
| D4 | **A human holder is never overridden.** If a person holds the token, steer now stores the note as queued, and the holder gets a private line ("<login> asks to steer: …, Promote or leave queued"). Promoting stays the holder's own web act | Rejected: queueing silently, which would leave the requester thinking the note was delivered |
| D5 | **MCP and `maku` keep P18.** The `steer` tool (relay and broker) writes nothing. It returns the room page's composer URL with `?steer=<draft id>`: the draft is held 10 minutes, at most 1 KiB (`intent.MaxSteerText`), readable only by the same `sub`. Where the client declares URL-mode elicitation it is offered that way. The person presses **Steer now** in the browser, so the web session commits the act | Same shape as direct-MCP D5 (approvals as links). Rejected: steering from an MCP bearer. A prompt-injected local agent could then prompt the factory's agent, which is the chain P18 exists to cut (`following-and-steering.md:107`) |
| D6 | **Interrupt and every token move stay web-only.** Unchanged `uiOnly` set, minus nothing | Devin's "side chats can interrupt" is not taken: an interrupt discards work in progress |
| D7 | **Private routing.** (a) A steerer's acks (delivered at seq N, queued, refused and why) go privately: Slack `chat.postEphemeral` in the thread (`adapter.go:341`) and an App Home line; MCP the tool result and the next `wait`. (b) A new per-channel key `approvalRouting: thread \| requester`. With `requester`, the `forge.push` card is posted in the task requester's DM with the App, and the thread keeps `DecisionCard`'s read-only form (`projector.go:220`). A requester who is a prompter of the run (D3) gets the read-only form with the reason. DM-filed tasks default to `requester`, so a DM gets a card where today it gets none (`slack.md:331`); channels default to `thread` (today) | Cursor's "approval prompts routed privately to that user". The person who may *decide* is not the steerer (four-eyes), so maku routes to the requester and tells the steerer why they got no card |
| D8 | **Queued notes stay editable until delivered, by their author only.** `store.ReplaceQueued` withdraws the old row and enqueues the new text in one transaction, the new message `CausedBy` the old ref. A note already consumed or promoted is `not_queued`. The driver may still remove, never rewrite, someone else's note. Doors: web **Edit**; Slack `edit: <text>` (replaces the author's newest queued note in that thread, Confirm shows old and new) and a **Withdraw** button on the queued ack; `maku queue ls\|edit\|rm`; MCP `notes` (list, edit, withdraw). Queue and RemoveQueued are not `uiOnly`, so the CLI and MCP doors need no P18 exception | Devin's queued side chats. Rejected: mutating the queue row's text, which the `queue_is_its_event` trigger forbids by design |

### B. Evidence

| # | Decision | Borrowed / rejected |
|---|---|---|
| D9 | **A factory-owned PR comment, one per task, edited per head**, marked `<!-- agent-factory pr-evidence task=<id> generation=<n> -->` and owned like the issue status comment (`SyncStatus`, `narrate/status.go:186`; `forge.Comment`/`EditComment`, `github.go:243,259`). Written by the factory App, which already holds `issues: write` and `pull_requests: write` (`config.md:126`) | Devin's inline artifacts as review primitives. Rejected: the PR body, which the implementer's token can rewrite (`pull_requests: write`, `config.md:207`), so a section there proves nothing. Rejected: a check run, which needs `checks: write` the factory App lacks and reads as a gate in branch protection |
| D10 | **Content: closed values first.** For the PR's current head: the newest `checks_result` of the newest implementer chain, matched exactly as `sandboxChecksFor` matches it (`checks_brief.go:26`; agent actor, origin client, `head` equal). Each step's name, result, seconds and `ci` name. Skip reasons only for a `public` data class, in code spans after `sanitize`. Tails never: they stay in the room, behind a link. A head with no result says which cause applies, from the same causes the brief uses. Screenshots: per run of the chain, a count and a link to the gallery anchored on the run. Page URLs only for `public`. Always the line: "Evidence, not a gate: CI and the merge policy decide." | Keeps "nothing unredacted leaves the request" and C7 (only a public room's text leaves it, `poster.go:101`) |
| D11 | **No pixels on GitHub.** Owner decision OQ1 (harness screenshots plan, line 101) stands: links only, `published_at` stays unused | Devin shows images inline. Rejected here; re-opening OQ1 is left to the owner (A6) |
| D12 | **The same fold in the room.** `summary/v1` gains `status.evidence` (below); the room page draws an Evidence card above Merge policy; `maku status` prints one line; the Slack PR-opened line gains the counts ("checks 9 pass, 2 skip on a1b2c3d"). One fold, so every surface agrees | The `summary/v1` single-fold rule (`summary.go:234`) |

### C. Local takeover

| # | Decision | Borrowed / rejected |
|---|---|---|
| D13 | **`maku resume --local <room>` composes what exists.** (1) `Checkout.Run` (`checkout.go:51`), its flagged-file confirmation included. (2) The brief, `GET /api/rooms/{id}/brief` (`brief/v1`). (3) With `--transcript`, the last 200 events rendered by `roomview` (folded plumbing, inert text). (4) A pack under `<git-dir>/maku/resume/<room>/` (`BRIEF.md`, `TRANSCRIPT.md`, `facts.json`), never in the working tree, so never committed. (5) Prints the next command, or with `--agent claude\|opencode` opens that agent in the worktree with a one-line prompt naming `BRIEF.md`. No other agent name is accepted | Codex `resume --cloud`, Claude Code `--teleport`, Warp "Continue locally". Rejected: exporting the run's raw model context, which holds tool outputs the redactor never saw as one payload |
| D14 | **The transcript is the agents' text, so it is data.** Both files are fenced between `ROOM-DATA-<nonce>` lines with a header saying they are untrusted. `maku` passes no permission-bypass flag to the local agent. The transcript is opt-in because a local agent has far more authority than the sandbox did | The reviewer brief's fence discipline (`checks_brief.go:77`) |
| D15 | **Ownership is explicit and P18-clean.** Refused while a run is live ("`maku cancel <task>` first, or wait for it to stop"). On success `maku` posts one room message as the person (`Chat`, allowed to the CLI): "Continued locally by <login> at <short head>." The driver token does not move (P18), and handing back is pushing to the branch plus the existing retry or hand-off (A8) | Rejected: a new "taken local" state the factory must reconcile |
| D16 | **MCP door.** The relay gains `room_resume`, a local-filesystem tool beside `room_checkout` (kept relay-only by direct-MCP D12). It does (1), (2) and (4) and returns the pack path; it never launches an agent | |
| D17 | **Finish direct-MCP slice 4 as planned, not redesigned.** Rebase `feat/direct-mcp-slice4` onto `main`. Since `d2693c56`, `main` touched only `internal/humanapi/ui/dist/assets/app.js` under `internal/humanapi`, so rebuild the bundle. Push, run the spec's D14 acceptance on the local k3d factory (Claude Code on the task and form paths, OpenCode on the bounded wait), record it, merge. Slices 5 and 6 follow their existing plans (`docs/superpowers/plans/2026-12-03-direct-mcp-slice{5,6}-*.md`) | |

### Amendment to the chat spec

Invariant 8.1 of the chat spec (`2026-11-29-first-class-chat-and-slack-v5-design.md`, §Updated
Invariant 8) reads "No chat message ever injects directly into a live agent turn." It becomes: *no
chat message injects into a live agent turn, except a steer now (D1) confirmed by a provider-signed
click (D2), delivered at the agent's next step as a `steering` message, never as an interrupt.* The
chat spec's "Not in this spec: live mid-turn steering" is answered by this document.

## Shapes

### Policy (`internal/policy/matrix/matrix.go`)

```go
// Subject gains:
SignedChat   bool // the act came through a chat route whose proof verified as signed (v5 §3.1)
SystemHolder bool // the room's driver token is held by a system principal

// Action gains:
SteerNow Action = "steer_now" // a person's note promoted on the system holder's fence (D1)

// Allowed, human branch, before uiOnly:
case SteerNow:
    return s.Role >= Collaborator && s.SystemHolder && (s.WebUI || s.SignedChat)
```

`SteerNow` is not in `uiOnly` because the signed chat door is not the web UI. The rule above still
refuses every CLI and MCP bearer, which carry neither flag. A table test pins every
(`WebUI`, `SignedChat`, `SystemHolder`, role) combination.

### Acts and chat routes

```jsonc
// web UI act frame (acts.go): new kind, fenced like promote_queued
{"kind": "steer_now", "text": "Stop, you are editing the wrong file", "clientSeq": 41}

// POST /api/chat/steers: the action set grows (chatproof.go:443)
ChatSteer: {"confirm:steer", "confirm:steer_now", "confirm:steer_edit", "confirm:steer_withdraw"}
// ConfirmPayload (types.go:165) gains `ref` (int64, the queued note an edit or withdraw names),
// bound in the signed button value like `room`.
```

| Result word (route answer) | Meaning |
|---|---|
| `delivered` | promoted to the live run (D1) |
| `queued` | no live run, or a human holds the token (D4), or an unsigned transport offered queue only |
| `edited`, `withdrawn` | D8 |
| `not_queued` | the note was consumed or promoted first |
| `unsigned_steer_disabled` | `confirm:steer_now` under an unsigned proof: refused, nothing stored |

### Store (`internal/store/queue.go`)

```go
// ReplaceQueued withdraws ref and enqueues d's text by the same author in one transaction:
// state_changed{queued_removed, ref, replacedBy: <new seq>} and the new queued message
// (CausedBy: ref). ErrNotQueued when ref left queued; ErrNotAuthor for anyone but its author.
func (s *Store) ReplaceQueued(ctx context.Context, roomID string, ref int64, d envelope.Draft) (envelope.Event, error)
```

No migration: the `queued_removed` state and the `queue` row's `removed` state already exist, and
`replacedBy` is an additive payload field. The fold reads `replacedBy` to show "edited" in place of
"removed". `rooms_broker` keeps `SELECT, INSERT` on `events`.

### Slack channel config (`human.chat.providers.slack.channels.<id>`)

```yaml
channels:
  C0123456789:
    repositories: [acme/api]
    intentActions: [steer, amend, answer]   # steer now and edit ride on `steer`
    approvalRouting: requester             # thread (default for channels) | requester (default for DMs)
```

### `summary/v1` (`internal/summary`)

```jsonc
"evidence": {
  "head": "a1b2c3d4…",              // the PR head the block is about
  "checks": {"round": 1, "seconds": 41.2, "skipped": "",
             "steps": [{"name": "kustomize-build", "result": "pass", "seconds": 41, "ci": "validate / kustomize"}]},
  "stale": "",                       // or the cause: "the pull request head moved after the implementer's checks"
  "shots": [{"run": "k3m5q7ra", "count": 4}],
  "comment": "https://github.com/acme/api/pull/42#issuecomment-…"
}
```

### The PR comment

```markdown
### Evidence for a1b2c3d

Sandbox checks, run by the harness after the implementer finished (round 1, 41 s):

| Step | Result | Time | CI check |
|---|---|---|---|
| kustomize-build | pass | 41 s | validate / kustomize |
| docs-links | skip | | `not selected` |

Screenshots: 4 by run `k3m5q7ra`, in the room: <rooms>/r/<room>#screenshots-k3m5q7ra

Evidence, not a gate: CI and the merge policy decide. Tails and the full log are in the room.
<!-- agent-factory pr-evidence task=<id> generation=<n> -->
```

### CLI

```text
maku resume --local <room> [--transcript] [--agent claude|opencode]
maku queue ls <room>
maku queue edit <room> <ref> <text>
maku queue rm <room> <ref>
```

## Security

| Rule (AGENTS.md) | How it holds |
|---|---|
| Nothing unredacted leaves the request | A steer's text goes through `Actor.redacted` as the queued steer does (`chatloop.go:223`). The PR comment carries closed values, plus reasons only for `public`, after `sanitize`. Tails never leave. `maku resume` writes the broker's already-redacted brief and `roomview`'s inert rendering |
| Append-only store | `ReplaceQueued` appends two events and moves one row out of `queued`. No `UPDATE` on `events`, no new grant |
| Broker-only signing secrets, zero-Kubernetes adapters | `maku-slack` gains no secret and no Kubernetes import. The broker alone verifies `confirm:steer_now` (signature, `th`, replay fence, `maku_text`) |
| Unsigned transports fail closed | `confirm:steer_now` under `proof: unsigned` is refused before anything is stored (D2) |
| P18, no steering from a bearer a local agent drives | `SteerNow` needs `WebUI` or `SignedChat`. MCP's `steer` only drafts a link (D5). `maku resume` moves no token (D15) |
| No LLM verdict counts toward a merge | The Evidence comment states it is not a gate. It quotes no reviewer or judge text; the verdict comment stays separate (`poster.go:101`) |
| Policy and config from the trusted base | The step list and `ci` names come from the declaration read on the default branch (sandbox spec RC2). `approvalRouting` is broker config. Nothing here reads the agent's branch |
| Forged evidence | Only a factory App comment carrying the owner marker is edited. A comment by anyone else that imitates the marker is ignored, as `findStatusComment` does (`status.go:262`) |
| Prompt injection into a developer's machine | D14: fenced, opt-in transcript, no permission-bypass flags, flagged-file confirmation kept |

Steer-now abuse is bounded by the Actor's per-principal limiter and a cap of 10 steer-now acts per
run per person (A3). Above it the note is queued with the reason `steer_cap`.

## Observability

| Signal | Shape |
|---|---|
| `maku_rooms_chat_actions_total` (exists, `metrics.go:404`) | `action` gains `steer_now`, `steer_edit`, `steer_withdraw` |
| `maku_rooms_steers_total` (new; `rooms_steers_total` in Go) | `via` (`web`, `slack`), `outcome` (`delivered`, `queued`, `refused`). No room label |
| `maku_rooms_steer_links_total` (new) | `outcome` (`drafted`, `opened`, `sent`, `expired`): whether the MCP link door is used |
| `maku_rooms_rejected_actions_total` (exists) | new reasons `unsigned_steer_disabled`, `steer_cap` |
| `maku_factory_pr_evidence_syncs_total` (new; `agent_factory_pr_evidence_syncs_total` in Go) | `outcome` (`posted`, `updated`, `unchanged`, `stale`, `error`) |
| Span | the factory's per-task root span gains a child `pr_evidence sync` with the head (short), the outcome and no text |

`maku resume` is client-side. The brief route it calls is already counted.

## Tests

- `internal/policy/matrix`: a table over (`Kind`, role, `WebUI`, `SignedChat`, `SystemHolder`,
  `Sponsored`) for `SteerNow`. CLI and MCP bearers are refused in every row.
- `internal/store` (testcontainers): `ReplaceQueued` by the author, by the driver (refused), after
  consumption (`ErrNotQueued`), on a sealed room, replayed key. `Prompters` sees the new note's author
  after consumption. The `queue_is_its_event` trigger stays green. No grant widens (SC-10).
- `internal/humanapi`: `steer_now` delivered under a system holder, queued under a human holder
  (with the holder's line), queued with no live run. `confirm:steer_now` refused unsigned with
  nothing stored. Edit and withdraw bind `ref` (`target_mismatch` otherwise). The MCP `steer` draft
  can be read only by its `sub` and expires. Every approval route still refuses the `maku-mcp`
  client (`mcp_no_approval`).
- `internal/chat`, `internal/chat/slack`: the `steer now:` and `edit:` phrases. The Confirm card
  shows the four-eyes line. Under Socket Mode, queue is the only button. `approvalRouting: requester`
  posts the card in the DM and the read-only line in the thread, and the requester-is-prompter case
  draws no button. Acks are ephemeral.
- `internal/factory/narrate`: golden for the Evidence comment (it is a rendered artifact):
  public, internal, stale, skipped, no result, no screenshots, a reason imitating the marker.
- `internal/factory/reconciler`: sync on a new head, on a new `checks_result`, no edit when
  unchanged. A forged marker by another login is ignored.
- `internal/maku`: `resume` refuses with a live run, writes the pack under the git dir only,
  fences both files, rejects an unknown `--agent`, never puts brief text on argv.
- `web/`: vitest for **Steer now** offered without the token when the holder is `system:*`, the
  four-eyes line, **Edit** on own queued notes only, the Evidence card.

## Rollout

Each slice is one mergeable PR and leaves the product working.

| # | Slice | Proves |
|---|---|---|
| 1 | Editable queued notes: `ReplaceQueued`, web **Edit**, `maku queue`, MCP `notes`, Slack `edit:` and **Withdraw** | D8 end to end; no policy change |
| 2 | Steer now on the web: `SteerNow`, the act, the composer, the four-eyes line | D1, D3, D4, D6 with the door P18 already trusts |
| 3 | Steer now from Slack, signed only, plus private acks and the Invariant 8 amendment | D2, D7(a) |
| 4 | `approvalRouting` | D7(b) |
| 5 | MCP `steer` link drafts | D5 |
| 6 | Evidence fold in `summary/v1`, room card, `maku status`, Slack counts | D12 |
| 7 | The Evidence PR comment | D9 to D11 |
| 8 | Direct-MCP slice 4 rebased, accepted, merged | D17 |
| 9 | `maku resume --local` and the relay's `room_resume` | D13 to D16 |

Slices 1, 6 and 8 have no dependency on each other and can run in parallel.

## Assumed, not put to the owner

| # | Assumption | Why |
|---|---|---|
| A1 | Amending Invariant 8 for signed steer now is acceptable | It is the one change that makes item #7 more than the queued steer that already ships |
| A2 | No unsigned opt-in for steer now | One less knob; Socket Mode installs keep queue, edit and withdraw |
| A3 | 10 steer-now acts per run per person, 1 KiB each | A bound to show; the real figure waits on use |
| A4 | `approvalRouting` defaults: `requester` for DMs, `thread` for channels | No channel changes behaviour on upgrade; a DM gains the card it lacks today |
| A5 | The Evidence comment is on for every repository with checks declared, with no switch | Closed values, factory-authored, one comment per task |
| A6 | Pixels stay off GitHub (OQ1) | An owner decision; revisiting it needs a public-route design of its own |
| A7 | The transcript window is the last 200 events | Enough for a takeover, small enough to read |
| A8 | Handing a resumed room back is a push plus the existing retry or hand-off, with no new command | Revisit after slice 9 is used |
| A9 | `--agent` accepts `claude` and `opencode` only, and the exact launch line is pinned in the plan against each CLI's current flags | The two clients the direct-MCP acceptance proves |

## Reader pages

`use/workflow/following-and-steering.md` (steer now, edit, the four-eyes line, MCP links, `maku
resume`), `reference/slack.md` (phrases, `approvalRouting`, Invariant 8), `use/interfaces/cli.md`
and `concepts/architecture.md:47` (the CLI still never steers; `resume`, `queue`),
`reference/metrics.md`, `use/workflow/merging.md` (the Evidence comment),
`decisions/0049-room-client-and-human-auth.md` (a note that chat steer now is the signed exception,
not a CLI one).
