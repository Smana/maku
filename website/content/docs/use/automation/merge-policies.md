---
title: "Merge policies"
weight: 10
diataxis: how-to
description: "Understand how merge policies decide, inspect bound policies on the Policies page, validate edits, and promote a shadow policy to live."
aliases:
  - /docs/use/merge-policies/
  - /docs/merge-policies/
  - /docs/guide/merge-policies/
---

Inspect a repository's merge policies, adjust one safely in Git, and promote it from `shadow` to `live`.

A `MergePolicy` defines a class of change the merge gate evaluates; each `Repository` binds policies in `live`, `shadow`, or `disabled` mode. Every served repository evaluates Maku's five starter catalog policies (`docs-links`, `deps-patch`, `deps-minor`, `docs`, and `observability-rules`) in `shadow` until promoted: `deps-minor` requires a [rendered proof]({{< relref "/docs/use/automation/rendered-proof.md" >}}) (`proof: rendered`) to go `live`, and `observability-rules` requires a human-approved plan, red-at-base rule tests, and review (`requires: [plan, tests, review]`).

Schemas, guardrails and worked recipes: [Merge policies reference]({{< relref "/docs/reference/merge-policies.md" >}}). UI walkthrough: [The Policies pages]({{< relref "/docs/use/automation/policies-pages.md" >}}).

## Inspect policies on the Policies page {#configuration}

<span id="where"></span><span id="change-a-class"></span><span id="starter"></span><span id="by-hand"></span><span id="editor"></span><span id="promote"></span><span id="limits"></span>

Open **Repositories** (`/policies`) in the web UI, or run `maku policy list --repository owner/name`, to see every bound policy, its mode, conditions, and shadow evidence.

{{< themed-img light="/images/web-ui/merge-policies-1280-light.png" dark="/images/web-ui/merge-policies-1280-dark.png" width="1280" height="1748" alt="The Policies page: per repository, its live and shadow policies, pull requests merged on their own and after approval, and the next step, above the policy catalog." caption="The Policies page: compare shadow evidence per repository and the catalog's conditions before a promotion." >}}

Open a repository for each policy's track record and promotion blockers; **Approval memory** saves rules for paths that always need approval ([how]({{< relref "/docs/use/automation/policies-pages.md#approval-memory" >}})).

## Change a policy safely {#change-a-policy}

Policies live in Git — in cluster `Repository` / `MergePolicy` manifests or, under `policyManagement.stage: manage`, in `.github/maku.yaml`:

1. **Edit the binding or policy.** Narrow `allowedFiles`, tighten caps, or set `mode: disabled` on a catalog policy. Central `mergeGuardrails` cap every binding.
2. **Validate before pushing.** Use the editor's check button or run `maku config validate --config FILE MANIFEST...` / `maku policy validate`. `maku policy explain owner/name POLICY` prints what a live policy merges and what blocks promotion.
3. **Simulate against past pull requests** to see how recent diffs would be classified.
4. **Open a pull request.** A maintainer reviews and merges it; agents cannot edit policy files or protected paths. In `.github/maku.yaml`, relaxing a live policy demotes it to shadow until restored or promoted via Maku's promotion PR ([demotion]({{< relref "/docs/use/automation/policies-pages.md#demoted" >}})).

## Promote a policy {#promote-a-policy}

For example, with `docs-links`:

```bash
maku policy explain acme/my-service docs-links                       # 5 of 5 agreed, and what still blocks it
maku policy drill acme/my-service#42                                 # once per repository: a revert to merge
maku policy promote docs-links --repository acme/my-service          # opens the one-line pull request
```

You merge both the drill's revert and the promotion yourself.

A `shadow` policy becomes `live` through a pull request that changes its binding's `mode` from `shadow` to `live`. In a repository that keeps its policies in its own file, editing by hand demotes it at once; promote it instead ([promotion on a repository that keeps its own file]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}})).

1. **Check evidence on the Policies page.** It needs enough [**agreed**](#holds-agreed-signal-checked) shadow decisions since its last wrong call, and a passed rollback drill.
2. **Use Promote to live.** The page offers it once the policy is eligible. It opens the one-line PR on the repository when its own file holds the policies, else on its manifest (`Factory.spec.gitops`).
3. **Review and merge it.** Nothing merges a promotion automatically. The daily cap, required CI checks, the post-merge monitor and the breaker then guard its merges.

See [Merge policies reference › Promotion]({{< relref "/docs/reference/merge-policies.md#promotion-shadow-to-live" >}}) for every threshold and rollback step.


## Holds, agreed, signal-checked

A policy decides one thing: whether a pull request **holds**, meaning every row of the gate passes
on one head and the change stays inside the policy. Holding does not mean the change is right. What
can check that is a **correctness signal**: something independent of the author that checks what
the change means. After a merge, the monitor hears only loud trouble: a merge it watched to the end
with no revert, no regression and no follow-up is **quiet**, not right. Every count on the Policies
pages, in `maku policy` and in the comments names who judged it: a signal, a maintainer, or nobody.

| Word | Means | Does not mean | Wire name, unchanged |
|---|---|---|---|
| **holds** | Every row of the gate passes on one head: the change is inside the policy | The change is right | `decision=arm`, `shadow_would_arm` |
| **correctness signal** | Something independent of the author that checks what the change means, from the closed list below | A green check | `signal=` |
| **signal-checked** | A decision a correctness signal judged, and passed | Proven correct | `signal=<kind>:ok` |
| **unchecked** | A decision nothing judged for meaning. Also a policy with no correctness signal | Wrong | `signal=none` |
| **agreed** | A maintainer merged a shadow or audited decision unchanged, at the judged head, or approved that exact commit before Maku or a bot merged it | The maintainer read every line | `clean`, `mergedUnchanged` |
| **quiet** | The monitor's window ended with no revert, no regression, no follow-up | Right | `verdict=healthy` |
| **regression** | A monitor signal turned bad inside the window | Every bad merge | `verdict=regression` |
| **wrong call** | A merge reverted or [reported by a maintainer]({{< relref "/docs/reference/merge-policies.md#wrong-call" >}}), a judged head they requested changes on, a failed audit, or a merge made alone that regressed or needed a fix. The count restarts | A drill, a pull request closed in shadow | `wrong`, `bad` |

"Verified" is never shown alone: `merged_verified` reads "main stayed green", and the monitor's
`verified` reads "RunLore: resolved".

![Holds, agreed, signal-checked. Pull request, head reported; Fixed base, CI, fence; Waits for a maintainer; A policy holds?, files, caps, reviewer, holdouts; Correctness signal?; signal-checked; unchecked; Mode; Would-merge record; Merged by the policy; Maintainer merges it unchanged?; agreed; Monitor window; wrong call; quiet; Evidence; Breaker: the policy goes back to a maintainer; and 12 more](/images/diagrams/docs-use-automation-merge-policies-holds-agreed-signal-checked.svg)

### What checks the meaning

The signal comes from fields the policy already has. Nobody declares it twice.

| Signal | Derived from | Establishes | Leaves open |
|---|---|---|---|
| Determining shape | `diffShape: links-only`, `semver-patch`, `semver-minor` (and `docs-links`' built-in shape) | Every changed line has one mechanical meaning | The target: the new page's words, the upstream release. A [rendered proof]({{< relref "/docs/use/automation/rendered-proof.md" >}}) shows what it changes in your manifests |
| Oracle | `oracle` | A detector outside the pull request named the defect, and the diff removes exactly that | The detector's own errors |
| Contract | `requires` holds both `plan` and `tests`, and the task ran under a [test contract]({{< relref "/docs/concepts/factory.md#the-tester-stage" >}}) | A test written before the change, from a plan a maintainer approved, is red at the base and green at the head | Behaviour the plan did not name |

These are bounds or supporting evidence, never a signal:

| What | Why not |
|---|---|
| `allowedFiles`, caps, `modifyOnly`, `protectedFiles` | They say where and how much, not what |
| `diffShape: added-entry` | Structure only: the entry's words are free |
| `holdoutChecks`, required CI | They say something still works, and can pass without reading the changed lines |
| A reviewer's verdict | A veto, not an approval |
| Monitor: main's CI, Flux, RunLore's `resolved` | Loud breakage only; a silenced alert also resolves |

A policy is **prose** when every path its `allowedFiles` can match, and its `companionFiles` when it
has any, ends in `.md`, `.mdx`, `.rst` or `.adoc`: nothing checks its meaning.
Once live, it [asks a maintainer about one merge in five]({{< relref "/docs/reference/merge-policies.md#the-audit" >}}),
labelled `factory/audit:<policy>`. Merge it unchanged to agree. Closing it, or changing it before the
merge, is a wrong call. Unanswered, the policy soon waits. A policy with no signal that is not prose does
not merge alone: bound live, it is served in shadow and says `Unchecked`.

Each decision that holds records its signal: `signal=links-only:ok`, `signal=contract:ok`, or
`signal=none`. A refusal records none. The same one sentence about a policy, built by one function,
appears on its Policies page, in `maku policy explain`, in the promotion pull request and in the
decision comments. For `docs-links` bound live with a holdout, under the repository's default
`verifyFor` and `revertWindow`:

> **Merges without you when** an agent changes only link targets in Markdown, at most 20 lines, and
> `Check the documentation links 🔗` passes. **Meaning checked by** the `links-only` shape: every
> changed line is a link target on the same host. **Not checked:** what the new page says. **After
> the merge** Maku watches main for 30 minutes and opens a revert on red. **Undo:** `factory/revert` within 7 days.

## Reference and recipes

- [Merge policies reference]({{< relref "/docs/reference/merge-policies.md" >}}): catalog definitions, field tiers, worked examples, repository binding recipes, CLI simulation/promotion workflows, decision reasons, rollback, and troubleshooting.
- [The merge gate]({{< relref "/docs/concepts/factory.md#the-merge-gate" >}}): fixed base, decision records, adopted classes, and post-merge monitoring.
- Worked YAML manifests in [`examples/merge-policies/`](https://github.com/Smana/maku/tree/main/examples/merge-policies): scoped docs, `deps-minor` with a rendered proof, `observability-rules`, and a factory config.
