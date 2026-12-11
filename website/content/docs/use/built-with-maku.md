---
title: "Built with Maku: headlamp-crossplane-trace"
linkTitle: "Built with Maku"
weight: 70
description: "End-to-end case study of building an open-source Crossplane v2 Headlamp plugin from an empty repository with Maku: 21 merged PRs, 276 tests, $28.68 total spend, live screenshots, and honest friction findings."
---

To test Maku on a greenfield repository rather than its own codebase, we built [**Smana/headlamp-crossplane-trace**](https://github.com/Smana/headlamp-crossplane-trace) (`v0.1.3`) — an open-source [Headlamp](https://headlamp.dev/) plugin for [Crossplane v2](https://docs.crossplane.io/) that answers one operational question: **why is this composite resource not Ready?**

The rule was strict: **words only**. Once the repository was onboarded, the maintainer wrote GitHub issues, answered in rooms, reviewed PRs, and approved merges — and wrote **zero application code by hand**.

## What Maku shipped

`headlamp-crossplane-trace` is 100% generic across any Crossplane v2 installation and composition. It discovers every namespaced `CompositeResourceDefinition` (XRD) dynamically at runtime, walks `spec.crossplane.resourceRefs` and `metadata.ownerReferences`, surfaces missing and RBAC-unreadable objects instead of hiding them, and feeds the same graph into Headlamp's built-in Map.

- **21 merged Maku PRs** (from empty repo to `v0.1.3` live on GKE Headlamp v0.45)
- **276 passing tests** (`tsc`, `eslint --max-warnings 0`, `vitest`, `storybook-build`, `vite` plugin bundle `dist/main.js` + `dist/package.json`)
- **`$21.09`** across the 21 merged PRs (**`$28.68`** total including 5 failed/split attempts — **`$1.00`** average per merged PR)

### Live inside Headlamp v0.45 on GKE

![Composite Resource List in Headlamp](/images/showcase/headlamp-xr-list.png)

Clicking any composite resource opens its live trace page, rendering an embedded SVG resource topology diagram above the collapsible tree and highlighting the deepest failing or missing resource at the top:

![Live Trace Page in Headlamp with embedded SVG topology diagram](/images/showcase/headlamp-trace-live.png)

When a managed resource fails, the topology diagram and root-cause callout pinpoint the exact failing leaf:

![Crossplane Resource Topology with failing leaf](/images/showcase/map-topology.png)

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

## Exact cost & run breakdown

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

## What broke — and what we filed

Dogfooding a real project from scratch is only useful if you publish the rough edges too. Every Maku-side friction item discovered during this build became a tracked issue (and one was fixed and shipped mid-experiment):

- **Fixed mid-experiment ([maku#937](https://github.com/Smana/maku/pull/937), shipped in `v0.61.1`):** Alpine `mise` defaulted `all_compile=true` for Node 24; setting `MISE_ALL_COMPILE=0` and allowing `unofficial-builds.nodejs.org` dropped Node install time in sandboxes to 7 seconds.
- **Onboarding & GitHub Free:** 3-App cluster wiring in `maku repo add` / `maku repo check` ([maku#939](https://github.com/Smana/maku/issues/939)) and private-repo ruleset 403 detection ([maku#940](https://github.com/Smana/maku/issues/940)).
- **Greenfield CI boundary:** Completion judge stalling when a new repo has no `.github/workflows/` yet ([maku#941](https://github.com/Smana/maku/issues/941)).
- **Escalation & provider error visibility:** Distinguishing manual post-escalation merges ([maku#942](https://github.com/Smana/maku/issues/942)), surfacing `model_unavailable_quota` instead of `no_verdict` ([maku#943](https://github.com/Smana/maku/issues/943)), surfacing `model_unavailable_billing` instead of budget-headroom errors ([maku#945](https://github.com/Smana/maku/issues/945)), and fixing Rooms UI status sorting ([maku#949](https://github.com/Smana/maku/issues/949)).
- **Budgets, watchdogs, and skills:** Accepting comma-separated `maku-roles` & trimming `skillref` false positives ([maku#944](https://github.com/Smana/maku/issues/944)), warning before the 80-step no-commit watchdog discards working-tree progress ([maku#946](https://github.com/Smana/maku/issues/946)), and giving screenshot-enabled `standard` runs enough token headroom to hand off cleanly to the reviewer ([maku#947](https://github.com/Smana/maku/issues/947)).
