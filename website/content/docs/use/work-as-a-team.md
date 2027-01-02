---
title: "Work as a team"
weight: 15
diataxis: how-to
description: "Collaborate in Maku rooms with isolated Team discussions, explicit promotion to Guide agent, room following, @mentions, team triage, and bidirectional Slack thread sync."
---

Maku rooms are multiplayer by default. Your linked GitHub standing decides what you can do — no
manual invitations required:

| GitHub repository access | Room standing | Can do in an open room |
|---|---|---|
| Read | `Watcher` | Read the room, follow it, and comment in **Team** |
| Write | `Collaborator` | All of the above, plus **Guide agent**, **Use as agent note**, and queue notes |
| Maintainer (or room approver) | `Approver` | All of the above, plus approve gated actions, answer/plan/retry, and stop tasks |

Admins (`agents-admin`) hold `Owner` standing on every room. For ad-hoc investigation rooms, you can
still add a per-room override under **Session › Room** with `@github-login`.

## Isolated Team discussion {#isolated-team-discussion}

Every room separates teammate conversation from agent instructions. In the right rail of the
[room page]({{< relref "/docs/use/interfaces/room-page.md#rail" >}}), switch between **Runs**
(default: run path, evidence, setup, links) and **Team** (`Team (N)`).

```mermaid
flowchart TB
  subgraph Human["Human-only boundary (never reaches agents)"]
    direction TB
    TeamTab["Web UI: Team tab"]
    CLI["CLI: maku comment"]
    Slack["Slack thread (plain replies)"]
    TeamStore[("Room log: team_comment")]
    TeamTab <--> TeamStore
    CLI --> TeamStore
    Slack <-->|"ID-only webhook"| TeamStore
  end

  subgraph Agent["Agent execution boundary"]
    direction LR
    Guide["Guide agent bar"]
    Transcript["Transcript & room_read"]
    Run["Agent run & briefs"]
    Guide --> Transcript --> Run
  end

  TeamTab -.->|"Use as agent note (Collaborator+, editable)"| Guide
```

- **Strict isolation:** `Team` messages are stored as `team_comment` events (redacted before
  storage) and excluded from the main transcript, agent `room_read` calls, and run briefs. Agents
  never see `Team` comments, and commenting never triggers four-eyes.
- **Open to readers:** any signed-in teammate who can read the repository (`Watcher+`) can post in
  **Team** and use `@` autocomplete to mention participants or maintainers.
- **No coding-agent writes:** coding agents connected over MCP can read the latest three `Team`
  comments as untrusted context in `task`, but they can never post to **Team** or Slack.

## Promote team context to the agent {#promote-to-agent}

When your team agrees on a change in **Team**, a `Collaborator+` can promote that comment without
retyping it:

1. Click **Use as agent note** on the comment in the **Team** tab.
2. Maku copies the comment's plain text into the **Guide agent** bar at the foot of the room and
   focuses it. It never sends automatically.
3. Edit the wording if needed, pick **Now (next step)** (steers the running agent at its next step
   without taking the driver token) or **Next run** (queues for the next run's brief), and press
   **Send**.

Four-eyes applies only when you guide the agent, never when you comment in **Team**.

## Follow rooms, `@mentions`, and team triage {#follow-mentions-triage}

Rooms show who started each task (`By @login`), who is currently viewing the room (`Watching now`),
and a **Notify me** toggle on the room header (and on project headers).

| Goal | Web UI | CLI (`maku`) |
|---|---|---|
| Follow or unfollow a room | **Notify me** button in the room header | `maku follow <room>` · `maku unfollow <room>` |
| Follow or unfollow a project | **Notify me** button in the project header | `maku follow --project <project>` · `maku unfollow --project <project>` |
| List followed rooms | **Following** filter on the [room list]({{< relref "/docs/use/interfaces/web-ui.md#the-room-list" >}}) | `maku rooms --following` |
| Post a Team comment | **Team** rail tab composer | `maku comment <room> "hey @bob, bump timeout to 30s?"` |
| See what needs you and your team | **Needs me** filter + **Needs you** cards | `maku needs --team` |
| Watch a project's rooms live | Project page | `maku watch --project <project>` |

- **Unread indicator:** when a live comment arrives while **Runs** is active, a dot appears on the
  **Team** tab. Opening **Team** clears the dot and marks your unread `@mentions` read.
- **`@mentions`:** mentioning `@login` in **Team** (from the Web UI, CLI, or a synced Slack thread)
  adds a **Mention** item to that teammate's **Needs you** cards, `maku needs`, and MCP `inbox`,
  and wakes `wait` when they are watching the room or project.
- **Team triage:** `maku needs --team` (and MCP `inbox` with `scope: "team"`) lists your own needs
  first, then open teammate blockers you can unblock — such as four-eyes approvals, PR reviews, or
  pending splits.

## Bidirectional Slack thread sync {#slack-sync}

In repository channels served by the [Slack App]({{< relref "/docs/use/interfaces/slack.md" >}}),
every task gets one live-edited root message and a calm thread regardless of where it started.
When `syncTeamComments` is enabled (the default whenever channel `feedMode` is not `off`):

| Direction | How it works |
|---|---|
| **Web UI / CLI → Slack** | Posting a `Team` comment emits an ID-only `room.team_comment` webhook; `maku-slack` fetches the redacted comment and mirrors it into the bound thread. |
| **Slack → Web UI** | Plain human replies in a filed thread (without `@maku`) are verified against the author's linked Slack and GitHub accounts and appear live in the **Team** tab. |
| **Commanding the bot** | Mention `@maku` inside the thread (`@maku status`, `@maku queue: ...`, `@maku stop`) or click buttons and modals (**Answer**, **Revise plan**, **Queue note**). Any linked co-maintainer with GitHub standing can act. |

- **Mention pings & 1:1 DM threads:** in bound channels, verified `@login` tokens in mirrored
  **Team** comments rewrite to `<@U...>` in-place so teammates get pinged without duplicate DMs. In
  unbound or DM-filed rooms, `@mentions` open a 1:1 Slack DM thread (with a **Mute this room**
  button) where subsequent **Team** comments follow and plain replies mirror back to **Team**.
  Private rooms without private-repository mirroring enabled send a zero-metadata stub DM only
  (**Open in Maku**, with no thread binding or reply sync).
- **Unlinked teammates:** if someone without a `/link/slack` account replies in a synced thread,
  nothing is written to the room; they receive one private ephemeral nudge to run `@maku link`.
- **Private repositories (Lock 3):** when `human.chat.providers.slack.allowPrivateRepos` is `false`
  (the default), non-public rooms show `Local only — private repository` in the **Team** tab, post
  only a restricted stub link in Slack, and never mirror comments across the boundary.

> **Operator note:** for bidirectional sync to deliver comments on a repository, `maku-broker` must
> list that repository under `human.mcp.sponsored[].repositories` for the Slack principal and
> include `room.team_comment` in the Slack subscriber's `webhooks[].events`
> ([configuration]({{< relref "/docs/reference/config.md#broker-fields" >}}),
> [Slack reference]({{< relref "/docs/reference/slack.md" >}})).

## Group work across repositories

When a feature spans several issues or repositories, keep the whole team on one view:

- **[Projects]({{< relref "/docs/use/repositories/projects.md" >}}):** label a GitHub umbrella
  issue to track up to 100 sub-issues across repositories of the same owner — with progress,
  authors, needs, live Slack Project cards, `maku project <project>`, and `maku watch --project`.
