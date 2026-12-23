# A rendered proof for dependency updates

Status: approved by the owner, 2026-12-23 (grilling, 14 questions). Not built. Corrected the same day with what the plan's prototype found; the plan lists each difference.
Scope: one new merge policy field, the merge gate, a workflow a repository copies.
Facts are as of `9fe288c3` and GitHub data read on 2026-12-23.
Plan: [2026-12-23-rendered-update-proof-plan.md](../plans/2026-12-23-rendered-update-proof-plan.md).
Builds: the `rendered` part of MT2 in [2026-11-24](2026-11-24-merge-policies-trust-and-usability-design.md).
Amends: decision 6 of [2026-11-26](2026-11-26-merge-policy-correctness-signals-design.md).

## Conclusion first

A version bump is one line. What it deploys can be anything. On 18 November, CloudNativePG 1.30.1 → 1.30.2, a **patch** release, added a `delete` permission to a `ClusterRole` (cloud-native-ref#2876). Maku's version check passed it, because the diff was a perfect patch bump, and Renovate merged it alone.

After this design, a policy can require a check that **renders the manifests before and after** and reports what changed. The gate merges alone only if nothing but versions moved.

| On cloud-native-ref's last 21 updates | Patch (13) | Minor (8) | Would merge alone |
|---|---|---|---|
| Only images and version labels changed | 6 | 1 | Yes |
| Only a Git source's tag moved: the render cannot see behind it | 5 | 2 | No |
| Something else changed: permissions, arguments, CRDs | 2 | 5 | No |

## D1: the policy field

```yaml
kind: MergePolicy
metadata: {name: deps-minor}
spec:
  diffShape: semver-minor
  proof:
    kind: rendered
    check: Rendered manifest proof                      # the job's name, as GitHub shows it
    workflow: .github/workflows/rendered-proof.yaml     # the only file it may come from
    allow: versions                                     # none | versions
```

| Rule | Detail |
|---|---|
| `kind` | `rendered` only in this batch. MT2's `formatter`, `generator` and `custom` stay designed and unbuilt |
| `allow` | `none`: the two renders must be identical. `versions`: see [D3](#d3-what-versions-allows) |
| Where it is accepted | Beside `diffShape: semver-patch` or `semver-minor`. The shape already guarantees that the pull request touches version numbers only, so it cannot rewrite the script that judges it |
| From a binding | A binding may set `proofCheck` and `proofWorkflow`, since they name the repository's files. It cannot loosen `allow` |
| Tightening or loosening | Adding a proof, or going from `versions` to `none`, is a tightening. The reverse is a loosening, and earlier agreements stop counting, by the existing rule |

**Difference from MT2.** MT2 said `changedFields: [...]`, a list of paths. A path cannot tell `image: ghcr.io/acme/app:1.2` → `:1.3` from a move to another registry. A closed word, judged by Maku's code, can.

## D2: how the result reaches the gate

**Difference from MT2.** MT2 said "one JSON line in the check's output". A GitHub Actions job cannot write its own check's output: on cloud-native-ref#2876 every Actions check has a null title and summary. The result travels as a **workflow artifact**, which the factory already reads for its link detector.

```mermaid
sequenceDiagram
  participant PR as Pull request
  participant GA as GitHub Actions
  participant F as Factory
  PR->>GA: head pushed
  GA->>GA: render base, render head, compare
  GA->>GA: upload artifact maku-proof (proof.json)
  F->>GA: is the named check green, on the judged commit?
  F->>GA: which run and workflow file made it?
  F->>GA: download proof.json
  F->>F: judge: only versions moved?
```

The factory accepts a proof only when all of these hold:

| Check | Otherwise |
|---|---|
| Every run of `check` on the judged commit is by GitHub Actions and concluded `success` | `proof_red`, or `proof_pending` while it runs |
| Each of these runs is from the file `workflow`, on the event `pull_request`, on the pull request's own branch. A fork's runs do not count | `proof_red` |
| The pull request does not change `workflow` | `proof_red` |
| The artifact exists, parses, names the judged commit, and is not truncated | `proof_unreadable` |
| Nothing is listed as unseen | `proof_unseen` |
| Every change is allowed | `proof_fields` |

A check that never reports becomes a hand-off at the existing CI wait limit, naming the check.

**Amendment, 2026-12-23: the way back.** After `proof_red`, `proof_unreadable` or `ci_wait_expired`, the gate decides again only on a new head, at most three times. Re-running the job on the same commit is not enough. After `proof_unseen` or `proof_fields` it never does. Otherwise a maintainer merges by hand.

**Amendment, 2026-12-23: the trust limit.** Somebody with write access to the repository can supply a clean report, through a branch or a second pull request with another base (a retargeted one included), and so get the bot's exact update merged without review. They cannot change what the update contains. This is accepted and documented, not closed.

**Amendment, 2026-12-23: the permission.** Reading the run and its artifact needs `actions: read` on the merger App. The merger's token asks for `actions` only when `merge.checkReruns` is on, and then for `write`. A read that GitHub refuses is retried without end, and the CI wait limit does not apply to it.

`proof.json`, version 1:

```json
{"version": 1, "head": "<40 hex>", "base": "<40 hex>", "truncated": false,
 "changes": [
   {"object": "apps/v1/Deployment/cnpg-system/cnpg", "op": "changed",
    "field": "spec.template.spec.containers[].image",
    "from": "ghcr.io/cloudnative-pg/cloudnative-pg:1.30.1", "to": "ghcr.io/cloudnative-pg/cloudnative-pg:1.30.2"},
   {"object": "rbac.authorization.k8s.io/v1/ClusterRole/-/cloudnative-pg", "op": "changed", "field": "rules[].verbs[]"}],
 "unseen": ["source.toolkit.fluxcd.io/v1/GitRepository/flux-system/gateway-api"]}
```

- `from` and `to` are written only for the fields [D3](#d3-what-versions-allows) can allow, and for a `Secret` only on its version **labels**, never on its data. Every other change is a path without its value.
- At most 1 MiB and 2,000 changes. Past that, the script sets `truncated` and the gate refuses.
- The text comes from a chart somebody else wrote. The factory treats it as untrusted: names are bounded and made inert before any comment shows them.

## D3: what `versions` allows

| Allowed | Condition |
|---|---|
| A field named `image` | Same registry and repository on both sides. Only the tag or the digest moved |
| The labels `app.kubernetes.io/version`, `helm.sh/chart`, `chart` and `version`, under `metadata.labels` of the object; only the first two on its pod template | Any value. Never in a selector |
| A `HelmRelease`'s chart version, an `OCIRepository`'s tag or digest | Only when that chart was rendered on both sides, so its effect is in the list too |

An **empty** list refuses too, with `proof_unseen`: the update moved something, so an empty result means the render does not cover it.

Everything else refuses: any other field, any object added or removed, any source listed as unseen.

*Amended 2026-12-23:* an image must keep a well-formed tag or digest on both sides, never losing a digest it had.

**Unseen** means the version of a source moved and the render does not show what is behind it: a `GitRepository`, or an `OCIRepository` or `HelmRepository` that no rendered `HelmRelease` uses. Guessing "nothing changed" there would be the exact mistake this proof exists to prevent.

**Amendment, 2026-12-23: two narrower rules.** On a pod template, only `app.kubernetes.io/version` and `helm.sh/chart` are version labels: a `Service` or a mesh subset may select `version` or `chart`. All four stay on the object's own metadata. A `HelmRelease` or an `OCIRepository` is one only with its Flux API group.

**Amendment, 2026-12-23: the proof lists what it cannot see.** A change the example cannot compare, or a change of a release it does not render, is listed, as a change or in `unseen`, so that the gate refuses it.

- A file that is not YAML by its name, a YAML document without `kind` and a symbolic link (by its target) are compared whole, and listed as `file/File/-/<path>`: the path only, never the content.
- A changed file the render does not hold, such as one outside the rendered directories, is unseen.
- A `HelmRelease` the render does not fully understand is not rendered, and any change of its spec is unseen. That includes one whose deployed values may not be the ones in its file: it is encrypted with SOPS, its spec or its repository's URL holds `${`, two repositories of the name it uses have different URLs in any two namespaces, or a namesake that is not understood may be the same release.
- One key outside a short allow-list, in any Kustomize or Flux Kustomization under the rendered directories, leaves **every** release out. Keys are compared as spelled: another case is outside the list. `images`, `postBuild`, `namePrefix` and `nameSuffix` are outside it too. `images` rewrites every `containers[]` of a spec, chart values included. A linked Kustomization, a `.json` file that is not YAML and a list other than a v1 `List` count as outside the list.
- A patch is on the list only when its target names a kind, as a plain word, other than `HelmRelease`, `HelmRepository` and `Kustomization`. The last one because a patched Flux Kustomization may itself patch releases. The body of a patch is never read: three reviews each found a spelling that Kustomize applies and the example did not understand.
- A `components` entry is on the list only when it is found under the rendered directories.
- A file named `kustomization.yaml`, `kustomization.yml` or `Kustomization` is Kustomize's, whatever its `apiVersion` says.
- A mapping with one key twice fails the job, in a `.yaml`, `.yml`, `.json` or `Kustomization` file and in a chart's output.

So a repository whose Kustomize or Flux files use anything outside the list gets no passing proof for its chart updates from the example. Any other renderer can feed `rendered_proof.py`.

**Not seen, and not refused:**

- Objects a chart creates only at install: the chart is rendered as an upgrade, which is what Flux does with a version update.
- What a chart takes from the cluster: an API missing from the `API_VERSIONS` setting, another Kubernetes version than helm's own, what its `lookup` finds, the values that `upgrade.preserveValues` keeps.
- What a version range picks after the job ran.
- A chart that creates something only in a given namespace, when Kustomize or Flux sets that namespace. `namespace` and `targetNamespace` stay on the list: refusing them would refuse almost every repository.
- A patch that turns an object of another kind into a release, a `HelmRepository` or a Flux Kustomization.
- What is outside the rendered directories, or in a file not named `*.yaml`, `*.yml`, `*.json` or `Kustomization`: a Kustomization that changes a release, and a `HelmRepository` of the same name in the namespace that Kustomize or Flux sets.
- A change made to a release in the cluster, by the Flux Operator or an admission webhook.

**Sensitive kinds** ([CS5](2026-11-26-merge-policy-correctness-signals-design.md), approved, not built) says that any change to a `ClusterRole` refuses. Under `versions`, a changed version label on a `ClusterRole` passes and any other change to it refuses. When CS5 is built, its rule on rendered output applies to what `versions` does not allow, or it would refuse almost every chart update for a label.

## D4: who needs a proof

| Policy | Repository delivered by Flux (`merge.fluxSource` is set) | Any other repository |
|---|---|---|
| `semver-patch`, live | **Needs a proof** (new) | The version check is enough, as today |
| `semver-minor`, live | Needs a proof | Needs a proof, as decided on 2026-11-26 |
| Either, in shadow | Not required. Its record says whether a proof was there | Same |

- A live binding without the proof it needs is refused, with the reason and the two ways out: add the proof, or set `mode: shadow`. **No live binding exists for either type today**, so nothing served changes.
- `merge.fluxSource` is already in the repository's settings, for the monitor. A GitOps repository that never set it is not recognised; the documentation says so.
- **This amends decision 6 of 2026-11-26**, which let `deps-patch` go live on the version check alone.

Adding the proof to `deps-patch` tightens it. Corrected 2026-12-23: agreements made under the looser policy can still count, because the code drops them only after a loosening. `deps-patch` has one. **Keep Renovate's own automerge on until the proof is in force**: merging updates by hand before that earns nothing.

## D5: what a person sees

| Surface | Line |
|---|---|
| Held, merged alone | "Meaning checked by the rendered manifests: 3 objects changed, versions only." |
| Refused, `proof_fields` | "The rendered manifests change more than versions: `ClusterRole cloudnative-pg` (`rules[].verbs[]`)." At most five objects, then "and 4 more" |
| Refused, `proof_unseen` | "The render cannot see behind `GitRepository gateway-api`." |
| The decision record | `proof=ok`, `proof=proof_fields`… Absent when the policy has none, so existing records do not change |

The list of changed objects is what a later "blame" step would need, to tie a Flux failure to one merge. That step is not built: it waits for a real failure with two merges under watch at once.

## D6: the workflow a repository copies

`examples/proofs/rendered/` holds two files and a test:

| File | Does |
|---|---|
| `rendered-proof.yaml` | A `pull_request` workflow with `contents: read` only: no secret, no cluster access. Renders base and head, compares, uploads `maku-proof` |
| `rendered_proof.py` | Compares two directories of rendered manifests and writes `proof.json`. Knows nothing about how they were rendered |

Rendering stays the repository's own, because layouts differ. The example renders plain Helm releases; cloud-native-ref already renders both sides for its "Rendered manifest diff 📝" comment, and reuses that.

**Amendment, 2026-12-23.** The example is now three files: `render.py` does the rendering, and `rendered_proof.py` compares.

One difference matters: that comment job is **best effort** and passes when a render fails. A proof job must **fail** when either render fails.

## Failure cases

| Case | Behaviour |
|---|---|
| A chart generates random values at each render (certificates, checksums, dates) | A chart whose inputs did not change is rendered **once**, for both sides, so its random values cannot differ. Found while prototyping: without this, every update of cloud-native-ref would refuse, because of certificates in charts the update does not touch. An update **of** such a chart always waits for a person |
| A `caBundle`, a `checksum/` annotation or a render timestamp (amended 2026-12-23) | Blanked only where it is generated: the bundle of a webhook configuration, an `APIService` or a CRD's conversion webhook; the annotation under `metadata.annotations`; the timestamp in `metadata.name`. The same text anywhere else is a change |
| Something the example cannot compare (amended 2026-12-23) | Listed, as above, and the job stays green |
| A `.yaml` file or a chart's output that is not YAML, a key twice in one of them or in a `.json` file (amended 2026-12-23), or malformed metadata | The job is red: `proof_red` |
| The chart cannot be fetched | The job is red: `proof_red` |
| The pull request is updated after the proof ran | The check is read on the new head: `proof_pending` until its run reports |
| The job is re-run before the gate has decided | The newest unexpired artifact of the run counts, as for the detector |
| The base branch moved since | The render used the merge base. The usual required checks decide whether the branch must be updated |
| The artifact expired | `proof_unreadable`: a new head or a hand merge. Re-running the job on the same commit is not enough |
| The same check name in two workflows | Any run not from `workflow` refuses |

## Acceptance

1. Replayed on the 21 updates above, exactly 7 are allowed: patch 3073, 3071, 2864, 2823, 2816 and 2582, minor 2809.
2. #2876 refuses with `proof_fields` and names `ClusterRole cloudnative-pg`.
3. The known-bad release that adds a permission is refused under a policy with a proof. Under one without, it still gets through, and the public record keeps saying so.
4. No value from a `Secret` appears in `proof.json`, in a comment or in a log.
5. A policy without `proof` decides exactly as before: every existing gate test passes unchanged.
6. A live `deps-patch` binding without a proof is refused on a repository with a `fluxSource`, and accepted on one without.

## Out of scope

- Fetching Git sources at both versions to see behind them (rejected for now, [decision 2](#decisions)).
- Blaming a Flux failure on one merge.
- MT2's other proofs, and its refactoring policy (`gitops-refactor`).
- CS5's sensitive kinds in the text diff.

## Decisions

Owner decisions of 2026-12-23. Numbers in brackets are the grilling's questions.

| # | Decision | Rejected |
|---|---|---|
| 1 | Build the proof now, the blame step only on a real need. The proof's output names the changed objects (Q9) | Both together; a spec without code; neither |
| 2 | Only versions may change (Q10) | Also fetching Git sources; allowing everything but sensitive objects |
| 3 | `deps-patch` needs the proof too, in repositories delivered by Flux (Q11). Amends decision 6 of 2026-11-26 | Keeping the exemption; requiring it everywhere |

Two choices of this spec are not owner decisions and are open to review: the closed word `allow` in place of MT2's list of paths (D1), and the artifact in place of the check's output (D2). The second is forced by GitHub.
