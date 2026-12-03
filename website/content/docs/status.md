---
title: Status and roadmap
linkTitle: Status
weight: 85
diataxis: explanation
aliases:
  - /docs/roadmap/
description: "What Maku does today (proven live vs. awaiting live proof), active work, the v5 roadmap, and known limitations."
---

Use this page to see what Maku can do today, what is actively landing, and where the v5 roadmap goes next. **Proven live** means demonstrated end to end on a real Kubernetes cluster and recorded in a runbook; **Awaiting live proof** means built and shipped in Maku releases, awaiting broader field evidence or switched off by default.

{{< status-strip >}}
<li><span class="maku-status-dot maku-status-dot-live" aria-hidden="true"></span><strong>v0.58.1</strong><span>latest tag · <a href="https://github.com/Smana/maku/releases">Releases</a> · <a href="{{< relref "/docs/operate/upgrading.md" >}}">Upgrading</a></span></li>
<li><strong>v1alpha1</strong><span>CRD APIs</span></li>
<li><strong>shadow</strong><span>default merge gate</span></li>
<li><span>Reference cluster:</span><a href="https://airef.ogenki.io/docs/status/">airef.ogenki.io › Status</a></li>
{{< /status-strip >}}

<span id="roadmap"></span><span id="v2-roadmap"></span>

## Recent highlights (v0.55–v0.58.1 + `main`) {#recently-shipped}

What landed most recently. Each capability's maturity and evidence live in [Capabilities today](#landed) below.

{{< status-ledger variant="releases" >}}

{{< status-row title="Default spec & multi-PR intake" tag="main" >}}
One elastic Default Spec (`## What is wrong` / `## Goal`, optional `## Scope` & `## Checklist`, 14 KiB ceiling) plus deterministic `handoff({issues})` submission (`1..5` `dependsOn` slices, `wholePlans` on by default).
{{< status-refs >}}[CLI & MCP]({{< relref "/docs/use/cli.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Upkeep routines & `/routines` UI" tag="v0.58" >}}
`Routine` CRD, 6-routine starter catalog, deterministic probes, isolated `upkeepDailyUSD` budget, yield breaker, `propose`/`draft`/`pr` modes, `maku routine` CLI, and Slack weekly digest.
{{< status-refs >}}[Upkeep routines]({{< relref "/docs/use/upkeep-routines.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Settings environment & version skew" tag="v0.58" >}}
Broker and factory versions (with skew indicator) and bounded cluster posture on `/settings` via `GET /api/install`.
{{< status-refs >}}[Web UI]({{< relref "/docs/use/web-ui.md#settings-and-environment" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Visual verification & service sidecars" tag="v0.57–v0.58.1" >}}
Opt-in loopback `maku-browser` Playwright sidecar with room screenshot strip, plus per-repository PostgreSQL and Redis sidecars with pinned image network policy.
{{< status-refs >}}[Browser verification]({{< relref "/docs/use/browser-verification.md" >}}) · [Services]({{< relref "/docs/use/make-a-repository-ready.md#services" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Gemini / Vertex presets & egress tightening" tag="v0.57–v0.58" >}}
Gemini and Vertex AI gateway presets, GitHub install-only egress window, and built-in `maven` / `node` egress allow-lists.
{{< status-refs >}}[Model gateway]({{< relref "/docs/install/gateway.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Developer ergonomics & `maku.ogenki.io`" tag="v0.56–v0.58.1" >}}
Auto-rebase on PR conflicts, **Try it** PR footer, `maku why` / `help`, **New task** picker, per-repo runtime image/size, `access.start: write`, dedicated docs site with `/demo/` replay, and macOS Bash 3.2 demo portability.
{{< status-refs >}}[Cheat sheet]({{< relref "/docs/guide/cheat-sheet.md" >}}) · [User guide]({{< relref "/docs/guide/_index.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

## Capabilities today {#landed}

<span id="experimental"></span><span id="class-modes"></span>

Every shipped capability appears once below, grouped by subsystem. Evidence links point to [ai-native-ref](https://github.com/Smana/ai-native-ref) validation runbooks and session logs.

<div class="maku-status-note">
<strong>Default merge posture:</strong> every starter merge policy runs in <code>shadow</code> mode out of the box, so every pull request waits for a maintainer's approval until a repository explicitly promotes a policy to <code>live</code>.
</div>

{{< status-filter >}}

<div id="maku-capabilities-scope">

{{< status-ledger title="Intake and developer entry" variant="capabilities" >}}

{{< status-row title="Natural-language handoff and confirmation form" state="live" >}}
Turn a plain-language request into a structured issue draft with a confirmation form and diff-driven shadow merge gate.
{{< status-refs >}}[v4 validation](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/28-v4-aws-validation.md) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-11-16.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Slack and local coding agents (`maku` MCP + `/maku`)" state="live" >}}
Start, follow, and inspect tasks from Slack threads or local coding agents (Claude Code, OpenCode, Cursor, Codex, Copilot, Gemini).
{{< status-refs >}}[Slack runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/22-slack.md) · [Agents runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/19-factory-from-your-agent.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="RunLore alert-to-fix handoff and verdicts" state="live" >}}
RunLore investigates alerts, hands off fix proposals via signed webhooks, and records post-merge alert verdicts.
{{< status-refs >}}[RunLore]({{< relref "/docs/concepts/runlore.md" >}}) · [A2A runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/20-runlore-agent-to-agent.md) · [KB runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/25-runlore-kb-phase-1.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Default spec and multi-PR draft submission" state="live" tag="v0.59" >}}
Coding agents compile any local spec or conversation into Maku's elastic Default Spec and submit `1..5` `dependsOn`-linked PR slices deterministically through `handoff({issues})` — zero broker LLM calls, private-repo safe, and `wholePlans` enabled by default across CLI, MCP, and Web UI. Proven on the reference cluster: a two-slice handoff filed both issues, the first opened its PR, and the dependent slice waited with zero runs.
{{< status-refs >}}[CLI & MCP]({{< relref "/docs/use/cli.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Developer ergonomics: auto-rebase, `maku why`, and the New task picker" state="live" tag="v0.56–v0.59" >}}
Auto-rebase on PR conflicts (a conflicting agent PR was rebased by a fix run, re-reviewed, and merged by the merger App on the maintainer's approval of the new head), `maku why` and `maku help`, and the Web UI **New task** repository picker are proven on the reference cluster.
{{< status-refs >}}[Cheat sheet]({{< relref "/docs/guide/cheat-sheet.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02-residuals.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Developer ergonomics: Try it footer, allow-lists, runtimes, and write-access start" state="shipped" tag="v0.56–v0.58" >}}
A per-repository `runtime.size` is proven on the reference cluster (`medium` gave the run pod 4 CPU and 8 Gi limits). The `node` allow-list opened `nodejs.org` at the proxy, but the `maven` profile's Java install was refused by the tool-install allow-list ([maku#884](https://github.com/Smana/maku/pull/884) proposes the fix). The **Try it** PR footer (written only where a repository declares `enforceOutputs`), runtime images and `access.start: write` (under enforced per-person caps) await live proof.
{{< status-refs >}}[Cheat sheet]({{< relref "/docs/guide/cheat-sheet.md" >}}) · [Make a repository ready]({{< relref "/docs/use/make-a-repository-ready.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-03-sre-loop-gap.md#side-drill-runtimesize-and-the-mavennode-profiles){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Sandboxed execution and security" variant="capabilities" >}}

{{< status-row title="End-to-end issue-to-PR factory stack" state="live" >}}
A labelled issue becomes a reviewed pull request via `maku-run-controller`, `maku-broker`, `maku-factory`, `maku-gateway`, CRDs, and `maku-slack`.
{{< status-refs >}}[Architecture]({{< relref "/docs/concepts/architecture.md" >}}) · [End-to-end run](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/07-end-to-end.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="gVisor sandbox, per-run tokens, and default-deny egress" state="live" >}}
Sandboxed runs receive short-lived per-run model and GitHub tokens, default-deny network policies, and closed egress allow-lists.
{{< status-refs >}}[Security]({{< relref "/docs/concepts/security.md" >}}) · [Run-controller proof](https://github.com/Smana/ai-native-ref/pull/383){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="GitHub release-download install egress window" state="live" >}}
Opens release-download hosts only while pinned toolchains install at pod boot, then closes them before the agent starts.
{{< status-refs >}}[Egress drill](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/31-github-egress-drill.md) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-github-egress-drill-2026-11-27.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Spot and node preemption recovery" state="live" >}}
A run lost to node disruption or spot preemption resumes from its pushed branch and room log without starting over.
{{< status-refs >}}[Disruption runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/10-disruption.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Scoper, judge, repo checks, test-first contracts, and splitting" state="live" >}}
Structured roles bound scope, verify repository checks, write failing test contracts first, and split oversized issues into parts.
{{< status-refs >}}[Roles]({{< relref "/docs/concepts/roles.md" >}}) · [Tester](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/21-test-first-tester.md) · [Splitter](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/17-splitter.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="OpenCode default harness and stage-list workflows" state="live" >}}
OpenCode runs unlabelled tasks where the `Factory` sets `defaults.harness: opencode`, as the reference cluster does; the built-in default is OpenHands (`harness:openhands` selects it per task, and automatically for Vertex tasks until [maku#798](https://github.com/Smana/maku/issues/798)); workflows run as stage lists with step-up retries. The `report`, `plan-first` (with `/factory plan approve`) and `factory/review` acts are proven live on the reference cluster.
{{< status-refs >}}[OpenCode]({{< relref "/docs/concepts/opencode-harness.md" >}}) · [Factory]({{< relref "/docs/concepts/factory.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Browser visual verification and loopback service sidecars" state="live" tag="v0.57.2–v0.59" >}}
Opt-in `maku-browser` Playwright sidecar with vision aliases and screenshot strip, plus loopback PostgreSQL and Redis sidecars inside sandboxed run pods. Proven on the reference cluster: an inline screenshot reached the room's strip with its `filename` stripped by the gate.
{{< status-refs >}}[Browser verification]({{< relref "/docs/use/browser-verification.md" >}}) · [Services]({{< relref "/docs/use/make-a-repository-ready.md#services" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Untrusted-input hardening (H0 contracts, H1 audit)" state="live" tag="opt-in" >}}
Off by default. In `audit` mode on the reference cluster, the canary token, `inputTrust` and `output_shadowed` events are recorded for pushes and pull requests, and counted by `maku_factory_hardening_shadow_total`. Enforcement (H2–H5) is active work.
{{< status-refs >}}[Hardening]({{< relref "/docs/concepts/hardening.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Collaborative rooms and steering" variant="capabilities" >}}

{{< status-row title="Attended rooms, live steering, and private-repo visibility" state="live" >}}
People follow, steer, and approve in attended rooms; private-repository visibility enforces GitHub permissions and the user's account link.
{{< status-refs >}}[Web UI]({{< relref "/docs/use/web-ui.md" >}}) · [Private repos](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/11-v1-validation.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Conversational UX upgrades" state="live" >}}
The Slack v5 Events API (`transport: events`) is proven on the reference cluster: App Home, DM `status` limited to public repositories, thread re-plans, **Quick** pin, signed `confirm:task` filing, `@factory status` in a filed thread, signed `confirm:stop`, and `room.ended` webhook narration. So are the unified needs list (the same items through `GET /api/needs`, the MCP `inbox` tool and the Web UI), the return brief (`brief/v1`, with `since`), and a `forge.push` approval decided on the room page before the run pushed.
{{< status-refs >}}[Follow and steer]({{< relref "/docs/guide/following-and-steering.md" >}}) · [Slack App]({{< relref "/docs/use/slack.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md) · [Residuals](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02-residuals.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Slack push approval" state="live" tag="v0.59.0" >}}
A maintainer approves a factory run's `forge.push` from the signed Slack card ("Allow the push", `decide:approve`). Proven on the reference cluster with v0.59.0: the task room listed the repository maintainer as an approver ([maku#881](https://github.com/Smana/maku/pull/881)), the Slack click was recorded as a signed decision (`result=approved`), and the run pushed and opened its pull request.
{{< status-refs >}}[Slack App]({{< relref "/docs/use/slack.md" >}}) · [Task](https://github.com/Smana/ai-native-ref/issues/718) · [Pull request](https://github.com/Smana/ai-native-ref/pull/719){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Animated room rail" state="shipped" >}}
The animated room rail awaits live proof.
{{< status-refs >}}[Web UI]({{< relref "/docs/use/web-ui.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Self-improving SRE loop with RunLore" state="shipped" tag="partial" >}}
Proven on the reference cluster: RunLore filed a knowledge gap, a Maku agent drafted the entry under a shadow `docs` decision, a maintainer reviewed and merged it, and RunLore's instant recall matched it on the next incident (0.90); verification then rejected that recall ([runlore#643](https://github.com/Smana/runlore/issues/643)), so the loop is not closed. The remediation path ran from alert to an agent-authored fix, merged and recovered, but RunLore's verification is not wired ([maku#886](https://github.com/Smana/maku/issues/886)), so no `kb-entries` entry followed. The factory did not act on an approval after a human-requested revision ([maku#887](https://github.com/Smana/maku/issues/887)). Reviewing drafted knowledge, `factory/publish` and merges stay human.
{{< status-refs >}}[Use case]({{< relref "/docs/use-cases/self-improving-sre-loop.md" >}}) · [Gap leg](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-03-sre-loop-gap.md) · [Remediation leg](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-03-sre-loop-remediation.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Multi-repository coordination (`plan` mode)" state="live" tag="plan mode" >}}
Cross-repository planning works in `plan` mode, proven on the reference cluster across two repositories with zero mutations; exact-commit worktrees and typed integration checks stay inert until repository authority and hardening ship.
{{< status-refs >}}[Multi-repository]({{< relref "/docs/concepts/multi-repository.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Repository lessons, taught first (slice 1)" state="live" >}}
Maintainers teach repository lessons with `/factory remember`, the room **Remember this** action, `/learning`, and `maku learning`; the factory recalls up to eight active lessons into implementer and reviewer briefs, rooms show recalled lessons with **Not relevant here** and **Stop**, `/factory forget` stops them, and `task chart:lessons:k3d` proves the loop end to end on k3d ([workflow](https://github.com/Smana/maku/blob/main/.github/workflows/demo-e2e.yaml)).
{{< status-refs >}}[Use learning]({{< relref "/docs/use/learning.md" >}}) · [Learning reference]({{< relref "/docs/reference/learning.md" >}}) · [ADR-0063]({{< relref "/docs/decisions/0063-learning-taught-first.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Repository lessons lifecycle, votes, dormancy, and codify (slice 2)" state="live" >}}
Maintainers edit lessons with optimistic version history, three distinct **Not relevant here** votes suspend a lesson until resumed, unused active lessons go dormant after 90 days, the recall cap banner surfaces omitted rules, `Agent-Lessons` records recalled lesson IDs in the PR provenance footer, and **Codify** / `maku learning codify` opens a steering-note PR that marks the lesson `codified` once merged. Proven on the reference cluster: a resumed run recalled its lessons, duplicate **Not relevant here** votes counted once, and **Codify** opened its steering-note PR.
{{< status-refs >}}[Use learning]({{< relref "/docs/use/learning.md" >}}) · [Learning reference]({{< relref "/docs/reference/learning.md" >}}) · [ADR-0063]({{< relref "/docs/decisions/0063-learning-taught-first.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Merge gates and upkeep routines" variant="capabilities" >}}

{{< status-row title="Earned auto-merge and post-merge revert breaker" state="live" >}}
Link fixes and their reverts merge without a person under a live `MergePolicy`; a regression pauses the policy until agreed merges restore it.
{{< status-refs >}}[Auto-merge drill](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/12-live-auto-merge-drill.md) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-10-30.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Exact-head maintainer approve-to-merge" state="live" >}}
A maintainer approves the exact reviewed commit head to merge it through the merger App.
{{< status-refs >}}[Approve-to-merge results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-10-30.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Upkeep routines catalog, `/routines` UI, and preview validation" state="live" tag="v0.58.0" >}}
All six starter `Routine` objects, `/routines` overview/catalog/configurator, preview/ceiling validation, and isolated `upkeepDailyUSD` budgets work live; measuring rolling merge yield and live yield-breaker trips on active repositories is next.
{{< status-refs >}}[Upkeep routines]({{< relref "/docs/use/upkeep-routines.md" >}}) · [v0.58.0](https://github.com/Smana/maku/releases/tag/v0.58.0){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="`kb-gaps` routine (`issues` probe)" state="shipped" tag="v0.59" >}}
Turns RunLore's `knowledge-gap` issues into one untrusted task per run, skipping gaps by resource. Its first live run filed an untrusted task for the oldest gap with its input trust recorded, opened a drafted entry, and then escalated when its run budget ran out; no drafted entry from it has been merged yet.
{{< status-refs >}}[Upkeep routines]({{< relref "/docs/use/upkeep-routines.md#drafting-knowledge-base-entries-from-gap-issues" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-03-sre-loop-gap.md#the-kb-gaps-routines-first-live-run){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Repository-declared merge policies (`MergePolicy`)" state="live" tag="stage: manage" >}}
With `policyManagement.stage: manage` on the reference cluster: dual evaluation records each repository's divergence, the Policies page's bindings editor previews and backtests a change ([a known backtest defect](https://github.com/Smana/maku/issues/876)), `factory/hold` holds a merge, and `maku policy simulate` replays the conformance fixtures. Repository cutover (`classAuthority: repository`) and remembered approvals stay opt-in.
{{< status-refs >}}[Merge policies]({{< relref "/docs/use/merge-policies.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02-residuals.md) · [Dual evaluation](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-01.md) · [`factory/hold`](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-11-16.md) · [Simulation](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-merge-policy-stages-1-2-2026-11-08.md){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Models, budgets, and operations" variant="capabilities" >}}

{{< status-row title="Model gateway, data-class routing, and cache-aware USD metering" state="live" >}}
Model calls are authenticated per run, routed by data class, and metered in USD with cache-aware pricing.
{{< status-refs >}}[ADR-0053]({{< relref "/docs/decisions/0053-agent-router-on-agentgateway.md" >}}) · [Providers]({{< relref "/docs/concepts/providers.md" >}}) · [Budgets runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/04-gateway-secrets-budgets.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="`/settings` environment, versions, and skew posture" state="live" tag="v0.58.0" >}}
Broker and factory versions (with skew indicator) and bounded cluster posture served via `GET /api/install`.
{{< status-refs >}}[Web UI]({{< relref "/docs/use/web-ui.md#settings-and-environment" >}}) · [v0.58.0](https://github.com/Smana/maku/releases/tag/v0.58.0){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Gemini on Vertex AI presets" state="live" >}}
`gemini-standard` and `gemini-light` serve public work keyless: through GKE Workload Identity, and from the AWS reference cluster through workload identity federation, with no stored key. Vision checks passed, and a `thorough` task ran three stages on Gemini through to a pull request. The paired cost and merge-rate comparison against `agent-default` belongs to the workflow and model trials below.
{{< status-refs >}}[Providers]({{< relref "/docs/concepts/providers.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-01.md) · [GKE results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-gemini-2026-11-27.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Laptop quickstart (`task demo`)" state="shipped" >}}
Runs end to end on kind or k3d; outside-user onboarding checks on fresh laptops remain.
{{< status-refs >}}[Quickstart]({{< relref "/docs/get-started/quickstart.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

</div>

## In progress {#in-progress}

<span id="v3x"></span>

Work actively being validated or built right now.

{{< status-ledger variant="active" >}}

{{< status-row title="Merge policies: shadow to repository authority" state="active" >}}
Closing dual-decision validation with no unexplained disagreement, then cutting over to `classAuthority: repository` with central guardrails, generated policy-bot rules, and `maku policy init`.
{{< status-refs >}}[UX review](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-11-08-merge-policy-ux-review.md#the-proposal-ranked){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Untrusted-input hardening (H2–H5)" state="active" tag="H2–H5" >}}
Enforced non-code outputs, enforced pushes, filtered reads, and readiness drills.
{{< status-refs >}}[Hardening]({{< relref "/docs/concepts/hardening.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Planner grounding" state="active" >}}
Checking factual claims in a natural-language request against the repository before proposing an issue.
{{< /status-row >}}

{{< status-row title="Workflow and model trials" state="active" >}}
Comparing `quick`, `standard`, and `careful` workflows by cost per merged pull request and merge rate.
{{< status-refs >}}[Design](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-11-14-workflows-review-design.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="First-class chat and Slack v5" state="active" tag="Slack" >}}
All four implementation phases have shipped on `main`: Postgres chat storage, `human.chat` config, broker-verified proofs, and the three-key budget ledger ([#831](https://github.com/Smana/maku/pull/831)); the Slack v5 adapter on a provider-agnostic `internal/chat`, Socket Mode by default with zero public ingress and no Kubernetes access, DM cockpit, App Home, optional team feed, author-only two-step filing, and an Events API edge that holds no signing secret ([#841](https://github.com/Smana/maku/pull/841)); the conversational loop — plan and split cards, `steer` and `amend` (mirrored to the issue and quoted in every later brief), `inbox` and `my tasks`, and live Tier-1 natural-language intents that only ever draw a Confirm ([#846](https://github.com/Smana/maku/pull/846)); and one-toggle umbrella Helm consolidation (`global.slack`), `maku install` Socket Mode onboarding, and updated reader documentation ([#848](https://github.com/Smana/maku/pull/848)). The Events API transport passed its live acceptance proofs on the reference cluster under `v0.59.0-rc.3` ([Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md)). Next: the Socket Mode cutover and a live Slack push-approval click.
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-29-first-class-chat-and-slack-v5-design.md) · [Slack App]({{< relref "/docs/use/slack.md" >}}) · [#441](https://github.com/Smana/maku/pull/441){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Repository lessons: proposals and reach" state="active" tag="Learning" >}}
Slices 0 (reset), 1 (teach and recall), and 2 (versioned edits, 3-vote suspension, dormancy, cap report, codify PRs, and `Agent-Lessons` provenance) have shipped. Next: machine-proposed lessons from maintainer corrections (slice 3) and Slack/human MCP reach (slice 4).
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-12-01-learning-teach-first-design.md#delivery) · [ADR-0063]({{< relref "/docs/decisions/0063-learning-taught-first.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

## Agent Factory v5: proven in the field {#v5}

v4 lets anyone run Maku standalone; v5 proves Maku with an external GitHub and Kubernetes engineering team on real private repositories as an Apache-2.0 open-source collaboration ([Tier-1 Pilot]({{< relref "/docs/get-started/pilot.md" >}}), [v5 roadmap spec](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-11-22-v5-roadmap-design.md)).

{{< status-ledger variant="v5" >}}

{{< status-row title="Pre-pitch readiness and Tier-1 database adoption" tag="Pre-pitch" >}}
Private-repository planning, Tier-1 hardened bundled PostgreSQL (PVC, TLS, automatic three-role bootstrap, optional S3/GCS backups) plus a one-step Tier-2 CNPG/external-DB bootstrapper, one recorded generic Kubernetes Helm install, and outside-user laptop quickstart checks.
{{< status-refs >}}[Quickstart]({{< relref "/docs/get-started/quickstart.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="External team pilot on private repositories" tag="Pilot" >}}
One GitHub and Kubernetes team runs a Tier-1 Pilot (one GitHub App, shadow merge gate, bundled PostgreSQL, standard OIDC/Ingress or Slack Socket Mode, mandatory gVisor) and lands at least ten merged pull requests alongside hardening (H1–H5), team RBAC (`write` access and GitHub Teams), and per-repository runtime images.
{{< status-refs >}}[Tier-1 Pilot]({{< relref "/docs/get-started/pilot.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Pluggable three-tier harnesses" tag="Harnesses" >}}
OpenCode (the reference cluster's default through `defaults.harness`) and OpenHands (the built-in default); next: OpenCode on Gemini/Vertex once agentgateway translates exclusive schema bounds ([maku#798](https://github.com/Smana/maku/issues/798)), weekly cost and merge-rate tracking against OpenHands, and best-effort bring-your-own Claude Code.
{{< status-refs >}}[OpenCode]({{< relref "/docs/concepts/opencode-harness.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Upkeep routines in production" tag="Upkeep" >}}
Bind starter and custom routines (`dead-links`, `renovate-red`, `doc-drift`, and repository hygiene) across `propose` → `draft` → `pr`, track rolling merge yield and `$/merged` via the weekly Slack digest, and prove the yield breaker live.
{{< status-refs >}}[Upkeep routines]({{< relref "/docs/use/upkeep-routines.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Slack security model and Socket Mode" tag="Slack" >}}
Hybrid personal-bound principals over one workspace bot (no personal Slack user tokens): DM intake with dynamic per-user repository access and per-person USD budgets, author-only thread isolation, Socket Mode as the zero-public-ingress default, and broker-verified `X-Slack-Signature` in Events API mode. The adapter and its chart ship these; what remains is the field proof with an outside team.
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-29-first-class-chat-and-slack-v5-design.md) · [Slack App]({{< relref "/docs/use/slack.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Outcome analytics and live merge proof" tag="Analytics" >}}
Join merge rate, revert rate, human wait time, and USD cost per merged pull request into one view by repository, policy, model, and workflow; prove at least one engineering class beyond `docs-links` (`deps-patch` or `docs`) live with a revert drill and a second-family reviewer.
{{< status-refs >}}[ADR-0058]({{< relref "/docs/decisions/0058-reviewer-on-another-model.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Local pre-push policy check (`maku policy check` + MCP)" tag="DevEx" >}}
Fetch a repository's resolved `MergePolicy` rules and guardrails from the factory and evaluate the local `git diff` (branch commits, working tree, and untracked files) plus added-line `gitleaks` scanning 100% locally in `maku policy check` and the `policy_check` MCP tool before pushing.
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-29-local-policy-check-design.md) · [Merge policies]({{< relref "/docs/use/merge-policies.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Zero-config file-hotspot and past-incident hints" tag="Review" >}}
Match a pull request's changed files against recent reverts, regressions, `factory/wrong` calls, and RunLore fixes (90-day window, cached in memory) to inject bounded `FILE-HISTORY` context into reviewer briefs and a crisp advisory callout on maintainer hand-offs — silent when there is no overlap.
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-29-file-hotspot-hints-design.md) · [Roles]({{< relref "/docs/concepts/roles.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Repository lessons: proposals and reach" tag="Learning" >}}
After slices 1–2: lessons proposed from maintainer corrections and accepted in one reply (slice 3); Slack and human MCP (slice 4).
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-12-01-learning-teach-first-design.md#delivery){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Time-boxed `kagent` and Agent Substrate check" tag="Post-pilot" >}}
After the first external team pilot ships, spend at most two days rerunning the substrate comparison against current releases and reconsideration triggers.
{{< status-refs >}}[ADR-0062]({{< relref "/docs/decisions/0062-agent-runtime-remains-agent-sandbox.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

## On the horizon {#later}

<span id="v4"></span><span id="v4-core"></span><span id="v4-increments"></span>

Directions gated by partner demand, prerequisites, or tracked engineering follow-ups.

{{< status-ledger title="Partner-triggered fast-follows" variant="horizon" >}}

{{< status-row title="PR continuation loop, cloud-to-local takeover, and review inbox" >}}
Fix inline review comments and merge conflicts, pull stalled runs locally (`maku takeover`), and give maintainers one risk-ranked review queue.
{{< /status-row >}}

{{< status-row title="Multi-repository coordination execution" >}}
Starts when repository merge authority and untrusted-input hardening are both live.
{{< status-refs >}}[Prerequisites]({{< relref "/docs/concepts/multi-repository.md#execution-prerequisites" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Two-pane room page" >}}
Task panel on the left, live stream and steering dock on the right.
{{< status-refs >}}[Room design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-10-15-room-readability-design.md#later-two-panes){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Tracked engineering follow-ups" variant="horizon" >}}

{{< status-row title="OpenCode on Vertex, `GOPROXY`, CI logs, harness logs, and review pins" >}}
Tracked follow-ups: [maku#798](https://github.com/Smana/maku/issues/798) (OpenCode on Vertex), [maku#808](https://github.com/Smana/maku/issues/808) (in-cluster `GOPROXY`), [maku#804](https://github.com/Smana/maku/issues/804) (server-side CI log tool), [maku#801](https://github.com/Smana/maku/issues/801) (post-pod harness logs), and [maku#797](https://github.com/Smana/maku/issues/797) (`model:`/`harness:` pins on `factory/review`).
{{< /status-row >}}

{{< status-row title="End-to-end OTel spans across bridge → broker → store" >}}
Propagate W3C `traceparent` on every hop across rooms and factory (`AGENTS.md`, Observability).
{{< /status-row >}}

{{< status-row title="Schema cleanup: drop `rooms.bridge_seen_at`" >}}
Once every running broker no longer writes the column.
{{< status-refs >}}[Room log]({{< relref "/docs/reference/room-log.md#schema" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Longer-term triggers" variant="horizon" >}}

{{< status-row title="Recorded standalone installs (GKE and kubeadm)" >}}
Chart defaults proved on standalone clusters beyond the reference deployment.
{{< /status-row >}}

{{< status-row title="Reviewer calibration, GitLab / Jira / Linear, event triggers, and signed provenance" >}}
Driven by partner demand or a funded evaluation bench; Gemini preset already ships in `maku-gateway` with lower-effort rerun and paired comparison next.
{{< /status-row >}}

{{< status-row title="Platform-agnostic spin-out review" >}}
Reached when 2 of 4 triggers hold: daily use, AHP 1.0 still omitting identity/audit, second harness/runtime needed, or outside demand (`AGENTS.md`, Seams).
{{< /status-row >}}

{{< /status-ledger >}}

## Known limitations {#before-v3}

Sharp edges to know before adopting Maku today.

{{< status-ledger variant="limits" >}}

{{< status-row title="Private-repository conversational planning" state="limit" >}}
Natural-language planning (`handoff({text})`) on a private repository requires `Repository.spec.privateCode.acknowledged: true` and an `internal`-class planner route (`human.intake.plan.internal`); from Slack, it also requires `global.slack.allowPrivateRepos: true` (off by default, so private rooms appear only as restricted stubs in Slack). Without an internal planner route, submit a compiled Default Spec via `handoff({issues})` (zero broker LLM calls, private-repo safe) or file the issue directly on GitHub.
{{< /status-row >}}

{{< status-row title="GitHub Actions logs in the completion judge" state="limit" tag="#804" >}}
A completion judge can quote a CI log only when the sandbox's egress allow-list reaches GitHub's Actions log host.
{{< status-refs >}}[maku#804](https://github.com/Smana/maku/issues/804){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Queued tasks whose issue closed" state="limit" tag="#811" >}}
A queued task whose GitHub issue was closed before dispatch still starts.
{{< status-refs >}}[maku#811](https://github.com/Smana/maku/issues/811){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Unserved repository labels" state="limit" tag="#784" >}}
Adding `factory/ready` on a repository the factory does not serve produces no response.
{{< status-refs >}}[maku#784](https://github.com/Smana/maku/issues/784){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Late cost settlement and approval-binding edges" state="limit" tag="#279 · #280 · #304" >}}
Some final costs settle after task status is written, and a few approval-binding edge cases remain.
{{< status-refs >}}[maku#279](https://github.com/Smana/maku/issues/279) · [maku#280](https://github.com/Smana/maku/issues/280) · [maku#304](https://github.com/Smana/maku/issues/304){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Mistral as an implementer" state="limit" >}}
Mistral can spend an entire run budget on a small change and is not recommended as an implementer model.
{{< /status-row >}}

{{< /status-ledger >}}
