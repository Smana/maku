---
title: "The room page"
weight: 15
diataxis: how-to
description: "Read a room from its Now band down: the transcript in Narrative or Activity, the tabbed Runs and Team rail, Needs-you cards, the Guide agent bar, and the keyboard shortcuts."
aliases:
  - /docs/use/room-page/
---

Every task has a room showing what each agent did, what waits on you, and controls to act.
**The short version:** read the **Now band**, act on any **Needs you** card, use **Guide agent** at
the foot to instruct the agent, and use the **Team** tab in the rail to talk with teammates.

## The page at a glance {#anatomy}

![The page at a glance. Breadcrumb, project › repo › #issue; Now band, status · now · next · facts; Needs you, cards; Transcript, Narrative or Activity; Rail (Runs | Team), path · evidence · setup · team chat; Guide agent, Now (next step) · Next run; Session, run · driver · queue · room](/images/diagrams/docs-use-interfaces-room-page-the-page-at-a-glance.svg)

{{< themed-img light="/images/web-ui/room-light.png" dark="/images/web-ui/room-dark.png" width="1280" height="800" alt="A room that needs you: the status band says why the run stopped, a card offers Retry, and Cloud checks and the outcome follow, beside the run rail." >}}

From 1100 px wide the rail sits beside the transcript. Narrower, it folds into a labelled strip
that opens it as a drawer.

## The Now band {#now-band}

The band is tinted in the colour of the task's state, and holds what decides whether you step in:

| Part | What it says |
|---|---|
| **Status line** | Task state in fixed words: `Running — implementer, 13 min`, `Waiting for you — approve a pending action`, `Done — merged`, `Done — merged by hand` (a person merged the pull request, not Maku) |
| **Now** | Latest sentence or running call and age. Press (or `n`) to jump to that row; adds `quiet for N min` when silent, or `Last: …` when idle |
| **Next** | What waits, who acts, and `Why: …`, for items outside Needs-you cards |
| **Facts** | Budget meter (dollars and tokens), merge mode (`shadow — a maintainer merges`), `Needs you · N`, `View only`, and **Stop** |

On a phone the budget, the merge mode and the pull request fold under **Details**, and a room that
needs you opens on its card.

The band pulses only while a run is live and recent. **Stop** takes two presses (tick **Discard PR,
branch and issue** to also close the PR, delete `agent/`, and close the issue as not planned; owner
or repository maintainer only).

## Needs you {#needs-you}

One card per thing waiting for you, deadlines first. Most cards act in place:

| Card | You can |
|---|---|
| **Approval** (a protected push, a pull request, a write tool, a flagged command, a new host) | Read its redacted `details`, then **approve** or **deny**. Unanswered, it denies itself after 30 min (attended) or 4 h (unattended). Under four-eyes, whoever prompted the turn cannot approve it |
| **Question**, **plan**, **recovery** | Answer, approve the plan, retry or **Run again deeper**, where the broker allows room acts |
| **Mention** | Open the **Team** tab where a teammate `@mentioned` you (opening the tab marks mentions read) |
| **Merge** or **review** | Read **Where to look first** (when the reviewer named it), then follow the link to GitHub ([Merging]({{< relref "/docs/use/workflow/merging.md" >}})) |

After you act, **Next waiting room** takes you to the next room that needs you, while there is one.

## A room whose run has ended {#ended}

The page opens on the **Outcome**: the result, pull request, checks, cost, and why it
stopped. When a task had to be redone or stopped on a cap, its starter sees one optional
[recommendation]({{< relref "/docs/use/recommendations.md" >}}) line here. A merge names who made
it; agent prose is labelled as its report.

Below it, each run is one row with its role, duration, tool calls, failures, verdict and cost. Press a
row to read that run. Your team's messages and decisions sit between the rows. **Show the whole log**
opens the transcript. A room with a run on, or between two runs, opens on the transcript.

## The transcript {#transcript}

The transcript is the log of record. A control at its top picks how it reads, and is remembered:

| View | Shows |
|---|---|
| **Narrative** (default) | The agents' prose, human messages, handoffs, verdicts and failures. Each step folds to one line (`Ran 3 commands · 1 rejected · 15 s`); a failed step opens itself. Boilerplate and plumbing stay out |
| **Activity** | Every step open, every row shown, each message with its author and time |

**Stick to latest** keeps the view on the newest row while a run is on. Scroll up and it turns off; new rows
are then counted on a `N new below` chip that jumps back down. Briefs stay folded to their first
line. Screenshots from a
[browser-enabled repository]({{< relref "/docs/use/repositories/browser-verification.md" >}})
appear as cards in the transcript, each opening full size.

## The rail: Runs and Team {#rail}

The right rail has two tabs: **Runs** (default) and **Team**.

**Runs** holds the run's shape and setup:

- **Path:** one node per run with state, verdict and PR, followed by planned steps (`CI`,
  `maintainer review`, `merged`) and merge badge. Hover or focus a node for its detail card; click a
  node for that run's own view (`#run=<id>`, `All runs` or `Esc` to return).
- **Evidence:** sandbox checks and screenshots for the current head.
- **Run setup:** Workflow card, Merge policy, run id/model/effort, data class, driver, and loaded skills
  (**Stop offering** for writers). Closed while a run is live.
- **Links:** issue, PR, routine and operator dashboards.

**Team** (`Team (N)`) is human-only discussion isolated from agents — never shown in the transcript,
run briefs or agent room reads:

- **Unread dot and mentions:** a dot lights on **Team** on live comments while **Runs** is active.
  Opening **Team** clears the dot and marks unread `@mentions` read.
- **Reader commenting:** any repository reader (watchers included) can comment in an open room with
  `@` participant autocomplete. Private repositories show `Local only — private repository`.
- **Use as agent note:** collaborators and owners can pre-fill **Guide agent** from a comment to
  edit before sending; it never auto-sends.

{{< themed-img light="/images/web-ui/room-run-view-light.png" dark="/images/web-ui/room-run-view-dark.png" width="1280" height="800" alt="A merged room narrowed to its implementer run: the All runs button above the run's own steps, and its node selected on the rail." caption="A run's own view, opened from its node on the rail." >}}

## Keyboard shortcuts {#keys}

Single keys, never while you type in a field. Press `?` for the list.

| Key | Does |
|---|---|
| `n` | Jump to now: the latest activity |
| `f` | Stick to the latest row, or stop |
| `e` | Switch the transcript between Narrative and Activity |
| `[` / `]` | Previous / next run on the path |
| `/` | Write a message |
| `?` | Show the shortcuts |

The first `Tab` stops are skip links: to the main content, what needs you (while a card waits), the
transcript and the message box.

## Guide agent {#composer}

Docked at the foot of an open room for collaborators and owners (hidden for watchers and on sealed
rooms), the **Guide agent** bar rests on one line and opens when you press it or `/`. It folds again on
`Esc` or a press elsewhere, once it is empty. It has one **Send** button (`Ctrl`/`Cmd`+`Enter`) and keeps your draft
across reloads:

| Mode | Reaches | When |
|---|---|---|
| **Now (next step)** | The running agent (default while a run is live) | At its next step, without interrupting it |
| **Next run** | The next run's brief, never a reviewer's | When that run starts; queuing never starts one |

While the factory drives a live run, **Now (next step)** steers *without* taking the driver token
(1 KiB max, 10 per run; past that, it queues). While you hold the token, it steers directly. While
another teammate holds it, an inline cue names them and **Send** queues your note for them. When
idle, only **Next run** is active. Live steering triggers the four-eyes notice on **Guide agent**
only, never in **Team**.

The **Session** disclosure under **Guide agent** holds **Run** (start a run), **Driver** (request,
take with a reason, give, interrupt; returns to the factory after 2 min disconnected or 15 min
idle), **Queued for the next run** (**Edit**, **Remove**, **steer now**), and **Room** (invite
`@github-login` or `human:<sub>`, close). Messages also offer **Remember this** (human steers →
[rule pull request on `AGENTS.md`]({{< relref "/docs/use/learning/lessons.md" >}})) and **fork here**.

### A steer drafted by your coding agent {#steer-link}

A coding agent's `steer` tool returns a `?steer=<draft>` link (10-minute TTL, viewer-only) that
opens the room with **Guide agent** pre-filled for you to read and **Send**
([Coding agents]({{< relref "/docs/use/interfaces/coding-agents.md#steer" >}})).

## On a phone {#phone}

{{< themed-img light="/images/web-ui/room-phone-light.png" dark="/images/web-ui/room-phone-dark.png" width="780" height="1688" class="maku-shot-phone" alt="The same room on a phone: the status band first, then what needs you." >}}

Below 640 px the header and dock reflow, and Now and Next clamp at two lines.

When an action is refused, the dock says why in words; every code is listed in
[Web UI reference › refusal reasons]({{< relref "/docs/reference/web-ui-settings.md#action-refusal-reasons" >}}).
