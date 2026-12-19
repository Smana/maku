---
title: "Learning reference"
weight: 115
description: "Repository lessons and run skills: configuration, the lesson lifecycle and recall, /factory remember and forget, codify, run-skill validation, recommendations, HTTP routes, tables, CLI commands and metrics."
diataxis: reference
---

Reference for repository lessons and run skills (`internal/lessons`, `internal/skills`, `internal/skillrec`, `internal/store/lessons.go`, `internal/store/skills.go`, `internal/store/taskevidence.go`, `internal/store/skillrecs.go`, `internal/bridgeapi/lessons.go`, `internal/bridgeapi/skills.go`, `internal/bridgeapi/evidence.go`, `internal/humanapi/lessons.go`, `internal/humanapi/skills.go`, `internal/humanapi/skillrecs.go`, `internal/factory/codify/`, `internal/factory/api/lessons.go`, `internal/factory/api/skills.go`, `internal/metrics/metrics.go`). For walkthroughs, see [Repository lessons]({{< relref "/docs/use/learning/lessons.md" >}}) and [Skills for task runs]({{< relref "/docs/use/learning/skills.md" >}}).

![Learning. /factory remember, maku learning teach,, Learning page; lesson L-n broker Postgres; implementer and reviewer briefs; PR footer Agent-Lessons: L-n; codify: steering-note PR; steering note (lesson codified); lesson L-n broker Postgres to implementer and reviewer briefs: recall at run start:, ≤ 8 lessons, ≤ 2 KiB; lesson L-n broker Postgres to codify: steering-note PR: recalled 10+ times,, 21 days...](/images/diagrams/docs-reference-learning-learning.svg)

A task started with `maku start --without-lessons` (`spec.learning.withoutRecall: true`) recalls no
lesson into any of its runs.

## Configuration

| Where | Key | Default | Effect |
|---|---|---|---|
| `charts/maku` (`values.yaml`) | `learning.enabled` | `false` | When `true`, renders `learning: {enabled: true}` into `room-broker-config` |
| `maku-broker` config (`internal/config/config.go`) | `learning.enabled` | `false` | Enables `/api/lessons`, `/api/rooms/{id}/lessons`, and `/v1/lessons*`. `GET /learning` is always served; when `false`, `GET` lesson APIs return `{"enabled": false}` and write routes return `404 learning_disabled` |

## Model, bounds, and states

| Property | Rule |
|---|---|
| Identifier | `L-<n>` (`^L-[1-9][0-9]*$`), sequential per repository |
| Versions & edits | `lesson_versions` stores immutable `(repository, number, version)` snapshots (`text`, `author`, `source_url`, `class`, `paths`). `EditLesson` checks `current_version = $expected` (`409 version_conflict`) |
| Text cleaning (`lessons.CleanText`) | `\r\n` normalized; rejects lines starting with `#`, `<!--`, `` ``` ``, or `~~~` (`text_has_markup`); collapses whitespace runs to single spaces; rejects empty (`text_empty`); max `500` UTF-8 bytes (`text_too_long`); scans with `redact.Redactor` (`text_has_secret`, never echoing the secret); sanitizes via `sanitize.Text` |
| Scope | `repository` (`owner/name`, lowercased), optional `class` (≤ 64 non-whitespace/non-control chars), optional `paths` (≤ 32 globs, ≤ 256 bytes each), `dataClass` (`public` or `internal`) |
| Capacity | At most `200` lessons per repository outside `codified` and `dismissed` (`limit_reached`) |
| Recall selection (`lessons.Select`) | Only `active` lessons; drops `internal` lessons for non-`internal` runs; matches `class == ""` or `class == run.Class`; ranks class-specific ahead of general, then newest `updatedAt` (tie-break `number` descending); capped at `8` lessons and `2048` UTF-8 bytes of `text` (`omitted` counts skipped lessons). Factory recall times out after `2 s` |
| Vote suspension | `lesson_votes` keys votes by `(repository, number, vote_epoch, actor)` (`rooms_broker` has `SELECT, INSERT` only). Reaching `3` distinct voters on an `active` lesson transitions `active` → `suspended` and appends `not_relevant` + `suspend` actions in one transaction. `resume` clears `notRelevantCount` and increments `vote_epoch` |
| Dormancy & retention | `rooms_retention` marks `active` lessons unused for `90 days` (`GREATEST(COALESCE(last_recalled_at, created_at), state_at) <= now() - interval '90 days'`) as `dormant` (`UPDATE (state, state_at)` column grant + trigger restricting it to `active` → `dormant`, plus `dormant` action with `actor: "system:retention"`). `rooms_retention` purges `stopped` and `dismissed` lessons whose `state_at` is at least `90 days` old (`lesson_versions`, `lesson_actions`, `lesson_votes`, and `lesson_recalls` cascade). `lesson_versions` and `lesson_actions` are append-only for `rooms_broker` |
| Ready to codify | `state == "active"`, `recallCount >= 10`, `notRelevantCount == 0`, and `firstRecalledAt` at least `21 days` old |
| Codify (`codify.Service`) | Appends `- <text> (codified from L-<n>)` under `## Verify` in `.github/agent-factory/steering/<class>.md` (creating `# Steering: <class>\n\n## Verify\n...` when absent), validated by `steering.Validate` (≤ `2048` bytes, ≤ `3` `## ` modules). Branch `maku/codify-<class>-L-<n>`, title `steering(<class>): codify lesson L-<n>`. Reuses an open PR idempotently; factory never merges. `codify.Watcher` polls `GET /v1/lessons/codifying` at startup and every `10 min` |
| Run & PR provenance | Reconciler sets `AgentRun` annotation `agents.ogenki.io/lessons` (comma-joined `L-<n>` IDs, CREATE-only in admission); `runctl` injects `AGENT_LESSONS`; `pr_footer.py` appends `Agent-Lessons: L-12, L-15` |
| States | `active`, `proposed`, `stopped`, `suspended`, `dormant`, `codified`, `dismissed` |
| Actions | `teach`, `accept`, `edit`, `stop`, `resume`, `not_relevant`, `dismiss`, `codify`, `suspend`, `dormant` |

![Model, bounds, and states. active; proposed; dismissed; stopped; suspended; dormant; codified; 2 to active: taught; 2 to proposed: proposed; proposed to active: accept; proposed to dismissed: dismiss; active to stopped: stop, /factory forget; active to suspended: 3 not-relevant votes; active to dormant: unused 90 days; stopped to active: resume; suspended to active: resume; dormant to active: resume; active to codified:...](/images/diagrams/docs-reference-learning-model-bounds-and-states.svg)

## Comment command grammar

Both commands follow `commandLine` anchoring: on their own line at column 0, outside fenced code blocks and blockquotes, unedited, from a maintainer with repository `write` access. They are polled from the task's issue and pull request conversation comments in every phase and for `14 days` after a task becomes terminal (`30 s` while non-terminal, `10 min` once terminal).

| Command | Grammar & behavior |
|---|---|
| `/factory remember <text>` | Takes the rest of the line plus following non-blank lines up to the first blank line, joined with spaces. Empty text is refused (`text_empty`) |
| `/factory forget L-<n>` | Stops `L-<n>` (`active` → `stopped`) |

Refusal codes (`lessons.Refusal`): `text_empty`, `text_too_long`, `text_has_secret`, `text_has_markup`, `limit_reached`, `not_permitted`, `disabled`, `no_such_lesson`, `bad_transition`.

## HTTP routes

### Broker Human API (`:8080`)

JSON bodies are strictly decoded (`DisallowUnknownFields`) and capped at `16 KiB`. Error responses return `{code, message}` where `message` is a complete sentence.

| Route | Request / query | Response / auth |
|---|---|---|
| `GET /learning` | — | Always serves the SPA HTML shell with CSP (`200`), even when `learning.enabled` is `false` |
| `GET /api/lessons` | `?repo=owner/name&state=` (`all` or comma-separated states) | Requires repository read (`403 not_permitted`). Returns `{enabled: false}` when off; `{enabled, repository, viewer: {canTeach, canStop, canResume, canEdit, canCodify}, lessons, omittedLastRun}` when on. Each lesson carries `id`, `number`, `version`, `state`, `text`, `class`, `paths`, `taughtBy`, `source`, `recallCount`, `lastRecalledAt`, `notRelevantCount`, `readyToCodify`, `codifyPR?`, `attention?` (`"suspended_by_votes"`), `votes?` (writers only), `createdAt`, `updatedAt` |
| `POST /api/lessons` | `{repository, text, class?, paths?, dataClass?, roomID?, seq?}` | Requires repository `write`. With `roomID`, derives `dataClass` from the room (refusing body `dataClass` with `400 bad_data_class`) and sets `source` to `/r/<room>#<seq>`. Returns `201 {lesson}`, `422` on refusal, `404 learning_disabled` when off |
| `PATCH /api/lessons/{owner}/{name}/{number}` | `{version, text?, class?, paths?}` | Requires repository `write`. Updates text/class/paths and increments `version`. Returns `200 {lesson}`, `409 version_conflict` on stale `version`, `404 no_such_lesson` / `learning_disabled`, `422` on refusal |
| `POST /api/lessons/{owner}/{name}/{number}/actions` | `{action, roomID?, runID?}` (`stop`, `resume`, `not_relevant`, `codify`) | `stop`, `resume`, and `codify` require repository `write` (`codify` also requires a human bearer token forwarded to the factory's `POST /v1/lessons/codify`); `not_relevant` requires `roomID` and room read (optional 8-char `runID`). Returns `200 {lesson}` (plus `pullRequest: {number, url, created}` for `codify`), `404 no_such_lesson` / `learning_disabled`, `409 bad_transition`, `422 codify_no_class` / `codify_too_large` / `codify_invalid_note` |
| `GET /api/rooms/{id}/lessons` | — | Requires room read. Returns `{enabled: false}` when off; `{enabled, repository, viewer, runs: [{runID, role, outcome, omitted?, lessons, at}]}` when on (`outcome`: `served`, `empty`, `skipped`, `unavailable`) |

### Broker System API (`:8443`)

Authenticated as `system:factory` (`OutputClient`), admitted through the system limiter, 16 KiB strict JSON. Returns `404 {error: "learning_disabled"}` when `learning.enabled` is `false`.

| Route | Request | Response |
|---|---|---|
| `POST /v1/lessons` | `{repository, text, class?, paths?, dataClass?, author, sourceURL?}` | `201 {lesson}` or `422 {error: "lesson_refused", code, detail}` |
| `POST /v1/lessons/{owner}/{name}/{number}/actions` | `{action: "stop", actor}` | `200 {lesson}` or `404 {error: "no_lesson"}` |
| `POST /v1/lessons/recall` | `{repository, dataClass?, class?, roomID, runID, skip?}` | `200 {outcome, lessons: [{id, version, text, class, paths}], omitted}` (idempotent by `runID`) |
| `GET /v1/lessons/codifying` | — | `200 {lessons}` (`active` lessons with `codifyPR` set) |
| `POST /v1/lessons/{owner}/{name}/{number}/codified` | `{merged: bool}` | `200 {lesson}` (`active` → `codified` and increments `codify` metric when `merged: true`; clears `codifyPR` when `merged: false`) |

### Factory API (`:8082`)

| Route | Request | Response / auth |
|---|---|---|
| `POST /v1/lessons/codify` | `{repository, class, lessonID, text, source?, recallCount?}` | Requires human bearer token (not sponsored/internal) with repository `write` access (`api.access`). Returns `200 {number, url, created}` or `422 {error, message, current?, resulting?}` (`codify_no_class`, `codify_too_large`, `codify_invalid_note`) |

## CLI commands

`--repo` defaults to the `origin` remote of the current directory. All broker strings are filtered through `maku.SafeText`; `--json` prints the raw broker JSON response.

| Command | Effect |
|---|---|
| `maku learning teach <text> [--class C] [--paths GLOB]... [--repo owner/name] [--json]` | Creates an active lesson |
| `maku learning list [--state S] [--repo owner/name] [--json]` | Lists lessons (`ID`, `STATE`, `CLASS`, `USED`, `LAST USED`, `TEXT`, plus cap notice when `omittedLastRun > 0`) |
| `maku learning show L-<n> [--repo owner/name] [--json]` | Prints full details for one lesson, including `Version`, `Ready to codify`, and `Codify PR` |
| `maku learning edit L-<n> [--text T] [--class C] [--paths G]... [--repo owner/name] [--json]` | Writes a new lesson version (`L-<n> (v<N>): <text>`) |
| `maku learning stop L-<n> [--repo owner/name] [--json]` | Stops `L-<n>` |
| `maku learning resume L-<n> [--repo owner/name] [--json]` | Resumes `L-<n>` (`stopped` / `suspended` / `dormant` → `active`) |
| `maku learning codify L-<n> [--repo owner/name] [--json]` | Opens or reuses a steering-note PR for `L-<n>` and prints its URL |
| `maku learning skills [--repo owner/name] [--json]` | Lists default-branch run skills (`SKILL`, `STATE`, `OFFERED`, `LOADED`, `LAST LOAD`, `FLAG` for never-loaded) |
| `maku learning skill <name> [stop --reason R \| resume] [--repo owner/name] [--json]` | Prints one skill's metadata, files, stop history and `SKILL.md`, or stops (`--reason` required) / resumes it |
| `maku start --without-lessons ...` | Sends `withoutLessons: true` on `POST /api/handoffs/{id}/start` so the task sets `spec.learning.withoutRecall: true` |

## Run skills

The Skills tab, skill stop, and skill recommendations (see [Skills for task runs]({{< relref "/docs/use/learning/skills.md" >}})). They are on when the broker has a `factoryURL`; without it `GET /api/skills`, `GET /api/rooms/{id}/skills`, and `GET /api/skills/recommendations` answer `200 {"enabled": false}`, and detail, stop/resume, dismiss, and Find more routes answer `404` (`skills_disabled`, `recommendations_disabled`, or `find_more_off`).

### Validation rules and limits

Enforced by `internal/skills` (`skills.go`) on every skill directory under `.agents/skills/<name>/` whose `SKILL.md` carries `metadata.maku-roles`. A skill that breaks a rule is not offered and is recorded in `skills_pinned` with its refusal code.

| Property | Rule / limit | Refusal code |
|---|---|---|
| Layout & name | `.agents/skills/<name>/SKILL.md`; `<name>` matches `^[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?$` (1–64 chars) and equals frontmatter `name` | `bad_frontmatter` |
| Frontmatter & description | YAML between `---` delimiters; `description` 1–512 UTF-8 bytes after whitespace collapse | `bad_frontmatter` |
| Opt-in roles (`metadata.maku-roles`) | Space-separated subset of `implementer`, `tester`, `reviewer`; personas `triager`, `scoper`, `judge` and `publisher` receive none | `bad_roles` |
| `SKILL.md` size | At most `32 KiB` | `skill_md_too_large` |
| Files per skill | At most `64` files (`SKILL.md` included); relative slash paths ≤ 512 bytes, no `.`/`..`/`\` | `too_many_files` |
| File & total skill size | At most `256 KiB` per file; at most `1 MiB` for the whole skill | `file_too_large`, `skill_too_large` |
| Text & characters | Valid UTF-8 in every file; no control, format (`Cf`), private-use (`Co`), non-`U+FE0F` variation selector, line/paragraph separator, Hangul filler or braille blank characters (only tab and newline allowed) | `not_text`, `invisible_characters` |
| File kind & extensions | Regular files only (no symlinks or submodules); refuses `.pyc`, `.zip`, `.tar`, `.gz`, `.tgz`, `.docx`, `.pdf`, `.so`, `.exe` | `not_a_file`, `refused_type` |
| Per-role offer cap | At most `20` offered skills per role (first by name; at most `256` entries per pin) | `over_limit` |
| Secrets & maintainer stop | Redactor checks description and `SKILL.md`; stopped skills are excluded (at most `256` stopped names returned on `/v1/skills/stopped`) | `secret_found`, `stopped` |

### Broker Human API (`:8080`)

JSON bodies are strictly decoded (`DisallowUnknownFields`) and capped at `16 KiB`.

| Route | Request | Who may call, answer |
|---|---|---|
| `GET /api/skills` | `?repo=owner/name` | Repository read. `{enabled, repository, commit, viewer: {canStop, canResume}, skills: [...]}`: per skill its state (`offered`, `refused`, `stopped`), offered and loaded counts, last load, `neverLoaded`, and optional 30-day `outcome` line |
| `GET /api/skills/{owner}/{name}/{skill}` | none | Repository read. One skill with its `SKILL.md` text, files, recent load runs (up to 50), stop history and GitHub links |
| `POST /api/skills/{owner}/{name}/{skill}/actions` | `{action: "stop" \| "resume", reason}` | Repository `write` (or local operator under `human.mode: local`). `reason` is required for `stop`, at most 500 bytes, redacted. `409 bad_transition` when the skill is already stopped, or not stopped. `{skill: {name, state, by, reason, updatedAt}}` |
| `GET /api/rooms/{id}/skills` | none | Room read. Per run: skills offered, refused and loaded, loaded skills stopped afterwards, and the names stopped now |
| `GET /api/skills/recommendations` | `?repo=owner/name` | Repository read. `{enabled, repository, viewer: {maintainer}, findMore: {configured, nextAt?}, cards: [{key, rule, suggestion, detail?, why?, skill?, model, removal, at?, evidence, ids, draft?, prompt?}]}`; `draft` is included for maintainers only |
| `POST /api/skills/recommendations/dismiss` | `{repo, key, evidence}` | Repository `write` (or local operator). `key` matches `^[a-z_]{1,20}:[A-Za-z0-9:._-]{1,80}$`; `evidence` holds 1–64 closed-form ids (`L-<n>`, `room:<id>`, `skill:<name>`, `pass:<id>:<1-5>`). Returns `200 {"dismissed": true}` (reappears only with new evidence); `400 bad_recommendation` / `bad_repository`, `403 not_maintainer`, `404 recommendations_disabled` |
| `POST /api/skills/recommendations/find-more` | `{repo}` | Repository `write` (or local operator), when `human.skillRecommendations` is configured (`404 find_more_off` otherwise). Runs one bounded model pass over the last 90 days of public lessons, verdicts, failing CI checks and changed directories; capped at 1 pass per repository per hour and `dailyPasses` (default 20) per UTC day across all repositories. Non-public repositories require `human.skillRecommendations.internal.enabled` (`403 {outcome: "private"}`; unreadable visibility fails closed as non-public). Returns `{outcome, cards}` (`200` on `ok`/`empty`, `429` on `rate_limited` with `nextAt`, `504` on `timeout`, `502` on `invalid`, `503` on `unavailable`) |

A stopped skill is refused by `skill_load` with outcome `stopped`, and a run's pin records it with refusal code `stopped`.

### Tables

| Table | Holds | Grants & retention |
|---|---|---|
| `skill_stops` | One row per `(repository, name)`: `state` (`stopped` or `active`), `updated_at` | `rooms_broker`: `SELECT, INSERT, UPDATE`; RLS on |
| `skill_stop_actions` | Every stop and resume: `action`, `actor`, `reason` (at most 500 bytes, required for `stop`), `at` | `rooms_broker`: `SELECT, INSERT` only; triggers refuse `UPDATE`, `DELETE` and `TRUNCATE`; RLS on |
| `task_evidence` | Per-room factory evidence: `room_id`, `repository`, `kind` (`ci_failure` or `changed_path`), `item` (1–200 bytes), optional `detail` (1–200 bytes) and `pr` (> 0), `at`; PK `(room_id, kind, item)` | `rooms_broker`: `SELECT, INSERT`; `rooms_retention`: `SELECT (room_id), DELETE` with expired rooms; RLS on |
| `skill_rec_dismissals` | Maintainer card dismissals: `dismissal_id`, `repository`, `key`, `evidence` (1–64 closed-form ids), `actor`, `at` | `rooms_broker`: `SELECT, INSERT`; RLS on |
| `skill_rec_passes` | Find more pass log: `pass_id`, `repository`, `actor`, `at` | `rooms_broker`: `SELECT, INSERT`; `rooms_retention`: `SELECT (pass_id, at), DELETE` past 90 days (cascades to results and cards); RLS on |
| `skill_rec_results` | One pass's result: `pass_id` (FK cascade), `outcome` (`ok`, `empty`, `timeout`, `invalid`, `unavailable`), `prompt_tokens`, `completion_tokens`, `at` | `rooms_broker`: `SELECT, INSERT`; RLS on |
| `skill_rec_cards` | Model suggestions from a pass: `pass_id` (FK cascade), `ordinal` (1–5), `suggestion` (1–200 bytes), `why` (≤ 300 bytes), `evidence` (1–32 closed-form ids) | `rooms_broker`: `SELECT, INSERT`; RLS on |

A change of `skill_stops` commits only with its matching `skill_stop_actions` row.

### Factory API (`:8082`)

| Route | Answer |
|---|---|
| `GET /v1/skills/{owner}/{name}` | Every marked skill on the default branch, validated, with no file text |
| `GET /v1/skills/{owner}/{name}/{skill}` | One marked skill with its `SKILL.md` text at the head commit; `404` when it is not marked on the default branch |

Both need a human's own token, which the broker forwards, with one exception: under `human.mode: local`, whose one human carries no token, the broker calls with its own system token, the one `forge_read` posts with, which `api.systemPrincipals` maps to `system:broker`. Any other system call, a sponsored or an internal principal gets `403 human_only`. A human needs read access to the repository; the broker checks it before it calls for the local human. Every caller needs the factory that owns the repository (the fence); another factory's repository is a `404`. Neither writes anything.

## Metrics

Exported on the broker's `:9090` `/metrics` endpoint (`internal/metrics/metrics.go`). On lesson series, `repository` is lowercased and bounded to configured repositories; every other label is a closed enum (unlisted values map to `other`). Skill, evidence and recommendation series carry no repository, key, item or skill name label.

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `maku_learning_lessons` | gauge | `repository`, `state` | Repository lessons by repository and state |
| `maku_learning_actions_total` | counter | `repository`, `action` | Typed lesson actions (`teach`, `accept`, `edit`, `stop`, `resume`, `not_relevant`, `dismiss`, `codify`, `suspend`, `dormant`, `other`) |
| `maku_learning_recalls_total` | counter | `repository`, `outcome` | Recall outcomes (`served`, `empty`, `skipped`, `unavailable`, `other`) |
| `maku_learning_recall_omitted_total` | counter | `repository` | Active lessons omitted by the recall cap |
| `maku_rooms_skill_pins_total` | counter | `outcome` | Run skill pins stored (`pinned`, `empty`, `unavailable`, `other`) |
| `maku_rooms_skill_loads_total` | counter | `outcome` | `skill_load` calls (`served`, `stopped`, `unknown`, `error`, `other`) |
| `maku_rooms_skill_stop_actions_total` | counter | `action` | Maintainer skill stops and resumes (`stop`, `resume`, `other`) |
| `maku_rooms_task_evidence_total` | counter | `kind`, `outcome` | Factory task evidence posts (`kind`: `ci_failure`, `changed_path`, `other`; `outcome`: `stored`, `refused`, `other`) |
| `maku_rooms_skill_recommendation_dismissals_total` | counter | `rule` | Maintainer recommendation dismissals (`lessons_class`, `lessons_paths`, `lesson_recalled`, `ci_check`, `remove_unloaded`, `remove_worse`, `model`, `other`) |
| `maku_rooms_skill_recommendation_passes_total` | counter | `outcome` | Find more passes (`ok`, `empty`, `rate_limited`, `private`, `timeout`, `invalid`, `unavailable`, `other`) |
| `maku_rooms_skill_recommendation_tokens_total` | counter | `kind` | Find more model tokens (`prompt`, `completion`) |

Factory-side skill metrics (`maku_factory_skill_requests_total`, `maku_factory_skill_reads_total`, `maku_factory_skill_scans_total`, `maku_factory_skill_scan_duration_seconds`) are listed in [Metrics]({{< relref "/docs/reference/metrics.md#factory-metrics" >}}).
