---
title: "Skills for task runs"
weight: 76
description: "Offer a repository's Agent Skills to implementer, tester and reviewer runs: mark a skill, read what a run was offered and loaded, and the rules a skill must meet."
diataxis: how-to
---

A skill is a directory under `.agents/skills/<name>/` on the repository's default branch, in the
[Agent Skills](https://agentskills.io) layout: a `SKILL.md` with frontmatter, and any files beside it.
Maku offers a skill to a task run only when the skill opts in, and only from the default branch: a
run never loads a skill its own branch added or changed.

## Offer a skill to runs

Add the roles it is for under `metadata` in its `SKILL.md`, as one space-separated string:

```yaml
---
name: db-migration
description: How to add a database migration and check it. Use when a task adds or changes a table.
metadata:
  maku-roles: "implementer tester"
---
```

The roles are `implementer`, `tester` and `reviewer`. A skill without `maku-roles` stays your
developers' own: no run sees it. Merge the change to the default branch; the next run of a listed
role is offered the skill.

## What a run sees

When the factory starts an implementer, tester or reviewer run, it reads the skills on the default
branch's head commit and pins them to the run for its whole life. The pin goes to the broker, which
keeps each offered skill's `SKILL.md` text for that run and purges it with the room. The run's rules
list each offered skill's name and description, at most 20 per role, first by name. When the work
matches a skill, the agent calls the `skill_load` tool, which returns the `SKILL.md` text of the
pinned commit. The skill's other files are under `/workspace/skills/<name>/`, read-only (OpenCode is
allowed that path as an external directory); scripts run as ordinary commands with the run's usual
permissions. A skill grants no tool, permission or network access, and `allowed-tools` is ignored.

A loaded skill ranks below the task, the steering note, the acceptance checks and safety rules, and
above repository lessons.

## Read it in the room

| Message | Says |
|---|---|
| `skills_pinned` | the outcome, the commit, the skills offered, and those marked for the role but not offered, with the rule each broke |
| `skill_loaded` | a skill the run loaded, and the commit |

`skills_pinned`'s outcome is one of:

| Outcome | Means |
|---|---|
| `pinned` | at least one skill is offered to the run |
| `empty` | no skill is offered: none is marked for the role, or each one marked broke a rule |
| `unavailable` | the skills on the default branch could not be read; the run starts without skills |

These two messages carry names, the commit and refusal codes only. The text a `skill_load` returns,
like any file the run reads, appears in the run's tool transcript in its room: redacted, visible to
the room's viewers, and purged with the room.

A pull request a run opens carries `Agent-Skills:` with the skills the run loaded, as
`<name>@<short commit>`. A run that loaded none carries no `Agent-Skills:` line.

## Rules a skill must meet

| Rule | Limit | Code when broken |
|---|---|---|
| `SKILL.md` size | 32 KiB | `skill_md_too_large` |
| Files, `SKILL.md` included | 64 | `too_many_files` |
| One file | 256 KiB | `file_too_large` |
| Whole skill | 1 MiB | `skill_too_large` |
| Every file is UTF-8 text | | `not_text` |
| No control or invisible character (tab and newline allowed) | | `invisible_characters` |
| No symlink or submodule | | `not_a_file` |
| No `.pyc`, `.zip`, `.tar`, `.gz`, `.tgz`, `.docx`, `.pdf`, `.so` or `.exe` file | | `refused_type` |
| Frontmatter parses; `name` equals the directory; `description` is 1 to 512 bytes | | `bad_frontmatter` |
| `maku-roles` names only `implementer`, `tester`, `reviewer` | | `bad_roles` |
| At most 20 offered per role | | `over_limit` |
| No secret in `SKILL.md` | | `secret_found` |

A skill that breaks a rule is not offered; `skills_pinned` names it with its code.

## Changes to a skill

A pull request an agent opens that adds, changes, renames or removes anything under
`.agents/skills/` is held for a maintainer with reason `skill_path`. Skills change only by a
maintainer's merge.

## Limits

- The working tree still holds the branch's own copy of `.agents/skills/`: a run can read it as an
  ordinary file. The rules tell the agent to use `skill_load`, which serves the reviewed copy.
- Both harnesses' own skill features stay off; skills reach a run only through `skill_load`.
- A run started before a skill merged keeps its pin; the next run sees the change.
- Runs requested through `POST /v1/runs` are not offered skills in this version; only task runs are.
