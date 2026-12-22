# Maku on its own repository, and the public record: design

**Status:** design; carries decisions A4 and A5 of the
[adoption programme](2026-12-22-adoption-programme-design.md). **Scope:** which changes to `Smana/maku` Maku
itself writes, what it may never touch, and a public page with the results. **Two repositories:** the
`Repository` object lives in `ai-native-ref`; everything else is here.

Facts are as of `0249a9b3`, 2026-12-22.

## Conclusion first

The setup exists and is unused. `Smana/maku` has been bound to the `gcp-0` factory since 7 December
(`tooling/base/agent-factory/resources/repository-maku.yaml` in `ai-native-ref`), with every policy in shadow. No
issue here has ever carried `factory/ready`. So the work is to protect the sensitive paths, feed it suitable
issues, and publish what happens.

| Public record on 22 December | Count |
|---|---|
| Pull requests written by Maku and merged, three other repositories | 174 (59, 58, 57) |
| Merged with nobody clicking | 3 |
| Of those, rollback drills | 2: one opened as a drill, one reverted by a drill |
| Merged in Maku's own repository | 0 |
| Shadow decisions on merged pull requests: merged as judged, or changed first | 34 and 5 |
| Finished or closed tasks, and how many carry a price | 327, and 111 |

"Agents earn the right to merge" currently rests on one ordinary unattended merge. The page says so.

## M1. What Maku may work on here

| Kind of change | Starts |
|---|---|
| Documentation, dead links, typos | Now. Policies `docs-links` and `docs`, in shadow |
| Small bugs with a failing test described in the issue | Now, human merge |
| Dependency patches from Dependabot | Later: adopted classes read a bot's pull requests, and this repository groups its updates. Decide after the first month |
| Features, refactoring across packages | Not in this programme |

A maintainer chooses each issue by labelling it. Nothing starts from an outsider's issue on its own.

## M2. What stays human-only

The factory's shared `mergeGuardrails.protectedFiles` already covers `.github/`. This repository adds the code that
enforces the promise the product makes:

| Area | Paths |
|---|---|
| Merge decision | `internal/factory/config/`, `internal/factory/reconciler/`, `internal/factory/mergepolicy/`, `internal/factory/filefence/`, `internal/factory/semverdiff/`, `internal/factory/decision/`, `internal/factory/evidence/`, `internal/factory/promote/`, `internal/factory/fence/` |
| Tokens and identity | `internal/factory/minter/`, `internal/authn/`, `internal/github/`, `internal/httpx/`, `internal/tlsreload/` |
| Money | `internal/factory/ledger/`, `internal/factory/meter/`, `internal/factory/killswitch/`, `charts/`, `api/` |
| Data safety | `internal/redact/`, `internal/store/` |
| Supply chain | `hack/`, `images/`, `scripts/`, `go.mod`, `go.sum`, every lock file |
| The public record | `website/data/record.json` and its list of sources: an agent does not edit its own results |

**Protected means:** no policy can merge a change that touches one of them, whatever its mode, so a maintainer
reads and merges it. It does not stop an agent from proposing one. An issue that asks for such a change should
not be labelled; the issue template says so.

**Where the list lives.** `Repository.spec` has no repository-wide list, and the shared `mergeGuardrails` would also hold
other repositories: RunLore has its own `hack/` and `internal/redact/`. So `docs-links` and `docs` are bound explicitly,
in shadow, with one shared list, as `cloud-native-ref` already does. A path protected by one binding stops every merge
the factory could make in that repository, one a maintainer approved included. A policy with no binding cannot go live.

## M3. The first batch

Ten open issues, small and already described, chosen by the owner from the 29 open ones. Candidates that fit M1:
#949 (a sorting bug in the UI), #943 and #942 (wording of a status), #904 (a diagram), #877 (letter case in names).
Not candidates: #947, #946, #941, #940, #939, #944 (budgets, harness, factory, wiring).

**Pace:** at most two at a time and five merges a day, the existing default. Stop and look after the first ten:
if fewer than six merge without a maintainer's rewrite, fix the cause before labelling more.

## M4. The public record

A page at `/docs/concepts/record/`, linked from the homepage, the README and the Compare page.

| Figure | Source, readable by anyone |
|---|---|
| Pull requests written and merged, per repository | GitHub search: author is the agents App |
| Merged by a policy with nobody clicking, per type of change | Label `factory/auto-merged:<policy>` |
| Merged after a person approved | Label `factory/approved-merge` |
| Reverted, drills counted apart | Labels `factory/revert-of:#N` and `factory/drill` |
| Shadow decisions: agreed, changed | The factory's own comments on each pull request, compared with the commit that was merged |
| Closed without merging | GitHub search |
| Median cost of a finished task, and the share of spend on tasks that did not finish | The factory's closing comment on each issue. Older comments give tokens and no price, so the page prints how many tasks have one |

**Rules.**

1. **Collected by a script, from public data only**: `scripts/public-record.py` reads the repositories named in
   `website/data/record-sources.json` and writes `website/data/record.json`, which the page renders. Anyone can run it and
   get the same numbers. It refuses a private repository. The private room log is not a source.
2. **Bad numbers stay.** The page shows reverts, unmerged work and spend with nothing to show for it, next to the rest.
3. **A figure that cannot be read is shown as "not measured"**, never as zero. The zeros `scripts/shadow-merge-tally.sh`
   prints today are such a case: `gh` returns the factory's login without its `[bot]` suffix, so the tally drops every
   comment it should count. The plan fixes it, because promotion evidence is read from the same script.
4. **Monthly**, by a pull request a person merges. Old months stay on the page.
5. **Drills are never counted as earned merges.**

**Page order:** one sentence with the current month's result, the table per type of change, what went wrong this month,
how to reproduce it.

## M5. When a policy goes live here

By the documented promotion, with no shortcut: enough agreed shadow decisions, a passed rollback drill, and a pull
request that a maintainer merges. The page records the date and the evidence. `docs-links` is the likely first. The
programme does not depend on it happening by March.

## Acceptance

1. A pull request that touches `internal/factory/ledger/` is held for a person by every policy, proven on a test pull request.
2. Ten labelled issues have finished, merged or not, and the page shows both.
3. Running the collection script twice on the same day gives the same file.
4. The page names the two drills as drills.

## Out of scope

Rewriting old factory comments, publishing rooms, dollar figures from private repositories.
