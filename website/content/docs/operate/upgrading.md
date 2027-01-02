---
title: "Upgrading"
weight: 50
description: "What changes in the install steps, release by release. A release that is not listed here upgrades with the same helm upgrade as before. Until v4.0.0 the chart values may still change in a 0.x minor."
diataxis: reference
aliases:
  - /docs/upgrading/
---

What changes in the install steps, release by release. A release that is not listed here upgrades with
the same `helm upgrade` as before. Until v4.0.0 the chart values may still change in a 0.x minor; each
such change has a section here. From v4.0.0, a breaking value change happens only in a major version.

## How an upgrade runs {#upgrade-flow}

Read every section between your release and the target first: a skipped release can carry a CRD or
a value change that the next one assumes. Then roll the charts in this order unless a section says
otherwise:

![How an upgrade runs. Read the sections, from your release to the target; agent-factory-crds, (CRDs first: new fields, new kinds); A value renamed, or refused?; Edit values / Factory / Repository, (maku config validate, maku repo lint); charts/maku: the broker, migrate init container, then serve; charts/maku-factory, (or the agent-factory umbrella); and 6 more](/images/diagrams/docs-operate-upgrading-how-an-upgrade-runs.svg)

| Step | What happens | How to check it |
|---|---|---|
| Your files | Check them with the new release's `maku`: whether the factory accepts them, and what changes in the settings you take from the shipped workflows | `maku config validate --config FILE MANIFEST...`, then `maku workflow show --since vX.Y.Z --config FILE MANIFEST...` with the release you run now |
| CRDs | `helm upgrade` of `agent-factory-crds`. Additive fields only within a minor; an older CRD refuses objects the new factory writes | `kubectl get crd tasks.maku.ogenki.io -o yaml` carries the new field |
| Broker | The `migrate` init container applies the schema as the owner role before the broker serves; migrations are additive | The broker pod is `Running`; the init container's log lists the applied files |
| Factory | Reads the CRDs and the broker's new routes; an older broker refuses only the new posts, logged, never the task. Upgrade both together, the broker first: until it is upgraded, a room misses the facts the new factory writes, such as who merged its pull request | `maku_factory_build_info{version}` |
| Runs and adapters | Harness images, the run-controller, the gateway and the Slack App follow; a newer harness against an older broker logs the refusal and carries on | A new task's room shows the run's events |
| Verify | **System** (`/system`, the gear) shows the broker's and the factory's versions and flags skew; the preflight (`helm test`, or `maku preflight`) checks Secrets, CRDs and exposure | Zero skew, preflight green |

## Stable releases {#stable-releases}

Maku ships several releases a week and names one a month stable. A stable release has run for seven days on
the author's platform with no later fix, and the upgrade to it from the stable release before was tested on
a cluster.

| | |
|---|---|
| Supported upgrade path | From one stable release to the next |
| Fixes for an older release | None: a fix is a new release |
| A security fix | A new release, named stable at once, after the upgrade test and without the seven days |

## Contents

- [Stable releases](#stable-releases)
- [How an upgrade runs](#upgrade-flow)
- [Conversational Team Rooms DM threads](#team-rooms-dm-threads)
- [A repository publishes releases](#repository-releases)
- [A project's next agent is told what came before](#project-handover)
- [Tasks started from New task move on by themselves](#new-task-steps-up)
- [A repository picks its workflow](#repository-workflow)
- [A shipped workflow keeps what you leave out](#shipped-workflow-keys)
- [Coordination is gone](#coordination-removed)
- [Recommendations and five new advice migrations](#recommendations)
- [Declared checks run in every workflow](#declared-checks)
- [Repository lessons are gone](#lessons-removed)
- [Runs read failed CI job logs](#ci-job-logs)
- [An ended task's cost settles by default](#final-spend)
- [The preflight checks RunLore's verification](#verification-preflight)
- [Every run follows the merged AGENTS.md](#merged-guidance)
- [An approval merges after two minutes](#approval-settles)
- [The old `human.slack*` config is gone](#old-slack-config)
- [v0.66.0](#v0660)
- [v0.66.0-rc.4](#v0660-rc4)
- [v0.66.0-rc.3](#v0660-rc3)
- [v0.66.0-rc.2](#v0660-rc2)
  - [Before you upgrade](#before-you-upgrade)
- [v0.66.0-rc.1](#v0660-rc1)
  - [The chart and file rename](#the-chart-and-file-rename)
- [v0.65.0](#v0650)
- [v0.64.1](#v0641)
- [v0.64.0](#v0640)
- [v0.63.1](#v0631)
- [v0.63.0](#v0630)
- [v0.62.1](#v0621)
- [v0.62.0](#v0620)
- [v0.61.0](#v0610)
  - [Toolchain egress for checks and `AgentRun` allow-list pattern](#toolchain-egress-for-checks-and-agentrun-allow-list-pattern)
  - [Sandbox checks run once per implementer head](#sandbox-checks-run-once-per-implementer-head)
  - [Run timings and latency objective](#run-timings-and-latency-objective)
  - [Required stages settled at triage](#required-stages-settled-at-triage)
- [v0.60.0](#v0600)
- [v0.59.0](#v0590)
- [The chat loop's routes, and amenders as prompters](#the-chat-loops-routes-and-amenders-as-prompters)
- [The Slack adapter: Socket Mode, the broker's thread map, two-step Confirm](#the-slack-adapter-socket-mode-the-brokers-thread-map-two-step-confirm)
- [Chat links and threads move to the chat tables](#chat-links-and-threads-move-to-the-chat-tables)
- [Projects and the `Project` CRD](#projects-and-the-project-crd)
- [Upkeep routines and `schedules[]` deprecation](#upkeep-routines-and-schedules-deprecation)
- [The `golang` profile reaches the Go vulnerability database](#the-golang-profile-reaches-the-go-vulnerability-database)
- [`evaluation.treatmentModel`](#evaluationtreatmentmodel)
- [The `model:<alias>` label pin](#the-modelalias-label-pin)
- [Run aliases and per-alias prices](#run-aliases-and-per-alias-prices)
- [GitHub release downloads only while the toolchain installs](#github-release-downloads-only-while-the-toolchain-installs)
- [Gemini: the gemini and vertex presets](#gemini-the-gemini-and-vertex-presets)
- [The OpenCode image runs repository checks](#the-opencode-image-runs-repository-checks)
- [Early commands are held, refused input is answered](#early-commands-are-held-refused-input-is-answered)
- [Queued notes reach the next run of any kind](#queued-notes-reach-the-next-run-of-any-kind)
- [Web New task starts are broker-confirmed](#web-new-task-starts-are-broker-confirmed)
- [A step-up is costed at the target workflow's budget](#a-step-up-is-costed-at-the-target-workflows-budget)
- [Opt-in OpenCode harness](#opt-in-opencode-harness)
- [Workflows as stage lists and custom roles](#workflows-as-stage-lists-and-custom-roles)
- [Independent stage switches and `scoper.planTier`](#independent-stage-switches-and-scoperplantier)
- [A task steps up once](#a-task-steps-up-once)
- [The six-tool MCP surface, and the names it replaced (v0.5x, six-tool surface)](#the-six-tool-mcp-surface-and-the-names-it-replaced-v05x-six-tool-surface)
- [Merge policies removals](#merge-policies-removals)
- [Merge policy safety tightening (v0.53.x)](#merge-policy-safety-tightening-v053x)
- [Merge policy usability and GitOps](#merge-policy-usability-and-gitops)
- [The gate picks the policy from the diff (v0.52.0)](#the-gate-picks-the-policy-from-the-diff-v0520)
- [Workflows name what runs](#workflows-name-what-runs)
- [Workflows: old names warn (v0.51.0)](#workflows-old-names-warn-v0510)
- [Merge policies: bounds, guardrail defaults and evidence levels (v0.50.0)](#merge-policies-bounds-guardrail-defaults-and-evidence-levels-v0500)
- [The merge policy catalog (v0.50.0)](#the-merge-policy-catalog-v0500)
- [The shared ClusterRoles in the CRD chart (v0.48.0)](#the-shared-clusterroles-in-the-crd-chart-v0480)
- [The demo's model gateway (v0.48.0)](#the-demos-model-gateway-v0480)
- [From the demo to production](#from-the-demo-to-production)
- [The Slack App's subchart, the broker's parity keys, the factory's default-deny (v0.48.0)](#the-slack-apps-subchart-the-brokers-parity-keys-the-factorys-default-deny-v0480)
- [The runs namespace's default-deny, optional (v0.48.0)](#the-runs-namespaces-default-deny-optional-v0480)
- [The clean-up (v0.48.0)](#the-clean-up-v0480)
- [The per-repository merge policy removed (v0.48.0)](#the-per-repository-merge-policy-removed-v0480)
- [One policy-management stage, `merge.maxPerDay`, `factory/hold` (v0.50.0)](#one-policy-management-stage-mergemaxperday-factoryhold-v0500)
- [Reusable merge policies (v0.48.0)](#reusable-merge-policies-v0480)
- [Exposure and the web front door (v0.47.0)](#exposure-and-the-web-front-door-v0470)
- [The preflight (v0.47.0)](#the-preflight-v0470)
- [Private code (v0.47.0)](#private-code-v0470)
- [Secrets by name (v0.47.0)](#secrets-by-name-v0470)
- [The GitHub account link (v0.47.0)](#the-github-account-link-v0470)
- [RunLore's knowledge base for runs (v0.47.0)](#runlores-knowledge-base-for-runs-v0470)
- [Run traces (v0.47.0)](#run-traces-v0470)
- [Scrape objects, alerts and dashboards (v0.47.0)](#scrape-objects-alerts-and-dashboards-v0470)
- [Runs through the model gateway (v0.46.0)](#runs-through-the-model-gateway-v0460)
- [Push enforced (v0.46.0)](#push-enforced-v0460)
- [Two GitHub Apps (v0.46.0)](#two-github-apps-v0460)
- [Per-run tokens (v0.46.0)](#per-run-tokens-v0460)
- [The run path (v0.46.0)](#the-run-path-v0460)
- [The chart contract (v0.46.0)](#the-chart-contract-v0460)

## Conversational Team Rooms DM threads {#team-rooms-dm-threads}

`maku-slack` now delivers **Team** room `@mention` notifications into per-participant direct-message threads, mirrors follow-up replies both ways, and supports muting a room from its DM thread ([chat DM thread routes]({{< relref "/docs/reference/api.md#put-and-post-apichatdm-threads" >}})).

- **Upgrade `maku-broker` before `maku-slack`.** The broker's `migrate` init container applies the additive migration `20270102120000_chat_dm_threads.sql` (`chat_dm_threads` and `chat_mention_deliveries`) and serves `PUT /api/chat/dm-threads`, `POST /api/chat/dm-threads/delivered` and `POST /api/chat/dm-threads/{room}/mute`. An older broker returns `404` on those routes until upgraded.
- **Optional `"*"` repository wildcard.** [`webhooks[].repositories`]({{< relref "/docs/reference/config.md#broker-fields" >}}) and [`human.mcp.sponsored[].repositories`]({{< relref "/docs/reference/config.md#broker-fields" >}}) now accept `"*"` alongside `owner/name` entries (deduplicated case-insensitively; an empty `human.mcp.sponsored[].repositories` still fails closed), so subscribers and chat principals such as `maku-slack` can cover every served repository without listing each one.

## A repository publishes releases {#repository-releases}

A repository can now say, in its own `.github/maku.yaml`, which of its tags are versions
([how]({{< relref "/docs/reference/config.md#a-repository-publishes-releases" >}})). In a project, what comes after its
issues in another repository then waits for a version that has their changes. Nothing changes until one does.

**Upgrade the factory first.** An older factory does not know the `releases` key: it relies on its last-valid-owner
fallback to keep existing owned repositories (a new repository, or one restarted without fallback state, loses
ownership) and pauses automatic merges until the key is gone or the factory is upgraded.

## A project's next agent is told what came before {#project-handover}

When an issue of a project starts, its agent now reads what the issues before it did: the pull request's description
and the files it changed ([what passes]({{< relref "/docs/concepts/projects.md#what-the-next-agent-is-told" >}})).
**Between two private repositories of one owner, that text can be read in a room of the second**, by someone who may
not read the first. To a public repository, or another owner's, only the version passes. There is nothing to set.

## Tasks started from New task move on by themselves {#new-task-steps-up}

A task that fails in a way a deeper workflow can fix runs once more under it. One started from **New task** asked
first, although its card had shown the higher cost. Tasks started from New task now move on by themselves, up to the
amount their card shows. To keep being asked, set `spec.workflow.stepUp: ask` on the `Repository`.

- A task on the repository's default workflow moves on by itself; one whose workflow you picked asks first, as before.
- The same goes for a task started from a coding agent's form, which now shows that amount too.
- The broker and the factory can be upgraded in either order. Until both are, tasks ask. The broker adds one column
  (`20270101100000_handoff_starts_step_up_shown.sql`).

## A repository picks its workflow {#repository-workflow}

A repository can now choose among the platform's workflows in its own `.github/maku.yaml`
([how]({{< relref "/docs/reference/config.md#a-repository-picks-its-workflow" >}})). Nothing changes until one does.

- **Upgrade the factory first.** An older one does not know the `workflow` key: it goes on owning the repository, and
  stops its automatic merges until the key is gone or the factory is upgraded.
- **Whoever can merge in a repository can now raise what its tasks may spend**: with `default: careful`, from $5.10 to
  $13.60 a task. To keep the limit, set `spec.workflow.budget: standard` on its `Repository` before you upgrade.

## A shipped workflow keeps what you leave out {#shipped-workflow-keys}

An entry named `quick`, `standard` or `careful` that writes only some keys now takes the others from the
shipped workflow. Before, one key replaced the whole workflow: `careful` with only `models` lost its plan,
its split, its code search and its judge, with no warning. Before you upgrade, the new release's
`maku workflow show --since v0.67.0 --config FILE MANIFEST...` prints what each such entry gets back.

- **Such an entry gets the rest back.** `careful` with only `models` plans, searches and is judged again,
  and a task may spend up to $13.60. To keep what you run today, write the workflow whole, with `stages`.
  To turn off one part, such as the judge, write it in `overrides`.
- **An entry that writes `stages`, `template`, `tier`, `loop` or `checks` still takes nothing from the shipped
  workflow.** Only two points below can change what it runs: `stallSteps`, and the scoper's model.
- **A `loops` row with only `models` no longer replaces the shipped workflow**, nor does `loops.default` with only
  `models` and `stallSteps`. The workflow gets its stages back.
- **`loops.default.stallSteps` now counts for every workflow that stops a run that commits nothing.** One
  written as `stages` stopped at 80 steps before, whatever the row said.
- **Any other row for a shipped workflow still replaces it.** `maku config validate`, `maku workflow show` and the
  factory's log now say what it loses. Write the change in `workflows.<name>.overrides` and remove the row: it will be refused together
  with `templates`.
- **A workflow that names a model for its scoper now runs it on that model**, on public repositories (on a
  private one, a `tier-*` name only). Until now the line did nothing, and the scoper ran on its tier's model.
  On OpenCode, a Gemini model moves [the whole task to OpenHands]({{< relref "/docs/use/repositories/opencode-harness.md#selecting-opencode" >}}),
  its implementer too. To keep what you run today, remove the line.

See [change a shipped workflow]({{< relref "/docs/reference/config.md#change-a-shipped-workflow" >}}).
## Coordination is gone {#coordination-removed}

**Breaking.** Coordination, which planned one change across two repositories, is removed. A
[project]({{< relref "/docs/use/repositories/projects.md" >}}) groups the issues of one feature across repositories.

**Before you upgrade**, and before the CRDs change, delete the coordination tasks the factory stored. To see the list
first, leave out the last `|` and the `xargs` line:

```bash
kubectl get tasks.maku.ogenki.io -A -o json |
  jq -r '.items[] | select(.spec.kind) | "\(.metadata.namespace) \(.metadata.name)"' |
  xargs -r -n2 kubectl delete tasks.maku.ogenki.io -n
```

- **If you ran `mode: execute`**, let every family that has started finish first, or stop its tasks. The factory you leave
  rejects a waiting child once its parent is gone, and the new one takes an unfinished integration task for an ordinary
  task, and runs it.
- **What it deletes.** The parents and their integration tasks. The children stay, and every room keeps its history. Once
  the CRDs are upgraded the command finds nothing, because `spec.kind` is gone. A parent you forgot starts nothing, but
  the factory logs an error about it until you delete it by name. To find it:
  `kubectl get tasks.maku.ogenki.io -A | grep Coordinating`.
- **The config.** Remove the `coordination` block from the factory's config (`maku-factory.config.coordination`) and from
  the broker's (`maku.broker.coordination`), even with `mode: off`. The charts refuse to render with it, and the factory
  and the broker refuse to start with it in a file you manage by hand.
- **CRDs and GitOps.** `spec.kind`, `spec.coordination`, `spec.coordinationParent`, `spec.integration`,
  `spec.coordinationArtifacts`, `status.coordination` and `status.result` leave the `Task` CRD, with the source
  `coordination` and the phase `Coordinating`.
- **The broker's Role** no longer reads tasks and ConfigMaps in the release namespace.
- **The database.** `chat_threads` keeps its `coordination` column in this release, unread, so a rollback finds it. A
  later release drops it.
- **Removed.** The MCP tools `coordination_plan`, `coordination_draft`, `coordination_checkout`, `coordination_open` and
  `room_integration`, `maku coordination checkout`, the `/api/coordinations/*` and `/v1/coordinations/*` routes, the
  coordination panel of the room page, the four `AgentFactoryCoordination*` alerts with their two dashboard panels, and
  the `maku_factory_coordination_*`, `maku_rooms_coordination_*` and `maku_slack_coordination_*` metrics.

| Before | Now |
|---|---|
| A plan across two repositories: `coordination_plan`, or a Slack mention that names both | One issue in each repository, under one project. A Slack mention that names two repositories is one ordinary request |
| A final check across the repositories | An ordinary last issue, started once the others are merged |
| `maku coordination checkout <parent>` | `gh pr checkout <number>` in each repository |
## Recommendations and five new advice migrations {#recommendations}

Recommendations are **on by default** in v0.67 (`human.recommendations.enabled: true`): the optional question after an ended task that went badly, personal tips from the built-in catalogue, the header bell, each repository's **Suggestions** tab (`/policies/<owner>/<name>?tab=suggestions`), and the Slack DM question and weekly line.

- **Database migrations.** Five additive migrations (`20261227214818_advice.sql`, `20261228215702_advice_fine.sql`, `20261229073000_advice_readiness.sql`, `20261229080000_advice_fixes.sql`, `20261229120000_advice_dm.sql`) add `advice_answers`, `advice_tips`, `advice_prefs`, `advice_readiness_dismissals` and `advice_fixes` with row-level security and retention grants. Upgrade the broker (its `migrate` init container applies them before `serve`) before the factory.
- **Turning it off or omitting entries.** Set `human.recommendations.enabled: false` in the broker config to disable recommendations (`404` on `/api/advice*` and `/api/routines/suggestions`), or list built-in catalogue ids under `human.recommendations.disabledEntries` to omit specific tips (unknown ids fail startup).

## Declared checks run in every workflow {#declared-checks}

A public repository that has `.github/agent-checks.yaml` on its default branch now gets those checks in every
workflow, `quick` included. Before, a maintainer had to set `checks: true`. Implementer runs of such a
repository take longer, by the time its checks take. To keep them off, set `checks: false` on the
implementer stage of the workflow, for example `quick`:

```yaml
workflows:
  quick:
    description: One implementer. For changes a check can verify.
    budget: standard
    stepUp: standard
    stages:
      - {role: implementer, stall: true, checks: false}
```

A repository without the file sees one change: with `checks: true`, its runs no longer open the install
network for nothing. Check declaration state is visible on `kubectl get repository` (the `Checks` column,
`status.config.checks`: `declared`, `absent`, or `invalid`) and on `/policies/<owner>/<repo>`.

When upgrading from before `PRFact.LookFirst`, upgrade `maku-broker` before `maku-factory` (and upgrade
`agent-factory-crds` before `maku-factory` for `Repository.status.config.checks`).

## Repository lessons are gone {#lessons-removed}

**Breaking.** Rules are now lines of the repository's `AGENTS.md`, so your local tools follow them too. `/factory remember`, **Remember this** and `maku teach` (alias `maku learning teach`) open a pull request that adds one.

**Before you upgrade**, print the lessons that are active. Pick the ones that should bind everyone and add them to `AGENTS.md` under `## Rules taught in Maku`:

```bash
maku learning list --repo owner/name --json | jq -r '.lessons[] | select(.state == "active") | "- " + .text'
```

- **Rulesets (safe order).** Repositories enforcing Maku's `agent-branches` (`~ALL` excluding `agent/**`, `main`, `revert-*`, `maku/codify-*`, `factory/promote-*`) and `agent-merge` rulesets reject `refs/heads/maku/rules` with HTTP 422 until allowed. Update them in this order: (1) add `refs/heads/maku/rules` to `agent-merge` `ref_name.include`, (2) add `refs/heads/maku/rules` to `agent-branches` `ref_name.exclude`, and (3) mirror both changes in the repository's `.github/rulesets/`.
- **The chart and broker config.** Remove `learning` from your `maku-core` chart values (`maku-core` refuses to render with it) and remove any top-level `learning:` block from a hand-managed `room-broker` config file (`ROOMS_CONFIG`): the broker decodes its config strictly and fails startup on unknown keys.
- **The database.** The lesson tables stay in this release, unread, so a rollback finds them. The next minor release drops them.
- **CRDs and GitOps.** `spec.learning` and `spec.skillRequest.lessons` are removed from the `Task` CRD (including its `XValidation` rule). Existing objects in etcd are pruned on next write; remove those fields from any static or GitOps `Task` manifests.
- **Local mode.** Under `human.mode: local`, proposing rules uses the broker's factory token and requires `api.systemRepositories.system:broker` in the factory config alongside `api.systemIssuerMode` / `api.systemPrincipals`.
- **Removed.** The `/api/lessons*` and `/v1/lessons*` routes, `maku learning list|show|edit|stop|resume|codify`, `--without-lessons`, `spec.learning` on a `Task`, the `lessons:` line of a skill request, and the `maku_learning_*` metrics.
- **CLI and UI.** `maku teach`, `maku skills` and `maku skill` are top-level commands (`maku learning teach|skills|skill` remain as aliases). The primary nav item is now **Repositories** (keeping `/policies` URLs); Skills live on its repository tab, and `/learning` redirects there.
## Runs read failed CI job logs {#ci-job-logs}

A run cannot reach the storage GitHub keeps Actions job logs on. `forge_read` with target `checks` now
returns the last lines of each failed job on the task's pull request for every repository, not only one in
hardening mode `enforce`.

It needs what `forge_read` already needed: `broker.hardening.forgeRead.audience: agent-factory` on the
broker, and `api.systemPrincipals` mapping its ServiceAccount to `system:broker` on the factory
([reads filtered]({{< relref "/docs/concepts/hardening.md#hardening-reads-filtered" >}})). Without them a run
works as before, without the logs. Upgrade the factory with the broker: an older factory refuses the read.

## An ended task's cost settles by default {#final-spend}

`facts.finalSpend` is now `true` when the factory's config does not set it. A few minutes after a task's last run ends, the
factory prices the runs again and posts the final cost to the room, so the status, the CLI and Slack show what the ledger
shows. Before, they could stay at a value read during the run. A task with a run the meter cannot price posts no final cost.

To keep the old behaviour, set `facts: {finalSpend: false}`.

After the upgrade the factory also tries once for each task that had already ended. Their cost does not change, a closed
room drops the post with one log line, and `maku_factory_task_spend_final_seconds` gets one long value for each.

## The preflight checks RunLore's verification {#verification-preflight}

This applies only if an entry of `api.internalPrincipals` has `verification: true`. The preflight has a new check,
`verification`: `helm test` and `maku preflight` now fail when no `webhooks[]` subscriber of the broker has the
principal's name and takes `room.merged` for each of its repositories, since a merged fix is then never verified.
Add the subscriber, or set `verification: false`. A repository with no class that sets
`monitor.verification.within` is a warning. Upgrade the broker first: an older one cannot list its subscribers, which is a warning too.

## Every run follows the merged AGENTS.md {#merged-guidance}

Nothing to change. Every run now gets the repository's `AGENTS.md` in its rules, as merged on the default branch, up to
32 KiB. OpenHands runs did not get it before; OpenCode and Codex runs read the copy in their checkout. With no `AGENTS.md`,
runs get `CLAUDE.md`.

- **A change to `AGENTS.md` applies once it is merged**, not to the pull request that carries it.
- **OpenCode runs ignore a repository's `opencode.json` and `.opencode/`.** Move what an agent must know into `AGENTS.md`.
- **Both are protected paths now**, beside `.claude/` and `.cursor/`.

Upgrade the harness images with the factory: the change is in the images.

## An approval merges after two minutes {#approval-settles}

With `merge.approveToMerge`, a pull request now merges once a maintainer's approval is two minutes old; until then the task
waits in `AwaitingCI` with `approval_settling`. GitHub records a push a little after it lands, and the wait lets the gate
see every commit the approval could have been for. There is no setting for it, and no value to change.

`tasks.maku.ogenki.io` gains `status.runs[].endedAt`, the run's own finish time: upgrade the CRDs first, as always. A push
after it is no longer taken for the run's, even when the factory was down and saw the end late.

## The old `human.slack*` config is gone {#old-slack-config}

**Breaking**, for an install that has not moved to `human.chat` yet. The six blocks `human.slackLink`,
`slackDecide`, `slackStop`, `slackRetry`, `slackAnswer` and `slackIntents` are removed, with the
`/api/slack/*` routes they served. The `maku-core` chart refuses to render with one of them set, and a broker
config that carries one fails startup. Move before you upgrade:

```yaml
broker:
  human:
    slackLink: null        # and slackDecide, slackStop, slackRetry, slackAnswer, slackIntents
  chat:
    providers:
      slack:
        enabled: true
        principal: slack-app          # was slack*.principal
        workspaceID: T0123ABCD        # was slack*.teamID
        linkRepository: owner/repo    # was slackLink.repository
        transport: socket             # or events, with signingSecret
        allowUnsignedDecisions: true  # Socket Mode only, to keep approving from Slack
```

- **The Slack App.** It must be from v0.59 or later, which calls `/api/chat/*`. An older one gets `404`.
- **The database.** A migration copies `slack_links` into `chat_links` once more, then drops `slack_links`
  and `slack_link_codes`. No link is lost. While the broker pods roll, and after a rollback to v0.66, an
  unlink from Slack fails on the old broker, because it still deletes from the dropped table; everything else works.
- **The metric.** `maku_rooms_slack_decisions_total` is gone: only the old route counted it, so the
  `SlackDecisionsSpike` alert never fired on a `human.chat` install. The alert now reads
  `maku_rooms_chat_actions_total{provider="slack", action="decide", result="ok"}`, which counts approvals
  and denials alike. Update your own rules and dashboards the same way.

## v0.66.0 {#v0660}

Promotes `v0.66.0-rc.1` through `v0.66.0-rc.4` with no extra database migration, CRD change, or chart value change beyond
`rc.4`. Upgrading from `v0.65.0` or earlier: read [rc.1](#v0660-rc1) through [rc.4](#v0660-rc4) and follow
[rc.2's upgrade order](#before-you-upgrade) (upgrade the broker before the factory).

## v0.66.0-rc.4 {#v0660-rc4}

No database migration, no CRD change and no chart value changes. From an older release, follow
[rc.2's steps](#before-you-upgrade) too.

- **Upgrade the broker first, then the factory.** A task's facts now name who merged its pull request, and an older broker
  refuses facts that do.
- **The web UI is reorganised.** The Evidence page is part of Policies, and its old address redirects there. A repository's
  policies have three tabs: Policies, Decisions and Edit. An ended room opens on its outcome, the log one press away.
- **Some acts ask first.** Confirming a coordination plan, deciding a policy exception, stopping a lesson from a room and
  starting a recommended skill each say what will happen before they do it.
- **After linking a chat or GitHub account, the page redirects.** A script that posts to `/link/github/confirm` or to an
  unlink route now gets a `303` to the page, not a `200`.
- **`capabilityServer.enabled: true` fills in what it can.** The chart now sets the listener, TLS, CA, client certificate and
  preview key paths from its own values, and a path you wrote in the config stays as it is.

## v0.66.0-rc.3 {#v0660-rc3}

No database migration and no chart value changes. From an older release, follow [rc.2's steps](#before-you-upgrade) too.

- **`scripts/shadow-merge-tally.sh` is gone.** Run `maku policy explain owner/name <policy>` instead: with `--output json` it prints [every count]({{< relref "/docs/concepts/factory.md#calibration" >}}).
  A merge that a bot such as Renovate made itself, with no approval, no longer counts as a person agreeing with the policy.
- **`maku policy drill` asks for a listed maintainer**, one of the repository's `maintainers` who can write to it, as
  `maku policy wrong` does. The MCP client and pages of another site can no longer start a drill.
- **The merge guardrails now reach the policies written in the factory's config file.** Their paths and checks are added, and
  a cap over the guardrail is lowered, with a warning in the factory's log. By default a policy merges 10 files and 300
  lines at most, and nothing under `.github/`. Such a policy's `monitor.flux` takes `merge.fluxSource` when it names no source.
  A pull request that changes a protected path of any such policy, even one that is off, now waits for a person, and an
  approval you saved for one of these policies must be given again, since the policy changed.
- **`merge.awaitingCIFor: 0s` no longer means no bound.** It is the default, 24 hours, with a warning in the factory's log.
- **An open audit survives a change of `merge.mergerLogin`**: its pull request still waits for a maintainer while the audit
  label is on. The new merger does not count the answer, so answer the open audits first all the same.
- **The factory's labels are read whatever their case**, such as `Factory/Skip`.

## v0.66.0-rc.2 {#v0660-rc2}

No database migration and no chart value changes.

### Before you upgrade {#before-you-upgrade}

In this order:

1. Install the new release's `maku` on the machine you upgrade from.
2. Run `maku config validate --config FILE MANIFEST...`, where FILE is the factory's config file and the manifests are
   your `Factory`, `Repository` and `MergePolicy` objects. Fix what it refuses: a refused `Factory` stops every repository.
3. Where Flux delivers a repository (`merge.fluxSource`), set each `live` `semver-patch` binding that has no `proof` to
   `mode: shadow`.
4. If you wrote the factory's Role yourself, add `list` on `repositories` in the API group `maku.ogenki.io`.
5. Upgrade `agent-factory-crds`. An older CRD drops what the factory now writes in the status: the version of each
   policy served live (`Repository.status.classes[].liveClass`), its earlier versions, and the result of each stage. Without
   the first, a live policy in a repository's own file serves in shadow after every restart.
6. Upgrade the broker, `maku-factory` and the harness images together, then each developer's `maku`.
7. If the factory's config file declares a repository, move it to a `Repository` object. The factory keeps the proof of a
   live policy only there: without one, the policies of the repository's own file return to shadow at every restart.
8. Promote again the policies of a repository's own file that now serve in shadow.

### What changes {#unreleased-changes}

- **A merge with no monitor verdict gets one, read from GitHub.** With `policyManagement.stage: manage`, the factory takes
  each labelled merge of the last 180 days that has no verdict comment, once its window (`followUpWindow`, 7 days for a
  policy with no monitor) and one more day have passed, and posts one comment on it: at most one merge per repository every
  10 minutes, so old pull requests get comments for a while. It skips reverted merges, drills and a bot's merges that the gate
  never judged. It can add `factory/follow-up-of:#<n>` to a later pull request and `factory/monitor:regression` to the merge.
  For a merge the policy made alone, either is a wrong call and restarts its promotion count. Both count toward
  `merge.breaker.maxFollowUps`, which can send a live policy back to a maintainer. The kill switch stops the recovery. A maintainer's approval of the exact
  merged commit, given before the merger App or the bot that opened it merged it, now counts toward promotion. Recovered
  verdicts have their own metric, `maku_factory_monitor_recovered_verdicts_total`, and raise no alert. A downgrade leaves the
  comments and labels, and the older version counts them the same way.
- **A plan-first task writes no code before a plan is approved.** A scoper that ran out of budget, reached its tool-call
  limit or left no plan used to start the implementer anyway. The task now stops as `plan_missing`, and `/factory retry`
  plans again. So does a task a policy made plan-first with `requires: [plan]`. A task queued for its implementer without a
  plan at the upgrade stops the same way; one already coding goes on.
- **Retrying a plan-first task plans again.** After a question, `/factory retry` shows the plan with its assumptions for
  approval, where it started the implementer. After a second revision it runs the scoper once more, where it coded the
  rejected plan. A maintainer's new `/factory plan skip` starts the code without a plan. `planGate: auto` approves a plan the scoper is sure of, never one that rests on an unanswered question.
- **A repository's own file never goes live by a hand edit.** A policy written `mode: live` in
  `.github/maku.yaml` now serves live only when `Repository.status` says that version was served live,
  or records its promotion. No release before this one records the version served live, and v0.64.1 records no promotion.
  So from v0.64.1, **every** live policy in a repository's own file serves in shadow after the upgrade, however it went
  live. From v0.65.0 or v0.66.0-rc.1, one whose promotion is recorded stays live. Promote each of the others
  ([demotions]({{< relref "/docs/operate/merge-policies.md#demotions" >}})). A repository declared in the
  factory's config file has no status to keep that in, so its live policies serve in shadow after every
  restart: move it to a `Repository` object. The `revert` binding follows the same rule: set
  `spec.merge.autoRevert` instead. Policies bound on a `Repository` object do not change. A factory that
  cannot list the `Repository` objects at startup now exits after five tries, so a Role you wrote
  yourself needs `list` on `repositories` in the API group `maku.ogenki.io`.
- **A step-up never quotes more than the repository allows.** With `workflow.budget` set, the workflow card, New task and the
  step-up's comment named the deeper workflow's own ceiling. They now name the repository's cap. A step whose first run does
  not fit under the cap is no longer offered: the task stops, and a `step-up-capped` comment gives the amounts.
  Slack shows **Run again deeper** only where a step is offered.
- **Each reviewer role has its own rounds.** A change request from a custom role such as `security-reviewer` used to spend the
  built-in reviewer's `maxRounds` too, so the reviewer's first request could end the task as `review_rounds_exhausted`. A
  workflow with several reviewers can now run more reviews; the task's budget still bounds them all.
- **Settings that did nothing are now refused.** Check your `Factory` and `Repository` objects before the upgrade, with the
  new release's `maku config validate`. The message says what to use instead.
  - A refused `Factory` stops everything: at its start, the factory waits and serves no repository. It writes no `Accepted`
    condition while it waits. `/readyz` and the factory's log give the reason.
  - A refused `Repository` is not served. The log and its `Accepted` condition give the reason.
  - This also applies after the upgrade, without a restart. When you edit the `Factory` to add a tester without `when`,
    the next sync stops serving each repository that runs that workflow and sets no `merge.contractCheck`, even if
    nobody edited its `Repository`.

  | Setting | Use instead |
  |---|---|
  | `gate: {when: always}` on a scoper stage | The `plan-first` label, or `gate: {when: plan-first}` |
  | `workflow.small.mode: live` | `shadow` or `off` |
  | `workflow.small.budget` | Nothing read it: remove it. `workflow.budget` caps every task of the repository |
  | `allowed: true` on a stage, and `workflow.addStages` | A workflow with the stage, chosen with `workflow.default` |
  | `{role: tester}` without `when`, on a repository whose default workflow, schedule or routine runs it and that sets no `merge.contractCheck` | Set `merge.contractCheck`, or give the stage `when: repository.testFirst` |
  | A `loops.<name>` row for a workflow written as `stages` | Remove the row's keys: the stages set what runs. `ask` has no stage setting: such a workflow always asks when an issue states no acceptance check. A row that holds only `models` still loads |

- **A live policy that nothing checks is served in shadow.** If a policy admits configuration or code, and has no
  [correctness signal]({{< relref "/docs/use/automation/merge-policies.md#what-checks-the-meaning" >}}), it stops merging
  alone after the upgrade: `mode: live` stays in your file, and changes nothing. Its status says `Unchecked`. To let it merge again, require a plan and tests, set a
  `diffShape` that is a signal, or keep every path to `.md`, `.mdx`, `.rst` or `.adoc`. `.txt` is not prose.
  The stages count only on pull requests that Maku's agents open. A policy that adopts a bot's pull requests runs neither
  of them, so with `requires: [plan, tests]` alone it is served in shadow too.
- **A live prose policy stays live, and is audited.** Maku asks a maintainer about [one merge in
  five]({{< relref "/docs/reference/merge-policies.md#the-audit" >}}). If nobody answers, the policy merges until the next question is due, then waits.
  Merges made before the upgrade count. At the default rate, a policy with eight or more of them asks about its first pull request, and the
  others wait at once, as `audit_pending`, until you answer.
  `mergeGuardrails.auditEvery` sets the rate, from 2 to 10. No value turns it off.
- **A live policy's name has at most 30 characters.** GitHub refuses the longer label that counts its merges. After the
  upgrade, a binding with a longer live name is refused alone, as `Invalid`. A live policy with a longer name in the
  config file is served in shadow, with a warning.
  Before the upgrade, rename the policy or set it to `shadow`. A new name starts its evidence again.
- **Answer the open audits before you change `merge.mergerLogin`.** Maku knows an audit by the label its merger App put on. Under
  another login it no longer sees the open questions.
- **A maintainer can call a merge wrong**, with the label `factory/wrong` or `maku policy wrong`. It restarts the policy's
  promotion count and can pause it ([how]({{< relref "/docs/reference/merge-policies.md#wrong-call" >}})).
- **A policy's evidence survives a restart.** `Repository.status.classes[].versions` keeps up to 10
  versions of each policy, the newest, so an edit that does not loosen it hides no agreed decision once
  the factory restarts. A version replaced before the upgrade was not kept: the decisions made under it
  stay unknown and do not count. Upgrade `agent-factory-crds` first: an older CRD drops the field.
- **The promotion count has one rule, applied to past pull requests too.** A policy needs its minimum of
  agreed decisions since its last wrong call, and a passed drill. A revert, or a
  maintainer's request for changes on the commit the policy would have merged, restarts the count at once.
  So does a regression or a follow-up fix, for a merge the policy made alone. Every approved merge now records what each shadow policy would have done, so approving early earns
  evidence too. The `bad_outcome` blocker is gone: `below_minimum` names the wrong call. Counts move on the first read after the upgrade:
  a policy that `bad_outcome` blocked may become eligible at once, and a person must still promote it
  ([what counts]({{< relref "/docs/reference/merge-policies.md#promotion-shadow-to-live" >}})).
- **Only a maintainer or the merger App adds, removes or excuses a wrong call**, for the promotion count and
  the breaker. Anyone else's `factory/` label, dismissed review or late edit of a revert changes nothing. When GitHub
  cannot say what a revert said when it merged, `history_unread` blocks promotion until a maintainer edits its text.
- **GitHub's own reverts count for the breaker.** A merged revert that a person opened with the
  **Revert** button now demotes the policy whose merge it took back, as the factory's own does, past
  ones in the window included. It looks 180 days back, or as far as the oldest merge a policy's window holds. More than
  500 merged pull requests that look like a revert in that time decide `ledger_truncated`: a person merges there.
- **A required stage counts only when it passed.** For `requires: [plan, tests, judge, review]`, the gate now reads the
  result each stage recorded, and the judge's and the reviewer's must be about the commit to merge. A plan that failed
  and a judge that gave no verdict used to count. A judge required only by the diff no longer says it is running: a
  maintainer decides. A task in flight at the upgrade has no recorded result, so under a policy with `requires` it goes to a
  maintainer as `required_stage_missing`. Upgrade `agent-factory-crds` first: an older CRD drops the results.
- **A missing stage stops only what its policy decides.** A live policy that lacks a stage it requires keeps the pull
  request for a maintainer, even when a looser live policy would merge it. A policy in shadow no longer holds a live one up.
- **A step-up keeps the review and the judge a policy required.** The next workflow used to drop them, and the pull request
  then waited as `required_stage_missing`.
- **The judge's cost has its own line.** It was part of `implement`. The new harness images report the tokens the judge
  used, and the factory prices them, so a task's `judge` stage now carries a cost and its total does not change. Upgrade
  the broker, the factory and the harness images together. With any of them older, the cost stays in `implement`.
- **A pull request keeps one merge decision comment.** The factory edits its newest one instead of
  posting one per commit. It posts a new one when a person becomes needed, is needed for another reason, or is needed again after another run.
  The older decisions stay in it, folded. A script of yours that reads `agent-factory-decision` records
  must read every record at the start of a line, and take a policy's last one. Each now carries `at=`, when
  it was decided: do not date a record by the comment's last edit. Comments written before the upgrade stay valid evidence.
  **A downgrade misreads these comments**: an older factory takes the first decision of a comment, now the oldest one, so
  after a downgrade do not promote a policy on its evidence.
- **A comment of the factory counts as the factory last wrote it.** A decision or an outcome that anybody else
  edited into one no longer counts, and one edited out of it does.
- **`maku install --print` keeps the shipped `docs-links` policy.** It used to write its own, without the
  shipped line cap and with 20 agreed decisions to promote instead of 5. An existing install keeps what
  it has. To move to the shipped one: delete the `MergePolicy` `docs-links` first, then remove
  `docs-links` from `mergePolicies.catalog.exclude` and `allowedFiles` from its bindings.
- **A new install merges on a maintainer's approval.** `maku install --print` writes
  `approveToMerge: true` in the `Factory`'s `mergeDefaults`. An existing install keeps its setting: add
  the key to turn it on, or set `merge.approveToMerge: false` on a `Repository` to keep it off there.
  `maku repo add --merge-defaults=false` writes the key into the new `Repository` too.
- **Before you apply the files of a second `maku install --print`**, compare them with what you run. The
  command does not read your install, so its files carry both changes above. Remove `approveToMerge`
  from `factory/factory.yaml` to keep merging by hand. While your own `docs-links` policy exists, keep
  `docs-links` in `mergePolicies.catalog.exclude`, and its binding in each `Repository`: without the first,
  Helm refuses the upgrade and Argo CD overwrites your policy; without the second, nothing evaluates it.
- **Alert links open the documentation site.** Each `runbook_url` now starts at
  `https://maku.build/docs` and names a page of the site, such as `operate/failures/#factory-alerts`.
  If you set `monitoring.prometheusRule.docsURL` to a copy of your own, serve the same paths there.
- **`links-only` reads the page with a Markdown parser.** A target written with HTML entities or with a
  `..` segment can no longer hide another host or owner, and a sentence in brackets is no longer taken
  for a link. Only a target written in plain URL characters, before and after, may move
  ([which ones]({{< relref "/docs/reference/merge-policies.md#selection-from-the-diff" >}})). `.mdx` files no longer
  qualify: a policy that must cover them needs another shape, or a reviewer. A target
  such as `icon@2x.png` or `été.md`, and a very large page (about 500 KB), now wait for a maintainer. Links in deeply
  nested lists and targets with a pair of parentheses, refused until now, pass.
- **A relative link may not leave the repository.** Under a `links-only` policy, a relative target whose
  `../` climb above the repository's root now refuses `class_mismatch`: on GitHub it opens another page of
  github.com, such as `../../issues` from the README, or another owner's repository. A maintainer merges it.
- **An external link needs a reviewer to move.** Under a `links-only` policy, a link moved to another page
  of the same external host now merges only when a reviewer approved it, so not in the `quick` workflow
  ([which moves]({{< relref "/docs/reference/merge-policies.md#link-moves" >}})). Relative links inside the
  repository, and a `web.archive.org` copy of the old page, still merge on the check alone.
- **`requiresApproval` always holds.** A live policy whose conditions admit the diff now sends the paths it
  guards to a maintainer (`approval_required`), even while it is paused, at its cap, waiting on a check, or
  without a reviewer's verdict or a required stage. Before, another live policy could merge them. With a
  saved grant that covers those paths, it waits or merges as before. An adopted pull request that waits for
  its release age is handed over at once when it changes a guarded path.
- **Every policy is judged on the diff.** A live policy that is paused or at its cap no longer holds a pull
  request whose files it does not admit: another policy merges it, or the record says
  `no_policy_matched`.
- **A merge counts only for the policy that decided it.** When the gate's last decision names no policy
  (such as `no_policy_matched`, `patch_too_large` or `diff_unreadable` for a diff it could not read whole,
  required CI not finished), a maintainer's merge no longer counts for the predicted class: it lifts no
  breaker, starts no monitor and carries no `factory/merged:<class>` label. A merge on a maintainer's
  approval counts for the policy that would have decided the diff. So a paused policy resumes only on merges
  it decided. A task bound to one class (a schedule's finding, an adopted pull request) keeps that class.
  Pull requests the gate decided before this release count as they did, and so does one merged
  before the gate decided anything.
- **A shadow record always rests on the diff and on the factory's own push.** Records written before this
  release without their diff (`files=-`) were never read against it. When someone else pushed to the
  branch, no shadow policy records anything.
- **Two shadow policies on one pull request both earn evidence.** Each records its own version
  (`resolved=`), so a pull request merged unchanged counts for both. Before, it counted only for the
  strictest one. Records already posted do not change.
- **`ci_wait_expired` names the right check.** The comment lists the missing checks of the policy that
  waited, one that is still running included, or says that the policy file could not be read. Before, it
  could list none.
- **A shadow policy waits 30 minutes at most** for one of its `holdoutChecks`, counted from the moment
  the required checks are green. The pull request then goes on without it and gives it no evidence.
  A holdout that takes longer than that never earns its policy a promotion while it is in shadow. A
  live policy still waits for `merge.awaitingCIFor`.
- **A live `semver-patch` policy needs a rendered proof where Flux delivers the repository.** After the
  upgrade, a `live` `semver-patch` binding without a `proof` is refused with `MissingParameter` in a
  repository that sets `merge.fluxSource`. Its updates no longer merge alone, and no decision is
  recorded under that policy. **Before you upgrade, set that binding to `mode: shadow`** to keep the
  record. After it, move to a policy with a
  [rendered proof]({{< relref "/docs/use/automation/rendered-proof.md#set-up" >}}) and promote that one.
  The shipped `deps-patch` has none, so it needs a new name or
  [an exclusion from the catalog]({{< relref "/docs/use/automation/rendered-proof.md#keep-the-name" >}}). Do not remove
  `merge.fluxSource` to get past the refusal: the policy would merge updates whose effect nobody saw.
  Add `proof` only once the new CRDs are applied: older ones do not know the field. A class the
  config file declares is not refused: it runs in shadow, with a warning, as does a `live`
  `semver-minor` one without a `proof`.
- **An adopted pull request gets a hand-off comment for each new commit that is held.** A hand-off
  made before the upgrade, without a decision record, may be repeated once. The ones already missed are
  not repaired.

## v0.66.0-rc.1

A release candidate. Upgrade `agent-factory-crds` first, then the broker, whose `migrate` init container applies two
additive migrations, then `maku-factory`, the harness images and each developer's `maku`.

- **An agent's pull request never merges a change to the policy file by itself.** Whatever a class
  allows, a pull request that adds, edits, moves or removes `.github/agent-factory.yaml` or
  `.github/maku.yaml` waits for a person with the reason `gate_path`. If you keep a `.policy.yml` or
  a `CODEOWNERS` that lists `.github/agent-factory.yaml` or `.github/agent-factory/`, add
  `.github/maku.yaml` and `.github/maku/` beside them now: this release reads those names.
- **Codex, an opt-in harness.** Nothing changes until you configure it
  ([Codex harness]({{< relref "/docs/use/repositories/codex-harness.md" >}})). An alias of the gateway's
  `openai` preset now also serves `/v1/responses`, for runs only.
- **A harness without its image is refused at install.** `defaults.harness` or
  `evaluation.treatmentHarness` naming a harness whose `runController.images` tag is empty now fails
  `helm upgrade` with the value to set. Before, the first run failed.

### The chart and file rename {#the-chart-and-file-rename}

| Before | Now | The old name |
|---|---|---|
| `.github/agent-factory.yaml` | `.github/maku.yaml` | Read until v0.80 |
| `.github/agent-factory/` (`steering/`, `upkeep/`) | `.github/maku/` | Read until v0.80 |
| chart `maku` (the broker and the run controller) | `maku-core` | Published until v0.70.0, where `maku` becomes the whole product |

If you install `oci://ghcr.io/smana/charts/maku` by itself, change its address to
`oci://ghcr.io/smana/charts/maku-core` before you upgrade to v0.70.0. The values, the objects and
the release name stay the same. If you install `agent-factory`, there is nothing to do.

`.github/agent-checks.yaml`, the `factory/*` labels and the `/factory` comments keep their names.

Upgrade Maku before you move a repository's file: an older Maku does not see the new name and stops
serving the repository. For the same reason, move it only once you will not roll Maku back.

A file under both names is refused: the repository is not served, and `maku repo check` names the
two files. Moving the file with `git mv` and no edit changes nothing: the same factory owns the
repository, a live policy stays live, and an approved capability stays approved.

`maku repo migrate owner/name` opens the pull request that moves the file and the directory in one
commit; you merge it. If `CODEOWNERS` or `.policy.yml` names the old paths, the pull request lists
those lines: add the new paths to them first, or the moved file is no longer covered.

## v0.65.0

Upgrade `agent-factory-crds` first, then the broker, whose `migrate` init container applies three additive migrations, then
`maku-factory`, the harness images and each developer's `maku`. `Repository.status.promotions[]` is new, with each
promotion's `decidedAt` and `demotedHash`: a status field only, but an older CRD drops what the factory writes there.

- **Promotion under repository authority.** On a repository under `classAuthority: repository`, a
  shadow policy is now promoted, and a demoted one lifted, through a one-line pull request maku opens
  and a maintainer merges unchanged
  ([Merge policies]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}})). Optionally, a
  branch ruleset on `factory/promote-*` lets only the writer App push promotion branches.
- **The merger App must not be the agents App.** Outside the demo, the factory refuses to start when
  a repository's `merge.mergerLogin` names the same App as `agentsLogin`, compared without regard to
  case: `<owner/name>: merge.mergerLogin must not be agentsLogin: "<login>" is the agents App, which
  never writes a promotion (RP3)`. Set `merge.mergerLogin` to the merger App's own bot login, or to
  `factoryLogin` when the merger signs with the factory App.
- **Promotion refusals on the central path.** When the factory re-reads a promotion request, it
  answers evidence still being read with `409 evidence_pending`, where it answered
  `503 promotion_unavailable`. A policy no longer eligible answers `409 not_eligible` with its
  `blockers`, where it also answered `503 promotion_unavailable`. A script that retried on `503`
  should read the code: retry `evidence_pending` later, and clear each blocker before promoting again.

## v0.64.1

Fixes from the reference install's live tests. No CRD change and no migration: upgrade the broker
(`charts/maku`, with its run controller), then `maku-factory`, then the harness images, then each
developer's `maku`.

- **Price cache reads.** `runController.model.gateway.prices.<alias>` now accepts `cacheRead`, in USD
  per million tokens, beside `input` and `output`; the values schema refused it before. Set it to
  the cache-read rate of the alias's `meter.prices` row. Unset, the harness prices a cache read at
  the input rate, so a cache-heavy run reaches its USD cap, and stops on `budget-run`, well before
  the meter's own count does.
- **Approval reuse binds at the gate.** With `merge.approvalReuse` set, a maintainer's approval of
  the current head is bound (`Task.status.pullRequest.approval.boundAt`) as soon as the merge gate
  reads it: while CI is red or pending, and when the reviewer asks for changes. Before, it bound
  only at the merge call, so an approval given before a CI fix run or a revision went stale
  instead of carrying. The reuse rules are unchanged. Nothing to configure.
- **The wrap-up reaches the room.** When a priced run is told to wrap up, the harness also posts a
  room note: `Harness (implementer): the agent was told to wrap up at 84% of the run's budget.` It
  reads spend after each model response, so the warning goes at the first response past 80 %. A
  reading already past the cap sends no wrap-up: the harness stops at once. Upgrade the harness
  images ([Budgets]({{< relref "/docs/operate/budgets.md" >}})).
- **`on: runlore` fires from the API.** A finding RunLore files through `POST /v1/tasks`, as an
  internal principal that lists the repository, now goes to a matching `on: runlore` routine, as one
  through `/intake/runlore` does. Both share one dedup key, so a replay through the other intake is a
  `duplicate`; `maku_factory_api_intake_total{outcome="routine"}` counts the ones a routine took. An
  enabled `on: runlore` binding that neither intake delivers to loads with a warning in the
  factory's log: list the repository in an `api.internalPrincipals`
  entry, or set `runlore.repository` to it ([Routines]({{< relref "/docs/operate/routines.md" >}})).
- **The Policies API reports the served mode.** Each class in the report reads the mode the gate
  serves. A demoted class reads `mode: shadow` with the new `reason: relaxed` and
  `unproposed: relaxed`, and gets no proposal; every class of a repository cut over to
  `classAuthority: repository` reads `source: repository`. `maku policy list` prints
  `shadow (relaxed)`, and the Web UI's class card says how to lift the demotion
  ([API]({{< relref "/docs/reference/api.md" >}})).
- **`forge_read` is a read.** The run controller lists `platform__forge_read` in the bridge's
  `MCP_READ_ONLY_TOOLS`. On a repository under hardening `mode: enforce`, an unattended room no longer
  denies a run's `forge_read`, nor the other actions of the same step. A platform that builds its
  own run pods must list it too ([Config]({{< relref "/docs/reference/config.md" >}})).
- **The divergence series leaves.** `maku_factory_policy_central_divergence` is dropped once a
  repository's file is no longer compared: it declares no class, it is cut over, or the repository
  is disowned or unlisted. `MakuFactoryPolicyDivergence` then clears without a factory restart
  ([Metrics]({{< relref "/docs/reference/metrics.md" >}})).
- **Applied pull requests trace.** On a repository that enforces `pr`, the tracer now compares a
  pull request with the **Try it** block the applier adds. On v0.64.0 every applied pull request was
  posted `untraced_write` and counted in `maku_factory_hardening_untraced_total`: confirm that such
  counts predate the upgrade before rolling back under the
  [stop rules]({{< relref "/docs/operate/factory.md#hardening-non-code-outputs" >}}).

## v0.64.0

Upgrade `agent-factory-crds` first, then the broker, then `maku-factory`, then each developer's
`maku`. No migration. `Repository`, `Task` and `AgentRun` gain fields an older CRD refuses:
`Repository.status.config.lastValid[]` and its `ConfigValid` condition, `Task.spec.routine.trigger`
and `Task`'s steering `fallback`, and `AgentRun.spec.loop.checksCommit`. A platform that defines its
own `AgentRun` (a Crossplane XRD, for one) must accept `spec.loop.checksCommit` too.

- **Routine event triggers (`on:`).** A routine binding (`Repository.spec.routines[]`) takes `on:`, beside or instead of `cron`: at most four entries,
  each exactly one of `defaultBranchRed: {checks, consecutive}` (named checks fail on 1 to 3
  consecutive distinct default-branch heads; `checks` defaults to the repository's
  `merge.verifyChecks`) or `runlore: {alerts, minConfidence}` (1 to 8 RE2 patterns on a RunLore
  finding's alert name; a matching finding goes to the routine instead of the default RunLore
  intake). A binding that is not `disabled` needs `cron`, `on:` or both. A red head the post-merge monitor
  already owns (a factory merge under verification) is skipped: the revert path handles it. The
  factory App's existing `checks: read` is all it needs. `Task.spec.routine.trigger` records what
  fired the task (`cron`, `manual`, `default_branch_red`, `runlore`), and
  `maku_factory_routine_runs_total` counts by `trigger`
  ([Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}})).
- **Steer links from coding agents.** A coding agent's steer through the humans' MCP server is
  drafted as a link: the client's URL prompt opens the room with the composer filled, and the
  person sends it. Nothing to configure; `maku_rooms_steer_links_total{outcome}` counts drafts,
  opens, sends and expiries.

- **Last valid configuration wins.** An invalid default-branch file no longer stops a repository:
  the factory keeps the newest valid revision of each file it reads (`.github/agent-factory.yaml`,
  merge policies, steering notes, upkeep prompts, `.github/agent-checks.yaml`) and records it in
  `Repository.status.config.lastValid[]`, so the fallback survives a restart. A fallback merge policy
  is evaluated in shadow only, never live. The `ConfigValid` condition names the invalid file and its
  first finding; `maku_factory_repository_config_invalid{repository, file}` and
  `maku_factory_config_fallbacks_total{file}` count it, and the `MakuFactoryConfigInvalid` alert
  warns after 30 minutes. A missing `.github/agent-factory.yaml`, or one naming another factory,
  still disowns the repository at once.
- **Approve on GitHub from the room page (opt-in).** Set `broker.human.githubApprove` with
  `clientIDFile`, `clientSecretFile` and `webURL` (`https://github.com` or a GHES host): a separate
  GitHub App's OAuth client with `pull_requests: write` only, its callback
  `<publicURL>/approve/github/callback`. It needs `human.githubLink` and an `https` `publicURL`, and is
  refused in local mode. The chart passes the block through; mount the two files yourself. The room's
  merge card then offers **Approve `<head>`**, which approves that exact head as the signed-in
  person's GitHub account. `maku_rooms_approve_flows_total{surface, outcome}` counts the flows.
- **`maku policy init`** prints a starter shadow binding (`--from docs-links|docs|deps-patch`, or
  `--name` and `--files`) and backtests it against recent pull requests; it never commits or applies
  anything. `maku policy list` and the Web UI's class card show a promotion estimate at the last 28
  days' pace, exported as `maku_factory_policy_promotion_eta_weeks`.
- **`maku resume --local <room>`** takes a room over on your machine once no run is live: it checks the
  branch out, writes the brief (and, with `--transcript`, the room's last 200 events) under
  `.git/maku/resume/<room>/`, and records the takeover in the room. `maku mcp --advanced` offers it as
  `room_resume`. Nothing to configure.

## v0.63.1

Web UI and CLI only: nothing to do beyond the image bump.

- **The room page leads with a Now band**: what the agent is doing, a liveness pulse, the live tail
  and a follow chip; the transcript reads as **Narrative** or **Activity**, with single-key
  shortcuts and skip links ([the Web UI]({{< relref "/docs/use/interfaces/web-ui.md" >}})).
- **The composer says where a message goes** (Room, Queue, Steer) and sends it once.
- **`maku doctor`** inspects a symlinked commands directory for the pre-rename `factory.md`, and
  checks OpenCode only when OpenCode is the client.

## v0.63.0

Upgrade `agent-factory-crds` first, then the broker, then `maku-factory`, then each developer's
`maku`. No migration.

### `maku mcp` no longer serves `start`, `wait`, `answer` and `cancel`

From this release the broker serves `start`, `wait`, `answer` and `cancel` on `/mcp`, and `maku mcp`
only relays them. `maku setup <client>` now registers the direct connection to the broker where it
is proven for that client, and the relay elsewhere. Upgrade in this order:

| Step | Why |
|---|---|
| 1. The broker | An older `maku mcp` keeps working against it: it still serves its own four tools, through the broker's unlisted `handoff_check`, `task_note` and `task_cancel`, which stay for one more minor release |
| 2. Each developer's `maku` | A newer `maku mcp` against an older broker answers those four tools with `broker_too_old` |
| 3. Optional: `maku setup <client>` again | Registers the broker itself for a client that can connect to it, once `human.mcp.direct.enabled` is on |

What changes for a developer on `maku mcp`:

| Before | Now |
|---|---|
| `room_checkout` and `coordination_checkout` asked in a form before files that run code | They refuse and name the terminal command (`maku checkout <room>`), which asks |
| `handoff` took the repository from the workspace | The agent passes `repository`; the skill and the prompt tell it how |
| `maku mcp` waited for `tasks/result` | The agent follows its own task |
| `maku_rooms_human_mcp_calls_total` | Still served for this release; `maku_mcp_calls_total{server="human"}` replaces it |

### Approval reuse and the `maku/config` status

Set both in a repository's `merge` block or the `Factory`'s `spec.mergeDefaults`; the CRDs must carry
them first ([config reference]({{< relref "/docs/reference/config.md" >}})). Approval reuse is off
until set. The `maku/config` status is not: `merge.configCheck` defaults to `advisory`, which posts it
on any pull request that changes a factory file with nothing set.

- **`merge.approvalReuse`** carries a maintainer's approval of head A to a descendant head B when
  every rule holds: `sameFiles: true` (A..B touches only paths base..A already changed) or a
  `ciFixPaths` match after a CI fix run (RE2, at most 32, never matching a gate path such as
  `.github/agent-factory.yaml` or `.github/workflows/ci.yml`), at most `maxLines` (1 to 400)
  changed lines, at most `maxPushes` (1 to 5) carries per approval. It requires
  `merge.approveToMerge: true`. The `Task` CRD's approval gains `reviewID`, `boundAt` and `reused`;
  `maku_factory_approval_reuses_total` counts carries.
- **`merge.configCheck: advisory | required`** posts the `maku/config` commit status, the factory's
  validation of `.github/agent-factory.yaml` and the files beside it. `advisory` (the default)
  posts only on a pull request that changes a factory file; `required` posts on every head, so a
  branch ruleset can require `maku/config`. The merger App posts it when one is connected, else the
  factory App: both need `statuses: write`, which `merge.gateStatus` already uses.
  `maku_factory_config_checks_total` counts outcomes.

### Steer now, and dollars without a price

- **Steer now.** A collaborator can steer a factory-driven run at its next step from the room
  without taking the driver token (`steer_now`, from the Web UI or a signed chat action). Nothing to
  configure; `maku_rooms_steers_total{via,outcome}` counts attempts.
- **A dollar-capped run never falls back to a token cap.** When a run's alias has no
  `runController.model.gateway.prices` row, the harness gets no cap at all and the meter enforces
  the dollar cap from `meter.prices`. Price every served alias in both places so the harness's own
  80 % wrap-up warning and stop still fire ([budgets]({{< relref "/docs/reference/budgets.md" >}})).

## v0.62.1

Upgrade `agent-factory-crds` before `maku-factory`. No migration and no value change.

- **Policy demotions survive restarts.** When a merged change relaxes a live class, the class
  drops to shadow and `Repository.status.classes[].demotedHash` keeps it there across factory
  restarts, until a later edit that tightens it lifts it. An older CRD prunes the
  field, and the demotion is then lost on restart. New gauges `maku_factory_policy_demoted` and
  `maku_factory_policy_shadow_tally`; the umbrella's rules add the alerts
  `MakuFactoryPolicyDemoted`, `MakuFactoryPolicyDivergence` and `MakuFactoryShadowDisagreement`
  ([alerts]({{< relref "/docs/reference/alerts.md" >}})).
- **One Evidence comment per pull request head.** With sandbox checks or screenshots on, the
  factory keeps one Evidence comment on the agent's pull request (check steps, durations, CI names,
  screenshot counts) and edits it as the head moves. It uses the factory App's existing
  `issues: write`; `maku_factory_pr_evidence_syncs_total` counts syncs.
- **Skills feedback.** The room summary folds which run skills were loaded; a run that loads a
  skill and changes nothing ends `no_change`; the reviewer's brief names the skills the implementer
  used. Upgrade the harness images with the factory.
- **The `maku-handoff` skill over MCP.** The broker serves the skill's files as MCP resources to a
  client that supports the skills extension, so a direct connection needs no local copy.

## v0.62.0

Upgrade `agent-factory-crds` first, then the broker, then `maku-factory`, then the gateway. No
migration.

- **Projects** are opt-in. See [Projects and the `Project` CRD](#projects-and-the-project-crd).
  Under the umbrella, `global.projects.label` (for example `maku/project`) turns on both the
  factory's `projects.label` and the broker's `human.projects.enabled`; `broker.human.projects.enabled:
  false` in `charts/maku` wins. The broker's Role gains `get`, `list` and `watch` on `projects`.
- **The `deepseek` gateway preset** (`api.deepseek.com`) and the provider aliases
  `deepseek-standard` and `deepseek-light`, public data only like Moonshot's. The `Factory` CRD's
  model enums gain both aliases: upgrade the CRDs before naming them
  ([the gateway]({{< relref "/docs/install/gateway.md" >}})).
- **The broker serves the developer loop.** `start`, `wait`, `answer` and `cancel` are served on
  `/mcp`; MCP tools answer with a Markdown block for the person and an instruction for the agent,
  refusals come from one catalogue, and rate limits return as tool results. `maku start --plan <id>`
  confirms a stored plan from a terminal.
- **Runs stop on their cap, saved.** The run-controller passes each run its binding cap and, from
  `runController.model.gateway.prices`, the optional `cacheRead` rate. The harness warns once at
  80 %, stops at the cap with its branch saved, and a retry continues from that branch; two budget
  stops advise a split. Priced runs are admitted and capped in dollars only. Upgrade the harness
  images with the run-controller.
- **The finish line.** `Task.status.pullRequest.mergePath` records how each pull request merged,
  and `vouchedHeadSHA` lets a stopped run's open pull request go to review. `maku approve <room>`
  approves the exact head and the factory merges at once. A reviewer refused by its model provider
  is held and retried instead of ending without a verdict. Upgrade the CRDs before the factory.

## v0.61.0

Upgrade `agent-factory-crds` first, then the broker (`charts/maku`), then the factory (`charts/maku-factory`) and harness images. No database migrations are added in `v0.61.0`.

### Toolchain egress for checks and `AgentRun` allow-list pattern

- **CRD schema change (`agent-factory-crds`).** `AgentRun.spec.egress.profiles[]` replaces the closed 6-value enum with a DNS-label pattern (`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`) and raises `maxItems` from 4 to 8, while `runctl` and `maku-factory` still cap `run`-kind entries at 4 and refuse any name not defined in config. `Factory.spec.egressProfiles` adds an optional map of extra platform-defined names to `run` or `install`. Upgrade `agent-factory-crds` before `maku` and `maku-factory`.
- **Install-only allow-lists.** `runController.egressProfiles` entries now accept either the existing host list (`kind: run`) or `{kind: install, hosts: [...]}`. Built-in install-only sets (`terraform`, `opentofu`, `jsdelivr`) are shipped by default. Install-only hosts are written only to `maku.ogenki.io/egress-install` (never `maku.ogenki.io/egress`) in `kubernetes` mode, and omitted in `cilium` mode with an `InstallProfilesOmitted` condition on the `AgentRun`.
- **Prefetch and skipped-check metrics.** `.github/agent-checks.yaml` accepts an optional `prefetch` list run from a detached default-branch worktree during the install phase before the install window closes. `maku-factory` exposes `maku_factory_checks_skipped_total{reason,outcome}` for closed skip reasons (`tool_missing`, `host_unreachable`, `changed_by_branch`, `undeclared`, `ci_only`).

### Sandbox checks run once per implementer head

This behaviour replaces the previous per-push and reviewer check runs outright, with no mode switch and no chart value changes.

- **Implementer runs.** The harness runs the selected steps of `.github/agent-checks.yaml` once when an implementer finishes, hands any failure back to the model once in the same pod, re-runs once if `HEAD` moves, and publishes the structured result to the room through the harness-only `room_checks` tool. Existing `.github/agent-checks.yaml` files without `paths` continue to work unchanged (every step runs).
- **Reviewer runs.** Reviewer runs no longer install the check toolchain or receive check egress. Instead, the factory quotes the implementer's head-matching sandbox check result as fenced data in the reviewer's brief and directs the reviewer to read that result and CI rather than re-running the suite.
- **Rolling upgrades.** Upgrade the broker before the harness image so `room_checks` is exposed; if a newer harness runs against an older broker, it logs the refusal and falls back to posting the one-line progress note without failing the run. If a newer factory runs with an older harness image that publishes no structured check result, the reviewer's brief states that no sandbox result was recorded and points at CI.

<span id="run-skills"></span>

### Run timings and latency objective

- **Additive `Task` CRD status fields.** `agent-factory-crds` adds three optional status fields to `tasks.maku.ogenki.io/v1alpha1`: `status.runs[].timings`, `status.stages[].seconds`, and `status.pullRequest.readyAt`. Upgrade `agent-factory-crds` before `maku-factory`; existing `Task` objects require no migration.
- **Upgrade order.** The harness posts its timings summary through the harness-only `room_timings` MCP tool on `:8090` as a run ends. An older broker that does not expose `room_timings` is logged and ignored by the harness without failing the run.

### Required stages settled at triage

A `MergePolicy` class's `requires` is now evaluated at triage against both the predicted class and
every path listed in the issue's `## Files` section. Issues naming regulated paths in `## Files`
run the scoper before implementation (and wait at the plan gate for `/factory plan approve` unless
`workflow.planGate` is `auto`).

When a `plan` or `tests` requirement is first seen on the pull request diff, the factory no longer
requeues the task backwards to run the scoper or tester retroactively: it records the stage as
unmet, narrates it in the issue and room, and the merge gate hands the pull request to a maintainer
with `required_stage_missing`. Late `review` and `judge` requirements continue to be added in place.
## v0.60.0

Upgrade the broker (`charts/maku`) before the factory (`charts/maku-factory`). The factory now pins
default-branch skills to the broker when a run starts and posts per-task evidence (including each
failing check's one-line summary and the task's pull request number). An older broker refuses those
posts: the task continues, the factory logs `task evidence: not posted`, and that task's evidence is
lost.

- **Migrations.** The broker's `migrate` init container applies six additive migrations:
  - `run_skills` (`20261212120000_run_skills.sql`): stores pinned skill metadata and text per run.
  - `skill_stops` (`20261215120000_skill_stops.sql`): stores maintainer skill stops and the immutable stop/resume log.
  - `task_evidence` (`20261220120000_task_evidence.sql`): stores failing check names and merged changed directories per task.
  - `skill_recommendations` (`20261220130000_skill_recommendations.sql`): stores dismissed recommendation cards and **Find more** passes and cards.
  - `forked_from_index` (`20261220140000_forked_from_index.sql`): builds `events_forked_from` with `CREATE INDEX CONCURRENTLY` outside a transaction for 30-day skill outcome queries.
  - `task_evidence_detail` (`20261221120000_task_evidence_detail.sql`): adds nullable `detail` and `pr` columns to `task_evidence`.
- **Skill security scan (`skillScan.enabled: true`).** Optional and off by default. Turning it on
  runs the new `ghcr.io/smana/maku-skillspector` image (pinned by digest) in isolated scan Jobs
  ([Operating run skills]({{< relref "/docs/operate/skills.md#skill-security-scan" >}})). With
  `skillScan.enabled: true`, the factory requests `statuses: write` when minting **merger App**
  tokens: grant `statuses: write` on the merger App **before** enabling `skillScan`, or every merger
  call fails. Add a branch ruleset requiring `maku/skill-scan` from the merger App on each
  repository.
- **Find more egress and gateway route.** Optional and off by default (`human.skillRecommendations`).
  **Find more** reads each repository's visibility from `api.github.com:443` through the factory App.
  In `networkPolicies.mode: cilium`, the chart opens that host automatically; in
  `networkPolicies.mode: kubernetes`, set `broker.factoryApp.publicEgress: true` (or add GitHub's
  ranges to `broker.networkPolicy.extraEgress`). In `charts/maku-gateway`, enable
  `clients.recommender` (and `clients.recommenderInternal` for non-public repositories) to expose
  `/clients/recommender/v1` (and `/clients/recommender-internal/v1`).
- **Custom `AgentRun` runtimes.** Installs using `maku-run-controller` get these changes
  automatically. Clusters running a custom `AgentRun` runtime (such as a Crossplane composition)
  must:
  - Add `platform__skill_load` to `MCP_READ_ONLY_TOOLS` so runs can load pinned skills without an
    approval prompt.
  - Map the claim annotation `agents.ogenki.io/skills-checkout: "1"` (set on skill-drafting runs at
    creation) to `AGENT_SKILLS_CHECKOUT=1` in the harness container so drafting runs keep
    `.agents/skills/` in their checkout while normal runs omit it.

## v0.59.0

From v0.58.1. Upgrade `agent-factory-crds` first, then the factory, then the broker and the Slack
App. The chat changes have their own sections, which also belong to this release:
[the chat loop's routes](#the-chat-loops-routes-and-amenders-as-prompters),
[the Slack adapter](#the-slack-adapter-socket-mode-the-brokers-thread-map-two-step-confirm) and
[the chat tables](#chat-links-and-threads-move-to-the-chat-tables).

- **The CRDs before the factory.** Three CRDs change:
  - `Room`: `spec.members[].principal` also accepts `github:<login>`, only as `role: watcher` with
    `approver: true`. The factory now lists a
    task room's maintainers, then its sponsor, as approvers when it creates the room. An older Room
    CRD refuses that room, and every new task escalates `rooms_crd_outdated`. Rooms created before
    the upgrade list no such approvers; their approvals are still decided on the room page.
  - `Routine`: the `issues` probe kind and `probeTitlePrefix`. The umbrella's catalog renders `kb-gaps` with
    both, so an older CRD refuses it.
  - `Task`: `spec.learning.withoutRecall`, fixed at creation, and `spec.source.onBehalfOf` also
    accepts `chat:<provider>:<workspace>/<user>`.

  If your GitOps pipeline validates manifests against vendored CRD copies, refresh them from
  `charts/agent-factory-crds/files/` (`maku.ogenki.io_rooms.yaml`, `maku.ogenki.io_routines.yaml`,
  `maku.ogenki.io_tasks.yaml`), or a `Routine` with `probe.kind: issues` fails validation.
- **`kb-gaps` joins the routine catalog.** `charts/agent-factory` now installs seven starter
  `Routine` objects. `kb-gaps` drafts one knowledge-base entry from the oldest open RunLore
  `knowledge-gap:` issue and, like the others, runs nothing until a `Repository` binds it under
  `spec.routines[]`. An existing, unlabelled `Routine` named `kb-gaps` fails the install until it is
  listed in `routines.catalog.exclude`. A routine with `probe.kind: issues` needs `probeAuthor` or
  `probeTitlePrefix`, and `probe.maxFindings` of 1 at most
  ([Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md#drafting-knowledge-base-entries-from-gap-issues" >}})).
- **The November learning service is removed.** It
  was never in a tagged release, so an install upgrading from v0.58.1 has nothing to remove. An
  install that ran a `main` build carrying it:
  - `helm upgrade` removes the `maku-learning` workloads. The old `learning.*` values now fail the
    render: `charts/maku` accepts only `learning.enabled`, and `charts/maku-factory` accepts no
    `learning` key.
  - A `Factory` or `Repository` with `spec.learning` is refused with
    `spec.learning was removed (ADR-0063): delete it from Factory/<name>` (or `Repository/<name>`).
  - The `learning` schema, its six roles and their DSN Secrets are left in place. Drop them as
    [Leftovers from a `main` install]({{< relref "/docs/use/learning/lessons.md#leftovers-from-a-main-install" >}})
    shows, or ignore them: nothing reads them.
- **Repository lessons are opt-in.** `learning.enabled` in `charts/maku` (`maku.learning.enabled` in
  the umbrella) defaults to `false`. The broker's migrations create the lesson tables either way.
  Turning it on needs no new role, Secret or workload
  ([Repository lessons]({{< relref "/docs/use/learning/lessons.md#enable-repository-lessons" >}})).
  **Codify** opens its `maku/codify-<class>-L-<n>` branch with the merger App when one is connected:
  if a ruleset restricts branch creation, allow it
  there.
- **`human.intake.wholePlans` defaults to on.** Confirming a multi-issue plan now files every
  issue in order, each later one waiting on the issues it depends on. Set `wholePlans: false` to
  file the first issue only, as before (multi-issue Slack plans are then refused).
- **Chat values.** `broker.chat` in `charts/maku` and `global.slack` in the umbrella replace the
  broker's `human.slack*` blocks, which still load for this release with a deprecation warning.
  In `charts/maku-slack`, `transport` defaults to `socket`, `principal` inherits
  `global.slack.principal`, and `signingSecret`, `config.signingSecretFile` and
  `networkPolicy.apiServer` are refused. `charts/maku-gateway` adds `clients.classifierInternal`, off
  by default.
- **Migrations.** The broker's migrate init container runs `chat_seam`, `chat_threads_per_room`,
  `amendment_index`, the four lesson migrations, and `tool_results_hash_index`. The last one rebuilds
  `events_tool_results` on `md5(payload->>'callId')` with `CONCURRENTLY`, outside a transaction, so
  tool call ids longer than a B-tree row no longer fail inserts.

## The chat loop's routes, and amenders as prompters

**Slack v5 upgrade order:**

1. **CRDs and platform `AgentRun` XRD.** Upgrade `agent-factory-crds` first. If you run on a custom or Crossplane `AgentRun` XRD, ensure the XRD accepts the new `agents.ogenki.io/charged-sponsor` annotation (beside `agents.ogenki.io/charged-to`) so the factory can stamp the sponsoring chat principal on linked human runs.
2. **Broker and factory.** Upgrade the factory (`maku-factory`, or the `agent-factory` umbrella) before or with the broker (the `maku` chart): `/api/chat/amends` needs the factory's `POST /v1/tasks/{task}/amends`, and the plan and split routes send a `proof` word an older factory refuses. The broker runs the `chat_seam`, `chat_threads_per_room` and `amendment_index` migrations.
3. **Slack App manifest and secrets.** Update the Slack App manifest with the new DM/App Home scopes and app-level token (`connections:write` for Socket Mode `xapp-…`, plus bot scopes `app_mentions:read`, `chat:write`, `im:history`, `im:read`, `im:write`, `channels:history`, `groups:history`, `pins:write`, `reactions:write`, `users:read`, and events `message.im`, `app_home_opened`; drop `reaction_added` and `reactions:read`), and add `app-token` to `slackSecret` (Socket Mode) or move `signing-secret` to `maku-broker` (Events API).
4. **`human.chat` and `maku-slack` together.** Switch the broker configuration from the six `human.slack*` blocks to `human.chat` and upgrade `maku-slack` in the same step (matching `transport: socket` or `transport: events`): a `human.chat` broker serves no `/api/slack/*` route (`404`). The old blocks are [gone](#old-slack-config) since.

The broker serves four more chat action routes to a chat provider:
[`/api/chat/plans`, `/splits`, `/steers` and `/amends`]({{< relref "/docs/reference/api.md#post-apichatplans-splits-steers-and-amends" >}}).
Upgrade the factory before or with the broker: `/amends` needs the factory's `POST /v1/tasks/{task}/amends`, and the plan and
split routes send a `proof` word an older factory refuses.

- **Amenders are prompters.** A human who amends a room's task is counted among the prompters of
  every run whose approval is requested afterwards, as a steerer already is through the queue, so a
  room with `approvals.fourEyes` no longer lets them decide those runs' approvals. An approval
  requested before the amendment keeps the prompters it had.
- **An amendment stands even when its mirror does not post.** The room log is authoritative: a
  `mirror: "pending"` or `"not_allowed"` answer means the issue comment is missing, never that the
  amendment was dropped.
- **One migration, an index only.** `20261130120000_amendment_index` builds `events_amendments` with
  `CREATE INDEX CONCURRENTLY`, outside a transaction: no table is locked and no grant or row-level
  security changes. On a large `events` table the chart's migrate init container takes as long as the
  index build.
- **A second plan or split decision is refused for everyone.** The factory's plan and split routes
  answer `already_decided` to a second decision of the same plan round or split, whoever sends it:
  the room page (which shows "Another approver decided first."), `maku plan`, `maku split` and chat
  alike. It used to be last-write-wins. To change a decision, comment `/factory plan` or
  `/factory split` on the issue.
- **Stop and Retry from a Slack thread are the requester's.** In a filed thread, the Stop and Retry
  confirmations (phrase or button), the plan card's buttons and every new loop act are now the
  task's requester's or filer's alone; before, anyone in the thread could draw Stop or Retry and the
  factory checked their standing. Another maintainer applies the `factory/stop` label, comments
  `/factory retry` or `/factory plan` on the issue, or uses the room page. A split decision stays
  open to anyone in the thread, and the factory decides whether they maintain the repository.
- **A channel set to `intents: on` now acts.** The App's `channels.<id>.intents: on` used to behave as
  `shadow`. With the broker's `human.chat.intents.mode` at `on`, the default once `human.chat.intents`
  is configured, a label in such a channel now answers a read at once and draws a write's
  confirmation (never the act itself). Set the channel, or the broker's mode, to `shadow` to keep the
  old behaviour.
- **DM threads ask the classifier.** A DM has no channel settings and follows the broker's mode: a
  requester's free-text reply in a DM-filed thread now goes to `intent_classify` when the broker
  serves it. Before, a DM never asked. The broker's `shadow` mode, or no `human.chat.intents`, keeps
  DMs unclassified in effect.
- **Version skew.** Upgrade the broker with the Slack App: an older App sends `intent_classify` no
  `room` and gets `invalid_arguments`, so its tier 1 falls back to the unknown line; an older broker
  serves none of the loop routes the new App's cards call.

## The Slack adapter: Socket Mode, the broker's thread map, two-step Confirm

`maku-slack` is rewired onto the chat core: it holds no signing secret, needs no Kubernetes access,
and files through the broker's chat routes. Upgrade the broker first: the adapter needs a broker with
the chat routes of the previous section and this release's (`/api/chat/tasks`, `/api/chat/threads`,
`/api/chat/verify`, `/api/chat/repos`, `/api/chat/home` and the `/api/chat/*` action routes), served
to the App's principal under `human.chat`.

- **Socket Mode is the default.** `transport` defaults to `socket`, which needs `appTokenFile`: an
  app-level token (`xapp-…`, scope `connections:write`), with Socket Mode turned on in the Slack App's
  settings. Without it the App refuses to start, naming `appTokenFile`. To keep the Events API, set
  `transport: events`.
- **`signingSecretFile` is refused.** The App refuses to start with it, naming `maku-broker`. Under the
  Events API the broker verifies every request: set `human.chat.providers.slack.transport: events` and
  its `signingSecretFile` on the broker, and remove the key from the App's config. The broker's and the
  App's `transport` must agree.
- **The thread map moves to the broker.** The ConfigMap `factory-slack-threads` is no longer read or
  written; rooms are bound in the broker's `chat_threads`. Nothing is migrated: a thread filed before
  the upgrade stops getting follow-ups (thread lines, the end line, cards); its room page still has
  everything. The ConfigMap can be deleted once those tasks have ended.
- **`namespace` is optional.** It named the ConfigMap's namespace; it is still accepted and ignored.
- **No more ✅ filing.** A reaction or a ✅ reply files nothing. Filing is the proposal author's
  two-step Confirm: the proposal's Confirm opens a Confirm card naming the exact line, and that card's
  Confirm, within `confirmTTL` (10 minutes by default), files it. A maintainer can no longer file
  someone else's proposal from Slack.
- **The manifest.** Add the `message.im` and `app_home_opened` bot events and the `im:history`,
  `im:read`, `im:write` and `pins:write` scopes, enable the App Home tab, and drop `reaction_added` and
  `reactions:read` ([the manifest]({{< relref "/docs/reference/slack.md#manifest" >}})). Reinstall the App.
- **Umbrella installs under Socket Mode** need no public `expose.slack` route: the umbrella chart omits `expose.slack` automatically when `global.slack.transport` (or `slack.transport`) is `socket` (the default), and the App serves no public listener ([`values-slack.example.yaml`](https://github.com/Smana/maku/blob/main/charts/agent-factory/values-slack.example.yaml)).
- **`slackSecret` needs `app-token` under Socket Mode.** The chart projects the Secret key by key, so
  without the key the pod stays in `ContainerCreating` (the mount fails before the App can name
  `appTokenFile`). Add it before upgrading.
- **`forge.push` cards lose their Approve and Deny buttons under Socket Mode** unless both sides allow
  unsigned decisions: the App's `allowUnsignedDecisions` and the broker's
  `human.chat.providers.slack.allowUnsignedDecisions` (`broker.chat.providers.slack.allowUnsignedDecisions` in `charts/maku`, or `global.slack.allowUnsignedDecisions` in the umbrella chart — and `slack.config.allowUnsignedDecisions` when configuring `maku-slack` directly). Leaving it `false` (default) keeps `forge.push` read-only, linking to the Room Web UI; enabling it under Socket Mode surfaces the `chat_unsigned_deputy` install banner warning.
- **Messages posted before the upgrade are dead.** A card's or a proposal's buttons and an open
  Confirm carry the previous values: a press on one is ignored or refused. Mention the App again to
  plan a new proposal; decide waits on the room page.
- **New series and alert.** `maku_slack_socket_state` and `maku_slack_coordination_bind_abandoned_total`;
  `SlackSocketDown` fires when the Socket Mode connection stays down for five minutes.

## Chat links and threads move to the chat tables

No value changes. The broker's schema migration `chat_seam` adds the provider-keyed chat tables
(`chat_links`, `chat_link_codes`, `chat_threads`, `chat_replay_fence`) and copies every row of
`slack_links` into `chat_links` as provider `slack`. From this release the broker reads and writes
links only there; `/link/slack` and `slack_link_code` keep working, on the new tables.

- **Several rooms per chat thread.** A second migration, `chat_threads_per_room`, keys
  `chat_threads` by room: a thread hosts several rooms, and each room's row adds its end line, done
  mention and coordination marker. Every existing row is kept. `GET /api/chat/threads?channel&thread`
  now answers `{"threads": [...]}`, every room of the thread, and an empty list rather than `404`.
- **The old tables and blocks.** `slack_links`, `slack_link_codes` and the `human.slack*` blocks stayed for
  one release and are [gone](#old-slack-config) since. A link code minted before the upgrade is not
  copied (a code lives 10 minutes): ask the App for a new one.
- **Config.** `human.chat` serves the link page (with `providers.slack.linkRepository`) and the link lookup
  the factory resolves `onBehalfOf` through. Quote `human.chat.intents.mode` (`"on"`): a bare `on` is
  a YAML boolean, which the broker reads back as `on`, and `off` as `off`.
- **The data class of an API filing is derived.** `POST /v1/tasks` no longer reads `dataClass`:
  every caller's task, a machine principal's included, takes the
  repository's GitHub visibility, `internal` for a private or internal repository. On a private
  repository with `spec.privateCode.acknowledged`, such filings now land `internal`: give the
  factory an internal model route (an internal tier model or gateway) before upgrading, or they
  cannot run. While the factory has not read a repository's visibility, a filing is refused
  `503 access_unverified` rather than filed public.
  Label-sourced intake (the trigger label, and schedules or routines that name no class) still
  takes `defaults.dataClass`, so on such a repository a labelled issue and an API filing can carry
  different classes; a later release aligns them.
- **Who may stop or retry.** A chat or Slack stop or retry, and the room page's retry, now accept a
  maintainer or the task's own requester where `access.start` would let them start it, with write on
  GitHub either way. Before, a stop or retry from Slack needed a maintainer.
- **Filing from a signed chat provider.** On a provider with `transport: events`, `run_create` (and
  its `handoff` form) with an `on_behalf_of` from that provider's principal is refused
  `proof_required`: the App files through `POST /api/chat/tasks`, which verifies the user's signed
  Confirm click. A Socket Mode provider, and a principal that is no chat provider's, file as before.
- **Private rooms read from chat.** While a provider's `allowPrivateRepos` is `false`, its principal
  reads a room that is not public (`task`, `inbox`, `room_tail`) as `{room, restricted: true, url}`:
  no title, repository, summary or log. Set `allowPrivateRepos: true` only where the chat platform may
  keep that text.
- **A chat filing's default ceiling.** `run_create` from a chat provider's principal without
  `max_cost` is no longer refused: it takes the DM ceiling, `min(workflow ceiling, principal
  maxCostUSD)`, from the factory's catalogue (and a plan's own ceiling when lower). Any other caller
  still must send `max_cost`.
- **Rolling back the factory.** A reservation now carries the chat sponsor beside the principal and
  the person. An older factory ignores that field, so after a rollback the sponsoring principal's
  reserved day is under-counted until the runs reserved on the new release release their
  reservations; what they spent is still settled correctly.
- **Links during the roll.** A link made on a new broker replica lives in `chat_links` only, so the
  old replicas still serving during the roll answer that user `not_linked` until the roll ends.
- **New metrics.** `maku_rooms_chat_proof_total`, `maku_rooms_chat_actions_total` and
  `maku_rooms_chat_verify_duration_seconds` ([metrics]({{< relref "/docs/reference/metrics.md" >}})).

## Projects and the `Project` CRD

Upgrade the CRD chart (`agent-factory-crds`) before `maku-factory`: it now ships an eighth CRD,
`projects.maku.ogenki.io`, and the `Factory` CRD gains `spec.projects`. If your GitOps pipeline
validates manifests against vendored CRD copies, refresh them from `charts/agent-factory-crds/files/`
(`maku.ogenki.io_projects.yaml`, `maku.ogenki.io_factories.yaml`).

Nothing changes until `projects.label` is set
([the config file]({{< relref "/docs/reference/config.md" >}})). Once it is, the factory's leader
mirrors each issue carrying that label into a
[`Project`]({{< relref "/docs/reference/project-crd.md" >}}), and refuses the trigger label on such
an issue with `project_umbrella`. The factory's Role gains `projects` (`get`, `list`, `create`,
`delete`) and `projects/status` (`get`, `update`). A factory upgraded before its CRD chart still
starts; with `projects.label` set it logs `project poll failed` every `poll.projects` until the
CRD exists.

## Upkeep routines and `schedules[]` deprecation

Upgrade the CRD chart (`agent-factory-crds`) before upgrading `maku-factory` and `maku`: this release adds the `Routine` CRD (`maku.ogenki.io/v1alpha1`), `Repository.spec.routines[]` and `Repository.status.routines[]`, `Task.spec.routine`, `Task.spec.source.kind: "routine"` (`"schedule"` stays valid for legacy entries), and `AgentRun.spec.prDraft`.

- **`schedules[]` deprecated:** existing `Repository.spec.schedules[]` entries keep running in this release and report a `Deprecated` condition (`spec.schedules is deprecated: run maku config migrate to convert schedules to Routine bindings`). Duplicate names across `schedules[]`, `routines[]`, and UI bindings are refused (`DefinedTwice`). `schedules[]` will be refused in the next minor release. Run `maku config migrate --from ...` to generate `Routine` (`routine-<name>.yaml`) and `Repository.spec.routines[]` manifests.
- **Catalog routines:** `charts/agent-factory` installs six inert starter `Routine` objects (`dead-links`, `renovate-red`, `doc-drift`, `dead-code`, `flaky-tests`, `dup-unifier`) labelled `maku.ogenki.io/catalog: "true"`. None runs until bound by a `Repository`.
- **Upkeep budgets and WIP caps:** `budgets.upkeepDailyUSD` (`system:upkeep`, defaulting to `min(10.00, 0.25 * factoryDailyUSD)`, `0` disables cron routine spend) and `caps.upkeepAwaitingHumanWIP` (defaulting to `max(1, awaitingHumanWIP / 2)`) isolate scheduled upkeep from interactive tasks.
- **Optional UI writes (`routines.uiWrite`):** defaults to `false` (YAML export only). Setting `routines.uiWrite: true` persists `/routines` configurator saves in ConfigMap `agent-factory-routine-bindings` while keeping `Repository` and `Routine` CR RBAC read-only; `maku preflight` warns `ui_write_gitops_managed` if Flux or Argo annotations exist. Export UI bindings back to GitOps with `maku config export --routines`.
- **Slack upkeep routing & `routine.paused` webhook:** `maku-slack` adds per-channel `channels.<id>.upkeep` (`repositories`, `routines`, `notify`, `digest.cron` reading `<brokerURL>/api/routines/digest`). Add `routine.paused` to the broker's `webhooks[].events` entry for `slack-app` to deliver yield-breaker alerts. See [Upkeep routines]({{< relref "/docs/concepts/factory.md#upkeep-routines" >}}) and [The Slack App]({{< relref "/docs/reference/slack.md#config" >}}).

## The `golang` profile reaches the Go vulnerability database

No value changes. A run that requests `golang` now also reaches `vuln.go.dev` (govulncheck's
database) and `storage.googleapis.com`, where `proxy.golang.org` redirects large module zips and the
go command's toolchain downloads. The egress proxy matches hosts, not paths, so that opens every
public Cloud Storage object to such a run. An install that overrides `runController.egressProfiles`
keeps its own list. Separately, `gh run view --log` and `gh api .../actions/.../logs` now exit 3 in a
run with a message: GitHub serves those logs from Azure blob storage, which no run reaches.
## `evaluation.treatmentModel`

The `Factory` and `Task` CRDs gain `evaluation.treatmentModel`, `evaluation.treatmentRoles`,
`status.profile.modelRoles` and `status.profile.modelSource`, and a run's `modelSource` may be
`treatment`: upgrade the CRDs before the factory. No value changes; the new keys are off unless set
([config reference]({{< relref "/docs/reference/config.md" >}})).

## The `model:<alias>` label pin

The `Task` CRD gains `status.profile.model`, and a run's `provenance.modelSource` may be `label`:
upgrade the CRDs (`agent-factory-crds`) before the factory. No value changes. A maintainer's
`model:<alias>` label on an issue puts its implementer and reviewer on that alias
([factory]({{< relref "/docs/concepts/factory.md" >}})).

## Run aliases and per-alias prices

No value changes. A gateway run's pod gets `MAKU_ALIASES`, the aliases its listener serves, which the
OpenCode image now lists as its models instead of a built-in list. `runController.model.gateway.prices`
(`{<alias>: {input, output}}`, USD per million tokens as strings, each a served alias) is new and
optional: it gives OpenHands its alias's rates ([the gateway]({{< relref "/docs/install/gateway.md" >}})).

## GitHub release downloads only while the toolchain installs

A run no longer reaches GitHub's release hosts once its agent is running, nor its raw and tarball hosts at all. An install that
keeps the built-in profiles needs no value change; upgrade the harness images with the run-controller.

| What | Before | Now |
|---|---|---|
| Built-in `github` profile | `github.com`, `api.github.com`, `codeload.github.com`, `objects.githubusercontent.com`, `raw.githubusercontent.com`, `release-assets.githubusercontent.com` | `github.com`, `api.github.com` |
| Release hosts (`release-assets`, `objects`) | Every run, for the whole run | A check-enabled run's install set (`runController.installEgress`): in `kubernetes` mode until the harness closes it, or `windowSeconds` (1200) after the pod's creation; in `cilium` mode for the whole run |
| `pypi`, `npm`, `crates` | Only when the run requests them | Also in a check run's install set, for pre-commit's hook environments |
| `codeload.github.com`, `raw.githubusercontent.com` | Every run | No run. The harness images read LiteLLM's model price map from its bundled copy (`LITELLM_LOCAL_MODEL_COST_MAP`), and OpenCode skips its model catalog fetch |
| Toolchain install | In the background while the agent starts | Before the agent starts. A tool whose pin changes during the run is not installed: `agent-checks` says `toolchain incomplete: <tool> (pin changed after the install phase; CI checks it)` |
| Egress proxy | Watches run pods | Also patches a run pod's `maku.ogenki.io/egress-install-closed` annotation, which the run-pod policy holds to that one change |

An install that overrides `runController.egressProfiles.github` with the old list keeps those hosts
for the whole run; the run-controller logs a warning naming them. Drop them from the override to get
the install window. A new alert, `MakuEgressInstallClosedRefusal`, fires when an agent tries a
release download after the window ([Run path alerts]({{< relref "/docs/reference/alerts.md#run-path-alerts" >}})).
## Gemini: the gemini and vertex presets

No default changes, and no value changes for an existing install. The AgentRun CRD's `model` and
`judgeModel` admit two new provider aliases, `gemini-standard` and `gemini-light` (public runs only):
upgrade the CRDs (`agent-factory-crds`) before the factory. `maku-gateway` gains two presets:

| Preset | What it needs |
|---|---|
| `gemini` | `existingSecret` with an AI Studio key, like any other provider |
| `vertex` | `projectId` and `region` (`global`, `us`, `eu` or a region), and no `existingSecret`: the proxy authenticates as its own ServiceAccount through GKE Workload Identity |

See [Gemini on Vertex AI]({{< relref "/docs/install/gateway.md#gemini-on-vertex-ai" >}}) for the binding an operator makes.

## The OpenCode image runs repository checks

No value changes. `ghcr.io/smana/maku-opencode` had no `bash`, so `agent-checks` could not run a
repository's declared checks before a push, and an OpenCode run spent its budget on workarounds.
The image now meets the same userland contract as the OpenHands image: `bash`, GNU coreutils, findutils,
grep, sed and diffutils, `make`, `xz`, `curl`, `jq`, PyYAML for the system `python3`, and `gcompat` with
`libstdc++` for glibc-linked tools such as `hugo` extended. Pin the new image's digest in
`runController.images.opencode.tag`. See
[What the runner image carries]({{< relref "/docs/use/repositories/opencode-harness.md#what-the-runner-image-carries" >}}).

## Early commands are held, refused input is answered

The `Task` CRD gains `status.held` and `status.refusals`: upgrade the CRDs (`agent-factory-crds`) before
the factory. No value changes. What a maintainer and a contributor see changes
([Commands posted early]({{< relref "/docs/concepts/factory.md#commands-posted-early-and-input-that-is-not-acted-on" >}})):

| Before | Now |
|---|---|
| A maintainer's `/factory retry`, `split` or `fix` posted before the task reached its phase was ignored for good | It is held, answered at once, and applied once when the task reaches the phase, or expires with a reply after 24 hours or when the task ends |
| A plan command posted before the plan existed was ignored without an answer | It is answered at once and not applied to the later plan; that plan's review comment names it |
| A non-maintainer's command or **Request changes** review was dropped without an answer | It is still not acted on, and answered once per person per task per hour |
| A maintainer without write access whose command was the newest was asked again on every pass | That command is answered and marked handled; an older maintainer's command can then apply |

The factory reads each running task's issue for early commands at most every 30 seconds: one more
GitHub call for a task whose phase reads no comments.

## Queued notes reach the next run of any kind

A note queued in a factory task's room was quoted only by a revision brief, once a pull request existed: a note queued before the first run, or before a retry or plan revision with no pull request, waited without being read. The task's next scoper, triager or implementer run now quotes it, whatever started that run, and consumes it ([queued notes]({{< relref "/docs/concepts/factory.md#queued-notes" >}})). The broker records each consume as `state_changed{queued_consumed}`, so the room shows which run used a note. No values change. Upgrade the broker with or before the factory: a broker without the record still consumes the notes, and the room shows the move only after a reload.

## Web New task starts are broker-confirmed

Before this release, the factory refused every web **New task** start: the factory App filed the issue and applied `factory/ready`, and the App is not a maintainer (`unauthorised_labeller`). The App's `workflow:` pin was refused too (`not_maintainer`). Now the broker records each start in the new `handoff_starts` table (migration `20261125120000_handoff_starts.sql`). The factory reads that record over `GET /v1/handoff-starts` as `system:factory`, so the factory and the broker must run the same release. The factory accepts the App's label on that one issue for the recorded human, once their linked login maintains and writes on the repository ([broker-confirmed handoff]({{< relref "/docs/concepts/security.md#authorization" >}})). That task records the human in `spec.intake`, so it behaves like other planned tasks in two ways. It offers an automatic step-up instead of applying one, because the web plan shows no step-up cost. And the ask stage takes the plan's `Done when` line as already answered (`asked_answered`) instead of asking the author. Only a maintainer gets **Start** now: anyone else is refused with `not_maintainer`, and nothing is filed, because the factory would refuse their start. A broker without a store for the records refuses **Start** with `start_unavailable`. If the broker does not serve the records to the factory (`403`, or an older broker without the route), the factory refuses the label after two minutes with `handoff_unconfirmed`. A broker that does not answer at all is waited on for up to 15 minutes, then refused the same way. No values change.

## A step-up is costed at the target workflow's budget

A step-up now costs its target workflow at the tier that workflow's `budget:` names. A list-form workflow sets `budget:` instead of `tier:`, and the step-up paths read only `tier:`. So the shipped `careful` (`budget: frontier`) was costed at the task's own tier. Under a confirmed cost (a task started from New task, `maku start` or Slack), a step-up from `standard` to `careful` therefore ran, capped at the cost confirmed for `standard`. Now that step is costed at careful's real ceiling, so a step-up above the confirmed cost does not run:

- An automatic step-up is offered instead. The task escalates and the `step-up-offered` comment names the target's ceiling and the confirmed cost.
- `/factory retry deeper`, `maku retry --deeper` and the room's **Run again deeper** answer `deeper_over_cap`.

In both cases the reply says how to confirm the higher cost: start the task again with the deeper workflow (New task, or `maku start --workflow <name>`). A task with no confirmed cost, such as one labelled on GitHub, steps up as before. Nothing in the install changes.

## Opt-in OpenCode harness

`AgentRun.spec.harness` now accepts `opencode` beside `openhands` (the default remains `openhands`). Upgrades require no values change unless you opt in: set `runController.images.opencode.tag` by digest in `charts/maku` to enable the OpenCode runner image and add `ghcr.io/smana/maku-opencode` to the run-pod admission policy. `maku_factory_task_outcomes_total`, `maku_factory_task_usd_total`, and `maku_factory_run_cost_usd` gain a bounded `harness` label (`openhands` or `opencode`, default `openhands`), and `cohort` adds `rescue` for explicit `/factory retry harness=openhands` rescues. See [Opt-in OpenCode harness]({{< relref "/docs/use/repositories/opencode-harness.md" >}}).

## Workflows as stage lists and custom roles

Each workflow in `Factory.spec.workflows` can now be written as one readable definition with `budget` (`light`, `standard`, or `frontier`) and an ordered `stages` list (`scoper`, `tester`, `implementer`, `reviewer`). The shipped `quick`, `standard`, and `careful` presets and `maku install --print` now use this list form directly, without requiring separate `templates` or `loops` rows.

Existing workflows written with `template`, `tier`, `checks`, and `loops` rows keep loading unchanged; setting `stages` alongside legacy keys (`template`, `tier`, `loop`, `checks`) on the same workflow is refused. Setting a top-level `templates` block emits a deprecation warning in this release and will be refused in the next minor; migrate custom template definitions (such as a two-role `solo`) into `workflows.<name>.stages`.

`Factory.spec.roles` accepts up to 16 custom read-only roles (`capability: read`), each pointing to a relative brief file (at most 16 KiB) under the factory's configuration directory. Custom roles execute with the `reviewer` run role (read-only GitHub token) and record their declared name in `agents.ogenki.io/persona`. The `maku-factory` chart exposes `roleBriefs` to project brief files under `/etc/agent-factory/config/roles/`.
## Independent stage switches and `scoper.planTier`

Each `loops` row now accepts independent stage keys `ask`, `plan`, and `review` beside `tests`, `search`, `judge`, and `split`. `plan: true` is equivalent to `scope: scoper` (`plan: false` to `scope: off`); setting a contradicting `plan` and `scope` on the same row is refused. `review` resolves the template for a workflow that names none (`pair` when `true`, `solo` when `false`) and is refused if it contradicts an explicit template. Existing platform rows that omit `ask`, `plan`, and `review` resolve as before (`plan` from `scope`, `review` from the template, `ask` from the scoper). The shipped presets now include a `quick` row (`review: false`) and set `ask: true` on `default`, `quick`, and `careful`. `Factory.spec.scoper.planTier` (`light`, `standard`, or `frontier`; unset is `light`) chooses the tier the scoper runs at; `maku install --print` writes `frontier`.

## A task steps up once

The shipped workflows now carry a one-step ladder (`quick` → `standard` → `careful`) via `Factory.spec.workflows.<name>.stepUp`, and each `Repository` can control step-up with `Repository.spec.workflow.stepUp` (`auto` by default, `ask` to wait with an offer, or `off`). On a verified failure (`budget-run`, `budget-task`, `stalled`, `not_met`, `review_rounds_exhausted`, `ci_red`), an unpinned task steps up at most once within its confirmed cap; pinned tasks, tasks capped below the target ceiling, confirmed plans that did not show the stepped-up figure, tasks in an arm of the workflow evaluation, and failures of a run whose role the trigger does not step escalate with an offer and its reason instead. A platform that wrote its own `standard` (or `quick`) workflow entry keeps that entry whole and gets no automatic step-up until it adds `stepUp`; existing `escalation` blocks continue to work as before.

## The six-tool MCP surface, and the names it replaced (v0.5x, six-tool surface)

A coding agent sees six tools, `handoff`, `start`, `inbox`, `task`, `wait` and `answer`, where it saw up to
nineteen. Every tool, prompt, command, key and route the six replace is removed, not deprecated: a client,
a saved prompt or a config that still names one fails as the table below says. Upgrade the broker and
the Slack App first, then `maku` (`maku setup <client>` again, which rewrites the registration, the skill
and the command), and remove the two settings named under **What to change before upgrading**, below.

**What the six tools change.**

| Change | Detail |
|---|---|
| The six tools | `handoff` (broker) plans the work, holds the plan on the broker for 24 hours under an id and asks at most one question at a time; `start` (local) re-validates the stored plan and shows the form that files the issue and starts the work; `inbox` and `task` (broker) read what waits and where one task stands; `wait` and `answer` (local) follow a task and answer its question or leave a note. They are always listed, whatever the broker's switches say; with planning off, `handoff` answers `Planning is not available here; file on GitHub.` The client never sees or edits a plan envelope. [The MCP server]({{< relref "/docs/reference/cli.md#the-mcp-server" >}}), [API]({{< relref "/docs/reference/api.md#post-mcp" >}}) |
| `human.mcp.start` | `{default, except[]}` says where `start`'s form offers "Start now": every repository the planner serves except those in `except`, and on by default when `human.intake.plan.enabled` is. It replaces `human.mcp.sessionStart`, which was an allow list and is not inverted. A release before this one honoured `sessionStart` with a warning; this one refuses it (below) |
| `--advanced` | `maku setup <client> --advanced` registers `maku mcp --advanced`, which also lists `room_tail`, `room_fork`, `room_checkout`, `coordination_checkout`, `coordination_open` and `coordination_plan`, and nothing else |
| The Slack `notify` default | A channel with no `notify` list posts four transitions: `room.task_triaged`, `room.waiting_for_human`, `room.pr_opened` and `room.ended`. `room.run_started`, `room.verdict_posted`, `room.budget_reached` and `room.approval_closed` post nothing by default, and `room.merged` and `room.reverted` edit the thread's end line in place. A channel that lists its own keys keeps them. To keep the old lines, list them: `notify: [room.task_triaged, room.run_started, room.waiting_for_human, room.pr_opened, room.verdict_posted, room.merged, room.reverted, room.budget_reached, room.ended]` ([Slack]({{< relref "/docs/reference/slack.md#config" >}})) |
| The MCP server's name | `maku`. `maku setup <client>` rewrites an existing `factory` entry in the client's config to `maku` and says so |
| The setup route | `maku configure` reads `/.well-known/maku`; the web host's skip-auth route is `^/\.well-known/maku$` (the chart sets it) |
| Stored plans | The broker keeps each plan `handoff` shows in a new `handoffs` table, bound to the caller, for 24 hours; the retention job deletes expired rows without reading them. The broker's `migrate` creates it at start ([database]({{< relref "/docs/install/database.md" >}})) |

**What is removed now.**

| Removed | Replacement |
|---|---|
| Broker tools `intake_plan`, `plan_check` | `handoff`: `{text, repository?, ...}` to begin, `{id, answer}` or `{id, acceptRest: true}` to continue. The `{plan, hash, candidate}` envelope is gone |
| Broker tool `issue_draft` | `handoff` plans and checks the issue; `start`'s form files it. `task`'s `canStart` and `canStartWhy` say whether the caller may start work on a repository |
| Broker tool `classes_list` | `start`'s form offers the workflows the repository's catalogue allows, with the default pre-filled |
| Broker tools `needs_list`, and `rooms_list` in the list your agent sees | `inbox`: what needs you, or your own tasks when nothing waits or `human.needs.enabled` is off. `maku rooms`, `maku needs` and `GET /api/rooms`, `GET /api/needs` are unchanged |
| Broker tools `room_summary`, `room_brief`, `room_changes` | `task {task, since?}`: the state, what needs you, the budget, the merge gate's decision once there is one, and the milestones since `since`, with one cursor. `maku status` and `maku changes` read it |
| Broker tool `room_queue` | `answer {task, text}` with no question open: a note for the next run, after a form |
| Relay tool `issue_file` | `start {id}` |
| Relay tool `need_answer` | `answer {task, text?}`, which also restarts the task when you may start work on the repository |
| Relay tool `room_wait` | `wait {task?, timeout?}` |
| Unlisted `handoff_check` and `task_note` | They are internal calls of `start`, `answer` and the Slack App, not a surface to depend on |
| Prompts `factory_intake`, `plan`, `status`, `resume` | The three prompts `handoff`, `task` and `inbox` |
| The `/factory` command and the `factory-handoff` skill | `/maku` and the `maku-handoff` skill. `maku setup` and `maku skill install` no longer write the old pair, and `maku doctor` no longer reads it: delete a copy an older maku wrote |
| The route `/.well-known/roomctl` (`404`) | `/.well-known/maku`. `GET /api/roomctl` stays |
| Config `human.mcp.sessionStart` | `human.mcp.start`. The broker refuses to start: `human.mcp.sessionStart was removed: use human.mcp.start` |
| The Slack `proposals:` switch | Removed: the App's config fails to load on an unknown field. A mention is always planned through `handoff` and posted as a proposal; with no planner it answers `Planning is not available here; file on GitHub.` |
| The Slack draft grammar (`@factory [repo] title`, `Should:`, `Acceptance:`, the draft reply edits and the `factory_draft` message tag) | Plain words in the mention. A reply by the author re-plans the proposal |

**What to change before upgrading.** Delete `human.mcp.sessionStart` from the broker's values (the broker refuses it even when it is empty) and `proposals:` from the Slack App's `config`. `sessionStart` was an allow list and `human.mcp.start` is not: with the planner on, "Start now" is now offered on every repository the planner serves, so list in `human.mcp.start.except` each one where the form must not offer it, or set `default: false` to offer it nowhere. Replace a saved prompt or script that calls a removed tool. The `/factory retry` and `/factory split` comments on a GitHub issue are the factory's own triggers and are unchanged.

## Merge policy safety tightening (v0.53.x)

The gate fails closed in cases that previously passed or waited on an unrelated check. Repository
rollback now has one explicit switch, `merge.autoRevert` (default `false`), and three policy defaults
change as described below:

- `links-only` reads `.md` and `.mdx` files only. It recognizes real inline and reference links, not
  footnotes or call-shaped text; refuses unchanged, empty and non-regular files; keeps the first path
  segment on user-owned Git hosts; and accepts an archive only of the old URL.
- Only a maintainer's removal of `factory/hold` re-enters the gate. Labels, base branch and reviews
  are read again immediately before the success status.
- A live policy's protected path, approval subset or red holdout stops every live candidate. Holdouts
  are read only after the diff conditions hold; an unreadable file hands off `diff_unreadable`, and a
  skipped or neutral leak scan is not green.
- A refused binding never serves above its written mode. `disabled` and a missing `MergePolicy`
  restore no old class; a refused `shadow` binding can restore only shadow.
- File bindings receive the default guardrails even when the file has no central `classes` or uses
  `classAuthority: repository`; an unset `merge.maxPerDay` inherits the guardrail's daily cap.
- A policy's cap above a guardrail is clamped to that guardrail. An explicit binding value above a
  guardrail is still refused as `GuardrailMismatch`.
- A live policy without `holdoutChecks` no longer emits the TO5 warning, and neither `docs-links` nor
  `revert` is a mandatory binding. The chart catalog now ships `docs-links`, `deps-patch` and `docs`.
- Set `merge.autoRevert: true` to keep automatic rollback; an existing live `revert` binding still
  loads, sets that switch and reports a `Deprecated` condition. Revert creation records GitHub's head,
  and the merger merges only that exact head after checks pass, without native auto-merge.

## Repository-file authority

The default merge gate needs no policy-bot integration and no repository-file rollout. The legacy
integration and stage ladder below apply only to repositories that explicitly use them.

### policy-bot, an optional integration

By default `merge.policyBot` is `false` and `merge.gateStatus` is `true`: Maku posts `maku/merge-gate`
on the pull request, branch protection requires that status, and no `.policy.yml` file is used.
Self-modification of `.github/`, `.policy.yml`, `CODEOWNERS` and every holdout check's workflow is
blocked directly by the gate (`gate_path` and the guardrail `protectedFiles`).

When a repository opts in with `merge.policyBot: true` and `merge.policyBotLogin`, policy-bot reads
`.policy.yml` from the base branch and posts `policy-bot: main`. The gate then requires that status
in its fixed base: `success` lets the policy rows run; `error` is `gate_path`; anything else is
`policy_pending`; a missing status or one from another login is `policy_absent`. Maku neither reads
nor writes `.policy.yml`: under `merge.policyBot: true`, each policy that should arm needs a
hand-written `low-risk:` rule in `.policy.yml` approving only pull requests within that policy's
paths and sizes and excluding `.github/` and `.policy.yml`:

```yaml
policy:
  approval:
    - or:
        - human-authored
        - "low-risk: docs-small"
approval_rules:
  - name: "low-risk: docs-small"
    if:
      has_author_in: {users: ["ogenki-agents[bot]"]}
      only_has_contributors_in: {users: ["ogenki-agents[bot]"]}
      from_branch: {pattern: '^agent/[a-z2-7]{8}$'}
      only_changed_files: {paths: ['^docs/.+\.md$']}
      no_changed_files: {paths: ['^\.policy\.yml$', '^\.github/', '^CODEOWNERS$']}
      file_not_added: {paths: ['.*']}
      file_not_deleted: {paths: ['.*']}
      modified_lines: {total: "< 41"}
```

Land `.policy.yml` and `.github/agent-factory.yaml` in one human-merged pull request so policy-bot
evaluates the rule from the merge on.

## Rollout stages

![Rollout stages. read, observe fence file, compare; simulate, maku policy diff | simulate + dual=; manage (default), repository authority, grants, promotion UI](/images/diagrams/docs-operate-upgrading-rollout-stages.svg)

`policyManagement.stage` controls how far repository-file management, simulation and the settings UI
are enabled (`manage` when omitted):

| `stage` | Needs | Does | Merge authority | Exit / verification |
|---|---|---|---|---|
| `read` | — | Each fence read parses, validates and resolves `.github/agent-factory.yaml` and compares it with the central policies | Central | `maku_factory_policy_central_divergence == 0` and no `maku_factory_policy_load_errors_total` series |
| `simulate` | — | Everything in `read`, plus `maku policy diff`, `maku policy simulate`, and live dual evaluation (`policy=` and `dual=` on every decision record) | Central | Simulator matches conformance fixtures; a week with no `agreement="unexplained"` |
| `manage` | Broker `factoryURL` when set explicitly on the broker; `human.approvalMemory: true` for saved grants | Everything in `simulate`, plus `classAuthority: repository` where a `Repository` sets it, approval-memory lookups, `/v1/policy/evidence` and `/v1/policy/repositories` on the factory, and `/policies*` (formerly `/settings/*`) and promotions on the broker | Central unless a `Repository` sets `classAuthority: repository` | Promotion pull requests and grant lifecycle verified |

The broker reads its own `policyManagement` block (`stage` and `operators`) with the same validation
rules (`internal/config/config.go`). A config breaking a rule below fails the rollout:

| Rule | Message |
|---|---|
| `stage` is `read`, `simulate` or `manage` | `policyManagement.stage "…" is one of read, simulate, manage` |
| The six legacy switches were removed | Refused at config load and CRD admission ([upgrading]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}})) |
| `classAuthority: repository` needs `stage: manage` | `classAuthority repository needs policyManagement.stage manage` |
| A cut-over entry declares no central `classes` or `mergePolicies` | `classAuthority repository: classes are declared centrally too, two authoritative sources (MP15): remove them` |
| Broker `stage: manage`, set explicitly, needs `factoryURL` | `policyManagement.stage manage needs factoryURL: …`. Left unset, a broker without `factoryURL` starts and serves no Policies page |


## Merge policy usability and GitOps

Recent decisions are available through `maku policy list` and `maku policy explain` and the matching
broker API. `maku policy pause --repository owner/name --reason "incident freeze"` prints the
`merge.paused` edit, or opens it as a GitOps pull request when `Factory.spec.gitops` is set; `resume`
removes it. GitOps changes are always pull requests and Maku never merges them.

`Repository` status adds `servedMode` beside the written mode, a `Ready` condition that is false on a
refused generation or binding, and a `Paused` condition carrying the operator's reason. `kubectl get`
now prints `POLICIES`, `LIVE` and `BINDINGSVALID`; `MergePolicy` adds `Description`.
`maku_factory_policy_considered_total{repository,policy,reason}` counts every refused candidate and
backs the automatic-merge and waiting panels. A refused binding alerts after 15 minutes, a paused
repository after 24 hours.

## Merge policies removals

This release removes every field and mode v0.50.0 deprecated. Unknown
fields on a `MergePolicy`, `Repository` or `Factory` are rejected by the CRD schema, and the config
file refuses removed keys with a message pointing here. See [merge policies]({{< relref "/docs/reference/merge-policies.md#start-here" >}})
for the zero-binding catalog setup and [worked examples]({{< relref "/docs/reference/merge-policies.md#worked-examples" >}}):

| Removed field or value | Replacement |
|---|---|
| `MergePolicy.spec.harness`, `classes.<name>.harness` | `Repository.spec.workflow.default` (`workflow.default` on the repository) |
| `MergePolicy.spec.harnessAllowed`, `classes.<name>.harnessAllowed` | nothing: every workflow the `Factory` defines may be pinned |
| `MergePolicy.spec.escalation`, `classes.<name>.escalation` | `Factory.spec.workflows.<workflow>.escalation` |
| `MergePolicy.spec.testFirst`, `classes.<name>.testFirst` | `Repository.spec.workflow.testFirst` (needs `merge.contractCheck`) |
| `MergePolicy.spec.checks`, `classes.<name>.checks` | `Factory.spec.workflows.<workflow>.checks` |
| `MergePolicy.spec.requires` | nothing: incomplete bindings are refused by the bound and parameter rules |
| `MergePolicy.spec.live`, `MergePolicy.spec.shadow` | `mode: live` or `mode: shadow` on each `Repository.spec.mergePolicies` binding |
| `MergePolicy` named `review`, or a binding named `review` | nothing: `no_policy_matched` sends unmatched pull requests to a human |
| `mode: "off"` on a `mergePolicies` binding | delete the binding, or set `mode: disabled` for a catalog policy (`docs-links`, `deps-patch`, `docs`) |
| `Schedule.class` without an `oracle.probe` policy | `Schedule.workflow` (`workflow` on the schedule) |
| `merge.autoMergesPerDay`, `mergeDefaults.autoMergesPerDay` | `merge.maxPerDay`, `mergeDefaults.maxPerDay` |
| `mergeGuardrails.minPromotionEvidence` | `evidence` (`low` or `standard`) on each `MergePolicy` |
| `policyManagement.{read,simulation,dualEvaluation,repositoryAuthority,approvalMemory,promotion}` | `policyManagement.stage` (`read`, `simulate` or `manage`) |

`maku config migrate` rewrites every removed field above into its new home when converting a legacy
config file into `Factory`, `Repository` and `MergePolicy` manifests. Shadow evidence recorded under
earlier label-chosen decisions (`class=<name>` in the merge gate's marker) carries over unchanged to
diff-chosen decisions for the same policy name.

## The gate picks the policy from the diff (v0.52.0)

Breaking: the merge gate no longer decides on the task's class. It judges the pull request's diff
against every policy the repository evaluates, its catalog policies included, and merges under the
strictest `live` one that holds ([selection]({{< relref "/docs/reference/merge-policies.md#selection-from-the-diff" >}})).

| Change | Before | Now | What to do |
|---|---|---|---|
| Which policy decides | the class fixed at intake (a `class:` label, a schedule, the plan; else `review`) | the strictest `live` policy whose every condition holds on the diff; a task with findings (a schedule's probe) or an adopted pull request keeps its one class | none: `workflow:<name>` picks the workflow, never the merge policy |
| A diff no policy admits | `class_unarmed`, or `class_mismatch` against the label | `no_policy_matched`, with each policy's refusal in the record's `considered=` | Alerts or dashboards on `class_unarmed` read `no_policy_matched` |
| A policy with no `diffShape` and no `oracle` | merged on its conditions | holds only on a reviewer's approve: a workflow without a reviewer (`quick`) leaves it `reviewer_verdict_missing` | Run with a reviewer (`standard` or `careful`), or give the policy a shape |
| Shadow evidence | one record, the class's | one record line per shadow policy that holds, beside the decision's | `maku policy explain owner/name <policy>` counts each class's own line |
| A capped or paused strictest policy | — | the pull request goes to a human: a looser policy never takes over | none |
| The decision's wording | "merged by the merger App: the class's conditions held" | "Merged automatically by policy `<name>`", or "Waits for a human: `<reason>`" | none |
| Conformance fixtures | version 1 | version 2: a fixture decided under the class it names reads differently | Rewrite fixtures you keep outside Maku |

A saved approval grant still binds to the task's class's resolved hash: a pull request the diff
assigns to another policy finds no grant and asks for an approval (`approval_required`).
## Workflows name what runs

Shipped in v0.52.0 with the merge gate that reads the diff: the class no longer
chooses what runs on a task. A task's workflow is the first of a maintainer's `workflow:<name>`
label (or the choice at confirmation), the task's source (a `Schedule`'s `workflow`, `quick` when
it names none; `quick` for a revert and an oracle finding; `none` for an adopted pull request), and
the `Repository`'s `workflow.default`, `standard` when unset. A maintainer may pin any workflow on any
class, `quick` included: a pull request no reviewer read waits for a human unless a shape or an
oracle checks its diff.

Everything v0.51.0 warned about is refused, each error naming this section:

| Old key or label | Write instead | Refused from |
|---|---|---|
| `harnessProfiles` (a `Factory`, the file) | `workflows`, the same map | v0.52.0 |
| `templates.trio` | `pair` | v0.52.0 |
| `triage.classifierURL` (the values file) | nothing: remove the key | v0.52.0 |
| `defaults.template`, `defaults.tier` | nothing: a workflow names its template and its tier | v0.52.0 |
| a `loops` row named neither `default` nor a workflow (`loops.docs`) | a row named after a workflow; set that workflow's `loop` to share one | v0.52.0 |
| `workflows.<name>.testFirst` | the `Repository`'s `workflow.testFirst`: the tester runs in `careful` | v0.52.0 |
| `human.intake.plan.classes` (the broker) | `factoryURL`: the factory's catalog names the classes and workflows | v0.52.0 |
| the `profile:<name>` label | `workflow:<name>`; a `profile:` or `class:` label is read by nothing and told once on its issue | v0.52.0 |
| the `class:<name>` label | nothing: the gate reads the diff | v0.52.0 |

Where a `MergePolicy`'s workflow fields moved (now refused; see [merge policies removals](#merge-policies-removals)):

| Field on `MergePolicy` | Lands on |
|---|---|
| `harness` | the `Repository`'s `workflow.default` (one per repository) |
| `harnessAllowed` | nothing: every workflow the `Factory` defines may be pinned |
| `escalation` | `Factory.spec.workflows.<name>.escalation`, on the workflow a task steps from |
| `testFirst` | the `Repository`'s `workflow.testFirst` (needs `merge.contractCheck`) |
| `checks` | `Factory.spec.workflows.<name>.checks` |

`maku config migrate` rewrites `harnessProfiles` as `workflows`, `trio` as `pair`, and drops
`templates.trio`, `triage.classifierURL`, `defaults.template`, `defaults.tier` and a workflow's
`testFirst`; a `loops` row named after a class has no mechanical home and is refused. The pin
refusals `class_no_profiles`, `class_profile_fixed`, `profile_not_allowed` and `profile_internal`
are gone; a task triaged before this release keeps the code it recorded. The status source `floor`
is now `repository`.

## Workflows: old names warn (v0.51.0)

This release is additive: every config and manifest the previous one accepts still loads. What the
next minor refuses loads with a warning in the factory's log (`config warning`, ending
`refused from the next minor`), and the `Factory`'s `Deprecated` condition lists its path.

| Setting or label | Why it goes | What to write instead |
|---|---|---|
| `templates.trio` | the same roles as `pair` since the tester left it | name `pair` |
| `triage.classifierURL` (the values file) | the task classifier was never deployed; the scoper replaced it | remove the key |
| `defaults.template`, `defaults.tier` | a workflow names its template and its tier | remove the keys |
| `harnessProfiles` | renamed | `workflows`, the same map |
| a `loops` row named neither `default` nor a workflow (`loops.docs`) | a row is named by the workflow whose loop it is | rename the row after a workflow and set that workflow's `loop` |
| `human.intake.plan.classes` (the broker) | the factory's catalog names the workflows | set `factoryURL` and remove the table |
| the `profile:<name>` label | renamed | `workflow:<name>`; a task pinned through `profile:` is told once on its issue |

Two synonyms are read from this release: `workflows` is `harnessProfiles` (a `Factory` or a file
that sets both is refused: `workflows and harnessProfiles: set one`), and a `workflow:<name>` label
is the same pin as `profile:<name>` (a `profile:` and a `workflow:` label naming different workflows
conflict, `profile_conflict`). `maku mcp` now labels a pinned plan `workflow:<name>`.

A broker whose planner is on no longer needs `human.intake.plan.classes` or
`human.intake.plan.repositories` when it sets `factoryURL`: the plan's classes and candidate
repositories come from the factory's catalog (`GET /v1/catalogue`, serving public repositories and
acknowledged private ones). Leaving `human.intake.plan.repositories` set narrows the factory's list,
and any entry the factory does not serve logs a warning naming it; remove the key when every
repository the factory serves should be eligible.

## Merge policies: bounds, guardrail defaults and evidence levels (v0.50.0)

Four changes reach a bound class, a `Repository`'s or a repository file's. A class the config file
declares under `classes` is held to the bound rule only.

| Change | Before | Now | What to do |
|---|---|---|---|
| The bound rule | only a `live` class without policy-bot needed `allowedFiles` | every `live` or `shadow` class, resolved with its binding, needs `allowedFiles` or a `diffShape` (`docs-links` and `revert` have theirs built in); otherwise its binding is `Unbounded` and its class is not served | Give the policy or the binding `allowedFiles`, or bind it `disabled` |
| Guardrail defaults | an unset `mergeGuardrails` capped nothing | `protectedFiles` always starts with `^\.github/`, `^\.policy\.yml$`, `^CODEOWNERS$`; an unset `maxPatchFiles`, `maxModifiedLines` or `maxPerDay` is 10, 300 or 5 | A policy or binding above one of these is `GuardrailMismatch` and names the cap (`maxModifiedLines 400 is over the guardrail's 300`): lower it, or set that guardrail on the `Factory` |
| `evidence` on a policy | 20 clean decisions, or `mergeGuardrails.minPromotionEvidence` when higher | `evidence: low` is 5 (a policy with a `diffShape` or an `oracle`), `standard`, the default, 20; `minPromotionEvidence` is ignored | Set `evidence: low` where a shape or an oracle checks the diff |
| A binding's `allowedFiles` over a policy's | `ParameterTwice` | it narrows the policy's: a path must match both | none |

A binding's mode may now be `disabled`; `"off"` still reads as `disabled`. `maku config migrate`
compares the classes under the default guardrails, so a config-file class within them migrates
unchanged, and one above them is a `changed:` line.

## The merge policy catalog (v0.50.0)

The `agent-factory` chart now renders four `MergePolicy` objects with the factory, labelled
`maku.ogenki.io/catalog: "true"`: `docs-links`, `revert`, `deps-patch` and `docs`
([the catalog]({{< relref "/docs/reference/merge-policies.md#the-catalog" >}})). Every `Repository` evaluates each one it does not bind,
in `shadow`: it records would-merge decisions and merges nothing. A repository the config file serves
is unchanged.

| Change | Before | Now | What to do |
|---|---|---|---|
| `mergePolicies.catalog.enabled` | no catalog | `true`: four `MergePolicy` objects in the release's namespace | `false` to render none |
| An existing `MergePolicy` of a catalog name, without the label | yours | the install fails before any apply: `MergePolicy docs exists and is not the catalog's: add it to mergePolicies.catalog.exclude` | List the ones you keep in `mergePolicies.catalog.exclude`, or delete yours in the change that upgrades. Under Argo CD, which renders without `lookup`, the check never runs: exclude them first |
| A `Repository` that binds no catalog policy | not evaluated | `shadow` | Bind it `mode: disabled` to switch it off for that repository |
| `deps-patch` in `shadow` | — | adopts Renovate's patch pull requests (`renovate[bot]`, `renovate/` branches) as tasks, to decide them in shadow | Bind it `disabled` where Renovate's pull requests must stay untouched |
| The promotion drill | a `factory/drill` revert of one of the class's own pull requests | one merged `factory/drill` revert in the repository clears `no_drill` for every class | none |

## The shared ClusterRoles in the CRD chart (v0.48.0)

Several installs can share a cluster. The roles every install shares move from the factory
chart to `agent-factory-crds`, under the same names, so whatever binds them keeps working:
`maku-factory-admin`, `maku-mergepolicy-editor` and `maku-viewer` (aggregated into `admin`, `edit` and
`view`) and `agent-factory-flux-reader`. Each is kept on uninstall, as the CRDs are. The umbrella
renders none of them (`maku-factory.clusterRoles: false`), and the factory's Flux binding is now the
install's, `agent-factory-<namespace>-flux-reader`.

| New key | Default | What it does |
|---|---|---|
| `agent-factory-crds`: `clusterRoles` | `true` | renders the four shared ClusterRoles |
| `maku-factory.clusterRoles` | `true` in the factory chart, `false` under the umbrella | renders them from the factory chart, for an install of that chart alone |

**An umbrella install hands the roles to `agent-factory-crds` before upgrading,** as it did the CRDs
([adopting the CRDs](#adopting-the-crds)). Without it, Helm refuses the CRD chart's upgrade, since the
roles belong to the umbrella's release. `helm.sh/resource-policy: keep` then stops the umbrella's
upgrade from deleting what it no longer renders:

```bash
roles="maku-factory-admin maku-mergepolicy-editor maku-viewer agent-factory-flux-reader"
kubectl get clusterrole $roles --ignore-not-found -o name | xargs -r -I{} sh -c '
  kubectl label {} app.kubernetes.io/managed-by=Helm --overwrite
  kubectl annotate {} meta.helm.sh/release-name=af-crds meta.helm.sh/release-namespace=maku helm.sh/resource-policy=keep --overwrite'
helm upgrade af-crds oci://ghcr.io/smana/charts/agent-factory-crds --version <version> -n maku
helm upgrade af oci://ghcr.io/smana/charts/agent-factory --version <version> -n maku -f values.yaml
```

Use your CRD release's name and namespace. Each role keeps its UID, and `task chart:adopt-roles:k3d`
proves the sequence from the previous chart. `task demo` runs it for you.

**An install of the `maku-factory` chart alone changes nothing:** `clusterRoles` stays `true` there.
When it moves under the umbrella ([adopting the umbrella](#adopting-the-umbrella-from-maku-factory)),
run the same commands first: they hand the roles from the factory's release to the CRD chart's.

## The demo's model gateway (v0.48.0)

`values-demo.yaml` now runs the demo through the model gateway, as production does:
`maku.runController.model.mode: gateway`, `agentgateway.enabled` and `maku-gateway.enabled`, the
runs' `gatewayIdentity`. `values-demo-gateway.yaml`, which layered these before, is deleted. A demo
install now:

- applies Gateway API's CRDs (v1.2 or later) and agentgateway's (`kubectl apply --server-side -f
  config/agentgateway`) before the umbrella;
- sets `maku-gateway.identity.issuer` (the cluster's ServiceAccount issuer), the provider's host
  (`maku-gateway.providers.demo.host`, with `port`, `path` and `tls`) and each alias's `model`, and
  only `demo.model.apiKey`: `demo.model.baseURL`, `name` and `judgeName` are refused in gateway mode;
- on k3s (k3d), starts the apiserver with `--kube-apiserver-arg=anonymous-auth=true`: the gateway's
  controller reads its JWKS anonymously. kind and kubeadm leave it on.

`task demo` does all three, and `values-mine.example.yaml` shows the values. agentgateway's controller
and the gateway's proxy each request 128 MiB (limits 512 MiB and 1 GiB) on the laptop. To keep the provider key in the sandbox instead, set
`maku.runController.model.mode: secret` with `maku-gateway.enabled: false`, `agentgateway.enabled: false`
and `maku-factory.config.runs.gatewayIdentity: false`: still demo-only (`maku.demoValues`).

`maku install --print` writes a production install's files ([maku]({{< relref "/docs/use/interfaces/cli.md" >}})): values, Secrets, the
factory objects, the merge gate's ruleset and the GitOps files, and it applies nothing.

## From the demo to production

From v0.47.0 the chart renders production, and since v0.49.0 its defaults are
production: there is no `profile` to set. Start from
[`values-production.example.yaml`](https://github.com/Smana/maku/blob/main/charts/agent-factory/values-production.example.yaml), never from
`values-demo.yaml`: its `demoValues` admits the demo-only values and skips the seams. Without it, the
render checks the seams of each enabled component and fails once, with every missing seam on its own
line, its key and its doc:

```text
Error: execution error at (agent-factory/templates/gate/renders/before/subcharts.yaml:5:4): 9 missing or refused seams (docs/upgrading.md#from-the-demo-to-production; the demo is -f values-demo.yaml):
  - maku.broker.image.tag: <version>@sha256:<digest>, never a bare tag (got ""; docs/security.md#supply-chain)
  - maku.broker.human.issuer: the OIDC issuer humans sign in at (docs/identity.md#the-keys)
  ...
```

| Component | Its seams | Refused |
|---|---|---|
| The release | none | `postgres.enabled` |
| `maku` | the four images by digest; `broker.human.mode: oidc` with an `issuer`; `broker.runIssuer.issuer`, or `runIssuer.mode: tokenreview`; `broker.database.brokerSecret` ([The database]({{< relref "/docs/install/database.md" >}})); an https `broker.publicURL`; `sandbox.runtimeClassName`; with `maku-factory`, `maku-factory.runTokens.perRun` | `maku.demoValues`, `runController.model.mode: secret`, `runController.gitSecret`, `sandbox.unsafeAllowRunc` and `runController.allowUnsandboxed` (the demo and kind only) |
| `maku-factory` | its image by digest; the factory App's Secret (`apps.factory.existingSecret`); the agents App's (`apps.agents.existingSecret`) with `runTokens: {enabled: true, perRun: true}`; with `maku`, `config.api.humanIssuer`, which must agree with the broker's identity ([Identity]({{< relref "/docs/install/identity.md" >}})) | `demo`, `config.demo` |
| `slack` | the agreements of [`values-slack.example.yaml`](https://github.com/Smana/maku/blob/main/charts/agent-factory/values-slack.example.yaml) and its three Secrets by name | |
| `webProxy` | `existingSecret`, and the broker's identity it derives its arguments from ([Exposure]({{< relref "/docs/install/exposure.md" >}})) | |
| `expose` | each surface's hosts, and its parentRefs or IngressClass; the gateway's pods in the release's policy mode | |

`maku.networkPolicies.mode: none` and `maku.broker.factoryInsecure` stay allowed in production: the
web UI shows them on its unsafe-settings banner. The chart renders none of the demo's own objects: no
Postgres, no generated TLS (bring `room-broker-tls` and `room-broker-ca`, or set
`maku.broker.tls.issuerRef` for cert-manager, and the factory's `openbao-ca`), no `agent-model` or
`agent-factory-github` Secret ([Install Secrets]({{< relref "/docs/install/install-secrets.md" >}})).

`task chart:production:k3d` installs this path on a throwaway k3d cluster: a test-only RuntimeClass
`gvisor` on runc, a Postgres outside the chart, the generic OIDC stub as the issuer, the web through
agentgateway, and the monitoring objects. A cluster that runs no sandbox runtime has no production
render: `sandbox.unsafeAllowRunc` is for the demo and kind only.

### Adopting the umbrella from `maku-factory`

An install that runs the `maku-factory` chart alone adopts the umbrella one component at a time.
`maku.enabled: false` with `maku-factory.enabled: true` is a valid production render, so the factory
moves first, under the same release name:

1. Install [`agent-factory-crds`](https://github.com/Smana/maku/blob/main/charts/agent-factory-crds/README.md) and adopt the CRDs
   ([Adopting the CRDs](#adopting-the-crds)).
2. Nest your `maku-factory` values under `maku-factory:` (Flux's `valuesFrom` cannot prefix a whole
   file: re-nest the file itself), and upgrade the release to the umbrella:

   ```bash
   helm upgrade agent-factory oci://ghcr.io/smana/charts/agent-factory --version <version> -n agent-system \
     --set maku-factory.enabled=true -f factory-values.yaml
   ```

   The factory's Deployment, Service and ConfigMap keep their names, so Helm upgrades them in place:
   the Deployment keeps its UID, and the Tasks are untouched. `helm history` shows an upgrade, not an
   install.
3. Then turn `maku.enabled` on with the broker's values, and the rest (`expose`, `webProxy`, `slack`,
   `monitoring`) each in its own upgrade.

## The Slack App's subchart, the broker's parity keys, the factory's default-deny (v0.48.0)

New keys, all off by default, so a release that sets none of them renders as before:

| New key | Default | What it does |
|---|---|---|
| `slack` (the `maku-slack` subchart) | `enabled: false` | the Slack App ([Slack App, Install]({{< relref "/docs/reference/slack.md#install" >}})). Its values must agree with `maku.broker.webhooks` and both `sponsored` lists (`values-slack.example.yaml`) |
| `maku.broker.webhooks`, `suspend`, `policyManagement`, `coordination` | unset | the broker's own blocks, verbatim. A webhook may name its key's Secret (`existingSecret`, `key`) and its peers (`networkPolicy.to`) |
| `networkPolicies.factory` | `enabled: false` | the factory's default-deny, in maku's mode |

**`slack.enabled: true` now installs the App.** Before this release, `slack.enabled: true` only added
the `maku-slack` alert group, for an App installed outside the chart. It now renders the App and checks
its agreements, so an install that kept its own App either moves it to the subchart, or turns
`slack.enabled` off, and loses that alert group and the `expose.slack` route with it.

## The runs namespace's default-deny, optional (v0.48.0)

`networkPolicies.runsNamespaceDefaultDeny` (default `true`: the render is unchanged) controls the
runs namespace's `default-deny` policy, in mode `cilium` or `kubernetes`. An install whose platform
owns the runs namespace's default-deny sets it to `false`, and the chart renders none, so the two no
longer conflict. The platform's policy must then deny both directions, as the chart's does: each run's
own policy adds only its allowances on top of it.

## The clean-up (v0.48.0)

v0.48.0 through v0.50.0 delete the paths v0.46.0 and v0.47.0 kept for older installs and flip the defaults they left at
their old values. Each change below is breaking: a removed or flipped value is refused by the schema
or by a render `fail` that names its replacement, never silently ignored.

This section is the migration note from any v0.4x release to the v4.0 candidate. Each path this clean-up
removes or flips is one row below: what replaces it, the release that ships the change, and the
subsection with the details. Rows 1 to 3, 11 to 13, 19 and 21 to 23 shipped in v0.48.0; the others
ship in the release after it, except row 14, which ships in the release after v0.49.0.

![The clean-up (v0.48.0). v0.47.0 or older; v0.48.0, rows 1–3, 11–13, 19, 21–23; the next v0.4x, rows 4–10, 15–18, 20; after v0.49.0, row 14; the v4.0 candidate](/images/diagrams/docs-operate-upgrading-the-clean-up-v0-48-0.svg)

| # | Removed or flipped | Instead | Release | Details |
|---|---|---|---|---|
| 1 | `networkPolicies.enabled` (`maku`) | `networkPolicies.mode`, default `kubernetes` | v0.48.0 | [the run path's old keys](#the-run-paths-old-keys) |
| 2 | `runController.runtimeClassName`, `runController.allowUnsandboxed` (`maku`) | `sandbox.runtimeClassName`, default `gvisor`; `sandbox.unsafeAllowRunc` | v0.48.0 | [the run path's old keys](#the-run-paths-old-keys) |
| 3 | The factory's `spec.queueName` on AgentRuns (Kueue) | `runsQuota`, the factory's slots and budgets | v0.48.0 | [the run path's old keys](#the-run-paths-old-keys) |
| 4 | The `cloud.ogenki.io` run kind (`runs.group`) | `maku.ogenki.io`, now also the binaries' default | after v0.48.0 | [the XR run kind and octo-sts](#the-xr-run-kind-and-octo-sts) |
| 5 | octo-sts: `hardening.publisher.octoSTS`, `hardening.publisher.audience`, `networkPolicies.factory.octoSTS`, the harness's `STS_URL`, readiness's policy files | the per-run minter, `hardening.publisher.minter` | after v0.48.0 | [the XR run kind and octo-sts](#the-xr-run-kind-and-octo-sts) |
| 6 | Readiness's fix text naming the XR and octo-sts | per-run tokens | after v0.48.0 | [the XR run kind and octo-sts](#the-xr-run-kind-and-octo-sts) |
| 7 | `loops.<class>.models` and `split` without `runs.gatewayIdentity` | `runs.gatewayIdentity: true` | after v0.48.0 | [the XR run kind and octo-sts](#the-xr-run-kind-and-octo-sts) |
| 8 | The shared git token: `runController.gitTokens`, `gitReadSecret`, `unsafeSharedGitToken` (`maku`) | per-run tokens, the only mode; a laptop's PAT is `runController.gitSecret` with `demoValues` | after v0.48.0 | [the shared git token](#the-shared-git-token) |
| 9 | `githubSecret`, `mergerSecret`, `runTokens.appSecret` (`maku-factory`); `runTokens.appIDFile`, `privateKeyFile` (factory config) | `apps.factory`, `apps.merger`, `apps.agents` | after v0.48.0 | [the old App keys](#the-old-app-keys) |
| 10 | The merge defaults `gateStatus: false`, `policyBot: true`, `apps.merger.mode: separate` | `gateStatus: true`, `policyBot: false`, `apps.merger.mode: factory` | after v0.48.0 | [the merge defaults](#the-merge-defaults) |
| 11 | `model.mode: secret` as the default (`maku`) | `model.mode: gateway`; `secret` is demo-only | v0.48.0 | [the gateway is the model path](#the-gateway-is-the-model-path) |
| 12 | The Envoy AI gateway's `meter.logsURL` in the docs | `meter.throttle.promQuery` | v0.48.0 | [runs through the model gateway](#runs-through-the-model-gateway-v0460) |
| 13 | `values-demo-gateway.yaml` | `values-demo.yaml` | v0.48.0 | [the demo's model gateway](#the-demos-model-gateway-v0480) |
| 14 | The ZITADEL reader: `human.access.readerFile`, `api.access.readerFile`, `zitadelReaderSecret` (`maku-factory`) | the GitHub account link: `human.githubLink`, `api.access.links: broker` | after v0.49.0 | [the ZITADEL reader](#the-zitadel-reader) |
| 15 | `profile` (umbrella) | `demoValues: true`, which `values-demo.yaml` sets | after v0.48.0 | [the chart contract](#the-chart-contract) |
| 16 | `networkPolicies.plain` (umbrella) | each component's own default-deny policies | after v0.48.0 | [the chart contract](#the-chart-contract) |
| 17 | The `crds/` of `maku` and `maku-factory` | `agent-factory-crds` alone | after v0.48.0 | [the chart contract](#the-chart-contract) |
| 18 | `preflight.enabled: false` | default `true` | after v0.48.0 | [the chart contract](#the-chart-contract) |
| 19 | The private-code warning | a refusal without `spec.privateCode.acknowledged` | v0.48.0 | [private code is refused](#private-code-is-refused-without-its-acknowledgement) |
| 20 | Serving on a ledger the broker cannot read | a refusal at start | after v0.48.0 | [an unreadable ledger is refused](#an-unreadable-ledger-is-refused) |
| 21 | The factory config's single-repository shape | `Repository` objects, from `maku config migrate` | v0.48.0 | [the single-repository config](#the-single-repository-config) |
| 22 | `maku-broker migrate-group` | upgrade through an earlier v0.4x first | v0.48.0 | [the group migration](#the-group-migration) |
| 23 | The `factory_slack_*` metrics | `maku_slack_app_*` | v0.48.0 | [the Slack App's metric names](#the-slack-apps-metric-names) |

The per-repository `MergePolicy` and the repository file's `classes:` are not in this table: reusable
merge policies' second release removed them, and v0.48.0 carries it
([the per-repository merge policy removed](#the-per-repository-merge-policy-removed-v0480)).

Before you upgrade, check that nothing still uses a removed path:

1. **The values.** Render the new release with the values you run. Each removed or flipped key fails,
   naming its replacement and its subsection here:

   ```bash
   helm get values <release> -n <namespace> -o yaml > current.yaml
   helm template <release> oci://ghcr.io/smana/charts/agent-factory --version <new> -n <namespace> -f current.yaml >/dev/null
   ```

2. **The configs.** The broker, the factory and the run-controller decode their configs strictly and
   refuse a removed key at start (rows 4, 5, 9, 14 and 21). Upgrade each chart with its images.
3. **The runtime paths,** each to print nothing or 0:

   ```bash
   kubectl get agentruns.cloud.ogenki.io -A --no-headers 2>/dev/null | wc -l   # row 4: no XR run left
   kubectl get repository -A -o jsonpath='{range .items[?(@.status.conditions[?(@.type=="PrivateCode")].reason=="Unacknowledged")]}{.metadata.name}{"\n"}{end}'   # row 19
   ```

   For row 20, `maku_rooms_schema_unverified` reads 0 on every broker pod (v0.48.0 is the last release
   to export it). For row 23, no rule or dashboard of yours names `factory_slack_`.

### The values contract

`hack/values-contract.sh` compares each chart's `values.schema.json` and `values.yaml` with the same
chart in a release, pulled from `oci://ghcr.io/smana/charts` and cosign-verified as the release
workflow's. It prints one row per change:

| Class | What it is |
|---|---|
| breaking | a key removed or renamed (gone from the schema, refused by a removal message, or dropped from `values.yaml` with no schema entry left); a narrowed type, enum or pattern; a new required key; an object that stops accepting unknown keys |
| behaviour | a changed default |
| compatible | an added key, a widened type or enum, a dropped pattern |

```bash
task chart:contract                        # against the latest release
task chart:contract CONTRACT_FROM=v0.48.0  # against a given one
```

CI runs it on each pull request that changes a chart, and writes the table to the job summary. It is
report-only: before v4.0.0 a breaking value change may ship in a v0.x minor, with its section on this
page. From v4.0.0, a breaking row needs a major version and a migration note; arming the report to
fail (`--strict`) is part of cutting v4.0.0.

### The run path's old keys

The `maku` chart's keys that step 2 kept beside their replacements are removed, and the defaults are
the product path's: plain NetworkPolicies and gVisor. The schema refuses each old key with a message
naming its replacement; under `--skip-schema-validation` the template does.

| Removed | Set instead | Default now |
|---|---|---|
| `networkPolicies.enabled` | `networkPolicies.mode`: `cilium` for `true`, `none` for `false` | `kubernetes` (was `cilium`, from `enabled: true`) |
| `runController.runtimeClassName` | `sandbox.runtimeClassName` | `gvisor` (was `""`, falling back to the old key's `gvisor`) |
| `runController.allowUnsandboxed` | `sandbox.unsafeAllowRunc`, with `sandbox.runtimeClassName: ""` | `false` |

An install that set none of them and ran on Cilium now renders plain NetworkPolicies and the egress
proxy: set `networkPolicies.mode: cilium` to keep the CiliumNetworkPolicies. Because
`sandbox.runtimeClassName` now defaults to `gvisor`, `sandbox.unsafeAllowRunc: true` needs it emptied,
or the render fails with `choose one`. `values-quickstart.yaml` sets `mode: cilium`, and the umbrella's
`values-demo.yaml` sets `mode: none` and the unsandboxed pair.

The factory no longer writes `spec.queueName` on the AgentRuns it creates (Kueue is dropped).
The runs quota (`runsQuota`) and the factory's slots and budgets bound the runs.

### The old App keys

The `maku-factory` keys that v0.46.0 kept beside `apps.*` are removed. The schema refuses each
with a message naming its replacement; under `--skip-schema-validation` the template does. The
factory's config refuses the `runTokens` file aliases the same way when it starts.

| Removed | Set instead |
|---|---|
| `githubSecret` | `apps.factory.existingSecret`, whose default is now `agent-factory-github` |
| `mergerSecret` | `apps.merger.existingSecret` (new; empty means `agent-factory-merger`), with `apps.merger.mode: separate` |
| `runTokens.appSecret` | `apps.agents.existingSecret`, mounted at `/etc/agent-factory-agents` |
| `runTokens.appIDFile`, `runTokens.privateKeyFile` (factory config) | `github.agentsAppIDFile`, `github.agentsKeyFile`, which `apps.agents` writes |

`runTokens.enabled` now needs `apps.agents.existingSecret`; the `/etc/agent-factory-run-tokens` mount
is gone. Upgrade the chart and the image together: the config is decoded strictly.

### The shared git token

Per-run tokens are the only run token outside a demo. The run-controller
mounts each run's own Secret, `<run>-git`, which the factory mints for the run's repository and role.

| Removed | Instead |
|---|---|
| `runController.gitTokens` (`maku`) | Nothing to set: per-run is the only mode. Drop the key |
| `runController.gitReadSecret` (`maku`) | Each run's token is minted for its role. Drop the key |
| `runController.unsafeSharedGitToken` (`maku`) | `runController.gitSecret` alone names a laptop's one PAT, with `demoValues: true` |
| The factory's shared `agent-git` / `agent-git-read` writer (`runTokens.enabled` without `perRun`) | `runTokens: {enabled: true, perRun: true}` and `apps.agents.existingSecret` |

The schema refuses each removed key with a message naming what replaced it. Under
`--skip-schema-validation` the template does, and so does the run-controller's config at start.
`runController.gitSecret` now defaults to `""`, and it is refused without `demoValues`. When it is
set, every role mounts that PAT, and the banner shows `shared_git_token`. `values-quickstart.yaml`
sets it to `agent-git`. `maku-factory` refuses `runTokens.enabled` without `runTokens.perRun`. The
umbrella refuses a factory with neither `runTokens.perRun` nor a laptop PAT, and one with both.

### The merge defaults

Three defaults that v0.46.0 left at their old values flip to the product path. A
repository's `merge` block, the Factory's `spec.mergeDefaults` and a Repository's `spec.merge` read
them the same way.

| Key | Unset before | Unset now | To keep the old behaviour |
|---|---|---|---|
| `merge.gateStatus` | `false`: no `maku/merge-gate` status | `true`: the factory posts `maku/merge-gate`, so the App that signs merges needs `statuses: write` | `gateStatus: false` |
| `merge.policyBot` | `true`: the gate reads `policy-bot: main` | `false`: `maku/merge-gate` is the required status, and every live class needs `allowedFiles` | `policyBot: true`, with `policyBotLogin` |
| `apps.merger.mode` (`maku-factory`) | `separate`: a merger App of its own | `factory`: the merger signs with the factory App, so every `merge.mergerLogin` must be `factoryLogin` | `apps.merger.mode: separate` |

An install that set all three explicitly, as cloud-native-ref does, renders and decides as before.
One that relied on the old defaults sets the right-hand column, or follows
[Retiring policy-bot]({{< relref "/docs/concepts/factory.md#branch-protection-for-the-merge-gate" >}}) to move to the new ones.

### The XR run kind and octo-sts

Runs are the run-controller's AgentRuns (`maku.ogenki.io`), and their tokens are minted per run
by the factory. cloud-native-ref's Crossplane AgentRun (`cloud.ogenki.io`) and octo-sts, its
token source, are removed.

| Removed | Set instead | Refused by |
|---|---|---|
| `runs.group: cloud.ogenki.io` (broker, factory, `maku` chart) | `runs.group: maku.ogenki.io`, or leave it unset | the broker and the factory at start; the `maku` and `maku-factory` renders |
| any other `runs.group` | `maku.ogenki.io` | the same |
| `hardening.publisher.octoSTS` (factory config) | `hardening.publisher.minter: true` | the factory at start; the `maku-factory` render |
| `hardening.publisher.audience` (`maku-factory`) | none: the minter reads no projected token | the schema; the template under `--skip-schema-validation` |
| `networkPolicies.factory.octoSTS` (umbrella) | none | the schema; the template |
| `STS_URL` (the harness's exchange) | the run-controller's `GIT_TOKEN_FILE` | the credential helper |

The defaults move with it:

- **`runs`** unset is the run-controller's kind (`maku.ogenki.io`, `agents`, `run-`), in the broker,
  the factory and the `maku-factory` chart's Roles and run-token policy. It was the XR's
  (`cloud.ogenki.io`, `agents`, `xplane-run-`). A broker whose `runIssuers[].subPattern` names
  `xplane-run-` and leaves `runs` unset is refused at start: set `runs.namePrefix` or the pattern.
- **`runs.gatewayIdentity`** unset now refuses `loops.<class>.models` and `split`, as it did on
  `maku.ogenki.io`: set it once the run-controller runs in `model.mode: gateway`.
- **`hardening.enforceOutputs`** needs `runTokens.perRun` and `hardening.publisher.minter`.
  Readiness's `sandbox_write_token` and `publisher_policy` checks and the permission gauge read the role table only: the policy files
  `.github/chainguard/*.sts.yaml` are no longer read and can be deleted.
- **`human_edit`** (the tracer's exemption for a maintainer's edit of an applied output) now
  applies under `runTokens.perRun`, where a run's own edit is the agents App's.

### The ZITADEL reader

The GitHub account link is the only identity source. The reader that read ZITADEL's GitHub IdP
links with a PAT, kept beside the link since v0.47.0, is removed:

| Removed | Set instead |
|---|---|
| `human.access.readerFile` (broker config) | `human.githubLink` (`maku.broker.githubLink.existingSecret`); `human.access` now needs it |
| `api.access.readerFile` (factory config) | `api.access.links: broker`, now the only value `api.access` accepts |
| `zitadelReaderSecret` (`maku-factory`) and its mount at `/etc/agent-factory-zitadel-reader` | nothing: the factory reads the links from the broker |

Each `readerFile` is refused at start, naming its replacement. The schema refuses
`zitadelReaderSecret`, and so does the template under `--skip-schema-validation`. A human with no
link now has no GitHub login, with no fallback: they see no room (`X-Rooms-Access: unlinked`),
the MCP draft check answers `not_linked`, and the factory refuses their runs (`repository_permission`).
The reader's other job, refusing at once a user deactivated in ZITADEL, is gone too: a link is active
while its human signed in within `human.githubLink.activeWindow` (default `168h`).

Before you upgrade, move every active human onto the link
([the GitHub account link](#the-github-account-link-v0470) and
[its page]({{< relref "/docs/install/github-link.md" >}})), then remove both `readerFile`s, `zitadelReaderSecret` and the reader's
Secret. Delete the reader's machine user in ZITADEL afterwards: nothing reads its PAT.

### The chart contract

The umbrella's defaults are production, the subcharts carry no CRD, and the preflight is on. Each
removed key is refused by the schema with a message naming its replacement; under
`--skip-schema-validation` the template does.

| Change | Before | Now | What you do |
|---|---|---|---|
| `profile` (umbrella) | `demo` or `production`, required | removed: every render without `demoValues` checks the seams of each enabled component | Delete `profile` from your values. The demo stays `-f values-demo.yaml`, whose `demoValues: true` is the one switch that admits the demo-only settings |
| The demo-only settings | refused under `profile: production` | refused without `demoValues`, naming `values-demo.yaml`: `postgres.enabled`, `maku.demoValues`, `maku.sandbox.unsafeAllowRunc`, `maku.runController.model.mode: secret`, `maku-factory.demo` | nothing, unless a production values file set one |
| `networkPolicies.plain` (umbrella) | `true` in `values-demo.yaml`: `rooms-db` and the factory's API admitted the broker alone | removed. The bundled Postgres renders its own `rooms-db` policy; the factory's is `networkPolicies.factory`, in `maku.networkPolicies.mode` `kubernetes` or `cilium` | Delete the key. On a CNI that enforces NetworkPolicy, set `maku.networkPolicies.mode: kubernetes` and `networkPolicies.factory.enabled: true` |
| The `crds/` of `maku` and `maku-factory` | the six CRDs, also inside the umbrella | none: [`agent-factory-crds`](https://github.com/Smana/maku/blob/main/charts/agent-factory-crds/README.md) alone carries them | Install `agent-factory-crds` first, also for `maku` or `maku-factory` used alone, and [adopt the CRDs](#adopting-the-crds) if it does not own them yet. Flux's `crds: Skip` and Argo CD's `skipCrds` on those releases are now no-ops |
| `maku.preflight.enabled`, `maku-factory.preflight.enabled` | `false` | `true`: the Helm test hook, the suspended CronJob `<release>-preflight`, and each component's `/preflight` | nothing; `false` on both turns it off. Under Flux, `spec.test.enable: true` runs the hook after each upgrade ([the preflight]({{< relref "/docs/install/_index.md#check-it-the-preflight" >}})) |

```bash
kubectl get crd -l app.kubernetes.io/managed-by=Helm -o custom-columns=NAME:.metadata.name,RELEASE:.metadata.annotations.meta\.helm\.sh/release-name | grep maku.ogenki.io
```

Every `maku.ogenki.io` CRD must name your `agent-factory-crds` release before you upgrade. Removing the
subcharts' `crds/` deletes no CRD: Helm never deletes what it created from `crds/`, and
`agent-factory-crds` marks each CRD `helm.sh/resource-policy: keep`.

The preflight's Role gets the Secrets of [install Secrets]({{< relref "/docs/install/install-secrets.md" >}}) the values enable, by
name, the broker's TLS pair and the DSNs among them, to check their keys. Its pod runs only when
`helm test` or `maku preflight` starts it.

### Private code is refused without its acknowledgement

A Repository serving private code (`private` or `internal` on GitHub, or a visibility the factory
cannot read) without `spec.privateCode.acknowledged: true` is now refused new tasks, where v0.47.0
warned. Its `factory/ready` gets the refusal and loses the label, the API
answers `403 private_code_unacknowledged`, schedules and adoption start nothing there, and the
preflight fails `private_code_unacknowledged`. Tasks already started finish.

Before upgrading, check that the gauge reads 0, or acknowledge each repository it names:

```bash
kubectl -n <namespace> get repository -o custom-columns=NAME:.metadata.name,REPO:.spec.repository,PRIVATE:'.status.conditions[?(@.type=="PrivateCode")].reason'
kubectl -n <namespace> patch repository <name> --type merge -p '{"spec":{"privateCode":{"acknowledged":true}}}'
```

That field states the repository's code is sent to the configured models, which are usually SaaS
([private code]({{< relref "/docs/install/_index.md#private-code" >}})). The demo still serves public repositories only.

### An unreadable ledger is refused

The broker refuses to start when `rooms_broker` cannot read the migration ledger, where it used to
serve with a warning. The gauge `maku_rooms_schema_unverified` and the alert
`RoomBrokerSchemaUnverified` are removed, and the preflight's `database` check fails with
`db_ledger_unreadable` instead of warning `schema_unverified`.

Before upgrading, check that the gauge reads 0 on every broker pod. If it reads 1, set
`broker.database.ownerSecret` and let one `migrate` run: it adopts the Atlas operator's ledger and
grants the read ([a ledger the broker cannot read]({{< relref "/docs/install/database.md#a-ledger-the-broker-cannot-read" >}})).
Remove any query or alert of your own on the gauge.

### The gateway is the model path

| Value | Before | Now |
|---|---|---|
| `maku.runController.model.mode` | `secret` by default | `gateway` by default: set `model.gateway.aliases.public` (and `maku-factory.config.runs.gatewayIdentity: true` under the umbrella), or the render fails ([runs through the gateway]({{< relref "/docs/install/gateway.md#runs-through-the-gateway" >}})) |
| `maku.runController.model.mode: secret` | any install | demo-only: refused without `demoValues: true` (`runController.model.mode secret is demo-only (v4 D7)`), and on the install banner as `model_key_in_sandbox` |
| `demoValues` (maku chart) | absent | `false`. `values-quickstart.yaml` and the umbrella's `values-demo.yaml` (as `maku.demoValues`) set it |

An install whose run controller still uses `agent-model`:

1. Move it to the gateway, with the [v0.46.0 steps](#runs-through-the-model-gateway-v0460).
2. Or, for a demo only, set `model.mode: secret` and `demoValues: true` explicitly.

An install with `runController.enabled: false` (runs reconciled elsewhere) reads neither value and
renders as before.

### The single-repository config

The factory config's top-level `repository`, `maintainers`, `triggerLabel`, `controlIssue`,
`classes`, `merge` and `schedules` are refused at start, each by name:

```text
config: repository is the single-repository shape, removed (v2 D1): serve the repository from a Repository object, which maku config migrate writes from this file (https://maku.build/docs/operate/upgrading/#the-single-repository-config)
```

Convert the file before you upgrade. `maku config migrate` still reads the old shape: it writes the
`Factory`, `Repository` and `MergePolicy` objects and the residual file, with `controlIssue` moved to
`control` on that repository and `api.repositories` dropped (the list derives it):

```bash
maku config migrate --from factory.yaml --residual factory.new.yaml > resources.yaml
```

### The group migration

`maku-broker migrate-group` and its v0.30.0 upgrade e2e are removed. An install still serving `Room`
and `Task` under the pre-rebrand API group (older than v0.31.0) first upgrades to the last v0.4x release
before this one, runs [the group move](https://github.com/Smana/maku/blob/main/docs/superpowers/maku-group-migration.md) with that release's `maku-broker`,
then upgrades here.

### The Slack App's metric names

The Slack App's metrics are served as `maku_slack_app_*`, with no dual export:

| Before | Now |
|---|---|
| `factory_slack_requests_total{route, outcome}` | `maku_slack_app_requests_total{route, outcome}` |
| `factory_slack_build_info{version}` | `maku_slack_app_build_info{version}` |

The chart's `SlackCardUpdatesFailing` rule moves with it. Rewrite any query, rule or dashboard you
keep outside the chart before the upgrade, or read both names across it
(`maku_slack_app_requests_total or factory_slack_requests_total`).

## The per-repository merge policy removed (v0.48.0)

Breaking. The release after [reusable merge policies](#reusable-merge-policies-v0480)
removes the per-repository shape:

| Removed | What happens to it now |
|---|---|
| `MergePolicy.spec.repositoryRef`, `classes` and `merge` | Gone from the CRD. The API server prunes them on read: a forgotten per-repository object reads as an empty class policy with `CONSUMERS 0`, which serves nothing and binds nothing. `maku config validate` refuses one: `the per-repository MergePolicy was removed in this release: maku config migrate --manifests (from the previous release)` |
| `MergePolicy.status.authority`, `classCount`, `classes`; the `REPO` column; `Repository.status.mergePolicy` | Gone. A repository's authority, classes and counts are on its `Repository` |
| The `NoMergePolicy` and `DuplicatePolicy` reasons | Gone. A `Repository` without bindings is served with no class but `review`, or refused `Invalid` by the config's own rules |
| `maku config migrate --manifests` | Gone: it converted per-repository manifests. `--from` still converts a config file's `repositories[]` |
| A `.github/agent-factory.yaml` with `classes:` (and `conditions.any`) | Refused, `RepositoryFileValid` `False`: `the classes shape was removed in this release: write mergePolicies with maku policy export; under repository authority, …rewrite each class by hand as a mergePolicies binding of a MergePolicy`. Under central authority `maku policy export` writes the file; under repository authority, rewrite it by hand, and until then auto-merge pauses, as for any invalid file |
| The catalogue's `generations.mergePolicy` (MCP `classes_list`) | Gone; `generations.mergePolicies` has each bound class's policy generation |
| The settings page's per-repository rows and its class-file editor | Gone. A bound repository edits its bindings; a policy is edited on its own page |

Before you upgrade, on every cluster:

```bash
kubectl get mergepolicy -A -o jsonpath='{..repositoryRef}'   # prints nothing
```

and no repository's `.github/agent-factory.yaml` has a `classes:` key. Convert what is left with the
previous release's `maku config migrate --manifests` and `maku policy export` first. Then upgrade the
CRDs (`agent-factory-crds`) and the factory together.

## One policy-management stage, `merge.maxPerDay`, `factory/hold` (v0.50.0)

This release is additive: every manifest and config the previous one accepts still loads. What
the next release refuses is named, on each object, by a `Deprecated` condition (`True`,
`RemovedNextRelease`, the fields in its message):

```bash
kubectl get factory,repository,mergepolicy -n agent-system -o json |
  jq -r '.items[] | select(.status.conditions[]? | .type == "Deprecated") | "\(.kind)/\(.metadata.name): \(.status.conditions[] | select(.type == "Deprecated") | .message)"'
```

| Before | Now | Until the next release |
|---|---|---|
| `policyManagement.{read, simulation, dualEvaluation, repositoryAuthority, approvalMemory, promotion}` | `policyManagement.stage`: `read`, `simulate` or `manage` ([the stages]({{< relref "/docs/operate/upgrading.md#repository-file-authority" >}})) | The switches load as the highest stage they cover; `stage` and a switch set together fail config load |
| Nothing set under `policyManagement` | Stage `manage` | — |
| `merge.autoMergesPerDay` | `merge.maxPerDay` | Both load; set to different values they refuse the repository. A repository that sets either takes neither from the Factory's `mergeDefaults` |

**Nothing set is now `manage`, not "all off".** On the factory that observes each repository's file,
evaluates every decision twice, serves the promotion evidence and consults approval grants; a
repository is still decided on its own file only where its entry sets `classAuthority: repository`.
To keep the previous behaviour as closely as possible, set `policyManagement: {stage: read}` on the
factory and the broker. A broker left at the default with no `factoryURL` starts and serves no
Policies page; one that sets `promotion` or `stage: manage` still needs `factoryURL`.

**`factory/hold`** on a pull request hands it to a human (`held`) before any class is read; removing
the label returns it to the gate. Create the label in each repository the factory merges in, so that
maintainers can apply it from the pull request page.

## Reusable merge policies (v0.48.0)

A `MergePolicy` becomes one reusable class definition, named by its object, and a `Repository`
binds the ones it uses under `spec.mergePolicies`, with its own `spec.merge`
([factory resources]({{< relref "/docs/reference/merge-policies.md#factory-resources" >}})). This release reads both shapes; the next
minor, now shipped, [removes the per-repository one](#the-per-repository-merge-policy-removed-v0480).
Nothing changes until a manifest does: a repository served from
a per-repository `MergePolicy` is decided exactly as before, with one warning per such object at
every start (`MergePolicy <name> is in the per-repository shape, removed in the next minor: maku
config migrate`).

1. Upgrade the chart and the CRDs (`agent-factory-crds`), then bump the factory.
2. Convert, offline, and check that no resolved class changes:

   ```bash
   maku config migrate --config factory.yaml --manifests resources.yaml > bound.yaml
   maku config validate --config factory.yaml --base-ref origin/main --expect-unchanged bound.yaml
   ```

   `migrate` writes nothing unless every resolved class and merge setting is unchanged, and prints a
   `changed:` line for each difference.
3. Commit the converted manifests in one pull request per repository: the policies it is the first
   to need, its `Repository` with `merge` and `mergePolicies`, and its per-repository `MergePolicy`
   deleted. Flux applies the new objects, then prunes the old one; between the two the per-repository
   `MergePolicy` is refused `DefinedTwice` and the `Repository` is already served from its bindings.
4. Check what the factory serves:

   ```bash
   kubectl get mergepolicy,repository -n agent-system
   ```

   Every policy's `CONSUMERS` and `CURRENT` match, and each `Repository` is `Accepted` with
   `BindingsValid` `True`.
5. A repository's own `.github/agent-factory.yaml` with `classes:` is rewritten in the binding shape
   with `maku policy export`.

Before the next minor, check that no per-repository object and no `classes:` file is left: its
[section](#the-per-repository-merge-policy-removed-v0480) has the checks.

## Exposure and the web front door (v0.47.0)

New keys, all off by default, so a release that sets none of them renders as before:

| New key | Default | What it does |
|---|---|---|
| `expose.mode` | `none` | `httproute` or `ingress` renders a route per surface: `web` (to the web front door) and `slack` (`POST /slack/events`, with `slack.enabled`), each with its own hosts and parentRefs or class ([Exposure]({{< relref "/docs/install/exposure.md" >}})) |
| `webProxy.enabled` | `false` | oauth2-proxy as `rooms-web-proxy`, its arguments derived from `maku.broker.human`, its credentials from `webProxy.existingSecret` |
| `maku.broker.webProxy` | `false` | the broker's `:8080` admits the front door's pods alone; must equal `webProxy.enabled` |

An install that runs its own oauth2-proxy and HTTPRoute (cloud-native-ref's `rooms-oauth2-proxy`)
keeps them until it turns these on, then deletes them: both would serve the same host. The chart's
proxy keeps the cookie name `_rooms`, so sessions survive the switch when the cookie secret is the
same Secret.

## The preflight (v0.47.0)

One new key, off by default, so a release that does not set it renders as before:

| New key | Default | What it does |
|---|---|---|
| `maku.preflight.enabled` | `false` | Renders the install's preflight: a Helm test hook (`helm test <release>`), and a suspended CronJob, `<release>-preflight`, from which `kubectl create job --from=cronjob/<release>-preflight` runs it under Argo CD. It runs the run-controller image's `preflight` subcommand and checks the Kubernetes version (1.30 or later), the six maku CRDs (and `preflight.extraCRDs`), the RuntimeClass, and each Secret of [install Secrets]({{< relref "/docs/install/install-secrets.md" >}}) the values enable, with its keys. Each result is a JSON line on the Job's log, and the summary is its termination message. `preflight.strict` fails on a warning too |

The pod reads the API server only, through its own ServiceAccount. Its Role gets the Secrets by
name, and its ClusterRole gets the named CRDs, the RuntimeClass and `/version`. In `kubernetes` and
`cilium` modes, a policy limits its egress to the API server and the components' `:9090`, and the
broker and the run-controller admit it there.

Each component then answers for itself, on its ops port (`:9090`, beside `/metrics`, never exposed
publicly): `GET /preflight` runs its own checks through its own network path and credentials, each
bounded to 10 s and all within 30 s, and caches the answer for 30 s. The answer holds codes and fixed
messages only: no DSN, key, token or upstream error body. A refusal's detail stays in the
component's own log. The components serve `/preflight` only when the preflight is enabled
(`MAKU_PREFLIGHT=true`, which the charts set), so on a default install no pod can make them spend
their credentials.

| Component | Its checks |
|---|---|
| broker | `database` (its own role, RLS, the schema), `oidc`, `github-link`, `knowledge` (`tools/list` names `kb_search` and `kb_get`), `models` (one-token completion per planner and classifier alias) |
| run-controller | `run-path`: its own preflight's last result, one code per refusal (`tracing` and `models` report `skip`) |
| factory | `apps` (each installation's grants), `merge-gate`, `private-code`, `exposure`, `oidc` |

| New key | Default | What it does |
|---|---|---|
| `maku-factory.preflight.enabled` | `false` | Serves the factory's `/preflight`, and grants the factory `get` and `list` on HTTPRoutes, GRPCRoutes, TLSRoutes and Ingresses in its namespace, for `exposure`: a route to the broker's Service, on any port, fails. The umbrella refuses `maku.preflight.enabled` without it |
| broker config `preflight.timeout` | `10s` | One broker check's bound, between 1 s and 30 s |

With `maku.preflight.enabled`, the chart adds a `run-controller` Service on `:9090` for the
collection. An image older than the chart answers 404 there, reported as `component_too_old`.

## Private code (v0.47.0)

One new optional field on the `Repository`, `spec.privateCode.acknowledged`. A Repository serving private code needs `spec.privateCode.acknowledged: true`. That field states the code is sent to the configured models, which are usually SaaS.
This release warns and serves; the next one refuses
([private code]({{< relref "/docs/install/_index.md#private-code" >}})).

1. Apply the CRD chart first: the new field is in `agent-factory-crds`.
2. After the upgrade, list the repositories it warns about:

   ```bash
   kubectl get repositories -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.status.conditions[?(@.type=="PrivateCode")].status}{"\n"}{end}'
   ```
3. Set `privateCode: {acknowledged: true}` on each one that reads `False`, or stop serving it.

A repository defined in the factory's config file takes the same key on its `repositories` entry.
The web UI shows the banner only when the broker has `factoryURL`, and the broker and factory images
move together: an older factory answers 404 on `GET /v1/install`, and the banner shows nothing for it.

## Secrets by name (v0.47.0)

Every Secret an install reads is listed in [install Secrets]({{< relref "/docs/install/install-secrets.md" >}}), with its keys.
Two new keys, off by default, so a release that sets neither renders as before:

| New key | Default | What it does |
|---|---|---|
| `maku.broker.reloader` | `false` | Annotates the broker's Deployment for Stakater Reloader, so a rotated DSN Secret rolls it ([rotation]({{< relref "/docs/install/install-secrets.md#rotation" >}})) |
| `externalSecrets` | `enabled: false` | The umbrella renders an `ExternalSecret` for each seam listed under `externalSecrets.secrets`, against `storeRef`, a store you run ([ExternalSecrets]({{< relref "/docs/install/install-secrets.md#externalsecrets" >}})) |

The broker and the factory now check the files of the chart's mounted Secrets at start. A missing or
empty one stops the start, and the message names the seam, the Secret and its key. Before, the
component started and refused at the first use. An optional mount (the intake's token, the ZITADEL
reader, the sponsored ids, the merger App) is still refused at use, as before.

## The GitHub account link (v0.47.0)

New keys, all off by default, so a release that sets none of them renders and runs as before:

| New key | Default | What it does |
|---|---|---|
| `maku.broker.githubLink.existingSecret` | `""` | The [GitHub account link]({{< relref "/docs/install/github-link.md" >}})'s OAuth client (`client_id`, `client_secret`), mounted for `human.githubLink`; the broker's egress then reaches GitHub on 443 |
| `maku.broker.githubLink.webURL`, `activeWindow` | `https://github.com`, `168h` | GitHub's site (a GHES), and how long a link stays active without its human signing in |
| `maku-factory.config.api.access.links` | `""` | `broker`: the factory reads each human's GitHub link from the broker (`GET /v1/links/github`) |

To move an install off the ZITADEL reader:

1. Register `<publicURL>/link/github/callback` on the factory App, and store its client in a Secret.
2. Set `broker.githubLink.existingSecret`, add `skip-auth-route: GET=^/link/github/callback$` to
   oauth2-proxy, and set `api.access.links: broker` in the factory. Keep both `readerFile`s: the reader
   then answers only for an account with no link.
3. Upgrade the broker and the factory together: both decode their configs strictly, and the broker's
   migration adds `github_links`, `github_link_states` and `github_link_events`.
4. Each human opens `/link/github` once. Once every active human has linked, remove
   `human.access.readerFile`, `api.access.readerFile` and `zitadelReaderSecret`.

## RunLore's knowledge base for runs (v0.47.0)

New keys, off by default, so a release that does not set it renders as before:

| New key | Default | What it does |
|---|---|---|
| `maku.broker.roomTools.knowledge.url` | `""`: no knowledge tool | the broker's `:8090` serves `kb_search` and `kb_get` to the listed roles (`triager`) and forwards them to this MCP endpoint ([RunLore]({{< relref "/docs/install/integration.md#runlore" >}})) |
| `maku.broker.roomTools.knowledge.networkPolicy.to` | `[]` | the peers the broker's egress opens on the URL's port; required with `url` in `networkPolicies.mode` `cilium` or `kubernetes`. In cilium mode an entry is an endpoint selector or a whole peer (`toFQDNs`, `toCIDR`, …) |
| `maku.broker.roomTools.knowledge.networkPolicy.port` | the URL's port | the port the policies open, when the Service's `targetPort` differs |

The run controller now lists `room-broker__kb_search` and `room-broker__kb_get` in every room run's
`MCP_READ_ONLY_TOOLS`, whether or not the broker serves them. The broker decodes its config strictly,
so a `roomTools.knowledge` block needs this release's broker image: chart and images move together.

## Run traces (v0.47.0)

One new key in the `maku` chart, off by default, so a release that does not set it renders as before:

| New key | Default | What it does |
|---|---|---|
| `runController.tracing.otlpEndpoint` and `runController.tracing.collector` | unset: runs export no span | each run's harness exports its span over OTLP/HTTP under its task's trace, and each run's policy opens the endpoint's port to the collector's pods ([Observability]({{< relref "/docs/install/observability.md#traces" >}})) |

`maku-factory.config.tracing.otlpEndpoint` keeps its meaning: the factory's gRPC `host:port`.

The harness no longer hands agent-server a trace endpoint, because agent-server's spans carry
prompts and tool output ([what spans contain]({{< relref "/docs/install/observability.md#what-spans-contain" >}})). A run template
that relied on those spans, such as cloud-native-ref's AgentRun composition, sets
`AGENT_TRACE_CONTENT=1` in the harness's environment to keep them, behind a collector that filters
span attributes. Set this way, the harness's own root span is unchanged.

The run controller decodes its config strictly, so a `tracing:` block needs this release's run
controller image: chart and images move together. Runs already started keep their pods, without
traces, until they end.

## Scrape objects, alerts and dashboards (v0.47.0)

New umbrella keys, all off by default, so a release that sets none of them renders as before:

| New key | Default | What it does |
|---|---|---|
| `monitoring.serviceMonitor` | `enabled: false` | `ServiceMonitor`s for the broker and the factory, `PodMonitor`s for the run-controller, the egress proxy and the model-gateway proxies ([observability]({{< relref "/docs/install/observability.md" >}})). The scraper must be admitted: `maku.networkPolicies.kubernetes.metricsFrom` in maku's mode kubernetes, `monitoring.serviceMonitor.cilium.fromEndpoints` in its mode cilium (the default), `maku-gateway.metrics.allowFrom` with the gateway's policy on |
| `monitoring.prometheusRule` | `enabled: false` | The `PrometheusRule` `maku`, a group per component ([alerts]({{< relref "/docs/operate/failures.md#alerts" >}})); with `maku-gateway.enabled`, the [gateway group]({{< relref "/docs/operate/failures.md#gateway-alerts" >}}) and the cost cross-check |
| `monitoring.dashboards` | `enabled: false` | A ConfigMap per product dashboard, `maku-dashboard-<uid>`, for Grafana's sidecar or a grafana-operator `configMapRef` ([dashboards]({{< relref "/docs/install/observability.md#dashboards" >}})). An install that runs cloud-native-ref's `GrafanaDashboard`s with the same uids removes them first, or Grafana holds two dashboards with one uid |
| `slack.enabled` | `false` | Until the Slack App's subchart ships, only the `maku-slack` alert group, for an App installed outside the chart |

Both need the prometheus-operator CRDs. An install that runs its own copies of these rules (the
`VMRule`s cloud-native-ref carries) removes them when it turns `prometheusRule` on, or both fire. Two
alerts are renamed from what this page's [factory alerts]({{< relref "/docs/operate/failures.md#factory-alerts" >}}) documented:
`FactoryRepositoryNotOwned` is `AgentFactoryRepositoryNotOwned`, as cloud-native-ref named it, and
`AgentFactoryClassPausedLong` watches every class, not a fixed list.

## Runs through the model gateway (v0.46.0)

New keys, all off by default, so a release that sets none of them renders as before:

| New key | Default | What it does |
|---|---|---|
| `maku.runController.model.mode` | `secret`: `runController.modelSecret`, as before | `gateway`: runs call the model gateway with their own token, and `modelSecret` is not read ([the model gateway]({{< relref "/docs/install/gateway.md#runs-through-the-gateway" >}})) |
| `maku.runController.model.gateway` | `model-gateway` in the release namespace, ports 8080 and 8081, prefix `maku-gateway`, no aliases | the gateway and the aliases each listener serves |
| `values-demo-gateway.yaml` | not layered | the demo with the gateway: `demo.model.apiKey` becomes the provider's Secret `demo-model` in the release namespace, and no `agent-model` is rendered. Folded into `values-demo.yaml` and deleted in v0.48.0 ([the demo's gateway](#the-demos-model-gateway-v0480)) |
| `maku-factory.config.runs.gatewayIdentity` | unset | `true`: portable runs carry a gateway identity, so the meter prices them, and `loops.<class>.models` and `split` are accepted ([metering the runs]({{< relref "/docs/install/gateway.md#metering-the-runs" >}})). The umbrella requires it with `model.mode: gateway` and a portable factory |
| `maku-factory.config.meter.throttle.promQuery` | unset | the gateway's 429s from PromQL on `meter.url`, in place of `meter.logsURL` with `meter.throttleQuery`; one of the two is required outside the demo, never both |
| `maku-gateway.modelCatalog.prices` (umbrella) | `maku-factory.config.meter.prices` | the gateway's catalog takes the factory's prices when its own are empty |

To move an install to `gateway` mode:

1. Run the gateway, with `maku-gateway` and its providers' Secrets.
2. Set `model.mode: gateway` and `model.gateway.aliases` to the gateway's aliases, and
   `maku-factory.config.runs.gatewayIdentity: true`.
3. Upgrade.
4. Delete `agent-model` from the runs namespace: nothing reads it any more.

Runs already started keep their pods and their key until they end. The run controller and the
factory decode their configs strictly, so a `model:` block, `runs.gatewayIdentity` and
`meter.throttle` need this release's images: chart and images move together. The refusal messages
of `loops.<class>.models` and `split` on a portable runtime now name `runs.gatewayIdentity`.
Under `runs.gatewayIdentity` the factory stamps each AgentRun `spec.meteredBy: gateway`: upgrade
`agent-factory-crds` first, since an older AgentRun CRD prunes the field, and a secret-mode run
controller then starts the run unmetered.

## Push enforced (v0.46.0)

Opt-in per repository; without `push` in an `enforceOutputs` list nothing changes.

| Key | Chart | What it does |
|---|---|---|
| `config.hardening.repositories.<repo>.enforceOutputs: [..., push]` | `maku-factory` | The factory pushes the run's bundle as the publisher ([Hardening, push enforced]({{< relref "/docs/concepts/hardening.md#hardening-push-enforced" >}})) |
| `hardening.gitCache.sizeLimit` | `maku-factory` | The push applier's mirror cache. Required once a repository enforces `push`: without it the factory refuses to start |
| `config.hardening.applier.approvalTTL`, `mirrorMaxBytes` | `maku-factory` | How long a protected-path push waits (24 h, at most 168 h), and one mirror's size limit (1 GiB, at least 64 MiB) |
| `broker.roomTools.pushRepositories` | `maku` | The repositories the broker serves `output_push` to; list the same ones |

`mode: enforce` is now refused with "enforce arrives with stage H4". The factory and broker
configs are decoded strictly: upgrade the charts and the images together. The order of the steps
is in [Operations]({{< relref "/docs/operate/factory.md#hardening-push-enforced" >}}).

## Two GitHub Apps (v0.46.0)

New `maku-factory` keys name the Apps ([GitHub Apps]({{< relref "/docs/install/github-apps.md" >}})). Each maps onto an old
key, which keeps working, and with none of them set the render is unchanged.

| New key | Old key | Rule |
|---|---|---|
| `apps.factory.existingSecret` | `githubSecret` | The new key wins when set |
| `apps.agents.existingSecret` | `runTokens.appSecret` | The new key wins; both set and different fail the render. Mounted at `/etc/agent-factory-agents`, read through `config.github.agentsAppIDFile` and `agentsKeyFile` |
| `apps.merger.mode: factory` | `mergerSecret` | The merger signs with the factory App: no merger volume, and every `merge.mergerLogin` must be `factoryLogin`. `mergerSecret` set beside it fails the render |

`mergerSecret` now defaults to `""`, which means `agent-factory-merger` as before. The demo's
`values-demo.yaml` sets `apps.merger.mode: factory` in place of its explicit merger files: its
factory config is unchanged, and its pod no longer mounts the absent `agent-factory-merger` Secret.
The config also gains `github.agentsAppIDFile` and `agentsKeyFile`; it is decoded strictly, so
upgrade the chart and the image together.

## Per-run tokens (v0.46.0)

Two opt-in keys, which go together; without them nothing changes (`gitTokens: shared` stays the
default, and `runTokens.enabled` alone keeps the two shared Secrets).

| Key | Chart | What it does |
|---|---|---|
| `runTokens.perRun: true` | `maku-factory` | The factory mints each run's own token, `<run>-git`, from the App in `runTokens.appSecret` (the demo: its own App). Its runs-namespace Role becomes `create`, `patch`, `delete` on Secrets with no `get`, and the admission policy that bounds it renders with it. Needs `config.runs.group: maku.ogenki.io` and, outside the demo, `agentsLogin` different from `factoryLogin` |
| `runController.gitTokens: perRun` | `maku` | Each run mounts its own Secret; `gitSecret`, `gitReadSecret` and `unsafeSharedGitToken` are not read (setting `unsafeSharedGitToken` fails the render) |

Set `runController.gitReadSecret: ""` with `perRun` (the chart refuses both). The umbrella fails a
render that sets one key without the other, or `perRun` without
`maku.agentRunPolicies.creators` naming the release's factory. `values-demo.yaml` sets all three
(its creators name `system:serviceaccount:maku:agent-factory`: install the demo in another
namespace with your own). The App needs every permission of the
[role table]({{< relref "/docs/reference/config.md#run-tokens-the-role-table" >}}). The factory and run-controller configs are
decoded strictly: upgrade the chart and the images together.

With the standalone `maku` and `maku-factory` charts nothing pairs the two keys, and the factory
cannot read the run-controller's mode: set both, or an `enforceOutputs` repository the factory
admits would run on the shared write token. API runs reserved before the upgrade carry no
repository in their reservation and get no per-run token: let them end before enabling `perRun`.

**The publisher from the minter.** `config.hardening.publisher.minter: true` (opt-in, needs
`runTokens.enabled`) mints the safe-output publisher's token from the agents App instead of
exchanging it at octo-sts; it is refused together with `hardening.publisher.octoSTS.url`. Without
it nothing changes. Readiness and the permission gauge now read the token source the runs get: the
octo-sts policy files on the XR as before, the role table under `runTokens.perRun`. v0.49.0 removed
the XR and octo-sts ([the XR run kind and octo-sts](#the-xr-run-kind-and-octo-sts)).

## The run path (v0.46.0)

New keys in the `maku` chart, each rendered only with `runController.enabled`, so an install without
the run controller (cloud-native-ref's AgentRun composition) renders as before. Every older key keeps
its meaning until v0.48.0 deletes it.

| New key | Default | Old key, still honoured |
|---|---|---|
| `sandbox.runtimeClassName` | `""`: the old key | `runController.runtimeClassName` (`gvisor`) |
| `sandbox.unsafeAllowRunc` | `false` | `runController.allowUnsandboxed` |
| `networkPolicies.mode` (`cilium`, `kubernetes`, `none`) and `networkPolicies.kubernetes` | `""`: the old key | `networkPolicies.enabled` (`true` is `cilium`, `false` is `none`) |
| `egressProxy` | 2 replicas, rendered only in mode `kubernetes` | None |
| `broker.database.podLabels` | `{}`: `podLabel`'s key | None |
| `runController.gitReadSecret`, `runController.unsafeSharedGitToken` | `agent-git-read`, `false` | None: a reviewer or triager run needs one of them |
| `runsQuota`, `runPodPolicy` | On | None |
| `agentRunPolicies` | Off until set | None |

Where an old and a new key conflict (`sandbox.unsafeAllowRunc` with `sandbox.runtimeClassName`,
`networkPolicies.mode: cilium` with `networkPolicies.enabled: false`), the render fails naming both.
The run controller decodes its config strictly, so its image and the chart move together; the
egress proxy is the same image.

## The chart contract (v0.46.0)

This release changes three things in `charts/agent-factory`.

| Change | What you do |
|---|---|
| The CRDs ship in their own chart, `agent-factory-crds`, as templates every tool upgrades, each kept on uninstall (`helm.sh/resource-policy: keep`) | Install it first, release `af-crds`. On a cluster that already has the CRDs, adopt them first (below) |
| The demo's defaults moved from `values.yaml` to `values-demo.yaml`; `values.yaml` is the production-safe skeleton | Add `-f charts/agent-factory/values-demo.yaml` before your own values files. `--set profile=demo` alone now fails with `profile demo needs -f values-demo.yaml` |
| `values.schema.json` rejects unknown top-level keys and malformed values, and every chart requires Kubernetes 1.30 or later (`kubeVersion: ">=1.30.0-0"`) | Fix the key or value the error names. Use Helm 3.15 or later: Helm 3.14 assumes Kubernetes 1.29 when it renders offline, so its `helm template` needs `--kube-version 1.30.0` or later |

`maku` and `maku-factory`, used on their own, change only by their `kubeVersion`. They kept their
`crds/` until v0.49.0, which removes them ([the chart contract](#the-chart-contract)).

### Two charts, one set of CRDs

The `maku` and `maku-factory` subcharts kept their `crds/` until v0.49.0, so the umbrella
carried the same six CRDs. Once `agent-factory-crds` is installed, it alone manages them: on an earlier
release, tell your GitOps tool to skip the umbrella's copies. From v0.49.0 there are none to skip.

| Tool | On the umbrella's release |
|---|---|
| Argo CD | `spec.source.helm.skipCrds: true` |
| Flux | `spec.install.crds: Skip` and `spec.upgrade.crds: Skip` |
| Helm | nothing: `helm upgrade` never touches `crds/`, and `helm install` skips a CRD that exists |

### Adopting the CRDs

On a cluster where the CRDs came from the `maku` and `maku-factory` subcharts' `crds/` (any install from
before this release), Helm refuses `agent-factory-crds`: each CRD "exists and cannot be imported into the
current release". Hand the CRDs to the release you are about to install (here `af-crds` in the
namespace `maku`) with three commands:

```bash
crds=$(kubectl get crd -o name | grep '\.maku\.ogenki\.io$')
kubectl label $crds app.kubernetes.io/managed-by=Helm --overwrite
kubectl annotate $crds meta.helm.sh/release-name=af-crds meta.helm.sh/release-namespace=maku --overwrite
```

The two annotations must name the release exactly as the tool that installs the chart names it. With
Flux, `meta.helm.sh/release-name` is the HelmRelease's computed name: `<targetNamespace>-<name>` when
`spec.targetNamespace` is set, `<name>` otherwise, unless `spec.releaseName` sets it.
`meta.helm.sh/release-namespace` is the namespace the release is installed in (`spec.targetNamespace`,
else the HelmRelease's own). A name that differs gives the same "cannot be imported" refusal.

Then install the CRD chart and upgrade the umbrella:

```bash
helm install af-crds charts/agent-factory-crds -n maku
helm upgrade af charts/agent-factory -n maku -f charts/agent-factory/values-demo.yaml -f values-mine.yaml
```

Existing Rooms and Tasks are untouched: the CRDs are relabelled, never deleted. The chart's install
test proves it (`ADOPT=1 bash charts/agent-factory/tests/install.sh k3d`): it creates a Room before
the adoption and checks the same Room, by uid, after it. `task demo` runs these commands itself on a
demo cluster from before this release.
