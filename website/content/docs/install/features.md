---
title: "Feature switches"
linkTitle: "Feature switches"
weight: 85
description: "Every optional capability of an install, the umbrella chart value or factory config key that turns it on, its default, and what else it needs."
diataxis: reference
---

A fresh install runs the core loop: issues in, runs in sandboxes, rooms, the merge gate. Everything
else is a switch you turn on when you want it. This page lists each one with the exact key, as set
on the umbrella chart (`charts/agent-factory`): prefix `maku.` for the broker and the run path,
`maku-factory.config.` for the factory's config file, `maku-gateway.` for the model gateway. A
switch marked **Repository** is set on a `Repository` object (or its `.github/maku.yaml`),
so each repository opts in on its own.

{{< callout type="info" >}}
The factory decodes its config strictly: a misspelt key fails the rollout and names the key. Run
`maku config validate --config <file>` on the factory config, and `maku repo lint` on a repository's
files, before you commit.
{{< /callout >}}

## People and coding agents

| Capability | Turn it on | Default | Also needs |
|---|---|---|---|
| The humans' MCP server, `/mcp` (`handoff`, `start`, `wait`, `answer`, `cancel`) | `maku.broker.human.mcp.enabled: true` | off | `human.roomctlClientIDFile` (the CLI client) |
| The direct MCP connection: a coding agent signs in by OAuth, no `maku` binary | `maku.broker.human.mcp.direct.enabled: true` | off | `tokenUse: access` and its own public client ([identity]({{< relref "/docs/install/identity.md#direct-mcp" >}})) |
| The planner behind `handoff` and the web's **New task** | `maku.broker.human.intake.plan.enabled: true` | off | `human.mcp.enabled`, `human.access`, and a planner route: `maku.broker.modelGateway.service` with `maku-gateway.clients.planner` ([the planner]({{< relref "/docs/install/gateway.md#the-planner-and-the-classifier" >}})) |
| Planning into private repositories | `maku.broker.human.intake.plan.internal.enabled: true` | off: private repositories are refused before any model call | `maku-gateway.clients.plannerInternal` on an `internal` provider ([private repositories]({{< relref "/docs/install/github-apps.md#private-repositories" >}})) |
| The Slack App | `global.slack.enabled: true` | off | its Secrets; `global.slack.transport: socket` (default, no public route) or `events` ([Slack]({{< relref "/docs/reference/slack.md#install" >}})) |
| Slack's intent classifier (free-text replies) | `maku.broker.chat.intents.enabled: true` | off | `maku-gateway.clients.classifier` on a model that does not always reason |
| Projects: umbrella issues with sub-issues as one view | `global.projects.label: maku/project` (any label) | empty: off | the `Project` CRD from `agent-factory-crds` ([projects]({{< relref "/docs/use/repositories/projects.md" >}})). The factory polls every `maku-factory.config.poll.projects` (60 s); `maku.broker.human.projects.enabled: false` hides the view |

## Rules and skills

| Capability | Turn it on | Default | Also needs |
|---|---|---|---|
| Taught rules in `AGENTS.md` (`/factory remember`, **Remember this**, `maku teach`) | Always on when the factory App can write to the repository | on | nothing ([teach a rule]({{< relref "/docs/use/learning/lessons.md" >}})); under `human.mode: local`, `localSkills.tokenFile` and `api.systemRepositories.system:broker` |
| Recommendations (post-task question, bell tips, repository **Suggestions** tab, Slack DM and weekly line) | `maku.broker.human.recommendations` (`enabled: false` turns off; `disabledEntries` omits built-in ids) | on | nothing for web; `global.slack.enabled` for Slack DM questions and weekly lines ([config]({{< relref "/docs/reference/config.md#broker-fields" >}})) |
| Skill recommendations, **Find more** (on a repository's **Suggestions** tab) | `maku.broker.human.skillRecommendations: {}` | off: rule cards only | `maku-gateway.clients.recommender`; `.internal` for private repositories ([skills]({{< relref "/docs/operate/skills.md" >}})) |
| The skill security scan (`maku/skill-scan`) | `maku-factory.config.skillScan: {enabled: true, image: <maku-skillspector by digest>}` | off | the factory App's `statuses: write` ([GitHub Apps]({{< relref "/docs/install/github-apps.md#the-factory-app" >}})) |
| Run skills (`.agents/skills/`) | **Repository**: ship the skills; nothing to switch | on | the factory pins them per role ([skills]({{< relref "/docs/use/learning/skills.md" >}})) |

## Runs

| Capability | Turn it on | Default | Also needs |
|---|---|---|---|
| The OpenCode harness | `maku.runController.images.opencode.tag: <version>@sha256:<digest>`, then choose it: `maku-factory.config.defaults.harness: opencode`, a cohort, or a maintainer's `harness:opencode` label | OpenHands | ([OpenCode harness]({{< relref "/docs/use/repositories/opencode-harness.md" >}})) |
| The Codex harness | `maku.runController.images.codex.tag: <version>@sha256:<digest>`, then choose it: `maku-factory.config.defaults.harness: codex`, a cohort, or a maintainer's `harness:codex` label | OpenHands | an `openai` preset alias in `maku-gateway` ([Codex harness]({{< relref "/docs/use/repositories/codex-harness.md" >}})) |
| Browser verification and screenshots | `maku.runController.images.browser.tag`, then **Repository** `spec.screenshots: {enabled: true}` | off | quota for the sidecar ([sandbox nodes]({{< relref "/docs/install/sandbox-nodes.md#size-the-runs-namespace" >}})); `runController.model.gateway.vision` for aliases that read images ([browser verification]({{< relref "/docs/use/repositories/browser-verification.md" >}})) |
| Loopback Postgres or Redis for tests | `maku.runController.images.postgres.tag` / `.redis.tag`, then **Repository** `spec.runtime.services` | off | quota per service |
| A repository's own run image and size | `maku.runController.runtime.allowedImages: ["ghcr.io/acme/maku-harness-"]`, then **Repository** `spec.runtime: {image, size}` | every runtime image refused | the image built `FROM` the harness, pinned by digest |
| Read-only cluster tools for named roles | `maku.runController.clusterTools: {url, roles, classes, gateway, readOnlyTools, …}` | off | an MCP gateway that authorizes each call ([cluster tools]({{< relref "/docs/install/cluster-tools.md" >}})) |
| Isolated cloud capabilities (`database.health`, `logs.read`, `infra.plan`, `integration.test`) | `maku-factory.config.capabilityTargets`, `capabilities`, `capabilityServer` (optional `capabilityEvents`), `maku.broker.capabilityAuditExport`, plus **Repository** `capabilities:` in `.github/maku.yaml` | off | an mTLS provider outside the runs namespace ([isolated cloud capabilities]({{< relref "/docs/install/external-capabilities.md" >}})) |
| RunLore's knowledge base for triagers (`kb_search`, `kb_get`) | `maku.broker.roomTools.knowledge.url` | off | RunLore's MCP endpoint ([integration]({{< relref "/docs/install/integration.md#runlore" >}})) |
| Suspend an idle attended run's sandbox | `maku.broker.suspend: {enabled: true, after: 5m}` | off | nothing |
| Run traces | `maku.runController.tracing.otlpEndpoint` and `.collector` | off | a collector that admits the runs namespace ([traces]({{< relref "/docs/install/observability.md#traces" >}})) |

## Automation

| Capability | Turn it on | Default | Also needs |
|---|---|---|---|
| Upkeep routines (scheduled and on `on:` triggers) | `routines.catalog.enabled` ships seven starter `Routine`s; **Repository** `spec.routines[]` binds one | catalog on, every routine inert until bound | ([upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}})) |
| Editing routine bindings from the web | `maku-factory.config.routines.uiWrite: true` | off | not for GitOps-managed repositories: the preflight warns `ui_write_gitops_managed` |
| The merge policy catalog (`docs-links`, `deps-patch`, `docs`) | `mergePolicies.catalog.enabled` | on, each policy in shadow until promoted | ([merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}})) |
| Multi-repository coordination | `maku-factory.config.coordination.mode` and `maku.broker.coordination.mode` | off | public repositories only ([multi-repository]({{< relref "/docs/concepts/multi-repository.md" >}})) |

## Observability

| Capability | Turn it on | Default |
|---|---|---|
| Scrape objects | `monitoring.serviceMonitor.enabled: true` | off |
| Alerts and recording rules | `monitoring.prometheusRule.enabled: true` | off |
| Grafana dashboards | `monitoring.dashboards.enabled: true` | off |
| Task, MCP and model-call traces | `maku-factory.config.tracing.otlpEndpoint`, `maku.broker.tracing.otlpEndpoint`, `maku-gateway.tracing.backendRef` | off |

Each is described in [observability]({{< relref "/docs/install/observability.md" >}}).
