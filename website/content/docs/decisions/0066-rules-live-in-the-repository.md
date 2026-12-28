---
title: Taught rules live in the repository's AGENTS.md
linkTitle: 0066 · Rules live in the repository
weight: 660
description: Accepted. Supersedes ADR-0063. Teaching a rule opens or extends one pull request on AGENTS.md (or CLAUDE.md when absent) instead of writing to a lesson database. Skills move to a tab on the repository page, and the lesson store and recall are removed.
lastVerified: 2026-12-27
---

**Status**: Accepted\
**Date**: 2026-12-27\
**Deciders**: Smana (Platform Owner)\
**Supersedes**: [ADR-0063]({{< relref "/docs/decisions/0063-learning-taught-first.md" >}})\
**Related**: [Rules live in the repository](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-12-27-rules-live-in-the-repository-design.md), [teach a rule]({{< relref "/docs/use/learning/lessons.md" >}})

---

## Context

Under [ADR-0063]({{< relref "/docs/decisions/0063-learning-taught-first.md" >}}), repository lessons lived in the broker's PostgreSQL database, were recalled into implementer and reviewer briefs at run start, carried their own **Learning** page, and required votes, dormancy, and a codify watcher to reach Git.

Three problems followed:

- A rule in Maku's database is invisible to the local coding tools (Claude Code, Cursor, Codex) the same team uses on a laptop, and invisible to anyone reading the repository.
- Lessons applied immediately with no pull request review, forcing custom edit, vote, suspension, and codify machinery to rebuild what Git and code review already provide.
- Maintaining the lesson store, recall pipeline, and separate Learning UI cost roughly 7,600 lines of code and tests.

Meanwhile, every Maku run already follows the merged `AGENTS.md` (or `CLAUDE.md` when absent) up to 32 KiB on the default branch.

---

## Decision Drivers

- One source of truth for repository rules, readable by Maku runs and local developer tools alike
- Every rule change goes through normal pull request review and `git` history before binding runs
- Teaching remains one lightweight gesture from GitHub, a room, or the CLI
- Rules do not grow unbounded in `AGENTS.md`

---

## Decision

Teaching stays one gesture across GitHub (`/factory remember`), a room (**Remember this**), and the CLI (`maku teach`, with `maku learning teach` kept as an alias), and opens or extends one pull request instead of writing to a database:

1. **What a rule is.** One line of plain text, 1 to 500 UTF-8 bytes, with no heading, HTML comment, code fence, or detected secret (refusing if the secret scanner is unavailable). Class and path filters go: a rule states its scope in plain words.
2. **Where it is written.** Under `## Rules taught in Maku` in `AGENTS.md` when it is a regular file, else `CLAUDE.md` when it is a regular file, else a new `AGENTS.md`. If both files are symlinks, the request is refused naming the linked file(s). If both `AGENTS.md` and `CLAUDE.md` exist without `@AGENTS.md`, the pull request notes this without modifying `CLAUDE.md`.
3. **Size bounds.** The `## Rules taught in Maku` section holds at most 2 KiB; when a new rule would exceed it, the same commit removes the oldest rules first and lists them in the pull request description. A rule that would push the guidance file past 32 KiB (what runs read) is refused.
4. **One pull request per repository.** Proposals write to branch `maku/rules`, adding commits and lines to the open pull request's description rather than opening competing PRs. Per-repository locking inside each factory replica and single retries on `409` content conflicts and `422` branch races keep concurrent requests safe across replicas. The factory never merges `maku/rules`.
5. **Who may teach.** Anyone with GitHub `write` access to the repository on all three gestures (or the broker's factory token under `human.mode: local` when listed in `api.systemRepositories`).
6. **Skills and removals.** Skills move to a **Skills** tab on `/policies/<owner>/<name>` under the renamed **Repositories** navigation item. The lesson store, recall, codify, `spec.learning`, `maku_learning_*` metrics, and `learning.enabled` are removed (database tables are kept unread for one minor release before dropping). Rules for a single task class remain in `.github/maku/steering/<class>.md`.

---

## Consequences

**Positive**:
- Rules taught in Maku immediately benefit local coding agents once merged, with full `git blame` and PR review.
- Eliminates a parallel knowledge store, recall path, codify watcher, and dedicated Learning nav section.

**Negative**:
- A taught rule takes effect only after a person merges the `maku/rules` pull request, rather than on the next run.
- The `## Rules taught in Maku` section is capped at 2 KiB (oldest rules evicted first when full).
- Repositories enforcing Maku's `agent-branches` and `agent-merge` rulesets must permit `refs/heads/maku/rules` before teaching works.
