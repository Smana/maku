# External capabilities (v1), phase 1: Policy, simplified config, and repository opt-in

> **For agentic workers:** Implement task-by-task using TDD. Each commit requires `task check` exit 0.

**Goal:** Resolve one verified human request to a bounded read-only cloud operation or a closed refusal code without contacting a cloud service, using simple defaults and clean repository opt-in checks.

**Architecture:** `internal/capwire` holds shared wire types and schema checks. `internal/factory/config` owns the platform catalog (`capabilityTargets` and `capabilities`) with safe operation defaults. `internal/factory/fence`, `mergepolicy`, and `repofiles` validate `.github/agent-factory.yaml` opt-ins. `internal/factory/forge` verifies review provenance on the commit that changed `capabilities:`. `internal/factory/capability` resolves eligibility against live task facts without gating on merge-policy `taskClass`.

**Tech Stack:** Go 1.27.5, stdlib `testing`, `sigs.k8s.io/yaml`, `go.yaml.in/yaml/v3`, GitHub App, JSON Schema, Helm.

**Spec:** [External capabilities](../specs/2026-12-21-external-capabilities-design.md), D1, D3, D4, D10, D11, D12. [Phase 2](2026-12-21-external-capabilities-phase2-grants-plan.md) persists these decisions.

## Global Constraints

- Follow [AGENTS.md](../../../AGENTS.md). Start Go files with `// SPDX-License-Identifier: Apache-2.0`. Use `ctx context.Context` first for I/O and `%w` for wrapped errors.
- Use `go test -race -count=1`, hand-written fakes, and `task lint`.
- Missing grants, unknown combinations, and unverifiable inputs fail closed. Do not add cloud SDKs, grant coding runs network access, or alter merge authority.
- Existing repositories with no `capabilities:` key continue working unchanged.

## Review Focus

1. Duplicate YAML keys or wrong casing cannot shadow a stricter setting (Task 1).
2. `mergepolicy` promotion and repo lint preserve `capabilities:` on round trip (Task 2).
3. Unrelated edits to `mergePolicies` or `hardening` do not break `ReviewedCapabilities`; widening `capabilities:` requires review on the protected default branch (Task 3).
4. Tuning a threshold or tightening limits keeps `-v1` valid; widening target, operation, audience, or approval floor changes `ScopeDigest` and requires `-v2` (Tasks 1 & 4).

---

## File structure

| Task | Ownership |
| --- | --- |
| 1 | `internal/capwire` owns wire types, `ScopeDigest`, and `DecodeFinding`. `internal/factory/config` owns the simplified catalog and defaults. |
| 2 | `internal/factory/fence`, `mergepolicy`, `repofiles`, and `schemas/v1alpha1/agent-factory.schema.json` own strict repository opt-in syntax and lint. |
| 3 | `internal/factory/forge` verifies `capabilities:` provenance on the protected default branch; `internal/app` wires per-repo access. |
| 4 | `internal/factory/capability` resolves eligibility and pins the proposed grant without `taskClass`. |

### Task 1: Define wire types, operation defaults, and simplified catalog

**Files:** Create `internal/capwire/{types.go,finding.go,finding_test.go}`, `internal/factory/config/{capabilities.go,capabilities_test.go}`. Modify `internal/factory/config/config.go` (`Config`, `Validate`, `ApplyDefaults`), `internal/factory/resources/assemble_test.go`, `charts/maku-factory/values.schema.json`.

**Interfaces:** Produce `(*Config).Capability(id string) (capwire.Binding, bool)`, `capwire.ScopeDigest(b capwire.Binding) string`, and `capwire.DecodeFinding(schema string, raw []byte, limit int) (capwire.Finding, error)`.

- [ ] Write `TestCapabilityCatalog` and `TestFindingBytes`: minimal 5-line binding (`repository`, `target`, `operation`, `allow`) inherits safe defaults (`output: health-status-v1`, `audience: room-history-v1`, `approval: preauthorized`, `maxDuration: 5m`, `maxCalls: 1`, `maxConcurrent: 1`, `maxResultBytes: 256`). Reject duplicate YAML keys, wrong case, trailing documents, unknown target/operation, `approval: review` without `review` groups, limits exceeding operation ceilings, non-HTTPS origins, inline credentials, or wildcard targets.
- [ ] In `TestFindingBytes`, accept `normal`, `above_threshold`, and `no_data` under `health-status-v1` preserving exact raw UTF-8 bytes and SHA-256 digest; reject duplicate keys, extra fields, trailing JSON values, arbitrary strings, or payloads exceeding `maxResultBytes` before parsing.
- [ ] Implement `capwire.Target`, `capwire.Binding`, `capwire.Scope`, `capwire.Subject`, `capwire.Grant`, `capwire.Finding`, `capwire.ScopeDigest`, and `capwire.DecodeFinding`. `ScopeDigest` hashes canonical JSON of the trust-widening boundary (repository, target environment & resource mapping digest, provider ID, peer identity, operation, approval floor, audience, and upper limits) while excluding rotating certificates and non-widening labels.
- [ ] Add `Capabilities` and `CapabilityTargets` to `config.Config` with strict raw-YAML duplicate-key checks before JSON conversion, DNS-label IDs ending in `-v<N>`, and up to 256 bindings.
- [ ] Run `go test -race -count=1 ./internal/capwire ./internal/factory/config ./internal/factory/resources`, `task crd:gen`, `task install:schemas`, and `task chart:check`.

### Task 2: Read and lint repository opt-ins without breaking existing files

**Files:** Modify `schemas/v1alpha1/agent-factory.schema.json`, `internal/factory/fence/fence.go`, `internal/factory/mergepolicy/policy.go`, `internal/factory/repofiles/repofiles.go`. Create `internal/factory/fence/{capabilities.go,capabilities_test.go}`, `internal/factory/evidence/capabilities_test.go`.

**Interfaces:** Produce `fence.CapabilityIDs(raw []byte) ([]string, error)` and `mergepolicy.File.Capabilities []string`.

- [ ] Write `TestCapabilityIDs` (absent returns empty slice; reject duplicates, objects, wrong case, null, empty strings, >32 entries, >256 KiB) and `TestCapabilityPromotionRoundTrip` (promoting a merge policy preserves `capabilities:` untouched).
- [ ] Extend `agent-factory.schema.json` with optional `capabilities` (`array` of 1..32 unique `^[a-z0-9]([a-z0-9-]*[a-z0-9])?-v[1-9][0-9]*$` items). Keep `factory` required.
- [ ] Update `fence.Parse`, `mergepolicy.Parse`, and `repofiles.Lint` so valid `capabilities:` blocks pass everywhere, malformed blocks are flagged by `maku repo lint` / `maku/config`, and absent blocks keep existing behavior intact.
- [ ] Run `task crd:gen` (updating `website/static/schemas/v1alpha1/agent-factory.schema.json`) and `go test -race -count=1 ./internal/factory/{fence,repofiles,mergepolicy,evidence,coordination,policyview}`.

### Task 3: Verify opt-in review provenance on the `capabilities:` change

**Files:** Create `internal/factory/forge/{capabilities.go,capabilities_test.go}`, `internal/capwire/proof.go`. Modify `internal/app/factory_repos.go`.

**Interfaces:** Produce `(*forge.GitHub).ReviewedCapabilities(ctx context.Context, multiMaintainer bool) (capwire.Proof, error)` and `(*repoConns).ReviewedCapabilities(ctx context.Context, repo string, multiMaintainer bool) (capwire.Proof, error)`.

- [ ] Write `TestReviewedCapabilities` with `httptest`: returns `Proof{Factory, Head, Blob, Merge, ReviewedAt, IDs}` when the commit that introduced/changed `capabilities:` came through a merged PR on the protected default branch with maintainer review. Passes when a later commit edited only `mergePolicies` without changing `capabilities:`. Fails on direct push introducing `capabilities:`, stale/dismissed approval, wrong base, deleted file, moved head, or GitHub outage. Supports single-maintainer repos via merged PR on the protected default branch when `multiMaintainer == false`.
- [ ] Implement bounded history walk on `fence.Path` to locate the commit that last changed `capabilities:`, verify the merged PR and review provenance, re-check the default branch head for drift, and never fall back to cached ownership.
- [ ] Run `go test -race -count=1 ./internal/factory/forge ./internal/app`.

### Task 4: Resolve eligibility cleanly against verified task facts

**Files:** Create `internal/factory/capability/{resolve.go,resolve_test.go}`, `internal/capwire/{grant.go,grant_test.go}`.

**Interfaces:** Produce `capability.Resolve(f Facts, now time.Time) (capwire.Grant, error)` and `capwire.InputDigest(s capwire.Scope, inputs map[string]string) string`.

- [ ] Write `TestResolve`: Alice (`allow` group member, readable repo, opted-in repo, live unsealed task) receives a `Grant` with expiry capped at `min(now+maxDuration, runDeadline)`. Bob (lacking group) gets `ErrDenied`. Denied for missing repo opt-in, cross-repo mismatch, wrong factory, mismatched `outcomes`/`workflows` filter, sponsored principal, or stale/unverifiable live facts (`ErrUnavailable`). No `taskClass` requirement.
- [ ] Implement `Resolve` matching subjects by `(issuer, sub)`, validating that every opted-in ID resolves for this repository and the requested ID is present, verifying `outcomes`/`workflows` filters when configured, and computing canonical `ScopeDigest` and `InputDigest`.
- [ ] Run `go test -race -count=1 ./internal/capwire ./internal/factory/capability`.
