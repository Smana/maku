---
title: Model routing and cost
weight: 85
diataxis: explanation
description: "How Maku routes agent runs to models statically by workflow, tier and data class, how prompt caching dominates cost, why priced runs are capped in dollars, and how step-ups and gateway backstops work together."
---

**Routing is static. Prompt caching drives the bill, and the model decides the outcome.**

An agent run gets one model from its data class and workflow — never switched per request — because every model switch drops the prompt cache. In live runs on the [ai-native-ref](https://airef.ogenki.io/) reference deployment, more than 90% of input tokens sent by coding agents were prompt-cache reads, cutting spend roughly fourfold. On harder engineering tasks, model capability dominated every routing knob: in the 15-issue hard-task cohort, Claude was accepted on 13 of 15 issues while GLM was accepted on none, regardless of harness.

This page covers Maku's routing, metering, and cost model. Gateway wiring and identity live in [The model gateway]({{< relref "/docs/install/gateway.md" >}}), budget configuration in [Budgets]({{< relref "/docs/reference/budgets.md" >}}), and provider data-class rules in [Model providers]({{< relref "/docs/concepts/providers.md" >}}). Dollar figures below are measured examples from the reference deployment.

## How a run gets its model {#agent-routing}

Every routing choice for an agent run is decided once at task intake and pinned for the entire run. There is no per-request failover or canary: escalation starts a fresh run at a higher tier rather than switching models mid-trajectory.

![How a run gets its model. workflow: label or a confirmed plan's choice; task source revert, oracle, routine; repository default standard; triage.controlPercent sampled?; frontier; the workflow's budget tier; tier alias, role override, model: label,, evaluation.treatmentModel; spec.dataClass; public listener provider presets and aliases; internal listener e.g. Anthropic, Vertex AI, self-hosted; s...](/images/diagrams/docs-concepts-routing-and-cost-how-a-run-gets-its-model.svg)

A run's projected ServiceAccount token names its exact data class and alias (`maku-gateway.<class>.<alias>`). `maku-gateway` refuses any other alias with `403` before making an upstream call and forces the upstream `model` field to the alias's configured target.

Example alias table (reference deployment):

| Logical alias | `public` listener (example) | `internal` listener (example) |
|---|---|---|
| `tier-light` | `glm-5.3-flash` | `claude-haiku-5-5` |
| `tier-standard` | `glm-5.3-flashx` | `claude-sonnet-5-5` |
| `tier-frontier` | `glm-5.3` | `claude-opus-5-5` |
| `agent-default` | `glm-5.3` | `claude-opus-5-5` |

Provider aliases come from the gateway's presets (`openai`, `anthropic`, `zai`, `mistral`,
`moonshot`, `gemini`, `vertex`, `deepseek`, `custom`) and serve **public** tasks only:
`kimi-frontier`, `mistral-standard`, `mistral-light`, `gemini-standard`, `gemini-light`,
`deepseek-standard` and `deepseek-light`. A workflow's `models`, a `loops` row or a maintainer's
`model:<alias>` label puts a role on one; an internal task never gets one, whatever asks for it
([Model providers]({{< relref "/docs/concepts/providers.md" >}}), [config]({{< relref "/docs/reference/config.md#models-and-public-aliases" >}})).

**Step-ups, not failover.** A run that fails in a way a stronger workflow could fix (`budget-run`,
`budget-task`, `stalled`, `not_met`, `review_rounds_exhausted`, `ci_red`) steps the task up once
along `quick` → `standard` → `careful`, as a fresh run at that workflow's ceiling, with the room's
**Run again deeper** as the manual form. `Repository.spec.workflow.stepUp` (`auto`, `ask`, `off`)
decides whether it happens on its own.

When every tier points at `agent-default`, the tier sets the dollar ceilings, deadlines, and role composition rather than downgrading the model — letting teams evaluate budget fit before testing smaller models. Moving any tier to its own model is a one-line change in `Factory.spec.tiers`.

## Metering and layered budgets {#costs}

<span id="worked-example"></span><span id="budget-layers"></span>

`meter.prices` in the `Factory` specification is the single source of truth for per-model pricing (fresh input, cache read, cache creation, and output per million tokens).

![Metering and layered budgets. agentgateway gen_ai_client_token_usage; Prometheus / VictoriaMetrics by ar_agent, model, token_type; maku-factory run meter; meter.prices keyed by served model; fresh = input - cached_input - cache_creation cost = fresh·in + cached·read + creation·write + out·out; run cost >= runUSD?; wrap-up message, then the harness stops itself; revoke run: budget-run (backstop); task remaining >= one run?;...](/images/diagrams/docs-concepts-routing-and-cost-metering-and-layered-budgets.svg)

Key guarantees of the meter:

- **Keyed by served model, never logical alias.** A model missing from `meter.prices` is never treated as free: that run is unpriced, binds on its token caps instead, and fires `AgentModelUnpriced`.
- **Dollars bind whenever a run is priced.** A priced run is admitted and capped in USD only; it never falls back to a token cap, even when a token figure would bind first. The tier's token ceiling stays only as the unpriced fallback.
- **The run knows its cap.** The harness is given its binding cap (and the cache-read price), warns its agent once at 80 % to wrap up, and stops itself at the cap with its work pushed to the task's branch; the meter's revocation is the backstop.
- **Cache-aware input accounting.** Where a provider's `input` counter includes cached tokens, the meter subtracts cached and cache-creation tokens so cache reads are priced at their discounted rate; if `input` is smaller than cached tokens, it falls back safely and alerts (`AgentMeterInputExcludesCache`).
- **Bounded overshoot.** Revocation happens on the next 30 s meter tick; in-flight responses finish cleanly.

Three budget layers back each other up (example figures from the reference deployment):

![Metering and layered budgets. run cap: runUSD e.g. $0.51 · $2.55 · $6.80; task cap: taskUSD e.g. $1.02 · $5.10 · $13.60; daily caps: factoryDailyUSD · humanDailyUSD · upkeepDailyUSD; per-run reference-token ceiling; fleet & per-provider daily ceilings; 3 · gateway local cap: raw tokens/hour per run sub](/images/diagrams/docs-concepts-routing-and-cost-metering-and-layered-budgets-2.svg)

## Efficiency lessons from live runs {#efficiency}

### Prompt caching is the largest lever {#caching}

Coding-agent trajectories repeat the repository context on every turn. Measured runs consistently read **85–96%** of input tokens from prompt cache (91–96% on GLM runs, ~85% on internal Claude runs), cutting total spend by roughly **75%** compared to uncached tokens. That is why per-request model switching hurts agent workloads: cold-starting a second model mid-run multiplies the next turn's input cost ~5×.

### Caps in USD, not raw tokens

Raw token caps count every cache read identically to an output token. In the reference hard-task cohort, a 1.5 M token cap terminated 11 of 15 runs at only $0.58–$0.76 of actual spend. That is why a priced run is capped in **USD** alone (`runUSD`, `taskUSD`, `factoryDailyUSD`, `upkeepDailyUSD`): cache reads are priced at their true rate, so cache-heavy runs get the full work their budget pays for.

### See what each stage costs {#stage-costs}

Every ended task records its spend per stage (`status.stages[]`). `maku stages --repository owner/name` folds them into a per-class report: what each stage cost and changed, the typical and p90 cost of a merged task, merges by [merge path]({{< relref "/docs/concepts/glossary.md#finish-line" >}}), and the share of spend on tasks that never merged; `--by model` groups the same tasks by the model that ran them. The workflow card's ceiling is compared with the real spend in `maku_factory_ceiling_use_ratio` ([metrics]({{< relref "/docs/reference/metrics.md#workflow-stage-and-run-metrics" >}})).

### Cheaper tiers and optional self-hosting {#self-host-vs-api}

A cheaper model that fails costs more per merged pull request than a stronger model that succeeds on the first pass. Likewise, self-hosting open-weights GPUs is motivated by privacy, weight pinning, and warm editor completion — not lower cost than hosted APIs at moderate agent volume ([Providers]({{< relref "/docs/concepts/providers.md#why-self-host-at-all" >}})). If you also serve interactive coding clients through an Envoy AI Gateway + vLLM stack, see [AI Native Reference › AI Gateway](https://airef.ogenki.io/docs/serving/ai-gateway/).

## Tuning and measurement {#tuning}

<span id="measuring"></span><span id="known-gaps"></span>

Tiers, prices, daily budgets, and upkeep caps live in the `Factory` resource and reload live without restarting `maku-factory` ([Architecture]({{< relref "/docs/concepts/architecture.md#how-the-factory-reads-its-configuration" >}}), [Budgets]({{< relref "/docs/reference/budgets.md" >}})). Metrics and alert rules are documented in [Install › Observability]({{< relref "/docs/install/observability.md" >}}) and [Reference › Alerts]({{< relref "/docs/reference/alerts.md" >}}). Detailed reference measurements and PromQL recipes live in [the reference measurement notes](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-11-14-routing-and-cost-measurements.md).
