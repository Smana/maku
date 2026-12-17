# Projects, phase 1: the Project object and its poller: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** With `projects.label` set, the factory's leader mirrors every GitHub umbrella issue of the repositories it serves and owns, with its sub-issue tree, the tasks working on each member and their pull requests, into one `Project` object per umbrella, and refuses the trigger label on an umbrella. With the key unset nothing changes and nothing is read.

**Architecture:** A new namespaced kind `Project` (`api/factory/v1alpha1`) whose status is the mirror. A new package `internal/factory/project` holds a leader-only `Poller` (a `manager.Runnable`, the same lifecycle as `intake.IssuePoller`): it lists the labelled issues per repository through the forge's existing conditional `Labeled`, walks each tree breadth-first with a new conditional REST read `SubIssues`, joins members to Tasks from one namespace-wide cached List, reads linked pull requests through a new GraphQL read for members no task works on, and writes a status only when it changed. The walk, the join and the write rule are pure functions; the Poller does the I/O. Intake gains one refusal, `project_umbrella`. No Task or Room field or label is added, and the broker is not touched.

**Tech Stack:** Go 1.27.4 (stdlib `testing`, controller-runtime v0.25.3 fake client, `forgetest.Fake`), go-github v92, `shurcooL/githubv4`, kubebuilder CRD generation (`task crd:gen`), OpenTelemetry metrics behind the Prometheus exporter, Helm charts (`charts/agent-factory-crds`, `charts/maku-factory`, `charts/agent-factory`), Hugo reader pages (`website/content/docs`).

**Spec:** [`docs/superpowers/specs/2026-12-16-projects-design.md`](../specs/2026-12-16-projects-design.md), phase 1 only: the `Project` kind, the project poller, the intake refusal, the config keys, the metrics and the factory chart. The broker's read model, the web UI, handoff, the CLI and MCP are other plans; they consume the names in "Cross-plan contract" below, which must not be renamed.

## Global Constraints

- TDD: the failing test first, then the least code that passes it. `go test` always with `-race -count=1`.
- stdlib `testing` only: no testify, gomock or mockery; hand-written fakes; table-driven `t.Run` with behaviour names. HTTP doubles are `httptest`; the Poller's cluster is controller-runtime's fake client; GitHub is `forgetest.Fake`, one per repository.
- `task check` must exit 0 before each PR (Docker running for the store tests). Lint through `task lint`, never a bare `golangci-lint run`. This laptop runs out of memory under parallel suites: run one `go test` package at a time while iterating, and `task check` once per PR with nothing else running.
- Every new `.go` file starts with `// SPDX-License-Identifier: Apache-2.0`.
- `log/slog` injected only; `ctx context.Context` first; errors wrap with `%w`; injectable clock (`Poller.Now`); no `time.Sleep` outside tests: wait on `select` over `ctx.Done()` and a ticker. No goroutine is added: the Poller is one `manager.Runnable`, and one pass is sequential.
- Interfaces belong to the consumer: `project.Forge` lists the five forge methods the Poller calls and nothing else.
- A CRD type change is followed by `task crd:gen`, and the regenerated files are committed (`crd:check`): `config/crd/`, `charts/agent-factory-crds/files/`, `api/factory/v1alpha1/zz_generated.deepcopy.go`, `internal/factory/config/zz_generated.deepcopy.go`.
- Metrics are created as `agent_factory_*` in Go and served as `maku_factory_*`; reader pages and charts use the `maku_factory_*` names only (`task names`). Label values are closed sets: never a project id, a repository or an issue number.
- Nothing from GitHub that could carry issue text reaches a condition message, a metric label or a span. A `Project` status stores titles and URLs, bounded and stripped of control characters; a member in a repository this factory does not serve is counted and nothing of it is stored.
- No new Task or Room field or label. No broker, web or CLI change. The only new config keys are `projects.label` and `poll.projects`.
- Reader pages pass `task docs`: no design decision ids, no per-row status tags, no dead links, and none of the banned vocabulary ("harness profile", "capability profile", "egress profile", "trio"). They pass `task names`: no pre-rebrand name outside Go.
- One branch and one PR per slice, in the order below. Each PR title and body in English; Conventional Commits; **no `Co-Authored-By` trailer and no "Generated with" line**.
- Never run a command with `HOME=...` or `env -i`.

### PR slices

| PR | Branch | Tasks | Title |
|---|---|---|---|
| 1 | `feat/projects-kind` | 1, 2 | `feat(api): add the Project kind` |
| 2 | `feat/projects-config` | 3 | `feat(factory): add projects.label and poll.projects` |
| 3 | `feat/projects-forge` | 4, 5 | `feat(forge): read sub-issues and linked pull requests` |
| 4 | `feat/projects-poller` | 6, 7, 8, 9, 10, 11 | `feat(factory): mirror umbrella issues into Projects` |
| 5 | `feat/projects-intake-refusal` | 12 | `feat(intake): refuse the trigger label on a project's umbrella` |
| 6 | `docs/projects-reference` | 13 | `docs(website): the Project CRD reference` |

PR 2 and PR 3 depend on nothing but `main`; PR 4 needs 1, 2 and 3 merged; PR 5 needs 2; PR 6 needs 4. Each task ends in a commit; each PR ends with `task check` exit 0.

### Cross-plan contract (fixed: other plans consume these names)

```go
// api/factory/v1alpha1/project_types.go
type ProjectSpec struct { Repository string `json:"repository"`; Issue int32 `json:"issue"` }
const ( ProjectOpen = "open"; ProjectClosed = "closed" )
const ConditionProjectSynced = "Synced"
type ProjectStatus struct { Title, URL, State string; ClosedAt, ObservedAt *metav1.Time; Members []ProjectMember; Unserved, Truncated int32; Conditions []metav1.Condition }
type ProjectMember struct { Repository string; Issue int32; Title, URL, State, StateReason, Project string; Tasks []ProjectTask; PullRequests []ProjectPullRequest }
type ProjectTask struct { Name string; CostMicroUSD int64; Ended bool }
type ProjectPullRequest struct { Repository string; Number int32; State, URL string }

// internal/factory/taskid
func ProjectKey(repo string, issue int) string // "github:project:<repo>#<n>"; a Project is named taskid.Name(ProjectKey(...))

// internal/factory/config
type Projects struct { Label string `json:"label,omitempty"` }
func (p Projects) Enabled() bool
// Config.Projects Projects `json:"projects,omitzero"`; Poll.Projects *Duration `json:"projects,omitempty"`
func (p Poll) ProjectsInterval() time.Duration // 60s unless set

// internal/factory/project
const ( MaxOpenProjects = 20; MaxMembers = 100; MaxDepth = 8; ClosedRetention = 30 * 24 * time.Hour; LinkedPRFloor = 10 * time.Minute )
```

Three more names other plans rely on, each an explicit step below:

- **`global.projects.label`** is the one Helm value shared across charts. Under the umbrella (`charts/agent-factory`) it sets the factory's `projects.label`: `charts/maku-factory` reads `.Values.global.projects.label` as the default of its own `config.projects.label`, which stays the standalone chart's key and wins when both are set. Phase 2 derives the broker's `human.projects.enabled` from the same value in `charts/maku` (Task 3, Steps 8 to 10).
- **`Project` and `ProjectList` are registered in `addKnownTypes`** (`api/factory/v1alpha1/groupversion_info.go`), so any client built on `v1alpha1.AddToScheme` reads them (Task 2, Step 4; pinned by `TestAddToSchemeRegistersProjectKinds`).
- **Stored titles are cut to the CRD's 256 characters** before any write: the umbrella's, each member's and each coordination child's go through `clip(title, maxTitle)` (Task 6 `tree.go`, Task 10 `poller.go`; pinned by `TestWalkBoundsGitHubsText` and `TestPollTruncatesTitlesToTheCRDBound`). A reader of a `Project` never needs to truncate, only to escape.

The contract is met exactly. Two additions sit beside it, both additive: the `Synced` condition's reason constants (`ReasonProjectSynced`, `ReasonProjectGitHubUnavailable`, `ReasonProjectUnserved`, `ReasonProjectOverLimit`) in `project_types.go`, and the print column `Title` in place of a member count (a count is not a JSONPath a print column can evaluate).

---

## Verified before planning (read at `2f82a2a1`)

| Question | Answer |
|---|---|
| How the leader runs its pollers | `runFactory` `internal/app/factory.go:346`. Runnables are collected in `var runnables []manager.Runnable` `:847` and added to the manager in the loop at `:949-979`. The manager is built with `LeaderElection: true` (`factoryManagerOptions` `:1369-1395`); a runnable is leader-only by answering `NeedLeaderElection() bool { return true }` (`intake/pollers.go:39`, `intake/issues.go:163`). |
| The issue poller's shape, to mirror | `IssuePoller` `internal/factory/intake/issues.go:93-142`: consumer-side `issueForge` `:62-80`, `Cfg config.Source` (`Current() *Config`, `config/live.go:13`), `Owned func(string) bool`, `Ticker func(d time.Duration) (c <-chan time.Time, stop func())` `:124-125`. `Start` `:197-227` reads the period once, polls at once, then `select`s on `ctx.Done()` and the ticker. `Poll` `:235-292` returns early when `!p.Owned(repository)` `:257`, then lists `p.Forge.Labeled(ctx, TriggerLabel)` `:266`. |
| How a forge for a given repository is obtained | `conns := newRepoConns(log)` `internal/app/factory.go:425`; `(*repoConns).names()` `internal/app/factory_repos.go:190` is the served repositories in the config's order and spelling; `(*repoConns).get(name)` `:196` is case-insensitive and answers a `repoConn` whose `gh` is the `*forge.GitHub` (`:33`). The RunLore intake already takes a per-repository lookup, answering "a nil interface, never a typed-nil `*forge.GitHub`" (`factory.go:906-912`). The issue pollers are built per repository from the same `conns.get` (`:855-867`). |
| The ownership fence | `fenced := &fence.Fence{...}` `internal/app/factory.go:498`; `(*Fence).Owned(repository string) bool` `internal/factory/fence/fence.go:117`; passed as `Owned: fenced.Owned` to every poller (`factory.go:862`). |
| Which client reads what | The manager's cache holds only the kinds in `cache.ByObject` (`factoryManagerOptions` `:1369-1395`: Task, Room, a name-selected ConfigMap, the run kind and the config kinds), and `servedKinds` `:1105` notes that "a ByObject entry for a kind with no CRD fails the manager's construction". An uncached client already exists: `ledgers, err := client.New(mgr.GetConfig(), client.Options{Scheme: mgr.GetScheme()})` `:450`. Tasks are listed from `mgr.GetClient()`. |
| `Labeled`, the conditional list | `(*GitHub).Labeled` `internal/factory/forge/github.go:187-245`: a raw `g.rest.NewRequest` GET `repos/{o}/{r}/issues?state=open&labels=<label>&per_page=100`, `If-None-Match` from a per-(label, state) cache under `labeledMu`, a 304 answered from the cache before the error check, the cache entry dropped on any error. One page only. It builds `Item{Number, PullRequest}` `:234` and drops the title and URL the list carries. `forge.Item` `forge/forge.go:115-118`. |
| The forge's two clients | `GitHub` struct `github.go:62-75`: `rest *github.Client`, `v4 *githubv4.Client`. GraphQL queries are anonymous structs with `graphql:"..."` tags and `g.vars(number)` `:1120-1126` (`owner`, `name`, `number`), run with `g.v4.Query`, then `g.mark(err)` and `wrap("...", err)`: see `Issue` `:1130-1185`. |
| Other forge reads used | `IssueState` `github.go:727-741` (REST `Issues.Get`; 404 or 410 is `Gone`, never an error) answers `IssueStatus{Gone, Closed, Reason}` `:719-723`, compared with `!=` in `github_test.go:2845-2856`, so a new field must stay comparable. `restIssue` `:534-542`. `AddSubIssue` `:695-699` (the splitter links parts as sub-issues, `reconciler/split.go:475`). `Issue` (GraphQL) answers `forge.Issue` `forge.go:155-177` with `Title`, `URL`, `State` (`OPEN`/`CLOSED`), `StateReason`, `ClosedAt`, `Labels`. |
| go-github v92 and sub-issues | `go.mod:9` pins `github.com/google/go-github/v92 v92.0.0`. `SubIssueService.ListByIssue(ctx, owner, repo, issueNumber int64, opts *ListOptions) ([]*SubIssue, *Response, error)` exists (`github/sub_issue.go:74`), but it cannot send `If-None-Match`, and `type SubIssue Issue` (`:27`) is a defined type without `Issue`'s accessors. `github.Issue` carries `RepositoryURL` and `ParentIssueURL` (`github/issues.go:73-74`) and `SubIssuesSummary{Total, Completed, PercentCompleted}`, with `GetRepositoryURL`, `GetUpdatedAt`, `GetStateReason`, `GetHTMLURL` and `SubIssuesSummary.GetTotal`. So `SubIssues` is a raw conditional request decoded into `[]*github.Issue`, as `Labeled` is. No typed call exists for `closedByPullRequestsReferences`: it is a GraphQL query. |
| The forge's test style | `connectToMux(t, mux)` `internal/factory/forge/issuesprobe_test.go:21`: a TLS `httptest` server, repository `owner/repo`, a static token; GraphQL is `POST /graphql`. |
| The forge fake | `forgetest.Fake` `internal/factory/forge/forgetest/fake.go`: one per repository; `NewFake` `:147`, `SetLabeled` `:158`, `SetIssue` `:172`, `Labeled` `:240`, `Issue` `:294`, `DeleteIssue` `:685`, `IssueState` `:697-707`, `Calls()` `:773`. `FailSubIssues` `:620` already exists and fails `AddSubIssue`, so the new switch is named `FailSubIssueLists`. `fake_test.go:17-35` pins the fake to an `api` interface. |
| How Tasks point at issues | `TaskSpec.Repository` `api/factory/v1alpha1/task_types.go:102-104` (pattern `^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`, max 140), `TaskSpec.Issue int` `:106-108`, label `LabelIssue = "agents.ogenki.io/issue"` (`task_phases.go`). A fix task carries its issue: `Repository: t.Spec.Repository, Issue: t.Spec.Issue` (`reconciler/report.go:93-112`). A review task has no issue: `Source.Kind: "review"`, `Source.Ref: "<repo>#<pr>"` (`intake/reviews.go:126-146`). A coordination child carries its own repository and issue and `Spec.CoordinationParent{Task, PlanVersion, ChildID}` (`task_types.go:192`, `coordination_types.go:221-231`, `coordination/child.go:41-45`); an integration task has `Spec.Kind == "integration"` (`coordination_types.go:15-16`). Coordination children are not GitHub sub-issues (`coordination/filing.go:37-42`). |
| Cost, pull request and end of a Task | `status.usage.costMicroUSD` (`Usage` `task_types.go:1449-1458`, a value field `:698`); `status.pullRequest *PullRequestRef` `:689`, with `Number`, `URL`, `MergeCommitSHA`, `MergedAt`, and **no state field** (`:1336-1430`); `TerminalPhase(p string) bool` `task_phases.go:139` (Rejected, NoOp, Done, Reverted, Closed, Stopped; Escalated is not terminal); phases `:13-33`. |
| Intake's refusal path | `(*IssuePoller).one` `intake/issues.go:365-530` reads `iss, err := p.Forge.Issue(ctx, n)` at `:418`, then the coordination check `:422-425`, then `edited_after_label` `:426`. `refuse` `:617-622` posts once (`narrate.Refused`, key `refused-<reason>-<unix of the label event>`, `narrate/narrate.go:1125-1128`) and removes the trigger label. A reason constant in intake: `reasonCoordinationParent` `intake/coordination.go:24`. |
| Where reason codes are registered | `table map[string]Words{Short, Long, Next}` in `internal/factory/reasons/reasons.go` (`coordination_parent` `:70`, `prompt_invalid` `:177`); `For` `:269` falls back to the code itself; `reasons_test.go:11-28` bounds `Short` to 40 runes. `hack/gen-reasons.go` writes every code into `web/src/reasons.ts` (`:53`) and the merge-policy table; `hack/docs.sh:15` runs it, so `task docs` regenerates and `ui:check` (`taskfile.yaml:394-396`) fails until `internal/humanapi/ui/dist/` is rebuilt (`task ui:build`). The reader's refusal table: `website/content/docs/use/workflow/when-things-go-wrong.md:61-73`. |
| A counter and a gauge in fmetrics | Fields on `Set` (`fmetrics.go:212`, `skillRequests` `:252`, `mergeGateRequired metric.Int64Gauge` `:222`); registration in `New` (`:481-483` gauge, `:557-559` counter); a nil-safe closed-label method `SkillRequest` `:1646-1652` with `oneOf` `:173`; the gauge's `Record` `:1261`. Test rig `rig(t, c, leader)` `fmetrics_test.go:42`, assertions on the scrape body (`skills_test.go:16-40`). `hack/names.sh` reads instrument names from Go and refuses `agent_factory_*` outside Go; it needs no edit. |
| The config file | `Config.Poll` `internal/factory/config/config.go:129`, `Config.Unserved` `:130`; `Poll` struct `:690-695` with `Unserved *Duration` and `UnservedInterval` `:698-703`; defaults in `ApplyDefaults` `:1982-1990`; `Validate` `:2185`, the poll and unserved checks `:2270-2282`; strict decode in `Parse`; `Hash` is the sha256 of the parsed bytes `:2086-2087`, so a new key changes it with no code. `Repository.TriggerLabel` `:420` is checked only as required (`:2575`): **no charset rule exists for a label**. The Repository CRD bounds it at 50 (`factoryconfig_types.go:182-183`). |
| Config from the `Factory` object | `FactorySpec` `api/factory/v1alpha1/factoryconfig_types.go:67-115` embeds config blocks as `config.X json:"x,omitzero"`; `coordination` is not among them. `resources.Assemble` overlays every spec key on the file's (`internal/factory/resources/assemble.go:412-437`: `default: m[k] = v`); `CatalogueKeys` `:81` are the keys the file loses. Test helpers: `file(t)`, `refused(r, kind, name)`, `fileCatalogue(t)` (`assemble_test.go:17`, `:72`, `:458`). `task crd:gen` runs controller-gen over `./api/...` and `./internal/factory/config/...` (`taskfile.yaml:117-130`). |
| Where CRDs ship | `task crd:gen` copies `config/crd/maku.ogenki.io_*.yaml` into `charts/agent-factory-crds/files/`; that chart's template globs `files/*.yaml`. `charts/agent-factory-crds/tests/render.sh` pins the list at `:14` and the count 7 at `:64` and `:75`; `README.md:3` and `Chart.yaml:3` name the seven kinds. `charts/maku-factory` ships no CRD. `hack/gen-schemas.go` writes editor schemas for Routine and Repository only. |
| The factory chart | `charts/maku-factory/templates/rbac.yaml:12-24`: the Role `agent-factory` (tasks, tasks/status, the config kinds and their status). `values.yaml:92-96`: `config: {}` rendered verbatim. `values.schema.json:8-20`: `config` is `additionalProperties: true` with `skillScan` typed. `tests/render.sh`: helpers `ykind` `:16-18`, `ynone`, `refuse` `:198-206`; RBAC assertions `:117-119`. `task install:schemas` copies the schema into `internal/install/schema/` and `chart:check` diffs it (`taskfile.yaml:150-158`). The umbrella `charts/agent-factory` renders the factory's Role into two goldens (`tests/golden/demo.yaml`, `tests/golden/production-cnref-like.yaml`), rewritten by `UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh` (`tests/render.sh:48-55`, `:256-272`). The shared ClusterRole `maku-viewer` (`charts/agent-factory-crds/templates/clusterroles.yaml:60-71`) reads the four config kinds and not Tasks. |
| Helm globals | The umbrella `charts/agent-factory` depends on `maku` and `maku-factory` (`Chart.yaml:8-16`) and already carries one shared block, `global.slack` (`values.yaml:16-29`), typed in `values.schema.json:24-32` (`global` itself allows other keys); `charts/maku` reads it with `dig ... (.Values.global \| default dict)` (`templates/_helpers.tpl:363-364`). `charts/maku-factory` reads no global yet; its top-level schema allows the key (`additionalProperties: true`). Its config is built in `templates/configmap.yaml` as `$cfg := deepCopy .Values.config`, amended by chart values, then rendered `tpl (toYaml $cfg)`. Umbrella tests: `tests/render.sh:266-272` renders `tests/values-cnref-like.yaml` (factory on) into `$out`; `tests/schema.sh:19-26` has `rejects NAME WANT ARGS...`, and `:50` shows this Helm's wording, `additional properties 'bogus' not allowed`. |
| CRD test helpers | `readCRD(t, plural)` `api/factory/v1alpha1/factoryconfig_crd_test.go:14`; `bounded(t, path, s)` `task_crd_test.go:86-111` (a string needs `maxLength` unless it is an enum or a `date-time`; a list needs `maxItems`); `startAdmission(t)`, `(*admission).create`, `edit(t, manifest, name, set)` `mergepolicy_crd_test.go:73-148` (envtest; skipped without `KUBEBUILDER_ASSETS`, which `task test` sets with `go tool setup-envtest use -p path 1.36.x`, `taskfile.yaml:87-88`); `curlyquotes_test.go:16-20` lists the files with CEL. No `shortName` exists in `api/` yet. |
| The reconciler-style double | `fake.NewClientBuilder().WithScheme(s).WithStatusSubresource(&v1alpha1.Task{}).WithObjects(objs...).Build()` (`intake/issues_test.go:68-82`); objects given to `WithObjects` keep their status. |
| Reader pages | `website/content/docs/reference/config.md:38-39` (the `poll` and `unserved` rows of the Keys table); `reference/metrics.md:124` (`## Factory metrics`, `skill_requests_total` row `:178`); `reference/task-crd.md` and `room-crd.md` (a CRD page's shape: front matter `title`, `weight`, `description`, `diataxis: reference`); `reference/_index.md` ("Configuration & CRDs" table); `operate/upgrading.md` (`## Contents` `:14`, topic sections such as `:375`); package maps in `AGENTS.md:224` (`CLAUDE.md` is a symlink to it) and `website/content/docs/reference/components.md:194`. |

The code in this plan was type-checked against the module at `2f82a2a1` (a build overlay, nothing written to the repository). No test was run: the expected results in the steps are reasoned, not observed.

## Spec deviations (whole plan)

1. **The CRD ships in `charts/agent-factory-crds`, not `charts/maku-factory`.** The spec says the factory chart ships it; every factory CRD ships from the CRD chart, filled by `task crd:gen`. The factory chart gains the RBAC and a schema entry only. Upgrade order is the existing one: CRDs first.
2. **`projects.label` gets its own validation.** The brief asked for "the label charset rule used for trigger labels"; there is none (`triggerLabel` is only required). The rule here: at most 50 characters (GitHub's and the Repository CRD's bound), no leading or trailing space, no comma (the REST `labels=` filter separates labels with commas), and not equal, case ignored, to any repository's `triggerLabel`.
3. **`observedAt` moves every second pass, not every pass.** A status is written when the mirror changed, or when `observedAt` is at least 1.5 periods old; `observedAt` is set on every write and only then. An unchanged project therefore costs one write every two periods instead of one per period. Consequence for phase 2: "stale" must mean older than **three** poll periods, not the spec's two, or an unchanged project would flicker.
4. **The umbrella is read from the labelled list and from REST, not GraphQL.** `forge.Item` gains `Title` and `URL`, which the list already returns, so an open umbrella costs no read of its own. Retiring costs the one read the spec allows, `IssueState` (REST), which gains `ClosedAt`.
5. **A closing project gets one last mirror.** When the one retire read says closed, the tree is walked once more before `state: closed` is written, so the frozen mirror shows the members as they were at closing. If that walk fails the project stays open with `Synced=False` and the next pass retries. After that a closed project is never read again.
6. **A full labelled page proves nothing.** `Labeled` reads one page of 100. When a repository's page is full and a stored Project's umbrella is not on it and is still open, the Project is kept with `Synced=False, reason over_limit` instead of being deleted as "label removed". With at most 20 projects mirrored this only matters to a repository with 100 or more labelled umbrellas.
7. **Which projects win the bound.** "Lowest issue numbers win" is made deterministic across repositories: candidates are ordered by repository name (lowercased), then issue number, and the first 20 are mirrored. A Project already stored that falls past the bound keeps its last mirror with `Synced=False, reason over_limit`; it is not deleted.
8. **Pull request state is derived.** A Task records no pull request state. The mirror reads `merged` when the Task records a merge (`mergedAt` or `mergeCommitSHA`) or is in a phase past its merge (Merged, Verifying, Done, Reverted), `closed` when the Task ended `Closed`, `open` otherwise.
9. **Coordination children cost one GraphQL read each, at most every 10 minutes.** They are not sub-issues on GitHub, so their title, URL and state come from the existing `Issue` read through their own repository's forge, cached by the Poller. A child's row can lag GitHub by 10 minutes.
10. **Linked pull request reads are bounded per pass and stop for closed members.** At the design's bounds (20 projects of 100 members, none with a task) "at least every 10 minutes" would be 12,000 GraphQL reads an hour, more than an installation's budget. So: at most 60 such reads per pass (the rest wait for the next passes), and a closed member is read again only when its `updated_at` moves. Past 600 open members without a task the 10-minute lag grows; a restart refills the cache over a few passes instead of in one burst.
11. **A failed linked-pull-request read does not fail the project.** It keeps the last known pull requests, is retried after the floor, and is logged once per pass as a count. Only the tree walk (sub-issues) failing sets `Synced=False`: whether an installation token may read `closedByPullRequestsReferences` is not yet verified (the spec's probe list), and that must not blank every project.
12. **`Truncated` is a lower bound.** Members past the hundredth are counted but not descended, so their own sub-issues are not counted.
13. **Turning the feature off leaves the objects.** With `projects.label` unset the Poller reads and writes nothing, so existing Projects stay as they were. An operator who turns projects off deletes them (`kubectl delete projects --all`).
14. **No shared ClusterRole reads Projects.** `maku-viewer` aggregates into `view` and deliberately leaves Tasks out; a Project's status holds issue titles of private repositories, so it stays out too. `kubectl get projects` needs a Role the operator grants.
15. **The period is read at start.** Like `poll.issues`, a changed `poll.projects` applies at the next leader start; `projects.label` is read every pass.

## File structure

| File | Responsibility |
|---|---|
| `internal/factory/taskid/taskid.go` (modify) | `ProjectKey` |
| `api/factory/v1alpha1/project_types.go` (create) | the `Project` kind, its constants and markers |
| `api/factory/v1alpha1/groupversion_info.go`, `curlyquotes_test.go` (modify) | registration; the CEL quote check |
| `api/factory/v1alpha1/project_crd_test.go` (create) | scheme, CRD shape, bounds, admission |
| `config/crd/maku.ogenki.io_projects.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_projects.yaml`, `zz_generated.deepcopy.go` (generated) | `task crd:gen` |
| `charts/agent-factory-crds/tests/render.sh`, `README.md`, `Chart.yaml` (modify) | eight CRDs |
| `internal/factory/config/projects.go` (create), `config.go` (modify) | `Projects`, `Poll.Projects`, defaults, validation |
| `api/factory/v1alpha1/factoryconfig_types.go` (modify) | `FactorySpec.Projects` |
| `internal/factory/forge/subissues.go` (create), `github.go`, `forge.go` (modify) | `SubIssues`, `LinkedPullRequests`, `Item.Title/URL`, `IssueStatus.ClosedAt` |
| `internal/factory/forge/forgetest/subissues.go` (create), `fake.go` (modify) | the fake's new reads and failure switches |
| `internal/factory/project/doc.go` | package contract, the five exported bounds |
| `internal/factory/project/tree.go` | the pure breadth-first walk, text bounds |
| `internal/factory/project/join.go` | the pure join: tasks, cost, pull requests, coordination children |
| `internal/factory/project/status.go` | the pure write rule and the `Synced` condition |
| `internal/factory/project/poller.go` | `Forge`, `Poller`: discover, create, mirror, revive, retire, bounds |
| `internal/factory/fmetrics/projects.go` (create), `fmetrics.go` (modify) | the gauge and the counter |
| `internal/app/factory_projects.go` (create), `factory.go` (modify) | wiring |
| `charts/maku-factory/templates/configmap.yaml`, `templates/rbac.yaml`, `values.schema.json`, `values.yaml`, `tests/render.sh` (modify) | `global.projects.label` as the default of `config.projects.label`, RBAC, schema, tests |
| `charts/agent-factory/values.yaml`, `values.schema.json`, `tests/render.sh`, `tests/schema.sh` (modify) | the umbrella's `global.projects.label` |
| `internal/factory/intake/projects.go` (create), `issues.go` (modify) | the `project_umbrella` refusal |
| `internal/factory/reasons/reasons.go` (modify), `web/src/reasons.ts`, `internal/humanapi/ui/dist/` (generated) | the reason's words |
| `website/content/docs/reference/project-crd.md` (create) and five reader pages (modify), `AGENTS.md` | reader docs, package map |

How a pass flows:

```mermaid
flowchart TD
  start([every poll.projects, leader only]) --> off{projects.label set?}
  off -- no --> done([nothing read])
  off -- yes --> list[List Projects, uncached<br/>List Tasks, cached]
  list --> disc[per owned repository:<br/>Labeled projects.label, conditional]
  disc --> sort[order by repository, issue<br/>keep 20, refuse the rest]
  sort --> sync[per kept umbrella:<br/>create if new, walk SubIssues breadth-first,<br/>add coordination children, join Tasks,<br/>linked pull requests for task-less members]
  sync --> write{mirror changed, or<br/>observedAt 1.5 periods old?}
  write -- yes --> status[status update, Synced=True]
  write -- no --> skip[no write]
  sort --> retire[per stored Project not listed:<br/>closed: delete after 30 days<br/>open: one IssueState read]
  retire --> r1[gone or label removed: delete]
  retire --> r2[closed: last mirror, state closed]
  status --> gauge[projects gauge, sync counter]
  skip --> gauge
  r1 --> gauge
  r2 --> gauge
```

---

## Task 1: `taskid.ProjectKey`

**Files:**
- Modify: `internal/factory/taskid/taskid.go:52` (insert before `SplitKey`)
- Test: `internal/factory/taskid/projectkey_test.go` (create)

**Interfaces:**
- Consumes: `taskid.Name(key string) string` (`taskid.go:19`), `taskid.IssueKey` (`:37`).
- Produces: `func ProjectKey(repo string, issue int) string`, the string `"github:project:<repo>#<n>"`. A Project's name, and the project's id everywhere, is `taskid.Name(taskid.ProjectKey(repo, issue))`. Pinned: `acme/platform#412` is `zrhrt6hq`.

- [ ] **Before Step 1: branch.** PR 1 starts from an up-to-date `main`.

```bash
git switch main && git pull --ff-only && git switch -c feat/projects-kind
```

- [ ] **Step 1: Write the failing test** `internal/factory/taskid/projectkey_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package taskid

import "testing"

// A project's id is in URLs, arguments and other objects' status: pinned, as every name is.
func TestProjectKeyIsPinned(t *testing.T) {
	for name, tc := range map[string]struct {
		repo    string
		issue   int
		key, id string
	}{
		"the umbrella's repository and number": {"acme/platform", 412, "github:project:acme/platform#412", "zrhrt6hq"},
		"another repository, another id":       {"Smana/cloud-native-ref", 2112, "github:project:Smana/cloud-native-ref#2112", "peu4fog3"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := ProjectKey(tc.repo, tc.issue); got != tc.key || Name(got) != tc.id {
				t.Fatalf("ProjectKey = %q, Name = %q, want %q and %q", got, Name(got), tc.key, tc.id)
			}
		})
	}
	// An umbrella and a task on the same issue never share a name.
	if Name(ProjectKey("acme/platform", 412)) == Name(IssueKey("acme/platform", 412, 1)) {
		t.Fatal("a project and its issue's task share a name")
	}
}
```

- [ ] **Step 2: Run it and see it fail**

```bash
go test -race -count=1 ./internal/factory/taskid/ -run TestProjectKeyIsPinned
```

Expected: FAIL to build, `undefined: ProjectKey`.

- [ ] **Step 3: Add the key** in `internal/factory/taskid/taskid.go`:

```diff
--- a/internal/factory/taskid/taskid.go
+++ b/internal/factory/taskid/taskid.go
@@ -48,6 +48,12 @@
 	return fmt.Sprintf("github:fix:%s#%d:%s", repo, issue, reportTask)
 }
 
+// ProjectKey is a project's key: its umbrella issue. A Project is named Name(ProjectKey(...)), and
+// that name is the project's id in every URL and argument, so the format never changes.
+func ProjectKey(repo string, issue int) string {
+	return fmt.Sprintf("github:project:%s#%d", repo, issue)
+}
+
 // SplitKey keys a split's part k (splitter design SL7): one Task per part of a parent, whatever replays.
 func SplitKey(parent string, k int) string { return fmt.Sprintf("split:%s/%d", parent, k) }
 
```

- [ ] **Step 4: Run the package's tests**

```bash
go test -race -count=1 ./internal/factory/taskid/
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/taskid
git commit -m "feat(taskid): add the project key"
```

---

## Task 2: The `Project` kind, its CRD and the CRD chart

**Files:**
- Create: `api/factory/v1alpha1/project_types.go`
- Modify: `api/factory/v1alpha1/groupversion_info.go:27`, `api/factory/v1alpha1/curlyquotes_test.go:16-20`
- Test: `api/factory/v1alpha1/project_crd_test.go` (create)
- Regenerate (`task crd:gen`): `config/crd/maku.ogenki.io_projects.yaml`, `charts/agent-factory-crds/files/maku.ogenki.io_projects.yaml`, `api/factory/v1alpha1/zz_generated.deepcopy.go`
- Modify: `charts/agent-factory-crds/tests/render.sh:4,14,61,64,72,75`, `charts/agent-factory-crds/README.md:3-4`, `charts/agent-factory-crds/Chart.yaml:3`

**Interfaces:**
- Consumes: the CRD test helpers `readCRD`, `messages`, `bounded`, `startAdmission`, `(*admission).create`, `(*admission).object`, `edit` (same package).
- Produces: the whole cross-plan contract's API half: `Project`, `ProjectList`, `ProjectSpec`, `ProjectStatus`, `ProjectMember`, `ProjectTask`, `ProjectPullRequest`, `ProjectOpen`, `ProjectClosed`, `ConditionProjectSynced`, and the reasons `ReasonProjectSynced = "synced"`, `ReasonProjectGitHubUnavailable = "github_unavailable"`, `ReasonProjectUnserved = "repository_unserved"`, `ReasonProjectOverLimit = "over_limit"`. Resource `projects.maku.ogenki.io`, namespaced, short name `proj`, status subresource, print columns Repository, Issue, State, Title, Age.

- [ ] **Step 1: Write the failing tests** `api/factory/v1alpha1/project_crd_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const validProject = `apiVersion: maku.ogenki.io/v1alpha1
kind: Project
metadata: {name: zrhrt6hq}
spec: {repository: acme/platform, issue: 412}
`

func TestAddToSchemeRegistersProjectKinds(t *testing.T) {
	s := runtime.NewScheme()
	if err := AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"Project", "ProjectList"} {
		if !s.Recognizes(GroupVersion.WithKind(kind)) {
			t.Errorf("%s is not registered", kind)
		}
	}
	if ConditionProjectSynced != "Synced" || ProjectOpen != "open" || ProjectClosed != "closed" {
		t.Errorf("the cross-plan names moved: %q %q %q", ConditionProjectSynced, ProjectOpen, ProjectClosed)
	}
}

// kubectl get projects prints the umbrella, its state and its title; proj is the short name.
func TestProjectCRDCarriesTheDesignRules(t *testing.T) {
	raw, crd := readCRD(t, "projects")
	msgs := messages(crd.Spec.Versions[0].Schema.OpenAPIV3Schema, map[string]bool{}) // YAML folds a long one
	for _, want := range []string{
		"kind: Project", "scope: Namespaced", "subresources:", "- proj",
		"name: Repository", "name: Issue", "name: State", "name: Title", "name: Age",
		"a Project is named with a C2 id: 8 characters of [a-z2-7]", "a Project's spec is fixed at creation",
	} {
		if !strings.Contains(raw, want) && !msgs[want] {
			t.Errorf("the Project CRD lacks %q", want)
		}
	}
}

// etcd stores the object: every string has a maxLength and every list a maxItems, and the three
// lists carry the design's bounds.
func TestProjectCRDBoundsEveryStringAndList(t *testing.T) {
	_, crd := readCRD(t, "projects")
	v := crd.Spec.Versions[0].Schema.OpenAPIV3Schema
	spec, status := v.Properties["spec"], v.Properties["status"]
	bounded(t, "projects.spec", &spec)
	bounded(t, "projects.status", &status)
	members := status.Properties["members"]
	member := members.Items.Schema.Properties
	for name, got := range map[string]*int64{
		"members": members.MaxItems, "members[].tasks": member["tasks"].MaxItems, "members[].pullRequests": member["pullRequests"].MaxItems,
	} {
		want := map[string]int64{"members": 100, "members[].tasks": 8, "members[].pullRequests": 5}[name]
		if got == nil || *got != want {
			t.Errorf("status.%s maxItems = %v, want %d", name, got, want)
		}
	}
	if floor := spec.Properties["issue"].Minimum; floor == nil || *floor != 1 {
		t.Errorf("spec.issue minimum = %v, want 1", floor)
	}
}

func TestProjectAdmission(t *testing.T) {
	a := startAdmission(t)
	ctx := t.Context()
	if err := a.create(t, validProject); err != nil {
		t.Fatalf("a valid Project refused: %v", err)
	}
	for name, tc := range map[string]struct{ manifest, want string }{
		"a name that is not a C2 id":    {edit(t, validProject, "sso-for-tenants", nil), "a Project is named with a C2 id"},
		"issue zero":                    {edit(t, validProject, "aaaaaaa2", map[string]string{"spec.issue": "0"}), "greater than or equal to 1"},
		"a repository without an owner": {edit(t, validProject, "aaaaaaa3", map[string]string{"spec.repository": "platform"}), "should match"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := a.create(t, tc.manifest); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}

	get := func() *unstructured.Unstructured {
		u := a.object(t, validProject)
		if err := a.c.Get(ctx, client.ObjectKeyFromObject(u), u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	t.Run("the spec never changes", func(t *testing.T) {
		u := get()
		if err := unstructured.SetNestedField(u.Object, int64(413), "spec", "issue"); err != nil {
			t.Fatal(err)
		}
		if err := a.c.Update(ctx, u); err == nil || !strings.Contains(err.Error(), "a Project's spec is fixed at creation") {
			t.Fatalf("got %v, want the spec refused", err)
		}
	})
	t.Run("the status keeps at most 100 members", func(t *testing.T) {
		row := func(n int) any {
			return map[string]any{"repository": "acme/platform", "issue": int64(n), "state": "open"}
		}
		u := get()
		var members []any
		for n := 1; n <= 100; n++ {
			members = append(members, row(n))
		}
		if err := unstructured.SetNestedSlice(u.Object, members, "status", "members"); err != nil {
			t.Fatal(err)
		}
		if err := a.c.Status().Update(ctx, u); err != nil {
			t.Fatalf("100 members refused: %v", err)
		}
		u = get()
		if err := unstructured.SetNestedSlice(u.Object, append(members, row(101)), "status", "members"); err != nil {
			t.Fatal(err)
		}
		if err := a.c.Status().Update(ctx, u); err == nil || !strings.Contains(err.Error(), "must have at most 100 items") {
			t.Fatalf("got %v, want 101 members refused", err)
		}
	})
}
```

- [ ] **Step 2: Run them and see them fail**

```bash
go test -race -count=1 ./api/factory/v1alpha1/ -run 'Project'
```

Expected: FAIL to build, `undefined: ConditionProjectSynced` (and `ProjectOpen`, `ProjectClosed`).

- [ ] **Step 3: Write the types** `api/factory/v1alpha1/project_types.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// A Project's states: its umbrella issue's on GitHub.
const (
	ProjectOpen   = "open"
	ProjectClosed = "closed"
)

// ConditionProjectSynced is True on a Project whose last pass read GitHub. False keeps the last
// mirror, and status.observedAt says how old it is.
const ConditionProjectSynced = "Synced"

// The Synced condition's reasons: a closed set, never an error's text.
const (
	ReasonProjectSynced            = "synced"
	ReasonProjectGitHubUnavailable = "github_unavailable"
	ReasonProjectUnserved          = "repository_unserved"
	ReasonProjectOverLimit         = "over_limit"
)

// Project mirrors one GitHub umbrella issue and its sub-issue tree (projects design): the factory
// writes it, nobody edits it, and it groups and reports only. Its name is
// taskid.Name(taskid.ProjectKey(repository, issue)), the project's id everywhere.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced,shortName=proj
// +kubebuilder:printcolumn:name="Repository",type=string,JSONPath=`.spec.repository`
// +kubebuilder:printcolumn:name="Issue",type=integer,JSONPath=`.spec.issue`
// +kubebuilder:printcolumn:name="State",type=string,JSONPath=`.status.state`
// +kubebuilder:printcolumn:name="Title",type=string,JSONPath=`.status.title`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
// +kubebuilder:validation:XValidation:rule="self.metadata.name.matches('^[a-z2-7]{8}$')",message="a Project is named with a C2 id: 8 characters of [a-z2-7]"
type Project struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ProjectSpec   `json:"spec"`
	Status            ProjectStatus `json:"status,omitempty"`
}

// ProjectList is a list of Project.
//
// +kubebuilder:object:root=true
type ProjectList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Project `json:"items"`
}

// ProjectSpec names the umbrella issue. It never changes: another issue is another Project.
//
// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="a Project's spec is fixed at creation"
type ProjectSpec struct {
	// Repository is the umbrella's owner/name, in the factory config's spelling.
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
	// +kubebuilder:validation:MaxLength=140
	Repository string `json:"repository"`
	// Issue is the umbrella's number.
	// +kubebuilder:validation:Minimum=1
	Issue int32 `json:"issue"`
}

// ProjectStatus is the mirror: the umbrella, its members, and how the last pass went.
type ProjectStatus struct {
	// +kubebuilder:validation:MaxLength=256
	// +optional
	Title string `json:"title,omitempty"`
	// +kubebuilder:validation:MaxLength=512
	// +optional
	URL string `json:"url,omitempty"`
	// +kubebuilder:validation:Enum=open;closed
	// +optional
	State string `json:"state,omitempty"`
	// ClosedAt is when the umbrella closed: the Project is deleted 30 days later.
	// +optional
	ClosedAt *metav1.Time `json:"closedAt,omitempty"`
	// ObservedAt is the last successful sync the factory recorded.
	// +optional
	ObservedAt *metav1.Time `json:"observedAt,omitempty"`
	// Members are the umbrella's descendants in served repositories, breadth-first.
	// +kubebuilder:validation:MaxItems=100
	// +optional
	Members []ProjectMember `json:"members,omitempty"`
	// Unserved counts the members in repositories this factory does not serve; none is stored.
	// +kubebuilder:validation:Minimum=0
	// +optional
	Unserved int32 `json:"unserved,omitempty"`
	// Truncated counts the members found beyond the 100 kept.
	// +kubebuilder:validation:Minimum=0
	// +optional
	Truncated int32 `json:"truncated,omitempty"`
	// +listType=map
	// +listMapKey=type
	// +kubebuilder:validation:MaxItems=4
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// ProjectMember is one issue under the umbrella.
type ProjectMember struct {
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
	// +kubebuilder:validation:MaxLength=140
	Repository string `json:"repository"`
	// +kubebuilder:validation:Minimum=1
	Issue int32 `json:"issue"`
	// +kubebuilder:validation:MaxLength=256
	// +optional
	Title string `json:"title,omitempty"`
	// +kubebuilder:validation:MaxLength=512
	// +optional
	URL string `json:"url,omitempty"`
	// +kubebuilder:validation:Enum=open;closed
	State string `json:"state"`
	// StateReason is GitHub's state_reason: completed, not_planned, reopened or empty.
	// +kubebuilder:validation:MaxLength=32
	// +optional
	StateReason string `json:"stateReason,omitempty"`
	// Project is the id of the nested project when this member is itself an umbrella: it is one
	// row here, and its own members are that project's.
	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
	// +kubebuilder:validation:MaxLength=8
	// +optional
	Project string `json:"project,omitempty"`
	// Tasks are the member's tasks, newest first: the first is its room.
	// +kubebuilder:validation:MaxItems=8
	// +optional
	Tasks []ProjectTask `json:"tasks,omitempty"`
	// +kubebuilder:validation:MaxItems=5
	// +optional
	PullRequests []ProjectPullRequest `json:"pullRequests,omitempty"`
}

// ProjectTask is one Task of a member, kept after the Task is gone.
type ProjectTask struct {
	// +kubebuilder:validation:Pattern=`^[a-z2-7]{8}$`
	// +kubebuilder:validation:MaxLength=8
	Name string `json:"name"`
	// CostMicroUSD is the Task's status.usage.costMicroUSD as last read; it never drops.
	// +kubebuilder:validation:Minimum=0
	// +optional
	CostMicroUSD int64 `json:"costMicroUSD,omitempty"`
	// Ended: the Task reached a terminal phase, or is gone.
	// +optional
	Ended bool `json:"ended,omitempty"`
}

// ProjectPullRequest is a pull request that carries a member.
type ProjectPullRequest struct {
	// +kubebuilder:validation:Pattern=`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`
	// +kubebuilder:validation:MaxLength=140
	Repository string `json:"repository"`
	// +kubebuilder:validation:Minimum=1
	Number int32 `json:"number"`
	// +kubebuilder:validation:Enum=open;closed;merged
	State string `json:"state"`
	// +kubebuilder:validation:MaxLength=512
	// +optional
	URL string `json:"url,omitempty"`
}
```

- [ ] **Step 4: Register `Project` and `ProjectList` in `addKnownTypes`, and add the files to the CEL quote check.** Phase 2's broker builds its client on `v1alpha1.AddToScheme` and lists `ProjectList`: without this line it gets `no kind is registered for the type v1alpha1.ProjectList`. `TestAddToSchemeRegistersProjectKinds` (Step 1) pins it.

```diff
--- a/api/factory/v1alpha1/groupversion_info.go
+++ b/api/factory/v1alpha1/groupversion_info.go
@@ -24,7 +24,7 @@
 func addKnownTypes(scheme *runtime.Scheme) error {
 	scheme.AddKnownTypes(GroupVersion, &Task{}, &TaskList{},
 		&Factory{}, &FactoryList{}, &Repository{}, &RepositoryList{}, &MergePolicy{}, &MergePolicyList{},
-		&Routine{}, &RoutineList{})
+		&Routine{}, &RoutineList{}, &Project{}, &ProjectList{})
 	metav1.AddToGroupVersion(scheme, GroupVersion)
 	return nil
 }
```

```diff
--- a/api/factory/v1alpha1/curlyquotes_test.go
+++ b/api/factory/v1alpha1/curlyquotes_test.go
@@ -14,10 +14,13 @@
 	for _, f := range []string{
 		"task_types.go",
 		"routine_types.go",
+		"project_types.go",
 		"../../../config/crd/maku.ogenki.io_tasks.yaml",
 		"../../../config/crd/maku.ogenki.io_routines.yaml",
+		"../../../config/crd/maku.ogenki.io_projects.yaml",
 		"../../../charts/agent-factory-crds/files/maku.ogenki.io_tasks.yaml",
 		"../../../charts/agent-factory-crds/files/maku.ogenki.io_routines.yaml",
+		"../../../charts/agent-factory-crds/files/maku.ogenki.io_projects.yaml",
 	} {
 		b, err := os.ReadFile(f)
 		if err != nil {
```

- [ ] **Step 5: Generate the CRD, its chart copy and the deepcopy**

```bash
task crd:gen
git status --short config/crd charts/agent-factory-crds/files api/factory/v1alpha1
```

Expected: two new files, `config/crd/maku.ogenki.io_projects.yaml` and `charts/agent-factory-crds/files/maku.ogenki.io_projects.yaml`, and `api/factory/v1alpha1/zz_generated.deepcopy.go` modified (`Project`, `ProjectList`, `ProjectSpec`, `ProjectStatus`, `ProjectMember`, `ProjectTask`, `ProjectPullRequest`). No other CRD changes.

- [ ] **Step 6: Run the CRD tests, the admission test under envtest included**

```bash
KUBEBUILDER_ASSETS="$(go tool setup-envtest use -p path 1.36.x)" go test -race -count=1 ./api/factory/v1alpha1/
```

Expected: PASS for the whole package, `TestProjectAdmission` and the curly-quote check over the two new files included (without `KUBEBUILDER_ASSETS` the admission test is skipped, which is not a pass). If `TestProjectCRDBoundsEveryStringAndList` names a field, that field lacks a `MaxLength` or `MaxItems` marker in `project_types.go`: add it and rerun `task crd:gen`.

- [ ] **Step 7: The CRD chart now ships eight CRDs.** In `charts/agent-factory-crds/tests/render.sh`:

  - line 4, the header comment: `the seven maku.ogenki.io CRDs` becomes `the eight maku.ogenki.io CRDs`;
  - line 14, replace the `want=` line with:

    ```bash
    want='agentruns.maku.ogenki.io,factories.maku.ogenki.io,mergepolicies.maku.ogenki.io,projects.maku.ogenki.io,repositories.maku.ogenki.io,rooms.maku.ogenki.io,routines.maku.ogenki.io,tasks.maku.ogenki.io'
    ```

  - line 61, the comment `# Exactly the seven,` becomes `# Exactly the eight,`;
  - line 64, both `7` in the `grep -c '^kind: CustomResourceDefinition$'` check become `8` (`== 8` and `want 8`);
  - line 72, the comment `ships the seven CRDs` becomes `ships the eight CRDs`;
  - line 75, `== 7 ]] || { echo "FAIL: the package does not ship the seven CRDs"` becomes `== 8 ]] || { echo "FAIL: the package does not ship the eight CRDs"`;
  - after the Routine print-column check (the line starting `[[ "$(yq '[.spec.versions[0].additionalPrinterColumns[].name] | contains(["Consumers"`), add:

    ```bash
    pj="$(yq ea 'select(.kind == "CustomResourceDefinition" and .metadata.name == "projects.maku.ogenki.io")' - <<<"$out")"
    [[ "$(yq '(.spec.names.shortNames | join(",")) + " " + ([.spec.versions[0].additionalPrinterColumns[].name] | join(","))' - <<<"$pj")" == "proj Repository,Issue,State,Title,Age" ]] || { echo "FAIL: the Project CRD lacks its short name or its print columns" >&2; fail=1; }
    ```

  In `charts/agent-factory-crds/README.md`, replace lines 3-4 with:

    ```markdown
    The agent factory's eight CustomResourceDefinitions (`maku.ogenki.io`): Rooms, AgentRuns, Tasks,
    Factories, Repositories, MergePolicies, Routines and Projects. Install it before `agent-factory`.
    ```

  In `charts/agent-factory-crds/Chart.yaml`, line 3 becomes:

    ```yaml
    description: "The agent factory's CustomResourceDefinitions (Rooms, AgentRuns, Tasks, Factories, Repositories, MergePolicies, Routines, Projects), as templates every tool upgrades: install before agent-factory."
    ```

- [ ] **Step 8: Run the chart test**

```bash
helm lint --strict charts/agent-factory-crds && bash charts/agent-factory-crds/tests/render.sh
```

Expected: exit 0, no `FAIL:` line.

- [ ] **Step 9: Commit, check, open PR 1**

```bash
git add api/factory/v1alpha1 config/crd charts/agent-factory-crds
git commit -m "feat(api): add the Project kind"
task check
```

Expected: `task check` exits 0. Open the PR `feat(api): add the Project kind`. Its body says: one new namespaced kind written only by the factory, no behaviour yet, CRD chart goes from seven to eight CRDs.

---

## Task 3: The config keys `projects.label` and `poll.projects`

**Files:**
- Create: `internal/factory/config/projects.go`
- Modify: `internal/factory/config/config.go:130` (`Config`), `:694` (`Poll`), `:1987` (`ApplyDefaults`), `:2282` (`Validate`)
- Modify: `api/factory/v1alpha1/factoryconfig_types.go:105` (`FactorySpec`)
- Test: `internal/factory/config/projects_test.go` (create), `internal/factory/resources/projects_test.go` (create)
- Regenerate (`task crd:gen`): `config/crd/maku.ogenki.io_factories.yaml`, its chart copy, `internal/factory/config/zz_generated.deepcopy.go`, `api/factory/v1alpha1/zz_generated.deepcopy.go`
- Modify: `charts/maku-factory/templates/configmap.yaml` (before the `apiVersion: v1` line), `charts/maku-factory/values.schema.json:12`, `charts/maku-factory/values.yaml:92`, `charts/maku-factory/tests/render.sh` (after `:206`)
- Modify: `charts/agent-factory/values.yaml:16-29` (`global`), `charts/agent-factory/values.schema.json:27` (`global.properties`), `charts/agent-factory/tests/render.sh` (after `:272`), `charts/agent-factory/tests/schema.sh` (after `:51`)
- Regenerate (`task install:schemas`): `internal/install/schema/maku-factory.json`, `internal/install/schema/agent-factory.json`
- Modify: `website/content/docs/reference/config.md:38-39`

**Interfaces:**
- Consumes: `config.Duration` (`config.go:76`), `config.Repository.TriggerLabel` (`:420`), `Parse`, the test constant `good` (`config_test.go:22`, whose repository is `Smana/cloud-native-ref` with `triggerLabel: factory/ready`).
- Produces: `type Projects struct{ Label string }`, `func (p Projects) Enabled() bool`, `Config.Projects`, `Poll.Projects *Duration`, `func (p Poll) ProjectsInterval() time.Duration` (60 s unless set, also on a `Poll` built without `ApplyDefaults`), `FactorySpec.Projects`. Helm: `global.projects.label` (the umbrella's shared value, read by `charts/maku-factory` as the default of `config.projects.label`).

- [ ] **Before Step 1: branch.** PR 2 starts from an up-to-date `main`; it does not need PR 1.

```bash
git switch main && git pull --ff-only && git switch -c feat/projects-config
```

- [ ] **Step 1: Write the failing tests** `internal/factory/config/projects_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
	"time"
)

// Projects are off unless projects.label is set, and the poller's period defaults to a minute.
func TestProjectsAreOffByDefault(t *testing.T) {
	c, err := Parse([]byte(good))
	if err != nil {
		t.Fatalf("Parse(good): %v", err)
	}
	if c.Projects.Enabled() || c.Projects.Label != "" {
		t.Errorf("projects = %+v, want off", c.Projects)
	}
	if got := c.Poll.ProjectsInterval(); got != 60*time.Second {
		t.Errorf("default poll.projects = %v, want 60s", got)
	}
	if got := (Poll{}).ProjectsInterval(); got != 60*time.Second {
		t.Errorf("a Poll built without defaults = %v, want 60s", got)
	}
}

func TestProjectsConfig(t *testing.T) {
	on := func(block string) string { return good + "\nprojects:\n" + block }
	for name, tc := range map[string]struct {
		raw  string
		want string // an error's text; "" parses
	}{
		"a label turns projects on":       {on("  label: maku/project\n"), ""},
		"an unknown key is a typo":        {on("  labels: maku/project\n"), `unknown field "labels"`},
		"a comma would list two labels":   {on("  label: \"a,b\"\n"), "projects.label"},
		"a padded label never matches":    {on("  label: \" maku/project\"\n"), "projects.label"},
		"a label longer than GitHub's 50": {on("  label: " + strings.Repeat("p", 51) + "\n"), "at most 50 characters"},
		"a trigger label, whatever its case": {on("  label: Factory/Ready\n"),
			"is Smana/cloud-native-ref's triggerLabel"},
		"a custom period": {strings.Replace(good, "meter: 30s}", "meter: 30s, projects: 5m}", 1) + "\nprojects:\n  label: maku/project\n", ""},
		"a zero period":   {strings.Replace(good, "meter: 30s}", "meter: 30s, projects: 0s}", 1), "poll.projects must be positive"},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := Parse([]byte(tc.raw))
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("err = %v, want %q", err, tc.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !c.Projects.Enabled() || c.Projects.Label != "maku/project" {
				t.Fatalf("projects = %+v", c.Projects)
			}
			if name == "a custom period" && c.Poll.ProjectsInterval() != 5*time.Minute {
				t.Fatalf("poll.projects = %v, want 5m", c.Poll.ProjectsInterval())
			}
		})
	}
}
```

and `internal/factory/resources/projects_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package resources

import "testing"

// A Factory's projects block reaches the config as the file's would: it is no catalogue key, so
// the Factory's value replaces the file's.
func TestAssembleFactorySetsProjects(t *testing.T) {
	spec := fileCatalogue(t)
	spec["projects"] = map[string]any{"label": "maku/project"}
	r, err := Assemble(file(t), []Object{{Kind: KindFactory, Name: "aws-0", Generation: 1, Spec: spec}})
	if err != nil {
		t.Fatal(err)
	}
	if reason := refused(r, KindFactory, "aws-0"); reason != "" {
		t.Fatalf("the Factory was refused: %s", reason)
	}
	if !r.Config.Projects.Enabled() || r.Config.Projects.Label != "maku/project" {
		t.Fatalf("projects = %+v", r.Config.Projects)
	}
}
```

- [ ] **Step 2: Run them and see them fail**

```bash
go test -race -count=1 ./internal/factory/config/ -run 'Projects'
```

Expected: FAIL to build, `c.Projects undefined` and `c.Poll.ProjectsInterval undefined`.

- [ ] **Step 3: Write the block and its rules** `internal/factory/config/projects.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"time"
	"unicode/utf8"
)

// defaultPollProjects is poll.projects' default.
const defaultPollProjects = 60 * time.Second

// maxLabelLength is GitHub's bound on a label's name, the Repository CRD's on triggerLabel.
const maxLabelLength = 50

// Projects turns maku projects on (projects design): an issue carrying Label in a served
// repository is an umbrella, mirrored with its sub-issue tree into a Project object. It groups
// and reports only. With Label empty the feature is off and nothing is read.
type Projects struct {
	// Label is the GitHub label that makes an issue a project.
	// +kubebuilder:validation:MaxLength=50
	Label string `json:"label,omitempty"`
}

// Enabled reports whether projects are on.
func (p Projects) Enabled() bool { return p.Label != "" }

// validate refuses a label GitHub's list would misread (a comma separates labels there), and one
// that is also a trigger label: an umbrella never starts a task. GitHub compares label names
// without case, so this does too.
func (p Projects) validate(repos []Repository, bad func(string, ...any)) {
	l := p.Label
	if l == "" {
		return
	}
	if utf8.RuneCountInString(l) > maxLabelLength || strings.TrimSpace(l) != l || strings.Contains(l, ",") {
		bad("projects.label %q must be a GitHub label name: at most %d characters, no leading or trailing space, no comma", l, maxLabelLength)
	}
	for _, r := range repos {
		if strings.EqualFold(r.TriggerLabel, l) {
			bad("projects.label %q is %s's triggerLabel: an umbrella never starts a task", l, r.Name)
		}
	}
}

// ProjectsInterval is how often the project poller runs.
func (p Poll) ProjectsInterval() time.Duration {
	if p.Projects == nil {
		return defaultPollProjects
	}
	return p.Projects.Duration
}
```

- [ ] **Step 4: Hang it on the config**, in `internal/factory/config/config.go`:

```diff
--- a/internal/factory/config/config.go
+++ b/internal/factory/config/config.go
@@ -128,6 +128,7 @@
 	GitHub    GitHub              `json:"github"`
 	Poll      Poll                `json:"poll"`
 	Unserved  Unserved            `json:"unserved,omitzero"`
+	Projects  Projects            `json:"projects,omitzero"`
 	Defaults  Defaults            `json:"defaults"`
 	Triage    Triage              `json:"triage"`
 	Tiers     map[string]Tier     `json:"tiers"`
@@ -692,6 +693,8 @@
 	Tasks    Duration  `json:"tasks"`
 	Meter    Duration  `json:"meter"`
 	Unserved *Duration `json:"unserved,omitempty"`
+	// Projects is the project poller's period; unset, 60s.
+	Projects *Duration `json:"projects,omitempty"`
 }
 
 // UnservedInterval returns how often the unserved-label poller runs, or 0 when disabled (D11).
@@ -1985,6 +1988,9 @@
 	if c.Unserved.Label == "" {
 		c.Unserved.Label = defaultUnservedLabel
 	}
+	if c.Poll.Projects == nil {
+		c.Poll.Projects = &Duration{Duration: defaultPollProjects}
+	}
 	if c.Unserved.MaxRepositories == 0 {
 		c.Unserved.MaxRepositories = defaultUnservedMaxRepositories
 	}
@@ -2280,6 +2286,10 @@
 	if c.Unserved.MaxRepositories < 0 {
 		bad("unserved.maxRepositories must be >= 0")
 	}
+	if c.Poll.Projects != nil && c.Poll.Projects.Duration <= 0 {
+		bad("poll.projects must be positive")
+	}
+	c.Projects.validate(c.Repositories, bad)
 	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
 	for _, name := range tiers() {
 		t, ok := c.Tiers[name]
```

- [ ] **Step 5: Let a `Factory` object set it**, in `api/factory/v1alpha1/factoryconfig_types.go`:

```diff
--- a/api/factory/v1alpha1/factoryconfig_types.go
+++ b/api/factory/v1alpha1/factoryconfig_types.go
@@ -102,6 +102,8 @@
 	// MergeDefaults are the merge settings most repositories share (Q8): a Repository's merge
 	// overrides them key by key, each key whole.
 	MergeDefaults *config.Merge `json:"mergeDefaults,omitempty"`
+	// Projects is the projects switch (projects.label): set here, it replaces the file's.
+	Projects config.Projects `json:"projects,omitzero"`
 	// GitOps is the repository and manifest path where the factory opens policy-change pull requests.
 	// The factory never merges those pull requests.
 	// +optional
```

`projects` is not added to `resources.CatalogueKeys`: like `unserved`, a Factory's value replaces the file's through the overlay's default branch (`assemble.go:435`).

- [ ] **Step 6: Regenerate**

```bash
task crd:gen
git status --short config/crd charts/agent-factory-crds/files api internal/factory/config
```

Expected: `config/crd/maku.ogenki.io_factories.yaml` and its chart copy gain `spec.projects.label` (`maxLength: 50`); both `zz_generated.deepcopy.go` files change (`Poll.Projects`, `FactorySpec.Projects`).

- [ ] **Step 7: Run the tests**

```bash
go test -race -count=1 ./internal/factory/config/ && go test -race -count=1 ./internal/factory/resources/ -run 'TestAssembleFactorySetsProjects'
```

Expected: PASS. `TestDeepCopySharesNothing` (`config/deepcopy_test.go`) passes only after Step 6.

- [ ] **Step 8: The factory chart: one label under an umbrella, its own key standalone.** In `charts/maku-factory/templates/configmap.yaml`, between the last `{{- end -}}` of the `runTokens` block and the line `apiVersion: v1`, add:

```yaml
{{- /* Projects: under an umbrella, global.projects.label is the one label every subchart shares, and
it is this factory's projects.label. The chart's own config.projects.label wins when set. */ -}}
{{- $projectsLabel := dig "projects" "label" "" (.Values.global | default dict) -}}
{{- if and $projectsLabel (not (dig "projects" "label" "" $cfg)) -}}
{{- $_ := set $cfg "projects" (dict "label" $projectsLabel) -}}
{{- end -}}
```

`$cfg` is already a deep copy of `.Values.config` (the template's first line), so the `set` never writes into the values.

In `charts/maku-factory/values.schema.json`, inside `config.properties`, before `"skillScan"` (line 13), add:

```json
        "projects": {
          "description": "Maku projects: the GitHub label that makes an issue a project. Unset, projects are off and nothing is read. Under the umbrella chart, global.projects.label fills it.",
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "label": {"type": "string", "maxLength": 50, "pattern": "^[^,]*$"}
          }
        },
```

In `charts/maku-factory/values.yaml`, before the line `config: {}` (line 96), add the comment:

```yaml
# Set config.projects.label (for example maku/project) to mirror each issue carrying that label, with
# its sub-issue tree, into a Project object; config.poll.projects is the period (60s). Under the
# umbrella chart set global.projects.label instead: it fills config.projects.label here. Upgrade
# agent-factory-crds first: the Project CRD is its.
```

In `charts/maku-factory/tests/render.sh`, after the `refuse()` function (it ends at line 206, where `$out` is the base render again), add:

```bash
# Projects: off by default; config.projects and config.poll.projects pass through verbatim; under an
# umbrella global.projects.label is the factory's label, and the chart's own key wins; the schema
# refuses a label GitHub would not take.
fcfg() { yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | '"$1" -; }
prender() { helm template agent-factory . --namespace agent-system --set image.tag="$digest" --set config.repository=Smana/cloud-native-ref "$@"; }
[[ "$(fcfg '.projects // "off"' <<<"$out")" == "off" ]] || { echo "FAIL: projects are on by default" >&2; fail=1; }
[[ "$(prender --set config.projects.label=maku/project --set config.poll.projects=2m | fcfg '.projects.label + " " + .poll.projects')" == "maku/project 2m" ]] ||
  { echo "FAIL: config.projects.label and config.poll.projects are not rendered verbatim" >&2; fail=1; }
[[ "$(prender --set global.projects.label=maku/project | fcfg '.projects.label')" == "maku/project" ]] ||
  { echo "FAIL: global.projects.label does not set the factory's projects.label" >&2; fail=1; }
[[ "$(prender --set global.projects.label=maku/project --set config.projects.label=team/epic | fcfg '.projects.label')" == "team/epic" ]] ||
  { echo "FAIL: the chart's own config.projects.label does not win over global.projects.label" >&2; fail=1; }
refuse 'projects' --set config.projects.label="$(printf 'p%.0s' {1..51})"
refuse 'projects' --set config.projects.labels=maku/project
```

```bash
helm lint --strict charts/maku-factory --set image.tag='v0.0.0@sha256:0000' && bash charts/maku-factory/tests/render.sh
```

Expected: exit 0, no `FAIL:` line.

- [ ] **Step 9: The umbrella's shared value `global.projects.label`.** In `charts/agent-factory/values.yaml`, in the `global:` block (line 16), before `slack:`, add:

```yaml
  # Maku projects: the GitHub label that makes an issue a project (for example maku/project), shared
  # by every subchart. Set, maku-factory mirrors each issue carrying it into a Project object (its
  # config.projects.label, which wins when set there). Empty: projects are off.
  projects:
    label: ""
```

In `charts/agent-factory/values.schema.json`, inside `properties.global.properties` (line 27), before `"slack"`, add:

```json
        "projects": {
          "description": "Maku projects, one label for every subchart: maku-factory's config.projects.label.",
          "type": "object",
          "additionalProperties": false,
          "properties": {
            "label": {"description": "The GitHub label that makes an issue a project. Empty: off.", "type": "string", "maxLength": 50, "pattern": "^[^,]*$"}
          }
        },
```

In `charts/agent-factory/tests/render.sh`, after the cloud-native-ref-shaped golden check (line 272, where `$out` is that render and `cnref` its arguments), add:

```bash
# global.projects.label is one value for every subchart: unset, the factory's projects are off; set,
# it is the factory's projects.label.
fprojects() { yq ea 'select(.kind == "ConfigMap" and .metadata.name == "agent-factory-config") | .data."config.yaml" | from_yaml | .projects.label // "off"' -; }
[[ "$(fprojects <<<"$out")" == "off" ]] || { echo "FAIL: the factory's projects are on with global.projects.label unset" >&2; fail=1; }
[[ "$(helm template agent-factory . -n agent-system "${cnref[@]}" --set global.projects.label=maku/project | fprojects)" == "maku/project" ]] ||
  { echo "FAIL: global.projects.label does not reach the factory's config.projects.label" >&2; fail=1; }
```

In `charts/agent-factory/tests/schema.sh`, after the two `global.slack` cases (lines 50-51), add:

```bash
rejects 'an unknown global.projects key' "additional properties 'labels' not allowed" "${demo[@]}" --set global.projects.labels=maku/project
```

- [ ] **Step 10: Copy the schemas and run the umbrella's tests**

```bash
task install:schemas
task chart:deps
bash charts/agent-factory/tests/render.sh && bash charts/agent-factory/tests/schema.sh
git status --short internal/install/schema charts/agent-factory/tests/golden
```

Expected: both scripts exit 0; `internal/install/schema/maku-factory.json` and `internal/install/schema/agent-factory.json` carry the new blocks (commit them: `chart:check` diffs that directory); the goldens are unchanged, since an empty `global.projects.label` renders nothing.

- [ ] **Step 11: The config reference.** In `website/content/docs/reference/config.md`, replace the `poll` row (line 38) and add a `projects` row after the `unserved` row (line 39):

```markdown
| `poll` | `issues`, `tasks`, `meter` (required, positive durations such as `"60s"`); `unserved` (optional duration for the unserved-label poller; `"0s"` turns it off); `projects` (optional positive duration: how often the leader mirrors umbrella issues; read at start) | `unserved`: `10m`; `projects`: `60s` |
```

```markdown
| `projects` | `{label}`: the GitHub label that makes an issue a project. Each open issue carrying it in a served repository this factory owns is mirrored, with its sub-issue tree, into a `Project` object; the trigger label on such an issue is refused with `project_umbrella`. At most 50 characters, no comma, no leading or trailing space, and never a repository's `triggerLabel`. A `Factory` object's `spec.projects` replaces the file's. In the charts: `config.projects.label` on `maku-factory`, or `global.projects.label` on the umbrella, which fills it | Unset: projects are off and nothing is read |
```

```bash
task docs
```

Expected: exit 0.

- [ ] **Step 12: Commit, check, open PR 2**

```bash
git add internal/factory/config internal/factory/resources api/factory/v1alpha1 config/crd charts/agent-factory-crds/files charts/maku-factory charts/agent-factory internal/install/schema website/content/docs/reference/config.md
git commit -m "feat(factory): add projects.label and poll.projects"
task check
```

Expected: `task check` exits 0. Open the PR `feat(factory): add projects.label and poll.projects`: two config keys read by nothing yet, and the umbrella's `global.projects.label`, which fills the factory's.

---

## Task 4: The forge reads sub-issues and linked pull requests

**Files:**
- Create: `internal/factory/forge/subissues.go`
- Modify: `internal/factory/forge/github.go:73-75` (`GitHub`), `:234` (`Labeled`), `:719-723` (`IssueStatus`), `:737-740` (`IssueState`); `internal/factory/forge/forge.go:115-118` (`Item`)
- Test: `internal/factory/forge/subissues_test.go` (create)

**Interfaces:**
- Consumes: `g.rest.NewRequest`, `g.rest.Do`, `g.v4.Query`, `g.vars`, `g.mark`, `wrap` (same package); `connectToMux` (`issuesprobe_test.go:21`).
- Produces:
  - `type SubIssue struct { Repository string; Number int; Title, URL, State, StateReason string; Labels []string; Children int; UpdatedAt time.Time }`: `Repository` is the sub-issue's own `owner/name` (from `repository_url`; the parent's when absent), `State` is `open` or `closed`, `Children` is its own sub-issue count, `-1` when GitHub gave no summary.
  - `func (g *GitHub) SubIssues(ctx context.Context, number int) ([]SubIssue, error)`: one conditional page of 100, pull requests left out.
  - `type LinkedPR struct { Repository string; Number int; State, URL string }`: `State` is `open`, `closed` or `merged`.
  - `func (g *GitHub) LinkedPullRequests(ctx context.Context, number int) ([]LinkedPR, error)`: the first five closing references, closed and merged included.
  - `forge.Item.Title`, `forge.Item.URL`; `forge.IssueStatus.ClosedAt time.Time`.

- [ ] **Before Step 1: branch.** PR 3 starts from an up-to-date `main`; it does not need PR 1 or PR 2.

```bash
git switch main && git pull --ff-only && git switch -c feat/projects-forge
```

- [ ] **Step 1: Write the failing tests** `internal/factory/forge/subissues_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const subIssuesPage = `[
 {"number": 413, "title": "Add the claim", "html_url": "https://github.com/owner/repo/issues/413", "state": "open",
  "repository_url": "https://api.github.com/repos/owner/repo", "updated_at": "2026-12-01T10:00:00Z",
  "labels": [{"name": "maku/project"}], "sub_issues_summary": {"total": 2, "completed": 1, "percent_completed": 50}},
 {"number": 7, "title": "Tenant login", "html_url": "https://github.com/owner/web/issues/7", "state": "closed", "state_reason": "COMPLETED",
  "repository_url": "https://api.github.com/repos/owner/web", "updated_at": "2026-12-02T10:00:00Z"},
 {"number": 9, "title": "A pull request", "state": "open", "pull_request": {"url": "https://api.github.com/repos/owner/repo/pulls/9"}},
 {"number": 10, "title": "No repository_url", "state": "open", "sub_issues_summary": {"total": 0}}
]`

// One conditional read per issue: the first lists, the second sends the ETag and reads the cache
// on 304; a member of another repository carries that repository's name.
func TestSubIssuesListsOnceThenRevalidates(t *testing.T) {
	var mu sync.Mutex
	var conditional []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/issues/412/sub_issues", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		conditional = append(conditional, r.Header.Get("If-None-Match"))
		mu.Unlock()
		if r.URL.Query().Get("per_page") != "100" {
			t.Errorf("per_page = %q, want 100", r.URL.Query().Get("per_page"))
		}
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = io.WriteString(w, subIssuesPage)
	})
	g := connectToMux(t, mux)

	want := []SubIssue{
		{Repository: "owner/repo", Number: 413, Title: "Add the claim", URL: "https://github.com/owner/repo/issues/413", State: "open",
			Labels: []string{"maku/project"}, Children: 2, UpdatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)},
		{Repository: "owner/web", Number: 7, Title: "Tenant login", URL: "https://github.com/owner/web/issues/7", State: "closed",
			StateReason: "completed", Children: -1, UpdatedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)},
		{Repository: "owner/repo", Number: 10, Title: "No repository_url", State: "open", Children: 0},
	}
	for pass := 1; pass <= 2; pass++ {
		got, err := g.SubIssues(t.Context(), 412)
		if err != nil {
			t.Fatalf("pass %d: %v", pass, err)
		}
		for i := range got {
			got[i].UpdatedAt = got[i].UpdatedAt.UTC()
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("pass %d:\n got %+v\nwant %+v", pass, got, want)
		}
		got[0].Labels[0] = "changed by the caller" // the cache is the forge's own copy
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(conditional, []string{"", `"v1"`}) {
		t.Fatalf("If-None-Match per request = %q, want none then the ETag", conditional)
	}
}

// A failed read drops the cached ETag, so the next one is a plain 200 and never a stale 304.
func TestSubIssuesFailureDropsTheETag(t *testing.T) {
	var mu sync.Mutex
	var conditional []string
	calls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/issues/412/sub_issues", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		conditional = append(conditional, r.Header.Get("If-None-Match"))
		if calls == 2 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = io.WriteString(w, `[]`)
	})
	g := connectToMux(t, mux)
	if _, err := g.SubIssues(t.Context(), 412); err != nil {
		t.Fatal(err)
	}
	if _, err := g.SubIssues(t.Context(), 412); err == nil {
		t.Fatal("a 404 is an error, never an empty tree")
	}
	if got, err := g.SubIssues(t.Context(), 412); err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(conditional, []string{"", `"v1"`, ""}) {
		t.Fatalf("If-None-Match per request = %q", conditional)
	}
	if _, err := g.SubIssues(t.Context(), 0); err == nil {
		t.Fatal("issue 0 is refused before any request")
	}
}

func TestRepositoryOf(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"github.com":                {"https://api.github.com/repos/acme/web", "acme/web"},
		"an enterprise server":      {"https://ghe.example/api/v3/repos/acme/web", "acme/web"},
		"absent":                    {"", "owner/repo"},
		"not a repository URL":      {"https://api.github.com/users/acme", "owner/repo"},
		"a path under a repository": {"https://api.github.com/repos/acme/web/issues", "owner/repo"},
		"an owner without a name":   {"https://api.github.com/repos/acme", "owner/repo"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := repositoryOf(tc.in, "owner/repo"); got != tc.want {
				t.Fatalf("repositoryOf(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// The linked pull requests are GitHub's closing references, closed and merged ones included.
func TestLinkedPullRequests(t *testing.T) {
	var body string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"repository": map[string]any{"issue": map[string]any{
			"closedByPullRequestsReferences": map[string]any{"nodes": []map[string]any{
				{"number": 431, "state": "MERGED", "url": "https://github.com/owner/repo/pull/431", "repository": map[string]any{"nameWithOwner": "owner/repo"}},
				{"number": 12, "state": "OPEN", "url": "https://github.com/owner/web/pull/12", "repository": map[string]any{"nameWithOwner": "owner/web"}},
			}}}}}})
	})
	g := connectToMux(t, mux)
	got, err := g.LinkedPullRequests(t.Context(), 413)
	if err != nil {
		t.Fatal(err)
	}
	want := []LinkedPR{
		{Repository: "owner/repo", Number: 431, State: "merged", URL: "https://github.com/owner/repo/pull/431"},
		{Repository: "owner/web", Number: 12, State: "open", URL: "https://github.com/owner/web/pull/12"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if !strings.Contains(body, "closedByPullRequestsReferences(first: 5, includeClosedPrs: true)") || !strings.Contains(body, `"number":413`) {
		t.Fatalf("query = %s", body)
	}
	if _, err := g.LinkedPullRequests(t.Context(), 0); err == nil {
		t.Fatal("issue 0 is refused before any request")
	}
}

// The labelled list carries each item's title and URL, and IssueState its closing time: the
// project poller reads an umbrella from them without another call.
func TestLabeledCarriesTitleAndIssueStateClosedAt(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/issues", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[{"number": 412, "title": "SSO for tenants", "html_url": "https://github.com/owner/repo/issues/412"}]`)
	})
	mux.HandleFunc("GET /repos/owner/repo/issues/412", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"number": 412, "state": "closed", "state_reason": "completed", "closed_at": "2026-12-03T09:00:00Z"}`)
	})
	g := connectToMux(t, mux)
	items, err := g.Labeled(t.Context(), "maku/project")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Item{{Number: 412, Title: "SSO for tenants", URL: "https://github.com/owner/repo/issues/412"}}; !reflect.DeepEqual(items, want) {
		t.Fatalf("Labeled = %+v, want %+v", items, want)
	}
	st, err := g.IssueState(t.Context(), 412)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Closed || st.Reason != "completed" || !st.ClosedAt.Equal(time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("IssueState = %+v", st)
	}
}
```

- [ ] **Step 2: Run them and see them fail**

```bash
go test -race -count=1 ./internal/factory/forge/ -run 'SubIssues|RepositoryOf|LinkedPullRequests|LabeledCarriesTitle'
```

Expected: FAIL to build, `undefined: SubIssue`, `g.SubIssues undefined`, `unknown field Title in struct literal of type Item`.

- [ ] **Step 3: Write the two reads** `internal/factory/forge/subissues.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/go-github/v92/github"
)

// maxSubIssueCache bounds the sub-issue ETag cache: past it the cache is dropped whole, and the
// next reads are plain 200s.
const maxSubIssueCache = 4096

// SubIssue is one direct sub-issue of an issue, as REST lists it.
type SubIssue struct {
	// Repository is the sub-issue's own owner/name, which may differ from its parent's.
	Repository string
	Number     int
	Title      string
	URL        string
	State      string // open | closed
	// StateReason is GitHub's state_reason (completed | not_planned | reopened | ""), lowercased.
	StateReason string
	Labels      []string
	// Children is how many sub-issues it has itself, -1 when GitHub did not say.
	Children int
	// UpdatedAt is GitHub's updated_at: the caller's cue that the issue changed.
	UpdatedAt time.Time
}

// LinkedPR is a pull request GitHub links to an issue as closing it.
type LinkedPR struct {
	Repository string // owner/name
	Number     int
	State      string // open | closed | merged
	URL        string
}

type subCacheEntry struct {
	etag  string
	items []SubIssue
}

// SubIssues lists issue number's direct sub-issues: one page of 100, a pull request left out. It
// keeps the last ETag per issue and sends If-None-Match, so an unchanged list answers 304 and
// spends no primary rate-limit quota, as Labeled does.
func (g *GitHub) SubIssues(ctx context.Context, number int) ([]SubIssue, error) {
	const doing = "list sub-issues"
	if number < 1 {
		return nil, fmt.Errorf("forge: %d is not an issue number", number)
	}
	g.subMu.Lock()
	cached, hasCache := g.subs[number]
	g.subMu.Unlock()

	u := fmt.Sprintf("repos/%s/%s/issues/%d/sub_issues?per_page=100", g.owner, g.name, number)
	req, err := g.rest.NewRequest(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, wrap(doing, err)
	}
	if hasCache && cached.etag != "" {
		req.Header.Set("If-None-Match", cached.etag)
	}
	var iss []*github.Issue
	resp, err := g.rest.Do(req, &iss)
	if resp != nil && resp.StatusCode == http.StatusNotModified && hasCache {
		g.mark(nil)
		return cloneSubIssues(cached.items), nil
	}
	g.mark(err)
	if err != nil {
		g.subMu.Lock()
		delete(g.subs, number)
		g.subMu.Unlock()
		return nil, wrap(doing, err)
	}
	out := make([]SubIssue, 0, len(iss))
	for _, i := range iss {
		if i.IsPullRequest() {
			continue
		}
		s := SubIssue{
			Repository:  repositoryOf(i.GetRepositoryURL(), g.owner+"/"+g.name),
			Number:      i.GetNumber(),
			Title:       i.GetTitle(),
			URL:         i.GetHTMLURL(),
			State:       strings.ToLower(i.GetState()),
			StateReason: strings.ToLower(i.GetStateReason()),
			Children:    -1,
			UpdatedAt:   i.GetUpdatedAt().Time,
		}
		if i.SubIssuesSummary != nil {
			s.Children = i.SubIssuesSummary.GetTotal()
		}
		for _, l := range i.Labels {
			s.Labels = append(s.Labels, l.GetName())
		}
		out = append(out, s)
	}
	var etag string
	if resp != nil {
		etag = resp.Header.Get("ETag")
	}
	g.subMu.Lock()
	switch {
	case etag == "":
		delete(g.subs, number)
	default:
		if g.subs == nil || len(g.subs) >= maxSubIssueCache {
			g.subs = make(map[int]subCacheEntry)
		}
		g.subs[number] = subCacheEntry{etag: etag, items: cloneSubIssues(out)}
	}
	g.subMu.Unlock()
	return out, nil
}

func cloneSubIssues(in []SubIssue) []SubIssue {
	out := make([]SubIssue, len(in))
	for i, s := range in {
		s.Labels = slices.Clone(s.Labels)
		out[i] = s
	}
	return out
}

// repositoryOf is the owner/name at the end of a REST repository_url
// (https://api.github.com/repos/<owner>/<name>), or fallback when the URL is not one.
func repositoryOf(repositoryURL, fallback string) string {
	_, rest, ok := strings.Cut(repositoryURL, "/repos/")
	if !ok {
		return fallback
	}
	owner, name, ok := strings.Cut(strings.Trim(rest, "/"), "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return fallback
	}
	return owner + "/" + name
}

// LinkedPullRequests are the pull requests GitHub links to issue number as closing it, merged and
// closed ones included: the first five.
func (g *GitHub) LinkedPullRequests(ctx context.Context, number int) ([]LinkedPR, error) {
	var q struct {
		Repository struct {
			Issue struct {
				Linked struct {
					Nodes []struct {
						Number     int
						State      string
						URL        string `graphql:"url"`
						Repository struct {
							NameWithOwner string `graphql:"nameWithOwner"`
						}
					}
				} `graphql:"closedByPullRequestsReferences(first: 5, includeClosedPrs: true)"`
			} `graphql:"issue(number: $number)"`
		} `graphql:"repository(owner: $owner, name: $name)"`
	}
	v, err := g.vars(number)
	if err != nil {
		return nil, err
	}
	err = g.v4.Query(ctx, &q, v)
	g.mark(err)
	if err != nil {
		return nil, wrap("read linked pull requests", err)
	}
	nodes := q.Repository.Issue.Linked.Nodes
	out := make([]LinkedPR, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, LinkedPR{Repository: n.Repository.NameWithOwner, Number: n.Number,
			State: strings.ToLower(n.State), URL: n.URL})
	}
	return out, nil
}
```

- [ ] **Step 4: Extend the forge's struct, `Labeled` and `IssueState`**, in `internal/factory/forge/github.go`:

```diff
--- a/internal/factory/forge/github.go
+++ b/internal/factory/forge/github.go
@@ -72,6 +72,8 @@
 	called      atomic.Bool  // a call was made, whatever it answered
 	labeledMu   sync.Mutex
 	labeled     map[labelKey]labelCacheEntry
+	subMu       sync.Mutex
+	subs        map[int]subCacheEntry // SubIssues' ETag cache, by issue number
 }
 
 // Connect authenticates as the App, finds its installation on the repository and mints the first
@@ -225,7 +227,7 @@
 	}
 	out := make([]Item, 0, len(iss))
 	for _, i := range iss {
-		out = append(out, Item{Number: i.GetNumber(), PullRequest: i.IsPullRequest()})
+		out = append(out, Item{Number: i.GetNumber(), PullRequest: i.IsPullRequest(), Title: i.GetTitle(), URL: i.GetHTMLURL()})
 	}
 	var etag string
 	if resp != nil {
@@ -720,6 +722,8 @@
 	Gone   bool   // GitHub answered 404 or 410 (deleted or no longer visible)
 	Closed bool   // issue state is "closed"
 	Reason string // GitHub state_reason (e.g. "completed", "not_planned"), lowercased
+	// ClosedAt is GitHub's closed_at; zero while open or when GitHub gave none.
+	ClosedAt time.Time
 }
 
 // IssueState reports whether issue number is gone (404 or 410) or closed on GitHub (#644, #811).
@@ -735,8 +739,9 @@
 		return IssueStatus{}, wrap("read an issue", err)
 	}
 	return IssueStatus{
-		Closed: strings.EqualFold(iss.GetState(), "closed"),
-		Reason: strings.ToLower(iss.GetStateReason()),
+		Closed:   strings.EqualFold(iss.GetState(), "closed"),
+		Reason:   strings.ToLower(iss.GetStateReason()),
+		ClosedAt: iss.GetClosedAt().Time,
 	}, nil
 }
 
```

and `Item`, in `internal/factory/forge/forge.go`:

```diff
--- a/internal/factory/forge/forge.go
+++ b/internal/factory/forge/forge.go
@@ -115,6 +115,9 @@
 type Item struct {
 	Number      int
 	PullRequest bool
+	// Title and URL are the item's as the list carries them: untrusted text, for display only.
+	Title string
+	URL   string
 }
 
 // AgentPull is one open pull request from an `agent/` branch, as the orphan scan reads it (R51):
```

- [ ] **Step 5: Run the forge's tests**

```bash
go test -race -count=1 ./internal/factory/forge/
```

Expected: PASS. Two existing tests are the ones to watch: the `Labeled` cache tests in `labeled_test.go` (their fixtures have no title, so `Title` and `URL` stay empty) and the `IssueState` table at `github_test.go:2845-2856` (its fixtures have no `closed_at`, so `ClosedAt` stays zero and the `!=` comparison holds).

- [ ] **Step 6: Commit**

```bash
git add internal/factory/forge/subissues.go internal/factory/forge/subissues_test.go internal/factory/forge/github.go internal/factory/forge/forge.go
git commit -m "feat(forge): read sub-issues and linked pull requests"
```

---

## Task 5: The forge fake learns the new reads

**Files:**
- Create: `internal/factory/forge/forgetest/subissues.go`
- Modify: `internal/factory/forge/forgetest/fake.go:35` (fields), `:240-244` (`Labeled`), `:704` (`IssueState`); `internal/factory/forge/forgetest/fake_test.go:17-35` (the `api` interface)
- Test: `internal/factory/forge/forgetest/subissues_test.go` (create)

**Interfaces:**
- Consumes: Task 4's `forge.SubIssue`, `forge.LinkedPR`, `forge.IssueStatus.ClosedAt`.
- Produces, on `*forgetest.Fake`: `SetSubIssues(parent int, subs ...forge.SubIssue)`, `SubIssues(ctx, n)` (recorded in `Calls()` as `sub-issues <n>`), `FailSubIssueLists(err error)`, `SetLinkedPRs(n int, prs ...forge.LinkedPR)`, `LinkedPullRequests(ctx, n)` (recorded as `linked-prs <n>`), `FailLinkedPRs(err error)`, `FailLabeled(err error)`; `IssueState` fills `ClosedAt` from the stored issue. Passing `nil` to a `Fail...` heals it.

- [ ] **Step 1: Write the failing tests** `internal/factory/forge/forgetest/subissues_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package forgetest

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Smana/maku/internal/factory/forge"
)

func TestFakeSubIssuesAndLinkedPRs(t *testing.T) {
	ctx := t.Context()
	f := NewFake()
	f.SetSubIssues(412, forge.SubIssue{Repository: "acme/platform", Number: 413, State: "open"})
	f.SetLinkedPRs(413, forge.LinkedPR{Repository: "acme/platform", Number: 431, State: "merged"})

	subs, err := f.SubIssues(ctx, 412)
	if err != nil || len(subs) != 1 || subs[0].Number != 413 {
		t.Fatalf("SubIssues = %+v, %v", subs, err)
	}
	if none, err := f.SubIssues(ctx, 999); err != nil || len(none) != 0 {
		t.Fatalf("an issue without sub-issues = %+v, %v", none, err)
	}
	prs, err := f.LinkedPullRequests(ctx, 413)
	if err != nil || len(prs) != 1 || prs[0].State != "merged" {
		t.Fatalf("LinkedPullRequests = %+v, %v", prs, err)
	}
	if want := []string{"sub-issues 412", "sub-issues 999", "linked-prs 413"}; !slices.Equal(f.Calls(), want) {
		t.Fatalf("Calls = %q, want %q", f.Calls(), want)
	}

	down := errors.New("github is down")
	f.FailSubIssueLists(down)
	f.FailLinkedPRs(down)
	f.FailLabeled(down)
	if _, err := f.SubIssues(ctx, 412); !errors.Is(err, down) {
		t.Fatalf("SubIssues err = %v", err)
	}
	if _, err := f.LinkedPullRequests(ctx, 413); !errors.Is(err, down) {
		t.Fatalf("LinkedPullRequests err = %v", err)
	}
	if _, err := f.Labeled(ctx, "maku/project"); !errors.Is(err, down) {
		t.Fatalf("Labeled err = %v", err)
	}
	f.FailLabeled(nil)
	if _, err := f.Labeled(ctx, "maku/project"); err != nil {
		t.Fatalf("a healed Labeled: %v", err)
	}
}

// IssueState carries the closing time of a closed issue, as the forge's does.
func TestFakeIssueStateCarriesClosedAt(t *testing.T) {
	at := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	f := NewFake()
	f.SetIssue(forge.Issue{Number: 412, State: "CLOSED", StateReason: "completed", ClosedAt: at})
	st, err := f.IssueState(t.Context(), 412)
	if err != nil || !st.Closed || !st.ClosedAt.Equal(at) {
		t.Fatalf("IssueState = %+v, %v", st, err)
	}
}
```

and pin the fake to the forge's signatures, in `internal/factory/forge/forgetest/fake_test.go`:

```diff
--- a/internal/factory/forge/forgetest/fake_test.go
+++ b/internal/factory/forge/forgetest/fake_test.go
@@ -30,6 +30,9 @@
 	PullRequest(ctx context.Context, number int) (forge.PR, error)
 	CreatePR(ctx context.Context, base, head, title, body string, draft bool) (forge.PR, error)
 	EditPR(ctx context.Context, number int, title, body string) (forge.PR, error)
+	IssueState(ctx context.Context, number int) (forge.IssueStatus, error)
+	SubIssues(ctx context.Context, number int) ([]forge.SubIssue, error)
+	LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)
 }
 
 var _ api = (*Fake)(nil)
```

- [ ] **Step 2: Run them and see them fail**

```bash
go test -race -count=1 ./internal/factory/forge/forgetest/
```

Expected: FAIL to build, `f.SetSubIssues undefined` and `*Fake does not implement api (missing method LinkedPullRequests)`.

- [ ] **Step 3: Write the fake's reads** `internal/factory/forge/forgetest/subissues.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package forgetest

import (
	"context"
	"fmt"
	"slices"

	"github.com/Smana/maku/internal/factory/forge"
)

// SetSubIssues sets the direct sub-issues SubIssues returns for issue parent.
func (f *Fake) SetSubIssues(parent int, subs ...forge.SubIssue) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.subIssues == nil {
		f.subIssues = map[int][]forge.SubIssue{}
	}
	f.subIssues[parent] = slices.Clone(subs)
}

// SubIssues implements the forge's SubIssues, recorded in Calls as "sub-issues <n>": what
// SetSubIssues stored, none for an issue it was never given, or FailSubIssueLists' error.
func (f *Fake) SubIssues(_ context.Context, n int) ([]forge.SubIssue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("sub-issues %d", n))
	if f.subListErr != nil {
		return nil, f.subListErr
	}
	return slices.Clone(f.subIssues[n]), nil
}

// FailSubIssueLists makes every SubIssues fail with err; nil heals it.
func (f *Fake) FailSubIssueLists(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subListErr = err
}

// SetLinkedPRs sets the pull requests LinkedPullRequests returns for issue n.
func (f *Fake) SetLinkedPRs(n int, prs ...forge.LinkedPR) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.linked == nil {
		f.linked = map[int][]forge.LinkedPR{}
	}
	f.linked[n] = slices.Clone(prs)
}

// LinkedPullRequests implements the forge's LinkedPullRequests, recorded in Calls as
// "linked-prs <n>": what SetLinkedPRs stored, or FailLinkedPRs' error.
func (f *Fake) LinkedPullRequests(_ context.Context, n int) ([]forge.LinkedPR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("linked-prs %d", n))
	if f.linkedErr != nil {
		return nil, f.linkedErr
	}
	return slices.Clone(f.linked[n]), nil
}

// FailLinkedPRs makes every LinkedPullRequests fail with err; nil heals it.
func (f *Fake) FailLinkedPRs(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.linkedErr = err
}

// FailLabeled makes every Labeled fail with err; nil heals it.
func (f *Fake) FailLabeled(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.labeledErr = err
}
```

- [ ] **Step 4: Add the fields, the `Labeled` failure and `ClosedAt`**, in `internal/factory/forge/forgetest/fake.go`:

```diff
--- a/internal/factory/forge/forgetest/fake.go
+++ b/internal/factory/forge/forgetest/fake.go
@@ -33,6 +33,11 @@
 
 	mu              sync.Mutex
 	labeled         map[string][]forge.Item
+	labeledErr      error
+	subIssues       map[int][]forge.SubIssue
+	subListErr      error
+	linked          map[int][]forge.LinkedPR
+	linkedErr       error
 	events          map[int][]forge.LabelEvent
 	issues          map[int]forge.Issue
 	prs             map[int]forge.PR
@@ -240,6 +245,9 @@
 func (f *Fake) Labeled(_ context.Context, label string) ([]forge.Item, error) {
 	f.mu.Lock()
 	defer f.mu.Unlock()
+	if f.labeledErr != nil {
+		return nil, f.labeledErr
+	}
 	return slices.Clone(f.labeled[label]), nil
 }
 
@@ -701,7 +709,7 @@
 		return forge.IssueStatus{Gone: true}, nil
 	}
 	if i, ok := f.issues[n]; ok && strings.EqualFold(i.State, "closed") {
-		return forge.IssueStatus{Closed: true, Reason: strings.ToLower(i.StateReason)}, nil
+		return forge.IssueStatus{Closed: true, Reason: strings.ToLower(i.StateReason), ClosedAt: i.ClosedAt}, nil
 	}
 	return forge.IssueStatus{}, nil
 }
```

- [ ] **Step 5: Run the fake's tests**

```bash
go test -race -count=1 ./internal/factory/forge/forgetest/
```

Expected: PASS.

- [ ] **Step 6: Commit, check, open PR 3**

```bash
git add internal/factory/forge/forgetest
git commit -m "test(forge): teach the fake sub-issues and linked pull requests"
task check
```

Expected: `task check` exits 0. Open the PR `feat(forge): read sub-issues and linked pull requests`. Its body lists what is not yet known about GitHub and how the code holds either way: whether a sub-issue item always carries `repository_url` (absent, the parent's repository is used) and `sub_issues_summary` (absent, the member is listed once to find out), and whether an installation token may read `closedByPullRequestsReferences` (a failed read never fails a project, Task 10).

---

## Task 6: The tree walk

**Files:**
- Create: `internal/factory/project/doc.go`, `internal/factory/project/tree.go`
- Test: `internal/factory/project/tree_test.go` (create)

**Interfaces:**
- Consumes: `forge.SubIssue` (Task 4), `v1alpha1.ProjectMember` (Task 2), `taskid.ProjectKey` (Task 1).
- Produces (package `project`):
  - the exported bounds `MaxOpenProjects`, `MaxMembers`, `MaxDepth`, `ClosedRetention`, `LinkedPRFloor`;
  - `type key struct{ repo string; number int }`, `func keyOf(repository string, number int) key` (repository lowercased);
  - `type walker struct { label string; served func(repository string) (string, bool); list func(ctx context.Context, repository string, issue int) ([]forge.SubIssue, error) }`;
  - `type tree struct { members []v1alpha1.ProjectMember; updated map[key]time.Time; unserved, truncated int32 }`;
  - `func (w walker) walk(ctx context.Context, repository string, issue int) (tree, error)`;
  - `func clip(s string, n int) string`, `func link(u string) string`, `func state(s string) string`, and the unexported bounds `maxTitle`, `maxURL`, `maxStateReason`, `maxTasks`, `maxPRs`, `labelledPage`.

Titles: every stored title goes through `clip(title, maxTitle)`: one line, valid UTF-8, no control character, at most 256 characters, the CRD's `maxLength` (which the API server counts in characters, as `clip` does). `TestWalkBoundsGitHubsText` pins it for members.

Depth: the umbrella is depth 0, its sub-issues depth 1. Members down to depth `MaxDepth` are stored; a member at depth `MaxDepth` is not listed.

- [ ] **Before Step 1: branch.** PR 4 starts from `main` once PRs 1, 2 and 3 are merged.

```bash
git switch main && git pull --ff-only && git switch -c feat/projects-poller
```

- [ ] **Step 1: Write the package contract** `internal/factory/project/doc.go`:

```go
// SPDX-License-Identifier: Apache-2.0

// Package project mirrors GitHub umbrella issues into Project objects (projects design, phase 1).
//
// An issue carrying projects.label in a served, owned repository is a project. The leader's
// Poller walks its sub-issue tree, joins each member to the Tasks that work on it and writes the
// result to a Project's status: one object the broker later reads instead of GitHub. A project
// groups and reports. Nothing here starts, stops, orders or budgets a task, and no Task or Room
// carries a project field: membership is this join, made every pass.
//
// The walk (tree.go), the join (join.go) and the status rule (status.go) are pure; the Poller
// (poller.go) does the reads and the writes. Titles and URLs are GitHub's untrusted text, stored
// bounded and stripped of control characters: whatever renders them makes them inert.
package project

import "time"

// The bounds of a mirror. Past one, the mirror says so and stops: it never grows.
const (
	// MaxOpenProjects is how many open projects one factory mirrors; the rest are refused.
	MaxOpenProjects = 20
	// MaxMembers is how many members one Project stores; the rest are counted as truncated.
	MaxMembers = 100
	// MaxDepth is how far under the umbrella a member may sit.
	MaxDepth = 8
	// ClosedRetention is how long a closed project is kept after its umbrella closed.
	ClosedRetention = 30 * 24 * time.Hour
	// LinkedPRFloor is the longest a member's linked pull requests go without being read again.
	LinkedPRFloor = 10 * time.Minute
)

// The stored bounds of GitHub's text, the Project CRD's.
const (
	maxTitle       = 256
	maxURL         = 512
	maxStateReason = 32
	maxTasks       = 8
	maxPRs         = 5
	// labelledPage is the size of the labelled list's one page: a full page may hide more.
	labelledPage = 100
)
```

- [ ] **Step 2: Write the failing tests** `internal/factory/project/tree_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/taskid"
)

const projectLabel = "maku/project"

// forest is a fake GitHub: each issue's direct sub-issues, and how often each was listed.
type forest struct {
	subs  map[key][]forge.SubIssue
	lists map[key]int
	err   error
}

func newForest() *forest { return &forest{subs: map[key][]forge.SubIssue{}, lists: map[key]int{}} }

func (f *forest) add(repo string, parent int, subs ...forge.SubIssue) {
	f.subs[keyOf(repo, parent)] = append(f.subs[keyOf(repo, parent)], subs...)
}

func (f *forest) list(_ context.Context, repo string, issue int) ([]forge.SubIssue, error) {
	f.lists[keyOf(repo, issue)]++
	if f.err != nil {
		return nil, f.err
	}
	return f.subs[keyOf(repo, issue)], nil
}

func (f *forest) walker(served ...string) walker {
	return walker{label: projectLabel, list: f.list, served: func(repo string) (string, bool) {
		for _, s := range served {
			if strings.EqualFold(s, repo) {
				return s, true
			}
		}
		return "", false
	}}
}

func sub(repo string, n, children int, labels ...string) forge.SubIssue {
	return forge.SubIssue{Repository: repo, Number: n, Title: fmt.Sprintf("issue %d", n), State: "open",
		URL: fmt.Sprintf("https://github.com/%s/issues/%d", repo, n), Children: children, Labels: labels}
}

func issues(members []v1alpha1.ProjectMember) []string {
	out := make([]string, 0, len(members))
	for _, m := range members {
		out = append(out, fmt.Sprintf("%s#%d", m.Repository, m.Issue))
	}
	return out
}

func TestWalkIsBreadthFirstAcrossRepositories(t *testing.T) {
	f := newForest()
	f.add("acme/platform", 412, sub("acme/platform", 413, 1), sub("Acme/Web", 7, 0), sub("acme/platform", 414, -1))
	f.add("acme/platform", 413, sub("acme/web", 8, 0))
	got, err := f.walker("acme/platform", "acme/web").walk(t.Context(), "acme/platform", 412)
	if err != nil {
		t.Fatal(err)
	}
	// Level by level, each repository in the config's spelling.
	want := []string{"acme/platform#413", "acme/web#7", "acme/platform#414", "acme/web#8"}
	if fmt.Sprint(issues(got.members)) != fmt.Sprint(want) {
		t.Fatalf("members = %v, want %v", issues(got.members), want)
	}
	if got.unserved != 0 || got.truncated != 0 {
		t.Fatalf("unserved %d, truncated %d", got.unserved, got.truncated)
	}
	// A member GitHub says has no sub-issue is never listed; one it said nothing about is.
	if f.lists[keyOf("acme/web", 7)] != 0 || f.lists[keyOf("acme/platform", 414)] != 1 {
		t.Fatalf("lists = %v", f.lists)
	}
	if m := got.members[0]; m.Title != "issue 413" || m.URL != "https://github.com/acme/platform/issues/413" || m.State != "open" {
		t.Fatalf("member = %+v", m)
	}
}

func TestWalkStops(t *testing.T) {
	t.Run("at a member that is itself a project", func(t *testing.T) {
		f := newForest()
		f.add("acme/platform", 412, sub("acme/platform", 500, 3, "Maku/Project"))
		f.add("acme/platform", 500, sub("acme/platform", 501, 0))
		got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 412)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.members) != 1 || got.members[0].Project != taskid.Name(taskid.ProjectKey("acme/platform", 500)) {
			t.Fatalf("members = %+v", got.members)
		}
		if f.lists[keyOf("acme/platform", 500)] != 0 {
			t.Fatal("a nested project's members are its own: never listed here")
		}
	})
	t.Run("at a repository this factory does not serve, storing nothing of it", func(t *testing.T) {
		f := newForest()
		f.add("acme/platform", 412, sub("acme/secret", 9, 2), sub("acme/platform", 413, 0))
		f.add("acme/secret", 9, sub("acme/platform", 999, 0))
		got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 412)
		if err != nil {
			t.Fatal(err)
		}
		if got.unserved != 1 || fmt.Sprint(issues(got.members)) != "[acme/platform#413]" {
			t.Fatalf("unserved %d, members %v", got.unserved, issues(got.members))
		}
		if f.lists[keyOf("acme/secret", 9)] != 0 {
			t.Fatal("an unserved member is never read")
		}
	})
	t.Run("at depth 8", func(t *testing.T) {
		f := newForest()
		parent := 1000
		for n := 1; n <= 10; n++ { // a chain: 1 under the umbrella, 2 under 1, ...
			f.add("acme/platform", parent, sub("acme/platform", n, 1))
			parent = n
		}
		got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 1000)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.members) != MaxDepth || got.members[MaxDepth-1].Issue != MaxDepth {
			t.Fatalf("members = %v, want the first %d levels", issues(got.members), MaxDepth)
		}
		if f.lists[keyOf("acme/platform", MaxDepth)] != 0 {
			t.Fatal("the deepest member is never listed")
		}
	})
	t.Run("at 100 members, counting the rest", func(t *testing.T) {
		f := newForest()
		for n := 1; n <= MaxMembers+7; n++ {
			f.add("acme/platform", 5000, sub("acme/platform", n, 0))
		}
		got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 5000)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.members) != MaxMembers || got.truncated != 7 {
			t.Fatalf("%d members, %d truncated", len(got.members), got.truncated)
		}
	})
	t.Run("on a cycle", func(t *testing.T) {
		f := newForest()
		f.add("acme/platform", 412, sub("acme/platform", 413, 1))
		f.add("acme/platform", 413, sub("acme/platform", 412, 1), sub("acme/platform", 413, 1))
		got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 412)
		if err != nil || len(got.members) != 1 {
			t.Fatalf("members = %v, %v", issues(got.members), err)
		}
	})
	t.Run("on a failed read, with no half tree", func(t *testing.T) {
		f := newForest()
		f.err = errors.New("github is down")
		got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 412)
		if !errors.Is(err, f.err) || len(got.members) != 0 {
			t.Fatalf("got %v, %v", got.members, err)
		}
	})
}

func TestWalkBoundsGitHubsText(t *testing.T) {
	f := newForest()
	s := sub("acme/platform", 413, 0)
	s.Title = "  a title\nwith a break " + strings.Repeat("é", 300)
	s.URL = "https://github.com/" + strings.Repeat("x", 600)
	s.State, s.StateReason, s.UpdatedAt = "CLOSED", strings.Repeat("r", 40), time.Unix(1700000000, 0)
	f.add("acme/platform", 412, s)
	got, err := f.walker("acme/platform").walk(t.Context(), "acme/platform", 412)
	if err != nil {
		t.Fatal(err)
	}
	m := got.members[0]
	if n := len([]rune(m.Title)); n != maxTitle || strings.ContainsAny(m.Title, "\n\r") || !strings.HasPrefix(m.Title, "a title with a break") {
		t.Errorf("title = %d runes, %q", n, m.Title)
	}
	if m.URL != "" || m.State != "closed" || len(m.StateReason) != maxStateReason {
		t.Errorf("member = %+v", m)
	}
	if !got.updated[keyOf("acme/platform", 413)].Equal(time.Unix(1700000000, 0)) {
		t.Errorf("updated = %v", got.updated)
	}
}

func TestLink(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/acme/platform/issues/1": "https://github.com/acme/platform/issues/1",
		"http://github.com/acme/platform/issues/1":  "",
		"javascript:alert(1)":                       "",
		"https://github.com/a b":                    "",
		"":                                          "",
	} {
		if got := link(in); got != want {
			t.Errorf("link(%q) = %q, want %q", in, got, want)
		}
	}
}
```

- [ ] **Step 3: Run them and see them fail**

```bash
go test -race -count=1 ./internal/factory/project/ -run 'Walk|Link'
```

Expected: FAIL to build, `undefined: walker`, `undefined: keyOf`, `undefined: link`.

- [ ] **Step 4: Write the walk** `internal/factory/project/tree.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/taskid"
)

// key names an issue or a pull request across repositories; GitHub compares names without case.
type key struct {
	repo   string
	number int
}

func keyOf(repository string, number int) key {
	return key{repo: strings.ToLower(repository), number: number}
}

// walker reads one umbrella's tree.
type walker struct {
	// label is projects.label: a member carrying it is its own project.
	label string
	// served answers a repository's configured spelling, and whether this factory serves and owns it.
	served func(repository string) (string, bool)
	// list is one issue's direct sub-issues, read with that repository's own forge.
	list func(ctx context.Context, repository string, issue int) ([]forge.SubIssue, error)
}

// tree is what a walk found.
type tree struct {
	members []v1alpha1.ProjectMember
	// updated is each member's updated_at, the cue to read its linked pull requests again.
	updated   map[key]time.Time
	unserved  int32
	truncated int32
}

type node struct {
	repo  string
	issue int
	depth int
}

// walk reads the tree under the umbrella breadth-first. It stops at a member that is itself a
// project (one row carrying that project's id, its descendants left to it), at a member in a
// repository this factory does not serve (counted, never stored: not even its title), at MaxDepth
// and at MaxMembers (the rest counted in truncated, a lower bound since they are not descended).
// A failed read fails the walk: a half tree is never a mirror.
func (w walker) walk(ctx context.Context, repository string, issue int) (tree, error) {
	out := tree{updated: map[key]time.Time{}}
	seen := map[key]bool{keyOf(repository, issue): true}
	queue := []node{{repo: repository, issue: issue}}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		subs, err := w.list(ctx, at.repo, at.issue)
		if err != nil {
			return tree{}, err
		}
		for _, s := range subs {
			k := keyOf(s.Repository, s.Number)
			if seen[k] || s.Number < 1 {
				continue
			}
			seen[k] = true
			repo, ok := w.served(s.Repository)
			if !ok {
				out.unserved++
				continue
			}
			if len(out.members) >= MaxMembers {
				out.truncated++
				continue
			}
			m := v1alpha1.ProjectMember{
				Repository:  repo,
				Issue:       int32(s.Number), //nolint:gosec // an issue number, GitHub's int32
				Title:       clip(s.Title, maxTitle),
				URL:         link(s.URL),
				State:       state(s.State),
				StateReason: clip(s.StateReason, maxStateReason),
			}
			nested := hasLabel(s.Labels, w.label)
			if nested {
				m.Project = taskid.Name(taskid.ProjectKey(repo, s.Number))
			}
			out.members = append(out.members, m)
			out.updated[k] = s.UpdatedAt
			if !nested && s.Children != 0 && at.depth+1 < MaxDepth {
				queue = append(queue, node{repo: repo, issue: s.Number, depth: at.depth + 1})
			}
		}
	}
	return out, nil
}

func hasLabel(labels []string, label string) bool {
	for _, l := range labels {
		if strings.EqualFold(l, label) {
			return true
		}
	}
	return false
}

// state is GitHub's issue state as the Project CRD spells it.
func state(s string) string {
	if strings.EqualFold(s, v1alpha1.ProjectClosed) {
		return v1alpha1.ProjectClosed
	}
	return v1alpha1.ProjectOpen
}

// clip is s as one line of at most n characters: valid UTF-8, no control character.
func clip(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// link is an https URL that fits the CRD's bound, or nothing: half a URL is a wrong link.
func link(u string) string {
	if len(u) > maxURL || !strings.HasPrefix(u, "https://") || strings.ContainsFunc(u, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return ""
	}
	return u
}
```

- [ ] **Step 5: Run the tests**

```bash
go test -race -count=1 ./internal/factory/project/ -run 'Walk|Link'
```

Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/factory/project
git commit -m "feat(project): walk an umbrella's sub-issue tree"
```

---

## Task 7: The join: tasks, cost, pull requests, coordination children

**Files:**
- Create: `internal/factory/project/join.go`
- Test: `internal/factory/project/join_test.go` (create)

**Interfaces:**
- Consumes: Task 6's `key`, `keyOf`, `link`, `maxTasks`, `maxPRs`; `v1alpha1.Task`, `v1alpha1.TerminalPhase`, `v1alpha1.PullRequestRef`, `v1alpha1.CoordinationParent`, the phase constants; `forge.LinkedPR`.
- Produces:
  - `func byIssue(tasks []v1alpha1.Task) map[key][]*v1alpha1.Task`: the Tasks working on each issue; review tasks left out;
  - `type ref struct{ repo string; issue int }`, `func coordinationChildren(members []v1alpha1.ProjectMember, tasks []v1alpha1.Task) []ref`;
  - `func join(members []v1alpha1.ProjectMember, tasks []v1alpha1.Task, previous []v1alpha1.ProjectMember, linked map[key][]v1alpha1.ProjectPullRequest) []v1alpha1.ProjectMember`: a copy of `members` with `Tasks` and `PullRequests` filled; `previous` is the stored status's members, `linked` what GitHub links to the members no task works on;
  - `func linkedPRs(in []forge.LinkedPR) []v1alpha1.ProjectPullRequest`.
- Test helpers other test files of the package use: `t0`, `task(name, repo, issue, age, edit...)`, `phase`, `cost`, `pull`, `review`, `member`.

- [ ] **Step 1: Write the failing tests** `internal/factory/project/join_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

var t0 = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)

// task is a Task on repo#issue, created age minutes after t0.
func task(name, repo string, issue, age int, edit ...func(*v1alpha1.Task)) v1alpha1.Task {
	t := v1alpha1.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "agent-system", CreationTimestamp: metav1.NewTime(t0.Add(time.Duration(age) * time.Minute))},
		Spec:       v1alpha1.TaskSpec{Source: v1alpha1.Source{Kind: "issue"}, Repository: repo, Issue: issue},
		Status:     v1alpha1.TaskStatus{Phase: v1alpha1.PhaseImplementing},
	}
	for _, e := range edit {
		e(&t)
	}
	return t
}

func phase(p string) func(*v1alpha1.Task) { return func(t *v1alpha1.Task) { t.Status.Phase = p } }
func cost(c int64) func(*v1alpha1.Task) {
	return func(t *v1alpha1.Task) { t.Status.Usage.CostMicroUSD = c }
}
func pull(n int) func(*v1alpha1.Task) {
	return func(t *v1alpha1.Task) {
		t.Status.PullRequest = &v1alpha1.PullRequestRef{Number: n, URL: fmt.Sprintf("https://github.com/%s/pull/%d", t.Spec.Repository, n)}
	}
}

// review is a review task of repo's pull request pr.
func review(name, repo string, pr, age int) v1alpha1.Task {
	return task(name, repo, 0, age, func(t *v1alpha1.Task) {
		t.Spec.Source = v1alpha1.Source{Kind: "review", Ref: fmt.Sprintf("%s#%d", repo, pr)}
	})
}

func member(repo string, issue int) v1alpha1.ProjectMember {
	return v1alpha1.ProjectMember{Repository: repo, Issue: int32(issue), State: v1alpha1.ProjectOpen}
}

func TestJoinTasks(t *testing.T) {
	m := []v1alpha1.ProjectMember{member("acme/platform", 413)}
	for name, tc := range map[string]struct {
		tasks    []v1alpha1.Task
		previous []v1alpha1.ProjectTask
		want     []v1alpha1.ProjectTask
	}{
		"newest first, ended from the terminal phase": {
			tasks: []v1alpha1.Task{
				task("aaaaaaa2", "acme/platform", 413, 0, phase(v1alpha1.PhaseDone), cost(100)),
				task("aaaaaaa3", "Acme/Platform", 413, 5, cost(50)), // GitHub compares names without case
				task("aaaaaaa4", "acme/platform", 413, 2, phase(v1alpha1.PhaseEscalated)),
			},
			want: []v1alpha1.ProjectTask{{Name: "aaaaaaa3", CostMicroUSD: 50}, {Name: "aaaaaaa4"}, {Name: "aaaaaaa2", CostMicroUSD: 100, Ended: true}},
		},
		"a fix task carries its issue, so it counts under it": {
			tasks: []v1alpha1.Task{task("aaaaaaa2", "acme/platform", 413, 0, phase(v1alpha1.PhaseDone)), task("fixfixf2", "acme/platform", 413, 9)},
			want:  []v1alpha1.ProjectTask{{Name: "fixfixf2"}, {Name: "aaaaaaa2", Ended: true}},
		},
		"a cost never drops below what was recorded": {
			tasks:    []v1alpha1.Task{task("aaaaaaa2", "acme/platform", 413, 0, cost(50))},
			previous: []v1alpha1.ProjectTask{{Name: "aaaaaaa2", CostMicroUSD: 80}},
			want:     []v1alpha1.ProjectTask{{Name: "aaaaaaa2", CostMicroUSD: 80}},
		},
		"a deleted task stays, ended, with its last cost": {
			tasks:    []v1alpha1.Task{task("aaaaaaa3", "acme/platform", 413, 5, cost(10))},
			previous: []v1alpha1.ProjectTask{{Name: "aaaaaaa3", CostMicroUSD: 10}, {Name: "aaaaaaa2", CostMicroUSD: 500}},
			want:     []v1alpha1.ProjectTask{{Name: "aaaaaaa3", CostMicroUSD: 10}, {Name: "aaaaaaa2", CostMicroUSD: 500, Ended: true}},
		},
		"another issue's and another repository's tasks are not this member's": {
			tasks: []v1alpha1.Task{task("aaaaaaa2", "acme/platform", 414, 0), task("aaaaaaa3", "acme/web", 413, 0)},
		},
	} {
		t.Run(name, func(t *testing.T) {
			prev := []v1alpha1.ProjectMember{member("acme/platform", 413)}
			prev[0].Tasks = tc.previous
			got := join(m, tc.tasks, prev, nil)
			if !reflect.DeepEqual(got[0].Tasks, tc.want) {
				t.Fatalf("tasks = %+v\n   want %+v", got[0].Tasks, tc.want)
			}
		})
	}

	t.Run("eight at most, the newest", func(t *testing.T) {
		var tasks []v1alpha1.Task
		for i := range 10 {
			tasks = append(tasks, task(fmt.Sprintf("task%04d", i), "acme/platform", 413, i))
		}
		got := join(m, tasks, nil, nil)[0].Tasks
		if len(got) != maxTasks || got[0].Name != tasks[9].Name || got[7].Name != tasks[2].Name {
			t.Fatalf("tasks = %+v", got)
		}
	})
	if got := join(m, nil, nil, nil); len(got) != 1 || got[0].Tasks != nil || len(m[0].Tasks) != 0 {
		t.Fatalf("a member without a task = %+v", got)
	}
}

func TestJoinPullRequests(t *testing.T) {
	merged := metav1.NewTime(t0)
	linked := map[key][]v1alpha1.ProjectPullRequest{
		keyOf("acme/platform", 413): {{Repository: "acme/platform", Number: 900, State: "open"}},
		keyOf("acme/web", 7):        {{Repository: "acme/web", Number: 12, State: "merged"}},
	}
	members := []v1alpha1.ProjectMember{member("acme/platform", 413), member("acme/web", 7), member("acme/platform", 414)}
	tasks := []v1alpha1.Task{
		task("aaaaaaa2", "acme/platform", 413, 0, pull(431), phase(v1alpha1.PhaseClosed)),
		task("aaaaaaa3", "acme/platform", 413, 5, pull(440)),
		task("aaaaaaa4", "acme/platform", 413, 6, pull(440)), // the same pull request, once
		task("aaaaaaa5", "acme/platform", 413, 7, pull(450), func(t *v1alpha1.Task) { t.Status.PullRequest.MergedAt = &merged }),
		task("aaaaaaa6", "acme/platform", 413, 8, pull(460), phase(v1alpha1.PhaseDone)),
		task("aaaaaaa7", "acme/platform", 414, 0), // a task and no pull request yet
		review("rrrrrrr2", "acme/platform", 431, 20),
		review("rrrrrrr3", "acme/web", 12, 21),
		review("rrrrrrr4", "acme/web", 999, 22), // no member carries it
	}
	got := join(members, tasks, nil, linked)

	want := []v1alpha1.ProjectPullRequest{
		{Repository: "acme/platform", Number: 460, State: "merged", URL: "https://github.com/acme/platform/pull/460"},
		{Repository: "acme/platform", Number: 450, State: "merged", URL: "https://github.com/acme/platform/pull/450"},
		{Repository: "acme/platform", Number: 440, State: "open", URL: "https://github.com/acme/platform/pull/440"},
		{Repository: "acme/platform", Number: 431, State: "closed", URL: "https://github.com/acme/platform/pull/431"},
	}
	if !reflect.DeepEqual(got[0].PullRequests, want) {
		t.Errorf("a member with tasks shows their pull requests, never the linked ones:\n got %+v\nwant %+v", got[0].PullRequests, want)
	}
	if !reflect.DeepEqual(got[1].PullRequests, linked[keyOf("acme/web", 7)]) {
		t.Errorf("a member without a task shows the linked ones: %+v", got[1].PullRequests)
	}
	if got[2].PullRequests != nil {
		t.Errorf("a member with a task and no pull request shows none: %+v", got[2].PullRequests)
	}
	// A review task counts under the member whose pull request it reviews, linked or its task's.
	if names := taskNames(got[0]); fmt.Sprint(names) != "[rrrrrrr2 aaaaaaa6 aaaaaaa5 aaaaaaa4 aaaaaaa3 aaaaaaa2]" {
		t.Errorf("tasks of acme/platform#413 = %v", names)
	}
	if names := taskNames(got[1]); fmt.Sprint(names) != "[rrrrrrr3]" {
		t.Errorf("tasks of acme/web#7 = %v", names)
	}

	t.Run("five at most", func(t *testing.T) {
		var many []v1alpha1.Task
		for i := range 7 {
			many = append(many, task(fmt.Sprintf("bbbbbbb%d", i+2), "acme/platform", 413, i, pull(500+i)))
		}
		if prs := join(members[:1], many, nil, nil)[0].PullRequests; len(prs) != maxPRs || prs[0].Number != 506 {
			t.Fatalf("pull requests = %+v", prs)
		}
	})
}

func taskNames(m v1alpha1.ProjectMember) []string {
	var out []string
	for _, t := range m.Tasks {
		out = append(out, t.Name)
	}
	return out
}

// A coordination parent's children are issues GitHub does not list under the umbrella: they
// join the project through their parent task.
func TestCoordinationChildren(t *testing.T) {
	child := func(name, repo string, issue int, parent, kind string) v1alpha1.Task {
		return task(name, repo, issue, 1, func(t *v1alpha1.Task) {
			t.Spec.Kind = kind
			t.Spec.CoordinationParent = &v1alpha1.CoordinationParent{Task: parent}
		})
	}
	members := []v1alpha1.ProjectMember{member("acme/platform", 413), member("acme/platform", 414)}
	tasks := []v1alpha1.Task{
		task("ppppppp2", "acme/platform", 413, 0, func(t *v1alpha1.Task) { t.Spec.Kind = v1alpha1.TaskKindCoordination }),
		child("ccccccc2", "acme/web", 7, "ppppppp2", ""),
		child("ccccccc3", "Acme/API", 3, "ppppppp2", ""),
		child("ccccccc4", "acme/web", 7, "ppppppp2", ""),                                // the same issue, once
		child("ccccccc5", "acme/platform", 414, "ppppppp2", ""),                         // already a member
		child("ccccccc6", "acme/platform", 0, "ppppppp2", v1alpha1.TaskKindIntegration), // an integration task has no issue
		child("ccccccc7", "acme/web", 9, "zzzzzzz2", ""),                                // its parent works on no member
		task("zzzzzzz2", "acme/platform", 999, 0),
	}
	got := coordinationChildren(members, tasks)
	if want := []ref{{repo: "Acme/API", issue: 3}, {repo: "acme/web", issue: 7}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("children = %+v, want %+v", got, want)
	}
	if got := coordinationChildren(members, nil); got != nil {
		t.Fatalf("no task, no child: %+v", got)
	}
}

func TestLinkedPRsKeepsWhatTheCRDAccepts(t *testing.T) {
	in := []forge.LinkedPR{
		{Repository: "acme/platform", Number: 431, State: "MERGED", URL: "https://github.com/acme/platform/pull/431"},
		{Repository: "acme/platform", Number: 0, State: "open"},
		{Repository: "not a repository", Number: 5, State: "open"},
		{Repository: "acme/platform", Number: 6, State: "draft"},
		{Repository: "acme/web", Number: 7, State: "closed", URL: "javascript:alert(1)"},
	}
	want := []v1alpha1.ProjectPullRequest{
		{Repository: "acme/platform", Number: 431, State: "merged", URL: "https://github.com/acme/platform/pull/431"},
		{Repository: "acme/web", Number: 7, State: "closed"},
	}
	if got := linkedPRs(in); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	var many []forge.LinkedPR
	for n := 1; n <= 9; n++ {
		many = append(many, forge.LinkedPR{Repository: "acme/platform", Number: n, State: "open"})
	}
	if got := linkedPRs(many); len(got) != maxPRs {
		t.Fatalf("%d kept, want %d", len(got), maxPRs)
	}
}
```

- [ ] **Step 2: Run them and see them fail**

```bash
go test -race -count=1 ./internal/factory/project/ -run 'Join|CoordinationChildren|LinkedPRs'
```

Expected: FAIL to build, `undefined: join`, `undefined: coordinationChildren`, `undefined: linkedPRs`.

- [ ] **Step 3: Write the join** `internal/factory/project/join.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/forge"
)

// repositoryName is the Project CRD's pattern for an owner/name.
var repositoryName = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// sourceReview is the source kind of a review task: it has no issue, its ref is "<repo>#<pr>".
const sourceReview = "review"

// ref names an issue to add as a member.
type ref struct {
	repo  string
	issue int
}

// byIssue groups the Tasks that work on an issue: the first task, its retries and its fix tasks
// all carry the issue's repository and number.
func byIssue(tasks []v1alpha1.Task) map[key][]*v1alpha1.Task {
	out := map[key][]*v1alpha1.Task{}
	for i := range tasks {
		t := &tasks[i]
		if t.Spec.Issue < 1 || t.Spec.Source.Kind == sourceReview {
			continue
		}
		k := keyOf(t.Spec.Repository, t.Spec.Issue)
		out[k] = append(out[k], t)
	}
	return out
}

// coordinationChildren are the issues of the child tasks whose coordination parent works on a
// member: they belong to the project though GitHub does not list them as sub-issues. Those
// already members are left out; the order is by repository, then issue.
func coordinationChildren(members []v1alpha1.ProjectMember, tasks []v1alpha1.Task) []ref {
	member := map[key]bool{}
	for _, m := range members {
		member[keyOf(m.Repository, int(m.Issue))] = true
	}
	parents := map[string]bool{} // the names of the tasks working on a member
	for i := range tasks {
		t := &tasks[i]
		if t.Spec.Issue > 0 && member[keyOf(t.Spec.Repository, t.Spec.Issue)] {
			parents[t.Name] = true
		}
	}
	var out []ref
	for i := range tasks {
		t := &tasks[i]
		p := t.Spec.CoordinationParent
		if p == nil || t.Spec.Kind != "" || t.Spec.Issue < 1 || !parents[p.Task] {
			continue
		}
		k := keyOf(t.Spec.Repository, t.Spec.Issue)
		if member[k] {
			continue
		}
		member[k] = true
		out = append(out, ref{repo: t.Spec.Repository, issue: t.Spec.Issue})
	}
	slices.SortFunc(out, func(a, b ref) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.repo), strings.ToLower(b.repo)), cmp.Compare(a.issue, b.issue))
	})
	return out
}

// join fills each member's tasks and pull requests.
//
// Tasks: the live ones newest first, then those a previous pass recorded and that are gone, kept
// as ended with their last cost, eight at most. A task's cost never drops below what was recorded.
// A review task counts under the member whose pull request it reviews.
//
// Pull requests: a member with a live task shows its tasks' pull requests; one without shows
// linked, what GitHub links to the issue as closing it.
func join(members []v1alpha1.ProjectMember, tasks []v1alpha1.Task, previous []v1alpha1.ProjectMember, linked map[key][]v1alpha1.ProjectPullRequest) []v1alpha1.ProjectMember {
	live := byIssue(tasks)
	exists := map[string]bool{}
	for i := range tasks {
		exists[tasks[i].Name] = true
	}
	before := map[key][]v1alpha1.ProjectTask{}
	for _, m := range previous {
		before[keyOf(m.Repository, int(m.Issue))] = m.Tasks
	}

	out := slices.Clone(members)
	working := make([][]*v1alpha1.Task, len(out))
	carrier := map[key]int{} // a pull request's member
	for i := range out {
		k := keyOf(out[i].Repository, int(out[i].Issue))
		working[i] = slices.Clone(live[k])
		newestFirst(working[i])
		out[i].PullRequests = linked[k]
		if len(working[i]) > 0 {
			out[i].PullRequests = taskPRs(out[i].Repository, working[i])
		}
		if len(out[i].PullRequests) > maxPRs {
			out[i].PullRequests = out[i].PullRequests[:maxPRs]
		}
		for _, pr := range out[i].PullRequests {
			if _, taken := carrier[keyOf(pr.Repository, int(pr.Number))]; !taken {
				carrier[keyOf(pr.Repository, int(pr.Number))] = i
			}
		}
	}
	for i := range tasks {
		t := &tasks[i]
		if t.Spec.Source.Kind != sourceReview {
			continue
		}
		if at, ok := carrier[reviewed(t)]; ok {
			working[at] = append(working[at], t)
		}
	}
	for i := range out {
		newestFirst(working[i])
		k := keyOf(out[i].Repository, int(out[i].Issue))
		cost := map[string]int64{}
		for _, pt := range before[k] {
			cost[pt.Name] = pt.CostMicroUSD
		}
		var rows []v1alpha1.ProjectTask
		for _, t := range working[i] {
			rows = append(rows, v1alpha1.ProjectTask{Name: t.Name, Ended: v1alpha1.TerminalPhase(t.Status.Phase),
				CostMicroUSD: max(cost[t.Name], t.Status.Usage.CostMicroUSD)})
		}
		for _, pt := range before[k] {
			if !exists[pt.Name] { // the Task is gone: its last cost stays
				rows = append(rows, v1alpha1.ProjectTask{Name: pt.Name, CostMicroUSD: pt.CostMicroUSD, Ended: true})
			}
		}
		if len(rows) > maxTasks {
			rows = rows[:maxTasks]
		}
		out[i].Tasks = rows
	}
	return out
}

func newestFirst(ts []*v1alpha1.Task) {
	slices.SortStableFunc(ts, func(a, b *v1alpha1.Task) int {
		return cmp.Or(b.CreationTimestamp.Compare(a.CreationTimestamp.Time), cmp.Compare(a.Name, b.Name))
	})
}

// taskPRs are the pull requests of a member's tasks, newest task first, each number once.
func taskPRs(repository string, ts []*v1alpha1.Task) []v1alpha1.ProjectPullRequest {
	var out []v1alpha1.ProjectPullRequest
	seen := map[int]bool{}
	for _, t := range ts {
		pr := t.Status.PullRequest
		if pr == nil || pr.Number < 1 || seen[pr.Number] {
			continue
		}
		seen[pr.Number] = true
		out = append(out, v1alpha1.ProjectPullRequest{Repository: repository, Number: int32(pr.Number), //nolint:gosec // a pull request number, GitHub's int32
			State: prState(t), URL: link(pr.URL)})
	}
	return out
}

// prState reads a task's pull request state from what the Task records, since a Task stores no
// such field: merged once a merge is recorded or the task is past its merge, closed when the
// task ended Closed, open otherwise.
func prState(t *v1alpha1.Task) string {
	pr := t.Status.PullRequest
	switch {
	case pr.MergedAt != nil || pr.MergeCommitSHA != "":
		return "merged"
	case slices.Contains([]string{v1alpha1.PhaseMerged, v1alpha1.PhaseVerifying, v1alpha1.PhaseDone, v1alpha1.PhaseReverted}, t.Status.Phase):
		return "merged"
	case t.Status.Phase == v1alpha1.PhaseClosed:
		return "closed"
	default:
		return "open"
	}
}

// reviewed is the pull request a review task reviews, from its source ref "<repo>#<number>".
func reviewed(t *v1alpha1.Task) key {
	repo, num, ok := strings.Cut(t.Spec.Source.Ref, "#")
	n, err := strconv.Atoi(num)
	if !ok || err != nil || n < 1 {
		return key{}
	}
	return keyOf(repo, n)
}

// linkedPRs are GitHub's linked pull requests as the Project stores them: a known state, a
// repository name the CRD accepts, five at most.
func linkedPRs(in []forge.LinkedPR) []v1alpha1.ProjectPullRequest {
	var out []v1alpha1.ProjectPullRequest
	for _, p := range in {
		if p.Number < 1 || len(p.Repository) > 140 || !repositoryName.MatchString(p.Repository) || len(out) == maxPRs {
			continue
		}
		st := strings.ToLower(p.State)
		if st != "open" && st != "closed" && st != "merged" {
			continue
		}
		out = append(out, v1alpha1.ProjectPullRequest{Repository: p.Repository, Number: int32(p.Number), State: st, URL: link(p.URL)}) //nolint:gosec // a pull request number, GitHub's int32
	}
	return out
}
```

- [ ] **Step 4: Run the tests**

```bash
go test -race -count=1 ./internal/factory/project/ -run 'Join|CoordinationChildren|LinkedPRs'
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/project/join.go internal/factory/project/join_test.go
git commit -m "feat(project): join members to tasks, costs and pull requests"
```

---

## Task 8: The status write rule and the `Synced` condition

**Files:**
- Create: `internal/factory/project/status.go`
- Test: `internal/factory/project/status_test.go` (create)

**Interfaces:**
- Consumes: `v1alpha1.ProjectStatus` and its generated `DeepCopy`, `v1alpha1.ConditionProjectSynced`, the four `ReasonProject...` constants; `k8s.io/apimachinery/pkg/api/meta`, `k8s.io/apimachinery/pkg/api/equality`.
- Produces:
  - `func heartbeat(period time.Duration) time.Duration` (1.5 periods);
  - `func synced(stored, built v1alpha1.ProjectStatus, now time.Time, period time.Duration) (v1alpha1.ProjectStatus, bool)`: `built` carries no condition and no `observedAt`; the result is the status to store and whether to write it;
  - `func unsynced(stored v1alpha1.ProjectStatus, reason string, now time.Time) (v1alpha1.ProjectStatus, bool)`: the last mirror with `Synced=False`, written only when the condition changes;
  - `var syncedMessage map[string]string`: one fixed sentence per reason.

The exact rule: after a pass that read GitHub, build the next status (the mirror, the stored conditions with `Synced=True`, the stored `observedAt`). Write it when it differs from the stored one under `equality.Semantic.DeepEqual` (so an empty list equals an absent one, and times compare as instants), or when the stored `observedAt` is absent or at least `heartbeat(period)` old. On a write, and only then, `observedAt` becomes the pass's time, truncated to the second. After a pass that could not refresh the mirror, nothing but the condition changes, and `observedAt` keeps saying how old the mirror is.

- [ ] **Step 1: Write the failing tests** `internal/factory/project/status_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

const minute = time.Minute

func mirror(titles ...string) v1alpha1.ProjectStatus {
	st := v1alpha1.ProjectStatus{Title: "SSO for tenants", State: v1alpha1.ProjectOpen}
	for i, title := range titles {
		st.Members = append(st.Members, v1alpha1.ProjectMember{Repository: "acme/platform", Issue: int32(413 + i), Title: title, State: v1alpha1.ProjectOpen})
	}
	return st
}

func syncedCondition(t *testing.T, st v1alpha1.ProjectStatus) metav1.Condition {
	t.Helper()
	c := meta.FindStatusCondition(st.Conditions, v1alpha1.ConditionProjectSynced)
	if c == nil {
		t.Fatalf("no Synced condition in %+v", st.Conditions)
	}
	return *c
}

// The write rule: a status is written when the mirror changed, or when observedAt is one and a
// half periods old. An unchanged project is therefore written every second pass.
func TestSyncedWritesOnChangeOrHeartbeat(t *testing.T) {
	first, write := synced(v1alpha1.ProjectStatus{}, mirror("Add the claim"), t0, minute)
	if !write || !first.ObservedAt.Time.Equal(t0) {
		t.Fatalf("a first mirror is written at the pass's time: %v, %+v", write, first.ObservedAt)
	}
	if c := syncedCondition(t, first); c.Status != metav1.ConditionTrue || c.Reason != v1alpha1.ReasonProjectSynced || !c.LastTransitionTime.Time.Equal(t0) {
		t.Fatalf("condition = %+v", c)
	}

	for name, tc := range map[string]struct {
		built v1alpha1.ProjectStatus
		after time.Duration
		write bool
	}{
		"nothing changed, the next pass":     {mirror("Add the claim"), minute, false},
		"nothing changed, a heartbeat later": {mirror("Add the claim"), 90 * time.Second, true},
		"nothing changed, the second pass":   {mirror("Add the claim"), 2 * minute, true},
		"a member's title changed":           {mirror("Add the claim to the token"), minute, true},
		"a member joined":                    {mirror("Add the claim", "Tenant login"), minute, true},
		"an empty list is no change from a nil one": {func() v1alpha1.ProjectStatus {
			m := mirror("Add the claim")
			m.Members[0].Tasks = []v1alpha1.ProjectTask{}
			return m
		}(), minute, false},
	} {
		t.Run(name, func(t *testing.T) {
			now := t0.Add(tc.after)
			next, write := synced(first, tc.built, now, minute)
			if write != tc.write {
				t.Fatalf("write = %v, want %v", write, tc.write)
			}
			want := t0
			if tc.write {
				want = now
			}
			if !next.ObservedAt.Time.Equal(want) {
				t.Fatalf("observedAt = %v, want %v", next.ObservedAt, want)
			}
			if c := syncedCondition(t, next); !c.LastTransitionTime.Time.Equal(t0) {
				t.Fatalf("the condition did not change, so its transition time stays: %+v", c)
			}
		})
	}
}

// A pass that could not read GitHub keeps the mirror and its age, and says why once, in fixed
// words.
func TestUnsyncedKeepsTheLastMirror(t *testing.T) {
	first, _ := synced(v1alpha1.ProjectStatus{}, mirror("Add the claim"), t0, minute)

	failed, write := unsynced(first, v1alpha1.ReasonProjectGitHubUnavailable, t0.Add(minute))
	if !write {
		t.Fatal("the first failure is written")
	}
	c := syncedCondition(t, failed)
	if c.Status != metav1.ConditionFalse || c.Reason != "github_unavailable" || c.Message != "GitHub could not be read. This is the last mirror." {
		t.Fatalf("condition = %+v", c)
	}
	if !failed.ObservedAt.Time.Equal(t0) || len(failed.Members) != 1 || failed.Members[0].Title != "Add the claim" {
		t.Fatalf("the mirror or its age moved: %+v", failed)
	}
	if _, write := unsynced(failed, v1alpha1.ReasonProjectGitHubUnavailable, t0.Add(2*minute)); write {
		t.Fatal("the same failure is not written twice")
	}
	if other, write := unsynced(failed, v1alpha1.ReasonProjectOverLimit, t0.Add(2*minute)); !write || syncedCondition(t, other).Reason != "over_limit" {
		t.Fatal("another reason is written")
	}

	// The next pass that reads GitHub writes, whatever the mirror: the condition changed.
	healed, write := synced(failed, mirror("Add the claim"), t0.Add(70*time.Second), minute)
	if c := syncedCondition(t, healed); !write || c.Status != metav1.ConditionTrue || !c.LastTransitionTime.Time.Equal(t0.Add(70*time.Second)) {
		t.Fatalf("write = %v, condition = %+v", write, c)
	}
	for reason, message := range syncedMessage {
		if message == "" || len(message) > 120 {
			t.Errorf("%s has no bounded message", reason)
		}
	}
}
```

- [ ] **Step 2: Run them and see them fail**

```bash
go test -race -count=1 ./internal/factory/project/ -run 'Synced|Unsynced'
```

Expected: FAIL to build, `undefined: synced`, `undefined: unsynced`, `undefined: syncedMessage`.

- [ ] **Step 3: Write the rule** `internal/factory/project/status.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"slices"
	"time"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
)

// The Synced condition's messages: fixed words, one per reason, never an error's text, which
// could echo an issue's.
var syncedMessage = map[string]string{
	v1alpha1.ReasonProjectSynced:            "The last pass read GitHub.",
	v1alpha1.ReasonProjectGitHubUnavailable: "GitHub could not be read. This is the last mirror.",
	v1alpha1.ReasonProjectUnserved:          "This factory no longer serves the umbrella's repository. This is the last mirror.",
	v1alpha1.ReasonProjectOverLimit:         "More projects are open than this factory mirrors. This one is not refreshed.",
}

// heartbeat is how old observedAt may grow on a project nothing changed in: one and a half
// periods, so an unchanged project is written every second pass and never every pass.
func heartbeat(period time.Duration) time.Duration { return period + period/2 }

// synced is the status to store after a pass that read GitHub, and whether to write it. built
// is the mirror just read: no condition, no observedAt. The status is written when it differs
// from the stored one, observedAt aside, or when observedAt is a heartbeat old; observedAt
// moves on every write and only then.
func synced(stored, built v1alpha1.ProjectStatus, now time.Time, period time.Duration) (v1alpha1.ProjectStatus, bool) {
	next := *built.DeepCopy()
	next.Conditions = slices.Clone(stored.Conditions)
	meta.SetStatusCondition(&next.Conditions, condition(metav1.ConditionTrue, v1alpha1.ReasonProjectSynced, now))
	next.ObservedAt = stored.ObservedAt
	stale := stored.ObservedAt == nil || now.Sub(stored.ObservedAt.Time) >= heartbeat(period)
	if !stale && apiequality.Semantic.DeepEqual(stored, next) {
		return stored, false
	}
	at := metav1.NewTime(now.Truncate(time.Second))
	next.ObservedAt = &at
	return next, true
}

// unsynced is the status to store after a pass that could not refresh the mirror, and whether to
// write it: the last mirror and its observedAt untouched, Synced False with reason. It is
// written once, when the condition changes.
func unsynced(stored v1alpha1.ProjectStatus, reason string, now time.Time) (v1alpha1.ProjectStatus, bool) {
	next := *stored.DeepCopy()
	changed := meta.SetStatusCondition(&next.Conditions, condition(metav1.ConditionFalse, reason, now))
	return next, changed
}

func condition(status metav1.ConditionStatus, reason string, now time.Time) metav1.Condition {
	return metav1.Condition{Type: v1alpha1.ConditionProjectSynced, Status: status, Reason: reason,
		Message: syncedMessage[reason], LastTransitionTime: metav1.NewTime(now.Truncate(time.Second))}
}
```

- [ ] **Step 4: Run the tests**

```bash
go test -race -count=1 ./internal/factory/project/ -run 'Synced|Unsynced'
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/factory/project/status.go internal/factory/project/status_test.go
git commit -m "feat(project): write a status only when the mirror changed"
```

---

## Task 9: The metrics

**Files:**
- Create: `internal/factory/fmetrics/projects.go`
- Modify: `internal/factory/fmetrics/fmetrics.go:252` (`Set`), `:560` (`New`)
- Test: `internal/factory/fmetrics/projects_test.go` (create)
- Modify: `website/content/docs/reference/metrics.md:178`

**Interfaces:**
- Consumes: `oneOf` (`fmetrics.go:173`), the test rig `rig` and `scheme` (`fmetrics_test.go:29-60`).
- Produces: `func (s *Set) Projects(ctx context.Context, open, closed int)` (gauge `agent_factory_projects{state}`, served as `maku_factory_projects`) and `func (s *Set) ProjectSync(ctx context.Context, result string)` (counter `agent_factory_project_sync_total{result}`, served as `maku_factory_project_sync_total`, `result` one of `ok`, `error`, `truncated`, `refused`, else `other`). Both are safe on a nil `*Set`. Together they satisfy the Poller's `counter` interface (Task 10).

What is counted: one `ProjectSync` per mirrored umbrella per pass (`ok`, `truncated` when members were left out, `error` when it kept its last mirror), one `refused` per umbrella past the open-project bound per pass, one `error` per repository whose labelled list failed, per failed umbrella read while retiring, and per pass that failed before reading anything. `Projects` is set once at the end of every pass from the Projects that pass left.

- [ ] **Step 1: Write the failing tests** `internal/factory/fmetrics/projects_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"strings"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// The project series are served under maku_factory_, with closed labels and no project,
// repository or issue among them.
func TestProjectsAreCountedWithClosedLabels(t *testing.T) {
	ctx := t.Context()
	s, scrape := rig(t, fake.NewClientBuilder().WithScheme(scheme()).Build(), func() bool { return true })
	s.Projects(ctx, 3, 1)
	s.Projects(ctx, 2, 1) // a gauge: the last pass's count, never a sum
	for _, result := range []string{"ok", "ok", "error", "truncated", "refused", "acme/platform#412"} {
		s.ProjectSync(ctx, result)
	}

	body := scrape()
	for _, want := range []string{
		`maku_factory_projects{state="open"} 2`,
		`maku_factory_projects{state="closed"} 1`,
		`maku_factory_project_sync_total{result="ok"} 2`,
		`maku_factory_project_sync_total{result="error"} 1`,
		`maku_factory_project_sync_total{result="truncated"} 1`,
		`maku_factory_project_sync_total{result="refused"} 1`,
		`maku_factory_project_sync_total{result="other"} 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %s\n%s", want, body)
		}
	}
	if strings.Contains(body, "agent_factory_project") || strings.Contains(body, "acme") {
		t.Fatal("an unrenamed series, or a label carrying a repository")
	}
}

func TestANilSetCountsNoProject(t *testing.T) {
	var s *Set
	s.Projects(t.Context(), 1, 0)
	s.ProjectSync(t.Context(), "ok")
}
```

- [ ] **Step 2: Run them and see them fail**

```bash
go test -race -count=1 ./internal/factory/fmetrics/ -run 'Project'
```

Expected: FAIL to build, `s.Projects undefined`, `s.ProjectSync undefined`.

- [ ] **Step 3: Register the two instruments**, in `internal/factory/fmetrics/fmetrics.go`:

```diff
--- a/internal/factory/fmetrics/fmetrics.go
+++ b/internal/factory/fmetrics/fmetrics.go
@@ -250,6 +250,8 @@
 	runTokenRefusals       metric.Int64Counter
 	steeringReads          metric.Int64Counter
 	skillRequests          metric.Int64Counter
+	projects               metric.Int64Gauge
+	projectSyncs           metric.Int64Counter
 	skillReads             metric.Int64Counter
 	skillScans             metric.Int64Counter
 	skillScanDuration      metric.Float64Histogram
@@ -557,6 +559,12 @@
 	s.skillRequests, err = meter.Int64Counter("agent_factory_skill_requests_total",
 		metric.WithDescription("Skill requests by kind (generate, import, remove) and outcome (opened, refused); no repository or skill name (skills design)."))
 	check(err)
+	s.projects, err = meter.Int64Gauge("agent_factory_projects",
+		metric.WithDescription("Project objects after the leader's last project pass, by state (open, closed); no project or repository label (projects design)."))
+	check(err)
+	s.projectSyncs, err = meter.Int64Counter("agent_factory_project_sync_total",
+		metric.WithDescription("Project passes by result: ok, error, truncated (members past the bound) or refused (past the open-project bound); a failed repository listing counts one error (projects design)."))
+	check(err)
 	s.skillReads, err = meter.Int64Counter("agent_factory_skill_reads_total",
 		metric.WithDescription("Run skill pins read from the default branch at run creation, by outcome: pinned, empty or unavailable (skills for task runs)."))
 	check(err)
```

- [ ] **Step 4: Write the two methods** `internal/factory/fmetrics/projects.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package fmetrics

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// Projects sets how many Project objects the last pass left, by state. The project poller calls
// it on the leader after every pass; no label names a project or a repository.
func (s *Set) Projects(ctx context.Context, open, closed int) {
	if s == nil {
		return
	}
	s.projects.Record(ctx, int64(open), metric.WithAttributes(attribute.String("state", "open")))
	s.projects.Record(ctx, int64(closed), metric.WithAttributes(attribute.String("state", "closed")))
}

// ProjectSync counts one project's result in a pass: ok, error, truncated (members past the
// bound) or refused (past the open-project bound). A value outside the set reads "other".
func (s *Set) ProjectSync(ctx context.Context, result string) {
	if s == nil {
		return
	}
	s.projectSyncs.Add(ctx, 1, metric.WithAttributes(
		attribute.String("result", oneOf(result, []string{"ok", "error", "truncated", "refused"}))))
}
```

- [ ] **Step 5: Run the tests**

```bash
go test -race -count=1 ./internal/factory/fmetrics/
```

Expected: PASS.

- [ ] **Step 6: The metrics reference.** In `website/content/docs/reference/metrics.md`, under `## Factory metrics`, after the `maku_factory_skill_requests_total` row (line 178), add:

```markdown
| `maku_factory_projects` | gauge | `state` | `Project` objects after the leader's last project pass: `state` is `open` or `closed`. Only the leader sets it, and only while `projects.label` is set. No project, repository or issue is a label |
| `maku_factory_project_sync_total` | counter | `result` | One per project per pass: `ok`; `error` (GitHub or the API server could not be read or written, and the project keeps its last mirror); `truncated` (more than 100 members: the rest are counted in `status.truncated`); `refused` (more than 20 projects are open: this one is not mirrored). A repository whose labelled issues could not be listed, and a pass that failed before reading, each count one `error` |
```

```bash
task docs && task names
```

Expected: both exit 0.

- [ ] **Step 7: Commit**

```bash
git add internal/factory/fmetrics website/content/docs/reference/metrics.md
git commit -m "feat(fmetrics): count projects and project passes"
```

---

## Task 10: The Poller

**Files:**
- Create: `internal/factory/project/poller.go`
- Test: `internal/factory/project/poller_test.go` (create)

**Interfaces:**
- Consumes: Tasks 6 to 8 (`walker`, `tree`, `byIssue`, `coordinationChildren`, `join`, `linkedPRs`, `synced`, `unsynced`, `clip`, `link`, `state`, `keyOf`); `config.Source`, `Config.Projects`, `Poll.ProjectsInterval` (Task 3); the forge types of Task 4; `forgetest.Fake` (Task 5); `taskid.ProjectKey` (Task 1); the test helpers `sub`, `issues`, `projectLabel` (`tree_test.go`) and `t0`, `task`, `phase`, `cost`, `pull`, `member` (`join_test.go`).
- Produces:

```go
// Forge is what the poller reads on one repository. *forge.GitHub and *forgetest.Fake implement it.
type Forge interface {
	Labeled(ctx context.Context, label string) ([]forge.Item, error)
	IssueState(ctx context.Context, number int) (forge.IssueStatus, error)
	SubIssues(ctx context.Context, number int) ([]forge.SubIssue, error)
	LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)
	Issue(ctx context.Context, number int) (forge.Issue, error)
}

type Poller struct {
	Cfg          config.Source
	Repositories func() []string
	Forges       func(repository string) (Forge, bool)
	Owned        func(repository string) bool
	Tasks        client.Reader // cached
	Projects     client.Client // uncached
	Namespace    string
	Now          func() time.Time
	Metrics      counter // Projects(ctx, open, closed int); ProjectSync(ctx, result string)
	Log          *slog.Logger
	Ticker       func(d time.Duration) (c <-chan time.Time, stop func())
}

func (p *Poller) NeedLeaderElection() bool        // true
func (p *Poller) Start(ctx context.Context) error // a manager.Runnable
func (p *Poller) Poll(ctx context.Context) error  // one pass
```

One pass, in order:

1. `projects.label` unset: return, having read nothing.
2. List the Projects (uncached) and the Tasks (cached), each once.
3. For each served repository this factory has a forge for and owns: `Labeled(projects.label)`. A failed list marks the repository unread and counts one `error`; a list of 100 marks it full.
4. Order the labelled open issues (pull requests left out) by repository, then number; the first `MaxOpenProjects` are mirrored, the rest refused (counted, and logged once per pass at Warn with a count only).
5. Mirror each kept umbrella: create its Project when there is none, then walk, add coordination children, read linked pull requests where due, join, and write under Task 8's rule. A Project stored as closed whose umbrella is listed again is revived by the same write (`state: open`, `closedAt` cleared).
6. Retire each stored Project that step 4 did not list: closed, delete it once `closedAt + ClosedRetention` has passed, and otherwise leave it unread; open, one `IssueState` read: gone or still open (its label was removed) deletes it at once, closed mirrors it a last time and stores `state: closed` with GitHub's `closed_at`. No decision is taken on an unread repository, an unserved one or a full page: the Project keeps its mirror and says why in `Synced`.
7. Replace the two read caches with the entries this pass used, and set the gauge.

Every title the Poller stores is cut to the CRD's 256 characters first: the umbrella's in `sync` (`clip(title, maxTitle)`), a coordination child's in `child`, a member's in the walk. `TestPollTruncatesTitlesToTheCRDBound` pins the umbrella's and a member's through a whole pass.

- [ ] **Step 1: Write the failing tests** `internal/factory/project/poller_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/taskid"
)

const ns = "agent-system"

// recorder is the poller's metrics, as a test reads them.
type recorder struct {
	results      map[string]int
	open, closed int
	passes       int
}

func (r *recorder) Projects(_ context.Context, open, closed int) {
	r.open, r.closed = open, closed
	r.passes++
}
func (r *recorder) ProjectSync(_ context.Context, result string) { r.results[result]++ }

// rig is a poller over one fake GitHub per repository and a fake cluster.
type rig struct {
	t       *testing.T
	p       *Poller
	c       client.Client
	gh      map[string]*forgetest.Fake
	unowned map[string]bool
	now     time.Time
	m       *recorder
}

func newRig(t *testing.T, repos []string, objs ...client.Object) *rig {
	t.Helper()
	s := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, gh: map[string]*forgetest.Fake{}, unowned: map[string]bool{}, now: t0, m: &recorder{results: map[string]int{}},
		c: fake.NewClientBuilder().WithScheme(s).WithStatusSubresource(&v1alpha1.Project{}).WithObjects(objs...).Build()}
	for _, repo := range repos {
		r.gh[repo] = forgetest.NewFake()
	}
	r.p = &Poller{
		Cfg:          &config.Config{Projects: config.Projects{Label: projectLabel}},
		Repositories: func() []string { return repos },
		Forges: func(repo string) (Forge, bool) {
			f, ok := r.gh[repo]
			if !ok {
				return nil, false
			}
			return f, true
		},
		Owned: func(repo string) bool { return !r.unowned[repo] },
		Tasks: r.c, Projects: r.c, Namespace: ns, Now: func() time.Time { return r.now }, Metrics: r.m,
		Log: slog.New(slog.DiscardHandler),
	}
	return r
}

func (r *rig) poll() {
	r.t.Helper()
	if err := r.p.Poll(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
}

// after moves the clock and polls.
func (r *rig) after(d time.Duration) {
	r.t.Helper()
	r.now = r.now.Add(d)
	r.poll()
}

func id(repo string, issue int) string { return taskid.Name(taskid.ProjectKey(repo, issue)) }

// project reads the Project of repo#issue; nil when there is none.
func (r *rig) project(repo string, issue int) *v1alpha1.Project {
	r.t.Helper()
	var p v1alpha1.Project
	err := r.c.Get(r.t.Context(), client.ObjectKey{Namespace: ns, Name: id(repo, issue)}, &p)
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		r.t.Fatal(err)
	}
	return &p
}

func (r *rig) must(repo string, issue int) *v1alpha1.Project {
	r.t.Helper()
	p := r.project(repo, issue)
	if p == nil {
		r.t.Fatalf("no Project for %s#%d", repo, issue)
	}
	return p
}

func (r *rig) synced(p *v1alpha1.Project) metav1.Condition {
	r.t.Helper()
	c := meta.FindStatusCondition(p.Status.Conditions, v1alpha1.ConditionProjectSynced)
	if c == nil {
		r.t.Fatalf("%s has no Synced condition", p.Name)
	}
	return *c
}

func umbrellaItem(repo string, n int, title string) forge.Item {
	return forge.Item{Number: n, Title: title, URL: fmt.Sprintf("https://github.com/%s/issues/%d", repo, n)}
}

// sso is the rig most tests start from: acme/platform#412 is an umbrella over one issue of its
// own repository, one of acme/web and one of a repository this factory does not serve.
func sso(t *testing.T, objs ...client.Object) *rig {
	t.Helper()
	r := newRig(t, []string{"acme/platform", "acme/web"}, objs...)
	r.gh["acme/platform"].SetLabeled(projectLabel, umbrellaItem("acme/platform", 412, "SSO for tenants"))
	r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 413, 0), sub("acme/web", 7, 0), sub("acme/secret", 9, 0))
	return r
}

func existing(repo string, issue int, st v1alpha1.ProjectStatus) *v1alpha1.Project {
	return &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: id(repo, issue), Namespace: ns},
		Spec: v1alpha1.ProjectSpec{Repository: repo, Issue: int32(issue)}, Status: st}
}

func TestPollReadsNothingWhenProjectsAreOff(t *testing.T) {
	p := &Poller{
		Cfg:          &config.Config{},
		Repositories: func() []string { t.Fatal("the repositories were read"); return nil },
		Forges:       func(string) (Forge, bool) { t.Fatal("a forge was read"); return nil, false },
	}
	if err := p.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !p.NeedLeaderElection() {
		t.Fatal("the poller is the leader's")
	}
}

func TestPollMirrorsAnUmbrella(t *testing.T) {
	done := task("aaaaaaa2", "acme/platform", 413, 0, phase(v1alpha1.PhaseDone), cost(1200), pull(431))
	r := sso(t, &done)
	r.gh["acme/web"].SetLinkedPRs(7, forge.LinkedPR{Repository: "acme/web", Number: 12, State: "open", URL: "https://github.com/acme/web/pull/12"})
	r.poll()

	p := r.must("acme/platform", 412)
	if p.Name != "zrhrt6hq" || p.Spec.Repository != "acme/platform" || p.Spec.Issue != 412 {
		t.Fatalf("project = %s %+v", p.Name, p.Spec)
	}
	st := p.Status
	if st.Title != "SSO for tenants" || st.URL != "https://github.com/acme/platform/issues/412" || st.State != v1alpha1.ProjectOpen || st.ClosedAt != nil {
		t.Errorf("umbrella = %+v", st)
	}
	if fmt.Sprint(issues(st.Members)) != "[acme/platform#413 acme/web#7]" || st.Unserved != 1 || st.Truncated != 0 {
		t.Fatalf("members = %v, unserved %d, truncated %d", issues(st.Members), st.Unserved, st.Truncated)
	}
	first := st.Members[0]
	if len(first.Tasks) != 1 || first.Tasks[0] != (v1alpha1.ProjectTask{Name: "aaaaaaa2", CostMicroUSD: 1200, Ended: true}) {
		t.Errorf("tasks = %+v", first.Tasks)
	}
	if len(first.PullRequests) != 1 || first.PullRequests[0] != (v1alpha1.ProjectPullRequest{Repository: "acme/platform", Number: 431, State: "merged", URL: "https://github.com/acme/platform/pull/431"}) {
		t.Errorf("a member with a task shows its pull request: %+v", first.PullRequests)
	}
	second := st.Members[1]
	if len(second.Tasks) != 0 || len(second.PullRequests) != 1 || second.PullRequests[0].Number != 12 || second.PullRequests[0].State != "open" {
		t.Errorf("a member without a task shows GitHub's linked pull requests: %+v", second)
	}
	if slices.Contains(r.gh["acme/platform"].Calls(), "linked-prs 413") {
		t.Error("a member with a task costs no linked pull request read")
	}
	if c := r.synced(p); c.Status != metav1.ConditionTrue || c.Reason != v1alpha1.ReasonProjectSynced {
		t.Errorf("condition = %+v", c)
	}
	if st.ObservedAt == nil || !st.ObservedAt.Time.Equal(t0) {
		t.Errorf("observedAt = %v", st.ObservedAt)
	}
	if r.m.results[resultOK] != 1 || len(r.m.results) != 1 || r.m.open != 1 || r.m.closed != 0 {
		t.Errorf("metrics = %+v", r.m)
	}
}

func TestPollLeavesOtherFactoriesAndPullRequestsAlone(t *testing.T) {
	r := sso(t)
	r.unowned["acme/web"] = true
	r.gh["acme/web"].SetLabeled(projectLabel, umbrellaItem("acme/web", 5, "Another factory's"))
	r.gh["acme/platform"].SetLabeled(projectLabel, umbrellaItem("acme/platform", 412, "SSO for tenants"),
		forge.Item{Number: 430, PullRequest: true, Title: "A labelled pull request"})
	r.poll()

	if r.project("acme/web", 5) != nil || r.project("acme/platform", 430) != nil {
		t.Fatal("a repository another factory owns, or a pull request, became a project")
	}
	// A member in a repository this factory does not own is not stored either.
	if st := r.must("acme/platform", 412).Status; fmt.Sprint(issues(st.Members)) != "[acme/platform#413]" || st.Unserved != 2 {
		t.Fatalf("members = %v, unserved %d", issues(st.Members), st.Unserved)
	}
	if len(r.gh["acme/web"].Calls()) != 0 {
		t.Fatalf("an unowned repository was read: %q", r.gh["acme/web"].Calls())
	}
}

func TestPollWritesOnlyWhenTheMirrorChanged(t *testing.T) {
	r := sso(t)
	r.poll()
	first := r.must("acme/platform", 412)

	r.after(time.Minute)
	if got := r.must("acme/platform", 412); got.ResourceVersion != first.ResourceVersion {
		t.Fatal("an unchanged project was written on the next pass")
	}
	r.after(time.Minute)
	beat := r.must("acme/platform", 412)
	if beat.ResourceVersion == first.ResourceVersion || !beat.Status.ObservedAt.Time.Equal(t0.Add(2*time.Minute)) {
		t.Fatalf("the second pass refreshes observedAt: %v", beat.Status.ObservedAt)
	}
	renamed := sub("acme/platform", 413, 0)
	renamed.Title = "Add the claim to the token"
	r.gh["acme/platform"].SetSubIssues(412, renamed, sub("acme/web", 7, 0), sub("acme/secret", 9, 0))
	r.after(time.Minute)
	if got := r.must("acme/platform", 412); got.ResourceVersion == beat.ResourceVersion || got.Status.Members[0].Title != "Add the claim to the token" {
		t.Fatalf("a changed member is written at once: %+v", got.Status.Members[0])
	}
}

func TestPollRetires(t *testing.T) {
	gone := func(r *rig) {
		r.t.Helper()
		if r.project("acme/platform", 412) != nil {
			r.t.Fatal("the Project is still there")
		}
	}
	for name, tc := range map[string]struct {
		change func(r *rig)
		check  func(r *rig)
	}{
		"a closed umbrella closes the project at GitHub's time, with a last mirror": {
			change: func(r *rig) {
				r.gh["acme/platform"].SetLabeled(projectLabel)
				r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "CLOSED", ClosedAt: t0.Add(30 * time.Second)})
				done := sub("acme/platform", 413, 0)
				done.State = "closed"
				r.gh["acme/platform"].SetSubIssues(412, done)
			},
			check: func(r *rig) {
				st := r.must("acme/platform", 412).Status
				if st.State != v1alpha1.ProjectClosed || st.ClosedAt == nil || !st.ClosedAt.Time.Equal(t0.Add(30*time.Second)) {
					r.t.Fatalf("state %q, closedAt %v", st.State, st.ClosedAt)
				}
				if st.Title != "SSO for tenants" || len(st.Members) != 1 || st.Members[0].State != v1alpha1.ProjectClosed {
					r.t.Fatalf("the last mirror = %+v", st)
				}
				if r.m.open != 0 || r.m.closed != 1 {
					r.t.Fatalf("gauge = %d open, %d closed", r.m.open, r.m.closed)
				}
			},
		},
		"an open umbrella that lost its label is deleted at once": {
			change: func(r *rig) {
				r.gh["acme/platform"].SetLabeled(projectLabel)
				r.gh["acme/platform"].SetIssue(forge.Issue{Number: 412, State: "OPEN"})
			},
			check: gone,
		},
		"a deleted umbrella is deleted": {
			change: func(r *rig) {
				r.gh["acme/platform"].SetLabeled(projectLabel)
				r.gh["acme/platform"].DeleteIssue(412)
			},
			check: gone,
		},
		"a failed listing retires nothing": {
			change: func(r *rig) { r.gh["acme/platform"].FailLabeled(errors.New("github is down")) },
			check: func(r *rig) {
				p := r.must("acme/platform", 412)
				if c := r.synced(p); c.Status != metav1.ConditionFalse || c.Reason != v1alpha1.ReasonProjectGitHubUnavailable {
					r.t.Fatalf("condition = %+v", c)
				}
				if len(p.Status.Members) != 2 || r.m.results[resultError] != 1 {
					r.t.Fatalf("members %d, results %+v", len(p.Status.Members), r.m.results)
				}
			},
		},
		"a repository this factory stopped owning keeps its project and says so": {
			change: func(r *rig) { r.unowned["acme/platform"] = true },
			check: func(r *rig) {
				p := r.must("acme/platform", 412)
				if c := r.synced(p); c.Status != metav1.ConditionFalse || c.Reason != v1alpha1.ReasonProjectUnserved {
					r.t.Fatalf("condition = %+v", c)
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := sso(t)
			r.poll()
			r.must("acme/platform", 412)
			tc.change(r)
			r.after(time.Minute)
			tc.check(r)
		})
	}
}

func TestPollKeepsAClosedProjectThirtyDaysThenRevivesOrDeletes(t *testing.T) {
	closedAt := metav1.NewTime(t0)
	closed := v1alpha1.ProjectStatus{Title: "SSO for tenants", State: v1alpha1.ProjectClosed, ClosedAt: &closedAt,
		Members: []v1alpha1.ProjectMember{member("acme/platform", 413)}}

	t.Run("kept, unread, until 30 days after it closed", func(t *testing.T) {
		r := newRig(t, []string{"acme/platform"}, existing("acme/platform", 412, closed))
		r.after(ClosedRetention - time.Second)
		if p := r.must("acme/platform", 412); len(p.Status.Members) != 1 || r.m.closed != 1 {
			t.Fatalf("a closed project is frozen: %+v", p.Status)
		}
		if calls := r.gh["acme/platform"].Calls(); len(calls) != 0 {
			t.Fatalf("a closed project costs no read: %q", calls)
		}
		r.after(time.Second)
		if r.project("acme/platform", 412) != nil || r.m.closed != 0 {
			t.Fatal("a project closed 30 days ago is deleted")
		}
	})
	t.Run("revived when its umbrella is open and labelled again", func(t *testing.T) {
		r := newRig(t, []string{"acme/platform"}, existing("acme/platform", 412, closed))
		r.gh["acme/platform"].SetLabeled(projectLabel, umbrellaItem("acme/platform", 412, "SSO for tenants, again"))
		r.gh["acme/platform"].SetSubIssues(412, sub("acme/platform", 414, 0))
		r.after(time.Hour)
		st := r.must("acme/platform", 412).Status
		if st.State != v1alpha1.ProjectOpen || st.ClosedAt != nil || st.Title != "SSO for tenants, again" || fmt.Sprint(issues(st.Members)) != "[acme/platform#414]" {
			t.Fatalf("status = %+v", st)
		}
	})
}

// Past 20 open projects, the lowest numbers of the first repositories win; the rest are counted
// and not mirrored, and one already mirrored keeps its last mirror.
func TestPollBoundsOpenProjects(t *testing.T) {
	displaced := existing("acme/web", 8, v1alpha1.ProjectStatus{Title: "Mirrored before the others", State: v1alpha1.ProjectOpen})
	r := newRig(t, []string{"acme/web", "acme/platform"}, displaced)
	var platform, web []forge.Item
	for n := 30; n >= 16; n-- { // 15, listed newest first as GitHub does
		platform = append(platform, umbrellaItem("acme/platform", n, "p"))
	}
	for n := 8; n >= 1; n-- { // 8
		web = append(web, umbrellaItem("acme/web", n, "w"))
	}
	r.gh["acme/platform"].SetLabeled(projectLabel, platform...)
	r.gh["acme/web"].SetLabeled(projectLabel, web...)
	r.poll()

	var all v1alpha1.ProjectList
	if err := r.c.List(t.Context(), &all, client.InNamespace(ns)); err != nil {
		t.Fatal(err)
	}
	if len(all.Items) != MaxOpenProjects+1 {
		t.Fatalf("%d projects, want the %d mirrored and the one already there", len(all.Items), MaxOpenProjects)
	}
	for _, kept := range []struct {
		repo  string
		issue int
	}{{"acme/platform", 16}, {"acme/platform", 30}, {"acme/web", 1}, {"acme/web", 5}} {
		r.must(kept.repo, kept.issue)
	}
	if r.project("acme/web", 6) != nil || r.project("acme/web", 7) != nil {
		t.Fatal("a project past the bound was mirrored")
	}
	if c := r.synced(r.must("acme/web", 8)); c.Status != metav1.ConditionFalse || c.Reason != v1alpha1.ReasonProjectOverLimit {
		t.Fatalf("a displaced project says so: %+v", c)
	}
	if r.m.results[resultRefused] != 3 || r.m.results[resultOK] != MaxOpenProjects || r.m.open != MaxOpenProjects+1 {
		t.Fatalf("metrics = %+v", r.m)
	}
}

func TestPollKeepsTheLastMirrorWhenGitHubFails(t *testing.T) {
	r := sso(t)
	r.poll()
	r.gh["acme/platform"].FailSubIssueLists(errors.New("boom: the text of a private issue"))
	r.after(time.Minute)

	p := r.must("acme/platform", 412)
	c := r.synced(p)
	if c.Status != metav1.ConditionFalse || c.Reason != v1alpha1.ReasonProjectGitHubUnavailable || strings.Contains(c.Message, "boom") {
		t.Fatalf("condition = %+v", c)
	}
	if len(p.Status.Members) != 2 || !p.Status.ObservedAt.Time.Equal(t0) || p.Status.State != v1alpha1.ProjectOpen {
		t.Fatalf("the last mirror and its age stay: %+v", p.Status)
	}
	if r.m.results[resultError] != 1 || r.m.open != 1 {
		t.Fatalf("metrics = %+v", r.m)
	}

	r.gh["acme/platform"].FailSubIssueLists(nil)
	r.after(time.Minute)
	p = r.must("acme/platform", 412)
	if c := r.synced(p); c.Status != metav1.ConditionTrue || !p.Status.ObservedAt.Time.Equal(r.now) {
		t.Fatalf("a pass that reads GitHub again heals it: %+v, %v", c, p.Status.ObservedAt)
	}
}

// GitHub allows a longer title than the CRD stores (maxLength 256, counted in characters): the
// umbrella's and a member's are cut before the write, so the API server never refuses a status
// for a title's length.
func TestPollTruncatesTitlesToTheCRDBound(t *testing.T) {
	long := strings.Repeat("é", 300)
	r := newRig(t, []string{"acme/platform"})
	r.gh["acme/platform"].SetLabeled(projectLabel, umbrellaItem("acme/platform", 412, long))
	m := sub("acme/platform", 413, 0)
	m.Title = long
	r.gh["acme/platform"].SetSubIssues(412, m)
	r.poll()

	st := r.must("acme/platform", 412).Status
	if n := utf8.RuneCountInString(st.Title); n != 256 {
		t.Errorf("the umbrella's title has %d characters, want 256", n)
	}
	if n := utf8.RuneCountInString(st.Members[0].Title); n != 256 {
		t.Errorf("a member's title has %d characters, want 256", n)
	}
}

func TestPollTruncatesPastAHundredMembers(t *testing.T) {
	r := newRig(t, []string{"acme/platform"})
	r.gh["acme/platform"].SetLabeled(projectLabel, umbrellaItem("acme/platform", 5000, "A very large umbrella"))
	var subs []forge.SubIssue
	for n := 1; n <= MaxMembers+3; n++ {
		s := sub("acme/platform", n, 0)
		s.State = "closed" // a closed member's linked pull requests are read once
		subs = append(subs, s)
	}
	r.gh["acme/platform"].SetSubIssues(5000, subs...)
	r.poll()
	st := r.must("acme/platform", 5000).Status
	if len(st.Members) != MaxMembers || st.Truncated != 3 || r.m.results[resultTruncated] != 1 {
		t.Fatalf("%d members, %d truncated, %+v", len(st.Members), st.Truncated, r.m.results)
	}
	// One pass reads a bounded number of members' pull requests; the next passes read the rest.
	if n := linkedReads(r.gh["acme/platform"]); n != maxReadsPerPass {
		t.Fatalf("%d linked pull request reads in one pass, want %d", n, maxReadsPerPass)
	}
	r.after(time.Minute)
	if n := linkedReads(r.gh["acme/platform"]); n != MaxMembers {
		t.Fatalf("%d linked pull request reads after two passes, want %d", n, MaxMembers)
	}
}

func linkedReads(f *forgetest.Fake) int {
	n := 0
	for _, c := range f.Calls() {
		if strings.HasPrefix(c, "linked-prs ") {
			n++
		}
	}
	return n
}

// A member no task works on: its linked pull requests are read when it changed and, while it is
// open, every ten minutes; a failed read keeps the last ones.
func TestPollReadsLinkedPullRequestsOnChangeAndAtTheFloor(t *testing.T) {
	r := newRig(t, []string{"acme/platform"})
	f := r.gh["acme/platform"]
	f.SetLabeled(projectLabel, umbrellaItem("acme/platform", 412, "SSO for tenants"))
	m := sub("acme/platform", 413, 0)
	m.UpdatedAt = t0
	f.SetSubIssues(412, m)
	f.SetLinkedPRs(413, forge.LinkedPR{Repository: "acme/platform", Number: 431, State: "open"})
	prs := func() string {
		var out []string
		for _, pr := range r.must("acme/platform", 412).Status.Members[0].PullRequests {
			out = append(out, fmt.Sprintf("%d %s", pr.Number, pr.State))
		}
		return strings.Join(out, ", ")
	}
	steps := []struct {
		name   string
		change func()
		after  time.Duration
		reads  int
		prs    string
	}{
		{"the first pass reads", func() {}, 0, 1, "431 open"},
		{"an unchanged member is not read again", func() {}, time.Minute, 1, "431 open"},
		{"a changed member is read", func() {
			m.UpdatedAt = t0.Add(90 * time.Second)
			f.SetSubIssues(412, m)
			f.SetLinkedPRs(413, forge.LinkedPR{Repository: "acme/platform", Number: 431, State: "merged"})
		}, time.Minute, 2, "431 merged"},
		{"an open member is read again ten minutes later", func() {}, LinkedPRFloor, 3, "431 merged"},
		{"a failed read keeps the last ones", func() { f.FailLinkedPRs(errors.New("github is down")) }, LinkedPRFloor, 4, "431 merged"},
		{"and is not retried before the floor", func() {}, time.Minute, 4, "431 merged"},
		{"a closed member is read when it changes", func() {
			f.FailLinkedPRs(nil)
			m.State, m.UpdatedAt = "closed", t0.Add(time.Hour)
			f.SetSubIssues(412, m)
		}, time.Minute, 5, "431 merged"},
		{"and never again while it stays as it is", func() {}, 3 * LinkedPRFloor, 5, "431 merged"},
	}
	for _, s := range steps {
		s.change()
		r.after(s.after)
		if got := linkedReads(f); got != s.reads || prs() != s.prs {
			t.Fatalf("%s: %d reads, pull requests %q; want %d, %q", s.name, got, prs(), s.reads, s.prs)
		}
	}
}

// A coordination parent's children are not sub-issues on GitHub: they join the project through
// their parent task, each read once and then every ten minutes at most.
func TestPollAddsCoordinationChildren(t *testing.T) {
	parent := task("ppppppp2", "acme/platform", 413, 0, func(t *v1alpha1.Task) { t.Spec.Kind = v1alpha1.TaskKindCoordination })
	child := task("ccccccc2", "acme/web", 21, 5, cost(700), func(t *v1alpha1.Task) {
		t.Spec.CoordinationParent = &v1alpha1.CoordinationParent{Task: "ppppppp2"}
	})
	elsewhere := task("ccccccc3", "acme/secret", 4, 5, func(t *v1alpha1.Task) {
		t.Spec.CoordinationParent = &v1alpha1.CoordinationParent{Task: "ppppppp2"}
	})
	r := sso(t, &parent, &child, &elsewhere)
	r.gh["acme/web"].SetIssue(forge.Issue{Number: 21, Title: "Tenant login page", URL: "https://github.com/acme/web/issues/21", State: "OPEN"})
	r.poll()

	st := r.must("acme/platform", 412).Status
	if fmt.Sprint(issues(st.Members)) != "[acme/platform#413 acme/web#7 acme/web#21]" || st.Unserved != 2 {
		t.Fatalf("members = %v, unserved %d", issues(st.Members), st.Unserved)
	}
	got := st.Members[2]
	if got.Title != "Tenant login page" || got.State != v1alpha1.ProjectOpen || len(got.Tasks) != 1 || got.Tasks[0] != (v1alpha1.ProjectTask{Name: "ccccccc2", CostMicroUSD: 700}) {
		t.Fatalf("child = %+v", got)
	}

	r.gh["acme/web"].SetIssue(forge.Issue{Number: 21, Title: "Renamed", URL: "https://github.com/acme/web/issues/21", State: "CLOSED"})
	r.after(time.Minute)
	if got := r.must("acme/platform", 412).Status.Members[2]; got.Title != "Tenant login page" {
		t.Fatalf("a child is not read every pass: %+v", got)
	}
	r.after(LinkedPRFloor)
	if got := r.must("acme/platform", 412).Status.Members[2]; got.Title != "Renamed" || got.State != v1alpha1.ProjectClosed {
		t.Fatalf("a child is read again after ten minutes: %+v", got)
	}
}

func TestStartPollsAtOnceThenOnEveryTick(t *testing.T) {
	r := sso(t)
	ticks := make(chan time.Time)
	var period time.Duration
	r.p.Ticker = func(d time.Duration) (<-chan time.Time, func()) { period = d; return ticks, func() {} }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- r.p.Start(ctx) }()
	ticks <- time.Time{} // received once the first pass is over
	ticks <- time.Time{} // received once the second is
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if period != time.Minute || r.m.passes < 2 {
		t.Fatalf("period %v, %d passes", period, r.m.passes)
	}

	off := &Poller{Cfg: &config.Config{Poll: config.Poll{Projects: &config.Duration{}}}}
	if err := off.Start(t.Context()); err == nil {
		t.Fatal("a period that is not positive is refused")
	}
}
```

- [ ] **Step 2: Run them and see them fail**

```bash
go test -race -count=1 ./internal/factory/project/ -run 'Poll|Start'
```

Expected: FAIL to build, `undefined: Poller`, `undefined: Forge`, `undefined: resultOK`, `undefined: maxReadsPerPass`.

- [ ] **Step 3: Write the Poller** `internal/factory/project/poller.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	v1alpha1 "github.com/Smana/maku/api/factory/v1alpha1"
	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/taskid"
)

// A project's result in one pass, the sync counter's label.
const (
	resultOK        = "ok"
	resultError     = "error"
	resultTruncated = "truncated"
	resultRefused   = "refused"
)

// maxReadsPerPass bounds the GraphQL reads of one pass (linked pull requests, coordination
// children): a restart, or many members without a task, spreads over the next passes instead of
// spending the hour's budget at once.
const maxReadsPerPass = 60

// errNoForge is a read on a repository this factory has no connection to.
var errNoForge = errors.New("project: no forge for the repository")

// Forge is what the poller reads on one repository. *forge.GitHub implements it.
type Forge interface {
	Labeled(ctx context.Context, label string) ([]forge.Item, error)
	IssueState(ctx context.Context, number int) (forge.IssueStatus, error)
	SubIssues(ctx context.Context, number int) ([]forge.SubIssue, error)
	LinkedPullRequests(ctx context.Context, number int) ([]forge.LinkedPR, error)
	Issue(ctx context.Context, number int) (forge.Issue, error)
}

// counter is the part of fmetrics.Set the poller counts on.
type counter interface {
	Projects(ctx context.Context, open, closed int)
	ProjectSync(ctx context.Context, result string)
}

// Poller mirrors every umbrella issue of the served, owned repositories into a Project, once per
// poll.projects. It is the leader's: two replicas would write the same objects twice.
type Poller struct {
	// Cfg is the live config: projects.label is read every pass, the period once at Start.
	Cfg config.Source
	// Repositories are the served repositories, in the config's order and spelling.
	Repositories func() []string
	// Forges is a repository's forge; false when this factory has no connection to it.
	Forges func(repository string) (Forge, bool)
	// Owned is the ownership fence: a repository another factory owns is never read.
	Owned func(repository string) bool
	// Tasks lists the namespace's Tasks: the manager's cached client.
	Tasks client.Reader
	// Projects reads and writes Projects: an uncached client, so no informer needs the CRD.
	Projects client.Client
	// Namespace is where Tasks and Projects live.
	Namespace string
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Metrics counts passes; nil counts nothing.
	Metrics counter
	// Log is the poller's logger; nil discards.
	Log *slog.Logger
	// Ticker starts the period; nil means a time.Ticker.
	Ticker func(d time.Duration) (c <-chan time.Time, stop func())

	// The last GraphQL reads, replaced each pass by the entries that pass used: at most
	// MaxOpenProjects x MaxMembers. Poll runs on one goroutine, so they need no lock.
	linked map[key]linkedRead
	extra  map[key]issueRead
}

// linkedRead is one member's linked pull requests as last read.
type linkedRead struct {
	at      time.Time // when they were read
	updated time.Time // the member's updated_at then
	prs     []v1alpha1.ProjectPullRequest
}

// issueRead is one coordination child's issue as last read.
type issueRead struct {
	at     time.Time
	member v1alpha1.ProjectMember
}

// pass is what one Poll shares between its projects.
type pass struct {
	label  string
	now    time.Time
	period time.Duration
	served map[string]string // lowercased name: the configured spelling, owned and connected
	tasks  []v1alpha1.Task
	live   map[key][]*v1alpha1.Task
	linked map[key]linkedRead
	extra  map[key]issueRead
	reads  int // GraphQL reads so far
	failed int // GraphQL reads that failed
}

func (ps *pass) servedName(repository string) (string, bool) {
	name, ok := ps.served[strings.ToLower(repository)]
	return name, ok
}

// NeedLeaderElection keeps the poller on the leader.
func (p *Poller) NeedLeaderElection() bool { return true }

// Start polls at once, then every poll.projects, until ctx ends. A failed pass is logged and the
// next one retries.
func (p *Poller) Start(ctx context.Context) error {
	every := p.Cfg.Current().Poll.ProjectsInterval()
	if every <= 0 {
		return fmt.Errorf("project: the poll period %s is not positive", every)
	}
	tick := p.Ticker
	if tick == nil {
		tick = func(d time.Duration) (<-chan time.Time, func()) { t := time.NewTicker(d); return t.C, t.Stop }
	}
	c, stop := tick(every)
	defer stop()
	for {
		if err := p.Poll(ctx); err != nil && ctx.Err() == nil {
			p.count(ctx, resultError)
			p.log().Warn("project poll failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-c:
		}
	}
}

func (p *Poller) log() *slog.Logger {
	if p.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return p.Log
}

func (p *Poller) count(ctx context.Context, result string) {
	if p.Metrics != nil {
		p.Metrics.ProjectSync(ctx, result)
	}
}

// umbrella is a labelled open issue found this pass.
type umbrella struct {
	repo string
	item forge.Item
}

// Poll is one pass. With projects.label unset it reads nothing. Otherwise: list the labelled
// issues of each owned repository, mirror the first MaxOpenProjects (by repository, then issue
// number), refuse the rest, then retire the Projects whose umbrella left the lists. One
// project's failure never keeps the others from being mirrored.
func (p *Poller) Poll(ctx context.Context) error {
	cfg := p.Cfg.Current()
	if !cfg.Projects.Enabled() {
		return nil
	}
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	var stored v1alpha1.ProjectList
	if err := p.Projects.List(ctx, &stored, client.InNamespace(p.Namespace)); err != nil {
		return fmt.Errorf("list projects: %w", err)
	}
	var tasks v1alpha1.TaskList
	if err := p.Tasks.List(ctx, &tasks, client.InNamespace(p.Namespace)); err != nil {
		return fmt.Errorf("list tasks: %w", err)
	}
	ps := &pass{label: cfg.Projects.Label, now: now(), period: cfg.Poll.ProjectsInterval(), served: map[string]string{},
		tasks: tasks.Items, live: byIssue(tasks.Items), linked: map[key]linkedRead{}, extra: map[key]issueRead{}}

	var found []umbrella
	unread, full := map[string]bool{}, map[string]bool{}
	for _, repo := range p.Repositories() {
		f, ok := p.Forges(repo)
		if !ok || !p.Owned(repo) {
			continue
		}
		lower := strings.ToLower(repo)
		ps.served[lower] = repo
		items, err := f.Labeled(ctx, ps.label)
		if err != nil {
			unread[lower] = true
			p.count(ctx, resultError)
			p.log().Warn("project discovery failed", "repository", repo, "err", err)
			continue
		}
		full[lower] = len(items) >= labelledPage
		for _, it := range items {
			if !it.PullRequest && it.Number > 0 && it.Number <= math.MaxInt32 {
				found = append(found, umbrella{repo: repo, item: it})
			}
		}
	}
	slices.SortFunc(found, func(a, b umbrella) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.repo), strings.ToLower(b.repo)), cmp.Compare(a.item.Number, b.item.Number))
	})
	kept, refused := found, []umbrella(nil)
	if len(found) > MaxOpenProjects {
		kept, refused = found[:MaxOpenProjects], found[MaxOpenProjects:]
	}

	byName := map[string]*v1alpha1.Project{}
	states := map[string]string{} // each Project's state once this pass is over, for the gauge
	for i := range stored.Items {
		byName[stored.Items[i].Name] = &stored.Items[i]
		states[stored.Items[i].Name] = stored.Items[i].Status.State
	}
	handled := map[string]bool{}
	for _, u := range kept {
		name := taskid.Name(taskid.ProjectKey(u.repo, u.item.Number))
		handled[name] = true
		pr, ok := byName[name]
		if !ok {
			var err error
			if pr, err = p.create(ctx, name, u); err != nil {
				p.count(ctx, resultError)
				p.log().Warn("project create failed", "project", name, "err", err)
				continue
			}
		}
		p.count(ctx, p.sync(ctx, ps, pr, u.item.Title, u.item.URL, v1alpha1.ProjectOpen, nil))
		states[name] = pr.Status.State
	}
	for _, u := range refused {
		name := taskid.Name(taskid.ProjectKey(u.repo, u.item.Number))
		handled[name] = true
		p.count(ctx, resultRefused)
		if pr, ok := byName[name]; ok {
			p.mark(ctx, pr, v1alpha1.ReasonProjectOverLimit, ps.now)
		}
	}
	if len(refused) > 0 {
		p.log().Warn("more open projects than this factory mirrors: the rest are not mirrored", "refused", len(refused), "limit", MaxOpenProjects)
	}
	for i := range stored.Items {
		pr := &stored.Items[i]
		if handled[pr.Name] {
			continue
		}
		if p.retire(ctx, ps, pr, unread, full) {
			delete(states, pr.Name)
			continue
		}
		states[pr.Name] = pr.Status.State
	}
	if ps.failed > 0 {
		p.log().Warn("project detail reads failed: the last known values are kept", "failed", ps.failed)
	}
	p.linked, p.extra = ps.linked, ps.extra

	if p.Metrics != nil {
		open, closed := 0, 0
		for _, st := range states {
			if st == v1alpha1.ProjectClosed {
				closed++
			} else {
				open++
			}
		}
		p.Metrics.Projects(ctx, open, closed)
	}
	return nil
}

// create stores the Project of a new umbrella. Its name is the dedup: created twice, it is read.
func (p *Poller) create(ctx context.Context, name string, u umbrella) (*v1alpha1.Project, error) {
	pr := &v1alpha1.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: p.Namespace},
		Spec:       v1alpha1.ProjectSpec{Repository: u.repo, Issue: int32(u.item.Number)}, //nolint:gosec // Poll keeps numbers within int32
	}
	err := p.Projects.Create(ctx, pr)
	if apierrors.IsAlreadyExists(err) {
		err = p.Projects.Get(ctx, client.ObjectKeyFromObject(pr), pr)
	}
	if err != nil {
		return nil, fmt.Errorf("create project: %w", err)
	}
	return pr, nil
}

// sync mirrors one umbrella into pr's status and answers the pass's result for it. A failed
// read keeps the last mirror and says so in the Synced condition.
func (p *Poller) sync(ctx context.Context, ps *pass, pr *v1alpha1.Project, title, url, st string, closedAt *metav1.Time) string {
	t, err := p.members(ctx, ps, pr)
	if err != nil {
		p.log().Warn("project sync failed", "project", pr.Name, "err", err)
		p.mark(ctx, pr, v1alpha1.ReasonProjectGitHubUnavailable, ps.now)
		return resultError
	}
	built := v1alpha1.ProjectStatus{Title: clip(title, maxTitle), URL: link(url), State: st, ClosedAt: closedAt,
		Members: t.members, Unserved: t.unserved, Truncated: t.truncated}
	next, write := synced(pr.Status, built, ps.now, ps.period)
	if write {
		pr.Status = next
		if err := p.Projects.Status().Update(ctx, pr); err != nil {
			p.log().Warn("project status write failed", "project", pr.Name, "err", err)
			return resultError
		}
	}
	if built.Truncated > 0 {
		return resultTruncated
	}
	return resultOK
}

// members reads pr's members: the sub-issue tree, then the coordination children of the tasks
// working on it, then each member's tasks and pull requests.
func (p *Poller) members(ctx context.Context, ps *pass, pr *v1alpha1.Project) (tree, error) {
	w := walker{label: ps.label, served: ps.servedName, list: func(ctx context.Context, repo string, issue int) ([]forge.SubIssue, error) {
		f, ok := p.Forges(repo)
		if !ok {
			return nil, errNoForge
		}
		return f.SubIssues(ctx, issue)
	}}
	t, err := w.walk(ctx, pr.Spec.Repository, int(pr.Spec.Issue))
	if err != nil {
		return tree{}, err
	}
	for _, r := range coordinationChildren(t.members, ps.tasks) {
		repo, ok := ps.servedName(r.repo)
		switch {
		case !ok:
			t.unserved++
		case len(t.members) >= MaxMembers:
			t.truncated++
		default:
			if m, ok := p.child(ctx, ps, repo, r.issue, pr.Status.Members); ok {
				t.members = append(t.members, m)
			}
		}
	}
	linked := map[key][]v1alpha1.ProjectPullRequest{}
	for _, m := range t.members {
		k := keyOf(m.Repository, int(m.Issue))
		if len(ps.live[k]) == 0 && m.Project == "" {
			linked[k] = p.linkedFor(ctx, ps, m, t.updated[k], pr.Status.Members)
		}
	}
	t.members = join(t.members, ps.tasks, pr.Status.Members, linked)
	return t, nil
}

// child is a coordination child's issue as a member row. GitHub does not list it under the
// umbrella, so it costs one read, made again at most every LinkedPRFloor; a read that fails or
// is over the pass's bound keeps the last known row.
func (p *Poller) child(ctx context.Context, ps *pass, repo string, issue int, previous []v1alpha1.ProjectMember) (v1alpha1.ProjectMember, bool) {
	k := keyOf(repo, issue)
	if r, ok := ps.extra[k]; ok {
		return r.member, true
	}
	last, known := p.extra[k]
	if known && ps.now.Sub(last.at) < LinkedPRFloor {
		ps.extra[k] = last
		return last.member, true
	}
	if !known {
		last.member, known = find(previous, k)
	}
	f, ok := p.Forges(repo)
	if !ok || ps.reads >= maxReadsPerPass {
		return last.member, known
	}
	ps.reads++
	iss, err := f.Issue(ctx, issue)
	if err != nil {
		ps.failed++
		if known {
			ps.extra[k] = issueRead{at: ps.now, member: last.member}
		}
		return last.member, known
	}
	m := v1alpha1.ProjectMember{Repository: repo, Issue: int32(issue), //nolint:gosec // a Task's issue number, GitHub's int32
		Title: clip(iss.Title, maxTitle), URL: link(iss.URL), State: state(iss.State), StateReason: clip(iss.StateReason, maxStateReason)}
	ps.extra[k] = issueRead{at: ps.now, member: m}
	return m, true
}

// linkedFor is the linked pull requests of a member no task works on. They are read again when
// the member changed (its updated_at moved) and, while it is open, every LinkedPRFloor; a read
// that fails or is over the pass's bound keeps the last known ones.
func (p *Poller) linkedFor(ctx context.Context, ps *pass, m v1alpha1.ProjectMember, updated time.Time, previous []v1alpha1.ProjectMember) []v1alpha1.ProjectPullRequest {
	k := keyOf(m.Repository, int(m.Issue))
	if r, ok := ps.linked[k]; ok {
		return r.prs
	}
	last, known := p.linked[k]
	if known && last.updated.Equal(updated) && (m.State == v1alpha1.ProjectClosed || ps.now.Sub(last.at) < LinkedPRFloor) {
		ps.linked[k] = last
		return last.prs
	}
	if !known {
		if was, ok := find(previous, k); ok {
			last.prs = was.PullRequests
		}
	}
	f, ok := p.Forges(m.Repository)
	if !ok || ps.reads >= maxReadsPerPass {
		if known {
			ps.linked[k] = last // still due: the next pass reads it
		}
		return last.prs
	}
	ps.reads++
	got, err := f.LinkedPullRequests(ctx, int(m.Issue))
	if err != nil {
		ps.failed++
		ps.linked[k] = linkedRead{at: ps.now, updated: updated, prs: last.prs}
		return last.prs
	}
	prs := linkedPRs(got)
	ps.linked[k] = linkedRead{at: ps.now, updated: updated, prs: prs}
	return prs
}

func find(members []v1alpha1.ProjectMember, k key) (v1alpha1.ProjectMember, bool) {
	for _, m := range members {
		if keyOf(m.Repository, int(m.Issue)) == k {
			return m, true
		}
	}
	return v1alpha1.ProjectMember{}, false
}

// retire handles a stored Project whose umbrella is in no labelled list this pass, and reports
// whether the Project was deleted. A closed one waits for ClosedRetention. An open one costs one
// read of its umbrella: gone or its label removed, the Project is deleted at once; closed, it is
// mirrored a last time and marked closed.
func (p *Poller) retire(ctx context.Context, ps *pass, pr *v1alpha1.Project, unread, full map[string]bool) bool {
	if pr.Status.State == v1alpha1.ProjectClosed {
		if at := pr.Status.ClosedAt; at != nil && !ps.now.Before(at.Add(ClosedRetention)) {
			return p.remove(ctx, pr)
		}
		return false
	}
	repo, ok := ps.servedName(pr.Spec.Repository)
	if !ok {
		p.mark(ctx, pr, v1alpha1.ReasonProjectUnserved, ps.now)
		return false
	}
	lower := strings.ToLower(repo)
	f, ok := p.Forges(repo)
	if !ok || unread[lower] {
		p.mark(ctx, pr, v1alpha1.ReasonProjectGitHubUnavailable, ps.now)
		return false
	}
	st, err := f.IssueState(ctx, int(pr.Spec.Issue))
	switch {
	case err != nil:
		p.count(ctx, resultError)
		p.log().Warn("project umbrella read failed", "project", pr.Name, "err", err)
		p.mark(ctx, pr, v1alpha1.ReasonProjectGitHubUnavailable, ps.now)
		return false
	case st.Gone:
		return p.remove(ctx, pr)
	case st.Closed:
		at := metav1.NewTime(ps.now.Truncate(time.Second))
		if !st.ClosedAt.IsZero() {
			at = metav1.NewTime(st.ClosedAt)
		}
		p.count(ctx, p.sync(ctx, ps, pr, pr.Status.Title, pr.Status.URL, v1alpha1.ProjectClosed, &at))
		return false
	case full[lower]:
		// The list's one page is full: the umbrella may still carry the label, unseen.
		p.mark(ctx, pr, v1alpha1.ReasonProjectOverLimit, ps.now)
		return false
	default:
		return p.remove(ctx, pr) // open, and its label is gone
	}
}

// mark records that pr was not refreshed and why, keeping its last mirror.
func (p *Poller) mark(ctx context.Context, pr *v1alpha1.Project, reason string, now time.Time) {
	next, write := unsynced(pr.Status, reason, now)
	if !write {
		return
	}
	pr.Status = next
	if err := p.Projects.Status().Update(ctx, pr); err != nil {
		p.log().Warn("project status write failed", "project", pr.Name, "err", err)
	}
}

func (p *Poller) remove(ctx context.Context, pr *v1alpha1.Project) bool {
	if err := p.Projects.Delete(ctx, pr); err != nil && !apierrors.IsNotFound(err) {
		p.log().Warn("project delete failed", "project", pr.Name, "err", err)
		return false
	}
	return true
}
```

- [ ] **Step 4: Run the package's tests**

```bash
go test -race -count=1 ./internal/factory/project/
```

Expected: PASS, every test of Tasks 6 to 10.

- [ ] **Step 5: Lint the package's conventions**

```bash
task lint
```

Expected: exit 0. The five `//nolint:gosec` comments on `int32(...)` conversions (one in `tree.go`, two in `join.go`, two in `poller.go`) are the package's only suppressions; each states its bound.

- [ ] **Step 6: Commit**

```bash
git add internal/factory/project/poller.go internal/factory/project/poller_test.go
git commit -m "feat(project): mirror umbrella issues into Projects"
```

---

## Task 11: Wiring, RBAC and the chart tests

**Files:**
- Create: `internal/app/factory_projects.go`
- Modify: `internal/app/factory.go:868` (after `runnables = append(runnables, pollers)`)
- Test: `internal/app/factory_projects_test.go` (create)
- Modify: `charts/maku-factory/templates/rbac.yaml:18`, `charts/maku-factory/tests/render.sh:119`
- Regenerate: `charts/agent-factory/tests/golden/demo.yaml`, `charts/agent-factory/tests/golden/production-cnref-like.yaml`

**Interfaces:**
- Consumes: `project.Poller`, `project.Forge` (Task 10); `(*fmetrics.Set).Projects`, `ProjectSync` (Task 9); in `runFactory`: `live` (the `config.Source`), `conns` (`*repoConns`), `fenced.Owned`, `mgr.GetClient()`, `ledgers` (the uncached client, `factory.go:450`), `ns`, `m`, `log`.
- Produces: `func projectPoller(cfg config.Source, conns *repoConns, owned func(string) bool, tasks client.Reader, live client.Client, namespace string, m *fmetrics.Set, log *slog.Logger) *project.Poller`; the factory Role's rules on `projects` (`get, list, create, delete`) and `projects/status` (`get, update`).

No cache entry is added for the kind: a `cache.ByObject` entry for a kind whose CRD is not installed fails the manager's construction (`factory.go:1105`), and the Poller lists at most once a period. So a factory upgraded before its CRD chart still starts; with `projects.label` set it then logs `project poll failed` once a period until the CRD exists.

- [ ] **Step 1: Write the failing test** `internal/app/factory_projects_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"log/slog"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
)

// The project poller is the leader's, reads only the repositories this factory has a connection
// to, and with projects.label unset reads nothing at all.
func TestProjectPollerWiring(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	p := projectPoller(&config.Config{}, newRepoConns(log), func(string) bool { return true }, nil, nil, "agent-system", nil, log)
	if !p.NeedLeaderElection() {
		t.Fatal("two replicas would write the same Projects")
	}
	if f, ok := p.Forges("acme/unknown"); ok || f != nil {
		t.Fatal("a repository without a connection has no forge: a nil interface, never a typed nil")
	}
	if got := p.Repositories(); len(got) != 0 {
		t.Fatalf("repositories = %q", got)
	}
	if err := p.Poll(t.Context()); err != nil {
		t.Fatalf("with projects off, a pass reads nothing: %v", err)
	}
}
```

- [ ] **Step 2: Run it and see it fail**

```bash
go test -race -count=1 ./internal/app/ -run TestProjectPollerWiring
```

Expected: FAIL to build, `undefined: projectPoller`.

- [ ] **Step 3: Write the constructor** `internal/app/factory_projects.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"log/slog"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/fmetrics"
	"github.com/Smana/maku/internal/factory/project"
)

// projectPoller is the leader's project poller over the served repositories' connections. Tasks
// come from the manager's cache; Projects go through live, an uncached client: no informer is
// started for the kind, so a cluster whose CRD chart is older still starts the factory.
func projectPoller(cfg config.Source, conns *repoConns, owned func(string) bool, tasks client.Reader, live client.Client,
	namespace string, m *fmetrics.Set, log *slog.Logger) *project.Poller {
	return &project.Poller{Cfg: cfg, Repositories: conns.names,
		Forges: func(repo string) (project.Forge, bool) {
			c, ok := conns.get(repo)
			if !ok || c.gh == nil {
				return nil, false // a nil interface, never a typed-nil *forge.GitHub
			}
			return c.gh, true
		},
		Owned: owned, Tasks: tasks, Projects: live, Namespace: namespace, Now: time.Now, Metrics: m,
		Log: log.With("poller", "projects")}
}
```

- [ ] **Step 4: Add the runnable**, in `internal/app/factory.go`:

```diff
--- a/internal/app/factory.go
+++ b/internal/app/factory.go
@@ -865,6 +865,9 @@
 	}}
 	pollers.Sync(conns.names())
 	runnables = append(runnables, pollers)
+	// Projects: the leader mirrors each umbrella issue into a Project. projects.label is read every
+	// pass, so the poller is always added: with the label unset a pass reads nothing.
+	runnables = append(runnables, projectPoller(live, conns, fenced.Owned, mgr.GetClient(), ledgers, ns, m, log))
 	// #784 (D11): leader-only poller answering factory/ready once on unserved or fence-missing repositories.
 	runnables = append(runnables, &intake.Unserved{
 		App: &forge.AppClient{API: githubAPIURL(), HTTP: httpx.New(githubTimeout, nil),
```

- [ ] **Step 5: Run the test**

```bash
go test -race -count=1 ./internal/app/ -run TestProjectPollerWiring
```

Expected: PASS.

- [ ] **Step 6: RBAC.** In `charts/maku-factory/templates/rbac.yaml`, after the `tasks/status` rule (lines 16-18), add:

```yaml
  # Projects: the leader's project poller creates and deletes them and writes their status. It
  # never edits a spec, and reads them uncached, so it needs no watch.
  - apiGroups: [maku.ogenki.io]
    resources: [projects]
    verbs: [get, list, create, delete]
  - apiGroups: [maku.ogenki.io]
    resources: [projects/status]
    verbs: [get, update]
```

In `charts/maku-factory/tests/render.sh`, after the three Factory-resource assertions (line 119), add:

```bash
# Projects: created, deleted and their status written; never a spec edited, never a watch.
ykind Role '.rules[] | select((.resources | join(",")) == "projects") | (.verbs | join(",")) == "get,list,create,delete"' "the factory mirrors projects"
ykind Role '.rules[] | select((.resources | join(",")) == "projects/status") | (.verbs | join(",")) == "get,update"' "the factory writes a project's status"
```

- [ ] **Step 7: Run the chart tests and refresh the umbrella's goldens**

```bash
helm lint --strict charts/maku-factory --set image.tag='v0.0.0@sha256:0000' && bash charts/maku-factory/tests/render.sh
task chart:deps
UPDATE_GOLDEN=1 bash charts/agent-factory/tests/render.sh
git diff --stat charts/agent-factory/tests/golden
```

Expected: the factory chart's test exits 0; the two goldens change by the two new Role rules and nothing else (read the diff: any other line is an unrelated drift to leave out of this commit).

- [ ] **Step 8: Commit, check, open PR 4**

```bash
git add internal/app/factory_projects.go internal/app/factory_projects_test.go internal/app/factory.go charts/maku-factory charts/agent-factory/tests/golden
git commit -m "feat(factory): run the project poller on the leader"
task check
```

Expected: `task check` exits 0. Open the PR `feat(factory): mirror umbrella issues into Projects`. Its body states: off unless `projects.label` is set; leader-only; the bounds (20 open projects, 100 members, depth 8, 60 GraphQL reads a pass); what `Synced=False` means for each reason; upgrade `agent-factory-crds` first; and the deviations 3 to 13 above, since they are behaviour a reviewer would otherwise measure against the spec.

---

## Task 12: Intake refuses the trigger label on an umbrella

**Files:**
- Create: `internal/factory/intake/projects.go`
- Modify: `internal/factory/intake/issues.go:422` (in `one`, after the issue read)
- Modify: `internal/factory/reasons/reasons.go:177` (the table, in alphabetical order before `prompt_invalid`)
- Test: `internal/factory/intake/projects_test.go` (create), `internal/factory/reasons/projects_test.go` (create)
- Regenerate: `web/src/reasons.ts` (`task docs`), `internal/humanapi/ui/dist/` (`task ui:build`)
- Modify: `website/content/docs/use/workflow/when-things-go-wrong.md:72`

**Interfaces:**
- Consumes: `(*IssuePoller).refuse(ctx, cfg, n, last, reason)` (`issues.go:617-622`), `forge.Issue.Labels`, `Config.Projects` (Task 3), `narrate.Reason`, the intake test rig `poller`, `labelled`, `tasks` (`issues_test.go:68-103`).
- Produces: `const reasonProjectUmbrella = "project_umbrella"`, `func projectUmbrella(cfg *config.Config, iss forge.Issue) bool`; the reason code `project_umbrella` in `reasons.table`.

The check sits right after the issue snapshot is read and before the coordination and edit checks: an umbrella is refused whatever else is true of it. The label match ignores case, as GitHub's does. The existing path removes the trigger label and comments once: the comment's key is `refused-project_umbrella-<unix time of the label event>`, so a second pass, or a failed label removal, posts nothing more.

- [ ] **Before Step 1: branch.** PR 5 starts from `main` once PR 2 is merged.

```bash
git switch main && git pull --ff-only && git switch -c feat/projects-intake-refusal
```

- [ ] **Step 1: Write the failing tests** `internal/factory/intake/projects_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"slices"
	"strings"
	"testing"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
	"github.com/Smana/maku/internal/factory/forge/forgetest"
	"github.com/Smana/maku/internal/factory/narrate"
)

// The trigger label on a project's umbrella starts nothing: the label is removed and the issue
// gets one comment, however many passes see it.
func TestProjectUmbrellaNeverBecomesATask(t *testing.T) {
	for name, tc := range map[string]struct {
		projects string   // projects.label
		labels   []string // the issue's
		refused  bool
	}{
		"an umbrella is refused, whatever the label's case": {"maku/project", []string{"factory/ready", "Maku/Project"}, true},
		"an ordinary issue becomes a task":                  {"maku/project", []string{"factory/ready", "bug"}, false},
		"with projects off, the label means nothing":        {"", []string{"factory/ready", "maku/project"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := forgetest.NewFake()
			labelled(f, 412, "Smana")
			f.SetIssue(forge.Issue{Number: 412, Title: "SSO for tenants", Body: "Tenants sign in with their own identity provider.", Labels: tc.labels})
			p, c := poller(t, f)
			p.Cfg.(*config.Config).Projects.Label = tc.projects
			for range 2 {
				if err := p.Poll(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			ts := tasks(t, c)
			if !tc.refused {
				if len(ts) != 1 {
					t.Fatalf("%d tasks, want the issue's", len(ts))
				}
				return
			}
			if len(ts) != 0 || !slices.Contains(f.Removed(412), "factory/ready") {
				t.Fatalf("%d tasks, removed %q: want no task and the trigger label gone", len(ts), f.Removed(412))
			}
			said := 0
			for _, body := range f.Comments(412) {
				if strings.Contains(body, narrate.Reason(reasonProjectUmbrella)) {
					said++
				}
			}
			if said != 1 {
				t.Fatalf("%d comments carry the reason, want one: %q", said, f.Comments(412))
			}
		})
	}
}
```

and `internal/factory/reasons/projects_test.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package reasons

import (
	"strings"
	"testing"
)

// The refusal an umbrella's trigger label gets says what the issue is and what to label instead.
func TestProjectUmbrellaSaysWhatToLabelInstead(t *testing.T) {
	w := For("project_umbrella")
	if !strings.Contains(w.Long, "umbrella") || !strings.Contains(w.Next, "sub-issue") {
		t.Fatalf("project_umbrella = %+v", w)
	}
}
```

- [ ] **Step 2: Run them and see them fail**

```bash
go test -race -count=1 ./internal/factory/intake/ -run TestProjectUmbrellaNeverBecomesATask
go test -race -count=1 ./internal/factory/reasons/ -run TestProjectUmbrellaSaysWhatToLabelInstead
```

Expected: the first FAILs to build, `undefined: reasonProjectUmbrella`; the second FAILs, `project_umbrella = {Short:project_umbrella Long:project_umbrella Next:...}` (an unknown code reads as itself).

- [ ] **Step 3: Write the check** `internal/factory/intake/projects.go`:

```go
// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"strings"

	"github.com/Smana/maku/internal/factory/config"
	"github.com/Smana/maku/internal/factory/forge"
)

// reasonProjectUmbrella is the trigger label on a project's umbrella issue: it groups its
// sub-issues and never becomes a task (projects design).
const reasonProjectUmbrella = "project_umbrella"

// projectUmbrella reports whether iss carries projects.label. GitHub compares label names
// without case. With projects off, no issue is an umbrella.
func projectUmbrella(cfg *config.Config, iss forge.Issue) bool {
	if !cfg.Projects.Enabled() {
		return false
	}
	for _, l := range iss.Labels {
		if strings.EqualFold(l, cfg.Projects.Label) {
			return true
		}
	}
	return false
}
```

- [ ] **Step 4: Call it in `one`**, in `internal/factory/intake/issues.go`:

```diff
--- a/internal/factory/intake/issues.go
+++ b/internal/factory/intake/issues.go
@@ -419,6 +419,10 @@
 	if err != nil {
 		return err
 	}
+	// An umbrella groups its sub-issues and never becomes a task: the label goes, with one comment.
+	if projectUmbrella(cfg, iss) {
+		return p.refuse(ctx, cfg, n, last, reasonProjectUmbrella)
+	}
 	// v4 MR2: a coordination issue never becomes a work Task from its own text.
 	if handled, err := p.coordinationIssue(ctx, cfg, n, iss, last); handled || err != nil {
 		return err
```

- [ ] **Step 5: Register the reason's words**, in `internal/factory/reasons/reasons.go`:

```diff
--- a/internal/factory/reasons/reasons.go
+++ b/internal/factory/reasons/reasons.go
@@ -174,6 +174,7 @@
 	"principal_unknown":             {Short: "the API principal that requested it is …", Long: "the API principal that requested it is no longer in the factory's configuration", Next: ""},
 	"private_code_unacknowledged":   {Short: "this repository is private code; a fact…", Long: "this repository is private code. " + PrivateCodeSentence + " A maintainer of the factory sets it on the Repository, then labels the issue again", Next: ""},
 	"private_repository":            {Short: "This factory runs as a demo, which serv…", Long: "This factory runs as a demo, which serves public repositories only: in the demo, an agent can read the model key and the GitHub token", Next: ""},
+	"project_umbrella":              {Short: "this issue is a project's umbrella", Long: "this issue is a project's umbrella: it groups its sub-issues and never becomes a task", Next: "label the sub-issue that should become a task"},
 	"prompt_invalid":                {Short: "the routine prompt failed validation", Long: "the repo-owned routine prompt failed validation or could not be read as a regular file", Next: "a maintainer fixes the routine prompt on the default branch and retries"},
 	"proposal_filed":                {Short: "the triager filed a public proposal", Long: "the triager filed a public proposal for a maintainer to review (factory/ready)", Next: ""},
 	"proposal_ready":                {Short: "the triager proposed a change for a mai…", Long: "the triager proposed a change for a maintainer to publish (factory/publish)", Next: ""},
```

- [ ] **Step 6: Run the tests**

```bash
go test -race -count=1 ./internal/factory/reasons/ && go test -race -count=1 ./internal/factory/intake/
```

Expected: PASS. `TestEveryReasonHasShortLongAndNextWords` holds the new entry to a `Short` of at most 40 runes (it has 34).

- [ ] **Step 7: Regenerate what is generated from the table, and the reader's refusal row.** In `website/content/docs/use/workflow/when-things-go-wrong.md`, in the refusal table, after the `task_active` row (line 72), add:

```markdown
| `project_umbrella` | The issue is a project's umbrella: it groups its sub-issues and never becomes a task. Label the sub-issue that should become one |
```

```bash
task docs
task ui:build
git status --short web/src/reasons.ts internal/humanapi/ui/dist website/content/docs/reference/merge-policies.md
```

Expected: `task docs` exits 0; `web/src/reasons.ts` gains the `"project_umbrella"` line and `internal/humanapi/ui/dist/` is rebuilt with it. `merge-policies.md` is unchanged (the code is no merge-policy reason).

- [ ] **Step 8: Commit, check, open PR 5**

```bash
git add internal/factory/intake internal/factory/reasons web/src/reasons.ts internal/humanapi/ui/dist website/content/docs/use/workflow/when-things-go-wrong.md
git commit -m "feat(intake): refuse the trigger label on a project's umbrella"
task check
```

Expected: `task check` exits 0 (`ui:check` included). Open the PR `feat(intake): refuse the trigger label on a project's umbrella`: with `projects.label` unset, intake behaves exactly as before.

---

## Task 13: Reader docs and the package map

**Files:**
- Create: `website/content/docs/reference/project-crd.md`
- Modify: `website/content/docs/reference/_index.md` (the "Configuration & CRDs" table), `website/content/docs/reference/config.md` (the `projects` row of Task 3), `website/content/docs/operate/upgrading.md:14-27` and before `:375`, `website/content/docs/reference/components.md:194`, `AGENTS.md:224`

**Interfaces:**
- Consumes: everything above, as shipped. No code.
- Produces: the `Project` reference page other plans link to: `/docs/reference/project-crd.md`.

- [ ] **Before Step 1: branch.** PR 6 starts from `main` once PRs 4 and 5 are merged.

```bash
git switch main && git pull --ff-only && git switch -c docs/projects-reference
```

- [ ] **Step 1: Write the reference page** `website/content/docs/reference/project-crd.md`:

````markdown
---
title: "The Project CRD"
weight: 55
description: "projects.maku.ogenki.io/v1alpha1, namespaced, written by the factory: one GitHub umbrella issue and its sub-issue tree, joined to the tasks that work on it."
diataxis: reference
---

`projects.maku.ogenki.io/v1alpha1`, namespaced, short name `proj`. The factory's leader creates
one `Project` for each open issue that carries `projects.label`
([the config file]({{< relref "/docs/reference/config.md" >}})) in a repository it serves and owns,
refreshes it every `poll.projects`, and deletes it. Nobody else writes it. Source:
`api/factory/v1alpha1/project_types.go`.

A project groups and reports. It starts, stops, orders and budgets nothing: each sub-issue becomes
a task the usual way, when a maintainer labels it. A `Task` or a `Room` carries no project field;
membership is read from GitHub's sub-issues on every pass.

Its name is an 8-character id (`[a-z2-7]{8}`) derived from the umbrella's repository and issue
number, so one umbrella always has the same id.

```yaml
apiVersion: maku.ogenki.io/v1alpha1
kind: Project
metadata: {name: zrhrt6hq, namespace: agent-system}
spec: {repository: acme/platform, issue: 412}
status:
  title: SSO for tenants
  url: https://github.com/acme/platform/issues/412
  state: open
  observedAt: "2026-12-16T09:00:00Z"
  members:
    - repository: acme/platform
      issue: 413
      title: Add the tenant claim to the token
      url: https://github.com/acme/platform/issues/413
      state: closed
      stateReason: completed
      tasks:
        - {name: 3kq7x2ma, costMicroUSD: 1200000, ended: true}
      pullRequests:
        - {repository: acme/platform, number: 431, state: merged, url: "https://github.com/acme/platform/pull/431"}
    - repository: acme/web
      issue: 7
      title: Tenant login page
      url: https://github.com/acme/web/issues/7
      state: open
  unserved: 1
  conditions:
    - {type: Synced, status: "True", reason: synced, message: "The last pass read GitHub.", lastTransitionTime: "2026-12-16T09:00:00Z"}
```

`kubectl get projects` (or `kubectl get proj`) prints the repository, the issue, the state, the
title and the age.

## spec

Fixed at creation: another issue is another `Project`.

| Field | Meaning |
|---|---|
| `repository` | The umbrella's `owner/name`, as the factory's config spells it |
| `issue` | The umbrella's issue number, at least 1 |

## status

| Field | Meaning |
|---|---|
| `title`, `url` | The umbrella's title (at most 256 characters, one line) and its `https` URL |
| `state` | `open` or `closed`: the umbrella's on GitHub |
| `closedAt` | When the umbrella closed. The `Project` is deleted 30 days later |
| `observedAt` | The last time the factory wrote a mirror it had just read from GitHub. An unchanged project is rewritten every second pass, so this lags by up to two `poll.projects` periods while everything works |
| `members` | The umbrella's descendants in served repositories, breadth-first, at most 100 |
| `unserved` | How many members sit in a repository this factory does not serve or own. Nothing of them is stored, not even a title |
| `truncated` | How many members were found beyond the 100 kept. Their own sub-issues are not counted |
| `conditions` | `Synced`, below |

### A member

| Field | Meaning |
|---|---|
| `repository`, `issue` | The member issue. It may live in another repository than the umbrella |
| `title`, `url` | As for the umbrella |
| `state`, `stateReason` | `open` or `closed`, and GitHub's reason (`completed`, `not_planned`, `reopened`) |
| `project` | Set when the member is itself an umbrella: the id of its own `Project`. It is one row here, and its sub-issues are that project's |
| `tasks` | The tasks working on the member, newest first, at most 8: `name` (the task's id, and its room's), `costMicroUSD` and `ended`. A fix task counts under the issue it fixes, a review task under the member whose pull request it reviews. A deleted task stays, ended, with its last cost; a cost never drops |
| `pullRequests` | At most 5, each `repository`, `number`, `state` (`open`, `closed`, `merged`) and `url`. For a member with a task: its tasks' pull requests. For a member without one: the pull requests GitHub links to the issue as closing it |

A coordination parent's children are members too, though GitHub does not list them as
sub-issues: they join through their parent task, in their own repository.

## Lifecycle

| On GitHub | The `Project` |
|---|---|
| An open issue gets `projects.label` | Created on the next pass |
| A sub-issue is added, closed, renamed or removed | The mirror follows on the next pass |
| The umbrella closes | Mirrored one last time, then `state: closed` and `closedAt`; deleted 30 days later |
| The umbrella reopens with its label | `state: open` again, `closedAt` cleared |
| The label is removed from an open umbrella, or the issue is deleted | Deleted on the next pass |

Setting `projects.label` back to nothing stops every read and write: the `Project` objects stay
as they were until an operator deletes them.

## Bounds

| Bound | Value | Past it |
|---|---|---|
| Open projects per factory | 20, by repository name then issue number | The rest are not mirrored, and counted `refused` in `maku_factory_project_sync_total` |
| Members per project | 100 | The rest are counted in `status.truncated` |
| Depth under the umbrella | 8 | Deeper sub-issues are not read |
| Linked pull request reads | 60 per pass | The rest are read on the next passes |

A member's linked pull requests are read again when the member changes on GitHub and, while it is
open, every 10 minutes.

## Conditions

`Synced` is `True` after a pass that read GitHub. `False` keeps the last mirror, and `observedAt`
says how old it is. The message is fixed text per reason; it never quotes GitHub.

| Reason | Meaning |
|---|---|
| `synced` | The last pass read GitHub |
| `github_unavailable` | The labelled list, the umbrella or a sub-issue list could not be read |
| `repository_unserved` | The factory no longer serves or owns the umbrella's repository |
| `over_limit` | More than 20 projects are open and this one is past the bound, or its repository has 100 or more labelled issues and the factory cannot tell whether it still carries the label |

## Metrics and access

`maku_factory_projects` and `maku_factory_project_sync_total`
([metrics]({{< relref "/docs/reference/metrics.md" >}})). The factory's own Role may create and
delete a `Project` and write its status; no shared ClusterRole reads the kind, because a status
holds the titles of issues in private repositories. Grant `get` and `list` on `projects` to whoever
should run `kubectl get projects`.
````

- [ ] **Step 2: Link it.** In `website/content/docs/reference/_index.md`, in the "Configuration & CRDs" table, after the Task CRD row, add:

```markdown
| [The Project CRD]({{< relref "/docs/reference/project-crd.md" >}}) | `projects.maku.ogenki.io/v1alpha1`: an umbrella issue mirrored with its sub-issue tree, its `spec`, `status`, lifecycle, bounds and `Synced` condition |
```

In `website/content/docs/reference/config.md`, in the `projects` row written in Task 3, replace `into a `Project` object;` with:

```markdown
into a [`Project`]({{< relref "/docs/reference/project-crd.md" >}}) object;
```

- [ ] **Step 3: The upgrade note.** In `website/content/docs/operate/upgrading.md`, add to `## Contents`, before the line `- [Upkeep routines and `schedules[]` deprecation](#upkeep-routines-and-schedules-deprecation)`:

```markdown
- [Projects and the `Project` CRD](#projects-and-the-project-crd)
```

and, before the section `## Upkeep routines and `schedules[]` deprecation` (line 375), add:

```markdown
## Projects and the `Project` CRD

Upgrade the CRD chart (`agent-factory-crds`) before `maku-factory`: it now ships an eighth CRD,
`projects.maku.ogenki.io`, and the `Factory` CRD gains `spec.projects`. If your GitOps pipeline
validates manifests against vendored CRD copies, refresh them from `charts/agent-factory-crds/files/`
(`maku.ogenki.io_projects.yaml`, `maku.ogenki.io_factories.yaml`).

Nothing changes until `projects.label` is set
([the config file]({{< relref "/docs/reference/config.md" >}})). Once it is, the factory's leader
mirrors each issue carrying that label into a
[`Project`]({{< relref "/docs/reference/project-crd.md" >}}), and refuses the trigger label on such
an issue with `project_umbrella`. The factory's Role gains `projects` (`get`, `list`, `create`,
`delete`) and `projects/status` (`get`, `update`). A factory upgraded before its CRD chart still
starts; with `projects.label` set it logs `project poll failed` every `poll.projects` until the
CRD exists.
```

- [ ] **Step 4: The package maps.** In `AGENTS.md`, in the factory's package table, after the `internal/factory/ledger` row (line 224), add:

```markdown
| Tasks | `internal/factory/project` | the project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project` (`api/factory/v1alpha1`), its members joined to the Tasks that work on them; groups and reports only, leader-only, bounded (20 open projects, 100 members, depth 8); the walk, the join and the write rule are pure |
```

In `website/content/docs/reference/components.md`, after the `internal/factory/ledger` row (line 194), add:

```markdown
| Tasks | `internal/factory/project` | The project poller: each open issue carrying `projects.label` in an owned repository mirrored, with its sub-issue tree, into a `Project`, its members joined to the tasks that work on them; groups and reports only, leader-only, bounded |
```

- [ ] **Step 5: Check the pages**

```bash
task docs && task names
```

Expected: both exit 0: no dead link (the three new `relref`s resolve), no per-row status tag, no banned vocabulary, no pre-rebrand name.

- [ ] **Step 6: Commit, check, open PR 6**

```bash
git add website/content/docs/reference/project-crd.md website/content/docs/reference/_index.md website/content/docs/reference/config.md website/content/docs/operate/upgrading.md website/content/docs/reference/components.md AGENTS.md
git commit -m "docs(website): the Project CRD reference"
task check
```

Expected: `task check` exits 0. Open the PR `docs(website): the Project CRD reference`.

---

## After the last PR

- [ ] On a cluster with the six PRs deployed and `projects.label` set on one repository, label one issue with two sub-issues and read `kubectl get proj` after a minute: one row, `State` `open`. `kubectl get proj <id> -o yaml` shows the two members and `Synced=True`.
- [ ] Read the factory's log for `project detail reads failed`: a steady count there means the installation token cannot read `closedByPullRequestsReferences`, and members without a task show no pull request. That is the spec's probe item on GraphQL fields; record the answer in the spec.
- [ ] Watch `maku_factory_project_sync_total{result="error"}` and the factory's GitHub rate-limit headroom over an hour with the real number of projects, and record both in the spec's rate-limit risk.

## What could not be verified from the code

- Whether an installation token may read `closedByPullRequestsReferences`, and whether linking a pull request moves the issue's `updated_at` (if it does not, a new link shows after at most `LinkedPRFloor`, which is the rule's reason for being).
- Which changes move the ETag of a sub-issues list: a renamed or closed sub-issue is assumed to, since the list embeds each sub-issue. If it does not, a member's title or state lags until the list changes.
- Whether every item of a sub-issues list carries `repository_url` and `sub_issues_summary`; the code holds without either.
- Sub-issues in another owner's repository, and GitHub Enterprise Server's sub-issues API.
- Go behaviour: every file here compiles against `2f82a2a1`, but no test in this plan has been run.
