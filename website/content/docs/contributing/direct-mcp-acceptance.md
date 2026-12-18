---
title: "Direct MCP acceptance"
weight: 40
description: "With no maku binary on PATH, Claude Code and then OpenCode each add the broker as an MCP server, sign in, hand off a small task, answer one planner question and follow the task to its result, on a local k3d factory."
diataxis: how-to
---

This runbook proves the direct MCP connection end to end on a local k3d factory: **with no `maku`
binary on PATH**, Claude Code and then OpenCode each add the broker as an MCP server, sign in, hand
off a small task, answer one planner question, and follow the task to its result. Claude Code must
take the task and form paths; OpenCode the bounded-wait path. It is run by hand, once per release
that changes `/mcp`, and its filled results table is committed.

```mermaid
flowchart LR
  A["Add the server<br/>URL + client ID"] --> S["Sign in<br/>browser, PKCE"]
  S --> H["handoff<br/>one planner question"]
  H --> Q["Answer the question<br/>form, or text"]
  Q --> ST["start<br/>the developer confirms"]
  ST --> W["wait<br/>task, or bounded"]
  W --> R["Result<br/>pull request and verdict"]
```

## Before you start

| Need | Detail |
|---|---|
| A k3d factory with sign-in | The local install whose broker runs in `oidc` mode with an identity provider, the `maku-mcp` public client, and the route that sends `/mcp` straight to the broker. `task demo` is not enough: its broker runs in `local` mode, with no identity provider and no token |
| The direct connection on | `human.mcp.enabled: true` and `human.mcp.direct.enabled: true` in the broker's values |
| A repository the factory serves | A public repository you own, with a planner (`human.intake.plan.enabled`) that asks at least one question for the task below |
| Claude Code and OpenCode | Their current releases, signed in to a model. Note both versions in the results |
| No `maku` | See the first check |

## Stand up and check the broker

1. Stand up the factory: `task chart:identity:k3d` (with `human.mcp.direct.enabled: true`, the `maku-mcp` public client, and a served repository with planner enabled). Export its rooms URL: `export ROOMS=https://rooms.<domain>`.
2. Open a shell without `maku`. This must print nothing:

   ```bash
   command -v maku
   ```

   If it prints a path, remove that directory from this shell's `PATH` (`PATH=$(printf %s "$PATH" | tr ':' '\n' | grep -vx "$(dirname "$(command -v maku)")" | paste -sd:)`) and check again. Do not change `HOME`.
3. The broker publishes where to sign in, with no token:

   ```bash
   curl -fsS "$ROOMS/.well-known/oauth-protected-resource" | jq '{resource, authorization_servers}'
   ```

   Expected: the broker's resource identifier and one authorization server, the identity provider.
4. An anonymous call is challenged, not redirected:

   ```bash
   curl -s -o /dev/null -D - -X POST "$ROOMS/mcp" -H 'Content-Type: application/json' \
     -d '{"jsonrpc":"2.0","id":1,"method":"ping"}' | grep -iE '^HTTP|^www-authenticate'
   ```

   Expected: `401` and `WWW-Authenticate: Bearer resource_metadata="…"`. A `302` to the identity provider means `/mcp` still passes oauth2-proxy.
5. Note the client ID from the room list's setup view: `export MCP_CLIENT_ID=<its value>`.
6. In a second terminal, forward the broker's metrics: `kubectl -n <namespace> port-forward deploy/maku-broker 9090:9090`. The checks below read `curl -s localhost:9090/metrics`.

## The task

Use the same small task for both clients, in a clone of the served repository:

> Fix the dead link to the contributing guide in README.md.

It is small enough to end in one run, and vague enough that the planner asks one question (which
link, or what the acceptance check is).

## Claude Code: the task and form paths

1. Add the server (the command the room list's setup view shows):

   ```bash
   claude mcp add --transport http --scope user --client-id "$MCP_CLIENT_ID" --callback-port 8976 maku "$ROOMS/mcp"
   ```

2. Start `claude` in the clone (skills over MCP are enabled by default on Pro, Max and Ultra plans in Claude Code v2.1.331+; Team and Enterprise plans require org admin activation). Run `claude mcp login maku` (or `/mcp`, pick `maku`), and sign in in the browser it opens.
3. Ask: `Hand this to Maku: fix the dead link to the contributing guide in README.md`.
4. The planner's question appears **as a form**. Answer it in the form.
5. `start` asks for your confirmation **in a form**. Confirm.
6. Claude Code follows the task with `wait` **in a background task**. Let it run until it reports the pull request, then the end.
7. Ask: `What is Maku doing on that task?` It answers from `task`, with the pull request and the merge gate's verdict.

## OpenCode: the bounded-wait path

1. Add the server to `opencode.json` in the clone (OpenCode's `mcp add` registers local servers; a remote one is a config entry):

   ```json
   {"mcp": {"servers": {"maku": {"type": "remote", "url": "<ROOMS>/mcp", "oauth": {"client_id": "<MCP_CLIENT_ID>", "callback_port": 8976, "redirect_uri": "http://127.0.0.1:8976/callback"}, "codemode": false}}}}
   ```

2. Run `opencode mcp auth maku` (or start `opencode` and accept its sign-in prompt), and sign in in the browser.
3. Ask: `Hand this to Maku: fix the dead link to the contributing guide in README.md`.
4. The planner's question arrives as text, or as a form OpenCode may not render. If nothing is shown within a minute, the next call returns the question as text: answer it in the chat.
5. Confirm `start` the way it asks (a form if rendered, else the text it returns).
6. OpenCode calls `wait`, which returns **within 50 seconds** with the state and a next step that says to call `wait` again. Let it loop until it reports the pull request, then the end.
7. Ask: `What is Maku doing on that task?`

## What to check, and where

| # | Check | How |
|---|---|---|
| 1 | No `maku` ran | `command -v maku` prints nothing in the agent's shell; `pgrep -x maku` prints nothing during the run |
| 2 | The client and the generation | `curl -s localhost:9090/metrics \| grep 'maku_mcp_calls_total{' \| grep 'server="human"'`: series with `client="claude-code"`, then `client="opencode"`, each with `generation="modern"` (2026-07-28) or `"legacy"` |
| 3 | Signed in as the direct client | The room's first event of the task names your user; `maku_rooms_rejected_actions_total{reason="mcp_needs_maku"}` did not move |
| 4 | The tools came from the broker | `maku_mcp_calls_total{tool="start",outcome="ok"}`, `{tool="wait",…}`, `{tool="answer",…}` each moved, per client |
| 5 | The skill came from the broker (Claude Code) | Claude Code lists `maku-handoff` from the `maku` server; no `~/.claude/skills/maku-handoff` exists |
| 6 | The question: form or text | `maku_mcp_questions_total{mode="form",outcome="answered"}` moved for Claude Code; `{mode="text",…}` (or `{mode="form",outcome="abandoned"}` then text) for OpenCode. The room shows the answer's source: `form` for Claude Code, `relayed` for OpenCode |
| 7 | The wait: task or bounded | `maku_mcp_waits_total{mode="task"}` moved for Claude Code; `{mode="bounded"}` for OpenCode, with no `wait` call longer than 50 s in `maku_mcp_call_duration_seconds` |
| 8 | No approval over MCP | Any approval in the run appeared as a link to the room page; `maku_rooms_rejected_actions_total{reason="mcp_no_approval"}` is 0 unless you tried one on purpose |
| 9 | The result | The task ended; its pull request exists; `task` shows the merge gate's verdict |

## Results

Copy this table into the acceptance ledger under `docs/superpowers/plans/` (named for the day of
the run), fill it, and commit it. Write `pass`, or what happened instead, and paste the metric line
or the room URL that shows it.

| Step | Expected | Claude Code | OpenCode |
|---|---|---|---|
| Client version | noted | | |
| Broker version, chart values | noted | | |
| `command -v maku` prints nothing | yes | | |
| Server added with the URL and the client ID | listed as `maku` | | |
| Signed in through the browser | tools listed | | |
| Protocol generation used (`generation` label) | Claude Code: `modern` (2026-07-28); OpenCode: noted | | |
| `maku-handoff` loaded from the broker | Claude Code: yes. OpenCode: not expected | | n/a |
| `handoff` returned one planner question | yes | | |
| The question arrived as | Claude Code: a form. OpenCode: text | | |
| Answer recorded with source | Claude Code: `form`. OpenCode: `relayed` | | |
| `start` confirmed by the developer | issue filed, task started | | |
| `wait` ran as | Claude Code: a task. OpenCode: bounded, each call under 50 s | | |
| Followed to the pull request | yes | | |
| Followed to the end | task ended, verdict shown | | |
| No approval taken over MCP | link only | | |
| Deviations and fixes | none | | |

A row that is not `pass` blocks the release note that calls the direct connection proven; file what
happened as an issue and link it in the row.

## Clean up

Remove the server from each client (`claude mcp remove --scope user maku`; delete the `maku` entry
from `opencode.json`), then tear the factory down with the command that stood it up.
