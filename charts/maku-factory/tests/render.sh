#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
#
# Renders the chart and asserts what the platform relies on: the ServiceAccount name SP2's
# broker CNP and allowlist expect, restricted security, the probes, the rooms-system token, the
# broker CA (ruling SC), the config rendered where FACTORY_CONFIG points, an image by digest.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
digest='v0.0.0@sha256:0000'
out="$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" \
  --set config.repository=Smana/cloud-native-ref)"
fail=0
check() { grep -qF -- "$1" <<<"$out" || { echo "FAIL: $2" >&2; fail=1; }; }
# yq assertion on one rendered kind: ykind KIND 'expr' 'message'; expr must yield at least one
# value, and every value it yields, across every document of that kind, must be true.
ykind() {
  yq ea -e "[select(.kind == \"$1\") | $2] | (length > 0 and all)" - <<<"$out" >/dev/null 2>&1 || { echo "FAIL: $3" >&2; fail=1; }
}
# yq query that must succeed and print nothing: ynone 'expr' 'message'.
ynone() {
  local got
  got=$(yq "$1" - <<<"$out") || { echo "FAIL: yq errored: $2" >&2; fail=1; return; }
  [ -z "$got" ] || { echo "FAIL: $2" >&2; fail=1; }
}
pod='.spec.template.spec'
ctr="$pod.containers[0]"
# Parenthesised so a path appended after the helper applies to the selected item only.
vol() { echo "($pod.volumes[] | select(.name == \"$1\"))"; }
mnt() { echo "($ctr.volumeMounts[] | select(.name == \"$1\"))"; }
ykind Deployment "$pod.serviceAccountName == \"agent-factory\"" "the factory's ServiceAccount is agent-factory"
ykind Deployment '.spec.template.metadata.labels."app.kubernetes.io/name" == "agent-factory"' "the pod label SP2's broker CNP admits"
ykind Deployment "$(vol rooms-token).projected.sources[0].serviceAccountToken.audience == \"rooms-system\"" "the broker's system audience (SP2 P3)"
ykind Deployment "$(mnt rooms-token).mountPath == \"/var/run/secrets/agents/rooms\"" "the rooms token where config.broker.tokenFile reads it"
ykind Deployment "$(vol broker-ca).secret.secretName == \"openbao-ca\"" "the broker's CA (ruling SC)"
ykind Deployment "$(mnt broker-ca).mountPath == \"/etc/agent-factory/openbao-ca\"" "the CA where config.broker.caFile reads it"
ykind Deployment "$(vol oidc).secret.secretName == \"agent-factory-oidc\"" "the ZITADEL client ids the API reads tokens from"
ykind Deployment "$(mnt oidc).mountPath == \"/etc/agent-factory-oidc\"" "the client ids where config.api.clientIDFiles reads them"
ykind Deployment "$ctr.env[] | select(.name == \"FACTORY_CONFIG\") | .value == \"/etc/agent-factory/config/config.yaml\"" "FACTORY_CONFIG names the rendered config"
ykind Deployment "$(mnt config).mountPath == \"/etc/agent-factory/config\"" "the config mounted where FACTORY_CONFIG points"
check "name: api" "the run-request API port"
api_port="$(yq 'select(.kind == "Service") | .spec.ports[] | select(.name == "api") | .port' <<<"$out")"
intake_port="$(yq 'select(.kind == "Service") | .spec.ports[] | select(.name == "intake") | .port' <<<"$out")"
[ "$api_port" = 8082 ] || { echo "FAIL: the run-request API Service port is 8082, got '$api_port'" >&2; fail=1; }
[ "$api_port" != "$intake_port" ] || { echo "FAIL: the api and intake ports must differ" >&2; fail=1; }
check "containerPort: 8082" "the run-request API container port"
check "name: intake" "the RunLore intake port (FA-8)"
ykind Deployment "$(vol intake).secret.secretName == \"agent-factory-intake\"" "the intake bearer token Secret (FA-8)"
ykind Deployment "$(mnt intake).mountPath == \"/etc/agent-factory-intake\"" "the intake token where config.runlore.tokenFile reads it"
ykind Deployment "[.spec.template.spec.volumes[] | select(.name == \"zitadel-reader\")] | length == 0" "no ZITADEL reader volume (v4 step 8, D8)"
ykind Deployment "$(vol sponsored).secret.secretName == \"agent-factory-sponsored\"" "the sponsored principals' client ids and project id (F4)"
ykind Deployment "$(vol sponsored).secret.optional == true" "an absent Secret refuses sponsored tokens, never blocks the pod"
ykind Deployment "$(vol sponsored).secret.defaultMode == \"0440\"" "0440, readable through fsGroup"
ykind Deployment "$(mnt sponsored).mountPath == \"/etc/agent-factory-sponsored\"" "the files config.api.sponsored[].clientIDFile and api.projectIDFile read"
ykind ConfigMap '.data."config.yaml" | from_yaml | .repository == "Smana/cloud-native-ref"' "the config is rendered verbatim"
base="$out"
# The rollout lives under config passthrough, never a parallel top-level chart value.
for mode in shadow enforce; do
  out="$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref \
    --set config.intake.overlap.mode="$mode" --set config.intake.overlap.scoperEnforcement=true)"
  got="$(yq ea 'select(.kind == "ConfigMap") | .data."config.yaml" | from_yaml | .intake.overlap.mode' - <<<"$out")"
  [ "$got" = "$mode" ] || { echo "FAIL: config.intake.overlap.mode=$mode rendered as '$got'" >&2; fail=1; }
  ykind ConfigMap '.data."config.yaml" | from_yaml | .intake.overlap.scoperEnforcement == true' "config.intake.overlap.scoperEnforcement passthrough"
done
out="$base"
ykind Deployment "$ctr.image == \"ghcr.io/smana/maku-factory:$digest\"" "the image by digest"
ykind Deployment "$ctr.securityContext.readOnlyRootFilesystem == true" "restricted securityContext"
ykind Deployment "$pod.securityContext.seccompProfile.type == \"RuntimeDefault\"" "seccomp RuntimeDefault"
ykind Deployment "($ctr.securityContext.capabilities.drop | join(\",\")) == \"ALL\"" "every capability dropped"
ykind Deployment "$ctr.startupProbe.httpGet.path == \"/startupz\"" "startup probe"
ykind Deployment "$ctr.livenessProbe.httpGet.path == \"/healthz\"" "liveness probe"
ykind Deployment "$ctr.readinessProbe.httpGet.path == \"/readyz\"" "readiness probe"
ykind Deployment "($ctr.resources.limits.cpu != null and $ctr.resources.limits.memory != null)" "resource limits"
ykind Deployment "($ctr.resources.requests.cpu != null and $ctr.resources.requests.memory != null)" "resource requests"
ykind PodDisruptionBudget '.spec.minAvailable == 1' "PDB"
ykind PodDisruptionBudget '.spec.unhealthyPodEvictionPolicy == "AlwaysAllow"' "a drain evicts unready pods (#58)"
ykind Deployment "$(vol intake).secret | (.secretName == \"agent-factory-intake\" and .defaultMode == \"0440\" and .optional == true)" "the intake token is optional (#57)"
ykind Role '.rules[] | select(.resources[] == "agentruns") | has("verbs")' "AgentRun RBAC"
# H-5: the AgentRun Role and its binding sit where the binary looks (config.runs, runwatch.Kind);
# unset, runwatch.DefaultKind's: the run-controller's group in agents (v4 step 8, D5).
ykind Role 'select(.metadata.namespace == "agents") | .rules[] | select(.resources[] == "agentruns") | .apiGroups[0] == "maku.ogenki.io"' "default AgentRun Role: maku.ogenki.io in agents"
ykind RoleBinding 'select(.metadata.namespace == "agents") | (.roleRef.name == "agent-factory" and .subjects[0].namespace == "agent-system")' "default AgentRun RoleBinding in agents"
# Review C1: a 0400 root-owned key is unreadable to uid 65532; the group bit plus fsGroup is not.
ykind Deployment "$pod.securityContext.fsGroup == 65532" "the pod's fsGroup owns the mounted Secrets"
ykind Deployment "$(vol github).secret | (.secretName == \"agent-factory-github\" and .defaultMode == \"0440\")" "the App key readable by the group only"
# Review M4: exactly the verbs the code uses.
ykind Role '.rules[] | select(.resources[] == "tasks") | ((.verbs | sort | join(",")) == "create,get,list,patch,update,watch")' "tasks without delete"
ykind Role '.rules[] | select(.resources[] == "leases") | ((.verbs | sort | join(",")) == "create,get,update")' "leases: what leader election calls"
# ConfigMaps: one rule, bounded by the Role's namespace (the release's own, so no metadata.namespace
# in the render). A resourceNames rule would be subsumed by the ledger rule's wider one.
role=$(yq eval-all 'select(.kind == "Role" and .metadata.namespace == null)' - <<<"$out")
n=$(yq '[.rules[] | select(.resources[] == "configmaps")] | length' - <<<"$role")
[ "$n" = 1 ] || { echo "FAIL: want one configmaps rule, got $n" >&2; fail=1; }
yq -e '.rules[] | select(.resources[] == "configmaps") | ((has("resourceNames") | not) and ((.verbs | sort | join(",")) == "create,delete,get,list,update,watch"))' - <<<"$role" >/dev/null \
  || { echo "FAIL: the configmaps rule: no resourceNames, verbs = stop object's watch + R50 ledgers" >&2; fail=1; }
ynone 'select(.kind == "Role" or .kind == "ClusterRole") | .rules[] | select(.resources[] == "secrets")' "the factory never reads Secrets through the API"
# The Flux reader (MC7, R34) renders only when enabled: no ClusterRole by default, then exactly
# get on gitrepositories and list on kustomizations and helmreleases, no watch.
ynone 'select(.kind == "ClusterRole" or .kind == "ClusterRoleBinding") | select(.metadata.name == "agent-factory-flux-reader")' "no Flux cluster-scoped RBAC unless monitor.flux.enabled"
flux=$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref --set monitor.flux.enabled=true)
cr=$(yq 'select(.kind == "ClusterRole" and .metadata.name == "agent-factory-flux-reader")' - <<<"$flux")
[ "$(yq '.rules | length' - <<<"$cr")" = 3 ] || { echo "FAIL: the Flux ClusterRole has exactly three rules" >&2; fail=1; }
for rule in "source.toolkit.fluxcd.io gitrepositories get" "kustomize.toolkit.fluxcd.io kustomizations list" "helm.toolkit.fluxcd.io helmreleases list"; do
  set -- $rule
  yq -e ".rules[] | select(.apiGroups[0] == \"$1\" and (.resources | join(\",\")) == \"$2\" and (.verbs | sort | join(\",\")) == \"$3\")" - <<<"$cr" >/dev/null \
    || { echo "FAIL: Flux ClusterRole rule $2 wants exactly verbs $3" >&2; fail=1; }
done
yq -e 'select(.kind == "ClusterRoleBinding") | (.roleRef.name == "agent-factory-flux-reader" and .subjects[0].name == "agent-factory" and .subjects[0].namespace == "agent-system")' - <<<"$flux" >/dev/null \
  || { echo "FAIL: the Flux ClusterRoleBinding binds the factory's ServiceAccount" >&2; fail=1; }
# defaultMode renders as 0400 or 0440 (yq keeps the octal spelling); only the group-readable one is allowed.
ynone 'select(.kind == "Deployment") | .spec.template.spec.volumes[].secret.defaultMode | select(. == "0400" or . == "400")' "a 0400 Secret is root-only: the factory runs as 65532"
# S-1, D6: TLS on the run-request API is off by default: no Certificate, no pair, no config.api.tls
ynone 'select(.kind == "Certificate")' "no Certificate unless api.tls.issuerRef.name"
ynone 'select(.kind == "Deployment") | .spec.template.spec.volumes[] | select(.name == "api-tls")' "no API pair unless api.tls.secretName"
ynone 'select(.kind == "ConfigMap") | .data."config.yaml" | from_yaml | .api.tls | select(. != null)' "plaintext by default: no config.api.tls"
# api.tls on: the pair mounted, config.api.tls pointed at it, the Certificate, the port named https
# Factory resources: the factory reads the four kinds and writes their status, nothing more.
ykind Role '.rules[] | select((.resources | join(",")) == "factories,repositories,mergepolicies,routines") | (.verbs | join(",")) == "get,list,watch"' "the factory reads its resources"
ykind Role '.rules[] | select((.resources | join(",")) == "factories/status,repositories/status,mergepolicies/status,routines/status") | (.verbs | join(",")) == "get,update,patch"' "the factory writes their status"
ynone 'select(.kind == "Role" and .metadata.name == "agent-factory") | .rules[] | select(.resources[] == "repositories" or .resources[] == "routines") | .verbs[] | select(. == "create" or . == "update" or . == "patch" or . == "delete")' "the factory holds zero write verbs on repositories or routines specs"
# Projects: created, deleted and their status written; never a spec edited, never a watch.
ykind Role '.rules[] | select((.resources | join(",")) == "projects") | (.verbs | join(",")) == "get,list,create,delete"' "the factory mirrors projects"
ykind Role '.rules[] | select((.resources | join(",")) == "projects/status") | (.verbs | join(",")) == "get,update"' "the factory writes a project's status"
ykind ClusterRole 'select(.metadata.name == "maku-viewer") | .metadata.labels."rbac.authorization.k8s.io/aggregate-to-view" == "true"' "maku-viewer aggregates into view"
ykind ClusterRole 'select(.metadata.name == "maku-mergepolicy-editor") | .metadata.labels."rbac.authorization.k8s.io/aggregate-to-edit" == "true"' "maku-mergepolicy-editor aggregates into edit"
ykind ClusterRole 'select(.metadata.name == "maku-routine-editor") | .metadata.labels."rbac.authorization.k8s.io/aggregate-to-edit" == "true"' "maku-routine-editor aggregates into edit"
ykind ClusterRole 'select(.metadata.name == "maku-factory-admin") | .metadata.labels."rbac.authorization.k8s.io/aggregate-to-admin" == "true"' "maku-factory-admin aggregates into admin"
# Each role's exact rules: viewer reads, the editors write only their kinds, admin writes all four.
ykind ClusterRole 'select(.metadata.name == "maku-viewer") | ((.rules | length) == 1 and (.rules[0].apiGroups | join(",")) == "maku.ogenki.io" and (.rules[0].resources | join(",")) == "factories,repositories,mergepolicies,routines" and (.rules[0].verbs | join(",")) == "get,list,watch")' "maku-viewer is read-only on the four kinds"
ykind ClusterRole 'select(.metadata.name == "maku-mergepolicy-editor") | ((.rules | length) == 1 and (.rules[0].apiGroups | join(",")) == "maku.ogenki.io" and (.rules[0].resources | join(",")) == "mergepolicies" and (.rules[0].verbs | join(",")) == "get,list,watch,create,update,patch,delete")' "maku-mergepolicy-editor covers only mergepolicies"
ykind ClusterRole 'select(.metadata.name == "maku-routine-editor") | ((.rules | length) == 1 and (.rules[0].apiGroups | join(",")) == "maku.ogenki.io" and (.rules[0].resources | join(",")) == "routines" and (.rules[0].verbs | join(",")) == "get,list,watch,create,update,patch,delete")' "maku-routine-editor covers only routines"
ykind ClusterRole 'select(.metadata.name == "maku-factory-admin") | ((.rules | length) == 1 and (.rules[0].apiGroups | join(",")) == "maku.ogenki.io" and (.rules[0].resources | join(",")) == "factories,repositories,mergepolicies,routines" and (.rules[0].verbs | join(",")) == "get,list,watch,create,update,patch,delete")' "maku-factory-admin covers the four kinds"
# v4 step 8: the chart ships no CRD, in templates or crds/: agent-factory-crds alone carries them.
crds="$(helm template agent-factory . --set image.tag='v0.0.0@sha256:0000' --include-crds | yq ea 'select(.kind == "CustomResourceDefinition") | .metadata.name' -)"
[[ -z $crds && ! -e crds ]] || { echo "FAIL: the chart ships CRDs ($crds): agent-factory-crds alone carries them" >&2; fail=1; }
# Test-only injection is empty by default, and accepts the same env/volume shapes as the broker.
ynone 'select(.kind == "Deployment") | .spec.template.spec.containers[0].env[] | select(.name == "ROOMS_GITHUB_API_URL")' "no GitHub API override by default"
ynone 'select(.kind == "Deployment") | .spec.template.spec.volumes[] | select(.name == "e2e-ca")' "no extra volume by default"
ynone 'select(.kind == "Deployment") | .spec.template.spec.containers[0].volumeMounts[] | select(.name == "e2e-ca")' "no extra volume mount by default"
base="$out"
out="$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref \
  --set 'extraEnv[0].name=ROOMS_GITHUB_API_URL' --set 'extraEnv[0].value=https://e2e-stub.e2e.svc.cluster.local/' \
  --set 'extraVolumes[0].name=e2e-ca' --set 'extraVolumes[0].secret.secretName=e2e-ca' \
  --set 'extraVolumeMounts[0].name=e2e-ca' --set 'extraVolumeMounts[0].mountPath=/etc/e2e-ca' --set 'extraVolumeMounts[0].readOnly=true')"
ykind Deployment "$ctr.env[] | select(.name == \"ROOMS_GITHUB_API_URL\") | .value == \"https://e2e-stub.e2e.svc.cluster.local/\"" "extraEnv injects the in-cluster GitHub API root"
ykind Deployment "$(vol e2e-ca).secret.secretName == \"e2e-ca\"" "extraVolumes injects the test CA"
ykind Deployment "$(mnt e2e-ca) | (.mountPath == \"/etc/e2e-ca\" and .readOnly == true)" "extraVolumeMounts mounts the test CA read-only"
out="$base"
out="$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref \
  --set api.tls.secretName=agent-factory-api-tls --set api.tls.issuerRef.name=openbao)"
ykind Certificate '.spec.secretName == "agent-factory-api-tls"' "the Certificate writes api.tls.secretName"
ykind Certificate '.spec.dnsNames | contains(["agent-factory.agent-system.svc", "agent-factory.agent-system.svc.cluster.local"])' "the Certificate names the factory Service"
ykind Certificate '(.spec.issuerRef.name == "openbao" and .spec.issuerRef.kind == "ClusterIssuer")' "the Certificate's issuer is api.tls.issuerRef"
ykind Deployment "$(vol api-tls).secret | (.secretName == \"agent-factory-api-tls\" and .defaultMode == \"0440\")" "the API's pair, readable through fsGroup"
ykind Deployment "$(mnt api-tls) | (.mountPath == \"/etc/agent-factory-api-tls\" and .readOnly == true)" "the pair mounted read-only"
ykind ConfigMap '.data."config.yaml" | from_yaml | (.api.tls.certFile == "/etc/agent-factory-api-tls/tls.crt" and .api.tls.keyFile == "/etc/agent-factory-api-tls/tls.key")' "config.api.tls reads the mounted pair"
ykind ConfigMap '.data."config.yaml" | from_yaml | .repository == "Smana/cloud-native-ref"' "the rest of the config is still rendered verbatim"
ykind Service '.spec.ports[] | select(.port == 8082) | .name == "https"' "the API's Service port is named https"
out="$base"
# demo: no OIDC volume (no human tokens), and without perRun no Secret access in the runs namespace.
ykind Role 'select(.metadata.namespace == "agents") | [.rules[] | select(.resources[] == "secrets")] | length == 0' "default: no Secret rule in the runs namespace"
# H2 (HR11): the publisher's token is minted from the agents App: no projected token is mounted.
ynone 'select(.kind == "Deployment") | .spec.template.spec.volumes[] | select(.name == "octo-sts-token")' "no octo-sts token (v4 step 8, R3)"
# H3 (HR24): no git mirror cache by default; with hardening.gitCache.sizeLimit, an emptyDir of that
# limit at /var/cache/maku/git, named to the factory by MAKU_GIT_CACHE.
ynone 'select(.kind == "Deployment") | .spec.template.spec.volumes[] | select(.name == "git-cache")' "no git cache unless hardening.gitCache.sizeLimit"
ynone 'select(.kind == "Deployment") | .spec.template.spec.containers[0].env[] | select(.name == "MAKU_GIT_CACHE")' "no MAKU_GIT_CACHE unless hardening.gitCache.sizeLimit"
out="$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref \
  --set hardening.gitCache.sizeLimit=2Gi)"
ykind Deployment "$(vol git-cache).emptyDir.sizeLimit == \"2Gi\"" "the git mirror cache is an emptyDir of hardening.gitCache.sizeLimit"
ykind Deployment "$(mnt git-cache) | (.mountPath == \"/var/cache/maku/git\" and (.readOnly // false) == false)" "the git cache at /var/cache/maku/git, writable"
ykind Deployment "$ctr.env[] | select(.name == \"MAKU_GIT_CACHE\") | .value == \"/var/cache/maku/git\"" "MAKU_GIT_CACHE names the git cache"
out="$base"
demo="$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref --set demo=true)"
out="$demo"
ynone 'select(.kind == "Deployment") | .spec.template.spec.volumes[] | select(.name == "oidc")' "demo: no oidc volume"
ynone 'select(.kind == "Deployment") | .spec.template.spec.containers[0].volumeMounts[] | select(.name == "oidc")' "demo: no oidc mount"
ykind Deployment "$(vol broker-ca).secret.secretName == \"openbao-ca\"" "demo: the broker CA stays required"
# v4 step 8: no shared agent-git writer, so the demo without perRun touches no Secret.
ynone 'select(.kind == "Role") | .rules[] | select(.resources[] == "secrets")' "demo without perRun: no Secret access"
ynone 'select(.kind == "ClusterRole") | .rules[] | select(.resources[] == "secrets")' "demo: no cluster-wide Secret access"
ynone 'select(.kind == "Role" and .metadata.namespace == null) | .rules[] | select(.resources[] == "secrets")' "demo: no Secret access in the factory's own namespace"
out="$base"
# v4 step 8: runTokens.enabled writes per-run tokens only; the shared agent-git writer is removed.
out="$base"
ynone 'select(.kind == "ValidatingAdmissionPolicy" or .kind == "ValidatingAdmissionPolicyBinding")' "default: no run token policy"
# runTokens.perRun (v4 D10, plan PR3): create, patch, delete on Secrets with no get and no
# resourceNames, and the policy that bounds them, scoped to the runs namespace, always beside it
out="$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref \
  --set config.runs.group=maku.ogenki.io --set config.runs.namePrefix=maku-run- \
  --set runTokens.enabled=true --set apps.agents.existingSecret=agents-app --set runTokens.perRun=true)"
ykind Role 'select(.metadata.namespace == "agents") | (.rules | map(select(.resources | contains(["secrets"])))) | ((length == 1) and ((.[0].verbs | join(",")) == "create,patch,delete") and (.[0] | has("resourceNames") | not))' "perRun: Secrets create, patch, delete, unscoped, and nothing else"
ynone 'select(.kind == "Role") | .rules[] | select(.resources[] == "secrets") | .verbs[] | select(. == "get" or . == "list" or . == "watch" or . == "update")' "perRun: the factory never reads a Secret"
ykind ConfigMap '.data."config.yaml" | from_yaml | .runTokens | (.enabled == true and .perRun == true)' "perRun: the config says perRun"
ykind ValidatingAdmissionPolicy '((.spec.matchConditions[0].expression | contains("system:serviceaccount:agent-system:agent-factory")) and (.spec.variables[] | select(.name == "s") | .expression == "request.operation == '"'"'CREATE'"'"' ? object : oldObject") and (.spec.validations[0].expression | contains("^maku-run-[a-z2-7]{8}-git$")) and (.spec.validations[3].expression | (contains("request.operation != '"'"'UPDATE'"'"'") and contains("metadata.labels") and contains("metadata.ownerReferences"))))' "perRun: the policy validates oldObject on UPDATE and holds labels and ownerReferences immutable"
ykind ValidatingAdmissionPolicyBinding '(((.spec.validationActions | join(",")) == "Deny") and ((.spec.matchResources.namespaceSelector.matchExpressions[0].values | join(",")) == "agents"))' "perRun: the binding denies, in the runs namespace"
out="$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref \
  --set config.runs.group=maku.ogenki.io --set demo=true --set runTokens.perRun=true)"
ykind ConfigMap '.data."config.yaml" | from_yaml | .runTokens | (.perRun == true and (has("enabled") | not))' "demo perRun: the factory's App, perRun alone in the config"
ykind ValidatingAdmissionPolicy '.metadata.name == "maku-agent-system-run-token-secrets"' "demo perRun: the policy renders"
out="$base"
# refuse 'message' --set ...: the render must fail, naming message
refuse() {
  local want="$1" err; shift
  if err="$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref "$@" 2>&1 >/dev/null)"; then
    echo "FAIL: $* must not render" >&2; fail=1
  elif ! grep -qF -- "$want" <<<"$err"; then
    echo "FAIL: $* failed, but not with \"$want\": $err" >&2; fail=1
  fi
}
# Projects: off by default; config.projects and config.poll.projects pass through verbatim; under an
# umbrella global.projects.label is the factory's label, and the chart's own key wins; the schema
# refuses a label GitHub would not take.
fcfg() { yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | '"$1" -; }
prender() { helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref "$@"; }
[[ "$(fcfg '.projects // "off"' <<<"$out")" == "off" ]] || { echo "FAIL: projects are on by default" >&2; fail=1; }
[[ "$(prender --set config.projects.label=maku/project --set config.poll.projects=2m | fcfg '.projects.label + " " + .poll.projects')" == "maku/project 2m" ]] ||
  { echo "FAIL: config.projects.label and config.poll.projects are not rendered verbatim" >&2; fail=1; }
[[ "$(prender --set global.projects.label=maku/project | fcfg '.projects.label')" == "maku/project" ]] ||
  { echo "FAIL: global.projects.label does not set the factory's projects.label" >&2; fail=1; }
[[ "$(prender --set global.projects.label=maku/project --set config.projects.label=team/epic | fcfg '.projects.label')" == "team/epic" ]] ||
  { echo "FAIL: the chart's own config.projects.label does not win over global.projects.label" >&2; fail=1; }
refuse 'projects' --set config.projects.label="$(printf 'p%.0s' {1..51})"
refuse 'projects' --set config.projects.labels=maku/project
# apps (v4 D12): the Apps' Secrets. The factory App defaults to agent-factory-github.
render() { helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref "$@"; }
ykind Deployment "$(vol github).secret.secretName == \"agent-factory-github\"" "default: the factory App's Secret is agent-factory-github"
out="$(render --set apps.factory.existingSecret=factory-app)"
ykind Deployment "$(vol github).secret.secretName == \"factory-app\"" "apps.factory: names the factory App's Secret"
# The agents App: mounted at /etc/agent-factory-agents and named under github.agents*.
out="$(render --set config.runs.group=maku.ogenki.io --set runTokens.enabled=true --set runTokens.perRun=true --set apps.agents.existingSecret=x)"
ykind Deployment "$(vol agents).secret | (.secretName == \"x\" and .defaultMode == \"0440\")" "apps.agents: the agents App's Secret, 0440"
ykind Deployment "$(mnt agents) | (.mountPath == \"/etc/agent-factory-agents\" and .readOnly == true)" "apps.agents: mounted at /etc/agent-factory-agents"
ykind ConfigMap '.data."config.yaml" | from_yaml | .github | (.agentsAppIDFile == "/etc/agent-factory-agents/app_id" and .agentsKeyFile == "/etc/agent-factory-agents/private_key")' "apps.agents: the config reads the mounted App"
ykind ConfigMap '.data."config.yaml" | from_yaml | .runTokens | (.enabled == true and (has("appIDFile") | not))' "apps.agents: runTokens names no file pair"
# The merger folded into the factory App: no merger volume, the config's merger files are the factory's.
out="$(render --set apps.merger.mode=factory)"
ynone 'select(.kind == "Deployment") | .spec.template.spec.volumes[] | select(.name == "merger")' "apps.merger.mode factory: no merger volume"
ynone 'select(.kind == "Deployment") | .spec.template.spec.containers[0].volumeMounts[] | select(.name == "merger")' "apps.merger.mode factory: no merger mount"
ykind ConfigMap '.data."config.yaml" | from_yaml | .github | (.mergerAppIDFile == "/etc/agent-factory-github/app_id" and .mergerKeyFile == "/etc/agent-factory-github/private_key")' "apps.merger.mode factory: the merger signs with the factory App's files"
# v4 step 8 (D12): folded is the default.
out="$base"
ynone 'select(.kind == "Deployment") | .spec.template.spec.volumes[] | select(.name == "merger")' "default: the merger is folded: no merger volume"
ykind ConfigMap '.data."config.yaml" | from_yaml | .github | (.mergerAppIDFile == "/etc/agent-factory-github/app_id" and .mergerKeyFile == "/etc/agent-factory-github/private_key")' "default: the merger signs with the factory App's files"
# A separate merger App: its own optional key, where config.github.merger*File reads it.
out="$(render --set apps.merger.mode=separate)"
ykind Deployment "$(vol merger).secret | (.secretName == \"agent-factory-merger\" and .defaultMode == \"0440\" and .optional == true)" "separate: the merger key is optional (#57) and keeps its name"
ykind Deployment "$(mnt merger).mountPath == \"/etc/agent-factory-merger\"" "separate: the merger key (R16) where config.github.merger*File reads it"
out="$(render --set apps.merger.mode=separate --set apps.merger.existingSecret=merger-app)"
ykind Deployment "$(vol merger).secret.secretName == \"merger-app\"" "apps.merger.existingSecret: names the separate merger's Secret"
out="$base"
refuse 'apps.merger.mode factory and apps.merger.existingSecret' --set apps.merger.mode=factory --set apps.merger.existingSecret=m
# v4 step 8: the older App keys are removed. The schema refuses each naming its apps.* replacement,
# and so does the helper when the schema is skipped.
refuse 'removed in v4 step 8: set apps.factory.existingSecret' --set githubSecret=x
refuse 'removed in v4 step 8: set apps.merger.existingSecret' --set mergerSecret=x
refuse 'removed in v4 step 8: set apps.agents.existingSecret' --set runTokens.appSecret=x
refuse 'githubSecret was removed in v4 step 8: set apps.factory.existingSecret' --skip-schema-validation --set githubSecret=x
refuse 'mergerSecret was removed in v4 step 8: set apps.merger.existingSecret' --skip-schema-validation --set mergerSecret=x
refuse 'runTokens.appSecret was removed in v4 step 8: set apps.agents.existingSecret' --skip-schema-validation --set runTokens.appSecret=x
# v4 step 8 (D8): the ZITADEL reader is refused by name, by the schema and, with it skipped, by the
# template; so is its config key.
refuse 'removed in v4 step 8: set config.api.access.links: broker' --set zitadelReaderSecret=x
refuse 'zitadelReaderSecret was removed in v4 step 8 (D8): set config.api.access.links: broker' --skip-schema-validation --set zitadelReaderSecret=x
refuse 'config.api.access.readerFile was removed in v4 step 8 (D8): set config.api.access.links: broker' --set config.api.access.readerFile=/r
# v4 step 8 (D5, D10, R3): the XR run kind and octo-sts are refused by name, by the schema and, with
# it skipped, by the template.
refuse "at '/hardening/publisher'" --set hardening.publisher.audience=octo-sts.dev
refuse 'hardening.publisher.audience was removed in v4 step 8' --skip-schema-validation --set hardening.publisher.audience=octo-sts.dev
refuse 'config.hardening.publisher.octoSTS was removed in v4 step 8' --set config.hardening.publisher.octoSTS.url=https://octo-sts.dev
refuse 'config.runs.group cloud.ogenki.io, cloud-native-ref'"'"'s Crossplane AgentRun, was removed in v4 step 8 (D5)' --set config.runs.group=cloud.ogenki.io
# Coordination is gone: a leftover block is refused by name, mode: off, an empty block and null included.
gone='config.coordination was removed: a project groups the issues of one feature across repositories. Remove the block (https://maku.build/docs/operate/upgrading/#coordination-removed)'
refuse "$gone" --set config.coordination.mode=plan
refuse "$gone" --set-json 'config.coordination={"mode":"off"}'
refuse "$gone" --set-json 'config.coordination={}'
refuse "$gone" --set-json 'config.coordination=null'
refuse 'config.github.agentsAppIDFile and apps.agents.existingSecret' --set apps.agents.existingSecret=x --set config.github.agentsAppIDFile=/a
refuse 'config.github.mergerAppIDFile and apps.merger.mode factory' --set apps.merger.mode=factory --set config.github.mergerAppIDFile=/a
refuse "value must be one of 'separate', 'factory'" --set apps.merger.mode=both
refuse "additional properties 'bogus' not allowed" --set runTokens.bogus=1
refuse 'runTokens.enabled needs apps.agents.existingSecret' --set runTokens.enabled=true
# Review of #510: one Secret is one App. The agents App never shares the factory's Secret (nor the
# merger's, the gate's bypass actor), and a separate merger never names the factory's.
refuse 'apps.agents.existingSecret names the factory App' --set apps.agents.existingSecret=agent-factory-github
refuse 'apps.agents.existingSecret names the factory App' --set apps.factory.existingSecret=f --set apps.agents.existingSecret=f
refuse 'apps.agents.existingSecret names the merger App' --set apps.merger.mode=separate --set apps.agents.existingSecret=m --set apps.merger.existingSecret=m
refuse 'apps.merger.existingSecret names the factory App' --set apps.merger.mode=separate --set apps.merger.existingSecret=agent-factory-github
refuse 'demo: apps.agents.existingSecret needs runTokens.enabled' --set demo=true --set apps.agents.existingSecret=x
refuse 'runTokens.perRun needs runTokens.enabled' --set runTokens.perRun=true
refuse 'config.runTokens and runTokens.enabled' --set runTokens.enabled=true --set runTokens.perRun=true --set apps.agents.existingSecret=a --set config.runTokens.enabled=true
refuse 'runTokens.enabled needs runTokens.perRun: the shared agent-git writer was removed in v4 step 8' --set runTokens.enabled=true --set apps.agents.existingSecret=a
refuse 'api.tls.issuerRef.name needs api.tls.secretName' --set api.tls.issuerRef.name=openbao
refuse 'config.api.tls and api.tls.secretName' --set api.tls.secretName=agent-factory-api-tls --set config.api.tls.certFile=/c
# H-5: config.runs moves the Role and its binding; nothing stays behind in agents.
out=$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref \
  --set config.runs.group=maku.ogenki.io --set config.runs.namespace=runs2)
ykind Role 'select(.metadata.namespace == "runs2") | .rules[] | select(.resources[] == "agentruns") | .apiGroups[0] == "maku.ogenki.io"' "H-5: the AgentRun Role takes config.runs.group"
ykind RoleBinding 'select(.metadata.namespace == "runs2") | (.roleRef.name == "agent-factory" and .subjects[0].namespace == "agent-system")' "H-5: the AgentRun RoleBinding sits in config.runs.namespace"
ynone 'select(.metadata.namespace == "agents")' "H-5: nothing left in agents once config.runs.namespace moves the runs"
# GW10: config.runs.gatewayIdentity reaches the factory's config as written, and moves nothing.
gi=$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref \
  --set config.runs.group=maku.ogenki.io --set config.runs.namespace=runs2 --set config.runs.gatewayIdentity=true)
[[ "$(yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | .runs.gatewayIdentity' - <<<"$gi")" == true ]] ||
  { echo "FAIL: config.runs.gatewayIdentity does not reach the factory's config" >&2; fail=1; }
diff <(grep -v -e gatewayIdentity -e checksum/config <<<"$gi") <(grep -v -e gatewayIdentity -e checksum/config <<<"$out") >/dev/null ||
  { echo "FAIL: config.runs.gatewayIdentity changes another object" >&2; fail=1; }
for bad in "" "v0.0.0" "latest"; do
  if helm template agent-factory . --namespace agent-system --set image.tag="$bad" >/dev/null 2>&1; then
    echo "FAIL: image.tag '$bad' must not render: only <version>@sha256:<digest>" >&2; fail=1
  fi
done
# e2e.unpinnedImages accepts a bare tag and never pulls
# v4 D8: the api block's identity keys reach the config as written; the oidc volume already carries
# the client ids they read (clientIDFiles), so nothing new is mounted.
out=$(helm template agent-factory . --namespace agent-system --set image.tag=v0.0.0@sha256:0000 --set config.api.preset=generic \
  --set config.api.tokenUse=id --set config.api.rolesClaim=/realm_access/roles --set config.api.humanJWKS=)
ykind ConfigMap '.data."config.yaml" | from_yaml | .api | (.preset == "generic" and .tokenUse == "id" and .rolesClaim == "/realm_access/roles")' "config.api's identity keys render verbatim"
ykind Deployment "$(vol oidc).secret.secretName == \"agent-factory-oidc\"" "the generic preset reads the same client ids volume"
# v4 D24: the exposure check's read of the namespace's routes, granted only with preflight.enabled,
# which is on by default since v4 step 8.
out=$(helm template agent-factory . --namespace agent-system --set image.tag=v0.0.0@sha256:0000 --set preflight.enabled=false)
ynone 'select(.kind == "Role" and .metadata.name == "agent-factory") | .rules[] | select(.resources[0] == "httproutes" or .resources[0] == "ingresses")' "no preflight, no route grant"
ynone 'select(.kind == "Deployment") | .spec.template.spec.containers[].env[] | select(.name == "MAKU_PREFLIGHT")' "no preflight, no /preflight on the factory's ops port"
out=$(helm template agent-factory . --namespace agent-system --set image.tag=v0.0.0@sha256:0000)
ykind Role 'select(.metadata.name == "agent-factory" and .metadata.namespace == null) | (.rules | map(select(.resources[0] == "httproutes" or .resources[0] == "ingresses") | (.resources | join(",")) + "=" + (.verbs | join(","))) | join(" ")) == "httproutes,grpcroutes,tlsroutes=get,list ingresses=get,list"' "preflight.enabled grants get and list on the routes and Ingresses, nothing more"
ykind Deployment '(.spec.template.spec.containers[0].env | map(select(.name == "MAKU_PREFLIGHT") | .value) | join(",")) == "true"' "preflight.enabled serves /preflight on the factory's ops port"
out=$(helm template agent-factory . --namespace agent-system --set image.tag=e2e --set e2e.unpinnedImages=true)
ykind Deployment "$ctr.image == \"ghcr.io/smana/maku-factory:e2e\"" "e2e.unpinnedImages: a bare tag renders"
ykind Deployment "$ctr.imagePullPolicy == \"Never\"" "e2e.unpinnedImages: imagePullPolicy Never"
# WR11: custom role briefs render a ConfigMap projected under /etc/agent-factory/config/roles/, and
# leave the default configMap volume untouched when roleBriefs is empty.
out="$base"
ynone 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-role-briefs")' "no role briefs ConfigMap by default"
ykind Deployment "$(vol config).configMap.name == \"agent-factory-config\"" "default config volume stays plain configMap"
out=$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref \
  --set-string 'roleBriefs.security-reviewer\.md=Check auth boundaries.')
ykind ConfigMap 'select(.metadata.name == "agent-factory-role-briefs") | .data."security-reviewer.md" == "Check auth boundaries.\n"' "roleBriefs renders agent-factory-role-briefs ConfigMap"
ykind Deployment "$(vol config).projected.sources[1].configMap.name == \"agent-factory-role-briefs\"" "roleBriefs projects into the config volume"
ykind Deployment "$(vol config).projected.sources[1].configMap.items[0].path == \"roles/security-reviewer.md\"" "roleBriefs projects under roles/"
# D33: the apiserver reviews system tokens only under config.api.systemIssuerMode tokenreview.
out="$base"
ynone 'select(.kind == "ClusterRoleBinding" and .roleRef.name == "system:auth-delegator")' "no token review grant by default"
out=$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref \
  --set config.api.systemIssuerMode=tokenreview \
  --set-json 'config.api.systemPrincipals={"system:serviceaccount:maku:room-broker":"system:broker"}')
ykind ClusterRoleBinding 'select(.roleRef.name == "system:auth-delegator") | ((.subjects[0].name == "agent-factory") and (.subjects[0].namespace == "agent-system"))' "systemIssuerMode tokenreview binds system:auth-delegator to the factory"
# Plan 4's skill scan: off by default, nothing of it renders.
out="$base"
ynone 'select(.metadata.name == "maku-skill-scan-deny" or .metadata.name == "agent-factory-skill-scan" or .metadata.name == "maku-skill-scan" or .metadata.name == "maku-agent-system-skill-scan-jobs")' "skillScan off: no deny policy, scan Role, scan ServiceAccount or admission policy"
scan_image="ghcr.io/smana/maku-skillspector@sha256:$(printf '0%.0s' {1..64})"
scan_role() {
  ykind Role "select(.metadata.name == \"agent-factory-skill-scan\") | (.metadata.namespace == \"$1\" and (.rules | map((.apiGroups | join(\",\")) + \"/\" + (.resources | join(\",\")) + \"=\" + (.verbs | join(\",\")) + \"@\" + ((.resourceNames // []) | join(\",\"))) | join(\" \")) == \"$2\")" "$3"
}
out=$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.skillScan.enabled=true \
  --set config.skillScan.image="$scan_image")
ykind CiliumNetworkPolicy 'select(.metadata.name == "maku-skill-scan-deny") | (.metadata.namespace == "agent-system" and (.spec.endpointSelector.matchExpressions | length == 1) and .spec.endpointSelector.matchExpressions[0].key == "maku.ogenki.io/skill-scan" and .spec.endpointSelector.matchExpressions[0].operator == "Exists" and (.spec | keys | join(",")) == "endpointSelector,ingressDeny,egressDeny" and (.spec.ingressDeny | to_json(0)) == "[{\"fromEntities\":[\"all\"]}]" and (.spec.egressDeny | to_json(0)) == "[{\"toEntities\":[\"all\"]}]")' "skillScan: the deny policy selects every scan pod and denies all ingress and egress, with no allow section"
ynone 'select(.kind == "NetworkPolicy")' "skillScan cilium: no Kubernetes NetworkPolicy"
scan_role agent-system "batch/jobs=create,get,delete@ /pods=list@ /pods/log=get@ cilium.io/ciliumnetworkpolicies=get@maku-skill-scan-deny" "skillScan: the scan Role grants Jobs, the pod's log and the deny policy by name, nothing more"
ykind RoleBinding 'select(.metadata.name == "agent-factory-skill-scan") | (.roleRef.name == "agent-factory-skill-scan" and (.subjects | to_json(0)) == "[{\"kind\":\"ServiceAccount\",\"name\":\"agent-factory\",\"namespace\":\"agent-system\"}]")' "skillScan: the scan Role is the factory's"
ykind ServiceAccount 'select(.metadata.name == "maku-skill-scan") | (.automountServiceAccountToken == false and .metadata.namespace == "agent-system")' "skillScan: the scan ServiceAccount mounts no token"
ynone 'select(.kind == "RoleBinding" or .kind == "ClusterRoleBinding") | .subjects[] | select(.name == "maku-skill-scan")' "skillScan: nothing binds the scan ServiceAccount"
ykind ValidatingAdmissionPolicy 'select(.metadata.name == "maku-agent-system-skill-scan-jobs") | ((.spec.matchConditions[0].expression | contains("system:serviceaccount:agent-system:agent-factory")) and (.spec.validations | map(.expression) | join(" ") | (contains("^skill-scan-[0-9a-f]{32}$") and contains("maku.ogenki.io/skill-scan") and contains("maku-skill-scan") and contains("automountServiceAccountToken == false") and contains("@sha256:[0-9a-f]{64}") and contains("runAsNonRoot") and contains("allowPrivilegeEscalation") and contains("readOnlyRootFilesystem") and contains("v.emptyDir") and contains("v.configMap"))))' "skillScan: the admission policy bounds scan Jobs to skillscan.Build's hardened shape"
ykind ValidatingAdmissionPolicyBinding 'select(.metadata.name == "maku-agent-system-skill-scan-jobs") | ((.spec.policyName == "maku-agent-system-skill-scan-jobs") and ((.spec.validationActions | join(",")) == "Deny") and ((.spec.matchResources.namespaceSelector.matchExpressions[0].values | join(",")) == "agent-system"))' "skillScan: the admission binding denies in the scan namespace"
ykind ConfigMap "select(.metadata.name == \"agent-factory-config\") | .data.\"config.yaml\" | from_yaml | .skillScan.image == \"$scan_image\"" "skillScan: the config carries the digest"
out=$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.skillScan.enabled=true \
  --set config.skillScan.image="$scan_image" --set config.skillScan.isolation=networkpolicy --set config.skillScan.namespace=scans \
  --set config.skillScan.serviceAccount=scanner)
ykind NetworkPolicy 'select(.metadata.name == "maku-skill-scan-deny") | (.metadata.namespace == "scans" and (.spec.podSelector.matchExpressions | to_json(0)) == "[{\"key\":\"maku.ogenki.io/skill-scan\",\"operator\":\"Exists\"}]" and (.spec.policyTypes | join(",")) == "Ingress,Egress" and (.spec | has("ingress") | not) and (.spec | has("egress") | not))' "skillScan networkpolicy: a deny-all NetworkPolicy on every scan pod"
ynone 'select(.kind == "CiliumNetworkPolicy")' "skillScan networkpolicy: no CiliumNetworkPolicy"
scan_role scans "batch/jobs=create,get,delete@ /pods=list@ /pods/log=get@ networking.k8s.io/networkpolicies=get@maku-skill-scan-deny /configmaps=create,delete@" "skillScan in another namespace: the scan Role reads the NetworkPolicy and writes the input ConfigMaps"
ykind ServiceAccount 'select(.metadata.name == "scanner") | (.automountServiceAccountToken == false and .metadata.namespace == "scans")' "skillScan: the configured ServiceAccount, in the scan namespace"
ykind ValidatingAdmissionPolicy 'select(.metadata.name == "maku-agent-system-skill-scan-jobs") | (.spec.validations | map(.expression) | join(" ") | contains("serviceAccountName == '"'"'scanner'"'"'"))' "skillScan: the admission policy pins the configured ServiceAccount"
ykind ValidatingAdmissionPolicyBinding 'select(.metadata.name == "maku-agent-system-skill-scan-jobs") | ((.spec.matchResources.namespaceSelector.matchExpressions[0].values | join(",")) == "scans")' "skillScan: the admission binding follows config.skillScan.namespace"
for bad in "ghcr.io/smana/maku-skillspector:latest" "ghcr.io/smana/maku-skillspector@sha256:abc"; do
  if helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.skillScan.enabled=true \
    --set config.skillScan.image="$bad" >/dev/null 2>&1; then
    echo "FAIL: config.skillScan.image '$bad' must not render: only name@sha256:<64 hex>" >&2; fail=1
  fi
done
# Substrate CredentialProvider (:8083): off by default, zero diff on existing manifests.
out="$base"
ynone 'select(.kind == "Deployment") | .spec.template.spec.containers[0].ports[] | select(.containerPort == 8083)' "credProvider off: no port 8083"
ynone 'select(.kind == "Service") | .spec.ports[] | select(.port == 8083)' "credProvider off: no Service port 8083"
ynone 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | .credProvider | select(. != null)' "credProvider off: no config.credProvider"
ynone 'select(.kind == "Deployment") | .spec.template.spec.volumes[] | select(.name == "cred-tls" or .name == "cred-client-ca")' "credProvider off: no cred volumes"
ynone 'select(.kind == "NetworkPolicy" and .metadata.name == "agent-factory-credprovider")' "credProvider off: no credprovider NetworkPolicy"
out="$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref \
  --set credProvider.enabled=true \
  --set credProvider.tls.secretName=factory-cred-tls \
  --set credProvider.tls.issuerRef.name=openbao \
  --set credProvider.clientCA.configMapName=substrate-ca \
  --set 'credProvider.allowedSPIFFEIDs[0]=spiffe://cluster.local/ns/ate-system/sa/atenet-egress')"
ykind Deployment "$ctr.ports[] | select(.name == \"credprovider\") | .containerPort == 8083" "credProvider on: containerPort 8083"
ykind Service '.spec.ports[] | select(.name == "credprovider") | (.port == 8083 and .targetPort == "credprovider")' "credProvider on: Service port 8083"
ykind Deployment "$(vol cred-tls).secret | (.secretName == \"factory-cred-tls\" and .defaultMode == \"0440\")" "credProvider on: TLS Secret mounted 0440"
ykind Deployment "$(mnt cred-tls) | (.mountPath == \"/etc/agent-factory-cred-tls\" and .readOnly == true)" "credProvider on: TLS pair read-only"
ykind Deployment "$(vol cred-client-ca).configMap.name == \"substrate-ca\"" "credProvider on: client CA ConfigMap"
ykind Deployment "$(mnt cred-client-ca) | (.mountPath == \"/etc/agent-factory-cred-ca\" and .readOnly == true)" "credProvider on: client CA read-only"
ykind ConfigMap 'select(.metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | .credProvider | (.listen == ":8083" and .tls.certFile == "/etc/agent-factory-cred-tls/tls.crt" and .tls.keyFile == "/etc/agent-factory-cred-tls/tls.key" and .clientCAFile == "/etc/agent-factory-cred-ca/ca.crt" and .allowedSPIFFEIDs[0] == "spiffe://cluster.local/ns/ate-system/sa/atenet-egress" and .providerName == "maku-github" and .actorTrustDomain == "substrate-actor.local")' "credProvider on: config.credProvider rendered"
ykind Certificate 'select(.metadata.name == "agent-factory-cred-tls") | (.spec.secretName == "factory-cred-tls" and .spec.issuerRef.name == "openbao")' "credProvider on: Certificate rendered when issuerRef.name set"
ykind NetworkPolicy 'select(.metadata.name == "agent-factory-credprovider") | (.spec.ingress[0].from[0].namespaceSelector.matchLabels."kubernetes.io/metadata.name" == "ate-system" and .spec.ingress[0].from[0].podSelector.matchLabels."app.kubernetes.io/name" == "atenet-egress" and .spec.ingress[0].ports[0].port == 8083)' "credProvider on: NetworkPolicy restricts :8083 to atenet-egress"
refuse 'credProvider.enabled needs credProvider.tls.secretName' --set credProvider.enabled=true --set credProvider.clientCA.configMapName=substrate-ca --set 'credProvider.allowedSPIFFEIDs[0]=spiffe://cluster.local/ns/ate-system/sa/atenet-egress'
refuse 'credProvider.enabled needs credProvider.clientCA.configMapName' --set credProvider.enabled=true --set credProvider.tls.secretName=factory-cred-tls --set 'credProvider.allowedSPIFFEIDs[0]=spiffe://cluster.local/ns/ate-system/sa/atenet-egress'
refuse 'credProvider.enabled needs credProvider.allowedSPIFFEIDs' --set credProvider.enabled=true --set credProvider.tls.secretName=factory-cred-tls --set credProvider.clientCA.configMapName=substrate-ca
# Isolated cloud capability server (:8444): off by default, defaults mounted paths when on.
out="$base"
ynone 'select(.kind == "Deployment") | .spec.template.spec.containers[0].ports[] | select(.containerPort == 8444)' "capabilityServer off: no port 8444"
ynone 'select(.kind == "Service") | .spec.ports[] | select(.port == 8444)' "capabilityServer off: no Service port 8444"
ynone 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | .capabilityServer | select(. != null)' "capabilityServer off: no config.capabilityServer"
ynone 'select(.kind == "Deployment") | .spec.template.spec.volumes[] | select(.name == "cap-tls" or .name == "cap-client-ca" or .name == "cap-client-cert" or .name == "cap-preview-key")' "capabilityServer off: no cap volumes"
ynone 'select(.kind == "NetworkPolicy" and .metadata.name == "agent-factory-capabilities")' "capabilityServer off: no capabilities NetworkPolicy"
out="$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref \
  --set capabilityServer.enabled=true \
  --set capabilityServer.tls.secretName=factory-cap-tls \
  --set capabilityServer.clientCA.configMapName=cap-provider-ca \
  --set capabilityServer.clientCert.secretName=factory-cap-client \
  --set capabilityServer.previewKey.secretName=factory-cap-preview)"
ykind Deployment "$ctr.ports[] | select(.name == \"capabilities\") | .containerPort == 8444" "capabilityServer on: containerPort 8444"
ykind Service '.spec.ports[] | select(.name == "capabilities") | (.port == 8444 and .targetPort == "capabilities")' "capabilityServer on: Service port 8444"
ykind ConfigMap 'select(.metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | .capabilityServer | (.listen == ":8444" and .tls.certFile == "/etc/agent-factory-cap-tls/tls.crt" and .tls.keyFile == "/etc/agent-factory-cap-tls/tls.key" and .clientCAFile == "/etc/agent-factory-cap-ca/ca.crt" and .providerCAFile == "/etc/agent-factory-cap-ca/ca.crt" and .clientCertFile == "/etc/agent-factory-cap-client/tls.crt" and .clientKeyFile == "/etc/agent-factory-cap-client/tls.key" and .previewKeyFile == "/etc/agent-factory-cap-preview/hmac.key")' "capabilityServer on: config.capabilityServer defaults to mounted paths"
ykind NetworkPolicy 'select(.metadata.name == "agent-factory-capabilities") | (.spec.podSelector.matchLabels."app.kubernetes.io/name" == "agent-factory" and .spec.ingress[0].ports[0].port == 8444)' "capabilityServer on: NetworkPolicy restricts :8444"
out="$(helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref \
  --set capabilityServer.enabled=true \
  --set capabilityServer.tls.secretName=factory-cap-tls \
  --set capabilityServer.clientCA.configMapName=cap-provider-ca \
  --set capabilityServer.clientCert.secretName=factory-cap-client \
  --set capabilityServer.previewKey.secretName=factory-cap-preview \
  --set config.capabilityServer.listen=:9444 \
  --set config.capabilityServer.providerCAFile=/etc/custom/provider-ca.crt)"
ykind ConfigMap 'select(.metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | .capabilityServer | (.listen == ":9444" and .providerCAFile == "/etc/custom/provider-ca.crt" and .clientCAFile == "/etc/agent-factory-cap-ca/ca.crt" and .tls.certFile == "/etc/agent-factory-cap-tls/tls.crt" and .clientCertFile == "/etc/agent-factory-cap-client/tls.crt" and .previewKeyFile == "/etc/agent-factory-cap-preview/hmac.key")' "capabilityServer on: explicit config overrides win while unset fields default"
[ "$fail" -eq 0 ] && echo PASS
exit "$fail"
