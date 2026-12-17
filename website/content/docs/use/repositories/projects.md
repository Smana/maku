---
title: "Group work in a project"
linkTitle: "Projects"
weight: 60
diataxis: how-to
description: "Make a maku project from a GitHub umbrella issue, add sub-issues, hand each one to the factory, and follow the whole feature on one page."
---

A project shows one feature on one page: every issue under a GitHub umbrella issue, with the task
that works on each. This page makes one. For what a project is and who may see it, read
[Projects]({{< relref "/docs/concepts/projects.md" >}}).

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
every issue below the umbrella is a member.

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
- Members are grouped by repository. A row opens its room, or the issue on GitHub when it has no
  task.
- A line under the groups counts what is not listed: members you cannot read, members in
  repositories the factory does not serve, and members past the first 100.

In the room list, a room's row names its project, and `/?project=<id>` keeps one project's rooms.

## 5. Close it

Close the umbrella issue on GitHub when the feature is done. The project moves under the
**Closed** toggle of the index and is kept for 30 days. Removing the project label instead
removes the project at once; the issues and their tasks are untouched.

## Project or coordination?

| | Project | [Coordination]({{< relref "/docs/use/repositories/multi-repository.md" >}}) |
|---|---|---|
| Groups | Any number of issues, up to 100, in repositories of one owner | One change in two repositories |
| Made by | A label on an umbrella issue, and GitHub's sub-issues | A coordination plan the factory writes and you confirm |
| Starts runs | Never; each sub-issue is labelled on its own | In the order its plan sets |
| Holds | Progress, what needs you, pull requests, cost | A versioned plan, dependencies, recovery |

Use a project to see a feature; use coordination when two repositories must change together.
A coordination family can sit inside a project.
