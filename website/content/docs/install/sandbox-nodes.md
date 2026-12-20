---
title: "Sandbox nodes"
weight: 10
description: "Maku runs agents on Agent Substrate by default (gVisor for public, Kata/Cloud Hypervisor microVM for internal), with pod mode (RuntimeClass) retained as fallback."
diataxis: reference
aliases:
  - /docs/sandbox-nodes/
---

Maku runs agents inside **Agent Substrate** sandboxes by default: **gVisor** for `public`
repositories and **Kata/Cloud Hypervisor microVMs** for `internal` repositories. Each run gets an
isolated actor behind default-deny DNS and L7 egress (`atenet-egress`) with zero credentials mounted
inside the sandbox, and `maku-bridge` runs outside the actor over `atenet-router` mTLS (see
[Sandboxing]({{< relref "/docs/concepts/sandboxing.md" >}}) for the architecture and isolation model).

**`pod` mode** is retained as a fallback for clusters without Agent Substrate: each run pod runs
under the `RuntimeClass` `maku.sandbox.runtimeClassName` names (default `gvisor`), and the run-pod
admission policy refuses any other. The nodes, and the runtime on them, are yours.
`sandbox.unsafeAllowRunc` runs agents on the node's own runtime: the demo and kind only, and the
render refuses it without the demo's `demoValues`.

## Agent Substrate worker pools (default)

| Data class | Isolation tier | Substrate pool |
|---|---|---|
| `public` | gVisor (`runsc`) | `gvisor` `WorkerPool` |
| `internal` | Kata Containers / Cloud Hypervisor microVM (KVM) | `microvm` `WorkerPool` |

Install upstream Agent Substrate (`v1.1.0+`) with dedicated worker nodes for each pool. On GKE,
`gvisor` and `microvm` pools run with per-actor GCS snapshot tokens; on EKS, track shared S3
snapshot scoping (the `run-path` preflight surfaces `substrate_s3_shared_snapshot_role` as a
notice).

## `pod` mode fallback (`RuntimeClass`)

When using `pod` mode instead of Agent Substrate, provide a sandbox `RuntimeClass` on your nodes:

| Platform | The runtime | `sandbox.runtimeClassName` |
|---|---|---|
| GKE | a node pool with GKE Sandbox enabled, which brings gVisor and its RuntimeClass `gvisor` (handler `gvisor`) | `gvisor` |
| k3s | gVisor's `runsc` and its containerd shim on each node, added to k3s's containerd through its config template | `gvisor` |
| kubeadm | gVisor's `runsc`, or Kata Containers, registered as a containerd runtime handler | `gvisor`, or your Kata class |
| EKS | no managed sandbox: a node group whose image (a custom AMI, or a Bottlerocket variant) carries a `runsc` or Kata handler in containerd | the class you create for it |

Where the cluster has the handler but no RuntimeClass, `maku.runController.createRuntimeClass: true`
with `runtimeHandler` renders one under the class's name. The preflight's `runtimeclass` check fails
`runtimeclass_missing` when the class does not exist, and the run-controller refuses runs until it
does ([operations]({{< relref "/docs/operate/failures.md#the-run-controllers-preflight" >}})).

A sandbox pool may scale from zero: the preflight's network probe is often the pod that wakes it,
and it waits up to 10 minutes for a scale-up the cluster autoscaler triggered before it refuses runs
([operations]({{< relref "/docs/operate/failures.md#the-run-controllers-preflight" >}})).

A cold sandbox node costs a run 1.5 to 3.5 minutes at start: the image pull and the sandbox's own
boot land on the run's clock, before its clone. A low-priority placeholder pod that keeps the run
images on one node removes most of it for the price of one idle pod. The nodes are yours,
so the chart ships none: schedule the placeholder on a window yourself (for example, on the reference
platform, 08:00-19:00 Europe/Paris on weekdays), and let the mechanism own the `replicas`
field so Flux does not revert it.

## Size the runs namespace

`maku.runsQuota` puts a ResourceQuota on the runs namespace, a safety net behind the factory's own
slots and budgets. A run whose pod the quota refuses waits `Pending` (`QuotaExceeded`, retried every
30 s); it never fails. The default holds about ten small runs (a small run is the harness, 1-2 CPU and
2-4 GiB, plus its bridge and gate):

| `maku.runsQuota.hard` | Default |
|---|---|
| `pods` | `25` |
| `requests.cpu`, `limits.cpu` | `16`, `32` |
| `requests.memory`, `limits.memory` | `32Gi`, `64Gi` |

Raise it, and the sandbox pool, for the options that add containers to a run:

| Option | Per opted-in run |
|---|---|
| The browser sidecar (a Repository with `spec.screenshots`) | +512 MiB request, +2 GiB limit (`maku.runController.browser.resources`) |
| Each loopback service (`spec.runtime.services`: Postgres, Redis) | +256 MiB request, +1 GiB limit (`maku.runController.services.resources`) |
| A larger `spec.runtime.size` | that size's harness resources |
