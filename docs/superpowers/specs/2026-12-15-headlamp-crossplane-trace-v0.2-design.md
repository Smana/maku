# headlamp-crossplane-trace v0.2 to v0.4: from a working demo to the Crossplane troubleshooter (design)

**Date:** 2026-12-15 · **Status:** design, decided by the owner in a grilling session (Q1 to Q16, 2026-12-15) · **Kind:** dogfooding experiment, second iteration · **Product repo:** [`Smana/headlamp-crossplane-trace`](https://github.com/Smana/headlamp-crossplane-trace) (public, v0.1.3) · **Previous iteration:** [v0.1 design](2026-12-09-headlamp-crossplane-trace-design.md), [v0.1 plan](../plans/2026-12-10-headlamp-crossplane-trace-plan.md), [friction log](../reports/headlamp-crossplane-trace-friction.md) · **Plan:** [v0.2 to v0.4 plan](../plans/2026-12-15-headlamp-crossplane-trace-v0.2-v0.4-plan.md)

## Conclusion

Maku built v0.1 of the plugin in one day: 16 merged PRs, $24.66, no application code written by the owner. A read-only audit of `main` (`0152ee7`, v0.1.3) shows that v0.1 demos well but is not correct:

- **Headlamp never draws the map source.**
- **Following the README's install steps gets the plugin skipped.**
- **Every release ships version `0.1.0`.**
- **The plugin lists every composed kind cluster-wide, Secrets included.**
- **The tests run React 19 against fakes of an API the plugin invented, while Headlamp runs React 18.**

Seven other Crossplane plugins for Headlamp exist. None is official, and none has real adoption. Ours is the only one that names a root cause and keeps unreadable or missing references in the tree instead of dropping them. That is the plugin's edge, and this iteration deepens it.

The next three releases turn the demo into the Crossplane v2 troubleshooter that Headlamp lacks. Every release is built by Maku from words alone:

| Release | Theme | One-line outcome |
|---|---|---|
| **v0.2** | Correct | It works in a real Headlamp 0.45/0.46, installs from Artifact Hub, stays live, scales, and tells the truth about status. |
| **v0.3** | Deep root cause | It explains the failures that hide outside conditions: pipeline, revision, readiness, provider, deletion. |
| **v0.4** | Headlamp-native | The trace appears where users already are: the map, CRD pages, CRD lists, the core relation graph. |

As in v0.1, the plugin is the vehicle and the friction log is the deliverable. This time the plugin must also be good enough to publish.

## What v0.1 got wrong (audit, ranked)

File references are to `Smana/headlamp-crossplane-trace@0152ee7`.

| # | Defect | Evidence |
|---|---|---|
| 1 | **The map source never renders.** The plugin passes `{name, load}`, but Headlamp needs `{id, label, useData}`. `GraphSources.tsx:290` skips any source without `useData`. The bundle test's fake accepts the wrong shape, and the README's "map" screenshot is a Storybook render. | `src/map/source.ts:140-169`, `src/index.bundle.test.ts:60-66` |
| 2 | **The install path is wrong.** The README says `<plugins>/headlamp-crossplane-trace/dist/main.js`, but Headlamp's backend loads only `<plugins>/<name>/main.js`. There is no Artifact Hub metadata, no tarball and no checksum, releases are uploaded by hand, and the v0.1.3 release asset says `"version": "0.1.0"`. | README:110-119, `package.json:3` |
| 3 | **The plugin lists everything cluster-wide:** XRs, every composed kind (Secrets included, so Secret data reaches the browser) and all Events. Users limited to their own namespaces see a wall of "not readable". | `src/xr/loader.ts:76-117` |
| 4 | **Data loads once and is never shared.** There is no watch and no refresh. Requests run one after another, the work grows as XRs × objects, and each view builds its own reader. | `loader.ts`, `build.ts:41-56,150-162`, `list.tsx:363` |
| 5 | **Cluster-scoped v2 XRs are dropped**, on a wrong rationale: in v2, `Cluster` scope is a modern XR, and `LegacyCluster` is the claims flow. | `src/trace/discover.ts:38-47,71` |
| 6 | **Statuses mislead.** `Creating` counts as failing, an object with no conditions counts as Ready, every error is labelled RBAC, and the "Ready" callout shows for roots whose status is unknown. | `src/trace/rollup.ts:20-27,208-215,240-242`, `src/xr/trace.tsx:108-116` |
| 7 | **The fix from PR #34 is never called** (`compositeRows` is dead code), so healthy XRs can still show `missing`. | `loader.ts:145-157`, `rows.ts:42-44` |
| 8 | **The plugin is not part of Headlamp.** Nothing links to Headlamp's resource, YAML or event pages, there is no details-view section, and only Warning events show. | `src/xr/trace.tsx:167` |
| 9 | **There is no dark mode**, because colours are hard-coded white and slate. Rows are `tr role="link"`, so links cannot be middle-clicked or opened in a new tab. Filters are lost on Back. | `src/xr/theme.ts:29-64`, `list.tsx:255-268` |
| 10 | **The toolchain is hand-rolled.** Vite builds an IIFE instead of `@kinvolk/headlamp-plugin`. React 19 in tests and Storybook, React 18 at runtime. Three loader and route-param workarounds. Component tests run `renderToStaticMarkup` and match the HTML with regexes. | `vite.plugin.config.ts`, `src/index.tsx:20-40`, `src/xr/headlamp.ts:238-277` |

Defect 1 matters beyond its own fix. Maku's runs verified against fakes and Storybook only, so a slice "passed" without ever touching Headlamp. Q15 closes that gap. The plan also logs it as a finding about Maku itself: a run that verifies a plugin should load it into the host, not only into Storybook.

## Landscape (December 2026)

| Plugin | Status | Note |
|---|---|---|
| [openmcp-project/crossplane-headlamp-plugin](https://github.com/openmcp-project/crossplane-headlamp-plugin) | active, backed by an organisation | MR- and provider-centred, with no XR trace. Custom xyflow graph that groups nodes of the same kind. |
| [builver/headlamp-plugin-crossplane](https://github.com/builver/headlamp-plugin-crossplane) | stale since 2026-06 | Broadest feature set (MRD/MRAP, Operations, editors), only release candidates |
| [rrraikman/crossplane-headlamp-plugin](https://github.com/rrraikman/crossplane-headlamp-plugin) | lightly maintained | Pipeline flow diagram; "Reconcile" through a home-made annotation |
| vinish86, joaquimrocha, MoeidHeidari/crossview-headlamp | abandoned, prototype, iframe | — |
| **ours** | v0.1.3 | **Only one that names the failing leaf and keeps missing or unreadable refs in the tree** |

Ideas adopted from outside Headlamp:
- From Upbound Hub: group errors by message (Q14).
- From Crossview: a focus or path mode on the graph (Q12).
- From komoplane: colour edges by the worst status they carry (Q12).
- From the Crossplane CLI's `--show-ancestors`: show the ancestors on any resource page (Q12).
- From the Upbound Console and komoplane: a drawer with tabs (Q14).

## Platform facts this design relies on

| Fact | Source |
|---|---|
| Crossplane **v2.5.0** (2026-11-24) is the latest stable. v1.20 is end of life. | crossplane/crossplane releases |
| The CLI is now `crossplane resource trace`; `crossplane beta trace` is gone since CLI v2.3. CLI v2.5.1 is stable, and v2.6.0-rc adds `--show-ancestors` and `--show-operations`. | crossplane/cli |
| XRD `scope` is `Namespaced` (default), `Cluster` or `LegacyCluster`. A modern XR keeps Crossplane's fields under `spec.crossplane.*`. Namespaced XRs' `resourceRefs` carry no `namespace`; Cluster XRs' refs do. Since v2.5 a namespaced XR cannot compose cluster-scoped resources. | crossplane-runtime `pkg/xcrd/schemas.go`, v2.5 notes |
| Conditions carry `observedGeneration` (v2.0). XR `Responsive` is `False/WatchCircuitOpen` while the circuit breaker is open (v2.1). An XR's `Ready=False/Creating` message reads `Unready resources: a, b, c, and N more`. A pipeline's fatal result sets `Synced=False` with `pipeline step "X" returned a fatal result: …` and emits a `ComposeResources` Warning event. | `apis/apiextensions/v1/conditions.go`, composite reconciler |
| A composed resource is ready only when the function sets `READY_TRUE`; unspecified means unready. `Healthy` and `UpToDate` are defined but never set. | function SDK, crossplane-runtime#945 |
| A CompositionRevision's `ValidPipeline` must be True before an XR composes. From v2.5, unused revisions can be garbage-collected (alpha). | v2.0/v2.5 notes |
| Providers with the safe-start capability scale to zero until an MRD is activated: `RuntimeActive=False/AwaitingActivation`, which is not a failure (v2.4). MRD and MRAP are `apiextensions.crossplane.io/v1alpha1` and on by default. | v2.4 notes, MRD docs |
| Usages are `protection.crossplane.io/v1beta1` `Usage`/`ClusterUsage`; a used resource carries label `crossplane.io/in-use`. v2.5 records the XR's deletion policy in `status.crossplane.deletionPolicy`. | v2.3/v2.5 notes |
| Cluster-scoped XRs emit their events to namespace `default`. | troubleshooting guide |
| **Headlamp v0.46.0** is the latest (2026-10-15). **`@kinvolk/headlamp-plugin` 0.14.0** is the stable SDK; 0.15.0-alpha.1 needs Node ≥22.12. **Node 26** is the Active LTS and Node 24 is in maintenance. | releases, npm, nodejs schedule |
| Headlamp plugin APIs by version: `registerMapSource` and `registerKindIcon` 0.30; `registerKubeObjectGlance` 0.33; **`registerResourceRelationProvider` 0.45, with no types in SDK 0.14**; `registerDetailsViewSection`, `registerResourceTableColumnsProcessor` and `registerPluginSettings` earlier. Core already draws owner-reference edges for every CRD. | `frontend/src/plugin/registry.tsx` per tag |
| An Artifact Hub Headlamp package needs `artifacthub-repo.yml`, an `artifacthub-pkg.yml` per version, and the annotations `headlamp/plugin/archive-url` and `archive-checksum` (`sha256:…`). Valid `distro-compat` values: `app, in-cluster, web, docker-desktop, linux, windows, mac`. | artifacthub.io docs |

## Owner decisions (2026-12-15)

| # | Decision |
|---|---|
| Q1 | **Focused tracer+.** The core stays "why is this XR broken?". Add only what serves that answer: composition and pipeline context, provider health when it causes the failure, events and YAML. The plugin is not a general Crossplane console, so it has no Provider, Function or XRD list pages of its own. |
| Q2 | **Crossplane v2 native only.** No claims and no Crossplane v1.x support. |
| Q3 | **Read-only, with copy helpers.** No writes. Buttons copy `crossplane resource trace <kind>/<name> -n <ns>` and `kubectl describe …`, and links lead to Headlamp's own YAML and edit views. Pause and reconcile stay out, even though `crossplane.io/reconcile-requested-at` is official since v2.3. |
| Q4 | **Words only, small parallel slices.** The owner never pushes to the product repo, except as Q10 and Q15 allow. A slice fits about ten minutes of a `standard` run: one view or one pure function. Slices that touch separate files run in parallel, two or three at a time. Any intake door is allowed. The rules carried over from v0.1: at most three review rounds or one cancelled run per attempt, and two failed attempts stop the experiment for a post-mortem. |
| Q5 | **Use the official toolchain.** `@kinvolk/headlamp-plugin` 0.14.x and its `build`, `package`, `tsc`, `lint`, `test` and `storybook` scripts, with React 18, MUI 5 and React Router 5 as Headlamp ships them. Delete `vite.plugin.config.ts`, the IIFE footer, the `WeakSet` guard and the three-way route-param fallback. |
| Q6 | **Namespaced and Cluster XRs.** Trace both scopes. `LegacyCluster` XRDs are skipped, and one notice names the skipped XRDs. |
| Q7 | **Headlamp hooks and watch; fetch the trace by reference.** XRs come from Headlamp's resource classes and `useList`, which watch for changes and respect Headlamp's allowed namespaces. The trace page fetches each `resourceRef` by name, at most 6 at a time, and each object's events with `fieldSelector=involvedObject.uid=<uid>`. **The plugin never reads Secret data:** a Secret ref is fetched as `PartialObjectMetadata`, or not fetched at all. |
| Q8 | **The list reads only the XR's own conditions; the tree loads on demand.** List columns come from each XR's `Ready`, `Synced` and `Responsive` reasons and messages. The exact failing leaf is computed on the trace page, or when a row is expanded. |
| Q9 | **A status model of eight states:** Ready, Progressing, Stuck, Failing, Paused, Missing, Forbidden, Unknown. Rules in [Status model](#status-model). |
| Q10 | **Maku drafts the release; the owner lands one workflow.** Maku writes `artifacthub-repo.yml`, `artifacthub-pkg.yml`, `CHANGELOG.md`, the version bump and the packaging script, and proposes `.github/workflows/release.yaml` in its PR body. The owner commits that file once, as with `ci.yaml` on day 0, and the friction log records it as an exception. |
| Q11 | **The root-cause engine reads every signal family:** pipeline and revision, the readiness trap and stale status, provider-side causes, and deletion. |
| Q12 | **Every Headlamp integration point.** A fixed map source with status-coloured edges, a focus mode, kind icons and a glance. A trace section on the details page of any XR or MR. Synced, Ready and Responsive columns in Headlamp's CRD lists. A relation provider for Headlamp's core map. |
| Q13 | **Headlamp ≥ 0.45, SDK 0.14 plus a local `.d.ts`.** APIs newer than SDK 0.14 are declared in `src/headlamp-ext.d.ts`. Every `register*` call is feature-detected, so an older Headlamp loses that one feature rather than the plugin. Node 24 LTS. Renovate moves the SDK to 0.15 when it is stable. |
| Q14 | **Page features:** a "Top causes" panel, drawer tabs on the trace, a pipeline-name column and plugin settings, on top of the fixes for dark mode, links, filters in the URL and loading, empty and error states. |
| Q15 | **Typed fakes plus a kind e2e in CI.** Fakes are typed against the SDK's own types and the local `.d.ts`, so a wrong shape fails `tsc`. DOM tests use Testing Library on React 18. An e2e job runs a kind cluster with Crossplane v2.5 and fixture XRs, loads the plugin into Headlamp 0.45 and 0.46, and drives the pages with Playwright. Maku writes the job; the owner commits the workflow file once, together with `release.yaml`. |
| Q16 | **Three releases:** v0.2 Correct, v0.3 Deep root cause, v0.4 Headlamp-native. Each release ships on Artifact Hub. |

## Product

### Surfaces after v0.4

| Surface | Release | What the user sees |
|---|---|---|
| **Crossplane → list** | v0.2, v0.3 | Every Namespaced and Cluster XR the user may read, live, worst first. Columns: Kind, Namespace, Name, Status (Q9), Synced and Ready reason, message, age. Chips filter by status, a text search and kind and namespace filters sit above, and all of them are kept in the URL. From v0.3, a **Top causes** panel groups failing XRs by normalised message (for example "7 XRs ← secret `db-creds` not found"); clicking a group filters the list. Rows are real links. |
| **Trace page** | v0.2, v0.3 | Header: kind/name, status, the root-cause callout, **Copy `crossplane resource trace`**, Refresh. The tree opens along the failing path, and each node shows its kind, name, pipeline name (v0.3), status, Synced and Ready chips and the latest event. Clicking a node opens the **drawer** (v0.3) with tabs Status (conditions with `observedGeneration`, a stale marker), Events (every type, filterable), YAML (copy or download; Secrets show metadata only), Pipeline (XR only: the composition, the revision, the update policy and the steps with their function and health) and Commands (`crossplane resource trace`, `kubectl describe`, `kubectl get -o yaml`). Each node links to Headlamp's own page for that resource. |
| **Headlamp map** | v0.2, v0.4 | A "Crossplane" source draws XRs and their composed resources. Nodes carry `kubeObject`, so clicking one opens Headlamp's drawer. In v0.4 the edges take their colour from the worst status they carry (missing > failing > not synced > not ready), a focus mode shows only failing paths, Crossplane kinds get icons, and hovering shows a Ready/Synced glance. |
| **Details section** | v0.4 | On Headlamp's own page for any XR or MR: the ancestors up to the root XR, this node's status, the root-cause line and "Open full trace". |
| **CRD list columns** | v0.4 | Synced, Ready and Responsive columns in Headlamp's generic list for Crossplane XR and MR kinds. |
| **Relation provider** | v0.4 | Edges in Headlamp's core map: XR → Composition and CompositionRevision, MR → ProviderConfig or ClusterProviderConfig, and MR `*Ref` → the referenced object. Owner-reference edges are left to core. |
| **Settings** | v0.4 | The Stuck threshold (default 10 min) and "hide Ready XRs by default". |

### Status model

The model is decided for each node, from its own object only. The tree then rolls statuses up worst first. Rows are evaluated in order; the first that matches wins.

| # | Status | Colour | Rule |
|---|---|---|---|
| 1 | **Missing** | red | A ref whose GET returns 404 |
| 2 | **Forbidden** | grey | A GET or list that returns 403. The tooltip says it is RBAC. Other errors (5xx, kind not served) are **Unknown**, with the error's own text. |
| 3 | **Paused** | purple | Annotation `crossplane.io/paused: "true"`, `Synced` reason `ReconcilePaused`, or an MR with empty `managementPolicies` |
| 4 | **Deleting** (v0.3) | amber | `deletionTimestamp` is set. The detail comes from the deletion rules. |
| 5 | **Failing** | red | `Synced=False`, or `Ready=False` with a reason other than `Creating`, or `Responsive=False`, or a Warning event newer than the last `Ready` transition |
| 6 | **Stuck** | amber | `Ready=False/Creating`, or `Ready` absent while `Synced=True`, unchanged for longer than the threshold (default 10 min, `lastTransitionTime`, injected clock) |
| 7 | **Progressing** | blue | The same as Stuck, but within the threshold |
| 8 | **Ready** | green | `Ready=True` and (`Synced=True` or `Synced` absent on a non-Crossplane kind) |
| 9 | **Unknown** | grey | No conditions at all, or none that the rules above read |

Non-Crossplane composed kinds, such as a Deployment, are judged from their own conditions (`Available`, `Progressing`), mapped onto the same states. A node whose `observedGeneration` on `Synced` or `Ready` is behind `metadata.generation` keeps its status and gains a **stale** marker.

The **root cause** is the deepest node in the worst state, together with every diagnosis attached to it. Only Failing, Stuck, Missing, Forbidden and Deleting produce a root-cause callout. The callout reads "Ready" only when the root is Ready.

### Root-cause rules (v0.3)

Each rule is a pure function: it takes a node and the objects fetched around it, and returns zero or more diagnoses of the form `{code, severity, title, detail, evidence[]}`. Rules run in a fixed order, and the UI shows the diagnoses on the node, in the callout and in the drawer.

| Family | Code | Fires when | Extra fetch |
|---|---|---|---|
| Pipeline & revision | `PipelineFatal` | The XR's `Synced` message or a `ComposeResources` Warning event says `pipeline step "X" returned a fatal result`. The diagnosis names the step and the message. | none |
| | `InvalidRevision` | The selected CompositionRevision has `ValidPipeline=False`. The reason (`MissingCapabilities`, `InvalidPipeline`) and the message are shown. | CompositionRevision by `spec.crossplane.compositionRevisionRef` |
| | `PinnedOldRevision` (info) | `compositionUpdatePolicy: Manual`, and the pinned revision is not the newest for its composition | revisions by label `crossplane.io/composition-name` |
| | `RevisionGone` | The referenced revision returns 404, which v2.5's garbage collection can cause | — |
| | `FunctionUnhealthy` | A pipeline step's Function, or its FunctionRevision for a digest-pinned step, is not `Healthy`/`RuntimeHealthy`. `RuntimeActive=False/AwaitingActivation` is neutral. | Function or FunctionRevision named by the steps |
| Readiness & staleness | `ReadinessNotReported` | A child named in the XR's `Unready resources: …` message is itself Ready, which means the function never set `READY_TRUE`. Hint: `function-auto-ready`. | none |
| | `StaleStatus` | A condition's `observedGeneration` is lower than `metadata.generation` | none |
| | `CircuitOpen` | `Responsive=False/WatchCircuitOpen`. The diagnosis names the noisy watched resource from the message. | none |
| Provider side | `ProviderConfigMissing` | The MR's `spec.providerConfigRef` (kind `ProviderConfig` or `ClusterProviderConfig`) returns 404, or the MR has `CannotConnectToProvider` events | the ProviderConfig |
| | `ProviderUnhealthy` | The Provider that owns the MR's group is not `Installed` or `Healthy`. `AwaitingActivation` is neutral. | Provider and ProviderRevision, matched through the revision's `objectRefs` or the MRD's owner |
| | `KindInactive` | A ref's kind is not served, and its MRD has `state: Inactive` or `Established=False`. The diagnosis names the MRAP that could activate it. | MRD by name `<plural>.<group>`; MRAPs |
| | `ExternalApiError` | An MR has a `Cannot{Create,Observe,Update,Delete}ExternalResource` event, or Upjet's `LastAsyncOperation=False` (`ApplyFailure`, `DestroyFailure`). The full provider message is shown. | none |
| Deletion | `BlockedByUsage` | A resource that is being deleted carries `crossplane.io/in-use`. The diagnosis names the `Usage` or `ClusterUsage` holding it and its `by`. | Usages whose `of` matches |
| | `FinalizerWait` | `deletionTimestamp` older than the threshold with finalizers left. The finalizers are listed. | none |
| | `DeletionPolicy` (info) | `status.crossplane.deletionPolicy` (v2.5), together with the XR's `Ready=False/Deleting` message | none |

Messages are normalised for **Top causes** with a pure function. It replaces quoted names, UUIDs, IPs, numbers and timestamps with placeholders and keeps the first 120 characters, and its table tests pin the normal form.

### Architecture

```mermaid
flowchart LR
  subgraph data["src/data (Headlamp only)"]
    xrs["useCompositeResources<br/>useList + watch"]
    tr["useTrace(root)<br/>GET by ref ≤6, events by uid,<br/>Secret as metadata"]
    cache[("shared cache<br/>by uid+resourceVersion")]
  end
  subgraph pure["src/trace, src/diagnose (pure, no React)"]
    disc["discover(XRDs)"]
    build["buildTrace"]
    status["status(node, now, threshold)"]
    diag["diagnose(rules)"]
    norm["normaliseMessage"]
  end
  subgraph ui["src/ui"]
    list["XR list + Top causes"]
    page["Trace page + drawer"]
    sect["Details section"]
  end
  subgraph hl["Headlamp integrations"]
    map["map source"]
    rel["relation provider"]
    cols["CRD columns"]
    set["settings"]
  end
  disc --> xrs --> list
  xrs --> norm --> list
  tr --> cache
  tr --> build --> status --> diag --> page
  diag --> sect
  diag --> map
  build --> rel
  status --> cols
```

| Unit | Contract |
|---|---|
| `src/trace/discover.ts` | XRDs to XR kinds, for Namespaced and Cluster scopes. Skipped `LegacyCluster` XRDs are returned for the notice. |
| `src/trace/build.ts` | Objects to a tree. Follows `spec.crossplane.resourceRefs`, which carry a namespace for Cluster XRs, then controller owner references. Placeholders for Missing and Forbidden refs. |
| `src/trace/status.ts` | One node to one of the states in the status model. Pure, and takes `now` and the threshold. |
| `src/diagnose/*.ts` | One file per rule family, plus `index.ts`, which runs the rules in order. Pure. |
| `src/diagnose/normalise.ts` | The normal form of a message, for Top causes. |
| `src/data/*.ts` | The only code that speaks to Headlamp's API: `useCompositeResources`, `useTrace`, the bounded fetcher and the shared cache. |
| `src/headlamp-ext.d.ts`, `src/headlamp/capabilities.ts` | Types for APIs newer than SDK 0.14, and runtime detection of each `register*` call |
| `src/ui/**` | React views, which read Headlamp's MUI theme only |
| `src/integrations/*.ts` | Map source, relation provider, CRD columns, details section, settings. Each registers only if `capabilities` reports its API. |

## Verification

| Layer | Gate | Catches |
|---|---|---|
| Pure units | Vitest table tests against fixtures, a fake clock | status and rule logic |
| Types | `tsc` against the SDK types and `headlamp-ext.d.ts`. Fakes are typed with `satisfies` against them, never against copies the plugin wrote. | a wrong API shape, as in defect 1 |
| Components | Testing Library on React 18 with the MUI theme provider, in light and dark | interactions, effects, the URL state of filters |
| Bundle | `headlamp-plugin build` + `headlamp-plugin package` → tarball + sha256 | packaging, version stamping |
| E2E | A kind cluster with Crossplane v2.5 and fixture XRs: healthy, failing MR, missing ref, fatal pipeline (v0.3), stuck deletion (v0.3). The packaged plugin runs in Headlamp **0.45 and 0.46** containers, and Playwright drives the list, the trace, the map source and, from v0.4, the details section. | that the plugin works in the real host |
| Live | The owner loads the release on `gcp-0`'s Headlamp and checks one failing XR | real-world fit |

The e2e job must be green on both Headlamp versions before a release is tagged.

## Release and distribution

- `package.json` `version` is the single source. `headlamp-plugin package` stamps it into the tarball.
- `artifacthub-repo.yml` sits at the repo root. Each release adds `artifacthub-pkg.yml`, with `headlamp/plugin/archive-url` (the release asset), `archive-checksum: sha256:…`, `version-compat: ">=0.45"` and `distro-compat: app,in-cluster,web,docker-desktop`.
- `release.yaml`, which the owner lands once (Q10), runs on a `v*` tag: `npm ci`, `npm run package`, a sha256, a GitHub release with the tarball, and a check that `artifacthub-pkg.yml` names the same version and checksum.
- The README's install section is fixed: Artifact Hub first, then manual install into `<plugins>/headlamp-crossplane-trace/main.js`.
- `CHANGELOG.md` in Keep a Changelog form, and `renovate.json` for the SDK, Storybook and test dependencies (Q13).
- The owner registers the repository on Artifact Hub once. This is a UI action, not a commit, so it does not break Q4.

## Owner exceptions to "words only"

These are the only commits or actions the owner makes. Each one is logged in the friction log with the Maku limitation that forced it.

| Exception | Why |
|---|---|
| Committing `.github/workflows/release.yaml`, `.github/workflows/e2e.yaml` and the `ci.yaml` hardening (`permissions:` block, actions pinned to a SHA, a `npm run build` step) once, from the text Maku proposed | Agents lack `workflows: write` by design (F1-3) |
| Registering the repository on Artifact Hub | UI action outside GitHub |
| Tagging each release | Releases are an owner decision |

## Out of scope

- Write actions of any kind: pause, reconcile, delete or edit (Q3).
- Claims, `LegacyCluster` XRs and Crossplane v1.x (Q2).
- List pages for Providers, Functions, XRDs, Compositions or Operations (Q1). They appear only as context for a trace.
- Operations overlays (`--show-operations`), deferred until Operations leave alpha.
- Composition editors, `crossplane render` and diffs.
- Headlamp projects integration (`registerProjectApiResource`).

## Verdict (pass bar)

| Release | Passes when |
|---|---|
| v0.2 | The e2e job is green on Headlamp 0.45 and 0.46. The map source renders in real Headlamp. The plugin installs from Artifact Hub. The release tarball's version matches the tag. A namespace-scoped user sees their own XRs without a "not readable" wall. The live check on `gcp-0` passes with 22 or more XRs. |
| v0.3 | Each rule family has an e2e or fixture case that names the right root cause. Top causes groups the live `gcp-0` failures correctly. |
| v0.4 | The details section, the CRD columns and the relation edges show on Headlamp 0.45 and 0.46. On an older Headlamp, the plugin still loads without those features. |
| Experiment | No owner commits beyond the exceptions above. No slice fails twice. The friction log gains a v0.2–v0.4 section with cost per PR and every Maku issue filed. |
