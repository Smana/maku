---
title: Core workflow
linkTitle: Core workflow
weight: 10
diataxis: how-to
description: "Hand work to Maku from Slack, your coding agent, or a GitHub issue, follow it, answer what it needs, and merge its pull request."
aliases:
  - /docs/guide/
---

Hand Maku a small, well-defined fix, and an AI agent turns it into a reviewed pull request while you keep working. This handbook walks through the core lifecycle from three entry points: a Slack thread, your coding agent, or a GitHub issue with a label.

**In a hurry?** Read the [developer quickstart]({{< relref "/docs/get-started/developer-quickstart.md" >}}) for an eight-word overview, do the one-time [set-up]({{< relref "/docs/use/workflow/before-your-first-task.md" >}}), then follow [Get started in five minutes]({{< relref "/docs/use/workflow/your-first-task.md" >}}) on the path you prefer.

```mermaid
flowchart TB
  subgraph ask["1 · You ask"]
    direction LR
    S["Slack:<br/>@factory + your words"] ~~~ C["Coding agent:<br/>/maku handoff"] ~~~ G["GitHub:<br/>issue + factory/ready"]
  end
  subgraph work["2 · The agents work"]
    direction LR
    I["implementer<br/>opens a PR"] --> R["reviewer<br/>gives a verdict"]
  end
  subgraph you["3 · You decide"]
    direction LR
    N["answer what<br/>it needs"] --> M["approve the PR:<br/>it merges"]
  end
  ask --> work --> you
```

## Chapters {#contents}

| Chapter | You will be able to |
|---|---|
| 1. [Meet the factory]({{< relref "/docs/use/workflow/meet-the-factory.md" >}}) | Say what Maku does, and the four rules it keeps |
| 2. [Before your first task]({{< relref "/docs/use/workflow/before-your-first-task.md" >}}) | Get the prerequisites you need, from the right person |
| 3. [Get started in five minutes]({{< relref "/docs/use/workflow/your-first-task.md" >}}) | Take one task from request to merged pull request, from Slack, your coding agent, or GitHub |
| 4. [Write a good task]({{< relref "/docs/use/workflow/writing-a-good-task.md" >}}) | Write a request the agents can finish, and know what may merge on its own |
| 5. [Follow and steer a task]({{< relref "/docs/use/workflow/following-and-steering.md" >}}) | Read a room page, leave a note, steer a run, and stay inside the budget |
| 6. [When the factory needs you]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md" >}}) | Answer each kind of need, and know where each is answered |
| 7. [Merging]({{< relref "/docs/use/workflow/merging.md" >}}) | Know why a pull request comes to you, and approve the right commit |
| 8. [When things go wrong]({{< relref "/docs/use/workflow/when-things-go-wrong.md" >}}) | Fix a set-up problem, unstick a task, stop everything, and undo a merge |

Keep the [cheat sheet]({{< relref "/docs/use/cheat-sheet.md" >}}) at hand: every label, comment, Slack phrase, tool, and command on one page.

Continue with the feature guides under **Use Maku**: [Interfaces]({{< relref "/docs/use/interfaces/_index.md" >}}) (Web UI, CLI & MCP, Slack), [Repositories]({{< relref "/docs/use/repositories/_index.md" >}}) (onboarding, readiness, browser verification, OpenCode, multi-repo), [Policies & upkeep]({{< relref "/docs/use/automation/_index.md" >}}) (merge policies and upkeep routines), and [Lessons & skills]({{< relref "/docs/use/learning/_index.md" >}}).
