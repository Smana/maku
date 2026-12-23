---
title: The public record
linkTitle: Public record
weight: 86
diataxis: explanation
description: "What Maku's agents wrote, how often its merge policies were right, and what it cost, collected each month from public GitHub data."
---

{{< record "headline" >}}

Maku's claim is that agents earn the right to merge, one type of change at a time. This page is the evidence so far, good or bad. It covers the public repositories that Maku works on, all run by Maku's maintainer.

## By type of change

A type of change starts **in shadow**: Maku writes down what it would have merged, and a person merges. Only after enough agreement does a maintainer promote the type, and only then can Maku merge it alone.

The table answers four different questions. They are never added up.

| Column | Question |
|---|---|
| People agreed with Maku | When a person decided, did they merge exactly what Maku would have merged? A person agrees by merging that exact commit, or by approving it before Maku or Renovate merges it. Merging any later commit counts against, even when the update was only rebased, and so does reverting it afterwards. Where Maku [asked a maintainer]({{< relref "/docs/reference/merge-policies.md#the-audit" >}}) about a live policy's pull request, the answer counts too. Merged unchanged, it agrees. Closed, or merged with another change, it counts against, and is a wrong call. A rebase with the same change can still agree, once Maku has asked again at that commit. |
| Merged without a person, and stayed quiet | When nobody decided, because Maku merged alone or Renovate merged its own update that Maku had judged ready, did the merge stay quiet: no failed check, no revert and no later fix? |
| Wrong calls | On how many pull requests was Maku found wrong? The commit it would have merged was merged, by anyone, and then reverted. Or a maintainer asked for changes on it, or closed or changed an audited one. Or Maku merged it alone, and it broke the main branch or needed a later fix. Or a maintainer reported the merge with `factory/wrong`. |
| Known-bad changes refused | Does Maku's gate refuse changes we know are bad? [The set](https://github.com/Smana/maku/tree/main/internal/factory/reconciler/testdata/knownbad) is public, and runs on every change to Maku |

{{< record "policies" >}}

**At worst** is the highest error rate that these numbers still allow, with 95% confidence. Nine agreements out of nine sound perfect, yet the true rate could be as high as 28%. The figure falls as good merges add up. Under five, the page gives the counts and no percentage.

A policy's own card can show fewer agreements than this table: the factory starts its count again after each wrong call ([what counts]({{< relref "/docs/reference/merge-policies.md#promotion-shadow-to-live" >}})). It counts only decisions made under the policy as it is now or a tighter one, merged within 180 days, and only its configured maintainers' merges and approvals.

**Waiting for a verdict** means that Maku has not yet said what became of the merge, or could not tell. Such a merge is not counted as quiet, and is not part of the rate. A revert, or a later fix once merged, counts against it without waiting for the verdict.

A verdict marked "recovered" on a pull request was read from GitHub after the fact, because no watch had given one. It covers the checks on the main branch and later fixes, and the comment names each other signal that it could not read.

**What this does not prove.** "Agreed" means a person merged or approved that exact commit. It does not prove they read it, and Maku's own verdict was visible to them. A mistake that nobody noticed is not counted.

A **drill** is a merge made to prove that the revert works. It never counts as earned.

## By repository

{{< record "repositories" >}}

## By workflow

A [workflow]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) decides which agents work on a task: `careful` adds a plan and a judge to what `standard` does. This table shows what happened to the tasks that started in each. It cannot say which workflow is better.

{{< record "workflows" >}}

It counts ended tasks that ran at least once, under the workflow they **started** in. A task that failed or spent its budget in `standard` can step up to `careful`: it stays in the `standard` row, with its whole cost and its merge, and the "stepped up" column shows it apart. The workflow is **unknown** for the tasks whose public comments name no starting workflow, and nobody guesses for them.

The median cost covers only the tasks that carry a price, and some prices are a minimum because part of the spend was not measured, so the true median can be higher. It needs at least ten priced tasks, and the average number of runs at least ten tasks. Planning and review runs count as runs.

## What it cost

{{< record "cost" >}}

The factory writes the price on the issue when a task ends. Early tasks were closed before it did, so their cost is unknown, not zero.

## What went wrong

**23 December 2026: wrong calls are now counted**, for past pull requests too. There is none yet. A merge that a person decided is a wrong call only when it is reverted, when a maintainer asked for changes, or when a maintainer reported it. So [a documentation link](https://github.com/Smana/ai-native-ref/pull/252) that a maintainer merged stays an agreement, though Maku's monitor marked it as a regression and a second pull request changed the same line later. Only a maintainer or Maku's merger App can add or remove a wrong call: when somebody else edits a revert after its merge, the text it was merged with counts.

**23 December 2026: this page overstated agreement.** It counted 39 decisions as a person's: 34 changes "merged as judged" and 5 "changed first". Renovate had merged 17 of them itself.

13 of those were counted as "merged as judged": 8 of the 9 `deps-patch` and 5 of the 8 `deps-minor`. They are no longer counted as agreement: they are with the merges made without a person. The other 4 were counted as "changed first". Nobody decided them, and Renovate merged a commit that Maku had not judged. They are in no column.

So of the 39, the table showed on that day 21 merged as judged, 1 changed first and 13 merged by a bot. 4 were left out. The script now reads who merged each pull request. Promotions were not affected: the factory reads who merged on its own.

The page also counted one merge as made without a person, though a maintainer had approved that very commit. It is no longer counted there.

**23 December 2026: merges were missing.** Before Maku kept a record of each decision, it wrote what it would have merged in a comment, and this page did not read those comments. Reading them adds two `deps-minor` decisions that count against agreement, so that row reads 3 of 5 instead of 3 of 3. In both, a maintainer merged a later commit than the one Maku had judged: Renovate had rebased the update, and its changes were the same. It also adds four `deps-patch` merges that Renovate made alone. The factory does not count a decision found only in such a comment toward a promotion.

**December 2026.** Under a recent version of GitHub's command line, the script that maintainers read before a promotion counted none of Maku's decisions: the factory's name comes back in a form it did not expect. It now counts them. The table above is collected separately and was not affected.

## Earlier months

{{< record "months" >}}

## Check it yourself

The numbers come from public pull requests, their labels, and the factory's own comments. Nothing is read from a private log.

```bash
git clone https://github.com/Smana/maku && cd maku
scripts/public-record.py --sources website/data/record-sources.json --out /tmp/record.json
```

It needs the `gh` command line, signed in to any GitHub account.
