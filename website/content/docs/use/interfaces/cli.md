---
title: "CLI & MCP"
linkTitle: "CLI (maku)"
weight: 20
diataxis: how-to
description: "Install and set up maku, start a task from your terminal, follow and act on tasks, approve the exact head, and sign in again when your login expires."
aliases:
  - /docs/use/cli/
  - /docs/cli/
  - /docs/guide/terminal-and-coding-agent/
---

`maku` is Maku's command-line tool. It reads rooms, starts and follows tasks, and acts on them with
your own sign-in. It never steers a live run, moves the driver token or decides an approval: those
stay on the [room page]({{< relref "/docs/use/interfaces/room-page.md" >}}).

## Install and set up `maku` {#from-a-terminal-maku}

Download `maku` from a [Maku release](https://github.com/Smana/maku/releases) for Linux or macOS
(amd64 or arm64), check it against the release's `maku.sha256`, and put it on your `PATH`. Then
pick one:

```bash
maku setup claude                 # with a coding agent: configure, sign in, connect the agent, run doctor
maku configure --url https://rooms.example.com && maku login   # terminal only
```

The broker's URL is enough: it serves the rest. The room list's **Use maku from your terminal** fold
prints both lines for your install, each with a **Copy** button.

{{< themed-img light="/images/web-ui/cli-setup-light.png" dark="/images/web-ui/cli-setup-dark.png" width="1280" height="800" alt="The Use maku from your terminal fold on the room list, with numbered install, configure and sign-in steps." >}}

`maku doctor` checks the set-up in the order things fail (`dns`, `tls`, `login`, `github`,
`skill`) and prints the fix for each ([When things go wrong]({{< relref "/docs/use/workflow/when-things-go-wrong.md#doctor" >}})).

<span id="hand-off-from-your-coding-agent"></span><span id="handoff"></span>

**From your coding agent**, the same commands run as MCP tools: see
[Coding agents (MCP)]({{< relref "/docs/use/interfaces/coding-agents.md" >}}).

## Start a task {#start}

```bash
maku start "docs/install.md links to quickstart-old.md; it should link to quickstart.md"
```

`maku start` plans the request through the broker, prints the workflow card and the drafted issue,
and asks `File and start? [y/N]`. On yes it files the issue with your `gh` and labels it.

| Flag | Does |
|---|---|
| `--repository owner/name` | The repository; omitted, the planner picks one from your words |
| `--project <project>` | Files each issue under that [project]({{< relref "/docs/use/repositories/projects.md" >}})'s umbrella issue |
| `--workflow <name>` | Pins a workflow (a maintainer's choice) |
| `--plan-first` | The scoper writes a plan and waits for approval before any change |
| `--without-lessons` | Runs without the repository's [lessons]({{< relref "/docs/use/learning/lessons.md" >}}) |
| `--plan <id>` | Confirms a plan your coding agent already stored, when it could not show you a form |

## Follow and come back {#follow}

<span id="come-back"></span><span id="everyday-terminal-commands"></span>

| Command | Shows |
|---|---|
| `maku needs [--since …] [--repo …] [--project …] [--team]` | Everything waiting for you (including unread `@mentions`), in one order, each with its one action and where it happens; `--team` adds open teammate needs you can unblock |
| `maku rooms [--mine] [--needs-me] [--following] [--all] [--project …]` | The rooms you can read, with each task's issue, author (`By`), phase and pull request; `--following` keeps rooms you follow directly or through a followed project |
| `maku projects [--closed]` | The [projects]({{< relref "/docs/use/repositories/projects.md" >}}) you can see |
| `maku project <project>` | One project's consolidated view: progress, members by repository with authors, PRs, needs and cost |
| `maku status <room>` | Where a room stands, what needs you, the agents' notes |
| `maku why <room>` | Why the task stopped, in words, then what to do next |
| `maku changes <room>` | What changed since your last call (the first call: 24 hours) |
| `maku watch <room>` · `watch --project <project>` | Follows one room live, or multiplexes up to 20 open rooms of a project (`[repo#issue @author]` prefixes) for phase changes, PRs, needs and Team comments |
| `maku follow [--project] <target>` · `unfollow [--project] <target>` | Follows or stops following a room or project |
| `maku checkout <room>` | The `agent/<room>` branch in a new worktree beside your checkout, asking before files that run code |

`needs` and `changes` remember where you left off, so after time away `maku needs` shows only what
moved. Most read commands take `--json` and `--format md|text`.

## Act on a task {#act}

| Command | Does |
|---|---|
| `maku comment <room> "<text>"` | Posts a human-only comment to the room's **Team** tab (never shown to agents; `@login` mentions notify teammates in their inbox; open to any repository reader) |
| `maku post <room> --queue "<note>"` | Queues a note for the next run's brief (without `--queue`, a room message) |
| `maku queue ls <room>` · `edit <room> <ref> "<text>"` · `rm <room> <ref>` | Lists, edits or withdraws queued notes before they are delivered |
| `maku answer <task> "<one line>"` | Answers the task's question, recorded on the issue; restarts it if you maintain the repository |
| `maku plan approve\|split <task>` · `plan revise <task> "<comment>"` | Decides a [plan-first]({{< relref "/docs/use/workflow/plans-and-splits.md#plan-first" >}}) task's plan |
| `maku split accept\|decline <task>` | Accepts a proposed split (charged to you), or runs the task whole |
| `maku retry <task> [--deeper]` | Runs an escalated task again; `--deeper` steps it up one workflow |
| `maku cancel <task> [--discard]` | Stops the task; `--discard` also closes its pull request, deletes its branch and closes its issue as not planned |
| `maku approve <room>` | Shows the pull request's head and evidence, approves that exact head with your `gh` login, and follows it until it merges ([Merging]({{< relref "/docs/use/workflow/merging.md#approve-the-exact-head" >}})) |

Only the task's owner or a maintainer of its repository may cancel it, and only a maintainer's
answer, split or plan decision restarts work.

Repository lessons and run skills have their own commands (`maku learning teach|list|show|edit|stop|resume|codify`,
`maku learning skills`, `maku learning skill <name> stop|resume`): see
[lessons]({{< relref "/docs/use/learning/lessons.md" >}}) and
[run skills]({{< relref "/docs/use/learning/skills.md#see-and-stop-run-skills" >}}).

## When your login expires {#login-expires}

`maku` and your coding agent stay connected when your login expires. The next time your agent
calls a Maku tool, your client shows a sign-in prompt of its own:

```text
Sign in to Maku. Your code is ABCD-EFGH: check that the page shows the same one.
```

Open the link, check the code and sign in. The call then runs, and you restart nothing. If you take
longer than 45 seconds, your agent says it is waiting for you: finish in the page, then ask again.
An agent that cannot show such a prompt tells you to run `maku login` in a terminal; ask again
afterwards. On the direct connection, your agent opens the browser sign-in itself. What else your
agent may say when Maku cannot answer is in
[the CLI & MCP reference]({{< relref "/docs/reference/cli.md#when-maku-cannot-answer" >}}).

## Help and completion {#help}

```bash
maku help                 # the everyday commands
maku help <command>       # one command
maku help admin           # the platform team's: stages, routine, repo, policy, install, db, preflight
source <(maku completion bash)   # or zsh, fish
```

Every command and flag: [CLI & MCP reference]({{< relref "/docs/reference/cli.md#commands" >}}).
