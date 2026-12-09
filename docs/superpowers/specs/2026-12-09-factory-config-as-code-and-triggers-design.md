# Factory config as code, onboarding and triggers: design

**Status:** design, proposed from the competitive research (2026-12-09); not yet put to the owner.
**Scope:** `schemas/` (new), `internal/factory/repofiles` (new), `internal/factory/fence`,
`internal/factory/mergepolicy` (`watch.go`), `internal/factory/reconciler` (`scope.go`, `cancel.go`,
`reconciler.go`), `internal/factory/intake` (`issues.go`, `routines.go`, `runlore.go`, a new
`unserved.go`), `internal/factory/config` (`routines.go`, `config.go`), `api/factory/v1alpha1`
(Repository status, Routine spec), `api/v1alpha1` (one AgentRun field), `internal/runctl`
(`pod.go`), `internal/factory/forge`, `internal/factory/fmetrics`, `internal/app` (`maku_repo.go`,
`maku_repo_check.go`, `factory.go`), `internal/install` (`repo.go`), `internal/chat` and
`internal/chat/slack` (one event), `internal/humanapi` (`chatproof.go`, one event type),
`images/maku-harness` (`agent_run.py`), `hack/demo/up.sh`, `charts/agent-factory/files/rules/factory.yaml`,
`website/content/docs/reference/config.md` and the reader pages. **Not here:** label pickup latency
(conditional polling, no webhook), warm start and size-aware ceremony
(`2026-12-09-warm-start-and-size-aware-ceremony-design.md`); the approval moment, policy demotion
and divergence alerts, the policy verbs (`2026-12-09-approval-moment-and-policy-legibility-design.md`);
steering from Slack and MCP, PR evidence, `maku resume --local`
(`2026-12-09-steer-from-anywhere-and-pr-evidence-design.md`); repository review checks, skills
feedback, outcome analytics (`2026-12-09-review-checks-skills-feedback-and-outcomes-design.md`).

Research items: #9 (config as code), #14 (onboarding), #15 (triggers, pre- and post-steps), and the
intake half of #3 (#784, #811). File and line references are as of `ee362936`.

## Conclusion first

The files a repository keeps for the factory get published JSON Schemas, one offline linter
(`maku repo lint`), and a `maku/config` status the factory posts on every pull request that changes
them. The status is computed by the factory's own validator against the trusted base commit. A file
that lands invalid anyway no longer silently switches a feature off. The last valid version stays
in force, the Repository says so, and an alert fires. The one exception is merging: a fallback never
merges anything live. Onboarding becomes one command that opens the two pull requests and applies
the ruleset with the developer's own `gh`. The factory answers a label it cannot serve (#784) and
stops a task whose issue was closed before its pull request existed (#811). Routines gain two
event triggers (a red default branch, a RunLore alert) and deterministic pre- and post-steps. A
Slack reaction becomes a third door into chat intake.

| Moment | Today | After |
|---|---|---|
| Editing `.github/agent-factory.yaml` or `agent-checks.yaml` | no editor completion; the error shows at the factory's next read, in its log | `$schema` completion; `maku repo lint` locally; `maku/config` red on the PR, naming the line |
| A fence file that stops parsing lands on `main` | the repository is no longer owned: intake, schedules and merges stop, with a log warning (`fence.go:141-149`) | the last valid owner stands; `ConfigValid=False` on the Repository; `MakuFactoryConfigInvalid` fires |
| A steering note or upkeep prompt that stops validating | the note is dropped (`scope.go:50-52`); the routine is skipped `prompt_invalid` (`intake/routines.go:45`) | the last valid blob is used and named in the room |
| Onboarding a repository | `maku repo add` writes five files; five manual steps follow (`onboard-maku/README.md`) | `maku repo add --apply` opens the fence PR and the GitOps PR, applies the ruleset, prints the two App links, then runs `maku repo check` |
| `task demo` on a repository whose CI is not named `ci` | waits on `ci_pending` forever (`up.sh:49`, `values-demo.yaml:166-168`) | reads the required checks, or the head's single check run, or stops and names them |
| `factory/ready` on an installed but unserved repository | silence (#784) | one comment naming the request to send |
| Issue closed while its task is `Queued` | the task starts and opens a PR (#811) | the task stops `issue_closed` before any run; one comment |
| Routine triggers | UTC cron, manual (`maku routine run`) | plus `defaultBranchRed` and `runlore`, on the binding's `on:` |
| Deterministic work in a routine | a probe before the task; everything else is the model | `steps.pre` and `steps.post` run by the harness in the sandbox; a pre-step that exits 77 means "nothing to do", and no model call is made |
| Slack | a mention or DM files work | a linked member's `:maku:` reaction files the message it is on, through the same plan and Confirm |

```mermaid
flowchart LR
  subgraph PR["Pull request touching factory files"]
    H["head: the edited files"] --> V["factory's validator<br/>(internal/factory/repofiles)"]
    B["base commit: the trusted files"] --> V
    V -->|"maku/config: success / failure<br/>+ one comment listing errors"| GH["GitHub status"]
  end
  subgraph Main["Default branch, each fence pass"]
    F["file read at its blob SHA"] --> Q{"valid?"}
    Q -->|yes| LV["becomes last valid<br/>(Repository status)"]
    Q -->|no| FB["last valid stays in force<br/>ConfigValid=False · alert"]
    FB -->|merge bindings| SH["shadow only: no live merge"]
  end
```

## Decisions

### Config as code (#9)

| # | Decision | Borrows / rejects |
|---|---|---|
| D1 | **Publish JSON Schemas (draft 2020-12) for the machine-read files**: the fence (`.github/agent-factory.yaml`), the checks declaration (`.github/agent-checks.yaml`), and the `Routine` and `Repository` manifests. They are kept in `schemas/v1alpha1/` (new) and served at `https://maku.build/schemas/v1alpha1/<name>.schema.json` from `website/static/schemas/`, which is copied by the docs build. The CRD-backed schemas (`Routine`, `Repository`, the fence's `mergePolicies` items) are extracted from controller-gen's `openAPIV3Schema` by `crd:gen` and held by `crd:check`. The fence's top level, its `hardening` block and the checks declaration are written by hand. Steering notes and upkeep prompts are Markdown, so they get no JSON Schema: the linter runs their existing rules (`steering.Validate`, `steering.go:44`; `upkeep.ValidatePrompt`, `upkeep/prompt.go:22-29`) | Warp's published schemas for `factory.yaml`. Rejects Warp's `schemaVersion` key: the fence's strict `Parse` (`fence.go:37`) would need a new key on every repository for no reader gain, and `agent-checks.yaml` already carries `version: 1` |
| D2 | **The Go parsers stay the authority; the schema is a published view held to them.** A shared corpus `schemas/testdata/<file>/{accept,refuse}/*.yaml` must get the same verdict from the schema (through `santhosh-tekuri/jsonschema/v6`, already `go.mod:18` and used by `internal/install/schema.go:22`) and from the parser. The harness's `agent_checks.validate` (`agent_checks.py:109`) runs the same `agent-checks` corpus in its own tests, so the Python and Go readers cannot drift | Rejected: generating a parser from the schema. Errors with a suggestion ("did you mean") and cross-field rules, such as a step timeout no longer than the file's, stay in code |
| D3 | **One validator package, `internal/factory/repofiles` (new)**: `Lint(files map[path][]byte, base map[path][]byte) []Finding`, covering the fence (`fence.Parse`, `mergepolicy` binding parse, `hardening.ParseRepositoryBlock`), steering notes, upkeep prompts, and a Go port of `agent_checks.validate` tied to the corpus (D2). `Finding{Path, Line, Code, Message}` uses a closed `Code` set. The CLI, the PR status and the fallback (D5) all call it | A single place, as `mergepolicy` is for bindings |
| D4 | **`maku repo lint [--base REF] [DIR]` (new)** checks every factory file under DIR (default the checkout) offline, with exit codes 0, 1 and 2. With `--base` it also prints what the change does: ownership gained, lost or moved; steering classes added or removed; checks steps removed or a `definedBy` widened. `maku config validate` (`maku_config.go:190`) stays the operator's verb for the factory config and its manifests, and it already validates `Routine` objects through `resources.Assemble` | Approvals' local check; the verb is `lint` to match the approval spec's D12 rename (`policy validate` → `policy lint`) |
| D5 | **`maku/config`, a commit status the factory App posts** on a pull request in an owned repository whose `ChangedFiles(base, head)` (`forge/github.go:1671`) touches a factory path. It reads the head's files with `FileAtCommit` (`github.go:1959`), validates them with the factory's own `repofiles` (trusted code), and diffs them against the base commit's files. It posts `success` or `failure` with the first finding (≤ 140 runes, `SetStatus`, `github.go:1273`), plus one `PostOnce` comment on the PR listing every finding. With `merge.configCheck: required` it posts on every new head, `success: no factory file changed` included, so a ruleset can require it | Warp's `warp/factory-config` PR check. Rejected: a GitHub Action, whose result the PR's own workflow file could forge. Rejected: a Checks API run, which needs a new App permission (same reasoning as approval D7) |
| D6 | **The last valid version stays in force, per file, from the default branch only.** Each fence pass and each triage read records the blob SHA of the newest *valid* version of each file in `Repository.status.config.lastValid[]`, persisted so a restart keeps it. When the current version is invalid, the fallback depends on the file: (a) **fence ownership**: the last valid owner stands. An absent file, or one naming another factory, still disowns at once: removing the file is a deliberate act. (b) **`mergePolicies`**: the last valid bindings are evaluated **in shadow only**; live merges wait, as the `ErrInvalid` path does today (`watch.go:318`). (c) **`hardening`**: unchanged, it already reads as the strictest policy. (d) **steering note, upkeep prompt**: the last valid blob is used, and the task records `Steering.SHA` of that blob with `fallback: true`. (e) **`agent-checks.yaml`**: the claim carries `checksCommit`, the commit where the last valid declaration was read. The harness reads the declaration from that commit when the default branch's fails `validate`, where today it treats the file as undeclared. Every fallback sets `ConfigValid=False` with the path and first finding, and counts it (Observability) | Warp's "last valid definition wins". **Rejects it for merging**: a typo in a tightening must not leave a wider live policy merging. Never a version from the agent's branch |
| D7 | **Split the `loops` cell into a reference section.** `reference/config.md:53` becomes a one-line summary linking a new `## Loops` section, with one sub-heading per group: row resolution and inheritance (WF10); `ask`/`plan`/`scope`/`review`; the loop policy (`stallSteps`, `continuations`, `judge`); `split`; `search`; `tests`; `models` and the public-alias rule; runtime caveats (`gatewayIdentity`, the meter). The schemas' `description` fields link to these anchors, and so do `## Steering` (`:270`) and `## The Routine CRD` (`:327`) | Research F10 |

### Onboarding (#14)

| # | Decision | Borrows / rejects |
|---|---|---|
| D8 | **`maku repo add --apply`** carries out today's written steps with the developer's `gh`, holding no maku credential. No App holds `administration` (`githubapps/apps.go:34`), so the ruleset can only be the developer's. In order: (1) **fence PR**: branch `maku/onboard-<factory>`, the fence committed through the contents API, PR opened or reused by branch name; (2) **ruleset**: POST, or PUT on a ruleset found by name, the logic `hack/demo/up.sh:241-253` already uses; a 403 prints the JSON and the command; (3) **GitOps PR**: with `--gitops-repo owner/name --gitops-path DIR [--gitops-branch B]`, `repository-<name>.yaml` is committed the same way; without them it is written under `--out` as today; (4) the two App install links are printed, since installation needs a browser consent; (5) `maku repo check` is run, or with `--wait DURATION` re-run until it passes. A plan is printed first and needs `--yes` or a typed confirmation. A re-run finds and updates what exists | Warp's environment setup agent is the benchmark for "one step"; **rejected as an agent**: every step is deterministic and runs as the person who owns the access |
| D9 | **The ruleset can require `maku/config`.** `--config-check required` writes `merge.configCheck: required` into the Repository and adds a second ruleset, `maku-config`, requiring the status with **no bypass for write roles**. The merge-gate ruleset bypasses those roles (`ruleset-merge-gate.json`), and the config check must hold for humans too | |
| D10 | **The demo stops assuming `ci`.** When `DEMO_CI_CHECK` is unset and the repository is not freshly created from the template, `up.sh` uses (a) the default branch's required checks, read as `requiredChecks` reads them (`maku_repo.go:113`), else (b) the single check run on the head and its App id, else (c) stops and lists the names it saw. The template's `ci` stays the default only for a repository it just created | Skills spec, trial 3 demo finding |

### Intake silent states (#3, intake half)

| # | Decision | Borrows / rejects |
|---|---|---|
| D11 | **Answer an unserved label once (#784).** A new leader-only runnable, `intake.Unserved`, runs every `poll.unserved` (default 10 m, `0` turns it off). It lists the factory App's installation repositories (`GET /app/installations`, `GET /installation/repositories`, new forge methods) and removes the served ones. Above `unserved.maxRepositories` (default 50) it turns itself off with one warning: an org-wide install. For each remaining repository it lists open issues carrying `unserved.label` (default `factory/ready`) and posts one `PostOnce` comment, scoped `unserved-<n>`: the repository is not served by factory `<name>`; ask the platform team to run `maku repo add owner/name`. It creates no Task and removes no label. The same answer covers a **served** repository whose fence is absent and has no last valid owner (`issues.go:257` today returns in silence). A fence naming another factory stays silent, because that factory answers | #784's acceptance. The warm-start spec's D2 rejects a label webhook (conditional polling instead), so this answer stays polled |
| D12 | **A closed issue ends a task that has no pull request (#811).** `IssueGone` (`github.go:662`) becomes `IssueState → {gone, closed, reason}` on the same read and the same 5-minute clock (`cancel.go:42`). `stopRequested` (`reconciler.go:807-824`) stops with the new reason `issue_closed` when the issue is closed and `status.pullRequest` is unset. `queued()` also reads the state once, *off the clock*, after `slotFree` admits a run and before the claim is made (`reconciler.go:1776`), which closes #811's window exactly. A task with a PR is not stopped: its room gets "issue closed; the pull request stays for a maintainer". A closed part stops only that part; a reopen revives nothing, and a new label starts a new generation | #811's expected behaviour |

### Triggers and steps (#15)

| # | Decision | Borrows / rejects |
|---|---|---|
| D13 | **Event triggers live on the binding, as `on:` beside `cron`** (`Repository.spec.routines[]`, `config.RoutineBinding`, `routines.go:216`). The upkeep routines design reserved that name (UP9). The kinds are polled, not pushed, and fire through `tickRoutines` (`intake/routines.go:223`). Every existing bound still holds: kill switch, fence, `maxOpenPRs`, cooldown, breaker, budget, mode | Cursor Automations' trigger catalogue, Ona's event automations. Rejects inbound GitHub webhooks for UP9's reason, as the warm-start spec's D2 does for labels |
| D14 | **`defaultBranchRed`**: the tick reads the default branch head's check runs (one call per bound repository). It fires once per (routine, first red head SHA) when the named checks (default `merge.verifyChecks`) fail on `consecutive` heads (1–3). It is skipped `monitor_owns` when the red head is a factory merge under the post-merge monitor, because the revert path owns that. Failing check names and run URLs go in the probe text; log excerpts are CI output, fenced as `actions-findings` text is (`RenderFindingsText`) | Cursor's "CI completed" trigger and failed-workflow triage template |
| D15 | **`runlore`**: before its default path, the RunLore intake (`runlore.go:61`) checks the bindings in the finding's repository. A binding whose `alerts` regular expressions match `alert_name` (`runlore.go:44`), with `confidence ≥ minConfidence`, starts that routine's task: the routine's prompt plus the finding, fenced, under its mode and caps, `source.kind: routine`. Otherwise today's path runs | Devin's trigger filter; **rejects its LLM filter**: matching is by regular expression only |
| D16 | **Deterministic `steps.pre` and `steps.post` on the `Routine`**, from GitOps only, at most 4 each, each with `run` (≤ 1024 chars) and `timeoutMinutes` (1–15). The claim carries them as `spec.routineSteps`, rendered into the pod as `AGENT_ROUTINE_STEPS` (JSON), the way `spec.search` becomes `AGENT_SEARCH=1` (`runctl/pod.go:253`). The harness runs them in the sandbox with the run's egress and token. **Pre** steps run before the model, and their output tail (≤ 4000 chars) is fenced into the brief as data. Exit 77 ends the task `NoOp` with no model call, the code `agent-checks` uses for skip. Any other non-zero exit ends the run `pre_step_failed`. **Post** steps run after the conversation ends and before the sandbox checks. Their changes are committed by the harness as `routine: <step>` with the run's trailer. A failure is reported as step `post:<name>` in `checks_result` and joins the one fix round (sandbox-checks D2) | Ona's "AI prompts with deterministic commands". Rejected: steps from a repository file, which would be a second command source beside `agent-checks.yaml` that the routine's owner does not review |
| D17 | **A Slack reaction is an intake door, not a routine trigger.** A linked member's reaction `reactionIntake.emoji` (default `maku`) on a message in a configured channel starts the mention flow with that message's text: a plan card in a thread under the message, and Confirm by the reactor only. `reaction_added` joins the broker's verified set (`chatproof.go:724`) and the adapter's (`events.go:85`). Unsigned transport follows SS4 as a mention does, since filing is not `forge.push`. The text may be someone else's, so it is treated as untrusted. A message already filed gets its room link back (dedup on the message id in `chat_threads`) | Cursor's emoji-reaction trigger; **rejects starting without Confirm** |

### Assumed, not put to the owner

| # | Assumption | Why |
|---|---|---|
| A1 | `maku/config` is advisory by default (`configCheck` unset) | Requiring it means a status on every head of every PR, a rate-limit cost the owner should opt into |
| A2 | A fence that stays invalid keeps its last valid owner indefinitely, not until `Stale` | A typo must not stop a working repository. The kill switch and deleting the file are the ways to stop |
| A3 | The harness fetches `checksCommit` with `git fetch --depth=1 origin <sha>`; if the fetch fails, the declaration is undeclared as today | GitHub serves a reachable commit by SHA; a blob alone is not fetchable on a partial clone |
| A4 | `unserved.label` is one factory-wide label | An unserved repository has no Repository and so no `triggerLabel` |
| A5 | The finding's text in a `runlore`-triggered task is fenced exactly as today's investigate brief fences it | One rule for RunLore text |
| A6 | `--apply` never merges the PRs it opens | A maintainer reads the fence and the Repository; merging is theirs |
| A7 | `on:` and `cron` may both be set; a binding needs at least one, or `mode: disabled` | A weekly sweep plus an event is a real pattern |

## Shapes

### Schemas and the `$schema` line

`maku repo add` writes the first line of each file so editors pick the schema up:

```yaml
# yaml-language-server: $schema=https://maku.build/schemas/v1alpha1/agent-factory.schema.json
factory: gcp-0
```

| Schema | Source | Held by |
|---|---|---|
| `agent-factory.schema.json` | hand-written top level; `mergePolicies.items` `$ref` to the Repository CRD's; `hardening` hand-written; `classes` as `"not": {}` with `ErrClassesRemoved`'s text (`mergepolicy/policy.go:38`) | corpus vs `fence.Parse` + `mergepolicy` |
| `agent-checks.schema.json` | hand-written (`version`, `timeoutMinutes`, `tools`, `definedBy`, `steps[≤32]` with `paths`, `ciOnly`, `tests`) | corpus vs Go port and `agent_checks.validate` |
| `routine.schema.json`, `repository.schema.json` | extracted from `config/crd/` by `crd:gen` | `crd:check` |

### Repository fields and status

```yaml
spec:
  merge:
    configCheck: required        # absent | advisory | required (D5, D9)
status:
  conditions:
    - type: ConfigValid          # new: False names path and first finding
  config:
    lastValid:                   # ≤ 64 entries: fence, steering/<class>.md, upkeep/<name>.md, agent-checks
      - {path: .github/agent-factory.yaml, blobSHA: 9f2c…, commit: 3a1e…, readAt: "2026-12-09T10:02:00Z"}
```

### Factory config

```yaml
poll:
  unserved: 10m                  # 0 turns it off (D11)
unserved:
  label: factory/ready
  maxRepositories: 50
```

### Routine and binding (D13–D16)

```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: Routine
metadata: {name: deps-refresh}
spec:
  defaultPrompt: "Update Go dependencies; fix what breaks."
  steps:
    pre:
      - {name: bump, run: "go get -u ./... && go mod tidy && git diff --quiet && exit 77 || exit 0", timeoutMinutes: 5}
    post:
      - {name: generate, run: "task gen", timeoutMinutes: 10}
---
# Repository.spec.routines[]
- name: deps-refresh
  mode: pr
  cron: "0 4 * * 1"
- name: main-red
  mode: draft
  on:
    - defaultBranchRed: {checks: [check], consecutive: 2}
- name: alert-triage
  mode: propose
  on:
    - runlore: {alerts: ['^KubePodCrashLooping$', '^Flux.*NotReady$'], minConfidence: 0.7}
```

Validation: `on[]` ≤ 4 entries, exactly one kind per entry. `alerts` compile as RE2, ≤ 8 entries.
`steps.*[].name` is unique and matches the agent-checks step name pattern. `steps` is refused on a
`propose` binding, which opens no branch.

### CLI

| Command | Does |
|---|---|
| `maku repo lint [--base REF] [--json] [DIR]` | D3/D4; exit 0 clean, 1 findings, 2 usage |
| `maku repo add … --apply [--yes] [--gitops-repo R --gitops-path P [--gitops-branch B]] [--config-check required] [--wait 15m]` | D8/D9; without `--apply`, today's behaviour, plus the `$schema` lines |
| `maku routine status` | gains the `ON` column and the last event-trigger fire |

### Slack (D17)

```yaml
providers:
  slack:
    channels:
      - id: C0123
        repositories: [Smana/maku]
        reactionIntake: {emoji: maku}   # absent: reactions do nothing (today)
```

## Security

- **Trusted inputs only.** `maku/config` is computed by the factory's validator, never by code from
  the PR. Its baseline is the base commit. Last-valid versions are default-branch blobs, recorded
  by SHA. Pre- and post-steps come from the `Routine` (GitOps), never from a file the agent can edit,
  and they run inside the sandbox with the run's own token and egress, so they gain no privilege.
- **No LLM verdict decides anything here.** Trigger filters are regular expressions and check
  names. `maku/config` is the output of a parser, and a fallback never merges live (D6b).
- **Fail closed where it widens.** Merge bindings fall back to shadow. `hardening` keeps its
  strictest reading. The unserved poll turns itself off above its cap.
- **Redaction.** A finding's message can echo a file's value, so `redact` runs on the PR comment,
  the condition message and log lines. Step output, CI excerpts and RunLore text are fenced
  as data in briefs.
- **No secret on argv.** `--apply` uses the developer's `gh`, and its token stays inside `gh`.
  Steps reach the run's token through the existing credential helper, never as a command argument.
- **The store stays append-only.** Reaction intake writes `chat_threads` and the replay fence
  through existing routes, and no grant widens.

## Observability

| Series (served as `maku_*`) | Labels | Where |
|---|---|---|
| `agent_factory_repository_config_invalid` (gauge) | `repository`, `file` (`fence`, `merge`, `steering`, `upkeep`, `checks`) | the fence pass and triage reads |
| `agent_factory_config_fallbacks_total` | `file` | each use of a last valid version |
| `agent_factory_config_checks_total` | `outcome` (`success`, `failure`, `error`) | the `maku/config` poster |
| `agent_factory_unserved_replies_total` | `outcome` (`replied`, `fence_missing`, `capped`, `error`) | `intake.Unserved` |
| `agent_factory_routine_runs_total` | gains `trigger` (`cron`, `manual`, `default_branch_red`, `runlore`) | existing (`fmetrics.go:747`) |
| `agent_factory_routine_skips_total` | gains reason `monitor_owns` | existing |
| `agent_factory_task_outcomes_total` | `stopped` with the new stop reason in the task span | existing |
| `rooms_chat_actions_total` | gains action `reaction_intake` | broker |

One alert in `charts/agent-factory/files/rules/factory.yaml`: `MakuFactoryConfigInvalid`,
`max by (repository, file) (maku_factory_repository_config_invalid) > 0` for 30 m, warning, with
`runbook_url` pointing to the new reference section. The task span gains `steering.fallback` and
`trigger`. Every label value is a closed set or comes from config.

## Tests

- `schemas` (table-driven): each corpus fixture gets the same verdict from the schema and the parser;
  `crd:check` fails on a stale extracted schema; the harness test runs the `agent-checks` corpus.
- `repofiles`: one case per finding code; `--base` blast radius (ownership moved, steps removed).
- `fence`: an invalid file keeps the last valid owner; absent or another factory disowns; restart
  restores it from status.
- `mergepolicy`: an invalid file after a valid one serves the old bindings in shadow, and
  `Authority` still returns `ErrInvalid` for a live merge.
- `reconciler` (fake forge, injected clock): steering and upkeep fallbacks record the blob; #811's
  timeline (closed in `Queued` → `issue_closed`, no claim; closed after the PR exists → no stop); the
  off-clock read in `queued()`.
- `intake`: `Unserved` answers once, skips served and other-factory repositories, turns off
  above the cap; `defaultBranchRed` fires once per first red head, honours `consecutive`, skips
  `monitor_owns`; RunLore routing by regex and confidence, falling back to today's path.
- `internal/app` (`httptest` as GitHub): `--apply` creates, then updates on a re-run; 403 on the
  ruleset prints the command; `--yes` required without a terminal.
- `harness`: pre-step 77 → `NoOp` without a model turn; a failing post step joins the fix round;
  `checksCommit` fallback; `AGENT_ROUTINE_STEPS` parsing caps.
- `chat/slack`, `humanapi`: a verified `reaction_added` opens a plan; a duplicate gets the room link;
  a bot's message and an unlinked reactor are ignored.
- `hack/demo/lib_test.sh`: check-name detection over the three cases.

## Rollout (each a mergeable PR)

1. **#811** (D12). S.
2. **#784** (D11). S.
3. **Reference split** (D7). S.
4. **Schemas + `repofiles` + `maku repo lint`** (D1–D4). M.
5. **`maku/config` status** (D5, D9's field). S.
6. **Last valid wins** (D6), condition, gauge, alert. M.
7. **Onboarding `--apply`** (D8, D9) and the demo's check detection (D10). M.
8. **`on:` triggers** (D13–D15). M.
9. **Routine steps** (D16): claim field, runctl, harness. M.
10. **Slack reaction intake** (D17). S.

Reader pages: `reference/config.md` (Loops section, `unserved`, `configCheck`), `use/repositories/onboard-a-repository.md`
(`--apply`), `make-a-repository-ready.md` (`$schema`, `maku repo lint`), `use/automation/upkeep-routines.md`
(`on:`, `steps`), `use/interfaces/slack.md` (reaction intake), `reference/cli.md`, `reference/metrics.md`,
`reference/alerts.md`, `concepts/factory.md` (last valid wins), `operate/upgrading.md`, `status.md`
(#784 and #811 rows).

## Open points

- Whether `maku/config` should also run `maku policy check`'s local diff evaluation (11-29 spec) on
  a fence PR that changes `mergePolicies`, or leave that to the policy page.
- Whether `maku repo add --apply` should also open a starter `.github/agent-checks.yaml` from
  `examples/agent-ready/` when the repository has none (`maku repo check`'s `checks_missing`).
- Whether a `defaultBranchRed` routine should wait for the post-merge monitor's verdict instead of
  skipping a factory merge's red head outright.
