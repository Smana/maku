# Workflows page: design

**Status:** decided with the owner (grilling session, 2026-12-31); not built. Starts on 1 April 2027, or earlier if an outside user asks. Rows
marked "proposed" were not asked: check them.
**Scope:** `web/src` (a new page), `internal/humanapi`, `internal/factory/api`, `internal/factory/catalogue`, `internal/factory/stages` (the dry run).
**Builds on:** [workflow fixes and settings](2026-12-31-workflow-fixes-and-settings-design.md): settings that say whether they are yours or shipped, and
what each run records (WS13).
**Not here:** saving a workflow from the web UI, and picking a repository's workflow, which its own file does (WS3).

Facts are as of `f206a52d`, 2026-12-31.

## In short

One page shows what each workflow runs, where a failed task goes next, how it has done, and which settings are yours. You click a stage, try a change,
and copy the YAML.

<img src="assets/2026-12-31-workflows-and-projects/workflows-page.png" alt="Four workflows, one under the other: quick, standard, careful and thorough. The same stage is always in the same column. An arrow shows where a failed task goes next. The careful reviewer is open: model, effort and rounds, an estimate, and the YAML to copy." width="720">

The merged counts and costs in the picture are the reference platform's, on 23 December. The $0.12 is an example.

## Evidence

| Fact | Where |
|---|---|
| No page shows a workflow's stages with their models, efforts and rounds | The Workflows section lists role names; the catalogue API does not carry the rest (`internal/factory/catalogue/offer/offer.go`) |
| No page, API or command says how a workflow has done | The figures of 23 December were counted by hand from the `Task` objects |
| Telling 60% merged from 80% takes about 80 tasks on each side; from 70%, about 350 | Standard sample size, 95% confidence, 80% power. The reference platform had 147 ended tasks |
| The dry run prices past tokens only | It ignores the model, the effort, the rounds and the judge |

## Decisions

| # | Decision | From |
|---|---|---|
| WP1 | **All workflows in one column**, the same stage always in the same place, an arrow to where a failed task goes | Q10 |
| WP2 | **Plain facts, no verdict**: merged tasks, typical cost and typical time, before and after your last change | Q11 |
| WP3 | **Nothing is saved from the page.** It gives YAML to copy, as the merge policy page does | Q10, and the [review of 14 November](2026-11-14-workflows-review-design.md) |
| WP4 | **Built from 1 April** | Q14 |
| WP5 | **A task counts in the workflow it ended in**, and the row says how many moved on to the next one | Proposed |
| WP6 | **No new link in the header.** The page opens from a repository's Workflows section, from a room's workflow name and from System | Proposed |

## What a row shows

- **Stages:** planner, tests first, implementer, judge or your own read-only role, reviewer. Each says its model, its effort, and what it does: "splits
  into up to 4 parts", "with code search", "2 rounds". A stage that runs only where a repository asks is dashed.
- **"Yours"** marks a setting you wrote. The rest comes from the shipped workflow.
- **The ceiling**, and where the workflow is the default: "default in 5 repositories".
- **The arrow** to the next workflow says "if it fails", and the row it points to has the name and the ceiling. When the next one is not the row
  below, a sentence says it in full: "If it fails, moves to careful once, up to $13.60". Nothing when a failed task goes to a person.

On a phone the stages stack in one column, and nothing scrolls sideways (checked at 390 px).

## How it has done

> **57 of 93 merged** (61%), 36 more moved on to careful. Typical cost **$0.63**, typical time **41 min**.

Once its settings have changed, the row has two lines:

> **Before:** 57 of 93 merged (61%), 36 more moved on to careful. Typical cost $0.63, typical time 41 min.
> **Since your change, first used on 3 Jan:** 12 of 20 merged, 9 more moved on to careful. $0.58, 38 min. Too few tasks to compare.

(The times and the last line are examples.)

- **"Moved on"** keeps the percentage honest. On the public record of 23 December, 66 of the 109 tasks that stayed in `standard` merged (61%), but
  145 had started there, which makes 46%.
- "Typical" is the median of the merged tasks, from ten on, as on the public record. Time runs from the task's first run to its merge.
  Both include what a task did in another workflow before it moved on, so `careful` by itself costs less than its row says: the reader page says so.
- A change is a new hash of the workflow (WS13), whether you made it or an upgrade did: "Since an upgrade". Nothing records the day it was made, so
  the line gives its first run. With no task ended before it, there is nothing to compare, and the row keeps one line.
- A new model behind the same name is not a change: Maku doesn't see it. Nor is another model for a budget (`tiers`): the hash covers the workflow's
  own settings. The reader page says both.
- With fewer than 80 tasks on either side of a change, the second line has no percentage and ends with "Too few tasks to compare": even 20 points
  of difference can be chance. With fewer than 20 tasks in all, the row shows no percentage either and also ends with "Too few tasks to compare."
- When more than half of a workflow's tasks failed in another one first, its row says "It gets the harder tasks", so nobody ranks it against the one
  before it. On that record: 36 of 42 in `careful`, none in `standard`.
- The numbers cover only the repositories you can read, and the page says so.

## Trying a change

Clicking a stage opens its settings under the row. Changing one shows two things:

| Shown | From |
|---|---|
| An estimate: "About $0.12 less per task, if it uses as many tokens as in your last 20 tasks. This says nothing about quality." | The dry run, taught to price a model from the tokens each run records (WS13). For an effort, a number of rounds or another judge: "Maku can't estimate this". A model without a price is named. When GitHub does not say whether you can read a repository, there is no estimate: it would miss some of your tasks |
| The workflow's whole entry, in its short form | The same code that reads the config, so what you copy loads. A change that would be refused shows why |

**Copy careful** copies the entry, which starts with `workflows:`. Paste it under `spec` in the `Factory` object, in place of any `careful` there. **Back to
shipped** removes your settings for that stage. On a phone the settings open right under the stage you tapped.

The implementer's model and effort have no control here: they follow the budget, for every workflow alike. The panel says which setting holds them.

## API

`GET /api/workflows`, served from the factory's `GET /v1/workflows`: each workflow's stages with every setting and its origin, its ceiling, its next
workflow, where it is the default, stage `choices` for the try-a-change panel, and its results for the viewer's repositories. Any signed-in person who can read one repository may call it.
`POST /api/workflows/dry-run` backs the try-a-change panel: it accepts the short form and answers with the estimate, rendered YAML, or the refusal's own words.

## Phases

One plan each.

| Phase | What you get |
|---|---|
| [1](../plans/2026-12-31-workflows-page-phase1-the-page-plan.md) | The page, with every stage, setting and origin |
| [2](../plans/2026-12-31-workflows-page-phase2-results-plan.md) | How each workflow has done, before and after its last change |
| [3](../plans/2026-12-31-workflows-page-phase3-try-a-change-plan.md) | Trying a change, with its estimate and YAML |

## Left out

- **Replaying past tasks on two versions.** Ten tasks cost about $13 with `standard` and $45 with `careful`, and show only very large differences.
- **An A/B test.** It would take about 700 tasks.
- **Saving from the page.** Workflows live in Git, with their review.
