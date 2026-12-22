#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# The Slack App's chart (plan v4 step 6, Task 14; D20, EX7; chat Phase 2 Task 8): one replica, its
# Secrets by name, restricted, the config the App's strict loader accepts. Socket Mode by default, with
# no public port; the Events API on request. Under both: no Kubernetes API access (no token, no Role,
# no apiserver egress) and no Slack signing secret, which is maku-broker's.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
digest='v0.0.0@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef'
base=(--set "image.tag=$digest" --set issuerURL=https://idp.example.test --set roomsURL=https://rooms.example.test
      --set config.teamID=T0123ABCD --set-json 'config.channels={"C0123ABCD":{"repositories":["owner/repo"],"maxCostUSD":2}}')
fail=0
out=''
jkind() {
  yq ea -o=json -I0 "select(.kind == \"$1\")" - <<<"$out" | jq -s -e "map($2) | (length > 0 and all)" >/dev/null 2>&1 || { echo "FAIL: $3" >&2; fail=1; }
}
none() { # none YQ_SELECT MSG: nothing in the render matches
  [[ -z $(yq ea "$1" - <<<"$out") ]] || { echo "FAIL: $2" >&2; fail=1; }
}
nogrep() { # nogrep TEXT MSG: the text appears nowhere in the render
  ! grep -qF -- "$1" <<<"$out" || { echo "FAIL: $2" >&2; fail=1; }
}
bad() {
  local want="$1" msg; shift
  msg="$(helm template s . -n agent-system "$@" 2>&1 >/dev/null || true)"
  grep -qF -- "$want" <<<"$msg" || { echo "FAIL: the render does not fail with \"$want\" (got: $msg)" >&2; fail=1; }
}
cfgof() { yq 'select(.metadata.name == "factory-slack-app-config") | .data."config.yaml"' - <<<"$out"; }
d='select(.metadata.name == "factory-slack-app")'
# zero-k8s (both transports): no token, no Role, no thread map, no signing secret, no apiserver
zerok8s() { # zerok8s LABEL
  jkind ServiceAccount "$d | .automountServiceAccountToken == false" "$1: the ServiceAccount mounts no token"
  jkind Deployment "$d | .spec.template.spec.automountServiceAccountToken == false" "$1: the pod mounts no ServiceAccount token"
  none 'select(.kind == "Role" or .kind == "RoleBinding" or .kind == "ClusterRole" or .kind == "ClusterRoleBinding") | .kind' "$1: a Role or RoleBinding renders"
  nogrep factory-slack-threads "$1: the thread map ConfigMap (factory-slack-threads) renders"
  nogrep signing-secret "$1: signing-secret appears in the render"
  nogrep signingSecret "$1: a signingSecret key appears in the render"
  nogrep kube-apiserver "$1: an apiserver egress renders"
  ! grep -qE 'port: "?6443' <<<"$out" || { echo "FAIL: $1: the apiserver's 6443 renders" >&2; fail=1; }
}

# Socket Mode, the default
out="$(helm template s . -n agent-system "${base[@]}")"
jkind Deployment "$d | .spec.replicas == 1 and .spec.strategy.type == \"Recreate\"" 'one replica (R26), recreated'
jkind Deployment "$d | ([.spec.template.spec.volumes[] | select(.secret) | {(.name): .secret}] | add) == {\"slack\": {\"secretName\": \"factory-slack-app\", \"defaultMode\": 440, \"items\": [{\"key\": \"app-token\", \"path\": \"app-token\"}, {\"key\": \"bot-token\", \"path\": \"bot-token\"}, {\"key\": \"bot-user-id\", \"path\": \"bot-user-id\"}]}, \"principal\": {\"secretName\": \"factory-slack-principal\", \"defaultMode\": 440}, \"webhook\": {\"secretName\": \"room-broker-webhook-slack-app\", \"defaultMode\": 440}}" 'socket: app-token, bot-token and bot-user-id projected from slackSecret, nothing else of it; the other two whole, mode 0440'
jkind Deployment "$d | .spec.template.spec | (.securityContext.runAsUser == 65532 and .securityContext.fsGroup == 65532 and .securityContext.runAsNonRoot and .containers[0].securityContext.readOnlyRootFilesystem and .containers[0].securityContext.allowPrivilegeEscalation == false and .containers[0].securityContext.capabilities.drop == [\"ALL\"])" 'restricted: 65532, read-only root, no capabilities'
jkind Deployment "$d | .spec.template.spec.containers[0] | (.livenessProbe.httpGet.port == \"metrics\" and .readinessProbe.httpGet.port == \"metrics\" and .resources.limits.memory != null and .resources.requests.cpu != null)" 'probes on metrics; requests and limits'
jkind Deployment "$d | .spec.template.spec.containers[0].image == \"ghcr.io/smana/maku-slack:$digest\"" 'the image by digest'
jkind Deployment "$d | .spec.template.metadata.annotations[\"checksum/config\"] | test(\"^[0-9a-f]{64}$\")" 'a config change rolls the pod'
jkind Deployment "$d | ([.spec.template.spec.containers[0].ports[] | .name + \":\" + (.containerPort | tostring)] | join(\",\")) == \"webhooks:8081,metrics:9090\"" 'socket: the container opens webhooks 8081 and metrics 9090, no events port'
jkind Service "$d | ([.spec.ports[] | .name + \":\" + (.port | tostring)] | join(\",\")) == \"webhooks:8081,metrics:9090\"" 'socket: the Service has webhooks 8081 and metrics 9090, no public port'
zerok8s socket
cfg="$(cfgof)"
yq -o=json -I0 '.' <<<"$cfg" | jq -e '. == {"transport": "socket", "appTokenFile": "/etc/factory-slack-app/slack/app-token",
  "botTokenFile": "/etc/factory-slack-app/slack/bot-token",
  "botUserIDFile": "/etc/factory-slack-app/slack/bot-user-id", "webhookKeyFile": "/etc/factory-slack-app/webhook/signing-key",
  "clientIDFile": "/etc/factory-slack-app/principal/client-id", "clientSecretFile": "/etc/factory-slack-app/principal/client-secret",
  "projectIDFile": "/etc/factory-slack-app/principal/project-id", "issuerURL": "https://idp.example.test",
  "brokerURL": "http://room-broker.agent-system.svc.cluster.local:8080", "roomsURL": "https://rooms.example.test",
  "teamID": "T0123ABCD", "channels": {"C0123ABCD": {"repositories": ["owner/repo"], "maxCostUSD": 2}}}' >/dev/null ||
  { echo "FAIL: socket: the config holds every file where its mount puts it, the app token, the three addresses, no namespace: $cfg" >&2; fail=1; }
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
printf '%s\n' "$cfg" >"$tmp/zitadel.yaml"

# the Events API
out="$(helm template s . -n agent-system "${base[@]}" --set transport=events)"
jkind Deployment "$d | [.spec.template.spec.volumes[] | select(.name == \"slack\") | .secret] == [{\"secretName\": \"factory-slack-app\", \"defaultMode\": 440, \"items\": [{\"key\": \"bot-token\", \"path\": \"bot-token\"}, {\"key\": \"bot-user-id\", \"path\": \"bot-user-id\"}]}]" 'events: bot-token and bot-user-id projected, no app-token'
jkind Deployment "$d | ([.spec.template.spec.containers[0].ports[] | .name + \":\" + (.containerPort | tostring)] | join(\",\")) == \"events:8080,webhooks:8081,metrics:9090\"" 'events: the container opens events 8080'
jkind Service "$d | ([.spec.ports[] | .name + \":\" + (.port | tostring)] | join(\",\")) == \"events:8080,webhooks:8081,metrics:9090\"" 'events: the Service has events 8080, webhooks 8081, metrics 9090'
zerok8s events
cfgof >"$tmp/events.yaml"
yq -o=json -I0 '.' "$tmp/events.yaml" | jq -e '.transport == "events" and (has("appTokenFile") | not) and (has("namespace") | not)' >/dev/null ||
  { echo "FAIL: events: transport events, no appTokenFile, no namespace" >&2; fail=1; }

# generic preset: no project id, its own token request keys
out="$(helm template s . -n agent-system "${base[@]}" --set preset=generic --set audience=maku-api --set-json 'scopes=["agents"]' \
  --set brokerURL=http://room-broker.maku.svc.example.test:8080 --set clusterDomain=example.test)"
cfgof >"$tmp/generic.yaml"
yq -o=json -I0 '.' "$tmp/generic.yaml" | jq -e '(has("projectIDFile") | not) and .preset == "generic" and .audience == "maku-api" and .scopes == ["agents"] and .brokerURL == "http://room-broker.maku.svc.example.test:8080"' >/dev/null ||
  { echo "FAIL: generic: no projectIDFile, the preset's keys, the set brokerURL, config verbatim" >&2; fail=1; }
# upkeep-only channel with digest schedule: no interactive repositories/maxCostUSD required
out="$(helm template s . -n agent-system --set "image.tag=$digest" --set issuerURL=https://idp.example.test --set roomsURL=https://rooms.example.test \
  --set config.teamID=T0123ABCD \
  --set-json 'config.channels={"C0123UPKEEP":{"upkeep":{"repositories":["owner/repo"],"routines":["dead-links"],"notify":["room.pr_opened","routine.paused"],"digest":{"cron":"0 9 * * 1"}}}}')"
cfgof >"$tmp/upkeep.yaml"
yq -o=json -I0 '.' "$tmp/upkeep.yaml" | jq -e '.channels.C0123UPKEEP.upkeep.digest.cron == "0 9 * * 1" and .channels.C0123UPKEEP.upkeep.repositories == ["owner/repo"]' >/dev/null ||
  { echo "FAIL: upkeep channel config did not render as expected" >&2; fail=1; }
# DM only: no channels, the DM feed, the adapter's own switches verbatim
out="$(helm template s . -n agent-system --set "image.tag=$digest" --set issuerURL=https://idp.example.test --set roomsURL=https://rooms.example.test \
  --set config.teamID=T0123ABCD --set config.dmFeedChannel=C0123FEED --set config.allowUnsignedDecisions=true --set config.confirmTTL=5m)"
cfgof >"$tmp/dm.yaml"
yq -o=json -I0 '.' "$tmp/dm.yaml" | jq -e '(has("channels") | not) and .dmFeedChannel == "C0123FEED" and .allowUnsignedDecisions == true and .confirmTTL == "5m"' >/dev/null ||
  { echo "FAIL: DM only: no channels, dmFeedChannel, allowUnsignedDecisions and confirmTTL verbatim" >&2; fail=1; }
# intents: a YAML 1.1 on/off (a bool once Helm reads it) renders back as the quoted word
printf '%s\n' 'config:' '  channels:' '    C0123ON: {repositories: [owner/repo-on], maxCostUSD: 2, intents: on}' \
  '    C0123OFF: {repositories: [owner/repo-off], maxCostUSD: 2, intents: off}' '    C0123SH: {repositories: [owner/repo-sh], maxCostUSD: 2, intents: shadow}' >"$tmp/intents-values.yaml"
out="$(helm template s . -n agent-system "${base[@]:0:8}" -f "$tmp/intents-values.yaml")"
cfgof >"$tmp/intents.yaml"
for want in 'intents: "on"' 'intents: "off"' 'intents: shadow'; do
  grep -qF -- "$want" "$tmp/intents.yaml" || { echo "FAIL: intents: the config lacks $want: $(cat "$tmp/intents.yaml")" >&2; fail=1; }
done
# v6 multiplayer channel keys: feedMode (including bare YAML 1.1 off), syncTeamComments, projectCards
printf '%s\n' 'config:' '  channels:' \
  '    C0123ALL: {repositories: [owner/repo-all], maxCostUSD: 2, feedMode: all, syncTeamComments: true, projectCards: true}' \
  '    C0123QUIET: {repositories: [owner/repo-quiet], maxCostUSD: 2, feedMode: quiet, syncTeamComments: false, projectCards: false}' \
  '    C0123OFF: {repositories: [owner/repo-all], maxCostUSD: 2, feedMode: off}' >"$tmp/v6-values.yaml"
out="$(helm template s . -n agent-system "${base[@]:0:8}" -f "$tmp/v6-values.yaml")"
cfgof >"$tmp/v6.yaml"
grep -qF -- 'feedMode: "off"' "$tmp/v6.yaml" || { echo "FAIL: v6: bare feedMode: off did not render quoted: $(cat "$tmp/v6.yaml")" >&2; fail=1; }
yq -o=json -I0 '.' "$tmp/v6.yaml" | jq -e '.channels.C0123ALL.feedMode == "all" and .channels.C0123ALL.syncTeamComments == true and .channels.C0123ALL.projectCards == true and .channels.C0123QUIET.feedMode == "quiet" and .channels.C0123QUIET.syncTeamComments == false and .channels.C0123QUIET.projectCards == false and .channels.C0123OFF.feedMode == "off"' >/dev/null ||
  { echo "FAIL: v6 channel flags did not render as expected: $(cat "$tmp/v6.yaml")" >&2; fail=1; }
(cd ../.. && go run ./charts/maku-core/tests/loadconfig slack-app "$tmp/zitadel.yaml" "$tmp/events.yaml" "$tmp/generic.yaml" "$tmp/upkeep.yaml" "$tmp/dm.yaml" "$tmp/intents.yaml" "$tmp/v6.yaml") || fail=1

# global.slack inheritance (umbrella one-toggle): inherits transport, teamID, dmFeedChannel,
# allowUnsignedDecisions; ignores global.slack.signingSecret (broker-only); local values win.
out="$(helm template s . -n agent-system --set "image.tag=$digest" --set issuerURL=https://idp.example.test --set roomsURL=https://rooms.example.test \
  --set global.slack.enabled=true --set global.slack.teamID=T99GLOBAL --set global.slack.transport=events \
  --set global.slack.dmFeedChannel=C99FEED --set global.slack.allowUnsignedDecisions=true \
  --set global.slack.signingSecret.existingSecret=factory-slack-signing)"
jkind Deployment "$d | ([.spec.template.spec.containers[0].ports[] | .name + \":\" + (.containerPort | tostring)] | join(\",\")) == \"events:8080,webhooks:8081,metrics:9090\"" 'global.slack: inherits transport events'
jkind Service "$d | ([.spec.ports[] | .name + \":\" + (.port | tostring)] | join(\",\")) == \"events:8080,webhooks:8081,metrics:9090\"" 'global.slack: Service inherits transport events'
zerok8s 'global.slack events'
cfgof >"$tmp/global-events.yaml"
yq -o=json -I0 '.' "$tmp/global-events.yaml" | jq -e '.transport == "events" and .teamID == "T99GLOBAL" and .dmFeedChannel == "C99FEED" and .allowUnsignedDecisions == true and (has("appTokenFile") | not)' >/dev/null ||
  { echo "FAIL: global.slack: config did not inherit fields: $(cat "$tmp/global-events.yaml")" >&2; fail=1; }
out="$(helm template s . -n agent-system --set "image.tag=$digest" --set issuerURL=https://idp.example.test --set roomsURL=https://rooms.example.test \
  --set global.slack.enabled=true --set global.slack.teamID=T99GLOBAL --set global.slack.transport=events \
  --set global.slack.dmFeedChannel=C99FEED --set global.slack.allowUnsignedDecisions=true \
  --set transport=socket --set config.teamID=T01LOCAL --set config.dmFeedChannel=C01LOCAL --set config.allowUnsignedDecisions=false)"
cfgof >"$tmp/global-override.yaml"
yq -o=json -I0 '.' "$tmp/global-override.yaml" | jq -e '.transport == "socket" and .teamID == "T01LOCAL" and .dmFeedChannel == "C01LOCAL" and .allowUnsignedDecisions == false and .appTokenFile == "/etc/factory-slack-app/slack/app-token"' >/dev/null ||
  { echo "FAIL: global.slack: local values did not win: $(cat "$tmp/global-override.yaml")" >&2; fail=1; }
zerok8s 'global.slack local override'
(cd ../.. && go run ./charts/maku-core/tests/loadconfig slack-app "$tmp/global-events.yaml" "$tmp/global-override.yaml") || fail=1
# fail closed
bad 'image.tag is <version>@sha256:<digest>' --set image.tag=v1 "${base[@]:2}"
bad 'roomsURL is required' "${base[@]}" --set roomsURL=
bad 'issuerURL is required' "${base[@]}" --set issuerURL=
bad 'config.brokerURL: the chart derives it' "${base[@]}" --set config.brokerURL=http://x
bad 'config.transport: the chart derives it' "${base[@]}" --set config.transport=socket
bad 'config.appTokenFile: the chart derives it' "${base[@]}" --set config.appTokenFile=/x
bad "at '/transport': value must be one of" "${base[@]}" --set transport=webhooks
bad "at '/config/channels/C0123ABCD/feedMode': value must be one of" "${base[@]}" --set config.channels.C0123ABCD.feedMode=loud
bad 'maku-broker' "${base[@]}" --set signingSecret=factory-slack-signing
bad 'maku-broker' "${base[@]}" --set config.signingSecretFile=/etc/factory-slack-app/slack/signing-secret
helm template s . -n agent-system --set e2e.unpinnedImages=true --set image.tag=e2e "${base[@]:2}" >/dev/null || { echo 'FAIL: e2e.unpinnedImages admits a plain tag' >&2; fail=1; }
# the support floor (D26)
msg="$(helm template s . "${base[@]}" --kube-version 1.29.0 2>&1 >/dev/null || true)"
grep -qF kubeVersion <<<"$msg" || { echo "FAIL: Kubernetes 1.29 renders" >&2; fail=1; }

out="$(helm template s . -n agent-system "${base[@]}" --set-json 'extraEnv=[{"name":"SSL_CERT_FILE","value":"/ca/ca.crt"}]' \
  --set-json 'extraVolumes=[{"name":"ca","secret":{"secretName":"idp-ca"}}]' --set-json 'extraVolumeMounts=[{"name":"ca","mountPath":"/ca"}]')"
jkind Deployment "$d | .spec.template.spec.containers[0].env == [{\"name\": \"SSL_CERT_FILE\", \"value\": \"/ca/ca.crt\"}] and (.spec.template.spec.volumes | map(.name) | index(\"ca\")) != null and (.spec.template.spec.containers[0].volumeMounts | map(.name) | index(\"ca\")) != null" 'extraEnv, extraVolumes and extraVolumeMounts reach the App'

# Task 16 (D6): the App's default-deny, per mode and transport, exactly the flows docs/slack.md lists. Off (none), none.
out="$(helm template s . -n agent-system "${base[@]}")"
[[ -z $(yq 'select(.kind == "NetworkPolicy" or .kind == "CiliumNetworkPolicy") | .kind' - <<<"$out") ]] || { echo 'FAIL: mode none renders a policy' >&2; fail=1; }
gw='[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"gateway"}}}]'
mon='[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"monitoring"}}}]'
hooks='{"from": [{"podSelector": {"matchLabels": {"app.kubernetes.io/name": "room-broker"}}}], "ports": [{"port": 8081, "protocol": "TCP"}]}'
scrape='{"from": [{"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "monitoring"}}}], "ports": [{"port": 9090, "protocol": "TCP"}]}'
k8segress="[.spec.egress[] | (.ports | map(.port | tostring) | join(\"+\"))] == [\"53+53\", \"8080\", \"443\"] and .spec.egress[1].to == [{\"podSelector\": {\"matchLabels\": {\"app.kubernetes.io/name\": \"room-broker\"}}}] and .spec.egress[2].to[0].ipBlock.cidr == \"0.0.0.0/0\" and (.spec.egress[2].to[0].ipBlock.except | index(\"10.0.0.0/8\")) != null"
# kubernetes, socket: no from needed, no ingress but the broker's and the scraper's
out="$(helm template s . -n agent-system "${base[@]}" --set networkPolicy.mode=kubernetes --set-json "networkPolicy.metricsFrom=$mon")"
jkind NetworkPolicy "$d | .spec.ingress == [$hooks, $scrape]" 'kubernetes socket ingress: webhooks from the broker, metrics from the scraper, no public port'
jkind NetworkPolicy "$d | $k8segress" "kubernetes socket egress: DNS, the broker's :8080, public 443 (Slack's Web API and Socket Mode, an https IdP), no apiserver"
jkind NetworkPolicy 'select(.metadata.name == "room-broker-from-factory-slack-app") | .spec.podSelector.matchLabels == {"app.kubernetes.io/name": "room-broker"} and .spec.policyTypes == ["Ingress"] and .spec.ingress == [{"from": [{"podSelector": {"matchLabels": {"app.kubernetes.io/name": "factory-slack-app"}}}], "ports": [{"port": 8080, "protocol": "TCP"}]}]' "kubernetes: the broker admits the App on :8080, and nothing else"
zerok8s 'kubernetes socket'
# kubernetes, events: from is required and opens 8080
bad 'networkPolicy.from is empty: default-deny would drop Slack'"'"'s events on :8080' "${base[@]}" --set transport=events --set networkPolicy.mode=kubernetes
out="$(helm template s . -n agent-system "${base[@]}" --set transport=events --set networkPolicy.mode=kubernetes --set-json "networkPolicy.from=$gw" --set-json "networkPolicy.metricsFrom=$mon")"
jkind NetworkPolicy "$d | .spec.ingress == [{\"from\": [{\"namespaceSelector\": {\"matchLabels\": {\"kubernetes.io/metadata.name\": \"gateway\"}}}], \"ports\": [{\"port\": 8080, \"protocol\": \"TCP\"}]}, $hooks, $scrape]" 'kubernetes events ingress: events from the gateway, webhooks from the broker, metrics from the scraper, nothing else'
jkind NetworkPolicy "$d | $k8segress" "kubernetes events egress: DNS, the broker's :8080, public 443, no apiserver"
zerok8s 'kubernetes events'
# cilium, socket: no ingress entity, Slack's Web API and both Socket Mode hosts
brokerin='[{\"matchLabels\":{\"io.kubernetes.pod.namespace\":\"agent-system\",\"app.kubernetes.io/name\":\"room-broker\"}}]:8081'
out="$(helm template s . -n agent-system "${base[@]}" --set networkPolicy.mode=cilium --set-json 'networkPolicy.cilium.metricsFromEndpoints=[{"matchLabels":{"app":"prom"}}]')"
jkind CiliumNetworkPolicy "$d | [.spec.ingress[] | (.fromEntities // .fromEndpoints | tostring) + \":\" + .toPorts[0].ports[0].port] == [\"$brokerin\", \"[\\\"host\\\"]:9090\", \"[{\\\"matchLabels\\\":{\\\"app\\\":\\\"prom\\\"}}]:9090\"]" 'cilium socket ingress: the broker on 8081, the kubelet and the scraper on 9090, no ingress entity'
jkind CiliumNetworkPolicy "$d | (.spec.egress[2] == {\"toFQDNs\": [{\"matchName\": \"slack.com\"}, {\"matchName\": \"wss-primary.slack.com\"}, {\"matchName\": \"wss-backup.slack.com\"}], \"toPorts\": [{\"ports\": [{\"port\": \"443\", \"protocol\": \"TCP\"}]}]}) and (.spec.egress[1].toPorts[0].ports == [{\"port\": \"8080\", \"protocol\": \"TCP\"}]) and (.spec.egress[3].toFQDNs == [{\"matchName\": \"idp.example.test\"}]) and (.spec.egress | length) == 4" "cilium socket egress: DNS, the broker, slack.com and the Socket Mode hosts, the issuer's host"
jkind CiliumNetworkPolicy 'select(.metadata.name == "room-broker-from-factory-slack-app") | .spec.endpointSelector.matchLabels == {"app.kubernetes.io/name": "room-broker"} and .spec.ingress == [{"fromEndpoints": [{"matchLabels": {"io.kubernetes.pod.namespace": "agent-system", "app.kubernetes.io/name": "factory-slack-app"}}], "toPorts": [{"ports": [{"port": "8080", "protocol": "TCP"}]}]}] and (has("egress") | not)' "cilium: the broker admits the App on :8080, and nothing else"
zerok8s 'cilium socket'
# cilium, events: the ingress entity on 8080, slack.com alone
out="$(helm template s . -n agent-system "${base[@]}" --set transport=events --set networkPolicy.mode=cilium --set-json 'networkPolicy.cilium.metricsFromEndpoints=[{"matchLabels":{"app":"prom"}}]')"
jkind CiliumNetworkPolicy "$d | [.spec.ingress[] | (.fromEntities // .fromEndpoints | tostring) + \":\" + .toPorts[0].ports[0].port] == [\"[\\\"ingress\\\"]:8080\", \"$brokerin\", \"[\\\"host\\\"]:9090\", \"[{\\\"matchLabels\\\":{\\\"app\\\":\\\"prom\\\"}}]:9090\"]" 'cilium events ingress: the ingress entity on 8080, the broker on 8081, the kubelet and the scraper on 9090'
jkind CiliumNetworkPolicy "$d | (.spec.egress[2] == {\"toFQDNs\": [{\"matchName\": \"slack.com\"}], \"toPorts\": [{\"ports\": [{\"port\": \"443\", \"protocol\": \"TCP\"}]}]}) and (.spec.egress[3].toFQDNs == [{\"matchName\": \"idp.example.test\"}]) and (.spec.egress | length) == 4" "cilium events egress: DNS, the broker, slack.com and the issuer's host"
zerok8s 'cilium events'
[[ $fail == 0 ]] || exit 1
echo "maku-slack render checks passed"
