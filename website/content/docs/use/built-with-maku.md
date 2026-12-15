---
title: "Built with Maku: headlamp-crossplane-trace"
linkTitle: "Built with Maku"
weight: 70
description: "End-to-end case study of building an open-source Crossplane v2 Headlamp plugin from an empty repository through v0.2.1 with Maku: 41 merged PRs, 582 tests, $60.12 merged spend, live screenshots, and screencast."
---

To test Maku on a greenfield repository and evolve it across two releases, we built [**Smana/headlamp-crossplane-trace**](https://github.com/Smana/headlamp-crossplane-trace) (`v0.2.1`) — an open-source [Headlamp](https://headlamp.dev/) plugin for [Crossplane v2](https://docs.crossplane.io/) that pinpoints why a composite resource is not `Ready`.

The rule was strict: **words only**. The maintainer wrote GitHub issues, answered in rooms, reviewed PRs, and merged them — with **zero hand-written application code** (the only non-Maku commits were `.github/workflows/` YAML, where the agents App lacks `workflows: write`, and release tags).

## At a glance

| Release | Highlights | Merged PRs | Tests | Merged Spend | Total Spend |
|---|---|---:|---:|---:|---:|
| `v0.1.3` | Greenfield scaffold, pure trace engine, Run Skill, initial UI & SVG topology | 21 | 276 | `$21.09` | `$28.68` |
| `v0.2.1` | Official `@kinvolk/headlamp-plugin` 0.14 + React 18, 9-state status & stale marker, Cluster XR scopes, MUI dark theme, URL-synced filters, Copy CLI, native Headlamp Map `KubeObject` source, Playwright e2e | 20 | 582 | `$39.03` | `$65.60` |
| **Total** | **Empty repository → production Headlamp v0.45 plugin on GKE** | **41** | **582** | **`$60.12`** | **`$94.28`** |

All numbers come directly from Maku `Task` records on `gcp-0` (`v0.61.1`, `glm-5.4` implementer, `gemini-4-neon` reviewer). Average cost across merged PRs: **`$1.47`**.

## Live inside Headlamp v0.45 on GKE (`v0.2.1`)

<video controls muted playsinline preload="metadata" poster="/media/headlamp-crossplane-trace-v0.2-poster.jpg" style="width:100%;border-radius:10px;border:1px solid rgba(128,128,128,0.25);margin:1rem 0;">
  <source src="/media/headlamp-crossplane-trace-v0.2.mp4" type="video/mp4" />
  <a href="/media/headlamp-crossplane-trace-v0.2.mp4">Download the live Headlamp v0.2.1 screencast (MP4, 12 s)</a>
</video>

- **Dynamic XR list (dark mode)**: discovers all 22 live XRs across 4 XRDs (`App`, `GCPWorkloadIdentity`, `KVStore`, `SQLInstance`) with URL-synced Kind/Namespace/Search filters and real `<a href>` links.

![Composite Resource List in Headlamp dark mode](/images/showcase/headlamp-xr-list.png)

- **Live Trace page (`App/image-gallery`)**: 29 nodes, 28 edges, nine-state `Ready` callout, one-click **Copy CLI** (`crossplane resource trace ...`), and native Headlamp resource detail links.

![Live Trace Page in Headlamp for App/image-gallery with 29 nodes and 28 edges](/images/showcase/headlamp-trace-live.png)

- **Native Headlamp Map source**: registers `{ id, label, icon, useData }` with real Headlamp `KubeObject` / `makeCustomResourceClass` instances so Crossplane XRs and composed resources render directly in Headlamp's Map.

![Headlamp Map source selector showing Crossplane registered alongside Flux and Workloads](/images/showcase/map-sources-crossplane.png)

![Crossplane resources rendered live inside Headlamp Map in dark mode](/images/showcase/map-topology.png)

## Maku features exercised

### Sandbox checks, parallel rooms, and approve-to-merge

Every implementer run executed `tsc`, `eslint --max-warnings 0`, `vitest` / `headlamp-plugin test`, `storybook-build`, and `build` inside its own gVisor sandbox before opening a PR. Independent slices ran concurrently in parallel rooms with zero merge conflicts, and approved PRs merged automatically once CI went green.

![Slice 2 room timeline in Maku Web UI](/images/showcase/room-bcqwtfsj.png)

### Run Skills (`skill: generate`) and Repository Lessons (`/factory remember`)

A `skill: generate` issue drafted `.agents/skills/crossplane-v2-plugin-conventions/SKILL.md`, which subsequent implementer and reviewer runs loaded automatically — paired with repository lesson `L-1` taught directly from a PR comment:

```text
/factory remember Crossplane v2 uses namespaced composite resources and spec.crossplane.resourceRefs (never v1 Claims or spec.resourceRefs); keep src/trace/ pure TypeScript with zero React or Headlamp imports, and never drop missing or unreadable objects from the trace tree.
```

![Run skill generation room y33t3tce in Maku Web UI](/images/showcase/room-y33t3tce-skill.png)

![Repository lesson L-1 on the Maku Learning page](/images/showcase/learning-page.png)

### Loopback browser screenshots

With `screenshots.enabled: true`, UI runs built `storybook-static/`, served it on `127.0.0.1`, captured screenshots through the loopback browser gate, and attached them directly to the room's Evidence view.

![Done room cycwe5qx showing loaded Run Skill and expanded loopback Playwright Evidence screenshot](/images/showcase/room-cycwe5qx-evidence.png)

## Browse and install

Every change stayed inspectable in a room, verified by sandbox checks and an independent reviewer, and gated by CI before landing on `main`. Browse the source or install `v0.2.1` from [**Smana/headlamp-crossplane-trace**](https://github.com/Smana/headlamp-crossplane-trace).
