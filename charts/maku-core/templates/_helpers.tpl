{{/* Labels of one component: `ap.labelsFor` takes (dict "root" . "name" "run-controller"); `ap.labels` is the broker's. */}}
{{- define "ap.labelsFor" -}}
app.kubernetes.io/name: {{ .name }}
app.kubernetes.io/part-of: maku
app.kubernetes.io/version: {{ .root.Chart.AppVersion | quote }}
{{- end -}}

{{- define "ap.labels" -}}
{{- include "ap.labelsFor" (dict "root" . "name" "room-broker") -}}
{{- end -}}

{{/* The image by digest: a bare tag can move under a running broker. e2e.unpinnedImages lifts it for kind-loaded images. */}}
{{- define "ap.image" -}}
{{- $tag := required "image.tag is <version>@sha256:<digest>" .image.tag -}}
{{- if and (not .root.Values.e2e.unpinnedImages) (not (regexMatch "^[A-Za-z0-9_.-]+@sha256:[0-9a-f]+$" $tag)) -}}
{{- fail "image.tag is <version>@sha256:<digest>, never a bare tag" -}}
{{- end -}}
{{ .image.repository }}:{{ $tag }}
{{- end -}}

{{/* A kind-loaded image is not in any registry: never pull it. */}}
{{- define "ap.pullPolicy" -}}
{{- if .Values.e2e.unpinnedImages }}imagePullPolicy: Never{{ end -}}
{{- end -}}

{{/* The run issuer's subject pattern, from `runs` alone (3a I2). */}}
{{- define "ap.runSubPattern" -}}
{{- printf "^system:serviceaccount:%s:%s([a-z2-7]{8})$" .Values.runs.namespace .Values.runs.namePrefix -}}
{{- end -}}

{{- define "ap.local" -}}
{{- if eq (.Values.broker.human.mode | default "oidc") "local" }}true{{ end -}}
{{- end -}}

{{- define "ap.containerSecurityContext" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities: {drop: [ALL]}
{{- end -}}

{{/* The run pod's sandbox, resolved from sandbox.*, as JSON: {"class": <RuntimeClass name, "" for
none>, "allowUnsandboxed": <bool>} (the run-controller's config keys). Read it with
`include "ap.sandbox" . | fromJson`. The run-controller's older keys are removed (v4 step 8): the
schema refuses them, and so does this helper under --skip-schema-validation. */}}
{{- define "ap.sandbox" -}}
{{- $s := .Values.sandbox | default dict -}}
{{- $c := .Values.runController -}}
{{- if hasKey $c "runtimeClassName" -}}
{{- fail "runController.runtimeClassName was removed in v4 step 8: set sandbox.runtimeClassName (https://maku.build/docs/operate/upgrading/#the-run-paths-old-keys)" -}}
{{- end -}}
{{- if hasKey $c "allowUnsandboxed" -}}
{{- fail "runController.allowUnsandboxed was removed in v4 step 8: set sandbox.unsafeAllowRunc (https://maku.build/docs/operate/upgrading/#the-run-paths-old-keys)" -}}
{{- end -}}
{{- if and $s.unsafeAllowRunc $s.runtimeClassName -}}
{{- fail "sandbox.unsafeAllowRunc and sandbox.runtimeClassName: choose one (unsafeAllowRunc needs sandbox.runtimeClassName \"\", whose default is gvisor)" -}}
{{- end -}}
{{- $class := "" -}}
{{- if not $s.unsafeAllowRunc -}}
{{- $class = $s.runtimeClassName | default "" -}}
{{- end -}}
{{- dict "class" $class "allowUnsandboxed" ($s.unsafeAllowRunc | default false) | toJson -}}
{{- end -}}

{{/* The laptop's one PAT (v4 step 8, Q14), as JSON {"name": runController.gitSecret, "" for none}:
demo-only. The removed shared-token keys fail here, as the schema refuses them, so a render under
--skip-schema-validation names their replacement too. */}}
{{- define "ap.gitSecret" -}}
{{- $c := .Values.runController -}}
{{- if hasKey $c "gitTokens" -}}
{{- fail "runController.gitTokens was removed in v4 step 8: each run mounts its own token; a laptop's PAT is runController.gitSecret with demoValues (https://maku.build/docs/operate/upgrading/#the-shared-git-token)" -}}
{{- end -}}
{{- if hasKey $c "gitReadSecret" -}}
{{- fail "runController.gitReadSecret was removed in v4 step 8: each run mounts its own token, minted for its role (https://maku.build/docs/operate/upgrading/#the-shared-git-token)" -}}
{{- end -}}
{{- if hasKey $c "unsafeSharedGitToken" -}}
{{- fail "runController.unsafeSharedGitToken was removed in v4 step 8: a laptop's PAT is runController.gitSecret with demoValues (https://maku.build/docs/operate/upgrading/#the-shared-git-token)" -}}
{{- end -}}
{{- if and $c.gitSecret (not .Values.demoValues) -}}
{{- fail "runController.gitSecret is demo-only (v4 step 8): every role would share one PAT, so a reviewer could push. Leave it empty, and each run mounts its own token from maku-factory's runTokens.perRun; or set demoValues: true for a demo (values-quickstart.yaml); https://maku.build/docs/operate/upgrading/#the-shared-git-token" -}}
{{- end -}}
{{- dict "name" ($c.gitSecret | default "") | toJson -}}
{{- end -}}

{{/* The install's unsafe settings (v4 D18, plan PR9), as a JSON list of the broker's bounded codes
(config.Unsafe*): read it with `include "ap.unsafe" . | fromJsonArray`. Only the run-controller's
settings count, so an install without it (the XR) lists none and renders as before. */}}
{{- define "ap.unsafe" -}}
{{- $codes := list -}}
{{- if .Values.runController.enabled -}}
{{- $sb := include "ap.sandbox" . | fromJson -}}
{{- if and (not $sb.class) $sb.allowUnsandboxed -}}{{- $codes = append $codes "unsafe_allow_runc" -}}{{- end -}}
{{- if eq (include "ap.netMode" .) "none" -}}{{- $codes = append $codes "network_policy_none" -}}{{- end -}}
{{- if (include "ap.gitSecret" . | fromJson).name -}}{{- $codes = append $codes "shared_git_token" -}}{{- end -}}
{{- if not (include "ap.runModelGateway" . | fromJson) -}}{{- $codes = append $codes "model_key_in_sandbox" -}}{{- end -}}
{{- $rm := .Values.runController.runtimeMode | default "pod" -}}
{{- if and (eq $rm "substrate") (has ((.Values.runController.substrate | default dict).storageBackend | default "gcs") (list "s3" "rustfs")) -}}{{- $codes = append $codes "substrate_s3_shared_snapshot_role" -}}{{- end -}}
{{- end -}}
{{- if .Values.broker.database.singleReplica -}}{{- $codes = append $codes "db_single_replica" -}}{{- end -}}
{{- if .Values.broker.database.backupsOff -}}{{- $codes = append $codes "db_backups_off" -}}{{- end -}}
{{- $codes | toJson -}}
{{- end -}}

{{/* The network mode (v4 D6): networkPolicies.mode, kubernetes by default. The old
networkPolicies.enabled is removed (v4 step 8) and refused; kubernetes needs the run-controller,
whose proxy and per-run policies it is. */}}
{{- define "ap.netMode" -}}
{{- $np := .Values.networkPolicies | default dict -}}
{{- if hasKey $np "enabled" -}}
{{- fail "networkPolicies.enabled was removed in v4 step 8: set networkPolicies.mode (cilium, kubernetes or none; https://maku.build/docs/operate/upgrading/#the-run-paths-old-keys)" -}}
{{- end -}}
{{- $mode := $np.mode | default "kubernetes" -}}
{{- if not (has $mode (list "cilium" "kubernetes" "none")) -}}
{{- fail (printf "networkPolicies.mode %q is not cilium, kubernetes or none" $mode) -}}
{{- else if and (eq $mode "kubernetes") (not .Values.runController.enabled) -}}
{{- fail "networkPolicies.mode kubernetes needs runController.enabled: the egress proxy and the per-run NetworkPolicies are the run-controller's" -}}
{{- else if and (eq $mode "kubernetes") (not .Values.runPodPolicy.enabled) -}}
{{- fail "networkPolicies.mode kubernetes needs runPodPolicy.enabled: the egress proxy trusts a run pod's maku.ogenki.io/egress annotation because the run-pod policy alone lets the run-controller write it" -}}
{{- end -}}
{{- $mode -}}
{{- end -}}

{{/* The egress rules every kubernetes-mode component shares: DNS on 53, and the apiserver on
apiServerPorts, at apiServerCIDRs or any address. */}}
{{- define "ap.npDNSAndAPIServer" -}}
{{- $k := .Values.networkPolicies.kubernetes -}}
- to:
    - namespaceSelector:
        matchLabels: {kubernetes.io/metadata.name: {{ $k.dns.namespace }}}
      podSelector:
        matchLabels: {{- toYaml $k.dns.labels | nindent 10 }}
  ports: [{port: 53, protocol: UDP}, {port: 53, protocol: TCP}]
# The apiserver, after service translation (see apiServerPorts).
- {{- with $k.apiServerCIDRs }}
  to:
    {{- range . }}
    - ipBlock: {cidr: {{ . }}}
    {{- end }}
  {{- end }}
  ports:
    {{- range .Values.apiServerPorts }}
    - {port: {{ . }}, protocol: TCP}
    {{- end }}
{{- end -}}

{{/* The database egress of the broker and the retention job, in kubernetes mode: the PostgreSQL pods
by database.podLabels or podLabel, or database.egress.cidrs for a database outside the cluster. */}}
{{- define "ap.npDatabase" -}}
{{- $db := .Values.broker.database -}}
- to:
    {{- with dig "egress" "cidrs" (list) $db }}
    {{- range . }}
    - ipBlock: {cidr: {{ . | quote }}}
    {{- end }}
    {{- else }}
    - podSelector:
        {{- with $db.podLabels }}
        matchLabels: {{- toYaml . | nindent 10 }}
        {{- else }}
        matchExpressions:
          - {key: {{ $db.podLabel }}, operator: Exists}
        {{- end }}
    {{- end }}
  ports: [{port: 5432, protocol: TCP}]
{{- end -}}

{{/* The same, in cilium mode. */}}
{{- define "ap.cnpDatabase" -}}
{{- $db := .Values.broker.database -}}
{{- with dig "egress" "cidrs" (list) $db -}}
- toCIDR:
    {{- range . }}
    - {{ . | quote }}
    {{- end }}
{{- else -}}
- toEndpoints:
    - matchLabels:
        io.kubernetes.pod.namespace: {{ $.Release.Namespace }}
        {{- with $db.podLabels }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
      {{- if not $db.podLabels }}
      matchExpressions:
        - {key: {{ $db.podLabel }}, operator: Exists}
      {{- end }}
{{- end }}
  toPorts:
    - ports: [{port: "5432", protocol: TCP}]
{{- end -}}

{{/* The egress proxy's in-cluster URL, in kubernetes mode. */}}
{{- define "ap.egressProxyURL" -}}
{{- printf "http://egress-proxy.%s.svc.%s:3128" .Release.Namespace .Values.clusterDomain -}}
{{- end -}}

{{/* A misconfiguration is a helm error, not a crashloop. */}}
{{- define "ap.validate" -}}
{{- $b := .Values.broker -}}
{{- $_ := include "ap.sandbox" . -}}
{{- $_ = include "ap.netMode" . -}}
{{- if hasKey .Values "factory" -}}
{{- fail "factory: this chart has no factory: install charts/maku-factory on its own" -}}
{{- end -}}
{{- if hasKey $b "runtimeClassName" -}}
{{- fail "broker.runtimeClassName: the broker runs on the default runtime: kubectl port-forward cannot reach a runsc pod (install-anywhere spike, outcome 3)" -}}
{{- end -}}
{{- if and (eq ($b.human.mode | default "oidc") "local") $b.publicURL (not (regexMatch "^http://(localhost|127\\.0\\.0\\.1|\\[::1\\]):[0-9]{1,5}$" $b.publicURL)) -}}
{{- fail (printf "broker.publicURL %q in local mode: it is http://localhost:<the port you forward>" $b.publicURL) -}}
{{- end -}}
{{- if and (eq ($b.human.mode | default "oidc") "local") (dig "oidc" "existingSecret" "" $b) -}}
{{- fail "broker.oidc.existingSecret: mode local has no IdP, so no client id to mount" -}}
{{- end -}}
{{- if not (has ($b.human.mode | default "oidc") (list "oidc" "local")) -}}
{{- fail (printf "broker.human.mode %q is not oidc or local" $b.human.mode) -}}
{{- end -}}
{{- if not (has $b.runIssuer.mode (list "jwks" "tokenreview")) -}}
{{- fail (printf "broker.runIssuer.mode %q is not jwks or tokenreview" $b.runIssuer.mode) -}}
{{- end -}}
{{- $rtAuth := ($b.roomTools | default dict).auth | default "key" -}}
{{- if not (has $rtAuth (list "key" "tokenreview")) -}}
{{- fail (printf "broker.roomTools.auth %q is not key or tokenreview" $rtAuth) -}}
{{- end -}}
{{- if and (eq $rtAuth "tokenreview") (ne $b.runIssuer.mode "tokenreview") -}}
{{- fail "broker.roomTools.auth tokenreview needs broker.runIssuer.mode tokenreview: :8090 asks the apiserver through the run issuer, and maps the subject with its pattern" -}}
{{- end -}}
{{- if not .Values.apiServerPorts -}}
{{- fail "apiServerPorts is empty: every CiliumNetworkPolicy that reaches the apiserver would render no port" -}}
{{- end -}}
{{- if eq .Values.runs.group "cloud.ogenki.io" -}}
{{- fail "runs.group cloud.ogenki.io, cloud-native-ref's Crossplane AgentRun, was removed in v4 step 8 (D5): runs are the run-controller's, runs.group maku.ogenki.io (https://maku.build/docs/operate/upgrading/#the-xr-run-kind-and-octo-sts)" -}}
{{- else if ne .Values.runs.group "maku.ogenki.io" -}}
{{- fail (printf "runs.group %q: runs are the run-controller's AgentRuns, runs.group maku.ogenki.io (D5)" .Values.runs.group) -}}
{{- end -}}
{{- if and .Values.runController.enabled (eq ($b.tls.caSecretName | default "") $b.tls.secretName) -}}
{{- fail "broker.tls.caSecretName must not be broker.tls.secretName: the run controller needs ca.crt only, never the broker's tls.key" -}}
{{- end -}}
{{- if and .Values.runController.enabled (eq .Release.Namespace .Values.runs.namespace) -}}
{{- fail (printf "runs.namespace %q is the release namespace: with runController.enabled the controller could create a pod there that mounts the broker's tls.key; install into another namespace or set runs.namespace elsewhere" .Values.runs.namespace) -}}
{{- end -}}
{{- if not $b.tls.secretName -}}
{{- fail "broker.tls.secretName is required: the broker mounts its key pair from it" -}}
{{- end -}}
{{- $dsn := ne ($b.database.brokerSecret | default "") "" -}}
{{- range $b.extraEnv -}}{{- if eq .name "ROOMS_DATABASE_URL" -}}{{- $dsn = true -}}{{- end -}}{{- end -}}
{{- if not $dsn -}}
{{- fail "no database: set broker.database.brokerSecret, or ROOMS_DATABASE_URL in broker.extraEnv" -}}
{{- end -}}
{{- if and $b.factoryURL (hasPrefix "http://" $b.factoryURL) (not $b.factoryInsecure) -}}
{{- fail (printf "broker.factoryURL %q is http: the broker forwards human tokens to it; serve the factory chart's api.tls and use https, or set broker.factoryInsecure: true" $b.factoryURL) -}}
{{- end -}}
{{- $_ = include "ap.chat" . -}}
{{- end -}}

{{/* "true" when the broker serves :8090 and verifies the runs' own tokens there (roomTools.auth
tokenreview): the Service, the broker CNP and the run controller then open it to the runs. */}}
{{- define "ap.roomToolsTokenReview" -}}
{{- $rt := .Values.broker.roomTools | default dict -}}
{{- if and (ne (toString $rt.enabled) "false") (eq ($rt.auth | default "key") "tokenreview") -}}true{{- end -}}
{{- end -}}

{{/*
broker.roomTools.knowledge (EX11), as JSON: {} while url is unset, else {config, port, to}. config is
the broker's roomTools.knowledge block (every key but networkPolicy, with the defaults filled), port
networkPolicy.port, else the URL's (443 for https, 80 for http, unless it names one), and to the
peers the broker's egress opens on it. A policy matches the destination pod's port, after service
translation: a URL through a Service whose targetPort differs needs networkPolicy.port. In cilium
mode an entry of to is an endpoint selector, grouped under one toEndpoints rule, or a whole peer
(toFQDNs, toCIDR, toCIDRSet, toEntities, toEndpoints), rendered as its own rule: an external https
endpoint is a toFQDNs or toCIDR peer. A default-deny mode with no peer would refuse every call, so it
fails the render.
*/}}
{{- define "ap.knowledge" -}}
{{- $k := (.Values.broker.roomTools | default dict).knowledge | default dict -}}
{{- if $k.url -}}
{{- $u := urlParse $k.url -}}
{{- $port := ternary "443" "80" (eq $u.scheme "https") -}}
{{- if regexMatch ":[0-9]+$" $u.host }}{{ $port = regexFind "[0-9]+$" $u.host }}{{ end -}}
{{- with ($k.networkPolicy | default dict).port }}{{ $port = toString . }}{{ end -}}
{{- $to := ($k.networkPolicy | default dict).to | default list -}}
{{- range $i, $e := $to -}}
{{- if hasKey $e "toPorts" }}{{ fail (printf "broker.roomTools.knowledge.networkPolicy.to[%d] sets toPorts: the port is the URL's, or networkPolicy.port" $i) }}{{ end -}}
{{- end -}}
{{- if and (ne (include "ap.netMode" .) "none") (not $to) -}}
{{- fail (printf "broker.roomTools.knowledge.networkPolicy.to is empty: networkPolicies.mode %s denies the broker's egress to broker.roomTools.knowledge.url but to these peers" (include "ap.netMode" .)) -}}
{{- end -}}
{{- $cfg := dict "url" $k.url "tools" ($k.tools | default (list "kb_search" "kb_get")) "roles" ($k.roles | default (list "triager"))
      "timeout" ($k.timeout | default "10s") "maxBytes" (int ($k.maxBytes | default 65536)) -}}
{{- dict "config" $cfg "port" $port "to" $to | toJson -}}
{{- else -}}
{}
{{- end -}}
{{- end -}}

{{/*
broker.tracing, as JSON: {} when otlpEndpoint is unset, else {endpoint, port, to}. port is the
endpoint's, or networkPolicy.port; to the peers the broker's egress opens on it.
*/}}
{{- define "ap.brokerTracing" -}}
{{- $t := .Values.broker.tracing | default dict -}}
{{- $np := $t.networkPolicy | default dict -}}
{{- $to := $np.to | default list -}}
{{- if $t.otlpEndpoint -}}
{{- $port := regexFind "[0-9]+$" $t.otlpEndpoint -}}
{{- with $np.port }}{{ $port = toString . }}{{ end -}}
{{- range $i, $e := $to -}}
{{- if hasKey $e "toPorts" }}{{ fail (printf "broker.tracing.networkPolicy.to[%d] sets toPorts: the port is the endpoint's, or networkPolicy.port" $i) }}{{ end -}}
{{- end -}}
{{- if and (ne (include "ap.netMode" .) "none") (not $to) -}}
{{- fail (printf "broker.tracing.networkPolicy.to is empty: networkPolicies.mode %s denies the broker's egress to broker.tracing.otlpEndpoint but to these peers" (include "ap.netMode" .)) -}}
{{- end -}}
{{- dict "endpoint" $t.otlpEndpoint "port" $port "to" $to | toJson -}}
{{- else -}}
{{- if or $to $np.port -}}
{{- fail "broker.tracing.networkPolicy is set without broker.tracing.otlpEndpoint: set both, or neither" -}}
{{- end -}}
{}
{{- end -}}
{{- end -}}

{{/*
broker.modelGateway (plan v4 step 4, GW8), as JSON: {} when service is unset, else {service,
namespace, port, audiencePrefix, base, tokens}. base is the clients listener's URL, to which
/clients/<client>/v1 is appended; tokens the directory of the projected tokens, one file per client.
*/}}
{{- define "ap.modelGateway" -}}
{{- $g := .Values.broker.modelGateway | default dict -}}
{{- if $g.service -}}
{{- $ns := $g.namespace | default .Release.Namespace -}}
{{- dict "service" $g.service "namespace" $ns "port" (int $g.port) "audiencePrefix" $g.audiencePrefix
      "base" (printf "http://%s.%s.svc.%s:%d" $g.service $ns .Values.clusterDomain (int $g.port))
      "tokens" "/var/run/secrets/maku/model-gateway" | toJson -}}
{{- else -}}
{}
{{- end -}}
{{- end -}}

{{/* Repository lessons are gone: a leftover learning block is refused here, by name, since the broker's
strict config loader would only crash-loop on an unknown field. */}}
{{- define "ap.refuseLearning" -}}
{{- if and (hasKey .Values "learning") (not (kindIs "invalid" .Values.learning)) -}}
{{- fail "learning was removed: rules are lines of AGENTS.md (https://maku.build/docs/operate/upgrading/#lessons-removed)" -}}
{{- end -}}
{{- end -}}

{{/* Coordination is gone: a leftover broker.coordination, mode: off included, is refused here, by name:
the chart's schema takes unknown keys, so it would drop the block without a word. */}}
{{- define "ap.refuseCoordination" -}}
{{- $b := .Values.broker | default dict -}}
{{- if hasKey $b "coordination" -}}
{{- fail "broker.coordination was removed: a project groups the issues of one feature across repositories. Remove the block (https://maku.build/docs/operate/upgrading/#coordination-removed)" -}}
{{- end -}}
{{- end -}}

{{/* The human.slack* blocks human.chat replaced (#847): refused here, by name, since the broker's strict
config loader would only crash-loop on an unknown field. */}}
{{- define "ap.refuseSlackBlocks" -}}
{{- $h := .Values.broker.human | default dict -}}
{{- range $k := list "slackLink" "slackDecide" "slackStop" "slackRetry" "slackAnswer" "slackIntents" -}}
{{- if and (hasKey $h $k) (not (kindIs "invalid" (index $h $k))) -}}
{{- fail (printf "broker.human.%s was removed: use broker.chat (https://maku.build/docs/operate/upgrading/#old-slack-config)" $k) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
Consolidated chat config (v5 §7.1, broker.chat -> human.chat), as JSON:
  {"config": {...}, "signingMount": {"secret": ..., "key": ...} | {}, "classifierInternal": bool}.
Falls back to .Values.global.slack when global.slack.enabled is true; explicit broker.chat.* wins.
Enforces:
- signingSecret.existingSecret refused under socket, required under events;
- the removed broker.human.slack* blocks refused;
- broker.chat / broker.human.chat refused in mode local;
- broker.chat.intents.mode YAML 1.1 booleans normalized back to "on"/"off";
- broker.modelGateway populates intents.{url,apiKeyFile} and (when intents.internal.enabled)
  intents.{internalURL,internalAPIKeyFile} + classifier-internal projected token.
*/}}
{{- define "ap.chat" -}}
{{- $b := .Values.broker | default dict -}}
{{- $h := $b.human | default dict -}}
{{- $chat := $b.chat | default dict -}}
{{- $gslack := dict -}}
{{- if dig "slack" "enabled" false (.Values.global | default dict) -}}
{{- $gslack = .Values.global.slack -}}
{{- end -}}
{{- $ls := dig "providers" "slack" dict $chat -}}
{{- $li := $chat.intents | default dict -}}
{{- include "ap.refuseSlackBlocks" . -}}
{{- $humanChatSet := and (hasKey $h "chat") (not (kindIs "invalid" $h.chat)) (not (empty $h.chat)) -}}

{{- $slackEnabled := false -}}
{{- if not (kindIs "invalid" $ls.enabled) -}}
{{- $slackEnabled = $ls.enabled -}}
{{- else if $gslack -}}
{{- $slackEnabled = true -}}
{{- end -}}
{{- $principal := $ls.principal | default ($gslack.principal | default "") -}}
{{- $workspaceID := $ls.workspaceID | default ($gslack.workspaceID | default ($gslack.teamID | default "")) -}}
{{- $transport := $ls.transport | default ($gslack.transport | default "socket") -}}
{{- if not (has $transport (list "socket" "events")) -}}
{{- fail (printf "broker.chat.providers.slack.transport %q is not socket or events" $transport) -}}
{{- end -}}
{{- $lss := $ls.signingSecret | default dict -}}
{{- $gss := $gslack.signingSecret | default dict -}}
{{- $signingSecret := $lss.existingSecret | default ($gss.existingSecret | default "") -}}
{{- $signingKey := $lss.key | default ($gss.key | default "signing-secret") -}}
{{- if and (eq $transport "socket") $signingSecret -}}
{{- fail "broker.chat.providers.slack.signingSecret.existingSecret: refused under transport socket (Slack signs nothing in Socket Mode; set transport: events or remove signingSecret.existingSecret)" -}}
{{- end -}}
{{- if and $slackEnabled (eq $transport "events") (not $signingSecret) -}}
{{- fail "broker.chat.providers.slack.signingSecret.existingSecret: required under transport events (maku-broker verifies Slack's HMAC-SHA256 signature)" -}}
{{- end -}}
{{- $allowPrivateRepos := false -}}
{{- if not (kindIs "invalid" $ls.allowPrivateRepos) -}}
{{- $allowPrivateRepos = $ls.allowPrivateRepos -}}
{{- else if not (kindIs "invalid" $gslack.allowPrivateRepos) -}}
{{- $allowPrivateRepos = $gslack.allowPrivateRepos -}}
{{- end -}}
{{- $allowUnsignedDecisions := false -}}
{{- if not (kindIs "invalid" $ls.allowUnsignedDecisions) -}}
{{- $allowUnsignedDecisions = $ls.allowUnsignedDecisions -}}
{{- else if not (kindIs "invalid" $gslack.allowUnsignedDecisions) -}}
{{- $allowUnsignedDecisions = $gslack.allowUnsignedDecisions -}}
{{- end -}}
{{- $linkRepository := $ls.linkRepository | default ($gslack.linkRepository | default "") -}}

{{- $modeSet := false -}}
{{- $mode := "" -}}
{{- if kindIs "bool" $li.mode -}}
{{- $modeSet = true -}}
{{- $mode = ternary "on" "off" $li.mode -}}
{{- else if ne ($li.mode | default "") "" -}}
{{- $modeSet = true -}}
{{- $mode = toString $li.mode -}}
{{- end -}}
{{- $intentsInternalEnabled := dig "internal" "enabled" false $li -}}
{{- $hasMinConf := and (not (kindIs "invalid" $li.minConfidence)) (ne (float64 $li.minConfidence) 0.0) -}}
{{- $hasMaxChars := and (not (kindIs "invalid" $li.maxInputChars)) (ne (int $li.maxInputChars) 0) -}}
{{- $hasDaily := and (not (kindIs "invalid" $li.dailyCalls)) (ne (int $li.dailyCalls) 0) -}}
{{- $hasPerUser := and (not (kindIs "invalid" $li.perUserPerHour)) (ne (int $li.perUserPerHour) 0) -}}
{{- $hasRet := and (not (kindIs "invalid" $li.retentionDays)) (ne (int $li.retentionDays) 0) -}}
{{- $intentsActive := or ($li.enabled | default false) (ne ($li.url | default "") "") (ne ($li.apiKeyFile | default "") "")
  $intentsInternalEnabled (ne ($li.internalURL | default "") "") (ne ($li.internalAPIKeyFile | default "") "")
  $modeSet $hasMinConf (ne ($li.confirmTTL | default "") "") $hasMaxChars $hasDaily $hasPerUser $hasRet -}}

{{- $brokerChatActive := or $slackEnabled $intentsActive -}}
{{- if and $brokerChatActive $humanChatSet -}}
{{- fail "broker.chat and broker.human.chat: set one or the other, not both" -}}
{{- end -}}
{{- if and (eq ($h.mode | default "oidc") "local") (or $brokerChatActive $humanChatSet) -}}
{{- fail "broker.chat: mode local takes no chat (a chat provider requires mode oidc)" -}}
{{- end -}}

{{- $cfg := dict -}}
{{- $signingMount := dict -}}
{{- if $slackEnabled -}}
{{- $sp := dict "enabled" true "transport" $transport -}}
{{- if $principal }}{{ $_ := set $sp "principal" $principal }}{{ end -}}
{{- if $workspaceID }}{{ $_ := set $sp "workspaceID" $workspaceID }}{{ end -}}
{{- if eq $transport "events" -}}
{{- $_ := set $sp "signingSecretFile" (printf "/etc/room-broker/chat-slack/%s" $signingKey) -}}
{{- $signingMount = dict "secret" $signingSecret "key" $signingKey -}}
{{- end -}}
{{- if $allowPrivateRepos }}{{ $_ := set $sp "allowPrivateRepos" true }}{{ end -}}
{{- if $allowUnsignedDecisions }}{{ $_ := set $sp "allowUnsignedDecisions" true }}{{ end -}}
{{- if $linkRepository }}{{ $_ := set $sp "linkRepository" $linkRepository }}{{ end -}}
{{- $_ := set $cfg "providers" (dict "slack" $sp) -}}
{{- end -}}

{{- $classifierInternal := false -}}
{{- if $intentsActive -}}
{{- $ic := dict -}}
{{- if $li.url }}{{ $_ := set $ic "url" $li.url }}{{ end -}}
{{- if $li.apiKeyFile }}{{ $_ := set $ic "apiKeyFile" $li.apiKeyFile }}{{ end -}}
{{- if $li.internalURL }}{{ $_ := set $ic "internalURL" $li.internalURL }}{{ end -}}
{{- if $li.internalAPIKeyFile }}{{ $_ := set $ic "internalAPIKeyFile" $li.internalAPIKeyFile }}{{ end -}}
{{- if $modeSet }}{{ $_ := set $ic "mode" $mode }}{{ end -}}
{{- if $hasMinConf }}{{ $_ := set $ic "minConfidence" $li.minConfidence }}{{ end -}}
{{- if $li.confirmTTL }}{{ $_ := set $ic "confirmTTL" $li.confirmTTL }}{{ end -}}
{{- if $hasMaxChars }}{{ $_ := set $ic "maxInputChars" (int $li.maxInputChars) }}{{ end -}}
{{- if $hasDaily }}{{ $_ := set $ic "dailyCalls" (int $li.dailyCalls) }}{{ end -}}
{{- if $hasPerUser }}{{ $_ := set $ic "perUserPerHour" (int $li.perUserPerHour) }}{{ end -}}
{{- if $hasRet }}{{ $_ := set $ic "retentionDays" (int $li.retentionDays) }}{{ end -}}
{{- $g := include "ap.modelGateway" . | fromJson -}}
{{- if $g.service -}}
{{- include "ap.gatewayPair" (dict "block" $ic "key" "broker.chat.intents" "url" (printf "%s/clients/classifier/v1" $g.base) "token" (printf "%s/classifier" $g.tokens)) -}}
{{- if $intentsInternalEnabled -}}
{{- $classifierInternal = true -}}
{{- if and (not $ic.internalURL) (not $ic.internalAPIKeyFile) -}}
{{- $_ := set $ic "internalURL" (printf "%s/clients/classifier-internal/v1" $g.base) -}}
{{- $_ := set $ic "internalAPIKeyFile" (printf "%s/classifier-internal" $g.tokens) -}}
{{- else if not (and $ic.internalURL $ic.internalAPIKeyFile) -}}
{{- fail "broker.chat.intents.internalURL and broker.chat.intents.internalAPIKeyFile: set both or neither (broker.modelGateway fills both when neither is set): one alone would pair the gateway's token with another endpoint, or another key with the gateway" -}}
{{- end -}}
{{- end -}}
{{- else if and $intentsInternalEnabled (not $ic.internalURL) (not $ic.internalAPIKeyFile) -}}
{{- fail "broker.chat.intents.internal.enabled needs broker.modelGateway.service, or explicit broker.chat.intents.internalURL and broker.chat.intents.internalAPIKeyFile" -}}
{{- end -}}
{{- $_ := set $cfg "intents" $ic -}}
{{- end -}}

{{- dict "config" $cfg "signingMount" $signingMount "classifierInternal" $classifierInternal | toJson -}}
{{- end -}}

{{/*
human.projects.enabled as the broker reads it: "true" when broker.human.projects.enabled is true,
or when it is unset and the umbrella chart's global.projects.label names a project label (the value
that also sets the factory's projects.label). An explicit false wins. Empty means off.
*/}}
{{- define "ap.projects" -}}
{{- $p := dig "human" "projects" dict (.Values.broker | default dict) -}}
{{- if hasKey $p "enabled" -}}
{{- if $p.enabled }}true{{ end -}}
{{- else if dig "projects" "label" "" (.Values.global | default dict) -}}
true
{{- end -}}
{{- end -}}

{{/*
The human block as the broker reads it (oidc mode): the values' block, with the model gateway's
routes filled in where the block leaves both url and apiKeyFile unset (D25: a pair you set wins).
The planner's only when it is enabled; the classifier's when
broker.chat.intents exists. One of the two set alone fails the render: the gateway's token would
go to another endpoint, or another key to the gateway.
*/}}
{{- define "ap.human" -}}
{{- $h := omit (deepCopy .Values.broker.human) "mode" -}}
{{- with include "ap.githubLink" . | fromJson -}}
{{- $l := deepCopy ($h.githubLink | default dict) -}}
{{- range $k, $v := . }}{{ if not (hasKey $l $k) }}{{ $_ := set $l $k $v }}{{ end }}{{ end -}}
{{- $_ := set $h "githubLink" $l -}}
{{- end -}}
{{- with .Values.broker.oidc -}}
{{- if .existingSecret -}}
{{- if not $h.clientIDFile }}{{ $_ := set $h "clientIDFile" (printf "/etc/room-broker/oidc/%s" .keys.web) }}{{ end -}}
{{- if not $h.roomctlClientIDFile }}{{ $_ := set $h "roomctlClientIDFile" (printf "/etc/room-broker/oidc/%s" .keys.cli) }}{{ end -}}
{{- if and (has ($h.preset | default "zitadel") (list "zitadel")) (not $h.projectIDFile) }}{{ $_ := set $h "projectIDFile" (printf "/etc/room-broker/oidc/%s" .keys.project) }}{{ end -}}
{{- $mcp := $h.mcp | default dict -}}
{{- $direct := $mcp.direct | default dict -}}
{{- if and $direct.enabled (not $direct.clientIDFile) }}{{ $_ := set $direct "clientIDFile" (printf "/etc/room-broker/oidc/%s" (.keys.mcp | default "mcp-client-id")) }}{{ $_ := set $mcp "direct" $direct }}{{ $_ := set $h "mcp" $mcp }}{{ end -}}
{{- end -}}
{{- end -}}
{{- $chat := include "ap.chat" . | fromJson -}}
{{- with $chat.config -}}
{{- $_ := set $h "chat" . -}}
{{- end -}}
{{- $g := include "ap.modelGateway" . | fromJson -}}
{{- if and (not $chat.config) (hasKey $h "chat") (kindIs "map" $h.chat) -}}
{{- with $h.chat.intents -}}
{{- if kindIs "bool" .mode }}{{ $_ := set . "mode" (ternary "on" "off" .mode) }}{{ end -}}
{{- if $g.service -}}
{{- include "ap.gatewayPair" (dict "block" . "key" "broker.human.chat.intents" "url" (printf "%s/clients/classifier/v1" $g.base) "token" (printf "%s/classifier" $g.tokens)) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if $g.service -}}
{{- $plan := dig "intake" "plan" dict $h -}}
{{- if $plan.enabled -}}
{{- include "ap.gatewayPair" (dict "block" $plan "key" "broker.human.intake.plan" "url" (printf "%s/clients/planner/v1" $g.base) "token" (printf "%s/planner" $g.tokens)) -}}
{{- $pi := $plan.internal | default dict -}}
{{- if $pi.enabled -}}
{{- include "ap.gatewayPair" (dict "block" $pi "key" "broker.human.intake.plan.internal" "url" (printf "%s/clients/planner-internal/v1" $g.base) "token" (printf "%s/planner-internal" $g.tokens)) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $sr := include "ap.skillRecommendations" . | fromJson -}}
{{- if hasKey $sr "block" }}{{ $_ := set $h "skillRecommendations" $sr.block }}{{ end -}}
{{- if include "ap.projects" . }}{{ $_ := set $h "projects" (dict "enabled" true) }}{{ else }}{{ $_ := unset $h "projects" }}{{ end -}}
{{- toYaml $h -}}
{{- end -}}

{{/* human.skillRecommendations (Find more, D40) as the broker reads it, as JSON: {"block": ...}
when the values set it (a map), with the model gateway's recommender routes filled in as ap.human
fills the others, else {}. Its own helper so mode local, which renders this block alone of human,
evaluates nothing else of it. */}}
{{- define "ap.skillRecommendations" -}}
{{- $sr := (.Values.broker.human | default dict).skillRecommendations -}}
{{- if kindIs "map" $sr -}}
{{- $sr = deepCopy $sr -}}
{{- $g := include "ap.modelGateway" . | fromJson -}}
{{- if $g.service -}}
{{- include "ap.gatewayPair" (dict "block" $sr "key" "broker.human.skillRecommendations" "url" (printf "%s/clients/recommender/v1" $g.base) "token" (printf "%s/recommender" $g.tokens)) -}}
{{- $ri := $sr.internal | default dict -}}
{{- if $ri.enabled -}}
{{- include "ap.gatewayPair" (dict "block" $ri "key" "broker.human.skillRecommendations.internal" "url" (printf "%s/clients/recommender-internal/v1" $g.base) "token" (printf "%s/recommender-internal" $g.tokens)) -}}
{{- end -}}
{{- end -}}
{{- dict "block" $sr | toJson -}}
{{- else -}}
{}
{{- end -}}
{{- end -}}

{{/* The factory App's visibility-only mount for Find more (trial 4 T4-5), as JSON: {secret, dir}
when human.skillRecommendations is set, broker.factoryApp.existingSecret names a Secret and
broker.extraEnv sets neither ROOMS_GITHUB_APP_DIR (the full App, which reads visibility too: the
install wizard mounts it) nor ROOMS_VISIBILITY_GITHUB_APP_DIR, else {}. The broker reads it as
ROOMS_VISIBILITY_GITHUB_APP_DIR: repository visibility only, never the access reads, the web
start's issue filing or the verdict poster. Read it with `include "ap.factoryApp" . | fromJson`. */}}
{{- define "ap.factoryApp" -}}
{{- $b := .Values.broker -}}
{{- $secret := dig "factoryApp" "existingSecret" "" $b -}}
{{- $own := false -}}
{{- range $b.extraEnv | default list }}{{ if has (.name | default "") (list "ROOMS_GITHUB_APP_DIR" "ROOMS_VISIBILITY_GITHUB_APP_DIR") }}{{ $own = true }}{{ end }}{{ end -}}
{{- if and (kindIs "map" ($b.human | default dict).skillRecommendations) $secret (not $own) -}}
{{- dict "secret" $secret "dir" "/etc/room-broker/factory-app" | toJson -}}
{{- else -}}
{}
{{- end -}}
{{- end -}}

{{/* One client's url and apiKeyFile: both filled from the gateway when both are unset, kept when both
are set, and a render error naming both keys when only one is. Mutates block. */}}
{{- define "ap.gatewayPair" -}}
{{- $b := .block -}}
{{- if and (not $b.url) (not $b.apiKeyFile) -}}
{{- $_ := set $b "url" .url -}}
{{- $_ := set $b "apiKeyFile" .token -}}
{{- else if not (and $b.url $b.apiKeyFile) -}}
{{- fail (printf "%s.url and %s.apiKeyFile: set both or neither (broker.modelGateway fills both when neither is set): one alone would pair the gateway's token with another endpoint, or another key with the gateway" .key .key) -}}
{{- end -}}
{{- end -}}

{{/* The run-controller's model gateway (v4 step 4, GW3; ap.modelGateway is the broker's), as JSON: {} in model.mode secret (demo-only since v4 step 8, R4),
else the resolved gateway: url, ports, audiencePrefix, aliases. Read it with
`include "ap.runModelGateway" . | fromJson`. An empty service is maku-gateway's default name, model-gateway,
and an empty namespace the release's, which is where the umbrella runs it. */}}
{{- define "ap.runModelGateway" -}}
{{- $m := .Values.runController.model | default dict -}}
{{- $mode := $m.mode | default "gateway" -}}
{{- if eq $mode "gateway" -}}
{{- $g := $m.gateway | default dict -}}
{{- $svc := $g.service | default "model-gateway" -}}
{{- $ns := $g.namespace | default .Release.Namespace -}}
{{- $prefix := $g.audiencePrefix | default "maku-gateway" -}}
{{- $aliases := $g.aliases | default dict -}}
{{- if not $aliases.public -}}
{{- fail "runController.model.gateway.aliases.public is required with model.mode gateway: the aliases the gateway's public listener serves (maku-gateway aliases.public's keys)" -}}
{{- end -}}
{{- /* The prefix is pasted into the run-pod policy's CEL: only lowercase labels and dots. */ -}}
{{- if not (regexMatch "^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$" $prefix) -}}
{{- fail (printf "runController.model.gateway.audiencePrefix %q must be dot-separated lowercase labels" $prefix) -}}
{{- end -}}
{{- $ports := $g.ports | default dict -}}
{{- $podLabels := $g.podLabels | default dict -}}
{{- range $k, $_ := $podLabels -}}
{{- if eq (trimPrefix "k8s:" $k) "io.kubernetes.pod.namespace" -}}
{{- fail (printf "runController.model.gateway.podLabels: %q is not a pod label: name the namespace in runController.model.gateway.namespace" $k) -}}
{{- end -}}
{{- end -}}
{{- if not $podLabels -}}
{{- $podLabels = dict "gateway.networking.k8s.io/gateway-name" $svc -}}
{{- end -}}
{{- dict "url" (printf "http://%s.%s.svc.%s" $svc $ns .Values.clusterDomain)
  "ports" (dict "public" ($ports.public | default 8080 | int) "internal" ($ports.internal | default 8081 | int))
  "podLabels" $podLabels
  "audiencePrefix" $prefix
  "aliases" (dict "public" $aliases.public "internal" ($aliases.internal | default list))
  "vision" (dict "public" (($g.vision | default dict).public | default list) "internal" (($g.vision | default dict).internal | default list))
  "lightAlias" ($g.lightAlias | default "")
  "prices" ($g.prices | default dict) | toJson -}}
{{- else if eq $mode "secret" -}}
{{- if not .Values.demoValues -}}
{{- fail "runController.model.mode secret is demo-only (v4 D7): the provider key would sit in the sandbox. Set model.mode gateway with model.gateway.aliases, or demoValues: true for a demo (values-quickstart.yaml, the umbrella's values-demo.yaml); https://maku.build/docs/operate/upgrading/#the-gateway-is-the-model-path" -}}
{{- end -}}
{}
{{- else -}}
{{- fail (printf "runController.model.mode %q must be secret or gateway" $mode) -}}
{{- end -}}
{{- end -}}

{{/* The GitHub account link from broker.githubLink (v4 D8), as JSON: {} when existingSecret is unset,
else the human.githubLink keys the Secret's mount fills. Read it with
`include "ap.githubLink" . | fromJson`. */}}
{{- define "ap.githubLink" -}}
{{- $g := .Values.broker.githubLink | default dict -}}
{{- if $g.existingSecret -}}
{{- if eq (.Values.broker.human.mode | default "oidc") "local" -}}
{{- fail "broker.githubLink.existingSecret: mode local has no GitHub account to link" -}}
{{- end -}}
{{- $keys := $g.keys | default dict -}}
{{- $out := dict "clientIDFile" (printf "/etc/room-broker/github-link/%s" ($keys.clientID | default "client_id"))
  "clientSecretFile" (printf "/etc/room-broker/github-link/%s" ($keys.clientSecret | default "client_secret"))
  "activeWindow" ($g.activeWindow | default "168h") -}}
{{- with $g.webURL }}{{ $_ := set $out "webURL" (trimSuffix "/" .) }}{{ end -}}
{{- toJson $out -}}
{{- else -}}
{}
{{- end -}}
{{- end }}

{{/* The hosts the GitHub account link calls, as a JSON list: GitHub's site and API (github.com and
api.github.com), or a GHES's one host. Empty without the link, whether broker.githubLink's Secret or
the human block turns it on. */}}
{{- define "ap.githubLinkHosts" -}}
{{- $l := include "ap.githubLink" . | fromJson -}}
{{- $h := (.Values.broker.human | default dict).githubLink | default dict -}}
{{- if or $l $h -}}
{{- $web := $h.webURL | default ($l.webURL | default "https://github.com") -}}
{{- $host := (urlParse $web).hostname -}}
{{- if eq $host "github.com" }}{{ toJson (list "github.com" "api.github.com") }}{{ else }}{{ toJson (list $host) }}{{ end -}}
{{- else -}}
[]
{{- end -}}
{{- end }}

{{/* ap.at: the value at a dotted path of a values map, as {"v": value}; null when absent. */}}
{{- define "ap.at" -}}
{{- $cur := .v -}}
{{- range (splitList "." .path) -}}
{{- if kindIs "map" $cur }}{{ $cur = index $cur . }}{{ else }}{{ $cur = nil }}{{ end -}}
{{- end -}}
{{- dict "v" $cur | toJson -}}
{{- end -}}

{{/* The preflight's Secrets (v4 D24): each seam of the registry (_seams.tpl, task chart:seams) in the
release namespace whose value names a Secret, with its required keys as the values rename them, as
{"secrets": [{seam, namespace, name, keys}]}. The run-controller checks the runs namespace's own. */}}
{{- define "ap.preflightSecrets" -}}
{{- $out := list -}}
{{- $chat := include "ap.chat" . | fromJson -}}
{{- range (include "ap.seams" . | fromJson).seams -}}
{{- if and (eq .namespace "release") .value (not .mountOptional) -}}
{{- $name := "" -}}
{{- if eq .id "brokerChatSlackSigning" -}}
{{- if $chat.signingMount -}}
{{- $name = $chat.signingMount.secret -}}
{{- end -}}
{{- else -}}
{{- $name = (include "ap.at" (dict "v" $.Values "path" .value) | fromJson).v | default "" -}}
{{- end -}}
{{- if $name -}}
{{- $keys := list -}}
{{- if not .dynamicKeys -}}
{{- range .keys -}}
{{- if .required -}}
{{- $k := .name -}}
{{- if .from }}{{ $k = (include "ap.at" (dict "v" $.Values "path" .from) | fromJson).v | default .name }}{{ end -}}
{{- if and (eq $k .name) (eq .name "signing-secret") $chat.signingMount $chat.signingMount.key -}}
{{- $k = $chat.signingMount.key -}}
{{- end -}}
{{- $keys = append $keys $k -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $out = append $out (dict "seam" .id "namespace" $.Release.Namespace "name" $name "keys" $keys) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- dict "secrets" $out | toJson -}}
{{- end -}}

{{/* preflight.timeout in seconds: "5m" is 300. */}}
{{- define "ap.preflightSeconds" -}}
{{- $t := .Values.preflight.timeout | default "5m" -}}
{{- $n := regexFind "^[0-9]+" $t | int -}}
{{- if hasSuffix "h" $t }}{{ mul $n 3600 }}{{ else if hasSuffix "m" $t }}{{ mul $n 60 }}{{ else }}{{ $n }}{{ end -}}
{{- end -}}

{{/* The preflight's pod template, shared by the test hook and the CronJob so the two cannot drift. */}}
{{- define "ap.preflightPod" -}}
{{- $p := .Values.preflight -}}
{{- $img := .Values.runController.image -}}
{{- if $p.image.repository }}{{ $img = $p.image }}{{ end -}}
metadata:
  labels: {{- include "ap.labelsFor" (dict "root" . "name" "preflight") | nindent 4 }}
spec:
  serviceAccountName: {{ .Release.Name }}-preflight
  automountServiceAccountToken: true # the API server is its first peer
  enableServiceLinks: false
  restartPolicy: Never
  securityContext:
    runAsNonRoot: true
    runAsUser: 65532
    runAsGroup: 65532
    seccompProfile: {type: RuntimeDefault}
  containers:
    - name: preflight
      image: {{ include "ap.image" (dict "root" . "image" $img) }}
      {{- include "ap.pullPolicy" . | nindent 6 }}
      args: [preflight, --config, /etc/maku-preflight/config.json{{ if $p.strict }}, --strict{{ end }}]
      terminationMessagePolicy: File
      securityContext: {{- include "ap.containerSecurityContext" . | nindent 8 }}
      resources: {{- toYaml $p.resources | nindent 8 }}
      volumeMounts:
        - {name: config, mountPath: /etc/maku-preflight, readOnly: true}
  volumes:
    - name: config
      configMap: {name: {{ .Release.Name }}-preflight}
{{- end -}}

{{/*
broker.webhooks (plan v4 step 6, EX9), as JSON {"config": [...], "mounts": [...], "egress": [...]}:
- config: each entry as the broker reads it, without the chart's keys (existingSecret, key,
  networkPolicy), its secretFile filled from existingSecret's mount when unset (a set one wins);
- mounts: {name, secret} per entry with existingSecret, at /etc/room-broker/webhooks/<name>;
- egress: {name, port, to, host, internet} per entry, for the policies. A cluster entry's peers are
  networkPolicy.to, or the Slack App's pods when its URL is factory-slack-app's; none fails the render
  in a policy mode. An internet entry opens 443 (or its URL's port) to its host (cilium) or to public
  addresses (kubernetes).
*/}}
{{- define "ap.webhooks" -}}
{{- $config := list -}}
{{- $mounts := list -}}
{{- $egress := list -}}
{{- $mode := include "ap.netMode" . -}}
{{- range $w := .Values.broker.webhooks | default list -}}
{{- $np := $w.networkPolicy | default dict -}}
{{- $entry := omit $w "existingSecret" "key" "networkPolicy" -}}
{{- if and $w.existingSecret (not $w.secretFile) -}}
{{- $_ := set $entry "secretFile" (printf "/etc/room-broker/webhooks/%s/%s" $w.name ($w.key | default "signing-key")) -}}
{{- end -}}
{{- $config = append $config $entry -}}
{{- with $w.existingSecret -}}
{{- /* A volume name is a DNS label: webhook-<name>, cut with a hash suffix past 63. */ -}}
{{- $vol := printf "webhook-%s" $w.name -}}
{{- if gt (len $vol) 63 }}{{ $vol = printf "%s-%s" (trunc 54 $vol | trimSuffix "-") (trunc 8 (sha256sum $w.name)) }}{{ end -}}
{{- $mounts = append $mounts (dict "name" $w.name "volume" $vol "secret" .) -}}
{{- end -}}
{{- $u := urlParse ($w.url | default "") -}}
{{- $port := ternary "443" "80" (eq $u.scheme "https") -}}
{{- if regexMatch ":[0-9]+$" $u.host }}{{ $port = regexFind "[0-9]+$" $u.host }}{{ end -}}
{{- with $np.port }}{{ $port = toString . }}{{ end -}}
{{- $to := $np.to | default list -}}
{{- if eq $w.network "cluster" -}}
{{- $parts := splitList "." $u.hostname -}}
{{- if and (not $to) (eq (first $parts) "factory-slack-app") -}}
{{- $ns := $.Release.Namespace -}}
{{- if gt (len $parts) 1 }}{{ $ns = index $parts 1 }}{{ end -}}
{{- if eq $mode "kubernetes" -}}
{{- $to = list (dict "namespaceSelector" (dict "matchLabels" (dict "kubernetes.io/metadata.name" $ns)) "podSelector" (dict "matchLabels" (dict "app.kubernetes.io/name" "factory-slack-app"))) -}}
{{- else -}}
{{- $to = list (dict "matchLabels" (dict "io.kubernetes.pod.namespace" $ns "app.kubernetes.io/name" "factory-slack-app")) -}}
{{- end -}}
{{- end -}}
{{- if eq $mode "cilium" -}}
{{- range $to -}}
{{- if or (hasKey . "podSelector") (hasKey . "namespaceSelector") (hasKey . "ipBlock") -}}
{{- fail (printf "broker.webhooks[%s].networkPolicy.to holds a NetworkPolicy peer (podSelector, namespaceSelector, ipBlock): networkPolicies.mode cilium takes endpoint selectors (matchLabels with io.kubernetes.pod.namespace) or whole Cilium peers" $w.name) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if and (ne $mode "none") (not $to) -}}
{{- fail (printf "broker.webhooks[%s].networkPolicy.to is empty: name the subscriber's pods; networkPolicies.mode %s denies the broker's egress to %s but to these peers" $w.name $mode $w.url) -}}
{{- end -}}
{{- end -}}
{{- $egress = append $egress (dict "name" $w.name "port" $port "to" $to "host" $u.hostname "internet" (eq $w.network "internet")) -}}
{{- end -}}
{{- dict "config" $config "mounts" $mounts "egress" $egress | toJson -}}
{{- end -}}
