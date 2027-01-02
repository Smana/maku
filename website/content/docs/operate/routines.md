---
title: "Operating routines"
weight: 25
description: "Run upkeep routines safely: the scheduler, cron and on: event triggers (defaultBranchRed, runlore), the upkeep budget, the yield breaker, skip reasons, metrics and alerts."
diataxis: operations
---

An upkeep routine is recurring work the factory files on its own: fix dead links, unstick a red
Renovate branch, triage a red default branch. What a routine is, the starter catalog and the UI are
in [Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}}). This page is what
an operator turns on, watches and stops.

**In one line:** a routine fires on its `cron`, on an event named in `on:`, or by hand; every
firing passes the same gates (kill switch, ownership, pause, breaker, open-PR cap, cooldown,
upkeep budget, probe) before it becomes a task charged to `system:upkeep`.

![Routines. cron tick; Gates, kill switch · paused · breaker, open PRs · cooldown · budget; defaultBranchRed, checks red on N heads; runlore, finding matches alerts; maku routine run, or Run now; maku_factory_routine_skips_total; Probe, findings?; Task, charged to system:upkeep; PR, draft PR, or proposal issue; Yield breaker, merge rate; and 5 more](/images/diagrams/docs-operate-routines-routines.svg)

## Turn routines on {#turn-on}

1. **The catalog.** The umbrella chart renders eleven catalog `Routine` objects (`dead-links`,
   `renovate-red`, `doc-drift`, `dead-code`, `flaky-tests`, `dup-unifier`, `kb-gaps`,
   `ci-optimize`, `tests-coverage-gaps`, `codegen-drift`, `vuln-triage`) with
   `routines.catalog.enabled: true`, the default. They are inert until a repository binds one;
   `ci-optimize` runs in `mode: propose` (a read-only triager opening a proposal issue, because
   agents never hold `workflows: write`). Turnkey `actions-findings` probe workflows live in
   [`examples/probes/`](https://github.com/Smana/maku/tree/main/examples/probes)
   (`deadcode-go.yaml`, `flaky-tests-junit.yaml`, `coverage-gaps.yaml`, `ci-audit.yaml`,
   `codegen-drift.yaml`, `vuln-triage.yaml`). `routines.catalog.exclude` leaves out a name you keep
   as your own `Routine`.
2. **The budget.** Routines spend from their own day, `budgets.upkeepDailyUSD`. Unset, it is
   the smaller of $10 and a quarter of `factoryDailyUSD`; `0` turns routine spend off. A routine
   task's own ceiling is $2 unless the `Routine` or the binding sets `maxCostUSD`.
3. **A binding.** Add the routine to the repository's `Repository.spec.routines[]` (or, with
   `routines.uiWrite: true` in the factory config, from the guided configurator in the web UI):

   ```yaml
   spec:
     routines:
       - name: dead-links
         mode: pr              # pr | draft | propose | disabled
         cron: "0 5 * * 1"     # weekly, Monday 05:00 UTC
   ```

   A binding fills parameters and tightens bounds; it never widens what the `Routine` allows.
   `maxOpenPRs` is at most 5. A binding that is not `disabled` needs `cron`, `on:`, or both.
4. **Check it.** `maku routine list --repo owner/name` shows every binding and its state;
   `maku routine run owner/name dead-links --mode propose` fires one by hand, in the safest mode.

UI-written bindings live in the ConfigMap `agent-factory-routine-bindings`. Bring them back into
Git with `maku config export --routines --repository owner/name`.

## Event triggers: `on:` {#on-triggers}

A binding can fire on events instead of, or beside, its cron. Up to four entries, each with
exactly one kind:

```yaml
spec:
  routines:
    - name: main-red            # a Routine you define
      mode: draft
      on:
        - defaultBranchRed:
            checks: [ci, lint]  # omitted: the repository's merge.verifyChecks
            consecutive: 2      # 1..3 distinct red heads in a row, default 1
    - name: alert-triage
      mode: propose
      cron: "0 4 * * 1"         # cron and on: together
      on:
        - runlore:
            alerts: ['^KubePodCrashLooping$', '^Flux.*NotReady$']   # 1..8 RE2 expressions
            minConfidence: 0.7  # omitted: the intake's own bar
```

| Trigger | Fires when | Worth knowing |
|---|---|---|
| `defaultBranchRed` | The named checks fail on `consecutive` distinct default-branch heads in a row | A red head the post-merge monitor already owns (a revert in progress) is skipped as `monitor_owns`, so a routine never races the revert breaker. The failing check's output reaches the run fenced as untrusted data |
| `runlore` | A RunLore finding for the repository has an `alert_name` matching one expression, at or above `minConfidence` | Matching findings go to the routine instead of RunLore's default investigation, so they get the routine's prompt, mode and budget. Both intakes deliver: `POST /v1/tasks` from an internal principal that lists the repository (the reference path; `minConfidence` defaults to the principal's), and `/intake/runlore` on `runlore.repository` (`runlore.minConfidence`). A binding neither reaches loads with a config warning. The dedup key, caps and cooldown are the same whichever delivered it. The finding reaches the run fenced as untrusted data |

`maku routine status owner/name <routine>` shows the binding's `on:` list and its last event
firing. The run counter carries the cause: `maku_factory_routine_runs_total{trigger}` is `cron`,
`manual`, `default_branch_red` or `runlore`.

## Why a firing was skipped {#skips}

Every skipped firing is recorded on the routine's state and counted in
`maku_factory_routine_skips_total{reason}`:

| Reason | Means | Do |
|---|---|---|
| `kill_switch` | The factory's stop object is present | Lift the stop when it is safe |
| `not_owned` | The repository's fence names another factory | Fix `.github/maku.yaml` |
| `disabled`, `paused_manual` | The binding is `disabled`, or someone paused it | `maku routine resume owner/name <routine>` |
| `breaker_paused` | The yield breaker paused it (below) | Read its history, fix the prompt, then resume |
| `open_cap` | It already holds `maxOpenPRs` open pull requests | Merge or close them |
| `cooldown` | It fired less than its `cooldown` ago | Nothing |
| `upkeep_budget` | Today's `system:upkeep` day is spent | Nothing: it resumes after 00:00 UTC; raise `upkeepDailyUSD` if it is routine |
| `probe_empty` | The probe found nothing to do | Nothing: the healthy case |
| `probe_refused` | The probe's artifact was malformed or over its bound | Fix the detector workflow |
| `prompt_invalid`, `skill_missing`, `skill_invalid` | The repository's routine prompt or the named skill could not be used | Fix the file on the default branch; `maku repo lint` checks prompts offline |
| `monitor_owns` | A `defaultBranchRed` head is the post-merge monitor's | Nothing |

## The yield breaker {#breaker}

A routine whose pull requests keep getting closed costs money and attention. Each binding has a
rolling breaker over its last `window` outcomes (default 10): once it has `minSamples` (5), it
pauses the routine when the merge rate falls below `minMergeRate` (0.25), or after
`maxConsecutiveClosed` (3) closed pull requests or `maxConsecutiveFailures` (3) failed tasks in a
row. Set any of them under the binding's or the `Routine`'s `breaker:`.

A tripped breaker reads `breaker_paused`, sets `maku_factory_routine_paused` to 1 and fires
`FactoryRoutinePaused`. `maku routine history owner/name <routine>` lists the outcomes that
tripped it; resume once the prompt or the probe is fixed.

## Watch it {#watch}

| Signal | Read it as |
|---|---|
| Grafana **Upkeep routines** dashboard | Runs, skips, spend and merge rate per routine |
| `maku_factory_routine_usd_total{repository, routine, outcome}` | What each routine costs, by how its tasks ended |
| `maku_factory_routine_merge_rate` | The breaker's view: below 0.25 for long means the routine is noise |
| `maku_factory_budget_spent_usd{principal="system:upkeep"}` against `maku_factory_budget_cap_usd` | The upkeep day |
| `FactoryRoutinePaused` (info) | A routine is paused by hand or by its breaker |
| `FactoryUpkeepBudgetExhausted` (warning) | The upkeep day is spent, or firings were skipped for it in the last 15 minutes |

To stop every routine at once without touching people's tasks, set `budgets.upkeepDailyUSD: 0`;
to stop one, `maku routine pause owner/name <routine> --reason "..."`. The kill switch stops
routines along with everything else.
