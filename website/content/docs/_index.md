---
title: Documentation
weight: 1
description: "Guides, architecture, installation seams, operations, and reference for Maku."
---

Documentation for **Maku** — the open-source software factory for Kubernetes (`maku-broker`, `maku-bridge`, `maku-factory`, `maku-run-controller`, `maku-slack`, `maku-gateway`, `maku-skillspector`, and the `maku` CLI).

{{< cards >}}
  {{< card link="get-started/" title="Get started" icon="play" subtitle="Try Maku on your laptop in 15 minutes, connect your coding agent, start a Tier-1 Pilot, or evaluate with your team." >}}
  {{< card link="use/" title="Use Maku" icon="terminal" subtitle="Core workflow, cheat sheet, repository readiness, projects, Web UI, CLI & MCP, Slack, merge policies, upkeep routines, rules in AGENTS.md, run skills, and recommendations." >}}
  {{< card link="concepts/" title="Concepts & architecture" icon="cube" subtitle="Glossary, architecture, agent roles, security threat model, providers, routing, RunLore SRE loop, and alternatives." >}}
  {{< card link="install/" title="Install on Kubernetes" icon="server" subtitle="Install topology, feature switches, Agent Substrate sandbox nodes, PostgreSQL, OIDC identity and the direct MCP connection, GitHub Apps, model gateway, cluster tools, and observability." >}}
  {{< card link="operate/" title="Operate" icon="shield-check" subtitle="The daily loop, the factory and its budgets, routines, merge-policy demotions, rooms, skills, failure triage, drills, and upgrades." >}}
  {{< card link="reference/" title="Reference" icon="book-open" subtitle="HTTP/MCP API, CLI & MCP, Slack, merge policies, CRDs, config, event envelope, room log, run skills, metrics, alerts, and security controls." >}}
  {{< card link="decisions/" title="Architecture decisions" icon="scale" subtitle="Maku product ADRs (0041–0066): choices, rejected alternatives, and reconsideration triggers." >}}
  {{< card link="status/" title="Status & roadmap" icon="map" subtitle="What is proven live, what awaits validation, and what comes next." >}}
{{< /cards >}}

Looking to build or test Maku itself? See the [contributing notes]({{< relref "/docs/contributing/_index.md" >}}).
