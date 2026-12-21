# External capabilities, phase 1: Policy and repository opt-in implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Resolve one verified request to a bounded operation or a closed refusal code without contacting a cloud service.

**Architecture:** Keep the provider registry in the platform file. The factory resolves it against a protected repository revision and verified identities. A small Go package carries the shared values.

**Tech Stack:** Go 1.27.5, stdlib testing, `sigs.k8s.io/yaml`, GitHub App, JSON Schema, Helm.

**Spec:** [External capabilities](../specs/2026-12-21-external-capabilities-design.md), D1, D3, D4, D7, D10, D11, D12. Start here. [Phase 2](2026-12-21-external-capabilities-phase2-grants-plan.md) persists these decisions.

## Global Constraints

- Read [AGENTS.md](../../../AGENTS.md). Start Go files with `// SPDX-License-Identifier: Apache-2.0`. Use `ctx context.Context` first for I/O and `%w` for wrapped errors.
- Use `go test -race -count=1`, hand-written fakes and `task lint`. Each commit step requires `task check` exit 0 and only the task's files staged.
- Missing grants, unknown combinations and unverifiable inputs deny access. Do not add cloud SDKs, grant a run network access or change merge authority.
- Keep existing repositories operational when the new configuration is absent. Base paths and symbols below refer to `6ac5086f`.

## Review Focus

1. A duplicate YAML key or differently cased spelling cannot replace a stricter setting (task 1).
2. A policy promotion must preserve an adjacent capability list (task 2).
3. A branch protection rule alone does not prove review of the current file (task 3).
4. A revoked group with a warm room cache must lose access (task 5).
5. A changed dependency or target under an old approval requires review (task 5).

---

## File structure

| Task | Ownership |
| --- | --- |
| 1 | `internal/capwire` owns wire types. `internal/factory/config` owns the platform file. |
| 2 | `internal/factory/fence`, `mergepolicy`, and `repofiles` share strict repository syntax. |
| 3 | `internal/factory/forge` verifies provenance. `internal/app` selects the installed repository connection. |
| 4 | `internal/factory/triage` identifies an accepted class. The reconciler records its provenance on the Task. |
| 5 | `internal/factory/capability` computes the decision. Later phases supply current facts and dates. |

### Task 1: Define the catalog and wire values

**Files:** Create `internal/capwire/types.go`, `internal/factory/config/capabilities.go` and `capabilities_test.go` beside it. Modify `internal/factory/config/config.go` (`Config`, `Validate`), `internal/factory/resources/assemble_test.go`, and `charts/maku-factory/values.schema.json` for the file inputs.

**Interfaces:** Consume `config.Source.Current() *config.Config`. Produce `(*Config).Capability(id string) (capwire.Binding, bool)` and `capwire.DefinitionDigest(b Binding) string`.

- [ ] Write `TestCapabilityCatalog` with the payments binding. Assert `err != nil` for zero `maxCalls`, duplicate `target`, `RequestGroup`, an unknown provider or a second document. In `TestCapabilityAssembly`, assert `!ok` on omission and `b.MaxCalls == 1 && b.MaxConcurrent == 1 && b.MaxResultBytes == 256` after assembly with a Factory object.
- [ ] Run `go test -race -count=1 ./internal/factory/config ./internal/factory/resources -run TestCapability`. Expect FAIL on the new fields.
- [ ] Add `Config.Capabilities map[string]capwire.Binding` and `Config.CapabilityTargets map[string]capwire.Target` as file-only lower camel case keys. Reject overrides in repository resources. Decode strict YAML before conversion can collapse duplicate keys. Use exact case and forbid trailing documents. Support at most 256 bindings with DNS label IDs ending in `-v` and a positive integer.
- [ ] Define `Target` with provider ID, HTTPS service origin, expected peer identity, environment, mapping digest, concurrency limit and evidence retention. Reject missing bounds, redirects, inline credentials and wildcard targets. Pin the provider's resource set, effective identity, metric, threshold and validation audit coverage revision in the mapping digest. Include the resolved target in `Binding`.
- [ ] Mirror D12's fields with string identifiers, positive integer limits and duration strings parsed by `time.ParseDuration`. Add optional `approveGroup`, `requestUsers` and `eventSources` (exact workload, event type and resource key tuples). Omitted rights grant nothing. Use `preauthorized`, `review`, `independent` in increasing order. Enforce D1 as a floor, including `independent` for production plans. Reject any exception to a hard denial.
- [ ] In `capwire`, define `Scope` (repository, task, room, run, immutable object UIDs, task class, class proof digest, binding ID, environment, target, provider, operation and audience), `Inputs` (commit, backend, workspace, normalized parameters, command, image, pinned dependency digests) and `Subject` (verified issuer, stable ID, kind, groups). Use lower camel case JSON names.
- [ ] Accept `room-history-v1` only for findings approved for the full D6 audience. In `TestCapabilityCatalog`, reject `repository-readers` as a room audience. Keep the platform's `capabilityStopGroup` outside repository control. Require a designated operator group when enabling capabilities.
- [ ] Hash canonical JSON of the resolved definition with SHA-256. Sort set fields. Include the peer identity but exclude rotating certificates. Assert `DefinitionDigest(original) != DefinitionDigest(remapped)` in `TestCapabilityCatalog`.
- [ ] Repeat the test command. Run `task crd:gen` and `task install:schemas`. Stage the generated copies, then run `task chart:check`. Expect PASS with no changes needed for a disabled installation.
- [ ] After the gate, commit `feat(factory): bound the external capability catalog`.

### Task 2: Read repository opt-ins without changing ownership

**Files:** Modify `schemas/v1alpha1/agent-factory.schema.json`, `internal/factory/fence/fence.go:35-63`, `internal/factory/mergepolicy/policy.go:51-108`, `internal/factory/repofiles/repofiles.go:115-173`. Create `internal/factory/fence/capabilities.go`, `capabilities_test.go` beside it and `internal/factory/evidence/capabilities_test.go`.

**Interfaces:** Consume `fence.Path` and `mergepolicy.Parse(raw []byte) (*File, error)`. Produce `fence.CapabilityIDs(raw []byte) ([]string, error)` and `mergepolicy.File.Capabilities []string`.

- [ ] Write `TestCapabilityIDs`: absent yields `len(ids) == 0`. Reject duplicates, objects, wrong case, null, empty IDs, a 33rd name and a file over 256 KiB. Write `TestCapabilityPromotionRoundTrip`: include `hardening`, `mergePolicies` and `capabilities`. Assert `reflect.DeepEqual(beforeIDs, afterIDs)` after `evidence.Propose` and that only the mode changed.
- [ ] Run `go test -race -count=1 ./internal/factory/{fence,repofiles,mergepolicy,evidence} -run 'TestCapability|TestPropose'`. Expect FAIL on the unknown key.
- [ ] Extend the top-level schema with a unique array of 1 to 32 versioned names when present. Keep `factory` required. In `fence.Parse` accept the block as raw JSON only. Validate it independently from the original bytes in `CapabilityIDs`. No partial success or last-known-good fallback for capabilities.
- [ ] Preserve both sibling blocks in the full-file merge reader and its exact-key check. Delegate hardening validation to `hardening.ParseRepositoryBlock`. In `lintFence`, report a malformed capability block even without a merge policy. Keep all other unknown keys invalid.
- [ ] Run `task crd:gen`. Stage the matching `website/static/schemas/v1alpha1/agent-factory.schema.json` alongside the source schema.
- [ ] Run `go test -race -count=1 ./internal/factory/{fence,repofiles,mergepolicy,evidence,coordination,policyview} ./internal/app`. Expect PASS, including repositories with only a factory name.
- [ ] After the gate, commit `feat(policy): require an explicit repository capability list`.

### Task 3: Prove the opt-in came from a reviewed merge

**Files:** Create `internal/factory/forge/capabilities.go` and `capabilities_test.go`. Modify `internal/app/factory_repos.go` near `repoConns.fenceFile`. Add `internal/capwire/proof.go`.

**Interfaces:** Consume `(*forge.GitHub).BranchFile(ctx context.Context, path, ref string) (string, string, bool, error)` at a commit SHA. Produce `(*forge.GitHub).ReviewedCapabilities(ctx context.Context) (capwire.Proof, error)` and `(*repoConns).ReviewedCapabilities(ctx context.Context, repo string) (capwire.Proof, error)`.

- [ ] Write `TestReviewedCapabilities` with `httptest`: successful fixture returns the expected `proof.Head`, `proof.Blob`, `proof.Merge` and IDs. Assert no usable proof for a direct push, stale approval, bot-only review, wrong base, deleted file, incomplete page, moved head, or GitHub outage after a valid read.
- [ ] Run `go test -race -count=1 ./internal/factory/forge -run TestReviewedCapabilities`. Expect FAIL on the missing reader.
- [ ] Resolve the protected default branch, pin its head, and read `fence.Path` at that SHA. Find the most recent change to that file in its history. Require an unambiguous merged pull request to that branch, a non-author human maintainer approval on the final head, and matching reviewed and merged file bytes. Reject later dismissals, bypasses, ambiguous histories and unprovable protection. Existing `BranchRules` only reports required statuses.
- [ ] Read the branch head again and fail on drift. Bound lookups by timeout and page count. Return `Proof{Factory, Head, Blob, Merge, ReviewedAt, IDs}` with the actual owner and final review time from the forge. Wire the factory App for that exact repository. Never substitute cached ownership or a pull request's file.
- [ ] Run `go test -race -count=1 ./internal/factory/forge ./internal/app`. Expect PASS. Document required GitHub read permissions in `website/content/docs/reference/config.md` before enabling the feature.
- [ ] After the gate, commit `feat(forge): verify the reviewed capability opt-in`.

### Task 4: Record the class the factory honored

**Files:** Modify `internal/factory/triage/{classify.go,triage.go,classify_test.go}`, `internal/factory/reconciler/reconciler.go:1320-1385` and `api/factory/v1alpha1/task_types.go`. Create `internal/factory/reconciler/capability_class_test.go` and `internal/capwire/class.go`.

**Interfaces:** Add `Decision.HonoredClass string` and optional `TaskStatus.CapabilityClass *CapabilityClass`. Project the status to `capwire.ClassProof{TaskUID, Repository, Class, Source, Sponsor, Outcome, Revision}`. `Revision` identifies the reviewed repository class and maintainer policy used at triage.

- [ ] Write `TestCapabilityClass` for a declared `diagnose` class submitted by a maintainer. Assert `d.HonoredClass == "diagnose"`. Expect `d.HonoredClass == ""` after sponsor removal, an unknown class, an inferred match, a review/report override or a special task path.
- [ ] Write `TestCapabilityClassStatus`: read the persisted status after reconciliation. Assert `proof.TaskUID == string(task.UID)` and `proof.Source == "maintainer-intake"`. A child, retry with a new Task UID, or failed triage cannot inherit the proof.
- [ ] Run `go test -race -count=1 ./internal/factory/{triage,reconciler} -run TestCapabilityClass`. Expect FAIL on the missing fields.
- [ ] Set `HonoredClass` only when [intakeClass](../../../internal/factory/triage/classify.go#L312) succeeded and the final decision used that declaration. Clear it on every override. Neither [Declared](../../../internal/factory/triage/triage.go#L20) nor equality with a prediction proves provenance.
- [ ] Have the factory write the proof with the [final triage status](../../../internal/factory/reconciler/reconciler.go#L1378) after all overrides. Clear stale proof on reclassification. Restrict status writes to the trusted controller. Do not backfill old tasks from submitted fields.
- [ ] Run `task crd:gen`. Stage both generated Task CRDs and `api/factory/v1alpha1/zz_generated.deepcopy.go`. Repeat the focused tests and `task crd:check`. Expect PASS.
- [ ] After the gate, commit `feat(triage): attest the class accepted for cloud work`.

### Task 5: Decide eligibility and pin the operation

**Files:** Create `internal/factory/capability/resolve.go`, `resolve_test.go`, `internal/capwire/grant.go` and `grant_test.go`.

**Interfaces:** Consume `capwire.Binding`, `Proof`, `ClassProof`, `Subject`, `Scope`, `Inputs`. Produce `capability.Resolve(f Facts, now time.Time) (capwire.Grant, error)` and `capwire.InputDigest(s Scope, in Inputs) string`.

- [ ] Write `TestResolve` for Alice, Bob and a registered alert. Assert `grant.ExpiresAt.Equal(now.Add(5*time.Minute))` when the run has ten minutes left. Deny a missing group despite cached membership, a cross-repository task, unknown sibling ID, unknown class, changed target, sponsored chat identity or unverified alert.
- [ ] Keep Alice eligible and the submitted class valid. Assert `errors.Is(err, ErrDenied)` for absent, overridden, stale or wrong-UID class proof. A registered event passes only with its own verified mapping.
- [ ] In `TestInputDigest`, assert `InputDigest(scope, changed) != approved` for each D7 field and `InputDigest(scope, reordered) == approved` for reordered map keys.
- [ ] Run `go test -race -count=1 ./internal/capwire ./internal/factory/capability`. Expect FAIL at the missing resolver.
- [ ] `Facts` holds the verified subject, binding and proof, owning factory, scope, inputs, run deadline, current membership and task liveness, plus a verified source event if applicable. Match identities by issuer and subject. Require every ID in the proof to resolve for this repository and the requested ID to be present.
- [ ] Require exact class, target, operation, audience and factory matches. For a human, match task 4's proof against the current Task UID, repository, outcome, class policy and sponsor standing. For automation, derive the class from the verified event mapping alone. Bind the proof or mapping digest into `Scope`. Deny missing or mismatched provenance.
- [ ] Return a proposed `Grant` with scope, requester, event ID, definition and input digests, review mode, review/evidence/release groups, limits, and expiry capped by the run deadline. Keep resource identifiers out of errors. An eligible proposal is not executable. Phase 2 assigns the grant ID and enforces state. Hash the full scope and all D7 inputs, including the pinned backend and exact command.
- [ ] Repeat the test command. Expect PASS. Confirm `errors.Is(err, capability.ErrDenied)` for every missing proof and `errors.Is(err, capability.ErrUnavailable)` for unverifiable live facts.
- [ ] After the gate, commit `feat(factory): resolve capabilities against verified task facts`.
