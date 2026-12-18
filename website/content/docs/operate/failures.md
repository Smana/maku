---
title: "Failures, alerts and the kill switch"
weight: 30
description: "Start from the symptom or the firing alert below to jump to the matching check, failure table or stop procedure."
diataxis: operations
aliases:
  - /docs/operations/failures/
---

Start from the symptom or the firing alert below to jump to the matching check, failure table or stop procedure.

| Symptom | Alert | Section |
|---|---|---|
| Broker unreachable, append errors, stalled room, stale JWKS or unposted verdicts | `RoomBrokerDown`, `RoomLogAppendErrors`, `RoomStalled`, `RoomAuthnJWKSStale`, `RoomVerdictsNotReachingGitHub` | [Room alerts](#room-alerts), [Common failures](#common-failures) |
| Runs stay `Pending` (`PreflightPending`) or fail `PreflightFailed`, run-controller or egress proxy down | `RunControllerPreflightFailing`, `RunControllerDown`, `EgressProxyDown`, `MakuEgressInstallClosedRefusal`, `AgentSandboxPodPending` | [The run controller's preflight](#the-run-controllers-preflight), [Run path alerts](#run-path-alerts) |
| Intake stops, GitHub unreachable, missing merger or intake Secret, refused `BindingsValid` | `AgentFactoryIntakeErrors`, `FactoryGitHubUnreachable`, `AgentFactoryRepositoryNotOwned` | [Factory alerts](#factory-alerts), [Factory failures](#factory-failures) |
| Merged PR reverted, regression detected, agent bypassed gate, ruleset missing `maku/merge-gate` | `AgentFactoryAutoMergeReverted`, `AgentFactoryMergeRegression`, `FactoryAgentMerged`, `FactoryMergeGateNotRequired` | [Factory alerts](#factory-alerts), [Escalated tasks and the kill switch](#escalated-tasks-and-the-kill-switch) |
| Small-change standard tasks miss 7-day latency objective | `MakuFactorySmallChangeSlow` | [Factory alerts](#factory-alerts) |
| Daily cap high, meter blind, unpriced model, ledger/gateway cost mismatch | `AgentFactoryDailyBudgetHigh`, `AgentFactoryMeterBlind`, `AgentModelUnpriced`, `AgentCostCrossCheckMismatch` | [Budget signals](#budget-signals), [Gateway alerts](#gateway-alerts) |
| A task stopped, held, or escalated: provider refusal, budget stop, closed issue | `AgentModelRefusalsHigh` | [Why a task stopped](#task-stops) |
| A live policy dropped to shadow, or shadow calls disagree with maintainers | `MakuFactoryPolicyDemoted`, `MakuFactoryShadowDisagreement`, `MakuFactoryPolicyDivergence` | [Operating merge policies]({{< relref "/docs/operate/merge-policies.md#demotions" >}}) |
| A routine stopped firing | `FactoryRoutinePaused`, `FactoryUpkeepBudgetExhausted` | [Operating routines]({{< relref "/docs/operate/routines.md#skips" >}}) |
| Burst of Slack `forge.push` decisions, failing card updates, or a dead Socket Mode connection | `SlackDecisionsSpike`, `SlackCardUpdatesFailing`, `SlackSocketDown` | [Slack alerts](#slack-alerts) |

```mermaid
flowchart TD
  start{"What do you see?"} -->|"an alert"| group{"Its rule group"}
  start -->|"one task stopped"| why["maku why &lt;room&gt;<br/>Why a task stopped"]
  group -->|"maku-rooms, maku-slack"| room["Broker probes, database,<br/>JWKS, room log"]
  group -->|"maku-run-path"| runp["Run-controller preflight,<br/>egress proxy, sandbox pool"]
  group -->|"maku-factory"| fac["Task status, App keys,<br/>ruleset, bindings, policies"]
  group -->|"maku-gateway, maku-budgets"| gw["Gateway errors, prices,<br/>meter, ledger"]
  room --> fix["Repair the dependency<br/>or rotate the Secret"]
  runp --> fix
  gw --> fix
  fac --> safe{"Is the fleet unsafe?"}
  safe -->|"no"| fix
  safe -->|"yes"| stop["kubectl create configmap<br/>agent-factory-stop"]
  why -->|"provider, budget, closed issue"| act["Act on the reason:<br/>recharge, retry, split, nothing"]
```

## Alerts

The umbrella chart renders them as one `PrometheusRule`, `maku`, with `monitoring.prometheusRule.enabled`
([observability]({{< relref "/docs/install/observability.md" >}})). It holds one group per component, each rendered only with its
component: `maku-rooms` (below), [`maku-factory`](#factory-alerts), [`maku-run-path`](#run-path-alerts),
[`maku-slack`](#slack-alerts) and [`maku-gateway`](#gateway-alerts), plus optional `maku-budgets` and
`maku-traces`. The VictoriaMetrics operator converts it to a `VMRule`. Every metrics rule is PromQL,
evaluated by promtool in `charts/agent-factory/tests/monitoring.sh`, and carries two annotations:
`runbook_url`, this page's section for its group, and `dashboard`, the Grafana path to its panel.
`AgentCacheMarkerMissing` is LogsQL in `VMRule/maku-logs`, rendered with the VictoriaLogs datasource.

| Value | Default | What it does |
|---|---|---|
| `monitoring.prometheusRule.enabled` | `false` | Renders the rule |
| `monitoring.prometheusRule.labels` | `{}` | Added to the rule, for a Prometheus whose `ruleSelector` wants them |
| `monitoring.prometheusRule.disabled` | `[]` | Alert names left out, for an install that keeps its own variant. A name no group holds fails the render |
| `monitoring.prometheusRule.kubeStateMetrics` | `false` | Renders the rules on kube-state-metrics: `AgentSandboxPodPending`, the [Repository conditions]({{< relref "/docs/install/observability.md#repository-conditions" >}}) |
| `monitoring.prometheusRule.docsURL` | the release's `docs/` on GitHub | The base of each `runbook_url` |
| `monitoring.alsoCover` | `[]` | Covers `rooms`, `run-path`, `gateway` or `slack` installed by another release |
| `monitoring.rateLimit.domain`, `.podPrefix` | empty | Renders the rate-limit and token-budget rules |
| `monitoring.traces.collectorJob` | empty | Renders `AgentTraceCollectorDropping` |
| `monitoring.dashboards.logs.type` | empty | `victorialogs` renders `VMRule/maku-logs` |

### Room alerts

Group `maku-rooms`, with `maku.enabled`. The `up` selectors read the job the chart's `ServiceMonitor`
sets, `room-broker`, in the release namespace.


Every alert in `maku-rooms` and its first step are listed in [Room alerts]({{< relref "/docs/reference/alerts.md#room-alerts" >}}).

Bridge logs:

```bash
kubectl logs -n agents -l agents.ogenki.io/run-id=<runId> -c room-bridge
```


### Factory alerts

Group `maku-factory` of the chart's [`PrometheusRule`](#alerts), with `maku-factory.enabled`.


Every alert in `maku-factory` and its first step are listed in [Factory alerts]({{< relref "/docs/reference/alerts.md#factory-alerts" >}}). No series, no alert: on a release without a gauge the expression is empty, so a rule is safe to ship ahead of it.

When `MakuFactorySmallChangeSlow` fires, open **Where a run's time goes** on the factory dashboard to separate model (`maku_factory_run_step_seconds`), repo (`install`, `checks`), and cluster (`boot`) time.

### Run path alerts

Group `maku-run-path`, with `maku.runController.enabled`. The `up` selectors read the jobs the chart's
`PodMonitor`s set, `run-controller` and `egress-proxy`.


Every alert in `maku-run-path` and its first step are listed in [Run path alerts]({{< relref "/docs/reference/alerts.md#run-path-alerts" >}}).

### Slack alerts

Group `maku-slack`, with `slack.enabled`. They are aggregates: no user, room or approval label.


Every alert in `maku-slack` and its first step are listed in [Slack alerts]({{< relref "/docs/reference/alerts.md#slack-alerts" >}}).

### Gateway alerts

Group `maku-gateway`, with `maku-gateway.enabled` or `gateway` in `monitoring.alsoCover`. Rules use
agentgateway's own names on `monitoring.gateway.name` and `.namespace`. `AgentGatewayCostUnpriced`
and the cost cross-check need a priced catalog; the cross-check also needs the factory's ledger and
`meter.url`.


Every alert in `maku-gateway` and its first step are listed in [Gateway alerts]({{< relref "/docs/reference/alerts.md#gateway-alerts" >}}).

## Common failures

| Symptom | Cause | Fix |
|---|---|---|
| Broker `CrashLoopBackOff` right after a config change | The config file failed strict parsing (unknown key, a `subPattern` without one capture group) | Read the first log line, fix `room-broker-config` |
| Broker never passes `/startupz` | The Atlas migration has not run: CNPG has not created the login roles yet, or `atlasSchema.ref` names a branch that is gone | `kubectl get atlasmigration -n agent-system`; the operator retries once the roles exist. Point `ref` at the broker image's release tag |
| Bridge `hello` gets `503 no_room` | The `Room` has not been reconciled, so its row does not exist | `kubectl get room -n agent-system <id>`; the bridge retries |
| Bridge gets `503 log_unavailable` | The database is down or refused the call | `kubectl get cluster -n agent-system xplane-rooms-cnpg-cluster` |
| Bridge gets `401 unauthenticated` | Wrong audience, an issuer not in `runIssuers`, or the broker cannot fetch the JWKS | Check the run's `room-token` audience (`room-broker`), the issuer, and the broker's egress to the JWKS host |
| Bridge gets `403 run_not_live` | The run is terminal, revoked or deleted, or the watch has not seen it yet | Expected at the end of a run; otherwise check `kubectl get agentrun -n agents` |
| Bridge gets `409 room_busy`; the log has `limit{concurrent_run}` | A second run joined a room whose first run is still live | Nothing to do: its harness waits behind `room-bridge gate`. If the room is still busy after 3 minutes, the pod fails before the harness runs and the run ends `room_busy`. The holder frees the room once its run ends |
| A room run's pod is `Init:Error`; `room-bridge gate` logs `the room refused this run` | The room stayed busy for 3 minutes, or is sealed | Expected. Start the run again once the holder has ended |
| Bridge gets `410 sealed` | The room is closed or full | Start a new room; a full room means a run far beyond normal size |
| A room run's pod waits in `ContainerCreating` | The `room-broker-ca` Secret is not in `agents`: the bridge mounts it, and the mount is not optional | `kubectl describe pod -n agents <pod>` names the missing Secret; `kubectl get externalsecret -n agents room-broker-ca` |
| Bridge refuses to start: URL not `https://`, or no CA in the file | The composition is older than the bridge's TLS requirement | Pin a composition package that mounts `room-broker-ca` and sets `BROKER_CA_FILE` |
| Bridge logs `x509: certificate signed by unknown authority` | The CA it trusts is not the one that signed the broker's certificate | Compare `room-broker-ca` with the `openbao` issuer's CA |
| JWKS or identity-provider calls time out on one cluster only | A port-scoped egress rule to the cluster's own gateway is dropped by the socket-LB hairpin | Keep the `toEntities: [all]` rule without ports |
| A run ends `agent_error`; the harness log has `agent-run error: LLMServiceUnavailableError` | The model path failed three times in about 30 s: a provider or gateway outage, not one blip | The harness's `agent-run model retry` lines show the attempts. Retry policy: [harness README](https://github.com/Smana/maku/blob/main/images/maku-harness/README.md#model-errors). A `429` is never retried: check the run's budget first |
| A run ends `pod_lost` | The pod died before the harness finished and before its deadline | Expected for evictions; `deadline` means it hit `maxMinutes` |
| `RoomStalled` | The run is silent: a stuck harness, or a bridge that lost the broker | Bridge logs; the harness's step log in VictoriaLogs |
| Broker, `migrate` or the retention job exits at start with `Maku needs 16 or later`, `connected as`, `bypasses row-level security` or `create the login roles` | The database is not one the log may run on: a server below 16, a DSN Secret holding another role's credentials, or a role with `SUPERUSER`, `BYPASSRLS` or membership in `rooms_owner` | Fix the server or the role as [the database]({{< relref "/docs/install/database.md#three-roles-one-dsn-secret-each" >}}) says; nothing was written |
| Broker exits at start with `the schema is at <v>, this broker needs <w>` | The schema is behind the broker's image, and nothing migrated it | Set `broker.database.ownerSecret` so the `migrate` init container runs, or let the Atlas operator apply the image's release first |
| Broker exits at start with `rooms_broker cannot read the migration ledger` | The broker's role cannot read the ledger: an Atlas operator's, never adopted, or a revoked grant | Set `broker.database.ownerSecret`: `migrate` adopts the ledger and grants the read ([a ledger the broker cannot read]({{< relref "/docs/install/database.md#a-ledger-the-broker-cannot-read" >}})) |
| `migrate` refuses the Atlas operator's ledger (`nothing was adopted`) | The operator's revisions are not exactly the first shipped files, complete and with their hashes, or `rooms_owner` cannot read `atlas_schema_revisions` | Let the operator finish or repair its revision, or grant `rooms_owner` `USAGE` and `SELECT` on that schema; then restart the pod |
| A migration that builds an index `CONCURRENTLY` failed, or `\d events` in `psql` shows an index `INVALID` | `CREATE INDEX CONCURRENTLY` runs outside a transaction: a failure leaves an `INVALID` index behind, and the re-run refuses with "already exists" | As `rooms_owner`, `DROP INDEX CONCURRENTLY <index>;` for the index the migration names, then let the migration run again |
| A run of the `maku.ogenki.io` kind waits Pending, condition `Ready` reason `PreflightPending` | The run controller's [preflight](#the-run-controllers-preflight) has no result yet, or a check holds runs (a git Secret not yet filled, the egress proxy still starting) | The condition's message names the check. It clears by itself once the check passes |
| A run ends Failed, condition `Invalid` reason `PreflightFailed` | A preflight check refuses runs: the RuntimeClass is missing, or the CNI does not enforce NetworkPolicy | The message names the check and its fix. Runs that already have a pod are untouched; start the refused run again once `maku_run_controller_preflight_passed` is 1 |
| A run waits Pending, reason `SandboxPending`, or ends Failed, reason `SandboxUnavailable` | No sandbox node started the preflight's probe pod in time: the pool scaling from zero, a node starting, or a pool that cannot grow | It clears when the pool comes up. After 10 minutes the run ends, no pod created; the factory runs it again once. The probe pod's events say why: `NotTriggerScaleUp` names why no node comes |
| A run waits Pending, reason `QuotaExceeded` | The runs namespace's ResourceQuota `runs` is full: a safety net behind the factory's slots | Nothing to do: it is retried every 30 s. Raise `runsQuota.hard` if the factory's slots are larger than the quota |
| Verdicts stay in the room, `maku_rooms_verdict_posts_total{result="error"}` rises | GitHub is failing or refusing the App's key: each verdict backs off from 15 s to 15 min, and a tick stops after two failures in a row | The broker's `verdict not posted yet` logs; the key at `agents/factory-app`. A verdict older than 24 h is recorded as `verdict_not_posted{reason: expired}` |

## The run controller's preflight

The run controller of the `maku` chart proves the cluster can hold a run before it starts one, at
start and every 10 minutes. A check that cannot decide (the apiserver unreachable) keeps the last
result; one that may cure itself right after install is retried from 10 s, doubling.

| Check | Passes when | When it does not |
|---|---|---|
| `runtimeClass` | The sandbox RuntimeClass exists (skipped under `sandbox.unsafeAllowRunc`) | Failed: new runs are refused, `RuntimeClass "<name>" not found` |
| `gitSecrets` | a laptop's PAT, `gitSecret`, when set (demo only), exists with a `token` key | Waiting: new runs stay Pending with the message |
| `network` (`networkPolicies.mode kubernetes`) | A probe pod, `<namePrefix>preflight-<8 characters>` in the runs namespace, held by a run's own NetworkPolicy under the sandbox class, reaches the broker's 8443 and CONNECTs `github.com:443` through the egress proxy, and three denied targets each time out or are refused twice, 3 s apart: the broker's 9090, the apiserver (`kubernetes.default.svc:443`) and `github.com:443` dialled directly. The last two only the run's egress rules deny, so a CNI that enforces ingress alone fails | A denied target answered: Failed, `deny <host:port> connected: the CNI does not enforce NetworkPolicy`, checked again in 10 minutes. A positive control failed (the proxy or the broker still starting): Waiting, retried soon. The probe pod did not start: Failed, `the probe pod did not start under RuntimeClass "<name>" within <bound>: <its last event>`, retried soon. The bound is 10 minutes while the autoscaler has triggered a scale-up for it or a node is starting it, else 2 minutes (a later `NotTriggerScaleUp`, a `FailedCreatePodSandBox`) |

- **Before the first result** new runs wait Pending, `PreflightPending`, retried every 10 s.
- **A refusal** ends a new run Failed, condition `Invalid`, reason `PreflightFailed`, with the
  check's message. A run that already has a pod is never refused.
- **A probe pod that did not start** holds new runs Pending, `SandboxPending`, for 10 minutes
  from their creation, then ends them `SandboxUnavailable`; `/preflight` says `run_path_sandbox`.
  The probe and a run pod both take the RuntimeClass's scheduling (GKE Sandbox's toleration and
  selector) and nothing else, so a probe that schedules proves a run will. A new node's startup
  taints are tolerated by neither: they clear, and the probe waits.
- **The gauge** `maku_run_controller_preflight_passed{check}` is 1 while a check passes and 0 while
  it refuses; the run controller logs `preflight passed` and `preflight failed: <check>: <message>`
  once per change.
- **The probe pod** is deleted after each verdict, and leftovers from an earlier process before the
  next. The egress proxy logs its CONNECT as `allow run=preflight github.com:443`.


## Factory failures

| Symptom | Cause | Fix |
|---|---|---|
| `maku_factory_github_up` is 0; factory loops log GitHub errors and no task advances, while the replicas stay `Ready` | GitHub is down, or the App key is refused. Readiness ignores GitHub on purpose: unready replicas would serve nothing more, and the PDB's `unhealthyPodEvictionPolicy: AlwaysAllow` (Kubernetes 1.27+) never blocks a drain either way. The gauge is 1 while any GitHub call succeeded in the last 3 minutes, on each replica, and `FactoryGitHubUnreachable` (`maku_factory_github_up == 0` for 10m) pages on it | Check GitHub's status and the App key (`agent-factory-github`); the loops recover by themselves when GitHub returns |
| Factory `CrashLoopBackOff`; the log says `merger App key ... is missing` | The Secrets are hard prerequisites whenever any merge policy is `live` or `shadow` (deciding it reads checks through the merger): the optional mount lets the pod start, and the binary then refuses, so a missing key is a crash loop with a clear log line, no longer `ContainerCreating` | Create the `agent-factory-merger` Secret (keys `app_id`, `private_key`), or turn every class off: with none live or in shadow the key is optional and the merger fails closed. A task at the merge gate then waits for a maintainer (`merge_gate_off`) |
| `maku_factory_intake_errors_total{source="dead-links"}` rises and no dead-links task starts | The detector's `findings.json` was malformed, out of shape (a path or URL the task may not hold, an archive that is no snapshot of its URL), or over 1 MiB and up to 4 MiB: the run pair is refused once, logged and counted. An artifact over 4 MiB is a plain read error instead: retried every minute and not counted | Fix the detector workflow; the next run pair is weighed. A run pair is weighed once, so a maintainer's re-run of a run (a new attempt) also forces a new look |
| The factory logs `has no artifact "findings"` every minute for the dead-links schedule | The detector run uploaded no `findings` artifact, or it expired, or the merger App lacks `actions: read` or egress to `productionresultssa*.blob.core.windows.net` | The workflow must upload `findings.json` on every run, `[]` when clean; grant the merger App `actions: read`; allow the egress host |
| Factory `POST /intake/runlore` answers `503 intake_unconfigured`; `maku_factory_intake_errors_total{source="runlore"}` rises and the log warns once a minute | The `agent-factory-intake` Secret is absent or empty (the mount is optional): the intake refuses everything instead of running open. It is a hard prerequisite whenever RunLore is meant to feed the factory | Create the Secret (key `token`); the token is re-read per request, no restart |


### Refused merge policy bindings

When a `Repository` reports `BindingsValid: False` ([refused bindings]({{< relref "/docs/operate/merge-policies.md#merge-policy-bindings" >}})), each refused binding carries one of these reasons:

| Reason | Means | Fix |
|---|---|---|
| `MissingRef` | No served `MergePolicy` has the binding's name, or the policy was refused with no generation served before | Apply the policy, or fix the refused one (`kubectl describe mergepolicy`) |
| `MissingParameter` | The policy `requires` a parameter the binding does not set, or `monitor.flux` without `spec.merge.fluxSource` | Set it on the binding, or `fluxSource` on the `Repository` |
| `ParameterTwice` | A fill-once parameter (`companionFiles`, `requiredLabel`, `oracleWorkflow`) is set by the policy and the binding | Remove one |
| `OverPolicy` | A cap above the policy's | Lower it, or raise the policy's |
| `GuardrailMismatch` | A cap above `mergeGuardrails` | Lower it |
| `Unbounded` | Bound `live` or `shadow`, the resolved class has neither `allowedFiles` nor a `diffShape` | Set `allowedFiles` on the policy or the binding, or a `diffShape` on the policy |
| `AmbiguousAdoption` | Two adopted bindings of one shape share a login and an overlapping branch prefix: the later in the list is refused, and keeps no last class | Narrow one, or unbind it |
| `Invalid` | The resolved class fails the class rules (`semver-minor` bound `live`, `testFirst` without `merge.contractCheck`, a workflow below its floor) | The message names the rule |


## Budget signals

The budget model is in [Budgets]({{< relref "/docs/reference/budgets.md" >}}); every budget series,
the ledger and the per-person rollout are in [Budgets and the ledger]({{< relref "/docs/operate/budgets.md" >}}).
The quick reads:

| Signal | Meaning | Do |
|---|---|---|
| A tier sets `runUSD` or `taskUSD` and its model has no price | The rollout fails: an unpriced run would cost $0, and $0 never reaches a cap | Add the model to `meter.prices` |
| `maku_factory_run_budget_fallbacks_total{why="unpriced"}` | A served model has no price, so the run or task is held to its token cap (`run capped in tokens` in the log) | Price the model |
| `maku_factory_run_budget_fallbacks_total{why="untyped"}` | `meter.query` lacks the `gen_ai_token_type` grouping: no run can be priced | Fix `meter.query` |
| `maku_factory_meter_unpriced_model_runs_total{model}` rises | A backend pins a model the price table lacks | Add its price |
| `maku_factory_run_revocations_total{reason, limit}` | A cap revoked a live run; `limit` names it (`run-usd`, `task-usd`, `fleet`, `principal-day`, ...) | Read the task's room: a run stopped at its own cap saved its branch ([below](#task-stops)) |
| `reason="budget-principal-shadow"` | Per-person caps in shadow: a run admitted past a day | Zero false refusals for a week, then enforce |
| `reason="budget-person"` | A task escalated because its person's day is spent | Wait for 00:00 UTC, or a maintainer retries on their own budget |

## Why a task stopped {#task-stops}

Start with `maku why <room>`: it names the cause in words, the next step, and the last run. The
same reason is on the issue comment, in the room's Now band and on the `Task`
(`status.reason`). The ones an operator is asked about most:

| Reason | What happened | What to do |
|---|---|---|
| `model_unavailable_billing`, `_auth`, `_quota` | The model provider refused the run: an empty wallet, a rejected key, a spent quota. This is a platform condition, not the agent's error: the task is held and the same work runs again after 1, 2, 4, 8, 16 then 30 minutes; the seventh refusal in a row escalates. A **reviewer** refused this way is held the same way and asked again, instead of ending with no verdict. `maku_factory_model_refused_total{cause, role}` counts each one | Recharge the account or rotate the key; the held task resumes by itself. Retry an escalated one with `/factory retry` |
| `budget-run` | The run reached its cap. It was warned at 80 % to wrap up, unless one response passed the cap, then the harness stopped it and pushed its work to `agent/<task>` | A maintainer comments `/factory retry`: the next run is told to read the room and continue from the saved branch, not start over |
| `budget-run`, twice | Two runs of the task stopped at their cap | The issue comment advises a split: the task is too large for one run. Split it; the branch keeps what was done |
| `stalled` | The run made no commit within its step limit, or a judge continuation added none | Narrow the issue (file, expected result), then retry. A stalled run's work is saved and continued the same way |
| A stopped run with an open pull request | The run stopped at its cap or stalled after opening a pull request | The reviewer still reads it when the factory can vouch for the head (its own pushes, the commit trailers). If it cannot, the pull request stays for a person and the task escalates |
| `issue_closed`, `issue_deleted` | The issue was closed (or deleted) on GitHub before the task opened a pull request | Nothing: the task stops and spends nothing more. Once a pull request exists, closing the issue does not stop it; the room gets one note |
| `approved_early` | A maintainer approved the head under review (`maku approve`, or on GitHub), so the reviewer was stopped to save its spend | Nothing: the gate merges on the approval |
| `budget-task`, `budget-family` | What is left of the task's (or the split family's) budget is less than a whole run | Split the issue, or start it again on a workflow with a larger ceiling |
| `budget-person`, `budget-upkeep` | The person's (or routines') day is spent | Wait for 00:00 UTC |
| `review_rounds_exhausted` | The reviewer still asked for changes after the last round | Read the verdict; retry if it is right, else review and merge yourself |

What a developer sees for each one is in
[When things go wrong]({{< relref "/docs/use/workflow/when-things-go-wrong.md" >}}) and
[when the factory waits for you]({{< relref "/docs/reference/narration.md#when-the-factory-waits-for-you" >}}).

## Escalated tasks and the kill switch

An escalated task waits for a maintainer for `caps.escalatedHours`, then ends
`escalation_expired` ([escalation]({{< relref "/docs/concepts/factory.md#escalation-reminders-and-stale-tasks" >}})).

When the fleet itself is unsafe (runs misbehaving, a gate letting through what it should not, a
provider bill running away), stop everything with one object, kept out of Git so GitOps never
reverts it:

```bash
kubectl create configmap agent-factory-stop -n <factory namespace>   # engage
kubectl delete configmap agent-factory-stop -n <factory namespace>   # lift, once it is safe
```

Within seconds every open task ends `Stopped` (`kill_switch`), every live run is revoked and
deleted, and label, routine and RunLore intake and `POST /v1/runs` answer `503`; `factory/stop` and
`factory/revert` keep working. `maku_factory_kill_switch_engaged` is 1 and
`AgentFactoryKillSwitchEngaged` fires. A maintainer can engage the same stop by labelling the
control issue `factory/stop` ([the kill switch]({{< relref "/docs/concepts/factory.md#the-kill-switch" >}})).
To stop one task only, annotate its `Task` with `agents.ogenki.io/stop: "true"`, or let its
author use **cancel task** in the room or `maku cancel <task>`.
