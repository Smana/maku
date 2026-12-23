# Workflow guarantees: design

**Status:** decided with the owner (grilling session, 2026-12-23); not built. Planned in
[its plan](../plans/2026-12-23-workflow-guarantees-plan.md), whose deviations table lists where the prototype differs from this page.
**Scope:** `internal/factory/reconciler` (`scoper.go`, `plangate.go`, `watch.go`, `requires.go`, `profile.go`, `stepup.go`, `team.go`, `effects.go`),
`internal/factory/config`, `internal/factory/catalogue`, `internal/factory/narrate`, `api/factory/v1alpha1` (`Task` status), the harness's judge usage,
`scripts/public-record.py`, and the reader pages on plans, workflows and the config reference.
**Builds on:** [workflows review](2026-11-14-workflows-review-design.md) (WF1 to WF13) and
[required stages at triage](2026-12-09-required-stages-at-triage-design.md).
**Siblings:** [evidence and promotion](2026-12-23-evidence-and-promotion-design.md), and [merge gate safety](2026-12-23-merge-gate-safety-design.md) (ids MS1 to MS7),
which also holds the record of the questions, Q1 to Q15.

Facts are as of `9fe288c3`, 2026-12-23.

## Conclusion first

Two promises become true. **A plan-first task writes no code before a plan is approved. The merge gate counts a stage only when the stage recorded its
result.** Settings that do nothing are refused. Nothing new is offered: this is a feature-pause change.

## What is wrong today

Each row was reproduced by a failing test in a scratch copy.

| # | Fault | Effect |
|---|---|---|
| F1 | `planGateApplies` is read only when the scoper's scope is `ready` | On a plan-first task, a scoper that reaches its budget or its tool-call limit, or hands off no scope, starts the implementer with no plan. So does a question followed by `/factory retry` |
| F2 | After `plan_revision_limit`, `/factory retry` goes to the implementer | It codes the plan its author rejected twice |
| F3 | `missingRequiredStage` infers. `plan`: a scope exists, even `failed`. `judge`: a judge is configured | With a live class, `requires: [plan]` or `[judge]` arms with neither having happened |
| F4 | A judge required by the diff arrives after the only run that could hold it | The room says "running judge". None runs |
| F5 | A step-up rebuilds the workflow and forgets the stages the policy added | `quick` + `judge` → `standard`: paid for, then `required_stage_missing` |
| F6 | Texts quote the workflow's ceiling, the task gets the repository's cap | Announced $13.60, given $1.00. Then `/factory retry deeper` is offered and refused |
| F7 | Review rounds are counted once for every reviewer role | A custom reviewer's change request uses up the built-in reviewer's rounds. The reference platform's `thorough` has two reviewers |
| F8 | `gate: {when: always}` and `small.mode: live` are validated and never read. `allowed: true` is ignored for a scoper and half-read for a reviewer | A platform believes it is protected |

**Exposure on the reference platform:** F1 and F2, since `plan-first` is offered, and F7. No live policy there requires a plan or a judge, and no `Repository` or `Factory` object uses a setting of F8.

## Decisions

"Assumed" rows were listed to the owner at Q15 and accepted.

| # | Decision | From |
|---|---|---|
| WG1 | **No approved plan, no code**, on a plan-first task. Any other end of the scoper stops the task and says so | Q8 |
| WG2 | **A retry of a plan-first task goes back to planning**, with the last note, until a plan is approved | Q8 |
| WG3 | **`/factory plan skip`** starts the code without a plan. Maintainers only. It never satisfies a policy that requires a plan | Q8; the command is assumed |
| WG4 | **Each required stage records its result, run and commit** on the Task. The gate reads that record and nothing else | Q9 |
| WG5 | **A stage required too late goes to a maintainer**, the judge included | Assumed |
| WG6 | **A step-up keeps the stages a policy required** | Assumed |
| WG7 | **The repository's cap beats a step-up.** Maku offers only a step that fits, and every text quotes the enforced ceiling | Assumed |
| WG8 | **Each reviewer role has its own rounds** | Assumed |
| WG9 | **Settings that do nothing are refused at load**, with what to use instead | Q10 |
| WG10 | **`careful` and the judge are measured from real use**, reviewed on 31 March 2027 | Q11 |

### WG1 to WG3: plan-first

```mermaid
stateDiagram-v2
  [*] --> Planning
  Planning --> PlanReview: a plan, or a plan with assumptions
  Planning --> Stopped: budget, tool-call limit, no plan
  PlanReview --> Coding: approved
  PlanReview --> Planning: revise, once
  PlanReview --> Stopped: revised a second time
  Stopped --> Planning: /factory retry
  Stopped --> Coding: /factory plan skip (maintainer)
```

- **Stopped** is `Escalated` with a new reason, `plan_missing`: "no plan was produced: the planning agent ran out of budget". Its next step names both commands.
- **A question, then `/factory retry`:** the plan with its assumptions is shown for approval. Today it is coded.
- **A retry after the second rejection** gives one more planning run, with the last note in its brief, and one more revision. `/factory retry deeper` keeps its meaning and also returns to planning.
- **`planGate: auto`** approves a `ready` plan only, as today. It does not approve a missing one.
- **`plan skip`** is recorded as such, with who asked. Under a live policy that requires a plan, the gate then says `required_stage_missing`.
- A task that is not plan-first keeps today's rule: a scoper that fails open lets the implementer start, and the room says the scope was not checked.
- `/factory plan split` on a plan with no split answers "no split was proposed" and stays in review.

### WG4 and WG5: the record

`Task.status.stages[]` exists and holds each stage's cost and effect. It gains three fields:

| Field | Holds |
|---|---|
| `result` | `passed`, `failed`, `skipped`: a closed list |
| `run` | The run that produced it, or empty for a person's approval |
| `commit` | The head it speaks about. Empty for a plan, which has none |

| Stage | `passed` when | Bound to a commit |
|---|---|---|
| `plan` | A person, or `planGate: auto`, approved the plan. An approved split passes for its parts. Without a plan gate: the scoper handed off a `ready` scope | No |
| `tests` | The contract was accepted | Yes: the contract's commit. The gate's own contract row still checks it against the head |
| `judge` | The completion judge ruled the work done, in a run | Yes, and it must be the head |
| `review` | The built-in reviewer approved | Yes, and it must be the head |

- **The gate:** for each stage of `requires`, a `passed` record, on the head where the stage is bound to one. Anything else is `required_stage_missing`, and the hand-off names the stage and what is recorded.
- **A rebase or a CI fix run** moves the head. The review is bound as today, by the existing verdict rules. A judge's record is renewed by the run that moves the head. A push with no judged run leaves
  the stage missing, so a maintainer decides.
- **Too late:** the diff requires a judge after the last implementer run. It is recorded in `requires.unmet`, as `plan` and `tests` are today, and the room says "a maintainer decides", not "running judge".
- **Tasks in flight at the upgrade** have no records. A required stage reads as missing, so a maintainer decides. No live policy on the reference platform requires a plan or a judge.
- The task page and `maku status` show the result beside each stage that already appears. No new page.

### WG6 to WG8

- After a step-up builds the new workflow, the stages of `status.profile.requires` are applied again by the same function triage uses.
- `EffectiveBudgetTier` is the only source of a ceiling for the step's announcement, the offer and the catalogue. A step whose first run does not fit under the cap is not offered, and an automatic one does not
  happen. The text says the repository's cap stopped it.
- "Scoped first" goes from the step's text when the next run is the implementer.
- Rounds are counted by role: each role's `maxRounds` applies to its own change requests. The task's budget and the revision limits still bound the whole.

### WG9: refused settings

| Setting | The message says |
|---|---|
| `gate: {when: always}` | Not supported yet. Use the `plan-first` label, or `gate: {when: plan-first}` |
| `small.mode: live` | Not supported yet. Use `shadow` or `off` |
| `allowed: true` on a stage, and `addStages` | Not supported yet. Define a workflow with the stage and choose it with `workflow.default` |
| `{role: tester}` with no `merge.contractCheck`, in the repository's default workflow or one of its schedules | Set `merge.contractCheck`: every task would end `contract_check_unset` |
| A `loops.<name>` row for a workflow written as `stages`, for every key but `models` | The row is ignored: move its settings to the stages. `models` is read from it, so it stays |

The CRD keeps the enum values for now: admission would refuse an object already stored, and the factory's own load gives a better message in the `Accepted` condition. Before any refusal ships, a test loads the reference platform's config, copied into
`testdata`. Dead code behind these settings is deleted with them (`MaxReviewRoundsFor`, `SmallBudget`). `split.parallel` is documented where it is read: in `loops`, not on a workflow.

### WG10: measure from real use

- **Where it stands**, from public data on 23 December, since 26 September: `careful` ended 41 tasks after at least one run, 21 merged, median $2.26. `standard` ended 93, 57 merged, median $0.63. The tasks were
  not the same, so this compares nothing yet.
- **The judge's cost** is its own line in `stages[]`. Each response of the judge carries its token usage, which the harness does not read today. It will report those tokens apart, and the implement stage will no longer include them.
- **The public record** gets a table per workflow: tasks, merged, median cost, and runs after the first. It reads the workflow from the status comment, so only public data is used. A workflow with fewer than 10 finished tasks prints its
  count and no rate.
- On 31 March, with the feature pause: keep, change or remove the judge. The review is a line in the [adoption programme](2026-12-22-adoption-programme-design.md)'s list for that date.

## Alternatives refused

| Instead of | Why not |
|---|---|
| WG1: plan once more, then stop | Usually pays twice: most of these ends are a budget that was too small |
| WG1: continue and warn | "Nothing changes until you decide" becomes "usually" |
| WG4: correct each check alone | The next stage starts with the same fault |
| WG9: build the settings | New behaviour to test and document during the pause, and nobody uses them |
| WG10: run the planned comparison | Model budget and review time spent on duplicate pull requests |

## Acceptance

1. A plan-first task whose scoper ends `budget-run`, `budget_calls` or without a scope is `Escalated`, `plan_missing`. No implementer run exists.
2. A question, then a retry: `plan_review`, with the assumptions shown.
3. Two rejections, then a retry: a scoper run. Never an implementer run.
4. `/factory plan skip` by a non-maintainer is refused. By a maintainer, it starts the implementer and records `skipped`.
5. With a live class and `requires: [plan]`, scope states `failed`, `missing` and `assumed` do not arm. With `requires: [judge]`, a configured judge with no verdict does not arm.
6. `quick` with a required judge, stepped to `standard`, still carries the judge.
7. With a $1.00 cap, no text names $13.60 and no refused command is offered.
8. `security-reviewer (1)`, then `reviewer (1)`: each may ask for one change.
9. Every row of WG9 fails the load with its message, and the reference platform's config loads.
10. A task's `stages[]` shows the judge's cost apart, and the sum over stages does not change.

## Rollout

| Pull request | Holds | Needs |
|---|---|---|
| 1. Plan-first | WG1 to WG3 | Nothing: the reachable fault, first |
| 2. Stage records | WG4, WG5, WG6 | 1, and the merge gate safety pull request with MS3 and MS4: both change the decision's order |
| 3. Budgets and rounds | WG7, WG8 | Nothing |
| 4. Refused settings | WG9 | Nothing. An upgrade note lists the five messages |
| 5. Measurement | WG10 | 2, for the judge's cost. The broker, the factory and the harness images release together |

## Not here

A plan required of every task, size-aware ceremony, and optional stages per repository: features, after the pause. `tests` and `review` keep their present meaning.
