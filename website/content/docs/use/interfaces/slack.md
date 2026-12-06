---
title: "Slack App"
weight: 30
diataxis: how-to
description: "Hand off tasks from a Slack channel or DM, confirm proposals in two steps, follow live thread updates, and decide plan or retry pauses."
aliases:
  - /docs/use/slack/
  - /docs/slack/
---

`maku-slack` connects a Slack workspace to Maku. Mention the App in a served channel — or message it in a DM — to plan a task, confirm it in two steps, and follow progress in the same thread through the broker's signed webhooks.

```mermaid
sequenceDiagram
  participant U as Slack user
  participant S as Slack
  participant A as maku-slack
  participant B as maku-broker
  participant F as maku-factory
  U->>S: @maku what to do (or a DM)
  S->>A: app_mention / message (Socket Mode, or Events API)
  A->>B: handoff
  A->>S: proposal message (metadata)
  U->>S: Confirm, then the Confirm card's Confirm
  S->>A: block_actions
  A->>B: POST /api/chat/tasks (confirm:task)
  B->>F: task
  B-->>A: webhook (signed, ids only)
  A->>S: thread line (end line edited in place)
```

## Link your account

Before filing your first task from Slack, link your Slack account to your GitHub identity:

1. Mention the App with `link` (`@maku link`) in a served channel or send `link` in a DM.
2. Open the printed `<rooms URL>/link/slack` URL in your browser and confirm the link.

## Plan and start a task

Mention the App in a channel configured for your repository (or message it in a DM with the repository name):

```text
@maku fix the dead link in the install guide
```

1. **Review the proposal.** The App posts one plan message (`Plan v1`) showing the repository, drafted issue, workflow card (`Workflow`, `Will run`, `Cost`), and **Confirm** / **Cancel** buttons. Maintainers can pick another workflow from the selector.
2. **Refine in the thread.** Reply in the thread to re-plan in place (or answer a clarifying question if the planner asks one).
3. **Confirm in two steps.** Only the proposal's author can press **Confirm**. A second ten-minute **Confirm card** echoes the exact `<repository>: <title>` line and cost ceiling; pressing **Confirm** there files the issue and starts the task.

## Follow and act in a filed thread

Once a task is filed, webhooks post lifecycle updates in the thread. Anyone in the thread can ask read questions (`status`, `needs me`, `what changed`, `the pull request`). The task's requester or filer can also act behind a ten-minute confirmation card (when enabled on the channel):

| Reply or button | Effect |
|---|---|
| `approve plan` / `split` / reply during plan review | Approves, splits, or revises a paused plan |
| `accept split` / `decline split` | Decides a proposed split (maintainer standing checked by the factory) |
| `answer: <text>` | Answers a scoper question |
| `steer: <text>` / `next run: <text>` | Queues guidance for the task's next run (never interrupts mid-turn) |
| `amend: <text>` | Amends the task specification and mirrors the amendment to the GitHub issue |
| `stop` / `retry` / `retry deeper` | Stops a running task or retries an escalated task |

The App's **Home** tab lists tasks waiting on you, and an optional `dmFeedChannel` posts one read-only lifecycle line per DM-filed task without echoing DM text.

## What stays outside Slack

Live mid-turn steering, merges, and every approval other than `forge.push` stay in the [web UI]({{< relref "/docs/use/interfaces/web-ui.md" >}}) or GitHub. By default `maku-slack` runs in **Socket Mode** (`transport: socket`, zero public ingress, no signing secret), where `forge.push` cards link out to the Room Web UI. Switch to **Events API** (`transport: events`) when you want broker-verified HMAC proofs and clickable `forge.push` approvals without an unsigned-deputy warning. Private repositories require all three locks (repository acknowledgement, internal planner route, and `global.slack.allowPrivateRepos: true`).

## Setup and full reference

For Helm installation values (`global.slack`), required Secrets, Slack App manifest, Socket Mode vs Events API security guarantees, intent classifier (`shadow` / `on`), channel configuration, and every refusal message, see the [Slack App reference]({{< relref "/docs/reference/slack.md" >}}).
