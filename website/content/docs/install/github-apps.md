---
title: "GitHub Apps"
weight: 40
description: "A production factory talks to GitHub through two GitHub Apps, and optionally a third and a fourth. Each App's permissions are data in internal/githubapps. The tables below are."
diataxis: reference
aliases:
  - /docs/github-apps/
---

A production factory talks to GitHub through two GitHub Apps, and optionally a third and a fourth.
Each App's permissions are data in `internal/githubapps`. The tables below are generated from that
data, and a test fails when they drift. `maku install --print` creates the two required Apps from
the same data through GitHub's manifest flow (answer yes to `apps.create`); to create them by hand,
grant the permissions below.

| App | Writes | Its key goes in | Required |
|---|---|---|---|
| **The agents App** | code and pull requests, through each run's token | `apps.agents.existingSecret` | Yes, with `runTokens.enabled` |
| **The factory App** | issues, labels, statuses, merges | `apps.factory.existingSecret` | Yes |
| The merger App | arming, merges, reverts, the gate's status | `apps.merger.existingSecret`, with `apps.merger.mode: separate` | No: `apps.merger.mode: factory` folds it into the factory App |
| policy-bot | its own `policy-bot: main` status | policy-bot's own install | No: `maku/merge-gate` replaces it |

Each key is a Secret with the keys `app_id` and `private_key`. The chart
([`charts/maku-factory`](https://github.com/Smana/maku/blob/main/charts/maku-factory/README.md)) mounts it and writes the config keys
that read it:

![Github Apps. factory; apps.agents.existingSecret; apps.factory.existingSecret; apps.merger.existingSecret; run pods; GitHub; apps.agents.existingSecret to factory: /etc/agent-factory-agents; apps.factory.existingSecret to factory: /etc/agent-factory-github; apps.merger.existingSecret to factory: separate mode only, /etc/agent-factory-merger; and 3 more](/images/diagrams/docs-install-github-apps-github-apps.svg)

## The agents App

The agents App mints a short-lived installation token for each run. The token is scoped to the
run's one repository and carries the permissions its role gets from the role table
([`minter.Roles`]({{< relref "/docs/reference/config.md#run-tokens-the-role-table" >}})). With
`config.hardening.publisher.minter`, the publisher's token comes from this App too. Its required
set is the union of the role table over every role and every enforced combination:

<!-- apps:agents:begin -->
| Permission | Access |
|---|---|
| `actions` | read |
| `checks` | read |
| `contents` | write |
| `issues` | write |
| `metadata` | read |
| `pull_requests` | write |
<!-- apps:agents:end -->

No run token holds all of these. An implementer gets `contents: write` and `pull_requests: write`,
and loses them as the repository enforces `pr`, `comment`, `labels` and then `push`. A reviewer is
read-only, and only the publisher gets `issues: write`.

**The agents App never holds `statuses`, `workflows` or `administration`:**

- **Without `statuses`,** no agent token can post `maku/merge-gate`. The gate's ruleset also pins
  the status to the App that posts it, by `integration_id`.
- **Without `workflows`,** GitHub refuses an agent's push that touches `.github/workflows/`, so a
  run cannot change the CI that judges it.
- **Without `administration`,** no agent token can change a ruleset or branch protection.

**The agents App is never a bypass actor** on any ruleset: not on the gate's ruleset, and not as an
`always` bypass for direct pushes ([Branch protection for the merge
gate]({{< relref "/docs/concepts/factory.md#branch-protection-for-the-merge-gate" >}})). A bypass would let an agent token merge
past `maku/merge-gate`.

Under `runTokens.perRun`, the factory refuses an agents App that is the factory App, outside the
demo. It checks two things: `agentsLogin` must differ from `factoryLogin`, and the agents App's
files must differ from the factory App's. An agent token must never carry the factory's
permissions.

## The factory App

The factory App reads and writes issues (including appending a decision record to `## Decisions`
when a question is answered from Slack), applies labels, opens no code, and with the merger folded
in, arms and merges pull requests and posts `maku/merge-gate`. Its required set depends on the
merger.

With the merger folded in (`apps.merger.mode: factory`), and `merge.checkReruns`, a live or
monitored class, and `merge.gateStatus` all on:

<!-- apps:factory-folded:begin -->
| Permission | Access |
|---|---|
| `actions` | write |
| `checks` | read |
| `contents` | write |
| `issues` | write |
| `metadata` | read |
| `pull_requests` | write |
| `statuses` | write |
<!-- apps:factory-folded:end -->

`actions: write` serves `merge.checkReruns`, and lets the merger read a
[rendered proof]({{< relref "/docs/use/automation/rendered-proof.md#set-up" >}}) in a private repository.
`statuses: write` serves both `merge.gateStatus` (`maku/merge-gate`) and `skillScan.enabled` (`maku/skill-scan`), and `issues: write` is the factory's
own. Leave out what your config does not use: the merger asks only for what is on. Note that enabling
`skillScan.enabled: true` makes every merger call request `statuses: write`, so an App not granted
`statuses: write` fails every merger call ([The skill security scan]({{< relref "/docs/use/learning/skill-security-scan.md" >}})).

With a separate merger App, the factory App needs only its own set:

<!-- apps:factory:begin -->
| Permission | Access |
|---|---|
| `contents` | read |
| `issues` | write |
| `metadata` | read |
| `pull_requests` | write |
<!-- apps:factory:end -->

When the merger signs with the factory App's key (`github.mergerAppIDFile` equal to
`github.appIDFile`), every repository's `merge.mergerLogin` must be `factoryLogin`. The gate tells
the factory's own merges from a human's by that login, so any other value would read the factory's
merges as human merges. The config refuses it.

**Read-only visibility mount on `maku-broker`:** when `human.skillRecommendations` is configured,
the `maku` chart mounts `broker.factoryApp.existingSecret` (`agent-factory-github` by default) on
`maku-broker` via `ROOMS_VISIBILITY_GITHUB_APP_DIR`. That mount arms read-only repository visibility
checks for **Find more** (and planner file-existence checks when `human.intake.plan` is on) without
enabling issue filing, room-access reads or verdict posting unless `ROOMS_GITHUB_APP_DIR` is also
set ([Skill recommendations, the scan and trusted sources]({{< relref "/docs/operate/skills.md" >}})).

## Private repositories: read-only tokens {#private-repositories}

The broker reads private repositories without ever holding a write token for them. For the
planner's path checks and **Find more**'s visibility reads, it mints a short-lived installation
token from the factory App's key scoped to **`contents: read` only** (plus GitHub's implicit
`metadata: read`), one per repository, and never reuses the `pull_requests: write` token it posts
with. The factory App's own set already holds `contents: read`, so nothing new is granted.

To plan and file into a private repository:

1. Acknowledge it: `spec.privateCode.acknowledged: true` on its `Repository`
   ([private code]({{< relref "/docs/install/_index.md#private-code" >}})).
2. Give the planner a governed route for non-public code, `human.intake.plan.internal.enabled: true`.
   With `maku.broker.modelGateway.service` set, the chart fills its `url` and `apiKeyFile` with the
   gateway's `planner-internal` client, which runs only on a provider whose `dataClasses` include
   `internal` ([the planner and the classifier]({{< relref "/docs/install/gateway.md#the-planner-and-the-classifier" >}})).
   **Find more** takes the same block under `human.skillRecommendations.internal`.

Without the internal route, a plan whose candidates include a private repository is refused before
any model call.

## Webhooks: none

The factory polls issues and pull requests (`poll.issues`, `poll.tasks`;
[Triggers]({{< relref "/docs/concepts/factory.md#triggers" >}})), so neither App needs a webhook URL or subscribes to events.

## The optional merger App

`apps.merger.mode: separate` keeps a third App for the merge-side calls: checks, arming, merges
and reverts. The default, `factory`, folds those calls into the factory App. Its required set, with every option on:

<!-- apps:merger:begin -->
| Permission | Access |
|---|---|
| `actions` | write |
| `checks` | read |
| `contents` | write |
| `issues` | write |
| `metadata` | read |
| `pull_requests` | write |
| `statuses` | write |
<!-- apps:merger:end -->

**What it buys:** the merge key is separate from the issue writer's. Whoever takes the factory App's
key can write issues and labels, but cannot merge. The cost is a third App to create, install and
rotate.

**The gate's ruleset names the merger App as an `Integration` bypass actor,** in `pull_request`
mode. It must be able to merge a green revert or an adopted pull request that the gate did not
decide. Whichever App signs the merges holds that bypass: the merger App in separate mode, the
factory App once folded. Folding it in moves the bypass and the status's `integration_id` to the
factory App ([Branch protection for the merge
gate]({{< relref "/docs/concepts/factory.md#branch-protection-for-the-merge-gate" >}})).

### Rulesets for taught rules (`maku/rules`) {#rulesets-for-taught-rules}

When a person proposes a rule via `/factory remember`, **Remember this**, or `maku teach`, the
factory writes to `refs/heads/maku/rules` using the merger App (or the factory App when folded in).
Repositories enforcing Maku's `agent-branches` (`~ALL` excluding `agent/**`, `main`, `revert-*`,
`maku/codify-*`, `factory/promote-*`) and `agent-merge` rulesets reject `refs/heads/maku/rules`
with HTTP `422` until permitted. Update the rulesets in safe order:

1. Add `refs/heads/maku/rules` to `agent-merge`'s `ref_name.include`.
2. Add `refs/heads/maku/rules` to `agent-branches`'s `ref_name.exclude`.
3. Mirror both changes in the repository's `.github/rulesets/`.

## policy-bot, an optional fourth App

policy-bot is an optional integration, off by default. With `merge.policyBot` and
`merge.gateStatus` unset (or `false` and `true`), branch protection requires `maku/merge-gate`, and each class's
`conditions.deny.protectedFiles` holds the gate paths that `.policy.yml` held. A repository that
keeps policy-bot sets `merge.policyBot: true`, installs it as its own App, and names it in
`merge.policyBotLogin`.

## The demo

The laptop demo runs on one App for all three roles. `apps.merger.mode: factory` points the merger
at the factory App's files, the runs mint from the same App, and `agentsLogin`, `factoryLogin` and
`mergerLogin` are its one login. With one App, no ruleset can tell the merger's status from an
agent's, so the demo keeps the gate advisory and requires no ruleset.

## Checked at start

**The Apps are compared by App id, not by file path.** At start the factory reads each `app_id`
file. Two Secrets can hold the same App, and the chart cannot see that, so the factory refuses to
start in two cases:
- **Under `runTokens.perRun`, outside the demo, the agents App's id is the factory App's or the
  merger App's.** The merger App is the gate ruleset's bypass actor, so a run token would merge past
  `maku/merge-gate`.
- **The merger App's id is the factory App's, and a repository's `merge.mergerLogin` is not
  `factoryLogin`.** Such a merger is folded into the factory App, whatever the paths say.

The chart also refuses a Secret named twice: `apps.agents.existingSecret` naming the factory's or
the merger's Secret, or a separate `apps.merger.existingSecret` naming the factory's.

**The permission check:** under `runTokens.perRun`, when a replica becomes leader, it reads each
served repository's installation of both Apps (`GET /app/installations/{id}`). It compares the
grants with the sets above. The factory App's set follows the config's merger options, and
includes the merger's permissions when the merger is folded in. For each permission an
installation lacks, the factory logs a warning once and sets
`maku_factory_github_app_permission_missing{app, permission}` to 1
([metrics]({{< relref "/docs/reference/metrics.md#factory-metrics" >}})). A permission reads 0 only when every installation could be read.
The gauge is not refreshed until the next leader change. A run whose token asks for a missing
permission fails to mint with `permission_not_granted` and waits Pending.
