# maku-slack

The factory's Slack App ([Slack App](https://maku.build/docs/use/interfaces/slack/)) as a chart. Install it through the
umbrella chart as `slack` (`slack.enabled: true`, [values-slack.example.yaml](../agent-factory/values-slack.example.yaml)),
or alone beside a broker and a factory that name it:

- the broker's `broker.webhooks` entry for its `:8081` (`existingSecret` = this chart's `webhookSecret`, including `room.team_comment` for bidirectional Team sync, `project.updated` for live Project cards, and `routine.paused` for upkeep channels);
- `human.mcp.sponsored` on the broker (with `repositories` listing the repositories the Slack App reads for Project cards and coordination views) and `config.api.sponsored` on the factory, both naming `principal`.

Interactive channels default to `feedMode: all`, `syncTeamComments: true`, and `projectCards: true` (`feedMode: off` disables all three unless explicitly overridden). Channels may configure `upkeep` (`repositories`, optional `routines`, optional `notify`, and optional `digest.cron` in UTC) without setting interactive `repositories` or `maxCostUSD`. Scheduled digests fetch `GET /api/routines/digest` through the existing `brokerURL` (`room-broker:8080`), so no additional NetworkPolicy egress rules are needed.

It renders one replica, its Service (`webhooks` 8081, `metrics` 9090, and `events` 8080 under
`transport: events` only), a ServiceAccount that mounts no token, and the config ConfigMap. It renders
no Role: the App reads and writes no Kubernetes object, its thread map is the broker's. The Secrets are
named, never rendered:

| Value | Keys |
|---|---|
| `slackSecret` (`factory-slack-app`) | `bot-token`, `bot-user-id`, and `app-token` (`xapp-`, `connections:write`) under `transport: socket` |
| `principalSecret` (`factory-slack-principal`) | `client-id`, `client-secret`, and `project-id` under the zitadel preset |
| `webhookSecret` (`room-broker-webhook-slack-app`) | `signing-key` |

`slackSecret` is projected key by key: a key the table does not list, such as an older install's
`signing-secret`, is never mounted.

## Transports

| `transport` | Slack reaches the App | Public path | Egress to Slack (443) |
|---|---|---|---|
| `socket` (default) | an outbound WebSocket, opened with `app-token` | none | `slack.com`, `wss-primary.slack.com`, `wss-backup.slack.com` |
| `events` | `POST /slack/events` on `:8080`, for events and button presses alike (set Slack's Interactivity request URL to it too; `/slack/interactions` is an alias of the same door) | through `expose.slack` | `slack.com` |

Under neither does the App hold Slack's signing secret: under the Events API the broker verifies every
request (`human.chat`), so a `signingSecret` value or `config.signingSecretFile` fails the render. Under
`events`, consider a request-rate limit on the public route at your gateway or ingress controller; the
chart renders none.

## Upgrading from the thread-map chart

Earlier versions rendered a Role and the `factory-slack-threads` ConfigMap. The upgrade removes the
Role and RoleBinding; the ConfigMap carried `helm.sh/resource-policy: keep`, so it stays, unused, until
you delete it. Drop any Flux or Argo CD ignore rule written for it.

```bash
kubectl -n <namespace> delete configmap factory-slack-threads
```

The `networkPolicy.apiServer` value is gone: the adapter no longer talks to the Kubernetes API, and a
values file that still sets it fails schema validation. Remove it.
