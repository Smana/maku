---
title: "Operations"
linkTitle: "Operate"
weight: 50
description: "The operator's daily loop, and which operations page to open: rooms, the factory, merge policies, budgets, routines, run skills, failures and the kill switch, drills, and upgrades."
diataxis: how-to
aliases:
  - /docs/operations/
---

Maku runs on its own most days. An operator's job is a short daily look, a few signals to act on,
and a stop when the fleet is unsafe.

## The daily loop {#daily-loop}

```mermaid
flowchart LR
  look["Morning look<br/>/system · dashboards · alerts"] --> fire{"Anything firing?"}
  fire -->|"no"| tally["Read the gate<br/>shadow tallies, demotions"]
  fire -->|"alert"| triage["Failures page<br/>triage by rule group"]
  fire -->|"a task stopped"| why["maku why<br/>act on the reason"]
  triage --> unsafe{"Fleet unsafe?"}
  unsafe -->|"yes"| stop["agent-factory-stop"]
  unsafe -->|"no"| fix["Fix, then watch"]
  tally --> spend["Spend<br/>ledger, stage costs, routines"]
  why --> spend
  fix --> spend
  spend --> next["Promote, tune caps,<br/>or upgrade"]
```

| Each day | Where |
|---|---|
| Versions and skew between broker and factory, the install's environment | **System** (gear) in the web UI |
| What is firing, and which rule group | Alertmanager, then [Failures]({{< relref "/docs/operate/failures.md" >}}) |
| Tasks stopped, held or escalated, and why | `maku needs`, `maku why <room>`, [Why a task stopped]({{< relref "/docs/operate/failures.md#task-stops" >}}) |
| How the gate would have decided, and any demoted policy | **Policies**, `maku policy list`, [Operating merge policies]({{< relref "/docs/operate/merge-policies.md" >}}) |
| The day's spend against its caps | The factory dashboard, the [day ledger]({{< relref "/docs/operate/budgets.md#ledger" >}}) |
| Routines paused or skipped | **Routines**, `maku routine list`, [Operating routines]({{< relref "/docs/operate/routines.md" >}}) |

## Pages

| Page | Open it when |
|---|---|
| [Operating rooms]({{< relref "/docs/operate/rooms.md" >}}) | Checking broker probes, scraping room metrics, querying the room log with SQL, calling the system API, running retention, backing the log up, or ordering an upgrade |
| [Operating the factory]({{< relref "/docs/operate/factory.md" >}}) | Watching task timings, rolling out outcome-overlap detection, coordination, untrusted-input hardening, spend per identity, sponsored or internal principals, webhooks, or Slack intents in shadow |
| [Operating merge policies]({{< relref "/docs/operate/merge-policies.md" >}}) | Reading shadow tallies before a promotion, lifting a demotion, fixing a refused binding, turning on approval reuse or a required `maku/config` check, tuning merge caps |
| [Budgets and the ledger]({{< relref "/docs/operate/budgets.md" >}}) | Setting caps, rolling out per-person enforcement, reading a day's ledger, pricing models, comparing stage costs |
| [Operating routines]({{< relref "/docs/operate/routines.md" >}}) | Turning routines on, adding `on:` event triggers, reading why a firing was skipped, the yield breaker and the upkeep day |
| [Failures, alerts and the kill switch]({{< relref "/docs/operate/failures.md" >}}) | Responding to a firing alert, a stopped task, a broker, bridge, preflight, factory or budget failure, or engaging `agent-factory-stop` |
| [Injection drills]({{< relref "/docs/operate/drills.md" >}}) | Planting and scoring the weekly prompt-injection drills |
| [Operating run skills]({{< relref "/docs/operate/skills.md" >}}) | Configuring local-mode broker reads, Find more recommendations (`human.skillRecommendations`), SkillSpector scans (`skillScan`), and `skills.trustedSources` |
| [Upgrading]({{< relref "/docs/operate/upgrading.md" >}}) | Moving to a new release: per-release values and config changes, and from the demo to production |

Related pages:

- [Metrics reference]({{< relref "/docs/reference/metrics.md" >}}) and [Alerts reference]({{< relref "/docs/reference/alerts.md" >}}) — every Prometheus series and alert rule.
