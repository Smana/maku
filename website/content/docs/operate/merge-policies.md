---
title: "Operating merge policies"
weight: 22
description: "Watch and steer the merge gate: shadow tallies before a promotion, demotions after a relaxation, refused bindings, approval reuse, the maku/config check, daily caps and the revert breaker, and how each pull request merged."
diataxis: operations
---

Merge policies decide which agent pull requests merge without a person. What they are, how to write
one and how promotion works is in [Merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}})
and the [reference]({{< relref "/docs/reference/merge-policies.md" >}}). This page is what an
operator watches and does, from the first shadow week to a demotion.

**The rule that never changes:** every policy starts in `shadow`. The gate decides, records what it
would have done, and a maintainer merges. Only a promotion merged in Git makes a policy `live`, and
any relaxation of a live policy drops it back to shadow until a reviewed change lifts it.

![Merge Policies. shadow; live; demoted; paused; 2 to shadow: binding added; shadow to live: promotion PR merged; live to demoted: relaxing edit merged; demoted to live: tightening edit merged; live to paused: breaker trips or merge.paused; paused to live: clean merges or resume; live to shadow: binding set back to shadow](/images/diagrams/docs-operate-merge-policies-merge-policies.svg)

## Before a promotion: the shadow tally {#shadow-tally}

While a policy is in shadow, the leader counts how its "would merge" calls fared when a maintainer
merged by hand: `maku_factory_policy_shadow_tally{repository, class, result}`, where `result` is
`clean` (merged as is), `changed` (edited before merge) or `reverted`.

| Read | Where |
|---|---|
| Agreed, quiet and wrong calls, and what blocks a promotion | **Policies** in the web UI, or `maku policy explain owner/name <policy>` |
| One pull request's decisions and what checked its meaning | `maku policy explain owner/name#123` |
| Every policy and its recent decisions | `maku policy list --repository owner/name` |

`MakuFactoryShadowDisagreement` (info) fires when a would-merge pull request was changed or
reverted in the last day: read it before promoting that policy, not after.

## After a relaxation: demotions {#demotions}

On a repository whose policies live in its own `.github/agent-factory.yaml`, a merged change that
**relaxes** a live policy (a broader `allowedFiles`, a higher cap, a removed check) does not take
effect as live. The policy runs in shadow, and the demotion is persisted on the `Repository`, so a
restart does not quietly lift it.

```bash
kubectl get repository <name> -n <factory namespace> \
  -o jsonpath='{range .status.classes[*]}{.name}{"\t"}{.servedMode}{"\t"}{.reason}{"\t"}{.demotedHash}{"\n"}{end}'
```

A demoted policy reads `servedMode: shadow`, `reason: relaxed`, and the SHA-256 of the file that
relaxed it. `maku_factory_policy_demoted{repository, class}` is 1 and `MakuFactoryPolicyDemoted`
(warning) fires after 15 minutes. The factory log names why: `repository merge policy relaxed: the
class runs in shadow`.

**To lift it**, merge a later edit of the file that tightens the policy and keeps it `mode: live`: a
lower cap, fewer allowed files, an added check. The factory compares each file it reads with the one
before, policy by policy, as `maku policy diff` does: the policy must read `tightening` against that
file and against the file that relaxed it, and the new file's SHA-256 must differ from
`demotedHash`. Restoring the file as it was before the relaxation qualifies: it is tighter than the
relaxed file, and its content differs. If the comparison itself fails, every live policy in the file
is treated as relaxed: uncertainty fails toward shadow.

Nothing else brings it back to live:

| Change | Result |
|---|---|
| An edit that leaves the policy as it is (a comment, another policy) | Still demoted |
| A promotion pull request | Still demoted: the file already says `mode: live`, and no promotion lifts a demotion |
| `mode: shadow`, then `mode: live` again | Lifted while in shadow, then demoted again: raising a mode is a relaxation |
| Removing the binding, then adding it back live | Demoted again: a new binding is a relaxation |
| A factory restart | Still demoted: the demotion is read back from `Repository.status` |

The same comparison applies to a promotion: on a repository that keeps its policies in its own file,
changing a binding from `mode: shadow` to `mode: live` raises its mode, which is a relaxation, so the
policy is demoted as soon as the factory reads the file. Promotion takes a policy to live only where
the `Repository` holds its bindings.

`MakuFactoryPolicyDivergence` fires when a repository's file and the central bindings disagree, or
dual evaluation recorded an unexplained disagreement: run `maku policy diff` and read the decision
logs.

## Refused bindings {#merge-policy-bindings}

A `Repository` that binds policies reports each binding in `status.classes[]` and the condition
`BindingsValid`: `True`, or `False` with a message naming every refused binding, as `refused:
dead-links (MissingParameter)`. One refused binding never refuses the `Repository`: its other
policies keep serving, and while the factory runs, the refused one keeps its last resolved class
when that class still holds under today's catalog and guardrails. After a restart it serves none,
and a `class:` label naming it falls back to `review`.

```bash
kubectl get repository <name> -n <factory namespace> -o jsonpath='{.status.classes}'
kubectl get mergepolicy dead-links -n <factory namespace>   # CONSUMERS CURRENT LIVE ACCEPTED
```

The refusal reasons and their fixes are in
[Refused merge policy bindings]({{< relref "/docs/operate/failures.md#refused-merge-policy-bindings" >}}).
A `MergePolicy` refused alone (`Accepted` `False`, `serving generation 3; generation 4 refused: …`)
keeps its last accepted generation serving every consumer. `maku config validate --base-ref
origin/main` prints the same per-consumer lines before the merge, and the
[Policies pages]({{< relref "/docs/reference/web-ui-settings.md#settings" >}}) after it.
`AgentFactoryBindingRefused` fires on a refused binding.

## Validate factory files on the pull request: `maku/config` {#config-check}

The factory posts a `maku/config` commit status on pull requests that touch its files
(`.github/agent-factory.yaml`, `.github/agent-checks.yaml`, steering notes, upkeep prompts),
running the same checks as `maku repo lint`, plus one findings comment when they fail. Set it per repository:

| `merge.configCheck` | The factory posts `maku/config` | Use it when |
|---|---|---|
| `advisory` (default) | Only on pull requests that change a factory file | You want the signal, not a gate |
| `required` | On every pull request head, `success` when no factory file changed | You add `maku/config` to the repository's ruleset as a required check |

Switch to `required` before you add the check to the ruleset, or pull requests that change no
factory file wait forever for a status that never comes. Outcomes are counted in
`maku_factory_config_checks_total{outcome}` (`success`, `failure`, `error`).

## Approval reuse {#approval-reuse}

Off by default. With `merge.approveToMerge: true`, `merge.approvalReuse` lets a maintainer's
approval of head A carry to a descendant head B when the agent's later push is small and touches
nothing sensitive: a CI fix, a rebase-free follow-up on the same files. Every rule is deterministic
(ancestry, the paths changed, `maxLines`, `maxPushes`, the approver's review still `APPROVED`), and
CI, the reviewer and the policy are checked again on B. Any failed rule falls back to
`approval_stale`: the maintainer approves again. The rules are in
[the reference]({{< relref "/docs/reference/merge-policies.md#approval-reuse-mergeapprovalreuse" >}}).

Watch `maku_factory_approval_reuses_total{rule, outcome}`: `rule` is `same_files`, `ci_fix` or
`none`, `outcome` is `reused` or the rule that refused. A carried approval is narrated on the pull
request and in the room before the merge.

## Caps, the breaker and pausing {#caps}

| Setting (`merge.`) | What it bounds |
|---|---|
| `maxPerDay` | Auto-merges per repository per day, every live policy together; past it, pull requests wait for a person |
| `verifyFor`, `revertWindow` | How long the default branch's CI is watched after an auto-merge (30m), and how long a maintainer's `factory/revert` still applies (7 days) |
| `breaker: {window, maxReverts, maxFollowUps, recoverAfter}` | Over the last `window` merges of a policy, `maxReverts` reverts (or `maxFollowUps` follow-up fixes) send it to human review; `recoverAfter` clean, mature merges bring it back |
| `paused: {reason}` | Every factory merge on the repository stops; `maku policy pause` and `maku policy resume` print the edit or open its GitOps pull request |

`AgentFactoryAutoMergeReverted`, `AgentFactoryMergeRegression`, `AgentFactoryClassPausedLong` and
`AgentFactoryPolicyPausedLong` are the matching alerts.

## How each pull request merged {#merge-paths}

Every merged task records its `status.mergePath`:

| Path | Means |
|---|---|
| `auto` | The merger merged it on the policy's conditions |
| `approved` | The merger merged it on a maintainer's approval |
| `human` | A person merged a head a maintainer approved |
| `by_hand` | A path the gate never merges (a run skill, a gate path, a steering or upkeep path) |
| `bypass` | A person merged a head no maintainer approved |
| `agent` | The agents App merged it: investigate, the gate should hold the only merge right |

`maku stages --repository owner/name` prints merges by path and the share of spend that ended in no
merge. A rising `bypass` share means people are working around the gate; `FactoryAgentMerged`
pages on `agent`.

Each agent pull request also carries one **Evidence** comment per head (the reviewer's verdict, the
checks, screenshots), kept in sync as heads change; `maku_factory_pr_evidence_syncs_total{outcome}`
counts `posted`, `updated`, `unchanged`, `stale` and `error`.
