# A dollar cap in the laptop demo: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `task demo` stops a run at $1 and a task at $3 on a model whose price it knows, says so in its last message, and says "no dollar cap" aloud when it knows no price.

**Architecture:** The umbrella chart gains one demo-only template, a single-binary VictoriaMetrics that scrapes the model gateway, and `values-demo.yaml` points the factory's meter at it. `hack/demo/lib.sh` finds the model's price (environment, saved answer, `hack/demo/prices.yaml`, a question) and writes it in the two places that need it, with `runUSD` and `taskUSD` on every tier; the gateway's catalog takes the meter's prices by itself. The chart's test-only VictoriaMetrics goes away, and its two legs use the demo's.

**Tech Stack:** Bash 3.2 (macOS's), awk, jq; Helm 4 charts; Go 1.27 (stdlib `testing`); VictoriaMetrics v1.131.0, the image the chart's tests already pin; Hugo reader pages.

**Spec:** [`docs/superpowers/specs/2026-12-22-demo-dollar-cap-design.md`](../specs/2026-12-22-demo-dollar-cap-design.md), decisions D1 to D5. Reader pages never cite them.

**Depends on:** the issue form `.github/ISSUE_TEMPLATE/demo.yaml` ("I tried the demo"), created by the [public trust plan](2026-12-22-public-trust-plan.md), for one line of Task 6. If the form is not on `main` when PR 1 merges, leave out that line of `up.sh` and `*"issues/new?template=demo.yaml"` in its test, and add both back with the form. Nothing else waits. If the [chart rename](../specs/2026-12-22-finish-rename-design.md) lands first, read `charts/agent-factory` as `charts/maku` and `charts/maku` as `charts/maku-core`; object names and labels do not change there, so the template stays as it is.

**Two pull requests:**

| PR | Branch | Tasks | Merged when |
|---|---|---|---|
| 1 | `feat/demo-dollar-cap` | 1 to 8 | `task check` and Task 8's cluster legs pass, and Task 9 passes on its pre-release |
| 2 | `docs/demo-dollar-cap-quickstart` | 10 | Task 9 has passed **and** a release carries PR 1. The website deploys from `main`, while `task demo` on `main` installs the last release |

## Global Constraints

- TDD: the failing test first, then the least code that passes it. `go test` with `-race -count=1`; stdlib `testing` only.
- **Bash 3.2.** No `mapfile`, `declare -A`, `${v,,}` or `|&`; never expand a possibly empty array as `"${a[@]}"` under `set -u`. Numbers go through `awk` under `LC_ALL=C`: a French locale prints `0,06`.
- **`task demo` needs docker, helm, kubectl, curl and jq only.** `up.sh` and `lib.sh` never call `yq`; `lib_test.sh` may.
- No secret on a command line, in a log or in a test's output. `prices.yaml` and `answers.env`'s price line hold no secret.
- **Line numbers are as of `0249a9b3`.** Find a passage by its text. A diff here that no longer applies with `git apply` is applied by hand, hunk by hunk.
- One heavy command at a time, under a memory cap, and single Go packages while iterating: `systemd-run --user --scope -p MemoryMax=6G -p MemorySwapMax=0 -- <command>` on Linux. `task check` runs once per PR, alone.
- `task check` exits 0 before a PR (Docker running). Lint through `task lint`, never a bare `golangci-lint run`.
- Reader pages pass `task docs`: no design ids, links by `relref`, a tutorial at most 1,500 words.
- Commits and PRs in English, Conventional Commits, **no `Co-Authored-By` trailer and no "Generated with" line**.
- Never run a command with `HOME=...` or `env -i`.

---

## Verified before planning (read at `0249a9b3`)

| Question | Answer |
|---|---|
| Does the meter price by the served model or by the alias? | By the **served model**, when the query groups by `gen_ai_request_model` (`Meter.ByModel`, `internal/factory/config/config.go:1725`; `needsPrice`, `:1835-1847`; `internal/factory/meter/meter.go:246-268`). The demo's query does. One row, keyed by `MODEL_NAME`, prices every run |
| Are both aliases priced? | Yes: `agent-default` and `tier-light` both serve `MODEL_NAME` in the demo, so the one row covers them in the meter and in the gateway's catalog. The harness's rates are keyed by **alias**, so both are written there |
| What does a tier need besides `runUSD` and `taskUSD`? | `model`, `runTokens`, `taskTokens`, `runMinutes` (`config.go:2341-2366`), which the subchart's defaults already carry: a values file with only the two USD keys merges into them. Proven: the rendered `standard` tier keeps `runTokens: 1500000`. `taskUSD` must be at least `runUSD` |
| What does a meter need? | `url`, `query`, and a 429 source, `throttle.promQuery` here (`config.go:2275-2309`). Without a meter, any price or USD cap is refused under `demo: true` (`validateDemoMeter`, `:1807-1830`) |
| Which prices are accepted? | Above zero (`config.go:2368-2386`), keyed by a name matching `modelRE` (`:1718-1720`), which refuses capitals, `/` and `:` |
| Can the catalog and the meter share one source? | Yes, and they already do: `maku-gateway.modelCatalog.umbrellaPrices: true` builds the catalog from `maku-factory.config.meter.prices` (`charts/agent-factory/templates/gateway-catalog.yaml`) |
| Does the harness see those prices? | **No.** Its rates come from `maku.runController.model.gateway.prices.<alias>` only (`internal/runctl/pod.go:200-221`). Without them the harness neither warns at 80 % nor stops |
| Does gateway mode keep the provider key out of the run pod? | By the code, yes: the model volume is a projected ServiceAccount token (`internal/runctl/pod.go:504-525`), and the key is the Secret `demo-model` in the release namespace (`charts/agent-factory/templates/secrets.yaml:9-30`). Task 9 proves it on a running demo |
| What happens to a run when the store disappears? | `Meter.Tick` reports the read error, releases ended runs and returns (`meter.go:775-800`): **nothing is revoked** until the store is back. The gateway's own counters are not lost. See deviation 3 |
| When does the harness stop a run? | After the response that crosses the cap (`images/maku-harness/agent_run.py:1761-1815`), so a run can pass its cap by that response. The wrap-up goes at 80 % (`:121-124`) |
| Which NetworkPolicies stand in the way? | `NetworkPolicy/model-gateway` renders in the demo and closes 15020 unless `maku-gateway.metrics.allowFrom` names a peer (`charts/maku-gateway/templates/networkpolicy.yaml:60-64`) |
| Do price changes restart the components? | Yes: `checksum/config` is on the factory (`:15`), the run-controller (`charts/maku/templates/run-controller-deployment.yaml:18`) and the broker (`:30`) |
| Which chart does `task demo` install? | The local one, or the release's when the local charts changed since that release (`CHART_SOURCE`, `hack/demo/up.sh`, `install_chart`). So a new `lib.sh` can meet an old chart |
| What does the nightly do? | `demo-e2e.yaml:366-533` runs `task demo` without a terminal on the latest release. It gives no price, so it keeps exercising the unpriced path. Unchanged |

**Proven by running, in a scratch copy** (no cluster, no model call):

- The diffs and files below, read back from this page, apply to a clean export of `0249a9b3`.
- Tasks 4, 5 and 6 replayed from this page: `lib_test.sh` fails after each test step and passes after each code step, and `shellcheck -x hack/demo/*.sh` is clean.
- `tests/render.sh` passes with Task 2 alone and with Tasks 2 and 3; the regenerated golden is the same both times. `tests/schema.sh` passes. The priced demo config loads in the factory's own parser.
- The Go tests of Tasks 1 and 7 fail before the change and pass after it.
- The edited pages pass `hack/docs.sh`, the quickstart at 1,498 words.

**Not proven here:** anything on a cluster, the edits of `install.sh` and `intake.sh` beyond `bash -n` and `shellcheck` (Task 8), anything with a model (Task 9), Bash 3.2 and an awk other than gawk (Task 8 step 2), and the UI bundle rebuild (Task 7).

## Spec deviations (whole plan)

1. **D1, the scrape needs two network rules.** The gateway closes its metrics port, so `values-demo.yaml` admits the store. The store admits the factory alone: it also takes writes and deletes, and a run that reached it could change what the meter reads.
2. **D3, prices go in two values, not one.** The meter's row feeds the catalog, but the harness reads its own rates per alias. `lib.sh` writes both from the same variables.
3. **Failure case "the store dies": the token cap does not hold.** A run with a dollar cap and a price gets no token cap in the harness (`pod.go:211-221`). While the store is down, the harness's own dollar stop and the run's minutes hold; the meter revokes nothing. Task 9 checks it.
4. **Failure case "no usage": there is no text "cost not measured".** The room says "spend unpriced" or nothing (`web/src/summary.ts:297-308`), and the issue comment says that a run's usage was not read. With no usage reported, a token cap cannot count either: the run's minutes are what holds. No new text is added.
5. **D4 says "capped at", not "at most".** The cap is read after each response, so "at most" would be false by one response.
6. **`facts.finalSpend: true` in the demo.** Without it a finished room says "spend settling" for ever, and acceptance 2 asks for a cost.
7. **An older release gets no cap.** Its chart has no store and its factory refuses prices. `up.sh` checks the chart it will install, warns, and the last message says why.
8. **`modelRE` is widened** (Task 1). It refused names such as `deepseek/deepseek-chat` or `Qwen/Qwen3-Coder`, so those visitors could have had no cap.
9. **D2, prices are above zero, and the dearest rate wins.** The factory refuses a zero price: a free model is "tokens only". Where a provider has several rates, the list holds the dearest.
10. **D2, a saved price.** An accepted or typed price is kept for that host and model, and an accepted one is shown again when the list changes. `DEMO_MAX_USD` is **not** kept: after a trial at $0.02, a plain `task demo` is back to $1.
11. **"the run spent its token budget" becomes "the run spent its budget"** (Task 7). A run stopped at a dollar cap said "token", and acceptance 3 asks the room to say why it stopped.
12. **D4, one more line:** the last message links to the "I tried the demo" issue form of the public trust plan.
13. **The cap covers task runs.** The room page's optional "Find more" skill search calls the model from the broker, outside any run, and is not counted.

---

### Task 1: A price can be keyed by any provider's model name

**Files:**
- Modify: `internal/factory/config/config.go:1718-1720`, `internal/factory/fmetrics/fmetrics.go:123-124`
- Test: `internal/factory/config/prices_test.go`, `internal/factory/fmetrics/fmetrics_test.go`

**Interfaces:**
- Produces: `meter.prices` keys and the metrics' `model` label accept `^[A-Za-z0-9][A-Za-z0-9._:@/-]{0,127}$`. Task 4's `demo_price_model_ok` uses the same expression.

- [ ] **Step 1: Write the failing tests.** Append to `internal/factory/config/prices_test.go`:

```go
// A provider names its model as it likes: with an organisation, capitals or a tag. The price table keys
// it as the provider writes it, since that is the name the gateway's series carry.
func TestAPriceKeyIsTheProvidersModelName(t *testing.T) {
	byModel := strings.Replace(good, "  query:", "  query: 'sum by (ar_agent, gen_ai_request_model, gen_ai_token_type, pod) (x)' #", 1)
	if byModel == good {
		t.Fatal("the edit did not apply")
	}
	price := func(model string) string {
		return strings.Replace(byModel, "  logsURL:", "  prices: {"+model+": {input: 1, cacheRead: 1, output: 1}}\n  logsURL:", 1)
	}
	for _, model := range []string{"glm-5.3", "deepseek/deepseek-chat", "Qwen/Qwen3-Coder-480B-A35B-Instruct", "llama3:8b", "publishers/x/models/y@001"} {
		t.Run(model, func(t *testing.T) {
			if _, err := Parse([]byte(price("'" + model + "'"))); err != nil {
				t.Fatal(err)
			}
		})
	}
	for name, model := range map[string]string{
		"a space": "GLM 5", "a quote": `m"1`, "a leading slash": "/m", "129 characters": strings.Repeat("a", 129),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(price("'" + model + "'"))); err == nil || !strings.Contains(err.Error(), "is not a model name") {
				t.Fatalf("err %v, want it to refuse %q", err, model)
			}
		})
	}
}
```

Append to `internal/factory/fmetrics/fmetrics_test.go`:

```go
// A model named as its provider writes it is itself a label value, not other: the price table keys it so.
func TestAProvidersModelNameIsALabelValue(t *testing.T) {
	s, scrape := rig(t, fake.NewClientBuilder().WithScheme(scheme()).Build(), func() bool { return false })
	s.ModelUnpriced(t.Context(), "Qwen/Qwen3-Coder")
	want := `maku_factory_meter_unpriced_model_runs_total{model="Qwen/Qwen3-Coder"} 1`
	if body := scrape(); !strings.Contains(body, want+"\n") {
		t.Errorf("missing %s\n%s", want, body)
	}
}
```

- [ ] **Step 2: Run them; they fail**

```bash
go test -race -count=1 -run TestAPriceKeyIsTheProvidersModelName ./internal/factory/config/
go test -race -count=1 -run TestAProvidersModelNameIsALabelValue ./internal/factory/fmetrics/
```

Expected: `config: meter.prices: "deepseek/deepseek-chat" is not a model name` and three more like it; `missing maku_factory_meter_unpriced_model_runs_total{model="Qwen/Qwen3-Coder"} 1`, with `model="other"` in the body.

- [ ] **Step 3: Widen both expressions**

```diff
--- a/internal/factory/config/config.go
+++ b/internal/factory/config/config.go
@@ -1716,7 +1716,7 @@ func (c *Config) ReviewsOnly(template string) bool {
 }
 
-// modelRE is a model name as meter.prices keys it: a C5 logical name or the model a gateway
-// backend pins (glm-5.3, claude-opus-5-5).
-var modelRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
+// modelRE is a model name as meter.prices keys it: a C5 logical name or the model a gateway backend
+// pins, written as its provider writes it (glm-5.3, deepseek/deepseek-chat, Qwen/Qwen3-Coder, llama3:8b).
+var modelRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/-]{0,127}$`)
 
 // ByModel is true when the meter's query groups by gen_ai_request_model, the model that served
```

```diff
--- a/internal/factory/fmetrics/fmetrics.go
+++ b/internal/factory/fmetrics/fmetrics.go
@@ -121,6 +121,7 @@ func approvalReuseOutcomes() []string {
 var runRE = regexp.MustCompile(`^[a-z2-7]{8}$`)
 
-// modelRE bounds the model label to a backend's pinned model name (glm-5.3, claude-opus-5-5).
-var modelRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
+// modelRE bounds the model label to a backend's pinned model name, as meter.prices keys it (config's
+// modelRE): glm-5.3, deepseek/deepseek-chat, Qwen/Qwen3-Coder.
+var modelRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/-]{0,127}$`)
 
 // principalRE is a ledger key's shape (spend per identity SI5): a sponsored or system principal, a
```

- [ ] **Step 4: Run both packages; they pass.** The existing refusals (`'GLM 5'`, `"A Model"`) must still pass: a space is still refused.

```bash
go test -race -count=1 ./internal/factory/config/ ./internal/factory/fmetrics/
```

- [ ] **Step 5: Commit**

```bash
git add internal/factory/config internal/factory/fmetrics
git commit -m "feat(factory): price a model under the name its provider gives it"
```

---

### Task 2: The demo's usage store and its meter

**Files:**
- Create: `charts/agent-factory/templates/demo-metrics.yaml`
- Modify: `charts/agent-factory/templates/_helpers.tpl` (`afumbrella.seamGate`), `values.yaml`, `values-demo.yaml`, `values.schema.json`, `README.md`, `internal/install/schema/agent-factory.json` (generated), `website/content/docs/reference/config.md`
- Test: `charts/agent-factory/tests/render.sh`, `tests/schema.sh`, `tests/values-demo-secret.yaml`, `tests/golden/demo.yaml` (generated)

**Interfaces:**
- Produces: `demo.metrics.enabled` (boolean); Deployment, Service and NetworkPolicy `demo-metrics` in the release namespace, port 8428; the scrape job `model-gateway`; `maku-factory.config.meter` in `values-demo.yaml` with **no** prices. Tasks 3, 5 and 6 rely on these names, and on the template's path.

- [ ] **Step 1: Write the failing tests**

```diff
--- a/charts/agent-factory/tests/render.sh
+++ b/charts/agent-factory/tests/render.sh
@@ -195,2 +195,3 @@
 pbad 'maku.sandbox.unsafeAllowRunc: runs on the node'"'"'s own runtime are for the demo and kind only (D18), admitted by values-demo.yaml alone' "${prod[@]}" --set maku.sandbox.unsafeAllowRunc=true --set maku.sandbox.runtimeClassName=
+pbad 'demo.metrics.enabled: the laptop demo'"'"'s one-day usage store, admitted by values-demo.yaml alone; point maku-factory.config.meter at your own metrics backend (docs/observability.md)' "${prod[@]}" --set demo.metrics.enabled=true
 # values-demo.yaml without its marker is production: every demo-only setting it carries is listed
@@ -355,3 +356,3 @@
 ynone 'select(.kind == "Deployment" and .metadata.name == "agent-factory") | .spec.template.spec.volumes[] | select(.name == "merger")' 'apps.merger.mode factory: no merger volume (D12)'
-fq '(has("meter") | not) and (.api | has("humanIssuer") | not)' 'no meter, no human API keys'
+fq '((.meter.url // "") == "") and (.api | has("humanIssuer") | not)' 'model.mode secret: no meter, no human API keys'
 # The umbrella passes the overlap rollout through the factory's config, with no parallel value.
@@ -477,2 +478,12 @@
   { echo "FAIL: the gateway demo's factory config does not parse:" >&2; cat "$tmp/parse-gw.log" >&2; fail=1; }
+# The demo's usage store (demo.metrics): one VictoriaMetrics that scrapes the gateway's pods alone, which
+# the gateway's own NetworkPolicy admits on 15020 and which admits the factory alone, and a meter that
+# reads it. The demo's runs are priced once values add meter.prices (hack/demo/lib.sh).
+jkind Deployment 'select(.metadata.name == "demo-metrics") | .spec.template.spec | (.containers[0].image | test("^docker.io/victoriametrics/victoria-metrics:v[0-9.]+@sha256:[0-9a-f]{64}$")) and (.containers[0].args | index("-retentionPeriod=1d") != null) and .containers[0].resources.requests.memory == "64Mi" and .volumes[1].emptyDir.sizeLimit == "512Mi"' 'the demo renders its usage store, pinned, one day, on an emptyDir'
+ykind ConfigMap 'select(.metadata.name == "demo-metrics") | .data."scrape.yaml" | from_yaml | ((.scrape_configs | length) == 1 and .scrape_configs[0].job_name == "model-gateway" and (.scrape_configs[0].kubernetes_sd_configs[0].namespaces.names | join(",")) == "maku" and .scrape_configs[0].kubernetes_sd_configs[0].selectors[0].label == "gateway.networking.k8s.io/gateway-name=model-gateway")' 'the usage store scrapes the model gateway and nothing else'
+jkind NetworkPolicy 'select(.metadata.name == "model-gateway") | [.spec.ingress[] | select(.ports[0].port == 15020) | .from[0].podSelector.matchLabels."app.kubernetes.io/name"] == ["demo-metrics"]' 'the gateway admits the usage store on 15020'
+jkind NetworkPolicy 'select(.metadata.name == "demo-metrics") | (.spec.ingress | length == 1) and .spec.ingress[0].from[0].podSelector.matchLabels."app.kubernetes.io/name" == "agent-factory"' 'the usage store admits the factory alone'
+ykind ConfigMap 'select(.metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | (.meter.url == "http://demo-metrics.maku.svc.cluster.local:8428" and (.meter.query | test("gen_ai_request_model")) and (.meter.throttle.promQuery | length) > 0 and (.meter | has("prices") | not) and .facts.finalSpend == true)' 'the demo meters by served model, prices nothing by itself, and claims a final spend'
+none="$(helm template af . -n maku "${gwd[@]}" --set demo.metrics.enabled=false)" || { echo "FAIL: the demo without its usage store does not render" >&2; fail=1; none=''; }
+! yq -e 'select(.kind == "Deployment" and .metadata.name == "demo-metrics")' - <<<"$none" >/dev/null 2>&1 || { echo "FAIL: demo.metrics.enabled=false still renders the usage store" >&2; fail=1; }
 # The cluster-tools leg's generated provider values must satisfy the gateway schema.
@@ -686,3 +697,3 @@
 # admit the scraper (metrics.allowFrom), unless its mode is none
-bad 'monitoring.serviceMonitor.enabled with maku-gateway.networkPolicy.mode "kubernetes" needs maku-gateway.metrics.allowFrom: the scraper could not reach :15020' "${gwd[@]}" "${mon[@]}"
+bad 'monitoring.serviceMonitor.enabled with maku-gateway.networkPolicy.mode "kubernetes" needs maku-gateway.metrics.allowFrom: the scraper could not reach :15020' "${gwd[@]}" "${mon[@]}" --set-json 'maku-gateway.metrics.allowFrom=[]'
 out="$(helm template af . -n maku "${gwd[@]}" "${mon[@]}" --set maku-gateway.networkPolicy.mode=none)" || { echo "FAIL: monitoring with maku-gateway mode none does not render" >&2; fail=1; out=''; }
@@ -747,6 +758,6 @@
 # PR B2 (Task 22): maku-gateway.enabled adds maku-gateway, on the gateway's job and the runs' subject.
-# The gateway demo prices nothing and has no meter: no lookup to judge, no ledger to cross-check.
+# The gateway demo has a meter and prices nothing: no lookup to judge, no ledger to cross-check.
 out="$(helm template af . -n maku "${gwd[@]}" "${rule[@]}")"
 got="$(yq ea '[select(.kind == "PrometheusRule") | .spec.groups[] | select(.name == "maku-gateway") | .rules[] | (.alert // .record)] | join(" ")' - <<<"$out")"
-[[ $got == "AgentRouterMetricContractBroken AgentGateway5xxRatioHigh AgentGatewayModelErrorRatioHigh AgentGatewayUnauthorizedBurst AgentRunTokenSpendHigh AgentFleetTokenSpendHigh agent_run:cache_read_share:ratio15m AgentCacheReadZero AgentCacheReadShareLow AgentGatewayMCPErrorRatioHigh" ]] || { echo "FAIL: an unpriced gateway without a meter: the maku-gateway group holds '$got'" >&2; fail=1; }
+[[ $got == "AgentRouterMetricContractBroken AgentGateway5xxRatioHigh AgentGatewayModelErrorRatioHigh AgentGatewayUnauthorizedBurst AgentRunTokenSpendHigh AgentFleetTokenSpendHigh agent_run:cache_read_share:ratio15m AgentCacheReadZero AgentCacheReadShareLow AgentGatewayMCPErrorRatioHigh" ]] || { echo "FAIL: an unpriced gateway: the maku-gateway group holds '$got'" >&2; fail=1; }
 # the metering values price the catalog and give the factory a meter: the whole group
```

```diff
--- a/charts/agent-factory/tests/schema.sh
+++ b/charts/agent-factory/tests/schema.sh
@@ -27,4 +27,6 @@ rejects() {
 rejects 'an unknown top-level key' "additional properties 'postgress' not allowed" "${demo[@]}" --set postgress.storage=1Gi
 rejects 'profile, removed in v4 step 8' 'removed in v4 step 8: the defaults are production' "${demo[@]}" --set profile=demo
+rejects 'a demo.metrics.enabled that is not a boolean' 'got string, want boolean' "${demo[@]}" --set-string demo.metrics.enabled=yes
+rejects 'an unknown demo.metrics key' "additional properties 'retention' not allowed" "${demo[@]}" --set demo.metrics.retention=2d
 rejects 'tls.days 0' "minimum: got 0, want 1" "${demo[@]}" --set tls.days=0
 rejects 'a storage that is not a quantity' "does not match pattern" "${demo[@]}" --set postgres.storage=lots
```

- [ ] **Step 2: Run them; they fail**

```bash
bash charts/agent-factory/tests/schema.sh
bash charts/agent-factory/tests/render.sh
```

Expected from `render.sh`, among others: `FAIL: the demo renders its usage store, pinned, one day, on an emptyDir` and `at '/demo': additional properties 'metrics' not allowed`.

- [ ] **Step 3: Write the template**, `charts/agent-factory/templates/demo-metrics.yaml`:

```yaml
{{- include "afumbrella.gate" . -}}
{{- /* The laptop demo's usage store: a single-binary VictoriaMetrics that scrapes the model gateway's
pods, and nothing else, so the factory's meter can price a run. Without a meter the factory refuses a cap
in dollars. Demo only: production brings its own metrics backend, and the seam gate refuses this one
there. One day on an emptyDir: a restart loses the history, never the gateway's own counters. */ -}}
{{- $m := (.Values.demo | default dict).metrics | default dict -}}
{{- if and .Values.demoValues $m.enabled (index .Values "maku-gateway").enabled }}
{{- $ns := .Release.Namespace }}
apiVersion: v1
kind: ServiceAccount
metadata:
  name: demo-metrics
  namespace: {{ $ns }}
  labels: {{- include "afumbrella.labels" . | nindent 4 }}
---
# Pod discovery in the release namespace only: the gateway's replicas.
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: demo-metrics
  namespace: {{ $ns }}
  labels: {{- include "afumbrella.labels" . | nindent 4 }}
rules:
  - {apiGroups: [""], resources: [pods], verbs: [get, list, watch]}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: demo-metrics
  namespace: {{ $ns }}
  labels: {{- include "afumbrella.labels" . | nindent 4 }}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: Role, name: demo-metrics}
subjects: [{kind: ServiceAccount, name: demo-metrics, namespace: {{ $ns }}}]
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: demo-metrics
  namespace: {{ $ns }}
  labels: {{- include "afumbrella.labels" . | nindent 4 }}
data:
  scrape.yaml: |
    global: {scrape_interval: 5s}
    scrape_configs:
      - job_name: model-gateway
        kubernetes_sd_configs:
          - role: pod
            namespaces: {names: [{{ $ns }}]}
            selectors: [{role: pod, label: gateway.networking.k8s.io/gateway-name=model-gateway}]
        relabel_configs:
          # agentgateway's own names, never relabelled: the meter's query reads them.
          - source_labels: [__meta_kubernetes_pod_ip]
            target_label: __address__
            replacement: "$1:15020"
          - source_labels: [__meta_kubernetes_pod_name]
            target_label: pod
          # namespace, as a prometheus-operator PodMonitor sets it: the chart's rules select on it
          - source_labels: [__meta_kubernetes_namespace]
            target_label: namespace
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo-metrics
  namespace: {{ $ns }}
  labels: {{- include "afumbrella.labels" . | nindent 4 }}
    app.kubernetes.io/name: demo-metrics
spec:
  replicas: 1
  strategy: {type: Recreate}
  selector: {matchLabels: {app.kubernetes.io/name: demo-metrics}}
  template:
    metadata:
      labels: {{- include "afumbrella.labels" . | nindent 8 }}
        app.kubernetes.io/name: demo-metrics
    spec:
      serviceAccountName: demo-metrics
      securityContext: {runAsNonRoot: true, runAsUser: 65534, runAsGroup: 65534, fsGroup: 65534, seccompProfile: {type: RuntimeDefault}}
      containers:
        - name: victoria-metrics
          image: docker.io/victoriametrics/victoria-metrics:v1.131.0@sha256:97448e1cc7751c27d068dd8d1a1a2a3e0c1bd50c4a160d444eb0566716b20eb4
          args: [-promscrape.config=/etc/vm/scrape.yaml, -storageDataPath=/storage, -retentionPeriod=1d, -httpListenAddr=:8428]
          ports: [{name: http, containerPort: 8428}]
          readinessProbe: {httpGet: {path: /health, port: http}, periodSeconds: 5}
          livenessProbe: {httpGet: {path: /health, port: http}, periodSeconds: 10}
          resources:
            requests: {cpu: 50m, memory: 64Mi}
            limits: {memory: 256Mi}
          securityContext: {allowPrivilegeEscalation: false, readOnlyRootFilesystem: true, capabilities: {drop: [ALL]}}
          volumeMounts:
            - {name: scrape, mountPath: /etc/vm, readOnly: true}
            - {name: storage, mountPath: /storage}
      volumes:
        - {name: scrape, configMap: {name: demo-metrics}}
        - {name: storage, emptyDir: {sizeLimit: 512Mi}}
---
apiVersion: v1
kind: Service
metadata:
  name: demo-metrics
  namespace: {{ $ns }}
  labels: {{- include "afumbrella.labels" . | nindent 4 }}
spec:
  selector: {app.kubernetes.io/name: demo-metrics}
  ports: [{name: http, port: 8428, targetPort: http}]
---
# Ingress from the factory alone, where the CNI enforces NetworkPolicy (k3s, kind from v0.24): the store
# also takes writes and deletes, and a run that reached it could change what the meter reads.
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: demo-metrics
  namespace: {{ $ns }}
  labels: {{- include "afumbrella.labels" . | nindent 4 }}
spec:
  podSelector: {matchLabels: {app.kubernetes.io/name: demo-metrics}}
  policyTypes: [Ingress]
  ingress:
    - from: [{podSelector: {matchLabels: {app.kubernetes.io/name: agent-factory}}}]
      ports: [{port: 8428, protocol: TCP}]
{{- end }}
```

- [ ] **Step 4: Refuse it in production, and default it off**

```diff
--- a/charts/agent-factory/templates/_helpers.tpl
+++ b/charts/agent-factory/templates/_helpers.tpl
@@ -137,4 +137,7 @@ three Secret names are its schema's (minLength 1). */}}
 {{- end -}}
 {{- end -}}
+{{- if dig "metrics" "enabled" false (.Values.demo | default dict) -}}
+{{- $errs = append $errs "demo.metrics.enabled: the laptop demo's one-day usage store, admitted by values-demo.yaml alone; point maku-factory.config.meter at your own metrics backend (docs/observability.md)" -}}
+{{- end -}}
 {{- $pin := "^[A-Za-z0-9_.-]+@sha256:[0-9a-f]+$" -}}
 {{- $maku := .Values.maku | default dict -}}
```

```diff
--- a/charts/agent-factory/values.yaml
+++ b/charts/agent-factory/values.yaml
@@ -46,4 +46,11 @@ global:
       internal: maku-internal
 
+# The laptop demo's usage store (values-demo.yaml turns it on): one VictoriaMetrics pod that keeps the model
+# gateway's counters for a day. Production refuses it: point maku-factory.config.meter at your own metrics
+# backend (docs/observability.md).
+demo:
+  metrics:
+    enabled: false
+
 # The bundled single-replica Postgres (v5 DB1-DB4): off by default (production brings its own HA
 # Postgres 16+, docs/database.md).
```

```diff
--- a/charts/agent-factory/values.schema.json
+++ b/charts/agent-factory/values.schema.json
@@ -92,5 +92,5 @@
     },
     "demo": {
-      "description": "The two Secrets the demo needs, rendered by this chart unless an existing Secret is named.",
+      "description": "The two Secrets the demo needs, rendered by this chart unless an existing Secret is named, and its usage store.",
       "type": "object",
       "additionalProperties": false,
@@ -115,4 +115,12 @@
             "privateKey": {"type": "string"}
           }
+        },
+        "metrics": {
+          "description": "The laptop demo's usage store: a single-binary VictoriaMetrics that scrapes the model gateway, for maku-factory.config.meter. Demo only: refused without demoValues.",
+          "type": "object",
+          "additionalProperties": false,
+          "properties": {
+            "enabled": {"type": "boolean"}
+          }
         }
       }
```

- [ ] **Step 5: Turn it on in the demo, with a meter that reads it**

```diff
--- a/charts/agent-factory/values-demo.yaml
+++ b/charts/agent-factory/values-demo.yaml
@@ -40,4 +40,8 @@ demo:
     id: ""
     privateKey: ""
+  # The usage store: one VictoriaMetrics pod that scrapes the model gateway and nothing else, for one day
+  # (templates/demo-metrics.yaml). maku-factory.config.meter below reads it. It needs maku-gateway.
+  metrics:
+    enabled: true
 
 maku:
@@ -135,6 +139,5 @@ maku-factory:
       tokenFile: /var/run/secrets/agents/rooms/token
     # The same portable kind as maku.runs.
-    # The runs carry a gateway identity, so a meter can price them (GW10). The demo has no meter: set
-    # maku-factory.config.meter (url, query, throttle.promQuery and prices) to price runs.
+    # The runs carry a gateway identity, so the meter below can price them (GW10).
     runs:
       group: maku.ogenki.io
@@ -142,4 +145,15 @@ maku-factory:
       namePrefix: run-
       gatewayIdentity: true
+    # The meter reads the model gateway's token counters from the demo's own store (demo.metrics). It has
+    # no prices here, since the model is yours: runs are then held to their token caps. For caps in
+    # dollars, task demo adds meter.prices.<served model>, each tier's runUSD and taskUSD, and the same
+    # rates for the harness's own counter in maku.runController.model.gateway.prices.<alias>.
+    meter:
+      url: http://demo-metrics.{{ .Release.Namespace }}.svc.{{ .Values.clusterDomain }}:8428
+      query: 'sum by (ar_agent, gen_ai_request_model, gen_ai_token_type, pod) (agentgateway_gen_ai_client_token_usage_sum{ar_agent=~"system:serviceaccount:agents:run-.+"})'
+      throttle:
+        promQuery: 'sum by (ar_agent) (increase(agentgateway_requests_total{status="429", reason="RateLimit", ar_agent=~"system:serviceaccount:agents:run-.+"}[5m])) > 0'
+    # The room names a finished task's dollars once its last run has settled; off, it says "spend settling".
+    facts: {finalSpend: true}
     # One App: apps.merger.mode factory adds the merger's files, the factory's own.
     github:
@@ -206,4 +220,8 @@ maku-gateway:
   enabled: true
   replicas: 1
+  # The usage store's pod, in this namespace, scrapes the proxy on 15020: its NetworkPolicy is on here too.
+  metrics:
+    allowFrom:
+      - podSelector: {matchLabels: {app.kubernetes.io/name: demo-metrics}}
   identity:
     issuer: "" # this cluster's ServiceAccount issuer: required
```

The overlay without a gateway has nothing to meter. It blanks the meter rather than setting it to `null`: `afumbrella.factoryEgress` (`_helpers.tpl:821`) reads `meter.url` and fails on a null map.

```diff
--- a/charts/agent-factory/tests/values-demo-secret.yaml
+++ b/charts/agent-factory/tests/values-demo-secret.yaml
@@ -3,4 +3,8 @@
 # legs that prove something other than the model path (identity, expose, Slack) and by render.sh's
 # assertions about model.mode secret. Not shipped.
+# Without the gateway there is nothing to meter: no usage store and no meter either.
+demo:
+  metrics:
+    enabled: false
 maku:
   runController:
@@ -11,4 +15,5 @@ maku-factory:
     runs:
       gatewayIdentity: false
+    meter: {url: "", query: "", throttle: {promQuery: ""}}
 agentgateway:
   enabled: false
```

- [ ] **Step 6: Regenerate the copies, and read the golden's diff**

```bash
task install:schemas
UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh
git diff --stat charts/agent-factory/tests/golden internal/install/schema
```

Expected: `tests/golden/demo.yaml` gains the seven `demo-metrics` objects, the gateway policy's 15020 rule, `meter` and `facts` in the factory's config, and the config checksum changes. No production golden changes.

- [ ] **Step 7: Say it on the two reference pages**

```diff
--- a/charts/agent-factory/README.md
+++ b/charts/agent-factory/README.md
@@ -114,5 +114,7 @@ Runs call the gateway with `maku.runController.model.mode: gateway`, the maku ch
 `values-demo.yaml` keeps it: the demo runs through `maku-gateway`, the demo key becomes the
 provider's Secret `demo-model` in the release namespace, and no `agent-model` exists. The demo-only
-`secret`, which `maku.demoValues` admits, remains a switch. Gateway mode needs `maku-gateway.enabled` or
+`secret`, which `maku.demoValues` admits, remains a switch. `demo.metrics.enabled` (on in `values-demo.yaml`, refused
+without `demoValues: true`) adds a one-day VictoriaMetrics that scrapes only the gateway: the factory's meter
+reads it, so prices in `maku-factory.config.meter.prices` turn into caps in dollars. Gateway mode needs `maku-gateway.enabled` or
 an external `model.gateway.service`. The run controller's aliases, ports and audience prefix must match
 `maku-gateway`'s, or the render fails. The planner keeps its URL until the broker's
```

```diff
--- a/website/content/docs/reference/config.md
+++ b/website/content/docs/reference/config.md
@@ -114,6 +114,6 @@ On a pull request the factory posts the same check as the `maku/config` status (
 ## `demo`
 
-`demo: true` labels a factory on a laptop cluster: no OIDC issuer, no metrics backend, one
-GitHub App. The broker keeps TLS: the umbrella chart generates its CA. Absent, every rule is production's. Under `demo: true`, `Validate`
+`demo: true` labels a factory on a laptop cluster: no OIDC issuer, one GitHub App, and a meter only if
+you give it one (`task demo` does: a one-day store in the cluster). The broker keeps TLS: the umbrella chart generates its CA. Absent, every rule is production's. Under `demo: true`, `Validate`
 changes exactly this:
 
```

- [ ] **Step 8: Run the checks; they pass**

```bash
bash charts/agent-factory/tests/schema.sh    # agent-factory schema checks passed
bash charts/agent-factory/tests/render.sh    # agent-factory chart render checks passed
bash hack/docs.sh charts/agent-factory/README.md website/content/docs/reference/config.md
```

- [ ] **Step 9: Commit**

```bash
git add charts/agent-factory internal/install/schema website/content/docs/reference/config.md
git commit -m "feat(chart): give the laptop demo a one-day usage store and a meter"
```

---

### Task 3: The chart's tests use the demo's store

**Files:**
- Delete: `charts/agent-factory/tests/metrics-stub.yaml`
- Modify: `charts/agent-factory/tests/{metering-values.yaml,usd-values.yaml,install.sh,intake.sh}`, `taskfile.yaml` (`chart:metering:k3d`), `.github/workflows/demo-e2e.yaml` (a comment), `website/content/docs/install/gateway.md`
- Test: `charts/agent-factory/tests/render.sh`; the cluster legs run in Task 8

**Interfaces:**
- Consumes: Task 2's `deploy/demo-metrics`, its Service and the job `model-gateway`.
- Produces: `vmq QUERY` in `install.sh`, defined at "the usage store" step and used again by the metering leg.

- [ ] **Step 1: Change the render check first**

```diff
--- a/charts/agent-factory/tests/render.sh
+++ b/charts/agent-factory/tests/render.sh
@@ -503,4 +503,2 @@
   { echo "FAIL: the metering leg's factory config does not parse:" >&2; cat "$tmp/parse-m.log" >&2; fail=1; }
-grep -qE 'name: metrics' <<<"$(yq 'select(.kind == "NetworkPolicy" and .metadata.name == "model-gateway") | .spec.ingress[] | select(.ports[0].port == 15020)' - <<<"$mout")" ||
-  { echo "FAIL: the metering values do not admit the metrics namespace to the gateway's 15020" >&2; fail=1; }
 # The factory-level USD proof's values (intake.sh USD=1): gateway-mode runs on the stub provider, a
@@ -511,3 +509,3 @@
 yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml"' - <<<"$uout" >"$tmp/usd-config.yaml"
-yq -e '.runs.gatewayIdentity and .meter.url == "http://vmsingle.metrics.svc.cluster.local:8428" and .meter.prices."stub-default".input == 1000' "$tmp/usd-config.yaml" >/dev/null 2>&1 ||
+yq -e '.runs.gatewayIdentity and .meter.url == "http://demo-metrics.maku.svc.cluster.local:8428" and .meter.prices."stub-default".input == 1000' "$tmp/usd-config.yaml" >/dev/null 2>&1 ||
   { echo "FAIL: the USD proof's factory config lacks its identity, meter or prices" >&2; fail=1; }
```

- [ ] **Step 2: Run it; it fails**

```bash
bash charts/agent-factory/tests/render.sh
```

Expected: `FAIL: the USD proof's factory config lacks its identity, meter or prices`.

- [ ] **Step 3: Drop the second definition**

```bash
git rm charts/agent-factory/tests/metrics-stub.yaml
```

```diff
--- a/charts/agent-factory/tests/metering-values.yaml
+++ b/charts/agent-factory/tests/metering-values.yaml
@@ -1,14 +1,9 @@
-# The gateway demo's meter (plan v4 step 4, Task 17; GW10, GW12), layered on values-demo.yaml (its gateway,
-# step 7 R4) by install.sh's METERING leg and checked offline by render.sh. The meter
-# reads agentgateway's own series from the test-only VictoriaMetrics (metrics-stub.yaml), with no
-# relabel, and the gateway's 429s from the same place; the gateway's catalog takes these prices
+# Prices and a split for the gateway demo's meter (plan v4 step 4, Task 17; GW10, GW12), layered on
+# values-demo.yaml by install.sh's METERING leg and checked offline by render.sh. The meter itself, its
+# store and the gateway's scrape rule are values-demo.yaml's. The gateway's catalog takes these prices
 # (GW12). The echo provider serves echo-default, echo-light and echo-frontier.
 maku-factory:
   config:
     meter:
-      url: http://vmsingle.metrics.svc.cluster.local:8428
-      query: 'sum by (ar_agent, gen_ai_request_model, gen_ai_token_type, pod) (agentgateway_gen_ai_client_token_usage_sum{ar_agent=~"system:serviceaccount:agents:run-.+"})'
-      throttle:
-        promQuery: 'sum by (ar_agent) (increase(agentgateway_requests_total{status="429", reason="RateLimit", ar_agent=~"system:serviceaccount:agents:run-.+"}[5m])) > 0'
       prices:
         agent-default: {input: 1.00, cacheRead: 0.10, output: 2.00}
@@ -20,7 +15,2 @@ maku-factory:
     loops:
       standard: {scope: scoper, judge: tier-light, split: {maxChildren: 3}}
-maku-gateway:
-  # The VictoriaMetrics stub scrapes the gateway's pods on 15020 from its own namespace.
-  metrics:
-    allowFrom:
-      - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: metrics}}
```

```diff
--- a/charts/agent-factory/tests/usd-values.yaml
+++ b/charts/agent-factory/tests/usd-values.yaml
@@ -3,5 +3,5 @@
 # gateway with their own token (model.mode gateway, runs.gatewayIdentity), agentgateway prices each
 # call from its catalog, which takes meter.prices (GW12), and the factory's meter reads agentgateway's
-# token series from the test-only VictoriaMetrics (metrics-stub.yaml). intake.sh then holds the run's
+# token series from the demo's own store (values-demo.yaml's demo.metrics). intake.sh then holds the run's
 # settled USD in the factory's ledger against the gateway's cost counter for that run.
 demo:
@@ -23,8 +23,4 @@ maku-factory:
       gatewayIdentity: true
     meter:
-      url: http://vmsingle.metrics.svc.cluster.local:8428
-      query: 'sum by (ar_agent, gen_ai_request_model, gen_ai_token_type, pod) (agentgateway_gen_ai_client_token_usage_sum{ar_agent=~"system:serviceaccount:agents:run-.+"})'
-      throttle:
-        promQuery: 'sum by (ar_agent) (increase(agentgateway_requests_total{status="429", reason="RateLimit", ar_agent=~"system:serviceaccount:agents:run-.+"}[5m])) > 0'
       # USD per million tokens. The stub answers 1000 input and 100 output tokens a call
       # (hack/e2e-stub), so a call costs 1000 x 1000/1e6 + 100 x 2000/1e6 = 1.2 USD: large enough that
@@ -44,6 +40,2 @@ maku-gateway:
       agent-default: {provider: stub, model: stub-default}
       tier-light: {provider: stub, model: stub-light}
-  # The VictoriaMetrics stub scrapes the gateway's pods on 15020 from its own namespace.
-  metrics:
-    allowFrom:
-      - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: metrics}}
```

- [ ] **Step 4: Point the two cluster scripts at the demo's store.** Every leg of `install.sh`, on k3d and on kind, now also proves that the store starts and scrapes the gateway.

```diff
--- a/charts/agent-factory/tests/install.sh
+++ b/charts/agent-factory/tests/install.sh
@@ -26,7 +26,6 @@
 # its model through the gateway as its own ServiceAccount.
 # METERING=1 (with GATEWAY=1; task chart:metering:k3d) adds the metering proof (plan v4 step 4, Task 17):
-# tests/metering-values.yaml gives the factory a meter on a test-only VictoriaMetrics (tests/metrics-stub.yaml),
-# a PromQL throttle, runs.gatewayIdentity and a split on standard, and the config loads. The run's tokens
-# reach VictoriaMetrics under agentgateway's own names, labelled with its subject, and the meter's
+# tests/metering-values.yaml prices the demo's own meter and splits standard, and the config loads. The run's
+# tokens reach the demo's usage store under agentgateway's own names, labelled with its subject, and the meter's
 # parser prices that reply above zero (internal/factory/meter TestRecordedAgentgatewayReply).
 # EXTERNAL_DB=1 (k3d only; task chart:install:k3d:external-db) brings its own Postgres (v4 D9): a plain
@@ -422,8 +421,4 @@ EOF
       kubectl -n e2e rollout status deploy/e2e-stub --timeout=180s >/dev/null
     fi
-    if [[ -n $METERING ]]; then
-      step "the metering stub: a single-binary VictoriaMetrics scraping the gateway's pods"
-      kubectl apply -f charts/agent-factory/tests/metrics-stub.yaml >/dev/null
-    fi
   fi
   if [[ -n $EXTERNAL_DB ]]; then
@@ -489,4 +484,18 @@ init=$(kubectl -n "$NS" get pods -l app.kubernetes.io/name=room-broker -o jsonpa
 [[ "$init" == *Completed* ]] || die "the broker's migrate init container did not complete: '$init'"
 echo "ok: Postgres, broker (migrate init: $init) and run-controller are Ready"
+
+step "the usage store: Ready, and it scrapes the model gateway"
+# Two NetworkPolicies stand in between, on a CNI that enforces them: the store's, which admits the factory,
+# and the gateway's, which admits the store on 15020. The API server's proxy reads the store for the test.
+vmq() { kubectl get --raw "/api/v1/namespaces/$NS/services/demo-metrics:8428/proxy/api/v1/query?query=$(jq -rn --arg q "$1" '$q|@uri')"; }
+kubectl -n "$NS" rollout status deploy/demo-metrics --timeout=180s
+kubectl -n "$NS" rollout status deploy/model-gateway --timeout=180s
+scraped=0
+for _ in $(seq 24); do
+  if vmq 'sum(up{job="model-gateway"})' 2>/dev/null | jq -e '(.data.result[0].value[1] // "0" | tonumber) >= 1' >/dev/null 2>&1; then scraped=1; break; fi
+  sleep 5
+done
+((scraped)) || { vmq 'up' >&2 || true; kubectl -n "$NS" logs deploy/demo-metrics --tail=40 >&2 || true; die "the usage store does not scrape the model gateway"; }
+echo "ok: the usage store is Ready and scrapes the model gateway"
 if [[ -n $EXTERNAL_DB ]]; then
   mig=$(kubectl -n "$NS" logs deploy/room-broker -c migrate)
@@ -1265,9 +1274,7 @@ EOF
   if [[ -n $METERING ]]; then
     step "metering: the run's tokens reach the meter's query, under agentgateway's names, and are priced"
-    kubectl -n metrics rollout status deploy/vmsingle --timeout=120s >/dev/null
     # the factory's own meter.query, as the release set it, run where the meter runs it
     query=$(helm -n "$NS" get values af -o json | jq -r '."maku-factory".config.meter.query')
     [[ $query == *agentgateway_gen_ai_client_token_usage_sum* ]] || die "the factory's meter.query is not the documented agentgateway query: $query"
-    vmq() { kubectl get --raw "/api/v1/namespaces/metrics/services/vmsingle:8428/proxy/api/v1/query?query=$(jq -rn --arg q "$1" '$q|@uri')"; }
     got=0
     for _ in $(seq 40); do
```

```diff
--- a/charts/agent-factory/tests/intake.sh
+++ b/charts/agent-factory/tests/intake.sh
@@ -12,5 +12,5 @@
 # PR D's follow-up: layered with tests/usd-values.yaml, the runs call the model gateway with their own
 # token, agentgateway prices each call from its catalog, and the factory's meter reads the gateway's
-# token series from a test-only VictoriaMetrics (tests/metrics-stub.yaml). The first scoper run, once it
+# token series from the demo's own usage store (demo.metrics). The first scoper run, once it
 # ends, must settle in the factory's ledger (maku_factory_run_settled_usd) at the gateway's own cost
 # counter for that run (max_over_time: the run's series is born at its first priced call), within 1 %,
@@ -278,6 +278,4 @@ kubectl -n "$NS" create secret generic e2e-github-link --from-literal=client_id=
 kubectl -n "$NS" create secret generic e2e-provider-key --from-literal=apiKey="$PROVIDER_KEY"
 sed "s#ghcr.io/smana/maku-e2e-stub:e2e#ghcr.io/smana/maku-e2e-stub:$TAG#" "$STUB" | kubectl apply -f -
-# The USD proof's VictoriaMetrics, scraping the gateway's pods: the factory's meter and the assertions read it.
-[[ -z $USD ]] || kubectl apply -f charts/agent-factory/tests/metrics-stub.yaml >/dev/null
 cat >"$work/coredns-custom.yaml" <<'EOF'
 apiVersion: v1
@@ -561,6 +559,6 @@ assert_eq "$(field question.recommended "$work/question-brief.out")" \
 if [[ -n $USD ]]; then
   step "USD: the scoper run settles in the factory's ledger at the gateway's cost for it"
-  kubectl -n metrics rollout status deploy/vmsingle --timeout=120s >/dev/null
-  vmq() { kubectl get --raw "/api/v1/namespaces/metrics/services/vmsingle:8428/proxy/api/v1/query?query=$(jq -rn --arg q "$1" '$q|@uri')"; }
+  kubectl -n "$NS" rollout status deploy/demo-metrics --timeout=120s >/dev/null
+  vmq() { kubectl get --raw "/api/v1/namespaces/$NS/services/demo-metrics:8428/proxy/api/v1/query?query=$(jq -rn --arg q "$1" '$q|@uri')"; }
   vmval() { vmq "$1" | jq -r '.data.result[0].value[1] // empty'; }
   factory_metrics() {
@@ -600,5 +598,5 @@ if [[ -n $USD ]]; then
   echo "ok: no unpriced catalog lookup for $run, and no unpriced model in the meter"
   # The labels the dashboards split by, on the real agentgateway (step 6 PR C's open question).
-  series() { kubectl get --raw "/api/v1/namespaces/metrics/services/vmsingle:8428/proxy/api/v1/series?match%5B%5D=$(jq -rn --arg q "$1" '$q|@uri')"; }
+  series() { kubectl get --raw "/api/v1/namespaces/$NS/services/demo-metrics:8428/proxy/api/v1/series?match%5B%5D=$(jq -rn --arg q "$1" '$q|@uri')"; }
   costlabels=$(series "agentgateway_gen_ai_client_cost_usd_total{$gwsel}" | jq -c '[.data[] | keys[]] | unique')
   durlabels=$(series "agentgateway_gen_ai_server_request_duration_count{$gwsel}" | jq -c '[.data[] | keys[]] | unique')
```

- [ ] **Step 5: Correct the words around it**

```diff
--- a/taskfile.yaml
+++ b/taskfile.yaml
@@ -245,5 +245,5 @@ tasks:
 
   chart:metering:k3d:
-    desc: The gateway demo with a meter on k3d (tests/metering-values.yaml, a test-only VictoriaMetrics); a run's tokens are read under agentgateway's names and priced
+    desc: The gateway demo with a meter on k3d (tests/metering-values.yaml, the demo's own usage store); a run's tokens are read under agentgateway's names and priced
     cmds:
       - GATEWAY=1 METERING=1 bash charts/agent-factory/tests/install.sh k3d
```

```diff
--- a/website/content/docs/install/gateway.md
+++ b/website/content/docs/install/gateway.md
@@ -391,5 +391,7 @@ reads its key from the Secret `demo-model`, which the umbrella renders in the re
 from `demo.model.apiKey`. Set the provider's `host` and each alias's `model` in the gateway values.
 `demo.model.baseURL`, `name` and `judgeName` are refused there, since nothing would read them. No
-`agent-model` Secret exists in the runs namespace.
+`agent-model` Secret exists in the runs namespace. `demo.metrics.enabled` adds a small VictoriaMetrics that
+scrapes only the gateway and keeps one day, so the factory's meter can price a run and cap it in dollars. It
+renders with `demoValues: true` alone: in production, point the meter at your own metrics backend.
 
 ## Metering the runs
@@ -596,6 +598,6 @@ not become telemetry.
 
   It also checks that a planner token gets 403 on the classifier's route, and the reverse.
-- `task chart:metering:k3d` is the gateway demo with a meter (`tests/metering-values.yaml`) and a
-  test-only VictoriaMetrics (`tests/metrics-stub.yaml`) scraping the gateway. It checks three things:
+- `task chart:metering:k3d` is the gateway demo with prices for its meter (`tests/metering-values.yaml`),
+  reading the demo's own usage store (`demo.metrics`). It checks three things:
   - the factory's config loads with `runs.gatewayIdentity`, a PromQL throttle and a `split`;
   - the run's tokens reach VictoriaMetrics under agentgateway's own names, with `ar_agent` set to the run's subject;
@@ -608,6 +610,6 @@ not become telemetry.
   GitHub, the identity provider and the model provider, so the factory starts and runs a task. The
   runs use `model.mode: gateway` with `runs.gatewayIdentity`, the gateway prices each call from its
-  catalog (`meter.prices`), and the meter reads the gateway's series from the test-only
-  VictoriaMetrics. The first scoper run of an issue must:
+  catalog (`meter.prices`), and the meter reads the gateway's series from the demo's
+  usage store. The first scoper run of an issue must:
   - be metered by the gateway (`spec.meteredBy: gateway`);
   - settle in the factory's ledger (`run_settled_usd{run}`) above zero, within 1 % of the gateway's
```

In `.github/workflows/demo-e2e.yaml:12`, a comment: `its tokens reach a test-only VictoriaMetrics under` becomes `its tokens reach the demo's usage store under`.

- [ ] **Step 6: Run the checks; they pass.** `shellcheck` prints the same 11 `SC2337` lines as before the change, and no other.

```bash
bash charts/agent-factory/tests/render.sh
bash -n charts/agent-factory/tests/install.sh && bash -n charts/agent-factory/tests/intake.sh
shellcheck -x -f gcc charts/agent-factory/tests/{install,intake,schema}.sh | grep -vc SC2337    # 0
git grep -n 'metrics-stub' -- . ':!docs/superpowers'                                            # nothing
bash hack/docs.sh website/content/docs/install/gateway.md
```

- [ ] **Step 7: Commit**

```bash
git add -A charts/agent-factory/tests taskfile.yaml .github/workflows/demo-e2e.yaml website/content/docs/install/gateway.md
git commit -m "test(chart): prove metering on the demo's own usage store"
```

---

### Task 4: Find the model's price

**Files:**
- Create: `hack/demo/prices.yaml`
- Modify: `hack/demo/lib.sh` (before `# demo_render_values OUT`)
- Test: `hack/demo/lib_test.sh` (before `# the values file renders, is 0600, leaks nothing odd`)

**Interfaces:**
- Produces, all in `lib.sh`:
  - `demo_price_valid VALUE`, `demo_max_usd_valid VALUE`, `demo_price_model_ok MODEL`: exit status only
  - `demo_usd VALUE [TIMES]`: prints dollars with two to six decimals
  - `demo_price_lookup FILE HOST MODEL`: prints `INPUT CACHE_READ OUTPUT CHECKED`, or nothing
  - `demo_price_pick FILE HOST MODEL SAVED`: prints `env|saved|list INPUT CACHE_READ OUTPUT CHECKED`, `none` or `ask`
  - `demo_chart_meters CHART_DIR`: exit status
  - `demo_spending MODEL PRICE CHECKED RUN_USD WHY`: prints the message's lines

- [ ] **Step 1: Write the failing test**

```bash
# the price and the cap: dollars per million tokens and dollars a run, plain decimals above zero
for v in 1 0.27 0.006 12.5; do ok demo_price_valid "$v"; done
for v in 0 0.00 -1 .5 1. 1e3 010 1,5 ''; do no demo_price_valid "$v"; done
for v in 1 0.02 2.5 0.000001; do ok demo_max_usd_valid "$v"; done
for v in 0 0.0 -1 0.0000001 1e3 abc ''; do no demo_max_usd_valid "$v"; done
eq "$(demo_usd 1) $(demo_usd 0.02 3) $(demo_usd 0.006) $(demo_usd 2.5 3)" "1.00 0.06 0.006 7.50" "dollars, two to six decimals"
eq "$(LC_ALL=fr_FR.UTF-8 demo_usd 0.02 3)" 0.06 "a decimal point whatever the locale"
for m in glm-5.3 deepseek/deepseek-chat Qwen/Qwen3-Coder llama3:8b; do ok demo_price_model_ok "$m"; done
for m in "m'1" 'a b' /m ''; do no demo_price_model_ok "$m"; done
# prices.yaml: YAML to a person, one line a price to awk; each line has a price, a link and a date
prices=hack/demo/prices.yaml
eq "$(yq 'length' "$prices")" "$(grep -c '^- {' "$prices")" "prices.yaml: one price a line"
while IFS=$'\t' read -r h m want src; do
  got=$(demo_price_lookup "$prices" "$h" "$m")
  eq "$got" "$want" "prices.yaml: awk and yq read $h $m alike"
  read -r pi pc po day <<<"$got"
  ok demo_price_valid "$pi"; ok demo_price_valid "$pc"; ok demo_price_valid "$po"; ok demo_price_model_ok "$m"
  [[ $day =~ ^20[0-9]{2}-[0-9]{2}-[0-9]{2}$ && $src == https://* ]] || { echo "FAIL: prices.yaml: $h $m has no date or no https source" >&2; fail=1; }
done < <(yq -r '.[] | [.host, .model, ([.input, .cacheRead, .output, .checked] | join(" ")), .source] | @tsv' "$prices")
cat >"$tmp/prices.yaml" <<'YAML'
# a comment
- {host: api.example.com, model: big-1, input: 1.40, cacheRead: 0.26, output: 4.40, checked: 2026-12-01, source: "https://example.com/p"}
- {host: api.example.com, model: big-1-mini, input: 0.10, cacheRead: 0.01, output: 0.50, checked: 2026-12-02, source: "https://example.com/p"}
YAML
pick() { demo_price_pick "$tmp/prices.yaml" "$@"; }
eq "$(pick api.example.com big-1 '')" "list 1.40 0.26 4.40 2026-12-01" "a listed price"
eq "$(pick api.example.com big-2 '')" ask "never a similar name's price"
eq "$(pick api.example.com big '')" ask "nor a prefix's"
eq "$(pick other.example.com big-1 '')" ask "nor another host's"
eq "$(pick api.example.com "m'1" '')" none "a name the factory cannot price is not asked about"
eq "$(MODEL_PRICE_INPUT=2 MODEL_PRICE_OUTPUT=6 pick api.example.com big-1 '')" "env 2 2 6 yours" "the environment wins; a cache read defaults to the input price"
eq "$(MODEL_PRICE_INPUT=2 MODEL_PRICE_OUTPUT=6 MODEL_PRICE_CACHE_READ=0.2 pick x big-1 '')" "env 2 0.2 6 yours" "a cache-read price"
no env MODEL_PRICE_INPUT=2 bash -c '. hack/demo/lib.sh; demo_price_pick /dev/null h m ""'
no env MODEL_PRICE_INPUT=0 MODEL_PRICE_OUTPUT=0 bash -c '. hack/demo/lib.sh; demo_price_pick /dev/null h m ""'
eq "$(pick api.example.com big-2 'api.example.com big-2 3 3 9 yours')" "saved 3 3 9 yours" "a price typed on an earlier run"
eq "$(pick api.example.com big-1 'api.example.com big-1 3 3 9 yours')" "saved 3 3 9 yours" "a typed price wins over the list"
eq "$(pick api.example.com big-1 'api.example.com big-1 1.40 0.26 4.40 2026-12-01')" "saved 1.40 0.26 4.40 2026-12-01" "an accepted price is not asked about again"
eq "$(pick api.example.com big-1 'api.example.com big-1 1.00 0.26 4.40 2026-11-01')" "list 1.40 0.26 4.40 2026-12-01" "until the list changes"
eq "$(pick api.example.com big-2 'api.example.com big-1 3 3 9 yours')" ask "a saved price is not another model's"
eq "$(pick api.example.com big-2 'api.example.com big-2 none')" none "no price, said on an earlier run"
eq "$(pick api.example.com big-1 'api.example.com big-1 none')" "list 1.40 0.26 4.40 2026-12-01" "until the list has one"
# the closing message about money
eq "$(demo_spending big-1 "1.4 0.26 4.4" 2026-12-01 1 '')" "  Spending:    capped at \$1.00 a run and \$3.00 a task
               (big-1 at \$1.40 in / \$4.40 out per million, checked 2026-12-01)" "the closing message, priced"
eq "$(demo_spending big-1 "1.4 1.4 4.4" yours 0.02 '')" "  Spending:    capped at \$0.02 a run and \$0.06 a task
               (big-1 at \$1.40 in / \$4.40 out per million, the price you gave)" "the closing message, your price"
eq "$(demo_spending big-2 "" "" 1 'no price for big-2')" "  Spending:    no dollar cap: no price for big-2
               (each run still stops at its token limit)" "the closing message, no price"
```

- [ ] **Step 2: Run it; it fails**

```bash
bash hack/demo/lib_test.sh
```

Expected: `FAIL: expected success: demo_price_valid 1`, then many more.

- [ ] **Step 3: Write the price list**, `hack/demo/prices.yaml`. The figures were read on 2026-12-22 from the linked pages. **Read each page again on the day you commit, correct the figures and set `checked`;** drop a line you cannot confirm.

```yaml
# What a few models cost, in dollars per million tokens, for the demo's dollar cap (task demo).
# Keyed by the host of MODEL_BASE_URL and the exact model name: task demo never guesses from a similar one.
# One price per line, in this shape: hack/demo/lib.sh reads it with awk, since the demo needs no yq.
# Where a provider has several rates (peak hours), the dearest: a cap may stop a run early, never late.
# To add one: copy the figures from the provider's own page, link it, and date the day you read it.
- {host: api.deepseek.com, model: deepseek-flash, input: 0.30, cacheRead: 0.006, output: 1.20, checked: 2026-12-22, source: "https://api-docs.deepseek.com/quick_start/pricing"}
- {host: api.deepseek.com, model: deepseek-v4-pro, input: 1.32, cacheRead: 0.044, output: 3.96, checked: 2026-12-22, source: "https://api-docs.deepseek.com/quick_start/pricing"}
- {host: api.openai.com, model: gpt-5.4-mini, input: 0.75, cacheRead: 0.075, output: 4.50, checked: 2026-12-22, source: "https://developers.openai.com/api/docs/pricing"}
- {host: api.z.ai, model: glm-5.3, input: 1.40, cacheRead: 0.26, output: 4.40, checked: 2026-12-22, source: "https://docs.z.ai/guides/overview/pricing"}
- {host: api.z.ai, model: glm-5.3-flash, input: 0.15, cacheRead: 0.03, output: 0.50, checked: 2026-12-22, source: "https://docs.z.ai/guides/overview/pricing"}
- {host: api.z.ai, model: glm-5.4, input: 1.40, cacheRead: 0.26, output: 4.40, checked: 2026-12-22, source: "https://docs.z.ai/guides/overview/pricing"}
```

- [ ] **Step 4: Write the functions**

```bash
# demo_price_valid VALUE: a price in dollars per million tokens: a plain decimal above zero, which is
# what the factory's meter and the chart's schema take. A model that costs nothing has no price.
demo_price_valid() { [[ $1 =~ ^(0|[1-9][0-9]*)(\.[0-9]+)?$ && $1 =~ [1-9] ]]; }

# demo_max_usd_valid VALUE: a run's cap in dollars: a plain decimal of at most six places (a micro-dollar)
# above zero.
demo_max_usd_valid() { [[ $1 =~ ^(0|[1-9][0-9]{0,5})(\.[0-9]{1,6})?$ && $1 =~ [1-9] ]]; }

# demo_usd VALUE [TIMES]: VALUE times TIMES (default 1) with two to six decimals: 1.00, 0.02, 0.006.
# awk under LC_ALL=C, never printf: a French locale's decimal comma would break both the YAML and the sum.
demo_usd() {
  LC_ALL=C awk -v v="$1" -v n="${2:-1}" 'BEGIN {
    s = sprintf("%.6f", v * n)
    while (s ~ /0$/ && length(s) - index(s, ".") > 2) s = substr(s, 1, length(s) - 1)
    print s
  }'
}

# demo_price_model_ok MODEL: may MODEL key the factory's price table (internal/factory/config modelRE)?
demo_price_model_ok() { [[ $1 =~ ^[A-Za-z0-9][A-Za-z0-9._:@/-]{0,127}$ ]]; }

# demo_price_lookup FILE HOST MODEL: "INPUT CACHE_READ OUTPUT CHECKED" of the line of prices.yaml whose
# host and model are exactly these, else nothing.
demo_price_lookup() {
  awk -v h="$2" -v m="$3" '
    /^- \{/ {
      line = $0; sub(/^- \{/, "", line); sub(/\}[ \t]*$/, "", line)
      n = split(line, f, /, */); split("", v)
      for (i = 1; i <= n; i++) { k = f[i]; sub(/:.*/, "", k); x = f[i]; sub(/^[^:]*: */, "", x); gsub(/"/, "", x); v[k] = x }
      if ((v["host"] "") == (h "") && (v["model"] "") == (m "")) { print v["input"], v["cacheRead"], v["output"], v["checked"]; exit }
    }' "$1"
}

# demo_price_pick FILE HOST MODEL SAVED: where MODEL's price comes from, on one line:
#   env INPUT CACHE_READ OUTPUT yours      MODEL_PRICE_INPUT, MODEL_PRICE_OUTPUT and MODEL_PRICE_CACHE_READ
#                                          (the input price when unset, which can only stop a run earlier)
#   saved INPUT CACHE_READ OUTPUT CHECKED  SAVED, an earlier run's answer for this very host and model: a
#                                          price you typed, or one of FILE you accepted and that has not changed
#   list INPUT CACHE_READ OUTPUT CHECKED   FILE (prices.yaml), to accept
#   none                                   an earlier run was told there is no price, or MODEL cannot key one
#   ask                                    nothing is known
# SAVED is DEMO_PRICE_SAVED of answers.env: "HOST MODEL INPUT CACHE_READ OUTPUT CHECKED", or "HOST MODEL none".
demo_price_pick() {
  local file=$1 host=$2 model=$3 in=${MODEL_PRICE_INPUT:-} out=${MODEL_PRICE_OUTPUT:-} cache p found kept=()
  cache=${MODEL_PRICE_CACHE_READ:-$in}
  if [[ -n $in$out$cache ]]; then
    for p in "$in" "$cache" "$out"; do
      demo_price_valid "$p" || { echo "MODEL_PRICE_INPUT and MODEL_PRICE_OUTPUT (and MODEL_PRICE_CACHE_READ, optional) are dollars per million tokens, above 0, such as 0.27: got '$in', '$out' and '$cache'. Unset all three for a model that has no price" >&2; return 1; }
    done
    demo_price_model_ok "$model" || { echo "the model name '$model' cannot carry a price (letters, digits and . _ : @ / - only): unset MODEL_PRICE_*, and the runs are capped in tokens" >&2; return 1; }
    echo "env $in $cache $out yours"
    return 0
  fi
  demo_price_model_ok "$model" || { echo none; return 0; }
  read -r -a kept <<<"${4:-}" || true
  [[ ${kept[0]:-} == "$host" && ${kept[1]:-} == "$model" ]] || kept=()
  found=$(demo_price_lookup "$file" "$host" "$model")
  if [[ ${#kept[@]} == 6 && ( ${kept[5]} == yours || -z $found || "${kept[2]} ${kept[3]} ${kept[4]} ${kept[5]}" == "$found" ) ]]; then
    echo "saved ${kept[2]} ${kept[3]} ${kept[4]} ${kept[5]}"
  elif [[ -n $found ]]; then echo "list $found"
  elif [[ ${kept[2]:-} == none ]]; then echo none
  else echo ask; fi
}

# demo_chart_meters CHART_DIR: does this chart ship the demo's usage store? A release from before it has
# no meter in its demo, and its factory refuses a price or a cap in dollars.
demo_chart_meters() { [[ -f $1/templates/demo-metrics.yaml ]]; }

# demo_spending MODEL PRICE CHECKED RUN_USD WHY: the closing message's lines about money. PRICE is
# "INPUT CACHE_READ OUTPUT", empty when runs are capped in tokens; WHY then says why.
demo_spending() {
  local model=$1 checked=$3 run=$4 why=$5 price=()
  read -r -a price <<<"$2" || true
  if [[ ${#price[@]} != 3 ]]; then
    printf '  Spending:    no dollar cap: %s\n               (each run still stops at its token limit)\n' "$why"
    return 0
  fi
  if [[ $checked == yours ]]; then checked="the price you gave"; else checked="checked $checked"; fi
  printf '  Spending:    capped at $%s a run and $%s a task\n' "$(demo_usd "$run")" "$(demo_usd "$run" 3)"
  printf '               (%s at $%s in / $%s out per million, %s)\n' "$model" "$(demo_usd "${price[0]}")" "$(demo_usd "${price[2]}")" "$checked"
}
```

- [ ] **Step 5: Run the checks; they pass**

```bash
task demo:check    # demo lib tests passed
```

- [ ] **Step 6: Commit**

```bash
git add hack/demo
git commit -m "feat(demo): find a model's price, and never guess one"
```

---

### Task 5: Write the price and the cap into the demo's values

**Files:**
- Modify: `hack/demo/lib.sh` (`demo_render_values`)
- Test: `hack/demo/lib_test.sh` (before the last two lines)

**Interfaces:**
- Consumes: Task 4's functions; Task 2's chart.
- Produces: `demo_render_values` reads `DEMO_PRICE` (`"INPUT CACHE_READ OUTPUT"`, empty for no dollar cap) and `DEMO_MAX_USD` (default 1). Its arguments do not change.

- [ ] **Step 1: Write the failing test**

```bash
# the dollar cap: one price in three places (the meter, the gateway's catalog through the umbrella, the
# harness's own counter), a cap on every tier, and a config the factory loads
no env MODEL_NAME=m1 DEMO_PRICE="1 1" bash -c '. hack/demo/lib.sh; demo_render_values /dev/null'
no env MODEL_NAME=m1 DEMO_PRICE="1 1 2" DEMO_MAX_USD=0 bash -c '. hack/demo/lib.sh; demo_render_values /dev/null'
no env DEMO_PRICE="1 1 2" bash -c '. hack/demo/lib.sh; demo_render_values /dev/null' # the test's MODEL_NAME, m'1, keys no price
yq -e '(.maku-factory.config | has("meter") | not) and (.maku-factory.config | has("tiers") | not) and (.maku.runController | has("model") | not)' "$tmp/values.yaml" >/dev/null 2>&1 || { echo "FAIL: values: no price, yet a cap in dollars" >&2; fail=1; }
MODEL_NAME=Qwen/Qwen3-Coder DEMO_PRICE="1.40 0.26 4.40" DEMO_MAX_USD=0.02 demo_render_values "$tmp/usd.yaml"
eq "$(yq -o=json -I0 '.maku-factory.config.meter.prices' "$tmp/usd.yaml")" '{"Qwen/Qwen3-Coder":{"input":1.40,"cacheRead":0.26,"output":4.40}}' "values: the served model's price"
eq "$(yq -o=json -I0 '.maku-factory.config.tiers' "$tmp/usd.yaml")" '{"light":{"runUSD":0.02,"taskUSD":0.06},"standard":{"runUSD":0.02,"taskUSD":0.06},"frontier":{"runUSD":0.02,"taskUSD":0.06}}' "values: every tier's cap"
eq "$(yq -o=json -I0 '.maku.runController.model.gateway.prices' "$tmp/usd.yaml")" '{"agent-default":{"input":"1.40","cacheRead":"0.26","output":"4.40"},"tier-light":{"input":"1.40","cacheRead":"0.26","output":"4.40"}}' "values: the harness's rates, as strings"
yq -e '.maku.runController.image.tag == "v0.0.0@sha256:0000"' "$tmp/usd.yaml" >/dev/null 2>&1 || { echo "FAIL: values: a price drops the run-controller's image" >&2; fail=1; }
if out="$(helm template af charts/agent-factory -n maku -f charts/agent-factory/values-demo.yaml -f "$tmp/usd.yaml")"; then
  yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml"' - <<<"$out" >"$tmp/usd-config.yaml"
  yq -e '.tiers.standard.runUSD == 0.02 and .tiers.standard.runTokens == 1500000 and (.meter.url | test("^http://demo-metrics\\.maku\\.svc\\.")) and .meter.prices."Qwen/Qwen3-Coder".output == 4.4' "$tmp/usd-config.yaml" >/dev/null 2>&1 || { echo "FAIL: the rendered factory config lacks the cap, its tokens, the meter or the price" >&2; fail=1; }
  CHART_DEMO_FACTORY_CONFIG="$tmp/usd-config.yaml" go test -count=1 -run TestRenderedDemoChartConfigParses ./internal/factory/config >"$tmp/usd-parse.log" 2>&1 || { echo "FAIL: the priced config does not parse:" >&2; cat "$tmp/usd-parse.log" >&2; fail=1; }
  eq "$(yq ea 'select(.kind == "ConfigMap" and .metadata.name == "model-gateway-model-catalog") | .data."catalog.json" | from_yaml | .providers.demo.models | keys | join(",")' - <<<"$out")" Qwen/Qwen3-Coder "the gateway's catalog takes the same price"
  eq "$(yq ea 'select(.kind == "ConfigMap" and .metadata.name == "run-controller-config") | .data."config.yaml" | from_yaml | .model.gateway.prices.agent-default.output' - <<<"$out")" 4.40 "the run-controller hands the harness the same price"
  ok yq ea -e 'select(.kind == "Deployment" and .metadata.name == "demo-metrics")' - <<<"$out" >/dev/null
else
  echo "FAIL: the priced values do not render with the chart" >&2; fail=1
fi
ok demo_chart_meters charts/agent-factory
no demo_chart_meters "$tmp"
```

- [ ] **Step 2: Run it; it fails**

```bash
bash hack/demo/lib_test.sh
```

Expected: the lines `values: the served model's price`, `values: every tier's cap` and `values: the harness's rates, as strings` fail.

- [ ] **Step 3: Write the values**

```diff
--- a/hack/demo/lib.sh
+++ b/hack/demo/lib.sh
@@ -202,7 +202,19 @@
 # (`<version>@sha256:<digest>`), and optionally DEMO_TAG_OPENCODE (the same shape). DEMO_SKILL_SCAN=1
 # turns the skill scan on, with DEMO_TAG_SKILLSPECTOR (the same shape) and the NetworkPolicy isolation
-# k3s and kind enforce. Helm replaces a list whole, so the whole repositories[0] entry is here.
+# k3s and kind enforce. DEMO_PRICE ("INPUT CACHE_READ OUTPUT", dollars per million tokens; empty: no dollar
+# cap) and DEMO_MAX_USD (a run's cap, default 1; a task's is three times that) price the served model for the
+# factory's meter and the gateway's catalog, price the runs' two aliases for the harness's own counter, and
+# cap every tier. Helm replaces a list whole, so the whole repositories[0] entry is here.
 demo_render_values() {
   local out=$1 check=${2:-ci} app_id=${3:-15368} q bot shadow=${DEMO_SHADOW:-true} prov=() _line
+  local price=() _p max=${DEMO_MAX_USD:-1} run_usd='' task_usd=''
+  read -r -a price <<<"${DEMO_PRICE:-}" || true
+  if [[ ${#price[@]} != 0 ]]; then
+    [[ ${#price[@]} == 3 ]] || { echo "DEMO_PRICE is INPUT CACHE_READ OUTPUT, not '$DEMO_PRICE'" >&2; return 1; }
+    for _p in "${price[@]}"; do demo_price_valid "$_p" || { echo "DEMO_PRICE holds '$_p', not a price above 0" >&2; return 1; }; done
+    demo_price_model_ok "$MODEL_NAME" || { echo "the model name '$MODEL_NAME' cannot carry a price" >&2; return 1; }
+    demo_max_usd_valid "$max" || { echo "DEMO_MAX_USD is a run's cap in dollars, such as 1 or 0.02, not '$max'" >&2; return 1; }
+    run_usd=$(demo_usd "$max"); task_usd=$(demo_usd "$max" 3)
+  fi
   demo_ci_app_id_valid "$app_id" || { echo "DEMO_CI_APP_ID must be digits only, not '$app_id'" >&2; return 1; }
   demo_skill_scan_on && { [[ ${DEMO_TAG_SKILLSPECTOR:-} == *@sha256:* ]] || { echo "DEMO_SKILL_SCAN=1 needs DEMO_TAG_SKILLSPECTOR (<version>@sha256:<digest>)" >&2; return 1; }; }
@@ -237,6 +249,15 @@
       echo "    factoryApp: {publicEgress: true}"
       echo "    human: {skillRecommendations: {}}"
+      if [[ -n ${DEMO_TAG_BROKER:-} || ${#price[@]} != 0 ]]; then echo "  runController:"; fi
+      if [[ ${#price[@]} != 0 ]]; then
+        # The harness counts its own spend at these, warns at 80 % of the cap and stops at it. Strings.
+        echo "    model:"
+        echo "      gateway:"
+        echo "        prices:"
+        for _p in agent-default tier-light; do
+          echo "          $_p: {input: $($q "${price[0]}"), cacheRead: $($q "${price[1]}"), output: $($q "${price[2]}")}"
+        done
+      fi
       if [[ -n ${DEMO_TAG_BROKER:-} ]]; then
-        echo "  runController:"
         echo "    image: {tag: $($q "$DEMO_TAG_RUN_CONTROLLER")}"
         echo "    images:"
@@ -261,4 +282,12 @@
       echo "    factoryLogin: $($q "$bot")"
       echo "    agentsLogin: $($q "$bot")"
+      if [[ ${#price[@]} != 0 ]]; then
+        # Keyed by the model the gateway serves: the meter prices by it, and the gateway's catalog reads it.
+        echo "    meter:"
+        echo "      prices:"
+        echo "        $($q "$MODEL_NAME"): {input: ${price[0]}, cacheRead: ${price[1]}, output: ${price[2]}}"
+        echo "    tiers:"
+        for _p in light standard frontier; do echo "      $_p: {runUSD: $run_usd, taskUSD: $task_usd}"; done
+      fi
       if demo_skill_scan_on; then
         echo "    skillScan: {enabled: true, image: $($q "ghcr.io/smana/maku-skillspector:$DEMO_TAG_SKILLSPECTOR"), isolation: networkpolicy}"
```

- [ ] **Step 4: Run the checks; they pass**

```bash
task demo:check
```

- [ ] **Step 5: Commit**

```bash
git add hack/demo
git commit -m "feat(demo): cap a run and a task in dollars when the model has a price"
```

---

### Task 6: The price step, the wait and the last message

**Files:**
- Modify: `hack/demo/up.sh`
- Test: `hack/demo/lib_test.sh` (before `# the values file renders, is 0600, leaks nothing odd`, after Task 4's block, whose `$tmp/prices.yaml` it uses)

**Interfaces:**
- Consumes: Tasks 4 and 5.
- Produces: `price()` sets `DEMO_PRICE`, `PRICE_CHECKED`, `NO_CAP_WHY`; `answers.env` gains `DEMO_PRICE_SAVED` (`HOST MODEL INPUT CACHE_READ OUTPUT CHECKED`, or `HOST MODEL none`). An older `answers.env` has no such line and is still read.

- [ ] **Step 1: Write the failing test.** It runs `up.sh`'s own functions, extracted by name, with their helpers stubbed.

```bash
# up.sh's price step and closing message, taken from up.sh itself with their helpers stubbed: no cluster
upfn() { sed -n "/^$1() {/,/^}/p" hack/demo/up.sh; }
priced() { # DIR INTERACTIVE STDIN [VAR=VALUE...]: what the step decides, then the answer it kept in DIR
  local dir=$tmp/price-$1 tty=$2 in=$3; shift 3
  (
    unset MODEL_PRICE_INPUT MODEL_PRICE_OUTPUT MODEL_PRICE_CACHE_READ
    export MODEL_BASE_URL=https://api.example.com/v1 MODEL_NAME=big-1
    for a in "$@"; do export "${a?}"; done
    # shellcheck disable=SC2034 # read by the extracted functions
    DEMO_DIR=$dir PRICES=$tmp/prices.yaml DEMO_MAX_USD=1
    mkdir -p "$DEMO_DIR"
    # shellcheck disable=SC2329 # the extracted functions call them
    {
      step() { :; }
      took() { :; }
      die() { echo "die: $*"; exit 1; }
      interactive() { [[ $tty == 1 ]]; }
    }
    eval "$(upfn save_answer)"; eval "$(upfn price)"
    price <<<"$in" >/dev/null 2>&1
    echo "[$DEMO_PRICE] [$PRICE_CHECKED] [$NO_CAP_WHY] [$(demo_env_get DEMO_PRICE_SAVED "$DEMO_DIR/answers.env")]"
  )
}
eq "$(priced a 0 '')" "[1.40 0.26 4.40] [2026-12-01] [] [api.example.com big-1 1.40 0.26 4.40 2026-12-01]" "a listed price, without a terminal"
eq "$(priced b 0 '' MODEL_NAME=big-2)" "[] [] [no price for big-2] []" "no price and no terminal: tokens only, and asked next time"
eq "$(priced c 0 '' MODEL_NAME=big-2 MODEL_PRICE_INPUT=2 MODEL_PRICE_OUTPUT=6)" "[2 2 6] [yours] [] [api.example.com big-2 2 2 6 yours]" "a price from the environment is kept"
eq "$(priced c 0 '' MODEL_NAME=big-2)" "[2 2 6] [yours] [] [api.example.com big-2 2 2 6 yours]" "and used on the next run"
eq "$(priced d 1 '')" "[1.40 0.26 4.40] [2026-12-01] [] [api.example.com big-1 1.40 0.26 4.40 2026-12-01]" "Enter accepts the listed price"
eq "$(priced e 1 $'n\n3\n9\n')" "[3 3 9] [yours] [] [api.example.com big-1 3 3 9 yours]" "or type your own"
eq "$(priced f 1 '' MODEL_NAME=big-2)" "[] [] [no price for big-2] [api.example.com big-2 none]" "Enter alone: tokens only, and not asked again"
eq "$(priced g 1 $'2\n6\n0.2\n' MODEL_NAME=big-2)" "[2 0.2 6] [yours] [] [api.example.com big-2 2 0.2 6 yours]" "a typed price, with its cached input"
closing() { # DEMO_SHADOW DEMO_PRICE PRICE_CHECKED NO_CAP_WHY: the last message
  (
    # shellcheck disable=SC2034 # read by the extracted function
    DEMO_SHADOW=$1 DEMO_PRICE=$2 PRICE_CHECKED=$3 NO_CAP_WHY=$4 HAVE_GH=0 PORT=8080 T0=$SECONDS MODEL_NAME=big-1 DEMO_MAX_USD=1 DEMO_REPO=octocat/it
    eval "$(upfn next_step)"; next_step
  )
}
msg=$(closing true "1.40 0.26 4.40" 2026-12-01 '')
[[ $msg == *"capped at \$1.00 a run and \$3.00 a task"*"this type of change is in shadow, so you merge."*"issues/new?template=demo.yaml"* ]] || { echo "FAIL: the closing message, in shadow: $msg" >&2; fail=1; }
msg=$(closing false "" "" "no price for big-1")
[[ $msg == *"no dollar cap: no price for big-1"*"This type of change is live"* && $msg != *shadow* ]] || { echo "FAIL: the closing message, live: $msg" >&2; fail=1; }
```

- [ ] **Step 2: Run it; it fails**

```bash
bash hack/demo/lib_test.sh
```

Expected: `DEMO_PRICE: unbound variable`, then `FAIL: a listed price, without a terminal: got ''`, since `up.sh` has no `price` yet.

- [ ] **Step 3: Change `up.sh`.** `demo_render_values` moves below the choice of chart, because an older chart must get no price.

```diff
--- a/hack/demo/up.sh
+++ b/hack/demo/up.sh
@@ -9,4 +9,8 @@
 # MODEL_API_KEY, DEMO_REPO, DEMO_LOGIN, DEMO_SLUG) then fall back to the answers of an earlier run, else ask:
 #   MODEL_BASE_URL MODEL_NAME MODEL_API_KEY   an OpenAI-compatible model
+#   DEMO_MAX_USD=1                            what one run may spend, in dollars; a task gets three times that
+#   MODEL_PRICE_INPUT MODEL_PRICE_OUTPUT      the model's price in dollars per million tokens, and MODEL_PRICE_CACHE_READ
+#                                             (default: the input price); else hack/demo/prices.yaml, else asked, else no
+#                                             dollar cap: the runs keep their token limits. Kept for this host and model
 #   DEMO_REPO=owner/name                      your repository (public); created from Smana/maku-demo
 #   GITHUB_APP_ID GITHUB_APP_KEY_FILE         an existing App (with DEMO_SLUG): skips the browser
@@ -42,5 +46,6 @@ ROOT="$PWD"
 demo_env_load "$ROOT/.env" MODEL_BASE_URL MODEL_NAME MODEL_API_KEY DEMO_REPO DEMO_LOGIN DEMO_SLUG \
   GITHUB_APP_ID GITHUB_APP_KEY_FILE CLUSTER MAKU_VERSION DEMO_LIVE DEMO_NO_GH DEMO_CONFIRM_CONTEXT \
-  K3S_IMAGE KIND_NODE_IMAGE DEMO_CI_CHECK DEMO_CI_APP_ID DEMO_SKILL_SCAN DEMO_VALUES_EXTRA
+  K3S_IMAGE KIND_NODE_IMAGE DEMO_CI_CHECK DEMO_CI_APP_ID DEMO_SKILL_SCAN DEMO_VALUES_EXTRA \
+  DEMO_MAX_USD MODEL_PRICE_INPUT MODEL_PRICE_CACHE_READ MODEL_PRICE_OUTPUT
 
 DEMO_DIR="$ROOT/.demo"
@@ -54,5 +59,8 @@ demo_ci_app_id_valid "$DEMO_CI_APP_ID" || { echo "DEMO_CI_APP_ID must be digits
 [[ $DEMO_SKILL_SCAN == 0 || $DEMO_SKILL_SCAN == 1 ]] || { echo "DEMO_SKILL_SCAN is 0 or 1, not '$DEMO_SKILL_SCAN'" >&2; exit 1; }
 [[ $DEMO_VALUES_EXTRA == none || -r $DEMO_VALUES_EXTRA ]] || { echo "DEMO_VALUES_EXTRA '$DEMO_VALUES_EXTRA' is not readable (none drops it)" >&2; exit 1; }
-export DEMO_SKILL_SCAN
+DEMO_MAX_USD="${DEMO_MAX_USD:-1}"
+demo_max_usd_valid "$DEMO_MAX_USD" || { echo "DEMO_MAX_USD is what one run may spend, in dollars above 0, such as 1 or 0.02, not '$DEMO_MAX_USD'" >&2; exit 1; }
+export DEMO_SKILL_SCAN DEMO_MAX_USD
+PRICES=hack/demo/prices.yaml
 NS=maku
 NAME=maku-demo
@@ -148,4 +156,52 @@ model() {
 }
 
+# price: what the model costs, for the runs' cap in dollars. Sets DEMO_PRICE ("INPUT CACHE_READ OUTPUT";
+# empty: no dollar cap), PRICE_CHECKED (the day it was read, or "yours") and NO_CAP_WHY. An unknown price
+# never stops the demo: the runs keep their token limits, and the closing message says so.
+price() {
+  step "price"
+  local host='' picked from in cache out a p
+  DEMO_PRICE='' PRICE_CHECKED='' NO_CAP_WHY=''
+  read -r host < <(demo_provider "$MODEL_BASE_URL") || die "MODEL_BASE_URL is not an http(s) URL"
+  picked=$(demo_price_pick "$PRICES" "$host" "$MODEL_NAME" "$(demo_env_get DEMO_PRICE_SAVED "$DEMO_DIR/answers.env")") || exit 1
+  read -r from in cache out PRICE_CHECKED <<<"$picked"
+  if [[ $from == list ]]; then
+    echo "    $MODEL_NAME on $host: \$$in in, \$$cache cached, \$$out out per million tokens ($PRICES, checked $PRICE_CHECKED)"
+    if interactive; then
+      read -rp "    Press Enter to use it, or type n to give your own: " a
+      [[ -z $a ]] || from=ask
+    fi
+  fi
+  if [[ $from == ask ]] && interactive; then
+    echo "    What does $MODEL_NAME cost, in dollars per million tokens? It sets the runs' cap in dollars."
+    read -rp "    Input price (Enter alone: no dollar cap, the token limits only): " in
+    if [[ -z $in ]]; then
+      from=none
+      DEMO_PRICE_SAVED="$host $MODEL_NAME none"
+      save_answer DEMO_PRICE_SAVED
+    else
+      read -rp "    Output price: " out
+      read -rp "    Cached input price (Enter: the input price): " cache
+      cache=${cache:-$in}
+      for p in "$in" "$cache" "$out"; do
+        demo_price_valid "$p" || die "'$p' is not a price in dollars per million tokens, such as 0.27: run task demo again"
+      done
+      from=typed PRICE_CHECKED=yours
+    fi
+  fi
+  case $from in
+  none | ask)
+    PRICE_CHECKED='' NO_CAP_WHY="no price for $MODEL_NAME"
+    echo "    $NO_CAP_WHY: the runs are capped in tokens, not in dollars (MODEL_PRICE_INPUT and MODEL_PRICE_OUTPUT set one)" ;;
+  *)
+    DEMO_PRICE="$in $cache $out"
+    # shellcheck disable=SC2034 # save_answer reads it by name
+    DEMO_PRICE_SAVED="$host $MODEL_NAME $DEMO_PRICE $PRICE_CHECKED"
+    save_answer DEMO_PRICE_SAVED
+    echo "    a run stops at \$$(demo_usd "$DEMO_MAX_USD"), a task at \$$(demo_usd "$DEMO_MAX_USD" 3) (DEMO_MAX_USD)" ;;
+  esac
+  took
+}
+
 # maku_demo_app ARGS: `maku demo app` from the release's maku (fetched into .demo/bin, checksum-verified)
 # when it has the command, else go run ./cmd/maku if go is on PATH, else die naming the ways out.
@@ -445,5 +501,4 @@ install_chart() {
   DEMO_ISSUER=$(kc get --raw /.well-known/openid-configuration | jq -r .issuer) || die "the cluster's ServiceAccount issuer could not be read"
   export DEMO_SHADOW DEMO_REPO DEMO_LOGIN MODEL_BASE_URL MODEL_NAME DEMO_ISSUER
-  demo_render_values "$DEMO_DIR/values.yaml" "$DEMO_CI_CHECK" "$DEMO_CI_APP_ID"
   local crds_chart="charts/agent-factory-crds" af_chart="charts/agent-factory" demo_vals="charts/agent-factory/values-demo.yaml"
   if [[ ${CHART_SOURCE:-local} == oci ]]; then
@@ -463,4 +518,11 @@ install_chart() {
     hl dependency build "$af_chart" >/dev/null
   fi
+  # A release from before the usage store refuses a price: its demo has no meter.
+  if [[ -n $DEMO_PRICE ]] && ! demo_chart_meters "$af_chart"; then
+    warn "maku $v has no usage store in its demo: no dollar cap, the runs keep their token limits"
+    DEMO_PRICE='' NO_CAP_WHY="maku $v has no usage store"
+  fi
+  export DEMO_PRICE
+  demo_render_values "$DEMO_DIR/values.yaml" "$DEMO_CI_CHECK" "$DEMO_CI_APP_ID"
   # The CRD chart first. A demo cluster from before it holds the CRDs from the subcharts' crds/:
   # hand them to the af-crds release (docs/upgrading.md), which is a no-op once they are its own.
@@ -502,4 +564,6 @@ install_chart() {
   rollout deploy/room-broker
   rollout deploy/run-controller
+  # The usage store: a release from before it has none, and DEMO_VALUES_EXTRA may turn it off.
+  if kc -n "$NS" get deploy demo-metrics >/dev/null 2>&1; then rollout deploy/demo-metrics; fi
   FACTORY_OK=0
   local i
@@ -556,4 +620,9 @@ next_step() {
   fi
   [[ -n $issue ]] || issue="https://github.com/$DEMO_REPO/issues"
+  local gate="The merge gate will say on it whether it would have merged:
+this type of change is in shadow, so you merge.
+To let it merge for real, run:  DEMO_LIVE=1 task demo"
+  [[ $DEMO_SHADOW == true ]] || gate="This type of change is live: the merge gate merges it once every check passes.
+To take that back, run:  DEMO_LIVE=0 task demo"
   cat <<MSG
 
@@ -561,10 +630,10 @@ next_step() {
 
   Room page:   http://localhost:$PORT
+$(demo_spending "$MODEL_NAME" "$DEMO_PRICE" "$PRICE_CHECKED" "$DEMO_MAX_USD" "$NO_CAP_WHY")
   Label this issue factory/ready:  $issue
 
-You will see the factory pick it up in the room, open a pull request on $DEMO_REPO, and post the status
-maku/merge-gate on it with what it would do ($([[ $DEMO_SHADOW == true ]] && echo "shadow: it merges nothing" || echo "LIVE: it merges")).
-To let it merge for real, run:  DEMO_LIVE=1 task demo
+The agents will open a pull request. $gate
 The room page's port-forward keeps running in the background; task demo:down stops it and deletes the cluster.
+It worked, or it did not? Tell us in two minutes:  https://github.com/Smana/maku/issues/new?template=demo.yaml
 MSG
 }
@@ -573,4 +642,5 @@ T0=$SECONDS
 preflight
 model
+price
 github_app
 repository
```

- [ ] **Step 4: Run the checks; they pass**

```bash
bash -n hack/demo/up.sh && task demo:check
```

- [ ] **Step 5: Commit**

```bash
git add hack/demo
git commit -m "feat(demo): ask for the model's price, and say what a run may spend"
```

---

### Task 7: A run stopped at its cap says "budget", not "token budget"

**Files:**
- Modify: `internal/factory/reasons/reasons.go:44`, `web/src/reasons.ts` and `internal/humanapi/ui/dist/` (both generated)
- Test: `internal/factory/narrate/narrate_test.go:88`, `internal/factory/reconciler/reconciler_test.go:692`

- [ ] **Step 1: Change the two assertions**

```diff
--- a/internal/factory/narrate/narrate_test.go
+++ b/internal/factory/narrate/narrate_test.go
@@ -86,5 +86,5 @@ func TestEndedExplainsTheReason(t *testing.T) {
 	tk.Status.Usage.Tokens = 1_600_000
 	e := Ended(tk, v1alpha1.PhaseEscalated, "budget-run")
-	if !strings.Contains(e.Body, "needs a maintainer: the run spent its token budget.") || !strings.Contains(e.Body, "1.6 M") ||
+	if !strings.Contains(e.Body, "needs a maintainer: the run spent its budget.") || !strings.Contains(e.Body, "1.6 M") ||
 		!strings.Contains(e.Body, "Its work is saved on branch `agent/3buqdlot`: comment `/factory retry` on this issue to continue from it (a maintainer only).") {
 		t.Fatal(e.Body)
```

```diff
--- a/internal/factory/reconciler/reconciler_test.go
+++ b/internal/factory/reconciler/reconciler_test.go
@@ -690,5 +690,5 @@ func TestEndings(t *testing.T) {
 		phase, reason, want, says string
 	}{
-		"budget": {"BudgetExhausted", "budget-run", v1alpha1.PhaseEscalated, "spent its token budget"},
+		"budget": {"BudgetExhausted", "budget-run", v1alpha1.PhaseEscalated, "spent its budget"},
 		"no PR":  {"Succeeded", "agent_finished", v1alpha1.PhaseNoOp, "no pull request"},
 		"lost":   {"Failed", "pod_lost", v1alpha1.PhaseEscalated, "sandbox was lost"},
```

- [ ] **Step 2: Run them; they fail**, each still reading `the run spent its token budget`

```bash
go test -race -count=1 ./internal/factory/narrate/
go test -race -count=1 -run TestEndings ./internal/factory/reconciler/
```

- [ ] **Step 3: Change the words**

```diff
--- a/internal/factory/reasons/reasons.go
+++ b/internal/factory/reasons/reasons.go
@@ -42,5 +42,5 @@ var table = map[string]Words{
 	"budget-person":               {Short: "the daily budget in dollars of the pers…", Long: "the daily budget in dollars of the person its next run is charged to is spent", Next: "wait for the reset at 00:00 UTC, or ask a maintainer to start it on their own budget"},
 	"budget-principal":            {Short: "the factory's daily budget in dollars i…", Long: "the factory's daily budget in dollars is spent", Next: ""},
-	"budget-run":                  {Short: "the run spent its token budget", Long: "the run spent its token budget", Next: "the run's work is saved on its branch: a maintainer comments `/factory retry` to continue from it; after a second stop at the budget, split the issue"},
+	"budget-run":                  {Short: "the run spent its budget", Long: "the run spent its budget", Next: "the run's work is saved on its branch: a maintainer comments `/factory retry` to continue from it; after a second stop at the budget, split the issue"},
 	"budget-task":                 {Short: "too little task budget left for a run", Long: "what is left of the task's budget, in tokens or dollars, is less than a whole run needs", Next: "split the issue into smaller ones, or start it again with a workflow whose budget is larger"},
 	"budget-upkeep":               {Short: "the upkeep daily budget is spent", Long: "the upkeep routines' daily budget in dollars is spent", Next: "nothing to do: it resumes after 00:00 UTC"},
```

- [ ] **Step 4: Regenerate the page's copy, and run everything again**

```bash
go run ./hack/gen-reasons.go    # web/src/reasons.ts: one line
task ui:build                   # internal/humanapi/ui/dist/
task ui:test
go test -race -count=1 ./internal/factory/reasons/ ./internal/factory/narrate/
go test -race -count=1 -run TestEndings ./internal/factory/reconciler/
```

- [ ] **Step 5: Commit**

```bash
git add internal/factory web/src/reasons.ts internal/humanapi/ui/dist
git commit -m "fix(factory): say a run spent its budget, in dollars or in tokens"
```

---

### Task 8: The full gate, and the cluster legs that need no key

Needs Docker, k3d and kind. No model, no GitHub App. **One command at a time.**

- [ ] **Step 1:** `task check`. Expected: exit 0.
- [ ] **Step 2:** the functions on macOS's Bash version, with another awk (the image is Alpine's, with BusyBox awk):

```bash
docker run --rm -v "$PWD:/w:ro" -w /w bash:3.2 bash -c '
  set -euo pipefail; . hack/demo/lib.sh; bash -n hack/demo/up.sh
  unset MODEL_PRICE_INPUT MODEL_PRICE_OUTPUT MODEL_PRICE_CACHE_READ
  demo_price_pick hack/demo/prices.yaml api.z.ai glm-5.3 ""
  demo_price_pick hack/demo/prices.yaml api.z.ai glm-5 ""
  demo_spending m "1.40 0.26 4.40" yours 0.02 ""; demo_spending m "" "" 1 "no price for m"'
```

Expected, with the list as committed: `list 1.40 0.26 4.40 <date>`, `ask`, then `capped at $0.02 a run and $0.06 a task` with its price line, then `no dollar cap: no price for m`.

- [ ] **Step 3:** the store starts and scrapes, on both kinds of cluster. Each prints `ok: the usage store is Ready and scrapes the model gateway`:

```bash
task chart:install:k3d
task chart:install:kind
task chart:install:k3d:netpol
```

If the store is Ready but the query gets no answer on one of them, the cluster's NetworkPolicy refuses the API server's proxy, not the scrape. Read the store from a pod labelled `app.kubernetes.io/name: agent-factory` instead, in the test; do not open the policy.

- [ ] **Step 4:** the meter prices real gateway series, and a run settles at the gateway's own cost:

```bash
task chart:metering:k3d    # ok: ... the meter prices them, and the PromQL throttle answers
task chart:usd:k3d         # settled within 1 % of the gateway's cost counter
task chart:intake:k3d
```

On `main`, the last one renders a factory config without `meter.query`, which the factory's parser refuses; the demo's meter fixes that.

- [ ] **Step 5:** Open PR 1 (**owner's go-ahead**). Its body says what a visitor gains, and lists what Task 9 still has to prove.

---

### Task 9: Live acceptance, on k3d and on kind

**The owner's part:** a model key with a few dollars on it, a public repository to use up, and the browser step that creates the GitHub App. Everything else can be run by an agent beside them. Expect to spend under $10.

- [ ] **Step 1: Use PR 1's own images and charts** (CI publishes them once `check` is green):

```bash
pr=$(gh pr view --json number --jq .number)
latest=$(git tag --list 'v*' --sort=-v:refname | head -1); base=${latest#v}
export MAKU_VERSION="v${base%.*}.$((${base##*.} + 1))-pr$pr.$(git rev-parse HEAD | cut -c1-8)"
echo "$MAKU_VERSION"
```

- [ ] **Step 2: Install on k3d** (**owner**: key, App). Acceptance 6: the time in the last message is under 900 s.

```bash
CLUSTER=k3d task demo
```

Expected, with a listed model: the `price` step shows the price and its date, Enter accepts it, and the end reads:

```text
  Spending:    capped at $1.00 a run and $3.00 a task
               (<model> at $<in> in / $<out> out per million, checked <date>)
```

- [ ] **Step 3: The key is in no run pod** (acceptance 5). Label the seeded `class:docs-links` issue `factory/ready`, wait for a pod in `agents`, and run this **while it lives**. The key never reaches a command line or the screen.

```bash
export KUBECONFIG="$PWD/.demo/kubeconfig"
key() { kubectl -n maku get secret demo-model -o json | jq -r '.data.apiKey | @base64d'; }
hit() { # LABEL: is the key in stdin?
  local f n; f=$(mktemp); cat >"$f"; n=$(($(wc -c <"$f")))
  if ((n == 0)); then echo "$1: nothing read"
  elif grep -aqF -f <(key) "$f"; then echo "$1: KEY FOUND"
  else echo "$1: absent ($n bytes)"; fi
  rm -f "$f"
}
pod=$(kubectl -n agents get pods -o name | head -1); echo "$pod"
key | hit "control"                                             # KEY FOUND: the search works
kubectl -n agents get "$pod" -o json | hit "spec"
kubectl -n agents get secrets,configmaps -o json |
  jq -r '.items[] | (.data // {})[] | ., (@base64d? // empty)' | hit "Secrets and ConfigMaps in agents"
for c in $(kubectl -n agents get "$pod" -o json | jq -r '.spec | ((.initContainers // []) + .containers)[].name'); do
  kubectl -n agents exec "$pod" -c "$c" -- sh -c 'cat /proc/[0-9]*/environ' 2>/dev/null | hit "$c: environment"
  dirs=$(kubectl -n agents get "$pod" -o json | jq -r --arg c "$c" '.spec | ((.initContainers // []) + .containers)[] | select(.name == $c) | .volumeMounts[].mountPath')
  # shellcheck disable=SC2086 # one word per directory
  kubectl -n agents exec "$pod" -c "$c" -- tar -chf - $dirs 2>/dev/null | hit "$c: mounted files"
done
```

Expected: `control: KEY FOUND`, and `absent` everywhere else, with bytes read for `spec`, `harness: environment` and `harness: mounted files`. `nothing read` is normal for a container without a shell or `tar`; its environment and mounts are then covered by the `spec` and `Secrets and ConfigMaps` lines. **Any other `KEY FOUND` stops Task 10**, and is reported before anything else.

- [ ] **Step 4: A cost below the cap, and the gate's verdict** (acceptance 2). When the task ends, the room shows a dollar figure (`$0.12 of $3.00 (4 %)`), not "spend settling". The pull request carries `maku/merge-gate` as pending, `shadow: would merge; a maintainer merges`. Compare with the store:

```bash
vm() { kubectl get --raw "/api/v1/namespaces/maku/services/demo-metrics:8428/proxy/api/v1/query?query=$(jq -rn --arg q "$1" '$q|@uri')"; }
vm 'sum(max_over_time(agentgateway_gen_ai_client_cost_usd_total[1h]))' | jq -r '.data.result[0].value[1]'
```

Expected: the gateway's own figure for all runs of the hour, within a few percent of the room's when one task ran.

- [ ] **Step 5: A run stops at its cap** (acceptance 3):

```bash
DEMO_MAX_USD=0.02 CLUSTER=k3d task demo
```

Then file a new `class:docs-links` issue and label it `factory/ready`. The scoper may stop first: the room then says that the scope was not checked, and the implementer starts anyway. Expected at the end: the room and the issue comment say `the run spent its budget`, the comment names the branch that holds the work, and what was spent is near $0.02 a run, above it by the last response at most. Note the exact words for Task 10.

- [ ] **Step 6: The store dies during a run** (deviation 3). `task demo` again for the $1 cap, label another issue, and while its implementer runs:

```bash
kubectl -n maku scale deploy/demo-metrics --replicas=0
kubectl -n maku logs deploy/agent-factory --since=5m | grep -i 'read usage'
kubectl -n maku scale deploy/demo-metrics --replicas=1
```

Expected: the run is not revoked, the factory logs that it could not read usage, and after the store is back the task ends with a cost.

- [ ] **Step 7: No price** (acceptance 4). Run `CLUSTER=k3d task demo` in a terminal, answer `n`, then Enter alone. With an unlisted model the first question does not come. Expected: `no dollar cap: no price for <model>` at the end; a labelled issue still finishes, and its room shows no dollar figure.
- [ ] **Step 8: The same on kind.** `task demo:down`, then `CLUSTER=kind task demo`, and steps 2 to 5 again. `task demo:down` when done.
- [ ] **Step 9: Report** the cost of each run in PR 1. The $1 default is a guess: if a seeded issue on a mid-priced model stops at it, say so and **let the owner choose** the new default after ten runs.

---

### Task 10: The quickstart page (PR 2)

Only after Task 9 step 3 found the key nowhere, and after a release carries PR 1.

**Files:**
- Modify: `website/content/docs/get-started/quickstart.md`

- [ ] **Step 1: Check the release**

```bash
git fetch --tags && git show "$(git tag --list 'v*' --sort=-v:refname | head -1):charts/agent-factory/templates/demo-metrics.yaml" >/dev/null && echo released
```

- [ ] **Step 2: Correct the page.** Shorter passages make room: the page is at 1,500 words today and at 1,498 after. In step 7 of "Watch the loop", use the words seen in Task 9 step 5 if they differ.

```diff
--- a/website/content/docs/get-started/quickstart.md
+++ b/website/content/docs/get-started/quickstart.md
@@ -8,5 +8,5 @@ aliases:
 ---
 
-**`task demo` runs the factory loop on your laptop in about 15 minutes: label an issue, watch a room of agents open a pull request on your repository, and read the merge gate's verdict.** It is a local demo, not production — see [what production adds](#what-production-adds). Only point it at a public repository you own on purpose.
+**`task demo` runs the factory loop on your laptop in about 15 minutes: label an issue, watch a room of agents open a pull request on your repository, and read the merge gate's verdict.** It is a local demo: see [what production adds](#what-production-adds). Only point it at a repository you own.
 
 ```bash
@@ -21,7 +21,7 @@ task demo          # or ./hack/demo/up.sh if Task is not installed
 | Tools | Docker with `buildx`, Helm, kubectl, `curl`, `jq`, and k3d or kind (k3d wins when both exist). [Task](https://taskfile.dev) is optional (`./hack/demo/up.sh` runs directly). `gh` (logged in) is optional and automates repository setup |
 | System | Linux or macOS (`amd64` and `arm64`, with Docker, Docker Desktop, OrbStack, or Colima). Runs use the default runtime (`runc`), not a sandbox |
-| GitHub | An account and a **public** repository: the agent can read the model key and the App's token, so the demo refuses private repositories |
-| Model | An OpenAI-compatible base URL, model name and API key (one model serves every role) |
-| Network | Access to `ghcr.io/smana` and the GitHub API (60 unauthenticated requests/hour is enough) |
+| GitHub | An account and a **public** repository: the agent can read the App's token, so the demo refuses private ones |
+| Model | An OpenAI-compatible base URL, model name and API key (one model serves every role). |
+| Network | Access to `ghcr.io/smana` and the GitHub API |
 
 ## Run it
@@ -33,8 +33,9 @@ task demo          # or ./hack/demo/up.sh if Task is not installed
 | preflight | Checks tools, settles `MAKU_VERSION`, and picks k3d or kind |
 | model | Prompts for base URL, model name and API key (not echoed) |
-| GitHub App | Opens a local browser flow (`127.0.0.1`) to create a private, webhook-free GitHub App (actions, contents, issues, pull requests and statuses write; checks and metadata read) and receives its key. Skipped if you supply an existing App |
-| repository | With `gh` admin access, creates `DEMO_REPO` from [`Smana/maku-demo`](https://github.com/Smana/maku-demo), seeds labels (`factory/ready`, `class:docs-links`, `documentation`), issues, and the `maku-demo` ruleset (PRs + `ci` required); without `gh`, prints the template link and manual steps. Prompts you to install the App on `DEMO_REPO` |
+| price | Finds the model in `hack/demo/prices.yaml`, or asks. With no price, runs keep their token limits only |
+| GitHub App | Opens a local browser flow (`127.0.0.1`) to create a private, webhook-free GitHub App (actions, contents, issues, pull requests and statuses write; checks and metadata read) and receives its key. |
+| repository | With `gh` admin access, creates `DEMO_REPO` from [`Smana/maku-demo`](https://github.com/Smana/maku-demo), seeds labels (`factory/ready`, `class:docs-links`, `documentation`), issues, and the `maku-demo` ruleset (PRs + `ci` required); without `gh`, prints the manual steps. Prompts you to install the App on `DEMO_REPO` |
 | cluster | Creates `maku-demo` (kubeconfig in `.demo/`) or uses `CLUSTER=current` |
-| install | Installs `charts/agent-factory-crds` and `charts/agent-factory -f values-demo.yaml` (images pinned by digest), including the model gateway (`agentgateway`, +128 MiB request per component; anonymous apiserver auth on k3d), and waits for rollout |
+| install | Installs `charts/agent-factory-crds` and `charts/agent-factory -f values-demo.yaml`, including the model gateway (`agentgateway`, +128 MiB request per component; anonymous apiserver auth on k3d) and a one-day usage store, and waits for rollout |
 | room page | Port-forwards the broker to `http://localhost:8080` in the background and prints the room URL and issue to label |
 
@@ -43,5 +44,7 @@ The repository's default branch must contain `.github/agent-factory.yaml` with `
 | Variable | Default | Meaning |
 |---|---|---|
-| `MODEL_BASE_URL`, `MODEL_NAME`, `MODEL_API_KEY` | asked | OpenAI-compatible endpoint, model name, and key (saved mode `0600` in `.demo/`, readable by the run pod) |
+| `MODEL_BASE_URL`, `MODEL_NAME`, `MODEL_API_KEY` | asked | OpenAI-compatible endpoint, model name, and key (saved mode `0600` in `.demo/`; the gateway holds it, not the runs) |
+| `DEMO_MAX_USD` | `1` | Dollars one run may spend; a task gets three times that |
+| `MODEL_PRICE_INPUT`, `MODEL_PRICE_OUTPUT`, `MODEL_PRICE_CACHE_READ` | listed, else asked | Dollars per million tokens |
 | `DEMO_REPO` | asked | Public `owner/name`, created from `Smana/maku-demo` when absent |
 | `DEMO_LOGIN` | `gh` login, else asked | GitHub login allowed to trigger tasks |
@@ -61,15 +64,16 @@ The repository's default branch must contain `.github/agent-factory.yaml` with `
 3. `<slug>[bot]` opens a pull request on your repository and `ci` runs.
 4. The gate posts **`maku/merge-gate`** with the class and reason. On the first run `docs-links` is in [shadow]({{< relref "/docs/concepts/glossary.md#glossary" >}}): the status stays `pending` (`shadow: would merge; a maintainer merges`) and only a factory merge posts `success`. Merge it yourself if you wish.
-5. The second seeded issue carries `documentation` rather than `class:docs-links`, so the gate classes it `review` for a human merge: approve-to-merge is on in the demo, so a maintainer's approval of the pull request's current head merges it. On an escalated task, a maintainer can comment `/factory retry` on the issue (polled every 5 minutes).
-6. For an unattended merge, run `DEMO_LIVE=1 task demo`, then file a **new** `class:docs-links` issue (such as fixing another Markdown link) and add `factory/ready`. Once `ci` passes, the gate merges it.
+5. The second seeded issue carries `documentation` rather than `class:docs-links`, so the gate classes it `review`: a maintainer's approval of the pull request's current head merges it. On an escalated task, a maintainer can comment `/factory retry` on the issue.
+6. For an unattended merge, run `DEMO_LIVE=1 task demo`, then label a **new** `class:docs-links` issue. Once `ci` passes, the gate merges it.
+7. Optional: to see the cap work, run `DEMO_MAX_USD=0.02 task demo`, then label a new issue. The room and the issue say that the run spent its budget, and what it cost. `task demo` restores $1.
 
 ## What production adds
 
-The demo installs the production chart with `-f values-demo.yaml` (`demoValues: true`). It exercises intake, roles, rooms and the merge gate while omitting production isolation and identity seams:
+The demo installs the production chart with `-f values-demo.yaml` (`demoValues: true`). It leaves out production's isolation and identity:
 
 | In the demo | In production |
 |---|---|
 | One GitHub App shared by the factory, merger and runs; runs can read its token and `maku/merge-gate` is advisory | Separate read-only factory App and merger App, per-role run tokens (reviewers cannot push), and a [required merge-gate ruleset]({{< relref "/docs/concepts/factory.md#branch-protection-for-the-merge-gate" >}}) |
-| Provider API key reachable from runs; no meter or USD caps | Model gateway holds provider keys outside the sandbox, pins the judge's model via the identity proxy, meters tokens, and enforces per-run, fleet and per-person budgets |
+| Model gateway holds the provider key; dollar caps per run and task, when the model has a price | The same, plus fleet and per-person budgets, your metrics backend, and the judge's model pinned by the identity proxy |
 | Default `runc` runtime ("Not sandboxed") and open run egress | Agent Substrate sandbox (gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`; `pod` mode fallback) and default-deny egress with per-run FQDN allow-lists |
 | Room tools on `:8090` via `tokenreview` (`MCP_BARE_SERVER`, `MCP_READ_ONLY_TOOLS`) | Agent gateway authenticating `:8090` and injecting the MCP key |
@@ -91,14 +95,14 @@ Delete the GitHub repository and App yourself on GitHub. Under `CLUSTER=current`
 | Symptom | Cause and fix |
 |---|---|
-| "could not resolve a Maku release version ..." | Shallow clone or tarball without GitHub access: set `MAKU_VERSION=vX.Y.Z` to a published release tag or check connectivity to `api.github.com` |
+| "could not resolve a Maku release version ..." | No release tag found: set `MAKU_VERSION=vX.Y.Z`, or check access to `api.github.com` |
 | `mise ERROR ... mise.toml are not trusted` | Only affects shells using `mise`: run `mise trust` in the cloned directory |
-| `curl: (22) ... 404` / "could not fetch maku <version>" on the App step | Expected until a release ships `maku demo app`: the script falls back to `go run ./cmd/maku demo app` (needs Go on `PATH`), or pass `GITHUB_APP_ID`, `GITHUB_APP_KEY_FILE` and `DEMO_SLUG` |
+| `curl: (22) ... 404` / "could not fetch maku <version>" on the App step | Put Go on `PATH` for the fallback, or pass an existing App |
 | "the repository is private" or GitHub API rate-limit error | Use a public `DEMO_REPO`; authenticate with `gh` or `GITHUB_TOKEN` if rate-limited |
 | "<deployment> did not roll out" | Inspect the printed pod logs; commonly `MAKU_VERSION` is older than the chart |
 | Missing `.github/agent-factory.yaml` or `gh` lacks admin rights | Commit `factory: demo` in `.github/agent-factory.yaml` on the default branch; create labels, issues and the ruleset manually if not admin |
 | Factory log shows `a repository is not wired yet` (401/404) | Install the GitHub App on `DEMO_REPO`; the factory connects within a minute |
-| "a previous run left a half-made App" or no terminal for browser flow | Delete the unfinished App and retry in a terminal, or pass `GITHUB_APP_ID`, `GITHUB_APP_KEY_FILE` and `DEMO_SLUG` |
+| "a previous run left a half-made App" or no terminal for browser flow | Delete the unfinished App and retry in a terminal, or pass an existing App |
 | Context mismatch or missing `DEMO_CONFIRM_CONTEXT` (`CLUSTER=current`) | Re-confirm the active kubeconfig context, or set `DEMO_CONFIRM_CONTEXT=<context>` |
-| Cluster `maku-demo` already exists, port `8080` busy, or nodes not Ready | Free port `8080`, set another `CLUSTER`, or run `task demo:down` and retry |
+| Cluster `maku-demo` already exists, port `8080` busy, or nodes not Ready | Free the port, or run `task demo:down` and retry |
 | `docker buildx` missing or image not found | Install `buildx`, or set `MAKU_VERSION` to a published tag |
-| Nothing happens after labelling | Ensure `DEMO_LOGIN` added `factory/ready`; the issue poll runs every 15 seconds |
+| Nothing happens after labelling | Ensure `DEMO_LOGIN` added `factory/ready` |
```

- [ ] **Step 3: Check it**

```bash
task docs    # no "over ceiling", no dead link
```

- [ ] **Step 4: Commit**

```bash
git add website/content/docs/get-started/quickstart.md
git commit -m "docs(quickstart): say what the demo caps, and what holds the provider key"
```

---

## Coverage of the spec

| Spec | Where |
|---|---|
| D1, the store; refused in production; one definition | Tasks 2 and 3 |
| D2, the price's order; never a similar name | Tasks 4 and 6 |
| D3, the cap on every tier; seeing it work | Tasks 5, 9 (step 5) and 10 |
| D4, the last message | Tasks 4 and 6 |
| D5, the page, after proof | Tasks 9 (step 3) and 10 |
| Failure cases | Store not ready: Task 6. Store dies: Task 9 step 6. No usage: deviation 4. Existing `.demo/`: Task 6 |
| Acceptance 1 | Tasks 2 to 6 |
| Acceptance 2 to 6 | Task 9 |

## For the owner to decide

1. **The price list:** six lines, DeepSeek, OpenAI and Z.ai. Which models should a visitor find there?
2. **PR 2 waits for a release.** The alternative is to describe on the page what the last release does not do yet.
