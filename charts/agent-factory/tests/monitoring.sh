#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Render every rule with production-shaped values, check it with promtool, and evaluate every alert
# in tests/monitoring/*.test.yaml. annotations.test.yaml alone compares annotations exactly.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
command -v promtool >/dev/null || { echo "FAIL: promtool is not installed (mise install)" >&2; exit 1; }
helm dependency build . >/dev/null
digest='v0.0.0@sha256:0000'
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
gwargs=(--set maku.broker.image.tag=$digest --set maku.runController.image.tag=$digest
  --set maku.runController.images.harness.tag=$digest --set maku.runController.images.bridge.tag=$digest
  --set maku-factory.image.tag=$digest -f values-demo.yaml --set demo.model.apiKey=k1
  --set maku-gateway.identity.issuer=https://kubernetes.default.svc.cluster.local --set maku-gateway.providers.demo.host=api.example.test
  -f tests/metering-values.yaml
  --set maku-gateway.aliases.public.agent-default.model=echo-default --set maku-gateway.aliases.public.tier-light.model=echo-light
  --set-json 'maku-gateway.metrics.allowFrom=[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"monitoring"}}}]'
  --set demo.githubApp.id=123 --set demo.githubApp.privateKey=pem1
  --set maku.broker.human.mode=oidc --set maku.broker.human.issuer=https://idp.example.test
  --set maku.networkPolicies.mode=kubernetes
  --set maku.broker.roomTools.knowledge.url=http://runlore.runlore.svc.cluster.local:8080/mcp
  --set-json 'maku.broker.roomTools.knowledge.networkPolicy.to=[{"podSelector":{"matchLabels":{"app.kubernetes.io/name":"runlore"}}}]'
  --set-json 'maku.networkPolicies.kubernetes.metricsFrom=[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"monitoring"}}}]'
  --set monitoring.serviceMonitor.enabled=true --set monitoring.prometheusRule.enabled=true
  --set monitoring.rateLimit.domain=agent-router --set monitoring.rateLimit.podPrefix=agent-ratelimit
  --set monitoring.traces.collectorJob=trace-collector
  --set monitoring.prometheusRule.kubeStateMetrics=true --set monitoring.prometheusRule.docsURL=https://docs.example.test
  -f values-slack.example.yaml --set expose.mode=none --set slack.networkPolicy.mode=kubernetes --set slack.issuerURL=https://idp.example.test
  --set-json 'slack.networkPolicy.from=[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"gateway"}}}]')
helm template af . -n maku "${gwargs[@]}" --set monitoring.dashboards.logs.type=victorialogs >"$tmp/render.yaml"
yq ea 'select(.kind == "PrometheusRule" and .metadata.name == "maku") | .spec' "$tmp/render.yaml" >"$tmp/rules-annotated.yaml"
yq ea 'select(.kind == "VMRule" and .metadata.name == "maku-logs") | .spec' "$tmp/render.yaml" >"$tmp/logs-rules.yaml" # LogsQL: promtool does not parse it
fail=0
groups="$(yq '[.groups[].name] | join(" ")' "$tmp/rules-annotated.yaml")"
[[ $groups == "maku-recording maku-rooms maku-factory maku-run-path maku-slack maku-gateway maku-budgets maku-traces" ]] || { echo "FAIL: the production-shaped groups are '$groups'" >&2; fail=1; }
want="$(yq ea '[.rules[] | (.alert // .record)] | sort | join(" ")' files/rules/*.yaml)"
got="$(yq '[.groups[].rules[] | (.alert // .record)] | sort | join(" ")' "$tmp/rules-annotated.yaml")"
[[ $got == "$want" ]] || { echo "FAIL: the production-shaped render drops rules: got '$got', want '$want'" >&2; fail=1; }
promtool check rules "$tmp/rules-annotated.yaml" >/dev/null || { echo "FAIL: promtool check rules" >&2; fail=1; }
# The contract alert's route selector follows the routes the gateway chart really renders.
routes="$(helm template af . -n maku "${gwargs[@]}" | yq ea -r 'select(.kind == "HTTPRoute") | "maku/" + .metadata.name' -)"
sel="$(yq '.groups[].rules[] | select(.alert == "AgentRouterMetricContractBroken") | .expr' "$tmp/rules-annotated.yaml" | grep -oE 'route!~"[^"]+"' | head -1 | sed -E 's/route!~"(.*)"/\1/')"
[[ -n $sel ]] || { echo "FAIL: AgentRouterMetricContractBroken has no route!~ selector" >&2; fail=1; }
n_models=$(grep -vcE "^(${sel})$" <<<"$routes" || true)
n_lists=$(grep -cE "^(${sel})$" <<<"$routes" || true)
[[ $n_models -ge 2 && $n_lists -ge 1 ]] || { echo "FAIL: the contract alert's route selector does not split the gateway's routes into model and list routes ($n_models, $n_lists): $routes" >&2; fail=1; }
grep -E "^(${sel})$" <<<"$routes" | grep -qvE -- '-list$' && { echo "FAIL: the contract alert leaves out a route that is not a list route" >&2; fail=1; }
# Each runbook_url names a page of the documentation site and a heading on it: a renamed page or
# section fails here, not under an alert at night.
docs=../../website/content/docs
slugs() { # the headings of a page, as the site ids them: {#id}, else the lowercased text with dashes; a # line in a code fence is none
  awk '/^ *(```|~~~)/ { fence = !fence; next } !fence' "$1" | sed -nE 's/^#{1,6} +(.*)$/\1/p' |
    sed -E 's/.*\{#([A-Za-z0-9_-]+)\}[[:space:]]*$/\1/; t; s/[^A-Za-z0-9 _-]//g; s/ /-/g' | tr '[:upper:]' '[:lower:]'
}
[[ "$(printf '%s\n' '## A page' '```bash' '# a comment' '```' '## Its end {#end}' | slugs /dev/stdin | paste -sd' ')" == "a-page end" ]] ||
  { echo "FAIL: slugs reads a comment in a code fence as a heading" >&2; fail=1; }
urls="$(yq '.groups[].rules[] | .annotations.runbook_url // ""' "$tmp/rules-annotated.yaml" "$tmp/logs-rules.yaml" | grep -vxe '' -e '---' | sort -u)"
[[ "$(yq '.groups[].rules[] | select(.alert == "AgentCacheMarkerMissing") | .annotations.runbook_url' "$tmp/logs-rules.yaml")" == http* ]] || { echo "FAIL: the VMRule's AgentCacheMarkerMissing has no runbook_url" >&2; fail=1; }
while IFS= read -r u; do
  path="${u#https://docs.example.test/}" page="${u#https://docs.example.test/}"
  page="${page%%#*}" page="${page%/}"
  file="$docs/$page.md"; [[ -f $file ]] || file="$docs/$page/_index.md"
  [[ $path == */#* && -f $file ]] && slugs "$file" | grep -qxF "${path#*#}" || { echo "FAIL: runbook_url $path is no heading of the site" >&2; fail=1; }
done <<<"$urls"
yq 'del(.groups[].rules[].annotations)' "$tmp/rules-annotated.yaml" >"$tmp/rules.yaml"
for a in $(yq '.groups[].rules[] | .alert // ""' "$tmp/rules.yaml"); do
  grep -qE "alertname: $a\b" tests/monitoring/*.test.yaml || { echo "FAIL: no promtool test evaluates $a" >&2; fail=1; }
done
cp tests/monitoring/*.test.yaml "$tmp/"
(cd "$tmp" && promtool test rules ./*.test.yaml) || { echo "FAIL: promtool test rules" >&2; fail=1; }
[[ $fail == 0 ]] || exit 1
echo "agent-factory monitoring checks passed"
