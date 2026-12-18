---
title: Get started
weight: 10
description: "Try Maku on your laptop in 15 minutes, connect your coding agent to an existing install, run a Tier-1 Pilot, or evaluate workflows with your team."
---

Choose the entry path that matches where you are today.

```mermaid
flowchart TD
  start{"Where are you?"} -->|"curious, have a laptop"| demo["Quickstart<br/>task demo"]
  start -->|"platform team, real repositories"| pilot["Tier-1 Pilot"]
  start -->|"developer, Maku already runs"| dev["Developer quickstart<br/>maku setup"]
  demo -->|"compare workflows"| eval["Team evaluation"]
  demo -->|"ready for your cluster"| pilot
  pilot -->|"onboard developers"| dev
```

## Try or deploy Maku

{{< cards >}}
  {{< card link="quickstart/" title="Laptop quickstart (15 min)" icon="play" subtitle="One command (task demo) runs the full issue-to-PR loop on kind or k3d." >}}
  {{< card link="pilot/" title="Tier-1 Pilot" icon="shield-check" subtitle="Week 1–4 pilot on private repositories: bundled hardened Postgres (database.mode: bundled), mandatory gVisor, shadow merge gate." >}}
  {{< card link="team-evaluation/" title="Team evaluation" icon="users" subtitle="Add approved workflows to the demo, compare apply and observe, and trial one model or harness." >}}
{{< /cards >}}

## Already have a Maku install?

{{< cards >}}
  {{< card link="developer-quickstart/" title="Developer quickstart" icon="lightning-bolt" subtitle="Connect Claude Code, Codex or OpenCode with maku setup, then take a small fix from request to merged pull request." >}}
  {{< card link="../use/workflow/" title="Core workflow" icon="academic-cap" subtitle="Step-by-step developer handbook: set-up, writing tasks, steering rooms, answering needs, and merging." >}}
{{< /cards >}}
