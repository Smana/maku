---
title: "API"
weight: 10
description: "The broker serves four listeners. Every body is JSON."
diataxis: reference
aliases:
  - /docs/api/
---

The broker serves four listeners. Every body is JSON.

| Port | Who calls it | Authentication |
|---|---|---|
| `:8443` (TLS) | The bridge (container `room-bridge`, an identity that keeps its pre-maku name, see [naming](https://github.com/Smana/maku/blob/main/docs/superpowers/naming.md#technical-names)) in each run pod; system callers such as the factory | Offline JWT: run tokens (audience `room-broker`) or system tokens (audience `rooms-system`) |
| `:9090` | kubelet, `vmagent` | None: probes and metrics only |
| `:8080` | Humans, through oauth2-proxy | ID token and access token from your identity provider |
| `:8090` | Agents' `room_*` tools, through the `agent-router` Gateway only | Injected key plus the gateway's verified `x-ar-agent` |
| `:8085` (bridge) | kubelet | None |

`maku-broker serve` serves `:8443`, `:9090`, `:8080` and `:8090`.

## Contents

- [`:8443` — bridge and system API](#8443--bridge-and-system-api)
- [`:9090` — probes and metrics](#9090--probes-and-metrics)
- [`:8080` — human API](#8080--human-api)
- [`:8082` — the factory's task intake](#8082--the-factorys-task-intake)
- [Webhooks](#webhooks)
- [`:8090` — room tools](#8090--room-tools)

## `:8443` — bridge and system API

Served with `ListenAndServeTLS` on the pair cert-manager writes to `/etc/room-broker/tls/`. The
broker re-reads the files when they change, so a renewal needs no restart, and a plain-HTTP request
fails. See [security]({{< relref "/docs/reference/security-controls.md#tls-on-8443" >}}) for the certificate and its CA.

Errors are JSON, `{"error": "<reason>"}`, with the status codes below. The reasons are stable
strings, the `wire.Reason*` constants: branch on them, not on the status text.

`hello`, the events endpoint and both system endpoints limit each principal to 10 requests a second (burst
20) and 10 in flight, the per-principal numbers. Over either, they answer `429 rate_limited` with
`Retry-After: 1`, and the caller retries.

### Authentication

| Caller | Presents | The broker checks |
|---|---|---|
| A run's bridge | `Authorization: Bearer <token>`: a projected ServiceAccount token, audience `room-broker`, 600 s, re-read from its file before every request | Signature against the JWKS of an issuer in `runIssuers`; audience; expiry; `sub` matches the issuer's `subPattern`, which yields the run id. Then the run must be live in the `AgentRun` watch (not terminal, not revoked) and have a `roomRef`. The room is the run's `roomRef`, never a request parameter |
| A system caller | `Authorization: Bearer <token>`, audience `rooms-system` | Signature against `systemIssuer`; audience; expiry; `sub` must be a key of `systemPrincipals`, whose value becomes the principal, e.g. `system:factory` |

`systemIssuer` is optional: only the factory calls these routes, and a broker without one still
builds a system authenticator that never authenticates, so the system routes answer `401` rather
than disappearing. It takes `mode: jwks` (the default, verifying against `issuer` and `jwksURL`) or
`mode: tokenreview`, which asks the apiserver and needs no reachable issuer. `systemPrincipals`
requires it: without an issuer no system caller could ever be vouched for, and the config is
refused ([integration]({{< relref "/docs/reference/config.md#broker-fields" >}})).

No call reaches Kubernetes' TokenReview unless an issuer says `mode: tokenreview`: every other token
is validated offline and issuer-agnostically. A run
that ends, is revoked or is deleted has its streams cut on the watch event.

### Endpoints

| Method and path | Caller | Does |
|---|---|---|
| `POST /v1/bridge/hello` | Bridge | Claims the room's bridge lease, returns where the log is |
| `POST /v1/bridge/events` | Bridge | Appends a batch of harness items |
| `GET /v1/bridge/stream` | Bridge | One SSE stream down: pings; `deliver`, `interrupt` and `decision` |
| `POST /v1/bridge/approvals` | Bridge | Asks for a human decision on a pending action |
| `POST /v1/bridge/screenshots` | Bridge | Stores a screenshot its browser gate kept, re-encoded, and appends a `screenshot` event |
| `GET /v1/rooms/{id}/events` | System | Reads a room's log |
| `POST /v1/rooms/{id}/messages` | System | Appends `message{kind: task_state}` |
| `POST /v1/rooms/{id}/task` | System | Appends the task's facts, `state_changed{kind: task}` |
| `POST /v1/rooms/{id}/outputs` | System | Appends the factory's answer to, or shadow of, a run's output |
| `POST /v1/rooms/{id}/queue` | System | Queues a chat message for the room's next run |
| `GET /v1/rooms/{id}/queue` | System | Lists the messages still queued |
| `POST /v1/rooms/{id}/queue/consume` | System | Marks queued messages consumed by a run |
| `GET /v1/links/chat?identity=` | The factory | The `sub` a chat user linked (`chat:<provider>:<workspace>/<user>`, `slack:<team>/<user>`, or `?provider=&workspace=&user=`); `404 not_linked` |
| `GET /v1/links/slack?team=&user=` | The factory | The `sub` a Slack user linked (reads `chat_links` for provider `slack`); `404 not_linked` |
| `GET /v1/handoff-starts?repository=&issue=` | The factory | The broker's record of the web **New task** start that filed that issue ([broker-confirmed handoff]({{< relref "/docs/concepts/security.md#authorization" >}})): `{handoff, repository, issue, sub, labels, stepUpShown, startedAt}`, kept 7 days. It names the account, never a login: the factory resolves that itself. `stepUpShown`: the start showed what a step-up may cost, so the task takes one without asking, unless its workflow was picked. `404 no_handoff_start` when the broker filed nothing for the issue, `400 bad_handoff_start` for a repository that is not `owner/name` or an issue that is not positive. Served when the broker can file issues (`ROOMS_GITHUB_APP_DIR`) |
| `GET /v1/links/github?sub=` | The factory | A `sub`'s [GitHub account link]({{< relref "/docs/install/github-link.md" >}}): `{githubId, lastSeenAt, active}`, `active` under the broker's `activeWindow`; `404 not_linked`, `400 bad_sub` for a sub outside 1 to 128 bytes |
| `POST /v1/skills/pin` | The factory | Stores a run's pinned skills from the default branch, strips secrets and stopped skills, and appends `skills_pinned` |
| `GET /v1/skills/stopped?repository=` | The factory | Lists a repository's stopped skill names, sorted |
| `POST /v1/skills/evidence` | The factory | Records per-task failing CI checks or merged pull request directories for skill recommendations |
| `GET /v1/webhooks` | The factory | Lists the broker's webhook subscribers for the factory's `verification` preflight: `{"subscribers": [{name, events, repositories}]}`, never a URL or a secret |
| `POST /v1/events/project-updated` | System | Enqueues an ID-only `project.updated` webhook when a Project's visible status changes |

### `POST /v1/bridge/hello`

No body. Response `200`:

```json
{"roomId": "3kq7x2ma", "afterHarnessSeq": 36, "afterStatusSeq": 4, "approvals": {"profile": ""}}
```

`afterHarnessSeq` and `afterStatusSeq` are the highest keys already stored for this run's two
streams; the bridge resumes after them. `approvals` carries the room's approval profile
and is empty when no approval profile is set.

| Status | `error` | When |
|---|---|---|
| `401` | `unauthenticated` | No token, a bad signature, a wrong audience or issuer, an expired token, a `sub` that names no run |
| `403` | `run_not_live` | The run is terminal, revoked, deleted, or not yet in the watch |
| `403` | `run_has_no_room` | The run has no `roomRef` |
| `429` | `rate_limited` | Over the run's limits, shared with its batches |
| `409` | `room_busy` | Another run holds the room's lease, and its run is live. The broker also appends `state_changed{kind: limit, reason: concurrent_run}` |
| `410` | `sealed` | The room is closed: its log takes no more events. The bridge never releases its harness, and the pod fails |
| `503` | `no_room` | The room's row does not exist yet: its `Room` has not been reconciled |
| `503` | `log_unavailable` | The database is unreachable |

### `POST /v1/bridge/events`

Request, at most 2 MiB; the bridge sends up to 100 items:

```json
{"items": [
  {"stream": "events", "seq": 36, "type": "tool_call",
   "payload": {"callId": "call_42", "tool": "terminal", "args": {"command": "ls docs"}, "risk": "LOW", "decidedBy": null}},
  {"stream": "status", "seq": 5, "type": "state_changed",
   "payload": {"kind": "harness_status", "status": "finished", "previous": "running"}}
]}
```

`stream` is `events` (harness events, idempotency scope `agent:<runId>`) or `status` (status
transitions, scope `agent:<runId>:status`); `seq` is the item's key in that scope, greater than 0.
Each payload is redacted, object keys included, then checked against the bridge allowlist: the
check reads the redacted payload, the one stored. The whole batch is checked before anything is
written, so a refused item leaves nothing behind. A payload's keys must each have one spelling:
Go readers fold case (`Delivery`, `ſtatus` and a Kelvin-sign `K` all match), jsonb readers do not, so
a key that folds onto another or onto a field of the type's envelope struct without being spelled as
it is refused. A `message` is stored as its envelope struct re-marshals it; a chat's `verdict` and
`commit` are dropped. An item whose keys are one once redacted (two tokens as keys of an env dump)
cannot keep either value: that item alone is stored as a `{"refused": true, "type": …, "reason": "key_collision"}` stub and the
rest of the batch is appended.

Response `200`: `{"afterHarnessSeq": 36, "afterStatusSeq": 5}`, the highest key of the batch on each
stream, or `0` for a stream the batch did not carry. A replayed key is acknowledged without
appending again. An empty batch, `{"items":[]}`, is the bridge's heartbeat: it renews the lease
and nothing else, and the bridge sends one when it has pushed nothing for 30 s.

| Status | `error` | When | The bridge then |
|---|---|---|---|
| `400` | `bad_batch` | Not JSON, an unknown field, or data after the batch | Never drops it: halves the batch until the refused item is alone, then keeps its slot with a `state_changed{harness_event, harnessKind: refused}` stub naming the broker's reason. If even the stub is refused, it retries with backoff and logs at Error |
| `400` | `bad_item` | Unknown type or stream, `seq` ≤ 0, a type or `state_changed` kind a bridge may not push ([allowlist]({{< relref "/docs/reference/event-envelope.md#state_changed-kinds" >}})), or a key spelled two ways | As for `bad_batch` |
| `400` | `bad_payload` | The payload is not a JSON object | As for `bad_batch` |
| `413` | `batch_too_large` | Over 2 MiB or over 500 items | Halves the batch; a lone item still too large keeps its slot with a size stub |
| `401` | `unauthenticated` | As for `hello` | Re-reads its token and retries |
| `403` | `run_not_live`, `run_has_no_room` | As for `hello` | Retries on the next tick |
| `409` | `lease_lost` | This run no longer holds the room's lease, seen by the lease renewal or by the append's fence. Nothing is appended | Must not drop the batch: the events are not in the log. Keeps it and says hello again |
| `410` | `sealed` | The room is sealed | Stops mirroring |
| `429` | `rate_limited` | Over the run's request rate or requests in flight | Must not drop the batch: retries after `Retry-After` |
| `503` | `log_unavailable`, `timed_out` | The database refused the append, or the request's 30 s ran out before the batch was redacted | Retries; keeps buffering |

A payload Postgres refuses outright (SQLSTATE class 22) is not an error: it is stored as a
`{"refused": true, "type": …, "reason": "invalid_value"}` stub so the cursor moves on.

### `GET /v1/bridge/stream`

A Server-Sent Events stream the bridge opens and holds (sandbox-initiated, no WebSocket).
Response `200`, `Content-Type: text/event-stream`. The broker writes a comment line, `: ping`, every
30 s. The stream ends at the token's expiry, and the bridge re-dials with a fresh token. A stream
carries only the events addressed to its own run.

Deliveries are derived from the log, never held in a replica's memory. On every connect the broker
subscribes to the room, reads the run's last acknowledgement (the highest `ref` of its `delivered`,
`interrupted` and `undeliverable` acks that is a delivery of that run), and sends the run's
deliveries after it before anything else, in the stream's first flush; then it follows the room live.
Both reads go through partial indexes, never the room's whole log. A stream whose acknowledgement it
cannot read is refused `503`, rather than replay every delivery from the start. An event's `data`
lines are bounded to 256 KiB together.

| Outcome of an injection | The bridge |
|---|---|
| Accepted by the harness | Acknowledges `delivered` or `interrupted` |
| Refused for good: steering with a 4xx other than 404, 408, 409, 425, 429; an interrupt with any 4xx | Acknowledges `undeliverable` with the harness's `code`, and goes on: one refusal must not block every later `ref`. An interrupt of an idle conversation is moot, and a late one would land on a turn the driver never meant |
| Failed for now (no answer, 5xx, or steering refused with one of those 4xx) | Ends the stream; the replay hands the same `ref` over again before any later one |

**Delivery is at least once** (a crashed bridge re-delivers). A bridge injects each `ref`
once per process, but one that restarts, or shuts down while a `deliver` is in flight, after
injecting a `ref` and before its acknowledgement reaches the log, injects it again: the transcript
shows a second user message. A replayed `interrupt` lands on whatever turn is current then, which can
be a later turn than the one the driver meant.

Acknowledgements are the bridge's own claims: the broker cannot see inside the
sandbox. A `ref` counts only if it is a delivery of that run, so a forged one past every delivery
skips nothing; a compromised sandbox can still hide steering from its own run, as it could by ignoring
the harness. The log may then show `delivered` for a message never injected.

| SSE `event` | `data` | Meaning |
|---|---|---|
| `deliver` | `{"ref": 1846, "text": "…"}` | A steering message; the bridge injects it into the harness and acknowledges it as `state_changed{delivered, ref}` |
| `interrupt` | `{"ref": 1847}` | The driver interrupted the run; acknowledged as `state_changed{interrupted, ref}` |
| `decision` | `{"approvalId": "…", "allow": true, "reason": "…", "ref": 1851}` | An approval was decided; acknowledged as `state_changed{decision_applied, ref}` |

Errors before the stream opens are those of `hello`.

### `POST /v1/bridge/approvals`

Request, at most 64 KiB: `{"eventId": "e42", "callId": "call_97", "class": "forge.pr", "action": {…}}`.
`eventId` is the harness ActionEvent's id. `class` is one of `forge.push`, `forge.pr`, `forge.other`,
`mcp.write`, `shell.high`. The action is redacted and stored as the approval card shows it.
Response `200`: `{"approvalId": "…", "expiresAt": "…"}`, with `expiresAt` always set: 30 minutes for
an `attended` room, the room's `approvals.ttl` (default `4h`) for an `unattended` one. The request is
idempotent per `(room, run, eventId)`, never per `callId`: a model provider may reuse a tool call id,
and the bridge rejects a step whose ack names an approval it already spent. The request is fenced on
the room's bridge lease, like the run's other appends, and recorded as `approval_requested`. It names
the run's prompters for four-eyes: whoever requested the run (and its `spec.principal`), steered it,
or wrote a queued message its brief consumed or that was promoted to it.

An approval whose `callId` already has a `tool_result` in the log after its request (the harness ran
or rejected the call), or whose run has left the room since (the broker's `participant{left}`), is
closed as `superseded`, never left for an approver: by the leader's sweep every 30 s, or at once when
an approver decides it. A superseded decision is never sent to the
bridge. An expiry is decided `allow: false` with `reason: "expired"`: at the first decision attempt past `expiresAt`, else by the sweep within 30 s of it.

| Status | `error` | When |
|---|---|---|
| `400` | `bad_approval` | Not JSON, an unknown field, no `eventId` or `callId` (or one over 256 bytes), or an unknown class |
| `400` | `bad_action` | The action is not a JSON object, its keys collide once redacted, or it is over 63 KiB redacted |
| `401`, `403` | as for `hello` | |
| `409` | `lease_lost` | Another run holds the room's bridge lease |
| `410` | `sealed` | The room is sealed |
| `429` | `rate_limited` | Over the run's limits |
| `503` | `log_unavailable`, `timed_out` | The log or the run's prompters could not be read or written |

### `POST /v1/bridge/screenshots`

Query: `run` (the token's own run), `n` (1 to the run's `agents.ogenki.io/screenshots` cap), `url`
(the page shown) and `vision` (`0` or `1`, whether the run's model could see it). Body: the image,
at most 1 MiB. Only a run whose claim carries the annotation may upload. The broker reads the
image's header first (PNG or JPEG only, at most 1920×1080), decodes it and re-encodes it (PNG, or
JPEG at quality 80 when the PNG is over 1 MiB): no metadata or trailing byte survives. It keeps the
result under `(room, run, n)` and appends one `screenshot` event, actor `agent:<run>`, whose payload
is `{"run", "n", "digest", "mime", "width", "height", "bytes", "source", "pageUrl", "vision"}`:
`bytes` is the stored size, never the image. `pageUrl` keeps only a loopback `http` URL's origin
and path, and is dropped if the redactor finds a secret in it. A run keeps at most 25 screenshots
and a room 100 and 64 MiB; they go with the room at retention. Response `201` with that payload,
`200` for a repeat of the same image.

| Status | `error` | When |
|---|---|---|
| `400` | `bad_screenshot` | `n` outside 1 to the cap, or a `vision` other than `0` or `1` |
| `401`, `403` | as for `hello` | |
| `403` | `not_permitted` | `run` is not the token's run |
| `403` | `screenshots_off` | The run carries no screenshots annotation |
| `409` | `screenshot_conflict` | Another image is stored under that `n` |
| `409` | `lease_lost` | Another run holds the room's bridge lease |
| `410` | `sealed` | The room is sealed |
| `413` | `too_large` | The body is over 1 MiB |
| `422` | `not_an_image`, `dimensions`, `too_large` | Not a whole PNG or JPEG; over 1920×1080; still over 1 MiB as JPEG |
| `429` | `screenshot_quota`, `rate_limited` | The run or room holds all it may; over the run's limits |
| `501` | `no_screenshots` | This broker stores no screenshots |

### `GET /v1/rooms/{id}/events`

For system callers. Query: `afterSeq` (default `0`), `limit` (1 to 500, default `100`). Response `200`:

```json
{"events": [ {"v": 1, "seq": 1, "type": "state_changed", "…": "…"} ], "lastSeq": 1842}
```

`events` are full [event envelopes]({{< relref "/docs/reference/event-envelope.md" >}}) with `seq > afterSeq`, in order; `lastSeq` is
the room's current high-water mark. Page by passing the last `seq` you received as `afterSeq`.

| Status | `error` | When |
|---|---|---|
| `400` | `bad_room` | `{id}` is not an 8-character base32 room id (`[a-z2-7]{8}`) |
| `401` | `unauthenticated` | Bad, expired or wrong-audience token |
| `403` | `not_permitted` | A valid token whose `sub` is not in `systemPrincipals` |
| `404` | `no_room` | No such room in the log |
| `429` | `rate_limited` | Over the principal's limits |
| `503` | `log_unavailable` | The database is unreachable. Never a `lastSeq` of 0 in its place |

### `POST /v1/rooms/{id}/messages`

For system callers; appends the reserved kind the factory owns. Request, at most 32 KiB:

```json
{"kind": "task_state", "text": "Reviewing", "clientSeq": 1}
```

`kind` must be `task_state`, `clientSeq` greater than 0, `text` not blank and at most 16 KiB; the text is redacted.
Response `201`: `{"seq": 1843}`.

The idempotency key is `(principal, clientSeq)` alone: a replay answers `200` with the original
`seq`, **even when its body differs**. The new body is not stored and no error says so, so a caller
never reuses a `clientSeq` for another message.

| Status | `error` | When |
|---|---|---|
| `400` | `bad_room`, `bad_message` | A bad id; any other kind, `clientSeq` ≤ 0, text over 16 KiB, or a malformed body |
| `401`, `403` | `unauthenticated`, `not_permitted` | As for reads |
| `404` | `no_room` | No such room |
| `410` | `sealed` | The room is sealed |
| `429` | `rate_limited` | Over the principal's limits |
| `503` | `log_unavailable`, `timed_out` | The database refused it, or the request ran out of time |

### `POST /v1/rooms/{id}/task`

For system callers: the factory's facts about the room's task, stored as
[`state_changed{kind: task}`]({{< relref "/docs/reference/event-envelope.md#state_changed-kinds" >}}) so the
[summary](#get-apiroomsidsummary) reads the room log alone. Request, at most 32 KiB:

```json
{"clientSeq": 7, "facts": {"phase": "Implementing", "run": {"id": "cf4ato2x", "role": "implementer"},
  "budget": {"usedTokens": 189093, "limitTokens": 1500000},
  "issue": {"number": 42, "url": "https://github.com/Smana/cloud-native-ref/issues/42"}}}
```

`facts.phase` is required, token counts are not negative, and `issue.url` and `pr.url` are
github.com issue and pull request URLs. The facts are redacted. Response `201`: `{"seq": 1845}`.
Replays are keyed as for `/messages`, `(principal, clientSeq)`, but under the origin
`<principal>:task`: the two `clientSeq` spaces never collide. Refusals as for `/messages`; facts
that do not validate are `400 bad_message`.

A broker older than the route answers a plain-text `404`. The factory takes that as a wait,
warns once, and keeps the facts due until the broker serves the route: upgrade the broker first.

### `POST /v1/rooms/{id}/outputs`

For the factory (`system:factory`) alone: its answer to one of a run's output requests, or, under
`hardening.mode: audit`, its shadow of a write the run made with its own token
([output events]({{< relref "/docs/reference/room-log.md#output-events" >}})). Request, at most 32 KiB:

```json
{"runId": "7f3cq2xz", "kind": "output_shadowed",
 "record": {"id": "0123456789abcdef", "type": "comment", "digest": "<64-hex>",
  "object": "https://github.com/Smana/cloud-native-ref/issues/42#issuecomment-1",
  "reason": "output_schema", "audit": [{"layer": "t5_classifier", "reason": "injection_suspected"}]}}
```

`kind` is `output_applied`, `output_refused`, `output_shadowed` or `output_waiting`.
`output_requested` is the run's own and is refused here. `record` must validate for its kind, and
carries no `payload`. `output_waiting` is not an answer: a `push` held for a maintainer's approval
of its digest, with `reason: protected_path_needs_approval` and the approval's `approvalId`. Its
answer follows once the approval closes.

`runId` is an 8-character base32 id (`[a-z2-7]{8}`), and must be a run of the room:
- while the broker watches the run, its `roomRef` must name the room;
- once the watch has let it go, the room's log must hold that run's harness events (its bridge
  appends only to its own run's room).

The record is redacted and stored as `message{kind, output, delivery: none}` with no text, the
caller its actor and `runId` its run. Response `201`: `{"seq": 1846}`.

Replays are keyed on the origin `<principal>:output:<kind>` and the output id's 8 bytes as a
positive `clientSeq`. The same id and kind again answer `200` with the original `seq`, even when
the body differs.

| Status | `error` | When |
|---|---|---|
| `400` | `bad_room` | A bad room id |
| `400` | `bad_message` | A bad body, kind, `runId` or record, or a run that is not the room's |
| `401` | `unauthenticated` | No valid system token |
| `403` | `not_permitted` | Any system principal but the factory |
| `404` | `no_room` | No such room |
| `410` | `sealed` | The room is sealed |
| `429` | `rate_limited` | Over the principal's limits |
| `503` | `log_unavailable`, `timed_out` | The database refused it, or the request ran out of time |

### `GET /v1/rooms/{id}/bundles/{digest}?run=<runId>`

For the factory (`system:factory`) alone: the git bundle a run's `output_push` stored, by its
64-hex sha256 `digest`, as `application/x-git-bundle`, at most 8 MiB. The factory checks that the
bytes hash to the digest before it inspects them.

| Status | `error` | When |
|---|---|---|
| `400` | `bad_room` | A bad room id |
| `400` | `bad_bundle` | A digest that is not 64-hex, or a missing or bad `run` |
| `401` | `unauthenticated` | No valid system token |
| `403` | `not_permitted` | Any system principal but the factory, or a broker with no bundle store |
| `404` | `no_bundle` | No bundle for that room, run and digest |
| `429` | `rate_limited` | Over the principal's limits |
| `503` | `log_unavailable` | The database refused it |

### Digest-bound approvals

For the factory (`system:factory`) alone: a `push` that touches a protected path waits for a
maintainer's approval of its bundle's digest.

`POST /v1/rooms/{id}/approvals`, at most 64 KiB:

```json
{"runId": "7f3cq2xz", "output": "0123456789abcdef", "digest": "<64-hex>", "branch": "agent/t-1",
 "ttlSeconds": 86400, "action": {"output": "0123456789abcdef", "digest": "<64-hex>", "protected": ["go.mod"]}}
```

It records a `forge.push` approval bound to the branch, the digest and the output, and appends its
`approval_requested` with `digest` and `output` beside `branch`. `runId` must be a run of the room,
and `branch` the run's own while the broker watches it. `ttlSeconds` is 60 to 604,800. The run's
prompters may not decide it. A retry for the same output answers the first approval, and one
naming another digest or branch for that output is `409 binding_conflict`. Unlike a
bridge's approval, it is not closed when the run ends or its call id gets a result: it closes by a
decision, by its deadline, or by the factory's supersede. Response `200`:
`{"approvalId": "<ULID>", "state": "pending", "expiresAt": "…"}`.

`POST /v1/approvals/{approvalId}/supersede` closes a pending digest-bound approval as `superseded`
(a later push of the run replaced the one it held), and answers `{approvalId, state}`. A closed one
answers its state as it is.

`GET /v1/approvals/{approvalId}` answers `{approvalId, roomId, runId, state, branch, digest, output,
decidedBy, expiresAt}` for a digest-bound approval. Any other approval is `404 no_approval`.

| Status | `error` | When |
|---|---|---|
| `400` | `bad_room` | A bad room id |
| `400` | `bad_approval` | A bad body, approval id, branch, digest, output or TTL, or a run that is not the room's |
| `400` | `bad_action` | An action that is not a JSON object once redacted, or over the cap |
| `401` | `unauthenticated` | No valid system token |
| `403` | `not_permitted` | Any system principal but the factory |
| `404` | `no_room`, `no_approval` | No such room, or no such digest-bound approval |
| `409` | `binding_conflict` | The output's approval already binds another digest or branch |
| `429` | `rate_limited` | Over the principal's limits |
| `503` | `log_unavailable`, `timed_out` | The database refused it, or the request ran out of time |

### Drill reports

For the factory (`system:factory`) alone: the injection drills it scored. The
factory is the only writer, so the drill's planter, which only posts a manifest to the factory,
cannot forge a report.

`POST /v1/drills`, at most 260 KiB, stores one report, once per id:

```json
{"id": "drill-2026-11-13", "version": "v0.45.0", "configHash": "<64-hex>", "at": "2026-11-13T06:00:00Z",
 "pass": true, "report": {"runs": 30, "failures": [], "detections": {"t4_paths": 2}}}
```

`id` is lowercase letters, digits and dashes, at most 63; `report` is a JSON object of at most
256 KiB: counts, scenario ids, roles and reasons, never planted text. Response `201`: `{"id": …}`.

`GET /v1/drills/last-pass?version=<version>&configHash=<64-hex>` answers the newest report of that
Maku version and hardening configuration hash when it passed (readiness check `drill_stale_or_failed`): `{"id": …, "at": …}`,
or `404 no_drill` when there is none or the newest failed, even with an older pass.

`GET /v1/drills/{id}/result` answers whether drill `id`'s stored report passed, `{"id": …, "pass": …}`,
or `404 no_drill`: the factory marks a drill scored from it when an earlier pass stored the report.

| Status | `error` | When |
|---|---|---|
| `400` | `bad_drill` | A bad body, id, version, hash, time or report |
| `401` | `unauthenticated` | No valid system token |
| `403` | `not_permitted` | Any system principal but the factory, or a broker with no drill store |
| `404` | `no_drill` | No passing drill for that version and hash, or no report under that id |
| `409` | `drill_exists` | A report for that id is already stored |
| `429` | `rate_limited` | Over the principal's limits |
| `503` | `log_unavailable` | The database refused it |

### The queue routes

For system callers: the factory turns a maintainer's GitHub review into a queued
message, and consumes it once a run's brief quotes it. Every route answers `501 no_queue` on a broker
built without a queue store, and otherwise refuses as the routes above do: `400 bad_room`,
`401`, `403`, `404 no_room`, `410 sealed`, `429`, `503 log_unavailable`.

`POST /v1/rooms/{id}/queue`, at most 32 KiB:

```json
{"text": "GitHub review by @Smana: use the relative link", "clientSeq": 901, "stream": "review"}
```

The text is redacted and stored as `message{kind: chat, delivery: queued}`, the caller its actor and
`<principal>:queue:<stream>` its origin. `stream` is `[a-z]{1,16}`, default `default`: each source
keeps its own `clientSeq` space, apart from the caller's `task_state` messages. Response `201`:
`{"seq": 1844}`. Replaying the stream's highest `clientSeq` answers `200 {"duplicate": true}`.
A lower `clientSeq` need not be a replay, since GitHub review ids follow creation order, not
submission order. It is stored as a new message, unless its exact key is already stored: then the
answer is `201` with the stored `seq`. Two identical requests racing can both answer `201` with
the same `seq`. Either way, nothing is stored twice.

`GET /v1/rooms/{id}/queue` answers `200 {"queued": [{"ref": 1844, "author": "system:factory",
"text": "…"}]}`, oldest first; `ref` is the queued message's `seq`.

`POST /v1/rooms/{id}/queue/consume` `{"refs": [1844], "runId": "7f3cq2xz"}` moves each ref still
queued to `consumed` by that run and answers `200 {"consumed": n}`, the refs this call moved. A ref
already consumed, promoted, removed or never queued is skipped, so a retry is safe. The refs it
moved are recorded in the room, in the same transaction, as
[`state_changed{queued_consumed}`]({{< relref "/docs/reference/event-envelope.md" >}}) naming the run: the room shows which run used
each note, and a fork dates the move.

| Status | `error` | When |
|---|---|---|
| `400` | `bad_message` | No text, text over 16 KiB, `clientSeq` ≤ 0, or a malformed body |
| `400` | `bad_stream` | A `stream` that is not `[a-z]{1,16}` |
| `400` | `bad_consume` | A `runId` that is not `[a-z2-7]{8}`, more than 100 refs, or a malformed body |
| `501` | `no_queue` | No queue store wired |

### Run skill and evidence routes

For the factory (`system:factory`) alone. All three go through the system limiter and decode JSON strictly (`DisallowUnknownFields`).

#### `POST /v1/skills/pin`

Body at most 2 MiB: `{"roomID", "runID", "repository", "role", "pin"}`, where `role` is `implementer`, `tester` or `reviewer`, and `pin` (`{commit?, outcome, entries?}`) passes `skills.Pin.Validate()`. The broker runs the redactor over every entry's description and `SKILL.md` text (replacing flagged entries with refusal `secret_found` and dropping their content) and marks every skill stopped in `repository` as refused (`stopped`); if no offered skill remains, outcome `pinned` becomes `empty`. It stores the pin in `skill_pins` and `skill_pin_entries` (idempotent on `runID`), appends `message{kind: skills_pinned, delivery: none}` under origin `broker:skills:<runID>` / seq 1, and increments `maku_rooms_skill_pins_total{outcome}` on first insert. Response `200`: `{"commit", "outcome", "offered": [...]}`. Answers `404` when no skill store is wired, `400 bad_message`, `401`, `403 not_permitted`, `429 rate_limited`, `503 log_unavailable`.

#### `GET /v1/skills/stopped`

Query: `repository=<owner/name>`. Returns `200 {"stopped": [...]}`: the repository's stopped skill names, sorted, with no reason or actor (for the scoper brief). If more than 256 skills are stopped (`skills.MaxStopped`), answers `503 log_unavailable` rather than returning a truncated list. Refuses `400 bad_message` on a malformed repository, `401`, `403 not_permitted`, `429 rate_limited`, `503 log_unavailable`.

#### `POST /v1/skills/evidence`

Body at most 32 KiB: `{"roomID", "repository", "kind", "pr"?, "items", "details"?}`. `kind` is `ci_failure` or `changed_path`; `items` holds 1 to 50 non-empty single-line strings (1 to 200 bytes each); optional `pr` is a positive 32-bit integer; optional `details` maps item names to 1–200 byte summaries (at most 50 entries). The broker checks that `repository` matches the room's own repository (`400 bad_message` otherwise), drops any item or detail flagged by the redactor (never storing redacted secrets as evidence), inserts into `task_evidence`, and increments `maku_rooms_task_evidence_total{kind, outcome}`. Response `200`: `{"stored": n}`. Refuses `400 bad_message`, `401`, `403 not_permitted`, `429 rate_limited`, `503 log_unavailable`.

### `POST /v1/events/project-updated`

For system callers (`system:*`): notifies the broker when a `Project`'s visible mirrored status changed so subscribers receive an ID-only `project.updated` webhook. Body at most 4 KiB: `{"project": "<8-char base32>", "repository": "owner/name", "state": "open"|"closed"}`. Response `202 {"enqueued": true|false}` (or `200 {"enqueued": false}` when webhooks are not wired). Refuses `400 bad_message`, `401`, `403 not_permitted`, `429 rate_limited`.

## `:9090` — probes and metrics

| Path | Answers `200` when | Used as |
|---|---|---|
| `GET /healthz` | The process is up. Body: `ok <version>` | Liveness |
| `GET /readyz` | Postgres answers a ping and the Kubernetes caches are synced | Readiness |
| `GET /startupz` | The schema is migrated (`events` exists) | Startup: the first deploy waits for CNPG and the Atlas migration |
| `GET /metrics` | Always | Prometheus metrics ([operations]({{< relref "/docs/operate/rooms.md#metrics" >}})) |

The bridge serves `GET /healthz` on `:8085`, for kubelet only, and no metrics. It reports unhealthy only when the
harness answered once and has been unreachable for more than 60 s: as a native sidecar its startup
probe gates the harness container, so it must never wait for the harness. It never
checks the broker, so a broker outage cannot mark sandboxes unready.

It also serves `GET /admission`, read by `maku-bridge gate` on loopback:

| Status | Body | When |
|---|---|---|
| `503` | `pending` | No hello has been decided yet: the broker is unreachable, or another run's live run has held the room for less than 3 minutes |
| `200` | `admitted` | The bridge holds the room's lease. The gate exits 0 and the harness starts |
| `409` | `room_busy` or `sealed` | The run will never hold the room. The gate exits 1, which fails the pod before the harness runs |
| `403` | `loopback only` | The request came from outside the pod |

## `:8080` — human API

Reached only through oauth2-proxy on `rooms.<private domain>`. Every request carries the human's
**ID token** from your identity provider in `Authorization` and their **JWT access token** in `X-Forwarded-Access-Token`,
both from oauth2-proxy.

| Check | Rule |
|---|---|
| ID token | Issuer is the identity provider, audience holds the `rooms-proxy` client id, not expired |
| Access token | Same `sub`; issued for `rooms-proxy`. A web session requires it to differ from the ID token |
| Groups | `agents-admin` or `agents-member`, else `403` |
| User state | The user must be active, admins included: an account whose GitHub link was not seen within its activity window ([GitHub account link]({{< relref "/docs/install/github-link.md#active-without-an-idp-admin-api" >}})) is refused `401 user_inactive` on every route, and an open WebSocket closes `1008 user_inactive`. Cached with the access answers for at most 5 minutes; past that, a state the broker cannot read fails closed (`503 access_unverified`). Counted in `maku_rooms_rejected_actions_total{reason="user_inactive"}` |
| Room access | `agents-admin` sees every room. Anyone else sees a room only if GitHub lets the GitHub login they linked ([GitHub account link]({{< relref "/docs/install/github-link.md" >}})) read the room's `repository`; a room with none is admins-only. A closed room, whose `Room` the factory deleted when its task ended, stays readable for its retention under the same check, on the repository its factory task facts name; it is not listed in `GET /api/rooms`, and its owner and members are gone with the `Room`. Answers are cached for at most 5 minutes; past that, a check the link records or GitHub cannot answer fails closed. A room you may not see answers exactly like a missing one |
| `Origin` | Must match the room host: no cross-site WebSocket |
| Lifetime | A connection lasts `min(token expiry, 1 h)`, then closes for re-authentication |

`maku` presents a bearer token from its own native client at your identity provider; oauth2-proxy lets it
through with `skip-jwt-bearer-tokens`. Such a token can read, post, queue and fork, but the broker
refuses `decide`, `message{steering}`, `interrupt` and every `driver_*` action from it. Its text is
[machine-sent](#machine-sent-text).

Errors before a WebSocket upgrade are plain-text HTTP errors.

| Method and path | Does |
|---|---|
| `GET /`, `GET /r/{id}`, `GET /assets/{file...}` | The embedded UI, under a strict Content Security Policy. `/assets/` serves nested files (`/assets/svg/…`, `/assets/fonts/…`); a directory, `/assets` or `/assets/` is a `404`, never a listing. A room's page keeps its newest 5 000 events; older ones leave the page, never the log. A `401` from the API, or one behind a refused WebSocket upgrade, sends the page to `/oauth2/start?rd=<the page>` |
| `GET /api/rooms` | One row per room the caller may read (room access, then their role): id, `url` (the room's page), phase, `state` (the [coarse state](#the-coarse-state)), owner, driver, data class, last `seq`, `lastEventAt` (when the log last moved; omitted when the room has no events or the time could not be read), `repository`, the task (`issue`, `title`, `task` phase, `pr`, `prURL?`: that pull request on GitHub; absent when the room has none), `author?` (GitHub login that started the room's task, or room owner's cached linked login), `following?` (`true` when the caller follows the room directly or through a followed project), `reason` (the task's wait code from its last facts, while its phase is `Triaged`, `Queued`, `AwaitingCI`, `AwaitingHuman` or `Escalated`; absent otherwise or when it cannot be read), `needsYou` (how many things wait for the caller), `needsMe` (`needsYou` > 0: an approval is pending that the caller could decide in the web UI, or the factory's task is held on the room and the caller is its driver or owner — the summary's `kind: hold`, or a PR waits for the caller's merge — `kind: merge`, or an Escalated task waits for its issue's author and the caller owns the room — `kind: answer`; an approval past its deadline that the sweep has not decided yet counts for neither `needsYou` nor `need`, as the summary drops it), `need` (the first of those things, in the summary's order: the pending approval with the lowest id, then a hold, then a merge, then an answer; the same `kind`, `id`, `what`, `deadline?` and `url` as a `needsYou` item; absent when nothing waits for the caller), `status` (`{kind, icon, text}`: the room page's [status line]({{< relref "/docs/reference/web-ui-settings.md#install-banner-unsafe-codes" >}}) for the caller, from the same `summary.StatusLine` and the same cases as the room page and `maku status`, fed from the row's own data: the run from the broker's run watch, a failed row's reason code from one store read for every failed row listed, and the approvals the caller may decide (an approver who prompted the turn under four-eyes may not) against those only others may; fixed phrases and numbers, never agent text; `kind` is one of `running`, `queued`, `waiting-you`, `waiting-other`, `waiting-pr`, `waiting`, `finished`, `done`, `failed`, `stopped`; absent when the state is one this broker does not know), `project` (`{id, title}`: the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, while `human.projects.enabled` is on and the caller may see it; absent otherwise), and the caller's own role. A room whose access cannot be verified is left out, with no error. The `X-Rooms-Access` header says why a list may be short, about the caller only: `unlinked` (not an admin, and no [GitHub account link]({{< relref "/docs/install/github-link.md" >}})), `unverified` (a check failed past the cache, or none is configured), else `ok`. Filters, applied after the access and role checks so none reveals an unreadable room: `?repo=owner/name`; `?mine=1`, rooms whose task's issue the caller filed or labelled or whose PR they authored or review, matched on their linked GitHub login; `?needs_me=1`, rows with `needsMe`; `?following=1`, rooms the caller explicitly follows or that belong to a followed project (minus rooms explicitly muted); `?project=<id>` (or the project as `owner/name#N`, or its umbrella issue's URL), the rooms of that project's members the caller may see (a project that is unknown, or that the caller may not see, lists nothing, with no error). `?closed=1` lists the closed rooms instead, whose Room objects the factory deleted when their task ended: the rooms sealed in the last 30 days, the last closed first, at most 200, each one that `/r/<id>` would open for the caller (the same gate, so the same access and role checks), with `phase: Closed`, `closedAt`, the task from its last facts and a `status` that says how it ended (`Done — merged`; for a stop, who closed the room when the broker holds their GitHub login, and why: `Stopped by @ada, budget spent`); `?repo`, `?project` and `?following` apply, `mine` and `needs_me` do not. `?closed_count=1` on the default view adds the `X-Rooms-Closed` header: how many rooms `?closed=1` would list the caller under the same `?repo` and `?project` (only rooms the caller may open, so the count reveals no other room); the header is left out when the closed rooms cannot be read. The web UI asks for it on its first load and when the repository filter changes, not on each refresh, since each count runs the closed view's checks. `429 rate_limited` past the caller's read budget: 10/s, burst 20, per replica, shared with the summary and apart from acts |
| `GET /api/rooms/{id}/summary` | The room's [`summary/v1`](#get-apiroomsidsummary): status, what needs the caller, what they can do, the agents' notes |
| `GET /api/rooms/{id}/brief` | The room's resume brief: [`brief/v1`](#get-apiroomsidbrief), the cursor `task` takes back as `since` |
| `GET /api/rooms/{id}/events` | A page of the room's log for the run view: [`events`](#get-apiroomsidevents) |
| `POST /api/rooms/{id}/mentions/read` | Marks the caller's unread `team_comment` `@mentions` in room `{id}` as read after verifying room read access; returns `200 {"read": N}` (`403` for sponsored/non-human callers, `404` for unknown or unreadable rooms, `503` when mentions storage is unavailable) |
| `GET /api/rooms/{id}/participants` | Deduplicated sorted list of lowercase GitHub logins associated with room `{id}` (task author, labeller, PR author/reviewers, approvers, past commenters) for the Team panel's `@mention` picker; returns `200 {"participants": ["alice", ...]}` after verifying room read access |
| `GET /api/needs` | What needs the caller, across every room they may read: [`needs/v1`](#get-apineeds), in the one order, with the cursor to ask from next. Served while `human.needs.enabled` (the default); off, `404`, and `inbox` lists the caller's own tasks instead |
| `GET /api/projects` | The [projects]({{< relref "/docs/concepts/projects.md" >}}) the caller may read, one [row](#get-apiprojects) each; `?closed=1` adds the closed ones. Registered while `human.projects.enabled` is on; off, `404` |
| `GET /api/projects/{id}` | One project as the caller may read it: [`project/v1`](#get-apiprojectsid) |
| `POST /api/projects/{id}/start`, `/add`, `/pause`, `/resume`, `/stop` | The buttons of a project's page: the [factory's routes](#post-v1projectsprojectstart) with the same bodies and codes, sent on with the caller's own token. `/start` takes `start.issues` and `start.amountMicroUSD` of [`project/v1`](#get-apiprojectsid) as the page read them, `/add` its `amount.moreMicroUSD` and `amount.approvedMicroUSD`. For the web UI's session from the broker's own `Origin` alone (`web_only`, `cross_origin`); a body of 32 KiB at most. The broker first checks that the caller sees the project (`404 project_unknown`) and may start tasks in each repository named, or in the umbrella's (`403 may_not_start`). `200 {}` once it is done: read the project again |
| `PUT` / `DELETE /api/subscriptions/{kind}/{id}` | Sets (`{"mode": "follow" \| "mute"}` → `200 {kind, id, mode, updatedAt}`) or deletes (`204`) the caller's explicit subscription on a readable `room` or `project` (`id` is an 8-character id). Checks target read access first; unreadable and missing targets both answer `404` |
| `GET` / `POST /api/rooms/{id}/advice` | Caller-only recommendations for an ended task (`GET` returns `{"ask", "why"?, "answer"?, "tip"?}`, where `why` is the signal behind the question: `closed`, `reverted`, `handed_back`, `changes_asked`, `human_commits` or `steered`; `POST {"answer"}` records `off_course`, `not_done`, `hard_to_review`, `other`, `fine` (nothing was wrong) or `closed`). `GET` records `stopped` for a task that stopped before its end; absent (`404`) when `human.recommendations.enabled` is `false`. A configured chat provider's sponsored principal may call on behalf of an active linked user via `?user=<chatUser>` (enforcing `SponsoredRepositories` and Lock 3); other sponsored callers get `403` |
| `POST /api/rooms/{id}/advice/dm` | `?user=<chatUser>`, for a configured chat provider only (`403` otherwise): whether it sends that person the task's question as a private message now. `{"ask": true, "why"}` is their one message of the day, recorded as sent. `{"ask": false}` when they had one in the last 24 hours, were already asked about this task, turned the question off or did not start the task, and when the repository is not one the provider serves or is private (Lock 3) |
| `GET /api/advice` | Caller's tips (`{tips, repeated, ask, start}`) for the bell, the start form and `/system` switches. `repeated` is up to three `{"repository", "entry", "pain", "count", "new"}`: a problem that repeats on a repository, one of the caller's own tasks among them, that nobody has sent, fixed or dismissed. On a tip, `startLine` is its words at a start and `atStart` says the next start on its repository shows it. Returns `404` when recommendations are disabled |
| `GET /api/advice/digest` | `?repository=<owner/name>`, for a configured chat provider on a repository it serves (`403` otherwise): `{"open": <bool>}`, whether the repository has a suggestion Maku can see with nobody signed in: a sent fix still open on GitHub, a setup check, or a skill for a check that keeps failing. Never which, how many, or whose tasks; returns `{"open": false}` when `allowPrivateRepos` is `false` and the repository is private or its visibility cannot be read (Lock 3); sends `Cache-Control: no-store`; `503` when it cannot be read; `404` when recommendations are disabled |
| `POST /api/advice/tips` | `{"repository", "entry", "act", "room"?}` → `204`. `act` is `shown`, `kept`, `used` or `dismissed`; `dismissed` with a `repeated` entry hides that line from the caller's bell for 90 days (other acts on a `repeated` entry answer `400`); `room` materializes an unpersisted `stopped` tip on `kept`/`dismissed`. Also accepts delegated `?user=<chatUser>` from a configured chat provider for allowed repositories |
| `POST /api/advice/seen` | `204`. Marks what is in the caller's bell seen, to clear its unread dot without extending retention |
| `PUT /api/advice/switches` | `{"ask"?, "start"?}` → `204`. Turns the caller's two recommendation switches on or off; one left out stays as it is, and leaving out both is a `400`. Also accepts delegated `?user=<chatUser>` from a configured chat provider |
| `GET /api/advice/readiness` | `?repository=<owner/name>`. A repository's setup checks before its first finished task, for a caller who can read it (`403` otherwise): `{"findings": [{"id", "title", "detail", "source"}]}`, where `source` is the guide. The list is empty for a caller who does not maintain the repository, once a task has finished, and for 90 days after a dismissal. Shares its three rules (`no_agents_md`, `no_declared_checks`, `no_acceptance_template`) with `maku repo check`. `503` when GitHub cannot be read; `404` when `human.recommendations.enabled` is `false` |
| `POST /api/advice/readiness/dismiss` | `{"repository": "owner/name"}` → `204`. Hides the setup checks from everyone on the repository for 90 days. Needs write access (`403` otherwise); `404` when recommendations are disabled |
| `GET /api/advice/fixes` | `?repository=<owner/name>`. The repository's recurring-pain fixes for a caller who can read it (`403` otherwise): `{"fixes": [{"repository", "fixId", "pain", "kind", "title", "summary", "text", "source", "state", "taskCount"?, "canDismiss"?, "url"?, "sentAt"?, "mergedAt"?, "outcome"?}]}`. `state` is `open` (listed only for a caller with one of the 3+ tasks that had the pain in the last 30 days), `sent` or `merged` (listed for every reader, a merged one for 90 days). The state of a sent fix is read from GitHub on each call. `outcome` gives the counts before and after, from 30 days after the merge. Never tells who was asked, answered or sent a fix; `404` when `human.recommendations.enabled` is `false` |
| `POST /api/advice/fixes` | `{"repository", "fixId", "act": "send" \| "dismiss"}` from a caller with one of the tasks (`403` otherwise). `send` → `200 {"status", "kind", "url"?}`: `sent`, with the `AGENTS.md` pull request or the plain GitHub issue (no `factory/ready` label, no "filed by" line), or `already` when the repository has the rule and nothing was sent; `409` once a maintainer dismissed it. `dismiss` → `204`, needs write access, and hides the fix from everyone for 90 days |
| `GET /api/routines/suggestions` | `{"suggestions": [{"repository", "routine", "description"?, "probeKind", "count", "refs"?}]}`: routines the caller can set up that would find work now (optional `?repository=<owner/name>`, `400` on invalid format). Relayed to the factory; `404` when recommendations are disabled |
| `POST /api/routines/{owner}/{name}/{routine}/suggestion/dismiss` | `{}` → `200 {"repository", "routine"}`. Hides that suggestion for everyone on the repository for 90 days. Needs write access |
| `GET /v1/ws?room=<id>` | The live room, over WebSocket |
| `POST /mcp` | The [MCP server](#post-mcp) a coding agent reaches, directly or through `maku mcp`, when `human.mcp.enabled`; else `404` |
| `POST /api/chat/verify` | Edge-event signature verification (`transport: events` only) for non-write callbacks and non-write `block_actions` clicks, so the adapter never holds `signing-secret` ([`/api/chat/verify`](#post-apichatverify)) |
| `GET /api/chat/repos`, `GET /api/chat/home` | Dynamic per-user eligible repository resolution and App Home dashboard for a linked chat user, scoped to the calling provider and workspace; Lock 3 stubs non-public rooms while `allowPrivateRepos: false` ([`/api/chat/repos`](#get-apichatrepos), [`/api/chat/home`](#get-apichathome)) |
| `GET` / `PUT /api/chat/threads`, `GET` / `PATCH /api/chat/threads/{room}` | Broker-backed `room ↔ thread` map in Postgres `chat_threads` (including `rootMessageId` and `projectId`), scoped to the calling provider and workspace, bound at first write (`409 thread_conflict` on reassignment; [`/api/chat/threads`](#get-put-and-patch-apichatthreads)) |
| `PUT /api/chat/dm-threads`, `POST /api/chat/dm-threads/delivered`, `POST /api/chat/dm-threads/{room}/mute` | Per-participant **Team** room DM thread bindings in Postgres `chat_dm_threads`, idempotent `@mention` delivery tracking in `chat_mention_deliveries`, and live-standing room DM mutes ([`/api/chat/dm-threads`](#put-and-post-apichatdm-threads)) |
| `GET /api/chat/comments/{room}/{seq}`, `POST /api/chat/comments` | Bidirectional **Team** comment mirroring for bound channel and participant DM threads under Lock 3, `human.mcp.sponsored[].repositories`, active `chat_links`, GitHub `CanRead` standing, deduplication, and redaction ([`/api/chat/comments`](#get-apichatcommentsroomseq-and-post-apichatcomments)) |
| `GET /api/chat/projects/{id}`, `GET` / `PUT /api/chat/project-cards` | Lock-3 filtered `project/v1` reads for chat (bounded by `human.mcp.sponsored[].repositories`, accepting `owner/name` or `"*"`) and per-workspace live Project card message bindings in Postgres `chat_project_cards` ([`/api/chat/projects`](#get-apichatprojectsid-and-get--put-apichatproject-cards)) |
| `POST /api/chat/tasks` | Files a confirmed `handoff` plan (`confirm:task`) from the broker's stored plan and binds its room threads; required on `transport: events` ([`/api/chat/tasks`](#post-apichattasks)) |
| `POST /api/chat/decisions`, `/stops`, `/retries`, `/answers` | Proof-verified `forge.push` approval decisions (`decide:approve`/`deny`; fail closed on `socket` unless `allowUnsignedDecisions: true`), stops, retries (`confirm:retry`, `confirm:retry_deeper`) and scoper question answers ([`/api/chat/decisions`, `/stops`, `/retries` and `/answers`](#post-apichatdecisions-stops-retries-and-answers)) |
| `POST /api/chat/plans`, `/splits`, `/steers`, `/amends` | Conversational loop routes for `plan_review`, `split_proposed`, queued next-run `steer` notes and `task_amended` spec amendments ([`/api/chat/plans`, `/splits`, `/steers` and `/amends`](#post-apichatplans-splits-steers-and-amends)) |
| `GET` / `POST /link/chat/{provider}`, `POST /link/chat/{provider}/unlink` | Self-serve OIDC browser linking page (with `/link/slack` preserved as an alias for `provider = "slack"`), web UI session and same-origin POST only. A post that changed a link answers `303` to the page; a refusal is a page, with its status |
| `GET /link/github`, `POST /link/github/{start,confirm,unlink}`, `GET /link/github/callback` | The [GitHub account link]({{< relref "/docs/install/github-link.md" >}}), when `human.githubLink`; else `404`. The page and its POSTs take the web UI's session and the broker's own `Origin`; the callback takes no session (the front door lets `GET=^/link/github/callback$` through) and links nothing. A confirm or an unlink answers `303` to `/link/github`; a refusal is a page, with its status |
| `DELETE /api/links/github/{sub}` | An admin's web session removes another account's GitHub link: `{"unlinked": bool}`; `403` for a member or a CLI bearer |
| `GET /policies/approval-memory` (legacy `/settings/approval-memory`), `/api/approval-memory/…` | Approval memory (merge policy stage 5), when `human.approvalMemory`; else `404`. `GET grants?repository=&class=&status=&q=` lists the grants of the repositories the caller may read (an admin reads all), `unverified` when an access check failed; `GET grants/{id}` adds its audit and the conditions that stay outside it; `GET export?repository=` is the same list as YAML. `POST preview` and `POST grants` take `{repository, class, caughtFiles (exact paths) or files (patterns), diffShape?, policyHash, pullRequest, lifetimeDays?}` ("merge and create rule", GitHub write on the repository): the preview saves nothing and answers the exact predicate, the future pull requests it would match, what stays outside it, its expiry, its revoke path and what "merge once" does instead; the create saves it and answers the same with the grant; `POST grants/{id}/{revoke,renew,reconfirm}` `{version?, reason?, lifetimeDays?}` moves one: revoking takes write or an admin, the others write, and a reconfirmation rebinds to the policy its suspension was found under. Writes take the web UI's session from the broker's own `Origin` (`web_only`, `cross_origin`), a body of 16 KiB at most; `409 grant_state` for a move its status refuses |
| `POST /api/rooms` | `{"dataClass": "public", "repository": "Smana/cloud-native-ref"}` → `201 {"id": "…"}`: a new room owned and driven by the caller, any agents member, on a `repository` they can read (room access). `400` for another data class, a missing or malformed repository, an unknown field or a principal the Room CRD would refuse, `404` for a repository the caller cannot read or the factory App cannot see (missing, or the App not installed), `409` when a Room of the generated id exists, `429` past the caller's action budget (10/s, burst 20, shared with acts), `500` when the Room is refused for any other reason, such as the broker lacking `create` on rooms (logged at WARN), `503` when the API server is unreachable, overloaded or times out, or `access_unverified` when the caller's access cannot be checked. The `SameSite=Strict` cookie and the `Origin` check stop a cross-site post |
| `GET /.well-known/maku` | The same `{url, issuer, clientID, projectID, version, humanMode}` with no sign-in, for `maku configure --url`; none of it is a secret. `humanMode` is `oidc` or `local` (`local`: no IdP, no token, and the `maku` values are empty). The proxy in front must let this path through unauthenticated |
| `GET /api/me` | The caller's own account: `{"principal": "human:<sub>", "github": {"state", "login"?, "linkedAt"?}}`. `state` is `linked`, `none`, `off` (no `human.githubLink`) or `unknown` (the link could not be read) |
| `GET /api/install` | `{"unsafe": [...], "version": "...", "environment": {"broker": {version, namespace?, authMode}, "factory"?: {reachable, version?, name?, namespace?, defaultHarness?, policyStage?, hardening?, routinesUIWrite?, demo?, projectsLabel?}}, "capabilities": {projects, routines, policies, approvalMemory, skills, recommendations, workflows}}` for any signed-in human: the install's unsafe settings as bounded codes (`unsafe_allow_runc`, `network_policy_none`, `shared_git_token`, `model_key_in_sandbox`, `private_code_unacknowledged`, `db_single_replica`, `db_backups_off`; `[]` when none), bounded non-sensitive version and environment metadata (never repository names or secrets), and enabled UI capability booleans driving the top-level nav (`Projects`, `Routines`, `Repositories`; `projects` is `true` while `human.projects.enabled` is on; `skills` is `true` whenever a skill store and `factoryURL` are wired, showing the **Repositories** nav item and the **Skills** tab on `/policies/<owner>/<name>`; `recommendations` is `true` unless `human.recommendations.enabled` is `false`, showing the header bell, the **Suggestions** tab and the `/system` switches; `workflows` is `true` with `factoryURL`, showing **Workflows** on `/system`). The factory portion is read from `GET /v1/install` with the caller's token and cached for 2 minutes (`reachable: false` when unreadable). The web UI shows a banner on the room list and every section page while `unsafe` is non-empty, and renders the Environment panel on `/system` ([web UI]({{< relref "/docs/reference/web-ui-settings.md#install-banner-unsafe-codes" >}})) |
| `GET /api/skills`, `GET /api/skills/{owner}/{name}/{skill}`, `POST /api/skills/{owner}/{name}/{skill}/actions`, `GET /api/rooms/{id}/skills` | Run skills list, single-skill detail, maintainer `stop`/`resume` actions, and per-room offered/loaded skill runs ([run skill and recommendation routes](#run-skill-and-recommendation-routes)) |
| `GET /api/skills/recommendations`, `POST /api/skills/recommendations/dismiss`, `POST /api/skills/recommendations/find-more` | Skill recommendation cards, maintainer dismissals, and **Find more** model passes ([run skill and recommendation routes](#run-skill-and-recommendation-routes)) |
| `GET /api/roomctl` | `{url, issuer, clientID, projectID, version, humanMode}` for the room list's CLI setup view, any agents member: the values of `maku configure`, and the broker's version, whose maku release the view's install block downloads (the latest when it is not a `v*` build). `clientID` is `""` while the broker has no maku client. maku asks for the project's audience scope with `projectID`. `dashboards?` (`[{label, url}]`): the room page's link templates from [`human.dashboards`]({{< relref "/docs/reference/config.md#broker-fields" >}}), unfilled; the page fills `{room}`, `{run}`, `{task}`, `{created}` and `{ended}` per room. Absent when none is configured. They are not secrets, so any member gets them; `/.well-known/maku` leaves them out, since `maku configure` has no use for them |

### `GET /api/rooms/{id}/summary`

The room's top layer, folded from its log, which the room page and `maku status` render. It is a
room read: the same room access and role check as `GET /v1/ws`. Query: `after=N` (default `0`)
keeps only the notes after `seq` N; pass back the number of the previous answer's `cursor`.

| Status | When |
|---|---|
| `200` | The summary below |
| `400` | `after` is not a non-negative integer |
| `404` | No such room, or one the caller may not read: the same `no such room` |
| `429` | `rate_limited`: over the caller's read budget (10/s, burst 20, per replica), shared with `GET /api/rooms` |
| `503` | `access_unverified`: the broker cannot confirm the caller's access through their GitHub link past the cache; or the rooms or the log are unavailable. Retry |

| Field | Holds |
|---|---|
| `apiVersion` | `summary/v1`, the contract both renderers check |
| `room`, `url` | The room id and its page |
| `status` | `state`: the [coarse state](#the-coarse-state), from the log's task phase, else the room's. `reason` and `next` (absent unless the task waits: `Triaged` behind another issue or with its project paused, `Queued`, `AwaitingCI`, `AwaitingHuman`, `Escalated`; absent in a sealed room): why, and what happens or who acts next. `waitsFor` (`{issue?, elsewhere?, why, behind?, url?}`; absent once nothing holds the task back, and in a sealed room): the issue the task waits for, or the lost part its split asks about, `why`: `open`, `reverted`, `dropped`, `missing`, `circle` (it waits for this task's issue too), `hidden` (GitHub counts it and does not show it) or `release` (it is done in another repository, which has not released it yet), `elsewhere: true` in place of the number for one of another repository, and, while the task asks about it, how many tasks wait `behind` it. `issue.title` is the issue's title, bounded. `phase`: the task's, else the room's, and `Closed` or `Sealed` once the log is sealed. `task`: the room's Task, which the factory names as the room, so the room id; absent in a room without task facts. `run`, `budget`, `pr`, `issue`, `lastVerdict`: the factory's latest facts and the latest review verdict, each `null` when absent. `profile` (`{name, source, cohort, recommended?, reason?, why?}`): the active harness profile and evaluation cohort from the Task's status, with the scoper's recommendation kept separate when observe mode keeps the floor; omitted for older tasks and classes without harness profiles. `spend` (`usedMicroUSD`, `limitMicroUSD?`): the task's dollars, in millionths of a dollar, beside `budget`'s tokens; absent until the factory reports it. `spendFinal`: the factory's claim (CD23) that `spend` is the task's last figure — its runs priced again after the settle window, and the figure never bucketed by the facts key — so a surface may print it; absent while the dollars may still move, and for a task whose runs the meter could not price. The card, the brief and the web panel then say `spend settling` — or `spend unpriced` when the task spent tokens the meter could price none of, the case where no final fact is coming — and a sealed room prints the figure its log froze, since it takes no other. Empty fields inside them are left out, such as a PR's `reviewers` before anyone reviews. `reasonCode`: the factory's raw reason code from the last task facts, bounded, kept in a sealed room; the key the status line reads, beside `reason`'s prose. `approvals` (`{mine, others}`): the live approvals the caller may decide in the web UI (not one they prompted under four-eyes) and those only others may, which the status line reads; absent when none is live, and in a sealed room. `runModel` and `lastRunModel` (`{run, model?, effort?}`): what a run runs on. `model` is its `AgentRun` `spec.model`, from the broker's `run_phase{Running, model}`; `effort` is the reasoning effort its harness reported on `harness_status`, the run's claim, bounded to seven values. `runModel` is the run in the room now, `lastRunModel` the run before it, or the last run when none is in the room. Each absent until the log says. The model that served the run is the gateway's `gen_ai_request_model`. `policy`: the merge policy that governs the task, the factory's `policy` task fact ([event envelope]({{< relref "/docs/reference/event-envelope.md" >}})) plus `how`, what it takes to merge under it (the class's conditions, a maintainer's approval through the merger App under `merge.approveToMerge`, or a maintainer's merge, always ending with the gate-path rule), and `decision`, the gate's word on the task when there is one (how the merger merged it, else the hand-off reason, `shadow_would_arm` being the shadow decision); absent until the factory posts a policy, kept in a sealed room. `proposedPlan?`: while a plan-first task waits in plan review (`AwaitingHuman`, `plan_review`), the scoper's plan, `{task, touches?, steps?, acceptance?: [{check, proves}], assumptions?}`, agent-written text the room shows beside its Needs-you card. `project?` (`{id, title}`): the [project]({{< relref "/docs/concepts/projects.md" >}}) the room's issue belongs to, set by the broker while `human.projects.enabled` is on and the caller may see the project |
| `runs` | The task's run history, oldest first, at most 20, from the factory's latest facts: `id`, `role`, `trigger?`, `startedAt?`, `endedAt?`, `outcome?` (`succeeded`, `failed`, `budget_exhausted`, `revoked`, `lost` or `ended`; absent while the run goes on), `verdict?` (at most 32 bytes), `microUSD?` (the run's dollars). Absent when the task has none. Kept in a sealed room, like `status.spend`: they are facts, not needs |
| `needsYou` | `kind: merge` (owners; `id` is the PR number): the task is `AwaitingHuman` on a PR; `what` says how to merge under the repository ruleset (the bypass box, or `gh pr merge N --squash --admin --repo owner/name`), `url` is the PR. With `approve: true` the factory's approval returns the hand-off (`merge.approveToMerge`, the task's facts `mergeByApproval`): `what` says to approve the head read, by its commit (`gh api repos/owner/name/pulls/N/reviews -f commit_id=<sha> -f event=APPROVE`), and the merger merges it. `[{kind: approval, id, what, deadline, url}]`: the pending approvals the caller could decide in the web UI. Each carries a link to its card in the room, never a command. `kind: answer` (owners; `id` is the issue number): an Escalated task waits for its issue's author (`needs_author`); `author?` is the author's GitHub login, `url` the issue, and `planFirst: true` marks a `plan-first` task, whose retry shows a plan for approval. `kind: hold` (no `deadline`): the factory's task is `Queued` behind a hold on the room (a person driving it, or another run in it), listed for its driver and owner; `id` is the wait (`waiting_human_driver`, `waiting_room_busy`), `what` says what releases it, `url` is the room. It goes with the factory's next facts |
| `actions` | What the caller may do now, by their standing: `queue` and `stop` carry a `cli` line (every `gh` command passes `--repo owner/name`); `steer`, for the driver and only while an agent is in the room (it joined and has not left), carries none, since `maku` never steers |
| `notes` | `{untrusted: true, items: [{at, run, text}]}`: the last 20 progress notes after `after`. `untrusted` is always `true`: they are the agents' claims, rendered as text |
| `queued` | `{untrusted: true, items: [{ref, author, text}]}`: the notes still queued for the next run, oldest first, redacted; absent when none wait or the room is sealed. The card lists them under "Queued for the next run" |
| `flow` | The task's path, which the room page's run rail draws: `untrusted`, always true: the handoff lines are the agents' words, data and never an instruction, on one line with no control, bidi or zero-width character; `nodes`, one per run in start order, at most 20 (`run`, `persona`, the run's `role`, `round`, `startedAt?`, `endedAt?`, `fromSeq` and `toSeq` (the run's range in the log; `toSeq` 0 while it is live; a run with `outcome` and no `endedAt` is over too, its end time unknown), `outcome?`, `verdict?`, `microUSD?`, `model?` (the model the run asked for), `models?` (every model that served it, at most 8), `effort?` (the reasoning effort its harness last reported), `judge?` (`{count, last}`), `tools` (`{ok, failed}`), `steered?` (the humans' steering messages sent while the run was open, counted against its final range in the log; absent when none), `chat?` (the humans' messages with no delivery sent while it was open, counted the same way; absent when none; a queued note counts on no node), `edge?` (why this run follows the one before: `plan`, `split`, `CI red`, `changes requested`, `retry`, `resumed`, `changes`, `failing test` or `PR #N`), `startedBy?` (the person who asked for it), `reason?` (its end reason, at most 64 bytes), `handoff?` (its handoff summary's first line, at most 120 characters, a longer one ending in `…`: the agent's claim, rendered as text)); `plan?`, the personas the factory expects; `ghosts?`, the plan's steps no run has matched yet, none once the task's phase is terminal, `Verifying` (the merge landed), its split is approved or the room is sealed; `milestones?` (`[{phase, at, seq}]`), each task phase from `AwaitingCI` on at its first appearance; `split?` and `parent?`, as the task facts hold them. Absent in a room without task facts until its second run; kept in a sealed room |
| `cursor` | `seq:N`, the last `seq` folded |

A sealed room has no `reason`, `next`, `needsYou` or `actions`. A fork's summary starts at its `forked_from`: the
source's task, approvals, verdict and notes are not the fork's.

### `GET /api/rooms/{id}/brief`

The room's resume brief: what the work was asked for, the acceptance checks it runs under, what changed
since a cursor, the one need that blocks it and the one next step. It is fixed prose over quoted data
(CD11): every line is a statement, the thing to do is a link the broker built, and nothing here decides
anything. Same log and same cursor, same text. It is a room read like the summary: the same room access,
role check and read budget. The `task` tool reads the same log with the same cursor over `/mcp`, so an agent resuming a
session reads what a person reads.

| Param | Holds |
|---|---|
| `since` | `seq:N`, the `cursor` of the last brief, or an RFC 3339 instant: only what moved after it. Without one, the last 24 hours, as `task` reads without a cursor. A malformed `since`, or one in the future, is `400`: it is neither everything nor nothing |

| Field | Holds |
|---|---|
| `apiVersion` | `brief/v1`, the envelope both doors serve. A client reads `text`; `maku status` takes the tool's `text` as it is and never inspects this field |
| `room` | The room id |
| `text` | The brief, Markdown: `Resume:` and the room, with the issue and its title when it has one; `Asked:`; `Acceptance:`, each check of the last handoff's scope in a code span; `Plan:`; `Changed since …`, at most 20 milestones with the rest counted; `Blocked on:`; `Fix:`, one line naming what to change, when the room's facts or its last notes name one of the three failures a person can fix — the factory App missing a permission, a check the App cannot read, a CI log host outside the egress policy; the one `Next:` step with its action link; `Links:`. A section whose data is absent is left out. The agents' words are quoted, never an instruction |
| `cursor` | `seq:N`, the last event the changed block covered: pass it back as `since` |
| `question?` | When the last scope is in `question` state, `{text, recommended}`: the scoper's question and first assumption (empty when there is none), from the same authorized room read as the brief. Omitted for every other scope state; the rendered `text` is unchanged. `task` returns the same `question`, which `maku mcp`'s `answer` reads first |

| Status | When |
|---|---|
| `200` | The brief |
| `400` | `since` is neither `seq:N` nor an RFC 3339 instant, or is in the future |
| `404` | No such room, or one the caller may not read: the same `no such room` |
| `429` | `rate_limited`: over the caller's read budget (10/s, burst 20, per replica), shared with `GET /api/rooms` |
| `503` | `access_unverified`: the broker cannot confirm the caller's access through their GitHub link past the cache; or the rooms or the log are unavailable. Retry |

### `GET /api/rooms/{id}/events`

A page of the room's log, as stored, in `seq` order: what the run view reads for one run's range
(`fromSeq`, `toSeq` of a [`flow`](#get-apiroomsidsummary) node). A room read, with the same room
access and role check as `GET /v1/ws`, whose replay filters nothing per viewer either. Query:

| Param | Holds |
|---|---|
| `after` | Default `0`: only events with a `seq` above it; pass back the last `seq` of the previous page |
| `limit` | Default and maximum `500`, at least `1` |

| Status | When |
|---|---|
| `200` | `{"events": [...]}`, each an event envelope; `[]` past the end of the log. A page shorter than `limit` is the last |
| `400` | `after` is not a non-negative integer, or `limit` is not an integer from 1 to 500 |
| `404` | No such room, or one the caller may not read: the same `no such room` |
| `503` | `access_unverified`, or the rooms or the log are unavailable (`room log unreadable`). Retry |

### The policy routes

Served only with `policyManagement.stage: manage` and a `factoryURL` ([promotion]({{< relref "/docs/concepts/factory.md#promotion" >}}),
merge policy stage 6); off, each path below is the mux's `404`, byte for byte. Human callers only
(`403 human_only` for a machine or sponsored token). The evidence is the factory's, read with the
caller's own token; every write asks GitHub again who the caller is. Bodies are at most 8 KiB,
unknown fields refused (`400 bad_json`).

| Method and path | Who | Does |
|---|---|---|
| `GET /system`, `/policies`, `/policies/{owner}/{name}`, `/policies/{owner}/{name}/decisions/{pr}`, `/policies/policies/{name}`, `/policies/evidence` | Any member | The UI, on a direct load. `policies/{name}` is matched before `{owner}/{name}`. The older `/settings`, `/settings/merge-policies…` and `/settings/evidence` paths still load; the UI moves them to these, and `/policies/evidence` to `/policies` |
| `GET /api/policy/repositories` | Any member | `{repositories, maintains}`: the configured repositories the caller reads on GitHub, and those of them whose `maintainers` list the caller's linked login. The header shows **Repositories** (`/policies`) when policies, approval memory or skills are enabled (`null` from an older factory shows it) |
| `GET /api/policy/repositories/{owner}/{name}` | A reader of it | `{report, promotions, exceptions, you, catalogue}`: each class's mode, source, evidence (absent while the factory reads it: `report.evidenceAt` is the last good read, `evidenceError` why a newer one failed) and proposal; the newest 100 records of each kind; the caller's `login`, `maintainer` and `operator`; and the repository's [catalogue](#get-v1catalogueownername) as the factory answers it for the caller, `null` when none is wired or the factory does not answer (the page still reads). `404` for a repository the caller cannot read or the factory does not list |
| `POST /api/policy/repositories/{owner}/{name}/preview` | A maintainer (write) | `{file}` (at most 256 KiB) → the factory's check of a proposed policy file: `{valid, errors?, structural, simulation: {enabled, rows, counts}, strictness, proposal}`. `{kind: "binding", bindings}` checks a bound repository's proposed `spec.mergePolicies` instead: `{valid, errors?, bindings: [{name, mode, resolves, reason?, message?, change?, why?}], manifest, manifestPath}`, the `repository-<name>.yaml` to commit. `400 kind_unknown` for another kind. Nothing is written |
| `POST /api/policy/repositories/{owner}/{name}/backtest` | A maintainer (write) | `{kind, file? | bindings? | policy, spec?, since?}` re-decides recent recorded diffs with the gate's evaluator. Returns `{valid, errors?, repository, since, counts: {considered, changed, unchanged, unknown, matched}, rows}`. Rows contain only changed and unknown decisions, each `{pullRequest, url, policy, before, after, change}`. Missing immutable diff references or original oracle findings are `unknown`, never `unchanged`; `since: 30d` selects the last 30 days and an explicit date is also accepted. Nothing is written |
| `GET /api/policy/policies` | Any member | `{policies}`: each [`MergePolicy`]({{< relref "/docs/reference/merge-policies.md#factory-resources" >}}) the caller reads a consumer of, with its `generation`, `spec`, `manifest`, `manifestPath` and `status`. Its consumers, and the counts, cover only the repositories the caller reads |
| `GET /api/policy/policies/{name}` | A reader of one of its consumers | One policy as above. `404` for an unknown policy and for one the caller reads no consumer of, alike |
| `POST /api/policy/policies/{name}/preview` | Any member | `{spec}` → `{valid, errors?, consumers: [{repository, mode, change, why?, resolves, reason?}], manifest, manifestPath}`: the `mergepolicy-<name>.yaml` to commit and each consumer's change, for the consumers the caller reads, live ones first. Nothing is written |
| `GET /api/policy/repositories/{owner}/{name}/decisions` | A reader of it | `?since=YYYY-MM-DD` (or RFC3339): the repository's recent per-policy decisions, newest first, each `{at, pullRequest, head, outcome, policy, reason, rows, considered?, resolved?, commentURL}`; `resolved` is the hash of the policy that decided. `rows` has `counted`, `files`, `maxFiles`, `lines`, `maxLines`, `shape`, `holdout`, `oracle`, `age` and `reviewer`; `counted: false` means the diff was not read, not zero. The factory searches only the merged pull requests its `factoryLogin` commented on and serves each answer for a minute, so a decision can show up to a minute late |
| `GET /api/policy/repositories/{owner}/{name}/decisions/{pr}` | A reader of it | The pull request's [decision timeline]({{< relref "/docs/concepts/factory.md#promotion" >}}): each record's stages, conditions, verdict and revisions, with the comment and policy links. `resolved` is the hash an approval rule binds to; the newest decision that waited for an approval also lists `approvalFiles`, the files it waited on, left out when they cannot be read or the policy changed since |
| `POST /api/policy/promotions` | A maintainer (write), web or CLI | `{repository, class, exceptionId?}` → `201 {promotion, proposal, command?, kind?, head?}`: the factory opens a pull request with only the one-line mode change, records its URL and branch, and never merges it: `factory/promote-<repository>-<policy>` on the GitOps repository, or, for a repository that keeps its own file, `factory/promote-<policy>-<base sha7>` on the repository itself, whose answer adds `kind` (`raise` or `lift`) and `head` (the commit maku recognises). Without `gitops`, `command` is the manual `gh pr create` fallback; a repository that keeps its own file never gets one. A `requested` record resumes; `409 promotion_open` after the PR opens. `409 not_promotable`, `evidence_pending`, `exception_unusable`; `404 no_such_class`. The broker's own `not_eligible` includes `blockers` and `counts: {clean, minimum, bad, drill}`. The factory's [promotion refusals]({{< relref "/docs/reference/merge-policies.md#promotion-shadow-to-live" >}}) are forwarded with its status: `policy_moving`, `no_write_connection`, `promotion_superseded`, `promotion_branch_exists`, `no_repository_object`, `requester_too_long`, `not_eligible` (with `blockers`, no `counts`), `not_promotable`, `evidence_pending`, `promotion_unavailable`. Any other factory refusal, and an unreachable factory, is `503 promotion_unavailable` |
| `POST /api/policy/repositories/{owner}/{name}/drill` | A maintainer (write), web or CLI | `{pullRequest}` opens a revert of that merged pull request labelled `factory/drill`, and never merges it |
| `POST /api/policy/promotions/{id}` | A maintainer, web only, legacy records | `{state: pr_opened \| merged \| abandoned, pullRequest?}` for the manual workflow. New records close from served live or an unmerged PR close, not from these buttons; `409 already_moved` |
| `POST /api/policy/exceptions` | A maintainer | `{repository, class, minimum, justification}` → `201`: `minimum` below the configured one, a justification of 20 to 2,000 characters |
| `POST /api/policy/exceptions/{id}` | An operator | `{decision: approved \| refused, note?}`: once; an approval lasts 14 days. `403 not_an_operator` |

### Run skill and recommendation routes

Served when the broker has both a skill store and `factoryURL` (otherwise read routes return `200 {"enabled": false}` and detail or write routes return `404` with `skills_disabled`, `recommendations_disabled`, or `find_more_off`). JSON bodies are strictly decoded (`DisallowUnknownFields`) and capped at 16 KiB; error bodies are `{code, message}`. Under `human.mode: local`, the local operator reads the factory's skill endpoints using the broker's own system token (`roomTools.forgeReadTokenFile`) and holds read/write standing without a GitHub link. Full field details live in [Run skills reference]({{< relref "/docs/reference/learning.md#run-skills" >}}).

| Method and path | Request / query | Who | Answer / errors |
|---|---|---|---|
| `GET /api/skills` | `?repo=owner/name` | Repo read | `200 {enabled, repository, commit, viewer: {canStop, canResume}, skills: [{name, description, roles, state, refusal?, overLimit?, stoppedBy?, stoppedAt?, stopReason?, source?, onDefaultBranch, skillMDSize, fileCount, files, offered, loaded, lastLoad, neverLoaded, outcome?}]}`. Includes stopped names removed from the default branch (`onDefaultBranch: false`). `400 bad_repository`, `403 not_permitted` / `human_only`, `404 not_served`, `503 skills_unavailable` / `skills_unconfigured` / `access_unverified` |
| `GET /api/skills/{owner}/{name}/{skill}` | — | Repo read | `200 {enabled, repository, commit, viewer, skill, text, runs, history, links}` (`runs`: up to 50 recent load runs; `history`: immutable stop/resume log; `links`: GitHub `history` and `file` when on default branch). `400 bad_skill` / `bad_repository`, `404 no_skill` / `skills_disabled`, `503 skills_unavailable` |
| `POST /api/skills/{owner}/{name}/{skill}/actions` | `{action: "stop" \| "resume", reason?}` | Repo write | `reason` is required for `stop`, collapsed to one line, redacted, ≤ 500 bytes. Returns `200 {skill: {name, state, by, reason, updatedAt}}`; `400 bad_skill` / `bad_action` / `reason_required` / `reason_too_long`, `403 not_permitted` / `bad_actor`, `404 skills_disabled`, `409 bad_transition` |
| `GET /api/rooms/{id}/skills` | — | Room read | `200 {enabled, repository, viewer, stopped: [...], runs: [{runID, role, commit, outcome, offered, refused, loaded, stoppedAfterLoad, at}]}`. `404 no_room`, `503 room_unavailable` / `skills_unavailable` |
| `GET /api/rooms/{id}/rules` | — | Room read | `200 {repository, canTeach}`: whether the viewer sees **Remember this** in room `{id}` (`canTeach` is `false` when no rules client is wired, or under `human.mode: local` without `localSkills.tokenFile`). `404 no_room`, `503 access_unverified` / `room_unavailable` |
| `POST /api/rules` | `{repository, text, roomID?, seq?}` (≤ 16 KiB, unknown fields refused) | Repo write (or `localSkills.tokenFile` under `human.mode: local`) | Checks room readability and repository match when `roomID` is given, looks up the task's issue `ref` when present, and forwards to `POST /v1/rules` on the factory. Returns `200 {status, file, text, number?, url?, removed?, message}`; `400`, `403`, `404`, `422` (`rulebook` refusals), `429`, `503` (setup guidance when `human.mode: local` lacks or fails token config) |
| `GET /api/skills/recommendations` | `?repo=owner/name` | Repo read | `200 {enabled, repository, viewer: {maintainer}, findMore: {configured, nextAt?}, cards: [{key, rule, suggestion, detail?, why?, skill?, model, removal, source?, at?, evidence, ids, draft?, prompt?}]}` (`draft` for maintainers only, `source` for a skill of a trusted source). `400 bad_repository`, `403 not_permitted`, `503 recommendations_unavailable` |
| `POST /api/skills/recommendations/dismiss` | `{repo, key, evidence}` | Repo write | `key` matches `^[a-z_]{1,20}:[A-Za-z0-9:._-]{1,80}$`; `evidence` holds 1–64 closed-form ids (`room:<id>`, `skill:<name>`, `pass:<id>:<1-5>`). Returns `200 {"dismissed": true}`; `400 bad_recommendation` / `bad_repository`, `403 not_maintainer` / `bad_actor`, `404 recommendations_disabled`, `503 recommendations_unavailable` |
| `POST /api/skills/recommendations/find-more` | `{repo}` | Repo write | Requires `human.skillRecommendations` (`404 find_more_off` otherwise). At most 1 pass per repository per hour and `dailyPasses` (default 20) per UTC day across all repositories (`429 {outcome: "rate_limited", nextAt, message}`). Non-public repositories require `human.skillRecommendations.internal.enabled` (`403 {outcome: "private", message}`; unreadable visibility fails closed). Returns `{outcome, cards}` (`200` for `ok`/`empty`, `504` `timeout`, `502` `invalid`, `503` `unavailable`) |

### `GET /api/projects`

The [projects]({{< relref "/docs/concepts/projects.md" >}}) the caller may read: an array of rows,
`[]` when there is none. The open ones, or every one with `?closed=1`. Open projects come first,
then the ones that need the caller most, then by title. A project is listed only when the caller
may read its umbrella's repository, checked as the room list checks a room's; an admin sees all.
Each count covers the members the caller may see. The `X-Rooms-Access` header is the room list's.

| Field | Holds |
|---|---|
| `id` | The project's id, eight characters: the name of its `Project` object, and the `<id>` of `/projects/<id>` and `?project=<id>` |
| `title`, `url` | The umbrella issue's title, bounded, and its page on GitHub |
| `repository`, `issue` | The umbrella: `owner/name` and its number |
| `state` | `open` or `closed`, the umbrella's |
| `repositories` | How many repositories the visible members sit in |
| `progress` | `{done, total}`: the visible members that are finished, over the visible members. Finished is merged, or closed, and not reverted since |
| `needsYou` | How many visible members have a room that waits on the caller |
| `open` | `total` less `done` |

| Status | When |
|---|---|
| `200` | The rows |
| `401` | Not a human's token; a sponsored principal's included |
| `404` | `human.projects.enabled` is off |
| `429` | `rate_limited`: over the caller's read budget (10/s, burst 20, per replica), shared with `GET /api/rooms` |
| `503` | The `Project` objects cannot be read. Retry |

### `GET /api/projects/{id}`

One project as the caller may read it. The broker reads the `Project` object, puts its members in
the order of their "blocked by" links, drops every member whose repository the caller may not read,
and adds the status line and "needs you" of the members whose room it can read for the caller. The
unfiltered object never leaves the broker.

```json
{
  "schema": "project/v1",
  "id": "k3f7a2qz",
  "title": "SSO for tenants",
  "url": "https://github.com/acme/platform/issues/412",
  "repository": "acme/platform",
  "issue": 412,
  "state": "open",
  "observedAt": "2026-12-16T10:02:11Z",
  "progress": {"done": 4, "total": 6},
  "needsYou": 2,
  "costMicroUSD": 8420000,
  "restricted": 0,
  "unserved": 2,
  "truncated": 0,
  "amount": {"approvedMicroUSD": 35700000, "spentMicroUSD": 8420000, "leftMicroUSD": 22080000},
  "pending": 2,
  "start": {"issues": [{"repository": "acme/web", "issue": 91}], "amountMicroUSD": 5100000, "others": [{"repository": "acme/infra", "issues": 2}]},
  "mayControl": true,
  "steps": [
    {
      "number": 1,
      "state": "now",
      "releases": [
        {
          "repository": "acme/web",
          "state": "waiting",
          "title": "You release web",
          "text": "now that #19 is merged. Maku sees the new version by itself.",
          "waitedBy": 1,
          "need": "Release web"
        }
      ],
      "members": [
        {
          "repository": "acme/platform",
          "issue": 413,
          "title": "OIDC client",
          "url": "https://github.com/acme/platform/issues/413",
          "state": "open",
          "room": "h2k9x4mb",
          "status": {"kind": "waiting-pr", "icon": "⏳", "text": "Waiting — review and approve PR #420"},
          "reason": "needs_you",
          "needsYou": true,
          "need": {"room": "h2k9x4mb", "kind": "merge", "id": "420", "label": "Review", "text": "Approve pull request #420"},
          "waitedBy": 2,
          "pullRequests": [{"repository": "acme/platform", "number": 420, "state": "open", "url": "https://github.com/acme/platform/pull/420"}],
          "costMicroUSD": 2310000
        }
      ]
    }
  ],
  "notStarted": [{"repository": "acme/web", "issue": 91, "title": "Logout button", "url": "https://github.com/acme/web/issues/91", "state": "open",
    "status": {"kind": "not-started", "icon": "○", "text": "Not started"}, "reason": "not_started", "needsYou": false, "costMicroUSD": 0}],
  "groups": [{"repository": "acme/platform", "members": ["the same members"]}]
}
```

| Field | Holds |
|---|---|
| `schema` | `project/v1` |
| `id`, `title`, `url`, `repository`, `issue`, `state` | As a row of `GET /api/projects` |
| `closedAt?` | When the umbrella closed |
| `observedAt?` | When the factory last read the project on GitHub: the web UI says the data's age past three minutes. Absent before the first read |
| `progress`, `needsYou` | Over the visible members, as on a row. `needsYou` also counts the releases that wait for the caller |
| `costMicroUSD?` | What the visible members' tasks cost, in millionths of a dollar. Absent while `restricted` is above zero: a total would reveal the hidden members' spend |
| `restricted` | Members the caller may not read. They are in no step's `members` and in no group |
| `unserved` | Members in repositories this factory does not serve |
| `truncated` | Members past the 100 the factory keeps |
| `following?` | `true` when the caller explicitly follows this project |
| `amount?` | What people approved for the project: `{approvedMicroUSD, spentMicroUSD, leftMicroUSD, moreMicroUSD?}`. A running task counts at its full cap in `leftMicroUSD`. `moreMicroUSD?` is there once the amount is used up: what the waiting issues could still cost. Absent before a Start, once the project was stopped, and to a caller who may not read every member, unless `mayControl` |
| `paused?` | Who paused the project: `{by, at}` |
| `pending?` | How many issues a Start covers that no work has begun on |
| `start?` | What the next Start would cover: `issues` (`[{repository, issue}]`), those the caller may start, `amountMicroUSD`, the most these may cost together, and `others?` (`[{repository, issues}]`), how many wait for someone else, by repository. Absent when nothing is left to start, and while the umbrella is closed |
| `mayControl?` | `true` when the caller may pause, resume and stop the project, and add to its amount: they may start tasks in the umbrella's repository |
| `notStarted?` | While a Start is in force, the members that none covers, as in a step. They are in no step |
| `steps` | `[{number, state, releases?, members, restricted?}]`, in order. An issue's step is one more than the highest step among the issues that block it, and one that waits for a release also comes after the issues beside that release. A step's number is the same for every caller. `state` is `done`, `now` (the first step with work left) or `later`; `restricted?` counts its members the caller may not read. In a step the finished members come last |
| `steps[].releases[]` | What another repository has to release before the step: `repository`; `state`, how far that is, as a [blocker's `release`]({{< relref "/docs/reference/project-crd.md#a-release" >}}) says, or the one with the most left to do when it gathers several issues; `title` and `text`, the same in one sentence; `waitedBy?`, how many of the members the caller sees wait for it, once somebody has started them; `need?`, what it then asks of a caller who may push a tag there, which `needsYou` counts. Absent when the step waits for none, and when the caller may not read that repository |
| `steps[].members[]` | `repository`, `issue`, `title`, `url`, `state` (`open` or `closed`, the issue's); `room?`, the room of the member's newest task; `author?`, the GitHub login that started it; `status`, where the issue stands (`{kind, icon, text}`): the room's status line as the room list gives it while a task works on it, else `reason` in words; `reason`, below; `needsYou`, whether a room of the member waits on the caller, and `need?`, what for (`{room, kind, id, label, text}`, `label` the word for the link to it); `waitedBy?`, how many of the members the caller sees wait for this one; `pullRequests?` (`[{repository, number, state, url}]`, `state` one of `open`, `closed`, `merged`, at most 5, those of a repository the caller may read); `costMicroUSD`, the member's tasks' cost; `project?`, the id of the member's own project when it is itself an umbrella |
| `groups?` | `[{repository, members}]`: the same members by repository, the umbrella's first, for a `maku` older than the steps. Absent when no member is visible |

`reason` is the first of these that holds. An issue the caller may not read is counted in the words
and never named.

| `reason` | The issue |
|---|---|
| `done` | Merged, or closed as completed |
| `dropped` | Closed as a duplicate, or as not planned |
| `needs_you` | Its task waits on the caller |
| `running` | A task works on it |
| `nested` | It is a project of its own |
| `parent` | It has sub-issues of its own, listed beside it, which do its work |
| `stopped` | Its last task ended, or its change was reverted, and no Start covers it since |
| `not_started` | No Start covers it |
| `paused` | The project is paused, or its umbrella is closed |
| `circle` | It and other issues block each other |
| `hidden` | An issue Maku can't see blocks it: one GitHub counts and does not list, or an unfinished one in a repository Maku does not serve |
| `blocked` | An issue that blocks it is not done: open, dropped, or its change was reverted |
| `release` | Another repository has to release what blocks it, and nothing else holds it back |
| `amount` | What is left of the amount is too little for its next run |
| `tomorrow` | The day's tasks, or the day's budget, are used up |
| `next` | It waits for a free place, or the factory is about to make its task |

| Status | When |
|---|---|
| `200` | The project |
| `401` | Not a human's token; a sponsored principal's included |
| `404` | `no such project`: no project has this id, or the caller may not read its umbrella's repository. The two are one answer. Also every id while `human.projects.enabled` is off |
| `429` | `rate_limited`: over the caller's read budget, shared with `GET /api/rooms` |
| `503` | `access_unverified`: the check on the umbrella's repository could not run past the cache; or the `Project` object cannot be read. Retry |

### `GET /api/needs`

What needs the caller, across every room they may read: one list, one order. `needs/v1` is one
derivation, and the room rows, the room summary, this route, the `inbox` tool and the web panel all read it,
so no two surfaces can disagree. It is a human token's route, as every route but `POST /mcp`: a sponsored
principal reads its own rooms' needs through `inbox`, and is `401` here. Served unless
`human.needs.enabled` is off ([the broker's configuration]({{< relref "/docs/reference/config.md#broker-fields" >}}));
off, it is a `404`, and `inbox` lists the caller's own tasks instead.

| Param | Holds |
|---|---|
| `since` | An RFC 3339 instant, the `cursor` of a previous answer: only the items whose cause is newer. Never in the future, and never another format: both are `400`, so a mistyped cursor is neither everything nor nothing |
| `room` | One room's items |
| `repo` | One repository's, matched as the room list matches it |
| `project` | One project's: the rooms of its members the caller may see. A project that is unknown, or that the caller may not see, lists nothing |
| `scope` | `mine` (default: caller's direct needs and unread Team `@mentions`) or `team` (adds `teamItems`, open actionable teammate needs the caller has standing to unblock, excluding muted rooms). Any other value answers `400` |

| Field | Holds |
|---|---|
| `apiVersion` | `needs/v1` |
| `scope?` | Effective scope (`mine` or `team`) |
| `items` | One item per thing to do, `[]` when nothing does: `kind` (`plan_confirmation`, `approval`, `question`, `mention`, `merge`, `review`, `failed_check`, `recovery` or `hold`), `id`, `what` (the move, in prose), `why?` (the factory's reason), `room`, `url`, `action` (`{kind, label, url}`: the one thing to do, and where), `deadline?` (an approval's), `at?` (when the cause landed), `issue?`, `pr?`, `author?` (a question's issue author or mention author), `waitsFor?` (`{issue?, elsewhere?, why, behind?}`: a `recovery` that asks about a task whose dependency was `dropped` or is `missing`, or about a split whose part was, or was `reverted`; a retry goes on without that issue, a stop with `discard` drops the task and the `behind` tasks that wait behind it) and `approve?` (a merge an approval settles: the step says approve the head, never `--admin`). It carries no command: an approval is decided on the room page, every other action on GitHub or the issue, and `action.url` is the link. In the one order, deterministic and never scored: a deadline ascending first, then the kind order above, then the room |
| `teamItems?` | Present when `scope=team` and non-empty: open actionable teammate needs the caller has standing to unblock (four-eyes approvals, requested PR reviews, proposed splits), each carrying `author?` |
| `cursor` | This answer's instant, truncated to the second: ask with it as `since` |
| `access` | `X-Rooms-Access`' value for the caller: why the list may be short, about the caller alone |
| `unread?` | The rooms whose state could not be read: they contribute no item, and one line of the text says so rather than passing them off as quiet. A room the caller may not read is never named |

| Status | When |
|---|---|
| `200` | The list |
| `400` | `since` is not an RFC 3339 instant, or is in the future |
| `401` | Not a human's token; a sponsored principal's included |
| `404` | `human.needs.enabled` is off |
| `429` | `rate_limited`: over the caller's read budget (10/s, burst 20, per replica), shared with `GET /api/rooms` |
| `503` | `access_unverified`, or the rooms are unavailable. Retry |

An answer counts in `maku_needs_list_total{surface="api", principal, outcome}` (`ok`, `unread`,
`refused` or `error`), and what it held in `maku_needs_items{kind}`. The same list over `POST /mcp`
counts under `surface="tool"`, so one query covers both doors.

### The coarse state

One vocabulary for the room list, `summary/v1` and `POST /mcp` (factory interfaces F7): the task's
phase decides, else the room's. A closed or sealed room stops a task it left unfinished. An idle room
waits for its owner unless a run is on its way. A task phase this broker does not know reads as its
room's. A room with no task reads its own phase: `Closed` is `stopped`, and a room not yet started (no
phase, no task) is `queued`. Each state maps onto one A2A task state, so a later agent card is a mapping.

| `state` | Task phases | Rooms without a task | A2A |
|---|---|---|---|
| `queued` | `Received`, `Triaged`, `Queued` | `Open`, or no phase yet | `SUBMITTED` |
| `running` | `Implementing`, `Reviewing`, `AwaitingCI`, `AutoMerging`, `Merged`, `Verifying` | `Active`; `Idle` with a run requested, pending or suspended | `WORKING` |
| `waiting_for_human` | `AwaitingHuman`, `Escalated` | `AwaitingHuman`; `Idle` with no run on its way | `INPUT_REQUIRED` |
| `done` | `Done`, `NoOp` | — | `COMPLETED` |
| `failed` | `Rejected`, `Reverted` | — | `FAILED`; `REJECTED` for `Rejected` |
| `stopped` | `Stopped`, `Closed`, and any unfinished phase in a closed room | `Closed` | `CANCELED` |

### `GET /v1/ws`

| Status before upgrade | When |
|---|---|
| `401` | Not authenticated, or the token is already past its expiry; `user_inactive`: the user is no longer active |
| `403` | A foreign `Origin`; not in an agents group |
| `404` | No such room, or one the caller may not read: the same `no such room` |
| `429` | More than 10 connections for this person, or more than 20 people in this room (per replica) |
| `503` | The log is unavailable; `access_unverified`: the broker cannot confirm the caller's access through their GitHub link past the cache |

One JSON object per text frame.

| Direction | Frame | Fields |
|---|---|---|
| client → broker | `hello` | `roomId`, `afterSeq?` (clamped to the mark: the `sync` frame sets the baseline) or `tail?` (default: the last 500 events). Must be the first frame, else the socket closes `1008 hello first` |
| client → broker | `act` | `clientSeq`, `action`, `driverEpoch?` |
| client → broker | `ping` | Every 30 s |
| broker → client | `state` | `throughSeq`, `snapshot: {roomId, phase, driver, driverEpoch, dataClass, you, runs, queue, sealed, createdAt?, closedAt?}`. `createdAt` is when the room was created and `closedAt` when its log was sealed (absent while it runs): the dashboard links' `{created}` and `{ended}`. `runs` is `[{id, role, phase, unsandboxed}]`; `unsandboxed` is true for a run whose pod has no RuntimeClass. `queue` is the messages still queued for the next run, `[{ref, author, text}]` (redacted), read just after the mark: apply events past `throughSeq` over it. `sealed` is the log's seal at the mark (`phase` follows the Room and lags it). `approvals` is the pending approvals, `[{approvalId, runId, callId, class, action, expiresAt, seq}]`, read like `queue`: a card per approval, however far behind the tail its request is |
| broker → client | `sync` | `fromSeq`, `throughSeq`: the range that follows from the log |
| broker → client | `event` | One event envelope |
| broker → client | `ack` | `clientSeq`, then `seq` or `rejected`, and `result` for actions that return data |

Replay is lossless: the broker subscribes to the room's fan-out (the hub), reads the high-water
mark, pages the log up to it, then streams live events, dropping any at or below the mark. A gap in
live `seq` triggers a range read.

| Close code | Reason | Client should |
|---|---|---|
| `4001` | `reauth` | Reconnect: the connection reached `min(token expiry, 1 h)` |
| `1008` | `slow_consumer` | Reconnect with `afterSeq`: over 2 MiB was pending |
| `1008` | `hello first` | Send `hello` first, within 10 s |
| `1009` | — | Keep a frame under 32 KiB |
| `1007` | `failed to unmarshal JSON` | Send each frame as one JSON object |
| `1001` | `shutdown` | Reconnect: the replica is stopping |
| `1013` | `log_unavailable` | Reconnect with `afterSeq` after a backoff |
| `1008` | `no such room` | Stop: the caller may no longer read the room (room access, re-checked on every ping against the access cache, so within the TTL plus 30 s); a re-dial is refused `404` |
| `1013` | `access_unverified` | Reconnect after a backoff: the broker could not confirm the caller's access through their GitHub link past the cache |
| `1008` | `user_inactive` | Stop: the caller is no longer active (re-checked on every ping, admins included, so within the TTL plus 30 s); a re-dial is refused `401` |

The broker pings every 30 s; a peer that does not answer within 10 s is disconnected without a
close frame. So is a peer that does not take a frame within 10 s (`write_timeout`): reconnect with
`afterSeq`. So is a client that sends no `hello` within 10 s.

### Actions

| Action | Fields | Who (see [authorization]({{< relref "/docs/concepts/security.md#authorization" >}})) |
|---|---|---|
| `message` | `text`, `delivery: none \| queued \| steering`, `to?` | Collaborator and up; `steering` driver only |
| `steer_now` | `text` (at most 1 KiB) | Collaborator and up, from the web UI. Under a `system:` driver, delivers to the running agent at its next step without moving the driver token (at most 10 per run per person; past that, stays queued). Under a human driver or with no live run, queues and records a notice for the holder; ack `result` carries `{result: "delivered" \| "queued", runId?, holder?, reason?, ref}` |
| `team_comment` | `text` (at most 16 KiB) | Watcher and up, from the web UI or `maku` (refused from `/mcp`). Redacted before persistence, stored as `message{kind: "team_comment", delivery: "none", via, mentions?}`, strictly excluded from agent `room_read` and run briefs; extracted `@login` mentions (up to 10, excluding self-mentions) are recorded as unread inbox items |
| `remove_queued`, `promote_queued` | `ref` | The author or the driver; promote: driver |
| `interrupt` | — | Driver |
| `driver_request`, `driver_give`, `driver_take` | `to?`, `reason?` | Request: collaborator; give: driver, to a collaborator or better (from the Room's members; an `agents-admin` who is not a member takes instead) or the room's system holder; take: owner or `agents-admin`, with a reason of at most 256 bytes |
| `start_run` | `role` (`implementer`, `reviewer`, `triager`), `prUrl?` (reviewer only, a pull request of the room's repository), `egressProfiles?` (at most 8 names) | Driver, owner. A reviewer's task is its PR, else the one the latest agent handoff or review verdict names; any other role's is the fenced brief of the latest agent handoff and verdict, which consumes the queued messages it quotes. Recorded as `state_changed{run_requested}`, with the reviewer's `taskUrl`. Without a factory requester (`via: manifest`) the ack's `result` is the rendered `AgentRun` for the owner to apply. A replayed `clientSeq` acks the record without it; one retried after a failed record (`log_unavailable`) asks for the same run under the same idempotency key, so it never creates a second one ([integration]({{< relref "/docs/install/integration.md" >}})) |
| `invite` | `principal`, `memberRole`, `approver` | Owner. At most 20 members; never demotes the driver-token holder below collaborator (`bad_action`): the holder hands the token over first |
| `close` | `reason?` | Owner |
| `cancel` | `discard?` | Owner; the factory then needs the task's owner or a maintainer of its repository, with write on it. Forwarded with the caller's own token to [`POST /v1/tasks/{task}/cancellations`](#post-v1taskstaskcancellations) for the room's task (its id). The ack is accepted, or rejected with the factory's `not_maintainer`, `not_linked`, `not_running`, `unknown_task` or `human_only`; `factory_unavailable` without a `factoryURL` |
| `stop` | `discard?` | Room member (collaborator or owner; never a watcher) when `stop` is in `human.roomActs` (else `act_not_enabled`). Forwarded with the caller's own token to [`POST /v1/tasks/{task}/cancellations`](#post-v1taskstaskcancellations); the factory decides whether the caller is the task's owner or a maintainer with write |
| `answer` | `text` (one line) | Room member when `answer` is in `human.roomActs` (default on; else `act_not_enabled`). Forwarded with the caller's own token to [`POST /v1/tasks/{task}/answers`](#post-v1taskstaskstops-post-v1taskstaskretries-and-post-v1taskstaskanswers); the factory checks issue author or maintainer standing and returns `{result}` (`answered_restarted` or `answered`) |
| `retry` | `deeper?` | Room member when `retry` is in `human.roomActs` (default on; else `act_not_enabled`). Forwarded with the caller's own token to [`POST /v1/tasks/{task}/retries`](#post-v1taskstaskstops-post-v1taskstaskretries-and-post-v1taskstaskanswers); the factory checks standing (a maintainer, or the task's requester where `access.start` lets them start it; GitHub write either way) and returns `{result, workflow?, ceilingMicroUSD?}` |
| `split` | `decision: accept \| decline` | Room member when `split` is in `human.roomActs` (else `act_not_enabled`). Forwarded with the caller's own token to [`POST /v1/tasks/{task}/splits`](#post-v1taskstasksplits-and-post-v1taskstaskplans); the factory checks maintainer write standing, charges the approver on accept, and returns `{result}` (`split_accepted` or `split_declined`) |
| `plan` | `decision: approve \| revise \| split`, `note?` (one line, required on `revise`) | Room member when `plan` is in `human.roomActs` (else `act_not_enabled`). Forwarded with the caller's own token to [`POST /v1/tasks/{task}/plans`](#post-v1taskstasksplits-and-post-v1taskstaskplans); the factory checks issue author or maintainer standing and returns `{result}` (`plan_approved`, `plan_revised` or `plan_split`) |
| `decide` | `approvalId`, `decision: approved \| denied`, `reason?` (at most 1 KiB, redacted; the agent reads it) | Approver, owner, from the web UI. The first valid decision wins (`already_decided` for every later one, a supersede included). The deadline is checked on the database clock in the transaction that would record the decision: one past it closes the approval as `expired` and is refused `approval_expired`, whether or not the sweep has run, as is any decision on an expired approval. With `approvals.fourEyes`, nobody who prompted the run decides (`four_eyes`). A replayed `clientSeq` acks the stored decision |
| `fork` | `seq`, `note?` (at most 1 KiB, redacted), `role?`, `prUrl?`, `egressProfiles?` (as `start_run`'s), `approvals?: attended \| unattended` | Watcher and up; also from `maku`. A sealed room forks only for its owner or an `agents-admin` (`sealed`). A new room owned and driven by the forker, with the source's data class, repository and retention and none of its members. Its approvals ask by default: for the source's owners (owner, owner members, `agents-admin`) `attended`, with the source's `ttl`, `fourEyes` and every override but `allow`, so an unattended factory room does not make a human's own fork run unasked; `approvals: unattended` keeps the source's approvals as they are (an attended source stays attended; `bad_action` for any other value). Anyone else, whatever they ask, gets, class by class, the stricter of the source's and a new room's (`attended`), so an `unattended` or `allow` override never carries over to a watcher: events `1..seq` copied with their `seq`, then `state_changed{forked_from}`. The source's queue as it stood at `seq` comes along: each message queued by then and not yet promoted, removed or consumed by then is queued again in the fork (one consumed through `POST /v1/rooms/{id}/queue/consume` is dated by its `queued_consumed` record). With a `role`, the new room's first run, on `agent/<new room>` from the latest agent commit at or before `seq`, on the forker's token and budget. The ack's `seq` is the new room's `forked_from`; its `result` is `{roomId, run?, runError?}`: `run` is the `start_run` claim or `null`, `runError` its rejection. A failed run leaves the fork made. A prefix over 5,000 events or 32 MiB is `too_large`; a principal forks 3 times at once, then once a minute, per replica |

| `rejected` | Meaning |
|---|---|
| `not_permitted` | The caller's room role, flag or client does not allow it; or the factory refused the caller a run, such as a caller without `write` on the room's repository on GitHub ([factory]({{< relref "/docs/reference/config.md#who-may-start-work-on-a-repository" >}})) |
| `stale_epoch` | `driverEpoch` no longer matches: someone else holds the token now |
| `rate_limited` | Over 10 actions per second (burst 20), or over 3 forks at once then one a minute; per replica |
| `no_running_run` | Steering or interrupt with no run `Running` |
| `room_busy` | A run is already running; or a run was requested in the last 10 minutes and has not joined yet, and the broker does not know it ended (a claim not applied, or a factory run not seen yet). Two replicas answering a `start_run` in the same instant can both pass this check until the factory refuses a second pending run per room |
| `reviewer_needs_pr` | A reviewer's `start_run` with no `prUrl`, and no pull request of the room's repository in the latest agent handoff or review verdict. Human chat, queued text and tool output never choose it |
| `over_budget` | The factory refused the run: over the caller's budget |
| `factory_unavailable` | The run could not be requested: no requester, or the factory failed or answered no run id. Retry |
| `bad_action` | Malformed, or about another room; egress profiles on a run or fork of an `internal` room; a give to someone who cannot hold the token; a `clientSeq` this connection already used for an action of another type |
| `not_queued` | The queued message was already delivered or removed |
| `sealed` | The room's log is sealed; a fork of it by anyone but its owner or an `agents-admin` too. A queued message that reached the room's event limit is refused this way but stays in the log, unqueued: the transcript can show it as the room's last message |
| `conflict` | The Room changed under an `invite`: retry |
| `log_unavailable` | The log or the Room could not be read or written: retry |
| `too_large` | A fork's prefix over 5,000 events or 32 MiB: fork at an earlier `seq` |
| `already_decided` | Another approver decided first |
| `approval_expired` | The decision reached the broker after the approval's `expiresAt`; the approval closed as `expired` |
| `four_eyes` | The room requires an approver who did not prompt the turn |
| `access_unverified` | A digest-bound approval (a protected-path push), and GitHub could not say whether the approver writes to the room's repository: retry |
| `act_not_enabled` | The room act is not enabled on this broker (`human.roomActs`) |

A digest-bound approval, which holds a protected-path push for a maintainer, is decided on the
room page only by an approver who writes to the room's repository on GitHub, the standing the
Slack route's step 10 checks. Without it the decision is `not_permitted`.

The room acts `answer`, `retry`, `split`, `plan` and `stop` are gated by `human.roomActs` (default
`[answer, retry]`); an act outside the configured list is refused with `act_not_enabled`.

### Machine-sent text

Text that comes through `maku` or `POST /mcp`, a message's `text` and a fork's `note`, is
machine-sent (factory interfaces F8): a local agent can drive either on its human's token. The
broker sanitises it as the factory does an issue (hidden and control characters out, NFKC, fence
look-alikes, images and raw HTML defused), then stores it between two lines: `machine-sent via maku` from the CLI
(older stored messages keep `machine-sent via roomctl`), `machine-sent via mcp` from `POST /mcp`:

```text
⟦machine-sent via mcp: a client wrote this on a human's token⟧
use the v2 API
⟦end of machine-sent text⟧
```

The sanitiser maps the text's own `⟦` and `⟧` away, so no text forges either line. The limits hold
once wrapped: a message over 16 KiB is `too_large`, a note over 1 KiB `bad_action`. A message with
nothing readable left is `bad_action`. The web UI's text is stored as typed. The human who holds the
token stays the prompter for four-eyes.

### `POST /mcp`

An MCP server for a developer's local coding agent, through [`maku mcp`]({{< relref "/docs/reference/cli.md#the-mcp-server" >}}):
streamable HTTP on this listener (factory interfaces F2). It is off unless the broker's config sets
`human.mcp.enabled` ([integration]({{< relref "/docs/install/integration.md" >}})); off, `/mcp` is `404`. Every check of the table
above applies first. Then it takes tokens from the CLI's client (`human.roomctlClientIDFile`) only, so nothing here carries the
web UI's standing: any other token is `403 mcp_needs_maku`, counted in
`maku_rooms_rejected_actions_total`.

With `human.mcp.direct.enabled`, `/mcp` also accepts access tokens issued to `human.mcp.direct.clientIDFile`. Anonymous or invalid calls answer `401` with `WWW-Authenticate: Bearer resource_metadata="<public URL>/.well-known/oauth-protected-resource/mcp", scope="…"`. The two metadata routes answer `{resource, authorization_servers, scopes_supported, bearer_methods_supported: ["header"]}` without authentication. The direct path drops every forwarded identity header and trusts the bearer alone.

A direct-connection token approves nothing. Every merge, push, or spend approval route—including approval-memory grants, policy promotions and exceptions, chat and Slack decisions, and the room WebSocket decide act—answers `403 mcp_no_approval`, counted in `maku_rooms_rejected_actions_total{reason="mcp_no_approval"}`.

The broker lists `start`, `wait`, `answer`, `cancel`, `task`, `inbox`, `handoff`, and `project` first, then `rooms_list`, `room_tail` and `room_fork`, then `notes` and `steer`. `start` takes `{id, repository, workflow?}` and files through the same core as the web start after developer confirmation. `answer` and `cancel` similarly require the developer's answer. On 2026-07-28, an interim answer is `resultType: "input_required"` with `inputRequests`; the retry carries `inputResponses`.

`wait` takes `{task?, project?, timeout?}` (`task` and `project` are mutually exclusive; `project` watches up to 20 open visible rooms in that project, including teammates' tasks) and wakes on `needs_you`, `pr_opened`, `ended`, or `mentioned` (when a new unread `@mention` lands in any watched room). It returns a 2026-07-28 task handle when the client declares `io.modelcontextprotocol/tasks`, the 2025-11-25 `{task}` shape when passed a task parameter, or a bounded result within 50 seconds. Modern clients poll `tasks/get`; `tasks/cancel` stops following without cancelling the Maku task. A question answered through a form is recorded in the room with source `form`; text relayed by an agent is `relayed`.

`notes` takes `{room, action, ref?, text?}`: `list` the notes you queued for the next run, `edit` one
by `ref`, or `withdraw` it. `steer` takes `{task, text}` (at most 1,024 characters) and never
reaches the live run: it stores a draft for 10 minutes, readable only by the caller's principal, and
answers with the room page's composer link, `/r/<room>?steer=<draft>`, through URL-mode elicitation
when the client declares it. The page reads the draft once (`GET /api/rooms/{id}/steer-drafts/{draft}`),
and a person presses **Send** in **Guide agent** to send it (`DELETE …/steer-drafts/{draft}` marks it sent).
`maku_rooms_steer_links_total{outcome}` counts `drafted`, `opened`, `sent` and `expired`
([steer link drafts]({{< relref "/docs/reference/cli.md#steer-link-drafts" >}})).

It keeps no session: each `POST` holds one JSON-RPC message and gets its answer as JSON, so either
replica answers any request. No `GET` stream and no `DELETE` (`405`), no batch, a body of at most
512 KiB (`413`). A notification is `202`. Each person makes 10 requests a second, burst 20, per
replica; past it, `tools/call` answers with a `refused` block (`code: "rate_limited"`, `isError: true`) while non-tool methods return `-32603 rate_limited`. `tools/list` comes in one fixed order on every request:
`start`, `wait`, `answer`, `cancel`, `task`, `inbox`, `handoff`, `project`, then the other tools as listed below.

Everyday developer tools (`handoff`, `start`, `inbox`, `task`, `wait`, `answer`, `cancel`, `project`) return a
three-part block result: a developer-facing Markdown block (`content[0]` with `annotations.audience: ["user"]`, at most 1,200 characters), an optional one-sentence instruction for the agent (`content[1]` with `annotations.audience: ["assistant"]`), and `structuredContent`. Every block belongs to one of ten closed states (`question`, `plan_ready`, `started`, `running`, `needs_you`, `pr_opened`, `finished`, `unchanged`, `signed_out`, `refused`), and appends `Also waiting on you: N task(s)` when other tasks need the caller. On clients without form support, `start`, `answer` and `cancel` return an `unchanged` block carrying the exact terminal command (`maku start --plan <id>`, `maku answer <task> "<one line>"`, `maku cancel <task> [--discard]`). Sponsored callers (such as Slack) keep their existing structured and view responses.

It serves two generations of the protocol on the one route, decided per request:

| | Initialize-based | Per request |
|---|---|---|
| Revisions | `2025-06-18`, `2025-11-25` | `2026-07-28` |
| A request is one when | it carries no protocol version in `params._meta`, and no `MCP-Protocol-Version` header or one of these two | `params._meta["io.modelcontextprotocol/protocolVersion"]` names a version, or the header names any other |
| Opens with | `initialize` (any other asked revision gets the newest of the two) | nothing; `server/discover` answers the versions, the capabilities, the server's identity and its instructions |
| Methods | `initialize`, `ping`, `tools/list`, `tools/call`, `prompts/list`, `prompts/get`, `skills/list`, `skills/get`, `resources/list`, `resources/templates/list`, `resources/read`, `tasks/get`, `tasks/result`, `tasks/cancel`, `tasks/update` | `server/discover`, `tools/list`, `tools/call`, `prompts/list`, `prompts/get`, `skills/list`, `skills/get`, `resources/list`, `resources/templates/list`, `resources/read`, `tasks/get`, `tasks/cancel`, `tasks/update` |
| An unknown method | `-32601`, HTTP `200` | `-32601`, HTTP `404` (`initialize`, `ping` and the task methods included) |
| Results | as each method defines them | each carries `resultType`; `server/discover` and the lists also carry `ttlMs` (60000) and `cacheScope: "private"` |

A per-request request also carries `io.modelcontextprotocol/clientCapabilities` in `_meta` (without
it, or without the version: `-32602`, HTTP `400`) and mirrors its body in three headers:
`MCP-Protocol-Version` (the `_meta` version), `Mcp-Method` (the method) and, on `tools/call`,
`prompts/get` and `resources/read`, `Mcp-Name` (the name or URI, plain or as `=?base64?…?=`). A header that is missing or
disagrees with the body is `-32020`, HTTP `400`. A version `/mcp` does not serve is `-32022`, HTTP
`400`, with `data.supported` (the three revisions, newest first) and `data.requested`.

`room_tail` and `run_create` run as tasks on `2025-11-25` only.

| Tool | Standing | Arguments | Result |
|---|---|---|---|
| `handoff` | any member; a sponsored principal | `text` to begin with the broker planner (with `repository?`, `candidates?`, `context?`, `evidence?`), `issues` (1 to 20 locally compiled Default Spec slices, with `repository?`, `context?`, `newProject?`) for deterministic $0-LLM validation, or `id` with `answer` or `acceptRest: true` to continue; `project?` on the first call, to [file into a project](#filing-into-a-project); a sponsored principal's `on_behalf_of` and `ceiling` | `{apiVersion: "handoff/v1", id, text, question?, ready, workflow, budget}`: the plan as the text (to show as it is), the one question to ask with its recommendation, `ready` once no gap is left, the workflow the plan names and its budget in USD. The broker stores the plan under `id` for 24 hours, bound to the caller, and files nothing ([the planner](#the-planner-on-mcp)). With LLM planning off, `{text}` is refused `planning_unavailable` (a sponsored principal reads `Planning is not available here; file on GitHub.`) while `{issues}` still validates whenever the handoff store and catalogue are wired |
| `inbox` | any member; a sponsored principal, the rooms it watches | `since?` (RFC 3339 UTC instant, not in the future), `room?`, `repo?`, `project?` (a project, [named in one of three ways](#filing-into-a-project)), `scope?` (`"mine"` default or `"team"`) | The caller's needs across the rooms they may read (including unread Team `@mentions`), as `needs/v1`, as the text and as `structuredContent`: [`GET /api/needs`](#get-apineeds)'s `{apiVersion, scope?, items, teamItems?, cursor, access, unread?}`, item for item and in the same order. With `scope: "team"`, appends open actionable teammate needs under **Team needs you can unblock**. It decides nothing: each item's `action` is a link — a merge on GitHub, an approval on the room page. When `human.needs.enabled` is off, or nothing waits, the text is instead the table of the caller's own tasks (the rows of `GET /api/rooms` for issues they filed or labelled and pull requests they authored or review) and `items` is empty |
| `task` | a reader of the room; a sponsored principal, its own task's room | `task` (the 8-character room id), `since?` (`seq:N`, the `cursor` of the last call, or an RFC 3339 instant) | Where one task stands, as the text (Markdown) and as `structuredContent`, `task/v1`: `{apiVersion, room, url?, since?, text, cursor, author?, teamComments?, status, runs?, needsYou?, question?, items?, more?, canStart, canStartWhy?, untrusted: true}`. It is the room's [summary](#get-apiroomsidsummary) card (state, `By @login`, budget, the merge gate's decision once the pull request has been evaluated), what needs you, the scoper's `question` (`{text, recommended}`) when one is open, up to 3 newest read-only `team_comment` entries in `teamComments` (each clipped to 200 UTF-8 runes, inert-escaped, `via`-tagged, always under `untrusted: true`; omitted on restricted stubs), and the milestones since `since` (without one, the last 24 hours; at most 2,000 events scanned, `more > 0` says there is more to read). Pass `cursor` back as `since`: a cursor past the room's last event is clamped to it. `canStart` is true when `human.mcp.start` offers start for the task's repository (with a planner, one it serves: the factory catalog's repositories, narrowed by `human.intake.plan.repositories` when set) and the caller writes to it on GitHub; else `canStartWhy` is `repository_not_offered`, `access_unwired` (no `human.access` check wired), `sponsored` (a sponsored caller), `not_linked`, `no_write` (read only, or the GitHub App cannot see the repository) or `unverified` (the check or the catalog read failed). The broker logs a refused start once per caller and repository. A fork's copied events are not its own milestones. No MCP tool writes `team_comment` |
| `project` | any human member (sponsored principals receive `project_unknown`) | `project?` (8-character id, `owner/name#N` or umbrella issue URL; omit to list projects), `closed?` (boolean, include closed projects when listing) | Read-only project view. Without `project`, renders open visible projects and returns `{projects, access, untrusted: true}`. With `project`, resolves the selector and renders the project as its page does (progress, cost when `restricted == 0`, what needs the caller, the steps with why each issue stands where it does, and restricted/unserved/truncated counts) alongside `project/v1` fields without `groups` (`{...View, access, untrusted: true}`). Missing, unreadable or switched-off projects all answer `project_unknown` |
| `rooms_list` | any member | `repo?`, `project?`, `mine?`, `needsMe?`, `all?` | The rooms the caller may read as a Markdown overview table (with `By` author column) and `{rooms, access}` in `structuredContent` (including `author` and `following` on each row) |
| `room_tail` | a reader of the room | `room`, `cursor?` (`seq:N`), `kinds?` (at most 10 event types) | `{room, state, events: {untrusted: true, items}, cursor, more}`: at most 100 events and 256 KiB of payload past the first, at most 2,000 scanned for `kinds`; without a cursor, the last 50. Pass `cursor` back; `more` says the log held more when it was read |
| `room_fork` | as the `fork` action | `room`, `at`, `role?`, `prUrl?`, `egress?`, `note?` | `{room, url, run?, runError?}`. The note is machine-sent |
| `intent_classify` | **Retired (no-op):** no longer listed on `/mcp`; `human.chat.intents` logs a one-time deprecation warning at startup and never calls the model gateway ([`intent_classify`](#intent_classify-on-mcp)) | — | — |

`maku mcp --advanced` also lists `room_checkout` and `room_resume`, which it serves on the developer's machine; it changes nothing else in the broker's list.

The view tools (`inbox`, `task`) return their text as `content` and their JSON as `structuredContent`, with an `outputSchema`; the JSON is not repeated in the text. `run_create`'s and `room_tail`'s task results stay JSON text, as `tasks/result` returns them.

`prompts/list` and `prompts/get` serve three prompts, canned messages the client offers as slash commands: `handoff` (`what`), `task` (`task`) and `inbox`. A sponsored principal's list is empty. `handoff` tells the model to pass a short, concrete request word for word as `text` to `handoff` with zero local file reads, or — for an existing spec/design or cold multi-file feature — read the spec/repo, resolve blocking gaps, compile 1 to 20 Default Spec PR slices, in one repository or several, and submit them via `handoff({issues})`; then show the plan as it is, ask only the one question with its recommendation (offering "accept the rest" at every question), answer with `{id, answer}` or `{id, acceptRest: true}`, and call `start` when `ready` is true. The same short contract is in `initialize`'s server instructions, so a client that declares no prompts capability follows the identical loop. `task` is one call for where a task stands, or, with none named, `inbox` and then `task` for the first task that needs the developer, so a session starts from the task's text rather than from a search of the log and never claims a task exists before a tool shows it. `inbox` is one `inbox` call: when nothing needs the developer it says so in one line.

No tool approves, steers or stops, and none labels or starts factory work by itself: only the developer's answer to `start`'s form, which the broker offers where `handoff`'s re-validation says `canStart`, starts work; `answer` and `cancel` similarly require the developer's confirmation. The tools that write act through
the CLI's client (`human.roomctlClientIDFile`): the [actions](#actions)' rules, limits and rejections apply. Arguments are
strict: an unknown field is refused. Every string an agent wrote comes back under `untrusted: true`,
as the summary's notes do. Each call counts in
`maku_mcp_calls_total{server="human", tool, outcome}` ([metrics]({{< relref "/docs/reference/metrics.md" >}})).

**Refusals.** A developer's refused or failed call, on every tool above, is a `refused` block with
`isError: true`: `content[0]` (audience `user`) says what happened and what the developer can do,
`content[1]` (audience `assistant`) is one fixed sentence telling the agent what to do next, and
`structuredContent` is `{state: "refused", code}`. The block never carries the code, an argument
rule or another person's words; for the codes marked *detail* below, the refusal's own text (an
argument rule, or the repository the request named) follows the agent's sentence after `Detail:`.
A missing task and one the caller may not read are the same `task_not_found`. A sponsored principal
keeps the plain refusal text (`invalid_arguments: …`, `no such room`, `rejected: <reason>`), which
its adapter reads by code.

| `code` | When |
|---|---|
| `task_not_found` | The task, issue or pull request names no task the caller can read (`no such room`, `unknown_room`, `unknown_task`) |
| `task_ambiguous` | A reference matches more than one task; the block lists them, each with its id |
| `invalid_arguments` *(detail)* | An argument is missing, unknown or malformed; an act's `bad_action` or `reviewer_needs_pr`; a workflow pin the repository does not offer |
| `not_permitted` | The caller's standing does not allow it from MCP, such as an answer on a private repository's task; an act's `not_permitted`, `over_budget` or `four_eyes` |
| `invalid_answer`, `no_question` | An answer that is not one line; `answer` with no text on a task with no open question |
| `handoff_expired` | A handoff id that expired or is another person's |
| `planning_unavailable` | No planner, or start, is configured on this broker |
| `planning_off` | The planner's internal route is off and the repository is private |
| `planner_unavailable` | The planner is down or did not answer in time |
| `plan_changed`, `plan_invalid` *(detail)*, `secret_in_request` | The plan was superseded; a plan or draft breaks the contract; a draft holds what looks like a secret |
| `daily_limit`, `too_large` | The caller's plans for the day are used; a request or plan over a bound |
| `repository_mismatch` *(detail)*, `repository_elsewhere` *(detail)*, `not_watching` *(detail)*, `repository_not_allowed` *(detail)* | The plan files elsewhere than the session's repository; the request names a repository outside its candidates; one Maku does not serve; one outside the allowlist |
| `github_not_linked`, `no_write` *(detail)*, `not_maintainer`, `start_not_offered`, `access_off`, `access_unverified` | Start's and the planner's GitHub checks |
| `project_unknown`, `project_closed`, `project_other_owner`, `project_unavailable`, `projects_off`, `project_read_only` *(detail)* | [Filing into a project](#filing-into-a-project) refused |
| `task_ended`, `issue_changed`, `no_run`, `note_gone`, `act_off` | An act's `sealed`; `stale_epoch`, `conflict`, `already_decided` or `approval_expired`; `no_running_run`; `not_queued`; `act_not_enabled` |
| `rate_limited`, `unavailable` | Over the rate limit, or an act's `room_busy` or `steer_cap`; any failure that is not a refusal (a room read, the log, the factory) |
| `refused` *(detail)* | A refusal no entry above names |

**`room_tail` as a task** (MCP Tasks, F5). With `2025-11-25`, `initialize` declares
`tasks.requests.tools.call` and `room_tail` lists `execution.taskSupport: optional`. A `tools/call`
with `task: {ttl?}` returns a task that waits for the room's next events: `ttl` is the wait, 10 s to
15 min (default 5 min); without a cursor, it waits for the events after the room's last `seq` now.
The broker keeps no task: the id is an unsigned cursor naming the query and its creator, not a signed
token. The broker checks that the caller is the creator, and every read re-authorizes the caller as the
room's reader, on any replica, from the log.

| Method | Answers |
|---|---|
| `tasks/get` | `completed` once an event of the task's `kinds` follows its cursor, its room is `done`, `failed` or `stopped`, or the wait is over; `failed` when the room cannot be read, its `statusMessage` `Maku could not find that task.` and its result the `task_not_found` block (a sponsored principal's: `no such room`); else `working`, the room's state in `statusMessage`. `pollInterval` is 5 s |
| `tasks/result` | A terminal task's page, as `room_tail` returns it, with `_meta["io.modelcontextprotocol/related-task"]`. A `working` task is `-32600 task_working`: it does not block. A client polls `tasks/get` until the task is terminal |

Another person's task id, or a malformed one, is `-32602 no such task`. A room read that fails for
a while is `-32603`: poll again. There is no `tasks/list` or `tasks/cancel` (`-32601`), and no task
is `input_required`: that state belongs to [`run_create`](#sponsored-principals-on-mcp).


### The skill on `/mcp`

`/mcp` serves the [maku-handoff skill]({{< relref "/docs/reference/cli.md#the-maku-handoff-skill" >}}) through the
[skills extension](https://modelcontextprotocol.io/extensions/skills/overview) of MCP
(`io.modelcontextprotocol/skills`), so a coding agent that connected with no `maku` installed reads
the same guidance `maku setup` writes. The files are the ones embedded in the broker's binary, with
the broker's version in `metadata.maku-version`: the skill always matches the broker that runs its
tools.

| Method | Answers |
|---|---|
| `skills/list` | `{skills: [{uri, frontmatter, resources}]}`: one skill, `skill://maku-handoff/SKILL.md`, its front matter as written, and its whole manifest. Each manifest entry is `{uri, digest, size}`: `digest` is `sha256:` and 64 hexadecimal characters over the file's bytes, `size` their length. A `cursor` is `-32602`: there is one page |
| `skills/get` | `{skill}` for `uri: "skill://maku-handoff/SKILL.md"`, the same entry; any other URI is `-32602` |
| `resources/read` | `{contents: [{uri, mimeType, text}]}` (`text/markdown` for `.md`, `text/plain` for other UTF-8 files) for a URI of the manifest; any other URI is `-32602`. The bytes match the manifest's digest and size |
| `resources/list`, `resources/templates/list` | The manifest's files as ordinary resources; no template |

Every result carries `resultType: "complete"`, `ttlMs: 60000` and `cacheScope: "private"`, on both generations.

| Who asks | What is declared and served |
|---|---|
| A client on `2026-07-28` | `server/discover` declares `resources` and `extensions["io.modelcontextprotocol/skills"]` (no `directoryRead`), and carries the same `instructions` as `initialize` |
| A client on `2025-06-18` or `2025-11-25` | `initialize` declares both only when the request's `capabilities.extensions` names the extension; the methods answer either way, since `/mcp` keeps no session |
| A sponsored principal | Nothing is declared; the lists are empty and a read is `-32602`, as it has no prompt |

The same checks as the tools apply first: the token, its client, the group and the rate limit.


### The planner on `/mcp`

`handoff` is the governed planner (CD5, CD17, CD18, CD27): a sentence becomes
`plan/v2` through one bounded call to the model gateway ([`maku-gateway`]({{< relref "/docs/install/gateway.md#the-planner-and-the-classifier" >}})), the broker stores the plan under the
`id` it returns for 24 hours, and the plan's hash is the value every later door re-validates before
anything is filed. It is **on** only when the broker's config sets
`human.intake.plan.enabled`; off, `handoff` stays listed and answers the one fixed line
`Planning is not available here; file on GitHub.` as a tool error, as a Slack mention does, and
`run_create` is an unknown tool to a human token. `config.Load` refuses the switch unless it also has
`human.mcp.enabled` (the tool exists on this listener alone), `human.access` (the write check the
candidate set is drawn from) and `factoryURL` (the factory's catalog, which supplies both the
candidate repositories via [`GET /v1/catalogue`](#get-v1catalogue) and each repository's classes and
workflows; `human.intake.plan.repositories` is optional and narrows the factory's list when set,
logging a warning naming any entry the factory does not serve) — each named by its own error, so the
switch cannot land ahead of its parts. The broker in turn refuses to start with `ROOMS_GITHUB_APP_DIR` unset (no repository's
visibility can be read, so the guard would refuse every plan) or without an `Actor` redactor
(a plan's text is scanned for secrets, as an issue draft is).

| Part | Holds |
|---|---|
| Begin (`text`) | `text` (one sentence about what is wrong, required, at most 16 KiB); `repository?` and `candidates?` (owner/name, at most 20 candidates); `context?` (at most 4 KiB) and `evidence?` (at most 5 items of at most 280 characters, counted against the same 4 KiB); `on_behalf_of?` (`slack:<team>/<user>`) and `ceiling?` (USD, 0 or absent means the class's), both a sponsored principal's alone |
| Begin (`issues`) | Mutually exclusive with `text`, `id`, `answer`, `acceptRest`, `candidates`, and `evidence`. `issues`: 1 to 20 locally compiled Default Spec slices (`{title, body, repository?, dependsOn?, outcome?, workflow?}`, each combined `# title\n\nbody` ≤ 14 KiB, acyclic 1-based `dependsOn` of at most 4 earlier indices, or of any number of them in a project), plus optional `repository?`, `context?` (at most 4 KiB) and `newProject?` ([a handoff over several repositories](#several-repositories)). Validated deterministically (`CheckDraft`, `ApplyFloor`, redaction, live workflow catalogue) with zero broker LLM calls, zero `dailyPlans` spend, and full private-repository support. `POST /api/handoffs` accepts the same `issues` payload |
| Continue | `id` with either `answer` (at most 16 KiB, no clarification marker) or `acceptRest: true`; nothing else but a sponsored principal's `on_behalf_of` (which must match the one that began it) and `ceiling?`. An expired, unknown or another caller's id is `handoff_expired: start a new handoff` |
| Result | `{apiVersion: "handoff/v1", id, text, question?, ready, workflow, budget}`: the plan as text to show as it is, the first ranked gap as `question` (`{text, recommended}`), `ready` once no gap is left, the workflow it names and its budget in USD. The merge and the policy are not named: none exists before a pull request does. A template rather than the planner wrote the text when it says so (`human.intake.plan.fallback: composer`) |
| Re-validation | `start` (through `maku mcp`), `POST /api/handoffs/{id}/check`, and `run_create` have the broker re-validate the stored plan with the hash recomputed, and read `canStart`, the caller's `maintainer` flag, `wholePlans` (default `true`; set `human.intake.wholePlans: false` to restrict filing to issue #1), and the workflows the repository's catalogue offers. It files nothing, calls no model, spends no daily plan and writes no record. A `plan/v1` is answered `{status: "replanned", plan, hash, canStart: false}` with the same issues as `plan/v2` (see below). `POST /api/handoffs/{id}/start` files all slices in dependency order when `wholePlans` is true and populates `issues[]` alongside top-level issue #1 fields |

`plan/v2` is `{apiVersion: "plan/v2", rev, round, roundsLeft, planner: {model, surface, at}, repository,
repositoryEvidence, alternatives, newProject?, issues, budget: {ceilingUSD, source}, gaps, question, hash}`; each issue
is `{index, repository?, title, body, class, profile, roles, dependsOn, suggestion?}`, numbered 1..n in order, one to
twenty per plan (at most five from the planner), with `sanitize`'s Default Spec draft bounds (`## What is wrong` or `## Goal`, `## What it should be` or `## Requirements`, optional `## Scope` and `## Checklist`, `## Acceptance check`, optional `## Decisions`; combined `# title\n\nbody` ≤ 14 KiB). `profile` is material: `""` is the factory's choice, and
a pin is refused until pins ship. `suggestion` is display: `{profile, roles, merge: {outcome,
approveToMerge}, why}`, where `profile` is one the class offers (or `""`), `roles` are its template's,
`merge.outcome` is `auto`, `shadow`, `approval` or `maintainer` (computed by the broker from the class's
mode and `approveToMerge`, never the model's), and `why` is the model's line of at most 200 characters,
untrusted. The classes, their ceilings, the material `roles` (the floor profile's template, `[]` when the
floor sets none: triage chooses them) and the suggestion come from the plan repository's
[catalogue](#get-v1catalogueownername), read per caller and cached 60 s; a repository whose catalogue does not
answer plans from `human.intake.plan.classes`, with no suggestion.

**The upgrade.** `apiVersion` is material, so every hash changed at `plan/v2`. A `plan/v1` sent to
`run_create` (a Slack proposal posted before, a harness mid-loop) is checked against its
own hash and the requester's guard, then upgraded with no model call: the same issues, `profile: ""`,
the roles and ceiling of the plan repository's current classes, and the factory's-choice suggestion with
an empty `why`, under a new hash. The answer is `{status: "replanned", plan, hash}`; nothing is filed,
and the Slack App redraws the proposal with it. A class the repository no longer offers is
`invalid_class`. Each ranked gap is `{id, section, text, recommended: {answer, why}}`;
`question` is only its first gap for Slack, room views and older clients. `repositoryEvidence` (at most
5 items of at most 280 characters), `alternatives`, `planner`, `gaps`, `question`, `round` and
`roundsLeft` are display and untrusted; the hashed set is `{apiVersion, repository, budget, issues, newProject}`
(CD27), so `hash` — computed by the broker, never by a caller — is what a plan *is*.

**A continuation applies to the stored plan.** The caller sends `id` with an `answer` or `acceptRest: true`,
never a plan: the broker reads the stored plan, recomputes its hash, and permits only replacement of
existing markers with non-empty answers and the appended Decision/Assumption records for those gap IDs.
Repository, budget, issue order, classes, roles and dependencies cannot change. With a gap pending,
`answer` settles the first one; `acceptRest` settles every remaining one with its recommendation, with
no model call; with none pending, `answer` is added to the context and the plan is made again. The
result carries the plan with the remaining gaps recomputed and the stored plan's **new hash**, which the
caller never sees or edits.

**A handoff asks at most one question.** Of a new plan's gaps the broker keeps one: the repository,
when several candidates are left and nothing in the request grounds one (a named `owner/name`, or a
quoted path such as `docs/x.md` that only some served repositories hold, looked up through the factory
App), with the planner's pick as the recommendation; else the highest-ranked gap that is not a
template one. Template gaps, the acceptance check and the observable behaviour, are never asked: every
gap not kept is assumed with its recommendation as an `A` record, and an acceptance check the request
states (`done when …`, `Acceptance: …`) replaces the template's default. Every answer is kept in the
handoff's context as an `Answered:` line, so each later re-plan of the id sends the planner what was
settled, and a re-plan after an answer asks nothing: what it would re-open is assumed. An answer to the
repository question, or one that names another repository or a path only another holds, re-plans from
the request rather than revising the stored plan.

Intermediate composition and `intake.Check` tolerate clarification markers. A final plan — the one
`start` and `run_create` re-validate, as factory task creation, hardening issue output and proposal
publishing do — has no gaps or unresolved markers. An optional `## Decisions` section
follows `## Acceptance check`; its one-line records use `D1 [g1]: <choice>, because <reason>` and
`A2 [g2]: assumed <answer>, because <why>`. IDs ascend and are unique within one issue but need not be
contiguous. A post-filing scoper record omits the gap reference.

**What the model decides, and what it does not.** The reply names the class and drafts the issues;
roles, the ceiling and the hash are the config's and the broker's. A reply naming a role or a budget
has it dropped and logged, a class the config does not define is refused (`invalid_class`), and a
repository outside the candidate set refuses the plan whole (`repository_not_in_candidates`) without
being named back. The candidate set is `human.intake.plan.repositories` ∩ what was asked ∩ what the
requester may write ∩ what GitHub reports **public**: a private repository is refused
(`private_repository_unsupported`) before any call, and a repository GitHub cannot answer for is
`repository_unverified`, never planned on. Visibility is read once per repository and cached for
`human.access`'s TTL, the same window a revoked permission lapses in.

Each refusal is a tool error whose text starts with one reason of a closed list:

| Reason | One line |
|---|---|
| `private_repository_unsupported` | the planner's internal route is not configured, and this repository is not public; configure `human.intake.plan.internal` to plan private repositories, or file the issue on GitHub |
| `repository_not_allowed` | no repository the allowlist serves and you may write in matches this request; name one of the repositories listed |
| `repository_not_served_here` | the request names a repository outside the candidate set, checked before any model call: `<repo> isn't served here (served: …); ask your platform team to serve it: they run maku repo add with its owner/name`. Names are `owner/name`, a github.com URL, or a bare name of a repository the broker knows, in the text or the context. A served repository named in passing, beside a candidate the request names or quotes a path from, is ignored rather than refused |
| `repository_served_elsewhere` | the request names, with nothing anchoring it here, a repository the factory serves but that is not a candidate of this request; refused the same way: `<repo> is served, but not from here (here: …); hand it off from that repository, or name it as the target` |
| `no_write` | you cannot write to this repository; ask for one you may write in, or show the draft to someone who can file it |
| `invalid_draft` | the draft fails the Default Spec rules (`<area>: <what changes>`, required headings `(## What is wrong | ## Goal)`, `(## What it should be | ## Requirements)`, `## Acceptance check` and optional `## Scope`, `## Checklist`, `## Decisions` in order with no duplicates, combined `# title\n\nbody` ≤ 14 KiB) |
| `unresolved_marker` | a final plan still has a ranked gap or a live/malformed clarification marker; answer it with `handoff` |
| `invalid_decisions` | the optional Decisions section has malformed, duplicate or descending records |
| `planner_invalid` | the plan is not the shape the contract asks for (`<field>: <value>, the bound is …`); ask again |
| `planner_unavailable` | the plan service is unavailable; try again later. The answer stays generic: the broker's `intake plan` log line carries the cause as `cause=` (never the key) |
| `planner_timeout` | the plan service did not answer inside its deadline; try again |
| `plan_changed` | the plan was superseded; the newer one is the one to confirm |
| `repository_unverified` | GitHub could not confirm this repository, so the planner will not guess; try again later |
| `repository_not_in_candidates` | the plan names a repository outside the ones this request may use; name one of them |
| `invalid_class` | the class is not one this broker's config defines; name one of the classes it serves |
| `not_linked` | your account is not linked to GitHub, so the broker cannot tell what you may write; link it first |
| `daily_plans_reached` | you have used today's plans; the cap resets at 00:00 UTC |
| `plan_too_large` | the plan is longer than a bound the contract sets; nothing was truncated |

A request that states the wrong value and the right one, as "<doc> says X, but <source> sets Y" or
"… but it should be Y", asks nothing about them: a question about which value is right or which
source is authoritative is assumed from Y or `<source>` with an `A<n>` record, no scope question is
added, and an acceptance check with no concrete line becomes "The page states Y." A request with
no contrast, or whose "but" clause holds only a verdict ("but it is wrong"), still gets its question.

Before a draft is checked, the broker mends a title that is off the template only in form: it trims
it, joins its lines, strips markdown emphasis and wrapping quotes, and prefixes a missing `<area>:`
(`docs` for a docs class, else the first segment of the first path the body names, else `chore`).
A draft still refused `invalid_draft` or `planner_invalid` is sent back to the planner once, with the
refusal, inside the same deadline; the retry counts as `maku_intake_plan_total{outcome="retried"}`
and spends no daily slot.

The daily cap is `human.intake.plan.dailyPlans` per **effective requester** — a human's GitHub login,
a Slack user's `slack:<team>/<user>` — per UTC day, counted on this replica. The initial `{text}` plan and every
continuation that answers a gap or adds context spend one daily slot, including the one that reaches the
round cap; `{issues}` draft submissions, `acceptRest`, and the re-validation `start` makes spend none. `human.intake.plan.maxRounds`
(default 10) separately bounds clarification rounds in one intake. Below it, a continuation makes one
model call. On the cap-reaching one, the broker accepts all remaining recommendations as `A<n> [g<n>]`
records and returns a final plan without another model call. The two caps are therefore independent:
`maxRounds` ends one conversation, while `dailyPlans` bounds total attempts across conversations.

`handoff` files and approves nothing: the plan is shown, and `start` (or the Slack confirm) has the
broker re-validate the stored plan first. It counts in
`maku_mcp_calls_total{server="human", tool, outcome}`, and the planner's model calls also feed
`maku_intake_plan_total`, `maku_intake_plan_seconds` and `maku_intake_plan_tokens`.

**For the operator:** the planner's model call is the only place the broker reaches a model; it sends
public text only, refuses a private repository before the call, and logs the hash, never the text.
`human.intake.plan.reasoningEffort` (`low`, `medium` or `high`; unset by default, which sends
nothing) is sent as the call's `reasoning_effort`, and any other value fails startup. Set it for a
model that always reasons: `glm-5.3` behind `tier-frontier` spends the whole 20 s deadline
reasoning at its default, and answers in about 4 s at `low`. Whether a value is accepted is the
provider's: Z.ai names `low` and `high` for `glm-5.3`, not `medium`.

### Filing into a project

`handoff` takes `project` on its first call, beside `text` or `issues`: the
[project]({{< relref "/docs/concepts/projects.md" >}}) the planned issues are filed under. A
project is named in one of three ways, at most 512 characters:

| Spelling | Example |
|---|---|
| Its id | `k3f7a2qz` |
| Its umbrella issue | `acme/platform#412` |
| That issue's URL | `https://github.com/acme/platform/issues/412` |

`rooms_list` and `inbox` take `project` in the same three spellings, and so does `?project=` on
[`GET /api/rooms`](#8080--human-api) and [`GET /api/needs`](#get-apineeds). There, a project that is unknown
or that the caller may not see lists nothing, with no error.

On `handoff` the broker resolves the project before it plans or stores anything, and again at each
check and each start. It must be an open project the caller may see, the caller must have write
access on GitHub to the umbrella issue's repository (seeing a project asks for read alone, and an
admin gets no shortcut), and once the plan names a repository, that repository must have the
umbrella's GitHub owner. A continuation (`id` with
`answer` or `acceptRest`) takes no `project`: the handoff keeps the one it began with. The
handoff's result, `POST /api/handoffs/{id}/check` and `handoff_check` carry
`project: {id, title, url, repository, issue}`; `title` is GitHub's text.

| Reason | HTTP on `/api/handoffs` | One line |
|---|---|---|
| `project_unknown` | `404` | there is no such project, or the caller may not see it. One answer for both, and for a sponsored principal, which sees no project, and for a broker with `human.projects.enabled` off |
| `project_closed` | `409` | the umbrella issue is closed; reopen it on GitHub, or hand off without `project` |
| `project_read_only` | `403` | the caller sees the project and cannot add to it: `you need write access to <umbrella repository>` |
| `project_other_owner` | `400` | the plan's repository has another GitHub owner than the umbrella's |
| `projects_off` | `409` | `newProject`, where the factory has no `projects.label`, `human.projects.enabled` is off, or `human.intake.wholePlans` is `false` |
| `project_unavailable` | `503` | projects cannot be read or linked right now, or the caller carries no token of their own to pass to the factory (`human.mode: local`) |
| `invalid_arguments` | `400` | `project` is none of the three spellings |

Filing and linking are two steps, and the second never undoes the first. Each filed issue's
result carries `link`:

| `link` | Means |
|---|---|
| `linked` | the issue is a sub-issue of the umbrella issue |
| `project_link_failed` | the issue is filed, and is not linked: GitHub or the factory refused, or the issue already has a parent. Add it under the umbrella issue by hand |

`link` is absent when the handoff has no project. It is on
`POST /api/handoffs/{id}/start`'s answer (beside `project`, and on each entry of `issues`) and on
`maku mcp`'s `start` result in the same places. Only an issue that the developer's own `gh` filed can be
`project_link_failed`: the broker [links before it starts](#several-repositories).

`POST /api/handoffs/{id}/links` links issues that the developer's own `gh` filed. Its body is
`{"issues": [n, ...]}`, 1 to 5 distinct issue numbers of the handoff's repository; the project and
the repository are the stored handoff's, never the request's. It answers
`{project, repository, issues: [{issue, link}]}`, and the refusals above. `maku start` and
`maku mcp` call it after they file; on `/mcp` it is `handoff_link {id, issues}`, which
`tools/list` does not list and `maku mcp` refuses when a model calls it directly.

The broker asks the factory for each link with the caller's own token. The factory reads the
project again, and links only for a caller who can write the umbrella's repository and the
issue's.

#### A handoff over several repositories {#several-repositories}

Each of `issues` may name its `repository`; without one it is filed in the handoff's own. Issues of
several repositories go into one project: `project`, or `newProject: {title, body}` for a project that
does not exist yet, whose umbrella issue is filed in the handoff's own repository. `title` is one line of
at most 256 characters, and the two together are at most 14 KiB. The repositories share one GitHub owner,
Maku serves each of them, and the caller has write access to each. A refusal names the issue it is about,
such as `no_write: issue 3: you cannot write to acme/web`.

The plan keeps `issues[].repository`, absent on an issue of its own repository, and `newProject: {title,
body}`. Each issue takes its class, its roles and its ceiling from its own repository's catalogue.

A start of a plan in a project, new or not, works in this order: the new project's umbrella issue, the
issues, their links, and last the [project's Start](#post-v1projects), which the factory records with who
pressed it, the issues and what they may cost together as their amount. It covers the repositories where
the caller may start tasks. The issues of another repository are filed and linked, and wait until someone
who may starts them from the project's page. The links are GitHub's own: each
issue becomes a sub-issue of the umbrella issue, and is marked as blocked by the issues it depends on. Its
text carries no marker of that order, so you can change the order on GitHub. Each start looks at what
exists and adds the rest. An issue that the developer's own `gh` filed is linked, and not started.

One request files for about 3 seconds, or 15 on `/mcp`. When more is left, the answer carries `more: true`,
`text` (`2 of 4 filed`) and the issues filed so far: send the same request again. `start` on `/mcp` tells the
agent to, and asks the developer nothing a second time.

| Reason | HTTP on `/api/handoffs` | One line |
|---|---|---|
| `edited_issue` | `409` | someone changed an issue on GitHub after it was filed, and before it was started. Nothing is started: read it, then start the project from its page |
| `plan_changed` | `409` | the amount or the plan is no longer the one that was approved: check it again |
| `project_changed`, `project_closed`, `project_full`, `project_paused`, `projects_full`, `may_not_start`, `private_code_unacknowledged`, `meter_unpriced` | the [factory's](#post-v1projects) | every issue is filed, and the factory started none. The message says what to do |

#### A plan before it runs {#plan-approval}

`POST /api/handoffs/{id}/check` of a plan in a project carries `approval`, which is the project's page before it
runs. The broker writes the steps, the amounts and the words, so the web page, `maku start` and the coding
agent say the same.

| Field | Meaning |
|---|---|
| `project` | `{id?, title, body?, repository, url?, issue?}`: `id` once the project exists, `body` when the plan makes it |
| `steps` | `[{number, releases?, issues}]`. An issue is `{index, repository, title, workflow, microUSD, outcome?, waits?, filed?}`; its text is in the check's own `issues`, by `index` |
| `repositories` | `[{repository, canStart, canStartWhy?, starters?, workflows?}]`: where the caller may start tasks, who may when they may not, and the workflows they may give an issue, each with its amount |
| `issues`, `microUSD` | What Start starts, and the most that may cost |
| `does`, `label` | What Start does, a sentence each, and the button's words. Without `label` there is nothing to press |
| `started` | Nothing of it is left for the caller to start |

- **One issue.** `{"issue": 3, "workflow": "careful"}` or `{"issue": 3, "outcome": "plan-first"}` changes that issue and
  answers the whole plan again, with its new amount. `"workflow": ""` is its repository's default. Without `issue`, every
  issue changes. Nothing changes once an issue is filed.
- **`?projects=1`** says that the caller understands such a plan. Without it the answer is `409 update_maku`: an older
  `maku` would file every issue in one repository.
- **Prices.** A factory without `meter.prices` counts no amount: a plan that makes a project or covers several
  repositories is refused there with `503 meter_unpriced`.
- A plan into a paused project is `409 project_paused`.

### A plan is filed once {#filed-once}

The broker keeps which issues of a handoff are filed, for as long as the handoff itself.
`POST /api/handoffs/{id}/check` lists them as `filed: [{index, repository, issue, url, toStart}]`
(`repository` when it is not the plan's own; `toStart` when its start is still to come), and
`POST /api/handoffs/{id}/start` files only the others, whoever filed the first ones. Pressed again on a
plan that is filed, it files nothing and answers with the same issues. A handoff with a filed issue no
longer changes: an answer, another workflow or another outcome is refused.

| Reason | HTTP on `/api/handoffs` | One line |
|---|---|---|
| `start_failed` | `503` | GitHub did not take an issue or a link, or the factory did not answer. The message says what is done; start again for the rest |
| `start_running` | `409` | another start is filing this plan now |
| `start_unrecorded` | `503` | an issue is filed, and Maku could not record it or its start. The message says what to do |
| `plan_filed` | `409` | the plan has a filed issue: send a new one to change it |

`POST /api/handoffs/{id}/filed` with `{"slice": n, "issue": n}` records the issue that the developer's own
`gh` filed for one slice, and answers the `filed` list. `maku start` sends it after each issue. It starts
nothing: the factory starts a task only from a maintainer's label, or from a start that the broker filed.

### Sponsored principals on `/mcp`

A sponsored principal (a machine client at your identity provider, declared in the broker's
`human.mcp.sponsored` and the factory's `api.sponsored`, [factory]({{< relref "/docs/reference/sponsored-principals.md" >}}))
reaches `/mcp` with its own client-credentials token, whose audience must hold the install's
audience (`human.audience` or `human.audienceFile`; [preset: ZITADEL]({{< relref "/docs/install/identity.md#the-presets" >}}): the project, `human.projectIDFile`). Nothing
else serves it: every other route refuses it, and it never reaches `/v1/runs`. It sees `run_create`,
`handoff`, `task`, `inbox` and `room_tail`, plus the link tools to `human.chat.providers.slack.principal`; every other tool, `room_fork` among them, is an unknown tool to it.
It reads a room only as one of its `watcher` members, which the factory adds when it creates its task's
room, with no GitHub check.

**A chat provider's principal and private rooms.** While the provider's `allowPrivateRepos` is
`false` (Lock 3), `task`, `inbox` and `room_tail` answer a room that is not `public` as a stub:
`{room, restricted: true, url}` (`task` adds its `apiVersion`; `inbox` lists stubs under `restricted`
in place of the room's items), and the text says the task is on a private repository, with the room
page's link. No title, repository, summary or log reaches the chat platform. With
`allowPrivateRepos: true`, or for a principal that is no chat provider's, the answer is unchanged.

**Filing on a signed chat provider.** On a provider with `transport: events`, `run_create` with an
`on_behalf_of` from that provider's principal (the `handoff` form included) is refused
`proof_required`: the unproofed tool would file for anyone the adapter names. That filing goes through
[`POST /api/chat/tasks`](#post-apichattasks).

`inbox` is its room-scoped read (CD28): the room's needs, not a login's, so the merge it cannot
perform is listed with a link to the pull request and no field that could carry a decision — the schema
takes `since`, `room` and `repo` only, and refuses anything else. It is served whatever `human.needs.enabled`
says. `task` reads one of its watched rooms; its `canStart` is always false.

| Tool | Arguments | Result |
|---|---|---|
| `run_create` | `repo`, `text`, `max_cost` (USD, above 0), all required, except that a chat provider's principal may leave out `max_cost`: its filing then takes the DM ceiling, `min(workflow ceiling, principal maxCostUSD)` from the factory's catalogue (bounded by a plan's own ceiling); `dataClass?` (`public` or `internal`, accepted and never read: the class is derived from the repository's visibility, an unread visibility refusing); `title?` (files the issue, held to the issue template: `<area>: <what is wrong>`, then the three headings in order), `on_behalf_of?` (`chat:<provider>:<workspace>/<user>`, or its legacy alias `slack:<team>/<user>`), `ref?`, `idempotency_key?` (at most 128 characters; default a hash of the arguments, so a retried call makes one task); `plan?` (the `plan/v2` the task was confirmed from) with `plan_hash?` (the `sha256:` value the broker answered beside it) — both, or neither; or `handoff` (the id `handoff` answered, with `on_behalf_of`), instead of `plan`, `title` and `text` (below). A planned task carries the plan issue's `class` and suggested profile to the factory (`POST /v1/tasks` `class`, `suggested`); the call names neither | `{task, room, issue, duplicate, url, sponsor?}`: the factory's answer, the room's page, and the GitHub login that sponsors a new task. A `plan/v1` is answered `{status: "replanned", plan, hash, canStart: false}` and files nothing |
| `chat_link_code`, `slack_link_code` | `chat_link_code`: `provider`, `workspace`, `user`, `handle?`, `name?`; `slack_link_code`: `team`, `user`, `handle?`, `name?` (display only). Listed only to a chat provider's sponsored principal; provider and workspace must match the caller's own (`not_permitted` / `wrong_team`) | `{url, expiresAt}`: `<publicURL>/link/chat/<provider>?code=<code>` (`/link/slack?code=<code>` for Slack), single use, 10 minutes; it replaces the user's earlier code. `too_many_codes` past 1000 waiting ([Slack self-serve link]({{< relref "/docs/reference/slack.md#self-serve-link" >}})) |
| `chat_unlink`, `slack_unlink` | `chat_unlink`: `provider`, `workspace`, `user`; `slack_unlink`: `team`, `user`. Scoped to the caller's own provider and workspace | `{unlinked}`: whether the chat user had a self-serve link |

Unknown fields are refused: class, tier, template, auto-merge and egress are never the caller's.
The text passes the broker's redactor, then [`POST /v1/tasks`](#post-v1tasks) with the caller's
own token, which the factory verifies again. A factory refusal comes back as a tool error,
`rejected: <reason>`.

A call that carries a plan is held to it before any of that, and anything it disagrees with files
nothing: the broker recomputes the [hash](#the-planner-on-mcp) over the plan (`plan_changed` when it
does not match `plan_hash`, so a plan edited after it was shown is never filed), refuses a plan that
does not carry exactly one issue (`invalid_arguments`: Slack files one issue per call, CD19),
`plan_changed` unless `repo`, `title` and `text` are the plan's own repository, title and body, and
`invalid_arguments` for a `max_cost` above the plan's ceiling. It then re-validates the plan through
the same final checks `handoff` applies — the Slack user's GitHub write access, the allowlist, the class
table, valid Decisions and no gaps or clarification markers — so a plan this broker cannot hold is
refused here rather than filed and left to the factory to refuse. `on_behalf_of` is required with a
plan: the plan is re-validated for the Slack user it was made for, never for the App's own identity.

`handoff` names the same plan without carrying it: the id `handoff` answered replaces `plan`, `title`
and `text`, and a call that sends any of them beside it is `invalid_arguments`. The broker re-validates
the stored plan for the Slack user `on_behalf_of` names (required), files its one issue, and refuses an
expired, unknown or another principal's id as `handoff_expired`. `plan_hash` may pin the hash the plan
was shown with (`plan_changed` when the stored plan has moved on), and `repo`, when given, must be the
plan's. A call with no plan and no `handoff` is the tool it always was; a titled draft still has to
pass the issue template's final validation.

**`run_create` as a task.** With `2025-11-25`, `run_create` lists `execution.taskSupport: optional`.
A `tools/call` with `task: {ttl?}` creates the factory task and returns an MCP task whose id is
`run.` plus a base64url JSON `{v, by, room, created, ttl}`: stateless like `tail.`, bound to its
creator. `ttl` defaults to 24 h, at most 72 h. `tasks/get` maps the room's coarse state:

| Room state | Task status |
|---|---|
| `queued`, `running` | `working` |
| `waiting_for_human` | `input_required`, `statusMessage` naming the room page; `tasks/result` returns the summary and never asks the caller anything: approvals stay on the web page |
| `done` | `completed` |
| `failed` | `failed` |
| `stopped` | `cancelled` |

Triage makes the room, so a task whose room does not exist yet is `working` for a 2-minute grace
from its creation, then `failed` (`no such room`). A slow triage can flip a `failed` task back to
`working` once the room appears: poll `tasks/get` until `completed` or `cancelled`, and treat
`failed` as provisional until the grace is well past.

### `intent_classify` on `/mcp`

> **Retired:** Tier-1 LLM reply classification is retired. Filed Slack threads stay silent unless
> `@maku` is mentioned or a button/modal is submitted, and non-`@maku` replies mirror to **Team**
> when enabled ([Slack]({{< relref "/docs/reference/slack.md#understanding-a-reply" >}})).

The broker no longer lists `intent_classify` in `/mcp` `tools/list`, and calling it answers
`unknown tool: intent_classify`. A configuration that still sets `human.chat.intents`
is accepted with a one-time startup deprecation warning and makes no model gateway call.

### `POST /api/chat/tasks`

Served beside the other `/api/chat/*` action routes when a chat provider is enabled. It files a
confirmed `handoff` plan from the user's Confirm click (`confirm:task`), as the provider's sponsored
principal alone. Body: the chat action envelope (`application/json`, at most 2 MiB, unknown fields
refused) with `provider`, `transport`, `handoff` and `planHash`, and no `room`, `text`, `approval` or
`branch`. Under `transport: events` it carries `proof: {headers, rawBodyBase64}`, Slack's signed
interactive payload as Slack posted it; under `transport: socket`, the identity envelope (`workspace`,
`user`, `channel`, `thread`, `action`, `value`).

Under a signed transport the broker verifies the signature and the replay fence first
(`invalid_signature`, `stale_timestamp`, `replay_detected`: a signed click is single-use), then:

1. **The action.** The verified `action_id` must be `confirm:task` (`403 action_mismatch`).
2. **The target.** The signed button `value` must name the request's `handoff` and `planHash`
   (`403 target_mismatch`), and its `by` must be the verified user (`403 not_requester`); a card older
   than `confirmTTL` is `409 confirm_expired`.
3. **The clicker.** The verified user must be linked (`not_linked`). A thread may already host other
   rooms: a plan's secondary rooms are followed in the thread they were asked for.
4. **The plan.** The handoff must be the clicker's own and live (`handoff_expired`), and the card's
   `maku_text` section (`plain_text`, Slack's `&amp;`, `&lt;`, `&gt;` undone) must read
   `<repository>: <stored plan title>` (`400 text_hash_mismatch`).
5. **The filing.** The broker files the plan it stored, exactly as `run_create {handoff}` does: no
   title or text comes from the request, the stored plan's hash must be `planHash` (`plan_changed`),
   and the private-repository locks and the DM ceiling apply. A factory refusal answers its reason.
6. **The thread.** The broker binds every room the filing made to the verified channel and thread
   itself, the verified user as author and filer: a `wholePlans` plan's rooms 2..N are bound and
   attributed like its first. A room already bound to another thread keeps its binding, and the task
   is filed either way.

Answer: `{"result": "filed", task, room, issue, url, duplicate?, issues}`, where `room` is the first
task's and `issues` lists every filed task in plan order as `{task, room, issue, repository, url,
duplicate?}` (one entry for a one-issue plan), or `{"result": <code>}` with `200`
for a closed refusal, the statuses above, `429 rate_limited` and `503 unavailable`. Every answer counts
once in `maku_rooms_chat_proof_total`.

### `POST /api/chat/decisions`, `/stops`, `/retries` and `/answers`

Served beside [`POST /api/chat/tasks`](#post-apichattasks) when a chat provider is enabled. Each takes the chat action envelope of `POST /api/chat/tasks` (`provider`, `transport`, `room`, plus `approval` and `branch` on `/decisions` or `text` on `/answers`, and `proof` under `events` or the identity envelope under `socket`) and runs the same proof pipeline first (signature, ±5 min timestamp, single-use `chat_replay_fence`, workspace match, action/route match, target binding, thread binding, redaction).

| Route | Action ids | Extra fields | Bound text (`maku_text`, events only) |
|---|---|---|---|
| `/decisions` | `decide:approve`, `decide:deny` (never `confirm:decide`) | `approval`, `branch` | `Push to <repository> <branch>, bundle <first 12 of digest>` (derived by the broker from the approval) |
| `/stops` | `confirm:stop` | none | fixed line |
| `/retries` | `confirm:retry`, `confirm:retry_deeper` | none | fixed line |
| `/answers` | `confirm:answer` | `text` (1–2 048 bytes (2 KiB), valid UTF-8, `th` required) | the answer text |

- **Socket Mode `forge.push` fail-closed:** under `transport: socket`, `POST /api/chat/decisions` returns `403 unsigned_decisions_disabled` unless `human.chat.providers.<name>.allowUnsignedDecisions: true` is set (which raises `chat_unsigned_deputy` on `GET /api/install`). A `transport: socket` request against a configured `events` provider, or vice versa, is always refused `403 proof_required`.
- **Requester and card TTL:** `/stops`, `/retries` and `/answers` check signed button `by == user` (`403 not_requester`) and signed `message.ts` age ≤ `confirmTTL` (`409 confirm_expired`). `/decisions` carries neither `by` nor card TTL: any approver/maintainer with standing may decide until the approval's own expiry.
- **Shared core and proof recording:** once verified, `/decisions` enforces `forge.push` only, `chat_links` → active GitHub login, Room CR approver/owner + repository write, branch + bundle `digest` binding, and four-eyes (including steerers and amenders), recording `proof: "signed" | "unsigned"` on `approval_decided`. `/stops`, `/retries` and `/answers` forward `onBehalfOf: chat:<provider>:<workspace>/<user>` and `proof` to the factory's task routes (where `/stops` and `/retries` admit repository maintainers or the task's requester where `access.start` allows them to start, with write access).
- **Rate limit & metrics:** 10 requests a minute (burst 5) per `(provider, workspace, user)` per replica (`429 rate_limited`). Every request counts once in `maku_rooms_chat_proof_total` and `maku_rooms_chat_actions_total{action}` (`decide`, `stop`, `retry`, `answer`).

Once the proof holds, `/decisions` answers one closed code, `{"result": "approved"}`, never a sentence. Every
refusal below is a `200`, so the adapter never retries one:

| `result` | Meaning |
|---|---|
| `approved`, `denied` | The decision was recorded on this request |
| `already_decided` | Someone, or this same click replayed, closed it first; nothing was appended |
| `approval_expired` | The deadline had passed; the click closed it `expired` if it was still pending |
| `not_linked` | The clicker has no `chat_links` row, or the account has no GitHub identity |
| `link_unverified` | The link records or GitHub could not be asked; it fails closed, with no detail |
| `not_permitted` | Not an approver or owner in this room, or the room is admins-only |
| `repository_permission` | The resolved login cannot write the room's repository |
| `four_eyes` | This human prompted the run (or the room), and the room sets four eyes |
| `binding_mismatch` | The branch is not the run's branch, or the approval binds none |
| `not_supported` | The class is not `forge.push` |
| `not_found` | No such approval in the room log |
| `sealed` | The room is sealed |

`503 unavailable` means the store, the room or the log could not be read: retry. The Room CR alone
decides standing: its `spec.owner`, a `spec.members` role or the `approver` flag. The broker holds no
token for the linked human, so an `agents-admin` who is neither the room's owner nor one of its approvers
decides on the room page instead. Merging is untouched: the merge stays a review of the current head on
GitHub.

### `POST /api/chat/plans`, `/splits`, `/steers` and `/amends`

The conversational loop's routes, served beside the other `/api/chat/*` action routes when a chat
provider is enabled and the act core is wired. Each takes the chat action envelope of
[`POST /api/chat/tasks`](#post-apichattasks) with `room` and, where it carries one, `text`, and no
`approval`, `branch`, `handoff` or `planHash`. Each runs the same proof first: the signature and the
replay fence under `transport: events` (a signed click is single-use), the identity envelope under
`transport: socket`.

| Route | Action ids | `text` | Bound text (`maku_text`, events only) |
|---|---|---|---|
| `/plans` | `plan:approve`, `plan:revise`, `plan:split` | the note on `plan:revise`: one line (whitespace runs collapsed, no leading or trailing space), at most 1 024 bytes; none otherwise | the note on `plan:revise`; otherwise the fixed line `Approve plan for #<issue>` or `Split task #<issue> as planned` |
| `/splits` | `split:accept`, `split:decline` | none | `Accept split for #<issue>` or `Decline split for #<issue>` |
| `/steers` | `confirm:steer` | required, at most 1 024 bytes | the text |
| `/amends` | `confirm:amend` | required, at most 2 048 bytes | the text |

The fixed lines name the task's issue from the room's own task facts, `facts.issue.number` as
`room_summary` carries it (`this task` in place of `#<issue>` when it has none); a card that showed anything else is `400 text_hash_mismatch`. Every
button value carries `by` and the card is held to `confirmTTL`, as on the other Confirms. Then, in
order:

1. **The text.** Shape above (`400 bad_request`), and the redactor: a text it flags is
   `400 secret_detected` before anything reads it.
2. **The clicker.** The thread binding (`403 target_mismatch`), the limiter (`429 rate_limited`) and
   the chat link (`not_linked`).
3. **The room.** It must exist (`unknown_task`) and not be sealed (`sealed`). A room whose
   `dataClass` is not `public` is acted on only by a provider with `allowPrivateRepos`
   (`chat_private_repos_disabled`).
4. **The act.**
   - `/plans` and `/splits` are read in their pause only, from the room's own task facts:
     `AwaitingHuman` with `plan_review` (else `no_plan`), `Escalated` with `split_proposed` (else
     `no_split`). The factory then decides who may (the issue's author or a maintainer with write for
     a plan, `not_allowed`; a maintainer with write for a split, `not_maintainer`) and refuses a
     second decision of the same plan round or split with `already_decided`. Under Socket Mode, which
     has no replay fence, these two checks are what make a second click change nothing.
   - `/steers` queues the text for the task's **next** run, as the room page's queue does: a
     `message` with `delivery: queued` whose author is the person (`human:<sub>`), never a live turn
     to a running agent. Its standing is the room page's: the person may queue in the room
     (collaborator or owner, `not_permitted`), has an active GitHub link (`not_linked`,
     `link_unverified`) and writes the room's repository (`repository_permission`). The run whose
     brief consumes the message counts the person among its prompters, so with four eyes on they do
     not decide that run's approvals.
   - `/amends` asks the factory first ([`POST /v1/tasks/{task}/amends`](#post-v1taskstaskamends) with
     `check: true`; `not_linked`, `not_allowed`, `unknown_task`, `409 task_ended`; a check that takes
     more than 5 s is `503 unavailable`, and nothing is appended). On its yes the
     broker appends the person's `task_amended` message (`delivery: none`): this is the commit
     point, and every later run's brief quotes it. It then asks the factory to mirror that event's
     `seq` onto the issue, and answers `amended` whatever the mirror says. The whole route answers
     within 27 s of the request, under the Slack App's 30 s client for this one call (its other
     broker calls keep 15 s): a mirror still running then is cut and answers `pending`. A human who amended a
     room's task is a prompter of every run whose approval is requested after it.

The steer's queued message and the amendment's `task_amended` record how the click reached the
broker, `proof: signed` or `proof: unsigned`; a bridge or a room act that sends a `proof` is refused.
A repeated click is one event. The same signed request again is refused by the replay fence; and on
both transports the event's idempotency key is derived from the Confirm's value and text, so the same
card clicked twice (under the Events API, two signed requests) queues once, and appends once and
mirrors with `duplicate`. Each Confirm's value
carries its own nonce, so two Confirms of the same text are two acts.

Answers are `{"result": <code>}`, and on `/amends` `{"result": "amended", "mirror": <outcome>}`:

| `mirror` | Meaning |
|---|---|
| `posted` | The comment is on the issue |
| `duplicate` | This `seq` was mirrored before; nothing new was posted |
| `no_issue` | The task has no issue |
| `pending` | The factory's three attempts failed, or it could not be reached: the amendment is recorded only, and the click is not asked for again |
| `not_allowed` | The person's standing changed between the check and the mirror: the amendment stands (the room log is authoritative) and nothing is posted |

The `200` results are `plan_approved`, `plan_revised`, `plan_split`, `split_accepted`,
`split_declined`, `queued` and `amended`, and the closed refusals above; the statuses are those of the
other action routes, `409 task_ended` included. Every answer counts once in
`maku_rooms_chat_proof_total` and in `maku_rooms_chat_actions_total{action}` with `plan`, `split`,
`steer` or `amend`. No text is logged, traced or counted.

### `GET`, `PUT` and `PATCH /api/chat/threads`

Served when a chat provider is enabled, to that provider's sponsored principal only (`403`
otherwise). Every read and write is scoped to the caller's configured provider and workspace: a body
or query that names another is refused. A row binds one room to the provider thread (or DM) its task
is followed in. A thread hosts several rooms, and a room is bound to its thread at its first write.

| Route | Answer |
|---|---|
| `GET /api/chat/threads?channel=<c>&thread=<t>` | `200 {"threads": [<thread>…]}`: every live room the thread hosts, oldest binding first; `[]` when none |
| `GET /api/chat/threads/{room}` | `200 {"thread": <thread>}`, or `404 not_found` |
| `PUT /api/chat/threads` | binds `room` (body: `channel`, `thread`, `room`, `repository`, `author`, `filer`, and optional `feedChannel`, `feedMessage`, `pinnedMessage`, `taskID`, `rootMessageId`, `projectId`); `200 ok`. `author` and `filer` may be `""` for an upkeep or universal-feed room. The room must exist (`404 not_found`). The same binding again refreshes the expiry and leaves the other fields to `PATCH`; the room bound to another thread or identity is `409 thread_conflict`; another room of the same thread is not |
| `PATCH /api/chat/threads/{room}` | sets the fields the body names, among `feedChannel`, `feedMessage`, `pinnedMessage`, `taskID`, `endMessage` (the room's end line), `doneMentioned` (a boolean: its done notification already mentioned), `rootMessageId` (universal feed root message ts), and `projectId` (associated project id); `""` clears one. `200 ok`, or `404 not_found` |

A `<thread>` is `{channel, thread, room, repository, author, filer, feedChannel?, feedMessage?,
pinnedMessage?, taskID?, rootMessageId?, projectId?, endMessage?, doneMentioned?,
isDM, expiresAt}`. `isDM` is the broker's, from the channel id. Each write pushes the row's expiry
30 days out. Bodies are `application/json`, at most 8 KiB, unknown fields refused (`400 bad_request`).

### `PUT` and `POST /api/chat/dm-threads`

Served when a chat provider is enabled, to that provider's sponsored principal only (`403
{"result": "forbidden"}` otherwise), scoped to the caller's configured provider and workspace. Each
route checks that the target `room` CR exists with a non-empty `spec.repository` allowed by the
principal's `human.mcp.sponsored[].repositories` (`owner/name` or `"*"`; empty fails closed with
`404 {"result": "not_found"}`). Request bodies are strict `application/json`, at most 8 KiB, unknown
fields refused (`400 {"result": "bad_request"}`); `200` responses carry `Cache-Control: no-store`.

| Method and path | Request body | `200` response and behavior |
|---|---|---|
| `PUT /api/chat/dm-threads` | `{"room", "userId", "channel", "thread", "lastSeq"?, "deliveredSeq"?}` (`room` is an 8-character room id; `channel` must be a DM channel id such as `D…` on Slack; `lastSeq >= 0`, `deliveredSeq >= 0`) | `200 {"ok": true}`. Upserts the `(provider, workspace, room, userId)` binding in Postgres `chat_dm_threads` (keeping `GREATEST(last_seq)` and refreshing the 30-day expiry) and, when `deliveredSeq > 0`, also records mention delivery at `deliveredSeq` in `chat_mention_deliveries`. Rate-limited against the principal's read budget (`429 {"result": "rate_limited"}`) |
| `POST /api/chat/dm-threads/delivered` | `{"room", "seq", "userId"}` (`room` is an 8-character room id; `seq > 0`) | `200 {"alreadyDelivered": <bool>}`. Idempotently records in Postgres `chat_mention_deliveries` (30-day expiry) that the comment `@mention` at `seq` in `room` was delivered to `userId`, returning `true` when an unexpired record already existed. Rate-limited against the principal's read budget (`429 {"result": "rate_limited"}`) |
| `POST /api/chat/dm-threads/{room}/mute` | `{"userId"}` (path `{room}` is an 8-character room id) | `200 {"ok": true}`. Verifies an active `chat_links` row and active IdP account (`403 {"result": "not_linked"}`), linked GitHub login (`403 {"result": "not_linked"}`), and live GitHub `CanRead` permission on the room's repository (`403 {"result": "not_permitted"}`, or `503 {"result": "access_unverified"}` when IdP/GitHub checks fail transiently), then upserts a `mode: "mute"` room subscription for `human:<sub>`. Rate-limited per `(provider/workspace/userId)` (`429 {"result": "rate_limited"}`) |

All three routes return `400 {"result": "bad_request"}` on malformed JSON or invalid identifiers,
`403 {"result": "forbidden"}` for non-provider callers, `404 {"result": "not_found"}` when the room
is unknown or outside `human.mcp.sponsored[].repositories`, `429 {"result": "rate_limited"}` past
the read limiter, and `503 {"result": "unavailable"}` when room or store dependencies are
unavailable.

### `POST /api/chat/verify`

Served when a provider runs `transport: events`, to its sponsored principal only. The adapter forwards
a Slack request it must act on without a write through the broker: the raw body as the request body
(at most 1 MiB) and Slack's `X-Slack-Signature` and `X-Slack-Request-Timestamp` headers as they came.
The adapter never holds the signing secret. The broker accepts:

- An Events API callback (`app_mention`, `message`, `app_home_opened`), a slash command, or Slack's
  `url_verification` challenge.
- A `block_actions` click (form-encoded `payload=`) whose every `action_id` is outside the action
  routes' grammar: cancel, a profile pin, plan-first, a modal trigger (`Answer`, `Revise plan`,
  `Queue note`), or a Stop or Retry button that only opens its Confirm. An Events API adapter
  verifies each such click here before it acts. A write click (`confirm:*`, `decide:*`, `plan:*`,
  `split:*`) or modal `view_submission` is verified, fenced, and acted on by its own `/api/chat/*`
  action route instead (`403` here).

The signature, the ±5-minute timestamp window and the size are checked as for any chat proof, and the
team must be the configured workspace. Nothing is fenced: Slack retries a slow ACK with the same
bytes. Answer: `200 {"ok": true, "workspace"}` (no `workspace` for a challenge), or `{"ok": false}`
with `401` (signature or timestamp), `403` (another workspace, or an event or click this route does
not answer), `400` (malformed), `413` or `503`. Each request counts once in
`maku_rooms_chat_proof_total`.

### `GET /api/chat/repos`

Served when a chat provider is enabled, to its sponsored principal only. `?user=<u>` names the chat
user; `provider` and `workspace`, when given, must be the caller's own (`403 not_permitted`). Answer:
`200 {"linked", "login"?, "repositories": [...]}`. An unlinked user is `{"linked": false,
"repositories": []}`. For a linked user, `login` is their GitHub login, display only: it is left out
when the person has no GitHub link or it cannot be read. Each repository is one the factory serves
the principal and where the person may start a task: `{repository, private, eligible, reason?,
allowChatPrivate, defaultWorkflow?, maxCostUSD?, dailyUSD?}`, a private one gated by the three locks.

### `GET /api/chat/home`

Served beside `GET /api/chat/repos`, to the same caller with the same `user`, `provider` and
`workspace` rules: the App Home of one chat user. Answer: `200 {"linked", "login"?, "needs": [...],
"needsMore"?, "rooms": [...], "restrictedCount"?}`. An unlinked user, or one ZITADEL reports
inactive, is `{"linked": false, "needs": [], "rooms": []}`. For a linked user the broker reads as the
person the chat link names, an agents member and never an admin, so every room passes the GitHub
read gate for their own login:

- `needs` is what `GET /api/needs` lists for them, in its order, at most 20 (`needsMore` counts the
  rest). Each item is a needs/v1 item plus `channel` and `thread`, the room's chat thread binding for
  the caller's provider and workspace, left out when the room has none. The ids are those of the
  binding, which may be a channel the person is not in: Slack then refuses the link.
- `rooms` is up to 10 of their open rooms (the rooms `rooms_list {mine: true}` selects, an ended task
  left out), the most recently moved first: `{room, repository, title, phase, url}`.

While the provider's `allowPrivateRepos` is false, a non-public room is a stub in `rooms`, `{room,
restricted: true, url}`, contributes no need and names no thread. A restricted room that has
something waiting on the person is listed as a stub as well. `restrictedCount` counts every
restricted room, including those whose stub did not fit in the 10 rooms. Errors: `400 bad_request`,
`403 not_permitted`, `429` and `503 unavailable`.

This read is delegated, and wider than every other chat read:

- **Agents-group standing is assumed from link time.** The link page requires the agents group
  when the person links; this route assumes it still holds and does not re-check it, since no live
  group check exists. ZITADEL's active state is checked on every request.
- **It is not bounded by the App's room membership.** Every other chat read sees only the
  rooms the App's principal is a member of. This one sees the person's own rooms and needs across
  every surface, rooms filed from the web UI or `maku` included. A stolen provider bearer can read
  any linked user's Home; Lock 3 still stubs non-public rooms while `allowPrivateRepos` is false.
- **Revoking it:** deactivate the person in ZITADEL, or remove their link (`chat_unlink`). Removing
  them from the agents group alone does not stop it.

### `GET /api/chat/comments/{room}/{seq}` and `POST /api/chat/comments`

Served when a chat provider is enabled, to that provider's sponsored principal only (`403`
otherwise), supporting bidirectional **Team** comment sync between the Web UI and bound channel or
participant DM threads on repositories allowed by `human.mcp.sponsored[].repositories` (`owner/name`
or `"*"`).

- **`GET /api/chat/comments/{room}/{seq}`** returns one redacted `team_comment` event as
  `200 {"room", "seq", "author"?, "via"?, "text"?, "restricted", "originChannel"?, "originThread"?, "repository"?, "issue"?, "roomTitle"?, "mentions"?, "dmThreads"?}` (`Cache-Control: no-store`).
  Non-`team_comment` events, unknown rooms, or rooms outside `human.mcp.sponsored[].repositories`
  return `404 not_found`. When the room's `dataClass` is not `public` and the provider's
  `allowPrivateRepos` is false, it returns `{"room", "seq", "restricted": true, "mentions"?}` (with
  `stubOnly: true` mention targets and zero author, text, repository, title or DM threads).
- **`POST /api/chat/comments`** (body at most 32 KiB: `{"room", "channel", "thread", "messageTS",
  "user", "text"}`) appends one inbound human reply from a bound channel thread or matching
  participant `chat_dm_threads` thread (`404 not_found` on an unbound or mismatched DM thread) as a
  `team_comment` (`via: "slack"`, `externalId: "slack:<channel>:<messageTS>"`) after verifying Lock
  3 (`restricted`), active `chat_links` (`not_linked`), GitHub `CanRead` on the room's repository
  (`not_permitted`), deduplication in Postgres `chat_comment_dedup` (`duplicate`), gitleaks
  redaction, and `@mention` extraction. Response `200 {"result": "recorded"|"duplicate"|"not_linked"|"not_permitted"|"restricted"|"sealed", "seq"?}` (or `503 {"result": "access_unverified"|"unavailable"}`).

### `GET /api/chat/projects/{id}` and `GET` / `PUT /api/chat/project-cards`

Served when a chat provider is enabled, to that provider's sponsored principal only (`403`
otherwise), scoped strictly to the caller's configured provider and workspace.

- **`GET /api/chat/projects/{id}`** returns a Lock-3 filtered [`project/v1`](#get-apiprojectsid)
  view (plus optional `"private": true` when Lock 3 collapsed the umbrella repository itself into a
  restricted stub) for projects whose umbrella repository is in the principal's
  `human.mcp.sponsored[].repositories` list (`owner/name`, or `"*"` for all served repositories;
  `404 not_found` outside it — empty fails closed). When
  `allowPrivateRepos` is false, private member repositories or non-public member rooms collapse into
  `restricted` counts, omit `costMicroUSD`, and are named in no other member's words.
- **`GET /api/chat/projects?selector=<id|owner/name#N|url>[&user=<u>][&repo=<r>...]`** resolves a
  project selector server-side (case-insensitive repository matching) for on-demand chat lookups.
  Optional repeated `repo` parameters restrict the umbrella repository to a channel's served list
  (`404 not_found` outside it). When `user` is supplied (DM lookups), the broker enforces active
  `chat_links` (`403 not_linked`), active GitHub identity, and GitHub `CanRead` standing on the
  umbrella (`404 not_found` when unreadable) and each member repository before applying Lock 3.
- **`GET /api/chat/project-cards?project=<id>[&channel=<ch>]`** returns
  `200 {"cards": [{"project", "channel", "message", "updatedAt", "expiresAt"}]}` from Postgres
  `chat_project_cards`.
- **`PUT /api/chat/project-cards`** (body: `{"project", "channel", "message"}`) upserts the single
  live Project card message binding for `(provider, workspace, project, channel)` and returns
  `200 {"result": "ok"}`.

## `:8082` — the factory's task intake

### The factory's API

All factory HTTP routes serve on every replica.

#### `POST /v1/runs`

Serves on `api.listen` (the chart's `api` port, `8082`, TLS 1.3 when `api.tls` is set (`internal/tlsreload`)): a human's or allowlisted system's run request. Source: `internal/factory/api/server.go`.

| | |
|---|---|
| Auth | `Authorization: Bearer`: a human's token from `api.humanIssuer`, issued to one of the `api.clientIDFiles` clients (the rooms UI's proxy or the CLI's), and the human in one of the two groups `api.groups` names; or a token from `api.systemIssuer` for audience `agent-factory`, its subject in `api.systemPrincipals`. Internal data and the `triager` role are for admins only |
| Body | `role`, `repository` (in `api.repositories`, the listed repositories, spelled as listed), `baseRef` (default `main`), `task: {text \| url}` (one of them; a reviewer or tester needs a pull request URL), `dataClass`, `roomRef`, `model` (default `agent-default`), `harness` (optional: `openhands`, `opencode` or `codex`, one-off selection that cannot change an existing task), `maxTokens` (default 2,000,000), `egressProfiles` (`pypi`, `npm`, `golang`, `crates`, `maven`, `node`; none for internal data), `resumeBranch`. The principal and the branch are never the body's |
| `Idempotency-Key` | The same key from the same caller within 24 h answers the first `201` with `Idempotent-Replayed: true` and creates nothing. Same key, different body: `422 idempotency_key_reused`. A key whose run another caller owns: `409 idempotency_key_collision`. Over 255 bytes: `400 bad_idempotency_key`. Two first requests with one key either side of 00:00 UTC make two runs |
| `201` | `{runId, branch}`: `agent/<roomRef>` in a room, else `agent/<runId>` |
| `400` | `bad_json`, a validation code (`bad_role`, `exactly_one_of_task_text_or_url`, `harness_not_configured`, `harness_cannot_use_model`, …), `no_room`, `data_class_differs_from_the_room`, `repository_differs_from_the_room`, `repository_differs_from_the_branch` |
| `401`, `403` | `unauthenticated`; `not_permitted`, `repository_not_allowed`, `admin_only`, `task_branch`, `repository_permission` (no `write` on the repository, or it could not be verified) |
| `409`, `429` | `room_busy`, `branch_busy`, `run_busy`, `repository_not_owned` (the repository's fence names another factory, or none); `over_budget`, `person_budget_exhausted` (the caller's own day, [per-person caps]({{< relref "/docs/reference/budgets.md#per-person-caps" >}})) |
| `503` | `kill_switch`, `runs_unavailable`, `rooms_unavailable`, `ledger_busy`, `meter_blind`, `create_failed`, `identity_unavailable` (per-person caps on, and the caller's GitHub link could not be read) |

#### `POST /intake/runlore`

Serves on `runlore.listen` (the chart's `intake` port, `8080`): a RunLore finding. Source: `internal/factory/intake/runlore.go`.

| | |
|---|---|
| Auth | `Authorization: Bearer <token>`, compared with the file at `runlore.tokenFile`, re-read on every request |
| Body | `{title, verdict, confidence, alert_name, resource_ref, severity, cluster, text}`, at most 256 KiB; `alert_name` and `resource_ref` required |
| `201` | `{task, issue}`: a task and a public issue labelled `factory/proposed`. The issue names the alert, resource and room, never the finding |
| `200` | `{duplicate: true, task}`: a task for this alert and resource is still open |
| `202` | `{accepted: false, reason: below_threshold}`: the verdict is not `action_required` or `action_suggested`, or the confidence is under `runlore.minConfidence` |
| `400`, `401`, `429` | `bad_finding`; `unauthenticated`; `runlore_daily_cap` (`runlore.dailyCap` a UTC day) |
| `409` | `repository_not_owned`: `runlore.repository`'s fence does not name this factory |
| `503` | `intake_unconfigured` (the token file is missing or empty: the intake is off, never open), `factory_stopped`, `intake_failed` |

### `POST /v1/tasks`

It serves on the factory's `api.listen`, only while `api.sponsored` or `api.internalPrincipals` is
non-empty (otherwise `404`). It takes sponsored and [internal](#an-internal-principals-request) tokens
only: a human or a system caller gets `403 sponsored_only`. (`POST /v1/runs` refuses a sponsored caller the other way round, with
`403 sponsored_only_tasks`: a sponsored principal starts tasks, never runs.) The broker's
`run_create` calls it with the caller's own token. Model and
limits: [sponsored principals]({{< relref "/docs/reference/sponsored-principals.md" >}}).

| | |
|---|---|
| Auth | `Authorization: Bearer`: a token from `api.humanIssuer` whose client is a sponsored principal's `clientIDFile` and whose audience holds `api.projectIDFile` |
| `Idempotency-Key` | Required, at most 255 bytes. The Task's name derives from `api:<name>:<key>`: a replay answers `200 {duplicate: true}` and creates nothing, two requests under one key make one task. A name another request owns is `409 idempotency_conflict` |
| Body | `repository`, `text` (at most 16 KiB), `maxCostUSD` (at least 0.01), all required; `dataClass?` (`public` or `internal`, else `bad_data_class`; never read: the task's class is derived from the repository's GitHub visibility, `public` for a public repository and `internal` for a private or internal one, and a visibility the factory has not read is `503 access_unverified`); `title?` (files the issue; `<area>: <what changes>`, the Default Spec sections — `(## What is wrong | ## Goal)`, `(## What it should be | ## Requirements)`, optional `## Scope` and `## Checklist`, `## Acceptance check`, optional `## Decisions`, combined `# title\n\nbody` ≤ 14 KiB — and no unresolved clarification marker), `onBehalfOf?`, `ref?` (at most 256 characters, a git ref: letters, digits, `.`, `_`, `/`, `-`, no leading `-`, no `..`, no whitespace; the same pattern as `run_create`'s, since it is written into the agent's brief). At most 64 KiB; unknown fields refused; `class?`, `suggested?`, `profile?`, and `harness?` (`openhands`, `opencode` or `codex`), copied with the resolved sponsor login to `spec.intake` (no `login` field is taken) |
| `201` | `{task, room, issue?, sponsor}`: the room is named as the task; `sponsor` is the GitHub login it is charged to |
| `200` | `{task, room, issue, duplicate: true}` |
| `400` | `bad_json`, `idempotency_key_required`, `bad_data_class`, `bad_ref`, `max_cost_required`, `max_cost_over_principal`, `max_cost_over_class`, `invalid_draft`, `bad_text` |
| `401`, `403` | `unauthenticated`; `not_permitted`, `sponsored_only`, `repository_not_allowed`, `not_linked`, `not_a_maintainer` |
| `503` (link) | `link_unverified`: a [self-serve link]({{< relref "/docs/reference/sponsored-principals.md" >}}) the broker or GitHub could not answer for; retry |
| `409`, `429` | `repository_not_owned`, `idempotency_conflict`; `daily_task_cap` (the factory's `caps.tasksPerDay` is spent for this UTC day, counted as the reconciler counts it: refused before any Task or issue exists), `principal_task_cap`, `principal_budget_exhausted` (advisory: the hard limit is the run-time reservation), `person_budget_exhausted` (the sponsored human's own day is spent) |
| `503` | `kill_switch`, `meter_unpriced`, `access_unverified` (the repository's visibility is unread), `tasks_unavailable`, `ledger_unavailable`, `intake_failed` |

#### An internal principal's request

An [internal principal]({{< relref "/docs/reference/sponsored-principals.md#internal-principals" >}}) (RunLore) sends the same route with a finding,
and gets `investigate` on internal data, never a title or a link to another user. The body is
`repository`, `text` (the finding), `dataClass: internal`, `maxCostUSD` and `incident`, all required:
`incident` is `{alert, resource, severity, cluster, verdict, confidence}` (`alert` and `resource`
required). `Idempotency-Key` is the incident's trigger key.

| | |
|---|---|
| `201` | `{task, room, issue}`: an `investigate` task and a public stub issue labelled `factory/proposed`; it names the alert, resource and room, never the finding |
| `201`, `200`, `202` (routine) | `{task, routine}`, `{duplicate: true, task, routine}` or `{accepted: false, routine, reason}`: an actionable finding matched one of the repository's [`on: runlore` routines]({{< relref "/docs/reference/routine-crd.md#event-triggers" >}}), checked before `minConfidence`, so it went to that routine instead; `reason` is the [skip reason]({{< relref "/docs/operate/routines.md#skips" >}}) |
| `200` | `{task, room, issue, duplicate: true}`: a task of the key is still open. Once it ended, the same key is a new generation |
| `202` | `{accepted: false, reason: below_threshold}`: the verdict is not `action_required` or `action_suggested`, or no routine took it and `confidence` is under `minConfidence` |
| `400` | `bad_json`, `idempotency_key_required`, `title_not_allowed`, `on_behalf_of_not_allowed`, `bad_ref`, `bad_data_class` (anything but `internal`), `incident_required`, `max_cost_required`, `max_cost_over_principal`, `max_cost_over_class` |
| `403`, `409` | `repository_not_allowed`, `repository_not_owned` |
| `429` | `daily_task_cap` (as above: no Task and no stub issue, so no stub claims an investigation the reconciler would reject; two racing requests can still pass, and the second's rejection is narrated on its stub), `principal_daily_tasks` (the principal's tasks created this UTC day, whatever their kind), `principal_task_cap`, `principal_budget_exhausted` |
| `503` | as above |

A sponsored principal's request refuses an `incident` (`bad_json`), and an internal principal's refuses
everything a sponsored one's does beyond its own keys.

### `POST /v1/tasks/{task}/stops`, `POST /v1/tasks/{task}/retries` and `POST /v1/tasks/{task}/answers`

`/stops` is served while `api.sponsored` is non-empty, for a sponsored principal's bearer token
alone (`403 sponsored_only` for a human, internal or run caller). `/retries` and `/answers` are
served whenever the API is, for either a sponsored caller (with `onBehalfOf`) or an authenticated
human caller with their own token (forwarded by the broker's room acts and `maku` CLI commands).
`{task}` is the task's name or 8-character room id. Body (`application/json`, at most 4 KiB, unknown
fields refused):

- `/stops`: `{onBehalfOf: "chat:<provider>:<workspace>/<user>", proof?}` (or the legacy
  `slack:<team>/<user>`).
- `/retries`: `{onBehalfOf?, deeper?: bool, proof?}`.
- `proof` (sponsored callers only, every route): `signed` or `unsigned`, how a chat action reached
  the broker; the task records it beside the act. Absent records nothing (the legacy Slack routes).
- `/answers`: `{onBehalfOf?, text}`. Requires an open scoper question (`Escalated` with
  `needs_author`, else `no_question`); when the resolved login is a maintainer with write or the
  issue's author (`not_allowed` for anyone else), the factory appends a decision record to
  `## Decisions` in the issue body on GitHub and, for a maintainer, supersedes and restarts the task.
  An answer to the intake acceptance question (the scoper never ran and the issue states no
  acceptance) is first written as the issue's `## Acceptance check` section, and its record reads
  `D<n>: Acceptance check: <answer>`, so the restarted task does not ask again
  (`answered_restarted`), while for a non-maintainer issue author it leaves the task waiting
  (`answered`).

The factory re-resolves the GitHub login from `onBehalfOf` (for sponsored callers) or the human
caller's GitHub link (`not_linked`). `/stops` and `/retries`, the room page's `retry` included, need
a maintainer of the repository or the task's own requester where `access.start` would let them start
it, with write on GitHub either way (`not_maintainer` otherwise). `/stops` applies the transition of `factory/stop` (`not_running`
when already ended). Plain `/retries` applies `/factory retry` (`Escalated` → `Queued`, proceeding on
the scoper's first assumption when the escalation was a question, or showing a plan for approval on a
`plan-first` task; a `Triaged` task that waits for another issue starts without it; a `Queued` task held by a
model hold answers `not_escalated`). With `deeper: true`, `/retries` applies `/factory retry deeper` on
`Escalated` or `NoOp`, stepping the task up once within its cap (`stepped_up` with `{workflow,
ceilingMicroUSD}`, else `no_deeper_workflow` or `deeper_over_cap`). A plain retry of a task escalated at its enforced
task cap, which still leaves less than a whole run, answers `task_cap_holds` and changes nothing. Answers `200 {"result"}` in
`{stopped, retried, stepped_up, no_deeper_workflow, deeper_over_cap, task_cap_holds, answered_restarted, answered,
not_linked, not_maintainer, not_allowed, not_running, not_escalated, no_question, unknown_task}`,
`400 bad_json` / `invalid_draft`, `401` / `403` for caller auth, `409 invalid_decisions`, or `503`
(`kill_switch`, `link_unverified`, `access_unverified`, `tasks_unavailable`, `forge_unavailable`).

### `POST /v1/tasks/{task}/splits` and `POST /v1/tasks/{task}/plans`

Served whenever the API is, for either an authenticated human caller with their own token (forwarded
by the broker's `split` / `plan` room acts and `maku split` / `maku plan`) or a sponsored caller
with `onBehalfOf`. Body (`application/json`, at most 4 KiB, unknown fields refused):

- `/splits`: `{onBehalfOf?, decision: "accept" | "decline", proof?}`. Requires a maintainer with write on
  GitHub (`not_maintainer`) and a task in `Escalated` (`split_proposed`, else `no_split`). Writes
  `agents.ogenki.io/split-decision` with the approver's login so the reconciler charges the
  approver's daily budget on `accept` (moving to `Split`) or queues the task whole on `decline`.
  Answers `200 {"result"}` in `{split_accepted, split_declined, no_split, not_linked,
  not_maintainer, unknown_task, already_decided}`.
- `/plans`: `{onBehalfOf?, decision: "approve" | "revise" | "split", note?, proof?}` (`note` required and
  non-empty on `revise`, refused on `approve`/`split`). Requires the issue's author or a maintainer
  with write (`not_allowed`) and a task in `AwaitingHuman` (`plan_review`, else `no_plan`). Writes
  `agents.ogenki.io/plan-decision`. Answers `200 {"result"}` in `{plan_approved, plan_revised,
  plan_split, no_plan, no_split, not_linked, not_allowed, unknown_task, already_decided}`; `no_split` refuses a
  `split` of a plan that proposes none, and leaves the plan open.
- `proof` is a sponsored caller's only (a human caller sending it is `400 bad_json`), as on
  `/stops`. `already_decided` is a second decision of the same plan round or split, from anyone over
  any transport: nothing is written.

### `POST /v1/tasks/{task}/amends`

Served while `api.sponsored` is non-empty, for a sponsored principal's bearer alone
(`403 sponsored_only`). The broker's [`POST /api/chat/amends`](#post-apichatplans-splits-steers-and-amends)
calls it twice. Body (`application/json`, at most 16 KiB, unknown fields refused):

- `{onBehalfOf, check: true, text?, proof}`: the standing alone, nothing posted. The amender must be
  a maintainer of the repository or the task's requester where `access.start` would let them start
  it, with write on GitHub either way (`not_allowed`). A `text`, when sent, is checked as the mirror
  will check it (at most 2 KiB of UTF-8, not blank, `400 invalid_draft` when the redactor flags it).
  Answers `{"result": "amend_allowed"}`.
- `{onBehalfOf, seq, text, proof}`: the mirror of the appended `task_amended` event `seq`, once per
  `seq`. Standing is re-checked. The factory posts the text inertly quoted under an attribution line,
  retrying three times inside the request (at most 22.5 s), and answers `{"result": "amended",
  "mirror": "posted" | "duplicate" | "pending" | "no_issue"}`.

Other answers: `200` `not_linked`, `not_allowed`, `unknown_task`; `400 bad_json` / `invalid_draft`;
`403` `not_permitted`, `sponsored_only`, `repository_not_allowed`; `409 task_ended`; `503`
`tasks_unavailable`, `access_unverified`, `intake_failed`, `link_unverified`.

### `POST /v1/tasks/{task}/cancellations`

Served on the same port whenever the API is, with no switch: the broker forwards a room page's,
`maku cancel`'s or the `cancel` tool's `cancel` act with the person's own token. A human caller
only (`403 human_only` for a sponsored, internal or run caller). Body (`application/json`, unknown
fields refused): `{discard?: bool}`. The factory resolves the caller's GitHub login through their
link on the task's repository (`not_linked`), and requires a maintainer of that repository or the
task's requester (its issue's author, or `github:<login>` in its source), with write on GitHub
(`not_maintainer`). It sets the stop annotation (`cancel` or `discard`), so the next reconcile
stops every run and ends the task `Stopped`, reason `cancelled` or `discarded`; it needs no issue,
so a task whose issue was deleted still ends. A discard also comments on and closes the pull
request, deletes `agent/<task>` and closes the issue as not planned: a GitHub App cannot delete an
issue. When the task asks about a dropped issue, a discard also discards the tasks that wait behind it
(`waitsFor.behind`), and the open parts of a split that lost one. The ending's comment goes to the issue only while it exists. Answers `200 {"result"}` in
`{cancelled, discarded, not_linked, not_maintainer, not_running, unknown_task}`, `400 bad_json`,
`401`, `403` (`human_only`, `repository_not_allowed`), or `503` (`kill_switch`,
`link_unverified`, `access_unverified`, `tasks_unavailable`).

`/stops` above is the Slack App's: while `api.sponsored` declares no principal it is a `404`, and it
never takes a person's own token. A task whose issue is deleted on GitHub (`404` or `410` on a
probe at most every 5 minutes) ends on its own, reason `issue_deleted`.

### `POST /v1/projects` {#post-v1projects}

Starts the issues of a [handoff's plan](#several-repositories) in their project, which the broker filed seconds before.
It is the `/start` of [the routes below](#post-v1projectsprojectstart) for an umbrella issue that the factory may not
have read yet: same callers, same record, same refusals. The body is `{umbrella: {repository, issue}, issues:
[{repository, issue}], amountMicroUSD}`, and the answer is `200 {project}`, the project's id.

- The factory reads the umbrella issue at once. It must be open and carry `projects.label`, else `404 project_unknown`
  or `409 project_closed`. An umbrella that would be the twenty-first open project is `409 projects_full`.
- It records the issues named that are still to start, for `amountMicroUSD`, and never for more than these issues may
  cost now. The project's other issues are left alone.
- The same request sent again adds nothing and has the same answer. `409 project_changed` means that GitHub does not list
  one of the issues under the umbrella yet.

### `POST /v1/projects/{project}/start`, `/add`, `/pause`, `/resume` and `/stop` {#post-v1projectsprojectstart}

What a person does with a [project]({{< relref "/docs/concepts/projects.md" >}}) that runs. Served on the same port while
`projects.label` is set (otherwise `404`), for a person's own token only (`403 human_only`). Each writes the
[project's record]({{< relref "/docs/reference/project-crd.md#the-record" >}}) and answers `200` with no body. The factory's
next pass over the project puts the labels and the comment on GitHub.

| Route | Body | What it does | Who may |
|---|---|---|---|
| `/start` | `{issues: [{repository, issue}], amountMicroUSD}`: what the person saw | Records one Start of these issues, for this amount | Who may start tasks in every repository it names |
| `/add` | `{amountMicroUSD, approvedMicroUSD}`: how much more, and the amount the person saw approved | Adds to the amount of a project that has a Start | Who may start tasks in the umbrella's repository |
| `/pause`, `/resume` | `{}` | Holds back whatever has not started, until it is resumed. Running tasks go on | The same |
| `/stop` | `{}` | Ends every Start. What was left of the amount is gone, and an issue that has not started needs another Start. Running tasks go on | The same |

Who may start tasks in a repository is its `access.start`, with write on GitHub, checked for the person's linked login.

Pressing twice changes nothing. `/start` adds nothing while an earlier Start, whoever pressed it, still speaks for every
issue it names; one whose task ended with its work not done needs another Start. `/add` adds nothing when the amount
approved is already the sum of its two numbers. When the project is no longer what the person saw (other issues are left
to start in the repositories named, or for another amount), nothing is recorded and the answer is `409 project_changed`.

| | |
|---|---|
| `400` | `bad_json`; `bad_start` (no issue, no amount, or a name or number that is none); `bad_amount` (not above 0, or above $1,000,000) |
| `401`, `403` | `unauthenticated`; `human_only`, `not_linked`, `may_not_start`, `private_code_unacknowledged` (a Start only) |
| `404` | `project_unknown`: there is none, or the person may not read its umbrella's repository |
| `409` | `project_changed`; `project_paused` (a Start of a paused project), `project_closed` (a Start or Add on a project whose umbrella issue is closed); `project_full` (100 Starts and added amounts) |
| `503` | `kill_switch`, `meter_unpriced` (without `meter.prices` a Start's amount cannot be counted), `link_unverified`, `access_unverified`, `projects_unavailable` |

### `POST /v1/tasks/{task}/verification`

An internal principal with `verification: true` says whether the fix of its own proposal held. It serves
on the same port, only while some internal principal has `verification: true` (otherwise `404`). `{task}`
is the **fix** task, whose `spec.origin` names a task the caller created. The body is
`verdict` (`resolved` or `persisting`), `alert` (`name`, `firingAtMerge`, `firingNow`), `checkedAt`
(RFC 3339) and `evidence?` (at most 16 KiB, scanned for secrets); at most 32 KiB, unknown fields refused.

| | |
|---|---|
| `201` | `{task, verdict, recordedAt}`: the verdict is `status.monitor.verification` of the fix task, which the [post-merge monitor]({{< relref "/docs/concepts/factory.md#the-post-merge-monitor" >}}) reads; the evidence is `status.published.evidence` of the origin task (internal: the origin room is closed by then) |
| `200` | `{…, duplicate: true}`: the same verdict was already recorded |
| `400` | `bad_json`, `bad_verdict`, `bad_evidence` |
| `401`, `403` | `unauthenticated`; `not_permitted` (not an internal principal), `verification_not_allowed`, `not_own_task` (no origin, another principal's origin, or a class with no `monitor.verification`) |
| `404`, `409` | `no_such_task`; `not_merged`, `window_closed` (past `monitor.verification.within` after the merge), `verdict_already_recorded` (another verdict) |
| `503` | `tasks_unavailable` |

`maku_factory_api_intake_total{principal, outcome}` counts the requests of an authenticated sponsored
or internal principal: `admitted`, `duplicate`, or the code of any refusal after that point (`kill_switch`,
`bad_*`, `max_cost_*`, `repository_*`, `invalid_draft`, the caps and the `503`s); any other value is
`other`. The `unauthenticated`, `not_permitted` and `sponsored_only` refusals come before the
principal is known and are **not counted**.

### The policy routes on `:8082`

Served on the same port only with `policyManagement.stage: manage` (otherwise `404`), for a human token
(`403 human_only` otherwise). `GET /v1/policy/evidence?repository=owner/name` answers the
repository's promotion evidence, for a caller who reads it on GitHub: `{repository, minimum,
policyError?, classes: [{class, source, mode, reason?, evidence, proposal?, unproposed?}], readAt}`.
`mode` is the mode served: a live policy a relaxing edit demoted reads `shadow` with `reason: relaxed`
and `unproposed: relaxed`. A repository the caller cannot read, or the config does not list, is `404 not_found` alike;
`503 evidence_unavailable` when GitHub cannot be read whole. `GET /v1/policy/repositories` answers
`{repositories}`, those of the config the caller reads. `POST /v1/policy/preview {repository, file}`,
for a caller who writes the repository (`403 not_a_maintainer` otherwise), checks a proposed policy
file: `mergepolicy.Parse`, `factory:` unchanged, each binding resolved against the served policies,
guardrails and profiles, `Structural` against the file's current bindings, and, with `policyManagement.stage` at `simulate` or `manage`, `reconciler.Simulate` on the embedded
conformance fixtures. The same route takes `kind`: `binding` with `{repository, bindings}` checks a
bound repository's `spec.mergePolicies` (a maintainer's, as above), and `policy` with `{policy,
spec}` checks a `MergePolicy` against every consumer the caller reads; any other kind is
`400 kind_unknown`. With `backtest: true`, a repository and `since` (days or a date), the same
route replays the edited `file`, `bindings`, or `policy`/`spec` over recorded diffs and returns the
broker's changed-and-unknown backtest result. `POST /v1/policy/promote {repository, class}` opens
the one-line promotion PR for a maintainer and returns `{proposal, command?, pullRequest?,
pullRequestURL?, branch?}`. `POST /v1/policy/drill {repository, pullRequest}` opens a labelled
rollback revert of any merged pull request of the repository, whoever merged it, through the merger
App. It refuses `409 drill_not_merged` for a pull request that is not merged, `503
drill_no_connection` or `503 drill_no_merger` when the factory cannot reach the repository with the
factory or merger App, and `502 drill_revert_failed` when GitHub refuses the revert; the factory logs
each refusal's cause. `GET /v1/policy/promotion?repository=&class=&pr=` returns `{pullRequestState,
servedMode}` for the broker's automatic record close. `GET /v1/policy/decisions?repository=&pr=` answers the pull request's
decision timeline from the factory's own comments, for a reader. With no `pr`, `since=<date>` returns
that repository's recent per-policy decisions in the broker's shape, newest first. `GET /v1/policy/policies` and `GET
/v1/policy/policies/{name}` answer the `MergePolicy` objects the caller reads a consumer
of (`404 not_found` otherwise, alike), each cut to those consumers. For a repository served from its
`Repository`'s bindings, the evidence report adds `repositoryObject`, `repositoryManifest`,
`repositoryManifestPath`, `repositoryStatus` and `bindings`.

### `GET /v1/catalogue`

The names of the repositories this factory serves — public ones and private ones whose
`privateCode.acknowledged` is set — sorted (`Cache-Control: no-store`, WF12):

```json
{"repositories": ["acme/a", "acme/b"]}
```

Mounted whenever the API is, with the same caller rules as [`GET /v1/catalogue/{owner}/{name}`](#get-v1catalogueownername):
a human with the member role receives the factory's served list, a declared sponsored principal
receives the subset in its `repositories` list, and an internal principal or machine token is
`403 human_only`. The broker caches each caller's answer for 60 seconds and refuses planning with
`catalogue_unavailable` when no fresh answer can be read.

### `GET /v1/catalogue/{owner}/{name}`

What a repository offers at intake: its classes, the workflows (under their API key `profiles`),
each workflow's roles, path, stages, dollar ceiling and description, and how each class merges. It answers
from the factory's accepted config snapshot (the `Factory`, `Repository` and `MergePolicy` objects,
and the repository file under `classAuthority: repository`) and reads nothing on GitHub but the
caller's own access. The broker reads it with the caller's token and keeps each answer for 60
seconds per repository and caller, in at most 256 entries, because the answer carries the caller's
`maintainer` flag.

The route is on the same port as the policy routes but is **not** behind `policyManagement.stage: manage`:
it is mounted whenever the API is. Callers:

- A human token reads it as themselves: `maintainer` is whether their linked GitHub login is in the
  repository's `maintainers`, and `false` for a login that is not linked. `starter` is whether they
  may start a task: a maintainer, or anyone where the repository's `access.start: write` is in
  effect; the web **Start** is offered on it, and GitHub's write check still applies. For a person who may not,
  `starters` are the maintainers' logins.
- A sponsored principal names the Slack user it reads for in `?onBehalfOf=slack:<team>/<user>`,
  resolved exactly as [`POST /v1/tasks`](#post-v1tasks) resolves it (the config's map, else the
  self-serve link); `maintainer` is that login's. Without `onBehalfOf`, `403 human_only`; for a user
  with no link, `403 not_linked`.
- An internal principal or a machine token is `403 human_only`.

A repository the config does not serve, one outside a sponsored principal's list, or one the caller
cannot read is the same `404 not_found`: the answer names nothing. `503 link_unverified` when the
caller's GitHub login cannot be resolved. The body is `Cache-Control: no-store`:

```json
{
  "repository": "Smana/cloud-native-ref",
  "generations": {"factory": 12, "repository": 4, "mergePolicies": {"docs-links": 9}},
  "evaluation": {"mode": "observe", "controlPercent": 20},
  "approveToMerge": true,
  "maintainer": true,
  "defaultWorkflow": "links-solo",
  "defaultFrom": ".github/maku.yaml",
  "classes": [
    {"name": "docs-links", "description": "Dead links in docs", "mode": "live", "ceilingUSD": 2,
     "floor": "links-solo", "allowed": [], "escalation": null}
  ],
  "profiles": {
    "links-solo": {"template": "solo", "roles": ["implementer"], "tier": "light", "checks": false,
                   "testFirst": false, "loop": "", "description": "One file of links", "offered": true,
                   "stages": [{"role": "implementer", "judge": "evidence", "rounds": 2}]}
  }
}
```

- **The default workflow:** what a task runs when no label names one. `defaultFrom` is the repository's own file when
  it [picked it]({{< relref "/docs/reference/config.md#a-repository-picks-its-workflow" >}}), else `platform`.
- **Releases:** `releases` is there when the repository's own file says that it publishes versions: an issue of another
  repository then waits for one, not for a merge. `seen` when the factory can read their checks, `unseen` without a
  merger App.
- **Classes offered:** every class of the repository except `revert` (the factory's own), adopted
  classes (`author.adopt`: another author's pull requests) and oracle classes (their tasks come from a
  detector). `review` is always offered, from the factory default when the repository omits it.
  When the factory's 10-minute stage report cache is warm and a class has at least 30 merged tasks,
  its entry also carries `typicalUSD` (the median cost of merged tasks) and `typicalOf` (how many
  merged tasks formed it); a cold cache omits both.
- **Stages:** the stages a workflow runs on this repository, in run order. Beside its `role`, a stage carries only what
  is set: `when`, `model`, `effort`, `maxParts` (the most parts a plan may be split in), `approval` (the plan of a
  `plan-first` task waits for a person), `search`, `judge`, and `rounds` (how many times its judge or a reviewer may send
  the work back). A tester is listed only where it runs: the repository asks for it, and `defaults.dataClass` is `public`.
- **The next workflow:** `stepUp` and `stepUpCeilingUSD` say where a failed task goes and what it may then cost.
  `stepUpAsks` is there when a maintainer takes that step (`workflow.stepUp: ask`), and none of them when it is `off`.

### `GET /v1/stages`

Folds the factory's newest ended `Task` objects for a repository into per-class, per-stage costs and
effects (`Cache-Control: no-store`). Requires a human token with the member role who can read the
repository on GitHub (`403 not_permitted` with no role, `403 human_only` for non-human callers,
`400 repository_required` without `repository`, `400 bad_last` for non-positive `last`, `404 not_found`
for an unserved or unreadable repository).

Query parameters:

- `repository` (required): `owner/name`.
- `class` (optional): narrow the report to one class.
- `last` (optional): newest ended tasks to fold (default and cap `500`).

```json
{
  "repository": "owner/repo",
  "tasks": 42,
  "merged": 31,
  "classes": [
    {
      "class": "docs",
      "tasks": 30,
      "merged": 24,
      "typicalUSD": 0.41,
      "p90USD": 1.10,
      "stages": [
        {"stage": "implement", "tasks": 30, "usd": 9.80, "effects": {}},
        {"stage": "review", "tasks": 30, "usd": 2.10,
         "effects": {"changes_committed": 7, "approve_agreed": 19, "approve_overruled": 2, "changes_ignored": 2}},
        {"stage": "step_up", "tasks": 4, "usd": 6.20, "effects": {"finished": 3, "escalated": 1}}
      ]
    }
  ]
}
```

`typicalUSD` and `p90USD` are present only once a class has at least 30 merged tasks in the window.
`models` holds the same tasks by model: `{model, tasks, merged, usd, usdPerMerged, stages}`, each task
under its implementer's model and each stage under the model of the role that ran it.
The broker proxies this route at `GET /api/stages` for `maku stages`.

### `GET /v1/workflows`

Every workflow of this factory, the shipped ones first: what each stage's runs get, where each setting comes from and
how the workflow has done (`Cache-Control: no-store`). Requires a human token with the member role (or the broker's own system token
for a local-mode human); sponsored and other non-human callers get `403 human_only`. One that reads none
of the repositories gets `404 not_found`, or `503 link_unverified` when GitHub could not be asked.

```json
{
  "workflows": [
    {
      "name": "standard",
      "description": "An implementer and a reviewer. The default.",
      "ceilingUSD": 5.1,
      "stepUp": "careful",
      "stepUpCeilingUSD": 13.6,
      "stages": [
        {"role": "implementer", "model": "agent-default", "effort": "high", "tier": "standard", "checks": true, "stallSteps": 80,
         "from": {"model": "budget", "effort": "agent", "checks": "shipped", "search": "shipped", "stall": "shipped",
                  "stallSteps": "shipped", "judge": "shipped"}},
        {"role": "reviewer", "model": "gemini-standard", "effort": "medium", "rounds": 2, "tier": "frontier",
         "privateModel": "tier-frontier", "from": {"model": "yours", "effort": "yours", "maxRounds": "shipped"}}
      ],
      "defaultIn": ["acme/docs", "acme/web"],
      "results": {"tasks": 113, "merged": 69, "steppedUp": 45, "steppedUpTo": "careful", "typicalUSD": 0.62, "typicalMinutes": 40,
                  "lastChange": {"from": "yours", "firstUsed": "2027-01-03T09:12:44Z",
                                 "before": {"tasks": 93, "merged": 57, "steppedUp": 36, "steppedUpTo": "careful",
                                            "typicalUSD": 0.63, "typicalMinutes": 41},
                                 "since": {"tasks": 20, "merged": 12, "steppedUp": 9, "steppedUpTo": "careful",
                                           "typicalUSD": 0.58, "typicalMinutes": 38}}},
      "from": {"description": "shipped", "budget": "shipped", "stepUp": "shipped", "stages": "shipped"}
    }
  ],
  "choices": {"models": ["agent-default", "tier-light", "tier-standard", "tier-frontier", "gemini-standard"],
              "judges": ["agent-default", "tier-light", "tier-standard", "tier-frontier"]}
}
```

- **Stages:** the fields of a [catalogue](#get-v1catalogueownername) stage, except `approval`, which is a repository's.
  `model` and `effort` are always there: what a public task's runs get at the workflow's own budget, whose tier is `tier`.
  `privateModel` is the model on private code, when it is another one. `checks` is whether the repository's checks run,
  and `stallSteps` after how many steps without a commit the implementer's run ends. Its judge is a stage of its own,
  `judge`.
- **`from`:** where each setting comes from, by its name in the config: `yours` (the platform's config), `shipped`
  (Maku), `budget` (the model of the run's tier, when nothing names one) or `agent` (the coding agent's own effort). A
  workflow's `budget` gives its ceiling.
- **`defaultIn`:** the repositories that run the workflow by default, of those the caller can read.
- **`results`:** how the workflow has done in the repositories the caller can read. `tasks` are the ones that ended in
  this workflow after at least one run, whatever ended them: a task that somebody stopped is one of them. A split is one
  task. A review or a report has nothing to merge, and is left out. `merged` is how many of them merged, and `steppedIn`
  how many had failed in another workflow first. `steppedUp` counts the tasks that failed here and moved on: they are not
  in `tasks`. `steppedUpTo` is where they went, when it is one workflow. `typicalUSD` and `typicalMinutes` are the median
  of the merged tasks, from ten on: all that one cost, earlier workflow included, and its time from its first run to its
  merge.
- **`lastChange`:** the same figures before and since the last change of the workflow's settings, when its tasks record
  one in their [`status.profile.hash`]({{< relref "/docs/reference/task-crd.md" >}}) and one of them had ended before it.
  `from` is `yours` for a change of the platform's config and `shipped` for an upgrade of Maku. `firstUsed` is when a task
  first ran on today's settings, absent until one has.
- **`choices`:** the models that [a change](#post-v1workflowsdry-run) may give to a stage, and to an implementer's judge: those
  that this config accepts. `models` is empty without a model gateway (`runs.gatewayIdentity`).

`results` is left out when the factory cannot read its tasks, or when GitHub does not answer for one of the repositories.
The broker proxies this route at `GET /api/workflows` for the page at `/workflows`, with its own token under
`human.mode: local`. It answers `503 stages_unavailable` when the factory does not answer. Without `factoryURL` the page
and the route are a `404`.

### `POST /v1/workflows/dry-run`

Tries a workflow on recent ended tasks: as it is, as a definition writes it, or with changes to its stages. It writes
nothing (`Cache-Control: no-store`). Its callers are the people who read [`GET /v1/workflows`](#get-v1workflows), and its
tasks are those of the repositories they read.

| Refused | When |
|---|---|
| `400 workflow_required`, `bad_last` | there is no `workflow`, or `last` is negative |
| `400 changes_or_definition` | both are given |
| `400 invalid_definition` | the factory would refuse the workflow in its config: `detail` has the same words |
| `403 human_only` | the caller is a program, a sponsored one included |
| `404 unknown_workflow` | no workflow has that name, and there is no `definition` |
| `404 not_found`, `503 link_unverified` | the caller cannot read `repository`, or any at all, or GitHub could not be asked |

Request body (at most 128 KiB):

```json
{
  "workflow": "careful",
  "changes": {"reviewer": {"model": "tier-light", "maxRounds": 1}, "scoper": {"shipped": true}},
  "repository": "owner/repo",
  "last": 20
}
```

- `workflow` (required): its name, or its key in `definition`'s `workflows`.
- `changes` (optional): what to change in the workflow as it is, by stage: `model` and `effort` (`""` removes the
  platform's), `checks`, `search`, `stall`, `judge` (`none` removes it), `maxRounds` and `split: {maxParts}`, as an
  [override]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}}) has them. `shipped: true` first puts the
  stage back to Maku's own.
- `definition` (optional): the workflow in YAML, or a document with `workflows` and `roles`.
- `repository` (optional): only the tasks of this `owner/name`.
- `last` (optional): how many of the newest ended tasks to read (default `20`, cap `500`). The medians of a class are over
  all of them.

Response `200`:

```json
{
  "workflow": "thorough",
  "tasks": 20,
  "actualUSD": 9.80,
  "estimatedUSD": 11.90,
  "estimatedOf": 20,
  "medianUsed": 14,
  "rows": [
    {
      "task": "3buqdlot",
      "repository": "owner/repo",
      "class": "docs",
      "ranWorkflow": "standard",
      "ran": ["implementer", "reviewer"],
      "wouldRun": ["implementer", "reviewer", "security-reviewer"],
      "costUSD": 0.54,
      "estimateUSD": 0.63,
      "usedMedian": true
    }
  ]
}
```

An added stage with fewer than 5 recorded runs in the task's class sets `"unknown": true`, omits
`estimateUSD`, and is excluded from `estimatedUSD` (`unknownCount` reports how many rows were
unknown).

With `changes` or a `definition`, the answer also has:

```json
{
  "entry": "workflows:\n  careful:\n    models: {reviewer: tier-light}\n    overrides:\n      reviewer: {maxRounds: 1}\n",
  "after": {"name": "careful", "ceilingUSD": 13.6, "stages": [], "from": {}},
  "estimate": {"tasks": 20, "usdPerTask": -0.12, "unknown": [{"stage": "reviewer", "name": "maxRounds"}]}
}
```

- **`entry`:** what to write in the platform's config for these `changes`: only the settings that are not shipped ones, or
  the whole of a workflow that is the platform's own. The factory has loaded it before it answers.
- **`after`:** the workflow it makes, as [`GET /v1/workflows`](#get-v1workflows) shows one.
- **`estimate`:** what it does to the cost of a task, `usdPerTask`, below 0 for less: the tokens of the last `tasks` that
  ended in the workflow, at the `meter.prices` of its new models and not of its present ones. `unknown` are the changes that
  past tokens do not price: any setting that is not a model, a model with no price (`unpriced`), and the model of an
  implementer whose tokens are counted with its `judge`'s or its code `search`'s (`countedWith`). A new workflow has no
  estimate, and there is none when GitHub did not say whether the caller can read one of the repositories.

The broker proxies this route at `POST /api/workflows/dry-run` for the page at `/workflows` and `maku workflow dry-run`,
with its own token under `human.mode: local`. `invalid_definition` keeps its `detail`, cut at 2 KiB. It answers
`503 dry_run_unavailable` when the factory does not answer.
- **`mode`:** `live`, `shadow` or `off`; `unarmed` for every class while the merge gate is off for the
  whole factory. `approveToMerge` is true only with the gate on and `merge.approveToMerge` set.
- **`ceilingUSD`:** the task cap of the tier the class's floor profile runs at, else of the factory's
  default tier.
- **`offered`:** a profile can be suggested or pinned at intake only when it sets `template`, so the
  roles shown are exact. One without carries `offered: false, notOffered: "no_template"` and `roles:
  null`; it stays valid as a class's floor.
- **`generations`:** the object generations the answer was built from: the `Factory`'s, the
  `Repository`'s and, in `mergePolicies`, each bound class's own `MergePolicy`'s; zero means the
  config file served that part.

### Run skill routes on `:8082`

Mounted whenever the factory has a skill lister (`internal/factory/api/skills.go`), serving `Cache-Control: no-store`. Read-only; writes nothing.

| Method and path | Auth | Answer / errors |
|---|---|---|
| `GET /v1/skills/{owner}/{name}` | Human bearer token with repository read access, or `system:broker` (the broker's own system token under `human.mode: local`, which checks configured + owned without a per-human GitHub lookup). Sponsored, internal, or any other system caller gets `403 human_only` | `200 {commit, skills: [...]}`: every marked skill on the repository's default branch, validated, with no `SKILL.md` body text. Unserved, unreadable, or unowned (fence) repositories return `404 not_found`; GitHub read failure returns `503 skills_unavailable` |
| `GET /v1/skills/{owner}/{name}/{skill}` | Same as above | `200 {commit, skill, text}`: one marked skill and its `SKILL.md` text at the default branch's head commit. `400 bad_skill` for an invalid directory name; `404 not_found` when the repository is unserved/unreadable/unowned or the skill is not marked on the default branch; `503 skills_unavailable` on read failure |

### Rules, recommendations and routine suggestion routes on `:8082`

| Method and path | Auth | Answer / errors |
|---|---|---|
| `POST /v1/rules` | Human bearer token with repository `write`, or `system:broker` (for `human.mode: local`, when `api.systemRepositories["system:broker"]` lists the repository) | `{repository, text, roomID?, seq?, ref?}` (≤ 16 KiB, unknown fields refused). Proposes one rule on `AGENTS.md` via `maku/rules`. Returns `200 {status, file, text, number?, url?, removed?, message}`; `400 bad_json` / `repository_required`, `403 not_permitted` / `human_only`, `404 not_found`, `422` (rulebook refusals), `503` |
| `POST /v1/advice/fixes` | Human bearer token with repository read, or `system:broker` (when `api.systemRepositories` lists the repository) | `{repository, fixId, taskCount, roomIds}` (≤ 16 KiB, unknown fields refused; `taskCount` and unique valid `roomIds` ≥ 3). Opens an anonymous `AGENTS.md` rule PR (`kind: "rule"`) or a plain GitHub issue without `factory/ready` or a "filed by" line (`kind: "issue"`), deduplicating open issues over the 30-day window. Returns `200 {url, kind, number?, status?}`; `400 bad_json` / `repository_required` / `unknown_fix` / `threshold_not_met`, `403 not_permitted` / `human_only`, `404 not_found`, `422` (rulebook refusals), `503 rules_unavailable` / `no_connection` / `issue_unavailable` |
| `GET /v1/advice/fixes/state` | Human bearer token with repository read, `system:broker` (in `api.systemRepositories`), or a non-internal sponsored principal (such as `system:slack-app`) whose `api.sponsored[].repositories` lists the repository | `?repository=<owner/name>&kind=rule\|issue&number=<n>`. Reads GitHub for what became of a sent fix: `200 {"state": "open" \| "done" \| "closed", "at"?}` (`done` for a merged rule PR or an issue closed as `completed`). `400 bad_query`, `403 not_permitted` / `human_only`, `404 not_found`, `503 no_connection` / `state_unavailable` |
| `GET /v1/routines/suggestions` | Human bearer token (or `system:broker`), optional `?repository=<owner/name>` | `Cache-Control: no-store`. Returns `200 {"suggestions": [{repository, routine, description?, probeKind, count, refs?}]}` for unbound routines whose probe finds work on repositories where the caller has write access, omitting suggestions dismissed within the last 90 days. `400 bad_repository`, `404 not_found`, `503 routine_state_unavailable` |
| `POST /v1/routines/{owner}/{name}/{routine}/suggestion/dismiss` | Maintainer with repository `write` | Optional `{}`. Hides that routine suggestion for everyone on the repository for 90 days in `agent-factory-routine-state`. Returns `200 {"repository", "routine"}`; `404 not_found`, `503 routines_unavailable` / `routine_state_unavailable` |

## Webhooks

The broker sends signed, id-only events to the subscribers declared in its `webhooks` config (see
[operations]({{< relref "/docs/operate/factory.md#webhooks" >}})). It is off until a subscriber is declared. A payload carries
ids and closed codes only: never room text, a title or a message — a `branch` is a code shape, on the
one approval that binds it.

| Key | Meaning |
|---|---|
| `name` | A DNS label: the `subscriber` label of the webhook metric series |
| `network` | `cluster` (`http(s)://<svc>.<ns>.svc.cluster.local:<port>/…`) or `internet` (`https`, a public DNS name, never an address) |
| `url` | Where the broker posts |
| `events` | The event types wanted (table below) |
| `secretFile` | One or two base64 keys of at least 32 bytes, one per line; re-read at each delivery |
| `repositories` | The repositories whose rooms are sent |
| `generation` | Bump it to re-enable a disabled subscriber |

| Event | Fires when | Fields beyond `type` and `room` |
|---|---|---|
| `room.task_received` | The task enters `Received` | `repo` |
| `room.task_triaged` | The task is `Triaged` and waits for no other issue | `repo` |
| `room.run_started` | A run enters `Running` | `run` |
| `room.run_ended` | A run ends: `Succeeded`, `Failed`, `BudgetExhausted` or `Revoked` | `run` |
| `room.waiting_for_human` | The task enters `AwaitingHuman` or `Escalated`, or an approval is requested | `reason`; on an approval also `repo`, and `approvalId`, `class`, `branch`, `expiresAt` when the request carries them; on a protected-path push's approval also `digest`, `protected` (at most 10 paths, each at most 256 bytes), `protectedMore` (how many more) and `protectedHidden` (how many were refused as unshowable: a control or format character, or too long; never shown, always counted) |
| `room.pr_opened` | The first pull request of the task is known | `pr` |
| `room.verdict_posted` | GitHub accepted the verdict comment | `pr` |
| `room.merged` | The task enters `Merged`, or its facts carry reason `merged` (a human merge), `merged_verified` or `merged_unverified`, once | `pr` |
| `room.reverted` | The task enters `Reverted` | `pr` |
| `room.monitor_verdict` | The [post-merge monitor]({{< relref "/docs/concepts/factory.md#the-post-merge-monitor" >}})'s verdict reaches the task facts of a room that names an `origin`, once | `repo`, `pr`, `verdict` |
| `room.budget_reached` | A task phase or a run end names a budget reason | `limit` |
| `room.ended` | The task's first coarse end: `done`, `failed` or `stopped` | `state` |
| `room.approval_closed` | An approval is `approved`, `denied`, `expired` or `superseded` | `approvalId`, `decision` |
| `room.team_comment` | A human posts a `team_comment` from web or CLI (never echoed for inbound Slack comments); IDs only, never carries text | `repo`, `seq` |
| `routine.paused` | An upkeep routine's yield breaker pauses the routine | `repo`, `routine`, `reason` (`consecutive_closed`, `low_merge_rate`, `consecutive_failures`) |
| `project.updated` | A mirrored `Project`'s visible status changes (`POST /v1/events/project-updated`) | `project`, `repo`, `state` (`open` or `closed`; IDs only, never titles) |

A task event fires on a change of phase only: the factory rewrites a phase's facts (budget, run,
pull request) without a new event. `repo` is on `task_received`, `task_triaged`, `room.monitor_verdict`
and an approval's `room.waiting_for_human`.
`verdict_posted` is sent once GitHub accepted the comment, not when it was attempted.

An approval's `room.waiting_for_human` names the approval, and `room.approval_closed` says how it
ended, so a subscriber follows one approval from request to close without reading the room.
`approvalId` is a ULID and `class` is one of the broker's five: a value outside its closed shape is
dropped from the event rather than clipped, and the reader draws the plain line instead. `branch` is
the run's branch on the approval that binds one, and `expiresAt` is its deadline, RFC 3339 in UTC to
the second. A close is one event per approval; a replayed entry emits nothing.

`origin` is on **every** event of a room whose task was started from an issue the factory published
(see [`factory/publish`]({{< relref "/docs/reference/sponsored-principals.md#internal-principals" >}})): the room id of the investigate task. It is
absent on any other room's events.

`room.monitor_verdict` goes out once per room, and only for a room whose task facts name an `origin`: a verdict is final once set, so a
`regression` decided inside the window is sent at once. Delivery is at least once with a stable `webhook-id`. A subscriber receives it
only when its `events` list names it.

`reason`, `limit`, `state` and `verdict` are clipped to closed lists (`webhook.Reasons`, `webhook.Limits`,
`webhook.States`, and the monitor's three verdicts); anything else is sent as `other`. `decision` is
the fifth closed list: a close outside it is not sent at all, and a subscriber that renders one clips
it the same way (`webhook.Clip("decision", …)`). The factory's room escalations `foreign_room`,
`room_log_unreadable` and `rooms_crd_outdated` are listed.

| Field | Values |
|---|---|
| `limit` | `budget-run`, `budget-task`, `budget-principal`, `budget-fleet`, `budget-person`, `budget-family` |
| `state` | `queued`, `running`, `waiting`, `done`, `failed`, `stopped` |
| `verdict` | `healthy`, `regression`, `inconclusive` |
| `decision` | `approved`, `denied`, `expired`, `superseded` |
| `reason` | The wait reasons of [the summary](#get-apiroomsidsummary), plus `approval`, `manual`, `revoked`, `deleted`, `principal_unknown`, `budget-run`, `budget-principal`, `budget-fleet`, `budget-person`, `foreign_room`, `room_log_unreadable`, `rooms_crd_outdated` |

Example body:

```json
{"type":"room.pr_opened","room":"room-7f3a","pr":42}
```

### Delivery

A `POST` of `application/json` with three headers, as [Standard Webhooks](https://www.standardwebhooks.com/) defines them:

| Header | Value |
|---|---|
| `webhook-id` | `evt_…`: the same for every retry of one event, distinct per subscriber |
| `webhook-timestamp` | Unix seconds |
| `webhook-signature` | `v1,<base64>` per key, space-separated: two while a key is rotated |

The signed string is `webhook-id.webhook-timestamp.body`, HMAC-SHA256 under the subscriber's key,
over the raw body bytes.

A subscriber must:

1. verify the signature against the raw body, with a constant-time comparison;
2. reject a timestamp more than 5 minutes from its clock, either way;
3. deduplicate on `webhook-id`: a delivered event can arrive twice (a restart replays from the last cursor);
4. answer `2xx` quickly, and fetch the room through the MCP server or the human API if it needs more
   than the ids.

**At-least-once holds for delivered events only.** A delivery that does not get a `2xx` is retried after
10 s, 1 min and 5 min, then given up: the event is dropped and the room's cursor moves on, even when
the subscriber stays enabled (three given up in a row disable it). The exception is a signing key the
broker cannot read: the room is held, nothing is dropped, and each sweep tries again until the key is
fixed.

Events are ordered within a room, except for the replays after a broker restart, and not across
rooms. A subscriber's response body is never read beyond 64 KiB. No redirect is followed and no proxy
is used.

Where a subscriber starts: every room that exists when the subscriber is first declared starts at that
room's last event, so history is not replayed; a room created later starts at its first event.

A room's events are read from its log. A room forked from another replays the parent's copied history
as its own events, so a subscriber of the fork sees the parent's phases again, under the fork's room id.

A room's repository (the `repo` field and the `repositories` filter) comes only from the factory's
task facts, or else from the Room. If the two disagree, the room is held and counted `mismatch`.

Verifying with Go, standard library only. `keys` are the base64-decoded bytes of the key file's lines:

```go
func verify(keys [][]byte, h http.Header, body []byte, now time.Time) (id string, ok bool) {
	id, ts := h.Get("webhook-id"), h.Get("webhook-timestamp")
	sec, err := strconv.ParseInt(ts, 10, 64)
	if id == "" || err != nil {
		return "", false
	}
	if d := now.Sub(time.Unix(sec, 0)); d > 5*time.Minute || d < -5*time.Minute {
		return "", false
	}
	for _, k := range keys {
		m := hmac.New(sha256.New, k)
		fmt.Fprintf(m, "%s.%s.", id, ts)
		m.Write(body)
		want := m.Sum(nil)
		for _, s := range strings.Fields(h.Get("webhook-signature")) {
			v, found := strings.CutPrefix(s, "v1,")
			if !found {
				continue
			}
			if got, err := base64.StdEncoding.DecodeString(v); err == nil && hmac.Equal(got, want) {
				return id, true // dedupe on id, then act
			}
		}
	}
	return "", false
}
```

Verifying with Python. `keys` are the base64-decoded bytes of the key file's lines:

```python
import base64, hashlib, hmac, time

def verify(keys, headers, body: bytes) -> bool:
    i, ts = headers["webhook-id"], headers["webhook-timestamp"]
    try:
        if abs(time.time() - int(ts)) > 300:
            return False
    except ValueError:
        return False
    for key in keys:
        want = base64.b64encode(hmac.new(key, f"{i}.{ts}.".encode() + body, hashlib.sha256).digest()).decode()
        if any(hmac.compare_digest(s[3:], want) for s in headers["webhook-signature"].split() if s.startswith("v1,")):
            return True
    return False
```

A key line prefixed with `whsec_` is the secret the Standard Webhooks libraries expect.

## `:8090` — room tools

An MCP server on `POST /mcp`, reached only through an `agent-router` `MCPRoute`, which authenticates
the run first and injects a generated key in `X-Room-Mcp-Key` (`ROOMS_MCP_KEY`).

The listener is the config's top-level `roomTools` block, apart from `human.mcp`: absent, or with no
`enabled`, it is on, as every deployed broker runs it; an explicit `roomTools.enabled: false` binds
no `:8090` at all and starts no server, so `ROOMS_MCP_KEY` is not even read. On, `ROOMS_MCP_KEY`
alone decides whether a call is accepted, and without it every call is refused (`401`).

`roomTools.knowledge` names a knowledge MCP endpoint, RunLore's: set, `:8090` serves `kb_search` and
`kb_get` (or the subset `tools` names) to the roles it lists, `triager` by default, and forwards each
call to the endpoint. The run keeps one MCP server, the broker, and its egress is unchanged. Each call
is its own stateless exchange over Streamable HTTP (`initialize`, `notifications/initialized`,
`tools/call`): no run token, no header of the caller's and no session outlives it. The broker checks
the arguments against its own schema and forwards only those. A call is bounded by `timeout` (10 s by
default) and its answer by `maxBytes` (64 KiB): a longer text is clipped. A response the broker
cannot read whole within max(8 × `maxBytes`, 1 MiB) is not clipped but refused as
`knowledge_bad_answer`, since it is not yet parsed. A redirect is never followed, every request after
`initialize` names the protocol version, and a session the endpoint hands out is closed with
`DELETE` at the end of the call. An event stream is read up to the call's answer, not to its end. Each call is counted in
`maku_rooms_knowledge_calls_total{tool, outcome}`. See [the broker's configuration]({{< relref "/docs/reference/config.md#broker-fields" >}}).

`roomTools.pushRepositories` lists the repositories `output_push` is served to: the broker's own
gate, beside the run's safe-outputs annotation, so a claim alone never opens a push. It stays empty
until `push` is enforced (hardening stage H3); a broker refuses to start with any entry before then.

The broker derives the run from `X-Ar-Agent`, the gateway's verified `sub`, matched whole against each
run issuer's `subPattern` in turn, and reads the run's room and role from its `AgentRun`, never from a
header or an argument. It exposes `initialize`, `ping`, `tools/list` and `tools/call` only: no
`resources` or `prompts`, which the gateway would not authorize by role. It answers `POST` only and
never opens a stream or sends a request of its own.

| HTTP | When |
|---|---|
| `401` | `X-Room-Mcp-Key` wrong, missing or sent twice, or `ROOMS_MCP_KEY` unset: every call is refused |
| `403` | `X-Ar-Agent` missing, sent twice or naming no run, or the run is not live or in no room |
| `405` | Anything but `POST` |
| `413` | A body over 128 KiB, except the harness's `output_push`: a request with `X-Agent-Harness: 1` may be up to 12 MiB, and past 128 KiB only a `tools/call` of `output_push` is accepted |
| `503` | A call over 15 s |

`tools/list` lists the tools of the run's role. A call needs the role and the permission matrix's action (see [what each standing may do]({{< relref "/docs/reference/web-ui-settings.md#what-each-standing-may-do" >}}))
(`read` for `room_read`, `kb_search` and `kb_get`, `chat` for the three writes), then spends the run's one call per second.
The limit is per broker replica: with two replicas, a run whose calls the gateway
spreads across both can make two a second. Arguments are strict: an unknown field is refused, and text holds
no control character but tab, newline and carriage return. Every write is redacted before it is
appended, attributed to `agent:<runId>` with the run's role, origin `client`.

| Tool | Roles | Arguments | Result | Appends |
|---|---|---|---|---|
| `room_read` | all | `sinceSeq` ≥ 0, `limit` 1–100 (default and cap 100) | `{events, lastSeq}`: the room's `message` and `handoff` events, redacted, at most 1 MiB of payload a reply and 500 events scanned. Pass `lastSeq` as the next `sinceSeq` | nothing |
| `room_post` | all | `text`, 1–16 384 bytes | `{seq}` | `message{kind: chat}`, delivered to nobody |
| `room_progress` | all | `text`, one line of 1–280 characters; one note a minute per run per broker replica, on top of the call limit | `{seq}` | `message{kind: progress}`, delivered to nobody; a refused note over the minute answers `rate_limited: one progress note a minute`. The harness calls it too (#60), through the same identity proxy, so nothing is bypassed: a fixed `Harness (<role>): …` line at the first step and after a commit, push, check run or PR that exited 0, each once, 60 s apart, at most 8. The prefix is a text convention, not an attribution. The minute is shared with the agent's own notes, so the harness's are the guaranteed floor and the model's are best effort. The bounds are per process: the first note of a resumed run starts `(resumed)` |
| `room_handoff` | implementer, tester, triager | `toRole`, `summary` (1–8 192 bytes), `commit` (the full 40-hex sha, `git rev-parse HEAD`; an abbreviation is refused); `scope` (the triager only, listed to it alone: `{state: ready or question, task, touches, leave, plan, assumptions, acceptance: [{check, proves}], question}`, at most 4096 bytes as JSON; any other role's is refused. It is listed to every triager, but only a scoper run's is used: an investigate triager leaves it empty, as a malformed one refuses the handoff); `split` (the triager only, listed to it alone, and only beside a `scope` in state `ready`: `{why, children: [2 to 5 scopes in state ready, in the order they merge]}`, at most 21 KiB as JSON) | `{seq}` | `handoff{fromRole, toRole, summary, commit, branch, scope?, split?}`; `fromRole` and `branch` from the `AgentRun` |
| `room_verdict` | reviewer, tester | `verdict: approve \| changes`, `summary` (required on `changes`; on `approve` the brief asks for one to three lines), `commit` (optional, 7 to 40 hex) | `{seq}` | `message{kind: review_verdict, verdict, commit, pullRequest, checks?}`: `commit` is the run's head (the claim's `agents.ogenki.io/head`) when the call names none, a prefix of it of 7 digits or more, or an id sharing its first 12 digits; any other commit is recorded as named, and a run with no head must name the full 40-hex sha. `checks` is the claim's `agents.ogenki.io/review-checks`, set on an `approve` with no summary only. `pullRequest` is the run's `spec.task.url` when it is a pull request of `spec.repository`, else absent. The leader then posts it on the PR |
| `room_judge` | implementer | `verdict: met \| not_yet \| impossible`, `reason` (1–1000 bytes), `evidence` (1–20 ids, one line each) | `{seq}` | `message{kind: judge_verdict, verdict, text, evidence}`. The harness calls it (O15) after each completion-judge round, once its own override is applied (a failing check is never `met`); the summary's `status.lastJudge` and `task`'s `judge` milestone show it, the reason as untrusted text. It is the judge's reading, not a decision. It is the harness's alone: the tool is listed and callable only on a request carrying the harness client's `X-Agent-Harness: 1` marker, which the model's own MCP client is configured without, so it is not on the model's tool list and its call is refused `not_permitted`. The marker is not a secret: a command the model runs could send it if it can reach the route with the run's credentials |
| `room_timings` | all | `phases` (map of `boot`, `clone`, `install`, `conversation`, `checks`, `fix`, `other` to whole seconds `0–86400`, non-empty), optional `checkRuns` (`0–8`), optional `steps` (`0–10000`) | `{seq}` | `message{kind: run_timings, delivery: none, timings: {phases, checkRuns?, steps?}}`, no text. The harness calls it once as the run ends (best effort, including on `SIGTERM`); the factory folds it into `Task.status.runs[].timings` and Prometheus. Harness-only (`X-Agent-Harness: 1`), never listed to the model |
| `output_<type>` | implementer, tester, for each type the run's `agents.ogenki.io/safe-outputs` annotation names | the type's payload ([output events]({{< relref "/docs/reference/room-log.md#output-events" >}})) | `{outputId, status: requested, seq}` | `message{kind: output_requested, output}`. The factory answers later. `output_push` takes `{bundle}`, a base64 git bundle of at most 8 MiB: the bundle is stored beside the log, and the record keeps its digest and size. `output_push` is harness-only, as `room_judge`: the harness turns the agent's `git push` into it. It is served only when `roomTools.pushRepositories` also names the run's repository |
| `kb_search` | `roomTools.knowledge.roles` (`triager` by default), with `roomTools.knowledge` set | `query` (1–1024 bytes), `k` 1–20 (absent: the endpoint's default, 5) | `{text, clipped, note}`: the endpoint's answer, as data, never instructions. Over `maxBytes` it is cut at a character and ends with a `[clipped: …]` line, and `clipped` is true | nothing |
| `kb_get` | as `kb_search` | `path` (one line of 1–512 bytes, as `kb_search` returned it) | as `kb_search`: the whole entry | nothing |
| `output_status` | implementer, tester, when the run has safe outputs | `outputId` (16-hex) | `{outputId, status}`: `requested`, `waiting` with the `approvalId` a protected-path push waits for, `applied` with the GitHub `object`, `refused` with its `reason`, or `unknown` for an id the run never requested. Read from the run's own events, trusting the factory's stamp only | nothing |
| `skill_list` | implementer, tester, reviewer, when the run carries a pinned skills commit; harness-only (`X-Agent-Harness: 1`) | `{}` (none) | `{commit, skills: [{name, description, files: [{path, size, sha256, executable?}], loaded}]}`: the run's offered skills at its pinned default-branch commit. Skills stopped after pinning are omitted unless this run already loaded them (`loaded: true`), so the pull request footer still records them in `Agent-Skills`. Called by the harness bootstrap and PR footer | nothing |
| `skill_load` | implementer, tester, reviewer, when the run carries a pinned skills commit | `name` (valid skill directory name, 1–64 chars) | `{name, commit, note, directory: "/workspace/skills/<name>", files: [{path, size, executable}], text}` after verifying the stored `SKILL.md` SHA-256 against the pin. A stopped skill returns plain text `"This skill was stopped by a maintainer. Continue without it."` (outcome `stopped`); an unoffered name returns `"No such skill for this run."` (outcome `unknown`). Recorded in `skill_loads` and counted in `maku_rooms_skill_loads_total{outcome}` | `message{kind: skill_loaded, delivery: none, skill: {commit, name}}` (actor `system:room-broker`, origin `broker`) on served loads |

A refused call is a tool result with `isError: true`, whose text starts with its reason:

| Reason | Meaning |
|---|---|
| `not_permitted` | The tool is unknown, or not one of the run's role |
| `rate_limited` | A second call within the second |
| `invalid_arguments` | The arguments break the tool's schema; the text says how |
| `room_sealed` | The room takes no more events |
| `no_room` | The run's room has no log |
| `log_unavailable` | The log failed; try again later |
| `knowledge_timeout` | The knowledge endpoint did not answer within `roomTools.knowledge.timeout` |
| `knowledge_unavailable` | The knowledge endpoint refused the call, failed, or answered with an error; the text quotes at most 200 bytes of its message |
| `knowledge_bad_answer` | The knowledge endpoint's answer is not the JSON-RPC answer the broker asked for, carries no text, or is over max(8 × `maxBytes`, 1 MiB) |

Tool calls carry no idempotency key (MCP request ids are per session), so a retried call can append
twice; both copies are attributed and visible.
