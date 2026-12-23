---
title: The public record
linkTitle: Public record
weight: 86
diataxis: explanation
description: "What Maku's agents wrote, what merged without a person, what was reverted and what it cost, collected each month from public GitHub data."
---

{{< record "headline" >}}

Maku's claim is that agents earn the right to merge, one type of change at a time. This page is the evidence so far, good or bad. It covers the public repositories that Maku works on, all run by Maku's maintainer.

## By type of change

A type of change starts **in shadow**: Maku writes down what it would have merged, and a person merges. "Merged as judged" means a person merged that exact commit, or approved it before Maku or Renovate merged it. "Changed first" means they merged something else. "Merged alone" means Maku merged it, and no person had approved that commit. "Merged by a bot" means that nobody decided: Renovate merged its own update, which Maku had also judged ready. Only after enough agreement does a maintainer promote the type, and only then can Maku merge it alone.

{{< record "policies" >}}

A **drill** is a merge made to prove that the revert works. It never counts as earned.

## By repository

{{< record "repositories" >}}

## What it cost

{{< record "cost" >}}

The factory writes the price on the issue when a task ends. Early tasks were closed before it did, so their cost is unknown, not zero.

## What went wrong

**23 December 2026: this page overstated agreement.** It counted 39 decisions as a person's: 34 changes "merged as judged" and 5 "changed first". Renovate had merged 17 of them itself.

13 of those were counted as "merged as judged": 8 of the 9 `deps-patch` and 5 of the 8 `deps-minor`. They now have their own column. The other 4 were counted as "changed first". Nobody decided them, and Renovate merged a commit that Maku had not judged. They are in no column.

So of the 39, the table showed on that day 21 merged as judged, 1 changed first and 13 merged by a bot. 4 were left out. The script now reads who merged each pull request. Promotions were not affected: the factory reads who merged on its own.

The page also counted one merge as made without a person, though a maintainer had approved that very commit. That count is now zero.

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
