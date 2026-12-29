---
title: RunLore integration
linkTitle: RunLore
weight: 75
description: "Agent to agent: RunLore hands an incident to Maku, follows the fix via signed webhooks, and checks after the merge that the alert is gone."
diataxis: explanation
---

[RunLore](https://github.com/Smana/runlore) investigates operational alerts. With Maku it works agent to agent through the factory's standard [HTTP API]({{< relref "/docs/reference/api.md" >}}) as an internal [sponsored principal]({{< relref "/docs/reference/sponsored-principals.md" >}}) with a sponsor, a cost ceiling, and a daily cap. One incident runs end to end: an alert, an `investigate` task, a proposal, `factory/publish`, a fix pull request, its merge, a soak, and a verdict (`resolved` or `persisting`) recorded on the task's monitor.

![Runlore. Alertmanager; RunLore; The factory; Maintainer; Alertmanager to RunLore: alert firing; RunLore to The factory: POST /v1/tasks (system:runlore, internal, investigate); The factory to RunLore: signed webhooks, into the Slack incident thread; The factory to Maintainer: stub issue factory/proposed, with the proposal; Maintainer to The factory: factory/publish; and 4 more](/images/diagrams/docs-concepts-runlore-runlore.svg)

| You want to… | Do this |
|---|---|
| Publish RunLore's proposal | Read the proposal on the stub issue (`factory/proposed`), then label it **`factory/publish`**: the factory files the fix issue with a footer naming its origin and starts the fix on the repository's default workflow (`standard`), charged to you |
| Start the fix by hand | Only when the operator left `publishStarts` off, or the fix issue was edited after it was filed: add a `workflow:<name>` label if needed, then `factory/ready` |
| Read the verdict | `kubectl get task <fix> -o jsonpath='{.status.monitor}'`: `resolved` means the alert cleared |
| React to a fix that did not hold | `persisting` labels the pull request `factory/monitor:regression`, opens a follow-up stub, and pauses the policy like any other regression; clear the pause as for any policy |

The investigation stays internal: it runs on an internal-approved model, read-only, and starts no public work until a maintainer labels the proposal. Each incident's task and room id carry its UTC hour alongside its dedup key, so a rebuilt cluster never collides with an earlier incident's room while an open task for the same alert still deduplicates. RunLore's link to the factory is off by default. An operator turns it on in two halves together: RunLore's configuration pointing at Maku's API, and RunLore's webhook subscriber in the room broker's `webhooks`, which carries signed task events back to RunLore. `maku preflight`'s `verification` check confirms that a principal with `verification: true` receives `room.merged` webhooks and that a class declares a verification window. Reference operator steps and keys: [runbook 20](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/20-runlore-agent-to-agent.md).

## A routine that fires on RunLore's findings {#routine-trigger}

Besides the investigation above, a repository can let RunLore's findings fire one of its
[upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}}) directly: bind it with
`on: [{runlore: {alerts: ["^KubePodCrashLooping$"], minConfidence: 0.8}}]`. A finding whose alert
name matches one of the patterns (up to 8, RE2) at or above the confidence, sent through `POST /v1/tasks`
or the retiring `/intake/runlore`, starts the routine's task instead of an investigation,
through the same probe, cooldown, open pull request cap and `system:upkeep` budget as its cron
([event triggers]({{< relref "/docs/reference/routine-crd.md#event-triggers" >}})).
