---
title: "The skill security scan"
weight: 40
description: "How a pull request that changes .agents/skills/ is scanned, what holds it, the override, and what the repository must set up."
diataxis: how-to
aliases:
  - /docs/use/skill-security-scan/
---

Every pull request that changes `.agents/skills/` is scanned at each new commit by
[SkillSpector](https://github.com/NVIDIA/skillspector), in an isolated Kubernetes Job with no token,
no credential and no network. The **factory App** posts the scan findings and authoring lint as a
pull request comment, while the **merger App** sets the commit status `maku/skill-scan`.

## Scan outcomes

| Result | `maku/skill-scan` |
|---|---|
| No finding, or only low and medium ones | success |
| A high or critical finding | failure: held as `skill_security` |
| The scan could not run | failure: held as `skill_security` |
| The pull request changes no skill | success, "no skill files changed" |
| The list of changed skill files is over GitHub's compare cap | failure: `input_too_large` |

Every head is compared against the repository's default branch, whatever the pull request's base.
A transient GitHub read or a scan that cannot start posts nothing and is retried: the pending
required status keeps the merge blocked meanwhile.

## Override a held commit

A maintainer who has read a held pull request clears it with a comment naming its head commit in
full: `/factory skill-override <the 40-hex head sha> <why>`. The scan comment prints the exact
command to copy. A shorter form of the sha is ignored, so an override of one commit never applies to
another that shares its first digits. A new push is scanned again. A pull request over the compare
cap needs the same override. Only the factory App's own scan comment counts as the scan's record; a
lookalike comment from anyone else is ignored, and so is an edited override.

## Authoring lint rules

The lint informs and never holds a pull request. Its rules, by the name each note carries:

| Rule | Notes a skill whose |
|---|---|
| `frontmatter` | frontmatter does not parse, or breaks the name or description rule |
| `keys` | frontmatter has a key outside the Agent Skills standard's (put it under `metadata`) |
| `description_short` | description is under 40 bytes |
| `description_when` | description does not say when to use the skill: it has neither "use when", "use for" nor "use to", nor a clause opening on "when", "before", "after", "whenever" or "if" followed by a word ("…before opening a pull request…") |
| `body_size` | `SKILL.md` is over 500 lines or near its size limit |
| `script_missing` | `SKILL.md` cites a file that is neither in the skill directory nor at that path from the repository root (one note per file) |
| `network_call` | script makes a network call |

## Repository setup

Configure a branch ruleset requiring the status check `maku/skill-scan` **from the merger App**
(GitHub's "expected source"), so a status posted by any other token does not satisfy it. Because a
ruleset cannot filter checks by path, it applies to every pull request on the branch — which is why
the merger App posts success ("no skill files changed") on pull requests that touch no skill.
Without the ruleset requirement, the hold is advisory and the scan comment says so.

For cluster-side `skillScan` configuration, merger App permissions (`statuses: write`), and how the
scan pod's network deny policy is verified before scanning, see
[How the scan pod is isolated]({{< relref "/docs/operate/skills.md#how-the-scan-pod-is-isolated" >}}).

