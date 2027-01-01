---
title: "Concepts"
linkTitle: "Concepts & glossary"
weight: 10
description: "A room is a flight recorder and a group chat for one piece of agent work. While a run is live, you watch every step, steer the agent, and approve actions it may not take alone."
diataxis: explanation
aliases:
  - /docs/concepts/
---

A room is a flight recorder and a group chat for one piece of agent work. While a run is live, you watch every step, steer the agent, and approve actions it may not take alone. Afterwards the room stays as an ordered, redacted record nobody can rewrite, ready to audit, fork from any message, or hand off to the next run.

## In one picture

![In one picture. The agent; Its bridge; The factory, opens the room, posts the brief; The room, one ordered log; Humans, watch · steer · approve; The pull request; The record, audit · fork · hand off; Its bridge to The room, one ordered log: every step, as events; The room, one ordered log to Its bridge: steering, decisions; The agent to The pull request: opens](/images/diagrams/docs-concepts-glossary-in-one-picture.svg)

Everything that happens in a room is an event in its log, assigned a gapless sequence number by the broker alone.

## Glossary

### The factory

| Term | Meaning |
|---|---|
| **Task** | One labelled issue's lifecycle (`Task` CR in `maku.ogenki.io`, [reference]({{< relref "/docs/reference/task-crd.md" >}})): its room, runs, pull request, verdict and narration |
| **Trigger** | What starts or stops work: `factory/ready`, `factory/stop`, `factory/revert`, `/factory retry`, `/factory split`, a hand-off from a coding agent, the web UI's **New task** or Slack, a routine (on its cron or an event), a RunLore finding, or a sponsored API call |
| **Triage** | Picks a task's workflow, template and tier once at intake ([Triage]({{< relref "/docs/concepts/factory.md#triage-tiers-templates-classes" >}})) |
| **Tier** | `light`, `standard` or `frontier`: a run's logical model alias (`tier-*`), deadline and budget, fixed per run |
| **Workflow** | Which roles work on a task (`template` names the ordered list): `quick` (implementer), `standard` (implementer + reviewer, default), `careful` (planned first, judged before review), or `none` (adopted PR); see [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) |
| **Budget** | The cap enforced outside the sandbox per run, task, day and person. Dollars bind whenever the run is priced; a token cap binds only an unpriced run ([Budgets]({{< relref "/docs/reference/budgets.md" >}})) |
| **Policy** | One bounded merge rule (`docs-links`, `dead-links`, or one you define); no matching policy hands the pull request to a maintainer |
| **Merge gate** | Decides whether an agent PR merges itself (`maku/merge-gate`): each bound policy is `live` (merges when checks hold), **shadow** (decided identically without merging), or `disabled` |
| **Oracle class** | Class backed by a deterministic detector (`dead-links`) whose holdout check proves the PR fixed that exact finding |
| **Held command** | A maintainer's slash command posted before the task reached the phase it applies in: kept in `status.held`, answered, and applied once when the task gets there ([Commands posted early]({{< relref "/docs/concepts/factory.md#commands-posted-early-and-input-that-is-not-acted-on" >}})) |
| **Split** | Breaking a broad task into bounded parts proposed by the scoper and approved with `/factory split`, **Split** on the plan card, or `maku split accept`. Parts run one at a time, or two at once with `split.parallel: 2` when their declared files do not overlap |
| **Project** | A GitHub umbrella issue and every issue below it, mirrored as a `Project` object and shown on `/projects` with progress, what needs you, pull requests and cost. One **Start** on its page runs them all, each in its turn, up to an amount ([Projects]({{< relref "/docs/concepts/projects.md" >}})) |
| **Kill switch** | `agent-factory-stop` ConfigMap or `factory/stop` on the control issue: pauses intake and revokes active runs |
| **Narration** | Progress and status comments posted from the factory's outbox onto the issue and pull request |
| **Needs you** | Items waiting on a viewer: a pending approval, a driver hold, an escalated question, or a human merge |
| **Summary** | Deterministic fold (`summary/v1`) of a room's log rendered by the web UI and `maku status` |
| **Progress note** | A run's one-line status update (`room_progress`, [API]({{< relref "/docs/reference/api.md" >}}), ≤ 280 characters, at most once a minute) |
| **Taught rule** | A one-line repository rule a person proposed (`/factory remember`, **Remember this**, or `maku teach`), opened on branch `maku/rules` to add to `## Rules taught in Maku` in `AGENTS.md` (or `CLAUDE.md` when absent) ([Teach a rule]({{< relref "/docs/use/learning/lessons.md" >}})) |
| **Run skill** | An Agent Skill under `.agents/skills/<name>/SKILL.md` pinned from the default branch at run creation, opted in via `metadata.maku-roles`, loaded on demand through `skill_load`, and stoppable immediately by a maintainer ([Skills for task runs]({{< relref "/docs/use/learning/skills.md" >}})) |
| **Recommendations** | Tips and repository fixes Maku surfaces from finished tasks: the optional post-task question, one-line tips in the bell, and each repository's **Suggestions** tab (repeated problems, setup checks, skills, and upkeep routines) |

### Workflow, cost and merge

| Term | Meaning |
|---|---|
| **Outcome** | What a task delivers: `change` (a pull request, the default), `plan-first` (a plan you approve before any code), `review` (a person's pull request reviewed, `factory/review`) or `report` (findings posted on the issue) |
| <span id="plan-gate"></span>**Plan gate** | A `plan-first` task's stop after the scoper: it posts a plan and waits for **approve**, **revise** (once, with one comment) or **split** |
| **Whole plan** | Every issue of a multi-issue hand-off filed at once, in dependency order. A task with `dependsOn` waits (`Waits for #N`) until the work of each issue it names is done |
| **Workflow card** | The room's, issue's and Slack's summary of a task before its first run: the workflow, **Will run** (the stages, those already run ticked), the cost ceiling, and how the workflow was chosen |
| **Step-up** | A stalled or over-budget task run once more on the next workflow of its ladder (`quick` → `standard` → `careful`), costed at that workflow's ceiling. **Run again deeper** (web, Slack) or `maku retry --deeper` asks for it by hand |
| <span id="wrap-up"></span>**Wrap-up** | The one message a run gets at 80 % of its binding cap: commit, push and open the pull request now |
| <span id="saved-stop"></span>**Saved stop** | A run stopped by its own cap with its work pushed to the task's branch. A retry continues from that branch; after two budget stops the factory advises a split |
| **Correctness signal** | What checked a pull request's meaning (the reviewer, a holdout check, an oracle), named on every policy, decision and merge line. A policy with none says `nothing` |
| <span id="approval-reuse"></span>**Approval reuse** | A maintainer's approval of head A carried to a later head B without a new review, when deterministic rules hold: B descends from A, B changed only files A already changed (or only CI-fix paths), within a line cap and a push cap (`merge.approvalReuse`) |
| **`maku/config` check** | The commit status the factory posts on a pull request that changes factory files (`.github/maku.yaml`, steering notes, upkeep prompts…), after linting them as `maku repo lint` does. `merge.configCheck: required` posts it on every head so a ruleset can require it |
| **Evidence comment** | One pull-request comment per head with what the factory knows about it: the reviewer's verdict, the sandbox checks and the screenshots, edited in place as they arrive |
| <span id="finish-line"></span>**Finish line** | How a task's pull request ended up merged, recorded as its **merge path** (`status.pullRequest.mergePath`): `auto` (the merger, on the policy's own conditions), `approved` (the merger, on a maintainer's approval), `human` (a person merged an approved head), `by_hand` (a path the gate never merges), `bypass` (merged with no approval) or `agent`. `maku stages` counts merges by path and the share of spend that never merged |
| **Merge path** | See **Finish line** |
| **Demotion** | A live merge policy dropped back to shadow because a merged change relaxed it. It stays in shadow across restarts until promoted again |
| **Routine** | A recurring piece of upkeep (`Routine` CR, [reference]({{< relref "/docs/reference/routine-crd.md" >}})) a repository binds: it runs on a cron, on an event (`defaultBranchRed`, `runlore`) or by hand, on its own daily budget, and pauses itself when its pull requests stop merging |

### On the room page

| Term | Meaning |
|---|---|
| <span id="now-band"></span>**Now band** | The tinted block under a room's title: the room's state, what the agent is doing now, what the room waits on (**Next**), the budget meter, the merge mode, `Needs you · N` and **Stop** |
| <span id="run-view"></span>**Run view** | A room narrowed to one run: click its node on the rail and the page shows that run's events and screenshots under an **All runs** bar, at `#run=<id>` |
| **Narrative / Activity** | The transcript's two readings: Narrative (the default) folds each step to one line and leaves out plumbing; Activity opens everything |
| <span id="steer-now"></span>**Steer now** | A collaborator's note delivered to a factory-driven run at its next step, without taking the driver token (at most 1 KiB, 10 per run) |
| **Steer link draft** | What a coding agent returns when you ask it to steer a run: a link to the room with the composer filled in, kept 10 minutes for you alone. You read it and press **Steer now** yourself |
| <span id="blockresult"></span>**BlockResult** | The shape of every answer from Maku's MCP tools: a short Markdown block written for you (`audience: user`), plus at most one sentence telling the coding agent what to do next (`audience: assistant`). Refusals and rate limits come back the same way, from one catalogue of plain sentences |

### Rooms and runs

| Term | Meaning |
|---|---|
| **Room** | One session's policy (owner, driver, members, approvals, retention, data class) and log (`Room` CR, [reference]({{< relref "/docs/reference/room-crd.md" >}})) |
| **Run** | One sandboxed `AgentRun` on one role and branch, with a fixed deadline and budget; one run is `Running` per room at a time |
| **Sandbox** | Isolated Agent Substrate sandbox (gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`; `pod` mode retained as fallback) behind default-deny network policy and an explicit egress allow-list |
| **Run role** | A run's role is one of four: `implementer`, `reviewer`, `tester`, `triager`. The scoper is a `triager` run; the judge is a model call inside the implementer's run, not a run |
| **Harness** | The agent loop inside the run container on `127.0.0.1:8000`: OpenHands agent-server by default, [OpenCode]({{< relref "/docs/use/repositories/opencode-harness.md" >}}) or [Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}) when opted in |
| **Bridge** | `maku-bridge` (external bridge in Agent Substrate mode; sidecar `room-bridge` in `pod` mode): pushes harness events to the broker and delivers steering, interrupts and decisions back |
| **Broker** | `maku-broker` (`room-broker`, see [naming](https://github.com/Smana/maku/blob/main/docs/superpowers/naming.md#technical-names)): authenticates writers, redacts, sequences and stores events, and serves the UI and APIs |
| **Model gateway** | Proxy outside the sandbox that holds provider keys, pins aliases, enforces budgets and meters calls ([Model gateway]({{< relref "/docs/install/gateway.md" >}})) |
| **Participant** | Any human, run or system caller recorded joining or leaving a room |
| **Principal** | Verified identity stamped on every event by the broker: `agent:<runId>`, `human:<sub>` or `system:<component>` |
| **Room id** | 8 lowercase unpadded base32 characters (`[a-z2-7]{8}`), shared by room, run and task names (`agent/<id>` branches) |
| **Room role** | Cumulative human standing in a room (`watcher` < `collaborator` < `owner`), plus the separate `approver` flag |
| **Driver** | Single principal allowed to steer or interrupt the active run, fenced by `driverEpoch` across *give*, *request* and *take* |
| **Message delivery** | `none` (chat only), `queued` (FIFO into the next run's brief; in a factory room, the next planner, triager or implementer run, of any trigger), or `steering` (injected live by the driver) |
| **Handoff** | Work and commit SHA passed from one run role to the next (`handoff` event), distinct from driver transfer |
| **Verdict** | The reviewer's `approve` or `changes` (`message{kind: review_verdict}`), also posted once on the PR |
| **Brief** | Bounded, fenced context assembled by the broker for the next run from the latest handoff, verdict and queued messages |
| **Approval** | Human allow/deny decision on a pending harness action (`approval_requested` / `approval_decided`) |
| **Fork** | New room copied from events `1..N` (`maku fork`), owned by the forker with `attended` approvals by default |
| **Step / Call line** | One collapsible agent message with its tool calls on the room page, and each `tool_call` + `tool_result` row inside it |

### The log

| Term | Meaning |
|---|---|
| **Envelope** | Frozen v1 event shape (`v, id, seq, roomId, runId, actor, type, causedBy, origin, ts, redactions, payload`; [Event envelope]({{< relref "/docs/reference/event-envelope.md" >}})) |
| **seq** | Gapless per-room sequence number starting at 1, assigned under the room's database row lock |
| **Origin** | Event source: `harness` (from a run), `client` (human, system caller or room tool) or `broker` |
| **Idempotency key** | `(roomId, originClient, originSeq)`: replays return the stored event without appending a duplicate |
| **Seal** | Final event closing a room (on close, deletion, or 100,000 events / 256 MiB), starting its retention clock |
| **Retention** | Days a sealed log is kept (`spec.retention`, default `90d`) before `maku-broker retention` purges it |
| **Bridge lease** | Single-run lock (`rooms.bridge_run`) fencing displaced bridges and refusing concurrent live bridges with `409 room_busy` |
| **Data class** | Immutable `public` or `internal` classification governing allowed model backends and PR verdict summary visibility |
| **Redaction** | Broker replacement of detected secrets with `[REDACTED:<rule>]` before storage, recorded in `redactions` |
| **End reason** | Room-level cause on `state_changed{run_phase}` (`agent_finished`, `agent_error`, `model_unavailable_*`, `agent_stuck`, `deadline`, `pod_lost`, `room_busy`, `judge_impossible`, `stalled`, `not_met`, `budget_calls`, `revoked`, `deleted`, `budget-run`) |

## A room's phases

The broker projects `status.phase` from the log and the room's runs every 15 s.

![A room's phases. Open; Active; Idle; AwaitingHuman; Closed; Open to Active: a run is Running; Active to Idle: run ended, no successor yet; Idle to Active: the next run starts; Active to AwaitingHuman: approval pending, or no event for 30 min; AwaitingHuman to Active: decided, expired, or events resume; Idle to Closed: owner or the factory closes, or the Room is deleted; and 1 more](/images/diagrams/docs-concepts-glossary-a-room-s-phases.svg)

`AwaitingHuman` reflects a pending approval or a 30-minute stall. Deleting a `Room` runs the `maku.ogenki.io/room-log` finalizer, which deletes its runs and seals the log; the sealed log keeps its own retention clock after the CR is gone.

## Who does what

| Actor | Creates | Reads | Writes into the log |
|---|---|---|---|
| The factory | `Room` CRs and every `AgentRun` | `GET /v1/rooms/{id}/events`, `GET /v1/rooms/{id}/queue` | Task snapshot (`task_state`), task facts (`POST /v1/rooms/{id}/task`), queued PR reviews (`POST /v1/rooms/{id}/queue`) |
| A run | nothing | `room_read`, `skill_load`, `forge_read` | Harness events via the bridge; `room_post`, `room_handoff`, `room_verdict` |
| A human | rooms from the UI, forks | the web UI, `maku` | Messages, driver actions, approval decisions |
| The broker | human-requested and forked `Room`s; **never** an `AgentRun` | everything | Lifecycle events, seals, limits, verdict outcomes |

The factory re-reads the pull request right before starting the next run: reviews submitted while waiting join its brief, reviews dismissed beforehand are skipped, and a review dismissed after being queued still reaches that run. Full permissions are in [Security controls]({{< relref "/docs/reference/security-controls.md#authorization-matrix" >}}).
