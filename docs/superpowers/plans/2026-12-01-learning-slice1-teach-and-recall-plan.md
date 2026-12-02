# Learning slice 1, teach and recall: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A maintainer teaches a repository lesson with `/factory remember …`, **Remember this** or
`maku learning teach`; the next implementer and reviewer briefs on that repository carry it; the
room lists it; one step stops it.

**Architecture:** A pure domain package `internal/lessons` holds the vocabulary, the text rules and
recall selection. `internal/store` persists five tables under `rooms_broker`. The broker serves two
APIs over them: system routes for the factory (`internal/bridgeapi`) and human routes for the Web UI
and the CLI (`internal/humanapi`). The factory reads the two comment commands, calls the system
routes through `internal/factory/rooms`, and renders recalled lessons as a fenced brief block.

**Tech Stack:** Go 1.x per `go.mod`, PostgreSQL via pgx and Atlas migrations, TypeScript + vitest,
Helm, bash + k3d for the scenario.

**Spec:** [`docs/superpowers/specs/2026-12-01-learning-teach-first-design.md`](../specs/2026-12-01-learning-teach-first-design.md) (Model, Gestures, Recall and the brief, Trust rules, Surfaces, Configuration, Observability, Definition of done). Requires slice 0 merged.

## Global Constraints

- `task check` exits 0 after every task; store tests need Docker.
- Lesson text: 1 to 500 bytes after newlines collapse to single spaces; refused on a detected secret
  (`redact.Redactor.String` fires any rule), a line starting `#`, `<!--`, or a ``` / `~~~` fence;
  stored as `sanitize.Text` returns it.
- Recall: at most 8 lessons and 2048 bytes of lesson text per run; a lesson that does not fit is
  left out whole. The factory waits at most 2 s.
- At most 200 lessons per repository in states other than `codified` and `dismissed`.
- Command window: `remember` and `forget` are read in every phase and for 14 days after a task
  becomes terminal; every 30 s while non-terminal, every 10 min once terminal.
- Lesson ids are `L-<n>`, `n` a per-repository sequence from 1.
- Only `active` lessons are recalled; an `internal` lesson never reaches a `public` run.
- Metric instruments are created `learning_*` (served `maku_learning_*`); labels `repository`
  (bounded), `state`, `action`, `outcome` only.
- Untrusted text in the Web UI goes through `textContent`; in the CLI through `maku.SafeText`.
- No new database role, Secret, image or workload. Chart: `learning.enabled`, default `false`.
- Conventional commits; no `Co-Authored-By` trailer.

## Review Focus

1. **A `/factory remember` posted on a merged pull request two days later.** Expected: the lesson is
   taught and the answer is posted on that pull request (Task 6, terminal-window test).
2. **The same comment seen on two polls, or after a factory restart.** Expected: one lesson, one
   reply; the comment id is in `t.Status.Handled` before the reply is queued (Task 6).
3. **A maintainer quotes an outsider's suggestion: `/factory remember` alone, on someone else's
   comment.** Expected: refused with "write the lesson text after `/factory remember`" (Task 6).
4. **The broker is down or slow when a brief is built.** Expected: the run starts within 2 s plus its
   normal time, the brief has no lessons block, and the room says "Lessons unavailable when this run
   started" (Tasks 7 and 9).
5. **A lesson with backticks, Markdown links or a fence-like line.** Expected: the brief's
   `LESSONS-<nonce>` fence cannot be closed by lesson text, and the Web UI shows it as text (Tasks 1,
   7 and 9).

---

### Task 1: The `internal/lessons` domain package

**Files:**
- Create: `internal/lessons/lessons.go`, `internal/lessons/text.go`, `internal/lessons/select.go`
- Test: `internal/lessons/lessons_test.go`, `text_test.go`, `select_test.go`

**Interfaces:**
- Produces:
  - `type State string` with `Active`, `Proposed`, `Stopped`, `Suspended`, `Dormant`, `Codified`, `Dismissed`; `func States() []State`
  - `type Action string` with `Teach` (`"teach"`), `Accept`, `Edit`, `Stop`, `Resume`, `NotRelevant` (`"not_relevant"`), `Dismiss`, `Codify`, `Suspend`, `MakeDormant` (`"dormant"`); the other values are their lower-case names; `func Actions() []Action`
  - `func Transition(from State, a Action) (State, error)`: the spec's state diagram; `ErrBadTransition` otherwise. `NotRelevant` and `Teach` are not transitions (`Teach` creates; `NotRelevant` keeps the state)
  - `type Refusal string` with `TextEmpty`, `TextTooLong`, `TextHasSecret`, `TextHasMarkup`, `LimitReached`, `NotPermitted`, `Disabled`, `NoSuchLesson`, `BadTransition`; `type RefusedError struct{ Code Refusal; Detail string }` implementing `error`
  - `func CleanText(raw string, red *redact.Redactor) (string, error)`: returns `*RefusedError`
  - `type Candidate struct{ Number int; Version int; Text, Class string; Paths []string; DataClass string; UpdatedAt time.Time }`
  - `type RunContext struct{ DataClass, Class string }`
  - `func Select(c []Candidate, run RunContext) (chosen []Candidate, omitted int)`
  - `func ID(n int) string` (`"L-12"`) and `func ParseID(s string) (int, bool)`
  - Constants `MaxTextBytes = 500`, `MaxRecallLessons = 8`, `MaxRecallBytes = 2048`, `MaxOpenPerRepository = 200`

- [ ] **Step 1: Write the failing tests**
  - `TestTransitionFollowsTheDiagram`: table of every `(State, Action)` pair; the allowed ones are
    exactly active→stopped (Stop), stopped/suspended/dormant→active (Resume), proposed→active (Accept),
    proposed→dismissed (Dismiss), active→suspended (Suspend), active→dormant (MakeDormant),
    active→codified (Codify); every other pair returns `ErrBadTransition`.
  - `TestCleanText`: `"  run\n task  chart:check "` → `"run task chart:check"`; `""` and `"   "` →
    `TextEmpty`; 501 bytes → `TextTooLong` with `Detail` `"501 bytes, at most 500"`; a synthetic
    GitHub token `ghp_` + 36 alphanumerics → `TextHasSecret` and `Detail` never contains the token;
    `"# Heading"`, `"<!-- x -->"`, a line `` ``` `` → `TextHasMarkup`; a backticked command is kept.
  - `TestSelect`: drops a `DataClass: "internal"` candidate for a `public` run, keeps a `public`
    one for an `internal` run; class-specific candidates before unclassed; newer `UpdatedAt` first
    within a group; a ninth candidate is omitted (`omitted == 1`); a candidate that would push the
    total past 2048 bytes is skipped whole while a later smaller one still fits.
  - `TestIDRoundTrip`: `ID(12) == "L-12"`, `ParseID("L-12") == 12, true`, `ParseID("L-0")`, `ParseID("l-1")`, `ParseID("L-1x")` are false.
- [ ] **Step 2: Run** `go test ./internal/lessons`. Expected: FAIL (package missing).
- [ ] **Step 3: Implement** the package. `CleanText` collapses all whitespace runs to one space
  before the length check, checks markup per original line, then calls `red.String` and refuses if
  any rule fired, then returns `sanitize.Text`'s result. The package comment states its contract.
- [ ] **Step 4: Run** `go test -race ./internal/lessons`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(lessons): lesson vocabulary, text rules and recall selection`.

### Task 2: Schema and store

**Files:**
- Create: `internal/store/migrations/20261202120000_lessons.sql`; list it in `internal/store/migrations/kustomization.yaml`; re-hash `atlas.sum` (`atlas migrate hash`)
- Create: `internal/store/lessons.go`
- Test: `internal/store/lessons_test.go`
- Modify: `internal/app/broker.go:118-169` (`runRetention` calls `PurgeLessons`)

**Interfaces:**
- Consumes: Task 1's `State`, `Action`, `Transition`, `Candidate`, `Select`, `MaxOpenPerRepository`.
- Produces (methods on `*store.Store`):
  - `TeachLesson(ctx context.Context, in LessonInput) (Lesson, error)`
  - `GetLesson(ctx context.Context, repository string, number int) (Lesson, error)` (`ErrNoLesson`)
  - `ListLessons(ctx context.Context, repository string, states []lessons.State) ([]Lesson, error)`
  - `ActOnLesson(ctx context.Context, repository string, number int, a LessonActorAction) (Lesson, error)`
  - `RecallLessons(ctx context.Context, req LessonRecall) (LessonRecallResult, error)`
  - `RoomLessons(ctx context.Context, roomID string) ([]LessonRecallRun, error)`
  - `PurgeLessons(ctx context.Context, now time.Time) (int64, error)` (retention role)
  - `type LessonInput struct{ Repository, Text, Class, DataClass, Origin, Author, SourceURL string; Paths []string }`
  - `type Lesson struct{ Repository string; Number, Version int; State lessons.State; Text, Class, DataClass, Origin, TaughtBy, SourceURL string; Paths []string; RecallCount int; LastRecalledAt *time.Time; NotRelevantCount int; CreatedAt, UpdatedAt time.Time }`
  - `type LessonActorAction struct{ Action lessons.Action; Actor, RoomID, RunID string }`
  - `type LessonRecall struct{ Repository, DataClass, Class, RoomID, RunID string; Skip bool }`
  - `type LessonRecallResult struct{ Outcome string; Lessons []Lesson; Omitted int }` (`served`, `empty`, `skipped`)
  - `type LessonRecallRun struct{ RunID, Outcome string; Omitted int; At time.Time; Lessons []Lesson }`

- [ ] **Step 1: Write the failing tests** (against `testDB(t)` in `internal/store/testdb_test.go:48`)
  - `TestTeachNumbersPerRepository`: two repositories each get `L-1`, then `L-2`; concurrent teaches
    on one repository (10 goroutines) yield numbers 1..10 with no gap or duplicate.
  - `TestTeachRefusesPastTheLimit`: the 201st open lesson returns `*lessons.RefusedError{Code: LimitReached}`; a `codified` lesson does not count.
  - `TestActOnLessonFollowsTransition`: stop then resume succeeds and writes two `lesson_actions`
    rows; resume of an `active` lesson returns `BadTransition`; `NotRelevant` increments
    `NotRelevantCount`, keeps `active`, and stores the room and run.
  - `TestRecallSelectsRecordsAndCounts`: 10 active lessons → 8 served, `Omitted == 2`, one
    `lesson_recall_runs` row and 8 `lesson_recalls` rows with each version, `RecallCount` and
    `LastRecalledAt` updated; `Skip: true` → outcome `skipped`, one run row, no lesson rows; no active
    lessons → `empty`; a second call with the same run id returns the first result unchanged.
  - `TestLessonsVocabularyMatchesSchema`: as `rooms_broker`, inserts a lesson in every
    `lessons.States()` value and an action row for every `lessons.Actions()` value; all succeed.
  - `TestBrokerCannotRewriteLessonHistory`: as `rooms_broker`, `UPDATE` and `DELETE` on
    `lesson_versions` and `lesson_actions` fail with SQLSTATE `42501` or the trigger's error;
    `UPDATE lessons SET repository = …`, `number`, `origin` or `data_class` fails; `DELETE FROM lessons` fails.
  - `TestRetentionPurgesOnlyOldStoppedAndDismissed`: as `rooms_retention`, `PurgeLessons` deletes a
    lesson `stopped` 91 days ago and cascades its versions and actions, keeps one stopped 89 days
    ago and every `active` one; `SELECT text FROM lesson_versions` fails with `42501`.
- [ ] **Step 2: Run** `go test ./internal/store -run 'Lesson'`. Expected: FAIL.
- [ ] **Step 3: Write the migration.** Tables `lessons` (PK `(repository, number)`, `state` `CHECK`
  over `lessons.States()`, `data_class IN ('public','internal')`, `origin IN ('taught','proposed')`,
  `state_at`, counters, `codify_pr integer`), `lesson_versions` (`(repository, number, version)`,
  `text` `CHECK (octet_length(text) BETWEEN 1 AND 500)`, `author`, `source_url`, `class`, `paths text[]`),
  `lesson_actions` (`action` `CHECK` over `lessons.Actions()`), `lesson_recall_runs` (PK `run_id`),
  `lesson_recalls`. Grants as the spec's storage table; RLS enabled with a `FOR ALL TO rooms_broker`
  policy per table (pattern: `20261121120000_handoffs.sql:15-21`); append-only triggers on
  `lesson_versions` and `lesson_actions` (pattern: `approval_grant_events`); a `BEFORE UPDATE`
  trigger on `lessons` refusing changes to `repository`, `number`, `origin`, `data_class`. Retention:
  `DELETE` on `lessons` with an RLS policy `state IN ('stopped','dismissed') AND state_at <= now() - interval '90 days'`,
  `ON DELETE CASCADE` to the child tables, and `DELETE` on the recall tables for rows whose room is gone.
- [ ] **Step 4: Implement the store methods.** `TeachLesson` takes
  `pg_advisory_xact_lock(hashtext('lessons:' || repository))`, counts open lessons, assigns
  `max(number)+1`, inserts the lesson, version 1 and a `teach` action in one transaction.
  `RecallLessons` reads active candidates (at most 200), calls `lessons.Select`, and writes the run
  row, the recall rows and the counters in one transaction; `INSERT … ON CONFLICT (run_id) DO NOTHING`
  then re-read makes it idempotent. Parameterised SQL only.
- [ ] **Step 5: Run** `go test -race ./internal/store -run 'Lesson' && task migrations`. Expected: PASS.
- [ ] **Step 6: Commit** `feat(store): lessons, versions, actions and recalls`.

### Task 3: Broker config and system routes for the factory

**Files:**
- Modify: `internal/config/config.go` (add `Learning LessonsConfig` with `Enabled bool` under `json:"learning,omitzero"`)
- Create: `internal/bridgeapi/lessons.go`, test `internal/bridgeapi/lessons_test.go`
- Modify: `internal/bridgeapi/server.go:96-203` (fields and routes), `internal/wire` (reasons `ReasonLearningDisabled`, `ReasonLessonRefused`, `ReasonNoLesson`)
- Modify: `internal/app/broker.go:329-380` (wire `api.Lessons = st` when `cfg.Learning.Enabled`)

**Interfaces:**
- Consumes: Task 2's store methods; Task 1's `CleanText` and `RefusedError`.
- Produces routes, caller `OutputClient` (`system:factory`) only, each through `s.admit`:
  - `POST /v1/lessons` body `{repository, text, class, paths, dataClass, author, sourceURL}` → `201 {lesson}`; `422 {reason: lesson_refused, code, detail}`
  - `POST /v1/lessons/{owner}/{name}/{number}/actions` body `{action: "stop", actor}` → `200 {lesson}`; `404 no_lesson`
  - `POST /v1/lessons/recall` body `{repository, dataClass, class, roomID, runID, skip}` → `200 {outcome, lessons: [{id, version, text, class, paths}], omitted}`
  - Every route answers `404 {reason: learning_disabled}` when `Lessons` is nil.

- [ ] **Step 1: Write the failing tests** with a hand-written `fakeLessonStore`:
  `TestLessonRoutesRefuseOtherSystemCallers` (a non-factory principal gets `403`),
  `TestLessonRoutesAnswerDisabled` (nil store → `404 learning_disabled` on all three),
  `TestTeachRouteCleansAndRefuses` (a 600-byte text → `422` with code `text_too_long`; the store is not
  called), `TestRecallRouteBounds` (unknown fields → `400`; body over 16 KiB → `413`).
- [ ] **Step 2: Run** `go test ./internal/bridgeapi -run Lesson`. Expected: FAIL.
- [ ] **Step 3: Implement**, following `internal/bridgeapi/handoffstarts.go`: a consumer-side
  `LessonStore` interface with the four store methods used, `systemAuth`, the principal check,
  `s.admit`, strict decode (`DisallowUnknownFields`, `http.MaxBytesReader` 16 KiB).
- [ ] **Step 4: Run** `go test -race ./internal/bridgeapi ./internal/config`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(bridgeapi): lesson system routes for the factory`.

### Task 4: Factory client for the lesson routes

**Files:**
- Create: `internal/factory/rooms/lessons.go`, test `lessons_test.go`
- Modify: `internal/factory/rooms/client.go` (`spanReason` gains the three new reasons)

**Interfaces:**
- Produces on `*rooms.Client`:
  - `Teach(ctx context.Context, in TeachRequest) (Lesson, error)`
  - `StopLesson(ctx context.Context, repository string, number int, actor string) (Lesson, error)`
  - `Recall(ctx context.Context, in RecallRequest) (Recall, error)`
  - `var ErrLearningDisabled`, `var ErrNoLesson`; `type LessonRefusedError struct{ Code, Detail string }`
  - `type Lesson struct{ ID string; Number, Version int; Text, Class string; Paths []string; State string }`
  - `type Recall struct{ Outcome string; Lessons []Lesson; Omitted int }`

- [ ] **Step 1: Write the failing tests** against `httptest.NewTLSServer`: a `404 learning_disabled`
  maps to `errors.Is(err, ErrLearningDisabled)`; a `422` maps to `*LessonRefusedError` via
  `errors.As` with the code and detail; a recall answering after 3 s under a 2 s context returns
  `context.DeadlineExceeded`.
- [ ] **Step 2: Run** `go test ./internal/factory/rooms -run Lesson`. Expected: FAIL.
- [ ] **Step 3: Implement** through the existing `do(...)` helper.
- [ ] **Step 4: Run** `go test -race ./internal/factory/rooms`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(rooms): factory client for lessons`.

### Task 5: Comment command grammar and replies

**Files:**
- Create: `internal/factory/reconciler/lessoncmd.go`, test `lessoncmd_test.go`
- Create: `internal/factory/narrate/lessons.go`, test `lessons_test.go`

**Interfaces:**
- Produces:
  - `type lessonCommand struct{ Verb string; Text string; Number int }` (`Verb` is `"remember"` or `"forget"`)
  - `func parseLessonCommand(body string) (lessonCommand, bool)`: same fence, quote and anchoring rules as `commandLine` (`watch.go:496`); `/factory remember <text>` takes the rest of that line plus following non-blank lines up to a blank line; `/factory forget L-<n>`
  - `narrate.LessonLearned(t *v1alpha1.Task, commentID int64, l rooms.Lesson) Event`, `narrate.LessonForgotten(t, commentID, l) Event`, `narrate.LessonRefused(t, commentID int64, author, why string) Event`; keys `lesson-<verb>-<commentID>`

- [ ] **Step 1: Write the failing tests**
  - `TestParseLessonCommand` table: `"/factory remember Run x"` → remember `"Run x"`;
    two-line text joined with a space; `"> /factory remember x"`, a fenced block, `" /factory remember x"`,
    `"/factory rememberx"` → no match; `"/factory remember"` alone → remember with empty text;
    `"/factory forget L-3"` → forget 3; `"/factory forget 3"` → no match.
  - `TestLessonReplies`: `LessonLearned` body equals
    `Learned **L-12** for ` + "`docs`" + ` tasks: "Run x". Used from the next run. Undo: ` + "`/factory forget L-12`" + `.`;
    for a lesson with no class it says `for all tasks`; `LessonRefused` with `TextTooLong` detail names the byte count and mentions `@author`.
- [ ] **Step 2: Run** `go test ./internal/factory/reconciler -run ParseLessonCommand ./internal/factory/narrate -run LessonReplies`. Expected: FAIL.
- [ ] **Step 3: Implement.** Refusal sentences, one per `lessons.Refusal`: `text_too_long` "The lesson is %s. Shorten it and post the command again."; `text_has_secret` "The lesson looks like it contains a secret, so it was not stored."; `text_has_markup` "Write the lesson as one plain paragraph: no headings, HTML comments or code fences."; `limit_reached` "This repository has 200 open lessons. Stop or codify some on /learning first."; `not_permitted` "Only maintainers with write access can teach lessons."; `disabled` "Learning is off for this Maku install."; `text_empty` "Write the lesson text after `/factory remember`." (in slice 1 a bare `/factory remember` is always this refusal; slice 3 makes it accept a factory proposal).
- [ ] **Step 4: Run** the same tests. Expected: PASS.
- [ ] **Step 5: Commit** `feat(reconciler): /factory remember and /factory forget grammar and replies`.

### Task 6: Reading the commands in every phase

**Files:**
- Modify: `internal/factory/reconciler/reconciler.go:503-575` (call `lessonCommands` from `step` before phase dispatch, terminal phases included), `reconciler.go:238-243` area (field `Lessons LessonClient`)
- Create: `internal/factory/reconciler/lessons.go`, test `lessons_test.go`
- Modify: `internal/app/factory.go:566-572` (`rec.Lessons = broker`)

**Interfaces:**
- Consumes: Task 4's client; Task 5's parser and events; `canCommand` (`held.go:251`); `narrateOn` (`reconciler.go:863`); `t.Status.Handled`.
- Produces:
  - `type LessonClient interface{ Teach(ctx, rooms.TeachRequest) (rooms.Lesson, error); StopLesson(ctx, string, int, string) (rooms.Lesson, error); Recall(ctx, rooms.RecallRequest) (rooms.Recall, error) }`
  - `func (r *Reconciler) lessonCommands(ctx context.Context, cfg *config.Config, t *v1alpha1.Task) (requeue time.Duration, err error)`
  - `func lessonWindowOpen(t *v1alpha1.Task, now time.Time) bool`

- [ ] **Step 1: Write the failing tests** with a fake `TaskForge`, a fake `LessonClient` and an injected clock:
  - `TestRememberOnMergedPRTwoDaysLater`: a `PhaseDone` task whose `PhaseSince` is 2 days ago and
    whose PR has a maintainer comment `/factory remember Run x` → one `Teach` call with the PR
    comment URL as source and the task's `DataClass` and `PredictedClass`; an outbox entry on the PR
    number; the comment id in `Handled`; requeue 10 min.
  - `TestWindowClosesAfter14Days`: same at 15 days → no forge read, no requeue.
  - `TestRememberIsIdempotent`: the step runs twice → one `Teach`, one outbox entry.
  - `TestBareRememberOnAnOutsidersCommentIsRefused`: body `/factory remember` → no `Teach`,
    `LessonRefused` with `text_empty`.
  - `TestNonMaintainerIsRefusedOncePerHour`: uses `refuseInput` semantics (`held.go:337`).
  - `TestDisabledBrokerAnswersOnce`: `ErrLearningDisabled` → a `disabled` refusal, comment handled.
  - `TestBrokerUnreachableRetries`: a transport error → no reply, comment not handled, error returned.
  - `TestForgetStopsTheLesson`: `/factory forget L-3` → `StopLesson(repo, 3, login)` and `LessonForgotten`.
- [ ] **Step 2: Run** `go test ./internal/factory/reconciler -run 'Remember|Window|Forget|Bare|NonMaintainer|Disabled|Unreachable'`. Expected: FAIL.
- [ ] **Step 3: Implement.** Candidates are `pr.Comments` (when the task has a PR) plus
  `RecentComments(t.Spec.Issue)`, skipping edited, handled and factory-authored comments, as
  `command()` does (`watch.go:385-431`), but without the `PhaseSince` floor. While non-terminal the
  existing 30 s `heldScanEvery` cadence applies; once terminal, `lessonCommands` returns a 10 min
  requeue while the window is open, and the terminal dispatch in `step` must not drop it.
- [ ] **Step 4: Run** `go test -race ./internal/factory/reconciler`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(reconciler): teach and forget lessons from issue and pull request comments`.

### Task 7: Recall into the implementer and reviewer briefs

**Files:**
- Modify: `internal/factory/reconciler/text.go:114-162` (`firstBriefWithRoutine`), `:682-729` (`reviseBrief`), `:1083-1092` (`ReviewerBrief`); add `lessonsBlock`
- Modify: `internal/factory/reconciler/watch.go:53-117` (`nextImplementer`), `team.go:193-220` (`startVerifier`)
- Test: `internal/factory/reconciler/text_test.go`, `lessons_test.go`

**Interfaces:**
- Consumes: Task 6's `LessonClient`; `runID(t.Name, len(t.Status.Runs))` (`implement.go:165`).
- Produces:
  - `func lessonsBlock(ls []rooms.Lesson, nonce string) string` (empty input → `""`)
  - `func (r *Reconciler) recallFor(ctx context.Context, t *v1alpha1.Task, role string) []rooms.Lesson`

- [ ] **Step 1: Write the failing tests**
  - `TestLessonsBlockRendersTheSpecFormat`: two lessons, one with `Paths: ["charts/**"]`, render
    exactly the spec's block with fence `LESSONS-<nonce>`, preamble, and
    `- L-15 (when touching ` + "`charts/**`" + `): …`.
  - `TestLessonTextCannotCloseTheFence`: a lesson whose text contains `LESSONS-<nonce>` renders with
    the fence string defused, so the block still has exactly two fence lines.
  - `TestFirstBriefPlacesLessonsAfterSteering`: the lessons block starts after the steering block's
    closing fence and before the scope block; with a 15 KiB task, the task text and the steering
    note are intact and the snapshot becomes the pointer.
  - `TestRecallForUsesTheNextRunIDAndTimesOut`: `recallFor` sends `RunID == runID(t.Name, len(t.Status.Runs))`,
    the task's data class and class, `Skip == t.Spec.Learning.WithoutRecall`; a fake that blocks
    returns `nil` after 2 s with an injected timer and logs one warning with the task and room.
  - `TestReviewerBriefCarriesLessons` and `TestReviseBriefCarriesLessons`.
- [ ] **Step 2: Run** `go test ./internal/factory/reconciler -run 'Lessons|RecallFor|Brief'`. Expected: FAIL.
- [ ] **Step 3: Implement.** `lessonsBlock` mirrors `steeringBlock` (`text.go:199-210`): the
  preamble "Repository lessons, taught by this repository's maintainers. Follow them unless the
  task, the steering note, the acceptance checks or a safety rule says otherwise." Insert it right
  after `steeringBlock` in each brief's extras so `fit` keeps its current priority.
- [ ] **Step 4: Run** `go test -race ./internal/factory/reconciler`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(reconciler): repository lessons in implementer and reviewer briefs`.

### Task 8: Human routes

**Files:**
- Create: `internal/humanapi/lessons.go`, test `lessons_test.go`
- Modify: `internal/humanapi/server.go` (fields `Lessons LessonStore`, `LearningEnabled bool`; register `GET /learning` with `withCSP(index)` unconditionally beside `/{$}`, and the API routes)
- Modify: `internal/app/broker.go` (wire both)

**Interfaces:**
- Consumes: Task 2's store; `repoStanding` (`grants.go:115`); `gate` (`access.go:42`); `lessons.CleanText`.
- Produces:
  - `GET /api/lessons?repo=owner/name&state=` → `{enabled, repository, viewer: {canTeach, canStop, canResume}, lessons: [...], omittedLastRun}`; `enabled: false` with no lessons when learning is off
  - `POST /api/lessons` `{repository, text, class, paths, dataClass?, roomID?, seq?}` → `201 {lesson}`; source URL `/r/<room>#<seq>` when `roomID` is set; data class from the room's `spec.dataClass` when `roomID` is set (a `dataClass` in the body is then refused), else the body's `dataClass`, default `public`
  - `POST /api/lessons/{owner}/{name}/{number}/actions` `{action: stop|resume|not_relevant, roomID?, runID?}`
  - `GET /api/rooms/{id}/lessons` → `{enabled, runs: [{runID, role, outcome: served|empty|skipped|unavailable, lessons: [...], at}]}`; `unavailable` for an implementer or reviewer run in the room's task facts with no recall row
  - Lesson JSON: `{id, number, state, text, class, paths, taughtBy, source, recallCount, lastRecalledAt, notRelevantCount, createdAt, updatedAt}`

- [ ] **Step 1: Write the failing tests** with a fake store and fake access:
  - `TestLearningPageIsAlwaysServed`: `GET /learning` → `200` with `LearningEnabled` false.
  - `TestTeachNeedsWrite`: a reader → `403 {code: not_permitted, message: "You need write access to owner/name to teach a lesson."}`; a writer → `201`.
  - `TestNotRelevantNeedsRoomRead`: a room reader may vote with that room; without `roomID` → `400`.
  - `TestViewerCapabilities`: reader `{false,false,false}`, writer `{true,true,true}`.
  - `TestRoomLessonsMarksUnavailable`: facts list runs `r1` (implementer, recalled) and `r2`
    (reviewer, no row) → `served` and `unavailable`.
  - `TestDisabledAnswersEnabledFalse`: every GET answers `200 {enabled: false}`; every POST `404 learning_disabled`.
  - `TestErrorsAreSentences`: every refusal carries `code` and a `message` ending with what to do.
- [ ] **Step 2: Run** `go test ./internal/humanapi -run 'Lesson|LearningPage|Teach|NotRelevant|Viewer'`. Expected: FAIL.
- [ ] **Step 3: Implement**, one error-to-status map in `lessons.go`; strict decode, 16 KiB bodies.
- [ ] **Step 4: Run** `go test -race ./internal/humanapi`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(humanapi): lessons API and an always-served /learning`.

### Task 9: Web UI

**Files:**
- Create: `web/src/lessons-api.ts`, `web/src/lessons.ts` (the `/learning` page), `web/src/room-lessons.ts` (the room list)
- Modify: `web/src/main.ts` (mount `/learning`), `web/src/room.ts` (mount the room list), `web/src/chat.ts:96-143` (**Remember this** on human steering messages), `web/src/settingslink.ts` (Learning nav link, always present), `web/src/app.css`
- Test: `web/test/lessons.test.ts`, `room-lessons.test.ts`, `remember.test.ts`
- Rebuild: `internal/humanapi/ui/dist/`

**Interfaces:**
- Consumes: Task 8's routes and JSON.
- Produces: `mountLessonsPage(app: HTMLElement, get?: typeof fetch, search?: string): Promise<void>`, `mountRoomLessons(host: HTMLElement, roomID: string, get?: typeof fetch): { refresh(): Promise<void> }`, `rememberAction(ev: RoomEvent, roomID: string): HTMLButtonElement | null`.

- [ ] **Step 1: Write the failing tests**
  - `lessons.test.ts`: `enabled: false` shows "Learning is off" and `learning.enabled: true`;
    enabled with zero lessons shows "No lessons yet", three copyable examples and the **Teach a
    lesson** form; a reader sees no Teach, Stop or Resume control; a refusal shows the server's
    `message` verbatim; a lesson text `<img src=x onerror=alert(1)>` renders as text; every lesson
    shows its taught and last-used times; switching repository with a failing request clears the
    previous repository's list and disables actions.
  - `room-lessons.test.ts`: a run with 3 lessons lists all 3; **Not relevant here** posts with the
    room and run ids, then refetches; a writer also sees **Stop**, a reader does not; a `skipped` run shows "Lessons skipped for this task"; an
    `unavailable` run shows "Lessons unavailable when this run started"; `enabled: false` renders nothing.
  - `remember.test.ts`: a human `steering` message gets **Remember this** only when the viewer can
    teach; confirming posts `{repository, text, class, roomID, seq}` and shows the acknowledgment;
    focus moves to the confirm button when the editor opens and returns to **Remember this** on cancel.
- [ ] **Step 2: Run** `cd web && npx vitest run test/lessons.test.ts test/room-lessons.test.ts test/remember.test.ts`. Expected: FAIL.
- [ ] **Step 3: Implement.** All untrusted strings through `textContent`; buttons disabled while a
  request is in flight; after any action the list refetches.
- [ ] **Step 4: Run** `task ui:test ui:check`. Expected: PASS, bundle committed.
- [ ] **Step 5: Commit** `feat(ui): /learning, the room lesson list and Remember this`.

### Task 10: `withoutRecall` carried through a web start

**Files:**
- Create: `internal/store/migrations/20261202130000_handoff_starts_without_lessons.sql` (`ALTER TABLE handoff_starts ADD COLUMN without_lessons boolean NOT NULL DEFAULT false`), kustomization, `atlas.sum`
- Modify: `internal/store/handoffs.go:86-96`, `internal/humanapi/handoff.go:1630-1751`, `internal/bridgeapi/handoffstarts.go:26-33`, `internal/factory/rooms/client.go:650-660`, `internal/app/factory.go:1530-1541`, `internal/factory/intake/handoff.go:21-28,69-84`, `internal/factory/intake/issues.go:466-471`
- Modify: `web/src/newtask.ts:394-413,484-489` (checkbox **Don't use lessons for this task**, shown only when `GET /api/lessons?repo=` reports at least one active lesson)
- Test: `internal/store/handoffs_test.go`, `internal/humanapi/handoff_test.go`, `internal/factory/intake/handoff_test.go`, `web/test/newtask.test.ts`

**Interfaces:**
- Produces: `store.HandoffStart.WithoutLessons bool`, `intake.HandoffStart.WithoutLessons bool`, JSON `withoutLessons` on the system reply; the web start body field `withoutLessons`.

- [ ] **Step 1: Write the failing tests**: the start route stores `WithoutLessons`; the system reply
  carries it; `issueTask` sets `t.Spec.Learning = &v1alpha1.TaskLearning{WithoutRecall: true}` when
  it is set and leaves `Learning` nil otherwise; the checkbox is absent when the repository has no
  active lesson.
- [ ] **Step 2: Run** the four tests. Expected: FAIL.
- [ ] **Step 3: Implement** along the chain above.
- [ ] **Step 4: Run** `go test -race ./internal/store ./internal/humanapi ./internal/factory/intake && task ui:test ui:check migrations`. Expected: PASS.
- [ ] **Step 5: Commit** `fix(handoff): carry "don't use lessons" from the start form to the task`.

### Task 11: `maku learning` and `maku start --without-lessons`

**Files:**
- Create: `internal/app/maku_lessons.go`, test `maku_lessons_test.go`; `internal/maku/lessons.go`, test `lessons_test.go`
- Modify: `internal/app/maku.go:46` (`makuUsage` gains a `learning` block), `:325` (allow-list gains `"learning"`), `:405` (dispatch), and the `start` subcommand (`maku.go:~1087`) gains `--without-lessons`
- Modify: `internal/maku/client.go:887` (`HandoffStartRequest.WithoutLessons bool` as `withoutLessons,omitempty`)

**Interfaces:**
- Consumes: Task 8's routes.
- Produces: `maku learning teach <text> [--class C] [--paths GLOB]... [--repo R] [--json]`, `list [--state S] [--repo R] [--json]`, `show L-<n>`, `stop L-<n>`, `resume L-<n>`; `--repo` defaults to the `origin` remote of the current directory (`git remote get-url origin`, `github.com/owner/name` forms); `maku start --without-lessons`.

- [ ] **Step 1: Write the failing tests**, all through `Maku.Run`, not the method:
  - `TestLearningIsDispatched`: `maku learning list` reaches the client (a fake broker via `httptest`).
  - `TestRepoDefaultsToOrigin`: in a temp git repo with origin `git@github.com:o/n.git`, `list` requests `repo=o/n`; outside a repo without `--repo` → exit 2 and "pass --repo owner/name".
  - `TestListPrintsAScannableTable`: columns `ID STATE CLASS USED LAST USED TEXT`; empty result prints "No lessons in o/n. Teach one: maku learning teach \"…\"".
  - `TestBrokerTextIsSafe`: a lesson text with `\x1b[31m` prints without the escape.
  - `TestRefusalIsASentence`: a `403` prints the server's `message` and exits 1.
  - `TestHelpLearning`: `maku help learning` prints the block.
  - `TestStartWithoutLessons`: `maku start --without-lessons …` sends `withoutLessons: true` in its `POST /api/handoffs/{id}/start` body (`maku.HandoffStartRequest`, `internal/maku/client.go:887`).
- [ ] **Step 2: Run** `go test ./internal/app -run 'Learning|RepoDefaults|ListPrints|BrokerText|Refusal|HelpLearning|StartWithout'`. Expected: FAIL.
- [ ] **Step 3: Implement.** Every broker string through `maku.SafeText`; `--json` prints the route's JSON unchanged.
- [ ] **Step 4: Run** `go test -race ./internal/app ./internal/maku`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(cli): maku learning teach, list, show, stop and resume`.

### Task 12: Metrics, chart value and docs

**Files:**
- Modify: `internal/metrics/metrics.go` (instruments `learning_lessons` observable gauge by `repository,state`; counters `learning_actions_total`, `learning_recalls_total{outcome}`, `learning_recall_omitted_total`), tests
- Modify: `charts/maku/values.yaml` (`learning: {enabled: false}`), `values.schema.json`, `templates/broker-config.yaml` (`learning: {enabled: …}`), `charts/maku/tests/render.sh`; `task install:schemas`
- Modify: `website/content/docs/use/learning.md` (how-to: enable, teach, check the brief, stop; exact commands and output), create `website/content/docs/reference/learning.md` (chart value, grammar, routes, CLI, metrics), `use/cli.md`, `use/web-ui.md`, `reference/metrics.md`, `reference/config.md`

- [ ] **Step 1: Write the failing tests**: an exporter test asserting the four families are served as
  `maku_learning_*` with only the allowed labels; `render.sh` asserts the broker config has
  `learning: {enabled: true}` only when the value is set; `hack/docs.sh` passes with the new pages.
- [ ] **Step 2: Run** `go test ./internal/metrics && task chart:check docs`. Expected: FAIL.
- [ ] **Step 3: Implement.** The gauge's callback reads `SELECT repository, state, count(*) FROM lessons GROUP BY 1, 2`, bounded to configured repositories.
- [ ] **Step 4: Run** `task check`. Expected: exit 0.
- [ ] **Step 5: Commit** `feat(learning): metrics, chart value and docs for repository lessons`.

### Task 13: The cluster scenario

**Files:**
- Create: `charts/agent-factory/tests/lessons.sh`; task `chart:lessons:k3d` in `taskfile.yaml` beside `chart:intake:k3d` (`:286-289`); a job in `.github/workflows/demo-e2e.yaml` running it
- Modify: `hack/e2e-stub` only if a comment shape it does not serve yet is needed

- [ ] **Step 1: Write the scenario**, in the style of `charts/agent-factory/tests/intake.sh`
  (k3d, umbrella chart with `maku.learning.enabled=true`, `hack/e2e-stub` as GitHub):
  1. Post `/factory remember Run the render suite before handoff.` as a maintainer on an issue of a
     task; wait for the factory's reply containing `Learned **L-1**`.
  2. File a second issue labelled `factory/ready`; wait for its implementer `AgentRun`; assert its
     `spec.task.text` contains `LESSONS-` and `- L-1: Run the render suite before handoff.`
  3. `curl` `GET /api/rooms/<room>/lessons` as the demo user; assert one run with outcome `served` and lesson `L-1`.
  4. Post `/factory forget L-1`; wait for the reply.
  5. File a third issue; assert its implementer brief has no `LESSONS-` block.
  6. Assert `maku_learning_actions_total{action="teach"} 1` and `{action="stop"} 1` on the broker's metrics.
- [ ] **Step 2: Run** `task chart:lessons:k3d`. Expected: every step prints `ok` and the script exits 0.
- [ ] **Step 3: Move** the slice 1 row in `website/content/docs/status.md` to shipped, linking the scenario's CI run.
- [ ] **Step 4: Commit** `test(learning): cluster scenario for teach, recall and forget`.
