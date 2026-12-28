---
title: "Components, ports, images and packages"
weight: 100
description: "Binaries, container images, listening ports, release tags, Kubernetes resources and Go package layout for Architecture."
diataxis: reference
---

Binaries, container images, listening ports, release tags, Kubernetes resources and Go package layout for [Architecture]({{< relref "/docs/concepts/architecture.md" >}}).

## Ports

| Port | Binary | Who calls it |
|---|---|---|
| `:8080` | maku-broker | Humans in the web UI and `maku`, both through oauth2-proxy |
| `:8443` | maku-broker | The bridge in each run pod; system callers (the factory) |
| `:8090` | maku-broker | The agents' `room_*` tools through the model gateway |
| `:9090` | maku-broker | Metrics and probes |
| `:8082` | maku-factory | `POST /v1/runs`, TLS 1.3 when `api.tls` is set (`internal/tlsreload`): the broker's `start_run` |
| `:8080` | maku-factory | `POST /intake/runlore` |
| `:9090` | maku-factory | Metrics and probes |
| `:9090` | maku-run-controller | Metrics |
| `:9091` | maku-run-controller | Probes (`/healthz`, `/readyz`) |
| `:3128` | egress-proxy | The run pods' harnesses: HTTP `CONNECT` tunnels, Service `egress-proxy` in the release namespace (`charts/maku-core/templates/egress-proxy.yaml`) |
| `:9090` | egress-proxy | Metrics |
| `:9091` | egress-proxy | Probes (`/healthz`, `/readyz`) |
| `127.0.0.1:9223` | maku-browser-gate | The harness's MCP calls, loopback only (`-listen`; a non-loopback address is refused); it forwards to Playwright MCP on `127.0.0.1:9224` (`-upstream`) |
| `:8085` | maku-bridge | The kubelet's probes of the native sidecar (`HEALTH_ADDR`) |
| `:8080` | maku-slack | Slack's events, `POST /slack/events` |
| `:8081` | maku-slack | The broker's webhooks, `POST /webhooks`, cluster only |
| `:9090` | maku-slack | Metrics and probes |

## Binaries and images

| Binary | Runs as | Image |
|---|---|---|
| `maku-broker` | Stateless service in `agent-system`; owns the `Room` CRD (`maku.ogenki.io/v1alpha1`); subcommands `serve`, `retention`, `migrate` | `ghcr.io/smana/maku-broker` |
| `maku-bridge` | External bridge Deployment over `atenet-router` mTLS in Agent Substrate mode (or native sidecar in every `AgentRun` pod in `pod` mode); relays harness events, carries the room token | `ghcr.io/smana/maku-bridge` |
| `maku-factory` | The factory's orchestrator in `agent-system`, two replicas, one leading; owns the `Task` CRD; chart `oci://ghcr.io/smana/charts/maku-factory` | `ghcr.io/smana/maku-factory` |
| `maku-harness` | Main container of every `AgentRun` sandbox: OpenHands agent-server plus `agent-run`, the git credential helper, `gh` with the PR footer and the trailer hook ([`images/maku-harness`](https://github.com/Smana/maku/blob/main/images/maku-harness/README.md)) | `ghcr.io/smana/maku-harness` |
| `maku-run-controller` | A Deployment, on clusters without cloud-native-ref's Crossplane runtime; reconciles `maku.ogenki.io` AgentRuns into Agent Substrate sandboxes (gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`) or fallback gVisor pods in `pod` mode | `ghcr.io/smana/maku-run-controller` |
| `egress-proxy` | The run-controller binary run as `maku-run-controller egress-proxy` (`cmd/maku-run-controller`): a Deployment (two replicas by default, `egressProxy.replicas`) in the release namespace, from `charts/maku-core`. A run pod's harness reaches the web only through it, and only the `host:port` pairs of its own `maku.ogenki.io/egress` annotation; tunnels are capped by `egressProxy.maxTunnels` and `maxTunnelsPerClient` | `ghcr.io/smana/maku-run-controller` |
| `maku-browser-gate` | A loopback sidecar next to Playwright MCP in the browser container of a run that has a repository with `spec.screenshots` (`cmd/maku-browser-gate`, `internal/browsergate`): the tool allow-list, the loopback-only URL check, the screenshot count and image caps (`MAX_SCREENSHOTS`, `VISION`) and the read-only screenshot keep; see [browser verification]({{< relref "/docs/use/repositories/browser-verification.md" >}}) | `ghcr.io/smana/maku-browser` (`images/maku-browser`), set by `runController.images.browser` |
| `maku-slack` | The factory's Slack App, a Deployment beside the factory; its config is `--config` or `SLACK_APP_CONFIG` ([Slack App]({{< relref "/docs/use/interfaces/slack.md" >}})) | `ghcr.io/smana/maku-slack` |
| `maku-skillspector` | One-shot Kubernetes Job (`skill-scan-<32-hex>`) created by `maku-factory` when `skillScan.enabled: true` to scan `.agents/skills/` pull request heads offline with NVIDIA SkillSpector (`--no-llm`), preceded by an `egress-probe` init container using the same image (`python3 -I`); runs as UID `65532` with no pip, no setuid binary, read-only rootfs and no network ([`images/maku-skillspector`](https://github.com/Smana/maku/blob/main/images/maku-skillspector/README.md)) | `ghcr.io/smana/maku-skillspector` |
| `maku` | A developer's CLI: list, follow, post, queue and fork rooms; `maku setup` writes the maku-handoff Agent Skill for local coding agents; `maku token` for scripts. Never steers or approves: those stay in the web UI | Release assets `maku-{linux,darwin}-{amd64,arm64}` + `maku.sha256`; before a release, `go build ./cmd/maku` |

Every image is multi-arch (`linux/amd64`, `linux/arm64`). The Go ones are static binaries on distroless `nonroot`; the harness is OpenHands' Python image, run as uid 10001.

```bash
maku configure --url https://rooms.<domain>                       # the broker serves the issuer and ids; maku doctor checks VPN, CA, login, GitHub
maku login                                                        # device flow, in any browser
maku rooms --needs-me                                             # issue, title, task, PR per room; --repo, --mine, --json
maku needs                                                        # what needs you across rooms, in one order; --since, --room, --repo
maku status 3kq7x2ma                                              # the brief's head, then the card; --json, --after seq:N
maku watch 3kq7x2ma
maku post 3kq7x2ma --queue "address L42"
maku fork 3kq7x2ma --at 42 --role implementer --egress pypi --note "try uv"
maku setup                                                        # registers MCP server and skill for your coding agent
```

## Releases

| Trigger | Tag | Workflow |
|---|---|---|
| Each push to a PR from this repo | `v<next-patch>-pr<N>.<sha8>`, `<sha8>` = the PR **head** | `ci.yaml` → `prerelease` |
| The same push, the factory chart | `<next-patch>-pr<N>.g<sha8>` (the `g` keeps it semver) | `ci.yaml` → `chart-prerelease` |
| A `v*` git tag | the tag, e.g. `v0.58.1` | `release.yaml` |

Never `latest`. Consumers pin by digest. Every pushed image carries SLSA provenance (`mode=max`) and
an SBOM as attestations, and a keyless cosign signature on its digest:

```bash
cosign verify ghcr.io/smana/maku-broker@sha256:<digest> \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github\.com/Smana/(agent-platform|maku)/\.github/workflows/release\.yaml@refs/tags/v'
```

Older releases carry the `Smana/agent-platform` identity, hence both names in the
regexp. That accepts released images only. PR pre-releases are not release-grade (they run
unreviewed branch code): see [verifying an image]({{< relref "/docs/reference/security-controls.md#supply-chain" >}}) for their variant.

## Where each piece lives

| Resource | Namespace | Defined in | Built from |
|---|---|---|---|
| `agent-factory` Deployment, Service, PDB, RBAC and config | `agent-system` | `charts/maku-factory` here | Image `ghcr.io/smana/maku-factory`, this repo |
| Skill security scan (`ServiceAccount maku-skill-scan`, `Role`/`RoleBinding agent-factory-skill-scan`, `CiliumNetworkPolicy` or `NetworkPolicy` `maku-skill-scan-deny`, and runtime `Job skill-scan-<32-hex>` + input ConfigMaps) | `skillScan.namespace` (default `agent-system`) | `charts/maku-factory` (`templates/skill-scan-serviceaccount.yaml`, `templates/skill-scan-networkpolicy.yaml`, `templates/rbac.yaml`); Jobs created at runtime by `internal/factory/skillscan` | Image `ghcr.io/smana/maku-skillspector`, this repo |
| `Task` CRD | cluster; CRs in `agent-system` | `charts/maku-factory`, a copy of `config/crd/` | `api/factory/v1alpha1` here |
| `maku` chart | broker, run controller, `Room` and `AgentRun` CRDs, runs namespace | `charts/maku-core` here | The umbrella for a cluster without cloud-native-ref; the laptop profile is the [one-run quickstart]({{< relref "/docs/contributing/one-run-quickstart.md" >}}). The broker runs `human.mode: local` and `runIssuers[].mode: tokenreview` there ([broker fields]({{< relref "/docs/reference/config.md#broker-fields" >}})); `room-broker migrate` is its schema init container |
| Factory secrets: `agent-factory-github`, `agent-factory-merger`, `openbao-ca`, `agent-factory-oidc`, `agent-factory-intake` | `agent-system` | Mounted per the [chart README](https://github.com/Smana/maku/blob/main/charts/maku-factory/README.md), which names each secret's source | The platform's secret store |
| `room-broker` Deployment and Service, the Kubernetes names of the `maku-broker` program (`App` claim `room-broker`; `charts/maku-core` renders the same names) | `agent-system` | [cloud-native-ref](https://github.com/Smana/cloud-native-ref) `infrastructure/base/room-broker/` | Image `ghcr.io/smana/maku-broker`, this repo |
| `Room` CRD | cluster; CRs in `agent-system` | Vendored by cloud-native-ref as `crd-rooms.yaml` | `api/v1alpha1`, `config/crd/` here |
| `SQLInstance xplane-rooms` (CNPG) | `agent-system` | cloud-native-ref | Composition in [crossplane-configuration](https://github.com/Smana/crossplane-configuration); migrations `internal/store/migrations/` here |
| Retention CronJob `room-broker-retention` | `agent-system` | cloud-native-ref | The broker image, `retention` subcommand |
| `Certificate room-broker-tls` | `agent-system` | cloud-native-ref | cert-manager, ClusterIssuer `openbao` |
| `room-bridge` sidecar and its `room-token` volume | `agents` | crossplane-configuration's `AgentRun` composition | Image `ghcr.io/smana/maku-bridge`, this repo |
| `agent-harness` image | `agents` | crossplane-configuration's `AgentRun` composition | `images/maku-harness`, this repo |
| Secret `room-broker-ca` | `agents` | cloud-native-ref ExternalSecret | The platform's private CA |
| CNPs | `agent-system` | cloud-native-ref | — |
| `ServiceMonitor`s, `PodMonitor`s, `PrometheusRule` `maku` | the release namespace | The umbrella chart, with `monitoring.*.enabled` ([observability]({{< relref "/docs/install/observability.md" >}})); cloud-native-ref runs its own `VMServiceScrape`s and `VMRule`s until it turns them on | `charts/agent-factory`, this repo |
| oauth2-proxy, `HTTPRoute` | `agent-system` | cloud-native-ref | — |
| `agent-router` MCPRoute backend for `:8090` | `agent-system` | cloud-native-ref | — |

[Integration]({{< relref "/docs/install/integration.md" >}}) lists what each consumer carries and pins.

### Where it plugs in

| Repo | Consumes |
|---|---|
| [cloud-native-ref](https://github.com/Smana/cloud-native-ref) | Deploys the broker (`App` claim), its CNPG database `xplane-rooms`, the `Room` CRD, RBAC and network policies |
| [crossplane-configuration](https://github.com/Smana/crossplane-configuration) | The `AgentRun` composition injects the `room-bridge` sidecar and its room token |

Design: [collaboration rooms](https://github.com/Smana/cloud-native-ref/blob/main/docs/superpowers/specs/2026-09-23-agent-collaboration-rooms-design.md),
part of the [Agent Factory programme](https://github.com/Smana/cloud-native-ref/blob/main/docs/superpowers/specs/2026-09-23-agent-factory-design.md).

The programme's sub-project codes, where you meet them in the specs: SP2 is the rooms, SP3 the factory.

## Code layout

The code follows Go conventions and a clean architecture modelled on
[RunLore](https://github.com/Smana/runlore). [AGENTS.md](https://github.com/Smana/maku/blob/main/AGENTS.md) owns the full standard; five
rules shape the tree.

| Rule | In practice |
|---|---|
| Packages split by domain or pipeline stage, never by layer | `envelope`, `redact`, `store`, `authn`, `runwatch`, `roomctrl`, `bridgeapi`, `bridge`, `policy`, `fanout`, `humanapi`, `mcp`: no `service/`, `repository/` or `handler/` |
| `cmd/<bin>` stays thin | `cmd/maku-broker`, `cmd/maku-bridge`, `cmd/maku`, `cmd/maku-factory`, `cmd/maku-run-controller` and `cmd/maku-slack` parse arguments and dispatch; the wiring lives in `internal/app` |
| Interfaces are declared on the consumer side | A package asks for the few methods it calls (the bridge API's `Log`, the controller's `Store`) instead of importing a wide type |
| The store is the only SQL adapter | Nothing outside `internal/store` writes SQL, the retention job's `DELETE`s included |
| One egress client | Every outbound HTTP call goes through `internal/httpx`; a lint rule bans the bare `net/http` helpers elsewhere |

Broker, bridge and CLI, by pipeline stage:

| Stage | Package | Contract |
|---|---|---|
| Entry | `cmd/maku-broker` | `serve`, `retention` and `migrate` (the schema, the chart's init container) subcommands |
| Entry | `cmd/maku-bridge` | The sidecar binary |
| Entry | `cmd/maku-run-controller` | The run controller binary, on clusters without cloud-native-ref's Crossplane runtime; its wiring is `app.RunController` |
| Entry | `cmd/maku`, `internal/maku` | The human CLI and its client; `maku mcp`, the stdio relay to `/mcp` |
| Entry | `cmd/maku-slack`, `internal/chat/slack` | The Slack adapter: Socket Mode (default) or the broker-verified Events API door, channel and DM intake, the author-only two-step Confirm, App Home, the DM team feed, webhooks to the thread; no signing secret, no Kubernetes, the thread map is the broker's ([Slack App]({{< relref "/docs/use/interfaces/slack.md" >}})) |
| Entry | `internal/chat` | The provider-agnostic chat core: the `Provider` interface, the write grammar's action ids, the pure Confirm rules (`th` from `intent.ConfirmHash`), the broker client for `/mcp` and `/api/chat/*` and the thread store over `/api/chat/threads`; no provider SDK, no Kubernetes |
| Entry | `internal/app/slackapp` | `maku-slack`'s wiring, its own package so the binary links no Kubernetes: config, the App over `internal/chat` and `internal/chat/slack`, Socket Mode or the Events API door, webhooks, ops |
| Entry | `internal/maku/skill` | The embedded maku-handoff Agent Skill (MCP first, shell fallback), released with maku, one source for both sides: `maku setup` and `maku skill install` write it, the broker serves the same files over MCP, `skill.Version` reads its stamp for the doctor's `skill` drift check |
| Entry | `internal/app` | Wiring per binary, the only importer of every adapter |
| Entry | `internal/authn/discovery` | An issuer's OIDC discovery document, a Kubernetes-free leaf; `authn` aliases it |
| Entry | `internal/config` | The broker's config file: strict decode, defaults, validation |
| Entry | `internal/logging` | A binary's `*slog.Logger`: JSON or text, level by env |
| Entry | `internal/version` | Build version stamped by `-ldflags` |
| Out | `internal/httpx` | The one audited egress client: timeouts, a redirect cap, no credential header across hosts |
| Ingress | `internal/bridge` | The sidecar: harness adapter over loopback, event mapping, status, uploader, SSE consumer |
| Ingress | `internal/wire` | Bridge and browser frames: the types both ends of a connection share |
| Ingress | `internal/authn` | Offline JWT verification for runs, system callers and humans; principal mapping |
| Ingress | `internal/sponsored` | What the broker and the factory must agree on for a sponsored principal: the names neither may give one, the shape of the git ref it may send |
| Log | `internal/envelope` | Event envelope v1 types, payload builders, validation, limits |
| Log | `internal/intent` | The Slack reply's closed intents: the schema check, the span rule, the one gateway call (pure, no room reads) |
| Log | `internal/redact` | Gitleaks detection over every JSON string of a payload |
| Log | `internal/store` (+ `migrations/`) | Append, range, cursors, seal; the only package that speaks SQL |
| Rooms | `api/v1alpha1` | The `Room` types and deepcopy; the CRD is generated into `config/crd/` |
| Rooms | `internal/runwatch` | The `AgentRun` informer: liveness, membership, run events, end reason |
| Rooms | `internal/roomctrl` | The `Room` reconciler: row, seq 1, finalizer, status projection |
| Rooms | `internal/suspend` | The suspend trigger: a suspendable run waiting on an approval in an idle attended room is suspended, and resumed once nothing waits, through its claim's annotations |
| Runs | `internal/harness` | The one list of the coding agents a run may use: name, image, the model providers it can call, whether it is open source; `copies_test.go` compares every literal copy (CRD enums, charts, workflows, Python, dashboards) with it; Kubernetes-free |
| Runs | `internal/runctl` | The run controller: `maku.ogenki.io` AgentRuns reconciled into the pod, ServiceAccount, ConfigMaps and CiliumNetworkPolicy that cloud-native-ref's composition builds, minus the gateway, octo-sts, traces, Kueue and suspend |
| Runs | `internal/egressproxy` | The run controller's `egress-proxy` subcommand in `kubernetes` network mode: CONNECT-only, a client known by its pod IP, allowed only its pod's egress annotation and, until it closes, its install set |
| Runs | `cmd/maku-browser-gate`, `internal/browsergate` | The browser sidecar's loopback MCP gate in front of Playwright MCP: the tool allow-list, the literal-loopback URL check, the screenshot and image caps, and the read-only screenshot keep (`/shots`) the room-bridge relays; its wiring is `app.RunBrowserGate` |
| API | `internal/bridgeapi` | `:8443`: hello, events, SSE stream, system API, approvals |
| API | `internal/tlsreload` | A server key pair from two mounted files, TLS 1.3 minimum, re-read when cert-manager renews it: `:8443` and the factory's run-request API serve it; `tlsreload/tlsreloadtest` is its test-only pair writer |
| API | `internal/mcp` | `:8090` MCP server, the `room_*` tools |
| API | `internal/mcpwire` | The JSON-RPC wire both MCP servers share: one message in, one answer out |
| API | `internal/mcpobs` | One MCP request's observation on either server: the span `mcp <method> <tool>` and a tool call's count and duration; closed names only |
| API | `internal/github`, `internal/verdictpost` | The factory App client; the leader's verdict comments |
| API | `internal/brief`, `internal/runrequest` | The fenced brief; manifest and factory run requesters |
| API | `internal/prpattern` | A repository's pull-request URL patterns, compiled once per repository in a bounded cache |
| API | `internal/webhook` | The broker's outbound events (F6): id-only payloads, signed as Standard Webhooks sign them; the broker and the Slack App use it |
| Viewers | `internal/fanout` | LISTEN/NOTIFY hub: coalesced per-room reads, a 1 s poll while the listener is down |
| Viewers | `internal/policy`, `internal/policy/matrix` | The §1 permission matrix; `matrix` is its Kubernetes-free leaf (Subject, Action, Allowed), re-exported by `policy` |
| Viewers | `internal/summary` | The pure fold of a room's log into `summary/v1`, the one object the room page and `maku status` render |
| Viewers | `internal/advice` | Recommendations: pure rules judging ended tasks and choosing one tip from the built-in YAML catalogue, task pain signals, day-one repository setup checks (`CheckFiles` / `CheckReadiness`), recurring-pain fixes and 30-day impact calculations; no model, no Kubernetes, no storage |
| Viewers | `internal/skillrec` | Skill recommendations: the rules, each task's outcome as the 30-day and 60-day lines read it, the drafted issue and copy prompt, and **Find more**'s one bounded model call; Kubernetes-free, pure but for the call |
| Viewers | `internal/roomview` | The factory's four room views as `maku` renders them; the one place that makes untrusted text inert |
| Viewers | `internal/projectwire` | A project's filtered view as its JSON reads: `project/v1`, an index row and the reference a room row and `summary/v1` carry; standard library only, so the CLI and the MCP relay share it; `ParseSelector`, the three spellings of a project a caller may use, and `SameOwner`, the limit on a project's members |
| Viewers | `internal/projectorder` | The order of a project's issues: each one's step, what its "blocked by" links say holds it back (a circle, a blocker Maku cannot see, one that is not done or not released), and the releases that come between two repositories; pure, over the Project's members, the same whoever looks |
| Viewers | `internal/projectstart` | What a project's Start means: the issues it covers, what its tasks take from the amount approved, what the next one would cover and cost, and the first thing an issue still waits for; pure, over the Project and its Tasks, one rule for the factory and whoever looks |
| Viewers | `internal/projectview` | The factory's `Project` objects read live (uncached, get and list) and the pure per-viewer `Filter`: the umbrella's repository gates the project, each member gates on its own, a release is asked of whoever may push a tag there, and the unfiltered object never leaves the broker |
| Viewers | `internal/ghidentity`, `internal/repoaccess` | A member's GitHub login from their GitHub account link; whether it may read a room's repository, cached, failing closed |
| Viewers | `internal/humanapi` + `ui/dist/` | `:8080` WebSocket, room list, the Projects view, actions, embedded UI; `POST /mcp`, the humans' MCP server, which also serves the maku-handoff skill (skills over MCP) |
| Viewers | `web/` | TypeScript UI and its vitest suite |
| Ops | `internal/metrics` | The §9 metric set and the Prometheus exporter maku-broker serves |

The factory, by the same stages. Its wiring is `internal/app/factory.go`; its chart, `charts/maku-factory`, ships the
`Task` CRD.

| Stage | Package | Contract |
|---|---|---|
| Entry | `cmd/maku-factory` | The binary; `FACTORY_CONFIG`, `POD_NAMESPACE` |
| Entry | `internal/factory/config` | The factory's config file: strict decode, defaults, validation, its hash |
| Entry | `internal/factory/configsource` | The live config: the file merged with the `Factory`, `Repository`, `MergePolicy` and `Routine` objects, rebuilt on a watch event |
| Intake | `internal/factory/intake` | The issue poller: maintainer labels, the App's own on an issue that a project's Start or a confirmed handoff covers, snapshots, dedup, stop labels |
| Intake | `internal/factory/sanitize`, `internal/factory/taskid` | Untrusted text defused to a fixpoint; task names and room ids |
| Intake | `internal/factory/fence` | The single-owner fence: a repository is acted on only by the factory its default branch's `.github/maku.yaml` names |
| Intake | `internal/factory/finding` | What both RunLore intakes write the same way: the task text, the public stub issue, the label charset that keeps attacker-influenced identifiers inert |
| Intake | `internal/factory/skillsource` | The trusted skill sources a `skill: generate` drafting run is shown and may adapt: each pinned to a commit, names and descriptions only, bounded; no public catalogue |
| Intake | `internal/factory/skillrequest` | A skill request's grammar: the first lines of a maintainer's issue (`skill: generate`, `import`, `remove`); Kubernetes-free |
| Intake | `internal/factory/catalogue`, `internal/factory/catalogue/offer` | What a repository offers at intake, built from the config snapshot; `offer` is its Kubernetes-free shape (types, `Outcome`), re-exported by `catalogue` |
| Intake | `internal/factory/upkeep` | The routine engine: probes, triggers (cron, `on:` events, manual), cooldown, open pull request cap and yield breaker |
| Tasks | `api/factory/v1alpha1` | The `Task` types and deepcopy; CRD generated into `config/crd/` |
| Tasks | `internal/factory/triage`, `internal/factory/reconciler` | Template, tier and budget; the `Task` state machine |
| Tasks | `internal/factory/runs`, `internal/factory/killswitch` | The `AgentRun` claim; the stop object |
| Tasks | `internal/factory/steering` | A task class's steering note, read on the default branch at triage; an agent pull request that changes one is refused |
| Tasks | `internal/factory/releases` | When work merged in one repository is released to another: the tags that match the pattern in its `.github/maku.yaml`, which of them has a commit, and the rule that a version counts once its checks have been seen passed for five minutes; what it has seen of a version stays in memory, so a restart waits again |
| Tasks | `internal/factory/ledger` | The budget ledger: one ConfigMap per UTC day, its resourceVersion the transaction; admission reserves a run's ceiling, the run's end releases it, the meter owns the spent and settled columns; `api`, `intake`, `meter` and `reconciler` import it |
| Tasks | `internal/factory/dependency` | Whether the work on an issue is done, for what comes after it: merged, or closed as completed, and not reverted since, GitHub's own button included; one rule for a task that waits in the issue's repository (the reconciler) and for a project's issue that waits in another one (the project poller); reads only |
| Tasks | `internal/factory/project` | The project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project` (`api/factory/v1alpha1`), its members joined to the Tasks that work on them, each with what became of it and the issues it comes after (GitHub's "blocked by" links), those of another repository checked for a revert too, and how far the release of each is, beside the record of its Starts, which no pass loses (`Change`); takes each Start to GitHub once, the comment on the umbrella first and the start labels last (`starts.go`); leader-only, bounded (20 open projects, 100 members, depth 8, 50 blockers a member); the walk, the join and the write rule are pure |
| Tasks | `internal/factory/stages` | Ended tasks' per-stage costs and effects folded into the report `maku stages` prints, and a workflow's dry-run |
| Gate | `internal/factory/filefence`, `internal/factory/mdlinks`, `internal/factory/semverdiff` | A class's file conditions on a diff, one implementation for the gate and the adopt poller; Markdown link targets as the links-only shape reads them; whether a diff is a dependency bump of one kind |
| Gate | `internal/factory/skillpin` | The run skills a role is offered on the default branch: head commit, each skill validated once per git tree, at most 20 by name |
| Gate | `internal/factory/skillref` | The paths and `task`/`make` targets a skill cites, found or missing at a pull request's head; informs, never blocks |
| Gate | `internal/skills` | The Agent Skills rules shared by the factory and the broker: the `maku-roles` marker, the limits, refusal codes and the pin; Kubernetes-free |
| Gate | `internal/factory/skillscan`, `internal/factory/skilllint` | The security scan of a pull request that changes `.agents/skills/`: SkillSpector in a Job with no token, credential or egress, its bounded report, the `maku/skill-scan` status that holds a high finding or a failed scan as `skill_security`, the head-bound `/factory skill-override`; the pure best-practice lint posted beside it |
| Gate | `internal/factory/decision` | The per-decision record: the values each declared row read, so a cap can be replayed |
| Gate | `internal/factory/mergepolicy`, `internal/factory/evidence` | A repository's merge-policy bindings from its fence file; each class's promotion evidence |
| Gate | `internal/factory/fluxwatch` | Flux's objects for the post-merge monitor (MC7): uncached, read-only, `unstructured` |
| Out | `internal/factory/forge`, `internal/factory/narrate` | GitHub as the factory App (`internal/factory/forge/forgetest`: its test-only fake); narration, at least once |
| Out | `internal/factory/narrate/notify` | A narration event's notification class (needs_you, changed, done), Kubernetes-free; `narrate` re-exports it |
| Out | `internal/factory/minter` | Per-run tokens: `Roles`, the one role table every run and publisher token is minted from, and `Minter`, a token for one repository and role from the agents App |
| Out | `internal/factory/rooms` | The broker's system API over TLS |
| Out | `internal/factory/rulebook` | A taught rule's pull request (`maku/rules`): plain-text and secret checks, section `## Rules taught in Maku` (2 KiB cap, oldest evicted) in `AGENTS.md` (else `CLAUDE.md`, 32 KiB file cap), per-repo locking and `409`/`422` retry; never merged by the factory |
| Out | `internal/factory/skillimport` | `skill: import` pull request builder: fetches a trusted public skill at a pinned commit SHA, validates it, stamps `maku-roles` and provenance, and opens a PR adding `.agents/skills/<name>/` with no model and no run |
| Out | `internal/factory/skillremove` | A `skill: remove` request's pull request: one commit deleting `.agents/skills/<name>/` on `maku/skill-remove-<name>`, no model, no run; reused when open, refused on a leftover branch, held for a human |
| Out | `internal/factory/applier` | Hardening H2's safe-output applier: checks each `output_requested` and applies it as the publisher (the agents App, its token from `PublisherTokens`, the minter's) or the factory App, answered exactly once; not started until `enforceOutputs` exists |
| Ops | `internal/factory/meter`, `internal/factory/fmetrics`, `internal/factory/tracing` | The run meter; the §7 metrics; one root span per task |
| API | `internal/factory/api` | The run-request API, `POST /v1/runs` (the chart's `api` port, `:8082`; TLS 1.3 with `api.tls`), and what a person does with a task or with a project that runs: a Start is recorded here (`project_acts.go`), and nowhere else |
