---
title: "Merge policies reference"
linkTitle: "Merge policies"
weight: 57
diataxis: reference
description: "Complete reference for MergePolicy CRDs, catalog policies, field tiers, worked examples, binding recipes, workflows, decision reasons, rollback, and troubleshooting."
---

For an overview of how policies decide, editing safely, and promoting shadow policies to live, see [Use › Merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}}) (including [Holds, agreed, signal-checked]({{< relref "/docs/use/automation/merge-policies.md#holds-agreed-signal-checked" >}})). The merge gate itself lives in [the factory]({{< relref "/docs/concepts/factory.md#the-merge-gate" >}}).

## Start here

**A new `Repository` binds nothing.** Leave `spec.mergePolicies` unset on the `Repository`, and put
only the ownership fence in `.github/maku.yaml` (`factory: <name>`). No `MergePolicy`
manifest and no `.policy.yml` rule is needed (`maku/merge-gate` is the gate status by default):

1. Every served `Repository` automatically evaluates [the catalog](#the-catalog) (`docs-links`,
   `deps-patch`, `deps-minor`, `docs`, `observability-rules`) in `shadow`.
2. On every agent pull request, the gate evaluates the diff against all candidate policies
   ([selection from the diff](#selection-from-the-diff)) and writes a `shadow_would_arm` record for
   each shadow policy that holds, regardless of any issue label.
3. Merge the pull requests you agree with unchanged. For the first drill, choose one merged shadow
   pull request and run `maku policy drill owner/name#PR`: the merger opens a revert labelled
   `factory/drill`, and you review and merge it. (The `factory/revert` label reverts only a pull
   request the factory merged, so it cannot drill a shadow pull request a maintainer merged.) That
   single drill covers the repository: evidence now accumulates from pull requests a
   maintainer merged, or approved at that exact commit, at the judged head. Once a policy reaches its minimum of agreed decisions (`5` for `evidence: low`,
   `20` for `standard`), [promote it](#promotion-shadow-to-live) with a one-line `mode: live` binding.

A binding overrides the catalog default for that policy: `mode: live` promotes it,
`mode: disabled` turns a catalog policy off for the repository, and `allowedFiles`,
`protectedFiles`, `holdoutChecks` or lower caps tighten it.

```yaml
# before: 11 bindings, 7 of which merge nothing
# after: a new repository has no mergePolicies key at all; a repository with exceptions lists only those
mergePolicies:
  - {name: docs-links, mode: live, holdoutChecks: ["Check the documentation links 🔗"]}
  - {name: alert-rules, mode: shadow, allowedFiles: ['^observability/.+\.ya?ml$']}
  - {name: dead-links,  mode: shadow, allowedFiles: ['^(docs|website/content)/.+\.md$'], oracleWorkflow: dead-links.yaml}
  - {name: deps-patch,  mode: shadow, protectedFiles: ['^security/base/zitadel/']}
```

### The catalog

Rendered by the `agent-factory` chart with the factory (`mergePolicies.catalog.enabled`, on by
default), in the factory's namespace, labelled `maku.ogenki.io/catalog: "true"`. Each carries its own
bound, since no binding supplies one:

| Policy | What it merges | Bound | `evidence` |
|---|---|---|---|
| `docs-links` | Link targets in Markdown, nothing else, 20 lines | `diffShape: links-only` | `low` (5) |
| `deps-patch` | Renovate patch updates after their release age (`renovate/stability-days`): adopted from `renovate[bot]` on `renovate/` branches, 3 files, 10 lines, 2 a day | `diffShape: semver-patch` | `low` (5) |
| `deps-minor` | Renovate minor updates after their release age (`renovate/stability-days`): adopted from `renovate[bot]` on `renovate/` branches, 3 files, 10 lines, 2 a day (shadow only until paired with a [rendered proof]({{< relref "/docs/use/automation/rendered-proof.md" >}}), `proof: rendered`) | `diffShape: semver-minor` | `low` (5) |
| `docs` | Prose in Markdown files (`^.+\.mdx?$`), 5 files, 100 lines, 2 a day | `allowedFiles` | `standard` (20) |
| `observability-rules` | Alerting and recording rule updates (`^observability/.+\.ya?ml$`), 3 files, 40 lines, 2 a day, backed by a human-approved plan and red-at-base rule tests | `allowedFiles`, `requires: [plan, tests, review]` | `standard` (20) |

```yaml
kind: MergePolicy
metadata: {name: docs-links}
spec:
  description: Link targets in Markdown, nothing else.
  diffShape: links-only
  modifyOnly: true
  maxModifiedLines: 20
  evidence: low
---
kind: MergePolicy
metadata: {name: deps-patch}
spec:
  description: Renovate patch updates, after their release age.
  author: {adopt: {logins: ["renovate[bot]"], branches: ['^renovate/']}}
  diffShape: semver-patch
  modifyOnly: true
  maxPatchFiles: 3
  maxModifiedLines: 10
  releaseAgeCheck: renovate/stability-days
  maxPerDay: 2
  evidence: low
---
kind: MergePolicy
metadata: {name: deps-minor}
spec:
  description: "Renovate minor updates, after their release age (shadow only; add a rendered proof to go live)."
  author: {adopt: {logins: ["renovate[bot]"], branches: ['^renovate/']}}
  diffShape: semver-minor
  modifyOnly: true
  maxPatchFiles: 3
  maxModifiedLines: 10
  releaseAgeCheck: renovate/stability-days
  maxPerDay: 2
  evidence: low
---
kind: MergePolicy
metadata: {name: docs}
spec:
  description: Prose in Markdown files, small changes.
  allowedFiles: ['^.+\.mdx?$']
  maxPatchFiles: 5
  maxModifiedLines: 100
  maxPerDay: 2
  evidence: standard
---
kind: MergePolicy
metadata: {name: observability-rules}
spec:
  description: Alerting and recording rule updates backed by an approved plan and tests.
  allowedFiles: ['^observability/.+\.ya?ml$']
  maxPatchFiles: 3
  maxModifiedLines: 40
  maxPerDay: 2
  requires: [plan, tests, review]
  evidence: standard
```

A binding narrows a catalog policy like any other: `allowedFiles` on a `docs` binding must match as
well as the policy's. A platform that keeps its own object of a catalog name lists it in
`mergePolicies.catalog.exclude`; an unlabelled `MergePolicy` of a catalog name fails the install,
naming it, until it is listed there or deleted.

#### The catalog, worked

Each example uses the repository's defaults: `verifyFor` 30 minutes, `revertWindow` 7 days,
`autoRevert` off. A merge found wrong is reported by reverting it with `factory/revert` inside
the window, by labelling it `factory/wrong` ([at any time](#wrong-call)), or by a follow-up fix the
monitor reads. Each is a wrong call against a policy that merged it alone.

**`docs-links`.** A pull request that changes `[guide](https://example.com/old)` to
`[guide](https://example.com/new)` in `docs/setup.md` holds once a reviewer approved it
([why](#link-moves)). One that also rewords the link text does not: `class_mismatch` (not a
links-only diff).

> **Merges without you when** an agent changes only link targets in Markdown, at most 20 lines.
> **Meaning checked by** the `links-only` shape: every changed line is a link target on the same
> host. **Not checked:** what the new page says. **After the merge** Maku watches main for 30
> minutes and opens a revert on red. **Undo:** `factory/revert` within 7 days.

The record reads `class=docs-links decision=arm:armed files=1/0 lines=2/20 shape=ok … signal=links-only:ok`.
The monitor then reads main's CI on the merge commit: green for 30 minutes is quiet.

**`deps-patch`.** Renovate's `renovate/foo-1.x` branch moving `version: 1.4.2` to `1.4.3` in one
file holds once `renovate/stability-days` passes. A move to `1.5.0` does not: `class_mismatch`.

> **Would merge without you when** `renovate[bot]` moves only a patch version, at most 3 files and
> 10 lines, 2 a day, and `renovate/stability-days` passes. **Meaning checked by** the
> `semver-patch` shape: only a patch version moves. **Not checked:** the release itself; Maku waits
> for its release age. **After the merge** Maku watches main for 30 minutes and opens a revert on
> red. **Undo:** `factory/revert` within 7 days.

In shadow the record reads `decision=shadow:shadow_would_arm … signal=semver-patch:ok`. A maintainer
who merges it unchanged makes it an agreed decision: 5 promote the policy.

**`deps-minor`.** Renovate's `renovate/foo-1.x` branch moving `version: 1.4.2` to `1.5.0` holds in
`shadow` once `renovate/stability-days` passes (`signal=semver-minor:ok`). Because a `live`
`semver-minor` policy requires a [rendered proof]({{< relref "/docs/use/automation/rendered-proof.md" >}})
(`proof: {kind: rendered, allow: versions}`), the shipped catalog policy stays in `shadow` so every
repository collects evidence out of the box; to take minor updates `live`, disable `deps-minor` and
bind a proof-backed policy with `proofCheck` and `proofWorkflow`
([`examples/merge-policies/deps-minor-rendered.yaml`](https://github.com/Smana/maku/blob/main/examples/merge-policies/deps-minor-rendered.yaml)).

**`docs`.** An agent's rewording of two paragraphs in `README.md` (18 lines) holds once a reviewer
approves. Six changed files do not: `patch_too_large`, "6 files changed, limit 5".

> **Would merge without you when** an agent changes Markdown files, at most 5 files and 100 lines,
> 2 a day, and a reviewer approves. **Meaning checked by** nothing: this is prose.

The record reads `… signal=none`: nothing judged the meaning. Twenty agreed decisions promote it.
Once it is live, Maku still [asks a maintainer about one merge in five](#the-audit).

**`observability-rules`.** An agent updating alerting or recording rules under
`observability/alerts/api.yaml` and adding their rule tests (at most 3 files and 40 lines, 2 a day)
holds only when a person approved the plan (`plan`), the tester stage established red-at-base rule
tests that pass on the head (`tests`, requiring `tests.paths` and `merge.contractCheck`), and the
built-in reviewer approved the commit (`review`), recording `signal=contract:ok` (`requires: [plan,
tests, review]`, 20 agreed decisions; see
[`examples/merge-policies/observability-rules.yaml`](https://github.com/Smana/maku/blob/main/examples/merge-policies/observability-rules.yaml)).
Missing `plan`, `tests`, or `review` refuses `required_stage_missing`.

#### Which link moves need a reviewer {#link-moves}

| Under `diffShape: links-only`, a link moves | Without a reviewer in the workflow |
|---|---|
| From one relative target to another inside the repository | Holds |
| From an `https` page to a `web.archive.org` copy of exactly that page | Holds |
| To another page of the same `https` host, and of the same owner on GitHub, GitLab and Bitbucket | `reviewer_verdict_missing` |
| Anywhere else, such as a relative target whose `../` climb above the repository's root | `class_mismatch`, with a reviewer or not |

### Required workflow stages (`spec.requires`)

A `MergePolicy` may declare `requires: [plan, tests, judge, review]` (at most 4 items) to require
stages for tasks touching its paths. Class requirements add stages to whatever workflow a task runs
and never remove one (`quick` under a class requiring `review` runs the reviewer, and so does the
workflow it steps up to). Requirements are
applied at triage for both the predicted class and every class matched by the paths listed in the
issue's `## Files` section, so a required `plan` runs before implementation and waits at the plan
gate for `/factory plan approve` unless `workflow.planGate` is `auto`. Late evaluation still runs
against the scoper's `touches` list before implementation, and against the first pull request diff.
A `review` required only by the diff still runs. A `plan`, `tests` or `judge` required only by the
diff is too late: it is recorded unmet, and the issue and the room say so. `tests` is added at triage or from the scoper's plan only when the
repository configures both `tests.paths` and `merge.contractCheck`; otherwise it is recorded unmet too.

A missing stage stops the policies as follows:

| The policy that requires it | When its other conditions admit the diff |
|---|---|
| Live | The pull request goes to a maintainer with `required_stage_missing`, even when another live policy would merge it |
| In shadow | It holds nothing up. The decision record names it in `considered=` with `required_stage_missing`, and the other policies decide |

The gate counts a required stage only when the stage recorded that it passed
([`status.stages[]`]({{< relref "/docs/reference/task-crd.md" >}})):

| Stage | Passes when |
|---|---|
| `plan` | A person approved the plan, or `workflow.planGate: auto` did. An approved split passes for its parts. `/factory plan skip` never passes |
| `tests` | The factory accepted the tester's contract |
| `judge` | The judge found the work done, on the commit to merge |
| `review` | The built-in reviewer approved the commit to merge |

Anything else is a missing stage, and the hand-off names each stage and what is recorded: a
judge that failed, a judge that passed on an earlier commit, or no result at all. The last run of the judge
and of the reviewer decides: one that ends without a verdict replaces an earlier pass, and so does a verdict
that the factory could not read from the room for 30 minutes.

Two-human sign-off on a pull request is enforced by a GitHub branch ruleset requiring two approvals,
without the merger App on that ruleset's bypass list: `merge.approveToMerge` merges via an ordinary
`mergePullRequest` call, so GitHub refuses the merge until two people have approved. The plan gate's
**Approve** approves the scope before implementation and is not an approval of the pull request.

Every bound and catalog policy also inherits the central guardrails (`MergeGuardrails.WithDefaults`):
when `mergeGuardrails` is unset on the `Factory`, `protectedFiles` starts with `^\.github/`,
`^\.policy\.yml$` and `^CODEOWNERS$`, and `maxPatchFiles`, `maxModifiedLines` and `maxPerDay` default
to `10`, `300` and `5`. A platform can customize them centrally:

<!-- check: central -->
```yaml
workflows:
  plain: {}
  checked: {checks: true}
  adopted-none: {template: none}
mergeGuardrails:
  protectedFiles:                       # the self-modification fence, once instead of per rule
    - '^\.github/'
    - '^\.policy\.yml$'
    - '(^|/)(AGENTS|CLAUDE)\.md$'
    - '^\.(agents|claude)/'
    - '(^|/)(go\.sum|package-lock\.json|pnpm-lock\.yaml|uv\.lock|Cargo\.lock)$'
  maxPatchFiles: 20
  maxModifiedLines: 400
  maxPerDay: 5
  # maxGrantLifetime 90 days is the code's default; a policy's evidence sets its promotion minimum
```

Guardrails cap every bound class, a file's or a `Repository`'s (`config.Resolve`), including a
repository-authoritative file with no central `classes`, and every class the factory's config file
declares, whose caps are lowered with a warning. A policy cap above one is clamped; an
explicit binding value above one is refused alone (`GuardrailMismatch`). An unset `merge.maxPerDay`
inherits the guardrail's daily cap.

| Default | Value |
|---|---|
| Zero-binding `Repository` | Evaluates all five catalog policies in `shadow` |
| Selection | Strictest `live` policy whose conditions hold on the diff |
| Guardrails when unset | `^\.github/`, `^\.policy\.yml$`, `^CODEOWNERS$`; `10` files, `300` lines, `5` per day |
| Promotion minimum | `5` agreed decisions (`evidence: low`) or `20` (`standard`), plus one drill per repository |
| Unreviewed prose (MR12) | A policy with no `diffShape` and no `oracle` requires a reviewer's `approve` |
| Everything else | `no_policy_matched`: a human merges |

## Concepts

![Concepts. mergeGuardrails; policyManagement.stage; Repository.spec.classAuthority; Catalog + platform MergePolicy objects; .github/agent-factory.yaml, factory + optional mergePolicies; Watch, Parse → Validate → resolve each binding; Merge gate, DecideArm / select.go; Decision record, class= considered= policy= dual= grant=; and 3 more](/images/diagrams/docs-reference-merge-policies-concepts.svg)

| Term | Meaning | Code |
|---|---|---|
| Policy | A `MergePolicy` object: one bounded merge rule, named by the object. What it may say is in [policies and bindings](#policies-and-bindings) | `config.PolicySpec` |
| Catalog | The five `MergePolicy` objects (`docs-links`, `deps-patch`, `deps-minor`, `docs`, `observability-rules`) shipped by the `agent-factory` chart and evaluated in `shadow` by every served `Repository` unless bound otherwise | `internal/factory/resources/bindings.go` |
| Binding | One entry of `mergePolicies` (on a `Repository` or in `.github/maku.yaml`): a policy's name, its `mode` (`live`, `shadow`, `disabled`), and this repository's narrowing parameters | `config.Binding` |
| Repository policy | The `mergePolicies` bindings of `.github/maku.yaml` on the default branch. A file with `factory:` alone is the ownership fence and binds no policy | `internal/factory/mergepolicy/policy.go` |
| Central config | `Factory` and config-file settings: `workflows`, `mergeDefaults`, `mergeGuardrails`, `policyManagement.stage`, and per repository `classAuthority`, maintainers, `merge`, `workflow`, `schedules`, budgets | `internal/factory/config/mergepolicy.go` |
| Mode | `live` merges, `shadow` records what it would have done, `disabled` turns a catalog or bound policy off. Always the binding's | `config.Binding.Mode` |
| Author mode | `agents`: the factory's agents App wrote it through a task's runs. `adopt`: another App's pull requests (Renovate), adopted by login and branch prefix | `Class.Author` |
| Conditions | The [fields](#conditions) that must all hold on the diff, plus `protectedFiles`, the paths that refuse | `config.Class` |
| `requiresApproval` | Paths that send an otherwise-arming pull request to a maintainer, even in a `live` policy. A [saved grant](#approval-memory) can let a later one arm | `ApprovalLeaf` |
| `maxPerDay` | The policy's own daily cap, at most the guardrail's (`merge.maxPerDay` caps the repository whole) | `Class.MaxPerDay` |
| Monitor | The [post-merge monitor]({{< relref "/docs/concepts/factory.md#the-post-merge-monitor" >}}) settings, declared on the policy | `config.Monitor` |
| Guardrails | Central bounds: protected paths and mandatory checks every resolved policy gains, caps no policy or binding may exceed | `MergeGuardrails` |
| Snapshot | One read of `.github/maku.yaml`: its sha256, the resolved classes, the error. Each decision binds to it (`policy=<12 hex>`) | `mergepolicy.Snapshot` |

### How a binding resolves

`config.Resolve` turns a policy and one repository's binding of it into the `config.Class` the gate
decides on. Each binding resolves on its own: one that does not drops its policy, never the
`Repository` or the file.

1. The binding names a `MergePolicy` the factory serves (`MissingRef` otherwise; `disabled` drops the
   policy before resolution).
2. The policy's meaning, the binding's mode, each fill-once parameter from where it is set, a
   binding's `allowedFiles` narrowing the policy's, the additive lists unioned and the lower cap
   ([the combination rules](#policies-and-bindings)).
3. The guardrails are applied: their `protectedFiles` and `mandatoryChecks` are appended
   (`mandatoryChecks` become holdout checks, so GitHub Actions must report them); a cap left unset
   inherits the guardrail's; a policy cap above it is clamped, while an explicit binding cap above it
   is refused (`GuardrailMismatch`).
4. The resolved policy must carry `allowedFiles` or a `diffShape` (`Unbounded` otherwise) and pass
   the gate's class rules (`Invalid` otherwise).

### Resolution order

The order the code decides in (`DecideArm` in `internal/factory/reconciler/arm.go`, the selection in
`select.go`, each policy's own rows in `judge`). The first row that refuses names the reason.

![Resolution order. Pull request, exact head; Fixed base, leak scan, required CI, contract, ownership fence, policy-bot, factory/hold; human / escalate / wait; Author mode, agents login, or adopted login + branch;, a maintainer's approval; human; arm: maintainer_approved; Findings, or adopted?; Its one class, as below; Evidence, verdict, reported head, trailer; and 33 more](/images/diagrams/docs-reference-merge-policies-resolution-order.svg)

### Selection from the diff

| Rule | Detail |
|---|---|
| Candidates | Every policy the repository evaluates in `live` or `shadow`, the catalog's included, except adopted ones and those with an `oracle`. A task with findings (a schedule's probe) or an adopted pull request is decided on its one class instead |
| A policy holds | Every condition it declares holds on the diff. A policy with no `diffShape` and no `oracle` also needs a reviewer's approve: without a reviewer in the workflow it refuses `reviewer_verdict_missing` (MR12). So does a `links-only` policy when a link moves to another page of an external host: see [which link moves need a reviewer](#link-moves) |
| Strictest | A `diffShape` first; then the lower `maxModifiedLines`; then the lower `maxPatchFiles` (0, no cap, sorts last in both); then the name |
| No fall-through | When the strictest live policy that holds is paused or at its `maxPerDay`, a human merges: a looser policy never takes over. A policy whose conditions refuse the diff does not hold, paused or not |
| Shadow | Each shadow policy that holds records its own line (`shadow_would_arm` or `shadow_would_require_approval`) with its own `resolved=`, whether or not a live policy merged, so each earns its own promotion evidence |
| Pending | A pending holdout waits only when its policy would decide: stricter than every policy of its tier that holds. A live policy waits up to `merge.awaitingCIFor`; a shadow one up to 30 minutes after the required checks are green, then it is listed in `considered=` as `holdout_pending`, the pull request goes on without it and gives it no evidence |
| No match | `no_policy_matched`; the record's `considered=` names each policy's refusal |

| Rule | Detail |
|---|---|
| The diff | No policy decides on a diff the gate has not read. Once the rows before the policies hold, the diff is read, then every candidate is judged on it, a paused, capped or waiting one included. A diff that cannot be read whole (`patch_too_large`, `diff_unreadable`) names no policy |
| The approval subset | Applies to a policy's own arm or shadow, never to a maintainer's approval, which is already a human's. It is decided as soon as the policy's conditions hold, before its reviewer's verdict, its required stages, its breaker and its caps, and while one of its checks is pending: a live policy that could not merge anyway still sends the paths it guards to a maintainer, and no other policy merges them |
| Deny | `protectedFiles` is the second condition checked, after `allowedFiles`: a file both outside the allow list and protected reports `file_not_allowed`. Either way a human merges |
| Built-in shape | `docs-links` is held to `diffShape: links-only` when it declares none, and may declare no other. `links-only` reads `.md` files only; any other changed path, `.mdx` included, refuses `class_mismatch` even when `allowedFiles` admits it |
| What `links-only` compares | Both versions of the page, parsed as GitHub parses them. Every byte outside a link, image or definition target must be the same, and so must the rendered page. A target is read with its entities and escapes decoded. A target may move only when both its old and its new form are plain: ASCII letters, digits, `-._~/%#?=&+`, one level of `( )`, and `:` in `https://` alone. A relative target may not hold a `//`, a `www.` or an HTML attribute such as `href=`; a target that starts its own line, or whose link touches a bare URL, may not move. Changed pages that are too costly to parse also refuse `class_mismatch`: about 1 MB in all, before and after together, or one block of about 40 KB with no blank line. Front matter, HTML, code, `<https://…>` links and Hugo's `relref` shortcode are text: changing one refuses `class_mismatch` |

### description

A policy's `description` says, in one plain sentence, what the policy is for: "Fixes a broken link in
the docs, and nothing else." It is optional plain text of at most **280** characters, set on the
`MergePolicy` (`spec.description`) or on a class of the central config; a binding has none. **The
gate never reads it**: two policies that differ only in their description decide every pull request
alike. A policy's [page under **Repositories**]({{< relref "/docs/reference/web-ui-settings.md#settings" >}}) shows it.

### Shadow and live

A shadow policy runs every row a live one does and records `shadow_would_arm` (or
`shadow_would_require_approval`) with the head it judged; a maintainer merges. Those records are the
[promotion evidence](#promotion-shadow-to-live): only `shadow_would_arm` decisions merged unchanged
at their head count. Grants are never consulted in shadow.

Repository-file authority and the legacy rollout stages are documented in [upgrading]({{< relref "/docs/operate/upgrading.md#repository-file-authority" >}}).

## Reference

### Field tiers

| Tier | Policy fields | Binding fields |
|---|---|---|
| Essential | `allowedFiles`, `maxPatchFiles`, `maxModifiedLines`, `maxPerDay`, `evidence`, `description` | `name`, `mode` (`live`, `shadow`, `disabled`) |
| Shape and checks | `diffShape`, `modifyOnly`, `protectedFiles`, `holdoutChecks`, `releaseAgeCheck`, `monitor` | the same lists, added to the policy's; the three caps, lowered |
| Expert | `oracle`, `companionFiles`, `requiredLabel`, `author.adopt`, `requiresApproval` | `oracleWorkflow`, the fill-once fields |

### The eight check names {#the-seven-check-names}

Maku reads eight check-name fields across repository merge settings, central guardrails and merge
policies:

| Field | Where set | Reported by | When read and what happens |
|---|---|---|---|
| `requiredChecks` | `Repository.spec.merge`, `Factory.spec.mergeDefaults` | GitHub Actions check run on the PR head: another App's check or a commit status never counts | Fixed base before any policy runs: pending waits; cancelled re-runs up to `merge.checkReruns`; red starts a fix run up to `merge.fixRuns`, then hands off `ci_red` |
| `verifyChecks` | `Repository.spec.merge`, `Factory.spec.mergeDefaults` | Main-branch push CI on the merge commit | Watched after an auto-merge for `merge.verifyFor`: green ends `Done`; red reverts the merge (`main_red`) |
| `leakScanCheck` | `Repository.spec.merge`, `Factory.spec.mergeDefaults` | Secret scanner check run (must also appear in `requiredChecks` and `verifyChecks`) | First check in the fixed base and post-merge verification: red escalates immediately (`secret_scan_red`) with no fix run |
| `contractCheck` | `Repository.spec.merge`, `Factory.spec.mergeDefaults` | Test-contract job (must not appear in `requiredChecks`; required when `workflow.testFirst` is set) | Fixed base on tasks that carry a test contract (reports only on other tasks): pending waits, red triggers a fix run |
| `mandatoryChecks` | `Factory.spec.mergeGuardrails` | GitHub Actions check run (`SUCCESS`) | Appended centrally to every bound policy's `holdoutChecks` during resolution |
| `holdoutChecks` | `MergePolicy.spec`, `Binding` | GitHub Actions check run (`SUCCESS`) on the PR head | Policy condition on the head (its workflow file is a gate path): missing or running waits `holdout_pending`; red, skipped, neutral or non-Actions refuses `holdout_red` |
| `proof.check` | `MergePolicy.spec`, or `proofCheck` on the `Binding` | GitHub Actions check run (`SUCCESS`) of the workflow file the proof names, with its `maku-proof` artifact | Policy condition on an adopted PR head: missing or running waits `proof_pending`; red, or a run from another workflow, event or branch, refuses `proof_red`; the report refuses `proof_fields`, `proof_unseen` or `proof_unreadable` |
| `releaseAgeCheck` | `MergePolicy.spec` (`author.adopt` only) | Commit status posted by an adopted login (for example `renovate/stability-days`) | Policy condition on an adopted PR head: pending waits `release_age_pending`; failure or another author refuses `release_age_red` |

### `.github/maku.yaml`

Parsed strictly (`mergepolicy.Parse`): unknown keys, duplicate keys, a key in another case
(`Mode:`) and a key at the wrong layer are each an error. Then `mergepolicy.Validate` checks it
against the central config.

| Key | Type | Default | Constraint |
|---|---|---|---|
| `factory` | string | required | A factory name (DNS label). Must equal the config's `factory`. Maku never edits it |
| `mergePolicies` | list of [bindings](#a-binding) | absent: fence only | Each item binds a `MergePolicy` the factory serves, by name, at most once. Names: lowercase letters, digits, `-`, at most 40, starting and ending alphanumeric (`review` is refused) |

A file with a `classes` key is refused whole (`ErrClassesRemoved`). Under central authority,
`maku policy export` writes the `Repository`'s bindings; under repository authority the `Repository`
binds nothing, and `.github/maku.yaml` holds the bindings.

Rules a file that sets `mergePolicies` must meet:

| Rule | Error | Fix |
|---|---|---|
| `mode` is `live`, `shadow` or `disabled` (`"off"` and `review` are refused) | `binding docs-links: mode "off" is not live, shadow or disabled` | Use `disabled` for a catalog policy, or delete the binding |

An unknown key names where it is, the key meant when it is close or another tool's name for it, and
every key valid there:

```
mergepolicy: mergePolicies[2]: key "maxFiles" is not a field (did you mean "maxPatchFiles"?); keys are matched exactly, in their documented case: one of allowedFiles, …
```

| Bound | Value |
|---|---|
| File size | 256 KiB |
| Bindings | 32 |
| Patterns per list | 64 |
| Patterns in the file | 256 |
| Pattern length | 512 bytes |
| `requiresApproval` entries per binding | 16 |

#### A binding

The file's `mergePolicies` is the same list as a `Repository`'s `spec.mergePolicies` ([factory
resources](#factory-resources)): it names a `MergePolicy` of the factory's namespace and supplies the
mode (`live`, `shadow` or `disabled`) and this repository's parameters (`allowedFiles`,
`companionFiles`, `requiredLabel`, `oracleWorkflow`, `holdoutChecks`, `protectedFiles`,
`requiresApproval`, `maxPatchFiles`, `maxModifiedLines`, `maxPerDay`). Each binding resolves on its
own: one that does not resolve drops its policy, never the file, and a file that does not parse
pauses auto-merge (`policy_invalid`). The guardrails cap every binding.

<!-- check: repository -->
```yaml
factory: aws-0
mergePolicies:
  - {name: docs-links, mode: live, holdoutChecks: ['Check the documentation links 🔗']}
  - {name: docs,       mode: disabled}
  - name: alert-rules
    mode: shadow
    allowedFiles: ['^observability/.+\.ya?ml$']
    requiresApproval: [{changedFiles: ['^observability/base/']}]
```

#### Conditions

What a resolved policy may require, set on the policy, the binding, or both as [the combination
rules](#policies-and-bindings) allow. An empty value is refused rather than read as absent.

| Field | Meaning and unit | Default and who sets it | Refusal reason | Example |
|---|---|---|---|---|
| `allowedFiles` | Regular expressions for paths that may change, each anchored `^…$` | Unset: unbounded unless a `diffShape` bounds it; policy and/or binding | `file_not_allowed`; admission also rejects an unanchored pattern | `['^website/content/.+\.md$']` |
| `maxPatchFiles` | Changed file count, integer ≥ 0 (`0` means no cap) | Guardrail default 10; policy or binding may lower | `patch_too_large`; an explicit binding raise is `OverPolicy` | `5` |
| `maxModifiedLines` | Additions plus deletions, integer ≥ 0 | Guardrail default 300; policy or binding may lower | `patch_too_large` | `100` |
| `maxPerDay` | Automatic merges per UTC day, integer ≥ 0 | Guardrail default 5, also an unset repository `merge.maxPerDay`; policy or binding may lower | `auto_merge_cap` | `2` |
| `merge.paused` | Operator pause for all automatic policy decisions: `{reason}` | Unset; `Repository.spec.merge` or central merge defaults. A maintainer's approve-to-merge still works | `paused`; alerts after 24 hours | `{reason: Incident freeze}` |
| `merge.autoRevert` | Merge the factory's green revert only at the head GitHub created | `false`; `Repository.spec.merge` or central merge defaults. No `revert` policy needed | Revert waits for a maintainer on a missing or moved head | `true` |
| `evidence` | Agreed decisions before promotion: `low` 5, `standard` 20 | `standard`; policy only, `low` needs `diffShape` or `oracle` | Admission: `evidence: low needs diffShape or oracle` | `standard` |
| `description` | Plain sentence for settings and `kubectl get`, ≤ 280 characters | Empty; policy only, never read by the gate | None | `Fixes broken links in docs` |
| `diffShape` | Mechanical diff shape: `links-only`, `semver-patch`, `semver-minor`, `added-entry` | Unset; policy only (`docs-links` is `links-only` built in) | `class_mismatch`; `Unsupported value` at admission | `links-only` |
| `proof` | Rendered manifests before and after: `{kind: rendered, check, workflow, allow: none \| versions}`; a binding may supply `proofCheck` and `proofWorkflow` ([how]({{< relref "/docs/use/automation/rendered-proof.md" >}})) | No proof; policy and binding, needs `semver-patch` or `semver-minor` | `proof_red`, `proof_unreadable`, `proof_unseen`, `proof_fields`; waits `proof_pending` | `{kind: rendered, allow: versions}` |
| `modifyOnly` | Forbid add/delete/rename/copy/mode change | `false`; policy only | `file_added_or_deleted` | `true` |
| `protectedFiles` | Unanchored regular expressions for paths that always refuse | Central guardrails add `^\.github/`, `^\.policy\.yml$`, `^CODEOWNERS$`; policy and binding add more | `file_protected` | `['^docs/superpowers/']` |
| `holdoutChecks` | GitHub Actions check names that must return `SUCCESS` | `mergeGuardrails.mandatoryChecks` plus policy/binding additions | `holdout_red`; waits `holdout_pending` | `['Check the documentation links 🔗']` |
| `releaseAgeCheck` | Commit status proving an adopted release has aged | Unset; policy only, needs `author.adopt` | `release_age_red`; waits `release_age_pending` | `renovate/stability-days` |
| `monitor` | Post-merge checks: `{verification, oracleRuns, flux, followUpWindow}` | No monitor; policy only, `flux` uses `Repository.spec.merge.fluxSource` | Post-merge revert or regression; missing source is `MissingParameter` | `{followUpWindow: 168h}` |
| `oracle` | Detector findings and cap: `{probe: dead-links, maxFindings: 1..16}`; binding supplies `oracleWorkflow` | No oracle; policy and binding | `oracle_finding_open`, `oracle_unrequested` | `{probe: dead-links, maxFindings: 2}` |
| `companionFiles` | Anchored paths an `added-entry` PR may append to | Empty; policy or binding, needs `added-entry` | `class_mismatch` | `['^index\.md$']` |
| `requiredLabel` | Label an adopted PR must carry from an adopted login | Empty; policy or binding, needs `author.adopt` | `label_missing`, `label_not_adopted` | `ready-to-merge` |
| `author.adopt` | External authors and branches adopted instead of the agents App: `{logins, branches}` | Agents App; policy only | `not_adopted_author`, `branch_not_allowed` | `{logins: ['renovate[bot]'], branches: ['^renovate/']}` |
| `requiresApproval[].changedFiles` | Unanchored paths that still need a maintainer, even when live | Empty; policy and binding union | `approval_required`; `shadow_would_require_approval` in shadow | `[{changedFiles: ['^docs/architecture/']}]` |

#### Names from other tools

The parser refuses another tool's name for a binding key and suggests the key meant. The ones it
recognizes:

| You may know | Tool | Here |
|---|---|---|
| `only_changed_files`, `paths` | policy-bot, Mergify | `allowedFiles` |
| `no_changed_files`, `protectedPaths`, `denyFiles` | policy-bot | `protectedFiles` |
| `modified_lines`, `maxLines`, `maxChangedLines` | policy-bot | `maxModifiedLines` |
| `files_count`, `maxFiles`, `maxChangedFiles` | Mergify | `maxPatchFiles` |
| `check-success`, `checks`, `requiredChecks` | Mergify, GitHub | `holdoutChecks` |
| `label`, `labels`, `requiredLabels` | Mergify | `requiredLabel` |
| `has_workflow_result` | policy-bot | `holdoutChecks` (no suggestion: write it) |

A suggestion is matched case-insensitively; a key within two edits of a valid one (`allowedFile`) is
suggested too.

### Central config

All three blocks live at the top level of the factory's config (or `Factory.spec`).

| Key | Type | Default | Constraint |
|---|---|---|---|
| `workflows.<name>` | `{template, tier, checks, loop, escalation, effort, models, description}` | the shipped `quick`, `standard`, `careful`, `none` | Name like a policy name. `template`: `solo`, `pair`, `investigate` or `none`; `tier`: a tier; `loop`: `off` or a `loops` row; `escalation`: `{outOfBudget, notConverged}`, each a workflow; `checks`: on unless `false`, and only for a public repository that declares them in `.github/agent-checks.yaml`; `effort` and `models` map non-implementer roles to `low`/`medium`/`high` and a model alias (internal runs: tier aliases only); `none` takes no other key; `description` ≤ 120 bytes |
| `mergeGuardrails.protectedFiles` | list of regexp | `^\.github/`, `^\.policy\.yml$`, `^CODEOWNERS$`, always first | Appended to every bound policy's `protectedFiles` |
| `mergeGuardrails.mandatoryChecks` | list of check names | none | Appended to every bound policy's `holdoutChecks` |
| `mergeGuardrails.maxPatchFiles`, `maxModifiedLines`, `maxPerDay` | int | 0, read as `10`, `300` and `5` | A policy cap above it is clamped; an explicit binding cap above it is `GuardrailMismatch`; one without it inherits it |
| `mergeGuardrails.auditEvery` | int | 0, read as `5` | `2` to `10`: a live prose policy [asks a maintainer](#the-audit) about one merge in that many. No value turns it off |
| `mergeGuardrails.maxGrantLifetime` | duration | 0, read as `2160h` (90 days) | `0` to `8760h`. Every lookup expires a grant older than this since its creation or last renewal |
| `policyManagement.stage` | `read` \| `simulate` \| `manage` | `manage` | See [the stages]({{< relref "/docs/operate/upgrading.md#repository-file-authority" >}}) |
| `policyManagement.operators` | list of GitHub logins | none: no exception can be approved | Read by the broker |
| `repositories[].classAuthority` | `central` \| `repository` | `central` | `repository` needs `policyManagement.stage: manage` and no central `classes` or `mergePolicies` |

The broker reads `policyManagement` (`stage` and `operators`) and `human.approvalMemory` (bool,
default `false`) from its own config.

A policy selects no workflow: a task's workflow comes from a maintainer's `workflow:<name>` label, its
source or the `Repository`'s `workflow.default` ([how the workflow is chosen]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}})).
Workflow fields (`harness`, `harnessAllowed`, `escalation`, `checks`, `testFirst`), `mode: "off"`,
and the `review` policy were removed from `MergePolicy` and bindings
([upgrading]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}})).

<!-- check: central -->
```yaml
workflows:
  plain: {}
  checked: {checks: true}
  adopted-none: {template: none}
mergeGuardrails:
  protectedFiles: ['^\.github/', '^\.policy\.yml$']
  mandatoryChecks: ['Security scanning 🔒']
  maxPatchFiles: 20
  maxModifiedLines: 400
  maxPerDay: 5
  maxGrantLifetime: 720h
policyManagement:
  stage: simulate
```

A fuller example of the three blocks. The repository files on this page are validated against the
central block in [Start here](#start-here) instead (see [how](#how-this-pages-examples-are-checked)).

## Worked examples

**1. Restrict `docs` to the site and take it live.** *Need:* ANR wants prose fixes under
`website/content/` merged, and nothing under `docs/superpowers/`.

```yaml
# Repository ai-native-ref
mergePolicies:
  - {name: docs, mode: shadow, allowedFiles: ['^website/content/.+\.md$'], maxModifiedLines: 60}
```

The binding's `allowedFiles` is a second filter: a path must match the policy's list and the
binding's, so a binding can only narrow (MR3). *Shadow shows:*
`class=docs decision=shadow:shadow_would_arm files=2/5 lines=31/60`. *Promotion:* at 20 agreed
decisions the repository's page proposes the one-line change `mode: live`; a maintainer merges it.

**2. Create `alert-rules` around a test contract.** *Need:* threshold tweaks in alert YAML, with
something that checks what each tweak means. Nothing in the diff says whether a new threshold is
the intended one, so a shape cannot; a test written from an approved plan can.

```yaml
kind: MergePolicy
metadata: {name: alert-rules}
spec:
  description: Alert rule changes whose intent a test states.
  allowedFiles: ['^observability/.+\.ya?ml$']
  modifyOnly: true
  maxPatchFiles: 3
  maxModifiedLines: 40
  requires: [plan, tests]          # a plan you approve, then tests written before the change
  monitor: {verification: {within: 2h}, followUpWindow: 2h}
---
# Repository cloud-native-ref
mergePolicies:
  - {name: alert-rules, mode: shadow}
```

*The plan* says "fire `HighErrorRate` above 5 % for 10 minutes", and a maintainer approves it. *The
tester* writes that as a rule test (`promtool test rules` over the `VMRule`'s groups) before any
change: red at the base, since the rule still says 10 %. *The implementer* changes the threshold;
the [contract check]({{< relref "/docs/concepts/factory.md#the-tester-stage" >}}) proves the test red at the base and green at the
head, and the implementer cannot touch it. A change that raises the threshold out of reach fails
the test. The record reads `class=alert-rules decision=shadow:shadow_would_arm … signal=contract:ok`.

> **Would merge after you approve the plan, without a review of the diff, when** an agent changes
> YAML under `observability/`, at most 3 files and 40 lines, and a reviewer approves. **Meaning
> checked by** the test contract: red before the change, green after. **Not checked:** behaviour
> the plan did not name. **After the merge** Maku watches main for 30 minutes and opens a revert on
> red; waits 2 hours for RunLore's verdict; reads follow-up fixes for 2 hours. **Undo:**
> `factory/revert` within 7 days.

With `requires: [plan]` alone, the same pull request records `signal=none` and the page says
"Meaning checked by nothing". A task that ran without a contract records `signal=none` too, and in
`considered=` the others show why they did not hold (`alert-rules:file_added_or_deleted`).
*Promotion:* `standard`, 20 agreed decisions. RunLore's verdict stays as supporting evidence: an
alert silenced by a raised threshold also resolves, so `resolved` is never a signal.

**3. Create `dead-links` with an oracle.** *Need:* a daily scan lists dead links; the fix must
remove exactly those and touch nothing else.

```yaml
kind: MergePolicy
metadata: {name: dead-links}
spec:
  description: Fixes for the dead links the scan reported.
  diffShape: links-only
  modifyOnly: true
  maxModifiedLines: 20
  oracle: {probe: dead-links, maxFindings: 10}
  monitor: {oracleRuns: 2, followUpWindow: 168h}
  maxPerDay: 1
  evidence: low
---
# Repository
routines:
  - {name: dead-links, mode: pr, cron: "0 7 * * *", oracleClass: dead-links}   # the catalog Routine
mergePolicies:
  - {name: dead-links, mode: shadow, allowedFiles: ['^(docs|website/content)/.+\.md$'], oracleWorkflow: dead-links.yaml}
```

*Shadow shows* `oracle=ok` only when every finding is gone from the head. *Promotion:* 5 decisions,
about five weeks at one finding a week instead of five months.

## Recipes

Start every new binding in `shadow`. On a `Repository` object you bind only exceptions; a
repository-authoritative `.github/maku.yaml` lists only the policies it wants to override.
Every resolved policy must be bounded by `allowedFiles` or `diffShape` (`Unbounded` otherwise).

### Export a repository's bindings to `.github/maku.yaml`

Before cutting a repository over to `classAuthority: repository`, `.github/maku.yaml` should
match what the factory serves so divergence reads `0`. `export` writes the repository's
[bindings](#factory-resources) as the file's `mergePolicies`, and `check` verifies equivalence:

```bash
maku policy export --config factory.yaml --manifests resources.yaml --repository Smana/cloud-native-ref > .github/maku.yaml
maku policy check  --config factory.yaml --manifests resources.yaml --repository Smana/cloud-native-ref .github/maku.yaml
# equivalent
```

A repository whose classes are still the config file's is refused (`the repository's classes are
the config file's, and the file binds central policies: migrate the repository first`): convert it
first with [`maku config migrate --from`](#factory-resources).

### Documentation with approval-gated architecture paths

<!-- check: none -->
```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: MergePolicy
metadata: {name: docs-broad, namespace: agent-system}
spec:
  description: Prose changes to the documentation, within a size bound.
  maxPatchFiles: 10
  maxModifiedLines: 200
  maxPerDay: 2
  monitor: {followUpWindow: 168h}
```

<!-- check: repository -->
```yaml
factory: aws-0
mergePolicies:
  - {name: docs-links, mode: live, holdoutChecks: ['Check the documentation links 🔗']}
  - name: docs-broad
    mode: shadow
    allowedFiles: ['^docs/.+\.md$', '^README\.md$']
    holdoutChecks: ['Check the documentation links 🔗']
    protectedFiles: ['^docs/superpowers/', '^docs/specs/', '^docs/security/']
    requiresApproval: [{changedFiles: ['^docs/architecture/']}]
```

Because `docs-broad` has no `diffShape` and no `oracle`, the gate also requires an approving
reviewer verdict (`reviewer_verdict_missing` otherwise, MR12).

### Dependency updates

An adopted policy: Renovate's pull requests, with no agent run (`none` workflow).

<!-- check: none -->
```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: MergePolicy
metadata: {name: deps-patch, namespace: agent-system}
spec:
  description: Renovate's patch bumps, once the release has aged.
  author: {adopt: {logins: ['renovate[bot]'], branches: ['^renovate/']}}
  modifyOnly: true
  maxPatchFiles: 3
  maxModifiedLines: 10
  diffShape: semver-patch
  releaseAgeCheck: renovate/stability-days
  maxPerDay: 2
  evidence: low
  monitor:
    followUpWindow: 168h
    flux: {within: 1h}    # the source is the Repository's merge.fluxSource
```

<!-- check: repository -->
```yaml
factory: aws-0
mergePolicies:
  - {name: docs-links, mode: live, holdoutChecks: ['Check the documentation links 🔗']}
  - name: deps-patch
    mode: shadow
    allowedFiles: ['^(apps|flux|infrastructure)/.+\.ya?ml$']
    protectedFiles: ['^infrastructure/base/crossplane/configuration-core/']
```

Minor updates ship in the catalog as `deps-minor`: the same author, `diffShape: semver-minor`,
`modifyOnly`, the same file/line caps, `maxPerDay: 2`, `evidence: low`, and release age. A binding in
`mode: live` is refused until the policy declares a
[rendered proof]({{< relref "/docs/use/automation/rendered-proof.md" >}}) (`proof: {kind: rendered,
allow: versions}`): without one `deps-minor` collects shadow evidence and never merges (to go `live`,
disable `deps-minor` and bind a proof-backed policy such as
[`examples/merge-policies/deps-minor-rendered.yaml`](https://github.com/Smana/maku/blob/main/examples/merge-policies/deps-minor-rendered.yaml)).
`deps-patch` needs one to go `live` too, where the `Repository` sets `merge.fluxSource`.

<!-- check: repository -->
```yaml
factory: aws-0
mergePolicies:
  - {name: docs-links, mode: disabled}
  - {name: deps-minor, mode: shadow, allowedFiles: ['^(apps|flux|infrastructure)/.+\.ya?ml$']}
```

See [adopted classes]({{< relref "/docs/concepts/factory.md#adopted-classes" >}}) for how adoption reads commits and pushes.

### Generated files

<!-- check: none -->
```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: MergePolicy
metadata: {name: generated-files, namespace: agent-system}
spec:
  description: Regenerated files, compared byte for byte by a holdout.
  modifyOnly: true
```

<!-- check: repository -->
```yaml
factory: aws-0
mergePolicies:
  - {name: docs-links, mode: live, holdoutChecks: ['Check the documentation links 🔗']}
  - name: generated-files
    mode: shadow
    allowedFiles: ['^gen/.+$']
    holdoutChecks: ['Regenerate and compare']
```

The holdout is a gate-path GitHub Actions workflow that regenerates `gen/` from the head and fails on
any byte of difference; Maku reads its result and never runs repository code.

### Two documentation scopes as separate policies

Two shapes of documentation change are two policies, each bound on its own, with its own evidence,
promotion and daily cap:

<!-- check: none -->
```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: MergePolicy
metadata: {name: docs-small, namespace: agent-system}
spec:
  modifyOnly: true
  maxModifiedLines: 40
  protectedFiles: ['^docs/(superpowers|specs)/']
  maxPerDay: 2
---
apiVersion: maku.ogenki.io/v1alpha1
kind: MergePolicy
metadata: {name: website-small, namespace: agent-system}
spec:
  modifyOnly: true
  maxModifiedLines: 20
  protectedFiles: ['^docs/(superpowers|specs)/']
  maxPerDay: 2
```

<!-- check: repository -->
```yaml
factory: aws-0
mergePolicies:
  - {name: docs-links, mode: live, holdoutChecks: ['Check the documentation links 🔗']}
  - {name: docs-small,    mode: shadow, allowedFiles: ['^docs/.+\.md$']}
  - {name: website-small, mode: shadow, allowedFiles: ['^website/content/.+\.md$']}
```

When a pull request touches only `website/content/guide.md` within 20 lines and both policies are
`live`, `website-small` wins [selection](#selection-from-the-diff) because its `maxModifiedLines`
(`20`) is stricter than `docs-small`'s (`40`).

### Tightening and relaxing

`maku policy diff` proves a change structural, policy by policy (`mergepolicy.Structural`), on the
resolved classes. A tightening is bounded on every row by the old policy: fewer allowed paths, more
denied ones, a wider approval subset, lower caps, more evidence, more required stages, a lower mode.
Anything else, including a rewritten pattern, is a relaxation. Only the `description` is not compared.

| Change to the `docs-broad` binding above | Verdict | Why, as printed |
|---|---|---|
| `maxModifiedLines: 100`, `protectedFiles` adds `'^docs/runbooks/'` | `tightening` | |
| `allowedFiles` gains `'^docs/.+\.svg$'` | `relaxation` | `allowedFiles broadened or rewritten` |
| The policy's `requires` loses `tests`, or its `evidence` goes from `standard` to `low` | `relaxation` | `requires narrowed`, `evidence lowered` |
| A new binding | `relaxation` | `the class is new` (a new binding in `mode: disabled` is a tightening) |
| A removed binding | `tightening` | |

On a cut-over repository, a relaxation of a policy that is `live` in the new file runs that policy
in shadow, logs `repository merge policy relaxed: the class runs in shadow` with the why, sets
`maku_factory_policy_demoted` to `1`, and writes `servedMode: shadow`, `reason: relaxed`, and
`demotedHash` to `Repository.status.classes[]`. Restarts reload that state so a demotion survives
restarts. It lifts only on a file whose version is no looser than the one last served live
(`liveClass` in the same status). A binding raised from `shadow` to `live` in the file has none, and
neither has a file read for the first time: only a promotion takes it live. A promotion pull request the
factory opened, merged unchanged by a maintainer, lifts it ([promotion on a repository that keeps its own file]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}})).

### Moving a repository to its own file (`classAuthority: repository`)

1. `policyManagement.stage` at `simulate` or `manage`, the exported `.github/maku.yaml`
   merged, divergence `0`, and a week without `unexplained` dual evaluations.
2. One central pull request switching the repository to `classAuthority: repository` and removing its
   central bindings:

<!-- check: central -->
```yaml
policyManagement: {stage: manage}
repositories:
  - name: Smana/cloud-native-ref
    maintainers: [Smana]
    triggerLabel: factory/ready
    classAuthority: repository
    # merge, checks and routines stay as they were; classes is removed
```

A repository served from a `Repository` object sets `classAuthority: repository` there instead,
and drops its `mergePolicies`: the file then holds the bindings
(`classAuthority repository: the repository's file holds the bindings (MP15)`).

3. Reverting that pull request is the rollback. No tool writes a repository file back to central
   objects, so a binding changed in `.github/maku.yaml` after cutover is carried back by
   hand.

## Workflows

### Validate a binding file: `maku policy diff`

To validate a new or changed `.github/maku.yaml`, use `diff`, never `check`. `diff` parses
both files strictly, resolves each binding against the policies `--manifests` serves and the central
guardrails, and names each policy's structural change. Pass the same file twice to validate one file
alone. It requires `policyManagement.stage` at `simulate` or `manage`.

```bash
maku policy diff --config factory.yaml --manifests resources.yaml --repository owner/name old.yaml new.yaml
```

It prints `CLASS CHANGE WHY` per policy: `unchanged`, `tightening`, or `relaxation` with why.

### Migration only: `maku policy check`

```bash
maku policy check --config factory.yaml --manifests resources.yaml --repository owner/name .github/maku.yaml
```

`check` means **equivalent to the central policies**, not "valid". It parses and validates as `diff`
does, then prints `equivalent` or each difference (`docs-broad: only in the repository`). Use it for
the export before a cutover, and in a repository's CI while the central config still decides.

### Fixture replay: `maku policy simulate`

```bash
maku policy simulate --config factory.yaml --repository owner/name new.yaml \
  internal/factory/reconciler/testdata/conformance/*.json
```

A **fixture replay**, not an impact preview: it replays Maku's conformance fixtures (version 2) under
the central policies and under the file's policies with the gate's own evaluator, and prints
`CENTRAL`, `REPOSITORY` and the change (`unchanged`, `newly_auto_merged`, `newly_blocked`,
`newly_approval_required`, `changed`). It requires `policyManagement.stage` at `simulate` or
`manage`.

The fixtures are recorded under the test config in `internal/factory/reconciler/simulate_test.go`,
for `dead-links` and `docs`. Under any other config a row prints `(the fixture recorded another
central decision)`: read a replay as proof that the evaluator is the gate's, not as a preview of your
repository's pull requests.

### Recorded-diff backtest

`maku policy backtest new.yaml --repository owner/name --since 30d` replays the newest recorded
per-policy decisions under an edited file, with the same evaluator the gate uses. The policy and
binding editors offer the same replay against the last 30 days. Each row links to a real pull
request and shows its before and after. Only changed and unknown rows print; the counts include
unchanged decisions too. A warning names a rule that matched none.

A backtest reconstructs the diff from the merge commit's first parent and the judged head, and
reuses the recorded checks and fixed-base evidence. If those immutable references or the diff are
unavailable, the row is `unknown`, never `unchanged`. Oracle decisions are also `unknown` because
their original finding snapshots are not in the decision record. The replay writes nothing.

### The policies pages {#the-policies-pages}

<span id="the-settings-pages"></span>

With `policyManagement.stage: manage` (factory and broker), `/policies/<owner>/<name>`
shows a repository's policies and evidence, and `/policies/policies/<name>` shows one
policy (legacy `/settings/merge-policies*` bookmarks redirect); see [the web UI]({{< relref "/docs/reference/web-ui-settings.md#settings" >}}) for permissions. Editors write
nothing: each answers with the manifest or file edit to commit. Promotion is the one exception,
below, and opens a pull request without merging it.

| Repository | Where its bindings are edited | **Check** answers |
|---|---|---|
| Bound, `central` authority | The **Bindings editor**: each binding's mode and parameters, the policy's meaning read-only | The `Repository` manifest, `repository-<name>.yaml`, each binding resolved or refused with its reason: commit it where the platform's GitOps applies it |
| `repository` authority | `.github/maku.yaml`, by pull request: the page shows each policy's file binding and no editor | Nothing on the page: [`maku policy diff`](#validate-a-binding-file-maku-policy-diff) checks the file. It touches `.github/`, so a human merges it |
| Not migrated (its classes are the config file's) | Nowhere: the page says "Not migrated yet: `maku config migrate` prints its Repository." | — |

A policy's page shows its definition and its consumers. Its editor checks a changed spec
(`POST /api/policy/policies/<name>/preview`): the `mergepolicy-<name>.yaml` to commit and each
consumer's change, live consumers first.

### Promotion: shadow to live

![Promotion: shadow to live. Maintainer; /policies or maku; Broker; Factory; GitHub; Maintainer to /policies or maku: Promote to live; /policies or maku to Broker: POST /api/policy/promotions; Broker to Factory: GET /v1/policy/evidence (caller's token); Factory to GitHub: 180 days of the policy's pull requests; Factory to Broker: clean, bad, drill, proposal; and 6 more](/images/diagrams/docs-reference-merge-policies-promotion-shadow-to-live.svg)

A policy needs enough agreed decisions since its last wrong call, and one passed rollback drill:

| Blocker | Clears when |
|---|---|
| `below_minimum` | The policy has its minimum of agreed decisions, merged after its last wrong call: `5` at `evidence: low`, `20` at `standard` (the default) |
| `no_drill` | A `factory/drill` revert of one of the repository's pull requests merged: the drill is per repository, so one clears it for every policy |
| `history_unread` | Maku can read who changed the pull requests it names, and what each said when it merged. A maintainer edits the text on GitHub and saves it. One with more than 100 label changes, or 2,000 comments, blocks until 180 days after its merge. So does a comment of the factory that somebody else edited, when GitHub no longer has what the factory wrote. If Maku's question on it is gone, it blocks until 180 days after its merge, unless you label it `factory/wrong` |
| `Unchecked` | The policy has a correctness signal, or admits [prose only](#the-audit). No count and no exception clears it |

A binding the factory would refuse once `live` is blocked too (`live_refused`), with the reason: a
`semver-patch` policy without a [rendered proof]({{< relref "/docs/use/automation/rendered-proof.md" >}})
where `merge.fluxSource` is set, for example.

| What happened to the commit the policy would have merged | Counts as |
|---|---|
| A maintainer merged it, or approved it before Maku or a bot merged it | **Agreed** |
| Its merge was reverted later, by Maku or with GitHub's **Revert** button | A **wrong call**, from when the revert merged. A drill is none |
| The policy merged it alone, and the merge broke the main branch or needed a follow-up fix | A **wrong call**, from the monitor's verdict, the regression label or the fix's merge |
| A person or a bot merged it, and the merge broke the main branch or needed a follow-up fix | No wrong call. A maintainer's merge stays agreed: revert it to say the policy was wrong |
| A maintainer [reported it](#wrong-call) with `factory/wrong`, or answered [the audit](#the-audit) by changing or closing it | A **wrong call**: a report from when `factory/wrong` was put on, an audit's answer from when the pull request ended |
| A maintainer requested changes on it, [an audited one](#the-audit) aside | A **wrong call**, from when they asked. A later approval does not erase it, and merging that same commit is then no agreement. Dismissing the review erases it, when a maintainer does it |
| Another commit was merged, or the pull request was closed | Nothing: both are shown |
| Maku merged it alone, under another policy | Nothing, unless that merge was reverted or reported wrong |

An approval given before the gate's first decision counts too: Maku judges each shadow policy in the
same pass as the merge, for the record only. The merge waits for none of them, so a policy whose own
check is still running leaves no record. Nor does any when a live policy keeps a changed path for a
maintainer, since no policy could have merged it.

**A wrong call restarts the count**, whatever version of the policy made it. Only decisions merged after
it count, and no exception is needed to recover. A merge the policy made alone while it was live follows
the same rule, at once: `followUpWindow` delays only the outcome figures. Reverting or reporting a merge older than 180
days restarts nothing: Maku no longer reads that merge.

**Only a maintainer or the merger App adds, removes or excuses a wrong call.** The maintainer must be
listed for the repository and still have write access to it. A `factory/` label anyone
else adds or removes changes nothing, nor does a review they dismiss. When they edit a revert's text after
its merge, Maku reads the text as it was at the merge. A changed title hides no revert.

Shadow evidence is keyed by `class=<policy>` in the gate's decision marker, so agreed decisions
recorded under earlier label-chosen decisions and under diff-chosen decisions count together with no
migration. A decision counts while the policy is no looser than the version it was made under
(`resolved=`); `Repository.status.classes[].versions` keeps up to 10, the newest, and the page says how many
agreed decisions an unknown version hides. Only a served `shadow` policy is promotable, or a demoted one on a repository that keeps
its own file. The factory re-reads the GitOps file and changes only its `mode: shadow` line to
`mode: live`; the pull request body carries the agreed count, the wrong call it restarted from, the
drill and the pull requests counted. `Factory.spec.gitops` names the repository, path and base branch. A
`requested` record resumes after a failed open; a second request is refused once the PR is open.
There are no **Merged** or **Abandon** buttons: served live closes the record `merged`, and an
unmerged close closes it `abandoned`, allowing another request.

Where the bindings live decides what **Promote to live** opens:

| Bindings | What promotion opens | What takes the policy live |
|---|---|---|
| The `Repository` (central authority) | A pull request on the GitOps repository (`Factory.spec.gitops`), `factory/promote-<owner>-<repository>-<policy>-<base sha7>`: the policy's open one when there is one, a new one after a closed one. The `gh pr create` command when `gitops` is unset | Flux applying the merged manifest |
| The repository's `.github/maku.yaml` (`classAuthority: repository`) | A pull request on the repository itself, `factory/promote-<policy>-<base sha7>`, as the writer App; never a command | The factory recognising the merge |

On a repository that keeps its own file, a demoted policy is promotable too: its pull request
changes only the comment on its `mode: live` line. The factory decides on the file its fence last
read, records the commit as an intent on `Repository.status.promotions`, and lifts the demotion only
after verifying the merge on GitHub
([the facts it checks]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}})).
A refused request is answered in words. The broker answers `promotion_open` itself, before it calls
the factory. Either one answers `evidence_pending`. The broker forwards the factory's other refusals
with the factory's status:

| Refusal | Why | Next step |
|---|---|---|
| `policy_moving` | The file on the default branch is not the one the factory last read, or the evidence was read against an older file than the one the factory now serves (the factory asks for a fresh evidence read) | Retry after the factory's next read, within five minutes; for an evidence read, retry in a minute |
| `no_write_connection` | Neither the merger App nor the factory App can write to the repository | Connect a merger App and set its login (`merge.mergerLogin`), or connect the factory App |
| `promotion_open` (the broker) | The broker holds an open promotion record for the policy | Merge or close its pull request |
| `evidence_pending` | The policy's evidence, or its proposal, is still being read from GitHub | Wait for it, then retry |
| `promotion_superseded` | Another request or the factory moved the promotion on while this one opened it, or the branch's pull request is closed or was pushed to | Read the policy's promotion with `maku policy explain`, then promote again once none is open |
| `promotion_branch_exists` | A branch of that name is left on the repository | Delete it, then promote again |
| `no_repository_object` | No `Repository` object records the promotion | Serve the repository from a `Repository` |
| `requester_too_long` | Your principal is longer than the 64 characters a promotion records | Promote from an account with a shorter principal |
| `promotion_unavailable` | The factory could not be reached, or refused for a reason that is not about the promotion | Retry later; if it persists, check the factory's logs and its connection to the broker |
| `not_eligible` | A blocker holds: fewer agreed decisions than the minimum since the last wrong call, or no rollback drill; the refusal lists each | The blocker's next step, as `maku policy explain` prints it |
| `not_promotable` | The policy is neither served `shadow` nor demoted on a repository that keeps its own file | Read the policy with `maku policy explain` |

With `gitops` unset, the response instead carries the one-line proposal and its `gh pr create`
command; the maintainer opens the PR manually. `maku policy promote POLICY --repository owner/name`
uses the same flow. For the first rollback drill, choose a merged PR of the repository and run
`maku policy drill owner/name#PR`, as one of the repository's listed `maintainers`: the merger App
opens a revert labelled `factory/drill`, and a maintainer reviews and merges that too. Any merged pull request of the repository qualifies,
whoever merged it.

Below the minimum, a maintainer may request an exception (a lower minimum and a justification of 20
to 2,000 characters); one of `policyManagement.operators` approves or refuses it once. An approved
exception lasts 14 days; a missing drill still blocks.

### Live prose is audited {#the-audit}

Nothing checks what a change to prose means. So a live policy that admits only prose asks a maintainer
about one merge in five before it makes it (`mergeGuardrails.auditEvery`). A policy with a
[correctness signal]({{< relref "/docs/use/automation/merge-policies.md#what-checks-the-meaning" >}}) is
never audited.

**Prose** means that every path the policy can admit ends in `.md`, `.mdx`, `.rst` or `.adoc`. `.txt` does
not count: `requirements.txt` is configuration. A policy that admits configuration or code nothing checks
stays in shadow, even with `mode: live`.

The pull request Maku asks about has passed the whole gate. It waits as `audit_sample`, labelled
`factory/audit:<policy>`, with a comment that asks a maintainer to merge it unchanged if they agree.

```mermaid
flowchart TB
  A["A question is due:<br/>Maku asks a maintainer"] --> B{"What happens to<br/>that pull request?"}
  B -->|"a maintainer merges it unchanged"| C["Agreed"]
  B -->|"a maintainer closes it,<br/>or merges it changed"| D["Wrong call"]
  B -->|"a bot or somebody else ends it"| E["No answer:<br/>Maku asks again later"]
  B -->|"it stays open"| F["The policy merges up to<br/>four more, then waits"]
  F -.->|"the question stays open"| B
```

Only a maintainer answers: somebody listed for the repository who can write to it. With `merge.approveToMerge`, on
a pull request Maku's agents opened, their approval of the commit Maku asked about merges it too, and is an
agreement.

| What happens to the pull request | Counts as |
|---|---|
| A maintainer merges it unchanged | An agreed decision |
| Its change differs when a maintainer merges it, whoever changed it and however little | A **wrong call** |
| A maintainer closes it, for any reason: a duplicate too | A **wrong call**. If it was not one, [take the report back](#wrong-call) |
| A bot or somebody else closes or merges it, or `maku cancel --discard` closes it | No answer: Maku asks again, on a later pull request |
| It stays open | No answer yet. There is no deadline, and Maku never closes it for its age |

A request for changes is not an answer: what is merged or closed in the end is.

With the default rate, Maku merges four, asks about the fifth, and merges four more while it waits. Then
every pull request the policy would merge waits as `audit_pending`. So at most eight merge between two
answers. A pull request that a maintainer approves merges as usual, audit or not. Maku reminds you after 48
quiet hours, on a pull request its agents opened.

**After the answer.** Maku decides a waiting pull request again by itself only when all of these hold.
Otherwise, merge or close it yourself.

- `merge.approveToMerge` is on.
- No maintainer has reviewed or commented on it since it began to wait.
- Its branch has not moved, if Maku's agents opened it.

**An updated branch.** When the branch is updated or rebased with the same changes, wait for Maku to ask
again, then merge by hand: that is an agreement. An approval may not merge that commit, and a merge before Maku
asks again is no answer. When Maku's own rebase had to resolve a conflict, the change is no longer the
one it asked about: merging it counts as a wrong call.

Taking the label `factory/audit:<policy>` off answers nothing. A maintainer can also put that label on a pull
request by hand, to keep it for a person. Taking it off then does not send the pull request back to Maku: merge or
close it yourself. Editing one of Maku's comments changes no
answer: Maku reads what it wrote itself. If GitHub no longer has what it wrote, a merge is no answer.
Deleting Maku's question answers nothing either: if the pull request is then merged, the policy
[blocks promotion](#promotion-shadow-to-live) as `history_unread`, until you label it `factory/wrong`. A question posted more than
ten minutes after its label blocks as well.

The [correctness-signals design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-26-merge-policy-correctness-signals-design.md)
also describes sensitive kinds, and late fixes offered as candidates. The gate enforces neither yet.

### Report a wrong call {#wrong-call}

You can call a merge wrong at any time after it. Label the merged pull request `factory/wrong`, or give
the reason too:

```bash
maku policy wrong owner/name#398 --reason "It documents a flag that was removed."
```

The command labels the pull request, then posts the reason as a comment: at most 300 characters. If only
the comment fails, the call still counts, and running the command again posts it. Maku says the call once
on the pull request, and once on the control issue when one of the repository's current policies made or
judged the merge.

| Question | Answer |
|---|---|
| Who may report? | A maintainer listed for the repository who can write to it. Maku removes anybody else's label |
| What does it change? | If the policy would have merged it, its promotion count restarts. It can also [pause the policy]({{< relref "/docs/operate/merge-policies.md#wrong-calls" >}}) |
| What if the merge is old? | More than 180 days after the merge, a report restarts no count |
| How do I take it back? | As a maintainer, remove the label |
| What if somebody else removes it? | Maku normally puts it back within the hour. A removal that stands for two hours ends the call, whoever made it |

The label also works on an audited pull request that was closed. The command takes one only while it still
carries the `factory/audit:` label of a policy the repository has: otherwise, label it on GitHub. On one that is still open, Maku removes the
label and says to wait for the merge.

### Approval memory

For a pull request a live policy's `requiresApproval` subset sent to a maintainer
(`approval_required`), `/policies/approval-memory` offers two choices:

| Choice | Effect |
|---|---|
| Merge once | Approve the head on GitHub: the approved-merge path merges that head only and saves nothing |
| **Save rule** | Saves a grant and **merges nothing**: this pull request stays waiting for a human, and a maintainer still merges it (approve its head with `merge.approveToMerge`, or merge it by hand), because an `approval_required` hand-off never returns to the gate by itself. The grant covers later pull requests. **Preview rule** first shows the exact predicate, the future pull requests it would match, what stays outside it, its expiry and how to revoke it |

The form takes the repository, policy, pull request, the record's `policy=` or `resolved=` hash and
the caught files (`?repository=&class=&pr=&policy=&file=…`). A link with the first three is enough: the
page reads the hash and the files from the pull request's decision. Each caught file becomes an exact
pattern. A grant matches a later pull request when it is `active`, of the same repository and policy,
bound to the policy in force, unexpired, every caught file matches one of its patterns, and its
optional diff shape (`links-only`, `semver-patch`, `semver-minor`) holds. The lowest id wins.

A grant never bypasses the fixed base, the policy's conditions and deny, the breaker, the caps, a
policy in shadow or disabled, a policy change, or its expiry.

![Approval memory. active; suspended; expired; revoked; disabled; active to suspended: lookup under another policy hash; suspended to active: reconfirm (maintainer); active to expired: past expiry or maxGrantLifetime; expired to active: renew (maintainer); active to active: renew, used; active to revoked: revoke (maintainer or admin); active to disabled: a merge it authorized reverted](/images/diagrams/docs-reference-merge-policies-approval-memory.svg)

| Action | Who | Note |
|---|---|---|
| Create, renew, reconfirm | A maintainer (GitHub write) | Lifetime 1–365 days, 90 by default, cut at each lookup by `maxGrantLifetime`. Reconfirm rebinds to the hash the suspension was found under |
| Revoke | Any maintainer, or an admin | Immediate and final |
| Export | Any reader | `GET /api/approval-memory/export?repository=` as YAML |

The factory reads grants immediately before the decision and again before the merge call, never
from a cache; a failed lookup authorizes nothing. The decision record names the grant
(`grant=<id>:<version>`).

## Operating it

### Metrics

Definitions are in [operations]({{< relref "/docs/operate/factory.md#factory-metrics" >}}); this is what to watch per stage.

| `stage` | Query | Expected |
|---|---|---|
| `read`, `simulate`, `manage` | `max by (repository) (maku_factory_policy_central_divergence)` | `0` |
| `read`, `simulate`, `manage` | `sum by (repository, reason) (increase(maku_factory_policy_load_errors_total[1h]))` | No series |
| `simulate`, `manage` | `sum by (repository, agreement) (increase(maku_factory_policy_dual_decisions_total[1d]))` | No `unexplained`; `explained` only while divergence > 0; no `no_policy` once the file is read |
| `manage` (`repository` authority) | `sum by (repository, class, change) (increase(maku_factory_policy_changes_total[1d]))` | `relaxation` only with a pull request you meant |
| `manage` (grants) | `maku_factory_approval_grants_active`, `increase(maku_factory_approval_grant_events_total{event="disabled"}[1d])` | `disabled` `0` |
| `manage` (promotions) | `increase(maku_rooms_policy_changes_total[7d])` | Each eligible automatic promotion reaches `promotion_pr_opened`, then `promotion_merged` when served live or `promotion_abandoned` when closed unmerged; a no-GitOps request begins at `promotion_requested` |
| All | `sum by (class, reason) (increase(maku_factory_merge_decisions_total{reason=~"policy_.*\|approval_required"}[1h]))` | `policy_*` `0` |

The chart ships `MakuFactoryPolicyDemoted` (demoted for 15 minutes), `MakuFactoryPolicyDivergence`
(central divergence or unexplained dual decisions for 1 hour), and `MakuFactoryShadowDisagreement`
(shadow `changed` or `reverted` tally increased in the last day). Add host rules for an invalid or
unreadable policy and a disabled grant.

### Reading a decision

`/policies/<owner>/<name>/decisions/<pr>` renders each record the factory wrote on
the pull request in the gate's order: fixed base, author mode, policy conditions, requires approval,
grant, breaker and caps, verdict. The stage that refused is named; later stages are not reached. The
record's fields are in [the factory]({{< relref "/docs/concepts/factory.md#the-merge-gate" >}}):

```
<!-- agent-factory-decision head=<sha> class=docs-broad decision=human:approval_required files=2/10 lines=14/200 … policy=3f2a9c1e0b7d -->
```

| Field | Use |
|---|---|
| `policy=` | The snapshot decided under (cut over), or compared (dual). Match it against `sha256sum .github/maku.yaml` at the commit |
| `dual=` | `agree`, `explained`, `unread`, `unexplained`, `no_policy`. With anything but `agree` the factory logs `merge decision under the repository policy` with both decisions |
| `grant=` | The grant and version that let it arm |
| `policygen=` | The generation of the bound policy's `MergePolicy` the decision used, [below](#factory-resources). Absent for a class the config file declares |
| `repogen=` | Only for a bound policy: the generation of the `Repository` that holds the binding (its mode and parameters) |
| `considered=` | Each candidate policy that did not hold, as `<policy>:<reason>`, comma-separated. Each shadow policy that held has a record line of its own after the decision's |
| `resolved=` | The first 12 hex digits of the resolved policy's hash: the policy's definition and this repository's binding together, mode excluded. It is what an approval grant binds to, so the approval-memory form prefills from it; an edit to another policy leaves it, and its grants, unchanged |

The guardrails and workflows in force are the pod's config, bound by its checksum, not per record.
`policy_unavailable` and `policy_invalid` decisions map to no stage on the timeline.

### Reasons

The gate's policy-related reasons. Every other reason is in [the factory]({{< relref "/docs/concepts/factory.md#when-the-factory-waits-for-you" >}}).

<!-- reasons:table:start -->
| Reason | Means | Next step |
|---|---|---|
| `held` | a maintainer put this pull request on hold (factory/hold) | a maintainer removes the `factory/hold` label, and the gate decides again |
| `policy_unavailable` | the repository's merge policy could not be read recently, so auto-merge waits | nothing at first: the factory reads it again; if it lasts, run `maku repo check owner/name` |
| `policy_invalid` | the repository's merge policy is invalid, so auto-merge is paused | fix the policy file (`maku repo lint`), then a maintainer merges it by hand; where `approveToMerge` is on, approving an agent's pull request merges it |
| `approval_required` | it changes a file its policy asks a maintainer to approve | a maintainer reads the files that need approval and merges it by hand; where `approveToMerge` is on, approving an agent's pull request merges it |
| `shadow_would_require_approval` | a shadow policy would merge, except a path needs a maintainer approval | a maintainer reads the files that need approval and merges it by hand; this does not count as an agreed decision |
| `shadow_would_arm` | it would auto-merge, and the merge gate is in shadow | merge it unchanged if you agree, which counts toward promotion; request changes if you do not |
| `no_policy_matched` | no merge policy of the repository holds on this diff: a maintainer reviews and merges it | a maintainer reviews it and merges it by hand; where `approveToMerge` is on, approving an agent's pull request merges it |
| `reviewer_verdict_missing` | no reviewer read this change, and the checks of its policy do not judge it | a maintainer reviews it and merges it by hand; where `approveToMerge` is on, approving an agent's pull request merges it |
| `file_not_allowed` | it changes a file outside its policy's allowed files | a maintainer reviews it and merges it by hand; where `approveToMerge` is on, approving an agent's pull request merges it |
| `file_protected` | it changes a file its policy protects | a maintainer with the ruleset bypass reviews it and merges it by hand |
| `file_added_or_deleted` | it changes a file in a way other than editing its content (an add, delete, rename, copy or mode change), which its policy does not allow | a maintainer reviews it and merges it by hand; where `approveToMerge` is on, approving an agent's pull request merges it |
| `patch_too_large` | it changes more files or lines than its policy allows | a maintainer reviews it and merges it by hand; where `approveToMerge` is on, approving an agent's pull request merges it |
| `class_mismatch` | the diff is not the class the triage predicted | a maintainer reviews it and merges it by hand; where `approveToMerge` is on, approving an agent's pull request merges it |
| `holdout_red` | a holdout check its policy requires did not succeed (failed, cancelled, neutral, skipped, or not posted by GitHub Actions), or its checks could not all be read | run the failed check again, then a maintainer merges it by hand; where `approveToMerge` is on, approving an agent's pull request merges it |
| `holdout_pending` | a holdout check has not passed yet | nothing to do: the task goes on when the holdout checks report |
| `proof_fields` | the rendered manifests change more than the policy allows | a maintainer reviews the change and merges it by hand |
| `proof_unseen` | the version of a source moved and the rendered manifests do not show what is behind it | a maintainer reviews the change and merges it by hand |
| `proof_red` | the check that renders the manifests did not succeed or did not come from the policy's workflow, a pull_request event and the pull request's branch, or the pull request changes that workflow | a maintainer reads the workflow run and merges it by hand, or a new commit is judged (3 times at most); re-running the job on this commit is not enough |
| `proof_unreadable` | the report of the rendered manifests is missing, expired, truncated or about another commit | a maintainer reads the workflow run and merges it by hand, or a new commit is judged (3 times at most); re-running the job on this commit is not enough |
| `proof_pending` | the check that renders the manifests has not passed yet | nothing to do: the task goes on when the check reports |
| `release_age_red` | the release age check failed, or was not posted by the adopted login | a maintainer merges it by hand once the release is old enough, or the bot's next push brings it back to the gate |
| `release_age_pending` | the release age check has not passed yet | nothing to do: the task goes on when the release age check passes |
| `label_missing` | it does not carry the label its policy requires | a maintainer reviews it and merges it by hand |
| `label_not_adopted` | its required label was not applied by a login the policy adopts | a maintainer reviews it and merges it by hand |
| `approval_stale` | a maintainer's approval is of an older head: approve the current one | a maintainer approves the current head |
| `head_unreported` | the task's implementer never reported its current head in the room: no handoff of its runs names that commit | a maintainer reviews the current head and merges it by hand |
| `changes_requested` | a reviewer requested changes, and the factory does not merge over them | the agent revises after a Request changes review; to merge it as it stands, the reviewer approves; if that merges nothing, a maintainer merges it by hand |
| `policy_pending` | the merge policy is not ready | a maintainer reviews it and merges it by hand; where `approveToMerge` is on, approving an agent's pull request merges it |
| `policy_absent` | the merge policy has not evaluated the pull request | get policy-bot to pass this head, or a maintainer merges it by hand; an adopted pull request also needs a new head |
| `gate_path` | it touches a gate path, so an agent can never merge it | a maintainer with the ruleset bypass reviews it and merges it by hand; an approval does not merge it |
| `class_paused` | auto-merge under this policy is paused after a revert, a follow-up fix or a regression in its recent merges | a maintainer reviews and merges it; merges without a revert lift the pause |
| `auto_merge_cap` | today's auto-merge cap is reached | a maintainer merges it by hand; where `approveToMerge` is on, an agent's pull request also merges on approval or after midnight UTC |
| `audit_sample` | its policy would have merged it, and Maku asks a maintainer about one in a few | a maintainer merges it unchanged if they agree; changing it first, or closing it, records a wrong call |
| `audit_pending` | its policy waits for a maintainer's answer on an earlier pull request it asked about | a maintainer answers the open pull requests labelled `factory/audit:` and this policy's name, or merges this one by hand |
| `unchecked_change` | it changes a file that is not prose, and nothing checks what the change means | a maintainer reviews it and merges it by hand; where `approveToMerge` is on, approving an agent's pull request merges it |
| `skill_path` | it changes a skill under .agents/skills/, which only a maintainer on the default branch may do | a maintainer with the ruleset bypass reviews it and merges it by hand; an approval does not merge it |
| `skill_security` | the skill security scan found a high-severity issue or could not run at this head; a maintainer who has read it overrides with /factory skill-override <head> <reason> | read the scan comment, then override with /factory skill-override <head> <reason> or push a fix |
<!-- reasons:table:end -->

Other policy vocabularies:

| Where | Values |
|---|---|
| `maku_factory_policy_load_errors_total{reason}` | `invalid`, counted at every read; `unreadable`, `stale`, counted per gate pass of a cut-over repository. A binding over a guardrail is refused alone (`GuardrailMismatch`), never the file |
| `policy diff` | `unchanged`, `tightening`, `relaxation` |
| Promotion blockers | `below_minimum`, `no_drill`, `history_unread`, `live_refused`, `Unchecked`; `bad_outcome` only as the reason of a `vetoed` promotion |
| Settings API refusals | `not_a_maintainer`, `not_an_operator`, `no_such_class`, `not_promotable`, `evidence_pending`, `not_eligible`, `exception_unusable`, `minimum_not_below`, `justification_length`, `bad_state`, `records_unavailable` |
| Grant API refusals | `bad_predicate`, `repository_permission`, `grant_state` (status or version moved: reload), `grants_unavailable` |

## Rollback

Every rollback is a pull request: to the repository's `Repository` (or `.github/maku.yaml`)
for a policy, or to the central `Factory` / config for a stage.

### A policy

| To | Do | Takes effect |
|---|---|---|
| Hold one pull request immediately | Apply the `factory/hold` label on GitHub (MR10), or request changes on it | Next gate pass (at once) |
| Demote a live policy to shadow | Set its binding's `mode: shadow` (or `mode: disabled` to turn it off) in the `Repository` or `.github/maku.yaml` | Once Flux applies the `Repository`, or on the next fence read within 5 minutes |
| Undo a promotion | Revert the promotion's pull request | As above |
| Stop one saved grant | **Revoke** it on `/policies/approval-memory` | At once, for good |
| Undo a bad file on a cut-over repository | Revert it on the default branch. Meanwhile an invalid file already pauses auto-merge (`policy_invalid`); human merges continue | On the next read |

A relaxation needs no rollback to be safe: a cut-over repository runs a relaxed live policy in
shadow until an edit restores the version last served live; a restart keeps the demotion.

### A stage

| To roll back | Set | Effect |
|---|---|---|
| Repository authority (`classAuthority: repository`) | Revert the cutover pull request (restore `Repository.spec.mergePolicies` and drop `classAuthority: repository`), before lowering `stage` below `manage` | Central `Repository` bindings decide again |
| Policy pages, promotions and grant lookups | `policyManagement.stage: simulate` on the factory and broker (and `human.approvalMemory: false` on the broker) | `/policies/*` and `/v1/policy/*` return `404` (`/system` remains available); grants stay in the database unused |
| Simulation and dual evaluation | `policyManagement.stage: read` | `maku policy diff` and `simulate` refuse; decision records omit `policy=` and `dual=` |

## Troubleshooting

**`maku policy check` says `not equivalent` for a file I just wrote.** `check` means "equivalent to
central", not "valid": a new policy is `only in the repository`. Validate it with
`maku policy validate`.

**`the classes shape was removed in this release`.** The file uses the removed `classes:` map: write
`mergePolicies` bindings instead, with `maku policy export` once the factory serves the repository
from a `Repository` ([upgrading]({{< relref "/docs/operate/upgrading.md#the-per-repository-merge-policy-removed-v0480" >}})).

**A policy has unknown field `harness` or `mode "off"`.** These were removed: workflow
fields from `MergePolicy`, replaced binding `mode: "off"` with `mode: disabled` (or
deleting the binding), and replaced the six `policyManagement` switches with `stage`. Run
`maku config migrate` or consult [merge policies removals]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}}).

**A policy I bound is missing.** Its binding did not resolve and dropped that policy alone.
`maku policy check` prints `<policy>: refused, <reason>: …`, and a `Repository`'s `BindingsValid`
condition names it; the reasons are in [policies and bindings](#policies-and-bindings).

**`maxPatchFiles 30 is over the guardrail's 20`.** A binding may only lower a guardrail cap
(`GuardrailMismatch`). Leave the key out to inherit it.

**`allowedFiles "docs/.+" must start with ^ and end with $`.** Anchor allow lists. Protected and
approval patterns are unanchored on purpose: `'^docs/specs/'` covers the directory.

**`key "Mode" is not a field (did you mean "mode"?)`.** Keys are case-exact. The message starts
with where the key is (`mergePolicies[2]:`) and lists every key valid there.

**`considered=docs:reviewer_verdict_missing`.** `docs` has no `diffShape` and no `oracle`, so MR12
requires a reviewer's `approve`, and the task ran a workflow without a reviewer (such as `quick`).
Run with `standard` or `careful`, or merge by hand.

**The divergence gauge stays at 1 after I fixed the file.** It updates on the next valid read, up to
five minutes later. After a failed read or a removed file it keeps the last compared value until the
factory restarts; read it with the load-error counter.

**`dual=unread`.** The repository's decision needed the diff and the central decision did not read
it. Expected on a pull request the central policy never diff-checks; it is not a disagreement.

**A cut-over repository stopped auto-merging.** `policy_unavailable` (reads failing) or
`policy_invalid` (the file) in the decision; `maku_factory_policy_load_errors_total` names which.
Human merges still work.

**A live policy went to shadow on its own.** A merged change was a relaxation; the log line
`repository merge policy relaxed` and `Repository.status.classes[]` (`reason: relaxed`,
`demotedHash`) say why. Restarts keep it in shadow. An edit that restores the version last served
live, or a tighter one, lifts the demotion. If you meant the relaxation, promote it: its pull request annotates the `mode: live` line,
and the verified merge serves it live ([promotion on a repository that keeps its own file]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}})).

**A merged promotion was not recognised.** Read `status.promotions[].state` on the `Repository`:
`open` waits for the factory's next read, and every other state says why the policy stays in shadow
([states]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}})). The log names
the outcome: `repository merge policy promotion not recognized`.

**My grant stopped matching.** `suspended`: the policy changed, reconfirm it. `expired`: renew it.
`disabled`: its merge was reverted, create a new one if still right. Otherwise the pull request
caught a file the grant's patterns do not cover, or the policy is not live.

**The Repositories (`/policies`) pages are a `404`.** `policyManagement.stage` is below `manage` on the broker or the
factory, or `factoryURL` is unset on the broker. Approval memory's page also needs
`human.approvalMemory: true`.

**Promote to live answers `not_promotable`.** The policy is not bound/served from a `Repository` or
not in `shadow`.

## Factory resources

The chart ships three kinds in `maku.ogenki.io/v1alpha1`: `Factory`, `Repository` and `MergePolicy`.
The factory reads them on every replica, together with the config file, and a change applies
without a restart. How is in [architecture]({{< relref "/docs/concepts/architecture.md#how-the-factory-reads-its-configuration" >}}).

- **Live:** the catalogue and `repositories`, including each repository's policies and merge rules
  and adding or removing a repository. **Needs a rollout:** the startup switches, among them
  `policyManagement`, `hardening` and `api`. The
  [table]({{< relref "/docs/concepts/architecture.md#live-fields-and-fields-that-need-a-rollout" >}}) lists both.
- **A refused change** keeps the last accepted version while the factory runs. After a restart an
  invalid object is not served, and a factory with nothing to serve waits, unready, until its
  resources are applied.
- **Deleting the only `Repository`** leaves nothing servable: the factory logs `config not servable,
  keeping the current one` and keeps serving the last config until it restarts. A restart then
  waits, not Ready, until a `Repository` is applied again.
- **A repository defined in both** the file and a resource is refused, never merged.
- **Tasks record** `status.configGenerations` for the `Factory`, `Repository` and `MergePolicy` they
  started under. It is a record, not a pin.

### Policies and bindings

A `MergePolicy` is **one policy definition**: its `metadata.name` is the policy name, and its `spec`
declares what changes it admits. A `Repository` evaluates every non-disabled catalog policy in
`shadow` and **binds** its exceptions under `spec.mergePolicies`, each with its `mode` (`live`,
`shadow` or `disabled`) and repository-specific parameters, while holding its merge settings under
`spec.merge`. One definition serves every repository that uses it, so a shared edit is reviewed once.

<!-- check: none -->
```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: MergePolicy
metadata: {name: dead-links, namespace: agent-system}
spec:
  description: Retargets dead external links a detector found, and nothing else.
  modifyOnly: true
  maxModifiedLines: 20
  diffShape: links-only
  protectedFiles: ['^docs/(superpowers|specs)/']
  oracle: {probe: dead-links, maxFindings: 10}               # the workflow file is the repository's
  monitor: {oracleRuns: 2, followUpWindow: 168h}
  maxPerDay: 1
  evidence: low
---
apiVersion: maku.ogenki.io/v1alpha1
kind: Repository
metadata: {name: ai-native-ref, namespace: agent-system}
spec:
  factoryRef: aws-0
  repository: Smana/ai-native-ref
  maintainers: [Smana]
  merge:
    requiredChecks: [validate, lint]
    verifyChecks: [validate, lint]
    leakScanCheck: lint
    mergerLogin: ogenki-agent-merger[bot]
    approveToMerge: true
    breaker: {window: 10, maxReverts: 1}
  mergePolicies:
    - {name: docs-links, mode: shadow, holdoutChecks: [validate]}
    - {name: docs,       mode: disabled}
    - name: dead-links
      mode: shadow
      allowedFiles: ['^(docs|website/content)/.+\.md$']
      holdoutChecks: ['External links 🔗']
      oracleWorkflow: dead-links.yaml
```

Every field has one combination rule:

| Kind | Fields | On the policy | On the binding | Resolved as |
|---|---|---|---|---|
| Meaning | `description`, `author.adopt`, `diffShape`, `modifyOnly`, `oracle.probe`, `oracle.maxFindings`, `releaseAgeCheck`, `monitor`, `evidence` | yes | refused | the policy's |
| Mode | `mode`: `live`, `shadow`, `disabled` | refused | required | the binding's |
| Narrowing | `allowedFiles` | optional | optional | the one that is set; on both, a path must match the policy's list and the binding's (`narrowedFiles` on the resolved class) |
| Fill once | `companionFiles`, `requiredLabel`, `oracleWorkflow`, `proofCheck`, `proofWorkflow` | optional | optional | set in one place; both is `ParameterTwice` |
| Additive | `holdoutChecks`, `protectedFiles`, `requiresApproval` | optional | optional | the union |
| Caps | `maxPatchFiles`, `maxModifiedLines`, `maxPerDay` | optional | optional, at most the policy's | the lower; above the policy is `OverPolicy` |
| Repository fact | the Flux source a monitor watches | — | — | `Repository.spec.merge.fluxSource` |

A binding tightens or fills; it never widens what the policy says. The
[guardrails](#central-config) cap every binding: their paths and checks are added, an unset cap
inherits theirs, a policy cap above theirs is clamped, and an explicit binding cap above theirs is
`GuardrailMismatch`. `docs-links` carries `diffShape: links-only` built in; `review` is not a policy
and is refused on both `MergePolicy` and bindings.

`Factory.spec.mergeDefaults` holds the merge settings most repositories share. A `Repository`
overrides them key by key: a key it sets wins whole (a `breaker` it sets replaces the default's), and
a key it omits is the default's. `Repository.status.merge` shows the result, and
`status.mergeDefaulted` names the keys the `Factory` filled. Set `merge.autoRevert: true` to let the
merger merge a green revert at the exact head GitHub created; the default is off and no `revert`
policy is needed.

### Approval reuse (`merge.approvalReuse`)

Off by default. Requires `merge.approveToMerge: true` and lives in trusted repository config
(`Repository.spec.merge.approvalReuse` or `Factory.spec.mergeDefaults.approvalReuse`). When a
maintainer's approval was bound to head `A`, the gate carries it to a descendant head `B` only when
every deterministic rule holds.

An approval binds to `A` the first time the gate's approval rule reads it as approving `A`: no
maintainer's veto, `A` reported and pushed by the task's runs, the approval given after they ended and two minutes old.
That happens wherever it is given: while CI is red or pending on `A` (so the CI fix run's head can
carry it), when the reviewer asks for changes on `A` (so the revision's head can), or at the merge
call. `status.pullRequest.approval.boundAt` records when.

- `A` is an ancestor of `B` (rebases and force pushes fail closed to `approval_stale`).
- `B` was reported by the task's runs and pushed before those runs ended.
- No path changed in `A..B` is a gate path, steering note, upkeep prompt, run skill, `protectedFiles`
  entry or `requiresApproval` entry.
- Either `sameFiles: true` and every path in `A..B` was already changed in `main..A`, or `B` came
  from a CI-triggered fix run and every path in `A..B` matches a `ciFixPaths` regular expression
  (patterns matching a gate path are refused at load).
- Added plus deleted lines in `A..B` are at most `maxLines` (`1..400`), and carries of this approval
  so far are fewer than `maxPushes` (`1..5`).
- The bound approver's newest review is still `APPROVED`, no maintainer has requested changes, and
  CI, reviewer verdict and policy checks are re-evaluated on `B`.

Any unreadable compare or failed rule falls back to `approval_stale`. A carried approval is narrated
on the pull request and room before the merge pass and recorded as `reuse=<head12>:<rule>` in the
decision marker.

**Each binding resolves and fails on its own.** A policy is accepted when it is valid alone. A
binding that does not resolve drops that policy only: the `Repository` and its other policies keep
serving. While the factory runs, a refused edit can restore the last resolved policy only at the
lower of its old mode and the binding's written mode. `disabled` and `MissingRef` restore nothing;
after a restart no refused binding serves a last resolved policy. A repository's own file in
`mergePolicies` ([above](#a-binding)) resolves the same way.

| Reason | On | Means | Fix |
|---|---|---|---|
| `MissingRef` | a binding | No served policy has its name, or the policy was refused with none served before | Apply or fix the policy |
| `MissingParameter` | a binding | `oracle` without `oracleWorkflow`, `monitor.flux` without `merge.fluxSource`, a `proof` without its check or workflow, or a `live` `semver-patch` binding without a `proof` where `merge.fluxSource` is set | Set it; without a proof, bind it `shadow` |
| `ParameterTwice` | a binding | A fill-once parameter (`companionFiles`, `requiredLabel`, `oracleWorkflow`, `proofCheck`, `proofWorkflow`) set on the policy and the binding | Remove one |
| `OverPolicy` | a binding | A cap above the policy's | Lower it |
| `GuardrailMismatch` | a binding | A cap above `mergeGuardrails` | Lower it |
| `Unchecked` | a binding | Bound `live`, the policy admits configuration or code and nothing checks what a change means. It is served in `shadow`, not dropped | Add a [correctness signal]({{< relref "/docs/use/automation/merge-policies.md#what-checks-the-meaning" >}}), or keep every path to prose |
| `Unbounded` | a binding | Bound `live` or `shadow`, the policy resolved with it has neither `allowedFiles` nor a `diffShape` (`docs-links` has its shape built in) | Set `allowedFiles` on the policy or the binding, or a `diffShape` |
| `AmbiguousAdoption` | a binding | Two adopted bindings of one shape share a login and an overlapping branch prefix; the later in the list is refused and keeps no last policy | Narrow or unbind one |
| `Invalid` | a binding, a policy | The resolved policy, or the policy alone, fails the class rules. One of them: a `live` policy's name has at most 30 characters | The message names the rule |
| `Invalid` | a `Repository` | The message says "this factory serves 20 repositories, its limit". The one whose object is the newest is refused, and the others stay. When a cluster is rebuilt from Git, every object is new, so it can be a repository you added long ago | Remove a repository, or give this one to a second factory |
| `DefinedTwice` | a `Repository` | The config file also defines the repository | Remove it from one of the two |

The per-repository shape (`spec.repositoryRef`, `classes` and `merge` on one `MergePolicy` per
repository) is removed: a forgotten object reads as an empty policy with `CONSUMERS 0`, and `maku
config validate` refuses one ([upgrading]({{< relref "/docs/operate/upgrading.md#the-per-repository-merge-policy-removed-v0480" >}})).

Offline commands prepare the move. `migrate` splits a config file into the `Factory`, each
`Repository` with its bindings, and one `MergePolicy` per non-catalog policy (rewriting any removed
workflow or mode fields into their new homes); `validate` lays manifests over a config file and
refuses what the factory would refuse, one line each:

```bash
maku config migrate --from config.yaml --residual residual.yaml > manifests.yaml
maku config validate --config residual.yaml --base-ref origin/main manifests.yaml   # each changed policy's consumers
```

The residual is the file to deploy. A catalogue key left in the file next to a `Factory` is
ignored, with a warning at every start. When the file comes from a Helm values file, remove the
migrated keys from the values rather than overriding them with `key: null`. The flags are in the
[CLI]({{< relref "/docs/use/interfaces/cli.md" >}}).

### Status

The leader writes each object's `status`; the other replicas never do. It runs every 30 seconds
and after every config sync, lists the three kinds without the cache (a kind whose CRD is not
installed counts as empty) and writes an object only when its status changed. With no object it
reads nothing else, and with none of the three CRDs installed it runs every 5 minutes, and after
every sync.

```bash
kubectl get factory,repository,mergepolicy -n agent-system
```

An example output, with plausible values:

```
NAME                                   ACCEPTED   READY   REPOS   STOPPED   AGE
factory.maku.ogenki.io/aws-0           True       True    2       false     12d

NAME                                     REPO                  FACTORY   POLICIES   LIVE   ACCEPTED   CONNECTED   AGE
repository.maku.ogenki.io/ai-native-ref  Smana/ai-native-ref   aws-0     4          0      True       True        12d

NAME                                   CONSUMERS   CURRENT   LIVE   DESCRIPTION                              AGE
mergepolicy.maku.ogenki.io/dead-links  2           1         0      Retargets dead external links             3d
```

The status and each of its conditions carry one `observedGeneration`: the generation the factory
last looked at, which trails the object's own until it reads the newer one. A condition's
`lastTransitionTime` moves only when its status does. A refused object keeps the last accepted
version in service, and its message says which generation that is. The factory logs one WARN line,
`generation refused`, with the `kind`, `name`, `generation`, `serving` generation and the first
error, the first time it refuses a generation, and one `binding refused` line per refused binding.

| Condition | On | Status and reason |
|---|---|---|
| `Accepted` | all three | `True` `Served`; `Unknown` `Pending` (not looked at yet); `False` with the refusal: `NotThisFactory`, `DefinedTwice`, `MissingRef`, `Invalid`. A `MergePolicy` refused with a generation still serving reads `serving generation 3; generation 4 refused: …` |
| `BindingsValid` | a `Repository` with bindings | `True` `BindingsValid`; `False` `BindingsRefused`, the message naming each refused binding: `refused: dead-links (MissingParameter)` |
| `Ready` | `Repository` | `True` `Ready`; `False` when a generation or any binding is refused, even when a last good class still serves; `Unknown` `Pending` before the first read |
| `Paused` | `Repository` | `True` `OperatorPaused` while `spec.merge.paused` is set, with the operator's reason; `False` `NotPaused` |
| `Connected` | `Repository` | `True` `Healthy`; `False` `Unhealthy` (the GitHub connection), `WiringFailed` (the message is the error), `NotServed`; `Unknown` `NotChecked` (no GitHub call yet) |
| `RepositoryFileValid` | `Repository` | `True` `Valid`, or `FenceOnly` (the file gives only `factory:` and the repository is under central authority, so the central policies decide); `False` `Invalid` (the file does not parse, is in the removed `classes:` shape, or, under repository authority, binds no policy); `Unknown` `PolicyReadOff`, `NotServed`, `NotRead` |
| `InSync` | `Repository` | `True` `InSync`, or `FenceOnly`; `False` `FileInvalid`, or `Diverges` (the message lists up to five differences from the repository's file); `Unknown`, same reasons as above |
| `PrivateCode` | `Repository` | `True` `Public`, `Acknowledged`; `False` `Unacknowledged` (private, internal or unread code without `spec.privateCode.acknowledged`: [private code]({{< relref "/docs/install/_index.md#private-code" >}})); `Unknown` `NotChecked`, `NotServed` |
| `Ready` | `Factory` | `True` `Ready`; `True` `ServingLastGood` (a newer generation was refused and the last accepted one keeps serving: the message reads `serving generation 3; generation 4 refused`, and `Accepted` carries the error); `False` `NotAccepted` (nothing is served), `GitHubDown` (a served repository is unhealthy; one not checked yet is not counted), `SyncFailing` (the last sync failed, or none in 15 minutes) |

A `Repository` reports its `authority` (`central` or `repository`), its resolved `merge` and
`mergeDefaulted`, and one entry per binding in `classes[]`, whichever side holds it: the written `mode`, the `servedMode`
actually in force, `liveClass` (the version last served live, left out past 16 KiB), the `policyGeneration` it serves, `accepted` with `reason` and `message`, and the
last decision as `verdict:reason` with its time. A `MergePolicy` reports its `consumers[]` (each binding `Repository`,
its mode, the generation it serves, whether it resolved and why not), `consumerCount`, `currentCount`
(consumers serving its current generation) and `liveCount`. The last decision is kept in memory and
is best-effort: it is empty after a restart or a leader change, until the next decision. Every
decision marker of a bound policy carries `policygen=<n>`, the generation of its policy, and
`repogen=`, so a decision can be matched to the objects that made it.

[The policies pages](#the-policies-pages) follow the split. A bound repository's page offers its
`repository-<name>.yaml` from the bindings editor, and each policy has its own page with its
consumers and the `mergepolicy-<name>.yaml` its editor checks. A change is a GitOps pull request on
the manifest, which Flux applies, and the factory builds the manifest from the version it serves: a
change it refused is not in it.

Counts and spend are not in the status yet.

## How this page's examples are checked

Every YAML block marked with `<!-- check: central -->` or `<!-- check: repository -->` is parsed and
validated by `internal/app/maku_policy_docs_test.go`, run by `task test`: each central block is laid
over the test config `internal/app/testdata/policy-factory.yaml` and loaded with `config.Parse`; each
repository file is checked with `mergepolicy.Parse` and `mergepolicy.Validate` against that config
with this page's first central block. The test config serves no `MergePolicy`, so this checks a
file's shape and its required bindings, not what each binding resolves to. The `MergePolicy`
manifests, the worked-example fragments and the `.policy.yml` block are not checked by that test.
