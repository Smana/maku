# External capabilities for shared agent runs

**Give a task permission to request one bounded cloud operation. Keep cloud credentials and raw evidence out of the shared room and its coding sandbox.**

**Status:** Design revised on 2026-12-21 for UX simplicity and a v1/v2 split. Configuration below is proposed until each phase lands.

Alice can check whether the payments database is running out of connections in one click, without an AWS login.
Bob can take over the fix and read the approved finding in the room summary. He cannot redirect Alice's check or inspect its raw metrics.
The same rules apply if a repository test, a dependency, or the coding agent itself is hostile.

## Scope and rollout split

**D1. Ship read-only diagnostics in v1; add isolated validation and automated triggers in v2.** Each platform may tighten these limits.

| Operation | Phase | Disposable sandbox | Staging | Production |
| --- | --- | --- | --- | --- |
| Offline checks | Built-in | Ordinary coding run | Ordinary coding run | Ordinary coding run |
| Selected metadata and operational metrics (`database.health`) | **v1** | Pre-authorized | Pre-authorized subset | Pre-authorized subset |
| Application logs | **v2** | Pre-authorized subset | Pre-authorized subset | Approval |
| Authenticated Terraform or OpenTofu plan (`infra.plan`) | **v2** | Pre-authorized | Review | Independent review |
| Authenticated integration tests (`integration.test`) | **v2** | Pre-authorized | Review | Denied |
| Read application data or retrieve credentials | Never | Denied | Denied | Denied |
| Apply changes or perform direct remediation | Never | Denied | Denied | Denied |

v1 proves the end-to-end trust boundary and room UX with deterministic read-only diagnostics on AWS RDS and Google Cloud SQL.
v2 builds on the same grant ledger to add isolated code-executing validation jobs, independent cross-account reviewers, verified event intake (e.g. RunLore), and external audit export.

The existing delivery pipeline owns applies under a separate identity. A plan approval grants no right to apply.

**D2. Separate cloud execution from the room.** The broker accepts a verified web action from the room. The factory authorizes one bounded operation against a trusted provider with its own identity, context, and deadline.
Only the release check can publish a typed finding back to the room. The coding agent may use that finding to propose a fix.

![Alice requests a database check. The factory authorizes the tools gateway. The gateway reads AWS metrics and keeps raw evidence private. Only a checked finding returns to the room.](assets/2026-12-21-external-capabilities/investigation.svg)

[Edit the investigation diagram](assets/2026-12-21-external-capabilities/investigation.drawio). Arrows point from caller to callee.

At `6ac5086f`, a collaborator can [steer a system-driven run](../../../internal/humanapi/acts.go#L1003) without taking the driver role.
The broker can also [serve retained history](../../../internal/humanapi/gate.go#L98) after a room closes.
Hiding a tool button or filtering the transcript after a write would leave both paths open.

| Boundary | Trusted responsibility | Keep outside it |
| --- | --- | --- |
| Shared room, branch, and coding agent | Propose work and consume released findings | Cloud access, private evidence, and approvals inferred from prose |
| Broker and factory | Verify identities, check policy, issue and revoke grants, audit, and authorize release | Cloud IAM sessions and raw provider responses |
| Capability provider (tools gateway in v1; plus isolated executor in v2) | Enforce scope, authenticate to AWS or Google Cloud, run fixed reads or isolated jobs, and retain private evidence | Authority to grant itself access or publish directly to the room |

## Who can start work

**D3. Deny by default.** Pre-authorization lets an eligible caller run a named read-only operation in one click. Operations configured with `approval: review` wait for an eligible reviewer before execution. Approval cannot override a denial.

**D4. Delegate with two simple roles.** Platform policy names who may **request** (`allow`) and, when review is required, who may **review** (`review`). Neither requires personal cloud credentials.
Room ownership, repository write access, and [saved merge approvals](../../../internal/store/grants.go) confer none of these rights.

**D11. Bind intent to a verified web action, kept simple in the room.**
- **One click for pre-authorized zero-input checks:** When an eligible viewer opens a room, the page fetches a short-lived signed preview for each eligible binding and renders a one-line plain summary (*"Check `payments-prod` database connections — shares `normal`, `above threshold`, or `no data` with this room"*) beside one button (**Investigate database health**). Clicking it submits that exact signed preview.
- **Progressive disclosure for reviewed operations:** Approval cards lead with three plain lines (operation, target/environment, short commit or inputs) and keep technical provenance (full digests, policy revision, full audience wording) inside a collapsible **Details** toggle, matching existing approval cards.
- **Unified `Needs you` and `summary/v1`:** Pending capability approvals appear in the room's **Needs you** panel, `maku needs`, and Slack `needs_you` notifications as deep links (`<room>#capability-<id>`) to the room's confirmation card. Released findings fold into `summary/v1` so `maku status` and local coding agents see them immediately.
- **Same-origin web proof:** Use an authenticated, same-origin web request (`noMCPApproval`). The factory [verifies the caller](../../../internal/factory/api/authn.go) independently and resolves the task from trusted records.
- **Signed single-use confirmation:** Sign each preview for one actor, action, single-use request ID, scope, input and scope digests, destination room UID, and expiry (at most 5 minutes). Include exact grant ID and version for approvals and rejections. An identical replay returns the original receipt; substituting another grant fails even when inputs match.
- **Clear disabled states for eligible callers:** Never reveal configured targets to unauthorized callers. For an *eligible* caller, explain plainly when an action cannot run yet (*"Already ran (1/1)"*, *"Waiting for previous check to finish"*, *"Waiting on review"*).
- **Chat, MCP, and issues suggest only:** They may recommend a check or link to the room; they cannot submit or approve a capability on someone's behalf.

### Two approvals for configuration, one click for the developer

**D12. Require both owners to opt in, without configuration boilerplate.** A capability is a versioned operation on a named target. A binding lets one repository use that capability.
The platform administrator registers the provider target and binding first. Built-in operations carry safe defaults (`output`, `maxResultBytes`, `maxDuration`, `maxCalls`, `maxConcurrent`, and room audience `room-history-v1`), which an operator may tighten but never widen past operation ceilings:

```yaml
capabilityTargets:
  payments-prod:
    provider: aws-prod
    origin: https://cap-aws-prod.maku-system.svc.cluster.local:8443
    peerIdentity: spiffe://cluster.local/ns/maku-system/sa/cap-aws-prod
    environment: production
    mappingDigest: sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef

capabilities:
  payments-health-v1:
    repository: acme/payments-api
    target: payments-prod
    operation: database.health
    allow: [payments-team]
```

Optional overrides on a binding: `approval: review`, `review: [payments-oncall]`, `allowUsers`, `outcomes` (e.g. `[report, change]`), `workflows`, `maxDuration` (default `5m`), `maxCalls` (default `1`), `maxConcurrent` (default `1`). Bindings do **not** gate on merge-policy `taskClass` (merge classes belong to the merge gate, and normal issue/`maku start`/`report` tasks do not carry a user-chosen merge class).

The maintainer then merges a reviewed change to `.github/agent-factory.yaml` on the protected default branch:

```yaml
factory: production
capabilities:
  - payments-health-v1
```

Resolve each ID only within the exact repository named by its platform binding. This list is independent of [agent role permissions](../../../internal/factory/config/roles.go#L56).
The repository can omit a capability. It cannot supply a role, endpoint, account, query, extra permission, or release rule.

- **Pin trust-widening meaning, allow safe tuning.** The versioned ID (`*-v1`) pins the security boundary: repository, target environment and resource scope, operation, approval floor, audience, and upper limits. Changing any of those requires a new version (`*-v2`) and a new repository opt-in. Routine operational tuning (adjusting a metric alert threshold, tightening `maxDuration`, or rotating certificates) does **not** invalidate an enrolled version or require repository PRs.
- **Read current policy without unrelated breakage.** Verify the protected default branch and active platform revision at admission, dispatch, and release. Fail closed on missing, stale, malformed, or unverifiable data. Verify PR review provenance on the commit that **added or modified the `capabilities:` block** so unrelated edits to `mergePolicies` or `hardening` do not break opted-in capabilities. Require a non-author maintainer approval when a repository declares multiple maintainers; a single-maintainer repository satisfies provenance via a merged PR on the protected default branch. Do not require a database enrollment timestamp earlier than the PR review timestamp (which breaks out-of-order setup and fresh-database recovery).
- **Roll out readers and tooling together.** Upgrade the [factory loader](../../../internal/factory/config/config.go), [schema](../../../schemas/v1alpha1/agent-factory.schema.json), [ownership reader](../../../internal/factory/fence/fence.go), [merge policy reader](../../../internal/factory/mergepolicy/policy.go), and [repository lint](../../../internal/factory/repofiles/repofiles.go), and surface capability opt-in checks in `maku repo lint` / `maku repo check`. Absent configuration grants nothing.

## Execution and identity

**D5. Keep cloud paths out of the coding sandbox.** In v1, a trusted tools gateway maps each named diagnostic to a fixed query with typed, bounded arguments. In v2, a separate isolated executor handles authenticated tools that must execute repository code.
The current [cluster tools](../../../website/content/docs/install/cluster-tools.md) check role and data class; that check alone cannot authorize a cloud operation.
Keep cloud endpoints, instance metadata, and session issuance out of both the [Substrate](../../../internal/runctl/substrate_egress.go) and [pod](../../../internal/runctl/pod.go) agent paths.
Never inject cloud authorization into arbitrary agent traffic, even if the agent cannot see the credential.

**D8. Isolate identities by account or project, environment, and capability.** Platform operators provision those identities. Only the matching provider may use them.
Production and non-production use separate trust paths. A shared router cannot assume all roles.

| Reference provider | How the trusted service authenticates | What the room sees |
| --- | --- | --- |
| AWS | Bind the gateway's Kubernetes service account to a source role with [EKS Pod Identity](https://docs.aws.amazon.com/eks/latest/userguide/pod-identities.html). Grant it only the mapped target role. The gateway assumes that role for one execution. | `payments-prod`: database connections normal / above threshold / no data |
| Google Cloud | The provider uses [Workload Identity Federation for GKE](https://docs.cloud.google.com/kubernetes-engine/docs/concepts/workload-identity) and [impersonates](https://docs.cloud.google.com/iam/docs/workload-identity-federation) the mapped read-only service account for one execution. | `payments-prod`: database connections normal / above threshold / no data |

Workload credentials identify the service; only a live grant authorizes work.
Cap session duration, correlate cloud requests with the grant and operation ID, and recheck the live grant on a 10-second renewal loop with a 30-second hard lease.
IAM enforces the narrowest available resource scope; where an API can list a whole account, the adapter fixes the query and filters before returning.

### Provider contract

**D10. Keep cloud APIs behind one mTLS provider contract.** The factory chooses a platform-registered provider over mutually authenticated TLS 1.3. Bind the authenticated peer certificate to its configured targets and operations. A grant ID alone carries no authority.

| Operation | Required behavior |
| --- | --- |
| Authorize | The factory binds the verified requester, approver if required, repository, task, room, run, provider, target, operation, input digest, scope digest, audience, limits, and expiry to a grant. |
| Redeem & Renew | Before execution, the provider redeems the grant online with the factory (winning a single atomic reservation in PostgreSQL) and renews every 10 seconds against a 30-second lease. |
| Execute | One operation ID per call. Reject changed inputs under the same ID. Duplicate delivery returns existing status. |
| Observe | Return operation ID, attempt ID, bounded status and reason codes, cloud correlation ID, and optionally the exact bytes of a schema-checked finding. Keep raw evidence private at the provider. |
| Cancel | Mark the grant unusable, block further dispatch and renewal, cancel active work, and record the observed outcome. Repeated cancellation is safe. |

Require finite time, call count, concurrency, and response-size limits. Missing limits or unsupported cancellation/audit controls disable the capability.

## Handoff, cancellation, and disclosure

**D9. Bind grants to work, not the driver.** Closing a browser or changing the driver leaves an in-flight check within its grant. A new driver cannot redirect its inputs or target.
Changing scope, retrying, forking, or starting a child requires a fresh authorization decision. Snapshots never carry grants or private evidence.

![Bob lacks permission for a new target and receives a private denial without posting to the shared room. Alice's original check stays confined to payments-prod.](assets/2026-12-21-external-capabilities/handoff.svg)

[Edit the handoff diagram](assets/2026-12-21-external-capabilities/handoff.drawio). Arrows point from caller to callee.

**One Stop model for the room, bounded by 30-second leases during outages.**
- In normal operation, cancelling the task/run via the room's existing Stop control or cancelling an active check from the capability card revokes the grant in PostgreSQL and requests immediate provider cancellation.
- During a PostgreSQL or broker outage, new grants and renewals fail closed; any active provider worker stops automatically when its 10-second renewal fails and its 30-second lease expires. Late results after expiry or revocation are withheld and reconciled once storage returns.
- v1 does **not** deploy a separate `serve-stop` broker Deployment or mirror grants into Kubernetes ConfigMaps; operators can still engage the global kill switch or stop the provider deployment directly.

**D6. Check schema and destination before releasing findings.** The provider encrypts raw evidence in isolated storage with a mandatory deletion deadline. Raw logs, metric values, and cloud resource IDs never enter the broker, factory, room log, briefs, forks, memory, traces, or exports.

For v1 `health-status-v1`, the adapter reads the latest complete UTC minute's maximum connection count (`AWS/RDS` `DatabaseConnections` or Cloud SQL `database/network/connections`) and compares it with the provider's configured threshold:
- `normal`: complete sample at or below threshold
- `above_threshold`: complete sample strictly above threshold
- `no_data`: missing or stale measurement for that minute

The provider and broker each validate the exact UTF-8 JSON bytes (checking `maxResultBytes`, valid UTF-8, single object, no duplicate or extra keys, no trailing values, SHA-256 digest over raw bytes unchanged). Only a fixed plain sentence derived from the validated enum enters the room log as a `capability_finding` event and folds into `summary/v1`.

`room-history-v1` explicitly covers all present and future room readers, including [administrators and sponsored users](../../../internal/humanapi/access.go#L45), [agents and watchers](../../../internal/policy/matrix/matrix.go#L87), retained history, and [copies inherited by forks](../../../internal/store/fork.go#L33). Withhold a finding if the room is sealed, the grant was revoked, or policy fails closed. Operational errors stay private; the room sees only a plain generic status (*"Check could not complete — ask your platform team"*).

## Failure handling and audit

**D13. Record before dispatch.** Every privileged call redeems its grant online through the factory. The broker verifies revocation, consumes call budget, enforces concurrency, reserves the operation ID, and appends the audit record in one PostgreSQL transaction. Only the winning worker may dispatch. Record the outcome and release decision before sharing any result.

Keep the restricted audit log separate from room history and merge grants (`capability_versions`, `capability_grants`, `capability_operations`, `capability_audit`). Use append-only events under [the store's access rules](../../../AGENTS.md#security-rules) (insert-only for `rooms_broker`, RLS enabled, retention skips unresolved work). Record UTC time, decision and reason, grant and operation IDs, bound identities and scope, digests, provider correlation IDs, outcome, and destination. Exclude credentials, raw payloads, and free-form errors.

| Failure | Required result |
| --- | --- |
| Authorization or durable audit storage unavailable | Block new calls and renewals. Active workers stop on 30-second lease expiry; late results are withheld. Ordinary coding remains available. |
| Timeout, crash after reservation, or lost outcome write | Keep the reservation charged and unresolved (`unknown`). Reconcile by operation ID with the provider before allowing a retry. |
| Release check fails or room closes | Keep evidence private; post nothing to the room log. |

## v2 roadmap: isolated validation and automated triggers

v2 extends the v1 ledger and provider contract without changing v1 bindings or room UX:

- **D7 (v2) Isolated validation (`infra.plan`, `integration.test`):** Treat plans as code execution ([HCP Terraform security model](https://developer.hashicorp.com/terraform/cloud-docs/architectural-details/security-model)).
  - Bind approval to repository, full commit SHA, target, backend/workspace, normalized inputs, command, runner image, and pinned provider/module digests; display a 3-line summary up front with digests in a collapsible **Details** toggle, and disable **Request plan** while a coding run is actively pushing commits.
  - Require an independent human reviewer for production plans; run in a single-attempt disposable Kubernetes Job (`backoffLimit: 0`) claiming a durable worker attempt before receiving a short-lived plan-only identity; prove independent cloud/state audit coverage before enrolling a validation target.
  - Emit a bounded, secret-free `plan-status-v1` finding: `{status: "passed"|"failed", add, change, destroy, reason?: closed_enum}` so developers see change/destroy counts and closed failure causes without leaking state or resource names.
- **Automated event intake (v2):** Dedicated `POST /v1/capability-events` for allowlisted workloads (e.g. verified RunLore alerts) mapped to pre-authorized diagnostics.
- **External audit export (v2):** Bounded outbox table + background HTTPS sink exporter with capacity backpressure that preserves room for outcomes and revocations.

![v2 validation flow: the factory calls the trusted executor after independent review, launching one isolated job with a plan-only identity and returning a bounded plan summary.](assets/2026-12-21-external-capabilities/validation.svg)

[Edit the validation diagram](assets/2026-12-21-external-capabilities/validation.drawio). Arrows point from caller to callee.

## Threat model and acceptance criteria (v1)

Trust the identity issuer, platform administrators, broker and factory checks, and each isolated provider within its scope.

| Test | Observable acceptance criterion |
| --- | --- |
| Forge a request in chat, MCP, CLI, a test, or an issue. | No dispatch from text or non-web callers (`starts == 0`). |
| Remove either opt-in, serve malformed policy, or edit only a feature branch. | No grant, including with a warm ownership cache. Policy tools preserve valid `capabilities:` on round trip. |
| Edit `mergePolicies` in `.github/agent-factory.yaml` without touching `capabilities:`. | Existing opted-in capabilities remain valid. |
| Tune a metric threshold or tighten `maxDuration` under an existing `-v1` ID. | Succeeds without forcing a `-v2` repo PR. Widening target/operation/audience under `-v1` is refused. |
| Substitute a second grant or replay a preview across rooms/actors. | Approval fails; only an identical replay returns the original receipt. |
| Run Alice's check, switch driver to Bob, then fork and retry. | Only Alice's original target runs. Bob sees neither hidden targets nor private evidence and cannot reuse the grant. |
| Request another team's resource or point staging at a production role. | Provider refuses before calling AWS or Google Cloud. Coding pods cannot reach provider endpoints or metadata. |
| Send duplicate JSON keys or a 257-byte finding shrinking under 256 bytes after re-encoding. | Both boundaries reject the original bytes. No shared event. |
| Insert a unique marker in raw provider metrics, tags, and errors. | Zero occurrences in room events, `summary/v1`, logs, traces, briefs, forks, or Slack. |
| Race two workers on one operation ID, revoke during dispatch, or drop PostgreSQL. | At most one dispatch; disconnected worker stops within 30 s lease; late results withheld; recovery reconciles once. |
| Pending capability review created by Alice. | Appears in reviewer's **Needs you** / `maku needs` with a deep link to the room card; disappears once decided. |

## Implementation plans (v1)

| Order | Deliverable | Decisions |
| --- | --- | --- |
| [1. Policy, config, and opt-in](../plans/2026-12-21-external-capabilities-phase1-policy-plan.md) | Resolve a verified request with simple defaults and repo opt-in | D1, D3, D4, D10, D11, D12 |
| [2. Grants ledger and audit](../plans/2026-12-21-external-capabilities-phase2-grants-plan.md) | Reserve an operation once in PostgreSQL and recover uncertain outcomes | D3, D4, D9, D11, D13 |
| [3. Diagnostic provider and coordinator](../plans/2026-12-21-external-capabilities-phase3-providers-plan.md) | Isolate AWS RDS and GCP Cloud SQL reads, 30 s lease, and private evidence | D1, D2, D5, D6, D8, D9, D10, D13 |
| [4. Room UX, Needs you, and rollout](../plans/2026-12-21-external-capabilities-phase4-rooms-plan.md) | One-click room actions, Needs you + summary/v1 integration, and boundary drills | D1 to D13 (v1) |

<details>
<summary>Alternatives and precedents</summary>

| Alternative | Reason for the decision |
| --- | --- |
| Attach a cloud identity to each coding run | Repository code could use it. [Stripe Minions](https://stripe.dev/blog/minions-stripes-one-shot-end-to-end-coding-agents-part-2) isolate coding work from production. |
| Act as the current driver | Prompt attribution, as in [Ramp Inspect](https://builders.ramp.com/post/why-we-built-our-background-agent), does not authorize autonomous work or protect retained history. |
| Gate capabilities on merge-policy `taskClass` | Merge classes classify diff shapes for auto-merge; normal issue, `maku start`, and `report` tasks never declare one. |
| Deploy a separate `serve-stop` broker + etcd ConfigMap mirror for DB outages | Workers already stop within 30 s when 10 s renewals fail; a second Deployment adds heavy ops complexity while reloaded browsers lose the opaque grant ID anyway. |

</details>
