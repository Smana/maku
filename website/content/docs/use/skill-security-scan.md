---
title: "The skill security scan"
weight: 76
description: "How a pull request that changes .agents/skills/ is scanned, what holds it, the override, and what the repository must set up."
diataxis: how-to
---

Every pull request that changes `.agents/skills/` is scanned at each new commit by
[SkillSpector](https://github.com/NVIDIA/skillspector), in a Kubernetes Job with no token, no
credential and no network. The factory posts the findings as a comment, with a lint of the skill
against the authoring guidance, and sets the commit status `maku/skill-scan`.

| Result | `maku/skill-scan` |
|---|---|
| No finding, or only low and medium ones | success |
| A high or critical finding | failure: held as `skill_security` |
| The scan could not run | failure: held as `skill_security` |
| The pull request changes no skill | success, "no skill files changed" |
| The list of changed skill files is over GitHub's compare cap | failure: `input_too_large` |

A maintainer who has read a held pull request clears it with a comment naming its head commit in
full: `/factory skill-override <the 40-hex head sha> <why>`. The scan comment prints the exact
command to copy. A shorter form of the sha is ignored, so an override of one commit never applies to
another that shares its first digits. A new push is scanned again. A pull request over the compare cap needs the same override. Only the
factory App's own scan comment counts as the scan's record; a lookalike comment from anyone else is
ignored, and so is an edited override.

Every head is compared against the repository's default branch, whatever the pull request's base.
A transient GitHub read posts nothing and is retried: the missing required status keeps the merge
blocked meanwhile. So does a scan that could not start, such as a missing deny policy or a
Kubernetes API error: the status stays pending and the factory retries after a backoff.

Prerequisites: Cilium in the cluster (without its CRDs the scan cannot run: every skill pull
request stays pending, each try logged as `not_run`), or `skillScan.isolation: networkpolicy`; the merger App with
`statuses: write`; and a branch ruleset requiring `maku/skill-scan` **from the merger App**
(GitHub's "expected source"), so a status posted by any other token does not satisfy it. A ruleset
cannot require a check by path: it applies to every pull request on the branch, so the factory
posts the success above on pull requests that change no skill. Without the rule the hold is
advisory, and the scan comment says so.

