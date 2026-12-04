# One set of dashboards and alerts, corrected then restructured: design

**Date:** 2026-12-03 · **Status:** design, decided by the owner in a grilling session (Q21–Q27, 2026-12-03) · **Depends on:** slice 1 of the [direct MCP connection](2026-12-03-direct-mcp-connection-design.md) for the `maku_mcp_*` metrics (step 2 only) · **Scope:** `charts/agent-factory` (`files/dashboards/`, `files/rules/`, `templates/monitoring-*.yaml`, `tests/monitoring/`), `charts/maku-gateway` (tracing), `website/content/docs`. In ai-native-ref: `observability/base/agent-platform/`, `infrastructure/base/agent-gateway/vmpodscrape.yaml`, the collector's network policy, the dashboard tests.

## Conclusion

The product dashboards and alert rules exist twice: in the `agent-factory` chart and in ai-native-ref. Neither copy is complete. The chart is ahead on the factory page; ai-native-ref is ahead on logs, traces and budgets; they use different query dialects and metric names. Several panels are wrong or stale, a dozen alert families have no panel, and MCP traffic is almost invisible.

This design makes the chart the single source, in two steps: first merge and correct, then restructure into three linked levels once the new MCP metrics exist.

```mermaid
flowchart TB
  O["Overview<br/>requests, errors, latency, cost, needs a human"]
  O --> F["Factory"] & G["Gateway and MCP"] & S["Spend"]
  F & G & S --> R["Room"] --> U["Run"]
  U --> T["Traces"] & L["Logs"]
  A["Every alert"] -. "links to one panel" .-> F & G & S & R
```

## Owner decisions (2026-12-03)

| # | Decision |
|---|---|
| O1 | Maku's chart is the single source for product dashboards. ai-native-ref deletes its copies and loads the chart's. |
| O2 | Two steps: a correctness pass first, then a restructure into three levels. |
| O3 | Everything is traced at 100%: broker MCP calls, the model gateway, the MCP federation. Sampling is a later, measured decision. |
| O4 | One portable form: plain PromQL, upstream `agentgateway_*` metric names, optional logs and traces datasources. ai-native-ref drops its metric relabelling. |
| O5 | The same rule for alerts: the chart owns every product alert; ai-native-ref keeps platform alerts only. |
| O6 | Proof is the chart's query tests plus a screenshot of every dashboard on the local k3d factory after a real demo run. Logs and traces panels are proven in the next live session. |

## What is wrong today

| Finding | Where |
|---|---|
| The run page's MCP and model-call log panels filter on the wrong gateway name and are likely always empty | ai-native-ref `agent-run`, panels "MCP calls" and "Model calls through agent-router" |
| One MCP metric panel, split by server and method only; no per-tool view, error ratio, latency or alert | `agent-gateway` |
| Agent tool calls to the broker have no metric | Fixed at the source by `maku_mcp_calls_total` |
| The model gateway has no tracing, and the collector's network policy does not admit it | `charts/maku-gateway`; ai-native-ref `agent-traces-collector.yaml` |
| Gateway panels and alerts mix the two gateways under one namespace filter | `agent-gateway`, the gateway rules |
| About a dozen alert families have no panel (coordination, intake errors, bridge, JWKS, webhook, Slack, unpriced models, catalog lookups, budget refused) | Rules on both sides |
| MCP, collector failures and model refusals have panels and no alert | Dashboards on both sides |
| The runs table is built four times, the token-times-price join about eleven times, "runs by phase" three times | Fleet, identity, room, run, overview |
| Stale items: an Envoy-era cross-check panel, a trace table empty since R3, an alert that checks one retired route | `agent-factory` panel "Runs outside the cross-check (Envoy)", `agent-run`, `AgentRouterMetricContractBroken` |
| 19 timeseries and bar gauges have no unit | Across the set |
| No time-to-first-token for agent models; no proxy saturation | `agent-gateway` |

## Step 1: merge and correct

### Dashboards

- **Merge direction per page:** each page takes the union of the two copies, in the chart's form.

| Page | Brought in from ai-native-ref |
|---|---|
| `agent-run` | Steps, step log, raw step log, distinct steps, errors, MCP calls, run traces, model calls (logs and traces panels) |
| `agent-gateway` | Access log 4xx and 5xx, the two budget panels, prompt-cache read share |
| `agent-fleet` | Trace pipeline |
| `agent-factory`, `agents-overview`, `agent-identity`, `agent-room` | Query fixes only; the chart is ahead |

- **Not brought in:** the `agents-gvisor` node-pool panel (platform-specific, stays in ai-native-ref) and the Envoy-era panel (deleted).
- **Optional datasources:** two new template variables, `logs_datasource` and `traces_datasource`. `monitoring.dashboards.logs.type` (`victorialogs`, empty by default) and `monitoring.dashboards.traces.uid` (empty by default) decide whether the logs and traces rows are rendered at all. Empty, the pages render as today, with no broken panel.
- **Placeholders** stay as they are (`__NAMESPACE__`, `__RUNS_NAMESPACE__`, `__GATEWAY_NAME__`, `__RUN_SUBJECT__`, `__ROOMS_URL__`). One is added, `__GATEWAY_NAMESPACE__`, because a gateway may run outside the release namespace.
- **Corrections:** the gateway filter on the run page; a `gateway` split on every gateway panel; a unit on every timeseries and bar gauge (enforced by the test); `$__rate_interval` everywhere; stale panels removed.
- **A panel for every alert, an alert link for every panel:** a new test fails when an alert's `dashboard` annotation names a uid or panel that does not exist, and lists panels that no alert links to (informational).

### Rules

- The chart's `files/rules/` gains the product alerts that exist only in ai-native-ref: `AgentBudgetRefused`, `AgentBudgetShadowOverrun`, `AgentCacheReadShareLow`, `AgentCacheReadZero`, `AgentFleetTokenSpendHigh`, `AgentRunTokenSpendHigh`, `AgentRateLimitDown`, and `AgentCacheMarkerMissing` (a logs rule, rendered only when the logs type is set).
- **Recording rules** replace the repeated joins: one for the token-times-price charge, one for runs by phase. The dashboards and the alerts read them.
- `AgentRouterMetricContractBroken` is rewritten to check the routes that exist.
- New alerts: MCP error ratio per server, collector refusing or failing spans, model refusals.

### Tracing (O3)

- `charts/maku-gateway` gains a tracing value (OTLP endpoint, 100% sampling) on the model gateway's frontend policy, as the agent router has.
- The broker's spans come from the direct MCP connection's slice 1.
- The agentgateway additions from 1.8 are used where present: the MCP `outcome` label, `upstreamCalls` in access logs, the active-request gauges, time to first token.

### ai-native-ref consumes

- `monitoring.dashboards.enabled` and `monitoring.prometheusRule.enabled` are set on the umbrella release it already installs, with the gateway's namespace, the runs' namespace and the logs and traces datasources.
- Each `GrafanaDashboard` object becomes a thin reference (`configMapRef`) to the chart's ConfigMap. The uids do not change, so every existing link keeps working.
- The `agentgateway_gen_ai_*` to `gen_ai_*` relabelling is removed from `vmpodscrape.yaml`; the LLM gateway's own rules gain a namespace filter so they stop aggregating the agents' series.
- The collector's network policy admits the model gateway.
- Kept in ai-native-ref: `AgentGvisorPoolNearLimit`, `RoomLogDiskFilling`, `PolicyBotUnavailable`, `AnthropicFleetNearCap`, the node-pool panel, the vLLM and Envoy AI Gateway dashboards.
- Its dashboard tests shrink to: the chart's dashboards are deployed, each alert it keeps has a runbook and a dashboard link.

## Step 2: restructure

Starts when `maku_mcp_*` series exist.

| Level | Page | Answers |
|---|---|---|
| 1 | Overview | Is the factory healthy? Requests, errors, latency, cost, what needs a human, firing alerts |
| 2 | Factory | Are tasks flowing and landing? |
| 2 | Gateway and MCP | Are model and tool calls working, per gateway, per server, per tool? |
| 2 | Spend | Who and what costs how much? (the identity page) |
| 3 | Room | What happened in this room? |
| 3 | Run | What did this run do, step by step, with its traces and logs? |

- **Golden signals row** on the overview and at the top of the gateway page: requests, error ratio, p95 latency, time to first token, cost per hour, proxy saturation.
- **MCP section** on the gateway page: calls, error ratio and p95 per server and per tool (`agentgateway_mcp_requests_total` with `outcome`), plus the broker's tools (`maku_mcp_calls_total`, `maku_mcp_call_duration_seconds`), waits and questions.
- **Links down and across:** every table row links to its room or run; every run step links to its trace; exemplars on the latency panels where the backend supports them.
- **Fleet** merges into Factory and Run; `upkeep-routines` stays as it is. The uids of kept pages do not change; a removed page's uid redirects in the documentation.
- `maku_rooms_human_mcp_calls_total` panels move to `maku_mcp_calls_total`.

## Testing and proof (O6)

- The chart's `tests/monitoring/dashboards.py` and `dashboards.sh` gain: units required, logs and traces rows absent when unset and present when set, the alert-to-panel check, the recording rules under `promtool test rules`.
- **Screenshots:** one per dashboard, taken on the local k3d factory after a real demo run, with every panel showing data or an explained zero. They go in the pull request and replace the documentation's images.
- Logs and traces panels: viewed in the next live session, recorded in ai-native-ref's observability runbook.

## Not in this spec

- Tail sampling.
- Dashboards for the vLLM fleet and the Envoy AI Gateway.
- Exposing dashboards inside Maku's own web UI.
- A second query dialect.
