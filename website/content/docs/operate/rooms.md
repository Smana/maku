---
title: "Operating rooms"
weight: 10
description: "Operate rooms through three windows: the Room CR's status, the broker's metrics and alerts, and SQL on the log; plus the system API, retention, backups and upgrade rules."
diataxis: operations
aliases:
  - /docs/operations/rooms/
---

Operate rooms through three windows: the **`Room` CR's status** (`kubectl get rooms`), the
broker's **metrics and alerts**, and **SQL on the log**. For task lifecycles, rollouts and webhooks
see [Operating the factory]({{< relref "/docs/operate/factory.md" >}}); for alerts, troubleshooting
and the kill switch see [Failures and alerts]({{< relref "/docs/operate/failures.md" >}}).

{{< callout type="info" >}}
The commands use the reference deployment's names
([ai-native-ref](https://github.com/Smana/ai-native-ref)): namespace `agent-system`, a CloudNativePG
cluster `xplane-rooms-cnpg-cluster`. On a chart install, use your release namespace (`maku` by
default) and your database's own client.
{{< /callout >}}

![Rooms. Prometheus; maku-broker; kubelet; room-bridge, in each run pod; harness; Web UI · maku · MCP; PostgreSQL, room log; retention CronJob, daily; Object storage, or volume snapshots; Prometheus to maku-broker: :9090/metrics; kubelet to maku-broker: :9090 /startupz /readyz /healthz; room-bridge, in each run pod to maku-broker: :8443 TLS + run token; and 5 more](/images/diagrams/docs-operate-rooms-rooms.svg)

## Health at a glance

```bash
kubectl get rooms -n agent-system                                   # PHASE, DRIVER, SEQ, PENDING, CLASS
kubectl get pods -n agent-system -l app.kubernetes.io/name=room-broker
kubectl get sqlinstance,atlasmigration -n agent-system              # xplane-rooms Ready, schema migrated
kubectl get cluster -n agent-system xplane-rooms-cnpg-cluster       # the CNPG cluster
flux get kustomization room-broker -n flux-system
```

| Probe (`:9090`) | Fails when |
|---|---|
| `/startupz` | The schema is not migrated yet. The first deploy waits up to 10 minutes for CNPG and Atlas |
| `/readyz` | Postgres does not answer, or the Kubernetes caches are not synced |
| `/healthz` | The process is wedged |

The bridge's `/healthz` on `:8085` fails only when the harness was reachable and has been silent for
over 60 s; it never depends on the broker.

## Metrics

Served on `:9090/metrics`, scraped by the umbrella chart's `ServiceMonitor` `room-broker` when
`monitoring.serviceMonitor.enabled` ([observability]({{< relref "/docs/install/observability.md" >}})). Traces, from the factory and
from each run, are in [Observability]({{< relref "/docs/install/observability.md#traces" >}}). The broker records them through the
OpenTelemetry metric API with a Prometheus exporter that adds no suffix, so the names below are
exposed byte for byte.
`rooms`, `maku_rooms_approvals_pending` and `maku_rooms_last_event_timestamp_seconds` come from the Room
controller, which runs on the leader only. A room keeps its last values until its next successful
reconcile, so a database outage freezes them rather than emptying them, and it leaves them once its
`Room` is gone. The append counters see every writer: the bridge API, the controller and the run
events.


Every broker and bridge metric series is listed in [Room broker metrics]({{< relref "/docs/reference/metrics.md#room-broker-metrics" >}}) and [Bridge stall and stub metrics]({{< relref "/docs/reference/metrics.md#bridge-stall-and-stub-metrics" >}}).

## Reading the log with SQL

The web UI and `maku` read rooms; SQL is for what they do not show. Read only: the log
is the audit trail, and a hand-made write defeats it. Run queries as `rooms_broker` where you can,
so the database refuses a mistaken write.

```bash
PSQL="kubectl exec -n agent-system xplane-rooms-cnpg-cluster-1 -c postgres -- psql -d rooms -tA -c"
ROOM=3kq7x2ma
```

| Question | Query |
|---|---|
| The transcript | `$PSQL "SELECT seq, type, actor_id, left(payload::text, 120) FROM events WHERE room_id = '$ROOM' ORDER BY seq"` |
| Is it gapless? | `$PSQL "SELECT max(seq) = count(*) FROM events WHERE room_id = '$ROOM'"` → `t` |
| Why did each run end? | `$PSQL "SELECT run_id, payload->>'phase', payload->>'reason' FROM events WHERE room_id = '$ROOM' AND payload->>'kind' = 'run_phase' AND payload->>'phase' <> 'Running' ORDER BY seq"` |
| Latest redactions | `$PSQL "SELECT room_id, seq, redactions FROM events WHERE redactions <> '{}' ORDER BY ts DESC LIMIT 20"` |
| Who holds the bridge lease? | `$PSQL "SELECT bridge_run FROM rooms WHERE room_id = '$ROOM'"` (`bridge_seen_at` is no longer written; a later migration drops it) |
| Concurrent-run refusals | `$PSQL "SELECT seq, payload FROM events WHERE room_id = '$ROOM' AND payload->>'kind' = 'limit'"` |
| Sealed and when | `$PSQL "SELECT sealed, closed_at, retention, last_seq, bytes FROM rooms WHERE room_id = '$ROOM'"` |
| Append-only, proven | `$PSQL "SET ROLE rooms_broker; UPDATE events SET payload = '{}' WHERE room_id = '$ROOM'"` → `permission denied for table events` |

## The system API from a terminal

The system API needs a token from an allowlisted ServiceAccount (see [API]({{< relref "/docs/reference/api.md#authentication" >}})),
over TLS with the platform CA. From a pod in `agent-system` whose ServiceAccount is in
`systemPrincipals`, and that the broker's CNP admits:

```bash
TOKEN=$(kubectl create token <allowlisted-sa> -n agent-system --audience rooms-system --duration 10m)
curl -s --cacert ca.crt -H "Authorization: Bearer $TOKEN" \
  "https://room-broker.agent-system.svc:8443/v1/rooms/$ROOM/events?afterSeq=0&limit=100"
```

`ca.crt` is the platform CA (`openbao-ca`, the same one `room-broker-ca` copies). Adding an entry
to `systemPrincipals` is a config change and a broker restart. Remove a probe's entry, pod
and ServiceAccount when you are done.

## Retention

The CronJob `room-broker-retention` runs daily at 03:17, as `rooms_retention`. The maku chart renders
it when `broker.database.retentionSecret` names that role's DSN Secret ([the database]({{< relref "/docs/install/database.md" >}})),
on `broker.retention.schedule`. Run it by hand to check it:

```bash
kubectl create job -n agent-system --from=cronjob/room-broker-retention retention-check
kubectl wait -n agent-system job/retention-check --for=condition=Complete --timeout=5m
kubectl logs -n agent-system job/retention-check          # one "purged expired rooms" line per run, with its rooms and events counts
kubectl delete job -n agent-system retention-check
```

The same job deletes the intent samples of channels that opted in, once each is past the `retentionDays` the broker stamped on it (30 by default), and logs one `purged expired intent samples` line. A sample is a person's reply, redacted: nothing else the platform stores holds thread text. It also prunes `advice_answers` with their expired rooms, `advice_tips` and `skill_rec_passes` older than 90 days, and dismissed `advice_fixes` older than 90 days.

Each room's purge runs under its own `statement_timeout` of 10 minutes (`SET LOCAL`, the purge
transaction only), not the broker's 15 s. Keep the CronJob's `activeDeadlineSeconds`, if it sets
one, above 10 minutes, or the job is killed before a large room's purge can finish.

Change a room's retention through `Room.spec.retention` before the room is created: the log copies it
into the room's row once, and the database keeps that value immutable.

## Backups and rebuilds

How you back the log up depends on where it lives ([the database]({{< relref "/docs/install/database.md" >}})):

| Database | Backups |
|---|---|
| Bundled (Tier-1 Pilot) | `postgres.backup.enabled` uploads scheduled `pg_dump`s to S3 or GCS, or rely on CSI `VolumeSnapshot`s of its PVC. The install banner says `db_backups_off` while neither is set |
| CloudNativePG | WAL archived continuously and a daily base backup through the Barman Cloud plugin. Before a teardown, promote a fresh seed: events after the last promoted seed are lost on a rebuild |
| Managed (RDS, Cloud SQL, Azure) | The provider's point-in-time recovery |

A sandbox node's interruption stalls rooms but loses nothing the harnesses still hold.

## Upgrades

Per-release steps are in [Upgrading]({{< relref "/docs/operate/upgrading.md" >}}). The rules that
hold for every release:

| Rule | Why |
|---|---|
| CRDs first (`agent-factory-crds`, same release) | The charts ship no `crds/`; a newer factory or broker writes fields an older CRD prunes or refuses |
| The broker before the factory | The broker decodes the factory's task facts strictly: an older broker answers `400` to a new field, and the factory retries the same facts until the broker rolls |
| Broker image, retention job and migration together | The `migrate` init container (with `broker.database.ownerSecret`) applies the image's migrations before the broker starts; `/startupz` holds until the schema is there |
| Config changes restart the broker | It reads its config once at start: `kubectl rollout restart deployment/room-broker` |
| The bridge rolls with new runs | A run keeps the bridge it started with; the next run gets the new image |
| Room retention is fixed at creation | `Room.spec.retention` is copied into the room's row once and stays immutable |
