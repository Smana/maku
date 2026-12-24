---
title: "Isolated cloud capabilities"
weight: 82
description: "Let authorized room members run bounded, read-only cloud diagnostics outside agent sandboxes and share redacted findings in the room."
diataxis: how-to
---

Isolated cloud capabilities let authorized engineers run bounded cloud diagnostics and isolated
validation jobs — `database.health`, `logs.read`, `infra.plan`, and `integration.test` — from a
Maku room while keeping cloud credentials, cloud API egress, and raw telemetry completely outside
agent sandboxes. The feature is off by default; clusters and repositories without capability
configuration open no extra listener and see no extra UI.

## How the trust boundary works

1. **No credentials in sandboxes.** Coding agents run with zero cloud credentials and zero cloud API
   egress. An isolated diagnostic provider runs in its own namespace with read-only cloud IAM
   permissions and speaks mutual TLS (TLS 1.3 with verified SPIFFE peer identities) only to the
   factory.
2. **Dual opt-in.** The platform declares targets and bindings in the factory config (`capabilityTargets`
   and `capabilities`), and each repository opts in explicitly by listing binding IDs under
   `capabilities:` in its protected default branch's `.github/maku.yaml`.
3. **Human web sessions only.** Capabilities are triggered only from a same-origin Maku web room.
   CLI tokens, MCP tokens, sponsored principals, and coding agents are refused. Every click sends a
   factory-signed, single-use preview bound to the caller, task, room, and digests.
4. **Structured findings only.** The provider returns a bounded finding matching the operation's
   schema (`health-status-v1`, `log-summary-v1`, `plan-summary-v1`, or `test-summary-v1`) that the
   broker appends as a broker-originated `capability_finding` event and folds into `summary/v1`.
   Raw cloud samples, logs, and errors never enter the room log.

## 1. Deploy a diagnostic provider

A reference diagnostic provider for AWS RDS and Google Cloud SQL lives in `providers/reference/`
with sample manifests in `providers/reference/deploy/`. Mount its target-mapping file (mapping
logical target names to cloud identifiers and health thresholds), its TLS server key pair, and the
CA bundle used to verify the factory's client certificate.

Use the SHA-256 digest of each target's canonical JSON binding (not the raw YAML file) as
`mappingDigest` in the factory config below so both sides pin the exact resource and identity
mapping. `TargetConfig.MappingDigest(targetName)` in `providers/reference/config/targets.go`
marshals the fields in this exact order — omitting `threshold` and `evidenceTTLSeconds` so routine
threshold tuning does not break an enrolled binding — and prefixes the lowercase hex digest with
`sha256:`:

```json
{"name":"prod-orders-db","cloud":"aws","environment":"production","accountOrProject":"123456789012","resource":"orders-db-prod","region":"eu-west-1","roleOrServiceAccount":"arn:aws:iam::123456789012:role/maku-orders-health-ro"}
```

On AWS with EKS Pod Identity, the provider role trust policy must allow both `sts:AssumeRole` and
`sts:TagSession` (including self-assume when `roleOrServiceAccount` points to the provider's own
role, because the AWS SDK calls `sts:AssumeRole` for a 15-minute session). Grant only read-only
IAM actions on the target resources:

- `cloudwatch:GetMetricStatistics` and `logs:FilterLogEvents` (called by `providers/reference`).
- `rds:DescribeDBInstances`, `logs:DescribeLogGroups`, and `logs:GetLogEvents` (if you run manual
  smoke checks or read-only inspection with the same role).

On Cilium clusters with EKS Pod Identity, the provider's `CiliumNetworkPolicy` egress must allow
`toEntities: [host]` on TCP port `80` (the EKS Pod Identity Agent on `169.254.170.23:80` runs on
the host network with identity `reserved:host`, so `toCIDR: [169.254.170.23/32]` alone is dropped).

Set `factoryPeer` in the provider config to the factory's exact SPIFFE identity (for example
`spiffe://cluster.local/ns/agent-system/sa/agent-factory`) so the provider enforces it on every
incoming mTLS connection and request.

If you build the reference provider image yourself, run `docker build` from the repository root
because `providers/reference/go.mod` replaces `github.com/Smana/maku` with `../..`:

```bash
docker build -f providers/reference/Dockerfile .
```

## 2. Configure the factory

Add `capabilityTargets`, `capabilities`, and `capabilityServer` to your factory configuration.
Built-in operations supply safe defaults (`approval: preauthorized`, the operation's default
output schema such as `health-status-v1`, `audience: room-history-v1`, `maxDuration: 5m`,
`maxCalls: 1`, `maxConcurrent: 1`, `maxResultBytes: 256`), so a minimal binding takes five lines:

```yaml
capabilityTargets:
  prod-orders-db:
    provider: aws-diag
    origin: https://maku-aws-diag.maku-providers.svc.cluster.local:8443
    peerIdentity: spiffe://cluster.local/ns/maku-providers/sa/maku-aws-diag
    environment: production
    mappingDigest: sha256:<64-hex-sha256-of-target-map>

capabilities:
  prod-rds-health-v1:
    repository: acme/orders-service
    target: prod-orders-db
    operation: database.health
    allow: [sre-oncall]

  prod-rds-health-reviewed-v1:
    repository: acme/orders-service
    target: prod-orders-db
    operation: database.health
    allow: [sre-oncall]
    approval: review
    review: [db-approvers]

capabilityServer:
  listen: ":8444"
  tls:
    certFile: /etc/agent-factory-cap-tls/tls.crt
    keyFile: /etc/agent-factory-cap-tls/tls.key
  clientCAFile: /etc/agent-factory-cap-ca/ca.crt
  providerCAFile: /etc/agent-factory-cap-ca/ca.crt
  clientCertFile: /etc/agent-factory-cap-client/tls.crt
  clientKeyFile: /etc/agent-factory-cap-client/tls.key
  previewKeyFile: /etc/agent-factory-cap-preview/hmac.key
```

When deploying with the `maku-factory` chart and `capabilityServer.enabled: true`, the chart mounts
those secrets/ConfigMap under `/etc/agent-factory-cap-{tls,ca,client,preview}` and fills in any
unset `config.capabilityServer` paths automatically; explicit values under
`config.capabilityServer` still override the defaults.

On **Cilium** clusters, the `agent-factory` `CiliumNetworkPolicy` puts the factory in default-deny
for ingress and egress, while `charts/maku-factory/templates/capability-networkpolicy.yaml` emits
only a Kubernetes `NetworkPolicy` for ingress `:8444`. Add a companion `CiliumNetworkPolicy` (or
equivalent egress/ingress rules) so the factory can reach the provider on TCP `:8443` and receive
redemption/renewal callbacks on TCP `:8444`:

```yaml
apiVersion: cilium.io/v2
kind: CiliumNetworkPolicy
metadata:
  name: agent-factory-capabilities
  namespace: agent-system
spec:
  endpointSelector:
    matchLabels:
      app.kubernetes.io/name: agent-factory
  ingress:
    - fromEndpoints:
        - matchLabels:
            io.kubernetes.pod.namespace: maku-providers
            app.kubernetes.io/part-of: maku-capabilities
      toPorts:
        - ports: [{port: "8444", protocol: TCP}]
  egress:
    - toEndpoints:
        - matchLabels:
            io.kubernetes.pod.namespace: maku-providers
            app.kubernetes.io/part-of: maku-capabilities
      toPorts:
        - ports: [{port: "8443", protocol: TCP}]
```

| Field | Meaning |
|---|---|
| `capabilityTargets.<name>` | Registers a provider endpoint, its expected SPIFFE `peerIdentity`, `environment` (`sandbox`, `staging`, `production`), and `mappingDigest` |
| `capabilities.<id>.allow` | OIDC groups eligible to request the check from a web room (optional `allowUsers` for specific subjects) |
| `capabilities.<id>.approval` | `preauthorized` (one-click run), `review` (surfaces in reviewers' **Needs you** inbox; self-approval is refused), or `independent_review` (required for production `infra.plan`; reviewer must belong to `independentReview` and not `allow`) |
| `capabilities.<id>.review` / `independentReview` | OIDC groups permitted to approve `review` or `independent_review` bindings |
| `capabilities.<id>.outcomes` / `workflows` | Optional filters restricting the check to specific task outcomes or workflows |
| `capabilityEvents` | Allowlisted system principals (e.g. RunLore) allowed to trigger pre-authorized read-only diagnostics via `POST /v1/capability-events` |
| `capabilityAuditExport` | Optional HTTPS sink (`endpoint`, `signingSecretFile`, `interval`, `batchSize`) fed from the bounded `capability_audit_outbox` table |
| `capabilityServer.previewKeyFile` | Mounted HMAC key (>= 16 bytes) shared across factory replicas to sign short-lived browser action previews |

### Supported operations

| Operation | Output schema | Commit SHA pinned | Production |
|---|---|---|---|
| `database.health` | `health-status-v1` (`normal`, `above_threshold`, `no_data`) | No | Allowed (`preauthorized` or `review`) |
| `logs.read` | `log-summary-v1` (`normal`, `errors_detected`, `no_data` + `matchCount`) | No | Requires `review` or `independent_review` |
| `infra.plan` | `plan-summary-v1` (`no_changes`, `changes_planned`, `error` + counts) | Yes (40-hex head SHA) | Requires `independent_review` |
| `integration.test` | `test-summary-v1` (`passed`, `failed`, `errored` + counts) | Yes (40-hex head SHA) | Denied |

Operational tuning that does not widen trust — adjusting thresholds on the provider or tightening
durations and call limits — keeps the same binding ID. Trust-widening changes (repository, target,
operation, output, audience, or approval mode) require a new binding ID because the broker ledger
enrolls each binding's `ScopeDigest` once.

## 3. Opt in from the repository

Add the binding IDs to `.github/maku.yaml` on the repository's protected default branch
via a merged pull request:

```yaml
factory: agent-factory
capabilities:
  - prod-rds-health-v1
```

Verify the repository configuration locally before or after merging:

```bash
maku repo check acme/orders-service
```

When `capabilities:` is present, `maku repo check` prints a `capabilities` line confirming the opted-in
binding IDs.

## Using checks in a room

- The panel has one row per check: its latest result, when it came, and its button. Earlier results
  fold into the row. The panel stays one closed line until a request waits for you, a check is
  running, or a latest result is abnormal.
- **Pre-authorized checks** appear in the room's **Cloud checks** panel only for eligible callers and
  run in one click. Unauthorized participants see no controls and no target names.
- **Reviewed checks** wait in `pending` until a second reviewer approves from the room or from
  **Needs you** (`#capability-<grantID>`).
- **Stopping a task** through the room's Stop control cancels any pending or active capability grants
  for that room; provider leases expire automatically if the factory stops renewing them.
