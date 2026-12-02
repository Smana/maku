---
title: "Repository lessons"
weight: 75
description: "Teach Maku a repository rule once with /factory remember, Remember this, or maku learning teach; inspect recalled lessons in the brief and room; stop them in one step."
diataxis: how-to
aliases:
  - /docs/learning/
  - /docs/get-started/learning-pilot/
---

A maintainer tells Maku a repository rule once, where the correction happens, and the next implementer or reviewer run on that repository receives it in its brief. Lessons rank below the task, the repository steering note, acceptance checks, and safety rules.

See [Learning reference]({{< relref "/docs/reference/learning.md" >}}) for the grammar, HTTP routes, CLI flags, and metrics.

## Enable repository lessons

Set `learning.enabled: true` in `charts/maku` (or `maku.learning.enabled: true` in the umbrella chart `charts/agent-factory`), then upgrade the release so `room-broker` loads the updated config:

```yaml
learning:
  enabled: true
```

No new database role, Secret, or workload is required. When `learning.enabled` is `false` (the default), `/learning` stays reachable and explains how to turn the feature on, recall returns `disabled`, and `/factory remember` replies `Learning is off for this Maku install.`

## Teach a lesson

Teaching creates an `active` lesson (`L-<n>`, numbered per repository) immediately — no model call or waiting period. Text must be 1 to 500 UTF-8 bytes in one plain paragraph (newlines collapse to spaces; headings, HTML comments, code fences, and detected secrets are refused).

### On a pull request or issue

Comment on the task's issue or pull request conversation (not inline review threads), while the task is running or up to 14 days after it reaches a terminal phase:

```text
/factory remember Run `task chart:check` before handoff when a chart changes.
```

The factory replies in the same thread:

```text
Learned **L-12** for `docs` tasks: "Run `task chart:check` before handoff when a chart changes.". Used from the next run. Undo: `/factory forget L-12`.
```

When the task has no class, the reply says `for all tasks`. Requires repository `write` access.

### In a room

Open a room and click **Remember this** on a human steering message (shown to viewers with repository `write` access). Edit the rule text or scope class if needed, then confirm. The lesson records `/r/<room>#<seq>` as its source and inherits the room's `dataClass` (`public` or `internal`).

### From the CLI or `/learning`

Open `/learning` in the [web UI]({{< relref "/docs/use/web-ui.md" >}}) and submit the **Teach a lesson** form, or run `maku learning teach` (inside a git checkout, `--repo` defaults to `origin`):

```bash
maku learning teach "Run task chart:check before handoff when a chart changes." --class docs --paths 'charts/**'
```

## Check what was recalled

- **Run brief:** Each implementer and reviewer run receives up to 8 active lessons (2 KiB total text; class-specific lessons before general ones, newest first) in a fenced `LESSONS-<nonce>` block immediately after the steering note:

  ```text
  LESSONS-<nonce>
  Repository lessons, taught by this repository's maintainers. Follow them unless the task, the
  steering note, the acceptance checks or a safety rule says otherwise.

  - L-12: Run `task chart:check` before handoff when a chart changes.
  - L-15 (when touching `charts/**`): Bump the chart version in the same commit.
  LESSONS-<nonce>
  ```

- **Room summary:** Open **N lessons** on the room page to see every recalled lesson, its scope, who taught it, and its source link. When recall was skipped or timed out, the room shows `Lessons skipped for this task` or `Lessons unavailable when this run started`. Anyone who can read the room can click **Not relevant here** to record a vote; maintainers with write access also see **Stop**.
- **Web UI and CLI:** Open `/learning` to browse and filter lessons by state, or list and inspect them from the terminal:

  ```bash
  maku learning list --state active
  maku learning show L-12
  ```

  `maku learning list` prints columns `ID`, `STATE`, `CLASS`, `USED`, `LAST USED`, and `TEXT`, or `No lessons in <owner/name>. Teach one: maku learning teach "…"` when empty.

## Skip lessons for one task

Check **Don't use lessons for this task** on the **New task** form (shown only when the repository has active lessons), or pass `--without-lessons` to `maku start`:

```bash
maku start --without-lessons "Rebuild the release index"
```

## Stop or resume a lesson

Stopping a lesson prevents future runs from recalling it; a run already in progress keeps the brief it started with.

- **On a pull request or issue:** comment `/factory forget L-12`. The factory replies:

  ```text
  Stopped **L-12**: "Run `task chart:check` before handoff when a chart changes.". It will no longer be used in runs.
  ```
- **In a room:** click **Stop** beside the lesson in **N lessons**.
- **From the CLI or `/learning`:**

  ```bash
  maku learning stop L-12
  maku learning resume L-12
  ```

## Leftovers from a `main` install

If you provisioned the withdrawn November learning stack on a cluster or PostgreSQL server from `main`, upgrading the chart removes the `maku-learning` workloads and leaves the database objects and Secrets untouched. Remove them manually after the upgrade:

1. Run these statements as the PostgreSQL superuser against the `rooms` database:

   ```sql
   DROP SCHEMA IF EXISTS learning CASCADE;
   DROP ROLE IF EXISTS learning_api, learning_reflect, learning_evaluate, learning_promote, learning_retention, learning_owner;
   ```

2. Delete the six database DSN Secrets from the release namespace: `learning-owner-dsn`, `learning-api-dsn`, `learning-reflect-dsn`, `learning-evaluate-dsn`, `learning-promote-dsn`, and `learning-retention-dsn`.
