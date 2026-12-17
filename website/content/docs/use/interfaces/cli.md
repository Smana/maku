---
title: "CLI & MCP"
weight: 20
diataxis: how-to
description: "Set up maku with one command, hand off side tasks or specs from your coding agent, follow rooms from the terminal, and manage lessons and skills."
aliases:
  - /docs/use/cli/
  - /docs/cli/
  - /docs/guide/terminal-and-coding-agent/
---

`maku` brings Maku rooms and hand-offs to your terminal and coding agent. It calls the broker with your own access token and never steers a live run, moves the driver token, or approves a pull request — those stay in the [web UI]({{< relref "/docs/use/interfaces/web-ui.md" >}}) or GitHub.

By the end of this chapter you will connect your coding agent in one command, hand off and start a side task without leaving your session, and follow it to its pull request.

## Install and set up `maku` {#from-a-terminal-maku}

Download `maku` from a [Maku release](https://github.com/Smana/maku/releases) and put it on your `PATH`. One command configures your rooms URL, signs in through OIDC, registers the `maku` MCP server and `/maku` skill, and runs the doctor checks:

```bash
maku setup claude      # or opencode, codex, gemini, cursor, copilot
```

It ends on `maku doctor`'s lines (`dns`, `tls`, `login`, `github`, `skill`, then `server`, `gh` and `legacy` for your coding agent). Pass `--advanced` (`maku setup claude --advanced`) if you also want `room_tail`, `room_fork`, `room_checkout`, and the `coordination_*` tools exposed to your coding agent.

For full flag reference, shell completion, and manual configuration, see [the `maku` CLI reference]({{< relref "/docs/reference/cli.md" >}}).

## Six tools and `/maku` {#hand-off-from-your-coding-agent}

`maku setup` registers the server as `maku`. Ask in plain language in any client; Claude Code and OpenCode also get four `/maku` verbs, and Codex also supports `$maku-handoff`:

| Client | How to ask | Background follow | Status |
|---|---|---|---|
| Claude Code | plain language or `/maku` | yes | tested |
| OpenCode | plain language or `/maku` | no | tested |
| Codex CLI | plain language or `$maku-handoff` | no | registered, not tested |
| Cursor, Copilot, Gemini | plain language | — | registered, not tested |

The Codex IDE extension and desktop app share Codex CLI's `config.toml` and skill folders (`~/.agents/skills`) and are not tested separately. In Codex, approvals stay on for actions that reach GitHub (`start`, `answer`, `cancel`) — choosing "always allow" is up to you — and if `mcp_elicitations` is turned off in Codex's approval policy, forms are declined and the tool prints the `maku` command to run instead.

For Claude Code and OpenCode, the four `/maku` verbs are:

| You type | What it does |
|---|---|
| `/maku handoff <what>` | Plans the work (`handoff`), then opens a form (`start`) to file and start it |
| `/maku task [task or #issue]` | Shows where a task stands, what it needs, what changed, its budget, and the gate's decision |
| `/maku inbox` | Lists everything waiting for you across your tasks |
| `/maku cancel <task> [discard]` | Stops the task, or discards it, after a confirmation form (`cancel`) |

Under the hood, your coding agent calls six MCP tools, `handoff`, `start`, `inbox`, `task`, `wait`, and `answer`, plus `cancel`. Full schemas and inputs live in [CLI & MCP reference › The MCP server]({{< relref "/docs/reference/cli.md#the-mcp-server" >}}).

## Hand off a side task or a spec {#handoff}

Spot a bug while working and tell your agent:

```text
/maku handoff fix the dead link in the install guide
```

[Chapter 3]({{< relref "/docs/use/workflow/your-first-task.md#paths" >}}) walks through a full hand-off.

1. For a short, concrete fix, your agent calls `handoff({text})` immediately with zero local file reads; the broker planner drafts the issue and returns the text, workflow, and budget (with no merge policy line until a pull request exists). For an existing spec/design (Superpowers, Spec Kit, OpenSpec, Kiro, RFC, or chat design) or a multi-file feature, your agent reads the spec or repo, compiles **1 to 5** Default Spec PR slices ([chapter 4]({{< relref "/docs/use/workflow/writing-a-good-task.md#write-an-issue" >}})), and submits them deterministically via `handoff({issues})` at $0 broker LLM cost (private-repo safe). If anything remains ambiguous, `handoff` asks one question and your reply updates the stored plan by id.
2. `start` re-validates the stored plan and opens a form you answer yourself: **File** (defaults to no) and **Start now** (defaults to yes wherever the planner serves the repository and you can write to it). You can also change the workflow in the form.
3. On confirmation, `maku` files the issue — or every slice in dependency order when `wholePlans` is on (the default) — with your own `gh` and applies `factory/ready`. Where the planner is disabled, `handoff({text})` returns `Planning is not available here; file on GitHub.` (compiled `handoff({issues})` still validates whenever the broker has the repository catalogue and handoff store wired).

## Follow and come back {#follow}

<span id="come-back"></span>

While you keep working, your agent can run `wait` in the background (if your client supports it) and wake when the task needs you, opens a pull request, or ends. Every everyday Maku tool answers with a short Markdown block:

```markdown
**Pull request opened: #412 docs: install guide never says where the key lives**
In review · 18 min · $0.31
Next: review the pull request when ready.
[Pull request](https://github.com/owner/repo/pull/418) · [Task page](https://rooms.example/r/k3f7q2ab)
Also waiting on you: 2 tasks
```

Parts the broker does not hold are left out, and the `Also waiting on you` line appears only when other tasks need you. Run `maku status <task>` in a terminal when you want the full local card with milestones.

When you return after time away, run `/maku inbox` (or `maku needs`) to see every task waiting on you, `/maku task <id>` to inspect state and milestones, `maku checkout <id>` to try a branch in a separate worktree, or `answer` to reply to a question or queue a note. Every CLI command and flag is documented in [the CLI & MCP reference]({{< relref "/docs/reference/cli.md#commands" >}}).


## When your login expires {#login-expires}

Maku stays in your coding agent's tool list when your login expires. The next time your agent calls
a Maku tool, your client shows a sign-in prompt of its own:

```text
Sign in to Maku. Your code is ABCD-EFGH: check that the page shows the same one.
```

Open the link, check the code and sign in. The call your agent made then runs, and you restart
nothing. If you take longer than 45 seconds, your agent says it is waiting for you to sign in:
finish in the page, then ask again.

A coding agent that cannot show such a prompt tells you to run `maku login` in a terminal; ask
again afterwards, with no restart. What else your agent may say when Maku cannot answer is in
[the CLI & MCP reference]({{< relref "/docs/reference/cli.md#when-maku-cannot-answer" >}}).

## Everyday terminal commands

```bash
maku rooms --needs-me                         # rooms waiting on you
maku status <room>                            # brief, budget, PR and next step
maku watch <room>                             # follow live room events
maku checkout <room>                          # open agent branch in a clean worktree
maku learning list --repo owner/name          # list repository lessons
maku learning skills --repo owner/name        # list repository run skills
maku learning skill <name> stop --reason "..." # stop a skill immediately
```

For manual installation and checksum verification, shell completion, admin commands (`install`, `db`, `preflight`, `repo`, `policy`, `routine`, `drill`), full MCP tool schemas, and troubleshooting, see the [CLI & MCP reference]({{< relref "/docs/reference/cli.md" >}}).
