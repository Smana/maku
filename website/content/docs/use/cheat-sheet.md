---
title: "Cheat sheet"
weight: 5
diataxis: reference
description: "Every label, comment command, Slack action, coding-agent tool, and maku command on one page."
aliases:
  - /docs/guide/cheat-sheet/
---

Every way to talk to Maku, on one page: GitHub, the room page, Slack, your coding agent and the terminal. Labels and comments go on the GitHub issue unless the row says otherwise; only a maintainer's count.

## Labels you put on {#labels}

| Label | What happens |
|---|---|
| `factory/ready` | Starts the issue as a task |
| `workflow:<name>` | Before `factory/ready`: picks `workflow:quick`, `workflow:careful`, or another configured workflow (no label: uses the repository default in `.github/maku.yaml`, else triage picks one) |
| `harness:<name>` | Before `factory/ready`: a maintainer picks `harness:openhands`, `harness:opencode` or `harness:codex` (no label runs the factory's default, `defaults.harness`, which is OpenHands when unset) |
| `model:<alias>` | Before `factory/ready`: a maintainer pins the implementer and the reviewer to one gateway alias, such as `mistral-standard`; a provider alias needs a public task |
| `factory/stop` | Ends the task's runs; its branch stays. On the pinned control issue, it stops every task |
| `factory/revert` | On a pull request merged automatically, within 7 days: opens the revert |
| `factory/publish` | On a RunLore proposal's stub issue (`factory/proposed`): files the fix issue ([RunLore]({{< relref "/docs/concepts/runlore.md" >}})) |
| `plan-first` | The scoper writes a plan and waits for a maintainer's approval before any change ([plans]({{< relref "/docs/use/workflow/plans-and-splits.md#plan-first" >}})) |
| `report` | Findings on the issue, no branch |
| `factory/review` | On a person's pull request: one review verdict, no push |
| `maku/project` (your platform's project label) | On an umbrella issue: makes it a [project]({{< relref "/docs/use/repositories/projects.md" >}}); its sub-issues are the members |

## Issue body requests {#issue-requests}

Start an issue body with these lines and label it `factory/ready` (maintainers only; [Author, draft and recommend skills]({{< relref "/docs/use/learning/skill-authoring.md" >}})):

| First lines | What happens |
|---|---|
| `skill: generate <sentence>` | Drafts a new run skill in `.agents/skills/` via a pull request |
| `skill: import <owner/repo> <path[@ref]>` + `roles: <roles>` | Copies a pinned skill from `skills.trustedSources` into a pull request (no model, scanned by SkillSpector) |
| `skill: remove <name>` | Opens a pull request deleting `.agents/skills/<name>/` directly (no run, no model) |

## Comments you write {#comments}

| Comment | What happens |
|---|---|
| `/factory retry` | Starts a task that waits for another issue without it, or tries an escalated task again (continuing from its saved branch after a budget stop or a stall), or proceeds on the scoper's assumption; a `plan-first` task shows a plan for approval first |
| `/factory retry harness=openhands` | On an escalated OpenCode task, alone on a line: keeps the failed attempt counted, then reruns the task on OpenHands on the same branch |
| `/factory split` | Accepts a proposed split; the parts then open one at a time |
| `/factory plan approve` | Starts the implementer on the proposed plan |
| `/factory plan revise <comment>` | The scoper re-plans once with that comment. After a second one, a maintainer's `/factory retry` plans again |
| `/factory plan split` | Splits the plan into parts, when it proposes some |
| `/factory plan skip` | Starts a stopped plan-first task without a plan. A maintainer only |
| `/factory retry deeper` | Retries on the next workflow up: quick → standard → careful |
| `/factory fix` | On a `report` issue: files a change task from the findings |
| `/factory remember <text>` | Proposes a rule for `AGENTS.md` on branch `maku/rules` ([teach a rule]({{< relref "/docs/use/learning/lessons.md" >}})); needs `write` access |
| `/factory forget` | Replies with a link to `AGENTS.md`: remove a rule by editing the file directly |

## On the pull request {#pull-request}

| You do | What happens |
|---|---|
| Request changes | A new run revises the same branch, with your review as its brief |
| Nothing, when it conflicts with main | A rebase run, one of the task's CI fix runs, rebases the branch onto main; with none left, it waits for you |
| Read the body | **What changed**, **Why**, **How it was verified**, **What was left out**; and **Try it** (the `maku checkout` line and the room's link) where the factory publishes the pull request |
| Read the **Evidence** comment | The sandbox checks and screenshots of the current head, kept in sync |
| Approve, from the web page | The commit you approved merges two to three minutes later |
| `maku approve <room>` | Shows the head and its evidence, approves exactly that commit with your `gh`, follows it until it merges |
| `gh api repos/<owner>/<repo>/pulls/<n>/reviews -f commit_id=<sha> -f event=APPROVE` | Approves exactly the commit you read |
| `/factory skill-override <40-hex-sha> <why>` | Comment on a PR held as `skill_security`: clears the scan hold for that exact head commit ([security scan]({{< relref "/docs/use/learning/skill-security-scan.md" >}})) |

## Labels the factory puts on {#factory-labels}

| Label | It means |
|---|---|
| `factory/needs-author` | It asked a question: answer in the Slack thread or with `answer` in your coding agent |
| `factory/split-proposed` | It proposed a split: `/factory split` or `/factory retry` |
| `factory/proposed` | A RunLore proposal's stub issue: `factory/publish` files it |
| `factory/class:<class>` | On every pull request: the merge policy predicted for its diff |
| `factory/child-of:#<n>` | On a part's issue: the split it belongs to |
| `factory/stale` | On a pull request it closed after 14 days with no maintainer activity |

## In the room {#room}

| You press | You get |
|---|---|
| **Steer now** | Your note reaches the running agent at its next step (1 KiB, 10 per run) |
| **Deliver to: Queue**, then **Send** | A note in the next run's brief |
| **Stop**, twice (tick **Discard PR, branch and issue** to throw it away) | The task stops |
| **approve** / **deny** on a Needs-you card | Decides an agent's approval request |
| **Retry**, **Run again deeper** | Runs an escalated task again, or one workflow up |
| **Remember this** on your steering message | Proposes a rule for `AGENTS.md` in a pull request |
| `n` `f` `e` `[` `]` `/` `?` | Now, follow, Narrative/Activity, previous/next run, write, help ([shortcuts]({{< relref "/docs/use/interfaces/room-page.md#keys" >}})) |

## In Slack {#slack}

| You write or press | You get |
|---|---|
| `@maku link` / `@maku unlink` (or `link` in a DM) | A one-time page that links your Slack user to your GitHub login / removes the link |
| `@maku <request>`, or a DM | One plan message: issue, workflow, cost, **Confirm** |
| A reply in the plan's thread, or a workflow choice | The same plan message, updated in place |
| **Confirm**, then the Confirm card's **Confirm** (the author) | The issue filed and the task started |
| `status`, `needs me`, `what changed`, `the pull request` | State, budget, and gate decision, read from the broker |
| Reply to a question, then **Answer** | Writes the decision record to the issue; restarts the task when you are a maintainer |
| **Approve plan**, **Split**, or a reply / **Accept split**, **Keep as one** | Decides a plan or a split |
| `steer: <text>`, `next run: <text>` | A note queued for the next run |
| `amend: <text>` | An amendment every later brief quotes |
| `stop` or **Stop**, then **Confirm** (a maintainer) | Ends the task's run; the pull request stays open |
| `retry`, **Retry** or **Run again deeper**, then **Confirm** (a maintainer) | Runs an escalated task again, or one workflow up |
| `inbox`, `my tasks`, `help` (in a DM) | What waits on you, your open rooms, what the App understands |
| Plain reply in a Team DM thread, or **Mute this room** | Mirrors your reply back to **Team**, or silences further Team comment DMs for that room |

## In your coding agent {#coding-agent}

| You type | You get |
|---|---|
| `/maku handoff <what>` | A stored plan (`handoff`), then a confirmation form (`start`) that files and starts the task |
| `/maku task [task or #issue]` | Where the task stands, what it needs, what changed, its budget, and the gate's decision |
| `/maku inbox` | Everything waiting for you across your tasks |
| `/maku cancel <task> [discard]` | A confirmation form (`cancel`) that stops the task, or discards it |

The tools behind them ([Coding agents]({{< relref "/docs/use/interfaces/coding-agents.md" >}})):

| Tool | Does |
|---|---|
| `handoff` | Plans work from your words (`{text}`) or validates 1 to 20 locally compiled Default Spec slices (`{issues}`), each in its own `repository` when the plan goes into a `project` or makes one (`newProject`); stores the plan on the broker |
| `start` | A form with the issues, workflow and cost; **File and start** files them for your GitHub login, all slices in `dependsOn` order, and starts the task |
| `wait` | Waits, in the background, until a task needs you, opens a pull request or ends |
| `task`, `inbox` | One task's state, needs, changes and budget; everything waiting for you |
| `answer` | Answers an open question, or queues a note for the next run |
| `cancel` | Stops the task, or discards it, behind a form |
| `rooms_list`, `room_tail`, `room_fork` | Lists rooms (by repository or project), reads a room's events, forks a room |
| `notes` | Lists, edits or withdraws your queued notes |
| `steer` | Drafts a steer: a link that opens the room with the composer filled in; you press **Steer now** |

`maku setup <client> --advanced` adds `room_checkout` and `room_resume`, which work on your disk. No tool
approves, merges or steers on the agent's say.

## In your terminal {#terminal}

```bash
maku setup claude                 # configures, signs in, registers maku and runs doctor
maku doctor                       # every line should read ok
maku start "<request>"            # plan, show the card, file and start on yes
maku rooms --mine                 # your tasks; also --needs-me, --all, --project
maku needs                        # what needs you, new since your last call
maku projects                     # the projects you can see
maku status <task>                # brief, card, what needs you
maku why <task>                   # why it stopped, and what to do next
maku changes <task>               # what changed since your last call
maku post <task> --queue "<note>" # a note for the next run
maku queue ls <task>              # queued notes; also edit, rm
maku answer <task> "<line>"       # answer the scoper's question
maku retry <task> --deeper        # run again, one workflow up
maku cancel <task> --discard      # stop it and close its PR, branch and issue
maku approve <room>               # approve the exact head, follow it to merge
maku checkout <task>              # the branch in a worktree beside the repo
maku watch <task>                 # follow a room live
maku routine list                 # bound upkeep routines and yield
maku repo lint                    # check the factory's files in your checkout
maku repo check <owner/name>      # check fence, readiness files, merge target, Apps, and ruleset
maku teach "<rule>"              # propose a rule for AGENTS.md (alias: maku learning teach)
maku skills                       # list repository run skills (alias: maku learning skills)
maku skill <name> stop --reason "<why>" # stop a skill immediately (alias: maku learning skill)
maku skill <name> resume          # lift a skill stop
maku help                         # the everyday commands; maku help <command> for one
```

Every command and flag: [Reference › the `maku` CLI]({{< relref "/docs/reference/cli.md#commands" >}}).

**Back to:** [the guide's contents]({{< relref "/docs/use/workflow/_index.md" >}}).
