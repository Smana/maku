---
title: "Reference"
linkTitle: "Reference"
weight: 60
description: "Exact facts for lookup: APIs, wire formats, configuration, CRDs (Task, Room, Project, Routine), CLI, Slack, merge policies, learning, components, metrics, alerts, security controls and the Web UI."
diataxis: reference
---

## APIs & wire formats

| Page | Covers |
|---|---|
| [API]({{< relref "/docs/reference/api.md" >}}) | The broker's `:8443`, `:9090`, `:8080` (human, WebSocket and `/mcp`) and `:8090` listeners, webhooks, and the factory's `:8082` API |
| [The event envelope]({{< relref "/docs/reference/event-envelope.md" >}}) | Version 1 event envelope fields, actors, origins, payloads by type and size bounds |
| [The room log]({{< relref "/docs/reference/room-log.md" >}}) | PostgreSQL schema, role grants, append-only guarantees, output events, sealing, retention, bridge lease and Atlas migrations |
| [Narration and task status]({{< relref "/docs/reference/narration.md" >}}) | Issue and PR event comments, live status comment, workflow pin refusals, and waiting/escalation/terminal reason codes |

## Configuration & CRDs

| Page | Covers |
|---|---|
| [The config file]({{< relref "/docs/reference/config.md" >}}) | `maku-factory`, `maku-broker` and run-controller configuration keys, editor JSON Schemas and `maku repo lint`, `demo` rules, per-run token minting and role table, ownership fence, steering, skill scan, trusted skill sources and the scoper |
| [The Room CRD]({{< relref "/docs/reference/room-crd.md" >}}) | `rooms.maku.ogenki.io/v1alpha1` `spec` and `status` fields, validation rules and defaults |
| [The Task CRD]({{< relref "/docs/reference/task-crd.md" >}}) | `tasks.maku.ogenki.io/v1alpha1` lifecycle, `spec` (dependencies, outcomes, splits), `status` (merge path, stages, timings), annotations and labels |
| [The Project CRD]({{< relref "/docs/reference/project-crd.md" >}}) | `projects.maku.ogenki.io/v1alpha1`: an umbrella issue mirrored with its sub-issue tree, its `spec`, `status`, lifecycle, bounds and `Synced` condition |
| [The Routine CRD]({{< relref "/docs/reference/routine-crd.md" >}}) | `routines.maku.ogenki.io/v1alpha1`: a reusable upkeep routine, its binding on a `Repository`, cron and event triggers (`defaultBranchRed`, `runlore`), probes, caps, the yield breaker and the starter catalog |
| [Budgets]({{< relref "/docs/reference/budgets.md" >}}) | Model pricing, `meter.query` PromQL, daily USD ledger ConfigMaps, failover accounting and per-person caps |
| [Sponsored principals]({{< relref "/docs/reference/sponsored-principals.md" >}}) | Machine-triggered `api` tasks (`api.sponsored`) and internal principals (`api.internalPrincipals`, `factory/publish`) |

## Interfaces & features

| Page | Covers |
|---|---|
| [CLI & MCP]({{< relref "/docs/reference/cli.md" >}}) | Every `maku` command and flag (everyday and admin), shell completion, the MCP server on `/mcp` and its tools, prompts and refusal codes, and the `maku-handoff` skill |
| [Slack App]({{< relref "/docs/reference/slack.md" >}}) | `maku-slack` installation, manifest, config keys, Socket Mode vs Events API proofs, thread flows, intent classifier and refusal messages |
| [Merge policies]({{< relref "/docs/reference/merge-policies.md" >}}) | `MergePolicy` CRDs, catalog policies, field tiers, binding recipes, decision reasons, rollback and troubleshooting |
| [Learning reference]({{< relref "/docs/reference/learning.md" >}}) | Repository lessons and run skills: configuration, validation rules, `/factory remember` and `/factory forget`, skill recommendations, HTTP routes, database tables, CLI commands and metrics |
| [Web UI reference and settings]({{< relref "/docs/reference/web-ui-settings.md" >}}) | Standing action matrices, `/policies`, `/system`, `/routines` and `/learning` pages, room components, forks, themes and error codes |

## Components, observability & security

| Page | Covers |
|---|---|
| [Components, ports, images and packages]({{< relref "/docs/reference/components.md" >}}) | Binaries, container images, listening ports, release tags, Kubernetes resources and Go package layout |
| [Metrics]({{< relref "/docs/reference/metrics.md" >}}) | Prometheus metric series exported by the broker, the MCP servers, the Slack adapter, the egress proxy and the factory, with deprecations |
| [Alerts]({{< relref "/docs/reference/alerts.md" >}}) | PrometheusRule alert names, firing expressions, durations and actions |
| [Security controls]({{< relref "/docs/reference/security-controls.md" >}}) | Role-table invariants, authorization matrix, TLS, redaction, database roles, network policies, admission, run skills and skill scan isolation, supply chain and hardening stages |
| [Install support and cluster reference]({{< relref "/docs/reference/support.md" >}}) | Version floors, multi-install cluster rules, generated directory layout, preflight CLI checks and private code surfaces |
