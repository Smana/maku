# Required stages settled before the first run — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Apply MergePolicy `requires` classes matched by an issue's `## Files` section at triage (so `plan` and `tests` run before the implementer), stop requeueing tasks backwards when `plan` or `tests` is first seen on the PR diff (recording them unmet so the merge gate hands off with `required_stage_missing`), and count triage-vs-diff agreement once per task in `maku_factory_class_requires_agreement_total{result}`.

**Architecture:** Triage (`internal/factory/reconciler/reconciler.go`, `requires.go`) runs `applyClassRequires` for the predicted class and then for every sorted `requires` class matched by `intake.ProposalPaths(t.Spec.Text)`, narrating which class and path added a stage. On the first diff (`applyLateDiffRequires`), `plan` and `tests` are recorded in `status.profile.requires.unmet` (narrated to both issue and room, never requeueing) while `review` and `judge` are still added late; `applyLateDiffRequires` also emits `agent_factory_class_requires_agreement_total{result}` (served as `maku_factory_class_requires_agreement_total`) via `internal/factory/fmetrics`. No CRD fields are added.

**Tech Stack:** Go (stdlib `testing`, `-race`), OpenTelemetry Go metrics + Prometheus exporter (`internal/metrics.MakuName`), controller-runtime fake client, Hugo docs (`task docs`, `task names`).

**Spec:** [`docs/superpowers/specs/2026-12-09-required-stages-at-triage-design.md`](../specs/2026-12-09-required-stages-at-triage-design.md). Decisions D1–D4 are fixed; assumptions A1–A6 are recorded below.

## Global Constraints

- stdlib `testing` only: no testify, gomock or mockery; hand-written fakes; table-driven `t.Run` with behaviour names.
- TDD: the failing test first, then the least code that passes it. `-race` on every `go test`.
- `task check` must exit 0 at the end (Docker running for the store tests). Lint through `task lint`, never a bare `golangci-lint run`.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- No `fmt.Print*`, `log.*`, `slog.Default()` in library code; `ctx context.Context` first; never store a context in a struct; errors wrap with `%w`.
- Injectable clock: `Now func() time.Time`; no `time.Sleep` outside tests.
- Label values are bounded (`result` in `agree`, `diff_only`, `text_only`, mapped through `oneOf` to `other`); no repository or class label (A6).
- Instruments in `internal/factory/fmetrics` are created with the `agent_factory_` prefix: `metrics.MakuName` renames them to `maku_factory_` on scrape (`internal/metrics/metrics.go:80-81`).
- No CRD schema changes (`ClassRequiresStatus` already carries `By`, `Stages`, `Unmet`, `DiffChecked`); `task crd:check` must stay clean.
- Reader pages under `website/content/docs` pass `task docs` and `task names`: no design ids (`D1`–`D4`, `A1`–`A6`), no cluster names, no status tags, no pre-rebrand `agent_factory_` names.
- Never run a command with `HOME=...` or `env -i`.
- Commits in English, conventional style, one concern each, with no `Co-Authored-By` and no "Generated with" line.

---

## Verified before planning (read in the code)

All line references verified against commit `e747da7a`.

| Question | Answer |
|---|---|
| Where triage applies class `requires` | `internal/factory/reconciler/reconciler.go:1272`: calls `r.applyClassRequires(ctx, cfg, t, profile, d.PredictedClass)` right after `r.profileSpec(cfg, t, name, w)`. `profile` is nil when `triage.Investigates`, `cfg.Investigates(d.Template)`, or `cfg.ReviewsOnly(d.Template)` (`:1262`). |
| How `applyClassRequires` currently behaves | `internal/factory/reconciler/requires.go:96-159`: guards `rc == nil \|\| class == "" \|\| cfg.Investigates(t.Spec.Template)` (missing `cfg.ReviewsOnly(t.Spec.Template)`). Unconditionally overwrites `req.By = class` (`:107`). For `plan`, sets `t.Spec.ScopeMode = ScopeScoper` and `t.Spec.Outcome = OutcomePlanFirst` (`:113-114`). |
| How `## Files` is parsed | `internal/factory/intake/publish.go:403-425`: `intake.ProposalPaths(body string) []string` parses `- \`path\`` lines under `## Files` (max 10 paths, max 200 bytes, rejects leading `/` and `..`, returns `nil` on any malformed line). `internal/factory/reconciler` already imports `internal/factory/intake` (`revised.go:12`, `implement.go:27`). |
| How paths match `requires` classes | `internal/factory/reconciler/requires.go:57-82`: `matchingRequireClasses(rc, paths)` iterates `slices.Sorted(maps.Keys(rc.Classes))`, skips empty `Requires`, `Adopted()`, `Oracle != nil`, and empty `AllowedFiles`, and checks `AllowedFiles`, `NarrowedFiles`, and `!ProtectedFiles`. Returns class names only (not the matched path). |
| How `applyLateDiffRequires` is called | `internal/factory/reconciler/implement.go:1369`: `if requeued, err := r.applyLateDiffRequires(ctx, cfg, t); err != nil \|\| requeued { return err }`. Only call site in the repo. |
| How `applyLateDiffRequires` currently handles `plan` and `tests` | `internal/factory/reconciler/requires.go:267-415`: sets `cr.DiffChecked = true` (`:299`), returns early if `len(classes) == 0` (`:311-313`), requeues to `PhaseQueued` for `plan` (`:325-331`, setting `ScopeMode` only without `OutcomePlanFirst`) and for `tests` when `testPaths` exist (`:364-370`), adds `review`/`judge` in-place, posts `narrate.Room` notes (`:404-409`). |
| How the merge gate handles `Requires.Unmet` | `internal/factory/reconciler/requires.go:419-425` (`missingRequiredStage`) and `internal/factory/reconciler/select.go:119-122` both check `len(Requires.Unmet) > 0` first and return `reasonRequiredStageMissing` (`"required_stage_missing"`), before checking `Scope` or candidate policies. No merge-gate change needed. |
| `ClassRequiresStatus` CRD fields | `api/factory/v1alpha1/task_types.go:567-586`: `By` (`MaxLength=63`), `Stages` (`MaxItems=4`), `Unmet` (`MaxItems=4`), `DiffChecked` (`bool`). No CRD change needed. |
| How `planGate` behaves on `OutcomePlanFirst` | `internal/factory/reconciler/plangate.go:46-51` (`planGateApplies`) holds `OutcomePlanFirst` tasks until approved; `scoper.go:101-105` auto-approves when `r.repo(cfg, t).PlanGateMode() == "auto"`. |
| How factory metrics are registered and renamed | `internal/factory/fmetrics/fmetrics.go`: `Set` struct (`:210`), `New` registers `agent_factory_*` instruments (`:440+`), methods bound labels with `oneOf(...)` (`:173`). `internal/metrics/metrics.go:80-81` renames `agent_factory_*` -> `maku_factory_*` on scrape. Reconciler's consumer interface is `metrics` (`reconciler.go:115-176`) and test fake is `fakeMetrics` (`reconciler_test.go:319`, `pin_test.go:19`). |
| Existing test asserting old late-plan requeue | `internal/factory/reconciler/requires_test.go:115-168` (`TestABoundPolicyRequiringAPlanAddsTheScoperFromTheDiff`) asserts the old requeue-to-scoper behaviour and must be updated for D2. |
| Reader docs to update | `website/content/docs/use/merge-policies.md:248-257`, `website/content/docs/concepts/factory.md:179-215`, `website/content/docs/operate/upgrading.md:1-60`, and `website/content/docs/reference/metrics.md:138` (missing from spec's list). |

## Decisions & Interpretations of the spec

1. **A1 (multiple classes & `Requires.By`):** Triage applies `d.PredictedClass` first, then each class matched by `intake.ProposalPaths(t.Spec.Text)` in sorted class-name order (skipping `d.PredictedClass` if it also matches). `Requires.By` keeps the first class that actually applied a requirement (`if req.By == "" { req.By = class }`); `Requires.Stages` holds the deduplicated union. When `## Files` adds one or more stages, triage queues one `narrate.Event` (`Key: "files-requires"`, `Class: narrate.ClassChanged`) naming every class, its added stages, and its first matched path.
2. **A2 (`plan-first` on `## Files` plan requirement — confirm with owner before merge):** A `plan` stage required via `## Files` runs through the same `applyClassRequires` path as a predicted class, setting `ScopeMode: scoper` and `Outcome: plan-first` so the plan gate holds for `/factory plan approve` unless `workflow.planGate: auto`.
3. **A3 (`applyLatePlanRequires` unchanged):** Kept as-is because it runs before the implementer, with one defensive guard added for `cfg.ReviewsOnly(t.Spec.Template)`.
4. **A4 (single diff read & counter timing):** `applyLateDiffRequires` still reads the diff once (`DiffChecked = true`) and records the D4 counter at that moment — **before** returning early on `len(classes) == 0`, so pure `text_only` tasks are counted.
5. **A5 (absent or unreadable `## Files`):** `intake.ProposalPaths` returns `nil`; triage proceeds as today and D2/D3 apply on the first diff.
6. **A6 (bounded labels):** `agent_factory_class_requires_agreement_total{result}` carries only `result` (`agree`, `diff_only`, `text_only`, else `other`).
7. **D4 set-comparison clarifications (flag to owner in PR #920 review):**
   - **Non-subset overlap** (e.g. triage required `{plan}`, diff requires `{tests}`): `diff_only` takes precedence over `text_only`, because any stage missed at triage is the signal `diff_only` exists to measure.
   - **Triage stage set for D4**: computed as the union of `cfg.RequiredStagesFor(rc, t.Spec.PredictedClass)` and `cfg.RequiredStagesFor(rc, c)` for `c` in `matchingRequireClasses(rc, intake.ProposalPaths(t.Spec.Text))`, matching "when triage or the diff required a stage" and avoiding false `diff_only` counts when `PredictedClass` already supplied the stage without a `## Files` section.
8. **Room + issue narration on unmet late stage (D2):** When `plan` or `tests` is first seen on the diff, `applyLateDiffRequires` queues `narrateLater` (`Key: "required-stage-unmet-<class>-<stage>"`, `Class: narrate.ClassChanged`) for the issue/PR **and** posts a `narrate.Room` note (`key: "required-stage-unmet-<class>-<stage>"`) so both the room and the issue explain the hand-off.

---

## File Structure

| File | Change | Responsibility |
|---|---|---|
| `internal/factory/fmetrics/fmetrics.go` | Modify | Register `agent_factory_class_requires_agreement_total` and add `ClassRequiresAgreement(ctx, result)` |
| `internal/factory/fmetrics/fmetrics_test.go` | Modify | Test `maku_factory_class_requires_agreement_total{result}` vocabulary and `other` clamping |
| `internal/factory/reconciler/reconciler.go` | Modify | Add `ClassRequiresAgreement` to `metrics` interface; call `applyFilesRequires` in `received` after `applyClassRequires` |
| `internal/factory/reconciler/reconciler_test.go` | Modify | Implement `ClassRequiresAgreement` on `fakeMetrics` |
| `internal/factory/reconciler/requires.go` | Modify | Add `matchingRequireClassPaths`, `applyFilesRequires`, `requiresAgreement`; guard `ReviewsOnly` and preserve first `Requires.By`; change `applyLateDiffRequires` to never requeue `plan`/`tests`, narrate unmet to issue+room, and record D4 counter |
| `internal/factory/reconciler/implement.go` | Modify | Update single `applyLateDiffRequires` call site to new `error`-only signature |
| `internal/factory/reconciler/requires_test.go` | Modify | Update old late-plan test for D2; add table-driven tests for triage `## Files`, late diff `plan`/`tests`/`review`/`judge`, gate `Unmet` + `Scope`, and D4 counter |
| `website/content/docs/use/merge-policies.md` | Modify | Document triage `## Files` evaluation and unmet late `plan`/`tests` hand-off |
| `website/content/docs/concepts/factory.md` | Modify | Document how a task gets its required stages at triage and on first diff |
| `website/content/docs/operate/upgrading.md` | Modify | Note behavioural change: late `plan`/`tests` no longer requeue; PR hands off to a maintainer |
| `website/content/docs/reference/metrics.md` | Modify | Document `maku_factory_class_requires_agreement_total{result}` |

---

## Task 1: Add `agent_factory_class_requires_agreement_total` in `fmetrics` and reconciler `metrics`

**Files:**
- Modify: `internal/factory/fmetrics/fmetrics.go`
- Modify: `internal/factory/fmetrics/fmetrics_test.go`
- Modify: `internal/factory/reconciler/reconciler.go`
- Modify: `internal/factory/reconciler/reconciler_test.go`

**Interfaces:**
- Consumes: `internal/metrics.MakuName` (`agent_factory_` -> `maku_factory_` rename already present at `internal/metrics/metrics.go:80-81`).
- Produces: `(*fmetrics.Set).ClassRequiresAgreement(ctx context.Context, result string)`; `reconciler.metrics.ClassRequiresAgreement(ctx context.Context, result string)`.

- [ ] **Step 1: Write the failing metric test.** Add to `internal/factory/fmetrics/fmetrics_test.go`:

```go
func TestClassRequiresAgreementMetric(t *testing.T) {
	ctx := t.Context()
	s, scrape := rig(t, fake.NewClientBuilder().WithScheme(scheme()).Build(), func() bool { return false })
	s.ClassRequiresAgreement(ctx, "agree")
	s.ClassRequiresAgreement(ctx, "diff_only")
	s.ClassRequiresAgreement(ctx, "text_only")
	s.ClassRequiresAgreement(ctx, "invented")
	body := scrape()
	for _, want := range []string{
		`maku_factory_class_requires_agreement_total{result="agree"} 1`,
		`maku_factory_class_requires_agreement_total{result="diff_only"} 1`,
		`maku_factory_class_requires_agreement_total{result="text_only"} 1`,
		`maku_factory_class_requires_agreement_total{result="other"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s\n%s", want, body)
		}
	}
	if strings.Contains(body, "agent_factory_class_requires_agreement_total") {
		t.Errorf("unrenamed agent_factory_ series exposed:\n%s", body)
	}
}
```

- [ ] **Step 2: Run the test and confirm it fails.**

```bash
go test ./internal/factory/fmetrics -run TestClassRequiresAgreementMetric -race -count=1
```

Expected: compile error `s.ClassRequiresAgreement undefined`.

- [ ] **Step 3: Implement the counter in `internal/factory/fmetrics/fmetrics.go`.**
  - Add field `classRequiresAgreement metric.Int64Counter` to `Set` (near `profileAgreement`).
  - Register in `New` (near `s.profileAgreement`):

```go
	s.classRequiresAgreement, err = meter.Int64Counter("agent_factory_class_requires_agreement_total",
		metric.WithDescription("Tasks at their first diff in a repository with class requires, by how triage's required stages compare with the diff's: agree, diff_only or text_only."))
	check(err)
```

  - Add method next to `ProfileAgreement`:

```go
// ClassRequiresAgreement counts once per task at its first diff how triage's required stages
// compare with the diff's: agree, diff_only or text_only.
func (s *Set) ClassRequiresAgreement(ctx context.Context, result string) {
	s.classRequiresAgreement.Add(ctx, 1, metric.WithAttributes(
		attribute.String("result", oneOf(result, []string{"agree", "diff_only", "text_only"})),
	))
}
```

- [ ] **Step 4: Wire the reconciler `metrics` interface and `fakeMetrics`.**
  - In `internal/factory/reconciler/reconciler.go`, add to `type metrics interface` (next to `ProfileAgreement`):

```go
	// ClassRequiresAgreement counts triage's required stages against the first diff's: agree, diff_only or text_only.
	ClassRequiresAgreement(ctx context.Context, result string)
```

  - In `internal/factory/reconciler/reconciler_test.go`, add to `fakeMetrics`:

```go
func (m *fakeMetrics) ClassRequiresAgreement(_ context.Context, result string) {
	m.add("requires_agreement " + result)
}
```

- [ ] **Step 5: Run tests to verify green.**

```bash
go test ./internal/factory/fmetrics ./internal/factory/reconciler -run "TestClassRequiresAgreementMetric|TestOnlyMakuFactoryNamesAreServed" -race -count=1
```

Expected: PASS.

---

## Task 2: Evaluate `## Files` `requires` classes at triage and narrate added stages

**Files:**
- Modify: `internal/factory/reconciler/requires.go`
- Modify: `internal/factory/reconciler/reconciler.go`
- Modify: `internal/factory/reconciler/requires_test.go`

**Interfaces:**
- Consumes: `intake.ProposalPaths(t.Spec.Text)` (`internal/factory/intake/publish.go:403`), `cfg.RequiredStagesFor(rc, class)` (`internal/factory/config/stages.go:189`).
- Produces: `matchedRequireClass` + `matchingRequireClassPaths(rc, paths) []matchedRequireClass`; `(*Reconciler).applyFilesRequires(ctx, cfg, t, profile, predictedClass) error`.

- [ ] **Step 1: Write failing table-driven triage tests in `internal/factory/reconciler/requires_test.go`.**

Add `TestTriageAppliesRequiresFromIssueFiles` covering:
1. `## Files` matches a `requires: [plan]` class other than predicted (`review`) -> `ScopeMode == "scoper"`, `Outcome == "plan-first"`, `Requires.By == "alert-rules"`, `Requires.Stages == ["plan"]`, first narration mentions `alert-rules` and the matched path.
2. Two classes match `## Files` (`alert-rules` requiring `plan`, `infra` requiring `judge`) -> `Requires.By == "alert-rules"` (first in name order), `Requires.Stages` contains both `plan` and `judge`, narration names both classes and their matched paths.
3. Predicted class requires `review` and `## Files` matches `alert-rules` (`plan`) -> `Requires.By` keeps the predicted class, `Requires.Stages` contains both `review` and `plan`.
4. No `## Files` section, unreadable `## Files` section (malformed bullet), adopted class, oracle class, protected path, un-narrowed path -> no stage added, no `files-requires` narration.
5. `ReviewsOnly` task with a `## Files` section matching `alert-rules` -> `ScopeMode` remains `off`, `Outcome` unchanged.

- [ ] **Step 2: Run the new test and verify it fails.**

```bash
go test ./internal/factory/reconciler -run TestTriageAppliesRequiresFromIssueFiles -race -count=1
```

Expected: FAIL (stages from `## Files` are not applied at triage yet).

- [ ] **Step 3: Implement `matchingRequireClassPaths`, fix `applyClassRequires`, and add `applyFilesRequires` in `internal/factory/reconciler/requires.go`.**
  - Import `"github.com/Smana/maku/internal/factory/intake"`.
  - Define:

```go
type matchedRequireClass struct {
	Class string
	Path  string
}

// matchingRequireClassPaths returns sorted classes in rc that declare Requires and match at least
// one path in paths (by AllowedFiles/NarrowedFiles and not ProtectedFiles), paired with the first
// matched path for narration.
func matchingRequireClassPaths(rc *config.Repository, paths []string) []matchedRequireClass {
	if rc == nil || len(paths) == 0 {
		return nil
	}
	var out []matchedRequireClass
	for _, name := range slices.Sorted(maps.Keys(rc.Classes)) {
		cl := rc.Classes[name]
		if len(cl.Requires) == 0 || cl.Adopted() || cl.Oracle != nil || len(cl.AllowedFiles) == 0 {
			continue
		}
		for _, p := range paths {
			if !matchesAnyRE(cl.AllowedFiles, p) {
				continue
			}
			if len(cl.NarrowedFiles) > 0 && !matchesAnyRE(cl.NarrowedFiles, p) {
				continue
			}
			if len(cl.ProtectedFiles) > 0 && matchesAnyRE(cl.ProtectedFiles, p) {
				continue
			}
			out = append(out, matchedRequireClass{Class: name, Path: p})
			break
		}
	}
	return out
}

func matchingRequireClasses(rc *config.Repository, paths []string) []string {
	ms := matchingRequireClassPaths(rc, paths)
	if len(ms) == 0 {
		return nil
	}
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.Class
	}
	return out
}
```

  - Update `applyClassRequires`:
    - Guard `rc == nil || class == "" || cfg.Investigates(t.Spec.Template) || cfg.ReviewsOnly(t.Spec.Template)`.
    - Preserve first `req.By`: `if req.By == "" { req.By = class }`.
    - Track and return `added []string, err error` (stages actually added to `t`'s spec/profile, e.g. `plan` when `ScopeMode != ScopeScoper || Outcome != OutcomePlanFirst`, `review` when template lacked `reviewer`, `judge` when loop had no `JudgeModel`, `tests` when `TestFirst` flipped from false to true).
  - Add `applyFilesRequires(ctx, cfg, t, profile, predictedClass string) error`:
    - Guard `!hasClassRequires(rc) || cfg.Investigates(t.Spec.Template) || cfg.ReviewsOnly(t.Spec.Template)`.
    - Compute `matches := matchingRequireClassPaths(rc, intake.ProposalPaths(t.Spec.Text))`.
    - For each `m` in `matches`: skip if `m.Class == predictedClass`; call `added, err := r.applyClassRequires(ctx, cfg, t, profile, m.Class)`; if `len(added) > 0`, append a formatted clause `fmt.Sprintf("class `%s` requires %s for `%s`", m.Class, strings.Join(added, ", "), m.Path)`.
    - If any clauses were collected, call `narrateLater` once with `Key: "files-requires"`, `Class: narrate.ClassChanged`, naming every class/path and stating they were named in the issue's `Files` section (and noting "the plan runs first" when `plan` was added).
  - In `internal/factory/reconciler/reconciler.go:1272`, update the call to `applyClassRequires` and immediately call `applyFilesRequires`:

```go
	if _, err := r.applyClassRequires(ctx, cfg, t, profile, d.PredictedClass); err != nil {
		return err
	}
	if err := r.applyFilesRequires(ctx, cfg, t, profile, d.PredictedClass); err != nil {
		return err
	}
```

- [ ] **Step 4: Run tests and verify green.**

```bash
go test ./internal/factory/reconciler -run "TestTriageAppliesRequiresFromIssueFiles|TestARequiredTesterWithoutTestsPathsHandsOff" -race -count=1
```

Expected: PASS.

---

## Task 3: Record `plan` and `tests` unmet on first diff without requeueing

**Files:**
- Modify: `internal/factory/reconciler/requires.go`
- Modify: `internal/factory/reconciler/implement.go`
- Modify: `internal/factory/reconciler/requires_test.go`

**Interfaces:**
- Consumes: `t.Status.Scope`, `t.Spec.Scope`, `t.Status.Contract`, `ranTester(t)`, `narrateLater`, `narrate.Room`.
- Produces: `(*Reconciler).applyLateDiffRequires(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) error` (no longer returns `requeued bool`).

- [ ] **Step 1: Update existing test and write failing tests for D2/D3 in `internal/factory/reconciler/requires_test.go`.**
  - Update `TestABoundPolicyRequiringAPlanAddsTheScoperFromTheDiff` (rename to `TestABoundPolicyRequiringAPlanOnTheDiffRecordsUnmetWithoutRequeue`):
    - Issue has no `## Files` section; diff touches `observability/base/loggen/demo-vmrule.yaml` (`alert-rules`, `requires: [plan]`).
    - Assert `DiffChecked == true`, `Requires.Unmet` contains `"plan"`, `t.Spec.ScopeMode != "scoper"`, phase advances to `PhaseReviewing` with a `reviewer` run (no second `triager`/scoper run).
    - Assert issue comment contains `required_stage_missing` and room state note mentions `alert-rules` and `plan`.
    - Assert `DecideArm` returns `Verdict: "human", Reason: reasonRequiredStageMissing`, **even if `t.Status.Scope` is non-nil** (testing that a scope cannot mask `Requires.Unmet`).
  - Add `TestLateDiffRequiresByPosition` (table-driven):
    - `plan` first seen on diff (no scope) -> `Unmet` gains `plan`, no requeue, one issue narration (`required-stage-unmet-<class>-plan`) + one room note, reviewer still runs.
    - `tests` first seen on diff (no tester ran, no contract, even when `tests.paths` and `merge.contractCheck` ARE configured) -> `Unmet` gains `tests`, `TestFirst` stays false, no requeue, one issue narration (`required-stage-unmet-<class>-tests`) + one room note.
    - `review` and `judge` first seen on diff -> still added late to `t.Spec.Template` / `t.Spec.Loop`, `Unmet` stays empty.
    - Second reconcile after `DiffChecked == true` -> adds nothing and posts no duplicate narration.

- [ ] **Step 2: Run the tests and confirm they fail.**

```bash
go test ./internal/factory/reconciler -run "TestABoundPolicyRequiringAPlanOnTheDiffRecordsUnmetWithoutRequeue|TestLateDiffRequiresByPosition" -race -count=1
```

Expected: FAIL (currently requeues to scoper / tester).

- [ ] **Step 3: Refactor `applyLateDiffRequires` in `internal/factory/reconciler/requires.go` and update `implement.go:1369`.**
  - Also add `|| cfg.ReviewsOnly(t.Spec.Template)` to `applyLatePlanRequires` (`:165`) and `applyLateDiffRequires` (`:269`).
  - Change `applyLateDiffRequires` signature to return `error` only; remove `requeue` variable and `r.to(t, v1alpha1.PhaseQueued, "")`.
  - In `applyLateDiffRequires`:
    - `case "plan"`:
      ```go
      if t.Status.Scope == nil && t.Spec.Scope == nil {
          if cr := ensureRequires(t.Status.Profile); cr != nil {
              if cr.By == "" {
                  cr.By = class
              }
              cr.Unmet = appendUnique(cr.Unmet, "plan")
          }
          body := fmt.Sprintf("Maku task `%s`: class `%s` requires `plan` for files changed in the diff; `plan` precedes implementation so it will not run retroactively, and the merge gate will hand off to a maintainer (`%s`).",
              t.Name, class, reasonRequiredStageMissing)
          narrateLater(t, narrate.Event{
              Key:   fmt.Sprintf("required-stage-unmet-%s-plan", class),
              Class: narrate.ClassChanged,
              Body:  body,
          })
          notes = append(notes, roomNote{
              key: fmt.Sprintf("required-stage-unmet-%s-plan", class),
              msg: body,
          })
      }
      ```
    - `case "tests"`:
      ```go
      if t.Spec.DataClass != "public" || ranTester(t) || t.Status.Contract != nil {
          continue
      }
      if cr := ensureRequires(t.Status.Profile); cr != nil {
          if cr.By == "" {
              cr.By = class
          }
          cr.Unmet = appendUnique(cr.Unmet, "tests")
      }
      body := fmt.Sprintf("Maku task `%s`: class `%s` requires `tests` for files changed in the diff; `tests` precedes implementation so it will not run retroactively, and the merge gate will hand off to a maintainer (`%s`).",
          t.Name, class, reasonRequiredStageMissing)
      narrateLater(t, narrate.Event{
          Key:   fmt.Sprintf("required-stage-unmet-%s-tests", class),
          Class: narrate.ClassChanged,
          Body:  body,
      })
      notes = append(notes, roomNote{
          key: fmt.Sprintf("required-stage-unmet-%s-tests", class),
          msg: body,
      })
      ```
    - `case "review"` and `case "judge"`: unchanged.
  - Update `internal/factory/reconciler/implement.go:1369`:
    ```go
    if err := r.applyLateDiffRequires(ctx, cfg, t); err != nil {
        return err
    }
    ```

- [ ] **Step 4: Run tests to verify green.**

```bash
go test ./internal/factory/reconciler -run "TestA|TestLateDiffRequiresByPosition" -race -count=1
```

Expected: PASS.

---

## Task 4: Count triage-vs-diff stage agreement at first diff (D4)

**Files:**
- Modify: `internal/factory/reconciler/requires.go`
- Modify: `internal/factory/reconciler/requires_test.go`

**Interfaces:**
- Consumes: `r.Metrics.ClassRequiresAgreement(ctx, result)`, `intake.ProposalPaths(t.Spec.Text)`, `cfg.RequiredStagesFor(rc, class)`.
- Produces: pure `requiresAgreement(triageStages, diffStages []string) (string, bool)` and `requiredStagesForClasses(cfg, rc, classes []string) []string`.

- [ ] **Step 1: Write failing unit and reconciler tests in `internal/factory/reconciler/requires_test.go`.**
  - Add `TestRequiresAgreement` (pure table-driven):
    - both empty -> `"", false`
    - `["plan"]` vs `["plan"]` -> `"agree", true`
    - `["plan", "review"]` vs `["review", "plan"]` -> `"agree", true`
    - `nil` vs `["plan"]` -> `"diff_only", true`
    - `["plan"]` vs `["plan", "review"]` -> `"diff_only", true`
    - `["plan"]` vs `nil` -> `"text_only", true`
    - `["plan", "review"]` vs `["plan"]` -> `"text_only", true`
    - `["plan"]` vs `["tests"]` (non-subset overlap) -> `"diff_only", true`
  - Add `TestLateDiffRecordsRequiresAgreementCounter` (reconciler table-driven):
    - `agree`: `## Files` names `observability/x.yaml` (`plan`), diff touches `observability/x.yaml` -> records `requires_agreement agree` once.
    - `diff_only`: no `## Files`, diff touches `observability/x.yaml` (`plan`) -> records `requires_agreement diff_only` once.
    - `text_only`: `## Files` names `observability/x.yaml` (`plan`), diff touches `docs/readme.md` (matches zero `requires` classes!) -> records `requires_agreement text_only` once.
    - neither required: no `## Files`, diff touches `docs/readme.md` in a repo that *has* a `requires` class -> records nothing.
    - second reconcile does not increment again (`DiffChecked` guards it).

- [ ] **Step 2: Run the tests and confirm they fail.**

```bash
go test ./internal/factory/reconciler -run "TestRequiresAgreement|TestLateDiffRecordsRequiresAgreementCounter" -race -count=1
```

Expected: compile error `undefined: requiresAgreement`.

- [ ] **Step 3: Implement `requiresAgreement`, `requiredStagesForClasses`, and the recording call in `internal/factory/reconciler/requires.go`.**

```go
func requiredStagesForClasses(cfg *config.Config, rc *config.Repository, classes []string) []string {
	var out []string
	for _, class := range classes {
		out = appendUnique(out, cfg.RequiredStagesFor(rc, class)...)
	}
	return out
}

// requiresAgreement compares the stages triage required against those the first diff requires (D4).
// When neither side required a stage, ok is false. When the diff requires any stage triage did not,
// diff_only wins over text_only.
func requiresAgreement(triageStages, diffStages []string) (result string, ok bool) {
	if len(triageStages) == 0 && len(diffStages) == 0 {
		return "", false
	}
	for _, st := range diffStages {
		if !slices.Contains(triageStages, st) {
			return "diff_only", true
		}
	}
	for _, st := range triageStages {
		if !slices.Contains(diffStages, st) {
			return "text_only", true
		}
	}
	return "agree", true
}
```

In `applyLateDiffRequires`, right after `classes := matchingRequireClasses(rc, paths)` and **before** `if len(classes) == 0`:

```go
	triageClasses := appendUnique([]string{t.Spec.PredictedClass}, matchingRequireClasses(rc, intake.ProposalPaths(t.Spec.Text))...)
	if res, ok := requiresAgreement(requiredStagesForClasses(cfg, rc, triageClasses), requiredStagesForClasses(cfg, rc, classes)); ok {
		record(ctx, func(ctx context.Context) { r.Metrics.ClassRequiresAgreement(ctx, res) })
	}
```

- [ ] **Step 4: Run the full reconciler test package.**

```bash
go test ./internal/factory/reconciler -race -count=1
```

Expected: PASS.

---

## Task 5: Update reader documentation

**Files:**
- Modify: `website/content/docs/use/merge-policies.md`
- Modify: `website/content/docs/concepts/factory.md`
- Modify: `website/content/docs/operate/upgrading.md`
- Modify: `website/content/docs/reference/metrics.md`

- [ ] **Step 1: Update `website/content/docs/use/merge-policies.md` (`### Required workflow stages (spec.requires)`, lines 248–258).**
  - Explain that requirements are applied at triage for both the predicted class and every class matched by the paths listed in the issue's `## Files` section (so a required `plan` runs before implementation and waits at the plan gate unless `workflow.planGate: auto`).
  - Explain that late evaluation still runs against the scoper's `touches` list before implementation, and on the first pull request diff: `review` and `judge` are added late, while `plan` and `tests` are never run retroactively — they are recorded unmet and the merge gate hands the pull request to a maintainer with `required_stage_missing`.

- [ ] **Step 2: Update `website/content/docs/concepts/factory.md` (around lines 179–215).**
  - Document how a task gets its stages: the chosen workflow's stages plus any `requires` stages from the predicted class and from classes matched by the issue's `## Files` section; late `review`/`judge` on the first diff vs unmet hand-off for late `plan`/`tests`.

- [ ] **Step 3: Update `website/content/docs/operate/upgrading.md`.**
  - Add a short section (and ToC entry) noting that a `plan` or `tests` requirement first seen on the pull request diff no longer requeues the task backwards; it is recorded unmet and handed off to a maintainer (`required_stage_missing`). Note that issues naming regulated paths in `## Files` now run the scoper up front (and wait at the plan gate unless `workflow.planGate: auto`).

- [ ] **Step 4: Update `website/content/docs/reference/metrics.md` (next to `maku_factory_class_mismatch_total`, line 138).**
  - Add table row:
    `| `maku_factory_class_requires_agreement_total` | counter | `result` | Tasks at their first diff in a repository with a `requires` class, when triage or the diff required a stage: `agree`, `diff_only` (the diff required a stage triage did not), or `text_only` (triage required a stage the diff did not need) |`

- [ ] **Step 5: Run docs and names checks.**

```bash
task docs && task names
```

Expected: exit 0.

---

## Task 6: Final verification

- [ ] **Step 1: Run the full repository quality gate.**

```bash
task check
```

Expected: exit 0 across `spdx`, `tidy`, `lint`, `vuln`, `test`, `crd:check`, `chart:check`, `quickstart:check`, `migrations`, `docs`, `names`, `scripts`, `ui:test`, and `ui:check`.
