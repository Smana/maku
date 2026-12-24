---
title: "Group work in a project"
linkTitle: "Projects"
weight: 60
diataxis: how-to
description: "Make a maku project from a GitHub umbrella issue, add sub-issues or file new work into it, hand each one to the factory, and follow the whole feature on one page."
---

A project shows one feature on one page: every issue under a GitHub umbrella issue, with the task
that works on each. It groups and reports; it never starts a run. For what a project is and who may
see it, read [Projects]({{< relref "/docs/concepts/projects.md" >}}).

![Projects. Umbrella issue, labelled maku/project; #413 API; #414 docs; #88 UI; #89 UI tests; Task and room; Project page: progress, needs you, cost; Umbrella issue, labelled maku/project to #413 API: sub-issue; Umbrella issue, labelled maku/project to #414 docs: sub-issue; Umbrella issue, labelled maku/project to #88 UI: sub-issue, other repo, same owner; and 4 more](/images/diagrams/docs-use-repositories-projects-projects.svg)

Each viewer sees only the members in repositories their GitHub account can read; the page counts
the rest without naming them.

## Before you start

- Your operator turned the feature on: `projects.label` in the factory's configuration and
  `human.projects.enabled` on the broker
  ([configuration]({{< relref "/docs/reference/config.md#broker-fields" >}})). The umbrella chart
  sets both from `global.projects.label`. The examples below use the label `maku/project`.
- You can label issues in a repository the factory serves.
- The web UI shows **Projects** in its header. If it does not, the feature is off.

## 1. Label the umbrella issue

Open or pick the issue that describes the feature, and put the project label on it:

```bash
gh issue edit 412 --repo acme/platform --add-label maku/project
```

Within a minute the project appears on `/projects`, with no member yet. A project can exist
before its first task.

## 2. Add sub-issues

Add each piece of work as a sub-issue of the umbrella, on GitHub
([adding sub-issues](https://docs.github.com/en/issues/tracking-your-work-with-issues/using-issues/adding-sub-issues)).
A sub-issue may sit in another repository of the same owner, and may have sub-issues of its own:
every issue below the umbrella is a member, eight levels deep at most. A factory follows up to 20
open projects, 100 members each.

Members show as plain rows that link to GitHub until a task works on them.

## 3. Hand each sub-issue to the factory

Membership starts nothing. Put the trigger label on each sub-issue you want worked on, as you
would on any issue:

```bash
gh issue edit 413 --repo acme/platform --add-label factory/ready
```

The member's row now links to its room and shows the room's status line. Do not put the trigger
label on the umbrella itself: the factory removes it and comments that the sub-issues are the way
in.

## 4. Follow the project

Open **Projects**, then the project ([web UI]({{< relref "/docs/use/interfaces/web-ui.md#projects" >}})):

- The header line gives the progress (closed members over the members you see), what needs you,
  and the cost so far.
- **Last synced** says when the factory last read the project from GitHub, and a line warns you
  when it has stopped.
- Members are grouped by repository. A row opens its room, or the issue on GitHub when it has no
  task.
- A line under the groups counts what is not listed: members you cannot read, members in
  repositories the factory does not serve, and members past the first 100.

In the room list, a room's row names its project, and `/?project=<id>` keeps one project's rooms.
The room page's breadcrumb starts with the project.

From a terminal or your coding agent:

| You want | Terminal | Coding agent |
|---|---|---|
| The projects you can see | `maku projects` (`--closed` adds the closed ones) | `project` with no arguments (or `{closed: true}`) |
| One project's consolidated view (progress, authors, PRs, needs, cost) | `maku project acme/platform#412` | `project` with `project: "acme/platform#412"` |
| Follow live across the project's open rooms | `maku watch --project acme/platform#412` | `wait` with `project: "acme/platform#412"` (watches up to 20 open tasks, including teammates', and wakes on needs, PRs, endings or `@mentions`) |
| Follow or unfollow the project | `maku follow acme/platform#412` · `maku unfollow acme/platform#412` | — |
| A project's rooms (or followed rooms) | `maku rooms --project acme/platform#412` · `maku rooms --following` | `rooms_list` with `project` (includes `By @login` and `following`) |
| What needs you or your team in it | `maku needs --project acme/platform#412` (`--team` adds teammate blockers) | `inbox` with `project` (and `scope: "team"` for teammate blockers) |

`task` also shows who started each task (`By @login`) and the latest three `Team` comments as read-only untrusted context. To post a `Team` comment yourself, use the web UI, Slack or `maku comment <room> "<text>"`: coding agents never post into `Team` or Slack.

## 5. Close it

Close the umbrella issue on GitHub when the feature is done. The project moves under the
**Closed** toggle of the index and is kept for 30 days. Removing the project label instead
removes the project at once; the issues and their tasks are untouched.

## File work into a project {#file-work-into-a-project}

Steps 2 and 3 add an issue that already exists. To have Maku write the issue and put it under
the umbrella in one go, name the project when you hand the work over. A project is named by its
id (`maku projects` lists it), by its umbrella issue as `owner/name#N`, or by that issue's URL.

| From | How |
|---|---|
| A coding agent | Ask it to hand the work to Maku "in the project `acme/platform#412`". It calls `handoff` with `project`, and `start` files the issues for your linked GitHub login |
| The web UI | Open the project and choose **New task**. The form opens with a `Project:` line; **Remove** drops it |
| A terminal | `maku start --project acme/platform#412 "fix the dead install link"` |

Maku checks the project before it plans anything. It must be open, you must be able to see it,
and the repository the work lands in must have the same GitHub owner as the umbrella's. To add
to a project you also need write access on GitHub to the repository of its umbrella issue;
reading that repository is enough to see the project, not to add to it. Each
issue is filed as usual, then added under the umbrella as a sub-issue; within a minute it shows on
the project's page.

One handoff plans work for one repository. A feature that spans two repositories takes one
handoff per repository, each naming the same project.

| Refusal | What it means | What to do |
|---|---|---|
| `project_unknown` | No project has that name, or you may not see it. The answer is the same for both | Check the name with `maku projects`. If the project is someone else's, ask for read access to the umbrella's repository |
| `project_closed` | The umbrella issue is closed | Reopen it on GitHub, or hand the work over without a project |
| `project_read_only` | You can see the project and cannot add to it: you lack write access to the umbrella issue's repository, which the refusal names. Being a Maku admin does not change it | Ask for write access to that repository, ask someone who has it to hand the work over, or hand it over without a project |
| `project_other_owner` | The work would land in a repository of another GitHub owner | Hand it over without a project, or name a project of that owner |
| `project_unavailable` | Maku cannot read or link projects right now, or your session cannot be passed on to the factory | Try again. From a broker in local mode, file without a project and add the sub-issue on GitHub |

### When an issue is filed but not linked

Filing and linking are two steps. If the second fails, the issue stays filed and the result
says `project_link_failed` beside it: the task runs as usual, and only its place under the
umbrella is missing. Add it by hand:

1. Open the umbrella issue on GitHub. If the issue is already listed among its sub-issues, there
   is nothing to do: GitHub refuses to add an issue that already has a parent.
2. Otherwise choose **Create sub-issue**, then **Add existing issue**, and pick the filed issue
   ([adding sub-issues](https://docs.github.com/en/issues/tracking-your-work-with-issues/using-issues/adding-sub-issues)).

Maku links an issue for you only when you could add it yourself on GitHub: you need write
access to the umbrella's repository and to the repository the issue is in.

## Project or coordination?

| | Project | [Coordination]({{< relref "/docs/use/repositories/multi-repository.md" >}}) |
|---|---|---|
| Groups | Any number of issues, up to 100, in repositories of one owner | One change in two repositories |
| Made by | A label on an umbrella issue, and GitHub's sub-issues | A coordination plan the factory writes and you confirm |
| Starts runs | Never; each sub-issue is labelled on its own | In the order its plan sets |
| Holds | Progress, what needs you, pull requests, cost | A versioned plan, dependencies, recovery |

Use a project to see a feature; use coordination when two repositories must change together.
A coordination family can sit inside a project.
