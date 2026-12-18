---
title: Core workflow
linkTitle: Core workflow
weight: 10
diataxis: how-to
description: "Hand work to Maku from Slack, your coding agent, the web UI or a GitHub issue, follow it, answer what it needs, and merge its pull request."
aliases:
  - /docs/guide/
---

Hand Maku a small, well-defined fix, and an AI agent turns it into a reviewed pull request while you
keep working. This handbook walks through that lifecycle from four entry points: a Slack thread,
your coding agent, the web UI's **New task**, or a GitHub issue with a label.

**In a hurry?** Read the [developer quickstart]({{< relref "/docs/get-started/developer-quickstart.md" >}}),
do the one-time [set-up]({{< relref "/docs/use/workflow/before-your-first-task.md" >}}), then follow
[Get started in five minutes]({{< relref "/docs/use/workflow/your-first-task.md" >}}) on the path you prefer.

## A task's life {#lifecycle}

```mermaid
flowchart LR
  ask["You ask<br/>Slack · coding agent<br/>New task · issue label"] --> issue["Issue labelled<br/>factory/ready"]
  issue --> triage["Triage<br/>workflow, budget"]
  triage --> impl["Implementer<br/>branch, checks, PR"]
  impl --> rev["Reviewer<br/>verdict"]
  rev -->|"changes"| impl
  rev --> gate{"Merge gate<br/>CI, policy"}
  gate -->|"a live policy holds"| merged["Merged"]
  gate -->|"otherwise"| you["You review<br/>and approve"]
  you -->|"approve"| merged
  you -->|"request changes"| impl
  merged --> watch["Watched<br/>revert if red"]
```

At any point the task can stop and ask for you: a question, a plan to approve, an approval, a failed
check. Its room shows every step live.

## Chapters {#contents}

| Chapter | You will be able to |
|---|---|
| 1. [Meet the factory]({{< relref "/docs/use/workflow/meet-the-factory.md" >}}) | Say what Maku does, and the four rules it keeps |
| 2. [Before your first task]({{< relref "/docs/use/workflow/before-your-first-task.md" >}}) | Get the prerequisites you need, from the right person |
| 3. [Get started in five minutes]({{< relref "/docs/use/workflow/your-first-task.md" >}}) | Take one task from request to merged pull request |
| 4. [Write a good task]({{< relref "/docs/use/workflow/writing-a-good-task.md" >}}) | Write a request the agents can finish, and know what may merge on its own |
| 5. [Follow and steer a task]({{< relref "/docs/use/workflow/following-and-steering.md" >}}) | Find your tasks, leave a note, steer a run, and stay inside the budget |
| 6. [When the factory needs you]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md" >}}) | Answer each kind of need, and know where each is answered |
| 7. [Merging]({{< relref "/docs/use/workflow/merging.md" >}}) | Know why a pull request comes to you, and approve the right commit |
| 8. [When things go wrong]({{< relref "/docs/use/workflow/when-things-go-wrong.md" >}}) | Fix a set-up problem, unstick a task, stop everything, and undo a merge |

Beyond the basics: [Plans, splits and deeper runs]({{< relref "/docs/use/workflow/plans-and-splits.md" >}})
for work bigger than one pull request, and [Work across repositories]({{< relref "/docs/use/repositories/multi-repository.md" >}}).

Keep the [cheat sheet]({{< relref "/docs/use/cheat-sheet.md" >}}) at hand: every label, comment,
Slack phrase, tool and command on one page. Then the feature guides:
[Interfaces]({{< relref "/docs/use/interfaces/_index.md" >}}),
[Repositories]({{< relref "/docs/use/repositories/_index.md" >}}),
[Policies & upkeep]({{< relref "/docs/use/automation/_index.md" >}}) and
[Lessons & skills]({{< relref "/docs/use/learning/_index.md" >}}).
