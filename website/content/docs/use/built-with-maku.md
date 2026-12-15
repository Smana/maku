---
title: "Built with Maku: headlamp-crossplane-trace"
linkTitle: "Built with Maku"
weight: 70
description: "End-to-end case study of building an open-source Crossplane v2 Headlamp plugin from an empty repository through v0.2.1 with Maku: 41 merged PRs, 582 tests, $60.12 merged spend, live screenshots, and screencast."
---

To test Maku on a greenfield repository rather than its own codebase — and then evolve it through a full second release — we built [**Smana/headlamp-crossplane-trace**](https://github.com/Smana/headlamp-crossplane-trace) (`v0.1.3` → `v0.2.1`), an open-source [Headlamp](https://headlamp.dev/) plugin for [Crossplane v2](https://docs.crossplane.io/) that answers one operational question: **why is this composite resource not Ready?**

The rule was strict: **words only**. Once the repository was onboarded, the maintainer wrote GitHub issues, answered in rooms, reviewed PRs, and approved merges — and wrote **zero application code by hand** (the only non-Maku commits were `.github/workflows/` YAML, where the agents GitHub App intentionally lacks `workflows: write`, and release tags).

## What Maku shipped

`headlamp-crossplane-trace` is 100% generic across any Crossplane v2 installation and composition. It discovers every namespaced and cluster-scoped `CompositeResourceDefinition` (XRD) dynamically at runtime, walks `spec.crossplane.resourceRefs` and `metadata.ownerReferences`, computes a nine-state rollup with stale-generation detection, surfaces missing and RBAC-unreadable objects instead of hiding them, adapts natively to Headlamp's MUI light and dark themes, and feeds real Headlamp `KubeObject` nodes into Headlamp's built-in Map.

- **41 merged Maku PRs** (21 PRs from empty repo to `v0.1.3` + 20 PRs from `v0.1.3` to `v0.2.1` live on GKE Headlamp v0.45)
- **582 passing tests** across 25 test files (`headlamp-plugin tsc`, `eslint --max-warnings 0`, `headlamp-plugin test`, `storybook-build`, `headlamp-plugin package` + Artifact Hub metadata)
- **`$60.12`** across the 41 merged PRs (**`$94.28`** total including failed/split attempts — **`$1.47`** average per merged PR)

### Live inside Headlamp v0.45 on GKE (`v0.2.1`)

<video controls muted playsinline preload="metadata" poster="/media/headlamp-crossplane-trace-v0.2-poster.jpg" style="width:100%;border-radius:10px;border:1px solid rgba(128,128,128,0.25);margin:1rem 0;">
  <source src="/media/headlamp-crossplane-trace-v0.2.mp4" type="video/mp4" />
  <a href="/media/headlamp-crossplane-trace-v0.2.mp4">Download the live Headlamp v0.2.1 screencast (MP4)</a>
</video>

The composite resource list adapts natively to Headlamp's MUI dark theme, discovers all 22 live XRs across 4 XRDs dynamically, syncs Kind/Namespace/Search filters to the URL, and uses real `<a href>` links for middle-click and browser history:

![Composite Resource List in Headlamp dark mode](/images/showcase/headlamp-xr-list.png)

Clicking any composite resource opens its live trace page with an embedded SVG resource topology diagram, one-click **Copy CLI** (`crossplane resource trace ...`), Headlamp resource detail links, and the nine-state rollup callout:

![Live Trace Page in Headlamp for App/image-gallery with 29 nodes and 28 edges](/images/showcase/headlamp-trace-live.png)

In `v0.2.1`, the plugin registers a real `{ id, label, icon, useData }` Headlamp Map source (`Crossplane`) with native `KubeObject` / `makeCustomResourceClass` instances so Crossplane XRs and composed resources render directly inside Headlamp's built-in Map:

![Headlamp Map source selector showing Crossplane registered alongside Flux and Workloads](/images/showcase/map-sources-crossplane.png)

![Crossplane resources rendered live inside Headlamp Map in dark mode](/images/showcase/map-topology.png)

## From `v0.1.3` to `v0.2.1`: production-grade upgrade

After `v0.1.3` shipped, we ran a second full release cycle (`v0.2.0` + `v0.2.1`) driven entirely through Maku — migrating the plugin to the official `@kinvolk/headlamp-plugin` 0.14 toolchain and React 18, implementing a nine-state status model (`src/trace/status.ts`) with stale-generation markers, supporting both Namespaced and Cluster XR scopes, replacing the v0.1 map stub with a real Headlamp Map source, restyling every page on Headlamp's MUI theme with URL-synced filters and Copy CLI, adding a Playwright e2e harness, and fixing two live Headlamp v0.45 bugs (`KubeObject` wrapping in `src/integrations/map.ts` and native `<Select>` label shrink in `src/xr/list.tsx`) caught during live GKE verification.

- **20 merged Maku PRs** (`#53`, `#57`, `#60`, `#62`, `#65`, `#69`, `#70`, `#72`, `#74`, `#76`, `#82`, `#83`, `#86`, `#87`, `#90`, `#91`, `#94`, `#96`, `#102`, `#103`)
- **+306 new tests** (`276` → `582` passing tests)
- **`$39.03`** across the 20 merged PRs (**`$65.60`** total across 38 tasks / 67 runs, `v0.61.1`, `glm-5.4` implementer, `gemini-4-neon` reviewer)

## Maku features exercised in the open

### 1. Onboarding, sandbox checks, and approve-to-merge

The repository was onboarded with `maku repo add`, configured with `checks.egress: [npm, node]` and `screenshots.enabled: true`, and verified with `maku repo check`. Every implementer run executed `npm ci`, `tsc`, `eslint`, `vitest`, and `storybook-build` inside its own sandbox before opening a PR.

On Slice 2 (`buildTrace`), the implementer ran in 11 minutes (`$0.51`), the reviewer approved in 3 minutes (`$0.18`), CI went green in 14 seconds, and Maku's merger App merged the PR automatically in under 5 seconds after maintainer approval:

![Slice 2 room timeline in Maku Web UI](/images/showcase/room-bcqwtfsj.png)

### 2. Run Skills (`skill: generate`) and Repository Lessons (`/factory remember`)

Before the UI slices, we filed a `skill: generate` issue (`#8`) asking Maku to codify the repository's Crossplane v2 and Storybook conventions. Maku probed the Storybook config live, drafted `.agents/skills/crossplane-v2-plugin-conventions/SKILL.md`, fixed a frontmatter `maku-roles` review comment in 2 minutes, and automatically offered and loaded the skill on every subsequent implementer and reviewer run:

![Run skill generation room y33t3tce in Maku Web UI](/images/showcase/room-y33t3tce-skill.png)

In parallel, we taught a repository lesson (`L-1`) directly from a merged PR comment:

```text
/factory remember Crossplane v2 uses namespaced composite resources and spec.crossplane.resourceRefs (never v1 Claims or spec.resourceRefs); keep src/trace/ pure TypeScript with zero React or Headlamp imports, and never drop missing or unreadable objects from the trace tree.
```

![Repository lesson L-1 on the Maku Learning page](/images/showcase/learning-page.png)

### 3. Loopback browser screenshots and parallel rooms

With `screenshots.enabled: true`, UI runs built `storybook-static/`, served it on `127.0.0.1`, captured screenshots through the loopback browser gate, and attached them directly to the room's Evidence view — alongside the loaded Run Skill (`Loaded: crossplane-v2-plugin-conventions`):

![Done room cycwe5qx showing loaded Run Skill and expanded loopback Playwright Evidence screenshot](/images/showcase/room-cycwe5qx-evidence.png)

Independent slices and fixes ran concurrently in separate rooms on the same repository (for example, the Trace Page and the Headlamp Map Source ran in parallel and merged cleanly with zero conflicts). Once `v0.1.0` shipped, we bound a weekly `doc-drift` upkeep routine and a `docs` shadow merge policy to `Repository/headlamp-crossplane-trace`.

## Exact cost & run breakdown (`v0.1.3` greenfield)

Every number below is read directly from the `Task` records on `gcp-0` (`v0.61.1`, `glm-5.4` implementer, `gemini-standard` reviewer):

| Issue | Room | PR | Runs | Cost | Scope |
|---|---|---|---:|---:|---|
| `#1` | `jw6ibhgq` | — | 0 | `$0.00` | Rejected at intake (`text_too_long`) |
| `#1` | `uetvxpua` | `#2` | 2 | `$1.24` | Slice 1 — TS/React/Vitest/Storybook scaffold + 3 fixtures |
| `#4` | `bcqwtfsj` | `#5` | 2 | `$0.69` | Slice 2 — pure `buildTrace` tree builder + 23 tests |
| `#6` | `uafpktca` | `#7` | 4 | `$0.64` | Slice 3 — pure `rollup` + deepest failing leaf (70 tests) |
| `#8` | `y33t3tce` | `#9` | 4 | `$1.21` | `skill: generate` Run Skill + 1 human review round |
| `#10` | `63p6eujp` | — | 2 | `$1.89` | Slice 4 attempt 1 (upstream provider out of credits) |
| `#11` | `lzx6cxm6` | — | 2 | `$2.58` | Slice 4 attempt 2 (stopped by 80-step no-commit watchdog) |
| `#12` | `n6bi7ft5` | `#13` | 2 | `$2.04` | Slice 4a — generic XRD discovery, XR list, 2 screenshots |
| `#14` | `kzbcjgyj` | `#16` | 1 | `$0.89` | Slice 4b — Trace page + 3 fixture screenshots *(parallel)* |
| `#15` | `g7idxh74` | `#17` | 1 | `$0.65` | Slice 5 — Headlamp Map source + 2 screenshots *(parallel)* |
| `#18` | `w27xxr5c` | `#19` | 3 | `$1.45` | Map wiring + `vite.plugin.config.ts` IIFE bundle |
| `#20` | `5m7iqsq6` | `#22` | 1 | `$0.58` | Apache-2.0 `LICENSE`, `CONTRIBUTING`, `SECURITY`, `README` |
| `#21` | `krzcedxy` | `#23` | 4 | `$1.21` | Headlamp v0.45 browser self-registration fix |
| `#24` | `mj4cdhrd` | `#26` | 6 | `$1.16` | `apiextensions.crossplane.io/v1` XRD discovery + `dist/package.json` |
| `#25` | `i4q4ycff` | `#27` | 2 | `$0.57` | `<tr>` table row markup fix |
| `#28` | `57opzbkp` | — | 2 | `$1.54` | Live Headlamp nav/status (split after 80-step watchdog) |
| `#30` | `cycwe5qx` | `#33` | 5 | `$1.70` | UI overhaul 1 — `src/ui/` design system + SVG topology diagram |
| `#31` | `sh624vx3` | `#34` | 6 | `$1.84` | Own-condition XR list loader |
| `#32` | `4clfivzz` | `#35` | 1 | `$0.74` | `/c/<cluster>/` navigation + `useParams()` route reading |
| `#36` | `j6youo5d` | `#37` | 3 | `$2.05` | UI overhaul 2 — redesigned XR list & Trace page |
| `#39` | `ae6xzbu3` | `#41` | 2 | `$0.14` | Crossplane sidebar icon (`mdi:sitemap-outline`) |
| `#40` | `work7zdp` | — | 2 | `$1.58` | `TraceView` diagram attempt 1 (hit token cap + 80-step watchdog) |
| `#42` | `q5eyzm7w` | `#43` | 2 | `$0.49` | Embed SVG resource topology diagram inside `TraceView` |
| `#44` | `6r7pfd3i` | `#45` | 2 | `$0.37` | Populate `apiVersion`/`kind` on Kubernetes List items + guard |
| `#47` | `qzw4xmi5` | `#50` | 3 | `$0.77` | Official CNCF Crossplane SVG sidebar icon via `Iconify.addIcon` |
| `#48` | `i5b3kq64` | `#49` | 1 | `$0.67` | Search bar + dynamic kind, namespace, and clickable status filters |
| **Total** | **26 tasks** | **21 PRs** | **65** | **`$28.68`** | **`$21.09` across merged PRs (`$1.00` avg); `$7.59` across 5 failed/split attempts** |

## From empty repository to production in hours

What stands out most from building `headlamp-crossplane-trace` end to end is how cleanly complex, multi-slice engineering work can be delegated once the guardrails are in place. Starting from an empty repository, Maku scaffolded the project, built a pure TypeScript trace engine, generated and applied its own Run Skill, iterated on the UI with loopback browser screenshots, shipped an embedded SVG resource topology diagram, added dynamic search and filtering, and resolved real Kubernetes v0.45 integration issues — all in a matter of hours, for **$1.00 average per merged PR**, with **zero hand-written application code**.

Every change stayed inspectable in a room, verified by sandbox checks and an independent reviewer, and gated by CI and the merge policy before landing on `main`. You can browse the finished open-source plugin and install `v0.2.1` directly from [**Smana/headlamp-crossplane-trace**](https://github.com/Smana/headlamp-crossplane-trace).
