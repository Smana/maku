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

By the end of this page you will know how to inspect a repository's merge policies, adjust a policy safely in Git, and promote a `shadow` policy to `live`.

A `MergePolicy` defines a class of change the factory's merge gate can evaluate, and each `Repository` binds the policies it uses with a mode (`live`, `shadow`, or `disabled`). Every served repository starts with Maku's shipped catalog (`docs-links`, `deps-patch`, and `docs`) in `shadow` mode, so humans review every pull request until a maintainer explicitly promotes a policy.

Full field schemas, guardrails, and worked YAML recipes live in [Merge policies reference]({{< relref "/docs/reference/merge-policies.md" >}}). The pages that show them: [The Policies pages]({{< relref "/docs/use/automation/policies-pages.md" >}}).

## Inspect policies on the Policies page {#configuration}

<span id="where"></span><span id="change-a-class"></span><span id="starter"></span><span id="by-hand"></span><span id="editor"></span><span id="promote"></span><span id="limits"></span>

Open **Policies** (`/policies`) in the rooms web UI to see every policy bound to your repositories, its current mode, its conditions, and the shadow evidence it has collected. From a terminal, `maku policy list --repository owner/name` prints the same.

{{< themed-img light="/images/web-ui/merge-policies-1280-light.png" dark="/images/web-ui/merge-policies-1280-dark.png" width="1280" height="1141" alt="The Policies Repositories tab: per repository, pull requests merged on their own, shadow decisions that would have merged, decisions that waited, and the policy nearest to live, above the policy catalog." caption="The Policies page: compare shadow evidence per repository and the catalog's conditions before promoting a policy." >}}

The **Evidence** tab lists every policy's track record and what blocks its promotion; **Approval memory** saves rules for files that always need approval ([how]({{< relref "/docs/use/automation/policies-pages.md#approval-memory" >}})).

## Change a policy safely {#change-a-policy}

Policies are managed as code — either in your cluster's `Repository` / `MergePolicy` manifests or, once `policyManagement.stage: manage` is active, in `.github/maku.yaml` inside the target repository:

1. **Edit the binding or policy.** Narrow `allowedFiles`, tighten line/file caps, or disable a catalog policy (`mode: disabled`). Central `mergeGuardrails` always cap what a repository binding can ask for.
2. **Validate before pushing.** Use the Policies editor's check button or run `maku config validate --config FILE MANIFEST...` or `maku policy validate` locally so typos or guardrail violations fail fast before review. `maku policy explain owner/name POLICY` then shows what a live policy merges and what blocks its promotion.
3. **Simulate against past pull requests.** Check how the edited policy would have classified recent pull requests before switching it on.
4. **Open a pull request.** A maintainer reviews and merges the policy change; agents are forbidden from modifying policy files or protected paths. In a repository that keeps its policies in its own file, a change that relaxes a live policy runs it in shadow until a later edit restores the version last served live, or maku's promotion pull request is merged ([demotion]({{< relref "/docs/use/automation/policies-pages.md#demoted" >}})).

## Promote a policy {#promote-a-policy}

Your first promotion, with `docs-links` as the example:

```bash
maku policy explain acme/my-service docs-links                       # 5 of 5 agreed, and what still blocks it
maku policy drill acme/my-service#42                                 # once per repository: a revert to merge
maku policy promote docs-links --repository acme/my-service          # opens the one-line pull request
```

You merge the drill's revert and the promotion's pull request yourself.

A `shadow` policy becomes `live` through a pull request that changes its binding's `mode` from `shadow` to `live`. In a repository that keeps its policies in its own file, editing by hand demotes it at once; promote it instead ([promotion on a repository that keeps its own file]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}})).

1. **Check evidence on the Policies page.** A policy is eligible with enough [**agreed**](#holds-agreed-signal-checked) shadow decisions since its last wrong call, and the repository has passed a rollback drill.
2. **Use Promote to live.** When eligible, the **Policies** page offers **Promote to live**, opening the one-line PR on the repository when its own file holds the policies, else on its manifest (`Factory.spec.gitops`).
3. **Review and merge the pull request.** Nothing merges a promotion automatically. Once merged, unattended merges under that policy are guarded by the daily cap, required CI checks, the post-merge monitor, and the regression breaker.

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
| **agreed** | A maintainer merged a shadow decision unchanged, at the judged head, or approved that exact commit before Maku or a bot merged it | The maintainer read every line | `clean`, `mergedUnchanged` |
| **quiet** | The monitor's window ended with no revert, no regression, no follow-up | Right | `verdict=healthy` |
| **regression** | A monitor signal turned bad inside the window | Every bad merge | `verdict=regression` |
| **wrong call** | A decision found wrong: its merge was reverted, a maintainer requested changes on the judged head, or a merge it made alone regressed or needed a fix. The agreed count restarts | A drill, a closed pull request | `wrong`, `bad` |

"Verified" is never shown alone: `merged_verified` reads "main stayed green", and the monitor's
`verified` reads "RunLore: resolved".

![Holds, agreed, signal-checked. Pull request, head reported; Fixed base, CI, fence; Waits for a maintainer; A policy holds?, files, caps, reviewer, holdouts; Correctness signal?; signal-checked; unchecked; Mode; Would-merge record; Merged by the policy; Maintainer merges it unchanged?; agreed; Monitor window; wrong call; quiet; Evidence; Breaker: the policy goes back to a maintainer; and 12 more](/images/diagrams/docs-use-automation-merge-policies-holds-agreed-signal-checked.svg)

The [correctness-signals design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-26-merge-policy-correctness-signals-design.md)
also describes rules this page does not: an unchecked policy kept in shadow, an audit of live prose,
the `factory/wrong` label and sensitive kinds. The gate does not enforce them yet, and no page or
comment promises them.

### What checks the meaning

The signal comes from fields the policy already has. Nobody declares it twice.

| Signal | Derived from | Establishes | Leaves open |
|---|---|---|---|
| Determining shape | `diffShape: links-only`, `semver-patch`, `semver-minor` (and `docs-links`' built-in shape) | Every changed line has one mechanical meaning | The target: the new page's words, the upstream release. A [rendered proof](https://maku.build/docs/use/automation/rendered-proof/) shows what it changes in your manifests |
| Oracle | `oracle` | A detector outside the pull request named the defect, and the diff removes exactly that | The detector's own errors |
| Contract | `requires` holds both `plan` and `tests`, and the task ran under a [test contract](https://maku.build/docs/concepts/factory/#the-tester-stage) | A test written before the change, from a plan a maintainer approved, is red at the base and green at the head | Behaviour the plan did not name |

These are bounds or supporting evidence, never a signal:

| What | Why not |
|---|---|
| `allowedFiles`, caps, `modifyOnly`, `protectedFiles` | They say where and how much, not what |
| `diffShape: added-entry` | Structure only: the entry's words are free |
| `holdoutChecks`, required CI | They say something still works, and can pass without reading the changed lines |
| A reviewer's verdict | A veto, not an approval |
| Monitor: main's CI, Flux, RunLore's `resolved` | Loud breakage only; a silenced alert also resolves |

A policy whose every `allowedFiles` pattern ends in `\.md$`, `\.mdx?$`, `\.rst$`, `\.txt$` or
`\.adoc$` is **prose**: nothing checks its meaning, and the pages say so.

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
