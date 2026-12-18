---
title: Status and roadmap
linkTitle: Status
weight: 85
diataxis: explanation
aliases:
  - /docs/roadmap/
description: "What Maku does today (proven live vs. awaiting live proof), what v0.61.0 added, active work, the v5 roadmap, and known limitations."
---

Use this page to see what works in Maku today, what the latest release added, what is landing next, and where the v5 roadmap goes. **Proven live** means demonstrated end to end on a real Kubernetes cluster and recorded in a runbook; **Awaiting live proof** means built and shipped in a Maku release, awaiting field evidence or switched off by default. Release-by-release detail lives in the [release notes](https://github.com/Smana/maku/releases) and the [ai-native-ref runbooks](https://github.com/Smana/ai-native-ref/tree/main/docs/runbooks/agent-factory).

{{< status-strip >}}
<li><span class="maku-status-dot maku-status-dot-live" aria-hidden="true"></span><strong>v0.61.0</strong><span>latest tag · <a href="https://github.com/Smana/maku/releases/tag/v0.61.0">Release notes</a> · <a href="{{< relref "/docs/operate/upgrading.md#v0610" >}}">Upgrading</a></span></li>
<li><strong>v1alpha1</strong><span>CRD APIs</span></li>
<li><strong>shadow</strong><span>default merge gate</span></li>
<li><span>Reference cluster:</span><a href="https://airef.ogenki.io/docs/status/">airef.ogenki.io › Status</a></li>
{{< /status-strip >}}

## What works today {#landed}

<span id="experimental"></span><span id="class-modes"></span>

Every capability appears once, grouped by area, proven-live rows first. Evidence links point to [ai-native-ref](https://github.com/Smana/ai-native-ref) validation runbooks; the latest pass ran on the `aws-0` reference cluster under `v0.59.0-rc.1`–`rc.3` and `v0.59.0` ([2026-12-02](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md), [residuals](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02-residuals.md), [SRE loop gap leg](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-03-sre-loop-gap.md), [remediation leg](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-03-sre-loop-remediation.md)).

<div class="maku-status-note">
<strong>Default merge posture:</strong> every starter merge policy runs in <code>shadow</code> mode out of the box, so every pull request waits for a maintainer's approval until a repository explicitly promotes a policy to <code>live</code>.
</div>

{{< status-filter >}}

<div id="maku-capabilities-scope">

{{< status-ledger title="Intake and developer entry" variant="capabilities" >}}

{{< status-row title="Natural-language handoff and confirmation form" state="live" >}}
Turn a plain-language request into a structured issue draft with a confirmation form and a diff-driven shadow merge gate.
{{< status-refs >}}[v4 validation](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/28-v4-aws-validation.md) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-11-16.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Default Spec and multi-PR draft submission" state="live" tag="v0.59.0" >}}
Coding agents compile a local spec or conversation into the elastic Default Spec and submit `1..5` `dependsOn`-linked slices through `handoff({issues})`, with zero broker LLM calls (`wholePlans` on by default). Proven live: a two-slice handoff filed both issues, the first opened its PR, and the dependent slice waited with zero runs.
{{< status-refs >}}[CLI & MCP]({{< relref "/docs/use/interfaces/cli.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Local coding agents and Slack (`maku` MCP + `/maku`)" state="live" >}}
Claude Code and OpenCode (tested), Codex, Cursor, Copilot, and Gemini (registered, not tested), or Slack.
{{< status-refs >}}[Agents runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/19-factory-from-your-agent.md) · [Slack runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/22-slack.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Developer ergonomics" state="live" >}}
Auto-rebase on PR conflicts, `maku why` and `maku help`, the Web UI **New task** repository picker, per-repository `runtime.size`, the `maven` profile's Java install (`mise-java.jdx.dev` + Temurin 21, proven live on `gcp-0`), and `maku repo lint` with published JSON Schemas.
{{< status-refs >}}[Cheat sheet]({{< relref "/docs/use/cheat-sheet.md" >}}) · [Make a repository ready]({{< relref "/docs/use/repositories/make-a-repository-ready.md" >}}) · [CLI reference]({{< relref "/docs/reference/cli.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Developer ergonomics: awaiting live proof" state="shipped" >}}
Per-repository runtime images, `access.start: write`, direct MCP (sign-in, loop, skills, thin relay: [#912](https://github.com/Smana/maku/pull/912), [#989](https://github.com/Smana/maku/pull/989), [#1004](https://github.com/Smana/maku/pull/1004)), and agent UX ([#984](https://github.com/Smana/maku/pull/984)–[#995](https://github.com/Smana/maku/pull/995)).
{{< status-refs >}}[CLI & MCP]({{< relref "/docs/reference/cli.md#the-mcp-server" >}}) · [Acceptance runbook]({{< relref "/docs/contributing/direct-mcp-acceptance.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Finish-line batch: awaiting live proof" state="shipped" tag="v0.62.0" >}}
Merge-path split (`mergePath`, `pr_outcomes_total`, `maku stages`, [#975](https://github.com/Smana/maku/pull/975)); vouched stopped PRs reviewed ([#976](https://github.com/Smana/maku/pull/976)); `maku approve` and 30 s escalated-PR polling ([#977](https://github.com/Smana/maku/pull/977)); up-front by-hand paths and truthful stops ([#979](https://github.com/Smana/maku/pull/979)); reviewer provider holds ([#970](https://github.com/Smana/maku/pull/970)); dollar-binding caps ([#980](https://github.com/Smana/maku/pull/980)); in-pod wrap-up, checkpoint, and stall save ([#973](https://github.com/Smana/maku/pull/973)); branch-continuation retries ([#981](https://github.com/Smana/maku/pull/981)); quarter-run revision clamp ([#971](https://github.com/Smana/maku/pull/971)).
{{< status-refs >}}[Merging]({{< relref "/docs/use/workflow/merging.md" >}}) · [Budgets]({{< relref "/docs/reference/budgets.md" >}}) · [When things go wrong]({{< relref "/docs/use/workflow/when-things-go-wrong.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Runs, sandbox, and security" variant="capabilities" >}}

{{< status-row title="End-to-end issue-to-PR factory stack" state="live" >}}
A labelled issue becomes a reviewed pull request via `maku-run-controller`, `maku-broker`, `maku-factory`, `maku-gateway`, the CRDs, and `maku-slack`.
{{< status-refs >}}[Architecture]({{< relref "/docs/concepts/architecture.md" >}}) · [End-to-end run](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/07-end-to-end.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="gVisor sandbox, per-run tokens, and default-deny egress" state="live" >}}
Sandboxed runs get short-lived per-run model and GitHub tokens, default-deny network policies, and closed egress allow-lists; GitHub's release-download hosts open only while pinned toolchains install, then close before the agent starts.
{{< status-refs >}}[Security]({{< relref "/docs/concepts/security.md" >}}) · [Run-controller proof](https://github.com/Smana/ai-native-ref/pull/383) · [Egress drill](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/31-github-egress-drill.md) · [Egress results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-github-egress-drill-2026-11-27.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Spot and node preemption recovery" state="live" >}}
A run lost to node disruption or spot preemption resumes from its pushed branch and room log, and the room shows the disruption notice.
{{< status-refs >}}[Disruption runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/10-disruption.md) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Scoper, judge, repo checks, test-first contracts, and splitting" state="live" >}}
Structured roles bound scope, verify repository checks, write failing test contracts first, and split oversized issues into parts.
{{< status-refs >}}[Roles]({{< relref "/docs/concepts/roles.md" >}}) · [Tester](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/21-test-first-tester.md) · [Splitter](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/17-splitter.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="OpenCode harness and stage-list workflows" state="live" >}}
OpenCode runs unlabelled tasks where the `Factory` sets `defaults.harness: opencode`, as the reference cluster does; the built-in default is OpenHands (`harness:openhands`, and automatically for Vertex tasks until [maku#798](https://github.com/Smana/maku/issues/798)). Workflows run as stage lists with step-up retries; the `report`, `plan-first` (`/factory plan approve`) and `factory/review` acts are proven live.
{{< status-refs >}}[OpenCode]({{< relref "/docs/use/repositories/opencode-harness.md" >}}) · [Factory]({{< relref "/docs/concepts/factory.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Browser visual verification and loopback service sidecars" state="live" >}}
Opt-in `maku-browser` Playwright sidecar with vision aliases and the room's screenshot strip, plus loopback PostgreSQL and Redis sidecars in sandboxed run pods. Proven live: an inline screenshot reached the strip with its `filename` stripped by the gate.
{{< status-refs >}}[Browser verification]({{< relref "/docs/use/repositories/browser-verification.md" >}}) · [Services]({{< relref "/docs/use/repositories/make-a-repository-ready.md#services" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Sandbox checks once per head and toolchain egress" state="live" tag="v0.61.0" >}}
Implementers run diff-selected `.github/agent-checks.yaml` steps once per pushed head and publish results through `room_checks`; reviewers read that result. Install-only egress allow-lists and default-branch `prefetch` close before the agent starts (proven live on `gcp-0`).
{{< status-refs >}}[Make a repository ready]({{< relref "/docs/use/repositories/make-a-repository-ready.md" >}}) · [Upgrading]({{< relref "/docs/operate/upgrading.md#v0610" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Read-only cluster MCP tools for runs" state="shipped" tag="v0.60.0" >}}
Triager runs call allow-listed read-only cluster MCP servers (Flux, VictoriaLogs, VictoriaMetrics) via the broker proxy ([maku#897](https://github.com/Smana/maku/pull/897)).
{{< status-refs >}}[Cluster tools]({{< relref "/docs/install/cluster-tools.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Untrusted-input hardening (H0 contracts, H1 audit)" state="live" tag="opt-in" >}}
Off by default. In `audit` mode the canary token, `inputTrust` and `output_shadowed` events are recorded for pushes and pull requests and counted by `maku_factory_hardening_shadow_total`. Enforcement (H2–H5) is built but not yet proven live (next row).
{{< status-refs >}}[Hardening]({{< relref "/docs/concepts/hardening.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Untrusted-input hardening (H2–H5)" state="shipped" tag="opt-in" >}}
Built and documented: H2 safe-output enforcement (`enforceOutputs` and the **Try it** PR footer), H3 enforced pushes, H4 filtered reads (`forge_read`), and H5. Reference cluster runs `mode: audit` (H1 above).
{{< status-refs >}}[Hardening]({{< relref "/docs/concepts/hardening.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Rooms, chat, and steering" variant="capabilities" >}}

{{< status-row title="Attended rooms, live steering, and private-repo visibility" state="live" >}}
People follow, steer, and approve in attended rooms; private-repository visibility enforces GitHub permissions and the user's account link. A `forge.push` approval decided on the room page released the run's push.
{{< status-refs >}}[Web UI]({{< relref "/docs/use/interfaces/web-ui.md" >}}) · [Private repos](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/11-v1-validation.md) · [Residuals](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02-residuals.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Slack v5 over the Events API" state="live" tag="transport: events" >}}
Proven on the reference cluster: App Home, DM `status` limited to public repositories, thread re-plans, the **Quick** pin, signed `confirm:task` filing, `@factory status` in a filed thread, signed `confirm:stop`, and `room.ended` webhook narration. Socket Mode, the default transport, awaits its [cutover](#in-progress).
{{< status-refs >}}[Slack App]({{< relref "/docs/use/interfaces/slack.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md) · [Residuals](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02-residuals.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Slack push approval" state="live" tag="v0.59.0" >}}
A maintainer approves a factory run's `forge.push` from the signed Slack card ("Allow the push", `decide:approve`). Proven on v0.59.0: the task room listed the repository maintainer as an approver ([maku#881](https://github.com/Smana/maku/pull/881)), the click was recorded as a signed decision (`result=approved`), and the run pushed and opened its pull request.
{{< status-refs >}}[Slack App]({{< relref "/docs/use/interfaces/slack.md" >}}) · [Task](https://github.com/Smana/ai-native-ref/issues/718) · [Pull request](https://github.com/Smana/ai-native-ref/pull/719){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="First-class chat and Slack v5" state="live" tag="v0.59.0" >}}
All four phases shipped in v0.59.0 ([#831](https://github.com/Smana/maku/pull/831), [#841](https://github.com/Smana/maku/pull/841), [#846](https://github.com/Smana/maku/pull/846), [#848](https://github.com/Smana/maku/pull/848)). The Events API acceptance proofs and Slack push approval are proven live, the latter after [#881](https://github.com/Smana/maku/pull/881) and [#889](https://github.com/Smana/maku/pull/889).
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-29-first-class-chat-and-slack-v5-design.md) · [Slack App]({{< relref "/docs/use/interfaces/slack.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Needs list and return brief" state="live" >}}
One needs list through `GET /api/needs`, the MCP `inbox` tool, and the Web UI; the return brief (`brief/v1`, with `since`) says what was asked, what blocks, and what changed.
{{< status-refs >}}[Follow and steer]({{< relref "/docs/use/workflow/following-and-steering.md" >}}) · [Residuals](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02-residuals.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Web UI navigation and performance" state="live" tag="v0.59.0" >}}
Top-level **Rooms**, **Routines**, **Policies**, **Learning**, and **System**, with all 16 routes served under CSP. Static assets are cached and gzipped (`app.js` 535 → 179 KB) and a cold `/api/rooms` dropped from 921 to 45 ms.
{{< status-refs >}}[Web UI]({{< relref "/docs/use/interfaces/web-ui.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Multi-repository coordination (`plan` mode)" state="live" tag="plan mode" >}}
Cross-repository planning in `plan` mode, proven across two repositories with zero mutations; exact-commit worktrees and typed integration checks stay inert until repository authority and hardening ship.
{{< status-refs >}}[Multi-repository]({{< relref "/docs/concepts/multi-repository.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Editable queued notes and folded PR evidence" state="shipped" tag="v0.61.0" >}}
Queued notes can be edited or withdrawn across Web UI, `maku queue`, MCP, and Slack ([#930](https://github.com/Smana/maku/pull/930)); PR evidence folds into `summary/v1` ([#931](https://github.com/Smana/maku/pull/931)).
{{< status-refs >}}[Follow and steer]({{< relref "/docs/use/workflow/following-and-steering.md" >}}) · [CLI reference]({{< relref "/docs/reference/cli.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Animated room rail" state="shipped" >}}
The animated room rail awaits live proof.
{{< status-refs >}}[Web UI]({{< relref "/docs/use/interfaces/web-ui.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Projects" state="shipped" tag="opt-in" >}}
Group a feature's tasks under a GitHub umbrella issue (`/projects`): progress, needs-you, PRs, and cost, filtered by GitHub read access. Off until `projects.label` is set.
{{< status-refs >}}[Projects]({{< relref "/docs/concepts/projects.md" >}}) · [Group work in a project]({{< relref "/docs/use/repositories/projects.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Learning and RunLore" variant="capabilities" >}}

{{< status-row title="Repository lessons, taught first" state="live" tag="opt-in" >}}
Maintainers teach lessons with `/factory remember`, the room's **Remember this**, `/learning`, or `maku learning`; implementer and reviewer briefs recall up to eight. Lessons carry versioned edits, three-vote suspension, 90-day dormancy, `Agent-Lessons` PR provenance, and **Codify** into a steering-note PR. Proven live: recall with and without lessons, recall on a resumed run, duplicate **Not relevant here** votes counted once, and a codify PR; `task chart:lessons:k3d` proves the loop on k3d ([workflow](https://github.com/Smana/maku/blob/main/.github/workflows/demo-e2e.yaml)). Off unless `learning.enabled`.
{{< status-refs >}}[Use learning]({{< relref "/docs/use/learning/lessons.md" >}}) · [Learning reference]({{< relref "/docs/reference/learning.md" >}}) · [ADR-0063]({{< relref "/docs/decisions/0063-learning-taught-first.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Run skills for implementer, tester, and reviewer runs" state="shipped" tag="v0.60.0" >}}
Opt-in Agent Skills under `.agents/skills/` pinned at run start and loaded via `skill_load`; `/learning` **Skills** tab, 30-day outcomes, instant stop/resume, `skill: generate`/`remove`, recommendations, and SkillSpector scans (`maku/skill-scan`, [#900](https://github.com/Smana/maku/pull/900)).
{{< status-refs >}}[Run skills]({{< relref "/docs/use/learning/skills.md" >}}) · [Author & recommend]({{< relref "/docs/use/learning/skill-authoring.md" >}}) · [Security scan]({{< relref "/docs/use/learning/skill-security-scan.md" >}}) · [Operate]({{< relref "/docs/operate/skills.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="RunLore alert-to-fix handoff and verdicts" state="live" >}}
RunLore investigates alerts, hands off fix proposals via signed webhooks, and records post-merge alert verdicts. On v0.59.0 an alert became a proposal, a human `factory/publish`, an agent-authored fix PR, a merge, and recovery.
{{< status-refs >}}[RunLore]({{< relref "/docs/concepts/runlore.md" >}}) · [A2A runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/20-runlore-agent-to-agent.md) · [KB runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/25-runlore-kb-phase-1.md) · [Remediation leg](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-03-sre-loop-remediation.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Self-improving SRE loop with RunLore" state="shipped" tag="partial" >}}
Gap leg: RunLore filed a knowledge gap, an agent drafted the entry, a maintainer reviewed and merged it, and the next incident's instant recall matched it (0.90), but verification rejected the recall ([runlore#643](https://github.com/Smana/runlore/issues/643)). Remediation leg: fixed and recovered, but RunLore's verification is not wired ([maku#886](https://github.com/Smana/maku/issues/886)), so no entry followed. The loop is not closed; drafted knowledge, `factory/publish` and merges stay human.
{{< status-refs >}}[Use case]({{< relref "/docs/concepts/self-improving-sre-loop.md" >}}) · [Gap leg](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-03-sre-loop-gap.md) · [Remediation leg](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-03-sre-loop-remediation.md){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Merge gates and upkeep routines" variant="capabilities" >}}

{{< status-row title="Earned auto-merge, revert breaker, and exact-head approve-to-merge" state="live" >}}
Link fixes and their reverts merge without a person under a live `MergePolicy`, and a regression pauses the policy until agreed merges restore it. Elsewhere a maintainer approves the exact reviewed head to merge it through the merger App.
{{< status-refs >}}[Auto-merge drill](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/12-live-auto-merge-drill.md) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-10-30.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Repository-declared merge policies (`MergePolicy`)" state="live" tag="stage: manage" >}}
With `policyManagement.stage: manage`: dual evaluation records each repository's divergence, the Policies page previews and backtests a bindings change, `factory/hold` holds a merge, and `maku policy simulate` replays the conformance fixtures. Repository cutover (`classAuthority: repository`) and remembered approvals stay opt-in.
{{< status-refs >}}[Merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}}) · [Residuals](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02-residuals.md) · [Dual evaluation](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-01.md) · [`factory/hold`](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-11-16.md) · [Simulation](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-merge-policy-stages-1-2-2026-11-08.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Upkeep routines: catalog, `/routines`, and budgets" state="live" tag="v0.58.0" >}}
The starter `Routine` catalog, the `/routines` overview, catalog and configurator, preview and ceiling validation, and the isolated `upkeepDailyUSD` budget work live; a routine run stopped cleanly at its USD ceiling. Rolling merge yield and a live yield-breaker trip are next.
{{< status-refs >}}[Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}}) · [v0.58.0](https://github.com/Smana/maku/releases/tag/v0.58.0) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="`kb-gaps` routine (`issues` probe)" state="shipped" tag="v0.59.0" >}}
Turns RunLore's `knowledge-gap` issues into one untrusted task per run, skipping gaps by resource. Its first live run filed an untrusted task with its input trust recorded and opened a drafted entry, then escalated when its run budget ran out; no drafted entry from it has been merged yet.
{{< status-refs >}}[Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md#drafting-knowledge-base-entries-from-gap-issues" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-03-sre-loop-gap.md#the-kb-gaps-routines-first-live-run){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Approval after a requested revision" state="shipped" >}}
A revision a maintainer asked for updates the recorded head and runs back through the reviewer, CI, and the merge gate so an approval of the revised head returns it like any other (`scope_changed` still holds with a maintainer). Fixed in [maku#887](https://github.com/Smana/maku/issues/887), awaiting live proof.
{{< status-refs >}}[maku#887](https://github.com/Smana/maku/issues/887) · [Gap leg](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-03-sre-loop-gap.md){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Models, budgets, and operations" variant="capabilities" >}}

{{< status-row title="Model gateway, data-class routing, and cache-aware USD metering" state="live" >}}
Model calls are authenticated per run, routed by data class, and metered in USD with cache-aware pricing; a provider's quota 429 passes through as `model_unavailable_quota`.
{{< status-refs >}}[ADR-0053]({{< relref "/docs/decisions/0053-agent-router-on-agentgateway.md" >}}) · [Providers]({{< relref "/docs/concepts/providers.md" >}}) · [Budgets runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/04-gateway-secrets-budgets.md) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Gemini on Vertex AI presets" state="live" >}}
`gemini-standard` and `gemini-light` serve public work keyless, through GKE Workload Identity and, from the AWS reference cluster, workload identity federation. Vision checks passed and a `thorough` task ran three stages on Gemini to a pull request.
{{< status-refs >}}[Providers]({{< relref "/docs/concepts/providers.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-01.md) · [GKE results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-gemini-2026-11-27.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="`/settings` environment, versions, and skew posture" state="live" tag="v0.58.0" >}}
Broker and factory versions, with a skew indicator, and bounded cluster posture through `GET /api/install`; zero skew verified across the reference cluster's four releases.
{{< status-refs >}}[Web UI]({{< relref "/docs/use/interfaces/web-ui.md#settings-and-environment" >}}) · [v0.58.0](https://github.com/Smana/maku/releases/tag/v0.58.0) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Run timings, latency objective, and conditional polling" state="live" tag="v0.61.0" >}}
Per-phase run timings, `maku_factory_run_phase_seconds` / `maku_factory_time_to_ready_seconds`, `MakuFactorySmallChangeSlow`, ETag issue polling, and shadow small-change size lane (proven live on `gcp-0`).
{{< status-refs >}}[Metrics]({{< relref "/docs/reference/metrics.md" >}}) · [Alerts]({{< relref "/docs/reference/alerts.md" >}}) · [Upgrading]({{< relref "/docs/operate/upgrading.md#v0610" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Workflow and model trials" state="shipped" >}}
The mechanism: `evaluation.treatmentModel` ([#773](https://github.com/Smana/maku/pull/773)) pairs a treatment model with the control, and `maku stages --by model` ([#775](https://github.com/Smana/maku/pull/775)) compares stages by model. No trial is configured on the reference cluster yet.
{{< status-refs >}}[Design](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-11-14-workflows-review-design.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Laptop quickstart (`task demo`)" state="shipped" >}}
Runs end to end on kind or k3d; outside-user onboarding checks on fresh laptops remain.
{{< status-refs >}}[Quickstart]({{< relref "/docs/get-started/quickstart.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

</div>

## New in v0.62.0 {#recently-shipped}

The finish-line batch (awaiting live proof). Maturity is tracked in [What works today](#landed); earlier notes live under [v0.61.0](https://github.com/Smana/maku/releases/tag/v0.61.0) and [v0.60.0](https://github.com/Smana/maku/releases/tag/v0.60.0).

{{< status-ledger variant="releases" >}}

{{< status-row title="Merge-path instrumentation and unmerged spend share" tag="#975" >}}
`Task.status.pullRequest.mergePath`, `pr_outcomes_total` split into `human_merged` / `by_hand_merged` / `bypass_merged`, and `maku stages` lines for merges by path and unmerged spend.
{{< status-refs >}}[Metrics]({{< relref "/docs/reference/metrics.md" >}}) · [CLI reference]({{< relref "/docs/reference/cli.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Stopped PRs reviewed, `maku approve`, truthful stops, and reviewer holds" tag="#976 · #977 · #979 · #970" >}}
Factory-vouched stopped PRs proceed to review, `maku approve` approves the exact head and reconciles immediately, by-hand paths and stop reasons are named truthfully on the PR, and provider-refused reviewers reuse the backoff hold.
{{< status-refs >}}[Merging]({{< relref "/docs/use/workflow/merging.md" >}}) · [When things go wrong]({{< relref "/docs/use/workflow/when-things-go-wrong.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Dollar-binding caps, in-pod wrap-up and checkpoint, branch resume, and revision clamp" tag="#980 · #973 · #981 · #971" >}}
Dollars bind priced runs, both harnesses warn once at 80 % and checkpoint before stopping at the cap or stall, retries continue from the saved branch (advising a split after two budget stops), and revisions fit on a quarter run clamped to remaining budget.
{{< status-refs >}}[Budgets]({{< relref "/docs/reference/budgets.md" >}}) · [When things go wrong]({{< relref "/docs/use/workflow/when-things-go-wrong.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

## In progress {#in-progress}

<span id="v3x"></span>

One item is in progress: merge policies cutover to repository authority. Everything else once listed here has shipped (see [What works today](#landed)) or moved to the [roadmap](#v5).

{{< status-ledger variant="active" >}}

{{< status-row title="Merge policies: shadow to repository authority" state="active" >}}
Dual evaluation runs live. The cutover to `classAuthority: repository` is blocked on resolving cloud-native-ref's divergence on 6 classes, an owner decision. Not started: `maku policy init` and generated policy-bot rules, which do not exist in the code yet.
{{< status-refs >}}[UX review](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-11-08-merge-policy-ux-review.md#the-proposal-ranked) · [Dual evaluation](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-01.md){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

## Agent Factory v5: proven in the field {#v5}

<span id="roadmap"></span><span id="v2-roadmap"></span>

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

{{< status-row title="Slack security model in the field" tag="Slack" >}}
Hybrid personal-bound principals over one workspace bot (no personal Slack user tokens), DM intake with per-user repository access and USD budgets, author-only thread isolation, and Socket Mode as the zero-public-ingress default. The adapter and its chart ship these; what remains is the field proof with an outside team.
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-29-first-class-chat-and-slack-v5-design.md) · [Slack App]({{< relref "/docs/use/interfaces/slack.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Pluggable three-tier harnesses" tag="Harnesses" >}}
OpenCode on Gemini/Vertex once agentgateway translates exclusive schema bounds ([maku#798](https://github.com/Smana/maku/issues/798)), weekly cost and merge-rate tracking against OpenHands, and best-effort bring-your-own Claude Code.
{{< status-refs >}}[OpenCode]({{< relref "/docs/use/repositories/opencode-harness.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Upkeep routines in production" tag="Upkeep" >}}
Bind starter and custom routines across `propose` → `draft` → `pr`, track rolling merge yield and `$/merged` through the weekly Slack digest, and prove the yield breaker live.
{{< status-refs >}}[Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Outcome analytics and live merge proof" tag="Analytics" >}}
Join merge rate, revert rate, human wait time, and USD cost per merged pull request into one view by repository, policy, model, and workflow; prove at least one engineering class beyond `docs-links` (`deps-patch` or `docs`) live with a revert drill and a second-family reviewer.
{{< status-refs >}}[ADR-0058]({{< relref "/docs/decisions/0058-reviewer-on-another-model.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Local pre-push policy check (`maku policy check` + MCP)" tag="DevEx" >}}
Evaluate a repository's resolved `MergePolicy` rules and guardrails against the local `git diff`, with added-line `gitleaks` scanning, entirely locally in `maku policy check` and the `policy_check` MCP tool before pushing.
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-29-local-policy-check-design.md) · [Merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Zero-config file-hotspot and past-incident hints" tag="Review" >}}
Match a pull request's changed files against recent reverts, regressions, `factory/wrong` calls, and RunLore fixes to give reviewer briefs bounded `FILE-HISTORY` context and maintainers an advisory callout, silent when nothing overlaps.
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-29-file-hotspot-hints-design.md) · [Roles]({{< relref "/docs/concepts/roles.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Time-boxed `kagent` and Agent Substrate check" tag="Post-pilot" >}}
After the first external team pilot ships, spend at most two days rerunning the substrate comparison against current releases and reconsideration triggers.
{{< status-refs >}}[ADR-0062]({{< relref "/docs/decisions/0062-agent-runtime-remains-agent-sandbox.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Prove H2/H3 live" tag="Hardening" >}}
Enable `enforceOutputs` on one repository and prove enforced outputs and pushes end to end.
{{< status-refs >}}[Hardening]({{< relref "/docs/concepts/hardening.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Socket Mode on the reference cluster" tag="Slack" >}}
An operator choice, held deliberately: the reference cluster stays on the Events API until it is made.
{{< status-refs >}}[Slack App]({{< relref "/docs/use/interfaces/slack.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Run a workflow trial on the reference cluster" tag="Trials" >}}
None is configured, and the November Gemini paired trial stopped without a verdict.
{{< /status-row >}}

{{< status-row title="Repository lessons: proposals and reach" tag="Learning" >}}
Slices 0–2 shipped. Slices 3 and 4 are designed but not started: lessons proposed from maintainer corrections and accepted in one reply, then Slack and human MCP reach.
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-12-01-learning-teach-first-design.md#delivery) · [ADR-0063]({{< relref "/docs/decisions/0063-learning-taught-first.md" >}}){{< /status-refs >}}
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

{{< status-row title="Closing the SRE loop" >}}
RunLore verification of a merged fix ([maku#886](https://github.com/Smana/maku/issues/886)), verify accepting a correct recall ([runlore#643](https://github.com/Smana/runlore/issues/643)), and task ids unique per incident ([maku#885](https://github.com/Smana/maku/issues/885)).
{{< /status-row >}}

{{< status-row title="OpenCode on Vertex, `GOPROXY`, CI logs, harness logs, and review pins" >}}
[maku#798](https://github.com/Smana/maku/issues/798) (OpenCode on Vertex), [maku#808](https://github.com/Smana/maku/issues/808) (in-cluster `GOPROXY`), [maku#804](https://github.com/Smana/maku/issues/804) (server-side CI log tool), [maku#801](https://github.com/Smana/maku/issues/801) (post-pod harness logs), and [maku#797](https://github.com/Smana/maku/issues/797) (`model:`/`harness:` pins on `factory/review`).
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
Driven by partner demand or a funded evaluation bench.
{{< /status-row >}}

{{< status-row title="Platform-agnostic spin-out review" >}}
Reached when 2 of 4 triggers hold: daily use, AHP 1.0 still omitting identity/audit, second harness/runtime needed, or outside demand (`AGENTS.md`, Seams).
{{< /status-row >}}

{{< /status-ledger >}}

## Known limitations {#before-v3}

Sharp edges to know before adopting Maku today.

{{< status-ledger variant="limits" >}}

{{< status-row title="Private-repository conversational planning" state="limit" >}}
`handoff({text})` on a private repository requires `Repository.spec.privateCode.acknowledged: true` and an `internal` planner route (`human.intake.plan.internal`), plus `global.slack.allowPrivateRepos: true` from Slack. Without an internal planner route, submit a compiled Default Spec via `handoff({issues})` or file the issue on GitHub.
{{< /status-row >}}

{{< status-row title="GitHub Actions logs in the completion judge" state="limit" tag="#804" >}}
A completion judge can quote a CI log only when the sandbox's egress allow-list reaches GitHub's Actions log host.
{{< status-refs >}}[maku#804](https://github.com/Smana/maku/issues/804){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Late cost settlement and approval-binding edges" state="limit" tag="#279 · #280 · #304" >}}
Some final costs settle after task status is written, and a few approval-binding edge cases remain.
{{< status-refs >}}[maku#279](https://github.com/Smana/maku/issues/279) · [maku#280](https://github.com/Smana/maku/issues/280) · [maku#304](https://github.com/Smana/maku/issues/304){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Mistral as an implementer" state="limit" >}}
Mistral can spend an entire run budget on a small change and is not recommended as an implementer model.
{{< /status-row >}}

{{< /status-ledger >}}
