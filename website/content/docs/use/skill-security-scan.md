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

The lint informs and never holds a pull request. Its rules, by the name each note carries:

| Rule | Notes a skill whose |
|---|---|
| `frontmatter` | frontmatter does not parse, or breaks the name or description rule |
| `keys` | frontmatter has a key outside the Agent Skills standard's (put it under `metadata`) |
| `description_short` | description is under 40 bytes |
| `description_when` | description does not say when to use the skill: it has neither "use when", "use for" nor "use to", nor a clause opening on "when", "before", "after", "whenever" or "if" followed by a word ("…before opening a pull request…") |
| `body_size` | `SKILL.md` is over 500 lines or near its size limit |
| `script_missing` | `SKILL.md` cites a file the directory does not have |
| `network_call` | script makes a network call |

Every head is compared against the repository's default branch, whatever the pull request's base.
A transient GitHub read posts nothing and is retried: the missing required status keeps the merge
blocked meanwhile. So does a scan that could not start, such as a missing deny policy or a
Kubernetes API error: the status stays pending and the factory retries after a backoff.

Some network plugins enforce the scan's deny policy only seconds after the pod starts: k3s's
NetworkPolicy took about 5 s. So the scan pod first runs an init container, the scanner's own image
with the same hardening and no token. It tries three targets in parallel, 3 s each: the API server,
the pod's nameserver on TCP 53, and a public address (`1.1.1.1:443`). The scan starts only after two
consecutive rounds, at least 2 s apart, in which all three were refused, unreachable or timed out.
If that has not happened within 30 s (about 33 s at most, with the last round), the Job fails and
the status is a failure, `job_failed`: no scan runs before the deny policy is seen enforced, and
none posts success. The wait counts against `skillScan.timeout`: at its 30 s floor, a slow plugin
leaves the scanner no time and the scan reports `timeout`, so keep the 180 s default or more.

The probe proves those three targets blocked when the scan starts, not that every address is, and
it does not watch enforcement during the scan. With `skillScan.isolation: networkpolicy`, policies
only add allows: any other NetworkPolicy that selects the scan pods, such as a namespace-wide DNS
allow, opens what it allows. The scan namespace must then hold no other policy selecting them; a
dedicated namespace is recommended. A service mesh sidecar or ambient redirection makes every
connection succeed against the local proxy, so the probe fails every scan: keep mesh injection off
the scan namespace.

Prerequisites: Cilium in the cluster (without its CRDs the scan cannot run: every skill pull
request stays pending, each try logged as `not_run`), or `skillScan.isolation: networkpolicy`; the merger App with
`statuses: write`; and a branch ruleset requiring `maku/skill-scan` **from the merger App**
(GitHub's "expected source"), so a status posted by any other token does not satisfy it. A ruleset
cannot require a check by path: it applies to every pull request on the branch, so the factory
posts the success above on pull requests that change no skill. Without the rule the hold is
advisory, and the scan comment says so.

