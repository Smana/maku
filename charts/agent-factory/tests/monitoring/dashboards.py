# SPDX-License-Identifier: Apache-2.0
"""The dashboards' queries, for promtool (v4 step 6, Task 8). Run by dashboards.sh.

usage: dashboards.py RENDERED_DASHBOARDS_DIR OUT_DIR

Writes OUT_DIR/exprs.yaml (every panel query, Grafana's variables substituted, as recording rules
for `promtool check rules`) and OUT_DIR/queries.test.yaml (the behaviour cloud-native-ref's
dashboard tests proved, ported to Maku's names, for `promtool test rules`). Exits 1 naming every
dashboard, panel and variable it refuses.
"""
import json
import os
import re
import sys

import yaml

src, out, bare_src, rules_path = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4]
errors = []
boards = {f[:-5]: json.load(open(os.path.join(src, f))) for f in sorted(os.listdir(src)) if f.endswith(".json")}
WANT = {"agents-overview", "agent-factory", "agent-room", "agent-run", "agent-identity", "agent-gateway", "upkeep-routines"}
if set(boards) != WANT:
    sys.exit(f"FAIL: rendered dashboards {sorted(boards)}, want {sorted(WANT)}")
bare = {f[:-5]: json.load(open(os.path.join(bare_src, f))) for f in sorted(os.listdir(bare_src)) if f.endswith(".json")}


def prom(p):
    return (p.get("datasource") or {}).get("type", "prometheus") == "prometheus"


def flat(ps):
    for p in ps:
        yield p
        yield from flat(p.get("panels", []))


# 1. Every query parses as PromQL once Grafana's variables are replaced.
INTERVALS = re.compile(r"\$__(rate_interval|interval|range)\b")
rules = []
for uid, b in boards.items():
    names = [v["name"] for v in b.get("templating", {}).get("list", [])]
    for p in flat(b.get("panels", [])):
        for t in p.get("targets", []):
            e = t.get("expr")
            if e is None:
                continue
            if re.search(r"__[A-Z_]+__", json.dumps(p)):
                errors.append(f"{uid}: {p.get('title')}: a placeholder is left after the render")
            if not prom(p):
                continue
            where = f"{uid}: {p.get('title')} {t.get('refId')}"
            if "${datasource}" in e or "$datasource" in e:
                errors.append(f"{where}: ${{datasource}} belongs in a datasource field, never in an expr")
            e = INTERVALS.sub("5m", e)
            for n in sorted(names, key=len, reverse=True):
                e = e.replace("${%s}" % n, ".*").replace("${%s:regex}" % n, ".*")
                e = re.sub(r"\$%s\b" % re.escape(n), ".*", e)
            left = re.findall(r"\$(?![0-9])[{\w]+", e)
            if left:
                errors.append(f"{where}: a variable is left after substitution: {sorted(set(left))}")
                continue
            rules.append({"record": "dashboard:%s:%d" % (re.sub(r"[^a-z0-9]", "_", uid), len(rules)), "expr": e})
yaml.safe_dump({"groups": [{"name": "dashboards", "rules": rules}]}, open(os.path.join(out, "exprs.yaml"), "w"),
               sort_keys=False, width=100000)


# 2. Behaviour: the queries cloud-native-ref's dashboard tests evaluated, on Maku's names.
def expr(uid, title, ref="A"):
    p = next(p for p in flat(boards[uid]["panels"]) if p.get("title") == title and p.get("targets"))
    e = next(t["expr"] for t in p["targets"] if t["refId"] == ref)
    return e.replace("$__rate_interval", p["interval"]) if p.get("interval") else e


def prep(e, rng="1h", **variables):
    e = e.replace("$__range", rng).replace("$__rate_interval", "5m")
    for k, v in variables.items():
        e = e.replace("${%s}" % k, v)
    if re.search(r"\$(?![0-9])", e):
        sys.exit(f"FAIL: a variable this test does not set: {e}")
    return e


SUBJECT = "system:serviceaccount:agents:run-"
GW = 'job="model-gateway", namespace="gateway-ns"'


def phase(run, ph, pod, values):
    return {"series": f'agentrun_status_phase{{namespace="agents", run_id="{run}", phase="{ph}", pod="{pod}"}}', "values": values}


def info(run, task, role, branch=""):
    b = f', branch="{branch}"' if branch else ""
    return {"series": f'agentrun_info{{namespace="agents", run_id="{run}", task="{task}", role="{role}"{b}}}', "values": "1x30"}


# A run's gateway series is born at its first call, already holding it: no leading 0 (the #529 rule).
def tok(run, model, kind, values):
    return {"series": f'agentgateway_gen_ai_client_token_usage_sum{{{GW}, ar_agent="{SUBJECT}{run}", gen_ai_request_model="{model}", gen_ai_token_type="{kind}"}}', "values": values}


def cost(run, model, values):
    return {"series": f'agentgateway_gen_ai_client_cost_usd_total{{{GW}, ar_agent="{SUBJECT}{run}", gen_ai_request_model="{model}"}}', "values": values}


def charge(run, principal, room=""):
    return {"series": f'maku_factory_run_charge_info{{run="{run}", principal="{principal}", room="{room}", task="{room}"}}', "values": "1x30"}


OLD, NEW1, NEW2 = "ksm-old", "ksm-new1", "ksm-new2"
series = [
    # aaaaaaaa: stale Pending on the old pod, Succeeded on both new pods (an HA pair): one Succeeded
    phase("aaaaaaaa", "Pending", OLD, "1x10"), phase("aaaaaaaa", "Succeeded", NEW1, "_x12 1x17"), phase("aaaaaaaa", "Succeeded", NEW2, "_x12 1x17"),
    # cccccccc: Running on the new pod while the old pod's Pending is stale: one Running
    phase("cccccccc", "Pending", OLD, "1x10"), phase("cccccccc", "Running", NEW1, "_x12 1x17"), phase("cccccccc", "Succeeded", NEW1, "_x12 0x17"),
    phase("dddddddd", "Running", NEW1, "1x30"),
    info("aaaaaaaa", "room1", "impl"), info("cccccccc", "room1", "review"), info("dddddddd", "room2", "impl"),
    info("eeeeeeee", "", "impl", branch="agent/room3"),
    # aaaaaaaa: 1M input and 100k output, priced 3 USD by the gateway; dddddddd 0.5M input, 1 USD
    tok("aaaaaaaa", "m1", "input", "1000000x30"), tok("aaaaaaaa", "m1", "output", "100000x30"), cost("aaaaaaaa", "m1", "3x30"),
    tok("dddddddd", "m1", "input", "500000x30"), cost("dddddddd", "m1", "1x30"),
    # ffffffff (room4, alice's) called m1 and m2: 2 USD and 4 USD
    info("ffffffff", "room4", "impl"),
    charge("aaaaaaaa", "github:alice", "room1"), charge("dddddddd", "github:bob", "room2"), charge("ffffffff", "github:alice", "room4"),
    tok("ffffffff", "m1", "input", "1000000x30"), tok("ffffffff", "m2", "input", "500000x30"), tok("ffffffff", "m2", "output", "100000x30"),
    cost("ffffffff", "m1", "2x30"), cost("ffffffff", "m2", "4x30"),
    # gggggggg made one model call, which failed: its series is born holding it
    {"series": f'agentgateway_gen_ai_server_request_duration_count{{{GW}, ar_agent="{SUBJECT}gggggggg", gen_ai_request_model="m1", error_type="timeout"}}', "values": "_x20 1x9"},
    {"series": 'maku_factory_pr_outcomes_total{outcome="auto_merged", class="deps"}', "values": "0 4x30"},
    {"series": 'maku_factory_pr_outcomes_total{outcome="human_merged", class="review"}', "values": "0 2x30"},
    {"series": 'maku_factory_pr_outcomes_total{outcome="approved_merged", class="review"}', "values": "0 1x30"},
    {"series": 'maku_factory_prs_opened_total{principal="github:alice"}', "values": "0 7x30"},
    # the breaker: two paused named classes of two repositories, one at 0, and an unnamed class it ignores
    {"series": 'maku_factory_class_paused{repository="o/a", class="docs-links"}', "values": "1x30"},
    {"series": 'maku_factory_class_paused{repository="o/a", class="revert"}', "values": "0x30"},
    {"series": 'maku_factory_class_paused{repository="o/b", class="docs-links"}', "values": "1x30"},
    {"series": 'maku_factory_class_paused{repository="o/a", class=""}', "values": "1x30"},
    # Broker MCP: 9 ok and 1 tool_error on room_post for runs; 5 ok task calls for people.
    {"series": 'maku_mcp_calls_total{server="run", tool="room_post", outcome="ok", client="maku", generation="modern"}', "values": "0+9x30"},
    {"series": 'maku_mcp_calls_total{server="run", tool="room_post", outcome="tool_error", client="maku", generation="modern"}', "values": "0+1x30"},
    {"series": 'maku_mcp_calls_total{server="human", tool="task", outcome="ok", client="claude-code", generation="legacy"}', "values": "0+5x30"},
]


def rows(e, want, t="29m"):
    return {"expr": e, "eval_time": t, "exp_samples": want}


def ph(*pairs):
    return [{"labels": '{phase="%s"}' % p, "value": v} for p, v in pairs]


def by_model(*pairs):
    return [{"labels": '{gen_ai_request_model="%s"}' % m, "value": v} for m, v in pairs]


def run_model(*rs):
    return [{"labels": '{gen_ai_request_model="%s", run_id="%s"}' % (m, r), "value": v} for r, m, v in rs]


room1 = dict(room="room1")
alice, bob = dict(principal="github:alice"), dict(principal="github:bob")
tests = [{"interval": "1m", "input_series": series, "promql_expr_test": [
    rows(prep(expr("agents-overview", "Runs by phase")), ph(("Succeeded", 1), ("Running", 2))),
    rows(prep(expr("agents-overview", "Runs in flight")), [{"value": 2}]),
    rows(prep(expr("agent-room", "Runs", "A"), **room1), [{"value": 2}]),
    rows(prep(expr("agent-room", "Runs of this room", "B"), **room1),
         [{"labels": '{phase="Succeeded", run_id="aaaaaaaa"}', "value": 1}, {"labels": '{phase="Running", run_id="cccccccc"}', "value": 1}]),
    rows(prep(expr("agent-room", "Runs by phase", "A"), **room1), ph(("Succeeded", 1), ("Running", 1))),
    rows(prep(expr("agent-room", "Runs", "A"), room="room3"), [{"value": 1}]),
    # spend reads each run's priced counter from its first sample: 3 USD, and room2's 1 USD
    rows(prep(expr("agent-room", "Spend", "A"), **room1), [{"value": 3}]),
    rows(prep(expr("agent-room", "Spend", "A"), room="room2"), [{"value": 1}]),
    rows(prep(expr("agent-room", "Tokens", "A"), **room1), [{"value": 1100000}]),
    rows(prep(expr("agent-room", "Runs of this room", "E"), **room1), [{"labels": '{run_id="aaaaaaaa"}', "value": 3}]),
    rows(prep(expr("agent-identity", "Spend by model"), **alice), by_model(("m1", 5), ("m2", 4))),
    rows(prep(expr("agent-identity", "Spend by model"), **bob), by_model(("m1", 1))),
    rows(prep(expr("agent-identity", "Tokens by model"), **alice), by_model(("m1", 2100000), ("m2", 600000))),
    rows(prep(expr("agent-identity", "Tokens by model"), **bob), by_model(("m1", 500000))),
    rows(prep(expr("agent-identity", "Runs", "G"), **alice), run_model(("aaaaaaaa", "m1", 1100000), ("ffffffff", "m1", 1000000), ("ffffffff", "m2", 600000))),
    rows(prep(expr("agent-run", "Models"), run="ffffffff"), by_model(("m1", 1000000), ("m2", 600000))),
    rows(prep(expr("agent-run", "Cost by model"), run="ffffffff"), by_model(("m1", 2), ("m2", 4))),
    rows(prep(expr("agent-run", "Cost (USD)"), run="ffffffff"), [{"value": 6}]),
    rows(prep(expr("agent-room", "Runs of this room", "H"), room="room4"), run_model(("ffffffff", "m1", 1000000), ("ffffffff", "m2", 600000))),
    rows(prep(expr("agent-factory", "Spend by model and principal")),
         [{"labels": '{gen_ai_request_model="m1", principal="github:alice"}', "value": 5}, {"labels": '{gen_ai_request_model="m2", principal="github:alice"}', "value": 4},
          {"labels": '{gen_ai_request_model="m1", principal="github:bob"}', "value": 1}]),
    rows(prep(expr("agent-gateway", "Broker tools: error ratio, by tool")),
         [{"labels": '{server="run", tool="room_post"}', "value": 0.1}, {"labels": '{server="human", tool="task"}', "value": 0}]),
    rows(prep(expr("agent-room", "MCP calls by people, by tool")), [{"labels": '{tool="task", outcome="ok"}', "value": 145}]),
    rows(prep(expr("agents-overview", "PRs merged")), [{"value": 7}]),
    # a run's error ratio counts the call its series was born with: one call, one error, 1
    rows(prep(expr("agent-run", "Error rate"), run="gggggggg"), [{"value": 1}]),
    # a run's tokens per interval count the call its series was born with: 1.1M in the first window
    rows(prep(expr("agent-run", "Tokens in / out"), run="aaaaaaaa"),
         [{"labels": '{gen_ai_token_type="input"}', "value": 1000000}, {"labels": '{gen_ai_token_type="output"}', "value": 100000}], "2m"),
    rows(prep(expr("agents-overview", "PRs reverted")), []),
    rows(prep(expr("agents-overview", "PRs opened")), [{"value": 7}]),
    rows(prep(expr("agent-factory", "Reverted after auto-merge (SC-11: ≤ 5 %)")), [{"value": 0}]),
    # two named classes paused, in two repositories; the unnamed class is not counted
    rows(prep(expr("agent-factory", "Classes paused")), [{"value": 2}]),
]}, {"interval": "1m", "input_series": [{"series": 'maku_factory_pr_outcomes_total{outcome="human_merged"}', "values": "0 1x30"}], "promql_expr_test": [
    rows(prep(expr("agent-factory", "Reverted after auto-merge (SC-11: ≤ 5 %)")), [{"value": 0}]),
]}]

# The fleet's day against the gateway: a run born inside the day counts from its first priced call;
# an older run counts only the day's increase, here none: its 5 USD were spent the day before.
tests.append({"interval": "1h", "input_series": [
    cost("newrun01", "m1", "_x30 2 3x10"),
    cost("oldrun01", "m1", "5x45"),
], "promql_expr_test": [
    rows(prep(expr("agent-factory", "Spend per UTC day: ledger vs gateway", "B")), [{"value": 3}], "40h"),
]})

# The workflow panels (WR5) read seven days of series recorded once per ended task: a stage's
# dollars, the harness split of run cost, and the task's share of its card's ceiling (0.4: the
# median interpolates inside the (0.35, 0.5] bucket).
WR5 = 'repository="o/a", class="docs"'
tests.append({"interval": "1h", "input_series": [
    {"series": 'maku_factory_stage_cost_usd_sum{%s, stage="implement"}' % WR5, "values": "0 3x100"},
    {"series": 'maku_factory_stage_cost_usd_sum{%s, stage="review"}' % WR5, "values": "0 0.5x100"},
    {"series": 'maku_factory_run_cost_usd_sum{harness="opencode", role="implementer", tier="standard", cohort="treatment", profile="standard"}', "values": "0 2x100"},
    {"series": 'maku_factory_run_cost_usd_sum{harness="openhands", role="implementer", tier="standard", cohort="control", profile="standard"}', "values": "0 1x100"},
] + [{"series": 'maku_factory_ceiling_use_ratio_bucket{%s, stage_count="3", le="%s"}' % (WR5, le), "values": "0 %dx100" % (0 if float(le) < 0.4 else 1)}
     for le in ("0.05", "0.1", "0.2", "0.35", "0.5", "0.75", "1", "1.25", "1.5", "+Inf")], "promql_expr_test": [
    rows(prep(expr("agent-factory", "Cost by stage (7 d)")), [{"labels": '{stage="implement"}', "value": 3}, {"labels": '{stage="review"}', "value": 0.5}], "100h"),
    rows(prep(expr("agent-factory", "Cost by harness and role (7 d)")),
         [{"labels": '{harness="opencode", role="implementer"}', "value": 2}, {"labels": '{harness="openhands", role="implementer"}', "value": 1}], "100h"),
    rows(prep(expr("agent-factory", "Ceiling use, p50 and p90 (7 d)")), [{"value": 0.425}], "100h"),
]})

# The identity page (cloud-native-ref's test-agent-identity-queries.sh), two principals at once.
A, B, F = "github:alice", "github:bob", "system:factory"
X = 'namespace="maku", pod="agent-factory-0"'


def q(title, ref, principal):
    return prep(expr("agent-identity", title, ref), principal=principal)


def icharge(principal, run, task, room):
    labels = f'{X}, run="{run}", principal="{principal}"' + (f', task="{task}"' if task else "") + (f', room="{room}"' if room else "")
    return "maku_factory_run_charge_info{" + labels + "}"


def itok(run, kind):
    return f'agentgateway_gen_ai_client_token_usage_sum{{{GW}, ar_agent="{SUBJECT}{run}", gen_ai_request_model="glm-5.3", gen_ai_token_type="{kind}"}}'


tests += [
    {"interval": "1m", "input_series": [
        {"series": f'maku_factory_charged_usd_total{{{X}, principal="{A}", kind="task"}}', "values": "0 2x50"},
        {"series": f'maku_factory_charged_usd_total{{{X}, principal="{A}", kind="room"}}', "values": "0 0.5x50"},
        {"series": f'maku_factory_charged_usd_total{{{X}, principal="{B}", kind="room"}}', "values": "0 1x50"},
        {"series": f'maku_factory_budget_spent_usd{{{X}, principal="{A}"}}', "values": "0 2.5x50"},
        {"series": f'maku_factory_budget_spent_usd{{{X}, principal="{B}"}}', "values": "0 1x50"},
        {"series": f'maku_factory_budget_spent_usd{{{X}, principal="{F}"}}', "values": "0 3.5x50"},
    ], "promql_expr_test": [
        rows(q("Spend in the range", "A", A), [{"value": 2.5}], "50m"),
        rows(f'{q("Spend in the range", "A", A)} + {q("Spend in the range", "A", B)}', [{"value": 3.5}], "50m"),
        rows(q("The fleet's day", "A", A), [{"value": 3.5}], "50m"),
        rows(q("The fleet's day", "C", A), [{"value": 2.5 / 3.5}], "50m"),
    ]},
    # Spend per day: a 1d step at UTC midnight reads the day that begins there (offset -1d); promtool
    # cannot read ahead, so the test evaluates the unshifted query a day later.
    {"interval": "1h", "input_series": [
        {"series": f'maku_factory_charged_usd_total{{{X}, principal="{A}", kind="task"}}', "values": "_ 0+0.5x30"},
    ], "promql_expr_test": [
        rows(q("Spend per day", "A", A).replace(" offset -1d", ""), [{"labels": '{kind="task"}', "value": 11.5}], "24h"),
        rows(q("Spend per day", "A", B).replace(" offset -1d", ""), [], "24h"),
        rows(q("Spend per day", "A", A).replace(" offset -1d", ""), [], "0m"),
    ]},
    # Tokens: alice's run reads 1050 input with 900 cache reads; a fleet run's tokens are not hers.
    {"interval": "1m", "input_series": [
        {"series": itok("aaaaaaaa", "input"), "values": "1050x50"},
        {"series": itok("aaaaaaaa", "input_cache_read"), "values": "900x50"},
        {"series": itok("aaaaaaaa", "output"), "values": "10x50"},
        {"series": itok("cccccccc", "input"), "values": "5000x50"},
        {"series": itok("cccccccc", "input_cache_read"), "values": "100x50"},
        {"series": icharge(A, "aaaaaaaa", "3buqdlot", "3buqdlot"), "values": "1x50"},
        {"series": icharge(F, "cccccccc", "4buqdlot", "4buqdlot"), "values": "1x50"},
    ], "promql_expr_test": [
        rows(q("Cache-read share", "A", A), [{"value": 900 / 1050}], "50m"),
        rows(q("Cache-read share", "A", B), [], "50m"),
        rows(q("Tokens by type", "A", A), [{"labels": '{gen_ai_token_type="input"}', "value": 1050},
                                           {"labels": '{gen_ai_token_type="input_cache_read"}', "value": 900},
                                           {"labels": '{gen_ai_token_type="output"}', "value": 10}], "50m"),
    ]},
    {"interval": "1m", "input_series": [
        {"series": icharge(A, "aaaaaaaa", "3buqdlot", "3buqdlot"), "values": "1x20"},
        {"series": icharge(A, "bbbbbbbb", "3buqdlot", "3buqdlot"), "values": "_x20 1x20"},
        {"series": icharge(A, "cccccccc", "3buqdlot", "4buqdlot"), "values": "_x40 1x10"},
        {"series": icharge(B, "dddddddd", "", "5buqdlot"), "values": "1x50"},
    ], "promql_expr_test": [
        rows(q("Runs · rooms · tasks", "A", A), [{"value": 3}], "50m"),
        rows(q("Runs · rooms · tasks", "B", A), [{"value": 2}], "50m"),
        rows(q("Runs · rooms · tasks", "C", A), [{"value": 1}], "50m"),
        rows(q("Runs · rooms · tasks", "A", B), [{"value": 1}], "50m"),
        rows(q("Runs · rooms · tasks", "C", B), [], "50m"),
    ]},
    {"interval": "1m", "input_series": [
        {"series": f'maku_factory_charged_usd_total{{{X}, principal="{A}", kind="task"}}', "values": "0 3x50"},
        {"series": f'maku_factory_charged_usd_total{{{X}, principal="{A}", kind="room"}}', "values": "0 7x50"},
        {"series": f'maku_factory_charged_usd_total{{{X}, principal="{B}", kind="task"}}', "values": "0 4x50"},
    ] + [
        {"series": f'maku_factory_pr_outcomes_total{{{X}, principal="{who}", class="review", outcome="{o}", repository="o/r"}}', "values": "0 1x50"}
        for who, o in ((A, "auto_merged"), (A, "human_merged"), (A, "reverted"), (B, "human_merged"))
    ] + [
        {"series": f'maku_factory_pr_outcomes_total{{{X}, principal="{A}", class="docs", outcome="auto_merged", repository="o/r"}}', "values": "0 1x50"},
    ], "promql_expr_test": [
        rows(q("Cost per accepted PR", "A", A), [], "50m"),
        rows(q("Cost per accepted PR", "B", A), [{"value": 2}], "50m"),
        rows(q("Cost per accepted PR", "A", B), [], "50m"),
        rows(q("Cost per accepted PR", "B", B), [{"value": 1}], "50m"),
    ]},
    {"interval": "1m", "input_series": [
        {"series": f'maku_factory_charged_usd_total{{{X}, principal="{A}", kind="task"}}', "values": "0 3x50"},
    ] + [
        {"series": f'maku_factory_pr_outcomes_total{{{X}, principal="{A}", class="review", outcome="{o}", repository="o/r"}}', "values": "0 " + str(n) + "x50"}
        for o, n in (("auto_merged", 2), ("human_merged", 1), ("approved_merged", 1), ("reverted", 1))
    ], "promql_expr_test": [
        rows(q("Cost per accepted PR", "A", A), [{"value": 1}], "50m"),
        rows(q("Cost per accepted PR", "B", A), [{"value": 3}], "50m"),
    ]},
]

# Upkeep routines dashboard (upkeep-routines.json): all 6 panels.
UPKEEP_SERIES = [
    # dead-code: 1 accepted, 1 closed, 1 no_op; total USD = 2.0 + 1.0 + 0.5 = 3.5 -> merge rate 0.5, $/merged 3.5
    {"series": 'maku_factory_routine_runs_total{repository="o/a", routine="dead-code", outcome="accepted"}', "values": "0 1x30"},
    {"series": 'maku_factory_routine_runs_total{repository="o/a", routine="dead-code", outcome="closed"}', "values": "0 1x30"},
    {"series": 'maku_factory_routine_runs_total{repository="o/a", routine="dead-code", outcome="no_op"}', "values": "0 1x30"},
    {"series": 'maku_factory_routine_usd_total{repository="o/a", routine="dead-code", outcome="accepted"}', "values": "0 2x30"},
    {"series": 'maku_factory_routine_usd_total{repository="o/a", routine="dead-code", outcome="closed"}', "values": "0 1x30"},
    {"series": 'maku_factory_routine_usd_total{repository="o/a", routine="dead-code", outcome="no_op"}', "values": "0 0.5x30"},
    # doc-drift: 2 closed, 0 accepted -> merge rate 0 (not dropped!), no $/merged PR
    {"series": 'maku_factory_routine_runs_total{repository="o/a", routine="doc-drift", outcome="closed"}', "values": "0 2x30"},
    {"series": 'maku_factory_routine_usd_total{repository="o/a", routine="doc-drift", outcome="closed"}', "values": "0 1.2x30"},
    # skips, daily upkeep budget, paused
    {"series": 'maku_factory_routine_skips_total{repository="o/a", routine="dead-code", reason="upkeep_budget"}', "values": "0 3x30"},
    {"series": 'maku_factory_routine_skips_total{repository="o/a", routine="doc-drift", reason="cooldown"}', "values": "0 1x30"},
    {"series": 'maku_factory_budget_spent_usd{principal="system:upkeep", pod="agent-factory-0"}', "values": "4.7x30"},
    {"series": 'maku_factory_budget_cap_usd{principal="system:upkeep", pod="agent-factory-0"}', "values": "10x30"},
    {"series": 'maku_factory_routine_paused{repository="o/a", routine="doc-drift", pod="agent-factory-0"}', "values": "1x30"},
    {"series": 'maku_factory_routine_paused{repository="o/a", routine="dead-code", pod="agent-factory-0"}', "values": "0x30"},
]
tests.append({
    "interval": "1m",
    "input_series": UPKEEP_SERIES,
    "promql_expr_test": [
        rows(prep(expr("upkeep-routines", "Merge rate by routine"), rng="30m"), [
            {"labels": '{repository="o/a", routine="dead-code"}', "value": 0.5},
            {"labels": '{repository="o/a", routine="doc-drift"}', "value": 0},
        ], "29m"),
        rows(prep(expr("upkeep-routines", "$/merged PR by routine"), rng="30m"), [
            {"labels": '{repository="o/a", routine="dead-code"}', "value": 3.5},
        ], "29m"),
        rows(prep(expr("upkeep-routines", "Outcomes & NoOp share", "A")), [
            {"labels": '{outcome="accepted"}', "value": 1},
            {"labels": '{outcome="closed"}', "value": 3},
            {"labels": '{outcome="no_op"}', "value": 1},
        ], "29m"),
        rows(prep(expr("upkeep-routines", "Outcomes & NoOp share", "B")), [
            {"value": 0.2},
        ], "29m"),
        rows(prep(expr("upkeep-routines", "Skips by reason")), [
            {"labels": '{reason="upkeep_budget"}', "value": 3},
            {"labels": '{reason="cooldown"}', "value": 1},
        ], "29m"),
        rows(prep(expr("upkeep-routines", "Upkeep daily USD vs cap", "A")), [{"value": 4.7}], "29m"),
        rows(prep(expr("upkeep-routines", "Upkeep daily USD vs cap", "B")), [{"value": 10}], "29m"),
        rows(prep(expr("upkeep-routines", "Paused routines")), [
            {"labels": '{repository="o/a", routine="doc-drift"}', "value": 1},
        ], "29m"),
    ],
})

# Multiplayer broker and Slack v6 panels (agent-room.json and agent-factory.json).
tests.append({
    "interval": "1m",
    "input_series": [
        {"series": 'maku_rooms_team_comments_total{via="web", outcome="accepted"}', "values": "0 3x30"},
        {"series": 'maku_rooms_team_comments_total{via="slack", outcome="restricted"}', "values": "0 1x30"},
        {"series": 'maku_rooms_subscriptions_total{target="room", action="follow"}', "values": "0 4x30"},
        {"series": 'maku_rooms_subscriptions_total{target="project", action="follow"}', "values": "0 2x30"},
        {"series": 'maku_rooms_mentions_total{via="web", outcome="recorded"}', "values": "0 5x30"},
        {"series": 'maku_rooms_mentions_total{via="web", outcome="read"}', "values": "0 5x30"},
        {"series": 'maku_slack_feed_threads_total{mode="all", outcome="opened"}', "values": "0 6x30"},
        {"series": 'maku_slack_feed_threads_total{mode="quiet", outcome="updated"}', "values": "0 2x30"},
        {"series": 'maku_slack_modal_submissions_total{action="answer", outcome="ok"}', "values": "0 3x30"},
        {"series": 'maku_slack_modal_submissions_total{action="queue", outcome="refused"}', "values": "0 1x30"},
        {"series": 'maku_slack_project_cards_total{outcome="opened"}', "values": "0 2x30"},
        {"series": 'maku_slack_project_cards_total{outcome="updated"}', "values": "0 7x30"},
    ],
    "promql_expr_test": [
        rows(prep(expr("agent-room", "Team comments, by surface and outcome"), rng="30m"), [
            {"labels": '{via="web", outcome="accepted"}', "value": 3},
            {"labels": '{via="slack", outcome="restricted"}', "value": 1},
        ], "4m"),
        rows(prep(expr("agent-room", "Subscriptions, by target and action"), rng="30m"), [
            {"labels": '{target="room", action="follow"}', "value": 4},
            {"labels": '{target="project", action="follow"}', "value": 2},
        ], "4m"),
        rows(prep(expr("agent-room", "Team mentions, by surface and outcome"), rng="30m"), [
            {"labels": '{via="web", outcome="recorded"}', "value": 5},
            {"labels": '{via="web", outcome="read"}', "value": 5},
        ], "4m"),
        rows(prep(expr("agent-factory", "Slack feed threads, by mode and outcome"), rng="30m"), [
            {"labels": '{mode="all", outcome="opened"}', "value": 6},
            {"labels": '{mode="quiet", outcome="updated"}', "value": 2},
        ], "4m"),
        rows(prep(expr("agent-factory", "Slack modal submissions, by action and outcome"), rng="30m"), [
            {"labels": '{action="answer", outcome="ok"}', "value": 3},
            {"labels": '{action="queue", outcome="refused"}', "value": 1},
        ], "4m"),
        rows(prep(expr("agent-factory", "Slack Project cards, by outcome"), rng="30m"), [
            {"labels": '{outcome="opened"}', "value": 2},
            {"labels": '{outcome="updated"}', "value": 7},
        ], "4m"),
    ],
})
open(os.path.join(out, "rules.yaml"), "w").write("groups: []\n")
yaml.safe_dump({"rule_files": ["recording.yaml"], "evaluation_interval": "1m", "tests": tests},
               open(os.path.join(out, "queries.test.yaml"), "w"), sort_keys=False, width=100000)

# 3. The identity page (test-agent-identity-dashboard.py): one principal at a time, never ranked;
# counters read with increase(), a run's gateway series with max_over_time (born at its first call).
b = boards["agent-identity"]
variables = {v["name"]: v for v in b.get("templating", {}).get("list", [])}
var = variables.get("principal", {})
if not (b.get("uid") == "agent-identity" and b.get("timezone") == "utc"):
    errors.append("agent-identity: uid agent-identity, in UTC (the ledger's day)")
if var.get("query") != "label_values(maku_factory_charged_usd_total, principal)" or var.get("multi") is not False or var.get("includeAll") is not False:
    errors.append("agent-identity: principal comes from the charged counter, single-valued, without All")
if set(variables) != {"datasource", "principal"}:
    errors.append(f"agent-identity: no other variable: {sorted(variables)}")
RANKS = re.compile(r"\b(by|without)\s*\([^)]*\bprincipal\b|\b(topk|bottomk|sort|sort_desc|limitk)\s*\(")
COUNTERS = ("maku_factory_charged_usd_total", "maku_factory_prs_opened_total", "maku_factory_pr_outcomes_total",
            "maku_factory_admission_refusals_total", "maku_factory_run_revocations_total",
            "maku_factory_human_wait_seconds_total", "maku_factory_max_cost_usd_total")
PER_RUN = ("agentgateway_gen_ai_client_token_usage_sum", "maku:run_charge_usd")
for p in flat(b["panels"]):
    if p.get("type") in ("row", "text"):
        continue
    title = p["title"]
    if (p.get("datasource") or {}).get("type") != "prometheus":
        errors.append(f"agent-identity {title}: Prometheus only")
    for t in p.get("targets", []):
        e = t.get("expr", "")
        where = f"agent-identity {title} {t['refId']}"
        if RANKS.search(e):
            errors.append(f"{where}: groups, sorts or ranks by principal")
        if 'principal="${principal}"' not in e and not (title == "The fleet's day" and 'principal="system:factory"' in e):
            errors.append(f"{where}: filters on the page's principal")
        if re.search(r"\b(rate|irate)\(", e):
            errors.append(f"{where}: a range total, never a rate")
        for s in COUNTERS:
            for m in re.finditer(re.escape(s), e):
                if not e[:m.start()].rstrip().endswith("increase("):
                    errors.append(f"{where}: {s} is read through increase()")
        for s in PER_RUN:
            for m in re.finditer(re.escape(s), e):
                if not e[:m.start()].rstrip().endswith("max_over_time("):
                    errors.append(f"{where}: {s} is read through max_over_time(), from its first sample")
links = json.dumps(next((p for p in flat(b["panels"]) if p.get("title") == "Runs"), {}).get("fieldConfig", {}))
if "/d/agent-run/agent-run?var-run=${__value.text}" not in links:
    errors.append("agent-identity Runs: a run_id opens its Agent run page")
factory_runs = json.dumps(next((p for p in flat(boards["agent-factory"]["panels"]) if p.get("id") == 61 and p.get("title") == "Runs"), {}).get("fieldConfig", {}))
if "/d/agent-identity/agent-identity?var-principal=${__value.text}" not in factory_runs:
    errors.append("agent-factory Runs: a payer opens its Spend page")

# No collapsed row is left without panels (its logs or traces panels gone).
for uid, bd in boards.items():
    for p in flat(bd.get("panels", [])):
        if p.get("type") == "row" and p.get("collapsed") and not p.get("panels"):
            errors.append(f"{uid}: the collapsed row {p.get('title')!r} holds no panel")

# Every agentgateway_* selector is scoped to a gateway's job and to the gateway's namespace, which
# may differ from the release's (monitoring.gateway.namespace).
for uid, bd in boards.items():
    for p in flat(bd.get("panels", [])):
        for t in p.get("targets", []):
            for m in re.finditer(r"(agentgateway_[a-z_]+)\{((?:[^{}]|\$\{[^}]*\})*)\}", t.get("expr", "") if prom(p) else ""):
                job = 'job=~"${gateway:regex}"' if uid == "agent-gateway" else 'job="model-gateway"'
                if job not in m.group(2) or 'namespace="gateway-ns"' not in m.group(2):
                    errors.append(f"{uid} {p.get('title')} {t['refId']}: {m.group(1)} without {job} and the gateway's namespace")

OPTIONAL = {
    "Steps": "agent-run", "Distinct steps": "agent-run", "Model calls through the gateway": "agent-run",
    "MCP calls": "agent-run", "Errors": "agent-run", "Step log": "agent-run", "Run traces": "agent-run",
    "Budgets: reference tokens counted": "agent-gateway", "Budgets: over the limit": "agent-gateway",
    "Access log: 4xx and 5xx": "agent-gateway",
    "Trace pipeline": "agent-gateway",
}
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

TITLED_WINDOW = re.compile(r"\b(7 d|per day|per UTC day|per hour)\b")
FIXED_BY_CONTRACT = {"Model provider refusals"}
RANGE = re.compile(r"\b(rate|irate|increase)\(\s*[a-zA-Z_:][a-zA-Z0-9_:]*(?:\{(?:[^{}]|\$\{[^}]*\})*\})?\[([^\]]+)\]")
for uid, bd in boards.items():
    for p in flat(bd.get("panels", [])):
        title = p.get("title", "")
        if p.get("type") in ("timeseries", "bargauge") and not ((p.get("fieldConfig") or {}).get("defaults") or {}).get("unit"):
            errors.append(f"{uid} {title}: no unit")
        if p.get("type") != "timeseries" or not prom(p):
            continue
        for t in p.get("targets", []):
            for fn, rng in RANGE.findall(t.get("expr", "")):
                if rng in ("$__rate_interval", "$__range"):
                    continue
                if fn == "increase" and (TITLED_WINDOW.search(title) or title in FIXED_BY_CONTRACT):
                    continue
                errors.append(f"{uid} {title} {t['refId']}: {fn}() over [{rng}], not $__rate_interval")

for p in flat(boards["agent-gateway"]["panels"]):
    for t in p.get("targets", []):
        e = t.get("expr", "")
        if prom(p) and p.get("type") != "stat" and "agentgateway_" in e and not re.search(r"\bby \([^)]*\bjob\b", e):
            errors.append(f"agent-gateway {p.get('title')} {t['refId']}: not split by gateway (job)")

# No dashboard reads a run's gateway series with a bare increase(): it would drop the first call.
BORN = PER_RUN + ("agentgateway_gen_ai_server_request_duration_count",)
for uid, bd in boards.items():
    for p in flat(bd.get("panels", [])):
        for t in p.get("targets", []):
            for s in BORN:
                e = t.get("expr", "")
                if re.search(r"increase\(\s*" + re.escape(s) + r"[\{\[]", e) and not re.search(r"unless\s+" + re.escape(s) + r"(?:\{(?:[^{}]|\$\{[^}]*\})*\})?\s+offset", e):
                    errors.append(f"{uid} {p.get('title')} {t['refId']}: {s} per run read with increase(), which drops its first sample")

# A panel for every alert: each dashboard annotation names a dashboard and panel that exist.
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

# Three linked levels. Each restructuring task removes its pending check.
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


if set(boards) != set(LEVELS):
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

for uid in ("agents-overview", "agent-gateway"):
    row = boards[uid]["panels"][0]
    if row.get("type") != "row" or row.get("title") != "Golden signals":
        errors.append(f"{uid}: the first panel is the row 'Golden signals'")
    got = [p.get("title") for p in boards[uid]["panels"][1:7]]
    if got != GOLDEN:
        errors.append(f"{uid}: golden signals {got}, want {GOLDEN}")

used = " ".join(t.get("expr", "") for _, t in targets("agent-gateway"))
for metric in ("agentgateway_mcp_requests_total", "maku_mcp_calls_total", "maku_mcp_call_duration_seconds_bucket",
               "maku_mcp_waits_total", "maku_mcp_questions_total"):
    if metric not in used:
        errors.append(f"agent-gateway: the MCP section does not read {metric}")
for uid in boards:
    for p, t in targets(uid):
        if "maku_rooms_human_mcp_calls_total" in t.get("expr", ""):
            errors.append(f"{uid} {p.get('title')}: reads maku_rooms_human_mcp_calls_total, replaced by maku_mcp_calls_total")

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

for uid in boards:
    for p, t in targets(uid):
        if prom(p) and "histogram_quantile(" in t.get("expr", "") and "_duration" in t.get("expr", "") and p.get("type") == "timeseries" and t.get("exemplar") is not True:
            errors.append(f"{uid} {p.get('title')} {t['refId']}: a latency quantile without exemplars requested")

if errors:
    print("\n".join("FAIL: " + e for e in errors), file=sys.stderr)
    sys.exit(1)
print(f"{len(rules)} dashboard queries written for promtool")
