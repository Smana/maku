{{/* Labels every object carries; app.kubernetes.io/name is what the broker's and the gateway's policies select. */}}
{{- define "mslack.labels" -}}
app.kubernetes.io/name: factory-slack-app
app.kubernetes.io/part-of: agent-factory
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/* The image, pinned by digest unless e2e.unpinnedImages. */}}
{{- define "mslack.image" -}}
{{- $t := .Values.image.tag | default "" -}}
{{- if not .Values.e2e.unpinnedImages -}}
{{- if not (regexMatch "^[^@\\s]+@sha256:[0-9a-f]{64}$" $t) -}}
{{- fail (printf "image.tag is <version>@sha256:<digest>, never a bare tag (got %q)" $t) -}}
{{- end -}}
{{- end -}}
{{- printf "%s:%s" .Values.image.repository $t -}}
{{- end }}

{{/* Resolved transport: local transport, else global.slack.transport (when global.slack.enabled), else socket. */}}
{{- define "mslack.transport" -}}
{{- $g := dict -}}
{{- if dig "slack" "enabled" false (.Values.global | default dict) -}}
{{- $g = .Values.global.slack -}}
{{- end -}}
{{- $t := .Values.transport | default ($g.transport | default "socket") -}}
{{- if not (has $t (list "socket" "events")) -}}
{{- fail (printf "transport %q is not socket or events" $t) -}}
{{- end -}}
{{- $t -}}
{{- end }}

{{/* The App's config file (internal/chat/slack's Config), as YAML: the transport, the derived files and
addresses, then config verbatim (falling back to global.slack for teamID, dmFeedChannel and
allowUnsignedDecisions when global.slack.enabled is true). A derived key set in config fails, naming it.
Slack's signing secret is refused in either place: it is maku-broker's, which verifies every signed request. */}}
{{- define "mslack.config" -}}
{{- $v := .Values -}}
{{- $g := dict -}}
{{- if dig "slack" "enabled" false ($v.global | default dict) -}}
{{- $g = $v.global.slack -}}
{{- end -}}
{{- $t := include "mslack.transport" . -}}
{{- $broker := "Slack's signing secret belongs to maku-broker (human.chat), which verifies every signed request; the App never holds it" -}}
{{- if hasKey $v "signingSecret" }}{{ fail (printf "signingSecret is refused: %s" $broker) }}{{ end -}}
{{- if hasKey ($v.config | default dict) "signingSecretFile" }}{{ fail (printf "config.signingSecretFile is refused: %s" $broker) }}{{ end -}}
{{- if not $v.roomsURL }}{{ fail "roomsURL is required: the rooms' web address, for the links the App posts" }}{{ end -}}
{{- if not $v.issuerURL }}{{ fail "issuerURL is required: the App signs in there with its principal Secret's client" }}{{ end -}}
{{- $c := dict
  "transport" $t
  "botTokenFile" "/etc/factory-slack-app/slack/bot-token"
  "botUserIDFile" "/etc/factory-slack-app/slack/bot-user-id"
  "webhookKeyFile" "/etc/factory-slack-app/webhook/signing-key"
  "clientIDFile" "/etc/factory-slack-app/principal/client-id"
  "clientSecretFile" "/etc/factory-slack-app/principal/client-secret"
  "issuerURL" $v.issuerURL
  "brokerURL" ($v.brokerURL | default (printf "http://room-broker.%s.svc.%s:8080" .Release.Namespace $v.clusterDomain))
  "roomsURL" $v.roomsURL -}}
{{- if eq $t "socket" -}}
{{- $_ := set $c "appTokenFile" "/etc/factory-slack-app/slack/app-token" -}}
{{- end -}}
{{- if eq ($v.preset | default "zitadel") "zitadel" -}}
{{- $_ := set $c "projectIDFile" "/etc/factory-slack-app/principal/project-id" -}}
{{- end -}}
{{- with $v.preset }}{{ $_ := set $c "preset" . }}{{ end -}}
{{- with $v.tokenURL }}{{ $_ := set $c "tokenURL" . }}{{ end -}}
{{- with $v.scopes }}{{ $_ := set $c "scopes" . }}{{ end -}}
{{- with $v.audience }}{{ $_ := set $c "audience" . }}{{ end -}}
{{- $cfg := deepCopy ($v.config | default dict) -}}
{{- if $g -}}
{{- if not (hasKey $cfg "teamID") -}}
{{- $tid := $g.teamID | default ($g.workspaceID | default "") -}}
{{- if $tid }}{{ $_ := set $cfg "teamID" $tid }}{{ end -}}
{{- end -}}
{{- if and (not (hasKey $cfg "dmFeedChannel")) $g.dmFeedChannel -}}
{{- $_ := set $cfg "dmFeedChannel" $g.dmFeedChannel -}}
{{- end -}}
{{- if and (not (hasKey $cfg "allowUnsignedDecisions")) (not (kindIs "invalid" $g.allowUnsignedDecisions)) $g.allowUnsignedDecisions -}}
{{- $_ := set $cfg "allowUnsignedDecisions" true -}}
{{- end -}}
{{- end -}}
{{- range $k := keys $cfg | sortAlpha -}}
{{- if or (hasKey $c $k) (has $k (list "appTokenFile" "projectIDFile" "preset" "tokenURL" "scopes" "audience" "eventsAddr" "webhooksAddr" "opsAddr")) -}}
{{- fail (printf "config.%s: the chart derives it (set the chart's own value instead)" $k) -}}
{{- end -}}
{{- end -}}
{{- /* A bare on or off in a values file is a YAML 1.1 bool by the time the chart reads it: render the
word the operator wrote, quoted, so no YAML reader takes it for a bool again. */ -}}
{{- range $id, $ch := ($cfg.channels | default dict) -}}
{{- if and (kindIs "map" $ch) (kindIs "bool" $ch.intents) -}}
{{- $_ := set $ch "intents" (ternary "on" "off" $ch.intents) -}}
{{- end -}}
{{- if and (kindIs "map" $ch) (kindIs "bool" $ch.feedMode) -}}
{{- $_ := set $ch "feedMode" (ternary "on" "off" $ch.feedMode) -}}
{{- end -}}
{{- end -}}
{{- toYaml (merge $c $cfg) -}}
{{- end }}
