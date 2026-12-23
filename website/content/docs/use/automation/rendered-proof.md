---
title: "A rendered proof for dependency updates"
linkTitle: "Rendered proof"
weight: 12
diataxis: how-to
description: "Require a CI job that renders your manifests before and after a dependency update, so a policy merges it alone only when the report shows that nothing but versions changed."
---

A version bump is one line, but it can deploy anything: a patch release of a chart can add a
permission. A `semver-patch` or `semver-minor` policy can therefore require a **rendered proof**. A
job in your repository renders the manifests before and after the update and uploads a report of what
changed. Maku reads the report, and a `live` policy merges only if nothing but versions changed.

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

There are two parts: a **renderer**, which depends on your layout, and a **comparison script**,
which does not. **If you run Flux, expect to bring your own renderer.** We ran the example renderer
on nine real Flux repositories, and it rendered releases in one of them.

| The update changes | With the example renderer |
|---|---|
| The tag or digest of an `image:` field in a plain manifest | Can pass |
| The chart version of a `HelmRelease` that it renders | Can pass, if the chart changes only versions |
| The chart version of any other `HelmRelease` | A maintainer decides |
| An image `tag` in Helm values, or `newTag` in a Kustomization | A maintainer decides |
| The ref of a `GitRepository` or an `OCIRepository` | A maintainer decides |

The example does not run Kustomize or Flux. When a file could change what a release deploys, it
renders no release at all:

- **One of these stops every release:** `images`, `replacements`, `namePrefix`, `postBuild`, or one
  patch whose target names no `kind`.
- **These stop the release that has them:** `valuesFrom`, `chartRef`, `postRenderers`, SOPS
  encryption, a `${` substitution, or a chart that does not come from a `HelmRepository` with an
  HTTP(S) URL.

The job still succeeds, and its log names the file and the key:

```text
no release is rendered: apps/kustomization.yaml: images
not rendered: apps/podinfo.yaml (document 1): spec.valuesFrom
```

The [header of the workflow](https://github.com/Smana/maku/blob/main/examples/proofs/rendered/rendered-proof.yaml)
has the full list.

## Set it up {#set-up}

1. **Copy three files** from [`examples/proofs/rendered`](https://github.com/Smana/maku/tree/main/examples/proofs/rendered):
   `rendered-proof.yaml` to `.github/workflows/`, `render.py` and `rendered_proof.py` to
   `.github/scripts/`. With your own renderer, leave out `render.py` and read
   [the next section](#own-renderer).
2. **Set `DIRS`** in the workflow. Only these directories are rendered and compared.
   - Include every directory that the policy's `allowedFiles` admits. A changed file outside `DIRS`
     is reported as unseen, so a maintainer decides.
   - Include the directories whose Kustomizations change those releases, such as `clusters/`.
     **The example cannot warn you about one you leave out.**
3. **Set `API_VERSIONS`** to the APIs your charts test for, such as `monitoring.coreos.com/v1`.
   Objects that a chart creates only when an API exists are otherwise missing from the report.
4. **Merge the workflow, then rebase the open update pull requests.** The job runs the scripts from
   the pull request's head, so it fails on a branch that does not have them.
5. **Let the merger read Actions.** The App that merges needs `actions: read` to read the run and
   its report. Its token asks for `actions` only when a repository sets `merge.checkReruns` to 1 or
   more, and it then asks for `write`. On a private repository, set `checkReruns` and grant
   `actions: write` ([GitHub Apps]({{< relref "/docs/install/github-apps.md" >}})). If GitHub refuses
   the read, the update waits without end.
6. **Add the proof to the policy**, and name the job and its file on the binding:

   ```yaml
   # MergePolicy
   spec:
     diffShape: semver-patch
     proof: {kind: rendered, allow: versions}
   ---
   # Repository
   spec:
     mergePolicies:
       - name: deps-patch
         mode: shadow
         proofCheck: Rendered manifest proof
         proofWorkflow: .github/workflows/rendered-proof.yaml
   ```

   If several repositories share the policy, set both fields on **every** binding. A binding without
   them is refused with `MissingParameter`: that repository stops using the policy and records no
   shadow decision under it.
7. **Stay in `shadow` and read the decisions.** `proof=ok` in the decision comment means the proof
   held. Agreed decisions from before the proof can still count towards promotion, so read several
   made with it before you [promote]({{< relref "/docs/use/automation/merge-policies.md#promote-a-policy" >}}).

A `live` `semver-minor` policy always needs a proof. A `live` `semver-patch` policy needs one when
the repository sets `merge.fluxSource`, which is how Maku knows that Flux delivers it. **If yours
does not set it, Maku does not ask for the proof.**

## What counts as a version {#allow}

| `allow` | The gate accepts |
|---|---|
| `versions` | The changes listed below, and nothing else |
| `none` | Two identical renders. The example also compares the file that holds the new version, so use `versions` with it |

- **An `image` field:** a new tag or digest in the same registry and repository. An image pinned by
  digest must stay pinned.
- **A version label:** `app.kubernetes.io/version` or `helm.sh/chart`, on an object or its pod
  template; `chart` or `version`, on the object only.
- **A chart version**, when the chart was rendered on both sides.

Any other changed field, and any object added or removed, goes to a maintainer. So does a report
with no change at all under `versions`: the render missed the update.

## Use your own renderer {#own-renderer}

`rendered_proof.py` compares two directories and does not care how you filled them:

```bash
python3 .github/scripts/rendered_proof.py BASE_DIR HEAD_DIR \
  --base "$BASE_SHA" --head "$HEAD_SHA" --out proof.json
```

- **Apply everything your cluster applies:** Kustomize patches, Flux substitutions, values from
  other objects. The script cannot tell that you skipped one.
- **Let a failed render fail the job.** Remove any `|| true` or final `exit 0`: half a render proves
  nothing.
- **List what you rendered** in `rendered.txt`, in each directory: one `<namespace>/<name>` per
  `HelmRelease`, with `-` for no namespace. A changed release that is not listed is unseen. One
  listed by mistake can pass.
- **Render a chart whose inputs did not change once**, and use that output on both sides. Otherwise
  a certificate or password that it generates looks like a change.
- **Upload `proof.json` alone**, as the artifact `maku-proof`, with `if-no-files-found: error`.
- **Keep `allowedFiles` inside what you render.** `--changed FILE` (NUL-separated paths) reports the changed files that
  neither directory holds, but only if you also copy your source files there, at their repository
  paths.

## When it refuses {#refusals}

| Reason | What happened | What to do |
|---|---|---|
| `proof_pending` | The check has not finished, or never reported | Wait. If it never reports, compare `proofCheck` with the job's name on GitHub |
| `proof_red` | A run of the check failed or broke a rule below | Read the workflow run, then merge by hand, or fix the cause and get a new commit, such as a Renovate rebase |
| `proof_unreadable` | The report is missing, expired, truncated, invalid or about another commit | The same |
| `proof_unseen` | The render does not show what is behind a changed source, or shows nothing of the update | Review the change and merge it by hand. The job's log says why a release was not rendered |
| `proof_fields` | More than versions changed. The comment names up to five objects, permissions first | Review the change and merge it by hand |

**Re-running the job on the same commit is not enough.** After `proof_red`, `proof_unreadable` or
`ci_wait_expired` (the check did not finish within `merge.awaitingCIFor`), Maku decides again only on
a new commit, at most three times. After `proof_unseen` or `proof_fields`, it does not decide again,
even on a new commit.

**Every run of the check on the commit must pass**, and each must:

- be a GitHub Actions job from the file in `proofWorkflow`;
- be started by `pull_request`, on the pull request's own branch.

The pull request must not change that workflow file. Runs from a fork do not count.

## What it does not protect against {#limits}

- **Somebody with write access.** They can supply a clean report, through a branch or through a
  second pull request with another base, and so get the bot's exact update merged without review.
  They cannot change what the update contains.
- **What the new version does when it runs.** The report shows manifests, not the code in an image.
- **What the example does not see and does not refuse.** This includes objects that a chart creates
  only at install, and what a chart reads from the cluster. The workflow's header has the list.
