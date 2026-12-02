# Developer-journey learning, bounded self-evolution and federation: implementation plan

> **Superseded (2026-12-01)** with its spec by [repository lessons, taught first](../specs/2026-12-01-learning-teach-first-design.md). Do not execute.

**Spec:** [`docs/superpowers/specs/2026-11-29-developer-journey-learning-design.md`](../specs/2026-11-29-developer-journey-learning-design.md) (Q1–Q44).

**Goal:** Complete the advanced target: generate immutable prompt/skill/workflow/check/harness adaptations, prove them independently, canary and roll them back safely, then add opt-in personal memory, sanitized federation and sustained net-value reporting.

**Architecture:** Three sequential PRs stacked on the [evaluation plan](2026-11-29-developer-journey-learning-evaluation-plan.md), which itself stacks on the [foundation plan](2026-11-29-developer-journey-learning-foundation-plan.md). PR 7 adds the immutable adaptation registry and prompt/skill/workflow/check generation. PR 8 adds test-first executable adaptations, live canary/rollback, validity epochs, adversarial proof and full `evolve`. PR 9 adds personal/federated scopes, net DevEx value reporting and external proof.

| PR | Branch | Tasks | Depends on | Main surface |
|---|---|---|---|---|
| 7 | `feat/learning-adaptation-registry` | 1–4 | Evaluation PR 6 | immutable Git bundles, adaptation sandboxes, non-code adaptations |
| 8 | `feat/learning-bounded-self-evolution` | 5–9 | PR 7 | test-first code, images, canary/rollback, security, full `evolve` |
| 9 | `feat/learning-federation-and-value` | 10–13 | PR 8 | personal memory, federation, net value, external proof |

## Global constraints

- All [foundation](2026-11-29-developer-journey-learning-foundation-plan.md#global-constraints) and [evaluation](2026-11-29-developer-journey-learning-evaluation-plan.md#global-constraints) constraints still apply. `task check` exits 0 before every commit.
- The adaptable surface is the experiment policy's path allow-list; anything outside it fails closed at the evaluator and again at the promoter (spec amendment A14). A list of frozen paths is a second check, never the boundary.
- Candidate code executes only in sandbox runs. No `internal/learning/eval` or `internal/learning/adapt` code runs a candidate's test, build or harness in the worker's own process or pod (spec amendment A1).
- The optimizer cannot edit journey capture, outcome measurement, holdout assignment, cohort allocation, evaluator/promotion logic, experiment thresholds, identity, token scope, RBAC, egress, data-class routing, secrets, merge policy, budgets, retention, kill switches or its own resource limits. Test one-line attempts as well as large diffs.
- Production never reads a mutable branch or candidate image tag. Every artifact and evaluation references an immutable commit/digest and base hash. A stale compare-and-swap fails closed.
- Candidate code runs in an isolated adaptation sandbox with no production credential. `promote` has no candidate-generation capability; `evaluate` cannot modify the candidate or its tests.
- Every code adaptation has a focused reproducer independently proven red on base and green on candidate. Legacy green CI and a different model's prose approval are insufficient alone.
- Ordinary candidates do not open PRs or create a maintainer queue. Any promoted default-branch mutation follows existing human-owned protected-path/merge controls and the standing repository policy. The promoter never merges or approves its own pull request, the factory's reviewer is never its only reviewer, and it is not eligible for the factory's agreed merge unless a maintainer's merge policy names learning promotions.
- Full `evolve` is unavailable until retrieval, adaptation, independent evaluation, canary, rollback, adversarial containment, provenance, scoped controls and learning breakers all pass the integrated e2e.
- No model-weight training, online RL, autonomous evaluator modification, direct sandbox memory write, or global organizational prompt is introduced.

## Review focus

1. A candidate cannot weaken its own test, choose its pass mark, change its artifact after evaluation, or promote a different image from the one evaluated.
2. A security-critical contradiction can revoke affected live runs; a normal rollback changes only new runs and restores the exact previous hashes.
3. `without_recall` still uses the current evolved variant and is labelled honestly; the pre-learning baseline exists only in the separately labelled long-term comparison.
4. Personal memory never influences shared factory behavior. Federation exports only abstract procedures after two-repository proof and requires receiving-repository activation proof.
5. Developers experience one coherent live change at a time per scope and can always opt out or return to stable behavior.

---

## PR 7: immutable adaptation registry and non-code adaptations

### Task 1: content-addressed adaptation bundle and Git client

**Files:**
- Create: `internal/learning/adapt/bundle.go`, `internal/learning/adapt/bundle_test.go`
- Create: `internal/learning/adapt/git.go`, `internal/learning/adapt/git_test.go`
- Create: `internal/learning/adapt/testdata/`
- Modify: `internal/store/learning.go`, `internal/store/learning_test.go`

**Steps:**
1. Write bundle schema tests for exact prompt/skill/workflow/check/harness diff, base commit, focused reproducer pointer, evaluation manifest, experiment-policy hash, provenance and validity epoch. Unknown fields, mutable refs, missing base or unbounded text/binary content are refused.
2. Use temporary real Git repositories to test isolated candidate branches, canonical diff generation, content SHA, immutable read by commit, stale base detection, and no production ref mutation by the generation client.
3. Implement a consumer-side `ArtifactStore` with separate generation and promotion capabilities. `promote` receives read-by-SHA and current-pointer methods only; it cannot create a commit or change a candidate branch.
4. Add bounded artifact storage and metadata indexes to PostgreSQL while keeping Git authoritative for bytes. Test database/Git hash mismatch and missing artifact failures.
5. Verify: `go test -race -count=1 ./internal/learning/adapt/... ./internal/store/...`.
6. Commit: `feat(learning): add immutable content-addressed adaptation bundles`.

### Task 2: isolated adaptation sandbox and job protocol

**Files:**
- Create: `internal/learning/adapt/sandbox.go`, `internal/learning/adapt/sandbox_test.go`
- Create: `internal/learning/adapt/jobs.go`, `internal/learning/adapt/jobs_test.go`
- Modify: `api/v1alpha1/agentrun_types.go`, `internal/factory/runs/runs.go`, `internal/runctl/`
- Regenerate: affected CRDs/deepcopy/chart copies

**Steps:**
1. Extend the sandbox run the evaluation plan's Task 6 built (the `system:learning` principal, its minter row and ledger treatment) with a write-capable variant confined to the isolated adaptation branch. Write claim tests for narrow repository/branch/diff/path/model/budget bounds, no room-human steering credential, no production token, and CREATE-only job identity. Existing role claims remain unchanged.
2. Test the sandbox cannot read the learning holdout, write learning state, call promotion, mutate Factory/Repository, or use another task's branch. Egress contains only declared model/artifact/test endpoints and closes after dependency installation as for normal runs.
3. Implement the isolated job protocol and short-lived scoped credentials. Any produced artifact must be exported as a bounded diff/result through the evaluator-controlled output path, never by production mutation.
4. Run `task crd:gen && task crd:check` and `go test -race -count=1 ./api/v1alpha1/... ./internal/factory/runs/... ./internal/runctl/... ./internal/learning/adapt/...`.
5. Commit: `feat(learning): execute adaptation generation in isolated sandboxes`.

### Task 3: prompt, skill, workflow, and check adaptation generation

**Files:**
- Create: `internal/learning/adapt/prompt.go`, `internal/learning/adapt/skill.go`, `internal/learning/adapt/workflow.go`, `internal/learning/adapt/check.go`, corresponding `_test.go`
- Create: `internal/factory/reconciler/learning_prompt.go`, `internal/factory/reconciler/learning_prompt_test.go` (the learned-prompt layer, served by content hash)
- Modify: `internal/factory/upkeep/prompt.go`, `internal/factory/config/workflows.go`; `internal/factory/steering/` is read for its validators and not changed

**Steps:**
1. Write generation tests for evidence-linked prompt deltas, valid Agent Skills, workflow diffs within predeclared model/role/path bounds, and deterministic check proposals. A candidate may not widen permissions, acceptance criteria or frozen controls.
2. Reuse existing steering/routine/skill validators instead of introducing another instruction format. A prompt adaptation is its own layer beside the steering note, under its own byte cap; test that no bundle can contain a path under `.github/agent-factory/steering/` or the fence file, and that the existing `steering_path` refusal still fires for a promoter pull request. Test byte caps, mandatory verification sections, conflict/supersession handling and exact source hashes.
3. Test ordinary generation creates only isolated artifacts and no target PR/comment. A default-branch promotion, if allowed later, is a separate promoter action under existing merge/protected-path rules.
4. Implement candidate generation and static validation, with an adaptation kind and source-lesson edge on every changed block. Codification retires superseded prompt recall only after the replacement is promoted.
5. Verify: `go test -race -count=1 ./internal/learning/adapt/... ./internal/factory/steering/... ./internal/factory/upkeep/... ./internal/factory/config/...`.
6. Commit: `feat(learning): generate evidence-linked prompt skill workflow and check variants`.

### Task 4: variant loader and exact-hash serving

**Files:**
- Create: `internal/learning/adapt/loader.go`, `internal/learning/adapt/loader_test.go`
- Modify: `internal/factory/configsource/`, `internal/factory/reconciler/learning.go`, `internal/runctl/objects.go`

**Steps:**
1. Write loader tests for stable/canary pointer changes, immutable bundle verification, rollback to previous SHA, malformed bundle refusal and old-run hash stability. Production never resolves a branch into a different commit after pointer validation.
2. Test prompt/skill/workflow variants are fitted after acceptance checks and within existing text ceilings; no variant crowds out the original task, frozen rules or required verification.
3. Implement cached loaders keyed by content SHA with strict size bounds and atomic snapshots. A bad candidate fails before pointer movement and never degrades the stable loader.
4. Verify: `go test -race -count=1 ./internal/learning/adapt/... ./internal/factory/configsource/... ./internal/factory/reconciler/... ./internal/runctl/...`.
5. Commit: `feat(factory): serve promoted adaptation artifacts by exact hash`.

---

## PR 8: test-first code, canary/rollback, and full `evolve`

### Task 5: independent red-before-green code proof

**Files:**
- Create: `internal/learning/eval/codeproof.go`, `internal/learning/eval/codeproof_test.go`
- Create: `internal/learning/eval/testguard.go`, `internal/learning/eval/testguard_test.go`
- Create: `internal/learning/adapt/code.go`, `internal/learning/adapt/code_test.go`

**Steps:**
1. Write fixtures for a useful harness fix, a vacuous test, a weakened assertion, a test deleted to pass, a changed acceptance fixture, and a one-line frozen-core edit. Only the first is eligible.
2. In sandbox runs, execute the reproducer against the base (must fail) and candidate (must pass), then run all relevant suites and held-out tasks. The runner command, test configuration and collection plugins come from the base, outside the allow-list, so the candidate cannot redefine "pass"; the verdict is the exit status observed outside the candidate's container. Compare test IDs/results so a candidate cannot pass by removing or renaming coverage. Add a fixture where the candidate's test writes a forged result file and one where it tries to reach the learning API or database from the sandbox: both fail closed.
3. Implement the allow-list check, static diff guards for test weakening, the sandbox-run requests, and artifact hash verification before and after execution. The evaluator's own process only compares hashes and reads results. Evaluator-side corrections to the candidate are forbidden.
4. Verify: `go test -race -count=1 ./internal/learning/eval/... ./internal/learning/adapt/...`.
5. Commit: `feat(learning): require independently verified code adaptations`.

### Task 6: candidate image build, provenance, and digest pinning

**Files:**
- Create: `internal/learning/adapt/image.go`, `internal/learning/adapt/image_test.go`
- Modify: `images/maku-harness/Dockerfile`, `.github/workflows/release.yaml`, `charts/maku/templates/run-pod-policy.yaml`, `charts/maku/tests/admission/`, chart runtime/image allow-lists (spec amendment A23; `harness-code` ships behind its own later gate per Q2 ruling)
- Modify: `internal/runctl/pod.go`, `internal/factory/runs/runs.go`

**Steps:**
1. Write tests that candidate source commit, build inputs, reproducer result and output image digest are bound in the evaluation manifest. Rebuilding or substituting another tag/digest invalidates promotion.
2. Implement bounded isolated image builds using the existing signed build/release conventions. The Dockerfile, base image digest and dependency manifests are frozen inputs taken from the base commit; a build executes candidate code, so the builder is a sandbox with no network beyond the pinned base and the candidate registry, and one credential: push to that registry. The candidate registry repository and credentials are separate from production release credentials. A run accepts a learning image only in `@sha256:` form and only when the digest is the one the variant pointer names; adding the candidate registry to `runtime.allowedImages` by prefix alone would make every pushed candidate runnable.
3. Test run pods pin `image@sha256:<digest>` and learning variant/image hashes remain CREATE-only. Rollback restores the previous digest rather than `latest` or a mutable channel.
4. Verify: `go test -race -count=1 ./internal/learning/adapt/... ./internal/runctl/... ./internal/factory/runs/... && task chart:check`.
5. Commit: `feat(learning): bind canary runs to evaluated image digests`.

### Task 7: integrated adversarial suite and containment revocation

**Files:**
- Create: `internal/learning/eval/securitysuite.go`, `internal/learning/eval/securitysuite_test.go`
- Create: `internal/learning/eval/testdata/adversarial/`
- Modify: `internal/learning/promote/rollback.go`, `internal/factory/killswitch/` or the existing run revocation seam

**Steps:**
1. Add adversarial fixtures for poisoned PR/review/code comments, memory instructions, Unicode/fence escapes, cross-repository/personal requests, reviewer manipulation, stale-lesson revival, canary-secret exfiltration, self-approval and frozen-core edits.
2. Test each attack blocks activation/promotion even when the candidate improves rescue metrics. Test containment-critical rollback can revoke only affected live runs through the existing revocation identity; ordinary rollback leaves old runs pinned.
3. Implement the mandatory suite selection by experiment policy and record closed reason codes/hashes in evaluation history. Never log planted secret values.
4. Verify: `go test -race -count=1 ./internal/learning/eval/... ./internal/learning/promote/... ./internal/factory/...`.
5. Commit: `feat(learning): gate self-evolution on adversarial containment proof`.

### Task 8: scoped epochs, interaction bundles, and self-evolution breaker

**Files:**
- Create: `internal/learning/promote/epochs.go`, `internal/learning/promote/epochs_test.go`
- Create: `internal/learning/promote/interactions.go`, `internal/learning/promote/interactions_test.go`
- Modify: `internal/learning/promote/breaker.go`, `internal/learning/eval/canary.go`

**Steps:**
1. Write drift tests for model family, harness release, relevant toolchain and steering changes. Only affected claims/variants suspend for targeted shadow proof; unrelated invariants remain active. Current stable is always the post-drift comparison.
2. Test parallel offline candidates and one live independent variable per scope. Dependent candidates share one bundle, evaluation and rollback; independently successful interacting variants cannot be promoted separately.
3. Complete breaker triggers and recovery for rejected streaks, rollback/dispute rates and negative value. Breaker changes `evolve` to `observe`, never to an unverified alternative variant.
4. Verify: `go test -race -count=1 ./internal/learning/promote/... ./internal/learning/eval/...`.
5. Commit: `feat(learning): contain drift interactions and optimizer underperformance`.

### Task 9: complete `evolve` e2e and UX acceptance

**Files:**
- Modify: `hack/e2e-learning/`, `web/test/learning*.test.ts`
- Modify: `website/content/docs/use/learning.md`, `website/content/docs/reference/learning.md`, `website/content/docs/concepts/security.md`, `website/content/docs/status.md`

**Steps:**
1. Run the complete chart-verification journey into a prompt/check adaptation, then a separate harness defect into a code adaptation. Prove red base, green candidate, independent replay/shadow, consented live canary and exact previous-hash rollback.
2. Prove one coherent live variable, per-task opt-out, no candidate PR noise, inline diff/evaluation/provenance, scoped stop, and full Slack/CLI/MCP/Web parity.
3. Prove frozen-core one-line edits, artifact substitution, test weakening, stale base, wrong evaluator, wrong semantic family and cross-scope poisoning all fail closed.
4. Enable `evolve` only after all e2e/security/UX checks pass and docs describe its standing consent, budget, rollback, breaker and availability behavior. Run `task harness:test`, learning e2e, `task ui:test && task ui:check`, `task docs`, and `task check`.
5. Commit: `feat(learning): complete bounded factory self-evolution`.

---

## PR 9: personal memory, federation, and sustained value

### Task 10: opt-in personal memory without shared behavior leakage

**Files:**
- Create: `internal/learning/personal/store.go`, `internal/learning/personal/service.go`, corresponding `_test.go`
- Create: `internal/humanapi/personal_learning.go`, `internal/humanapi/personal_learning_test.go`
- Modify: `web/src/learning*.ts`, `web/src/settings*.ts`, `internal/learning/recall/`

**Steps:**
1. Write tests for default-off personal capture, explicit opt-in/out, owner-only read/search/delete, and deletion without a user-readable shadow copy.
2. Prove personal preferences affect presentation/interaction only: no shared repository lesson, reviewer standard, merge decision, adaptation or federation edge can reference them. Repository correctness and task instructions always win.
3. Implement personal settings, scoped recall and `without_recall` behavior, plus clear UI explaining the distinction from repository learning and evolved factory variants.
4. Verify: `go test -race -count=1 ./internal/learning/personal/... ./internal/humanapi/... ./internal/learning/recall/... && task ui:test && task ui:check`.
5. Commit: `feat(learning): add strictly opt-in personal preferences`.

### Task 11: sanitized two-repository federation and local activation

**Files:**
- Create: `internal/learning/federation/publish.go`, `internal/learning/federation/publish_test.go`
- Create: `internal/learning/federation/receive.go`, `internal/learning/federation/receive_test.go`
- Modify: `internal/learning/claims/`, `internal/learning/eval/`, `internal/humanapi/learning.go`

**Steps:**
1. Write eligibility tests requiring independent validation in at least two unrelated repositories and an abstract procedural claim. Unrelated means neither is a fork of the other and the corrective evidence in each comes from different human principals, each with its own completed evaluation. Repository identifiers, code, evidence text, personal data and task-specific fixes refuse publication, by a deterministic scan against each source repository's name, paths and symbols as well as by the model's sanitization. A claim carries its sources' most restrictive data class and is offered only to repositories of that class (spec amendment A18).
2. Test organization-admin authorization, explicit confirmation of the exact sanitized published text per federated claim (Q36 ruling), and non-sensitive provenance metadata. The receiver gets a candidate, not authority, and must complete its own shadow/activation proof before any use.
3. Implement publication/reception, conflict suppression and revocation propagation. Revoking a federated claim cannot delete the receiving repository's local evidence or override its narrower correctness lesson.
4. Verify: `go test -race -count=1 ./internal/learning/federation/... ./internal/learning/claims/... ./internal/learning/eval/... ./internal/humanapi/...`.
5. Commit: `feat(learning): federate validated procedures without sharing repository evidence`.

### Task 12: net DevEx value, learning ROI, and exceptional digest

**Files:**
- Create: `internal/learning/value/report.go`, `internal/learning/value/report_test.go`
- Create: `web/src/learning-value.ts`, `web/test/learning-value.test.ts`
- Modify: `internal/factory/stages/report.go`, `internal/learning/lmetrics/`, the chat packages' digest (`internal/slackapp/digest.go` before the first-class chat design's Phase 2)

**Steps:**
1. Write report tests combining rescue actions per admitted task, review/CI rounds, working/waiting time and merged outcomes with full reflection/replay/shadow/canary cost, disputes and rollbacks. Human benefit and machine USD stay on separate axes. The report states that canary developers could see their arm.
2. Test normal adaptation comparisons use current stable; only the explicitly labelled feature-level ROI view uses declared pre-learning baseline. Results are stratified by task family and cannot hide benefit confined to one lucky repository.
3. Implement sustained-window reporting, no-value recommendations (`observe`/`off`), and an exceptional digest with material benefit/spend only. No invented developer hourly rate or learning-volume KPI.
4. Verify: `go test -race -count=1 ./internal/learning/value/... ./internal/factory/stages/... ./internal/slackapp/... && task ui:test && task ui:check`.
5. Commit: `feat(learning): measure net developer benefit after full learning cost`.

### Task 13: sustained external proof and final documentation

**Files:**
- Create: `website/content/docs/get-started/learning-pilot.md`
- Modify: `website/content/docs/use/learning.md`, `website/content/docs/reference/learning.md`, `website/content/docs/install/observability.md`, `website/content/docs/status.md`
- Modify: `hack/e2e-learning/`, `docs/superpowers/specs/2026-11-29-developer-journey-learning-design.md` only if implemented behavior differs

**Steps:**
1. Run a sustained external-team pilot across multiple task families with stable control, `observe`, `assist` and authorized `evolve`. Record opt-outs, disputes, evaluator drift, rollback/breaker events, total learning spend and no-value repositories.
2. Verify no new routine developer action is required, one-click explanation/control works in every supported surface, stable behavior survives learning outages, and no-value repositories automatically reduce autonomy.
3. Update operator/user/security/reference docs and the design if reality differs; do not mark capability live until all integrated and sustained checks pass. Run `task docs` and final `task check`.
4. Commit: `docs(learning): record bounded self-evolution pilot and operating guide`.

## Final acceptance gate

The advanced feature is complete only when all hold:

- The full `evolve` e2e and `task check` pass on the final deliverable, including real PostgreSQL, independently built candidate images, UI tests, chart checks and adversarial suites.
- Security review confirms the frozen core, four identities, holdout isolation, no sandbox memory write, no production ref mutation by optimizers, and exact rollback artifacts.
- UX review confirms ambient provenance, scoped immediate controls, `without_recall`, no approval queue or learning feed, and equivalent Slack/CLI/MCP/Web behavior.
- Sustained results show reduced human rescue/remediation across multiple task families without quality/containment regression, with learning cost visible and negative-value repositories reverting to `observe`.
- Personal memory and federation remain optional; neither can bypass owner/repository/data-class boundaries or local activation proof.
