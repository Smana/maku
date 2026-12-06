---
title: "Cheat sheet"
weight: 5
diataxis: reference
description: "Every label, comment command, Slack action, coding-agent tool, and maku command on one page."
aliases:
  - /docs/guide/cheat-sheet/
---

Every way to talk to Maku, on one page. Labels and comments go on the GitHub issue unless the row says otherwise; only a maintainer's count.

## Labels you put on {#labels}

| Label | What happens |
|---|---|
| `factory/ready` | Starts the issue as a task |
| `workflow:<name>` | Before `factory/ready`: picks `workflow:quick`, `workflow:careful`, or another configured workflow (no label runs `standard`) |
| `harness:<name>` | Before `factory/ready`: a maintainer picks `harness:openhands` or `harness:opencode` (no label runs the factory's default, `defaults.harness`, which is OpenHands when unset) |
| `model:<alias>` | Before `factory/ready`: a maintainer pins the implementer and the reviewer to one gateway alias, such as `mistral-standard`; a provider alias needs a public task |
| `factory/stop` | Ends the task's runs; its branch stays. On the pinned control issue, it stops every task |
| `factory/revert` | On a pull request merged automatically, within 7 days: opens the revert |
| `factory/publish` | On a RunLore proposal's stub issue (`factory/proposed`): files the fix issue ([RunLore]({{< relref "/docs/concepts/runlore.md" >}})) |
| `plan-first` | The scoper writes a plan and waits for a maintainer's approval before any change |
| `report` | Findings on the issue, no branch |
| `factory/review` | On a person's pull request: one review verdict, no push |

## Issue body requests {#issue-requests}

Start an issue body with these lines and label it `factory/ready` (maintainers only; [Author, draft and recommend skills]({{< relref "/docs/use/learning/skill-authoring.md" >}})):

| First lines | What happens |
|---|---|
| `skill: generate <sentence>` (optional next line: `lessons: L-3 L-7`) | Drafts a new run skill in `.agents/skills/` via a pull request and codifies any named lessons on merge |
| `skill: remove <name>` | Opens a pull request deleting `.agents/skills/<name>/` directly (no run, no model) |

## Comments you write {#comments}

| Comment | What happens |
|---|---|
| `/factory retry` | Tries a failed or escalated task again, or proceeds on the scoper's assumption |
| `/factory retry harness=openhands` | On an escalated OpenCode task, alone on a line: keeps the failed attempt counted, then reruns the task on OpenHands on the same branch |
| `/factory split` | Accepts a proposed split; the parts then open one at a time |
| `/factory plan approve` | Starts the implementer on the proposed plan |
| `/factory plan revise <comment>` | The scoper re-plans once with that comment |
| `/factory plan split` | Splits the plan into parts |
| `/factory retry deeper` | Retries on the next workflow up: quick → standard → careful |
| `/factory fix` | On a `report` issue: files a change task from the findings |
| `/factory remember <text>` | Teaches the repository a lesson the next implementer and reviewer runs recall ([repository lessons]({{< relref "/docs/use/learning/lessons.md" >}})); needs `write` and `learning.enabled` |
| `/factory forget L-<n>` | Stops that lesson |

## On the pull request {#pull-request}

| You do | What happens |
|---|---|
| Request changes | A new run revises the same branch, with your review as its brief |
| Nothing, when it conflicts with main | A rebase run, one of the task's CI fix runs, rebases the branch onto main; with none left, it waits for you |
| Read **Try it**, at the end of the body (only when the repository has an `enforceOutputs` list) | The `maku checkout` line for its branch, and the room's link |
| Approve, from the web page | The commit you approved merges within a minute |
| `gh api repos/<owner>/<repo>/pulls/<n>/reviews -f commit_id=<sha> -f event=APPROVE` | Approves exactly the commit you read |
| `/factory skill-override <40-hex-sha> <why>` | Comment on a PR held as `skill_security`: clears the scan hold for that exact head commit ([security scan]({{< relref "/docs/use/learning/skill-security-scan.md" >}})) |

## Labels the factory puts on {#factory-labels}

| Label | It means |
|---|---|
| `factory/needs-author` | It asked a question: answer in the Slack thread or with `answer` in your coding agent |
| `factory/split-proposed` | It proposed a split: `/factory split` or `/factory retry` |
| `factory/class:<class>` | On every pull request: the merge policy predicted for its diff |
| `factory/child-of:#<n>` | On a part's issue: the split it belongs to |
| `factory/stale` | On a pull request it closed after 14 days with no maintainer activity |

## In Slack {#slack}

| You write or press | You get |
|---|---|
| `@factory link` / `@factory unlink` | A one-time page that links your Slack user to your GitHub login / removes the link |
| `@factory <request>` | One plan message: issue, Workflow select, Budget |
| A reply in the plan's thread, or a workflow choice | The same plan message, updated in place |
| **Confirm**, then the Confirm card's **Confirm** (the author) | The issue filed and the task started |
| `status`, `needs me`, `what changed`, `the pull request` | State, budget, and gate decision, read from the broker |
| Reply to a question, then **Confirm** | Writes the decision record to the issue; restarts the task when you are a maintainer |
| `stop` or **Stop**, then **Confirm** (a maintainer) | Ends the task's run; the pull request stays open (`Ended: stopped`) |
| `retry` or **Retry**, then **Confirm** (a maintainer) | Runs an escalated task again and edits the end line in place |

## In your coding agent {#coding-agent}

| You type | You get |
|---|---|
| `/maku handoff <what>` | A stored plan (`handoff`), then a confirmation form (`start`) that files and starts the task |
| `/maku task [task or #issue]` | Where the task stands, what it needs, what changed, its budget, and the gate's decision |
| `/maku inbox` | Everything waiting for you across your tasks |
| `/maku cancel <task> [discard]` | A confirmation form (`cancel`) that stops the task, or discards it |

The tools behind them ([Maku CLI › MCP server]({{< relref "/docs/reference/cli.md#the-mcp-server" >}})):

| Tool | Does |
|---|---|
| `handoff` | Plan work from your words (`{text}`) or validate 1–5 locally compiled Default Spec slices (`{issues}`), answering at most one question; stores the plan on the broker |
| `start` | Show a confirmation form with the issue(s), workflow, and budget; files with your `gh` (all slices in `dependsOn` order by default) and starts the task |
| `inbox` | List what is waiting for you across your tasks |
| `task` | Read one task's state, needs, changes since your last call, budget, and merge gate decision |
| `wait` | Wait in a background task until a task needs you, opens a pull request, or ends |
| `answer` | Answer an open question (and restart the task when you maintain the repository) or leave a note for the next run |
| `cancel` | Stop the task, or discard it, behind a confirmation form |

`maku setup <client> --advanced` additionally exposes `room_tail`, `room_fork`, `room_checkout`, and the `coordination_*` tools. No tool approves or stops a task on the agent's say.

## In your terminal {#terminal}

```bash
maku setup claude                 # configures, signs in, registers maku and runs doctor
maku doctor                       # every line should read ok
maku rooms --mine                 # your tasks; also --needs-me, --all
maku needs                        # what needs you, new since your last call
maku status <task>                # brief, card, what needs you
maku why <task>                   # why it stopped, and what to do next
maku changes <task>               # what changed since your last call
maku post <task> --queue "<note>" # a note for the next run
maku checkout <task>              # the branch in a worktree beside the repo
maku watch <task>                 # follow a room live
maku routine list                 # bound upkeep routines and yield
maku learning teach "<rule>"      # teach a repository lesson
maku learning list                # list repository lessons
maku learning skills              # list repository run skills
maku learning skill <name> stop --reason "<why>" # stop a skill immediately
maku learning skill <name> resume # lift a skill stop
maku help                         # the everyday commands; maku help <command> for one
```

Every command and flag: [Use › the `maku` CLI]({{< relref "/docs/reference/cli.md#commands" >}}).

**Back to:** [the guide's contents]({{< relref "/docs/use/workflow/_index.md" >}}).
