---
title: "Projects"
weight: 65
description: "A maku project groups the tasks of one feature under a GitHub umbrella issue: what it mirrors, what one Start runs and for how much, who may see what, its limits, and what it is not."
diataxis: explanation
---

A **maku project** is one GitHub issue, the **umbrella**, and every issue below it in GitHub's
sub-issue tree. GitHub stays the source of truth for the project's name, its members and whether
it is open. Maku mirrors that tree, joins each member to the task that works on it, and shows the
whole feature on one page, step by step: what is done, what needs you, what waits for what, which
pull requests are open and what it has cost.

A project starts nothing by itself. Someone who may start tasks presses **Start** on its page, for an
amount. Maku then begins each issue once what it waits for is done, until they are all done or the
amount is used up. No model decides what comes next.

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

On the umbrella, Maku writes only a comment for each Start and each amount added: who, which issues and
how much. Closing the issue on GitHub closes the project, and nothing new starts; reopening it brings the
project back.

## The order of the steps {#the-order-of-the-steps}

The order is GitHub's: the **blocked by** links between the issues. A member that nothing blocks is in
step 1. Any other member comes one step after the last of those that block it, and after the release
[between them](#between-two-repositories) when there is one. The web page,
`maku project` and a coding agent's `project` tool read the same order.

What blocks a member is done once its work is merged, or once its issue is closed as completed. An
issue closed for another reason still holds what comes after it, and so does a change reverted since.
An issue in a repository the factory does not serve is done only when it is closed as completed.

A Start follows these links. An issue given the trigger label by hand does not: it runs at once, whatever
blocks it. Only the parts of one split or handoff then wait for each other.

Each issue that is not finished says where it stands. With a task at work, that is the task's status.
Otherwise it is the first of these that holds:

| The page says | What it means, and what to do |
|---|---|
| **A project of its own** | The issue is itself an umbrella: its card opens that project |
| **Its sub-issues do its work** | They are members too. A Start leaves the issue above them out |
| **Not started** | No Start covers it. An issue added after a Start needs one of its own |
| **Paused by @sam** | Nothing new starts until the project is resumed |
| **#12 and #14 wait for each other** | The links make a circle. Remove one |
| **Waits for an issue Maku can't see** | GitHub counts a blocker it does not show to Maku, or one in a repository the factory does not serve is still open. Open the issue on GitHub to see which. Just after a restart, it is one in a repository whose file Maku has not read yet |
| **Waits for an issue you can't see** | It is in a repository your GitHub account cannot read |
| **Waits for #413 and web#88** | They come first. Nothing to do |
| **Waits for #413: its change was reverted** | #413 was merged, then undone. Finish it, or remove the link on GitHub |
| **Waits for #413: it was closed without being done** | #413 was closed as a duplicate, or as not planned. Reopen it, or remove the link |
| **Waits for a web release with #88** | See [below](#between-two-repositories) |
| **$1.20 of $35.70 left** | Too little of the amount for its next run. It goes on once a running task leaves some of its share, or once somebody adds to the amount |
| **Starts tomorrow: today's 30 tasks are used** | The factory's limit for a day. It starts by itself the next day |
| **Starting**, **Next in line** | Its task comes within a few minutes, or waits for a free place. Nothing to do |

To start an issue that waits for another without it, press **Start anyway** in its room.

## Start, and the amount {#start-and-amount}

- **A Start covers the issues in the repositories where you may start tasks.** The others wait for
  someone who may. Each Start brings its own amount: what the workflows of its issues may spend at most.
- **The amount is a limit, not an estimate.** Retries, reviews and deeper runs count in it, and a running
  task counts at its full cap until it ends
  ([a project's amount]({{< relref "/docs/reference/budgets.md#project-amount" >}})).
- **Once it is used up,** running tasks finish and nothing new starts. Whoever may start tasks in the
  umbrella's repository adds what the waiting issues could still cost, or stops the project there.
- **When an issue fails, only what comes after it waits.** The rest goes on.
- **A project never changes how a repository merges.** Every pull request follows its repository's rules.

## Between two repositories {#between-two-repositories}

Inside one repository a merge is enough. Between two, the next issue often needs what the first repository publishes:
an image, a chart, a package. A repository that says in its `.github/maku.yaml` which tags are its releases
(`releases: "v*"`) tells Maku so, and what comes after its issues waits for a version that has their changes.

The page shows each release between the issues it gathers and those that come after it. Once all of the first are
merged and one of the others is started, it asks whoever may push a tag there: **Release web**. Maku makes no release,
and sees the new tag by itself. On the web page, a version's name opens its workflow runs on GitHub:

| The page says | What it means, and what to do |
|---|---|
| **Waits for a web release with #88** | No version has #88 yet |
| **Waits for web v1.4.0: its checks are running** | The version has it. Nothing to do |
| **Waits for web v1.4.0: its checks have just passed** | Another may still start: the version counts after five minutes. Nothing to do |
| **Waits for web v1.4.0: image failed** | The check named `image` failed. Run it again, push another tag, or start the issue anyway from its room |

A release candidate counts as any other version. An issue closed without a pull request is in the first version tagged
after that.

Maku reads the tags and their checks with the App that merges. A factory that has none cannot see a version: the page
says so, and you start what waits for it from its room.

## What the next agent is told {#what-the-next-agent-is-told}

Each agent works in one repository. So when an issue of a project starts, its agent is told what the issues before it
did:

> This task waited for acme/web#88, "Add the export page". It was merged in pull request #91 and is in v1.4.0. Its
> description (first 2,000 characters) and its changed files (first 50) follow.

It is told of each issue done in another repository, and of each one done in its own since the project was started:
what is older is in the code it reads. The texts are cut to the room its brief has, and given as untrusted text, like
an issue's. A title or a description that changed after the merge is left out, unless someone whom that repository
trusts wrote it.

| From | To | What passes |
|---|---|---|
| A public repository | Any | All of it |
| A private repository | A private one of the same owner | All of it |
| A private repository | A public one, or another owner's | The version, and nothing else |

Nothing passes from a repository that this Maku does not serve. An agent's brief is in the room of its task: someone
who may read that repository, and not the private one before it, reads there what that one left.

## Who sees what

A project follows the rule of the room list: what GitHub lets you read is what maku shows you.

| You can read | You see |
|---|---|
| The umbrella's repository and a member's repository | The member, with its room, status, pull requests and cost |
| The umbrella's repository, not a member's | A count of members you cannot see; the project's cost and its amount are withheld, since they would reveal their spend. Whoever may start tasks in the umbrella's repository sees the amount all the same: they decide about it |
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
They start as any handoff does, and spend nothing of the project's amount.

To make one, see [Group work in a project]({{< relref "/docs/use/repositories/projects.md" >}}).
