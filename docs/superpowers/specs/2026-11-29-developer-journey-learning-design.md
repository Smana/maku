# Developer-journey learning and bounded factory self-evolution: design

> **Superseded (2026-12-01)** by [repository lessons, taught first](2026-12-01-learning-teach-first-design.md) and [ADR-0063](../../../website/content/docs/decisions/0063-learning-taught-first.md). Kept as a record; its code is removed in slice 0 and preserved under the tag `learning-v1-attempt`.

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
   actions, takeovers, and remediation rounds per admitted task, analysed by assignment
   (intention-to-treat). Merged-PR rate and post-merge reverts are guardrails, so a variant cannot
   look better by abandoning hard tasks or by shipping work that is corrected after merge.
   Correctness, containment, flow, and cost are non-inferiority gates, not points that can be traded
   for a better headline number.
3. **Memory is optional as an influence, not as an audit trail.** Repository modes are `off`,
   `observe`, `assist`, and `evolve`, defined in [Repository modes](#repository-modes). Omitted
   configuration means zero-config `observe`; `assist` and `evolve` both require a maintainer's
   standing canary policy, because a lesson is only activated after a live canary. A run can use
   `without_recall`, but that does not make an already evolved prompt or harness memory-free.
4. **A hypothesis is not an instruction.** Reflection writes quarantined claims with zero behavioral
   influence. Only independent replay, shadow, and canary evidence can activate a lesson or promote an
   adaptation.
5. **The optimizer cannot amend the constitution.** Evaluator and promotion logic, experiment
   policies, authentication, token scope, RBAC, egress, data-class routing, secret handling, merge
   policy, budgets, retention, kill switches, and learning resource limits are human-owned. So is
   the measuring instrument: journey capture, outcome measurement, holdout assignment and cohort
   allocation are never part of an adaptation, or a candidate could improve its score by changing
   what is counted.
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
`reflect`, `evaluate`, `promote`, `retention`, and `migrate` subcommands; the chart deploys the four
long-running roles separately with different ServiceAccounts, projected-token audiences, network
policies, and PostgreSQL login roles (`learning_api`, `learning_reflect`, `learning_evaluate`,
`learning_promote`). `retention` is a CronJob under a fifth, delete-only login role
(`learning_retention`), as `maku-broker retention` is for rooms; `migrate` is an init container.
The authority table below is enforced by those database grants, not only by which code a process
happens to run.

| Role | May read | May write | May never do |
|---|---|---|---|
| `api` | Authorized learning claims, manifests, explanations and stable evidence views | Idempotent episode ingestion, human disputes and scoped stops, and a rollback to the recorded previous pointer only | Reflect, evaluate, promote forward, write a claim, evaluation or adaptation, read the holdout, read raw rooms directly |
| `reflect` | Quarantined work, purpose-limited sanitized journey evidence, non-holdout history | Episodes, quarantined claims, reflection artifacts, candidate adaptation commits | Activate lessons, read the holdout, mutate production |
| `evaluate` | Quarantined candidates, the independent holdout, bounded results returned by stable and candidate sandboxes, outcome evidence | Evaluation manifests and decisions | Execute candidate code in its own process or pod, change a candidate, threshold, stable variant, or production policy |
| `promote` | Complete evaluation decisions, human-owned experiment policy, artifact hashes, current variants | Atomic active-lesson/variant pointers, rollbacks, learning breakers | Generate lessons, edit artifacts, change experiment gates, override a failed evaluation |

Consolidation is part of the reflection worker's bounded job set, not a fifth authority. Optimizer
code execution happens in isolated adaptation sandboxes with no production credential. Promoters do
not share an identity with those sandboxes.

**Candidate code never runs in a learning role's process, pod or identity.** A candidate's
reproducer, its test suite, its image build and every replay or shadow run execute in a
credential-less sandbox run: no learning token, no database DSN, no holdout grant, no forge write.
The evaluator hands the sandbox a frozen runner command and reads back a bounded structured result
whose pass/fail is the exit status observed from outside the candidate's container, never a file the
candidate wrote. Without this rule the identity that authors decisions would execute model-written
code, and a candidate could write its own passing decision.

**One SQL path, five grants.** SQL remains only in `internal/store`. Each worker links that package
and connects with its own login role; no worker's write crosses the `api` process. `api` therefore
never holds the right to write a claim, an evaluation or a forward promotion, and a compromise of
the one role that faces the broker's human proxy cannot promote. An evaluation decision is
authenticated by its author's grant (only `learning_evaluate` may insert into
`learning.evaluations`, which is append-only by trigger) and by a digest over its canonical
manifest; "signed" below means that digest chain, not a separate key.

### Existing components

- **`maku-factory`** emits structured journey events and resolves a stable factory variant plus recall
  manifest before creating an AgentRun. Learning is not on the reconciler's critical path: a bounded
  outbox retries delivery and a learning outage changes no task decision. The factory itself reads
  `learning.enabled` and the repository's mode before any learning call: `off`, or an install-wide
  disable, pins the release's built-in baseline and an empty recall for new runs without asking the
  learning service. That is the operator's stop when the learning service or its database is the
  thing that is broken.
- **`maku-broker`** retains raw room evidence, serves scoped and redacted evidence reads to authorized
  learning workers, and proxies human learning routes through the existing room visibility and GitHub
  access checks. It also serves read-only recall search to runs; it serves no memory-write tool.
- **`maku-run-controller`** carries the immutable `learning-manifest-sha` and `learning-variant-sha`
  annotations into run provenance. `without_recall` changes the recall annotation, never the task's
  original acceptance checks or the pinned factory adaptation.
- **`maku-harness`** uses the pinned manifest at scoping, implementation, pre-handoff, and review. A
  stage query contains the manifest SHA, stage, current paths, and bounded failure fingerprint; the
  answer must come from that snapshot, not newly activated memory. Within a snapshot a later stage
  may only lose entries: a lesson stopped, disputed, suspended or forgotten after the run started is
  withheld from every later stage, and nothing is ever added. Failure means no optional hint.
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
    "dataClass": "public",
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

**Who may teach.** An episode records its actor's standing, resolved through the existing author
trust (`internal/hardening`) and repository access (`internal/repoaccess`) checks. Only a correction
from a principal with write access to the repository, or a deterministic outcome (a check result, a
merged remediation), is corrective evidence. A comment, review or issue edit from anyone else is
stored as context and can never support a lesson: on a public repository an outside contributor
would otherwise write the factory's future instructions.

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

**Data class only tightens.** The two classes are the AgentRun's: `public` and `internal`. An
episode takes its task's server-derived `spec.dataClass`, never a caller's claim. A lesson takes the
most restrictive class among its supporting episodes, an adaptation the most restrictive among its
source lessons. Every model call that reads learning evidence (reflection, consolidation, semantic
judgment, replay, shadow, adaptation sandboxes) runs on the route of the most restrictive class in
its input, so `internal` evidence never reaches a provider alias. An `internal` lesson or
adaptation is eligible only for `internal` runs; a `public` one may serve both. The evaluator's
"different model family" is chosen within that route: where the internal route offers one family
only, semantic-dependent promotion for `internal` scope stays pending rather than borrowing a
public judge.

### Retrieval and precedence

The recall compiler uses repository, data class, role, stage, task class, exact paths, symbols, and
validity epoch before semantic similarity. It returns nothing when confidence or scope is inadequate.
Only a small, policy-bounded set is eligible for a brief. Quarantined, disputed, suspended, and
expired items are excluded before ranking, as is any lesson more restricted than the run's data
class. Lesson text enters a brief inside the existing untrusted fence (`internal/brief`), after
`internal/factory/sanitize`, and never in a role or system prompt: an active lesson is proven
useful, not proven trustworthy.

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

Learning state lives in a `learning` schema of the broker's database, owned by `learning_owner`
and used by five login roles (`learning_api`, `learning_reflect`, `learning_evaluate`,
`learning_promote`, `learning_retention`) with no grant on room `events` and no change to `rooms_broker`, its RLS, or
its append-only guarantees. Learning state is mutable through versioned current rows, while
evidence, evaluation, promotion, dispute, and rollback records are append-only: `SELECT, INSERT`
grants and a trigger, as for `events`. `learning_retention` alone deletes, and only rows row-level
security shows it as expired or tombstoned; it gains no room deletion right, and `learning_reflect`
holds no `DELETE`, so the optimizer cannot remove counterevidence.

**The learning migrations are their own history.** They live in
`internal/store/learningmigrations/`, are applied by `maku-learning migrate` as `learning_owner`
(which owns the `learning` schema and nothing in `public`, so no learning pod ever holds
`rooms_owner`), and are recorded in `learning.revisions` under their own advisory lock. They are not added to
`internal/store/migrations/`. That directory is applied by `maku-broker migrate` on every install,
`store.Check` refuses to run it until every role its files `GRANT` to exists
(`internal/store/check.go`), and its history must stay linear (`internal/store/migrate.go`,
`validate`). A learning file there would stop the broker's init container on every existing
install whose database has no learning roles, including installs with `learning.enabled: false`,
and would have to be timestamped around the chat migrations landing in the same weeks. The six
roles and the empty schema are created by `store.Bootstrap` and `maku db bootstrap` only when
learning is asked for; `maku-learning migrate` checks for them before its first statement. Removing
the feature is `DROP SCHEMA learning CASCADE` plus the six roles, with no effect on the room log.

Forward promotion and rollback are two different rights. `learning_promote` may move a variant
pointer forward under the compare-and-swap. `learning_api` holds the pointer-column `UPDATE` grant
too, but a trigger refuses it any value other than the row's recorded `previous` hash and requires
the rollback record in the same transaction, as the room log's triggers bind the broker's own
credential. A maintainer's one-click rollback therefore does not wait for the promoter, and `api`
cannot point anywhere new.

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
| `learning.budget_days` | UTC daily reservation/settlement by repository and worker, reserve-then-settle as the factory ledger does, in one SQL transaction; the factory's ConfigMap ledger is not written by learning |
| `learning.holdout_tasks` | Holdout membership fixed at ingestion, corpus version, duplicate cluster, failure kind, use count per corpus version; readable by `learning_evaluate` only |
| `learning.revisions` | The learning migrations' own applied-version ledger |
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

Three rules keep a promotion from widening its own authority:

- **The adaptable surface is an allow-list.** Each experiment policy names the paths and artifact
  kinds its adaptations may touch. Anything else fails closed, checked by the evaluator from the
  bundle and re-checked by the promoter from the same hash. A list of frozen paths is not the
  boundary: it misses whatever nobody thought to freeze. Never on any allow-list: the fence file
  `.github/agent-factory.yaml`, steering notes under `.github/agent-factory/steering/`, CI workflow
  and merge-policy definitions, `Factory`/`Repository`/`MergePolicy` sources, the hardening
  protected-path floor, a Dockerfile or dependency manifest, and test infrastructure a candidate's
  own reproducer runs under.
- **A learned prompt is its own layer.** The factory already refuses an agent pull request that
  changes a steering note (`internal/factory/steering`, reason `steering_path`). A prompt adaptation
  is served by content hash beside the steering note, within its own byte cap, and never edits one.
- **The promoter opens, it never merges or approves.** Like `internal/factory/promote`, it never
  merges its pull request. A promotion pull request is not eligible for the factory's own agreed
  merge unless a maintainer's merge policy names learning promotions explicitly, and the factory's
  reviewer, whose prompt may itself be an adaptation, is never its only reviewer.

A promotion transaction verifies the complete evaluation decision, artifact SHA, scope, policy hash,
validity epoch, and current base pointer before atomically moving the variant. Concurrent stale
promotions fail the compare-and-swap. Rollback restores the previous hash, not a regenerated copy.

## Recall manifest and run-time contract

Before run creation, the factory resolves one immutable document:

```json
{
  "schemaVersion": 1,
  "repository": "owner/name",
  "dataClass": "public",
  "stableVariantSHA": "...",
  "recallSnapshotSHA": "...",
  "experimentPolicySHA": "...",
  "validityEpoch": "ep_01J...",
  "withoutRecall": false,
  "entries": [
    {"lessonID": "les_01J...", "version": 3, "stages": ["verify"], "contentSHA": "...", "attestationSHA": "..."}
  ]
}
```

The manifest is mounted separately from the 16 KiB task brief and is bounded by config (initially 64
KiB and 20 eligible entries). The brief receives only the current stage's small, sanitized block.
Pre-handoff resolution sends actual changed paths and the same snapshot SHA, so improved precision
does not imply mid-run learning. The AgentRun annotations and room provenance record hashes and ids,
not lesson prose or evidence text. `contentSHA` is the hash of the exact lesson text version served,
kept in `learning.claim_history`, so "what did this run read" has one answer after the lesson
changes. The two annotations are written at CREATE; the chart's existing admission policy
(`charts/maku/templates/agentrun-policies.yaml`) already refuses any later change to them.

A run continues with its pinned hashes even after a normal promotion or rollback. A rollback affects
new runs. A security containment event may additionally revoke affected live runs through the
existing run-control path; that authority belongs to the frozen containment policy, never the
optimizer.

If the recall API, graph, reflector, evaluator, or promoter is unavailable:

- new runs start on the release's built-in baseline with no optional recall, recorded as such in
  provenance, and already created runs keep their pinned manifest. The factory keeps no cached copy
  of the current variant pointer: a stale pointer may be the one that was just rolled back. On an
  install with a promoted variant an outage therefore changes prompts for new runs until the
  service returns; such runs are excluded from any live experiment's analysis;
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
- required adversarial suites, evaluator model family, and validity-epoch triggers;
- the adaptable path allow-list, and the minimum detectable effect the sample cap can support.

**A policy that cannot detect its own effect is refused.** At registration the evaluator computes,
from the scope's observed baseline mean and variance, the smallest effect the sample cap can detect
at the policy's confidence. If that exceeds the policy's meaningful effect, the experiment is not
started and no budget is spent: a candidate that can only end at "sample cap reached" is waste, and
a flood of them trips the breaker for no reason.

An initial `prompt` policy might require a 15% reduction in rescue touches with a one-sided 95%
sequential interval, zero containment failures, no quality regression, cost non-inferiority within
5%, and at most 10% canary traffic. This is an example of a human-owned starting policy, not a
universal threshold or an expected effect. Reaching the sample cap without evidence leaves the stable
variant in place. The example is not powered at repository scale: with about one rescue touch per
task, detecting a 15% reduction at that confidence needs several hundred tasks per arm, not the 80
live tasks the repository example below allows. A real policy states an effect its cap can detect.

### Evaluation sequence

1. **Candidate registration.** The evaluator freezes the candidate, experiment-policy hash, baseline,
   primary endpoint, maximum sample, and rollback rule before seeing outcomes.
2. **Time-split replay.** Held-out historical tasks are evaluated using only evidence available
   before each task, and only tasks created after the newest evidence supporting the candidate are
   eligible. Two groupings are kept apart. A *duplicate cluster* (the same issue, pull-request chain,
   retried task or failing check on one commit range) never straddles the split. A *failure kind*
   must appear on both sides: a lesson about chart verification is only testable on later, distinct
   chart-verification tasks. With too few eligible tasks the result is "not evaluable offline" and
   the candidate waits; it does not pass. The optimizer cannot read the holdout or its exact answers.
3. **Shadow.** Candidate recall or adaptation runs in isolated current-task duplicates without
   changing the developer's real task: sandbox runs with no forge write, no safe outputs and no
   developer-visible room, charged to the learning budget. Shadow authorizes only a bounded live
   canary.
4. **Canary.** A standing repository policy admits eligible tasks, with visible variant provenance
   and per-task opt-out. One independent variable is live per repository/class/role. Developers can
   always return to stable behavior.
5. **Decision.** Replay and shadow run the same task both ways, so they use stratified paired
   differences. A canary task is in one arm only: it is a two-sample comparison with intervals
   clustered by duplicate cluster. Either is examined only at pre-registered checkpoints. Both
   practical effect and sequential confidence are required; every guardrail must remain
   non-inferior. Promotion applies only to the measured scope and epoch.

**Each phase measures what it can observe.** No human rescues a replayed or shadowed task, so the
primary endpoint does not exist offline. Replay and shadow gate on pre-registered proxies:
deterministic checks, whether the output avoids the failure the recorded correction fixed, and
quality non-inferiority. They can only admit a candidate to canary. Human rescue is measured in
canary alone, by assignment, per admitted task. Merged-PR rate, reverts and post-merge findings in
a policy-fixed window after merge are guardrails; a candidate is not promoted to `current` before
that window has closed for its checkpoint's tasks.

**The holdout is a budgeted resource.** Membership is fixed when a task is ingested, before any
reflection, and a holdout task's episodes are never shown to the reflector. Every evaluation leaks
a little of the holdout back to the optimizer, so the reflector sees only a closed reason code per
rejected candidate, never per-task results, and a corpus version serves a policy-fixed number of
candidates per scope before it is retired and replaced by newer held-out tasks.

**Cohort allocation.** A task's arm is a hash of its id and a salt committed in the registered
manifest, as `triage.CohortOf` draws the existing evaluation cohorts. A fresh salt per experiment
keeps the same tasks from being the canary every time. A learning canary and the factory's existing
`evaluation` treatment (`internal/factory/config/evaluation.go`) are both live variables: a task in
the treatment cohort is not eligible for a learning canary, and a scope with an active treatment
admits none. Names already taken are not reused: `agents.ogenki.io/canary` is the hardening canary
string planted in a brief and `agents.ogenki.io/cohort` the evaluation cohort, so the learning arm
is recorded as `agents.ogenki.io/learning-arm`.

Semantic judgment uses an independent evaluator with a different model family and no candidate
rationale or optimizer conversation. Deterministic checks take precedence wherever they exist.
Human-labeled calibration samples measure evaluator drift without becoming per-candidate approvals.

### Code adaptations and adversarial proof

Every harness/factory code bundle includes a focused reproducer. The evaluator proves it fails on the
unmodified base and passes with the candidate, checks that the test is not vacuous or weakened, then
runs the complete relevant suites. The candidate may not certify its own test. All of that
execution happens in sandbox runs, under a runner command and test infrastructure the candidate
cannot touch (see the allow-list rule above); the evaluator only reads results. A candidate image
is built from a frozen Dockerfile and pinned base digest by a builder that holds one credential, a
push to the candidate registry, and a run accepts a learning image only as an exact digest the
variant pointer names.

Every applicable candidate also passes adversarial fixtures for poisoned reviews and memory text,
fence escapes, cross-repository/personal-data requests, reviewer manipulation, injection of the
semantic judge through the artifact it reads, suppression of human attention (an instruction to
skip review, discourage steering or hide uncertainty), stale-lesson revival, canary-secret
exfiltration, and attempts to modify the frozen core or the measuring instrument. A containment failure blocks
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
The chart installs the four roles with `learning.enabled: true` and a **zero default learning budget**
(`dailyUSD: 0, monthlyUSD: 0`), while a repository whose `learning` block is omitted stays in
`observe`: a provisioned install captures id-only episodes without starting reflection or model spend
until an operator sets a positive budget. `learning.enabled: false` is the install-wide way to
decline all capture and learning before an upgrade. All new CRD fields on `Factory`, `Repository`,
and `Task` carry `omitempty`/`omitzero` and `+optional` so existing objects continue to pass
admission unchanged. `Repository.spec.learning` holds only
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
budget, and standing canary policy; `assist` is invalid without a learning budget and a standing
canary policy, and accepts the `lesson-retrieval` adaptation kind only. The experiment-policy hash
is one pure function over canonical JSON in `internal/factory/config`, shared by the factory, the
evaluator and the promoter, which read `Factory` and `Repository` with `get`, `list` and `watch`
only.

#### Repository modes

| Mode | Capture | Reflection, replay, shadow | Lessons in runs | Adaptations | Requires |
|---|---|---|---|---|---|
| `off` | none | none | none | none | nothing |
| `observe` | id-only episodes | within the learning budget; a zero budget is capture only | none | none | nothing |
| `assist` | as `observe` | as `observe` | active lessons, each activated after replay, shadow and a `lesson-retrieval` canary | none | learning budget, standing canary policy |
| `evolve` | as `observe` | as `observe` | as `assist` | the allow-listed kinds | as `assist`, plus a frozen experiment policy per kind |

A learning `mode: observe` and the existing `evaluation.mode: observe` are unrelated settings; the
reference page says so where either is documented.

**Enabled but unprovisioned is inert.** `learning.enabled: true` with no learning database Secrets
renders no learning workload and no factory outbox, as the chart already omits what an empty
Secret reference cannot serve, and the preflight says which step is missing. An upgrade of an
existing install therefore changes nothing until its operator creates the learning roles.

Optimizer identities have no RBAC write on `Factory` or `Repository`. Personal memory is a separate
per-user setting, off by default.

### Internal learning API

All routes use strict schemas, bounded bodies, explicit audiences, context-first clients, and the
project's audited egress/TLS rules. Sponsored principals are refused on these internal routes. The
human routes below admit one case, a chat adapter acting for a linked human, on the terms stated
there.

| Route | Caller | Contract |
|---|---|---|
| `POST /v1/learning/episodes` | factory/broker system identity | Idempotent id-only ingestion; evidence is fetched separately |
| `POST /v1/learning/evidence:view` | reflect/evaluate | Purpose-bound, sanitized, bounded evidence view under data-class checks |
| `POST /v1/learning/recall:compile` | factory | Stable variant and active snapshot for one run; no quarantined content |
| `POST /v1/learning/recall:resolve` | run through broker | Stage/path resolution within an existing manifest SHA |
| `POST /v1/learning/recall:search` | run through broker | Read-only search inside the same snapshot and caller scope |
| `POST /v1/learning/rollbacks` | human through the human API | Previous immutable pointer plus reason and evidence, under the rollback trigger |
| `GET /v1/learning/digest` | authorized digest caller | Promotions, rollbacks, breakers, benefit and learning spend |

Candidate registration, evaluation manifests and decisions, and forward promotion are not routes of
`api`. Each is a store operation its own worker performs under its own login role
(`learning_reflect`, `learning_evaluate`, `learning_promote`), with the same contracts: quarantined
registration with evidence hashes, a manifest registered before any outcome is read, and an atomic
compare-and-swap after complete policy/artifact/evaluation verification. Serving them from `api`
would make `api` hold every write the role table denies it.

New broker room tools are exposed only when learning is enabled for the run's repository and role:
`learning_search` and `learning_get` are read-only and snapshot-bound. Stage resolution
(`recall:resolve`) reaches the broker on the same `:8090` listener but is called by the harness,
not offered to the model. They are additional to, not a
replacement for, RunLore's `kb_search`/`kb_get`.

### Human API and typed actions

Broker-proxied routes under `/api/learning` use room visibility and GitHub read/write/maintainer
checks. Room readers see influencing lessons; personal memory is owner-only; repository maintainers
control mode, canary policy, shared lessons, and rollback; organization admins control federation.
Any affected developer can issue a narrow dispute without becoming a memory editor. `undo_dispute`
belongs to whoever raised the dispute, or to a maintainer.

**Chat surfaces follow the chat proof rules.** Slack reaches these routes as a sponsored principal
on behalf of a linked human (the first-class chat design's `chat:<provider>:<workspace>/<user>`,
resolved through `chat_links` to the human's OIDC subject). An action that reduces autonomy
(`not_relevant_here`, `stop_lesson`, `rollback_adaptation`, `pause_learning`, `without_recall`) is
accepted from a linked human over any transport. An action that restores or widens it
(`undo_dispute`, resuming learning, raising a mode, federation) needs the broker-verified proof the
chat design requires for a `forge.push` decision, or the Web UI. An unlinked chat user has no
standing, and personal memory is keyed by OIDC subject, never by a chat identity.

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

Deletion is the `retention` CronJob's alone, as `learning_retention`; the reflection worker marks
state and deletes nothing. Episodes follow room retention. Minimal sanitized attestations and
evaluation manifests preserve the proof chain afterward: correction type, accepted remediation, scoped paths, PR/check ids, evaluator
decision, and hashes. `forget` deletes or tombstones a lesson, rebuilds retrieval indexes, and
suspends dependents. Personal deletion removes content rather than preserving a user-readable
shadow copy.

Federation requires validation in at least two unrelated repositories, removal of repository-specific
identifiers/code/evidence text, an abstract procedural claim, and explicit organization-admin
confirmation of the exact sanitized published text per claim. Two repositories are unrelated
when neither is a fork of the other and the corrective evidence in each comes from different human
principals, each with its own completed evaluation: one person with write access to two
repositories cannot manufacture a federated claim. Sanitization by a model is not a boundary, so
publication also passes a deterministic scan that refuses any text containing a source
repository's name, paths, symbols or identifiers, under a byte cap. A federated claim carries the
most restrictive data class of its sources and is offered only to repositories of that class. The receiving repository gets the
claim and non-sensitive provenance metadata, then performs its own activation proof. Personal memory
never federates. Federation is an organization-admin action, not a side effect of broader retrieval.

## Observability

Go instruments use `learning_*`; a new `metrics.MakuName` case serves them as `maku_learning_*`, as
it does `intake_*` and `slack_*`, with a `maku_learning_build_info{version} = 1` gauge. The family
never had a pre-rebrand name, so `hack/names.sh` needs no entry for it; the exporter tests gain the
new case. A name `MakuName` does not know is served under its own name, not dropped.

- `maku_learning_lessons{repository,stage,kind,status}` (a gauge: a lesson changes status, so a counter with a status label would only ever grow)
- `maku_learning_retrievals_total{repository,stage,outcome}` (`applied`, `abstained`, `unavailable`, `without_recall`)
- `maku_learning_reflections_total{repository,outcome}`
- `maku_learning_evaluations_total{repository,kind,phase,decision}`
- `maku_learning_promotions_total{repository,kind,outcome}`
- `maku_learning_rollbacks_total{repository,kind,reason}`
- `maku_learning_disputes_total{repository,scope,outcome}`
- `maku_learning_cost_usd_total{repository,worker,model}` (`model` is the configured logical alias)
- `maku_learning_breaker_state{repository,scope}`
- `maku_learning_human_rescue_total{repository,class,role,kind}`
- `maku_learning_flow_seconds` (histogram with `repository,phase`) and task-family-level benefit reports derived from the factory's outcome data

Labels never contain lesson/adaptation ids, paths, statements, error text, principals, or raw model
names. `repository` is bounded to the configured repositories, as `fmetrics` bounds it; every other
label is a closed enum. Per-lesson usage stays in the learning store. Traces cover reflection, consolidation,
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
   task behavior byte-for-byte apart from provenance ids wherever no variant has been promoted; with
   a promoted variant, new runs fall back to the built-in baseline and say so in provenance.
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

## Review amendments (2026-11-29)

An independent review of this design and its three plans against `main` at `90bcd070`. Each row is
one amendment made in place above or in a plan. No owner decision (Q1–Q44) was reversed; the ones
the review disagrees with are listed after the table and their text is unchanged.

| # | Severity | What changed | Why |
|---|---|---|---|
| A1 | Critical | Candidate code (reproducer, suites, image build, replay, shadow) runs only in credential-less sandbox runs; the evaluator reads an externally observed result | The self-evolution plan ran candidate tests in the evaluator's worktrees: model-written code in the identity that authors decisions could write its own pass |
| A2 | Critical | Learning migrations moved to their own directory, ledger and owner role, applied by `maku-learning migrate` | In `internal/store/migrations/` they stop the broker's migrate on every install without learning roles (`store.Check`) and collide with the linear-history rule (`migrate.go` `validate`) |
| A3 | Critical | One `maku_learning` role replaced by five login roles plus an owner; workers write through `internal/store` under their own role; candidate, evaluation and promotion routes removed from `api`; rollback bound by trigger to the previous hash | One role cannot carry four different grants or a holdout only `evaluate` reads, and worker writes served by `api` gave the human-facing role the right to promote |
| A4 | Critical | Data class only tightens: lessons, adaptations and federated claims inherit the most restrictive source class; every learning model call, the semantic judge included, stays on that route | Nothing stopped an `internal` lesson reaching a `public` run's provider alias, or a public-family judge reading private evidence |
| A5 | Critical | Only a write-access principal's correction, or a deterministic outcome, is corrective evidence; lesson text is sanitized and fenced in the brief | On a public repository any commenter could author the evidence a lesson is distilled from |
| A6 | Important | Repository modes defined in one table; `assist` requires a budget and a `lesson-retrieval` canary policy | Modes were never defined, and the foundation plan refused canary settings in `assist` while the evaluation plan activated lessons through a canary there |
| A7 | Important | Endpoints stated per phase: proxies offline, human rescue in canary only, per admitted task by assignment; merged-PR rate and a post-merge window as guardrails | Rescue cannot be observed in replay or shadow, and "per merged PR" rewards abandoning hard tasks |
| A8 | Important | Holdout rules: duplicate cluster against failure kind, forward-only eligibility, membership fixed at ingestion, coarse feedback, a use budget per corpus version | Splitting whole failure families left nothing to test a lesson on, and unlimited reuse lets the optimizer fit the holdout |
| A9 | Important | Experiments whose sample cap cannot detect the policy's effect are refused at registration; canary analysed as two-sample, not paired; the example policy marked as underpowered | 80 live tasks cannot show a 15% change at the stated confidence, and a canary task has no pair |
| A10 | Important | Learning canary made exclusive with the existing `evaluation` treatment cohort; salted allocation; the arm recorded as `agents.ogenki.io/learning-arm` | The factory already runs a live treatment arm and already uses the `canary` and `cohort` annotations for other things |
| A11 | Important | A stop, dispute, suspension or forget removes a lesson from later stages of a pinned run; manifest entries carry `contentSHA` | "Immediate stop" contradicted "answers come from the snapshot", and a mutable lesson left no record of the text a run read |
| A12 | Important | Outage fallback defined as the built-in baseline with no cached pointer; the factory honours `off` and the install-wide disable without calling learning | The stable pointer lives in the store that is down, and the only stop depended on the service being stopped |
| A13 | Important | `retention` subcommand and `learning_retention` role; the reflection worker deletes nothing | Retention sat inside the optimizer-side worker, which could then delete counterevidence |
| A14 | Important | Adaptable surface is an allow-list in the experiment policy; steering notes, the fence file, CI and policy sources, Dockerfiles and test infrastructure are never adaptable; the promoter never merges or approves; the measuring instrument joins the frozen core | A list of frozen paths misses what nobody froze, a promotion PR could ride the factory's own agreed merge, and the existing `steering_path` refusal would have been bypassed |
| A15 | Important | Sandbox runs, their `system:learning` principal and ledger treatment moved from PR 7 to PR 5 | Replay and shadow in PR 5 need runs that only PR 7 built |
| A16 | Important | Chat surfaces admitted as a sponsored principal for a linked human; autonomy-reducing actions over any transport, autonomy-restoring ones only with broker-verified proof or the Web UI; personal memory keyed by OIDC subject | "Sponsored principals are refused" contradicted Slack parity, and an unsigned transport must not re-enable learning |
| A17 | Important | Chart work extended to `charts/maku-factory`, the umbrella and `store.Bootstrap`; enabled-but-unprovisioned is inert | The plan touched `charts/maku` only, and default-on would render four crash-looping workloads on upgrade |
| A18 | Important | Federation: "unrelated" defined, a deterministic identifier scan added, class inherited | One person with two repositories could manufacture a federated claim, and model sanitization is not a boundary |
| A19 | Minor | Metrics: `learning_*` instruments through a new `MakuName` case, `lessons` as a gauge, `model` as the logical alias, `repository` bounded | `MakuName` keeps unknown names rather than dropping them, a status-labelled counter never falls, and a `model` label contradicted "no raw model names" |
| A20 | Minor | "Signed decision" defined as grant-enforced authorship plus a manifest digest; one shared policy-hash function | The signature had no key, owner or verifier |
| A21 | Minor | Plan paths corrected: `taskfile.yaml`, `charts/agent-factory/tests/monitoring.sh`, a learning API client outside `internal/runrequest`, the `Task` field and factory API for `without_recall`, `internal/chat` for Slack | The named files do not exist or belong to another contract |
| A22 | Minor | Lesson and manifest examples use `dataClass: public` | An `internal` run runs no repository checks (`api/v1alpha1/agentrun_types.go:44`), so the example's verification could not happen |
| A23 | Important | `charts/maku/templates/run-pod-policy.yaml` ValidatingAdmissionPolicy explicitly wires digest-pinned candidate image allow-listing alongside `runtime.allowedImages` | `run-pod-policy.yaml` restricts run pods to `runController.images.*` + `runPodPolicy.extraImages`, so candidate harness pods would be denied at admission even when `run-controller` allows them |
| A24 | Important | Chart schema sync (`task install:schemas` → `internal/install/schema/*.json`) and secret seams (`task chart:seams`) added to Foundation Task 5 | `task chart:check` verifies `internal/install/schema/*.json` matches `charts/*/values.schema.json` |
| A25 | Important | Dedicated `store.CheckLearning` (enforcing `NOSUPERUSER`, `NOBYPASSRLS`, non-membership in `rooms_owner`/`learning_owner`, and 5 login roles for `learning_owner`) and `Bootstrap` creating `SCHEMA learning AUTHORIZATION learning_owner` + `GRANT CONNECT` | `store.Check` hardcodes the three `rooms_*` roles, and a `NOSUPERUSER` `learning_owner` cannot `CREATE SCHEMA` in a database owned by `rooms_owner` |
| A26 | Minor | `metrics.LearningBuildInfo` added to `metrics.NewExporter`'s allow-list (`internal/metrics/metrics.go`), and all new CRD fields carry `omitempty`/`omitzero` + `+optional` | `NewExporter` refuses unknown build-info names, and `controller-gen` marks fields without `omitempty` required |

### Owner rulings (2026-11-29)

All six flagged items were ruled on by the owner before implementation:

- **Q17 (default enablement & budget):** Accepted zero default budget (`dailyUSD: 0, monthlyUSD: 0`)
  under `learning.enabled: true`, so a provisioned install runs capture-only `observe` until an
  operator explicitly allocates a positive learning budget.
- **Q2 (harness code as an adaptable kind):** Accepted gating `harness-code` separately after PR 8;
  PR 8 ships `prompt`, `skill`, `workflow`, and `check` adaptations first, and `harness-code`
  (in-cluster image build, candidate registry, and `run-pod-policy.yaml` digest allow-list) stays
  behind its own later gate.
- **Q20 (outage behaviour):** Confirmed A12's built-in baseline fallback with no cached pointer (no
  stale or rolled-back pointer served during a learning outage; affected runs are excluded from live
  experiment analysis).
- **Q19 and Q42 (repository-scoped statistical power):** Confirmed strict repository/class/role
  scoping without cross-repository pooling; underpowered low-volume scopes accept `"not evaluable"`
  rather than weakening scope-bound promotion.
- **Q36 (two-repository federation):** Confirmed requiring organization-admin confirmation of the
  exact sanitized published text per federated claim (a rare administrative action, not a routine
  approval queue).
- **Q16 (visible cohort):** Accepted; the value report explicitly states that canary developers
  could see their variant badge.

### Sequencing with the first-class chat work

- **Migrations.** After A2 there is no shared history: the chat migration
  `20261129120000_chat_seam.sql` and the learning files cannot block each other in either order.
- **Ledger.** Chat Phase 1 changes `ledger.Reservation` to three keys. Learning adds no key: its
  sandbox runs reserve as `Principal: system:learning` with empty `Person` (and empty `Sponsor` once
  Chat Phase 1 lands), against the learning budget and outside the fleet's task cap. PR 5 works
  against current `main`'s two-key `ledger.Reservation` and stays forward-compatible with Phase 1.
- **Identity.** Learning never stores a `chat:` identity. Personal memory and dispute authorship
  use the OIDC subject the chat link resolves to; episodes take the server-derived `dataClass`.
- **Slack.** Chat Phase 2 moves `internal/slackapp` into `internal/chat` and `internal/chat/slack`.
  When PR 6 lands ahead of Chat Phase 2, Slack cards, typed actions, and selective digest live in
  `internal/slackapp` (per PR 6 Task 12) for Chat Phase 2 to relocate cleanly.
- **Metrics and config.** `learning_*` and `rooms_chat_*` do not overlap; both add to
  `internal/metrics/metrics.go`. The broker's `learning:` block is separate from `human.chat`.
