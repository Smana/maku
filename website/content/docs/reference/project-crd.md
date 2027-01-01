---
title: "The Project CRD"
weight: 55
description: "projects.maku.ogenki.io/v1alpha1, namespaced, written by the factory: one GitHub umbrella issue and its sub-issue tree, joined to the tasks that work on it."
diataxis: reference
---

`projects.maku.ogenki.io/v1alpha1`, namespaced, short name `proj`. The factory's leader creates
one `Project` for each open issue that carries `projects.label`
([the config file]({{< relref "/docs/reference/config.md" >}})) in a repository it serves and owns,
refreshes it every `poll.projects`, and deletes it. Nothing but the factory writes it. Source:
`api/factory/v1alpha1/project_types.go`.

Membership is read from GitHub's sub-issues, and the order from their "blocked by" links, on every
pass. A sub-issue becomes a task when a maintainer labels it, as any issue does, or when a
[Start of the project](#the-record) names it: the leader then posts one comment on the umbrella issue,
puts the start label on each issue (at most 20 a pass, over every project), and the issue poller
makes a task of each, which names its Start in `spec.project`. A Start only ever begins a task: how a
repository merges stays its own.

![Project Crd. GitHub: umbrella issue, + sub-issue tree; factory project poller; Tasks working, on the members; Project, (spec + status); broker; /projects, maku projects, --project, MCP rooms_list / inbox; GitHub: umbrella issue, + sub-issue tree to factory project poller: leader, every poll.projects; Tasks working, on the members to factory project poller: joined; and 2 more](/images/diagrams/docs-reference-project-crd-project-crd.svg)

Its name is an 8-character id (`[a-z2-7]{8}`) derived from the umbrella's repository and issue
number, so one umbrella always has the same id.

```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: Project
metadata: {name: zrhrt6hq, namespace: agent-system}
spec: {repository: acme/platform, issue: 412}
status:
  title: SSO for tenants
  url: https://github.com/acme/platform/issues/412
  state: open
  observedAt: "2026-12-16T09:00:00Z"
  members:
    - repository: acme/platform
      issue: 413
      title: Add the tenant claim to the token
      url: https://github.com/acme/platform/issues/413
      state: closed
      stateReason: completed
      work: done
      tasks:
        - {name: 3kq7x2ma, costMicroUSD: 1200000, ended: true}
      pullRequests:
        - {repository: acme/platform, number: 431, state: merged, url: "https://github.com/acme/platform/pull/431"}
    - repository: acme/web
      issue: 7
      title: Tenant login page
      url: https://github.com/acme/web/issues/7
      state: open
      blockedBy:
        - {repository: acme/platform, issue: 413, work: done, release: {state: running, version: v1.4.0-rc.1}}
  unserved: 1
  conditions:
    - {type: Synced, status: "True", reason: synced, message: "The last pass read GitHub.", lastTransitionTime: "2026-12-16T09:00:00Z"}
```

`kubectl get projects` (or `kubectl get proj`) prints the repository, the issue, the state, the
title and the age.

## spec

Fixed at creation: another issue is another `Project`.

| Field | Meaning |
|---|---|
| `repository` | The umbrella's `owner/name`, as the factory's config spells it |
| `issue` | The umbrella's issue number, at least 1 |

## status

| Field | Meaning |
|---|---|
| `title`, `url` | The umbrella's title (at most 256 characters, one line) and its `https` URL |
| `state` | `open` or `closed`: the umbrella's on GitHub |
| `closedAt` | When the umbrella closed. The `Project` is deleted 30 days later |
| `observedAt` | The last time the factory wrote a mirror it had just read from GitHub. An unchanged project is rewritten every second pass, so this lags by up to two `poll.projects` periods while everything works |
| `members` | The umbrella's descendants in served repositories, breadth-first, at most 100 |
| `unserved` | How many members sit in a repository this factory does not serve or own. Nothing of them is stored, not even a title |
| `truncated` | How many members were found beyond the 100 kept. Their own sub-issues are not counted |
| `record` | What people decided about the project, [below](#the-record). Absent until its first Start |
| `spentMicroUSD` | What the tasks that its Starts began have cost, in millionths of a dollar. Those of a stopped Start are left out |
| `heldMicroUSD` | What those tasks take from the amount approved: one that runs counts at its full cap until it ends, any other at what it cost |
| `tasksPerDay` | How many tasks the factory may start in a day (`caps.tasksPerDay`), for the page to say why an issue starts tomorrow |
| `conditions` | `Synced`, below |

### A member

| Field | Meaning |
|---|---|
| `repository`, `issue` | The member issue. It may live in another repository than the umbrella, under the same GitHub owner: linking an issue in another owner's repository through `maku start --project` is refused `project_other_owner` |
| `title`, `url` | As for the umbrella |
| `state`, `stateReason` | `open` or `closed`, and GitHub's reason (`completed`, `not_planned`, `duplicate`, `reopened`) |
| `work` | What became of the issue. `done`: its change merged, or it was closed as completed, and nothing took it back since. `dropped`: closed as not planned or as a duplicate. `reverted`: Maku reverted its change. Absent: still to do, or reopened with a new task on it |
| `blockedBy` | The issues this one comes after, each with its `repository`, `issue` and `work`, at most 50: GitHub's "blocked by" links, then the issues its task waits for. Anything but `done` holds it back. One in another repository that publishes releases also has its `release`, below. The project's steps come from here |
| `hiddenBlockers` | How many more issues hold it back without being named: GitHub counts them without showing them to this factory, they sit in a repository it does not serve and were not closed as completed, or it has not read that repository's file yet, as just after a restart |
| `project` | Set when the member is itself an umbrella: the id of its own `Project`. It is one row here, and its sub-issues are that project's |
| `parent` | The member has sub-issues of its own, and they carry its work: a Start leaves it out |
| `ceilingMicroUSD` | The most a task on it may spend under the workflow it runs, or would run: what a Start counts for it |
| `tasks` | The tasks working on the member, newest first, at most 8: `name` (the task's id, and its room's), `costMicroUSD`, `ended`, `waiting` when it has not started because something it waits for is not done, `reason` (its own code for what it waits for before a run) and `start` (the time of the Start that began it, absent for a task started any other way). A fix task counts under the issue it fixes, a review task under the member whose pull request it reviews. A deleted task stays, ended, with its last cost; a cost never drops |
| `pullRequests` | At most 5, each `repository`, `number`, `state` (`open`, `closed`, `merged`) and `url`. For a member with a task: its tasks' pull requests. For a member without one: the pull requests GitHub links to the issue as closing it |

### A release

How far what a blocker brought is on its way into a version, a tag its repository publishes. It is read until a version
counts or until nothing waits for it any more.

| Field | Meaning |
|---|---|
| `state` | `waiting`: no version has it. `running`: a version has it, and the checks of that version run. `failed`: one of them failed or was cancelled. `passed`: they have all passed, for less than five minutes, and another may still begin. `done`: they have passed for five minutes. `unseen`: this factory has no merger App, which is what reads checks |
| `version` | The tag of the version. Of two that have it, the one closest to `done`, then the newer one |
| `check` | The check that failed |

### The record

What people decided, written by [the factory's API]({{< relref "/docs/reference/api.md#post-v1projectsprojectstart" >}}). Only the
record proves that an issue was started: a label, a comment or an issue's text never does.

| Field | Meaning |
|---|---|
| `starts` | Each Start and each amount added since, oldest first, at most 100 |
| `starts[].by`, `starts[].at` | The GitHub login of whoever pressed it, and when. No two Starts of a project share their time: it names the Start on the tasks it began (`spec.project.start`) |
| `starts[].amountMicroUSD` | What it adds to the project's amount |
| `starts[].issues` | The issues it approved: `repository`, `issue`, and `labelledAt`, when the factory put the start label on it. None: it only adds its amount |
| `starts[].said` | The umbrella issue has the comment that says so |
| `starts[].stopped` | Who stopped the project after it: `by` and `at`. Its amount no longer counts |
| `paused` | Who paused the project: `by` and `at`. Absent while it runs |
## Lifecycle

| On GitHub | The `Project` |
|---|---|
| An open issue gets `projects.label` | Created on the next pass |
| A sub-issue is added, closed, renamed or removed | The mirror follows on the next pass |
| The umbrella closes | Mirrored one last time, then `state: closed` and `closedAt`; deleted 30 days later |
| The umbrella reopens with its label | `state: open` again, `closedAt` cleared |
| The label is removed from an open umbrella, or the issue is deleted | Deleted on the next pass, its record with it: after that, a new Start is needed |

Setting `projects.label` back to nothing stops every read and write: the `Project` objects stay
as they were until an operator deletes them.

## Bounds

| Bound | Value | Past it |
|---|---|---|
| Open projects per factory | 20, by repository name then issue number | The rest are not mirrored, and counted `refused` in `maku_factory_project_sync_total` |
| Members per project | 100 | The rest are counted in `status.truncated` |
| Depth under the umbrella | 8 | Deeper sub-issues are not read |
| Linked pull request reads | 60 per pass | The rest are read on the next passes |
| Blockers per member | 50 | The rest are counted in its `hiddenBlockers` |

A member's linked pull requests are read again when the member changes on GitHub and, while it is
open, every 10 minutes. What blocks the members is read every pass, once for each repository that
has a blocked one: one point of GitHub's hourly GraphQL allowance. A project with no link costs
nothing.

While an issue waits for a release, the tags of the repository that makes it are read every pass, for one point too.
One REST call, once, says whether a version has the change; then one a pass reads its checks, until it counts.

## Conditions

`Synced` is `True` after a pass that read GitHub. `False` keeps the last mirror, and `observedAt`
says how old it is. The message is fixed text per reason; it never quotes GitHub.

| Reason | Meaning |
|---|---|
| `synced` | The last pass read GitHub |
| `github_unavailable` | The labelled list, the umbrella, a sub-issue list, what blocks the members or a release could not be read |
| `repository_unserved` | The factory no longer serves or owns the umbrella's repository |
| `over_limit` | More than 20 projects are open and this one is past the bound, or its repository has 100 or more labelled issues and the factory cannot tell whether it still carries the label |

## Who reads it

With `human.projects.enabled` on the broker ([config]({{< relref "/docs/reference/config.md" >}})),
the broker reads `Project` objects live, never from a cache, and filters each one for its viewer:
the umbrella's repository gates the whole project, and each member is shown only to someone who may
read that member's repository. The unfiltered object never leaves the broker. The filtered view
(`project/v1`) backs the **Projects** page, [`GET /api/projects`]({{< relref "/docs/reference/api.md#get-apiprojects" >}}),
`maku projects`, and the `--project` filter of `maku rooms`, `maku needs` and `maku start`, and of
the MCP tools `rooms_list` and `inbox`. A project is named by its id, `owner/name#N`, or its
umbrella issue's URL ([projects]({{< relref "/docs/concepts/projects.md" >}})).

## Metrics and access

`maku_factory_projects` and `maku_factory_project_sync_total`
([metrics]({{< relref "/docs/reference/metrics.md" >}})). The factory's own Role may create and
delete a `Project` and write its status; no shared ClusterRole reads the kind, because a status
holds the titles of issues in private repositories. Grant `get` and `list` on `projects` to whoever
should run `kubectl get projects`.
