# Local pre-push policy check (`maku policy check` + `policy_check` MCP): implementation plan

**Spec:** [`docs/superpowers/specs/2026-11-29-local-policy-check-design.md`](../specs/2026-11-29-local-policy-check-design.md)
(Decisions Q1–Q10).

**Goal:** Ship `maku policy check` (CLI) and `policy_check` (8th default tool in `maku mcp`) backed by
Maku's shared Go `MergePolicy` evaluator, a read-only in-memory `/rules` endpoint on factory/broker,
full PR-preview local `git diff` collection (commits + staged + unstaged + untracked non-ignored files),
and added-line `gitleaks/v8` secret scanning — 100% locally with zero uncommitted code leaving the laptop.

**Architecture summary:**
- **Single evaluator (`internal/factory/diffcheck`):** pure Go, zero I/O, imported by both
  `internal/factory/reconciler` and `internal/maku`. Evaluates `filefence`, `diffShape` (`links-only`,
  `semver-patch`, `semver-minor`, `added-entry`), `gatePaths`, `steeringPaths`, `upkeepPaths`,
  `requiresApproval`, and line-level `gitleaks/v8` (reusing `internal/redact`), with a versioned
  capability check (`SchemaVersion`, `RequiredCapabilities`) that fails closed on unknown checks.
- **Rules transport:** `GET /v1/policy/rules?repository=owner/name` on `maku-factory` (proxied at
  `GET /api/policy/repositories/{owner}/{name}/rules` on `maku-broker`) reads the resolved repository
  config from memory with zero GitHub API calls and reuses `policyReader`/`policyCaller` auth.
- **CLI & MCP:** `maku policy check` reclaims the verb when legacy `--config ... <policy.yaml>` is not
  passed; `policy_check` runs locally in the `maku mcp` relay within declared MCP `roots`, never echoes
  raw secret values, and exits `0`/`1`/`2` per Q6 and Q8.

---

## Task 1: Shared diff evaluator (`internal/factory/diffcheck`) and line-level secret scanner

**Files:**
- Modify: `internal/redact/redact.go`, `internal/redact/redact_test.go`
- Create: `internal/factory/diffcheck/diffcheck.go`, `internal/factory/diffcheck/diffcheck_test.go`
- Create: `internal/factory/diffcheck/rules.go`, `internal/factory/diffcheck/rules_test.go`
- Modify: `internal/factory/reconciler/gate.go`, `internal/factory/reconciler/gate_test.go`

**Steps:**
1. Write failing tests in `internal/redact/redact_test.go`:
   - `Redactor.ScanLine(line string) []string` returns sorted unique `RuleID`s for synthetic AWS,
     GitHub PAT, and generic API tokens, returns nil on clean lines, honors `IgnoreGitleaksAllow: true`,
     and never returns raw secret text.
2. Add `ScanLine` on `*redact.Redactor` (reusing the existing `det *detect.Detector` initialized with
   `zerolog.Nop()` and `IgnoreGitleaksAllow = true`).
3. Write failing tests in `internal/factory/diffcheck/rules_test.go` and `diffcheck_test.go`:
   - `BuildRuleSet(cfg, repoName, pausedByClass, cappedByClass)` builds `RuleSet{SchemaVersion: 1, ...}`
     with `GatePaths`, `SteeringPaths`, `UpkeepPaths`, non-adopted policies (and adopted policies tagged),
     `meaning.Sentence`, and `RemoteRequirements` (CI, holdouts, reviewer, oracle, releaseAge, contract).
   - `Evaluate(rules, diff, scanner)`:
     - Returns `ErrUnsupportedRules` when `SchemaVersion > SupportedSchemaVersion` or
       `RequiredCapabilities` contains an unknown check name.
     - Reports `SafetyFindings` (`kind=secret`, `path`, `line`, `ruleId`, `untracked`) from `AddedLines`,
       never storing raw line or secret text.
     - Reports `Warnings` for `gate_path`, `steering_path`, `upkeep_path`, `file_protected`, and
       `approval_required`.
     - Matches `reconciler`'s `gate.go` verdicts on `filefence`, `links-only`, `semver-patch`,
       `semver-minor`, and `added-entry`, failing closed on binary, submodule, mode-change, or
       `Truncated: true` diffs.
     - Supports `OfflineSecretsOnly(diff, scanner)` for `--offline` mode.
4. Implement `internal/factory/diffcheck` (`rules.go`, `diffcheck.go`) reusing `filefence`, `mdlinks`,
   `semverdiff`, `entrydiff`, `meaning`, `steering`, and `upkeep` path matchers; wire shared helper
   calls in `internal/factory/reconciler/gate.go` with a parity table test in `gate_test.go`.
5. Verify: `go test -race -count=1 ./internal/redact/... ./internal/factory/diffcheck/... ./internal/factory/reconciler/...`

---

## Task 2: Read-only `/rules` API on factory and broker

**Files:**
- Modify: `internal/factory/api/server.go`, `internal/factory/api/evidence.go`, `internal/factory/api/policies_test.go`
- Modify: `internal/runrequest/policy.go`, `internal/runrequest/policy_test.go` (or existing runrequest test file)
- Modify: `internal/humanapi/policy.go`, `internal/humanapi/policy_test.go`
- Modify: `internal/maku/policy.go`, `internal/maku/policy_test.go`

**Steps:**
1. Write failing tests in `internal/factory/api/policies_test.go`:
   - `GET /v1/policy/rules?repository=owner/name` returns `200` with `diffcheck.RuleSet` for a human
     caller with GitHub read access, making **zero** GitHub PR/evidence calls.
   - Returns `400` on missing `repository`, `401` unauthenticated, `403` for sponsored/internal
     principals (`human_only`), `404` for unknown or unreadable repositories (never leaking existence).
   - Works when policy reading is configured even if promotion UI mutations are off.
2. Register `GET /v1/policy/rules` in `internal/factory/api/server.go` and implement `policyRules` in
   `internal/factory/api/evidence.go` calling `diffcheck.BuildRuleSet` from `s.Cfg.Current()`.
3. Add `PolicyRules(ctx, accessToken, repository) (diffcheck.RuleSet, error)` in
   `internal/runrequest/policy.go` and extend `humanapi.PolicyGateway` + route
   `GET /api/policy/repositories/{owner}/{name}/rules` in `internal/humanapi/policy.go` behind
   `policyCaller`. Add tests in `internal/humanapi/policy_test.go`.
4. Add `Client.PolicyRules(ctx, repository) (diffcheck.RuleSet, error)` in `internal/maku/policy.go`
   with unit tests in `internal/maku/policy_test.go`.
5. Verify: `go test -race -count=1 ./internal/factory/api/... ./internal/runrequest/... ./internal/humanapi/... ./internal/maku/...`

---

## Task 3: Local git diff collector (`internal/maku/gitdiff.go`)

**Files:**
- Create: `internal/maku/gitdiff.go`, `internal/maku/gitdiff_test.go`

**Steps:**
1. Write failing tests in `internal/maku/gitdiff_test.go` using real `git init` repos in `t.TempDir()`:
   - Default mode captures commits since `merge-base(origin/<defaultBranch>, HEAD)` + staged + unstaged
     changes + untracked non-ignored files (`Untracked: true`), skipping `.gitignore`d files.
   - `--staged` inspects `HEAD` → index only; `--committed` inspects `merge-base` → `HEAD` only;
     `--base <ref>` overrides the base ref; `--no-untracked` omits untracked files.
   - Handles renames (`Previous` path populated), deletions, binary files (flagged binary, skipped by
     `AddedLines`), mode changes, and falls back to local `<defaultBranch>` when `origin/<defaultBranch>`
     is absent (returning a clear error when neither exists).
   - Enforces bounds (300 files, 1 MiB per file content read) by setting `Truncated: true` without
     reading unbounded bytes.
2. Implement `CollectDiff(ctx, dir, opts) (diffcheck.Diff, error)` using read-only `git` commands
   (`rev-parse`, `merge-base`, `diff --numstat`, `diff --unified=0`, `ls-files --others --exclude-standard`,
   `show <base>:<path>`). Never mutates git index, refs, or working tree.
3. Verify: `go test -race -count=1 ./internal/maku/... -run TestCollectDiff`

---

## Task 4: `maku policy check` CLI command and renderer

**Files:**
- Create: `internal/maku/policycheck.go`, `internal/maku/policycheck_test.go`
- Modify: `internal/app/maku_policy.go`, `internal/app/maku_policy_online.go`, `internal/app/maku.go`
- Modify: `internal/app/maku_policy_online_test.go`, `internal/app/maku_policy_sim_test.go`

**Steps:**
1. Write failing tests in `internal/maku/policycheck_test.go` and `internal/app/maku_policy_online_test.go`:
   - Clean diff matching live/shadow policy or ordinary unmatched application code exits `0`, prints
     plain-English policy lines (`meaning.Sentence`, exact file/line counts) and `"Not checked locally"`.
   - Synthetic secret in staged, unstaged, or untracked file exits `1`, reports `file:line` and `ruleID`,
     and **never** prints the raw secret string in text or `--json` output.
   - `--require-policy <name>` exits `1` when that policy does not hold; `--strict` exits `1` when
     a guard warning (`gate_path`, `steering_path`, `upkeep_path`, `file_protected`, `approval_required`)
     fires.
   - Unreachable broker, missing login, unserved repo, or `ErrUnsupportedRules` exits `2` with an
     actionable fix line (`maku login`, `maku policy check --offline`, `upgrade maku`).
   - `--offline` runs local `gitleaks` only; `--offline-config` + `--manifests` evaluates policies
     offline via `loadServed`.
   - Legacy `maku policy check --config <file> --repository <repo> <policy.yaml>` still routes to the
     deprecated `config migrate check` path unchanged.
2. Implement `CheckLocal` and text/JSON renderers in `internal/maku/policycheck.go` and wire
   `maku policy check` dispatch + flags + `makuUsage` help text in `internal/app/maku_policy.go`,
   `internal/app/maku_policy_online.go`, and `internal/app/maku.go`.
3. Verify: `go test -race -count=1 ./internal/maku/... ./internal/app/...`

---

## Task 5: `policy_check` default MCP tool and `maku-handoff` skill update

**Files:**
- Modify: `internal/mcpwire/mcpwire.go`
- Modify: `internal/maku/localtools.go`, `internal/maku/mcp_test.go`, `internal/maku/toollist_test.go`
- Modify: `internal/maku/skill/maku-handoff/SKILL.md`, `internal/maku/skill/skill_test.go`
- Modify: `website/content/docs/use/cli.md`, `website/content/docs/use/merge-policies.md`,
  `website/content/docs/guide/cheat-sheet.md`

**Steps:**
1. Write failing tests in `internal/maku/toollist_test.go` and `internal/maku/mcp_test.go`:
   - `policy_check` appears in default `tools/list` (8th default tool, no `--advanced` required).
   - `tools/call` for `policy_check` runs locally against the MCP `root` repo, fetches `/rules` via
     the relay's bearer token, returns both `text` and `structuredContent`, and never echoes raw
     secrets.
   - A `path` argument outside the client's declared MCP `roots` is refused fail-closed.
   - `offline: true` runs `gitleaks`-only without calling the broker.
2. Add `PolicyCheck = "policy_check"` to `internal/mcpwire/mcpwire.go`, register `policyCheckEntry`
   and handler in `internal/maku/localtools.go`, and add `mcpwire.PolicyCheck` to `sixTools`.
3. Update `internal/maku/skill/maku-handoff/SKILL.md` (one table row for `policy_check`, update
   heading/count tests in `skill_test.go`) and document `maku policy check` in CLI, merge-policies,
   and cheat-sheet docs.
4. Verify:
   - `go test -race -count=1 ./internal/mcpwire/... ./internal/maku/... ./internal/app/...`
   - `task check`
