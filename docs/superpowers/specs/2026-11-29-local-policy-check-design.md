# Local pre-push policy check (`maku policy check` + `policy_check` MCP): design

**Date:** 2026-11-29 · **Status:** design, decided by the owner in a grilling session (Q1–Q10, 2026-11-29) · **Track:** v5 roadmap (`DevEx`) · **Builds on:** [merge policies trust and usability](2026-11-24-merge-policies-trust-and-usability-design.md) (MT1–MT4), [merge policy correctness signals](2026-11-26-merge-policy-correctness-signals-design.md) (CS1–CS8), and [default spec intake](2026-11-28-default-spec-design.md) · **Scope:** `internal/factory/diffcheck` (shared diff evaluator), `internal/factory/api` (`GET /v1/policy/rules`), `internal/runrequest` + `internal/humanapi` (`GET /api/policy/repositories/{owner}/{name}/rules`), `internal/redact` (line-level `gitleaks/v8` scanner), `internal/mcpwire`, `internal/maku` (`gitdiff.go`, `policycheck.go`, `localtools.go`), `internal/app/maku_policy.go`, `internal/maku/skill/maku-handoff/SKILL.md`, and `website/content/docs/status.md`. **Not here:** a GitHub Action, a second policy language (CEL/Rego/Kyverno), an LLM judge pass, running inside `maku-harness` pods, or implementing `hidden_unicode`/`test_weakened`/`sensitiveKinds` (see [Not in this spec](#not-in-this-spec)).

## Conclusion

Today, a developer or local coding agent only learns that a branch breaks a repository's `MergePolicy` bounds (`allowedFiles`, `protectedFiles`, `modifyOnly`, `maxPatchFiles`, `maxModifiedLines`, `diffShape`), touches a gate/steering/upkeep path, or introduces a leaked secret **after** pushing to GitHub and waiting on CI and the factory reconcile loop. `maku policy explain` inspects an existing pull request on GitHub, and `maku mcp` exposes handoff and room lifecycle tools only.

This design adds a fast, deterministic **local pre-push policy check** — `maku policy check` in the CLI and `policy_check` as an 8th default local tool in `maku mcp` — powered by the **exact same Go evaluators** that `maku-factory` runs in `maku/merge-gate`:

- **Zero code leaves the laptop.** `maku` fetches the repository's resolved policy rules and central guardrails from memory on the factory (`GET /api/policy/repositories/{owner}/{name}/rules`, zero GitHub API calls), then evaluates the local `git diff` 100% locally.
- **One policy engine, zero drift.** No new DSL, no external binaries, and no second rule copy. Extracting the pure diff evaluation into `internal/factory/diffcheck` lets `maku-factory`, `maku policy check`, and `policy_check` run the same code — and automatically pick up upcoming fixed-base checks (`hidden_unicode`, `test_weakened`, `sensitiveKinds`) the moment they land in that package.
- **Immediate everyday DevEx.** By default it previews the full pull request (`merge-base` to working tree, including untracked non-ignored files), scans added lines with `gitleaks/v8` (never echoing raw secret strings), exits `0` on ordinary human feature branches while failing `1` on leaked secrets (or `--require-policy` / `--strict`), and prints the same plain-English vocabulary as `maku policy explain` with an explicit *"Not checked locally"* list for CI, reviewer, and oracle checks.

```mermaid
flowchart LR
  subgraph laptop["Developer laptop (100% local code)"]
    WT["git diff<br/>merge-base → HEAD + staged +<br/>unstaged + untracked"]
    CLI["maku policy check<br/>(CLI / pre-push hook)"]
    MCP["maku mcp relay<br/>policy_check (8th default tool)"]
    EVAL["Shared Go diffcheck<br/>filefence · diffShape · gate/steering/upkeep paths<br/>+ gitleaks/v8 (added lines)"]
    WT --> CLI & MCP --> EVAL
  end

  subgraph cluster["Maku control plane (rules only, zero repo code sent)"]
    BRK["maku-broker<br/>GET /api/policy/repositories/{o}/{n}/rules"]
    FAC["maku-factory<br/>GET /v1/policy/rules (in-memory resolved config)"]
    BRK --> FAC
  end

  EVAL -- "OIDC bearer · repo read check" --> BRK
  BRK -- "schemaVersion + resolved rules + guardrails" --> EVAL
  EVAL --> OUT["Verdict · matched/failing policies<br/>hard safety findings · warnings<br/>Not checked locally (CI/reviewer/oracle)"]
```

## Why: what is missing today

| Gap today | User experience | What this adds |
|---|---|---|
| `maku policy explain owner/name#PR` requires a pushed PR | Developers and local agents learn about `file_protected`, `patch_too_large`, `class_mismatch`, or `gate_path` minutes later on GitHub | Sub-second feedback before `git push` or `gh pr create` |
| `maku mcp` only manages cluster handoffs and rooms | After `maku setup`, local coding agents working on local branches get zero guardrail feedback from Maku | `policy_check` runs locally in the relay using MCP workspace `roots`, making `maku setup` immediately useful on local work too |
| Resolved policy rules are not exposed over the API | `GET /api/policy/repositories/{owner}/{name}` triggers GitHub evidence reads and omits raw `config.Class` matchers; most v4 repos keep no policy rules in `.github/agent-factory.yaml` | Read-only in-memory `/rules` endpoint serving the exact resolved policies and central guardrails in <1 ms |
| Secret leaks are caught in CI or broker redaction | A leaked token hits git history and remote push before CI flags it | Added-line `gitleaks/v8` scan locally (reusing `internal/redact`'s dependency) catches leaks before `git add`/`git push` |

## Owner decisions (2026-11-29)

| Q | Topic | Decision | Rejected |
|---|---|---|---|
| **Q1** | Policy engine | **Maku's shared Go `MergePolicy` evaluator only** — zero new DSL, zero external binaries, 1:1 parity with `maku/merge-gate` | (a) Embedded CEL predicates on `MergePolicy` (new expression syntax to author/explain). (b) Kyverno/Conftest delegation (cannot evaluate `MergePolicy` shapes/caps, adds binary drift). (c) Optional LLM diff pass (slow, flaky, conflicts with CS1) |
| **Q2** | Evaluation location & rules source | **Fetch resolved rules from broker/factory (`GET .../rules`), evaluate `git diff` 100% locally in `maku`**; support offline `--offline-config`/`--manifests` | (a) Upload local diff to factory (ships uncommitted code/secrets over network). (b) Offline local files only (blind to cluster `MergePolicy` CRs and central `mergeGuardrails`) |
| **Q3** | Fixed-base checks scope | **Current gate diff rules + local `gitleaks/v8` scan on added lines**, sharing one evaluator seam so future tamper (`hidden_unicode`, `test_weakened`) and `sensitiveKinds` light up automatically when implemented | (a) Bundling `hidden_unicode`/`test_weakened`/`sensitiveKinds` into this spec (couples three specs). (b) Skipping local `gitleaks` (misses high-value pre-push leak prevention with an already-present dependency) |
| **Q4** | CLI verb | **`maku policy check`**, reclaiming the verb when legacy `--config <file> --repository <repo> <policy.yaml>` is not passed (legacy alias stays working until v5 removes it) | (a) Top-level `maku check` (ambiguous beside `doctor`, `preflight`, `repo check`). (b) `maku policy test` / `lint` (sounds like validating a policy YAML file) |
| **Q5** | Default git diff scope | **Full PR preview:** branch commits since `merge-base(origin/<defaultBranch>, HEAD)` + staged + unstaged + untracked non-ignored files, with `--staged`, `--committed`, `--base <ref>`, and `--no-untracked` overrides | (a) Tracked-only by default (misses brand-new files created by local coding agents before `git add`). (b) Committed-only by default (useless mid-edit before committing) |
| **Q6** | Exit-code contract | **`0`** clean / waits-for-maintainer; **`1`** hard safety defects (`gitleaks`, future tamper) OR `--require-policy <name>` unmet OR `--strict` warning hit; **`2`** operational/auth/config/skew error | (a) Exit `1` on any guard path (breaks legitimate maintainer edits to workflows, `AGENTS.md`, or `.github/agent-factory.yaml`). (b) Always exit `0` unless `--strict` (silently passes leaked secrets) |
| **Q7** | MCP & skill exposure | **`policy_check`** as the **8th default tool** in `maku mcp` (runs locally inside the relay, never echoes raw secrets) + one-line row in `internal/maku/skill/maku-handoff/SKILL.md` | (a) Behind `--advanced` only (invisible to most `maku setup` users). (b) CLI-only in v1 (loses automatic local-agent discovery and typed schemas) |
| **Q8** | Unreachable / unserved repo | **Fail closed (exit `2`)** with a concrete fix line; explicit `--offline` (local `gitleaks` only) or `--offline-config`/`--manifests` (offline policy eval) | Silent degradation to `gitleaks`-only (masks expired login or dropped VPN in hooks) |
| **Q9** | Website roadmap | New row under **`Agent Factory v5: proven in the field` (`#v5`)** in `website/content/docs/status.md` | Deferring to `#later` fast-follows or marking `#in-progress` before planning |
| **Q10** | GitHub Action | **Not in this spec** — online Actions clash with Maku's private-broker posture, and offline Actions mostly duplicate `gitleaks-action` today; revisit an offline Action once `sensitiveKinds` + tamper checks ship | (a) Online Action talking to broker (forces public broker exposure + Actions machine auth). (b) Shipping a Marketplace Action before standalone tamper/`sensitiveKinds` rules exist |

## Architecture & contracts

### 1. Shared diff evaluator (`internal/factory/diffcheck`)

Pure Go package with zero network or git subprocess calls, imported by both `internal/factory/reconciler` (`gate.go`) and `internal/maku`:

- **Input (`diffcheck.Diff`):**
  - `Files []forge.FileStat` (path, previous path on rename, status: `added | modified | removed | renamed`, additions, deletions, binary/mode-change/submodule flags)
  - `Base map[string][]byte`, `Head map[string][]byte` (bounded file contents for mechanical `diffShape` checks)
  - `AddedLines []AddedLine` (`Path`, 1-based `Line`, `Text` — used for `gitleaks/v8` and future `hidden_unicode`/`test_weakened` checks)
  - `Truncated bool` (true if diff exceeded file/byte caps — fails closed)
- **Rules (`diffcheck.RuleSet`):**
  - `SchemaVersion int` (starts at `1`)
  - `RequiredCapabilities []string` (closed list of check identifiers the server expects the evaluator to understand, e.g. `filefence`, `links-only`, `semver-patch`, `semver-minor`, `added-entry`, `gate-paths`, `steering-paths`, `upkeep-paths`, plus future `hidden-unicode`, `test-weakened`, `sensitive-kinds`)
  - `Repository`, `DefaultBranch`
  - `GatePaths []string`, `SteeringPaths []string`, `UpkeepPaths []string` (compiled patterns derived from the repository's resolved config, holdout/proof workflows, and bound routine skills)
  - `Policies []PolicyRule`: `Name`, `Mode` (`live | shadow`), `Class` (`config.Class` diff fields), `Sentence` (`meaning.Sentence`), `Paused bool`, `DailyCapReached bool`, `RemoteRequirements []string` (human-readable list of checks only GitHub/factory can verify: required CI checks, `holdoutChecks`, `reviewer`, `oracle`, `releaseAgeCheck`, `contract`)
- **Evaluation order (mirrors `gate.go`):**
  1. **Capability check:** if `SchemaVersion > SupportedSchemaVersion` or any entry in `RequiredCapabilities` is unknown to this binary, return `ErrUnsupportedRules` (CLI exits `2`: *"factory requires check `<name>` — upgrade `maku`"*). Never silently skip an unknown check.
  2. **Hard safety checks (`SafetyFindings`):** run `gitleaks/v8` on `AddedLines` (reusing `internal/redact`'s detector config: `zerolog.Nop()`, `IgnoreGitleaksAllow: true`). Each finding records `Kind: "secret"`, `RuleID`, `Path`, `Line` — **never the raw secret or line text**. Future fixed-base tamper checks (`hidden_unicode`, `test_weakened`) plug into this same slice.
  3. **Path guard warnings (`Warnings`):** check `Files` against `GatePaths` (`gate_path`), `SteeringPaths` (`steering_path`), `UpkeepPaths` (`upkeep_path`), and each active policy's `ProtectedFiles` (`file_protected`) / `RequiresApproval` (`approval_required`). Future `sensitiveKinds` plugs in here.
  4. **Per-policy diff evaluation (`Policies`):** for each non-adopted policy (and optionally adopted policies if `--all-policies`), run `filefence` (`AllowedFiles`, `ProtectedFiles`, `ModifyOnly`, `MaxPatchFiles`, `MaxModifiedLines`) and `diffShape` (`mdlinks.LinksOnly`, `semverdiff.Patch`, `semverdiff.Minor`, `entrydiff.Added`) — the exact functions `reconciler/gate.go` calls.
     - Each policy result reports: `HoldsDiff bool`, `Mode`, `Reason` (empty when diff holds, else the gate's exact reason + measured values, e.g. `patch_too_large: 131 of 100 lines`), `Signal` (`links-only`, `semver-patch`, `contract`, `none`), and `NotCheckedLocally []string`.
     - Truncated, binary, submodule, or mode-change diffs fail closed for shape checks, matching [2026-11-24](2026-11-24-merge-policies-trust-and-usability-design.md#1-gate-safety-and-correctness).

### 2. Broker & factory read-only rules endpoint

| Hop | Route | Auth | Data source |
|---|---|---|---|
| Factory | `GET /v1/policy/rules?repository=owner/name` | Human token + GitHub read access on `owner/name` (same guard as `GET /v1/policy/evidence`; sponsored principals refused `403`) | In-memory `cfg.RepositoryFor(repo)` + central `mergeGuardrails` + current breaker pause state (zero GitHub API calls) |
| Broker | `GET /api/policy/repositories/{owner}/{name}/rules` | `policyCaller` (`human_only`, active GitHub link, repo read check) | Proxies to factory via `runrequest.Factory.PolicyRules` |

- **No GitHub API calls on the hot path:** unlike `GET /v1/policy/evidence`, `/rules` never triggers PR searches or evidence refreshes. It answers directly from the factory's currently served config snapshot.
- **No source code crosses the wire:** the request sends only `owner/name`; the response returns only `diffcheck.RuleSet` JSON (bounded under 128 KiB).
- **Route gating:** served whenever the factory serves policy routes (`s.Policy != nil`), independent of whether `promotion` UI actions are enabled, so read-only Tier-1 Pilots work out of the box.

### 3. Local git diff collector (`internal/maku/gitdiff.go`)

Reads changes strictly from the local checkout via `git` (never mutating index, worktree, or refs):

| Mode | Flags | What it collects |
|---|---|---|
| **Default (PR preview)** | *(none)* | `merge-base(origin/<defaultBranch>, HEAD)` → working tree (committed branch edits + staged + unstaged) **plus** untracked non-ignored files (`git ls-files --others --exclude-standard`) |
| **Staged only** | `--staged` | `HEAD` → index (ideal for `pre-commit` hooks) |
| **Committed only** | `--committed` | `merge-base(origin/<defaultBranch>, HEAD)` → `HEAD` (exact `git push` preview) |
| **Custom base** | `--base <ref>` | Overrides `origin/<defaultBranch>` (fallback to local `<defaultBranch>` if `origin/<defaultBranch>` ref is missing; fail with exit `2` and hint if neither exists) |
| **Exclude untracked** | `--no-untracked` | Omits untracked files from default mode |

- **Bounds (matching `forge` limits):** cap at 300 changed files and 1 MiB per file content read for shape/secret scanning; exceeding a cap sets `Truncated: true` and prints the exact bound hit rather than OOMing on a generated tarball. Binary files are detected via `git diff --numstat` (`-\t-`) / NUL-byte sniff and skipped by `gitleaks`, while still reported to `filefence` and refused by text-only `diffShape` rules.
- **Untracked files:** tagged `(untracked)` in human output and `"untracked": true` in JSON so stray local scratch files are immediately obvious.

### 4. CLI contract (`maku policy check`)

```text
maku policy check [--repo owner/name] [--base REF] [--staged | --committed]
                  [--no-untracked] [--require-policy NAME] [--strict]
                  [--offline | --offline-config FILE [--manifests FILE...]] [--json]
```

- **Legacy disambiguation (Q4):** in `internal/app/maku_policy.go`, if `--config` is passed **with** a positional `<policy.yaml>` file, route to the deprecated `maku config migrate check` path (preserving existing callers until v5 drops the alias). Otherwise run the local diff check.
- **Default repository detection:** auto-detects `owner/name` from the current git checkout's `origin` remote via `originRepository` (`internal/maku/workspacerepo.go`), overridable via `--repo`.
- **Sample output:**
  ```text
  Repository: Smana/maku (base: origin/main, 3 files: 2 tracked, 1 untracked, +42 -11)

  Safety checks:
    PASS  secrets (gitleaks): 0 findings

  Guard notices:
    WARN  .github/workflows/ci.yaml touches a gate path (waits for a maintainer)

  Merge policies (diff rules only):
    docs-links   live    does not hold: .github/workflows/ci.yaml is not Markdown (class_mismatch)
    docs         shadow  does not hold: 3 files, .github/workflows/ci.yaml not allowed (file_not_allowed)

  Result: waits for a maintainer (normal for application or gate-path changes).
  Not checked locally: required CI checks, holdout checks, reviewer verdict, daily caps.
  ```
- **When a secret is found (never echoing the secret value):**
  ```text
  Safety checks:
    FAIL  secrets (gitleaks): 1 finding
          internal/app/foo.go:48 (untracked)  rule=generic-api-key  [secret redacted]
  ```
- **Exit codes (Q6, Q8):**
  - `0` — No hard safety defects (whether a policy holds or the change waits for a maintainer), and `--require-policy` / `--strict` (if given) are satisfied.
  - `1` — One or more hard safety defects (`gitleaks` finding, future tamper check), OR `--require-policy <name>` did not hold on the diff, OR `--strict` was set and a guard warning (`gate_path`, `steering_path`, `upkeep_path`, `file_protected`, `approval_required`) fired.
  - `2` — Operational, auth, config, or skew error: not a git checkout, broker unreachable or logged out (without `--offline`/`--offline-config`), repository not served by the factory, unknown server check capability (`upgrade maku`), or unreadable/truncated diff. Always prints one actionable fix line (`maku login`, `maku policy check --offline`, etc.).

### 5. MCP tool (`policy_check`) & `maku-handoff` skill

- **Wire name (`internal/mcpwire`):** `PolicyCheck = "policy_check"`.
- **Visibility (Q7):** added to `sixTools` (default tool list in `internal/maku/localtools.go`, bringing default tools from 7 to 8).
- **Local execution:** served entirely inside the `maku mcp` relay (like `room_checkout`):
  - Resolves workspace directory from optional `path` arg (constrained to a declared MCP `root`, failing closed if outside roots) or the first MCP `root` whose `origin` is a GitHub repository.
  - Fetches `/api/policy/repositories/{owner}/{name}/rules` with the relay's bearer token (or runs `--offline` when `offline: true`).
  - Input schema: `{ "path"?, "base"?, "staged"?, "committed"?, "noUntracked"?, "requirePolicy"?, "offline"? }` (`additionalProperties: false`).
  - Output: plain-text summary (same renderer as CLI) plus typed `structuredContent` (`verdict`, `exitCode`, `files`, `safetyFindings`, `warnings`, `policies`, `notCheckedLocally`).
  - **Secret hygiene:** `safetyFindings` contains only `path`, `line`, `ruleId`, `untracked` — raw secret bytes never enter `text`, `structuredContent`, or debug logs.
- **Skill update (`internal/maku/skill/maku-handoff/SKILL.md`):** add one table row:
  `| check my local diff against merge policies and secrets before pushing | policy_check |`

## Security & privacy invariants

1. **Zero local code exfiltration:** uncommitted diffs, working-tree file contents, and untracked files stay strictly on the developer's machine. Only `owner/name` travels to the broker/factory.
2. **Zero secret echo:** `gitleaks/v8` runs with `zerolog.Nop()` and `IgnoreGitleaksAllow: true` (matching `internal/redact`), and both CLI and MCP outputs omit raw matched values and surrounding line contents.
3. **Fail closed on skew and reachability:** an unknown `schemaVersion` or `requiredCapabilities` entry, an unreachable broker, an expired login, or an unserved repository exits `2` (or MCP tool error) rather than silently reporting pass.
4. **No privilege or network-boundary widening:** `/rules` uses the existing `policyCaller` read-only human check (no new RBAC, no public ingress, no sandbox access).
5. **MCP root containment:** `policy_check` refuses any `path` argument outside the client's declared MCP `roots`, preventing a prompt-injected agent from scanning arbitrary directories on the laptop.

## Testing strategy

- **Parity tests (`internal/factory/diffcheck`):** table-driven tests running the exact fixtures from `reconciler/gate_test.go` through both `diffcheck.Evaluate` and `reconciler`'s merge gate to prove zero divergence on `filefence`, `links-only`, `semver-patch`, `semver-minor`, `added-entry`, and guard paths.
- **Secret-scan & non-echo tests:** planted synthetic tokens (AWS key, GitHub PAT, generic API key) in staged, unstaged, and untracked files — assert exit `1`, exact file/line/`ruleID`, and assert the raw token string appears **nowhere** in stdout, stderr, JSON, or MCP output.
- **Git diff collector tests (`internal/maku/gitdiff_test.go`):** real `git init` repos in `t.TempDir()` covering default PR preview, `--staged`, `--committed`, `--base`, `--no-untracked`, renames, deletions, binary files, `.gitignore` filtering, and truncation caps.
- **API & auth tests (`internal/factory/api`, `internal/humanapi`):** `/rules` enforces human-only + GitHub read access, refuses sponsored principals (`403`), returns `404` for unserved repos, makes zero GitHub API calls, and tests fail-closed skew handling when `schemaVersion` or `requiredCapabilities` includes an unknown check.
- **MCP relay tests (`internal/maku/mcp_test.go`):** verifies `policy_check` appears in default `tools/list`, respects MCP `roots` containment, and preserves legacy `maku policy check --config ... <file>` dispatch in `internal/app/maku_policy_test.go`.

## Not in this spec

- **GitHub Action (Q10):** an online Action would require exposing Maku's private broker and adding Actions machine auth, while an offline Action mostly duplicates `gitleaks-action` today. Revisit an offline Action only after `sensitiveKinds` and tamper checks ship and give it standalone value.
- **New policy languages (CEL, OPA/Rego, Kyverno CLI) (Q1):** `MergePolicy` stays declarative YAML evaluated by Maku's shared Go packages; repo-specific manifest/code linters stay in CI / `holdoutChecks`.
- **AI / LLM pre-push review pass (Q1):** deterministic checks only; LLM review stays isolated in the sandboxed `reviewer` role.
- **Implementing `hidden_unicode`, `test_weakened`, or `sensitiveKinds` (Q3):** tracked under the [2026-11-24](2026-11-24-merge-policies-trust-and-usability-design.md#2-criteria-proofs-and-tamper-checks-mt2) and [2026-11-26](2026-11-26-merge-policy-correctness-signals-design.md#cs5-sensitive-kinds) specs; they plug directly into `internal/factory/diffcheck` when implemented.
- **Running inside `maku-harness` pods:** sandboxes remain untrusted and have no broker policy API access; this feature targets developer laptops and local coding agents.
