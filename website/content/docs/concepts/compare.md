---
title: Maku compared with other factories
linkTitle: Compare
weight: 85
diataxis: explanation
description: "Maku next to Optio, Kelos, Kora and Hive, and next to hosted products from GitHub, Cursor, Devin, Factory and Warp: who merges, how spending is capped, how runs are isolated, and when to choose another one."
---

Maku is for teams that want coding agents on their own Kubernetes cluster and want to decide, one type of change at a time, what those agents may merge. If that is not your problem, one of the projects below probably fits better, and this page says which.

## Open-source factories you run yourself

All five run coding agents on Kubernetes. We read the other four projects' documentation and code; **we did not run them**.

{{< compare "open" "Maku, Optio, Kelos, Kora and Hive compared" >}}

## Choose Maku when

- **You want agents to earn auto-merge one change class at a time.** Maku runs merge policies in shadow mode while you still merge, scores what it would have merged beside what your team did, and lets you promote each change class (file patterns, diff bounds, required checks) once its track record holds — and pauses that class again: after one revert by default, and your team sets the number.
- **You want hard isolation and zero secrets inside agent pods.** Public runs start in gVisor and internal runs in microVMs by default, behind default-deny egress. Provider API keys stay in the model gateway, GitHub tokens are minted per run and role, a separate merger App keeps an agent from merging its own pull request, and agent pull requests cannot edit `.github/maku.yaml`.
- **You want mid-run dollar caps, not after-the-fact alerts.** Budgets enforce dollar limits per run, task, person and day at the gateway, refusing the next call before a runaway loop burns through quota.
- **You want multi-stage review and a log you can audit.** Tasks move through separate scoper, implementer and reviewer stages in one live web room, with short updates in Slack, backed by an append-only PostgreSQL log and [the public record]({{< relref "/docs/concepts/record.md" >}}) of how Maku runs on itself, bad months included.

## Choose another one if

- **[Optio](https://github.com/jonwiggins/optio)**: you want Claude Code doing the work today, on GitHub, GitLab or CodeCommit, and one auto-merge switch per repository is enough.
- **[Kelos](https://github.com/kelos-dev/kelos)**: you want agents as plain Kubernetes objects and will build the workflow around them yourself. It is also the quickest of the five to install.
- **[Kora](https://github.com/runkora/kora)**: you want a hard dollar cap with Claude Code or Codex, on GitHub or GitLab, and a person merges everything.
- **[Hive](https://github.com/hivecommons/hive)**: you maintain open-source projects and want a foundation behind the tool, and autonomy that rises for a whole repository at a time.
- **GitHub Copilot or Agentic Workflows**: you are happy on GitHub's runners and do not want to operate a cluster.

## Hosted products

These run the service for you. Several let the work happen on your machines, but the part that decides stays with the vendor unless you negotiate otherwise.

{{< compare "hosted" "Hosted products compared" >}}

GitHub Agentic Workflows is [open source under MIT](https://github.com/github/gh-aw/blob/a3eaac6c29196f420eb4e52e731e67927c5bae26/LICENSE); it runs on GitHub Actions.

GitHub's **Agent Merge** has a similar name and a different job. It fixes failing checks, conflicts and review comments so that a pull request can be merged. It does not decide which types of change may merge without you.

## If you only want the merge gate

Two products judge pull requests and write no code. If you already have agents you like and only want to decide which of their changes merge without you, start there: Maku's gate comes with the rest of the factory.

{{< compare "gate" "Merge gates compared" >}}

## How this page is checked

- Every claim links to the project's own documentation or code, at a fixed commit where there is one.
- "Not found in their docs" means just that. It is not a "no".
- Each project is read again at least every 45 days.
- **Wrong or out of date?** [Tell us](https://github.com/Smana/maku/issues/new?template=comparison.yaml). A correction from the project concerned is applied first and discussed after.

For why Maku itself is built from the parts it uses, see [Design choices by layer]({{< relref "/docs/concepts/design-choices.md" >}}).
