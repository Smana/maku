---
title: "Web UI"
weight: 10
description: "Sign in, find your rooms, start a task with New task, follow projects, run upkeep routines, read merge policies and their evidence, manage lessons and skills, and check the install on System."
diataxis: how-to
aliases:
  - /docs/web-ui/
  - /docs/use/web-ui/
---

The web UI is where you watch rooms, guide running agents, discuss work with teammates in the
isolated **Team** rail tab, decide approvals and run the factory's day to day. The broker serves it
behind your organisation's sign-in. This page tours every top-level page; the room itself —
including the two-mode **Guide agent** bar, **Team** discussion, `@mentions` and **Use as agent
note** — has its own guide: [The room page]({{< relref "/docs/use/interfaces/room-page.md" >}}).
For multiplayer workflows across Web UI, CLI, and Slack, see
[Work as a team]({{< relref "/docs/use/work-as-a-team.md" >}}).

<span id="the-room-page"></span><span id="approvals"></span>

## Sign in and find your way {#signing-in}

Open your rooms address (for example `https://rooms.example.com`) and sign in with your identity
provider. Members of the configured member group (commonly `agents-member`) read the rooms whose
repositories their [linked GitHub account]({{< relref "/docs/install/github-link.md" >}}) can read;
admins (commonly `agents-admin`) own every room. A `403` means you are in neither group; an empty
list with a GitHub prompt means your account is not linked yet.

Every page carries the same header:

| Link | Opens | Shown |
|---|---|---|
| **Rooms** | `/`: every room you can read, and **New task** | Always |
| **Projects** | `/projects`: features grouped under an umbrella issue | When projects are on |
| **Routines** | `/routines`: scheduled and triggered upkeep | When routines are on |
| **Policies** | `/policies`: merge policies, their evidence, approval memory | When policy pages or approval memory are on |
| **Learning** | `/learning`: repository lessons and run skills | When lessons or skills are on |
| System gear | `/system`: versions, environment, linked accounts | Always |

Old `/settings…` bookmarks redirect to **Policies** or **System**. The theme button cycles Day,
Night and your system's setting.

## Rooms {#the-room-list}

{{< themed-img light="/images/web-ui/rooms-light.png" dark="/images/web-ui/rooms-dark.png" width="1280" height="800" alt="The room list: filters and search above one row per task with its repository, status, pull request and last activity." >}}

Rooms that need you come first, then the newest activity. Click a row to open it, a column header
to sort, or type in **Search rooms** (issue, title, repository or room id).

| Filter | Keeps |
|---|---|
| **Mine** | Tasks whose issue you filed or labelled, or whose pull request you authored or review |
| **Needs me** | Rooms with a question, plan, review, block or failure for you, narrowed by **Need type** |
| Repository picker | One repository's rooms |
| **show closed** | Adds the rooms closed in the last 30 days |

A room in a project shows its project chip, and `/?project=<id>` keeps one project's rooms. The
list refreshes every 10 seconds (slower in a background tab), and the tab title counts the rooms
that need you: `(2) Rooms · Maku`. An install with an unsafe setting shows a banner above the list
([codes]({{< relref "/docs/reference/web-ui-settings.md#install-banner-unsafe-codes" >}})).

### New task and Investigate with an agent {#new-task-and-investigate-with-an-agent}

**New task** is the page's main button. Describe what should change, pick a repository (or **Auto
(let Maku choose)**), and press **Plan**:

{{< themed-img light="/images/web-ui/new-task-light.png" dark="/images/web-ui/new-task-dark.png" width="1280" height="800" alt="The New task form: the request, the repository picker, Plan first, and the planned issue with its workflow, Will run and cost." >}}

1. The planner drafts the issue and shows the **Outcome**, **Workflow**, **Will run** and cost
   (`up to $5.10`, plus what a step-up would cost). If it asks a question, answer it or press
   **Accept recommendation**.
2. A plan of several pull requests shows each slice and what it waits for.
3. Maintainers (or writers, where the factory allows it) get **Start** or **Start all N**. The
   broker files the issues for your GitHub login and labels them; otherwise the form says whom to ask.

**Plan first** makes the scoper propose a plan before any change. **Don't use lessons for this
task** appears when the repository has lessons. The picker lists every repository the factory
serves; a repository it does not serve is not offered. Writing good requests:
[Write a good task]({{< relref "/docs/use/workflow/writing-a-good-task.md#slack-requests" >}}).

**More › Investigate with an agent** opens a room you drive live in the sandbox, tied to no issue:
to explore or investigate (with cluster tools, where your platform offers them) before you file a
task. Choose its data class (`internal` or `public`, fixed once created) and its repository.

**Use maku from your terminal** prints the install, configure and sign-in lines for this broker,
and a no-install entry for Claude Code and OpenCode ([CLI]({{< relref "/docs/use/interfaces/cli.md#from-a-terminal-maku" >}})).

## Projects {#projects}

`/projects` lists the projects you can see, each with its repositories, progress, what needs you
and how many issues are open; tick **Closed** for those closed in the last 30 days. A project's page
groups its members by repository, each row linking to its room or, with no task yet, to its issue.
Its **New task** files straight into the project. How to make and use one:
[Group work in a project]({{< relref "/docs/use/repositories/projects.md" >}}).

## Routines {#routines}

`/routines` shows every routine bound to a repository you can read: its 14-day outcomes, merge
rate, cost per merged pull request, next run and breaker. **Catalog** lists the routines you can
bind, and each routine has a detail page with its run history and skip diagnostics. Maintainers
press **Run now**, **Pause**, **Resume** or **Configure**:
[Manage routines in the web UI]({{< relref "/docs/use/automation/routines-web-ui.md" >}}).

## Policies {#policies}

Three tabs, for repository maintainers and reviewers:

| Tab | Shows |
|---|---|
| **Repositories** | Per repository: pull requests merged on their own, shadow decisions that would have merged, decisions that waited, and the policy nearest to live. A repository's page lists its policies in plain words and its recent decisions |
| **Evidence** | Every policy of every repository in one table: its mode, its track record (agreed, wrong calls, awaiting outcome, drill) and what blocks its promotion |
| **Approval memory** | Saved approval rules: preview, create, renew, revoke, export |

{{< themed-img light="/images/web-ui/policy-repository-1280-light.png" dark="/images/web-ui/policy-repository-1280-dark.png" width="1280" height="1400" alt="One repository's Policies page: its policies in plain words, then its recent decisions." >}}

How to read and act on them: [The Policies pages]({{< relref "/docs/use/automation/policies-pages.md" >}}).

## Learning {#learning}

`/learning` has two tabs for one repository at a time. **Lessons** teaches, edits, stops, resumes
and codifies [repository lessons]({{< relref "/docs/use/learning/lessons.md" >}}). **Skills** lists the
[run skills]({{< relref "/docs/use/learning/skills.md#see-and-stop-run-skills" >}}) on the default
branch with how often runs were offered and loaded each, and any recommended skill to draft. With
only skills turned on, `/learning` opens on **Skills**.

## System {#settings-and-environment}

<span id="policies-and-system"></span>

The gear opens `/system`: the broker's and the factory's versions (with a warning when they differ),
the factory's name and namespace, the sign-in mode, the default harness, the merge policy stage,
the hardening mode, whether routines can be saved from the UI, and install notices. **Accounts**
links `/link/github` and `/link/slack`.

{{< themed-img light="/images/web-ui/settings-env-1280-light.png" dark="/images/web-ui/settings-env-1280-dark.png" width="1280" height="800" alt="The System page: broker and factory versions and the install's environment." >}}

## When something fails {#when-something-fails}

A refused action says why in words, in the dock or beside the button: your standing in the room,
another approver needed (four-eyes), or a GitHub check that could not run. A page answering `404`
is missing or unreadable with your GitHub access. Every code:
[Web UI reference › refusal reasons]({{< relref "/docs/reference/web-ui-settings.md#action-refusal-reasons" >}}).
