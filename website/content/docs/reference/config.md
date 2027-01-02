---
title: "The config file"
weight: 60
description: "YAML, the chart's config value, rendered to /etc/agent-factory/config/config.yaml. Unknown keys fail the start, every problem is reported at once, and the file is a gate path."
diataxis: reference
---

## Contents

- [Top-level and repository keys](#keys)
- [Editor schemas and offline lint](#editor-schemas-and-offline-lint)
- [`demo`](#demo)
- [Run tokens: the role table](#run-tokens-the-role-table)
- [The ownership fence](#the-ownership-fence)
- [Who may start work on a repository](#who-may-start-work-on-a-repository)
- [Change a shipped workflow](#change-a-shipped-workflow)
- [Loops](#loops)
- [Steering](#steering)
- [The scoper](#the-scoper)
- [The Routine CRD](#the-routine-crd)
- [Broker fields](#broker-fields)
- [The bridge's environment](#the-bridges-environment)

## Keys

YAML, the chart's `config` value, rendered to `/etc/agent-factory/config/config.yaml`. Unknown keys
fail the start, every problem is reported at once, and the file is a gate path: only a
human-authored pull request changes it. Source: `internal/factory/config/config.go`.

| Key | Holds | Default |
|---|---|---|
| `factory` | This factory's name, a DNS label such as `prod`: a repository is acted on only while its `.github/maku.yaml` gives it | Required |
| `repositories` | At most 20 entries, one per repository, names unique (case-insensitive); see the entry table below | Required |
| `control` | `{repository, issue}`: the issue whose `factory/stop` is the global stop, on a listed repository | `issue` 0: none |
| `intake.overlap` | `{mode, scoperEnforcement}`: [outcome-overlap detection]({{< relref "/docs/concepts/factory.md#outcome-overlap-detection" >}}) for issue, sponsored API and scheduled Tasks. `mode` is `off`, `shadow` or `enforce` (a bare YAML `off` reads as the string); `scoperEnforcement` independently selects scoper-confirmed refusal in `enforce` only. Unknown or duplicated keys are refused | `mode: off`, `scoperEnforcement: false` |
| `factoryLogin`, `agentsLogin` | The factory App's login (narration) and the agents App's (pull requests) | Required |
| `roomsURL` | `https://<host>` of the rooms UI, linked in comments | Required |
| `broker` | `url` (https only), `caFile`, `tokenFile` | Required |
| `github` | `appIDFile`, `privateKeyFile`; `mergerAppIDFile`, `mergerKeyFile` (both or neither; required once a class is live or shadow; equal to `appIDFile`, the merger is folded into the factory App and every `merge.mergerLogin` must be `factoryLogin`); `agentsAppIDFile`, `agentsKeyFile` (both or neither: the agents App, over the `runTokens.appIDFile` and `privateKeyFile` aliases, which may not name another App). Each App's permissions: [GitHub Apps]({{< relref "/docs/install/github-apps.md" >}}) | Required |
| `poll` | `issues`, `tasks`, `meter` (required, positive durations such as `"60s"`); `unserved` (optional duration for the unserved-label poller; `"0s"` turns it off); `projects` (optional positive duration: how often the leader mirrors umbrella issues; read at start) | `unserved`: `10m`; `projects`: `60s` |
| `unserved` | `{label, maxRepositories}`: factory-wide trigger label watched on installed-but-unserved repositories and served repositories with no `.github/maku.yaml` fence, and the installation repository cap above which the poller turns itself off with one warning | `label: factory/ready`, `maxRepositories: 50` |
| `projects` | `{label}`: the GitHub label that makes an issue a project. Each open issue carrying it in a served repository this factory owns is mirrored, with its sub-issue tree, into a [`Project`]({{< relref "/docs/reference/project-crd.md" >}}) object; the trigger label on such an issue is refused with `project_umbrella`. At most 50 characters, no comma, no leading or trailing space, and never a repository's `triggerLabel`. A `Factory` object's `spec.projects` replaces the file's. In the charts: `config.projects.label` on `maku-factory`, or `global.projects.label` on the umbrella, which fills it | Unset: projects are off and nothing is read |
| `defaults` | `dataClass`, `predictedClass` (`template` and `tier` were removed: a workflow names them) | Required |
| `triage` | `controlPercent` (0–100); every task takes the static `standard` tier (`classifierURL` was removed) | Required |
| `tiers` | Exactly `light`, `standard`, `frontier`; see [Triage]({{< relref "/docs/concepts/factory.md#triage-tiers-templates-classes" >}}) | `runUSD`, `taskUSD` from the token caps when `meter.prices` is set |
| `templates` | Deprecated in favor of `workflows.<name>.stages` (warns at load; refused from the next minor). `<name>: {roles, maxReviewRounds, reviewerModel}`; every template but a lone `triager` has an `implementer`; `reviewerModel` (a gateway logical name) needs a `reviewer` role. `solo` and `pair` are chosen by triage by class and tier, and a workflow's template replaces triage's; `trio` is refused. Once `runlore` or `api.internalPrincipals` is set, `investigate` is required as `{roles: [triager]}` | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}})' `solo`, `pair` and `investigate` where the file omits them; `reviewerModel` unset: the other tier's model |
| `caps` | `activeTasks`, `concurrentRuns`, `tasksPerDay` (past it a task is refused, and a project's task waits for the next day), `maxTextBytes` (≤ 14336), `awaitingHumanWIP`, `upkeepAwaitingHumanWIP` (0..`awaitingHumanWIP`, isolates routine PRs in `AwaitingHuman` while leaving non-routine queued tasks slot priority), `maxPendingMinutes` (5–480), `escalatedHours`, `preferRevisions` (a revision runs before new intake, caps still binding) | `maxPendingMinutes` 30, `escalatedHours` 168, `preferRevisions` false, `upkeepAwaitingHumanWIP` `max(1, awaitingHumanWIP / 2)` |
| `budgets` | `enforceTask`, `enforcePrincipal`, `factoryDailyUSD`, `upkeepDailyUSD` (`system:upkeep` daily cap for cron routines; `0` disables cron routine spend; manual runs charge `github:<login>` when `perPerson.enabled`, else `system:upkeep`), `humanDailyUSD` ([daily budgets]({{< relref "/docs/reference/budgets.md#daily-budgets" >}})), `perPerson: {enabled, dailyUSD}` ([per-person caps]({{< relref "/docs/reference/budgets.md#per-person-caps" >}})), each day positive (`upkeepDailyUSD` may be `0`). The token days `factoryDaily`, `humanDaily` and `perPerson.dailyTokens` load in this release only, ignored, each named in a startup warning | `enforceTask` true, `factoryDailyUSD` 42.50, `upkeepDailyUSD` `min(10.00, 0.25 * factoryDailyUSD)`, `humanDailyUSD` 8.50, `perPerson.enabled` false, `perPerson.dailyUSD` `humanDailyUSD` |
| `routines` | `{uiWrite}` (`bool`): when `true`, maintainers with GitHub write access can save routine bindings from the `/routines` Web UI into ConfigMap `agent-factory-routine-bindings` (counted by `maku_factory_routine_config_writes_total`). Cluster RBAC on `Repository` and `Routine` CRs stays read-only | `uiWrite: false` |
| `resume` | `maxPerTask` (1–5) | 2 |
| `scoper` | `nudgeAt`, `maxToolCalls` (`1 <= nudgeAt < maxToolCalls <= 200`): the [scoper](#the-scoper)'s tool-call bounds, written as its brief's first line, `<!-- agent-factory scoper nudgeAt=N maxToolCalls=M -->`, which stays first when the run is resumed. `planTier` (`light`, `standard` or `frontier`): the tier whose run caps the scoper runs at, and whose model unless its workflow names one (`maku install --print` writes `frontier`) | `nudgeAt` 25, `maxToolCalls` 40, `planTier` `light`, each defaulted alone |
| `meter` | `url`, `query`, `prices`, and the gateway's 429s from one source: `throttle.promQuery` (PromQL on `url`), or `logsURL` with `throttleQuery` (VictoriaLogs) | Required but `prices`; one 429 source, never both (`meter.throttle.promQuery and meter.logsURL with meter.throttleQuery: choose one`) |
| `runs` | `group`, `namespace`, `namePrefix`: where AgentRuns live; `gatewayIdentity: true` states that each portable run calls the model gateway with its own projected token (the run-controller's `model.mode: gateway`, [the gateway]({{< relref "/docs/install/gateway.md" >}})), so the meter prices it and `loops` or `workflows` model overrides and `split` are accepted; `harnesses`: the harnesses whose image the run-controller has (default `[openhands, opencode]`; `openhands` is always one), and a `defaults`, `evaluation` or label choice outside it is refused; `aliasPresets`: `{public: {<alias>: <preset>}, internal: {…}}`, the gateway preset behind each alias, which decides where [Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}) may run. `group` is `maku.ogenki.io`, the run-controller's: cloud-native-ref's `cloud.ogenki.io` was removed in v0.49.0 and is refused ([upgrading]({{< relref "/docs/operate/upgrading.md#the-xr-run-kind-and-octo-sts" >}})) | the run-controller's AgentRun (`maku.ogenki.io`, `agents`, `run-`); `gatewayIdentity` false |
| `tracing` | `otlpEndpoint`, `host:port` | Empty: tracing off |
| `api` | `listen` (the chart's `api` port is `:8082`), `humanIssuer`, `humanJWKS`, `clientIDFiles`; `groups: {admin, member}`, the two groups the API admits; `systemIssuer`, `systemJWKS` (both or neither), `systemPrincipals`; `systemIssuerMode` (`jwks`, the default, or `tokenreview`: the apiserver reviews each system token, for a cluster whose issuer the factory cannot reach, such as kind or k3d; it takes neither `systemIssuer` nor `systemJWKS`, requires `api.systemPrincipals`, and the chart binds `system:auth-delegator`); `systemRepositories: {<principal>: [owner/name]}`, the listed repositories each system principal may start runs on; `access: {links: broker, ttl}`, the broker's GitHub account links that resolve a human caller to their GitHub login (`links` must be `broker`, `ttl` at most 5m); `tls: {certFile, keyFile}`, both or neither: the API serves TLS 1.3 from that pair, re-read when it is renewed, and the broker's `factoryURL` becomes `https://` (the chart's `api.tls` writes it); absent, plaintext; `projectIDFile` and `sponsored`, see [sponsored principals]({{< relref "/docs/reference/sponsored-principals.md" >}}); `humanJWKS` is optional with an `https://` `humanIssuer`, whose discovery document names it; `preset` is `zitadel` (the default, today's token rules) or `generic`, any OIDC issuer, which needs `rolesClaim` (a claim name, or an RFC 6901 pointer such as `/realm_access/roles`) and takes `tokenUse` (`id`, the default: the broker forwards the human's ID token, whose `aud` holds one of `clientIDFiles`' ids; or `access`, with `audience` or `audienceFile`, which `sponsored` needs too, in place of `projectIDFile`) and `sponsoredClientClaim` (`generic` only: the claim naming a sponsored token's client, one of `cid` (Okta), `appid` (Entra), `azp` or `client_id`; `azp` or `client_id` naming another client still refuses) | Required but `groups`, `access` and the system keys; `groups` defaults to `agents-admin` and `agents-member`, the broker's values. Without `access` every human run is refused |
| `runlore` | `listen`, `tokenFile`, `minConfidence` (0–1], `dailyCap`; `repository`, the listed repository its issues and tasks go to | Required but `repository`, which defaults to the first entry |
| `sandbox` | `suspend: {enabled}`: a run `POST /v1/runs` starts in an attended room gets `spec.suspendable: true`, which lets the room broker suspend it while its approval waits on an idle room (the broker's `suspend` config). Fixed on the claim at create | `enabled` false |
| `loops` | `<workflow>: {ask, plan, tests, search, review, stallSteps, continuations, judge, scope, split, models}`, keyed by a workflow or `default`; see [Loops](#loops) | `default`: `{ask: true, review: true, stallSteps: 80, judge: none}` |
| `workflows` | `<name>: {budget (light, standard or frontier), stages (up to 8 ordered stages), stepUp, description (≤ 120 bytes), effort, models, overrides ([a shipped workflow's](#change-a-shipped-workflow))}` or the legacy bundle `{template, tier, checks, loop, escalation}`; a workflow sets `stages` or the legacy keys (`template`, `tier`, `loop`, `checks`), not both. `none` is an adopted pull request's (no run) and takes no other key. In `stages`, the list is linear (`scoper` → `tester` → `implementer` → `reviewer`, then any custom `read` role declared in `roles`) with exactly one `implementer`: `scoper` takes `split: {maxParts: 2–5}` and `gate: {when: plan-first}`; `tester` takes `when: repository.testFirst` (without it, every public task runs the tester, and the repository must set `merge.contractCheck`); `implementer` takes `checks`, `search`, `stall`, `judge` (`evidence` or a judge alias) and `maxRounds` (0–5); `reviewer` takes `maxRounds` (0–5): how many times that role may ask for changes, or end without a verdict, before the task goes to a maintainer. Each role's rounds are its own. `stepUp` names the one workflow a failed run steps up to on a verified failure (`quick` → `standard` → `careful` in the shipped ladder; `careful` names none); it cannot name itself, `none`, a cycle or a lower-ceiling workflow, and is mutually exclusive with `escalation`. `effort` and `models` are per-role overrides for a non-implementer role (built-in or declared in `roles`; the scoper takes the `triager`'s when it has none of its own): absent effort is the harness's `high`, while a set value reaches the claim as `spec.effort` and the harness as `LLM_REASONING_EFFORT`; an absent model keeps the tier's model, then the loops row's public provider override. An internal run's model override is `tier-light`, `tier-standard` or `tier-frontier`, never a provider alias. Model overrides need `runs.gatewayIdentity`. The map's old name and a workflow's `testFirst` are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#workflows-name-what-runs" >}})) | The [shipped workflows]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}) in the list form, for each workflow and each key the file [leaves out](#change-a-shipped-workflow) |
| `roles` | `<name>: {capability, model?, effort?, brief}` (at most 16): custom roles declared by the platform, each named like a workflow (lowercase DNS-like persona, never a built-in role). `capability` binds one of the closed profiles (`read` → `reviewer` read-only token; `tests` → `tester`; `write` → `implementer`); custom roles may bind `read` only (`tests` and `write` are reserved for the built-in tester and implementer). `brief` is a relative path under the factory's configuration directory (e.g. `roles/security-reviewer.md`, projected via the chart's `roleBriefs` value), read at load, at most 16 KiB; path traversal and symlinks escaping the config directory are refused | None: built-in roles only |
| `evaluation` | `{controlPercent (0–100), mode (observe or apply), treatment, treatmentHarness, treatmentModel, treatmentRoles}`: the team evaluation's control cohort of tasks with no pinned workflow (a class label is no pin), whether a recommended workflow is only recorded or used, and the workflow the treatment cohort runs on a task on the repository's default (a defined workflow other than `none`, else refused). Hashed apart from `triage.controlPercent`. `mode` governs the scoper's recommendation only: a workflow's `escalation` steps under `observe` too. `treatmentModel` (a gateway alias) puts the treatment cohort's `treatmentRoles` (default `[implementer]`) on that alias and changes nothing else, frozen as `status.profile.model` at triage, with `modelSource: treatment` on the runs; a provider alias reaches public tasks only. It is the measurement's one variable: refused beside `treatmentHarness` or `treatment`, and `treatmentRoles` without it is refused | `controlPercent` 0: no cohort; `mode` `observe` |
| `mergeGuardrails` | `{protectedFiles, mandatoryChecks, maxPatchFiles, maxModifiedLines, maxPerDay, auditEvery, maxGrantLifetime}`: central bounds every resolved policy gains. `protectedFiles` defaults to `^\.github/`, `^\.policy\.yml$`, `^CODEOWNERS$`; caps default to 10 files, 300 lines and 5 per day. A policy cap above one is clamped; an explicit binding raise is `GuardrailMismatch`; an unset cap inherits it. `minPromotionEvidence` was removed: set `evidence` on each `MergePolicy` | Defaults as listed; `auditEvery` 5 (2 to 10): how often a live prose policy [asks a maintainer]({{< relref "/docs/reference/merge-policies.md#the-audit" >}}); `maxGrantLifetime` 2160h (90 days) |
| `policyManagement.stage` | `read`, `simulate` or `manage`: how far repository-file management is rolled out. `read` observes the file, `simulate` adds structural/fixture simulation and dual evaluation, `manage` adds repository authority, approval memory and promotion. Legacy switch blocks are refused; see [upgrading]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}}) | `manage` |
| `policyManagement.operators` | GitHub logins who decide promotion exceptions; read by the broker | None: no exception can be approved |
| `gitops` | `{repository, path, branch?}`: one GitHub repository and manifest file where policy-change pull requests are opened. Used by `maku policy pause/resume` and promotion; rollback drills revert a merged PR in its own repository. `branch` defaults to `main`. Maku never merges those pull requests | Unset: print the manifest edit or `gh pr create` command instead of opening a PR |
| `facts` | `{finalSpend}` (`bool`): a terminal task requeues once after its last run settles and posts one final-spend fact to its room. `false` leaves an ended run at the cost last read while it ran | `finalSpend: true` |
| `brief` | `{ciEvidence}` (`bool`): a revision brief quotes, fenced as untrusted data, the open change requests' comments and the failing checks' annotations | `ciEvidence: false` |
| `hardening` | `{mode, minAuthorTrust, blockedUsers, labelAllowlist, layers, drills, agentGuard, enforceOutputs, publisher, applier, repositories}`: the [untrusted-input hardening]({{< relref "/docs/concepts/hardening.md" >}}) track; `mode` is `off`, `audit` or `enforce`, and a repository may only make it stricter | `mode: off` |
| `skillScan` | `{enabled, image, namespace, serviceAccount, runtimeClassName, maxConcurrent, timeout, maxInputBytes, isolation}`: static [skill security scan]({{< relref "/docs/use/learning/skill-security-scan.md" >}}) of pull requests changing `.agents/skills/` via a one-shot Job (static only; `skillScan.model` is refused as unknown). When `enabled: true`, `image` is required and must be pinned by digest (`name@sha256:<64 hex>`); `namespace` (DNS-1123 label; empty uses the factory's `POD_NAMESPACE`), `serviceAccount` (DNS-1123 label), `runtimeClassName` (optional sandboxed RuntimeClass), `maxConcurrent` (`1`–`4`), `timeout` (`30s`–`10m`), `maxInputBytes` (up to `8 MiB`), `isolation` (`cilium` or `networkpolicy`) | `enabled: false`; effective defaults: `serviceAccount: maku-skill-scan`, `maxConcurrent: 2`, `timeout: 180s`, `maxInputBytes: 4 MiB`, `isolation: cilium` |
| `skills` | `{trustedSources: [{repo, ref?, path?}]}` (at most `8` sources, unique per case-insensitive `(repo, path)`): public repositories whose skills a `skill: generate` drafting run may adapt, pinned to a commit when the draft starts. `repo` is `owner/name` (private repositories are never read even if listed); `ref` is a branch or tag (1–128 chars, no `..`, `//`, or trailing `/`; empty uses the default branch); `path` is a relative directory path (≤ 256 bytes, no empty, `.` or `..` segments; empty uses the root) | Empty: no trusted skill sources |
| `runTokens` | `{enabled, perRun}` (`bool`s): `enabled` mints run git tokens from the agents App, and `perRun` (required with it) gives each run its own token | Both `false` (implied by `demo`) |
| `outcomes` | The task outcomes this factory offers, from `change`, `plan-first`, `review` and `report` | `[change]` |
| `mergeDefaults` | The `merge` settings a repository omits, key by key; each top-level key is taken whole, so a set list or breaker replaces the default's | None |

Each `repositories` entry:

| Key | Holds | Default |
|---|---|---|
| `name` | `owner/name` | Required |
| `maintainers` | GitHub logins that may label, retry and review on this repository; never a bot | Required |
| `triggerLabel` | The start label, `factory/ready` | Required |
| `access` | `{start: maintainers \| write}`: who may start a task. `write` lets anyone GitHub lets write start one, from a label, a hand-off or Slack, and charges it to them; it takes effect only with `budgets.perPerson.enabled` and `budgets.enforcePrincipal`, and until then a writer's label is answered `access_start_inactive`. Approving a plan, merging, `/factory retry` and the settings stay with `maintainers` | `maintainers` |
| `runtime` | `{image, size}`: the implementer, tester and reviewer runs' image and size. `image` replaces the OpenHands harness image: built `FROM` it, pinned by digest (`name@sha256:<64 hex>`), and under the run-controller's `runtime.allowedImages` (chart `runController.runtime.allowedImages`), or the run is refused; an OpenCode run takes none. `size` is `small`, `medium` or `large` (2, 4 or 8 CPU; 4, 8 or 16 GiB). `services` (`postgres`, `redis`) are loopback-only sidecars, empty at each run's start, that the checks reach through `DATABASE_URL` (`postgres://maku@127.0.0.1:5432/maku`) and `REDIS_URL`; each needs its image on the run-controller (chart `runController.images.postgres`, `.redis`). The network stays `checks.egress`'s named profiles | The harness image, `small`, no services |
| `classes` | `<name>: {live, shadow, author: {adopt: {logins, branches}}, releaseAgeCheck, allowedFiles, protectedFiles, modifyOnly, maxPatchFiles, maxModifiedLines, diffShape, proof: {kind: rendered, check, workflow, allow}, holdoutChecks, requires, oracle: {probe: dead-links, workflow, maxFindings ≤ 16}, maxPerDay, monitor: {oracleRuns, flux: {source, within}, followUpWindow}}`; `requires` names up to 4 stages (`plan`, `tests`, `judge`, `review`) added to any workflow touching the class's paths and never removes a stage (`tests` requires `tests.paths` and `merge.contractCheck`, else the gate hands off as `required_stage_missing`); `oracle` needs `holdoutChecks`, `diffShape: links-only`, `modifyOnly: true`, a non-empty `allowedFiles`, and, when `maxModifiedLines` is set, `maxModifiedLines >= 2 x oracle.maxFindings` (a retarget changes two lines); `live` and `shadow` never both; every `live` or `shadow` class needs `allowedFiles` or `diffShape`; `allowedFiles` patterns anchored `^…$`; `author.adopt` and the semver shapes: see [adopted classes]({{< relref "/docs/concepts/factory.md#adopted-classes" >}}); `docs-links` holds `diffShape: links-only` built in; class names `review` and `skill` (reserved for skill requests) and workflow fields (`checks`, `testFirst`, `harness`, `harnessAllowed`, `escalation`) are refused ([upgrading]({{< relref "/docs/operate/upgrading.md#merge-policies-removals" >}})); see [merge policies]({{< relref "/docs/reference/merge-policies.md#a-binding" >}}) | Required when not served from a `Repository` |
| `checks` | `{egress: [profiles]}`: what a run of a repository that declares checks requests beyond `github`, at most 4 of `pypi`, `npm`, `golang`, `crates`, `maven` (Maven Central and Gradle's plugin portal and distributions, for the Maven and Gradle wrappers), plus `mise-java.jdx.dev` during the install only, `node` (`nodejs.org` and `unofficial-builds.nodejs.org`, where `mise` installs precompiled glibc and musl Node binaries). The repository's `.github/agent-checks.yaml` never names egress | None: github only |
| `merge` | `requiredChecks`, `verifyChecks`, `leakScanCheck` (in both lists), `contractCheck` (the job that runs a task's test contract: not one of `requiredChecks`, and set whenever the repository sets `workflow.testFirst`), `policyBotLogin` (required with `policyBot: true`), `policyBot` (true routes the gate through policy-bot, an opt-in; unset is false, so `maku/merge-gate` is the status branch protection requires, which needs `gateStatus`), `gateStatus` (posts the gate's verdict as the commit status `maku/merge-gate` on the pull request; unset is true; `demo` requires it), `configCheck` (controls the `maku/config` commit status on pull requests: `advisory`, the default when unset, posts only when a factory configuration file changes; `required` posts on every pull request head so a repository ruleset can require it), `mergerLogin` (bots), `autoRevert` (optional, false: on, the merger merges a green revert only at the head GitHub created), `paused` (optional `{reason}`: every automatic policy decision waits `paused`, approve-to-merge still works; remove it to resume), `maxPerDay` (the repository's auto-merges a day; unset inherits the guardrail's cap; `autoMergesPerDay` is refused), `fixRuns`, `checkReruns`, `verifyFor`, `revertWindow`, `awaitingCIFor`, `breaker: {window, maxReverts, maxFollowUps, recoverAfter}`, `approvalReuse` (`{sameFiles, ciFixPaths, maxLines, maxPushes}`, needs `approveToMerge`: carries a maintainer's approval of head A to a descendant head B when `sameFiles: true` and every path changed in A..B was already changed in base..A, or when a CI-fix run changed only paths matching a `ciFixPaths` RE2 pattern (a pattern that matches a gate path is refused); `maxLines` 1–400 caps the lines added and deleted in A..B, `maxPushes` 1–5 how often one approval carries; see [approval reuse]({{< relref "/docs/reference/merge-policies.md" >}})), `approveToMerge` (`awaitingCIFor` optional, 24h when omitted, `0s` for no bound; `maxFollowUps` and `recoverAfter` optional, 0 is off; `recoverAfter` below `window`; `approveToMerge` optional, false is off: on, a maintainer's `APPROVED` review of an agents pull request's current head arms the merger. It acts only when a class of any configured repository is live, shadow or monitored (factory-wide, as the merger key is): with none, the task hands off `merge_gate_off` before the approval is read) | Required |
| `workflow` | `{default, testFirst, stepUp}`: `default` is the workflow a task runs when no label and no source names one (`standard` when unset; `none` is refused); `testFirst: true` starts every public task whose workflow's row sets `tests` with the tester and needs `merge.contractCheck`; `stepUp` (`auto`, `ask`, `off`; default `auto`) controls whether a failed task steps up automatically, waits with a deeper-run offer, or skips step-up. The repository's own file may set `default`, `testFirst` and `planGate`, and [wins](#a-repository-picks-its-workflow) | `standard`; no tester; `stepUp: auto` |
| `routines` | `[{name, mode, paused?, cron?, on?, repoPrompt?, skill?, workflow?, dataClass?, probeWorkflow?, probeArtifact?, probeFile?, probeAuthor?, oracleClass?, protectedPaths?, egress?, maxOpenPRs?, maxCostUSD?, cooldown?, maxFindings?, breaker?}]`; `mode` is `propose`, `draft`, `pr`, or `disabled`; binds a `Routine` ([The Routine CRD](#the-routine-crd)), tightening bounds only (`OverRoutine`, `MissingRef`, `DefinedTwice` against `schedules[]` or `agent-factory-routine-bindings`) | None; `repoPrompt` `true` |
| `schedules` | Deprecated: still read, with a `Deprecated` condition on the `Repository`. Convert it to `routines` with `maku config migrate` | None |

`api.repositories`, the run-request API's allowlist, is the entries' names.

## Editor schemas and offline lint {#editor-schemas-and-offline-lint}

The site publishes a JSON Schema for each file a repository or platform team writes by hand. Point
your editor's YAML language server at one and it completes keys and flags a typo as you type:

| File | Schema |
|---|---|
| `.github/maku.yaml` | [`/schemas/v1alpha1/maku.schema.json`](/schemas/v1alpha1/maku.schema.json) |
| `.github/agent-checks.yaml` | [`/schemas/v1alpha1/agent-checks.schema.json`](/schemas/v1alpha1/agent-checks.schema.json) |
| A `Repository` manifest | [`/schemas/v1alpha1/repository.schema.json`](/schemas/v1alpha1/repository.schema.json) |
| A `Routine` manifest | [`/schemas/v1alpha1/routine.schema.json`](/schemas/v1alpha1/routine.schema.json) |

```yaml
# yaml-language-server: $schema=https://maku.build/schemas/v1alpha1/maku.schema.json
factory: prod
```

`maku repo lint [--base REF] [--json] [DIR]` checks the same files offline, plus steering notes and
upkeep prompts, and with `--base` says what the change does ([CLI]({{< relref "/docs/reference/cli.md" >}})).
On a pull request the factory posts the same check as the `maku/config` status (`merge.configCheck`).

## `demo`

`demo: true` labels a factory on a laptop cluster: no OIDC issuer, one GitHub App, and a meter only if
you give it one (`task demo` does: a one-day store in the cluster). The broker keeps TLS: the umbrella chart generates its CA. Absent, every rule is production's. Under `demo: true`, `Validate`
changes exactly this:

| Rule today | Under `demo: true` |
|---|---|
| `meter.url`, `meter.query`, and a 429 source (`meter.throttle.promQuery`, or `meter.logsURL` with `meter.throttleQuery`) required | optional. If any is set, the existing rules apply. If `meter.url` is empty, any USD cap (`meter.prices`, sponsored USD ceilings, `split.familyUSD`, tier `runUSD` or `taskUSD`) is refused: `demo: %s needs a meter, and the demo has none` |
| `roomsURL` must be `https://` | `http://localhost[:port]` and `http://127.0.0.1[:port]` also accepted |
| `api.humanIssuer`, `api.humanJWKS`, `api.clientIDFiles`, `api.groups.*` required | optional, and must all be empty (no group default is applied): `demo: the factory API takes no human tokens` |
| `api.access` optional | must be unset: `demo: api.access needs an identity provider` |

`demo: true` also requires `merge.gateStatus: true` on every repository.

Without policy-bot (`merge.policyBot` unset or false, the default) a
repository needs `merge.gateStatus` left on, since `maku/merge-gate` is then the status branch
protection requires (see [Branch protection for the merge gate]({{< relref "/docs/concepts/factory.md#branch-protection-for-the-merge-gate" >}})),
and `merge.policyBotLogin` may be empty (a value that is set must still be a bot login). Every live
class of the repository then needs `allowedFiles`: policy-bot's gate-path human row is not there,
and nothing else keeps a gate path from merging. `merge.policyBot: true` opts back into policy-bot.

**A gate path is never the gate's to merge, approval or not** (policy-bot's S9, kept without it).
With `merge.policyBot: false`, the gate paths are the `protectedFiles` of every class of the
repository, where the `.policy.yml` gate list moves: the central config's classes and, for a
repository whose [merge policy]({{< relref "/docs/use/automation/merge-policies.md" >}}) is authoritative, every class and every `any`
branch of its policy. Under `approveToMerge`, a maintainer's approval arms the merge without the
class's own conditions, so the gate reads the approved head's diff for this one rule, and checks it
once over the final decision, so no `any` branch can arm an approval over a gate path. A change to
a gate path, or a rename from one, is handed off as `gate_path` and stays a human merge on GitHub. `allowedFiles` still bounds what a class arms on its own, not
what a maintainer approves.

**The demo runs on one GitHub App.** A production install runs two or more ([GitHub
Apps]({{< relref "/docs/install/github-apps.md" >}})). `github.mergerAppIDFile` and `github.mergerKeyFile` may name
the factory App's own files (the chart's `apps.merger.mode: factory` writes them) (`github.appIDFile`, `github.privateKeyFile`): the merger connection
then signs with the same key, and a shadow or live class still has its merger. That one App needs
the union of every permission asked on the demo's behalf, as one list: `actions: write` (optional,
for check re-runs), `checks: read`, `contents: write`, `issues: write`, `metadata: read`,
`pull_requests: write`, `statuses: write`. It covers the factory App's own set (contents read,
issues write, pull_requests write, metadata read), the merger's (checks read, statuses read,
contents write, pull_requests write, metadata read, plus the optional actions and issues writes
and `statuses: write` for the gate's verdict) and the run tokens' (the write token: contents write,
pull_requests write, metadata read; the read token: contents, pull_requests, issues, checks,
actions and metadata read). `statuses: write` is the merger's alone: the run tokens do not ask for
it, since one App backs every run and a run that could post a status could forge `maku/merge-gate`.
A token minted for a narrower profile asks for a subset, which an App holding the union grants.

**Per-run tokens (the only tokens the factory writes).** `runTokens.perRun`
(with `runTokens.enabled`, or the demo's factory App) gives every run its own token, which the
run-controller mounts whenever `runController.gitSecret` is empty. `runTokens.enabled` mints from the
agents App (`github.agentsAppIDFile` and `agentsKeyFile`, which the chart's
`apps.agents.existingSecret` writes), and is refused without `perRun` or without both files. The
shared `agent-git` and `agent-git-read` writer is removed; a laptop's one PAT
(`runController.gitSecret`, demo-only) is the only shared token left:

![`demo`. factory (minter); GitHub; runs namespace; run-controller; harness; loop; factory (minter) to runs namespace: create the AgentRun (the leader mints at once, a follower leaves it to the leader); factory (minter) to GitHub: installation of owner/repo; a token on repo alone, the role's permissions; and 8 more](/images/diagrams/docs-reference-config-demo.svg)

- **Only the leader mints.** The replica that creates a run mints its first token at once when it
  is the leader; on a follower the leader mints at its next 30-second pass. So no two replicas
  ever hold a token for one run.
- **The token** is minted from the App the config names for the run's one repository (its
  installation is looked up per repository, so runs may span owners), with exactly the
  permissions the role table below gives the run's role under its `safe-outputs` annotation. A run
  created without that annotation mints under the repository's live enforced set, which can only
  narrow the token. A reply granting anything else is revoked and refused (`scope_mismatch`).
- **Only runs the factory accounts for get one:**
  - a run naming a live Task on the same repository (its role is checked against the table only:
    a Task drives several roles);
  - an API run holding a reservation in today's or yesterday's ledger, whose recorded repository
    and role the claim must match: the minter trusts what admission recorded, not the claim.

  Anything else is refused once (`maku_factory_run_token_refusals_total{reason}`: `unbound_task`,
  `unbound_api`, `repository_mismatch`, `role_unknown`, `role_mismatch`) and its run waits Pending.
  A reservation from before this release names no repository: its run is refused `unbound_api`.
- **The run-controller** starts a pod only on a Secret that is the factory's (its labels and an
  ownerReference to that very run), holds a token, and has over 5 minutes left. Otherwise the run
  waits Pending with reason `SecretMissing` or `SecretExpiring`. A running pod is never stopped for
  a later expiry.
- **Suspended runs** are not refreshed; they are re-minted when they leave `Suspended`.
- **At the run's end** the harness revokes its token after the checkpoint push
  (`GIT_TOKEN_REVOCABLE=1`), and the factory revokes the token it holds and deletes the Secret.
- **The factory never reads a Secret** in the runs namespace: see
  [security]({{< relref "/docs/reference/security-controls.md#the-factory-writes-run-token-secrets-it-cannot-read" >}}).

## Run tokens: the role table

The per-run minter gives each run a token scoped to the run's one repository, with the
permissions its role gets from one table, `minter.Roles` (`internal/factory/minter/roles.go`). The
scoper's runs mint as the triager. "Once enforced" reads the run's own
`agents.ogenki.io/safe-outputs` annotation, written when the run is created: a type the factory
publishes for the run takes the matching write away from the sandbox role. The table below is
generated from the code (`go test ./internal/factory/minter -run TestDocsTable -update`). No role
holds `statuses`, `workflows`, `administration`, `checks: write` or `actions: write`, and only the
publisher holds `issues: write`. Runs mint from it under `runTokens.perRun` (above); the shared
run tokens ignore it.

<!-- roles:begin -->
| Role | Permissions | Once enforced |
|---|---|---|
| implementer | `actions: read`, `checks: read`, `contents: write`, `issues: read`, `metadata: read`, `pull_requests: write` | `pr`, `comment`, `labels`: `pull_requests: read`; `push`: `contents: read` |
| tester | `actions: read`, `checks: read`, `contents: write`, `issues: read`, `metadata: read`, `pull_requests: read` | `push`: `contents: read` |
| reviewer | `actions: read`, `checks: read`, `contents: read`, `issues: read`, `metadata: read`, `pull_requests: read` | none |
| triager | `actions: read`, `checks: read`, `contents: read`, `issues: read`, `metadata: read`, `pull_requests: read` | none |
| publisher | `contents: read`, `issues: write`, `metadata: read`, `pull_requests: write` | `push`: `contents: write` |
<!-- roles:end -->

The public-only check runs at start-up and on each labelled issue, so a repository made private
after start-up is caught only when an issue is labelled.

**The single-repository shape is removed** (v4 step 8): a file with a top-level `repository`,
`maintainers`, `triggerLabel`, `controlIssue`, `classes`, `merge` or `schedules` fails the start,
naming each key. Serve the repository from a `Repository` object; `maku config migrate` still reads
the old file and writes it ([upgrading]({{< relref "/docs/operate/upgrading.md#the-single-repository-config" >}})).

**Each repository has its own GitHub connections**, the factory App's and the merger's, one pair
per entry; a repository either App is not installed on is refused alone: it is not served, its `Repository`
reports `Connected=False` (`WiringFailed`), the others are served, and the factory retries every
minute until the App is installed. Each entry has its own issue
poller, and a task only ever reads and writes its own repository through its own pair. The daily
auto-merge cap and the breaker count that repository's merges only.

## The ownership fence

A repository is this factory's only while `.github/maku.yaml` on its default branch names
it, so two clusters never take the same issue. Maku also reads its former name,
`.github/agent-factory.yaml`, until v0.80 ([the rename]({{< relref "/docs/operate/upgrading.md#the-chart-and-file-rename" >}})).

```yaml
# .github/maku.yaml: make it a policy-bot gate path
factory: aws-0
```

Every replica reads each listed repository's file at start and every 5 minutes, with the factory
App. Absent, unparsable (the file names the factory with `factory: <name>`, and may also hold
`mergePolicies`, a [`workflow`](#a-repository-picks-its-workflow), [`releases`](#a-repository-publishes-releases), and a [`hardening`]({{< relref "/docs/concepts/hardening.md#the-repositorys-hardening-block" >}}) block, none of which
decides ownership) or naming another factory, the repository
gets no trigger-label or revert intake, no orphan scan, no routines or schedules, no RunLore issues
(`409 repository_not_owned`), no API runs (`409 repository_not_owned`) and no merges (gate step
`not_owned`, a human merges). Stop labels and the control issue still work. A read that fails keeps
the last answer for 15 minutes, then the repository counts as not owned until a read succeeds.
`maku_factory_repository_owned{repository}` shows the state.

## A repository picks its workflow

A repository chooses among the platform's workflows in its own file:

```yaml
# .github/maku.yaml
factory: aws-0
workflow:
  default: careful   # one of the platform's workflows
  testFirst: true    # public tasks write their tests before the code
  planGate: auto     # a Plan first task does not wait for your approval
```

For each key, this file wins over the platform's `Repository` (`spec.workflow`). A maintainer's `workflow:` label
still wins for one issue.

| Key | Takes | Refused when |
|---|---|---|
| `default` | A workflow this factory defines | It defines none of that name |
| `testFirst` | `true` or `false` | It is `true`, and the platform set no `merge.contractCheck` for the repository |
| `planGate` | `ask` (the default: a Plan first task waits for your approval before any code) or `auto` | It is anything else |

- **The money stays with the platform.** `budget`, `stepUp`, `planGateHours` and `small` are refused here. A
  repository that picks `careful` still stops at the budget its `Repository` sets. Where the platform set none, a
  task may spend what `careful` allows.
- **The pull request says what changes**, in its `maku/config` status: "Default workflow: standard to careful. A task
  may now spend up to $13.60 instead of $5.10." A choice this factory does not offer fails it, with the workflows it
  has. `maku repo lint` cannot see that one: it runs offline. A commit is checked once: push again after the platform
  adds the workflow.
- **It is live within five minutes of the merge.** The repository's page then says so, under **Workflows**: "Default
  workflow: careful, from .github/maku.yaml".
- **A block with a fault keeps the last good one**, and never changes who owns the repository. The `Repository`'s
  `ConfigValid` condition says what is wrong.

## A repository publishes releases

A repository whose releases other repositories use, such as an image, a chart or a package, says which of its tags
are versions:

```yaml
# .github/maku.yaml
factory: aws-0
releases: "v*"   # v1.4.0 and v1.4.0-rc.1, not chart-1.4.0
```

In a [project]({{< relref "/docs/concepts/projects.md" >}}), an issue of another repository that comes after one of
this repository's then waits for a version that has its changes. Without the key, a merge is enough.

- **The pattern** is matched against the whole tag: `*` is any text without a slash, `?` is one character, and `[0-9]`
  is one of a range. A regular expression is refused.
- **Tags, not GitHub releases.** A release candidate is a version like any other.
- **The checks of the version must pass.** Maku reads them, and the tags, with the App that merges: the
  [merger App]({{< relref "/docs/install/github-apps.md#the-optional-merger-app" >}}), or the factory App in its
  place. A factory that has neither sees no version.
- **It is live within five minutes of the merge**, and the pull request's `maku/config` status says what changes. A
  pattern with a fault keeps the last good one, and never changes who owns the repository.

## Who may start work on a repository

| Path | Bound to | GitHub check |
|---|---|---|
| Trigger label | The poller's repository; the labeller in that entry's `maintainers` | The labeller has `write` or higher on it; no answer leaves the label for the next poll |
| `factory/revert` label | The labelled pull request's task, on the poller's repository | Same as the trigger label |
| `/factory retry` | The escalated task's repository; the commenter in that entry's `maintainers` | Same as the trigger label |
| Routine / Schedule | The entry that lists it | None: the config is the requester |
| Manual routine run (`maku routine run`, UI, API) | `repository`, in the list; `routine` bound on it | The human has `write` or higher and is in `maintainers` |
| RunLore | `runlore.repository` | None: the config chooses, not the caller |
| `POST /v1/runs`, roomless | `repository`, in the list | The human has `write` or higher on it, admins included; a system principal needs it in `api.systemRepositories` |
| `POST /v1/runs` with `roomRef` (broker `start_run`, a fork's runs) | The room's `spec.repository`, else `400 repository_differs_from_the_room` | As roomless |
| `POST /v1/runs` with `resumeBranch` | The branch's newest run's repository and its room's, else `400 repository_differs_from_the_branch` | As roomless |

The `write` check resolves the token's subject to the caller's GitHub login through their
[GitHub account link]({{< relref "/docs/install/github-link.md" >}}), read from the broker (`api.access.links: broker`), then asks
GitHub with the factory App; both answers are cached for
`api.access.ttl`. A caller with no GitHub link, a lookup that fails, or a factory without
`api.access` is refused `403 repository_permission`. Metrics carry a `repository` label whose
values are the listed names only, anything else `other`.

## Change a shipped workflow

An entry named `quick`, `standard` or `careful` needs only the keys you change. Each key you leave out
comes from the [shipped workflow]({{< relref "/docs/concepts/factory.md#the-shipped-workflows" >}}), so a
release can improve it. This puts the scoper and the reviewer on another model, and keeps the plan, the
split, the code search and the judge of `careful`:

```yaml
workflows:
  standard:
    models: {reviewer: gemini-standard}
    effort: {reviewer: medium}
  careful:
    models: {scoper: gemini-standard, reviewer: gemini-standard}
    effort: {scoper: low, reviewer: medium}
```

| You write | You get |
|---|---|
| `description`, `budget`, `stepUp`, `models` or `effort` | The shipped workflow with those keys changed. `models` and `effort` change role by role |
| `stepUp: none` | The shipped workflow without its step-up |
| `escalation` | The shipped workflow with your `escalation` in place of its step-up |
| `overrides` | The shipped workflow with those settings of its stages changed (below) |
| `stages`, or the older `template`, `tier`, `loop` or `checks` | A workflow complete as you write it: nothing comes from the shipped one |

A budget that leaves a shipped step-up pointing at a cheaper workflow is refused, and the message says
what to set.

`overrides` changes settings stage by stage:

```yaml
workflows:
  careful:
    overrides:
      implementer: {judge: none}      # no judge
      reviewer: {maxRounds: 3}
      scoper: {split: {maxParts: 1}}  # plan, but never split
```

| Stage | Settings |
|---|---|
| `implementer` | `checks`, `search`, `stall`, `judge` (`evidence`, a judge alias or `none`), and `maxRounds` (1–5), the rounds its judge may start |
| `reviewer` | `maxRounds` (0–5) |
| `scoper` | `split.maxParts` (2–5, or 1 to never split) |

To add or remove a stage, write `stages`. `overrides` is refused beside `stages`, for a stage the workflow
does not have, and in a workflow of your own.

The Workflows page writes such an entry for you, with what it does to the cost of a task
([Try a change]({{< relref "/docs/reference/web-ui-settings.md#try-a-change" >}})).

`maku workflow show` prints every setting of a workflow, and whether it is yours or comes from Maku:

```console
$ maku workflow show careful --config factory.yaml resources/*.yaml
careful, up to $13.60
  description                Planned first, judged before review. For wide or unclear tasks.   shipped
  budget                     frontier                                shipped
  models.scoper              gemini-standard                         yours
  effort.scoper              low                                     yours
  stages                     scoper, tester, implementer, reviewer   shipped
  ...
```

Before an upgrade, run it from the new release with `--since` and the release you run now: it prints only
the shipped settings that change, with the old value and the new one.

## Loops

Each entry under `loops` configures a workflow's stage switches, loop policy, split budget,
built-in tools, and public model overrides: `<workflow>: {ask, plan, tests, search, review,
stallSteps, continuations, judge, scope, split, models}`. One row is shipped, `default`
(`{ask: true, review: true, stallSteps: 80, judge: none}`): `quick`, `standard` and `careful` set
these in their stages.

A row can still change them:

| The row | What it does to a shipped workflow |
|---|---|
| `loops.<workflow>` or `loops.default` with only `models` | Changes the models, nothing else |
| `loops.default` with `stallSteps`, alone or beside `models` | Also sets after how many steps a run that commits nothing ends, in every workflow that has the stall rule, the ones written as `stages` included |
| Any other row, the workflow's own or `default`'s | Replaces the workflow with the older form, which reads the row. `maku config validate`, `maku workflow show` and the factory's log name what is lost |

In place of a row of the last kind, write `workflows.<name>.overrides` ([above](#change-a-shipped-workflow)):
the row will be refused together with `templates`.

### Row resolution and inheritance

Rows are keyed by a workflow name or `default` (every workflow without its own row); a row named
after a class is refused. A task reads its workflow's `loop`, else the row named after its
workflow, else `default`'s. A workflow you write as `stages` takes its settings from them: its row may
hold `models` only, and any other key is refused.

A row inherits each key it leaves unset from `default`'s (WF10): `models` role by role and tier by
tier, `split` whole, and any key the row sets (`ask: false`, `plan: false`, `review: false`,
`scope: off`, `search: false`, and `judge: none` included) is its own. Where the workflow reads the whole
row, the factory warns at load about each key the row inherits, and when that switches its loop policy on.

### Stage switches

- `ask` (`bool`) switches on the acceptance guard at intake.
- `plan` (`bool`) is the stage switch for the scoper (`plan: true` is `scope: scoper`,
  `plan: false` is `scope: off`; contradicting `scope` on the same row is refused, while
  `scope: steering` keeps its own value).
- `scope` (`off`, `steering`, `scoper`; unset is `off`, and a bare `off` in YAML reads as `off`)
  picks the workflow's [steering](#steering) or [scoper](#the-scoper). It is never part of the
  loop policy, so `{scope: steering}` alone switches no loop on.
- `review` (`bool`) resolves the template for a workflow that names none (`pair` when `true`,
  `solo` when `false`) and is refused if it contradicts a workflow's explicit template.

Rows that set none of `ask`, `plan`, and `review` resolve as before (`plan` from `scope`, `review`
from the workflow's template, `ask` from the scoper). None of `ask`, `plan`, `review`, `scope`,
`search`, `tests`, `split`, or `models` switches the loop policy on.

### Loop policy

A row switches the workflow's
[loop policy](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-10-21-loops-and-teams-design.md)
on when it sets any of `stallSteps` (1–500), `continuations` (0–5), or `judge` (an alias or
`none`). An unset value defaults to `80`, `2`, or `tier-light`.

### Split

`split` (`{maxChildren 2–5, familyUSD, childTier, anyTier}`) lets the scoper of a task rated
`frontier` propose [a split]({{< relref "/docs/concepts/factory.md#splits" >}}). `familyUSD`
defaults to four of the child tier's `taskUSD`, and `childTier` to `standard`. It is refused
without `plan: true` or `scope: scoper` on the same row, on `docs-links`, `revert`, or an oracle
class, and without `meter.prices`. `anyTier: true` (default `false`) offers splits on every task of
the workflow regardless of tier (needed where no classifier is deployed, so every task is `standard`).
A split written in `stages`, as the shipped `careful` has, is always offered on every tier.

`parallel` (`1` or `2`, default `1`) lets two parts of one split run at once. It is read here only: a
workflow written as `stages` splits with `split: {maxParts}` and runs one part at a time. Two parts run
together only when their declared files do not overlap, each names at least one check, and neither
depends on the other. A part that changes a file outside its declared files escalates
`outside_declared_files`, and the family goes back to one part at a time (`status.split.serialised`
on the parent).

### Search

`search: true` offers the implementer runs the
[search tool](https://github.com/Smana/maku/blob/main/images/maku-harness/README.md)
(`spec.loop.search`, which the harness reads as `AGENT_SEARCH=1`). Like `scope`, it never switches
the loop policy on, and a row without `search` inherits `default`'s. The room-bridge classes a bare
`search` as the plain built-in only on a run given it, assuming MCP tools reach it prefixed
(`server_tool`): an unprefixed MCP tool named `search` would also class plain (and the SDK refuses
the duplicate tool name at start).

### Tests

`tests: true` (set on the shipped `careful` row) starts a public task of the row with the tester
when its repository sets `workflow.testFirst: true`. Like `scope`, it never switches the loop
policy on, and a row without `tests` inherits `default`'s.

### Models and public aliases

`models` (`{<role>: {<tier>: <alias>}}`) puts a role on a provider alias for a **public** task of
that tier, the run's tier (the reviewer's is the other tier; the scoper's is `planTier`, or the task's
own when it was offered a split and that is higher):
`kimi-frontier` (Moonshot's `k3.1-pro`) on `frontier`, `mistral-standard` (Mistral Medium 3.5) on
`standard`, `mistral-light` (Mistral Small 4) on `light`, `gemini-standard` (Gemini 4 Neon) on
`standard`, `gemini-light` (Gemini 4 Hydrogen) on `light`, `deepseek-standard` (DeepSeek V4 Pro) on
`standard`, `deepseek-light` (DeepSeek V4.1 Flash) on `light`, and no alias on another tier, so a
run keeps its tier's caps. A role or tier without an entry keeps its tier's `model`, or the
template's `reviewerModel`, unless the workflow's own `models` field overrides it.

This row never gives an internal task a provider alias, since Moonshot and DeepSeek process in
China, Mistral in the EU, and Gemini on Google's terms; the run's `provenance.modelSource` records
`tier`, `reviewerModel`, or `classModels`. `judge` may be `mistral-light`, `gemini-light`, or
`deepseek-light` too, and an internal task then gets `tier-light`. With `meter.prices` set, each
alias needs a row: its served model's for a query by `gen_ai_request_model`, else its own. No tier's `model` and no
`reviewerModel` may name a provider alias, `POST /v1/runs` refuses one on an internal run
(`provider_alias_is_public_only`), every claim is refused one on an internal run as its model or
its judge's, and the `Task` and `AgentRun` CRDs hold the same rule. Like `scope`, `models` never
switches the loop policy on.

### Runtime caveats

The loop policy and the scoper run on either runtime. On the portable `maku.ogenki.io` `AgentRun`,
`models` and `split` need `runs.gatewayIdentity`
(`loops.<class>.models needs runs.gatewayIdentity (a model gateway, rollout step 4)`, and the same
for `split`), and `split` with it also needs a meter (`meter.url` and `meter.query`:
`loops.<class>.split needs a meter: a family's cap is in USD`).

With `runs.gatewayIdentity`, each run calls the model gateway with its own token, on the alias its
claim names (`spec.model`), and the meter prices it. Without it, USD budgets are not metered on
that runtime: its runs carry no gateway identity, so `familyUSD`, the tiers' `runUSD` and
`taskUSD`, and the principal caps spend nothing, and a configured meter says so at startup. That
runtime then runs every role on `modelSecret`'s model, and resolves no judge alias: its judge calls
the run's model endpoint (`JUDGE_BASE_URL`) with the model Secret's optional `judge_model` key, or
the run's own model without it (`JUDGE_MODEL`); the demo's `demo.model.judgeName` writes that key.

## Steering

A repository's maintainers may keep a note per class at `.github/maku/steering/<class>.md`
(`review.md` for unlabelled issues): at most 2048 bytes, an optional `# ` title, at most three `## `
modules, one of them `## Verify` listing the checks that prove a change of the class, each with the
CI check that runs it. `## Leave alone` lists paths not to touch. Under `scope: steering`
([Loops](#stage-switches)) the factory
reads it on the default branch at triage, keeps it on `spec.steering`, posts it once in the room after
the snapshot and puts it, quoted between two fence lines as the maintainers' guidance (not the
factory's instructions), in every implementer brief. Control and invisible characters are refused. An
absent note is no steering; an invalid one is not used, counted and logged, and the task proceeds; a
read that fails is retried. A repository the factory does not own (or whose fence cache is stale) is
not read: the task proceeds unsteered and the read counts as `unowned`. While any class has steering on, the
factory reads the diff of every pull request it would arm and refuses one that changes (or renames
away) a path under `.github/maku/steering/` as `steering_path`, handed to a human; with
every class `off` there is no extra read. The repository should also make that directory a
policy-bot gate path. A first brief that cannot hold the note and a 14 KiB snapshot
points at the snapshot in the room instead.

## The scoper

Under `scope: scoper`, a read-only `triager` run with a scoping brief goes before the implementer
(after any [outcome-overlap evaluation]({{< relref "/docs/concepts/factory.md#outcome-overlap-detection" >}})), at the light
tier's run caps (at the task's own tier when it was offered a [split]({{< relref "/docs/concepts/factory.md#splits" >}}), since it also plans
every part), and hands the implementer a bounded task through `room_handoff`'s `scope`: the
change, the files, the paths to leave alone, a plan, its assumptions and its acceptance checks.
Every implementer brief carries it after the steering note. The brief asks for the handoff as soon
as the scope is known, within `scoper.nudgeAt` tool calls (25 by default). The harness bounds its
exploration: it nudges at `scoper.nudgeAt` tool calls and ends the run at `scoper.maxToolCalls`
(40 by default), counted as `budget_calls`. A scoper that ends without a handoff on its own
limits (the run cap or the tool-call limit) or after finishing with no scope starts the implementer
unscoped, and the room says "scope not checked". A [plan-first]({{< relref "/docs/use/workflow/plans-and-splits.md#plan-first" >}})
task never does: with no plan it escalates as `plan_missing`, and no code is written. Any other failure of the scoper (an agent error, a
stuck or lost run) never starts the implementer unscoped: the task escalates as `scoper_failed`, and
the issue's status comment says the scope was not checked. A model provider's refusal is neither: it
holds the task like any run's ([the hold]({{< relref "/docs/concepts/factory.md#model-provider-refusals" >}})). A run cap counts as `budget` in
`maku_factory_scoper_runs_total`, the tool-call limit as `budget_calls`. A person's stop, an
exhausted budget (task, payer, fleet or person), an unschedulable run (`run_unschedulable`), no
budget to resume it (`resume_budget`) or a deleted claim escalate as any run's. A question no
default answers bounces the task to the issue's author (`needs_author`); a task without an issue
takes the scoper's first assumption instead.

- **Read-only at the token level.** The triager's token is minted from the role table's triager
  row, which grants reads only: the run cannot push or open anything, whatever its brief says. The
  one exception is a demo's laptop PAT, `runController.gitSecret`, which every role shares. It also
  refuses a scoper run without the room tools (`broker.roomTools.auth: tokenreview`), since the
  scoper hands off with `room_handoff`.
- **The scope has one source.** The factory takes it only from the triager's handoff to the
  implementer, on the current scoper run, and validates it again (the broker stored it redacted).
  A scope on any other handoff is ignored, and the task proceeds unscoped (`missing`). It reaches
  implementer briefs fenced, as the scoper's claim, never as the factory's instructions.
- **The bounce posts one question.** The question and the scoper's first assumption go in one
  comment to the author (quoted for a public task, left in the room otherwise), with the label
  `factory/needs-author`. Only a maintainer ends the wait: a re-applied `factory/ready` (a new
  task, scoped again), or `/factory retry` from a maintainer with write access (the task proceeds
  on the assumption, state `assumed`, with no second scoper run; a plan-first task first shows its
  plan for approval). Otherwise it stops at
  `caps.escalatedHours` (`escalation_expired`). The author's own comments end nothing, and the
  room's owner sees the wait as an `answer` need.

## The Routine CRD

A `Routine` (`maku.ogenki.io/v1alpha1`, namespaced in the factory namespace; full schema in [Routine CRD]({{< relref "/docs/reference/routine-crd.md" >}})) defines a reusable upkeep routine; a `Repository` activates it by binding it under `spec.routines[]` (or through the opt-in UI ConfigMap when `routines.uiWrite: true`). See [Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}}) for prompt/skill loading, delivery modes, rejection memory, and the yield breaker.

- **Catalog routines:** `charts/agent-factory/templates/routines-catalog.yaml` ships eleven starter `Routine` objects (`dead-links`, `renovate-red`, `doc-drift`, `dead-code`, `flaky-tests`, `dup-unifier`, `kb-gaps`, `ci-optimize`, `tests-coverage-gaps`, `codegen-drift`, `vuln-triage`) labelled `maku.ogenki.io/catalog: "true"`. Unbound catalog routines stay inert and never run; `ci-optimize` runs in `mode: propose` (read-only triager; agents never hold `workflows: write`), and turnkey `actions-findings` probe workflows live in [`examples/probes/`](https://github.com/Smana/maku/tree/main/examples/probes) (`deadcode-go.yaml`, `flaky-tests-junit.yaml`, `coverage-gaps.yaml`, `ci-audit.yaml`, `codegen-drift.yaml`, `vuln-triage.yaml`).
- **`Routine.spec` fields:** `description` (≤ 280 chars), `workflow`, `dataClass` (`public` or `internal`), `defaultPrompt` (required, 1..`caps.maxTextBytes`), `probe` (`{kind: none|actions-findings|dead-links|renovate-red|issues, requireConsecutive: 1..5, maxFindings: 1..16}`; `issues` requires `maxFindings: 1`), `probeTitlePrefix` (at most 128 characters, no control character; read by `issues` only, which needs `probeAuthor`, `probeTitlePrefix`, or both), `requires[]` (`probeWorkflow`, `probeArtifact`, `probeFile`, `probeAuthor`, `oracleClass` — fill-once parameters the binding must supply and the `Routine` must leave unset), `maxOpenPRs` (`1..5`, default `1`), `maxCostUSD` (default `2.00`), `cooldown`, `breaker` (`{window, minSamples, minMergeRate, maxConsecutiveClosed, maxConsecutiveFailures}`), `protectedPaths[]`, `egress[]`, plus optional fixed values for `probeWorkflow`, `probeArtifact`, `probeFile`, `probeAuthor`, and `oracleClass`.
- **`Repository.spec.routines[]` & status:** each binding supplies `name`, `mode` (`propose`, `draft`, `pr`, `disabled`), `cron` (5-field UTC) and/or `on` (up to 4 event triggers, below), optional `paused`, `repoPrompt` (default `true`), `skill` (`.agents/skills/<skill>/SKILL.md`), and narrower overrides (`workflow`, `dataClass: internal`, `maxOpenPRs`, `maxCostUSD`, `cooldown`, `maxFindings`, `breaker`, `egress[]`, `protectedPaths[]`). `Repository.status` reports `RoutinesValid`, per-binding breaker/yield status (`routines[]`), and `Deprecated` (`True` when `spec.schedules` is non-empty); `Routine.status` tracks `consumerCount`, `activeCount`, `pausedCount`, and `consumers[]`.
- **Event triggers (`on:`):** a binding may fire on events beside or instead of its `cron`. Each entry sets exactly one kind:
  - `defaultBranchRed: {checks?, consecutive?}` fires when the named check runs fail on `consecutive` (1–3, default 1) distinct default-branch heads in a row; `checks` (up to 32) defaults to the repository's `merge.verifyChecks`.
  - `runlore: {alerts, minConfidence?}` routes a [RunLore]({{< relref "/docs/concepts/runlore.md" >}}) finding to this routine when its alert name matches one of `alerts` (1–8 RE2 patterns); `minConfidence` (0–1) defaults to the factory's `runlore.minConfidence`.

  ```yaml
  routines:
    - name: flaky-tests
      mode: propose
      on:
        - defaultBranchRed: {checks: [test], consecutive: 2}
    - name: kb-gaps
      mode: pr
      cron: "0 6 * * 1"
      on:
        - runlore: {alerts: ["^KubePodCrashLooping$"]}
  ```

- **Opt-in `routines.uiWrite` & state ConfigMaps:** keeping `routines.uiWrite: false` (default) keeps GitOps authoritative while letting `/routines/<owner>/<repo>/<name>/edit` validate and export `Repository.spec.routines[]` YAML. Setting `routines.uiWrite: true` stores UI-edited bindings in ConfigMap `agent-factory-routine-bindings` (optimistic `resourceVersion` concurrency; factory RBAC on `Repository` and `Routine` CRs stays read-only). `DefinedTwice` (`409` on `PUT`) refuses any routine name present in both `Repository.spec.routines[]` and the ConfigMap. Export UI-managed bindings to GitOps manifests with `maku config export --routines`. Operational pauses, skip diagnostics (14-day TTL, max 50), and rolling yield breaker state live in ConfigMap `agent-factory-routine-state`.

## Run-controller fields

The chart writes the run controller's strict configuration from `runController` values.

| Key | Meaning |
|---|---|
| `clusterTools` | One extra, read-only MCP server for named roles and data classes, with its own token audience, pod selector and read-only tool list. Empty: off. See [Cluster tools]({{< relref "/docs/install/cluster-tools.md" >}}) |

## Broker fields

### The broker's configuration

One file, `ROOMS_CONFIG` (a ConfigMap, Flux-substituted). Parsing is strict: an unknown key or a
`subPattern` without exactly one capture group fails the rollout, not the first request. The broker
reads it once at start, so restart it after a change. A machine issuer whose JWKS the broker cannot
fetch at start fails the rollout too; the `human` issuer does not: until it answers, humans get
`401` and agents are unaffected.

| Key | Meaning |
|---|---|
| `publicURL` | `https://rooms.<private domain>`, used in links |
| `runIssuers[]` | `{mode, issuer, jwksURL, subPattern}`. `mode` is `jwks` (default): the cluster's OIDC issuer, its JWKS URI per cloud (`<issuer>/keys` on EKS, `<issuer>/jwks` on GKE). `mode: tokenreview` asks the apiserver instead and takes no `issuer` or `jwksURL`: for a cluster whose issuer the broker cannot fetch (kind); the broker's ServiceAccount needs `system:auth-delegator` |
| `systemIssuer` | `{issuer, jwksURL}` for `rooms-system` tokens. Optional: only the factory uses it, and without it the system routes answer `401` |
| `systemPrincipals` | `{<sub>: <principal>}`, e.g. `system:serviceaccount:agent-system:agent-factory: system:factory` |
| `human.mode` | `oidc` (default): the block below. `local`: one `human:local` user in the admin and member groups, `:8080` bound to loopback (reach it by port-forward), `publicURL` exactly `http://localhost:<port>` (or a loopback address); the broker answers that port under `localhost`, `127.0.0.1` and `[::1]` and refuses any other Host or Origin. It takes no issuer, files, `origin`, `groups` or `access`; the config is refused otherwise ([quickstart]({{< relref "/docs/get-started/quickstart.md" >}})) |
| `human` | `{issuer, jwksURL, clientIDFile, roomctlClientIDFile, projectIDFile, origin, groups: {admin, member}}`. The ids are files read at use, because an IdP may mint new ones on every build; the group names are literals. `jwksURL` is optional with an `https://` issuer: its discovery document names `jwks_uri`, read at the first token. `preset` is `zitadel` (the default, today's token rules) or `generic`, any OIDC issuer: `rolesClaim` (required: a claim name, or an RFC 6901 pointer such as `/realm_access/roles`) holds the `groups` values, `tokenUse` is `id` (the default: the ID token is the credential) or `access` (with `audience` or `audienceFile`, which a sponsored principal needs too), and `projectIDFile` is refused. `mcp.sponsoredClientClaim` (`generic` only: `cid`, `appid`, `azp` or `client_id`) names a sponsored token's client, as the factory's `api.sponsoredClientClaim` does |
| `human.access` | `{ttl}`: room visibility follows GitHub ([room access]({{< relref "/docs/concepts/security.md#identities" >}})), the caller's login read from their [GitHub account link]({{< relref "/docs/install/github-link.md" >}}); it needs `human.githubLink`. `ttl` caches each answer, default and maximum `5m`. Needs `ROOMS_GITHUB_APP_DIR`, or the broker refuses to start. Unset: only `agents-admin` sees rooms |
| `roomTools` | `{enabled?, auth?, pushRepositories?, forgeReadTokenFile?, knowledge?}`: the agents' `:8090` room tools listener (a separate trust domain from `human.mcp`). `enabled` defaults to `true` (explicit `false` binds no `:8090` port); `auth` is `""`/`key` (default: a gateway verifies the run token and injects `ROOMS_MCP_KEY` and subject) or `tokenreview` (the broker asks the apiserver directly, for clusters without a gateway); `pushRepositories` lists repositories `:8090` serves `output_push` to (hardening H3, empty by default); `forgeReadTokenFile` names the broker's projected ServiceAccount token for the factory's system audience (hardening H4, `broker.hardening.forgeRead.audience`), enabling `forge_read` on `:8090` — `checks` (failed CI job logs) for any repository and filtered threads in `mode: enforce` (empty by default: `forge_read` is not served; also used by `human.mode: local` to read skills and propose rules through the factory) |
| `roomTools.knowledge` | `{url, tools, roles, timeout, maxBytes}`: a knowledge MCP endpoint, RunLore's, which `:8090` forwards [`kb_search` and `kb_get`]({{< relref "/docs/reference/api.md#8090--room-tools" >}}) to. `url` is https, or http to an in-cluster `<svc>.<ns>.svc[.<domain>]`, with no credentials; `tools` a subset of `kb_search` and `kb_get` (both by default); `roles` AgentRun roles (`triager` by default); `timeout` 1 s to 12 s (10 s), under `:8090`'s 15 s bound on one call; `maxBytes` at most 256 KiB (64 KiB). Unset: no knowledge tool is served. The maku chart's `broker.roomTools.knowledge` renders it, and opens the broker's egress to `networkPolicy.to` on the URL's port, or `networkPolicy.port`; its schema refuses what the broker would (an external `http://` URL, credentials in it, a timeout over 12 s) |
| `human.mcp` | `{enabled}`: serve [`POST /mcp`]({{< relref "/docs/reference/api.md#post-mcp" >}}), the MCP server `maku mcp` relays. Off by default. On, it needs `human.roomctlClientIDFile`, since `/mcp` takes the CLI's tokens only, or the broker refuses to start |
| `human.mcp.direct` | `{enabled, clientIDFile}`: let a coding agent connect to `/mcp` without a `maku` binary. On, `/mcp` also accepts the named public client's access tokens, serves `GET /.well-known/oauth-protected-resource` and its `/mcp` suffix, and answers an anonymous call with a `401` OAuth challenge. Needs `human.mcp.enabled` and token use `access`; off by default |
| `human.mcp.start` | `{default, except[]}`: where `maku mcp`'s `start` offers "Start now" (the form's field that also labels the issue `factory/ready`), for a caller who writes to the repository on GitHub. `default` is true unless set: on when `human.intake.plan.enabled` is; `except` lists `owner/name` repositories where the form never offers it (matched case-insensitively, listed once). Needs `human.mcp.enabled` and `human.access` (without the GitHub check `canStart` is always off). `human.mcp.sessionStart` was removed: a config that sets it is refused, `human.mcp.sessionStart was removed: use human.mcp.start` |
| `human.mcp.sponsored[]` | `{name, clientIDFile, repositories?}`: the service accounts that may call `run_create` ([sponsored principals]({{< relref "/docs/reference/sponsored-principals.md" >}})); each is also declared in the factory's `api.sponsored`, which decides everything else. Needs `human.mcp.enabled` and `factoryURL`. The name is a DNS label, not reserved (`factory`, `runlore`, `scheduler`, `room-broker`, `policy`) and unique. `repositories` bounds what the principal may read across broker chat routes and `/api/routines/digest`: each entry is `owner/name` or `"*"` (all served repositories), deduplicated case-insensitively, and an empty or omitted list fails closed. To settle sent fixes in the Slack weekly line, `system:slack-app` must be listed in both `human.mcp.sponsored` and the factory's `api.sponsored[].repositories` |
| `human.needs` | `{enabled}`: serve [`GET /api/needs`]({{< relref "/docs/reference/api.md#get-apineeds" >}}) and the needs list of the `inbox` tool on `/mcp`, needs/v1's two doors. On by default: the list is read-only, and the room page, `maku needs` and the App read it. Off, both doors go together: the route is `404`, and `inbox` lists the caller's own tasks instead. Needs no other key |
| `human.projects` | `{enabled}`: serve the [Projects view]({{< relref "/docs/concepts/projects.md" >}}): [`GET /api/projects`]({{< relref "/docs/reference/api.md#get-apiprojects" >}}), `GET /api/projects/{id}`, the pages `/projects` and `/projects/<id>`, the `project` a room row and a summary name, and `?project=` on the room list and the needs. Off by default: the broker then reads no `Project` object, and the routes are `404`. On, the broker's Role needs `get`, `list` and `watch` on `projects`, which the chart grants. It shows what the factory mirrors, so it is useful only with the factory's `projects.label` set; the umbrella chart sets both from `global.projects.label` |
| `human.chat.providers.slack` | `{enabled, principal, workspaceID, transport, signingSecretFile, allowPrivateRepos, allowUnsignedDecisions, linkRepository}`: the Slack chat provider. `principal` must be listed in `human.mcp.sponsored` and unique across chat providers (one principal per provider); `workspaceID` is the one Slack workspace (`^T[A-Z0-9]{2,20}$`); `transport` is `socket` (default, outbound WebSocket, zero public ingress) or `events` (broker-verified Events API); `signingSecretFile` is **required** under `transport: events` (mounted only in `maku-broker`, read at use so rotation needs no restart) and **refused** under `transport: socket`; `allowPrivateRepos` defaults to `false` (private-repo Lock 3: while `false`, private repos are refused for chat intake and internal rooms are stubbed on chat reads); `allowUnsignedDecisions` defaults to `false` (`forge.push` fails closed to the Room Web UI under `socket`; setting `true` under `socket` adds `chat_unsigned_deputy` to `GET /api/install` and the Web UI banner; under `events` it is a no-op and raises no banner); `linkRepository` (optional `owner/name`) names the GitHub App installation shown on `/link/chat/slack`. Needs `human.access`. Refused in `human.mode: local`. Enabling it turns on `/link/chat/slack` (and `/link/slack`), `GET /v1/links/chat` (and `/v1/links/slack`), `chat_link_code`/`chat_unlink` (and `slack_*` aliases), `/api/chat/dm-threads` (`/delivered`, `/{room}/mute`), `/api/chat/{threads,repos,home,tasks,decisions,plans,splits,answers,stops,retries,steers,amends}` (and `/api/chat/verify` under `events`), and serves **no** `/api/slack/*` route (`404`). Only providers with a registered `ProofVerifier` (`slack` today) decode |
| `human.chat.intents` | `{url, apiKeyFile, internalURL, internalAPIKeyFile, mode, minConfidence, confirmTTL, maxInputChars, dailyCalls, perUserPerHour, retentionDays}`: enables [`intent_classify`]({{< relref "/docs/reference/api.md#intent_classify-on-mcp" >}}) across all chat providers ([Slack]({{< relref "/docs/reference/slack.md#understanding-a-reply" >}})). `url` (absolute `http(s)://` URL with no userinfo) and `apiKeyFile` (read at use) are required; `internalURL` and `internalAPIKeyFile` are optional and must be set together or neither — private-repo rooms (`dataClass: internal`) route exclusively to `internalURL` or return `unknown` (`private_classifier_unavailable`) with zero public LLM egress. `mode` is `"on"` (default when the block is set), `shadow` or `off` — **quote `"on"` / `"off"` in YAML**, since YAML 1.1 reads bare `on`/`off` as booleans (the loader maps `"true"`/`"false"` back to `on`/`off` before validating). Defaults and bounds: `minConfidence` `0.7` (`(0, 1]`), `confirmTTL` `10m` (`1m`–`1h`), `maxInputChars` `2000` (`>= 200`), `dailyCalls` `500` (`>= 1`), `perUserPerHour` `20` (`>= 1`), `retentionDays` `30` (`>= 1`). Refused in `human.mode: local` |
| `human.githubLink` | `{clientIDFile, clientSecretFile, webURL?, activeWindow?}`: the [GitHub account link]({{< relref "/docs/install/github-link.md" >}}) on `/link/github`, through GitHub's OAuth web flow (callback `<publicURL>/link/github/callback`). `webURL` defaults to `https://github.com`; `activeWindow` (default `168h`, at most `720h`) is how long a link stays usable without its human signing in, after which a chat adapter acting for them is refused. Off unless set |
| `human.intake` | `{plan, wholePlans}`: `plan` is the [planner]({{< relref "/docs/reference/api.md#the-planner-on-mcp" >}}) behind `handoff` and **New task** (`enabled`, `url`, `model`, `apiKeyFile`, `deadline`, `reasoningEffort`, `dailyPlans`, `maxRounds`, `fallback`, `repositories`, `internal`); off unless set. `wholePlans` (default `true`) files every issue of a confirmed multi-issue plan in dependency order; `false` files the first only |
| `human.roomActs` | The room acts served over a room's connection, a subset of `answer`, `retry`, `split`, `plan`, `file`, `stop`. Unset: `[answer, retry]`; an empty list turns every gated act off (`act_not_enabled`) |
| `webhooks[]` | `{name, network, url, events, secretFile, repositories, generation?}`: subscribers to room events, signed as Standard Webhooks sign them (the Slack App is one). `network` is `cluster` or `internet`. `repositories` is non-empty, each entry `owner/name` or `"*"` (deduplicated case-insensitively), where `"*"` matches every room repository so subscribers such as `maku-slack` can receive events for all served repositories. A subscriber the broker disabled after repeated failures comes back when `generation` changes |
| `install.unsafe[]` | The chart's unsafe settings (`unsafe_allow_runc`, `network_policy_none`, `shared_git_token`, `model_key_in_sandbox`, `db_single_replica`, `db_backups_off`): the web UI shows a banner on every page while the list is non-empty. The chart writes it |
| `human.approvalMemory` | `true` serves saved approval grants (merge policy stage 5): [the page and its API]({{< relref "/docs/reference/api.md" >}}) to humans, and `POST /v1/grants/lookup`, `/v1/grants/{id}/use` and `/v1/grants/{id}/disable` on `:8443` to the factory alone. Off by default: every path is a `404` and the factory's lookups are refused. The factory consults grants only under `policyManagement.stage: manage` (the default) |
| `human.recommendations` | `{enabled?, disabledEntries?}`: recommendations — the optional question after an ended task that went badly, its tips from the built-in catalogue, the line at the next start, the bell, each repository's Suggestions tab, and the question and the weekly line in Slack. On unless `enabled: false`. `disabledEntries` lists built-in entry ids this install omits; unknown ids fail startup. |
| `human.skillRecommendations` | `{url, apiKeyFile, model?, dailyPasses?, internal?: {enabled, url, apiKeyFile}}`: enables **Find more** on a repository's Suggestions tab ([Run skills reference]({{< relref "/docs/reference/learning.md#run-skills" >}})). Absent, rule-based cards still show and `POST /api/skills/recommendations/find-more` returns `404 find_more_off`. `url` (absolute `http(s)://` gateway chat/completions base route) and `apiKeyFile` (client bearer, read at use) are required; `model` is one of `tier-light`, `tier-standard` (default) or `tier-frontier`; `dailyPasses` caps passes across all repositories per UTC day (`>= 0`, default `20`). `internal` configures the governed model route for non-public repositories: when `internal.enabled: true`, both `internal.url` and `internal.apiKeyFile` are required; without it, non-public repositories fail closed (`403 {outcome: "private"}`) before any model call |
| `human.dashboards[]` | `{label, url}`: links the room page shows in its title strip, such as Grafana dashboards, e.g. `- {label: Room metrics, url: "https://grafana.example.com/d/agent-room/rooms?var-room={room}"}`. None by default, and the strip then shows no group. The page fills `{room}` (the room id), `{run}` (its current or last run), `{task}` (its Task, named as the room), `{created}` (when the room was created, in epoch milliseconds) and `{ended}` (when its log was sealed, in epoch milliseconds, or the literal `now` while it runs) with `encodeURIComponent`, and hides a link whose placeholder the room has no value for. `…&from={created}&to={ended}` opens a Grafana dashboard on the room's own lifetime. At most 8; `label` is 1 to 40 printable characters; `url` is an absolute `https://` URL with no userinfo, its placeholders only `{room}`, `{run}`, `{task}`, `{created}` and `{ended}` and only in the path, query or fragment. Any other `{…}`, an unmatched brace or an unknown key fails startup. Allowed in local mode too |
| `factoryURL` | The factory's run API on the factory Service's `api` port: `https://agent-factory.agent-system.svc:8082` once the factory serves `api.tls`. The broker forwards each human's bearer token there, so an `http://` URL is refused at start unless `factoryInsecure` is `true`. The upgrade step is in [operations]({{< relref "/docs/operate/rooms.md#upgrades" >}}). It moves with the factory chart's port and its `api.listen`. Unset: `start_run` returns a manifest for the owner to apply |
| `factoryCAFile` | PEM file of the CA that signs the factory's `api` certificate, read on every run request, so a rotation needs no restart. Unset: the system roots. The maku chart mounts `broker.factoryCA.secretName` (key `ca.crt`) at `/etc/room-broker/factory-ca/ca.crt` |
| `factoryInsecure` | `true` admits an `http://` `factoryURL`, sending human tokens to the factory in the clear: for a cluster whose CNI encrypts pod traffic, or a test. Default `false` |
| `tls` | `{certFile, keyFile}` of `:8443`; default `/etc/room-broker/tls/tls.{crt,key}`. Re-read when they change |
| `tracing` | `{otlpEndpoint}`: the trace collector's OTLP/gRPC port as `host:port`, plaintext, in the cluster. Set, the broker exports one span per request on its MCP servers ([traces]({{< relref "/docs/install/observability.md#traces" >}})); the collector being unreachable loses spans, never the broker's start. Empty (the default): no span leaves the broker. The maku chart renders it from `broker.tracing.otlpEndpoint` and opens the port to `broker.tracing.networkPolicy.to` |
| `runs` | `{group, namespace, namePrefix}`: where AgentRuns live. Defaults `maku.ogenki.io`, `agents`, `run-` (the run-controller's); `group` takes no other value ([upgrading]({{< relref "/docs/operate/upgrading.md#the-xr-run-kind-and-octo-sts" >}})). The factory's config takes the same block. Read once at start. At least one `runIssuers[].subPattern` must match `system:serviceaccount:<namespace>:<namePrefix><id>` and capture the id, or the broker refuses to start |
| `suspend` | `{enabled, after}`: the suspend trigger. Off by default; `after` defaults to `5m`, within `[1m, 25m]`, under the attended approval's 30 minutes. On, at each 15 s resync of an attended room, a run with `spec.suspendable: true` that is `Running`, has a pending approval and sits in a room whose log has not moved for `after` gets `agents.ogenki.io/operating-mode: Suspended` and `agents.ogenki.io/remaining-seconds`: its budget, or the seconds its pod was given, less its running time since `status.startedAt` or its last resume. Once no approval of the run is pending (decided, expired or superseded), it gets `operating-mode: Running` and `agents.ogenki.io/resumed-at` (RFC 3339). Each write is a merge patch under the claim's `resourceVersion`. It needs `patch` on `agentruns` in `agents`, and the platform's admission policy should limit the broker's AgentRun updates to these three annotations on a suspendable run |

| Broker environment | Meaning |
|---|---|
| `ROOMS_CONFIG` | Path of the config file |
| `ROOMS_DATABASE_URL` | The `uri` of `xplane-rooms-cnpg-role-rooms-broker` (the retention job: `…-rooms-retention`) |
| `ROOMS_MIGRATION_DATABASE_URL` | `migrate` only: the `uri` of `xplane-rooms-cnpg-role-rooms-owner`. The migrations run as that role and refuse any other, so the broker's own DSN never reaches them |
| `POD_NAMESPACE` | Where Rooms and the leader lease live |
| `LOG_FORMAT`, `LOG_LEVEL` | `json`, `info` (defaults); `text` and `debug` locally |
| `ROOMS_MCP_KEY` | The key the MCPRoute injects. Unset: `:8090` refuses every call |
| `ROOMS_GITHUB_APP_DIR` | The factory App's key volume (`app_id`, `private_key`; optional, `defaultMode: 0440` with the pod's `fsGroup`). Unset: no verdict is posted. Set but empty: verdicts wait, up to 24 h, for the key, and room access checks fail closed. Room access reads `GET /user/{id}` and `GET /repos/{o}/{r}/collaborators/{login}/permission` with it (`metadata: read`) |
| `ROOMS_VISIBILITY_GITHUB_APP_DIR` | The factory App's key volume for read-only uses: repository visibility (`GET /repos/{o}/{r}`) for Find more and the planner's public-only guard, and, with `human.intake.plan` on, the planner's file-existence check. It arms no access check, no web-start issue filing and no verdict poster. It mounts the same App key as `ROOMS_GITHUB_APP_DIR`: the two separate code paths, not credentials, and an App granted read-only permissions is the stronger guarantee. Ignored when `ROOMS_GITHUB_APP_DIR` is set, which reads visibility too. The maku chart sets it with `human.skillRecommendations` |

### The bridge's environment

Set by the `AgentRun` composition or run controller.

| Variable | Value |
|---|---|
| `ROOM_ID`, `RUN_ID` | The run's `roomRef` and id |
| `CONVERSATION_ID` | The harness conversation: the `AgentRun`'s uid |
| `BROKER_URL` | `https://room-broker.agent-system.svc.cluster.local:8443` |
| `BROKER_CA_FILE` | `/etc/room-broker-ca/ca.crt` |
| `HARNESS_URL` | `http://127.0.0.1:8000` |
| `ROOM_TOKEN_FILE` | `/var/run/secrets/agents/room/token` |
| `EGRESS_PROFILES` | The run's egress allow-lists, comma-separated. The classifier reads them: a package install outside them is `egress.new` |
| `HEALTH_ADDR` | `:8085` (default): `/healthz` for kubelet only, and `POST /final-read` for the harness on loopback: the bridge reads the harness log to its end and mirrors it, then answers `{"events","unmirrored","sealed"}` within 3 s (`504` past it). Its body may be `{"endReason": "<reason>"}` (at most 256 bytes), the reason one of `judge_impossible`, `stalled`, `not_met` and `budget_calls`: the bridge records it once as `state_changed{harness_end}` before it reads the log. `agent-run` calls it on SIGTERM before it stops agent-server. The bridge serves no metrics; the broker counts its stalls and stubs |
| `LOG_FORMAT`, `LOG_LEVEL` | `json`, `info` (defaults); `text` and `debug` locally |
| `FLUSH_GRACE` | How long the SIGTERM drain may take; `25s` (default), at most `28s`. Set it lower when the harness uses much of the pod's 30 s grace: the kubelet signals the sidecar only after the harness exits |
| `GOMEMLIMIT` | Unset: the binary sets `48MiB`, the soft heap limit its buffer budget is sized for inside the 64 Mi limit. A pod spec may set its own |
| `BRANCH` | The run's branch: the one push that is `forge.push`. Unset, every push is `forge.other` |
| `MCP_READ_ONLY_TOOLS` | The MCP tools that only read, comma-separated `<server>__<tool>` names (a tool the gateway calls `<server>_<tool>`, as agentgateway does, matches the same entry); the classifier lets them through as plain, and every other MCP tool is `mcp.write`. Unset, every MCP tool is `mcp.write`, the room tools included (fail closed), and the bridge logs a `WARN` at start. Set it in the composition before a bridge that reads it rolls out: an older bridge ignores it, a newer one without it classes every room tool call `mcp.write`, which an attended room sends to an approver and an unattended one denies |
| `MCP_BARE_SERVER` | A server name (no underscore): a tool name with no `__` that is not a builtin is read as `<server>__<tool>` and looked up in `MCP_READ_ONLY_TOOLS`. For a harness that calls the server directly, as the demo's runs call the broker's room tools; the run controller sets it to `platform`, with the five room tools, `kb_search`, `kb_get`, `skill_load` and `forge_read` in `MCP_READ_ONLY_TOOLS`, when `roomToolsURL` is set. The knowledge, skill and `forge_read` tools are always listed: the broker alone decides whether it serves them. Without `forge_read` in the list, an unattended room denies every forge read of a run under hardening `mode: enforce`. Unset, a bare name is `mcp.write` |
| `BROWSER_GATE_URL` | The run's browser gate, `http://127.0.0.1:9223` on a run with screenshots; only an `http` loopback URL is taken. Set, the bridge polls `GET /shots?after=<n>` every 2 s once it holds the room, uploads each new screenshot once to `POST /v1/bridge/screenshots`, retries a failure that may pass, drops a refused image with one log line, and flushes what is left at the final read and the SIGTERM drain. Unset, no screenshot is relayed |
| `AGENT_SUSPENDABLE` | `true` on a run whose `AgentRun` has `spec.suspendable: true`, the harness's variable of the same name. Its new pod's conversation reloads paused, and the bridge alone continues it: a pending step is answered from the room's decision, as a waiting one is; with none, one `/run`. Only a pause this bridge found at its first status counts, so a human's interrupt stays one. Unset, a paused conversation is left paused |

The list the bridge carried built in before `MCP_READ_ONLY_TOOLS` existed, which the composition sets:

- `flux-operator-mcp`: `search_flux_docs`, `get_flux_instance`, `get_kubernetes_api_versions`, `get_kubernetes_resources`, `get_kubernetes_metrics`, `get_kubernetes_logs`
- `mcp-victoriametrics`: `documentation`, `query`, `query_range`, `metrics`, `metrics_metadata`, `labels`, `label_values`, `series`, `alerts`, `rules`, `explain_query`, `prettify_query`, `metric_statistics`, `tsdb_status`, `active_queries`, `top_queries`
- `mcp-victorialogs`: `documentation`, `query`, `hits`, `facets`, `field_names`, `field_values`, `stats_query`, `stats_query_range`, `streams`, `stream_ids`, `stream_field_names`, `stream_field_values`, `flags`
- `room-broker`: `room_read`, `room_post`, `room_progress`, `room_handoff`, `room_verdict` (the room tools only append to the room)

A name matches on its last `<server>__<tool>` pair, so a prefix the harness adds cannot hide the server.

Resources: requests 20m / 32Mi, limits 100m / 64Mi; read-only root filesystem, all capabilities
dropped.

### The gate

The composition adds `maku-bridge gate`, the same image with the argument
`gate`, as a plain init container after the bridge and before the harness. It reads the bridge's
`/admission` on `127.0.0.1` at `HEALTH_ADDR`'s port, exits 0 once the bridge holds the room, and
exits 1 once the room refuses the run. The pod's `restartPolicy: Never` then fails the run before
the harness starts. Without the gate the lease only holds the log: a refused run still executes,
unrecorded, on the room's shared branch.

### What the broker reads from `AgentRun`

`spec.roomRef` (immutable), `spec.role`, `spec.principal`, `spec.branch`, `spec.budget.maxMinutes`,
`spec.dataClass`, `spec.egress.profiles`, `spec.repository`, `status.phase`, `status.startedAt`, the
annotation `agents.ogenki.io/revoked`, and `metadata.uid`. The run's CNP already opens egress to
`room-broker` on 8443, and DNS for its name, when `roomRef` is set.

### What the factory gets

| Contract | Where |
|---|---|
| Create a room | Create a `Room` CR with `spec.owner` and `spec.driver: system:factory` and the required `spec.dataClass` ([fields]({{< relref "/docs/reference/room-crd.md" >}})) |
| Read a room | `GET /v1/rooms/{id}/events` on `:8443`, audience `rooms-system` ([API]({{< relref "/docs/reference/api.md#get-v1roomsidevents" >}})) |
| Report task state | `POST /v1/rooms/{id}/messages`, `kind: task_state` |
| Report task facts | `POST /v1/rooms/{id}/task`: phase, run, budget, issue and PR as `state_changed{kind: task}`, which the room summary and `Room.status.task` read ([API]({{< relref "/docs/reference/api.md#post-v1roomsidtask" >}})) |
| Queue a message for the next run | `POST /v1/rooms/{id}/queue`, listed by `GET` and consumed by `POST …/queue/consume` ([API]({{< relref "/docs/reference/api.md#the-queue-routes" >}})) |
| Verdicts and handoffs | `message{kind: review_verdict}` and `handoff` in the log; the verdict comment is the broker's, the factory never posts it again |
| Who drives | `Room.status.driver` and `driverEpoch`: the factory never advances a room while a `human:` holds the token |
| Run requests | `POST {factoryURL}/v1/runs` on the factory's `:8082` (TLS, or plaintext under `factoryInsecure`) with `{role, repository, baseRef, task, dataClass, roomRef, egressProfiles?}`, the human's own access token as `Authorization: Bearer` (never an asserted `sub`), and `Idempotency-Key: <roomId>:<originClient>:<originSeq>`, the act's own key. The broker requests the run, then records it, so a client retrying a failed record sends the same key and gets the same run; a request without a key is refused before the call (`internal/runrequest`). How the factory answers a key, a replay and a refusal: [the factory's API]({{< relref "/docs/reference/api.md#the-factorys-api" >}}) |
