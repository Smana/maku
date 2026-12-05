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

## See and stop run skills

Open **Learning**, choose the repository, then **Skills**. Each skill on the default branch whose
`SKILL.md` metadata has `maku-roles` is listed with:

| Shown | Meaning |
|---|---|
| Offered | Runs whose role the skill was listed to |
| Loaded | Runs that called `skill_load` for it at least once |
| Last load | The newest of those loads |
| Never loaded | Offered to 20 runs or more, the first offer at least 21 days ago, and no `skill_load` served: look at its description, or remove it |
| Not offered: ... | The rule the skill breaks, such as `SKILL.md is over 32 KiB`, or a secret the broker found in it |

The counts come from the runs the broker still keeps: a room's runs go with the room at its
retention, 90 days unless the room says otherwise. When room retention is shorter than 21 days, no
skill is ever flagged "never loaded".

The tab shows no success rate and no cost per skill: a skill loads on the tasks that need it, so
those numbers compare different work. Open a run from a skill's page to see that run's own result.
Anyone who can read the repository can see the tab. Opening a skill shows its `SKILL.md`, its files,
and its stop history.

To stop a skill, choose **Stop** and give a reason (up to 500 bytes, redacted before it is stored).
Only a person with write access to the repository can stop or resume a skill. From that moment no
run can load it, runs already in progress included: `skill_load` answers "This skill was stopped by a
maintainer. Continue without it." New runs no longer list it, and `skills_pinned` names it with the
code `stopped`.

A run that loaded the skill before the stop keeps the text it loaded and keeps the skill in its skill
list, so its pull request's `Agent-Skills` line still names it. The room's **Skills** section says
that run loaded a skill that was later stopped, and you can cancel the run. The same section has a
**Stop** button for each skill a run in that room was offered.

The skill's files stay in the repository: remove them with a pull request. **Resume** lifts the stop.
Stopping a skill does not admit the 21st marked skill: a stopped skill still takes its role's slot.
A stop never expires and holds for the name: a stopped skill removed from the default branch stays
listed, so you can resume it. Every stop and resume is kept with who made it, when and why, and
cannot be edited.

From the CLI, `maku learning skills` lists the skills and `maku learning skill` shows, stops or
resumes one. `--repo` defaults to the checkout's `origin`:

```bash
maku learning skills --repo owner/name
maku learning skill chart-check --repo owner/name
maku learning skill chart-check stop --reason "Runs the wrong target." --repo owner/name
maku learning skill chart-check resume --repo owner/name
```

`maku learning skills` prints one row per skill, with the never-loaded flag in its own column. Both
commands take `--json`. Stop needs `--reason`.

The Skills tab reads the repository through the factory, with your own token: it needs
`factoryURL` set on the broker. Without it, the tab and the commands say skills need the factory.

A broker in `human.mode: local` has no token of yours to forward, so it reads with its own token
for the factory: the maku chart's `broker.hardening.forgeRead.audience: agent-factory`, mapped to
`system:broker` in the factory's `api.systemPrincipals`. On a cluster whose issuer the factory cannot
reach, such as kind or k3d, set the factory's `api.systemIssuerMode: tokenreview`. The demo's values
set all three. Without them, the tab says what to configure.

## Recommendations and the security scan

The tab opens with recommended places for a skill: see [Skill recommendations](skill-recommendations.md).
A pull request that changes `.agents/skills/` is scanned: see [The skill security scan](skill-security-scan.md).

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
| A maintainer has stopped the skill | | `stopped` |

A skill that breaks a rule is not offered; `skills_pinned` names it with its code.

## Changes to a skill

To have the factory draft a skill as a pull request, see [Request a skill](request-a-skill.md).

A pull request an agent opens that adds, changes, renames or removes anything under
`.agents/skills/` is held for a maintainer, usually with reason `skill_path`. Skills change only by
a maintainer's merge.

## Limits

- A run's checkout leaves `.agents/skills/` out, so a run cannot read its branch's copy as an ordinary
  file; `skill_load` serves the reviewed copy. The exception is a skill request's run, which needs
  the existing skills to write a new one: its checkout keeps the directory.
- Both harnesses' own skill features stay off; skills reach a run only through `skill_load`.
- A run started before a skill merged keeps its pin; the next run sees the change.
- Runs requested through `POST /v1/runs` are not offered skills in this version; only task runs are.
