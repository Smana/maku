---
title: Concepts & architecture
weight: 30
description: "Vocabulary, service architecture, trust boundaries, factory lifecycle, security threat model, hardening, multi-repository coordination, projects, and end-to-end stories."
---

{{< cards >}}
  {{< card link="glossary/" title="Concepts & glossary" subtitle="Vocabulary of rooms and the factory, the room page, merge paths, budgets, skills, and agent roles." >}}
  {{< card link="architecture/" title="Architecture" subtitle="Services, trust boundaries, one task's life, and runtime placement." >}}
  {{< card link="roles/" title="Agent roles" subtitle="Scoper, tester, implementer, completion judge, reviewer, custom read-only roles, and the merger App." >}}
  {{< card link="factory/" title="The factory" subtitle="Task lifecycle, triage, dollar budgets, the merge gate and the human path, routines, escalation, kill switch, and splits." >}}
  {{< card link="security/" title="Security" subtitle="Threat model, identities, authorization, network confinement and the install set, MCP guardrails, and run skills." >}}
  {{< card link="sandboxing/" title="Sandboxing" subtitle="Agent Substrate isolation tiers (gVisor and Kata/Cloud Hypervisor microVMs), zero-secret credential injection, ActorEgressPolicy, external bridge, and sourceTag snapshot handoffs." >}}
  {{< card link="hardening/" title="Hardening" subtitle="Untrusted-input hardening across stages H1–H5 and T5 promotion." >}}
  {{< card link="multi-repository/" title="Multi-repository coordination" subtitle="Cross-repository plans, confirmations, artifact dependencies, and recovery." >}}
  {{< card link="projects/" title="Projects" subtitle="A feature as one GitHub umbrella issue: what maku mirrors, who sees what, and the limits." >}}
  {{< card link="runlore/" title="RunLore integration" subtitle="Agent-to-agent incident investigation, fix proposals, and post-merge alert checks." >}}
  {{< card link="self-improving-sre-loop/" title="Self-improving SRE loop" subtitle="End-to-end story from recorded runs: alert to investigation, fix, verification, and KB upkeep." >}}
  {{< card link="providers/" title="Model providers" subtitle="Data-class separation, per-role provider overrides, and hosted vs self-hosted models." >}}
  {{< card link="routing-and-cost/" title="Model routing & cost" subtitle="Static per-run routing, step-ups, provider aliases, prompt caching economics, metering, and dollar caps." >}}
  {{< card link="compare/" title="Compare" subtitle="Maku next to Optio, Kelos, Kora, Hive and the hosted products, and when to choose another one." >}}
  {{< card link="record/" title="The public record" subtitle="What agents wrote, what merged without a person, what was reverted and what it cost, month by month." >}}
  {{< card link="design-choices/" title="Design choices by layer" subtitle="Why each layer's choice won and concrete triggers to reconsider." >}}
{{< /cards >}}
