# Cluster tools for runs (an opt-in second MCP server): design

**Date:** 2026-12-03 · **Status:** design, decided by the owner in a grilling session (Q17, Q18, Q24, 2026-12-03) · **Changes an earlier ruling:** step 6's EX11 ("the harness has one MCP entry") becomes "one entry by default" · **Scope:** `internal/runctl` (`config.go`, `pod.go`, `netpol.go`, `cnp.go`), `internal/bridge` (tool classing), `images/maku-opencode`, the OpenHands driver, `charts/maku` (`run-controller-config.yaml`, `run-pod-policy.yaml`, values), `website/content/docs`. In ai-native-ref: one value, the run-side network policy, runbook 06.

## Conclusion

Since R3 a run has one MCP server, the broker's room tools. The triager, which investigates incidents in the self-improving SRE loop, cannot read metrics, logs or cluster state: the platform's read-only MCP servers sit behind a gateway no run can reach.

This design lets an operator give named roles one extra MCP server, a gateway that federates read-only tools and authorizes each call itself. It is off by default. The first consumer is the triager, on the internal class.

```mermaid
flowchart LR
  subgraph run["Run pod (triager, internal)"]
    H["Harness"]
  end
  H -- "platform: token aud room-tools" --> B["maku-broker :8090<br/>room tools, knowledge"]
  H -- "cluster: token aud &lt;prefix&gt;.&lt;role&gt;.&lt;class&gt;" --> G["Gateway /mcp<br/>per-role allow-list, guardrails, rate limit"]
  G --> F["Flux and Kubernetes read"]
  G --> VM["Metrics"]
  G --> VL["Logs"]
```

## Owner decisions (2026-12-03)

| # | Decision |
|---|---|
| C1 | Runs regain cluster-read tools through the gateway, as a second MCP server; the broker does not proxy them. |
| C2 | It is opt-in and off by default. The rule "one MCP entry" becomes "one entry by default". |
| C3 | The first role is the triager only, internal class, read-only tools. |
| C4 | The gateway keeps the per-role authorization, the output guardrails and the rate limit. Maku only connects the run to it. |

## Why a second server, not a broker proxy

| | Second server (chosen) | Broker proxies |
|---|---|---|
| Authorization per role and class | Already in the gateway, generated from profiles and tested | Rebuilt in the broker |
| Guardrails on tool output, rate limits, metrics per tool | The gateway's | Rebuilt in the broker |
| Run identity at the tool server | The run's own token | The broker's single identity for every run |
| Cost | A third token, one egress rule, a second harness entry | None in the harness |

## Contract

### Configuration

One block in the run controller's configuration, absent by default:

```yaml
runController:
  clusterTools:
    url: http://agent-router.agent-gateway.svc.cluster.local:8081/mcp
    audiencePrefix: agent-router          # token audience is <prefix>.<role>.<class>
    roles: [triager]
    classes: [internal]
    gateway:                              # where egress is allowed
      namespace: agent-gateway
      podLabels: {gateway.networking.k8s.io/gateway-name: agent-router}
      port: 8081
    readOnlyTools:                        # names as the gateway serves them
      - flux-operator-mcp_get_kubernetes_resources
      - flux-operator-mcp_get_kubernetes_logs
      - mcp-victoriametrics_query
      - mcp-victorialogs_query
```

- A run whose role and class are both listed gets the server; every other run is unchanged, byte for byte, in its pod spec and network policy.
- The loader refuses a block with an empty `roles`, an `audiencePrefix` equal to the model gateway's prefix, a non-cluster-local `url`, or an empty `readOnlyTools`.

### What the run gets

| Item | Value |
|---|---|
| Projected token | Audience `<audiencePrefix>.<role>.<class>`, lifetime the run's deadline (as the model token), so no rotation is needed mid-run |
| Environment | `CLUSTER_MCP_URL`, `CLUSTER_MCP_TOKEN_FILE` |
| Harness server name | `cluster` (no underscore, as the bridge requires) |
| Egress | One rule to the gateway's pods on the configured port, in both `netpol.go` and `cnp.go` |
| Admission | `run-pod-policy.yaml` admits the configured prefix, for the configured roles only |

### Tool classing

The bridge treats any MCP tool it does not know as a write (`mcp.write`: a human decides when attended, denied when unattended). Each name in `readOnlyTools` is added to `MCP_READ_ONLY_TOOLS` as `cluster__<name>`. A tool the gateway serves but the list omits stays a write, so it is denied in an unattended triager run: the list is the second lock after the gateway's own allow-list.

### Harnesses

| Harness | Change |
|---|---|
| OpenCode | A second credential proxy for `CLUSTER_MCP_URL`; a `cluster` entry in `role_config.py` |
| OpenHands | A second `mcp_config` entry; `patch_bearer` generalised from one URL to a URL-to-token-file map |

`find_tool` in `agent_run.py` is not changed: it serves the harness's own client for the broker.

### Tracing

Both harnesses send `traceparent` to the `cluster` server as they do to `platform`, so the gateway's spans join the run's trace.

## Security invariants

- No write tool is reachable: the gateway's allow-list grants the triager read tools only, and the bridge denies anything outside `readOnlyTools`.
- The run's token for the gateway has one audience and is useless at the broker and the model gateway; the reverse holds too.
- The gateway drops the token before any MCP server sees it.
- Egress widens by exactly one destination, only for runs that match.
- A run that does not match cannot request the audience: admission refuses it.
- Tool output is untrusted text. The gateway masks secret-shaped values; the harness treats the rest as data, as it does room messages.

## Testing and acceptance

- Unit tests: the loader's refusals; the pod spec, the network policy and the admission policy with the block absent (unchanged), present and matching, present and not matching.
- Harness tests: the second server is configured only when both variables are set; the bearer is read from the right file per URL.
- Chart tests: `run-pod-policy` admits the audience for the configured roles only.
- **Acceptance, offline:** on the local k3d factory, with a stub MCP server behind an agentgateway route, a triager run calls a read tool and gets an answer; an implementer run has no `cluster` server; a triager call to a tool outside `readOnlyTools` is denied by the bridge.
- **Acceptance, live (next session):** in ai-native-ref, a triager run reads a Kustomization's status and a log line through the gateway; the trace shows the call under the run.

## ai-native-ref side

- Set `runController.clusterTools` on the broker release, with the tool names from `profiles/triager.internal.yaml`.
- The gateway needs no change: its profiles, its CEL rules and its ingress policy already match run pods.
- Runbook 06 is rewritten around a triager run instead of the probe.
- Depends on the agentgateway 1.8.1 bump; the guardrails and the rate limit come with that repository's adoption pull request.

## Not in this spec

- Other roles, the public class, write tools.
- More than one extra server, or servers chosen per repository.
- A broker-side generic MCP proxy.
- Reading a repository's own `.mcp.json`: runs keep refusing it.
