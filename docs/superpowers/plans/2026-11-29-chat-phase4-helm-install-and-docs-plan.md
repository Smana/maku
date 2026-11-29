# First-Class Chat Phase 4 — Helm Consolidation, `maku install`, Reader Docs & Live Proof

> **For agentic workers:** Depends on Phases 1–3 merged. Follow TDD strictly for chart render assertions (`tests/render.sh`) and `internal/install` tests. Run `task check` before every commit.

**Goal:** Deliver the one-toggle Helm & `maku install` operator experience for Slack v5 (Socket Mode default with zero public ingress, zero Kubernetes API access in `maku-slack`, `signing-secret` exclusively in `maku-broker` under Events API, consolidated `human.chat` broker config, and umbrella `global` wiring), update Maku's reader docs and architecture map, and verify all acceptance criteria AC1–AC12.

**Architecture:**
- `charts/maku-slack`: done in Phase 2 (its Task 8), because `task chart:check` loads the chart's config with the adapter's loader; this phase only re-verifies its negative assertions under the umbrella.
- `charts/maku`: render consolidated `human.chat` config, mount `signing-secret` in `maku-broker` ONLY when `transport: events`, surface `chat_unsigned_deputy` banner warning when `socket` + `allowUnsignedDecisions: true`.
- `charts/agent-factory`: single-source `slack.enabled` + `slack.teamID` + `slack.transport` in `_helpers.tpl` and in `_seams.tpl` (which is generated: `hack/gen-seams.go` from `internal/install`, never edited by hand), omit `expose.slack` in Socket Mode, add internal classifier route option in `gateway-catalog.yaml`.
- `internal/install`: add optional Slack Socket Mode onboarding flow.
- `website/content/docs/*` + `AGENTS.md`: update Slack guide, security controls, status page, and package map obeying `hack/docs.sh`, `hack/vocabulary.sh`, and `hack/names.sh`.

**Tech Stack:** Helm 3, Go (`internal/install`), bash chart render tests (`tests/render.sh`), Markdown docs.

**Spec:** [`docs/superpowers/specs/2026-11-29-first-class-chat-and-slack-v5-design.md`](../specs/2026-11-29-first-class-chat-and-slack-v5-design.md) (§5.1, §7.2, Observability, Acceptance Criteria AC1–AC12).

---

## Global Constraints

- **Chart tests must assert security invariants negatively:** `charts/maku-slack/tests/render.sh` MUST fail if `signing-secret`, `Role`, `RoleBinding`, `factory-slack-threads`, `kube-apiserver`, or `automountServiceAccountToken: true` appears in rendered `maku-slack` output.
- **Reader documentation rules (`hack/docs.sh`, `hack/vocabulary.sh`, `hack/names.sh`):**
  - Never use `"harness profile"`, `"capability profile"`, `"egress profile"`, or `"trio"` in reader prose — say `workflow`.
  - Never leave per-row status tags on reader pages or dead relative links/anchors.
  - Never put pre-rebrand artifact, API group, or metric names outside historical docs.
- **Verify charts with `task chart:check`**, quickstart with `task quickstart:check`, docs with `task docs` and `task names`, and everything with `task check`.
- **`chart:check` regenerates before it diffs.** It runs `task chart:seams` (`_seams.tpl` in both charts and the table in `website/content/docs/install/install-secrets.md`) and `task install:schemas` (each chart's `values.schema.json` copied into `internal/install/schema/`), then `git diff --exit-code` on all of them. Every task below that adds a value updates the chart's `values.schema.json`, and commits the regenerated files.
- **Quote `on`.** `human.chat.intents.mode` and a channel's `intents` are strings; a bare `on` in values is a YAML 1.1 boolean. Templates render them with `quote`, examples show `"on"`, and a render test passes the bare form and asserts the loader still reads `on`.
- **Metric names in alerts and docs:** the broker's are `maku_rooms_chat_*`; the adapter's are `maku_slack_*` (`maku_slack_socket_state`, `maku_slack_intents_total`).
- **English conventional commits, no trailers; never override `HOME`.**

---

### Task 1: `charts/maku-slack` (Moved to Phase 2)

This task is Phase 2's Task 8: the chart's rendered config is loaded by the adapter's own loader in `charts/maku-slack/tests/render.sh`, so the chart and the loader had to change in one pull request. Nothing is left to build here.

- [ ] **Step 1: Confirm it landed** by running `helm lint --strict charts/maku-slack` (with the `--set` flags `task chart:check` passes) and `bash charts/maku-slack/tests/render.sh`: Socket Mode by default, `automountServiceAccountToken: false`, no `Role`, `RoleBinding` or `factory-slack-threads`, no `signing-secret` in either transport, no apiserver egress.

---

### Task 2: Update `charts/maku` (`human.chat` Broker Config & Broker-Only `signing-secret`)

**Files:**
- Modify: `charts/maku/values.yaml` (add `broker.chat` consolidating `broker.slack*`, with `providers.slack.{enabled,principal,workspaceID,transport,signingSecret,allowPrivateRepos,allowUnsignedDecisions}` and `intents.{url,internalURL,...}`)
- Modify: `charts/maku/templates/_helpers.tpl` and broker configmap / deployment templates (render `human.chat`, mount `signing-secret` volume in `maku-broker` ONLY when `transport == "events"`, keep legacy `broker.slack*` working with chart NOTES warning for one release and fail the render when both `broker.chat` and a `broker.slack*` value are set, as the loader would; `mode` rendered quoted; `chat_unsigned_deputy` needs no chart value, the broker derives it)
- Modify: `charts/maku/values.schema.json` (the `broker.chat` block), then `task install:schemas`
- Modify: `charts/maku/tests/render.sh` (validate rendered broker config via `maku-broker` strict loader for Socket Mode, Events API Mode, `allowUnsignedDecisions: true`, and legacy `broker.slack*` deprecation path)

- [ ] **Step 1: Add failing render assertions to `charts/maku/tests/render.sh`**
  - Socket Mode: broker config passes strict `config.Load`, has `human.chat.providers.slack.transport == "socket"`, does **not** mount `signing-secret`.
  - Events API mode: broker mounts `signing-secret` and sets `human.chat.providers.slack.signingSecretFile`, passes strict `config.Load`.
  - Socket Mode + `allowUnsignedDecisions: true`: broker config passes strict `config.Load` and surfaces `chat_unsigned_deputy`.
  - Legacy `broker.slack*` values alone: the config loads with the deprecation warning, the synthesized provider is `socket`, and no `chat_unsigned_deputy` appears; legacy and `broker.chat` together fail the render.
  - `broker.chat.intents.mode=on` passed bare (`--set`, so Helm reads a boolean): the rendered config still loads as `on`.
- [ ] **Step 2: Run `task chart:check` to confirm failure**
- [ ] **Step 3: Update `charts/maku` values and templates**
- [ ] **Step 4: Run `task chart:check`**
- [ ] **Step 5: Commit**
  `feat(charts/maku): render consolidated human.chat config and broker-only signing-secret`

---

### Task 3: Consolidate Umbrella `charts/agent-factory` & Monitoring Rules

**Files:**
- Modify: `charts/agent-factory/values.yaml` (single `slack:` block: `enabled`, `teamID`, `transport: socket`, `dmFeedChannel`, `allowPrivateRepos: false`, `allowUnsignedDecisions: false`, `principal: slack-intake`)
- Modify: `charts/agent-factory/values-slack.example.yaml` (dramatically simplified Socket Mode example + commented Tier-2 Hardened Events API section)
- Modify: `charts/agent-factory/templates/_helpers.tpl`, and `_seams.tpl` through its generator (derive `maku-slack`, `maku`, and `maku-factory` sponsored principal/webhook/URL seams from one source)
- Modify: the adapter's network policy under the umbrella: its egress reaches `maku-broker` and Slack only, never `maku-factory` (spec §7.2)
- Modify: `charts/agent-factory/templates/expose.yaml` (omit `expose.slack` HTTPRoute/Ingress when `slack.transport == "socket"`)
- Modify: `charts/agent-factory/templates/externalsecrets.yaml` / `secrets.yaml` (wire `app-token` to `maku-slack` in Socket Mode, `signing-secret` to `maku-broker` only in Events API mode)
- Modify: `charts/agent-factory/templates/gateway-catalog.yaml` (optional internal classifier route for private-repo Tier-1)
- Modify: `charts/agent-factory/templates/monitoring-rules.yaml` (add alerts for `maku_slack_socket_state == 0` for 5m, the adapter's gauge, and elevated `maku_rooms_chat_proof_total{result=~"invalid_sig|replay|text_hash_mismatch|action_mismatch|target_mismatch|not_requester|downgrade_refused"}`, the broker's counter; both go through `charts/agent-factory/tests/monitoring.sh` and promtool, and each new alert gets its row in `website/content/docs/reference/alerts.md`)
- Modify: `charts/agent-factory/templates/monitoring-scrape.yaml` if the adapter's ops port is not scraped in Socket Mode (it has no public Service there)
- Modify: `charts/agent-factory/values.schema.json`, `hack/gen-seams.go` / `internal/install` for any seam that changes, then `task chart:seams` and `task install:schemas`
- Modify / Create: `charts/agent-factory/tests/render.sh` (assert Socket Mode produces zero `expose.slack` HTTPRoute and zero `signing-secret` in `maku-slack`, and Events API wires `signing-secret` exclusively to `maku-broker`)

- [ ] **Step 1: Add failing umbrella render tests**
  - Test `profile: pilot` + `slack.enabled=true, slack.teamID=T01234567` renders Socket Mode end to end with zero `expose.slack` and zero `signing-secret`.
  - Test `slack.enabled=true, slack.teamID=T01234567, slack.transport=events` renders `expose.slack` and mounts `signing-secret` on `maku-broker` only.
- [ ] **Step 2: Run umbrella render test to confirm failure**
- [ ] **Step 3: Update `charts/agent-factory` templates, examples, and monitoring rules**
- [ ] **Step 4: Run `task chart:check` and `task quickstart:check`**
- [ ] **Step 5: Commit**
  `feat(charts/agent-factory): unify one-toggle Slack v5 Socket Mode and Events API wiring`

---

### Task 4: Update `maku install` Wizard (`internal/install`)

**Files:**
- Modify: `internal/install/answers.go` (add `SlackEnabled`, `SlackTeamID`, `SlackTransport`, `SlackDMFeedChannel`)
- Modify: `internal/install/questions.go` (add optional Slack setup question defaulting to `transport: socket`)
- Modify: `internal/install/values.go`, `internal/install/secrets.go` (emit minimal umbrella `slack:` block and `app-token`/`bot-token` secret instructions; `signing-secret` only when `events` chosen)
- Modify: `internal/install/questions_test.go`, `internal/install/secrets_test.go`, `internal/install/write_test.go` (update goldens if needed via explicit flag only where rendered manifests change)

- [ ] **Step 1: Write failing tests in `internal/install/`**
  - Socket Mode answer produces minimal umbrella values without `expose.slack` or `signing-secret`.
  - Events API answer emits `signing-secret` under broker secret instructions (never `maku-slack`).
- [ ] **Step 2: Run failing tests**
  Run: `go test -race -count=1 ./internal/install/...`
- [ ] **Step 3: Implement wizard questions, values, and secret instructions**
- [ ] **Step 4: Run tests**
  Run: `go test -race -count=1 ./internal/install/...`
- [ ] **Step 5: Commit**
  `feat(install): add Slack v5 Socket Mode onboarding to maku install`

---

### Task 5: Update Reader Documentation & Architecture Map

**Files:**
- Modify: `website/content/docs/use/slack.md` (document Socket Mode default setup with Slack App manifest YAML snippet, DM cockpit, App Home, optional team feed, full conversational commands [`inbox`, `my tasks`, `plan`, `split`, `answer`, `steer`, `amend`, `stop`, `retry`], private-repo 3-lock opt-in, and Tier-2 Hardened Events API upgrade)
- Modify: `website/content/docs/reference/security-controls.md` & `website/content/docs/concepts/security.md` (document updated Invariant 8, broker-only `signing-secret`, Postgres replay fence, signed `textHash` binding, SS4 unsigned `forge.push` fail-closed + `chat_unsigned_deputy` banner, zero-K8s chat adapter)
- Modify: `website/content/docs/status.md` (update Slack & conversational chat status cleanly with zero per-row status tags)
- Modify: `website/content/docs/reference/config.md` (`human.chat`, the legacy blocks' removal date), `reference/api.md` (`/api/chat/*`; the `/api/slack/*` sections marked as the legacy window's), `reference/metrics.md` (`maku_rooms_chat_*`, `maku_slack_socket_state`, the new labels of `maku_slack_intents_total`), `reference/alerts.md`, `reference/budgets.md` (the three keys a linked chat task reserves under), `reference/sponsored-principals.md` (one principal per provider; what a chat principal may read), `reference/event-envelope.md` and `reference/room-log.md` (`task_amended`)
- Modify: `website/content/docs/operate/upgrading.md` (the order: broker, then `human.chat` and the adapter together; `slack_link_codes` dropped and the rolling-update window; rollback loses links made after the upgrade; the new Slack scopes and the app-level token; `agents.ogenki.io/charged-sponsor` and the platform XRD; the legacy blocks and routes go in the next minor)
- Modify: `AGENTS.md` (the Seams table: `internal/factory/runs`' new annotation and the chat provider seam; the Security rules where the `:8443`/signing-secret sentence needs the broker-only secret; the Package map itself moved with the code in Phase 2)

- [ ] **Step 1: Update the four docs files and `AGENTS.md`**
  - Verify vocabulary: use `workflow` (never `"harness profile"`, `"capability profile"`, `"egress profile"`, or `"trio"`).
  - Verify every metric name uses `maku_*` in reader docs.
  - Say what each transport proves in the words of spec §3.1: Socket Mode is the adapter's word for everything but pushes, and the Slack guide says so where it recommends the default.
  - Add mermaid sequence diagram in `website/content/docs/use/slack.md` showing Socket Mode vs Hardened Events API verification flow.
- [ ] **Step 2: Run doc, vocabulary, and naming gates**
  Run:
  ```bash
  task docs
  task names
  ```
- [ ] **Step 3: Commit**
  `docs(slack): document Slack v5 Socket Mode, DM cockpit, and security model`

---

### Task 6: Full Quality Gate & Live Acceptance Checklist (AC1–AC12)

- [ ] **Step 1: Run complete repository gate**
  ```bash
  task check
  ```
- [ ] **Step 2: Execute live cluster acceptance proof (dev/staging cluster, verifying AC1–AC12)**
  - **AC1:** Deploy `profile: pilot` with `slack.enabled: true, slack.teamID: <T...>` (Socket Mode, zero `expose.slack`). DM bot `"fix typo in README"`, confirm, observe PR opened with clickable URL.
  - **AC2:** Switch to `transport: events`; inspect `kubectl get deploy maku-slack -o yaml` (confirm zero `signing-secret`) and `kubectl get deploy maku-broker -o yaml` (confirm `signing-secret` mounted).
  - **AC3:** Replay captured Events API Confirm payload against broker → confirm `409 replay_detected`; tamper with text after signing → confirm `400 text_hash_mismatch`; send the captured click to another route and with another room → confirm `403 action_mismatch` / `target_mismatch`; call `run_create` with the adapter's bearer and an `on_behalf_of` → confirm `proof_required`; request `/api/slack/decisions` → confirm 404.
  - **AC4:** In Socket Mode, trigger `forge.push` → confirm read-only Room UI link (no buttons); enable `allowUnsignedDecisions: true` → confirm `chat_unsigned_deputy` banner in Web UI.
  - **AC5:** Confirm `steer: <note>` queues for next run (triggers four-eyes) and `amend: <note>` quotes in next brief + comments on GitHub issue without interrupting any active turn; confirm the amender cannot approve the next run's push in a four-eyes room.
  - **AC6:** Test DM `inbox`, `my tasks`, `help`, App Home tab, and optional `dmFeedChannel` (confirm zero DM prompt text in feed channel).
  - **AC7:** Verify `kubectl get pod -l app.kubernetes.io/name=maku-slack -o jsonpath='{.items[0].spec.automountServiceAccountToken}'` is `false` and `kubectl get role,rolebinding -l app.kubernetes.io/name=maku-slack` is empty.
  - **AC8:** Complete `plan_review` (`approve`/`revise`/`split`), `split_proposed` (`accept`/`decline`), `needs_author` (`answer`), `stop`, and `retry_deeper` via buttons and natural-language Tier-1 replies.
  - **AC9:** Confirm private repo blocked until all 3 locks (`privateCode.acknowledged`, `human.intake.plan.internal`, `allowPrivateRepos: true`) are set; with Lock 3 off, file a private-repository task from the web UI and confirm `my tasks`, App Home and the feed show it only as a restricted stub.
  - **AC10:** Confirm daily budget ledger ConfigMap charges both `github:<login>` and `system:slack-intake`.
  - **AC11:** Confirm User B cannot hijack User A's proposal or trigger writes in User A's thread; confirm starter with `MayStart` can stop/retry their own task.
  - **AC12:** Confirm legacy `human.slack*` loads with deprecation warning and `human.chat` replaces all 6 blocks cleanly; confirm the previous release's `maku-slack` still works against the new broker with the legacy blocks (the skew the window exists for).
- [ ] **Step 3: Open the removal follow-up** for the next minor: the legacy `human.slack*` blocks and `/api/slack/*` routes, the `slackapp` leftovers in `hack/names.sh`' allow-list, and the cleanup migration that re-copies `slack_links` and drops it.
