# maku-gateway

The agent factory's model gateway, as objects for an [agentgateway](https://agentgateway.dev)
controller (v1.6): runs, the planner, the classifier and the skill recommender call it with their own projected
ServiceAccount token, and only the gateway holds a provider key. The seam, the values and the
presets are in [`docs/gateway.md`](https://maku.build/docs/install/gateway/).

Off by default (`enabled: false`): an install that does not turn it on renders nothing. Inside the
`agent-factory` umbrella it is the optional subchart `maku-gateway`.

## Prerequisites

- Kubernetes ≥ 1.30 and Gateway API's standard CRDs ≥ v1.2.
- The agentgateway controller and its CRDs, v1.6: the umbrella's `agentgateway` subchart and the
  vendored CRDs in `config/agentgateway` (`kubectl apply --server-side`), or your own.
- One Secret per provider in the release namespace, holding its API key. The chart names it
  (`providers.<name>.existingSecret`, `key`) and never renders it. A `vertex` provider takes none:
  the proxy calls Vertex AI as its own ServiceAccount, `<name>`, which the operator binds to a Google
  role holding `aiplatform.endpoints.predict` ([Gemini on Vertex AI](https://maku.build/docs/install/gateway/#gemini-on-vertex-ai)).
  Outside GKE, `gcpCredentials.source: external` reads an `external_account` credential from a
  ConfigMap instead (Workload Identity Federation), and `proxy.sidecars` carries what produces its
  subject token.

## What it renders

| Object | Name | Why |
|---|---|---|
| Gateway | `<name>` | listeners `public` (8080), `internal` (8081), `clients` (8082), routes from the release namespace only |
| AgentgatewayParameters | `<name>` | the proxy's image by digest, replicas, hardening, the catalog |
| AgentgatewayPolicy | `<name>-strip-identity-headers`, `<name>-listener-{public,internal,clients}`, `<name>-frontend` | each caller's token verified, the identity headers set from it |
| AgentgatewayBackend | `<provider>-<alias>`, `<provider>-<client>` (`planner`, `planner-internal`, `classifier`, `classifier-internal`, `recommender`, `recommender-internal`) | one per alias and enabled client (`clients.planner`, `clients.plannerInternal`, `clients.classifier`, `clients.classifierInternal`, `clients.recommender`, `clients.recommenderInternal`), the model forced, the key by Secret name (or, for `vertex`, the proxy's Google identity) |
| HTTPRoute + AgentgatewayPolicy | `maku-models-<class>-<alias>`, `maku-clients-<client>` | one route per alias or enabled client, each requiring its own audience (`<prefix>.client.<client>` on the `clients` listener) |
| ConfigMap | `<name>-model-catalog` | the prices the access log's `cost` uses |
| NetworkPolicy | `<name>` | default deny for the proxy pods |

## Tests

- `tests/render.sh` (in `task chart:check`): the values contract and every object's shape.
- `tests/probe/probe.sh`: what the chart relies on, asserted against agentgateway on a throwaway k3d.
