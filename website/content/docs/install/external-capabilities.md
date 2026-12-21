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
   `capabilities:` in its protected default branch's `.github/agent-factory.yaml`.
3. **Human web sessions only.** Capabilities are triggered only from a same-origin Maku web room.
   CLI tokens, MCP tokens, sponsored principals, and coding agents are refused. Every click sends a
   factory-signed, single-use preview bound to the caller, task, room, and digests.
4. **Structured findings only.** The provider returns a bounded `health-status-v1` finding
   (`normal`, `above_threshold`, or `no_data`) that the broker appends as a broker-originated
   `capability_finding` event and folds into `summary/v1`. Raw cloud samples and errors never enter
   the room log.

## 1. Deploy a diagnostic provider

A reference diagnostic provider for AWS RDS and Google Cloud SQL lives in `providers/reference/`
with sample manifests in `providers/reference/deploy/`. Mount its target-mapping file (mapping
logical target names to cloud identifiers and health thresholds), its TLS server key pair, and the
CA bundle used to verify the factory's client certificate.

Use the SHA-256 digest of the canonical target-mapping file as `mappingDigest` in the factory config
below so both sides pin the exact mapping.

## 2. Configure the factory

Add `capabilityTargets`, `capabilities`, and `capabilityServer` to your factory configuration.
Built-in operations supply safe defaults (`approval: preauthorized`, `output: health-status-v1`,
`audience: room-history-v1`, `maxDuration: 5m`, `maxCalls: 1`, `maxConcurrent: 1`,
`maxResultBytes: 256`), so a minimal binding takes five lines:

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
    certFile: /etc/maku/cap-tls/tls.crt
    keyFile: /etc/maku/cap-tls/tls.key
  clientCAFile: /etc/maku/cap-tls/provider-ca.crt
  providerCAFile: /etc/maku/cap-tls/provider-ca.crt
  clientCertFile: /etc/maku/cap-client/tls.crt
  clientKeyFile: /etc/maku/cap-client/tls.key
  previewKeyFile: /etc/maku/cap-preview/hmac.key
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

Add the binding IDs to `.github/agent-factory.yaml` on the repository's protected default branch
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

- **Pre-authorized checks** appear in the room's **Cloud checks** panel only for eligible callers and
  run in one click. Unauthorized participants see no controls and no target names.
- **Reviewed checks** wait in `pending` until a second reviewer approves from the room or from
  **Needs you** (`#capability-<grantID>`).
- **Stopping a task** through the room's Stop control cancels any pending or active capability grants
  for that room; provider leases expire automatically if the factory stops renewing them.
