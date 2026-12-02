---
title: "Learning reference"
weight: 115
description: "Chart and broker configuration, /factory remember and /factory forget grammar, HTTP routes, CLI commands, and Prometheus metrics for repository lessons."
diataxis: reference
---

Reference for repository lessons (`internal/lessons`, `internal/store/lessons.go`, `internal/bridgeapi/lessons.go`, `internal/humanapi/lessons.go`, `internal/metrics/metrics.go`). For a walkthrough, see [Repository lessons]({{< relref "/docs/use/learning.md" >}}).

## Configuration

| Where | Key | Default | Effect |
|---|---|---|---|
| `charts/maku` (`values.yaml`) | `learning.enabled` | `false` | When `true`, renders `learning: {enabled: true}` into `room-broker-config` |
| `maku-broker` config (`internal/config/config.go`) | `learning.enabled` | `false` | Enables `/api/lessons`, `/api/rooms/{id}/lessons`, and `/v1/lessons*`. `GET /learning` is always served; when `false`, `GET` lesson APIs return `{"enabled": false}` and `POST` routes return `404 learning_disabled` |

## Model, bounds, and states

| Property | Rule |
|---|---|
| Identifier | `L-<n>` (`^L-[1-9][0-9]*$`), sequential per repository |
| Text cleaning (`lessons.CleanText`) | `\r\n` normalized; rejects lines starting with `#`, `<!--`, `` ``` ``, or `~~~` (`text_has_markup`); collapses whitespace runs to single spaces; rejects empty (`text_empty`); max `500` UTF-8 bytes (`text_too_long`); scans with `redact.Redactor` (`text_has_secret`, never echoing the secret); sanitizes via `sanitize.Text` |
| Scope | `repository` (`owner/name`, lowercased), optional `class` (≤ 64 non-whitespace/non-control chars), optional `paths` (≤ 32 globs, ≤ 256 bytes each), `dataClass` (`public` or `internal`) |
| Capacity | At most `200` lessons per repository outside `codified` and `dismissed` (`limit_reached`) |
| Recall selection (`lessons.Select`) | Only `active` lessons; drops `internal` lessons for non-`internal` runs; matches `class == ""` or `class == run.Class`; ranks class-specific ahead of general, then newest `updatedAt` (tie-break `number` descending); capped at `8` lessons and `2048` UTF-8 bytes of `text` (`omitted` counts skipped lessons). Factory recall times out after `2 s` |
| States | `active`, `proposed`, `stopped`, `suspended`, `dormant`, `codified`, `dismissed` |
| Actions | `teach`, `accept`, `edit`, `stop`, `resume`, `not_relevant`, `dismiss`, `codify`, `suspend`, `dormant` |
| Retention | `rooms_retention` purges `stopped` and `dismissed` lessons whose `state_at` is at least `90 days` old (`lesson_versions`, `lesson_actions`, and `lesson_recalls` cascade). `lesson_versions` and `lesson_actions` are append-only for `rooms_broker` |

## Comment command grammar

Both commands follow `commandLine` anchoring: on their own line at column 0, outside fenced code blocks and blockquotes, unedited, from a maintainer with repository `write` access. They are polled from the task's issue and pull request conversation comments in every phase and for `14 days` after a task becomes terminal (`30 s` while non-terminal, `10 min` once terminal).

| Command | Grammar & behavior |
|---|---|
| `/factory remember <text>` | Takes the rest of the line plus following non-blank lines up to the first blank line, joined with spaces. Empty text is refused (`text_empty`) |
| `/factory forget L-<n>` | Stops `L-<n>` (`active` → `stopped`) |

Refusal codes (`lessons.Refusal`): `text_empty`, `text_too_long`, `text_has_secret`, `text_has_markup`, `limit_reached`, `not_permitted`, `disabled`, `no_such_lesson`, `bad_transition`.

## Broker HTTP routes

### Human API (`:8080`)

JSON bodies are strictly decoded (`DisallowUnknownFields`) and capped at `16 KiB`. Error responses return `{code, message}` where `message` is a complete sentence.

| Route | Request / query | Response / auth |
|---|---|---|
| `GET /learning` | — | Always serves the SPA HTML shell with CSP (`200`), even when `learning.enabled` is `false` |
| `GET /api/lessons` | `?repo=owner/name&state=` (`all` or comma-separated states) | Requires repository read (`403 not_permitted`). Returns `{enabled: false}` when off; `{enabled, repository, viewer: {canTeach, canStop, canResume}, lessons, omittedLastRun}` when on |
| `POST /api/lessons` | `{repository, text, class?, paths?, dataClass?, roomID?, seq?}` | Requires repository `write`. With `roomID`, derives `dataClass` from the room (refusing body `dataClass` with `400 bad_data_class`) and sets `source` to `/r/<room>#<seq>`. Returns `201 {lesson}`, `422` on refusal, `404 learning_disabled` when off |
| `POST /api/lessons/{owner}/{name}/{number}/actions` | `{action, roomID?, runID?}` (`stop`, `resume`, `not_relevant`) | `stop` and `resume` require repository `write`; `not_relevant` requires `roomID` and room read (optional 8-char `runID`). Returns `200 {lesson}`, `404 no_such_lesson` / `learning_disabled`, `409 bad_transition` |
| `GET /api/rooms/{id}/lessons` | — | Requires room read. Returns `{enabled: false}` when off; `{enabled, repository, viewer, runs: [{runID, role, outcome, omitted?, lessons, at}]}` when on (`outcome`: `served`, `empty`, `skipped`, `unavailable`) |

### System API (`:8443`)

Authenticated as `system:factory` (`OutputClient`), admitted through the system limiter, 16 KiB strict JSON. Returns `404 {error: "learning_disabled"}` when `learning.enabled` is `false`.

| Route | Request | Response |
|---|---|---|
| `POST /v1/lessons` | `{repository, text, class?, paths?, dataClass?, author, sourceURL?}` | `201 {lesson}` or `422 {error: "lesson_refused", code, detail}` |
| `POST /v1/lessons/{owner}/{name}/{number}/actions` | `{action: "stop", actor}` | `200 {lesson}` or `404 {error: "no_lesson"}` |
| `POST /v1/lessons/recall` | `{repository, dataClass?, class?, roomID, runID, skip?}` | `200 {outcome, lessons: [{id, version, text, class, paths}], omitted}` (idempotent by `runID`) |

## CLI commands

`--repo` defaults to the `origin` remote of the current directory. All broker strings are filtered through `maku.SafeText`; `--json` prints the raw broker JSON response.

| Command | Effect |
|---|---|
| `maku learning teach <text> [--class C] [--paths GLOB]... [--repo owner/name] [--json]` | Creates an active lesson |
| `maku learning list [--state S] [--repo owner/name] [--json]` | Lists lessons (`ID`, `STATE`, `CLASS`, `USED`, `LAST USED`, `TEXT`) |
| `maku learning show L-<n> [--repo owner/name] [--json]` | Prints full details for one lesson |
| `maku learning stop L-<n> [--repo owner/name] [--json]` | Stops `L-<n>` |
| `maku learning resume L-<n> [--repo owner/name] [--json]` | Resumes `L-<n>` (`stopped` / `suspended` / `dormant` → `active`) |
| `maku start --without-lessons ...` | Sends `withoutLessons: true` on `POST /api/handoffs/{id}/start` so the task sets `spec.learning.withoutRecall: true` |

## Metrics

Exported on the broker's `:9090` `/metrics` endpoint (`internal/metrics/metrics.go`). `repository` is lowercased and bounded to configured repositories; every other label is a closed enum (unlisted values map to `other`).

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `maku_learning_lessons` | gauge | `repository`, `state` | Repository lessons by repository and state |
| `maku_learning_actions_total` | counter | `repository`, `action` | Typed lesson actions (`teach`, `accept`, `edit`, `stop`, `resume`, `not_relevant`, `dismiss`, `codify`, `suspend`, `dormant`, `other`) |
| `maku_learning_recalls_total` | counter | `repository`, `outcome` | Recall outcomes (`served`, `empty`, `skipped`, `unavailable`, `other`) |
| `maku_learning_recall_omitted_total` | counter | `repository` | Active lessons omitted by the recall cap |
