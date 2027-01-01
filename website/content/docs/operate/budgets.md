---
title: "Budgets and the ledger"
weight: 24
description: "Operate the dollar caps: which limit fires where, how to roll out per-person enforcement, how to read a day's ledger, what each budget metric means, and what a stage costs."
diataxis: operations
---

Every run spends real money, and every limit on it sits outside the sandbox: the factory admits a
run only if its ceiling fits, and the meter revokes it when it spends past a cap. The budget model
and the keys are in [Budgets]({{< relref "/docs/reference/budgets.md" >}}); this page is what an
operator sets, watches and does.

![Budgets. A run; Wrap-up warning, in the run; Harness stops, branch saved; maku-gateway, per-run token; Meter, each tick; Day ledger, ConfigMap per UTC day; Admission, reserve the ceiling; Revoke live runs, refuse new ones; A run to Wrap-up warning, in the run: 80% of its cap; Wrap-up warning, in the run to Harness stops, branch saved: 100%; and 5 more](/images/diagrams/docs-operate-budgets-budgets.svg)

## The limits, from smallest to largest {#limits}

| Limit | Set by | When it fires |
|---|---|---|
| Run | The tier's `runUSD` (or the workflow card's ceiling) | The harness warns the agent once at 80 % to wrap up, and notes it in the room (`Harness (implementer): the agent was told to wrap up at 84% of the run's budget.`), then stops at 100 % and saves its work on the task branch. A usage reading that jumps past the cap gets no warning, only the stop. The meter revokes a run that overshoots anyway |
| Task | The tier's `taskUSD`, or `maxCostUSD` | No new run starts unless a whole run fits in what is left (`budget-task`) |
| Project | The amount of each Start of the project | No new run of the project's tasks starts unless it fits in what is left: the task waits (`waiting_project_amount`), see [A project's amount]({{< relref "/docs/reference/budgets.md#project-amount" >}}) |
| Split family | `split.familyMicroUSD` | The parent and its parts together (`budget-family`) |
| Person | `budgets.perPerson.dailyUSD` with `perPerson.enabled` | The person who caused a run, per UTC day (`budget-person`) |
| Fleet | `budgets.factoryDailyUSD` | Every run of the day (`waiting_daily_budget`, then revocations) |
| Upkeep | `budgets.upkeepDailyUSD` | Routine runs only, under `system:upkeep` (`budget-upkeep`) |
| Sponsored principal | `api.sponsored[].dailyUSD` | Always enforced, whatever `enforcePrincipal` says |

**Dollars bind whenever a run is priced.** With `meter.prices` covering the models a tier serves,
admission and caps are in USD only. A model with no price is not free: the run is held to its
token cap instead, and `maku_factory_run_budget_fallbacks_total` counts it (below).

**A price change never charges a run twice.** A live run keeps its price when you remove it from
`meter.prices`, and a run that ended keeps the prices it ended with.

## Roll out per-person caps {#per-person}

1. Turn them on in shadow: `budgets.perPerson.enabled: true`, `budgets.enforcePrincipal: false`.
   Runs are admitted as before; a run that would have been refused is counted as
   `maku_factory_run_revocations_total{reason="budget-principal-shadow", principal}`, and
   `AgentPersonCapShadowRefusal` fires.
2. Read a week of it. Zero false refusals for a week is the bar; raise `perPerson.dailyUSD` where a
   real person's real work would have been stopped.
3. Enforce: `budgets.enforcePrincipal: true`. A person whose day is spent sees their task escalate
   `budget-person` with "wait for the reset at 00:00 UTC, or ask a maintainer to start it on their
   own budget".

A labelled task is charged to the labeller, a retried one to the maintainer who typed
`/factory retry`, a linked chat task to the person and to the chat principal. Who paid for what is
in [Spend per identity]({{< relref "/docs/operate/factory.md#spend-per-identity" >}}).

## Read a day's ledger {#ledger}

One ConfigMap per UTC day in the factory's namespace, `agent-factory-ledger-usd-<YYYYMMDD>`, holds
the day in micro-USD: `spent` (principal to amount, written by the meter), one `reserved.<runId>`
per admitted run (written by admission, dropped when the run ends), and one `settled.<runId>` per
charged run. Its `resourceVersion` is the transaction, so two replicas never take one slot.

```bash
kubectl get configmap -n <factory namespace> agent-factory-ledger-usd-$(date -u +%Y%m%d) \
  -o jsonpath='{.data.spent}' | jq 'map_values(. / 1e6)'          # dollars spent today, per key
kubectl get configmap -n <factory namespace> agent-factory-ledger-usd-$(date -u +%Y%m%d) -o json \
  | jq '.data | with_entries(select(.key | startswith("reserved.")))'   # what live runs hold
```

The meter deletes ledgers after 35 days. Never edit one by hand: deleting a reservation refunds
nothing, and the next write conflicts.

## Budget metrics {#metrics}

| Series | Read it as |
|---|---|
| `maku_factory_budget_spent_usd{principal}`, `maku_factory_budget_cap_usd`, `maku_factory_budget_remaining_usd` | A key's day: spent (unclamped, so it shows how far past its cap a day ran), cap and what is left |
| `maku_factory_run_revocations_total{reason, limit}` | The limit that fired: `run-usd`, `run-tokens`, `task-usd`, `task-tokens`, `gateway-ceiling`, `fleet` or `principal-day` |
| `maku_factory_run_budget_fallbacks_total{scope, why}` | `why="unpriced"`: a model that served the run has no price, so the run (or, `scope="task"`, its task) is capped in tokens; `why="untyped"`: `meter.query` has no `gen_ai_token_type` grouping, so no run can be priced |
| `maku_factory_meter_unpriced_model_runs_total{model}` | Runs served by a model missing from `meter.prices`: alert on any increase |
| `maku_factory_meter_input_excludes_cache_runs_total{model}` | A gateway path that leaves the cache out of `input`: any increase means a gateway, provider or harness change |
| `maku_factory_run_cost_usd{tier, role, cohort, profile}` | A priced run's final cost, two minutes after it ends. Cost by role: `sum by (role) (increase(maku_factory_run_cost_usd_sum[7d]))` |
| `maku_factory_run_spend_usd{run, model}` | A live run's spend so far, by model: one run's final price is `max_over_time(maku_factory_run_spend_usd{run="<id>"}[1d])` |
| `maku_factory_run_settled_usd{run}` | What the ledgers settled for a run: the figure the gateway's own cost is checked against (`AgentCostCrossCheckMismatch`). Kept an hour after the run ends |
| `maku_factory_model_cost_usd_total{model}` | The bill per served model: `increase(...[1d])` |

**Reading lag.** A run's last calls reach the meter a scrape interval plus the metrics store's
offset after they happen, so the first tick that sees a run ended can read it short. The meter keeps
reading an ended run's usage and reports its cost only after that window. A run's total survives a
leader failover: the new leader starts from what the ledgers settled for it.

## What a stage costs {#stages}

Each ended task records the cost and the effect of each stage. Ask before you change a workflow:

```bash
maku stages --repository owner/name               # per stage: typical cost, effects, merges by path
maku stages --repository owner/name --by model    # the same, per model
maku workflow dry-run <workflow> --repository owner/name --last 20   # what a workflow would have cost
```

The series behind it are `maku_factory_stage_cost_usd{repository, class, stage}`,
`maku_factory_stage_effects_total{…, effect, outcome}` and `maku_factory_ceiling_use_ratio`, the
ended task's spend over the ceiling its workflow card showed. A ratio near 1 across a class means
the card's ceiling is too tight; near 0, too generous.

## Alerts {#alerts}

| Alert | Do |
|---|---|
| `AgentFactoryDailyBudgetHigh` | The fleet's day is nearly spent: check which tasks spend it before raising `factoryDailyUSD` |
| `AgentFactoryMeterBlind` | The meter has not read usage recently: caps are not enforced. Check `meter.url` and the gateway's metrics |
| `AgentModelUnpriced`, `AgentGatewayCostUnpriced` | Add the model to `meter.prices` |
| `AgentPersonCapShadowRefusal` | A run was admitted that `enforcePrincipal` would refuse: the shadow week's evidence |
| `AgentBudgetRefused` | The gateway's rate-limit token budget is refusing a key's calls with 429 |
| `FactoryUpkeepBudgetExhausted` | Routines stopped for the day ([routines]({{< relref "/docs/operate/routines.md#watch" >}})) |
| `AgentRunTokenSpendHigh`, `AgentFleetTokenSpendHigh`, `AgentCacheReadShareLow` | Spend or cache behaviour out of its usual band: read the gateway dashboard |
