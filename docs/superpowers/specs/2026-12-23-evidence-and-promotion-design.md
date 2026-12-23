# Evidence and promotion: design

**Status:** decided with the owner (grilling session, 2026-12-23); not built. Planned in
[its plan](../plans/2026-12-23-evidence-and-promotion-plan.md), whose deviations table lists where the prototype differs from this page.
**Scope:** `internal/factory/evidence`, `internal/factory/reconciler` (`merge.go`, `ledger.go`), `internal/factory/mergepolicy`,
`internal/factory/promote`, `internal/factory/narrate`, `api/factory/v1alpha1` (`Repository` status), `scripts/public-record.py`,
the promotion parts of `web/` and of the reader pages.
**Builds on:** [trust and usability](2026-11-24-merge-policies-trust-and-usability-design.md) (evidence counts only under a policy at least as tight),
[correctness signals](2026-11-26-merge-policy-correctness-signals-design.md) (the words *agreed* and *wrong call*) and
[repository-held promotion](2026-12-19-repository-held-promotion-design.md) (RP1 to RP10).
**Order:** pull request 3 comes after the merge gate safety change that carries MS3 and MS5. That design is published with its first pull request,
together with the record of the questions, Q1 to Q15.

Facts are as of `9fe288c3`, 2026-12-23.

## Conclusion first

"Agents earn the right to merge" needs a count people can trust. Today's count misses most agreement and ignores most disagreement. After this
design there is one rule, and a maintainer can repeat it from memory:

> **A policy needs N agreed decisions since its last wrong call, and one passed rollback drill.**

| Word | Means here |
|---|---|
| **agreed** | A maintainer merged, or approved and Maku merged, exactly the commit the policy would have merged |
| **wrong call** | That merge was reverted later, or a maintainer requested changes on that commit |

N does not change: 5 at `evidence: low`, 20 otherwise.

## What is wrong today

| # | Fault | Reproduced |
|---|---|---|
| F1 | With `approveToMerge`, the merger App merges, and the evidence counts it as `autoMerged`, never agreed | 20 approved merges: `agreed=0` |
| F2 | An approval arms the merge before any policy is judged, so most approved merges have no policy record | 25 of 33 approved merges on the two reference repositories |
| F3 | A reverted shadow decision has no effect | 5 agreed and 3 reverted: eligible, no blocker |
| F4 | Known policy versions live in memory. After an edit and a restart, every earlier record is of an unknown version | 20 agreed, a `description` edit, a restart: 0 |
| F5 | A demotion is lifted by any later tightening, compared with the relaxed class and not with the class last served live | `shadow` → `live` by hand (demoted) → 5 lines instead of 10: live, no evidence |
| F6 | With no earlier snapshot in memory, a repository file's `mode: live` is served as written | A restart while the file is invalid, then a valid file: live, no evidence |
| F7 | `mergepolicy.ClassChange` does not compare `requires` or `evidence` | Removing `requires: [tests]` reads as a tightening |
| F8 | Central promotion returns the newest pull request of a fixed branch, open or not | After one closed promotion, **Promote to live** answers that one forever |
| F9 | The breaker reads the factory's own reverts and `factory/revert-of` only | By trace: a maintainer's GitHub Revert does not pause the policy |
| F10 | One comment per judged head | Up to 23 on one Renovate pull request, median 3 |

Three programs count agreement: the factory, `scripts/public-record.py` and `scripts/shadow-merge-tally.sh`. They do not agree on F1, on versions, or on
which records count.

## Decisions

"Assumed" rows were listed to the owner at Q15 and accepted.

| # | Decision | From |
|---|---|---|
| EP1 | **An approval is agreement** when the merged commit is the one the policy judged | Q4 |
| EP2 | **Every approved merge is judged by the policies first**, for the record only. It never delays or changes the merge | Q4 |
| EP3 | **A wrong call restarts the count.** Only decisions merged after it count. No exception is needed to recover | Q5 |
| EP4 | **Two things are a wrong call in shadow:** a revert of the merge (drills excluded), and a maintainer's *request changes* on the judged commit | Q5, Q6 |
| EP5 | **Other changes and closures cost nothing** and are shown on the policy's page | Q6 |
| EP6 | **Policy versions survive a restart**, in the `Repository` status | Assumed |
| EP7 | **A repository's own file never goes live by a hand edit**, first read and restart included. Central config is trusted as today | Assumed |
| EP8 | **Every field of a policy is compared**, or named as not affecting a merge | Assumed |
| EP9 | **A promotion reuses an open pull request only** | Assumed |
| EP10 | **GitHub's Revert button counts for the breaker** | Assumed |
| EP11 | **One decision comment per pull request, kept up to date.** A new one only when a person becomes needed | Q14 |
| EP12 | **Two counters, one set of examples.** `shadow-merge-tally.sh` is removed | Q7 |
| EP13 | **The rules apply to past pull requests** | Assumed |

### EP1 and EP2: approvals

- **Agreed** needs both, in comments the factory App wrote: the policy's `shadow_would_arm` record on head H, and `arm:maintainer_approved` on H, merged at H by the
  merger. The label `factory/approved-merge` is not read: any writer can set a label.
- **Judging on approval.** When the decision is an approved arm and the diff is read, the policies are judged on the same inputs without the approval. Each shadow policy that
  holds writes its usual record beside the approval's. A policy whose own check is still running is not judged: the merge does not wait.
- An unattended merge under a live policy is still `autoMerged`, never agreed.

### EP3 to EP5: wrong calls

```mermaid
flowchart LR
  J["Policy judged commit H:<br/>would merge"] --> Q{"What did people do?"}
  Q -- "merged or approved H" --> A["agreed, +1"]
  Q -- "requested changes on H" --> W["wrong call:<br/>count restarts"]
  Q -- "other commit merged, or closed" --> N["shown, no effect"]
  A -- "reverted later" --> W
```

- **When.** A revert counts from the moment it merges, at once: no maturity window applies to a wrong call. A request for changes counts from its submission. The restart point is the
  latest of them.
- **Who.** A request counts from a login in `maintainers`, on a review whose commit is H. A later approval by the same person does not erase it.
- **Reverts** are found as today: GitHub's revert body or `factory/revert-of:#N`, drills excluded.
- **Live policies** use the same rule for the merges their monitor judges: a revert, a regression or a confirmed follow-up is a wrong call at its own time. The `bad_outcome` blocker goes away.
  `below_minimum` says it instead: "2 of 5 agreed since the wrong call on #412".
- The policy's page shows the wrong call that restarted the count, with its link, and counts "changed" and "closed" beside it.

### EP6: versions

`Repository.status.classes[].versions` holds the last 10 resolved versions of each class: short hash, the class as resolved, first seen. The evidence service seeds its known versions from it. The comparison is
unchanged: a record counts unless the current policy is a relaxation of the version it was made under. So a `description` edit keeps every record, a tightening keeps them, a loosening
restarts from the records made since.

Past 10 versions the oldest is dropped, and its records stop counting: the safe side. The page says how many records an unknown version hides.

### EP7 and EP8: hand edits

- The watcher keeps, with a demotion, **the class last served live**, not only the relaxed one. A later edit lifts the demotion only when it is no relaxation of that class. With none, because
  the class was in shadow, only a promotion lifts it.
- **No earlier snapshot** means no proof. A `live` class then serves in shadow unless `status.classes[]` says it was served live under the same version, or a merged promotion is recognised (RP2).
- **A platform's `Repository` binding is not affected.** Whoever edits it already decides what the factory may do. `docs-links` on cloud-native-ref stays live.
- `ClassChange` compares every field of a class. A test walks the struct and fails on a field that has neither a comparison nor a line in the "does not affect a merge" list.

### EP9 and EP10

- The lookup asks for an **open** pull request, into the branch GitOps names. The branch name carries the base commit's short SHA, as repository-held promotion already does.
- `evidence.RevertRecords` feeds the breaker's ledger, so a native revert of a policy's merge counts like the factory's own, by the same body rule, drills excluded. It counts once merged, not when opened: anyone
  who can open a pull request could otherwise pause a policy. The ledger reads GitHub once per process today, so these reverts are read again every five minutes.

### EP11: one decision comment

- The factory edits its newest decision comment on the pull request. The visible text is the current decision. The hidden records of earlier decisions stay, oldest first, with a folded line "Earlier decisions".
- **A new comment** is posted when the decision needs a person and the previous one did not, or needs them for another reason: GitHub notifies nobody of an edit. That comment is then the one kept up to date.
- Readers take the **last** record of a policy in the thread, so older comments stay valid evidence. Records are dropped oldest first past 60,000 characters, never the last one of a policy.
- A failed edit posts a new comment. An edit is retried like any narration.

### EP12 and EP13: the counters

- `scripts/shadow-merge-tally.sh`, its test and its fixtures are deleted. The docs and alert texts name `maku policy explain owner/name <policy>`.
- `scripts/public-record.py` stays, since it may read public data only. It learns EP1 and EP4. It has no policy versions, so its *agreed* is about people, not about promotion, and the page says so.
- **One file of example pull requests with the expected counts** is read by a Go test and by the script's test. A new rule starts by adding an example there.
- The published record is computed again. The page gets one dated line saying the rule changed and what moved.

## Overlap with the designs of the same day

[Measured error rates](2026-12-23-measured-error-rates-design.md) and its sibling plans were decided the same day in another session, and merged first (#1117). Neither set knew of the other.
**The owner settled the first two rows on 23 December.** Pull request 3 comes after measured error rates, and the script goes last. Pull requests 1, 2 and 4 depend on neither.

| Subject | Here | There | State |
|---|---|---|---|
| A bad outcome and promotion | The count restarts, and `bad_outcome` stops blocking (EP3) | It blocks promotion, "as today" (D2, decision 4) | **Settled: the count restarts, and nothing blocks** |
| `scripts/shadow-merge-tally.sh` | Deleted (EP12) | Extended by [measured error rates](../plans/2026-12-23-measured-error-rates-plan.md), [the rendered proof](../plans/2026-12-23-rendered-update-proof-plan.md) and [the live prose audit](../plans/2026-12-23-live-prose-audit-plan.md) | **Settled: deleted**, after the live prose audit, once its replacement gives the same figures |
| An approval is agreement | EP1 | D1, the same rule | Agreed, but built twice. The one that merges second drops its version |
| A pull request changed before its merge | Shown, no effect on the count (EP5) | "Wrong" in the published agreement rate, which gates nothing | Compatible. The page must say which is which |
| Merges by Renovate itself | Not covered | Never a person's agreement, in the gate or on the page | Theirs applies |
| `factory/wrong` | Left for later | Built by the live prose audit | It restarts the count too, as a third kind of wrong call for EP3 |

## Alternatives refused

| Instead of | Why not |
|---|---|
| EP2: count only approvals given after a judgement | 25 of 33 approvals would still count for nothing |
| EP3: block until a maintainer lifts it | One early mistake needs manual work after 50 good decisions |
| EP3: a success rate | At 5 to 20 decisions one revert fails any useful rate, and it is harder to explain |
| EP5: every change or closure is a wrong call | Of 7 closures, at least 4 were duplicates, drills or test campaigns |
| EP6: a ConfigMap | A second place for a repository's state. Demotions and valid files are already in the status |
| EP12: one Go program for all three | The largest change, and it rewrites a script published this month |

## Acceptance

1. Twenty merges approved at the judged commit give `agreed=20`. A merge at another commit gives none.
2. An approval given before the gate's first decision leaves a record for each shadow policy that holds, in the same reconcile as the merge.
3. Five agreed, then a revert: `0 of 5`, naming the reverted pull request. Five more: eligible again, with no exception.
4. A maintainer's request for changes on the judged commit restarts the count. A closed duplicate does not.
5. Twenty agreed, a `description` edit, a restart: 20.
6. `shadow` → `live` by hand → one line tighter: still in shadow. The same after a restart with an invalid file between.
7. Removing `requires`, or lowering `evidence`, on a live class demotes it.
8. After a closed promotion, **Promote to live** opens a new pull request.
9. A native revert counts for the breaker's window.
10. Twenty heads judged on one pull request with the same outcome leave one decision comment, with twenty records.
11. The Go counter and the public record give the expected counts for every shared example.

## Rollout

| Pull request | Holds | Needs |
|---|---|---|
| 1. Hand edits | EP7, EP8 | Nothing: a safety fix, first |
| 2. Versions | EP6 | 1, which adds the status row of a repository's own policy |
| 3. The count | EP1 to EP5, EP12, EP13 | MS3 and MS5 merged; 2 |
| 4. Promotion and breaker | EP9, EP10 | Nothing in behaviour. Its diffs overlap 3: the plan gives the variant for merging it first |
| 5. One comment | EP11 | 3 |

**Upgrade notes:** a repository file already `live` by a hand edit, with no recorded promotion and no served-live status, serves in shadow after the upgrade. The same holds after every restart for a repository declared only in the factory's
config file: it has no status to keep the proof. Counts move on the first read.

## Small fixes carried by these pull requests

From the audit, each with its own test: a non-ASCII character before `mode:` breaks a repository's whole report; the printed `gh pr create` command is not safe to paste in a shell; a truncated label history
under-counts reverts; the web exception form asks for 20 on a policy that needs 5.

## Not here

`factory/wrong` (CS6), audited prose (CS4) and unchecked policies (CS2) have [their own plan](../plans/2026-12-23-live-prose-audit-plan.md). Sensitive kinds (CS5) are designed, not built. EP3 is where `factory/wrong` plugs in.
