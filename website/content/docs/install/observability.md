---
title: "Observability"
weight: 80
description: "Every component serves /metrics; the umbrella chart (charts/agent-factory) can also render the objects a Prometheus stack needs to scrape, alert on and chart them. Each switch."
diataxis: reference
aliases:
  - /docs/observability/
---

Every component serves `/metrics`; the umbrella chart (`charts/agent-factory`) can also render the
objects a Prometheus stack needs to scrape, alert on and chart them. Each switch is off by default, and none
guesses at the cluster: with one on, the prometheus-operator CRDs (`monitoring.coreos.com/v1`) must
exist. The VictoriaMetrics operator converts `ServiceMonitor`, `PodMonitor` and `PrometheusRule` to its
own kinds.

```mermaid
flowchart LR
  subgraph maku["release namespace"]
    BR["room-broker :9090"]
    FA["agent-factory :9090"]
    RC["run-controller, egress proxy :9090"]
    GW["model-gateway proxies :15020"]
  end
  RUN["run pods (runs namespace)"]
  BR & FA & RC & GW -->|"scrape: ServiceMonitor, PodMonitor"| PROM[("Prometheus or VictoriaMetrics")]
  PROM -->|"PrometheusRule maku"| AM["alerts"]
  PROM -->|"ConfigMaps maku-dashboard-*"| GRAF["Grafana"]
  FA & BR & GW -->|"OTLP/gRPC spans"| COL[("trace collector")]
  RUN -->|"OTLP/HTTP run span"| COL
  COL --> GRAF
```

| You want | Turn on |
|---|---|
| Scrape every component | `monitoring.serviceMonitor.enabled` ([metrics](#metrics)) |
| Alerts with runbooks, and the recording rules dashboards read | `monitoring.prometheusRule.enabled` ([alerts](#alerts)) |
| The seven Grafana dashboards | `monitoring.dashboards.enabled` ([dashboards](#dashboards)) |
| One trace per task, its runs, its MCP calls and its model calls | each emitter's endpoint ([traces](#traces)) |

## Metrics

| Component | Port | Scraped by (`monitoring.serviceMonitor.enabled`) | Job |
|---|---|---|---|
| Broker | `room-broker:metrics` (9090) | `ServiceMonitor` `room-broker`, with `maku.enabled` | `room-broker` |
| Factory | `agent-factory:metrics` (9090) | `ServiceMonitor` `agent-factory`, with `maku-factory.enabled` | `agent-factory` |
| Run-controller | pod port `metrics` (9090) | `PodMonitor` `maku-run-controller`, with `maku.runController.enabled` | `run-controller` |
| Egress proxy | pod port `metrics` (9090) | `PodMonitor` `maku-egress-proxy`, in `maku.networkPolicies.mode kubernetes` | `egress-proxy` |
| Model-gateway proxies | pod port `metrics` (15020) | `PodMonitor` `maku-gateway`, with `maku-gateway.enabled` | `maku-gateway.name` |
| agentgateway controller | its chart's | `agentgateway.monitoring.enabled` (set `agentgateway.monitoring.proxy.podMonitor.enabled: false`, or the proxies are scraped twice) | its chart's |

```yaml
monitoring:
  serviceMonitor:
    enabled: true
    interval: 30s
    labels: {release: kube-prometheus-stack}   # whatever your Prometheus's selector wants
```

The run-controller and the egress proxy have no metrics Service, so `PodMonitor`s scrape them and a
default render gains no Service. Each object sets the `job` label the alerts read.

A target behind a default-deny policy must admit the scraper, or its scrape reads only `up == 0` and
its `Down` alert fires for ever. So the render fails, naming the key, while the scraper is not admitted:

| Policy | The scraper is admitted by |
|---|---|
| `maku.networkPolicies.mode kubernetes` | `maku.networkPolicies.kubernetes.metricsFrom` (NetworkPolicy peers), on the broker, the run-controller and the egress proxy |
| `maku.networkPolicies.mode cilium` (maku's default) | `monitoring.serviceMonitor.cilium.fromEndpoints` (Cilium endpoint selectors), in the umbrella's CNP `maku-metrics` on the broker and the run-controller, rendered only with monitoring on |
| `maku-gateway.networkPolicy.mode` other than `none` | `maku-gateway.metrics.allowFrom`, on the proxies' `:15020` |

```yaml
monitoring:
  serviceMonitor:
    enabled: true
    cilium:
      fromEndpoints:
        - matchLabels: {io.kubernetes.pod.namespace: monitoring, app.kubernetes.io/name: prometheus}
```

The factory has no default-deny policy of maku's, so it needs no entry.

The metric families are listed in [Operations]({{< relref "/docs/operate/rooms.md#metrics" >}}) and
[Factory metrics]({{< relref "/docs/operate/factory.md#factory-metrics" >}}).

### Workflow stages and card health

Each ended task records its per-stage spend and effects once into Prometheus:

| Metric | Labels | Meaning |
|---|---|---|
| `maku_factory_stage_cost_usd` | `repository`, `class`, `stage` | USD spent in one workflow stage (`ask`, `plan`, `tests`, `implement`, `search`, `judge`, `review`, `split`, `step_up`) |
| `maku_factory_stage_effects_total` | `repository`, `class`, `stage`, `effect`, `outcome` | What each stage changed on an ended task |
| `maku_factory_workflow_choices_total` | `repository`, `class`, `choice` | Whether the automatic workflow choice was `kept`, `overridden` by a pin, or `stepped_up` |
| `maku_factory_ceiling_use_ratio` | `repository`, `class`, `stage_count` | Ended task USD over the workflow card's shown ceiling (buckets 0.05 to 1.5) |
| `maku_factory_step_ups_total` | `repository`, `class`, `trigger`, `mode`, `outcome` | Each automatic step, manual step, or offer against the task's outcome |

```promql
# share of automatic choices left unchanged, per class
sum by (class) (increase(maku_factory_workflow_choices_total{choice="kept"}[30d]))
  / sum by (class) (increase(maku_factory_workflow_choices_total[30d]))
# share of escalated tasks one step-up rescued
sum(increase(maku_factory_step_ups_total{mode=~"auto|manual", outcome=~"accepted|merged_human"}[30d]))
  / sum(increase(maku_factory_step_ups_total{mode=~"auto|manual"}[30d]))
```

For the per-repository, per-class breakdown of recent ended tasks (including `typicalUSD` median cost once a class has 30 merged tasks), query [`GET /v1/stages`]({{< relref "/docs/reference/api.md#get-v1stages" >}}) or run `maku stages --repository <owner/name>`.

### Run timings and the latency objective {#run-timings}

Each finished run reports its phases, numbers only, and the factory keeps them on the task
(`status.runs[].timings`: `boot`, `clone`, `install`, `conversation`, `checks`, in seconds, with the
check and step counts) and in these histograms:

| Metric | Labels | Meaning |
|---|---|---|
| `maku_factory_run_duration_seconds` | `role`, `trigger` | A finished run, claim to finish |
| `maku_factory_run_phase_seconds` | `role`, `phase` | One in-container phase: `boot`, `clone`, `install`, `conversation`, `checks`, `fix`, `other` |
| `maku_factory_run_step_seconds` | `role`, `model` | Average conversation seconds per step: model time |
| `maku_factory_time_to_ready_seconds` | `workflow`, `size` (`le50`, `le200`, `gt200` changed lines) | Task creation to ready for its human: the first reviewer approval, or a hand-off that carries a pull request |
| `maku_factory_time_to_merge_seconds` | `workflow`, `size`, `how` (the merge path) | Task creation to merge |
| `maku_factory_checks_skipped_total` | `reason`, `outcome` | Sandbox checks skipped, and why |

**The small-change objective.** Over a rolling 7 days, a standard-workflow task of 50 changed lines
or fewer should be ready for its human within 10 minutes half the time, and within 20 minutes 90 % of
the time. The recording rules `maku:small_change_ready_7d_count`,
`maku:small_change_ready_within_600s_7d_ratio` and `maku:small_change_ready_within_1200s_7d_ratio`
compute it, and **`MakuFactorySmallChangeSlow`** fires once at least 10 such tasks missed it for an
hour. Its panel splits the time into model time (seconds per step), repository checks and install,
and cluster boot, which tells you whether to change the model, the repository's checks or the
sandbox nodes ([sandbox nodes]({{< relref "/docs/install/sandbox-nodes.md" >}})).

### MCP calls {#mcp-metrics}

The broker counts every tool call on its two MCP servers, the humans' `/mcp` and the runs' `:8090`:

| Metric | Labels | Meaning |
|---|---|---|
| `maku_mcp_calls_total` | `server` (`human`, `run`), `tool`, `outcome` (`ok`, `tool_error`, `refused`, `protocol_error`), `client`, `generation` (`legacy`, `modern`) | Every tool call |
| `maku_mcp_call_duration_seconds` | `server`, `tool`, `outcome` | One call, request decoded to answer |
| `maku_mcp_waits_total` | `mode` (`task`, `bounded`), `outcome` (`settled`, `needs_you`, `timeout`) | A coding agent waiting on a task |
| `maku_mcp_questions_total` | `mode` (`form`, `text`), `outcome` (`answered`, `abandoned`) | The planner's questions over MCP |

`client` is a closed list (`claude-code`, `opencode`, `codex`, `gemini-cli`, `cursor`, `copilot`,
`maku`, `other`), so a misbehaving client shows by name. The **Gateway and MCP** dashboard charts
them per server and per tool. The older `maku_rooms_human_mcp_calls_total` is deprecated: read
`maku_mcp_calls_total{server="human"}` ([metrics]({{< relref "/docs/reference/metrics.md#mcp-server-metrics" >}})).

### Merge policy signals {#merge-policy-signals}

| Metric | Meaning | Alert |
|---|---|---|
| `maku_factory_policy_demoted{repository, class}` | 1 while a live class runs in shadow because a merged change relaxed it; it survives restarts until a promotion pull request or a tightening edit lifts it | `MakuFactoryPolicyDemoted` |
| `maku_factory_policy_shadow_tally{repository, class, result}` | The shadow tally the leader last counted: `clean`, `changed`, `reverted` | `MakuFactoryShadowDisagreement` (info): a pull request a shadow class would have armed was changed or reverted |
| `maku_factory_policy_central_divergence{repository}` | Classes where a repository's policy differs from the central config | `MakuFactoryPolicyDivergence` |
| `maku_factory_approval_reuses_total{repository, rule, outcome}` | A maintainer approval carried to a newer head (`same_files`, `ci_fix`), or why not | none |
| `maku_factory_config_checks_total{outcome}` | `maku/config` statuses posted on pull requests that touch factory files: `success`, `failure`, `error` | none |

What each signal means for a repository, and how to lift a demotion, is in
[merge policies]({{< relref "/docs/reference/merge-policies.md" >}}).

### Harness trials and rescue accounting

`maku_factory_task_outcomes_total`, `maku_factory_task_usd_total`, and `maku_factory_run_cost_usd` carry a bounded `harness` label (`openhands` or `opencode`). Trial comparisons filter `cohort=~"control|treatment"` and group `by (cohort, harness)` so explicit OpenHands rescues (`cohort="rescue"`) never inflate treatment acceptance or mix rescue spend into trial arms. See [Opt-in OpenCode harness]({{< relref "/docs/use/repositories/opencode-harness.md" >}}).

## Alerts

`monitoring.prometheusRule.enabled` renders one `PrometheusRule`, `maku`: shared recording rules and a
group per enabled component, every alert with `runbook_url` and a `dashboard` annotation that names
its panel. The release namespace, runs namespace, human issuer, gateway namespace and runbook base
are substituted into it. [Operations]({{< relref "/docs/operate/failures.md#alerts" >}}) lists each
alert and the values that shape the rule.

The `maku-recording` group always renders with the rules: `maku:run_charge_usd` is the gateway's
priced counter labelled by run, and `maku:run_phase` is each run's latest phase. Dashboards read both,
so enabling dashboards without the rules fails the render. Optional groups and objects are:

| Value | Adds |
|---|---|
| `monitoring.rateLimit.domain` and `.podPrefix` | `maku-budgets`: rate-limit availability and token-budget alerts |
| `monitoring.traces.collectorJob` | `maku-traces`: `AgentTraceCollectorDropping` |
| `monitoring.dashboards.logs.type: victorialogs` | `VMRule/maku-logs`: `AgentCacheMarkerMissing`, written in LogsQL rather than PromQL |

`AgentFactoryBindingRefused` and `AgentFactoryPolicyPausedLong` render with
`monitoring.prometheusRule.kubeStateMetrics` and need the condition gauge below. Components installed
by another release can be covered by naming any of `rooms`, `run-path`, `gateway` and `slack` in
`monitoring.alsoCover`.

### Repository conditions

The Repository condition alerts read `kube_customresource_status_condition`, which kube-state-metrics
emits only when its `customResourceState` config names the Repository kind. The chart does not
configure kube-state-metrics; add this resource to the host's config, and let its ServiceAccount
`list` and `watch` `repositories` in `maku.ogenki.io`:

```yaml
- groupVersionKind: {group: maku.ogenki.io, version: v1alpha1, kind: Repository}
  labelsFromPath:
    namespace: [metadata, namespace]
    name: [metadata, name]
  metrics:
    - name: status_condition
      help: "A Repository condition: 1 when True, 0 when False or Unknown"
      each:
        type: Gauge
        gauge:
          path: [status, conditions]
          labelsFromPath:
            type: [type]
          valueFrom: [status]
```

Leave `metricNamePrefix` unset: the default prefix gives `kube_customresource_status_condition`. The
condition's status is the value, not a label: kube-state-metrics turns `True` into 1 and `False` or
`Unknown` into 0, so `BindingsValid` refused is `== 0` and `Paused` set is `== 1`.

## Dashboards

`monitoring.dashboards.enabled` renders one ConfigMap per dashboard, `maku-dashboard-<uid>`, holding
`<uid>.json`. Each carries `monitoring.dashboards.labels` (empty by default, which renders `grafana_dashboard: "1"`, the label
Grafana's dashboard sidecar watches) and `monitoring.dashboards.annotations`, such as
`grafana_folder: Agents`.

```yaml
monitoring:
  prometheusRule:
    enabled: true
  dashboards:
    enabled: true
    annotations: {grafana_folder: Agents}
```

| Level | uid | Title | Answers |
|---|---|---|---|
| 1 | `agents-overview` | Agents overview | Is the factory healthy? Requests, errors, latency, cost, what needs a human, firing alerts |
| 2 | `agent-factory` | Agent factory | Are tasks flowing and landing? Tasks, pull requests, budgets, runs, the run path |
| 2 | `agent-gateway` | Gateway and MCP | Are model and tool calls working, per gateway, per server, per tool? Rendered with `maku-gateway.enabled` or `gateway` in `monitoring.alsoCover` |
| 2 | `agent-identity` | Spend | Who and what costs how much? One principal at a time |
| 2 | `upkeep-routines` | Upkeep routines | Are the routines paying for themselves? |
| 3 | `agent-room` | Agent room | What happened in this room? |
| 3 | `agent-run` | Agent run | What did this run do, step by step, with its traces and logs? |

Every page opens on a golden-signals row or its own headline figures. Every run, room and payer in a
table opens its page, and every alert's `dashboard` annotation opens the panel that shows it.

**grafana-operator.** Point a `GrafanaDashboard` at each ConfigMap:

```yaml
apiVersion: grafana.integreatly.org/v1beta1
kind: GrafanaDashboard
metadata: {name: agent-run, namespace: maku}
spec:
  instanceSelector: {matchLabels: {dashboards: grafana}}
  folder: Agents
  configMapRef: {name: maku-dashboard-agent-run, key: agent-run.json}
```

**Links.** The uids are cloud-native-ref's, so the dashboards' links to each other, and the room
page's [`human.dashboards`]({{< relref "/docs/reference/config.md#broker-fields" >}}) links, resolve by uid, for
example `https://grafana.example.com/d/agent-room/rooms?var-room={room}&from={created}&to={ended}`, which
opens on the room's own lifetime. A room's links back to the
room page use `maku.broker.publicURL`.

**The metrics datasource** is the `${datasource}` variable, of type `prometheus`. Every metrics query
is PromQL: `tests/promql-only.sh` refuses MetricsQL-only functions in the chart's files, and
`tests/monitoring/dashboards.sh` runs every query through promtool. The dashboards read the recording
rules above, so `monitoring.prometheusRule.enabled` must be on.

Optional datasources and platform facts add rows without leaving broken panels when unset:

| Value | Adds |
|---|---|
| `monitoring.dashboards.logs.type: victorialogs` | Run page: steps, model calls, MCP calls, errors and raw step log. Gateway page: access-log 4xx and 5xx |
| `monitoring.dashboards.traces.uid` | Run page: run traces and a trace link on each step, through a Jaeger-compatible datasource |
| `monitoring.traces.collectorJob` | Gateway and MCP page, row "Health": trace pipeline; alert `AgentTraceCollectorDropping` |
| `monitoring.rateLimit.domain`, `.podPrefix` | Gateway page: budget panels; rate-limit and budget alerts |

Latency panels ask for exemplars. They show as points that open a trace when the metrics store keeps
exemplars, the Prometheus datasource names the traces datasource for them, and the component emits
them (the gateway with tracing on; the broker with its MCP spans). Without them the panels are unchanged.

`monitoring.gateway.name` and `.namespace` locate the model gateway; they default to
`maku-gateway.name` and the release namespace. Its scrape must set `job=<name>`. Set
`monitoring.alsoCover` when another release installs the broker, run path, gateway or Slack App.

The logs panels read `kubernetes.pod_namespace`, `kubernetes.pod_labels.*`,
`kubernetes.container_name`, and the gateway's JSON access log under `log.*`. Logs and traces rows,
their variables and their datasources are absent from the render when their values are empty.

**What the panels read.**

- **The broker's and factory's metrics**, scraped as [Metrics](#metrics) says.
- **The model gateway's own series**, `agentgateway_*`, on `job="<maku-gateway.name>"` in the release
  namespace. A run's cost is `agentgateway_gen_ai_client_cost_usd_total`, priced by the gateway's
  catalog. A run's gateway series is born at its first call, already holding it, so a panel reads
  it with `max_over_time` over the range, or adds the series' first window to a per-interval
  `increase()`. `increase()` alone would drop that first call.
- **kube-state-metrics.** The run panels read `agentrun_info`, `agentrun_status_phase` and the other
  `agentrun_*` series, which kube-state-metrics exports from AgentRun objects only with a
  custom-resource configuration. The chart does not ship that configuration. Without it, those panels
  read no data and the rest still work. `kube_pod_status_phase` is kube-state-metrics' own.

**Left in the platform.** Platform-specific dashboards and alerts, such as the Karpenter node pool,
the vLLM fleet and the Envoy AI Gateway, stay with the platform that owns their metrics. Product
logs, traces, budgets, cache and trace-pipeline panels come from this chart when configured.

## Traces

Each emitter is off until you give it an endpoint:

| Emitter | Span | Endpoint | Protocol |
|---|---|---|---|
| The factory | One root span per task, from its acceptance to its end, exported when the task ends. It carries ids, the tier, the phase and a reason code, never issue text | `maku-factory.config.tracing.otlpEndpoint`, as `host:port` | OTLP/gRPC |
| The broker | One span per request on its two MCP servers (`POST /mcp` and `:8090`), named `mcp <method> <tool>`. It continues the caller's `traceparent`, read from the request's `_meta` first and the HTTP header second, and carries the tool, the outcome, the client, the protocol generation and the room id, never an argument, a result or an error's text | `maku.broker.tracing.otlpEndpoint`, as `host:port`, with the collector's pods in `maku.broker.tracing.networkPolicy.to` | OTLP/gRPC |
| The model gateway | One span per request, a child of the caller's trace context, with 100% sampling. It carries the verified subject, method, model and status, never the request path or MCP error text | `maku-gateway.tracing.backendRef` | OTLP/gRPC |
| Each run's harness | The run's root span, `agent-run`, a child of its task's span. It carries no attributes, events or links: its ids and its timing only | `maku.runController.tracing.otlpEndpoint`, as an `http(s)://` base URL | OTLP/HTTP, to `<endpoint>/v1/traces` |
| Each run's harness | Two children of the run span: `agent-run.boot` (the wait for agent-server's `/ready`, ended when it answers) and `agent-run.clone` (the repository clone, ended after the branch checkout). `agent-run.clone` carries `resumed` and `filter` (`blob:none`, or `none` after a full-clone fallback) | same endpoint | same |

One trace therefore holds a task and every run it started. The factory stamps each AgentRun with
its task's trace context, in the annotation `agents.ogenki.io/traceparent` (W3C Trace Context). The
run controller passes that value to the harness as `TRACEPARENT`. A missing or malformed annotation
does not stop the run: the harness then starts a trace of its own.

The run controller and the Slack App emit no spans.

### The first minute: the start row

The run dashboard's "Start: pod, boot, clone" row answers where a run's first minute went. The
Kubernetes half (the pod's first `Pending` reading to the harness starting) is PromQL over the run
meter; `agent-run.boot` and `agent-run.clone` hold the rest. Configure the traces datasource to open
the run's traces from the same page; the metrics panels remain available without it.

### The cache and condensation lines

The harness prints one cache line per model response and one line per condensation, read from the
SDK's per-response stats:

```
agent-run cache: step=41 input=182340 cache_read=176902 cache_write=5438 miss=none
agent-run condensation: step=80 forgotten=76 summary_model=tier-light
```

`miss` is one of `none`, `first` (the first response), `condensation` (the first response after a
condensation), `resume` (a resumed run's first response, a miss by design) and `unexpected`. Only
`unexpected` is a defect: the cache should be warm from the second response on. A provider that
reports no cache fields (Z.ai) prints zeros; the line never fails the run. The factory histogram
`maku_factory_run_wait_seconds` (label `role`) records the wait from one run of a task ending to
the next starting; the "Wait between runs over 5 minutes" panel and the two "Cost per merged pull
request" panels in the factory dashboard read these series.

### What spans contain

The factory's and the harness's spans carry ids and timing, never a prompt, an issue's text or a
tool's output. The agent itself (OpenHands' agent-server) is not traced by default.

Its own tracing (OpenHands' observability and lmnr's instrumentation) records the content of the
work: each prompt, each model answer, each tool call's input and output. That includes whatever the
agent read: a token, a canary, a private file. Nothing turns that capture off in the agent-server
stack, so the harness gives agent-server no trace endpoint at all. A run with
`AGENT_TRACE_CONTENT=1` in its harness's environment forwards it, and agent-server's spans then
become children of the run's span. The run controller never sets it. Set it in your own run
template only behind a collector that drops those attributes before storing or forwarding a span,
as cloud-native-ref's collector does with an attribute filter.

Whatever you set, run every span from the runs namespace through an attribute filter at the
collector. That namespace runs the agent's code, so the next section's rules apply to it.

### Turning run traces on

```yaml
maku:
  runController:
    tracing:
      otlpEndpoint: http://collector.observability.svc.cluster.local:4318
      collector:
        namespace: observability
        labels: {app.kubernetes.io/name: collector}
```

- **`otlpEndpoint`** is an in-cluster Service, named in full as
  `<service>.<namespace>.svc.<cluster domain>`, in the chart's `clusterDomain`: the harness's
  `NO_PROXY` keeps only that domain off the egress proxy. Its port is the collector pods' own OTLP/HTTP port,
  because network policies see the pod's port, not the Service's. A run's DNS answers only full
  names, so a short name does not resolve.
- **`collector`** selects the collector's pods, in the endpoint's namespace. It is required with
  `otlpEndpoint`.

The render fails when `collector` is missing, when it names another namespace than the endpoint's,
when `collector` is set without `otlpEndpoint`, or when `collector.labels` names
`io.kubernetes.pod.namespace`, which would replace the namespace in the run's CiliumNetworkPolicy. The run controller checks the same rules again
when it starts.

Each run's harness then gets two variables: `OTEL_EXPORTER_OTLP_ENDPOINT`, and `TRACEPARENT` when
its AgentRun carries a valid annotation. The bridge gets neither.

### What tracing opens on the network

Without `tracing`, a run's network policy has no collector rule. With it, each run's own policy
gains one rule: egress to the collector's pods, on the endpoint's port, and nothing else.

| `networkPolicies.mode` | The added rule |
|---|---|
| `kubernetes` | One egress rule in the run's NetworkPolicy: the collector's namespace and labels, on the port |
| `cilium` | One `toEndpoints` rule in the run's CiliumNetworkPolicy on the port, and the collector's name in its DNS allow-list |
| `none` | Nothing: no policy confines a run |

This is the only destination tracing adds to a run's egress ([Security]({{< relref "/docs/reference/security-controls.md#the-run-paths-network-modes" >}})).
A run reaches the collector directly, not through the egress proxy: the harness's `NO_PROXY` holds
the cluster's Services.

The collector must admit the runs namespace on that port itself; the chart does not render the
collector's policy.

**What a run can send there.** The run's code, which includes whatever the agent runs, can write
any span to the collector. A run can therefore fill the collector, or forge spans that claim to be
another run's, and it can put anything it read into a span's attributes. Treat spans from the runs
namespace as the run's own report, not as proof. At the collector, for that namespace:

- **filter attributes**: keep the ones you need, or delete content attributes (`gen_ai.*`, `lmnr.*`,
  `input`, `output`);
- **bound the rate**, with a rate limit or a memory limiter.

### The factory's endpoint

`maku-factory.config.tracing.otlpEndpoint` is a gRPC `host:port`, empty for off. The
factory gives up a task span the collector has refused for a day, and counts it in
`maku_factory_trace_export_abandoned_total`.
