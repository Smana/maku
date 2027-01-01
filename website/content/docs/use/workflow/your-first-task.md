---
title: "3. Get started in five minutes"
linkTitle: "3. Get started"
weight: 30
diataxis: tutorial
description: "One task from request to merged pull request, four ways: a Slack mention, your coding agent through MCP, the web UI's New task, or a GitHub issue and a label."
aliases:
  - /docs/guide/your-first-task/
---

By the end of this chapter you will have handed the factory one small fix and merged its pull
request. Pick the path that matches where you work; all four end at the same pull request.

| You are in | Path | You need |
|---|---|---|
| A Slack conversation | [Slack](#paths) | Your Slack user linked, a channel the App serves or a DM |
| Your coding agent (Claude Code, OpenCode, Codex…) | [Coding agent](#paths) | `maku` set up for your agent |
| The web UI | [New task](#paths) | Maintainer rights (or write access, where allowed) |
| GitHub | [GitHub issue](#paths) | Maintainer rights on the repository |

Your five minutes are the request and the review. The agents' work in between takes ten to twenty
minutes, and you do not have to watch.

![Your First Task. You; Slack, agent, web UI or GitHub; The factory; GitHub; You to Slack, agent, web UI or GitHub: describe the fix; Slack, agent, web UI or GitHub to You: the issue as it will be filed; You to Slack, agent, web UI or GitHub: confirm, then start it; Slack, agent, web UI or GitHub to GitHub: the issue, labelled factory/ready; and 6 more](/images/diagrams/docs-use-workflow-your-first-task-your-first-task.svg)

## Pick your path {#paths}

{{< tabs >}}
{{< tab name="Slack" icon="chat-alt-2" >}}

**1. Link your Slack user, once.** Mention `@maku link` (or send `link` in a DM), open the one-time
page, sign in and press **Link**.

**2. Ask in your own words.** Say what is wrong, what it should be, and where:

```text
@maku docs/install.md links to quickstart-old.md, which does not exist.
It should link to quickstart.md.
```

**3. Read the plan.** Within seconds the App posts one plan message: the repository, the exact
**Issue**, the workflow card (`Workflow`, `Will run`, `Cost`) and **Confirm / Cancel**. Check the
issue first: the agents read nothing else, and the planner copies your words without checking the
repository ([chapter 4]({{< relref "/docs/use/workflow/writing-a-good-task.md#slack-requests" >}})).

**4. Edit by replying.** A reply in the thread revises the plan in place, with the changes marked.

**5. Confirm, twice.** You, the author, press **Confirm**; a Confirm card names the exact line it
files. Press its **Confirm** within ten minutes, and the App posts the room link:

```text
Filed #N for @you; the factory starts it. Room: https://rooms.example/r/<room>
```

**6. Follow in the thread.** It posts when the task starts, needs you, opens a pull request and
ends. Reply `status`, `needs me` or `the pull request` at any time.

**7. Approve on GitHub.** The merger merges the approved commit two to three minutes later, and the thread
says so. More: [Slack App]({{< relref "/docs/use/interfaces/slack.md" >}}).

{{< /tab >}}
{{< tab name="Coding agent" icon="terminal" >}}

**1. Set up, once.** Install `maku` ([CLI]({{< relref "/docs/use/interfaces/cli.md#from-a-terminal-maku" >}})), then:

```bash
maku setup claude      # or opencode, codex, gemini, cursor, copilot
```

It signs you in, connects your agent and ends with `maku doctor`: every line should read `ok`.

**2. Hand off a side task.** When you spot a bug mid-session, tell your agent:

```text
/maku handoff test-storage-dashboard.py finds no dashboard when the
repo is checked out under .claude/: it matches SKIP against the absolute path
```

**3. Read the plan.** `handoff` shows the drafted issue, the workflow and the cost ceiling:

```markdown
ci(tests): test-storage-dashboard finds no dashboard under .claude/

## What is wrong
scripts/ci/tests/test-storage-dashboard.py:35 matches SKIP against the
absolute path, so checkouts under `.claude/` find 0 dashboards.

## What it should be
Match SKIP against the path relative to the repository root.

## Acceptance check
Running the test from a `.claude/worktrees/t` worktree and from a normal
checkout both exit 0.
```

**4. Confirm and start.** Your agent calls `start`, which opens a form. Tick **File and start** (off
by default). Maku files the issue for your GitHub login and labels it `factory/ready`. An agent with
no forms files nothing and gives you `maku start --plan <id>` to run instead.

**5. Let your agent follow it.** Where it can, your agent runs `wait` in the background and speaks
up when the task needs you, opens a pull request or ends:

```markdown
**Needs you: #2759 ci(tests): test-storage-dashboard finds no dashboard …**
Waiting on you · 14 min · $0.16
Next: review pull request #2760, which the reviewer approved.
[Pull request](https://github.com/owner/repo/pull/2760) · [Task page](https://rooms.example/r/gmmrmund)
```

**6. Try the branch (optional).** `maku checkout gmmrmund` puts it in a new worktree beside yours.

**7. Approve.** On GitHub, or with `maku approve gmmrmund`, which approves the exact head you saw.
More: [Coding agents]({{< relref "/docs/use/interfaces/coding-agents.md" >}}).

{{< /tab >}}
{{< tab name="New task" icon="plus-circle" >}}

**1. Open the room list** and press **New task**.

**2. Describe the fix** in a few sentences, pick the repository (or **Auto**), and press **Plan**.

**3. Read the plan:** the drafted issue (click its title to open it), **Workflow**, **Will run** and
the cost. Answer the planner's question if it asks one, or press **Accept recommendation**.

**4. Press Start.** Maku files the issue for your GitHub login, labels it, and links its room.

**5. Approve on GitHub** once the reviewer has spoken. More:
[Web UI › New task]({{< relref "/docs/use/interfaces/web-ui.md#new-task-and-investigate-with-an-agent" >}}).

{{< /tab >}}
{{< tab name="GitHub issue" icon="code" >}}

**1. Write the issue.** One defect, three sections ([chapter 4]({{< relref "/docs/use/workflow/writing-a-good-task.md" >}})):

```markdown
docs: the logging page lists the wrong chart version

## What is wrong
docs/observability/logs.md says version 0.13.9. The repository pins 0.13.10.

## What it should be
The page says 0.13.10, the version the repository pins.

## Acceptance check
- docs/observability/logs.md names 0.13.10.
- No other page names 0.13.9 for this chart.
```

**2. Label it `factory/ready`.** Only a maintainer's label counts, and the factory snapshots the
issue at that moment.

**3. Follow the factory's comments.** First a card with the workflow, its stages and its cost, then:

```text
Maku task `gmmrmund` started the implementer's run `tabl4eue` on branch `agent/gmmrmund`.

- Budget: up to $2.55 for this run, 45 minutes
- Watch: https://rooms.example/r/gmmrmund
- Stop: apply the label `factory/stop`
```

Open **Watch** to see the run live ([the room page]({{< relref "/docs/use/interfaces/room-page.md" >}})).

**4. Read the reviewer's verdict.** One advisory comment, approved or changes requested, naming
the commit it checked.

**5. Review and approve.** **Request changes** starts a revision run on the same branch; **Approve**
merges the approved head.

{{< /tab >}}
{{< /tabs >}}

## What just happened {#agents-work}

Whichever path you took, the factory:

1. **Snapshotted the issue** when labelled (later edits need `factory/ready` again).
2. **Triaged it** into a workflow and a budget ([chapter 4]({{< relref "/docs/use/workflow/writing-a-good-task.md#classes" >}})).
3. **Ran the implementer** on `agent/<task>`: following the default branch's merged `AGENTS.md`, it made the smallest change for the acceptance checks (listing extras under `## What was left out`) and ran the checks declared in `.github/agent-checks.yaml`, if any, before pushing.
4. **Ran the reviewer**, which checked the pull request against your acceptance check.
5. **Handed it to you** for the final approval, unless a live merge policy let it merge on its own.

## You review {#you-review}

Review the pull request as you would a colleague's. Its body has four headings: **What changed**,
**Why**, **How it was verified** (the commands run, and what could not run) and **What was left
out**. Where the factory publishes the pull request itself, it adds **Try it**: the `maku checkout`
line and the room's link. An **Evidence** comment lists the sandbox checks of the current head.

- **Request changes:** a revision run on the same branch, with your review as its brief.
- **Approve:** once the implementer has stopped, so your approval lands on the head you read
  ([chapter 7]({{< relref "/docs/use/workflow/merging.md#approve-the-exact-head" >}})).

If the merger cannot merge, it comments the reason; [chapter 7]({{< relref "/docs/use/workflow/merging.md#why-a-human" >}}) explains each.

**Next:** [chapter 4]({{< relref "/docs/use/workflow/writing-a-good-task.md" >}}) shows how to write requests the agents finish on the first try.
