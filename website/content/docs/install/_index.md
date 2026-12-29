---
title: "Install on your cluster"
linkTitle: "Install"
weight: 40
description: "Install the agent factory on a Kubernetes cluster your platform team runs, with your own identity provider, Secrets tooling and GitOps controller."
diataxis: how-to
---

Install the agent factory on your own cluster, with your identity provider, Secrets tooling and GitOps controller. On a laptop, run the [quickstart]({{< relref "/docs/get-started/quickstart.md" >}}); for a small team on k3d, see [local k3d multiplayer]({{< relref "/docs/install/k3d-multiplayer.md" >}}); for a pilot without an external database, start with the [Tier-1 pilot]({{< relref "/docs/get-started/pilot.md" >}}).

An install is one factory: one namespace, two GitHub Apps, one database and the repositories
it serves. `maku install --print` writes plain manifests for review; apply them with Helm, Flux or
Argo CD. Optional capabilities (Projects, routines, browser, OpenCode, Slack, skill recommendations) are
[feature switches]({{< relref "/docs/install/features.md" >}}) turned on afterwards.

![_Index. room-broker; agent-factory; run-controller; maku-bridge; model-gateway; rooms-web-proxy; factory-slack-app; sandbox actors: harness, zero secrets (pod fallback: run pods); Postgres 16+: rooms-db or yours; model providers; GitHub; OIDC issuer; rooms-web-proxy to room-broker: signed-in requests; factory-slack-app to room-broker: chat API; agent-factory to run-controller: AgentRun; and 9 more](/images/diagrams/docs-install-section-index.svg)

The factory never takes a webhook: it polls GitHub. Only the web front door, and Slack under
`transport: events`, need a route ([exposure]({{< relref "/docs/install/exposure.md" >}})).

## Which release {#stable-release}

{{< stable >}}

[What stable means]({{< relref "/docs/operate/upgrading.md#stable-releases" >}}).

## What you bring

Each seam is something your cluster or organization provides. The chart's defaults are
production: every render validates enabled seams and fails naming any missing key and its doc ([from the demo to production]({{< relref "/docs/operate/upgrading.md#from-the-demo-to-production" >}})).

| Seam | Required | You bring | The chart's default | Without it |
|---|---|---|---|---|
| Kubernetes 1.30 or later, with a CNI that enforces NetworkPolicy | yes | the cluster | `maku.networkPolicies.mode: kubernetes`; `cilium` on Cilium | the run-controller's preflight refuses runs |
| Sandbox runtime | yes | Agent Substrate worker pools (gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`), or a gVisor/Kata RuntimeClass for `pod` mode fallback ([sandbox nodes]({{< relref "/docs/install/sandbox-nodes.md" >}})) | Agent Substrate (`pod` mode fallback: `gvisor`) | the preflight refuses runs |
| Postgres 16 or later | yes | bundled Postgres ([pilot]({{< relref "/docs/get-started/pilot.md" >}})) or external Postgres (`maku db bootstrap` / `cnpg`, [the database]({{< relref "/docs/install/database.md" >}})) | `postgres.enabled: false` (Tier-2 external) | the render fails |
| An OIDC issuer | yes | the issuer, a web client, a CLI client and a groups claim ([identity]({{< relref "/docs/install/identity.md" >}})) | `preset: generic`, `tokenUse: id` from `maku install --print`; unset, `zitadel` | nobody can sign in |
| GitHub account link | yes, for members | a GitHub OAuth client Secret and oauth2-proxy callback skip ([GitHub account link]({{< relref "/docs/install/github-link.md" >}})) | off | members see no rooms and cannot start tasks |
| Two GitHub Apps | yes | created by `maku install --print` ([GitHub Apps]({{< relref "/docs/install/github-apps.md" >}})) | the merger folded into the factory App | no work starts |
| Model provider keys | yes | one Secret per provider, read only by the model gateway ([model gateway]({{< relref "/docs/install/gateway.md" >}})) | `model.mode: gateway` | runs fail at the gateway |
| Exposure of the web | yes, for people | a Gateway or an IngressClass, and its TLS ([exposure]({{< relref "/docs/install/exposure.md" >}})) | `expose.mode: none` | the web is reachable by port-forward only |
| The Slack App | no | a Slack App and its Secrets; a public `POST /slack/events` only under `transport: events` ([Slack App]({{< relref "/docs/reference/slack.md#install" >}})) | off (`global.slack.enabled`) | MCP, the CLI and the web only |
| RunLore's knowledge MCP | no | its endpoint ([integration]({{< relref "/docs/install/integration.md" >}})) | unset | no knowledge-base lookups for triagers |
| External Secrets Operator | no | a ClusterSecretStore ([install Secrets]({{< relref "/docs/install/install-secrets.md#externalsecrets" >}})) | off | create the Secrets another way |
| The prometheus-operator CRDs, Grafana's dashboard sidecar | no | the CRDs, the sidecar ([observability]({{< relref "/docs/install/observability.md" >}})) | off | metrics only: no scrape objects, alerts or dashboards |
| A meter | yes, outside the demo | a Prometheus-compatible URL holding agentgateway's metrics | none | the factory refuses to start |

## Write the install: `maku install --print`

```bash
maku install --print --out ./maku-install
```

It asks one question per seam (or reads `--answers FILE` in CI), validates answers against the chart schemas, optionally creates both GitHub Apps (`apps.create`), and writes `values.yaml`, `crds/values.yaml`, `factory/`, `github/`, `secrets/` (mode `0700`, never overwritten), `gitops/` and `README.md` ([generated install directory]({{< relref "/docs/reference/support.md#generated-install-directory" >}})). Add repositories later with `maku repo add owner/name` ([Onboard a repository]({{< relref "/docs/use/repositories/onboard-a-repository.md" >}}), [CLI]({{< relref "/docs/use/interfaces/cli.md" >}})).

## Apply it

Apply in order: the CRD chart, agentgateway's CRDs outside Helm (too large for a release), Secrets, the umbrella (CRDs skipped), then factory objects and the ruleset.

### Plain Helm

```bash
helm install agent-factory-crds oci://ghcr.io/smana/charts/agent-factory-crds --version <version> -n maku --create-namespace
kubectl apply --server-side -f config/agentgateway        # from a checkout of the same tag
kubectl apply -n maku -f secrets/                         # after filling secrets/templates/
helm install agent-factory oci://ghcr.io/smana/charts/agent-factory --version <version> -n maku -f values.yaml
kubectl apply -n maku -f factory/
bash github/apply-ruleset.sh
helm test agent-factory -n maku
```

The written `README.md` holds these lines, filled in.

### Flux or Argo CD

`gitops/flux.yaml` holds the two `OCIRepository` sources, the CRD chart's `HelmRelease`, a
`Kustomization` of `config/agentgateway` with `prune: false`, and the umbrella `HelmRelease`
(`dependsOn` the CRDs, CRDs `Skip`, `spec.test.enable: true` runs the preflight). `gitops/argocd.yaml`
holds three `Application`s in sync waves: the CRD chart, agentgateway's CRDs (`Prune=false`), then the
umbrella (`skipCrds: true`); Argo CD runs no Helm test, so run it by hand. Commit `secrets/`
through your Secrets tooling, never as files.

## Check it: the preflight

`maku.preflight.enabled` and `maku-factory.preflight.enabled` (on by default) render a Helm test hook and a suspended CronJob. Each check logs a JSON line and fails closed (`undecided` fails; `preflight.strict: true` fails on warnings):

```bash
helm test agent-factory -n maku
kubectl -n maku create job --from=cronjob/agent-factory-preflight preflight-now   # Argo CD
maku preflight --namespace maku --release agent-factory                            # adds outside route checks
```

Pass `--json` in pipelines, `--no-outside` to skip client-side route probes, or run `maku repo check owner/name` for one repository ([CLI permissions and checks]({{< relref "/docs/reference/support.md#preflight-cli-permissions-and-checks" >}})).

The checks, generated from `internal/preflight`:

<!-- preflight:begin -->
| Check | Seam | Runs in | What it checks | Fails with | Warns with |
|---|---|---|---|---|---|
| `kubernetes` | cluster | pod | the server version is 1.30 or later | `kubernetes_too_old` |  |
| `crds` | cluster | pod | the six maku CRDs at the chart's served versions, and each CRD the values need (agentgateway's, Gateway API's, prometheus-operator's, ESO's) | `crd_missing`, `crd_version` |  |
| `runtimeclass` | sandbox | pod | the RuntimeClass sandbox.runtimeClassName names exists | `runtimeclass_missing` | `unsafe_allow_runc` |
| `secrets` | secrets | pod | each Secret of the registry the values enable exists, with its documented keys | `secret_missing`, `secret_key_missing` |  |
| `run-path` | network, sandbox | run-controller | the run-controller's preflight: RuntimeClass, git Secrets, the CNI probe, the gateway | `run_path_runtimeclass`, `run_path_git_secrets`, `run_path_network`, `run_path_sandbox`, `run_path_gateway` | `network_policy_none`, `substrate_s3_shared_snapshot_role` |
| `database` | postgres | broker | the three DSNs: reachable, Postgres 16 or later, roles without BYPASSRLS, the schema current | `db_unreachable`, `db_too_old`, `db_role_bypasses_rls`, `db_wrong_role`, `db_schema_behind`, `db_schema_ahead`, `db_ledger_unreadable` |  |
| `oidc` | identity | broker, factory | discovery answers, its issuer matches, the JWKS fetches | `oidc_discovery`, `oidc_issuer_mismatch`, `oidc_jwks` |  |
| `github-link` | identity | broker | the GitHub link's OAuth client authorizes, and its callback is the web host's | `link_client`, `link_callback_mismatch` |  |
| `apps` | github | factory | each served repository has both App installations, with their grants | `app_not_installed`, `app_permission_missing` |  |
| `merge-gate` | github | factory | the default branch's ruleset requires maku/merge-gate from the posting App | `merge_gate_not_required` | `merge_gate_rules_unread` |
| `private-code` | github | factory | each private repository has privateCode.acknowledged: without it, it is refused new tasks | `private_code_unacknowledged` |  |
| `models` | models | broker, run-controller | the planner, the classifier and one run alias per listener answer a one-token completion | `model_unreachable`, `model_refused` |  |
| `knowledge` | runlore | broker | tools/list lists kb_search and kb_get within the timeout | `knowledge_unreachable`, `knowledge_tools_missing` |  |
| `verification` | runlore | factory | a principal with verification: true hears of merges, and a class awaits its verdict | `verification_webhook_missing` | `verification_not_monitored`, `verification_webhook_unread` |
| `exposure` | exposure | factory, cli | no route reaches the broker around the proxy; each host resolves and answers | `broker_exposed_around_proxy`, `host_unresolved`, `route_unanswered`, `slack_route_too_wide` |  |
| `tracing` | observability | run-controller | the collector's OTLP port accepts a run's connection | `collector_unreachable` |  |
| `routines-ui-write` | cluster | factory | routines.uiWrite off for GitOps repositories | `ui_write_check_failed` | `ui_write_gitops_managed` |
<!-- preflight:end -->

## Private code

A `Repository` serving private code needs `spec.privateCode.acknowledged: true` (its code is sent to the configured models, usually SaaS):

```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: Repository
metadata: {name: platform}
spec:
  factoryRef: production
  repository: acme/platform
  privateCode: {acknowledged: true}   # true or absent: false is refused
```

Every 5 minutes the factory reads visibility through the factory App; `private`, `internal` and a
failed read all count as private code. Without it, running tasks finish and new work is
refused: see the `PrivateCode` condition, the `private-code` preflight check and the install
banner ([private code surfaces]({{< relref "/docs/reference/support.md#private-code-surfaces" >}})). Planning into a private repository also needs the planner's internal route ([private repositories]({{< relref "/docs/install/github-apps.md#private-repositories" >}})). Demo mode and [multi-repository coordination]({{< relref "/docs/concepts/multi-repository.md" >}}) remain public-only.

## Upgrading

See [upgrading]({{< relref "/docs/operate/upgrading.md" >}}) for changes by release, and [install support and cluster reference]({{< relref "/docs/reference/support.md" >}}) for the support floor and several installs per cluster.
