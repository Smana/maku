---
title: "Operations"
linkTitle: "Operate"
weight: 50
description: "Which operations page to open: rooms, the factory, skills configuration, failures and the kill switch, injection drills, and upgrades."
diataxis: how-to
aliases:
  - /docs/operations/
---

Open the page that matches what you are operating or investigating:

| Page | Open it when |
|---|---|
| [Operating rooms]({{< relref "/docs/operate/rooms.md" >}}) | Checking broker probes, scraping room metrics, querying the room log with SQL, calling the system API, running retention, promoting database backups, or planning component upgrades |
| [Operating the factory]({{< relref "/docs/operate/factory.md" >}}) | Rolling out outcome-overlap detection, multi-repository coordination, untrusted-input hardening, merge policy bindings, spend per identity, sponsored or internal principals, webhooks, or Slack intents in shadow |
| [Operating run skills]({{< relref "/docs/operate/skills.md" >}}) | Configuring local-mode broker reads, Find more recommendations (`human.skillRecommendations`), SkillSpector scans (`skillScan`, CNI/NetworkPolicy isolation, mesh-off namespace), and `skills.trustedSources` |
| [Failures, alerts and the kill switch]({{< relref "/docs/operate/failures.md" >}}) | Responding to a firing alert, diagnosing a broker, bridge, preflight, factory or budget failure, or engaging `agent-factory-stop` |
| [Injection drills]({{< relref "/docs/operate/drills.md" >}}) | Planting and scoring the weekly prompt-injection drills |
| [Upgrading]({{< relref "/docs/operate/upgrading.md" >}}) | Moving to a new release: per-release values and config changes, and from the demo to production |

Related pages:

- [Metrics reference]({{< relref "/docs/reference/metrics.md" >}}) and [Alerts reference]({{< relref "/docs/reference/alerts.md" >}}) — every Prometheus series and alert rule.
