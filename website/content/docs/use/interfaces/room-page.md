---
title: "The room page"
weight: 15
diataxis: how-to
description: "Read a room from its Now band down: the transcript in Narrative or Activity, the run path and each run's own view, Needs-you cards, the composer and Steer now, and the keyboard shortcuts."
aliases:
  - /docs/use/room-page/
---

Every task has a room: one live page of what each agent did and said, what the task waits on, and
the controls to act on it. **The short version:** read the coloured **Now band** at the top, act on any **Needs you** card,
and use the composer at the foot to leave a note or steer the run. Everything else is evidence.

## The page at a glance {#anatomy}

```mermaid
flowchart TB
  subgraph header["Header"]
    direction LR
    crumb["Breadcrumb<br/>project › repo › #issue"] --> band["Now band<br/>status · now · next · facts"]
  end
  subgraph body["Body"]
    direction LR
    needs["Needs you<br/>cards"] --> log["Transcript<br/>Narrative or Activity"]
    rail["Rail<br/>path · evidence · run setup · links"]
  end
  subgraph dock["Dock"]
    direction LR
    comp["Composer<br/>Room · Queue · Steer"] --> sess["Session<br/>run · driver · queue · room"]
  end
  header --> body --> dock
```

{{< themed-img light="/images/web-ui/room-light.png" dark="/images/web-ui/room-dark.png" width="1280" height="800" alt="A room waiting on a maintainer: the Now band says the run stopped at its budget with its work saved on its branch, and that a maintainer comments /factory retry to continue; the Narrative transcript, the rail with the stopped triager run, and the dock at the foot." >}}

From 1100 px wide the rail sits beside the transcript. Narrower, it folds into a labelled strip
that opens it as a drawer.

## The Now band {#now-band}

The band is tinted in the colour of the task's state, and holds what decides whether you step in:

| Part | What it says |
|---|---|
| **Status line** | Where the task stands, in fixed words: `Running — implementer, 13 min`, `Waiting for you — approve a pending action`, `Done — merged` |
| **Now** | The agent's latest sentence, its running call and how long ago. Press it (or `n`) to jump to that row. A run that went silent adds `quiet for N min`; with no run on, it reads `Last: … · 12 d ago` |
| **Next** | What the room waits on and who acts, then `Why: …`. It names only what no Needs-you card already holds |
| **Facts** | One budget meter (dollars and tokens, each *used of limit*, the bar coloured from 80 %), the merge mode with who merges (`shadow — a maintainer merges`), `Needs you · N`, `View only` when you can only watch, and **Stop** |

The band pulses only while an agent runs and its newest event is under two minutes old.

**Stop** takes two presses. Tick **Discard PR, branch and issue** first to also close the pull
request, delete the `agent/` branch and close the issue as not planned. Only the task's owner or a
maintainer of its repository may stop it.

## Needs you {#needs-you}

One card per thing waiting for you, deadlines first. Most cards act in place:

| Card | You can |
|---|---|
| **Approval** (a protected push, a pull request, a write tool, a flagged command, a new host) | Read its redacted `details`, then **approve** or **deny**. Unanswered, it denies itself after 30 min (attended) or 4 h (unattended). Under four-eyes, whoever prompted the turn cannot approve it |
| **Question**, **plan**, **recovery** | Answer, approve the plan, retry or **Run again deeper**, where the broker allows room acts |
| **Merge** or **review** | Follow the link to GitHub: merges and reviews happen there ([Merging]({{< relref "/docs/use/workflow/merging.md" >}})) |

## The transcript {#transcript}

The transcript is the log of record. A control at its top picks how it reads, and is remembered:

| View | Shows |
|---|---|
| **Narrative** (default) | The agents' prose, human messages, handoffs, verdicts and failures. Each step folds to one line (`Ran 3 commands · 1 rejected · 15 s`); a failed step opens itself. Boilerplate and plumbing stay out |
| **Activity** | Every step open, every row shown, each message with its author and time |

**Follow** keeps the view on the newest row while a run is on. Scroll up and it turns off; new rows
are then counted on a `N new below` chip that jumps back down. Briefs stay folded to their first
line. Screenshots from a
[browser-enabled repository]({{< relref "/docs/use/repositories/browser-verification.md" >}})
appear as cards in the transcript, each opening full size.

## The rail and a run's own view {#rail}

The rail holds the run's shape and set-up, top to bottom:

- **Path:** one node per run (implementer, reviewer, …) with its state, the reviewer's verdict on its
  node and the pull request beside its run; then the steps still ahead (`CI`, `maintainer review`,
  `merged`) with the merge mode as a pill. The step the task stands at reads `· waiting`; steps to
  come are dashed.
- **Evidence:** the sandbox checks and screenshots of the current head, once there are any.
- **Run setup:** the **Workflow** card (its name, **Will run**, the cost ceiling and **How it was
  chosen**), the **Merge policy** fold, the run's id, model and effort, the data class, who drives,
  the run skills each run loaded (with **Stop offering** buttons for writers) and the lessons it
  recalled. It is closed while a run is on and open when none is.
- **Links:** the issue, the pull request, the routine that started the task, and your operator's
  dashboards.

Hover or focus a node to see its card: start, end, tool counts, models and who steered it. On a
touch screen, the first tap opens the card and the second opens the run.

**Click a node to open that run's own view.** The page narrows to that run: an **All runs** bar on
top, the run's events only, and its screenshots. The address gains `#run=<id>`, so you can share it;
**All runs** or `Esc` returns to the whole room.

{{< themed-img light="/images/web-ui/room-run-view-light.png" dark="/images/web-ui/room-run-view-dark.png" width="1280" height="800" alt="A merged room narrowed to its implementer run, the All runs bar under the header." caption="A run's own view, opened from its node on the rail." >}}

## Keyboard shortcuts {#keys}

Single keys, never while you type in a field. Press `?` for the list.

| Key | Does |
|---|---|
| `n` | Jump to now: the latest activity |
| `f` | Follow the transcript's tail, or stop following |
| `e` | Switch the transcript between Narrative and Activity |
| `[` / `]` | Previous / next run on the path |
| `/` | Write a message |
| `?` | Show the shortcuts |

The first three `Tab` stops are skip links: to the main content, the transcript and the message box.

## The composer and Steer now {#composer}

Your draft survives a refresh, and `Ctrl`/`Cmd`+`Enter` sends. **Deliver to** says where **Send** puts the message:

| Deliver to | Reaches | When |
|---|---|---|
| **Room** | People. An agent sees it only if it reads the room | Now |
| **Queue** | The next run's brief, never a reviewer's | When that run starts; queuing never starts one |
| **Steer** | The running agent, if you hold the driver token | At its next step, without interrupting it |

**Steer now** appears beside **Send** while the factory drives a running room. It reaches the
running agent at its next step *without* taking the driver token. A steer holds at most 1 KiB, and a run takes 10; past that, your note is
queued instead and the dock says so. Steering makes you a prompter of that run, so four-eyes bars
you from approving its next gated action.

The **Session** disclosure under the composer holds the rest:

| Group | Holds |
|---|---|
| **Run** | Start a run in a room of your own |
| **Driver** | **Request driver token** (from the factory it moves at once, after you confirm), **take** it as owner with a reason, **Give** it back, or **interrupt** the current step. A held token returns to the factory after 2 min disconnected or 15 min idle |
| **Queued for the next run** | Each queued note, with **Edit**, **Remove** and **steer now** until it is delivered |
| **Room** | Invite a member, and room-level actions |

Two more actions sit on the messages themselves: **Remember this** on a human steering message
turns it into a [repository lesson]({{< relref "/docs/use/learning/lessons.md" >}}) (repository
writers), and **fork here** starts a room of your own from that point.

### A steer drafted by your coding agent {#steer-link}

Your coding agent can draft a steer but never send one. Its `steer` tool returns a link to the room
with `?steer=<draft>`: open it, and the composer is already filled in. Read it, then press **Steer
now** yourself. A draft lasts 10 minutes and only you can open it
([Coding agents]({{< relref "/docs/use/interfaces/coding-agents.md#steer" >}})).

## On a phone {#phone}

{{< themed-img light="/images/web-ui/room-phone-light.png" dark="/images/web-ui/room-phone-dark.png" width="780" height="1688" class="maku-shot-phone" alt="The same room on a phone: the Now band first, with its lines clamped, the budget and merge lines, and the dock at the foot." >}}

Below 640 px the header and dock reflow, and Now and Next clamp at two lines.

When an action is refused, the dock says why in words; every code is listed in
[Web UI reference › refusal reasons]({{< relref "/docs/reference/web-ui-settings.md#action-refusal-reasons" >}}).
