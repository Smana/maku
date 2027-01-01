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

![Merge Policies. shadow; live; demoted; paused; shadow to live: promotion PR merged; live to demoted: relaxing edit merged; demoted to live: tightening edit, or maku's promotion, merged; live to paused: breaker trips or merge.paused; paused to live: clean merges or resume; live to shadow: binding set back to shadow](/images/diagrams/docs-operate-merge-policies-merge-policies.svg)

## Before a promotion: the shadow tally {#shadow-tally}

While a policy is in shadow, the leader counts how its "would merge" calls fared when a maintainer
merged by hand: `maku_factory_policy_shadow_tally{repository, class, result}`, where `result` is
`clean` (merged as is), `changed` (edited before merge) or `reverted`.

| Read | Where |
|---|---|
| Agreed, quiet and wrong calls, and what blocks a promotion | **Repositories** (`/policies`) in the web UI, or `maku policy explain owner/name <policy>` |
| One pull request's decisions and what checked its meaning | `maku policy explain owner/name#123` |
| Every policy and its recent decisions | `maku policy list --repository owner/name` |

`MakuFactoryShadowDisagreement` (info) fires when a would-merge pull request was changed or
reverted in the last day: read it before promoting that policy, not after.

## After a relaxation: demotions {#demotions}

On a repository whose policies live in its own `.github/maku.yaml`, a merged change that
**relaxes** a live policy (a broader `allowedFiles`, a higher cap, a removed check) does not take
effect as live. The policy runs in shadow, and the demotion is persisted on the `Repository`, so a
restart does not quietly lift it.

The factory serves a policy of that file live only when one of these covers the version it reads:

- the version last served live, kept in `Repository.status.classes[].liveClass`: the same or a tighter one;
- a promotion maku opened and a maintainer merged.

Nothing else does: not the order of the edits, not a restart, not the first read of a new file. The
platform's own `Repository` bindings are not concerned, since a platform change is reviewed there.

```bash
kubectl get repository <name> -n <factory namespace> \
  -o jsonpath='{range .status.classes[*]}{.name}{"\t"}{.servedMode}{"\t"}{.reason}{"\t"}{.demotedHash}{"\n"}{end}'
```

A demoted policy reads `servedMode: shadow`, `reason: relaxed`, and the SHA-256 of the file that
relaxed it. `maku_factory_policy_demoted{repository, class}` is 1 and `MakuFactoryPolicyDemoted`
(warning) fires after 15 minutes. The factory log names why: `repository merge policy relaxed: the
class runs in shadow`.

**To lift it**, merge an edit of the file that restores the version last served live, or a tighter one,
and keeps it `mode: live`. The factory compares the two as `maku policy diff` does. Tightening the
relaxed version is not enough while it stays looser than the one served live.

**Or promote it**, when you meant the relaxation. **Promote to live** on its card (or
`maku policy promote <policy> --repository owner/name`) opens a one-line pull request on the
repository. It changes only the comment on the policy's `mode: live` line, to
`# maku: live over relaxation <hash>`. Once a maintainer merges it unchanged, the factory recognises
the merge and lifts the demotion within one fence read. The usual evidence gate applies: only
decisions made under a version at least as loose as the relaxed one count. The factory forgets a
policy's earlier versions when the policy leaves the repository's status (its file deleted, its binding
removed), so after the next restart the decisions made under them no longer count, even if you add
the policy back.

| Change | Result |
|---|---|
| An edit that leaves the policy as it is (a comment, another policy) | Still demoted |
| Maku's promotion pull request, merged unchanged by a maintainer | Lifted: the factory opened it, recorded its commit, and checks the merge on GitHub |
| A promotion pull request someone else opened, or maku's with a commit pushed to it | Still demoted: only the commit maku wrote and recorded is recognised |
| `mode: shadow`, then `mode: live` again by hand, then any tightening | Demoted: once in shadow, no version counts as served live, and only a promotion lifts it |
| Removing the binding, or the whole `mergePolicies:` section, then adding it back live | Demoted again, for the same reason. Deleting the file counts as removing them all |
| Deleting the `MergePolicy` it binds, then creating it again | Nothing is served live meanwhile. Then live again, if the version is no looser than the one last served live |
| A factory restart, an invalid file, or a `Repository` object refused for a while | As before: the demotion and the version last served live are read back from `Repository.status` |

`MakuFactoryPolicyDivergence` fires when a repository's file and the central bindings disagree, or
dual evaluation recorded an unexplained disagreement: run `maku policy diff` and read the decision
logs.

## Promotion on a repository that keeps its own file {#repository-promotion}

Changing a binding from `mode: shadow` to `mode: live` by hand raises its mode. That is a relaxation,
so the policy is demoted as soon as the factory reads the file. To take a shadow policy live, promote
it instead. The factory works as the writer App: the merger App, or the factory App when no merger
is connected. It opens `factory/promote-<policy>-<base sha7>` on the repository with the one-line mode
change, and records the commit in `Repository.status.promotions`. A maintainer merges it. The factory
still demotes the policy when it reads the file. It lifts that demotion once all of these hold, read
from GitHub:

![Promotion on a repository that keeps its own file. Promote to live: PR opened as the writer App; Commit recorded in, Repository.status.promotions; A maintainer merges it; Facts verified, on GitHub; Demotion lifted: policy live; changed; class_changed; vetoed; Facts verified, on GitHub to Demotion lifted: policy live: all hold; and 3 more](/images/diagrams/docs-operate-merge-policies-promotion-on-a-repository-that-keeps-its-own-file.svg)

| Fact | Why |
|---|---|
| The pull request merged into the default branch, from a branch of the repository itself | A fork's branch is not the factory's |
| Its head is the commit the factory wrote | A push to the branch changes the head |
| Its author is the writer App | An agent's pull request with the same line promotes nothing |
| A maintainer of the repository merged it | `maintainers` in the factory config |
| The policy served from the file is the one proposed | A later edit on the default branch is judged on its own |
| No wrong call has restarted the count, and a passed rollback drill, checked again at merge | A wrong call after the request still stops it |

The factory decides only on evidence read after the merge. Once GitHub reports the merge, it waits
for an evidence read that started at least 30 seconds after the merge time, and asks for one. Count
on one fence read plus one evidence read, a few minutes at most.

A merge queue merges as its bot, not as the maintainer who queued the pull request. The factory reads
GitHub's `merged_by`, so a promotion merged through a merge queue always ends `vetoed` with
`reason: merged_by_other`. Merge promotion pull requests directly.

With several factory replicas, the leader alone reads GitHub, records the state, comments and counts.
Each replica then lifts its own demotion, but only of the exact file the leader recognised, because
each one demotes on its own read of the file. It lifts only a demotion it first read within 15
minutes of the leader's decision (`decidedAt` on the intent), and at most once per decision. If the
default branch later returns to that file byte for byte, for example when a maintainer tightens the
policy and someone reverts the change, that is a new hand edit. The policy stays demoted until you
tighten or promote it again.

Read a promotion's state on the `Repository`:

```bash
kubectl get repository <name> -n <factory namespace> \
  -o jsonpath='{range .status.promotions[*]}{.class}{"\t"}{.pullRequest}{"\t"}{.state}{"\t"}{.reason}{"\n"}{end}'
```

| State | Meaning | Next step |
|---|---|---|
| `open` | The pull request is open, or merged and waiting for the factory's next fence and evidence reads | Merge it unchanged, or wait a few minutes. Still `open` an hour after the merge: see below |
| `changed` | Its head, author, base or fork changed; the factory said so on the pull request | Close it and promote again |
| `class_changed` | Merged, but the policy served from the file is not the one proposed | Promote again |
| `vetoed` | Merged, but a wrong call, a missing drill, or a merge by someone who is not a maintainer (`reason`) stopped it | Clear the blocker, then promote again |
| `recognized` | Lifted: the policy is live | Nothing |

`maku_factory_policy_promotions_total{repository, class, outcome}` counts each outcome. The broker's
record of the request closes `merged` once the policy is served live, and `abandoned` when the pull
request closes unmerged or merges in any other state.

**A merged promotion that stays `open`.** Some merges never settle. For example, the merged file is
invalid, so no read resolves the policy. Each recognizer pass then logs `repository merge policy
promotion merged but undecided` at warn, more than an hour after the merge, with the repository,
policy, pull request and a `reason` code (`class_unresolved`, `awaits_evidence`, `unreadable`,
`not_read_yet`, `merged_file_unread`, `no_demoted_file`). While the intent is `open`, a new request
is refused. The broker answers `promotion_open` while its record of the request is open. If that
record is already closed, the broker passes the request on, and the factory answers
`promotion_superseded`: the intent's pull request is no longer open. Clear it in one of two ways:

1. Fix the cause on the default branch, for example make the file valid again. The next pass decides
   the intent.
2. Remove the intent from the `Repository`'s status, then promote again. The factory keeps the status
   promotions it reads, so the removal sticks. The broker closes its record `abandoned`, unless the
   policy is served live.

```bash
# Find the intent's index, then remove it; the test op refuses if the index names another policy.
kubectl get repository <name> -n <factory namespace> \
  -o jsonpath='{range .status.promotions[*]}{.class}{"\n"}{end}'
kubectl patch repository <name> -n <factory namespace> --subresource=status --type=json \
  -p '[{"op":"test","path":"/status/promotions/0/class","value":"<policy>"},{"op":"remove","path":"/status/promotions/0"}]'
```

**Optional: restrict who may push promotion branches.** Recognition never relies on it, and the
factory does not check for it. A branch ruleset on the repository that lets only the writer App
create, update and delete `factory/promote-*` branches stops anyone else from pushing to a promotion
pull request in the first place. Under **Settings → Rules → Rulesets**, target `factory/promote-*`,
restrict creations, updates and deletions, and add the writer App to the bypass list.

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
[Repositories pages]({{< relref "/docs/reference/web-ui-settings.md#settings" >}}) after it.
`AgentFactoryBindingRefused` fires on a refused binding.

## Validate factory files on the pull request: `maku/config` {#config-check}

The factory posts a `maku/config` commit status on pull requests that touch its files
(`.github/maku.yaml`, `.github/agent-checks.yaml`, steering notes, upkeep prompts),
running the same checks as `maku repo lint`, and one more: that the factory offers the workflow `.github/maku.yaml`
picks. One comment lists what fails. Set it per repository:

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
| `breaker: {window, maxReverts, maxFollowUps, recoverAfter}` | Over the last `window` merges of a policy, `maxReverts` reverts (or `maxFollowUps` follow-up fixes and [wrong calls](#wrong-calls)) send it to human review; `recoverAfter` clean, mature merges bring it back |
| `paused: {reason}` | Every factory merge on the repository stops; `maku policy pause` and `maku policy resume` print the edit or open its GitOps pull request |

`AgentFactoryAutoMergeReverted`, `AgentFactoryMergeRegression`, `AgentFactoryClassPausedLong` and
`AgentFactoryPolicyPausedLong` are the matching alerts.

### Wrong calls and the audit {#wrong-calls}

A maintainer can [call a merge wrong]({{< relref "/docs/reference/merge-policies.md#wrong-call" >}}), and a live prose policy [asks about one merge in
five]({{< relref "/docs/reference/merge-policies.md#the-audit" >}}) (`mergeGuardrails.auditEvery`, 2 to 10).

- **What pauses.** A wrong call counts toward `maxFollowUps`, while the merge is in the window and for 30
  days after the report. With `maxFollowUps` at 0 it pauses nothing, except on an audited policy: there one
  call is enough.
- **What lifts the pause.** With `recoverAfter` set, that many quiet merges made after the report. Without it, the
  call counts until 30 days have passed and newer merges have pushed it out of the window.
- **A policy that stopped as `audit_pending`** waits for one answer. Find the open pull request labelled
  `factory/audit:<policy>`: merge it unchanged, or close it. The pull requests that waited do not all return
  by themselves: see [after the answer]({{< relref "/docs/reference/merge-policies.md#the-audit" >}}).
- **A report on a pull request with more than 1,000 events.** Maku reads no further, so it cannot
  tell who put the label on. While the label is on, the policy it concerns stops merging, and so can others that
  judge the same pull requests. The log says
  `wrong calls not read`, and `maku_factory_label_events_truncated_total{label="factory/wrong"}` rises. Take
  the label off: they merge again, and the report no longer counts. To stop the policy it was about, set its
  binding to `shadow`.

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
