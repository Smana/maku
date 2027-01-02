---
title: Status and roadmap
linkTitle: Status
weight: 85
diataxis: explanation
aliases:
  - /docs/roadmap/
description: "Maku's shipped capabilities by domain (proven live vs. awaiting live proof), future roadmap, and known limitations."
---

Maku is a standalone, Apache-2.0 software factory for Kubernetes. **Proven live** means demonstrated end to end on a real Kubernetes cluster and recorded in a runbook; **Awaiting live proof** means shipped in a release, awaiting field validation or switched off by default. Detail: [release notes](https://github.com/Smana/maku/releases) and [reference runbooks](https://github.com/Smana/ai-native-ref/tree/main/docs/runbooks/agent-factory).

{{< status-strip >}}
<li><span class="maku-status-dot maku-status-dot-live" aria-hidden="true"></span><strong>v0.68.0</strong><span>latest tag · <a href="https://github.com/Smana/maku/releases/tag/v0.68.0">Release notes</a> · <a href="{{< relref "/docs/operate/upgrading.md" >}}">Upgrading</a></span></li>
<li><strong>Agent Substrate</strong><span>default sandbox (gVisor / microVM)</span></li>
<li><strong>v1alpha1</strong><span>CRD APIs</span></li>
<li><strong>shadow</strong><span>default merge gate</span></li>
{{< /status-strip >}}

## Capabilities {#landed}

<span id="experimental"></span><span id="class-modes"></span>

<div class="maku-status-note">
<strong>Default posture:</strong> runs default to <strong>Agent Substrate</strong> (gVisor for <code>public</code>, Kata/Cloud Hypervisor microVM for <code>internal</code>; <code>pod</code> mode retained as fallback), and starter merge policies run in <code>shadow</code> until a repository promotes a policy to <code>live</code>.
</div>

{{< status-filter >}}

<div id="maku-capabilities-scope">

{{< status-ledger title="Sandboxing & Runtime" variant="capabilities" >}}

{{< status-row title="Agent Substrate sandboxing runtime (gVisor & microVM)" state="live" tag="v0.65.0 · default" >}}
Direct upstream Agent Substrate (`v1.1.0+`) is the default sandbox runtime — gVisor for `public` repositories and Kata/Cloud Hypervisor microVMs for `internal` — with zero-secret egress credential injection, CNI-agnostic DNS and L7 egress, and an external `maku-bridge` over `atenet-router` mTLS. `pod` mode (`gvisor`) stays available as fallback.
{{< status-refs >}}[Sandbox nodes]({{< relref "/docs/install/sandbox-nodes.md" >}}) · [Alternatives]({{< relref "/docs/concepts/design-choices.md#agent-substrate" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Isolated run pods, per-run tokens, and default-deny egress" state="live" >}}
Sandboxed runs receive short-lived per-run model and GitHub tokens, default-deny network policies, and closed egress allow-lists; spot or node preemption resumes cleanly from the pushed branch and room log.
{{< status-refs >}}[Security]({{< relref "/docs/concepts/security.md" >}}) · [Disruption runbook](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/10-disruption.md) · [Egress results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-github-egress-drill-2026-11-27.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="OpenHands, OpenCode & Codex harnesses and stage-list workflows" state="live" tag="v0.68.0" >}}
OpenHands runs by default; OpenCode (`harness:opencode`) and Codex (`harness:codex`, over the gateway's Responses API) are opt-in. Workflows execute ordered stage lists (`scoper`, `tester`, `implementer`, `judge`, `reviewer`) with per-reviewer round limits, step-up retries, splitting, per-repo `.github/maku.yaml` `workflow:` default choice, and partial shipped workflow inheritance. The `/workflows` page renders each ordered stage flow with before/after stats, human-readable model labels, and a try-before-you-apply cost estimate with YAML and agent-prompt export. `report`, `plan-first` and `factory/review` tasks need their outcome in the factory's `outcomes`, which holds `change` alone by default.
{{< status-refs >}}[Roles]({{< relref "/docs/concepts/roles.md" >}}) · [Workflows]({{< relref "/docs/reference/web-ui-settings.md#workflows-page" >}}) · [OpenCode]({{< relref "/docs/use/repositories/opencode-harness.md" >}}) · [Codex]({{< relref "/docs/use/repositories/codex-harness.md" >}}) · [Factory]({{< relref "/docs/concepts/factory.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Browser visual verification & loopback service sidecars" state="live" >}}
Opt-in `maku-browser` Playwright sidecar behind `maku-browser-gate` (loopback-only URLs, vision aliases, room screenshot strip) plus loopback PostgreSQL and Redis test sidecars inside sandboxes.
{{< status-refs >}}[Browser verification]({{< relref "/docs/use/repositories/browser-verification.md" >}}) · [Services]({{< relref "/docs/use/repositories/make-a-repository-ready.md#services" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Declared sandbox checks in every workflow & failed CI log reads" state="live" tag="v0.68.0" >}}
Implementers run diff-selected `.github/agent-checks.yaml` steps once per pushed head in every workflow (unless `checks: false` is set on the stage), expose declaration state on `Repository.status.config.checks`, and read failed GitHub Actions job logs server-side via `forge_read` (`checks`); install-only egress allow-lists and default-branch `prefetch` close before the agent starts.
{{< status-refs >}}[Make a repository ready]({{< relref "/docs/use/repositories/make-a-repository-ready.md" >}}) · [Hardening]({{< relref "/docs/concepts/hardening.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Untrusted-input hardening (audit & enforced safe outputs)" state="live" tag="opt-in" >}}
Canary tokens, `inputTrust`, and `output_shadowed` audit events, plus enforced safe outputs where runs hold read-only tokens and the factory publishes `git push` and pull requests as the agents App.
{{< status-refs >}}[Hardening]({{< relref "/docs/concepts/hardening.md" >}}) · [Results](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/results-gcp-0-2026-12-18.md#evening-tests){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Untrusted-input hardening: filtered reads & readiness drill" state="shipped" tag="opt-in" >}}
Runs read untrusted GitHub surfaces through `forge_read` with `input_read` events recorded (bridge fix in `v0.64.1`); low-trust withholding and the full readiness drill await a live pass.
{{< status-refs >}}[Hardening]({{< relref "/docs/concepts/hardening.md" >}}) · [Drills]({{< relref "/docs/operate/drills.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Intake & Interfaces" variant="capabilities" >}}

{{< status-row title="Natural-language handoff & Default Spec multi-PR slices" state="live" >}}
Turn plain-language requests into structured, confirmed issue drafts, or submit `1..5` `dependsOn`-linked Default Spec slices via `handoff({issues})` with no broker model call.
{{< status-refs >}}[CLI & MCP]({{< relref "/docs/use/interfaces/cli.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Direct MCP (`/mcp`) & coding-agent handoff" state="live" tag="v0.64.1" >}}
Claude Code and OpenCode connect directly to the broker's `/mcp` with OAuth (or via `maku mcp` relay; Codex, Cursor, Copilot, and Gemini also registered). Every tool returns a human-readable Markdown block and an assistant instruction from one refusal catalogue.
{{< status-refs >}}[CLI & MCP reference]({{< relref "/docs/reference/cli.md#the-mcp-server" >}}) · [API reference]({{< relref "/docs/reference/api.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Slack App (Events API, Socket Mode & push approvals)" state="live" tag="v0.68.0" >}}
Provider-agnostic chat core (`internal/chat`) with redesigned App Home (Needs, Open projects, Open rooms), DM intake, conversational Team Rooms DM threads (`maku_team_dm` with Mute), in-place `@mention` pings, thread re-plans, signed confirm and push-approval cards, webhook narration, once-daily recommendation DMs, and an opt-in Monday channel line linking to open repository suggestions. Events API is proven live; Socket Mode ships as the default transport.
{{< status-refs >}}[Slack App]({{< relref "/docs/use/interfaces/slack.md" >}}) · [Recommendations]({{< relref "/docs/use/recommendations.md#slack-and-weekly-digest" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Web UI & CLI developer workflow" state="live" tag="v0.68.0" >}}
Responsive **Rooms** (grouped list, mobile navigation, Cloud checks rows, live follow), **Projects**, multi-repo plan approval page (`/plans/<id>`), **Workflows** (`/workflows`), **Routines** (schedule view), **Repositories** (policies, decisions, edit, **Skills**, and **Suggestions** tabs, plus approval memory), and **System** views under CSP, paired with `.github/maku.yaml`, `maku-core` charts, `maku approve`, `maku teach`, `maku skills`, `maku why`, `maku repo check`, `maku repo lint`, auto-rebase on PR conflicts, and `maku resume --local`.
{{< status-refs >}}[Web UI]({{< relref "/docs/use/interfaces/web-ui.md" >}}) · [Cheat sheet]({{< relref "/docs/use/cheat-sheet.md" >}}) · [CLI reference]({{< relref "/docs/reference/cli.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Rate limits as tool results & `maku start --plan`" state="shipped" tag="v0.62.0" >}}
MCP rate limits return as structured tool results, and `maku start --plan <id>` confirms a stored plan directly from a terminal.
{{< status-refs >}}[API reference]({{< relref "/docs/reference/api.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Recommendations & repository Suggestions tab" state="shipped" tag="v0.68.0" >}}
One optional question under an ended task where someone had to redo work, one next-start tip (Web, `maku start`, MCP) and header bell, plus each repository's **Suggestions** tab gathering repeated-problem fixes (with 30-day before/after counts), day-one setup checks (`maku repo check`), skill suggestions (including trusted `skill: import`), and upkeep routine suggestions — nothing changes until someone presses a button. Includes once-daily Slack DM questions and an opt-in Monday channel line; turn off via `human.recommendations.enabled: false`.
{{< status-refs >}}[Recommendations]({{< relref "/docs/use/recommendations.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Laptop quickstart (`task demo`)" state="shipped" >}}
Spins up the full issue-to-PR loop locally on kind or k3d in ~15 minutes; additional outside-user fresh-laptop checks remain.
{{< status-refs >}}[Quickstart]({{< relref "/docs/get-started/quickstart.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Model & Tool Gateways" variant="capabilities" >}}

{{< status-row title="Model gateway, data-class routing & cache-aware USD metering" state="live" >}}
`maku-gateway` (`agentgateway`) holds provider keys outside the sandbox, authenticates per-run JWTs, enforces data-class routing (`public` vs. `internal`), meters cache-aware USD spend, and surfaces quota 429s as `model_unavailable_quota`.
{{< status-refs >}}[Gateway]({{< relref "/docs/install/gateway.md" >}}) · [Providers]({{< relref "/docs/concepts/providers.md" >}}) · [ADR-0053]({{< relref "/docs/decisions/0053-agent-router-on-agentgateway.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Hard USD caps, saved stops & held reviewers" state="live" tag="v0.62.0" >}}
Priced runs bind in dollars across per-run, per-task, per-person, and daily limits; a run stopped by budget saves its branch for retry, and a provider-refused reviewer retries with backoff without spending a review round.
{{< status-refs >}}[Budgets]({{< relref "/docs/reference/budgets.md" >}}) · [When things go wrong]({{< relref "/docs/use/workflow/when-things-go-wrong.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Read-only cluster MCP tools for triagers" state="live" tag="v0.60.0" >}}
Triager runs call allow-listed read-only cluster MCP servers (Flux, VictoriaLogs, VictoriaMetrics) through the broker proxy without direct apiserver access.
{{< status-refs >}}[Cluster tools]({{< relref "/docs/install/cluster-tools.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Isolated cloud capabilities (mTLS diagnostics & validation)" state="live" tag="v0.66.0 · opt-in" >}}
Authorized room members invoke bounded cloud checks over SPIFFE-verified mTLS while keeping cloud credentials and cloud API egress outside agent sandboxes. `database.health` and `logs.read` are proven live on AWS CloudWatch/RDS with EKS Pod Identity; `infra.plan`, `integration.test`, `POST /v1/capability-events`, and `capability_audit_outbox` export ship ready for field proof.
{{< status-refs >}}[Isolated cloud capabilities]({{< relref "/docs/install/external-capabilities.md" >}}) · [Security]({{< relref "/docs/concepts/security.md#isolated-cloud-capabilities" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Multi-provider presets & model trials" state="live" >}}
Keyless Vertex AI (`gemini-standard`, `gemini-light`), Anthropic, OpenAI, Mistral, Z.ai, Moonshot, and `evaluation.treatmentModel` A/B trials are proven live. DeepSeek presets (`deepseek-standard`, `deepseek-light`) and `maku stages --by model` ship ready for field proof.
{{< status-refs >}}[Providers]({{< relref "/docs/concepts/providers.md" >}}) · [Gateway]({{< relref "/docs/install/gateway.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Vouched stops & 80 % wrap-up note in the room" state="shipped" tag="v0.64.1" >}}
A vouched budget-stopped run's pull request enters review; the room's 80 % wrap-up notice was fixed in `v0.64.1` and awaits a live occurrence.
{{< status-refs >}}[Budgets]({{< relref "/docs/reference/budgets.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Collaboration & Multiplayer Rooms" variant="capabilities" >}}

{{< status-row title="Attended rooms, live steering & private-repo visibility" state="live" >}}
Append-only PostgreSQL RLS room logs with real-time `LISTEN`/`NOTIFY` fan-out, GitHub-backed private-repository access, **Steer now** mid-run steering, and drafted steer links from coding agents.
{{< status-refs >}}[Follow and steer]({{< relref "/docs/use/workflow/following-and-steering.md" >}}) · [Web UI]({{< relref "/docs/use/interfaces/web-ui.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Now band, run view, needs list & editable queued notes" state="live" tag="v0.63.1" >}}
Rooms open with a Now band, **Narrative** / **Activity** views, and per-run rail filtering; `GET /api/needs`, MCP `inbox`, and return briefs (`brief/v1`) surface what waits on you, and queued notes can be edited or withdrawn from any client.
{{< status-refs >}}[Follow and steer]({{< relref "/docs/use/workflow/following-and-steering.md" >}}) · [Web UI]({{< relref "/docs/use/interfaces/web-ui.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Pull request evidence comments & focused handoffs" state="live" tag="v0.68.0" >}}
One Evidence comment per head stays in sync on the pull request with reviewer verdicts, where to look first, unasked edits, sandbox checks, CI durations, and browser screenshots, folded into `summary/v1`.
{{< status-refs >}}[Follow and steer]({{< relref "/docs/use/workflow/following-and-steering.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Projects" state="live" tag="v0.68.0 · opt-in" >}}
GitHub umbrella issues mirror into `/projects` with per-viewer access filtering, progress, and cost. Start, Pause, and Stop run a project's issues up to an approved amount with step-by-step blockers, cross-repo handoff and the `/plans/<id>` plan approval page, inter-repo release waits (`releases: "v*"`), and agent handover briefs.
{{< status-refs >}}[Projects]({{< relref "/docs/use/repositories/projects.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Governance & Merge Policies" variant="capabilities" >}}

{{< status-row title="Earned auto-merge, revert breaker & exact-head approve-to-merge" state="live" >}}
Live `MergePolicy` classes merge within daily blast-radius caps and trip a post-merge revert breaker on default-branch regressions; all other PRs merge on exact-head maintainer approval (`maku approve` or GitHub review) after a two-minute `approval_settling` wait so GitHub push events land first.
{{< status-refs >}}[Merging]({{< relref "/docs/use/workflow/merging.md" >}}) · [Auto-merge drill](https://github.com/Smana/ai-native-ref/blob/main/docs/runbooks/agent-factory/12-live-auto-merge-drill.md){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Repository-declared merge policies, rendered proofs & audits" state="live" tag="v0.66.0" >}}
Dual evaluation, Policies backtesting, `factory/hold`, `maku policy simulate`, `maku policy wrong`, the `maku/config` commit status, rendered proofs for dependency updates, automated live prose audits, version-pinned evidence across restarts, missing-verdict recovery, and restart-safe demotions (`reason: relaxed`).
{{< status-refs >}}[Merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}}) · [Rendered proof]({{< relref "/docs/use/automation/rendered-proof.md" >}}) · [Operate]({{< relref "/docs/operate/merge-policies.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Upkeep routines, isolated budgets & `kb-gaps`" state="live" tag="v0.68.0" >}}
Starter and custom `Routine` CRDs (`dead-links`, `renovate-red`, `doc-drift`, `dead-code`, `flaky-tests`, `dup-unifier`, `kb-gaps`, `ci-optimize`, `tests-coverage-gaps`, `codegen-drift`, `vuln-triage`) on `/routines` with 6 turnkey reference probes (`examples/probes/`), 5 starter catalog `MergePolicy` definitions (`docs-links`, `deps-patch`, `deps-minor`, `docs`, `observability-rules`), open-PR caps, yield breakers, and isolated `upkeepDailyUSD` budgets.
{{< status-refs >}}[Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Approval reuse, repository promotion & routine `on:` triggers" state="shipped" tag="v0.64.1" >}}
`merge.approvalReuse` carries approvals across bounded descendant heads, `classAuthority: repository` opens one-line promotion PRs, and `on: defaultBranchRed` / `on: runlore` trigger routines on events; all three ship and await live field occurrences.
{{< status-refs >}}[Merging]({{< relref "/docs/use/workflow/merging.md" >}}) · [Operate merge policies]({{< relref "/docs/operate/merge-policies.md#repository-promotion" >}}) · [Upkeep routines]({{< relref "/docs/use/automation/upkeep-routines.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Rules & Skills" variant="capabilities" >}}

{{< status-row title="Taught rules in AGENTS.md" state="live" tag="v0.68.0" >}}
Every run follows the repository's merged `AGENTS.md` (or `CLAUDE.md`, up to 32 KiB) on the default branch. Propose one-line rules via `/factory remember`, **Remember this**, or `maku teach`; the factory opens or extends one `maku/rules` pull request adding them to `## Rules taught in Maku` so both Maku runs and local tools follow them once merged.
{{< status-refs >}}[Teach a rule]({{< relref "/docs/use/learning/lessons.md" >}}) · [ADR-0066]({{< relref "/docs/decisions/0066-rules-live-in-the-repository.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Run skills, recommendations & SkillSpector scans" state="live" tag="v0.68.0" >}}
`.agents/skills/` playbooks pin to the default branch at run start, track 30-day outcomes on each repository's **Skills** tab, surface `skill: generate`, trusted `skill: import`, and `skill: remove` cards (with 90-day dismissals) on the **Suggestions** tab, and run zero-network SkillSpector security scans (`maku/skill-scan`).
{{< status-refs >}}[Run skills]({{< relref "/docs/use/learning/skills.md" >}}) · [Author & recommend]({{< relref "/docs/use/learning/skill-authoring.md" >}}) · [Security scan]({{< relref "/docs/use/learning/skill-security-scan.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="RunLore alert-to-fix handoff & self-improving SRE loop" state="live" >}}
RunLore investigates alerts, hands off fix proposals via signed webhooks, and records post-merge alert verdicts. End-to-end remediation is proven live; automated post-merge recall verification awaits wiring ([tracking issue](https://github.com/Smana/runlore/issues/643)).
{{< status-refs >}}[RunLore]({{< relref "/docs/concepts/runlore.md" >}}) · [Self-improving SRE loop]({{< relref "/docs/concepts/self-improving-sre-loop.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="`no_change` outcome after a skill load" state="shipped" tag="v0.62.1" >}}
A run that loads a skill and produces no diff ends cleanly as `no_change`.
{{< status-refs >}}[Run skills]({{< relref "/docs/use/learning/skills.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

{{< status-ledger title="Observability" variant="capabilities" >}}

{{< status-row title="`/system` environment, versions & skew posture" state="live" >}}
Broker and factory version reporting, skew indicators, and bounded cluster posture via `GET /api/install`, alongside shipped Grafana dashboards and Prometheus alert rules.
{{< status-refs >}}[Observability]({{< relref "/docs/install/observability.md" >}}) · [Metrics]({{< relref "/docs/reference/metrics.md" >}}) · [Alerts]({{< relref "/docs/reference/alerts.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Run phase timings, latency objective & OTel tracing" state="live" tag="v0.61.0" >}}
Per-phase durations (`maku_factory_run_phase_seconds`, `maku_factory_time_to_ready_seconds`), `MakuFactorySmallChangeSlow`, ETag conditional issue polling, and 100 % OpenTelemetry task and MCP tracing.
{{< status-refs >}}[Metrics]({{< relref "/docs/reference/metrics.md" >}}) · [Alerts]({{< relref "/docs/reference/alerts.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

</div>

## Future roadmap {#roadmap}

<span id="in-progress"></span><span id="v2-roadmap"></span>

Unbuilt capabilities and ecosystem adapters planned next.

{{< status-ledger variant="roadmap" >}}

{{< status-row title="Agent-initiated isolated cloud capabilities" tag="Capabilities" >}}
Let sandboxed agents request allow-listed read-only cloud diagnostics via MCP (`room_capability`) and optionally auto-run read-only checks on room start, preserving zero cloud credentials and zero cloud API egress inside sandboxes.
{{< status-refs >}}[Isolated cloud capabilities]({{< relref "/docs/install/external-capabilities.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Agent Substrate on GKE & per-actor snapshot encryption" tag="Runtime" >}}
Extend live Agent Substrate validation (already proven on EKS 1.37 for gVisor and `.metal` microVMs) to GKE, and track upstream per-actor S3 snapshot scoping and envelope encryption.
{{< status-refs >}}[Sandbox nodes]({{< relref "/docs/install/sandbox-nodes.md" >}}) · [Sandboxing]({{< relref "/docs/concepts/sandboxing.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Local merge-policy checks (CLI & MCP)" tag="Governance" >}}
Ship `maku policy check` and the `policy_check` MCP tool so developers and coding agents can evaluate repository merge policies locally before pushing.
{{< status-refs >}}[Merge policies]({{< relref "/docs/use/automation/merge-policies.md" >}}) · [ADR-0058]({{< relref "/docs/decisions/0058-reviewer-on-another-model.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Developer loop: PR continuation, takeover & review inbox" tag="Workflow" >}}
Automate inline review-comment fixes and conflict resolution, support cloud-to-local takeover (`maku takeover`), add file-hotspot and past-incident reviewer hints, and deliver a two-pane room view with a risk-ranked review inbox.
{{< status-refs >}}[Roles]({{< relref "/docs/concepts/roles.md" >}}) · [Follow and steer]({{< relref "/docs/use/workflow/following-and-steering.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Harnesses & closing the SRE loop" tag="Ecosystem" >}}
Enable OpenCode on Gemini/Vertex ([issue #798](https://github.com/Smana/maku/issues/798)) and wire RunLore post-merge verification ([issue #886](https://github.com/Smana/maku/issues/886)).
{{< status-refs >}}[OpenCode]({{< relref "/docs/use/repositories/opencode-harness.md" >}}) · [ADR-0066]({{< relref "/docs/decisions/0066-rules-live-in-the-repository.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Forgejo forge support" tag="Ecosystem" >}}
Add a Forgejo adapter alongside GitHub for issue intake, pull requests, review/merge gates, and repository standing so teams running self-hosted Git forges can adopt Maku end to end.
{{< /status-row >}}

{{< status-row title="Matrix / Element chat support" tag="Ecosystem" >}}
Add a Matrix adapter (for Element and other Matrix clients) on top of Maku's provider-agnostic chat core as an open-source, self-hostable alternative to Slack for task intake, approvals, and bidirectional room Team sync.
{{< /status-row >}}

{{< status-row title="End-to-end OTel tracing & outcome analytics" tag="Observability" >}}
Propagate W3C `traceparent` across `maku-bridge` → `maku-broker` → PostgreSQL, and unify merge rate, revert rate, human wait, and cost per merged PR into one analytics view.
{{< status-refs >}}[Metrics]({{< relref "/docs/reference/metrics.md" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< /status-ledger >}}

## Known limitations {#limitations}

Sharp edges to know before adopting.

{{< status-ledger variant="limits" >}}

{{< status-row title="Private-repository conversational planning" state="limit" >}}
`handoff({text})` on a private repository requires `privateCode.acknowledged` and an `internal` planner route (plus `global.slack.allowPrivateRepos` from Slack); otherwise use `handoff({issues})` or file the issue directly.
{{< /status-row >}}

{{< status-row title="GitHub Actions logs without `forge_read`" state="limit" >}}
Without `forge_read` enabled (`broker.hardening.forgeRead.audience`), runs cannot read failed GitHub Actions job logs because GitHub hosts logs outside the sandbox's egress allow-list. Enabling `forge_read` serves failed job logs (`checks`) server-side to every run with zero extra egress.
{{< status-refs >}}[Hardening]({{< relref "/docs/concepts/hardening.md#hardening-reads-filtered" >}}) · [Upgrading]({{< relref "/docs/operate/upgrading.md#ci-job-logs" >}}){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Late cost settlement and approval-binding edges" state="limit" >}}
Ended task costs settle by default (`facts.finalSpend`) and approvals settle for two minutes (`approval_settling`), though a few late-settlement and approval-binding edge cases remain.
{{< status-refs >}}[Late settlement](https://github.com/Smana/maku/issues/279) · [Approval binding](https://github.com/Smana/maku/issues/280) · [Binding edges](https://github.com/Smana/maku/issues/304){{< /status-refs >}}
{{< /status-row >}}

{{< status-row title="Mistral as an implementer" state="limit" >}}
Mistral can spend a whole run budget on a small change; avoid it as an implementer.
{{< /status-row >}}

{{< /status-ledger >}}
