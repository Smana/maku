# Warm start and size-aware ceremony: design

**Status:** design, proposed from the competitive research (2026-12-09); not yet put to the owner.
**Scope:** `internal/factory/triage` (`workflow.go`, `classify.go`), `internal/factory/config`
(`workflows.go`, `classes.go`), `internal/factory/reconciler` (`reconciler.go`, `requires.go`,
one new `revertlane.go`), `internal/factory/intake` (`issues.go`, `publish.go`),
`internal/factory/forge` (conditional list reads, four Git Data writes), `internal/factory/filefence`
(one diff shape), `internal/factory/fmetrics`, `api/factory/v1alpha1` (`Task`), `api/v1alpha1`
(one new `Environment` CRD), `internal/runctl` (`pod.go`, `reconciler.go`, a build pod),
`images/maku-harness` (`agent_run.py` clone and install), `charts/agent-factory/files/rules`.
**Not here:** the approval moment and policy verbs
(`2026-12-09-approval-moment-and-policy-legibility-design.md`); steering from Slack and MCP, and
evidence in the PR (`2026-12-09-steer-from-anywhere-and-pr-evidence-design.md`); config schemas,
onboarding and new triggers (`2026-12-09-factory-config-as-code-and-triggers-design.md`); review
checks, skills feedback and outcome analytics
(`2026-12-09-review-checks-skills-feedback-and-outcomes-design.md`). A learned or LLM router for
ceremony, and the dedicated decision-model question: this design uses deterministic rules only.

File and line references are as of `ee362936`. It builds on three merged designs, treated as
shipped: sandbox checks once per head (#923), required stages settled at triage (#924), and run
timings with the latency objective (#925).

## Conclusion first

Ship #923–#925 in a release. Then take the time out of a task in the order the measurements
justify. A clean revert stops paying for agent runs. A small, declared change runs one light
implementer, and the diff decides whether a reviewer follows. A repository's clone and toolchain
come from a prebuilt seed that the last good build serves. Every rule is a deterministic function
of the issue's declared sections, the task's source and the diff. No model chooses the ceremony.

| Moment | Today | After |
|---|---|---|
| Release | #923, #924 and #925 sit on `main` after `v0.60.5`, untagged | `v0.61.0`, pinned on the reference cluster; the e2e budget calibrated |
| Label to Task | `poll.issues` 60 s on the live config, every list call counted against the rate limit | 15 s, with conditional list reads: an unchanged list answers `304` and is not counted |
| A maintainer's "revert commit X on these paths" | `standard`: implementer, a reviewer, 45-minute tier (cloud-native-ref#3030: 70 minutes) | No run. The factory writes the inverse commit from tree reads and opens the PR in seconds. The gate checks the `revert-of` shape |
| A small declared change (≤ 3 files in `## Files`, an acceptance check, no plan or tests required) | `standard` tier and workflow, like a 1,000-line feature | `quick` at tier `light`. A diff over 50 lines, or outside the declared files, adds the reviewer at the first diff |
| Clone and toolchain | Cold in every pod: a blobless clone plus `agent-checks --install` (up to 660 s) | From the repository's last good seed, mounted read-only. Only pins the seed lacks are installed |
| Which environment a run used | Unknown | On the run's record and in a room note: seed digest, default-branch commit, age |

```mermaid
flowchart TD
  L["factory/ready on an issue<br/>(conditional poll, 15 s)"] --> T{"triage: deterministic, in order"}
  T -->|"workflow: label"| P["the pinned workflow"]
  T -->|"## Revert section"| RL{"clean against<br/>the default branch?"}
  RL -->|yes| RC["factory writes the inverse commit<br/>and opens the PR: no run"]
  RL -->|no| Q1["quick, model implementer"]
  T -->|"source: oracle, schedule, routine"| Q2["quick, as today"]
  T -->|"size rule holds"| S["quick, tier light"]
  T -->|otherwise| D["repository default (standard)"]
  S --> FD{"first diff:<br/>≤ 50 lines, inside ## Files?"}
  FD -->|yes| H["maintainer"]
  FD -->|no| RV["reviewer added late"]
  RC --> G["gate: shape revert-of + CI"]
  Q1 --> G
  H --> G
  RV --> G
  D --> G
```

## Item 1: what remains of the latency set

All three changes are merged (`git log v0.60.5..ee362936`: #923 `dd90e46a`, #924 `e78f6afb`,
#925 `ee362936`). Nothing tags them, and no release-please PR is open. A release ships only on a
`v*` tag (CONTRIBUTING.md "Releases").

| Left | Why it is part of this design |
|---|---|
| Tag `v0.61.0` from `ee362936` or later. #923 replaces the harness's check behaviour outright (its D7), and pre-1.0 a breaking change bumps the minor | Every number below assumes the three changes run on live tasks |
| Bump the cloud-native-ref pins by digest | A release reaches a cluster only through a pin bump there |
| Calibrate `HARNESS_OVERHEAD_BUDGET_S` (`hack/quickstart/e2e.sh:119-121`, provisional 120 s, "until calibrated over 10 CI runs") | Warm start (D8) changes `clone`, and the budget must catch a regression in it |
| Widen the objective to follow size, not workflow (D7) | `maku:small_change_ready_*` select `workflow="standard"` only (`charts/agent-factory/files/rules/recording.yaml:13-18`). Once D4 moves small tasks to `quick`, they would leave the objective that judges them |
| Two weeks of `run_phase_seconds` per repository before slice 5 | Decides whether the prebuilt seed is worth its build (D8) |

## Decisions

| # | Decision | Borrowed from / rejected |
|---|---|---|
| D1 | **Measure before building warm start.** The prebuilt seed (slices 5–6) starts only when, two weeks after `v0.61.0`, some served repository shows `clone + install` at a p50 of at least 60 s in `maku_factory_run_phase_seconds`. The research put cloud-native-ref's cold start under two minutes (run-latency research §3.4), and #923 removed most of the suite time. The cheaper lanes (D3–D6) do not wait for that | Cursor Builds' reported 10x boot. Rejected: building the seed first. A gain that no maku metric has shown yet would cost a CRD, a registry and a build pod |
| D2 | **Label pickup by conditional polling, not by a webhook.** `forge.Labeled` (`internal/factory/forge/github.go:171`) keeps the last list's `ETag` per (label, state). It sends `If-None-Match`, and a `304` returns the cached items. GitHub does not count a `304` to an authorized conditional request against the primary rate limit ([REST best practices](https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api#use-conditional-requests-if-appropriate)). The chart's recommended `poll.issues` drops from 60 s to 15 s | Grok Build and Warp take label webhooks. Rejected: a GitHub webhook receiver. The factory "exposes no public endpoint" because "GitHub never redelivers a failed webhook" (`internal/factory/intake/issues.go:3-6`). A webhook nudge through the broker would save an average of about 7 s over a 15 s poll, for a new public door |
| D3 | **A revert lane with no run.** An issue whose body carries a strict `## Revert` section (a commit, at most 10 paths) becomes a task the factory completes from tree reads. When every path's blob on the default branch equals its blob at the commit, the revert is *clean*. The factory then builds a tree with each path's blob from the commit's parent (or deleted where the parent lacks it), commits it, and opens the PR as the agents App. A revert that is not clean (a merge commit, a commit that is not an ancestor of the default branch, a path changed since) runs `quick` with a model implementer, and the narration says why | Chromium's Rubber Stamper, for clean reverts only. Rejected: a scripted run pod. It pays boot and clone (about 2 min) to execute no untrusted code. Also rejected: GitHub's `revertPullRequest`. It reverts a whole pull request, and `forge.RevertPR` (`github.go:1586`) stays the merger's rollback of its own merges |
| D4 | **A size rule selects `quick` at tier `light`.** Triage applies it after a pin and the existing source rules, before the repository default (`triage.WorkflowFor`, `workflow.go:29-60`). It holds only when all of the following are true: no honoured pin; a readable `## Files` with at most `maxFiles` paths (`intake.ProposalPaths`, `publish.go:403`); a non-empty acceptance check (`issuebody.Acceptance`), because `quick` is "for changes a check can verify" (`workflows.go:36`); no class matched by those paths requires `plan` or `tests`; no path is a protected file, a skill path or the fence file; and no path is admitted by a live class that has neither a diff shape nor an oracle. That last kind of class merges only on a reviewer's verdict (`verdictEvidence`, `arm.go:727`), and the lane never removes the reviewer where the reviewer is what earns the merge | Stripe's fast inner loop, and Renovate's automerge on passing checks only. Rejected: a learned or LLM router (the report's "do not copy" list, default-spec D4, workflows WF2). Rejected: text length or free-text heuristics, which are untrusted and cannot be replayed |
| D5 | **The diff stays the truth.** At the task's first diff read (the moment `applyLateDiffRequires` uses, `requires.go:342`), a small-lane task whose diff changes more than `maxLines` lines, or a path outside its `## Files`, gains the reviewer. Adding a stage that follows the implementer is the late addition #924's D3 already allows. The tier is not raised after the fact. A verified failure steps up to `standard` as today (`quick.StepUp`, `workflows.go:38`; `stepUp`, `stepup.go:79`) | Rejected: re-running the implementer at `standard`. That is the detour #924 removed |
| D6 | **Shadow first, then live, per repository.** `workflow.small.mode` is `off`, `shadow` (default) or `live`. In shadow, triage records what the rule would have chosen and acts as today. The task's first diff and its end then count whether the small lane would have held (`held` or `outgrew`) and whether its implementer runs fitted the `light` caps (`fits` or `exceeds`). A maintainer flips `live` on that evidence. The revert lane (D3) has no mode, because an explicit `## Revert` is itself the request | Maku's own shadow-before-live for merge policies, which Devin's per-rule shadow mode now copies. #924 acted from its first release because it only adds stages. This rule removes one and lowers a tier, so it earns its shadow period |
| D7 | **The objective follows size.** The recording rules select `size="le50"` over `workflow=~"standard\|quick"`. Each workflow keeps its own series, so the dashboard can compare the lanes | Rejected: a second objective for `quick`. Two objectives over one population would hide the moved tasks |
| D8 | **A prebuilt seed per repository, last good wins** (gated by D1). The new `Environment` resource has one per repository. The factory sets its `wantKey` from the default branch, and the run controller builds a seed pod with no model and no write token. It clones blobless, runs `agent-checks --install`, then a separate container that alone holds the push credential packs the result as a one-layer OCI image and pushes it by digest. A failed build never replaces `status.current`. Run pods mount `status.current` read-only as an `image` volume (stable in Kubernetes 1.36). The harness clones with `--reference-if-able` against the seed and copies the seed's toolchain before `agent-checks --install`, which then installs only missing pins | Cursor Builds (last good serves; which build each run used; install split from start), Codex's cached container, Ramp's snapshots. Rejected: hostPath node caches (shared across tenants: one poisoned run seeds the next). Rejected: VolumeSnapshot clones (CSI-specific, lazily loaded). Rejected: an init container that pulls the seed, which would give the agent's pod egress to the registry, where the kubelet pulls an `image` volume itself |
| D9 | **Provenance is the run controller's, not the harness's.** The run controller writes the mounted digest, its default-branch commit and its build time on the `AgentRun` status. The factory copies them to `RunRecord.environment` and posts one room note at run start. The harness adds two integers to `room_timings` (`toolsWarm`, `toolsInstalled`), numbers only, as #925 requires | Cursor's "which build did I use". Rejected: the harness reporting the digest. It runs the agent, and a run's own claim about its seed is no provenance |
| D10 | **No warm pod pool.** A run's ServiceAccount, its mounted per-run GitHub and model tokens, and its pod-selected `CiliumNetworkPolicy` exist before the pod starts (`internal/runctl/pod.go:316-325,446`), and a running pod cannot change its ServiceAccount. Since R3 the run controller owns run pods, so agent-sandbox's `SandboxWarmPool` is not in the path (ADR-0062, "partly superseded"). The 85 s harness cold start (`concepts/architecture.md:306`) is now measured as `boot`. If `boot` dominates after D1, the remedy is in the image, not in a pool | Warp prewarm, agent-sandbox `SandboxWarmPool` (522 ms warm against 11.4 s cold). Deferred, with the condition to revisit: `boot` p50 above 60 s after slice 6 |
| D11 | **The run controller watches the per-run Secret.** A run held for its token re-queues on the Secret's creation instead of every `secretRetry` (30 s, `internal/runctl/reconciler.go:29,136`) | Research recommendation 9 |
| D12 | **Partial clone is already shipped.** `_clone` is blobless with a full-clone fallback, and the span records which (`agent_run.py:1688-1731`, CP5). No `clone.filter` option is added. A treeless clone (`tree:0`) slows `git log -- path` and merge-base walks, which the agent and `agent-checks` use | Devin `clone.filter`. The report listed it as missing; it is not |

### Assumed, not put to the owner

| # | Assumption | Why |
|---|---|---|
| A1 | `maxFiles` defaults to 3, `maxLines` to 50 (the objective's `le50`). Both are per repository, bounded 1–10 and 1–500 | 3 covers the #3030 shape; 50 is the size the objective already names |
| A2 | Small-lane tasks leave the workflow measurement's cohorts as oracle and schedule tasks do: the source is `size`, not `repository`, so WF8 measures only the tasks that are not small | Otherwise the lane would change one arm's population mid-measurement (`stepup.go:126` already keeps what triage drew) |
| A3 | A lane revert whose paths a class `requires` a plan or tests for gets no plan. Its PR goes to a maintainer with `required_stage_missing` (`missingRequiredStage`), which #3030's class would have needed anyway | A floor is never satisfied silently. Exempting reverts from `requires` is the owner's call |
| A4 | The `revert-of` shape is a determining correctness signal (evidence `low` allowed, `classes.go:387`). The name `revert` stays reserved for the merger's rollback (`select.go:47`), so a class using the shape needs another name, such as `clean-revert` | It is checked mechanically, like `links-only`. The lane never approves anything: until a class is promoted live, a maintainer approves |
| A5 | Live-mode go criterion, read by a maintainer: at least 20 shadow decisions on the repository, `outgrew` ≤ 15% and `exceeds` ≤ 10% | One that low volume reaches within weeks. Not automated: flipping a mode stays a config change |
| A6 | Seeds are opt-in per repository (`environment.warm: true`). The registry is the run controller's config and must be at least as private as the repository's data class. A repository with `dataClass: internal` needs `environments.registryPrivate: true` | A seed contains the repository's content |
| A7 | A seed is rebuilt when its key changes or when it is older than `environments.maxAge` (24 h). The key is a SHA-256 over the harness image digest, the blob SHAs of `mise.toml`, `.pre-commit-config.yaml` and `.github/agent-checks.yaml` on the default branch, and the node architecture | Pins drive the toolchain. Age keeps the clone delta small |
| A8 | Clusters below Kubernetes 1.36, or a runtime that cannot mount `image` volumes under gVisor, run cold. The run controller's preflight says so once as a warning, not a failure | The `image` volume source is stable from 1.36. gVisor support is to be proven on the reference cluster in slice 6 |

## The changes

### Label pickup (`internal/factory/forge`, chart)

`GitHub.Labeled` gains a per-client cache `map[labelKey]struct{ etag string; items []Item }`, bounded
to the labels the poller lists (6 call sites in `internal/factory/intake`). On `304` it returns the
cached slice. Any other status replaces the entry, and an error drops it. The request still goes
through `httpx.New`'s client (`github.go:40,99`). The header is set per request, and there is no
transport cache. The demo and production chart values set `poll.issues: 15s`. `Poll.Issues` stays
required config (`config.go:650,2203`).

### Size rule (`internal/factory/config`, `internal/factory/triage`, reconciler)

```yaml
# Repository spec.workflow (config.RepositoryWorkflow, workflows.go:160)
workflow:
  default: standard
  small:
    mode: shadow      # off | shadow | live; unset is shadow (D6)
    maxFiles: 3       # 1..10, paths in the issue's ## Files (A1)
    maxLines: 50      # 1..500, the first-diff guard (D5)
    budget: light     # light | standard: narrows quick's tier, never raises it
```

```go
// triage: the size rule, pure, no forge call.
type SizeVerdict struct {
	Small  bool
	Reason string // closed: small, pinned, source, no_files, too_many_files, no_acceptance,
	//               requires, protected, reviewer_earned
}
func SizeRule(cfg *config.Config, rc *config.Repository, t *v1alpha1.Task, pin Pin) SizeVerdict
```

`WorkflowFor` gains `case SizeRule(...).Small && rc.Workflow.Small.Mode == "live": return
config.WorkflowQuick, SourceSize` after the routine case and before the repository default. Today
`quick` carries `Budget: "standard"` (`workflows.go:37`), and `profileSpec` only raises a tier
unless the repository narrows it (`reconciler.go:1396-1411`). A `size` source therefore narrows to
`small.budget` through the same branch as WR12. The verdict is written on
`Classification.Size {mode, small, reason}` in shadow and in live, so replay and counting read the
same field. Reasons are a closed set, never issue text.

At the first diff, the guard runs beside `applyLateDiffRequires` (`requires.go:342`), on the same
`Diff` read and the same `DiffChecked` latch. That function returns early when the repository has
no `requires` class (`requires.go:344`), so the guard has its own call on the same read:

| First diff of a small-lane task | Live | Shadow |
|---|---|---|
| ≤ `maxLines` changed, every path in `## Files` | nothing; `held` | `held` |
| otherwise | template gains `reviewer`; narration "the change outgrew the small lane: a reviewer reads it"; `outgrew` | `outgrew` |

At the task's end, the factory compares each implementer run's tokens and minutes (already on
`RunRecord`) with `cfg.Tiers["light"]` and counts `fits` or `exceeds`.

### Revert lane (`intake`, `reconciler/revertlane.go`, `forge`, `filefence`)

```markdown
## Revert
commit: 6644c805
paths:
- observability/alerts/rules.yaml
```

| Step | Rule |
|---|---|
| Parse (`intake`, beside `ProposalPaths`) | strict: one `commit:` of 7–40 hex, an optional `paths:` list of at most 10 under the same line form and refusals as `## Files`. Anything else infers nothing, and the task runs as today |
| Freeze | `Task.spec.revertOf {commit: <40 hex, resolved>, paths: [...]}`, written at intake from the maintainer-labelled issue and never changed |
| Resolve | `forge.Commit` (`github.go:1643`): exactly one parent, else `merge_commit`. A compare of the commit against the default branch must report an ancestor, else `not_ancestor`. Without `paths`, the commit's own changed files (at most 10, else `too_wide`) |
| Clean | for every path, the blob SHA at the default branch's head equals the blob SHA at the commit (`Tree`, `github.go:1993`, one recursive read each). Else `not_clean` |
| Write | new `forge` calls `CreateTree` (base: head's tree; each path the parent's blob SHA, or `sha: null`), `CreateCommit`, `CreateRef` (`agent/<task>`), then `CreatePR` (`github.go:709`), all with the publisher token (`minter.PublisherTokens`, the agents App). No content passes through the factory, only blob SHAs. An App-created commit is signed by GitHub |
| Fallback | any refusal above: `quick` with a model implementer whose brief quotes the reason. `WorkflowFor`'s existing `SourceRevert` case (`workflow.go:36`), unreachable today for a maintainer's issue, becomes this path |

The `revert-of` diff shape (`DiffShapes`, `classes.go:339`) is checked in `filefence` at the gate.
The PR's changed paths must be a subset of `revertOf.paths`, and each path's blob at the head must
equal its blob at `commit^` (absent where absent). Only a task carrying `revertOf` can match it. A
PR without that field is `unbounded` for the shape. CI is read as for any PR.

### Prebuilt seed (gated by D1: `api/v1alpha1`, `internal/runctl`, harness)

```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: Environment            # new, one per warm repository, in the runs namespace
metadata: {name: env-<repo-hash>}
spec:
  repository: Smana/cloud-native-ref
  wantKey: 9c1e…              # A7, written by the factory at triage when it changes
  commit: 3f9c…               # default-branch head the key was read at
status:
  current: {image: registry.example/maku-env/<repo-hash>@sha256:…, key: 9c1e…, commit: 3f9c…, builtAt: …}
  lastBuild: {key: 9c1e…, result: failed, reason: install_incomplete, at: …}
```

| Part | Change |
|---|---|
| Factory | At triage of a task on a warm repository, it reads the three blobs on the default branch (one `Tree` read, already cached for steering) and patches `spec.wantKey`/`commit` when the key differs. The task runs on `status.current`, whatever its key (last good wins) |
| Run controller | Reconciles `Environment`: one build pod at a time per repository, same RuntimeClass, restricted PSS, install egress set, a read-only clone token. Init container: harness image, `agent-run --seed` (clone blobless at `commit`, `agent-checks --install` from the default branch's declaration). Main container: the run controller's image, `maku-run-controller seed push`, which tars `/seed/{git,toolchain}`, refuses one whose `.git/config` holds a credential or an `extraheader`, and pushes with go-containerregistry under `environments.pushSecret`, mounted in that container only. On success `status.current` is replaced; on failure only `lastBuild` |
| Run pod (`pod.go`) | With `status.current` set, an `image` volume `seed` (digest reference, `IfNotPresent`) at `/opt/agent/seed`, read-only. `imagePullSecrets` from `environments.pullSecret`. The `AgentRun` status gets `environment {image, commit, builtAt}` |
| Harness (`agent_run.py`) | `_clone` adds `--reference-if-able /opt/agent/seed/git`. `install_toolchain` first copies `/opt/agent/seed/toolchain` into `TOOLCHAIN` (`agent_checks.py:36`). Mise then installs only the pins the branch adds (`install`, which installs "the pinned tools mise lacks"). Both are no-ops without a seed |
| Room | The factory's run-start note: `environment: seed from main@3f9c… (built 2 h ago)` or `environment: cold (no seed yet)` |

## Security

- **Trusted base only.** The size rule reads the issue's sections and the default branch's config.
  The revert lane reads trees by SHA and the frozen `spec.revertOf`. The seed is built from the
  default branch's pins and declaration (#923's RC2). A run's branch never selects its own lane or
  its own seed.
- **Nothing counts as approval.** The revert lane opens a PR; the merge still needs CI and either a
  maintainer or a promoted class whose determining shape is `revert-of`. The size lane only removes
  a reviewer where no reviewer verdict could have earned a merge (D4). No LLM verdict is added.
- **Untrusted text stays inert.** `## Revert` and `## Files` parse to hex and path-shaped values
  under the existing refusals (`..`, absolute, length). Reasons and labels are closed sets.
- **Credentials.** No secret on argv: the seed pusher reads `pushSecret` from a file, and git reads
  tokens through `GIT_CONFIG_*` as `gitbundle` does. The push credential is mounted only into the
  container that starts after the install container exits. Run pods get a pull secret only, the
  kubelet pulls, and run pods gain no registry egress.
- **Isolation.** A seed is per repository, by digest, read-only in the pod. A run's writes to its
  copy die with its `emptyDir`.
- **Store.** No migration, no grant change. The room note is an append like any narration, and it
  is redacted.

## Metrics

Created as `agent_factory_*`, served as `maku_factory_*`. All labels are closed sets.

| Metric | Type | Labels |
|---|---|---|
| `size_lane_decisions_total` | counter | `mode` (shadow, live), `reason` (D4's closed set) |
| `size_lane_outcomes_total` | counter | `mode`, `check` (diff, budget), `result` (held, outgrew, fits, exceeds) |
| `revert_lane_total` | counter | `result` (opened, merge_commit, not_ancestor, not_clean, too_wide, unreadable) |
| `run_environment_total` | counter | `role`, `result` (warm, cold) |
| `environment_builds_total` | counter | `result` (succeeded, failed) |

The existing `run_phase_seconds{phase="clone"|"install"}` and
`time_to_ready_seconds{workflow,size}` (#925, `internal/factory/fmetrics/timings.go`) judge every
slice. No new histogram is added. Dashboard: one row, "Lanes", with ready time by workflow at
`le50`, size-lane outcomes, and clone plus install split by warm and cold.

## Tests

Table-driven, stdlib `testing`, fakes by boundary.

- `triage`: `SizeRule` for every reason (pin wins; oracle, schedule and routine keep their source;
  no or unreadable `## Files`; 4 paths with `maxFiles: 3`; empty acceptance; a class requiring
  `plan`; a protected path; a path a live shapeless class admits). `WorkflowFor` order with the new
  case, `off` and `shadow` never changing the workflow.
- `reconciler`: `size` narrows `quick` to `light` and never raises it. The first-diff guard adds the
  reviewer once, in live only, and counts in both modes; replay counts once. A budget outcome is
  counted at the end. Revert lane: clean, `not_clean`, merge commit, not an ancestor, more than 10
  derived paths, and a lost write replaying without a second ref (the forge fake from
  `forge/forgetest`).
- `filefence`: `revert-of` holds on the exact inverse. It fails on an extra path, a changed blob,
  or a task without `revertOf`.
- `forge`: `Labeled` sends `If-None-Match`, returns the cache on `304`, and drops it on error
  (`httptest`).
- `intake`: `## Revert` parse, line form and refusals as `ProposalPaths`.
- `runctl`: the seed build pod's layout (push secret only in the pusher container, no write token),
  last good kept on failure, the run pod's `image` volume and status, preflight below 1.36, and the
  Secret watch re-queue (envtest, as `perrun_envtest_test.go`).
- harness: clone with and without a seed; toolchain copy then install of a missing pin only.
- chart: the recording rule over `quick` and `standard` (`tests/monitoring/latency.test.yaml`).

## Rollout

| Slice | PR | Mergeable alone because |
|---|---|---|
| 0 | Tag `v0.61.0`; pin bump in cloud-native-ref; calibrate the e2e budget after 10 CI runs | Release and configuration only |
| 1 | Conditional `Labeled` reads, `poll.issues: 15s` in the chart values, the run controller's Secret watch (D2, D11) | No behaviour change beyond timing |
| 2 | Size rule in `shadow` (D4, D6): config, `Classification.Size`, both counters | Records only |
| 3 | Revert lane (D3) and the `revert-of` shape | Acts only on an explicit `## Revert`; a maintainer still approves |
| 4 | Size rule `live` and its first-diff guard (D5); recording rules follow size (D7) | Per repository, opt-in by mode |
| 5 | `Environment` CRD and seed build, no consumer (D8), **only if D1's threshold is met** | Seeds build; runs ignore them |
| 6 | Run pods mount the seed; harness reference clone and toolchain copy; provenance (D9) | Off without `environment.warm` |

Expected effect on cloud-native-ref#3030 (26 lines, three paths, a revert of known commits): the
lane writes the PR in seconds. What remains is CI and the maintainer, against 70 minutes then and
about 25 estimated with #923–#925. On a small non-revert change, the size lane removes a reviewer
run (about 10 minutes after #923) and runs the implementer at the `light` caps.

## Reader pages

`concepts/factory.md` (triage: the size rule and the revert lane), `use/workflow/` (writing
`## Revert`, `## Files` and the small lane), `reference/config.md` (`workflow.small`,
`environment.warm`, `environments.*`), `reference/merge-policies.md` (`revert-of`),
`operate/upgrading.md` (`poll.issues`, the new CRD), `reference/metrics.md`.

## Open points for the plan

- **Seed copy cost under gVisor.** Copying a toolchain of a few hundred MB into an `emptyDir`
  through gVisor's gofer may cost tens of seconds. Slice 6 measures copying against pointing mise
  at a read-only data dir with a writable overlay for missing pins, and keeps the faster one.
- **Compare API for ancestry.** The plan picks between the REST compare's `status` and a GraphQL
  ancestry query by what the forge fake already models.
