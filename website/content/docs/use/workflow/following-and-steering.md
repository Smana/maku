---
title: "5. Follow and steer a task"
linkTitle: "5. Follow and steer"
weight: 50
diataxis: how-to
description: "Find your tasks, read a room page from top to bottom, get told when a task needs you, leave a note or steer the running agent, and stay inside the budget."
aliases:
  - /docs/guide/following-and-steering/
---

By the end of this chapter you will find any of your tasks, see where it stands, be told when it needs you, give the agents a note or a correction, and know what a task may spend.

## Where to follow a task {#notifications}

You do not have to watch. Each place you started from tells you when a task needs you:

| Started from | You are told by | Ask for more |
|---|---|---|
| Slack | Four lines in the thread: started, needs you, pull request opened, and one end line edited in place on merge or revert | Reply `status`, `needs me`, `what changed`, `the pull request` |
| Your coding agent | `wait`, running in the background, returns when the task needs you, opens a pull request, or ends | `/maku task`, `/maku inbox` |
| GitHub | Comments on the issue, and GitHub's own notifications | The room link in the first comment |
| Anywhere | The room list's tab title counts the rooms that need you: `(2) Maku rooms` | `maku needs` in a terminal |

## The room list {#the-room-list}

Every task has a room, and the room list shows them all, the ones that need you first. Open it from the *Watch* link in the first comment, the Slack thread's room link, or the address your platform team gave you.

{{< themed-img light="/images/web-ui/rooms-light.png" dark="/images/web-ui/rooms-dark.png" width="1280" height="800" alt="The room list: filter bar with mine, needs me, and repository picker above one row per task showing repository, status, pull request, and last activity." caption="The room list. Filter by **needs me** to see only tasks waiting for you." >}}

| Filter | Shows |
|---|---|
| **mine** | Tasks whose issue you filed or labelled, or whose pull request you authored or review |
| **needs me** | Rows with something waiting for you |
| Repository picker | One repository's rooms |

The list refreshes itself every 10 seconds; the control beside **New room** changes the interval or pauses it. A room you expect but cannot see is almost always a missing GitHub link ([chapter 2]({{< relref "/docs/use/workflow/before-your-first-task.md#five-things" >}})).

## The room page {#the-room-page}

Click a row to open its room. The page reads from top to bottom:

```mermaid
flowchart LR
  subgraph head["1 · Header"]
    direction TB
    S["Status line"] --> T["Issue and title"] --> F["Facts: run, cost,<br/>links, who"]
  end
  subgraph now["2 · What is happening"]
    direction TB
    NX["NEXT: your move"] --> NW["NOW: the latest call"] --> NY["Needs you: cards"]
  end
  subgraph body["3 · The work"]
    direction TB
    RL["Run rail"] --> CV["Conversation"] --> MP["Merge policy"]
  end
  subgraph dock["4 · Dock"]
    direction TB
    CO["Composer:<br/>Room, Queue, Steer"] --> CT["Controls:<br/>Run, Driver, Room"]
  end
  head --> now --> body --> dock
```

| Part | What it tells you |
|---|---|
| **Status line** | Where the task stands, in fixed words: `Waiting for you — approve a pending action`, `Done — merged` |
| **Facts** | The run (role, id, model, age), the budget (`Tokens 189 k of 1.5 M`, and dollars when the task is priced), the pull request and dashboards, the data class, and who drives |
| **NEXT** | Shown while the task waits: why, then `Your move:` and the one step |
| **NOW** | What the agent is doing: its latest call, its status, and how long ago |
| **Needs you** | One card per thing waiting for you ([chapter 6]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md" >}})) |
| **Notes** | The agents' own account of their progress, labelled as their claim. Useful, but the pull request is what counts |
| **Merge policy** | A fold: the task's policy, its mode, and what it takes to merge ([chapter 7]({{< relref "/docs/use/workflow/merging.md" >}})) |
| **Lessons** | A fold (`N lessons`): repository lessons recalled for the task, with **Not relevant here** and writer-only **Stop** ([lessons]({{< relref "/docs/use/learning/lessons.md" >}})) |
| **Skills** | A fold: run skills offered and loaded per run, with a writer-only **Stop** per skill ([run skills]({{< relref "/docs/use/learning/skills.md" >}})) |
| **Run rail** | One node per run: implementer, reviewer, then the merge, each with its state, cost, and model. Click a node to see only that run's events |
| **Conversation** | Every message and tool call. Plumbing folds into one line per turn; **Raw events** shows everything |
| **Screenshots** | On a repository with browser checks on: the pages the agent opened in its sandbox, in a gallery. The reviewer's verdict links them |
| **Dock** | The composer, the theme button, and the connection |

{{< themed-img light="/images/web-ui/room-fold-light.png" dark="/images/web-ui/room-fold-dark.png" width="1280" height="800" alt="A room page showing the status header, run rail, merge policy fold, and live stream in Ogenki Day and Night themes." caption="A room page with the run header, merge policy fold, and conversation stream." >}}

## Talk to the agents {#queue-a-note}

The composer at the foot of the page has a **Deliver to** choice. Pick by how urgent the correction is:

| Deliver to | Who reads it | When | Use it for |
|---|---|---|---|
| **Room** | People; an agent only if it reads the room | Now | A note to the other people in the room |
| **Queue** | The next run, in its instructions; never a reviewer | When that run starts; queuing never starts one | "Also update the README" |
| **Steer** | The running agent | At its next step, without interrupting; a step waiting on an approval is rejected | "Stop, you are editing the wrong file" |

Most of the time a queued note, or a **Request changes** review on the pull request, is enough; a reviewer's point belongs in that review. A queued note never interrupts the run in progress, and you can edit or withdraw it from **Queued for the next run** (or `maku queue ls|edit|rm`) until it is delivered.

From your coding agent (`answer` when no question is open) or a terminal you can queue, edit, or withdraw a note too, but never steer:

```bash
maku post <task> --queue "the acceptance check also covers docs/README.md"
maku queue ls <task>
maku queue edit <task> <ref> "also cover docs/README.md and run npm test"
maku queue rm <task> <ref>
```

## Steer the running agent {#steer}

While the factory holds the driver token (the default), any collaborator or owner can press **Steer now**: the note reaches the running agent at its next step; the token stays put. It makes you a prompter of that run, so four-eyes bars you from approving its push.

When a person holds the token, queue the note or ask them. The dock says what became of each steer.

To **Interrupt** the current step or drive the room, take the token:

1. Open **Driver**, then **request** the token or, as owner, **take** it with a reason. From the factory, a request takes it at once, after you confirm; it returns to the factory after 2 minutes disconnected or 15 idle.
2. Choose **Steer** in the composer, or press **Interrupt** to stop the current step first.
3. **Give** the token back when done; while you hold it, the task waits on a *hold* ([chapter 6]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md#hold" >}})).

Steering, interrupting, and token moves are browser-only. Tokens issued to `maku` or MCP are refused, because a local agent can drive them.

## Budgets {#budgets}

Every run has a deadline and a spending cap, and every task has a budget of its own, so a confused agent stops on its own. You see them in three places:

| Where | What it shows |
|---|---|
| The first comment on GitHub | The run's cap and deadline: `Budget: 1.5 M tokens, 45 minutes (tier standard)` |
| The room's facts, `task` (`maku status`), and the Slack end line / `status` | Spent so far against the task's budget: `$0.16 of $2.00` |
| The Slack plan, and your agent's `handoff` plan | The **budget**: the most the task may spend |

The caps come from the task's *tier* and the factory's configured `meter.prices` table (for flat-rate subscriptions, operators can assign nominal prices so dollar caps still bound token use). A budget from Slack or your coding agent can only lower the task's cap, never raise it.

Example (`standard` tier): each run at most 1.5 M tokens, 45 minutes, and $2.55; the whole task at most $5.10. When a run reaches its cap, it stops. When the task cannot afford another whole run, it waits for you with the reason `budget-task`. If the task has an open pull request, approving its current head (`maku approve <room>`) returns it to the merge gate. Full budget configuration: [Reference › Budgets]({{< relref "/docs/reference/budgets.md" >}}).

## Stop a task {#stop}

Put the label `factory/stop` on the issue or its pull request, or in the Slack thread type `stop` (or press **Stop**) and confirm as a maintainer ([Slack flows]({{< relref "/docs/reference/slack.md#flows" >}})). The task's run ends and the pull request stays open.

To pick a stopped task up later, see [chapter 8]({{< relref "/docs/use/workflow/when-things-go-wrong.md#continue" >}}).

**Next:** [chapter 6]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md" >}}) covers each moment a task stops and asks for you.
