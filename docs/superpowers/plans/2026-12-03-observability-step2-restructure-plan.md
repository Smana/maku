# Observability Step 2 (Restructure into Three Levels) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Turn the corrected dashboards into three linked levels (Overview; Factory, Gateway and MCP, Spend; Room, Run), with a golden-signals row, a real MCP section built on the gateway's and the broker's MCP metrics, links down and across, and the fleet page folded away.

**Architecture:** No new mechanism: the same JSON files, placeholders, `makuRequires` tags and `dashedit.py` helper as step 1. A new structural test in `tests/monitoring/dashboards.py` declares the level of every page and what each level must hold and link to; each task makes one part of it pass. The fleet page's panels move to the Factory and Gateway pages, its uid leaves the chart, and the documentation says where each of its panels went.

**Tech Stack:** Helm, Grafana dashboard JSON (schemaVersion 39), PromQL under `promtool`, Python 3 with PyYAML, Playwright for the screenshots (step 1's `task dashboards:shots`).

**Spec:** [`docs/superpowers/specs/2026-12-03-observability-convergence-design.md`](../specs/2026-12-03-observability-convergence-design.md), section "Step 2: restructure".

## Depends on

| Dependency | Why | How to verify before starting |
|---|---|---|
| Step 1 of this design, merged ([plan](2026-12-03-observability-step1-merge-and-correct-plan.md)) | This plan edits its files and uses its helper, placeholders and tests | `test -f charts/agent-factory/tests/monitoring/dashedit.py && grep -c PENDING charts/agent-factory/tests/monitoring/dashboards.py` prints `0`; `bash charts/agent-factory/tests/monitoring/dashboards.sh` passes |
| Slice 1 of the direct MCP connection, merged (`docs/superpowers/plans/2026-12-03-direct-mcp-slice1-instrumentation-plan.md`, design `docs/superpowers/specs/2026-12-03-direct-mcp-connection-design.md`, section "Observability") | It creates `maku_mcp_calls_total`, `maku_mcp_call_duration_seconds`, `maku_mcp_waits_total`, `maku_mcp_questions_total` and the broker's `mcp <method> <tool>` spans | `grep -n '"mcp_calls_total"\|"mcp_call_duration_seconds"\|"mcp_waits_total"\|"mcp_questions_total"' internal/metrics/*.go` shows the four instruments, and `go test ./internal/metrics -run MCP -race -count=1` passes. On a running broker: `curl -s localhost:9090/metrics \| grep '^maku_mcp_calls_total'` after one tool call |
| Slice 4 of the direct MCP connection, for data only | Slice 1 declares the waits and questions counters; slice 4 is what increments them. Their panels are added here and read 0 until then | Not blocking. The panels' descriptions say so |
| agentgateway 1.8 or later vendored (`hack/agentgateway-vendor.sh`, `VERSION`), for data only | The MCP `outcome` label, time to first token and the active-request gauges come with 1.8; on 1.6 those panels are empty | `grep '^VERSION=' hack/agentgateway-vendor.sh`. Not blocking: each such panel's description names the version it needs |

Do not start Task 4 (the MCP section) before the second row is verified: its queries would parse and show nothing, and its screenshot proof would be empty.

## Global Constraints

- Uids of kept pages do not change: `agents-overview`, `agent-factory`, `agent-gateway`, `agent-identity`, `agent-room`, `agent-run`, `upkeep-routines`. `agent-fleet` is removed.
- Everything step 1 holds still holds: PromQL only, upstream metric names, placeholders only, a unit on every timeseries and bar gauge, `$__rate_interval`, every alert links to a panel that exists, canonical JSON through `dashedit`.
- The Spend page (`agent-identity`) stays one principal at a time, never ranked, Prometheus only (`dashboards.py`, the identity checks). Nothing that ranks principals moves onto it.
- A run's or a payer's counter is born holding its first event: read it through `max_over_time()` or the `unless … offset` guard.
- `maku_mcp_*` label values, from the direct MCP design: `server` is `human` or `run`; `outcome` on calls is `ok`, `tool_error`, `refused`, `protocol_error`; on waits `settled`, `needs_you`, `timeout` with `mode` `task` or `bounded`; on questions `answered`, `abandoned` with `mode` `form` or `text`; `client` and `generation` are closed lists.
- Docs pass `task docs`. Never run a command with `HOME=...` or `env -i`. Commits conventional, in English, with no trailers.

---

## Verified before planning (read in the code)

| Question | Answer |
|---|---|
| What the fleet page holds after step 1 | Runs (table, id 1); Runs by phase (2); Tokens per run (3); Trace pipeline (4, optional); Model provider refusals (11); Tier vs tokens and steps per run (5); Tokens by tier (6); Sandbox pods by phase (7); Spend by model and principal (9); Runs by effort (10); row "Run path health" (20) with panels 21–23. |
| What links to the fleet page | `templates/monitoring-dashboards.yaml` (`$uids`), `values.yaml` and `values.schema.json` comments, `tests/monitoring/dashboards.py` (`WANT`, the behaviour rows on "Runs by phase" and "Spend by model and principal", the payer-link check), `tests/render.sh` (`uids`, `dashcheck`), `tests/identity.sh`, `tests/golden/production-cnref-like.yaml`, `files/rules/run-path.yaml` and `factory.yaml` (`dashboard` annotations), the "Agents" link's tooltip on every page, `agents-overview.json` and `agent-room.json` (links), `website/content/docs/install/observability.md`. |
| How row links are written today | A field override on the column with a `links` property: `/d/agent-run/agent-run?var-run=${__value.text}&${__url_time_range}` (`agent-fleet.json`, panel 1's overrides for `run_id`, `payer`, `room`, `pull_request`). |
| Where `maku_rooms_human_mcp_calls_total` is read | One panel, `agent-room` "Human MCP calls, by tool" (id 17), and the metrics reference page. |
| The MCP panel today | One: `agent-gateway` "MCP calls by method and server" (id 8), `sum by (job, server, method) (rate(agentgateway_mcp_requests_total{…}))`. |

## Decisions made while planning

1. **Where the fleet's panels go.**

| Fleet panel | Goes to | Why |
|---|---|---|
| Runs (table) | Factory, row "Runs" | The index of runs; every row links down to its run |
| Tier vs tokens and steps per run, Tokens by tier, Runs by effort | Factory, row "Runs" | Per-run cost shape, a factory question |
| Spend by model and principal | Factory, row "Runs" | It ranks principals, so it cannot go on the Spend page |
| Sandbox pods by phase, row "Run path health" | Factory, row "Run path health" | Are runs able to start? |
| Model provider refusals, Trace pipeline | Gateway and MCP, row "Health" | Model and trace plumbing |
| Runs by phase | removed | The overview already has it |
| Tokens per run | removed | The gateway page's "Tokens per agent" is the same figure |

   The Run page receives no fleet panel: it becomes the page every run id in every table opens.
2. **Titles change, uids do not.** `agent-gateway` becomes "Gateway and MCP"; `agent-identity` becomes "Spend". Links by uid keep working.
3. **Names of agentgateway 1.8's additions are assumed, and confirmed in one step.** Task 3 starts by reading them from a 1.8 proxy and holds them in one table; a wrong guess is one replacement.
4. **Exemplars are requested, not required.** Latency targets set `"exemplar": true`; a backend without exemplar storage ignores it.

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `charts/agent-factory/tests/monitoring/dashboards.py` | Modify | `LEVELS`, the structure checks, behaviour rows moved off the fleet page |
| `charts/agent-factory/files/dashboards/agents-overview.json` | Modify | golden signals, links down |
| `charts/agent-factory/files/dashboards/agent-gateway.json` | Modify | title, golden signals, the MCP section, the health row |
| `charts/agent-factory/files/dashboards/agent-factory.json` | Modify | the runs and run-path rows from the fleet page |
| `charts/agent-factory/files/dashboards/agent-identity.json`, `agent-room.json`, `agent-run.json` | Modify | titles, links up and across, exemplars, the MCP panel's metric |
| `charts/agent-factory/files/dashboards/agent-fleet.json` | Delete | — |
| `charts/agent-factory/templates/monitoring-dashboards.yaml`, `values.yaml`, `values.schema.json` | Modify | the uid list and its comments |
| `charts/agent-factory/files/rules/*.yaml` | Modify | `dashboard` annotations that named the fleet page |
| `charts/agent-factory/tests/render.sh`, `tests/identity.sh`, `tests/golden/*` | Modify | the uid lists |
| `website/content/docs/install/observability.md`, `website/content/docs/reference/metrics.md` | Modify | the levels, the redirect table, the metric move |

---

## Task 1: the structure test

**Files:**
- Modify: `charts/agent-factory/tests/monitoring/dashboards.py` (append before the final `if errors:`)

**Interfaces:**
- Consumes: `boards`, `flat`, `prom`, `errors` (the file's own).
- Produces: `LEVELS` (uid → level), `PENDING_STRUCTURE` (a set of check names not yet met; each later task removes one), `GOLDEN` (the six golden-signal titles).

- [ ] **Step 1: Write the failing test.** Append:

```python
# Step 2: three linked levels. Each later task removes its name from PENDING_STRUCTURE; the last
# deletes the set.
PENDING_STRUCTURE = {"golden", "mcp", "fleet", "links", "exemplars"}
LEVELS = {"agents-overview": 1, "agent-factory": 2, "agent-gateway": 2, "agent-identity": 2, "upkeep-routines": 2,
          "agent-room": 3, "agent-run": 3}
TITLES = {"agents-overview": "Agents overview", "agent-factory": "Agent factory", "agent-gateway": "Gateway and MCP",
          "agent-identity": "Spend", "agent-room": "Agent room", "agent-run": "Agent run"}
GOLDEN = ["Requests", "Error ratio", "Latency p95", "Time to first token p95", "Cost per hour", "Proxy saturation"]


def titles(uid):
    return [p.get("title") for p in flat(boards[uid]["panels"])]


def targets(uid):
    for p in flat(boards[uid]["panels"]):
        for t in p.get("targets", []):
            yield p, t


if "fleet" not in PENDING_STRUCTURE:
    if set(boards) != set(LEVELS) | {"upkeep-routines"}:
        errors.append(f"dashboards {sorted(boards)}: the fleet page is folded into the factory and gateway pages")
    for uid, want in TITLES.items():
        if boards[uid]["title"] != want:
            errors.append(f"{uid}: title {boards[uid]['title']!r}, want {want!r}")
    for uid, bd in boards.items():
        if "agent-fleet" in json.dumps(bd):
            errors.append(f"{uid}: still links to agent-fleet")
    for want in ("Runs", "Tier vs tokens and steps per run", "Tokens by tier", "Runs by effort", "Spend by model and principal", "Sandbox pods by phase"):
        if want not in titles("agent-factory"):
            errors.append(f"agent-factory: {want!r} did not move from the fleet page")
    if "Model provider refusals" not in titles("agent-gateway"):
        errors.append("agent-gateway: 'Model provider refusals' did not move from the fleet page")

if "golden" not in PENDING_STRUCTURE:
    for uid in ("agents-overview", "agent-gateway"):
        row = boards[uid]["panels"][0]
        if row.get("type") != "row" or row.get("title") != "Golden signals":
            errors.append(f"{uid}: the first panel is the row 'Golden signals'")
        got = [p.get("title") for p in boards[uid]["panels"][1:7]]
        if got != GOLDEN:
            errors.append(f"{uid}: golden signals {got}, want {GOLDEN}")

if "mcp" not in PENDING_STRUCTURE:
    used = " ".join(t.get("expr", "") for _, t in targets("agent-gateway"))
    for metric in ("agentgateway_mcp_requests_total", "maku_mcp_calls_total", "maku_mcp_call_duration_seconds_bucket",
                   "maku_mcp_waits_total", "maku_mcp_questions_total"):
        if metric not in used:
            errors.append(f"agent-gateway: the MCP section does not read {metric}")
    for uid in boards:
        for p, t in targets(uid):
            if "maku_rooms_human_mcp_calls_total" in t.get("expr", ""):
                errors.append(f"{uid} {p.get('title')}: reads maku_rooms_human_mcp_calls_total, replaced by maku_mcp_calls_total")

if "links" not in PENDING_STRUCTURE:
    # Down: a table column that names a run, a room or a payer opens its page.
    WANT_LINK = {"run_id": "/d/agent-run/agent-run?var-run=", "room": "/d/agent-room/agent-room?var-room=", "payer": "/d/agent-identity/agent-identity?var-principal="}
    for uid, bd in boards.items():
        for p in flat(bd["panels"]):
            if p.get("type") != "table":
                continue
            overrides = json.dumps((p.get("fieldConfig") or {}).get("overrides", []))
            shown = json.dumps(p.get("transformations", [])) + " ".join(t.get("expr", "") for t in p.get("targets", []))
            for col, url in WANT_LINK.items():
                if re.search(r"\b%s\b" % col, shown) and url not in overrides and not (uid == "agent-run" and col == "run_id" and "Run" == p.get("title")):
                    errors.append(f"{uid} {p.get('title')}: the {col} column does not link to its page")
    # Up and across: every page below the overview links back to it, and a level-3 page to its level-2 parents.
    for uid, level in LEVELS.items():
        urls = " ".join(l.get("url", "") for l in boards[uid].get("links", []))
        if level > 1 and "/d/agents-overview" not in urls:
            errors.append(f"{uid}: no link up to the overview")
        if level == 3 and "/d/agent-factory" not in urls:
            errors.append(f"{uid}: no link up to the factory page")
    over = " ".join(l.get("url", "") for l in boards["agents-overview"].get("links", []))
    for uid in ("agent-factory", "agent-gateway", "agent-identity"):
        if f"/d/{uid}" not in over:
            errors.append(f"agents-overview: no link down to {uid}")

if "exemplars" not in PENDING_STRUCTURE:
    for uid in boards:
        for p, t in targets(uid):
            if prom(p) and "histogram_quantile(" in t.get("expr", "") and "_duration" in t.get("expr", "") and p.get("type") == "timeseries" and t.get("exemplar") is not True:
                errors.append(f"{uid} {p.get('title')} {t['refId']}: a latency quantile without exemplars requested")
```

- [ ] **Step 2: Run it.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: passes (every check is pending). This task only lands the test; each later task removes one name and fails first.

- [ ] **Step 3: Commit.** `git add charts/agent-factory/tests/monitoring/dashboards.py && git commit -m "test(chart): the three-level dashboard structure, pending"`

---

## Task 2: fold the fleet page into Factory and Gateway

**Files:**
- Delete: `charts/agent-factory/files/dashboards/agent-fleet.json`
- Modify: `charts/agent-factory/files/dashboards/agent-factory.json`, `agent-gateway.json`, `agent-identity.json`, `agents-overview.json`, `agent-room.json`, `agent-run.json`, `upkeep-routines.json`
- Modify: `charts/agent-factory/templates/monitoring-dashboards.yaml` (`$uids`), `values.yaml` (the dashboards comment), `values.schema.json`
- Modify: `charts/agent-factory/files/rules/run-path.yaml`, `factory.yaml`, `traces.yaml` (`dashboard` annotations)
- Modify: `charts/agent-factory/tests/monitoring/dashboards.py` (`WANT`, behaviour rows, the payer-link check), `tests/render.sh` (`uids`), `tests/identity.sh`, `tests/golden/production-cnref-like.yaml`

**Interfaces:**
- Consumes: `dashedit`; step 1's panel ids on the fleet page (1, 2, 3, 4, 5, 6, 7, 9, 10, 11, 20–23).
- Produces: on `agent-factory`, rows "Runs" (id 60) and "Run path health" (id 70) holding the moved panels under new ids; on `agent-gateway`, row "Health" (id 30) with "Model provider refusals" (id 31) and "Trace pipeline" (id 32).

New ids, because ids are per page and the factory page already uses 1–52:

| Moved panel | New page | New id |
|---|---|---|
| Runs | agent-factory | 61 |
| Tier vs tokens and steps per run | agent-factory | 62 |
| Tokens by tier | agent-factory | 63 |
| Runs by effort | agent-factory | 64 |
| Spend by model and principal | agent-factory | 65 |
| Sandbox pods by phase | agent-factory | 71 |
| Run controller and egress proxy up | agent-factory | 72 |
| Preflight | agent-factory | 73 |
| Egress proxy refusals, by reason | agent-factory | 74 |
| Model provider refusals | agent-gateway | 31 |
| Trace pipeline | agent-gateway | 32 |

- [ ] **Step 1: Make the test demand it.** In `dashboards.py`: remove `"fleet"` from `PENDING_STRUCTURE`; drop `"agent-fleet"` from `WANT` (`:21`); in the behaviour rows (`:149-170`) change `expr("agent-fleet", "Runs by phase")` to `expr("agents-overview", "Runs by phase")` and `expr("agent-fleet", "Spend by model and principal")` to `expr("agent-factory", "Spend by model and principal")`; in the payer-link check (`:401-403`) read the "Runs" panel from `boards["agent-factory"]` and reword its message to "agent-factory Runs: a payer opens its Spend page".

- [ ] **Step 2: Run it and see it fail.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: `FAIL: rendered dashboards [… 'agent-fleet' …], want […]`.

- [ ] **Step 3: Move the panels.** Run from `charts/agent-factory`:

```bash
python3 -I - <<'EOF'
import copy, os, sys
sys.path.insert(0, "tests/monitoring")
import dashedit

fleet = dashedit.load("agent-fleet")


def take(title, new_id):
    p = copy.deepcopy(dashedit.panel(fleet, title))
    p["id"] = new_id
    return p


def add_row(uid, row_id, title, kids, collapsed):
    b = dashedit.load(uid)
    y = max(p["gridPos"]["y"] + p["gridPos"]["h"] for p in b["panels"])
    row = {"id": row_id, "type": "row", "title": title, "collapsed": collapsed, "gridPos": {"x": 0, "y": y, "w": 24, "h": 1}}
    cur_y, x, line_h = y + 1, 0, 0
    for k in kids:
        w, h = k["gridPos"]["w"], k["gridPos"]["h"]
        if x + w > 24:
            cur_y, x, line_h = cur_y + line_h, 0, 0
        k["gridPos"].update(x=x, y=cur_y)
        x, line_h = x + w, max(line_h, h)
    if collapsed:
        row["panels"] = kids
        b["panels"].append(row)
    else:
        b["panels"] += [row] + kids
    dashedit.save(uid, b)


add_row("agent-factory", 60, "Runs", [
    take("Runs", 61), take("Tier vs tokens and steps per run", 62), take("Tokens by tier", 63),
    take("Runs by effort", 64), take("Spend by model and principal", 65)], collapsed=False)
add_row("agent-factory", 70, "Run path health", [
    take("Sandbox pods by phase", 71), take("Run controller and egress proxy up", 72), take("Preflight", 73),
    take("Egress proxy refusals, by reason", 74)], collapsed=True)
add_row("agent-gateway", 30, "Health", [take("Model provider refusals", 31), take("Trace pipeline", 32)], collapsed=True)

# Titles of the two renamed pages, and every link to the fleet page.
for uid, title in (("agent-gateway", "Gateway and MCP"), ("agent-identity", "Spend")):
    b = dashedit.load(uid)
    b["title"] = title
    dashedit.save(uid, b)
os.remove(os.path.join(dashedit.DIR, "agent-fleet.json"))
EOF
grep -ln "agent-fleet\|fleet, factory" files/dashboards/*.json
```

The `grep` lists the pages that still name the fleet page. In each: the shared "Agents" link's tooltip becomes "Every dashboard of the Agents folder: overview, factory, gateway and MCP, spend, room, run"; a link whose `url` is `/d/agent-fleet/…` becomes `/d/agent-factory/agent-factory?viewPanel=61` (the runs table) and is retitled "Runs". Edit through `dashedit` (load, change the `links` entries, save), then run the `grep` again: no output.

"Trace pipeline" keeps its `makuRequires: "collector"` tag (the deep copy carries it). A row with only optional children must not be left empty: the "Health" row always holds "Model provider refusals".

- [ ] **Step 4: Follow the uid everywhere else.**

```bash
cd charts/agent-factory
sed -i 's/"agents-overview" "agent-factory" "agent-room" "agent-run" "agent-identity" "agent-fleet" "upkeep-routines"/"agents-overview" "agent-factory" "agent-room" "agent-run" "agent-identity" "upkeep-routines"/' templates/monitoring-dashboards.yaml
grep -rn "agent-fleet" templates values.yaml values.schema.json tests files/rules ; cd -
```

For each line the `grep` prints:

| Where | Change |
|---|---|
| `values.yaml`, the dashboards comment | drop `agent-fleet` from the list of uids |
| `tests/render.sh`, `uids=` and both `dashcheck` lists | drop `agent-fleet` |
| `tests/identity.sh`, `tests/golden/production-cnref-like.yaml` | regenerate the golden with the suite's flag (`UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh`) and review that only the dashboards' ConfigMaps changed; in `identity.sh`, replace a fleet URL by the factory page's |
| `files/rules/run-path.yaml`: `RunControllerDown`, `EgressProxyDown` | `/d/agent-factory?viewPanel=72` |
| `files/rules/run-path.yaml`: `RunControllerPreflightFailing` | `/d/agent-factory?viewPanel=73` |
| `files/rules/run-path.yaml`: `MakuEgressInstallClosedRefusal` | `/d/agent-factory?viewPanel=74` |
| `files/rules/run-path.yaml`: `AgentSandboxPodPending` | `/d/agent-factory?viewPanel=71` |
| `files/rules/factory.yaml`: `AgentModelRefusalsHigh` | `/d/agent-gateway?viewPanel=31` |
| `files/rules/traces.yaml`: `AgentTraceCollectorDropping` | `/d/agent-gateway?viewPanel=32` |

`tests/monitoring/annotations.test.yaml` compares annotations exactly: update any of these it pins.

- [ ] **Step 5: Run to pass.**

```bash
bash charts/agent-factory/tests/monitoring/dashboards.sh && bash charts/agent-factory/tests/monitoring.sh && bash charts/agent-factory/tests/render.sh
```

Expected: all pass. Step 1's alert-to-panel check proves no alert points at a page or a panel that is gone.

- [ ] **Step 6: Commit.** `git add -A charts/agent-factory && git commit -m "refactor(chart): fold the fleet page into the factory and gateway pages"`

---

## Task 3: the golden-signals row

**Files:**
- Modify: `charts/agent-factory/files/dashboards/agents-overview.json`, `agent-gateway.json`, `charts/agent-factory/tests/monitoring/dashboards.py`

**Interfaces:**
- Consumes: `dashedit`; `maku_factory_model_cost_usd_total` (the overview's "Spend per hour, by model" reads it).
- Produces: on both pages, the row "Golden signals" (id 80) and six stats, ids 81–86, titled as `GOLDEN`.

- [ ] **Step 1: Confirm the names of agentgateway 1.8's additions.** Three series this task and the next read are not in the vendored v1.6.0. Read them from a 1.8 proxy:

```bash
kubectl -n <gateway namespace> exec deploy/<gateway> -- wget -qO- http://127.0.0.1:15020/metrics | grep -E '^# (HELP|TYPE) agentgateway_' | grep -iE 'first_token|active|mcp'
```

| Used for | Name assumed in this plan | Where it is written |
|---|---|---|
| Time to first token | `agentgateway_gen_ai_server_time_to_first_token_bucket` | Task 3 |
| Proxy saturation | `agentgateway_active_requests` (a gauge of in-flight requests) | Task 3 |
| MCP result | label `outcome` on `agentgateway_mcp_requests_total`, success value `success` | Task 4; step 1's `AgentGatewayMCPErrorRatioHigh` |
| MCP tool | label `tool` on `agentgateway_mcp_requests_total` | Task 4 |

If a name differs, replace it in the scripts below before running them (one string each), and note it in the pull request. With no 1.8 proxy at hand, keep the assumed names: the panels then show "needs agentgateway 1.8", as their `noValue` says.

- [ ] **Step 2: Make the test demand it.** Remove `"golden"` from `PENDING_STRUCTURE`.

- [ ] **Step 3: Run it and see it fail.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: `agents-overview: the first panel is the row 'Golden signals'` and the same for `agent-gateway`.

- [ ] **Step 4: Add the row.** Run from `charts/agent-factory`:

```bash
python3 -I - <<'EOF'
import sys
sys.path.insert(0, "tests/monitoring")
import dashedit

PROM = {"type": "prometheus", "uid": "${datasource}"}


def stat(pid, title, desc, expr, unit, x, no_value="no traffic", steps=None, decimals=None):
    d = {"unit": unit, "noValue": no_value, "color": {"mode": "thresholds"},
         "thresholds": {"mode": "absolute", "steps": steps or [{"color": "text", "value": None}]}}
    if decimals is not None:
        d["decimals"] = decimals
    return {"id": pid, "type": "stat", "title": title, "description": desc, "gridPos": {"x": x, "y": 1, "w": 4, "h": 4}, "datasource": PROM,
            "options": {"colorMode": "value", "graphMode": "area", "reduceOptions": {"calcs": ["lastNotNull"]}},
            "fieldConfig": {"defaults": d, "overrides": []}, "targets": [{"refId": "A", "expr": expr}]}


def golden(job):
    sel = '%s, namespace="__GATEWAY_NAMESPACE__"' % job
    red = lambda at: [{"color": "green", "value": None}, {"color": "red", "value": at}]
    return [
        {"id": 80, "type": "row", "title": "Golden signals", "collapsed": False, "gridPos": {"x": 0, "y": 0, "w": 24, "h": 1}},
        stat(81, "Requests", "Requests per second through the gateway.", "sum(rate(agentgateway_requests_total{%s}[$__rate_interval]))" % sel, "reqps", 0),
        stat(82, "Error ratio", "Share of requests answered 5xx. No traffic reads no traffic, not 0.",
             "(sum(rate(agentgateway_requests_total{%s, status=~\"5..\"}[$__rate_interval])) or vector(0)) / sum(rate(agentgateway_requests_total{%s}[$__rate_interval]))" % (sel, sel),
             "percentunit", 4, steps=red(0.05), decimals=1),
        stat(83, "Latency p95", "95th percentile of a model call's duration.",
             "histogram_quantile(0.95, sum by (le) (rate(agentgateway_gen_ai_server_request_duration_bucket{%s}[$__rate_interval])))" % sel, "s", 8),
        stat(84, "Time to first token p95", "95th percentile of the time to a streamed answer's first token. Needs agentgateway 1.8.",
             "histogram_quantile(0.95, sum by (le) (rate(agentgateway_gen_ai_server_time_to_first_token_bucket{%s}[$__rate_interval])))" % sel, "s", 12, no_value="needs agentgateway 1.8"),
        stat(85, "Cost per hour", "What the factory's meter charged over the last hour, all models.",
             "sum(increase(maku_factory_model_cost_usd_total[1h]))", "currencyUSD", 16, no_value="0"),
        stat(86, "Proxy saturation", "Requests in flight at the gateway's proxies. Needs agentgateway 1.8.",
             "sum(agentgateway_active_requests{%s})" % sel, "short", 20, no_value="needs agentgateway 1.8"),
    ]


for uid, job in (("agents-overview", 'job="__GATEWAY_NAME__"'), ("agent-gateway", 'job=~"${gateway:regex}"')):
    b = dashedit.load(uid)
    for p in b["panels"]:           # make room: one row line and one line of stats
        p["gridPos"]["y"] += 5
        for k in p.get("panels", []):
            k["gridPos"]["y"] += 5
    b["panels"][0:0] = golden(job)
    dashedit.save(uid, b)
EOF
```

On the overview, the old "Gateway 5xx now" stat (id 6) now duplicates "Error ratio": remove it and widen its neighbours in the same row to fill the 3 columns it leaves (`dashedit`: delete the panel, add 1 to the `w` of three neighbours and shift `x`). If step 1's alert-to-panel table points an alert at it, repoint that alert to `/d/agents-overview?viewPanel=82`.

On the gateway page the six stats are not split by gateway: they sum the selected gateways, which is what a first glance needs. Step 1's split check exempts nothing by default: extend it in `dashboards.py` with `and p.get("type") != "stat"`.

- [ ] **Step 5: Run to pass.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: passes.

- [ ] **Step 6: Commit.** `git add charts/agent-factory && git commit -m "feat(chart): a golden-signals row on the overview and the gateway page"`

---

## Task 4: the MCP section, and the move off `maku_rooms_human_mcp_calls_total`

**Files:**
- Modify: `charts/agent-factory/files/dashboards/agent-gateway.json`, `agent-room.json`, `charts/agent-factory/tests/monitoring/dashboards.py`
- Modify: `website/content/docs/reference/metrics.md`

**Interfaces:**
- Consumes: the four `maku_mcp_*` families (see "Depends on"); Task 3 Step 1's confirmed names.
- Produces: on `agent-gateway`, the row "MCP" (id 40) with panels 41–50; `agent-room`'s panel 17 retitled "MCP calls by people, by tool".

- [ ] **Step 1: Verify the dependency.** Run the second row of "Depends on". Stop here if the four instruments are not in `internal/metrics`.

- [ ] **Step 2: Make the test demand it, with behaviour.** Remove `"mcp"` from `PENDING_STRUCTURE`, and add to the first `tests` block's `input_series` and `promql_expr_test` (`dashboards.py`, the `series` list and the first `rows(…)` list):

```python
    # MCP at the broker: 9 ok and 1 tool_error on room_post for runs; 5 ok task calls for people.
    {"series": 'maku_mcp_calls_total{server="run", tool="room_post", outcome="ok", client="maku", generation="modern"}', "values": "0+9x30"},
    {"series": 'maku_mcp_calls_total{server="run", tool="room_post", outcome="tool_error", client="maku", generation="modern"}', "values": "0+1x30"},
    {"series": 'maku_mcp_calls_total{server="human", tool="task", outcome="ok", client="claude-code", generation="legacy"}', "values": "0+5x30"},
```

```python
    rows(prep(expr("agent-gateway", "Broker tools: error ratio, by tool")),
         [{"labels": '{server="run", tool="room_post"}', "value": 0.1}, {"labels": '{server="human", tool="task"}', "value": 0}]),
    rows(prep(expr("agent-room", "MCP calls by people, by tool")), [{"labels": '{tool="task", outcome="ok"}', "value": 145}]),
```

The room panel's expected value is the 29 minutes of increase the test's default evaluation time sees at 5 a minute; if `prep`'s default range (`1h`) and the 29-minute evaluation give another figure, take the figure promtool prints and check it by hand (5 per minute over the evaluated span) before writing it in.

- [ ] **Step 3: Run it and see it fail.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: `StopIteration` from `expr("agent-gateway", "Broker tools: error ratio, by tool")`, or, if the structure check runs first, `agent-gateway: the MCP section does not read maku_mcp_calls_total`.

- [ ] **Step 4: Add the section.** Run from `charts/agent-factory`:

```bash
python3 -I - <<'EOF'
import sys
sys.path.insert(0, "tests/monitoring")
import dashedit

PROM = {"type": "prometheus", "uid": "${datasource}"}
GW = 'job=~"${gateway:regex}", namespace="__GATEWAY_NAMESPACE__"'
R = "[$__rate_interval]"


def ts(pid, title, desc, exprs, unit, w=8, exemplar=False):
    targets = [{"refId": chr(65 + i), "legendFormat": legend, "expr": e} for i, (legend, e) in enumerate(exprs)]
    if exemplar:
        for t in targets:
            t["exemplar"] = True
    return {"id": pid, "type": "timeseries", "title": title, "description": desc, "gridPos": {"x": 0, "y": 0, "w": w, "h": 8},
            "datasource": PROM, "fieldConfig": {"defaults": {"unit": unit, "noValue": "0"}, "overrides": []}, "targets": targets}


gw_err = lambda by: ("(sum by (%s) (rate(agentgateway_mcp_requests_total{%s, outcome!=\"\", outcome!=\"success\"}%s)) or sum by (%s) (rate(agentgateway_mcp_requests_total{%s}%s)) * 0) / sum by (%s) (rate(agentgateway_mcp_requests_total{%s}%s))"
                     % (by, GW, R, by, GW, R, by, GW, R))
br_err = ("(sum by (server, tool) (rate(maku_mcp_calls_total{outcome!=\"ok\"}%s)) or sum by (server, tool) (rate(maku_mcp_calls_total%s)) * 0) / sum by (server, tool) (rate(maku_mcp_calls_total%s))" % (R, R, R))
kids = [
    ts(41, "Gateway: MCP calls, by server", "MCP requests per second through each gateway, by the server they reach.",
       [("{{job}} {{server}}", "sum by (job, server) (rate(agentgateway_mcp_requests_total{%s}%s))" % (GW, R))], "reqps"),
    ts(42, "Gateway: MCP error ratio, by server", "Share of MCP calls that did not succeed. Needs agentgateway 1.8 (the outcome label); AgentGatewayMCPErrorRatioHigh reads the same ratio.",
       [("{{job}} {{server}}", gw_err("job, server"))], "percentunit"),
    ts(43, "Gateway: MCP calls, by tool", "Tool calls per second, by server and tool. Needs agentgateway 1.8 (the tool label).",
       [("{{server}} {{tool}}", "sum by (job, server, tool) (rate(agentgateway_mcp_requests_total{%s, method=\"tools/call\"}%s))" % (GW, R))], "reqps"),
    ts(44, "Broker tools: calls, by tool", "Tool calls per second on the broker's two MCP servers: human (people's clients) and run (the runs' room tools).",
       [("{{server}} {{tool}}", "sum by (server, tool) (rate(maku_mcp_calls_total%s))" % R)], "reqps"),
    ts(45, "Broker tools: error ratio, by tool", "Share of calls that ended tool_error, refused or protocol_error.",
       [("{{server}} {{tool}}", br_err)], "percentunit"),
    ts(46, "Broker tools: duration p95, by tool", "95th percentile of a tool call's duration at the broker. Each point links to a trace where the metrics store keeps exemplars.",
       [("{{server}} {{tool}}", "histogram_quantile(0.95, sum by (le, server, tool) (rate(maku_mcp_call_duration_seconds_bucket%s)))" % R)], "s", exemplar=True),
    ts(47, "Broker tools: refusals and errors, by outcome", "Calls that did not end ok, by outcome.",
       [("{{server}} {{outcome}}", "sum by (server, outcome) (rate(maku_mcp_calls_total{outcome!=\"ok\"}%s))" % R)], "reqps"),
    ts(48, "Broker tools: calls, by client and protocol generation", "Who calls: the client's name (a closed list) and the MCP protocol generation it speaks.",
       [("{{client}} {{generation}}", "sum by (client, generation) (rate(maku_mcp_calls_total{server=\"human\"}%s))" % R)], "reqps"),
    ts(49, "Waits, by mode and outcome", "Waits on a task or a bounded wait, by how they ended. Reads 0 until the developer loop that records them ships.",
       [("{{mode}} {{outcome}}", "sum by (mode, outcome) (increase(maku_mcp_waits_total%s))" % R)], "short"),
    ts(50, "Questions, by mode and outcome", "Questions the planner asked through a client, answered or abandoned. Reads 0 until the developer loop that records them ships.",
       [("{{mode}} {{outcome}}", "sum by (mode, outcome) (increase(maku_mcp_questions_total%s))" % R)], "short"),
]
b = dashedit.load("agent-gateway")
# The old single MCP panel is replaced by the section; its alert link moves to panel 42.
b["panels"] = [p for p in b["panels"] if p.get("title") != "MCP calls by method and server"]
at = next(i for i, p in enumerate(b["panels"]) if p.get("type") == "row" and p.get("title") in ("Health", "Gateway health: sign-in refusals and pricing"))
y = b["panels"][at]["gridPos"]["y"]
for i, k in enumerate(kids):
    k["gridPos"].update(x=(i % 3) * 8, y=y + 1 + (i // 3) * 8)
shift = 1 + ((len(kids) + 2) // 3) * 8
for p in b["panels"][at:]:
    p["gridPos"]["y"] += shift
    for c in p.get("panels", []):
        c["gridPos"]["y"] += shift
b["panels"][at:at] = [{"id": 40, "type": "row", "title": "MCP", "collapsed": False, "gridPos": {"x": 0, "y": y, "w": 24, "h": 1}}] + kids
dashedit.save("agent-gateway", b)

r = dashedit.load("agent-room")
p = dashedit.panel(r, "Human MCP calls, by tool")
p["title"] = "MCP calls by people, by tool"
p["description"] = "Tool calls people's MCP clients made on the broker, by tool and outcome, over the range, all rooms."
p["targets"][0]["expr"] = 'sum by (tool, outcome) (increase(maku_mcp_calls_total{server="human"}[$__range]))'
dashedit.save("agent-room", r)
EOF
```

Then, in `files/rules/gateway.yaml`, repoint `AgentGatewayMCPErrorRatioHigh`'s `dashboard` to `/d/agent-gateway?viewPanel=42`.

The room panel reads a counter over the whole range with a bare `increase()`: a tool's series is born at its first call, which that drops. Apply the file's own guard, as the run page's error rate does: `sum by (tool, outcome) ((max_over_time(maku_mcp_calls_total{server="human"}[$__range]) unless maku_mcp_calls_total{server="human"} offset $__range) or increase(maku_mcp_calls_total{server="human"}[$__range]))`, and take the test's expected value from that expression.

- [ ] **Step 5: Update the metrics reference.** In `website/content/docs/reference/metrics.md`, on the row of `maku_rooms_human_mcp_calls_total`, say that the dashboards read `maku_mcp_calls_total{server="human"}` instead and that the old family is emitted for one more minor release.

- [ ] **Step 6: Run to pass.** `bash charts/agent-factory/tests/monitoring/dashboards.sh && bash charts/agent-factory/tests/monitoring.sh && task docs` — Expected: all pass.

- [ ] **Step 7: Commit.** `git add charts/agent-factory website && git commit -m "feat(chart): an MCP section on the gateway page, on the gateway's and the broker's metrics"`

---

## Task 5: links down, up and across

**Files:**
- Modify: every `charts/agent-factory/files/dashboards/*.json` (top-level `links`); tables on `agent-factory`, `agent-identity`, `agent-room`, `agent-run`, `agents-overview`
- Modify: `charts/agent-factory/tests/monitoring/dashboards.py`

**Interfaces:**
- Consumes: `dashedit`; the link shape already used by the runs table (`/d/agent-run/agent-run?var-run=${__value.text}&${__url_time_range}`).
- Produces: the same three column links on every table that shows a run, a room or a payer; a level bar on every page.

- [ ] **Step 1: Make the test demand it.** Remove `"links"` from `PENDING_STRUCTURE`.

- [ ] **Step 2: Run it and see it fail.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: one line per table column without a link, and `no link up to the overview` on each level 2 and 3 page.

- [ ] **Step 3: Add the links.** Run from `charts/agent-factory`:

```bash
python3 -I - <<'EOF'
import json, re, sys
sys.path.insert(0, "tests/monitoring")
import dashedit

LINKS = {
    "run_id": {"title": "Open this run", "url": "/d/agent-run/agent-run?var-run=${__value.text}&${__url_time_range}"},
    "room": {"title": "Open this room", "url": "/d/agent-room/agent-room?var-room=${__value.text}&${__url_time_range}"},
    "payer": {"title": "Spend of this principal", "url": "/d/agent-identity/agent-identity?var-principal=${__value.text}&${__url_time_range}"},
}
UP = {"title": "Overview", "type": "link", "url": "/d/agents-overview/agents-overview", "keepTime": True, "icon": "dashboard", "tooltip": "Level 1: is the factory healthy?"}
FACTORY = {"title": "Factory", "type": "link", "url": "/d/agent-factory/agent-factory", "keepTime": True, "tooltip": "Level 2: are tasks flowing and landing?"}
GATEWAY = {"title": "Gateway and MCP", "type": "link", "url": "/d/agent-gateway/agent-gateway", "keepTime": True, "tooltip": "Level 2: are model and tool calls working?"}
SPEND = {"title": "Spend", "type": "link", "url": "/d/agent-identity/agent-identity", "keepTime": True, "tooltip": "Level 2: who and what costs how much?"}
BAR = {"agents-overview": [FACTORY, GATEWAY, SPEND], "agent-factory": [UP, GATEWAY, SPEND], "agent-gateway": [UP, FACTORY, SPEND],
       "agent-identity": [UP, FACTORY, GATEWAY], "upkeep-routines": [UP, FACTORY], "agent-room": [UP, FACTORY, GATEWAY], "agent-run": [UP, FACTORY, GATEWAY]}

for uid, bar in BAR.items():
    b = dashedit.load(uid)
    have = {l.get("url") for l in b.get("links", [])}
    b["links"] = [l for l in bar if l["url"] not in have] + b.get("links", [])
    for p in dashedit.panels(b):
        if p.get("type") != "table":
            continue
        shown = json.dumps(p.get("transformations", [])) + " ".join(t.get("expr", "") for t in p.get("targets", []))
        fc = p.setdefault("fieldConfig", {"defaults": {}, "overrides": []})
        overrides = fc.setdefault("overrides", [])
        for col, link in LINKS.items():
            if not re.search(r"\b%s\b" % col, shown) or link["url"].split("?")[0] in json.dumps(overrides):
                continue
            if uid == "agent-run" and col == "run_id" and p.get("title") == "Run":
                continue  # the page's own run
            overrides.append({"matcher": {"id": "byName", "options": col}, "properties": [{"id": "links", "value": [link]}]})
    dashedit.save(uid, b)
EOF
git diff --stat -- files/dashboards
```

The Spend page's own rule forbids nothing here: a link from a `payer` cell opens one principal's page, it does not rank. The identity checks in `dashboards.py` still run.

Every run step already links to its trace through step 1's "Steps" table (the `trace` column's link); nothing to add for "every run step links to its trace".

- [ ] **Step 4: Run to pass.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: passes. If a table is named whose column is a label the query only filters on (the word appears in `shown` but no such column is displayed), add the link anyway only if the column exists after the panel's `organize` or `filterFieldsByName` transformation; otherwise tighten the test's `shown` to the transformation's `include.names` for that panel.

- [ ] **Step 5: Commit.** `git add charts/agent-factory && git commit -m "feat(chart): every table row opens its run, room or payer; every page links up and across"`

---

## Task 6: exemplars on the latency panels

**Files:**
- Modify: `charts/agent-factory/files/dashboards/agent-gateway.json`, `agent-run.json`, `charts/agent-factory/tests/monitoring/dashboards.py`
- Modify: `website/content/docs/install/observability.md`

**Interfaces:**
- Consumes: `dashedit`.
- Produces: `"exemplar": true` on every latency-quantile target of a timeseries.

- [ ] **Step 1: Make the test demand it.** Remove `"exemplars"` from `PENDING_STRUCTURE`; the set is now empty: delete it and every `if "<name>" not in PENDING_STRUCTURE:` line, de-indenting each block.

- [ ] **Step 2: Run it and see it fail.** `bash charts/agent-factory/tests/monitoring/dashboards.sh` — Expected: `a latency quantile without exemplars requested` for "Model latency p50 / p95" on `agent-gateway` and on `agent-run`.

- [ ] **Step 3: Request exemplars.** Run from `charts/agent-factory`:

```bash
python3 -I - <<'EOF'
import sys
sys.path.insert(0, "tests/monitoring")
import dashedit

for uid in ("agent-gateway", "agent-run", "agent-factory"):
    b = dashedit.load(uid)
    for p in dashedit.panels(b):
        if p.get("type") != "timeseries":
            continue
        for t in p.get("targets", []):
            e = t.get("expr", "")
            if "histogram_quantile(" in e and "_duration" in e:
                t["exemplar"] = True
    dashedit.save(uid, b)
EOF
```

- [ ] **Step 4: Say what it needs.** In `website/content/docs/install/observability.md`, under the optional datasources table, add: "Latency panels ask for exemplars. They show as points that open a trace when the metrics store keeps exemplars, the Prometheus datasource names the traces datasource for them, and the component emits them (the gateway with tracing on; the broker with its MCP spans). Without them the panels are unchanged."

- [ ] **Step 5: Run to pass.** `bash charts/agent-factory/tests/monitoring/dashboards.sh && task docs` — Expected: both pass; `grep -c PENDING_STRUCTURE charts/agent-factory/tests/monitoring/dashboards.py` prints `0`.

- [ ] **Step 6: Commit.** `git add charts/agent-factory website && git commit -m "feat(chart): latency panels request exemplars"`

---

## Task 7: documentation, with the fleet page's redirect

**Files:**
- Modify: `website/content/docs/install/observability.md` (the Dashboards section), `website/content/docs/reference/api.md` and `website/content/docs/reference/config.md` (wherever a `human.dashboards` example names `agent-fleet`)

**Interfaces:**
- Consumes: every title and id above.
- Produces: the anchor `#the-fleet-page-moved`.

- [ ] **Step 1: Rewrite the Dashboards section's table as levels.**

```markdown
| Level | uid | Title | Answers |
|---|---|---|---|
| 1 | `agents-overview` | Agents overview | Is the factory healthy? Requests, errors, latency, cost, what needs a human, firing alerts |
| 2 | `agent-factory` | Agent factory | Are tasks flowing and landing? Tasks, pull requests, budgets, runs, the run path |
| 2 | `agent-gateway` | Gateway and MCP | Are model and tool calls working, per gateway, per server, per tool? |
| 2 | `agent-identity` | Spend | Who and what costs how much? One principal at a time |
| 2 | `upkeep-routines` | Upkeep routines | Are the routines paying for themselves? |
| 3 | `agent-room` | Agent room | What happened in this room? |
| 3 | `agent-run` | Agent run | What did this run do, step by step, with its traces and logs? |
```

Below it, one paragraph: every page opens on a golden-signals row or its own headline figures; every run, room and payer in a table opens its page; every alert's `dashboard` annotation opens the panel that shows it.

- [ ] **Step 2: Add the redirect.** Add a subsection:

```markdown
### The fleet page moved

The dashboard `agent-fleet` is gone. A bookmark or a link to `/d/agent-fleet` no longer opens:
point it at the page that now holds what you used.

| On the fleet page | Now |
|---|---|
| Runs, tier and effort tables, spend by model and principal | `/d/agent-factory`, row "Runs" |
| Sandbox pods, run controller, preflight, egress proxy | `/d/agent-factory`, row "Run path health" |
| Model provider refusals, trace pipeline | `/d/agent-gateway`, row "Health" |
| Runs by phase | `/d/agents-overview` |
| Tokens per run | `/d/agent-gateway`, "Tokens per agent" |
```

- [ ] **Step 3: Fix the examples.** `grep -rn "agent-fleet" website/content` — replace each remaining example URL by the factory page's, and in a `human.dashboards` example keep the uids that exist.

- [ ] **Step 4: Run the docs gate.** `task docs` — Expected: exit 0.

- [ ] **Step 5: Commit.** `git add website && git commit -m "docs: the dashboards' three levels, and where the fleet page went"`

---

## Task 8: the screenshots again

**Files:**
- Modify: `hack/dashboards-shots/shots.mjs` (the page list), `website/static/images/dashboards/*.png`, `website/content/docs/install/observability.md` (the images)

**Interfaces:**
- Consumes: step 1's `task dashboards:shots`.
- Produces: seven screenshots; `agent-fleet.png` removed.

- [ ] **Step 1: Update the page list.** In `hack/dashboards-shots/shots.mjs`, remove `["agent-fleet", ""]` from `pages`.

- [ ] **Step 2: Take them on the local factory, after a real run that used the broker's tools.**

```bash
task demo
helm --kubeconfig .demo/kubeconfig upgrade af charts/agent-factory -n maku --reuse-values --set monitoring.dashboards.enabled=true --set monitoring.prometheusRule.enabled=true
bash hack/dashboards-shots/up.sh
kubectl --kubeconfig .demo/kubeconfig -n grafana-shots port-forward svc/grafana 3000:3000 &
PLAYWRIGHT_MODULES=website/motion/node_modules node hack/dashboards-shots/shots.mjs website/static/images/dashboards <run id> <room id> <principal>
git rm website/static/images/dashboards/agent-fleet.png
```

Expected: seven `<uid>.png` lines, exit 0. On the gateway page, "Broker tools: calls, by tool" must show the run's `room_*` calls: an empty MCP section means the broker image predates slice 1 (set `MAKU_VERSION` to a release that carries it). The panels that need agentgateway 1.8 read "needs agentgateway 1.8" on the vendored 1.6: that is an explained empty state, which `shots.mjs` accepts once its `explained` pattern includes `needs agentgateway`; add it.

- [ ] **Step 3: Commit.** `git add -A hack/dashboards-shots website && git commit -m "docs: screenshots of the restructured dashboards"`

---

## Task 9: the gate

- [ ] **Step 1: Run the whole gate.** `task check` — Expected: exit 0.

- [ ] **Step 2: Check the spec's list.**

```bash
ls charts/agent-factory/files/dashboards
grep -rn "maku_rooms_human_mcp_calls_total\|agent-fleet" charts/agent-factory/files charts/agent-factory/templates || true
```

Expected: seven files, no `agent-fleet.json`; no output from the `grep`.

- [ ] **Step 3: Open the pull request.** Title `feat(chart): dashboards in three linked levels, with an MCP section`. Body: the level table, the fleet page's redirect table, the seven screenshots, the gate's exit code, and which of the assumed agentgateway 1.8 names were confirmed.

---

## Not confirmed while planning

| Item | Why | Where it is settled |
|---|---|---|
| agentgateway 1.8's names for time to first token, in-flight requests, and the `outcome` and `tool` labels | The vendored proxy is v1.6.0 | Task 3, Step 1 |
| Whether the broker's Prometheus exporter emits exemplars for `maku_mcp_call_duration_seconds` | It depends on slice 1's exporter setup, in another branch | Task 6 requests them; the docs say what is needed |
| The exact expected value of the room panel's promtool row | It depends on how `prep` substitutes `$__range` against a 29-minute evaluation | Task 4, Step 2 |
| Whether any table's column word appears only as a filter label | The link script decides from the panel's transformations and queries | Task 5, Step 4 |
