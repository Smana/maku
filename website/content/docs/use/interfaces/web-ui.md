---
title: "Web UI"
weight: 10
description: "Sign in, find your rooms, start a task with New task, follow projects, run upkeep routines, read merge policies and their evidence, manage run skills, and check the install on System."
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
| **Repositories** | `/policies`: merge policies, their evidence, approval memory, run skills, and suggestions | When policies, approval memory, or skills are on |
| Bell icon | Opens your open and past [recommendations]({{< relref "/docs/use/recommendations.md" >}}) tips, repeated-problem lines linking to `?tab=suggestions`, and two switches | Once you have a tip or a repeated problem of yours |
| System gear | `/system`: versions, environment, workflows, linked accounts, recommendation switches | Always |

On a phone, a bar at the foot of the page holds **Rooms** (with how many things need you),
**Routines**, **Repositories** and **More**, which opens the other links and the theme.
Inside a room the bar steps aside for the composer, and **Rooms** at the top leads back.

Old `/settings…` bookmarks redirect to **Repositories** or **System**. The theme button cycles Day,
Night and your system's setting.

## Rooms {#the-room-list}

{{< themed-img light="/images/web-ui/rooms-light.png" dark="/images/web-ui/rooms-dark.png" width="1280" height="800" alt="The room list, grouped: rooms that need you first, each with its reason and a Review or Retry button, then finished rooms, under search, a repository filter and the New task button." >}}

The list has four groups: **Needs you**, **Running**, **Waiting** (on someone or something else)
and **Finished**. A group with no room is hidden, and shows 50 rooms at a time. Click a row to open
the room. A room that needs you also names the act (**Answer**, **Review**, **Retry**): the link
opens the card in the room, where you decide.

| Control | Does |
|---|---|
| **Open**, **Closed** | The rooms at work, or those closed in the last 30 days with how each ended |
| **Mine** | Keeps tasks whose issue you filed or labelled, or whose pull request you authored or review |
| Repository picker | Keeps one repository's rooms |
| **Search rooms** | Keeps the rooms whose issue, title, repository or room id matches |
| **Options** | The sort inside each group, **Needs me** (any need, or one kind), **Following**, the refresh, and **New room** |

From the keyboard, `j` and `k` move through the rooms, `Enter` opens one and `/` searches.

A room in a project shows its project chip, and `/?project=<id>` keeps one project's rooms. The
list refreshes every 10 seconds (slower in a background tab), and the tab title counts the rooms
that need you: `(2) Rooms · Maku`. An install with an unsafe setting shows a banner above the list
([codes]({{< relref "/docs/reference/web-ui-settings.md#install-banner-unsafe-codes" >}})).

### New task and New room {#new-task-and-investigate-with-an-agent}

**New task** is the page's main button. Describe what should change, pick a repository (or **Auto
(let Maku choose)**), and press **Plan**:

{{< themed-img light="/images/web-ui/new-task-light.png" dark="/images/web-ui/new-task-dark.png" width="1280" height="800" alt="The New task form above the room list: what should change, the repository picker and the Plan button." >}}

1. The planner drafts the issue and shows the **Outcome**, **Workflow**, **Will run** and cost
   (`up to $5.10`, plus what a step-up would cost). If it asks a question, answer it or press
   **Accept recommendation**.
2. Click an issue's title to read its text. Multi-PR plans show per-issue and total cost
   (`up to $5.10 each, $20.40 in all`) and order (`2 of 4 · starts after 1`). Project plans open on
   `/plans/<id>` ([plan in a project]({{< relref "/docs/use/workflow/plans-and-splits.md#plan-in-a-project" >}})).
3. Maintainers (or writers, where the factory allows it) get **Start** or **Start all N**. The
   broker files the issues for your GitHub login and labels them; otherwise the form says whom to ask.
4. The form then links the task's room once the list has it.

If GitHub stops in the middle of a plan, the form shows the issues it has, with links, and the button
becomes **File the rest**. A plan is filed once: pressing Start again never files an issue twice.

Nothing runs before you press Start. If you change the request after Plan, the plan is marked out of
date and Start waits for a new one.

**Plan first** makes the scoper propose a plan before any change. The picker lists every repository the factory
serves; a repository it does not serve is not offered. Writing good requests:
[Write a good task]({{< relref "/docs/use/workflow/writing-a-good-task.md#slack-requests" >}}).

**Options › New room** opens a room you drive live in the sandbox, tied to no issue:
to explore or investigate (with cluster tools, where your platform offers them) before you file a
task. Choose its data class (`internal` or `public`, fixed once created) and its repository.

**Use maku from your terminal** prints the install, configure and sign-in lines for this broker,
and a no-install entry for Claude Code and OpenCode ([CLI]({{< relref "/docs/use/interfaces/cli.md#from-a-terminal-maku" >}})).

## Projects {#projects}

`/projects` lists visible projects with repositories, progress, needs and open counts; tick
**Closed** for the last 30 days. A project's page shows what needs you first, then steps — finished
steps on one line, open issues as cards linking to their room, plus inter-repo release waits.
**Start** runs them in order up to its cap, **Pause project** holds the rest, **Stop here** cancels
unstarted work, and **New task** files into the project
([Projects]({{< relref "/docs/use/repositories/projects.md" >}})).

## Routines {#routines}

`/routines` shows every routine bound to a repository you can read: its mode, what its
last check came to, its next check and its 14-day outcomes. **Catalog** lists the routines you can
bind, and each routine has a detail page with its run history, its cost and the checks that
started nothing. Maintainers
press **Run now**, **Pause**, **Resume** or **Configure**:
[Manage routines in the web UI]({{< relref "/docs/use/automation/routines-web-ui.md" >}}).

## Repositories {#policies}

Up to two tabs, for repository maintainers and reviewers:

| Tab | Shows |
|---|---|
| **Repositories** | One row per repository, the policy nearest to live first: live and shadow policies, pull requests merged on their own and after approval, the next step. A row opens to each policy's evidence. A repository's own page has five tabs: its policies in plain words (**Policies**), its recent decisions (**Decisions**), policy edits (**Edit**), [run skills]({{< relref "/docs/use/learning/skills.md#see-and-stop-run-skills" >}}) (**Skills**), and [what Maku suggests]({{< relref "/docs/use/recommendations.md#repository-suggestions" >}}) (**Suggestions**) |
| **Approval memory** | Saved approval rules: preview, create, renew, revoke, export |

{{< themed-img light="/images/web-ui/policy-repository-1280-light.png" dark="/images/web-ui/policy-repository-1280-dark.png" width="1280" height="971" alt="One repository's page on its Policies tab, beside Decisions, Edit, Skills and Suggestions: each policy in plain words with its mode, progress and next step." >}}

How to read and act on policies: [The Policies pages]({{< relref "/docs/use/automation/policies-pages.md" >}}).
On the **Skills** tab (`?tab=skills`), you inspect the default branch's run skills, see how often
runs were offered and loaded each, and stop or resume a skill. On the **Suggestions** tab
(`?tab=suggestions`), you see repeated-problem fixes, day-one setup checks, skill suggestions, and
upkeep routines, with 90-day repository-wide dismissals for maintainers
([Recommendations]({{< relref "/docs/use/recommendations.md#repository-suggestions" >}})). When an
install enables only skills, **Repositories** lists repositories and opens straight onto **Skills**;
old `/learning` bookmarks redirect to the repository's **Skills** tab.

## System {#settings-and-environment}

<span id="policies-and-system"></span>

The gear opens `/system`: broker and factory versions (flagging skew), factory name and namespace,
sign-in mode, default harness, merge policy stage, hardening mode, routines UI write setting,
install notices, and the two recommendation switches. **Accounts** links `/link/github` and
`/link/slack`.

**Workflows** opens `/workflows`: ordered stages, custom settings, step-up paths
([reference]({{< relref "/docs/reference/web-ui-settings.md#workflows-page" >}})), and
[try a change]({{< relref "/docs/reference/web-ui-settings.md#try-a-change" >}}) with cost estimates.

{{< themed-img light="/images/web-ui/settings-env-1280-light.png" dark="/images/web-ui/settings-env-1280-dark.png" width="1280" height="800" alt="The System page: broker and factory versions, the install's environment and the linked accounts." >}}

## When something fails {#when-something-fails}

A refused action says why in words, in the dock or beside the button: your standing in the room,
another approver needed (four-eyes), or a GitHub check that could not run. A page answering `404`
is missing or unreadable with your GitHub access. Every code:
[Web UI reference › refusal reasons]({{< relref "/docs/reference/web-ui-settings.md#action-refusal-reasons" >}}).
