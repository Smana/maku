---
title: "The room log"
weight: 30
description: "The room log's PostgreSQL schema, its three roles and their grants, the append-only guarantees, sealing, retention, the bridge lease and the migrations."
diataxis: reference
aliases:
  - /docs/room-log/
---

The log is one PostgreSQL database, `rooms` (Postgres 16 or later: a CloudNativePG cluster, a
managed service, or any server `maku db bootstrap` prepares). Two tables hold it: `rooms`, one row per room that doubles as its sequencer, and `events`, the log
itself. The broker may append and read, never rewrite. The database enforces the guarantees below
(grants, a trigger and an insert check), so even a compromised broker cannot unseal a room, re-date
it into early deletion, or leave a gap.

## Contents

- [Schema](#schema)
- [The guarantees](#the-guarantees)
- [Append](#append)
- [Output events](#output-events)
- [Sealing and closing](#sealing-and-closing)
- [Retention](#retention)
- [The bridge lease](#the-bridge-lease)
- [Migrations with Atlas](#migrations-with-atlas)

## Schema

![Schema. rooms; events; queue; rooms to events: "holds"; rooms to queue: "queues"](/images/diagrams/docs-reference-room-log-schema.svg)

`events` has primary key `(room_id, seq)` and a unique key `(room_id, origin_client, origin_seq)`.
Later migrations add columns, tables and indexes (see [migrations](#migrations-with-atlas)).

### Roles

| Role | Created by | Can | Used by |
|---|---|---|---|
| `rooms_owner` | `maku db bootstrap`, or the platform's database operator; owns the database | Owns the schema. No `CREATEROLE` | The migrations (`maku-broker migrate`) |
| `rooms_broker` | The same, owning no database | `SELECT`, `INSERT` on `events`, `skill_pins`, `skill_pin_entries`, `skill_loads`, `skill_stop_actions`, `task_evidence`, `skill_rec_dismissals`, `skill_rec_passes`, `skill_rec_results` and `skill_rec_cards`; `SELECT`, `INSERT` and a column-level `UPDATE` on `rooms`; `SELECT`, `INSERT` and an `UPDATE` of `state` and `run_id` only on `queue`; `SELECT`, `INSERT`, `UPDATE` on `skill_stops`; `SELECT`, `INSERT`, `UPDATE`, `DELETE` on `advice_answers`, `advice_tips`, `advice_prefs`, `advice_readiness_dismissals` and `advice_fixes`; on `approvals`, an `UPDATE` of the close columns only | The broker |
| `rooms_retention` | The same, owning no database | `DELETE` on `events`, `queue`, `approvals`, `skill_pins`, `task_evidence`, `advice_answers` and `rooms`, and `SELECT` on their `room_id` and `rooms`'s expiry columns only, narrowed by row-level security to expired rooms; plus `SELECT (pass_id, at), DELETE` on `skill_rec_passes` past 90 days (cascading to `skill_rec_results` and `skill_rec_cards`), `SELECT (updated_at), DELETE` on `advice_tips` past 90 days, and `SELECT (state, updated_at), DELETE` on dismissed `advice_fixes` past 90 days | The retention job |

Each role connects with its own DSN, from its own Secret (key `uri` by default): the chart's
`broker.database.brokerSecret`, `ownerSecret` and `retentionSecret`. `maku db bootstrap` creates the
three roles and the database on an external server with an admin DSN read from the environment,
verifies the invariants below, and writes the three Secret manifests; `--rotate-passwords` rotates
them. A platform that runs its own operator (CloudNativePG managed roles, generated passwords)
provides the same three Secrets instead.

## The guarantees

The guarantees live in the database, not the broker: a bug or a compromise in the broker cannot
cross them.

| Guarantee | Enforced by | Proved by |
|---|---|---|
| The broker cannot change or delete an event | Grant: `rooms_broker` has only `SELECT`, `INSERT` on `events` | `TestBrokerRoleIsAppendOnly` (`42501 permission denied`) |
| `seq` is gapless per room, from 1 | Row lock: every append increments `rooms.last_seq` in the same transaction as its insert, and a rollback undoes the increment. A `BEFORE INSERT` check on `events` adds: `seq` must equal the room's `last_seq` | `TestAppendIsGapless`; `TestBrokerRoleIsAppendOnly` (`insert out of sequence`, `skip a seq`, `skip a seq behind a temporary table`) |
| An append is idempotent | Unique key `(room_id, origin_client, origin_seq)`, read under the row lock; a replay rolls back and returns the stored event | `TestAppendIsIdempotentAndStaysGapless` |
| Nothing appends to a sealed room | The store refuses under the row lock (`ErrSealed`, `410 sealed`). The database checks it too: the `events` insert check refuses a sealed room | `TestSealedRoomRefusesAppends`; `TestBrokerRoleIsAppendOnly` (`insert into a sealed room`, `advance a sealed room`) |
| A sealed room stays sealed | Trigger: a `rooms_owner`-owned `BEFORE UPDATE` trigger refuses `sealed` going from true to false | `TestBrokerRoleIsAppendOnly` (`reopen a sealed room`) |
| `closed_at` is set once, to the time of closing | The same trigger: `closed_at` may only move from null to `now()` | `TestBrokerRoleIsAppendOnly` (`backdate a close`, `close without sealing`, `move a close date`) |
| `retention` and `room_id` never change | The same trigger, behind the column grant, which already refuses the broker | `TestBrokerRoleIsAppendOnly` (`shorten retention`, `backdate and shorten together`: `42501`) |
| `last_seq` moves only by +1 | The same trigger | `TestBrokerRoleIsAppendOnly` (`jump last_seq`, `rewind last_seq`) |
| The broker updates only what it must move on `rooms` | Grant: a column-level `UPDATE` instead of the table-wide one, and no `FOR ALL` policy | `TestBrokerRoleIsAppendOnly` (`shorten retention`, `create a sealed room`, `delete a room`) |
| Retention deletes only sealed rooms closed longer ago than their retention | Row-level security on `rooms_retention`: `sealed` and `closed_at < now() - retention` | `TestRetentionDeletesOnlyExpiredSealedRooms`, `TestPurgeExpired` |
| Retention never reads a transcript | Grant: `rooms_retention` may `SELECT` only `events.room_id` and the expiry columns of `rooms` (`room_id`, `sealed`, `closed_at`, `retention`); its `SELECT` policies show only expired rooms | `TestRetentionRoleCannotReadTranscripts` (`42501`, and a live room's rows invisible) |
| The driver token moves only with its epoch, and on the record | A column grant on the driver columns; trigger `rooms_driver_fenced`: `driver_epoch` steps by one, `driver` and `fallback_driver` change only with it, never in a sealed room, and the fallback is the previous system holder; deferred `rooms_epoch_has_event`: each new epoch has its `driver` event, appended after the move and naming its `from` and `to`, by commit. The store fences a change on the expected epoch under the row lock (`ErrStaleEpoch`), and refuses a change to no principal or to the holder (`ErrInvalidDriver`) and a key stored for another event type (`ErrKeyConflict`) | `TestDriverChangeIsFenced`, `TestDriverChangeRefusesBadTargetsAndForeignKeys`; `TestBrokerRoleIsAppendOnly` (the `move the driver …` and `move the fallback …` cases) |
| A queued message is an event, and its text and author never change | Trigger `queue_is_its_event`: a row enters only with its queued message, by that event's actor and with its text, never in a sealed room; foreign key `(room_id, ref)` to `events (room_id, seq)`; `run_id` matches `^[a-z2-7]{8}$`; the broker may `UPDATE` only `queue.state` and `queue.run_id` | `TestBrokerRoleIsAppendOnly` (`queue a message with no event`, `queue someone's message as another's`, `queue into a sealed room`; `rewrite a queued message`, `re-attribute a queued message`: `42501`) |
| A queued message moves once | The same trigger, and `SetQueued` (`ErrBadMove`): a row enters `queued`, naming no run, and moves out of it once, to `removed` (no run), `promoted` or `consumed` (naming the run); the diagram below | `TestQueueStateMachine`; `TestBrokerRoleIsAppendOnly` (`re-queue a queued message`, `consume without naming the run`, `move a removed message again`, `enter the queue as consumed`, `enter the queue naming a run`) |
| A brief's messages are consumed exactly when its run is on the record | `RecordRunRequest`: one transaction moves the quoted messages still queued to `consumed` and appends `state_changed{run_requested}` naming them; a replayed key moves nothing | `TestRecordRunRequest`, `TestRecordRunRequestRefusals` |
| A lease expires only from a lapsed human | `ExpireDriver` re-checks, under the row lock, that a human holds the token at the expected epoch, still disconnected over 2 min or idle over 15 min, and that the target is the fallback (`ErrNotLapsed`) | `TestExpireDriver` |
| A decision past its deadline never wins | `Decide` reads `expires_at <= now()` under the room's row lock, the lock every close takes, in the transaction that would record the decision: a late one closes the approval as `expired` and is `ErrApprovalExpired`. The 30 s sweep only closes what nobody tried to decide | `TestADecisionPastTheDeadlineIsRefused`, `TestALateDecisionNeverBeatsTheSweep` |
| A full room seals itself | The store: at 100 000 events or 256 MiB the append also writes the seal | `TestLimitSealsTheRoom` |
| An oversize payload keeps its slot | The store replaces a payload over 64 KiB with a stub | `TestOversizePayloadIsStubbed` |
| A value Postgres refuses keeps its slot | `IsDataError` spots SQLSTATE class 22; the API stores a stub instead | `TestNULIsADataError`, `TestARefusedPayloadBecomesAStub` |
| One bridge holds a room | The lease in the room's row, shared by every replica | `TestBridgeLeaseIsSharedAndExpires`, `TestTheLeaseHoldsAcrossReplicas`, `TestAQuietRunKeepsItsRoom` |
| A displaced bridge cannot append | Renewing the lease reports whether it is still held, and an append carries the expected `bridge_run`, checked under the row lock. `POST /v1/bridge/events` answers `409` when it is not held | `TestDisplacedBridgeIsFenced`, `TestADisplacedBridgeGets409AndWritesNothing`, `TestAnEmptyBatchRenewsTheLeaseFenced`, `TestAHeartbeatThatFindsTheLeaseGoneStops` |
| Skill stop history is immutable and paired with every state change | Grants (`rooms_broker` has `SELECT, INSERT` only on `skill_stop_actions`), triggers `skill_stop_actions_append_only` (`BEFORE UPDATE OR DELETE`) and `skill_stop_actions_no_truncate` (`BEFORE TRUNCATE`), and deferred constraint trigger `skill_stop_has_action` requiring a matching `stop`/`resume` action row at `now()` for every `skill_stops` insert or state change; RLS enabled on both tables | `internal/store` skill stop tests |
| Task evidence and recommendation tables are append-only for the broker and bounded in Postgres | `rooms_broker` holds `SELECT, INSERT` only with RLS on `task_evidence`, `skill_rec_dismissals`, `skill_rec_passes`, `skill_rec_results` and `skill_rec_cards`; `CHECK` constraints bound lengths and `skill_rec_evidence_ok` holds every evidence array element to `L-<n>`, `room:<id>`, `skill:<name>` or `pass:<id>:<1-5>` | `internal/store` evidence and recommendation tests |

The exact column list of the `UPDATE` grant and the trigger's error messages are in
`internal/store/migrations/20260927120000_rooms.sql`; this page describes their contract.

A queued message's row:

![The guarantees. queued; removed; promoted; consumed; queued to removed: its author or the driver, or an edit by its author; queued to promoted: the driver, as steering for the running run; queued to consumed: the next run's brief](/images/diagrams/docs-reference-room-log-the-guarantees.svg)

An edit (`maku queue edit`, the `notes` tool's `edit`, or the room's dock) is one transaction: the new text is enqueued by the same author, `causedBy` the old note, and the old one moves to `removed` with `state_changed{queued_removed, ref, replacedBy}`. Only the author may edit; the driver may remove someone else's note, never rewrite it.

## Append

One transaction per event. The row lock on `rooms` serialises every writer of a room across every
broker replica, so `seq` is gapless without an application lock.

![Append. Writer (bridge, API, controller); Store; Postgres; alt; opt; Writer (bridge, API, controller) to Store: Append(draft with idempotency key); Store to Postgres: BEGIN; Store to Postgres: UPDATE rooms SET last_seq = last_seq + 1, bytes = bytes + n RETURNING last_seq, bytes, sealed; Store to Postgres: ROLLBACK; Store to Writer (bridge, API, controller): ErrNoRoom; and 8 more](/images/diagrams/docs-reference-room-log-append.svg)

The caller redacts first: every payload passes through the redactor before `Append` (see
[security]({{< relref "/docs/reference/security-controls.md#redaction" >}})).

## Output events

The hardening track's safe outputs are `message` events carrying one `output` record, never
text, with `delivery: none`, so no run is ever handed one:

| Kind | Written by | Record |
|---|---|---|
| `output_requested` | The run, through the broker's MCP tools | `id` (16-hex), `type`, `digest` (64-hex), the payload |
| `output_applied` | The factory | The request's `id`, `type`, `digest`, the GitHub `object` it wrote, and optional `audit` findings |
| `output_refused` | The factory | The request's `id`, `type`, `digest`, one snake_case `reason`, and optional `audit` findings (T5 runs in audit after a refusal too) |
| `output_shadowed` | The factory, under `hardening.mode: audit` | A write the run made with its own token: `id`, `type`, `digest`, the GitHub `object`, the would-refuse `reason` (or `would_wait`) if any, and up to 5 `audit` findings, each a layer (`t1_schema` to `t5_classifier`) and a reason |
| `output_waiting` | The factory | Not an answer: a `push` held for a maintainer's approval of its digest. `id`, `type: push`, `digest`, `reason: protected_path_needs_approval`, and the approval's `approvalId` (a ULID). The answer follows once the approval closes: `output_applied`, or `output_refused` with `approval_denied`, `approval_expired` or `output_superseded` |
| `input_read` | The broker (`system:room-broker`, its own origin), once per `forge_read` call | What the run read through it (`checks` only outside `hardening.mode: enforce`): the `target` (`issue`, `pr` or `checks`), the lowest trust level delivered (`min`), the items `withheld` per source kind, and each kind and level delivered (`sources`). Counts and levels only, never the text. The factory folds a run's records into `status.inputTrust` |

Only a request carries the payload; an answer or a shadow never repeats the written text, and
a record's `bytes` is at most 8 MiB.

A reader trusts the broker's stamp, never the payload (`envelope.ReadOutput`). Every output event
must come by the client origin. A request counts only from the run's own agent actor
(`agent:<runId>`), and an answer, a shadow or a wait only from the actor `system:factory`, matched
exactly. Every record is validated on every read. The factory's two readers both go through it:
the applier, which answers a request only when it is stamped so, and the drill scorer, for which
an answer the factory did not stamp neither answers a request nor scores, so the request reads
`request_unanswered`.

An applied `output_applied` digests the payload as the factory published it, after T2. Its
GitHub object carries the output id, so a crash between the write and the answer never writes
twice: `Agent-Output: <id>` in the pull request's footer, and `<!-- maku-output:<id> -->` as the
last line of a comment or an issue body. The applier reads a room to its last seq before it
answers anything, and a request whose own write it finds is answered `output_applied` without a
second check. A refusal GitHub makes for good is `output_unavailable`. A request still
unanswered when its run's answer wait runs out, under the kill switch for instance, is
`output_expired`.

The factory writes its four kinds through
[`POST /v1/rooms/{id}/outputs`]({{< relref "/docs/reference/api.md#post-v1roomsidoutputs" >}}). The append's idempotency key is
`origin_client = <principal>:output:<kind>` and `origin_seq` = the output id's 8 bytes as a
positive integer. A retry of an answer therefore returns the stored event and never writes a
second one.

## Run timings events

As a run ends, the harness calls [`room_timings`]({{< relref "/docs/reference/api.md#8090--room-tools" >}}) to append one numeric-only `message{kind: run_timings, delivery: none, timings}` event (`origin: client`, `actor: agent:<runId>`). The `timings` object carries `phases` (closed set `boot`, `clone`, `install`, `conversation`, `checks`, `fix`, `other`, each in `0–86400` seconds), `checkRuns` (`0–8`), and `steps` (`0–10000`), with no free-text field. Only the factory reads it when the run finishes.

## Sealing and closing

| Trigger | Final event | Effect |
|---|---|---|
| The `Room` CR is deleted (by hand, or by the factory once a task has ended): its finalizer deletes the room's runs, then closes the log | `state_changed{kind: room_phase, phase: Closed, reason: "room deleted"}` | `sealed = true`, `closed_at = now()`: the retention clock starts |
| The room reaches 100 000 events or 256 MiB | `state_changed{kind: limit, events, bytes}` | Same |
| The owner closes the room (the `close` action) | `state_changed{room_phase: Closed}` | Same |

The seal is itself an event, with the fixed key `broker:seal/1`, so it is appended at most once.
Closing a sealed room is a no-op. After the seal every append gets `ErrSealed`, and a bridge that
receives `410 sealed` stops mirroring.

## Retention

A daily CronJob, `room-broker-retention` (03:17, `concurrencyPolicy: Forbid`), runs
`maku-broker retention` as `rooms_retention`. It deletes the events, then the row, of every room
closed longer ago than its own retention, one room per transaction, each under its own
`statement_timeout` of 10 minutes (`SET LOCAL`; the broker's sessions keep 15 s). The purged room is
sealed and expired, so a long `DELETE` blocks no writer. The CronJob's `activeDeadlineSeconds`, if
set, must exceed those 10 minutes. Its `WHERE` clause repeats what row-level security already
enforces: the role cannot see, let alone delete, anything else.

| Setting | Value |
|---|---|
| `Room.spec.retention` | `<n>d`, 1 to 9999 days; default `90d`. Copied into `rooms.retention` when the row is created and never changed afterwards |
| Clock | Starts at `closed_at`, the seal |
| Sizing | About 4 MB per run; 20 runs a day for 90 days is about 7 GB on a 20 Gi volume. `RoomLogDiskFilling` fires at 80 % |
| Later tables | `queue`, `approvals`, `webhook_cursors`, `output_bundles`, `run_screenshots`, `skill_pins` (cascading to `skill_pin_entries` and `skill_loads`), `task_evidence`, `team_mentions` and `advice_answers` are deleted before `events` and the `rooms` row; each is readable by `rooms_retention` only as `room_id` of an expired room under RLS. Outside room logs, `rooms_retention` also prunes expired `chat_link_codes` (past `expires_at + 1 day`), expired `chat_threads` (default 30 days, refreshed on each upsert, patch or verified action), expired `chat_replay_fence` rows (`expires_at < now()`), `skill_rec_passes` older than 90 days (`at < now() - interval '90 days'`, cascading to `skill_rec_results` and `skill_rec_cards`), `advice_tips` older than 90 days (`updated_at < now() - interval '90 days'`), and dismissed `advice_fixes` older than 90 days (`state = 'dismissed' AND updated_at < now() - interval '90 days'`), each under its own RLS policy; `chat_links`, `skill_stops`, `skill_stop_actions`, `skill_rec_dismissals`, `advice_prefs` and `advice_readiness_dismissals` have no expiry |

A forked room copies its source's events, at most 5,000 of them and 32 MiB, so a fork survives its source's purge.

## The bridge lease

One `Running` run per room is enforced where every replica can see it: in the room's row.

| Step | Rule |
|---|---|
| `hello` | `ClaimBridge` locks the row. Another run keeps the lease for as long as it is live in the `AgentRun` watch, however long since its bridge was seen, and also while this replica's watch has not synced yet and does not know it: a quiet or cut-off bridge may still have a harness at work. Otherwise the caller takes it |
| Refused | `409 room_busy`, and one `state_changed{kind: limit, reason: concurrent_run, running: <holder>}` |
| Renewal | Every batch the holder pushes checks that it still holds the lease: an unlocked `SELECT` on (room, run) in `TouchBridge`, nothing is stamped. Only an append checks under the row lock. A bridge with nothing to push for 30 s sends an empty batch, so a displaced bridge learns it within 30 s. Time alone never frees the lease |
| A run that ended | Frees the lease at once |
| A holder whose pod died | Blocks the room until its run ends: a lost pod ends the run `PodLost`, and a hung one ends at its deadline |
| Fencing | Each append checks, under the same row lock, that the caller's run still holds the lease; a displaced bridge gets `409` and appends nothing |

The broker cannot refuse to *create* a second run (it creates none), but no second run joins the
room while the first is live. The second run still spends tokens until someone deletes it.

The driver token uses the same pattern: every driver-only action carries `driverEpoch`,
and applies only if `UPDATE rooms … WHERE driver_epoch = $epoch` matches.

## Migrations with Atlas

![Migrations with Atlas. internal/store/migrations/*.sql, embedded in maku-broker; init container, maku-broker migrate, (rooms_owner DSN); rooms database; maku-broker serve, (rooms_broker DSN); refuses to start; init container, maku-broker migrate, (rooms_owner DSN) to rooms database: applies in name order, records each file's SHA-256; and 1 more](/images/diagrams/docs-reference-room-log-migrations-with-atlas.svg)

| Item | Where |
|---|---|
| Migration files | `internal/store/migrations/<timestamp>_<name>.sql`, applied in name order; embedded in the broker image |
| Integrity file | `internal/store/migrations/atlas.sum`, which `task check` validates offline |
| Applied by | `maku-broker migrate`, the broker pod's `migrate` init container when `broker.database.ownerSecret` is set. It connects as `rooms_owner` and refuses a DSN for any other role. It records each file's SHA-256 in `room_broker_revisions` and refuses a database whose applied file changed, or that holds a version this binary does not ship |
| Without `ownerSecret` | No init container: apply the migrations yourself (an Atlas operator reading `internal/store/migrations/kustomization.yaml`'s ConfigMap, for instance). The broker refuses a schema older than its binary |

| Migration | Adds |
|---|---|
| `20260927120000_rooms.sql` | `rooms`, `events`, the grants and row-level security; the trigger, the insert check and the column grant behind the guarantees |
| `20260929120000_verdicts.sql` | The partial index `events_agent_verdicts`: agents' review verdicts, which the leader posts to GitHub; `CONCURRENTLY`, outside a transaction (`atlas:txmode none`) |
| `20261001120000_driver_queue.sql` | `rooms.driver_acted_at`, the broker's `UPDATE` grant on the driver columns, the epoch triggers, the `queue` table |
| `20261001130000_delivery_indexes.sql` | The partial indexes `events_deliveries` and `events_acks` a bridge stream reads; `CONCURRENTLY`, outside a transaction |
| `20261001140000_brief_index.sql` | The partial index `events_brief`: agent handoffs and review verdicts, run requests and participants, which `start_run` reads; `CONCURRENTLY`, outside a transaction |
| `20261005120000_approvals.sql` | The `approvals` table: a row is its `approval_requested` event and closes once, with its `approval_decided` (trigger `approvals_are_their_events`, deferred `approvals_decision_has_event`); the broker updates only the close columns |
| `20261005130000_approval_indexes.sql` | The partial indexes `approvals_pending`, `events_decisions`, `events_decision_acks` and `events_tool_results`; `CONCURRENTLY`, outside a transaction |
| `20261008120000_task_facts_index.sql` | The partial index `events_task_facts`: each room's latest `state_changed{kind: task}`, which the `Room` reconciler reads every pass; `CONCURRENTLY`, outside a transaction |
| `20261023120000_webhooks.sql` | Webhook delivery state: each subscriber's cursor per room and whether it is disabled; written by the leader only, no event content |
| `20261028120000_slack_links.sql` | The first self-serve chat links and their one-time codes, stored by SHA-256 only (copied into `chat_links` later) |
| `20261105120000_approval_binding.sql` | A `forge.push` approval's durable binding: the branch the run may push to, never a commit |
| `20261108120000_approval_grants.sql` | Saved approval grants (approval memory): `approval_grants`, the current state, and `approval_grant_events`, the insert-only audit |
| `20261108130000_policy_promotions.sql` | The audit of each promotion request and each operator exception |
| `20261112120000_intent_samples.sql` | Chat replies a channel opted in to store, with the classifier's label, deleted at `expires_at` |
| `20261113120000_output_bundles.sql` | The git bundle a run's push carries (at most 8 MiB), beside the log, which records only its digest and size |
| `20261113130000_approval_digest.sql` | Digest-bound approvals: a push touching a protected path waits for approval of its bundle's digest |
| `20261113140000_drill_reports.sql` | Injection drill reports, once per id, written by the factory alone |
| `20261120120000_github_links.sql` | The GitHub account link: the numeric GitHub id each human proved, never a token |
| `20261121120000_handoffs.sql` | Stored handoff plans, held 24 hours and bound to the principal that asked |
| `20261123120000_query_indexes.sql` | Partial indexes for output events, the last harness status, error and end, and the latest drill; `CONCURRENTLY`, outside a transaction |
| `20261124120000_policy_promotion_pull_requests.sql` | A promotion's branch and pull request URL |
| `20261125120000_handoff_starts.sql` | Web **New task** starts: which signed-in human the broker filed a handoff for, which the factory's intake checks |
| `20261126120000_run_screenshots.sql` | Run screenshots, re-encoded, beside the log, which records only a `screenshot` event's metadata |
| `20261129120000_chat_seam.sql` | Provider-agnostic chat tables (`chat_links`, `chat_link_codes`, `chat_threads`, `chat_replay_fence`), copying `slack_links` into `chat_links` (`provider = 'slack'`) while keeping `slack_links` and `slack_link_codes` for one release; grants and RLS for `rooms_broker` and `rooms_retention`. `events` remains strictly append-only (`SELECT, INSERT` for `rooms_broker`) |
| `20261129130000_chat_threads_per_room.sql` | Re-keys `chat_threads` by `(provider, workspace_id, room_id)` with a plain index on `(provider, workspace_id, channel_id, thread_id)` so one thread hosts several rooms, and adds `end_message_id`, `done_mentioned` and a column nothing reads any more |
| `20261130120000_amendment_index.sql` | The partial index `events_amendments` on `events (room_id, seq)` where `type = 'message' AND actor_kind = 'human' AND payload->>'kind' = 'task_amended'`; `CONCURRENTLY`, outside a transaction. `store.BriefSources` reads the newest amendments (up to 64, ≤ 2 KiB each, `delivery: none`, redacted) so `brief.Build` quotes them inside the untrusted-data fence of every subsequent run's brief, and `store.Prompters` reads the same messages so amenders are counted as prompters under four-eyes |
| `20261211120000_tool_results_hash_index.sql` | Replaces the partial index `events_tool_results` with `(room_id, run_id, md5(payload->>'callId')) WHERE type = 'tool_result'` (`DROP`/`CREATE INDEX CONCURRENTLY`, outside a transaction), bounding the index key below PostgreSQL v4 B-tree's 2,704-byte row maximum when model providers embed multi-kilobyte signatures in `callId`; `store.answeredSQL` matches on `md5(...)` first and rechecks exact equality on `payload->>'callId'` while keeping the full `callId` intact in `payload` |
| `20261212120000_run_skills.sql` | Adds `skill_pins` (one row per run: repository, role, commit, outcome), `skill_pin_entries` (each skill offered or refused, with its SKILL.md text and file list) and `skill_loads` (each `skill_load` call and its outcome). The broker appends and reads; only `rooms_retention` deletes pins, with an expired room, and the entries and loads follow by cascade |
| `20261215120000_skill_stops.sql` | Adds `skill_stops` (`repository`, `name`, `state` in `stopped`/`active`, `updated_at`) and append-only `skill_stop_actions` (`action`, `actor`, `reason` ≤ 500 bytes, required for `stop`, `at`), with RLS, deferred constraint trigger `skill_stop_has_action`, immutability triggers `skill_stop_actions_append_only` and `skill_stop_actions_no_truncate`, and adds `'stopped'` to `skill_pin_entries`'s `refusal` check constraint |
| `20261220120000_task_evidence.sql` | Adds `task_evidence` (`room_id`, `repository`, `kind` in `ci_failure`/`changed_path`, `item` 1–200 bytes, `at`; PK `(room_id, kind, item)`, index `task_evidence_repo`) with RLS: `SELECT, INSERT` for `rooms_broker`; `SELECT (room_id), DELETE` for `rooms_retention` on expired rooms |
| `20261220130000_skill_recommendations.sql` | Adds `skill_rec_dismissals`, `skill_rec_passes`, `skill_rec_results` and `skill_rec_cards` (the latter two cascading from `skill_rec_passes`), closed-form evidence validator `skill_rec_evidence_ok`, and RLS: `SELECT, INSERT` for `rooms_broker`; `SELECT (pass_id, at), DELETE` on `skill_rec_passes` for `rooms_retention` past 90 days |
| `20261220140000_forked_from_index.sql` | Adds partial index `events_forked_from` on `events (room_id, seq)` where `type = 'state_changed' AND payload->>'kind' = 'forked_from'` (`CONCURRENTLY`, outside a transaction) so `SkillOutcomes` finds a forked room's fork point without walking its full log |
| `20261221120000_task_evidence_detail.sql` | Adds nullable `detail` (1–200 bytes, failing check summary) and `pr` (`> 0`, pull request number) columns to `task_evidence`; existing table grants cover both |
| `20261226120000_drop_slack_links.sql` | Copies `slack_links` into `chat_links` once more (`ON CONFLICT DO NOTHING`), then drops `slack_links` and `slack_link_codes`, which nothing reads since `chat_seam` |
| `20261227214818_advice.sql` | Adds stage-1 recommendations tables: `advice_answers` (per-room, per-principal answer to "What went wrong?"), `advice_tips` (per-principal, per-repository tips and state), and `advice_prefs` (per-principal `ask` and `at_start` switches), with RLS and retention policies (`advice_answers` purged with expired rooms; `advice_tips` past 90 days) |
| `20261228215702_advice_fine.sql` | Adds `'fine'` ("nothing was wrong") to `advice_answers.answer`'s check constraint |
| `20261229073000_advice_readiness.sql` | Adds `advice_readiness_dismissals` (per-maintainer dismissal of a repository's day-one setup checks) with RLS |
| `20261229080000_advice_fixes.sql` | Adds `advice_answers.repository` (indexed for 30-day per-repository pain counts) and `advice_fixes` (anonymous per-repository recurring-pain fixes and 30-day before/after impact counts; no person column) with RLS and 90-day retention of dismissed rows |
| `20261229120000_advice_dm.sql` | Adds `advice_prefs.dm_at` to rate-limit recommendation Slack DMs to at most once a day per person |
| `20261231120000_handoff_slices.sql` | Adds `handoff_slices`: which issues of a stored handoff are filed, so a plan is filed once however often it is started. A row goes with its handoff |
| `20270101100000_handoff_starts_step_up_shown.sql` | Adds `handoff_starts.step_up_shown`: whether the start showed what a task may cost once it has stepped up |
| `20270101120000_handoff_project.sql` | Adds `handoff_slices.to_start`: an issue of a plan in a project is filed, and not started yet |

**`atlas.sum` must match the directory.** It is a checksum of every migration file and of their
order. Atlas refuses to apply a directory whose files do not match it, which catches a migration
edited after it was hashed, and two branches adding migrations out of order. After adding or editing
a file, regenerate it and validate:

```bash
atlas migrate hash --dir file://internal/store/migrations
atlas migrate validate --dir file://internal/store/migrations
```

Commit the new `atlas.sum` with the SQL. A migration that has run anywhere is never edited again:
add a new file.

The `GRANT`s name login roles the migration does not create (`rooms_owner` has no `CREATEROLE`):
`maku db bootstrap` or the database operator creates them first, or the migration fails and the init
container is retried.
