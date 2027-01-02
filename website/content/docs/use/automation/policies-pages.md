---
title: "The Policies pages"
linkTitle: "Policies pages"
weight: 15
diataxis: how-to
description: "Read what each merge policy decided on the Policies pages, check and backtest a binding change, see how close each policy is to going live, promote one, and save approval rules in Approval memory."
aliases:
  - /docs/use/policies-pages/
---

**Repositories** in the header is where repository maintainers and reviewers see what the merge gate
decided and why, prepare policy changes, inspect run skills, and act on repository suggestions. The pages write nothing on their own: each editor
answers with the file to commit, and promotion opens a pull request a maintainer merges. What a
policy is: [Merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}}).

| Tab | Page | Use it to |
|---|---|---|
| **Repositories** | `/policies` | See, per repository, what merged, how close each policy is to going live, and what comes next |
| | `/policies/<owner>/<name>` | Read one repository's policies, decisions, bindings editor, run skills, and suggestions (five tabs) |
| | `/policies/policies/<name>` | Read one reusable policy and who uses it |
| **Approval memory** | `/policies/approval-memory` | Save, preview, renew and revoke approval rules |

Anyone who can read a repository on GitHub reads its pages. Checking, promoting and approval rules
need write access to it.

## All repositories {#repositories}

{{< themed-img light="/images/web-ui/merge-policies-1280-light.png" dark="/images/web-ui/merge-policies-1280-dark.png" width="1280" height="1748" alt="The Policies page: per repository, its live and shadow policies, pull requests merged on their own and after approval, and the next step, above the policy catalog." >}}

One row per repository: its live and shadow policies, the pull requests merged on their own and after
a maintainer approved over the last 30 days, and the next step of the policy closest to going live.
The closest comes first; a repository that cannot be read comes last, with **Retry**. Rows fill in one
by one, so a slow repository holds nothing up.

### Evidence {#evidence}

Open a row to see its policies, the closest to going live first:

| Column | Says |
|---|---|
| Agreed | Decisions you agreed with, against how many it needs (`4 of 20`); for a live policy, what it merged |
| Wrong calls | Decisions found wrong, which restart the count |
| Rollback drill | Whether undoing a merge was tried |
| Next step | The first thing missing, or **Eligible: promote it to live** |

Policies with nothing counted fold under **No evidence yet**. A policy's name leads to it on its
repository's page, with the rest of its numbers.

Search by repository or policy, or show only **Eligible**, **Shadow** or **Live** policies. Both choices
stay in the address, so you can share what you see; `/` focuses the search. The old
`/policies/evidence` address leads here. The catalog below lists each reusable policy by what it allows
and how many repositories use it.

## One repository {#repository}

{{< themed-img light="/images/web-ui/policy-repository-1280-light.png" dark="/images/web-ui/policy-repository-1280-dark.png" width="1280" height="971" alt="One repository's page on its Policies tab, beside Decisions, Edit, Skills and Suggestions: each policy in plain words with its mode, progress and next step." >}}

The page opens on one line, **Connected and valid**, or on each problem in words. Then up to five tabs, each
with its own address:

| Tab | Address | Shows |
|---|---|---|
| **Policies** | `/policies/<owner>/<name>` | One row per policy, the closest to going live first: what it merges without you, its mode, its progress and its next step. Open one for what checks the meaning of a change, what blocks its promotion, its raw file patterns and **How sure is this?**. Under the rows, once for the repository: its **Workflows** (where the default comes from, then each one), its **Protected paths**, the factory's guardrails |
| **Decisions** | `?tab=decisions` | One row per recent pull request, ten at a time: its latest outcome, the policy, the deciding criterion with the files and lines it measured, and its age, with its earlier decisions folded. A decision that waited for a person offers **Create approval rule** |
| **Edit** | `?tab=edit` | First, what saving does here; then the bindings editor |
| **Skills** | `?tab=skills` | The default branch's [run skills]({{< relref "/docs/use/learning/skills.md#see-and-stop-run-skills" >}}), their offered/loaded counts, 30-day outcome lines, and maintainer **Stop** / **Resume** controls |
| **Suggestions** | `?tab=suggestions` | What Maku suggests for the whole repository: repeated-problem fixes, day-one setup checks, skill suggestions, and upkeep routines, with 90-day repository-wide dismissals for maintainers ([Recommendations]({{< relref "/docs/use/recommendations.md#repository-suggestions" >}})) |

{{< themed-img light="/images/web-ui/suggestions-1280-light.png" dark="/images/web-ui/suggestions-1280-dark.png" width="1280" height="916" alt="One repository's Suggestions tab: repeated problems, setup checks, skill suggestions, and upkeep routines, each with its action and Dismiss button." >}}

A link to one policy, `#class-<policy>`, opens its row. A command to run names your repository and has a
**Copy** button.

Where bindings live in the cluster, saving gives you YAML to commit: Maku opens no pull request. A
maintainer sets each binding **Off**, **Shadow** or **Live** and its fields. **Check** resolves each
binding, or names the field and reason it is refused, and gives the `repository-<name>.yaml` to commit.
**Backtest the last 30 days** lists each pull request whose decision would change, before and after.

Where the repository keeps its policies in `.github/maku.yaml`, there is no editor: change the file by
pull request and check it with `maku repo lint --base main` or `maku policy diff`.

## One policy {#policy}

`/policies/policies/<name>` opens with the factory's sentence about the policy, then **Meaning
checked by** (and how to add a signal when nothing does), the fields the form does not edit, and
**Repositories using it**. Its editor starts from shipped presets, offers **Show the YAML**, and
backtests against a repository you pick. Each field carries one help line naming the reason code it
causes, such as `file_protected` or `patch_too_large`.

## Promote a policy {#promote}

Once a policy is eligible, a maintainer opens it on its repository's page and presses **Promote to
live**. Where the repository keeps its policies in its own
file, the factory opens a one-line pull request on the repository itself; merge it unchanged. Where
your platform points the factory at the repository's manifest, it opens a one-line `mode: live` pull
request there. Either way the policy's row links it; with neither, the row shows the change and the
`gh pr create` command. Thresholds:
[Promotion]({{< relref "/docs/reference/merge-policies.md#promotion-shadow-to-live" >}}).

## Approval memory {#approval-memory}

{{< themed-img light="/images/web-ui/approval-memory-1280-light.png" dark="/images/web-ui/approval-memory-1280-dark.png" width="1280" height="800" alt="The Approval memory tab before any rule is saved: what a rule covers, and where to start one from a decision." >}}

When a live policy sends a pull request to you only because it touched files that need approval
(`approval_required`), you can teach the gate to accept that kind of change next time:

1. Open **Create approval rule** on the decision: the **Approval memory** tab lists those of the last 30
   days, and the repository's **Decisions** tab has the same link. The form arrives filled in with the
   policy and the files that waited.
2. Press **Preview rule**: it shows the exact files it would accept, the future pull requests it would
   match, what stays outside it, its expiry and how to revoke it.
3. Press **Save rule**. It saves the rule and merges *nothing*: approve this pull request's
   head as usual. Later pull requests that touch only those files, under the same policy, merge
   without asking.

Without a live policy there is nothing to remember: the tab names the policy closest to going live.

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
