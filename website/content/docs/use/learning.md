---
title: "Developer-journey learning"
weight: 75
description: "How Maku learns bounded repository lessons from developer corrections through isolated reflection, independent evaluation, and ambient provenance."
diataxis: how-to
aliases:
  - /docs/learning/
---

Developer-journey learning turns real friction across Maku's lifecycle — review corrections, check failures, and maintainer revisions — into bounded repository lessons that are quarantined first, evaluated independently before activating, and inspectable or stoppable in one click.

```mermaid
flowchart LR
  factory["maku-factory<br/>(observe / assist / evolve)"] -->|"redacted attestations"| api["maku-learning api<br/>(:8083 TLS · learning_api)"]
  api -->|"snapshot recall<br/>(contentSHA pinned)"| factory
  api --> db[("PostgreSQL learning schema<br/>6 isolated roles + RLS")]
  reflect["maku-learning reflect<br/>(learning_reflect)"] -->|"quarantined claims<br/>(no holdout access)"| db
  eval["maku-learning evaluate<br/>(learning_evaluate)"] -->|"holdout replay/shadow<br/>+ 10-vector adversarial"| db
  promote["maku-learning promote<br/>(learning_promote)"] -->|"CAS activation<br/>& variant pointer"| db
  humans["Web UI (/learning) · Slack<br/>CLI · Human MCP"] -->|"inspect · stop lesson<br/>rollback variant"| broker["maku-broker :8080"]
  broker -->|"previous-hash rollback<br/>& provenance views"| api
```

## Modes and progressive opt-in

| Mode | Behavior | Default |
|---|---|---|
| `off` | Zero learning RPCs from the factory; every run stays on the built-in baseline with no recall. Install-wide `learning.enabled: false` overrides every repository to `off`. | When `learning.enabled: false` |
| `observe` | Captures minimal, redacted developer-journey attestations asynchronously into the isolated `learning` schema. Zero recall influence, zero brief or variant changes. Provisioned installs ship with zero default learning budgets (`dailyUSD: 0, monthlyUSD: 0`), so installs stay capture-only until an operator allocates budget. | Default per repository when `learning.enabled: true` |
| `assist` | Compiles bounded immutable recall snapshots from independently proven `active` lessons (plus `without_recall` opt-out per task). Quarantined lessons never influence runs. Requires positive daily/monthly learning budgets, a frozen `lesson-retrieval` experiment policy, and standing canary consent. | Explicit opt-in per repository |
| `evolve` | Generates isolated immutable `prompt`, `skill`, `workflow`, and `check` adaptation bundles on `learning/candidates/*` branches (zero candidate PR noise), runs the 10-vector adversarial suite and independent replay/shadow/canary proofs, serves promoted variants by exact content SHA, and restores exact previous hashes on rollback. `harness-code` stays separately gated behind `canary.allowHarnessCode: true` with red-on-base/green-on-candidate code proof and `@sha256:` candidate image digest pinning. | Explicit opt-in per repository |

## Privacy, data classes, and actor standing

- **Data-class tightening:** Every reflection prompt and evaluation batch inherits the most restrictive `dataClass` across its evidence (`internal` wins over `public`). `internal` evidence never reaches a public model or semantic judge.
- **Evidence without private chain-of-thought:** Reflection and evaluation store sanitized attestations, content hashes, structured evaluation summaries, and closed reason codes — never raw transcripts, raw diffs, secrets, or private chain-of-thought.
- **Actor standing:** Only corrections from principals with repository write access (`maintainer` or `writer`) or deterministic system outcomes (`check_failed`, `ci_fix`, `accepted_remediation`, `variant_rollback`) can support a lesson. Comments from non-writers (`other`) may attach as context only and never support a lesson.
- **Namespace separation:** A rejected reviewer finding may create `reviewer_precision` calibration evidence for the `reviewer` role only — never `implementer_prevention`.

## Ambient provenance and one-click controls

Learning adds no routine approval queue and posts no real-time feed into rooms or pull requests.

- **In a room:** Quiet inline `N prior lessons` and `factory variant <id>` controls open the five-view provenance drawer (**Lesson**, **Evidence**, **Evaluation**, **Diff**, **History**) with immediate scoped actions: **Not relevant here**, **Stop lesson** (with **Undo**), and **Roll back variant**.
- **Learning home (`/learning`):** Filter active, quarantined, evaluating, disputed, suspended, codified, and dormant lessons, inspect independent evaluation results and circuit breakers, and review rescue/flow benefit separately from total learning spend (with visible cohort bias disclosure).

{{< themed-img light="/images/web-ui/learning-1280-light.png" dark="/images/web-ui/learning-1280-dark.png" width="1280" height="1732" alt="Learning home showing repository lessons filtered by status, evaluation decisions, circuit breakers, and separate DevEx benefit vs. learning spend reporting." >}}

- **Skip recall for one task (`without_recall`):** Available in the Web start form, CLI, and MCP. It skips direct prior-lesson recall while keeping the repository's currently promoted factory variant — it is explicitly distinct from the pre-learning baseline.
- **Slack, CLI, and MCP parity:** `maku learning list|explain|search|dispute|rollback`, human MCP tools (`learning_list`, `learning_explain`, `learning_dispute`, `learning_rollback`), and Slack cards call the same broker-authorized typed actions and return identical evidence IDs. Slack receives an exceptional digest only when a promotion, rollback, breaker transition, no-value downgrade recommendation, or material benefit/spend change occurs — quiet windows post nothing.
- **Personal preferences and federation:** Personal presentation preferences (`/learning` opt-in panel) are default-off, owner-only, hard-deletable with no shadow copy, and never influence shared lessons, review standards, or factory variants. Cross-repository federation requires independent proof across two unrelated repositories, deterministic leak scanning, data-class tightening, org-admin exact-text confirmation per claim, and local receiving-repository activation proof.

## Budgets, retention, and outage behavior

- **Separate learning budgets:** Learning spend is reserved and settled per UTC day in `learning.budget_days`, never charged to a person, sponsor, or fleet task cap. Exhausting the learning budget pauses learning only; normal factory tasks continue unaffected.
- **Two-half retention:** `maku-learning reflect` marks stale rows (`quarantined` 30 days, `rejected` 90 days, unused `active` 90 days to `dormant`, explicit `forget` tombstones) without deleting them; the scheduled `maku-learning retention` job deletes only expired or tombstoned rows exposed by PostgreSQL row-level security.
- **Outage fallback:** If `maku-learning` is unreachable, runs immediately fall back to the built-in baseline with no cached pointer, mark `fallbackBaseline: true`, and are excluded from live experiment analysis.

See the [learning pilot guide]({{< relref "/docs/get-started/learning-pilot.md" >}}) and [learning reference]({{< relref "/docs/reference/learning.md" >}}) for staged rollout, CRD schemas, PostgreSQL roles, HTTP routes, and metrics.
