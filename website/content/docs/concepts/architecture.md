---
title: "Architecture"
weight: 20
description: "The services around one log: broker, factory, bridge, run controller and egress proxy, Slack App, CLI and MCP, run images, browser sidecar and model gateway. What each does, the trust boundaries, one task's life, and where each runs."
diataxis: explanation
aliases:
  - /docs/architecture/
---

Maku is a handful of services around one log. **`maku-factory`** turns a labelled issue, a
hand-off or a routine into a narrated task and merges the result through its gate.
**`maku-broker`** is the log of record: it authenticates every writer, redacts and sequences events
into Postgres, and serves people (the web UI and `/mcp`), runs (`:8443`, `:8090`) and the factory.
**`maku-bridge`** sits beside the agent in every run pod and mirrors it into its room.
**`maku-run-controller`** turns each `AgentRun` into a gVisor pod, and its **egress proxy** lets a
run reach only the hosts it was given. **`maku-slack`** is the Slack App, over the provider-neutral
chat core. **`maku`** is the terminal client and the stdio relay for coding agents.

The run pod holds one of two harness images, **`maku-harness`** (OpenHands) or **`maku-opencode`**
(OpenCode), and, when a repository opts in, **`maku-browser`** (Playwright MCP behind
`maku-browser-gate`). **`maku-skillspector`** runs zero-network scan Jobs for pull requests that
change `.agents/skills/`. Every model call crosses the **model gateway** (agentgateway), which
holds the provider keys. Nothing dials into a sandbox: every connection from the runs namespace is
one the pod opens.

```mermaid
flowchart LR
  subgraph people["People and their tools"]
    web["Browser<br/>web UI"]
    cli["maku CLI"]
    agent["Coding agent<br/>(Claude Code, Codex, OpenCode…)"]
    slack["Slack"]
  end
  subgraph sys["agent-system"]
    broker["maku-broker<br/>:8080 UI + /mcp · :8443 · :8090"]
    factory["maku-factory<br/>reconciler · issue, project and routine pollers<br/>meter · applier · API :8082"]
    slackapp["maku-slack<br/>(internal/chat)"]
    pg[("Postgres<br/>room logs")]
  end
  subgraph runs["runs namespace · gVisor"]
    pod["AgentRun pod<br/>harness · maku-bridge · browser + gate"]
  end
  ctl["maku-run-controller<br/>+ egress proxy"]
  gw["Model gateway<br/>(agentgateway)"]
  gh["GitHub<br/>factory · merger · agents Apps"]

  web --> broker
  cli --> broker
  agent -->|"MCP: direct, or via maku mcp"| broker
  slack <--> slackapp -->|"/mcp, /api/chat"| broker
  broker --> pg
  factory -->|"system API, Room CRs"| broker
  factory -->|"AgentRun claims"| ctl -->|creates| pod
  pod -->|"bridge :8443"| broker
  pod -->|"model calls"| gw
  gw -->|"room_* tools :8090"| broker
  pod -->|"git push, gh pr create"| gh
  factory <-->|"poll, narrate, merge"| gh
```

For listening ports, container images, release signing, Kubernetes resources and Go package layout, see [Components, ports, images and packages]({{< relref "/docs/reference/components.md" >}}).


## Components

| Component | Runs | Does |
|---|---|---|
| `maku-factory` | Deployment `agent-factory` in `agent-system`, two replicas, one leading; chart `charts/maku-factory` | Reconciles the `Task` CRD; polls maintainer-labelled issues, umbrella issues (`Project`s) and routines (cron and `on:` events); answers `POST /v1/runs` and `/v1/tasks` on `:8082` (TLS 1.3 with `api.tls`); meters each run; narrates on the issue; applies the runs' requested outputs; runs the merge gate |
| `maku-broker` | Deployment `room-broker` (an identity that keeps its pre-maku name, see [naming](https://github.com/Smana/maku/blob/main/docs/superpowers/naming.md#technical-names)) in `agent-system`, from an `App` claim; two replicas with a PDB | The log of record, the Room controller, the `:8443`, `:8080`, `:8090` and `:9090` listeners, the retention job (`maku-broker retention`) |
| `maku-bridge` | Native sidecar `room-bridge` (`restartPolicy: Always`) after `identity-proxy`, in every run pod with `spec.roomRef` | Mirrors the harness into the room; carries steering, interrupts and decisions back over one SSE stream |
| `maku-harness` | The run container of the `AgentRun` pod | The agent itself; it opens the pull request with `gh pr create` and the provenance footer (`images/maku-harness/pr_footer.py`). In the test-first flow it also runs the tester's red check and signed contract push, and holds an implementer to the contract with the `pre-commit` hook and `test-contract hold` ([README](https://github.com/Smana/maku/blob/main/images/maku-harness/README.md#the-test-first-tester)) |
| `maku-run-controller` | Deployment `run-controller`, chart `charts/maku`, on clusters without cloud-native-ref's Crossplane runtime | Reconciles `maku.ogenki.io` `AgentRun`s into a run's pod, ServiceAccount, ConfigMaps and CiliumNetworkPolicy |
| `maku-slack` | A Deployment beside the factory ([Slack App]({{< relref "/docs/use/interfaces/slack.md" >}})), with no Kubernetes access | Socket Mode by default (or Slack's Events API through the broker): a thread or a DM becomes a task, plan and split cards, steering and answers; the broker's webhooks on `:8081` post each room's progress back. It speaks to the broker only, through the provider-neutral chat core (`internal/chat`) |
| Egress proxy | `maku-run-controller egress-proxy`, a Deployment beside the run controller | A `CONNECT`-only proxy: a run pod reaches only the `host:port` pairs its own annotation names, and a check-enabled run its install set until the harness closes it, one way ([security]({{< relref "/docs/concepts/security.md" >}})) |
| `maku-browser` | An opt-in container in the run pod, for repositories with `screenshots` | Playwright MCP behind `maku-browser-gate`: an allow-list of tools, loopback URLs only, capped screenshots the room shows ([browser verification]({{< relref "/docs/use/repositories/browser-verification.md" >}})) |
| Model gateway | agentgateway, chart `charts/maku-gateway` | Holds the provider keys, serves logical aliases (`tier-*`, provider presets), meters every call per run, and fronts the runs' `room_*` tools on `:8090` ([gateway]({{< relref "/docs/install/gateway.md" >}})) |
| `maku-skillspector` | Ephemeral Kubernetes Job (`skill-scan-<hash>`) created by the factory leader in `skillScan.namespace` | Runs static [SkillSpector]({{< relref "/docs/use/learning/skill-security-scan.md" >}}) scans on pull requests touching `.agents/skills/` with no credentials, no ServiceAccount token and deny-all network policy; returns a bounded JSON report over pod logs |
| Room controller | Inside the broker, reconciling `Room` CRs | Creates the room's log row and its first event, projects `status`, runs the finalizer that seals the log |
| `AgentRun` watch | Inside the broker, on every replica | Admits bridges of live runs only, drops a run's connections when it ends, records joins, phases and end reasons |
| Log store | CNPG `SQLInstance xplane-rooms`, database `rooms` | Append-only events, one gapless `seq` per room |
| `Room` CRD | `maku.ogenki.io/v1alpha1`, namespaced | The room's policy and projected status ([reference]({{< relref "/docs/reference/room-crd.md" >}})) |
| `Task` CRD | `charts/maku-factory`, shipped with the factory | One issue's state machine, from `Received` to `Done` ([reference]({{< relref "/docs/reference/task-crd.md" >}})) |
| `Project`, `Routine` CRDs | `maku.ogenki.io/v1alpha1`, in the factory's namespace | An umbrella issue mirrored with its sub-issues ([reference]({{< relref "/docs/reference/project-crd.md" >}})); a reusable upkeep routine a `Repository` binds ([reference]({{< relref "/docs/reference/routine-crd.md" >}})) |
| Fan-out | Postgres `LISTEN`/`NOTIFY` on channel `rooms_events`, one listener connection per replica | Every append notifies `"<room> <last_seq>"` in its own transaction, so only committed events are announced. Each replica reads a notified room once for all its viewers, and polls every second while its listener is down ([connection budget](#connection-budget)) |
| Web UI | Embedded in the broker (`web/`, TypeScript), behind oauth2-proxy | Start a task, watch a room, post, steer, approve, fork, invite and close; Projects, Routines, Policies, Learning and System pages |
| `/mcp` | `POST /mcp` on the broker's `:8080` | The MCP server for coding agents: `handoff`, `start`, `wait`, `answer`, `cancel`, `task`, `inbox`, `notes`, `steer`, and the `maku-handoff` skill over MCP. Agents connect directly with OAuth, or through `maku mcp` ([CLI & MCP]({{< relref "/docs/reference/cli.md#the-mcp-server" >}})) |
| `maku` | A CLI on a developer's machine | Start, follow, answer, cancel, approve a head, post, queue and fork from a terminal; `maku mcp` relays a coding agent's MCP messages. It never steers or decides an approval card |

## Trust boundaries

```mermaid
flowchart LR
  human["Browser, maku,<br/>coding agent"] -->|"Gateway / Ingress<br/>OIDC"| proxy["oauth2-proxy"]
  proxy -->|":8080 · UI, /mcp"| broker
  coding["Coding agent<br/>(direct MCP)"] -->|"/mcp · OAuth access token"| broker
  subgraph agents["runs namespace · gVisor · default-deny"]
    subgraph pod["AgentRun pod"]
      harness["harness<br/>127.0.0.1:8000"]
      bridge["maku-bridge"]
      bridge -->|"loopback poll"| harness
    end
  end
  bridge -->|":8443 TLS · run token"| broker
  harness -->|"CONNECT, allowed hosts only"| egress["egress proxy"]
  egress --> gh["GitHub"]
  harness -->|"per-run token"| gw["model gateway"]
  gw -->|":8090 · injected key, x-ar-agent"| broker
  subgraph sys["agent-system"]
    factory["maku-factory"]
    broker["maku-broker"]
    pg[("Postgres")]
  end
  factory -->|":8443 system API"| broker
  factory -->|"factory · merger Apps"| gh
  broker -->|"append-only role"| pg
```

| Boundary | Crossed by | Control |
|---|---|---|
| Sandbox → the web | The egress proxy (or the run's CiliumNetworkPolicy) | A run reaches only the `host:port` pairs its own annotation names: `github` is git and the API; registries (`pypi`, `npm`, `golang`, `crates`, `maven`, `node`) only when the repository asks. A check-enabled run also reaches its toolchain's install hosts until the harness closes that window, and the close is one-way ([security controls]({{< relref "/docs/reference/security-controls.md" >}})) |
| Sandbox → broker | The bridge's `POST` and SSE on `:8443` | TLS; an audience-bound run token checked offline, then a live `AgentRun` watch; the run CNP opens this egress only when `roomRef` is set; the bridge lease admits one run per room |
| Harness → bridge | Nothing: the bridge calls the harness, on loopback | The harness never holds the room token: only the bridge container mounts it |
| Human → broker | oauth2-proxy → `:8080`, for the web UI and `maku` alike; a coding agent's direct connection to `/mcp` | OIDC SSO, agent groups, re-validated ID and access tokens; the web UI adds an `Origin` check and a `SameSite=Strict` cookie, `maku` sends a bearer token; a direct MCP client signs in with OAuth as its own public client (`human.mcp.direct`). No MCP tool approves or steers: `start`, `answer` and `cancel` need your confirmation, and `steer` only drafts a link |
| Agent tools → broker | Model gateway → `:8090` | The gateway authenticates the run and injects a key; the broker derives the run from `x-ar-agent` and its role from the `AgentRun`, never from a header |
| System callers → broker | `:8443` system API | Audience `rooms-system`, and `sub` in an explicit allowlist |
| Factory → GitHub | Two Apps, each a key in a Secret: the factory App, with the merger App beside it or folded into it, and the agents App, whose key mints the runs' tokens | The factory merges only as the merger App, squash, at the head it decided on. Under policy-bot, the repository's ruleset blocks a plain merge, and the merger App and a repository admin bypass it. Without it, the ruleset requires `maku/merge-gate` from the App that posts it, `success` only when the factory merges ([branch protection]({{< relref "/docs/concepts/factory.md#branch-protection-for-the-merge-gate" >}})). The minter's role table never grants a run or the publisher `statuses`, `workflows` or `administration` |
| Factory → `maku-skillspector` | Ephemeral scan Job in `skillScan.namespace` | Reads touched skill directories from read-only projected ConfigMaps; `automountServiceAccountToken: false`, no credentials, deny-all `maku-skill-scan-deny` policy verified by an init deny probe before scanning, and a 256 KiB pod-log cap |
| Broker → GitHub | Read-only factory App mount (`ROOMS_VISIBILITY_GITHUB_APP_DIR`) | Reads repository visibility for **Find more** skill recommendations (and planner file-existence checks when `human.intake.plan` is on) without arming issue filing, room-access reads or verdict posting unless `ROOMS_GITHUB_APP_DIR` is also set |
| Broker → database | Postgres `:5432` | The `rooms_broker` role: append and read events; no update or delete |
| Broker → Kubernetes | The API server | Read and delete `AgentRun`s, never create; CRUD on `Room`s; no cluster-admin |

Three broker model calls cross out through the model gateway's `clients` listener ([`maku-gateway`]({{< relref "/docs/install/gateway.md#the-planner-and-the-classifier" >}})), each off unless configured and carrying its own projected ServiceAccount token and audience:

- **The planner** (`handoff`, `tier-frontier`, 20 s deadline, 64 KiB reply cap; optional `plannerInternal` route for private repositories) turns plain-language requests into structured drafts, derives roles and budgets from configuration rather than the model, and audits calls by plan hash, model, token counts and outcome. It files nothing: the plan is held on the broker for 24 hours under the id `handoff` returns, and `start` (or Slack Confirm) re-validates it before filing (`acceptRest` applies recommendations deterministically; `maxRounds` turns remaining gaps into assumptions).
- **The Slack intent classifier** (`intent_classify`, `tier-light`; optional `classifierInternal` for private repositories) maps thread replies that deterministic Tier 0 phrases do not match to a closed intent set, shown only the reply and the task's current phase.
- **The Find more skill recommender** (`POST /api/skills/recommendations/find-more`, default `tier-standard`, 30 s deadline; optional `recommenderInternal` for private repositories) runs on a maintainer's click over redacted 90-day summaries (public lessons, reviewer verdicts, failing check names, changed directories — never transcripts or internal lessons), capped at one pass per repository per hour and a daily cap ([Skill recommendations]({{< relref "/docs/operate/skills.md" >}})).

After the model answers, a deterministic gap floor checks the issue body without a model call and appends ranked gaps when observable behaviour, an acceptance check, or a concrete file/component in the request is missing (model citations are marked `kind: model_claim` and never count; `planner.servedModel` records the answering model outside the material hash). The final re-validation (`start`), `run_create`, task creation, hardening issue output and proposal publishing all fail closed on unresolved markers or malformed Decisions sections.

## One task's life

Work starts from a labelled issue, a coding agent's hand-off, **New task**, Slack, a routine or a
RunLore finding; each ends as a `Task`. The factory opens a room, starts runs in it, narrates on the
issue and merges when the gate allows. The pull request is opened by the run, not by the factory.

```mermaid
sequenceDiagram
  autonumber
  participant M as Maintainer
  participant GH as GitHub
  participant F as maku-factory
  participant BR as maku-broker
  participant P as AgentRun pod

  M->>GH: label the issue (or hand off, New task, Slack)
  F->>GH: poll the issue
  F->>F: create the Task; triage the workflow, tier and budget
  F->>GH: workflow card on the issue: Will run, cost ceiling
  F->>BR: create the Room
  F->>P: implementer run (scoper and tester first when the workflow says so)
  P->>BR: the bridge mirrors every step into the room
  P->>GH: push agent/<task>, open the pull request
  F->>P: reviewer run in the same room
  P->>BR: verdict (approve or changes)
  F->>GH: Evidence comment for this head: verdict, checks, screenshots
  alt a live policy holds and CI is green
    F->>GH: merge as the merger App (merge path auto)
  else a maintainer decides
    M->>GH: approve the head (or maku approve)
    F->>GH: merge as the merger App (merge path approved)
  end
  F->>GH: narrate the outcome; the room is sealed
```

| Step | What happens | Detail |
|---|---|---|
| 1. Start | A label, a hand-off, **New task**, Slack, a routine or RunLore creates the `Task`. Dependent issues of a whole plan wait for theirs to merge | [factory]({{< relref "/docs/concepts/factory.md" >}}) |
| 2. Triage | The workflow, its stages, tier and dollar ceiling are fixed and shown before any run | [routing and cost]({{< relref "/docs/concepts/routing-and-cost.md" >}}) |
| 3. Implementer run | The run works in its sandbox, is warned at 80 % of its cap, pushes and opens the pull request | [budgets]({{< relref "/docs/reference/budgets.md" >}}) |
| 4. Reviewer verdict | A reviewer run in the same room judges correctness and records a verdict | [room log]({{< relref "/docs/reference/room-log.md" >}}) |
| 5. Evidence and CI | One Evidence comment per head; the factory waits for the required checks | [merge policies]({{< relref "/docs/reference/merge-policies.md" >}}) |
| 6. Merge | A live policy merges on its own, or a maintainer's approval of the exact head arms the merger (an approval can carry to a later head under `merge.approvalReuse`) | [security]({{< relref "/docs/concepts/security.md" >}}) |
| 7. Steer or revise | People steer in the room or request changes on the pull request; the next run starts from the brief | [glossary]({{< relref "/docs/concepts/glossary.md" >}}) |
| 8. Resume a lost sandbox | The next run rebuilds its context from the log | [room log]({{< relref "/docs/reference/room-log.md" >}}) |

### Outcome-overlap evaluation

Before triage, the factory can compare a new issue, sponsored API or routine task's outcome with
the repository's active and recent work, without a new service or a change to the room protocol.
It is off by default; `shadow` records decisions without refusing, and `enforce` refuses only a
confirmed active duplicate. Missing evidence becomes `unverified_overlap`, never a refusal. The
contract is in [the factory]({{< relref "/docs/concepts/factory.md#outcome-overlap-detection" >}}),
its rollout in [Operations]({{< relref "/docs/operate/factory.md#outcome-overlap-rollout-and-shadow-evidence" >}}).

A second run whose bridge says hello while the first is live gets `409 room_busy`, and the broker
appends `state_changed{kind: limit, reason: concurrent_run}`. The lease holds the work, not only
the log: `maku-bridge gate`, an init container between the bridge and the harness, starts the
harness only once the bridge holds the lease. A room still busy after 3 minutes fails the pod
before the harness runs, and the run ends `room_busy`.

```mermaid
sequenceDiagram
  participant BR as maku-bridge (sidecar)
  participant G as maku-bridge gate (init)
  participant H as harness
  participant B as maku-broker
  BR->>B: POST /v1/bridge/hello
  alt the lease is free
    B-->>BR: 200 resume
    G->>BR: GET /admission → 200
    G-->>H: exit 0: the harness starts
  else another live run holds it for 3 min
    B-->>BR: 409 room_busy (retried)
    G->>BR: GET /admission → 409 room_busy
    G-->>H: exit 1: the pod fails, the harness never starts
    B->>B: run_phase Failed, reason room_busy
  end
```

## Replicas and the leader

Any replica serves any room. The broker's replicas elect one leader through a Kubernetes lease named
`room-broker`; the factory's through `agent-factory.agents.ogenki.io`.

| Work | Who does it | Why |
|---|---|---|
| Serve bridges, the system API, humans and tools | Every broker replica | Stateless; the database serialises writers per room |
| Cut a run's connections when it ends | Every broker replica | Each holds its own connections |
| Append run lifecycle events (`participant`, `run_phase`) | The broker leader | Every step has a fixed idempotency key, so a new leader replays without writing twice |
| Project `Room.status` | The broker leader, every 15 s and on phase changes | One status write per event would load the API server |
| Post verdicts to GitHub | The broker leader, sweeping every 15 s | One comment per verdict, marked so a new leader never posts twice |
| Expire a lapsed human driver's lease, back to the room's system holder | The broker leader, sweeping every 30 s | Each change is keyed on its epoch and re-checks the lapse under the room's row lock, so a new leader never moves a token twice |
| Deliver new events to viewers | Every broker replica, for its own viewers | Each `LISTEN`s once; notifications coalesce per room, so one read serves every viewer |
| Poll issues, reconcile `Task`s, sweep the stop object | The factory leader | One poller means one snapshot and one deduplication |
| Mirror umbrella issues into `Project`s; tick routines and watch their `on:` events | The factory leader | One writer per project and one tick per routine |
| Meter runs and tasks | The factory leader | One reading of the usage query per interval |
| Narrate on issues (the outbox) | The factory leader | At least once, so a comment carries a marker and is never posted twice |
| Probe GitHub, serve `POST /v1/runs`, `:9090` metrics | Every factory replica | A follower must report its own view of GitHub and answer requests |

### Connection budget

About 30 of the database's 100 connections (PostgreSQL's default `max_connections`). There is no
PgBouncer, so `LISTEN` holds a plain session.

| Holder | Connections |
|---|---|
| Two replicas: a pool of 8 (`pool_max_conns`, overridable in the URL) plus 1 listener each | 18 |
| A third pod during a rolling update | 9 |
| The daily retention job | up to 8, in practice 1 |
| The Atlas operator's migrations | 1–2 |

## How the factory reads its configuration

Every factory replica builds its configuration from two inputs: the config file the chart renders,
and the `Factory`, `Repository`, `MergePolicy` and `Routine` resources in `agent-system`. A change to a
resource applies without a restart.

```mermaid
flowchart LR
  file["config.yaml<br/>(chart ConfigMap)"]
  res["Factory, Repository,<br/>MergePolicy, Routine<br/>(agent-system)"]
  src["configsource.Source<br/>every replica"]
  asm["resources.Assemble"]
  live[("config.Live")]
  rd["Readers<br/>call Current() once per decision"]
  sub["Subscribers<br/>connections, fence, pollers,<br/>meter, metrics"]
  res -- "list + watch, 5 min resync" --> src
  file --> src
  src --> asm --> live
  live --> rd
  live -- "on publish" --> sub
```

`Source` lists the four kinds through the uncached API reader, so a replica never serves a stale
cache. When `Assemble` refuses an object, `Source` substitutes the last spec it accepted for that
object and assembles again; the result goes into `config.Live`. A watch event on any of the four
kinds, or the five-minute resync, runs it again. A reader calls `Current()` once at the top of a
decision and drops the result afterwards, so one decision never sees two configurations.

On each publish the subscribers re-derive what depends on the catalogue:

- Repository connections are synced. A repository already served keeps its working connection when
  a reconnect fails, and the factory retries every minute. A new repository that cannot be wired
  (a GitHub App not installed, a merger key missing) is not served, and
  `maku_factory_config_wire_errors_total{repository}` counts it; its `Connected` condition is `False`
  `WiringFailed` with the error, the factory serves the others, and the retry wires it within a
  minute of the cause being fixed, with no restart.
- The fence's repository list, the issue pollers, the meter and the metric labels are rebuilt.
- A removed repository's `repository_owned` gauge keeps its last value until the next restart, and its tasks wait (re-checked every five minutes) until a publish serves its repository again while its poller skips passes and the API refuses requests with `repository_not_allowed`.

The source runs on every replica, not only the leader, so a follower serves the settings API from
the same configuration. Only leader-only work stays leader-only.

### Live fields and fields that need a rollout

| Live: applies on the next decision | Startup: needs a rollout |
|---|---|
| The catalogue: `control`, `defaults`, `tiers`, `templates`, `caps`, `budgets`, `facts`, `brief`, `resume`, `scoper`, `loops`, `workflows`, `mergeGuardrails`, `meter.prices`, `triage.controlPercent` | `policyManagement`, `coordination`, `hardening`, `api` (including `api.systemIssuerMode`), `skillScan`, `skills.trustedSources`, `runs`, `sandbox`, `demo`, `broker`, `github`, `factory` |
| `repositories`: adding or removing one, and each one's settings, classes and merge rules | `intake`, `meter.url`, `meter.query`, `meter.logsURL`, `meter.throttleQuery`, `meter.throttle`, `runs`, `poll`, `tracing`, `factoryLogin`, `agentsLogin`, `roomsURL`, `runlore.listen`, `triage.classifierURL` |

### What happens when a change is refused, and at startup

- A refused object keeps its last accepted version in memory while the process runs; after a restart, an invalid object is not served.
- Before starting the manager, the factory runs the first sync. If nothing is servable yet, `/healthz` and `/startupz` answer 200 on `:9090` while `/readyz` answers 503 (`waiting for a servable config:`) and retries with exponential backoff (5 s to 60 s). Once a sync serves and caches sync, `/readyz` turns 200, so GitOps rollouts never crash-loop or deadlock while CRDs and resources arrive.
- Deleting the only `Repository` logs `config not servable, keeping the current one` and keeps the last config until restart.
- A malformed config file (empty, not YAML, unknown key, or duplicate `coordination`/`hardening` block) or a `Forbidden` list response fails startup immediately. With no CRDs installed, the factory runs from the file alone and picks up CRDs installed later on resync.
- Each task records `status.configGenerations` (`factory`, `repository`, `mergePolicy`) beside `configHash` for audit while reading the current live configuration on each decision.

## Nothing is lost while the sandbox lives

The harness keeps its own event store, so a broker or database outage delays the log without losing
events.

| Failure | Behaviour |
|---|---|
| Broker unreachable at start | The bridge retries `hello` with backoff up to 5 s, forever. The sandbox never stops for it |
| Broker or database down mid-run | The bridge buffers up to 8 MiB, then stops polling (back-pressure) and resumes from the log's cursor. Past the cap it still answers what the policy decides alone (allow, deny); a step that needs a human waits, unasked, until the buffer drains, rather than being rejected for the outage |
| Bridge restarted | `hello` returns the last stored cursor; re-sent items are dropped by their idempotency key |
| Harness cold start (agent-server ~85 s under gVisor) | A failed harness read waits at most 2 poll intervals until the harness first answers, then at most 10 |
| Conversation ends | Each status change reads the harness log to its end at once, before agent-run stops agent-server |
| Pod terminating | The bridge reads what the log has left to its end, if the harness is still up, and flushes within 25 s of the 30 s grace period |
| Room sealed (`410`) | The bridge stops mirroring |
| A run ends or is revoked | Its connections are dropped on the watch event, not at a later token check |

A replayed harness event keeps its key: event *i* owns item keys `4i … 4i+3` (at most four log items
per harness event). One known limit: if the harness skips an event file it cannot read,
a restarted bridge can miss that event or re-append later ones under new keys.
