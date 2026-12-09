# Required stages settled before the first run: design

**Status:** design, decided by the owner in a grilling session (2026-12-09, Q8–Q11, recorded as
D1–D4 below). The session stopped at the owner's request before every branch was visited: the
points under "Assumed, not put to the owner" are the author's recommendations and are open in
review. **Scope:** `internal/factory/reconciler` (`requires.go`, `reconciler.go`, `implement.go`),
`internal/factory/fmetrics` (one counter), and the reader pages on merge policies, factory stages,
upgrading, and metrics (`website/content/docs/reference/metrics.md`). **Not here:** a model
that predicts which paths a free-text issue will touch, any change to how a workflow is chosen,
the sandbox checks (`2026-12-09-sandbox-checks-once-design.md`), timings
(`2026-12-09-run-timings-and-latency-objective-design.md`).

File and line references are as of `e747da7a`.

## Conclusion

A MergePolicy class's `requires` is read at triage against the paths the issue itself declares, so
a required plan or tester runs before the code, where it is of use. When such a requirement is
first seen on the pushed diff, the factory no longer goes back: it records the stage as unmet and
the merge gate hands the pull request to a maintainer.

```mermaid
flowchart TD
  subgraph today["Today: cloud-native-ref#3030"]
    t1["triage: predicted class review"] --> i1["implementer, 27.7 min"]
    i1 --> d1{"first diff touches alert-rules,<br/>which requires a plan"}
    d1 -->|"requeue"| s1["scoper, 2.7 min:<br/>a plan for code that exists"]
    s1 --> i2["implementer again, 16.4 min:<br/>rebased only"]
    i2 --> r1["reviewer"]
  end
  subgraph after["After"]
    t2["triage: predicted class,<br/>and the classes the issue's Files match"] -->|"plan required"| s2["scoper"]
    s2 --> g2["plan gate"]
    g2 --> i3["implementer"]
    i3 --> d2{"first diff"}
    d2 -->|"nothing new, or review or judge added"| r2["reviewer"]
    d2 -->|"plan or tests first seen here:<br/>recorded unmet, no requeue"| r2
    r2 --> m2["merge gate"]
    m2 -->|"a stage is unmet"| h2["maintainer: required_stage_missing"]
  end
```

## The case

cloud-native-ref#3030 (2026-12-07, a three-file revert of 26 changed lines, 70 minutes from label to
merge) ran the path
`implementer · scoper · implementer · reviewer`, which is no shipped workflow.

| Time (UTC) | What happened |
|---|---|
| 15:38 | Triage predicts class `review` and applies that class's `requires` only (`reconciler.go:1272`, `applyClassRequires` with `d.PredictedClass`). The issue's `## Files` section names a path under the class `alert-rules`, which declares `requires: [plan]`. Nothing reads it |
| 15:38–16:06 | Implementer, pull request opened at 15:58 |
| 16:06 | The first diff is read. `applyLateDiffRequires` (`requires.go:267`) matches `alert-rules`, sets `ScopeMode` to `scoper` and sends the task back to `Queued` |
| 16:06–16:09 | Scoper: a plan for a change that is already written |
| 16:09–16:25 | Implementer again: it rebases and changes nothing |
| 16:25–16:47 | Reviewer |

The detour cost 19.4 minutes (16:06:20 to the reviewer's start). It also bought less than the class
asked for. At triage a required plan sets `ScopeMode` and `Outcome: plan-first`
(`requires.go:112-114`), and the plan gate holds a plan-first task for `/factory plan approve`
(`plangate.go:47`). The late path sets `ScopeMode` only (`requires.go:326-330`), so the late plan
was never held for anyone. `missingRequiredStage` (`requires.go:419`) then found a scope, the gate
armed, and the factory's merger merged the pull request.

## Decisions

| # | Decision | Rejected |
|---|---|---|
| D1 | **At triage the factory applies every `requires` class matched by the paths in the issue's `## Files` section**, and by nothing else in the text. `intake.ProposalPaths` already parses that section (at most 10 paths, a strict line form, an unreadable section infers nothing); `matchingRequireClasses` already matches paths to classes (Q8) | Adding the acceptance check's path-like spans: often commands or scripts, and each false match buys a planner run and a wait at the plan gate. Any path-like token in the issue: the highest false-match rate, on untrusted text |
| D2 | **A plan requirement first seen on the diff never requeues the task.** The stage is recorded unmet, the room and the issue say so, and the merge gate hands the pull request to a maintainer with `required_stage_missing`. The reviewer still runs (Q9) | Requeue with a real plan gate: honours "plan before code" to the letter by planning code that exists, and is the slowest path. A read-only plan check after the fact: a new kind of stage to design |
| D3 | **The rule is by position.** A required stage that precedes the implementer (`plan`, `tests`) is recorded unmet when first seen on the diff. A stage that follows it (`review`, `judge`) is still added late, as today (Q10) | `plan` only: the same detour stays possible for the first class that requires `tests`, and tests written after the code are not test-first either. Unmet for all four: loses the cheap case, where adding a reviewer late costs nothing extra |
| D4 | **It acts from the first release, and it counts.** At a task's first diff the factory compares the stages triage derived from `## Files` with the stages the diff requires and counts `agree`, `text_only` or `diff_only` (Q11) | A shadow period first: the rule only adds stages and is deterministic, and the detour stays possible for weeks at today's volume. No counter: no number for how often an issue misses a path |

### Assumed, not put to the owner

| # | Assumption | Why |
|---|---|---|
| A1 | Triage applies the predicted class's `requires` first, as today, then each class `## Files` matches, in name order. `Requires.By` keeps the first class that added a stage; the narration names every class | One field, already there; the union only adds stages |
| A2 | A plan required at triage through `## Files` behaves as a plan required through the predicted class: `Outcome: plan-first`, so the plan waits for `/factory plan approve` unless `workflow.planGate` is `auto` | It is the same requirement; the class's author asked for a plan a human can read before the code |
| A3 | `applyLatePlanRequires`, which reads the paths a scoper's plan touches, is unchanged | It runs before the implementer, so `tests` is still test-first there |
| A4 | The diff is still read once per task (`Requires.DiffChecked`), and the counter is recorded at that moment | No new read of GitHub |
| A5 | An issue with no `## Files` section, or an unreadable one, is triaged as today, and D2 and D3 apply on its diff | `ProposalPaths` returns nothing; nothing is inferred from free text |
| A6 | The counter is not labelled by repository or class | Bounded labels; the decision record already carries the task |

## The changes

### Triage (`reconciler.go:1272`, `requires.go`)

After `applyClassRequires` for the predicted class, the same function runs for each class in
`matchingRequireClasses(rc, intake.ProposalPaths(t.Spec.Text))` (skipping `d.PredictedClass` if it
also matches so it is not applied or narrated twice). `applyClassRequires` keeps the first non-empty
`Requires.By` (`if req.By == ""`, fixing the unconditional overwrite at `requires.go:107`) so A1
holds, and guards `cfg.ReviewsOnly(t.Spec.Template)` (alongside `applyLatePlanRequires` and
`applyLateDiffRequires`) so a review-only task whose issue includes a `## Files` section never has
its `ScopeMode` or `Outcome` mutated. It never removes a stage the workflow already enables. No
status field is added: for the comparison of D4 the first diff recomputes the triage stage set as
`stages(PredictedClass) ∪ stages(## Files)` from the task's spec, which does not change.

When this adds a stage, the task's first narration says which class asked for it and for which
path, for example: class `alert-rules` requires a plan for `observability/…/rules.yaml`, named in
the issue's Files section; the plan runs first.

### First diff (`applyLateDiffRequires`, `requires.go:267`)

| Stage required by a class the diff matches | Today | After |
|---|---|---|
| `plan`, and the task has no scope | `ScopeMode: scoper`, back to `Queued`: scoper, then the implementer again | `Requires.Unmet` gains `plan`; one narration; no requeue (D2) |
| `tests`, no tester ran and no contract exists | with test paths: `TestFirst`, back to `Queued`; without: unmet | `Requires.Unmet` gains `tests`; one narration; no requeue (D3) |
| `review` | the template gains a reviewer | unchanged |
| `judge` | the loop gains the default judge | unchanged |

The function no longer returns "requeued": nothing in it moves the task backwards. It records the
D4 agreement counter before returning early on `len(classes) == 0`, so pure `text_only` tasks
(where triage required a stage and the diff matched no `requires` class) are still counted. For an
unmet `plan` or `tests`, it queues the issue narration with the existing key and class
(`required-stage-unmet-<class>-<stage>`, `ClassChanged`) and posts a matching room note
(`narrate.Room`), saying that the class requires the stage for files changed in the diff, that the
stage precedes the code, and that the merge gate will hand off to a maintainer (D2).

### Merge gate

No change. `missingRequiredStage` already answers `required_stage_missing` when
`Requires.Unmet` is not empty (`requires.go:423`), before it looks at anything else, so a scope
written later cannot mask an unmet plan.

### Counter (`internal/factory/fmetrics`)

`agent_factory_class_requires_agreement_total{result}`, served as
`maku_factory_class_requires_agreement_total`, counted once per task at its first diff, in a
repository with at least one `requires` class, when triage or the diff required a stage. The triage
stage set is `stages(PredictedClass) ∪ stages(## Files)` so a task whose `PredictedClass` already
required a stage without a `## Files` section is not miscounted as `diff_only`. When neither set is
a subset of the other (for example triage `{plan}` and diff `{tests}`), `diff_only` takes precedence
over `text_only`, because any stage missed at triage is what `diff_only` exists to measure.

| `result` | Meaning |
|---|---|
| `agree` | the two stage sets are equal |
| `diff_only` | the diff requires a stage triage did not: the case this spec cannot prevent, and the number that says whether predicting paths for free-text issues is worth building |
| `text_only` | triage required a stage the diff did not need (and the diff added none): an unneeded planner or tester run |

## Expected effect

On #3030 the second implementer run goes away (16.4 minutes) and the scoper moves in front of the
code, where its 2.7 minutes produce a plan the implementer can use. Machine time falls by about
16 minutes.

The wall-clock is another matter, and the class's author should know it: the plan now waits at the
plan gate for `/factory plan approve`, because that is what `requires: [plan]` means at triage
(A2). A repository that wants the plan without the wait sets `workflow.planGate: auto`; one that
does not want a plan for small alert-rule changes removes `plan` from the class.

## Tests

Table-driven, in `requires_test.go`:

- triage: `## Files` matches a class other than the predicted one and its `plan` is applied with
  `plan-first`; two classes match and their stages are joined with `Requires.By` keeping the first;
  no section, an unreadable section, a `ReviewsOnly` task, or an adopted or oracle class adds
  nothing; a protected or un-narrowed path does not match.
- first diff: a `plan` requirement with no scope leaves the phase alone, records the stage unmet
  and posts both the issue narration and a room note; the same for `tests`; `review` and `judge`
  are added as before; a second reconcile adds nothing.
- gate: an unmet `plan` answers `required_stage_missing` even when a scope exists.
- counter: `agree`, `diff_only` (including non-subset overlap such as `{plan}` vs `{tests}`),
  `text_only` (including when the diff matches zero `requires` classes), and no count when neither
  side required a stage.

## Reader pages

`website/content/docs/use/merge-policies.md` (when `requires` is read, and what an unmet stage
does), `concepts/factory.md` (how a task gets its stages), `operate/upgrading.md` (a late plan or
tester no longer runs; the pull request goes to a maintainer), `reference/metrics.md`
(`maku_factory_class_requires_agreement_total`).

## Not in this spec

- A model or a heuristic that guesses paths for an issue with no `## Files` section. `diff_only`
  measures how often that would have helped.
- Asking the triager, where one runs, to write `## Files` for issues that lack it.
- A lane for clean reverts or other changes that need no stage at all.
