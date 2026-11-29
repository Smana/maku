---
title: "Learning pilot guide"
weight: 25
description: "Roll out developer-journey learning progressively from capture-only observe through assist to bounded evolve, personal preferences, and sanitized two-repository federation."
diataxis: how-to
---

Roll out Maku's developer-journey learning progressively without interrupting developers or introducing an approval queue. Every stage keeps human benefit and machine USD spend on separate axes and falls back cleanly to stable behavior on any learning outage.

## Stage 1: Capture-only `observe` (Weeks 1–2)

Enable the isolated `maku-learning` control plane while keeping default budgets at `$0`:

1. Set `learning.enabled: true` in `Factory.spec.learning` with `budgets.dailyUSD: 0` and `budgets.monthlyUSD: 0`.
2. Leave repositories at their default `mode: observe`.
3. Confirm in Prometheus (`maku_learning_episodes_ingested_total`) and PostgreSQL that sanitized developer-journey attestations land only in the `learning` schema while task admission, prompts, and variants stay identical to `mode: off`.

## Stage 2: Evidence-gated `assist` (Weeks 3–4)

Once at least one repository accumulates salient corrections across multiple task families:

1. Allocate a bounded UTC learning budget (`dailyUSD` and `monthlyUSD`) in `Factory.spec.learning.budgets`.
2. Declare a frozen `lesson-retrieval` experiment policy with non-inferiority guardrails, `maxContainmentFailures: 0`, and required adversarial suites.
3. Opt the pilot repository into `mode: assist` with standing canary consent (`maxPercent`, `maxTasks`, `roles`).
4. Verify in `/learning` and a room's inline provenance bar:
   - Quarantined lessons never influence runs until independent holdout replay/shadow/canary evaluation passes.
   - Developers can skip direct prior-lesson recall per task (`without_recall`) while keeping the repository's current stable variant.
   - One-click **Not relevant here**, **Stop lesson** (with **Undo**), and **Roll back variant** work identically across Web UI, Slack, `maku learning`, and human MCP.

## Stage 3: Bounded `evolve` (Weeks 5–6)

Advance a proven `assist` repository to `mode: evolve` for non-code adaptations first (`prompt`, `skill`, `workflow`, `check`):

1. Confirm the experiment policy's `adaptablePaths` allow-list covers only isolated `.maku/learning/**` artifacts (`.github/agent-factory/steering/`, `.github/agent-factory.yaml`, and all frozen control-plane paths fail closed).
2. Confirm candidate generation writes only isolated `learning/candidates/*` Git branches and never opens candidate PRs or maintainer review noise.
3. Only enable `harness-code` when explicitly needed by setting `canary.allowHarnessCode: true` alongside an isolated candidate image registry and frozen base Dockerfile/lockfile digests. Every code adaptation requires an independently executed red-on-base, green-on-candidate reproducer plus `@sha256:` image digest pinning.

## Stage 4: Optional personal preferences and two-repository federation

- **Personal preferences:** Default-off per developer under `/learning`. Preferences affect output presentation only, are visible only to their owner, hard-delete with no shadow copy, and never influence shared lessons, review standards, merge gates, or factory variants.
- **Two-repository federation:** Requires independent `promote` proofs in at least two unrelated repositories (neither a fork of the other) from distinct human principals, deterministic scanning that rejects any repository name/path/symbol/code leak, data-class tightening (`internal` stays internal-only), and explicit org-admin confirmation of the exact sanitized text per claim. Receiving repositories always import federated claims as `quarantined` candidates requiring local proof, and local correctness lessons always take precedence.

## Measuring sustained value and exit criteria

Evaluate pilot repositories over a 30-day window stratified by task family and repository:

- **Benefit axis:** human rescue actions per admitted task, review/CI rounds, working/waiting time, disputes, and rollbacks (explicitly noting visible canary cohort bias). Normal adaptation comparisons use `current_stable`; only the explicitly labelled feature-level ROI report compares against the declared pre-learning baseline.
- **Spend axis:** full USD across reflection, replay, shadow, and canary — never converted into an invented developer hourly rate.
- **Automatic autonomy reduction:** repositories with sustained negative value, excess rollbacks, or tripped breakers automatically revert to `observe` (or recommend `off`) without affecting normal tasks.

See [Developer-journey learning]({{< relref "/docs/use/learning.md" >}}) and the [learning reference]({{< relref "/docs/reference/learning.md" >}}).
