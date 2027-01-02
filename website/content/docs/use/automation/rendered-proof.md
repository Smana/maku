---
title: "A rendered proof for dependency updates"
linkTitle: "Rendered proof"
weight: 12
diataxis: how-to
description: "Require a CI job that renders your manifests before and after a dependency update, so a policy merges it alone only when the report shows that nothing but versions changed."
---

A one-line version bump can deploy anything, such as a new permission. A `semver-patch` or
`semver-minor` policy can therefore require a **rendered proof**: your CI renders the manifests before
and after the update and reports what changed. A `live` policy then merges only if nothing but
versions changed.

```mermaid
flowchart TD
  A["Dependency pull request"] --> B["Your CI renders the merge base and the head,<br/>then uploads proof.json"]
  B --> C{"Every run of the check passed,<br/>from the named workflow?"}
  C -->|no| H["A maintainer decides"]
  C -->|yes| D{"Report readable,<br/>nothing unseen?"}
  D -->|no| H
  D -->|yes| E{"Only versions changed?"}
  E -->|no| H
  E -->|yes| F["The policy's other conditions<br/>and its mode decide"]
```

## Will it work on your repository? {#fit}

**If you run Flux, expect to bring your own renderer.** On nine Flux repositories, the example
renderer rendered releases in one.

| The update changes | With the example renderer |
|---|---|
| The tag or digest of an `image:` field in a plain manifest | Can pass |
| The chart version of a `HelmRelease` that it renders | Can pass, if the chart changes only versions |
| The chart version of any other `HelmRelease` | A maintainer decides |
| An image `tag` in Helm values, or `newTag` in a Kustomization | A maintainer decides |
| The ref of a `GitRepository` or an `OCIRepository` | A maintainer decides |

The example runs neither Kustomize nor Flux. When a file could change what a release deploys, it
renders no release at all:

- **One of these stops every release**, for example: a patch whose target is a `HelmRelease`, a
  `HelmRepository` or a `Kustomization`, a patch without a target `kind`, `images`, `replacements` or
  `postBuild`.
- **These stop the release that has them**, for example: `valuesFrom`, `chartRef`, `postRenderers`,
  a `${` substitution, a chart from an OCI registry, or one that reads the cluster (`lookup`,
  `.Release.Revision`, an API missing from `API_VERSIONS`). Many common charts do.

The job still succeeds; its log says why.

```text
no release is rendered: apps/kustomization.yaml: images
not rendered: apps/podinfo.yaml (document 1): spec.valuesFrom
```

[`render.py`](https://github.com/Smana/maku/blob/main/examples/proofs/rendered/render.py) has the
full list.

## Set it up {#set-up}

1. **Copy three files** from [`examples/proofs/rendered`](https://github.com/Smana/maku/tree/main/examples/proofs/rendered):
   `rendered-proof.yaml` to `.github/workflows/`, `render.py` and `rendered_proof.py` to
   `.github/scripts/`. With [your own renderer](#own-renderer), leave out `render.py`.
2. **Set `DIRS`** in the workflow: the directories to compare.
   - Include every directory that `allowedFiles` admits. A changed file outside `DIRS` is unseen.
   - Include the directories whose Kustomizations change those releases, such as `clusters/`.
     **The example cannot warn you about one you leave out.**
3. **Describe your cluster.** Set `KUBE_VERSION` to its Kubernetes version, suffix included. When the log names an API,
   add it to `API_VERSIONS` as spelled there, **only if your cluster has it**. On OpenShift, also empty
   `ABSENT` in `render.py`.
4. **Merge the workflow, then rebase the open update pull requests.** The job fails on a branch
   without the scripts.
5. **Let the merger read Actions.** The [merger App]({{< relref "/docs/install/github-apps.md" >}}) needs
   `actions: read`, requested only when `merge.checkReruns` is 1 or more (as `write`). On private
   repositories, set `checkReruns` and grant `actions: write`; otherwise GitHub refusals end as
   `proof_unreadable` after `merge.awaitingCIFor`.
6. **Create a policy with the proof, and bind it.** The shipped `deps-patch` and `deps-minor` omit
   `proof` so unconfigured repositories collect shadow evidence; bindings cannot add a proof, and
   chart upgrades overwrite in-place edits. Define a new name (such as `deps-patch-rendered` or
   [`deps-minor-rendered`](https://github.com/Smana/maku/blob/main/examples/merge-policies/deps-minor-rendered.yaml))
   and disable the shipped policy:

   ```yaml
   apiVersion: maku.ogenki.io/v1alpha1
   kind: MergePolicy
   metadata:
     name: deps-patch-rendered
     namespace: maku # the factory's namespace
   spec:
     author: {adopt: {logins: ["renovate[bot]"], branches: ["^renovate/"]}}
     diffShape: semver-patch
     proof: {kind: rendered, allow: versions}
     modifyOnly: true
     maxPatchFiles: 3
     maxModifiedLines: 10
     releaseAgeCheck: renovate/stability-days
     maxPerDay: 2
     evidence: low
   ```

   ```yaml
   # In the Repository's spec
   mergePolicies:
     - {name: deps-patch, mode: disabled}
     - name: deps-patch-rendered
       mode: shadow
       allowedFiles: ['^(apps|infrastructure)/.+\.ya?ml$'] # the same directories as DIRS
       proofCheck: Rendered manifest proof
       proofWorkflow: .github/workflows/rendered-proof.yaml
   ```

   Updates already adopted under `deps-patch` are not picked up by the new name: merge them by hand.

   Set `proofCheck` and `proofWorkflow` on **every** binding of the policy. One without them is
   refused with `MissingParameter`, and its repository records no decision under it. Where
   `merge.fluxSource` is unset, a live policy **keeps its version without the proof until a
   restart**, so change the policy and these fields together.
7. **Stay in `shadow` and read the decisions** before you
   [promote]({{< relref "/docs/use/automation/merge-policies.md#promote-a-policy" >}}). `proof=ok` in
   the decision comment means the proof held.

A `live` `semver-minor` policy always needs a proof. A `live` `semver-patch` policy needs one only
when the repository sets `merge.fluxSource`. **If Flux delivers yours and it is not set, Maku does not
ask for the proof.**

### Keep the name `deps-patch` {#keep-the-name}

1. Add `deps-patch` to `mergePolicies.catalog.exclude` in the `agent-factory` values, and upgrade.
   **Helm deletes the shipped policy.** Until step 2, its bindings are refused with `MissingRef`:
   nothing merges or is recorded under it.
2. **After that upgrade**, apply the policy above as `deps-patch`. Applied earlier, it is the object
   that Helm deletes.
3. Bind it in every repository, without the `disabled` line: only shipped policies run in shadow
   without a binding.

Agreed decisions from before the proof can still count towards promotion.

## What counts as a version {#allow}

`allow: versions` accepts only these changes:

- **An `image` field:** any other tag or digest in the same registry and repository, older and major
  versions included. An image pinned by digest must stay pinned.
- **A version label:** `app.kubernetes.io/version` or `helm.sh/chart`, on an object or its pod
  template; `chart` or `version`, on the object only.
- **A chart version**, when the chart was rendered on both sides.

Anything else, an object added or removed, or a report with no change goes to a maintainer.

`allow: none` accepts only two identical renders. The example also compares the file that holds the
new version, so do not use `none` with it.

## Use your own renderer {#own-renderer}

Replace the workflow's two lines that start with `render "` by commands that fill
`$RUNNER_TEMP/rendered-head` from `$PWD`, and `$RUNNER_TEMP/rendered-base` from `$RUNNER_TEMP/base`.

- **Apply everything your cluster applies:** Kustomize patches, Flux substitutions, values from
  other objects. The script cannot tell that you skipped one.
- **Give helm your cluster's Kubernetes version and APIs.**
- **Let a failed render fail the job:** no `|| true`, no final `exit 0`.
- **Cache nothing between runs:** a commit could forge what the next one reads.
- **List what you rendered** in `rendered.txt`, in each directory: one `<namespace>/<name>` per
  `HelmRelease`, with `-` for no namespace. One that is missing is unseen. One listed by mistake
  can pass, so leave out a chart that uses `lookup`.
- **Keep file names stable.** An object that changes files counts as removed and added.
- **Render a chart whose inputs did not change once**, and use that output on both sides. Otherwise
  a certificate it generates looks like a change.
- **Choose what happens to `--changed`.** Either copy your source files into both directories at
  their repository paths, or remove it: a changed file you did not render then goes unnoticed.
- **Keep the upload step as it is**, with `if-no-files-found: error`.

## When it refuses {#refusals}

| Reason | What happened | What to do |
|---|---|---|
| `proof_pending` | The check has not finished, or never reported | Wait. If it never reports, compare `proofCheck` with the job's name on GitHub |
| `proof_red` | A run of the check failed or broke a rule below | Read the workflow run, then merge by hand, or get a new commit |
| `proof_unreadable` | The report is missing, expired, truncated, invalid or about another commit | The same |
| `proof_unseen` | The render does not show what is behind a changed source, or shows nothing of the update | Review the change and merge it by hand. The log says why |
| `proof_fields` | More than versions changed. The comment names up to five objects, permissions first | Review the change and merge it by hand |

**Re-running the job on the same commit is not enough.** After `proof_red`, `proof_unreadable` or
`ci_wait_expired` (the check outlasted `merge.awaitingCIFor`), Maku decides again only on
a new commit, at most three times. After `proof_unseen` or `proof_fields`, it never does.

**Every run of the check on the commit must pass**, as a GitHub Actions job from the `proofWorkflow` file,
started by `pull_request` on the pull request's own branch. A fork's runs do not count. The pull request
must neither come from a fork nor change that file.

## What it does not protect against {#limits}

- **Somebody with write access.** They can supply a clean report, from a branch or another pull
  request, and so get the bot's update merged without review.
- **An image that a chart moves to an older or a major version.** The policy bounds only the
  version written in your repository.
- **What the new version does when it runs.**
- **What the example neither sees nor refuses.** `rendered-proof.yaml` lists it, such as
  objects a chart creates only at install.
