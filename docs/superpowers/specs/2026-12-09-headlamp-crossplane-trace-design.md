# headlamp-crossplane-trace: a greenfield project built by maku (design)

**Date:** 2026-12-09 · **Status:** design, decided by the owner in a grilling session (Q1 to Q11, 2026-12-09) · **Kind:** dogfooding experiment · **Product repo:** `Smana/headlamp-crossplane-trace` (to be created, private) · **This repo holds:** this spec, the v0.1 plan and the friction log.

## Conclusion

Maku has only been exercised on repositories that already existed, mostly its own. This experiment starts a project from an almost empty repository and lets maku build all of it, to learn what a developer meets on day one and in the iterations that follow.

The vehicle is a Headlamp plugin for Crossplane v2 that answers one question: **why is this composite resource not Ready?** It shows the tree from a composite resource down to its managed resources, rolls conditions and events up to the failing leaf, and lists every composite resource with the failing ones first.

The plugin is the vehicle; the friction log is the deliverable. Whether to publish the plugin is decided after v0.1 (D0).

## Assumption

| # | Assumption |
|---|---|
| A1 | A cluster with maku installed, browser verification on and the product repo onboarded is available. Bringing one up is out of scope. |

## Owner decisions (2026-12-09)

| # | Decision |
|---|---|
| D0 | Maku evidence first. Build a narrow v0.1 that traces composite resources; decide about publishing after the experiment ends. |
| D0a | Start from a near-empty repository: a one-paragraph README, then `maku repo add` and its steps. Maku's first slice scaffolds everything else. |
| D0b | The logic lives in pure functions (`buildTrace`, `rollup`) tested against fixtures. The UI renders standalone in Storybook so a run can verify it without a cluster. A map source comes last and reuses the same functions. |
| Q1 | **Words only.** Once the repo is onboarded, the owner writes issues, answers in rooms, reviews and approves, and never pushes a commit to the product repo. A commit the owner is forced to make fails that slice. |
| Q2 | Fixtures come from the owner's cluster: three composite-resource trees, exported and sanitised by the owner, pasted into the slice 1 issue. The run commits them. |
| Q3 | One intake door per slice, so v0.1 uses each door once (see Slices). |
| Q4 | Strictly one slice at a time: slice N+1 is filed only after slice N merges. |
| Q5 | The owner reviews and approves each PR. Maku's verdict and CI must be green first, but they only advise. Each change the owner requests is one review round, asked for in the room or on the PR. |
| Q6 | The project's spec-driven method: a grill-me session writes the spec, superpowers' `writing-plans` writes the plan. One cycle per iteration; the v0.1 plan's tasks are the five slices. |
| Q7 | The spec, plan and friction log live in this repository under `docs/superpowers/`. Each slice issue is self-contained: a run never needs to read this repository. |
| Q8 | A slice gets at most three review rounds or one cancelled run. Beyond that it is logged as a failed attempt, cancelled, and its issue rewritten and filed again. Two failed attempts on the same slice stop the experiment for a post-mortem. |
| Q9 | The product repo is private until v0.1 is judged. Fixtures are still sanitised. |
| Q10 | The pass bar is set now (see Verdict). |
| Q11 | Entry point: a "Crossplane" sidebar entry opens a table of every composite resource; a row opens its trace page. |

## Product

### What v0.1 does

1. **List.** A "Crossplane" sidebar entry opens one table of every composite resource, across every XRD: kind, namespace, name, Ready, Synced, age. Failing resources sort first. XR kinds are discovered at runtime from the cluster's `CompositeResourceDefinition`s.
2. **Trace.** A row opens a page for that composite resource. It shows the tree of composed resources down to the managed resources, each node with its status. The path to the failing leaf is expanded and the leaf's reason is shown at the top.
3. **Map.** The same tree, fed into Headlamp's built-in map through `registerMapSource`, with a status per node.

### Architecture

```mermaid
flowchart LR
  fx["fixtures/*.json<br/>recorded, sanitised"] --> bt
  hl["Headlamp list hooks"] --> bt["buildTrace(objects)<br/>pure, no React"]
  bt --> ru["rollup(tree)<br/>status + failing leaf"]
  ru --> list["XR list<br/>sidebar entry"]
  ru --> page["Trace page<br/>route per XR"]
  ru --> map["Map source"]
  fx --> sb["Storybook stories"] --> list
  sb --> page
```

| Unit | Does | Depends on |
|---|---|---|
| `src/trace/build.ts` | Turns a set of Kubernetes objects into a tree rooted at one composite resource, following `spec.crossplane.resourceRefs` and owner references. A reference to an object that is not in the set becomes a node marked missing. | nothing |
| `src/trace/rollup.ts` | Gives each node a status from its `Ready` and `Synced` conditions and its events, and returns the deepest failing leaf with its reason. | `build.ts`'s types |
| `src/xr/list.tsx` | The sidebar entry and the table of composite resources, failing first. | Headlamp's hooks, `rollup.ts` |
| `src/trace/page.tsx` | The trace page for one composite resource. | Headlamp's hooks, `build.ts`, `rollup.ts` |
| `src/map/source.ts` | The map source. | `build.ts`, `rollup.ts` |
| `fixtures/` | `healthy.json`, `failing-managed.json` (a managed resource not Ready), `missing-ref.json` (a reference to a deleted object). | none |

Crossplane v2 only: namespaced composite resources, no claims. The owner's cluster runs Crossplane 2.5.0 with `function-kcl` pipelines.

**Errors.** An object the user cannot list (RBAC) or that no longer exists becomes a node marked "not readable" or "missing". It never drops out of the tree: a hole in the tree is often the answer.

### Verification

The plugin template's scripts are the gate. CI runs, on every PR: `npm run tsc`, `npm run lint`, `npm run test` and `npm run storybook-build`.

`build.ts` and `rollup.ts` are tested against the three fixtures. From slice 4 on, the run serves the static Storybook on loopback, screenshots the list and the trace page for each fixture through the browser gate, and the screenshots reach the room.

## Slices

One plan task per slice (Q6). Each slice is one PR, filed only after the previous one merges (Q4).

| # | Slice | Done when | Intake door (Q3) |
|---|---|---|---|
| 1 | Scaffold from the Headlamp plugin template; CI with the four scripts; the three fixtures from the issue committed under `fixtures/`; a README | CI green on the PR; fixtures parse | A labelled GitHub issue |
| 2 | `buildTrace` and its tests | The three fixtures produce the expected trees, including the missing node | `maku handoff` from Claude Code |
| 3 | `rollup` and its tests | `failing-managed.json` names the right leaf and reason; `healthy.json` has none | The `maku run` CLI |
| 4 | The sidebar list and the trace page, with stories | Screenshots of both views for all three fixtures in the room | The web UI's new task form |
| 5 | The map source | A story or test shows the nodes, edges and statuses for each fixture | Slack |

Fixtures for slice 1 are prepared by the owner: export the composite resource and everything it composes with `kubectl get -o json`, strip `managedFields`, and replace account ids, domains, ARNs and names that identify the platform.

## Friction log

`docs/superpowers/reports/headlamp-crossplane-trace-friction.md` in this repository, one entry per slice attempt:

| Field | Source |
|---|---|
| Slice, attempt, door | the issue |
| Wall time per stage | the factory status comment's edit history |
| Review rounds | the PR and the room |
| Tier and spend | the task's status |
| What the owner had to do by hand | the owner |
| Merged as written, or failed and why | the PR |

Each friction entry that points at maku becomes a maku issue, linked from the log.

## Verdict (Q10)

**Pass** when all three hold:

1. All five slices merged under words only (Q1).
2. No more than one failed attempt across the five slices (Q8).
3. The plugin, packaged and loaded into the owner's Headlamp, traces a real failing composite resource on gcp-0.

Anything else is a fail, with its causes named in the log. Packaging and loading the plugin for step 3 is a human step outside the product repo and does not break words only.

## Out of scope for v0.1

- Package health (provider and function revisions, dependencies, stuck upgrades).
- A view of the composition pipeline's function steps.
- Crossplane v1 claims and cluster-scoped composite resources.
- Publishing, and comparing against the existing Crossplane plugins: both are part of the publish decision after v0.1.
- Bringing up the cluster (A1).
