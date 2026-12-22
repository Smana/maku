---
title: Design choices by layer
aliases:
  - /docs/concepts/alternatives/
weight: 90
diataxis: explanation
description: "The alternatives considered for each layer of Maku, why the current choices won, the projects evaluated in detail, and what would make us reconsider."
---

{{< callout type="warning" >}}
**Living evaluation.** The agent ecosystem moves fast. Each detailed evaluation states when it was checked and what would reopen it, and the page grows as new candidates appear.
{{< /callout >}}

Comparing Maku with another factory? Start with [Compare]({{< relref "/docs/concepts/compare.md" >}}). This page is for people reviewing the architecture.

What alternatives did we consider for each layer of Maku, and why did the current choices win? A new candidate gets a row in [the table](#decisions-at-a-glance). If it could replace a whole layer, it also gets a detailed evaluation linked under [Projects evaluated in detail](#projects-evaluated-in-detail).

**In short:**

- **No candidate evaluated so far covers more than one or two layers.** The factory, the rooms, and the controls around them stay ours whatever we adopt.
- **Re-evaluated in December 2026:** `kagent` (`v1.1.0`) is dropped; direct upstream **Agent Substrate** (`v1.1.0+`, CNCF Sandbox) is now Maku's default sandboxing runtime (gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`; `pod` mode retained as fallback).

## How candidates are evaluated

- **Against code, not announcements.** Claims are checked in the project's repository at a pinned commit and linked.
- **On the work still ahead.** What is already built does not count in its favour; what adopting a candidate would still leave us to build does.
- **Against Maku's requirements:**
  - runs on standard Kubernetes (including EKS and GKE);
  - every workload gets its own identity and default-deny egress policy;
  - no long-lived credential reaches a sandbox (ideally zero credentials in the sandbox);
  - open source first, with non-bypassable OSS authorization.

## Where each tool fits

A self-hosted coding-agent factory has five layers. Most "agent platforms" cover one or two of them; Maku needs all five.

![Where each tool fits. Ours: maku-factory controller, + maku/merge-gate; Temporal: durable, workflows (watched); dsh-superagent: LLM router, + tickets, no sandbox; Ours: rooms, (maku-broker + Postgres log); kagent sessions: single owner; agentgateway, (chosen); otari: LLM gateway, (watched); agentmesh: agent network, behind a gateway (watched); OpenHands, (default); OpenCode, (opt-in); and 4 more](/images/diagrams/docs-concepts-alternatives-where-each-tool-fits.svg)

## Decisions at a glance

| Layer | Chosen | Alternatives considered | Why |
|---|---|---|---|
| **Runtime** | `maku-run-controller` + direct **[Agent Substrate](#agent-substrate)** (`v1.1.0+`, gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`); `pod` mode (`gvisor`) retained as fallback ([ADR-0041]({{< relref "/docs/decisions/0041-agent-sandbox-gvisor-al2023.md" >}}), [ADR-0062]({{< relref "/docs/decisions/0062-agent-runtime-remains-agent-sandbox.md" >}})) | `maku-run-controller` `pod` mode + [gVisor](https://gvisor.dev), `kagent` (dropped), `google/ax`, bare Kata/Firecracker, OpenHands Enterprise, Coder, E2B/Daytona | Direct upstream **Agent Substrate** (`v1.1.0+`, CNCF Sandbox) closed prior blockers — zero-secret egress credential injection, CNI-agnostic DNS + L7 egress, gVisor and Kata/Cloud Hypervisor microVMs, multi-container actors, and warm snapshots — and is now Maku's default sandboxing runtime. `pod` mode (`maku-run-controller` + gVisor) remains available as a fallback on clusters without Substrate |
| **Harness** | [OpenHands](https://github.com/OpenHands/software-agent-sdk) agent-server by default, [OpenCode]({{< relref "/docs/use/repositories/opencode-harness.md" >}}) opt-in (`defaults.harness: opencode` or a `harness:opencode` label), [Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}) opt-in on `openai` aliases | Headless Claude Code ([ADR-0065]({{< relref "/docs/decisions/0065-harnesses-that-are-not-open-source.md" >}})), kagent's harnesses, ax's Antigravity agent, [DeepSeek Harness](#dsh-superagent-prototype) | All three are open source, headless and support MCP; OpenHands and OpenCode work with any OpenAI-compatible model. OpenCode's image is lighter; Maku adds its loop guard and room, provider, and recovery adapters (paired trial [results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-harness-paired-trial-2026-11-26.md)). `kagent v1.1.0` adds durable-HITL Claude Code and Codex harnesses on Substrate, but neither OpenCode nor OpenHands is native there (both need a BYO gRPC A2A + `TaskStore` adapter); Antigravity is Gemini-only; DeepSeek Harness lacks a stable HTTP API |
| **Gateway** | [agentgateway](https://agentgateway.dev) (`maku-gateway` chart, [ADR-0053]({{< relref "/docs/decisions/0053-agent-router-on-agentgateway.md" >}})) | Envoy AI Gateway (Agent Router 1.1), [otari](#otari), [agentmesh](#agentmesh) | See [The model gateway]({{< relref "/docs/install/gateway.md" >}}). agentgateway enforces JWT `sub` prefixes and per-alias audiences directly via CEL, ships current MCP authorization, and idles at ~6–8 MiB. otari lacks Kubernetes packaging, token exchange, and per-data-class listeners; agentmesh sits behind a gateway rather than replacing one |
| **Gateway guardrails** | Gateway guard hooks + open classifiers + structural boundaries outside the sandbox | [Google Model Armor](#google-model-armor), NeMo Guardrails, Guardrails AI, LlamaFirewall, ShieldGemma, llm-guard | Filters add evidence, never the security boundary: the boundaries remain per-run identity, per-role tool rules, egress allow-lists, safe outputs ([ADR-0061]({{< relref "/docs/decisions/0061-agents-write-through-safe-outputs.md" >}})), and the merge gate. Model Armor is an inline cloud SaaS on Google infrastructure only |
| **Rooms** | A log we own: `maku-broker` on PostgreSQL (`LISTEN`/`NOTIFY`, [ADR-0044]({{< relref "/docs/decisions/0044-room-session-protocol.md" >}})) | OpenHands shared conversations, ACP, A2A through a gateway, Valkey Streams, NATS JetStream, ax or Substrate sessions, kagent sessions | **Protocols:** none records who said what across multiple humans and agents, or who may approve. **Brokers:** an event commits to PostgreSQL first (fixing its gapless `seq` under append-only roles and RLS), then wakes replicas via `LISTEN`/`NOTIFY`; at a few events per second a second stateful broker adds operational weight without stronger guarantees |
| **Factory** | A custom Kubernetes controller (`maku-factory`) + namespace `ResourceQuota` ([ADR-0048]({{< relref "/docs/decisions/0048-agent-factory-orchestrator.md" >}})) | Argo Workflows, Tekton, Temporal, Crossplane `Task` composition, gh-aw, OpenAI Symphony, DeepSeek dsh-superagent | A task's state lives in Kubernetes objects and GitHub; waiting hours on CI or review is a cheap requeue so restarts lose nothing. Budgets, merge policies, and the kill switch are domain logic any workflow engine would still need. Temporal suits code-driven workflows and stays watched |
| **Merge gate** | Maku's built-in merge gate (`maku/merge-gate` status required by a repository ruleset) | [policy-bot](https://github.com/palantir/policy-bot), required reviews, rulesets alone, Prow/tide, Mergify, Kodiak | The policy is a reviewable `MergePolicy` object in Git, the gate decides each head from diff shape, paths, caps, reviewer verdict, and CI, and merge authority stays isolated to one dedicated GitHub App |

## What would make us reconsider

Each layer's reconsideration triggers — when Temporal, NATS JetStream, microVMs, otari, warm pools, agentmesh, OpenCode, DeepSeek Harness, or Google Model Armor would win — are recorded with the October and November 2026 evaluations in [the evaluation records](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-11-14-alternatives-evaluations.md#what-would-make-us-reconsider). The December 2026 re-evaluation of `kagent` and **Agent Substrate** supersedes their November entries below.

## Projects evaluated in detail

<span id="googleax"></span><span id="agent-substrate"></span><span id="kagent"></span><span id="opencode"></span><span id="temporal"></span><span id="openai-symphony"></span><span id="otari"></span><span id="agentmesh"></span><span id="google-model-armor"></span><span id="dsh-superagent-prototype"></span><span id="would-rebuilding-on-kagent--substrate-be-simpler"></span>

Checked in October and November 2026 across `google/ax`, `Agent Substrate`, `kagent`, `OpenCode`, `Temporal`, `OpenAI Symphony`, `otari`, `agentmesh`, `Google Model Armor`, and `dsh-superagent-prototype` (the earlier commit-pinned evaluations live in [the evaluation records](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-11-14-alternatives-evaluations.md)), then re-evaluated against live code in **December 2026** for `kagent v1.1.0` and `Agent Substrate v1.1.0` / `main`.

## December 2026 re-evaluation: drop kagent, adopt direct Agent Substrate

<span id="reconsidering-substrate-and-kagent-not-now-deliberately-open"></span><span id="reconsidering-substrate-not-now-deliberately-open"></span>

Re-checked on **2026-12-20** against [`kagent-dev/kagent@v1.1.0`](https://github.com/kagent-dev/kagent/releases/tag/v1.1.0) (`52af2d35`, 2026-12-18) and [`agent-substrate/substrate@v1.1.0`](https://github.com/agent-substrate/substrate/releases/tag/v1.1.0) (2026-12-15) plus `main` (`6a1ae7c539`, 2026-12-19), evaluating the strongest long-term enterprise architecture without weighting migration effort.

### Why kagent is dropped

`kagent v1.1.0` made real progress: verified Kubernetes `TokenReview` auth for machine callers, native Claude Code and Codex harnesses using Substrate gateway credential injection and durable deferred HITL across `VOLUMES` restarts, standalone `SandboxTemplate`/`SandboxService` TTLs, `RevertSession` crash recovery, and `VOLUMES`-only checkpoints and forks.

Even as an internal backend behind Maku, `kagent` remains the wrong layer between Maku and Substrate:

| Blocker | Verified in `kagent v1.1.0` code |
|---|---|
| **Open-core authorization boundary** | [`cmd/controller/main.go`](https://github.com/kagent-dev/kagent/blob/v1.1.0/go/core/cmd/controller/main.go) wires only `InsecureAuthenticator` or unverified `ProxyAuthenticator`, and [`pkg/app/app.go`](https://github.com/kagent-dev/kagent/blob/v1.1.0/go/core/pkg/app/app.go) defaults `Authorizer` to `NoopAuthorizer` ([`EP-1270`](https://github.com/kagent-dev/kagent/blob/v1.1.0/design/EP-1270-scoped-authorization.md) keeps roles and policies outside OSS). OIDC + RBAC belong to Solo Enterprise |
| **Single-container runtime limit** | [`HarnessWorkload`](https://github.com/kagent-dev/kagent/blob/v1.1.0/go/api/v1alpha3/harness_types.go) and [`SandboxTemplateWorkload`](https://github.com/kagent-dev/kagent/blob/v1.1.0/go/api/v1alpha3/sandboxtemplate_types.go) accept a single container image, blocking Maku's isolated `maku-browser` Playwright sidecar and opt-in loopback PostgreSQL/Redis test services |
| **Incompatible session model and duplicate state** | Sessions stay 1 creator : 1 `Agent` : 1 `Actor` with read-only shares ([`session/share.go`](https://github.com/kagent-dev/kagent/blob/v1.1.0/go/core/internal/service/session/share.go)) and turn-based A2A dispatch (no mid-turn human steering). Keeping Maku's rooms, multi-role workflows, four-eyes approvals, and 3-role Postgres RLS audit log means operating a third control plane and third PostgreSQL database |
| **Harness and factory gaps** | OpenCode and OpenHands are not native harnesses and require a BYO gRPC A2A + `TaskStore` adapter ([`translator/byo/compiler.go`](https://github.com/kagent-dev/kagent/blob/v1.1.0/go/core/internal/translator/byo/compiler.go)); per-execution budgets ([kagent#2854](https://github.com/kagent-dev/kagent/issues/2854)) remain open; no factory intake, merge gate, safe outputs, lessons, or skill scans exist; `go.mod` still pins the `kagent-dev/substrate` fork |

**Worth borrowing from `kagent v1.1.0`:** using `VOLUMES`-only snapshots (rather than `MEMORY`) for cross-upgrade-safe checkpoints and forks so runtime CVE upgrades never break suspended runs and forks never inherit frozen process state.

### Why direct Agent Substrate is now the default sandboxing runtime

Several blockers from the October–November 2026 evaluations closed in `v1.0.0`–`v1.1.0`:

- **Governance and adoption:** donated to **CNCF Sandbox** alongside gVisor, with ~70 cross-organization committers in `v1.1.0` (Kubernetes core, Google, Red Hat/Kata, Microsoft, Solo.io) and GKE GA.
- **Packaging and API security:** multi-arch release images published on `ghcr.io` ([substrate#2730](https://github.com/agent-substrate/substrate/issues/2730)), upstream Helm chart merged on `main` ([substrate#4149](https://github.com/agent-substrate/substrate/pull/4149), backport [substrate#4688](https://github.com/agent-substrate/substrate/pull/4688)), **always-on embedded OpenFGA authorization** on `ate-api-server`, and Kubernetes 1.37 GA on EKS and GKE ([substrate#1898](https://github.com/agent-substrate/substrate/issues/1898)).
- **Zero-secret sandboxes and CNI-agnostic egress:** `atenet-egress` now supports WebSocket over HTTP/1.1, **RFC 8693 token exchange**, HTTPS client-cert injection, custom CA bundles, and pluggable `credentialUri` providers, paired with a sandbox DNS relay (`NXDOMAIN` on unlisted hosts) and per-`WorkerPool` NetworkPolicies. Wrapping Maku's token minter as a credential provider removes GitHub and model credentials from inside the sandbox entirely.
- **Hardware microVMs, multi-container actors, and warm lifecycles:** Kata 4.4 / Cloud Hypervisor v53.1 microVMs alongside gVisor `20261207.3`, per-actor OOM isolation, multi-container `ActorTemplate`s (up to 10 containers sharing localhost, preserving `maku-browser` and loopback DB/Redis sidecars), OCI `image` volumes, `goldenEgressPolicy`, ~3 s golden starts, and hot suspend/resume across PR review and CI cycles.

**Design trade-offs and open upstream items to account for in the Substrate spec:**

| Area | Verified state (`v1.1.0` / `main` `6a1ae7c539`) | Design implication for Maku |
|---|---|---|
| **Worker pod privileges** | `ateworker` runs non-privileged (`privileged: false`) but `UID 0` with `SYS_ADMIN`/`NET_ADMIN` and unconfined AppArmor/seccomp ([`workerpool_apply.go`](https://github.com/agent-substrate/substrate/blob/main/cmd/atecontroller/internal/controllers/workerpool_apply.go); worker seccomp open in [substrate#2750](https://github.com/agent-substrate/substrate/pull/2750)) | Needs dedicated worker nodes and a Pod Security exemption; using **`microvm` pools** keeps hardware KVM isolation strictly stronger than gVisor pods |
| **AWS / EKS & storage parity** | Per-actor snapshot tokens work on GCS only (S3 uses `atelet`'s shared pod role); per-actor snapshot envelope encryption ([substrate#3998](https://github.com/agent-substrate/substrate/issues/3998)), AWS install tooling ([substrate#2240](https://github.com/agent-substrate/substrate/issues/2240)), and gVisor CPU leveling ([substrate#1657](https://github.com/agent-substrate/substrate/issues/1657)) remain open; egress Actor UID binding is open in [substrate#4674](https://github.com/agent-substrate/substrate/pull/4674) | GKE is ready first; AWS/EKS requires tracking S3 scoping and `#3998`. Unique UUID actor names mitigate `#2208`/`#4674` |
| **Actor contract & ingress** | `Actor` has no per-actor `env`/ConfigMap mounts, no `ActiveDeadlineSeconds`, and no K8s `ResourceQuota`/`Kueue` visibility; egress identity is per-Actor | `maku-factory` enforces hard timeouts and concurrency, dispatches task/rules into warm actors, and runs `maku-bridge` **outside** the actor over `atenet-router` mTLS (removing the room token from the sandbox) |
| **MITM CA & large workspaces** | `HttpsRule` credential injection uses a Substrate MITM CA; cross-node `MEMORY` restore scales with workspace + RAM size | Scope MITM strictly to credential-injected endpoints (`github.com`, `api.github.com`, `maku-gateway`, `maku-broker`), keep package registries on `tls_passthrough`, and use OCI `image` seeds, CSI `ExternalVolumes`, or `VOLUMES`-only suspend for large repositories |

`AgentRun` stays the stable contract with direct Agent Substrate as Maku's default sandboxing runtime (gVisor for `public`, Kata/Cloud Hypervisor microVM for `internal`) and `pod` mode retained as fallback; `maku-factory`, `maku-broker`, `maku-gateway` (`agentgateway`), and our OpenCode/OpenHands harnesses remain ours.

## Sources

- [kagent v1.1.0 release](https://github.com/kagent-dev/kagent/releases/tag/v1.1.0) and [EP-1270 scoped authorization](https://github.com/kagent-dev/kagent/blob/v1.1.0/design/EP-1270-scoped-authorization.md)
- [Agent Substrate v1.1.0 release](https://github.com/agent-substrate/substrate/releases/tag/v1.1.0), [security overview](https://github.com/agent-substrate/substrate/blob/main/docs/security/security.md), and [threat model](https://github.com/agent-substrate/substrate/blob/main/docs/security/threat-model.md)
- [Detailed project evaluations (Oct–Nov 2026)](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-11-14-alternatives-evaluations.md)
- [Agent Factory v1 review](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-10-12-agent-factory-v1-review.md)
- [OpenCode as a second harness: research and design](https://github.com/Smana/ai-native-ref/pull/404)
- [otari evaluation](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-10-20-otari-evaluation-research.md)
- [kagent evaluation (Oct–Nov 2026)](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-10-04-kagent-evaluation-research.md)
- [Runtime research and ecosystem re-check](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-10-01-agent-ecosystem-recheck-research.md)
