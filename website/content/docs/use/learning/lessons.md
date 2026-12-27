---
title: "Teach a rule"
weight: 10
description: "Propose a one-line rule for AGENTS.md from a GitHub comment, a room, or maku teach."
diataxis: how-to
aliases:
  - /docs/learning/
  - /docs/get-started/learning-pilot/
---

Tell Maku a repository rule once, where the correction happens, and it opens a pull request adding that rule to `AGENTS.md` on the default branch. Once a person merges that pull request, every Maku run — and every local coding tool that reads `AGENTS.md` — follows it.

Rules taught this way apply across the repository. For rules scoped to a single task class, edit that class's [steering note]({{< relref "/docs/reference/config.md#steering" >}}). For multi-step procedures, author a [run skill]({{< relref "/docs/use/learning/skills.md" >}}).

## Three ways to teach

Each gesture forwards to the factory, validates the text and your repository write access, and adds the rule to a single open pull request.

### From the CLI (`maku teach`)

Run `maku teach` inside a checkout of the repository (`--repo` defaults to `origin`):

```bash
maku teach "Run task chart:check before handoff when a chart changes."
# Proposed in #57: "Run task chart:check before handoff when a chart changes.". Runs follow it once that pull request is merged.
# https://github.com/owner/name/pull/57
```

`maku learning teach` works as a compatibility alias. Pass `--json` to print the broker's JSON response (`status`, `file`, `text`, `number`, `url`, `removed`, `message`).

### In a room (**Remember this**)

Open a room and click **Remember this** on any human steering message (visible to viewers with repository write access). Edit the rule text if needed, review the `500`-byte counter and the notice naming the repository whose pull request will be opened (a room can be private while its repository is public), and click **Propose the rule**.

The answer appears inline with a link to the pull request, and the pull request records `/r/<room>#<seq>` as where it was taught without quoting the room's conversation.

### On GitHub (`/factory remember`)

Comment on the task's issue or pull request conversation while the task is running, or up to 14 days after it reaches a terminal phase (`Stopped` tasks excluded):

```text
/factory remember Run `task chart:check` before handoff when a chart changes.
```

Multi-line continuations collapse to a single paragraph up to the first blank line or code fence. The factory replies in the same thread:

```text
Proposed in #57: "Run `task chart:check` before handoff when a chart changes.". Runs follow it once that pull request is merged.
```

To remove a rule, edit `AGENTS.md` (or `CLAUDE.md`) on the default branch directly. Commenting `/factory forget` replies with a link to the file as a reminder.

## The pull request and target file

Every rule for a repository goes to one branch, **`maku/rules`**, under the heading **`## Rules taught in Maku`**:

```markdown
## Rules taught in Maku

- Run `task chart:check` before handoff when a chart changes. (#42)
```

Issue and pull request comments append `(#<n>)`; rules taught from `maku teach` have no number suffix.

- **One pull request at a time:** If no `maku/rules` pull request is open, the factory deletes any stale `maku/rules` branch, branches from the default branch, and opens one pull request (`docs: rules taught in Maku`). While it stays open, each new rule adds a commit and appends to its description.
- **Never auto-merged:** Maku never merges the `maku/rules` pull request (`AGENTS.md` is a protected path), so rules take effect only when a person merges it.
- **Already present:** If the rule text is already on the default branch or in the open pull request, nothing is written (`Already in AGENTS.md.` or `Already proposed in #57.`).
- **Target file selection:** The factory writes to `AGENTS.md` when it exists as a regular file, else to a regular `CLAUDE.md` (because runs read `CLAUDE.md` only when no `AGENTS.md` exists), else creates `AGENTS.md`. If both exist and `CLAUDE.md` does not import `@AGENTS.md`, the pull request description notes how to add `@AGENTS.md` without editing `CLAUDE.md`. If the guidance file is a symlink, the request is refused (`guidance_linked`).

## Size and content limits

- **Rule text:** 1 to **500 UTF-8 bytes** in one plain paragraph. Headings (`#`), HTML comments (`<!--`), code fences, withheld markup, and detected secrets are refused.
- **Section cap (2 KiB):** `## Rules taught in Maku` holds at most **2 KiB** (2,048 bytes). When a new rule exceeds 2 KiB, the same commit evicts the oldest rules in the section until it fits, and the pull request description lists each removed rule.
- **File cap (32 KiB):** Runs read only the first **32 KiB** (32,768 bytes) of `AGENTS.md` / `CLAUDE.md`. A rule that would push the file past 32 KiB is refused (`file_too_large`) with the resulting size so you can trim the file first.

## Write access and local mode

Anyone with GitHub **`write`** access to the repository can propose rules on all three gestures — no separate maintainer list entry is needed because proposals always open a pull request for review.

Under **`human.mode: local`** (the single local operator with no OIDC token or GitHub link), **Remember this** and `maku teach` propose rules using the broker's factory token when configured (`localSkills.tokenFile` on the broker, `api.systemIssuerMode` / `api.systemPrincipals` mapping the broker to `system:broker`, and `api.systemRepositories.system:broker` listing the allowed repositories on the factory). When unconfigured, **Remember this** stays hidden and `POST /api/rules` returns setup guidance (`503`).

## Ruleset setup (`agent-branches` and `agent-merge`)

Repositories enforcing Maku's `agent-branches` (`~ALL` excluding `agent/**`, `main`, `revert-*`, `maku/codify-*`, `factory/promote-*`) and `agent-merge` rulesets reject `refs/heads/maku/rules` with HTTP `422` until permitted. Update the rulesets in safe order:

1. Add `refs/heads/maku/rules` to `agent-merge`'s `ref_name.include`.
2. Add `refs/heads/maku/rules` to `agent-branches`'s `ref_name.exclude`.
3. Mirror both changes in the repository's `.github/rulesets/`.
