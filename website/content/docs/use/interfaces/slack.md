---
title: "Slack App"
weight: 30
diataxis: how-to
description: "Hand off tasks from a Slack channel or a DM, confirm them in two steps, decide plans and splits from cards, steer the next run, amend a task, and read your inbox on App Home."
aliases:
  - /docs/use/slack/
  - /docs/slack/
---

The Maku Slack App turns a mention or a direct message into a task, and keeps the task's story in
the same thread: plan, start, pull request, what it needs, how it ended. Every write sits behind a
ten-minute confirmation that names who may press it, checked against your linked GitHub rights.

```mermaid
sequenceDiagram
  actor U as You
  participant S as Slack
  participant A as Maku App
  participant B as Maku broker
  participant F as Factory
  U->>S: @maku what should change (or a DM)
  S->>A: the mention
  A->>B: plan it
  A->>S: plan message: issue, workflow, cost, Confirm
  U->>S: Confirm, then the Confirm card's Confirm
  A->>B: file and start
  B->>F: the task
  B-->>A: signed event (ids only)
  A->>S: thread line, end line edited in place
```

## Link your account, once {#link-your-account}

Mention `@maku link` in a channel the App serves, or send `link` in a DM. Open the one-time page it
sends you, sign in, check your Slack user and GitHub login, and press **Link**. `unlink` removes it.

## Ask for a task {#plan-and-start-a-task}

In a served channel, mention the App with what is wrong, what it should be and where:

```text
@maku docs/install.md links to quickstart-old.md, which does not exist. It should link to quickstart.md.
```

Or message the App directly: a DM needs no channel set-up. With one repository you may file into,
the plan names it; with several, the planner asks which. Each DM request gets its own thread.

1. **Read the plan.** One message (`Plan v1`): the repository, the drafted **Issue**, the workflow
   card (`Workflow`, `Will run`, `Cost`) and **Confirm** / **Cancel**. Check the issue first: the
   planner copies your words without reading the repository. Maintainers can pick another workflow
   from the selector.
2. **Revise by replying.** A reply in the thread re-plans in place, as the next revision, with
   changes marked. If the planner asks a question, answer it there.
3. **Confirm twice.** Only the plan's author presses **Confirm**. A Confirm card then repeats the
   exact `<repository>: <title>` line and the cost; its **Confirm**, within ten minutes, files the
   issue and starts the task.

A plan of several issues is filed whole where your install allows whole plans; otherwise the App
answers `Proposal not posted: this plan covers N issues and Slack files one` and points you to your
coding agent or **New task**.

## Follow the thread {#follow-and-act-in-a-filed-thread}

The thread gets a few lines, not a stream: started, needs you, pull request opened, and one end
line edited in place when the task merges, is reverted or stops. Anyone in the thread may ask:

| Reply | Answer |
|---|---|
| `status` | Where the task stands, its spend and the gate's decision |
| `needs me` | What waits on you in this task |
| `what changed` | What changed since you last asked |
| `the pull request` | Its link and state |

## Act from the thread {#act}

Where your platform turned an action on for the channel (a DM has them all), these replies or
buttons post a confirmation card for you; nothing acts on its own.

| Reply or button | Does |
|---|---|
| **Approve plan** / **Split**, or a reply with what to change | Decides a [plan-first]({{< relref "/docs/use/workflow/plans-and-splits.md#plan-first" >}}) task's plan. The plan card shows its first five steps |
| **Accept split** / **Keep as one** | Decides a proposed split; the parts are on the issue and in the room |
| a reply to the scoper's question | `I understood: answer "<your words>"`, then **Answer** |
| `steer: <text>` or `next run: <text>` | Queues a note for the task's next run. It never reaches a running agent: use **Steer now** on the room page for that |
| `amend: <text>` | Adds an amendment (2 KiB at most) that every later brief quotes; the issue gets it as a comment |
| `stop` or **Stop** | Ends the task's run; the pull request stays open |
| `retry`, **Retry** or **Run again deeper** | Runs an escalated task again, or one workflow deeper |

Plan buttons are the requester's; split buttons anyone's in the thread; stop, retry and answers
need a maintainer, or the issue's author for an answer that a maintainer then restarts.

**Approvals.** A `forge.push` approval (an agent's push to a protected path) also posts a card in
the thread. Every other approval stays on the room page.

## Your own view: commands and App Home {#home}

These are answered at once, with no model, in a DM (or by DM when you mention them in a channel):

| Message | Answer |
|---|---|
| `inbox`, `needs me` | What waits on you, with each room's link and the thread it lives in |
| `my tasks`, `tasks`, `status` | Your open rooms |
| `help` | What the App understands |

The App's **Home** tab shows whether you are linked (and as which GitHub login), up to ten needs
waiting on you and up to ten open rooms. Your platform may also run a team feed: one line per
DM-filed task in a shared channel, never quoting your DM.

## When Slack says no {#slack-says-no}

<span id="slack"></span>

| You see | Fix |
|---|---|
| `… is not linked to a GitHub account here` | Mention `@maku link`, open the page, press **Link** |
| `Not filed: … is not a maintainer of …` | Ask a maintainer of the repository to press **Confirm** |
| `Not proposed: you may file in no repository from Slack` | Hand it off from your coding agent or GitHub instead, for example for a private repository chat may not file into |
| `Proposal not posted: this plan covers N issues …` | One mention per issue, or your coding agent |
| `This confirmation expired.` | Press the action again |
| No answer at all | The App is not in the channel, or the channel is not served: invite it, or ask your platform team |

## What stays outside Slack {#what-stays-outside-slack}

<span id="setup-and-full-reference"></span>

Live steering, merges, reviews and every approval but `forge.push` happen on the
[room page]({{< relref "/docs/use/interfaces/room-page.md" >}}) or GitHub. Your platform chooses the
App's transport: Socket Mode (the default, no public ingress), where a `forge.push` card links to the
room page unless your platform allows unsigned decisions, or the Events API, where the broker
verifies every press. Install values, channel settings, every phrase and refusal:
[Slack App reference]({{< relref "/docs/reference/slack.md" >}}).
