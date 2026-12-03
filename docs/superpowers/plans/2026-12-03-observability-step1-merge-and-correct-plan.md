# Observability Step 1 (Merge and Correct) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make the `agent-factory` chart the single, correct source of the product dashboards and alerts: bring in what only ai-native-ref has, in the chart's portable form, fix what is wrong or stale, and trace the model gateway.

**Architecture:** Dashboards stay plain JSON files with placeholders (`files/dashboards/<uid>.json`), now parsed by the template so that a panel tagged `makuRequires` is rendered only when its datasource is configured. Rules stay plain YAML groups (`files/rules/*.yaml`); two recording rules carry the joins the dashboards and alerts repeated. Tests ratchet page by page: `tests/monitoring/dashboards.py` holds a `PENDING` set of pages not yet corrected, and each page's task removes its uid.

**Tech Stack:** Helm (`.Files.Get`, `replace`, `fromJson`, `toPrettyJson`), PromQL under `promtool check rules` and `promtool test rules`, Python 3 with PyYAML (`python3 -I`), yq and jq, agentgateway v1.6.0 CRDs (`AgentgatewayPolicy.spec.frontend.tracing`), Playwright 1.56 for the screenshots.

**Spec:** [`docs/superpowers/specs/2026-12-03-observability-convergence-design.md`](../specs/2026-12-03-observability-convergence-design.md), section "Step 1: merge and correct" (decisions O1–O6, fixed).

## Global Constraints

- One query dialect: plain PromQL. `tests/promql-only.sh` must keep passing: no `increase_pure`, no `tlast_over_time`, no other MetricsQL-only function in `files/`.
- Upstream metric names only: `agentgateway_*`, never the relabelled `gen_ai_client_token_usage_*`, `gen_ai_server_request_duration_seconds_*`, `cached_input`, `cache_creation_input` or `gen_ai_provider_name`.
- No namespace, ServiceAccount subject or cluster name is written literally in `files/`: use `__NAMESPACE__`, `__RUNS_NAMESPACE__`, `__GATEWAY_NAME__`, `__GATEWAY_NAMESPACE__`, `__RUN_SUBJECT__`, `__ROOMS_URL__`.
- Dashboard uids do not change: `agents-overview`, `agent-factory`, `agent-room`, `agent-run`, `agent-identity`, `agent-fleet`, `agent-gateway`, `upkeep-routines`.
- With `monitoring.dashboards.logs.type` and `monitoring.dashboards.traces.uid` empty (the defaults), no rendered dashboard holds a logs or traces panel, variable or datasource: `tests/render.sh:771` keeps refusing `victoriametrics-logs` and `jaeger` in that render.
- Every dashboard file stays in its canonical form, `json.dumps(d, indent=2, ensure_ascii=False) + "\n"`: edit through `tests/monitoring/dashedit.py` (Task 1), never by hand-reformatting.
- A run's gateway series is born holding its first call: read it through `max_over_time(...)`, or `increase()` with the `unless … offset` guard, as `dashboards.py:425-432` enforces.
- The identity page stays Prometheus-only, one principal at a time, never ranked (`dashboards.py:370-400`).
- Docs pass `task docs`: no cluster name, no design ids (`O1`, `EX14`), no status tags.
- `promtool` and PyYAML come from `mise install` and `python3 -m pip install pyyaml`. Never run a command with `HOME=...` or `env -i`.
- Commits in English, conventional style, with no `Co-Authored-By` and no "Generated with" line.

---

## Verified before planning (read in the code)

| Question | Answer |
|---|---|
| How dashboards render | `templates/monitoring-dashboards.yaml`: `.Files.Get` then five `replace` calls, one ConfigMap `maku-dashboard-<uid>` per uid; `agent-gateway` only with `maku-gateway.enabled`. No JSON parsing, so no panel can be left out today. |
| How rules render | `templates/monitoring-rules.yaml`: files `rooms`, `factory`, `run-path`, `slack`, `gateway`, each a group rendered only with its component; `$drop` removes rules by name; `tests/monitoring.sh` demands every rule in a file renders with its production-shaped values and that a `tests/monitoring/*.test.yaml` names every alert. |
| The chart's gateway filter | Every `agentgateway_*` selector carries `job="__GATEWAY_NAME__", namespace="__NAMESPACE__"` (the PodMonitor sets `job` to the Gateway's name, `templates/monitoring-scrape.yaml:32`), and `dashboards.py:412-419` enforces it. A gateway outside the release namespace cannot be read. |
| What ai-native-ref's copies hold that the chart lacks | Parsed from `observability/base/agent-platform/grafana-dashboard-*.yaml` (JSON under `spec.json`, `$$` is Flux's escape of `$`). `agent-run`: Steps, Distinct steps, Model calls, MCP calls, Errors, Step log (row "Raw step log"), Run traces, a second traces table. `agent-gateway`: two budget panels, Access log 4xx and 5xx, prompt-cache read share. `agent-fleet`: Trace pipeline, the node-pool panel. `agent-factory`: one Envoy-era panel. The other three pages hold nothing the chart lacks. |
| What is wrong in those panels | The run page's "Model calls" and "MCP calls" both filter the access log on `gateway-name:"model-gateway"`, but MCP calls cross another gateway, and the titles say "agent-router". The second traces table searches a service no run has called since runs moved to the model gateway. |
| Panels without a unit | 18 timeseries in the chart (listed per page below). |
| Fixed windows | `increase(...[1d])` or `[1h]` on nine timeseries whose title names no window; seven more name theirs ("7 d", "per day", "per hour") and one is fixed by the metric's contract ("Model provider refusals"). |
| Repeated joins | `label_replace(… agentgateway_gen_ai_client_cost_usd_total{job, namespace, ar_agent=~subject} …, "run", …)` in ten panel queries on six pages and four times in `files/rules/gateway.yaml`; the latest-phase join in four panels on three pages. |
| The alerts only ai-native-ref has | `AgentRunTokenSpendHigh`, `AgentFleetTokenSpendHigh`, `AgentRateLimitDown`, `AgentBudgetShadowOverrun`, `AgentBudgetRefused` with two records (`vmrule.yaml`, groups `agent-platform` and `agent-gateway`), `AgentCacheReadZero`, `AgentCacheReadShareLow` with one record (group `agent-cache`), `AgentCacheMarkerMissing` (`vmrule-logs.yaml`, LogsQL). |
| Gateway tracing | `charts/maku-gateway/templates/policies-identity.yaml:105-127` renders one frontend policy per Gateway with `accessLog` and `metrics`, and no `tracing`. ai-native-ref's `infrastructure/base/agent-gateway/policy-frontend.yaml` shows the working block for agentgateway v1.6.0 (`frontend.tracing.backendRef`, `protocol: GRPC`, `randomSampling: "true"`). |
| Screenshot tooling | Playwright 1.56.0 is a devDependency of `website/motion` and is loaded by `web/scripts/screencast.mjs` through `PLAYWRIGHT_MODULES`. No Grafana exists in any local leg; `charts/agent-factory/tests/metrics-stub.yaml` is a test-only VictoriaMetrics for the `METERING=1` leg of `tests/install.sh`. |

## Decisions made while planning

1. **Components another release installs.** ai-native-ref installs the broker, the gateway and the factory from three releases, so the umbrella it would set `monitoring.*` on enables only `maku-factory`. Two values are added: `monitoring.alsoCover` (any of `rooms`, `run-path`, `gateway`, `slack`) and `monitoring.gateway.{name,namespace}`. The spec's "with the gateway's namespace" needs them.
2. **Optional panels are tagged, not templated.** A panel, a row or a template variable with `"makuRequires": "logs" | "traces" | "collector" | "ratelimit"` is dropped by the template unless that feature is configured; the key itself is always removed. This is why the template now parses the JSON.
3. **Two more placeholders than the spec lists.** `__TRACE_COLLECTOR_JOB__` (the trace collector's scrape job) and `__RATELIMIT_DOMAIN__` (the rate-limit service's domain): both are platform facts the moved panels and alerts cannot guess. Unset, their panels and rules are not rendered.
4. **The `gateway` split uses the `job` label.** The chart's own scrape sets `job` to the Gateway's name. The gateway page gets a `gateway` variable over it; every other page keeps reading the model gateway only, because it shows money.
5. **`$__rate_interval` everywhere, with two exceptions the test names:** an `increase()` whose panel title states its window, and "Model provider refusals", whose one-hour window is the metric's reporting contract. A converted panel sets the panel's minimum interval to its old window, so it reads as before.
6. **Dashboards now need the rules.** They read two recording rules, so `monitoring.dashboards.enabled` without `monitoring.prometheusRule.enabled` fails the render with that reason.
7. **The traces datasource is Jaeger-compatible.** The run page's traces table uses the Jaeger query form, as ai-native-ref's does; `monitoring.dashboards.traces.uid` names such a datasource.

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `charts/agent-factory/tests/monitoring/dashedit.py` | Create | load, find and save a dashboard file in canonical form |
| `charts/agent-factory/tests/monitoring/dashboards.py`, `dashboards.sh` | Modify | conventions, optional rows, recording rules under promtool, alert-to-panel check |
| `charts/agent-factory/values.yaml`, `values.schema.json` | Modify | `monitoring.alsoCover`, `monitoring.gateway`, `monitoring.dashboards.logs`, `monitoring.dashboards.traces`, `monitoring.traces.collectorJob`, `monitoring.rateLimit` |
| `charts/agent-factory/templates/monitoring-dashboards.yaml` | Modify | placeholders, `makuRequires`, the traces variable |
| `charts/agent-factory/templates/monitoring-rules.yaml` | Modify | new files, new placeholders, `alsoCover` |
| `charts/agent-factory/templates/monitoring-logs-rules.yaml` | Create | the LogsQL rule, as a `VMRule` |
| `charts/agent-factory/files/dashboards/*.json` | Modify | one task per page |
| `charts/agent-factory/files/rules/recording.yaml`, `budgets.yaml` | Create | the two recording rules; the rate-limit alerts |
| `charts/agent-factory/files/rules/gateway.yaml`, `factory.yaml` | Modify | moved, rewritten and new alerts |
| `charts/agent-factory/tests/monitoring/*.test.yaml`, `tests/monitoring.sh`, `tests/render.sh` | Modify | promtool tests, group list, render cases |
| `charts/maku-gateway/values.yaml`, `values.schema.json`, `templates/policies-identity.yaml`, `templates/networkpolicy.yaml`, `tests/render.sh` | Modify | tracing on the model gateway |
| `hack/dashboards-shots/shots.mjs`, `grafana.yaml`, `up.sh` | Create | Grafana on the local factory and one screenshot per dashboard |
| `website/content/docs/install/observability.md`, `website/content/docs/operations/failures.md` | Modify | the new values, the datasources, the alerts |

---

## Task 1: plumbing — values, placeholders, optional panels, the test ratchet

**Files:**
- Create: `charts/agent-factory/tests/monitoring/dashedit.py`
- Modify: `charts/agent-factory/values.yaml:155-196`, `values.schema.json:262-307`
- Modify: `charts/agent-factory/templates/monitoring-dashboards.yaml` (whole file)
- Modify: `charts/agent-factory/tests/monitoring/dashboards.sh`, `dashboards.py:18-24`, `:33-52`, `:73-74`, `:402-419`
- Modify: `charts/agent-factory/tests/render.sh:757-790`
- Modify: every `files/dashboards/*.json` and `files/rules/gateway.yaml` (one mechanical replacement)

**Interfaces:**
- Consumes: nothing.
- Produces: `dashedit.load(uid) -> dict`, `dashedit.save(uid, board)`, `dashedit.panel(board, title) -> dict`, `dashedit.panels(board) -> iterator`, `dashedit.next_id(board) -> int`; the placeholder `__GATEWAY_NAMESPACE__`; the key `makuRequires`; values `monitoring.alsoCover`, `monitoring.gateway.name`, `monitoring.gateway.namespace`, `monitoring.dashboards.logs.type`, `monitoring.dashboards.traces.uid`, `monitoring.traces.collectorJob`, `monitoring.rateLimit.domain`, `monitoring.rateLimit.podPrefix`; in `dashboards.py`, the set `PENDING` and the constants `GW` and `OPTIONAL`.

- [ ] **Step 1: Write the failing tests.** In `charts/agent-factory/tests/monitoring/dashboards.sh`, replace everything from `helm template af . -n maku \` to the end with:

```bash
base=(--set maku.broker.image.tag=$digest --set maku.runController.image.tag=$digest
  --set maku.runController.images.harness.tag=$digest --set maku.runController.images.bridge.tag=$digest
  --set maku-factory.image.tag=$digest -f values-demo.yaml
  --set demo.model.apiKey=k1 --set demo.githubApp.id=123 --set demo.githubApp.privateKey=pem1
  --set maku-gateway.identity.issuer=https://kubernetes.default.svc.cluster.local --set maku-gateway.providers.demo.host=model.example.test
  --set maku-gateway.aliases.public.agent-default.model=m1 --set maku-gateway.aliases.public.tier-light.model=m2
  --set monitoring.dashboards.enabled=true --set monitoring.prometheusRule.enabled=true
  --set monitoring.gateway.namespace=gateway-ns)
# full: every optional row is in; bare: the defaults, with no logs, traces, collector or rate-limit row
full=(--set monitoring.dashboards.logs.type=victorialogs --set monitoring.dashboards.traces.uid=traces-ds
  --set monitoring.traces.collectorJob=trace-collector --set monitoring.rateLimit.domain=agent-router --set monitoring.rateLimit.podPrefix=agent-ratelimit)
extract() { # extract RENDER DIR: one <uid>.json per dashboard ConfigMap
  mkdir "$2"
  local uid
  for uid in $(yq ea -r '[select(.kind == "ConfigMap" and (.metadata.name | test("^maku-dashboard-"))) | .metadata.name | sub("^maku-dashboard-"; "")] | .[]' "$1"); do
    yq ea -r "select(.kind == \"ConfigMap\" and .metadata.name == \"maku-dashboard-$uid\") | .data.\"$uid.json\"" "$1" >"$2/$uid.json"
  done
}
helm template af . -n maku "${base[@]}" "${full[@]}" >"$tmp/full.yaml"
helm template af . -n maku "${base[@]}" >"$tmp/bare.yaml"
extract "$tmp/full.yaml" "$tmp/dashboards"
extract "$tmp/bare.yaml" "$tmp/bare"
# the recording rules the dashboards read, for promtool's rule_files
yq ea 'select(.kind == "PrometheusRule" and .metadata.name == "maku") | .spec | .groups |= map(select(.name == "maku-recording")) | del(.groups[].rules[].annotations)' "$tmp/full.yaml" >"$tmp/recording.yaml"
yq ea 'select(.kind == "PrometheusRule" and .metadata.name == "maku") | .spec' "$tmp/full.yaml" >"$tmp/rules.yaml"
python3 -I tests/monitoring/dashboards.py "$tmp/dashboards" "$tmp" "$tmp/bare" "$tmp/rules.yaml"
promtool check rules "$tmp/exprs.yaml" >/dev/null || { promtool check rules "$tmp/exprs.yaml" >&2; echo "FAIL: promtool does not parse every dashboard query" >&2; exit 1; }
(cd "$tmp" && promtool test rules queries.test.yaml) || { echo "FAIL: promtool test rules on the dashboards' queries" >&2; exit 1; }
echo "agent-factory dashboard query checks passed"
```

In `charts/agent-factory/tests/monitoring/dashboards.py`:

Replace the argument line (`:18`) with:

```python
src, out, bare_src, rules_path = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4]
```

After the `WANT` check (`:21-23`), add:

```python
bare = {f[:-5]: json.load(open(os.path.join(bare_src, f))) for f in sorted(os.listdir(bare_src)) if f.endswith(".json")}
# Pages not yet corrected (observability convergence, step 1): each page's task removes its uid.
PENDING = {"agents-overview", "agent-factory", "agent-room", "agent-run", "agent-identity", "agent-fleet", "agent-gateway", "upkeep-routines"}


def prom(p):
    return (p.get("datasource") or {}).get("type", "prometheus") == "prometheus"
```

In the first loop (`:36-52`), skip non-PromQL panels for promtool but still refuse a leftover placeholder: replace `for t in p.get("targets", []):` and the two lines after it with:

```python
        for t in p.get("targets", []):
            e = t.get("expr")
            if e is None:
                continue
            if re.search(r"__[A-Z_]+__", json.dumps(p)):
                errors.append(f"{uid}: {p.get('title')}: a placeholder is left after the render")
            if not prom(p):  # LogsQL: promtool cannot parse it
                continue
```

Replace `GW = 'job="model-gateway", namespace="maku"'` (`:74`) with:

```python
GW = 'job="model-gateway", namespace="gateway-ns"'
```

Replace the gateway-scope check (`:412-419`) with:

```python
# Every agentgateway_* selector is scoped to a gateway's job and to the gateway's namespace, which
# may differ from the release's (monitoring.gateway.namespace). The gateway page reads every gateway
# of that namespace through its `gateway` variable; every other page reads the model gateway only.
for uid, bd in boards.items():
    for p in flat(bd.get("panels", [])):
        for t in p.get("targets", []):
            for m in re.finditer(r"(agentgateway_[a-z_]+)\{((?:[^{}]|\$\{[^}]*\})*)\}", t.get("expr", "") if prom(p) else ""):
                job = 'job=~"${gateway:regex}"' if uid == "agent-gateway" and uid not in PENDING else 'job="model-gateway"'
                if job not in m.group(2) or 'namespace="gateway-ns"' not in m.group(2):
                    errors.append(f"{uid} {p.get('title')} {t['refId']}: {m.group(1)} without {job} and the gateway's namespace")

# Optional rows (logs, traces, the trace collector, the rate limiter) are absent from the bare render
# and present in the full one.
OPTIONAL = {}  # title -> uid; each page's task adds its optional panels here
for title, uid in OPTIONAL.items():
    if any(p.get("title") == title for p in flat(bare[uid]["panels"])):
        errors.append(f"{uid}: {title!r} is rendered without its datasource")
    if not any(p.get("title") == title for p in flat(boards[uid]["panels"])):
        errors.append(f"{uid}: {title!r} is missing from the full render")
for uid, bd in bare.items():
    text = json.dumps(bd)
    for word in ("makuRequires", "logs_datasource", "traces_datasource", "victoriametrics-logs", "jaeger"):
        if word in text:
            errors.append(f"{uid}: the bare render holds {word}")
for uid, bd in boards.items():
    if "makuRequires" in json.dumps(bd):
        errors.append(f"{uid}: makuRequires reaches Grafana")

# Conventions, page by page as PENDING empties: a unit on every timeseries and bar gauge, and
# $__rate_interval on every range, except an increase() whose title states its window or whose
# window is the metric's contract.
TITLED_WINDOW = re.compile(r"\b(7 d|per day|per UTC day|per hour)\b")
FIXED_BY_CONTRACT = {"Model provider refusals"}
RANGE = re.compile(r"\b(rate|irate|increase)\(\s*[a-zA-Z_:][a-zA-Z0-9_:]*(?:\{(?:[^{}]|\$\{[^}]*\})*\})?\[([^\]]+)\]")
for uid, bd in boards.items():
    if uid in PENDING:
        continue
    for p in flat(bd.get("panels", [])):
        title = p.get("title", "")
        if p.get("type") in ("timeseries", "bargauge") and not ((p.get("fieldConfig") or {}).get("defaults") or {}).get("unit"):
            errors.append(f"{uid} {title}: no unit")
        if p.get("type") != "timeseries" or not prom(p):
            continue
        for t in p.get("targets", []):
            for fn, rng in RANGE.findall(t.get("expr", "")):
                if rng == "$__rate_interval":
                    continue
                if fn == "increase" and (TITLED_WINDOW.search(title) or title in FIXED_BY_CONTRACT):
                    continue
                errors.append(f"{uid} {title} {t['refId']}: {fn}() over [{rng}], not $__rate_interval")
```

Where `queries.test.yaml` is written (search the file for `queries.test.yaml`), add `"rule_files": ["recording.yaml"]` and `"evaluation_interval": "1m"` to the top-level mapping dumped there.

In `charts/agent-factory/tests/render.sh`, replace `:788-790` (the `gwd` dashboards case and its `grep`) with:

```bash
out="$(helm template af . -n maku "${gwd[@]}" "${dash[@]}" --set monitoring.prometheusRule.enabled=true)" || { echo "FAIL: dashboards with maku-gateway do not render" >&2; fail=1; out=''; }
dashcheck "agent-factory,agent-fleet,agent-gateway,agent-identity,agent-room,agent-run,agents-overview,upkeep-routines"
grep -qF 'job=\"model-gateway\", namespace=\"maku\"' <<<"$out" || { echo "FAIL: the gateway panels read maku-gateway's job and the release namespace by default" >&2; fail=1; }
out="$(helm template af . -n maku "${gwd[@]}" "${dash[@]}" --set monitoring.prometheusRule.enabled=true --set monitoring.gateway.namespace=gateway-ns --set monitoring.gateway.name=other-gw)"
grep -qF 'job=\"other-gw\", namespace=\"gateway-ns\"' <<<"$out" && ! grep -qF 'job=\"model-gateway\"' <<<"$out" ||
  { echo "FAIL: the gateway panels do not follow monitoring.gateway" >&2; fail=1; }
# a gateway another release installs: its page and its rule group render with monitoring.alsoCover
out="$(helm template af . -n maku "${args[@]}" "${dash[@]}" --set monitoring.prometheusRule.enabled=true --set-json 'monitoring.alsoCover=["gateway","rooms"]' --set monitoring.gateway.namespace=gateway-ns)"
dashcheck "agent-factory,agent-fleet,agent-gateway,agent-identity,agent-room,agent-run,agents-overview,upkeep-routines"
ykind PrometheusRule '[.spec.groups[].name] | (contains(["maku-gateway"]) and contains(["maku-rooms"]))' 'monitoring.alsoCover renders the gateway and rooms groups'
bad 'monitoring.dashboards.enabled needs monitoring.prometheusRule.enabled' "${args[@]}" "${dash[@]}"
bad "at '/monitoring/alsoCover/0'" "${args[@]}" --set-json 'monitoring.alsoCover=["grafana"]'
bad "at '/monitoring/dashboards/logs/type'" "${args[@]}" --set monitoring.dashboards.logs.type=loki
```

Read `render.sh:186-200` and `:757-787` first: add `--set monitoring.prometheusRule.enabled=true` to the two earlier dashboard renders (`:773`, `:779`), and confirm `bad` in this file takes the message first; if it renders with other base arguments than `${args[@]}`, drop that argument from the three `bad` lines.

- [ ] **Step 2: Run them and see them fail.**

```bash
bash charts/agent-factory/tests/monitoring/dashboards.sh
```

Expected: `Error: … values don't meet the specifications of the schema … monitoring: Additional property gateway is not allowed` (the values do not exist yet), exit 1.

- [ ] **Step 3: Add the editing helper.** Create `charts/agent-factory/tests/monitoring/dashedit.py`:

```python
# SPDX-License-Identifier: Apache-2.0
"""Read and write files/dashboards/<uid>.json in its one canonical form, so an edit made by a
script diffs as the edit and nothing else. Used from the chart's directory:

    python3 -I -c 'import sys; sys.path.insert(0, "tests/monitoring"); import dashedit; ...'
"""
import json
import os

DIR = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "files", "dashboards")


def load(uid):
    with open(os.path.join(DIR, uid + ".json"), encoding="utf-8") as f:
        return json.load(f)


def save(uid, board):
    with open(os.path.join(DIR, uid + ".json"), "w", encoding="utf-8") as f:
        f.write(json.dumps(board, indent=2, ensure_ascii=False) + "\n")


def panels(board):
    """Every panel, rows and their children included."""
    for p in board.get("panels", []):
        yield p
        yield from p.get("panels", [])


def panel(board, title):
    """The one panel with this title."""
    found = [p for p in panels(board) if p.get("title") == title]
    if len(found) != 1:
        raise SystemExit(f"{board['uid']}: {len(found)} panels titled {title!r}, want 1")
    return found[0]


def next_id(board):
    return max(p.get("id", 0) for p in panels(board)) + 1
```

Check that it round-trips every file:

```bash
cd charts/agent-factory && python3 -I -c '
import sys; sys.path.insert(0, "tests/monitoring"); import dashedit, os
for f in sorted(os.listdir(dashedit.DIR)):
    dashedit.save(f[:-5], dashedit.load(f[:-5]))' && git diff --stat -- files/dashboards; cd -
```

Expected: no output from `git diff --stat`.

- [ ] **Step 4: Add the values and the schema.** In `charts/agent-factory/values.yaml`, after the `monitoring:` line (`:155`), add:

```yaml
  # Components another release installs (the broker from the maku chart, a gateway from maku-gateway):
  # their rule groups and dashboards render although this release does not enable them. Any of
  # rooms, run-path, gateway, slack.
  alsoCover: []
  # The model gateway the dashboards and rules read. name empty: maku-gateway.name; namespace empty:
  # the release namespace. The scrape must label its series job=<name>, as this chart's PodMonitor does.
  gateway:
    name: ""
    namespace: ""
  # The trace collector's scrape job. Empty: no trace pipeline panel, no collector alert.
  traces:
    collectorJob: ""
  # A rate-limit service in front of the gateway (its metrics are ratelimit_service_*): the domain it
  # counts under and its pods' name prefix, in the gateway's namespace. Empty domain: no budget
  # panels, no budget alerts.
  rateLimit:
    domain: ""
    podPrefix: ""
```

Replace the `dashboards:` block (`:193-196`) with:

```yaml
  dashboards:
    enabled: false
    labels: {}
    annotations: {}
    # Optional datasources. Empty, the pages render with metrics panels only.
    #   logs.type    victorialogs: the run page's steps, model calls, MCP calls and errors, and the
    #                gateway page's access log, read through the `logs_datasource` variable. The
    #                panels expect the fields kubernetes.pod_namespace, kubernetes.pod_labels.*,
    #                kubernetes.container_name and the gateway's JSON access log under log.*.
    #   traces.uid   the uid of a Jaeger-compatible traces datasource: the run page's traces table
    #                and the step table's trace links, through the `traces_datasource` variable.
    logs:
      type: ""
    traces:
      uid: ""
```

In `values.schema.json`, inside `monitoring.properties` add, before `"serviceMonitor"`:

```json
        "alsoCover": {"description": "Components another release installs, to cover with rules and dashboards.", "type": "array", "items": {"type": "string", "enum": ["rooms", "run-path", "gateway", "slack"]}, "uniqueItems": true},
        "gateway": {
          "description": "The model gateway the dashboards and rules read.",
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "name": {"type": "string", "pattern": "^([a-z0-9]([-a-z0-9]*[a-z0-9])?)?$"},
            "namespace": {"type": "string", "pattern": "^([a-z0-9]([-a-z0-9]*[a-z0-9])?)?$"}
          }
        },
        "traces": {
          "type": "object",
          "additionalProperties": false,
          "properties": {"collectorJob": {"type": "string", "pattern": "^[A-Za-z0-9_./-]*$"}}
        },
        "rateLimit": {
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "domain": {"type": "string", "pattern": "^[A-Za-z0-9_.-]*$"},
            "podPrefix": {"type": "string", "pattern": "^([a-z0-9]([-a-z0-9]*[a-z0-9])?)?$"}
          }
        },
```

and inside `dashboards.properties`, after `"annotations"`:

```json
            "logs": {"type": "object", "additionalProperties": false, "properties": {"type": {"type": "string", "enum": ["", "victorialogs"]}}},
            "traces": {"type": "object", "additionalProperties": false, "properties": {"uid": {"type": "string", "pattern": "^[A-Za-z0-9_-]*$"}}}
```

- [ ] **Step 5: Rewrite the dashboards template.** Replace `templates/monitoring-dashboards.yaml` from `{{- $d := .Values.monitoring.dashboards -}}` to the end with:

```yaml
{{- $m := .Values.monitoring -}}
{{- $d := $m.dashboards -}}
{{- if $d.enabled }}
{{- if not $m.prometheusRule.enabled }}
{{- fail "monitoring.dashboards.enabled needs monitoring.prometheusRule.enabled: the dashboards read the chart's recording rules (maku:run_charge_usd, maku:run_phase)" }}
{{- end }}
{{- $maku := .Values.maku -}}
{{- $runsNS := dig "runs" "namespace" "agents" $maku -}}
{{- $gw := index .Values "maku-gateway" -}}
{{- $cover := $m.alsoCover | default list -}}
{{- $mg := $m.gateway | default dict -}}
{{- $gwName := $mg.name | default $gw.name | default "model-gateway" -}}
{{- $gwNS := $mg.namespace | default .Release.Namespace -}}
{{- /* The runs' subject, as the gateway sees it (monitoring-rules.yaml's): maku-gateway.runs first.
Kubernetes names carry no regex metacharacter, so it reads the same under = and =~. */ -}}
{{- $gwRuns := $gw.runs | default dict -}}
{{- $subject := printf "system:serviceaccount:%s:%s" ($gwRuns.namespace | default $runsNS) ($gwRuns.namePrefix | default (dig "runs" "namePrefix" "run-" $maku)) -}}
{{- /* labels replace the sidecar's label rather than merge with it: empty, grafana_dashboard: "1". */ -}}
{{- $labels := $d.labels | default (dict "grafana_dashboard" "1") -}}
{{- $rooms := dig "broker" "publicURL" "" $maku | default "http://localhost:8080" | trimSuffix "/" -}}
{{- /* What a panel tagged makuRequires needs: its datasource or its platform fact. */ -}}
{{- $tracesUID := dig "traces" "uid" "" $d -}}
{{- $have := dict "logs" (eq (dig "logs" "type" "" $d) "victorialogs") "traces" (ne $tracesUID "") "collector" (ne (dig "traces" "collectorJob" "" $m) "") "ratelimit" (ne (dig "rateLimit" "domain" "" $m) "") -}}
{{- $uids := list "agents-overview" "agent-factory" "agent-room" "agent-run" "agent-identity" "agent-fleet" "upkeep-routines" -}}
{{- if or $gw.enabled (has "gateway" $cover) }}{{ $uids = append $uids "agent-gateway" }}{{ end -}}
{{- range $uid := $uids }}
{{- $text := $.Files.Get (printf "files/dashboards/%s.json" $uid)
  | replace "__GATEWAY_NAMESPACE__" $gwNS
  | replace "__NAMESPACE__" $.Release.Namespace
  | replace "__RUNS_NAMESPACE__" $runsNS
  | replace "__RUN_SUBJECT__" $subject
  | replace "__GATEWAY_NAME__" $gwName
  | replace "__TRACE_COLLECTOR_JOB__" (dig "traces" "collectorJob" "" $m)
  | replace "__RATELIMIT_DOMAIN__" (dig "rateLimit" "domain" "" $m)
  | replace "__ROOMS_URL__" $rooms }}
{{- $b := fromJson $text -}}
{{- if hasKey $b "Error" }}{{ fail (printf "files/dashboards/%s.json: %s" $uid $b.Error) }}{{ end -}}
{{- /* Drop what is tagged with a feature this install lacks: panels, rows with their children, and
template variables. The tag never reaches Grafana. */ -}}
{{- $panels := list -}}
{{- range $p := $b.panels -}}
{{- $need := get $p "makuRequires" | default "" -}}
{{- if or (not $need) (get $have $need) -}}
{{- $_ := unset $p "makuRequires" -}}
{{- if hasKey $p "panels" -}}
{{- $kids := list -}}
{{- range $k := $p.panels -}}
{{- $kn := get $k "makuRequires" | default "" -}}
{{- if or (not $kn) (get $have $kn) }}{{ $_ := unset $k "makuRequires" }}{{ $kids = append $kids $k }}{{ end -}}
{{- end -}}
{{- $_ := set $p "panels" $kids -}}
{{- end -}}
{{- $panels = append $panels $p -}}
{{- end -}}
{{- end -}}
{{- $_ := set $b "panels" $panels -}}
{{- $vars := list -}}
{{- range $v := (dig "templating" "list" list $b) -}}
{{- $need := get $v "makuRequires" | default "" -}}
{{- if or (not $need) (get $have $need) -}}
{{- $_ := unset $v "makuRequires" -}}
{{- /* A constant, not a picker: the traces table and the trace links need one datasource uid. */ -}}
{{- if eq $v.name "traces_datasource" }}{{ $_ := set $v "query" $tracesUID }}{{ end -}}
{{- $vars = append $vars $v -}}
{{- end -}}
{{- end -}}
{{- $_ := set $b.templating "list" $vars }}
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: maku-dashboard-{{ $uid }}
  namespace: {{ $.Release.Namespace }}
  labels:
    {{- include "afumbrella.labels" $ | nindent 4 }}
    {{- toYaml $labels | nindent 4 }}
  {{- with $d.annotations }}
  annotations: {{- toYaml . | nindent 4 }}
  {{- end }}
data:
  {{ $uid }}.json: |-
{{ $b | toPrettyJson | indent 4 }}
{{- end }}
{{- end }}
```

`__GATEWAY_NAMESPACE__` is replaced before `__NAMESPACE__` on purpose: the second is a substring of the first. Update the comment block at the top of the file: the JSON is now parsed and re-serialised (`fromJson`, `toPrettyJson`), which leaves `{{label}}` legends and `${var}` references as written because they are string values, and escapes `<`, `>` and `&` as `\u003c`, `\u003e`, `\u0026`, which Grafana reads back unchanged.

- [ ] **Step 6: Point every gateway selector at the gateway's namespace.**

```bash
cd charts/agent-factory
grep -c '__GATEWAY_NAME__\\", namespace=\\"__NAMESPACE__' files/dashboards/*.json
sed -i 's/__GATEWAY_NAME__\\", namespace=\\"__NAMESPACE__/__GATEWAY_NAME__\\", namespace=\\"__GATEWAY_NAMESPACE__/g' files/dashboards/*.json
sed -i 's/job="__GATEWAY_NAME__", namespace="__NAMESPACE__"/job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__"/g; s/kubectl logs -n __NAMESPACE__ -l gateway/kubectl logs -n __GATEWAY_NAMESPACE__ -l gateway/g' files/rules/gateway.yaml
grep -c 'namespace=\\"__NAMESPACE__' files/dashboards/*.json; grep -n '__NAMESPACE__' files/rules/gateway.yaml; cd -
```

Expected: after the `sed`, the remaining `namespace=\"__NAMESPACE__` matches in the dashboards are the factory's and the broker's own series (for example `namespace="__NAMESPACE__", pod="agent-factory-0"`), none beside an `agentgateway_` name; `gateway.yaml` holds no `__NAMESPACE__`.

In `templates/monitoring-rules.yaml`, add the same derivation and replacements: after `{{- $runsNS := … -}}` add

```yaml
{{- $m := .Values.monitoring -}}
{{- $cover := $m.alsoCover | default list -}}
{{- $mg := $m.gateway | default dict -}}
```

change the three component conditions to read `or $maku.enabled (has "rooms" $cover)`, `or $maku.runController.enabled (has "run-path" $cover)` (keeping it nested under the rooms condition only when `$maku.enabled`: with `alsoCover` it stands alone), `or (include "afumbrella.slackState" . | fromJson).enabled (has "slack" $cover)` and `or $gw.enabled (has "gateway" $cover)`; and in the `replace` chain put `| replace "__GATEWAY_NAMESPACE__" ($mg.namespace | default $.Release.Namespace)` before `| replace "__NAMESPACE__" …`, and change the gateway name to `($mg.name | default $gw.name | default "model-gateway")`.

- [ ] **Step 7: Run to pass.**

```bash
bash charts/agent-factory/tests/monitoring/dashboards.sh
bash charts/agent-factory/tests/monitoring.sh
bash charts/agent-factory/tests/render.sh
```

Expected: the first fails only on `maku-recording` being absent from the render (`recording.yaml` holds no group, so `promtool test rules` reports `no rule files`); Task 2 adds the group. The other two exit 0. If `dashboards.sh` fails on anything else, fix it here.

- [ ] **Step 8: Commit.**

```bash
git add charts/agent-factory
git commit -m "feat(chart): monitoring values for an external gateway and optional dashboard rows"
```

---

## Task 2: the two recording rules, and the queries that read them

**Files:**
- Create: `charts/agent-factory/files/rules/recording.yaml`, `charts/agent-factory/tests/monitoring/recording.test.yaml`
- Modify: `charts/agent-factory/templates/monitoring-rules.yaml` (`$files`, `$on`), `charts/agent-factory/tests/monitoring.sh:33`
- Modify: `charts/agent-factory/files/rules/gateway.yaml` (`agent_cost:gateway_run_usd`, `AgentCostCrossCheckMismatch`)
- Modify: `charts/agent-factory/files/dashboards/{agent-factory,agent-fleet,agent-identity,agent-room,agent-run,agents-overview}.json`
- Modify: `charts/agent-factory/tests/monitoring/dashboards.py:378` (`PER_RUN`)

**Interfaces:**
- Consumes: Task 1's `dashedit`, `__GATEWAY_NAMESPACE__`.
- Produces: the series `maku:run_charge_usd{run, gen_ai_request_model, pod, …}` (the gateway's priced counter per run, one series per proxy pod, labelled `run`) and `maku:run_phase{run_id, phase}` (value 1 at each run's latest phase); the group `maku-recording`.

- [ ] **Step 1: Write the failing test.** Create `charts/agent-factory/tests/monitoring/recording.test.yaml`:

```yaml
# The two recording rules the dashboards and the cost cross-check read (group maku-recording).
rule_files: [rules.yaml]
evaluation_interval: 1m
tests:
  # maku:run_charge_usd: the gateway's priced counter, per proxy pod, with the run's id as `run`.
  # Another gateway's series and a subject outside the runs are left out.
  - interval: 1m
    input_series:
      - {series: 'agentgateway_gen_ai_client_cost_usd_total{job="model-gateway", namespace="maku", pod="gw-0", ar_agent="system:serviceaccount:agents:run-aaaaaaaa", gen_ai_request_model="m1"}', values: '2x10'}
      - {series: 'agentgateway_gen_ai_client_cost_usd_total{job="model-gateway", namespace="maku", pod="gw-1", ar_agent="system:serviceaccount:agents:run-aaaaaaaa", gen_ai_request_model="m1"}', values: '1x10'}
      - {series: 'agentgateway_gen_ai_client_cost_usd_total{job="other-gateway", namespace="maku", pod="x-0", ar_agent="system:serviceaccount:agents:run-aaaaaaaa", gen_ai_request_model="m1"}', values: '9x10'}
      - {series: 'agentgateway_gen_ai_client_cost_usd_total{job="model-gateway", namespace="maku", pod="gw-0", ar_agent="system:serviceaccount:maku:room-broker", gen_ai_request_model="m1"}', values: '7x10'}
    promql_expr_test:
      - expr: sum by (run, gen_ai_request_model) (maku:run_charge_usd)
        eval_time: 5m
        exp_samples:
          - {labels: '{run="aaaaaaaa", gen_ai_request_model="m1"}', value: 3}
      - expr: agent_cost:gateway_run_usd
        eval_time: 5m
        exp_samples:
          - {labels: 'agent_cost:gateway_run_usd{run="aaaaaaaa"}', value: 3}
  # maku:run_phase: one series per run, at its latest phase, though an old kube-state-metrics pod
  # left a stale Pending at 1.
  - interval: 1m
    input_series:
      - {series: 'agentrun_status_phase{namespace="agents", run_id="aaaaaaaa", phase="Pending", pod="ksm-old"}', values: '1x10'}
      - {series: 'agentrun_status_phase{namespace="agents", run_id="aaaaaaaa", phase="Succeeded", pod="ksm-new"}', values: '_x12 1x17'}
      - {series: 'agentrun_status_phase{namespace="agents", run_id="cccccccc", phase="Running", pod="ksm-new"}', values: '1x30'}
      - {series: 'agentrun_status_phase{namespace="other", run_id="zzzzzzzz", phase="Running", pod="ksm-new"}', values: '1x30'}
    promql_expr_test:
      - expr: sum by (phase) (maku:run_phase)
        eval_time: 29m
        exp_samples:
          - {labels: '{phase="Succeeded"}', value: 1}
          - {labels: '{phase="Running"}', value: 1}
```

`tests/monitoring.sh` renders with the default gateway namespace (`maku`), which is why these series carry `namespace="maku"`.

- [ ] **Step 2: Run it and see it fail.**

```bash
bash charts/agent-factory/tests/monitoring.sh
```

Expected: `FAIL: promtool test rules`, with `recording.test.yaml` reporting no sample for `maku:run_charge_usd`.

- [ ] **Step 3: Add the rules.** Create `charts/agent-factory/files/rules/recording.yaml`:

```yaml
# The joins the dashboards and the alerts share (group maku-recording), each written once.
# Placeholders as in gateway.yaml. Rendered whenever the PrometheusRule is: the dashboards read both
# rules, so monitoring.dashboards.enabled requires monitoring.prometheusRule.enabled.
name: maku-recording
rules:
  # A run's priced spend at the model gateway, per proxy pod and served model, with the run's id as
  # `run`: the gateway's own counter, scoped to this gateway and to run subjects in one place. It is
  # born holding the run's first priced call, as its source is: read it through max_over_time(), or
  # increase() with the `unless … offset` guard, never a bare increase().
  - record: maku:run_charge_usd
    expr: label_replace(agentgateway_gen_ai_client_cost_usd_total{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+"}, "run", "$1", "ar_agent", "__RUN_SUBJECT__(.+)")
  # Each run at its latest phase, once. kube-state-metrics exports a 0/1 series per phase and pod;
  # a replaced pod leaves its last phase at 1, so the newest sample wins.
  - record: maku:run_phase
    expr: max by (run_id, phase) (agentrun_status_phase{namespace="__RUNS_NAMESPACE__"} == 1) and on (run_id, phase) topk by (run_id) (1, timestamp(agentrun_status_phase{namespace="__RUNS_NAMESPACE__"} == 1))
```

In `templates/monitoring-rules.yaml`: put `"recording"` first in `$files` (`{{- $files := list "recording" "rooms" "factory" "run-path" "slack" "gateway" -}}`) and start `$on` with it (`{{- $on := list "recording" -}}`). When no gateway is covered, add `maku:run_charge_usd` to `$drop` (beside the existing gateway condition: `{{- if not (or $gw.enabled (has "gateway" $cover)) }}{{ $drop = append $drop "maku:run_charge_usd" }}{{ end -}}`).

In `files/rules/gateway.yaml`, replace the `agent_cost:gateway_run_usd` rule's `expr` with:

```yaml
    expr: sum by (run) (max_over_time(maku:run_charge_usd[6h]))
```

and in `AgentCostCrossCheckMismatch`, replace each of the three `label_replace(<fn>(agentgateway_gen_ai_client_cost_usd_total{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+"}…), "run", "$1", "ar_agent", "__RUN_SUBJECT__(.+)")` forms by the same function over the record: `changes(maku:run_charge_usd[40m])`, `maku:run_charge_usd unless maku:run_charge_usd offset 40m`, and `changes(maku:run_charge_usd[10m])`, each still under its `sum by (run)` or `count by (run)`. Keep the rule's comments; replace "the gateway's own priced counter" by "the gateway's priced counter, through maku:run_charge_usd".

In `tests/monitoring.sh:33`, the expected groups become `"maku-recording maku-rooms maku-factory maku-run-path maku-slack maku-gateway"`.

- [ ] **Step 4: Rewrite the dashboards' queries.** Run from `charts/agent-factory`:

```bash
python3 -I - <<'EOF'
import re, sys
sys.path.insert(0, "tests/monitoring")
import dashedit

SEL = r'agentgateway_gen_ai_client_cost_usd_total\{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__"(?:, ar_agent=(~?)"__RUN_SUBJECT__([^"]*)")?\}'
PHASE = ('max by (run_id, phase) (agentrun_status_phase{namespace="__RUNS_NAMESPACE__"} == 1) and on (run_id, phase) '
         'topk by (run_id) (1, timestamp(agentrun_status_phase{namespace="__RUNS_NAMESPACE__"} == 1))')
PHASE_LIVE = ('max by (run_id, phase) (agentrun_status_phase{namespace="__RUNS_NAMESPACE__", phase=~"Pending|Running"} == 1) and on (run_id, phase) '
              'topk by (run_id) (1, timestamp(agentrun_status_phase{namespace="__RUNS_NAMESPACE__"} == 1))')


def charge(m):
    regex, run = m.group(1), m.group(2)
    if run is None or run in (".*", ".+"):
        return "maku:run_charge_usd"
    return 'maku:run_charge_usd{run%s"%s"}' % ("=~" if regex else "=", run)


changed = 0
for uid in ("agent-factory", "agent-fleet", "agent-identity", "agent-room", "agent-run", "agents-overview"):
    b = dashedit.load(uid)
    for p in dashedit.panels(b):
        for t in p.get("targets", []):
            e = t.get("expr")
            if not e:
                continue
            new = re.sub(SEL, charge, e).replace(PHASE_LIVE, 'maku:run_phase{phase=~"Pending|Running"}').replace(PHASE, "maku:run_phase")
            if new != e:
                t["expr"], changed = new, changed + 1
    dashedit.save(uid, b)
print(changed, "queries rewritten")
EOF
grep -c '"expr".*agentgateway_gen_ai_client_cost_usd_total' files/dashboards/*.json
grep -o "topk by (run_id) (1, timestamp(agentrun_status_phase" files/dashboards/*.json | wc -l
```

Expected: `14 queries rewritten` (ten cost queries, four phase queries), every count `0`, and `0`. (The script was dry-run on a copy of the files while planning: 14.) One description on the run page still names the gateway's counter in prose: reword it to say the cost is read through `maku:run_charge_usd`.

The record keeps every label of its source, `ar_agent` included, and adds `run`. So a query the script leaves as `label_replace(sum by (ar_agent, …) (max_over_time(maku:run_charge_usd[…])), "run", "$1", "ar_agent", "__RUN_SUBJECT__(.*)")` is still right. Read each rewritten query (`git diff -U0 -- files/dashboards | grep '^+.*maku:run_'`) and simplify the six that keep that shape (agent-fleet "Spend by model and principal"; agent-identity "Runs" F, "Spend by model", "Spend by model per day"; agent-room "Spend", "Runs of this room" E):

| Shape left by the script | Rewrite to |
|---|---|
| `label_replace(sum by (ar_agent, gen_ai_request_model) (X), "run", "$1", "ar_agent", "__RUN_SUBJECT__(.*)")` | `sum by (run, gen_ai_request_model) (X)` |
| `label_replace(sum by (ar_agent) (sum by (ar_agent, gen_ai_request_model) (X)), "run_id", "$1", "ar_agent", "__RUN_SUBJECT__(.*)")` | `label_replace(sum by (run) (X), "run_id", "$1", "run", "(.*)")` |

After this, `grep -c '__RUN_SUBJECT__(' files/dashboards/*.json` counts only the token queries, which still read `agentgateway_gen_ai_client_token_usage_sum` by `ar_agent`.

- [ ] **Step 5: Tell the page test about the record.** In `dashboards.py`, replace `PER_RUN` (`:378`) with:

```python
PER_RUN = ("agentgateway_gen_ai_client_token_usage_sum", "maku:run_charge_usd")
```

and in the "no bare increase()" loop (`:425-432`), `BORN` stays `PER_RUN + ("agentgateway_gen_ai_server_request_duration_count",)`; its regex must accept a name without a selector: change `r"increase\(\s*" + s + r"\{"` to `r"increase\(\s*" + re.escape(s) + r"[\{\[]"`.

- [ ] **Step 6: Run to pass.**

```bash
bash charts/agent-factory/tests/monitoring.sh
bash charts/agent-factory/tests/monitoring/dashboards.sh
bash charts/agent-factory/tests/promql-only.sh
```

Expected: all three print their `… passed` line. The behaviour rows of `dashboards.py:150-175` (room spend 3 and 1, identity spend by model 5 and 4, run cost 6, fleet spend by model and principal, runs by phase, runs in flight 2) pass unchanged: they are the proof that the rewrite kept every figure.

- [ ] **Step 7: Commit.**

```bash
git add charts/agent-factory
git commit -m "refactor(chart): two recording rules replace the repeated cost and phase joins"
```

---

## Task 3: the run page (`agent-run`)

**Files:**
- Modify: `charts/agent-factory/files/dashboards/agent-run.json`
- Modify: `charts/agent-factory/tests/monitoring/dashboards.py` (`PENDING`, `OPTIONAL`)

**Interfaces:**
- Consumes: `dashedit`, `makuRequires`, `__GATEWAY_NAMESPACE__`, the pod label `agents.ogenki.io/run-id` (`internal/runctl/objects.go:16`).
- Produces: template variables `logs_datasource` and `traces_datasource` on this page.

Brought in from ai-native-ref, each in the chart's form:

| Panel | Type | Requires | Query in the chart's form |
|---|---|---|---|
| Steps | table | logs | `kubernetes.pod_namespace:"__RUNS_NAMESPACE__" AND kubernetes.pod_labels.agents.ogenki.io/run-id:"${run}" AND kubernetes.container_name:"harness" AND _msg:~"^agent-run step " \| extract_regexp "^agent-run step (?P<step>[0-9]+): (?P<tool>[^\|]*) [\|] (?P<intent>.*?) [\|] (?P<command>.*) [\|] trace_id=(?P<trace_id>[0-9a-f]{32})$" \| stats by (step) row_min(_time, _time, tool, intent, command, trace_id) as first, count() as logged \| unpack_json from first \| sort by (step) \| rename trace_id as log.trace_id \| fields _time, step, tool, intent, command, logged, log.trace_id` |
| Distinct steps | stat | logs | A: the same filter, `\| extract_regexp "^agent-run step (?P<step>[0-9]+):" \| stats count_uniq(step) as steps`; B: `\| stats count_uniq(kubernetes.pod_uid) as attempts` |
| Model calls through the gateway | logs | logs | `kubernetes.pod_namespace:"__GATEWAY_NAMESPACE__" AND kubernetes.pod_labels.gateway.networking.k8s.io/gateway-name:"__GATEWAY_NAME__" AND log.x_ar_agent:"__RUN_SUBJECT__${run}" AND log.http.path:~"chat/completions"`, then ai-native-ref's `format` pipeline unchanged |
| MCP calls | logs | logs | `kubernetes.pod_namespace:"__GATEWAY_NAMESPACE__" AND log.x_ar_agent:"__RUN_SUBJECT__${run}" AND log.mcp.method.name:*`, then the `format` pipeline, the gateway's name first in the line |
| Errors | logs | logs | A: the harness's `^agent-run error` lines; B: `kubernetes.pod_namespace:"__GATEWAY_NAMESPACE__" AND log.x_ar_agent:"__RUN_SUBJECT__${run}" AND log.http.status:~"^[45]"` |
| Step log (row "Raw step log") | logs | logs | the harness's `^agent-run` lines, raw |
| Run traces (row "Traces") | table | traces | Jaeger search, service `agent-harness`, tags `agent.run_id=${run}`, limit 20 |

Corrections made on the way: the run's pod is selected by its `run-id` label (ai-native-ref hard-coded `run-<id>` and the namespace `agents`); "Model calls" names the model gateway and no longer says "agent-router"; "MCP calls" no longer filters on the model gateway's name, which made it empty, and reads every gateway of the gateway namespace; the second traces table ("agent-router traces"), which searched a service no run calls any more, is not brought in. "Tokens in / out" gets its unit.

- [ ] **Step 1: Make the test demand it.** In `dashboards.py`, remove `"agent-run"` from `PENDING` and set:

```python
OPTIONAL = {
    "Steps": "agent-run", "Distinct steps": "agent-run", "Model calls through the gateway": "agent-run",
    "MCP calls": "agent-run", "Errors": "agent-run", "Step log": "agent-run", "Run traces": "agent-run",
}
```

- [ ] **Step 2: Run it and see it fail.**

```bash
bash charts/agent-factory/tests/monitoring/dashboards.sh
```

Expected: `FAIL: agent-run: 'Steps' is missing from the full render` (and the six others), and `FAIL: agent-run Tokens in / out: no unit`.

- [ ] **Step 3: Edit the page.** Run from `charts/agent-factory`:

```bash
python3 -I - <<'EOF'
import sys
sys.path.insert(0, "tests/monitoring")
import dashedit

b = dashedit.load("agent-run")
LOGS = {"type": "victoriametrics-logs-datasource", "uid": "${logs_datasource}"}
TRACES = {"type": "jaeger", "uid": "${traces_datasource}"}
POD = 'kubernetes.pod_namespace:"__RUNS_NAMESPACE__" AND kubernetes.pod_labels.agents.ogenki.io/run-id:"${run}" AND kubernetes.container_name:"harness"'
GWNS = 'kubernetes.pod_namespace:"__GATEWAY_NAMESPACE__" AND log.x_ar_agent:"__RUN_SUBJECT__${run}"'
LEVEL = (' | copy log.level as level | format if (log.http.status:~"^4" OR -log.http.status:*) "warn" as level'
         ' | format if (log.http.status:~"^5") "error" as level | rename log.trace.id as log.trace_id')
LOGOPTS = {"showTime": True, "wrapLogMessage": False, "sortOrder": "Ascending", "enableLogDetails": True}

b["templating"]["list"][1:1] = [
    {"name": "logs_datasource", "type": "datasource", "query": "victoriametrics-logs-datasource", "makuRequires": "logs"},
    {"name": "traces_datasource", "type": "constant", "query": "", "hide": 2, "makuRequires": "traces"},
]

steps = {
    "id": 17, "type": "table", "title": "Steps", "makuRequires": "logs",
    "description": "One row per step number, at its first occurrence: a resumed attempt re-logs the conversation's earlier steps, so lines repeat across pods. logged = how many times the line was written.",
    "gridPos": {"x": 0, "y": 9, "w": 20, "h": 10}, "datasource": LOGS,
    "targets": [{"refId": "A", "queryType": "instant", "expr": POD + ' AND _msg:~"^agent-run step " | extract_regexp "^agent-run step (?P<step>[0-9]+): (?P<tool>[^|]*) [|] (?P<intent>.*?) [|] (?P<command>.*) [|] trace_id=(?P<trace_id>[0-9a-f]{32})$" | stats by (step) row_min(_time, _time, tool, intent, command, trace_id) as first, count() as logged | unpack_json from first | sort by (step) | rename trace_id as log.trace_id | fields _time, step, tool, intent, command, logged, log.trace_id'}],
    "transformations": [
        {"id": "extractFields", "options": {"source": "labels", "format": "json", "replace": False, "keepTime": False}},
        {"id": "convertFieldType", "options": {"conversions": [{"targetField": "step", "destinationType": "number"}, {"targetField": "logged", "destinationType": "number"}]}},
        {"id": "organize", "options": {"excludeByName": {"labels": True, "Line": True, "id": True, "streams": True, "streamId": True},
                                       "indexByName": {"Time": 0, "step": 1, "tool": 2, "intent": 3, "command": 4, "logged": 5, "log.trace_id": 6},
                                       "renameByName": {"log.trace_id": "trace"}}},
        {"id": "sortBy", "options": {"sort": [{"field": "step"}]}},
    ],
    "fieldConfig": {"defaults": {"custom": {"cellOptions": {"type": "auto"}, "inspect": True}}, "overrides": [
        {"matcher": {"id": "byName", "options": "Time"}, "properties": [{"id": "unit", "value": "time:HH:mm:ss"}, {"id": "custom.width", "value": 90}]},
        {"matcher": {"id": "byName", "options": "step"}, "properties": [{"id": "custom.width", "value": 55}]},
        {"matcher": {"id": "byName", "options": "tool"}, "properties": [{"id": "custom.width", "value": 190}]},
        {"matcher": {"id": "byName", "options": "intent"}, "properties": [{"id": "custom.width", "value": 420}]},
        {"matcher": {"id": "byName", "options": "logged"}, "properties": [{"id": "custom.width", "value": 70}]},
        # A URL link, which interpolates variables: the trace opens in Explore on the traces datasource.
        # Without one the link opens Explore on its default datasource.
        {"matcher": {"id": "byName", "options": "trace"}, "properties": [{"id": "custom.width", "value": 110}, {"id": "links", "value": [
            {"title": "View trace", "url": "/explore?left={\"datasource\":\"${traces_datasource}\",\"queries\":[{\"query\":\"${__value.raw}\"}]}", "targetBlank": True}]}]},
    ]},
}
distinct = {
    "id": 13, "type": "stat", "title": "Distinct steps", "makuRequires": "logs",
    "description": "Distinct step numbers, not lines: a resume re-logs the earlier steps. attempts = harness pods.",
    "gridPos": {"x": 20, "y": 9, "w": 4, "h": 10}, "datasource": LOGS,
    "options": {"reduceOptions": {"calcs": ["lastNotNull"]}, "textMode": "value_and_name", "colorMode": "none", "graphMode": "none", "orientation": "vertical"},
    "fieldConfig": {"defaults": {"unit": "short", "color": {"mode": "fixed", "fixedColor": "text"}}, "overrides": []},
    "targets": [
        {"refId": "A", "queryType": "stats", "expr": POD + ' AND _msg:~"^agent-run step " | extract_regexp "^agent-run step (?P<step>[0-9]+):" | stats count_uniq(step) as steps'},
        {"refId": "B", "queryType": "stats", "expr": POD + ' AND _msg:~"^agent-run step " | stats count_uniq(kubernetes.pod_uid) as attempts'},
    ],
}
model = {
    "id": 6, "type": "logs", "title": "Model calls through the gateway", "makuRequires": "logs",
    "description": "This run's model calls as the model gateway logged them: method, path, status, duration, model and tokens.",
    "gridPos": {"x": 0, "y": 19, "w": 12, "h": 8}, "datasource": LOGS, "options": LOGOPTS,
    "targets": [{"refId": "A", "queryType": "instant", "expr": 'kubernetes.pod_namespace:"__GATEWAY_NAMESPACE__" AND kubernetes.pod_labels.gateway.networking.k8s.io/gateway-name:"__GATEWAY_NAME__" AND log.x_ar_agent:"__RUN_SUBJECT__${run}" AND log.http.path:~"chat/completions" | format "<log.http.method> <log.http.path> → <log.http.status> in <log.duration> · <log.gen_ai.request.model> · in <log.gen_ai.usage.input_tokens> (cached <log.gen_ai.usage.cache_read.input_tokens>) · out <log.gen_ai.usage.output_tokens> tokens" as _msg | format if (-log.http.status:*) "<log.http.method> <log.http.path> → no response after <log.duration> · <log.gen_ai.request.model>" as _msg' + LEVEL}],
}
mcp = {
    "id": 7, "type": "logs", "title": "MCP calls", "makuRequires": "logs",
    "description": "This run's MCP calls through any gateway of the gateway namespace: gateway, target server and tool, method, status and duration. Calls to the broker's own tools are not here: they do not cross a gateway.",
    "gridPos": {"x": 12, "y": 19, "w": 12, "h": 8}, "datasource": LOGS, "options": LOGOPTS,
    "targets": [{"refId": "A", "queryType": "instant", "expr": GWNS + ' AND log.mcp.method.name:* | format "<kubernetes.pod_labels.gateway.networking.k8s.io/gateway-name>: <log.mcp.method.name> → <log.http.status> in <log.duration>" as _msg | format if (log.gen_ai.tool.name:*) "<kubernetes.pod_labels.gateway.networking.k8s.io/gateway-name>: <log.mcp.target>.<log.gen_ai.tool.name> (<log.mcp.method.name>) → <log.http.status> in <log.duration>" as _msg' + LEVEL}],
}
errors = {
    "id": 8, "type": "logs", "title": "Errors", "makuRequires": "logs",
    "description": "Harness errors and gateway 4xx or 5xx answers for this run. Empty is good.",
    "gridPos": {"x": 0, "y": 27, "w": 24, "h": 6}, "datasource": LOGS, "options": dict(LOGOPTS, wrapLogMessage=True),
    "targets": [
        {"refId": "A", "queryType": "instant", "expr": POD + ' AND _msg:~"^agent-run error" | format "error" as level'},
        {"refId": "B", "queryType": "instant", "expr": GWNS + ' AND log.http.status:~"^[45]" | format "<log.http.method> <log.http.path> → <log.http.status> in <log.duration> <log.error>" as _msg' + LEVEL},
    ],
}
raw = {
    "id": 100, "type": "row", "title": "Raw step log", "collapsed": True, "makuRequires": "logs", "gridPos": {"x": 0, "y": 38, "w": 24, "h": 1},
    "panels": [{
        "id": 5, "type": "logs", "title": "Step log", "description": "Every agent-run line, raw: steps, the summary and the shutdown lines.",
        "gridPos": {"x": 0, "y": 39, "w": 24, "h": 10}, "datasource": LOGS, "options": dict(LOGOPTS, wrapLogMessage=True),
        "targets": [{"refId": "A", "queryType": "instant", "expr": POD + ' AND _msg:~"^agent-run" | extract_regexp "[|] trace_id=(?P<trace_id>[0-9a-f]{32})$" | rename trace_id as log.trace_id | replace_regexp (" [|] trace_id=[0-9a-f]{32}$", "") | replace_regexp ("^agent-run:? ", "") | format "info" as level'}],
    }],
}
traces = {
    "id": 102, "type": "row", "title": "Traces", "collapsed": True, "makuRequires": "traces", "gridPos": {"x": 0, "y": 40, "w": 24, "h": 1},
    "panels": [{
        "id": 14, "type": "table", "title": "Run traces",
        "description": "One trace per attempt (a resume starts a new one). Each holds the harness's spans and, with tracing on at the gateway, the spans of its model and MCP calls.",
        "gridPos": {"x": 0, "y": 41, "w": 24, "h": 6}, "datasource": TRACES,
        "targets": [{"refId": "A", "queryType": "search", "service": "agent-harness", "tags": "agent.run_id=${run}", "limit": 20}],
    }],
}
# after "Cost by model" (id 19), before "Cost: ledger vs gateway" (id 20), whose y (33) already leaves the room
at = next(i for i, p in enumerate(b["panels"]) if p.get("id") == 20)
b["panels"][at:at] = [steps, distinct, model, mcp, errors]
rows = next(i for i, p in enumerate(b["panels"]) if p.get("id") == 299)
b["panels"][rows:rows] = [raw]
gw = next(i for i, p in enumerate(b["panels"]) if p.get("id") == 101)
b["panels"][gw + 1:gw + 1] = [traces]
dashedit.panel(b, "Tokens in / out")["fieldConfig"] = {"defaults": {"unit": "short"}, "overrides": []}
dashedit.save("agent-run", b)
EOF
```

Before running it, check two assumptions against the file: `python3 -I -c 'import json; d=json.load(open("files/dashboards/agent-run.json")); print([v["name"] for v in d["templating"]["list"]], dict((p["id"], p.get("fieldConfig")) for p in d["panels"][9]["panels"]))'` must show `datasource` first in the variables and the current `fieldConfig` of panel 9; if panel 9 already holds overrides or other defaults, set only `["fieldConfig"]["defaults"]["unit"] = "short"` instead of replacing the object.

- [ ] **Step 4: Run to pass.**

```bash
bash charts/agent-factory/tests/monitoring/dashboards.sh && bash charts/agent-factory/tests/render.sh
```

Expected: both pass. `render.sh:771` still finds no `victoriametrics-logs` or `jaeger` in the default render.

- [ ] **Step 5: Commit.**

```bash
git add charts/agent-factory
git commit -m "feat(chart): the run page gains steps, calls, errors and traces, behind optional datasources"
```

---

## Task 4: the gateway page (`agent-gateway`)

**Files:**
- Modify: `charts/agent-factory/files/dashboards/agent-gateway.json`
- Modify: `charts/agent-factory/tests/monitoring/dashboards.py` (`PENDING`, `OPTIONAL`)

**Interfaces:**
- Consumes: `dashedit`, `makuRequires`, `__RATELIMIT_DOMAIN__`; the record `agent_run:cache_read_share:ratio15m` is produced by Task 11 (the panel parses without it).
- Produces: the page's `gateway` variable (multi-value, over the `job` label).

Brought in:

| Panel | Type | Requires | Query in the chart's form |
|---|---|---|---|
| Budgets: reference tokens counted | timeseries, unit `short` | ratelimit | `sum by (key1) (increase(ratelimit_service_rate_limit_total_hits{namespace="__GATEWAY_NAMESPACE__", domain="__RATELIMIT_DOMAIN__"}[$__rate_interval]))` |
| Budgets: over the limit | timeseries, unit `short` | ratelimit | `sum by (key1) (increase(ratelimit_service_rate_limit_over_limit{namespace="__GATEWAY_NAMESPACE__", domain="__RATELIMIT_DOMAIN__"}[$__rate_interval]))` |
| Access log: 4xx and 5xx | logs | logs | `kubernetes.pod_namespace:"__GATEWAY_NAMESPACE__" AND kubernetes.pod_labels.gateway.networking.k8s.io/gateway-name:~"${gateway:regex}" AND log.http.status:~"^[45]"` |
| Prompt cache: share of input read, per run | timeseries, `percentunit`, 0 to 1 | — | `agent_run:cache_read_share:ratio15m` |

The second budget panel read ai-native-ref's `…_shadow_mode` counter under the title "would have refused"; the over-limit counter is what both of the moved budget alerts read, in shadow and enforcing, so the panel shows that.

Corrections: a `gateway` variable and a `job` split on all eight existing panels (selector `job=~"${gateway:regex}"`, `job` added to every `by (…)`, `{{job}}` first in every legend); units on "Tokens by type" and "Tokens per agent" (`suffix: tok/s`).

- [ ] **Step 1: Make the test demand it.** Remove `"agent-gateway"` from `PENDING`; add to `OPTIONAL`:

```python
    "Budgets: reference tokens counted": "agent-gateway", "Budgets: over the limit": "agent-gateway",
    "Access log: 4xx and 5xx": "agent-gateway",
```

and after the conventions loop add:

```python
# The gateway page splits every metrics panel by gateway.
if "agent-gateway" not in PENDING:
    for p in flat(boards["agent-gateway"]["panels"]):
        for t in p.get("targets", []):
            e = t.get("expr", "")
            if prom(p) and "agentgateway_" in e and not re.search(r"\bby \([^)]*\bjob\b", e):
                errors.append(f"agent-gateway {p.get('title')} {t['refId']}: not split by gateway (job)")
```

- [ ] **Step 2: Run it and see it fail.**

```bash
bash charts/agent-factory/tests/monitoring/dashboards.sh
```

Expected: `agentgateway_requests_total without job=~"${gateway:regex}" and the gateway's namespace`, `not split by gateway (job)`, `no unit` on the two token panels, and the three missing optional panels.

- [ ] **Step 3: Edit the page.** Run from `charts/agent-factory`:

```bash
python3 -I - <<'EOF'
import re, sys
sys.path.insert(0, "tests/monitoring")
import dashedit

b = dashedit.load("agent-gateway")
PROM = {"type": "prometheus", "uid": "${datasource}"}
LOGS = {"type": "victoriametrics-logs-datasource", "uid": "${logs_datasource}"}
b["templating"]["list"] += [
    {"name": "gateway", "label": "Gateway", "type": "query", "datasource": PROM, "refresh": 2, "multi": True, "includeAll": True,
     "current": {"text": "All", "value": "$__all"},
     "query": 'label_values(agentgateway_requests_total{namespace="__GATEWAY_NAMESPACE__"}, job)'},
    {"name": "logs_datasource", "type": "datasource", "query": "victoriametrics-logs-datasource", "makuRequires": "logs"},
]
for p in dashedit.panels(b):
    for t in p.get("targets", []):
        e = t["expr"].replace('job="__GATEWAY_NAME__"', 'job=~"${gateway:regex}"')
        e = re.sub(r"\bby \(", "by (job, ", e)
        e = e.replace("sum(rate(", "sum by (job) (rate(")
        t["expr"] = e
        t["legendFormat"] = "{{job}} " + t.get("legendFormat", "")
for title in ("Tokens by type (as the run meter reads them)", "Tokens per agent (top 10)"):
    dashedit.panel(b, title).setdefault("fieldConfig", {"defaults": {}, "overrides": []})["defaults"]["unit"] = "suffix: tok/s"
b["panels"] += [
    {"id": 9, "type": "timeseries", "title": "Budgets: reference tokens counted", "makuRequires": "ratelimit",
     "description": "The rate-limit service's hits per descriptor (key1): what each budget counted.",
     "gridPos": {"x": 0, "y": 24, "w": 12, "h": 8}, "datasource": PROM, "fieldConfig": {"defaults": {"unit": "short"}, "overrides": []},
     "targets": [{"refId": "A", "legendFormat": "{{key1}}", "expr": 'sum by (key1) (increase(ratelimit_service_rate_limit_total_hits{namespace="__GATEWAY_NAMESPACE__", domain="__RATELIMIT_DOMAIN__"}[$__rate_interval]))'}]},
    {"id": 10, "type": "timeseries", "title": "Budgets: over the limit", "makuRequires": "ratelimit",
     "description": "Reference tokens past a budget, per descriptor. In shadow mode they were admitted (AgentBudgetShadowOverrun); enforcing, the next calls get 429 (AgentBudgetRefused).",
     "gridPos": {"x": 12, "y": 24, "w": 12, "h": 8}, "datasource": PROM, "fieldConfig": {"defaults": {"unit": "short"}, "overrides": []},
     "targets": [{"refId": "A", "legendFormat": "{{key1}}", "expr": 'sum by (key1) (increase(ratelimit_service_rate_limit_over_limit{namespace="__GATEWAY_NAMESPACE__", domain="__RATELIMIT_DOMAIN__"}[$__rate_interval]))'}]},
    {"id": 11, "type": "logs", "title": "Access log: 4xx and 5xx", "makuRequires": "logs",
     "description": "Access log lines answered 4xx or 5xx, for the selected gateways.",
     "gridPos": {"x": 0, "y": 32, "w": 24, "h": 8}, "datasource": LOGS,
     "options": {"showTime": True, "wrapLogMessage": False, "sortOrder": "Descending", "enableLogDetails": True},
     "targets": [{"refId": "A", "queryType": "instant", "expr": 'kubernetes.pod_namespace:"__GATEWAY_NAMESPACE__" AND kubernetes.pod_labels.gateway.networking.k8s.io/gateway-name:~"${gateway:regex}" AND log.http.status:~"^[45]"'}]},
    {"id": 12, "type": "timeseries", "title": "Prompt cache: share of input read, per run",
     "description": "Under 60% with 200k input in 15 minutes fires AgentCacheReadShareLow; a run that never read after 100k input fires AgentCacheReadZero. One condensation or a resume dips one window.",
     "gridPos": {"x": 0, "y": 40, "w": 24, "h": 8}, "datasource": PROM,
     "fieldConfig": {"defaults": {"unit": "percentunit", "min": 0, "max": 1}, "overrides": []},
     "targets": [{"refId": "A", "legendFormat": "{{ar_agent}}", "expr": "agent_run:cache_read_share:ratio15m"}]},
]
dashedit.save("agent-gateway", b)
EOF
git diff -U0 -- files/dashboards/agent-gateway.json | grep '^+.*"expr"'
```

Read the printed queries. Two shapes need a hand fix: "5xx ratio by route" must keep the same `by (job, route)` on both sides of its division, and "Model latency p50 / p95" must read `sum by (job, le)`. `histogram_quantile` needs `le` in the grouping and nothing else may be lost.

- [ ] **Step 4: Run to pass.**

```bash
bash charts/agent-factory/tests/monitoring/dashboards.sh && bash charts/agent-factory/tests/render.sh
```

Expected: both pass.

- [ ] **Step 5: Commit.**

```bash
git add charts/agent-factory
git commit -m "feat(chart): the gateway page splits by gateway and gains budgets, the access log and the cache share"
```

---

## Task 5: the fleet page (`agent-fleet`)

**Files:**
- Modify: `charts/agent-factory/files/dashboards/agent-fleet.json`, `charts/agent-factory/tests/monitoring/dashboards.py`

**Interfaces:**
- Consumes: `dashedit`, `makuRequires`, `__TRACE_COLLECTOR_JOB__`.
- Produces: the panel "Trace pipeline", id 4, which Task 12's collector alert links to.

Brought in: **Trace pipeline** (timeseries, unit `ops`, `noValue` `0`, requires `collector`), four queries, each `sum(rate({__name__=~"otelcol_<x>(_total)?", job="__TRACE_COLLECTOR_JOB__"}[$__rate_interval]))` for `receiver_accepted_spans` (accepted), `receiver_refused_spans` (refused), `exporter_sent_spans` (exported), `exporter_send_failed_spans` (export failed). Not brought in: the `agents-gvisor` node-pool panel, which stays in ai-native-ref.

Units: "Runs by phase" `short`; "Tokens per run" `suffix: tok/s`; "Model provider refusals" `short` (its `[1h]` stays: the metric's contract); "Sandbox pods by phase" `short`.

- [ ] **Step 1: Make the test demand it.** Remove `"agent-fleet"` from `PENDING`; add `"Trace pipeline": "agent-fleet",` to `OPTIONAL`.

- [ ] **Step 2: Run it and see it fail.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: four `agent-fleet …: no unit` lines and `'Trace pipeline' is missing from the full render`.

- [ ] **Step 3: Edit the page.** Run from `charts/agent-factory`:

```bash
python3 -I - <<'EOF'
import sys
sys.path.insert(0, "tests/monitoring")
import dashedit

b = dashedit.load("agent-fleet")
for title, unit in (("Runs by phase", "short"), ("Tokens per run", "suffix: tok/s"), ("Model provider refusals", "short"), ("Sandbox pods by phase", "short")):
    dashedit.panel(b, title).setdefault("fieldConfig", {"defaults": {}, "overrides": []}).setdefault("defaults", {})["unit"] = unit
q = lambda name: 'sum(rate({__name__=~"otelcol_%s(_total)?", job="__TRACE_COLLECTOR_JOB__"}[$__rate_interval]))' % name
at = next(i for i, p in enumerate(b["panels"]) if p.get("title") == "Tier vs tokens and steps per run")
b["panels"].insert(at, {
    "id": 4, "type": "timeseries", "title": "Trace pipeline", "makuRequires": "collector",
    "description": "Spans per second through the trace collector. The collector names its counters with or without a _total suffix depending on its version, so the queries accept both. A stalled pipeline reads accepted above exported, or export failed above 0; no line at all means the collector is not scraped.",
    "gridPos": {"x": 0, "y": 20, "w": 24, "h": 6}, "datasource": {"type": "prometheus", "uid": "${datasource}"},
    "fieldConfig": {"defaults": {"unit": "ops", "noValue": "0"}, "overrides": []},
    "targets": [
        {"refId": "A", "legendFormat": "accepted", "expr": q("receiver_accepted_spans")},
        {"refId": "B", "legendFormat": "refused", "expr": q("receiver_refused_spans")},
        {"refId": "C", "legendFormat": "exported", "expr": q("exporter_sent_spans")},
        {"refId": "D", "legendFormat": "export failed", "expr": q("exporter_send_failed_spans")},
    ],
})
dashedit.save("agent-fleet", b)
EOF
```

- [ ] **Step 4: Run to pass.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: passes.

- [ ] **Step 5: Commit.** `git add charts/agent-factory && git commit -m "feat(chart): the fleet page gains the trace pipeline and its units"`

---

## Task 6: the factory page (`agent-factory`)

**Files:**
- Modify: `charts/agent-factory/files/dashboards/agent-factory.json`, `charts/agent-factory/tests/monitoring/dashboards.py`

**Interfaces:**
- Consumes: `dashedit`.
- Produces: nothing new.

Query fixes only; the chart is ahead. ai-native-ref's "Runs outside the cross-check (Envoy)" is not brought in: it counts series from a gateway that no longer exists.

| Panel | Unit | Window |
|---|---|---|
| Tasks by phase | `short` | — |
| PR outcomes by class | `short` | `[1d]` → `$__rate_interval`, panel `interval: 1d` |
| Tokens per finished task, p90 | `short` | `[1d]` → `$__rate_interval`, `interval: 1d` |
| Human interventions (how dark is it?) | `short` | `[1d]` → `$__rate_interval`, `interval: 1d` |
| Automatic resumes by reason | `short` | `[1d]` → `$__rate_interval`, `interval: 1d` |

The seven panels titled "(7 d)" and "Spend per UTC day: ledger vs gateway" keep their windows: their titles state them.

- [ ] **Step 1: Make the test demand it.** Remove `"agent-factory"` from `PENDING`.

- [ ] **Step 2: Run it and see it fail.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: five `no unit` lines and four `increase() over [1d], not $__rate_interval`.

- [ ] **Step 3: Edit the page.** Run from `charts/agent-factory`:

```bash
python3 -I - <<'EOF'
import sys
sys.path.insert(0, "tests/monitoring")
import dashedit

b = dashedit.load("agent-factory")
for title, window in (("Tasks by phase", None), ("PR outcomes by class", "1d"), ("Tokens per finished task, p90", "1d"),
                      ("Human interventions (how dark is it?)", "1d"), ("Automatic resumes by reason", "1d")):
    p = dashedit.panel(b, title)
    p.setdefault("fieldConfig", {"defaults": {}, "overrides": []}).setdefault("defaults", {})["unit"] = "short"
    if window:
        p["interval"] = window  # the panel's minimum interval: $__rate_interval is then the old window
        for t in p["targets"]:
            t["expr"] = t["expr"].replace("[%s]" % window, "[$__rate_interval]")
dashedit.save("agent-factory", b)
EOF
```

- [ ] **Step 4: Run to pass.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: passes.

- [ ] **Step 5: Commit.** `git add charts/agent-factory && git commit -m "fix(chart): units and rate intervals on the factory page"`

---

## Task 7: the overview (`agents-overview`)

**Files:**
- Modify: `charts/agent-factory/files/dashboards/agents-overview.json`, `charts/agent-factory/tests/monitoring/dashboards.py`

**Interfaces:**
- Consumes: `dashedit`.
- Produces: nothing new.

Query fixes only.

| Panel | Fix |
|---|---|
| Runs by phase | unit `short` |
| Pull requests by outcome | unit `short`; `[1h]` → `$__rate_interval`, `interval: 1h` |
| Router 5xx now | retitled "Gateway 5xx now" (there is no router in the chart); its `[5m]` stays: a stat, not a timeseries |

"Spend per hour, by model" keeps `[1h]`: its title states it.

- [ ] **Step 1: Make the test demand it.** Remove `"agents-overview"` from `PENDING`.

- [ ] **Step 2: Run it and see it fail.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: two `no unit` lines and one `increase() over [1h]`.

- [ ] **Step 3: Edit the page.** Run from `charts/agent-factory`:

```bash
python3 -I - <<'EOF'
import sys
sys.path.insert(0, "tests/monitoring")
import dashedit

b = dashedit.load("agents-overview")
for title in ("Runs by phase", "Pull requests by outcome"):
    dashedit.panel(b, title).setdefault("fieldConfig", {"defaults": {}, "overrides": []}).setdefault("defaults", {})["unit"] = "short"
p = dashedit.panel(b, "Pull requests by outcome")
p["interval"] = "1h"
for t in p["targets"]:
    t["expr"] = t["expr"].replace("[1h]", "[$__rate_interval]")
dashedit.panel(b, "Router 5xx now")["title"] = "Gateway 5xx now"
dashedit.save("agents-overview", b)
EOF
grep -rn "Router 5xx now" charts/agent-factory website/content 2>/dev/null
```

Expected: the `grep` prints nothing once any test or page that named the old title is updated to "Gateway 5xx now".

- [ ] **Step 4: Run to pass.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: passes.

- [ ] **Step 5: Commit.** `git add charts/agent-factory website && git commit -m "fix(chart): units and rate intervals on the overview"`

---

## Task 8: the identity page (`agent-identity`)

**Files:**
- Modify: `charts/agent-factory/tests/monitoring/dashboards.py`; `charts/agent-factory/files/dashboards/agent-identity.json` only if Step 2 names a panel

**Interfaces:**
- Consumes: Task 2's `maku:run_charge_usd`.
- Produces: nothing new.

Query fixes only: Task 2 moved its three cost queries to the record. Every timeseries and bar gauge already has a unit, and "Spend per day" keeps `[1d]` (its title states it).

- [ ] **Step 1: Make the test demand it.** Remove `"agent-identity"` from `PENDING`.

- [ ] **Step 2: Run the test.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: passes at once. If it names a panel, give that panel its unit through `dashedit` as Task 6 does, and run again.

- [ ] **Step 3: Check the page's own rules still hold.** The identity checks at `dashboards.py:370-400` ran in Step 2: one principal at a time, never ranked, Prometheus only, `maku:run_charge_usd` read through `max_over_time()`.

- [ ] **Step 4: Commit.** `git add charts/agent-factory && git commit -m "test(chart): the identity page meets the dashboard conventions"`

---

## Task 9: the room page (`agent-room`) and `upkeep-routines`

**Files:**
- Modify: `charts/agent-factory/files/dashboards/agent-room.json`, `upkeep-routines.json`, `charts/agent-factory/tests/monitoring/dashboards.py`

**Interfaces:**
- Consumes: `dashedit`.
- Produces: `PENDING` is empty and removed.

Query fixes only on both.

| Page | Panel | Fix |
|---|---|---|
| `agent-room` | Runs by phase | unit `short` |
| `agent-room` | Notes and events appended, by type | unit `short`; `[1h]` → `$__rate_interval`, `interval: 1h` |
| `upkeep-routines` | Outcomes & NoOp share | unit `short`, with an override `percentunit` on series B (the share); `[1d]` → `$__rate_interval`, `interval: 1d` |
| `upkeep-routines` | Skips by reason | unit `short`; `[1h]` → `$__rate_interval`, `interval: 1h` |

"Human MCP calls, by tool" keeps `maku_rooms_human_mcp_calls_total` in this step: its move to `maku_mcp_calls_total` is step 2, when that series exists.

- [ ] **Step 1: Make the test demand it.** In `dashboards.py`, delete the `PENDING` set and every `if uid in PENDING` and `uid not in PENDING` test that reads it.

- [ ] **Step 2: Run it and see it fail.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: four `no unit` lines and three range lines, on these two pages only.

- [ ] **Step 3: Edit the pages.** Run from `charts/agent-factory`:

```bash
python3 -I - <<'EOF'
import sys
sys.path.insert(0, "tests/monitoring")
import dashedit

for uid, fixes in (("agent-room", (("Runs by phase", None), ("Notes and events appended, by type", "1h"))),
                   ("upkeep-routines", (("Outcomes & NoOp share", "1d"), ("Skips by reason", "1h")))):
    b = dashedit.load(uid)
    for title, window in fixes:
        p = dashedit.panel(b, title)
        p.setdefault("fieldConfig", {"defaults": {}, "overrides": []}).setdefault("defaults", {})["unit"] = "short"
        if window:
            p["interval"] = window
            for t in p["targets"]:
                t["expr"] = t["expr"].replace("[%s]" % window, "[$__rate_interval]")
    if uid == "upkeep-routines":
        share = dashedit.panel(b, "Outcomes & NoOp share")
        share["fieldConfig"].setdefault("overrides", []).append(
            {"matcher": {"id": "byFrameRefID", "options": "B"}, "properties": [{"id": "unit", "value": "percentunit"}]})
    dashedit.save(uid, b)
EOF
```

- [ ] **Step 4: Run to pass.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: passes, with no `PENDING` left in `dashboards.py` (`grep -c PENDING charts/agent-factory/tests/monitoring/dashboards.py` prints `0`).

- [ ] **Step 5: Commit.** `git add charts/agent-factory && git commit -m "fix(chart): units and rate intervals on the room and upkeep pages"`

---

## Task 10: token-spend and cache alerts move into the gateway group

**Files:**
- Modify: `charts/agent-factory/files/rules/gateway.yaml` (append), `charts/agent-factory/tests/monitoring/gateway.test.yaml` (append)

**Interfaces:**
- Consumes: `__GATEWAY_NAME__`, `__GATEWAY_NAMESPACE__`, `__RUN_SUBJECT__` (regex-escaped in rules), `__DOCS__`.
- Produces: alerts `AgentRunTokenSpendHigh`, `AgentFleetTokenSpendHigh`, `AgentCacheReadZero`, `AgentCacheReadShareLow`; the record `agent_run:cache_read_share:ratio15m`.

Translation from ai-native-ref's `vmrule.yaml`: `gen_ai_client_token_usage_sum{namespace="agent-gateway", …}` becomes `agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", …}`; token type `cached_input` becomes `input_cache_read`; `gen_ai_provider_name="anthropic"` becomes `gen_ai_system="anthropic"` (agentgateway's own label); the subject regex becomes `__RUN_SUBJECT__.+`. As at the source, the gateway counts cache reads inside `input`.

- [ ] **Step 1: Write the failing tests.** Append to `charts/agent-factory/tests/monitoring/gateway.test.yaml`, under `tests:`:

```yaml
  # AgentRunTokenSpendHigh: one run past 5M input+output tokens in 8 h; a run at 4M does not fire.
  - interval: 10m
    input_series:
      - {series: 'agentgateway_gen_ai_client_token_usage_sum{job="model-gateway", namespace="maku", ar_agent="system:serviceaccount:agents:run-bigbigbi", gen_ai_token_type="input"}', values: '0+200000x60'}
      - {series: 'agentgateway_gen_ai_client_token_usage_sum{job="model-gateway", namespace="maku", ar_agent="system:serviceaccount:agents:run-smallsma", gen_ai_token_type="input"}', values: '0+80000x60'}
    alert_rule_test:
      - eval_time: 8h
        alertname: AgentRunTokenSpendHigh
        exp_alerts:
          - exp_labels: {severity: warning, ar_agent: "system:serviceaccount:agents:run-bigbigbi"}
  # AgentFleetTokenSpendHigh: the runs together past 10M in 1 h.
  - interval: 1m
    input_series:
      - {series: 'agentgateway_gen_ai_client_token_usage_sum{job="model-gateway", namespace="maku", ar_agent="system:serviceaccount:agents:run-aaaaaaaa", gen_ai_token_type="input"}', values: '0+100000x120'}
      - {series: 'agentgateway_gen_ai_client_token_usage_sum{job="model-gateway", namespace="maku", ar_agent="system:serviceaccount:agents:run-bbbbbbbb", gen_ai_token_type="output"}', values: '0+100000x120'}
    alert_rule_test:
      - {eval_time: 90m, alertname: AgentFleetTokenSpendHigh, exp_alerts: [{exp_labels: {severity: critical}}]}
  # AgentCacheReadZero: an Anthropic run past 100k input, still spending, that never read the cache.
  # A run that read fires nothing.
  - interval: 1m
    input_series:
      - {series: 'agentgateway_gen_ai_client_token_usage_sum{job="model-gateway", namespace="maku", ar_agent="system:serviceaccount:agents:run-nocachen", gen_ai_system="anthropic", gen_ai_token_type="input"}', values: '0+20000x30'}
      - {series: 'agentgateway_gen_ai_client_token_usage_sum{job="model-gateway", namespace="maku", ar_agent="system:serviceaccount:agents:run-cachedca", gen_ai_system="anthropic", gen_ai_token_type="input"}', values: '0+20000x30'}
      - {series: 'agentgateway_gen_ai_client_token_usage_sum{job="model-gateway", namespace="maku", ar_agent="system:serviceaccount:agents:run-cachedca", gen_ai_system="anthropic", gen_ai_token_type="input_cache_read"}', values: '0+17000x30'}
    alert_rule_test:
      - eval_time: 20m
        alertname: AgentCacheReadZero
        exp_alerts:
          - exp_labels: {severity: critical, ar_agent: "system:serviceaccount:agents:run-nocachen"}
    promql_expr_test:
      - expr: agent_run:cache_read_share:ratio15m{ar_agent="system:serviceaccount:agents:run-cachedca"}
        eval_time: 20m
        exp_samples:
          - {labels: 'agent_run:cache_read_share:ratio15m{ar_agent="system:serviceaccount:agents:run-cachedca"}', value: 0.85}
  # AgentCacheReadShareLow: 30% read on 300k input in 15 minutes.
  - interval: 1m
    input_series:
      - {series: 'agentgateway_gen_ai_client_token_usage_sum{job="model-gateway", namespace="maku", ar_agent="system:serviceaccount:agents:run-lowlowlo", gen_ai_system="anthropic", gen_ai_token_type="input"}', values: '0+20000x30'}
      - {series: 'agentgateway_gen_ai_client_token_usage_sum{job="model-gateway", namespace="maku", ar_agent="system:serviceaccount:agents:run-lowlowlo", gen_ai_system="anthropic", gen_ai_token_type="input_cache_read"}', values: '0+6000x30'}
    alert_rule_test:
      - eval_time: 20m
        alertname: AgentCacheReadShareLow
        exp_alerts:
          - exp_labels: {severity: warning, ar_agent: "system:serviceaccount:agents:run-lowlowlo"}
```

- [ ] **Step 2: Run them and see them fail.** `bash charts/agent-factory/tests/monitoring.sh` — Expected: `FAIL: promtool test rules`, each new case reporting no alert.

- [ ] **Step 3: Add the rules.** Append to `charts/agent-factory/files/rules/gateway.yaml`, under `rules:`:

```yaml
  # Token spend, in tokens, whatever the price: the backstop behind the factory's USD caps.
  - alert: AgentRunTokenSpendHigh
    expr: sum by (ar_agent) (increase(agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+", gen_ai_token_type=~"input|output"}[8h])) > 5e6
    for: 5m
    labels:
      severity: warning
    annotations:
      summary: "{{ $labels.ar_agent }} spent more than 5M tokens in 8h"
      description: "The factory's caps should have stopped the run first: read its cost against its tier. To stop it by hand: kubectl annotate agentrun -n __RUNS_NAMESPACE__ <name> agents.ogenki.io/revoked=budget-run"
      runbook_url: "__DOCS__/operations/failures.md#gateway-alerts"
      dashboard: "/d/agent-gateway"
  - alert: AgentFleetTokenSpendHigh
    expr: sum(increase(agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+", gen_ai_token_type=~"input|output"}[1h])) > 1e7
    for: 5m
    labels:
      severity: critical
    annotations:
      summary: "The runs spent more than 10M tokens in 1h"
      description: "Find the noisiest run on the gateway page's tokens per agent, and stop it if needed: kubectl annotate agentrun -n __RUNS_NAMESPACE__ <name> agents.ogenki.io/revoked=budget-run"
      runbook_url: "__DOCS__/operations/failures.md#gateway-alerts"
      dashboard: "/d/agent-gateway"
  # The prompt cache: the share of a run's input it read from the cache, over 15 minutes. The gateway
  # counts cache reads inside input, so the share is input_cache_read over input.
  - record: agent_run:cache_read_share:ratio15m
    expr: (sum by (ar_agent) (increase(agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+", gen_ai_token_type="input_cache_read"}[15m])) or sum by (ar_agent) (increase(agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+", gen_ai_token_type="input"}[15m])) * 0) / sum by (ar_agent) (increase(agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+", gen_ai_token_type="input"}[15m]))
  - alert: AgentCacheReadZero
    expr: sum by (ar_agent) (agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+", gen_ai_system="anthropic", gen_ai_token_type="input"}) >= 100000 unless on (ar_agent) sum by (ar_agent) (agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+", gen_ai_system="anthropic", gen_ai_token_type="input_cache_read"}) > 0 and on (ar_agent) sum by (ar_agent) (increase(agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+", gen_ai_system="anthropic", gen_ai_token_type="input"}[15m])) > 0
    labels:
      severity: critical
    annotations:
      summary: "{{ $labels.ar_agent }} read nothing from the prompt cache in its first {{ $value | humanize }} input tokens"
      description: "Every step pays the full input price. A gateway or harness change dropped the cache marker: read the run's log for 'prompt cache NOT applied'. A long run can be stopped: kubectl annotate agentrun -n __RUNS_NAMESPACE__ <name> agents.ogenki.io/revoked=budget-run"
      runbook_url: "__DOCS__/operations/failures.md#gateway-alerts"
      dashboard: "/d/agent-gateway"
  - alert: AgentCacheReadShareLow
    expr: (sum by (ar_agent) (increase(agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+", gen_ai_system="anthropic", gen_ai_token_type="input_cache_read"}[15m])) or sum by (ar_agent) (increase(agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+", gen_ai_system="anthropic", gen_ai_token_type="input"}[15m])) * 0) / sum by (ar_agent) (increase(agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+", gen_ai_system="anthropic", gen_ai_token_type="input"}[15m])) < 0.6 and on (ar_agent) sum by (ar_agent) (increase(agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", ar_agent=~"__RUN_SUBJECT__.+", gen_ai_system="anthropic", gen_ai_token_type="input"}[15m])) >= 200000
    labels:
      severity: warning
    annotations:
      summary: "{{ $labels.ar_agent }} read {{ $value | humanizePercentage }} of its input from the prompt cache over 15 minutes"
      description: "One condensation or a resume dips the share for one window. A share that stays low is the tool list changing mid-run or something dynamic in the prompt; the run page's steps show which."
      runbook_url: "__DOCS__/operations/failures.md#gateway-alerts"
      dashboard: "/d/agent-gateway"
```

- [ ] **Step 4: Run to pass.** `bash charts/agent-factory/tests/monitoring.sh` — Expected: `agent-factory monitoring checks passed`. If `AgentCacheReadZero`'s test fires nothing at 20m, the born-at-first-sample rule is the cause: start the test's series at their first value (`values: '20000+20000x30'`), as `dashboards.py:86` notes for run series.

- [ ] **Step 5: Commit.** `git add charts/agent-factory && git commit -m "feat(chart): token-spend and prompt-cache alerts on agentgateway's own names"`

---

## Task 11: the rate-limit alerts and the logs rule

**Files:**
- Create: `charts/agent-factory/files/rules/budgets.yaml`, `charts/agent-factory/tests/monitoring/budgets.test.yaml`, `charts/agent-factory/templates/monitoring-logs-rules.yaml`
- Modify: `charts/agent-factory/templates/monitoring-rules.yaml` (`$files`, `$on`, replacements), `charts/agent-factory/tests/monitoring.sh:14-33`, `charts/agent-factory/tests/render.sh` (after the rules cases, `:706`)

**Interfaces:**
- Consumes: `monitoring.rateLimit.domain`, `monitoring.rateLimit.podPrefix`, `monitoring.dashboards.logs.type` (Task 1).
- Produces: alerts `AgentRateLimitDown`, `AgentBudgetShadowOverrun`, `AgentBudgetRefused`, records `agent_router:budget_shadow_overrun_tokens:increase10m` and `agent_router:budget_refused_tokens:increase10m` (group `maku-budgets`); the object `VMRule/maku-logs` holding `AgentCacheMarkerMissing`; placeholders `__RATELIMIT_DOMAIN__`, `__RATELIMIT_POD__`.

- [ ] **Step 1: Write the failing tests.** Create `charts/agent-factory/tests/monitoring/budgets.test.yaml`:

```yaml
# The rate-limit service's alerts (group maku-budgets), rendered with monitoring.rateLimit.domain.
rule_files: [rules.yaml]
evaluation_interval: 1m
tests:
  # Shadow: over_limit grows while global_shadow_mode grows too (the calls were admitted).
  - interval: 1m
    input_series:
      - {series: 'ratelimit_service_rate_limit_over_limit{namespace="maku", domain="agent-router", key1="agent"}', values: '0x5 0+1000x20'}
      - {series: 'ratelimit_service_global_shadow_mode{namespace="maku"}', values: '0x5 0+1x20'}
      - {series: 'up{namespace="maku", pod="agent-ratelimit-0"}', values: '1x30'}
    alert_rule_test:
      - eval_time: 15m
        alertname: AgentBudgetShadowOverrun
        exp_alerts:
          - exp_labels: {severity: info, key1: agent}
      - {eval_time: 15m, alertname: AgentBudgetRefused, exp_alerts: []}
      - {eval_time: 15m, alertname: AgentRateLimitDown, exp_alerts: []}
  # Enforcing: over_limit grows and global_shadow_mode stands still.
  - interval: 1m
    input_series:
      - {series: 'ratelimit_service_rate_limit_over_limit{namespace="maku", domain="agent-router", key1="fleet_agents"}', values: '0x5 0+1000x20'}
      - {series: 'ratelimit_service_global_shadow_mode{namespace="maku"}', values: '0x30'}
      - {series: 'up{namespace="maku", pod="agent-ratelimit-0"}', values: '1x30'}
    alert_rule_test:
      - eval_time: 15m
        alertname: AgentBudgetRefused
        exp_alerts:
          - exp_labels: {severity: warning, key1: fleet_agents}
      - {eval_time: 15m, alertname: AgentBudgetShadowOverrun, exp_alerts: []}
  # No rate-limit pod up for 5 minutes.
  - interval: 1m
    input_series:
      - {series: 'up{namespace="maku", pod="agent-ratelimit-0"}', values: '0x30'}
    alert_rule_test:
      - {eval_time: 10m, alertname: AgentRateLimitDown, exp_alerts: [{exp_labels: {severity: warning}}]}
```

In `charts/agent-factory/tests/monitoring.sh`, add to the `helm template` arguments (`:14-30`) `--set monitoring.rateLimit.domain=agent-router --set monitoring.rateLimit.podPrefix=agent-ratelimit`, and make the expected groups (`:33`) `"maku-recording maku-rooms maku-factory maku-run-path maku-slack maku-gateway maku-budgets"`.

In `charts/agent-factory/tests/render.sh`, after the rules cases, add:

```bash
# The rate-limit group and the logs rule render only with what they read.
out="$(helm template af . -n maku "${gwd[@]}" "${rule[@]}")"
ynone 'select(.kind == "PrometheusRule") | .spec.groups[] | select(.name == "maku-budgets") | .name' 'no rateLimit.domain: no maku-budgets group'
ynone 'select(.kind == "VMRule") | .metadata.name' 'no logs type: no VMRule'
out="$(helm template af . -n maku "${gwd[@]}" "${rule[@]}" --set monitoring.rateLimit.domain=agent-router --set monitoring.rateLimit.podPrefix=agent-ratelimit --set monitoring.dashboards.logs.type=victorialogs)"
ykind PrometheusRule '[.spec.groups[] | select(.name == "maku-budgets") | .rules[] | (.alert // .record)] | join(",") == "AgentRateLimitDown,agent_router:budget_shadow_overrun_tokens:increase10m,agent_router:budget_refused_tokens:increase10m,AgentBudgetShadowOverrun,AgentBudgetRefused"' 'rateLimit.domain: the maku-budgets group'
ykind VMRule '(.metadata.name == "maku-logs" and .spec.groups[0].type == "vlogs" and .spec.groups[0].rules[0].alert == "AgentCacheMarkerMissing" and (.spec.groups[0].rules[0].expr | test("kubernetes.pod_namespace:\"agents\"")))' 'logs type victorialogs: the LogsQL rule, on the runs namespace'
bad 'monitoring.rateLimit.domain needs monitoring.rateLimit.podPrefix' "${gwd[@]}" "${rule[@]}" --set monitoring.rateLimit.domain=agent-router
```

- [ ] **Step 2: Run them and see them fail.** `bash charts/agent-factory/tests/monitoring.sh` — Expected: `FAIL: the production-shaped groups are '… maku-gateway'` (no `maku-budgets`).

- [ ] **Step 3: Add the rate-limit group.** Create `charts/agent-factory/files/rules/budgets.yaml`:

```yaml
# The gateway's token budgets, as a rate-limit service in front of it counts them (group
# maku-budgets), rendered only with monitoring.rateLimit.domain. Ported from ai-native-ref's
# vmrule.yaml (group agent-gateway). Placeholders as in gateway.yaml, plus __RATELIMIT_DOMAIN__
# (monitoring.rateLimit.domain) and __RATELIMIT_POD__ (monitoring.rateLimit.podPrefix).
name: maku-budgets
rules:
  - alert: AgentRateLimitDown
    expr: absent(up{namespace="__GATEWAY_NAMESPACE__", pod=~"__RATELIMIT_POD__-.*"} == 1)
    for: 5m
    labels:
      severity: warning
    annotations:
      summary: "The rate-limit service is down: the gateway's budgets count nothing"
      description: "The gateway fails open, so runs are not held to the token budgets. kubectl get pods -n __GATEWAY_NAMESPACE__ | grep __RATELIMIT_POD__"
      runbook_url: "__DOCS__/operations/failures.md#gateway-alerts"
      dashboard: "/d/agent-gateway"
  # The refusal metric, one series per mode, so each alert's severity follows the mode without
  # reading it. In shadow, the reference tokens over a budget, by bucket (key1), kept only while
  # global_shadow_mode admits calls. Enforcing, the same over_limit counter while global_shadow_mode
  # stands still: the gateway records no request series for a rate-limit 429, so the refusal is read
  # where it is decided. Both counters are created at their first increment, so a new series starts at
  # the whole overshoot and increase() reads 0 for it: compare with 10 minutes ago, absence read as 0.
  - record: agent_router:budget_shadow_overrun_tokens:increase10m
    expr: >-
      sum by (key1) (clamp_min(ratelimit_service_rate_limit_over_limit{namespace="__GATEWAY_NAMESPACE__", domain="__RATELIMIT_DOMAIN__"} - (ratelimit_service_rate_limit_over_limit{namespace="__GATEWAY_NAMESPACE__", domain="__RATELIMIT_DOMAIN__"} offset 10m or ratelimit_service_rate_limit_over_limit{namespace="__GATEWAY_NAMESPACE__", domain="__RATELIMIT_DOMAIN__"} * 0), 0)) and on () sum(clamp_min(ratelimit_service_global_shadow_mode{namespace="__GATEWAY_NAMESPACE__"} - (ratelimit_service_global_shadow_mode{namespace="__GATEWAY_NAMESPACE__"} offset 10m or ratelimit_service_global_shadow_mode{namespace="__GATEWAY_NAMESPACE__"} * 0), 0)) > 0
  - record: agent_router:budget_refused_tokens:increase10m
    expr: >-
      sum by (key1) (clamp_min(ratelimit_service_rate_limit_over_limit{namespace="__GATEWAY_NAMESPACE__", domain="__RATELIMIT_DOMAIN__"} - (ratelimit_service_rate_limit_over_limit{namespace="__GATEWAY_NAMESPACE__", domain="__RATELIMIT_DOMAIN__"} offset 10m or ratelimit_service_rate_limit_over_limit{namespace="__GATEWAY_NAMESPACE__", domain="__RATELIMIT_DOMAIN__"} * 0), 0)) > 0 unless on () sum(clamp_min(ratelimit_service_global_shadow_mode{namespace="__GATEWAY_NAMESPACE__"} - (ratelimit_service_global_shadow_mode{namespace="__GATEWAY_NAMESPACE__"} offset 10m or ratelimit_service_global_shadow_mode{namespace="__GATEWAY_NAMESPACE__"} * 0), 0)) > 0
  - alert: AgentBudgetShadowOverrun
    expr: agent_router:budget_shadow_overrun_tokens:increase10m > 0
    labels:
      severity: info
    annotations:
      summary: "Shadow: {{ $labels.key1 }} admitted {{ $value | humanize }} reference tokens over its budget in 10 minutes"
      description: "Nothing was refused: the rate-limit service is in shadow mode. Enforcing, these calls would get 429. Judge each before enforcing: a run under its factory caps here is a false refusal."
      runbook_url: "__DOCS__/operations/failures.md#gateway-alerts"
      dashboard: "/d/agent-gateway"
  - alert: AgentBudgetRefused
    expr: agent_router:budget_refused_tokens:increase10m > 0
    labels:
      severity: warning
    annotations:
      summary: "Enforcing: {{ $labels.key1 }} went {{ $value | humanize }} reference tokens over its budget in 10 minutes; its next calls get 429"
      description: "The harness logs the 429 and the run fails; the meter revokes it on its next tick. The factory's caps should have stopped it first: read the run's cost against its tier."
      runbook_url: "__DOCS__/operations/failures.md#gateway-alerts"
      dashboard: "/d/agent-gateway"
```

In `templates/monitoring-rules.yaml`: append `"budgets"` to `$files`; after the gateway block add

```yaml
{{- $rl := $m.rateLimit | default dict -}}
{{- if $rl.domain -}}
{{- if not $rl.podPrefix }}{{ fail "monitoring.rateLimit.domain needs monitoring.rateLimit.podPrefix: AgentRateLimitDown selects the service's pods by it" }}{{ end -}}
{{- $on = append $on "budgets" -}}
{{- end -}}
```

and add to the `replace` chain `| replace "__RATELIMIT_DOMAIN__" ($rl.domain | default "") | replace "__RATELIMIT_POD__" ($rl.podPrefix | default "")`.

- [ ] **Step 4: Add the logs rule.** Create `charts/agent-factory/templates/monitoring-logs-rules.yaml`:

```yaml
{{- include "afumbrella.gate" . -}}
{{- /* The one product alert that reads logs, not metrics: LogsQL, which a PrometheusRule cannot
hold. Rendered as a VictoriaMetrics operator VMRule of type vlogs, only when the rules are on and
monitoring.dashboards.logs.type is victorialogs. promtool cannot parse it: tests/render.sh holds its
shape. */}}
{{- $m := .Values.monitoring -}}
{{- if and $m.prometheusRule.enabled (eq (dig "logs" "type" "" $m.dashboards) "victorialogs") (not (has "AgentCacheMarkerMissing" ($m.prometheusRule.disabled | default list))) }}
{{- $runsNS := dig "runs" "namespace" "agents" .Values.maku -}}
{{- $docs := $m.prometheusRule.docsURL | default (printf "https://github.com/Smana/maku/blob/v%s/docs" .Chart.AppVersion) | trimSuffix "/" -}}
apiVersion: operator.victoriametrics.com/v1beta1
kind: VMRule
metadata:
  name: maku-logs
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "afumbrella.labels" . | nindent 4 }}
    vmlog: "true"
    {{- with $m.prometheusRule.labels }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
spec:
  groups:
    - name: maku-logs
      type: vlogs
      interval: 5m
      # Unaligned: each evaluation reads the 5 minutes before it, so an alert fires within about
      # 5.5 minutes of its line instead of waiting for the next aligned window.
      eval_alignment: false
      rules:
        # The harness could not patch its SDK's model call, so it sends no cache marker at all.
        # AgentCacheReadZero catches the same loss from the gateway's side.
        - alert: AgentCacheMarkerMissing
          expr: {{ printf "kubernetes.pod_namespace:%q AND kubernetes.container_name:\"harness\" AND _msg:\"prompt cache NOT applied\" | stats count() as lines | filter lines:>0" $runsNS | squote }}
          labels:
            severity: warning
          annotations:
            summary: "A run's harness logged 'prompt cache NOT applied': runs pay the full input price on every step"
            description: "A harness SDK upgrade moved the method the harness patches (images/maku-harness/site/sitecustomize.py). Roll the harness image back, then fix the patch."
            runbook_url: {{ printf "%s/operations/failures.md#gateway-alerts" $docs | quote }}
            dashboard: "/d/agent-gateway"
{{- end }}
```

The existing `monitoring.prometheusRule.disabled` check (`monitoring-rules.yaml`, the `$known` loop) refuses a name no group holds: add `{{- $known = append $known "AgentCacheMarkerMissing" -}}` before that loop so the name can be disabled.

- [ ] **Step 5: Run to pass.**

```bash
bash charts/agent-factory/tests/monitoring.sh && bash charts/agent-factory/tests/render.sh && bash charts/agent-factory/tests/schema.sh
```

Expected: all pass.

- [ ] **Step 6: Commit.** `git add charts/agent-factory && git commit -m "feat(chart): rate-limit budget alerts and the prompt-cache logs rule"`

---

## Task 12: `AgentRouterMetricContractBroken` rewritten, and three new alerts

**Files:**
- Modify: `charts/agent-factory/files/rules/gateway.yaml` (the first rule; append one), `charts/agent-factory/files/rules/factory.yaml` (append one), `charts/agent-factory/files/rules/recording.yaml` is not touched
- Create: `charts/agent-factory/files/rules/traces.yaml`, `charts/agent-factory/tests/monitoring/new-alerts.test.yaml`
- Modify: `charts/agent-factory/templates/monitoring-rules.yaml`, `charts/agent-factory/tests/monitoring.sh`, `charts/agent-factory/tests/monitoring/gateway.test.yaml:75-103`

**Interfaces:**
- Consumes: `__GATEWAY_NAMESPACE__`, `__TRACE_COLLECTOR_JOB__`, `monitoring.traces.collectorJob`.
- Produces: alerts `AgentGatewayMCPErrorRatioHigh` (gateway group), `AgentTraceCollectorDropping` (group `maku-traces`), `AgentModelRefusalsHigh` (factory group); `AgentRouterMetricContractBroken` with a route selector derived from the gateway chart.

The contract alert today matches model routes by a hand-written regex, `.*/maku-(models|clients)-.+` minus the list routes. It becomes "every route of this gateway except its list routes", and a test proves that selector against the routes `charts/maku-gateway` really renders, so a renamed route fails the gate, not the alert.

- [ ] **Step 1: Write the failing tests.** Create `charts/agent-factory/tests/monitoring/new-alerts.test.yaml`:

```yaml
rule_files: [rules.yaml]
evaluation_interval: 1m
tests:
  # AgentGatewayMCPErrorRatioHigh: 3 of 13 calls a minute to one server fail, for 10 minutes;
  # another server with no failure fires nothing.
  - interval: 1m
    input_series:
      - {series: 'agentgateway_mcp_requests_total{job="cluster-tools", namespace="maku", server="metrics", method="tools/call", outcome="success"}', values: '0+10x40'}
      - {series: 'agentgateway_mcp_requests_total{job="cluster-tools", namespace="maku", server="metrics", method="tools/call", outcome="error"}', values: '0+3x40'}
      - {series: 'agentgateway_mcp_requests_total{job="cluster-tools", namespace="maku", server="logs", method="tools/call", outcome="success"}', values: '0+10x40'}
    alert_rule_test:
      - eval_time: 25m
        alertname: AgentGatewayMCPErrorRatioHigh
        exp_alerts:
          - exp_labels: {severity: warning, job: cluster-tools, server: metrics}
  # AgentTraceCollectorDropping: the collector refuses or fails to export spans.
  - interval: 1m
    input_series:
      - {series: 'otelcol_receiver_refused_spans_total{job="trace-collector"}', values: '0+5x30'}
      - {series: 'otelcol_exporter_send_failed_spans{job="trace-collector"}', values: '0x30'}
    alert_rule_test:
      - {eval_time: 20m, alertname: AgentTraceCollectorDropping, exp_alerts: [{exp_labels: {severity: warning}}]}
  - interval: 1m
    input_series:
      - {series: 'otelcol_receiver_refused_spans_total{job="trace-collector"}', values: '0x30'}
    alert_rule_test:
      - {eval_time: 20m, alertname: AgentTraceCollectorDropping, exp_alerts: []}
  # AgentModelRefusalsHigh: three refusals in an hour for one cause and role; the counter is born at
  # its first refusal, which counts.
  - interval: 1m
    input_series:
      - {series: 'maku_factory_model_refused_total{cause="content_filter", role="implementer"}', values: '_x10 1 2 3x60'}
      - {series: 'maku_factory_model_refused_total{cause="quota", role="reviewer"}', values: '_x10 1x60'}
    alert_rule_test:
      - eval_time: 30m
        alertname: AgentModelRefusalsHigh
        exp_alerts:
          - exp_labels: {severity: warning, cause: content_filter, role: implementer}
```

In `tests/monitoring.sh`, add `--set monitoring.traces.collectorJob=trace-collector` to the render, make the expected groups end `… maku-gateway maku-budgets maku-traces`, and after the `promtool check rules` line add the route proof:

```bash
# AgentRouterMetricContractBroken counts model calls by route: every route of the gateway but its
# list routes. Prove that against the routes the gateway chart renders with these values.
routes="$(helm template af . -n maku "${gwargs[@]}" | yq ea -r 'select(.kind == "HTTPRoute") | "maku/" + .metadata.name' -)"
sel="$(yq '.groups[].rules[] | select(.alert == "AgentRouterMetricContractBroken") | .expr' "$tmp/rules-annotated.yaml" | grep -oE 'route!~"[^"]+"' | head -1 | sed -E 's/route!~"(.*)"/\1/')"
[[ -n $sel ]] || { echo "FAIL: AgentRouterMetricContractBroken has no route!~ selector" >&2; fail=1; }
n_models=$(grep -vcE "^(${sel})$" <<<"$routes" || true)
n_lists=$(grep -cE "^(${sel})$" <<<"$routes" || true)
[[ $n_models -ge 2 && $n_lists -ge 1 ]] || { echo "FAIL: the contract alert's route selector does not split the gateway's routes into model and list routes ($n_models, $n_lists): $routes" >&2; fail=1; }
grep -E "^(${sel})$" <<<"$routes" | grep -qvE -- '-list$' && { echo "FAIL: the contract alert leaves out a route that is not a list route" >&2; fail=1; }
```

`gwargs` is the array of `helm template` arguments this script already passes: move them from the inline call (`:15-30`) into `gwargs=(…)` first and use `"${gwargs[@]}"` in both places.

In `gateway.test.yaml:75-103`, the four existing `AgentRouterMetricContractBroken` cases stay as they are: they must still pass.

- [ ] **Step 2: Run them and see them fail.** `bash charts/agent-factory/tests/monitoring.sh` — Expected: `FAIL: AgentRouterMetricContractBroken has no route!~ selector` is not printed (the old expression has one), but `FAIL: the production-shaped groups are …` and `promtool test rules` fail on the three unknown alerts.

- [ ] **Step 3: Rewrite the contract alert.** In `files/rules/gateway.yaml`, replace the first rule's comment and `expr`:

```yaml
  # The metric contract: the meter reads agentgateway's token series by name and token type. Model
  # calls answered 200 with no token series, or a token type the meter does not price, is the
  # signature of an upstream rename: the meter would read zero or misprice. A model call is any
  # request on this gateway except its list routes (maku-gateway's maku-models-<class>-list), which
  # answer 200 and spend no token; tests/monitoring.sh proves the selector against the routes the
  # gateway chart renders.
  - alert: AgentRouterMetricContractBroken
    expr: (sum(increase(agentgateway_requests_total{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", status="200", route!~".*/maku-models-[a-z]+-list"}[15m])) > 0 unless sum(increase(agentgateway_gen_ai_client_token_usage_count{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__"}[15m])) > 0) or count(agentgateway_gen_ai_client_token_usage_sum{job="__GATEWAY_NAME__", namespace="__GATEWAY_NAMESPACE__", gen_ai_token_type!~"input|output|input_cache_read|input_cache_write"}) > 0
```

- [ ] **Step 4: Add the three alerts.** Append to `files/rules/gateway.yaml`:

```yaml
  # MCP calls through any gateway of the gateway namespace, per gateway and server. The outcome
  # label exists from agentgateway 1.8: on an older proxy the selector matches nothing and the alert
  # is silent, which is honest: that proxy does not say whether a call failed.
  - alert: AgentGatewayMCPErrorRatioHigh
    expr: sum by (job, server) (rate(agentgateway_mcp_requests_total{namespace="__GATEWAY_NAMESPACE__", outcome!="", outcome!="success"}[10m])) / sum by (job, server) (rate(agentgateway_mcp_requests_total{namespace="__GATEWAY_NAMESPACE__"}[10m])) > 0.1 and sum by (job, server) (increase(agentgateway_mcp_requests_total{namespace="__GATEWAY_NAMESPACE__", outcome!="", outcome!="success"}[10m])) > 5
    for: 10m
    labels:
      severity: warning
    annotations:
      summary: "{{ $value | humanizePercentage }} of MCP calls to {{ $labels.server }} through {{ $labels.job }} fail"
      description: "The MCP server behind the gateway is failing or refusing. Split by method and outcome on the gateway page; the access log names each failed call."
      runbook_url: "__DOCS__/operations/failures.md#gateway-alerts"
      dashboard: "/d/agent-gateway"
```

Append to `files/rules/factory.yaml`:

```yaml
  # A provider refusing calls (content filter, quota, an unknown model): three in an hour for one
  # cause and role. The counter is born at its first refusal, which increase() alone would drop.
  - alert: AgentModelRefusalsHigh
    expr: sum by (cause, role) ((maku_factory_model_refused_total unless maku_factory_model_refused_total offset 1h) or increase(maku_factory_model_refused_total[1h])) >= 3
    labels:
      severity: warning
    annotations:
      summary: "The model provider refused {{ $value }} calls of {{ $labels.role }} runs in an hour ({{ $labels.cause }})"
      description: "Runs of that role end without a result. The fleet page's provider refusals split by cause; a quota cause is the provider's limit, a content cause is the task or the prompt."
      runbook_url: "__DOCS__/operations/failures.md#factory-alerts"
      dashboard: "/d/agent-fleet"
```

Create `files/rules/traces.yaml`:

```yaml
# The trace collector (group maku-traces), rendered only with monitoring.traces.collectorJob. The
# collector names its counters with or without a _total suffix depending on its version.
name: maku-traces
rules:
  - alert: AgentTraceCollectorDropping
    expr: sum(rate({__name__=~"otelcol_receiver_refused_spans(_total)?", job="__TRACE_COLLECTOR_JOB__"}[10m])) > 0 or sum(rate({__name__=~"otelcol_exporter_send_failed_spans(_total)?", job="__TRACE_COLLECTOR_JOB__"}[10m])) > 0
    for: 10m
    labels:
      severity: warning
    annotations:
      summary: "The trace collector is refusing or failing to export spans"
      description: "Run, task and gateway traces are incomplete until it recovers. Refused: the collector's memory limiter or a malformed batch. Export failed: the trace store is down or unreachable. The fleet page's trace pipeline shows which."
      runbook_url: "__DOCS__/operations/failures.md#run-path-alerts"
      dashboard: "/d/agent-fleet"
```

In `templates/monitoring-rules.yaml`: append `"traces"` to `$files`, add `{{- if dig "traces" "collectorJob" "" $m }}{{ $on = append $on "traces" }}{{ end -}}`, and add `| replace "__TRACE_COLLECTOR_JOB__" (dig "traces" "collectorJob" "" $m)` to the chain. Check `website/content/docs/operations/failures.md` for the three anchors used above (`grep -n "^## \|^### " website/content/docs/operations/failures.md`); use the page's real anchors for the gateway, factory and run-path alert sections.

- [ ] **Step 5: Confirm the `outcome` label's values.** The expression assumes agentgateway reports a successful MCP call as `outcome="success"`. Check it against a proxy at 1.8 or later before merging:

```bash
kubectl -n <gateway namespace> exec deploy/<gateway> -- wget -qO- http://127.0.0.1:15020/metrics | grep '^agentgateway_mcp_requests_total' | head
```

Expected: series carrying `outcome="…"`. If the success value is not `success`, replace it in the alert's two selectors and in `new-alerts.test.yaml`. Until a 1.8 proxy is at hand, leave the expression as written and say so in the pull request.

- [ ] **Step 6: Run to pass.** `bash charts/agent-factory/tests/monitoring.sh && bash charts/agent-factory/tests/render.sh` — Expected: both pass.

- [ ] **Step 7: Commit.** `git add charts/agent-factory && git commit -m "feat(chart): MCP, trace collector and model refusal alerts; the contract alert follows the gateway's routes"`

---

## Task 13: a panel for every alert, and the test that holds it

**Files:**
- Modify: `charts/agent-factory/tests/monitoring/dashboards.py` (append), `charts/agent-factory/files/rules/*.yaml` (every `dashboard:` annotation), `charts/agent-factory/templates/monitoring-logs-rules.yaml`
- Modify: `charts/agent-factory/files/dashboards/{agent-factory,agent-room,agent-fleet,agent-gateway}.json` (new health panels)

**Interfaces:**
- Consumes: `rules_path` (Task 1's fourth argument, the full render's rules), `dashedit`.
- Produces: every alert's `dashboard` annotation in the form `/d/<uid>?viewPanel=<id>` (plus `&var-…` where it had one).

- [ ] **Step 1: Write the failing test.** Append to `dashboards.py`, before the final `if errors:`:

```python
# A panel for every alert: each alert's dashboard annotation names a dashboard and a panel that
# exist. Panels no alert links to are listed, for information.
ruleset = yaml.safe_load(open(rules_path))
linked = set()
for g in ruleset["groups"]:
    for r in g["rules"]:
        if "alert" not in r:
            continue
        m = re.match(r"^/d/([a-z-]+)\?viewPanel=(\d+)(&.*)?$", (r.get("annotations") or {}).get("dashboard", ""))
        if not m:
            errors.append(f"alert {r['alert']}: dashboard annotation {r.get('annotations', {}).get('dashboard')!r} is not /d/<uid>?viewPanel=<id>")
            continue
        uid, pid = m.group(1), int(m.group(2))
        if uid not in boards:
            errors.append(f"alert {r['alert']}: dashboard {uid} does not exist")
        elif not any(p.get("id") == pid and p.get("type") != "row" for p in flat(boards[uid]["panels"])):
            errors.append(f"alert {r['alert']}: {uid} has no panel {pid}")
        else:
            linked.add((uid, pid))
unlinked = sorted(f"{uid}: {p.get('title')}" for uid, bd in boards.items() for p in flat(bd["panels"])
                  if p.get("type") not in ("row", "text") and (uid, p.get("id")) not in linked)
print(f"{len(unlinked)} panels no alert links to (informational):")
for line in unlinked:
    print("  " + line)
```

- [ ] **Step 2: Run it and see it fail.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: one `is not /d/<uid>?viewPanel=<id>` line per alert.

- [ ] **Step 3: Add the missing panels.** The alert families with no panel today get one each. Run from `charts/agent-factory`:

```bash
python3 -I - <<'EOF'
import sys
sys.path.insert(0, "tests/monitoring")
import dashedit

PROM = {"type": "prometheus", "uid": "${datasource}"}


def ts(pid, title, desc, expr, legend, unit="short", y=0, x=0, w=8):
    return {"id": pid, "type": "timeseries", "title": title, "description": desc, "gridPos": {"x": x, "y": y, "w": w, "h": 7},
            "datasource": PROM, "fieldConfig": {"defaults": {"unit": unit, "noValue": "0"}, "overrides": []},
            "targets": [{"refId": "A", "legendFormat": legend, "expr": expr}]}


def add_row(uid, row_id, title, kids):
    b = dashedit.load(uid)
    y = max(p["gridPos"]["y"] + p["gridPos"]["h"] for p in b["panels"])
    for i, k in enumerate(kids):
        k["gridPos"].update(x=(i % 3) * 8, y=y + 1 + (i // 3) * 7)
    b["panels"].append({"id": row_id, "type": "row", "title": title, "collapsed": True, "gridPos": {"x": 0, "y": y, "w": 24, "h": 1}, "panels": kids})
    dashedit.save(uid, b)


add_row("agent-factory", 40, "Health: intake, coordination, meter, merge gate, Slack", [
    ts(41, "Intake errors", "Errors reading issues or labels from the forge (AgentFactoryIntakeErrors).", "sum by (reason) (increase(maku_factory_intake_errors_total[$__rate_interval]))", "{{reason}}"),
    ts(42, "Coordination: recovery age", "How long a coordination family has needed recovery (AgentFactoryCoordinationRecoveryRequired).", "max by (repository) (maku_factory_coordination_recovery_age_seconds)", "{{repository}}", "s"),
    ts(43, "Coordination: integration runs and refusals", "Integration runs by outcome and admission refusals (AgentFactoryCoordinationIntegrationFailed, …AuthorizationLost, …Stalled).", "sum by (outcome) (increase(maku_factory_coordination_integration_runs_total[$__rate_interval]))", "{{outcome}}"),
    ts(44, "Meter: unpriced models and cache-blind runs", "Runs the meter could not price, or whose input excludes cache tokens (AgentModelUnpriced, AgentMeterInputExcludesCache).", "sum(increase(maku_factory_meter_unpriced_model_runs_total[$__rate_interval]))", "unpriced"),
    ts(45, "GitHub and repository ownership", "1 = reachable, and 1 = the repository names this factory (FactoryGitHubUnreachable, AgentFactoryRepositoryNotOwned).", "min(maku_factory_github_up)", "github up"),
    ts(46, "Merge gate", "1 = the merge gate is a required check; rules the factory could not read (FactoryMergeGateNotRequired, FactoryMergeGateRulesUnread, FactoryAgentMerged).", "min by (repository) (maku_factory_merge_gate_required)", "{{repository}} required"),
    ts(47, "Tasks stuck, by phase", "Seconds the oldest task has spent in its phase (AgentFactoryTaskStuck).", "max by (phase) (maku_factory_task_phase_seconds)", "{{phase}}", "s"),
    ts(48, "Slack decisions and card updates", "Decisions taken in Slack and the App's requests by outcome (SlackDecisionsSpike, SlackCardUpdatesFailing, SlackSocketDown).", "sum by (outcome) (increase(maku_rooms_slack_decisions_total[$__rate_interval]))", "{{outcome}}"),
    ts(49, "Webhook subscribers disabled", "1 = the broker stopped sending to a subscriber (RoomWebhookDisabled).", "max by (subscriber) (maku_rooms_webhook_disabled)", "{{subscriber}}"),
    ts(50, "Private code not acknowledged", "1 = a repository holds private code the install has not acknowledged (AgentFactoryPrivateCodeUnacknowledged).", "max by (repository) (maku_factory_private_code_unacknowledged)", "{{repository}}"),
    ts(51, "Person caps, shadow refusals", "Runs a person's cap would have revoked (AgentPersonCapShadowRefusal).", "sum by (reason) (increase(maku_factory_run_revocations_total[$__rate_interval]))", "{{reason}}"),
    ts(52, "Post-merge monitor verdicts", "The monitor's verdicts after an automatic merge (AgentFactoryMergeRegression).", "sum by (verdict) (increase(maku_factory_monitor_verdicts_total[$__rate_interval]))", "{{verdict}}"),
])
add_row("agent-room", 30, "Broker health: log, bridge, sign-in keys, knowledge", [
    ts(31, "Broker up", "1 = the broker is scraped and up (RoomBrokerDown).", 'min(up{namespace="__NAMESPACE__", job="room-broker"})', "up"),
    ts(32, "Append errors and redactions", "Events the log refused, and secrets redacted before storage (RoomLogAppendErrors, RoomRedactionsSpike).", "sum(increase(maku_rooms_append_errors_total[$__rate_interval]))", "append errors"),
    ts(33, "Bridge: harness stalls and stubbed items", "Bridges whose harness stopped answering, and items stored as stubs (RoomBridgeHarnessStalled, RoomBridgeItemsRefused, RoomBridgeItemsUnstorable).", "sum by (reason) (increase(maku_rooms_bridge_items_stubbed_total[$__rate_interval]))", "stubbed {{reason}}"),
    ts(34, "Sign-in keys: age of the last refresh", "Seconds since each issuer's keys were last fetched (RoomAuthnJWKSStale, RoomAuthnHumanIssuerNeverFetched).", "time() - max by (issuer) (maku_rooms_authn_jwks_last_refresh_timestamp_seconds)", "{{issuer}}", "s"),
    ts(35, "Knowledge calls, by outcome", "Calls the broker forwarded to the knowledge base (RoomKnowledgeFailing).", "sum by (outcome) (increase(maku_rooms_knowledge_calls_total[$__rate_interval]))", "{{outcome}}"),
    ts(36, "Chat proofs, by outcome", "Signed chat decisions the broker verified or refused (RoomChatProofRefusalsHigh).", "sum by (outcome) (increase(maku_rooms_chat_proof_total[$__rate_interval]))", "{{outcome}}"),
    ts(37, "Seconds since the last event, all rooms", "The oldest active room's silence (RoomStalled).", "time() - min(maku_rooms_last_event_timestamp_seconds)", "silence", "s"),
])
add_row("agent-fleet", 20, "Run path health", [
    ts(21, "Run controller and egress proxy up", "1 = scraped and up (RunControllerDown, EgressProxyDown).", 'min by (job) (up{namespace="__NAMESPACE__", job=~"run-controller|egress-proxy"})', "{{job}}"),
    ts(22, "Preflight", "1 = the run controller's preflight passed, per check (RunControllerPreflightFailing).", "min by (check) (maku_run_controller_preflight_passed)", "{{check}}"),
    ts(23, "Egress proxy refusals, by reason", "Connections the egress proxy refused (MakuEgressInstallClosedRefusal).", "sum by (reason) (increase(maku_egress_proxy_refusals_total[$__rate_interval]))", "{{reason}}"),
])
add_row("agent-gateway", 20, "Gateway health: sign-in refusals and pricing", [
    ts(21, "Refused sign-ins", "Requests refused for an invalid token, a wrong audience or a foreign subject (AgentGatewayUnauthorizedBurst).", 'sum by (job, reason) (increase(agentgateway_requests_total{job=~"${gateway:regex}", namespace="__GATEWAY_NAMESPACE__", reason=~"JwtAuth|Authorization"}[$__rate_interval]))', "{{job}} {{reason}}"),
    ts(22, "Catalog lookups that priced nothing", "Model calls the price catalog could not price exactly (AgentGatewayCostUnpriced).", 'sum by (job, gen_ai_request_model, status) (increase(agentgateway_cost_catalog_lookups_total{job=~"${gateway:regex}", namespace="__GATEWAY_NAMESPACE__", status!="Exact"}[$__rate_interval]))', "{{job}} {{gen_ai_request_model}} {{status}}"),
    ts(23, "Token contract: token types seen", "The token types the gateway reports; one the meter does not price fires AgentRouterMetricContractBroken.", 'count by (job, gen_ai_token_type) (agentgateway_gen_ai_client_token_usage_sum{job=~"${gateway:regex}", namespace="__GATEWAY_NAMESPACE__"})', "{{job}} {{gen_ai_token_type}}"),
])
EOF
bash tests/promql-only.sh
```

Before running it, confirm every metric and label named above against the rule that reads it (`grep -n "<metric>" files/rules/*.yaml`), and the `job` values of the broker, the run controller and the egress proxy against `templates/monitoring-scrape.yaml:20-33`: use the labels the rule groups by and the jobs the scrape sets. A panel whose query names a label the metric lacks renders one unlabelled line, which is acceptable; a wrong metric name is not.

- [ ] **Step 4: Point every alert at its panel.** Set each `dashboard:` annotation in `files/rules/*.yaml` and in `templates/monitoring-logs-rules.yaml`:

| Alerts | `dashboard` |
|---|---|
| `AgentFactoryIntakeErrors` | `/d/agent-factory?viewPanel=41` |
| `AgentFactoryCoordinationRecoveryRequired` | `/d/agent-factory?viewPanel=42` |
| `AgentFactoryCoordinationIntegrationFailed`, `…AuthorizationLost`, `…Stalled` | `/d/agent-factory?viewPanel=43` |
| `AgentModelUnpriced`, `AgentMeterInputExcludesCache`, `AgentFactoryMeterBlind` | `/d/agent-factory?viewPanel=44` |
| `FactoryGitHubUnreachable`, `AgentFactoryRepositoryNotOwned` | `/d/agent-factory?viewPanel=45` |
| `FactoryMergeGateNotRequired`, `FactoryMergeGateRulesUnread`, `FactoryAgentMerged` | `/d/agent-factory?viewPanel=46` |
| `AgentFactoryTaskStuck` | `/d/agent-factory?viewPanel=47` |
| `SlackDecisionsSpike`, `SlackCardUpdatesFailing`, `SlackSocketDown` | `/d/agent-factory?viewPanel=48` |
| `RoomWebhookDisabled` | `/d/agent-factory?viewPanel=49` |
| `AgentFactoryPrivateCodeUnacknowledged` | `/d/agent-factory?viewPanel=50` |
| `AgentPersonCapShadowRefusal` | `/d/agent-factory?viewPanel=51` |
| `AgentFactoryMergeRegression` | `/d/agent-factory?viewPanel=52` |
| `AgentFactoryAutoMergeReverted` | `/d/agent-factory?viewPanel=3` (Reverted after auto-merge) |
| `AgentFactoryClassPausedLong`, `AgentFactoryBindingRefused`, `AgentFactoryPolicyPausedLong` | `/d/agent-factory?viewPanel=18` (Classes paused) |
| `AgentFactoryDailyBudgetHigh` | `/d/agent-factory?viewPanel=6` (Budget left today) |
| `AgentFactoryKillSwitchEngaged` | `/d/agent-factory?viewPanel=10` (Kill switch) |
| `FactoryRoutinePaused` | `/d/upkeep-routines?viewPanel=6` (Paused routines) |
| `FactoryUpkeepBudgetExhausted` | `/d/upkeep-routines?viewPanel=5` (Upkeep daily USD vs cap) |
| `RoomBrokerDown` | `/d/agent-room?viewPanel=31` |
| `RoomLogAppendErrors`, `RoomRedactionsSpike` | `/d/agent-room?viewPanel=32` |
| `RoomBridgeHarnessStalled`, `RoomBridgeItemsRefused`, `RoomBridgeItemsUnstorable` | `/d/agent-room?viewPanel=33` |
| `RoomAuthnJWKSStale`, `RoomAuthnHumanIssuerNeverFetched` | `/d/agent-room?viewPanel=34` |
| `RoomKnowledgeFailing` | `/d/agent-room?viewPanel=35` |
| `RoomChatProofRefusalsHigh` | `/d/agent-room?viewPanel=36` |
| `RoomStalled` | `/d/agent-room?viewPanel=37` |
| `RoomRejectedActionsSpike` | `/d/agent-room?viewPanel=16` (Rejected actions, by reason) |
| `RoomVerdictsNotReachingGitHub` | `/d/agent-room?viewPanel=15` (Verdicts posted, by result) |
| `RoomApprovalPendingTooLong` | `/d/agent-room?viewPanel=12` (Oldest pending approval) |
| `RunControllerDown`, `EgressProxyDown` | `/d/agent-fleet?viewPanel=21` |
| `RunControllerPreflightFailing` | `/d/agent-fleet?viewPanel=22` |
| `MakuEgressInstallClosedRefusal` | `/d/agent-fleet?viewPanel=23` |
| `AgentSandboxPodPending` | `/d/agent-fleet?viewPanel=7` (Sandbox pods by phase) |
| `AgentModelRefusalsHigh` | `/d/agent-fleet?viewPanel=11` (Model provider refusals) |
| `AgentTraceCollectorDropping` | `/d/agent-fleet?viewPanel=4` (Trace pipeline) |
| `AgentGateway5xxRatioHigh` | `/d/agent-gateway?viewPanel=2` (5xx ratio by route) |
| `AgentGatewayModelErrorRatioHigh` | `/d/agent-gateway?viewPanel=4` (Model call error ratio) |
| `AgentGatewayUnauthorizedBurst` | `/d/agent-gateway?viewPanel=21` |
| `AgentGatewayCostUnpriced` | `/d/agent-gateway?viewPanel=22` |
| `AgentRouterMetricContractBroken` | `/d/agent-gateway?viewPanel=23` |
| `AgentGatewayMCPErrorRatioHigh` | `/d/agent-gateway?viewPanel=8` (MCP calls by method and server) |
| `AgentRunTokenSpendHigh`, `AgentFleetTokenSpendHigh` | `/d/agent-gateway?viewPanel=7` (Tokens per agent) |
| `AgentCacheReadZero`, `AgentCacheReadShareLow`, `AgentCacheMarkerMissing` | `/d/agent-gateway?viewPanel=12` (Prompt cache) |
| `AgentRateLimitDown`, `AgentBudgetShadowOverrun`, `AgentBudgetRefused` | `/d/agent-gateway?viewPanel=10` (Budgets: over the limit) |
| `AgentCostCrossCheckMismatch` | `/d/agent-run?viewPanel=20&var-run={{ $labels.run }}` (Cost: ledger vs gateway) |

`AgentCacheMarkerMissing` lives in the `VMRule`, which `rules_path` does not hold: the test covers the other alerts, and `render.sh`'s `VMRule` case (Task 11) is extended with `and .spec.groups[0].rules[0].annotations.dashboard == "/d/agent-gateway?viewPanel=12"`.

`tests/monitoring/annotations.test.yaml` compares annotations exactly: update the `dashboard` value of the alert it pins.

- [ ] **Step 5: Run to pass.**

```bash
bash charts/agent-factory/tests/monitoring/dashboards.sh && bash charts/agent-factory/tests/monitoring.sh && bash charts/agent-factory/tests/render.sh
```

Expected: all pass; `dashboards.sh` prints the informational list of panels no alert links to.

- [ ] **Step 6: Commit.** `git add charts/agent-factory && git commit -m "feat(chart): every alert links to a panel that exists"`

---

## Task 14: tracing on the model gateway

**Files:**
- Modify: `charts/maku-gateway/values.yaml` (after `metrics:`, `:151-153`), `charts/maku-gateway/values.schema.json`
- Modify: `charts/maku-gateway/templates/policies-identity.yaml:113-127`, `charts/maku-gateway/templates/networkpolicy.yaml` (both modes' egress)
- Modify: `charts/maku-gateway/tests/render.sh` (append)

**Interfaces:**
- Consumes: agentgateway's `AgentgatewayPolicy.spec.frontend.tracing` (`config/agentgateway/agentgateway.dev_agentgatewaypolicies.yaml`).
- Produces: values `tracing.backendRef.{name,namespace,port}`, `tracing.serviceName`, `tracing.collector.podLabels`.

- [ ] **Step 1: Write the failing test.** Append to `charts/maku-gateway/tests/render.sh`, before its final `fail` check:

```bash
# Tracing: off by default; on, the frontend policy exports every request's span (100%) over OTLP
# gRPC to the named collector, and the proxy's policy opens that port.
out="$(render -f tests/values-minimal.yaml)"
ynone "$(pol frontend) | .spec.frontend | select(has(\"tracing\"))" 'tracing unset: the frontend policy has no tracing block'
trc=(--set tracing.backendRef.name=trace-collector --set tracing.backendRef.namespace=observability --set tracing.backendRef.port=4317
     --set-json 'tracing.collector.podLabels={"app.kubernetes.io/name":"trace-collector"}')
out="$(render -f tests/values-minimal.yaml "${trc[@]}")"
yeq "$(pol frontend) | .spec.frontend.tracing | (.backendRef.name + \"/\" + .backendRef.namespace + \":\" + (.backendRef.port | tostring) + \" \" + .protocol + \" \" + .randomSampling)" 'trace-collector/observability:4317 GRPC true' 'tracing: the collector, gRPC, every request sampled'
yeq "$(pol frontend) | .spec.frontend.tracing.resources[] | select(.name == \"service.name\") | .expression" '"model-gateway"' 'tracing: service.name is the gateway'"'"'s name'
yeq "$(pol frontend) | [.spec.frontend.tracing.attributes.remove[]] | join(\",\")" 'http.path,mcp.error.message' 'tracing: no request path, no MCP error text in a span'
yeq "$(pol frontend) | .spec.frontend.tracing.attributes.add[] | select(.name == \"agent.principal\") | .expression" 'jwt.sub' 'tracing: the verified subject as agent.principal'
ykind NetworkPolicy '[.spec.egress[] | select(.ports[0].port == 4317) | .to[0].podSelector.matchLabels."app.kubernetes.io/name"] | (length == 1 and .[0] == "trace-collector")' 'tracing: the proxy may reach the collector on 4317, and only its pods'
rejects 'tracing.collector.podLabels' -f tests/values-minimal.yaml --set tracing.backendRef.name=trace-collector --set tracing.backendRef.namespace=observability
```

Read `render.sh:14-30` first for the exact signatures of `render`, `rejects`, `ynone`, `yeq` and `ykind` in this file, and match them (`rejects` takes the expected message first in the maku chart's `bad`; check it is the same here).

- [ ] **Step 2: Run it and see it fail.** `bash charts/maku-gateway/tests/render.sh` — Expected: a schema error, `Additional property tracing is not allowed`.

- [ ] **Step 3: Implement.** In `charts/maku-gateway/values.yaml`, after the `metrics:` block:

```yaml
# Traces. Empty backendRef.name: off. Set, the proxy exports a span for every request (no sampling)
# over OTLP gRPC, a child of the caller's traceparent, so a run's model calls join the run's trace.
# Spans drop the request path and the MCP error text, which a caller controls.
#   backendRef   the collector's Service: name, namespace, port. In another namespace it needs a
#                Gateway API ReferenceGrant there, from AgentgatewayPolicy in this namespace.
#   serviceName  the span's service.name. Empty: the gateway's name.
#   collector    the collector's pod labels, for the proxy's network policy.
tracing:
  backendRef: {name: "", namespace: "", port: 4317}
  serviceName: ""
  collector: {podLabels: {}}
```

Add the matching `tracing` object to `values.schema.json` (`additionalProperties: false`; `backendRef.port` an integer 1–65535; names matching `^([a-z0-9]([-a-z0-9]*[a-z0-9])?)?$`).

In `templates/policies-identity.yaml`, inside the frontend policy, after `http: {maxBufferSize: 8Mi}` (`:114-115`) and before `accessLog:`:

```yaml
    {{- $t := $v.tracing | default dict }}
    {{- $tb := $t.backendRef | default dict }}
    {{- if $tb.name }}
    {{- if not (dig "collector" "podLabels" dict $t) }}
    {{- fail "tracing.collector.podLabels: name the collector's pods so the proxy's network policy reaches only them" }}
    {{- end }}
    tracing:
      backendRef:
        name: {{ $tb.name }}
        namespace: {{ $tb.namespace | default $.Release.Namespace }}
        port: {{ $tb.port | default 4317 }}
      protocol: GRPC
      # Every request: a call without a traceparent still gets a trace. Sampling is a later, measured choice.
      randomSampling: "true"
      resources:
        - name: service.name
          expression: {{ printf "%q" ($t.serviceName | default $v.name) | squote }}
      attributes:
        remove:
          - http.path
          - mcp.error.message
        add:
          - name: agent.principal
            expression: jwt.sub
    {{- end }}
```

In `templates/networkpolicy.yaml`, in the kubernetes-mode `egress:` list (after the controller rule, `:72-77`), add:

```yaml
    {{- $tb := dig "tracing" "backendRef" dict $v }}
    {{- if $tb.name }}
    # the trace collector (tracing.backendRef), and only its pods
    - to:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: {{ $tb.namespace | default $.Release.Namespace }}
          podSelector:
            matchLabels: {{- toYaml $v.tracing.collector.podLabels | nindent 14 }}
      ports: [{port: {{ $tb.port | default 4317 }}, protocol: TCP}]
    {{- end }}
```

and the same destination in the cilium-mode policy further down the file (`:110-170`), as a `toEndpoints` rule with `io.kubernetes.pod.namespace` and the pod labels, `toPorts` the port: read that block and follow the shape of its controller rule.

- [ ] **Step 4: Run to pass.**

```bash
helm lint --strict charts/maku-gateway && bash charts/maku-gateway/tests/render.sh && bash charts/agent-factory/tests/render.sh
```

Expected: all pass; the gateway chart's goldens (`charts/maku-gateway/tests/golden`) are unchanged, since tracing is off by default.

- [ ] **Step 5: Commit.** `git add charts/maku-gateway && git commit -m "feat(gateway): trace every request of the model gateway to an OTLP collector"`

---

## Task 15: docs

**Files:**
- Modify: `website/content/docs/install/observability.md:128-192` (Dashboards), `:88-127` (Alerts), `:193-320` (Traces)
- Modify: `website/content/docs/operations/failures.md` (the alerts' sections), `website/content/docs/install/gateway.md` (tracing)

**Interfaces:**
- Consumes: every value and alert name above.
- Produces: the anchors the alerts' `runbook_url` name.

- [ ] **Step 1: Update the Dashboards section.** Replace the paragraph "**The datasource** is …" and what follows it up to "## Traces" with text that says, in this order: the metrics datasource is `${datasource}`, PromQL only; the dashboards read two recording rules, so `monitoring.prometheusRule.enabled` must be on; the optional datasources and what each adds, as this table:

```markdown
| Value | Adds |
|---|---|
| `monitoring.dashboards.logs.type: victorialogs` | Run page: steps, model calls, MCP calls, errors, the raw step log. Gateway page: the access log's 4xx and 5xx. |
| `monitoring.dashboards.traces.uid` | Run page: the run's traces, and a trace link on each step. |
| `monitoring.traces.collectorJob` | Fleet page: the trace pipeline. Alert `AgentTraceCollectorDropping`. |
| `monitoring.rateLimit.domain`, `.podPrefix` | Gateway page: the budget panels. Alerts `AgentRateLimitDown`, `AgentBudgetShadowOverrun`, `AgentBudgetRefused`. |
```

then the gateway values (`monitoring.gateway.name`, `.namespace`: the scrape must label the gateway's series `job=<name>`), `monitoring.alsoCover` for a broker or a gateway installed by another release, and the log fields the logs panels read (`kubernetes.pod_namespace`, `kubernetes.pod_labels.*`, `kubernetes.container_name`, the gateway's JSON access log under `log.*`). In the uid table (`:143-152`), change `agent-gateway`'s "Rendered with" to "`maku-gateway.enabled`, or `gateway` in `monitoring.alsoCover`", and extend the `agent-run` and `agent-gateway` rows with what they gained.

- [ ] **Step 2: Update the alerts.** In `operations/failures.md`, add a row for each of the eleven alerts this plan adds, in the table of its section, with what fires it and what to do (the alert's own `description`, in the page's voice). In `install/observability.md`'s Alerts section, add the groups `maku-recording`, `maku-budgets`, `maku-traces` and the `VMRule` `maku-logs`, each with the value that renders it.

- [ ] **Step 3: Document gateway tracing.** In `install/gateway.md`, add a section "Traces" with the `tracing` values of Task 14, the `ReferenceGrant` a collector in another namespace needs, and what a span holds (ids, method, model, status; never the request path or an error's text).

- [ ] **Step 4: Run the docs gate.** `task docs` — Expected: exit 0.

- [ ] **Step 5: Commit.** `git add website && git commit -m "docs: one set of dashboards and alerts, their optional datasources and gateway traces"`

---

## Task 16: the screenshot proof on the local k3d factory

**Files:**
- Create: `hack/dashboards-shots/grafana.yaml`, `hack/dashboards-shots/up.sh`, `hack/dashboards-shots/shots.mjs`
- Modify: `taskfile.yaml` (after `chart:tracing:k3d`), `website/content/docs/install/observability.md` (the images)

**Interfaces:**
- Consumes: `charts/agent-factory/tests/metrics-stub.yaml` (the test-only VictoriaMetrics, namespace `metrics`, Service `vmsingle:8428`), the `maku-dashboard-<uid>` ConfigMaps, `PLAYWRIGHT_MODULES` as `web/scripts/screencast.mjs:23-25` reads it.
- Produces: `task dashboards:shots`, writing `website/static/images/dashboards/<uid>.png`.

No Grafana exists in any local leg today, and the stub scrapes the gateway only. This task adds both, for the proof alone: nothing here is a product object.

- [ ] **Step 1: Write the Grafana manifest.** Create `hack/dashboards-shots/grafana.yaml`: namespace `grafana-shots`; a ConfigMap `grafana-datasources` with one Prometheus datasource, uid `metrics`, URL `http://vmsingle.metrics.svc.cluster.local:8428`, default; a ConfigMap `grafana-providers` with one file provider reading `/var/lib/grafana/dashboards`; a Deployment `grafana` (image `docker.io/grafana/grafana` pinned by digest, the newest stable release at least two weeks old; anonymous access as Admin through `GF_AUTH_ANONYMOUS_ENABLED=true`, `GF_AUTH_ANONYMOUS_ORG_ROLE=Admin`; non-root, read-only root filesystem with `emptyDir` for `/var/lib/grafana`, requests and limits, both probes on `/api/health`) mounting the two ConfigMaps and a projected volume of the eight dashboard ConfigMaps at `/var/lib/grafana/dashboards`; a Service `grafana:3000`.

The dashboard ConfigMaps live in the release namespace; `up.sh` copies them (Step 2).

- [ ] **Step 2: Write the bootstrap.** Create `hack/dashboards-shots/up.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Grafana on the local factory (task demo), for the dashboards' screenshot proof. Needs the demo
# cluster (.demo/kubeconfig) with monitoring.dashboards.enabled and monitoring.prometheusRule.enabled,
# after at least one real run. Installs a test-only VictoriaMetrics that scrapes the factory, the
# broker, the run controller, the gateway and kube-state-metrics, evaluates the chart's recording
# rules with vmalert, and serves the chart's dashboards from a throwaway Grafana on 127.0.0.1:3000.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
export KUBECONFIG="${KUBECONFIG:-$PWD/.demo/kubeconfig}"
NS=maku
kubectl get ns "$NS" >/dev/null || { echo "FAIL: no demo cluster: run task demo first" >&2; exit 1; }
[[ $(kubectl -n "$NS" get configmap -l grafana_dashboard=1 -o name | wc -l) -ge 7 ]] ||
  { echo "FAIL: the demo has no dashboards: upgrade it with --set monitoring.dashboards.enabled=true --set monitoring.prometheusRule.enabled=true" >&2; exit 1; }
kubectl apply -f charts/agent-factory/tests/metrics-stub.yaml >/dev/null
kubectl apply -f hack/dashboards-shots/grafana.yaml >/dev/null
for cm in $(kubectl -n "$NS" get configmap -l grafana_dashboard=1 -o name); do
  kubectl -n "$NS" get "$cm" -o json | jq 'del(.metadata.namespace, .metadata.resourceVersion, .metadata.uid, .metadata.creationTimestamp, .metadata.ownerReferences, .metadata.managedFields, .metadata.annotations)' |
    kubectl -n grafana-shots apply -f - >/dev/null
done
kubectl -n grafana-shots rollout restart deploy/grafana >/dev/null
kubectl -n grafana-shots rollout status deploy/grafana --timeout=180s
echo "Grafana: kubectl -n grafana-shots port-forward svc/grafana 3000:3000"
```

The stub today scrapes the model gateway only (`metrics-stub.yaml:30-50`). Extend its scrape ConfigMap in this task with jobs for the broker (`job: room-broker`), the factory (`job: agent-factory`), the run controller (`job: run-controller`) and kube-state-metrics with the `agentrun_*` custom-resource-state config of `website/content/docs/install/observability.md` (the "Repository conditions" section shows the config's shape), and add a `vmalert` container evaluating the `PrometheusRule` `maku`'s recording group against it. Use the job names `templates/monitoring-scrape.yaml` sets, and widen the stub's discovery Role to the pods it now scrapes.

- [ ] **Step 3: Write the screenshot script.** Create `hack/dashboards-shots/shots.mjs`:

```js
// SPDX-License-Identifier: Apache-2.0

// shots.mjs OUT_DIR [RUN] [ROOM] [PRINCIPAL]: one full-page PNG per product dashboard, from the
// Grafana that hack/dashboards-shots/up.sh installs (http://127.0.0.1:3000, anonymous). RUN, ROOM
// and PRINCIPAL fill the run, room and identity pages' variables; without them those pages show
// their first value. Needs a Playwright install (not a dependency of this repository's Go code):
//
//   PLAYWRIGHT_MODULES=website/motion/node_modules node hack/dashboards-shots/shots.mjs website/static/images/dashboards <run> <room> <principal>
//
// Exits 1 naming every panel that shows "No data" without a description that explains an empty state.

import { mkdirSync } from "node:fs";
import { join, resolve } from "node:path";
import { createRequire } from "node:module";

const modules = process.env.PLAYWRIGHT_MODULES;
if (!modules) throw new Error("set PLAYWRIGHT_MODULES to a node_modules holding playwright");
const { chromium } = createRequire(join(resolve(modules), "noop.js"))("playwright");

const [out, run = "", room = "", principal = ""] = process.argv.slice(2);
if (!out) throw new Error("usage: shots.mjs OUT_DIR [RUN] [ROOM] [PRINCIPAL]");
mkdirSync(out, { recursive: true });
const base = process.env.GRAFANA_URL ?? "http://127.0.0.1:3000";
const pages = [
  ["agents-overview", ""], ["agent-factory", ""], ["agent-fleet", ""], ["agent-gateway", ""], ["upkeep-routines", ""],
  ["agent-room", room && `&var-room=${room}`], ["agent-run", run && `&var-run=${run}`],
  ["agent-identity", principal && `&var-principal=${encodeURIComponent(principal)}`],
];
// An empty panel is fine when its description says what empty means.
const explained = /empty is good|reads 0|no value|not applicable|no line/i;

const browser = await chromium.launch({ executablePath: process.env.CHROME_PATH || undefined });
const page = await browser.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: 1 });
const empty = [];
for (const [uid, vars] of pages) {
  await page.goto(`${base}/d/${uid}?kiosk&from=now-6h&to=now${vars}`, { waitUntil: "networkidle" });
  // open every collapsed row, then let its panels load
  for (const row of await page.locator('[data-testid^="dashboard-row-title"]').all()) await row.click().catch(() => {});
  await page.waitForLoadState("networkidle");
  await page.waitForTimeout(1500);
  for (const panel of await page.locator('[data-viz-panel-key]').all()) {
    const text = await panel.innerText();
    if (!/No data/.test(text)) continue;
    const title = text.split("\n")[0];
    const desc = (await panel.locator('[data-testid="panel-header-description"], [aria-label*="description" i]').first().getAttribute("aria-label").catch(() => "")) ?? "";
    if (!explained.test(desc)) empty.push(`${uid}: ${title}`);
  }
  await page.screenshot({ path: join(out, `${uid}.png`), fullPage: true });
  console.log(`${uid}.png`);
}
await browser.close();
if (empty.length) {
  console.error("Panels showing No data with no explained empty state:\n  " + empty.join("\n  "));
  process.exit(1);
}
```

The three selectors (`dashboard-row-title`, `data-viz-panel-key`, the description's label) are Grafana's own test ids and differ between major versions: open one dashboard in the pinned Grafana, inspect a row title and a panel, and correct the selectors to what that version renders before trusting the "No data" check.

- [ ] **Step 4: Add the task.** In `taskfile.yaml`, after `chart:tracing:k3d`:

```yaml
  dashboards:shots:
    desc: "One screenshot per product dashboard from the local factory (task demo, after a real run): a throwaway Grafana and VictoriaMetrics, then Playwright (PLAYWRIGHT_MODULES; not part of check)"
    cmds:
      - bash hack/dashboards-shots/up.sh
      - node hack/dashboards-shots/shots.mjs website/static/images/dashboards {{.CLI_ARGS}}
```

- [ ] **Step 5: Take the screenshots.**

```bash
task demo                       # the factory on k3d; label an issue factory/ready and let one run finish
helm --kubeconfig .demo/kubeconfig upgrade af charts/agent-factory -n maku --reuse-values --set monitoring.dashboards.enabled=true --set monitoring.prometheusRule.enabled=true --set monitoring.serviceMonitor.enabled=false
bash hack/dashboards-shots/up.sh
kubectl --kubeconfig .demo/kubeconfig -n grafana-shots port-forward svc/grafana 3000:3000 &
(cd website/motion && npm ci)
PLAYWRIGHT_MODULES=website/motion/node_modules node hack/dashboards-shots/shots.mjs website/static/images/dashboards <run id> <room id> <principal>
```

Expected: eight `<uid>.png` lines and exit 0. A named empty panel is either a scrape the stub lacks (fix Step 2) or a panel whose description must say what empty means (fix the description through `dashedit`, then re-render). The `PrometheusRule` needs the prometheus-operator CRD on the cluster; if the demo cluster lacks it, apply the CRD first (`kubectl apply --server-side -f` the `monitoring.coreos.com_prometheusrules.yaml` of the prometheus-operator release the docs name) or render the rules to a file for the stub's `vmalert` with `helm template`.

Logs and traces panels are not in these screenshots: the demo has neither datasource. They are viewed in the next live session and recorded in ai-native-ref's observability runbook, as the spec says.

- [ ] **Step 6: Use the images.** In `website/content/docs/install/observability.md`, under the uid table, add one image per dashboard (`![The agents overview](/images/dashboards/agents-overview.png)` and so on). Put the eight files in the pull request's description too.

- [ ] **Step 7: Commit.**

```bash
shellcheck -x hack/dashboards-shots/up.sh
git add hack/dashboards-shots taskfile.yaml website charts/agent-factory/tests/metrics-stub.yaml
git commit -m "test(chart): a screenshot of every dashboard from the local factory"
```

---

## Task 17: the gate

- [ ] **Step 1: Run the whole gate.**

```bash
task check
```

Expected: exit 0. `chart:check` runs `monitoring.sh`, `promql-only.sh` and `monitoring/dashboards.sh`.

- [ ] **Step 2: Check the spec's list against the result.**

```bash
grep -c PENDING charts/agent-factory/tests/monitoring/dashboards.py
grep -rn "gen_ai_client_token_usage_sum{namespace\|cached_input\|Envoy\|agent-router traces" charts/agent-factory/files || true
yq ea '[.rules[] | select(.alert) | .alert] | length' charts/agent-factory/files/rules/*.yaml | paste -sd+ | bc
```

Expected: `0`; no output; the alert count is the previous one (54) plus ten (four in Task 10, three in Task 11, three in Task 12), with `AgentCacheMarkerMissing` the eleventh, in the `VMRule`.

- [ ] **Step 3: Open the pull request.** Title `feat(chart): one set of dashboards and alerts, merged and corrected`. Body: what changed per page, the gate's exit code, the eight screenshots, the informational list of panels no alert links to, and the two open points of "Not confirmed" below.

---

## Not confirmed while planning

| Item | Why | Where it is settled |
|---|---|---|
| agentgateway 1.8's `outcome` label values on `agentgateway_mcp_requests_total` | The vendored proxy is v1.6.0, which has no such label | Task 12, Step 5 |
| The log field names (`kubernetes.pod_labels.*`, `log.x_ar_agent`, `log.mcp.method.name`) | They are ai-native-ref's log shipper's; no logs datasource exists locally | The next live session (the spec's O6); documented in Task 15 |
| That a Grafana URL data link interpolates `${traces_datasource}` into an Explore link | Not rendered locally | Task 16's Grafana: click a step's trace link once a traces datasource exists; else the next live session |
| Grafana's test ids used by `shots.mjs` | They depend on the pinned Grafana version | Task 16, Step 3 |
| The exact metric labels of the new health panels in Task 13 | Read from the rules' expressions, not from each instrument | Task 13, Step 3's `grep`, and the screenshots |
| `AgentCacheReadZero` under agentgateway's `gen_ai_system` label | Translated from ai-native-ref's relabelled `gen_ai_provider_name`, per its scrape comment | A live Anthropic run, next live session |

## Local execution evidence (2026-12-03)

| Fact | Measured result |
|---|---|
| Base | `origin/main` at `9b4a2e55`; implementation in an isolated worktree |
| Repeated query rewrite | Exactly 14 dashboard queries moved to `maku:run_charge_usd` or `maku:run_phase`; the pre-existing room, identity, run, fleet, phase and first-call behavior tests still pass |
| Dashboard conventions | All eight pages left `PENDING`; 203 panel queries parse and the promtool behavior suite passes. `$__range` remains allowed for intentional whole-range totals; fixed one-hour and one-day windows use `$__rate_interval` with the former window as the panel minimum |
| Alert inventory | 65 alert names were mapped: 64 in `PrometheusRule` and `AgentCacheMarkerMissing` in `VMRule/maku-logs`. Every rendered Prometheus alert links to an existing panel; 123 unlinked panels are reported informationally |
| Gateway route contract | The alert selector was checked against the HTTPRoutes rendered by `maku-gateway`, including model and list routes |
| Gateway tracing schema | The vendored agentgateway CRD confirms `frontend.tracing.backendRef`, GRPC, `randomSampling`, resources and attribute add/remove. Helm lint and both Kubernetes and Cilium network-policy render tests pass |
| Optional rendering | Bare dashboards contain no logs/traces variables or panels; configured renders contain them. Budget and trace groups render only with their platform values |
| Documentation | `task docs` exits 0 |
| Screenshot proof | Skipped: Task 16 requires a k3d demo cluster and a real run, and this execution forbids cluster access. No screenshot tooling or images were added |
| Still live-only | agentgateway 1.8 MCP `outcome` values, platform log fields, Grafana trace-link interpolation and logs/traces panel contents remain unverified; no cluster was touched |
