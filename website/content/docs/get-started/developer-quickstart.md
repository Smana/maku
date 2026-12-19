---
title: Developer quickstart
weight: 15
diataxis: how-to
description: "From nothing to a merged pull request on a team that already runs Maku: connect your coding agent in one command, hand off a small fix, follow it, merge it."
aliases:
  - /docs/guide/developer-quickstart/
---

Your team already runs Maku. You have a repository, a small fix in mind, and no time to learn a platform. This page takes you from nothing to a merged pull request. It uses eight words, defined where they first appear.

![Developer Quickstart. 1 · Access, rooms URL, sign in,; 2 · maku setup, your coding agent,; 3 · Repository ready, three small files,; 4 · Hand off, agent, web or label,; 5 · Follow, room, inbox,; 6 · Review,; 7 · Merged,; 4 · Hand off, agent, web or label, to 5 · Follow, room, inbox,: issue + room; 5 · Follow, room, inbox, to 6 · Review,: pull request; 6 · Review, to 7 · Merged,: approve](/images/diagrams/docs-get-started-developer-quickstart-developer-quickstart.svg)

## 1. Get access {#access}

Ask your platform team for the address of Maku's room list (it looks like `https://rooms.example.com`). Open it once and sign in with your company login. If your repository is not in the **New task** picker, the picker says who to ask to connect it.

## 2. Connect your coding agent {#connect}

Download `maku` for your machine from the [latest release](https://github.com/Smana/maku/releases/latest) (`maku-linux-amd64`, `maku-darwin-arm64`, ...), put it on your `PATH`, then run one command:

```bash
maku setup claude      # or codex, opencode (also gemini, cursor, copilot)
```

`maku setup` asks for the rooms URL the first time, signs you in, registers a `maku` MCP server in your coding agent, installs the `maku-handoff` skill and the `/maku` command where the client has one, and ends with `maku doctor`. Run it again at any time: it skips what is already done, and `--print` shows what it would change without writing anything.

| Client | What setup registers | Worth knowing |
|---|---|---|
| Claude Code | The **direct connection**: Claude Code talks to the broker's `/mcp` itself, signs you in with OAuth in your browser, and loads `maku-handoff` from the broker, so no local copy goes stale | Needs your platform team to turn the direct connection on; otherwise setup falls back to the relay and says so. `--relay` forces the relay |
| Codex | `maku mcp`, the local relay, with a 900 s tool timeout so forms have time to answer | Keeps `XDG_CONFIG_HOME` when you set it. Ask with plain language or `$maku-handoff` |
| OpenCode | `maku mcp` in your global OpenCode config | Offers to restart OpenCode's background service so it sees the new server (`--restart-service` does it without asking) |

`--advanced` registers the relay with the extra tools that work on your disk (`room_checkout`, `room_fork`, `coordination_*`). `--project` writes the entry into the repository instead of your user config, for a team to share.

**Signing in later.** When your login expires, you do not have to leave the agent: the next Maku tool call opens a sign-in link through your client's URL prompt, waits for you to finish, and carries on. On the direct connection, Claude Code runs its own OAuth sign-in.

**Checking it.** `maku doctor` prints one line per check:

| Line | Passes when |
|---|---|
| `dns`, `tls` | The rooms URL resolves and serves a valid certificate |
| `issuer`, `login` | Your sign-in provider answers and your token is valid |
| `github` | Your GitHub account is linked, so Maku knows which repositories you can read |
| `skill` | The `maku-handoff` skill is installed and current |
| `server` | Your coding agent's config has a `maku` server entry |
| `gh` | The GitHub CLI is signed in (handoffs file issues through it) |
| `legacy` | No skill or command from before the rename is left behind (setup removes them) |

Each failing line names the command that fixes it. `maku doctor --client codex` checks one client's entry.

## 3. Make your repository ready {#ready}

Add three small files so the agents can build and test their work before they push: [Make a repository ready]({{< relref "/docs/use/repositories/make-a-repository-ready.md" >}}). Your platform team may already have done it.

## 4. Hand off a task {#hand-off}

A **task** is one piece of work: a fix, written as an issue. Hand one off wherever you are:

{{< tabs >}}
{{< tab name="Coding agent" icon="terminal" >}}

```text
/maku handoff fix the dead link in the install guide
```

In clients without `/maku`, ask in plain words: "hand this to Maku". The agent drafts the issue and opens a form to file and start it.

{{< /tab >}}
{{< tab name="Web UI" icon="desktop-computer" >}}

Open the room list, press **New task**, pick the repository, and write what is wrong and what it should be. Name the file when you know it.

{{< /tab >}}
{{< tab name="GitHub" icon="code" >}}

A maintainer adds the `factory/ready` label to an existing issue.

{{< /tab >}}
{{< /tabs >}}

Maku drafts the issue for you. It has an **acceptance check**: the one test that says the fix is done. Read it, change it if it is wrong, then file the task.

A **maintainer** is someone your repository lets approve and merge. Where your team allows it, developers with write access may start tasks too, charged to their own daily budget; otherwise ask a maintainer to start it.

## 5. Follow it {#follow}

Each task gets a **room**: a page with every step the agents take. The link is on the issue, and `/maku task` or `maku status <room>` show it in the terminal.

The task runs a **workflow**, the steps it goes through, such as an implementer then a reviewer. It also has a **budget**, the most it may spend in dollars. The room shows both before the first run starts.

You do not have to watch. Maku comments on the issue when something needs you, and `/maku inbox` (or `maku needs`) lists everything waiting for you. If a task stops, `maku why <room>` says why and what to do next.

## 6. Read the pull request {#review}

An agent opens a pull request. Then a **reviewer**, a second agent (optionally on another model), reads it and gives a verdict before you do. The pull request carries one Evidence comment per head: the reviewer's verdict, the checks, and any screenshots.

Read the change. To ask for changes, submit your review as **Request changes**: the agent revises on the same branch. To check the branch out locally, run `maku checkout <room>`.

## 7. Merge {#merge}

Approve the pull request, or run `maku approve <room>`, and Maku merges it. A **merge policy** decides which kinds of change may merge without your approval. Until your team turns one on, every change waits for you.

**Next:** the [user guide]({{< relref "/docs/use/workflow/_index.md" >}}) covers steering a run, Slack, and what to do when a task needs you; [CLI & MCP]({{< relref "/docs/use/interfaces/cli.md" >}}) lists every tool your coding agent gets.
