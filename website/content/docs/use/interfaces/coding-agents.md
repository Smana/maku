---
title: "Coding agents (MCP)"
weight: 25
diataxis: how-to
description: "Connect Claude Code, OpenCode, Codex and other coding agents to the Maku MCP server, hand off a side task without leaving your session, follow it, answer it, and draft a steer."
aliases:
  - /docs/use/coding-agents/
---

Your coding agent talks to Maku through an MCP server. You tell it, in your own words, to hand a
piece of work to Maku; it plans the issue, shows you a form, and follows the task while you keep
working. **Nothing starts, stops or is labelled on the agent's say**: only your answer to a form
does that, and approvals stay on the [room page]({{< relref "/docs/use/interfaces/room-page.md" >}}).

## How a hand-off flows {#flow}

![How a hand-off flows. You; Coding agent; Maku broker (/mcp); GitHub; Factory; You to Coding agent: "hand this to Maku: …"; Coding agent to Maku broker (/mcp): handoff (your words, or compiled issues); Maku broker (/mcp) to Coding agent: the drafted issue, workflow and cost; Coding agent to Maku broker (/mcp): start; Maku broker (/mcp) to You: form: File and start?; and 6 more](/images/diagrams/docs-use-interfaces-coding-agents-how-a-hand-off-flows.svg)

## Connect your agent {#connect}

Install `maku` ([the CLI]({{< relref "/docs/use/interfaces/cli.md#from-a-terminal-maku" >}})), then
run one command for your agent:

```bash
maku setup claude      # or opencode, codex, gemini, cursor, copilot
```

`setup` points `maku` at your broker, signs you in, registers an MCP server named `maku`, installs
the `maku-handoff` skill and the `/maku` command where the agent has one, removes the
`factory-handoff` skill and `/factory` command an older `maku` wrote, and ends with
`maku doctor --client <agent>`. It skips what is already done; `--print` shows what it would write
and writes nothing, and `--project` writes the project's config rather than your user config.

There are two ways the agent reaches the broker:

| Connection | What it is | Used for |
|---|---|---|
| **Direct** | The agent calls the broker's `/mcp` itself and signs in through your browser (OAuth). No `maku` process in between | Claude Code, where the connection is proven |
| **Relay**, `maku mcp` | A small stdio server that forwards every message to the broker with your token, unchanged | Every other agent, or any agent with `--relay` or `--advanced` |

`--advanced` also lists two tools that work on your disk: `room_checkout` and `room_resume`.

No `maku` at all? The room list's **Use maku from your terminal** fold prints a ready-made direct
entry for Claude Code and OpenCode: paste it, sign in, done.

| Agent | Connection | How you ask | Follows in the background |
|---|---|---|---|
| Claude Code | Direct; the skill is served by the broker | Plain words or `/maku` | Yes |
| OpenCode | Relay | Plain words or `/maku` | No |
| Codex (CLI, IDE, app) | Relay; `setup` sets `tool_timeout_sec = 900` | Plain words or `$maku-handoff` | No |
| Gemini CLI | Relay; accept its trust dialog for the folder once | Plain words | No |
| Cursor, Copilot | Relay, written as a config entry | Plain words | No |

In Codex, actions that reach GitHub (`start`, `answer`, `cancel`) keep asking for approval unless
you allow them. If Codex's approval policy turns forms off, a tool answers with the `maku` command
to run instead.

## Hand off a side task or a spec {#handoff}

Spot a bug mid-session and say so:

```text
/maku handoff fix the dead link in the install guide
```

| You hand off | Your agent calls | Cost on the broker |
|---|---|---|
| A short, concrete fix | `handoff` with your words: the broker's planner drafts the issue without reading the repository | One small planner call |
| A spec, a plan or a multi-file feature | `handoff` with 1 to 20 issues your agent compiled from the spec and the code, in the [Default Spec]({{< relref "/docs/use/workflow/writing-a-good-task.md#write-an-issue" >}}) | None: the broker only validates them |

Either way `handoff` stores the plan, asks at most one question, and shows the drafted issue, the
workflow and the cost ceiling. Read it: the agents see nothing else.

Then `start` opens a form. It says what the plan may spend on its workflow, and on any other you may
pick. Tick **File and start** (off by default); **Plan first** and the workflow can be changed there
too. The broker files each issue in dependency order through the factory App, for your linked GitHub
login, and labels it `factory/ready`. To put the work under a
[project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}}), name it
in your request. Your agent then shows the plan by step, with each issue's repository, workflow and amount,
and a link to its page, where you read each issue and change its workflow. One yes files every issue,
links them and starts them.

An agent that cannot show forms files nothing: it answers with `maku start --plan <id>`, which
confirms the same stored plan from your terminal.

## Follow, answer, stop {#follow}

| Tool | Does |
|---|---|
| `project` | Lists open projects, or shows one as its page does: progress and the amount, what needs you, its steps and what each issue waits for, then what is not started. It starts none of them: that is for you, on the page |
| `wait` | Follows a task or a whole project (`project`, up to 20 open tasks including teammates') until one needs you, mentions you in Team (`mentioned`), opens a pull request or ends. Where the agent can run it in the background, it does so right after `start`, unasked |
| `task` | Where one task stands, who started it (`By @login`), what it needs, what changed since you last asked, its spend, the gate's decision and the latest three read-only `Team` comments |
| `inbox` | Everything waiting for you across your tasks, including unread `@mentions`; `scope: "team"` adds open teammate blockers you can unblock |
| `answer` | Answers a task's question in a form (and restarts it if you maintain the repository), or queues a note for the next run |
| `notes` | Lists, edits or withdraws the notes queued for the next run |
| `cancel` | Stops a task, or discards it, after a form |
| `steer` | Drafts a steer as a link ([below](#steer)) |
| `rooms_list`, `room_tail`, `room_fork` | The rooms you can read (with `By @login` and `following`), one room's events, a fork of your own |

Coding agents stay read-only on `Team` discussion: `task` surfaces recent `Team` comments as untrusted data for context, and no MCP tool posts into `Team` or Slack. Write `Team` comments from the room page, Slack or `maku comment`.

Every tool answers with a short Markdown block. Your agent shows it unchanged with one line of its
own before it:

```markdown
**Pull request opened: #412 docs: install guide never says where the key lives**
In review · 18 min · $0.31
Next: review the pull request when ready.
[Pull request](https://github.com/owner/repo/pull/412) · [Task page](https://rooms.example/r/k3f7q2ab)
Also waiting on you: 2 tasks
```

Agents that list MCP prompts also offer `handoff`, `task` and `inbox` as slash commands.

## Steer from your agent {#steer}

`steer` never reaches a run by itself. It stores your note as a 10-minute draft that only you can
open and answers with the room's link (`…/r/<room>?steer=<draft>`); agents that support link prompts
open it for you. The room page loads with the composer filled in, and you press **Steer now**
([the composer]({{< relref "/docs/use/interfaces/room-page.md#composer" >}})). A note holds at most
1 KiB.

## The maku-handoff skill {#skill}

`maku-handoff` teaches your agent when and how to use these tools: hand off at once for a small side
task, compile 1 to 20 slices for a spec. The same text serves every agent.

| Where it comes from | When |
|---|---|
| The broker, over MCP | Agents that support MCP skills, on the direct connection |
| Your skills folder, written by `maku setup` | Every other agent |
| `maku skill install [--dir .agents/skills]` | Write it yourself into a repository or folder |

## Check it {#doctor}

```bash
maku doctor --client claude
```

Beyond the usual `dns`, `tls`, `login`, `github` and `skill` lines, `--client` checks the agent's
`maku` server entry, `gh`'s sign-in, and any skill or command left from before the rename, and
reports what the agent declared when it last connected (forms, link prompts, protocol revision).

When your login expires, the next tool call asks you to sign in again
([sign-in prompt]({{< relref "/docs/use/interfaces/cli.md#login-expires" >}})). Every tool's schema and
refusal is in the [CLI & MCP reference]({{< relref "/docs/reference/cli.md#the-mcp-server" >}}).
