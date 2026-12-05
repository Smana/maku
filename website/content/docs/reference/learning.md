---
title: "Learning reference"
weight: 115
description: "Chart and broker configuration, /factory remember and /factory forget grammar, HTTP routes, codify, CLI commands, and Prometheus metrics for repository lessons."
diataxis: reference
---

Reference for repository lessons (`internal/lessons`, `internal/store/lessons.go`, `internal/bridgeapi/lessons.go`, `internal/humanapi/lessons.go`, `internal/factory/codify/`, `internal/factory/api/lessons.go`, `internal/metrics/metrics.go`). For a walkthrough, see [Repository lessons]({{< relref "/docs/use/learning.md" >}}).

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
| `maku start --without-lessons ...` | Sends `withoutLessons: true` on `POST /api/handoffs/{id}/start` so the task sets `spec.learning.withoutRecall: true` |

## Run skills

The Skills tab and the skill stop (see [run skills]({{< relref "/docs/use/skills.md#see-and-stop-run-skills" >}})). They are on when the broker has a `factoryURL`; without it `GET /api/skills` and `GET /api/rooms/{id}/skills` answer `200 {"enabled": false}`, and the skill detail and actions routes answer `404 skills_disabled`.

### Broker Human API (`:8080`)

| Route | Request | Who may call, answer |
|---|---|---|
| `GET /api/skills` | `?repo=owner/name` | Repository read. `{enabled, repository, commit, viewer: {canStop, canResume}, skills: [...]}`: per skill its state (`offered`, `refused`, `stopped`), offered and loaded counts, last load and `neverLoaded` |
| `GET /api/skills/{owner}/{name}/{skill}` | none | Repository read. One skill with its `SKILL.md` text, files, stop history and links |
| `POST /api/skills/{owner}/{name}/{skill}/actions` | `{action: "stop" \| "resume", reason}` | Repository `write`. `reason` is required for `stop`, at most 500 bytes, redacted. `409 bad_transition` when the skill is already stopped, or not stopped. `{skill: {name, state, by, reason, updatedAt}}` |
| `GET /api/rooms/{id}/skills` | none | Room read. Per run: skills offered and loaded, loaded skills stopped afterwards, and the names stopped now |

A stopped skill is refused by `skill_load` with outcome `stopped`, and a run's pin records it with refusal code `stopped`.

### Tables

| Table | Holds | Grants for `rooms_broker` |
|---|---|---|
| `skill_stops` | One row per `(repository, name)`: `state` (`stopped` or `active`), `updated_at` | `SELECT, INSERT, UPDATE`, row-level security on |
| `skill_stop_actions` | Every stop and resume: `action`, `actor`, `reason` (at most 500 bytes, required for `stop`), `at` | `SELECT, INSERT` only; a trigger refuses `UPDATE`, `DELETE` and `TRUNCATE`; row-level security on |

A change of `skill_stops` commits only with its matching `skill_stop_actions` row.

### Factory API (`:8082`)

| Route | Answer |
|---|---|
| `GET /v1/skills/{owner}/{name}` | Every marked skill on the default branch, validated, with no file text |
| `GET /v1/skills/{owner}/{name}/{skill}` | One marked skill with its `SKILL.md` text at the head commit; `404` when it is not marked on the default branch |

Both need a human's own token, which the broker forwards, with one exception: under `human.mode: local`, whose one human carries no token, the broker calls with its own system token, the one `forge_read` posts with, which `api.systemPrincipals` maps to `system:broker`. Any other system call, a sponsored or an internal principal gets `403 human_only`. A human needs read access to the repository; the broker checks it before it calls for the local human. Every caller needs the factory that owns the repository (the fence); another factory's repository is a `404`. Neither writes anything.

### Stop metric

`maku_rooms_skill_stop_actions_total{action}` counts stops and resumes (`stop`, `resume`); see [metrics]({{< relref "/docs/reference/metrics.md" >}}).

## Metrics

Exported on the broker's `:9090` `/metrics` endpoint (`internal/metrics/metrics.go`). `repository` is lowercased and bounded to configured repositories; every other label is a closed enum (unlisted values map to `other`).

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `maku_learning_lessons` | gauge | `repository`, `state` | Repository lessons by repository and state |
| `maku_learning_actions_total` | counter | `repository`, `action` | Typed lesson actions (`teach`, `accept`, `edit`, `stop`, `resume`, `not_relevant`, `dismiss`, `codify`, `suspend`, `dormant`, `other`) |
| `maku_learning_recalls_total` | counter | `repository`, `outcome` | Recall outcomes (`served`, `empty`, `skipped`, `unavailable`, `other`) |
| `maku_learning_recall_omitted_total` | counter | `repository` | Active lessons omitted by the recall cap |
