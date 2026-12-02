# Repository lessons, taught first: design

**Date:** 2026-12-01 · **Status:** design, decided by the owner in a grilling session (L1–L11, 2026-12-01) · **Supersedes:** [developer-journey learning and bounded factory self-evolution](2026-11-29-developer-journey-learning-design.md) and its three plans · **Decision record:** [ADR-0063](../../../website/content/docs/decisions/0063-learning-taught-first.md) · **Scope:** lesson storage and recall in `maku-broker`, the `teach` action and its surfaces (PR and issue comments, rooms, Web UI, CLI), the factory's recall call and brief section, chart and config, docs · **Not here:** self-modifying prompts, skills, workflows or harness code; cross-repository or personal lessons; an evaluation gate before activation

**Implementation plans:** [slice 0, reset](../plans/2026-12-01-learning-slice0-reset-plan.md) → [slice 1, teach and recall](../plans/2026-12-01-learning-slice1-teach-and-recall-plan.md) → [slice 2, lifecycle](../plans/2026-12-01-learning-slice2-lifecycle-plan.md). Slices 3 and 4 are outlined [below](#delivery) and planned when their turn comes.

## Conclusion

A maintainer tells Maku a rule once, where the correction happens, and the next run on that
repository follows it. That is the whole first product:

```
/factory remember Run `task chart:check` before handoff when a chart changes.
```

The lesson is active at once, visible wherever it is used, stoppable in one step, and can graduate
into the repository's steering note through a pull request. A model proposing lessons from observed
corrections comes later, and its proposals stay inert until a maintainer accepts them with the same
gesture.

The previous design gated every lesson behind holdout replay, shadow and a live canary, with no
human authoring or editing. Its review found that no lesson could be created in a real install, and
that the gate could not conclude at repository scale even when wired. This design replaces it.

```mermaid
flowchart LR
  M["Maintainer"] -->|"/factory remember …<br/>Remember this · maku learning teach"| B["maku-broker<br/>lessons · versions · actions · recalls"]
  F["maku-factory"] -->|"recall at run creation"| B
  B -->|"up to 8 active lessons"| F
  F -->|"brief: task · steering note · repository lessons"| R["Agent run"]
  R --> ROOM["Room and PR<br/>lessons used · Not relevant here · Stop"]
  ROOM --> B
  B -->|"codify"| PR["PR to the steering note"]
```

## Why the previous design is replaced

A review of the code on `main` at `02f1ea45` (four independent passes: wiring, human surfaces,
operator experience, core pipeline) and a comparison with how other coding agents learn. The
findings that drove the decisions:

| Finding | Evidence |
|---|---|
| No lesson can be created, evaluated or recalled in a real install | `reflect`, `evaluate` and `promote` are idle tickers (`internal/app/learning.go`); `PrepareRunLearning`, `LearningSink` and the broker's learning routes have no non-test caller; the "e2e" script runs unit tests against an in-memory fake |
| An operator cannot install it | No `maku-learning` image is built; the chart gives the API no authenticator and no TLS config; neither chart points the broker or the factory at it; the pilot guide's verification metric does not exist |
| The evaluation gate cannot conclude | The old spec's own estimate: several hundred tasks per arm to detect a 15% effect. The decision engine also promotes on one cluster or two pairs and rejects on one noisy sample |
| Database authority is bypassable | Run as each login role on real Postgres: the API role can point a variant at any hash and activate an unevaluated lesson; the reflector role can rewrite and tombstone evidence. Five Go vocabularies violate the schema's `CHECK`s |
| The surfaces are broken | `maku learning` is unreachable (missing from the dispatcher); the web `without_recall` checkbox is dropped by the broker; "Not relevant here" records no run; "N prior lessons" opens only the first |
| A human cannot teach | No surface creates a lesson; a maintainer who knows the rule waits on an evaluator |
| The field does it differently | Nearly every comparable product pairs learned memory with an immediate human-written channel, shows what was learned, and lets a human fix it in one gesture. Only one gates on automated evaluation |

Docs on `main` described all of this as shipped. No release contains it: `v0.58.1` predates the
first learning commit.

## Decisions (L1–L11)

| # | Decision | Reverses in the old spec |
|---|---|---|
| L1 | The feature's design is open, not only its delivery | Q44, complete advanced architecture |
| L2 | Two lanes. A maintainer's teaching is active immediately. A machine-inferred lesson is inert until a maintainer accepts it. Evaluation is measurement, never a gate | Q1 no approvals, Q4 replay/shadow/canary, Q8 zero influence while unproven, Q38 teaching through the same pipeline |
| L3 | Lessons live in the broker's database. A maintainer can codify one into the repository through a pull request, one way; nothing syncs back | Q13 Git adaptation registry |
| L4 | Self-evolution (`evolve`), federation and personal preferences leave the spec and the code. The removed code is kept under the tag `learning-v1-attempt` | Q2, Q7, Q23, Q36 |
| L5 | The broker stores and serves lessons and recall. The only new workload is one isolated reflector, added with proposals in slice 3 | Q12 separate control plane, six roles |
| L6 | One typed `teach` action. First entry points: `/factory remember …` on a PR or issue, "Remember this" on a room steering message, `maku learning teach` | — |
| L7 | A proposal is one comment on the pull request where the correction happened, accepted with the same gesture, capped and expiring after 30 days. Automatic activation on recurrence is a later, per-repository opt-in | Q8 |
| L8 | Usage signals instead of experiments: times recalled, last recalled, "not relevant here" votes. Dormant after 90 days unused, suspended on repeated votes, a recall cap per run, a codify suggestion | Q3, Q19, Q41 |
| L9 | Lessons are their own layer in the brief, below the task and the steering note, with the steering note's hygiene. Trust rules [below](#trust-rules) | Lesson text inside the untrusted fence |
| L10 | Teach first: reset, teach and recall, lifecycle, proposals, reach. A slice is done when its scenario passes on a real cluster | Delivery order of the old plans |
| L11 | The pull request that carries this spec is documentation only and corrects the "shipped" claims | — |

## The product contract

1. **Teaching is one gesture and takes effect on the next run.** No model call, no budget, no
   waiting.
2. **What Maku stores is what the maintainer wrote.** The acknowledgment shows the stored text, its
   scope and how to undo it.
3. **Every use is visible.** A room and its pull request list each lesson the run was given, with
   its source.
4. **Stopping is as cheap as teaching**, from the same place.
5. **Nothing a model wrote influences a run until a maintainer accepted that exact text.**
6. **Lessons are working memory.** A lesson dies unused or graduates into the repository's reviewed
   steering note.
7. **Ordinary tasks never depend on learning.** If recall fails, the run starts without lessons and
   says so.

## Model

### Lesson

One repository-scoped instruction in a maintainer's words.

| Field | Rule |
|---|---|
| Id | `L-<n>`, a sequence per repository, short enough to type in a comment |
| Text | 1 to 500 bytes of UTF-8, one paragraph. Newlines collapse to spaces. Refused if it contains a detected secret (`internal/redact`), a heading, an HTML comment or a code fence. Stored after `internal/factory/sanitize`; never rewritten by a model |
| Scope | The repository, always. Optionally a task class and path globs. A lesson taught from a task defaults to that task's class; taught from the CLI or `/learning` with no class, it applies to every class |
| Data class | `public` or `internal`. Taken from the task or room it was taught on, never from the caller; taught from the CLI or `/learning`, `public` unless the maintainer picks `internal`. An `internal` lesson is recalled only into `internal` runs |
| Origin | `taught` or `proposed` |
| Source | The URL of the comment or room message it came from, when there is one |
| Version | Every edit is a new version with its author. A recall records the version it served |

### States

```mermaid
stateDiagram-v2
  [*] --> active: teach
  [*] --> proposed: reflector (slice 3)
  proposed --> active: accept
  proposed --> dismissed: dismiss · 30 days unanswered
  active --> stopped: stop · forget
  stopped --> active: resume
  active --> suspended: 3 people voted "not relevant here"
  suspended --> active: resume
  active --> dormant: 90 days without a recall
  dormant --> active: resume
  active --> codified: codify PR merged
  codified --> [*]
  dismissed --> [*]
```

Only `active` lessons are recalled. `stopped`, `suspended` and `dormant` never return to `active`
without a maintainer's `resume`.

### Storage

Five tables in the broker's database, in the main migration history, used by the roles every
install already has. No new role, Secret or workload until slice 3.

| Table | Contents | `rooms_broker` | `rooms_retention` |
|---|---|---|---|
| `lessons` | Current row per lesson: repository, number, state, scope, data class, origin, current version, counters (`recall_count`, `last_recalled_at`, `not_relevant_count`), codify PR | `SELECT, INSERT, UPDATE` | `DELETE` of rows `dismissed` or `stopped` for 90 days |
| `lesson_versions` | Text, author, source URL per version | `SELECT, INSERT`, append-only by trigger | cascades |
| `lesson_actions` | Audit log: `teach`, `accept`, `edit`, `stop`, `resume`, `not_relevant`, `dismiss`, `codify`, `suspend`, `dormant`, with actor, room and run where there is one | `SELECT, INSERT`, append-only by trigger | cascades |
| `lesson_recall_runs` | Per run: room, run, outcome (`served`, `empty`, `skipped`), lessons left out by the cap, time | `SELECT, INSERT` | `DELETE` with the room |
| `lesson_recalls` | Per run and lesson: the version served | `SELECT, INSERT` | `DELETE` with the room |

A repository holds at most 200 lessons that are not `codified` or `dismissed`; `teach` past that is
refused with the count and a pointer to `/learning`. From slice 2, `rooms_retention` also holds
`UPDATE (state, state_at)` on `lessons`, and a trigger lets it make one transition only:
`active` → `dormant`.

The `events` table, its grants and its row-level security are untouched. A trigger on `lessons`
refuses a state outside the diagram and a change of repository, number, origin or data class.
Authority tests run as `rooms_broker` and `rooms_retention` against real Postgres and insert every
Go state and action constant, so the Go vocabulary and the schema cannot drift apart again.

## Gestures

One typed action model on the broker. Every surface calls it; none interprets natural language into
a different shape.

| Action | Who | Effect |
|---|---|---|
| `teach` | Maintainer | Creates an `active` lesson, version 1 |
| `accept` | Maintainer | `proposed` → `active`, optionally with edited text (a new version) |
| `edit` | Maintainer | New version; scope may change too |
| `stop` / `resume` | Maintainer | `active` ↔ `stopped`; `resume` also revives `suspended` and `dormant` |
| `dismiss` | Maintainer | `proposed` → `dismissed` |
| `not_relevant` | Anyone who can read the room | Records a vote against the lesson with the room and run; the lesson keeps applying elsewhere |
| `codify` | Maintainer | Opens the pull request described under [Codify](#codify) |

"Maintainer" is the standing that today's `/factory` commands require; a room or CLI caller needs
the equivalent repository access through the broker's existing GitHub access check.

### On a pull request or issue

```
/factory remember Run `task chart:check` before handoff when a chart changes.
```

The factory answers in the thread:

> Learned **L-12** for `docs` tasks: "Run `task chart:check` before handoff when a chart changes."
> Used from the next run. Undo: `/factory forget L-12`.

- `/factory remember <text>` teaches. On a comment the factory itself posted as a proposal, a bare
  `/factory remember` accepts the proposed text.
- `/factory forget L-<n>` stops the lesson.
- A refusal says why and what to change: too long (with the byte count), a secret detected, the
  author lacks standing, learning is off for this install, the repository's lesson limit is reached.
- The command follows the existing grammar (`commandLine` in `internal/factory/reconciler`): its own
  line outside a code fence, not quoted, unedited, from a maintainer with write access.
- It is read from the task's issue and from its pull request's conversation, not from review bodies
  or inline review comments. Corrections often settle after a merge, so unlike other `/factory`
  commands these two are read in every phase and for 14 days after the task ends: every 30 seconds
  while the task runs, every 10 minutes once it is terminal.
- The answer is posted on the thread the command came from.

### In a room

A steering message from a human carries a **Remember this** action for viewers with write access
to the room's repository (`Room.spec.repository`). It opens the message text for editing down to
one instruction, shows the scope (the room's task class, editable), and teaches on confirm. The room
then shows the same acknowledgment as the pull request. The lesson's source is the room and the
message's sequence number.

### From the CLI

```
maku learning teach "Run task chart:check before handoff when a chart changes." [--class docs] [--paths 'charts/**']
maku learning list [--state active]
maku learning show L-12
maku learning edit L-12 [--text …] [--class …] [--paths …]
maku learning stop L-12
maku learning resume L-12
maku learning codify L-12
```

`--repo` defaults to the repository of the current directory's `origin` remote. Text from the
broker is printed through `maku.SafeText`. `--json` prints one bounded object per command.

## Recall and the brief

When the factory builds the brief of an implementer run (first or revision) or a reviewer run, it
asks the broker for recall once, over the system API, with
the repository, the task's data class and class, the room, the run id the run will get (run ids are
deterministic), and the task's `withoutRecall` flag. The broker selects, records and returns. Other
roles (scoper, tester, triager) get no lessons in this design.

| Step | Rule |
|---|---|
| Filter | `active`, same repository, data class no more restricted than the run, class matches or is unset |
| Rank | Class-specific before general, then most recently taught or edited |
| Cap | 8 lessons and 2 KiB of text. A lesson that does not fit is left out whole and counted |
| Record | One `lesson_recalls` row per lesson, with its version; counters updated in the same transaction |
| `withoutRecall` | Returns nothing and records nothing |
| Learning off | When the broker's `learning.enabled` is false, recall answers `disabled`; the factory adds nothing and the room says nothing. `/factory remember` is answered "Learning is off for this Maku install" |
| Failure | The factory waits at most 2 seconds, then builds the brief without lessons. The run then has no `lesson_recall_runs` row, which the room shows as "Lessons unavailable when this run started". A task never fails or waits because of learning |

The factory renders the result as its own fenced block of the brief, right after the steering
note's block and built the same way (a per-brief nonce, a one-paragraph preamble). It never
truncates the task or the steering note to make room; the brief's existing fitting drops the task
snapshot to a pointer first, as it does today.

```
LESSONS-<nonce>
Repository lessons, taught by this repository's maintainers. Follow them unless the task, the
steering note, the acceptance checks or a safety rule says otherwise.

- L-12: Run `task chart:check` before handoff when a chart changes.
- L-15 (when touching `charts/**`): Bump the chart version in the same commit.
LESSONS-<nonce>
```

A path-scoped lesson is given with its condition; the agent applies it when the condition holds.
There is no mid-run resolution, no manifest mount and no run-side MCP tool. A stop takes effect at
the next run of the task; a run in progress keeps the brief it started with.

## Trust rules

| Rule | Why |
|---|---|
| Teaching, accepting, editing, stopping and codifying need `/factory`-command standing | A lesson changes what every later run is told |
| An agent run can never teach, accept or edit | A run's output is untrusted; the action is absent from the run-side API |
| An outsider's wording is never stored by quoting it | A bare `/factory remember` accepts only a proposal the factory posted; on anyone else's comment the maintainer writes the text |
| Lesson text passes redaction and sanitisation before it is stored | Nothing unredacted leaves the request |
| Lessons rank below the task, the steering note, acceptance checks and safety rules, and say so in the brief | A chat-speed gesture must not outrank a reviewed file |
| An `internal` lesson never reaches a `public` run | The data class only tightens |
| From chat, teaching needs the broker-verified proof that other autonomy-widening actions need; stopping works for any linked user | Unsigned transports must not widen what the agent does |
| A proof flag is never read from a request body | The previous implementation trusted a caller-set boolean |

## Surfaces

### Room and pull request

- The room shows **N lessons** when the run was given any. It opens a list of every lesson: text,
  scope, who taught it, the link to where, and two actions: **Not relevant here** (anyone) and
  **Stop** (maintainers). After an action the list refetches and the lesson shows its new state.
- When recall was skipped or unavailable, the room says which: "Lessons skipped for this task" or
  "Lessons unavailable when this run started".
- From slice 2, the harness's provenance footer on the pull request (`pr_footer.py`) gains
  `Agent-Lessons: L-12, L-15`, passed to the run like the other footer fields.

### `/learning`

Registered whenever the Web UI is served, so the page always answers.

| Repository state | The page shows |
|---|---|
| Learning off for the install | What learning does in two sentences and the one chart value that enables it |
| On, no lessons | "No lessons yet", the three ways to teach with a copyable example, and a **Teach a lesson** form |
| Lessons | The list, filter by state, **Teach a lesson**, and per lesson: text, scope, source, taught by, times used, last used, votes |

- The response carries what the viewer may do, so actions a reader cannot take are not offered.
- Lessons needing attention (`suspended`, and from slice 3 `proposed`) are listed first with the
  reason.
- Every timestamp is shown. Hashes and internal ids are not.
- Errors are sentences with the next step, never a status code: "You need write access to
  owner/name to stop a lesson."
- Untrusted text is rendered through `textContent` only.

### Start form and CLI

The task start form shows **Don't use lessons for this task** only when the repository has active
lessons. `maku start --without-lessons` does the same. Both set `withoutRecall`, which the broker
now carries through to the task.

## Lifecycle and measurement

| Signal or rule | Behaviour |
|---|---|
| Times used, last used | Updated at recall, shown on every surface |
| Not relevant here | A vote records the room and run. Votes from 3 distinct people move the lesson to `suspended`, listed first on `/learning` with the votes |
| Dormant | 90 days without a recall (or since teaching, if never recalled): `dormant`. The broker's retention job applies it daily |
| Recall cap | 8 lessons and 2 KiB per run. `/learning` shows how many active lessons did not fit in the last run, so a maintainer prunes or codifies |
| Codify suggestion | A lesson used at least 10 times over at least 3 weeks with no vote is marked "ready to codify" |
| Rescue trend (slice 4) | The repository's human rescue actions per task over time, labelled as a trend and not as proof of cause. Planned with slice 4, because no per-repository history of rescue actions exists yet to read it from |

There is no per-lesson experiment. A typical lesson is recalled a few dozen times, too few to
conclude anything; withholding known-good guidance to measure it would cost developers more than it
tells them.

### Codify

`codify` asks the factory to open one pull request, as the factory App, that appends the lesson to
the steering note of its class (`.github/agent-factory/steering/<class>.md`). The factory never
merges it; the repository's own review applies.

- A lesson with no class must be given one first.
- If the note would exceed the steering note's size limit, the action is refused with the current
  and resulting sizes.
- When the pull request merges, the lesson becomes `codified` and is no longer recalled. If it is
  closed unmerged, the lesson stays `active`.

## Configuration

| Where | Field | Values |
|---|---|---|
| `charts/maku` | `learning.enabled` | `false` by default. `true` makes the broker serve lessons; nothing else to provision |
| `Repository.spec.learning` (slice 3) | `proposals` | `false` by default. `true` lets the reflector propose lessons for this repository |
| `Factory.spec.learning` (slice 3) | `proposals.dailyUSD`, `proposals.monthlyUSD`, `proposals.model` | Zero by default: no model is ever called |

Slices 1 and 2 have one switch. Teaching needs a maintainer to act, so a repository that wants no
lessons teaches none, and recall of zero lessons changes nothing. The factory always asks; the broker
answers `disabled` when learning is off. The factory reaches the broker over the system API
connection it already has: no second `enabled` switch in the factory chart and no URL to
configure.

## Observability

Instruments are created as `learning_*` and served as `maku_learning_*` by the broker.

| Metric | Labels |
|---|---|
| `maku_learning_lessons` (gauge) | `repository`, `state` |
| `maku_learning_actions_total` | `repository`, `action` |
| `maku_learning_recalls_total` | `repository`, `outcome` (`served`, `empty`, `skipped`, `unavailable`) |
| `maku_learning_recall_omitted_total` | `repository` (lessons that did not fit the cap) |

`repository` is bounded to configured repositories; every other label is a closed enum. No label
carries a lesson id, text or principal. The docs name only metrics that a test asserts are exported.

## Delivery

| Slice | Delivers | Plan |
|---|---|---|
| 0. Reset | The previous implementation removed behind the tag `learning-v1-attempt`: binary, image, packages, schema, roles, chart objects, CRD fields, surfaces and their docs. `Task.spec.learning.withoutRecall` and its request plumbing stay, since slice 1 uses them. `main` has no learning feature and says so | [plan](../plans/2026-12-01-learning-slice0-reset-plan.md) |
| 1. Teach and recall | Storage, the typed actions, `/factory remember` and `/factory forget`, Remember this, recall into the brief, the room listing with "not relevant here" votes recorded, `/learning` with its first-run states, `maku learning`, `withoutRecall` carried through | [plan](../plans/2026-12-01-learning-slice1-teach-and-recall-plan.md) |
| 2. Lifecycle | Edit with versions, suspension on votes, dormancy, the cap report, codify, the pull request footer line | [plan](../plans/2026-12-01-learning-slice2-lifecycle-plan.md) |
| 3. Proposals | Capture of corrections from write-access principals and deterministic outcomes; one isolated reflector whose database role can insert `proposed` rows and nothing else; the suggestion comment; accept and dismiss; the proposals budget | Planned after slice 2 |
| 4. Reach | Slack and human MCP on the same actions; notification of the author on suspension; the rescue trend; optional backfill of proposals from past review comments; recurrence opt-in | Planned after slice 3 |

### Definition of done, every slice

1. A scripted scenario passes on a real cluster: k3d with the umbrella chart and the in-cluster
   GitHub stub (`hack/e2e-stub`), in the style of `charts/agent-factory/tests/intake.sh`, run in CI.
   For slice 1: teach on a pull request, start a task, read the lesson in the run's brief and in the
   room, stop it, start a second task and see it gone.
2. Authority tests pass as each database role against real Postgres.
3. The docs for the slice contain the exact commands and their expected output, and name no metric,
   flag, route or field that a test does not exercise.
4. `status.md` moves the slice to shipped only after 1 to 3.

### Slice 3 constraints, fixed now

- The reflector reads only corrections whose author has write access, and deterministic outcomes.
  Non-writer text is dropped before the prompt is built, not marked as context.
- Its database role is created by `maku db bootstrap` only when proposals are asked for, and holds
  `INSERT` on proposals alone: no `UPDATE`, no `DELETE`, no read of anything it did not write.
- At most one proposal per pull request and 5 pending per repository. A proposal is posted when its
  pull request merges or closes.
- The reflector is the only spender of the learning budget. With a zero budget it does not start.

## Possible later directions

Not designed and not promised: recurrence-based activation, a per-lesson holdout for high-volume
installs, organisation-level lessons, and model-proposed changes to prompts or workflows. Each would
build on usage data from slices 1 to 3. The removed attempt is preserved under
`learning-v1-attempt` as reference.
