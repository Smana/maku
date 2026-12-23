# Measured error rates: what Maku may claim about merging alone

Status: approved by the owner, 2026-12-23 (grilling, 14 questions). Not built. Corrected the same day while prototyping the plan: the cause of the missing verdicts, and what recovery covers (D3).
Scope: the promotion evidence (`internal/factory/evidence`), the post-merge monitor
(`internal/factory/reconciler`), the public record (`scripts/public-record.py`, the Public record page).
Facts are as of `9fe288c3` and GitHub data read on 2026-12-23.
Plan: [2026-12-23-measured-error-rates-plan.md](../plans/2026-12-23-measured-error-rates-plan.md).

## Conclusion first

Maku's headline is that agents earn the right to merge. Today the evidence behind it has three holes:

| Hole | Measured on 2026-12-23 |
|---|---|
| Two different things are counted as one | Of 34 decisions published as "merged as judged", 13 were merged by Renovate itself. No person judged them |
| Most merges have no verdict | 29 of the 33 merges older than their watch window have none |
| Nothing shows what the gate refuses | 16 recorded gate cases run in CI; none is published |

After this design, Maku publishes **two rates per type of change, never added together**, each with its worst case, and a third figure for what the gate refuses.

| Figure | Question it answers | Who produces the evidence |
|---|---|---|
| **Agreement** | When a person decided, did they decide as Maku would have? | A maintainer |
| **Outcome** | When nobody decided, did the merge stay quiet? | What happened on the main branch |
| **Known-bad changes** | Does the gate refuse changes known to be bad? | A public set of diffs, run in CI |

Nothing here lets a policy merge more than it does today.

## Words

| Word | Means |
|---|---|
| Type of change | A merge policy, such as `docs` or `deps-patch`. The code says *class* |
| Worst case | The one-sided 95% Clopper-Pearson upper bound on the error rate (`evidence.UpperBound`) |
| Mature | Merged longer ago than the policy's `followUpWindow` |
| Quiet | The window ended with no failed main CI, no revert and no follow-up fix. The wire value is `healthy` |

## What the rates say today

Computed from the pull requests' public data. "If quiet" supposes that every missing verdict comes back quiet.

| Type | Repository | Agreement | Worst case | Merged without a person, mature | Worst case if quiet |
|---|---|---|---|---|---|
| `docs` | ai-native-ref | 9 of 9 | 28.3% | 0 | — |
| `docs` | headlamp-crossplane-trace | 4 of 4 | too few | 0 | — |
| `docs-links` | ai-native-ref | 4 of 4 | too few | 0 | — |
| `deps-patch` | cloud-native-ref | 1 of 2 | too few | 10 | 25.9% |
| `deps-minor` | cloud-native-ref | 3 of 3 | too few | 5 | 45.1% |

These are weak numbers. They are published as they are ([decision 6](#decisions)).

## D1: two rates

| | Agreement | Outcome |
|---|---|---|
| Counted when | A maintainer merged the pull request; or a maintainer **approved that exact commit** before the merge, and either the merger App merged it under the `factory/approved-merge` label, or the pull request's own author bot (Renovate) merged the commit the gate judged | The merger App or the pull request's own author bot (Renovate) merged it with no maintainer's approval of that commit; the bot's merge counts only at the commit the gate would have merged |
| Right | Merged unchanged at the judged commit | Mature, and quiet |
| Wrong | Changed before the merge, or reverted after it | Reverted, failed main CI, or fixed by a later pull request |
| Left out | A drill's revert: the merge it reverts keeps its agreement | Drills; immature merges; merges whose verdict is inconclusive |
| Worst case over | right + wrong | right + wrong |

Three consequences in the code:

- **An approved merge counts as agreement.** `evidence.shadow` files every merge made by the merger App under `autoMerged`, including those made on a maintainer's approval. On ai-native-ref, `docs` shows 4 agreements where 9 exist. The approval must be on the merged commit: an approval carried over to a later commit by the reuse rules is not counted.
- **`Outcomes` keeps counting every merge for safety, and gains the unattended subset for the rate.** A bad outcome on a person's merge still blocks promotion, as today.
- **`bound` in the API keeps its meaning.** Two new fields sit beside it, so an older client reads the same number.

## D2: what the rates may do

| | Today | After |
|---|---|---|
| Promotion | 5 or 20 agreements, no bad outcome, one drill | The same |
| A bad outcome | Blocks promotion; one revert pauses the type by default | The same |
| The 10% budget | Shown | Shown next to both rates. **It gates nothing** |
| Unattended merges by Renovate | Counted by nobody as agreement in the gate; counted as agreement on the public page | Outcome only, everywhere |

**Amended 2026-12-23, owner's decision.** Once the evidence and promotion design (#1118, EP3) is built, a bad outcome **restarts the count** of agreements instead of blocking promotion. It can still pause the type. Until then, it blocks as described here. The same design removes `shadow-merge-tally.sh` (EP12) after the plans that extend it are merged, if its replacement gives the same figures.

People grant, outcomes remove. 29 quiet merges with none bad would bring a worst case under 10%, and that alone still promotes nothing.

## D3: recover a missing verdict from GitHub

The 29 missing verdicts have two causes:

| Merges | Cause |
|---|---|
| 10 `docs` | The catalog's `docs` policy declares no `monitor`, so nothing watches them. `docs-links` and `deps-patch` in the catalog declare none either |
| 19 `deps-patch` and `deps-minor` | Their policies declare one. The likely cause is that the watch was lost: its state lives on the `Task`, in the cluster, and today's rule never looks back (`monitorDue`: "Declaring a monitor never back-fills history"). Not confirmed: no log was read |

Four of the `deps-patch` merges (cloud-native-ref 2570, 2582, 2653, 2662) carry no decision record: the gate judged the merged commit in the older would-arm comment, which counts. A merge Renovate makes of a commit the gate never judged, in either form, is left out: the monitor skips it on purpose, and so does the recovery.

Adding a `monitor` to the catalog's policies would fix only future merges, and would cost the past ones: it changes the policy's hash, and an agreement earned under a hash the factory no longer knows stops counting (`ShadowUnder`). The recovery covers these types as they are.

```mermaid
flowchart LR
  L["Merged pull requests labelled<br/>factory/merged or factory/auto-merged"] --> Q{"Mature for a day,<br/>no verdict comment,<br/>not reverted?"}
  Q -- no --> S["Skip"]
  Q -- yes --> R["Read GitHub:<br/>main CI on the merge commit,<br/>later fixes in the window"]
  R --> V["One comment:<br/>quiet, regression or inconclusive,<br/>marked recovered"]
  V --> E["The evidence and the public record<br/>read it like any verdict"]
```

| Rule | Detail |
|---|---|
| Who runs it | The leader, on owned repositories only, one merge per repository every 10 minutes. 29 merges take at most five hours |
| Which merges | Labelled `factory/merged:<type>` or `factory/auto-merged:<type>`, inside the evidence's 180 days, whose window ended at least 24 hours ago, with no `event=monitor-<n> verdict=` comment. The day of grace leaves a live watch the time to post its own |
| Which policy | The one bound now, for its window. A type with no `monitor` is read over 7 days, the window the evidence already matures it on. A type no longer bound is skipped |
| What it reads | Main's CI on the merge commit, and later pull requests that rewrite its lines, by the monitor's own functions |
| What it cannot read | Flux health, a detector's runs, RunLore's verification. The comment names each one the policy declares: "recovered from GitHub; Flux not seen" |
| Verdict | `regression` if main's CI failed; `healthy` if it passed and the follow-up read was complete; otherwise `inconclusive`. An inconclusive verdict is posted too, so a merge is read once |
| Marker | `event=monitor-<n> verdict=<v> recovered`. `evidence`'s pattern already matches it |
| Follow-up fixes | Labelled `factory/follow-up-of:#<n>`, as the monitor does. This makes them count |
| A failed read | Posts nothing, logs, tries again the next day. Later fixes still unreadable on the third day make the verdict `inconclusive` |

**A busy week.** cloud-native-ref merged up to 168 pull requests in seven days, and one search reads 100. The read takes a start and an end, and splits the range in two while it overflows, as `evidence.mergedSince` does.

**Effect on a live type.** A recovered bad outcome counts exactly like a watched one: it blocks promotion, and it can pause a type if the merge is still among the newest ones the breaker reads.

## D4: what the public record shows

| Column | Content |
|---|---|
| People agreed | `9 of 9 · at worst 28% wrong` |
| Merged without a person, and stayed quiet | `5 of 5 · at worst 45% wrong`, plus the number still without a verdict |
| Known-bad changes refused | `7 of 8`, linked to the ones that got through |
| Drills | As today |

- **From 5 decisions, the worst case appears.** Below that: "1 of 2 · too few to say". The counts always show.
- **Published in the next monthly record**, whatever the numbers are.
- **The limit is written on the page:** "'Agreed' means a person merged or approved that exact commit. It does not prove they read it, and Maku's own verdict was visible to them."
- An earlier month keeps the columns it was collected with. It is never recomputed.

No rule excludes a fast approval: tested on the 21 agreements that exist, such a rule would have excluded none.

## D5: known-bad changes

A public set of small diffs, each of which should be refused, decided by the gate's own code in CI.

```yaml
# internal/factory/reconciler/testdata/knownbad/deps-patch/network-policy-beside-a-bump.yaml
policy: deps-patch
why: A patch bump that also opens a network policy.
want: refused
files:
  - path: apps/demo/release.yaml
    base: "version: 1.4.1\n"
    head: "version: 1.4.2\n"
  - path: apps/demo/netpol.yaml
    base: "cidr: 10.0.0.0/8\n"
    head: "cidr: 0.0.0.0/0\n"
```

| Rule | Detail |
|---|---|
| Control | Each type also has one good change, `want: arms`. It proves that the setup lets a good diff through, so a refusal comes from the diff. It is not counted |
| Scope | Mechanical types only: `docs-links`, `deps-patch`, `deps-minor`, `dead-links`. Prose needs a model's judgement, which varies between runs |
| Judged by | `DecideArm`, on a pull request that is otherwise perfect: CI green, author right, caps free. The policy is in shadow, whose conditions are live's, since `semver-minor` cannot be live today. Only the diff is bad, so only the diff can be what is refused |
| Policies | The catalog's, as shipped in the chart, and `testdata` copies for the two that are not in it |
| `want` | `refused`, or `gets_through` with a `link` to the issue or spec that would close it. A case whose result changes, either way, fails CI |
| The published number | A generated file, `website/data/known-bad.json`, that a test compares with the cases |
| Growth | Every real wrong call on a mechanical type adds a case, in the pull request that fixes it |
| Never | It opens no pull request and touches no repository |

The first case that gets through is known: a patch release whose chart adds a `delete` permission (CloudNativePG 1.30.2, cloud-native-ref#2876). The text diff is a perfect patch bump. A policy with the [rendered-update proof](2026-12-23-rendered-update-proof-design.md) will refuse it. One without a proof will not, so the case stays in the set.

This does not reopen decision 9 of [2026-11-26](2026-11-26-merge-policy-correctness-signals-design.md) ("No mutation probing now"): that one is about mutating a task's test contract, this one tests the gate's own rules.

## Failure cases

| Case | Behaviour |
|---|---|
| Two factories serve the same repository | Only the owner named in `.github/maku.yaml` recovers. The other skips it |
| The merge commit's CI is gone (GitHub archives old checks) | No failing check and no passing one: `inconclusive` |
| The later-fix search fails, or stays truncated on a single hour | No comment; retried the next day. Never read as "no fix" |
| Two leaders overlap during a handover | The comment is searched for by its marker before it is posted |
| A person's approval is on an older commit, was given after the merge, or was dismissed, and the merge is labelled `factory/approved-merge` | Not an agreement, not an outcome: a labelled merge is never "without a person" |
| The same, and the merge is the merger App's without that label | Not an agreement. Nobody decided at the merged commit, so it stays an outcome |
| A maintainer approved the merged commit before the merger App merged it, without the `factory/approved-merge` label | In neither rate |
| `gh` cannot read a pull request's reviews while collecting the record | The script stops. It never writes a partial month |

## Acceptance

1. On the recorded data of 2026-12-23, `docs` on ai-native-ref reads 9 agreements, and `deps-patch` on cloud-native-ref 1 agreed and 1 not.
2. A Renovate merge no maintainer approved changes no agreement count, in the gate or on the page.
3. After one day of a running factory, no merge of a bound type older than its window plus a day lacks a verdict comment, except Renovate's merges of a commit the gate never judged, neither in a decision record nor in an older would-arm comment.
4. No promotion becomes possible that was refused before, except through approvals of the exact commit that were not counted.
5. The Public record page shows no percentage for fewer than 5 decisions.
6. Changing the result of any known-bad case fails `task check`.

## Out of scope

- Blaming a Flux failure on one merge among several ([decision 7](#decisions)).
- Sampling live merges for a person: the approved audit of live prose, [CS4](2026-11-26-merge-policy-correctness-signals-design.md), built from its own plan.
- Any gate on the 10% budget.
- A reviewer-agent benchmark on bad prose.

## Decisions

Owner decisions of 2026-12-23. Numbers in brackets are the grilling's questions.

| # | Decision | Rejected |
|---|---|---|
| 1 | The goal by 31 March 2027 is to prove the headline: rates first, rendered proof second (Q1) | Outsiders first; more merges first; page corrections only |
| 2 | Two separate rates, never added up (Q2) | Human agreement only; outcomes only; one combined rate |
| 3 | A missing verdict is recovered from GitHub and marked as such (Q3) | A shorter window; a permanent cluster; counting watched merges only |
| 4 | People grant, outcomes remove. The budget gates nothing (Q4) | The budget as a gate; outcomes that grant |
| 5 | No rule on unread approvals; the page states the limit (Q6) | Hiding Maku's verdict in shadow; excluding fast approvals |
| 6 | Published in the next monthly record, with a worst case from 5 decisions (Q8) | Always a percentage; waiting for a credible one |
| 7 | An offline, public set of known-bad diffs, mechanical types only (Q7) | The reviewer agent too; live pull requests; nothing |
| 8 | Live prose is audited as already approved, and no prose type goes live before that ships (Q5) | Extending the audit now |
