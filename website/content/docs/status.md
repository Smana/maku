---
title: Status and roadmap
linkTitle: Status
weight: 85
diataxis: explanation
aliases:
  - /docs/roadmap/
description: "What Maku does today (proven live vs. awaiting live proof), what the latest releases added, active work, the v5 roadmap, and known limitations."
---

What works in Maku today, what recent releases added, and where the v5 roadmap goes. **Proven live** means demonstrated end to end on a real Kubernetes cluster and recorded in a runbook; **Awaiting live proof** means built and shipped in a Maku release, awaiting field evidence or switched off by default. Release-by-release detail lives in the [release notes](https://github.com/Smana/maku/releases) and the [ai-native-ref runbooks](https://github.com/Smana/ai-native-ref/tree/main/docs/runbooks/agent-factory).

{{< status-strip >}}
<li><span class="maku-status-dot maku-status-dot-live" aria-hidden="true"></span><strong>v0.64.0</strong><span>latest tag · <a href="https://github.com/Smana/maku/releases/tag/v0.64.0">Release notes</a> · <a href="{{< relref "/docs/operate/upgrading.md#v0640" >}}">Upgrading</a></span></li>
<li><strong>v1alpha1</strong><span>CRD APIs</span></li>
<li><strong>shadow</strong><span>default merge gate</span></li>
<li><span>Reference cluster:</span><a href="https://airef.ogenki.io/docs/status/">airef.ogenki.io › Status</a></li>
{{< /status-strip >}}

## What works today {#landed}

<span id="experimental"></span><span id="class-modes"></span>

Each capability appears once, grouped by area; evidence links point to [ai-native-ref](https://github.com/Smana/ai-native-ref) runbooks: the latest reading is `gcp-0` on `v0.64.0` ([2026-12-18](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-2026-12-18.md)); the last full pass ran on `aws-0` under `v0.59.0` ([2026-12-02](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md)).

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
Coding agents submit `1..5` `dependsOn`-linked Default Spec slices through `handoff({issues})`, with no broker model call. Proven live: the dependent slice waited with zero runs.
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

{{< status-row title="Direct MCP connection and the broker-served developer loop" state="live" tag="v0.63.0" >}}
Coding agents connect to the broker's `/mcp` with OAuth; the broker serves the everyday tools and `maku mcp` only relays. Claude Code and OpenCode passed handoff and follow live; block fidelity in some clients is open.
{{< status-refs >}}[CLI & MCP]({{< relref "/docs/reference/cli.md#the-mcp-server" >}}) · [Acceptance runbook]({{< relref "/docs/contributing/direct-mcp-acceptance.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-2026-12-18.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Speak-human MCP answers" state="shipped" tag="v0.62.0" >}}
Every everyday MCP tool returns a Markdown block for the person and an instruction for the agent; refusals come from one catalogue, rate limits return as tool results, and `maku start --plan <id>` confirms a stored plan from a terminal.
{{< status-refs >}}[API reference]({{< relref "/docs/reference/api.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Finish line: merge paths, dollar spend, and budget stops that keep the branch" state="live" tag="v0.62.0" >}}
Merges record their path; priced runs bind in dollars; a run out of budget saves its work on the branch for the next run.
{{< status-refs >}}[Merging]({{< relref "/docs/use/workflow/merging.md" >}}) · [Budgets]({{< relref "/docs/reference/budgets.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-2026-12-18.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="`maku approve`" state="live" tag="v0.62.0" >}}
A maintainer approves the exact head from a terminal, and the merger App merges it at once.
{{< status-refs >}}[Merging]({{< relref "/docs/use/workflow/merging.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-2026-12-18.md#live-tests){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Finish line: vouched stops, the 80 % warning, and held reviewers" state="shipped" tag="v0.62.0" >}}
A vouched stopped run's pull request is reviewed; priced runs warn at 80 %; a provider-refused reviewer is held.
{{< status-refs >}}[Budgets]({{< relref "/docs/reference/budgets.md" >}}) · [When things go wrong]({{< relref "/docs/use/workflow/when-things-go-wrong.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Runs, sandbox, and security" variant="capabilities" >}}

{{< status-row title="End-to-end issue-to-PR factory stack" state="live" >}}
A labelled issue becomes a reviewed pull request through the run-controller, broker, factory, gateway and CRDs.
{{< status-refs >}}[Architecture]({{< relref "/docs/concepts/architecture.md" >}}) · [End-to-end run](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/07-end-to-end.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="gVisor sandbox, per-run tokens, and default-deny egress" state="live" >}}
Sandboxed runs get short-lived per-run model and GitHub tokens, default-deny network policies, and closed egress allow-lists; install hosts close before the agent starts.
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
OpenCode runs tasks where the `Factory` sets `defaults.harness: opencode`; OpenHands stays the built-in default, and serves Vertex tasks. Workflows run as stage lists with step-up retries; `report`, `plan-first` and `factory/review` are proven live.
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

{{< status-row title="Read-only cluster MCP tools for runs" state="live" tag="v0.60.0" >}}
Triager runs call allow-listed read-only cluster MCP servers (Flux, VictoriaLogs, VictoriaMetrics) via the broker proxy.
{{< status-refs >}}[Cluster tools]({{< relref "/docs/install/cluster-tools.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-2026-12-18.md){{< /status-refs >}}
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
Proven on the reference cluster: App Home, DM `status`, thread re-plans, signed `confirm:task` and `confirm:stop`, and `room.ended` narration. Socket Mode, the default transport, awaits its [cutover](#in-progress).
{{< status-refs >}}[Slack App]({{< relref "/docs/use/interfaces/slack.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md) · [Residuals](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02-residuals.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Slack push approval" state="live" tag="v0.59.0" >}}
A maintainer approves a factory run's `forge.push` from the signed Slack card ("Allow the push", `decide:approve`). Proven on v0.59.0: the click was recorded as a signed decision and the run pushed and opened its pull request.
{{< status-refs >}}[Slack App]({{< relref "/docs/use/interfaces/slack.md" >}}) · [Task](https://github.com/Smana/ai-native-ref/issues/718) · [Pull request](https://github.com/Smana/ai-native-ref/pull/719){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="First-class chat and Slack v5" state="live" tag="v0.59.0" >}}
The provider-agnostic chat core, the Slack v5 adapter, the conversational loop and Socket Mode onboarding shipped in v0.59.0. The Events API acceptance proofs and Slack push approval are proven live.
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-29-first-class-chat-and-slack-v5-design.md) · [Slack App]({{< relref "/docs/use/interfaces/slack.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Needs list and return brief" state="live" >}}
One needs list through `GET /api/needs`, the MCP `inbox` tool, and the Web UI; the return brief (`brief/v1`, with `since`) says what was asked, what blocks, and what changed.
{{< status-refs >}}[Follow and steer]({{< relref "/docs/use/workflow/following-and-steering.md" >}}) · [Residuals](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02-residuals.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Web UI navigation and performance" state="live" tag="v0.59.0" >}}
Top-level **Rooms**, **Routines**, **Policies**, **Learning**, and **System** under CSP; cached, gzipped assets and a cold `/api/rooms` in 45 ms.
{{< status-refs >}}[Web UI]({{< relref "/docs/use/interfaces/web-ui.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Multi-repository coordination (`plan` mode)" state="live" tag="plan mode" >}}
Cross-repository planning in `plan` mode, proven across two repositories with zero mutations; exact-commit worktrees and typed integration checks stay inert until repository authority and hardening ship.
{{< status-refs >}}[Multi-repository]({{< relref "/docs/concepts/multi-repository.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Pull request evidence" state="live" tag="v0.62.1" >}}
Pull request evidence folds into `summary/v1`, and one Evidence comment per head (checks, durations, CI names, screenshots) stays in sync on the pull request.
{{< status-refs >}}[Follow and steer]({{< relref "/docs/use/workflow/following-and-steering.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-2026-12-18.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Editable queued notes" state="live" tag="v0.62.1" >}}
Queued notes can be edited or withdrawn across the Web UI, `maku queue`, MCP, and Slack.
{{< status-refs >}}[Follow and steer]({{< relref "/docs/use/workflow/following-and-steering.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-2026-12-18.md#live-tests){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Room page: Now band, run view, and animated rail" state="live" tag="v0.63.1" >}}
The room leads with a Now band (the agent's latest step, a liveness pulse, a follow chip); the transcript reads as **Narrative** or **Activity**; a rail node opens that run's own view; the composer says where a message goes.
{{< status-refs >}}[Web UI]({{< relref "/docs/use/interfaces/web-ui.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-2026-12-18.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Steer now and steer links" state="live" tag="v0.64.0" >}}
A collaborator steers a factory-driven run at its next step without taking the driver token (**Steer now**); a coding agent's steer is drafted as a link that opens the room with the composer filled, for the person to send.
{{< status-refs >}}[Follow and steer]({{< relref "/docs/use/workflow/following-and-steering.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-2026-12-18.md#live-tests){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Projects" state="live" tag="v0.62.0 · opt-in" >}}
Group a feature's tasks under a GitHub umbrella issue (`/projects`): progress, needs-you, PRs, and cost, filtered by GitHub read access. Off until `projects.label` is set.
{{< status-refs >}}[Group work in a project]({{< relref "/docs/use/repositories/projects.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-2026-12-18.md#live-tests){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Learning and RunLore" variant="capabilities" >}}

{{< status-row title="Repository lessons, taught first" state="live" tag="opt-in" >}}
Maintainers teach lessons (`/factory remember`, **Remember this**, `/learning`, `maku learning`); implementer and reviewer briefs recall up to eight, with versioned edits, suspension, dormancy, and **Codify** into a steering note. Off unless `learning.enabled`.
{{< status-refs >}}[Use learning]({{< relref "/docs/use/learning/lessons.md" >}}) · [Learning reference]({{< relref "/docs/reference/learning.md" >}}) · [ADR-0063]({{< relref "/docs/decisions/0063-learning-taught-first.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Run skills pinned at run start" state="live" tag="v0.60.0" >}}
Agent Skills under `.agents/skills/` reach implementer, tester, and reviewer runs, pinned to the default branch's commit at run start.
{{< status-refs >}}[Run skills]({{< relref "/docs/use/learning/skills.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-2026-12-18.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Skill outcomes, authoring, and scans" state="shipped" tag="v0.60.0" >}}
The **Skills** tab, outcomes, stop/resume, `skill: generate`/`remove`, recommendations, and SkillSpector scans. A run that loads a skill and changes nothing ends `no_change`.
{{< status-refs >}}[Run skills]({{< relref "/docs/use/learning/skills.md" >}}) · [Author & recommend]({{< relref "/docs/use/learning/skill-authoring.md" >}}) · [Security scan]({{< relref "/docs/use/learning/skill-security-scan.md" >}}) · [Operate]({{< relref "/docs/operate/skills.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="RunLore alert-to-fix handoff and verdicts" state="live" >}}
RunLore investigates alerts, hands off fix proposals via signed webhooks, and records post-merge alert verdicts. On v0.59.0 an alert became a proposal, a human `factory/publish`, an agent-authored fix PR, a merge, and recovery.
{{< status-refs >}}[RunLore]({{< relref "/docs/concepts/runlore.md" >}}) · [A2A runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/20-runlore-agent-to-agent.md) · [KB runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/25-runlore-kb-phase-1.md) · [Remediation leg](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-03-sre-loop-remediation.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Self-improving SRE loop with RunLore" state="shipped" tag="partial" >}}
Gap leg: an agent drafted a RunLore knowledge-gap entry, a maintainer merged it, and the next incident recalled it, but verification rejected the recall ([tracking issue](https://github.com/Smana/runlore/issues/643)). Remediation leg: fixed and recovered, but verification is not wired. Drafted knowledge, `factory/publish` and merges stay human.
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
Turns RunLore's `knowledge-gap` issues into one untrusted task per run. Its first live run opened a drafted entry, then escalated on its run budget; none merged yet.
{{< status-refs >}}[Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md#drafting-knowledge-base-entries-from-gap-issues" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-03-sre-loop-gap.md#the-kb-gaps-routines-first-live-run){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Approval reuse and the `maku/config` status" state="shipped" tag="v0.63.0 · opt-in" >}}
`merge.approvalReuse` carries a maintainer's approval to a descendant head when deterministic path, size and push-count rules hold. `merge.configCheck` posts `maku/config`, the factory's validation of its own files: `advisory` on pull requests that change one, `required` on every head so a ruleset can require it.
{{< status-refs >}}[Merging]({{< relref "/docs/use/workflow/merging.md" >}}) · [Merge policies reference]({{< relref "/docs/reference/merge-policies.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Policy demotions that survive restarts, and policy alerts" state="shipped" tag="v0.62.1" >}}
A merged change that relaxes a live class drops it to shadow and keeps it there (`demotedHash`) until a promotion or a tightening edit; shadow tallies and three policy alerts show it.
{{< status-refs >}}[Alerts]({{< relref "/docs/reference/alerts.md" >}}) · [Merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Routine event triggers (`on:`)" state="shipped" tag="v0.64.0" >}}
A routine fires when named checks fail on one to three consecutive default-branch heads (`defaultBranchRed`), or when a RunLore finding's alert matches (`runlore`), beside or instead of its cron.
{{< status-refs >}}[Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}}) · [Upgrading]({{< relref "/docs/operate/upgrading.md#v0640" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Approval after a requested revision" state="live" >}}
A requested revision runs back through the reviewer, CI, and the merge gate, so an approval of the revised head merges it like any other.
{{< status-refs >}}[Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-2026-12-18.md){{< /status-refs >}}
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

{{< status-row title="DeepSeek preset and provider aliases" state="shipped" tag="v0.62.0" >}}
The gateway's `deepseek` preset serves `deepseek-standard` and `deepseek-light`, public data only, like the other provider aliases.
{{< status-refs >}}[Gateway]({{< relref "/docs/install/gateway.md" >}}) · [Providers]({{< relref "/docs/concepts/providers.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="`/system` environment, versions, and skew posture" state="live" tag="v0.58.0" >}}
Broker and factory versions, with a skew indicator, and bounded cluster posture through `GET /api/install`; zero skew verified across the reference cluster's four releases.
{{< status-refs >}}[Web UI]({{< relref "/docs/use/interfaces/web-ui.md#settings-and-environment" >}}) · [v0.58.0](https://github.com/Smana/maku/releases/tag/v0.58.0) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-02.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Run timings, latency objective, and conditional polling" state="live" tag="v0.61.0" >}}
Per-phase run timings, `maku_factory_run_phase_seconds` / `maku_factory_time_to_ready_seconds`, `MakuFactorySmallChangeSlow`, ETag issue polling, and shadow small-change size lane (proven live on `gcp-0`).
{{< status-refs >}}[Metrics]({{< relref "/docs/reference/metrics.md" >}}) · [Alerts]({{< relref "/docs/reference/alerts.md" >}}) · [Upgrading]({{< relref "/docs/operate/upgrading.md#v0610" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Workflow and model trials" state="shipped" >}}
The mechanism: `evaluation.treatmentModel` pairs a treatment model with the control, and `maku stages --by model` compares stages by model. No trial is configured on the reference cluster yet.
{{< status-refs >}}[Design](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-11-14-workflows-review-design.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Laptop quickstart (`task demo`)" state="shipped" >}}
Runs end to end on kind or k3d; fresh-laptop checks by outside users remain.
{{< status-refs >}}[Quickstart]({{< relref "/docs/get-started/quickstart.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

</div>

## Recently shipped {#recently-shipped}

Each item has its row in [What works today](#landed) and its steps in [Upgrading]({{< relref "/docs/operate/upgrading.md" >}}).

| Release | What it added |
|---|---|
| [v0.64.0]({{< relref "/docs/operate/upgrading.md#v0640" >}}) | Routine `on:` triggers, steer links, last-valid configuration, GitHub approval from the room, `maku policy init`, `maku resume --local` |
| [v0.63.0]({{< relref "/docs/operate/upgrading.md#v0630" >}}), [v0.63.1]({{< relref "/docs/operate/upgrading.md#v0631" >}}) | Approval reuse, `maku/config`, **Steer now**, `maku mcp` as a relay, the room's Now band |
| [v0.62.0]({{< relref "/docs/operate/upgrading.md#v0620" >}}), [v0.62.1]({{< relref "/docs/operate/upgrading.md#v0621" >}}) | Projects, DeepSeek, speak-human MCP answers, the finish line, persisted demotions, the Evidence comment |

## In progress {#in-progress}

<span id="v3x"></span>

{{< status-ledger variant="active" >}}

{{< status-row title="Merge policies: shadow to repository authority" state="active" >}}
Dual evaluation runs live. The cutover to `classAuthority: repository` waits on an owner decision about cloud-native-ref's divergence on 6 classes. `maku policy init` and generated policy-bot rules are not started.
{{< status-refs >}}[UX review](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-11-08-merge-policy-ux-review.md#the-proposal-ranked) · [Dual evaluation](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-aws-0-2026-12-01.md){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

## Agent Factory v5: proven in the field {#v5}

<span id="roadmap"></span><span id="v2-roadmap"></span>

v4 lets anyone run Maku standalone; v5 proves Maku with an external GitHub and Kubernetes engineering team on real private repositories as an Apache-2.0 open-source collaboration ([Tier-1 Pilot]({{< relref "/docs/get-started/pilot.md" >}}), [v5 roadmap spec](https://github.com/Smana/ai-native-ref/blob/main/docs/superpowers/specs/2026-11-22-v5-roadmap-design.md)).

{{< status-ledger variant="v5" >}}

{{< status-row title="Pre-pitch readiness and Tier-1 database adoption" tag="Pre-pitch" >}}
Private-repository planning, the hardened bundled PostgreSQL and `maku db bootstrap` (shipped), one recorded generic Helm install, and outside-user laptop quickstart checks.
{{< status-refs >}}[Quickstart]({{< relref "/docs/get-started/quickstart.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="External team pilot on private repositories" tag="Pilot" >}}
One outside team runs a Tier-1 Pilot (shadow merge gate, bundled PostgreSQL, OIDC or Slack Socket Mode, gVisor) and lands at least ten merged pull requests, with hardening, team access and per-repository runtime images.
{{< status-refs >}}[Tier-1 Pilot]({{< relref "/docs/get-started/pilot.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Slack security model in the field" tag="Slack" >}}
Personal principals over one workspace bot, DM intake with per-user access and budgets, author-only threads, and Socket Mode by default all ship; the field proof with an outside team remains.
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-29-first-class-chat-and-slack-v5-design.md) · [Slack App]({{< relref "/docs/use/interfaces/slack.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Pluggable three-tier harnesses" tag="Harnesses" >}}
OpenCode on Gemini/Vertex once agentgateway translates exclusive schema bounds ([tracking issue](https://github.com/Smana/maku/issues/798)), weekly cost and merge-rate tracking against OpenHands, and best-effort bring-your-own Claude Code.
{{< status-refs >}}[OpenCode]({{< relref "/docs/use/repositories/opencode-harness.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Upkeep routines in production" tag="Upkeep" >}}
Bind starter and custom routines across `propose` → `draft` → `pr`, track rolling merge yield and `$/merged` through the weekly Slack digest, and prove the yield breaker live.
{{< status-refs >}}[Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Outcome analytics and live merge proof" tag="Analytics" >}}
One view of merge rate, revert rate, human wait and cost per merged pull request; prove a class beyond `docs-links` live with a revert drill and a second-family reviewer.
{{< status-refs >}}[ADR-0058]({{< relref "/docs/decisions/0058-reviewer-on-another-model.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Local pre-push policy check (`maku policy check` + MCP)" tag="DevEx" >}}
Evaluate a repository's merge policy and guardrails against the local `git diff` before pushing, in `maku policy check` and a `policy_check` MCP tool.
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-11-29-local-policy-check-design.md) · [Merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Zero-config file-hotspot and past-incident hints" tag="Review" >}}
Match a pull request's files against recent reverts, regressions and RunLore fixes, for the reviewer's brief and an advisory callout.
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

{{< status-row title="Repository lessons: proposals and reach" tag="Learning" >}}
Next: lessons proposed from maintainer corrections and accepted in one reply, then Slack and MCP reach.
{{< status-refs >}}[Design](https://github.com/Smana/maku/blob/main/docs/superpowers/specs/2026-12-01-learning-teach-first-design.md#delivery) · [ADR-0063]({{< relref "/docs/decisions/0063-learning-taught-first.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

## On the horizon {#later}

<span id="v4"></span><span id="v4-core"></span><span id="v4-increments"></span>

Directions gated by partner demand or prerequisites.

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
[RunLore verification of a merged fix](https://github.com/Smana/maku/issues/886), [verify accepting a correct recall](https://github.com/Smana/runlore/issues/643), and [task ids unique per incident](https://github.com/Smana/maku/issues/885).
{{< /status-row >}}

{{< status-row title="OpenCode on Vertex, `GOPROXY`, CI logs, harness logs, and review pins" >}}
[OpenCode on Vertex](https://github.com/Smana/maku/issues/798), [an in-cluster `GOPROXY`](https://github.com/Smana/maku/issues/808), [a server-side CI log tool](https://github.com/Smana/maku/issues/804), [post-pod harness logs](https://github.com/Smana/maku/issues/801), and [`model:`/`harness:` pins on `factory/review`](https://github.com/Smana/maku/issues/797).
{{< /status-row >}}

{{< status-row title="End-to-end OTel spans across bridge → broker → store" >}}
Propagate W3C `traceparent` on every hop across rooms and factory (`AGENTS.md`, Observability).
{{< /status-row >}}

{{< status-row title="Schema cleanup: drop `rooms.bridge_seen_at`" >}}
Once no running broker writes it.
{{< status-refs >}}[Room log]({{< relref "/docs/reference/room-log.md#schema" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Longer-term triggers" variant="horizon" >}}

{{< status-row title="Recorded standalone installs (GKE and kubeadm)" >}}
Chart defaults proved on standalone clusters beyond the reference deployment.
{{< /status-row >}}

{{< status-row title="Reviewer calibration, GitLab / Jira / Linear, and signed provenance" >}}
Driven by partner demand or a funded evaluation bench.
{{< /status-row >}}

{{< status-row title="Platform-agnostic spin-out review" >}}
Reached when 2 of 4 triggers hold: daily use, AHP 1.0 still omitting identity/audit, second harness/runtime needed, or outside demand (`AGENTS.md`, Seams).
{{< /status-row >}}

{{< /status-ledger >}}

## Known limitations {#before-v3}

Sharp edges to know before adopting.

{{< status-ledger variant="limits" >}}

{{< status-row title="Private-repository conversational planning" state="limit" >}}
`handoff({text})` on a private repository needs `Repository.spec.privateCode.acknowledged: true` and an `internal` planner route (`human.intake.plan.internal`), plus `global.slack.allowPrivateRepos: true` from Slack. Otherwise submit a compiled Default Spec via `handoff({issues})` or file the issue on GitHub.
{{< /status-row >}}

{{< status-row title="GitHub Actions logs in the completion judge" state="limit" >}}
A completion judge can quote a CI log only when the sandbox's egress allow-list reaches GitHub's Actions log host.
{{< status-refs >}}[Tracking issue](https://github.com/Smana/maku/issues/804){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Late cost settlement and approval-binding edges" state="limit" >}}
Some final costs settle after task status is written, and a few approval-binding edge cases remain.
{{< status-refs >}}[Late settlement](https://github.com/Smana/maku/issues/279) · [Approval binding](https://github.com/Smana/maku/issues/280) · [Binding edges](https://github.com/Smana/maku/issues/304){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Mistral as an implementer" state="limit" >}}
Mistral can spend a whole run budget on a small change; avoid it as an implementer.
{{< /status-row >}}

{{< /status-ledger >}}
