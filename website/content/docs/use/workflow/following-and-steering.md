---
title: "5. Follow and steer a task"
linkTitle: "5. Follow and steer"
weight: 50
diataxis: how-to
description: "Find your tasks, read a room at a glance, get told when a task needs you, leave a note or steer the running agent, stay inside the budget, and stop or discard a task."
aliases:
  - /docs/guide/following-and-steering/
---

By the end of this chapter you will find any of your tasks, see where it stands, be told when it
needs you, give the agents a note or a correction, and know what a task may spend.

## Where to follow a task {#notifications}

You do not have to watch. Each place you started from tells you when a task needs you:

| Started from | You are told by | Ask for more |
|---|---|---|
| Slack | A few lines in the thread: started, needs you, pull request opened, and one end line edited in place | Reply `status`, `needs me`, `what changed`, `the pull request` |
| Your coding agent | `wait`, in the background, speaks up when the task needs you, opens a pull request or ends | `/maku task`, `/maku inbox` |
| The web UI or GitHub | Comments on the issue, and GitHub's own notifications | The room link in the first comment |
| Anywhere | The room list's tab title counts the rooms that need you: `(2) Maku rooms` | `maku needs` in a terminal |

## The room list {#the-room-list}

Every task has a room, and the room list shows them all, the ones that need you first. Filter by
**Mine** or **Needs me**, pick a repository, or search by issue, title or room id
([Web UI › Rooms]({{< relref "/docs/use/interfaces/web-ui.md#the-room-list" >}})).

{{< themed-img light="/images/web-ui/rooms-light.png" dark="/images/web-ui/rooms-dark.png" width="1280" height="800" alt="The room list: filters and search above one row per task with its repository, status, pull request and last activity." >}}

A room you expect but cannot see is almost always a missing GitHub link
([chapter 2]({{< relref "/docs/use/workflow/before-your-first-task.md#five-things" >}})).

## Read a room at a glance {#the-room-page}

Open a room and read its coloured **Now band** first:

- **The status line** says where the task stands in fixed words: `Running — implementer, 13 min`,
  `Waiting for you — approve a pending action`, `Done — merged`.
- **Now** is what the agent does at this moment, and `quiet for N min` when it went silent.
- **Next** says what the room waits on, who acts, and why.
- **The facts** show the spend against the budget, the merge mode and who merges, and **Stop**.

Below it, **Needs you** cards hold what waits for you; the transcript holds every step, as a
**Narrative** or every **Activity**; the rail beside it draws the run path. Click a run on the
path to see only that run. Everything on the page, and the keyboard shortcuts:
[The room page]({{< relref "/docs/use/interfaces/room-page.md" >}}). From a terminal,
`maku status <task>` prints the same card, and `maku why <task>` says why it stopped.

## Talk to the agents {#queue-a-note}

The composer at the foot of the room has a **Deliver to** choice. Pick by how urgent the correction is:

| Deliver to | Who reads it | When | Use it for |
|---|---|---|---|
| **Room** | People; an agent only if it reads the room | Now | A note to the other people in the room |
| **Queue** | The next run, in its brief; never a reviewer | When that run starts; queuing never starts one | "Also update the README" |
| **Steer** / **Steer now** | The running agent | At its next step, without interrupting it | "Stop, you are editing the wrong file" |

Most of the time a queued note, or a **Request changes** review on the pull request, is enough; a
reviewer's point belongs in that review. Until a queued note is delivered you can edit or withdraw
it under **Queued for the next run**, or from a terminal:

```bash
maku post <task> --queue "the acceptance check also covers docs/README.md"
maku queue ls <task>
maku queue edit <task> <ref> "also cover docs/README.md and run npm test"
maku queue rm <task> <ref>
```

Your coding agent queues with `answer` (when no question is open) and edits with `notes`; Slack
queues with `steer: <text>`. None of them reaches a running agent.

## Steer the running agent {#steer}

While the factory drives the room (the default), any collaborator presses **Steer now**: the note
reaches the running agent at its next step and nobody takes the driver token. A steer holds 1 KiB,
and a run takes 10; past that, the note is queued instead. Steering makes you a prompter of that run,
so four-eyes bars you from approving its next gated action.

Your coding agent can prepare a steer but not send it: its `steer` tool returns a link that opens the
room with the composer filled in, and you press **Steer now**
([Coding agents › Steer]({{< relref "/docs/use/interfaces/coding-agents.md#steer" >}})).

To **interrupt** the current step or drive the room yourself, take the driver token:

1. Open **Session › Driver**, then **Request driver token** (from the factory it moves at once,
   after you confirm), or, as owner, **take** it with a reason.
2. Choose **Steer** in the composer, or press **interrupt** to stop the current step first.
3. **Give** the token back when done. While you hold it, the task waits on a *hold*
   ([chapter 6]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md#hold" >}})); it returns to
   the factory after 2 minutes disconnected or 15 idle.

Steering, interrupting and token moves happen in the browser only.

## Budgets {#budgets}

Every run has a deadline and a spending cap, and every task has a budget of its own, so a confused
agent stops on its own:

| Where | What it shows |
|---|---|
| The workflow card (issue, room, Slack, New task) | The task's ceiling, and what a step-up would cost |
| The run's first comment on GitHub | The run's cap and deadline: `Budget: up to $2.55 for this run, 45 minutes` |
| The room's Now band, `maku status`, the Slack `status` | Spent so far against the task's budget: `$0.16 of $5.10` |

The caps come from the workflow's tier and the factory's price table: when runs are priced, dollars
bind. A budget from Slack or your coding agent can only lower the task's cap, never raise it.

Example (`standard`): each run at most $2.55 and 45 minutes; the whole task at most $5.10. At 80 % of
its cap a run is told once to wrap up: commit, push and open the pull request; the room notes the
share it was told at. At the cap it saves
its branch and stops. When the task cannot afford another whole run, it waits for you as
`budget-task`; with an open pull request, approving its head (`maku approve <room>`) returns it to
the merge gate. Every cap: [Reference › Budgets]({{< relref "/docs/reference/budgets.md" >}}).

## Stop or discard a task {#stop}

| You want | Do |
|---|---|
| Stop the task; keep the pull request and branch | Label the issue or pull request `factory/stop`; or **Stop** in the room (two presses); or `maku cancel <task>`; or `stop` in its Slack thread, then **Confirm** |
| Stop it and throw it away | Tick **Discard PR, branch and issue** before the room's **Stop**, or `maku cancel <task> --discard`: the pull request closes, the `agent/` branch is deleted, the issue closes as not planned |
| End a task that has no pull request yet | Close its issue: the task stops (`issue_closed`). With a pull request open, the task goes on and the room notes it |

Only the task's owner or a maintainer of its repository may stop it. To pick a stopped task up
later, see [chapter 8]({{< relref "/docs/use/workflow/when-things-go-wrong.md#continue" >}}).

**Next:** [chapter 6]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md" >}}) covers each moment a task stops and asks for you.
