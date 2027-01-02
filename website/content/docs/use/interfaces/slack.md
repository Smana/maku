---
title: "Slack App"
weight: 30
diataxis: how-to
description: "Follow every task in calm repository channels, sync Team discussions bidirectionally, hand off work from channels or DMs, act as a co-maintainer with native Slack Modals, and track live Project cards."
aliases:
  - /docs/use/slack/
  - /docs/slack/
---

The Maku Slack App gives each repository channel one live-edited root message and calm thread per
task — whether started from Slack, MCP, the Web UI, the CLI, or GitHub — and lets you hand off new
tasks from a mention or DM. Filed threads stay silent unless you mention `@maku` or click a button
or modal; human replies mirror bidirectionally with the room's **Team** panel, and every write is
checked against your linked GitHub standing.

![Slack. You; Slack; Maku App; Maku broker; Factory; You to Slack: @maku what should change (or a DM); Slack to Maku App: the mention; Maku App to Maku broker: plan it; Maku App to Slack: plan message: issue, workflow, cost, Confirm; You to Slack: Confirm, then the Confirm card's Confirm; Maku App to Maku broker: file and start; Maku broker to Factory: the task; and 2 more](/images/diagrams/docs-use-interfaces-slack-slack.svg)

## Link your account, once {#link-your-account}

Mention `@maku link` in a served channel, or send `link` in a DM. Open the one-time page it sends,
sign in, check your Slack user and GitHub login, and press **Link**. `unlink` removes it.

## Ask for a task {#plan-and-start-a-task}

In a served channel, mention the App with what is wrong, what it should be and where:

```text
@maku docs/install.md links to quickstart-old.md, which does not exist. It should link to quickstart.md.
```

Or message the App directly: a DM needs no channel setup. Each DM request gets its own private
thread and never opens a channel feed thread.

1. **Read the plan.** One message (`Plan v1`): repository, drafted **Issue**, workflow card
   (`Workflow`, `Will run`, `Cost`), and **Confirm** / **Cancel**. Maintainers can pick another
   workflow from the selector.
2. **Revise by replying.** A reply in an open proposal thread re-plans in place; if the planner
   asks a question, answer it there.
3. **Confirm twice.** Only the plan's author presses **Confirm**. A Confirm card repeats
   `<repository>: <title>` and cost; its **Confirm**, within ten minutes, files and starts the task.

Multi-issue plans file whole where allowed; otherwise the App points you to your coding agent or
**New task**.

## Follow the thread {#follow-and-act-in-a-filed-thread}

Each task on a channel's repositories gets **one root message** updated in place (status,
`repo#issue`, title, author, Project progress badge, **Open Room**, and **Queue note** while open),
plus a short thread of milestones and pause cards. Channel `feedMode` controls when it opens:

- `all` (default): when a task starts, regardless of origin.
- `quiet`: only on pull request opened, human input needed, or escalation.
- `off`: Slack-filed threads only.

**Calm threads and Team sync.** Filed threads stay silent on plain replies. With Team sync on
(default when `feedMode` is not `off`), linked teammates' replies mirror silently into **Team**, and
**Team** comments mirror back with verified `@login` pings rewritten to `<@U...>`. In unbound or DM
rooms, `@mentions` open a 1:1 DM thread (with **Mute**) whose replies mirror back to **Team**.
Unlinked teammates get one ephemeral `@maku link` nudge. Without private chat access (Lock 3),
private rooms post only a restricted stub (and stub DM) and never mirror comments. See
[Work as a team]({{< relref "/docs/use/work-as-a-team.md#slack-sync" >}}) for the full workflow.

Mention `@maku` inside a filed thread to read the task:

| Mention in thread | Answer |
|---|---|
| `@maku status` | State, spend, and the gate's decision |
| `@maku needs me` | What waits on you in this task |
| `@maku what changed` | Recent milestones |
| `@maku the pull request` | Pull request link and state |

## Act from the thread {#act}

Any linked teammate in a filed thread can act; GitHub standing decides permission, returning a clear
ephemeral refusal if you lack rights.

**Native Slack Modals** collect structured text without cluttering the thread: **Answer** (scoper
questions), **Revise plan** (plan reviews), and **Queue note** (open task root cards). Empty or
invalid input returns inline modal validation errors under the Events API (or an ephemeral thread
notice under Socket Mode); a valid submission updates pause cards in place on success and posts an
ephemeral confirmation. Destructive and cost-bearing acts (**Stop**, **Retry**, **Run again
deeper**, filing a task) stay behind ten-minute Confirm cards.

Where enabled for the channel (a DM enables planning, split, answer, queue, and amend):

| Mention or button | Does |
|---|---|
| **Approve plan**, **Revise plan** (modal), **Split**, or `@maku approve plan` / `@maku split` | Decides a [plan-first]({{< relref "/docs/use/workflow/plans-and-splits.md#plan-first" >}}) task's plan |
| **Accept split**, **Keep as one**, or `@maku accept split` / `@maku decline split` | Decides a proposed split |
| **Answer** (modal) or `@maku answer: <text>` | Answers the scoper's question |
| **Queue note** (modal) or `@maku queue:` / `@maku steer:` / `@maku next run:` | Queues a note for the next run (never a running agent; `@maku steer now` returns a room composer link) |
| `@maku edit: <text>` | Replaces the newest queued note for the next run |
| `@maku amend: <text>` | Adds an amendment (2 KiB max) quoted in later briefs and mirrored to the issue |
| `@maku stop` or **Stop** | Ends the run; the pull request stays open |
| `@maku retry`, `@maku retry deeper`, **Retry**, or **Run again deeper** | Retries an escalated task, or steps up one workflow deeper |

**Approvals.** A `forge.push` approval posts a card in the thread. Under Socket Mode (the default),
it renders read-only with **Open in Maku** unless your platform enables unsigned decisions; under
the hardened Events API (`POST /slack/events`), events and button presses are broker-verified. Other
approvals stay on the room page.

## Live Project cards {#project-cards}

In channels serving a Project's umbrella repository (`projectCards` enabled by default), the App
maintains **one live-edited Project card**, debounced over 5 seconds. It shows the title, umbrella
link, completion (`4/6 done`), `Needs attention` count, visible cost (omitted when any member is
restricted), **Open Project**, and up to 15 compact member lines (`repo#issue`, status, `@author`,
PR link, and thread link, plus `+N more`). Run `@maku project <id|owner/repo#N>` (or
`project <id|owner/repo#N>` in a DM) to post one on demand.

## Your own view: commands and App Home {#home}

Answered at once, with no model, in a DM (or by DM when mentioned in a channel):

| Message | Answer |
|---|---|
| `inbox`, `needs me` | What waits on you, with room and thread links |
| `my tasks`, `tasks`, `status` | Your open rooms |
| `project <id\|owner/repo#N>` | Current Project card for that project |
| `help` | What the App understands |

The **Home** tab shows your link status, up to ten needs, up to ten open rooms, and up to five open
projects. An optional team feed posts one read-only line per DM-filed task in a shared channel
without quoting your DM.

When a task you started from Slack goes badly, the App may ask you **What went wrong?** in a private
message, at most once a day. **Stop asking** turns that off. A channel can also get a weekly line
naming its repositories that have
[open suggestions]({{< relref "/docs/use/recommendations.md#slack-and-weekly-digest" >}}) (linking
to `?tab=suggestions` with no pain counts), with `adviceDigest.enabled: true`.

## When Slack says no {#slack-says-no}

<span id="slack"></span>

| You see | Fix |
|---|---|
| `… is not linked to a GitHub account here` | Mention `@maku link`, open the page, press **Link** |
| `Not filed: … is not a maintainer of …` | Ask a maintainer of the repository to press **Confirm** |
| `Not proposed: you may file in no repository from Slack` | File from your coding agent or GitHub instead (for example, private repositories chat may not file into) |
| `Proposal not posted: this plan covers N issues …` | One mention per issue, or your coding agent |
| `This confirmation expired.` | Press the action again |
| No answer at all | Mention `@maku` in filed threads, or check that the App is invited and the channel is served |

## What stays outside Slack {#what-stays-outside-slack}

<span id="setup-and-full-reference"></span>

Live mid-run steering, merges, reviews, and every approval except `forge.push` stay on the
[room page]({{< relref "/docs/use/interfaces/room-page.md" >}}) or GitHub. Under Socket Mode
(default, no public ingress), `forge.push` cards link to the room page unless unsigned decisions are
enabled, and `@maku steer now` replies privately with a room composer link. Full config, commands,
and refusals: [Slack App reference]({{< relref "/docs/reference/slack.md" >}}).
