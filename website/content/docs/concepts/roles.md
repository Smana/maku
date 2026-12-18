---
title: The agent roles
linkTitle: Roles
weight: 25
description: "Who does what in a task: the five roles (scoper, tester, implementer, judge, and reviewer), the merger App beside them, and a task's life from label to merge."
diataxis: explanation
---

A task is a series of agent runs on one `agent/<task>` branch. Each run has one **role**, and the role fixes what the run may write and which models and tools it may call. Only two roles write: the tester and the implementer. Every other role reads and reports.

The factory's [merge gate]({{< relref "/docs/use/automation/merge-policies.md" >}}) posts the **`maku/merge-gate`** status on every agent pull request, and one GitHub App stands beside the agents: the **merger App**, which runs no model and merges what the gate decided or a maintainer approved.

## The roles {#roles}

```mermaid
flowchart TB
  subgraph shape["1 · Shape the task"]
    direction LR
    issue["Labelled issue"] --> scoper["Scoper"]
    scoper -->|"a question"| author(["Author"])
    scoper -.->|"hard issue"| split["Split proposal"]
    scoper -->|"bounded task<br/>+ checks"| tester["Tester<br/>failing test contract"]
  end
  subgraph build["2 · Build"]
    direction LR
    impl["Implementer<br/>search tool · repo checks"] --> judge{"Completion<br/>judge"}
    judge -->|"not_yet"| impl
    judge -->|"met"| reviewer["Reviewer<br/>other tier"]
    judge -->|"impossible"| esc(["Maintainer"])
    impl -->|"opens"| pr["Pull request"]
    reviewer -->|"verdict"| pr
  end
  subgraph merge["3 · Merge"]
    direction LR
    gate{"Merge gate"} -->|"live policy,<br/>every check holds"| merger["Merger App"]
    gate -->|"hand-off:<br/>one action"| human(["Maintainer"])
    human -->|"approves<br/>the head"| merger
  end
  shape -->|"tester → implementer"| build
  build -->|"pull request → merge gate"| merge
```

{{< hero-video clip="agent-factory-v3" width="720" height="854" alt="Animation: a workflow picks the roles. quick runs the implementer alone; standard adds a reviewer; careful adds a scoper that bounds the task or asks the author one question, the repository search, and a judge call. The merge gate then reads the diff: a live policy merges alone, a shadow one only records, otherwise one approval merges." >}}

Five roles run in a task. The task's **workflow** (`quick`, `standard`, or `careful`) decides which of them run: `quick` runs the implementer alone; `standard` runs the implementer, with its repository checks, then the reviewer; `careful` adds the scoper before them (including a split proposal when an issue is too big for one pull request), the implementer's repository search tool, and the completion judge.

A repository switches the **tester** on, for `careful` tasks, with `Repository.spec.workflow.testFirst: true`. For RunLore's incident role, which investigates an alert and proposes an issue, see [RunLore]({{< relref "/docs/concepts/runlore.md" >}}).

## Every role in one table {#role-table}

| Role | What it does | Writes? |
|---|---|---|
| <span id="scoper"></span>**Scoper** | Reads the issue and turns it into a bounded task with acceptance checks. If one thing is unclear, it asks the author one question instead ([what you do then]({{< relref "/docs/use/workflow/when-the-factory-needs-you.md#scoper-question" >}})); if the issue is too large for one pull request, it proposes splitting it into parts that run one at a time after a maintainer's `/factory split` | No |
| <span id="tester"></span>**Tester** | Writes tests that fail on the current code. They become the contract the implementer works to, and the implementer may not change them | Tests only |
| **Implementer** | Writes the change on the task's branch, runs the repository's own checks (and, in `careful`, a read-only repository search tool), and opens the pull request. It runs again for a review's changes or a red CI | Code |
| <span id="judge"></span>**Completion judge** | A single model call with a fresh context: is the change done against its acceptance checks? `not_yet` sends the implementer back; `impossible` escalates to you | No |
| <span id="reviewer"></span>**Reviewer** | Reviews the pull request without the implementer's transcript, and posts a verdict. It runs the implementer's model unless the workflow names another for it ([providers]({{< relref "/docs/concepts/providers.md" >}})). On a policy that may merge by itself, the gate needs its approval; otherwise its verdict is advice for you | No |
| **Merger App** (an App) | Merges the commit the gate decided, or the one a maintainer approved; opens the revert of a factory merge | Merges only |

Each task has a **data class**: *public* (an open repository's work) or *internal* (private data, which only reaches approved providers). Example (the reference deployment): every role uses GLM for public work and Claude for internal work, with a second model family (`kimi-frontier`) on self-merging public policies.

## What each role may call {#profiles}

For platform owners. A run calls one model and, with a room, the room's tools:

| What a run may call | Enforced by |
|---|---|
| One model: the alias its token names | The [model gateway]({{< relref "/docs/install/gateway.md" >}}) serves the run that alias only, on its data class's listener, and forces the model; a judge gets a token of its own for its alias |
| No public-only alias on internal work | The `AgentRun` refuses an `internal` run that names a public-only [provider]({{< relref "/docs/concepts/providers.md" >}}) alias |
| The `room_*` tools, for a run with a room | The broker checks the run's token and each tool's role permissions; the reviewer cannot read the implementer's transcript |
| `skill_load`, for run skills | Available only to `implementer`, `tester` and `reviewer` runs (never `triager`, `scoper`, `judge` or `publisher`). The broker serves only default-branch skills pinned for that run's role and not stopped; the scoper sees only pinned skill names and descriptions in its brief, as data, and never loads `SKILL.md` ([Skills for task runs]({{< relref "/docs/use/learning/skills.md" >}})) |

## Custom read-only roles {#custom-roles}

A platform team can add its own roles beside the built-in ones, such as a security reviewer or a
docs checker, with the `Factory`'s `roles` map ([config]({{< relref "/docs/reference/config.md" >}})):

```yaml
roles:
  security-reviewer:
    capability: read            # read-only token, as the reviewer's
    model: tier-frontier        # optional
    brief: roles/security-reviewer.md
workflows:
  careful-sec:
    budget: frontier
    stages:
      - {role: implementer, stall: true}
      - {role: reviewer, maxRounds: 2}
      - {role: security-reviewer}
```

A custom role binds the `read` capability only: `tests` and `write` stay with the built-in tester and
implementer. Its brief is a file under the factory's configuration directory, at most 16 KiB. A
repository narrows which workflows it offers; `maku workflow dry-run <name> --file def.yaml`
replays a workflow over recent ended tasks and estimates its cost before you ship it.

## A task's life {#lifecycle}

You see a task's phase in its room (the task's live log), with `maku status <room>`, and in `kubectl get tasks`. The diagram keeps the main path; [The factory]({{< relref "/docs/concepts/factory.md" >}}) documents every transition.

```mermaid
stateDiagram-v2
  [*] --> Received: factory/ready, hand-off, New task, Slack, routine, RunLore
  Received --> Implementing: triaged
  Implementing --> Escalated: the run cannot finish
  Escalated --> Implementing: retry, or step up (Run again deeper)
  Implementing --> Reviewing: PR opened, judge met
  Reviewing --> Implementing: changes
  Reviewing --> AwaitingCI: reviewer approves
  AwaitingCI --> AutoMerging: live policy, every check holds
  AwaitingCI --> AwaitingHuman: hand-off
  AwaitingHuman --> Done: maintainer approves the head
  AutoMerging --> Verifying: merged
  Verifying --> Done: main green
  Verifying --> Reverted: main red
  Done --> [*]
  Reverted --> [*]
```

What the diagram leaves out:

- Intake can **reject** a task: its issue is too long, or the day's task cap is reached.
- A run that cannot finish **escalates** to you (a question, a split, a spent budget); `/factory retry` resumes it, and a verified failure can **step up** once to a deeper workflow.
- A `plan-first` task stops after the scoper at the **plan gate** until someone approves, revises or splits its plan.
- A maintainer who approves the head while the reviewer still runs stops that reviewer (`approved_early`): the approval is the decision.
- After a merge by the gate, the task checks that `main` stays green, and reverts if it turns red. A merge you approved is never reverted automatically.
- `factory/stop` or the kill switch stops any open task.
