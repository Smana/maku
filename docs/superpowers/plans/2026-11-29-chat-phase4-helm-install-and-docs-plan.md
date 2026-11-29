# First-Class Chat Phase 4 — Helm Consolidation, `maku install`, Reader Docs & Live Proof

> **For agentic workers:** Depends on Phases 1–3 merged. Follow TDD strictly for chart render assertions (`tests/render.sh`) and `internal/install` tests. Run `task check` before every commit.

**Goal:** Deliver the one-toggle Helm & `maku install` operator experience for Slack v5 (Socket Mode default with zero public ingress, zero Kubernetes API access in `maku-slack`, `signing-secret` exclusively in `maku-broker` under Events API, consolidated `human.chat` broker config, and umbrella `global` wiring), update Maku's reader docs and architecture map, and verify all acceptance criteria AC1–AC12.

**Architecture:**
- `charts/maku-slack`: `transport: socket` default, `automountServiceAccountToken: false`, delete `templates/rbac.yaml`, ConfigMap `factory-slack-threads`, and apiserver egress; add Slack WSS egress (`wss-primary.slack.com`, `wss-backup.slack.com`); negative assertions in `tests/render.sh` proving zero `signing-secret`, zero RBAC, zero apiserver egress.
- `charts/maku`: render consolidated `human.chat` config, mount `signing-secret` in `maku-broker` ONLY when `transport: events`, surface `chat_unsigned_deputy` banner warning when `socket` + `allowUnsignedDecisions: true`.
- `charts/agent-factory`: single-source `slack.enabled` + `slack.teamID` + `slack.transport` in `_seams.tpl` / `_helpers.tpl`, omit `expose.slack` in Socket Mode, add internal classifier route option in `gateway-catalog.yaml`.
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
- **English conventional commits, no trailers; never override `HOME`.**

---

### Task 1: Harden `charts/maku-slack` (Socket Mode Default, Zero K8s Access, Zero Signing Secret)

**Files:**
- Modify: `charts/maku-slack/values.yaml` (`transport: socket` default, `appTokenSecret`, `botTokenSecret`, `dmFeedChannel`, optional `channels`, remove `signingSecret`, remove `threadsConfigMap`, remove `rbac`)
- Delete: `charts/maku-slack/templates/rbac.yaml` (and any `factory-slack-threads` ConfigMap template)
- Modify: `charts/maku-slack/templates/deployment.yaml` (`automountServiceAccountToken: false`, mount `app-token` when `transport == "socket"`, never mount `signing-secret`, conditional ingress/events port only when `transport == "events"`)
- Modify: `charts/maku-slack/templates/configmap.yaml` (render `internal/chat/slack` config)
- Modify: `charts/maku-slack/templates/networkpolicy.yaml` / `ciliumnetworkpolicy.yaml` (drop apiserver egress; allow Slack Web API + Socket Mode WSS FQDN/443 + in-cluster `maku-broker`; omit ingress rule from gateway/ingress controller when `transport == "socket"`)
- Modify: `charts/maku-slack/tests/render.sh` (add negative security assertions + validation tests for both `socket` and `events` modes)

- [ ] **Step 1: Add failing assertions to `charts/maku-slack/tests/render.sh`**
  - Socket Mode (default): renders `automountServiceAccountToken: false`, `transport: socket`, mounts `app-token` + `bot-token`, renders **zero** `Role`/`RoleBinding`/`ConfigMap` named `factory-slack-threads`, **zero** `signing-secret`, **zero** apiserver egress, and **zero** public ingress service/port.
  - Events API mode (`transport=events`): renders `/slack/events` port & ingress policy, STILL renders **zero** `signing-secret` and **zero** K8s RBAC/apiserver egress.
  - Passing legacy/invalid `signingSecret` fails template validation with clear `fail` message pointing to `maku-broker`.
- [ ] **Step 2: Run chart tests to confirm failure**
  Run: `bash charts/maku-slack/tests/render.sh`
- [ ] **Step 3: Update `charts/maku-slack` templates and values**
- [ ] **Step 4: Run chart checks**
  Run: `helm lint --strict charts/maku-slack && bash charts/maku-slack/tests/render.sh`
- [ ] **Step 5: Commit**
  `feat(charts/maku-slack): default to Socket Mode and remove K8s RBAC and signing-secret`

---

### Task 2: Update `charts/maku` (`human.chat` Broker Config & Broker-Only `signing-secret`)

**Files:**
- Modify: `charts/maku/values.yaml` (add `broker.chat` consolidating `broker.slack*`, with `providers.slack.{enabled,principal,workspaceID,transport,signingSecret,allowPrivateRepos,allowUnsignedDecisions}` and `intents.{url,internalURL,...}`)
- Modify: `charts/maku/templates/_helpers.tpl` and broker configmap / deployment templates (render `human.chat`, mount `signing-secret` volume in `maku-broker` ONLY when `transport == "events"`, keep legacy `broker.slack*` working with chart NOTES warning for one release, include `chat_unsigned_deputy` in banner checks)
- Modify: `charts/maku/tests/render.sh` (validate rendered broker config via `maku-broker` strict loader for Socket Mode, Events API Mode, `allowUnsignedDecisions: true`, and legacy `broker.slack*` deprecation path)

- [ ] **Step 1: Add failing render assertions to `charts/maku/tests/render.sh`**
  - Socket Mode: broker config passes strict `config.Load`, has `human.chat.providers.slack.transport == "socket"`, does **not** mount `signing-secret`.
  - Events API mode: broker mounts `signing-secret` and sets `human.chat.providers.slack.signingSecretFile`, passes strict `config.Load`.
  - Socket Mode + `allowUnsignedDecisions: true`: broker config passes strict `config.Load` and surfaces `chat_unsigned_deputy`.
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
- Modify: `charts/agent-factory/templates/_seams.tpl` & `_helpers.tpl` (derive `maku-slack`, `maku`, and `maku-factory` sponsored principal/webhook/URL seams from one source)
- Modify: `charts/agent-factory/templates/expose.yaml` (omit `expose.slack` HTTPRoute/Ingress when `slack.transport == "socket"`)
- Modify: `charts/agent-factory/templates/externalsecrets.yaml` / `secrets.yaml` (wire `app-token` to `maku-slack` in Socket Mode, `signing-secret` to `maku-broker` only in Events API mode)
- Modify: `charts/agent-factory/templates/gateway-catalog.yaml` (optional internal classifier route for private-repo Tier-1)
- Modify: `charts/agent-factory/templates/monitoring-rules.yaml` (add alerts for `maku_rooms_chat_socket_state == 0` for 5m and elevated `maku_rooms_chat_proof_total{result=~"invalid_sig|replay|text_hash_mismatch|downgrade_refused"}`)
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
- Modify: `AGENTS.md` (update Package map entries for `internal/chat`, `internal/chat/slack`, and `cmd/maku-slack`)

- [ ] **Step 1: Update the four docs files and `AGENTS.md`**
  - Verify vocabulary: use `workflow` (never `"harness profile"`, `"capability profile"`, `"egress profile"`, or `"trio"`).
  - Verify every metric name uses `maku_*` in reader docs.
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
  - **AC3:** Replay captured Events API Confirm payload against broker → confirm `409 replay_detected`; tamper with text after signing → confirm `400 text_hash_mismatch`.
  - **AC4:** In Socket Mode, trigger `forge.push` → confirm read-only Room UI link (no buttons); enable `allowUnsignedDecisions: true` → confirm `chat_unsigned_deputy` banner in Web UI.
  - **AC5:** Confirm `steer: <note>` queues for next run (triggers four-eyes) and `amend: <note>` quotes in next brief + comments on GitHub issue without interrupting any active turn.
  - **AC6:** Test DM `inbox`, `my tasks`, `help`, App Home tab, and optional `dmFeedChannel` (confirm zero DM prompt text in feed channel).
  - **AC7:** Verify `kubectl get pod -l app.kubernetes.io/name=maku-slack -o jsonpath='{.items[0].spec.automountServiceAccountToken}'` is `false` and `kubectl get role,rolebinding -l app.kubernetes.io/name=maku-slack` is empty.
  - **AC8:** Complete `plan_review` (`approve`/`revise`/`split`), `split_proposed` (`accept`/`decline`), `needs_author` (`answer`), `stop`, and `retry_deeper` via buttons and natural-language Tier-1 replies.
  - **AC9:** Confirm private repo blocked until all 3 locks (`privateCode.acknowledged`, `human.intake.plan.internal`, `allowPrivateRepos: true`) are set.
  - **AC10:** Confirm daily budget ledger ConfigMap charges both `github:<login>` and `system:slack-intake`.
  - **AC11:** Confirm User B cannot hijack User A's proposal or trigger writes in User A's thread; confirm starter with `MayStart` can stop/retry their own task.
  - **AC12:** Confirm legacy `human.slack*` loads with deprecation warning and `human.chat` replaces all 6 blocks cleanly.
