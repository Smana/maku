# The finish-line batch: design

**Status:** decided with the owner (grilling session, 2026-12-16); not built.
**Scope:** `internal/factory/fmetrics`, `internal/factory/stages`, `internal/factory/reconciler`
(`implement.go`, `team.go`, `merge.go`, `arm.go`, `reconciler.go`, `watch.go`, `text.go`,
`modelhold.go`, `outcome.go`), `internal/factory/reasons`, `internal/factory/narrate`,
`internal/factory/meter`, `internal/factory/config`, `api/factory/v1alpha1` (merge path on the
Task status), `internal/summary`, `internal/roomview`, `internal/runctl` (`pod.go`: the cap in
the pod), `images/maku-harness` (`agent_run.py`, `loop_policy.py`), `images/maku-opencode`,
`internal/app` + `internal/maku` (`maku approve`), and the reader pages
(`use/workflow/merging.md`, `use/workflow/when-things-go-wrong.md`,
`use/workflow/following-and-steering.md`, `reference/budgets.md`, `reference/metrics.md`,
`reference/cli.md`, `status.md`).
**Not here:** everything listed under [Left out](#left-out).

**Sources:** [Maku versus Devin Copilot Warp Amp](../reports/Maku%20versus%20Devin%20Copilot%20Warp%20Amp.md)
(the 16-item ranked list this batch is cut from), the
[headlamp-crossplane-trace friction report](../reports/headlamp-crossplane-trace-friction.md),
the case study `website/content/docs/use/built-with-maku.md`, and two code and dogfood
fact-finding passes at `ffd02aeb` summarised under [Evidence](#evidence).

## Goal

**A task reaches a normal, non-admin merge, and less of the money spent goes to work that never
merges.** Nothing else qualifies for this batch: a change is in only if it can move one of the two
exit numbers below.

## Evidence

The report's "6 of the 8 itemised merges needed `--admin`" understated the problem. Rebuilt from
the dogfood repository (`Smana/headlamp-crossplane-trace`, 41 agent PRs on v0.61.x, `gcp-0`):

| Cause of the 40 bypass merges (only #5 went through the merger) | PRs |
|---|---|
| Implementer run token-capped at or just after opening the PR, so no reviewer ran | 14 |
| Reviewer ended `no_verdict` or failed (one certain provider 429, others unknown) | 7 |
| Revision run budget-stopped after the reviewer asked for changes | 1 |
| `stalled` after the PR opened (judge loop, #941) | 1 |
| By design: `skill_path` / `gate_path` | 4 |
| Normal path open (reviewer approved, factory asked for an approval), maintainer merged directly | 8 |
| Maintainer merged ~2 min after the PR opened, before the reviewer finished | 4 |
| `changes_requested` hand-off printed `--admin` instructions | 1 |

The owner's reason for the 12 voluntary bypasses: approving was slower than `gh pr merge --admin`.
A GitHub review triggers no reconcile; the factory sees it on the 30 s task poll, or the 5-minute
`escalatedPoll` for an Escalated task.

Unmerged spend: $34.12 over 15 tasks that never had a PR. About $28 was per-run token-cap stops
(`budget-run`), most of them paid twice through `/factory retry deeper`; $3.14 the no-commit
watchdog; $1.21 a provider billing refusal. Every retried run started over: the SIGTERM
`checkpoint()` cannot push because the egress proxy refuses a terminating pod
(`internal/egressproxy/index.go:119`), and the retry brief never mentions the branch. The one run
that resumed on pushed work cost about $0.22 against $0.55 to $1.95 for a restart.

Caps: the token cap bound every stop at 18 to 33 % of the dollar cap shown on the plan card
(blended price about $0.34 per million tokens against the $1.70 reference that converts token caps
to dollars). On `standard` the task cap is exactly two run caps, so a revision, which needs a whole
run left, never fits after one near-cap run and a review (#945).

## Exit criterion

Over the **next 10 slices of headlamp-crossplane-trace on `gcp-0`**, on the **committed budgets**
(`standard` $2.55 run / $5.10 task, `careful` → `frontier` $6.80 / $13.60, declared in git before
the run and not edited by hand during it):

- **zero `bypass_merged`**; by-design by-hand merges are counted separately as `by_hand_merged`;
- every other merge made by the merger after `maku approve` or a GitHub approval;
- **unmerged spend under 20 %** of total (36 % before);
- both numbers read from `maku stages`.

The owner commits not to use `gh pr merge --admin` during the re-run unless the factory says the
PR is by-hand. A slower or blocked normal path is recorded as a finding and fails the criterion
honestly. The re-run starts only once the whole batch, released under one tag, runs on `gcp-0`.

## Decisions

Numbered as asked in the session. Later answers amend earlier ones where noted.

1. **Batch goal: the finish line.** Judged on the existing user's loop, not on a first outside
   adopter or on surface removed.
2. **Exit proof: a dogfood re-run**, about 10 real slices, measured, written into the case study.
3. **Strict scope.** A change enters only if it can move the bypass count or the unmerged share.
   Subtraction (CLI diet, hiding unproven features, one product name, residue) is its own later batch.
4. **Re-run target:** the next ~10 slices of headlamp-crossplane-trace on `gcp-0`, same workflow
   ladder. Budgets: see D21.
5. **Provider errors:** rate limits are retried automatically with backoff and do not count as a
   task attempt; billing and auth failures stop at once and are named as the provider's, never as
   task budget. The mechanism is fixed by D19.
6. **Watchdog:** warns the agent before it stops. Amended by D14: if it does stop, it also saves.
7. **Seconds-fast acknowledgement (report item 4) waits** for a later batch.
8. **The exit numbers are instrumented**, scrapeable and visible in the CLI, so any adopter reads
   the same numbers. Shape fixed by D23.
9. **Why the voluntary bypasses happened:** approving was slower than bypassing. The normal path
   must become at least as fast.
10. **`maku approve <room>` only, no buttons.** It prints the head and the evidence summary, and
    posts `event=APPROVE, commit_id=<head shown>` through the developer's own `gh` login. No new
    OAuth client. The room and Slack buttons of the 9 December approval design wait.
11. **Dollars are the binding cap whenever the model has a price**, for runs and tasks; the token
    cap applies only to unpriced (for example self-hosted) models. The number on the plan card is
    the number that stops the run. This matches the comment in the reference cluster's factory
    config (ai-native-ref `tooling/base/agent-factory/resources/factory.yaml:123-124`: "runTokens/
    taskTokens apply only to a run or task the meter cannot price"), which the meter does not honour
    today; maku's own `reference/budgets.md:10-12` says the opposite (#465) and is rewritten.
12. **One wrap-up warning at about 80 % of the binding cap.** The cap is passed into the pod; the
    harness computes its own usage from the response stats it already reads and sends one message:
    commit, push and open the pull request now with what works, and say what is left. It reuses the
    scoper's nudge-then-stop pattern. The meter's revocation stays as the backstop.
13. **A run stopped with its pull request already open goes to the reviewer** instead of escalating,
    for `budget-run`, `stalled` and `not_met`. A stopped run never reports its head, so the factory
    vouches for it itself with the checks it already runs before a merge: every commit carries an
    `Agent-Run` trailer of the task's runs and every push is the agents App's. If those checks
    fail, the PR stays by-hand as today. The reviewer decides whether the work is complete.
14. **A stopped run without a pull request leaves its work on the task branch.** At its cap, and on
    a watchdog stop, the harness interrupts the agent, runs the existing `checkpoint()` while the pod
    is still alive, and exits. The next run's brief says "continue from the branch, do not start
    over". **No change to the egress proxy.**
15. **A revision is admitted like a reviewer:** it needs a quarter run left, and its cap is clamped
    to what remains of the task budget, so it can never push the task past its cap.
16. **Fast merge after approval.** `maku approve` asks the factory to re-read that task at once (a
    Task annotation, so an ordinary reconcile) and stays attached until it prints "merged" or the
    exact reason it cannot. An Escalated task with an open PR is read on the 30 s task poll instead
    of every 5 minutes, which also stops hand merges being recorded as `cancelled`. No webhook, no
    public endpoint.
17. **Approval any time after the implementer has ended.** `maku approve` shows the head and the
    evidence so far, including "reviewer still running"; on confirmation it posts the approval,
    stops the reviewer run to save its spend, and the merger merges. The rule that an approval
    counts only a minute after the last pushing run ended stays; the command waits it out.
18. **`skill_path` and `gate_path` stay by-hand** as a security control. The gate decides the path
    before asking for anything, so the first message says "this one is yours to merge, and why";
    `merging.md` and `when-things-go-wrong.md` are corrected to match the code. By-design merges
    are counted separately (D23).
19. **The reviewer reuses the existing provider-error hold** (`modelhold.go`: classification,
    backoff 1, 2, 4, 8, 16, 30 min, at most 6) unchanged; `reviewing()` gains the missing
    `ModelUnavailable` branch. One policy for every role; supersedes "2 tries" in D5. While a
    reviewer is held, `maku approve` still works.
20. **Every stop names its true cause and the one normal next move, on the PR.** Eight fixes in one
    slice:
    1. a budget-stopped PR gets a factory comment and a `maku/merge-gate` status on the PR itself;
    2. the escalation comment says that approving the head returns the task to the gate;
    3. a provider billing hold is no longer overwritten by `budget-task` (#945);
    4. `retry deeper` is never advised on `careful`, where it is a silent no-op;
    5. a pod deadline is narrated as a deadline, not "the sandbox failed on its own" (#156);
    6. a `changes_requested` hand-off says "approve again", not `--admin`;
    7. a reviewer rate limit is narrated as `model_unavailable_quota`, not `no_verdict` (#943);
    8. a hand merge after escalation clears the stale next step and is recorded as merged (#942).
21. **Re-run budgets are the committed values, frozen** (see [Exit criterion](#exit-criterion)).
    The out-of-band $5.00 and $8.50 caps seen on 15 December are not used. If a slice does not fit,
    that is a finding.
22. **A budget stop without a PR advises: retry once, then split.** First stop: "work is saved on
    the branch; `/factory retry` continues from it". Second budget stop on the same task: "this task
    is too large for one run; split the issue", with what was done so far. `retry deeper` remains a
    command but is never what a budget stop recommends.
23. **No new metric family.** The `human_merged` value of `pr_outcomes_total`'s `outcome` label is
    split into `human_merged` (a maintainer merged a head they had approved), `by_hand_merged`
    (a by-design by-hand path) and `bypass_merged` (no approval of the merged head). The Task
    records how it was merged. `maku stages` gains two lines: merges by path, and the unmerged share
    of spend (from `task_usd_total` by outcome).
24. **Exit criterion and the owner's commitment** accepted as worded above.
25. **Everything else waits** (see [Left out](#left-out)).
26. **Built in local sessions**, test-first, one branch and one PR per slice, `task check` green
    before each PR. The factory is not asked to fix its own finish line; the re-run proves it.
27. **One tagged release, then the re-run**, slices in the order below.

### Defaults chosen in the session without a question

- The watchdog warns at its current threshold (80 steps) and stops 20 steps later if still nothing
  is committed.
- The 80 % wrap-up threshold is a fixed default, not a config key.
- D12 and D14 apply to both harnesses (OpenHands and OpenCode).
- New behaviour is listed "awaiting live proof" on `status.md` until the re-run.

## Slices, in build order

| # | Slice | Decisions | Moves |
|---|---|---|---|
| 1 | Merge-path split on the Task and `pr_outcomes_total`; `maku stages` merges-by-path and unmerged share | D8, D23 | the instrument |
| 2 | Stopped run with an open PR goes to the reviewer; factory vouches for the head | D13 | 15 bypasses |
| 3 | `maku approve`: exact head, immediate reconcile, follow to merged; early approval stops the reviewer; Escalated-with-PR on the 30 s poll | D10, D16, D17 | 12 voluntary bypasses |
| 4 | Eight truthful stop messages; by-hand path decided up front; docs corrected | D18, D20 | wrong moves; 1 bypass |
| 5 | Reviewer provider-error hold | D5, D19 | up to 7 bypasses |
| 6 | Dollars bind when priced | D11 | unmerged spend |
| 7 | Cap in the pod: 80 % warning, harness self-stop with checkpoint, watchdog warn-then-save | D6, D12, D14 | unmerged spend |
| 8 | Resume brief; retry once, then split | D14, D22 | unmerged spend |
| 9 | Revision clamp | D15 | 1 bypass, revision escalations |

The implementation plan is [2026-12-16-finish-line-batch-plan.md](../plans/2026-12-16-finish-line-batch-plan.md).

## Security notes

- **D13 widens what the gate trusts:** a head no run reported. The trust comes from the same
  evidence `humanCommit` already requires (`Agent-Run` trailers of this task's runs, pushes by the
  agents App); any foreign commit or pusher keeps the PR by-hand. Store and reconciler tests must
  prove a human commit on a stopped run's branch never reaches the merger.
- **D14 adds no egress.** The checkpoint pushes while the pod is alive, over the path the run
  already uses; the proxy's refusal of terminating pods is kept.
- **D10/D17 add no credential.** `maku approve` uses the developer's own `gh` token on their
  machine; nothing new is mounted in the cluster. Stopping a reviewer early is an ordinary run stop.
- **D18 keeps the control** that only a person with bypass rights merges skill and protected-file
  changes.

## Left out

Recorded as the pool for the next batch, whose likely theme is subtraction:

- report items 4 (acknowledgement in seconds), 5 (CLI diet), 6 (evidence comment on the PR),
  7 (`repo add --apply`), 8 (expected time; the unmerged share is in), 9 (hide unproven features),
  10 (solo-adopter page), 11 (one meaning for "steer"), 12 (human commits on the agent branch: they
  caused none of the 40 bypasses), 13 (one product name), 14 (residue), 15 (`maku/config` check),
  16 (lesson provenance);
- the room and Slack approve buttons and approval reuse (9 December approval design, slices 4 and 5);
- letting the egress proxy serve a terminating pod;
- dogfood issues #939, #940 (onboarding), #944 (skill validation), #949 (room sorting), and the
  completion-judge loop itself in #941 (its blocked merge is covered by D13).

## Corrections to the source report

- "6 of the 8 itemised merges needed `--admin`": in fact 40 of 41 agent PRs bypassed the gate,
  12 of them voluntarily.
- Report item 1 proposed reserving task budget for a reviewer at admission. The binding block was
  the per-run token cap plus the escalation of a non-Succeeded run with an open PR; a quarter-run
  reviewer floor already exists. D11, D13 and D15 replace that item.
- Warm start remains demoted; nothing here depends on it.
