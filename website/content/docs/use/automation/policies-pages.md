---
title: "The Policies pages"
linkTitle: "Policies pages"
weight: 15
diataxis: how-to
description: "Read what each merge policy decided on the Policies pages, check and backtest a binding change, see each policy's track record on Evidence, promote one to live, and save approval rules in Approval memory."
aliases:
  - /docs/use/policies-pages/
---

**Policies** in the header is where repository maintainers and reviewers see what the merge gate
decided and why, and prepare a change to it. The pages write nothing on their own: each editor
answers with the file to commit, and promotion opens a pull request a maintainer merges. What a
policy is: [Merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}}).

| Tab | Page | Use it to |
|---|---|---|
| **Repositories** | `/policies` | See, per repository, what merged on its own and what waited |
| | `/policies/<owner>/<name>` | Read one repository's policies and decisions; check and backtest a change |
| | `/policies/policies/<name>` | Read one reusable policy and who uses it |
| **Evidence** | `/policies/evidence` | See every policy's track record and what blocks its promotion |
| **Approval memory** | `/policies/approval-memory` | Save, preview, renew and revoke approval rules |

Anyone who can read a repository on GitHub reads its pages. Checking, promoting and approval rules
need write access to it.

## All repositories {#repositories}

{{< themed-img light="/images/web-ui/merge-policies-1280-light.png" dark="/images/web-ui/merge-policies-1280-dark.png" width="1280" height="1141" alt="The Policies Repositories tab: per repository, pull requests merged on their own, shadow decisions that would have merged, decisions that waited, and the policy nearest to live, above the policy catalog." >}}

One row per repository, over the last seven days: pull requests merged on their own, shadow decisions
that would have merged, decisions that waited for a person, and the policy closest to going live. The
counts read `…` until each repository's decisions arrive. The catalog below lists each reusable
policy by what it allows and how many repositories use it. With four rows or more, a filter appears;
`/` focuses it.

## One repository {#repository}

{{< themed-img light="/images/web-ui/policy-repository-1280-light.png" dark="/images/web-ui/policy-repository-1280-dark.png" width="1280" height="1400" alt="One repository's Policies page: each policy card in plain words with its mode, then the recent decisions with the criterion that decided each." >}}

1. **Policies.** One card per policy, in words: what it merges without you, what checks the meaning
   of a change, what is left open. Raw patterns sit behind **Show raw file patterns**, statistics
   under **How sure is this?**, and the **Workflows** row says which workflow the repository runs.
2. **Recent decisions.** Each pull request, its outcome, the policy, the deciding criterion with the
   files and lines it measured, and its age. A decision that waited for a person offers **Create
   approval rule**. Open one for its timeline.
3. **Change a binding** (maintainers, where bindings live in the cluster). The editor sets each
   binding **Off**, **Shadow** or **Live** and its fields. **Check** resolves each binding, or names
   the field and reason it is refused, and gives the `repository-<name>.yaml` to commit. **Backtest
   the last 30 days** lists each pull request whose decision would change, before and after.

Where the repository keeps its policies in `.github/maku.yaml`, the page shows each
binding with no editor: change the file by pull request and check it with `maku repo lint --base main`
or `maku policy diff`. The page reads well at 390 px, tables becoming labelled rows.

## One policy {#policy}

`/policies/policies/<name>` opens with the factory's sentence about the policy, then **Meaning
checked by** (and how to add a signal when nothing does), the fields the form does not edit, and
**Repositories using it**. Its editor starts from shipped presets, offers **Show the YAML**, and
backtests against a repository you pick. Each field carries one help line naming the reason code it
causes, such as `file_protected` or `patch_too_large`.

## Evidence and promotion {#evidence}

{{< themed-img light="/images/web-ui/policy-evidence-1280-light.png" dark="/images/web-ui/policy-evidence-1280-dark.png" width="1280" height="1890" alt="The Evidence tab: one row per policy of every repository with its mode, its track record of agreed decisions, wrong calls and decisions awaiting an outcome, and what blocks its promotion." >}}

One row per policy of every repository you read: its mode, its **Track record** (for example `4 agreed
(20 needed) · 1 wrong call · 2 awaiting outcome · no rollback drill yet`, each part explained on
hover) and **Blocks promotion**: what is still missing, or **Eligible to promote** linking to the
policy's card.

There, a maintainer presses **Promote to live**. Where the repository keeps its policies in its own
file, the factory opens a one-line pull request on the repository itself; merge it unchanged. Where
your platform points the factory at the repository's manifest, it opens a one-line `mode: live` pull
request there. Either way the page links it; with neither, the page shows the change and the
`gh pr create` command. Thresholds:
[Promotion]({{< relref "/docs/reference/merge-policies.md#promotion-shadow-to-live" >}}).

## Approval memory {#approval-memory}

{{< themed-img light="/images/web-ui/approval-memory-1280-light.png" dark="/images/web-ui/approval-memory-1280-dark.png" width="1280" height="800" alt="The Approval memory tab: saved approval rules with their repository, policy, file patterns, status and expiry, searchable, with export." >}}

When a live policy sends a pull request to you only because it touched files that need approval
(`approval_required`), you can teach the gate to accept that kind of change next time:

1. Open **Create approval rule** on the decision, in the repository's **Recent decisions**.
2. Press **Preview rule**: it shows the exact files it would accept, the future pull requests it would
   match, what stays outside it, its expiry and how to revoke it.
3. Press **Merge and create rule**. It saves the rule and merges *nothing*: approve this pull request's
   head as usual. Later pull requests that touch only those files, under the same policy, merge
   without asking.

A rule never bypasses CI, the policy's limits, its daily cap, its breaker, a policy in shadow, or a
change to the policy, which suspends it until a maintainer **reconfirms** it. It lasts 90 days by
default (1 to 365). Any maintainer may **revoke** it at once; a merge it allowed that is later
reverted disables it. **Export** gives every rule as YAML. Details:
[Approval memory]({{< relref "/docs/reference/merge-policies.md#approval-memory" >}}).

## When a policy is demoted {#demoted}

In a repository that keeps its policies in its own file, a pull request that *relaxes* a live policy
(more files, higher caps, a rewritten pattern) does not take effect live: the policy runs in shadow,
and its card and status say `relaxed`. Your platform is alerted. It returns to live when a later edit
restores the version last served live, or a tighter one. A policy raised from shadow by hand was never
served live, so only a promotion takes it there. If you meant the relaxation, **Promote to live** opens a one-line pull
request that annotates the policy's mode line; merge it unchanged and the policy runs live.
Switching it to shadow and back does not lift it. Lowering a mode or narrowing a pattern is a
tightening and applies at once ([what lifts a demotion]({{< relref "/docs/operate/merge-policies.md#demotions" >}})).
