---
title: "The Task CRD"
weight: 50
description: "tasks.maku.ogenki.io/v1alpha1, namespaced, created by the factory at runtime and never committed to Git. Its name is an 8-character id ([a-z2-7]{8}) derived from the source's."
diataxis: reference
aliases:
  - /docs/task-crd/
---

`tasks.maku.ogenki.io/v1alpha1`, namespaced, created by the factory at runtime and never
committed to Git. Its name is an 8-character id (`[a-z2-7]{8}`) derived from the source's key, so
creating it twice is the dedup. Source: `api/factory/v1alpha1/task_types.go`.

You rarely write a `Task` yourself: a label, a hand-off, Slack, a routine or RunLore makes one.
Read it with `kubectl get tasks -n agent-system` when the room or `maku why` is not enough.

## Lifecycle

![Lifecycle. Received; Rejected; Triaged; Queued; Implementing; NoOp; Reviewing; Split; AwaitingCI; AutoMerging; AwaitingHuman; Merged; Verifying; Done; Reverted; Escalated; Received to Rejected: refused at admission; Triaged to Queued: workflow, tier and budget fixed; Queued to Implementing: a run slot frees; Implementing to NoOp: nothing to change; and 8 more](/images/diagrams/docs-reference-task-crd-lifecycle.svg)

`Closed` (the issue or pull request closed) and `Stopped` (a stop label, `maku cancel`, the global
stop) can follow almost any phase.

## Fields

| Field | Meaning |
|---|---|
| `spec.source.kind` | `issue`, `runlore`, `schedule`, `routine`, `api`, `adopt` (another author's pull request the gate decides) or `review` (a pull request the factory did not write, reviewed read-only). It never changes |
| `spec.source.ref` | `owner/name#n`, `<alert>/<resource>`, the routine's name, or an `api` task's `ref` (default `api:<name>`) |
| `spec.source.key` | The idempotency key the name derives from |
| `spec.source.requestedBy` | `github:<login>`, `system:runlore`, `system:scheduler`, `system:upkeep`, or `system:<name>` for a sponsored principal |
| `spec.source.sponsor` | `api` tasks only: `github:<login>`, the maintainer accountable for the request (immutable) |
| `spec.source.onBehalfOf` | `api` tasks only: the chat identity (`chat:slack:<team>/<user>`, or the older `slack:<team>/<user>`) when a chat link chose the sponsor |
| `spec.maxMicroUSD` | `api` tasks only: the request's `max_cost` ceiling in micro-USD, immutable; 0 for every other task. See [sponsored principals]({{< relref "/docs/reference/sponsored-principals.md" >}}) |
| `spec.source.trust` | `untrusted` text is fenced as data for the agent; `trusted` (a routine's configured prompt) is not |
| `spec.source.contentSHA256` | sha256 of the text as labelled, or as the task read it again (`status.editedText`) |
| `spec.repository` | `owner/name` |
| `spec.issue` | The issue the factory narrates on; 0 for none |
| `spec.dependsOn` | Up to 4 issue numbers in the same repository whose work must be done before this task starts: a pull request merged, or the issue closed as completed. It waits in `Triaged` with reason `waiting_dependency` (its room says `Waits for #N`), and escalates with `dependency_dropped` when one is closed as not planned or as a duplicate, deleted or moved: a maintainer starts it anyway, or drops it. Written when a whole plan is filed |
| `spec.outcome` | `change` (the default: a pull request), `plan-first` (a plan to approve before any code), `review` (a person's pull request reviewed) or `report` (findings posted on the issue) |
| `spec.intake` | A planned `api` task's intake record: the plan's class, the planner's suggested workflow and the sponsor's login. On a project's task: who pressed Start (`login`), the workflow that the issue's label names (`profile`), and `stepUpShown: true`, since a step-up spends the project's amount. Fixed at creation |
| `spec.routine` | A routine task's provenance: the routine, its generation, what fired it (`cron`, `manual`, `default_branch_red`, `runlore`) and its resolved parameters. Fixed at creation |
| `spec.origin` | The `investigate` task whose published issue started this one, set by the issue poller from that task's `status.published` (never from issue text); never changes |
| `spec.project` | The Start of a project that began the task: the [project]({{< relref "/docs/reference/project-crd.md" >}})'s `name`, and `start`, that Start's time. The issue poller sets it from the `Project`'s record, never from an issue. Fixed at creation |
| `spec.issueAuthor` | The issue's author, for the room list's "mine" filter |
| `spec.text` | The sanitised snapshot; admission caps it at `caps.maxTextBytes` |
| `spec.dataClass` | `public` or `internal`; every run of the task gets it |
| `spec.predictedClass` | The merge policy (class) triage predicted. Intent, not authority: only the gate merges |
| `spec.template` | `solo`, `pair`, `investigate` or `review`, resolved from the workflow's stages |
| `spec.budget` | `tier`, `model`, `runTokens` (≤ 5,000,000), `taskTokens`, `runMinutes` (≤ 480), `runMicroUSD`, `taskMicroUSD`. When the run is priced, the dollar caps bind and the token caps do not; the token caps bind only an unpriced run ([budgets]({{< relref "/docs/reference/budgets.md" >}})). On a project's task, `taskMicroUSD` is at most what is left of the [project's amount]({{< relref "/docs/reference/budgets.md#project-amount" >}}), counted again before each run |
| `spec.loop` | `stallSteps`, `continuations`, `judgeModel` (empty: no judge): the class's `loops` row, resolved at triage; every implementer run of the task gets it as `spec.loop`. Unset: the loop is off |
| `spec.scopeMode` | `off`, `steering` or `scoper`: the class's `loops` row, fixed at triage. Empty: triaged before the field existed, read as `off`. An `investigate` task is always `off` |
| `spec.search` | `true` when the class's `loops` row sets `search`, fixed at triage; every implementer run of the task gets `spec.loop.search`. Omitted: off |
| `spec.steering` | `path`, `sha` (the git blob), `text`: the class's steering note on the default branch, read at triage; unset for none |
| `spec.skillRequest` | `kind` (`generate`, `import` or `remove`), `sentence` (≤ 1024 bytes, for `generate`), `name` (1–64 lowercase DNS-like skill directory name, for `remove`): set at intake when a maintainer's issue starts with `skill:`, assigning the built-in class `skill`. `skill: remove` tasks are excluded from `caps.tasksPerDay` (`SpendsDailyCap`, alongside `adopt` tasks) because they open their removal pull request with no room, no run and no model |
| `status.phase`, `status.reason`, `status.phaseSince` | The phase above, why, and since when |
| `status.waitsFor` | The issue the task waits for, or the lost part its split asks about: `issue`, its `repository` when that is not the task's own, and `why`: `open`, `reverted` (its change was reverted after it merged), `dropped` (closed as not planned or as a duplicate), `missing` (deleted, or moved to another repository), `circle` (it waits for this task's issue too), `hidden` (GitHub counts it and does not show it, so there is no `issue`) or `release` (it is done, in another repository that [publishes releases]({{< relref "/docs/reference/config.md#a-repository-publishes-releases" >}}), and no version that counts has it). While the task asks about it, `behind` counts the tasks that wait behind this one and never ran: a discard drops them too. Unset once nothing holds the task back |
| `status.startAnyway` | A maintainer started the task without waiting for `spec.dependsOn`: it is never held back by it again |
| `status.editedText` | A project's task that has not run yet: the sha256 of its issue as edited since the Start. The task reads that text next, or asks about it (`issue_edited`) |
| `status.classification` | The classifier's `tier`, `confidence`, `classifier`, `fallback` (`none`, `default`, `static`), `shadow` verdicts, `control` (forced to `frontier`) and `fit` (scored at the end) |
| `spec.split` | `maxChildren` (2–5), `familyMicroUSD`, `childTier`, `parallel` (1 or 2: how many parts may be open at once): set at triage on a task rated `frontier` (any task, with `split.anyTier`) whose workflow's row has a `split`. The family's cap lives here; the parent's `spec.budget` stays its tier's |
| `spec.parent` | On a part: `task`, `issue`, `index`, `of`. Fixed at creation. A part is requested by the approver and carries its parent's snapshot whole (`text`, `contentSHA256`) |
| `spec.scope` | On a part: its own scope (`state: ready`, `task`, `touches`, `leave`, `plan`, `assumptions`, `acceptance`), from the approved split. Never changes once set; a revision brief keeps it whole |
| `status.runs[]` | Each run: `id`, `role`, `trigger` (`initial`, `review`, `human`, `ci`, `retry`, `resume`), `round`, `phase`, `reason`, `verdict`, `tokens`, `tokensByKind` (`input`, `cacheRead`, `cacheWrite` and `output`, as the meter read them; `input` includes both cache counts; absent when the gateway's series names no kind), `costMicroUSD`, `judgeMicroUSD` (the completion judge's part of it, priced from the tokens the harness reported), `unpriced`, `startSeq`, `headSHA`, `started`, `finished` (when the factory saw the end), `endedAt` (the run's own finish time, when it reported one), `timings` (optional numeric-only phase durations in whole seconds: `boot`, `clone`, `install`, `conversation`, `checks`, `fix`, `other`, plus `checkRuns` and `steps`), and `provenance`, what it ran on: `factoryVersion` (the claim's CREATE-only `agents.ogenki.io/factory-version`), `compositionRevision` (the claim's `spec.crossplane.compositionRevisionRef.name`), `harnessImage` (the claim's `status.harnessImage`, the harness container's `imageID`) and `servedModels` (the meter's `gen_ai_request_model`, at most 8, each at most 64 characters: a longer name is skipped, never truncated). Each is written once, as it becomes known; empty means unknown. A run created before the upgrade (its claim has no factory version) stays empty, and a value over the CRD's bound is not recorded |
| `status.stages[]` | Each workflow stage's `stage`, `runs`, `microUSD`, `seconds` (sum of finished runs' `finished - started` in whole seconds), `effect`, and `counted`. The judge works inside an implementer run, so its line has a cost and no `runs`, and the `implement` line is without that cost: the stages add up to the runs. A `plan`, `tests`, `judge` or `review` stage also has its `result` (`passed`, `failed`, `skipped`), the `run` that produced it (empty when a person answered) and the `commit` it speaks about (empty for a plan) |
| `status.roomRef` | The task's room, named like the task |
| `status.pullRequest` | `number`, `url`, `nodeID`, `headSHA`, `mergeCommitSHA`, `mergedBy`, `autoMerged`, `mergedHow` (`class` or `approved`), `approvedBy`, `mergePath`, `policy` (the merge policy the gate last decided under), `decision` (the readable decision record), `armedAt`, `mergedAt`, `handedOffAt`, `readyAt` (first instant ready for its human, latching `maku_factory_time_to_ready_seconds`), `revertNumber`, `author`, `reviewers` |
| `status.pullRequest.mergePath` | The task's [finish line]({{< relref "/docs/concepts/glossary.md#finish-line" >}}): `auto` (the merger, on the policy's own conditions), `approved` (the merger, on a maintainer's approval), `human` (a person merged a head a maintainer approved), `by_hand` (a path the gate never merges: a run skill, a gate path, an upkeep or steering file), `bypass` (a person merged a head no maintainer approved) or `agent` (the agents App merged it). Empty until merged. `maku stages` counts merges by it |
| `status.usage` | `tokens` and `costMicroUSD` summed over the runs; never drops |
| `status.usageSettled` | The meter's late readings had their window and the total is final |
| `status.endedAt`, `status.outcome` | The task's first end and what it ended as (`accepted`, `merged_human`, `no_op`, `closed`, `stopped`, `rejected`, `reverted`, `failed`): the settle window counts from the first. A later `Reverted` revises neither. `task_outcomes_total` reports `outcome` for a task of its own; an approved split's parent reports the family's outcome, read from its parts at the settle, and its own `outcome` is a part's fallback (a part never opened, or not ended) |
| `status.evaluated` | A split's part the evaluation counts under its parent's workflow: written at the part's triage when the parent has one. Its merge's provenance is read for the mark, never for the parent |
| `status.reviewRounds`, `status.fixRuns`, `status.retries`, `status.resumes` | Counters behind `maxReviewRounds`, `merge.fixRuns`, `/factory retry` and `resume.maxPerTask`. `status.fixRunsBeforeStep` is `fixRuns` at the escalation step: the cap counts from it. `status.retriedBy` is the maintainer whose retry sent the task back: its later runs are charged to them |
| `status.modelHolds`, `status.modelHoldUntil` | A reviewer the model provider refused is held, not ended: the task waits in `Queued` until `modelHoldUntil`, and escalates past the bound |
| `status.plan` | A plan-first task's plan gate: `state` (`skipped` after `/factory plan skip`, by `skippedBy`), `revisions`, `parked`, `revisionNote` |
| `status.profile` | The workflow frozen at triage (its stages, harness and model) and the evaluation cohort. `hash` is the workflow's version when the task took it: it changes with each of the workflow's settings, never with its description. After a [step-up]({{< relref "/docs/use/workflow/plans-and-splits.md#step-up" >}}), `stepUp.fromHash` is the version the task left |
| `status.statusComment` | The issue's one live status comment, edited in place as the task moves |
| `status.monitor`, `status.published` | The post-merge monitor's readings and verdict; the issue an `investigate` task's proposal was filed as |
| `status.inputTrust` | What the runs read, by source kind and author trust (never content), while hardening is `audit` or `enforce` |
| `status.checkReruns`, `status.checkRerunsHead` | Re-runs of cancelled checks, per head |
| `status.gateReentries` | Returns from a transient hand-off to the gate (at most 3) |
| `status.verdict` | The last review's effective verdict: `approve`, `changes` or `none` |
| `status.narrated`, `status.outbox` | Keys of the comments posted; comments still owed |
| `status.roomSeq`, `status.facts` | The task's message sequence in its room; the facts last written there |
| `status.nextTrigger`, `status.nextRole` | Why the next run exists; the verifier it is for |
| `status.handled` | GitHub review and comment ids already acted on |
| `status.held` | Up to 16 maintainers' commands posted before the phase they apply in: `id` (the comment), `command` (`retry`, `retry-deeper`, `retry-openhands`, `split`, `skip-plan`, `fix`, `plan-approve`, `plan-revise`, `plan-split`), `author`, `at`. Each leaves when applied or expired ([Commands posted early]({{< relref "/docs/concepts/factory.md#commands-posted-early-and-input-that-is-not-acted-on" >}})) |
| `status.refusals` | Up to 16 `login`, `at`: the last "not acted on" reply to each person, at most one an hour |
| `status.configHash`, `status.configGenerations` | The config that triaged the task; the `Factory`, `Repository` and `MergePolicy` generations it was read from |
| `status.contract` | `runId`, `commit` (40 hex), `files`, `ids` (1 to 50 each): the tester's commit as GitHub recorded it. Set once, when its push is read; every implementer run is held to it |
| `status.scope` | `state` (`ready`, `question`, `assumed`, `missing`, `failed`) and `seq` (the scope's handoff): the scoper's outcome, kept when the task stops |
| `status.overlap` | The bounded [outcome-overlap evaluation]({{< relref "/docs/concepts/factory.md#outcome-overlap-detection" >}}): repository-scoped `fingerprint` (64 lowercase hex), `classification`, at most 20 `matches` (Task/run 8-character ids, positive issue/PR numbers, `exact`/`lexical`, phase), at most four checked `sources` (`tasks`, `runs`, `rooms`, `github`), optional deterministic evaluation-run `scoperRun`, `checkedAt` and a note of at most 512 characters. Pending has neither classification nor `checkedAt`; a final classification and its evidence are immutable |
| `status.split` | `state` (`proposed`, `approved`, `declined`, `superseded`, `expired`, `ignored`), `seq` (the split's handoff), `of`, `approvedBy` (`github:<login>`, every part's payer), `children[]` (`index`, `issue`, `task`, `outcome`: `landed`, `dropped`, `reverted`, and `without`: `true` once a maintainer let the split go on without that part) and `serialised` (`true` once a part changed a file outside its declared files: the family then runs one part at a time) |
| `status.lastActivity` | The running run's last room event, for stuck detection |
| `status.trace` | The task's root span ids |

| Metadata | Meaning |
|---|---|
| Annotation `agents.ogenki.io/stop` | Stop this task: `true` by hand, `label` from `factory/stop`, `superseded` by a new `factory/ready`, `family_dropped` on a part whose parent task stopped. `maku cancel` and the room's **cancel task** write it too |
| Annotation `agents.ogenki.io/revert` | A maintainer's `factory/revert` |
| Annotation `maku.ogenki.io/skill-sources-unavailable` | Set on a `skill: generate` task when its latest brief could list no trusted skill sources after its retries: holds the closed failure codes (`<repo>: <why>`, `sources_timeout`, or `sources_not_recorded`); cleared once a brief pins its sources |
| Label `agents.ogenki.io/issue` | The issue number |
| Label `agents.ogenki.io/project` | The project whose Start began the task: how the factory lists them and sums what they cost. Only `spec.project` counts |
| Label `agents.ogenki.io/parent` | A part's parent task: how the factory lists a family and sums its spend. Only `spec.parent` counts as membership |
| Label `agents.ogenki.io/source-key` | Groups a RunLore finding's tasks |
