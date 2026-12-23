# Merge gate safety: design

**Status:** decided with the owner (grilling session, 2026-12-23). MS1 and MS2 ship with the pull request that publishes this page. Planned in
[its plan](../plans/2026-12-23-merge-gate-safety-plan.md), whose prototype corrected MS1, MS3, MS5 and MS6 where marked by the plan's deviations.
**Scope:** `internal/factory/mdlinks`, `internal/factory/reconciler` (`select.go`, `arm.go`, `gate.go`, `merge.go`),
`internal/factory/narrate`, and the reader pages that describe `links-only`, `requiresApproval` and `ci_wait_expired`.
**Builds on:** [merge policies review](2026-11-14-merge-policies-review-design.md) (MR1 to MR14) and
[trust and usability](2026-11-24-merge-policies-trust-and-usability-design.md) (MT1 to MT4). None of their decisions changes.
**Siblings:** [evidence and promotion](2026-12-23-evidence-and-promotion-design.md),
[workflow guarantees](2026-12-23-workflow-guarantees-design.md), and a plan without a spec for onboarding and docs.

Facts are as of `9fe288c3`, 2026-12-23.

## Conclusion first

The gate has two holes and one ordering fault. The `links-only` shape accepts a link that leaves the host. A guard
is skipped when its policy cannot merge anyway. And a policy that is paused, or at its daily cap, decides on a diff
nobody read. All three are fixed inside the existing decision, with no new setting, reason code or resource.

## What is wrong today

Each row was reproduced by a failing test in a scratch copy.

| # | Fault | Effect |
|---|---|---|
| F1 | `mdlinks` reads targets with a regular expression and compares them undecoded | `docs/x.md` → `&#104;ttps://evil.com/x` is "relative to relative". GitHub renders it as an external link (checked with its Markdown API). `[WARNING]: never run this` → `always run this` is a "retarget" |
| F2 | An external link may move anywhere on its host, four hosts apart | `pypi.org/project/requests` → `requestz` passes |
| F3 | The diff is read only after a first pass says `arm` or `shadow`. Conditions on the diff hold vacuously until then | A paused or capped live policy ends the first pass as `class_paused` or `auto_merge_cap`, so the diff is never read |
| F4 | From F3: every diff looks like that policy's | Other live policies are blocked. A Go-only change is recorded under `docs-links`, and a maintainer merging it can close that policy's breaker. Shadow policies record `shadow_would_arm` with `files=-` |
| F5 | `withApproval` acts on `arm` and `shadow` verdicts only | A live policy's `requiresApproval` is ignored when that policy is paused, capped, or has no reviewer verdict. A stricter policy then merges the path |
| F6 | Only the deciding policy's record carries `resolved=` | A second shadow policy that holds gains no evidence, ever (ai-native-ref #448) |
| F7 | `unreported()` reads the predicted class, not the deciding policy | `ci_wait_expired` says "checks that had not reported as completed: ." and names none. One shadow policy's missing check holds a pull request for 24 hours |

**Exposure.** Where a live policy has reached its cap, F3 applies to every later agent pull request of that day. F1 is backed by a
reviewer on `standard`, and by CI's link check. A task pinned to `quick` has the link check only. A task with findings is judged on its
own policy (`selectsOne`), so F3 does not reach it. None of the 138 recorded shadow decisions has an unread diff: no evidence needs repair.

## Decisions

Q numbers are the grilling's. "Assumed" rows were listed to the owner at Q15 and accepted.

| # | Decision | From |
|---|---|---|
| MS1 | **`links-only` compares two parsed documents.** goldmark, already in `go.mod`, with GitHub's extensions. Only link, image and definition targets may differ | Q2 |
| MS2 | **An external retarget needs a reviewer's approval.** Relative targets, and an archive copy of exactly the old target, still pass on the mechanical check alone | Q3 |
| MS3 | **No policy decides on a diff it has not read.** Applies to every decision that names a policy: arm, shadow, pause, cap, missing verdict, missing stage, pending check | Assumed |
| MS4 | **A live policy's `requiresApproval` is read as soon as its declared conditions hold**, before its verdict, stage, pause and cap rows | Assumed; the owner's rule of 2026-11-24 |
| MS5 | **Every shadow policy that holds records its own version** (`resolved=`, `policygen=`, `repogen=`) and its own reason. Today every one after the first is written `shadow_would_arm`, even when it would have asked for an approval (`merge.go:574`) | Assumed |
| MS6 | **A shadow policy waits at most 30 minutes** for a check of its own, counted from the moment the required checks are green | Assumed |
| MS7 | **`ci_wait_expired` names the checks of the policy that waited** | Assumed |

MS5 ships with MS3, never before it: with `resolved=` on every line, the false records of F4 would count toward promotion.

### MS1: what `links-only` accepts

1. **Files.** Only `.md`. The same files on both sides, each one changed. `.mdx` no longer qualifies: no parser here reads it
   as its renderer does. `class_mismatch`, as for any other file.
2. **Front matter** (a `---` or `+++` block at the first byte) is byte-identical.
3. **The trees are equal**: node kinds, order, attributes, titles, text. Raw HTML, HTML comments, code spans and code blocks count
   as text. An autolink's target is its text, so changing one is a change of text.
4. **Every byte outside a target is equal.** This refuses edits a tree does not show, such as trailing spaces. A definition nobody uses
   holds no target, so changing one is a change of text.
5. **A target moves only when its old and its new form are plain, as written in the file**: ASCII letters, digits, `-._~/%#?=&+`, one level
   of parentheses, and `:` in `https://` alone. Any other target is text, so it may not move. An allowlist, because three readers matter:
   GitHub's parser, Hugo's, and kramdown, the default one of GitHub Pages. Each review round found another form that one of them reads
   differently from the others. *Ruled on 2026-12-23, in the third review round of the first pull request.*
6. **An absolute target with a `.` or `..` path segment is refused**, percent-encoded ones included. A relative target may use `../`, but
   **may not climb above the repository's root**: from a README on GitHub, enough `../` open another owner's repository. The target is
   resolved from its file's path, percent-decoded. *Ruled on 2026-12-23 after the review of the first pull request.*
7. **A relative target holds no `//`, no `www.` and no HTML attribute** (`href=`, `src=`, `on…=`): where a reader takes the link for text,
   these make another link by themselves.
8. The rest of the retarget rule stands: `https` only, same host, same owner on the four user-owned hosts, no userinfo, no control characters.
   An archive's `<time>` is digits, or it could name another site.
9. **A diff too costly to parse is refused unread**: about 1 MB of pages in all, or one block of about 40 KB with no blank line. The gate
   decides one pull request at a time, and the parser took a minute on some pages of 100 KB.

**What this costs:** a repair of a link whose target holds an `@`, an accent, an apostrophe, a bracket or a port waits for a maintainer.

`Targets` keeps its signature for the dead-links intake and the oracle, and returns decoded targets from the same parse.
One reader of links means the finding, the oracle and the shape cannot disagree.

**Accepted as a result, refused today:** links in lists nested four spaces deep, and targets with parentheses.

**Still refused:** a Hugo `{{< relref >}}` target. It is not a Markdown link, so a change to one is a change of text. Maku's own site uses
them, so `docs-links` covers only its plain links.

### MS2: which retargets need a reviewer

| Change | Merges on the check alone |
|---|---|
| Relative → relative, inside the repository | Yes |
| `https` → `web.archive.org/web/<time>/<exactly the old target>` | Yes |
| `https` → `https`, same host (and owner, where owners exist) | Only with a reviewer's approval |
| Anything else | No: `class_mismatch` |

A workflow with a reviewer already requires its approval, so `standard` and `careful` do not change. Under `quick`, the third row
ends `reviewer_verdict_missing`, an existing reason. An adopted class cannot use `links-only`.

### MS3 and MS4: the order of the decision

```mermaid
flowchart TD
  F["Rows no policy changes<br/>base, author, CI, approval, evidence"] --> D["Read the diff, once per head"]
  D --> C{"Declared conditions hold?<br/>files, caps, shape, checks"}
  C -- no --> R["Refused: listed as considered"]
  C -- "a check is pending" --> W["Wait: live up to awaitingCIFor,<br/>shadow up to 30 min"]
  C -- yes --> G{"Live, and requiresApproval<br/>not satisfied?"}
  G -- yes --> H["A maintainer decides:<br/>approval_required"]
  G -- no --> E{"Stages and verdict present?"}
  E -- no --> R
  E -- yes --> P{"Paused or at its cap?"}
  P -- yes --> S["This policy decides:<br/>class_paused, auto_merge_cap"]
  P -- no --> A["arm, or shadow_would_arm"]
```

- **Unchanged:** the strictest live policy that holds still decides, and no looser one takes over when it is paused or capped (MR1). The
  difference is that it must hold on the real diff first.
- **Cost.** One diff read per head for tasks that end paused, capped or waiting. A waiting task is polled, so the diff of a head is kept in
  memory for the wait. The cache is bounded, and a miss reads again. The pass that merges always reads the diff again: a merge never rests
  on a kept one.
- An unreadable or oversized diff keeps today's reasons, `diff_unreadable` and `patch_too_large`, and names no policy when the diff picks it:
  a maintainer's merge of it would otherwise count for that policy.

### MS6 and MS7: waiting

A live policy's check keeps the full `merge.awaitingCIFor`, 24 hours by default, because the merge depends on it. After 30 minutes a shadow
policy's pending check stops holding the task: the policy is listed as considered, `docs:holdout_pending`, and the pull request goes to whatever
decides without it. That pull request then gives that policy no evidence, so a shadow policy whose check always ends more than 30 minutes
after the required ones is never promoted until that check is faster. This covers `holdoutChecks`. A release age keeps its own bound: it runs
for days by design. 30 minutes is a constant, not a setting.

## Alternatives refused

| Instead of | Why not |
|---|---|
| MS1: refuse the known bypasses in the pattern | Each Markdown quirk is a new hole. Fourteen variants passed |
| MS1: keep both, and require both to agree | Two readers to maintain, and valid edits stay refused |
| MS2: a longer list of hosts | Never complete: every registry and gist host needs its own rule for what an owner is |
| MS2: no external retarget alone | Refuses cloud-native-ref #2520, the one ordinary unattended merge |
| MS3: read the diff only on a pause or a cap | Leaves the same fault for the missing-verdict, missing-stage and waiting paths |

## Acceptance

1. Every variant of `TestAuditBypass` that changes a host, an owner on the four user-owned hosts, prose or code is refused. A move inside any other
   host needs a reviewer. Every existing `TestLinksOnly` case keeps its
   result, `.mdx` apart.
2. With `docs-links` paused or capped, a prose change merges under a live `docs`. A Go-only change ends `no_policy_matched`, and merging it
   leaves the breaker of `docs-links` open.
3. No record carries `shadow_would_arm` with `files=-`.
4. A live policy's `requiresApproval` holds the pull request in all four cases: reviewed, `quick`, paused, capped.
5. A diff that satisfies two shadow policies writes two records, each with its own `resolved=`, and both count.
6. A shadow policy's check that never reports delays a hand-off by 30 minutes at most. The record names it: `ci_wait_expired` on a task with one
   policy, `considered=<policy>:holdout_pending` where the diff picks among several.
7. A waiting task reads a head's diff once.

## Rollout

Three pull requests, each releasable as a patch: links (MS1, MS2), decision order (MS3 to MS5), waiting (MS6, MS7). The first closes the
exposure, so it goes first. `docs-links` stays live meanwhile: the owner's reviewer and link check cover it.

## Grilling record

The three specs share one session. Q1: three specs and a fix list, in this order. Q2, Q3: here. Q4 to Q7 and Q14: evidence and promotion.
Q8 to Q11: workflow guarantees. Q12, Q13: the onboarding plan. Q15: the assumptions, accepted together.

## Not here

What counts as evidence, promotion, the breaker's inputs: the evidence spec. How the gate knows a stage ran: the workflows spec.
`semver-patch` accepting numbers that are not versions: a GitHub issue, since the shipped `deps-patch` also restricts the author, the files' number and the lines.
