---
title: "The Room CRD"
weight: 40
description: "Room (maku.ogenki.io/v1alpha1): a room's owner, members, approval mode, data class and repository, and the status the broker projects from its log, including the task facts the room list filters on."
diataxis: reference
aliases:
  - /docs/room-crd/
---

`Room` (`maku.ogenki.io/v1alpha1`), namespaced, with a `status` subresource
(`api/v1alpha1`, generated into `config/crd/maku.ogenki.io_rooms.yaml`). `kubectl get rooms`
prints `Phase`, `Driver`, `Seq`, `Pending` and `Class`.

**Name.** A CEL rule requires an 8-character base32 room id: `self.metadata.name.matches('^[a-z2-7]{8}$')`, message
`a Room is named with a C2 id: 8 characters of [a-z2-7]`.

| `spec` field | Type | Required | Default | Validation | Meaning |
|---|---|---|---|---|---|
| `owner` | string | yes | — | `^(human:[A-Za-z0-9@._-]+\|system:[a-z0-9-]+)$`, at most 261 characters | Who owns the room. 261 = OIDC's 255-character `sub` plus `human:` |
| `driver` | string | yes | — | Same as `owner` | The initial driver-token holder; afterwards the log decides |
| `members` | list, map keyed by `principal` | no | — | At most 20 | Humans, a sponsored `system:` watcher, or a GitHub login approver; runs join through their own `spec.roomRef` |
| `members[].principal` | string | yes | — | `^((human\|system):[A-Za-z0-9@._-]+\|github:[A-Za-z0-9][A-Za-z0-9-]{0,38})$`, at most 261 characters. CEL: a `system:` member is a watcher and never an approver; a `github:` member is a watcher with `approver: true` | A `github:` member is how the factory lists a task's repository maintainers and sponsor. It grants nothing on the room page; only the Slack decide route reads it, against the clicker's current GitHub login |
| `members[].role` | string | yes | — | `watcher`, `collaborator`, `owner` | Cumulative room role |
| `members[].approver` | bool | no | `false` | — | The approver flag |
| `approvals` | object | no | `{}` | — | Present even when omitted, so its own defaults apply |
| `approvals.profile` | string | no | `attended` | `attended`, `unattended` | The approval mode. `attended`: `forge.pr`, `forge.other` and `mcp.write` ask a human, denied after 30 min. `unattended`: no human by default, so `forge.pr` is allowed and `forge.other`, `mcp.write` and `egress.new` are denied outright; a class overridden to `human` waits `approvals.ttl`, then is denied |
| `approvals.overrides` | map | no | — | Keys: `forge.push`, `forge.pr`, `forge.other`, `mcp.write`, `shell.high`; values: `allow`, `deny`, `human` | Per-class override of the approval mode |
| `approvals.ttl` | string | no | `4h` | `^[1-9][0-9]{0,3}(m\|h)$` (at most 9999h) | Auto-deny delay for an unattended approval |
| `approvals.fourEyes` | bool | no | `false` | — | The approver must not have prompted the turn |
| `retention` | string | no | `90d` | `^[1-9][0-9]{0,3}d$` | How long the sealed log is kept; immutable |
| `dataClass` | string | **yes** | — | `public`, `internal`; immutable | Runs requested for this room inherit it |
| `repository` | string | no | — | `^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$` | The repository every run of the room acts on; the factory refuses a run request naming another. A room without one binds to no repository |

| `status` field | Type | Meaning |
|---|---|---|
| `phase` | string | `Open`, `Active`, `Idle`, `AwaitingHuman` or `Closed` ([A room's phases]({{< relref "/docs/concepts/glossary.md#a-rooms-phases" >}})) |
| `lastSeq` | integer | The log's high-water mark |
| `driver` | string | The current driver-token holder |
| `driverEpoch` | integer | Bumped on every driver change |
| `pendingApprovals` | integer | Undecided approvals |
| `observedGeneration` | integer | The `spec` generation last projected |
| `task` | object | The last task facts the factory wrote into the room, projected so the room list filters without reading every log: `phase` (≤ 32), `issueAuthor`, `labelledBy`, `prAuthor` (each ≤ 64), `prReviewers` (≤ 16), `issue`, `issueTitle` (≤ 500), `pr` |

The broker's leader writes `status` from the log and the room's runs every 15 seconds:

![Room Crd. Open; Active; Idle; AwaitingHuman; Closed; 2 to Open: created, log seq 1; Open to Active: a run is Running; Active to Idle: run ended; Idle to Active: next run starts; Active to AwaitingHuman: approval pending, or 30 min without an event; AwaitingHuman to Active: decided, or events resume; Idle to Closed: closed, sealed, or deleted; Active to Closed: log sealed; Closed to 8: retention elapsed](/images/diagrams/docs-reference-room-crd-room-crd.svg)

Deleting a `Room` runs the `maku.ogenki.io/room-log` finalizer: its runs are deleted and the log is
sealed, then kept for `retention` ([a room's phases]({{< relref "/docs/concepts/glossary.md#a-rooms-phases" >}})).
The factory creates one room per task; a person creates one through **Investigate with an agent**
or `maku fork`. A minimal room:

```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: Room
metadata: {name: 3kq7x2ma, namespace: agent-system}
spec: {owner: "system:factory", driver: "system:factory", dataClass: public, repository: acme/platform}
```
