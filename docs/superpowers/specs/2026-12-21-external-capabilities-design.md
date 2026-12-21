# External capabilities for shared agent runs

**Give a task permission to request one cloud operation. Keep cloud credentials and raw evidence out of the shared room and its coding sandbox.**

**Status:** Design approved on 2026-12-21. The configuration below is proposed, not supported today.

Alice can check whether the payments database is running out of connections without an AWS login.
Bob can take over the fix and read the approved finding. He cannot redirect Alice's check or inspect its raw metrics.
The same rules apply if a repository test, a dependency, or the coding agent itself is hostile.

## Scope and trust boundaries

**D1. Start with AWS and Google Cloud investigations and isolated validation.** Each platform may tighten these limits.

| Operation | Disposable sandbox | Staging | Production |
| --- | --- | --- | --- |
| Offline checks | Ordinary coding run | Ordinary coding run | Ordinary coding run |
| Selected metadata and operational metrics | Pre-authorized | Pre-authorized subset | Pre-authorized subset |
| Application logs | Pre-authorized subset | Pre-authorized subset | Approval |
| Authenticated Terraform or OpenTofu plan | Pre-authorized | Review | Independent review |
| Authenticated integration tests | Pre-authorized | Review | Denied |
| Read application data or retrieve credentials | Denied | Denied | Denied |
| Apply changes or perform direct remediation | Denied | Denied | Denied |

The existing delivery pipeline owns applies under a separate identity. A plan approval grants no right to apply.
For sandbox automation, the operator registers a disposable account or project, isolated state, network, and teardown policy. The provider verifies those bounds before each job. A shared development account does not qualify.

**D2. Separate the investigation from the room.** The broker accepts a request from the room. The factory starts a private execution with its own identity, context, and deadline.
Only the release check can publish a finding. The coding agent may use that finding to propose a fix.

![Alice requests a database check. The factory authorizes a private investigator. A gateway reads AWS metrics. Only a checked finding returns to the room.](assets/2026-12-21-external-capabilities/investigation.svg)

[Edit the investigation diagram](assets/2026-12-21-external-capabilities/investigation.drawio). Arrows point from caller to callee.

At `6ac5086f`, a collaborator can [steer a system-driven run](../../../internal/humanapi/acts.go#L1003) without taking the driver role.
The broker can also [serve retained history](../../../internal/humanapi/gate.go#L98) after a room closes.
Hiding a tool button or filtering the transcript after a write would leave both paths open.

| Boundary | Trusted responsibility | Keep outside it |
| --- | --- | --- |
| Shared room, branch, and coding agent | Propose work and consume released facts | Cloud access, private transcripts, and approvals inferred from prose |
| Broker and factory | Verify identities, check policy, issue and revoke grants, audit, and authorize release | Cloud IAM sessions and raw provider responses |
| Private investigator | Ask only for operations in the grant. Treat its model output as untrusted. | Shared prompts, repository execution, arbitrary network access, and cloud credentials |
| Capability provider | Enforce scope, authenticate to AWS or Google Cloud, run approved tools or isolated jobs, and retain evidence | Authority to grant itself access or publish directly to the room |

## Who can start work

**D3. Deny by default.** Pre-authorization skips a second human decision for a named operation. Other eligible requests wait for approval. Approval cannot override a denial.

**D4. Delegate each action.** Platform policy names verified users, groups, or automation identities for each target.
Check four independent rights: request a check, inspect evidence, approve execution, and release a finding. None requires personal cloud credentials.
Room ownership, repository write access, and [saved merge approvals](../../../internal/store/grants.go) confer none of these rights.

**D11. Bind intent to a verified action.** The broker displays the resolved operation, target, inputs, and audience before a person selects **Investigate database health** or **Request plan**.
Use an authenticated, same-origin web action. The factory [verifies the caller](../../../internal/factory/api/authn.go) independently and resolves the task from trusted records.
Sign each confirmation for one actor, action, single-use request ID, scope, input and policy digests, destination, and expiry. Include the exact grant ID and version for decisions on an existing grant. For release, also bind the operation ID and finding digest. An identical replay returns the receipt. Substituting another grant or operation fails even if the inputs match.
Require current room access, repository access, and the delegated right. Apply the same checks to approvals. Reject automation acting as a human.
Chat, MCP, and issue text may suggest an action or link to the form. They cannot submit it on someone else's behalf.

For unattended work, the platform binding's `eventSources` lists allowed workload, event type, and resource key tuples. Verify the source, freshness, and unique event ID. Resolve the target from the registered mapping.
For example, a verified RunLore alert can start one production health check. An issue with the same text or label cannot. A replay returns the original request status.

### Two approvals for configuration, one action for the developer

**D12. Require both owners to opt in.** A capability is a versioned operation on a named target. A binding lets one repository use that capability for a named task class.
The platform administrator registers the provider and target first. A typical proposed binding in the factory configuration looks like this:

```yaml
capabilityStopGroup: platform-oncall
capabilities:
  payments-health-v1:
    repository: acme/payments-api
    taskClass: diagnose
    target: payments-prod
    operation: database.health
    requestGroup: payments-team
    approval: preauthorized
    evidenceGroup: payments-oncall
    releaseGroup: payments-oncall
    output: health-status-v1
    audience: room-history-v1
    maxDuration: 5m
    maxCalls: 1
    maxConcurrent: 1
    maxResultBytes: 256
```

The maintainer then merges a reviewed change to `.github/agent-factory.yaml` on the protected default branch:

```yaml
factory: production
capabilities:
  - payments-health-v1
```

Resolve each ID only within the exact repository named by its platform binding. This list is independent of [agent role permissions](../../../internal/factory/config/roles.go#L56).
For human requests, require a factory record of the class that triage accepted for this task and repository. The [submitted class](../../../internal/factory/api/tasks.go#L490) can survive a [triage override](../../../internal/factory/triage/classify.go#L103). A request, prediction, or missing record grants nothing. Verified events use their own registered class mapping.
The factory checks both declarations, current caller rights, the live task, and the provider's limits. Missing rights deny access. The example grants no automation rights.
The repository can omit a capability. It cannot supply a role, endpoint, account, query, extra permission, or release rule.
Show only eligible actions in the room. A direct request still goes through the same checks. Keep detailed denial reasons in the restricted audit trail.

- **Pin meaning.** Record the reviewed version and resolved policy digest, including the provider mapping. Reject a changed definition under an existing ID. A broader grant needs a new version and a new opt-in. Reject unknown or duplicate entries and unreviewed changes. A platform denial takes effect without a repository edit.
- **Read current policy.** Verify the protected branch and active platform revision at admission, dispatch, and release. Fail closed on missing, stale, malformed, or unverifiable data. The [ownership check](../../../internal/factory/fence/fence.go#L199) can retain a previous owner indefinitely. It cannot prove a current opt-in.
- **Roll out readers first.** Upgrade the [factory loader](../../../internal/factory/config/config.go), [schema](../../../schemas/v1alpha1/agent-factory.schema.json), [ownership reader](../../../internal/factory/fence/fence.go), [merge policy reader](../../../internal/factory/mergepolicy/policy.go), and [repository lint](../../../internal/factory/repofiles/repofiles.go) before enabling either declaration. Preserve the opt-in on policy edits. Remove both declarations before downgrading. Absent configuration grants nothing.

## Execution and identity

**D5. Use two execution paths.** A trusted gateway maps a named diagnostic to a fixed query with typed, bounded arguments. A separate executor handles authenticated tools that must run code.
The current [cluster tools](../../../website/content/docs/install/cluster-tools.md) check role and data class. That check alone cannot authorize a cloud operation.
Keep cloud endpoints, instance metadata, and session issuance out of both the [Substrate](../../../internal/runctl/substrate_egress.go) and [pod](../../../internal/runctl/pod.go) agent paths.
Never inject cloud authorization into arbitrary agent traffic, even if the agent cannot see the credential.

**D8. Isolate identities by account or project, environment, and capability.** Platform operators provision those identities. Only the matching provider may use them.
Production and non-production use separate trust paths. A shared router cannot assume all roles.

| Reference provider | How the trusted service authenticates | What the agent sees |
| --- | --- | --- |
| AWS | Bind the gateway's Kubernetes service account to a source role with [EKS Pod Identity](https://docs.aws.amazon.com/eks/latest/userguide/pod-identities.html). Grant it only the mapped target role. The gateway assumes that role for this execution. | `database.health` for `payments-prod` |
| Google Cloud | The executor uses [Workload Identity Federation for GKE](https://docs.cloud.google.com/kubernetes-engine/docs/concepts/workload-identity) and [impersonates](https://docs.cloud.google.com/iam/docs/workload-identity-federation) the mapped plan service account for one job. | A request to validate one revision |

Workload credentials can be cached or refreshed. They identify the service. Only the grant authorizes the work.
Isolate each execution, cap session duration, and correlate cloud requests with its grant. Recheck the live grant even when the credential still works.
IAM enforces the narrowest available resource scope. Where an API can list a whole account, a trusted adapter fixes the query and filters the response before any agent sees it. Refuse operations that cannot enforce the target boundary.

**D7. Treat plans as code execution.** [HCP Terraform documents](https://developer.hashicorp.com/terraform/cloud-docs/architectural-details/security-model) that plan and apply can both execute arbitrary code with workspace variables and state.
An isolated executor limits exposure. The code running inside it can still exercise its identity.

![The factory calls the trusted executor. It redeems the grant and launches one isolated job against Google Cloud. Only a typed plan status reaches the release check.](assets/2026-12-21-external-capabilities/validation.svg)

[Edit the validation diagram](assets/2026-12-21-external-capabilities/validation.drawio). Arrows point from caller to callee.

1. Bind approval to the repository, full commit SHA, target, state backend and workspace, normalized inputs, command, runner image, and pinned provider and module versions with integrity checks. Reviewers see those inputs. Production needs an authorized human independent of the requester, author, and people who directed the change.
2. Recheck the head and approved inputs immediately before dispatch. Run the exact revision in a fresh job with a trusted entry point. A changed input invalidates approval. A candidate branch cannot replace the job definition or opt itself in.
3. Restrict network access, state access, and IAM to the job. Disable shared caches, interactive shells, unapproved hooks, and arbitrary dependency downloads. Keep state, plan artifacts, and logs private. Destroy the worker after use. An existing CI service can run the job only if it meets the same contract.
4. One reservation permits one authenticated command attempt. The trusted executor must claim it durably before granting the worker its identity. A restart, replacement pod or pipeline retry cannot reclaim it. Treat an interrupted attempt as unresolved until reconciled.

### Provider contract

**D10. Keep cloud APIs behind a provider contract.** The factory chooses a platform-registered provider. Use mutually authenticated transport. Bind the authenticated peer to its configured targets and operations. A grant ID alone carries no authority.

| Operation | Required behavior |
| --- | --- |
| Authorize | The factory binds the verified requester or event, approver if required, repository, task, room, run, provider, target, operation, input digest, policy revision, audience, limits, and expiry to a grant. |
| Execute | The provider checks the live grant and its own restrictions for every dispatch. Use one operation ID per call or job. Reject changed inputs under the same ID. Duplicate delivery returns the existing status. |
| Observe | Return operation ID, bounded status and reason codes, cloud correlation ID, and optionally the exact bytes of a schema-checked finding. Keep the evidence reference private. Authenticate callbacks and reject wrong-run, duplicate, or out-of-order transitions. |
| Cancel | Mark the grant unusable, block further dispatch and renewal, cancel active work, and record the observed outcome. Repeated cancellation is safe. |

Require finite time, call count, concurrency, and response-size limits. Missing limits or unsupported isolation, cancellation, or audit controls disable the capability.
Provider-side enforcement includes calls originating from a compromised investigator. Neither agent chooses the provider or issues grants.

## Handoff and disclosure

**D9. Bind grants to work, not the driver.** Closing a browser or changing the driver leaves the original work within its grant. A new instruction cannot change its inputs.
Changing scope, retrying, forking, or starting a child requires a fresh authorization decision. Automation needs a new verified event for a new attempt. A resumed run must recheck its remaining grant. Snapshots never carry grants or private evidence.

![Bob's new target is refused. Alice's original grant remains confined to the payments database.](assets/2026-12-21-external-capabilities/handoff.svg)

[Edit the handoff diagram](assets/2026-12-21-external-capabilities/handoff.drawio). Arrows point from caller to callee.

**Stop must survive a PostgreSQL outage.** The original human requester or a designated platform stop operator can cancel by grant ID. Operators can also stop unattended grants. The dedicated authenticated route must stay reachable when [broker readiness](../../../internal/app/broker.go#L497) fails. It needs neither a room lookup nor an audit write.

Before exposing a grant, the factory registers it in a shared Kubernetes stop record. Any replica can mark it stopped and request provider cancellation immediately. Acknowledge the stop only after the shared mark persists. Every replica checks the live record before dispatch, renewal and release. A missing or unreadable record blocks all three. Restoring PostgreSQL cannot clear a stop.

Expiry, permission loss, policy withdrawal and the kill switch use the same stop path. If cancellation cannot reach the worker, its lease expires within 30 seconds. A cloud session can outlive cancellation. An in-flight request can finish. Withhold late results and reconcile the outcome and stop record when storage returns.

**D6. Check the destination before releasing data.** The provider encrypts raw evidence in isolated storage with a mandatory deletion deadline. It authorizes and audits each read. Private work uses an approved model route. Its transcript never enters the shared event stream.

For `health-status-v1`, the adapter compares the latest complete minute's maximum RDS `DatabaseConnections` value with the versioned target's threshold. Missing or stale measurements produce no finding. The only field is `status`: `above_threshold` if the maximum exceeds the threshold, `normal` otherwise.

The provider and broker each check the same finding bytes, including whitespace, before parsing. Enforce `maxResultBytes` and compute SHA-256 over those exact UTF-8 JSON bytes. The factory forwards them unchanged. Reject duplicate or extra fields, trailing values, arbitrary strings and model-authored output. Raw evidence stays at the provider.

`room-history-v1` covers all present and future readers, including [administrators and sponsored users](../../../internal/humanapi/access.go#L45), [agents and watchers](../../../internal/policy/matrix/matrix.go#L87), retained history and [copies inherited by forks](../../../internal/store/fork.go#L33). A repository-only permission cannot authorize this audience. Withhold even a valid finding if any reader or reuse falls outside policy or cannot be verified.

The broker may publish a fixed sentence automatically for an allowed schema and destination. Hold exceptions for someone authorized to inspect and release. Apply the same checks to their selection. Slack, pull requests and notifications each need their own permission. Exclude raw evidence from briefs, forks, memory, traces and exports. Revocation cannot recall a published fact.

## Failure handling and audit

**D13. Record before dispatch.** A privileged operation is one gateway call or one isolated command attempt. Before enrolling a validation target, prove that independent audit records cover every permitted cloud and state API call inside the job. Correlate each call to the operation and worker identity. Refuse enrollment or suspend the binding if coverage is missing.
The provider must redeem the grant online through the factory. The broker checks revocation, consumes budget, reserves the operation ID, and appends the decision in one transaction. Only the winning worker may dispatch. Record the outcome and release decision before sharing any result. A local transaction cannot prove what a remote service executed.

Keep the restricted audit log separate from room history and merge grants. Use append-only events under [the store's access rules](../../../AGENTS.md#security-rules). Record UTC time, decision and reason, grant and operation IDs, bound identities and scope, policy and input digests, provider session or request IDs, result, and release destination. Exclude credentials, payloads, and free-form errors. Correlate with CloudTrail or Cloud Audit Logs where available.

| Failure | Required result |
| --- | --- |
| Authorization or durable audit storage unavailable | Block new calls. Request cancellation immediately, enforce lease expiry if unreachable, and withhold late results. Stop and revocation take priority over recording. Ordinary coding remains available. |
| Timeout, crash after reservation, or lost outcome write | Keep the reservation charged and unresolved. Reconcile by ID with the provider before retrying. Withhold unrecorded results. |
| Only external export fails | Alert and queue durably. Stop new privileged work before the bounded queue overflows. Preserve capacity for outcomes and revocations. |
| Release check fails or audience changes | Keep evidence private and show at most a policy-approved generic status. |

## Threat model and acceptance criteria

Trust the identity issuer, platform administrators, the broker and factory checks, and each isolated provider within its scope. A compromised provider can exercise its own role. Separate cloud trust paths limit that damage.

| Test | Observable acceptance criterion |
| --- | --- |
| Forge a request in chat, a test, or an issue. Replay a genuine alert. | No dispatch from text. One execution at most per alert. Only a distinct verified event can authorize an automated retry after reconciliation. |
| Register a shared account as disposable or point staging at a production role. | Neither target passes provider verification. No job starts. |
| Remove either opt-in, serve malformed policy, or change only a feature branch. | No grant, including with a previously valid ownership cache. Policy tools preserve valid bindings on round trip. |
| Request a class that triage rejected or replaced, then have an eligible developer request a check. | No grant for the submitted class, even if it matches a configured binding. |
| Substitute a second grant or operation with identical inputs on another replica. | Both approval and release fail. Only an identical replay returns the original receipt. |
| Run Alice's check, switch to Bob, then fork and retry. | Only the original target runs. Bob cannot redirect it, inspect evidence, or reuse the grant. |
| Request another team's resource or reuse a grant from another environment. | The provider refuses before calling AWS or Google Cloud. Neither agent can reach cloud credentials or instance metadata. |
| Change the reviewed SHA, module, workspace, or input. Let the requester approve. | Each case independently blocks the production plan. A correctly reviewed plan cannot apply. |
| Replace a worker after command start. Remove audit coverage for one allowed API. | No second command. The first attempt remains unresolved until reconciled. The incomplete target cannot enroll. |
| Offer a valid repository-only status to a broader room. | No shared event for administrators, sponsored watchers, agents, retained readers or forks. A status approved for the full audience can appear once. |
| Send duplicate keys or a 257-byte status that fits the 256-byte limit after normalization. | Both boundaries reject the original representation. No shared event. |
| Insert a unique marker in raw logs, tags, plan output, and model text. | Only authorized evidence readers see it. Search all shared destinations, replay, telemetry, and snapshots for the marker. |
| Race two workers, revoke during dispatch, and return a late result. | One dispatch at most. No subsequent call or late disclosure. Cancellation and eventual outcome remain distinguishable. |
| Interrupt storage before and after dispatch. Interrupt export alone. | Zero unaudited starts. Unknown work stays held. Export resumes without losing records. Stops work throughout. |
| Stop on another replica while PostgreSQL is down. Restore it before lease expiry. | Cancellation starts immediately. No replica renews, dispatches or releases. Recovery records the stop and eventual outcome. |

Run these cases on both reference providers in isolated test environments before enabling production. Verify the principal, target, and correlation IDs in independent provider logs. Rehearse disabling the feature and expiring retained evidence.

## Implementation plans

| Order | Deliverable | Decisions |
| --- | --- | --- |
| [1. Policy and opt-in](../plans/2026-12-21-external-capabilities-phase1-policy-plan.md) | Resolve a verified request without cloud access | D1, D3, D4, D7, D10, D11, D12 |
| [2. Grants and audit](../plans/2026-12-21-external-capabilities-phase2-grants-plan.md) | Reserve an operation once and recover uncertain outcomes | D3, D4, D7, D9, D11, D13 |
| [3. Private execution](../plans/2026-12-21-external-capabilities-phase3-providers-plan.md) | Isolate cloud reads, validation jobs, and evidence | D1, D2, D5 to D10, D13 |
| [4. Rooms and rollout](../plans/2026-12-21-external-capabilities-phase4-rooms-plan.md) | Connect verified callers and test the complete boundary | D1 to D13 |

<details>
<summary>Alternatives and precedents</summary>

| Alternative | Reason for the decision |
| --- | --- |
| Attach a cloud identity to each coding run | Repository code could use it. [Stripe Minions](https://stripe.dev/blog/minions-stripes-one-shot-end-to-end-coding-agents-part-2) isolate coding work from production. |
| Act as the current driver | Prompt attribution, as in [Ramp Inspect](https://builders.ramp.com/post/why-we-built-our-background-agent), does not authorize autonomous work or protect retained history. |
| Put all work in CI or embed cloud SDKs in the factory | A gateway supports interactive checks. Separate jobs isolate code execution. [GitHub Agentic Workflows](https://github.github.com/gh-aw/introduction/architecture/) likewise separates privileged jobs from the agent. |

</details>
