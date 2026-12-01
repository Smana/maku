---
title: "Repository lessons"
weight: 75
description: "In development: a maintainer teaches Maku a repository rule once, where the correction happens, and later runs are told. Not in a release yet."
diataxis: explanation
aliases:
  - /docs/learning/
---

{{< callout type="warning" >}}
**In development, not installable.** No Maku release contains this feature. The November
learning stack that earlier versions of this page described was never wired end to end and is
being removed ([ADR-0063]({{< relref "/docs/decisions/0063-learning-taught-first.md" >}})).
{{< /callout >}}

A maintainer tells Maku a rule once, where the correction happens, and the next run on that
repository follows it:

```
/factory remember Run `task chart:check` before handoff when a chart changes.
```

| What you will be able to do | Where |
|---|---|
| Teach a lesson | `/factory remember …` on a pull request or issue, **Remember this** on a room steering message, `maku learning teach` |
| See which lessons a run used | The room's lesson list and the pull request's factory footer |
| Stop a lesson | `/factory forget L-<n>`, **Stop** in the room, `maku learning stop` |
| Skip lessons for one task | **Don't use lessons for this task** on the start form, `maku start --without-lessons` |
| Make a lesson permanent | Codify it into the repository's steering note through a pull request |

Lessons rank below the task, the steering note, the acceptance checks and the safety rules. A
lesson a model proposes from observed corrections stays inert until a maintainer accepts it.

## Delivery

| Slice | Delivers |
|---|---|
| 0 | Removal of the previous implementation |
| 1 | Teach, recall into the brief, the room listing, `/learning`, `maku learning` |
| 2 | Edits, "not relevant here" votes, dormancy, codify |
| 3 | Proposals from maintainer corrections |
| 4 | Slack and human MCP |

This page gains install and usage steps, with the exact commands and their output, as each slice
passes its scenario on a real cluster. Design:
[repository lessons, taught first](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-12-01-learning-teach-first-design.md).
