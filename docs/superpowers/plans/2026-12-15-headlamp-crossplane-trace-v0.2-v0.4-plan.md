# headlamp-crossplane-trace v0.2 to v0.4 implementation plan

**Spec:** [`docs/superpowers/specs/2026-12-15-headlamp-crossplane-trace-v0.2-design.md`](../specs/2026-12-15-headlamp-crossplane-trace-v0.2-design.md)
**Product repo:** `Smana/headlamp-crossplane-trace` (from `main` at `0152ee7`, v0.1.3)
**Friction log:** [`docs/superpowers/reports/headlamp-crossplane-trace-friction.md`](../reports/headlamp-crossplane-trace-friction.md): add a "v0.2–v0.4" section and keep the same columns.

## Rules (from the spec)

- **Words only (Q4).** Every change reaches the product repo as a Maku task PR. The owner's only exceptions are listed in the spec under "Owner exceptions": committing the workflow files once, registering on Artifact Hub, and tagging.
- **Small slices.** A slice must fit about ten minutes of a `standard` run: one view or one pure function. In v0.1 the slices that ran over hit the 80-step watchdog (F4-5) or the per-run token cap (F5-1).
- **Parallel by wave.** Slices in the same wave touch separate files. File them together, with at most 3 open at a time. File a wave only when the wave before it has merged.
- **Any intake door.** A labelled issue is the default, because it holds the full text. `maku handoff`, `maku start`, the web UI or Slack all work for short slices.
- **Review limit.** At most 3 review rounds or 1 cancelled run per attempt. Two failed attempts on one slice stop the experiment for a post-mortem.

## Slice issue template

Every issue must be self-contained, because a run never reads this repo, and must stay under the 14 KiB intake cap (F1-1). Copy the slice's row below into this skeleton:

```markdown
## Context
<2–4 lines: what exists today, with file paths, and the defect or the need>

## Change
<numbered list from the slice's "Deliverables">

## Constraints
- Toolchain: @kinvolk/headlamp-plugin 0.14 scripts only; React 18; MUI from Headlamp's lib; no new runtime deps without saying why.
- Pure code (src/trace, src/diagnose) imports no React and no Headlamp.
- Fakes are typed against the SDK's types or src/headlamp-ext.d.ts with `satisfies`, never with hand-copied shapes.
- Commit and open the PR before taking screenshots (F4-5).

## Verification
<the slice's "Verify" cell, as commands and observations>

## Out of scope
<what the next slices do>
```

## v0.2 — Correct

| # | Wave | Slice | Deliverables | Verify |
|---|---|---|---|---|
| 2.0 | 0 | **Conventions refresh** (run skill + AGENTS.md) | Update `.agents/skills/crossplane-v2-plugin-conventions/SKILL.md` and `AGENTS.md` to the v0.2 rules: the official toolchain, React 18, typed fakes, the src layout of the spec's Architecture, the eight-state status model, never reading Secret data, the Crossplane v2.5 facts (`crossplane resource trace`, scopes, `observedGeneration`, `Responsive`, `READY_TRUE`), and "commit before screenshots". | `skillref` comment clean. `maku-roles` space-separated (F4-1). The owner merges with `--admin`, because the file is on a gate path. |
| 2.1 | 1 | **Toolchain migration** | Add `@kinvolk/headlamp-plugin` ^0.14.0. Scripts `build`, `start`, `package`, `tsc`, `lint`, `test` and `storybook` come from `headlamp-plugin`. React and React DOM 18 move to dev deps only. Delete `vite.plugin.config.ts`, the IIFE footer, the `WeakSet` guard in `src/index.tsx` and the three-way route-param fallback in `src/xr/headlamp.ts`; read params with `useParams` from Headlamp's router. Drop `.storybook/Placeholder.stories.tsx`. Node 24 in `mise.toml` and `engines`. | `npm run build` produces `dist/main.js`. `npm run package` produces `headlamp-crossplane-trace-<version>.tar.gz`. tsc, lint and test are green, and the existing tests still pass. |
| 2.4 | 1 | **Status model** (pure) | Replace the rollup statuses with the spec's eight-state model in `src/trace/status.ts`: `status(node, now, thresholdMs)`, with the rows evaluated in order and a stale marker. The fetch layer records `Forbidden` (403) and `Missing` (404) on each node, and every other error becomes Unknown with its own text. Roll up worst first; the root cause is the deepest node in the worst state. Fix the "Ready" callout for an Unknown root. | A table test per row of the status model, including the regressions: `Creating` < 10 min is Progressing, > 10 min is Stuck; no conditions is Unknown; a 500 is Unknown, not Forbidden. |
| 2.5 | 1 | **Scopes** (pure) | `src/trace/discover.ts` keeps `Namespaced` and `Cluster` XRDs, prefers the XRD `v2` API, and returns skipped `LegacyCluster` XRDs. `build.ts` reads the namespace from `resourceRefs` for Cluster XRs. Fix the wrong comment. Add a `cluster-xr.json` fixture (compact). | Tests: a Cluster XR with namespaced children builds the right tree; a LegacyCluster XRD is reported as skipped, not dropped silently. |
| 2.2 | 2 | **Headlamp shim + typed fakes** | `src/headlamp-ext.d.ts` declares `registerResourceRelationProvider` and any 0.30–0.45 API that SDK 0.14 lacks, matching Headlamp's `registry.tsx` at v0.45.0. `src/headlamp/capabilities.ts` detects each `register*` at runtime. `src/testing/headlamp-fakes.ts` provides fakes typed with `satisfies` against SDK and shim types. Rewrite `index.bundle.test.ts` on the fakes; it must fail on the old `{name, load}` map source. Add Testing Library and a `renderWithTheme(ui, 'light' or 'dark')` helper. | `tsc` fails if a fake drifts from the SDK types; show it with a `// @ts-expect-error` test. The bundle test fails when run against the v0.1 source shape. |
| 2.9 | 2 | **Packaging & docs** | Set `version` to 0.2.0. Add `artifacthub-repo.yml`, `artifacthub-pkg.yml` (`version-compat: ">=0.45"`, `distro-compat: app,in-cluster,web,docker-desktop`, archive URL and checksum filled in at release), `CHANGELOG.md`, `renovate.json` and `scripts/checksum.sh`. Fix the README install section: Artifact Hub first, then manual install to `<plugins>/headlamp-crossplane-trace/main.js`. **Put the proposed `release.yaml` and the `ci.yaml` hardening (`permissions: contents: read`, SHA-pinned actions, a `npm run build` step) in the PR body** for the owner. | `npm run package` plus `scripts/checksum.sh` print a sha256 that matches the tarball. The tarball's `package.json` says 0.2.0. Artifact Hub's lint (`ah lint`) is clean. |
| 2.3 | 3 | **Map source fix** | `src/integrations/map.ts` exports `{id: 'crossplane', label: 'Crossplane', icon, useData}` through `registerMapSource`, gated by `capabilities`. `useData` reads the shared hooks and returns nodes carrying `kubeObject`, so Headlamp's drawer opens on click. Delete `src/map/source.ts`. | A test against the typed fake checks the shape, and that the nodes and edges for each fixture have the expected statuses. The e2e (2.10b) later shows it in Headlamp. |
| 2.6 | 3 | **XR list data layer** | `src/data/useCompositeResources.ts`: a resource class per discovered XR kind, `useList` with watch, Headlamp's allowed namespaces respected. List rows come from the XR's own conditions only (Q8), so composed kinds and Events are no longer listed. Delete `loader.ts`'s bulk lists and the dead `compositeRows`. Add a shared cache keyed by uid and resourceVersion. | A Testing Library test with a fake `useList`: a watch update re-renders one row; a namespace-limited fake shows only its namespace; no request targets Secrets or Events. |
| 2.7 | 4 | **Trace data layer** | `src/data/useTrace.ts`: GET the root, then each `resourceRef` by name, at most 6 at a time, recursing into nested XRs. Owned children are listed by label `crossplane.io/composite` only for kinds already in the tree. Events come per node with `fieldSelector=involvedObject.uid=<uid>`, in namespace `default` for Cluster XRs. Secret refs are fetched as `PartialObjectMetadata` (Accept header), or else not fetched at all. Watch the root and refetch on a resourceVersion change. Add a Refresh action. | Tests with a fake fetcher: concurrency never exceeds 6; no response body of kind Secret contains `data`; 403 gives Forbidden and 404 gives Missing; the root's watch triggers one refetch. |
| 2.10a | 4 | **E2E environment** | `e2e/setup.sh` (no secrets on argv): a kind cluster, the Crossplane v2.5.0 Helm chart, `function-patch-and-transform` and `function-auto-ready`, one Namespaced and one Cluster XRD, and three XRs: healthy, a failing MR-like composed Deployment with a bad image, and a missing ref (a composed ConfigMap deleted after composition). `e2e/headlamp.sh <version>` runs Headlamp 0.45.0 or 0.46.0 in a container with the packaged plugin mounted at `<plugins>/headlamp-crossplane-trace/`. | The script runs to completion in the sandbox if Docker is available; otherwise `bash -n` and shellcheck pass, and the owner runs it once. Record which in the friction log. |
| 2.8a | 5 | **List UI** | Restyle the list on Headlamp's MUI theme (dark mode). Rows are real links through Headlamp's `Link`. Status chips for all eight states, with icon and text. Filters, search and sort are kept in the URL query. Loading skeleton; empty state that names the skipped LegacyCluster XRDs; error state with Retry. | Testing Library in light and dark: middle-click href present, filters survive a back navigation, the empty state names the skipped XRDs. Storybook screenshots light and dark, taken after the PR is opened. |
| 2.8b | 5 | **Trace UI** | Restyle the trace page and tree on the MUI theme. Each node links to Headlamp's own resource page. The callout follows the status model. **Copy `crossplane resource trace …`** button. All event types shown, newest first. `<title>` on cut-off SVG text. Loading, empty and error states with Retry. | Testing Library: Copy writes the exact command for a Namespaced and a Cluster XR; a node link points to Headlamp's detail route. Screenshots light and dark, after the PR is opened. |
| 2.10b | 5 | **Playwright e2e + workflow proposal** | `e2e/specs/*.spec.ts`: the list shows the 3 XRs worst first; the trace of the failing XR names the Deployment leaf; the missing ref shows as Missing; the Crossplane map source is listed and draws nodes. Run against both Headlamp versions. **Put the proposed `.github/workflows/e2e.yaml` in the PR body** for the owner. | The specs pass locally against the 2.10a environment (or the owner's run). The owner lands `e2e.yaml`, `release.yaml` and the `ci.yaml` hardening in one commit. |
| R2 | — | **Release v0.2.0** (owner) | The owner registers the repo on Artifact Hub and tags `v0.2.0`. `release.yaml` publishes the tarball; a follow-up Maku slice fills `artifacthub-pkg.yml`'s URL and checksum if the workflow does not. | The spec's v0.2 verdict, including the live check on `gcp-0`. |

## v0.3 — Deep root cause

Every rule slice ships its own compact fixture, under 3 KiB, plus table tests. It adds one case to the e2e environment only where marked.

| # | Wave | Slice | Deliverables | Verify |
|---|---|---|---|---|
| 3.1 | 1 | **Diagnosis engine** (pure) | `src/diagnose/index.ts`: the `Rule` type `(node, ctx) => Diagnosis[]`, with `Diagnosis = {code, severity: 'error' or 'warn' or 'info', title, detail, evidence[]}` and a fixed rule order. Port the v0.2 root-cause text onto it. `src/diagnose/normalise.ts` gives the normal form of a message. | Table tests for ordering and for `normaliseMessage`: quoted names, UUIDs, IPs, numbers and timestamps become placeholders, and the result stops at 120 characters. |
| 3.6 | 1 | **Top causes panel** | Group failing XRs by the normal form of their `Synced` or `Ready` message, with counts. Clicking a group sets a URL filter. Collapsed when nothing is failing. | Testing Library: 7 XRs with 2 distinct normalised messages give 2 groups; clicking a group filters the list; the URL holds the group. |
| 3.2 | 2 | **Pipeline & revision rules** | `PipelineFatal`, `InvalidRevision`, `PinnedOldRevision`, `RevisionGone` and `FunctionUnhealthy` (with `AwaitingActivation` neutral). `useTrace` fetches the selected CompositionRevision and the Functions its steps name, at most 6 at a time. **E2E:** add a fatal-pipeline XR, through a function-patch-and-transform step that fails to resolve a required field. | Fixture tests for each code; the e2e spec shows a fatal pipeline step named in the callout. |
| 3.3 | 2 | **Readiness & staleness rules** | `ReadinessNotReported` (the unready list names a child that is Ready), `StaleStatus` and `CircuitOpen`. All pure, with no extra fetch. | Fixture tests for each code, plus a negative case for each. |
| 3.4 | 3 | **Provider-side rules** | `ProviderConfigMissing`, `ProviderUnhealthy` (with `AwaitingActivation` neutral), `KindInactive` (the MRD and the MRAP that could activate it) and `ExternalApiError`, which reads the `Cannot*ExternalResource` events and Upjet's `LastAsyncOperation`. | Fixture tests for each code, plus a test that `AwaitingActivation` raises no error. |
| 3.5 | 3 | **Deletion rules + Deleting state** | Add the `Deleting` state to `status.ts`, with `BlockedByUsage` (the `crossplane.io/in-use` label and the `Usage`/`ClusterUsage` whose `of` matches), `FinalizerWait` and `DeletionPolicy`. **E2E:** a Usage-protected composed resource whose XR is deleted. | Fixture tests; the e2e spec shows the deletion blocked by the named Usage. |
| 3.7a | 4 | **Drawer: Status + Events** | A side drawer opened from a tree node. **Status** tab: conditions with reason, message, age and `observedGeneration`, with the stale marker. **Events** tab: every type, filterable by type, newest first. Diagnoses at the top. | Testing Library: keyboard open and close, focus trapped and restored; the filter hides Normal events. |
| 3.7b | 4 | **Drawer: YAML, Pipeline, Commands** | **YAML** tab: copy and download, with `managedFields` hidden and Secrets as metadata only. **Pipeline** tab (XR only): the composition, the revision, the update policy, and the steps with their function, version or digest, and health. **Commands** tab: `crossplane resource trace`, `kubectl describe`, `kubectl get -o yaml`. | Tests: a Secret node's YAML never contains `data`; each command is exact for Namespaced and Cluster XRs. |
| 3.8 | 4 | **Pipeline name column** | Show `crossplane.io/composition-resource-name` beside each composed node, and in the drawer header. | Test: a fixture node shows its pipeline name; a node without one shows nothing. |
| R3 | — | **Release v0.3.0** | A Maku slice bumps the version, CHANGELOG and `artifacthub-pkg.yml`; the owner tags. | The spec's v0.3 verdict. |

## v0.4 — Headlamp-native

| # | Wave | Slice | Deliverables | Verify |
|---|---|---|---|---|
| 4.1 | 1 | **Map: status edges, focus, icons, glance** | Edges take the worst status they carry (missing > failing > not synced > not ready). A "Failing paths only" focus toggle. `registerKindIcon` for XR and MR kinds. `registerKubeObjectGlance` for Ready, Synced and the root-cause line. Each register call is gated by `capabilities`. | Tests on the edge colours per fixture. The e2e shows a red edge on the failing path in Headlamp 0.45 and 0.46. |
| 4.5 | 1 | **Plugin settings** | `registerPluginSettings`: the Stuck threshold in minutes (default 10, at least 1) and "hide Ready XRs by default". `status.ts` and the list read them through one hook. | Testing Library: changing the threshold moves a fixture from Progressing to Stuck. |
| 4.2 | 2 | **Details section on XR/MR pages** | `registerDetailsViewSection`: for any object that is an XR, or that has `crossplane.io/composite` or a controller ownerRef chain to an XR, show its ancestors up to the root XR, its own status, the root-cause line and "Open full trace". It renders nothing for other kinds. | Tests with a typed fake for MR, XR and Deployment-not-composed. The e2e shows the section on a composed resource's Headlamp page. |
| 4.3 | 2 | **CRD list columns** | `registerResourceTableColumnsProcessor` adds Synced, Ready and Responsive (with the reason as a tooltip) to Headlamp's list for CRDs in the categories `composite` or `managed`, or that belong to a discovered XR kind. | A test with the typed fake: the columns are added for an XR kind and not for a Deployment. |
| 4.4 | 3 | **Relation provider** | `registerResourceRelationProvider` (shim type) adds XR → Composition and CompositionRevision, MR → ProviderConfig or ClusterProviderConfig, and MR `spec.forProvider.*Ref.name` → the referenced object, in the MR's namespace. Owner-reference edges are left to core. Gated by `capabilities`. | Tests per edge kind. The e2e on 0.45 and 0.46 shows an XR → Composition edge in the core map. On a Headlamp fake without the API, the plugin still loads. |
| R4 | — | **Release v0.4.0** | A Maku slice bumps the version, CHANGELOG and `artifacthub-pkg.yml`; the owner tags. | The spec's v0.4 verdict, then a friction-log summary of the iteration. |

## Showcase Maku capabilities along the way

- **Run skill:** keep the slice 2.0 skill current. Once 3.1 lands, a `skill: generate` request drafts a `crossplane-root-cause-rules` skill that explains how to add a rule with its fixture and test.
- **Lessons:** teach one lesson after 2.2 merges: "never type a fake by copying a shape; `satisfies` the SDK type". Check that later runs recall it.
- **Merge policy:** promote the `docs` shadow policy to `live` if it is eligible by v0.3.
- **Parallel rooms:** each wave above runs 2 or 3 rooms at once on the same repository.

## Friction to watch for (from v0.1)

| v0.1 finding | What this plan does |
|---|---|
| F1-1, 14 KiB intake cap | Fixtures under 3 KiB, made per slice; the issue template has no pasted dumps. |
| F1-3/F1-4, no `workflows: write` | Workflow text goes in PR bodies; the owner lands it once (an exception). |
| F4-5 80-step watchdog and F5-1 `budget-run` on screenshot slices | Slices sized for about ten minutes; "commit and open the PR before screenshots" is in the template and the skill. |
| F4-1 `maku-roles` commas | Space-separated in slice 2.0. |
| A run "verified" against fakes only (v0.1 defect 1) | Typed fakes (2.2) and a real-Headlamp e2e (2.10). Record whether the sandbox can run kind; if it cannot, file a Maku issue. |
