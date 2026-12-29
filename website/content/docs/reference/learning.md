---
title: "Run skills reference"
weight: 115
description: "Run skills: validation rules, recommendations, HTTP routes, database tables, CLI commands and metrics."
diataxis: reference
---

Reference for run skills (`internal/skills`, `internal/skillrec`, `internal/store/skills.go`, `internal/store/taskevidence.go`, `internal/store/skillrecs.go`, `internal/bridgeapi/skills.go`, `internal/bridgeapi/evidence.go`, `internal/humanapi/skills.go`, `internal/humanapi/skillrecs.go`, `internal/factory/api/skills.go`, `internal/metrics/metrics.go`). For walkthroughs, see [Skills for task runs]({{< relref "/docs/use/learning/skills.md" >}}) and [Teach a rule]({{< relref "/docs/use/learning/lessons.md" >}}).

Repository lessons (`learning:` broker config, `/api/lessons*`, `maku learning list|show|edit|stop|resume|codify`, `maku_learning_*` metrics) were retired in v0.67 in favor of `AGENTS.md` rules (`POST /api/rules`, `maku teach`) and recommendations (`GET /api/advice`, [API]({{< relref "/docs/reference/api.md#8080--human-api" >}})).

![Learning. .agents/skills/‹name›/, metadata.maku-roles on default branch; maku-factory, validates rules · pins commit; Broker PostgreSQL, skill_pins · skill_stops; Implementer, tester, reviewer, loads SKILL.md on demand; Agent-Skills: ‹name›@‹sha›; Repositories → Skills, inspect · stop · resume; and 5 more](/images/diagrams/docs-reference-learning-learning.svg)

## Run skills {#run-skills}

The Skills tab on `/policies/<owner>/<name>?tab=skills`, skill stop, and the skills on the Suggestions tab (see [Skills for task runs]({{< relref "/docs/use/learning/skills.md" >}})). They are on when the broker has a `factoryURL`; without it `GET /api/skills`, `GET /api/rooms/{id}/skills`, and `GET /api/skills/recommendations` answer `200 {"enabled": false}`, and detail, stop/resume, dismiss, and Find more routes answer `404` (`skills_disabled`, `recommendations_disabled`, or `find_more_off`).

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
| File kind & extensions | Regular files only (no symlinks or submodules); refuses `.pyc`, `.zip`, `.tar`, `.gz`, `.tgz`, `.docx`, `.pdf`, `.so` or `.exe` | `not_a_file`, `refused_type` |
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
| `GET /api/skills/recommendations` | `?repo=owner/name` | Repository read. `{enabled, repository, viewer: {maintainer}, findMore: {configured, nextAt?}, cards: [{key, rule, suggestion, detail?, why?, skill?, source?, model, removal, at?, evidence, ids, draft?, prompt?}]}`; `draft` is included for maintainers only; `source` carries `{repo, commit, path, name, description}` for `import` cards |
| `POST /api/skills/recommendations/dismiss` | `{repo, key, evidence}` | Repository `write` (or local operator). `key` matches `^[a-z_]{1,20}:[A-Za-z0-9:._-]{1,80}$`; `evidence` holds 1–64 closed-form ids (`room:<id>`, `skill:<name>`, `pass:<id>:<1-5>`). Returns `200 {"dismissed": true}` (hidden from everyone on the repository for 90 days); `400 bad_recommendation` / `bad_repository`, `403 not_maintainer`, `404 recommendations_disabled` |
| `POST /api/skills/recommendations/find-more` | `{repo}` | Repository `write` (or local operator), when `human.skillRecommendations` is configured (`404 find_more_off` otherwise). Runs one bounded model pass over the last 90 days of reviewer verdicts, failing CI checks and changed directories; capped at 1 pass per repository per hour and `dailyPasses` (default 20) per UTC day across all repositories. Non-public repositories require `human.skillRecommendations.internal.enabled` (`403 {outcome: "private"}`; unreadable visibility fails closed as non-public). Returns `{outcome, cards}` (`200` on `ok`/`empty`, `429` on `rate_limited` with `nextAt`, `504` on `timeout`, `502` on `invalid`, `503` on `unavailable`) |

A stopped skill is refused by `skill_load` with outcome `stopped`, and a run's pin records it with refusal code `stopped`.

### CLI commands

`--repo` defaults to the `origin` remote of the current directory. All broker strings are filtered through `maku.SafeText`; `--json` prints the raw broker JSON response.

| Command | Effect |
|---|---|
| `maku skills [--repo owner/name] [--json]` | Lists default-branch run skills (`SKILL`, `STATE`, `OFFERED`, `LOADED`, `LAST LOAD`, `FLAG` for never-loaded). Alias: `maku learning skills` |
| `maku skill <name> [stop --reason R \| resume] [--repo owner/name] [--json]` | Prints one skill's metadata, files, stop history and `SKILL.md`, or stops (`--reason` required) / resumes it. Alias: `maku learning skill` |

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

Exported on the broker's `:9090` `/metrics` endpoint (`internal/metrics/metrics.go`). Labels are closed enums (unlisted values map to `other`); skill, evidence and recommendation series carry no repository, key, item or skill name label.

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `maku_rooms_skill_pins_total` | counter | `outcome` | Run skill pins stored (`pinned`, `empty`, `unavailable`, `other`) |
| `maku_rooms_skill_loads_total` | counter | `outcome` | `skill_load` calls (`served`, `stopped`, `unknown`, `error`, `other`) |
| `maku_rooms_skill_stop_actions_total` | counter | `action` | Maintainer skill stops and resumes (`stop`, `resume`, `other`) |
| `maku_rooms_task_evidence_total` | counter | `kind`, `outcome` | Factory task evidence posts (`kind`: `ci_failure`, `changed_path`, `other`; `outcome`: `stored`, `refused`, `other`) |
| `maku_rooms_skill_recommendation_dismissals_total` | counter | `rule` | Maintainer recommendation dismissals (`ci_check`, `import`, `remove_unloaded`, `remove_worse`, `model`, `other`) |
| `maku_rooms_skill_recommendation_passes_total` | counter | `outcome` | Find more passes (`ok`, `empty`, `rate_limited`, `private`, `timeout`, `invalid`, `unavailable`, `other`) |
| `maku_rooms_skill_recommendation_tokens_total` | counter | `kind` | Find more model tokens (`prompt`, `completion`) |

Factory-side skill metrics (`maku_factory_skill_requests_total`, `maku_factory_skill_reads_total`, `maku_factory_skill_scans_total`, `maku_factory_skill_scan_duration_seconds`) are listed in [Metrics]({{< relref "/docs/reference/metrics.md#factory-metrics" >}}).
