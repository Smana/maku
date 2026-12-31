# Workflow fixes and settings: design

**Status:** decided with the owner (grilling session, 2026-12-31); not built. Rows marked "proposed" were not asked: check them.
**Scope:** `internal/humanapi` (Start), `internal/factory/reconciler` (`depends.go`, `split.go`, `reconciler.go`), `internal/factory/config`,
`internal/factory/fence`, `internal/factory/forge`, `internal/factory/resources`, `internal/factory/catalogue`, the `maku` CLI, `web/src` (New task
form, a repository page's Workflows section), and everything named `coordination`.
**Not here:** projects that start their own issues ([design](2026-12-31-projects-that-run-design.md)) and the Workflows page
([design](2026-12-31-workflows-page-design.md)). Both wait for 1 April (WS9).

Facts are as of `f206a52d`, 2026-12-31.

## In short

- Pressing Start twice files a plan once.
- A task that waits has a room that says what for, and is never started or dropped by mistake.
- Changing one setting of a shipped workflow changes that setting only.
- A repository picks its workflow in its own file.
- Coordination goes.
- Maku serves 20 repositories instead of 8.

## What is wrong today

Each row was reproduced, with a throwaway test or on a rendered page.

| # | Fault | Effect |
|---|---|---|
| F1 | An entry for a shipped workflow that sets one key replaces the whole workflow | `careful` with only `models` loses its planner, split, code search and judge, with no warning. `standard` loses its step-up |
| F2 | A `loops.careful` row with only `models`, which the reference allows, does the same. A `loops.default` row with only `stallSteps` does it to all three | Same |
| F3 | A person finishes the issue a task waits for, and closes it | The waiting task ends `dependency_dropped`. Starting it again ends the same way |
| F4 | A person finishes one part of a split | The whole task closes as `child_dropped`; the other parts never start |
| F5 | The change a task waits for is merged, then reverted | The task starts anyway |
| F6 | A task waits for `acme/lib#12` | Read as issue 12 of its own repository |
| F7 | A waiting task has no room | The project page shows it as "Open", with a link to "No such room" |
| F8 | A repository page's Workflows section leaves things out | No step-up, judge, split or plan approval |
| F9 | Start files every issue of the plan each time it is pressed | A plan of three that fails at the third leaves two running. The next press files five issues in all; one more press after that success, eight. Every copy runs and costs money. The page, `maku start` and the coding agent's `start` share this code |
| F10 | Past eight repositories, the factory refuses the first one by name, not the new one | On the reference platform, which has eight, a ninth would stop `ai-native-ref` |
| F11 | `maku_factory_github_rate_remaining` is documented and never set | Nothing warns before GitHub's hourly allowance runs out |

## Decisions

| # | Decision | From |
|---|---|---|
| WS1 | **A key you leave out comes from the shipped workflow**, so an upgrade can improve it | Q9 |
| WS2 | **What an upgrade changes in those keys is shown before you apply it** | Q9 |
| WS3 | **A repository picks among the platform's workflows** in its own file, and says whether to write tests first and whether to approve plans. It cannot define a workflow or raise a budget | Q12 |
| WS4 | **An issue closed as completed is done**, whoever did the work | Q5, Q15 |
| WS5 | **A reverted change is not done.** What waits for it keeps waiting | Q15 |
| WS6 | **Dropping an issue asks what to do with the ones behind it** | Q5 |
| WS7 | **Coordination is removed** before any project work | Q8 |
| WS8 | **The limit of eight repositories goes up** | Q15 |
| WS9 | **Only this design is built before 31 March.** The pause stays | Q14 |
| WS10 | **A waiting task has its room from the start.** The task reference already promises it | Proposed |
| WS11 | **A plan is filed once**, however often Start is pressed | Proposed |
| WS12 | **A maintainer can start a waiting task anyway**, so nothing stays stuck | Proposed |
| WS13 | **Each run records what the April pages will show**: its workflow's version and its tokens by kind | Proposed |

## 1. A plan is filed once

`startHandoff` files the slices in order and never looks at what this plan already filed.

| Press | Result |
|---|---|
| The first | Files every slice |
| Again after a failure | Files only what is missing |
| Again after a success | Files nothing, and answers with the same issues |
| Twice at once | The second answers "This plan is already being started" |

The broker records each slice before it calls GitHub, and its issue number after. If the first record has no second one, the
next press looks for that issue among the App's newest ones, by title, before it files it again.

After a failure the page says what happened: "2 of 3 issues are started: #101 and #102. GitHub refused the third. Press Start
to file it." A plan that is already started shows its issues, not a Start button.

## 2. A task that waits

**The room comes first.** `triaged` makes the room, then looks at what the task waits for. The room sits in the list's
Waiting group and says "Waits for #12", with a link. That fixes F7, and lets a waiting task ask a question like any other.

| The issue it waits for | The waiting task | Its room says |
|---|---|---|
| Is open | Waits | "Waits for #12" |
| Was reverted after its merge | Waits | "Waits for #12: its change was reverted" |
| Its pull request merged | Starts | |
| Was closed as completed, by anyone | Starts | "#12 was closed as completed by @sam" |
| Was closed as not planned, or as a duplicate | Asks | "#12 was dropped" |
| Is deleted or moved | Asks | "Maku can't find #12 any more" |

An issue in another repository (`acme/lib#12`, F6) is never read as #12 here. The start label is refused, with a comment: "Maku
can't wait for acme/lib#12 yet. Start this issue once that work is done, without that line."

The rows are checked with the revert first: Maku's own revert leaves the issue closed as completed. A revert made with
GitHub's button counts too; the merge gate already finds those (`MergedReverts`), and the read happens only when the task is
about to start. A reverted issue is done again once it is closed or merged after the revert. A read that fails waits and is
tried again.

**Asking** puts the task in Needs you, with two buttons:

> **#12 was dropped.** This task was waiting for it, and 2 more wait behind this one.
> **Start anyway** · **Drop all 3**

They are today's retry and today's stop with discard, so `maku retry`, `maku cancel --discard` and Slack work too. If #12 is
reopened, or closed as completed after all, the question goes away by itself. **Start anyway** is also offered on any task
that waits (WS12).

**Splits follow the same table.** A part a person finishes counts as merged. A part that is dropped or reverted asks on the
parent task, instead of closing everything.

## 3. Coordination goes

Coordination drafts one change across exactly two public repositories. In this release it can confirm a plan and never starts
one. It is larger than Q8 said: 142 files go whole, 24,379 lines (10,606 of code, the rest tests and their data), and about 200
other files lose a few lines each.

| What goes | Use instead |
|---|---|
| Drafting a plan: `coordination_plan`, `coordination_draft`, and a Slack mention that names two repositories | One issue in each repository, under one [project](../../../website/content/docs/use/repositories/projects.md). From April, a [project that runs](2026-12-31-projects-that-run-design.md) |
| The final check across both repositories | An ordinary last issue |
| `maku coordination checkout` | `gh pr checkout` in each repository |
| `coordination` in the factory's and the broker's config, `broker.coordination` in the chart | Nothing: remove the block |
| Its panel, routes, metrics, alerts and dashboard panels, and its fields on a Task | Nothing |

- **What others use moves first**, in its own commit: how a run's cost counts against a cap (`RunCharge`), and the request
  helpers in `internal/factory/api`, `internal/humanapi`, `internal/runrequest` and `internal/maku`.
- **A leftover block is refused**, `mode: off` included: "coordination was removed: a project groups the issues of one feature
  across repositories. Remove the block". The factory and the broker say it at start, and the chart when it renders: today it
  would drop the value without a word.
- **Stored tasks.** Only a factory with `mode: plan` has any. They are deleted before the upgrade, because the new CRD drops the
  field that tells them apart. One that is left does nothing until someone stops it.

  ```bash
  kubectl get tasks.maku.ogenki.io -A -o json |
    jq -r '.items[] | select(.spec.kind) | "\(.metadata.namespace) \(.metadata.name)"' |
    xargs -r -n2 kubectl delete tasks.maku.ogenki.io -n
  ```
- **Rooms keep their history**, and the database keeps its column for one release, so a rollback works.
- **The reference platform** sets it in one place, aws-0's broker (`mode: plan`), and its factory never did: no stored task. The
  pull request that upgrades it removes the block and the two CI checks that name it.

## 4. A shipped workflow keeps its settings

The reference platform's `standard` and `careful` take 19 lines today, to change some models and efforts. These six lines give
the same workflows:

```yaml
workflows:
  standard:
    models: {reviewer: gemini-standard}
    effort: {reviewer: medium}
  careful:
    models: {scoper: gemini-standard, reviewer: gemini-standard}
    effort: {scoper: low, reviewer: medium}
```

| In an entry named `quick`, `standard` or `careful`, you write | You get |
|---|---|
| `models`, `effort`, `budget`, `stepUp` or `description` | The shipped workflow, with those keys changed. `models` and `effort` change role by role |
| `overrides` (new) | One stage's settings changed, the rest kept |
| `stages`, or the older `template`, `tier`, `loop` or `checks` | A workflow complete as written, as today |

```yaml
workflows:
  careful:
    overrides:
      implementer: {judge: none}      # no judge
      reviewer: {maxRounds: 3}
      scoper: {split: {maxParts: 1}}  # plan, but never split
```

- `overrides` takes the keys a stage takes today: `checks`, `search`, `stall`, `judge` and `maxRounds` for the implementer,
  `maxRounds` for the reviewer, `split.maxParts` for the scoper (1 means never split).
- `none` removes an inherited `stepUp` or `judge`. The word is already reserved for both.
- To add or remove a stage, write `stages`. `stages` with `overrides` is refused, and so is an override of a stage the
  workflow does not have.
- A budget that makes a step-up impossible is refused with the fix: "quick steps up to standard, whose budget is now lower:
  set `workflows.quick.budget` to light, or `workflows.quick.stepUp` to none".
- A `loops` row with only `models` changes the models. `loops.default.stallSteps` applies to every workflow that stops on a stall. Any other row
  still replaces the shipped workflow, and now says at load what that loses. It is refused in the release that refuses
  `templates`.

**See what you run, and what an upgrade changes.** One offline command, for a terminal or for CI:

```console
$ maku workflow show careful --config factory.yaml resources/*.yaml
careful, up to $13.60
  models.scoper           gemini-standard   yours
  effort.scoper           low               yours
  scoper.split.maxParts   4                 shipped
  implementer.judge       evidence          shipped
  ...
```

With `--since v0.67.0`, it prints only the settings you take from a shipped workflow that changed since that release. If a
later release dropped the judge from `careful`, it would print:

```console
$ maku workflow show --since v0.67.0 --config factory.yaml resources/*.yaml
careful   implementer.judge   evidence -> none   shipped, changed in v0.68.0
```

It runs with the new release's binary on the pull request that upgrades, next to `maku config validate`, which the upgrade page
already asks for. The binary carries the past definitions, and a test fails when a shipped workflow changes without a new
entry. On the reference platform it is one more line in `task factory-config`, which CI runs.

**Recorded now, shown in April (WS13).** Each task records a hash of the workflow it runs, as merge policies already do, and each
run its tokens by kind: input, cached input, output. The meter reads all three today and keeps only their total. Without this,
the Workflows page would open with no history and could not price a change of model.

## 5. A repository picks its workflow

```yaml
# .github/maku.yaml
factory: agent-factory
workflow:
  default: careful   # one of the platform's workflows
  testFirst: true    # write the tests before the code
  planGate: ask      # approve each plan before any code
```

The first that is set wins: the issue's `workflow:` label, this file, the platform's `Repository`, then `standard`.

- **The platform keeps the money.** `budget`, `stepUp`, `planGateHours` and `small` are refused here, with where to set them.
  A repository that picks `careful` still stops at the budget its `Repository` sets. Where the platform set none, a task may
  spend `careful`'s $13.60, as a maintainer can already allow for one issue with the label `workflow:careful`.
- **The pull request says what changes**, in the `maku/config` check that exists: "Default workflow: standard to careful. A
  task may now spend up to $13.60 instead of $5.10." An unknown name fails it and lists the platform's workflows. So does
  `testFirst` where the platform has no `merge.contractCheck`.
- **An agent cannot merge this by itself:** no automatic merge touches `.github/`.
- **It is live within five minutes of the merge.** A block that does not parse keeps the last good one, and never changes who
  owns the repository.
- **The repository page says where the value comes from:** "Default workflow: careful, from .github/maku.yaml".

## 6. What you see

| Where | Today | After |
|---|---|---|
| Workflows section | Roles only | Each stage with what it does, the judge, the split, plan approval, rounds, and "If a check fails, moves to careful once, up to $13.60" |
| New task, amount | "up to $20.40", not labelled as a total | "up to $5.10 each, $20.40 in all" |
| New task, summary | "4 pull requests will be filed in order" | "Maku files 4 issues. Each one starts when the ones it waits for have merged." |
| New task, order | "Slice 2 of 4 · waits for #1", which reads as issue 1 | "2 of 4 · starts after 1" |
| New task, layout | Every slice's full text, then the workflow and Start, three screens down | Titles and order, then the workflow and Start. Each text opens on click |
| Shipped `careful` | "Scoped first, judged before review." | "Planned first, judged before review." |

## 7. More repositories

Estimated from the code, not measured on a live factory: an idle repository costs 252 GitHub requests an hour with two replicas,
and eight busy ones can reach 6,072. GitHub allows an App at least 5,000 an hour for each owner.

1. **Repeat reads become free.** Each REST read sends the `ETag` of its last answer, which only two lists do today. Tried on
   the five reads that cost most: GitHub answered 304 and did not count them.
2. **The limit goes from 8 to 20.** What is sized by it still fits: the routines' state would take about 625 KiB of the
   1 MiB a ConfigMap holds.
3. **Past the limit, the newest repository is refused**, and says so: "This factory serves 20 repositories, its limit". One that
   is already served never drops out.
4. **The remaining allowance is measured** from GitHub's own answers, with an alert under 20%.

## Order of work

One pull request each.

| # | Pull request | Fixes | Release |
|---|---|---|---|
| 1 | A plan is filed once | F9 | Patch |
| 2 | A task that waits | F3 to F7 | Patch |
| 3 | The newest repository is refused; the allowance is measured; repeat reads are free; the limit is 20 | F10, F11 | Patch |
| 4 | Coordination goes | | Minor |
| 5 | A shipped workflow keeps its settings; `maku workflow show`; what each run records (WS13) | F1, F2 | Minor |
| 6 | A repository picks its workflow | | Minor |
| 7 | What you see | F8 | Minor |

## At the upgrade

- **A shipped workflow with only a few keys gets the rest back.** `careful` with only `models` plans, searches and is judged
  again, and a task may spend up to $13.60. `maku workflow show` tells you first.
- **A `coordination` block stops the start**, even with `mode: off`. Remove it, and delete the stored tasks first (part 3).
- **Upgrade the factory before a repository uses `workflow:`.** An older factory reads that file as invalid: it keeps working on
  the repository, but pauses its automatic merges.

## Tests that prove it

| Part | Test |
|---|---|
| 1 | GitHub fails at the third slice, then Start twice more: three issues in all. Two presses at once: one set |
| 2 | One case per row of the table, for a task and for a split part. A revert by Maku and one by GitHub's button. The project page links to the room |
| 3 | The factory, the broker and the chart each refuse the block, `mode: off` included. The name is left only in history pages, and every other test still passes |
| 4 | Each key alone keeps every other setting. The reference platform's 19 lines and its 6 compile to the same workflows. `--since` against a changed definition |
| 5 | The order of the four sources. An invalid block keeps the last good one and the owner. Refused keys name where to set them |
| 6 | One case per stage setting, and the amounts for one and for four pull requests. The New task page on a phone |
| 7 | A repository past the limit: the served ones stay. A second read that changed nothing is not counted |

## Left out

- **A `from:` key** to base your own workflow on another. Nobody needs it yet: `thorough` is written in full.
- **A switch that stops repositories from choosing.** The platform's `budget` already bounds what they can spend.
- **Editing a workflow from the web UI.** The [Workflows page](2026-12-31-workflows-page-design.md) gives YAML to copy.
