---
title: "Group work in a project"
linkTitle: "Projects"
weight: 60
diataxis: how-to
aliases:
  - /docs/use/repositories/multi-repository/
  - /docs/concepts/multi-repository/
  - /docs/guide/multi-repository/
  - /docs/multi-repository/
description: "Make a maku project from a GitHub umbrella issue, add sub-issues or file new work into it, start them all at once up to an amount, and follow the whole feature on one page."
---

A project shows one feature on one page: every issue under a GitHub umbrella issue, step by step,
with the task that works on each. One **Start** there runs them in order, up to an amount. For what a
project is and who may see it, read [Projects]({{< relref "/docs/concepts/projects.md" >}}).

![Projects. Umbrella issue, labelled maku/project; #413 API; #414 docs; #88 UI; #89 UI tests; Task and room; Project page: progress, needs you, cost; Umbrella issue, labelled maku/project to #413 API: sub-issue; Umbrella issue, labelled maku/project to #414 docs: sub-issue; Umbrella issue, labelled maku/project to #88 UI: sub-issue, other repo, same owner; and 4 more](/images/diagrams/docs-use-repositories-projects-projects.svg)

## Before you start

- Your operator turned the feature on: `projects.label` in the factory's configuration and
  `human.projects.enabled` on the broker
  ([configuration]({{< relref "/docs/reference/config.md#broker-fields" >}})). The umbrella chart
  sets both from `global.projects.label`. The examples below use the label `maku/project`.
- You can label issues in a repository the factory serves.
- The web UI shows **Projects** in its header. If not, the feature is off.

## 1. Label the umbrella issue

Put the project label on the issue that describes the feature:

```bash
gh issue edit 412 --repo acme/platform --add-label maku/project
```

Within a minute the project appears on `/projects`, with no member yet.

## 2. Add sub-issues, and their order

Add each piece of work as a sub-issue of the umbrella, on GitHub
([adding sub-issues](https://docs.github.com/en/issues/tracking-your-work-with-issues/using-issues/adding-sub-issues)).
A sub-issue may sit in another repository of the same owner, and may have sub-issues of its own:
every issue below the umbrella is a member, eight levels deep at most. A factory follows up to 20
open projects, 100 members each.

Then say what waits for what: on the issue's page, **Relationships**, then **Mark as blocked by**, or
with `gh` 2.94 or later:

```bash
gh issue edit 414 --repo acme/platform --add-blocked-by 413
```

The links set the steps you read, and the order in which a Start runs them.

## 3. Start the project {#start}

Membership starts nothing. Open **Projects**, then the project, and press **Start 7 issues, up to
$35.70**. Each one starts once the issues it waits for are done, and together they cost at most that
amount. The button covers the repositories where you may start tasks; the page says who can start the
rest.

Maku comments on the umbrella who started what, then puts the trigger label on each issue. The first
tasks appear within a few minutes.

To run one issue by itself, put the trigger label on it. It starts at once, whatever blocks it, and
outside the amount:

```bash
gh issue edit 413 --repo acme/platform --add-label factory/ready
```

Do not put it on the umbrella: the factory removes it there.

## 4. Follow it, and decide what comes next

{{< themed-img light="/images/web-ui/project-detail-1280-light.png" dark="/images/web-ui/project-detail-1280-dark.png" width="1280" height="886" alt="A cross-repository project page: progress and budget bar, Pause project button, a Needs you pull request card, and step-ordered issue cards across two repositories." >}}

On the project's page ([web UI]({{< relref "/docs/use/interfaces/web-ui.md#projects" >}})):

- The first line gives the progress (finished members over those you see) and what is spent of the
  amount, or the cost so far before a Start. What needs you comes next, each with its button.
- Then the steps: a finished one on one line, the others as cards that open the room and say
  [where each issue stands]({{< relref "/docs/concepts/projects.md#the-order-of-the-steps" >}}).
- Between two repositories, [the release that comes first]({{< relref "/docs/concepts/projects.md#between-two-repositories" >}}),
  and whether it waits for you.
- **Last synced** says when the factory last read the project from GitHub, and a line warns you
  when it has stopped.
- A line under the steps counts what is not listed: members you cannot read, members in
  repositories the factory does not serve, and members past the first 100.

| You want to | Press |
|---|---|
| Hold back what has not started | **Pause project**, then **Resume project**. Running tasks go on |
| Start the issues added since | **Start** under **Not started**, for an amount of their own |
| Go on once the amount is used up | **Add $15.30**: what the waiting issues could still cost |
| End it there | **Stop here**. Running tasks finish, and what was left of the amount is gone |

Except for **Start**, these take the right to start tasks in the umbrella's repository.

In the room list, a room's row names its project, and `/?project=<id>` keeps one project's rooms.

From a terminal or your coding agent:

| You want | Terminal | Coding agent |
|---|---|---|
| The projects you can see | `maku projects` (`--closed` adds the closed ones) | `project` with no arguments (or `{closed: true}`) |
| One project's steps, what needs you and what each issue waits for | `maku project acme/platform#412` | `project` with `project: "acme/platform#412"` |
| Follow live across the project's open rooms | `maku watch --project acme/platform#412` | `wait` with `project: "acme/platform#412"` (watches up to 20 open tasks, including teammates', and wakes on needs, PRs, endings or `@mentions`) |
| Follow or unfollow the project | `maku follow acme/platform#412` · `maku unfollow acme/platform#412` | — |
| A project's rooms (or followed rooms) | `maku rooms --project acme/platform#412` · `maku rooms --following` | `rooms_list` with `project` (includes `By @login` and `following`) |
| What needs you or your team in it | `maku needs --project acme/platform#412` (`--team` adds teammate blockers) | `inbox` with `project` (and `scope: "team"` for teammate blockers) |

## 5. Close it

Close the umbrella issue on GitHub when the feature is done. Nothing new starts, and the project moves
under the **Closed** toggle of the index for 30 days. Removing the project label instead removes the
project at once, with its Starts: running tasks go on, and those still waiting end.

## File work into a project {#file-work-into-a-project}

Step 2 adds an existing issue. Name the project at handoff to file under the umbrella and start it
in one go, by id (`maku projects` lists it), by umbrella issue as `owner/name#N`, or by its URL.

| From | How |
|---|---|
| A coding agent | Ask it to hand the work to Maku "in the project `acme/platform#412`". It calls `handoff` with `project`, and `start` files the issues for your linked GitHub login |
| The web UI | Open the project and choose **New task**. The form opens with a `Project:` line; **Remove** drops it. You start the plan on [its own page]({{< relref "/docs/use/workflow/plans-and-splits.md#plan-in-a-project" >}}) |
| A terminal | `maku start --project acme/platform#412 "fix the dead install link"` |

One handoff holds up to 20 issues, in several repositories of one GitHub owner. Ask for a new project
when there is none yet: its umbrella issue is filed in the handoff's own repository. Before anything is
filed you see the plan by step, with each issue's repository, workflow and amount. One press then files
every issue, links it under the umbrella with what it waits for, and starts those of the repositories
where you may start tasks. The others wait for someone who may.

You need write access on GitHub to each of these repositories and to the umbrella issue's.

| Refusal | What to do |
|---|---|
| `project_unknown` | No project has that name, or you may not see it. Check it with `maku projects`, or ask for read access |
| `project_closed` | Reopen the umbrella issue on GitHub |
| `project_read_only` | Ask for write access to the umbrella issue's repository |
| `project_other_owner` | Name a project of the same GitHub owner as the work |
| `projects_off` | Ask your operator for `projects.label` |
| `project_unavailable` | Try again. With a broker in local mode, file without a project |

### When an issue is filed but not linked

Press Start again: Maku adds what is missing, and starts nothing before it is linked. Where the factory
has no model prices, each issue starts as it is filed, and one may say `project_link_failed`. Add it by
hand: open the umbrella issue, choose **Create sub-issue**, then **Add existing issue**.
