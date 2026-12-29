---
title: Rules & skills
weight: 50
description: "Teach repository rules in AGENTS.md, offer Agent Skills to task runs, draft and recommend skills from history, and review skill security scans."
---

Maku gives teams three ways to guide task runs in a repository. Choose the lightest one that fits:

| Mechanism | Lives in | Loaded when | Best for |
|---|---|---|---|
| **`AGENTS.md`** | Repository root, on the default branch | Always, by every Maku run and by most local coding tools | Repo-wide build commands, invariants, and rules taught via `/factory remember`, **Remember this**, or `maku teach` |
| **Steering notes** | `.github/maku/steering/<class>.md` | Always, for tasks in one class (≤ 2 KiB) | Short class-specific rules ratified in Git |
| **Run skills** | `.agents/skills/<name>/SKILL.md` (+ scripts/references) on default branch | **On demand** via `skill_load` when relevant (≤ 32 KiB + 64 files) | Multi-step procedures, checklists, and helper scripts shared across Claude Code, Codex, OpenCode, and Maku |

{{< cards >}}
  {{< card link="lessons/" title="Teach a rule" subtitle="Propose one-line rules for AGENTS.md with /factory remember, the room page, or maku teach." >}}
  {{< card link="skills/" title="Skills for task runs" subtitle="Mark .agents/skills/ folders for implementer, tester, and reviewer runs, inspect loads, and stop a skill immediately." >}}
  {{< card link="skill-authoring/" title="Author, draft & recommend" subtitle="File skill: generate, skill: import or skill: remove requests and act on the skills Maku suggests." >}}
  {{< card link="skill-security-scan/" title="Skill security scan" subtitle="Understand SkillSpector findings, authoring lint notes, and /factory skill-override on skill pull requests." >}}
{{< /cards >}}
