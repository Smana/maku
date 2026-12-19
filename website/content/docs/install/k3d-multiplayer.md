---
title: "Local k3d multiplayer"
linkTitle: "Local k3d multiplayer"
weight: 65
description: "Run Maku for a small team on a local k3d cluster with ZITADEL and Slack Socket Mode (zero public ingress), or verify multi-persona flows offline with hack/e2e-stub."
diataxis: how-to
---

A small team can share one Maku install on a local k3d cluster without exposing any cluster port to
the public internet. Pair **ZITADEL** (`preset: zitadel`) for team identity with **Slack Socket
Mode** (`transport: socket`) for chat, and publish only the web front door over a private HTTPS URL
(such as Tailscale Serve or LAN HTTPS) so teammates can reach `roomsURL` from their browsers and
workstations.

```mermaid
flowchart LR
  Team["Teammates<br/>browser · maku CLI · coding agents"] -->|"private HTTPS<br/>(Tailscale Serve / LAN)"| Edge["k3d Gateway or Ingress"]
  Edge --> Proxy["rooms-web-proxy<br/>(oauth2-proxy)"]
  Proxy --> Broker["room-broker :8080"]
  Broker <-->|"OIDC tokens"| Zitadel["ZITADEL<br/>(preset: zitadel)"]
  Broker & Factory["agent-factory"] <-->|"GitHub Apps + OAuth link"| GH["GitHub"]
  SlackApp["maku-slack<br/>(transport: socket)"] -->|"cluster HTTP"| Broker
  SlackApp -.->|"outbound WSS<br/>(zero public ingress)"| Slack["Slack"]
```

## Why ZITADEL instead of Dex

Maku uses up to four OAuth clients at your identity provider: a confidential web client for
`rooms-web-proxy`, a public device-grant client for `maku`, an optional PKCE client for direct MCP,
and a `client_credentials` machine client for `maku-slack`
([Identity (OIDC)]({{< relref "/docs/install/identity.md" >}})).

**ZITADEL** supports all four flows out of the box and is supported directly by the chart's
`zitadel` preset. **Dex is not recommended when `maku-slack` is enabled**: as recorded in
[The IdPs]({{< relref "/docs/install/identity.md#the-idps" >}}), Dex v2.41 and v2.43 refuse the
`client_credentials` grant (`unsupported_grant_type`), so `maku-slack` cannot obtain a sponsored
token from Dex. If you already run Keycloak, Okta, Microsoft Entra ID, Auth0 or Authentik with
`client_credentials` enabled, you can use `preset: generic` instead.

## Small-team setup on local k3d

### 1. Reach `roomsURL` over private HTTPS

Every teammate's browser, `maku` CLI and GitHub OAuth callback must reach the same `https://`
`roomsURL`. Because GitHub's `/link/github/callback` is a browser redirect rather than a server
webhook, `roomsURL` does not need to be public
([Exposure]({{< relref "/docs/install/exposure.md#what-must-be-public" >}})):

- **Tailscale Serve** (recommended for remote teammates): forward your k3d Ingress or Gateway
  listener to a tailnet hostname such as `https://maku.tailnet-name.ts.net`, which gives every
  teammate automatic HTTPS certificates with zero public port forwarding.
- **LAN HTTPS**: serve a local DNS name (for example `https://maku.lan.example`) with a certificate
  trusted by teammates' machines and by the cluster's pods (mount the CA with `extraVolumes` and
  `SSL_CERT_FILE` if private).

### 2. Provision ZITADEL clients and roles

In your ZITADEL project (hosted ZITADEL Cloud or self-hosted in the cluster or tailnet):

1. Create project roles `agents-admin` (platform operators) and `agents-member` (developers) and
   grant each teammate the matching role.
2. Create the required OIDC applications in the same project:
   - **Web client** (confidential, authorization code): redirect URI
     `<roomsURL>/oauth2/callback`.
   - **CLI client** (public/native, device code grant enabled) for `maku login`.
   - **Slack machine user** (`client_credentials` grant) for `maku-slack`.
3. Store the credentials in Secrets in the release namespace (`maku`):
   - `room-broker-oidc`: `web-client-id`, `cli-client-id`, `project-id`, and
     `slack-app-client-id`.
   - `rooms-proxy`: `client-id`, `client-secret`, and a 32-byte `cookie-secret`
     (`openssl rand -base64 32 | tr -- '+/' '-_'`).
   - `room-broker-github-link`: `client_id` and `client_secret` for your GitHub OAuth client with
     callback `<roomsURL>/link/github/callback`
     ([GitHub account link]({{< relref "/docs/install/github-link.md#turning-it-on" >}})).
   - `factory-slack-app`: `bot-token` (`xoxb-`), `bot-user-id`, and `app-token` (`xapp-` with
     `connections:write`).
   - `factory-slack-principal`: `client-id`, `client-secret`, and `project-id`.
   - `agent-factory-sponsored`: `slack-app-client-id` and `project-id` (the Slack machine user's
     client ID and ZITADEL project ID, matching `room-broker-oidc`).
   - `room-broker-webhook-slack-app`: `signing-key` (32+ random bytes, base64-encoded).

### 3. Layer ZITADEL and Slack Socket Mode values

Layer these values over your base k3d or Tier-1 Pilot install values
([Tier-1 pilot]({{< relref "/docs/get-started/pilot.md" >}}),
[Slack App reference]({{< relref "/docs/reference/slack.md#install" >}})):

```yaml
global:
  slack:
    enabled: true
    teamID: T0123ABCD                     # your Slack workspace ID
    transport: socket                     # outbound WebSocket; zero public ingress, no signing-secret
    principal: slack-app

webProxy:
  enabled: true
  existingSecret: rooms-proxy
  cookieSameSite: lax                     # required when ZITADEL is on a different site than roomsURL

expose:
  mode: ingress                           # or httproute with agentgateway
  ingress:
    className: traefik
  web:
    hostnames: [maku.tailnet-name.ts.net]
  networkPolicy:
    from:
      - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: kube-system}}
        podSelector: {matchLabels: {app.kubernetes.io/name: traefik}}

slack:
  image:
    tag: <release-tag>@sha256:<digest>    # digest-pinned maku-slack release image
  preset: zitadel
  issuerURL: https://your-org.zitadel.cloud
  roomsURL: https://maku.tailnet-name.ts.net
  networkPolicy:
    mode: kubernetes
  config:
    channels:
      C0123TEAM:
        repositories: [acme/api]
        maxCostUSD: 5

maku:
  broker:
    webProxy: true
    publicURL: https://maku.tailnet-name.ts.net
    oidc:
      existingSecret: room-broker-oidc
    githubLink:
      existingSecret: room-broker-github-link
    human:
      mode: oidc
      preset: zitadel
      tokenUse: access                    # explicit so layering over generic/Pilot values never leaves id
      issuer: https://your-org.zitadel.cloud
      origin: https://maku.tailnet-name.ts.net
      access: {ttl: 5m}
      groups: {admin: agents-admin, member: agents-member}
      mcp:
        enabled: true
        sponsored:
          - {name: slack-app, clientIDFile: /etc/room-broker/oidc/slack-app-client-id}
    webhooks:
      - name: slack-app
        network: cluster
        url: http://factory-slack-app.maku.svc.cluster.local:8081/webhooks
        events:
          - room.task_triaged
          - room.waiting_for_human
          - room.pr_opened
          - room.verdict_posted
          - room.merged
          - room.reverted
          - room.budget_reached
          - room.ended
          - room.approval_closed
          - routine.paused
        existingSecret: room-broker-webhook-slack-app
        repositories: [acme/api]

maku-factory:
  config:
    api:
      preset: zitadel
      tokenUse: access
      projectIDFile: /etc/agent-factory-sponsored/project-id
      humanIssuer: https://your-org.zitadel.cloud
      groups: {admin: agents-admin, member: agents-member}
      access: {links: broker}
      sponsored:
        - name: slack-app
          clientIDFile: /etc/agent-factory-sponsored/slack-app-client-id
          sponsor: alice
          repositories: [acme/api]
          dailyUSD: 10
          maxCostUSD: 5
          onBehalfOf:
            slackLinks: true
```

Under `transport: socket`, the umbrella chart omits `expose.slack` automatically and requires no
Slack signing secret. Every approval class other than `forge.push` always stays in the OIDC web
UI; under Socket Mode, `forge.push` cards also render as read-only links to the room page unless
`global.slack.allowUnsignedDecisions: true` is set (which raises the persistent
`chat_unsigned_deputy` install-banner warning;
[What each transport proves]({{< relref "/docs/reference/slack.md#what-each-transport-proves" >}})).

### 4. Onboard each developer once

Every teammate completes three one-time steps:

1. **Link GitHub**: open `<roomsURL>/link/github`, sign in through ZITADEL, and confirm their
   GitHub account ([GitHub account link]({{< relref "/docs/install/github-link.md" >}})).
2. **Link Slack**: mention `@maku link` in Slack (or DM the App) and confirm the link page in the
   browser ([Link your account]({{< relref "/docs/use/interfaces/slack.md#link-your-account" >}})).
3. **Configure the CLI**: run `maku configure --from <roomsURL>` and `maku login`, then
   `maku setup <agent>` (for example `maku setup claude`) to register your coding agent.

## Offline multi-persona verification on k3d

Contributors can verify multi-persona collaboration offline against a throwaway k3d cluster using
`hack/e2e-stub` — no ZITADEL tenant, GitHub App or Slack workspace is needed. The stub serves
distinct OIDC tokens, GitHub OAuth account links and repository collaborator permissions for three
built-in test personas alongside the default `dev` user:

| Persona | OIDC group | GitHub login (id) | Repository permission | Maintainer |
|---|---|---|---|---|
| `alice` | `agents-admin` | `alice` (`1001`) | `admin` | yes |
| `bob` | `agents-member` | `bob` (`1002`) | `write` | yes |
| `carol` | `agents-member` | `carol` (`1003`) | `read` | no |

Run the unit tests for the stub's multi-persona OIDC and GitHub endpoints locally (no Docker):

```bash
go test -race -count=1 ./hack/e2e-stub/...
```

Run the end-to-end k3d proof (requires Docker, `k3d`, `helm`, `kubectl`, `jq` and `python3`; uses
an isolated throwaway cluster and kubeconfig):

```bash
task chart:multiplayer:k3d
```

`hack/e2e/multiplayer.sh` builds `maku-broker` and `maku-e2e-stub` from your checkout (or reuses
prebuilt images when `PREBUILT=1`), links `alice`, `bob` and `carol` through the GitHub OAuth PKCE
flow, creates a factory-owned `Room` and `Project`, and asserts per-persona GitHub standing, room
and inherited project Follow subscriptions, live WebSocket presence, watcher `Team` comments with
`@mention` inbox delivery and read-through, `GET /api/needs?scope=team`, read-only MCP `project`,
`task` and `inbox` tools, and `@carol` invite overrides before deleting the throwaway cluster.
