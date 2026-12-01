# Learning slice 2, lifecycle: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Lessons stay few and current: maintainers edit them with versions, repeated "not
relevant here" votes suspend one, unused ones go dormant, the cap is visible, a proven lesson can be
codified into the steering note, and the pull request footer names the lessons a run used.

**Architecture:** Builds on slice 1's `internal/lessons`, store and routes. Suspension happens in the
vote's transaction; dormancy in the broker's retention job under a column grant. Codify follows the
policy-promotion path that exists today: broker human route → `runrequest.Factory` → a factory API
route → a small `internal/factory/codify` service over the same Git interface `internal/factory/promote`
uses, with a factory poller that reports the outcome back.

**Tech Stack:** Go, PostgreSQL/Atlas, TypeScript + vitest, Python (harness footer), bash + k3d.

**Spec:** [`docs/superpowers/specs/2026-12-01-learning-teach-first-design.md`](../specs/2026-12-01-learning-teach-first-design.md) (States, Lifecycle and measurement, Codify, Surfaces). Requires slice 1 merged.

## Global Constraints

- All of slice 1's Global Constraints hold.
- Suspension: votes from 3 distinct actors on one active lesson move it to `suspended` in the same
  transaction; a repeat vote by the same actor counts once.
- Dormancy: `active` with `coalesce(last_recalled_at, created_at) <= now() - interval '90 days'`.
- Ready to codify: `recall_count >= 10`, first recall at least 21 days ago, `not_relevant_count = 0`, state `active`.
- Codify: appends to `.github/agent-factory/steering/<class>.md` (`steering.Path`); the result must
  pass `steering.Validate` (2048 bytes, at most 3 `##` modules, one `## Verify`); the factory opens
  the pull request as the factory App and never merges it.
- `rooms_retention` gains only `UPDATE (state, state_at)` on `lessons`; a trigger limits it to
  `active` → `dormant`.

## Review Focus

1. **Two maintainers edit the same lesson at once.** Expected: the second gets `409` with "L-12
   changed since you opened it; reload" and no version is lost (Task 1).
2. **A lesson's class has no steering note yet.** Expected: codify creates the file with a
   `# Steering: <class>` title and a `## Verify` module containing the lesson, and says so in the
   pull request body (Task 4).
3. **The codify pull request is closed unmerged, or the branch is deleted.** Expected: the lesson
   stays `active`, the pending codify is cleared, and `/learning` offers codify again (Task 5).
4. **The same person votes three times.** Expected: one vote counted, no suspension (Task 2).
5. **A dormant lesson is resumed and the retention job runs the same night.** Expected: it is not
   made dormant again until 90 days after the resume (Task 3).

---

### Task 1: Edit with versions

**Files:**
- Modify: `internal/store/lessons.go` (add `EditLesson`), `internal/humanapi/lessons.go` (`PATCH /api/lessons/{owner}/{name}/{number}`), `internal/app/maku_lessons.go` (`maku learning edit`), `web/src/lessons.ts` (inline edit)
- Test: the matching `_test.go` / `.test.ts` files

**Interfaces:**
- Produces: `(*store.Store).EditLesson(ctx context.Context, repository string, number, expectedVersion int, in LessonEdit) (Lesson, error)`, `type LessonEdit struct{ Text, Class *string; Paths *[]string; Author string }`, `store.ErrLessonVersionConflict`; route body `{version, text?, class?, paths?}`; `maku learning edit L-<n> [--text T] [--class C] [--paths G]...`.

- [ ] **Step 1: Write the failing tests**: `TestEditWritesANewVersion` (version 2 row with the author,
  `lessons.current_version = 2`, an `edit` action); `TestEditConflicts` (expected version 1 after
  another edit → `ErrLessonVersionConflict`, route `409` with the sentence above);
  `TestEditCleansText` (a secret → `422 text_has_secret`); `TestRecallServesTheNewVersion`
  (`lesson_recalls.version == 2` after the edit); UI: the edit control is shown to writers only and
  sends the version it loaded.
- [ ] **Step 2: Run** `go test ./internal/store ./internal/humanapi ./internal/app -run Edit && cd web && npx vitest run test/lessons.test.ts`. Expected: FAIL.
- [ ] **Step 3: Implement**; the optimistic check is `UPDATE … WHERE current_version = $expected`.
- [ ] **Step 4: Run** the same commands. Expected: PASS.
- [ ] **Step 5: Commit** `feat(lessons): edit a lesson with versions`.

### Task 2: Suspension on votes

**Files:**
- Modify: `internal/store/lessons.go` (`ActOnLesson` for `NotRelevant`), migration `internal/store/migrations/20261210120000_lesson_votes.sql` (unique `(repository, number, actor)` on a `lesson_votes` table; `rooms_broker` `SELECT, INSERT`), `internal/humanapi/lessons.go`, `web/src/lessons.ts`, `web/src/room-lessons.ts`

**Interfaces:**
- Consumes: `lessons.Transition(Active, Suspend)`.
- Produces: `ActOnLesson` with `NotRelevant` returns the lesson with `State == Suspended` on the third distinct voter; lesson JSON gains `votes: [{actor, roomID, at}]` (writers only) and `attention: "suspended_by_votes"`.

- [ ] **Step 1: Write the failing tests**: `TestThirdDistinctVoteSuspends`; `TestRepeatVoteCountsOnce`
  (same actor twice → count 1, `200`, no error); `TestSuspendedIsNotRecalled`; `TestResumeClearsVotes`
  (votes after a resume start from zero); UI: suspended lessons are listed first with "Suspended:
  3 people marked it not relevant" and a **Resume** button for writers.
- [ ] **Step 2: Run** `go test ./internal/store -run 'Vote|Suspend' && cd web && npx vitest run`. Expected: FAIL.
- [ ] **Step 3: Implement**: insert the vote `ON CONFLICT DO NOTHING`, count distinct voters since the
  lesson's last `resume` action, transition and write a `suspend` action in the same transaction.
- [ ] **Step 4: Run** the same. Expected: PASS.
- [ ] **Step 5: Commit** `feat(lessons): suspend a lesson after three not-relevant votes`.

### Task 3: Dormancy and the cap report

**Files:**
- Create: `internal/store/migrations/20261210130000_lesson_dormancy.sql` (`GRANT UPDATE (state, state_at) ON lessons TO rooms_retention`; RLS `FOR UPDATE TO rooms_retention USING (state = 'active')`; trigger refusing any other transition for `current_user = 'rooms_retention'`)
- Modify: `internal/store/lessons.go` (`MarkDormantLessons`), `internal/app/broker.go:118-169` (`runRetention` calls it before `PurgeLessons`), `internal/humanapi/lessons.go` (`omittedLastRun` per repository), `web/src/lessons.ts`

**Interfaces:**
- Produces: `(*store.Store).MarkDormantLessons(ctx context.Context, now time.Time) (int64, error)`, which also writes a `dormant` action per lesson (`lesson_actions` `INSERT` granted to `rooms_retention`).

- [ ] **Step 1: Write the failing tests**: `TestDormantAfter90DaysUnused` (recalled 91 days ago →
  dormant; 89 → active; never recalled and created 91 days ago → dormant); `TestRetentionCannotStopOrActivate`
  (as `rooms_retention`, `UPDATE lessons SET state = 'stopped'` and `'active'` fail);
  `TestResumeRestartsTheClock` (resume sets `state_at`; the 90 days count from the later of
  `last_recalled_at` and the last resume); UI: `/learning` shows "3 active lessons did not fit in the
  last run. Stop or codify some." when `omittedLastRun > 0`.
- [ ] **Step 2: Run** `go test ./internal/store -run 'Dormant|RetentionCannot|ResumeRestarts'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test -race ./internal/store ./internal/app && task migrations`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(lessons): dormancy after 90 days unused, and the cap report`.

### Task 4: Codify, opening the pull request

**Files:**
- Create: `internal/factory/codify/codify.go`, test `codify_test.go`
- Modify: `internal/factory/api/server.go:299` area (`POST /v1/lessons/codify`), `internal/runrequest/policy.go` (or a new `lessons.go`: `Factory.CodifyLesson`), `internal/humanapi/lessons.go` (`codify` action), `internal/store/lessons.go` (`SetCodifyPR`), `internal/app/factory.go`, `internal/app/broker.go`

**Interfaces:**
- Consumes: `promote.Git` (`internal/factory/promote/promote.go:23`); `steering.Path`, `steering.Validate`.
- Produces:
  - `func (s *codify.Service) Open(ctx context.Context, repository, class string, lessonID, text string) (codify.Result, error)`; `type Result struct{ Number int; URL string; Created bool }`; refusals `codify.ErrNoClass`, `codify.ErrTooLarge{Current, Resulting int}`, `codify.ErrInvalidNote`
  - `func appendLesson(note, lessonID, text string) (string, error)`: adds `- <text> (codified from <lessonID>)` to the `## Verify` module, creating the file shape when `note == ""`
  - branch `maku/codify-<class>-<lessonID>`; title `steering(<class>): codify lesson <lessonID>`; body names the lesson, its source and its use count
  - `runrequest.Factory.CodifyLesson(ctx context.Context, accessToken, repository, class, lessonID, text string) (codify.Result, error)`
  - `(*store.Store).SetCodifyPR(ctx context.Context, repository string, number, pr int) error`

- [ ] **Step 1: Write the failing tests** with a fake `promote.Git`:
  `TestAppendLessonAddsToVerify`, `TestAppendLessonCreatesTheNote`,
  `TestCodifyRefusesOverTheLimit` (`ErrTooLarge{Current: 1990, Resulting: 2071}` and the route's
  sentence "The docs steering note would be 2071 bytes, over its 2048-byte limit."),
  `TestCodifyRefusesWithoutClass`, `TestCodifyReusesAnOpenPR` (`PullRequestForBranch` finds one →
  `Created: false`, no second PR), `TestCodifyNeedsWrite` (a reader → `403`);
  `TestFactoryNeverMerges` (the service's Git double has no merge method and the code imports no merger).
- [ ] **Step 2: Run** `go test ./internal/factory/codify ./internal/factory/api ./internal/humanapi -run Codify`. Expected: FAIL.
- [ ] **Step 3: Implement**, mirroring `promote.Service.Open` (`promote.go:104`).
- [ ] **Step 4: Run** `go test -race ./internal/factory/... ./internal/humanapi ./internal/runrequest`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(codify): open a steering-note pull request for a lesson`.

### Task 5: Codify, following the pull request

**Files:**
- Modify: `internal/bridgeapi/lessons.go` (`GET /v1/lessons/codifying`, `POST /v1/lessons/{owner}/{name}/{number}/codified` `{merged: bool}`), `internal/factory/rooms/lessons.go`, `internal/store/lessons.go` (`CodifyingLessons`, `FinishCodify`)
- Create: `internal/factory/codify/watch.go` (a ticker owned by the factory's errgroup, every 10 min), test `watch_test.go`

**Interfaces:**
- Produces: `func (w *codify.Watcher) Run(ctx context.Context) error`, which runs once at start and then every 10 minutes; `FinishCodify(ctx, repository string, number int, merged bool) (Lesson, error)` moves `active` → `codified` when merged, else clears `codify_pr`.

- [ ] **Step 1: Write the failing tests**: merged PR → lesson `codified`, not recalled, a `codify`
  action; closed PR → still `active`, `codify_pr` cleared; open PR → nothing; the watcher stops on
  context cancel and uses an injected clock.
- [ ] **Step 2: Run** `go test ./internal/factory/codify ./internal/store -run 'Codif'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test -race ./internal/factory/codify ./internal/store ./internal/bridgeapi`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(codify): mark a lesson codified when its pull request merges`.

### Task 6: Ready-to-codify, surfaces and the footer line

**Files:**
- Modify: `internal/humanapi/lessons.go` (lesson JSON `readyToCodify`, `codifyPR`), `web/src/lessons.ts` (**Codify** button and "ready to codify" badge), `internal/app/maku_lessons.go` (`maku learning codify L-<n>`)
- Modify: `internal/factory/runs/runs.go` (`Spec.Lessons []string` → annotation `agents.ogenki.io/lessons`), `internal/runctl/pod.go` (env `AGENT_LESSONS`), `images/maku-harness/pr_footer.py` (`FIELDS` gains `("Agent-Lessons", "AGENT_LESSONS")`), `internal/factory/reconciler` (set `Spec.Lessons` from `recallFor`'s result), `charts/maku/templates/run-pod-policy.yaml` (the annotation is CREATE-only), admission test
- Test: matching tests; `images/maku-harness/tests/test_pr_footer.py`

- [ ] **Step 1: Write the failing tests**: `readyToCodify` true at 10 uses over 21 days with no vote,
  false at 9 or with one vote; the CLI prints the pull request URL; `pr_footer` writes
  `Agent-Lessons: L-12, L-15` when set and omits the line when empty; the run pod gets
  `AGENT_LESSONS=L-12,L-15`; changing the annotation after create is refused by admission.
- [ ] **Step 2: Run** the Go tests, `task harness:test` and `cd web && npx vitest run`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `task check`. Expected: exit 0.
- [ ] **Step 5: Commit** `feat(lessons): ready-to-codify, codify from every surface, and the footer line`.

### Task 7: Scenario and docs

**Files:**
- Modify: `charts/agent-factory/tests/lessons.sh` (extend), `website/content/docs/use/learning.md`, `website/content/docs/reference/learning.md`, `website/content/docs/status.md`

- [ ] **Step 1: Extend the scenario**: three distinct demo users vote **Not relevant here** on `L-1`
  → `GET /api/lessons` shows it `suspended`; resume it; edit it and assert the next brief carries the
  new text; codify it and assert the stub received a pull request touching
  `.github/agent-factory/steering/<class>.md`; mark that PR merged in the stub and assert `L-1`
  becomes `codified` after `kubectl rollout restart deploy/agent-factory` (the watcher also runs once at start).
- [ ] **Step 2: Run** `task chart:lessons:k3d`. Expected: exit 0.
- [ ] **Step 3: Update the docs** with each new command and its output; move the slice 2 row in `status.md` to shipped.
- [ ] **Step 4: Run** `task check`. Expected: exit 0.
- [ ] **Step 5: Commit** `test(learning): lifecycle scenario and docs`.
