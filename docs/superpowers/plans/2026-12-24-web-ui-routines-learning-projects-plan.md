# Web UI: Routines, Learning and Projects Implementation Plan

**Goal:** The three pages say what happened and what to do next, and changing one row never loses your place or your text elsewhere.

**Spec:** the Routines, Learning and Projects pages, R1 to R15.

**Constraints:** no framework and no new dependency; text enters the page as text; new wire fields are optional; nobody gains or loses a right; the bundle is rebuilt once, last, in each pull request.

## Verified before planning

| Checked | Result |
|---|---|
| R9, a daily limit per routine | The configuration has none. The editor shows the limit per run, with the budget all routines share beside it |
| R13, where a lesson is escaped | Once, when it is stored (`sanitize.go`, `defuse`), because agents read it in a brief. The page then showed the stored form as text. The page undoes it on reading; storage does not change |
| R14, the label | The factory knows it (`projects.label`); the broker did not pass it on |
| R15, what redraws the page | `observedAt` was part of the key that decides whether to redraw |
| Strict decoding | `lastCheck` and `projectsLabel` cross only lenient decoders |

## Pull requests

| Branch | Base | Tasks |
|---|---|---|
| `routines-page` | the shared parts | 1 to 6 |
| `learning-projects-pages` | `routines-page` | 7 to 10 |

## Requirements

| Requirement | Task | | Requirement | Task |
|---|---|---|---|---|
| R1, R3 to R6 | 2 | | R11, R12 | 8 |
| R2 | 1, 2 | | R13 | 7 |
| R7 | 4 | | R14 | 9, 10 |
| R8, R9 | 5 | | R15 | 10 |
| R10 | 3, 5 | | | |

## Tasks

### 1. The last check on the wire: `bb0f10c4`
- **Files:** `internal/factory/api/routines.go`.
- **Interface:** `RoutineOverview.LastCheck *RoutineCheck`, JSON `lastCheck: {at, reason, prNumber, prURL, roomRef}`, the newest of the routine's tasks and skips; `null` when there is none.
- **Test:** `TestRoutineLastCheckIsTheNewestTaskOrSkip`.

### 2. One table, with its acts in the row: `ea9c4d09`
- **Files:** new `routine-table.ts`, `routine-actions.ts`, `routine-words.ts`; `routines.ts`, `routine-detail.ts`, `format.ts`, `app.css`, `DESIGN.md`.
- **Interface:** `routineTable(rows)`, `routineRow(r, get)`, `routineActs(r, get, host)`, `lastCheckNode(check)`.
- **Tests:** `routines.test.ts`, among them "is one table…", "runs from the row…", "pauses with a reason and resumes…", "tells a reader once who can run or pause…", "draws the routine's own page from a factory that leaves fields out".

### 3. Lengths of time: `6ec87d0e`
- **Files:** new `go-duration.ts`. **Interface:** `durationMs`, `durationText`, `goDuration`.
- **Tests:** `go-duration.test.ts`.

### 4. The catalog as a list: `50d5e4af`
- **Files:** `routine-catalog.ts`, new `routine-defaults.ts`. **Interface:** `differences(spec)`, `ROUTINE_DEFAULTS`.
- **Tests:** `routine-catalog.test.ts`; "holds the factory's own defaults" reads them from the Go source.

### 5. The editor: `c1fde8af`
- **Files:** `routine-editor.ts`, `DESIGN.md`. Five fields, one more where the probe cannot run without it, and Advanced.
- **Tests:** `routine-editor.test.ts`, among them "shows schedule, mode, cost, open pull requests, instructions and what it cannot do without; the rest is folded".

### 6. Reader docs and bundle: `379296a0`, `5d3344d0`

### 7. A lesson as it was typed: `30225c98`
- **Files:** `lessons-api.ts`. It covers the room page too.
- **Tests:** `lessons-api.test.ts`: "reads as it was typed wherever the broker returns it", "undoes the three escapes the broker applies, and knows of no other".

### 8. Learning: `bff6770a`
- **Files:** new `lesson-rows.ts`; `lessons.ts`, `app.css`, `DESIGN.md`, docs.
- **Interface:** `teachForm(repo, get, taught)`, `LessonList.show(lessons)`, `LessonList.add(lesson)`. A row takes the lesson its own request returned; the list is not read again.
- **Tests:** `lesson-rows.test.ts`, among them "keeps what is typed in one lesson while another is stopped" and "shows the other person's version, keeps the text, and saves over theirs on the next Save".

### 9. The project label on the wire: `9caada1b`
- **Files:** `internal/factory/api/install.go`, `internal/runrequest/policy.go`, `internal/humanapi/install.go`, `install-banner.ts`, the API reference.
- **Interface:** `environment.factory.projectsLabel` on `GET /api/install`, left out while projects are off.
- **Tests:** `TestInstallRoute`, `TestInstallReadsTheFactorysCodes`, `TestInstallJoinsTheFactorysCodes`.

### 10. Projects, then the bundle: `5d5a2f4f`, `adb84dd4`
- **Files:** `projects.ts`, `app.css`, `DESIGN.md`, docs. **Interface:** `syncedWords(observedAt, now)`.
- **Tests:** `projects.test.ts`: "gives the label to copy, and the table back once there is a project", "changes only the age when a refresh brings nothing new, and keeps the focus when it does".

## Checked at each tip

`tsc`, the full vitest run, `task lint`, `hack/docs.sh`, `names`, `vocabulary`, `claims`, and the Go packages touched. In a browser at 320, 390, 768, 1024 and 1440 px: no sideways scroll, no small target, axe clean.

Not run: `task check` as a whole, envtest, the reconciler suite.

## After merging

Capture the Routines, Learning and Projects screenshots of the docs again: they show the old pages.
