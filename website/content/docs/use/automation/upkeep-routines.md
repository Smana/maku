---
title: "Upkeep routines"
weight: 20
description: "Upkeep routines run recurring repository maintenance on a schedule, on a red default branch or on a RunLore finding: broken links, failing Renovate pull requests, documentation or codegen drift, unreachable code, flaky tests, coverage gaps, CI speedups, reachable vulnerabilities, duplicated helpers and knowledge-base gaps."
diataxis: how-to
aliases:
  - /docs/upkeep-routines/
  - /docs/use/upkeep-routines/
  - /docs/guide/upkeep-routines/
---

Upkeep routines run recurring repository maintenance (broken links, failing Renovate pull requests,
documentation or codegen drift, unreachable code, flaky tests, coverage gaps, CI speedups, reachable
vulnerabilities, duplicated helpers, knowledge-base gaps) inside hard spend, open pull-request and
yield bounds.

Every routine stays inert until a repository binds it under `spec.routines[]`. Upkeep never merges on
its own: an automatic merge still needs a `live` [merge policy]({{< relref "/docs/use/automation/merge-policies.md" >}}).

## What starts a run {#triggers}

![What starts a run. cron, schedule; Guardrails, pause, breaker, open PRs, cooldown, upkeep budget; on: defaultBranchRed, named checks red; on: runlore, matching finding; Run now, or maku routine run; Run history; Probe, finds work?; Task in its mode: propose, draft or pr; Guardrails, pause, breaker, open PRs, cooldown, upkeep budget to Run history: skip: reason recorded; and 3 more](/images/diagrams/docs-use-automation-upkeep-routines-what-starts-a-run.svg)

A binding takes a `cron` schedule, up to four `on:` triggers, or both:

```yaml
# Repository acme/platform
routines:
  - name: renovate-red
    mode: draft
    cron: "0 6 * * 1"            # Mondays, 06:00 UTC
  - name: flaky-tests
    mode: pr
    probeWorkflow: ci.yaml
    on:
      - defaultBranchRed: {checks: [test], consecutive: 2}
      - runlore: {alerts: ['^KubePodCrashLooping$'], minConfidence: 0.7}
```

| Trigger | Fires when | Limits |
|---|---|---|
| `cron` | The schedule comes round (UTC) | — |
| `on: defaultBranchRed` | The named checks fail on `consecutive` distinct default-branch heads | `checks`: up to 32, default the repository's `merge.verifyChecks`; `consecutive`: 1 to 3, default 1. A red head the post-merge monitor already handles is skipped (`monitor_owns`): the revert path owns it |
| `on: runlore` | A RunLore finding's alert name matches one of `alerts` (RE2) at `minConfidence` or more | `alerts`: 1 to 8; the first matching binding takes the finding, else RunLore's usual investigation does. The finding can come through either RunLore intake; a binding neither reaches loads with a warning ([Routines]({{< relref "/docs/operate/routines.md" >}})) |
| **Run now** | A maintainer presses it, or runs `maku routine run` | `--mode` overrides the delivery mode for that run |

## How routines stay bounded {#how-routines-stay-bounded}

Every run, scheduled, triggered or manual, passes the same guardrails, and a skipped slot records its
reason in the routine's history.

| Guardrail | Behaviour |
|---|---|
| **Explicit opt-in** | An unbound `Routine` never runs |
| **Upkeep budget** | Charged to `budgets.upkeepDailyUSD`, apart from people's budgets |
| **Open pull requests and cooldown** | Skips while `maxOpenPRs` (1 to 5) are open (`open_cap`) or inside `cooldown` (`cooldown`) |
| **Zero-token probes** | `dead-links`, `renovate-red`, `actions-findings` and `issues` look for work deterministically before any model is called |
| **Delivery modes** | `propose` (a read-only issue), `draft` (a draft pull request), `pr`, or `disabled`. Start low and graduate |
| **Yield breaker** | Pauses the routine after 3 closed or 3 failed runs in a row, or when the merge rate over the last 10 runs (5 at least) falls under 25 %. A maintainer's **Resume** clears it; a changed prompt or skill earns it a trial run (`half_open`), and a merge resets it |
| **Ceilings** | A binding can only tighten the `Routine`'s `maxOpenPRs`, `maxCostUSD`, `cooldown`, `egress` and breaker; widening is refused |

## Starter catalog {#starter-catalog}

The `agent-factory` Helm chart installs 11 starter `Routine` objects in the factory's namespace (`routines.catalog.enabled: true`, labelled `maku.ogenki.io/catalog`):

| Routine | Probe | Workflow | Default ceilings | Requires |
|---|---|---|---|---|
| `dead-links` | `dead-links` | `quick` | 1 open PR · $1/run · 24h | `oracleClass` |
| `renovate-red` | `renovate-red` | `standard` | 1 open PR · $2/run · 24h | — |
| `doc-drift` | `none` | `standard` | 1 open PR · $2/run · 24h | — |
| `dead-code` | `actions-findings` | `standard` | 1 open PR · $2/run · 24h | `probeWorkflow` |
| `flaky-tests` | `actions-findings` | `standard` | 1 open PR · $2/run · 24h | `probeWorkflow` |
| `dup-unifier` | `none` | `standard` | 1 open PR · $2/run · 24h | — |
| `kb-gaps` | `issues` | `standard` | 1 open PR · $2/run · 24h | — |
| `ci-optimize` | `actions-findings` | `standard` | 1 open PR · $1.50/run · 168h | `probeWorkflow` |
| `tests-coverage-gaps` | `actions-findings` | `standard` | 1 open PR · $2/run · 24h | `probeWorkflow` |
| `codegen-drift` | `actions-findings` | `quick` | 1 open PR · $1/run · 24h | `probeWorkflow` |
| `vuln-triage` | `actions-findings` | `standard` | 1 open PR · $2/run · 24h | `probeWorkflow` |

Bind `ci-optimize` in `mode: propose`: it runs as a read-only triager that opens a proposal issue, because agents never hold `workflows: write`.

Turnkey `actions-findings` reference probe workflows live in [`examples/probes/`](https://github.com/Smana/maku/tree/main/examples/probes): `deadcode-go.yaml`, `flaky-tests-junit.yaml`, `coverage-gaps.yaml`, `ci-audit.yaml`, `codegen-drift.yaml` and `vuln-triage.yaml`.

### Adding a custom routine {#adding-a-custom-routine}

Apply any `Routine` (`maku.ogenki.io/v1alpha1`) custom resource in the factory's namespace. It appears immediately in `/routines/catalog` labelled `custom`:

```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: Routine
metadata:
  name: license-headers
  namespace: agent-system
spec:
  description: "Ensure new source files carry the Apache-2.0 SPDX header."
  workflow: quick
  dataClass: public
  defaultPrompt: |
    Add the missing Apache-2.0 SPDX header to tracked source files reported below.
    If no file is missing a header, make no changes.
  probe:
    kind: actions-findings
    requireConsecutive: 2
    maxFindings: 5
  requires: [probeWorkflow]
  maxOpenPRs: 1
  maxCostUSD: 1
  cooldown: 24h
  protectedPaths:
    - '^\.github/maku/'
  breaker:
    window: 10
    minSamples: 5
    minMergeRate: 0.25
    maxConsecutiveClosed: 3
    maxConsecutiveFailures: 3
```

To replace a shipped catalog routine with your own manifest, add its name to `routines.catalog.exclude` in the chart values.

## Drafting knowledge-base entries from gap issues {#drafting-knowledge-base-entries-from-gap-issues}

The `kb-gaps` routine drafts one entry per run from the `knowledge-gap` issues RunLore files. Its `issues` probe lists open issues by `probeAuthor` (`runlore[bot]`) prefixed with `probeTitlePrefix` (`knowledge-gap: `), taking the oldest uncovered gap; the suffix names the resource (for example `apps/image-gallery`). It skips an issue when:

- it carries `factory/skip`;
- a default-branch entry at the root or under `incidents/` already sets `resource:` to that resource;
- a routine or `factory/ready` task covers the same resource or issue number while open, during `cooldown` after completion, or for 30 days after an unmerged close or revert.

Because RunLore re-files closed gaps under new numbers, matching uses the resource name. Scheduled and manual runs of the same routine never overlap, and once all gaps are covered the probe rests until the default branch moves. The issue title and body arrive fenced as sanitised untrusted data after `defaultPrompt`, instructing the pull request to write `Refs #<issue>` so a maintainer closes the gap. `probe.maxFindings` must be `1`, with `probeAuthor`, `probeTitlePrefix`, or both set (omitting `probeAuthor` lets any issue author trigger a run).

Bind it beside a [merge policy]({{< relref "/docs/use/automation/merge-policies.md" >}}) narrower than `docs`, in shadow, so a maintainer reviews every drafted entry:

<!-- check: mergepolicy -->
```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: MergePolicy
metadata: {name: kb-gap-entries}
spec:
  description: One new knowledge-base entry at the repository root.
  allowedFiles: ['^[^/]+\.md$']
  protectedFiles: ['^index\.md$', '^log\.md$', '^README\.md$', '^AGENTS\.md$', '^CONTRIBUTING\.md$', '^\.github/', '^\.policy\.yml$', '^incidents/']
  maxPatchFiles: 1
  maxModifiedLines: 90
  holdoutChecks: [validate, leak-scan]
  evidence: standard
  maxPerDay: 2
```

```yaml
# Repository runlore-kb
mergePolicies:
  - {name: kb-gap-entries, mode: shadow}
routines:
  - {name: kb-gaps, mode: pr, cron: "0 6 * * 1"}
```

`maxModifiedLines: 90` ranks it stricter than the catalog's `docs` policy (100 lines), so it decides these pull requests. Nothing in a diff proves an entry is new rather than an edit: the maintainer's review and merge do, and `evidence: standard` asks for 20 agreed decisions before a promotion.

## When Maku suggests a routine {#suggestions}

**Routines** and a repository's **Suggestions** tab surface one line when an unbound routine's zero-model GitHub probe finds at least two items (failing Renovate pull requests, dead links, or knowledge-gap issues), such as "3 Renovate pull requests have failed checks for more than a day."

Only maintainers who can bind the routine see it. **Set it up** opens the editor without enabling anything; **Not now** dismisses it repository-wide for 90 days on both pages. `human.recommendations.enabled: false` turns suggestions off.

## Manage routines {#manage}

<span id="managing-routines-in-the-web-ui"></span><span id="cli-prompts-and-slack"></span>

| You want | Web UI | Terminal |
|---|---|---|
| See every bound routine | **Routines** ([guide]({{< relref "/docs/use/automation/routines-web-ui.md" >}})) | `maku routine list` |
| One routine's figures, runs and skips | The routine's page | `maku routine status <routine> --repo owner/name`, `maku routine history …` |
| Run it now | **Run now** | `maku routine run <routine> --repo owner/name [--mode propose\|draft\|pr]` |
| Pause or resume it | **Pause**, **Resume** | `maku routine pause\|resume <routine> --repo owner/name` |
| Bind or tune it | **Configure** | Edit the `Repository`; `maku config export --routines` writes UI-saved bindings back as YAML |

**Tailor the instructions** without editing cluster objects: commit
`.github/maku/upkeep/<routine>.md` on the default branch (`repoPrompt: true`), or point
`skill:` at `.agents/skills/<skill>/SKILL.md`. `maku repo lint` checks the prompt before you push it.
Your Slack App can route proposals, breaker trips and a weekly digest to an upkeep channel
([Slack reference]({{< relref "/docs/reference/slack.md#upkeep-channel-and-weekly-scorecard" >}})).

Every field, skip code and route: [The factory › Upkeep routines]({{< relref "/docs/concepts/factory.md#upkeep-routines" >}})
and the [API reference]({{< relref "/docs/reference/api.md" >}}).
