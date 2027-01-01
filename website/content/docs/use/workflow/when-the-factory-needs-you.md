---
title: "6. When the factory needs you"
linkTitle: "6. When it needs you"
weight: 60
diataxis: how-to
description: "Every kind of need, what to do for each and where: an approval in the room or Slack, a merge or review on GitHub, a question, a plan or a split to decide, a dropped issue, a failed check, a recovery, a hold, a coordination plan."
aliases:
  - /docs/guide/when-the-factory-needs-you/
---

By the end of this chapter you will know what to do each time a task stops and waits for you.

## Every kind of need {#kinds}

| Need | Where you answer | In the room |
|---|---|---|
| [Approval](#approval): an agent asks first | The room's card (or Slack, for a `forge.push`) | **approve** / **deny** |
| [Question](#scoper-question): the scoper asks | Your coding agent's `answer`, the Slack thread, `maku answer`, or the room's card | Yes, where room acts are on |
| [Plan](#split): a plan-first task's plan | `/factory plan approve\|revise\|split`, `maku plan …`, Slack's plan card, or the room | Yes, where room acts are on |
| [Split](#split): a proposed split | `/factory split` or `/factory retry`, `maku split accept\|decline`, Slack's split card | No |
| [Merge](#hand-off) or [review](#review) | GitHub: review or approve the current head, or `maku approve` | Link to GitHub |
| [Dropped issue](#dropped-issue): the issue a task waits for, or a part of its split, will not be done | `/factory retry`, `maku retry`, `maku cancel --discard`, Slack, or the room | **Start anyway**, **Drop this task** |
| [Failed check](#failed-check) or [recovery](#recovery) | GitHub re-run, `/factory retry [deeper]`, `maku retry`, Slack, or the room | **Retry**, **Run again deeper** |
| [Hold](#hold) or [coordination](#coordination) | The room's **Session › Driver**, or its coordination panel | Yes |

### Why merges have no button in the room {#why-no-button}

GitHub is the authority for merges and reviews, so the room links you there. Everywhere else a write
sits behind a confirmation you answer yourself: a form in your coding agent, a ten-minute card in
Slack, a second press in the room, each checked against your GitHub rights.

## One list, wherever you look {#one-list}

Every surface lists what needs you in the same order: deadlines first, then by the table above.

| Where | Covers |
|---|---|
| `maku needs`, `/maku inbox`, Slack `inbox` and App Home | Every task you can read |
| The room list's **Needs me** filter | Every room you can read |
| The room page's **Needs you** cards | That task |
| A Slack thread's `needs me` | That thread's task |

`maku needs` remembers your last call, so after time away it shows only what moved.

## An agent asks for approval {#approval}

An agent that asks before pushing to a protected path, opening a pull request, calling a write
tool, running a flagged command or reaching a new host raises a **Needs you** card with **approve**
and **deny**. Read its `details`, not the agent's prose. Under four-eyes, whoever prompted the turn
(steering included) cannot approve it. An unanswered request denies itself after 30 minutes
(attended) or 4 hours (unattended). A `forge.push` approval also posts a card in the Slack thread;
every other kind stays on the room page.

## Merge and review on GitHub {#hand-off}

<span id="approve-the-commit-you-read"></span><span id="review"></span>

Review the pull request on GitHub. Approve the current commit to merge it, from GitHub or with
`maku approve <room>` ([chapter 7]({{< relref "/docs/use/workflow/merging.md#approve-the-exact-head" >}}));
**Request changes** starts a revision run.

## The scoper asks a question {#scoper-question}

When an issue leaves something ambiguous, the scoper posts one question with its recommended
assumption and pauses the task (`factory/needs-author`):

- **From your coding agent:** call `answer`. A form shows the question, the recommendation and the
  issue's change; your decision goes into `## Decisions`, and the task restarts when you maintain the
  repository (otherwise it names who can).
- **From the Slack thread:** reply in the thread and press **Answer**. A maintainer's answer
  restarts the task; the issue author's is recorded and a maintainer restarts it.
- **From a terminal:** `maku answer <task> "<one line>"`.
- **To proceed on the assumption instead:** `/factory retry` on the issue, or `retry` in Slack. A
  [plan-first]({{< relref "/docs/use/workflow/plans-and-splits.md#plan-first" >}}) task shows a plan for your approval first.

## Plans, splits, failed checks, recovery, holds and coordination {#split}

<span id="failed-check"></span><span id="recovery"></span><span id="hold"></span><span id="coordination"></span><span id="dropped-issue"></span>

- **Plan (`plan_review`):** approve it, revise it once with a comment, or split it
  ([Plan first]({{< relref "/docs/use/workflow/plans-and-splits.md#plan-first" >}})).
- **Split (`factory/split-proposed`):** `/factory split` to accept, charged to you, or `/factory
  retry` to run it as one task ([Splits]({{< relref "/docs/use/workflow/plans-and-splits.md#splits" >}})).
- **Dropped issue (`dependency_dropped`):** the issue this task waits for was closed as not planned or
  as a duplicate, deleted, or moved to another repository. **Start anyway** runs the task without it, and
  without any other issue it waits for; **Drop this task** stops it and closes its issue as not planned. When others wait behind it, directly
  or through one another, the button counts them: **Drop all 3** drops each one that never ran. Reopen
  that other issue, or close it as completed, and the question goes away by itself.
  A split asks the same about a part that was dropped or reverted (`child_dropped`): **Start anyway** goes
  on without that part, and **Drop this task** also drops the parts that are open. What merged stays merged.
- **Failed check or recovery** (`budget-task`, `stalled`, `not_met`, a reverted merge): re-run a
  flaky check on GitHub, or retry. `/factory retry deeper` (or **Run again deeper**) retries one
  workflow up ([chapter 8]({{< relref "/docs/use/workflow/when-things-go-wrong.md" >}})).
- **Hold:** give the room's driver token back under **Session › Driver** so runs can resume.
- **Coordination:** confirm and authorize two-repository plans in the room's coordination panel
  ([Work across repositories]({{< relref "/docs/use/repositories/multi-repository.md" >}})).

**Next:** [chapter 7]({{< relref "/docs/use/workflow/merging.md" >}}) explains why a pull request comes to you.
