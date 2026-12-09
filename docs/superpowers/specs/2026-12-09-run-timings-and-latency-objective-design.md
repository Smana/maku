# Run timings and a latency objective: design

**Status:** design, decided by the owner in a grilling session (2026-12-09, Q12–Q15, recorded as
D1–D4 below). The session stopped at the owner's request before every branch was visited: the
points under "Assumed, not put to the owner" are the author's recommendations and are open in
review. **Scope:** `api/factory/v1alpha1` (three fields), `internal/factory/forge` (`Additions`,
`Deletions` on `PR`), `internal/factory/fmetrics`, `internal/factory/reconciler`,
`internal/summary` (status comment path strip with durations), `internal/mcp` and
`internal/envelope` (one harness-only tool and its event), `images/maku-harness/agent_run.py`,
`charts/agent-factory/files/rules` and `files/dashboards`, `hack/quickstart/e2e.sh`. **Not here:** making anything faster
(`2026-12-09-sandbox-checks-once-design.md`, `2026-12-09-required-stages-at-triage-design.md`),
the room page and `maku status`, CI time, which belongs to each repository.

File and line references are as of `e747da7a`.

## Conclusion

Small-change tasks became about twice as slow in a month and nothing said so. This design records
where a run's time goes, shows it per task and as a trend, and holds one objective:

> On the `standard` workflow, a task whose pull request changes at most 50 lines is ready for its
> human within **10 minutes at the median and 20 minutes at the 90th percentile**, over a rolling
> 7 days.

A chart alert watches the objective in production. A wall-clock budget in maku's own CI catches a
change that adds overhead before it is released.

```mermaid
flowchart LR
  h["agent-run: one timings summary<br/>as the run ends"] -->|"harness-only room tool"| room[("room log")]
  room --> f["factory: the run's end"]
  rc["run start and finish<br/>(already on the Task)"] --> f
  f --> task["Task status<br/>run timings, stage seconds"]
  f --> m["fmetrics<br/>run_duration, run_phase,<br/>run_step, time_to_ready"]
  task --> comment["status comment<br/>Path: implementer ✓ 12m · reviewer ✓ 5m"]
  m --> vm[("Prometheus")]
  vm --> alert["alert: small changes slow"]
  vm --> dash["factory dashboard:<br/>where a run's time goes"]
  e2e["quickstart e2e, stub model"] --> budget["CI budget on harness overhead"]
```

## The case

Medians over 84 agent pull requests of at most 50 changed lines, in two repositories, rebuilt from
GitHub because no metric held them:

| Period | Run start to pull request | Push to verdict | n |
|---|---|---|---|
| to Nov 12 | 5.2 min | 4.5 min | 54 / 42 |
| Nov 13–26 | 6.3 min | 7.6 min | 20 / 17 |
| from Nov 27 | 11.6 min | 11.8 min | 10 / 9 |

Several changes landed in that window: a rule to run the check suite before every push, an install
phase, a new default harness, a reviewer model. GitHub alone cannot say which one cost the time.
On cloud-native-ref#3030 (70 minutes for 26 changed lines) the per-stage times had to be read from the
edit history of the factory's status comment.

What exists today:

| Have | Lack |
|---|---|
| `maku_factory_time_to_pr_seconds`, `run_wait_seconds`, `handoff_to_merge_seconds`, `task_phase_seconds` | a run's duration by role; anything inside a run; label to ready |
| `RunRecord.started` and `finished` on the Task | seconds on `StageRecord` (runs and micro-dollars only, `task_types.go:829`) |
| harness spans `agent-run.boot`, `.clone`, `.checks.install`, `.checks` | those numbers anywhere but the trace store, and only when tracing is on |

## Decisions

| # | Decision | Rejected |
|---|---|---|
| D1 | **Timings go to the Task and to Prometheus.** The Task answers "where did this task's time go" without a query; histograms answer "is it getting slower" (Q12) | Prometheus only: one task's waterfall is still rebuilt by hand. The Task only: no trend, no alert |
| D2 | **The harness publishes one timings summary as a run ends**: seconds per phase and the check runs' count. The factory folds it into the run's record and into Prometheus where it already handles the run's end (Q13) | Deriving metrics from the spans: depends on tracing and on a collector outside maku, and the Task gets nothing. Run start and end only: install, conversation and checks stay indistinguishable |
| D3 | **The objective** is the sentence in the conclusion: `standard` workflow, at most 50 changed lines, creation to ready, 10 minutes at the median and 20 at the 90th percentile, rolling 7 days. It is the level these repositories had in early November (Q14) | Measuring for two weeks first: no objective while the fixes land. 15 and 30 minutes: tolerates a level 50% slower than November |
| D4 | **Enforced in two places.** In the chart: a recording rule, an alert, a per-phase dashboard panel. In maku's CI: a wall-clock budget on the end-to-end run with the stub model, where the model answers at once and what remains is maku's own overhead (Q15) | The chart alone: a regression is found after release, on live tasks. A dashboard alone: nobody is told |

### Assumed, not put to the owner

| # | Assumption | Why |
|---|---|---|
| A1 | "Ready for its human" is the first reviewer `approve`, or the first PR-bearing hand-off to a maintainer (`Status.PullRequest != nil`), whichever comes first. Q14 said "the reviewer's verdict"; a `changes` verdict is not the end of the wait, and pre-PR `AwaitingHuman` waits (plan review, scoper questions) have no pull request or diff size | The objective should measure the wait a person feels |
| A2 | The phases are a closed list: `boot`, `clone`, `install`, `conversation`, `checks`, `fix`, `other` | Bounded labels; the first four and `checks` are the spans the harness already times |
| A3 | The summary also carries the conversation's step count, and one histogram records conversation seconds per step by model alias | The one number that separates a slow model from slow tooling; aliases are bounded by config |
| A4 | The status comment's path line shows minutes per run | It is where the owner looked for #3030's time, and the data is already on the Task |
| A5 | The alert needs at least 10 tasks in its window and holds for an hour before firing | Low volume must not flap it |
| A6 | The CI budget covers the harness's own phases, read from the timings summary, not image pulls or pod scheduling | Those vary on a shared runner and are not maku's code |
| A7 | A run that dies before it can publish (out of memory, deadline) has a duration and no phases | Best effort; the factory never waits for the summary |

## The changes

### What is measured, and by whom

| Segment | Measured by | Recorded |
|---|---|---|
| Task created to its first run | factory | exists: `task_phase_seconds` |
| Run ended to the next run started | factory | exists: `run_wait_seconds` |
| A run, start to finish | factory, from `RunRecord.started` and `finished` | new: `run_duration_seconds`, `StageRecord.seconds` |
| Inside a run: `boot`, `clone`, `install`, `conversation`, `checks`, `fix` | harness | new: the timings summary |
| Creation to ready, creation to merge | factory | new: `time_to_ready_seconds`, `time_to_merge_seconds` |
| CI | nobody in maku | the repository's own |
| A human's turn | factory | exists: `human_wait_seconds_total` |

### Harness (`agent_run.py`)

As its last act before exit, `agent-run` calls one harness-only room tool, `room_timings`, with
numbers only:

| Field | Shape |
|---|---|
| `phases` | each of the closed list (A2) to whole seconds, 0 to 86400; an absent phase did not happen |
| `checkRuns` | how many times the harness ran `agent-checks`, 0 to 8 |
| `steps` | the conversation's step count (A3) |

No text field exists, so nothing a model or a tool wrote can ride on it. The tool is listed to
every role's harness client and to no model, as `room_judge` and `room_integration` are
(`internal/mcp/tools.go:142,164`), and appends an `envelope.Message` with `KindRunTimings`
(`"run_timings"`), `DeliveryNone`, and `Timings *RunTimings`. `fix` is reserved in the closed list
and omitted by `agent_run.py` until `sandbox-checks-once` adds a fix loop. Because `notes` is
created after `boot`, `clone` and `install`, the `finally` path lazily initializes `ProgressNotes`
when `MCP_URL` is set so early failures and `SIGTERM` still attempt one best-effort publish. A
broker that does not expose the tool is logged and ignored.

### Task (`api/factory/v1alpha1`)

| Field | Content |
|---|---|
| `RunRecord.timings` | the summary: seven optional integers for the phases, `checkRuns`, `steps` |
| `StageRecord.seconds` | the sum of the stage's runs, finish minus start |
| `PullRequestRef.readyAt` | the first A1 instant (reviewer `approve` or PR-bearing hand-off); durable once-per-task latch for `time_to_ready_seconds` |

All three are optional and additive; `task crd:gen` regenerates the CRD and the chart's copy.
`RunRecord.started` is recorded at claim creation (`implement.go:200,495`), so `finished - started`
already includes pod scheduling and image pull; no separate pod-start field is needed.

### Metrics (`internal/factory/fmetrics`)

Created under the Go prefix `agent_factory_`, served as `maku_factory_`, like every other
instrument.

| Metric | Type | Labels | Recorded |
|---|---|---|---|
| `run_duration_seconds` | histogram | `role`, `trigger` | at a run's end |
| `run_phase_seconds` | histogram | `role`, `phase` | at a run's end, from its summary |
| `run_step_seconds` | histogram | `role`, `model` | conversation seconds over steps, only when `steps > 0 && conversation > 0` (A3) |
| `check_runs_total` | counter | `role` | from `checkRuns` |
| `time_to_ready_seconds` | histogram | `workflow`, `size` | once per task, at the instant of A1 (latched by `PullRequestRef.readyAt`) |
| `time_to_merge_seconds` | histogram | `workflow`, `size`, `how` | once per task, at its merge |

`size` is `le50`, `le200` or `gt200` (else `other`): the pull request's changed lines at that
instant (`Additions + Deletions`), added to `forge.PR` and to the existing GraphQL `PullRequest`
query (`internal/factory/forge/github.go:1110`, zero extra API calls), since `merger.Diff` is not
called at reviewer `approve` or general `AwaitingHuman`. Every label is bounded to a closed set or
strict regex (anything else maps to `other`): `role` is `implementer`, `reviewer`, `tester`,
`triager` or `scoper`; `trigger` is `RunRecord.Trigger`'s enum (`initial`, `review`, `human`, `ci`,
`retry`, `resume`, `escalation`, `plan_revise`); `how` is `auto`, `approved` or `human`; `model` is
the claim's `run.Model` alias validated by `modelRE`; `workflow` is bounded by config (`workflowRE`).
The two `time_to_*` families put bucket bounds on the objective's thresholds (600 s and 1200 s
among 120, 300, 600, 900, 1200, 1800, 3600, 7200), so the alert reads exact shares, not an
interpolation.

### Status comment (`internal/factory/reconciler/status_comment.go:33`)

`Path: implementer ✓ · scoper ✓ · implementer ✓ · reviewer ✓` becomes
`Path: implementer ✓ 28m · scoper ✓ 3m · implementer ✓ 16m · reviewer ✓ 22m`, rendered by a
dedicated `summary.StripWithDurations(fl)` called only from `reconciler/status_comment.go` using
each node's `StartedAt` and `EndedAt` (A4). `summary.Strip` stays unchanged so `maku status`,
Slack and the web UI are unaffected.

### Chart (`charts/agent-factory/files`)

| File | Addition |
|---|---|
| `rules/recording.yaml` | the 7-day share of `standard`, `le50` tasks ready within 600 s, and within 1200 s |
| `rules/factory.yaml` | `MakuFactorySmallChangeSlow`, warning: the first share under 0.5 or the second under 0.9, with at least 10 tasks in the window, for 1 hour (A5). Its annotation points at the per-phase panel |
| `dashboards/agent-factory.json` | "Where a run's time goes": `run_phase_seconds` stacked by phase, per role; conversation seconds per step by model alias; the two shares against their targets |
| `tests/monitoring` | a rule test for the alert: fires below either target, stays silent under 10 tasks |

### CI budget (`hack/quickstart/e2e.sh`)

The quickstart end-to-end job already runs one task against a stub model
(`maku run … 'quickstart-e2e: change nothing'`, under `timeout 900`). After the run it reads the
run's timings summary from the room and fails when the harness's own phases (`boot`, `clone`,
`conversation`, `other`) exceed a budget (A6).

The budget is a constant in the script with the date and the measurement beside it. Because the
measurement reads `run_timings` from the room, the baseline runs after `room_timings` and harness
emission land: ten runs of the job on CI, budget set at the 95th percentile plus 30%.
A change that needs more raises the constant in the same pull request, where a reviewer sees it.

This covers the run controller, the bridge and the harness. It does not cover the factory's own
transitions between runs, which the alert watches in production.

## What this cannot tell

The objective can be missed for a reason outside maku: a slower model, a slower cluster, a
repository's own suite. That is the point of the phases: `conversation` seconds per step by alias
names a model, `install` and `checks` name a repository, `boot` names the cluster. The first weeks
of data may show the 10-minute target needs a faster default model, which is a configuration
decision, not a code change.

## Tests

- `agent_run`: the summary's phases add up to the run's wall-clock within a second; an unexposed
  tool does not fail the run; a signalled run still tries once.
- `internal/mcp`: `room_timings` refuses an unknown phase, a negative or oversize number, any
  string; it is on no model's list.
- `internal/factory/reconciler`: a run's end fills `timings` and `StageRecord.seconds` once;
  a run without a summary records its duration only; the A1 instant is counted once per task
  across reconciles.
- `fmetrics`: every label value comes from a closed set.
- `summary` and `narrate`: `StripWithDurations` with and without timestamps, and `Strip` unchanged.
- Chart: the alert's rule test; `helm lint --strict`; the dashboard checks in `tests/monitoring`.

## Reader pages

`website/content/docs/operate/` (the alert and its runbook entry, the dashboard panel),
`reference/narration.md` (the path line), `operate/upgrading.md` (three new status fields).

## Settled against the codebase

- **The event's carrier.** `room_timings` is an `:8090` MCP tool (not a bridge `:8443` event), so
  it uses `envelope.Message` with `KindRunTimings` (`"run_timings"`), `DeliveryNone` and
  `Timings *RunTimings`, matching `room_judge` and `room_integration`. `summary.go` ignores unknown
  message kinds, and `metrics/mcp.go` accepts `room_timings` via `mcpToolRE`.
- **Pod start.** `RunRecord.started` is set at claim creation (`implement.go:200,495`), so
  `finished - started` already includes pod scheduling and image pull; the gap against the harness
  phases is pod startup and teardown overhead, without adding a separate CRD field.

## Not in this spec

- The room page and `maku status` rendering a task's waterfall: the data is on the Task; the
  views are a later change.
- A latency objective for other workflows or larger diffs: the histograms carry their labels, so
  a second objective is a rule, not code.
- Per-turn or per-tool-call timings: the trace store has them where tracing is on.
