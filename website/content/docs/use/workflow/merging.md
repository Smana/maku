---
title: "7. Merging"
linkTitle: "7. Merging"
weight: 70
diataxis: how-to
description: "How the merge gate decides, why a pull request comes to you, approving the exact head with maku approve, approval reuse, what the pull request carries (body, Evidence comment, maku/config), how each merge is recorded, and undoing one."
aliases:
  - /docs/guide/merging/
---

By the end of this chapter you will know why a pull request is waiting for you, what to do about
it, and how to make sure the commit that merges is the one you read.

**The short version:** approve the pull request once the implementer has stopped, and the merger
merges the commit you approved two to three minutes later. No agent merges its own work. This needs
`merge.approveToMerge: true`, which a new install has; without it, approve and merge on GitHub
yourself.

## How a pull request gets merged {#flow}

![How a pull request gets merged. Agent pushes a head; Reviewer verdict, on that head; CI green?; CI fix run, or rebase run; A live merge policy, holds on this head?; Merged by the policy; Hand-off to a maintainer; Merged by the merger; A maintainer merges by hand; Watched: revert on red; CI green? to CI fix run, or rebase run: red; and 6 more](/images/diagrams/docs-use-workflow-merging-how-a-pull-request-gets-merged.svg)

## Live and shadow {#live-and-shadow}

A pull request merges with no human only when its [merge policy]({{< relref "/docs/use/workflow/writing-a-good-task.md#classes" >}})
is **live** and every check holds on the current head: CI is green, the reviewer approved that
head, the diff stays inside the policy's limits, and the policy's daily cap is not reached. A
**shadow** policy runs the same checks, records what it *would* have done, and hands the pull
request to you. Most changes match no live policy and come to you: that is the default, not a
failure. The words the gate uses (holds, agreed, signal-checked, quiet):
[Merge policies]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}}).

## Why a pull request comes to you {#why-a-human}

The hand-off comment carries a reason. The ones you will meet:

| Reason | What it means | What you do |
|---|---|---|
| `no_policy_matched` | No merge policy covers this diff | Review it; approve to merge, or request changes |
| `reviewer_verdict_missing` | A policy covers it, but no reviewer agent read it | Review it; approve to merge, or request changes |
| `shadow_would_arm` | A shadow policy would have merged it | Review it; approve if the gate was right |
| `policy_pending` | policy-bot, where you run it, waits for a maintainer | Approve the current commit |
| `approval_stale` | Your approval was of an older commit, or came while an agent was pushing | Approve again, on the current head |
| `approval_required` | The diff touches files that always need a maintainer | Review those files, then approve |
| `auto_merge_cap`, `class_paused` | A live policy hit its daily cap, or its breaker paused it | Approve, or wait for tomorrow's cap |
| `not_mergeable` | GitHub will not merge it as it stands, and no rebase run is left | Read GitHub's reason and resolve it |
| `skill_security` | The skill security scan found a high finding, or could not run | Push a fix, or `/factory skill-override <40-hex-sha> <why>` ([scan]({{< relref "/docs/use/learning/skill-security-scan.md" >}})) |
| `skill_path`, `gate_path`, `human_commit_in_pr` | A run skill, a protected gate file, or a person's own commit on the agent's branch | Read it; a maintainer with the ruleset bypass merges it by hand. An approval does not merge these |

A pull request that conflicts with main does not come to you first: the factory starts a rebase
run, counted as one of the task's CI fix runs. When a CI check fails, a run reads its failed GitHub
Actions job logs through `forge_read` so it can diagnose failures without direct access to GitHub's
log storage. Every reason: [Merge policies reference › Reasons]({{< relref "/docs/reference/merge-policies.md#reasons" >}}).

## Approve the exact head {#approve-the-exact-head}

GitHub attaches an approval to whatever commit is newest when it arrives. If an agent pushes while
you read, a careless approval can approve a commit you never saw.

```bash
maku approve <room>
```

`maku approve` shows the pull request's head and its evidence, asks you to confirm that exact commit,
posts the approval with your own `gh` login, and follows the task until it prints `merged` or the
reason it cannot merge. The factory reads your approval at once: if the reviewer is still running on
that head, it stops it to save its spend (`approved_early`).

The merge itself waits until your approval is two minutes old (`approval_settling`). GitHub records a
push a little after it lands, and by then the gate can see every commit you could have approved.

Or approve on GitHub's page, which shows the commit you approve, or name the commit with `gh`:

```bash
gh api repos/<owner>/<repo>/pulls/<number>/reviews -f commit_id=<sha> -f event=APPROVE
```

### When your approval carries to a new head {#approval-reuse}

An agent push after your approval normally makes it stale. A repository can let it carry instead
(`merge.approvalReuse`, off by default): only to a descendant head the task's own runs pushed, that
touches no gate, skill, steering or protected file, stays under a line cap, and either changes only
files the pull request already changed or is a CI fix inside allowed paths. You can approve while CI
is still red or pending, or while the reviewer is still asking for changes: the approval holds for
the fix or the revision that follows. CI, the reviewer and the
policy are checked again on the new head. Anything else reads `approval_stale`. The rules:
[Approval reuse]({{< relref "/docs/reference/merge-policies.md#approval-reuse-mergeapprovalreuse" >}}).

## What the pull request carries {#evidence-comment}

| Part | What it tells you |
|---|---|
| **The body** | Four headings: **What changed**, **Why**, **How it was verified** (the commands run, and what could not run) and **What was left out**. Where the factory publishes the pull request, **Try it** adds the `maku checkout` line and the room's link |
| **The reviewer's comment** | `Agent review: approved` or changes requested, naming the commit it checked, a `Look first:` line naming the highest-risk file or function (also shown on the room's Needs-you card), a `Not asked for:` line when the diff goes beyond the task, and screenshot links when there are any |
| **The Evidence comment** | One comment per head, kept in sync: the sandbox check steps, their time and the CI check each stands for, plus screenshot counts linking to the room. Evidence, not a gate |
| **`maku/merge-gate`** | The gate's decision on this head |
| **`maku/config`** | Whether the factory's own files still parse: `.github/maku.yaml`, `.github/agent-checks.yaml`, steering notes, upkeep prompts. Posted when the diff touches one (or on every head, so a ruleset can require it); a failure comments the file and line |
| **`maku/skill-scan`** | The [skill security scan]({{< relref "/docs/use/learning/skill-security-scan.md" >}}), on pull requests that change `.agents/skills/` |

**A stopped run's pull request.** A run that hit its cap, stalled or missed its acceptance check
but left an open pull request still goes to the reviewer, when every commit and push on it is the
factory's own. Otherwise it waits for a maintainer.

## How each merge is recorded {#merge-paths}

The task records how its pull request merged:

| Path | Means |
|---|---|
| `auto` | A live policy merged it |
| `approved` | The merger merged it on a maintainer's approval of that head |
| `human` | A person merged a head a maintainer approved |
| `by_hand` | A person merged a change the gate never merges (a skill, a gate file) |
| `bypass` | A person merged a head no maintainer approved |

`maku stages --repository owner/name` reports merges by path, and what unmerged work cost.

## The merge policy in the room {#merge-policy}

The room's **Run setup** holds a **Merge policy** fold: the task's policy and its mode (`live`,
`shadow` or `disabled`), its conditions, what it takes to merge and, once there is one, the gate's
decision. The Now band repeats the mode and who merges. Policies change by pull request; the
**Repositories** pages show their evidence ([The Policies pages]({{< relref "/docs/use/automation/policies-pages.md" >}})).

## Undo a merge {#revert}

Label a pull request the factory merged on its own `factory/revert`, within 7 days. The factory opens
a pull request that undoes it, and the policy's breaker counts the revert. A merge you approved, you
revert by hand, as usual.

**Next:** [chapter 8]({{< relref "/docs/use/workflow/when-things-go-wrong.md" >}}) covers troubleshooting and recovery.
