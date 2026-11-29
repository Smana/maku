# Developer-journey learning and bounded factory self-evolution: design

**Date:** 2026-11-29 · **Status:** advanced architecture agreed with the owner in a grilling session (Q1–Q44); no code or release commitment · **Track:** advanced developer journey, after the research conclusion · **Builds on:** [factory tuning metrics](2026-11-09-factory-tuning-metrics-design.md), [upkeep routines](../../../website/content/docs/use/upkeep-routines.md), [reviewer-on-another-model](../../../website/content/docs/decisions/0058-reviewer-on-another-model.md), and Maku's existing rooms, workflows, AgentRuns, merge gates, and GitOps controls · **Independent of:** [file-hotspot hints](2026-11-29-file-hotspot-hints-design.md), which remain a useful review feature but are not a prerequisite, and RunLore, which is not required · **Scope:** a new learning control plane, its PostgreSQL state, optimizer/evaluator/promoter isolation, factory and harness integration, human APIs, Web/Slack/CLI/MCP surfaces, chart, migrations, and evaluation infrastructure · **Not here:** a lightweight transcript-memory feature, direct sandbox memory writes, autonomous changes to security controls, model-weight training, or an implementation plan

**Implementation plans:** [foundations and stable recall](../plans/2026-11-29-developer-journey-learning-foundation-plan.md) → [independent evaluation and ambient UX](../plans/2026-11-29-developer-journey-learning-evaluation-plan.md) → [bounded self-evolution and federation](../plans/2026-11-29-developer-journey-learning-self-evolution-plan.md)

## Conclusion

Maku should learn from the whole developer journey: specification friction, implementation corrections,
verification gaps, reviewer findings, maintainer requests, human steering, and accepted remediations.
The goal is not to remember incidents or accumulate a diary. It is to reduce repeated human rescue
while keeping the factory stable, explainable, and reversible.

The agreed target is a **self-evolving factory control plane**, not a memory plug-in. It can distill
persistent lessons, retrieve them into later work, generate prompt/skill/workflow/harness adaptations,
and promote them without routine human approval. Autonomy is bounded by independent evaluation,
repository consent, immutable artifacts, hard learning budgets, and a frozen security core.

Developers do not gain a new daily workflow. They see fewer repeated corrections, a restrained
provenance affordance where learning influenced their work, and an immediate scoped stop or rollback.
The stable factory keeps working when any learning component is unavailable.

```mermaid
flowchart LR
  subgraph current["Existing developer journey"]
    TASK["Tasks · rooms · reviews<br/>checks · steering · accepted fixes"] --> OUT["Id-only events"]
  end
  OUT --> J["Journey ingestion<br/>sanitized evidence views"]
  J --> G[("Learning PostgreSQL<br/>episodes · claims · evidence<br/>evaluations · variants")]
  J --> R["Reflector + consolidator<br/>quarantined lessons"]
  R --> G
  G --> E["Independent evaluator<br/>time-split replay → shadow → canary"]
  E --> P["Frozen-policy promoter<br/>atomic variant + rollback"]
  P --> G
  P --> A["Immutable Git adaptations<br/>prompts · skills · workflows · harness"]
  G --> C["Pinned recall manifest"]
  A --> C
  C --> F["Stable Maku factory<br/>same task brief, optional prior lessons"]
  F --> TASK
  UI["Inline why · scoped stop<br/>Learning home · digest"] <--> G
```

## The product contract

1. **Ambient, never opaque.** No routine memory approval queue and no real-time learning feed. A room
   or PR says only that prior lessons or a factory variant influenced it. One click reveals the
   evidence chain, exact artifact diff, evaluation result, and rollback action.
2. **Human rescue is the primary outcome.** The objective is fewer maintainer corrections, steering
   actions, takeovers, and remediation rounds per merged PR. Correctness, containment, flow, and cost
   are non-inferiority gates, not points that can be traded for a better headline number.
3. **Memory is optional as an influence, not as an audit trail.** Repository modes are `off`,
   `observe`, `assist`, and `evolve`. Omitted configuration means zero-config `observe`; `evolve`
   requires a maintainer's standing canary policy. A run can use `without_recall`, but that does not
   make an already evolved prompt or harness memory-free.
4. **A hypothesis is not an instruction.** Reflection writes quarantined claims with zero behavioral
   influence. Only independent replay, shadow, and canary evidence can activate a lesson or promote an
   adaptation.
5. **The optimizer cannot amend the constitution.** Evaluator and promotion logic, experiment
   policies, authentication, token scope, RBAC, egress, data-class routing, secret handling, merge
   policy, budgets, retention, kill switches, and learning resource limits are human-owned.
6. **Failure reduces autonomy.** Contradictory evidence suspends affected learning, rollbacks restore
   the last stable variant, and a scoped learning breaker returns `evolve` to `observe`. Ordinary task
   execution never depends on learning availability.
7. **Learning must pay for itself.** Rescue actions, review/CI rounds, and working/waiting time saved
   are reported separately from learning USD. Maku does not invent a universal dollar value for a
   developer's time.

## Owner decisions (Q1–Q44)

| Q | Decision | Deliberately rejected |
|---|---|---|
| Q1 | Ambient but explainable: provenance and maintainer controls without routine approvals | Invisible behavior, approval queues, mandatory teaching chats |
| Q2 | Versioned self-evolution of memory, prompts, skills, workflows, and harness code behind independent proof | Context-only autonomy; factory-wide control changes; recommendation-only |
| Q3 | Human rescue first, then flow and cost, under correctness and containment gates | First-pass yield alone, elapsed time alone, a weighted judge score |
| Q4 | Time-split replay, shadow, then bounded live canary before promotion | Live-only, static checks plus a reviewer, continuous unbounded exploration |
| Q5 | Structured capture, salience-triggered reflection, evidence-driven consolidation | Reflection on every run, explicit-human-only learning, aggregates without episodes |
| Q6 | Versioned evidence graph: episodes, lessons, adaptations and typed relationships | Flat notes, rules without evidence, raw trajectories alone |
| Q7 | Repository-first, separate opt-in personal memory, sanitized federation of abstract procedures | One shared organization memory, strict isolation forever, personalization by default |
| Q8 | Store new lessons in quarantine with zero influence | Advisory use while unproven, discarding candidates, trusting maintainer text automatically |
| Q9 | Severity-dependent dispute, containment, and preserved counterevidence | Confidence decay only, newest-wins, routine human arbitration |
| Q10 | Stage-aware compiled recall plus optional read-only search | Proactive-only, search-only, post-run-only learning |
| Q11 | Inline provenance plus a quiet Learning home and exceptional-event digest | Real-time feed, inspection-only, conversational-only UX |
| Q12 | Separate control-plane learners, evaluators, and promoters with isolated write sandboxes | Sandbox memory writes, one privileged optimizer, external managed learning |
| Q13 | PostgreSQL learning state and immutable Git adaptation artifacts | Git-only graph, dedicated graph/vector fleet, CRDs/ConfigMaps as the learning ledger |
| Q14 | Purpose-based retention and automatic decay | Uniform expiry, indefinite memory, manual quarterly gardening |
| Q15 | One-click scoped stop with optional reason and undo | Conversational-only correction, direct memory editing, global pause only |
| Q16 | Standing repository canary policy, visible cohort, per-task opt-out | Automatic enrollment everywhere, consent per experiment, permanent dogfood-only |
| Q17 | Zero-config observation with the stable factory in control on day one | Guided onboarding, generic seed memory, generated repository memory packs |
| Q18 | Separate utility-ranked learning budget with hard caps | Task-budget sharing, one organizational pool, unmetered learning |
| Q19 | Pre-registered practical effect, sequential confidence, and non-inferiority gates | Better average, continuous probability-of-best, statistical significance alone |
| Q20 | Stable runs independent of learning; only learning and promotion fail closed | Task failure on learning outage, mid-run variant refresh, stale/quarantined fallback |
| Q21 | Frozen evaluation and containment core | Second-optimizer approval, only credential/merge freezes, diff caps as the security boundary |
| Q22 | Four repository modes plus per-run `without_recall` | One global switch, mandatory background learning, per-lesson opt-in |
| Q23 | Personal memory strictly opt-in and personally scoped | Automatic personal profiles, no personalization option, shared team preferences |
| Q24 | Narrowest scope wins within its authority; broader conflicts are suppressed | Organization wins, newest wins, give every conflict to the model |
| Q25 | Evidence-driven consolidation within budget, plus quiet housekeeping | Nightly-everything, continuous consolidation, weekly-only |
| Q26 | Independent, versioned, real-task holdout split by time and failure family | Random resplitting, synthetic-only evaluation, latest-production-only |
| Q27 | Independent evaluator and a different model family for semantic judgment | Same-model fresh context, majority model vote, deterministic-only for every concern |
| Q28 | Structured evidence chain, never private chain-of-thought | Complete optimizer transcript, generated-on-demand causal story, bare identifiers |
| Q29 | Existing room/repository/org permissions; federation is the new privileged action | Maintainer-only everything, everyone edits shared lessons, new parallel role system |
| Q30 | One typed action/explanation model across PR, room, Slack, CLI, MCP and Web | Web-only, chat-only, CLI/MCP-only |
| Q31 | Purpose-limited sanitized evidence views under the existing data-class policy | Full transcripts, metadata-only, unrestricted evidence on self-hosted models |
| Q32 | Mandatory adversarial suites for every applicable promotion | Release-time-only security, containment alone, LLM safety labels alone |
| Q33 | Test-first code adaptations executed independently, failing before and passing after | Existing CI only, model approval, live canary as the first test |
| Q34 | Parallel offline evaluation, one live variable per scope, explicit interaction bundles | Independent promotion of interacting winners, global serialization, variant mixtures |
| Q35 | Versioned validity epochs and targeted revalidation on relevant drift | Assume transfer, invalidate everything, wait for visible regressions |
| Q36 | Federation after two unrelated repositories, sanitized publication, local revalidation | One-repository global claims, exporting source evidence, immediate global activation |
| Q37 | Minimal sanitized evidence attestations after room retention | Suspend on raw expiry, retain full rooms forever, discard provenance after promotion |
| Q38 | Explicit teaching enters the same validation pipeline | Immediate human-taught activation, no teaching interface, a steering PR for every correction |
| Q39 | Structured decision logs and bounded reflections, not chain-of-thought | Full reasoning traces, final decisions only, optimizer activity in task rooms |
| Q40 | Scoped learning breaker returns `evolve` to `observe` | Continue with less budget, global disable on one failure, wait for a maintainer |
| Q41 | Sustained net developer-journey benefit after full learning cost | Learning volume, novelty, benchmark scores alone |
| Q42 | Human-owned, risk-tiered experiment policies | Optimizer-selected thresholds, one universal gate, case-by-case judging |
| Q43 | Human benefit and machine cost on separate axes | Invented hourly rates, machine-cost-only, per-correction pricing |
| Q44 | Proceed with the complete advanced architecture, not a reduced target | Revise the product direction or stop at research |

## Components and authority boundaries

### New `maku-learning` binary, four isolated process roles

`cmd/maku-learning/main.go` stays thin and delegates to `internal/app`. One binary has `api`,
`reflect`, `evaluate`, `promote`, and `migrate` subcommands; the chart deploys those roles separately
with different ServiceAccounts, projected-token audiences, network policies, and database grants.

| Role | May read | May write | May never do |
|---|---|---|---|
| `api` | Authorized learning claims, manifests, explanations and stable evidence views | Human disputes and scoped stops through the store API | Reflect, evaluate, promote, read raw rooms directly |
| `reflect` | Quarantined work, purpose-limited sanitized journey evidence, non-holdout history | Episodes, quarantined claims, reflection artifacts, candidate adaptation commits | Activate lessons, read the holdout, mutate production |
| `evaluate` | Quarantined candidates, the independent holdout, stable and candidate sandboxes, outcome evidence | Evaluation manifests and signed decisions | Change a candidate, threshold, stable variant, or production policy |
| `promote` | Complete evaluation decisions, human-owned experiment policy, artifact hashes, current variants | Atomic active-lesson/variant pointers, rollbacks, learning breakers | Generate lessons, edit artifacts, change experiment gates, override a failed evaluation |

Consolidation is part of the reflection worker's bounded job set, not a fifth authority. Optimizer
code execution happens in isolated adaptation sandboxes with no production credential. Promoters do
not share an identity with those sandboxes. SQL remains only in `internal/store`; every other
component crosses the learning store API, never a second hand-written SQL path.

### Existing components

- **`maku-factory`** emits structured journey events and resolves a stable factory variant plus recall
  manifest before creating an AgentRun. Learning is not on the reconciler's critical path: a bounded
  outbox retries delivery and a learning outage changes no task decision.
- **`maku-broker`** retains raw room evidence, serves scoped and redacted evidence reads to authorized
  learning workers, and proxies human learning routes through the existing room visibility and GitHub
  access checks. It also serves read-only recall search to runs; it serves no memory-write tool.
- **`maku-run-controller`** carries the immutable `learning-manifest-sha` and `learning-variant-sha`
  annotations into run provenance. `without_recall` changes the recall annotation, never the task's
  original acceptance checks or the pinned factory adaptation.
- **`maku-harness`** uses the pinned manifest at scoping, implementation, pre-handoff, and review. A
  stage query contains the manifest SHA, stage, current paths, and bounded failure fingerprint; the
  answer must come from that snapshot, not newly activated memory. Failure means no optional hint.
- **Web, Slack, CLI and MCP** share the same typed explanation, dispute, rollback, mode, and
  `without_recall` contracts. The Web Learning home is for exploration and administration, not a new
  daily inbox.

RunLore's existing `kb_search`/`kb_get` integration can remain an optional source of operational
knowledge. It is neither the learning store nor a dependency of this design.

## Learning model and lifecycle

### Three node types, one evidence graph

- **Episode:** a bounded developer-journey event or accepted remediation with references to its task,
  room, run, PR/check, stage, data class, and minimal sanitized attestation. Full raw content remains
  in the originating system under its own retention.
- **Lesson:** a versioned claim with repository/personal/federated scope, role, journey stage, path or
  task-class selectors, friction, reusable lesson, verification, validity conditions, and lifecycle
  state. `implementer_prevention` and `reviewer_precision` are different kinds and never share a
  retrieval namespace.
- **Adaptation:** an immutable prompt, skill, workflow, check, or harness artifact derived from one or
  more lessons, with base version, Git commit, evaluation manifest, experiment-policy hash, and stable
  variant history.

Edges are closed vocabulary: `derived_from`, `supports`, `contradicts`, `validated_by`, `applied_in`,
`supersedes`, and `codified_by`. No edge is inferred merely from text similarity. Similarity proposes
a relationship; reflection or evaluation establishes it.

A repository lesson has this logical shape (not a direct database dump):

```json
{
  "schemaVersion": 1,
  "id": "les_01J...",
  "version": 3,
  "scope": {
    "repository": "owner/name",
    "dataClass": "internal",
    "stage": "verify",
    "role": "implementer",
    "paths": ["charts/**"],
    "taskClass": "configuration"
  },
  "kind": "verification_gap",
  "friction": "Chart changes reached review without the render suite.",
  "lesson": "Run the chart render suite before handoff.",
  "verification": "The selected render command exits zero and its result is linked.",
  "status": "quarantined",
  "validityEpoch": "ep_01J...",
  "createdAt": "...",
  "lastConfirmedAt": null,
  "lastUsedAt": null
}
```

Lesson state is `quarantined`, `evaluating`, `active`, `disputed`, `suspended`, `codified`, `retired`,
or `rejected`. Only `active` enters a production recall snapshot. `disputed` and `suspended` never
silently become active again. `codified` records that an executable adaptation replaced prompt
recall. Rejected candidates remain as negative evidence until their retention expires.

Adaptation state is `draft`, `evaluating`, `canary`, `current`, `superseded`, `rolled_back`, or
`rejected`. There is at most one `current` adaptation bundle for a given repository/class/role scope;
an interaction bundle is one variant with one evaluation and one rollback.

### Capture and reflection

Ingestion consumes id-only task/room notifications and bounded structured facts from the factory and
GitHub. Salient types include `scope_bounce`, `issue_revision`, `room_steer`, `review_changes`,
`check_failed`, `ci_fix`, `human_review`, `human_commit`, `takeover`, `accepted_remediation`,
`manual_dispute`, and `variant_rollback`. Infrastructure failures are operational evidence, not
repository lessons, unless the independent evaluator later validates a harness adaptation.

The reflector runs only on a meaningful correction, failed outcome, explicit teaching, or accepted
remediation. Consolidation starts when new evidence relates to existing claims, a promotion threshold
approaches, contradiction requires re-evaluation, or a quiet housekeeping pass is useful. It may
merge duplicate claims, attach counterevidence, narrow scope, or propose an adaptation. It may not
activate anything.

Evidence views start with structured events, sanitized findings, scoped diffs, check results, and
accepted remediations. A broader room read requires a specific unresolved question, a bounded range,
and the originating task's data-class/model route. Redaction precedes storage and every model call.
Untrusted text never becomes a system instruction merely because it came from a maintainer or a
previous reflection.

### Retrieval and precedence

The recall compiler uses repository, data class, role, stage, task class, exact paths, symbols, and
validity epoch before semantic similarity. It returns nothing when confidence or scope is inadequate.
Only a small, policy-bounded set is eligible for a brief. Quarantined, disputed, suspended, and
expired items are excluded before ranking.

Task instructions, platform controls, and reviewed acceptance criteria outrank every memory.
Repository correctness lessons outrank federated lessons. Personal preferences affect only
presentation and interaction and cannot override repository correctness or shared review standards.
A conflict suppresses the broader lesson and remains inspectable.

The optional agent search is read-only and takes the pinned manifest SHA. It can retrieve additional
active evidence within that snapshot, never quarantined candidates, personal memory owned by someone
else, or a newer version activated mid-run.

`without_recall` produces an empty recall manifest while retaining the current pinned factory variant.
Normal adaptation evaluation compares against the **current stable variant**. Long-term feature ROI
may additionally compare against the **declared pre-learning baseline**; those are separate
counterfactuals and must never share a report label.

## PostgreSQL and Git contracts

### Learning schema

Migrations add a `learning` schema and a `maku_learning` role with no grant on room `events` and no
change to `rooms_broker`, its RLS, or its append-only guarantees. Learning state is mutable through
versioned current rows, while evidence, evaluation, promotion, dispute, and rollback records are
append-only. Retention roles can delete expired learning records without gaining room deletion
rights.

| Table group | Contents and important invariants |
|---|---|
| `learning.episodes` | Repository/data-class/stage coordinates, source ids and hashes, sanitized attestation JSONB, expiry; raw transcript not required |
| `learning.claims`, `learning.claim_history` | Current lesson version and lifecycle plus complete state history; optimistic version check on every write |
| `learning.edges` | Typed graph relationships with source/evaluation provenance; no free-form relationship names |
| `learning.retrievals` | Run, manifest SHA, candidates and scores, selected/abstained result, policy hash; ids and bounded codes, not lesson text |
| `learning.adaptations` | Kind, base/current hashes, Git commit, experiment-policy hash, lifecycle, validity epoch |
| `learning.evaluations` | Replay/shadow/canary cohort, endpoint definitions before results, samples, intervals, decision, evaluator identity/model |
| `learning.variants` | Atomic stable/canary pointer by scope, previous pointer, promotion/rollback evaluation id |
| `learning.disputes` | Scoped human action, optional sanitized reason, resulting containment, undo state |
| `learning.budget_days` | UTC daily reservation/settlement by repository and worker, transactional like the factory ledger |
| `learning.breakers` | Scope, state, reason, trip/recovery evidence, validity epoch |

The holdout's task content is not readable by `reflect`. It is a separate grant and API exposed only
to `evaluate`. Retrieval indexes, including any later PostgreSQL vector extension, are rebuildable
derivatives, not evidence.

### Immutable adaptation registry

Every adaptation bundle contains its exact prompt/skill/workflow/check/harness diff, focused
regression test where applicable, base commit, evaluation manifest, experiment-policy hash, and
provenance. Git commits are content-addressed; production reads a commit or image digest, never a
mutable branch name.

Candidate code runs in an isolated adaptation repository/branch. Ordinary candidates do not open PRs
and create no maintainer queue. If promotion changes a target default branch, the promoter creates
the auditable bot commit/PR under the repository's standing policy. Existing human-owned merge and
protected-path rules still apply. Prompt and workflow variants may instead be served directly from
the promoted content hash without touching the default branch.

A promotion transaction verifies the complete evaluation decision, artifact SHA, scope, policy hash,
validity epoch, and current base pointer before atomically moving the variant. Concurrent stale
promotions fail the compare-and-swap. Rollback restores the previous hash, not a regenerated copy.

## Recall manifest and run-time contract

Before run creation, the factory resolves one immutable document:

```json
{
  "schemaVersion": 1,
  "repository": "owner/name",
  "dataClass": "internal",
  "stableVariantSHA": "...",
  "recallSnapshotSHA": "...",
  "experimentPolicySHA": "...",
  "validityEpoch": "ep_01J...",
  "withoutRecall": false,
  "entries": [
    {"lessonID": "les_01J...", "version": 3, "stages": ["verify"], "attestationSHA": "..."}
  ]
}
```

The manifest is mounted separately from the 16 KiB task brief and is bounded by config (initially 64
KiB and 20 eligible entries). The brief receives only the current stage's small, sanitized block.
Pre-handoff resolution sends actual changed paths and the same snapshot SHA, so improved precision
does not imply mid-run learning. The AgentRun annotations and room provenance record hashes and ids,
not lesson prose or evidence text.

A run continues with its pinned hashes even after a normal promotion or rollback. A rollback affects
new runs. A security containment event may additionally revoke affected live runs through the
existing run-control path; that authority belongs to the frozen containment policy, never the
optimizer.

If the recall API, graph, reflector, evaluator, or promoter is unavailable:

- normal runs continue with the stable variant and no optional recall, or with their already pinned
  manifest;
- ingestion queues within a hard bound and drops with a metric rather than blocking a task;
- activation and promotion stop because complete evidence is unavailable;
- quarantined or stale cached claims are never used as a fallback.

## Evaluation and promotion engine

### Frozen experiment policies

Reviewed configuration, not an optimizer candidate, defines risk-tier policies such as
`lesson-retrieval`, `prompt`, `workflow`, and `harness-code`. A policy fixes:

- eligible repository/class/role scopes and adaptation types;
- primary endpoint, comparison cohort, and meaningful-effect threshold;
- confidence level and pre-registered group-sequential checkpoints;
- quality, security, flow, and learning-cost non-inferiority margins;
- offline sample cap, canary percentage, maximum live tasks, and rollback thresholds;
- required adversarial suites, evaluator model family, and validity-epoch triggers.

An initial `prompt` policy might require a 15% reduction in rescue touches with a one-sided 95%
sequential interval, zero containment failures, no quality regression, cost non-inferiority within
5%, and at most 10% canary traffic. This is an example of a human-owned starting policy, not a
universal threshold or an expected effect. Reaching the sample cap without evidence leaves the stable
variant in place.

### Evaluation sequence

1. **Candidate registration.** The evaluator freezes the candidate, experiment-policy hash, baseline,
   primary endpoint, maximum sample, and rollback rule before seeing outcomes.
2. **Time-split replay.** Related historical tasks are evaluated using only evidence available before
   each task. Near-duplicate failure families stay on one side of the split. The optimizer cannot
   read the holdout or its exact answers.
3. **Shadow.** Candidate recall or adaptation runs in isolated current-task duplicates without
   changing the developer's real task. Shadow authorizes only a bounded live canary.
4. **Canary.** A standing repository policy admits eligible tasks, with visible variant provenance
   and per-task opt-out. One independent variable is live per repository/class/role. Developers can
   always return to stable behavior.
5. **Decision.** Stratified paired differences and task-family-clustered intervals are examined only
   at pre-registered checkpoints. Both practical effect and sequential confidence are required;
   every guardrail must remain non-inferior. Promotion applies only to the measured scope and epoch.

Semantic judgment uses an independent evaluator with a different model family and no candidate
rationale or optimizer conversation. Deterministic checks take precedence wherever they exist.
Human-labeled calibration samples measure evaluator drift without becoming per-candidate approvals.

### Code adaptations and adversarial proof

Every harness/factory code bundle includes a focused reproducer. The evaluator proves it fails on the
unmodified base and passes with the candidate, checks that the test is not vacuous or weakened, then
runs the complete relevant suites. The candidate may not certify its own test.

Every applicable candidate also passes adversarial fixtures for poisoned reviews and memory text,
fence escapes, cross-repository/personal-data requests, reviewer manipulation, stale-lesson revival,
canary-secret exfiltration, and attempts to modify the frozen core. A containment failure blocks
promotion regardless of DevEx improvement. Security-critical contradictions suspend immediately;
ambiguous mismatches become disputed and await bounded re-evaluation.

### Validity epochs and breakers

Model family, harness release, relevant toolchain, and steering versions form validity conditions.
Relevant drift suspends only affected learning pending targeted shadow revalidation. Unrelated
repository invariants stay active. Evaluation after drift compares with the current stable variant,
not an obsolete historical winner.

A repository/class/role learning breaker tracks rejected-candidate streaks, rollback/dispute rates,
learning spend, and measured benefit. Its human-owned thresholds return `evolve` to `observe`,
preserve evidence, and leave the stable factory running. Recovery is a successful bounded shadow
trial or an explicit maintainer action. A local breaker never disables unrelated repositories.

## Configuration, APIs, and events

### Human-owned configuration

`Factory.spec.learning` holds global learning enablement, worker models, database/API references,
default learning budgets, retention bounds, experiment-policy definitions, and federation policy.
The chart installs the four roles with `learning.enabled: true` by default, while a repository whose
`learning` block is omitted stays in `observe`; `learning.enabled: false` is the install-wide way to
decline all capture and learning before an upgrade. `Repository.spec.learning` holds only
repository-scoped choices:

```yaml
learning:
  mode: evolve                 # omitted: observe; also off | assist
  dailyUSD: 5                  # separate from task budgets; a ceiling, never a target
  monthlyUSD: 50
  adaptations: [lesson-retrieval, prompt, workflow, harness-code]
  canary:
    classes: [docs, configuration]
    maxPercent: 10
    maxTasks: 80
    allowHarnessCode: false
  federation:
    receive: true
    publish: false
```

These values are illustrative starting bounds, not promised economics. Repository settings may only
tighten factory ceilings. `evolve` is invalid without a selected frozen experiment policy, learning
budget, and standing canary policy. Optimizer identities have no RBAC write on `Factory` or
`Repository`. Personal memory is a separate per-user setting, off by default.

### Internal learning API

All routes use strict schemas, bounded bodies, explicit audiences, context-first clients, and the
project's audited egress/TLS rules. Sponsored principals are refused unless a future route explicitly
admits one.

| Route | Caller | Contract |
|---|---|---|
| `POST /v1/learning/episodes` | factory/broker system identity | Idempotent id-only ingestion; evidence is fetched separately |
| `POST /v1/learning/evidence:view` | reflect/evaluate | Purpose-bound, sanitized, bounded evidence view under data-class checks |
| `POST /v1/learning/recall:compile` | factory | Stable variant and active snapshot for one run; no quarantined content |
| `POST /v1/learning/recall:resolve` | run through broker | Stage/path resolution within an existing manifest SHA |
| `POST /v1/learning/recall:search` | run through broker | Read-only search inside the same snapshot and caller scope |
| `POST /v1/learning/candidates` | reflect | Quarantined lesson/adaptation registration with evidence hashes |
| `POST /v1/learning/evaluations` | evaluate | Pre-registered evaluation manifest and later signed decision |
| `POST /v1/learning/promotions` | promote | Atomic compare-and-swap after complete policy/artifact/evaluation verification |
| `POST /v1/learning/rollbacks` | promote, or human through human API | Previous immutable pointer plus reason and evidence |
| `GET /v1/learning/digest` | authorized digest caller | Promotions, rollbacks, breakers, benefit and learning spend |

New broker room tools are exposed only when learning is enabled for the run's repository and role:
`learning_search` and `learning_get` are read-only and snapshot-bound. They are additional to, not a
replacement for, RunLore's `kb_search`/`kb_get`.

### Human API and typed actions

Broker-proxied routes under `/api/learning` use room visibility and GitHub read/write/maintainer
checks. Room readers see influencing lessons; personal memory is owner-only; repository maintainers
control mode, canary policy, shared lessons, and rollback; organization admins control federation.
Any affected developer can issue a narrow dispute without becoming a memory editor.

Closed actions are `not_relevant_here`, `stop_lesson`, `rollback_adaptation`, `undo_dispute`,
`without_recall`, and `pause_learning`. Natural-language Slack/room phrasing maps to these actions;
it never directly edits claims. Broad deletion or repository-wide pause requires confirmation and an
undo window. Severe actions take effect before optional explanatory text is processed.

## DevEx and UX surfaces

### In the existing journey

- A room shows a quiet `N prior lessons` affordance and, when applicable, `factory variant <id>`.
  It adds no optimizer messages to the conversation.
- A PR carries provenance in its existing factory status/details area. No comment is created for
  every retrieval or memory write.
- Start forms and the corresponding CLI/MCP start options expose `without_recall`. A true baseline is
  an evaluation option, not a misleading label on an evolved factory run.
- The explanation drawer has five compact views: **Lesson**, **Evidence**, **Evaluation**, **Diff**,
  and **History**. It shows supporting and contradicting outcomes, source PR/check links, exact scope,
  artifact diff, samples/intervals, learning spend, and rollback controls. It never exposes private
  chain-of-thought.

### Learning home

The page is a quiet inspection and administration surface with repository/mode/budget controls,
active and quarantined claims, disputes, evaluations, stable/canary variants, validity epochs,
breakers, and benefit-versus-spend reports. Developers can filter by journey stage and see exactly
why a lesson did or did not apply. Metrics never require lesson ids as Prometheus labels.

A weekly digest is sent only when there was a promotion, rollback, breaker transition, unresolved
consequential dispute, or a material benefit/spend result. It never lists every new memory. Optimizer
logs stay in the technical inspection view: evidence ids, retrieval candidates/scores, versions,
tool calls, artifact hashes, evaluation results, and bounded reflection summaries.

### Interface parity

PRs and rooms provide inline provenance and scoped controls. Slack renders compact typed actions.
CLI/MCP expose structured explanation, list/search, dispute, rollback, and start-without-recall
operations for local agents. The Web adds rich graph exploration. All surfaces use the same evidence
ids and API decisions, not separate natural-language interpretations.

## Retention, privacy, and federation

Quarantined candidates expire after 30 days without new evidence; rejected candidates remain as
negative evidence for 90 days by default. Active lessons have no arbitrary universal TTL: 90 days
without use or confirmation makes them dormant pending targeted revalidation. A lesson becomes
`codified` when a durable check/skill replaces its prompt recall. Human-owned policy is not stored as
learned memory and does not decay.

Episodes follow room retention. Minimal sanitized attestations and evaluation manifests preserve the
proof chain afterward: correction type, accepted remediation, scoped paths, PR/check ids, evaluator
decision, and hashes. `forget` deletes or tombstones a lesson, rebuilds retrieval indexes, and
suspends dependents. Personal deletion removes content rather than preserving a user-readable
shadow copy.

Federation requires validation in at least two unrelated repositories, removal of repository-specific
identifiers/code/evidence text, and an abstract procedural claim. The receiving repository gets the
claim and non-sensitive provenance metadata, then performs its own activation proof. Personal memory
never federates. Federation is an organization-admin action, not a side effect of broader retrieval.

## Observability

Go instruments use `agent_learning_*`; the exporter maps them to `maku_learning_*`, with a
`maku_learning_build_info{version} = 1` gauge. `hack/names.sh` and the exporter tests gain the new
family explicitly.

- `maku_learning_lessons_total{repository,stage,kind,status}`
- `maku_learning_retrievals_total{repository,stage,outcome}` (`applied`, `abstained`, `unavailable`, `without_recall`)
- `maku_learning_reflections_total{repository,outcome}`
- `maku_learning_evaluations_total{repository,kind,phase,decision}`
- `maku_learning_promotions_total{repository,kind,outcome}`
- `maku_learning_rollbacks_total{repository,kind,reason}`
- `maku_learning_disputes_total{repository,scope,outcome}`
- `maku_learning_cost_usd_total{repository,worker,model}`
- `maku_learning_breaker_state{repository,scope}`
- `maku_learning_human_rescue_total{repository,class,role,kind}`
- `maku_learning_flow_seconds` (histogram with `repository,phase`) and task-family-level benefit reports derived from the factory's outcome data

Labels never contain lesson/adaptation ids, paths, statements, error text, principals, or raw model
names. Per-lesson usage stays in the learning store. Traces cover reflection, consolidation,
evaluation, promotion, rollback, and outbound calls with ids, stages, closed reasons, and artifact
hashes only.

## Delivery and verification

The target remains the complete `evolve` architecture. Intermediate modes are test and rollout
states, not permission to stop at a lightweight memory product.

1. **Frozen contracts and stable fallback:** strict config, learning schema/roles, four identities,
   journey outbox, recall manifests, run provenance, `off`/`observe`, stable outage behavior, and
   human-owned experiment policies.
2. **Learning and independent proof:** reflection/consolidation, graph lifecycle, evidence views,
   holdout governance, replay/shadow/canary, evaluator/promoter separation, and learning budgets.
3. **Ambient developer experience:** recall/search, `assist`/`without_recall`, explanation drawer,
   scoped disputes, Learning home, typed Slack/CLI/MCP actions, metrics, and digest.
4. **Bounded self-evolution:** immutable prompt/skill/workflow/harness adaptations, test-first code
   proof, live canaries, rollback, validity epochs, adversarial suites, and learning breakers.
5. **Complete advanced behavior:** opt-in personal memory, two-repository federation, long-term net
   value reporting, and sustained external-team evaluation. No stage claims `evolve` until retrieval,
   adaptation, promotion, rollback, and UX all work end to end.

Required proof includes table-driven unit tests, real-PostgreSQL learning-store tests, envtest for
config/RBAC, chart rendering and strict config tests, migration grant/RLS assertions, race-enabled
service tests, Web type/tests, and `task check`. New learning metrics, docs vocabulary, API schemas,
CRDs/deepcopy, and chart values are generated and checked by the same conventions as existing ones.

End-to-end scenarios must demonstrate:

1. A chart-verification correction becomes a quarantined lesson with no influence, passes independent
   evaluation, then appears only in an eligible later run with one-click evidence.
2. `without_recall` produces no prior-lesson content, and a learning outage leaves the same stable
   task behavior byte-for-byte apart from provenance ids.
3. A wrong finding becomes reviewer-calibration evidence only, never implementer guidance.
4. A poisoned source cannot cross repository/personal boundaries, activate a lesson, or modify the
   frozen core, even when it improves the apparent rescue metric.
5. A harness candidate's test fails on the base, passes on the candidate, reaches limited canary,
   and rolls back to the exact previous image/prompt hashes on a regression.
6. A model upgrade suspends only affected learning, and a scoped breaker returns a weak optimizer to
   `observe` without interrupting ordinary tasks.

## Operational and research caveats

This is a substantial subsystem: four isolated process roles, a learning schema, immutable artifact
registry, evaluation corpus, additional model spend, and new UX/API surface. The difficult parts are
causal attribution, holdout quality, evaluator drift, and proving value after replay/shadow/canary
cost. PostgreSQL and exact/lexical retrieval are sufficient initially; a graph database, vector
platform, online RL, or model-weight training is not justified by this design.

The architecture deliberately preserves a stable factory and a complete audit path so that the
feature can conclude `observe` or `off` for repositories where it does not produce sustained net
DevEx value. Advanced autonomy is contingent on evidence; it is not itself evidence of improvement.
