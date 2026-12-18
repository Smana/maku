---
title: "Work across repositories"
linkTitle: "Across repositories"
weight: 50
diataxis: how-to
description: "Plan one change that spans two repositories: what a coordination plan holds, how it runs, and what plan mode does."
aliases:
  - /docs/guide/multi-repository/
---

By the end of this page you will know how the factory treats one change across two repositories, and what you can do with a coordination plan.

A task never spans two repositories: each has its own maintainers, branch rules, and merge gate. A change that needs both, such as a new field in a library and the service that reads it, becomes a **coordination**: a family of ordinary tasks, one per repository, held together by a plan.

## What a coordination plan holds {#plan}

| Part | What it is |
|---|---|
| **Parent** | The issue and room that record the change. It never writes code, opens a pull request, or merges |
| **Children** | One ordinary task per repository, exactly two public repositories, each with its own maintainer, branch, gate, and pull request |
| **Dependency** | A file the first child lands, which the second waits for before it starts |
| **Integration check** | A read-only run that checks the two merged changes work together |
| **Ceiling** | Each child's allocation, from its workflow's own budget |

```mermaid
flowchart LR
  subgraph plan["Plan"]
    direction TB
    ask["You describe the change,<br/>naming both repositories"] --> cp["coordination_plan:<br/>a validated plan"]
    cp --> confirm["Maintainers confirm<br/>the parent and<br/>authorize each child"]
  end
  subgraph run["Run"]
    direction TB
    a["Child A:<br/>its own PR and gate"] -->|"lands the file<br/>B depends on"| b["Child B:<br/>its own PR and gate"]
    b --> chk["Integration check,<br/>read-only"]
  end
  plan --> run --> done["Parent done"]
```

## Ask for a plan {#ask}

From your coding agent, describe the change and name both repositories:

```text
Plan a coordination: add a `retryAfter` field to the webhook payload
in owner/library, and make owner/service honour it.
Primary repository: owner/library.
```

Where the operator has turned coordination on (`coordination.mode: plan` or `execute` in the factory config) and you ran `maku setup <client> --advanced`, your agent has a `coordination_plan` tool and calls it. It answers with the plan, its hash, and any diagnostics, such as a maintainer it had to guess. Read it as you would a proposal: the children, what each one changes, the acceptance check of each, and the dependency between them.

A coordination plan files nothing: no issue, no task, no run, no label. Both repositories must be connected to the planner and you must be able to write to the primary.

## Confirm and run {#confirm}

A plan becomes work only when a maintainer of the primary confirms the parent, and each child's maintainer authorizes their part. The parent's room shows these as needs, with **Confirm**, **Authorize**, and **Decide** in its coordination panel ([chapter 6]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md#coordination" >}})).

In *plan mode*, the factory accepts drafts and confirmations but starts no child: it records the family and stops there. *Execute mode* would file the children and run them, but in this release it refuses every filing and admission, so a family can be drafted and confirmed and never started ([Multi-repository coordination]({{< relref "/docs/concepts/multi-repository.md#execution-prerequisites" >}}), [Status]({{< relref "/docs/status.md#in-progress" >}})).

To read every child's branch at the exact commit the parent names:

```bash
maku coordination checkout <parent>
```

There is no automatic rollback across repositories. If a child's merge must be undone, revert it in its own repository, as for any task ([chapter 7]({{< relref "/docs/use/workflow/merging.md#revert" >}})).

**Next:** to follow a feature that spans many issues rather than one change across two repositories, [group it in a project]({{< relref "/docs/use/repositories/projects.md" >}}).
