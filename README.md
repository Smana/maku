# Maku

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/brand/png/maku-lockup-horizontal-dark.png">
  <img src="docs/assets/brand/png/maku-lockup-horizontal-light.png" alt="Maku" width="300">
</picture>

**The open-source software factory for Kubernetes, where agents earn the right to merge.**

Hand Maku an issue. Agents work in sandboxes on your cluster, on a dollar budget, and open a
reviewed pull request. Each type of change starts in shadow: Maku records what it would have merged
while you merge. You promote the types it gets right, in Git.

Every control sits outside the sandbox: a run cannot raise its own budget, widen its egress, touch
another repository's token, or approve its own merge, however it is prompted.

**[Try it on your laptop](https://maku.build/docs/get-started/quickstart/)** · [See a recorded run](https://maku.build/demo/) · [Compare](https://maku.build/docs/concepts/compare/) · [Public record](https://maku.build/docs/concepts/record/) · [Documentation](https://maku.build/docs/)

<a href="https://maku.build/demo/">
  <img alt="Screencast of a real Maku run ($0.14 of model spend, about two minutes): a one-line handoff from a coding agent, the issue filed, implementer and reviewer working in separate sandboxes, a maintainer's approval on GitHub, the merge, and the cost in Grafana." src="docs/assets/maku-run.webp" width="800">
</a>

## How it works

```mermaid
flowchart LR
  ask["You ask<br/>coding agent · Slack · web UI · label"] -->|issue| factory["maku-factory<br/>triage · budget · workflow"]
  routines["Upkeep routines<br/>cron or event"] -->|issue| factory
  factory -->|AgentRun| sandbox["gVisor sandbox<br/>harness + maku-bridge"]
  sandbox -->|model calls| gw["maku-gateway<br/>per-run token · USD caps"]
  sandbox -->|events| broker[("maku-broker<br/>immutable room log")]
  humans["People<br/>watch · steer · approve"] <-->|rooms| broker
  sandbox -->|pull request| gate{"Merge policy"}
  gate -->|"live class, every check holds"| merged["Merged, then watched"]
  gate -->|"anything else"| human["A maintainer merges"]
```

| You bring | Maku adds |
|---|---|
| A Kubernetes cluster with gVisor nodes | One sandboxed pod per agent run, default-deny egress |
| Any OpenAI- or Anthropic-compatible model | A model gateway that holds the keys and enforces dollar caps per run, task, person and day |
| Your OIDC issuer and GitHub organisation | Per-run, per-role GitHub tokens; rooms only the people who can read the repository can open |
| PostgreSQL 16+ (or the bundled one for a pilot) | An append-only room log that even the broker cannot rewrite |
| Your merge rules in Git | Every class starts in shadow; only the ones you promote merge on their own |

## Get started

```bash
# Laptop demo: kind or k3d, a demo GitHub App, the full issue-to-PR loop
git clone https://github.com/Smana/maku && cd maku
task demo

# Already have a Maku install? Connect your coding agent
maku setup claude      # or codex, opencode, gemini, cursor, copilot
```

| You are | Start with |
|---|---|
| Evaluating | [Quickstart](https://maku.build/docs/get-started/quickstart/) · [Room replay](https://maku.build/demo/) · [Compare](https://maku.build/docs/concepts/compare/) |
| A developer on a team that runs Maku | [Developer quickstart](https://maku.build/docs/get-started/developer-quickstart/) · [Use Maku](https://maku.build/docs/use/) |
| Installing it | [Tier-1 Pilot](https://maku.build/docs/get-started/pilot/) · [Install on your cluster](https://maku.build/docs/install/) |
| Running it | [Operate](https://maku.build/docs/operate/) · [Upgrading](https://maku.build/docs/operate/upgrading/) |
| Reviewing the design | [Architecture](https://maku.build/docs/concepts/architecture/) · [Security](https://maku.build/docs/concepts/security/) · [Design choices](https://maku.build/docs/concepts/design-choices/) · [Decisions](https://maku.build/docs/decisions/) |

What is proven live and what comes next: [Status & roadmap](https://maku.build/docs/status/) and the
[latest release](https://github.com/Smana/maku/releases/latest). To install, prefer the month's
[stable release](https://maku.build/docs/install/#stable-release). CRDs are `v1alpha1`.

## Use Maku in your project

Maku is early, and I am looking for the first three open-source projects to run it. A public
repository is welcome as it is: you keep your cluster and your model keys, and I help you install it
and fix what gets in your way. Ask in [Discussions](https://github.com/Smana/maku/discussions).
For private code, start with the [pilot guide](https://maku.build/docs/get-started/pilot/).

## Contributing

```bash
mise install    # pinned tool versions
task check      # every gate CI runs; store tests need a running Docker daemon
```

See [CONTRIBUTING.md](CONTRIBUTING.md), [AGENTS.md](AGENTS.md) and
[Development](https://maku.build/docs/contributing/development/). Report vulnerabilities privately
through [SECURITY.md](SECURITY.md).

One maintainer builds Maku and pays for the clusters and model time used in live testing:
[GitHub Sponsors](https://github.com/sponsors/Smana) helps fund it.

## License

Apache-2.0
