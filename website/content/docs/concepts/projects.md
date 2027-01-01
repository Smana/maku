---
title: "Projects"
weight: 65
description: "A maku project groups the tasks of one feature under a GitHub umbrella issue: what it mirrors, who may see what, its limits, and what it is not."
diataxis: explanation
---

A **maku project** is one GitHub issue, the **umbrella**, and every issue below it in GitHub's
sub-issue tree. GitHub stays the source of truth for the project's name, its members and whether
it is open. Maku mirrors that tree, joins each member to the task that works on it, and shows the
whole feature on one page, step by step: what is done, what needs you, what waits for what, which
pull requests are open and what it has cost.

A project groups work. It starts no run, holds no plan and has no budget: a member becomes a task
only when a maintainer puts the trigger label on that member, as for any other issue.

## How a project reaches the page

![How a project reaches the page. GitHub, umbrella issue and sub-issues; factory, project poller; Tasks; Project object; broker :8080; Rooms; web UI, /projects; GitHub, umbrella issue and sub-issues to factory, project poller: polled every minute; Tasks to factory, project poller: joined by repository and issue; factory, project poller to Project object: writes its status; and 3 more](/images/diagrams/docs-concepts-projects-how-a-project-reaches-the-page.svg)

1. A maintainer puts the project label on an issue in a repository the factory serves. The
   label is the factory's `projects.label`; with no label configured the feature is off.
2. The factory's project poller finds the labelled issue, walks its sub-issues and writes a
   `Project` object: the umbrella's title and state, each member's issue, state, tasks and pull
   requests, and the issues that block it. Nobody edits that object by hand.
3. The broker reads the object, drops what the viewer may not see, and adds what only a live
   room knows: the member's status line and whether it waits on the viewer.
4. The web UI renders the answer on `/projects` and `/projects/<id>`.

Maku never writes to the umbrella. Closing the issue on GitHub closes the project; reopening it
brings the project back.

## The order of the steps {#the-order-of-the-steps}

The order is GitHub's: the **blocked by** links between the issues. A member that nothing blocks is in
step 1. Any other member comes one step after the last of those that block it. The web page,
`maku project` and a coding agent's `project` tool read the same order.

What blocks a member is done once its work is merged, or once its issue is closed as completed. An
issue closed for another reason still holds what comes after it, and so does a change reverted since.
An issue in a repository the factory does not serve is done only when it is closed as completed.

The links are for reading. They start nothing and stop nothing: an issue given the trigger label runs
at once, whatever blocks it. Only the parts of one split or handoff wait for each other.

Each issue that is not finished says where it stands. With a task at work, that is the task's status.
Otherwise:

| The page says | What it means, and what to do |
|---|---|
| **Waits for #413 and web#88** | They come first. Nothing to do |
| **Waits for #413: its change was reverted** | #413 was merged, then undone. Finish it, or remove the link on GitHub |
| **Waits for #413: it was closed without being done** | #413 was closed as a duplicate, or as not planned. Reopen it, or remove the link |
| **#12 and #14 wait for each other** | The links make a circle. Remove one |
| **Waits for an issue Maku can't see** | GitHub counts a blocker it does not show to Maku, or one in a repository the factory does not serve is still open. Open the issue on GitHub to see which |
| **Waits for an issue you can't see** | It is in a repository your GitHub account cannot read |
| **A project of its own** | The issue is itself an umbrella: its card opens that project |
| **Not started** | Nothing holds it back. Give it the trigger label when you want it |

## Who sees what

A project follows the rule of the room list: what GitHub lets you read is what maku shows you.

| You can read | You see |
|---|---|
| The umbrella's repository and a member's repository | The member, with its room, status, pull requests and cost |
| The umbrella's repository, not a member's | A count of members you cannot see; the project's cost total is withheld, since it would reveal their spend |
| Not the umbrella's repository | No project: it is absent from the index, its page is `404`, and no room names it |

Progress and "needs you" count only the members you see. A member you cannot read keeps its place in
the order, as a count in its step, so the steps have the same numbers for everyone. An admin sees every
project in full.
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

A labelled issue below another umbrella is its own project: it shows as one card in its parent and
keeps its own members. Members in a repository the factory does not serve are counted, not
listed. When GitHub cannot be read, the page keeps the last answer and says how old it is.

## What a project is not

- **Not a GitHub Project.** GitHub's Projects are boards and tables over issues. A maku project is
  a sub-issue tree with the factory's view of it; the two do not read each other.
- **Not a way in.** The trigger label on an umbrella is refused with a comment that points at its
  sub-issues.

Work can also be filed straight into a project: a handoff that names one has its issues added
under the umbrella when they are filed
([File work into a project]({{< relref "/docs/use/repositories/projects.md#file-work-into-a-project" >}})).
Naming a project changes where the issue is listed, never whether or how its task runs.

To make one, see [Group work in a project]({{< relref "/docs/use/repositories/projects.md" >}}).
