#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Renders the umbrella chart and asserts what it adds to maku and maku-factory: the broker's TLS
# (three Secrets, one CA that signed the serving certificate, the SANs the broker's clients dial),
# the single-replica Postgres, and the two DSN Secrets. Stability across upgrades is not testable
# here (`lookup` returns nothing under `helm template`); the live install checks it.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
helm dependency build . >/dev/null
digest='v0.0.0@sha256:0000'
# the subcharts' image digests; values-demo.yaml carries everything else
img=(--set maku.broker.image.tag=$digest --set maku.runController.image.tag=$digest
     --set maku.runController.images.harness.tag=$digest --set maku.runController.images.bridge.tag=$digest
     --set maku-factory.image.tag=$digest)
secrets=(--set demo.model.baseURL=http://model.example.test/v1 --set demo.model.name=m1 --set demo.model.apiKey=k1
         --set demo.githubApp.id=123 --set demo.githubApp.privateKey=pem1)
# The demo in model.mode secret (tests/values-demo-secret.yaml): the assertions below that predate step 7's
# R4 hold for it. The shipped demo, in model.mode gateway, is gwd (the golden).
args=("${img[@]}" -f values-demo.yaml -f tests/values-demo-secret.yaml "${secrets[@]}")
# The shipped demo (step 7 R4): runs call the model gateway with their own token, and no provider key
# reaches the runs namespace.
gwd=("${img[@]}" -f values-demo.yaml --set demo.model.apiKey=k1
     --set demo.githubApp.id=123 --set demo.githubApp.privateKey=pem1
     --set maku-gateway.identity.issuer=https://kubernetes.default.svc.cluster.local
     --set maku-gateway.providers.demo.host=api.example.test
     --set maku-gateway.aliases.public.agent-default.model=m1 --set maku-gateway.aliases.public.tier-light.model=m2)
fail=0
out=''
check() { grep -qF -- "$1" <<<"$out" || { echo "FAIL: $2" >&2; fail=1; }; }
ykind() {
  yq ea -e "[select(.kind == \"$1\") | $2] | (length > 0 and all)" - <<<"$out" >/dev/null 2>&1 || { echo "FAIL: $3" >&2; fail=1; }
}
ynone() {
  local got
  got=$(yq "$1" - <<<"$out") || { echo "FAIL: yq errored: $2" >&2; fail=1; return; }
  [ -z "$got" ] || { echo "FAIL: $2" >&2; fail=1; }
}
# jkind KIND 'jq expr' 'message': as ykind, in jq (yq compares only scalars, never maps or lists).
jkind() {
  yq ea -o=json -I0 "select(.kind == \"$1\")" - <<<"$out" | jq -s -e "map($2) | (length > 0 and all)" >/dev/null 2>&1 || { echo "FAIL: $3" >&2; fail=1; }
}
# secret_field NAME KEY: the decoded value of one Secret data key.
secret_field() { yq ea "select(.kind == \"Secret\" and .metadata.name == \"$1\") | .data.\"$2\"" - <<<"$out" | base64 -d; }

out="$(helm template af . -n maku "${args[@]}")"

# The golden: the shipped demo (-f values-demo.yaml, model.mode gateway since step 7's R4), generated
# secrets masked. A deliberate change to the demo's render updates it: UPDATE_GOLDEN=1 bash
# charts/agent-factory/tests/render.sh, then review the diff.
demo_shipped="$(helm template af . -n maku "${gwd[@]}")"
if [[ ${UPDATE_GOLDEN:-} == 1 ]]; then
  bash tests/normalize.sh <<<"$demo_shipped" >tests/golden/demo.yaml
fi
bash tests/normalize.sh <<<"$demo_shipped" | diff -u tests/golden/demo.yaml - >&2 || { echo "FAIL: the demo render differs from tests/golden/demo.yaml" >&2; fail=1; }
yq -e 'select(.metadata.name == "run-controller-config") | .data."config.yaml" | from_yaml | .model.gateway.url' - <<<"$demo_shipped" >/dev/null 2>&1 ||
  { echo "FAIL: the shipped demo's runs do not call the model gateway (step 7 R4)" >&2; fail=1; }
! yq -e 'select(.kind == "Secret" and .metadata.name == "agent-model")' - <<<"$demo_shipped" >/dev/null 2>&1 ||
  { echo "FAIL: the shipped demo writes agent-model, a provider key in the runs namespace" >&2; fail=1; }
# Rollout step 2, PR A (D16, D17, D18): the demo gains exactly the runs quota, the run-pod policy and
# its binding, the runs namespace's Pod Security restricted label, and its two unsafe settings on the
# install banner; no RuntimeClass ClusterRole (no class).
ykind Namespace 'select(.metadata.name == "agents") | .metadata.labels."pod-security.kubernetes.io/enforce" == "restricted"' 'the demo runs namespace enforces Pod Security restricted'
got=$(yq ea '[select(.kind == "ResourceQuota" or .kind == "ValidatingAdmissionPolicy" or .kind == "ValidatingAdmissionPolicyBinding" or (.kind == "ClusterRole" and (.metadata.name | test("runtimeclass$")))) | .kind + "/" + .metadata.name] | sort | join(" ")' - <<<"$out")
# Step 3 PR B (D10): the demo runs on per-run tokens. The factory's config says perRun, its runs
# Role writes Secrets without reading them, the run-controller mounts each run's own Secret
ykind ConfigMap 'select(.metadata.name == "agent-factory-config") | (.data."config.yaml" | from_yaml | .runTokens | ((.perRun == true) and (has("enabled") | not)))' 'demo: the factory mints per run, from its own App'
ykind ConfigMap 'select(.metadata.name == "run-controller-config") | (.data."config.yaml" | from_yaml | ((has("gitTokens") | not) and (has("gitSecret") | not)))' 'demo: the run-controller mounts each run its own Secret'
ykind Role 'select(.metadata.name == "agent-factory" and .metadata.namespace == "agents") | ((.rules | map(select(.resources | contains(["secrets"])))) | ((length == 1) and ((.[0].verbs | join(",")) == "create,patch,delete")))' 'demo: the factory writes run token Secrets and reads none'
# Step 3 PR B (D10) adds the AgentRun creator and patch-limit policies and the run token policy.
want="ResourceQuota/runs ValidatingAdmissionPolicy/maku-maku-agentrun-creators ValidatingAdmissionPolicy/maku-maku-agentrun-factory-patch-limit ValidatingAdmissionPolicy/maku-maku-run-pods ValidatingAdmissionPolicy/maku-maku-run-token-secrets ValidatingAdmissionPolicy/room-broker-maku-agentruns ValidatingAdmissionPolicyBinding/maku-maku-agentrun-creators ValidatingAdmissionPolicyBinding/maku-maku-agentrun-factory-patch-limit ValidatingAdmissionPolicyBinding/maku-maku-run-pods ValidatingAdmissionPolicyBinding/maku-maku-run-token-secrets ValidatingAdmissionPolicyBinding/room-broker-maku-agentruns"
[[ $got == "$want" ]] || { echo "FAIL: the demo's step-2 objects are '$got', want '$want'" >&2; fail=1; }
ykind ConfigMap 'select(.metadata.name == "room-broker-config") | (.data."config.yaml" | from_yaml | .install.unsafe | join(",")) == "unsafe_allow_runc,network_policy_none,model_key_in_sandbox"' 'the demo shows its three unsafe settings: runc, no network policy and the model key in the sandbox (v4 step 8, R4)'
ykind ConfigMap 'select(.metadata.name == "run-controller-config") | (.data."config.yaml" | from_yaml | .modelSecret == "agent-model")' 'the demo keeps model.mode secret, which maku.demoValues admits (v4 step 8, R4)'
# PR6: the skeleton disables both subcharts, so nothing but the umbrella's own templates renders
# and the gate's message is the error whatever order Helm renders in; values-demo.yaml enables them.
yq -e '.maku.enabled == false and .maku-factory.enabled == false' values.yaml >/dev/null 2>&1 || { echo "FAIL: values.yaml does not disable maku and maku-factory" >&2; fail=1; }
yq -e '.maku.enabled == true and .maku-factory.enabled == true' values-demo.yaml >/dev/null 2>&1 || { echo "FAIL: values-demo.yaml does not enable maku and maku-factory" >&2; fail=1; }
# One template relies on Helm's render order, deepest first: the gate's own, deeper than any subchart's
# template, so the seam gate's one message comes first (proved below, Task 19). No other may.
deep="$(find templates -mindepth 2 -type f)"
[[ $deep == templates/gate/renders/before/subcharts.yaml ]] || { echo "FAIL: templates below templates/ ($deep): only the gate's may rely on Helm's render order" >&2; fail=1; }
# the packaged chart ships values-demo.yaml and the example, never tests/ (.helmignore)
pkg="$(mktemp -d)"; helm package . -d "$pkg" >/dev/null
shipped="$(tar -tzf "$pkg"/agent-factory-*.tgz)"; rm -rf "$pkg"
grep -qx 'agent-factory/values-demo.yaml' <<<"$shipped" || { echo "FAIL: the package lacks values-demo.yaml" >&2; fail=1; }
grep -qx 'agent-factory/values-mine.example.yaml' <<<"$shipped" || { echo "FAIL: the package lacks values-mine.example.yaml" >&2; fail=1; }
grep -qx 'agent-factory/values-production.example.yaml' <<<"$shipped" || { echo "FAIL: the package lacks values-production.example.yaml" >&2; fail=1; }
! grep -q '^agent-factory/tests/' <<<"$shipped" || { echo "FAIL: the package ships tests/" >&2; fail=1; }
# v4 step 8 (CL4): profile is removed. Each value fails, by the schema and, under
# --skip-schema-validation, by the gate, naming the replacement.
for p in demo production ""; do
  msg="$(helm template af . -n maku "${img[@]}" -f values-demo.yaml --set profile="$p" "${secrets[@]}" 2>&1 >/dev/null || true)"
  grep -qF 'removed in v4 step 8: the defaults are production; the demo is -f values-demo.yaml (https://maku.build/docs/operate/upgrading/#the-chart-contract)' <<<"$msg" ||
    { echo "FAIL: profile '$p' is not refused by the schema with its replacement (got: $msg)" >&2; fail=1; }
  msg="$(helm template af . -n maku "${img[@]}" -f values-demo.yaml --set profile="$p" "${secrets[@]}" --skip-schema-validation 2>&1 >/dev/null || true)"
  grep -qF 'profile was removed in v4 step 8: the defaults are production; the demo is -f values-demo.yaml (https://maku.build/docs/operate/upgrading/#the-chart-contract)' <<<"$msg" ||
    { echo "FAIL: profile '$p' is not refused by the gate under --skip-schema-validation (got: $msg)" >&2; fail=1; }
done
# networkPolicies.plain is removed (v4 step 8): refused the same two ways, naming the components' policies
msg="$(helm template af . -n maku "${args[@]}" --set networkPolicies.plain=true 2>&1 >/dev/null || true)"
grep -qF "removed in v4 step 8: replaced by the default-deny policies of each component" <<<"$msg" || { echo "FAIL: networkPolicies.plain is not refused by the schema (got: $msg)" >&2; fail=1; }
msg="$(helm template af . -n maku "${args[@]}" --set networkPolicies.plain=true --skip-schema-validation 2>&1 >/dev/null || true)"
grep -qF "networkPolicies.plain was removed in v4 step 8: replaced by the default-deny policies of each component" <<<"$msg" || { echo "FAIL: networkPolicies.plain is not refused by the gate (got: $msg)" >&2; fail=1; }

# TLS: three Secrets, the same CA, kept on upgrade
ykind Secret 'select(.metadata.name == "room-broker-tls") | (.type == "kubernetes.io/tls" and (.data | has("tls.crt")) and (.data | has("tls.key")) and .metadata.annotations."helm.sh/resource-policy" == "keep")' 'room-broker-tls is a kept kubernetes.io/tls Secret with tls.crt and tls.key'
ykind Secret 'select(.metadata.name == "room-broker-ca") | ((.data | keys | join(",")) == "ca.crt" and .metadata.annotations."helm.sh/resource-policy" == "keep")' 'room-broker-ca holds only ca.crt, kept'
ykind Secret 'select(.metadata.name == "openbao-ca") | ((.data | keys | join(",")) == "ca.crt" and .metadata.annotations."helm.sh/resource-policy" == "keep")' "the factory's broker CA Secret (maku-factory brokerCASecret) holds ca.crt, kept"
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
secret_field room-broker-ca ca.crt >"$tmp/ca.crt"
secret_field openbao-ca ca.crt >"$tmp/factory-ca.crt"
secret_field room-broker-tls tls.crt >"$tmp/tls.crt"
cmp -s "$tmp/ca.crt" "$tmp/factory-ca.crt" || { echo "FAIL: the factory's CA Secret differs from room-broker-ca" >&2; fail=1; }
openssl verify -CAfile "$tmp/ca.crt" "$tmp/tls.crt" >/dev/null 2>&1 || { echo "FAIL: the CA in room-broker-ca did not sign room-broker-tls" >&2; fail=1; }
sans="$(openssl x509 -in "$tmp/tls.crt" -noout -ext subjectAltName 2>/dev/null || true)"
for san in 'DNS:room-broker.maku.svc' 'DNS:room-broker.maku.svc.cluster.local'; do
  grep -qF "$san" <<<"$sans" || { echo "FAIL: the broker certificate lacks the SAN $san" >&2; fail=1; }
done
[[ "$(secret_field room-broker-tls tls.key)" == *"PRIVATE KEY"* ]] || { echo "FAIL: tls.key is not a private key" >&2; fail=1; }
[[ "$(secret_field room-broker-ca ca.crt)" != *"PRIVATE KEY"* ]] || { echo "FAIL: room-broker-ca carries a key" >&2; fail=1; }

# the cluster domain flows into the SANs
dom="$(helm template af . -n demo "${args[@]}" --set 'maku.agentRunPolicies.creators={system:serviceaccount:demo:agent-factory}' --set clusterDomain=example.test --set maku.clusterDomain=example.test --set maku-factory.clusterDomain=example.test | yq ea 'select(.kind == "Secret" and .metadata.name == "room-broker-tls") | .data."tls.crt"' - | base64 -d | openssl x509 -noout -ext subjectAltName)"
grep -qF 'DNS:room-broker.demo.svc.example.test' <<<"$dom" || { echo "FAIL: clusterDomain does not reach the SANs" >&2; fail=1; }

# the umbrella's helpers must not replace the subcharts': the factory keeps its name label (a selector/template mismatch broke the first live install)
ykind Deployment 'select(.metadata.name == "agent-factory") | (.spec.template.metadata.labels."app.kubernetes.io/name" == "agent-factory" and .spec.selector.matchLabels."app.kubernetes.io/name" == "agent-factory")' 'the factory Deployment keeps its app.kubernetes.io/name label'

# Postgres
ykind StatefulSet 'select(.metadata.name == "rooms-db") | (.spec.replicas == 1 and (.spec.template.spec.containers[0].image | test("^docker[.]io/library/postgres:17@sha256:[0-9a-f]{64}$")))' 'rooms-db is one replica, postgres:17 by digest'
ykind StatefulSet 'select(.metadata.name == "rooms-db") | .spec.volumeClaimTemplates[0].spec.resources.requests.storage == "1Gi"' 'a 1Gi PVC'
ynone 'select(.kind == "StatefulSet" and .metadata.name == "rooms-db") | .spec.volumeClaimTemplates[0].spec.storageClassName // ""' 'the PVC leaves the StorageClass to the cluster default'
ykind StatefulSet 'select(.metadata.name == "rooms-db") | .spec.template.spec.containers[0] | (.livenessProbe != null and .readinessProbe != null)' 'liveness and readiness probes'
ykind StatefulSet 'select(.metadata.name == "rooms-db") | .spec.template.spec.containers[0].resources | (.requests.cpu != null and .requests.memory != null and .limits.cpu != null and .limits.memory != null)' 'requests and limits'
ykind StatefulSet 'select(.metadata.name == "rooms-db") | ((.spec.template.spec.securityContext | (.runAsNonRoot == true and .seccompProfile.type == "RuntimeDefault")) and (.spec.template.spec.containers[0].securityContext | (.allowPrivilegeEscalation == false and .capabilities.drop[0] == "ALL")))' 'restricted security context'
ykind Service 'select(.metadata.name == "rooms-db") | .spec.ports[0].port == 5432' 'Service rooms-db on 5432'
init="$(yq ea 'select(.kind == "ConfigMap" and .metadata.name == "rooms-db-init") | .data."init.sh"' - <<<"$out")"
for want in 'CREATE ROLE rooms_owner LOGIN' 'CREATE ROLE rooms_broker LOGIN' 'CREATE ROLE rooms_retention LOGIN' 'CREATE DATABASE rooms OWNER rooms_owner' 'GRANT CREATE, USAGE ON SCHEMA public TO rooms_owner'; do
  grep -qF "$want" <<<"$init" || { echo "FAIL: the init script lacks: $want" >&2; fail=1; }
done
grep -qiE 'CREATEROLE|SUPERUSER' <<<"$init" && { echo "FAIL: the init script grants CREATEROLE or SUPERUSER" >&2; fail=1; }

# DSNs
ykind Secret 'select(.metadata.name == "rooms-broker-dsn") | .stringData.uri | test("^postgresql://rooms_broker:[A-Za-z0-9]{32}@rooms-db[.]maku[.]svc:5432/rooms[?]sslmode=disable$")' 'rooms-broker-dsn: rooms_broker, in-cluster host, sslmode=disable'
ykind Secret 'select(.metadata.name == "rooms-owner-dsn") | .stringData.uri | test("^postgresql://rooms_owner:[A-Za-z0-9]{32}@rooms-db[.]maku[.]svc:5432/rooms[?]sslmode=disable$")' 'rooms-owner-dsn: rooms_owner, in-cluster host, sslmode=disable'
ykind Secret 'select(.metadata.name == "rooms-db-passwords") | .metadata.annotations."helm.sh/resource-policy" == "keep"' 'the passwords are kept'
ykind Secret 'select(.metadata.name == "rooms-broker-dsn" or .metadata.name == "rooms-owner-dsn") | .metadata.annotations."helm.sh/resource-policy" == "keep"' 'the DSN Secrets are kept'

# the subcharts consume the Secrets this chart creates
ykind Deployment 'select(.metadata.name == "room-broker") | (.spec.template.spec.containers[0].env[] | select(.name == "ROOMS_DATABASE_URL") | .valueFrom.secretKeyRef.name) == "rooms-broker-dsn"' 'the broker reads rooms-broker-dsn'
ykind Deployment 'select(.metadata.name == "room-broker") | (.spec.template.spec.volumes[] | select(.secret.secretName == "room-broker-tls") | .name) != ""' 'the broker mounts room-broker-tls'

# nothing needing cert-manager or CNPG
for k in Certificate Issuer ClusterIssuer Cluster; do
  ynone "select(.kind == \"$k\") | .kind" "the default render has a $k (cert-manager or CNPG)"
done

# the readiness probe waits for the real server (TCP), not the entrypoint's socket-only init server
ykind StatefulSet 'select(.metadata.name == "rooms-db") | (.spec.template.spec.containers[0].readinessProbe.exec.command | join(" ")) == "pg_isready -h 127.0.0.1 -U postgres -d postgres"' 'readiness probes 127.0.0.1, not the socket'

# The bundled Postgres's own policy (networkPolicies.plain's until v4 step 8): it admits only the broker.
# The demo's factory has no policy in mode none (networkPolicies.factory joins maku's mode).
ykind NetworkPolicy 'select(.metadata.name == "rooms-db") | (.spec.podSelector.matchLabels."app.kubernetes.io/name" == "rooms-db" and (.spec.policyTypes | join(",")) == "Ingress" and (.spec.ingress | length) == 1 and .spec.ingress[0].from[0].podSelector.matchLabels."app.kubernetes.io/name" == "room-broker" and .spec.ingress[0].ports[0].port == 5432)' 'rooms-db admits 5432 only from the room-broker pods'
ynone 'select(.kind == "NetworkPolicy") | .spec.egress // ""' "rooms-db's policy restricts egress"
np="$(yq ea '[select(.kind == "NetworkPolicy") | .metadata.name] | join(",")' - <<<"$out")"
[[ $np == rooms-db ]] || { echo "FAIL: the demo in mode none renders the NetworkPolicies '$np', want rooms-db alone" >&2; fail=1; }
np="$(helm template af . -n maku "${args[@]}" --set postgres.enabled=false --set maku.broker.database.brokerSecret=b | yq ea 'select(.kind == "NetworkPolicy") | .metadata.name' -)"
[[ -z $np ]] || { echo "FAIL: the demo without the bundled Postgres still renders NetworkPolicies ($np)" >&2; fail=1; }

# v4 step 8 (CL4): the defaults are production. With no values the gate checks the seams of no
# enabled component, and renders nothing.
out_skel="$(helm template af . -n maku "${img[@]}")" || { echo "FAIL: the skeleton alone does not render" >&2; fail=1; }
[[ -z $(yq ea 'select(.kind != null) | .kind' - <<<"$out_skel") ]] || { echo "FAIL: the skeleton alone renders objects" >&2; fail=1; }

# v4 step 6, Task 19 (EX16, R6); step 8 (CL4): every render without demoValues is production, a gate
# per enabled component. It refuses the demo-only values, naming values-demo.yaml, and names every
# missing seam of every enabled component in one message, before any subchart refuses the first one it
# meets.
demo_out="$out"
prod=("${img[@]}" -f tests/production-values.yaml)
# pbad WANT ARGS...: the production render fails, its message holding WANT.
pbad() {
  local want="$1" msg; shift
  msg="$(helm template af . -n maku "$@" 2>&1 >/dev/null || true)"
  grep -qF -- "$want" <<<"$msg" || { echo "FAIL: production: $* does not fail with \"$want\" (got: $msg)" >&2; fail=1; }
}
# each demo-only setting fails without demoValues, naming values-demo.yaml
pbad 'postgres.enabled: the bundled Postgres is single-replica (D9, v5 DB2); for Tier-1 Pilot set postgres.acknowledgeSingleReplica: true' "${prod[@]}" --set postgres.enabled=true
pbad 'postgres.enabled: the bundled Postgres is single-replica (D9, v5 DB2); for Tier-1 Pilot set postgres.acknowledgeSingleReplica: true' "${img[@]}" --set postgres.enabled=true
pbad 'maku.demoValues: the maku chart'"'"'s demo marker, which admits runController.model.mode secret (the provider key in the sandbox, D7); values-demo.yaml sets it' "${prod[@]}" --set maku.demoValues=true
pbad 'maku-factory.demo, maku-factory.config.demo: the factory'"'"'s laptop demo mode, admitted by values-demo.yaml alone' "${prod[@]}" --set maku-factory.demo=true
# model.mode secret puts the provider key in the sandbox (D7): demo-only, so production refuses it
pbad '  - maku.runController.model.mode: secret is demo-only (D7), admitted by values-demo.yaml alone' "${prod[@]}" --set maku.runController.model.mode=secret --set maku-factory.config.runs.gatewayIdentity=false
pbad 'maku.sandbox.unsafeAllowRunc: runs on the node'"'"'s own runtime are for the demo and kind only (D18), admitted by values-demo.yaml alone' "${prod[@]}" --set maku.sandbox.unsafeAllowRunc=true --set maku.sandbox.runtimeClassName=
pbad 'demo.metrics.enabled: the laptop demo'"'"'s one-day usage store, admitted by values-demo.yaml alone; point maku-factory.config.meter at your own metrics backend (https://maku.build/docs/install/observability/)' "${prod[@]}" --set demo.metrics.enabled=true
# values-demo.yaml without its marker is production: every demo-only setting it carries is listed
msg="$(helm template af . -n maku "${img[@]}" -f values-demo.yaml -f tests/values-demo-secret.yaml "${secrets[@]}" --set demoValues=false 2>&1 >/dev/null || true)"
for line in 'postgres.enabled: the bundled Postgres is single-replica' 'maku.demoValues: the maku chart'"'"'s demo marker' 'maku.sandbox.unsafeAllowRunc:' 'maku-factory.demo, maku-factory.config.demo:'; do
  grep -qF -- "  - $line" <<<"$msg" || { echo "FAIL: values-demo.yaml without demoValues does not list '$line' (got: $msg)" >&2; fail=1; }
done
pbad "removed in v4 step 8: set sandbox.unsafeAllowRunc" "${prod[@]}" --set maku.runController.allowUnsandboxed=true
# v4 step 8 (D5, D10, R3): the XR run kind and octo-sts are refused through the umbrella too
pbad "removed in v4 step 8: octo-sts is gone" "${prod[@]}" --set networkPolicies.factory.octoSTS.port=443
pbad "networkPolicies.factory.octoSTS was removed in v4 step 8" "${prod[@]}" --skip-schema-validation --set networkPolicies.factory.octoSTS.port=443
pbad "runs.group cloud.ogenki.io, cloud-native-ref's Crossplane AgentRun, was removed in v4 step 8 (D5)" "${prod[@]}" --set maku.runs.group=cloud.ogenki.io
# an empty production file with maku on: one message, every maku seam on its own line, the gate first
msg="$(helm template af . -n maku --set maku.enabled=true 2>&1 >/dev/null || true)"
for line in 'maku.broker.image.tag: <version>@sha256:<digest>' 'maku.runController.image.tag: <version>@sha256:<digest>' \
  'maku.runController.images.harness.tag:' 'maku.runController.images.bridge.tag:' 'maku.broker.human.issuer: the OIDC issuer' \
  'maku.broker.runIssuer.issuer:' 'maku.broker.database.brokerSecret: the broker'"'"'s DSN Secret' 'maku.broker.publicURL: the https URL'; do
  grep -qF -- "  - $line" <<<"$msg" || { echo "FAIL: an empty production file does not list '$line' (got: $msg)" >&2; fail=1; }
done
# maku.sandbox.runtimeClassName defaults to gvisor (v4 step 8): no seam unless a values file empties it
grep -qF '8 missing or refused seams (https://maku.build/docs/operate/upgrading/#from-the-demo-to-production; the demo is -f values-demo.yaml):' <<<"$msg" ||
  { echo "FAIL: an empty production file's one message does not count its 8 seams (got: $msg)" >&2; fail=1; }
pbad 'maku.sandbox.runtimeClassName: the RuntimeClass' "${prod[@]}" --set maku.sandbox.runtimeClassName=
grep -qF 'templates/gate/renders/before/subcharts.yaml' <<<"$msg" || { echo "FAIL: a subchart refused before the gate (got: $msg)" >&2; fail=1; }
pbad 'maku.broker.human.mode: oidc (got local' --set maku.enabled=true --set maku.broker.human.mode=local
# every enabled component's seams in the one message: the factory's beside maku's
msg="$(helm template af . -n maku --set maku.enabled=true --set maku-factory.enabled=true 2>&1 >/dev/null || true)"
for line in 'maku-factory.image.tag: <version>@sha256:<digest>' 'maku-factory.config.api.humanIssuer:' 'maku.broker.publicURL:'; do
  grep -qF -- "  - $line" <<<"$msg" || { echo "FAIL: maku and the factory: the message does not list '$line' (got: $msg)" >&2; fail=1; }
done
pbad 'maku-factory.apps.factory.existingSecret: the factory App'"'"'s Secret' "${prod[@]}" --set maku-factory.apps.factory.existingSecret=
# the agreements are listed too: a disagreeing identity, a web front door without its Secret
pbad '  - maku.broker.human.issuer "https://idp.example.test" and maku-factory.config.api.humanIssuer "https://other.example.test" must be equal' "${prod[@]}" --set maku-factory.config.api.humanIssuer=https://other.example.test
pbad '  - webProxy.existingSecret is empty' "${prod[@]}" --set webProxy.enabled=true --set maku.broker.webProxy=true
pbad '  - expose.web.hostnames is empty' "${prod[@]}" --set expose.mode=httproute --set webProxy.enabled=true --set maku.broker.webProxy=true --set webProxy.existingSecret=rooms-proxy
# the Slack App's three Secrets by name: its own schema refuses an empty one
pbad "at '/slackSecret': minLength: got 0, want 1" "${prod[@]}" --set slack.enabled=true --set slack.slackSecret=
# with every seam named it renders: the broker, the run-controller and the factory, none of the demo's own
out="$(helm template af . -n maku "${prod[@]}")" || { echo "FAIL: tests/production-values.yaml does not render" >&2; fail=1; out=''; }
for d in room-broker run-controller agent-factory; do
  ykind Deployment "select(.metadata.name == \"$d\") | true" "production renders the Deployment $d"
done
ykind NetworkPolicy 'select(.metadata.name == "agent-factory") | true' 'production renders the factory default-deny NetworkPolicy by default'
ynone 'select(.kind == "StatefulSet" or (.kind == "Secret" and (.metadata.name | test("^(room-broker-tls|room-broker-ca|openbao-ca|agent-model|agent-factory-github|rooms-.*-dsn)$"))) or .kind == "NetworkPolicy" and .metadata.name == "rooms-db")' 'production renders a demo object: the bundled Postgres, its policy or a generated Secret'
ykind ConfigMap 'select(.metadata.name == "room-broker-config") | (.data."config.yaml" | from_yaml | has("install") | not)' 'production with every seam named shows no unsafe setting'
# Review of #565: production renders no broker TLS of its own (tls.yaml is the demo's), so ExternalSecrets
# may deliver room-broker-tls, room-broker-ca and openbao-ca there; the demo still refuses them.
eso_tls=(--set externalSecrets.enabled=true --set externalSecrets.storeRef.name=store
  --set-json 'externalSecrets.secrets={"brokerTLS":{"dataFrom":[{"extract":{"key":"maku/room-broker-tls"}}]},"brokerCA":{"dataFrom":[{"extract":{"key":"maku/ca"}}]},"factoryBrokerCA":{"dataFrom":[{"extract":{"key":"maku/ca"}}]}}')
out="$(helm template af . -n maku "${prod[@]}" "${eso_tls[@]}")" || { echo "FAIL: production refuses ExternalSecrets for the broker's TLS" >&2; fail=1; out=''; }
got="$(yq ea '[select(.kind == "ExternalSecret") | .spec.target.name] | sort | join(",")' - <<<"$out")"
[[ $got == "openbao-ca,room-broker-ca,room-broker-tls" ]] || { echo "FAIL: production's TLS ExternalSecrets are '$got'" >&2; fail=1; }
pbad 'the umbrella (its broker TLS)' "${args[@]}" "${eso_tls[@]}"
# staged adoption (D25): the factory alone, with its seams, renders the factory and nothing of maku's
out="$(helm template af . -n maku --set maku-factory.enabled=true --set maku-factory.image.tag=$digest)" ||
  { echo "FAIL: maku.enabled=false with maku-factory alone does not render" >&2; fail=1; out=''; }
ykind Deployment 'select(.metadata.name == "agent-factory") | true' 'the factory alone renders its Deployment'
ynone 'select(.metadata.name | test("^(room-broker|run-controller|egress-proxy)")) | .metadata.name' 'the factory alone renders a maku object'
# networkPolicies.mode none stays allowed (with factory policy off), on the install banner (PR9)
out="$(helm template af . -n maku "${prod[@]}" --set maku.networkPolicies.mode=none --set networkPolicies.factory.enabled=false)" || { echo "FAIL: production in networkPolicies mode none does not render" >&2; fail=1; out=''; }
ykind ConfigMap 'select(.metadata.name == "room-broker-config") | (.data."config.yaml" | from_yaml | .install.unsafe | join(",")) == "network_policy_none"' 'production in mode none lists network_policy_none on the banner (PR9)'
# v4 step 6, Task 20: values-production.example.yaml renders as shipped, and its configs load; the
# cloud-native-ref-shaped values (ANR at 1529b3b) render exactly tests/golden/production-cnref-like.yaml,
# in cnref's namespace, and the broker's, the run-controller's and the Slack App's configs load strictly.
# A deliberate change updates the golden: UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh.
out="$(helm template af . -n maku -f values-production.example.yaml)" || { echo "FAIL: values-production.example.yaml does not render" >&2; fail=1; out=''; }
for k in HTTPRoute PrometheusRule ServiceMonitor; do ykind "$k" 'true' "values-production.example.yaml renders a $k"; done
ykind ConfigMap 'select(.metadata.name == "room-broker-config") | (.data."config.yaml" | from_yaml | has("install") | not)' 'the production example shows no unsafe setting'
yq 'select(.metadata.name == "room-broker-config") | .data."config.yaml"' - <<<"$out" >"$tmp/ex-broker.yaml"
yq 'select(.metadata.name == "run-controller-config") | .data."config.yaml"' - <<<"$out" >"$tmp/ex-rc.yaml"
(cd ../.. && go run ./charts/maku-core/tests/loadconfig broker "$tmp/ex-broker.yaml" && go run ./charts/maku-core/tests/loadconfig run-controller-gateway "$tmp/ex-rc.yaml") ||
  { echo "FAIL: the production example's broker or run-controller config does not load" >&2; fail=1; }
cnref=("${img[@]}" --set slack.image.tag=v0.0.0@sha256:0000000000000000000000000000000000000000000000000000000000000000 -f tests/values-cnref-like.yaml)
out="$(helm template agent-factory . -n agent-system "${cnref[@]}")" || { echo "FAIL: tests/values-cnref-like.yaml does not render" >&2; fail=1; out=''; }
# The dashboards' JSON is masked (tests/monitoring.sh and Task 8's promtool checks hold it), so the
# golden is the install's shape.
cnref_golden() { bash tests/normalize.sh <<<"$out" | yq '(select(.kind == "ConfigMap" and (.metadata.name | test("^maku-dashboard-"))) | .data[]) |= "<dashboard JSON>"' -; }
if [[ ${UPDATE_GOLDEN:-} == 1 ]]; then cnref_golden >tests/golden/production-cnref-like.yaml; fi
cnref_golden | diff -u tests/golden/production-cnref-like.yaml - >&2 || { echo "FAIL: the cnref-like render differs from tests/golden/production-cnref-like.yaml" >&2; fail=1; }
# global.projects.label is one value for every subchart: unset, the factory's projects are off; set,
# it is the factory's projects.label and turns the broker's Projects view on.
fprojects() { yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | .projects.label // "off"' -; }
bprojects() { yq ea 'select(.kind == "ConfigMap" and .metadata.name == "room-broker-config") | .data."config.yaml" | from_yaml | .human.projects.enabled // "off"' -; }
[[ "$(fprojects <<<"$out")" == "off" ]] || { echo "FAIL: the factory's projects are on with global.projects.label unset" >&2; fail=1; }
[[ "$(bprojects <<<"$out")" == "off" ]] || { echo "FAIL: the broker's Projects view is on with global.projects.label unset" >&2; fail=1; }
pjout="$(helm template agent-factory . -n agent-system "${cnref[@]}" --set global.projects.label=maku/project)"
[[ "$(fprojects <<<"$pjout")" == "maku/project" ]] ||
  { echo "FAIL: global.projects.label does not reach the factory's config.projects.label" >&2; fail=1; }
[[ "$(bprojects <<<"$pjout")" == "true" ]] ||
  { echo "FAIL: global.projects.label does not turn the broker's Projects view on" >&2; fail=1; }
for c in room-broker-config:broker run-controller-config:run-controller-gateway factory-slack-app-config:slack-app; do
  yq "select(.metadata.name == \"${c%%:*}\") | .data.\"config.yaml\"" - <<<"$out" >"$tmp/cnref-${c#*:}.yaml"
  (cd ../.. && go run ./charts/maku-core/tests/loadconfig "${c#*:}" "$tmp/cnref-${c#*:}.yaml") || { echo "FAIL: the cnref-like ${c%%:*} does not load" >&2; fail=1; }
done
# Task 21: the k3d production leg's values (identity.sh PROFILE=production) render offline, and the
# broker's and the factory's configs load, so a live failure is the cluster's, not the values'.
k3d=(-f tests/identity-values.yaml -f tests/identity-link-values.yaml -f tests/expose-values.yaml -f tests/production-k3d-values.yaml
  --set expose.mode=httproute --set-json 'expose.httproute.parentRefs=[{"name":"edge","namespace":"edge","sectionName":"http"}]'
  --set-json 'expose.networkPolicy.from=[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"edge"}}}]'
  --set maku.e2e.unpinnedImages=true --set maku-factory.e2e.unpinnedImages=true --set maku.broker.image.tag=e2e --set maku.runController.image.tag=e2e
  --set maku.runController.images.harness.tag=e2e --set maku.runController.images.bridge.tag=e2e --set maku-factory.image.tag=e2e)
out="$(helm template identity . -n maku "${k3d[@]}")" || { echo "FAIL: the k3d production values do not render" >&2; fail=1; out=''; }
yq 'select(.metadata.name == "room-broker-config") | .data."config.yaml"' - <<<"$out" >"$tmp/k3d-broker.yaml"
yq 'select(.metadata.name == "agent-factory-config") | .data."config.yaml"' - <<<"$out" >"$tmp/k3d-factory.yaml"
(cd ../.. && go run ./charts/maku-core/tests/loadconfig broker "$tmp/k3d-broker.yaml" &&
  CHART_FACTORY_CONFIG="$tmp/k3d-factory.yaml" go test -count=1 -run TestRenderedChartConfigParses ./internal/factory/config >"$tmp/parse.log" 2>&1) ||
  { echo "FAIL: the k3d production leg's broker or factory config does not load" >&2; cat "$tmp/parse.log" >&2; fail=1; }
out="$demo_out"

# maku: no Cilium, local human, the portable runs group, runc
ynone 'select(.kind == "CiliumNetworkPolicy") | .metadata.name' 'the demo renders a CiliumNetworkPolicy'
ynone 'select(.kind == "ClusterRole" or .kind == "Role") | .rules[] | select(.apiGroups[] == "cilium.io")' 'the demo grants cilium.io'
bcfg="$(yq ea 'select(.kind == "ConfigMap" and .metadata.name == "room-broker-config") | .data."config.yaml"' - <<<"$out")"
bq() { yq -e "$1" - <<<"$bcfg" >/dev/null 2>&1 || { echo "FAIL: broker config: $2" >&2; fail=1; }; }
bq '.human.mode == "local"' 'local human mode'
# task 6: the room tools on, the broker verifying each run's own token (no gateway in the demo)
bq '.roomTools.enabled == true and .roomTools.auth == "tokenreview"' 'room tools on, verified by tokenreview'
ykind Service 'select(.metadata.name == "room-broker") | .spec.ports[] | select(.name == "room-tools") | .port == 8090' 'the broker Service exposes :8090 to the runs'
ykind ClusterRoleBinding 'select(.metadata.name == "room-broker-maku-token-review") | ((.roleRef.name == "system:auth-delegator") and (.subjects[0].name == "room-broker"))' "the broker's auth-delegator binding (the run issuer's, reused)"
# D33: the local human's Skills tab reads the catalogue with the broker's factory token, which the
# factory's apiserver-reviewed systemPrincipals maps to system:broker.
bq '.roomTools.forgeReadTokenFile == "/var/run/secrets/maku/factory/token"' 'the broker names its factory token'
ykind ClusterRoleBinding 'select(.metadata.name == "agent-factory-maku-token-review") | ((.roleRef.name == "system:auth-delegator") and (.subjects[0].name == "agent-factory"))' "the factory's auth-delegator binding (systemIssuerMode tokenreview)"
ykind ConfigMap 'select(.metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | .api | (.systemIssuerMode == "tokenreview" and .systemPrincipals."system:serviceaccount:maku:room-broker" == "system:broker")' "the factory maps the broker's ServiceAccount to system:broker"
bq '.runIssuers[0].mode == "tokenreview"' 'runs are verified by tokenreview'
bq '.systemIssuer.mode == "tokenreview"' 'the system issuer is tokenreview'
bq '.systemPrincipals."system:serviceaccount:maku:agent-factory" == "system:factory"' "the factory's ServiceAccount, in the release namespace, is system:factory"
bq '.factoryInsecure == true and (.factoryURL | test("^http://agent-factory:8082$"))' 'the broker calls the factory over http, opted in'
bq '.runs.group == "maku.ogenki.io" and .runs.namespace == "agents" and .runs.namePrefix == "run-"' 'the portable runs kind'
ynone 'select(.kind == "Certificate")' 'the demo renders a cert-manager Certificate'
rcfg="$(yq ea 'select(.kind == "ConfigMap" and (.metadata.name | test("run-controller"))) | .data[]' - <<<"$out")"
grep -qE '^networkPolicy: none$' <<<"$rcfg" || { echo "FAIL: the run controller does not run with networkPolicy: none" >&2; fail=1; }
ynone 'select(.kind == "RuntimeClass") | .metadata.name' 'the demo renders a RuntimeClass'
grep -qxF 'roomToolsURL: "http://room-broker.maku.svc.cluster.local:8090/mcp"' <<<"$rcfg" || { echo "FAIL: the run controller does not hand runs the :8090 room tools URL" >&2; fail=1; }
grep -qE '^allowUnsandboxed: true$' <<<"$rcfg" || { echo "FAIL: the run controller does not allow unsandboxed runs" >&2; fail=1; }
grep -qE '^runtimeClassName:' <<<"$rcfg" && ! grep -qE '^runtimeClassName: ""$' <<<"$rcfg" && { echo "FAIL: the run controller names a RuntimeClass" >&2; fail=1; }
# maku-factory: demo mode, one replica, the umbrella's CA, the config
ykind Deployment 'select(.metadata.name == "agent-factory") | .spec.replicas == 1' 'the factory runs one replica'
ykind Deployment 'select(.metadata.name == "agent-factory") | ([.spec.template.spec.volumes[] | select(.name == "oidc")] | length) == 0' 'the demo mounts no oidc Secret'
ykind Deployment 'select(.metadata.name == "agent-factory") | (.spec.template.spec.volumes[] | select(.name == "broker-ca") | .secret.secretName) == "openbao-ca"' "the factory mounts the umbrella's CA Secret (openbao-ca)"
fcfg="$(yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml"' - <<<"$out")"
# the rendered config is a valid factory config: plan A's own Parse (a Go test, skipped without the variable)
printf '%s\n' "$fcfg" >"$tmp/factory-config.yaml"
(cd ../.. && CHART_DEMO_FACTORY_CONFIG="$tmp/factory-config.yaml" go test -count=1 -run TestRenderedDemoChartConfigParses ./internal/factory/config >"$tmp/parse.log" 2>&1) || { echo "FAIL: the rendered factory config does not parse:" >&2; cat "$tmp/parse.log" >&2; fail=1; }
fq() { yq -e "$1" - <<<"$fcfg" >/dev/null 2>&1 || { echo "FAIL: factory config: $2" >&2; fail=1; }; }
fq '.demo == true' 'demo: true'
fq '.broker.url == "https://room-broker.maku.svc.cluster.local:8443" and .broker.caFile == "/etc/agent-factory/openbao-ca/ca.crt" and .broker.tokenFile == "/var/run/secrets/agents/rooms/token"' 'the broker over https with the mounted CA and the projected token'
fq '.runs.group == "maku.ogenki.io" and .runs.namespace == "agents" and .runs.namePrefix == "run-"' 'the portable runs kind'
[[ "$(yq '.runs | del(.gatewayIdentity)' - <<<"$fcfg" | yq -o=json -I0 'sort_keys(.)' -)" == "$(yq '.runs' - <<<"$bcfg" | yq -o=json -I0 'sort_keys(.)' -)" ]] || { echo "FAIL: the factory and the broker disagree on runs" >&2; fail=1; }
fq '.loops.standard.scope == "scoper" and (.loops.standard.judge | length > 0)' 'the standard workflow has a scoper and a judge'
fq '.templates.solo.roles | contains(["reviewer"])' 'solo carries the reviewer'
fq '.repositories | length == 1' 'one repository'
fq '.repositories[0].merge.gateStatus == true and .repositories[0].merge.policyBot == false' 'gateStatus on, policy-bot off'
fq '.repositories[0].merge.approveToMerge == true' "approve-to-merge on: a maintainer's approval of the head merges it"
fq '.repositories[0].triggerLabel == "factory/ready"' 'the factory/ready trigger'
fq '.repositories[0].classes | (has("docs-links") and has("revert"))' 'docs-links and revert'
fq '[.repositories[0].classes[] | select(.shadow != true)] | length == 0' 'every class is in shadow'
fq '[.repositories[0].classes[] | select((.allowedFiles | length) == 0)] | length == 0' 'every class carries allowedFiles'
fq '.github.mergerAppIDFile == .github.appIDFile and .github.mergerKeyFile == .github.privateKeyFile' 'the merger signs with the same App files'
fq '.github.mergerAppIDFile == "/etc/agent-factory-github/app_id" and .github.mergerKeyFile == "/etc/agent-factory-github/private_key"' 'apps.merger.mode factory: the factory App files, as before (D12)'
fq '.repositories[0].merge.mergerLogin == .factoryLogin' 'folded, the merger login is the factory login (D12)'
ynone 'select(.kind == "Deployment" and .metadata.name == "agent-factory") | .spec.template.spec.volumes[] | select(.name == "merger")' 'apps.merger.mode factory: no merger volume (D12)'
fq '((.meter.url // "") == "") and (.api | has("humanIssuer") | not)' 'model.mode secret: no meter, no human API keys'
# The umbrella passes the overlap rollout through the factory's config, with no parallel value.
for mode in shadow enforce; do
  out="$(helm template af . -n maku "${args[@]}" --set maku-factory.config.intake.overlap.mode="$mode" \
    --set maku-factory.config.intake.overlap.scoperEnforcement=true)"
  fcfg="$(yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml"' - <<<"$out")"
  got="$(yq '.intake.overlap.mode' - <<<"$fcfg")"
  [ "$got" = "$mode" ] || { echo "FAIL: factory config.intake.overlap.mode=$mode rendered as '$got'" >&2; fail=1; }
  fq '.intake.overlap.scoperEnforcement == true' 'overlap scoperEnforcement passthrough'
done
# clusterDomain must agree at the three places that carry it
msg="$(helm template af . -n maku "${args[@]}" --set clusterDomain=a.test --set maku.clusterDomain=a.test 2>&1 >/dev/null || true)"
grep -qF 'clusterDomain' <<<"$msg" && grep -qF 'must be equal' <<<"$msg" || { echo "FAIL: a clusterDomain that differs from maku-factory's does not fail" >&2; fail=1; }
# v4 D10: per-run tokens are two halves, and only the factory may create the runs it mints for
# v4 step 8 (Q14): the factory mints each run's token, or a demo names a laptop's PAT; never both, never neither.
msg="$(helm template af . -n maku "${args[@]}" --set maku.runController.gitSecret=agent-git 2>&1 >/dev/null || true)"
grep -qF 'maku-factory.runTokens.perRun and maku.runController.gitSecret ("agent-git"): choose one' <<<"$msg" || { echo "FAIL: perRun beside a laptop PAT renders" >&2; fail=1; }
msg="$(helm template af . -n maku "${args[@]}" --set maku-factory.runTokens.perRun=false 2>&1 >/dev/null || true)"
grep -qF 'maku-factory.runTokens.perRun: the factory mints each run' <<<"$msg" || { echo "FAIL: a factory without perRun and without a PAT renders" >&2; fail=1; }
msg="$(helm template af . -n maku "${args[@]}" --set maku-factory.runTokens.perRun=true \
  --set maku.agentRunPolicies.creators=null 2>&1 >/dev/null || true)"
grep -qF 'maku-factory.runTokens.perRun needs maku.agentRunPolicies.creators' <<<"$msg" || { echo "FAIL: perRun without agentRunPolicies.creators renders" >&2; fail=1; }
msg="$(helm template af . -n other "${args[@]}" 2>&1 >/dev/null || true)"
grep -qF 'does not name this release' <<<"$msg" || { echo "FAIL: the demo in another namespace renders with creators naming maku's factory" >&2; fail=1; }
# secrets: rendered from values, or not at all when an existing Secret is named
ykind Secret 'select(.metadata.name == "agent-model") | (.metadata.namespace == "agents" and .stringData.base_url == "http://model.example.test/v1" and .stringData.model == "m1" and .stringData.api_key == "k1")' 'agent-model in the runs namespace from demo.model'
ykind Secret 'select(.metadata.name == "agent-factory-github") | (.metadata.namespace == "maku" and .stringData.app_id == "123" and .stringData.private_key == "pem1")' 'agent-factory-github from demo.githubApp'
ynone 'select(.kind == "Secret" and (.metadata.name == "agent-git" or .metadata.name == "agent-git-read")) | .metadata.name' 'no shared git Secret is rendered: each run gets its own'
ynone 'select(.kind == "Secret" and .metadata.name == "agent-model") | select(.stringData | has("judge_model")) | .metadata.name' 'no judge_model without demo.model.judgeName: the judge runs on the run model'
judge="$(helm template af . -n maku "${args[@]}" --set demo.model.judgeName=small)"
[[ "$(yq ea 'select(.kind == "Secret" and .metadata.name == "agent-model") | .stringData.judge_model' - <<<"$judge")" == small ]] || { echo "FAIL: demo.model.judgeName does not write judge_model" >&2; fail=1; }
exist="$(helm template af . -n maku "${img[@]}" -f values-demo.yaml -f tests/values-demo-secret.yaml --set demo.model.existingSecret=agent-model --set demo.githubApp.existingSecret=agent-factory-github)"
for n in agent-model agent-factory-github; do
  [[ -z "$(yq ea "select(.kind == \"Secret\" and .metadata.name == \"$n\") | .metadata.name" - <<<"$exist")" ]] || { echo "FAIL: $n is rendered although its existingSecret is set" >&2; fail=1; }
done
msg="$(helm template af . -n maku "${img[@]}" -f values-demo.yaml -f tests/values-demo-secret.yaml 2>&1 >/dev/null || true)"
grep -qF 'demo.model.baseURL' <<<"$msg" || { echo "FAIL: no model values and no existingSecret does not fail" >&2; fail=1; }
msg="$(helm template af . -n maku "${img[@]}" -f values-demo.yaml -f tests/values-demo-secret.yaml --set demo.model.existingSecret=other --set demo.githubApp.existingSecret=agent-factory-github 2>&1 >/dev/null || true)"
grep -qF 'must have that name' <<<"$msg" || { echo "FAIL: an existingSecret the controller does not read does not fail" >&2; fail=1; }

# The model gateway (plan v4 step 4, Task 5; D25): off by default, so the demo golden above is the
# byte-identical proof. On, with cnref-like values, its objects render in the release namespace.
yq -e '.maku-gateway.enabled == false and .agentgateway.enabled == false' values.yaml >/dev/null 2>&1 || { echo "FAIL: values.yaml does not disable maku-gateway and agentgateway" >&2; fail=1; }
# cnref-like values serve the planner, so the broker is pointed at the gateway (Task 12, GW8)
# values-demo.yaml's own provider stays beside cnref's (Helm cannot drop a map key): it is given a host.
yq '{"maku-gateway": (. * {"providers": {"demo": {"host": "unused.example.test"}}}), "maku": {"broker": {"modelGateway": {"service": "model-gateway"}}}}' ../maku-gateway/tests/values-cnref-like.yaml >"$tmp/gateway.yaml"
gw="$(helm template af . -n maku "${args[@]}" -f "$tmp/gateway.yaml")" || { echo "FAIL: the demo with the gateway does not render" >&2; fail=1; gw=''; }
# objects < RENDER: every object of a render as kind/namespace/name, the release namespace when unset.
objects() { yq e 'select(.kind != null) | .kind + "/" + (.metadata.namespace // "maku") + "/" + .metadata.name' - | grep -vx -- '---' | sort; }
gwobjs='^(Gateway|HTTPRoute|AgentgatewayParameters|AgentgatewayBackend|AgentgatewayPolicy)/|^(NetworkPolicy|ConfigMap|ClusterRoleBinding)/maku/model-gateway'
got="$(objects <<<"$gw" | grep -E "$gwobjs" | cut -d/ -f1,2 | sort -u | paste -sd, -)"
[[ $got == "AgentgatewayBackend/maku,AgentgatewayParameters/maku,AgentgatewayPolicy/maku,ClusterRoleBinding/maku,ConfigMap/maku,Gateway/maku,HTTPRoute/maku,NetworkPolicy/maku" ]] ||
  { echo "FAIL: the gateway's objects are not all in the release namespace (got '$got')" >&2; fail=1; }
demo="$(helm template af . -n maku "${args[@]}")"
diff <(objects <<<"$demo") <(objects <<<"$gw" | grep -vE "$gwobjs") >&2 || { echo "FAIL: turning the gateway on adds or drops another object" >&2; fail=1; }
ctl="$(helm template af . -n maku "${args[@]}" --set agentgateway.enabled=true | yq e 'select(.kind == "Deployment" and .spec.template.metadata.labels."app.kubernetes.io/name" == "agentgateway") | .spec.template.spec.containers[0].image' -)"
[[ $ctl == *"controller:v1.8.1@sha256:3020537a8a54041b7fdfe011e1510d24956056ca82788beb72e9e2643f465813" ]] || { echo "FAIL: agentgateway.enabled does not render the pinned controller (got '$ctl')" >&2; fail=1; }
msg="$(helm template af . -n maku "${args[@]}" -f "$tmp/gateway.yaml" --set maku-gateway.runs.namespace=other 2>&1 >/dev/null || true)"
grep -qF 'maku-gateway.runs (namespace "other", namePrefix "run-") must equal maku.runs (namespace "agents", namePrefix "run-")' <<<"$msg" || { echo "FAIL: a runs mismatch does not fail naming both keys (got: $msg)" >&2; fail=1; }
msg="$(helm template af . -n maku "${args[@]}" -f "$tmp/gateway.yaml" --set maku-gateway.broker.serviceAccount=other 2>&1 >/dev/null || true)"
grep -qF 'maku-gateway.broker.serviceAccount "other" must be the broker' <<<"$msg" || { echo "FAIL: a broker ServiceAccount mismatch does not fail (got: $msg)" >&2; fail=1; }
# The broker's clients (Task 12, GW8): the gateway serving the planner and the broker pointed at it agree.
[[ "$(yq ea 'select(.kind == "Deployment" and .metadata.name == "room-broker") | .spec.template.spec.volumes[] | select(.name == "model-gateway") | .projected.sources | map(.serviceAccountToken.audience) | join(",")' - <<<"$gw")" == "maku-gateway.client.planner,maku-gateway.client.classifier" ]] ||
  { echo "FAIL: the umbrella with the gateway does not mount the broker's client tokens" >&2; fail=1; }
gwbad() { # gwbad 'expected message' --set ...: the gateway render must fail with it
  local want="$1" msg; shift
  msg="$(helm template af . -n maku "${args[@]}" -f "$tmp/gateway.yaml" "$@" 2>&1 >/dev/null || true)"
  grep -qF -- "$want" <<<"$msg" || { echo "FAIL: $* does not fail with \"$want\" (got: $msg)" >&2; fail=1; }
}
gwbad 'maku-gateway.clients.planner.enabled needs maku.broker.modelGateway.service "model-gateway" (got "")' --set maku.broker.modelGateway.service=
gwbad 'maku.broker.modelGateway.port 9000 must equal maku-gateway.listeners.clients 8082' --set maku.broker.modelGateway.port=9000
gwbad 'maku.broker.modelGateway.audiencePrefix "other" must equal maku-gateway.audiencePrefix "maku-gateway"' --set maku.broker.modelGateway.audiencePrefix=other
gwbad 'maku.broker.modelGateway.namespace "elsewhere" must be the release namespace "maku"' --set maku.broker.modelGateway.namespace=elsewhere
gwbad 'maku.broker.human.intake.plan routes through maku-gateway (no url set), but maku-gateway.clients.planner.enabled is false' \
  --set maku-gateway.clients.planner.enabled=false --set maku.broker.human.intake.plan.enabled=true
gwbad 'maku.broker.human.intake.plan.internal routes through maku-gateway (no url set), but maku-gateway.clients.plannerInternal.enabled is false' \
  --set maku.broker.human.intake.plan.enabled=true --set maku.broker.human.intake.plan.internal.enabled=true
helm template af . -n maku "${args[@]}" -f "$tmp/gateway.yaml" \
  --set 'maku-gateway.providers.anthropic.dataClasses={public,internal}' \
  --set maku-gateway.clients.plannerInternal.enabled=true \
  --set maku-gateway.clients.plannerInternal.provider=anthropic \
  --set maku-gateway.clients.plannerInternal.model=claude-sonnet-4-6 \
  --set maku.broker.human.intake.plan.enabled=true \
  --set maku.broker.human.intake.plan.internal.enabled=true >/dev/null 2>&1 ||
  { echo "FAIL: umbrella with plannerInternal enabled on an internal-class provider does not render" >&2; fail=1; }
gwbad 'maku.broker.chat.intents routes through maku-gateway (no url set), but maku-gateway.clients.classifier.enabled is false' \
  --set maku.broker.human.mode=oidc --set maku.broker.chat.intents.enabled=true
gwbad 'maku.broker.chat.intents.internal routes through maku-gateway (no internalURL set), but maku-gateway.clients.classifierInternal.enabled is false' \
  --set maku.broker.human.mode=oidc --set maku-gateway.clients.classifier.enabled=true --set maku-gateway.clients.classifier.provider=zai --set maku-gateway.clients.classifier.model=glm-4.5-air \
  --set maku.broker.chat.intents.enabled=true --set maku.broker.chat.intents.internal.enabled=true
out_ci="$(helm template af . -n maku "${args[@]}" -f "$tmp/gateway.yaml" \
  --set maku.broker.human.mode=oidc \
  --set 'maku-gateway.providers.anthropic.dataClasses={public,internal}' \
  --set maku-gateway.clients.classifier.enabled=true --set maku-gateway.clients.classifier.provider=zai --set maku-gateway.clients.classifier.model=glm-4.5-air \
  --set maku-gateway.clients.classifierInternal.enabled=true --set maku-gateway.clients.classifierInternal.provider=anthropic --set maku-gateway.clients.classifierInternal.model=claude-haiku-4-5 \
  --set maku.broker.chat.intents.enabled=true --set maku.broker.chat.intents.internal.enabled=true --set maku.broker.chat.intents.mode=on)" ||
  { echo "FAIL: umbrella with classifierInternal enabled on an internal-class provider does not render" >&2; fail=1; out_ci=''; }
yq ea -e 'select(.kind == "ConfigMap" and .metadata.name == "room-broker-config") | .data."config.yaml" | from_yaml | (.human.chat.intents.url == "http://model-gateway.maku.svc.cluster.local:8082/clients/classifier/v1" and .human.chat.intents.internalURL == "http://model-gateway.maku.svc.cluster.local:8082/clients/classifier-internal/v1" and .human.chat.intents.mode == "on")' - <<<"$out_ci" >/dev/null 2>&1 ||
  { echo "FAIL: umbrella classifierInternal did not wire human.chat.intents.internalURL" >&2; fail=1; }
yq ea -e 'select(.kind == "Deployment" and .metadata.name == "room-broker") | [.spec.template.spec.volumes[] | select(.name == "model-gateway") | .projected.sources[].serviceAccountToken.audience] | contains(["maku-gateway.client.classifier-internal"])' - <<<"$out_ci" >/dev/null 2>&1 ||
  { echo "FAIL: umbrella classifierInternal did not mount classifier-internal projected token" >&2; fail=1; }
# a block with its own url and apiKeyFile keeps working beside the gateway (D25)
helm template af . -n maku "${args[@]}" -f "$tmp/gateway.yaml" --set maku-gateway.clients.planner.enabled=false \
  --set maku.broker.human.intake.plan.enabled=true --set maku.broker.human.intake.plan.url=http://gw.ai.svc:8080/v1 \
  --set maku.broker.human.intake.plan.apiKeyFile=/etc/planner/key >/dev/null 2>&1 ||
  { echo "FAIL: a planner with its own url and apiKeyFile does not render beside the gateway" >&2; fail=1; }

# The gateway demo (plan v4 step 4, Task 10; the shipped demo since step 7 R4): runs call the gateway with
# their own token, and no provider key reaches the runs namespace.
out="$(helm template af . -n maku "${gwd[@]}")" || { echo "FAIL: the gateway demo does not render" >&2; fail=1; out=''; }
ynone 'select(.kind == "Secret" and .metadata.name == "agent-model")' 'the gateway demo renders no agent-model'
ykind ConfigMap 'select(.metadata.name == "room-broker-config") | (.data."config.yaml" | from_yaml | .install.unsafe | join(",")) == "unsafe_allow_runc,network_policy_none"' 'the gateway demo: no model key in the sandbox on the banner'
ynone 'select(.kind == "Secret" and .metadata.namespace == "agents")' 'the gateway demo renders no Secret in the runs namespace'
ykind Secret 'select(.metadata.name == "demo-model") | (.metadata.namespace == "maku" and .stringData.apiKey == "k1")' 'the demo key is its provider'"'"'s Secret, in the release namespace'
ykind AgentgatewayBackend '(.metadata.name == "demo-agent-default" or .metadata.name == "demo-tier-light" or .metadata.name == "model-gateway-jwks")' 'the demo provider serves agent-default'
ykind ConfigMap 'select(.metadata.name=="run-controller-config") | .data."config.yaml" | from_yaml | (.model.mode == "gateway" and .model.gateway.url == "http://model-gateway.maku.svc.cluster.local" and (.model.gateway.aliases.public | join(",")) == "agent-default,tier-light" and (has("modelSecret") | not))' 'the gateway demo: the run-controller calls this release'"'"'s model-gateway'
ykind ConfigMap 'select(.metadata.name=="agent-factory-config") | .data."config.yaml" | from_yaml | .runs.gatewayIdentity == true' 'the gateway demo: the factory states its runs carry a gateway identity'
yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml"' - <<<"$out" >"$tmp/gw-factory-config.yaml"
(cd ../.. && CHART_DEMO_FACTORY_CONFIG="$tmp/gw-factory-config.yaml" go test -count=1 -run TestRenderedDemoChartConfigParses ./internal/factory/config >"$tmp/parse-gw.log" 2>&1) ||
  { echo "FAIL: the gateway demo's factory config does not parse:" >&2; cat "$tmp/parse-gw.log" >&2; fail=1; }
# The demo's usage store (demo.metrics): one VictoriaMetrics that scrapes the gateway's pods alone, which
# the gateway's own NetworkPolicy admits on 15020 and which admits the factory alone, and a meter that
# reads it. The demo's runs are priced once values add meter.prices (hack/demo/lib.sh).
jkind Deployment 'select(.metadata.name == "demo-metrics") | .spec.template.spec | (.containers[0].image | test("^docker.io/victoriametrics/victoria-metrics:v[0-9.]+@sha256:[0-9a-f]{64}$")) and (.containers[0].args | index("-retentionPeriod=1d") != null) and .containers[0].resources.requests.memory == "64Mi" and .volumes[1].emptyDir.sizeLimit == "512Mi"' 'the demo renders its usage store, pinned, one day, on an emptyDir'
ykind ConfigMap 'select(.metadata.name == "demo-metrics") | .data."scrape.yaml" | from_yaml | ((.scrape_configs | length) == 1 and .scrape_configs[0].job_name == "model-gateway" and (.scrape_configs[0].kubernetes_sd_configs[0].namespaces.names | join(",")) == "maku" and .scrape_configs[0].kubernetes_sd_configs[0].selectors[0].label == "gateway.networking.k8s.io/gateway-name=model-gateway")' 'the usage store scrapes the model gateway and nothing else'
jkind NetworkPolicy 'select(.metadata.name == "model-gateway") | [.spec.ingress[] | select(.ports[0].port == 15020) | .from[0].podSelector.matchLabels."app.kubernetes.io/name"] == ["demo-metrics"]' 'the gateway admits the usage store on 15020'
jkind NetworkPolicy 'select(.metadata.name == "demo-metrics") | (.spec.ingress | length == 1) and .spec.ingress[0].from[0].podSelector.matchLabels."app.kubernetes.io/name" == "agent-factory"' 'the usage store admits the factory alone'
ykind ConfigMap 'select(.metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | (.meter.url == "http://demo-metrics.maku.svc.cluster.local:8428" and (.meter.query | test("gen_ai_request_model")) and (.meter.throttle.promQuery | length) > 0 and (.meter | has("prices") | not) and .facts.finalSpend == true)' 'the demo meters by served model, prices nothing by itself, and claims a final spend'
none="$(helm template af . -n maku "${gwd[@]}" --set demo.metrics.enabled=false)" || { echo "FAIL: the demo without its usage store does not render" >&2; fail=1; none=''; }
! yq -e 'select(.kind == "Deployment" and .metadata.name == "demo-metrics")' - <<<"$none" >/dev/null 2>&1 || { echo "FAIL: demo.metrics.enabled=false still renders the usage store" >&2; fail=1; }
# The cluster-tools leg's generated provider values must satisfy the gateway schema.
awk '/^  cat >"\$work\/cluster-tools-gateway.yaml" <<EOF$/ {copy=1; next} copy && /^EOF$/ {exit} copy' tests/install.sh >"$tmp/cluster-tools-gateway.yaml"
yq -e '."maku-gateway".providers.stub.preset == "custom"' "$tmp/cluster-tools-gateway.yaml" >/dev/null 2>&1 ||
  { echo "FAIL: the cluster-tools stub provider does not use preset custom" >&2; fail=1; }
helm template af . -n maku "${gwd[@]}" -f "$tmp/cluster-tools-gateway.yaml" >/dev/null ||
  { echo "FAIL: the cluster-tools leg's generated gateway values do not render" >&2; fail=1; }
# Task 17: the metering leg's values (install.sh METERING=1): a meter with a PromQL throttle and a split
# on the portable kind, which the factory accepts with runs.gatewayIdentity.
mout="$(helm template af . -n maku "${gwd[@]}" -f tests/metering-values.yaml \
  --set maku-gateway.aliases.public.agent-default.model=echo-default --set maku-gateway.aliases.public.tier-light.model=echo-light)" || { echo "FAIL: the metering values do not render" >&2; fail=1; mout=''; }
yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml"' - <<<"$mout" >"$tmp/metering-config.yaml"
yq -e '.loops.standard.split.maxChildren == 3 and .meter.throttle.promQuery != null and .runs.gatewayIdentity' "$tmp/metering-config.yaml" >/dev/null 2>&1 ||
  { echo "FAIL: the metering config lacks its split, throttle or identity" >&2; fail=1; }
(cd ../.. && CHART_DEMO_FACTORY_CONFIG="$tmp/metering-config.yaml" go test -count=1 -run TestRenderedDemoChartConfigParses ./internal/factory/config >"$tmp/parse-m.log" 2>&1) ||
  { echo "FAIL: the metering leg's factory config does not parse:" >&2; cat "$tmp/parse-m.log" >&2; fail=1; }
# The factory-level USD proof's values (intake.sh USD=1): gateway-mode runs on the stub provider, a
# meter, and a catalog that prices every model the gateway serves, the runs' and the broker clients'.
uout="$(helm template af . -n maku -f values-demo.yaml "${img[@]}" --set demo.githubApp.id=1 --set demo.githubApp.privateKey=pem1 \
  -f tests/intake-values.yaml --set maku-gateway.identity.issuer=https://kubernetes.default.svc.cluster.local -f tests/usd-values.yaml)" ||
  { echo "FAIL: the USD proof's values do not render" >&2; fail=1; uout=''; }
yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml"' - <<<"$uout" >"$tmp/usd-config.yaml"
yq -e '.runs.gatewayIdentity and .meter.url == "http://demo-metrics.maku.svc.cluster.local:8428" and .meter.prices."stub-default".input == 1000' "$tmp/usd-config.yaml" >/dev/null 2>&1 ||
  { echo "FAIL: the USD proof's factory config lacks its identity, meter or prices" >&2; fail=1; }
(cd ../.. && CHART_FACTORY_CONFIG="$tmp/usd-config.yaml" go test -count=1 -run TestRenderedChartConfigParses ./internal/factory/config >"$tmp/parse-usd.log" 2>&1) ||
  { echo "FAIL: the USD proof's factory config does not parse:" >&2; cat "$tmp/parse-usd.log" >&2; fail=1; }
[[ "$(yq ea 'select(.kind == "ConfigMap" and .metadata.name == "model-gateway-model-catalog") | .data."catalog.json" | from_yaml | .providers.stub.models | keys | sort | join(",")' - <<<"$uout")" == "stub-default,stub-frontier,stub-light" ]] ||
  { echo "FAIL: the USD proof's catalog does not price every model the stub provider serves" >&2; fail=1; }
yq ea 'select(.kind == "ConfigMap" and .metadata.name == "run-controller-config") | .data."config.yaml"' - <<<"$uout" | yq -e '.model.mode == "gateway"' >/dev/null 2>&1 ||
  { echo "FAIL: the USD proof's runs are not in model.mode gateway" >&2; fail=1; }
# GW12: the gateway's prices default to the factory's meter.prices (one source); the gateway's own win.
catalogs() { yq ea '[select(.kind == "ConfigMap" and .metadata.name == "model-gateway-model-catalog")] | length' - <<<"$out"; }
[[ "$(catalogs)" == 1 ]] || { echo "FAIL: the gateway demo renders $(catalogs) model catalogs, want 1" >&2; fail=1; }
ykind ConfigMap 'select(.metadata.name=="model-gateway-model-catalog") | .data."catalog.json" | from_yaml | (.providers | length) == 0' 'the gateway demo without prices: an empty catalog'
out="$(helm template af . -n maku "${gwd[@]}" --set-json 'maku-factory.config.meter.prices={"m1":{"input":1.4,"cacheRead":0.26,"output":4.4},"m2":{"input":3,"cacheRead":0.3,"output":9},"agent-default":{"input":1,"cacheRead":0.1,"output":2}}')" ||
  { echo "FAIL: the gateway demo with factory prices does not render" >&2; fail=1; out=''; }
[[ "$(catalogs)" == 1 ]] || { echo "FAIL: factory prices render $(catalogs) model catalogs, want 1" >&2; fail=1; }
ykind ConfigMap 'select(.metadata.name=="model-gateway-model-catalog") | .data."catalog.json" | from_yaml | .providers.demo.models | ((keys | join(",")) == "m1,m2" and .m1.rates.input == "1.40" and .m1.rates.cacheRead == "0.26" and .m1.rates.output == "4.40" and (.m1.rates | length) == 3)' \
  'the catalog defaults to maku-factory.config.meter.prices, the served models only (agent-default is no provider model)'
# the umbrella-rendered catalog carries maku-gateway's own labels, as the subchart's objects do
[[ "$(yq ea 'select(.kind == "ConfigMap" and .metadata.name == "model-gateway-model-catalog") | .metadata.labels' - <<<"$out")" == \
   "$(yq ea 'select(.kind == "NetworkPolicy" and .metadata.name == "model-gateway") | .metadata.labels' - <<<"$out")" ]] ||
  { echo "FAIL: the umbrella's catalog does not carry maku-gateway's labels" >&2; fail=1; }
# once the factory prices anything, a served model without a row fails the render (review #518)
msg="$(helm template af . -n maku "${gwd[@]}" --set-json 'maku-factory.config.meter.prices={"m1":{"input":1.4,"cacheRead":0.26,"output":4.4}}' 2>&1 >/dev/null || true)"
grep -qF 'maku-gateway serves m2 (tier-light, provider demo) but maku-factory.config.meter.prices has no row for it' <<<"$msg" ||
  { echo "FAIL: a served model with no factory price does not fail the render (got: $msg)" >&2; fail=1; }
out="$(helm template af . -n maku "${gwd[@]}" --set-json 'maku-factory.config.meter.prices={"m1":{"input":1.4,"cacheRead":0.26,"output":4.4}}' \
  --set-json 'maku-gateway.modelCatalog.prices={"m2":{"input":3,"cacheRead":0.3,"output":9}}')" ||
  { echo "FAIL: the gateway demo with its own prices does not render" >&2; fail=1; out=''; }
[[ "$(catalogs)" == 1 ]] || { echo "FAIL: the gateway's own prices render $(catalogs) model catalogs, want 1" >&2; fail=1; }
ykind ConfigMap 'select(.metadata.name=="model-gateway-model-catalog") | .data."catalog.json" | from_yaml | (.providers.demo.models | keys | join(",")) == "m2"' \
  'maku-gateway.modelCatalog.prices wins over the factory'"'"'s'
out="$(helm template af . -n maku "${gwd[@]}")"
yq 'select(.metadata.name=="run-controller-config") | .data."config.yaml"' - <<<"$out" >"$tmp/rc-gateway.yaml"
(cd ../.. && go run ./charts/maku-core/tests/loadconfig run-controller-gateway "$tmp/rc-gateway.yaml") || fail=1
# bad WANT ARGS...: the render fails naming WANT.
bad() {
  local want="$1" msg; shift
  msg="$(helm template af . -n maku "$@" 2>&1 >/dev/null || true)"
  grep -qF -- "$want" <<<"$msg" || { echo "FAIL: $* does not fail with \"$want\" (got: $msg)" >&2; fail=1; }
}
# v4 D8, PR2: the broker and the factory read one identity; a disagreement names both keys.
idv=("${args[@]}" -f tests/identity-values.yaml)
out="$(helm template af . -n maku "${idv[@]}")"
ykind ConfigMap 'select(.metadata.name=="room-broker-config") | .data."config.yaml" | from_yaml | (.human.preset == "generic" and .human.clientIDFile == "/etc/room-broker/oidc/web-client-id" and (.human | has("projectIDFile") | not))' 'the identity values render the generic broker with its ids by Secret'
# step 5 PR C: the identity leg's GitHub account link renders, its broker config filled from the Secret
out="$(helm template af . -n maku "${idv[@]}" -f tests/identity-link-values.yaml)" || { echo 'FAIL: the identity link values do not render' >&2; fail=1; out=''; }
ykind ConfigMap 'select(.metadata.name=="room-broker-config") | .data."config.yaml" | from_yaml | (.human.githubLink.clientIDFile == "/etc/room-broker/github-link/client_id" and .human.githubLink.webURL == "https://e2e-stub.e2e.svc.cluster.local" and .human.access.ttl == "1m" and (.human.access | has("readerFile") | not))' 'the identity link values: the link, and room access without a reader'
yq ea 'select(.kind == "ConfigMap" and .metadata.name == "room-broker-config") | .data."config.yaml"' - <<<"$out" >"$tmp/identity-link.yaml"
(cd ../.. && go run ./charts/maku-core/tests/loadconfig broker "$tmp/identity-link.yaml") || fail=1
fapi=(--set maku-factory.config.api.humanIssuer=https://e2e-stub.e2e.svc.cluster.local --set maku-factory.config.api.preset=generic
      --set maku-factory.config.api.rolesClaim=groups)
helm template af . -n maku "${idv[@]}" "${fapi[@]}" >/dev/null || { echo 'FAIL: an agreeing broker and factory must render' >&2; fail=1; }
bad 'maku.broker.human.rolesClaim "groups" and maku-factory.config.api.rolesClaim "roles" must be equal' "${idv[@]}" "${fapi[@]}" --set maku-factory.config.api.rolesClaim=roles
bad 'maku.broker.human.preset "generic" and maku-factory.config.api.preset "zitadel" must be equal' "${idv[@]}" "${fapi[@]}" --set maku-factory.config.api.preset=zitadel
bad 'maku.broker.human.tokenUse "id" and maku-factory.config.api.tokenUse "access" must be equal' "${idv[@]}" "${fapi[@]}" --set maku-factory.config.api.tokenUse=access
bad 'maku.broker.human.issuer "https://e2e-stub.e2e.svc.cluster.local" and maku-factory.config.api.humanIssuer "https://other" must be equal' "${idv[@]}" "${fapi[@]}" --set maku-factory.config.api.humanIssuer=https://other
bad 'maku.broker.human.groups.member "agents-member" and maku-factory.config.api.groups.member "devs" must be equal' "${idv[@]}" "${fapi[@]}" --set maku-factory.config.api.groups.member=devs
bad 'maku.broker.human.audience "" and maku-factory.config.api.audience "https://api.rooms" must be equal' "${idv[@]}" "${fapi[@]}" --set maku-factory.config.api.audience=https://api.rooms
bad 'maku.broker.human.mcp.sponsoredClientClaim "cid" and maku-factory.config.api.sponsoredClientClaim "" must be equal' "${idv[@]}" "${fapi[@]}" --set maku.broker.human.mcp.sponsoredClientClaim=cid
# A harness is offered only with its image, and Codex only where the factory knows which aliases reach
# the openai preset (concepts: the factory chooses a harness by its config, not by the gateway's).
cdx=("${gwd[@]}" --set maku-gateway.providers.openai.preset=openai --set maku-gateway.providers.openai.existingSecret=openai-key
     --set maku-gateway.aliases.public.tier-light.provider=openai --set maku.runController.images.codex.tag=$digest
     --set-json 'maku-factory.config.runs.harnesses=["openhands","codex"]')
presets='{"public":{"agent-default":"custom","tier-light":"openai"}}'
out="$(helm template af . -n maku "${cdx[@]}" --set-json "maku-factory.config.runs.aliasPresets=$presets")" ||
  { echo 'FAIL: a configured Codex does not render' >&2; fail=1; out=''; }
ykind ConfigMap 'select(.metadata.name=="run-controller-config") | .data."config.yaml" | from_yaml | .images.codex == "ghcr.io/smana/maku-codex:'"$digest"'"' 'Codex: its image reaches the run-controller'
jkind HTTPRoute 'select(.metadata.name=="maku-models-public-tier-light") | [.spec.rules[].matches[].path.value] == ["/m/tier-light/v1/chat/completions", "/m/tier-light/v1/responses"]' 'Codex: the openai alias serves /v1/responses'
for where in defaults.harness evaluation.treatmentHarness; do
  bad "maku-factory.config.$where names codex, whose image is not configured: set maku.runController.images.codex.tag" "${gwd[@]}" --set maku-factory.config.$where=codex
done
bad 'maku-factory.config.runs.harnesses names codex, whose image is not configured' "${cdx[@]}" --set maku.runController.images.codex.tag=
bad 'maku-factory.config.runs.aliasPresets.public {} must be the presets behind maku-gateway.aliases.public' "${cdx[@]}"
bad 'maku-factory.config.runs.aliasPresets.public {"agent-default":"openai","tier-light":"openai"} must be the presets' "${cdx[@]}" \
  --set-json 'maku-factory.config.runs.aliasPresets={"public":{"agent-default":"openai","tier-light":"openai"}}'
# v4 D24 (step 7 PR B): the maku preflight collects the factory's checks, which need its route grant.
# Both are on by default since step 8 (the demo's golden holds them).
bad 'maku.preflight.enabled needs maku-factory.preflight.enabled' "${args[@]}" --set maku-factory.preflight.enabled=false
helm template af . -n maku "${args[@]}" --set maku.preflight.enabled=false --set maku-factory.preflight.enabled=false >/dev/null ||
  { echo 'FAIL: both preflight switches off must render' >&2; fail=1; }
out="$demo_out"
ykind Job 'select(.metadata.labels."app.kubernetes.io/name" == "preflight") | .metadata.annotations."helm.sh/hook" == "test"' 'the demo renders the preflight test hook (v4 step 8)'
ykind CronJob 'select(.metadata.labels."app.kubernetes.io/name" == "preflight") | .spec.suspend == true' 'the demo renders the suspended preflight CronJob (v4 step 8)'
ykind Deployment 'select(.metadata.name == "agent-factory") | (.spec.template.spec.containers[0].env | map(select(.name == "MAKU_PREFLIGHT") | .value) | join(",")) == "true"' 'the demo serves the factory'"'"'s /preflight (v4 step 8)'
# v4 D14, PR10: ExternalSecrets for the seams the values list, against the store they name; off, nothing.
esv=("${args[@]}" -f tests/externalsecrets-values.yaml)
out="$(helm template af . -n maku "${args[@]}")"
ynone 'select(.kind=="ExternalSecret")' 'externalSecrets off renders no ExternalSecret'
out="$(helm template af . -n maku "${esv[@]}")"
es="$(yq ea 'select(.kind=="ExternalSecret")' - <<<"$out")"
if [[ ${UPDATE_GOLDEN:-} == 1 ]]; then printf '%s\n' "$es" >tests/golden/externalsecrets.yaml; fi
printf '%s\n' "$es" | diff -u tests/golden/externalsecrets.yaml - >&2 || { echo 'FAIL: the ExternalSecrets differ from tests/golden/externalsecrets.yaml' >&2; fail=1; }
ykind ExternalSecret 'select(.metadata.name=="db-broker") | (.spec.target.name == "db-broker" and .spec.target.creationPolicy == "Owner" and .spec.target.deletionPolicy == "Retain" and .spec.secretStoreRef.kind == "SecretStore" and .spec.secretStoreRef.name == "agents-secrets" and (.spec.target.template.data.uri | test("^postgresql://")))' 'databaseBroker: its resolved name, Owner and Retain, the named store, the template passed through'
ykind ExternalSecret 'select(.metadata.name=="db-owner") | .spec.dataFrom[0].extract.key == "maku/rooms-owner"' 'a dataFrom.extract is trusted and passed through'
ykind ExternalSecret 'select(.metadata.name=="db-ca") | .spec.refreshInterval == "24h"' 'a seam may set its own refreshInterval'
ykind ExternalSecret 'select(.metadata.name=="agent-factory-intake") | (.metadata.namespace == "maku" and .spec.refreshInterval == "1h" and .apiVersion == "external-secrets.io/v1")' 'a default name, the release namespace, the default refresh, ESO v1'
ynone 'select(.kind=="Secret" and (.metadata.name=="db-broker" or .metadata.name=="agent-factory-intake"))' 'never a Secret beside an ExternalSecret of the same name'
bad 'externalSecrets.enabled needs externalSecrets.storeRef.name' "${esv[@]}" --set externalSecrets.storeRef.name=
bad 'externalSecrets.secrets.databaseBroker: key uri is required (https://maku.build/docs/install/install-secrets/)' "${esv[@]}" --set 'externalSecrets.secrets.databaseBroker.template=null'
bad 'externalSecrets.secrets.databaseBroker: key dsn is required (https://maku.build/docs/install/install-secrets/)' "${esv[@]}" --set maku.broker.database.secretKey=dsn
bad 'externalSecrets.secrets.nope: not a seam id (https://maku.build/docs/install/install-secrets/)' "${esv[@]}" --set-json 'externalSecrets.secrets.nope={"dataFrom":[{"extract":{"key":"x"}}]}'
bad 'externalSecrets.secrets.factoryApp: the demo writes agent-factory-github from demo.githubApp' "${esv[@]}" --set-json 'externalSecrets.secrets.factoryApp={"dataFrom":[{"extract":{"key":"x"}}]}'
bad 'externalSecrets.secrets.databaseBroker: the bundled Postgres (postgres.enabled) writes rooms-broker-dsn' "${args[@]}" -f tests/externalsecrets-values.yaml \
  --set postgres.enabled=true --set maku.broker.database.brokerSecret=rooms-broker-dsn
# Review of #544: a runtime writer refuses its Secret only while it runs; one writer per Secret name.
xf='{"dataFrom":[{"extract":{"key":"x"}}]}'
bad 'externalSecrets.secrets.runGit: no Secret name: set maku.runController.gitSecret' "${esv[@]}" --set-json "externalSecrets.secrets.runGit=$xf"
bad 'externalSecrets.secrets.factoryAPITLS: cert-manager (maku-factory.api.tls.issuerRef) writes factory-api-tls' "${esv[@]}" \
  --set maku-factory.api.tls.secretName=factory-api-tls --set maku-factory.api.tls.issuerRef.name=ca --set-json "externalSecrets.secrets.factoryAPITLS=$xf"
out="$(helm template af . -n maku "${esv[@]}" --set maku-factory.api.tls.secretName=factory-api-tls --set-json "externalSecrets.secrets.factoryAPITLS=$xf")"
ykind ExternalSecret 'select(.metadata.name=="factory-api-tls") | .spec.dataFrom[0].extract.key == "x"' 'without issuerRef the API pair is the operator'"'"'s'
bad 'externalSecrets.secrets.gatewayProvider.demo: the umbrella writes demo-model' "${gwd[@]}" -f tests/externalsecrets-values.yaml \
  --set-json "externalSecrets.secrets.gatewayProvider\.demo=$xf"
bad 'externalSecrets.secrets.runModel: the umbrella writes agent-model' "${esv[@]}" --set-json "externalSecrets.secrets.runModel=$xf"
bad 'externalSecrets.secrets.databaseOwner and externalSecrets.secrets.databaseBroker both target db-broker' "${esv[@]}" --set maku.broker.database.ownerSecret=db-broker
bad 'externalSecrets.secrets.intake: maku-factory.enabled is false' "${esv[@]}" --set maku-factory.enabled=false
bad 'externalSecrets.secrets.databaseCA: data or dataFrom is required' "${esv[@]}" --set 'externalSecrets.secrets.databaseCA.data=null'
out="$(helm template af . -n maku "${esv[@]}" --set externalSecrets.storeRef.kind=ClusterSecretStore)"
ykind ExternalSecret '.spec.secretStoreRef.kind == "ClusterSecretStore"' 'a ClusterSecretStore is accepted'
bad 'maku.runController.model.mode gateway needs maku-gateway.enabled, or maku.runController.model.gateway.service' "${args[@]}" \
  --set maku.runController.model.mode=gateway --set-json 'maku.runController.model.gateway.aliases={"public":["agent-default"]}'
bad "maku.runController.model.gateway.aliases.public [agent-default] must be maku-gateway.aliases.public's keys [agent-default, tier-light]" "${gwd[@]}" \
  --set-json 'maku.runController.model.gateway.aliases={"public":["agent-default"]}'
bad 'maku.runController.model.gateway.audiencePrefix "other" must equal maku-gateway.audiencePrefix "maku-gateway"' "${gwd[@]}" --set maku.runController.model.gateway.audiencePrefix=other
bad 'maku.runController.model.gateway.ports (8090, 8081) must equal maku-gateway.listeners' "${gwd[@]}" --set maku.runController.model.gateway.ports.public=8090
bad 'maku.runController.model.gateway.service "elsewhere" must be empty or maku-gateway.name "model-gateway"' "${gwd[@]}" --set maku.runController.model.gateway.service=elsewhere
bad 'demo.model.baseURL: with maku.runController.model.mode gateway' "${gwd[@]}" --set demo.model.baseURL=http://model.example.test/v1
bad 'maku-factory.config.runs.gatewayIdentity is true but maku.runController.model.mode is "secret"' "${args[@]}" --set maku-factory.config.runs.gatewayIdentity=true
# v4 step 8 (D7, R4): model.mode secret is demo-only; the maku subchart reads its own marker.
bad 'runController.model.mode secret is demo-only (v4 D7)' "${args[@]}" --set maku.demoValues=false
bad 'maku.runController.model.mode gateway needs maku-factory.config.runs.gatewayIdentity: true' "${gwd[@]}" --set maku-factory.config.runs.gatewayIdentity=false
# ANR's form: an external gateway, maku-gateway off.
out="$(helm template af . -n maku "${img[@]}" -f values-demo.yaml --set demo.githubApp.id=123 --set demo.githubApp.privateKey=pem1 --set maku.runController.model.mode=gateway --set maku-gateway.enabled=false --set agentgateway.enabled=false \
  --set maku-factory.config.runs.gatewayIdentity=true \
  --set maku.runController.model.gateway.service=agentgateway --set maku.runController.model.gateway.namespace=ai \
  --set-json 'maku.runController.model.gateway.aliases={"public":["agent-default"]}')" || { echo "FAIL: an external gateway does not render" >&2; fail=1; out=''; }
ykind ConfigMap 'select(.metadata.name=="run-controller-config") | .data."config.yaml" | from_yaml | .model.gateway.url == "http://agentgateway.ai.svc.cluster.local"' 'an external gateway by service and namespace'
ynone 'select(.kind == "Gateway")' 'an external gateway renders no Gateway'

# v4 D9: the bundled Postgres is the demo's alone. The demo gains exactly the third DSN Secret, the
# retention CronJob reading it, and the job's ingress to rooms-db. postgres.enabled=false with the demo
# values renders no database and no DSN Secret, and the broker reads the Secrets it names; without
# demoValues the bundled Postgres on fails, naming D9 (the seam gate, above).
demo="$(helm template af . -n maku "${args[@]}")"
out="$demo"
ykind Secret 'select(.metadata.name == "rooms-retention-dsn") | .stringData.uri | test("^postgresql://rooms_retention:[A-Za-z0-9]{32}@rooms-db[.]maku[.]svc:5432/rooms[?]sslmode=disable$")' 'demo: the retention DSN Secret, as rooms_retention'
ykind CronJob 'select(.metadata.name == "room-broker-retention") | .spec.jobTemplate.spec.template.spec.containers[0].env[0].valueFrom.secretKeyRef.name == "rooms-retention-dsn"' 'demo: the retention CronJob reads rooms-retention-dsn'
ykind NetworkPolicy 'select(.metadata.name == "rooms-db") | (.spec.ingress[0].from | map(.podSelector.matchLabels."app.kubernetes.io/name") | join(",")) == "room-broker,room-broker-retention"' 'demo: rooms-db admits the broker and the retention job'
out="$(helm template af . -n maku "${args[@]}" --set postgres.enabled=false)"
ynone 'select(.kind == "StatefulSet" or .kind == "Service" and .metadata.name == "rooms-db" or .kind == "ConfigMap" and .metadata.name == "rooms-db-init" or .kind == "NetworkPolicy" and .metadata.name == "rooms-db" or .kind == "Secret" and (.metadata.name | test("^rooms-")))' 'postgres.enabled=false still renders the bundled database or its Secrets'
got=$(yq ea '[select(.kind == "Deployment" and .metadata.name == "room-broker") | .spec.template.spec | (.initContainers[0].env[0].valueFrom.secretKeyRef.name, .containers[0].env[] | select(.name == "ROOMS_DATABASE_URL") | .valueFrom.secretKeyRef.name)] + [select(.kind == "CronJob") | .spec.jobTemplate.spec.template.spec.containers[0].env[0].valueFrom.secretKeyRef.name] | join(",")' - <<<"$out")
[[ $got == "rooms-owner-dsn,rooms-broker-dsn,rooms-retention-dsn" ]] || { echo "FAIL: postgres.enabled=false: the broker and the job read '$got', want the three named Secrets" >&2; fail=1; }
yq -e '.postgres.enabled == false' values.yaml >/dev/null 2>&1 || { echo "FAIL: values.yaml does not turn the bundled Postgres off" >&2; fail=1; }

# values-mine.example.yaml renders (dummy values for the CHANGE lines) and its config parses
sed -e 's#sk-change-me#k1#' -e 's#id: "123456"#id: "123"#' -e 's#my-app\[bot\]#maku-demo[bot]#' values-mine.example.yaml >"$tmp/mine.yaml"
mine="$(helm template af . -n maku "${img[@]}" -f values-demo.yaml -f "$tmp/mine.yaml")" || { echo "FAIL: values-mine.example.yaml does not render" >&2; fail=1; mine=''; }
if [[ -n $mine ]]; then
  yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml"' - <<<"$mine" >"$tmp/mine-config.yaml"
  yq -e '.repositories | length == 1' "$tmp/mine-config.yaml" >/dev/null 2>&1 || { echo "FAIL: the example's config lacks its repository" >&2; fail=1; }
  yq -e '.repositories[0].merge.approveToMerge == true' "$tmp/mine-config.yaml" >/dev/null 2>&1 || { echo "FAIL: the example's repository drops approve-to-merge" >&2; fail=1; }
  (cd ../.. && CHART_DEMO_FACTORY_CONFIG="$tmp/mine-config.yaml" go test -count=1 -run TestRenderedDemoChartConfigParses ./internal/factory/config >"$tmp/parse2.log" 2>&1) || { echo "FAIL: the example's config does not parse:" >&2; cat "$tmp/parse2.log" >&2; fail=1; }
fi

# v4 step 6 Task 4 (D21, EX12): opt-in ServiceMonitors and PodMonitors. Off (the default), none;
# the golden above already holds the demo byte for byte.
out="$(helm template af . -n maku "${args[@]}")"
ynone 'select(.kind == "ServiceMonitor" or .kind == "PodMonitor" or .kind == "PrometheusRule") | .kind' 'monitoring off renders a monitoring object'
mon=(--set monitoring.serviceMonitor.enabled=true --set-json 'monitoring.serviceMonitor.labels={"release":"prom"}')
out="$(helm template af . -n maku "${args[@]}" "${mon[@]}")" || { echo "FAIL: monitoring.serviceMonitor.enabled does not render" >&2; fail=1; out=''; }
got=$(yq ea '[select(.kind == "ServiceMonitor" or .kind == "PodMonitor") | .kind + "/" + .metadata.name] | sort | join(" ")' - <<<"$out")
want="PodMonitor/maku-run-controller ServiceMonitor/agent-factory ServiceMonitor/room-broker"
[[ $got == "$want" ]] || { echo "FAIL: the scrape objects are '$got', want '$want'" >&2; fail=1; }
ykind ServiceMonitor '((.spec.endpoints | length) == 1 and .spec.endpoints[0].port == "metrics" and .spec.endpoints[0].path == "/metrics" and .spec.endpoints[0].interval == "30s")' 'each ServiceMonitor scrapes port metrics, /metrics, every 30s'
ykind ServiceMonitor 'select(.metadata.name == "room-broker") | .spec.selector.matchLabels."app.kubernetes.io/name" == "room-broker"' 'the broker ServiceMonitor selects the room-broker Service'
ykind ServiceMonitor 'select(.metadata.name == "agent-factory") | .spec.selector.matchLabels."app.kubernetes.io/name" == "agent-factory"' 'the factory ServiceMonitor selects the agent-factory Service'
ykind PodMonitor '((.spec.podMetricsEndpoints | length) == 1 and .spec.podMetricsEndpoints[0].port == "metrics" and .spec.podMetricsEndpoints[0].path == "/metrics")' 'each PodMonitor scrapes the pod port metrics, /metrics'
ykind PodMonitor 'select(.metadata.name == "maku-run-controller") | (.spec.selector.matchLabels."app.kubernetes.io/name" == "run-controller" and (.spec.podMetricsEndpoints[0].relabelings[] | select(.targetLabel == "job") | .replacement) == "run-controller")' 'the run-controller PodMonitor selects its pods, job run-controller'
ykind ServiceMonitor '(.metadata.labels.release == "prom" and .metadata.namespace == "maku")' 'monitoring.serviceMonitor.labels reach the ServiceMonitors'
ykind PodMonitor '(.metadata.labels.release == "prom" and .metadata.namespace == "maku")' 'monitoring.serviceMonitor.labels reach the PodMonitors'
# kubernetes mode adds the egress proxy's PodMonitor, and needs a scraper the policies admit
out="$(helm template af . -n maku "${args[@]}" "${mon[@]}" --set maku.networkPolicies.mode=kubernetes \
  --set-json 'maku.networkPolicies.kubernetes.metricsFrom=[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"monitoring"}}}]')" ||
  { echo "FAIL: monitoring in kubernetes mode does not render" >&2; fail=1; out=''; }
ykind PodMonitor 'select(.metadata.name == "maku-egress-proxy") | (.spec.selector.matchLabels."app.kubernetes.io/name" == "egress-proxy" and .spec.podMetricsEndpoints[0].port == "metrics")' 'kubernetes mode: the egress proxy PodMonitor'
bad 'monitoring.serviceMonitor.enabled in maku.networkPolicies.mode kubernetes needs maku.networkPolicies.kubernetes.metricsFrom: the scraper could not reach :9090' \
  "${args[@]}" "${mon[@]}" --set maku.networkPolicies.mode=kubernetes
# cilium mode: the broker's and the run-controller's CNPs admit :9090 only from the
# scraper monitoring.serviceMonitor.cilium.fromEndpoints names, in one extra CNP rendered only with
# monitoring on; empty, the render fails
cil=(--set maku.networkPolicies.mode=cilium)
ynone 'select(.kind == "CiliumNetworkPolicy" and .metadata.name == "maku-metrics") | .kind' 'monitoring off renders the scrape CNP'
out="$(helm template af . -n maku "${args[@]}" "${cil[@]}")"
ynone 'select(.kind == "CiliumNetworkPolicy" and .metadata.name == "maku-metrics") | .kind' 'cilium mode without monitoring renders the scrape CNP'
bad 'monitoring.serviceMonitor.enabled in maku.networkPolicies.mode cilium needs monitoring.serviceMonitor.cilium.fromEndpoints: the scraper could not reach :9090' \
  "${args[@]}" "${mon[@]}" "${cil[@]}"
out="$(helm template af . -n maku "${args[@]}" "${mon[@]}" "${cil[@]}" \
  --set-json 'monitoring.serviceMonitor.cilium.fromEndpoints=[{"matchLabels":{"io.kubernetes.pod.namespace":"monitoring","app.kubernetes.io/name":"prometheus"}}]')" ||
  { echo "FAIL: monitoring in cilium mode does not render" >&2; fail=1; out=''; }
ykind CiliumNetworkPolicy 'select(.metadata.name == "maku-metrics") | ((.spec.endpointSelector.matchExpressions[0].values | join(",")) == "room-broker,run-controller" and .spec.ingress[0].fromEndpoints[0].matchLabels."app.kubernetes.io/name" == "prometheus" and .spec.ingress[0].toPorts[0].ports[0].port == "9090" and (.spec | has("egress") | not))' 'cilium mode: the scrape CNP admits the scraper on :9090 to the broker and the run-controller, and adds no egress'
# maku-gateway adds its proxies' PodMonitor (the pod's metrics port, 15020); its NetworkPolicy must
# admit the scraper (metrics.allowFrom), unless its mode is none
bad 'monitoring.serviceMonitor.enabled with maku-gateway.networkPolicy.mode "kubernetes" needs maku-gateway.metrics.allowFrom: the scraper could not reach :15020' "${gwd[@]}" "${mon[@]}" --set-json 'maku-gateway.metrics.allowFrom=[]'
out="$(helm template af . -n maku "${gwd[@]}" "${mon[@]}" --set maku-gateway.networkPolicy.mode=none)" || { echo "FAIL: monitoring with maku-gateway mode none does not render" >&2; fail=1; out=''; }
ykind PodMonitor 'select(.metadata.name == "maku-gateway") | .kind == "PodMonitor"' 'maku-gateway mode none: the PodMonitor needs no allowFrom'
out="$(helm template af . -n maku "${gwd[@]}" "${mon[@]}" --set-json 'maku-gateway.metrics.allowFrom=[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"monitoring"}}}]')" || { echo "FAIL: monitoring with maku-gateway does not render" >&2; fail=1; out=''; }
ykind PodMonitor 'select(.metadata.name == "maku-gateway") | (.spec.selector.matchLabels."gateway.networking.k8s.io/gateway-name" == "model-gateway" and .spec.podMetricsEndpoints[0].port == "metrics" and .spec.podMetricsEndpoints[0].path == "/metrics")' 'maku-gateway: the model-gateway proxies PodMonitor'
# the gateway group's rules read the job that PodMonitor sets
out="$(helm template af . -n maku "${gwd[@]}" -f tests/metering-values.yaml --set maku-gateway.aliases.public.agent-default.model=echo-default \
  --set maku-gateway.aliases.public.tier-light.model=echo-light "${mon[@]}" --set monitoring.prometheusRule.enabled=true)"
job="$(yq ea 'select(.kind == "PodMonitor" and .metadata.name == "maku-gateway") | .spec.podMetricsEndpoints[0].relabelings[] | select(.targetLabel == "job") | .replacement' - <<<"$out")"
[[ $job == model-gateway ]] || { echo "FAIL: the maku-gateway PodMonitor sets job '$job'" >&2; fail=1; }
n="$(yq ea 'select(.kind == "PrometheusRule") | .spec.groups[] | select(.name == "maku-gateway") | .rules | length' - <<<"$out")"
k="$(yq ea -o=json -I=0 'select(.kind == "PrometheusRule") | .spec.groups[] | select(.name == "maku-gateway") | .rules[] | .expr' - <<<"$out" | grep -cF "job=\\\"$job\\\"")"
[[ $n == 13 && $k == 10 ]] || { echo "FAIL: $k of the gateway group's $n rules read the PodMonitor's job $job directly" >&2; fail=1; }
ykind PrometheusRule '.spec.groups[].rules[] | select(.record == "maku:run_charge_usd") | (.expr | contains("job=\"model-gateway\""))' 'the shared run charge record reads the PodMonitor job'
notes="$(helm install af . -n maku --dry-run=client "${gwd[@]}" "${mon[@]}" --set maku-gateway.networkPolicy.mode=none --set agentgateway.enabled=true 2>/dev/null | sed -n '/^NOTES:/,$p')"
grep -qF 'agentgateway.monitoring.enabled' <<<"$notes" || { echo "FAIL: NOTES does not tell agentgateway.monitoring.enabled with monitoring on" >&2; fail=1; }

# v4 step 6 Task 5 (D21, EX13): the product alerts, one PrometheusRule `maku`, a group per component
rule=(--set monitoring.prometheusRule.enabled=true --set-json 'monitoring.prometheusRule.labels={"release":"prom"}')
# groups GROUPS: the rendered rule's group names, in order
groups() { yq ea 'select(.kind == "PrometheusRule") | [.spec.groups[].name] | join(" ")' - <<<"$out"; }
# alerts: the rendered alert names, sorted
alerts() { yq ea '[select(.kind == "PrometheusRule") | .spec.groups[].rules[] | (.alert // .record)] | sort | join(" ")' - <<<"$out"; }
out="$(helm template af . -n maku "${args[@]}" "${rule[@]}")" || { echo "FAIL: monitoring.prometheusRule.enabled does not render" >&2; fail=1; out=''; }
[[ "$(groups)" == "maku-recording maku-rooms maku-factory maku-run-path" ]] || { echo "FAIL: the demo's groups are '$(groups)', want the recording group first" >&2; fail=1; }
ykind PrometheusRule '(.metadata.name == "maku" and .metadata.namespace == "maku" and .metadata.labels.release == "prom")' 'one PrometheusRule maku, with monitoring.prometheusRule.labels'
ynone 'select(.kind == "PrometheusRule") | .spec.groups[].rules[] | select(.alert != null) | select((.annotations.runbook_url // "") == "" or (.annotations.dashboard // "") == "") | .alert' 'every alert carries runbook_url and dashboard'
ynone 'select(.kind == "PrometheusRule") | .spec.groups[].rules[] | select(.expr | test("agent-system|xplane-|\\$\\{")) | .alert' 'an expression names agent-system, xplane- or ${'
ynone 'select(.kind == "PrometheusRule") | .spec.groups[].rules[] | select(to_yaml | test("__[A-Z_]+__|agent-system|xplane-|\\$\\{")) | .alert' 'a rule keeps a placeholder, agent-system, xplane- or ${'
ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "RoomStalled") | .annotations.summary == "Room {{ $labels.room }} has a running run and no event for 30 minutes"' '{{ $labels.room }} survives the render'
ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "RoomBrokerDown") | .expr == "absent(up{job=\"room-broker\", namespace=\"maku\"} == 1)"' 'RoomBrokerDown reads the release namespace'
ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "RoomBrokerDown") | (.annotations.runbook_url | test("^https://maku.build/docs/operate/failures/#room-alerts$"))' 'runbook_url defaults to the release docs'
all="$(alerts)"
for a in RoomAuthnHumanIssuerNeverFetched EgressProxyDown MakuEgressInstallClosedRefusal AgentSandboxPodPending RoomKnowledgeFailing AgentFactoryBindingRefused AgentFactoryPolicyPausedLong; do
  grep -qw "$a" <<<"$all" && { echo "FAIL: the demo renders $a (no issuer, mode none, no kube-state-metrics, no knowledge endpoint)" >&2; fail=1; }
done
out="$(helm template af . -n maku "${args[@]}" "${rule[@]}" --set-json 'monitoring.prometheusRule.disabled=["AgentFactoryClassPausedLong"]')"
want="$(sed 's/ AgentFactoryClassPausedLong / /' <<<" $all ")"
[[ " $(alerts) " == "$want" ]] || { echo "FAIL: disabled [AgentFactoryClassPausedLong] does not remove exactly that rule" >&2; fail=1; }
bad 'monitoring.prometheusRule.disabled names NoSuchAlert, which no group holds' "${args[@]}" "${rule[@]}" --set-json 'monitoring.prometheusRule.disabled=["NoSuchAlert"]'
# the issuer, mode kubernetes and kube-state-metrics each bring their rule; docsURL replaces the docs
out="$(helm template af . -n maku "${args[@]}" "${rule[@]}" --set maku.broker.human.mode=oidc --set maku.broker.human.issuer=https://idp.example.test \
  --set maku.networkPolicies.mode=kubernetes --set monitoring.prometheusRule.kubeStateMetrics=true --set monitoring.prometheusRule.docsURL=https://docs.example.test/maku/)" ||
  { echo "FAIL: the rule with an issuer, mode kubernetes and kube-state-metrics does not render" >&2; fail=1; out=''; }
ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "RoomAuthnHumanIssuerNeverFetched") | (.expr | test("issuer=\"https://idp.example.test\""))' 'the human issuer reaches its rule'
ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "EgressProxyDown") | .expr == "absent(up{job=\"egress-proxy\", namespace=\"maku\"} == 1)"' 'mode kubernetes: EgressProxyDown'
ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "MakuEgressInstallClosedRefusal") | (.expr | test("reason=\"install_closed\""))' 'mode kubernetes: MakuEgressInstallClosedRefusal'
ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "AgentSandboxPodPending") | (.expr | test("namespace=\"agents\""))' 'kubeStateMetrics: AgentSandboxPodPending on the runs namespace'
ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "AgentFactoryBindingRefused") | (.expr | test("type=\"BindingsValid\"}\\) == 0$"))' 'kubeStateMetrics: AgentFactoryBindingRefused on the condition gauge'
ykind PrometheusRule '.spec.groups[].rules[] | select(.alert == "RoomBrokerDown") | .annotations.runbook_url == "https://docs.example.test/maku/operate/failures/#room-alerts"' 'docsURL replaces the docs base'
# a knowledge endpoint brings RoomKnowledgeFailing (EX11)
out="$(helm template af . -n maku "${args[@]}" "${rule[@]}" --set maku.broker.roomTools.knowledge.url=http://runlore.runlore.svc.cluster.local:8080/mcp)"
ykind PrometheusRule '.spec.groups[] | select(.name == "maku-rooms") | .rules[] | select(.alert == "RoomKnowledgeFailing") | (.expr | test("maku_rooms_knowledge_calls_total"))' 'roomTools.knowledge.url: RoomKnowledgeFailing'
out="$(helm template af . -n maku "${args[@]}" "${rule[@]}" --set maku.broker.human.issuer=https://idp.example.test)"
ynone 'select(.kind == "PrometheusRule") | .spec.groups[].rules[] | select(.alert == "RoomAuthnHumanIssuerNeverFetched") | .alert' 'human.mode local renders RoomAuthnHumanIssuerNeverFetched, though an issuer is set'
# slack.enabled / global.slack.enabled adds maku-slack; maku-gateway adds no group until PR B2; maku-factory off drops its group
out="$(helm template af . -n maku "${idv[@]}" "${rule[@]}" -f values-slack.example.yaml --set slack.issuerURL=https://e2e-stub.e2e.svc.cluster.local --set expose.mode=none --set slack.networkPolicy.mode=none)"
[[ "$(groups)" == "maku-recording maku-rooms maku-factory maku-run-path maku-slack" ]] || { echo "FAIL: slack.enabled: groups '$(groups)'" >&2; fail=1; }
ykind PrometheusRule '.spec.groups[] | select(.name == "maku-rooms") | .rules[] | select(.alert == "RoomChatProofRefusalsHigh") | (.expr | test("maku_rooms_chat_proof_total"))' 'maku-rooms carries RoomChatProofRefusalsHigh'
ykind PrometheusRule '.spec.groups[] | select(.name == "maku-slack") | .rules[] | select(.alert == "SlackSocketDown") | (.expr == "max(maku_slack_socket_state) == 0")' 'maku-slack carries SlackSocketDown'
# PR B2 (Task 22): maku-gateway.enabled adds maku-gateway, on the gateway's job and the runs' subject.
# The gateway demo has a meter and prices nothing: no lookup to judge, no ledger to cross-check.
out="$(helm template af . -n maku "${gwd[@]}" "${rule[@]}")"
got="$(yq ea '[select(.kind == "PrometheusRule") | .spec.groups[] | select(.name == "maku-gateway") | .rules[] | (.alert // .record)] | join(" ")' - <<<"$out")"
[[ $got == "AgentRouterMetricContractBroken AgentGateway5xxRatioHigh AgentGatewayModelErrorRatioHigh AgentGatewayUnauthorizedBurst AgentRunTokenSpendHigh AgentFleetTokenSpendHigh agent_run:cache_read_share:ratio15m AgentCacheReadZero AgentCacheReadShareLow AgentGatewayMCPErrorRatioHigh" ]] || { echo "FAIL: an unpriced gateway: the maku-gateway group holds '$got'" >&2; fail=1; }
# the metering values price the catalog and give the factory a meter: the whole group
gwm=("${gwd[@]}" -f tests/metering-values.yaml --set maku-gateway.aliases.public.agent-default.model=echo-default --set maku-gateway.aliases.public.tier-light.model=echo-light)
out="$(helm template af . -n maku "${gwm[@]}" "${rule[@]}")" || { echo "FAIL: the metering values with the rule do not render" >&2; fail=1; out=''; }
[[ "$(groups)" == "maku-recording maku-rooms maku-factory maku-run-path maku-gateway" ]] || { echo "FAIL: maku-gateway.enabled: groups '$(groups)', want the maku-gateway group last" >&2; fail=1; }
got="$(yq ea '[select(.kind == "PrometheusRule") | .spec.groups[] | select(.name == "maku-gateway") | .rules[] | (.alert // .record)] | join(" ")' - <<<"$out")"
[[ $got == "AgentRouterMetricContractBroken AgentGateway5xxRatioHigh AgentGatewayModelErrorRatioHigh AgentGatewayUnauthorizedBurst AgentGatewayCostUnpriced agent_cost:gateway_run_usd AgentCostCrossCheckMismatch AgentRunTokenSpendHigh AgentFleetTokenSpendHigh agent_run:cache_read_share:ratio15m AgentCacheReadZero AgentCacheReadShareLow AgentGatewayMCPErrorRatioHigh" ]] || { echo "FAIL: the maku-gateway group holds '$got'" >&2; fail=1; }
ykind PrometheusRule '.spec.groups[].rules[] | select(.record == "agent_cost:gateway_run_usd") | .expr == "sum by (run) (max_over_time(maku:run_charge_usd[6h]))"' 'the cross-check record reads the shared run charge record'
ynone 'select(.kind == "PrometheusRule") | .spec.groups[].rules[] | select(to_yaml | test("__[A-Z_]+__|agent-system|agent-gateway\"|xplane-|\\$\\{|cached_input|cache_creation_input|gen_ai_client_token_usage_sum\\{(.*)namespace=\"agent")) | (.alert // .record)' 'a gateway rule keeps a placeholder or a cloud-native-ref name'
ynone 'select(.kind == "PrometheusRule") | .spec.groups[].rules[] | select(.expr | test("(^|[^_])gen_ai_(client|server)_")) | (.alert // .record)' 'a gateway rule reads a relabelled gen_ai_* name, not agentgateway_*'
ynone 'select(.kind == "PrometheusRule") | .spec.groups[] | select(.name == "maku-gateway") | .rules[] | select(.expr | test("increase\\(agentgateway_gen_ai_client_cost_usd_total")) | (.alert // .record)' 'the cross-check reads a per-run cost counter with increase(), which drops its first sample'
# a priced catalog without a meter URL: the lookups are judged, the ledger is not cross-checked
out="$(helm template af . -n maku "${gwm[@]}" "${rule[@]}" --set maku-factory.config.meter.url=)" || { echo "FAIL: the metering values without a meter URL do not render" >&2; fail=1; out=''; }
got="$(yq ea '[select(.kind == "PrometheusRule") | .spec.groups[] | select(.name == "maku-gateway") | .rules[] | (.alert // .record)] | join(" ")' - <<<"$out")"
[[ $got == "AgentRouterMetricContractBroken AgentGateway5xxRatioHigh AgentGatewayModelErrorRatioHigh AgentGatewayUnauthorizedBurst AgentGatewayCostUnpriced AgentRunTokenSpendHigh AgentFleetTokenSpendHigh agent_run:cache_read_share:ratio15m AgentCacheReadZero AgentCacheReadShareLow AgentGatewayMCPErrorRatioHigh" ]] || { echo "FAIL: no meter URL: the maku-gateway group holds '$got'" >&2; fail=1; }
# a namePrefix with a dot is escaped where it is a regex
out="$(helm template af . -n maku "${gwm[@]}" "${rule[@]}" --set maku.runs.namePrefix=r.n- --set maku-gateway.runs.namePrefix=r.n-)" || { echo "FAIL: a dotted namePrefix does not render" >&2; fail=1; out=''; }
rec="$(yq ea 'select(.kind == "PrometheusRule") | .spec.groups[].rules[] | select(.record == "maku:run_charge_usd") | .expr' - <<<"$out")"
grep -qF 'ar_agent=~"system:serviceaccount:agents:r\\.n-.+"' <<<"$rec" && grep -qF '"system:serviceaccount:agents:r\\.n-(.+)"' <<<"$rec" ||
  { echo "FAIL: the run subject is not regex-escaped (PromQL doubles the backslash): $rec" >&2; fail=1; }
# without maku-factory, no ledger: the cross-check's record and alert are left out
out="$(helm template af . -n maku "${gwd[@]}" "${rule[@]}" --set maku-factory.enabled=false --set maku-factory.runTokens.perRun=false \
  --set maku-factory.config.runs.gatewayIdentity=false)" || { echo "FAIL: the gateway without the factory does not render" >&2; fail=1; out=''; }
[[ "$(groups)" == "maku-recording maku-rooms maku-run-path maku-gateway" ]] || { echo "FAIL: no factory: groups '$(groups)'" >&2; fail=1; }
grep -qE 'AgentCostCrossCheckMismatch|agent_cost:gateway_run_usd' <<<"$(alerts)" && { echo "FAIL: the cross-check renders without maku-factory" >&2; fail=1; }
out="$(helm template af . -n maku "${args[@]}" "${rule[@]}" --set maku.runController.enabled=false --set maku-factory.enabled=false \
  --set maku-factory.runTokens.perRun=false)" || { echo "FAIL: the broker alone does not render its rule" >&2; fail=1; out=''; }
[[ "$(groups)" == "maku-recording maku-rooms" ]] || { echo "FAIL: the broker alone: groups '$(groups)', want recording and maku-rooms" >&2; fail=1; }

# The rate-limit group and the logs rule render only with what they read.
out="$(helm template af . -n maku "${gwd[@]}" "${rule[@]}")"
ynone 'select(.kind == "PrometheusRule") | .spec.groups[] | select(.name == "maku-budgets") | .name' 'no rateLimit.domain: no maku-budgets group'
ynone 'select(.kind == "VMRule") | .metadata.name' 'no logs type: no VMRule'
out="$(helm template af . -n maku "${gwd[@]}" "${rule[@]}" --set monitoring.rateLimit.domain=agent-router --set monitoring.rateLimit.podPrefix=agent-ratelimit --set monitoring.dashboards.logs.type=victorialogs)"
got="$(yq ea -r 'select(.kind == "PrometheusRule") | [.spec.groups[] | select(.name == "maku-budgets") | .rules[] | (.alert // .record)] | join(",")' - <<<"$out")"
[[ $got == "AgentRateLimitDown,agent_router:budget_shadow_overrun_tokens:increase10m,agent_router:budget_refused_tokens:increase10m,AgentBudgetShadowOverrun,AgentBudgetRefused" ]] || { echo "FAIL: rateLimit.domain: the maku-budgets group holds '$got'" >&2; fail=1; }
ykind VMRule '(.metadata.name == "maku-logs" and .spec.groups[0].type == "vlogs" and .spec.groups[0].rules[0].alert == "AgentCacheMarkerMissing" and .spec.groups[0].rules[0].annotations.dashboard == "/d/agent-gateway?viewPanel=12" and (.spec.groups[0].rules[0].expr | test("kubernetes.pod_namespace:\"agents\"")))' 'logs type victorialogs: the LogsQL rule, on the runs namespace'
bad 'monitoring.rateLimit.domain needs monitoring.rateLimit.podPrefix' "${gwd[@]}" "${rule[@]}" --set monitoring.rateLimit.domain=agent-router

# v4 step 6 (D21, EX14): the product dashboards, one ConfigMap each, rendered only when asked.
# The files name the runs and the gateway only through placeholders.
lit="$(grep -noE 'system:serviceaccount:[a-z0-9]|namespace=\\"(agents|agent-gateway|agent-system|maku)\\"' files/dashboards/*.json || true)"
[[ -z $lit ]] || { echo "FAIL: a dashboard names a runs, gateway or release namespace literally (use __RUN_SUBJECT__, __RUNS_NAMESPACE__, __NAMESPACE__): $lit" >&2; fail=1; }
out="$(helm template af . -n maku "${args[@]}")"
ynone 'select(.kind == "ConfigMap" and (.metadata.name | test("^maku-dashboard-"))) | .metadata.name' 'dashboards off renders a dashboard ConfigMap'
dash=(--set monitoring.dashboards.enabled=true --set-json 'monitoring.dashboards.annotations={"grafana_folder":"Agents"}')
uids='agent-factory,agent-identity,agent-room,agent-run,agents-overview,upkeep-routines'
dashboards() { yq ea -r '[select(.kind == "ConfigMap" and (.metadata.name | test("^maku-dashboard-"))) | .metadata.name | sub("^maku-dashboard-"; "")] | sort | join(",")' - <<<"$out"; }
dashcheck() { # dashcheck WANT_UIDS: every dashboard ConfigMap holds <uid>.json, parses, keeps its uid, and is clean
  [[ "$(dashboards)" == "$1" ]] || { echo "FAIL: dashboards '$(dashboards)', want '$1'" >&2; fail=1; }
  ykind ConfigMap 'select(.metadata.name | test("^maku-dashboard-")) | (.metadata.labels.grafana_dashboard == "1" and .metadata.annotations.grafana_folder == "Agents" and .metadata.namespace == "maku")' 'each dashboard ConfigMap has the sidecar label and the annotations'
  local u body
  for u in ${1//,/ }; do
    body="$(yq ea -r "select(.kind == \"ConfigMap\" and .metadata.name == \"maku-dashboard-$u\") | .data.\"$u.json\"" - <<<"$out")"
    [[ "$(jq -r .uid <<<"$body" 2>/dev/null)" == "$u" ]] || { echo "FAIL: maku-dashboard-$u does not hold $u.json with uid $u" >&2; fail=1; continue; }
    ! grep -qE '\$\$\{|agent-system|xplane-|VictoriaLogs|VictoriaTraces|victoriametrics-logs|jaeger|cached_input|cache_creation_input|Envoy|__[A-Z_]+__|\$\{private_domain_name\}' <<<"$body" ||
      { echo "FAIL: maku-dashboard-$u keeps a Flux escape, a cloud-native-ref name, a logs or traces panel or a placeholder: $(grep -oE '\$\$\{|agent-system|xplane-|VictoriaLogs|VictoriaTraces|victoriametrics-logs|jaeger|cached_input|cache_creation_input|Envoy|__[A-Z_]+__' <<<"$body" | sort -u | tr '\n' ' ')" >&2; fail=1; }
    (( $(wc -c <<<"$body") < 900 * 1024 )) || { echo "FAIL: maku-dashboard-$u is 900 KiB or more" >&2; fail=1; }
  done
}
out="$(helm template af . -n maku "${args[@]}" "${dash[@]}" --set monitoring.prometheusRule.enabled=true)" || { echo "FAIL: monitoring.dashboards.enabled does not render" >&2; fail=1; out=''; }
dashcheck "$uids"
ykind ConfigMap 'select(.metadata.name | test("^maku-dashboard-")) | .metadata.labels.grafana_dashboard == "1"' 'monitoring.dashboards.labels empty: the sidecar label grafana_dashboard: "1"'
grep -qF 'job=\"agent-factory\"' <<<"$out" || { echo "FAIL: the overview reads the factory's job" >&2; fail=1; }
grep -qF 'ar_agent=\"system:serviceaccount:agents:run-${run}\"' <<<"$out" || { echo "FAIL: the run dashboard reads the run's subject (runs.namespace, runs.namePrefix)" >&2; fail=1; }
# the runs' subject is the gateway's: maku-gateway.runs first, as the rules read it
out="$(helm template af . -n maku "${args[@]}" "${dash[@]}" --set monitoring.prometheusRule.enabled=true --set maku-gateway.runs.namespace=xr-runs --set maku-gateway.runs.namePrefix=agt-)"
dsub="$(yq ea -r '[select(.kind == "ConfigMap" and (.metadata.name | test("^maku-dashboard-"))) | .data[]] | join("")' - <<<"$out")"
grep -qF 'system:serviceaccount:xr-runs:agt-' <<<"$dsub" && ! grep -qF 'system:serviceaccount:agents:run-' <<<"$dsub" ||
  { echo "FAIL: the dashboards' run subject does not follow maku-gateway.runs" >&2; fail=1; }
out="$(helm template af . -n maku "${gwd[@]}" "${dash[@]}" --set monitoring.prometheusRule.enabled=true)" || { echo "FAIL: dashboards with maku-gateway do not render" >&2; fail=1; out=''; }
dashcheck "agent-factory,agent-gateway,agent-identity,agent-room,agent-run,agents-overview,upkeep-routines"
grep -qF 'job=\"model-gateway\", namespace=\"maku\"' <<<"$out" || { echo "FAIL: the gateway panels read maku-gateway's job and the release namespace by default" >&2; fail=1; }
out="$(helm template af . -n maku "${gwd[@]}" "${dash[@]}" --set monitoring.prometheusRule.enabled=true --set monitoring.gateway.namespace=gateway-ns --set monitoring.gateway.name=other-gw)"
grep -qF 'job=\"other-gw\", namespace=\"gateway-ns\"' <<<"$out" && ! grep -qF 'job=\"model-gateway\"' <<<"$out" ||
  { echo "FAIL: the gateway panels do not follow monitoring.gateway" >&2; fail=1; }
out="$(helm template af . -n maku "${args[@]}" "${dash[@]}" --set monitoring.prometheusRule.enabled=true --set-json 'monitoring.alsoCover=["gateway","rooms"]' --set monitoring.gateway.namespace=gateway-ns)"
dashcheck "agent-factory,agent-gateway,agent-identity,agent-room,agent-run,agents-overview,upkeep-routines"
[[ " $(groups) " == *" maku-gateway "* && " $(groups) " == *" maku-rooms "* ]] || { echo "FAIL: monitoring.alsoCover renders the gateway and rooms groups" >&2; fail=1; }
bad 'monitoring.dashboards.enabled needs monitoring.prometheusRule.enabled' "${args[@]}" "${dash[@]}"
bad "at '/monitoring/alsoCover/0'" "${args[@]}" --set-json 'monitoring.alsoCover=["grafana"]'
bad "at '/monitoring/dashboards/logs/type'" "${args[@]}" --set monitoring.dashboards.logs.type=loki
# cache-costs review CP1/CP3: the panels the new series answer. The PromQL reads the served
# maku_factory_* names; the dashboard JSON keeps the portable chart free of trace panels (the host
# dashboard owns the agent-run.boot and agent-run.clone span durations).
has_panel() { # has_panel DASHBOARD TITLE [EXPR]: a panel or row carries the title; EXPR, given, is one of its or its children's targets exactly
  local dash="$1" title="$2" expr="${3:-}"
  jq -e --arg t "$title" '[.. | objects | select(.title? == $t)] | length >= 1' "files/dashboards/$dash.json" >/dev/null ||
    { echo "FAIL: no panel \"$title\" in $dash" >&2; fail=1; return; }
  if [[ -n $expr ]]; then
    jq -e --arg t "$title" --arg e "$expr" '[.. | objects | select(.title? == $t) | .. | objects | select(has("targets")) | .targets[].expr] | any(. == $e)' \
      "files/dashboards/$dash.json" >/dev/null || { echo "FAIL: no panel \"$title\" in $dash targets exactly: $expr" >&2; fail=1; }
  fi
}
has_panel agent-factory "Cost per merged pull request, by workflow" \
  'sum by (profile) (increase(maku_factory_task_usd_total[$__range])) / sum by (profile) (increase(maku_factory_task_outcomes_total{outcome=~"accepted|merged_human"}[$__range]))'
has_panel agent-factory "Cost per merged pull request, by role" \
  'sum by (role) (increase(maku_factory_run_cost_usd_sum[$__range])) / scalar(sum(increase(maku_factory_task_outcomes_total{outcome=~"accepted|merged_human"}[$__range])))'
has_panel agent-factory "Wait between runs over 5 minutes" \
  '1 - sum by (role) (increase(maku_factory_run_wait_seconds_bucket{le="300"}[$__range])) / sum by (role) (increase(maku_factory_run_wait_seconds_count[$__range]))'
has_panel agent-run "Start: pod, boot, clone" ''
has_panel upkeep-routines "Merge rate by routine" ''
has_panel upkeep-routines "$/merged PR by routine" ''
has_panel upkeep-routines "Outcomes & NoOp share" ''
has_panel upkeep-routines "Skips by reason" ''
has_panel upkeep-routines "Upkeep daily USD vs cap" ''
has_panel upkeep-routines "Paused routines" 'max by (repository, routine) (maku_factory_routine_paused) == 1'
out="$(helm template af . -n maku "${args[@]}" --set monitoring.dashboards.enabled=true --set monitoring.prometheusRule.enabled=true --set-json 'monitoring.dashboards.labels={"team":"agents"}')"
ykind ConfigMap 'select(.metadata.name | test("^maku-dashboard-")) | (.metadata.labels.team == "agents" and (.metadata.labels | has("grafana_dashboard") | not))' 'monitoring.dashboards.labels replace the sidecar label (grafana_dashboard: "1"), never merge with it'
out="$(helm template af . -n maku "${args[@]}" "${dash[@]}" --set monitoring.prometheusRule.enabled=true --set maku.broker.publicURL=http://localhost:18080)" || { echo "FAIL: dashboards with a broker publicURL do not render" >&2; fail=1; out=''; }
grep -qF 'http://localhost:18080/r/${room}' <<<"$out" || { echo "FAIL: the room links follow maku.broker.publicURL" >&2; fail=1; }

# v4 step 6 Task 10 (D19, EX2, EX6): expose.mode, httproute, ingress or none (the default: the demo
# golden above holds it byte for byte). Each fail-closed rule names its keys.
ynone 'select(.kind == "HTTPRoute" or .kind == "Ingress") | .kind' 'expose.mode none renders a route'
exnp='[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"gateway"}}}]'
exw=("${idv[@]}" --set maku.networkPolicies.mode=kubernetes --set-json "expose.networkPolicy.from=$exnp"
     --set webProxy.enabled=true --set webProxy.existingSecret=rooms-proxy --set maku.broker.webProxy=true
     --set expose.mode=httproute --set-json 'expose.web.hostnames=["rooms.example.test"]'
     --set-json 'expose.httproute.parentRefs=[{"name":"gw","namespace":"infra","sectionName":"https"}]')
helm template af . -n maku "${exw[@]}" >/dev/null || { echo 'FAIL: a complete expose.mode httproute does not render' >&2; fail=1; }
bad 'expose.web.hostnames is empty: name the hosts the web is served at' "${exw[@]}" --set-json 'expose.web.hostnames=[]'
bad 'expose.web.parentRefs and expose.httproute.parentRefs are empty: name the Gateway (and its listener) the web route attaches to' "${exw[@]}" --set-json 'expose.httproute.parentRefs=[]'
helm template af . -n maku "${exw[@]}" --set-json 'expose.httproute.parentRefs=[]' --set-json 'expose.web.parentRefs=[{"name":"gw"}]' >/dev/null ||
  { echo 'FAIL: expose.web.parentRefs alone does not satisfy the parentRefs rule' >&2; fail=1; }
bad 'expose.web.className and expose.ingress.className are empty: name the IngressClass the web Ingress uses' "${exw[@]}" --set expose.mode=ingress
helm template af . -n maku "${exw[@]}" --set expose.mode=ingress --set expose.web.className=traefik >/dev/null ||
  { echo 'FAIL: expose.mode ingress with expose.web.className does not render' >&2; fail=1; }
bad 'expose.web: the broker serves humans on a port-forward in local mode (maku.broker.human.mode local)' "${exw[@]}" --set maku.broker.human.mode=local --set maku.broker.publicURL=http://localhost:8080 --set maku.broker.oidc.existingSecret=
bad "expose.web needs webProxy.enabled: in oidc mode the broker reads oauth2-proxy's identity headers, which only the web front door may set" "${exw[@]}" --set webProxy.enabled=false
bad 'expose.networkPolicy.from is empty: name the pods of your gateway or ingress controller' "${exw[@]}" --set-json 'expose.networkPolicy.from=[]'
bad "expose.web needs maku.networkPolicies.mode cilium or kubernetes: in mode none nothing keeps a client from the broker's :8080 around the web front door" "${exw[@]}" --set maku.networkPolicies.mode=none
bad 'expose.networkPolicy.cilium.fromEntities is empty: name the Cilium identity of your gateway or ingress controller' "${exw[@]}" --set maku.networkPolicies.mode=cilium --set-json 'expose.networkPolicy.cilium.fromEntities=[]'
bad 'expose.web needs maku.enabled: the web surface is the broker' "${exw[@]}" --set maku.enabled=false
helm template af . -n maku "${exw[@]}" --set expose.web.enabled=false >/dev/null || { echo 'FAIL: expose.web.enabled false does not render' >&2; fail=1; }
# values-slack.example.yaml is the Socket Mode install (expose.slack omitted automatically); slev
# turns it into the Tier-2 Hardened Events API install the exposure checks below are about.
slev=(--set global.slack.transport=events --set global.slack.signingSecret.existingSecret=factory-slack-signing
      --set expose.slack.enabled=true --set-json 'expose.slack.hostnames=["factory-slack.example.com"]')
bad 'expose.slack.hostnames is empty: name the host Slack posts its events to' "${exw[@]}" -f values-slack.example.yaml "${slev[@]}" --set slack.issuerURL=https://e2e-stub.e2e.svc.cluster.local --set slack.networkPolicy.mode=kubernetes --set-json "slack.networkPolicy.from=$exnp" --set-json 'expose.slack.hostnames=[]'
helm template af . -n maku "${exw[@]}" -f values-slack.example.yaml --set slack.issuerURL=https://e2e-stub.e2e.svc.cluster.local --set slack.networkPolicy.mode=kubernetes --set-json "slack.networkPolicy.from=$exnp" --set expose.slack.enabled=false >/dev/null ||
  { echo 'FAIL: slack.enabled with expose.slack.enabled false does not render' >&2; fail=1; }

# v4 step 6 Task 11 (D19, EX2, EX5): the routes. The goldens hold each mode's routes, byte for byte:
# UPDATE_GOLDEN=1 regenerates them.
routes() { yq ea 'select(.kind == "HTTPRoute" or .kind == "Ingress")' - <<<"$out"; }
golden() { # golden NAME: the render's routes equal tests/golden/NAME.yaml
  [[ ${UPDATE_GOLDEN:-} == 1 ]] && routes >"tests/golden/$1.yaml"
  routes | diff -u "tests/golden/$1.yaml" - >&2 || { echo "FAIL: the routes differ from tests/golden/$1.yaml" >&2; fail=1; }
}
exs=("${exw[@]}" -f values-slack.example.yaml "${slev[@]}" --set slack.issuerURL=https://e2e-stub.e2e.svc.cluster.local --set slack.networkPolicy.mode=kubernetes --set-json "slack.networkPolicy.from=$exnp" --set-json 'expose.slack.hostnames=["factory-slack.example.test"]'
     --set-json 'expose.slack.parentRefs=[{"name":"public","namespace":"infra","sectionName":"factory-slack"}]')
out="$(helm template af . -n maku "${exs[@]}")" || { echo 'FAIL: expose httproute with both surfaces does not render' >&2; fail=1; out=''; }
golden expose-httproute
jkind HTTPRoute 'select(.metadata.name == "rooms-web") | (.spec.hostnames == ["rooms.example.test"] and (.spec.rules | length) == 1 and .spec.rules[0].matches == [{"path": {"type": "PathPrefix", "value": "/"}}] and .spec.rules[0].backendRefs == [{"name": "rooms-web-proxy", "port": 80}] and (.spec.rules[0] | has("timeouts") | not))' 'the web route: PathPrefix /, rooms-web-proxy:80, no timeouts unless set'
for h in X-Forwarded-Access-Token X-Forwarded-User X-Forwarded-Email X-Forwarded-Groups X-Forwarded-Preferred-Username \
  X-Auth-Request-User X-Auth-Request-Email X-Auth-Request-Preferred-Username X-Auth-Request-Groups X-Auth-Request-Access-Token \
  X-Forwarded-Uri X-Forwarded-Host X-Forwarded-Proto; do
  jkind HTTPRoute "select(.metadata.name == \"rooms-web\") | [.spec.rules[0].filters[] | select(.type == \"RequestHeaderModifier\") | .requestHeaderModifier.remove[] | select(. == \"$h\")] | length == 1" "the web route removes $h"
done
jkind HTTPRoute 'select(.metadata.name == "rooms-web") | ([.spec.rules[0].filters[].requestHeaderModifier.remove[] | select(test("[*]"))] | length == 0) and (.spec.rules[0].filters[0].requestHeaderModifier.remove | length) == 13' 'the web route removes exactly thirteen names, none a wildcard'
jkind HTTPRoute 'select(.metadata.name == "rooms-web") | .spec.parentRefs == [{"name": "gw", "namespace": "infra", "sectionName": "https"}]' 'the web route attaches to expose.httproute.parentRefs'
jkind HTTPRoute 'select(.metadata.name == "factory-slack-events") | (.spec.parentRefs == [{"name": "public", "namespace": "infra", "sectionName": "factory-slack"}] and .spec.hostnames == ["factory-slack.example.test"] and .spec.rules == [{"matches": [{"path": {"type": "Exact", "value": "/slack/events"}, "method": "POST"}], "backendRefs": [{"name": "factory-slack-app", "port": 8080}]}])' 'the Slack route: its own parentRefs, Exact POST /slack/events, factory-slack-app:8080, nothing else'
out="$(helm template af . -n maku "${exw[@]}" --set-json 'expose.httproute.timeouts={"request":"0s"}')"
jkind HTTPRoute 'select(.metadata.name == "rooms-web") | .spec.rules[0].timeouts == {"request": "0s"}' 'expose.httproute.timeouts reaches the web route'
dx=("${exw[@]}" --set maku.broker.human.mcp.enabled=true --set maku.broker.human.mcp.direct.enabled=true)
out="$(helm template af . -n maku "${dx[@]}")"
jkind HTTPRoute 'select(.metadata.name == "rooms-web") | ((.spec.rules | length) == 2 and .spec.rules[0].backendRefs == [{"name":"room-broker","port":8080}] and (.spec.rules[0].matches | length) == 3 and .spec.rules[0].timeouts == {"request":"60s"} and .spec.rules[1].backendRefs == [{"name":"rooms-web-proxy","port":80}])' 'direct: /mcp and its metadata bypass the web proxy'
jkind HTTPRoute 'select(.metadata.name == "rooms-web") | (.spec.rules[0].filters[0].requestHeaderModifier.remove | length) == 13' 'direct: the gateway strips identity headers too'
out="$(helm template af . -n maku "${dx[@]}" --set expose.mode=ingress --set expose.web.className=nginx)"
jkind Ingress 'select(.metadata.name == "rooms-web") | ((.spec.rules[0].http.paths | length) == 4 and .spec.rules[0].http.paths[0].backend.service.name == "room-broker" and .spec.rules[0].http.paths[3].backend.service.name == "rooms-web-proxy")' 'direct: the Ingress has the same three bypass paths'
ynone 'select(.kind == "HTTPRoute" and .metadata.name == "factory-slack-events") | .kind' 'the Slack surface renders without slack.enabled'
exi=("${exs[@]}" --set expose.mode=ingress --set expose.ingress.className=nginx --set expose.slack.className=public
     --set-json 'expose.ingress.annotations={"cert-manager.io/cluster-issuer":"letsencrypt","a":"common"}'
     --set-json 'expose.web.annotations={"a":"web"}'
     --set-json 'expose.web.tls=[{"secretName":"rooms-tls","hosts":["rooms.example.test"]}]')
out="$(helm template af . -n maku "${exi[@]}")" || { echo 'FAIL: expose ingress does not render' >&2; fail=1; out=''; }
golden expose-ingress
jkind Ingress 'select(.metadata.name == "rooms-web") | (.spec.ingressClassName == "nginx" and .spec.rules == [{"host": "rooms.example.test", "http": {"paths": [{"path": "/", "pathType": "Prefix", "backend": {"service": {"name": "rooms-web-proxy", "port": {"number": 80}}}}]}}] and .spec.tls == [{"secretName": "rooms-tls", "hosts": ["rooms.example.test"]}] and .metadata.annotations == {"a": "web", "cert-manager.io/cluster-issuer": "letsencrypt"})' 'the web Ingress: Prefix /, its class, the annotations merged (the surface wins), its tls passed through'
jkind Ingress 'select(.metadata.name == "factory-slack-events") | (.spec.ingressClassName == "public" and .spec.rules[0].http.paths == [{"path": "/slack/events", "pathType": "Exact", "backend": {"service": {"name": "factory-slack-app", "port": {"number": 8080}}}}] and (.spec | has("tls") | not))' 'the Slack Ingress: Exact /slack/events, its own class'
for k in Certificate Issuer ClusterIssuer; do
  ynone "select(.kind == \"$k\") | .kind" "an exposed render has a $k: TLS is the user's (EX5)"
done

# v4 step 6 Task 15 (D20, EX7, EX8): the Slack App as the opt-in subchart `slack`, wired by agreement.
# Off (the default), nothing of it renders: the demo golden above holds that byte for byte.
out="$(helm template af . -n maku "${args[@]}")"
ynone 'select(.metadata.name == "factory-slack-app") | .kind' 'slack off renders the App'
slk=("${idv[@]}" -f values-slack.example.yaml --set slack.issuerURL=https://e2e-stub.e2e.svc.cluster.local --set expose.mode=none --set slack.networkPolicy.mode=none)
out="$(helm template af . -n maku "${slk[@]}")" || { echo 'FAIL: values-slack.example.yaml does not render' >&2; fail=1; out=''; }
jkind Deployment 'select(.metadata.name == "factory-slack-app") | .spec.replicas == 1' 'slack.enabled renders the App'
ynone 'select(.metadata.name == "factory-slack-threads" or .kind == "Role" and .metadata.name == "factory-slack-app") | .kind' 'slack.enabled renders no thread map and no Role: the App has no Kubernetes API access'
jkind Deployment 'select(.metadata.name == "room-broker") | [.spec.template.spec.volumes[] | select(.name == "webhook-slack-app") | .secret.secretName] == ["room-broker-webhook-slack-app"]' "the broker mounts the App's webhook key"
bad "slack.enabled needs the App's subscriber in maku.broker.webhooks: name slack-app, network cluster, url http://factory-slack-app.maku.svc.cluster.local:8081/webhooks, existingSecret room-broker-webhook-slack-app" "${slk[@]}" --set-json 'maku.broker.webhooks=[]'
bad 'maku.broker.webhooks[slack-app].url "http://factory-slack-app.maku.svc.cluster.local:8080/webhooks" must be http://factory-slack-app.maku.svc.cluster.local:8081/webhooks' "${slk[@]}" --set 'maku.broker.webhooks[0].url=http://factory-slack-app.maku.svc.cluster.local:8080/webhooks'
bad 'maku.broker.webhooks[slack-app].existingSecret "other" must equal slack.webhookSecret "room-broker-webhook-slack-app"' "${slk[@]}" --set 'maku.broker.webhooks[0].existingSecret=other'
bad 'slack.principal "slack-app" must be named by maku.broker.human.mcp.sponsored and maku-factory.config.api.sponsored: the broker lacks it' "${slk[@]}" --set-json 'maku.broker.human.mcp.sponsored=[]'
bad 'slack.principal "slack-app" must be named by maku.broker.human.mcp.sponsored and maku-factory.config.api.sponsored: the factory lacks it' "${slk[@]}" --set-json 'maku-factory.config.api.sponsored=[]'
bad 'slack.brokerURL "http://room-broker.other.svc.cluster.local:8080" must be the broker'"'"'s human listener, http://room-broker.maku.svc.cluster.local:8080' "${slk[@]}" --set slack.brokerURL=http://room-broker.other.svc.cluster.local:8080
bad 'maku.broker.webhooks[slack-app] targets factory-slack-app, but slack.enabled is false: every event would go to a subscriber that does not exist' "${slk[@]}" --set global.slack.enabled=false
# the example with monitoring and the Slack surface: its route, its ServiceMonitor, its rule group
out="$(helm template af . -n maku "${slk[@]}" "${slev[@]}" --set monitoring.serviceMonitor.enabled=true --set monitoring.prometheusRule.enabled=true \
  --set-json 'monitoring.serviceMonitor.cilium.fromEndpoints=[{"matchLabels":{"app":"prom"}}]' --set maku.networkPolicies.mode=cilium --set slack.networkPolicy.mode=cilium \
  --set expose.mode=httproute --set expose.web.enabled=false --set-json 'expose.httproute.parentRefs=[{"name":"public"}]')" ||
  { echo 'FAIL: the example with monitoring and the Slack surface does not render' >&2; fail=1; out=''; }
jkind HTTPRoute 'select(.metadata.name == "factory-slack-events") | .spec.hostnames == ["factory-slack.example.com"]' 'the Slack surface routes to the App'
jkind ServiceMonitor 'select(.metadata.name == "factory-slack-app") | .spec.selector.matchLabels."app.kubernetes.io/name" == "factory-slack-app" and .spec.endpoints[0].port == "metrics"' "the App's ServiceMonitor"
jkind PrometheusRule '[.spec.groups[].name] | index("maku-slack") != null' 'the maku-slack rule group'
# the example as shipped is Socket Mode: exposed or not, no Slack route renders
out="$(helm template af . -n maku "${slk[@]}" --set maku.networkPolicies.mode=cilium --set slack.networkPolicy.mode=cilium \
  --set expose.mode=httproute --set expose.web.enabled=false --set-json 'expose.httproute.parentRefs=[{"name":"public"}]')" ||
  { echo 'FAIL: the Socket Mode example, exposed, does not render' >&2; fail=1; out=''; }
ynone 'select(.kind == "HTTPRoute" and .metadata.name == "factory-slack-events") | .kind' 'the Socket Mode example renders no Slack route'

# the security review of #556: the App reads signing-key, so another key or secretFile breaks every delivery
bad 'maku.broker.webhooks[slack-app].key "other" must be empty or signing-key' "${slk[@]}" --set 'maku.broker.webhooks[0].key=other'
bad 'maku.broker.webhooks[slack-app].secretFile "/x" must be unset' "${slk[@]}" --set 'maku.broker.webhooks[0].secretFile=/x'
bad 'slack.issuerURL "https://other.example.test" must equal maku.broker.human.issuer "https://e2e-stub.e2e.svc.cluster.local"' "${slk[@]}" --set slack.issuerURL=https://other.example.test
helm template af . -n maku "${slk[@]}" --set 'maku.broker.webhooks[0].key=signing-key' --set slack.issuerURL=https://e2e-stub.e2e.svc.cluster.local/ >/dev/null ||
  { echo 'FAIL: key signing-key and the issuer with a trailing slash must render' >&2; fail=1; }
bad 'maku.broker.webhooks[short] targets factory-slack-app, but slack.enabled is false' "${slk[@]}" --set global.slack.enabled=false --set-json 'maku.broker.webhooks=[{"name":"short","network":"cluster","url":"http://factory-slack-app:8081/webhooks","events":["room.merged"],"secretFile":"/k","repositories":["owner/repo"],"networkPolicy":{"to":[{"matchLabels":{"a":"b"}}]}}]'
# Slack's events through expose.slack need the App's ingress from the gateway under default-deny
skx=("${exw[@]}" -f values-slack.example.yaml "${slev[@]}" --set slack.issuerURL=https://e2e-stub.e2e.svc.cluster.local --set slack.networkPolicy.mode=kubernetes)
# the umbrella's check or the subchart's own, whichever renders first: both name the empty from
bad 'networkPolicy.from is empty' "${skx[@]}"
helm template af . -n maku "${skx[@]}" --set-json "slack.networkPolicy.from=$exnp" >/dev/null || { echo 'FAIL: the exposed App with its gateway peers does not render' >&2; fail=1; }
bad 'slack.networkPolicy.mode "none" must equal maku.networkPolicies.mode "kubernetes"' "${slk[@]}" --set maku.networkPolicies.mode=kubernetes --set maku.runController.enabled=true

# v4 step 6 Task 16 (D6): the factory's default-deny, on by default in production (values-demo.yaml
# turns it off for mode none, which the demo golden holds), per mode.
yq -e '.networkPolicies.factory.enabled == true' values.yaml >/dev/null 2>&1 || { echo "FAIL: values.yaml does not default networkPolicies.factory.enabled to true" >&2; fail=1; }
ynone 'select((.kind == "NetworkPolicy" or .kind == "CiliumNetworkPolicy") and .metadata.name == "agent-factory") | .kind' 'networkPolicies.factory off renders the factory policy'
# The preflight off here: its rule is asserted with it on below.
fnp=("${args[@]}" --set networkPolicies.factory.enabled=true --set maku.preflight.enabled=false --set maku-factory.preflight.enabled=false)
bad 'networkPolicies.factory.enabled needs maku.networkPolicies.mode cilium or kubernetes' "${fnp[@]}"
bad 'networkPolicies.factory.meter.port is required with its to' "${fnp[@]}" --set maku.networkPolicies.mode=kubernetes --set-json 'networkPolicies.factory.meter.to=[{"podSelector":{}}]'
out="$(helm template af . -n maku "${fnp[@]}" --set maku.networkPolicies.mode=kubernetes \
  --set-json 'networkPolicies.factory.intakeFrom=[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"runlore"}}}]' \
  --set-json 'networkPolicies.factory.otlp={"to":[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"obs"}}}],"port":4317}' \
  --set-json 'maku.networkPolicies.kubernetes.metricsFrom=[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"monitoring"}}}]')" ||
  { echo 'FAIL: networkPolicies.factory in mode kubernetes does not render' >&2; fail=1; out=''; }
jkind NetworkPolicy 'select(.metadata.name == "agent-factory") | [.spec.ingress[] | (.ports[0].port | tostring) + ":" + (.from | tostring)] == ["8082:[{\"podSelector\":{\"matchLabels\":{\"app.kubernetes.io/name\":\"room-broker\"}}}]", "8080:[{\"namespaceSelector\":{\"matchLabels\":{\"kubernetes.io/metadata.name\":\"runlore\"}}}]", "9090:[{\"namespaceSelector\":{\"matchLabels\":{\"kubernetes.io/metadata.name\":\"monitoring\"}}}]"]' "kubernetes: the factory admits the broker on :8082, intakeFrom on :8080, the scraper on :9090, nothing else"
jkind NetworkPolicy 'select(.metadata.name == "agent-factory") | [.spec.egress[] | (.ports | map(.port | tostring) | join("+"))] == ["53+53", "443+6443", "8443", "443", "4317"] and .spec.egress[3].to[0].ipBlock.cidr == "0.0.0.0/0" and (.spec.egress[3].to[0].ipBlock.except | index("10.0.0.0/8")) != null' "kubernetes: the factory reaches DNS, the apiserver, the broker's :8443, public 443 (GitHub) and the collector, nothing else"
out="$(helm template af . -n maku "${fnp[@]}" --set maku.networkPolicies.mode=kubernetes)"
jkind NetworkPolicy 'select(.metadata.name == "agent-factory") | ([.spec.ingress[].ports[0].port] | index(8080)) == null' 'kubernetes: an empty intakeFrom closes :8080'
jkind NetworkPolicy 'select(.metadata.name == "agent-factory") | [.spec.ingress[] | select(.from[0].podSelector.matchLabels."app.kubernetes.io/name" == "preflight")] | length == 0' 'kubernetes: no preflight, no rule for it'
# step 7 PR F's finding: the install's preflight collects the factory's /preflight on :9090 (v4 D24)
out="$(helm template af . -n maku "${fnp[@]}" --set maku.networkPolicies.mode=kubernetes --set maku.preflight.enabled=true --set maku-factory.preflight.enabled=true)"
jkind NetworkPolicy 'select(.metadata.name == "agent-factory") | [.spec.ingress[] | select(.from[0].podSelector.matchLabels."app.kubernetes.io/name" == "preflight") | .ports[0].port] == [9090]' 'kubernetes: the factory admits the preflight on :9090'
out="$(helm template af . -n maku "${fnp[@]}" --set maku.networkPolicies.mode=cilium --set maku.preflight.enabled=true --set maku-factory.preflight.enabled=true)"
jkind CiliumNetworkPolicy 'select(.metadata.name == "agent-factory") | [.spec.ingress[] | select(.fromEndpoints[0].matchLabels."app.kubernetes.io/name" == "preflight") | .toPorts[0].ports[0].port] == ["9090"]' 'cilium: the factory admits the preflight on :9090'
out="$(helm template af . -n maku "${fnp[@]}" --set maku.networkPolicies.mode=cilium \
  --set-json 'networkPolicies.factory.github.to=[{"toFQDNs":[{"matchName":"ghes.example.test"}]}]')" ||
  { echo 'FAIL: networkPolicies.factory in mode cilium does not render' >&2; fail=1; out=''; }
# the review of #556: every URL the factory's config names gets its egress, or the render fails
out="$(helm template af . -n maku "${fnp[@]}" --set maku.networkPolicies.mode=cilium \
  --set maku-factory.config.api.humanIssuer=https://idp.example.test --set maku-factory.config.meter.url=https://vm.example.test:8428 \
  --set maku-factory.config.triage.classifierURL=http://classifier.ml.svc.cluster.local:8080/v1 \
  --set-json 'networkPolicies.factory.classifier.to=[{"matchLabels":{"io.kubernetes.pod.namespace":"ml","app":"classifier"}}]')" ||
  { echo 'FAIL: the factory policy with configured URLs does not render' >&2; fail=1; out=''; }
jkind CiliumNetworkPolicy 'select(.metadata.name == "agent-factory") | [.spec.egress[] | select(.toFQDNs != null) | (.toFQDNs[0].matchName + ":" + .toPorts[0].ports[0].port)] == ["github.com:443", "idp.example.test:443", "vm.example.test:8428"]' "cilium: the issuer's and the meter's hosts by name, on their ports"
jkind CiliumNetworkPolicy 'select(.metadata.name == "agent-factory") | [.spec.egress[] | select(.toEndpoints[0].matchLabels.app == "classifier") | .toPorts[0].ports[0].port] == ["8080"]' 'cilium: an in-cluster classifier through its named pods, on its port'
bad 'maku-factory.config.triage.classifierURL "http://classifier.ml.svc.cluster.local:8080/v1" is in-cluster: name its pods in networkPolicies.factory.classifier.to' "${fnp[@]}" --set maku.networkPolicies.mode=kubernetes --set maku-factory.config.triage.classifierURL=http://classifier.ml.svc.cluster.local:8080/v1
out="$(helm template af . -n maku "${fnp[@]}" --set maku.networkPolicies.mode=kubernetes --set maku-factory.config.meter.logsURL=https://logs.example.test:9428)"
jkind NetworkPolicy 'select(.metadata.name == "agent-factory") | [.spec.egress[] | select(.ports == [{"port": 9428, "protocol": "TCP"}]) | .to[0].ipBlock.cidr] == ["0.0.0.0/0"]' 'kubernetes: an external logs URL opens public addresses on its port'
out="$(helm template af . -n maku "${fnp[@]}" --set maku.networkPolicies.mode=cilium \
  --set-json 'networkPolicies.factory.github.to=[{"toFQDNs":[{"matchName":"ghes.example.test"}]}]')"
jkind CiliumNetworkPolicy 'select(.metadata.name == "agent-factory") | (.spec.ingress | length) == 2 and .spec.ingress[1].fromEntities == ["host"] and .spec.egress[3] == {"toFQDNs": [{"matchName": "ghes.example.test"}], "toPorts": [{"ports": [{"port": "443", "protocol": "TCP"}]}]} and (.spec.egress | length) == 4' 'cilium: the broker and the kubelet in; DNS, the apiserver, the broker and the GHES out'

# The merge policy catalog (merge policies review MR2, MR6): five MergePolicy objects in the factory's
# namespace, labelled maku.ogenki.io/catalog, each spec exactly tests/golden/catalog.yaml's. exclude
# leaves out the ones a platform keeps as its own; the skeleton, with no factory, renders none. That an
# unlabelled object of a catalog name fails the install is install.sh's (lookup is empty here).
# catalog ARGS...: the rendered catalog's names, sorted.
catalog() { helm template af . -n maku "$@" | yq ea '[select(.kind == "MergePolicy") | .metadata.name] | sort | join(" ")' -; }
# specs: name and spec of each MergePolicy on stdin, as sorted JSON.
specs() { yq ea -o=json -I0 'select(.kind == "MergePolicy") | {"name": .metadata.name, "spec": .spec}' - | jq -S -s 'sort_by(.name)'; }
out="$(helm template af . -n maku "${args[@]}")"
if [[ ${UPDATE_GOLDEN:-} == 1 ]]; then
  yq ea 'select(.kind == "MergePolicy")' - <<<"$out" >tests/golden/catalog.yaml
fi
[[ $(catalog "${args[@]}") == "deps-minor deps-patch docs docs-links observability-rules" ]] || { echo "FAIL: the demo does not render the five catalog policies (got '$(catalog "${args[@]}")')" >&2; fail=1; }
ykind MergePolicy '((.metadata.labels."maku.ogenki.io/catalog" == "true") and (.metadata.namespace == "maku"))' "each catalog policy is labelled maku.ogenki.io/catalog and in the factory's namespace"
ykind MergePolicy 'select(.metadata.name == "deps-minor") | (.spec.diffShape == "semver-minor" and .spec.modifyOnly == true and .spec.maxPatchFiles == 3 and .spec.maxModifiedLines == 10 and .spec.releaseAgeCheck == "renovate/stability-days" and .spec.maxPerDay == 2 and .spec.evidence == "low")' 'deps-minor adopts Renovate minor updates with semver-minor shape'
ykind MergePolicy 'select(.metadata.name == "observability-rules") | (.spec.allowedFiles[0] == "^observability/.+\\.ya?ml$" and (.spec | has("modifyOnly") | not) and .spec.maxPatchFiles == 3 and .spec.maxModifiedLines == 40 and .spec.maxPerDay == 2 and (.spec.requires | join(",")) == "plan,tests,review" and .spec.evidence == "standard")' 'observability-rules requires plan, tests, review on observability YAML'
ykind Routine 'select(.metadata.name == "kb-gaps") | (.spec.probe.kind == "issues" and .spec.probe.maxFindings == 1 and .spec.probeAuthor == "runlore[bot]" and .spec.probeTitlePrefix == "knowledge-gap: " and .spec.maxOpenPRs == 1)' 'kb-gaps works one RunLore gap at a time'
ykind Routine 'select(.metadata.name == "ci-optimize") | (.spec.workflow == "standard" and .spec.probe.kind == "actions-findings" and .spec.probe.requireConsecutive == 2 and .spec.probe.maxFindings == 1 and .spec.maxCostUSD == 1.5 and .spec.cooldown == "168h")' 'ci-optimize uses actions-findings with 168h cooldown'
ykind Routine 'select(.metadata.name == "tests-coverage-gaps") | (.spec.workflow == "standard" and .spec.probe.kind == "actions-findings" and .spec.probe.requireConsecutive == 2 and .spec.probe.maxFindings == 1 and .spec.maxCostUSD == 2 and .spec.cooldown == "24h")' 'tests-coverage-gaps uses actions-findings with requireConsecutive 2'
ykind Routine 'select(.metadata.name == "codegen-drift") | (.spec.workflow == "quick" and .spec.probe.kind == "actions-findings" and .spec.probe.requireConsecutive == 1 and .spec.probe.maxFindings == 5 and .spec.maxCostUSD == 1 and .spec.cooldown == "24h")' 'codegen-drift uses quick workflow and actions-findings'
ykind Routine 'select(.metadata.name == "vuln-triage") | (.spec.workflow == "standard" and .spec.probe.kind == "actions-findings" and .spec.probe.requireConsecutive == 1 and .spec.probe.maxFindings == 1 and .spec.maxCostUSD == 2 and .spec.cooldown == "24h")' 'vuln-triage uses actions-findings with maxFindings 1'
[[ $(specs <<<"$out") == "$(specs <tests/golden/catalog.yaml)" ]] || { echo "FAIL: the catalog's specs differ from tests/golden/catalog.yaml" >&2; diff <(specs <tests/golden/catalog.yaml | jq .) <(specs <<<"$out" | jq .) >&2; fail=1; }
[[ $(catalog "${args[@]}" --set-json 'mergePolicies.catalog.exclude=["docs"]') == "deps-minor deps-patch docs-links observability-rules" ]] || { echo "FAIL: exclude [docs] does not leave four" >&2; fail=1; }
[[ $(catalog "${args[@]}" --set-json 'mergePolicies.catalog.exclude=["deps-minor","observability-rules"]') == "deps-patch docs docs-links" ]] || { echo "FAIL: exclude [deps-minor, observability-rules] does not leave three" >&2; fail=1; }
[[ -z $(catalog "${args[@]}" --set mergePolicies.catalog.enabled=false) ]] || { echo "FAIL: mergePolicies.catalog.enabled=false still renders a catalog policy" >&2; fail=1; }
[[ -z $(catalog "${img[@]}") ]] || { echo "FAIL: the skeleton, with no factory, renders a catalog policy" >&2; fail=1; }

# The routine catalog: eleven Routine objects in the factory's namespace, labelled maku.ogenki.io/catalog,
# each spec matching tests/golden/routines-catalog.yaml. exclude leaves out the ones a platform keeps
# as its own; routines.catalog.enabled=false and the skeleton render none.
routine_catalog() { helm template af . -n maku "$@" | yq ea '[select(.kind == "Routine") | .metadata.name] | sort | join(" ")' -; }
routine_specs() { yq ea -o=json -I0 'select(.kind == "Routine") | {"name": .metadata.name, "spec": .spec}' - | jq -S -s 'sort_by(.name)'; }
out="$(helm template af . -n maku "${args[@]}")"
if [[ ${UPDATE_GOLDEN:-} == 1 ]]; then
  yq ea 'select(.kind == "Routine")' - <<<"$out" >tests/golden/routines-catalog.yaml
fi
[[ $(routine_catalog "${args[@]}") == "ci-optimize codegen-drift dead-code dead-links doc-drift dup-unifier flaky-tests kb-gaps renovate-red tests-coverage-gaps vuln-triage" ]] ||
  { echo "FAIL: the demo does not render the eleven catalog routines (got '$(routine_catalog "${args[@]}")')" >&2; fail=1; }
ykind Routine '((.metadata.labels."maku.ogenki.io/catalog" == "true") and (.metadata.namespace == "maku"))' "each catalog routine is labelled maku.ogenki.io/catalog and in the factory's namespace"
[[ $(routine_specs <<<"$out") == "$(routine_specs <tests/golden/routines-catalog.yaml)" ]] ||
  { echo "FAIL: the routine catalog's specs differ from tests/golden/routines-catalog.yaml" >&2; diff <(routine_specs <tests/golden/routines-catalog.yaml | jq .) <(routine_specs <<<"$out" | jq .) >&2; fail=1; }
[[ $(routine_catalog "${args[@]}" --set-json 'routines.catalog.exclude=["doc-drift"]') == "ci-optimize codegen-drift dead-code dead-links dup-unifier flaky-tests kb-gaps renovate-red tests-coverage-gaps vuln-triage" ]] ||
  { echo "FAIL: routines.catalog.exclude [doc-drift] does not leave ten" >&2; fail=1; }
[[ $(routine_catalog "${args[@]}" --set-json 'routines.catalog.exclude=["ci-optimize","codegen-drift","tests-coverage-gaps","vuln-triage"]') == "dead-code dead-links doc-drift dup-unifier flaky-tests kb-gaps renovate-red" ]] ||
  { echo "FAIL: routines.catalog.exclude for the four new routines does not leave seven" >&2; fail=1; }
[[ -z $(routine_catalog "${args[@]}" --set routines.catalog.enabled=false) ]] ||
  { echo "FAIL: routines.catalog.enabled=false still renders a catalog routine" >&2; fail=1; }
[[ -z $(routine_catalog "${img[@]}") ]] ||
  { echo "FAIL: the skeleton, with no factory, renders a catalog routine" >&2; fail=1; }

# Tier-1 Pilot hardened bundled Postgres (v5 DB1-DB4): requires acknowledgeSingleReplica, TLS, matching
# DSN/CA/podLabels, and singleReplica/backupsOff install-banner notices.
pilot=("${prod[@]}" -f values-pilot.example.yaml)
out="$(helm template af . -n maku "${pilot[@]}")" || { echo "FAIL: Tier-1 Pilot bundled Postgres overlay does not render" >&2; fail=1; out=''; }
ykind StatefulSet 'select(.metadata.name == "rooms-db") | (.spec.replicas == 1 and .spec.volumeClaimTemplates[0].spec.resources.requests.storage == "20Gi" and (.spec.template.spec.initContainers[0].name == "tls-perms") and (.spec.template.spec.containers[0].args | join(" ") | contains("ssl_min_protocol_version=TLSv1.3")))' 'Tier-1 Pilot: rooms-db is 20Gi, runs tls-perms initContainer, and enforces TLS 1.3'
ykind Secret 'select(.metadata.name == "rooms-broker-dsn") | .stringData.uri | test("^postgresql://rooms_broker:[A-Za-z0-9]{32}@rooms-db[.]maku[.]svc[.]cluster[.]local:5432/rooms[?]sslmode=verify-full&sslrootcert=/etc/room-broker/db-ca/ca[.]crt$")' 'Tier-1 Pilot: rooms-broker-dsn uses sslmode=verify-full with mounted DB CA'
ykind Secret 'select(.metadata.name == "rooms-db-tls") | (.type == "kubernetes.io/tls" and .metadata.annotations."helm.sh/resource-policy" == "keep")' 'Tier-1 Pilot (tls.mode helm): renders kept rooms-db-tls Secret'
ykind Secret 'select(.metadata.name == "rooms-db-ca") | (.data."ca.crt" != null and .metadata.annotations."helm.sh/resource-policy" == "keep")' 'Tier-1 Pilot (tls.mode helm): renders kept rooms-db-ca Secret'
ykind ConfigMap 'select(.metadata.name == "rooms-db-init") | .data."init.sh" | contains("hostssl all all      0.0.0.0/0    scram-sha-256")' 'Tier-1 Pilot: pg_hba.conf enforces hostssl + scram-sha-256'
ykind NetworkPolicy 'select(.metadata.name == "rooms-db") | ((.spec.policyTypes | join(",")) == "Ingress,Egress" and (.spec.egress | length) == 0)' 'Tier-1 Pilot (kubernetes): rooms-db default-denies egress too'
ykind ConfigMap 'select(.metadata.name == "room-broker-config") | (.data."config.yaml" | from_yaml | .install.unsafe | join(",")) == "db_single_replica,db_backups_off"' 'Tier-1 Pilot: install banner carries db_single_replica and db_backups_off'
ynone 'select(.kind == "CronJob" and .metadata.name == "rooms-db-backup")' 'Tier-1 Pilot: backup off renders no rooms-db-backup CronJob'
# cert-manager TLS mode renders a Certificate
out="$(helm template af . -n maku "${pilot[@]}" --set postgres.tls.mode=cert-manager --set postgres.tls.issuerRef.name=platform-ca)" || { echo "FAIL: Tier-1 Pilot cert-manager TLS does not render" >&2; fail=1; out=''; }
ykind Certificate 'select(.metadata.name == "rooms-db-tls") | (.spec.issuerRef.name == "platform-ca" and (.spec.dnsNames | join(",")) == "rooms-db.maku.svc,rooms-db.maku.svc.cluster.local")' 'Tier-1 Pilot (cert-manager): renders Certificate rooms-db-tls with cluster SANs'
ynone 'select(.kind == "Secret" and (.metadata.name == "rooms-db-tls" or .metadata.name == "rooms-db-ca"))' 'Tier-1 Pilot (cert-manager): renders no Helm-generated TLS Secrets'
# Cilium mode renders CiliumNetworkPolicy for rooms-db and broker egress to rooms-db podLabels
out="$(helm template af . -n maku "${pilot[@]}" --set maku.networkPolicies.mode=cilium --set networkPolicies.factory.enabled=false)" || { echo "FAIL: Tier-1 Pilot cilium mode does not render" >&2; fail=1; out=''; }
ykind CiliumNetworkPolicy 'select(.metadata.name == "rooms-db") | ((.spec.egress | length) == 0 and .spec.ingress[0].fromEndpoints[0].matchLabels."app.kubernetes.io/name" == "room-broker")' 'Tier-1 Pilot (cilium): renders default-deny CiliumNetworkPolicy for rooms-db'
# Optional backup CronJob (DB4)
out="$(helm template af . -n maku "${pilot[@]}" --set postgres.backup.enabled=true --set maku.broker.database.backupsOff=false \
  --set postgres.backup.destination=s3://maku-backups/pilot \
  --set postgres.backup.uploader.image=ghcr.io/example/uploader:v1@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef \
  --set-json 'postgres.backup.uploader.command=["/bin/upload"]' \
  --set-json 'postgres.backup.egress.cidrs=["198.51.100.0/24"]')" || { echo "FAIL: Tier-1 Pilot with backup enabled does not render" >&2; fail=1; out=''; }
jkind CronJob 'select(.metadata.name == "rooms-db-backup") | (.spec.jobTemplate.spec.template.spec.initContainers[0].name == "dump" and .spec.jobTemplate.spec.template.spec.containers[0].name == "upload" and (.spec.jobTemplate.spec.template.spec.containers[0].env | map(.name) | index("ROOMS_DATABASE_URL")) == null)' 'Tier-1 Pilot backup: separates pg_dump initContainer from credential-less upload container'
ykind NetworkPolicy 'select(.metadata.name == "rooms-db-backup") | (.spec.policyTypes | join(",") == "Ingress,Egress" and (.spec.ingress | length) == 0)' 'Tier-1 Pilot backup: default-deny NetworkPolicy on rooms-db-backup'
ykind ConfigMap 'select(.metadata.name == "room-broker-config") | (.data."config.yaml" | from_yaml | .install.unsafe | join(",")) == "db_single_replica"' 'Tier-1 Pilot backup on: clears db_backups_off while keeping db_single_replica'
# Negative gates for Tier-1 bundled Postgres
pbad 'postgres.tls.mode: TLS is required for bundled Postgres outside values-demo.yaml' "${pilot[@]}" --set postgres.tls.mode=disabled
pbad 'postgres.tls.issuerRef.name: required when postgres.tls.mode is cert-manager' "${pilot[@]}" --set postgres.tls.mode=cert-manager
pbad 'maku.broker.database.singleReplica: set true with bundled Postgres' "${pilot[@]}" --set maku.broker.database.singleReplica=false
pbad 'maku.broker.database.backupsOff: set true when postgres.backup.enabled is false' "${pilot[@]}" --set maku.broker.database.backupsOff=false
pbad 'postgres.backup.destination: set the S3 or GCS target' "${pilot[@]}" --set postgres.backup.enabled=true --set maku.broker.database.backupsOff=false

# Slack v5 umbrella consolidation (Phase 4 Task 3, spec §7.2, AC1, AC2, AC7):
# 1. Tier-1 Pilot + Socket Mode via one toggle (global.slack.enabled + global.slack.teamID):
#    zero expose.slack HTTPRoute/Ingress even when expose.mode=httproute is on for web;
#    zero signing-secret in maku-slack OR maku-broker; automountServiceAccountToken: false;
#    no egress from maku-slack to agent-factory or kube-apiserver; ServiceMonitor scrapes :9090;
#    both room-broker and factory-slack-app configs load strictly.
pilot_slack=("${pilot[@]}" -f values-slack.example.yaml
  --set global.slack.enabled=true --set global.slack.teamID=T01234567
  --set global.slack.dmFeedChannel=C0123FEED --set global.slack.allowUnsignedDecisions=true
  --set maku.broker.human.audience=maku-api --set maku-factory.config.api.audience=maku-api
  --set maku.broker.human.access.ttl=5m --set maku.broker.githubLink.existingSecret=rooms-github-link
  --set maku.broker.factoryURL=https://agent-factory.maku.svc.cluster.local:8082
  --set slack.issuerURL=https://idp.example.test --set slack.roomsURL=https://rooms.example.test
  --set slack.preset=generic --set slack.audience=maku-api
  --set slack.networkPolicy.mode=kubernetes
  --set webProxy.enabled=true --set webProxy.existingSecret=rooms-proxy --set maku.broker.webProxy=true
  --set expose.mode=httproute --set-json 'expose.web.hostnames=["rooms.example.test"]'
  --set-json 'expose.httproute.parentRefs=[{"name":"gw","namespace":"infra","sectionName":"https"}]'
  --set-json "expose.networkPolicy.from=$exnp"
  --set-json 'maku.networkPolicies.kubernetes.metricsFrom=[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"monitoring"}}}]'
  --set-json 'slack.networkPolicy.metricsFrom=[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"monitoring"}}}]'
  --set monitoring.serviceMonitor.enabled=true --set monitoring.prometheusRule.enabled=true)
out="$(helm template af . -n maku "${pilot_slack[@]}")" || { echo "FAIL: Tier-1 Pilot + Socket Mode Slack v5 does not render" >&2; fail=1; out=''; }
jkind HTTPRoute 'select(.metadata.name == "rooms-web") | true' 'Pilot + Socket Mode: web HTTPRoute renders'
ynone 'select((.kind == "HTTPRoute" or .kind == "Ingress") and .metadata.name == "factory-slack-events") | .kind' 'Pilot + Socket Mode: zero expose.slack route even with expose.mode=httproute'
jkind ServiceAccount 'select(.metadata.name == "factory-slack-app") | .automountServiceAccountToken == false' 'Pilot + Socket Mode: maku-slack ServiceAccount automountServiceAccountToken is false'
jkind Deployment 'select(.metadata.name == "factory-slack-app") | .spec.template.spec.automountServiceAccountToken == false' 'Pilot + Socket Mode: maku-slack Deployment automountServiceAccountToken is false'
ynone 'select((.kind == "Role" or .kind == "RoleBinding") and .metadata.name == "factory-slack-app") | .kind' 'Pilot + Socket Mode: zero Role/RoleBinding for maku-slack'
ynone 'select(.metadata.name == "factory-slack-threads") | .kind' 'Pilot + Socket Mode: zero factory-slack-threads ConfigMap'
! yq ea 'select(.kind == "Deployment" and .metadata.name == "factory-slack-app")' - <<<"$out" | grep -qF 'signing-secret' ||
  { echo "FAIL: Pilot + Socket Mode: signing-secret appeared in maku-slack Deployment" >&2; fail=1; }
! yq ea 'select(.kind == "Deployment" and .metadata.name == "room-broker")' - <<<"$out" | grep -qF 'signing-secret' ||
  { echo "FAIL: Pilot + Socket Mode: signing-secret appeared in room-broker Deployment" >&2; fail=1; }
jkind NetworkPolicy 'select(.metadata.name == "factory-slack-app") | ([.spec.egress[].to[]? | select(.podSelector.matchLabels."app.kubernetes.io/name" == "agent-factory")] | length) == 0 and ([.spec.egress[].ports[]? | select(.port == 6443 or .port == 8082)] | length) == 0' 'Pilot + Socket Mode: maku-slack NetworkPolicy has zero egress to agent-factory or kube-apiserver'
jkind ServiceMonitor 'select(.metadata.name == "factory-slack-app") | .spec.endpoints[0].port == "metrics"' 'Pilot + Socket Mode: ServiceMonitor scrapes factory-slack-app ops port :9090'
jkind PrometheusRule '[.spec.groups[] | select(.name == "maku-slack") | .rules[].alert] | index("SlackSocketDown") != null' 'Pilot + Socket Mode: SlackSocketDown alert renders'
jkind PrometheusRule '[.spec.groups[] | select(.name == "maku-rooms") | .rules[].alert] | index("RoomChatProofRefusalsHigh") != null' 'Pilot + Socket Mode: RoomChatProofRefusalsHigh alert renders'
yq 'select(.metadata.name == "room-broker-config") | .data."config.yaml"' - <<<"$out" >"$tmp/pilot-slack-broker.yaml"
yq 'select(.metadata.name == "factory-slack-app-config") | .data."config.yaml"' - <<<"$out" >"$tmp/pilot-slack-app.yaml"
yq -e '.human.chat.providers.slack | (.enabled == true and .transport == "socket" and .principal == "slack-app" and .workspaceID == "T01234567" and .allowUnsignedDecisions == true)' "$tmp/pilot-slack-broker.yaml" >/dev/null 2>&1 ||
  { echo "FAIL: Pilot + Socket Mode: broker config did not inherit global.slack" >&2; fail=1; }
yq -o=json -I0 '.' "$tmp/pilot-slack-broker.yaml" | jq -e '(.webhooks[0].events | contains(["room.team_comment", "project.updated"])) and (.human.mcp.sponsored[0].repositories == ["owner/repo"])' >/dev/null 2>&1 ||
  { echo "FAIL: Pilot + Socket Mode: broker config lacks room.team_comment, project.updated, or sponsored repositories" >&2; fail=1; }
yq -e '.transport == "socket" and .teamID == "T01234567" and .dmFeedChannel == "C0123FEED" and .allowUnsignedDecisions == true and .appTokenFile == "/etc/factory-slack-app/slack/app-token" and .channels.C0123ABCD.feedMode == "all" and .channels.C0123ABCD.syncTeamComments == true and .channels.C0123ABCD.projectCards == true' "$tmp/pilot-slack-app.yaml" >/dev/null 2>&1 ||
  { echo "FAIL: Pilot + Socket Mode: slack-app config did not inherit global.slack or v6 channel keys" >&2; fail=1; }
(cd ../.. && go run ./charts/maku-core/tests/loadconfig broker "$tmp/pilot-slack-broker.yaml" && go run ./charts/maku-core/tests/loadconfig slack-app "$tmp/pilot-slack-app.yaml") ||
  { echo "FAIL: Pilot + Socket Mode: broker or slack-app config does not load strictly" >&2; fail=1; }

# 2. Tier-2 Hardened Events API via global.slack.transport=events:
#    renders expose.slack HTTPRoute; mounts signing-secret on maku-broker ONLY (zero in maku-slack);
#    ExternalSecret for brokerChatSlackSigning renders in events and fails in socket;
#    ExternalSecret for slackApp works under global.slack.enabled and requires app-token in socket.
pilot_events=("${pilot_slack[@]}"
  --set global.slack.transport=events
  --set global.slack.allowUnsignedDecisions=false
  --set global.slack.signingSecret.existingSecret=factory-slack-signing
  --set-json 'expose.slack.hostnames=["factory-slack.example.test"]'
  --set-json "slack.networkPolicy.from=$exnp")
out="$(helm template af . -n maku "${pilot_events[@]}")" || { echo "FAIL: Tier-1 Pilot + Events API Slack v5 does not render" >&2; fail=1; out=''; }
jkind HTTPRoute 'select(.metadata.name == "factory-slack-events") | .spec.hostnames == ["factory-slack.example.test"]' 'Events API: expose.slack HTTPRoute renders'
jkind Deployment 'select(.metadata.name == "room-broker") | ([.spec.template.spec.volumes[] | select(.name == "chat-slack-signing" and .secret.secretName == "factory-slack-signing" and .secret.items[0].key == "signing-secret")] | length) == 1' 'Events API: maku-broker mounts signing-secret'
! yq ea 'select(.kind == "Deployment" and .metadata.name == "factory-slack-app")' - <<<"$out" | grep -qF 'signing-secret' ||
  { echo "FAIL: Events API: signing-secret appeared in maku-slack Deployment" >&2; fail=1; }
! yq ea 'select(.kind == "Deployment" and .metadata.name == "factory-slack-app")' - <<<"$out" | grep -qF 'app-token' ||
  { echo "FAIL: Events API: app-token appeared in maku-slack Deployment" >&2; fail=1; }
yq 'select(.metadata.name == "room-broker-config") | .data."config.yaml"' - <<<"$out" >"$tmp/events-slack-broker.yaml"
yq 'select(.metadata.name == "factory-slack-app-config") | .data."config.yaml"' - <<<"$out" >"$tmp/events-slack-app.yaml"
yq -e '.human.chat.providers.slack | (.transport == "events" and .signingSecretFile == "/etc/room-broker/chat-slack/signing-secret")' "$tmp/events-slack-broker.yaml" >/dev/null 2>&1 ||
  { echo "FAIL: Events API: broker config lacks transport events or signingSecretFile" >&2; fail=1; }
yq -e '.transport == "events" and (has("appTokenFile") | not)' "$tmp/events-slack-app.yaml" >/dev/null 2>&1 ||
  { echo "FAIL: Events API: slack-app config lacks transport events or still has appTokenFile" >&2; fail=1; }
(cd ../.. && go run ./charts/maku-core/tests/loadconfig broker "$tmp/events-slack-broker.yaml" && go run ./charts/maku-core/tests/loadconfig slack-app "$tmp/events-slack-app.yaml") ||
  { echo "FAIL: Events API: broker or slack-app config does not load strictly" >&2; fail=1; }

# ExternalSecrets for Slack seams under global.slack.enabled
eso_ev=(--set externalSecrets.enabled=true --set externalSecrets.storeRef.name=store
  --set-json 'externalSecrets.secrets={"brokerChatSlackSigning":{"data":[{"secretKey":"signing-secret","remoteRef":{"key":"maku/slack","property":"signing-secret"}}]},"slackApp":{"data":[{"secretKey":"bot-token","remoteRef":{"key":"maku/slack","property":"bot-token"}},{"secretKey":"bot-user-id","remoteRef":{"key":"maku/slack","property":"bot-user-id"}}]}}')
out="$(helm template af . -n maku "${pilot_events[@]}" "${eso_ev[@]}")" || { echo "FAIL: ExternalSecrets for Events API Slack seams do not render" >&2; fail=1; out=''; }
jkind ExternalSecret 'select(.metadata.name == "factory-slack-signing") | .metadata.labels."app.kubernetes.io/component" == "brokerChatSlackSigning"' 'Events API: ExternalSecret targets broker signing secret'
jkind ExternalSecret 'select(.metadata.name == "factory-slack-app") | .metadata.labels."app.kubernetes.io/component" == "slackApp"' 'Events API: ExternalSecret targets slackApp under global.slack.enabled'
pbad 'externalSecrets.secrets.brokerChatSlackSigning: broker Slack transport is "socket"' "${pilot_slack[@]}" "${eso_ev[@]}"
pbad 'externalSecrets.secrets.slackApp: key app-token is required' "${pilot_slack[@]}" --set externalSecrets.enabled=true --set externalSecrets.storeRef.name=store \
  --set-json 'externalSecrets.secrets={"slackApp":{"data":[{"secretKey":"bot-token","remoteRef":{"key":"k","property":"a"}},{"secretKey":"bot-user-id","remoteRef":{"key":"k","property":"b"}}]}}'

# 3. Consolidated Slack agreement refusals
pbad 'maku.broker.chat.providers.slack.transport "socket" must equal slack.transport "events"' "${pilot_slack[@]}" --set slack.transport=events --set-json 'expose.slack.hostnames=["factory-slack.example.test"]' --set-json "slack.networkPolicy.from=$exnp"
pbad 'maku.broker.chat.providers.slack.workspaceID "T99999999" must equal Slack teamID "T01234567"' "${pilot_slack[@]}" --set maku.broker.chat.providers.slack.workspaceID=T99999999
pbad 'maku.broker.chat.providers.slack.signingSecret.existingSecret is required under transport events' "${pilot_events[@]}" --set global.slack.signingSecret.existingSecret=
pbad 'maku.broker.chat.providers.slack.signingSecret.existingSecret is refused under transport socket' "${pilot_slack[@]}" --set global.slack.signingSecret.existingSecret=factory-slack-signing

# Agent Substrate umbrella render: global.substrate + maku (runController.runtimeMode=substrate,
# bridge.external.enabled=true) + maku-factory (credProvider) render consistently, and storageBackend
# s3/rustfs surfaces substrate_s3_shared_snapshot_role in room-broker-config's install.unsafe while
# gcs omits it.
sub_base=("${prod[@]}"
  --set global.substrate.enabled=true
  --set global.substrate.apiEndpoint=dns:///api.ate-system.svc.cluster.local:443
  --set global.substrate.routerURL=https://atenet-router.ate-system.svc.cluster.local:8444
  --set global.substrate.idpIssuer=https://idp.ate-system.svc.cluster.local
  --set global.substrate.caConfigMap=substrate-ca
  --set global.substrate.atespaces.public=maku-public
  --set global.substrate.atespaces.internal=maku-internal
  --set maku.runController.runtimeMode=substrate
  --set maku.runController.substrate.apiEndpoint=dns:///api.ate-system.svc.cluster.local:443
  --set maku.runController.substrate.routerURL=https://atenet-router.ate-system.svc.cluster.local:8444
  --set maku.runController.substrate.idpIssuer=https://idp.ate-system.svc.cluster.local
  --set maku.runController.substrate.caConfigMap=substrate-ca
  --set maku.bridge.external.enabled=true
  --set maku.bridge.external.substrate.routerURL=https://atenet-router.ate-system.svc.cluster.local:8444
  --set maku.bridge.external.substrate.caConfigMap=substrate-ca
  --set maku-factory.credProvider.enabled=true
  --set maku-factory.credProvider.tls.secretName=factory-cred-tls
  --set maku-factory.credProvider.clientCA.configMapName=substrate-ca
  --set 'maku-factory.credProvider.allowedSPIFFEIDs[0]=spiffe://cluster.local/ns/ate-system/sa/atenet-egress')
out="$(helm template af . -n maku "${sub_base[@]}" --set global.substrate.storageBackend=gcs --set maku.runController.substrate.storageBackend=gcs)" ||
  { echo "FAIL: umbrella Substrate (gcs) does not render" >&2; fail=1; out=''; }
ykind ConfigMap 'select(.metadata.name == "run-controller-config") | .data."config.yaml" | from_yaml | (.runtimeMode == "substrate" and .substrate.apiEndpoint == "dns:///api.ate-system.svc.cluster.local:443" and .substrate.routerURL == "https://atenet-router.ate-system.svc.cluster.local:8444" and .substrate.storageBackend == "gcs" and .substrate.atespaces.public.name == "maku-public" and .substrate.atespaces.internal.name == "maku-internal")' 'umbrella Substrate (gcs): run-controller-config renders substrate settings'
ykind Deployment 'select(.metadata.name == "maku-bridge") | .spec.replicas == 2' 'umbrella Substrate: external maku-bridge Deployment renders'
ykind ConfigMap 'select(.metadata.name == "room-broker-config") | .data."config.yaml" | from_yaml | (.bridgePrincipals."system:serviceaccount:maku:maku-bridge" == "system:bridge" and ((.install.unsafe // []) | contains(["substrate_s3_shared_snapshot_role"]) | not))' 'umbrella Substrate (gcs): broker maps maku-bridge and omits substrate_s3_shared_snapshot_role'
ykind ConfigMap 'select(.metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | .credProvider.providerName == "maku-github"' 'umbrella Substrate: factory credProvider renders'
for sb in s3 rustfs; do
  out="$(helm template af . -n maku "${sub_base[@]}" --set "global.substrate.storageBackend=$sb" --set "maku.runController.substrate.storageBackend=$sb")" ||
    { echo "FAIL: umbrella Substrate ($sb) does not render" >&2; fail=1; out=''; }
  ykind ConfigMap 'select(.metadata.name == "room-broker-config") | .data."config.yaml" | from_yaml | (.install.unsafe | contains(["substrate_s3_shared_snapshot_role"]))' "umbrella Substrate ($sb): emits substrate_s3_shared_snapshot_role in install.unsafe"
done

[[ $fail == 0 ]] || exit 1
echo "agent-factory chart render checks passed"
