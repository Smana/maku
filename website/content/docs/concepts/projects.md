---
title: "Projects"
weight: 65
description: "A maku project groups the tasks of one feature under a GitHub umbrella issue: what it mirrors, who may see what, its limits, and how it differs from multi-repository coordination."
diataxis: explanation
---

A **maku project** is one GitHub issue, the **umbrella**, and every issue below it in GitHub's
sub-issue tree. GitHub stays the source of truth for the project's name, its members and whether
it is open. Maku mirrors that tree, joins each member to the task that works on it, and shows the
whole feature on one page: what is done, what needs you, which pull requests are open and what it
has cost.

A project groups work. It starts no run, holds no plan and has no budget: a member becomes a task
only when a maintainer puts the trigger label on that member, as for any other issue.

## How a project reaches the page

![How a project reaches the page. GitHub umbrella issue and sub-issues; factory project poller; Tasks; Project object; broker :8080; Rooms; web UI /projects; GitHub umbrella issue and sub-issues to factory project poller: polled every minute; Tasks to factory project poller: joined by repository and issue; factory project poller to Project object: writes its status; Project object to broker :8080: read, then filtered for the vi...](/images/diagrams/docs-concepts-projects-how-a-project-reaches-the-page.svg)

1. A maintainer puts the project label on an issue in a repository the factory serves. The
   label is the factory's `projects.label`; with no label configured the feature is off.
2. The factory's project poller finds the labelled issue, walks its sub-issues and writes a
   `Project` object: the umbrella's title and state, each member's issue, state, tasks and pull
   requests. Nobody edits that object by hand.
3. The broker reads the object, drops what the viewer may not see, and adds what only a live
   room knows: the member's status line and whether it waits on the viewer.
4. The web UI renders the answer on `/projects` and `/projects/<id>`.

Maku never writes to the umbrella. Closing the issue on GitHub closes the project; reopening it
brings the project back.

## Who sees what

A project follows the rule of the room list: what GitHub lets you read is what maku shows you.

| You can read | You see |
|---|---|
| The umbrella's repository and a member's repository | The member, with its room, status, pull requests and cost |
| The umbrella's repository, not a member's | A count of members you cannot see; the project's cost total is withheld, since it would reveal their spend |
| Not the umbrella's repository | No project: it is absent from the index, its page is `404`, and no room names it |

Progress and "needs you" count only the members you see. An admin sees every project in full.
A check that cannot run hides the member or the project rather than showing it.

## Limits

| Limit | Value |
|---|---|
| Open projects per factory | 20; past that the lowest issue numbers win |
| Members per project | 100; the page counts the rest |
| Depth of the sub-issue tree | 8 levels |
| Owners | A sub-issue sits under the same GitHub owner as its parent |
| A closed project | Kept 30 days after its issue closes, then removed |
| Freshness | One poll period, a minute by default; up to 10 minutes for the pull requests GitHub links to a member with no task |

A labelled issue below another umbrella is its own project: it shows as one row in its parent and
keeps its own members. Members in a repository the factory does not serve are counted, not
listed. When GitHub cannot be read, the page keeps the last answer and says how old it is.

## What a project is not

- **Not coordination.** [Multi-repository coordination]({{< relref "/docs/concepts/multi-repository.md" >}})
  plans one change across two repositories, with a versioned plan and confirmations. A project
  holds any number of issues and plans nothing. A coordination family whose issue sits under an
  umbrella shows inside that project.
- **Not a GitHub Project.** GitHub's Projects are boards and tables over issues. A maku project is
  a sub-issue tree with the factory's view of it; the two do not read each other.
- **Not a way in.** The trigger label on an umbrella is refused with a comment that points at its
  sub-issues.

Work can also be filed straight into a project: a handoff that names one has its issues added
under the umbrella when they are filed
([File work into a project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}})).
Naming a project changes where the issue is listed, never whether or how its task runs.

To make one, see [Group work in a project]({{< relref "/docs/use/repositories/projects.md" >}}).
