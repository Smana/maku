---
title: "Security"
weight: 40
description: "The broker is the one place that authorizes room actions, so it is designed to fail safe: a compromised broker still cannot rewrite history, create a run, or reach a harness's."
diataxis: explanation
aliases:
  - /docs/security/
---

The broker is the one place that authorizes room actions, so it is designed to fail safe: **a
compromised broker still cannot rewrite history, create a run, or reach a harness's keys**. The
database enforces append-only storage, only the factory creates runs, and events
are pushed by the sandbox rather than pulled from it. Approvals are oversight, not a boundary: what
a run can do is fixed when it is created, by controls outside the sandbox. Concrete port, policy,
RBAC, redaction, webhook, Slack and supply-chain tables live in
[Security controls]({{< relref "/docs/reference/security-controls.md" >}}).

## Threat model

![Threat model. GitHub issues, PRs, ruleset; OIDC issuer; oauth2-proxy (:4180); maku-slack (Socket Mode / Events API, zero K8s API); atenet-egress (ActorEgressPolicy), pod fallback: egress-proxy :3128; maku-broker (:8080 / :8443 / :8090); Postgres room log, (append-only RLS); maku-bridge, external (agent-system); maku-factory & minter, :8082 API · :8083 CredentialProvider; and 12 more](/images/diagrams/docs-concepts-security-threat-model.svg)

The design's threats, the controls against each, and the package or mechanism that holds the control.

| # | Threat | Controls | Control | Residual |
|---|---|---|---|---|
| T1 | Prompt injection by a human participant | Only members prompt; attribution is immutable; a run cannot exceed its role permissions; side-effect classes need an approver | Room roles (`internal/policy`), approvals, the broker-stamped `actor` | Wasted budget, bad code; bounded by budgets and the merge gate |
| T2 | Injection from agent to agent (brief, verdict, branch code) | No direct agent-to-agent path; peer text fenced as data; reviewers have read-only forge scope; a verdict has no power beyond the factory's merge gate | The fenced brief (`internal/brief`); room tools are the only agent write path (`internal/mcp`) | An injected reviewer can approve bad code *inside the room*; CI and the merge gate remain |
| T3 | Injection into humans | Approval cards render the raw, redacted action, not the agent's prose, plus the `causedBy` author | The approval card (`internal/humanapi`, `web/`) | Social engineering of an approver |
| T4 | Impersonation | The broker stamps `actor` from the credential; offline JWT checks; a live `AgentRun` watch; re-validated human tokens; a human's ZITADEL user must still be active, admins included; a run joins only its own `roomRef` | `internal/authn`, `internal/runwatch`, `internal/ghidentity` (`CheckActive`) | A token from a replaced pod of a still-live run is accepted until it expires (≤ 600 s); a deactivated user's token, which verifies offline for up to 12 h, until the 5-minute access cache expires |
| T5 | Replay, duplicates | Unique idempotency keys; single-use `approvalId`; `driverEpoch` fencing; short-lived tokens | `internal/store`: the idempotency key, the epoch trigger, the `approvals` table | — |
| T6 | Self-confirmation at the harness | Approvals are oversight by design; consequential actions are enforced outside the sandbox; agent events are untrusted claims | Approvals; the gateway and the forge outside the sandbox | A self-confirmed in-profile action is logged as reported; gateway and forge logs are ground truth |
| T7 | Authorization bypass at the broker | One enforcement point; every action re-checked against database state; `not_permitted` counted and alerted | The policy matrix and its table test (`internal/policy`); `RoomRejectedActionsSpike` | Broker bugs |
| T8 | Transcript leakage | Redaction before append; members only; tailnet host; no transcript in PRs; append-only role; retention | `internal/redact`, the database roles, retention; room membership; the PR carries a room id, not a transcript | Secret shapes gitleaks does not know |
| T9 | Cross-site WebSocket hijacking | `Origin` check; oauth2-proxy cookie `SameSite=Strict` | `internal/humanapi`; oauth2-proxy | — |
| T10 | XSS from LLM output | Markdown rendered with HTML disabled; strict CSP; HttpOnly cookie | `web/`; `internal/humanapi`'s headers; oauth2-proxy | XSS could still act *as* the user through the page |
| T11 | Denial of service | Size and rate limits; byte budgets per connection; authentication before subscription; gateway budgets bound agent loops | Payload and batch limits (`internal/envelope`, `internal/bridgeapi`); connection and rate limits (`internal/humanapi`) | A tailnet member can load the broker |
| T12 | Broker or chat adapter compromise | No harness keys (events are pushed); append-only log; broker-only `signing-secret` + Postgres `chat_replay_fence` + `textHash`/`maku_text` binding under Events API; `forge.push` fail-closed under Socket Mode; zero-K8s adapter (`automountServiceAccountToken: false`, no RBAC/apiserver egress, threads in Postgres) | Database grants/triggers ([room log]({{< relref "/docs/reference/room-log.md#the-guarantees" >}})); broker RBAC; `ProofVerifier` ([the Slack App]({{< relref "/docs/reference/security-controls.md#the-slack-app" >}})) | A compromised broker reads every room, requests runs as a connected human, and decides pending approvals. Under Events API, `maku-slack` cannot forge or replay clicks or alter bound text; under Socket Mode it acts as linked users (`proof: unsigned`) within their standing and budgets, but cannot approve `forge.push` unless `allowUnsignedDecisions: true` (`chat_unsigned_deputy`) |
| T13 | Untrusted issue text reaching a prompt | Every text written outside the platform is defused before an agent reads it: invisible and control characters removed, images and raw HTML defused, fence look-alikes replaced, repeated until nothing changes | `internal/factory/sanitize`: a text whose markup does not settle is replaced whole by `Withheld`, failing closed | It is a filter, not a boundary: egress policy and the merge gate's paths are the controls |
| T14 | A forged `Agent-Run` trailer | Trailers are provenance hints, never authorisation; the merge gate binds commits to the agents App by push identity: every push to the branch must be the agents App's in GitHub's repository activity | The merge gate; [`images/maku-harness/README.md`](https://github.com/Smana/maku/blob/main/images/maku-harness/README.md) | The binding is to the App, not the task: any implementer run can push as the bot. Commits are not signed |
| T15 | Theft or misuse of the merger key, or of the factory pod's other GitHub keys | One workload mounts it; under policy-bot the repository's ruleset lets only that App, and a repository admin, bypass a plain merge; without it, the ruleset requires `maku/merge-gate` from that App ([the merge gate's Apps](#the-merge-gates-apps)) | The chart's `apps.merger.existingSecret` (`charts/maku-factory/values.yaml`); the ruleset | Whoever holds the key can merge. The factory pod holds the factory App's key and, with `runTokens`, the agents App's: whoever takes the pod can mint any role's token on every repository either App is installed on |
| T16 | Work started on a repository by someone who may not change it, or through another repository's room or branch | A room's runs act on its `spec.repository`, a resumed branch on its last run's; every human run needs `write` on the repository on GitHub, admins included, failing closed; a label counts only from that repository's maintainers with `write`; each repository has its own GitHub connections | `internal/factory/api` (`admitRoom`, `admitResume`, `mayWrite`), `internal/repoaccess`, `internal/factory/intake`; [factory]({{< relref "/docs/reference/config.md#who-may-start-work-on-a-repository" >}}) | A permission revoked inside the 5-minute cache |
| T17 | Two factories (a rebuilt cluster on a stale pin, a second cloud) acting on one repository | The repository's default branch names its one factory in `.github/maku.yaml`, a gate path; a factory it does not name takes no intake, schedules or API runs and merges nothing; an unread fence ages out to not owned | `internal/factory/fence`; [factory]({{< relref "/docs/reference/config.md#the-ownership-fence" >}}) | Up to 15 minutes of a stale answer while GitHub is unreachable |
| T18 | Malicious or branch-injected skills (GitInject / prompt smuggling in `.agents/skills/`) | Default-branch pinning at run creation; `.agents/skills/` excluded via sparse checkout on normal runs; native harness skill, settings and `AGENTS.md` loaders disabled, the merged `AGENTS.md` given in the rules; broker-served `skill_load` with immediate deny-only stop; `allowed-tools` ignored; `skill_path` and `skill_security` human-only holds; static SkillSpector scan in a zero-token, zero-egress Job | `internal/skills`, `internal/bridgeapi`, `internal/factory/skillscan`, [Run skills](#run-skills) | A merged malicious skill runs under the role's existing permissions until a maintainer stops or removes it |
| T19 | Cloud credential theft or unauthorized cloud check from a shared room | Cloud credentials stay inside an isolated provider outside the runs namespace; dual opt-in (platform config + reviewed `.github/maku.yaml`); same-origin human-web sessions only with actor-bound HMAC previews; no self-approval; mTLS SPIFFE peer checks + 10 s leases; broker-only `capability_finding` release | `internal/factory/capability`, `internal/bridgeapi`, `internal/store`, [Isolated cloud capabilities](#isolated-cloud-capabilities) | A compromised provider still holds its own read-only cloud IAM role, bounded by its IAM policy and network policy |

## Identities

| Principal | Credential | Validated by the broker | Canonical id |
|---|---|---|---|
| Agent run | A projected ServiceAccount token of `<runs.namePrefix><runId>` (`run-` by default) in `agents`, audience `room-broker`, 600 s, mounted **only** in the bridge container | Offline against the JWKS of an issuer in `runIssuers`; `sub` must match the issuer's `subPattern`; then the `AgentRun` must be live and name a room | `agent:<runId>` |
| System caller | A ServiceAccount token with audience `rooms-system` (the platform's Kyverno policies reserve every `room-broker*` audience for `agents`) | Offline against `systemIssuer` (mode `jwks`), or by the apiserver when it says `mode: tokenreview`; `sub` must be a key of the `systemPrincipals` allowlist, which needs an issuer. The issuer is optional: without one, the broker's system authenticator never authenticates and the routes answer `401` | e.g. `system:factory` |
| Human | A ZITADEL ID token and a JWT access token, both from oauth2-proxy | Offline: issuer, expiry, groups; `aud` holds the project id and a rooms client, and the token names that client: the ID token in `azp`, the access token in `client_id`, since ZITADEL access tokens carry no `azp`. The two must share the `sub` and the client | `human:<sub>` |
| Human, preset `generic`, `tokenUse: id` ([identity]({{< relref "/docs/install/identity.md" >}})) | The IdP's ID token, beside a distinct access token oauth2-proxy writes; maku's own ID token as a bearer | Offline: issuer, expiry, the roles claim; `aud` holds the client it was issued to (`azp`, else `client_id`, else its one `aud`), never a `typ: at+jwt` access token. The access token is not parsed | `human:<sub>` |

Why offline: every consumer validates issuer-agnostically. A runtime whose identities are
not ServiceAccounts needs one more `runIssuers` entry, not a new code path. Liveness comes from the
`AgentRun` itself (`status.phase` and the `agents.ogenki.io/revoked` annotation): when a run turns
terminal, revoked or deleted, every replica drops its connections on the watch event.

The allowlist of system callers names the factory:
`system:serviceaccount:agent-system:agent-factory: system:factory`.

**Humans.** The `rooms-proxy` ZITADEL client issues JWT access tokens, unlike the platform's other
clients, so that the broker and the factory can validate them offline. oauth2-proxy keeps them in an
HttpOnly, `SameSite=Strict` cookie, away from a page that renders LLM output. Two ZITADEL project
roles, flattened into `groups`, gate access: `agents-admin` (owner and approver everywhere) and
`agents-member` (may create rooms, and watches a room only under room access, below). The broker
reads the two names from its config's `human.groups`, the factory's run API from its config's
`api.groups`, which defaults to the same two. Anyone else is refused
at oauth2-proxy and again by the broker. Revoking a group takes effect within the hour, when
connections re-authenticate.

**Room access.** A room is never more visible than its repository. For a member, the broker checks repository read permission against the numeric GitHub id proved by OAuth ([GitHub account link]({{< relref "/docs/install/github-link.md" >}})); the user token is revoked immediately after `GET /user`, and never stored. Lookups resolve through the factory App and cache for at most 5 minutes, failing closed on error (`X-Rooms-Access: unlinked` with no link; `agents-admin` bypasses). Cookie-nonce PKCE and session-`sub` confirmation prevent link CSRF, and one GitHub id maps to one account. Links stay active while seen within `activeWindow` (`user_inactive` afterwards; residual: a deactivated user's Slack link acts until `activeWindow` or an admin unlink).

When requesting a run on a human's behalf, the broker forwards that human's access token, never an asserted `sub`, so the factory verifies the principal itself.

**Web sessions vs. `maku` under `tokenUse: id`.** Only web sessions may steer or decide. Under the generic preset's `tokenUse: id`, a web session arrives with an ID token beside a distinct `X-Forwarded-Access-Token`, whereas `maku`'s bearer arrives with equal or absent access-token headers. This relies on oauth2-proxy overwriting `X-Forwarded-Access-Token` on every request and nothing reaching `:8080` around oauth2-proxy.

## The merge gate's Apps

Two GitHub Apps back the factory: the **factory App** reads and narrates (with the merger beside it or folded in), and the **agents App** (`agentsLogin`) is the identity runs push and open pull requests as. The merger posts `maku/merge-gate`, pinned by `integration_id` in the branch ruleset ([branch protection]({{< relref "/docs/concepts/factory.md#branch-protection-for-the-merge-gate" >}})): human roles and the merger App bypass it, never the agents App. It turns `success` only immediately before the factory merges (rolling back to `pending` or `failure` if the merge fails); shadow decisions stay `pending`. The demo's single App keeps the gate advisory ([quickstart]({{< relref "/docs/get-started/quickstart.md" >}})).

**Runs must carry App tokens, never a user PAT.** Because ruleset bypasses are granted by repository role, giving runs a human write/maintain/admin PAT lets agents merge past `maku/merge-gate`; `runController.gitSecret` is demo-only. Every run and publisher scope comes from `minter.Roles` ([role-table invariants]({{< relref "/docs/reference/security-controls.md#role-table-invariants" >}})).

**Residual: an agent's merge.** Before H3 removes `contents: write` from writer tokens, an implementer or tester could merge during the brief window while `maku/merge-gate` is `success`. Any PR merged by `agentsLogin` is counted as `agent_merged` (`maku_factory_pr_outcomes_total`, alert `FactoryAgentMerged`) and logged at error level.

## Policy-change pull requests

With `Factory.spec.gitops`, the factory App may open `factory/promote-<owner>-<repository>-<policy>-<base sha7>` PRs (flipping only `mode: shadow` to `mode: live` with an optimistic blob SHA) and `factory/drill` revert PRs. Both broker and factory re-verify maintainer access before writing; `promote` never enables auto-merge or merges, and audit records close only when the binding goes live or the PR closes unmerged.

## Authorization

Room roles (`watcher`, `collaborator`, `owner`) are cumulative, the `approver` flag is independent, and the `driver` is one token; the broker enforces the full [authorization matrix]({{< relref "/docs/reference/security-controls.md#authorization-matrix" >}}) (`internal/policy`) on every request:

- **Never an agent approves**: one injected transcript would otherwise approve another's action.
- **Never from `maku`**: tokens issued to the CLI client (and `POST /mcp`) cannot decide, steer, interrupt, or move the driver token, because a local agent could invoke them; their text is stored as machine-sent.
- **Four-eyes and async-only chat** (four-eyes off by default, per room): humans in the turn's `causedBy` chain — including chat steerers (`queue`) and task amenders (`task_amended`) — cannot decide its approvals. No chat message injects into a live turn; every chat write needs an author-only Confirm within `confirmTTL`.
- **An invite is two writes**: Room CR update, then `participant` append; retrying with the same `clientSeq` heals a partial failure, and sealed rooms refuse before the update.
- **The broker never creates `AgentRun`s**: its RBAC allows `get`, `list`, `watch`, `delete`, and `patch` on `agentruns` in `agents`, CRUD on `rooms`, leases, and no cluster-admin. The chart's `ValidatingAdmissionPolicy` `room-broker-<namespace>-agentruns` restricts `patch` to the three suspend annotations (`agents.ogenki.io/operating-mode`, `remaining-seconds`, `resumed-at`) — never spec, labels, finalizers, owners, or meter annotations.
- **Per-run git Secrets without readback**: under `runTokens.perRun`, the factory holds `create`, `patch`, and `delete` (never `get`, `list`, or `watch`), bounded by a `ValidatingAdmissionPolicy` to `<namePrefix><8 chars>-git` ([run-token Secret admission]({{< relref "/docs/reference/security-controls.md#the-factory-writes-run-token-secrets-it-cannot-read" >}})).
- **Broker-confirmed handoffs**: web **New task** starts require `factoryLogin` to apply `factory/ready` first and match a broker append-only start record (readable only by `system:factory`, written within 10 minutes for a linked maintainer with write); unchecked starts fail closed (`handoff_unconfirmed`), and no user token is stored ([New task]({{< relref "/docs/use/interfaces/web-ui.md#new-task-and-investigate-with-an-agent" >}})).
- **Sponsored principals**: machine clients bound to a maintainer are capped server-side by sponsor write access, `dailyUSD`, `maxCostUSD`, `maxOpenTasks`, and repository allowlists, and never steer, approve, or call `/v1/runs` ([sponsored principal bounds]({{< relref "/docs/reference/security-controls.md#a-sponsored-principals-bounds" >}})).

### Coordination parents

A family spans repositories, so the parent room's gate is not enough (v4 MR13). Every read of a
parent — its view, its summary, its needs, its brief and its checkout document — filters each child
by the caller's own GitHub read of that child's repository, at the time of the read, with nothing
cached: `agents-admin` widens nothing, and a missing link, a lookup error or a GitHub error
withholds the child. A sponsored principal reads only the repositories its
`human.mcp.sponsored[].repositories` lists. A withheld child is a count, and the family-wide fields
that could reveal it by prose or by subtraction are cleared with it. The checkout document is served
only to a caller who reads every child. The unfiltered view never leaves the broker.

## Private code

Private repositories derive `dataClass: internal` server-side and require `spec.privateCode.acknowledged: true` ([private code]({{< relref "/docs/install/_index.md#private-code" >}})). Chat intake additionally requires an internal planner route (`human.intake.plan.internal`) and per-provider `allowPrivateRepos: true` (default `false`); while unset, chat reads and the team feed return internal rooms only as restricted stubs.

## Network

Every namespace runs default-deny with one allow rule per documented flow, and the bridge-to-broker (`:8443`) and broker-to-factory (`:8082`) hops run reloaded TLS ([TLS on :8443]({{< relref "/docs/reference/security-controls.md#tls-on-8443" >}})).

Run confinement is controlled by `maku.networkPolicies.mode` ([network policies and modes]({{< relref "/docs/reference/security-controls.md#the-run-paths-network-modes" >}})):

- **`cilium`** confines each run with a per-run `CiliumNetworkPolicy` that filters DNS names and restricts HTTPS egress to GitHub, the run's declared allow-lists, the model gateway and (when enabled) the OTLP collector.
- **`kubernetes`** pairs default-deny `networking.k8s.io/v1` `NetworkPolicy` rules with a `CONNECT`-only forward `egress-proxy` rooted in the immutable `maku.ogenki.io/egress` pod annotation; before starting any run, the run-controller's preflight proves that the CNI denies unallowed egress. DNS to cluster DNS remains open in `kubernetes` mode, leaving DNS tunnelling as its documented residual.
- **`none`** applies no network confinement and surfaces `network_policy_none` on the install banner.

![Network. sandbox actor created (gVisor / microVM), ActorEgressPolicy + install set (pod: annotations); install phase (atenet-egress passthrough), toolchains, hooks, prefetch (skipped on sourceTag); install set closed (one-way), atenet-egress narrowed (pod: annotation); agent phase (atenet-egress): git, GitHub API, allow-lists, agentgateway, external maku-bridge owns :8443; and 4 more](/images/diagrams/docs-concepts-security-network.svg)

**The install set closes one way.** A run's toolchains, check hooks and dependency prefetch install
before the agent starts, through the install set: GitHub's release hosts, hook registries and any
`kind: install` allow-list. The harness then closes the set, or its deadline does; the proxy records
the close on the pod, and the run-pod admission policy refuses any change that would reopen it. After
the close, the `github` allow-list is git and the API only.

GitHub's release and raw hosts are off every run allow-list: check-enabled runs open them only while installing pinned tools, then close them at the egress proxy before starting the agent (`egress_install_open` on failure; later attempts log `install_closed` and alert `MakuEgressInstallClosedRefusal`). Residuals: `git clone` of public `github.com` repos, requested package allow-lists, and install hosts staying open for the full run in `cilium` mode ([network modes]({{< relref "/docs/reference/security-controls.md#the-run-paths-network-modes" >}})).

In `gateway` model mode (the production default), no provider API key enters the runs namespace: each run receives a projected ServiceAccount token scoped to `<prefix>.<dataClass>.<alias>` for the run's deadline plus 10 minutes, verified offline by `agentgateway` ([the run's model credential]({{< relref "/docs/reference/security-controls.md#the-runs-model-credential" >}})). Run pods themselves are gated by an in-tree `ValidatingAdmissionPolicy`, `restricted` Pod Security, digest-pinned image repositories and a `runs` `ResourceQuota` ([the run pod's admission]({{< relref "/docs/reference/security-controls.md#the-run-pods-admission" >}})).

With [cluster tools]({{< relref "/docs/install/cluster-tools.md" >}}) on, a matching run holds another projected token, scoped to `<audiencePrefix>.<role>.<class>` for the tools gateway only. The run-pod policy admits that audience only on the configured roles, and the run's network policy opens the gateway's pods on the configured port and nothing else. The token is mounted in the harness alone.

## MCP guardrails {#mcp-guardrails}

The humans' MCP server (`POST /mcp`, via `maku mcp` or direct connection) is bounded:

- **Callers:** `maku` CLI or direct OAuth tokens (`mcp_needs_maku` otherwise), plus sponsored principals scoped to their repositories and caps.
- **No decisions:** no tool approves, steers a live run, or moves the driver token (`steer` returns a one-time web link).
- **Limits:** 128 KiB JSON-RPC messages, 10 req/s (burst 20) per principal; refusals return a [BlockResult]({{< relref "/docs/concepts/glossary.md#blockresult" >}}).
- **Observed:** one span and count per call (`maku_mcp_*`), tool and outcome only, never arguments.

## The opt-in browser

A Repository with `spec.screenshots` gives its implementer and tester runs a `browser` sidecar. The run-pod admission policy admits a container named `browser` only on implementer and tester pods, mounting only its own `/tmp` and cache, with no env read from a Secret or ConfigMap. Its gate refuses every URL but loopback, and Chromium resolves no other host. Network policy is per pod, so a Chromium exploit can reach what the harness reaches; the sidecar holds no credential. Screenshots reach the broker only through the room-bridge, whose token never enters the harness container, and the broker re-encodes each one. They are shown to room readers only and never posted to GitHub ([Browser verification]({{< relref "/docs/use/repositories/browser-verification.md#boundaries" >}})).

## Run skills

Run skills opt in through `metadata.maku-roles` (`implementer`, `tester`, `reviewer`) on the repository's default branch. The factory pins each eligible skill at run creation, and normal runs exclude `.agents/skills/` from their checkout via `git sparse-checkout` (only `skill`-class drafting runs opt out via `AGENT_SKILLS_CHECKOUT=1`), so branch-injected files cannot steer a run. The shared bootstrap extracts companion files from the pinned commit into read-only `/workspace/skills/<name>/`, verified against broker-supplied SHA-256 digests, while `SKILL.md` text is delivered exclusively through `skill_load` (subject to an immediate deny-only maintainer stop). Both OpenCode and OpenHands disable their native skill loaders, and `allowed-tools` is ignored — skills grant no tool, token scope, or egress ([Skills for task runs]({{< relref "/docs/use/learning/skills.md" >}})).

Any agent pull request touching `.agents/skills/` is held for a human merge (`skill_path`). With `skillScan.enabled`, every pull request head touching `.agents/skills/` is scanned statically by [SkillSpector]({{< relref "/docs/use/learning/skill-security-scan.md" >}}) in a digest-pinned Job with `automountServiceAccountToken: false`, no credentials, and a deny-all policy (`maku-skill-scan-deny`) proved active by an init deny probe before scanning starts; `HIGH`/`CRITICAL` findings or scan failures hold with `skill_security` (`maku/skill-scan` required from the merger App) until a maintainer's head-bound `/factory skill-override`. `skills.trustedSources` admits public repositories only, pinned per draft; private sources are never read, and adapted skills go through the same scan and human merge.

## Untrusted-input hardening

The hardening track moves agent writes to GitHub behind a threat check the factory runs outside
the sandbox:

| Layer | Checks |
|---|---|
| T1, schema | An output's type, size, caps and label allowlist |
| T2, sanitise | The text a write publishes |
| T3, secrets | The redactor's rules, and the run's canary |
| T4, paths | A push's files against the protected paths |
| T5, classifier | agent-guard's prompt-injection verdict |

Repositories progress through four stages before coordination's `execute` admits them ([hardening stages and residuals]({{< relref "/docs/reference/security-controls.md#untrusted-input-hardening-stages-and-residuals" >}})):

1. **Audit** (`mode: audit`): checks `T1`–`T5` evaluate writes after the fact as `output_shadowed` records and plant a per-run canary in writer briefs, without blocking the run's own token.
2. **Non-code outputs enforced** (`enforceOutputs: [pr, comment, labels, issue]`): writer runs submit structured `output_*` tool calls that the factory checks and publishes as the agents App, while the post-run tracer flags any direct bypass as `untraced_write` until `pull_requests: write` leaves the sandbox role.
3. **Push enforced** (`enforceOutputs` includes `push`): `git push` becomes an inspected git bundle (`output_push`) verified in a bare, blobless mirror outside the sandbox (fsck, no hooks, no submodules/symlinks/binaries, diff caps, `T1`–`T4`, protected-path approval), letting implementer and tester tokens drop `contents: write` and closing the agent-merge window.
4. **Reads filtered and ready** (`mode: enforce`): runs read issues, pull requests and checks through `forge_read` so text below `minAuthorTrust` is withheld inside the factory, and the run pod loses `api.github.com` egress; once all seven readiness checks hold, the repository reports ready.

## Isolated cloud capabilities

With [isolated cloud capabilities]({{< relref "/docs/install/external-capabilities.md" >}}), cloud credentials and API egress stay outside the runs namespace. Eligible humans run bounded checks (`database.health`, `logs.read`, `infra.plan`, `integration.test`) only from a same-origin web room using single-use HMAC previews bound to actor, task, room, commit SHA (for code checks), and digests; CLI/MCP tokens, sponsored principals, and agents are refused. Sensitive checks require `review` or `independent_review`; allowlisted system principals can trigger only pre-authorized read-only checks via `POST /v1/capability-events`. Over SPIFFE-verified mTLS with 10-second leases, the factory logs grants to `capability_audit_outbox` and appends only bounded `capability_finding` events (`health-status-v1`, `log-summary-v1`, `plan-summary-v1`, `test-summary-v1`).

## Recommendations

A person's answers stay in the broker's database: `advice_answers` (deleted with the room), `advice_tips` (deleted after 90 days idle; dismissing clears `room_id`) and `advice_prefs` (kept). Routes answer the caller only, or a chat app [acting for a linked user]({{< relref "/docs/reference/slack.md#question-after-a-bad-task" >}}). GitHub, logs, traces and metric labels never get a name, answer or tip; a sent fix links its tasks, whose pages show who started them. An operator with database access can read these rows.

## Reporting a vulnerability

Privately, through [GitHub security advisories](https://github.com/Smana/maku/security/advisories/new),
never a public issue. See [SECURITY.md](https://github.com/Smana/maku/blob/main/SECURITY.md).
