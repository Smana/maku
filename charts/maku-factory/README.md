# maku-factory chart

Deploys the agent factory: two replicas of the `maku-factory` controller (Deployment `agent-factory`) behind a
PodDisruptionBudget, RBAC in two namespaces (a Role in the release namespace and a Role in
`config.runs.namespace`, default `agents`, `templates/rbac.yaml`). It ships no CRD: install
[agent-factory-crds](../agent-factory-crds/README.md) first, which carries the `Task`, `Factory`,
`Repository`, `MergePolicy` and `Routine` CRDs (v0.49.0 removed this chart's `crds/`). It ships as
`oci://ghcr.io/smana/charts/maku-factory`, at the version of the release tag.

Install it only after the secrets below exist in the release namespace. The factory's behaviour
is described in [docs/factory.md](https://maku.build/docs/concepts/factory/).

## Prerequisites

| Secret (value) | Default name | Keys | Mounted at (`templates/deployment.yaml`) | Used by | Required |
|---|---|---|---|---|---|
| `apps.factory.existingSecret` | `agent-factory-github` | `app_id`, `private_key` (the factory App, from the `agents-secrets` store) | `/etc/agent-factory-github`, mode 0440 | `config.github.appIDFile`, `config.github.privateKeyFile` | Yes: the mount is not optional |
| `apps.merger.existingSecret` (with `apps.merger.mode: separate`) | `agent-factory-merger` | `app_id`, `private_key` (the merger App: arming, reverts, checks) | `/etc/agent-factory-merger`, mode 0440, optional | `config.github.mergerAppIDFile`, `config.github.mergerKeyFile` | **Hard prerequisite** when any merge class is live or in shadow (see below). None with `apps.merger.mode: factory` |
| `apps.agents.existingSecret` | none | `app_id`, `private_key` (the agents App: each run's token and the publisher's) | `/etc/agent-factory-agents`, mode 0440 | `config.github.agentsAppIDFile`, `config.github.agentsKeyFile` | With `runTokens.enabled` |
| `brokerCASecret` | `openbao-ca` | `ca.crt` (the broker's CA) | `/etc/agent-factory/openbao-ca` | `config.broker.caFile` | Yes |
| `oidcSecret` | `agent-factory-oidc` | the ZITADEL client ids the API accepts tokens from (`rooms-proxy`, and the CLI's, formerly `roomctl`): ids, not secrets | `/etc/agent-factory-oidc`, mode 0444 | the factory API's token check | Yes |
| `intakeSecret` | `agent-factory-intake` | `token` (the RunLore intake's bearer token, from the `agents-secrets` store) | `/etc/agent-factory-intake`, mode 0440, optional | `config.runlore.tokenFile` | Only for the RunLore intake: without it the intake answers 503 to every request |
| `sponsoredSecret` | `agent-factory-sponsored` | `<name>-client-id`, one per sponsored principal (the machine client's ZITADEL client id), and `project-id` (the project every sponsored token's audience must hold) | `/etc/agent-factory-sponsored`, mode 0440, optional | `config.api.sponsored[].clientIDFile`, `config.api.projectIDFile` | F4: only with `config.api.sponsored`, which needs both files; without the Secret every sponsored token is refused |

The broker token is not a Secret: the chart projects a service-account token with audience
`roomsAudience` (`rooms-system`) at `/var/run/secrets/agents/rooms/token`, and
`config.broker.tokenFile` names it.

**The merger key is a hard prerequisite whenever any merge class is live or in shadow.** Its
mount is optional so that a factory with every class off starts without it, but with a live or
shadow class the binary refuses to start when the key is missing: the pod goes to
`CrashLoopBackOff` with a clear log line. cloud-native-ref's config runs two classes (`docs-links`, `revert`) in shadow, so
treat the merger Secret as required unless you turn every class off. No other workload mounts
it. The 0440 mode with the pod's `fsGroup` (65532) is what makes it readable, by the factory's
uid and nobody else.

## Values

| Value | Default | Meaning |
|---|---|---|
| `image.repository` | `ghcr.io/smana/maku-factory` | The image |
| `image.tag` | `""` (required) | `<version>@sha256:<digest>`; never a bare tag |
| `replicas` | `2` | Controller replicas |
| `resources` | requests 100m / 256Mi, limits 500m / 512Mi | The container's resources |
| `brokerCASecret`, `oidcSecret`, `intakeSecret` | see the table above | Secret names |
| `apps.factory.existingSecret`, `apps.agents.existingSecret` | `agent-factory-github`, `""` | The factory and agents Apps' Secrets. `config.github.agentsAppIDFile` beside `apps.agents` fails the render ([docs/github-apps.md](https://maku.build/docs/install/github-apps/)). The older `githubSecret` and `runTokens.appSecret` are removed: the render fails naming these keys |
| `apps.merger.mode` | `factory` | `factory` (the default since v0.49.0) folds the merger into the factory App: no merger volume, and the chart writes `config.github.mergerAppIDFile` and `mergerKeyFile` as the factory App's files; every repository's `merge.mergerLogin` must then be `factoryLogin`. With `apps.merger.existingSecret` or `config.github.merger*` set, the render fails |
| `apps.merger.existingSecret` | `""` | The separate merger App's Secret; empty means `agent-factory-merger`. Replaces `mergerSecret`, removed in v0.49.0 |
| `runTokens.enabled` | `false` | Mints each run's token from the agents App (`apps.agents.existingSecret`, required with it); needs `runTokens.perRun`, since v0.49.0 removed the shared `agent-git` writer |
| `runTokens.perRun` | `false` | One token per run, `<run>-git`, for its repository and role. The runs-namespace Role becomes Secrets `create`, `patch`, `delete` with no `get`, always beside the admission policy `maku-<namespace>-run-token-secrets` that bounds them ([docs/security.md](https://maku.build/docs/reference/security-controls/#the-factory-writes-run-token-secrets-it-cannot-read)). Needs `runTokens.enabled` (or `demo`), and the maku chart's `runController.gitSecret` left empty |
| `monitor.flux.enabled` | `false` | Renders the read-only ClusterRole `agent-factory-flux-reader` (`get` on gitrepositories, `list` on kustomizations and helmreleases, no watch; with `clusterRoles`, else `agent-factory-crds`') and this install's ClusterRoleBinding `agent-factory-<namespace>-flux-reader` for a class's `monitor.flux`; without it the Flux signal ends `inconclusive` ([docs/factory.md](https://maku.build/docs/concepts/factory/#the-post-merge-monitor)) |
| `roomsAudience` | `rooms-system` | Audience of the projected token for the broker's system API |
| `hardening.publisher.audience` | removed | Removed in v4 step 8, with octo-sts: `config.hardening.publisher.minter: true` mints the publisher's token from the agents App (`apps.agents.existingSecret`), the one source `config.hardening.enforceOutputs` needs ([upgrading](https://maku.build/docs/operate/upgrading/#the-xr-run-kind-and-octo-sts), [docs/hardening.md](https://maku.build/docs/concepts/hardening/#hardening-non-code-outputs-enforced)) |
| `hardening.gitCache.sizeLimit` | `""` | Hardening H3: set (e.g. `2Gi`), the pod mounts an `emptyDir` of that limit at `/var/cache/maku/git` and sets `MAKU_GIT_CACHE` to it, where the push applier keeps one bare, blobless mirror per repository. Empty: no cache, and a repository whose `config.hardening.enforceOutputs` names `push` refuses the factory's start |
| `api.tls.secretName` | `""` | The run-request API's key pair (`tls.crt`, `tls.key`), mounted at `/etc/agent-factory-api-tls`; the chart writes `config.api.tls` to read it and names the Service port `https`. Empty: plaintext, and the broker needs `factoryInsecure: true` |
| `api.tls.issuerRef` | `{kind: ClusterIssuer, name: ""}` | `name` set: a cert-manager `Certificate` `agent-factory-api-tls` for `agent-factory.<ns>.svc[.<clusterDomain>]` writes `api.tls.secretName`; empty: bring the Secret yourself |
| `clusterDomain` | `cluster.local` | The cluster's DNS domain, for the Certificate's names |
| `config` | `{}` | The factory config, rendered through `tpl` (`{{ .Release.Namespace }}` works). An empty config, one that is not YAML, has an unknown key or a duplicated `coordination`/`hardening` block fails the start at once. A config that serves nothing until the `Factory`, `Repository`, `MergePolicy` and `Routine` resources are applied does not fail the start: the pod stays live and unready, `/readyz` saying `waiting for a servable config`, and starts once they are |

## Ports

| Service port | Container port | Serves |
|---|---|---|
| `metrics` 9090 | `ops` | Metrics and the probes |
| `api` 8082 (`https` with `api.tls.secretName`) | `api` | `POST /v1/runs` and `POST /v1/tasks`; TLS 1.3 when `api.tls.secretName` is set, plaintext otherwise; the broker's `factoryURL` points here. Before this chart moved it, the API sat on 8443 |
| `intake` 8080 | `intake` | `POST /intake/runlore` |

## RBAC

In the release namespace, the Role reads and writes `Task`s and their status, reads, creates and
deletes `Room`s, takes the leader lease and records events. Its one ConfigMap rule (`get`, `list`,
`watch`, `create`, `update`, `delete`) names no `resourceNames`: it covers the stop object
`agent-factory-stop`, the meter heartbeat `agent-factory-meter` and the day ledgers
`agent-factory-ledger-usd-<UTC day>`, whose names carry the date; the meter also deletes the token
ledgers they replaced, `agent-factory-ledger-<UTC day>`, once 35 days old. The namespace is the bound, so the
factory can touch every ConfigMap in it, its own config included: keep no ConfigMap there it must
not touch. In `config.runs.namespace` (default `agents`), a second Role manages the `AgentRun`s of `config.runs.group` (default `maku.ogenki.io`, the only group the binary accepts): the values the binary reads, so the two cannot disagree. `tests/render.sh` asserts the ConfigMap rule's shape and the 8082 ports.

The factory's own Role reads (`get`, `list`, `watch`) the four kinds (`Factory`, `Repository`,
`MergePolicy`, `Routine`) and updates their `status` without holding write permissions on
`repositories` or `routines` specs: every replica lists them to build its configuration. Without
that grant the factory refuses to start, and the message names the Role. Only the leader writes the
status (every 30 seconds and after each config sync); the other replicas read. See
[architecture](https://maku.build/docs/concepts/architecture/#how-the-factory-reads-its-configuration).

Four ClusterRoles cover the `Factory`, `Repository`, `MergePolicy` and `Routine` kinds for people,
not for the factory. Each aggregates into a built-in role, so a RoleBinding to `view`, `edit` or
`admin` grants it in that namespace: `maku-viewer` (`get`, `list`, `watch` on the four kinds) into
`view`, `maku-mergepolicy-editor` (every verb on `mergepolicies` only) and `maku-routine-editor`
(every verb on `routines` only) into `edit`, and `maku-factory-admin` (every verb on the four
kinds) into `admin`. Their names are fixed, and one set serves every install in a cluster:
`clusterRoles: true`, the default, renders them here for an install of this chart alone; the
umbrella sets it false, and `agent-factory-crds` renders them once per cluster. `tests/render.sh`
asserts each role's rules.

Two optional blocks under `config` render extra RBAC and isolation objects:

- `config.skillScan.enabled: true` renders ServiceAccount `maku-skill-scan` (or
  `config.skillScan.serviceAccount`, `automountServiceAccountToken: false`), Role and RoleBinding
  `agent-factory-skill-scan` in `config.skillScan.namespace` (default: release namespace; `jobs`
  `create`/`get`/`delete`, `pods` `list`, `pods/log` `get`, deny policy `get` by name, plus
  `configmaps` `create`/`delete` when `namespace` differs from the release namespace), the
  deny-all policy `maku-skill-scan-deny` (`CiliumNetworkPolicy` for `isolation: cilium`, default, or
  `NetworkPolicy` for `isolation: networkpolicy`), and the admission policy and binding
  `maku-<namespace>-skill-scan-jobs` bounding the factory's `batch/jobs` writes to the scan shape.
- `config.api.systemIssuerMode: tokenreview` renders ClusterRoleBinding
  `agent-factory-<namespace>-token-review` to `system:auth-delegator` so the API server reviews
  system caller tokens (for example `system:broker` on clusters whose ServiceAccount issuer is
  unreachable).

## Config

`config` is rendered as-is into `/etc/agent-factory/config/config.yaml` (a ConfigMap; a change
rolls the pods through its `checksum/config` annotation). The factory also reads the `Factory`,
`Repository`, `MergePolicy` and `Routine` resources live: a change to one of them applies the
catalogue and `repositories` without a rollout. A repository a change adds that fails to wire (its GitHub App
installation, a merger key) is retried every minute, as is a served one whose merger reconnect
failed. The startup keys (`policyManagement`, `coordination`, `hardening`, `intake`, `api` including
`api.systemIssuerMode`, `skillScan`, `skills.trustedSources`, `runs`, `sandbox`, `demo`, `broker`,
`github`, `meter.url`, `meter.query`, `meter.logsURL`, `meter.throttleQuery`, `meter.throttle`,
`poll`, `tracing`, `factoryLogin`, `agentsLogin`, `roomsURL`, `runlore.listen`,
`triage.classifierURL`, `factory`) are read once, at the start the rollout gives. With no CRDs installed the factory runs from the file alone ([the full table](https://maku.build/docs/concepts/architecture/#live-fields-and-fields-that-need-a-rollout)). Its keys, defaults and validation are in
[docs/factory.md](https://maku.build/docs/reference/config/#the-config-file). Keys added since a file was written
default to the platform's values, so an older file loads unchanged: `api.groups` (`agents-admin`,
`agents-member`) and a schedule's `probeAuthor` (`renovate[bot]`). The daily budgets are in USD:
this release still loads the token days `budgets.factoryDaily`, `budgets.humanDaily` and
`budgets.perPerson.dailyTokens`, ignores them and logs a warning naming the USD key to use; the
next one refuses them. For example:

```yaml
api: {groups: {admin: agents-admin, member: agents-member}}
budgets: {factoryDailyUSD: 42.50, humanDailyUSD: 8.50}
caps: {escalatedHours: 72}
meter: {prices: {agent-default: {input: 1.40, cacheRead: 0.26, output: 4.40, source: "https://docs.z.ai/guides/overview/pricing", checkedAt: "2026-10-16"}}}
```

### Outcome overlap

The existing `config` passthrough carries `intake.overlap`; there is no parallel top-level chart
value. The block defaults to off; this example selects shadow:

```yaml
config:
  intake:
    overlap:
      mode: shadow                 # off (default), shadow, enforce
      scoperEnforcement: false     # effective only with mode: enforce
```

`shadow` evaluates and records without refusing. `enforce` with the selector false refuses only
exact-active matches; setting it true additionally refuses valid scoper-confirmed active matches.
Exact-active refusal does not depend on the selector. Roll back by clearing the selector or changing
the mode; Task history is retained and an already-pending evaluation still finishes or adopts its
deterministic run. The ConfigMap checksum rolls the pods for this file change.

See [outcome-overlap detection](https://maku.build/docs/concepts/factory/#outcome-overlap-detection) for the canonical
fingerprint, 20-candidate bound, classifications, pending/replay and budget semantics, and
[Operations](https://maku.build/docs/operate/factory/#outcome-overlap-rollout-and-shadow-evidence) for the required
shadow evidence and staged rollout. Fixtures alone do not establish production precision.

### Run skills (`skillScan`, `skills.trustedSources`) and `api.systemIssuerMode`

Configured through the `config` passthrough (no parallel top-level values; rolled via
`checksum/config`):

- **`config.skillScan`** (off by default): scans pull requests touching `.agents/skills/` using a
  digest-pinned `ghcr.io/smana/maku-skillspector@sha256:<digest>` image in ephemeral Jobs with
  ServiceAccount `maku-skill-scan`, Role/RoleBinding `agent-factory-skill-scan`, and deny-all
  `CiliumNetworkPolicy`/`NetworkPolicy` `maku-skill-scan-deny`. Use a dedicated `namespace` (not
  created by this chart) so pod log reads do not span the factory namespace. Enabling `skillScan`
  makes every merger call request `statuses: write`.
- **`config.skills.trustedSources`** (empty by default): up to 8 public repositories (`repo`,
  optional `ref`, optional `path`) whose skills a `skill: generate` drafting run may adapt, pinned
  per draft.
- **`config.api.systemIssuerMode: tokenreview`**: verifies system caller tokens via Kubernetes
  `TokenReview` (binding `system:auth-delegator`), useful on clusters whose issuer is unreachable
  such as kind or k3d.

See [Skill recommendations, the scan and trusted sources](https://maku.build/docs/operate/skills/)
for keys, defaults and limits.
