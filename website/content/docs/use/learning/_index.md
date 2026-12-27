---
title: Lessons & skills
weight: 50
description: "Teach repository lessons, offer Agent Skills to task runs, draft and recommend skills from history, and review skill security scans."
---

Maku gives teams four ways to guide task runs in a repository. Choose the lightest one that fits:

| Mechanism | Lives in | Loaded when | Best for |
|---|---|---|---|
| **`AGENTS.md`** | Repository root, on the default branch | Always, by every Maku run and by most local coding tools | Repo-wide build commands, layout, and invariants |
| **Steering notes** | `.github/maku/steering/<class>.md` | Always, for tasks in one class (≤ 2 KiB) | Short class-specific rules ratified in Git |
| **Repository lessons** | Broker Postgres (taught in Web UI, CLI, or `/factory remember`) | Automatically recalled by class/paths (≤ 8 lessons / 2 KiB) | Fast day-to-day corrections you can teach in seconds and later codify |
| **Run skills** | `.agents/skills/<name>/SKILL.md` (+ scripts/references) on default branch | **On demand** via `skill_load` when relevant (≤ 32 KiB + 64 files) | Multi-step procedures, checklists, and helper scripts shared across Claude Code, Codex, OpenCode, and Maku |

{{< cards >}}
  {{< card link="lessons/" title="Repository lessons" subtitle="Teach a rule once with /factory remember, the room page, or maku learning; edit, vote on, stop, and codify lessons." >}}
  {{< card link="skills/" title="Skills for task runs" subtitle="Mark .agents/skills/ folders for implementer, tester, and reviewer runs, inspect loads, and stop a skill immediately." >}}
  {{< card link="skill-authoring/" title="Author, draft & recommend" subtitle="File skill: generate or skill: remove requests, codify lessons into skills, and act on Skills tab recommendations." >}}
  {{< card link="skill-security-scan/" title="Skill security scan" subtitle="Understand SkillSpector findings, authoring lint notes, and /factory skill-override on skill pull requests." >}}
{{< /cards >}}
