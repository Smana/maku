---
title: "Security controls"
weight: 130
description: "Reference tables, admission rules, network modes, protocol invariants and per-stage residuals for Security."
diataxis: reference
---

Reference tables, admission rules, network modes, protocol invariants and per-stage residuals for [Security]({{< relref "/docs/concepts/security.md" >}}).

## Contents

- [Role-table invariants](#role-table-invariants)
- [Authorization matrix](#authorization-matrix)
- [TLS on :8443](#tls-on-8443)
- [Redaction](#redaction)
- [Database roles](#database-roles)
- [The model gateway's identity](#the-model-gateways-identity)
- [Network policies and modes](#network-policies-and-modes)
- [Agent Substrate security controls](#agent-substrate-security-controls)
- [The run pod's admission](#the-run-pods-admission)
- [Internal principals and publishing](#internal-principals-and-publishing)
- [Webhooks](#webhooks)
- [The Slack App](#the-slack-app)
- [maku on the developer's machine](#maku-on-the-developers-machine)
- [Run skills and skill security scan](#run-skills-and-skill-security-scan)
- [Supply chain](#supply-chain)
- [Untrusted-input hardening stages and residuals](#untrusted-input-hardening-stages-and-residuals)

## Role-table invariants

**Role-table invariants, and the tests that hold them.** Every permission a run or the publisher is
minted with comes from one role table, `minter.Roles` (`internal/factory/minter/roles.go`):

| Invariant | Test |
|---|---|
| Keys only from `contents`, `pull_requests`, `issues`, `checks`, `actions`, `metadata`: no role holds `statuses`, `workflows` or `administration` | `TestInvariants`, on both variants and every enforced combination |
| Access only `read` or `write`; `metadata: read` always; no `checks: write` or `actions: write` | `TestInvariants` |
| Only the publisher holds `issues: write` | `TestInvariants` |
| The reviewer's token is read-only (with push enforced) | `TestTableHR12` |
| No other code builds a run's permission map | `TestOneRoleTable` |
| A role absent from the table is an error, never read | `TestUnknownRole` |

## Authorization matrix

The permission matrix, enforced by the broker (`internal/policy`, tested row by row). Room roles are cumulative; the approver flag is independent; the driver is one token.

| Action | watcher | collaborator | approver | driver | owner | agent run | system |
|---|---|---|---|---|---|---|---|
| Read the log, live | ✓ | ✓ | — | ✓ | ✓ | `room_read` | ✓ |
| Chat (delivered to nobody) | — | ✓ | — | ✓ | ✓ | `room_post` | ✓ |
| Queue a message for the next run | — | ✓ | — | ✓ | ✓ | — | ✓ |
| Steer or interrupt the running run | — | — | — | ✓ | — | — | while driver |
| Start the next run | — | — | — | ✓ | ✓ | — | factory |
| Decide an approval | — | — | ✓ | with the flag | ✓ | **never** | `system:policy` |
| Driver token | — | request | — | give | take | — | give; yields to humans |
| Fork | ✓ | ✓ | — | ✓ | ✓ | — | ✓ |
| Invite, change roles, close | — | — | — | — | ✓ | — | ✓ |

### The factory writes run token Secrets it cannot read

Under `runTokens.perRun` the factory writes each run's `<run>-git` by server-side apply and
deletes it at the run's end. Its Role in the runs namespace holds `create`, `patch` and `delete` on
Secrets, with no `get`, `list` or `watch`, so the minter never reads a Secret back. A `patch` or a
`delete` answers with the object, so those verbs alone would let the factory read `agent-model`.
The chart therefore always renders, with that Role, the ValidatingAdmissionPolicy
`maku-<namespace>-run-token-secrets`: for the factory's ServiceAccount, a Secret create, update or
delete in the runs namespace is allowed only on a name `<namePrefix><8 characters>-git`, carrying
the factory's labels, and owned by the AgentRun of that name. A denied request answers with no
object (proved on envtest, `charts/maku-factory/tests/admission`). The run-controller gets `get` on
Secrets there without `resourceNames`: it already creates pods that mount any of them.

Residuals of per-run tokens:

- **A replaced token is not revoked:** a pod may still read it until the kubelet syncs the volume,
  so it lives at most 10 more minutes.
- **A run that ends while the factory restarts:** its token is not revoked (the new leader holds
  none in memory) and expires within the hour. Its Secret is deleted. Only the leader mints, so a
  follower never holds a token the leader's could overwrite unrevoked.
- **The pairing is enforced by the umbrella chart only.** The factory admits a repository with
  `enforceOutputs` once the factory has `runTokens.perRun`. The factory cannot see the
  run-controller's `gitSecret`: installed from the standalone `maku` and `maku-factory` charts, a
  run-controller given a laptop's PAT would mount it while the factory believes runs are scoped.
  The umbrella refuses that render, and the `maku` chart admits `gitSecret` only with `demoValues`.
- **An agent merge (until H3):** the implementer and tester keep `contents: write`, which can merge
  a pull request whose required checks are green, between the gate's `success` and the factory's
  own merge. Closed at H3.
- **The factory pod holds the agents App key** (T15's row extends to it): whoever controls the
  factory can mint any role's token on any repository the App is installed on.

### A sponsored principal's bounds

A sponsored principal ([factory]({{< relref "/docs/reference/sponsored-principals.md" >}})) is a ZITADEL machine user the
config binds to a maintainer. Every bound below is enforced server-side, and none comes from a token
claim except the client that issued it.

| Bound | What holds it |
|---|---|
| Identity | The token's `client_id` equals the principal's `clientIDFile`, read at each use, and its audience holds the project (empty or missing: refused). The client must be a machine client: every subject of it is `system:<name>`. Never the web UI's or `maku`'s client |
| Sponsor | A maintainer of the repository, from the config (or the `onBehalfOf` link map), checked at load and again at each request; recorded as `spec.source.sponsor` |
| Day | `dailyUSD`, held by the run-time reservation under `system:<name>`, enforced whatever `enforcePrincipal` says. For a linked human's chat task under `budgets.perPerson`, admission reserves atomically under fleet, `github:<login>` and `system:<name>` (`agents.ogenki.io/charged-sponsor`). The intake's check is advisory. A principal removed from the config is no longer held, and its tasks escalate `principal_unknown` |
| Ceiling | `max_cost` is mandatory and at most `maxCostUSD` (a chat provider's principal may omit it for the DM ceiling `min(workflowCeiling, maxCostUSD)`); the task is capped at it and each run at a third, by the meter |
| Open tasks | `maxOpenTasks`, a soft cap (a burst of N can open cap+N-1) |
| Repositories | Its `repositories` list, exact spelling, and only ones this factory owns; a chat provider's principal is additionally scoped to its own configured provider and workspace |
| Reads | `/mcp` only (`handoff`, `task`, `inbox` and `room_tail`, and a room only as one of its `watcher` members), plus the chat provider's `/api/chat/*` read routes; while a chat provider leaves `allowPrivateRepos: false`, every read stubs non-public rooms (`{room, restricted: true, url}`) |
| Never | `/v1/runs`, a task note, `room_fork`, approvals (outside the chat decision route), class, tier or auto-merge. Its text is machine-sent, redacted and stored as untrusted |

## TLS on :8443

The bridge-to-broker hop serves TLS on every cluster, whatever the CNI encrypts: a cluster whose Cilium
has no WireGuard (for example, the reference platform's GCP cluster) leaves pod traffic in clear, and
one configuration for every cluster is simpler than two. The manifests live in your GitOps repository.

| Piece | Setting |
|---|---|
| Certificate | cert-manager `Certificate room-broker-tls` in `agent-system`, issuer `ClusterIssuer openbao` (the platform's private CA) |
| Names | `room-broker.agent-system.svc.cluster.local`, `room-broker.agent-system.svc` |
| Lifetime | `duration: 720h`, `renewBefore: 240h` |
| Broker | Mounts the Secret at `/etc/room-broker/tls/{tls.crt,tls.key}`; `ListenAndServeTLS` with a `GetCertificate` that re-reads the pair when the files change, so a renewal needs no restart. A plain-HTTP request fails |
| CA distribution | An ExternalSecret `room-broker-ca` in `agents` copies the platform CA chain, key `ca.crt` (not from `agents-secrets`: that SecretStore is namespaced to `agent-system` and cannot serve `agents`) |
| Bridge | Mounts `room-broker-ca` read-only at `/etc/room-broker-ca`; loads `$BROKER_CA_FILE` (default `/etc/room-broker-ca/ca.crt`) as its only root. It refuses to start if the file is missing or `BROKER_URL` is not `https://` |
| Operators | Call `:8443` with `https://` and `--cacert` on the same CA |

The broker forwards each human's ZITADEL bearer token to the factory's `:8082` on a run request,
so that hop is TLS too once the factory chart sets `api.tls.secretName`: the same reloading loader
(`internal/tlsreload`), TLS 1.3 minimum, the broker trusting `factoryCAFile`. The broker refuses
an `http://` `factoryURL` at start unless `factoryInsecure: true` says the operator accepts
plaintext, the same rule as the bridge's `BROKER_URL`.

`:8080` stays behind oauth2-proxy and `:8090` behind the `agent-router` Gateway, unchanged.

## Redaction

Every payload is redacted **in the broker, before it is appended**: every string of the JSON
document, at any depth, object keys included: an env dump puts secrets in keys. NUL characters
are stripped first, since `jsonb` refuses them. Two keys that are one once redacted cannot keep
both values, so that item is stored as a `key_collision` stub. It uses gitleaks' `detect` package with its
default rule set. A match becomes `[REDACTED:<rule>]`, the rule id is listed in the event's
`redactions`, and `maku_rooms_redactions_total{rule}` counts it. Broker logs carry envelope metadata only,
never payloads (`internal/redact`).

A unit test pins the four rules the design names:

| Rule | Catches |
|---|---|
| `github-app-token` | `ghs_…` installation tokens, as the minter mints them |
| `github-pat` | `ghp_…` personal access tokens |
| `jwt` | ServiceAccount and ZITADEL tokens |
| `private-key` | PEM private keys |

**Limits.** Treat redaction as a safety net, not a guarantee.

| Limit | Consequence |
|---|---|
| Each string is scanned alone | A secret split across two fields, two array items or two events is not detected. Writers must not split tokens |
| Only known shapes | A secret gitleaks has no rule for is stored as written (T8's residual) |
| After the fact for the harness | The harness saw the secret; redaction protects the log and its readers, not the run |
| An oversize payload | Replaced by a stub, so its content never reaches the log at all |
| Broker-origin text from a claim | The one free text, a revocation annotation used as an end reason, is redacted like a payload, then cut to 64 bytes |
| gitleaks' `gitleaks:allow` marker | Ignored: a line carrying it is redacted like any other, because the marker is harness content too |

Human actions run every payload they append through the same redactor, a take's reason included,
and a queued message's row keeps the redacted text the next run's brief quotes. The action on an
approval card is redacted the same way. The harness also redacts GitHub tokens from its own step log
before printing.

## Database roles

| Role | Can | Cannot |
|---|---|---|
| `rooms_owner` | Own and migrate the schema | Create roles |
| `rooms_broker` | Append and read events; insert room rows; update only the `rooms` columns it must move | Update or delete events; unseal, re-date or re-time a room; move `last_seq` by anything but +1 |
| `rooms_retention` | Find sealed rooms closed past their retention, then delete their events and rows | Read any event column but `room_id`, or any `rooms` column but the four that decide expiry (column grants); see or delete a room that is not expired, or its events (row-level security) |

Details and the tests that prove them: [room log]({{< relref "/docs/reference/room-log.md#the-guarantees" >}}).

## The model gateway's identity

The model gateway ([gateway]({{< relref "/docs/install/gateway.md" >}})) verifies each caller's projected ServiceAccount token against
the cluster's issuer keys. Where those keys come from changes what the cluster exposes:

| `identity.jwks.source` | The keys | What it widens |
|---|---|---|
| `url` | the issuer's public JWKS URL (GKE, EKS) | nothing in the cluster |
| `apiserver` | the in-cluster `/openid/v1/jwks`, fetched by agentgateway's controller with no credential | `allowAnonymousDiscovery: true` binds `system:service-account-issuer-discovery` to `system:unauthenticated`: any unauthenticated client that reaches the apiserver can read the discovery document and the public keys. On k3s, the apiserver must also run with `anonymous-auth=true`, which lets every unauthenticated request reach authorization, where only the bindings that name `system:unauthenticated` admit it |
| `inline` | the keyset in the values | nothing, but the value must be updated when the issuer rotates its keys, or new tokens get 401 |

The keys are public, and the binding is Kubernetes' documented setting for OIDC discovery. Where the
apiserver is reachable beyond the cluster, prefer `url` or `inline`.

To keep `apiserver` but narrow it, Kubernetes 1.32 and later accept an `AuthenticationConfiguration`
(`--authentication-config`) whose `anonymous.conditions` admit anonymous requests on named paths only:
list `/.well-known/openid-configuration` and `/openid/v1/jwks`, and leave `--anonymous-auth` unset.
Every other anonymous request is then refused at authentication, before any binding is consulted.

## Network policies and modes

These policies live in your GitOps repository. Default deny everywhere; one allow per flow.

| Endpoint | Ingress | Egress |
|---|---|---|
| `room-broker` | Run pods in `agents` (label `agents.ogenki.io/run-id`) and the factory on 8443; oauth2-proxy on 8080; `agent-router` proxies on 8090; `vmagent` and kubelet on 9090 | DNS with an L7 rule; the Kubernetes API; CNPG on 5432; the run issuer's JWKS host on 443; the identity provider; `api.github.com` on 443; the factory's run API on 8082 |
| Run pod | kubelet on the bridge's 8085 | The broker on 8443, only when `roomRef` is set (the run's own CNP) |
| CNPG `xplane-rooms` | The broker and the retention job on 5432; the Atlas and CNPG operators; `vmagent` on 9187 | DNS, the Kubernetes API, peers, the backup plugin, object storage |
| Retention job | None | DNS; CNPG on 5432 |

Where the identity provider sits behind the cluster's own gateway (for example, on the reference
platform's GCP cluster), its rule is `toEntities: [all]` without ports: a port-scoped rule to that gateway hairpins through the socket load balancer and is dropped.

### The run path's network modes

With the run controller, the `maku` chart's `networkPolicies.mode` decides what confines a run:

| Mode | What holds a run | Residual risk |
|---|---|---|
| `cilium` | A CiliumNetworkPolicy per run: DNS for its own names only, GitHub and its egress allow-lists on 443 by name, the model, the broker, and the OTLP collector's pods on their port when run tracing is on | A check-enabled run's install set (GitHub's release and raw hosts) stays open for the whole run: a CNP cannot close it on the pod's signal. The harness says so |
| `kubernetes` | A plain NetworkPolicy per run: the cluster DNS on 53, the egress proxy on 3128, the broker on 8443 (and the room tools port) when the run has a room, an in-cluster model's namespace on its port, and the OTLP collector's pods on their port when [run tracing]({{< relref "/docs/install/observability.md#what-tracing-opens-on-the-network" >}}) is on. The proxy holds the run's HTTPS to its own hosts, and closes the install set before the agent starts | DNS to the cluster DNS stays open, so DNS tunnelling is possible. `cilium` mode, which filters DNS names, closes it |
| `none` | Nothing | Everything: a run reaches any address. The install banner says so (`network_policy_none`) |

In `kubernetes` mode the runs namespace is default-deny in both directions, and the broker, the run
controller and the egress proxy each have their own default-deny NetworkPolicy with one allow per
flow. The factory's and the Slack App's egress policies ship in `networkPolicies.factory` and `maku-slack`.

**The egress proxy** is a CONNECT-only forward proxy: `runController.image` run with
`egress-proxy`, in the release namespace (only the run controller may create pods in the runs
namespace). Its guarantees:

- **CONNECT only.** Any other method gets 405.
- **A client is its source pod IP.** The proxy watches the run controller's pods in the runs
  namespace and maps an IP to exactly one unfinished pod. It refuses an unknown IP, a terminating
  pod's, and an IP two pods hold.
- **The allow-list is the pod's `maku.ogenki.io/egress` annotation**, `host:port` pairs the run
  controller writes at create: GitHub, the run's egress allow-lists and the model, the set the CNP
  opens in `cilium` mode. The run-pod policy refuses any change to it after create. The proxy allows
  a `host:port` only on an exact match.
- **The install set closes before the agent starts.** A check-enabled run's pod also carries
  `maku.ogenki.io/egress-install` (GitHub's release hosts, hook registries, and any requested
  install-only allow-lists) and a deadline, `maku.ogenki.io/egress-install-until`. Operator-defined
  and built-in install-only allow-lists (`kind: install` in `runController.egressProfiles`; built-in:
  `terraform`, `opentofu`, `jsdelivr`) appear only in `maku.ogenki.io/egress-install`, never in
  `maku.ogenki.io/egress`, and are omitted in `cilium` mode (where a CNP cannot narrow on close).
  The proxy allows those hosts until the deadline, or until
  the pod's own harness sends `POST /v1/close-install` with its pod UID, whichever comes first. The
  proxy records the close on the pod as `maku.ogenki.io/egress-install-closed: "true"`, so every
  replica keeps it, across restarts. A pod can close only its own set, and nothing reopens one: the
  run-pod policy refuses a change to the set or its deadline after create, refuses removing the
  closed annotation, and lets the proxy's ServiceAccount change that annotation and nothing else.
  A tunnel to an install host ends within a second of the close or the deadline. The harness checks
  the close with a CONNECT to `install-check.maku.invalid:443`, which the proxy never dials: 409
  while the set is open, 403 (`install_check`) once it is closed.
- **Hosts, never paths.** The `golang` profile holds `storage.googleapis.com`, where
  `proxy.golang.org` redirects large module zips and toolchains: a run with that profile reaches any
  public Cloud Storage object. GitHub Actions job logs redirect to Azure blob storage
  (`productionresultssa*.blob.core.windows.net`), which no profile opens; the harness's `gh` says so
  instead of waiting on the refusal.
- **No private address.** It refuses an IP literal, and a name that resolves to any loopback,
  private, link-local, CGNAT, NAT64 (`64:ff9b::/96`), 6to4 (`2002::/16`), IPv4-compatible (`::/96`)
  or `privateCIDRs` address. It dials the address it checked, never the name again. Its own
  NetworkPolicy opens only 443 (and `egressProxy.extraPorts`) outside `privateCIDRs`.
- **Bounded.** Each replica holds at most `egressProxy.maxTunnels` tunnels (1024) and
  `maxTunnelsPerClient` (64) from one run pod; a CONNECT over either gets 429. A tunnel that moves no
  byte for 5 minutes is closed.
- **Every decision is logged**, `allow run=<id> <host:port>` or `refuse run=<id|-> <host:port>`,
  with `phase=install|agent` (install while the run's install set is open) and, on a refusal, a
  `reason`. It is counted in `maku_egress_proxy_connections_total{decision}`, and each refusal in
  `maku_egress_proxy_refusals_total{reason}`; `install_closed` raises
  `MakuEgressInstallClosedRefusal`.
- **Its trust root is the run-pod policy**, which alone lets the run controller write the
  annotation: `networkPolicies.mode kubernetes` with `runPodPolicy.enabled: false` fails the render.

Only the harness gets `HTTPS_PROXY`, with `NO_PROXY=127.0.0.1,localhost,.svc.<cluster domain>`: the
bridge talks in the cluster only. A run takes no ingress: NetworkPolicy always admits node-local
traffic, so the kubelet's probe of the bridge needs no rule.

**The preflight refuses runs on a CNI that does not enforce NetworkPolicy.** A plain NetworkPolicy
on such a CNI is silently ignored. In `kubernetes` mode the run controller proves enforcement
before any run starts ([the preflight]({{< relref "/docs/operate/failures.md#the-run-controllers-preflight" >}})). Two of its
negative controls (the apiserver, and `github.com:443` dialled past the proxy) are denied only by the
run's own egress rules, so a CNI that enforces ingress alone fails it too.

Residual risks of `kubernetes` mode:

- **DNS stays open** to the cluster DNS, so DNS tunnelling is possible; `cilium` mode closes it.
- **An empty `networkPolicies.kubernetes.apiServerCIDRs` opens `apiServerPorts` (443 and 6443) to
  any address** for the broker, the run controller and the egress proxy: their rule reaching the
  apiserver cannot name it otherwise. For the proxy that includes private addresses on 443, which its
  dialer still refuses. Set it to the apiserver's addresses after service translation (`kubectl get
  endpointslice -n default -l kubernetes.io/service-name=kubernetes`). It then closes every other 443
  for the broker too, so its other 443 flows (the run issuer's JWKS, the identity provider) need
  `broker.networkPolicy.extraEgress`. The chart does not look the addresses up: a `lookup` renders
  nothing under `helm template` and GitOps.
- **One node.** Where the apiserver runs on the very node a run lands on (a single-node k3s, kind or
  a laptop), the apiserver control is a dial to that node's own address. kube-router on a one-node
  k3s denies it (the demo-e2e `kubernetes` leg). A CNI that admits pod-to-own-node traffic whatever
  the policy would fail the preflight there although nothing else is open; the probe's `github.com`
  control still tells an ingress-only CNI apart, but the network check cannot be skipped: choose
  another mode on such a CNI.

### The run's model credential

The run controller hands each run one of two model credentials (`runController.model.mode`,
[the model gateway]({{< relref "/docs/install/gateway.md#runs-through-the-gateway" >}})):

| Mode | In the sandbox | Its residual |
|---|---|---|
| `secret` (demo-only: `demoValues`, on the banner as `model_key_in_sandbox`) | the provider key from `agent-model`, a file the harness reads | a key with no expiry, valid at the provider for anything, readable by every command the model runs |
| `gateway` (default) | the run's own projected ServiceAccount tokens: one for `<prefix>.<dataClass>.<spec.model>`, and one for the judge's alias with a judge | a stolen token is valid until it expires (the run's deadline plus 10 minutes), only at the gateway, only on its alias and data class; its spend is metered to its run |

In `gateway` mode no provider key enters the runs namespace. The gateway holds the keys, verifies each token offline,
and sends the provider its own key, never the token. The token is not rotated: the harness reads it
once, and gVisor raises no inotify event for a rotated file. So it lives the pod's deadline plus 10
minutes. The run controller's preflight (`gateway-token-ttl`) refuses gateway runs when the apiserver
caps token lifetimes under the longest run's. That check needs `create` on `serviceaccounts/token`
for the run controller's own ServiceAccount, by name, and nothing else. Its token is bound to the
controller's own pod (`POD_NAME` and `POD_UID` from the downward API), so the apiserver stops
accepting it when that pod goes. Its audience, `<prefix>.preflight`, is one that no gateway route and
no run admits. The run-pod policy adds two rules in this mode:
- a projected token's audience is `room-broker`, `room-tools`, `<prefix>.public.<alias>` or
  `<prefix>.internal.<alias>`, never the apiserver's, the broker's client audiences or another service's;
- no pod reads `modelSecret`: no Secret volume, projected source, `env` `secretKeyRef` or `envFrom` in
  any container or init container.

The run controller's Role no longer reads that Secret.

## Agent Substrate security controls

Under `runController.runtimeMode: substrate` (default for production clusters; see [Sandboxing]({{< relref "/docs/concepts/sandboxing.md" >}})), runs execute as Agent Substrate Actors instead of plain Kubernetes pods, moving credentials, egress enforcement, and the bridge outside the sandbox boundary.

| Control | How it holds |
|---|---|
| Zero secrets inside the sandbox Actor | No GitHub token, model provider key, or room token is mounted in the Actor. `runtimeMode: substrate` refuses both `model.mode: secret` and `allowUnsandboxed` at config validation (`internal/runctl/substrate_config.go`) |
| `CredentialProvider` on `maku-factory:8083` | Every `maku-factory` replica (`NeedLeaderElection() == false`) serves `substrate.credprovider.v1.CredentialProvider` over mTLS gRPC (`internal/factory/credprovider`). It authenticates `atenet-egress` by its SPIFFE client certificate, binds `actor_spiffe_id` to the requested credential URI, verifies `AgentRun` liveness, `Atespace`/`dataClass` match (`maku-public` / `maku-internal`), task or ledger binding, and `AnnForgeAPI`, then mints and caches scoped per-run GitHub tokens from `minter.Roles` |
| SPIFFE identity (`PodCertificateRequest`) & OpenFGA | Control-plane and egress-gateway identities use short-lived SPIFFE certificates issued through Kubernetes `1.37+` `PodCertificateRequest` projected volumes (EKS/GKE/K8s). Substrate authorizes every `Atespace` and worker operation through OpenFGA; `maku-run-controller`'s preflight verifies OpenFGA access on each configured `Atespace` and worker listing before admitting runs (`internal/runctl/substrate_preflight.go`) |
| Short-lived `ActorJwt` for model gateway & room tools | For the model gateway and `maku-broker:8090` (`room_*` tools), `atenet-egress` injects Substrate-minted `ActorJwt` bearer tokens (`ExpirationSeconds: 600`) scoped to the run's exact model alias audiences or `room-tools` |
| Per-actor `ActorEgressPolicy` (`atenet-egress`) | `maku-run-controller` creates a singleton `default` `ActorEgressPolicy` per Actor (`internal/runctl/substrate_egress.go`). Narrow HTTPS MITM applies strictly to credential-injected endpoints (model gateway, room-tools `:8090`, cluster-tools, `github.com`, and `api.github.com` unless denied by `forge-api: deny`). Package registries and Phase 1 install hosts use `tls_passthrough` on `public` runs only; `maku-broker:8443` is never opened to Actors. Phase 1 install hosts are removed in place via `UpdateActorEgressPolicy` before the agent starts (and omitted altogether when resuming from an immutable `spec.sourceTag` snapshot); policies are deleted on run exit |
| External `maku-bridge` in `agent-system` | `maku-bridge` runs outside the sandbox as a Deployment in `agent-system` and reaches each Actor's loopback harness control server over `atenet-router` mTLS (`:8444`). The room token never enters the sandbox or the runs namespace |
| Two isolation tiers (`gvisor` / `microvm`) | `public` runs execute in the `maku-public` Atespace on gVisor (`runsc`) workers; `internal` runs execute in the `maku-internal` Atespace (`requireMicroVM: true`) on hardware-virtualized Kata Containers + Cloud Hypervisor `microvm` (KVM) workers |

Residuals of Agent Substrate mode:

- **S3 snapshot role scoping on EKS:** On GKE, `gvisor` and `microvm` pools use per-actor GCS snapshot tokens. On EKS, snapshot storage uses a shared S3 role; the `run-path` preflight surfaces `substrate_s3_shared_snapshot_role` as a notice until per-actor S3 scoping is enabled.
- **Factory pod key scope:** As in `pod` mode (T15), `maku-factory` holds the agents App key used by `CredentialProvider` on `:8083` to mint per-run tokens.
- **Fallback to `pod` mode:** Clusters running `runController.runtimeMode: pod` (local laptops `kind`/`k3d`/`k3s`, quickstart demos, or clusters without Substrate) fall back to the `RuntimeClass`, egress proxy / CNP, in-pod `room-bridge` sidecar, and `maku-<namespace>-run-pods` ValidatingAdmissionPolicy controls below.

## The run pod's admission

With the run-controller in `pod` mode, the `maku` chart holds the runs namespace with in-tree admission,
and needs no controller:

- **The run-pod policy** (`maku-<namespace>-run-pods`, a ValidatingAdmissionPolicy) admits a pod there only when:
  - the run-controller created it;
  - it runs under the sandbox RuntimeClass (unless `sandbox.unsafeAllowRunc`);
  - it has a restricted securityContext, emptyDir, configMap, secret or projected volumes (no hostPath), and CPU and memory limits;
  - its images come from the allow-list.

  The policy refuses ephemeral containers (`kubectl debug`), and a change to the
  `maku.ogenki.io/egress` annotation.
- **Pod Security `restricted`**, set on the namespace when the chart creates it, holds what the
  policy does not: hostPort, the SELinux type, AppArmor, sysctls and procMount.
- **The image allow-list is per repository, not per digest.** It is `runController.images`,
  `runController.image` and `runPodPolicy.extraImages`, matched on the repository without tag or
  registry normalisation. The policy also requires an `@sha256:` reference (unless
  `e2e.unpinnedImages`), but any digest of an allow-listed repository passes. Whoever can push to
  those repositories can run code in a run pod; the image signature, not the policy, ties a digest
  to a release.
- **A ResourceQuota `runs`** caps pods, CPU and memory as a safety net. A run over it waits.
- **Reviewer and triager runs hold a read-only token.** Each run mounts its own token, which the
  factory mints for its role from the role table. The one exception is a demo's laptop PAT,
  `runController.gitSecret` (`demoValues` only), which every role shares and the install banner
  shows.

## Internal principals and publishing

An internal principal is an authentication surface: a token whose client is declared in
`api.internalPrincipals` is a sponsored principal that may also carry internal data, and nothing else.
`POST /v1/runs` refuses it as it refuses any sponsored token. Its request refuses a `title`, an
`onBehalfOf`, a `ref`, public data, a repository or ceiling outside its entry, and a body past its
`minConfidence`, `dailyTasks`, `maxOpenTasks` and day. The investigate template is forced by the
principal, so alert text it sends reaches a public implementer only through a maintainer. A sponsored
principal is never allowed `internal`, and its request refuses an `incident`.

`factory/publish` is the one place internal text becomes public, and a maintainer's label starts it.
The proposal is the triager run's own handoff, never another writer's. It is held to the issue
template, made inert (`sanitize.Public`: no link, raw HTML, image or hidden character survives; URLs,
addresses, @mentions and issue or commit references are kept in code spans, so none pings or links),
scanned by the redactor, then rendered through GitHub's `POST /markdown`. The redactor reads the
draft before it is made inert as well as after, because a code span splits a token so that no rule
matches it. A secret refuses it as `redacted`, and nothing is sent to be rendered. Text the last scan cannot prove inert, or a page holding any anchor or mention, issue or
commit link, refuses it as `live_reference`. Each publishes nothing, and so does a render that
fails: the label then waits for the next poll, with no refusal. The scan does not use the parser the rewrite uses, and the render is
GitHub's own reading, so a misparse must pass both to reach a reader. The
factory files it once, with no trigger label, and records it on the task. An origin is that record, never
issue text. The fix reads the public issue only: the investigate task's internal text never reaches it.

With `publishStarts` the label is also the money-spending decision: the fix starts at once, and `requestedBy` and the charge are the
publisher's. The start skips intake's advisory day check, so the reservation at queueing binds: a person whose day is spent ends the
Task `Escalated` with `budget-person`, and a later `factory/ready` on the issue supersedes it. Only the fleet's own limit waits as
`waiting_daily_budget`. The label's actor is checked as for `factory/ready`: a maintainer with write access.

## Webhooks

An event carries ids and closed codes only, never room text: `reason`, `limit`, `state` and `verdict` are
clipped to fixed lists, and any other value is sent as `other`. A message is never decoded to build
an event.

A subscriber is `cluster` or `internet`, declared in the broker's config and never by a room. Cluster
subscribers are reached by their service name, which needs an egress allow on the broker's host
policy and the subscriber's own ingress allow: neither is implied. An internet
subscriber must be a public DNS name over `https`, and the dial guard checks every address after
resolution, so a name that rebinds is refused at connect. The guard refuses loopback, private,
link-local (the cloud metadata address included), CGNAT (the tailnet), unique-local, unspecified,
multicast and reserved addresses, and the NAT64 and 6to4 forms that embed an IPv4 address. No proxy
is used, which would dial on the broker's behalf past the guard, and redirects are not followed,
since the address they name was never declared.

Each delivery is signed with HMAC-SHA256 under a key of at least 32 bytes that lives in a mounted
secret, never in the config. The key file is re-read at each delivery.

## The Slack App

The Slack adapter (`cmd/maku-slack`, [docs/slack.md]({{< relref "/docs/use/interfaces/slack.md" >}})) holds no Slack signing secret and no Kubernetes access. Under Socket Mode, its default, it serves nothing public: Slack reaches it over the WebSocket the app-level token opens. Under `transport: events` it serves `POST /slack/events` (events and button presses, told apart by content type; `POST /slack/interactions` is an alias), matched exactly, and the broker verifies every request it acts on. The invariants, each held by a named test:

| # | Invariant | Test |
|---|---|---|
| 5 | Under the Events API nothing is acted on before the broker verified it: an event goes to `POST /api/chat/verify` with its raw body and Slack's two headers (a refusal is `401`, nothing acted on), a write click rides to its action route as proof, and a write click with no signature or a timestamp more than 5 minutes off takes no queue slot. Bodies are capped at 1 MiB | `TestSlackEvents_CallsBrokerVerifyAndNeverHoldsSecret`, `TestEventsWriteClickNeedsAFreshSignature` |
| 6 | Only a proposal's author files it, in two steps: the proposal's Confirm opens a Confirm card, whose `confirm:task` the App and then the broker hold to the requester, the card's age and its bound line. A reaction files nothing | `TestProposalConfirm` |
| 7 | No Slack message carries room text: thread lines are templates of ids, states, closed codes and the room's URL | `TestThreadMessagesCarryNoText` |
| 8 | **Asynchronous-only conversational writes, broker-verified identity.** No chat message ever injects into a live agent turn: post-filing guidance is an async pause response (`answer`, `plan_review`, `split_proposed`), a queued `steer` note quoted in the next run's fenced brief, or a `task_amended` spec amendment quoted in every subsequent fenced brief and mirrored to the issue. No free-text reply executes a state-changing action directly; every write requires an explicit author-only Confirm click within `confirmTTL` (default 10 min). Under Events API, `maku-broker` verifies the raw cryptographic signature, durable Postgres replay fence, `textHash` (`th`), and `maku_text` display binding; under Socket Mode, other writes rest on the adapter's word (`proof: unsigned`) and `forge.push` fails closed to the Room Web UI unless `allowUnsignedDecisions: true`. Redaction runs before any append, factory call, log or error | `TestChatProof_EventsModeParsesVerifiedBytesOnly`, `TestChatProof_ReplayRejected`, `TestChatProof_RefusesTextHashMismatch`, `TestChatProof_RefusesDisplayMismatch`, `TestChatProof_SocketModeDecideFailClosed`, `TestStore_PromptersIncludeAmenders` |

- **What each transport proves.** The adapter renders every card, its buttons, and each button's `value`; Slack signs what was clicked, not that surrounding blocks were honest:
  - **Events API (`transport: events`, hardened):** `signing-secret` lives exclusively in `maku-broker` (mounted via `signingSecretFile`, read at use; refused if set on `maku-slack`). A write succeeds only if a real Slack user, linked and with standing on the target, clicked a button whose signed `value` names that target, at most once (enforced across replicas by Postgres `chat_replay_fence`, whose row expires at the later of `seen_at + 10m` and `signed_at + 6m` and is written before downstream work so every signed click is single-use), within `confirmTTL` (checked against the signed `message.ts`, with `by` matching the verified user; `decide:*` buttons carry no `by` or card TTL and rely on the approval's own expiry). For free-text writes (`answer`, `steer`, `amend`, `plan:revise`), the broker checks both `th` (first 32 hex chars of SHA-256 over exact UTF-8 bytes) and the signed card snapshot's plain-text `maku_text` section (`&amp;`, `&lt;`, `&gt;` decoded); for filings (`confirm:task`) it binds `handoff` and `planHash` plus `maku_text`, and for decisions (`decide:*`) it binds `approval` and `branch` plus the broker-derived `maku_text` line — so a compromised adapter cannot alter the bound payload or hide it from the clicker. Surrounding card dressing remains the adapter's. Downgrade attempts (`transport: socket` against an `events` provider) are refused `403 proof_required`.
  - **Socket Mode (`transport: socket`, zero-ingress default):** Slack delivers no HMAC, so nothing is cryptographically proven to the broker. A compromised adapter holding its sponsored bearer can send lifecycle writes (`task`, `plan`, `split`, `answer`, `stop`, `retry`, `steer`, `amend`) as any linked workspace user within that user's standing, per-person budget and the principal's daily breaker; every resulting event records `proof: unsigned` (and mirrored unsigned amendments read `via Slack (unverified transport)`). What it cannot do is release code: `POST /api/chat/decisions` (`forge.push`) fails closed with `403 unsigned_decisions_disabled` (and the adapter renders a read-only Room Web UI link) unless `allowUnsignedDecisions: true` is set, which automatically surfaces `chat_unsigned_deputy` on `GET /api/install` and the persistent Web UI install banner.
- **One class, one surface.** `forge.push` approval buttons call [`POST /api/chat/decisions`]({{< relref "/docs/reference/api.md#post-apichatdecisions-stops-retries-and-answers" >}}) under `human.chat.providers.slack` (or legacy [`POST /api/slack/decisions`]({{< relref "/docs/reference/api.md#post-apislackdecisions" >}}) during the one-release window when `human.slackDecide` is configured; a native `human.chat` config serves no `/api/slack/*` route). The class is the constant `forge.push`: every other class stays on the room page, whatever the clicker's standing. The broker resolves the clicker through `chat_links` to a ZITADEL account and its *current* GitHub login, requiring two standings at once — approver or owner on the Room CR (never from an IdP group; on a factory room, a `github:<login>` approver member matching the clicker's current login, which the factory writes for the repository's maintainers and the task's sponsor and which grants nothing else) and write on the room's repository — plus four-eyes, branch and push bundle `digest` binding, and (under Events API) the signed `maku_text` line `Push to <repository> <branch>, bundle <first 12 of digest>`. The room log records the human (`actor_id=human:<sub>`) with `proof: signed` or `proof: unsigned` and empty reason; the store's single-decision fence is unchanged.
- **Amenders and steerers are prompters (four-eyes).** A chat `steer` writes through the room's `queue` table (`delivery: queued`, `author: human:<sub>`), and a chat `amend` appends `message{kind: task_amended, delivery: none}` (≤ 2 KiB, redacted) quoted in every subsequent run's fenced brief. `store.Prompters` includes both queued-note authors and human authors of `task_amended` messages appended before an approval is requested, so a maintainer who steers or amends a task from chat cannot approve a subsequent run's `forge.push` under four-eyes.
- **Three-lock private-repository gate.** Chat filings never trust a client-supplied `dataClass`; the broker and factory derive it from GitHub repository visibility (`private: true` → `internal`, failing closed `access_unverified`). Private-repository intake from chat requires all three locks at once:
  1. `Repository.spec.privateCode.acknowledged: true` (checked by the factory).
  2. `human.intake.plan.internal` configured in `maku-broker` so planning text never crosses a public-only route.
  3. `human.chat.providers.<name>.allowPrivateRepos: true` (default `false` for SaaS providers whose vendor infrastructure retains message history).

  Lock 3 covers reads and the optional team feed too: while `allowPrivateRepos` is `false`, every read the provider's principal makes (`task`, `inbox`, `room_tail`, `GET /api/chat/home`) returns an `internal` room only as a stub (`{room, restricted: true, url}`) with no title, repository, summary or diff text, and the team feed posts only phase and Room UI link. For `intent_classify` on an `internal` room, the broker routes exclusively to `human.chat.intents.internalURL` or returns `unknown` (`private_classifier_unavailable`) with zero public LLM egress; internal rooms and DMs never store reply samples.
- **A press is answered in a closed vocabulary, and never with detail.** Every refusal is a `200` with one code (or a bounded `4xx` proof/redaction refusal), which the App turns into one fixed sentence for the clicker alone ([Slack]({{< relref "/docs/reference/slack.md#the-card" >}})): no repository, branch, GitHub login, approver's name or count of approvers. The decision route's codes, beside `approved` and `denied`:

  | `result` | What it means |
  |---|---|
  | `approved`, `denied` | The decision was recorded by this press |
  | `already_decided` | Someone closed the approval first, or this same press replayed; nothing was appended |
  | `approval_expired` | The deadline had passed |
  | `not_linked` | The chat user has no `chat_links` row, or the account has no GitHub identity |
  | `link_unverified` | The broker's links or GitHub could not be asked, and it fails closed |
  | `not_permitted` | Not an approver or owner of this room, or the room is admins-only |
  | `repository_permission` | The resolved login cannot write the room's repository |
  | `four_eyes` | This human prompted, steered or amended the run, and the room sets four eyes |
  | `binding_mismatch` | The branch or digest is not the run's, or the approval binds none |
  | `not_supported` | The class is not `forge.push` |
  | `not_found` | No such approval in the room log |
  | `sealed` | The room is sealed |

- **One principal, one provider, one workspace.** `teamID` / `workspaceID` is required, and each sponsored principal is bound to at most one chat provider. Any `/api/chat/*` request or `/mcp` `on_behalf_of` naming another provider or workspace is refused `not_permitted` before any read.
- **A Confirm card files only when** its presser is the proposal's author and is linked, in the factory's `onBehalfOf.slack` or by a self-serve link, the card is the bot's own and binds the thread's latest proposal (its metadata hash matches), it is younger than `confirmTTL`, and its `maku_text` line is the one it showed; the broker checks the same again on `POST /api/chat/tasks` (and on `transport: events`, `run_create` with `on_behalf_of` is refused `proof_required`). A second Confirm on the same plan is a duplicate and files nothing.
- **A self-serve link is proved on both sides** ([design and threat model](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-10-28-slack-self-serve-link-design.md)): Slack identifies the Slack user (answered ephemerally or in DM), ZITADEL the account (the rooms web UI's session on `/link/chat/{provider}` or `/link/slack` only, never a maku or MCP token, and a same-origin POST). A link never moves to another account silently. The code is single use, 10 minutes, stored as its sha256 only in `chat_link_codes`, for the App's one workspace. The record in `chat_links` names a ZITADEL account, read by `system:factory` alone; the factory resolves the account's current GitHub login itself and holds it to repository standing. The App can mint codes (`chat_link_code`) and unlink (`chat_unlink`), never create or read a link.
- **Secrets stay where they belong.** The bot token, app-level token (`xapp-`, Socket Mode only) and client-credentials secret are mounted files in `maku-slack`, read at use; `signing-secret` (Events API only) is mounted exclusively in `maku-broker` and never in `maku-slack`. Neither Slack token reaches the broker or a run.
- **The App's token** is a client-credentials grant with the project-audience scope, the same scope `maku` uses. The factory proves the principal itself from that token and the `on_behalf_of` it names.
- **A key problem is not a bad signature.** A webhook key the App cannot read answers `503 no_key`, counted apart from `bad_signature`. It is not a hold: the broker retries after 10s, 1m and 5m, then counts a failure, and three given-up deliveries disable the subscriber until its `generation` is bumped, so events are lost meanwhile ([recovery]({{< relref "/docs/reference/slack.md#state" >}})).
- **Zero Kubernetes access, zero local thread state.** `maku-slack` runs with `automountServiceAccountToken: false`, no `Role` or `RoleBinding`, no Kubernetes apiserver egress (its egress policy reaches `maku-broker` and Slack only, never `maku-factory`), and zero `k8s.io` or `controller-runtime` imports (`hack/slackdeps.sh`). Thread bindings live in broker Postgres (`chat_threads`, pruned after 30 days by `maku-broker retention`) and are bound to a room at first write (`409 thread_conflict` on reassignment).
- **Redelivery.** Under Events API, write clicks are deduplicated durably across broker replicas by Postgres `chat_replay_fence`. Non-action Slack events and broker webhooks are deduplicated in memory (one replica); two concurrent redeliveries of one id can at worst post one duplicate thread line.

## maku on the developer's machine

`maku mcp` and `maku checkout` run as the developer, beside a local coding agent that room
text and a branch can try to steer ([maku]({{< relref "/docs/reference/cli.md#the-mcp-server" >}})).

- **The start form.** The factory starts only from a form the model cannot answer, in `start` (and in `answer`, which can restart a task). `File this issue` defaults to no; `Start now` defaults to yes and is offered only where the caller writes to the repository and `human.mcp.start` allows it.
  The model can call the tool but cannot answer the form. The factory still takes only a
  maintainer's label, and the per-task, per-person and daily dollar caps bound the spend.
  **Accepted risk:** a client that auto-accepts forms (some headless modes) lets the agent start
  work. That is not new: the agent can already label with the developer's `gh`, which local-first
  calls "advice, not a control".
- **Checking out an agent's branch.** A sandboxed agent can commit agent or editor config,
  hooks or mise files that run when a tool opens the folder or when the developer commits.
  `room_checkout` and `maku checkout` therefore fetch only `agent/<room>` from an `origin`
  verified to be the room's repository, run git with an argument list and `core.hooksPath=/dev/null`
  (no hook runs during the fetch or the worktree creation), confine the new worktree beside the
  repository, refuse an existing path, and confirm the changed files that run code, in a form that
  defaults to no or with `y/N` on a terminal. Without either they refuse, naming the files.
  `maku checkout` asks on a terminal only. An agent whose shell runs in a pseudo-terminal can
  answer `y` itself; that agent can also run `git worktree add` directly, so the question is
  advice, not a control.
  The residual: a developer who confirms, then opens the folder or commits there, runs what the
  agent wrote. Read the listed files first.

## Run skills and skill security scan

Run skills (`.agents/skills/<name>/`) reach task runs only from the repository's default branch, and any pull request touching them is held for a maintainer and statically scanned ([Skills for task runs]({{< relref "/docs/use/learning/skills.md" >}}), [The skill security scan]({{< relref "/docs/use/learning/skill-security-scan.md" >}})).

| Control | How it holds |
|---|---|
| Default-branch pinning & sparse exclusion | At run creation, `maku-factory` reads opted-in skills (`metadata.maku-roles`) from the default branch head commit and pins them in the broker (`POST /v1/skills/pin`) for the run's life. After cloning, `skills_boot.leave_out` runs non-cone `git sparse-checkout set --no-cone /* !/.agents/skills/` so ordinary runs cannot read unreviewed branch copies from the working tree while keeping the files tracked (`skip-worktree`, so commits never delete them). Only `skill: generate` runs opt out via `AGENT_SKILLS_CHECKOUT=1` (from claim annotation `agents.ogenki.io/skills-checkout: "1"`) |
| Read-only SHA-256 extraction & closed native loaders | `skills_boot.extract` removes any leftover `/workspace/skills/<name>` without following symlinks, reads each supporting file from the git object store at the pinned commit, checks its SHA-256 against the broker's pin, creates files with `O_CREAT \| O_EXCL \| O_NOFOLLOW`, and seals directories (`0o555`) and files (`0o444` / `0o555`) read-only. `SKILL.md` itself is never written to disk: it is served only through `skill_load`, which re-verifies its SHA-256 against the pin and enforces maintainer stops. Both harnesses' native loaders stay closed: OpenHands starts without `load_project_skills` (`test_no_project_skills.py` verifies working-tree `.agents/skills`, `.openhands/skills`, `.openhands/microagents` and `.claude/skills` are ignored); OpenCode sets `OPENCODE_DISABLE_CLAUDE_CODE=1` and denies `{"action": "skill", "resource": "*", "effect": "deny"}` for every role while granting read-only external directory access to `/workspace/skills/**` (`edit`, `write` and `patch` denied) |
| Human-only merge holds (`skill_path`, `skill_security`) | Any pull request adding, editing, deleting or renaming paths under `.agents/skills/` is held for a human merge (`skill_path`), or `skill_security` when `maku/skill-scan` reports `failure`/`error` or was posted by any account other than `merge.mergerLogin`. Neither `merge.approveToMerge` nor policy-bot returns `skill_path` or `skill_security` to the merge gate |
| SkillSpector Job isolation | Every scanned head runs in an ephemeral `batch/v1` `Job` (`skill-scan-<32-hex>`, `backoffLimit: 0`, `activeDeadlineSeconds: skillScan.timeout`, `ttlSecondsAfterFinished: 300`): dedicated ServiceAccount (`maku-skill-scan` by default, no RoleBinding), `automountServiceAccountToken: false`, `enableServiceLinks: false`, UID `65532`, `runAsNonRoot: true`, `readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`, all capabilities dropped (`ALL`), `RuntimeDefault` seccomp profile, optional `runtimeClassName`, projected read-only `/skills` (`0o444`) from chunked input ConfigMaps (≤ 768 KiB each, ≤ 256 files, ≤ `maxInputBytes`), and bounded `emptyDir` mounts at `/tmp` and `/out` |
| Zero network & 3-target init deny-probe | The runner refuses to start any Job unless `maku-skill-scan-deny` exists in the scan namespace. Before SkillSpector runs, init container `egress-probe` (`python3 -I`, same hardened security context) tests three targets in parallel (3 s connect timeout each): the Kubernetes API server (`KUBERNETES_SERVICE_HOST:KUBERNETES_SERVICE_PORT`), the first nameserver in `/etc/resolv.conf` on TCP 53, and `1.1.1.1:443`. The scan proceeds only after two consecutive rounds at least 2 s apart see all three refused, unreachable or timed out within 30 s; otherwise the Job fails (`job_failed`) and never posts success |
| Dedicated namespace RBAC | `Role agent-factory-skill-scan` grants the factory `batch/jobs` (`create`, `get`, `delete`), `pods` (`list`), `pods/log` (`get`), and `get` on `maku-skill-scan-deny` by name (plus `configmaps` `create`, `delete` when `skillScan.namespace` differs from the factory's namespace). Because `pods/log` `get` is namespace-scoped, setting a dedicated `skillScan.namespace` keeps the factory from reading other workloads' pod logs and isolates scan pods from unrelated network policies |
| Expected source & head-bound override | Require `maku/skill-scan` in GitHub branch rulesets with the merger App (`merge.mergerLogin`, holding `statuses: write`) as expected source so no other token satisfies the check; the watcher also replaces foreign statuses using the factory App's unedited scan comment. A maintainer lifts a held head only with an unedited `/factory skill-override <40-hex-sha>` comment posted after that head's scan comment (short prefixes and uppercase SHAs are ignored; a new push re-scans) |
| `maku-skillspector` supply chain | Built from NVIDIA SkillSpector pinned to commit `9af01233e8f77a83c230829787e243e56d5c24e7` (`v2.13.9`, verified after fetch) on digest-pinned `python:3.12-slim-bookworm`, with hash-pinned `requirements.txt` and `build-requirements.txt`, UID `65532`, pip and setuid binaries removed. `skillScan.image` requires an `@sha256:<64-hex>` digest |
| Immutable stop audit (`skill_stop_actions`) | Maintainer skill stops are deny-only and stored in Postgres (`skill_stops` + `skill_stop_actions`). `rooms_broker` has `SELECT, INSERT` only on `skill_stop_actions`; `BEFORE UPDATE OR DELETE` (`skill_stop_actions_append_only`) and `BEFORE TRUNCATE` (`skill_stop_actions_no_truncate`) triggers refuse mutation, and deferred constraint trigger `skill_stop_has_action` ensures every `skill_stops` insert or state change commits with its matching action row |
| Visibility App mount & broker egress (`ROOMS_VISIBILITY_GITHUB_APP_DIR`) | With `human.skillRecommendations` set, `charts/maku-core` mounts `broker.factoryApp.existingSecret` read-only (`optional`) at `/etc/room-broker/factory-app` as `ROOMS_VISIBILITY_GITHUB_APP_DIR` (ignored when `ROOMS_GITHUB_APP_DIR` is set). That variable arms read-only repository visibility checks (and planner file-existence checks when `human.intake.plan` is on) without arming room access checks, web-start issue filing or verdict posting; when absent or unreadable, **Find more** fails closed as non-public. Under `networkPolicies.mode: cilium`, egress opens `api.github.com:443` by hostname; under `kubernetes`, no public 443 egress is opened unless `broker.factoryApp.publicEgress: true` (default `false`), which opens public addresses on 443 |

Residuals and cluster requirements for the skill security scan:

- **Cilium vs additive `NetworkPolicy`:** Under `skillScan.isolation: cilium` (default), `maku-skill-scan-deny` is a `CiliumNetworkPolicy` with `ingressDeny` and `egressDeny` for `all`, which overrides any allow rule in the namespace. Under `skillScan.isolation: networkpolicy`, Kubernetes `NetworkPolicy` is additive: any other policy selecting scan pods (such as a namespace-wide DNS allow) opens what it allows, and enforcement relies on the CNI. Use a dedicated `skillScan.namespace` with no other policy selecting scan pods.
- **Probe scope:** `egress-probe` proves the API server, nameserver and `1.1.1.1:443` blocked at container startup, not every possible destination and not continuous enforcement during the scan.
- **Service mesh must stay off the scan namespace:** Sidecar injection or ambient mesh redirection makes the init probe connect to the local proxy and fail every scan; disable mesh injection on `skillScan.namespace`.

## Supply chain

| Control | How |
|---|---|
| Pinned actions | Every `uses:` is pinned to a 40-character commit SHA, with the version in a comment; Dependabot keeps them current |
| Least privilege in CI | `permissions: {}` at the top of every workflow, granted per job; `persist-credentials: false` on every checkout; timeouts on every job |
| Static analysis | CodeQL (`security-extended`, Go) on every PR, on `main` and weekly; `golangci-lint` with `gosec`, `noctx`, `errorlint`, `bodyclose`, `sqlclosecheck` and more ([AGENTS.md](https://github.com/Smana/maku/blob/main/AGENTS.md)); no rule disabled in production code, while tests and `cmd/` carry scoped exclusions |
| Vulnerabilities | `govulncheck` in `task check`, so on every PR and before every release |
| Dependency drift | `go mod tidy -diff` in `task check`. Dependabot for actions, Go modules and the Docker base images (the harness's `agent-server` base excepted): weekly, a 7-day cooldown, majors ignored while the stack is open. The harness's Python pins (`requirements.in` and its compiled lock) have no pip ecosystem entry, so version bumps are by hand; security updates still arrive as Dependabot pip PRs (repository vulnerability alerts are on), and the base image is held back by its ignore in `.github/dependabot.yml` |
| Scorecard | OpenSSF Scorecard weekly on `main`, results published and uploaded to code scanning |
| Images | The Go images are static binaries on digest-pinned distroless `static-debian12:nonroot`; the agent harness is a Python image on the OpenHands `agent-server` base. All multi-arch (`linux/amd64`, `linux/arm64`). Never `latest`: consumers pin by digest |
| Attestations | An SPDX SBOM and SLSA provenance (`mode=max`) attached to every pushed image |
| Signing | A keyless cosign signature on the digest, never the tag, from the workflow's OIDC identity |
| Releases | The release gate re-runs every `task check` gate on parallel workers (a tag can name a commit that never passed CI) and uses no build cache |
| Repository | `main` is protected by the repository ruleset `main`: pull requests only (squash, the only merge method the repository enables), required checks `check`, `analyze` and `harness-test`, linear history, no force-push or deletion; admins may bypass, through a pull request only. Private vulnerability reporting and Dependabot security updates are on |

Verify an image before you pin it. **The default accepts only images built by the release workflow
from a `v*` tag:**

```bash
IMAGE=ghcr.io/smana/maku-broker@sha256:<digest>

cosign verify "$IMAGE" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/Smana/(agent-platform|maku)/\.github/workflows/release\.yaml@refs/tags/v'

docker buildx imagetools inspect "$IMAGE" --format '{{ json .SBOM }}'        # SPDX SBOM per platform
docker buildx imagetools inspect "$IMAGE" --format '{{ json .Provenance }}'  # SLSA provenance
```

Older releases and pre-releases carry the `Smana/agent-platform` identity, so each regexp
accepts both repository names.

**PR pre-releases are not release-grade: they run unreviewed branch code. Use them for integration
testing only.** To verify one, accept the PR workflow instead:

```bash
cosign verify "$IMAGE" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/Smana/(agent-platform|maku)/\.github/workflows/ci\.yaml@'
```

## Untrusted-input hardening stages and residuals

This release runs it in **audit** only ([Hardening, audit]({{< relref "/docs/concepts/hardening.md#hardening-audit" >}})):

- **What runs.** The checks run on the writes a run already made, as `output_shadowed` records.
- **What is recorded.** Each task records the lowest author trust its runs could read.
- **What changes for a run.** Nothing is refused or withheld. The canary line at the end of a
  writer run's brief is the only change a run sees.

Readiness stays `false` until `mode: enforce` (below). The shadow pass's log lines
and metrics carry the layer, a bounded reason and the GitHub object, never the written text.

Residuals while in audit:

- The run's own token can still write anything its role policy allows, and T13's filter is
  still the only control on what it reads.
- A run's outputs are checked against that run's canary only: an older run's canary quoted from
  the room is not an alert.

A repository listed in `enforceOutputs` goes one stage further
([Hardening, non-code outputs enforced]({{< relref "/docs/concepts/hardening.md#hardening-non-code-outputs-enforced" >}})):

- **What is enforced.** Its writer runs request `pr`, `comment`, `labels` and `issue` through
  `output_*` tools. The factory applies each one after T1 to T4 at enforce, or refuses it with a
  bounded reason.
- **Whose voice.** Agent text is published as the agents App, with a token the factory mints from
  the agents App with the role table's publisher row (`hardening.publisher.minter`), never as the
  factory App. Only `issue` is filed by the factory App, as `factory/proposed`.
- **What is checked after.** At a run's end the tracer reads back the task's pull request (its
  title and body), the agents App's comments on the task's issue and pull request, and the labels
  it added there. Each must be exactly what an `output_applied` published. A pull request's
  footer must name the newest applied `pr` output, and its title (blanks around it aside) and
  body must be that output's; the body is compared with the factory's **Try it** block after it,
  as the applier published it. A comment must end with an applied output's marker and hold that
  output's text. A direct open, or a direct edit of an applied object, is reported
  `untraced_write` and checked as in audit.
- **Human edits.** An applied body that only people edited since its answer is logged
  `human_edit` and not counted untraced, but its text is still checked as in audit. The tracer
  reads every body edit's editor from GraphQL `userContentEdits`, since REST names none. Every
  edit in that window must be by a `User` other than the agents App. One agents-App, bot or
  deleted editor, or an edit list past its page cap, leaves the write untraced. So does any run
  path but cloud-native-ref's XR: there a run writes with a shared token, and GitHub credits its
  direct edits to that token's user.
- **What the applier refuses.** It refuses to edit an open pull request whose footer names none of
  the task's applied outputs (`output_target`), so a direct open is never adopted.
- **What closes the bypass.** The sandbox role's `pull_requests: write` is removed in the
  repository's role policy. The permission gauge shows it.

Residuals with non-code outputs enforced:

- `push` writes from the sandbox unless the repository enforces it (below), and the run still
  reads raw text with `gh` (H4).
- Until the role policy drops `pull_requests: write`, the run's token can still write directly,
  with `gh api`, curl, or gh with a token from the credential helper. The harness's `gh` wrapper
  turns the obvious commands away, but it is advisory. The tracer reports what it observes, and
  does not stop it.
- The tracer does not observe:
  - reviews and review comments;
  - comments and labels on any thread but the task's issue and pull request;
  - label removals;
  - a closed or reopened pull request or issue;
  - an edit made and reverted between two reads.

  Only the role policy covers these.
- The publisher and the sandbox roles share the agents App's login, so GitHub's author alone
  cannot tell an applied write from a direct one. The tracer's comparison with the factory's
  record does, for what it observes.
- Agents-App issues are read by author since the run started, so two concurrent runs of the
  agents App each count the other's issues. On a repository that enforces `issue`, the tracer can
  over-count them as untraced.

A repository whose `enforceOutputs` names `push` goes one stage further
([Hardening, push enforced]({{< relref "/docs/concepts/hardening.md#hardening-push-enforced" >}})):

- **What is enforced.** The harness turns the run's `git push` into a git bundle, requested
  through the harness-only `output_push`. The factory inspects the bundle outside the sandbox, in
  a bare, blobless mirror with fsck on, no hooks, an https-only transport list, a timeout and an
  output cap per call, and the publisher's token only in git's environment. It checks one ref
  (`agent/<task>`), fast-forward or rebase onto `main`, the tree (no submodule, escaping
  symlink, `.git` path or binary file), each new blob's size, the class caps, then T1 to T4.
- **Who pushes.** The publisher, with `--force-with-lease`. A protected path waits for a
  maintainer's approval bound to the bundle's digest, decided on the room page or the Slack card
  by someone with repository write.
- **What is checked after.** Each agents-App push to the task branch must match an applied
  push's head, or it is `untraced_write`.
- **What closes the bypass.** The implementer's and tester's tokens lose `contents: write`: the
  role table does it for per-run tokens. This also closes the
  agent-merge residual above.

Residuals with push enforced:

- The `git` shim is advisory. Until the role policy drops `contents: write`, the run can still
  push directly, and the tracer reports it without stopping it.
- An approved push that changes `.github/workflows/**` is refused `output_unavailable` unless the
  publisher's policy holds `workflows: write`.
- Blobs the remote already holds (a change's old side, or content reverted to it) are not sized
  before the diff reads them. `core.bigFileThreshold` (1 MiB) turns a large one into a binary
  change, which is refused.
- A push whose reply is lost is answered by its recorded intent on the task
  (`agents.ogenki.io/push-intent`). The record holds the task's latest push only.
- Enforcement needs `runTokens.perRun`, so the role table is what removes the write; the
  permission gauge shows it.

A repository at `mode: enforce` goes one stage further
([Hardening, reads filtered]({{< relref "/docs/concepts/hardening.md#hardening-reads-filtered" >}})):

- **What is withheld.** The run reads its issue, pull request and checks through `forge_read`. The
  factory reads them with its App and withholds text below the repository's `minAuthorTrust`
  before any model reads it. Withheld text never leaves the factory: not in the answer, not in a
  log line, not in the `input_read` record.
- **What the sandbox loses.** `api.github.com` egress: the run-controller drops it from the run's
  CNP and the egress proxy's allow-list. `git` keeps `github.com`. The `gh` wrapper's refusals
  are advisory: the egress is what holds.
- **Where it holds.** With all five output types enforced.

Residuals with reads filtered:

- `github.com` serves the issue's HTML page, which `git`'s egress reaches.
- An approved author's text is delivered: an injection from a maintainer or a collaborator is
  not withheld.
- A run-controller older than the factory ignores `forge-api: deny`. The chart pins both to one
  version.

A repository is **ready** when all seven readiness checks hold ([Hardening, ready]({{< relref "/docs/concepts/hardening.md#hardening-ready" >}})), and
only then does coordination's execute admit it. Residuals once ready:

- Readiness is read at each admission and every five minutes, not continuously: a Secret swapped
  to a write token on the run-controller is seen at the next read, not at the swap.
- The `drill_stale_or_failed` check proves the configuration a drill ran under. A drill scenario a role never ran fails the drill,
  so a suite narrowed by configuration cannot pass.
- T5 is not a readiness fact, and a promoted type's T5 is single-turn: split or encoded injections
  pass it, as the drills measure. T5 never reads a T3 refusal, so it adds nothing where a secret
  or the canary was already caught.
