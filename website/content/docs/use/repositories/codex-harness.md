---
title: "Opt-in Codex harness"
linkTitle: "Codex harness"
weight: 41
description: "Run tasks on OpenAI's Codex CLI: set up its image and an OpenAI alias, choose it for a task, a cohort or a factory, what the room sees, its limits, and how to go back."
diataxis: how-to
---

Maku can run its agents on the Codex CLI, beside OpenHands and [OpenCode]({{< relref "/docs/use/repositories/opencode-harness.md" >}}). Codex is never a default: nothing runs on it until you complete the three steps below and choose it.

Codex speaks one model API, OpenAI's Responses. The [model gateway]({{< relref "/docs/install/gateway.md" >}}) serves that API for the aliases of its `openai` preset only. A task on any other alias runs on another harness, and its issue says why.

You need the model gateway (`maku-gateway.enabled: true`) and an OpenAI API key. A ChatGPT sign-in does not work.

## Set it up

1. Give the gateway an `openai` provider and point an alias at it, with its price. Without a price the install is refused, because the dollar cap could not hold:

   ```yaml
   maku-gateway:
     providers:
       openai: {preset: openai, existingSecret: openai-api-key}
     aliases:
       public:
         tier-standard: {provider: openai, model: <an OpenAI model>}
   maku-factory:
     config:
       meter:
         prices:
           <an OpenAI model>: {input: 0, cacheRead: 0, output: 0} # USD per million tokens, from the price list
   ```

2. Pin the image by digest:

   ```yaml
   maku:
     runController:
       images:
         codex:
           repository: ghcr.io/smana/maku-codex
           tag: "<version>@sha256:<digest>"
   ```

3. Tell the factory that Codex is available, and which preset serves each alias:

   ```yaml
   maku-factory:
     config:
       runs:
         harnesses: [openhands, codex]
         aliasPresets:
           public: {agent-default: zai, tier-standard: openai}
   ```

`aliasPresets` lists every alias of the gateway. If it differs from the gateway's own values, `helm upgrade` fails and prints what it should be. A harness named in `defaults`, `evaluation` or `runs.harnesses` without its image also fails there, never at the first run.

## Choose it

| Scope | How |
|---|---|
| One task | The label `harness:codex` on the issue, by a maintainer, or `"harness": "codex"` in `POST /v1/tasks` |
| One run | `"harness": "codex"` in `POST /v1/runs` |
| Half of the tasks, to compare | `evaluation.treatmentHarness: codex` ([team evaluation]({{< relref "/docs/get-started/team-evaluation.md" >}})) |
| Every task | `defaults.harness: codex` |

The first match wins, in that order, and the choice is fixed when the task starts. Every role of the task needs an alias of the `openai` preset. At the first run without one, the whole task moves to the default harness, and its issue says so.

## What the room sees

- Each command, each file change and each MCP call waits for the room, as with the other harnesses. A rejection reaches Codex with its reason.
- A message sent while Codex works reaches it before its next step. A message sent just before an interruption opens the next turn.
- A reviewer, a tester or a triager cannot edit files, and a tester cannot push, whatever the room answers.

## Limits

- **One provider.** Only `openai` aliases, until the gateway serves the Responses API for the others.
- **No terminal.** Codex cannot start an interactive program, and cannot type into a command that is already approved.
- **No web search.** The provider's own search tool is off: it would run outside the room and its approvals.
- **Hosts.** With Maku's configuration Codex calls the model gateway only. Its analytics, metrics, feedback and update checks are off. The run's other hosts are those of its [egress allow-list]({{< relref "/docs/concepts/sandboxing.md" >}}).
- **No suspension.** A run on Codex keeps its sandbox while it waits for an approval, even where [suspension]({{< relref "/docs/reference/config.md" >}}) is on: its conversation ends with its pod.
- **Loopback.** As with OpenHands, a command that was approved can reach the harness's own port inside the run's sandbox.

## Go back

1. Set `defaults.harness` and `evaluation.treatmentHarness` to `openhands`, or remove them.
2. Remove `codex` from `runs.harnesses` and empty `runController.images.codex.tag`.
3. Move an escalated Codex task to OpenHands with a comment of its own line on the issue: `/factory retry harness=openhands`.

## Check the image

```bash
docker build --target test -f images/maku-codex/Dockerfile .   # the contract with the pinned Codex binary
images/maku-codex/tests/runsc-contract.sh                      # the same under gVisor (DOCKER_RUNTIME='' without it)
```
