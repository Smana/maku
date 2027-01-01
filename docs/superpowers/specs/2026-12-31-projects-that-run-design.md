# Projects that run: design

**Status:** decided with the owner (grilling session, 2026-12-31); not built. Starts on 1 April 2027, or earlier if an outside user asks. Rows
marked "proposed" were not asked: check them.
**Scope:** `internal/factory/project`, `internal/factory/reconciler`, `internal/factory/forge`, `internal/factory/fence`, `internal/factory/api`,
`api/factory/v1alpha1` (`Project` and `Task` status), `internal/projectview`, `internal/humanapi` (handoff, project routes), `web/src` (project page,
New task form), the `maku` CLI and MCP tools.
**Builds on:** [workflow fixes and settings](2026-12-31-workflow-fixes-and-settings-design.md), which ships first: rooms for waiting tasks, one filing
per plan, no more coordination. And [projects](2026-12-16-projects-design.md), whose rule "it never orders, gates, budgets, plans or starts work" this
design ends.
**Not here:** a model that decides what comes next, releases made by Maku, one agent working in two repositories.

Facts are as of `f206a52d`, 2026-12-31.

## In short

You approve a plan once. Maku then starts each issue when what it waits for is done, in whichever repository it lives, until everything is done
or the amount you approved is used up. The project page says, for every issue, what it waits for.

<img src="assets/2026-12-31-workflows-and-projects/project-by-step.png" alt="A project page read by step: one issue to approve on top, a finished step folded to one line, two issues running, then the issues that wait for them, a step that says you release maku, two issues in ai-native-ref, a second release and a last issue in cloud-native-ref. The header shows $9.55 of $35.70." width="720">

## How it goes, on a real case

1. You plan a feature in your coding agent: four issues in `maku`, two in `ai-native-ref`, one in `cloud-native-ref`. It sends them in one handoff.
2. One page shows them by step, with "up to $35.70". You press **Start**.
3. Maku creates the umbrella issue, the seven issues and the links between them. It starts the first one.
4. You review and merge. The next ones start.
5. The page says "Release maku: 2 issues wait for it". You push the tag. Once its images are published, the two `ai-native-ref` issues start. Each
   agent is told what changed, and in which version.
6. You release `ai-native-ref`. The last issue starts.

## Evidence

| Fact | Where |
|---|---|
| "Blocked by" links work between repositories of one owner. One query returns a project of two levels with its links, for 1 of GitHub's 5,000 points an hour | Read on 2026-12-31: `devantler-tech/platform#8657` waits for `devantler-tech/ksail#9259`; `devantler-tech/business-site#2214` has 11 sub-issues |
| GitHub can count a blocker without listing it | 6 of 600 recently updated public issues that have blockers |
| A `maku` release takes 24 to 29 minutes from the tag to the last image, and its jobs are checks on the tagged commit | The last eight runs of `release.yaml`; the checks of `v0.67.0` |
| GitHub says whether a tag contains a change | #1210: not in `v0.67.0-rc.1`, in `v0.67.0` |
| Past the daily limit, a task is refused, not delayed | `admit`, `internal/factory/reconciler/reconciler.go:1294` |
| Features already go from `maku` to the platform by hand | In December, 40 merged pull requests in `ai-native-ref` named Maku in their title. Many only move a version |
| **Not tested:** Maku's GitHub App creating a link between two repositories | Phase 0 |

## Decisions

| # | Decision | From |
|---|---|---|
| PJ1 | **A project starts its issues by a fixed rule**: an issue starts when everything that blocks it is done. No model decides | Q2 |
| PJ2 | **The order is GitHub's "blocked by" links.** You can change it there at any time | Q15 |
| PJ3 | **Inside a repository, merged is enough. Between two, released is**, for a repository that says it publishes releases. Release candidates count | Q3 |
| PJ4 | **Your coding agent writes the plan, in one handoff**, and you approve it on one page. A plan written by hand on GitHub runs too | Q4 |
| PJ5 | **When an issue fails, only what depends on it waits** | Q5 |
| PJ6 | **The amount you approve is the project's limit.** Step-ups and retries count in it | Q6 |
| PJ7 | **The page reads by step**, releases included | Q7 |
| PJ8 | **The next agent gets a short handover.** From a private repository to a public one, only the version passes | Q13 |
| PJ9 | **An issue added after Start needs its own Start** | Q15 |
| PJ10 | **Past the daily limit, issues wait for the next day** | Q15 |
| PJ11 | **A plan holds up to 20 issues** | Q15 |
| PJ12 | **The first real use is from `maku` to the platform** | Q1 |
| PJ13 | **Start covers the repositories where you may start tasks.** The other issues wait for someone who may | Proposed |
| PJ14 | **A project never changes how a repository merges** | Proposed |
| PJ15 | **An edited issue runs with its new text when the last editor may start tasks there.** Otherwise the page asks | Proposed |

PJ1, PJ4 and PJ6 replace decisions 6 and 12 of the [projects design](2026-12-16-projects-design.md). Its decision 14 stays: the start label on an
issue is the only way in.

## When an issue starts

```mermaid
flowchart LR
  start["You press Start"] --> label["Every approved issue<br/>gets the start label"]
  label --> wait{"Everything it<br/>waits for is done?"}
  wait -->|no| page["The page says what<br/>it waits for"] --> wait
  wait -->|yes| run["Its task runs, in<br/>its own repository"]
  run --> pr["Pull request:<br/>the repository's own rules"]
  pr -->|merged, or released| wait2["What waited<br/>for it starts"]
```

An issue starts when every row below holds. The page shows the first one that does not.

| Checked in this order | The page says |
|---|---|
| Someone pressed Start for it | "Not started", with the button |
| The project is not paused | "Paused by @sam" |
| The links make no circle | "#12 and #14 wait for each other" |
| Maku sees every blocker | "Waits for an issue Maku can't see" |
| Every blocker is done | "Waits for #1232 and #1233", or "Waits for a maku release with #1232" |
| The amount left covers one run | "$1.20 of $35.70 left" |
| Today's task limit is not reached | "Starts tomorrow: today's 30 tasks are used" |
| Today's budget is not spent | "Starts tomorrow: today's budget is spent" (`waiting_daily_budget`) |
| The issue was not edited since approval | "Issue changed after approval" (`issue_edited`) |
| A place is free | "Next in line" |

**Start anyway** is offered on every row from the circle to the blockers, in the issue's room: one click from its card, so the page itself
keeps one strong button at a time. A room, its comments and its Slack thread never name an issue of another repository: they say "an
issue in another repository", because not everybody who reads the room may read that one. The project's page and its card in Slack do name it, to
someone who may read it: the broker filters each for its reader, and the card for its channel.

A blocker is done when:

| The blocker is in | It is done once |
|---|---|
| The same repository | Merged, or closed as completed by anyone, and not reverted since. Not once it is reopened and a new task works on it |
| Another repository that publishes releases | A version contains its merge, and that version's checks have passed |
| Another repository that does not | Same as in the same repository |
| A repository Maku does not serve | Closed as completed, if Maku can read it |

Today's rules for a dropped or reverted blocker apply (the [fixes](2026-12-31-workflow-fixes-and-settings-design.md), part 2). The project page asks once
for everything behind a dropped issue.

## Releases

```yaml
# .github/maku.yaml, in the repository that publishes
releases: "v*"
```

- **A version counts once its checks have passed for five minutes**, so an agent never looks for an image that is not published yet. The tag is on a
  commit of `main` whose own checks have passed already, and the release's begin some seconds later: without the delay, it would count too early.
- **The merger App reads tags and checks**, so nothing new is asked of GitHub. A factory without a merger App cannot see a version: the page says so, and
  you start what waits from its room.
- A failed check says so, in **Needs you** too: "maku v0.68.0-rc.1: cli failed", with a link to its runs. Rerun it, push another tag, or start anyway.
- An issue closed without a pull request is in the first version tagged after it closed.
- When everything a release gathers has merged, **Needs you** says "Release maku: 2 issues wait for it". You still make the release yourself.
- Maku reads tags, not GitHub releases: `ai-native-ref`'s newest release is v4.1.22, its newest tag v4.7.3.

## The amount

- **Start records who, when, which issues and how much**, in the project's status and as a comment on the umbrella issue. A later Start, for issues
  added since or by someone else for their repositories, adds its own amount.
- A task's cap is the lower of its workflow's ceiling and what the project has left. A running task counts at its full cap until it ends, so
  issues running side by side cannot pass the limit together.
- When it is used up, running work finishes, nothing new starts, and **Needs you** offers two buttons: "Add $15.30" (what the approved issues that have not begun running could still cost) and "Stop here". After "Stop here", what was left is gone: a later Start brings its own amount.
- The daily limits still apply. A waiting task counts on the day it starts, not on the day you pressed Start.
- If the cluster is rebuilt, the record is gone: the project asks for one new Start.

## The handover

When an issue starts, its agent is told about each blocker that was just done:

> This task waited for Smana/maku#1232, "Count cache reads in the run meter". It was merged in pull request #1240 and is in v0.68.0-rc.1.
> Its description (first 2,000 characters) and its changed files (first 50) follow.

It is given as untrusted text, like an issue. If the source is private and the target public, only the version is given. Each agent still works in one
repository.

## One handoff for several repositories

`handoff` accepts a repository for each issue, up to 20 issues, and a new or existing project. The approval page is the project page before it runs:
the same steps, with each issue's repository, workflow and amount, and "You release maku" where a release is needed. Opening an issue shows its text
and lets you change its workflow.

Start creates the umbrella, the issues, their sub-issue links and their "blocked by" links. Then it records the Start, and the factory puts the start
labels on. If GitHub fails halfway, pressing it again creates only what is missing. The hidden marker that orders today's plans stays readable.

## The page

- **An issue's step** is one more than the highest step among its blockers. A release sits between what it gathers and what waits for it.
- **On top:** what needs you, the amount used, and **Pause project**. A pause stops new starts, not running work. Closing the umbrella issue does the same.
  Anyone who may start tasks in the umbrella's repository can pause, add an amount or stop.
- **Finished steps** fold to one line. On a phone the page is one column (checked at 390 px).
- **Issues added later** sit under "Not started", with one button for all of them and its amount.
- `maku project <id>` and the coding agent's `project` tool say the same thing, in the same order.

## Phases

One plan each, and two for phases 2 and 4: the second one makes the page. Each phase is useful alone.

| Phase | What you get | Done when |
|---|---|---|
| [0](../plans/2026-12-31-projects-that-run-phase0-app-links-plan.md) | An answer: can the App link two issues in two repositories? | Tried on two test repositories. If not, your coding agent creates the links with your account, and phase 4 says so |
| [1](../plans/2026-12-31-projects-that-run-phase1-page-by-step-plan.md) | The page by step, with every reason that needs no Start. Nothing starts yet | A project written by hand on GitHub shows its steps, across two repositories |
| [2, the factory](../plans/2026-12-31-projects-that-run-phase2-start-and-amount-plan.md) and [2, the page](../plans/2026-12-31-projects-that-run-phase2-on-the-page-plan.md) | Start, the amount, pause | A project of five issues in one repository runs from one Start |
| [3](../plans/2026-12-31-projects-that-run-phase3-releases-plan.md) | Releases and the handover | One real feature goes from `maku` to `ai-native-ref` |
| [4, the handoff](../plans/2026-12-31-projects-that-run-phase4-one-handoff-plan.md) and [4, the page](../plans/2026-12-31-projects-that-run-phase4-approval-page-plan.md) | One handoff for several repositories | One real feature goes from your coding agent to `cloud-native-ref` with one Start |

## Risks

| Risk | Answer |
|---|---|
| A wrong plan spends the whole amount | Every pull request still waits for its repository's rules. Pause stops the rest |
| A blocker is hidden from Maku, and its issue starts too early | Maku compares GitHub's count with what it can read, and waits when they differ, even once that blocker is closed. You start the issue from its room |
| Text from one private repository reaches another | Only between repositories this Maku serves, for one owner. The docs say so |
| A task already running when its blocker is reverted | It keeps running. The project page shows that the blocker's change was reverted, and you decide |

## Left out

- **A coordinator model.** Nine of the 20 tools reviewed have one. It costs more and can get the order wrong.
- **Making the release, or merging without the repository's rules.**
- **Read access to a second repository.** It would give one run access to two.
- **Splitting an issue of a project into parts.** Each part has a cap of its own, outside the amount you approved. Write two issues instead.
- **Projects across owners.** Links between them were not checked.
