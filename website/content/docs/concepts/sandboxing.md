---
title: "Sandboxing"
weight: 45
description: "Why Maku defaults to Agent Substrate (gVisor for public, Kata/Cloud Hypervisor microVMs for internal), how zero-secret credential injection, ActorEgressPolicy, external maku-bridge and S3-backed sourceTag snapshot handoffs work, and when pod mode is used."
diataxis: explanation
---

Every Maku agent run executes inside an isolated sandbox with no mounted credentials and
default-deny egress. By default, Maku uses **Agent Substrate** as its sandbox runtime — running
`public` repositories in **gVisor** and `internal` repositories in hardware-virtualized **Kata
Containers + Cloud Hypervisor microVMs** — while retaining `runtimeMode: pod` for local clusters
(`kind`, `k3d`, `k3s`) and environments without Agent Substrate.

## Why Agent Substrate is the default

Standard Kubernetes pods share the host kernel unless paired with a sandbox `RuntimeClass`, mount
per-run tokens inside the pod's filesystem, and co-locate `maku-bridge` as a sidecar beside the
harness. Agent Substrate moves credentials, egress enforcement, and the bridge completely outside
the sandbox boundary:

| Property | Agent Substrate (`runtimeMode: substrate`, default) | Pod fallback (`runtimeMode: pod`) |
|---|---|---|
| Isolation tiers | `gvisor` (`runsc`) in `maku-public` for `public`; Kata + Cloud Hypervisor `microvm` (KVM) in `maku-internal` for `internal` | Single `RuntimeClass` (`gvisor` by default; `sandbox.unsafeAllowRunc` for local demos only) |
| Secrets in sandbox | **Zero**: no GitHub tokens, model keys, or room tokens mounted inside the Actor | Projected ServiceAccount tokens (gateway, room-broker in bridge sidecar) and per-run GitHub Secret |
| Egress enforcement | Per-actor `ActorEgressPolicy` enforced by `atenet-egress` outside the Actor | Per-run `CiliumNetworkPolicy` or `NetworkPolicy` + `CONNECT` egress proxy |
| `maku-bridge` placement | External Deployment in `agent-system` over `atenet-router` mTLS | Native sidecar container inside the run pod |
| Workspace handoffs | S3/GCS-backed `sourceTag` snapshots; resumed runs skip Phase 1 install hosts | Fresh clone on every run |

Keep `runtimeMode: pod` when running Maku on a developer laptop (`kind`, `k3d`, `k3s`), in
quickstart demos, or on clusters that do not yet provide Agent Substrate and Kubernetes `1.37+`
`PodCertificateRequest` support.

## How the pieces fit together

```mermaid
flowchart TB
  subgraph system["agent-system"]
    rc["maku-run-controller"]
    fac["maku-factory<br/>CredentialProvider :8083"]
    br["maku-bridge<br/>(external)"]
    brk["maku-broker<br/>:8443 · :8090"]
  end

  subgraph ate["ate-system · Agent Substrate"]
    rtr["atenet-router<br/>(mTLS)"]
    egr["atenet-egress<br/>ActorEgressPolicy"]
    snap[("S3 / GCS<br/>sourceTag snapshots")]
  end

  subgraph sandbox["Sandbox Actor (gVisor / microVM · zero secrets)"]
    har["maku-harness / maku-opencode / maku-codex"]
  end

  gw["Model gateway<br/>(agentgateway)"]
  gh["GitHub<br/>github.com · api.github.com"]

  rc -->|"CreateActor · ActorEgressPolicy<br/>(PodCertificateRequest + OpenFGA)"| ate
  br -->|"mTLS poll &amp; steer"| rtr
  rtr -->|"loopback harness API"| har
  br -->|"TLS :8443"| brk
  har -->|"all egress"| egr
  egr -->|"mTLS :8083 mint GitHub token"| fac
  egr -->|"injected GitHub token"| gh
  egr -->|"injected ActorJwt"| gw
  egr -->|"injected ActorJwt :8090"| brk
  sandbox <-->|"snapshot / restore sourceTag"| snap
```

Nothing inside the sandbox holds a credential or opens a connection to `maku-broker:8443`. All
control-plane calls from `maku-run-controller` and `atenet-egress` authenticate with short-lived
SPIFFE certificates issued through Kubernetes `1.37+` `PodCertificateRequest` projected volumes,
and Substrate's control plane authorizes every `Atespace` and worker operation through OpenFGA.

## Zero-secret credential injection

In `substrate` mode, neither GitHub tokens nor model provider keys ever enter the Actor's
filesystem or environment (`runtimeMode: substrate` refuses both `model.mode: secret` and
`allowUnsandboxed`).

- **GitHub tokens (`CredentialProvider` on `maku-factory:8083`):** When the harness calls
  `github.com` or `api.github.com`, `atenet-egress` intercepts the request and calls
  `maku-factory`'s `CredentialProvider` gRPC service on `:8083` over mTLS (served by every factory
  replica). `maku-factory` authenticates `atenet-egress`'s SPIFFE client certificate, binds the
  Actor's `actor_spiffe_id` to the requested credential URI, verifies that the `AgentRun` is live,
  matches its `Atespace` and `dataClass`, checks task/ledger binding and `AnnForgeAPI`, and mints a
  scoped per-run token from `minter.Roles`. The token is injected into the outbound request by
  `atenet-egress` and never exposed to code inside the Actor.
- **Model gateway and room tools (`ActorJwt`):** For the model gateway and `maku-broker:8090`
  (`room_*` tools), `atenet-egress` injects short-lived Substrate-minted `ActorJwt` bearer tokens
  (600 s default) scoped to the run's exact model alias audiences or `room-tools`.

## Per-actor egress (`ActorEgressPolicy`)

`maku-run-controller` creates a singleton `default` `ActorEgressPolicy` for each Actor before it
starts, enforced externally by `atenet-egress`:

- **Narrow HTTPS MITM** is enabled strictly for credential-injected endpoints: the model gateway,
  room tools (`maku-broker:8090`), cluster tools, `github.com`, and `api.github.com` (omitted when
  hardening sets `forge-api: deny`).
- **TLS passthrough** is used for package registries and Phase 1 toolchain install hosts on `public`
  runs; `maku-broker:8443` is never opened to Actors.
- **One-way install window close:** Once the harness finishes Phase 1 toolchain installation,
  `maku-run-controller` narrows the Actor's policy in place via `UpdateActorEgressPolicy` so
  install-only hosts are removed before the agent loop starts. When the run ends, the policy is
  deleted.

## External `maku-bridge`

Under Agent Substrate, `maku-bridge` runs outside the sandbox as a Deployment in `agent-system`
rather than as a sidecar inside the run pod. It reaches each Actor's loopback harness control
server over `atenet-router` mTLS (`:8444`), mirrors harness events into `maku-broker:8443`, and
relays human steering, interrupts, and approval decisions back to the harness. Because the bridge
lives outside the Actor, the room token never enters the sandbox namespace or runtime.

## S3-backed `sourceTag` snapshot handoffs

When a run completes or hands off to the next stage (for example, from tester to implementer, or
resuming a workspace after a revision), Agent Substrate snapshots the Actor's root filesystem to
object storage (S3 on AWS, GCS on GCP) and publishes an immutable tag.

The next `AgentRun` references that tag in `spec.sourceTag` (immutable after creation). Starting
from a `sourceTag` boots the new Actor directly from the saved workspace and installed toolchains,
cutting startup latency and skipping the Phase 1 install window altogether — `maku-run-controller`
never opens install-only hosts in the resumed Actor's `ActorEgressPolicy`.

## Related pages

- [Security controls]({{< relref "/docs/reference/security-controls.md#agent-substrate-security-controls" >}}) — normative invariants, mTLS/SPIFFE bindings, and residuals for Substrate and `pod` mode.
- [Sandbox nodes]({{< relref "/docs/install/sandbox-nodes.md" >}}) — configuring `gvisor` and `microvm` worker pools or `pod`-mode `RuntimeClass` nodes.
- [Architecture]({{< relref "/docs/concepts/architecture.md" >}}) — how sandboxing fits into the broader Maku service topology.
- [Security]({{< relref "/docs/concepts/security.md" >}}) — Maku's threat model and trust boundaries.
