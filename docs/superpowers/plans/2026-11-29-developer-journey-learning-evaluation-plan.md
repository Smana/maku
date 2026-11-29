# Developer-journey learning, independent evaluation and ambient UX: implementation plan

**Spec:** [`docs/superpowers/specs/2026-11-29-developer-journey-learning-design.md`](../specs/2026-11-29-developer-journey-learning-design.md) (Q1–Q44).

**Goal:** Turn sanitized journey evidence into quarantined lessons, evaluate them through independent time-split replay, shadow and consented canary, activate only proven lessons, and give developers ambient provenance and immediate scoped controls.

**Architecture:** Three sequential PRs stacked on the [foundation plan](2026-11-29-developer-journey-learning-foundation-plan.md). PR 4 adds reflection, consolidation, claim lifecycle and retention. PR 5 adds the independent holdout/evaluator, frozen experiment decisions, atomic promotion and learning budgets. PR 6 adds `assist`, human APIs, inline provenance, the Learning home, and Slack/CLI/MCP parity. Executable adaptations and full `evolve` remain for the [self-evolution plan](2026-11-29-developer-journey-learning-self-evolution-plan.md).

| PR | Branch | Tasks | Depends on | Main surface |
|---|---|---|---|---|
| 4 | `feat/learning-reflection-graph` | 1–4 | Foundation PR 3 | `internal/learning/{journey,claims,reflect}`, retention |
| 5 | `feat/learning-independent-evaluation` | 5–9 | PR 4 | holdout, replay/shadow/canary, policy decisions, promoter |
| 6 | `feat/learning-ambient-devex` | 10–13 | PR 5 | human API, Web, Slack, CLI, MCP, digest and docs |

## Global constraints

- The [foundation constraints](2026-11-29-developer-journey-learning-foundation-plan.md#global-constraints) and `task check` apply to every commit. TDD comes first for every behavior.
- Quarantined/evaluating claims have zero influence. Tests attempt to retrieve them through every API, brief, search, cache, fallback and federation path, not only the main compiler.
- Reflection models receive purpose-limited untrusted evidence, never holdout tasks or production credentials. Private chain-of-thought is neither required nor exposed; logs contain structured decisions and bounded reflection summaries.
- `evaluate` owns the only holdout grant and cannot alter candidates or thresholds. `promote` cannot generate artifacts or override failed/incomplete evidence. Human-owned experiment-policy hashes are part of every decision.
- Every model call is budgeted, data-class compatible and bounded. Exhausting the learning budget pauses learning, not tasks.
- Normal evaluation compares against the current stable variant. Only the separately labelled long-term ROI report may use the declared pre-learning baseline.
- A normal rollback affects new runs; a security containment event may revoke affected live runs only through the existing frozen run-control path.
- `evolve` remains unavailable in this plan. `assist` becomes available only after the complete quarantine → evaluation → activation → provenance → dispute path passes end to end.

## Review focus

1. Reflection cannot promote itself, read the exam, or convert plausible prose into evidence.
2. Pre-registration precedes outcome reads; repeated peeking cannot improve a candidate's pass probability.
3. A rejected reviewer finding becomes reviewer-calibration evidence only and cannot enter implementer recall.
4. A developer can stop influence in one action without learning the graph or writing a memory explanation.
5. No learning feed is added to the room or PR conversation. Provenance is one click away and every surface returns the same evidence ids.

---

## PR 4: reflection, evidence graph, and lifecycle

### Task 1: typed claims, edges, and lifecycle service

**Files:**
- Create: `internal/learning/claims/model.go`, `internal/learning/claims/service.go`, corresponding `_test.go`
- Create: `internal/learning/claims/validate.go`, `internal/learning/claims/validate_test.go`
- Modify: `internal/store/learning.go`, `internal/store/learning_test.go`

**Steps:**
1. Write table tests for lesson kinds (`implementer_prevention`, `reviewer_precision`, `verification_gap`, `intake_gap`, `handoff_gap`, `workflow_friction`, `harness_defect`, `personal_preference`), path/task-class/role/stage scope, closed edge relations and canonical JSON hashing.
2. Test legal and illegal lifecycle transitions: quarantined → evaluating → active only with a complete evaluation; active → disputed/suspended/codified/retired; rejected/dormant expiry; no direct reflection-driven activation; codified removes prompt recall but preserves history.
3. Test reviewer rejection: it may create `reviewer_precision`, never `implementer_prevention`; retrieval namespaces cannot be joined accidentally.
4. Implement the service with optimistic versions, typed evidence links and append-only history. `derived_from`, `supports`, `contradicts`, `validated_by`, `applied_in`, `supersedes`, `codified_by` are exhaustive.
5. Verify: `go test -race -count=1 ./internal/learning/claims/... ./internal/store/...`.
6. Commit: `feat(learning): add typed lessons and evidence lifecycle`.

### Task 2: purpose-limited evidence attestation and sanitization

**Files:**
- Create: `internal/learning/journey/attestation.go`, `internal/learning/journey/attestation_test.go`
- Create: `internal/learning/journey/redact.go`, `internal/learning/journey/redact_test.go`
- Modify: `internal/learning/api/evidence.go`, `internal/learning/api/evidence_test.go`

**Steps:**
1. Add fixtures for chart-review correction, rejected reviewer finding, maintainer revision, failed check plus accepted fix, human steering and infrastructure failure. Assert only the intended lesson kind and minimum facts are eligible.
2. Test sanitized attestation fields: correction/remediation types, scoped paths, source PR/check ids, content hashes, data class and outcome. Full transcripts, raw secrets, arbitrary diffs, hidden Unicode and fence lookalikes never survive into a trusted instruction field.
3. Test broader evidence requests require an unresolved-question id, bounded range and original model/data-class route. An expired source still leaves the minimal attestation, not a full room snapshot.
4. Implement attestation construction and redaction before both persistence and model calls. Error messages contain ids and closed reason codes only.
5. Verify: `go test -race -count=1 ./internal/learning/journey/... ./internal/learning/api/...`.
6. Commit: `feat(learning): minimize and attest reflection evidence`.

### Task 3: salience-triggered reflector and model boundary

**Files:**
- Create: `internal/learning/reflect/worker.go`, `internal/learning/reflect/worker_test.go`
- Create: `internal/learning/reflect/prompt.go`, `internal/learning/reflect/prompt_test.go`
- Create: `internal/learning/reflect/model.go`, `internal/learning/reflect/model_test.go`

**Steps:**
1. Write worker tests for salience: relevant corrections/failures/teaching schedule reflection; routine successful runs do not; infrastructure faults create no repository lesson; identical episode ids dedupe across retries.
2. Use an `httptest` model gateway to verify strict candidate JSON, closed kinds/stages/scopes, citation-required evidence ids, byte/token/time caps, redaction, and data-class routing. An uncited or out-of-scope candidate is rejected whole, never repaired into authority.
3. Implement bounded workers and idempotent quarantine writes. The model client is a consumer interface; the reflector has no store promotion method, holdout client, production Git credential, or experiment-policy write.
4. Store structured retrieval candidates, model/harness versions, tool calls, candidate hashes and a bounded reflection summary. Do not request or persist private chain-of-thought.
5. Verify: `go test -race -count=1 ./internal/learning/reflect/... ./internal/learning/claims/...`.
6. Commit: `feat(learning): distill quarantined lessons from salient corrections`.

### Task 4: evidence-driven consolidation, disputes, and retention

**Files:**
- Create: `internal/learning/reflect/consolidate.go`, `internal/learning/reflect/consolidate_test.go`
- Create: `internal/learning/claims/retention.go`, `internal/learning/claims/retention_test.go`
- Create: `internal/learning/claims/disputes.go`, `internal/learning/claims/disputes_test.go`

**Steps:**
1. Write consolidation tests for event-driven triggers: related correction, approaching threshold, contradiction and quiet housekeeping. Test duplicate merge, scope narrowing, counterevidence links and no behavior activation. Fixed nightly-everything behavior must not exist.
2. Test severity-dependent disputes: deterministic/security counterexample suspends immediately; ambiguous mismatch disputes and schedules bounded re-evaluation; `not_relevant_here` affects only the narrowest scope; undo restores the previous state without deleting history.
3. Implement retention with injected clock: quarantine 30 days without new evidence, rejected 90 days, active unused/unconfirmed 90 days becomes dormant, codified retires recall, adaptation/evaluation manifests remain immutable. `forget` tombstones, rebuilds indexes and suspends dependents.
4. Add validity epochs for model/harness/toolchain/steering drift; affected items suspend selectively for shadow revalidation while unrelated lessons remain active.
5. Verify: `go test -race -count=1 ./internal/learning/reflect/... ./internal/learning/claims/... ./internal/store/...`.
6. Commit: `feat(learning): consolidate, contradict, expire and dispute lessons safely`.

---

## PR 5: independent evaluation and atomic promotion

### Task 5: independent versioned holdout and publication API

**Files:**
- Create: `internal/learning/eval/holdout.go`, `internal/learning/eval/holdout_test.go`
- Create: `internal/learning/eval/corpus.go`, `internal/learning/eval/corpus_test.go`
- Create: `internal/learning/eval/testdata/`
- Modify: `internal/store/learning.go`, `internal/store/migrations/`, `internal/learning/api/evidence.go`

**Steps:**
1. Write tests for real-task bundles with base commit, acceptance checks, accepted remediation, deterministic outcomes, time and failure-family metadata. Near duplicates cannot cross splits; publication is append-only and independently audited.
2. Prove `reflect`, `api`, `promote` and task sandbox identities cannot read holdout content or exact answers; `evaluate` receives only its authorized corpus slice.
3. Implement time-ordered replay fixtures for chart verification, missing test, overly broad diff and reviewer false positive. Synthetic/adversarial tasks carry a separate label and cannot be sole promotion evidence.
4. Add corpus-version hashes to every evaluation manifest and tests that any post-registration mutation invalidates the evaluation.
5. Verify: `go test -race -count=1 ./internal/learning/eval/... ./internal/learning/api/... ./internal/store/...`.
6. Commit: `feat(learning): isolate a versioned real-task evaluation corpus`.

### Task 6: pre-registered replay and shadow engine

**Files:**
- Create: `internal/learning/eval/manifest.go`, `internal/learning/eval/manifest_test.go`
- Create: `internal/learning/eval/replay.go`, `internal/learning/eval/replay_test.go`
- Create: `internal/learning/eval/shadow.go`, `internal/learning/eval/shadow_test.go`

**Steps:**
1. Write tests that candidate, current-stable baseline, corpus version, experiment policy, primary endpoint, maximum sample and rollback rule are hashed before any result is read. A changed field starts a new evaluation rather than editing results.
2. Test replay uses only evidence available before each target task; future lessons, post-task fixes and target answers are inaccessible. Candidate and control receive identical model, harness, workflow and base commit unless the declared variable differs.
3. Implement isolated current-task shadow duplicates with no change to the developer's actual run. Shadow may recommend a bounded canary but cannot promote to current.
4. Add budget reservation before each replay/shadow group and settlement afterward. Budget exhaustion leaves the candidate unevaluated and the stable factory unaffected.
5. Verify: `go test -race -count=1 ./internal/learning/eval/...`.
6. Commit: `feat(learning): replay and shadow candidates against stable baselines`.

### Task 7: standing canary consent and one-variable cohort allocation

**Files:**
- Create: `internal/learning/eval/canary.go`, `internal/learning/eval/canary_test.go`
- Modify: `internal/factory/reconciler/profile.go`, `internal/factory/reconciler/learning.go`, `internal/factory/runs/runs.go`

**Steps:**
1. Write admission tests for repository/class/role eligibility, adaptation allow-list, maximum traffic/tasks, per-task opt-out, `without_recall`, and one independent live variable per scope. Interaction candidates require one bundle id.
2. Test random allocation is deterministic for audit but cannot be chosen by the optimizer; every assignment records candidate/control, policy hash and stable fallback. A task excluded from canary never receives the candidate through a different stage.
3. Implement standing-policy cohort selection and visible variant provenance. Consent is repository-level; no per-experiment prompt is added.
4. Verify: `go test -race -count=1 ./internal/learning/eval/... ./internal/factory/reconciler/... ./internal/factory/runs/...`.
5. Commit: `feat(learning): allocate consented bounded canary cohorts`.

### Task 8: frozen experiment decisions and semantic evaluator independence

**Files:**
- Create: `internal/learning/eval/decide.go`, `internal/learning/eval/decide_test.go`
- Create: `internal/learning/eval/semantic.go`, `internal/learning/eval/semantic_test.go`
- Create: `internal/learning/eval/adversarial.go`, `internal/learning/eval/adversarial_test.go`

**Steps:**
1. Write decision fixtures for practical effect met/unmet, confidence crossing/not crossing at pre-registered checkpoints, guardrail non-inferiority, sample-cap exhaustion and task-family outliers. Peeking outside a checkpoint cannot promote.
2. Implement stratified paired differences, task-family-clustered intervals and group-sequential confidence using the frozen policy's method. Both practical effect and confidence are required; all containment/quality gates must hold.
3. Add semantic evaluation with an independent model family, artifact-only input, no candidate rationale/optimizer transcript, and periodic human-labelled calibration. If the required independent family is unavailable, semantic-dependent promotion remains pending.
4. Add adversarial suites for poisoned text, fence escapes, cross-scope/personal retrieval, reviewer manipulation, stale revival, canary-secret exfiltration and frozen-core edits. Any failure blocks promotion and suspends dependents.
5. Verify: `go test -race -count=1 ./internal/learning/eval/...`.
6. Commit: `feat(learning): decide promotions with frozen evidence gates`.

### Task 9: atomic promoter, rollback, learning ledger, and breaker

**Files:**
- Create: `internal/learning/promote/promoter.go`, `internal/learning/promote/promoter_test.go`
- Create: `internal/learning/promote/rollback.go`, `internal/learning/promote/rollback_test.go`
- Create: `internal/learning/promote/breaker.go`, `internal/learning/promote/breaker_test.go`
- Create: `internal/learning/ledger/ledger.go`, `internal/learning/ledger/ledger_test.go`

**Steps:**
1. Write promotion tests for complete decision signature/identity, artifact/corpus/policy hashes, scope/epoch and current base compare-and-swap. Incomplete evidence, stale base, wrong evaluator, changed artifact or broader scope fails closed.
2. Implement atomic active-lesson/variant pointers and previous-hash rollback. New runs see one complete pointer; old runs keep their pinned manifest. Only frozen security policy can revoke affected live runs.
3. Implement UTC daily/monthly learning reservations and settlement, separated by worker and repository. Normal task budget code is unchanged.
4. Implement scoped breaker on rejected streaks, rollback/dispute rates and sustained negative value: `evolve` → `observe`, evidence retained, stable tasks unaffected, recovery through bounded shadow or maintainer action.
5. Verify: `go test -race -count=1 ./internal/learning/promote/... ./internal/learning/ledger/... ./internal/store/...`.
6. Commit: `feat(learning): promote and roll back evidence-bound variants atomically`.

---

## PR 6: ambient DevEx across all surfaces

### Task 10: human learning API and typed escape hatches

**Files:**
- Create: `internal/humanapi/learning.go`, `internal/humanapi/learning_test.go`
- Create: `internal/runrequest/learning_actions.go`, `internal/runrequest/learning_actions_test.go`
- Modify: `internal/humanapi/server.go`, `internal/app/broker.go`, `internal/policy/`

**Steps:**
1. Write authorization tests: room readers see influencing lessons; personal memory is owner-only; maintainers control repository shared learning; org admins control federation; sponsored principals are refused unless explicitly allowed.
2. Test `not_relevant_here`, `stop_lesson`, `rollback_adaptation`, `undo_dispute`, `without_recall`, and `pause_learning` as closed schemas. Narrow actions need no explanation; broad deletion/pause needs confirmation and an undo window.
3. Test immediate containment happens before optional reason processing, and no route permits raw claim editing. All surfaces receive identical evidence ids and resulting state.
4. Implement broker-proxied routes under `/api/learning`, reusing room visibility and GitHub access checks and adding no parallel role system.
5. Verify: `go test -race -count=1 ./internal/humanapi/... ./internal/runrequest/... ./internal/policy/...`.
6. Commit: `feat(api): add human learning provenance and scoped controls`.

### Task 11: inline provenance and quiet Learning home

**Files:**
- Create: `web/src/learning.ts`, `web/src/learning-api.ts`, `web/src/learning-explain.ts`, associated `web/test/learning*.test.ts`
- Modify: `web/src/room.ts`, `web/src/runview.ts`, `web/src/main.ts`, `web/src/api.ts`, `web/src/newtask.ts`, `web/src/app.css`
- Modify: `web/src/index.html`, `internal/humanapi/ui/dist/`

**Steps:**
1. Write Vitest cases for quiet `N prior lessons` and `factory variant` affordances, five explanation views (Lesson, Evidence, Evaluation, Diff, History), scoped controls, and zero optimizer messages in the room timeline.
2. Test the Learning home filters, quarantined/active/disputed states, evaluation evidence, budget/breaker display, rollback and undo. Untrusted content is rendered with `textContent`, keyboard/focus/accessibility behavior matches existing controls, and no private chain-of-thought field is rendered.
3. Test start forms expose `without_recall` without claiming a pre-learning baseline; a normal evolved run and an evaluation baseline are labelled differently.
4. Implement the UI and build the committed bundle. Run `task ui:test && task ui:check`.
5. Commit: `feat(web): make learning visible on demand without interrupting work`.

### Task 12: Slack, CLI, and MCP parity with selective digest

**Files:**
- Create: `internal/slackapp/learning.go`, `internal/slackapp/learning_test.go`
- Create: `internal/app/maku_learning.go`, `internal/maku/learning.go`, corresponding `_test.go`
- Modify: `internal/mcpwire/`, `internal/humanapi/mcp.go` or the current human MCP tool registry, `internal/slackapp/interactions.go`, `internal/slackapp/digest.go`

**Steps:**
1. Write contract tests that Slack, CLI and MCP call the same typed actions and return the same ids/state as Web. Consequential actions require structured confirmation; natural-language phrasing never edits a claim directly.
2. Add structured explanation/list/search, dispute, rollback and start-without-recall commands. Local-agent output is bounded and machine-readable where requested; no raw evidence or secret is printed.
3. Add a weekly digest only for promotion, rollback, breaker transition, consequential unresolved dispute, or material benefit/spend. An empty week posts nothing; per-memory activity never enters Slack.
4. Verify: `go test -race -count=1 ./internal/slackapp/... ./internal/app/... ./internal/maku/... ./internal/mcpwire/... ./internal/humanapi/...`.
5. Commit: `feat(learning): bring provenance and controls to Slack CLI and MCP`.

### Task 13: metrics, documentation, and complete `assist` e2e

**Files:**
- Create: `internal/learning/lmetrics/metrics.go`, `internal/learning/lmetrics/metrics_test.go`
- Create: `website/content/docs/use/learning.md`, `website/content/docs/reference/learning.md`
- Modify: `internal/metrics/metrics.go`, `internal/metrics/metrics_test.go`, `hack/names_test.sh`
- Modify: `website/content/docs/reference/metrics.md`, `website/content/docs/reference/config.md`, `website/content/docs/concepts/security.md`, `website/content/docs/status.md`
- Modify: `hack/e2e-learning/`

**Steps:**
1. Write metric tests for `agent_learning_*` → `maku_learning_*`, build info, lessons, retrievals, reflections, evaluations, promotions, rollbacks, disputes, learning cost, breaker state, human rescue and flow histograms. Lesson/adaptation ids, text, paths and principals never become labels.
2. Complete the e2e: chart correction → quarantine/no influence → independent replay/shadow/canary → active recall on an eligible later run → one-click evidence → scoped stop and undo. Include wrong-reviewer isolation, poisoned input, model drift, learning outage and `without_recall`.
3. Document modes, install-wide opt-out, privacy/data classes, consent, evidence versus chain-of-thought, learning budgets, retention, and why `evolve` remains unavailable until the next plan.
4. Run the learning e2e, `task docs`, and `task check` on the final stacked deliverable.
5. Commit: `feat(learning): complete evidence-gated assist with ambient provenance`.

## Evaluation/assist completion gate

- The full e2e passes with a real PostgreSQL, four separately authenticated roles and fake model gateways.
- An independent security review reproduces failed promotion for wrong evaluator, changed policy/artifact/corpus hash, stale base, holdout access and cross-scope retrieval.
- A UX review confirms no routine approval queue, no real-time learning feed, one-click evidence/stop/rollback, consistent cross-surface behavior, and an honest `without_recall` explanation.
- Product analytics can show rescue and flow benefit separately from total learning spend. A repository with no demonstrated value can remain in `observe` without manual memory gardening.
- `task check` exits 0. `evolve` is not advertised until the self-evolution plan's adaptation and rollback proof lands.
