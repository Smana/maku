---
title: "Plans, splits and deeper runs"
linkTitle: "Plans, splits, deeper runs"
weight: 90
diataxis: how-to
description: "Hand over work bigger than one pull request: whole plans with dependencies, plan-first tasks, splits run one or two parts at a time, step-ups and Run again deeper, a pinned model, and review or report tasks."
aliases:
  - /docs/use/plans-and-splits/
---

Most tasks are one issue, one pull request. This page covers the rest: work that needs several
pull requests, work you want planned before anyone writes code, and a task that needs a stronger
workflow or model.

| You want | Use |
|---|---|
| A feature in 2 to 20 pull requests you can describe now | [A whole plan](#whole-plans) |
| A feature in several repositories | [A plan in a project](#plan-in-a-project) |
| A plan you approve before any change | [Plan first](#plan-first) |
| The factory to cut a wide issue into parts | [A split](#splits) |
| A failed or shallow run tried again, harder | [Run again deeper](#step-up) |
| One model for a task | [`model:<alias>`](#model) |
| A review of a person's pull request, or findings without a change | [Review and report tasks](#outcomes) |

## Whole plans and dependencies {#whole-plans}

A plan is 2 to 20 issues, each a pull request that compiles, passes CI and merges on its own. Your
coding agent compiles one from a spec. The **New task** form drafts one of at most 5 issues from a
request. Each slice names the slices it waits for: at most 4, or as many as it needs when the plan
goes into a project.

Confirming files every slice in order (**Start all N** in the web UI) and starts them all. A slice
that depends on another has its room at once, in the list's **Waiting** group: it says "Waits for
#101", with a link. It starts when that issue's work is done: its pull request merged, or somebody
closed the issue as completed. A change that is reverted, by Maku or with GitHub's button, is waited
for again. A maintainer who does not want to wait presses **Start anyway**, beside **Stop** in the
room, comments `/factory retry` or runs `maku retry <task>`. The task then waits for none of its issues.

When the issue is closed as not planned or as a duplicate, deleted or moved to another repository, the
slice asks what to do
([chapter 6]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md#dropped-issue" >}})): start
it anyway, or drop it with every slice that waits behind it.

A slice waits only for issues of its own repository. `factory/ready` is refused, with a comment, on an
issue whose hidden line `<!-- maku depends-on: … -->` names another repository's (`acme/lib#12`): once that
work is done, remove the line and label the issue again.

![Whole plans and dependencies. #101 schema, starts now; #102 API, waits for #101; #103 docs, waits for #101; #104 UI, waits for #102; #101 schema, starts now to #102 API, waits for #101: merged; #101 schema, starts now to #103 docs, waits for #101: merged; #102 API, waits for #101 to #104 UI, waits for #102: merged](/images/diagrams/docs-use-workflow-plans-and-splits-whole-plans-and-dependencies.svg)

Do not split a single pull request's steps into issues: an intermediate slice that cannot pass CI
alone fails. Keep those steps in the issue's `## Checklist`
([the template]({{< relref "/docs/use/workflow/writing-a-good-task.md#write-an-issue" >}})).

## A plan in a project {#plan-in-a-project}

A plan that goes into [a project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}}) has
its own page, which your agent links to. Each issue shows its workflow and the most it may cost. Open one to read
its text or to change its workflow.

**Start 7 issues, up to $35.70** files and links them all, then starts each one when its turn comes. Where you may
not start tasks, they are filed and wait for the people the page names.

If it stops halfway, press Start again: nothing is filed twice. The page lasts 24 hours.

## Plan first {#plan-first}

Your platform turns this on: `plan-first` must be in the factory's `outcomes`, which holds only `change`
by default ([config]({{< relref "/docs/reference/config.md#keys" >}})).

Label the issue `plan-first` (or tick **Plan first** in the New task form or the `start` form, or
`maku start --plan-first`). The scoper reads the issue and the repository, posts a plan and waits
(`plan_review`). Nothing changes until you decide:

| Decision | Issue comment | Terminal | Slack |
|---|---|---|---|
| Start the implementer on this plan | `/factory plan approve` | `maku plan approve <task>` | **Approve plan** |
| Re-plan once with your comment | `/factory plan revise <comment>` | `maku plan revise <task> "<comment>"` | Reply with what to change |
| Cut it into parts | `/factory plan split` | `maku plan split <task>` | **Split** |

No plan, no code. When the scoper runs out of budget, reaches its tool-call limit or ends without a plan, the task stops
(`plan_missing`) and says why. A maintainer's `/factory retry` plans again; their `/factory plan skip` starts the
implementer without a plan. A skipped plan is recorded with who asked, and never counts as the plan a merge policy requires.
While a plan waits for your decision, a skip is refused with a reply: approve the plan or revise it.

When the scoper has a question instead (`needs_author`), `/factory retry` shows the plan with its assumptions for approval. A
second revision goes to a maintainer (`plan_revision_limit`): `/factory retry` then gives one more plan, with the last note,
and one more revision.

## Splits {#splits}

On a workflow your platform lets split (usually `careful`), the scoper of a wide issue may propose 2
to 5 parts instead of one change. The task waits with `factory/split-proposed` (`split_proposed`):

| Decision | How | Then |
|---|---|---|
| Accept | `/factory split`, `maku split accept <task>` or **Accept split** | Each part opens as a sub-issue, `Part k of N of #p`, labelled `factory/child-of:#p`, charged to you |
| Run it whole | `/factory retry`, `maku split decline <task>` or **Keep as one** | The task runs as one, on the scope already written |

Parts open one at a time, each once the work of the previous one is done: its pull request merged, or
somebody closed its issue as completed. The whole family shares one budget, and the last part completes
the parent. The parts show as lanes on the room's rail, a table in the issue's status comment, a Slack
line and `maku status`.

When a part is closed as not planned or as a duplicate, deleted or moved, or its change is reverted, the
parent asks what to do, as [a task that waits](#whole-plans) does: go on without that part, or drop the
task with its open parts. Until you answer nothing is closed, the parts that are open go on, and no other
part opens.

**Two parts at once.** Where the factory sets `split.parallel: 2` on the workflow's
[`loops` row]({{< relref "/docs/reference/config.md#split" >}}), two parts run
together when their declared files do not overlap, each names at least one check, and neither
depends on the other. A part that touches a file outside its declared files ends
`outside_declared_files`, and the family goes back to one part at a time.

## Step-ups and Run again deeper {#step-up}

Workflows form a ladder: `quick` → `standard` → `careful`. When an implementer run fails in a way a
deeper workflow can fix (it stalled, spent its budget, or did not meet the acceptance check), the
task steps up **once**, if the deeper workflow's cost fits the task's cap. The workflow card shows that
cost in advance: `up to $5.10 · up to $13.60 if it steps up`. A task on the repository's default workflow
moves on by itself; one whose workflow you picked asks first. A repository's own cap
(`workflow.budget`) beats the deeper workflow's: when it leaves less than one run, the task stops and says so.
In a project, the task steps up while what is left of the project's amount covers the deeper workflow's cost.
Else it stops and offers the step.
A repository can also set step-ups to ask first, so the task stops and offers the step, or turn them off.

To ask for it yourself, on an escalated or no-op task: **Run again deeper** (room or Slack),
`/factory retry deeper`, or `maku retry <task> --deeper`. A task steps up once at most.

## Pin a model {#model}

A maintainer labels the issue `model:<alias>` before `factory/ready` to run the implementer and the
reviewer on one gateway alias, such as `model:mistral-standard`. An unknown alias is refused
(`model_unknown`); an alias that sends code to an outside provider needs a public task
(`model_public_only`).

On a [review or a report](#outcomes) the label moves its one run. For a review, put it on the pull
request before `factory/review`. A `harness:<name>` label works the same way.

## Review and report tasks {#outcomes}

Your platform turns these on too: `review` and `report` in the factory's `outcomes`.

| Label | On | What you get |
|---|---|---|
| *(none)* | An issue | A change: a branch and a pull request |
| `factory/review` | A person's pull request | One review verdict on its head. Nothing is pushed |
| `report` | An issue | Findings on the issue, no branch. Comment `/factory fix` to file a change task from them |

**Next:** keep the [cheat sheet]({{< relref "/docs/use/cheat-sheet.md" >}}) at hand for every label and comment.
